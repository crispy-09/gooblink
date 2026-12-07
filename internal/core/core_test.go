package core_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gooblink/internal/core"
	"gooblink/internal/heur"
	"gooblink/internal/link"
	"gooblink/internal/mirror"
	"gooblink/internal/phonesim"
	"gooblink/internal/platform"
	"gooblink/internal/proto"
)

// ---- fakes for the system ----

type notifier struct {
	mu      sync.Mutex
	posted  []core.Notice
	removed []string
}

func (n *notifier) Post(x core.Notice) error {
	n.mu.Lock()
	n.posted = append(n.posted, x)
	n.mu.Unlock()
	return nil
}
func (n *notifier) Remove(ids ...string) {
	n.mu.Lock()
	n.removed = append(n.removed, ids...)
	n.mu.Unlock()
}
func (n *notifier) find(id string) (core.Notice, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, p := range n.posted {
		if p.ID == id {
			return p, true
		}
	}
	return core.Notice{}, false
}
func (n *notifier) count() int { n.mu.Lock(); defer n.mu.Unlock(); return len(n.posted) }

type clipboard struct {
	mu        sync.Mutex
	seq       int64
	text      string
	concealed bool
	png       []byte
	// betweenReads runs once, after the next Concealed() (a copy landing between two reads of the clipboard).
	betweenReads func()
}

func (c *clipboard) Seq() int64 { c.mu.Lock(); defer c.mu.Unlock(); return c.seq }
func (c *clipboard) Text() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, c.png == nil
}
func (c *clipboard) Concealed() bool {
	c.mu.Lock()
	v, f := c.concealed, c.betweenReads
	c.betweenReads = nil
	c.mu.Unlock()
	if f != nil {
		f()
	}
	return v
}
func (c *clipboard) HasFiles() bool { return false }
func (c *clipboard) PNG() ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.png, c.png != nil
}
func (c *clipboard) SetText(s string) error {
	c.mu.Lock()
	c.text, c.png, c.concealed = s, nil, false
	c.seq++
	c.mu.Unlock()
	return nil
}
func (c *clipboard) SetPNG(b []byte) error {
	c.mu.Lock()
	c.png = b
	c.seq++
	c.mu.Unlock()
	return nil
}
func (c *clipboard) copy(s string, concealed bool) {
	c.SetText(s)
	c.mu.Lock()
	c.concealed = concealed
	c.mu.Unlock()
}
func (c *clipboard) get() string { c.mu.Lock(); defer c.mu.Unlock(); return c.text }

type screen struct {
	front   string
	mu      sync.Mutex
	locks   int
	onLock  func(bool)
	onSleep func()
	onWake  func()
}

func (s *screen) Lock() error {
	s.mu.Lock()
	s.locks++
	f := s.onLock
	s.mu.Unlock()
	if f != nil {
		go f(true)
	}
	return nil
}
func (s *screen) IdleSeconds() float64 { return 1 }
func (s *screen) FrontApp() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.front == "" {
		return "dev.example.editor"
	}
	return s.front
}
func (s *screen) Watch(onLock func(bool), onSleep, onWake func()) {
	s.mu.Lock()
	s.onLock, s.onSleep, s.onWake = onLock, onSleep, onWake
	s.mu.Unlock()
}
func (s *screen) sleep()     { s.mu.Lock(); f := s.onSleep; s.mu.Unlock(); f() }
func (s *screen) wake()      { s.mu.Lock(); f := s.onWake; s.mu.Unlock(); f() }
func (s *screen) count() int { s.mu.Lock(); defer s.mu.Unlock(); return s.locks }
func (s *screen) userLocks() {
	s.mu.Lock()
	f := s.onLock
	s.mu.Unlock()
	f(true)
}
func (s *screen) unlock() {
	s.mu.Lock()
	f := s.onLock
	s.mu.Unlock()
	f(false)
}

type system struct{ downloads string }

func (s system) ComputerName() string       { return "Test Computer" }
func (s system) Battery() (int, bool, bool) { return 80, true, true }
func (s system) RunShortcut(string) error   { return nil }
func (s system) OpenURL(string) error       { return nil }
func (s system) MarkDownloaded(string)      {}
func (s system) Downloads() string          { return s.downloads }

type banners struct{ list []heur.Banner }

func (b banners) Allowed() bool          { return true }
func (b banners) Ask()                   {}
func (b banners) Current() []heur.Banner { return b.list }

// media is one fake source.
type media struct {
	mu       sync.Mutex
	state    core.ComputerMedia
	cmds     []string
	played   [][]core.QueueItem
	start    int
	pos      float64
	upcoming int // songs up next (0: one, "Song B")
	changes  chan struct{}
}

func newMedia() *media {
	return &media{changes: make(chan struct{}, 8), state: core.ComputerMedia{Source: "dev.goob.testsource", App: "Test source",
		Title: "Song A", Artist: "Artist A", Album: "Album A", Duration: 200, Position: 10, At: time.Now(), Playing: true, Rate: 1, ArtID: "art1"}}
}
func (m *media) Sources() []core.SourceInfo {
	m.mu.Lock()
	defer m.mu.Unlock()
	return []core.SourceInfo{{ID: "dev.goob.testsource", Name: "Test source", Playing: m.state.Playing, PlayItems: true}}
}
func (m *media) State(string) (core.ComputerMedia, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, true
}
func (m *media) Command(_, cmd string, v float64) error {
	m.mu.Lock()
	m.cmds = append(m.cmds, fmt.Sprintf("%s %g", cmd, v))
	if cmd == "pause" {
		m.state.Playing = false
	}
	m.mu.Unlock()
	return nil
}
func (m *media) Artwork(string, string) ([]byte, error) { return []byte("jpeg"), nil }
func (m *media) Upcoming(string) []core.QueueItem {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.upcoming > 0 {
		out := make([]core.QueueItem, m.upcoming)
		for i := range out {
			out[i] = core.QueueItem{Title: fmt.Sprintf("Song %d", i+2)}
		}
		return out
	}
	return []core.QueueItem{{Title: "Song B", Artist: "Artist B"}}
}
func (m *media) PlayItems(_ string, items []core.QueueItem, start int, pos float64, _ bool) error {
	m.mu.Lock()
	m.played = append(m.played, items)
	m.start, m.pos = start, pos
	m.mu.Unlock()
	return nil
}
func (m *media) Changes() <-chan struct{} { return m.changes }
func (m *media) commands() []string       { m.mu.Lock(); defer m.mu.Unlock(); return slices.Clone(m.cmds) }

type keys struct{ k []byte }

func (k *keys) Load() ([]byte, error) { return k.k, nil }
func (k *keys) Save(b []byte) error   { k.k = b; return nil }
func (k *keys) Delete() error         { k.k = nil; return nil }

// ---- the rig ----

type rig struct {
	phone *phonesim.Phone
	c     *core.Core
	prefs *core.MemPrefs
	notes *notifier
	clip  *clipboard
	scr   *screen
	media *media
	theme *suiteTheme
	dl    string
}

// suiteTheme stands in for the shared theme file (GoobKit's go/theme).
type suiteTheme struct {
	mu sync.Mutex
	c  core.SuiteColour
}

func (s *suiteTheme) get() core.SuiteColour  { s.mu.Lock(); defer s.mu.Unlock(); return s.c }
func (s *suiteTheme) set(c core.SuiteColour) { s.mu.Lock(); s.c = c; s.mu.Unlock() }

func newRig(t *testing.T, set map[string]any) *rig {
	t.Helper()
	return newRigWith(t, set, phonesim.Options{Silence: 10 * time.Second}, nil)
}

func newRigWith(t *testing.T, set map[string]any, opt phonesim.Options, wifi platform.WiFi, mirrorer ...core.Mirrorer) *rig {
	t.Helper()
	key := proto.Random(32)
	r := &rig{phone: phonesim.New(opt), prefs: core.NewMemPrefs(), notes: &notifier{},
		clip: &clipboard{seq: 1}, scr: &screen{}, media: newMedia(), theme: &suiteTheme{c: core.SuiteColour{Seed: "#3a6ea5", Tint: true}}, dl: t.TempDir()}
	r.phone.SetKey(key)
	for k, v := range set {
		r.prefs.Set(k, v)
	}
	r.c = core.New(core.Config{
		Radio: r.phone.Radio(), Keys: &keys{key},
		Timing: link.Timing{Tick: 100 * time.Millisecond, Silence: 5 * time.Second, Ping: time.Second, Write: 2 * time.Second,
			Prove: time.Second, Probe: time.Second, Retry: 50 * time.Millisecond},
		Prefs: r.prefs, Notifier: r.notes, Clipboard: r.clip, Screen: r.scr, System: system{r.dl},
		Banners: banners{[]heur.Banner{{App: "Chat", Title: "Sam", Body: "this one is on the computer already", All: "Chat, Sam, this one is on the computer already"}}},
		Media:   r.media, Temp: t.TempDir(), Icons: t.TempDir(),
		Addresses: func() []string { return []string{"127.0.0.1"} },
		ClipEvery: 50 * time.Millisecond,
		WiFi:      wifi,
		Mirror:    firstOr(mirrorer),
		Theme:     r.theme.get,
	})
	r.prefs.On = r.c.SettingChanged
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r.c.Start(ctx)
	r.wait(t, "ready", func() bool { return r.c.Link().Ready() && r.phone.Ready() })
	return r
}

func (r *rig) wait(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("waited in vain for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (r *rig) sent(t string) []proto.Msg { return r.phone.Received(t) }

// ---- notifications ----

func TestNotificationsInDismissReplyActOpen(t *testing.T) {
	r := newRig(t, nil)
	r.phone.Post(phonesim.Notif{Key: "k1", Pkg: "dev.example.chat", App: "Chat", Title: "Alex", Text: "Lunch?", CanReply: true, Actions: []string{"Mark read"}})
	r.wait(t, "banner", func() bool { _, ok := r.notes.find("phone.k1"); return ok })
	n, _ := r.notes.find("phone.k1")
	if n.Title != "Alex" || n.Body != "Lunch?" || !n.Reply || len(n.Actions) != 1 || !n.Sound {
		t.Fatalf("banner %+v", n)
	}
	if s := r.c.Snapshot(); len(s.Notifs) != 1 || s.Notifs[0].Actions[0].Title != "Mark read" || !s.Notifs[0].CanReply {
		t.Fatalf("list %+v", s.Notifs)
	}
	r.c.Respond("phone.k1", "reply", "Yes")
	r.c.Respond("phone.k1", "Mark read", "")
	r.c.Respond("phone.k1", "", "")
	r.wait(t, "reply, action, open", func() bool {
		rec := r.phone.Rec()
		return len(rec.Replies) == 1 && len(rec.Actions) == 1 && len(rec.Opened) == 1
	})
	if rec := r.phone.Rec(); rec.Replies[0] != [2]string{"k1", "Yes"} || rec.Actions[0] != "k1#0" {
		t.Fatalf("%+v %+v", rec.Replies, rec.Actions)
	}
	r.c.Dismiss("k1")
	r.wait(t, "dismissed", func() bool { return len(r.phone.Rec().Dismissed) == 1 && len(r.phone.Active()) == 0 })
	if len(r.c.Snapshot().Notifs) != 0 {
		t.Fatal("still listed")
	}
	if len(r.phone.Rec().Dials) != 0 {
		t.Fatal("dialled")
	}
}

func TestNotificationRemovedOnPhone(t *testing.T) {
	r := newRig(t, nil)
	r.phone.Post(phonesim.Notif{Key: "k2", Pkg: "dev.example.mail", App: "Mail", Title: "Hi", Text: "There"})
	r.wait(t, "banner", func() bool { _, ok := r.notes.find("phone.k2"); return ok })
	r.phone.Remove("k2")
	r.wait(t, "removed", func() bool {
		r.notes.mu.Lock()
		defer r.notes.mu.Unlock()
		return slices.Contains(r.notes.removed, "phone.k2")
	})
	if len(r.c.Snapshot().Notifs) != 0 {
		t.Fatal("still listed")
	}
}

func TestBlockedHiddenCodesAndDuplicates(t *testing.T) {
	r := newRig(t, map[string]any{"blocked": []string{"dev.example.noisy"}, "hideContent": true})
	r.phone.Post(phonesim.Notif{Key: "b", Pkg: "dev.example.noisy", App: "Noisy", Title: "x", Text: "y"})
	r.phone.Post(phonesim.Notif{Key: "dup", Pkg: "dev.example.chat", App: "Chat", Title: "Sam", Text: "this one is on the computer already"})
	r.phone.Post(phonesim.Notif{Key: "code", Pkg: "dev.example.bank", App: "Bank", Title: "Bank", Text: "Your verification code is 482913"})
	r.wait(t, "code banner", func() bool { _, ok := r.notes.find("phone.code"); return ok })
	n, _ := r.notes.find("phone.code")
	// Review 10: with content hidden the code is neither in the text nor on the button, and the button copies it.
	if n.Body != "New notification" || !slices.Contains(n.Actions, "Copy Code") || strings.Contains(fmt.Sprint(n), "482913") {
		t.Fatalf("%+v", n)
	}
	r.c.Respond("phone.code", "Copy Code", "")
	r.wait(t, "code copied", func() bool { return r.clip.get() == "482913" })
	time.Sleep(1500 * time.Millisecond) // the duplicate check waits 1.2 s
	if _, ok := r.notes.find("phone.b"); ok {
		t.Fatal("blocked app shown")
	}
	if _, ok := r.notes.find("phone.dup"); ok {
		t.Fatal("shown twice")
	}
	r.c.Respond("phone.code", "Copy 482913", "")
	if r.clip.get() != "482913" {
		t.Fatal("code not copied")
	}
}

func TestQuietWhenPhoneDND(t *testing.T) {
	r := newRig(t, nil)
	r.phone.SetDND(true)
	r.wait(t, "dnd", func() bool { return r.c.Snapshot().DND })
	r.phone.Post(phonesim.Notif{Key: "q", Pkg: "dev.example.chat", App: "Chat", Title: "A", Text: "B"})
	r.wait(t, "banner", func() bool { _, ok := r.notes.find("phone.q"); return ok })
	if n, _ := r.notes.find("phone.q"); n.Sound {
		t.Fatal("sound while the phone is in Do Not Disturb")
	}
}

// ---- clipboard ----

func TestClipboardBothWays(t *testing.T) {
	r := newRig(t, nil)
	r.clip.copy("from the computer", false)
	r.wait(t, "phone has it", func() bool { return r.phone.Clipboard() == "from the computer" })
	r.clip.copy("a password", true)
	r.phone.Copy("from the phone")
	r.wait(t, "computer has it", func() bool { return r.clip.get() == "from the phone" })
	time.Sleep(900 * time.Millisecond)
	if n := len(r.sent("clip")); n != 1 {
		t.Fatalf("%d clips sent (the concealed one or an echo went out)", n)
	}
	r.prefs.Set("clipToPhone", false)
	r.clip.copy("not sent", false)
	time.Sleep(900 * time.Millisecond)
	if r.phone.Clipboard() == "not sent" {
		t.Fatal("sent with the switch off")
	}
}

func TestClipboardWaitsForSleepingPhone(t *testing.T) {
	r := newRig(t, nil)
	r.phone.SetAwake(false)
	r.wait(t, "asleep", func() bool { return !r.c.Snapshot().Awake })
	r.clip.copy("waited", false)
	time.Sleep(900 * time.Millisecond)
	if r.phone.Clipboard() == "waited" {
		t.Fatal("sent to a sleeping phone")
	}
	r.phone.SetAwake(true)
	r.wait(t, "delivered on waking", func() bool { return r.phone.Clipboard() == "waited" })
	if m := r.sent("clip"); m[len(m)-1].Int("age", 0) <= 0 {
		t.Fatal("no age")
	}
}

// ---- status, ring, Do Not Disturb, lock ----

func TestStatusRingDND(t *testing.T) {
	r := newRig(t, nil)
	r.phone.SetBattery(9, false)
	r.wait(t, "battery", func() bool { return r.c.Snapshot().Battery == 9 })
	r.wait(t, "low battery notice", func() bool { _, ok := r.notes.find("local.battery"); return ok })
	if st := r.sent("status"); len(st) == 0 || st[0].Int("battery", 0) != 80 {
		t.Fatal("computer's battery not sent")
	}
	r.c.Ring(true)
	r.wait(t, "ringing", func() bool { return r.phone.Rec().Ringing })
	r.phone.StopRinging()
	r.wait(t, "stopped", func() bool { return !r.c.Snapshot().Ringing })
	r.c.SetPhoneDND(true)
	r.wait(t, "dnd on", func() bool { return r.phone.DND() && r.c.Snapshot().DND })
	r.c.SilenceCall()
	r.c.LockPhone()
	r.wait(t, "silence, lock", func() bool { return r.phone.Rec().Silenced == 1 && r.phone.Rec().Locks == 1 })
}

func TestPhoneLocksComputer(t *testing.T) {
	r := newRig(t, nil)
	r.phone.LockMac()
	r.wait(t, "locked", func() bool { return r.scr.count() == 1 })
	r.prefs.Set("phoneCanLockMac", false)
	r.phone.LockMac()
	time.Sleep(300 * time.Millisecond)
	if r.scr.count() != 1 {
		t.Fatal("locked with the switch off")
	}
}

func TestLockPhoneWithComputer(t *testing.T) {
	r := newRig(t, map[string]any{"lockPhoneWithMac": true})
	r.scr.userLocks()
	r.wait(t, "phone locked", func() bool { return r.phone.Rec().Locks == 1 })
}

func TestLockWhenSignalWeak(t *testing.T) {
	r := newRig(t, map[string]any{"lockWhenAway": true, "lockDelay": 5, "lockLevel": -80})
	r.phone.SetRSSI(-60)
	r.wait(t, "signal", func() bool { s := r.c.Snapshot().Signal; return s != nil && *s > -70 })
	r.phone.SetRSSI(-95)
	r.wait(t, "queue asked when parting", func() bool { return len(r.sent("queue_req")) > 0 && len(r.sent("mac_snap")) > 0 })
	time.Sleep(3 * time.Second)
	if r.scr.count() != 0 {
		t.Fatal("locked before the delay")
	}
	r.wait(t, "locked", func() bool { return r.scr.count() == 1 })
}

func TestLockWhenLinkDrops(t *testing.T) {
	r := newRig(t, map[string]any{"lockWhenAway": true, "lockDelay": 5, "lockBySignal": false})
	r.phone.SetInRange(false)
	r.wait(t, "down", func() bool { return !r.c.Link().Ready() })
	r.wait(t, "locked", func() bool { return r.scr.count() == 1 })
}

func TestComingBackInTimeDoesNotLock(t *testing.T) {
	r := newRig(t, map[string]any{"lockWhenAway": true, "lockDelay": 5, "lockBySignal": false})
	r.phone.SetInRange(false)
	r.wait(t, "down", func() bool { return !r.c.Link().Ready() })
	r.phone.SetInRange(true)
	r.wait(t, "back", func() bool { return r.c.Link().Ready() })
	time.Sleep(5 * time.Second)
	if r.scr.count() != 0 {
		t.Fatal("locked although the phone came back")
	}
}

// ---- music ----

func TestComputerMusicOnPhone(t *testing.T) {
	r := newRig(t, nil)
	r.wait(t, "media on the phone", func() bool {
		m := r.phone.Rec().MacMedia
		return m != nil && m.Str("title") == "Song A" && m.Str("artData") != ""
	})
	if m := r.phone.Rec().MacMedia; m.Int("dur", 0) != 200000 || len(m.List("sessions")) != 1 {
		t.Fatalf("%v", m)
	}
	r.phone.ControlMac("next")
	r.phone.ControlMac("seek", "pos", 30000)
	r.wait(t, "commands", func() bool { return len(r.media.commands()) == 2 })
	if c := r.media.commands(); c[0] != "next 0" || c[1] != "seek 30" {
		t.Fatal(c)
	}
	r.prefs.Set("phoneControlsMac", false)
	r.phone.ControlMac("pause")
	time.Sleep(300 * time.Millisecond)
	if len(r.media.commands()) != 2 {
		t.Fatal("obeyed with the switch off")
	}
	r.prefs.Set("sendMacMedia", false)
	r.wait(t, "cleared on the phone", func() bool { return r.phone.Rec().MacMedia == nil })
}

func phoneSong(playing bool) proto.Msg {
	return proto.M("media", "pkg", "dev.example.player", "app", "Player", "title", "Phone Song", "artist", "Phone Artist",
		"dur", 180000, "pos", 60000, "playing", playing, "rate", 1.0, "art", "", "search", true, "queue", true,
		"sessions", []any{map[string]any{"pkg": "dev.example.player", "app": "Player", "playing": playing}})
}

func TestPhoneMusicAndHandOver(t *testing.T) {
	r := newRig(t, nil)
	r.phone.SetMedia(phoneSong(true))
	r.wait(t, "phone media", func() bool { m := r.c.Snapshot().PhoneMedia; return m != nil && m.Title == "Phone Song" })
	r.c.PhoneCommand("pause", 0, "")
	r.wait(t, "mcmd", func() bool { return len(r.phone.Rec().MediaCmds) == 1 })
	// To this computer, with the phone's queue: the source gets the song and its queue from where the phone is.
	r.c.MoveToComputer()
	r.wait(t, "played here", func() bool { r.media.mu.Lock(); defer r.media.mu.Unlock(); return len(r.media.played) == 1 })
	r.media.mu.Lock()
	items, pos := r.media.played[0], r.media.pos
	r.media.mu.Unlock()
	if items[0].Title != "Phone Song" || pos < 59 || pos > 62 {
		t.Fatalf("%+v at %v", items, pos)
	}
	r.wait(t, "phone paused", func() bool {
		c := r.phone.Rec().MediaCmds
		return len(c) == 2 && c[1].Str("cmd") == "pause"
	})
	// To the phone: the phone's player is asked for the song by name, with what is up next here.
	r.c.MoveToPhone()
	r.wait(t, "playsearch", func() bool {
		c := r.phone.Rec().MediaCmds
		return len(c) == 3 && c[2].Str("cmd") == "playsearch"
	})
	ps := r.phone.Rec().MediaCmds[2]
	if ps.Str("title") != "Song A" || len(ps.List("queue")) != 1 || ps.Str("pkg") != "dev.example.player" {
		t.Fatalf("%v", ps)
	}
	if len(r.sent("mqueue")) != 0 {
		t.Fatal("mqueue sent for a short queue")
	}
	// Once the phone plays it, the computer pauses.
	m := phoneSong(true)
	m["title"] = "Song A"
	r.phone.SetMedia(m)
	r.wait(t, "computer paused", func() bool { return slices.Contains(r.media.commands(), "pause 0") })
}

// A long queue goes to the phone in two parts: the song with the first few, then the rest (up to 100) in mqueue,
// so the song isn't held back by the link while the whole list goes over.
func TestLongQueueToPhone(t *testing.T) {
	r := newRig(t, nil)
	r.media.mu.Lock()
	r.media.upcoming = 150
	r.media.mu.Unlock()
	r.phone.SetMedia(phoneSong(false))
	r.wait(t, "phone media", func() bool { return r.c.Snapshot().PhoneMedia != nil })
	r.c.MoveToPhone()
	r.wait(t, "mqueue", func() bool { return len(r.sent("mqueue")) == 1 })
	var ps proto.Msg
	for _, c := range r.phone.Rec().MediaCmds {
		if c.Str("cmd") == "playsearch" {
			ps = c
		}
	}
	rest := r.sent("mqueue")[0].List("queue")
	if ps == nil || len(ps.List("queue")) != 5 || len(rest) != 95 || ps.List("queue")[0].Str("t") != "Song 2" || rest[0].Str("t") != "Song 7" {
		t.Fatalf("playsearch %v, mqueue %d", ps, len(rest))
	}
}

func TestPhoneButtonHandsOver(t *testing.T) {
	r := newRig(t, nil)
	r.phone.SetMedia(phoneSong(true))
	r.wait(t, "phone media", func() bool { return r.c.Snapshot().PhoneMedia != nil })
	r.phone.Handoff("mac")
	r.wait(t, "played here", func() bool { r.media.mu.Lock(); defer r.media.mu.Unlock(); return len(r.media.played) == 1 })
}

func TestSnapshotForSleep(t *testing.T) {
	r := newRig(t, nil)
	r.wait(t, "snapshot after connecting", func() bool { m := r.phone.Rec().MacSnap; return m != nil && m.Str("title") == "Song A" })
	if q := r.phone.Rec().MacSnap.List("queue"); len(q) != 1 || q[0].Str("t") != "Song B" {
		t.Fatal("queue")
	}
}

// ---- files through the core ----

func TestFileFromPhoneLandsInDownloads(t *testing.T) {
	r := newRig(t, nil)
	r.phone.ShareFile("note.txt", []byte("hello"), "")
	r.wait(t, "file", func() bool { _, err := os.Stat(filepath.Join(r.dl, "note.txt")); return err == nil })
	r.wait(t, "notice", func() bool {
		r.notes.mu.Lock()
		defer r.notes.mu.Unlock()
		for _, n := range r.notes.posted {
			if strings.HasPrefix(n.ID, "local.file.") && strings.Contains(n.Body, "note.txt") {
				return true
			}
		}
		return false
	})
}

func TestFileToPhone(t *testing.T) {
	r := newRig(t, nil)
	p := filepath.Join(t.TempDir(), "photo.jpg")
	os.WriteFile(p, []byte("not really a photo"), 0o600)
	r.c.SendFiles([]string{p})
	select {
	case res := <-r.phone.FileResults():
		if !res.OK || string(res.Data) != "not really a photo" {
			t.Fatalf("%+v", res)
		}
	case <-time.After(8 * time.Second):
		t.Fatal(errors.New("nothing arrived"))
	}
}

func TestClipPictureFromPhone(t *testing.T) {
	r := newRig(t, nil)
	r.phone.ShareFile("Clipboard.png", []byte("\x89PNG fake"), "clip")
	r.wait(t, "picture on the clipboard", func() bool {
		r.clip.mu.Lock()
		defer r.clip.mu.Unlock()
		return string(r.clip.png) == "\x89PNG fake"
	})
	time.Sleep(900 * time.Millisecond)
	if len(r.sent("file_offer")) != 0 {
		t.Fatal("sent back")
	}
}

func TestNotifyPhoneIsOffByDefault(t *testing.T) {
	r := newRig(t, nil)
	if r.c.NotifyPhone("a", "Build done", "All tests passed") {
		t.Fatal("sent with the switch off")
	}
	r.prefs.Set("notifyPhone", true)
	if !r.c.NotifyPhone("a", "Build done", "All tests passed") {
		t.Fatal("not sent")
	}
	r.wait(t, "mnotif", func() bool { m := r.sent("mnotif"); return len(m) == 1 && m[0].Str("id") == "computer.a" })
	if len(r.phone.Rec().Errors) != 0 {
		t.Fatal("the phone objected to an unknown message")
	}
}

func TestReplyOutOfReachIsKeptAndSaid(t *testing.T) {
	r := newRig(t, nil)
	r.phone.Post(phonesim.Notif{Key: "q", Pkg: "dev.example.chat", App: "Chat", Title: "Alex", Text: "Lunch?", CanReply: true})
	r.wait(t, "listed", func() bool { return len(r.c.Snapshot().Notifs) == 1 })
	r.phone.SetInRange(false)
	r.wait(t, "down", func() bool { return !r.c.Link().Ready() })
	if r.c.Reply("q", "On my way") {
		t.Fatal("reply claimed to be sent while out of reach")
	}
	s := r.c.Snapshot()
	if len(s.Notifs) != 1 || s.Notifs[0].Draft != "On my way" || !strings.Contains(s.Notice, "not sent") {
		t.Fatalf("draft %+v notice %q", s.Notifs, s.Notice)
	}
	r.wait(t, "told", func() bool { _, ok := r.notes.find("local.unsent.q"); return ok })
	r.phone.SetInRange(true)
	r.wait(t, "back", func() bool { return r.c.Link().Ready() })
	if !r.c.Reply("q", "On my way") {
		t.Fatal("reply not sent once back")
	}
	r.wait(t, "replied", func() bool { return len(r.phone.Rec().Replies) == 1 })
	if r.c.Snapshot().Notifs[0].Draft != "" {
		t.Fatal("draft kept after sending")
	}
}

func TestDraftHandedBackWhenConversationGoes(t *testing.T) {
	r := newRig(t, nil)
	r.phone.Post(phonesim.Notif{Key: "g", Pkg: "dev.example.chat", App: "Chat", Title: "Sam", Text: "?", CanReply: true})
	r.wait(t, "listed", func() bool { return len(r.c.Snapshot().Notifs) == 1 })
	r.phone.SetInRange(false)
	r.wait(t, "down", func() bool { return !r.c.Link().Ready() })
	r.c.Reply("g", "Later")
	r.phone.Remove("g")
	r.phone.SetInRange(true)
	r.wait(t, "gone and handed back", func() bool { return len(r.c.Snapshot().Notifs) == 0 && r.clip.get() == "Later" })
}

func TestTakeWhatThePhoneLeft(t *testing.T) {
	r := newRig(t, nil)
	r.phone.SetMedia(phoneSong(true))
	r.wait(t, "phone media", func() bool { return r.c.Snapshot().PhoneMedia != nil })
	if r.c.Snapshot().LeftBehind != nil {
		t.Fatal("offered while the phone is here")
	}
	r.phone.SetInRange(false)
	r.wait(t, "offered", func() bool { l := r.c.Snapshot().LeftBehind; return l != nil && l.Title == "Phone Song" })
	r.c.TakeLeftBehind()
	r.wait(t, "played here", func() bool { r.media.mu.Lock(); defer r.media.mu.Unlock(); return len(r.media.played) == 1 })
	if r.c.Snapshot().LeftBehind != nil {
		t.Fatal("still offered after taking it")
	}
}

func TestLeftBehindHasItsSwitch(t *testing.T) {
	r := newRig(t, map[string]any{"offerLeftBehind": false})
	r.phone.SetMedia(phoneSong(true))
	r.wait(t, "phone media", func() bool { return r.c.Snapshot().PhoneMedia != nil })
	r.phone.SetInRange(false)
	r.wait(t, "down", func() bool { return !r.c.Link().Ready() })
	if r.c.Snapshot().LeftBehind != nil {
		t.Fatal("offered with the switch off")
	}
}

// Review 1: only the phone going away locks; unpairing, pairing again, Bluetooth off here, needing to pair again
// and this computer's own sleep don't.
func TestOnlyThePhoneLeavingLocks(t *testing.T) {
	away := map[string]any{"lockWhenAway": true, "lockDelay": 5, "lockBySignal": false}
	t.Run("unpair", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, away)
		r.c.Link().Unpair()
		r.wait(t, "unpaired", func() bool { return r.c.Link().State().Phase == link.PhaseUnpaired })
		time.Sleep(6 * time.Second)
		if r.scr.count() != 0 {
			t.Fatal("locked on unpair")
		}
	})
	t.Run("bluetooth off", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, away)
		r.phone.SetComputerBluetooth(link.PowerOff)
		r.wait(t, "off", func() bool { return r.c.Link().State().Phase == link.PhaseOff })
		time.Sleep(6 * time.Second)
		if r.scr.count() != 0 {
			t.Fatal("locked when this computer's Bluetooth went off")
		}
	})
	t.Run("pairing again", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, away)
		r.c.Link().BeginPairing()
		r.wait(t, "pairing", func() bool { return r.c.Link().State().Phase == link.PhasePairing })
		time.Sleep(6 * time.Second)
		if r.scr.count() != 0 {
			t.Fatal("locked while pairing")
		}
	})
	t.Run("phone forgot this computer", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, away)
		r.phone.Forget()
		r.wait(t, "needs pairing again", func() bool { return r.c.Link().State().Phase == link.PhaseNeedsRepair })
		time.Sleep(6 * time.Second)
		if r.scr.count() != 0 {
			t.Fatal("locked when the phone forgot this computer")
		}
	})
	t.Run("sleep", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, away)
		r.scr.sleep()
		r.phone.SetInRange(false) // the radio goes down with the computer
		r.wait(t, "down", func() bool { return !r.c.Link().Ready() })
		time.Sleep(6 * time.Second)
		r.phone.SetInRange(true)
		r.scr.wake()
		time.Sleep(6 * time.Second)
		if r.scr.count() != 0 {
			t.Fatal("locked because this computer slept")
		}
	})
}

func TestAwayAfterWakeStillLocks(t *testing.T) {
	old := *core.WakeGrace
	*core.WakeGrace = time.Second
	defer func() { *core.WakeGrace = old }()
	r := newRig(t, map[string]any{"lockWhenAway": true, "lockDelay": 5, "lockBySignal": false})
	r.scr.sleep()
	r.phone.SetInRange(false)
	r.scr.wake()
	r.wait(t, "locked once the grace and the delay are over", func() bool { return r.scr.count() == 1 })
}

func TestLockLevelClamped(t *testing.T) {
	r := newRig(t, map[string]any{"lockWhenAway": true, "lockDelay": 5, "lockBySignal": true, "lockLevel": -10})
	r.phone.SetRSSI(-20)
	time.Sleep(7 * time.Second)
	if r.scr.count() != 0 {
		t.Fatal("a level above -30 was used as it was")
	}
}

// Review 6: the Swift app's secret apps, the waiting copy re-checked on waking, one consistent clipboard read.
func TestClipboardReviewFixes(t *testing.T) {
	t.Run("secret apps", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, nil)
		for _, app := range []string{"com.apple.systempreferences", "com.agilebits.onepassword7", "me.proton.pass.electron", "com.nordpass.macos.beta"} {
			r.scr.mu.Lock()
			r.scr.front = app
			r.scr.mu.Unlock()
			r.clip.copy("secret from "+app, false)
			time.Sleep(800 * time.Millisecond)
		}
		if n := len(r.sent("clip")); n != 0 {
			t.Fatalf("%d copies from secret apps went to the phone", n)
		}
	})
	t.Run("switched off while waiting", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, nil)
		r.phone.SetAwake(false)
		r.wait(t, "asleep", func() bool { return !r.c.Snapshot().Awake })
		r.clip.copy("waited", false)
		time.Sleep(800 * time.Millisecond)
		r.prefs.Set("clipToPhone", false)
		r.phone.SetAwake(true)
		time.Sleep(800 * time.Millisecond)
		if len(r.sent("clip")) != 0 {
			t.Fatal("the waiting copy went with the switch off")
		}
	})
	t.Run("replaced by a password while waiting", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, nil)
		r.phone.SetAwake(false)
		r.wait(t, "asleep", func() bool { return !r.c.Snapshot().Awake })
		r.clip.copy("waited", false)
		time.Sleep(800 * time.Millisecond)
		r.clip.copy("hunter2", true)
		time.Sleep(800 * time.Millisecond)
		r.phone.SetAwake(true)
		time.Sleep(800 * time.Millisecond)
		if len(r.sent("clip")) != 0 {
			t.Fatalf("sent %v", r.sent("clip"))
		}
	})
	t.Run("changed between reads", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, nil)
		r.clip.mu.Lock()
		r.clip.betweenReads = func() { r.clip.copy("hunter2", true) }
		r.clip.mu.Unlock()
		r.clip.copy("ordinary", false)
		time.Sleep(1200 * time.Millisecond)
		for _, m := range r.sent("clip") {
			if m.Str("text") == "hunter2" {
				t.Fatal("a concealed copy went out")
			}
		}
	})
}

// Review 9: what the real phone sends and expects. Its play button sends toggle; volume goes as vol 0–1; its
// notification hashes are often negative.
func TestPhoneMessagesAsKotlinSendsThem(t *testing.T) {
	r := newRig(t, map[string]any{"phoneControlsMac": true})
	r.phone.ControlMac("toggle")
	r.wait(t, "paused by toggle", func() bool { return slices.Contains(r.media.commands(), "pause 0") })
	r.c.PhoneCommand("volume", 0.4, "")
	r.wait(t, "vol", func() bool {
		for _, m := range r.phone.Rec().MediaCmds {
			if m.Str("cmd") == "vol" && m.Float("v", -1) == 0.4 {
				return true
			}
		}
		return false
	})
	negative := 0
	for i := 0; i < 12; i++ {
		key := fmt.Sprintf("n%d", i)
		r.phone.Post(phonesim.Notif{Key: key, Pkg: "dev.example.chat", App: "Chat", Title: fmt.Sprintf("Person %d", i), Text: "hello"})
	}
	r.wait(t, "all listed", func() bool { return len(r.c.Snapshot().Notifs) == 12 })
	for _, m := range r.phone.Sent("notif") {
		if m.Int("h", 0) < 0 {
			negative++
		}
	}
	if negative == 0 {
		t.Fatal("the simulator never sent a negative hash, as the phone does")
	}
}

// PNGs are made smaller before they cross, as chosen; off sends them as they are.
func TestPNGShrunkBeforeCrossing(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 600, 400))
	for i := range img.Pix {
		img.Pix[i] = uint8(i*7 + i/2400)
		if i%4 == 3 {
			img.Pix[i] = 255
		}
	}
	var b bytes.Buffer
	(&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&b, img)
	p := filepath.Join(t.TempDir(), "shot.png")
	os.WriteFile(p, b.Bytes(), 0o600)
	for _, tc := range []struct{ mode, name string }{{"lossy", "shot.jpg"}, {"lossless", "shot.png"}, {"off", "shot.png"}} {
		r := newRig(t, map[string]any{"imageShrink": tc.mode})
		r.c.SendFiles([]string{p})
		select {
		case res := <-r.phone.FileResults():
			if !res.OK || res.Name != tc.name || (tc.mode == "off") != (len(res.Data) == b.Len()) || len(res.Data) > b.Len() {
				t.Fatalf("%s: %s %d bytes of %d", tc.mode, res.Name, len(res.Data), b.Len())
			}
			t.Logf("%s: %d → %d bytes", tc.mode, b.Len(), len(res.Data))
		case <-time.After(8 * time.Second):
			t.Fatal("nothing arrived")
		}
		if _, err := os.Stat(p); err != nil {
			t.Fatal("the user's own file was removed")
		}
	}
}

// An ongoing notification with progress: one quiet banner when it appears, then its line follows the progress
// as far as the phone sends it (at most every 3 s per notification; updates in between never arrive).
func TestOngoingNotificationWithProgress(t *testing.T) {
	r := newRig(t, nil)
	post := func(pc int) {
		r.phone.Post(phonesim.Notif{Key: "dl", Pkg: "dev.example.files", App: "Files", Title: "Downloading", Text: "map.zip", Live: true, Progress: pc})
	}
	progress := func() int {
		if s := r.c.Snapshot().Notifs; len(s) == 1 && s[0].Live {
			return s[0].Progress
		}
		return -2
	}
	post(10)
	r.wait(t, "banner", func() bool { _, ok := r.notes.find("phone.dl"); return ok })
	if n, _ := r.notes.find("phone.dl"); n.Sound {
		t.Fatal("an ongoing notification made a sound")
	}
	r.wait(t, "10", func() bool { return progress() == 10 })
	post(40) // within 3 s: the phone doesn't send it
	time.Sleep(500 * time.Millisecond)
	if progress() != 10 {
		t.Fatal("an update the phone throttles arrived")
	}
	time.Sleep(2700 * time.Millisecond)
	post(100)
	r.wait(t, "100", func() bool { return progress() == 100 })
	if c := r.notes.count(); c != 1 {
		t.Fatalf("%d banners for one download", c)
	}
	r.phone.Remove("dl")
	r.wait(t, "gone", func() bool { return len(r.c.Snapshot().Notifs) == 0 })
}

// wifi stands in for joining networks (the real one takes the computer off its Wi-Fi: never run in tests).
type wifi struct {
	mu     sync.Mutex
	addr   string
	joined []string
	left   []string
}

func (w *wifi) Address() string { w.mu.Lock(); defer w.mu.Unlock(); return w.addr }
func (w *wifi) Join(ssid, _ string) error {
	w.mu.Lock()
	w.joined = append(w.joined, ssid)
	w.addr = "10.0.0.2"
	w.mu.Unlock()
	return nil
}
func (w *wifi) Leave(ssid string) {
	w.mu.Lock()
	w.left = append(w.left, ssid)
	w.addr = "192.168.1.5"
	w.mu.Unlock()
}

// The hotspot button: the phone's network is joined and held (reminded with hold) until pressed again; a phone
// without root says why.
func TestHotspotButton(t *testing.T) {
	w := &wifi{addr: "192.168.1.5"}
	r := newRigWith(t, nil, phonesim.Options{Silence: 10 * time.Second, Root: true}, w)
	r.c.SetHotspot(true)
	r.wait(t, "on the hotspot", func() bool { return r.c.Snapshot().Hotspot })
	r.wait(t, "held", func() bool {
		for _, m := range r.phone.Rec().Softap {
			if m.Bool("hold", false) && m.Bool("on", false) {
				return true
			}
		}
		return false
	})
	time.Sleep(7 * time.Second) // past the 6 s a direct link stays for files: a held one stays
	if !r.c.Snapshot().Hotspot || w.Address() != "10.0.0.2" {
		t.Fatal("the hotspot went down while held")
	}
	r.c.SetHotspot(false)
	r.wait(t, "left", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return len(w.left) == 1 })
	if r.c.Snapshot().Hotspot {
		t.Fatal("still shown on")
	}

	r2 := newRigWith(t, nil, phonesim.Options{Silence: 10 * time.Second}, &wifi{addr: "192.168.1.5"})
	r2.c.SetHotspot(true)
	r2.wait(t, "told why", func() bool { return strings.Contains(r2.c.Snapshot().Notice, "no root") })
}

// "Send to Phone" with text: a link opens on the phone, other text goes to its clipboard; off with its switch.
func TestSendToPhoneText(t *testing.T) {
	r := newRig(t, nil)
	r.c.SendText("https://example.org/a")
	r.wait(t, "link", func() bool { return len(r.phone.Rec().Links) == 1 })
	r.c.SendText("some words")
	r.wait(t, "clip", func() bool { return r.phone.Clipboard() == "some words" })
	r.prefs.Set("sendToPhone", false)
	r.c.SendText("https://example.org/b")
	time.Sleep(300 * time.Millisecond)
	if len(r.phone.Rec().Links) != 1 {
		t.Fatal("sent with the switch off")
	}
}

func firstOr(m []core.Mirrorer) core.Mirrorer {
	if len(m) > 0 {
		return m[0]
	}
	return nil
}

// fakeMirror stands in for scrcpy and adb (internal/mirror has its own tests with stub programs).
type fakeMirror struct {
	mu        sync.Mutex
	devices   []string
	reachable map[string]bool
	tried     []string
	launched  []string // serial, wireless
	ends      []func(time.Duration, string)
}

func (f *fakeMirror) Available() bool { return true }
func (f *fakeMirror) Devices() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.devices
}
func (f *fakeMirror) Reach(ips []string, port int) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ip := range ips {
		t := fmt.Sprintf("%s:%d", ip, port)
		f.tried = append(f.tried, t)
		if f.reachable[t] {
			return t
		}
	}
	return ""
}
func (f *fakeMirror) Launch(serial string, r mirror.Request, wireless bool, ended func(time.Duration, string)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launched = append(f.launched, fmt.Sprintf("%s %s %v", serial, r.Kind, wireless))
	f.ends = append(f.ends, ended)
	return nil
}
func (f *fakeMirror) StopAll() {}
func (f *fakeMirror) state() ([]string, []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.launched), slices.Clone(f.tried)
}

// The phone's screen: a cable first; then Wireless debugging on this network (its addresses here tried first);
// then the phone's own network, held while the window is open and let go of when it closes.
func TestShowPhoneRoutes(t *testing.T) {
	// A cable.
	fm := &fakeMirror{devices: []string{"adb-X._adb-tls-connect._tcp", "00AA11"}}
	r := newRigWith(t, nil, phonesim.Options{Silence: 10 * time.Second}, nil, fm)
	r.c.ShowPhone("camera", "", "")
	r.wait(t, "cable", func() bool { l, _ := fm.state(); return len(l) == 1 && l[0] == "00AA11 camera false" })
	if len(r.phone.Sent("adb_info")) != 0 {
		t.Fatal("asked the phone with a cable there")
	}

	// Wireless debugging on this network.
	w := &wifi{addr: "192.168.1.5"}
	fm = &fakeMirror{reachable: map[string]bool{"192.168.1.20:41234": true}}
	r = newRigWith(t, nil, phonesim.Options{Silence: 10 * time.Second, AdbPort: 41234, IPs: []string{"192.168.1.20", "100.64.0.9"}}, w, fm)
	r.c.ShowPhone("screen", "", "")
	r.wait(t, "wireless", func() bool { l, _ := fm.state(); return len(l) == 1 && l[0] == "192.168.1.20:41234 screen true" })
	if _, tried := fm.state(); tried[0] != "192.168.1.20:41234" {
		t.Fatal("the address on this network wasn't tried first:", tried)
	}

	// On mobile data: no port, so the phone's own network, and adb opened on it.
	w = &wifi{addr: "192.168.1.5"}
	fm = &fakeMirror{reachable: map[string]bool{"10.0.0.1:5555": true}}
	r = newRigWith(t, nil, phonesim.Options{Silence: 10 * time.Second, Root: true, IPs: []string{"10.0.0.1", "100.64.0.9"}}, w, fm)
	r.c.ShowPhone("app", "dev.example.maps", "Maps")
	r.wait(t, "over the direct link", func() bool { l, _ := fm.state(); return len(l) == 1 && l[0] == "10.0.0.1:5555 app true" })
	if _, tried := fm.state(); len(tried) != 1 {
		t.Fatal("over the direct link, only its addresses:", tried)
	}
	time.Sleep(7 * time.Second) // past the 6 s a link stays for files: held while the window is open
	if w.Address() != "10.0.0.2" {
		t.Fatal("the direct link went down under an open window")
	}
	fm.mu.Lock()
	end := fm.ends[0]
	fm.mu.Unlock()
	end(time.Minute, "")
	r.wait(t, "let go of", func() bool { w.mu.Lock(); defer w.mu.Unlock(); return len(w.left) == 1 })

	// Without root, nothing to fall back on: it says why.
	fm = &fakeMirror{}
	r = newRigWith(t, nil, phonesim.Options{Silence: 10 * time.Second}, &wifi{addr: "192.168.1.5"}, fm)
	r.c.ShowPhone("screen", "", "")
	r.wait(t, "told why", func() bool { return strings.Contains(r.c.Snapshot().Notice, "No direct link") })
}

// A photo from the phone's camera for another app (--photo): it arrives tagged with the request and is kept in
// the app's Photos folder; a phone without a camera says why.
func TestTakePhoto(t *testing.T) {
	r := newRigWith(t, nil, phonesim.Options{Silence: 10 * time.Second, Camera: true}, nil)
	r.wait(t, "ready", func() bool { return r.c.Link().Ready() })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	path, err := r.c.TakePhoto(ctx)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.HasSuffix(path, ".jpg") || filepath.Base(filepath.Dir(path)) != "Photos" || len(b) < 4 || b[0] != 0xff {
		t.Fatalf("%s %q", path, b)
	}
	r2 := newRig(t, nil)
	r2.wait(t, "ready", func() bool { return r2.c.Link().Ready() })
	if _, err := r2.c.TakePhoto(ctx); err == nil || !strings.Contains(err.Error(), "no camera") {
		t.Fatal(err)
	}
}

// Dialling for another app (--dial) is off unless switched on; the simulator only records the request (it never
// calls anyone), and a number is checked first.
func TestDialBehindItsSwitch(t *testing.T) {
	r := newRig(t, nil)
	r.wait(t, "ready", func() bool { return r.c.Link().Ready() })
	if err := r.c.Dial("+1 555 0100"); err != core.ErrDialOff {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if d := r.phone.Rec().Dials; len(d) != 0 {
		t.Fatal("dialled with the switch off:", d)
	}
	r.prefs.Set("allowDial", true)
	if err := r.c.Dial("call me; rm"); err == nil {
		t.Fatal("not a number, accepted")
	}
	if err := r.c.Dial("+1 (555) 010-0"); err != nil {
		t.Fatal(err)
	}
	r.wait(t, "recorded", func() bool { d := r.phone.Rec().Dials; return len(d) == 1 && d[0] == "+15550100" })
}

// Only a song playing when the phone was last heard is offered: one paused before the link dropped isn't, even if
// it played earlier.
func TestPausedPhoneLeavingIsNotOffered(t *testing.T) {
	for _, steps := range [][]bool{{false}, {true, false}} {
		r := newRig(t, nil)
		for _, playing := range steps {
			r.phone.SetMedia(phoneSong(playing))
			r.wait(t, "phone media", func() bool { m := r.c.Snapshot().PhoneMedia; return m != nil && m.Playing == playing })
		}
		r.phone.SetInRange(false)
		r.wait(t, "down", func() bool { return !r.c.Link().Ready() })
		time.Sleep(300 * time.Millisecond)
		if l := r.c.Snapshot().LeftBehind; l != nil {
			t.Fatalf("%v: a paused song offered: %+v", steps, l)
		}
	}
}

// ---- the offer after waking ----

// quietHere stops the music on this computer.
func (r *rig) quietHere(t *testing.T) {
	t.Helper()
	r.media.mu.Lock()
	r.media.state.Playing = false
	r.media.mu.Unlock()
	r.media.changes <- struct{}{}
	r.wait(t, "nothing playing here", func() bool { m := r.c.Snapshot().Computer; return m != nil && !m.Playing })
}

func (r *rig) playingHere(t *testing.T) {
	t.Helper()
	r.media.mu.Lock()
	r.media.state.Playing = true
	r.media.mu.Unlock()
	r.media.changes <- struct{}{}
}

// wakeRig: nothing playing here, the phone playing, then this computer sleeps and wakes.
func wakeRig(t *testing.T, set map[string]any) *rig {
	r := newRig(t, set)
	r.quietHere(t)
	r.phone.SetMedia(phoneSong(true))
	r.wait(t, "phone media", func() bool { m := r.c.Snapshot().PhoneMedia; return m != nil && m.Playing })
	if r.c.Snapshot().CarryOn != nil {
		t.Fatal("offered without waking")
	}
	r.scr.sleep()
	r.scr.wake()
	return r
}

func offered(r *rig) bool { co := r.c.Snapshot().CarryOn; return co != nil && co.Title == "Phone Song" }

// A song the phone had paused is offered after waking too, and taking it brings it here.
func TestOfferAfterWakeWithThePhonePaused(t *testing.T) {
	r := newRig(t, nil)
	r.quietHere(t)
	r.phone.SetMedia(phoneSong(false))
	r.wait(t, "phone media", func() bool { return r.c.Snapshot().PhoneMedia != nil })
	r.scr.sleep()
	r.scr.wake()
	r.wait(t, "offered after waking", func() bool { return offered(r) })
	r.c.TakeCarryOn()
	r.wait(t, "played here", func() bool { r.media.mu.Lock(); defer r.media.mu.Unlock(); return len(r.media.played) == 1 })
}

func TestOfferAfterWakeOnceAndTaken(t *testing.T) {
	r := wakeRig(t, nil)
	r.wait(t, "offered after waking", func() bool { return offered(r) })
	r.c.TakeCarryOn()
	if r.c.Snapshot().CarryOn != nil {
		t.Fatal("still offered after taking it")
	}
	// The live hand-over: the source here gets the song, and the phone is paused.
	r.wait(t, "played here", func() bool { r.media.mu.Lock(); defer r.media.mu.Unlock(); return len(r.media.played) == 1 })
	r.wait(t, "phone paused", func() bool {
		for _, c := range r.phone.Rec().MediaCmds {
			if c.Str("cmd") == "pause" {
				return true
			}
		}
		return false
	})
	// Once per wake: the phone playing again with silence here makes no second offer.
	r.quietHere(t)
	r.phone.SetMedia(phoneSong(true))
	time.Sleep(500 * time.Millisecond)
	if r.c.Snapshot().CarryOn != nil {
		t.Fatal("offered twice in one wake")
	}
}

func TestOfferAfterWakeWithdrawn(t *testing.T) {
	t.Run("phone stops", func(t *testing.T) {
		t.Parallel()
		r := wakeRig(t, nil)
		r.wait(t, "offered", func() bool { return offered(r) })
		r.phone.SetMedia(nil)
		r.wait(t, "withdrawn", func() bool { return r.c.Snapshot().CarryOn == nil })
	})
	t.Run("music starts here", func(t *testing.T) {
		t.Parallel()
		r := wakeRig(t, nil)
		r.wait(t, "offered", func() bool { return offered(r) })
		r.playingHere(t)
		r.wait(t, "withdrawn", func() bool { return r.c.Snapshot().CarryOn == nil })
	})
	t.Run("link drops", func(t *testing.T) {
		t.Parallel()
		r := wakeRig(t, nil)
		r.wait(t, "offered", func() bool { return offered(r) })
		r.phone.SetInRange(false)
		r.wait(t, "withdrawn", func() bool { return r.c.Snapshot().CarryOn == nil })
	})
	t.Run("not now", func(t *testing.T) {
		t.Parallel()
		r := wakeRig(t, nil)
		r.wait(t, "offered", func() bool { return offered(r) })
		r.c.DeclineCarryOn()
		if r.c.Snapshot().CarryOn != nil {
			t.Fatal("still offered")
		}
	})
	t.Run("switched off", func(t *testing.T) {
		t.Parallel()
		r := wakeRig(t, nil)
		r.wait(t, "offered", func() bool { return offered(r) })
		r.prefs.Set("handoff", false)
		r.wait(t, "withdrawn", func() bool { return r.c.Snapshot().CarryOn == nil })
	})
}

// The offer's time and the window after waking (both shortened here; they don't run in parallel with other tests
// because they change package settings).
func TestOfferAfterWakeTimes(t *testing.T) {
	oldShown, oldWindow := *core.CarryOnShown, *core.CarryOnWindow
	defer func() { *core.CarryOnShown, *core.CarryOnWindow = oldShown, oldWindow }()
	*core.CarryOnShown = time.Second
	r := wakeRig(t, nil)
	r.wait(t, "offered", func() bool { return offered(r) })
	r.wait(t, "gone after its time", func() bool { return r.c.Snapshot().CarryOn == nil })

	// Woken, but the phone only plays after the window has closed: no offer.
	*core.CarryOnWindow = 500 * time.Millisecond
	r = newRig(t, nil)
	r.quietHere(t)
	r.scr.sleep()
	r.scr.wake()
	r.wait(t, "back", func() bool { return r.c.Link().Ready() })
	time.Sleep(time.Second)
	r.phone.SetMedia(phoneSong(true))
	r.wait(t, "phone media", func() bool { m := r.c.Snapshot().PhoneMedia; return m != nil && m.Playing })
	time.Sleep(300 * time.Millisecond)
	if r.c.Snapshot().CarryOn != nil {
		t.Fatal("offered after the window")
	}
}

func TestOfferAfterWakeNeeds(t *testing.T) {
	check := func(t *testing.T, r *rig) {
		r.wait(t, "back", func() bool { m := r.c.Snapshot().PhoneMedia; return r.c.Link().Ready() && m != nil })
		time.Sleep(500 * time.Millisecond)
		if r.c.Snapshot().CarryOn != nil {
			t.Fatal("offered")
		}
	}
	t.Run("its switch off", func(t *testing.T) {
		t.Parallel()
		check(t, wakeRig(t, map[string]any{"offerOnWake": false}))
	})
	t.Run("moving music off", func(t *testing.T) {
		t.Parallel()
		check(t, wakeRig(t, map[string]any{"handoff": false}))
	})
	t.Run("music playing here", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, nil)
		r.phone.SetMedia(phoneSong(true))
		r.wait(t, "phone media", func() bool { return r.c.Snapshot().PhoneMedia != nil })
		r.scr.sleep()
		r.scr.wake()
		check(t, r)
	})
	t.Run("screen locked, then unlocked", func(t *testing.T) {
		t.Parallel()
		r := newRig(t, nil)
		r.quietHere(t)
		r.phone.SetMedia(phoneSong(true))
		r.wait(t, "phone media", func() bool { return r.c.Snapshot().PhoneMedia != nil })
		r.scr.userLocks()
		r.scr.sleep()
		r.scr.wake()
		check(t, r)
		r.scr.unlock()
		r.wait(t, "offered once unlocked", func() bool { return offered(r) })
	})
}
