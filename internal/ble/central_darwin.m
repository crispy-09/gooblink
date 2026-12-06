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
extern void goBLEFound(int rssi);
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
        [self.central scanForPeripheralsWithServices:@[serviceID] options:nil];
    }
}

- (void)reset:(NSString *)why {
    BOOL had = self.peripheral != nil || self.wantConnect;
    if (self.peripheral) {
        self.peripheral.delegate = nil;
        [self.central cancelPeripheralConnection:self.peripheral];
    }
    self.peripheral = nil; self.rx = nil; self.ready = NO; self.probing = NO;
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
    [c stopScan];
    self.peripheral = p;
    p.delegate = self;
    goBLEFound(rssi.intValue);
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
    if (self.probing) { self.probing = NO; goBLEServicesChanged(); return; }
    if (self.ready) return;
    self.ready = YES;
    goBLEReady((int)[p maximumWriteValueLengthForType:CBCharacteristicWriteWithoutResponse]);
}

- (void)peripheral:(CBPeripheral *)p didUpdateValueForCharacteristic:(CBCharacteristic *)c error:(NSError *)e {
    if (p != self.peripheral || !self.ready || e || c.value == nil) return;
    goBLEValue((void *)c.value.bytes, (int)c.value.length);
}

- (void)peripheral:(CBPeripheral *)p didWriteValueForCharacteristic:(CBCharacteristic *)c error:(NSError *)e {
    if (p != self.peripheral) return;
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
    NSInputStream *in = ch.inputStream;
    NSOutputStream *out = ch.outputStream;
    [in open]; [out open];
    int mine = sv[0];
    __block int open = 2;
    void (^finished)(void) = ^{
        dispatch_async(queue, ^{
            if (--open == 0) { [in close]; [out close]; close(mine); [self.channels removeObject:ch]; }
        });
    };
    // phone → socket
    [NSThread detachNewThreadWithBlock:^{
        uint8_t buf[16384];
        for (;;) {
            NSInteger n = [in read:buf maxLength:sizeof buf];
            if (n < 0) break;
            if (n == 0) {
                NSStreamStatus st = in.streamStatus;
                if (st == NSStreamStatusAtEnd || st == NSStreamStatusError || st == NSStreamStatusClosed) break;
                usleep(2000);
                continue;
            }
            NSInteger at = 0;
            while (at < n) {
                ssize_t w = write(mine, buf + at, n - at);
                if (w <= 0) goto done;
                at += w;
            }
        }
    done:
        shutdown(mine, SHUT_WR);
        finished();
    }];
    // socket → phone
    [NSThread detachNewThreadWithBlock:^{
        uint8_t buf[16384];
        for (;;) {
            ssize_t n = read(mine, buf, sizeof buf);
            if (n <= 0) break;
            NSInteger at = 0;
            while (at < n) {
                NSInteger w = [out write:buf + at maxLength:n - at];
                if (w < 0) goto done;
                if (w == 0) {
                    NSStreamStatus st = out.streamStatus;
                    if (st == NSStreamStatusError || st == NSStreamStatusClosed) goto done;
                    usleep(2000);
                    continue;
                }
                at += w;
            }
        }
    done:
        finished();
    }];
    goBLEChannel(sv[1], NULL);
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
        shared = [[GLCentral alloc] init];
        shared.scanAll = all;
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
        if (!shared.peripheral || !shared.rx) { goBLEWrote("not connected"); return; }
        [shared.peripheral writeValue:d forCharacteristic:shared.rx type:CBCharacteristicWriteWithResponse];
    });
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
