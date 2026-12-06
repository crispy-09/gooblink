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

func serve(t *testing.T) (*ms.Source, *handler, string) {
	dir, err := os.MkdirTemp("/tmp", "gl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	h := &handler{}
	src, err := ms.Serve(ms.Config{ID: "dev.goob.testsource", Name: "Test source", Kind: ms.KindLibrary,
		Capabilities: []string{"play", "pause", "next", "previous", "seek", "queue", "artwork", "playItems"},
		Handler:      h, Folder: dir, Checker: ms.SameUserOnly(), Consumers: map[string]string{"dev.gooblink.mac": "GoobLink"}})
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
