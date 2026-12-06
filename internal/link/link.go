package link

import (
	"context"
	"crypto/ecdh"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"gooblink/internal/proto"
)

// Phase is where the link is.
type Phase string

const (
	PhaseOff         Phase = "off"         // Bluetooth is off, not allowed, or missing (Reason says which)
	PhaseUnpaired    Phase = "unpaired"    // no phone paired
	PhaseSearching   Phase = "searching"   // looking for the paired phone
	PhaseConnecting  Phase = "connecting"  // found it, connecting and proving the key
	PhasePairing     Phase = "pairing"     // Code is "" until the phone has answered; Hint says what to do on the phone
	PhaseNeedsRepair Phase = "needsRepair" // the phone no longer accepts this computer's key
	PhaseReady       Phase = "ready"
	PhaseHeld        Phase = "held" // another app has the phone (the legacy GoobLink): nothing is scanned or connected; Reason says which
)

// State is what the settings and the panel show about the link.
type State struct {
	Phase     Phase  `json:"phase"`
	Reason    string `json:"reason,omitempty"`
	Code      string `json:"code,omitempty"`
	Confirmed bool   `json:"confirmed,omitempty"`
	Hint      string `json:"hint,omitempty"`
}

// KeyStore keeps the pairing key (the system's keychain or credential store; see internal/platform).
type KeyStore interface {
	// Load returns nil, nil when there is no key.
	Load() ([]byte, error)
	Save(key []byte) error
	Delete() error
}

// Timing holds the link's clocks. Defaults are the legacy app's; tests shorten them.
type Timing struct {
	Tick    time.Duration // how often liveness is checked and the signal read (4 s)
	Silence time.Duration // a session silent this long is dropped (30 s)
	Ping    time.Duration // a ready session pings after this long without one (10 s)
	Write   time.Duration // a write not confirmed in this time drops the connection (8 s)
	Prove   time.Duration // from a ready pipe to the first message that decrypts (12 s)
	Probe   time.Duration // after the phone's services changed, the wait for a sign of life (5 s)
	Retry   time.Duration // before looking for the phone again (1 s)
}

// DefaultTiming is the legacy Mac app's.
var DefaultTiming = Timing{Tick: 4 * time.Second, Silence: 30 * time.Second, Ping: 10 * time.Second, Write: 8 * time.Second,
	Prove: 12 * time.Second, Probe: 5 * time.Second, Retry: time.Second}

// Config sets a Link up.
type Config struct {
	Radio  Radio
	Keys   KeyStore
	Timing Timing
	// Name is this computer's name as sent in "hi" ("" for none worth showing).
	Name func() string
	// OnState, OnMessage and OnSignal are called in order on a goroutine of their own (not the link's), so they may
	// call the Link's methods, TrySend included; a slow one holds up only those after it. OnLog is called on the
	// link's goroutine and must not block.
	OnState   func(State)
	OnMessage func(proto.Msg)
	OnSignal  func(dBm int)
	// OnLog gets connection steps and message types, never contents.
	OnLog func(string)
	// Held, when not nil, says why the link must keep off the phone now ("" when it needn't): checked before every
	// scan and on every liveness tick. Two apps on one computer share one LE connection and one pairing slot.
	Held func() string
}

const pairHint = "Open GoobLink on the phone and tap Pair with a Mac."

// maxQueued bounds what waits to be written; a message that would pass it is dropped.
const maxQueued = 4 << 20

// pairWindow is how long the phone keeps pairing open; while both show the code the link waits as long.
const pairWindow = 2 * time.Minute

// Link is the computer's end of the link. All state is owned by one goroutine; the methods post to it.
type Link struct {
	cfg Config
	q   chan func()
	ctx context.Context

	mu     sync.Mutex
	snap   State
	paired bool

	// owned by the loop goroutine
	state    State
	power    Power
	key      []byte
	wantPair bool
	pairKey  *ecdh.PrivateKey
	cand     []byte // the key agreed while pairing, before both have confirmed
	code     string
	localOk  bool
	remoteOk bool

	gen        int // bumped whenever a connection attempt or pipe ends, so late events from it are ignored
	connecting bool
	cancelConn context.CancelFunc
	pipe       Pipe
	framer     proto.Framer
	queue      [][]byte
	queued     int
	offset     int
	writing    bool
	writeSeq   int
	writeAt    time.Time
	lastHeard  time.Time
	lastPing   time.Time
	probing    time.Time
	proven     bool
	badKeys    int
	stalled    int
	proveTimer *time.Timer
	nonce      []byte
	sealIn     *proto.Sealer
	sealOut    *proto.Sealer
	channels   int
	knownPeer  string // the peripheral of the last proven session: only its errors count towards needs-repair
	found      bool   // the phone was found in this attempt (the 12 s budget runs from then)

	stop   chan struct{} // closed when Run's context ends
	evMu   sync.Mutex
	events []func()      // callbacks waiting for the dispatcher, in order
	evWake chan struct{}
}

// New makes a Link; Run starts it.
func New(cfg Config) *Link {
	if cfg.Timing == (Timing{}) {
		cfg.Timing = DefaultTiming
	}
	if cfg.Name == nil {
		cfg.Name = func() string { return "" }
	}
	for _, f := range []*func(string){&cfg.OnLog} {
		if *f == nil {
			*f = func(string) {}
		}
	}
	if cfg.OnState == nil {
		cfg.OnState = func(State) {}
	}
	if cfg.OnMessage == nil {
		cfg.OnMessage = func(proto.Msg) {}
	}
	if cfg.Held == nil {
		cfg.Held = func() string { return "" }
	}
	if cfg.OnSignal == nil {
		cfg.OnSignal = func(int) {}
	}
	return &Link{cfg: cfg, q: make(chan func(), 4096), stop: make(chan struct{}), evWake: make(chan struct{}, 1)}
}

// emit queues a callback for the dispatcher goroutine. Callbacks never run on the link's own goroutine, so one
// that calls back into the Link (Send, TrySend) can't wait on itself; they keep their order.
func (l *Link) emit(f func()) {
	l.evMu.Lock()
	l.events = append(l.events, f)
	l.evMu.Unlock()
	select {
	case l.evWake <- struct{}{}:
	default:
	}
}

func (l *Link) dispatch() {
	for {
		l.evMu.Lock()
		batch := l.events
		l.events = nil
		l.evMu.Unlock()
		for _, f := range batch {
			f()
		}
		select {
		case <-l.evWake:
		case <-l.stop:
			return
		}
	}
}

// Run runs the link until ctx ends. It returns at once; the work happens on the link's goroutine.
func (l *Link) Run(ctx context.Context) {
	l.ctx = ctx
	go func() { <-ctx.Done(); close(l.stop) }()
	go l.dispatch()
	key, err := l.cfg.Keys.Load()
	if err != nil {
		l.cfg.OnLog("couldn't read the pairing key")
	}
	if len(key) == 32 {
		l.key = key
	}
	if l.key == nil {
		l.setState(State{Phase: PhaseUnpaired})
	} else {
		l.setState(State{Phase: PhaseSearching})
	}
	go l.loop()
	go func() {
		pc := l.cfg.Radio.Power()
		for {
			select {
			case p, ok := <-pc:
				if !ok {
					return
				}
				l.do(func() { l.powerChanged(p) })
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		t := time.NewTicker(l.cfg.Timing.Tick)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				l.do(l.checkAlive)
			case <-ctx.Done():
				return
			}
		}
	}()
}

func (l *Link) loop() {
	for {
		select {
		case f := <-l.q:
			f()
		case <-l.stop:
			l.disconnect()
			return
		}
	}
}

// do runs f on the link's goroutine. Never called from that goroutine itself (callbacks run on the dispatcher, so
// they may call it). Before Run, f waits in the queue.
func (l *Link) do(f func()) {
	select {
	case l.q <- f:
	case <-l.stop:
	}
}

func (l *Link) after(d time.Duration, f func()) *time.Timer {
	return time.AfterFunc(d, func() { l.do(f) })
}

// State is the link's state now.
func (l *Link) State() State { l.mu.Lock(); defer l.mu.Unlock(); return l.snap }

// Paired reports whether a pairing key is held.
func (l *Link) Paired() bool { l.mu.Lock(); defer l.mu.Unlock(); return l.paired }

// Ready reports whether messages can be sent.
func (l *Link) Ready() bool { return l.State().Phase == PhaseReady }

func (l *Link) setState(s State) {
	l.mu.Lock()
	l.paired = l.key != nil
	changed := l.snap != s
	l.snap = s
	l.mu.Unlock()
	l.state = s
	if changed {
		l.cfg.OnLog("state " + string(s.Phase))
		l.emit(func() { l.cfg.OnState(s) })
	}
}

// ---- public actions ----

// BeginPairing looks for a phone with pairing open.
func (l *Link) BeginPairing() {
	l.do(func() {
		l.wantPair = true
		l.resetPairing()
		l.setState(State{Phase: PhasePairing, Hint: pairHint})
		l.disconnect()
		l.scan()
	})
}

// ConfirmPairing says the code on this screen is the one on the phone.
func (l *Link) ConfirmPairing() {
	l.do(func() {
		if l.cand == nil || l.code == "" {
			return
		}
		l.localOk = true
		l.setState(State{Phase: PhasePairing, Code: l.code, Confirmed: true, Hint: "Now confirm on the phone."})
		l.sealed(proto.M("pair_ok"))
		l.finishPairing()
	})
}

// CancelPairing stops pairing; a phone paired before is looked for again.
func (l *Link) CancelPairing() {
	l.do(func() {
		l.wantPair = false
		l.resetPairing()
		l.disconnect()
		l.setState(l.idleState())
		l.scan()
	})
}

// Unpair forgets the phone.
func (l *Link) Unpair() {
	l.do(func() {
		if err := l.cfg.Keys.Delete(); err != nil {
			l.cfg.OnLog("couldn't remove the pairing key")
		}
		l.key = nil
		l.wantPair = false
		l.resetPairing()
		l.disconnect()
		l.setState(State{Phase: PhaseUnpaired})
	})
}

// Reset drops the connection and starts Bluetooth afresh: for after the computer woke, when the old connection is
// gone whether or not the system has said so yet.
func (l *Link) Reset() {
	l.do(func() {
		l.cfg.OnLog("starting Bluetooth afresh")
		l.disconnect()
		l.lost()
		l.stalled = 0
		go func() { l.cfg.Radio.Renew() }()
	})
}

// Send sends one message to the phone; dropped when the link isn't ready.
func (l *Link) Send(m proto.Msg) {
	l.do(func() {
		if l.state.Phase == PhaseReady {
			l.sealed(m)
		}
	})
}

// TrySend sends one message and reports whether it went out: false when the phone is out of reach, so
// a caller holding something the user typed can say so and keep it.
func (l *Link) TrySend(m proto.Msg) bool {
	done := make(chan bool, 1)
	l.do(func() {
		ok := l.state.Phase == PhaseReady
		if ok {
			l.sealed(m)
		}
		done <- ok
	})
	select {
	case ok := <-done:
		return ok
	case <-l.stop:
		return false
	}
}

// OpenChannel opens a Bluetooth data channel to the phone on the current connection (the phone said it listens
// on psm). The session's silence rules are off while one is open. Close the channel when done.
func (l *Link) OpenChannel(ctx context.Context, psm uint16) (io.ReadWriteCloser, error) {
	got := make(chan Pipe, 1)
	l.do(func() {
		if l.state.Phase == PhaseReady && l.pipe != nil {
			l.channels++
			got <- l.pipe
		} else {
			got <- nil
		}
	})
	var p Pipe
	select {
	case p = <-got:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if p == nil {
		return nil, errors.New("the phone isn't connected")
	}
	release := sync.OnceFunc(func() { l.do(func() { l.channels-- }) })
	o, ok := p.(ChannelOpener)
	if !ok {
		release()
		return nil, ErrNoChannel
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	c, err := o.OpenChannel(ctx, psm)
	if err != nil {
		release()
		return nil, err
	}
	return &channel{ReadWriteCloser: c, release: release, heard: func() { l.do(func() { l.lastHeard = time.Now() }) }}, nil
}

type channel struct {
	io.ReadWriteCloser
	release func()
	heard   func()
	mu      sync.Mutex
	last    time.Time
}

// traffic counts bytes moving on the channel as hearing the phone (at most once a second).
func (c *channel) traffic(n int) {
	if n <= 0 {
		return
	}
	c.mu.Lock()
	due := time.Since(c.last) > time.Second
	if due {
		c.last = time.Now()
	}
	c.mu.Unlock()
	if due {
		go c.heard()
	}
}

func (c *channel) Read(b []byte) (int, error) {
	n, err := c.ReadWriteCloser.Read(b)
	c.traffic(n)
	return n, err
}

func (c *channel) Write(b []byte) (int, error) {
	n, err := c.ReadWriteCloser.Write(b)
	c.traffic(n)
	return n, err
}

// SetDeadline passes deadlines through when the channel has them (a socket does).
func (c *channel) SetDeadline(t time.Time) error {
	if d, ok := c.ReadWriteCloser.(interface{ SetDeadline(time.Time) error }); ok {
		return d.SetDeadline(t)
	}
	return errors.ErrUnsupported
}

func (c *channel) Close() error { err := c.ReadWriteCloser.Close(); c.release(); return err }

// ---- connection ----

func (l *Link) idleState() State {
	if l.key == nil && !l.wantPair {
		return State{Phase: PhaseUnpaired}
	}
	return State{Phase: PhaseSearching}
}

func (l *Link) shouldRun() bool {
	return l.wantPair || (l.key != nil && l.state.Phase != PhaseNeedsRepair)
}

func (l *Link) powerChanged(p Power) {
	l.power = p
	switch p {
	case PowerOn:
		if l.state.Phase == PhaseOff {
			l.setState(l.idleState())
		}
		l.scan()
	case PowerOff:
		l.disconnect()
		l.setState(State{Phase: PhaseOff, Reason: "Bluetooth is off"})
	case PowerUnauthorized:
		l.disconnect()
		l.setState(State{Phase: PhaseOff, Reason: "GoobLink isn't allowed to use Bluetooth"})
	case PowerUnsupported:
		l.disconnect()
		l.setState(State{Phase: PhaseOff, Reason: "This computer has no Bluetooth LE"})
	}
}

func (l *Link) scan() {
	if l.power != PowerOn || !l.shouldRun() || l.pipe != nil || l.connecting {
		return
	}
	if why := l.cfg.Held(); why != "" {
		if l.state.Phase != PhaseHeld || l.state.Reason != why {
			l.cfg.OnLog("holding off: another app has the phone")
			l.setState(State{Phase: PhaseHeld, Reason: why})
		}
		l.after(3*time.Second, l.scan)
		return
	}
	if l.state.Phase == PhaseHeld {
		l.setState(State{Phase: PhaseSearching})
	}
	l.cfg.OnLog("scanning")
	l.gen++
	gen := l.gen
	ctx, cancel := context.WithCancel(l.ctx)
	l.connecting, l.cancelConn = true, cancel
	go func() {
		p, err := l.cfg.Radio.Connect(ctx, func() {
			l.do(func() {
				if gen != l.gen {
					return
				}
				l.cfg.OnLog("found the phone")
				if l.state.Phase == PhaseSearching {
					l.setState(State{Phase: PhaseConnecting})
				}
				l.armProve(gen)
			})
		})
		l.do(func() { l.connected(gen, p, err) })
	}()
}

func (l *Link) connected(gen int, p Pipe, err error) {
	if gen != l.gen {
		if p != nil {
			p.Close()
		}
		return
	}
	l.connecting, l.cancelConn = false, nil
	if err != nil {
		if l.ctx.Err() != nil {
			return
		}
		l.cfg.OnLog("connect failed")
		l.lost()
		return
	}
	l.cfg.OnLog(fmt.Sprintf("connected, packet %d", p.MaxWrite()))
	l.pipe = p
	l.framer.Reset()
	l.lastHeard, l.lastPing = time.Now(), time.Now()
	go func() {
		for piece := range p.Notifications() {
			l.do(func() { l.gotPiece(gen, piece) })
		}
		<-p.Done()
		l.do(func() {
			if gen == l.gen {
				l.cfg.OnLog("disconnected")
				l.lost()
			}
		})
	}()
	if w, ok := p.(ServiceWatcher); ok {
		go func() {
			for {
				select {
				case <-w.ServicesChanged():
					l.do(func() { l.servicesChanged(gen) })
				case <-p.Done():
					return
				}
			}
		}()
	}
	l.armProve(l.gen) // a radio that didn't report finding the phone: the budget runs from the ready pipe
	if l.wantPair {
		l.pairKey = proto.NewKey()
		l.raw(proto.PairCommit, proto.SHA256(proto.PublicBytes(l.pairKey)))
	} else {
		l.hello()
	}
}

// armProve starts the budget from finding the phone to a proven session (12 s, as the Swift app): one that runs
// out counts as a stalled attempt, and the second in a row starts Bluetooth afresh (seen after waking: the phone
// found again and again and no connection ever completing). The radio's own timeout is longer, so this one
// decides.
func (l *Link) armProve(gen int) {
	if l.proveTimer != nil {
		return
	}
	l.proveTimer = l.after(l.cfg.Timing.Prove, func() {
		if gen != l.gen || l.proven || l.cand != nil || l.wantPair {
			return
		}
		l.stalled++
		l.cfg.OnLog(fmt.Sprintf("connecting came to nothing (%d in a row)", l.stalled))
		l.disconnect()
		l.lost()
		if l.stalled >= 2 {
			l.stalled = 0
			go func() { l.cfg.Radio.Renew() }()
		}
	})
}

func (l *Link) hello() {
	l.nonce = proto.Random(16)
	l.raw(proto.Hello, l.nonce)
}

// disconnect ends the connection or the attempt, and forgets everything of it.
func (l *Link) disconnect() {
	if l.cancelConn != nil {
		l.cancelConn()
	}
	l.connecting, l.cancelConn = false, nil
	if l.pipe != nil {
		l.pipe.Close()
	}
	l.cleanup()
}

func (l *Link) cleanup() {
	l.gen++
	if l.proveTimer != nil {
		l.proveTimer.Stop()
		l.proveTimer = nil
	}
	l.pipe = nil
	l.queue, l.queued, l.offset, l.writing = nil, 0, 0, false
	l.probing, l.proven = time.Time{}, false
	l.framer.Reset()
	l.sealIn, l.sealOut = nil, nil
}

// lost: the connection is gone; look for the phone again.
func (l *Link) lost() {
	l.cleanup()
	if l.wantPair {
		hint := l.state.Hint
		if hint == "" {
			hint = pairHint
		}
		l.resetPairing()
		l.setState(State{Phase: PhasePairing, Hint: hint})
	} else if l.state.Phase != PhaseNeedsRepair && l.state.Phase != PhaseUnpaired && l.state.Phase != PhaseOff {
		l.setState(State{Phase: PhaseSearching})
	}
	l.after(l.cfg.Timing.Retry, l.scan)
}

func (l *Link) drop(why string) {
	l.cfg.OnLog(why)
	l.disconnect()
	l.lost()
}

func (l *Link) checkAlive() {
	if (l.pipe != nil || l.connecting) && l.cfg.Held() != "" {
		l.drop("another app has the phone")
		return
	}
	if l.pipe == nil || l.sealIn == nil {
		return
	}
	now := time.Now()
	if r, ok := l.pipe.(SignalReader); ok && l.proven {
		gen := l.gen
		go func() {
			ctx, cancel := context.WithTimeout(l.ctx, 3*time.Second)
			defer cancel()
			if v, err := r.RSSI(ctx); err == nil {
				l.do(func() {
					if gen == l.gen {
						l.emit(func() { l.cfg.OnSignal(v) })
					}
				})
			}
		}()
	}
	// A file crossing over a data channel keeps the radio busy: messages and their confirmations wait their turn
	// behind it, which is not the phone having gone away.
	t := l.cfg.Timing
	// While a data channel is open, GATT writes queue behind it and take longer to be confirmed. Only real traffic
	// (a message that decrypts, or bytes on the channel) counts as hearing the phone: a phone stalled mid-file is
	// silent like any other.
	if l.channels > 0 && l.writing {
		l.writeAt = now
	}
	silence := t.Silence
	if l.cand != nil {
		// Codes are on both screens: the user is comparing them. The phone keeps its pairing open two minutes.
		silence = max(silence, pairWindow)
	}
	switch {
	case !l.probing.IsZero() && now.Sub(l.probing) > t.Probe:
		l.drop("no answer after the phone's services changed")
	case l.writing && now.Sub(l.writeAt) > t.Write:
		l.drop("write never confirmed")
	case now.Sub(l.lastHeard) > silence:
		l.drop("phone went silent")
	case l.state.Phase == PhaseReady && now.Sub(l.lastPing) > t.Ping:
		l.lastPing = now
		l.sealed(proto.M("ping"))
	}
}

func (l *Link) servicesChanged(gen int) {
	if gen != l.gen {
		return
	}
	if l.sealIn == nil {
		l.drop("phone's service went away")
		return
	}
	l.cfg.OnLog("phone's services changed: checking")
	l.probing = time.Now()
	// A piece in flight stays in flight: the radio writes it again once the service is found again (or fails it),
	// so nothing is skipped and the frame stream stays whole.
	l.lastPing = time.Now()
	l.sealed(proto.M("ping"))
	l.pump()
}

// ---- receiving ----

func (l *Link) gotPiece(gen int, piece []byte) {
	if gen != l.gen {
		return
	}
	// Not yet a sign of life: anything nearby can send bytes. Only a message that decrypts counts.
	frames, err := l.framer.Feed(piece)
	if err != nil {
		l.drop("bad frame from the phone")
		return
	}
	for _, f := range frames {
		if gen != l.gen {
			return // a frame ended the connection
		}
		l.frame(f)
	}
}

func (l *Link) frame(f proto.Frame) {
	if f.Type != proto.Data {
		l.cfg.OnLog(fmt.Sprintf("frame %d (%d bytes)", f.Type, len(f.Body)))
	}
	switch f.Type {
	case proto.PairKey:
		if !l.wantPair || l.pairKey == nil || l.cand != nil {
			return
		}
		shared, err := proto.ECDH(l.pairKey, f.Body)
		if err != nil {
			return
		}
		mine := proto.PublicBytes(l.pairKey)
		l.raw(proto.PairReveal, mine)
		l.cand = proto.LongTermKey(shared, mine, f.Body)
		l.code = proto.PairCode(shared, mine, f.Body)
		l.setState(State{Phase: PhasePairing, Code: l.code})
		l.hello()
	case proto.HelloAck:
		k := l.cand
		if k == nil {
			k = l.key
		}
		if len(f.Body) != 16 || k == nil || l.nonce == nil {
			return
		}
		toPhone, fromPhone := proto.SessionKeys(k, l.nonce, f.Body)
		l.nonce = nil // one answer per greeting
		l.lastHeard, l.lastPing = time.Now(), time.Now()
		l.sealOut, _ = proto.NewSealer(toPhone)
		l.sealIn, _ = proto.NewSealer(fromPhone)
		l.sealed(proto.M("hi", "name", l.cfg.Name(), "v", 1))
		// Answering the greeting proves nothing (it takes no key). The phone is the phone once its first message
		// decrypts; until then this is not "connected", and the timer for a failed attempt keeps running.
		l.proven = false
		// While pairing, the next message comes only once the codes have been compared: no hurry then.
		if l.cand != nil && l.proveTimer != nil {
			l.proveTimer.Stop()
		}
	case proto.Data:
		if l.sealIn == nil {
			return
		}
		plain, err := l.sealIn.Open(f.Body)
		if err != nil {
			l.drop("a message from the phone didn't decrypt")
			return
		}
		m, err := proto.ParseMsg(plain)
		if err != nil {
			l.drop("a message from the phone wasn't JSON")
			return
		}
		l.lastHeard = time.Now()
		if !l.probing.IsZero() {
			l.probing = time.Time{}
			l.cfg.OnLog("session still up")
		}
		if !l.proven {
			l.proven = true
			l.badKeys, l.stalled = 0, 0
			if id, ok := l.pipe.(Identified); ok && id.Peer() != "" {
				l.knownPeer = id.Peer()
				if pr, ok := l.cfg.Radio.(Preferring); ok {
					pr.Prefer(l.knownPeer)
				}
			}
			if l.proveTimer != nil {
				l.proveTimer.Stop()
			}
			if l.cand == nil {
				l.setState(State{Phase: PhaseReady})
			}
		}
		if l.cand != nil {
			if m.T() == "pair_ok" {
				l.remoteOk = true
				l.finishPairing()
			}
			return
		}
		if t := m.T(); t != "pong" {
			l.cfg.OnLog("got " + t)
		}
		l.emit(func() { l.cfg.OnMessage(m) })
	case proto.Err:
		var e byte
		if len(f.Body) > 0 {
			e = f.Body[0]
		}
		switch {
		case e == proto.ErrNotPairing:
			l.disconnect()
			l.setState(State{Phase: PhasePairing, Hint: "Found the phone. Open GoobLink on it and tap Pair with a Mac."})
			l.after(2*time.Second, l.scan)
		case (e == proto.ErrBadKey || e == proto.ErrNotPaired) && l.countsAgainstKey():
			// The phone has no key for this computer (ERR 2), or a different one (ERR 3), and says so every time:
			// "pair again" rather than reconnecting every second for ever. ERR frames carry no proof of who sent
			// them, so only those from the phone's own peripheral count, three in a row.
			l.badKeys++
			if l.badKeys >= 3 {
				l.wantPair = false
				l.resetPairing()
				l.disconnect()
				l.setState(State{Phase: PhaseNeedsRepair})
				return
			}
			l.drop(fmt.Sprintf("phone said error %d", e))
		default:
			// Once can be a mix-up (a message caught mid-reconnect), or something that isn't the phone at all:
			// start over rather than give up on the pairing.
			l.drop(fmt.Sprintf("phone said error %d", e))
		}
	}
}

// countsAgainstKey: an error about the key counts only from the peripheral of the last proven session (or from
// anyone while there hasn't been one in this run, or where the radio can't tell peripherals apart).
func (l *Link) countsAgainstKey() bool {
	if l.knownPeer == "" {
		return true
	}
	id, ok := l.pipe.(Identified)
	return !ok || id.Peer() == l.knownPeer
}

// ---- pairing ----

func (l *Link) resetPairing() {
	l.pairKey, l.cand, l.code, l.localOk, l.remoteOk = nil, nil, "", false, false
}

func (l *Link) finishPairing() {
	if l.cand == nil || !l.localOk || !l.remoteOk {
		return
	}
	if err := l.cfg.Keys.Save(l.cand); err != nil {
		l.cfg.OnLog("couldn't store the pairing key")
	}
	l.key = l.cand
	l.wantPair = false
	l.resetPairing()
	l.setState(State{Phase: PhaseReady})
}

// ---- sending ----

func (l *Link) sealed(m proto.Msg) {
	if l.sealOut == nil {
		return
	}
	b, err := m.Encode()
	if err != nil || len(b) > proto.MaxMessage {
		l.cfg.OnLog("a message too large to send was dropped: " + m.T())
		return
	}
	// Room is checked before sealing: a sealed message that isn't sent would leave the nonce counter one ahead of
	// the phone's, and everything after it would fail to decrypt there.
	if l.queued+proto.HeaderSize+len(b)+proto.TagSize > maxQueued {
		l.cfg.OnLog("send queue full: a message was dropped: " + m.T())
		return
	}
	l.raw(proto.Data, l.sealOut.Seal(b))
}

func (l *Link) raw(typ byte, body []byte) {
	if l.pipe == nil {
		return
	}
	f := proto.NewFrame(typ, body)
	if l.queued+len(f) > maxQueued {
		if typ == proto.Data {
			// Can't happen after sealed's check; if it ever did, the stream is out of step: start over.
			l.drop("send queue full after sealing")
			return
		}
		l.cfg.OnLog("send queue full: a frame was dropped")
		return
	}
	l.queue = append(l.queue, f)
	l.queued += len(f)
	l.pump()
}

func (l *Link) pump() {
	if l.writing || l.pipe == nil || len(l.queue) == 0 {
		return
	}
	head := l.queue[0]
	n := max(20, l.pipe.MaxWrite())
	n = min(n, len(head)-l.offset)
	piece := head[l.offset : l.offset+n]
	l.writing, l.writeAt = true, time.Now()
	l.offset += n
	if l.offset >= len(head) {
		l.queue = l.queue[1:]
		l.queued -= len(head)
		l.offset = 0
	}
	l.writeSeq++
	gen, seq, p := l.gen, l.writeSeq, l.pipe
	go func() {
		err := p.Write(piece)
		l.do(func() {
			if gen != l.gen || seq != l.writeSeq {
				return
			}
			l.writing = false
			if err != nil {
				l.drop("write failed")
				return
			}
			l.pump()
		})
	}()
}
