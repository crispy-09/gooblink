// The macOS Bluetooth central: a thin CoreBluetooth shim for darwin.go. It does what the legacy app's Link.swift
// does with CoreBluetooth (find the phone's service, connect, subscribe, write one packet at a time with response,
// read the signal, follow a services change, open an L2CAP channel) and reports each step to Go. Everything runs
// on one serial dispatch queue.

#import <CoreBluetooth/CoreBluetooth.h>
#import <Foundation/Foundation.h>
#include <sys/socket.h>
#include <unistd.h>
#include "central_darwin.h"

// Go side (darwin.go)
extern void goBLEPower(int state);
extern void goBLEFound(int rssi, char *ident);
extern void goBLEReady(int maxWrite);
extern void goBLEFailed(char *why);
extern void goBLEValue(void *data, int len);
extern void goBLEWrote(char *err);
extern void goBLEServicesChanged(void);
extern void goBLERSSI(int value, int ok);
extern void goBLEChannel(int fd, char *err);
extern void goBLESeen(char *ident, int rssi);

@interface GLCentral : NSObject <CBCentralManagerDelegate, CBPeripheralDelegate>
@property (strong) CBCentralManager *central;
@property (strong) CBPeripheral *peripheral;
@property (strong) CBCharacteristic *rx;
@property (strong) NSMutableArray<CBL2CAPChannel *> *channels;
@property BOOL wantConnect;
@property BOOL scanAll;
@property BOOL ready;
@property BOOL probing;
@property (strong) NSData *pending;      // the piece being written, until the phone confirms it
@property BOOL inFlight;                 // pending has been handed to CoreBluetooth
@property NSUInteger pendingSeq;         // bumped per piece, so a timeout knows whether it is still about the same one
@property (copy) NSString *preferred;    // the phone of the last proven session
@property (strong) NSDate *scanStarted;
@end

// How long a write waits for the phone's service to be found again after a services change (Android announces one
// at every screen on and off), and how long a scan holds out for the preferred phone before taking another.
static const int64_t serviceGapWait = 5;
static const NSTimeInterval preferFor = 4;

@interface GLChannelPump : NSObject <NSStreamDelegate>
- (instancetype)initWithChannel:(CBL2CAPChannel *)ch fd:(int)fd onEnd:(void (^)(void))onEnd;
- (instancetype)initWithInput:(NSInputStream *)in output:(NSOutputStream *)out holding:(id)holder fd:(int)fd onEnd:(void (^)(void))onEnd;
- (void)start;
@end

static dispatch_queue_t queue;
static GLCentral *shared;
static CBUUID *serviceID, *rxID, *txID;

static void fail(NSString *why) { goBLEFailed((char *)why.UTF8String); }

@implementation GLCentral

- (instancetype)init {
    self = [super init];
    self.channels = [NSMutableArray array];
    self.central = [[CBCentralManager alloc] initWithDelegate:self queue:queue];
    return self;
}

- (void)centralManagerDidUpdateState:(CBCentralManager *)c {
    switch (c.state) {
    case CBManagerStatePoweredOn: goBLEPower(1); [self scanIfWanted]; break;
    case CBManagerStatePoweredOff: [self reset:@"Bluetooth is off"]; goBLEPower(2); break;
    case CBManagerStateUnauthorized: [self reset:@"not allowed"]; goBLEPower(3); break;
    case CBManagerStateUnsupported: goBLEPower(4); break;
    default: break;
    }
}

- (void)scanIfWanted {
    if (self.central.state != CBManagerStatePoweredOn) return;
    if (self.scanAll) {
        [self.central scanForPeripheralsWithServices:nil options:@{CBCentralManagerScanOptionAllowDuplicatesKey: @NO}];
    } else if (self.wantConnect && self.peripheral == nil) {
        self.scanStarted = [NSDate date];
        // Duplicates on, so that something else advertising the service first doesn't hide the phone while the
        // preferred one is waited for.
        [self.central scanForPeripheralsWithServices:@[serviceID] options:@{CBCentralManagerScanOptionAllowDuplicatesKey: @YES}];
    }
}

- (void)reset:(NSString *)why {
    BOOL had = self.peripheral != nil || self.wantConnect;
    if (self.peripheral) {
        self.peripheral.delegate = nil;
        [self.central cancelPeripheralConnection:self.peripheral];
    }
    self.peripheral = nil; self.rx = nil; self.ready = NO; self.probing = NO;
    self.pending = nil; self.inFlight = NO; self.pendingSeq++;
    [self.channels removeAllObjects];
    if (self.central.state == CBManagerStatePoweredOn) [self.central stopScan];
    self.wantConnect = NO;
    if (had) fail(why);
}

- (void)centralManager:(CBCentralManager *)c didDiscoverPeripheral:(CBPeripheral *)p advertisementData:(NSDictionary *)ad RSSI:(NSNumber *)rssi {
    if (self.scanAll) {
        goBLESeen((char *)p.identifier.UUIDString.UTF8String, rssi.intValue);
        return;
    }
    if (!self.wantConnect || self.peripheral != nil) return;
    NSString *ident = p.identifier.UUIDString;
    if (self.preferred && ![ident isEqualToString:self.preferred] && -[self.scanStarted timeIntervalSinceNow] < preferFor) return;
    [c stopScan];
    self.peripheral = p;
    p.delegate = self;
    goBLEFound(rssi.intValue, (char *)ident.UTF8String);
    [c connectPeripheral:p options:nil];
}

- (void)centralManager:(CBCentralManager *)c didConnectPeripheral:(CBPeripheral *)p {
    if (p != self.peripheral) return;
    [p discoverServices:@[serviceID]];
}

- (void)centralManager:(CBCentralManager *)c didFailToConnectPeripheral:(CBPeripheral *)p error:(NSError *)e {
    if (p == self.peripheral) [self reset:@"connect failed"];
}

- (void)centralManager:(CBCentralManager *)c didDisconnectPeripheral:(CBPeripheral *)p error:(NSError *)e {
    if (p == self.peripheral) [self reset:@"disconnected"];
}

- (void)peripheral:(CBPeripheral *)p didDiscoverServices:(NSError *)e {
    CBService *s = nil;
    for (CBService *x in p.services) if ([x.UUID isEqual:serviceID]) s = x;
    if (!s) { [self reset:@"the phone's service went away"]; return; }
    [p discoverCharacteristics:@[rxID, txID] forService:s];
}

- (void)peripheral:(CBPeripheral *)p didDiscoverCharacteristicsForService:(CBService *)s error:(NSError *)e {
    CBCharacteristic *r = nil, *t = nil;
    for (CBCharacteristic *c in s.characteristics) {
        if ([c.UUID isEqual:rxID]) r = c;
        if ([c.UUID isEqual:txID]) t = c;
    }
    if (!r || !t) { [self reset:@"the phone's characteristics are missing"]; return; }
    self.rx = r;
    [p setNotifyValue:YES forCharacteristic:t];
}

- (void)peripheral:(CBPeripheral *)p didUpdateNotificationStateForCharacteristic:(CBCharacteristic *)c error:(NSError *)e {
    if (e || !c.isNotifying) { [self reset:@"couldn't subscribe"]; return; }
    if (self.probing) {
        self.probing = NO;
        // A piece that waited for the service to come back (or whose write the change cut off) goes now.
        if (self.pending && !self.inFlight) [self writePending];
        goBLEServicesChanged();
        return;
    }
    if (self.ready) return;
    self.ready = YES;
    goBLEReady((int)[p maximumWriteValueLengthForType:CBCharacteristicWriteWithoutResponse]);
}

- (void)peripheral:(CBPeripheral *)p didUpdateValueForCharacteristic:(CBCharacteristic *)c error:(NSError *)e {
    if (p != self.peripheral || !self.ready || e || c.value == nil) return;
    goBLEValue((void *)c.value.bytes, (int)c.value.length);
}

- (void)writePending {
    self.inFlight = YES;
    [self.peripheral writeValue:self.pending forCharacteristic:self.rx type:CBCharacteristicWriteWithResponse];
}

- (void)peripheral:(CBPeripheral *)p didWriteValueForCharacteristic:(CBCharacteristic *)c error:(NSError *)e {
    if (p != self.peripheral || !self.inFlight) return;
    self.inFlight = NO;
    if (e && (self.probing || self.rx == nil || c != self.rx)) {
        // Cut off by a services change: the phone didn't take it. Written again once the service is back.
        if (self.rx && !self.probing) [self writePending];
        return;
    }
    self.pending = nil;
    goBLEWrote(e ? (char *)e.localizedDescription.UTF8String : NULL);
}

- (void)peripheral:(CBPeripheral *)p didReadRSSI:(NSNumber *)rssi error:(NSError *)e {
    if (p != self.peripheral) return;
    goBLERSSI(rssi.intValue, e == nil);
}

- (void)peripheral:(CBPeripheral *)p didModifyServices:(NSArray<CBService *> *)invalidated {
    if (p != self.peripheral) return;
    BOOL ours = NO;
    for (CBService *s in invalidated) if ([s.UUID isEqual:serviceID]) ours = YES;
    if (!ours) return;
    // Android announces a change to everyone whenever any app on the phone adds or removes a service. Find ours
    // again; Go asks for a sign of life once it is subscribed again.
    self.probing = YES;
    self.rx = nil;
    // A write in flight on the old characteristic may never be confirmed: it is written again on the new one.
    self.inFlight = NO;
    [p discoverServices:@[serviceID]];
}

// ---- L2CAP: each channel's two streams are joined to one end of a socket pair; Go gets the other end ----

- (void)peripheral:(CBPeripheral *)p didOpenL2CAPChannel:(CBL2CAPChannel *)ch error:(NSError *)e {
    if (e || !ch) { goBLEChannel(-1, (char *)(e ? e.localizedDescription.UTF8String : "no channel")); return; }
    int sv[2];
    if (socketpair(AF_UNIX, SOCK_STREAM, 0, sv) != 0) { goBLEChannel(-1, "socketpair failed"); return; }
    int nosig = 1;
    setsockopt(sv[0], SOL_SOCKET, SO_NOSIGPIPE, &nosig, sizeof nosig);
    setsockopt(sv[1], SOL_SOCKET, SO_NOSIGPIPE, &nosig, sizeof nosig);
    [self.channels addObject:ch];
    __weak GLCentral *weakSelf = self;
    GLChannelPump *pump = [[GLChannelPump alloc] initWithChannel:ch fd:sv[0] onEnd:^{
        dispatch_async(queue, ^{ [weakSelf.channels removeObject:ch]; });
    }];
    [pump start];
    goBLEChannel(sv[1], NULL);
}

@end

// GLChannelPump moves bytes between an L2CAP channel's streams and one end of a socket pair, the way Apple
// documents streams to be used: scheduled on a run loop (a thread of the pump's own), driven by stream events, never
// polled. The socket side is a dispatch read source on a private queue. What waits to go to the phone is bounded
// (256 KiB); past that the socket isn't read until it drains, so Go's writes block instead of piling up.
@implementation GLChannelPump {
    id _holder;                   // held so the channel stays open
    NSInputStream *_in;
    NSOutputStream *_out;
    int _fd;
    void (^_onEnd)(void);
    NSThread *_thread;
    CFRunLoopRef _rl;
    dispatch_queue_t _q;
    dispatch_source_t _src;
    BOOL _srcSuspended;           // touched on _q only
    NSMutableData *_toPhone;      // run loop thread only
    BOOL _sockEOF, _ended;        // run loop thread only
}

static const NSUInteger toPhoneLimit = 256 * 1024;

- (instancetype)initWithChannel:(CBL2CAPChannel *)ch fd:(int)fd onEnd:(void (^)(void))onEnd {
    return [self initWithInput:ch.inputStream output:ch.outputStream holding:ch fd:fd onEnd:onEnd];
}

- (instancetype)initWithInput:(NSInputStream *)in output:(NSOutputStream *)out holding:(id)holder fd:(int)fd onEnd:(void (^)(void))onEnd {
    self = [super init];
    _holder = holder; _in = in; _out = out; _fd = fd; _onEnd = onEnd;
    _toPhone = [NSMutableData data];
    _q = dispatch_queue_create("dev.goob.link.l2cap", DISPATCH_QUEUE_SERIAL);
    return self;
}

- (void)start {
    _thread = [[NSThread alloc] initWithTarget:self selector:@selector(run) object:nil];
    _thread.name = @"GoobLink L2CAP";
    [_thread start];
}

- (void)run {
    @autoreleasepool {
        _rl = CFRunLoopGetCurrent();
        CFRetain(_rl);
        _in.delegate = self; _out.delegate = self;
        [_in scheduleInRunLoop:[NSRunLoop currentRunLoop] forMode:NSDefaultRunLoopMode];
        [_out scheduleInRunLoop:[NSRunLoop currentRunLoop] forMode:NSDefaultRunLoopMode];
        [_in open]; [_out open];
        _src = dispatch_source_create(DISPATCH_SOURCE_TYPE_READ, (uintptr_t)_fd, 0, _q);
        __weak GLChannelPump *weak = self;
        dispatch_source_set_event_handler(_src, ^{ [weak socketReadable]; });
        dispatch_resume(_src);
    }
    while (!_ended) {
        @autoreleasepool {
            [[NSRunLoop currentRunLoop] runMode:NSDefaultRunLoopMode beforeDate:[NSDate dateWithTimeIntervalSinceNow:1]];
        }
    }
    CFRelease(_rl);
}

// On _q: the socket has bytes (or Go closed its end).
- (void)socketReadable {
    size_t avail = dispatch_source_get_data(_src);
    size_t want = avail > 0 ? MIN(avail, (size_t)65536) : 1;
    uint8_t *buf = malloc(want);
    ssize_t n = read(_fd, buf, want);
    if (n <= 0) {
        free(buf);
        dispatch_suspend(_src); _srcSuspended = YES;
        [self onLoop:^(GLChannelPump *me) { me->_sockEOF = YES; [me flushToPhone]; }];
        return;
    }
    NSData *d = [NSData dataWithBytesNoCopy:buf length:(NSUInteger)n freeWhenDone:YES];
    // Held back until the phone takes what waits: resumed by flushToPhone.
    dispatch_suspend(_src); _srcSuspended = YES;
    [self onLoop:^(GLChannelPump *me) { [me->_toPhone appendData:d]; [me flushToPhone]; }];
}

- (void)onLoop:(void (^)(GLChannelPump *))block {
    CFRunLoopRef rl = _rl;
    if (!rl) return;
    __weak GLChannelPump *weak = self;
    CFRunLoopPerformBlock(rl, kCFRunLoopDefaultMode, ^{ GLChannelPump *me = weak; if (me && !me->_ended) block(me); });
    CFRunLoopWakeUp(rl);
}

// Run loop thread: write what waits for the phone while the stream has room.
- (void)flushToPhone {
    while (_toPhone.length > 0 && _out.hasSpaceAvailable) {
        NSInteger w = [_out write:_toPhone.bytes maxLength:_toPhone.length];
        if (w < 0) { [self end]; return; }
        if (w == 0) break;
        [_toPhone replaceBytesInRange:NSMakeRange(0, (NSUInteger)w) withBytes:NULL length:0];
    }
    if (_toPhone.length == 0 && _sockEOF) {
        // Go closed its end and everything went: the phone sees the stream end.
        [_out close];
        return;
    }
    if (_toPhone.length < toPhoneLimit && !_sockEOF) {
        dispatch_async(_q, ^{ if (self->_srcSuspended) { self->_srcSuspended = NO; dispatch_resume(self->_src); } });
    }
}

// Run loop thread: everything the phone sent so far goes to the socket. A blocking write: Go reads it promptly,
// and gives up (closing its end, so write fails) when it doesn't within its deadline.
- (void)readFromPhone {
    uint8_t buf[16384];
    while (_in.hasBytesAvailable) {
        NSInteger n = [_in read:buf maxLength:sizeof buf];
        if (n < 0) { [self end]; return; }
        if (n == 0) break;
        NSInteger at = 0;
        while (at < n) {
            ssize_t w = write(_fd, buf + at, (size_t)(n - at));
            if (w <= 0) { [self end]; return; }
            at += w;
        }
    }
}

- (void)stream:(NSStream *)s handleEvent:(NSStreamEvent)ev {
    switch (ev) {
    case NSStreamEventHasBytesAvailable: if (s == _in) [self readFromPhone]; break;
    case NSStreamEventHasSpaceAvailable: if (s == _out) [self flushToPhone]; break;
    case NSStreamEventEndEncountered:
        if (s == _in) { shutdown(_fd, SHUT_WR); [self end]; }
        break;
    case NSStreamEventErrorOccurred: [self end]; break;
    default: break;
    }
}

- (void)end {
    if (_ended) return;
    _ended = YES;
    _in.delegate = nil; _out.delegate = nil;
    [_in removeFromRunLoop:[NSRunLoop currentRunLoop] forMode:NSDefaultRunLoopMode];
    [_out removeFromRunLoop:[NSRunLoop currentRunLoop] forMode:NSDefaultRunLoopMode];
    [_in close]; [_out close];
    dispatch_source_t src = _src;
    int fd = _fd;
    dispatch_async(_q, ^{
        // A suspended source must be resumed before it can be cancelled; the fd is closed once it is.
        dispatch_source_set_cancel_handler(src, ^{ close(fd); });
        dispatch_source_cancel(src);
        if (self->_srcSuspended) { self->_srcSuspended = NO; dispatch_resume(src); }
    });
    if (_onEnd) _onEnd();
    _onEnd = nil;
}

@end

void gl_init(void) {
    static dispatch_once_t once;
    dispatch_once(&once, ^{
        queue = dispatch_queue_create("dev.goob.link.bluetooth", DISPATCH_QUEUE_SERIAL);
        serviceID = [CBUUID UUIDWithString:@GL_SERVICE];
        rxID = [CBUUID UUIDWithString:@GL_RX];
        txID = [CBUUID UUIDWithString:@GL_TX];
        dispatch_async(queue, ^{ shared = [[GLCentral alloc] init]; });
    });
}

void gl_renew(void) {
    dispatch_async(queue, ^{
        if (shared) { [shared reset:@"starting afresh"]; shared.central.delegate = nil; }
        BOOL all = shared.scanAll;
        NSString *pref = shared.preferred;
        shared = [[GLCentral alloc] init];
        shared.scanAll = all;
        shared.preferred = pref;
    });
}

void gl_connect(void) {
    dispatch_async(queue, ^{
        if (shared.peripheral) [shared reset:@"starting over"];
        shared.wantConnect = YES;
        [shared scanIfWanted];
    });
}

void gl_cancel(void) {
    dispatch_async(queue, ^{ [shared reset:@"cancelled"]; });
}

void gl_write(const void *data, int len) {
    NSData *d = [NSData dataWithBytes:data length:len];
    dispatch_async(queue, ^{
        if (!shared.peripheral || !shared.ready) { goBLEWrote("not connected"); return; }
        shared.pending = d;
        shared.inFlight = NO;
        NSUInteger seq = ++shared.pendingSeq;
        if (shared.rx && !shared.probing) { [shared writePending]; return; }
        // The service is being found again after a services change: the piece waits, a bounded time.
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, serviceGapWait * NSEC_PER_SEC), queue, ^{
            if (shared.pendingSeq == seq && shared.pending && !shared.inFlight) {
                shared.pending = nil;
                goBLEWrote("the phone's service didn't come back");
            }
        });
    });
}

void gl_prefer(const char *ident) {
    NSString *s = ident ? [NSString stringWithUTF8String:ident] : nil;
    dispatch_async(queue, ^{ shared.preferred = s.length ? s : nil; });
}

void gl_read_rssi(void) {
    dispatch_async(queue, ^{
        if (shared.peripheral && shared.peripheral.state == CBPeripheralStateConnected) [shared.peripheral readRSSI];
        else goBLERSSI(0, 0);
    });
}

void gl_open_channel(int psm) {
    dispatch_async(queue, ^{
        if (!shared.peripheral || !shared.ready) { goBLEChannel(-1, "not connected"); return; }
        [shared.peripheral openL2CAPChannel:(CBL2CAPPSM)psm];
    });
}

void gl_scan_all(int on) {
    dispatch_async(queue, ^{
        shared.scanAll = on != 0;
        if (shared.central.state != CBManagerStatePoweredOn) return;
        if (on) [shared scanIfWanted]; else [shared.central stopScan];
    });
}

// ---- for tests: the pump between a socket and a stand-in for the phone's channel ----

// gl_test_pump starts a pump whose "phone" is two bound stream pairs and a thread that sends back what it reads
// (after delayMs per piece, to be slow like a radio). It returns the computer's end of the socket pair, or -1.
int gl_test_pump(int delayMs) {
    int sv[2];
    if (socketpair(AF_UNIX, SOCK_STREAM, 0, sv) != 0) return -1;
    int nosig = 1;
    setsockopt(sv[0], SOL_SOCKET, SO_NOSIGPIPE, &nosig, sizeof nosig);
    setsockopt(sv[1], SOL_SOCKET, SO_NOSIGPIPE, &nosig, sizeof nosig);
    CFReadStreamRef toPumpR, fromPumpR; CFWriteStreamRef toPumpW, fromPumpW;
    CFStreamCreateBoundPair(NULL, &toPumpR, &toPumpW, 4096);     // phone writes → pump reads
    CFStreamCreateBoundPair(NULL, &fromPumpR, &fromPumpW, 4096); // pump writes → phone reads
    NSInputStream *pin = CFBridgingRelease(toPumpR);
    NSOutputStream *pout = CFBridgingRelease(fromPumpW);
    NSOutputStream *phoneOut = CFBridgingRelease(toPumpW);
    NSInputStream *phoneIn = CFBridgingRelease(fromPumpR);
    [NSThread detachNewThreadWithBlock:^{
        [phoneOut open]; [phoneIn open];
        uint8_t buf[2048];
        for (;;) {
            NSInteger n = [phoneIn read:buf maxLength:sizeof buf]; // a blocking read on a bound pair: test only
            if (n <= 0) break;
            if (delayMs > 0) usleep(delayMs * 1000);
            NSInteger at = 0;
            while (at < n) {
                NSInteger w = [phoneOut write:buf + at maxLength:n - at];
                if (w <= 0) goto done;
                at += w;
            }
        }
    done:
        [phoneOut close]; [phoneIn close];
    }];
    GLChannelPump *pump = [[GLChannelPump alloc] initWithInput:pin output:pout holding:nil fd:sv[0] onEnd:nil];
    [pump start];
    return sv[1];
}
