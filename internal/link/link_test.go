package link_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"strings"
	"sync"
	"testing"
	"time"

	"gooblink/internal/link"
	"gooblink/internal/phonesim"
	"gooblink/internal/proto"
)

type memKeys struct {
	mu  sync.Mutex
	key []byte
}

func (k *memKeys) Load() ([]byte, error) { k.mu.Lock(); defer k.mu.Unlock(); return k.key, nil }
func (k *memKeys) Save(b []byte) error {
	k.mu.Lock()
	k.key = append([]byte(nil), b...)
	k.mu.Unlock()
	return nil
}
func (k *memKeys) Delete() error { k.mu.Lock(); k.key = nil; k.mu.Unlock(); return nil }
func (k *memKeys) get() []byte   { k.mu.Lock(); defer k.mu.Unlock(); return k.key }

var fast = link.Timing{Tick: 50 * time.Millisecond, Silence: 600 * time.Millisecond, Ping: 150 * time.Millisecond,
	Write: 500 * time.Millisecond, Prove: 400 * time.Millisecond, Probe: 300 * time.Millisecond, Retry: 50 * time.Millisecond}

type rig struct {
	t     *testing.T
	phone *phonesim.Phone
	keys  *memKeys
	l     *link.Link
	mu    sync.Mutex
	msgs  []proto.Msg
	logs  []string
	sig   []int
}

func newRig(t *testing.T, key []byte, opt phonesim.Options) *rig {
	t.Helper()
	if opt.Silence == 0 {
		opt.Silence = 2 * time.Second
	}
	r := &rig{t: t, phone: phonesim.New(opt), keys: &memKeys{key: key}}
	if key != nil {
		r.phone.SetKey(key)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); time.Sleep(20 * time.Millisecond) })
	r.l = link.New(link.Config{
		Radio: r.phone.Radio(), Keys: r.keys, Timing: fast, Name: func() string { return "Test Computer" },
		OnMessage: func(m proto.Msg) { r.mu.Lock(); r.msgs = append(r.msgs, m); r.mu.Unlock() },
		OnSignal:  func(v int) { r.mu.Lock(); r.sig = append(r.sig, v); r.mu.Unlock() },
		OnLog:     func(s string) { r.mu.Lock(); r.logs = append(r.logs, s); r.mu.Unlock() },
	})
	r.l.Run(ctx)
	return r
}

func (r *rig) got(t string) []proto.Msg {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []proto.Msg
	for _, m := range r.msgs {
		if m.T() == t {
			out = append(out, m)
		}
	}
	return out
}

func (r *rig) logged(s string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, l := range r.logs {
		if strings.Contains(l, s) {
			return true
		}
	}
	return false
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !f() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (r *rig) phase() link.Phase { return r.l.State().Phase }

func (r *rig) waitReady() {
	r.t.Helper()
	eventually(r.t, "ready", func() bool { return r.phase() == link.PhaseReady && r.phone.Ready() })
}

func TestPairingEndToEnd(t *testing.T) {
	r := newRig(t, nil, phonesim.Options{})
	if r.phase() != link.PhaseUnpaired {
		t.Fatalf("starts %s", r.phase())
	}
	r.phone.StartPairing()
	r.l.BeginPairing()
	eventually(t, "codes", func() bool { return r.l.State().Code != "" && r.phone.Code() != "" })
	if r.l.State().Code != r.phone.Code() {
		t.Fatalf("codes differ: %s %s", r.l.State().Code, r.phone.Code())
	}
	// Until both confirm, nothing but pair_ok is taken: the phone's hi and status don't arrive.
	r.l.ConfirmPairing()
	time.Sleep(100 * time.Millisecond)
	if r.phase() == link.PhaseReady || len(r.got("hi")) > 0 {
		t.Fatal("ready before the phone confirmed")
	}
	r.phone.ConfirmPairing()
	r.waitReady()
	if !bytes.Equal(r.keys.get(), r.phone.Key()) || len(r.keys.get()) != 32 {
		t.Fatal("keys differ after pairing")
	}
	eventually(t, "hi and status", func() bool { return len(r.got("hi")) > 0 && len(r.got("status")) > 0 })
	if r.got("hi")[0].Str("name") != "Test Phone" {
		t.Fatal("phone name")
	}
	if !r.l.Paired() {
		t.Fatal("not paired")
	}
	r.l.Unpair()
	eventually(t, "unpaired", func() bool { return r.phase() == link.PhaseUnpaired && r.keys.get() == nil })
}

func TestPairingNeedsThePhoneOpen(t *testing.T) {
	r := newRig(t, nil, phonesim.Options{})
	r.l.BeginPairing()
	eventually(t, "hint", func() bool { return strings.Contains(r.l.State().Hint, "Found the phone") })
	if rec := r.phone.Rec(); len(rec.Errors) == 0 || rec.Errors[0] != proto.ErrNotPairing {
		t.Fatalf("phone errors %v", rec.Errors)
	}
	// Opened on the phone afterwards: the next attempt pairs.
	r.phone.StartPairing()
	eventually(t, "code", func() bool { return r.l.State().Code != "" })
	r.l.CancelPairing()
	eventually(t, "unpaired", func() bool { return r.phase() == link.PhaseUnpaired })
}

func TestReconnectsWithStoredKeyAndPings(t *testing.T) {
	key := proto.Random(32)
	r := newRig(t, key, phonesim.Options{})
	r.waitReady()
	if n := r.phone.Received("hi"); len(n) == 0 || n[0].Str("name") != "Test Computer" {
		t.Fatalf("computer's hi: %v", n)
	}
	eventually(t, "pings answered", func() bool { return len(r.phone.Received("ping")) >= 3 })
	if r.phase() != link.PhaseReady {
		t.Fatal("dropped while pinging")
	}
	r.mu.Lock()
	gotSignal := len(r.sig) > 0
	r.mu.Unlock()
	if !gotSignal {
		t.Fatal("no signal readings")
	}
	// The phone walks off and comes back.
	r.phone.SetInRange(false)
	eventually(t, "searching", func() bool { return r.phase() == link.PhaseSearching })
	r.phone.SetInRange(true)
	r.waitReady()
}

func TestSilentPhoneIsDropped(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	r.phone.Freeze() // radio link up, app answers nothing
	eventually(t, "silence noticed", func() bool { return r.logged("phone went silent") })
}

func TestServicesChanged(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	r.phone.ChangeServices()
	eventually(t, "check", func() bool { return r.logged("session still up") })
	if r.phase() != link.PhaseReady {
		t.Fatal("dropped on a services change the phone answered")
	}
	r.phone.Freeze()
	r.phone.ChangeServices()
	eventually(t, "probe timeout", func() bool { return r.logged("no answer after the phone's services changed") })
}

// dataTamper applies f to the phone's next DATA frame only.
func dataTamper(f func(frame []byte) [][]byte) func([]byte) [][]byte {
	var mu sync.Mutex
	done := false
	return func(frame []byte) [][]byte {
		mu.Lock()
		defer mu.Unlock()
		if done || frame[4] != proto.Data {
			return [][]byte{frame}
		}
		done = true
		return f(frame)
	}
}

func TestReplayFromPhoneDropsTheSession(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	r.phone.Tamper(dataTamper(func(f []byte) [][]byte { return [][]byte{f, f} }))
	r.phone.SetBattery(55, true)
	eventually(t, "drop", func() bool { return r.logged("didn't decrypt") })
	n := 0
	for _, m := range r.got("status") {
		if m.Int("battery", 0) == 55 {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("replayed status delivered %d times", n)
	}
	r.phone.Tamper(nil)
	r.waitReady() // and it comes back with fresh keys
}

func TestReorderedFromPhoneIsRefused(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	var held []byte
	var mu sync.Mutex
	swapped := false
	r.phone.Tamper(func(f []byte) [][]byte {
		mu.Lock()
		defer mu.Unlock()
		if f[4] != proto.Data || swapped {
			return [][]byte{f}
		}
		if held == nil {
			held = f
			return nil
		}
		swapped = true
		return [][]byte{f, held}
	})
	r.phone.SetBattery(41, false)
	r.phone.SetBattery(42, false)
	eventually(t, "drop", func() bool { return r.logged("didn't decrypt") })
	for _, m := range r.got("status") {
		if b := m.Int("battery", 0); b == 41 || b == 42 {
			t.Fatalf("an out-of-order message was delivered (%d)", b)
		}
	}
}

func TestTamperedFromPhoneIsRefused(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	r.phone.Tamper(dataTamper(func(f []byte) [][]byte {
		c := append([]byte(nil), f...)
		c[len(c)-20] ^= 0x40
		return [][]byte{c}
	}))
	r.phone.SetBattery(33, false)
	eventually(t, "drop", func() bool { return r.logged("didn't decrypt") })
	for _, m := range r.got("status") {
		if m.Int("battery", 0) == 33 {
			t.Fatal("tampered message delivered")
		}
	}
}

func TestWrongKeyEndsInNeedsRepair(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.phone.SetKey(proto.Random(32)) // the phone was paired again with another computer
	eventually(t, "needs repair", func() bool { return r.phase() == link.PhaseNeedsRepair })
	if rec := r.phone.Rec(); len(rec.Errors) != 3 || len(rec.Messages) != 0 {
		t.Fatalf("errors %v, messages %d", rec.Errors, len(rec.Messages))
	}
	if len(r.msgs) != 0 {
		t.Fatal("computer took a message under the wrong key")
	}
	// It stays put: no more attempts.
	n := len(r.phone.FramesFromComputer())
	time.Sleep(300 * time.Millisecond)
	if len(r.phone.FramesFromComputer()) != n {
		t.Fatal("kept trying after needs-repair")
	}
}

func TestPhoneWithoutKeySaysNotPaired(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.phone.SetKey(nil)
	eventually(t, "err 2", func() bool { e := r.phone.Rec().Errors; return len(e) > 0 && e[0] == proto.ErrNotPaired })
	if r.phase() == link.PhaseReady {
		t.Fatal("ready with a phone that has no key")
	}
}

func TestReplayFromComputerIsRefusedByPhone(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	r.l.Send(proto.M("ring", "on", true))
	eventually(t, "ringing", func() bool { return r.phone.Rec().Ringing })
	// DATA frame k from the computer is the k-th message the phone took: find the ring's own frame.
	var data [][]byte
	for _, f := range r.phone.FramesFromComputer() {
		if f[4] == proto.Data {
			data = append(data, f)
		}
	}
	idx := -1
	for i, m := range r.phone.Rec().Messages {
		if m.T() == "ring" {
			idx = i
		}
	}
	before := len(r.phone.Received("ring"))
	r.phone.StopRinging()
	r.phone.Replay(data[idx])
	eventually(t, "err 3", func() bool { e := r.phone.Rec().Errors; return len(e) > 0 && e[len(e)-1] == proto.ErrBadKey })
	if len(r.phone.Received("ring")) != before || r.phone.Rec().Ringing {
		t.Fatal("replayed command acted on")
	}
}

func TestOversizedAndGarbageInput(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	// A frame claiming 2 GiB: dropped at once, nothing allocated.
	r.phone.Inject([]byte{0x7f, 0xff, 0xff, 0xff, proto.Data})
	eventually(t, "bad frame", func() bool { return r.logged("bad frame") })
	r.waitReady()
	// Junk frames of unknown types before any session are ignored, not fatal.
	r.phone.Inject(proto.NewFrame(99, []byte("junk")))
	time.Sleep(100 * time.Millisecond)
	if r.phase() != link.PhaseReady {
		t.Fatal("unknown frame type dropped the session")
	}
	// A message over the frame limit isn't sent, and the session goes on.
	big := strings.Repeat("x", proto.MaxFrame)
	r.l.Send(proto.M("clip", "text", big))
	eventually(t, "refused to send", func() bool { return r.logged("too large") })
	r.l.Send(proto.M("ring", "on", true))
	eventually(t, "still works", func() bool { return r.phone.Rec().Ringing })
	// A large message that fits crosses in many pieces, each within one packet.
	text := strings.Repeat("0123456789", 30000)
	r.l.Send(proto.M("clip", "text", text))
	eventually(t, "large clip", func() bool { return r.phone.Clipboard() == text })
}

func TestPhoneRefusesOversizedWrites(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	// The computer's own stream claiming an oversized frame: the phone drops the connection, as BleLink does.
	var hdr [5]byte
	binary.BigEndian.PutUint32(hdr[:], proto.MaxFrame+1)
	r.phone.Replay(hdr[:])
	eventually(t, "reconnect", func() bool { return r.logged("disconnected") })
	r.waitReady()
}

func TestUnprovenPeerNeverBecomesReady(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	// Something answers the greeting but can't produce a message under the key.
	r.phone.Tamper(func(f []byte) [][]byte {
		if f[4] == proto.Data {
			return [][]byte{proto.NewFrame(proto.Data, proto.Random(40))}
		}
		return [][]byte{f}
	})
	time.Sleep(500 * time.Millisecond)
	if r.phase() == link.PhaseReady || len(r.msgs) != 0 {
		t.Fatal("an unproven peer was taken for the phone")
	}
}

func TestStalledConnectionIsAbandoned(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.phone.Freeze() // connects, never answers the greeting
	eventually(t, "abandoned", func() bool { return r.logged("connecting came to nothing") })
}

func TestBluetoothOff(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	r.phone.SetComputerBluetooth(link.PowerOff)
	eventually(t, "off", func() bool { return r.phase() == link.PhaseOff })
	r.phone.SetComputerBluetooth(link.PowerOn)
	r.waitReady()
}

func TestSlowRadio(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{WriteDelay: 2 * time.Millisecond, MTU: 23})
	r.waitReady()
	text := strings.Repeat("y", 3000)
	r.l.Send(proto.M("clip", "text", text))
	eventually(t, "clip over 20-byte packets", func() bool { return r.phone.Clipboard() == text })
}

// Review 2: a services change opens a real gap in which writes can't go through; what is sent meanwhile waits and
// arrives whole, in order, and the session stays up.
func TestServicesChangeGapLosesNothing(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{ServiceGap: 150 * time.Millisecond, MTU: 23})
	r.waitReady()
	for i := 0; i < 5; i++ {
		r.phone.ChangeServices()
		text := strings.Repeat(string(rune('a'+i)), 400) // many 20-byte pieces, some in flight when the gap opens
		r.l.Send(proto.M("clip", "text", text))
		eventually(t, "clip after the change", func() bool { return r.phone.Clipboard() == text })
	}
	if r.logged("disconnected") || r.logged("write never confirmed") || len(r.phone.Rec().Errors) != 0 {
		t.Fatal("a services change cost the session")
	}
}

// Review 4: a full send queue drops whole messages before they are sealed, so the phone's counter stays in step.
func TestFullQueueKeepsCountersInStep(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{WriteDelay: time.Millisecond, MTU: 23, Silence: 20 * time.Second})
	r.waitReady()
	big := strings.Repeat("z", 400_000)
	for i := 0; i < 14; i++ { // 5.6 MB into a 4 MiB queue
		r.l.Send(proto.M("clip", "text", big))
	}
	eventually(t, "queue full", func() bool { return r.logged("send queue full") })
	if len(r.phone.Rec().Errors) != 0 {
		t.Fatal("the phone couldn't decrypt after a drop")
	}
}

// Review 5: found but never connecting counts as stalled within 12 s of finding (here: Prove), and the second such
// attempt starts Bluetooth afresh.
func TestFoundButStuckRenews(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{FoundButStuck: true})
	eventually(t, "renewed", func() bool { return r.phone.Renews() >= 1 })
	if !r.logged("connecting came to nothing (2 in a row)") {
		t.Fatal("renewed without two stalls")
	}
	r.waitReady() // Renew cleared the stuck radio
}

// Review 8: callbacks may call back into the link, however many there are, and Send before Run doesn't panic.
func TestCallbacksMaySendWithoutDeadlock(t *testing.T) {
	early := link.New(link.Config{Radio: phonesim.New(phonesim.Options{}).Radio(), Keys: &memKeys{}})
	early.Send(proto.M("ping")) // before Run: queued, no panic
	r := &rig{t: t, phone: phonesim.New(phonesim.Options{Silence: 10 * time.Second}), keys: &memKeys{key: proto.Random(32)}}
	r.phone.SetKey(r.keys.key)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var n sync.WaitGroup
	n.Add(6000)
	r.l = link.New(link.Config{Radio: r.phone.Radio(), Keys: r.keys, Timing: fast,
		OnMessage: func(m proto.Msg) {
			if m.T() == "apps" {
				r.l.TrySend(proto.M("ping"))
				n.Done()
			}
		}})
	r.l.Run(ctx)
	r.waitReady()
	go func() {
		for i := 0; i < 6000; i++ {
			r.phone.SendMsg(proto.M("apps", "list", []any{}))
		}
	}()
	done := make(chan struct{})
	go func() { n.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("deadlocked")
	}
}

// Review 10: the phone without a key (ERR 2) means pairing again, not reconnecting for ever.
func TestNotPairedEndsInNeedsRepair(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	r.phone.SetKey(nil)
	r.phone.SetInRange(false)
	r.phone.SetInRange(true)
	eventually(t, "needs repair", func() bool { return r.phase() == link.PhaseNeedsRepair })
	n := len(r.phone.FramesFromComputer())
	time.Sleep(300 * time.Millisecond)
	if len(r.phone.FramesFromComputer()) != n {
		t.Fatal("kept trying")
	}
}

// Review 10: something else advertising the service can't push the link to needs-repair: once the phone's own
// peripheral is known, key errors from another one don't count, and the radio is told to prefer the phone.
func TestImpostorCantForceRepair(t *testing.T) {
	r := newRig(t, proto.Random(32), phonesim.Options{})
	r.waitReady()
	if r.phone.Preferred() != "sim-phone" {
		t.Fatalf("radio told to prefer %q", r.phone.Preferred())
	}
	r.phone.SetPeer("impostor")
	r.phone.SetKey(proto.Random(32)) // answers ERR 3, as an impostor would
	r.phone.SetInRange(false)
	r.phone.SetInRange(true)
	eventually(t, "several refusals", func() bool { return len(r.phone.Rec().Errors) >= 5 })
	if r.phase() == link.PhaseNeedsRepair {
		t.Fatal("an impostor's errors forced needs-repair")
	}
}

// Review 10: pairing doesn't time out on silence while both screens show the code.
func TestPairingWaitsWhileComparingCodes(t *testing.T) {
	r := newRig(t, nil, phonesim.Options{Silence: 10 * time.Second})
	r.phone.StartPairing()
	r.l.BeginPairing()
	eventually(t, "code", func() bool { return r.l.State().Code != "" })
	time.Sleep(4 * fast.Silence) // the user is reading the codes
	if r.l.State().Phase != link.PhasePairing || r.l.State().Code == "" {
		t.Fatalf("pairing gave up: %+v", r.l.State())
	}
	r.phone.ConfirmPairing()
	r.l.ConfirmPairing()
	r.waitReady()
}

// Review 11: while another app has the phone the link neither scans nor connects, says why, and starts when it
// goes; one that appears while connected ends the session.
func TestHeldWhileTheOtherAppRuns(t *testing.T) {
	var mu sync.Mutex
	held := "The older GoobLink app is using the phone."
	key := proto.Random(32)
	phone := phonesim.New(phonesim.Options{})
	phone.SetKey(key)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	l := link.New(link.Config{Radio: phone.Radio(), Keys: &memKeys{key: key}, Timing: fast,
		Held: func() string { mu.Lock(); defer mu.Unlock(); return held }})
	l.Run(ctx)
	eventually(t, "held", func() bool { return l.State().Phase == link.PhaseHeld && l.State().Reason != "" })
	time.Sleep(300 * time.Millisecond)
	if phone.Connected() || len(phone.FramesFromComputer()) != 0 {
		t.Fatal("touched the phone while held")
	}
	mu.Lock()
	held = ""
	mu.Unlock()
	eventually(t, "ready once released", func() bool { return l.Ready() })
	mu.Lock()
	held = "again"
	mu.Unlock()
	eventually(t, "held again", func() bool { return l.State().Phase == link.PhaseHeld && !phone.Connected() })
}
