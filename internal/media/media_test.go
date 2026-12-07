//go:build goobdev

package media

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	ms "goobkit/mediasource"

	"gooblink/internal/core"
	"gooblink/internal/link"
	"gooblink/internal/phonesim"
	"gooblink/internal/proto"
)

// A source served by GoobKit's own server in this process, with the development checker (same user only).

type handler struct {
	mu    sync.Mutex
	cmds  []ms.Command
	items *ms.PlayItems
}

func (h *handler) Command(_ context.Context, c ms.Command) (map[string]any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cmds = append(h.cmds, c)
	if c.Type == "playItems" {
		h.items = c.PlayItems
		return ms.PlayItemsReply(ms.PlayItemsResult{Found: len(c.PlayItems.Items), Started: 1}), nil
	}
	return nil, nil
}

func (h *handler) Artwork(context.Context, string, int) (*ms.Artwork, error) {
	return &ms.Artwork{Mime: "image/jpeg", Width: 1, Height: 1, Data: []byte("jpegdata")}, nil
}

func f(v float64) *float64 { return &v }

func serve(t *testing.T) (*ms.Source, *handler, string) { return serveWith(t, nil) }

func serveWith(t *testing.T, devices func([]ms.OfferedDevice)) (*ms.Source, *handler, string) {
	dir, err := os.MkdirTemp("/tmp", "gl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	h := &handler{}
	src, err := ms.Serve(ms.Config{ID: "dev.goob.testsource", Name: "Test source", Kind: ms.KindLibrary,
		Capabilities: []string{"play", "pause", "next", "previous", "seek", "queue", "artwork", "playItems", "devices"},
		Handler:      h, Folder: dir, Checker: ms.SameUserOnly(), Consumers: map[string]string{"dev.gooblink.mac": "GoobLink"},
		DevicesChanged: devices})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { src.Close() })
	tracks := []ms.Track{
		{ID: "1", Title: "First", Artist: "A", Duration: f(100)},
		{ID: "2", Title: "Second", Artist: "B", Duration: f(120), Artwork: &ms.ArtworkRef{ID: "al-1"}},
		{ID: "3", Title: "Third", Artist: "C", Duration: f(90)},
	}
	cur := 1
	src.PublishQueue(ms.QueueSnapshot{Revision: 1, Current: &cur, Items: tracks})
	src.PublishState(ms.State{Playback: "playing", Track: &tracks[1], Position: 30, PositionAt: ms.NowMs(), Rate: 1,
		Can: ms.Can{Play: true, Pause: true, Next: true, Previous: true, Seek: true}, LastActive: ms.NowMs()})
	return src, h, dir
}

func TestConsumer(t *testing.T) {
	_, h, dir := serve(t)
	s := New(Config{Folder: dir, Checker: ms.SameUserOnly(), Me: ms.ConsumerInfo{ID: "dev.gooblink.mac", Name: "GoobLink"},
		Every: 100 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.Run(ctx)
	deadline := time.Now().Add(5 * time.Second)
	var m core.ComputerMedia
	for {
		var ok bool
		if m, ok = s.State("dev.goob.testsource"); ok && len(s.Upcoming("dev.goob.testsource")) == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no state; problem %q", s.Problem())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if m.Title != "Second" || !m.Playing || m.Duration != 120 || m.ArtID != "al-1" || m.Now() < 30 {
		t.Fatalf("%+v", m)
	}
	if up := s.Upcoming("dev.goob.testsource"); up[0].Title != "Third" {
		t.Fatalf("%+v", up)
	}
	if l := s.Sources(); len(l) != 1 || !l[0].PlayItems || !l[0].Playing || l[0].Name != "Test source" {
		t.Fatalf("%+v", l)
	}
	if err := s.Command("dev.goob.testsource", "seek", 42); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Artwork("dev.goob.testsource", "al-1"); err != nil || string(b) != "jpegdata" {
		t.Fatalf("%q %v", b, err)
	}
	err := s.PlayItems("dev.goob.testsource", []core.QueueItem{{Title: "Phone Song", Artist: "X"}, {Title: "Next", Artist: "Y"}}, 0, 61.5, false)
	if err != nil {
		t.Fatal(err)
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cmds[0].Type != "seek" || h.cmds[0].Position != 42 {
		t.Fatalf("%+v", h.cmds[0])
	}
	if h.items == nil || len(h.items.Items) != 2 || h.items.Items[0].Title != "Phone Song" || h.items.Position != 61.5 || h.items.OwnIDs {
		t.Fatalf("%+v", h.items)
	}
}

// Which consumer ids a source accepts is decided by signatures (check 2 and the hello's id against the signing
// identifier); the development checker used here skips both, so that is tried with signed programs only.

// ---- the core through a real media source ----

type nopNotifier struct{}

func (nopNotifier) Post(core.Notice) error { return nil }
func (nopNotifier) Remove(...string)       {}

type sys struct{}

func (sys) ComputerName() string       { return "Test Computer" }
func (sys) Battery() (int, bool, bool) { return 80, true, true }
func (sys) RunShortcut(string) error   { return nil }
func (sys) OpenURL(string) error       { return nil }
func (sys) MarkDownloaded(string)      {}
func (sys) Downloads() string          { return os.TempDir() }

type keys struct{ k []byte }

func (k *keys) Load() ([]byte, error) { return k.k, nil }
func (k *keys) Save(b []byte) error   { k.k = b; return nil }
func (k *keys) Delete() error         { k.k = nil; return nil }

// A call on the phone pauses what plays here, through the media source contract, and playing resumes once the
// call is over.
func TestPauseForCallThroughSource(t *testing.T) {
	src, h, dir := serve(t)
	sources := New(Config{Folder: dir, Checker: ms.SameUserOnly(), Me: ms.ConsumerInfo{ID: "dev.gooblink.mac", Name: "GoobLink"},
		Every: 100 * time.Millisecond})
	key := proto.Random(32)
	phone := phonesim.New(phonesim.Options{})
	phone.SetKey(key)
	prefs := core.NewMemPrefs()
	prefs.Set("pauseForCalls", true)
	c := core.New(core.Config{Radio: phone.Radio(), Keys: &keys{key}, Prefs: prefs, Notifier: nopNotifier{}, System: sys{},
		Media: sources, Temp: t.TempDir(), Icons: t.TempDir(), Log: func(string) {},
		Timing: link.Timing{Tick: 100 * time.Millisecond, Silence: 5 * time.Second, Ping: time.Second, Write: 2 * time.Second,
			Prove: time.Second, Probe: time.Second, Retry: 50 * time.Millisecond}})
	prefs.On = c.SettingChanged
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sources.Run(ctx)
	c.Start(ctx)
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("waited in vain for %s", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	wait("ready and playing here", func() bool {
		m := c.Snapshot().Computer
		return c.Link().Ready() && m != nil && m.Playing
	})
	got := func(typ string) bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, cmd := range h.cmds {
			if cmd.Type == typ {
				return true
			}
		}
		return false
	}
	phone.Post(phonesim.Notif{Key: "call", Pkg: "dev.example.dialer", App: "Phone", Title: "Incoming call", Call: true})
	wait("paused for the call", func() bool { return got("pause") })
	// The source reports itself paused, as a real player would.
	tr := ms.Track{ID: "2", Title: "Second", Artist: "B", Duration: f(120)}
	src.PublishState(ms.State{Playback: "paused", Track: &tr, Position: 31, PositionAt: ms.NowMs(), Rate: 0,
		Can: ms.Can{Play: true, Pause: true}, LastActive: ms.NowMs()})
	phone.Remove("call")
	wait("playing again after the call", func() bool { return got("play") })
}

// A source that shows other devices is offered the phone (reachable once linked, playing as its music plays), and
// its `move` reaches the core: the phone is asked for the song (to the device), or the phone's music comes to that
// source (to the source).
func TestSourceAsksForHandOver(t *testing.T) {
	var mu sync.Mutex
	var offered []ms.OfferedDevice
	src, h, dir := serveWith(t, func(d []ms.OfferedDevice) { mu.Lock(); offered = d; mu.Unlock() })
	var c *core.Core
	sources := New(Config{Folder: dir, Checker: ms.SameUserOnly(), Me: ms.ConsumerInfo{ID: "dev.gooblink.mac", Name: "GoobLink"},
		Every: 100 * time.Millisecond, OnMove: func(source string, m ms.Move) { c.MoveFor(source, m.Device, m.To) }})
	key := proto.Random(32)
	phone := phonesim.New(phonesim.Options{})
	phone.SetKey(key)
	prefs := core.NewMemPrefs()
	prefs.Set("phoneName", "Test Phone")
	c = core.New(core.Config{Radio: phone.Radio(), Keys: &keys{key}, Prefs: prefs, Notifier: nopNotifier{}, System: sys{},
		Media: sources, Temp: t.TempDir(), Icons: t.TempDir(), Log: func(string) {},
		Timing: link.Timing{Tick: 100 * time.Millisecond, Silence: 5 * time.Second, Ping: time.Second, Write: 2 * time.Second,
			Prove: time.Second, Probe: time.Second, Retry: 50 * time.Millisecond}})
	prefs.On = c.SettingChanged
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sources.Run(ctx)
	c.Start(ctx)
	wait := func(what string, ok func() bool) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for !ok() {
			if time.Now().After(deadline) {
				t.Fatalf("waited in vain for %s", what)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	phoneDev := func() (ms.OfferedDevice, bool) {
		mu.Lock()
		defer mu.Unlock()
		if len(offered) != 1 {
			return ms.OfferedDevice{}, false
		}
		return offered[0], true
	}
	wait("the phone offered, reachable", func() bool { d, ok := phoneDev(); return ok && d.Reachable && d.ID == "phone" && d.Name != "" })
	phone.SetMedia(proto.M("media", "pkg", "dev.example.player", "app", "Player", "title", "Phone Song", "artist", "Phone Artist",
		"dur", 180000, "pos", 60000, "playing", true, "rate", 1.0, "art", "", "search", true, "queue", true))
	wait("the phone offered, playing", func() bool { d, ok := phoneDev(); return ok && d.Playing })
	d, _ := phoneDev()
	// to the phone: what this source plays
	if err := src.Move(d.Via, "phone", ms.MoveToDevice); err != nil {
		t.Fatal(err)
	}
	wait("the phone asked for the song", func() bool {
		for _, m := range phone.Rec().MediaCmds {
			if m.Str("cmd") == "playsearch" && m.Str("title") == "Second" {
				return true
			}
		}
		return false
	})
	// the phone plays it: the source that asked is paused
	phone.SetMedia(proto.M("media", "pkg", "dev.example.player", "app", "Player", "title", "Second", "artist", "Artist",
		"dur", 180000, "pos", 1000, "playing", true, "rate", 1.0, "art", "", "search", true, "queue", true))
	wait("the source paused", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		for _, c := range h.cmds {
			if c.Type == "pause" {
				return true
			}
		}
		return false
	})
	// from the phone (now playing the moved song): to this source
	if err := src.Move(d.Via, "phone", ms.MoveToSource); err != nil {
		t.Fatal(err)
	}
	wait("the phone's song played here", func() bool {
		h.mu.Lock()
		defer h.mu.Unlock()
		return h.items != nil && h.items.Items[0].Title == "Second" && h.items.Items[0].Artist == "Artist"
	})
	// moving music switched off: nothing offered
	prefs.Set("handoff", false)
	wait("the phone withdrawn", func() bool { mu.Lock(); defer mu.Unlock(); return len(offered) == 0 })
}
