// Package phonesim is a simulated phone: the legacy Android app's side of the link (BleLink.kt, Bridge.kt,
// NotifListener.kt and Transfers in Continuity.kt, as in android/ here), written from that code and the legacy
// protocol, behind a loopback Radio. Tests run the real link and features against it; nothing in it touches a
// real phone or the real Bluetooth.
//
// It behaves like the phone app for every message the desktop side implements. Where the real app does
// something on the phone (rings, changes Do Not Disturb, sets its clipboard) the simulator records it instead.
// It never places a call: a "dial" message is only recorded, so a test can check that none was ever sent.
package phonesim

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"gooblink/internal/link"
	"gooblink/internal/proto"
)

// Notif is a notification on the simulated phone.
type Notif struct {
	Key, Pkg, App, Title, Text, Sub string
	Time                            int64
	Call, Live, Silent              bool
	Progress                        int  // percent, or -1 (for Live ones)
	CanReply                        bool // it has a reply action (sent after the buttons)
	Actions                         []string
}

// Options set a simulated phone up.
type Options struct {
	Name string
	// MTU is the packet size agreed with the computer (default 185, so pieces of 182 bytes).
	MTU int
	// Silence: the phone drops a session silent this long (40 s on the real phone).
	Silence time.Duration
	// PairWindow: how long pairing stays open on the phone (2 minutes).
	PairWindow time.Duration
	// WriteDelay is added to every write the computer makes (a slow radio).
	WriteDelay time.Duration
	// ServiceGap is how long the phone's service is gone after ChangeServices (200 ms): writes can't go through
	// meanwhile (the radio holds them until it is back).
	ServiceGap time.Duration
	// Root: the phone can start a network of its own (softap in root mode); without it, it says so.
	Root bool
	// Camera: photo_req is answered with a photo (else photo_fail).
	Camera bool
	// AdbPort is the phone's Wireless debugging port (0: off); IPs its IPv4 addresses, as adb_info gives them.
	AdbPort int
	IPs     []string
	// FoundButStuck: the phone is found but no connection ever completes (seen on macOS after waking, until
	// Bluetooth is started afresh: Renew clears it).
	FoundButStuck bool
	// Peer is the system's identifier for this phone's peripheral ("sim-phone").
	Peer string
}

// Phone is one simulated phone.
type Phone struct {
	opt Options
	mu  sync.Mutex

	// the radio's view
	power     chan link.Power
	inRange   bool
	listening bool // its GATT server is up and advertising
	dev       *pipe
	mtu       int
	framer    proto.Framer
	rssi      int
	waiters   []chan struct{} // computers scanning, woken when the phone can be found

	// Bridge.kt
	key        []byte
	pairing    bool
	pairUntil  time.Time
	pair       *pairing
	sealIn     *proto.Sealer
	sealOut    *proto.Sealer
	authed     bool
	ready      bool
	lastHeard  time.Time
	lastStatus string

	// what the phone has and does
	MacName     string
	battery     int
	charging    bool
	dnd         bool
	awake       bool
	autoClip    bool
	sendNotifs  bool
	skipSilent  bool
	sendMedia   bool
	blocked     []string
	active      []Notif
	sent        map[string]int32
	clipboard   string
	lastFromMac string
	lastClipAt  time.Time
	localCopyAt time.Time
	pendingClip string
	lastSent    string
	media       proto.Msg

	// records, for tests
	rec      Records
	tamper   func(frame []byte) [][]byte
	fromComp [][]byte // frames the computer wrote
	toComp   [][]byte // frames the phone sent

	// transfers
	l2cap    chan net.Conn
	psm      uint16
	outgoing map[string]*outgoing
	files    chan FileResult
	shots    map[string][]byte

	inbox     chan func() // frames written by the computer, handled after the write is confirmed (as BleLink.kt)
	gapUntil  time.Time   // the service is being found again until then
	peer      string      // what the computer's radio sees as this peripheral now
	preferred string      // what the computer's radio was told to prefer
	renews    int
	liveSent  map[string]time.Time
	out       []proto.Msg // every message the phone sent
	stallAt   int         // bytes after which a Bluetooth data channel stops moving (0: never)

	xfers        map[string]*xfer // files crossing now, either way
	goneBatches  map[string]bool  // batches cancelled, here or by the computer
	ignoreCancel bool             // an app from before file_cancel
	stallFiles   int              // bytes after which any data connection stops moving (0: never)
	holdOffers   bool             // file_offer and file_go are kept, not acted on
	held         []proto.Msg
}

// Records is what the computer asked the phone to do, and what arrived.
type Records struct {
	Messages  []proto.Msg // every message the phone received from the computer, in order
	Dismissed []string
	Replies   [][2]string
	Actions   []string
	Opened    []string
	Links     []string
	Dials     []string // must stay empty: the desktop never sends a dial without a person asking
	Locks     int
	Quiet     []bool
	Silenced  int
	Ringing   bool
	MacMedia  proto.Msg
	MacSnap   proto.Msg
	MediaCmds []proto.Msg
	Errors    []byte // ERR codes sent
	Photos    int
	Softap    []proto.Msg
}

// FileResult is a file that crossed, as the phone saw it.
type FileResult struct {
	ID, Name string
	Data     []byte // what arrived (computer → phone)
	OK       bool
	Err      string
	Via      string // "wifi" or "bluetooth"
	Sent     bool   // phone → computer
	// Cancelled: stopped by a cancel (ByComputer: the computer's); nothing kept, no error to show.
	Cancelled, ByComputer bool
}

type pairing struct {
	commit   []byte
	kp       *ecdh.PrivateKey
	key      []byte
	code     string
	localOk  bool
	remoteOk bool
}

// New makes a phone with its app running, Bluetooth on and in range, not paired.
func New(opt Options) *Phone {
	if opt.Name == "" {
		opt.Name = "Test Phone"
	}
	if opt.MTU == 0 {
		opt.MTU = 185
	}
	if opt.Silence == 0 {
		opt.Silence = 40 * time.Second
	}
	if opt.ServiceGap == 0 {
		opt.ServiceGap = 200 * time.Millisecond
	}
	if opt.Peer == "" {
		opt.Peer = "sim-phone"
	}
	if opt.PairWindow == 0 {
		opt.PairWindow = 2 * time.Minute
	}
	p := &Phone{opt: opt, power: make(chan link.Power, 8), inRange: true, listening: true, rssi: -45,
		battery: 80, awake: true, autoClip: true, sendNotifs: true, skipSilent: true, sendMedia: true,
		sent: map[string]int32{}, l2cap: make(chan net.Conn, 4), outgoing: map[string]*outgoing{},
		files: make(chan FileResult, 16), shots: map[string][]byte{}, inbox: make(chan func(), 65536), peer: opt.Peer,
		liveSent: map[string]time.Time{}, xfers: map[string]*xfer{}, goneBatches: map[string]bool{}}
	go func() {
		for f := range p.inbox {
			f()
		}
	}()
	p.power <- link.PowerOn
	go p.watchdog()
	return p
}

// ---- the radio ----

// Radio is the computer's Bluetooth, looped back to this phone.
func (p *Phone) Radio() link.Radio { return radio{p} }

type radio struct{ p *Phone }

func (r radio) Power() <-chan link.Power { return r.p.power }
func (r radio) Renew() {
	r.p.mu.Lock()
	r.p.renews++
	r.p.opt.FoundButStuck = false
	r.p.mu.Unlock()
}

// Renews counts how often the computer started its Bluetooth afresh.
func (p *Phone) Renews() int       { p.mu.Lock(); defer p.mu.Unlock(); return p.renews }
func (r radio) Prefer(peer string) { r.p.mu.Lock(); r.p.preferred = peer; r.p.mu.Unlock() }

// Preferred is the peripheral the computer's radio was told to look for first.
func (p *Phone) Preferred() string { p.mu.Lock(); defer p.mu.Unlock(); return p.preferred }

// SetPeer changes what the computer's radio sees as this peripheral (another device advertising the service).
func (p *Phone) SetPeer(id string) { p.mu.Lock(); p.peer = id; p.mu.Unlock() }

// SetComputerBluetooth changes what the computer's Bluetooth reports.
func (p *Phone) SetComputerBluetooth(pw link.Power) { p.power <- pw }

func (r radio) Connect(ctx context.Context, found func()) (link.Pipe, error) {
	p := r.p
	for {
		p.mu.Lock()
		if p.inRange && p.listening && (p.dev == nil || !p.authed) {
			p.mu.Unlock()
			break
		}
		w := make(chan struct{})
		p.waiters = append(p.waiters, w)
		p.mu.Unlock()
		select {
		case <-w:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if found != nil {
		found()
	}
	p.mu.Lock()
	stuck := p.opt.FoundButStuck
	p.mu.Unlock()
	if stuck {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	p.mu.Lock()
	peer := p.peer
	p.mu.Unlock()
	pp := &pipe{p: p, peer: peer, notes: make(chan []byte, 16384), done: make(chan struct{}), changed: make(chan struct{}, 1)}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// The CCCD write: a second device may take over only while the first hasn't proved itself.
	if p.dev != nil && p.authed {
		return nil, errors.New("write not permitted")
	}
	if p.dev != nil {
		p.clearLocked()
	}
	p.dev = pp
	return pp, nil
}

func (p *Phone) wakeScanners() {
	for _, w := range p.waiters {
		close(w)
	}
	p.waiters = nil
}

type pipe struct {
	p       *Phone
	peer    string
	notes   chan []byte
	done    chan struct{}
	changed chan struct{}
	closed  bool // guarded by p.mu
}

func (pp *pipe) MaxWrite() int {
	pp.p.mu.Lock()
	defer pp.p.mu.Unlock()
	return min(pp.p.mtu0()-3, 512)
}

func (p *Phone) mtu0() int { return p.opt.MTU }

func (pp *pipe) Peer() string                     { return pp.peer }
func (pp *pipe) Notifications() <-chan []byte     { return pp.notes }
func (pp *pipe) Done() <-chan struct{}            { return pp.done }
func (pp *pipe) ServicesChanged() <-chan struct{} { return pp.changed }

func (pp *pipe) RSSI(ctx context.Context) (int, error) {
	pp.p.mu.Lock()
	defer pp.p.mu.Unlock()
	if pp.closed {
		return 0, errors.New("not connected")
	}
	return pp.p.rssi, nil
}

// Close: the computer cancels the connection.
func (pp *pipe) Close() {
	p := pp.p
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dev == pp {
		p.clearLocked()
	} else {
		pp.closeLocked()
	}
}

func (pp *pipe) closeLocked() {
	if !pp.closed {
		pp.closed = true
		close(pp.notes)
		close(pp.done)
	}
}

// Write is one write with response to RX.
func (pp *pipe) Write(piece []byte) error {
	p := pp.p
	if p.opt.WriteDelay > 0 {
		time.Sleep(p.opt.WriteDelay)
	}
	// While the phone's service is being found again the radio holds the write (central_darwin.m does, for a
	// bounded time), then writes it on the new characteristic.
	for {
		p.mu.Lock()
		wait := time.Until(p.gapUntil)
		p.mu.Unlock()
		if wait <= 0 {
			break
		}
		if wait > 5*time.Second {
			return errors.New("the phone's service didn't come back")
		}
		time.Sleep(wait)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dev != pp || pp.closed {
		return errors.New("write not permitted")
	}
	// One ATT value: at most MTU-3 (514 at the largest MTU); longer would be a prepared write, which BleLink.kt
	// refuses.
	if len(piece) > min(p.opt.MTU-3, 514) {
		return errors.New("write not permitted (prepared write)")
	}
	// BleLink.kt confirms the write first, then feeds the framer and handles the frames, in write order.
	data := append([]byte(nil), piece...)
	p.inbox <- func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.dev != pp {
			return
		}
		frames, err := p.framer.Feed(data)
		if err != nil {
			p.dropLocked()
			return
		}
		for _, f := range frames {
			if p.dev != pp {
				break // a frame handler ended the connection
			}
			p.fromComp = append(p.fromComp, proto.NewFrame(f.Type, f.Body))
			p.onFrame(f.Type, f.Body)
		}
	}
	return nil
}

// OpenChannel: the computer opens the phone's LE L2CAP channel.
func (pp *pipe) OpenChannel(ctx context.Context, psm uint16) (io.ReadWriteCloser, error) {
	p := pp.p
	p.mu.Lock()
	ok := p.dev == pp && p.psm != 0 && psm == p.psm
	p.mu.Unlock()
	if !ok {
		return nil, errors.New("no channel on that PSM")
	}
	a, b := net.Pipe()
	select {
	case p.l2cap <- b:
		return a, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// send queues a frame for the computer (BleLink.send): cut into pieces of the packet size. Dropped when no
// computer is listening.
func (p *Phone) send(frame []byte) {
	if p.dev == nil {
		return
	}
	frames := [][]byte{frame}
	if p.tamper != nil {
		frames = p.tamper(frame)
	}
	for _, f := range frames {
		p.toComp = append(p.toComp, f)
		n := min(p.opt.MTU-3, 512)
		for i := 0; i < len(f); i += n {
			piece := append([]byte(nil), f[i:min(i+n, len(f))]...)
			select {
			case p.dev.notes <- piece:
			default:
				p.dropLocked() // "notification never confirmed"
				return
			}
		}
	}
}

func (p *Phone) raw(typ byte, body []byte) { p.send(proto.NewFrame(typ, body)) }

// clearLocked ends the connection from the phone's side (and the link-down handling of Bridge.kt).
func (p *Phone) clearLocked() {
	if p.dev != nil {
		p.dev.closeLocked()
	}
	had := p.dev != nil
	p.dev = nil
	p.framer.Reset()
	if had {
		p.onLinkDown()
	}
	p.wakeScanners()
}

func (p *Phone) dropLocked() { p.clearLocked() }

// ---- Bridge.kt ----

func (p *Phone) onLinkDown() {
	p.sealIn, p.sealOut, p.authed, p.ready = nil, nil, false, false
	p.lastStatus = ""
	if p.pair != nil {
		p.pair = nil
	}
	p.rec.Ringing = false
	p.rec.MacMedia = nil
	if n := len(p.rec.Quiet); n > 0 && p.rec.Quiet[n-1] {
		p.rec.Quiet = append(p.rec.Quiet, false) // the phone drops "quiet" when the link goes
	}
}

func (p *Phone) watchdog() {
	for range time.Tick(p.opt.Silence / 4) {
		p.mu.Lock()
		if p.authed && time.Since(p.lastHeard) > p.opt.Silence {
			p.dropLocked()
		}
		if p.pairing && time.Now().After(p.pairUntil) {
			p.cancelPairingLocked()
		}
		p.mu.Unlock()
	}
}

func (p *Phone) sendMsg(m proto.Msg) {
	if !p.ready {
		return
	}
	p.out = append(p.out, m)
	p.sealed(m)
}

// Sent are the messages of type t the phone sent, in order.
func (p *Phone) Sent(t string) []proto.Msg {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []proto.Msg
	for _, m := range p.out {
		if m.T() == t {
			out = append(out, m)
		}
	}
	return out
}

func (p *Phone) sealed(m proto.Msg) {
	if p.sealOut == nil {
		return
	}
	b, _ := json.Marshal(m)
	p.raw(proto.Data, p.sealOut.Seal(b))
}

func (p *Phone) errFrame(code byte) {
	p.rec.Errors = append(p.rec.Errors, code)
	p.raw(proto.Err, []byte{code})
}

func (p *Phone) onFrame(typ byte, body []byte) {
	p.lastHeard = time.Now()
	switch typ {
	case proto.PairCommit:
		if !p.pairing || len(body) != 32 {
			p.errFrame(proto.ErrNotPairing)
			return
		}
		pr := &pairing{commit: body, kp: proto.NewKey()}
		p.pair = pr
		p.raw(proto.PairKey, proto.PublicBytes(pr.kp))
	case proto.PairReveal:
		pr := p.pair
		if pr == nil || pr.key != nil {
			return
		}
		// The computer had to commit to its key before seeing ours.
		var shared []byte
		var err error
		if string(proto.SHA256(body)) != string(pr.commit) {
			err = errors.New("commitment mismatch")
		} else {
			shared, err = proto.ECDH(pr.kp, body)
		}
		if err != nil {
			p.pair = nil
			p.dropLocked()
			return
		}
		mine := proto.PublicBytes(pr.kp)
		pr.key = proto.LongTermKey(shared, body, mine)
		pr.code = proto.PairCode(shared, body, mine)
	case proto.Hello:
		if len(body) != 16 {
			return
		}
		key := p.key
		if p.pair != nil && p.pair.key != nil {
			key = p.pair.key
		}
		if key == nil {
			p.errFrame(proto.ErrNotPaired)
			return
		}
		nonce := proto.Random(16)
		m2p, p2m := proto.SessionKeys(key, body, nonce)
		p.sealIn, _ = proto.NewSealer(m2p)
		p.sealOut, _ = proto.NewSealer(p2m)
		p.authed, p.ready = false, false
		p.raw(proto.HelloAck, nonce)
	case proto.Data:
		if p.sealIn == nil {
			return
		}
		plain, err := p.sealIn.Open(body)
		var m proto.Msg
		if err == nil {
			m, err = proto.ParseMsg(plain)
		}
		if err != nil {
			p.sealIn, p.sealOut, p.authed, p.ready = nil, nil, false, false
			p.errFrame(proto.ErrBadKey)
			return
		}
		pending := p.pair != nil && p.pair.key != nil
		if !p.authed {
			p.authed = true
			if !pending {
				p.sessionReady()
			}
		}
		if pending {
			if m.T() == "pair_ok" {
				p.pair.remoteOk = true
				p.finishPairing()
			}
			return
		}
		p.handle(m)
	}
}

func (p *Phone) sessionReady() {
	p.ready = true
	p.lastStatus = ""
	p.sendMsg(proto.M("hi", "name", p.opt.Name, "v", 1))
	p.sendStatus()
	p.sendAll()
	if p.media != nil && p.sendMedia {
		p.sendMsg(p.media)
	}
	p.sendWaitingClip()
}

// ---- pairing on the phone ----

// StartPairing is "Pair with a Mac" on the phone: open for the pair window.
func (p *Phone) StartPairing() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pair = nil
	p.pairing = true
	p.pairUntil = time.Now().Add(p.opt.PairWindow)
}

// Code is the six digits the phone shows, "" until the computer has revealed its key.
func (p *Phone) Code() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pair == nil {
		return ""
	}
	return p.pair.code
}

// ConfirmPairing is the user saying the codes match, on the phone.
func (p *Phone) ConfirmPairing() {
	p.mu.Lock()
	defer p.mu.Unlock()
	pr := p.pair
	if pr == nil || pr.key == nil {
		return
	}
	pr.localOk = true
	p.sealed(proto.M("pair_ok"))
	p.finishPairing()
}

func (p *Phone) finishPairing() {
	pr := p.pair
	if pr == nil || pr.key == nil || !pr.localOk || !pr.remoteOk {
		return
	}
	p.key = pr.key
	p.pair = nil
	p.pairing = false
	if p.authed {
		p.sessionReady()
	}
}

// CancelPairing on the phone.
func (p *Phone) CancelPairing() { p.mu.Lock(); p.cancelPairingLocked(); p.mu.Unlock() }

func (p *Phone) cancelPairingLocked() {
	had := p.pair != nil
	p.pair, p.pairing = nil, false
	if had {
		p.dropLocked()
	}
}

// Forget is "forget this Mac" on the phone.
func (p *Phone) Forget() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.key = nil
	p.dropLocked()
}

// Key is the phone's pairing key (nil when not paired).
func (p *Phone) Key() []byte { p.mu.Lock(); defer p.mu.Unlock(); return p.key }

// SetKey gives the phone a pairing key directly (a phone paired before; a phone with another key).
func (p *Phone) SetKey(k []byte) { p.mu.Lock(); p.key = k; p.mu.Unlock() }

// Ready reports whether the phone has a session it trusts.
func (p *Phone) Ready() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.ready }

// Connected reports whether a computer is connected (proved or not).
func (p *Phone) Connected() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.dev != nil }

// ---- radio conditions ----

// SetInRange moves the phone in and out of reach. Out of reach the connection drops and it can't be found.
func (p *Phone) SetInRange(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.inRange = on
	if !on {
		p.dropLocked()
	} else {
		p.wakeScanners()
	}
}

// SetRSSI sets how strongly the computer hears the phone.
func (p *Phone) SetRSSI(v int) { p.mu.Lock(); p.rssi = v; p.mu.Unlock() }

// ChangeServices makes the phone announce a change of its services (Android does on every screen on and off).
func (p *Phone) ChangeServices() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dev == nil {
		return
	}
	// The service is gone for a moment: writes wait until it is found again, then the computer hears of it.
	p.gapUntil = time.Now().Add(p.opt.ServiceGap)
	dev := p.dev
	time.AfterFunc(p.opt.ServiceGap, func() {
		select {
		case dev.changed <- struct{}{}:
		default:
		}
	})
}

// StallChannels makes Bluetooth data channels stop moving after n bytes (a phone stalled mid-file); 0 undoes it.
func (p *Phone) StallChannels(n int) { p.mu.Lock(); p.stallAt = n; p.mu.Unlock() }

// SendMsg sends any message to the computer, as the phone app would (for tests of odd input).
func (p *Phone) SendMsg(m proto.Msg) { p.say(m) }

// StopApp stops the phone app (its GATT server and advertising): the connection drops, nothing answers.
func (p *Phone) StopApp() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.listening = false
	p.dropLocked()
}

// Freeze leaves the radio link up but makes the phone app answer nothing (writes are taken, nothing comes back).
func (p *Phone) Freeze() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tamper = func([]byte) [][]byte { return nil }
}

// Tamper sets a function applied to every frame the phone sends: return what goes out instead (nil drops it,
// several duplicate or reorder). nil removes it.
func (p *Phone) Tamper(f func(frame []byte) [][]byte) { p.mu.Lock(); p.tamper = f; p.mu.Unlock() }

// Inject sends raw bytes to the computer, outside any session.
func (p *Phone) Inject(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dev != nil {
		select {
		case p.dev.notes <- append([]byte(nil), b...):
		default:
		}
	}
}

// FramesFromComputer are the frames the computer wrote, in order.
func (p *Phone) FramesFromComputer() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.fromComp)
}

// FramesToComputer are the frames the phone sent, in order (after Tamper).
func (p *Phone) FramesToComputer() [][]byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.toComp)
}

// Replay feeds a frame to the phone as though the computer wrote it again.
func (p *Phone) Replay(frame []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.dev == nil {
		return
	}
	frames, err := p.framer.Feed(frame)
	if err != nil {
		p.dropLocked()
		return
	}
	for _, f := range frames {
		p.onFrame(f.Type, f.Body)
	}
}

// Rec is a copy of what has been recorded.
func (p *Phone) Rec() Records {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.rec
	r.Messages = slices.Clone(r.Messages)
	return r
}

// Received returns the messages of type t the phone received.
func (p *Phone) Received(t string) []proto.Msg {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []proto.Msg
	for _, m := range p.rec.Messages {
		if m.T() == t {
			out = append(out, m)
		}
	}
	return out
}

// ---- messages (Bridge.handle) ----

func (p *Phone) handle(m proto.Msg) {
	p.rec.Messages = append(p.rec.Messages, m)
	switch m.T() {
	case "ping":
		p.sendMsg(proto.M("pong"))
	case "hi":
		p.MacName = m.Str("name")
	case "status":
	case "cfg":
		if m.Has("blocked") {
			p.blocked = m.Strings("blocked")
		}
		if m.Has("skipSilent") {
			p.skipSilent = m.Bool("skipSilent", true)
		}
		if m.Has("notifs") {
			p.sendNotifs = m.Bool("notifs", true)
		}
		if m.Has("media") {
			p.sendMedia = m.Bool("media", true)
		}
	case "notif_dismiss":
		key := m.Str("key")
		p.rec.Dismissed = append(p.rec.Dismissed, key)
		p.removeLocked(key)
	case "notif_reply":
		p.rec.Replies = append(p.rec.Replies, [2]string{m.Str("key"), m.Str("text")})
	case "notif_action":
		p.rec.Actions = append(p.rec.Actions, fmt.Sprintf("%s#%d", m.Str("key"), m.Int("i", -1)))
	case "notif_open":
		p.rec.Opened = append(p.rec.Opened, m.Str("key"))
	case "quiet":
		p.rec.Quiet = append(p.rec.Quiet, m.Bool("on", false))
	case "lock":
		p.rec.Locks++
	case "mcmd":
		p.rec.MediaCmds = append(p.rec.MediaCmds, m)
	case "media":
		if m.Str("title") == "" {
			p.rec.MacMedia = nil
		} else {
			p.rec.MacMedia = m
			if h := m.Str("art"); h != "" {
				p.sendMsg(proto.M("art_req", "hash", h))
			}
		}
	case "art":
		if p.rec.MacMedia != nil && p.rec.MacMedia.Str("art") == m.Str("hash") {
			p.rec.MacMedia["artData"] = m.Str("d")
		}
	case "art_req":
	case "clip":
		text := m.Str("text")
		now := time.Now()
		age := time.Duration(m.Int("age", 0)) * time.Millisecond
		older := age > 0 && !p.localCopyAt.IsZero() && now.Sub(p.localCopyAt) < age
		if strings.TrimSpace(text) != "" && !older {
			p.lastFromMac, p.lastClipAt, p.pendingClip = text, now, ""
			p.clipboard = text
		}
	case "handoff_req":
		p.sendMsg(proto.M("handoff", "to", "mac", "req", true, "queue", []any{}, "exposed", false))
	case "queue_req":
		p.sendMsg(proto.M("queue", "queue", []any{}, "exposed", false))
	case "link":
		p.rec.Links = append(p.rec.Links, m.Str("url"))
	case "file_offer", "file_go":
		p.offered(m)
	case "file_refused":
		p.refused(m)
	case "file_cancel":
		p.cancelled(m)
	case "softap":
		p.rec.Softap = append(p.rec.Softap, m)
		if !p.opt.Root {
			p.sendMsg(proto.M("softap_state", "on", false, "real", false, "ssid", "", "err", "This phone has no root"))
		} else if m.Bool("on", false) {
			p.sendMsg(proto.M("softap_state", "on", true, "err", "")) // Continuity.kt's root path: on, err
		} else {
			p.sendMsg(proto.M("softap_state", "on", false, "err", ""))
		}
	case "mac_snap":
		p.rec.MacSnap = m
	case "theme":
		// The computer's colour: the phone app keeps it and redraws (Bridge.kt); nothing goes back.
	case "adb_info":
		// Continuity.kt: the Wireless debugging port (0 when off, and always off on mobile data); with open, a
		// rooted phone with no such port opens adb on 5555 on its own network.
		port := p.opt.AdbPort
		if port == 0 && m.Bool("open", false) && p.opt.Root {
			port = 5555
		}
		ips := []any{}
		for _, ip := range p.opt.IPs {
			ips = append(ips, ip)
		}
		p.sendMsg(proto.M("adb_info", "port", port, "ips", ips))
	case "dial":
		p.rec.Dials = append(p.rec.Dials, m.Str("number")) // recorded only: the simulator never calls
	case "photo_req":
		p.rec.Photos++
		if !p.opt.Camera {
			p.sendMsg(proto.M("photo_fail", "id", m.Str("id"), "why", "This phone has no camera"))
			break
		}
		// The person takes the picture; it comes back as a file tagged with the request.
		data := append([]byte{0xff, 0xd8, 0xff, 0xe0}, []byte("simulated photo")...)
		fid := strings.ToUpper(fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", proto.Random(4), proto.Random(2), proto.Random(2), proto.Random(2), proto.Random(6)))
		p.outgoing[fid] = &outgoing{name: "IMG_0001.jpg", data: data, tag: m.Str("id")}
		p.sendMsg(proto.M("file_req", "id", fid, "name", "IMG_0001.jpg", "size", len(data), "mime", "image/jpeg", "tag", m.Str("id")))
	case "shot_req":
		p.sendMsg(proto.M("shot_fail", "why", "Taking a screenshot needs root on the phone"))
	case "ring":
		on := m.Bool("on", true)
		if on != p.rec.Ringing {
			p.rec.Ringing = on
			p.sendMsg(proto.M("ring_state", "on", on))
		}
	case "call_cmd":
		if m.Str("cmd") == "silence" {
			p.rec.Silenced++
		}
	case "dnd":
		p.dnd = m.Bool("on", false)
		p.sendStatus()
	case "icon_req":
		p.sendMsg(proto.M("icon", "pkg", m.Str("pkg"), "d", base64.StdEncoding.EncodeToString(tinyPNG)))
	case "apps_req":
		p.sendMsg(proto.M("apps", "list", []any{
			map[string]any{"pkg": "com.example.chat", "name": "Chat"},
			map[string]any{"pkg": "com.example.mail", "name": "Mail"},
		}))
	}
}

// tinyPNG is a 1×1 picture, the icon every app has on the simulated phone.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=")

// ---- status ----

func (p *Phone) sendStatus() {
	if !p.ready {
		return
	}
	m := proto.M("status", "battery", p.battery, "charging", p.charging, "dnd", p.dnd, "listener", true,
		"awake", p.awake, "autoClip", p.autoClip)
	b, _ := json.Marshal(m)
	if string(b) == p.lastStatus {
		return
	}
	p.lastStatus = string(b)
	p.sendMsg(m)
}

// SetBattery changes the battery.
func (p *Phone) SetBattery(level int, charging bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.battery, p.charging = level, charging
	p.sendStatus()
}

// SetDND switches Do Not Disturb on the phone itself.
func (p *Phone) SetDND(on bool) { p.mu.Lock(); p.dnd = on; p.sendStatus(); p.mu.Unlock() }

// DND is the phone's Do Not Disturb.
func (p *Phone) DND() bool { p.mu.Lock(); defer p.mu.Unlock(); return p.dnd }

// SetAwake turns the screen on or off.
func (p *Phone) SetAwake(on bool) { p.mu.Lock(); p.awake = on; p.sendStatus(); p.mu.Unlock() }

// LockMac is "Lock Mac" in the phone app.
func (p *Phone) LockMac() { p.mu.Lock(); p.sendMsg(proto.M("lock_mac")); p.mu.Unlock() }

// StopRinging is the user finding the phone.
func (p *Phone) StopRinging() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rec.Ringing {
		p.rec.Ringing = false
		p.sendMsg(proto.M("ring_state", "on", false))
	}
}

// ---- notifications (NotifListener) ----

// Post puts a notification up on the phone (or updates one with the same key).
func (p *Phone) Post(n Notif) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if n.Time == 0 {
		n.Time = time.Now().UnixMilli()
	}
	i := slices.IndexFunc(p.active, func(a Notif) bool { return a.Key == n.Key })
	if i >= 0 {
		p.active[i] = n
	} else {
		p.active = append(p.active, n)
	}
	// NotifListener.kt sends an ongoing one at most every 3 s per key; updates in between are dropped.
	if n.Live && !n.Call {
		if last, ok := p.liveSent[n.Key]; ok && time.Since(last) < 3*time.Second {
			return
		}
		p.liveSent[n.Key] = time.Now()
	}
	p.post(n, false)
}

// Remove takes a notification down on the phone.
func (p *Phone) Remove(key string) { p.mu.Lock(); p.removeLocked(key); p.mu.Unlock() }

func (p *Phone) removeLocked(key string) {
	p.active = slices.DeleteFunc(p.active, func(a Notif) bool { return a.Key == key })
	if _, ok := p.sent[key]; ok {
		delete(p.sent, key)
		p.sendMsg(proto.M("notif_rm", "key", key))
	}
}

// Active are the notifications up on the phone.
func (p *Phone) Active() []Notif { p.mu.Lock(); defer p.mu.Unlock(); return slices.Clone(p.active) }

func (p *Phone) sendAll() {
	if !p.ready {
		return
	}
	clear(p.sent)
	for _, n := range p.active {
		p.post(n, true)
	}
	keys := make([]any, 0, len(p.sent))
	for k := range p.sent {
		keys = append(keys, k)
	}
	p.sendMsg(proto.M("notif_sync", "keys", keys))
}

func (p *Phone) post(n Notif, old bool) {
	if !p.ready || !p.sendNotifs || slices.Contains(p.blocked, n.Pkg) {
		return
	}
	if !n.Call && n.Silent && p.skipSilent {
		return
	}
	if strings.TrimSpace(n.Title) == "" && strings.TrimSpace(n.Text) == "" {
		return
	}
	actions := []any{}
	reply := -1
	if n.CanReply {
		reply = len(n.Actions)
	}
	for i, a := range n.Actions {
		if len(actions) < 3 {
			actions = append(actions, map[string]any{"i": i, "title": a})
		}
	}
	// As NotifListener.kt: listOf(title, text, sub, actions.toString(), reply, progress).hashCode(), a signed
	// 32-bit Java int (often negative).
	aj, _ := json.Marshal(actions)
	if len(actions) == 0 {
		aj = []byte("[]")
	}
	hash := javaListHash(javaStringHash(n.Title), javaStringHash(n.Text), javaStringHash(n.Sub), javaStringHash(string(aj)),
		int32(reply), int32(n.Progress))
	if p.sent[n.Key] == hash {
		return
	}
	p.sent[n.Key] = hash
	live := n.Live && !n.Call
	progress := -1
	if live {
		progress = n.Progress
	}
	p.sendMsg(proto.M("notif", "key", n.Key, "pkg", n.Pkg, "app", n.App, "title", n.Title, "text", n.Text,
		"sub", n.Sub, "time", n.Time, "h", hash, "call", n.Call, "old", old, "live", live, "progress", progress,
		"reply", reply, "actions", actions))
}

// ---- clipboard ----

// Copy is a copy made on the phone, noticed by the clipboard service (automatic sending on).
func (p *Phone) Copy(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clipboard = text
	if strings.TrimSpace(text) == "" || len(text) > 32000 || text == p.lastFromMac || text == p.lastSent {
		return
	}
	p.localCopyAt = time.Now()
	if !p.ready {
		p.pendingClip = text
		return
	}
	p.sendClip(text, 0)
}

func (p *Phone) sendClip(text string, age time.Duration) {
	p.lastSent = text
	p.pendingClip = ""
	p.sendMsg(proto.M("clip", "text", text, "age", age.Milliseconds()))
}

func (p *Phone) sendWaitingClip() {
	s := p.pendingClip
	if s == "" {
		return
	}
	p.pendingClip = ""
	age := time.Since(p.localCopyAt)
	if age < 10*time.Minute && s != p.lastFromMac {
		p.sendClip(s, max(age, time.Millisecond))
	}
}

// Clipboard is the phone's clipboard text.
func (p *Phone) Clipboard() string { p.mu.Lock(); defer p.mu.Unlock(); return p.clipboard }

// ---- music ----

// SetMedia is what the phone's player plays (nil: nothing).
func (p *Phone) SetMedia(m proto.Msg) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m == nil {
		m = proto.M("media", "title", "")
	}
	p.media = m
	if p.sendMedia {
		p.sendMsg(m)
	}
}

// Handoff is the phone's own handoff button: "mac" sends its music there, "phone" brings the computer's here.
func (p *Phone) Handoff(to string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := proto.M("handoff", "to", to, "req", false)
	if to == "mac" {
		m["queue"], m["exposed"] = []any{}, false
	}
	p.sendMsg(m)
}

// ControlMac presses a button for the computer's music in the phone's media controls.
func (p *Phone) ControlMac(cmd string, extra ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	m := proto.M("mcmd", "cmd", cmd)
	for i := 0; i+1 < len(extra); i += 2 {
		m[extra[i].(string)] = extra[i+1]
	}
	p.sendMsg(m)
}

// Share is "Open on Mac" from the phone's share sheet.
func (p *Phone) Share(url string) { p.mu.Lock(); p.sendMsg(proto.M("open", "url", url)); p.mu.Unlock() }

// javaStringHash is Java's String.hashCode (over UTF-16 code units).
func javaStringHash(s string) int32 {
	var h int32
	for _, u := range utf16.Encode([]rune(s)) {
		h = 31*h + int32(u)
	}
	return h
}

// javaListHash is Java's List.hashCode over elements' hashes (an Int's hash is itself).
func javaListHash(hs ...int32) int32 {
	h := int32(1)
	for _, x := range hs {
		h = 31*h + x
	}
	return h
}
