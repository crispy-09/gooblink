// Package media is GoobLink as a consumer of media sources (GoobKit contracts/media-source.md): it finds the known
// sources in the Goob runtime folder, connects to each one that runs, follows what it plays and its queue, and
// carries out commands and hand-over. It implements core.MediaSource.
package media

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	ms "goobkit/mediasource"

	"gooblink/internal/core"
)

// Config sets the consumer up.
type Config struct {
	// Folder is the runtime folder ("": mediasource.RuntimeFolder, which on macOS needs the App Group).
	Folder string
	// Checker checks a source's signature (nil: the system's).
	Checker ms.Checker
	// IDs are the sources to look for (nil: the known sources; in goobdev builds the development ones too).
	IDs []string
	// Allowed are the signing identifiers a source may have (nil: Dial's default, the known sources).
	Allowed []string
	// Me is this consumer as it names itself in hello; on macOS its id must fit this program's signing identifier.
	Me  ms.ConsumerInfo
	Log func(string)
	// Every is how often the folder is looked at for sources that started (3 s).
	Every time.Duration
	// OnMove is called (on its own goroutine) when a source asks, from its own window, for music to move between
	// it and an offered device (the contract's `move`).
	OnMove func(source string, m ms.Move)
}

type source struct {
	id, name string
	c        *ms.Client
	caps     map[string]bool
	state    ms.State
	have     bool
	queue    []ms.Track
	offset   int
	current  *int
	revision int64
	offered  []ms.Device // the devices last offered to it (nil: none yet)
	offering bool        // an offer is on its way
}

// Sources is every connected source.
type Sources struct {
	cfg     Config
	mu      sync.Mutex
	srcs    map[string]*source
	problem string
	changes chan struct{}
	devices []ms.Device // what to offer to sources that show other devices
}

// New makes the consumer; Run connects.
func New(cfg Config) *Sources {
	if cfg.Log == nil {
		cfg.Log = func(string) {}
	}
	if cfg.Every == 0 {
		cfg.Every = 3 * time.Second
	}
	if cfg.Checker == nil {
		cfg.Checker = ms.SystemChecker()
	}
	if cfg.IDs == nil {
		cfg.IDs = slices.Sorted(maps.Keys(ms.KnownSources))
		cfg.IDs = append(cfg.IDs, devIDs()...)
	}
	return &Sources{cfg: cfg, srcs: map[string]*source{}, changes: make(chan struct{}, 1)}
}

// Problem is why no source can be used at all ("" when nothing stands in the way), for Settings › Media.
func (s *Sources) Problem() string { s.mu.Lock(); defer s.mu.Unlock(); return s.problem }

func (s *Sources) changed() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

// Run looks for sources until ctx ends.
func (s *Sources) Run(ctx context.Context) {
	go func() {
		for {
			s.look(ctx)
			select {
			case <-ctx.Done():
				s.mu.Lock()
				for _, x := range s.srcs {
					x.c.Close()
				}
				s.mu.Unlock()
				return
			case <-time.After(s.cfg.Every):
			}
		}
	}()
}

func (s *Sources) look(ctx context.Context) {
	folder := s.cfg.Folder
	if folder == "" {
		f, err := ms.RuntimeFolder()
		if err != nil {
			s.setProblem(err.Error())
			return
		}
		folder = f
	}
	if err := s.cfg.Checker.Ready(); err != nil {
		s.setProblem(err.Error())
		return
	}
	s.setProblem("")
	for _, id := range s.cfg.IDs {
		s.mu.Lock()
		_, have := s.srcs[id]
		s.mu.Unlock()
		if have {
			continue
		}
		if _, err := ms.ReadDescriptor(folder, id); err != nil {
			continue // not running
		}
		dctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		c, w, err := ms.Dial(dctx, folder, id, s.cfg.Checker, s.cfg.Allowed, s.cfg.Me)
		cancel()
		if err != nil {
			s.cfg.Log("a media source refused or couldn't be reached: " + err.Error())
			continue
		}
		x := &source{id: id, name: w.Source.Name, c: c, caps: map[string]bool{}}
		for _, cp := range w.Capabilities {
			x.caps[cp] = true
		}
		topics := []string{"state"}
		if x.caps["queue"] {
			topics = append(topics, "queue")
		}
		s.mu.Lock()
		s.srcs[id] = x
		s.mu.Unlock()
		go s.follow(x)
		rctx, cancel := context.WithTimeout(ctx, 6*time.Second)
		if _, err := c.Request(rctx, map[string]any{"type": "subscribe", "topics": topics}); err != nil {
			c.Close()
		}
		cancel()
		s.offer(x)
		s.cfg.Log("connected to a media source")
	}
}

func (s *Sources) setProblem(p string) {
	s.mu.Lock()
	changed := s.problem != p
	s.problem = p
	s.mu.Unlock()
	if changed {
		s.changed()
	}
}

func (s *Sources) follow(x *source) {
	for ev := range x.c.Events() {
		data, _ := json.Marshal(ev)
		switch ev["type"] {
		case "state":
			var st ms.State
			if json.Unmarshal(data, &st) == nil {
				s.mu.Lock()
				x.state, x.have = st, true
				s.mu.Unlock()
				s.changed()
			}
		case "move":
			if m, ok := ms.ParseMove(ev); ok && s.cfg.OnMove != nil {
				s.mu.Lock()
				offered := slices.ContainsFunc(x.offered, func(d ms.Device) bool { return d.ID == m.Device })
				s.mu.Unlock()
				if offered {
					go s.cfg.OnMove(x.id, m)
				}
			}
		case "queue":
			var q struct {
				Revision int64      `json:"revision"`
				Offset   int        `json:"offset"`
				Current  *int       `json:"current"`
				Items    []ms.Track `json:"items"`
			}
			if json.Unmarshal(data, &q) == nil {
				s.mu.Lock()
				if q.Revision >= x.revision {
					x.revision, x.offset, x.current, x.queue = q.Revision, q.Offset, q.Current, q.Items
				} else if q.Revision == x.revision {
					x.current = q.Current
				}
				s.mu.Unlock()
				s.changed()
			}
		}
	}
	s.mu.Lock()
	if s.srcs[x.id] == x {
		delete(s.srcs, x.id)
	}
	s.mu.Unlock()
	s.changed()
}

// ---- core.MediaSource ----

// Sources lists the connected sources.
func (s *Sources) Sources() []core.SourceInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []core.SourceInfo{}
	for _, x := range s.srcs {
		out = append(out, core.SourceInfo{ID: x.id, Name: x.name, Playing: x.have && x.state.Playback == "playing",
			LastActive: x.state.LastActive, PlayItems: x.caps["playItems"]})
	}
	slices.SortFunc(out, func(a, b core.SourceInfo) int {
		if a.Name < b.Name {
			return -1
		}
		return 1
	})
	return out
}

// State is what one source plays.
func (s *Sources) State(id string) (core.ComputerMedia, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.srcs[id]
	if x == nil || !x.have || x.state.Track == nil || x.state.Playback == "stopped" {
		return core.ComputerMedia{}, false
	}
	t := x.state.Track
	m := core.ComputerMedia{Source: id, App: x.name, Title: t.Title, Artist: t.Artist, Album: t.Album,
		Position: x.state.Position, At: time.UnixMilli(x.state.PositionAt), Playing: x.state.Playback == "playing",
		Rate: x.state.Rate}
	if t.Duration != nil {
		m.Duration = *t.Duration
	}
	if t.Artwork != nil {
		m.ArtID = t.Artwork.ID
	}
	return m, true
}

func (s *Sources) client(id string) (*ms.Client, map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.srcs[id]
	if x == nil {
		return nil, nil, errors.New("that player isn't running")
	}
	return x.c, x.caps, nil
}

func answer(r map[string]any, err error) (map[string]any, error) {
	if err != nil {
		return nil, err
	}
	if r["type"] == "error" {
		msg, _ := r["message"].(string)
		if msg == "" {
			msg = fmt.Sprint(r["code"])
		}
		return nil, errors.New(msg)
	}
	return r, nil
}

// Command carries out a button press.
func (s *Sources) Command(id, cmd string, value float64) error {
	c, _, err := s.client(id)
	if err != nil {
		return err
	}
	m := map[string]any{"type": cmd}
	switch cmd {
	case "seek":
		m["position"] = value
	case "setVolume":
		m["volume"] = value
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	_, err = answer(c.Request(ctx, m))
	return err
}

// Artwork fetches a cover, at most 300 px (it crosses Bluetooth to the phone).
func (s *Sources) Artwork(id, artID string) ([]byte, error) {
	c, caps, err := s.client(id)
	if err != nil {
		return nil, err
	}
	if !caps["artwork"] {
		return nil, errors.New("no artwork")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 11*time.Second)
	defer cancel()
	r, err := answer(c.Request(ctx, map[string]any{"type": "getArtwork", "artworkId": artID, "maxSize": 300}))
	if err != nil {
		return nil, err
	}
	d, _ := r["data"].(string)
	return base64.StdEncoding.DecodeString(d)
}

// Upcoming is what plays after the current song (from the pushed window: up to about 150 songs).
func (s *Sources) Upcoming(id string) []core.QueueItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.srcs[id]
	if x == nil || x.current == nil {
		return nil
	}
	var out []core.QueueItem
	for i := *x.current - x.offset + 1; i >= 0 && i < len(x.queue); i++ {
		t := x.queue[i]
		q := core.QueueItem{Title: t.Title, Artist: t.Artist, Album: t.Album}
		if t.Duration != nil {
			q.Duration = *t.Duration
		}
		out = append(out, q)
	}
	return out
}

// PlayItems hands music over to a source.
func (s *Sources) PlayItems(id string, items []core.QueueItem, start int, position float64, paused bool) error {
	c, caps, err := s.client(id)
	if err != nil {
		return err
	}
	if !caps["playItems"] {
		return errors.New("it can't take music from elsewhere")
	}
	list := []map[string]any{}
	for _, it := range items {
		e := map[string]any{"title": it.Title}
		if it.Artist != "" {
			e["artist"] = it.Artist
		}
		if it.Album != "" {
			e["album"] = it.Album
		}
		if it.Duration > 0 {
			e["duration"] = it.Duration
		}
		list = append(list, e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	r, err := answer(c.Request(ctx, map[string]any{"type": "playItems", "items": list, "start": start, "position": position, "paused": paused}))
	if err != nil {
		return err
	}
	if f, _ := r["found"].(float64); f == 0 {
		if p, _ := r["pending"].(float64); p == 0 {
			return errors.New("none of the songs were found")
		}
	}
	return nil
}

// Changes is signalled when anything changes.
func (s *Sources) Changes() <-chan struct{} { return s.changes }

// OfferDevices sets the devices offered to every source that shows other devices (the contract's `devices`); each
// source is told only when its list differs from what it was last told.
func (s *Sources) OfferDevices(list []core.Device) {
	devs := make([]ms.Device, 0, len(list))
	for _, d := range list {
		devs = append(devs, ms.Device{ID: d.ID, Name: d.Name, Kind: d.Kind, Reachable: d.Reachable, Playing: d.Playing})
	}
	s.mu.Lock()
	s.devices = devs
	var xs []*source
	for _, x := range s.srcs {
		xs = append(xs, x)
	}
	s.mu.Unlock()
	for _, x := range xs {
		s.offer(x)
	}
}

// offer sends x the current devices if it shows them and was told something else (or nothing) before. One offer
// per source is on its way at a time; a change meanwhile is sent after it.
func (s *Sources) offer(x *source) {
	s.mu.Lock()
	if !x.caps[ms.CapDevices] || x.offering || (x.offered != nil && slices.Equal(x.offered, s.devices)) {
		s.mu.Unlock()
		return
	}
	devs := slices.Clone(s.devices)
	x.offering = true
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		err := x.c.OfferDevices(ctx, devs)
		cancel()
		s.mu.Lock()
		x.offering = false
		if err == nil {
			x.offered = devs
		}
		again := err == nil && !slices.Equal(devs, s.devices)
		s.mu.Unlock()
		if err != nil {
			s.cfg.Log("offering the phone to a media source failed: " + err.Error())
		}
		if again {
			s.offer(x)
		}
	}()
}
