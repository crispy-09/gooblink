package core

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"gooblink/internal/link"
	"net/http"
	"strings"
	"time"

	"gooblink/internal/heur"
	"gooblink/internal/proto"
)

// Music both ways. The phone's player shows in the panel and is controlled from it; what plays on the computer
// comes from media sources (contracts/media-source.md: GoobMusic, and any other source that implements it) and
// is shown on the phone and controlled from there; hand-over moves the music from one to the other.

// SourceInfo is a media source on the computer.
type SourceInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Playing    bool   `json:"playing"`
	LastActive int64  `json:"-"`
	PlayItems  bool   `json:"playItems"` // it can take a hand-over
}

// ComputerMedia is what a source plays.
type ComputerMedia struct {
	Source   string    `json:"source"`
	App      string    `json:"app"`
	Title    string    `json:"title"`
	Artist   string    `json:"artist"`
	Album    string    `json:"album"`
	Duration float64   `json:"duration"` // seconds, 0 for a stream
	Position float64   `json:"position"` // seconds, as of At
	At       time.Time `json:"at"`
	Playing  bool      `json:"playing"`
	Rate     float64   `json:"rate"`
	ArtID    string    `json:"-"`
	Art      string    `json:"art,omitempty"` // data: URL of the cover, for the window and the panel
}

// Now is the position now.
func (m ComputerMedia) Now() float64 {
	p := m.Position
	if m.Playing {
		r := m.Rate
		if r <= 0 {
			r = 1
		}
		p += time.Since(m.At).Seconds() * r
	}
	if m.Duration > 0 && p > m.Duration {
		p = m.Duration
	}
	return p
}

// QueueItem is a song in a queue.
type QueueItem struct {
	Title    string  `json:"title"`
	Artist   string  `json:"artist,omitempty"`
	Album    string  `json:"album,omitempty"`
	Duration float64 `json:"duration,omitempty"`
}

// MediaSource is every media source on the computer, as one (internal/media).
type MediaSource interface {
	Sources() []SourceInfo
	// State of one source; ok false when it plays nothing.
	State(id string) (ComputerMedia, bool)
	// Command: play, pause, togglePlay, next, previous, seek (value in seconds), setVolume (value 0–1).
	Command(id, cmd string, value float64) error
	Artwork(id, artID string) ([]byte, error)
	// Upcoming is what the source plays after the current song.
	Upcoming(id string) []QueueItem
	// PlayItems hands music over to the source: items in order, starting with start at position seconds.
	PlayItems(id string, items []QueueItem, start int, position float64, paused bool) error
	// Changes is signalled whenever a source changes what it plays.
	Changes() <-chan struct{}
}

// Device is the phone as offered to sources that show other devices (the media source contract's `devices`), so
// a player here can offer the hand-over in its own window.
type Device struct {
	ID, Name, Kind     string
	Reachable, Playing bool
}

// DeviceOffer is implemented by a MediaSource that can offer devices to its sources.
type DeviceOffer interface {
	OfferDevices([]Device)
}

// phoneDevice is the id the phone has in `devices` and `move`.
const phoneDevice = "phone"

// PhoneMedia is what the phone's player plays.
type PhoneMedia struct {
	Pkg      string         `json:"pkg"`
	App      string         `json:"app"`
	Title    string         `json:"title"`
	Artist   string         `json:"artist"`
	Album    string         `json:"album"`
	Duration float64        `json:"duration"`
	Position float64        `json:"position"`
	At       time.Time      `json:"at"`
	Playing  bool           `json:"playing"`
	Rate     float64        `json:"rate"`
	Art      string         `json:"art,omitempty"` // data: URL
	ArtHash  string         `json:"-"`
	Sessions []PhoneSession `json:"sessions"`
	Sel      string         `json:"sel"`
	Search   bool           `json:"search"`
	Queue    bool           `json:"queue"`
	Volume   float64        `json:"volume"` // the phone's music volume, 0–1 (-1 unknown)
}

// PhoneSession is a player on the phone.
type PhoneSession struct {
	Pkg     string `json:"pkg"`
	App     string `json:"app"`
	Playing bool   `json:"playing"`
}

func (m PhoneMedia) now() float64 {
	return ComputerMedia{Duration: m.Duration, Position: m.Position, At: m.At, Playing: m.Playing, Rate: m.Rate}.Now()
}

type mediaState struct {
	lastKey      string
	lastPos      float64
	lastAt       time.Time
	lastRate     float64
	artHash      string
	artSource    string
	artID        string
	phoneArt     map[string]string
	hereArtKey   string      // source and artwork id of the cover shown for this computer's music
	hereArt      string      // its data: URL, "" until fetched
	left         *PhoneMedia // the phone's player as last heard (playing or paused; nil when it played nothing)
	leftQueue    []QueueItem
	handoffAsked time.Time
	snapKey      string
	snapGen      int
	pauseSent    time.Time     // when a hand-over's pause went to the phone, until the phone says it paused
	phoneDelay   time.Duration // about how long a message takes to reach the phone: half of that round trip
	moving       string        // a title asked of the phone's player; the computer pauses once it plays
	movingUntil  time.Time
	movingGen    int         // which hand-over to the phone "moving" belongs to
	movingFrom   string      // the source it left, paused once the phone plays
	handTo       string      // the source that asked for the phone's music (its own window), for the next hand-over here
	wokeAt       time.Time   // when this computer woke, until the offer after waking is made
	carryOn      *PhoneMedia // the offer after waking, while it stands
	carryOnUntil time.Time
	startTaken   bool // the next hand-over here plays even a song the phone had paused (the offer after waking)
}

func (c *Core) startMedia() {
	c.mu.Lock()
	c.media.phoneArt = map[string]string{}
	c.mu.Unlock()
	if c.cfg.Media == nil {
		return
	}
	go func() {
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-c.cfg.Media.Changes():
				c.pushMedia(false)
				c.snapshotSoon()
				c.offerDevices() // a source that just connected learns of the phone
			case <-time.After(5 * time.Second):
				c.pushMedia(false)
				c.offerDevices()
			}
		}
	}()
}

// chosen is the source shown on the phone: the one picked, or the newest playing.
func (c *Core) chosen() string {
	if c.cfg.Media == nil {
		return ""
	}
	list := c.cfg.Media.Sources()
	if sel := c.cfg.Prefs.Str("macMediaSource"); sel != "" {
		for _, s := range list {
			if s.ID == sel {
				return sel
			}
		}
	}
	best, bestPlaying, bestAt := "", false, int64(-1)
	for _, s := range list {
		if (s.Playing && !bestPlaying) || (s.Playing == bestPlaying && s.LastActive > bestAt) {
			best, bestPlaying, bestAt = s.ID, s.Playing, s.LastActive
		}
	}
	return best
}

func (c *Core) computerNow() (ComputerMedia, bool) {
	id := c.chosen()
	if id == "" {
		return ComputerMedia{}, false
	}
	m, ok := c.cfg.Media.State(id)
	if !ok || m.Title == "" {
		return ComputerMedia{}, false
	}
	return m, true
}

func (c *Core) computerPlaying() bool { m, ok := c.computerNow(); return ok && m.Playing }

func (c *Core) computerCommand(cmd string, value float64) {
	if id := c.chosen(); id != "" {
		if err := c.cfg.Media.Command(id, cmd, value); err != nil {
			c.cfg.Log("a music command failed: " + err.Error())
		}
	}
}

// ComputerCommand is a button for the computer's music in the panel.
func (c *Core) ComputerCommand(cmd string, value float64) {
	c.computerCommand(cmd, value)
	c.pushMedia(true)
}

func artHash(source, artID string) string {
	if artID == "" {
		return ""
	}
	h := sha256.Sum256([]byte(source + "\x00" + artID))
	return hex.EncodeToString(h[:8])
}

// fetchHereArt gets the cover of this computer's music for the window and the panel.
func (c *Core) fetchHereArt(source, artID string) {
	b, err := c.cfg.Media.Artwork(source, artID)
	if err != nil || len(b) == 0 {
		return
	}
	kind := http.DetectContentType(b)
	if !strings.HasPrefix(kind, "image/") {
		return
	}
	url := "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(b)
	c.mu.Lock()
	if c.media.hereArtKey != source+"\x00"+artID {
		c.mu.Unlock()
		return
	}
	c.media.hereArt = url
	if c.s.Computer != nil {
		c.s.Computer.Art = url
	}
	c.mu.Unlock()
	c.changed()
}

func (c *Core) resendMedia() { c.pushMedia(true) }

// pushMedia tells the phone what plays here when that changed (or the position drifted from what it would
// compute).
func (c *Core) pushMedia(force bool) {
	if c.cfg.Media == nil {
		return
	}
	m, ok := c.computerNow()
	sources := c.cfg.Media.Sources()
	c.mu.Lock()
	c.s.Sources = sources
	fetch := false
	if ok {
		mm := m
		if key := m.Source + "\x00" + m.ArtID; key == c.media.hereArtKey {
			mm.Art = c.media.hereArt
		} else {
			c.media.hereArtKey, c.media.hereArt = key, ""
			fetch = m.ArtID != ""
		}
		c.s.Computer = &mm
	} else {
		c.s.Computer = nil
	}
	c.mu.Unlock()
	if fetch {
		go c.fetchHereArt(m.Source, m.ArtID)
	}
	c.changed()
	if !c.ready() {
		c.mu.Lock()
		c.media.lastKey = ""
		c.mu.Unlock()
		return
	}
	if !c.cfg.Prefs.Bool("sendMacMedia") || !ok {
		c.mu.Lock()
		was := c.media.lastKey
		c.media.lastKey = "none"
		c.mu.Unlock()
		if was != "none" || force {
			c.send(proto.M("media", "title", ""))
		}
		return
	}
	hash := artHash(m.Source, m.ArtID)
	sessions := []any{}
	key := ""
	for _, s := range sources {
		sessions = append(sessions, map[string]any{"pkg": s.ID, "app": s.Name, "playing": s.Playing})
		key += s.ID + boolStr(s.Playing)
	}
	sel := c.cfg.Prefs.Str("macMediaSource")
	rate := 0.0
	if m.Playing {
		rate = m.Rate
		if rate <= 0 {
			rate = 1
		}
	}
	pos := m.Now()
	key = m.Title + "|" + m.Artist + "|" + m.Album + "|" + ftoa(m.Duration) + "|" + boolStr(m.Playing) + "|" + hash + "|" + m.App + "|" + sel + "|" + key
	c.mu.Lock()
	expected := c.media.lastPos + time.Since(c.media.lastAt).Seconds()*c.media.lastRate
	if !force && key == c.media.lastKey && abs(pos-expected) < 1.5 {
		c.mu.Unlock()
		return
	}
	c.media.lastKey, c.media.lastPos, c.media.lastAt, c.media.lastRate = key, pos, time.Now(), rate
	c.media.artHash, c.media.artSource, c.media.artID = hash, m.Source, m.ArtID
	c.mu.Unlock()
	c.send(proto.M("media", "app", m.App, "title", m.Title, "artist", m.Artist, "album", m.Album,
		"dur", int64(m.Duration*1000), "pos", int64(pos*1000), "playing", m.Playing, "rate", rate, "art", hash,
		"sessions", sessions, "sel", sel))
}

func boolStr(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func ftoa(f float64) string { return time.Duration(f * float64(time.Second)).String() }

func abs(f float64) float64 {
	if f < 0 {
		return -f
	}
	return f
}

// mediaMessage handles the music messages from the phone.
func (c *Core) mediaMessage(m proto.Msg) {
	switch m.T() {
	case "media":
		c.phoneMedia(m)
	case "art":
		c.mu.Lock()
		if pm := c.s.PhoneMedia; pm != nil && pm.ArtHash == m.Str("hash") && m.Str("d") != "" {
			url := "data:image/jpeg;base64," + m.Str("d")
			pm.Art = url
			if len(c.media.phoneArt) > 20 {
				clear(c.media.phoneArt)
			}
			c.media.phoneArt[pm.ArtHash] = url
		}
		c.mu.Unlock()
	case "art_req":
		hash := m.Str("hash")
		c.mu.Lock()
		src, id, ok := c.media.artSource, c.media.artID, hash != "" && hash == c.media.artHash
		c.mu.Unlock()
		if ok && c.cfg.Media != nil {
			go func() {
				if b, err := c.cfg.Media.Artwork(src, id); err == nil && len(b) > 0 {
					c.send(proto.M("art", "hash", hash, "d", base64.StdEncoding.EncodeToString(b)))
				}
			}()
		}
	case "mcmd":
		if c.cfg.Prefs.Bool("phoneControlsMac") {
			go c.phoneCommand(m)
		}
	case "handoff":
		if m.Str("to") == "mac" {
			c.mu.Lock()
			late := m.Bool("req", false) && c.media.handoffAsked.IsZero()
			var answered time.Duration
			if !c.media.handoffAsked.IsZero() {
				answered = time.Since(c.media.handoffAsked)
			}
			c.media.handoffAsked = time.Time{}
			c.mu.Unlock()
			c.cfg.Log(fmt.Sprintf("hand-over here: the phone sent %d songs up next after %d ms (queue shown by its player: %v)", len(m.List("queue")), answered.Milliseconds(), m.Bool("exposed", true)))
			if !late {
				go c.takeFromPhone(queueItems(m.List("queue")), m.Bool("exposed", true))
			}
		} else {
			go c.MoveToPhone()
		}
	case "queue":
		c.mu.Lock()
		c.media.leftQueue = queueItems(m.List("queue"))
		c.mu.Unlock()
	}
}

func queueItems(list []proto.Msg) []QueueItem {
	var out []QueueItem
	for _, e := range list {
		if t := e.Str("t"); t != "" {
			artist, album := e.Str("a"), e.Str("al")
			// A player's queue gives one line under the title. Symfonium's is "Album • Artist".
			if i := strings.LastIndex(artist, " • "); i >= 0 {
				if album == "" {
					album = strings.TrimSpace(artist[:i])
				}
				artist = strings.TrimSpace(artist[i+len(" • "):])
			}
			out = append(out, QueueItem{Title: t, Artist: artist, Album: album})
		}
	}
	return out
}

func (c *Core) phoneMedia(m proto.Msg) {
	if !c.cfg.Prefs.Bool("showPhoneMedia") {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if m.Str("title") == "" {
		c.s.PhoneMedia = nil
		c.media.left = nil // the last thing heard is that nothing plays
		go c.offerDevices()
		return
	}
	pm := &PhoneMedia{Pkg: m.Str("pkg"), App: m.Str("app"), Title: m.Str("title"), Artist: m.Str("artist"), Album: m.Str("album"),
		Duration: float64(m.Int("dur", 0)) / 1000, Position: float64(m.Int("pos", 0)) / 1000, At: time.Now(),
		Playing: m.Bool("playing", false), Rate: m.Float("rate", 1), ArtHash: m.Str("art"), Sel: m.Str("sel"),
		Search: m.Bool("search", false), Queue: m.Bool("queue", false), Volume: m.Float("vol", -1)}
	if !pm.Playing {
		pm.Rate = 0 // the phone sends 0.0 when paused
	} else if pm.Rate <= 0 {
		pm.Rate = 1
	}
	for _, s := range m.List("sessions") {
		pm.Sessions = append(pm.Sessions, PhoneSession{Pkg: s.Str("pkg"), App: s.Str("app"), Playing: s.Bool("playing", false)})
	}
	if pm.ArtHash != "" {
		if url, ok := c.media.phoneArt[pm.ArtHash]; ok {
			pm.Art = url
		} else if c.s.PhoneMedia != nil && c.s.PhoneMedia.ArtHash == pm.ArtHash && c.s.PhoneMedia.Art != "" {
			pm.Art = c.s.PhoneMedia.Art
		} else {
			go c.send(proto.M("art_req", "hash", pm.ArtHash))
		}
	}
	if !c.media.pauseSent.IsZero() && !pm.Playing {
		c.media.phoneDelay = min(400*time.Millisecond, max(40*time.Millisecond, time.Since(c.media.pauseSent)/2))
		c.cfg.Log(fmt.Sprintf("hand-over here: the phone said it paused %d ms after the pause was sent", time.Since(c.media.pauseSent).Milliseconds()))
		c.media.pauseSent = time.Time{}
	}
	c.s.PhoneMedia = pm
	go c.offerDevices() // playing or not, for the sources' own hand-over buttons
	pmCopy := *pm
	c.media.left = &pmCopy
	// Moving to the phone: once its player plays the song, this computer stops.
	if c.media.moving != "" && pm.Playing && heur.SameSong(pm.Title, c.media.moving) && time.Now().Before(c.media.movingUntil) {
		c.media.moving = ""
		c.cfg.Log(fmt.Sprintf("hand-over to the phone: it plays the song %d ms after being asked", time.Since(c.media.movingUntil.Add(-15*time.Second)).Milliseconds()))
		if from := c.media.movingFrom; from != "" {
			go func() {
				if err := c.cfg.Media.Command(from, "pause", 0); err != nil {
					c.cfg.Log("a music command failed: " + err.Error())
				}
			}()
		} else {
			go c.computerCommand("pause", 0)
		}
	}
}

// PhoneCommand is a button for the phone's music in the panel: play, pause, toggle, next, prev, seek (seconds),
// volume (0–1, sent as the phone's `vol`), select (pkg).
func (c *Core) PhoneCommand(cmd string, value float64, pkg string) {
	m := proto.M("mcmd", "cmd", cmd)
	switch cmd {
	case "seek":
		m["pos"] = int64(value * 1000)
	case "volume", "vol":
		if value > 1 {
			value /= 100
		}
		m["cmd"], m["v"] = "vol", min(1, max(0, value))
	case "select":
		m["pkg"] = pkg
	}
	c.send(m)
}

// A button pressed on the phone for the computer's music.
func (c *Core) phoneCommand(m proto.Msg) {
	// What the phone sends (Media.kt): toggle from its own play button, play and pause from the shade's
	// controls, next, prev, seek (pos in ms), select (pkg). It never sends a volume.
	switch cmd := m.Str("cmd"); cmd {
	case "toggle":
		c.mu.Lock()
		playing := c.s.Computer != nil && c.s.Computer.Playing
		c.mu.Unlock()
		if playing {
			c.computerCommand("pause", 0)
		} else {
			c.computerCommand("play", 0)
		}
	case "play", "pause", "next":
		c.computerCommand(cmd, 0)
	case "prev":
		c.computerCommand("previous", 0)
	case "seek":
		c.computerCommand("seek", float64(m.Int("pos", 0))/1000)
	case "select":
		c.cfg.Prefs.Set("macMediaSource", m.Str("pkg"))
	case "playsearch":
		// The phone hands its music over (its own button, or the hand-over it was asked for).
		pm := PhoneMedia{Title: m.Str("title"), Artist: m.Str("artist"), Album: m.Str("album"),
			Position: float64(m.Int("pos", 0)) / 1000, At: time.Now(), Playing: m.Bool("playing", true), Rate: 1}
		c.playHere(pm, queueItems(m.List("queue")), !pm.Playing)
		return
	}
	time.Sleep(300 * time.Millisecond)
	c.pushMedia(true)
}

// ---- hand-over ----

// handOverTarget is the source that takes music from the phone: the one chosen if it can, else the first that can.
func (c *Core) handOverTarget() (SourceInfo, bool) {
	if c.cfg.Media == nil {
		return SourceInfo{}, false
	}
	list := c.cfg.Media.Sources()
	sel := c.cfg.Prefs.Str("macMediaSource")
	// asked from a source's own window: that source
	c.mu.Lock()
	if c.media.handTo != "" {
		sel, c.media.handTo = c.media.handTo, ""
	}
	c.mu.Unlock()
	for _, s := range list {
		if s.ID == sel && s.PlayItems {
			return s, true
		}
	}
	for _, s := range list {
		if s.PlayItems {
			return s, true
		}
	}
	return SourceInfo{}, false
}

func (c *Core) canHandOff() bool {
	if !c.cfg.Prefs.Bool("handoff") {
		c.Say("Moving music is switched off (Settings › Media)")
		return false
	}
	return true
}

// offerDevices tells the sources what the phone is now: reachable while the link is ready and moving music is on,
// playing while its player plays. Nothing is offered with moving music switched off.
func (c *Core) offerDevices() {
	off, ok := c.cfg.Media.(DeviceOffer)
	if !ok {
		return
	}
	c.offerMu.Lock()
	defer c.offerMu.Unlock()
	var list []Device
	c.mu.Lock()
	name := c.s.PhoneName
	playing := c.s.PhoneMedia != nil && c.s.PhoneMedia.Playing
	c.mu.Unlock()
	if c.cfg.Prefs.Bool("handoff") && (name != "" || c.ready()) {
		if name == "" {
			name = "Phone"
		}
		ready := c.ready()
		list = []Device{{ID: phoneDevice, Name: name, Kind: "phone", Reachable: ready, Playing: ready && playing}}
	}
	off.OfferDevices(list)
}

// MoveFor carries out a source's `move`: its own window asked for the music to go to the phone (to "device") or
// for the phone's music to come to it (to "source").
func (c *Core) MoveFor(source, device, to string) {
	if device != phoneDevice {
		return
	}
	c.cfg.Log("a media source's own button: move the music to " + map[string]string{"device": "the phone", "source": "that source"}[to])
	switch to {
	case "device":
		c.moveToPhone(source)
	case "source":
		c.moveToComputer(source)
	}
}

// MoveToComputer carries on here with what the phone plays: the phone is asked for its queue first.
func (c *Core) MoveToComputer() { c.moveToComputer("") }

// moveToComputer: into the source target ("": the one handOverTarget picks).
func (c *Core) moveToComputer(target string) {
	if !c.canHandOff() {
		return
	}
	c.mu.Lock()
	pm := c.s.PhoneMedia
	c.mu.Unlock()
	if pm == nil {
		c.Say("Nothing is playing on the phone")
		return
	}
	asked := time.Now()
	c.mu.Lock()
	c.media.handoffAsked = asked
	c.media.handTo = target
	c.mu.Unlock()
	c.send(proto.M("handoff_req"))
	time.AfterFunc(4*time.Second, func() {
		c.mu.Lock()
		still := c.media.handoffAsked.Equal(asked)
		c.media.handoffAsked = time.Time{}
		c.mu.Unlock()
		if still {
			c.takeFromPhone(nil, true) // no answer: at least the song
		}
	})
}

func (c *Core) takeFromPhone(queue []QueueItem, exposed bool) {
	if !c.canHandOff() {
		return
	}
	c.mu.Lock()
	var pm PhoneMedia
	have := c.s.PhoneMedia != nil
	if have {
		pm = *c.s.PhoneMedia
	}
	c.mu.Unlock()
	if !have {
		c.Say("Nothing is playing on the phone")
		return
	}
	if !exposed && len(queue) == 0 {
		c.Say("Looking for " + pm.Title + "… (" + pm.App + " keeps its queue to itself)")
	}
	c.mu.Lock()
	start := c.media.startTaken
	c.media.startTaken = false
	c.mu.Unlock()
	if !pm.Playing {
		c.playHere(pm, queue, !start)
		return
	}
	// Playing: the song is made ready here, paused, and only then do the two change places, so the phone stops
	// as this computer starts rather than both sounding while the song is looked up and opened.
	began := time.Now()
	id, same := c.playHere(pm, queue, true)
	if id == "" {
		return
	}
	opened := time.Since(began)
	c.mu.Lock()
	wait := c.media.phoneDelay
	if wait <= 0 {
		wait = 120 * time.Millisecond
	}
	if c.s.PhoneMedia != nil && heur.SameSong(c.s.PhoneMedia.Title, pm.Title) {
		pm = *c.s.PhoneMedia // the newest position the phone told
	}
	c.mu.Unlock()
	command := func(cmd string, v float64) {
		if err := c.cfg.Media.Command(id, cmd, v); err != nil {
			c.cfg.Log("a music command failed: " + err.Error())
		}
	}
	// The moment the two change places, far enough ahead for the seek here and the pause's way to the phone.
	t0 := time.Now()
	at := t0.Add(max(swapLead, wait+100*time.Millisecond))
	if same {
		command("seek", pm.now()+at.Sub(t0).Seconds())
	}
	seeked := time.Since(t0)
	time.Sleep(time.Until(at.Add(-wait))) // the pause arrives at the moment
	c.mu.Lock()
	c.media.pauseSent = time.Now()
	c.mu.Unlock()
	c.PhoneCommand("pause", 0, "")
	time.Sleep(time.Until(at.Add(-swapOverlap))) // this computer starts a little before: a short overlap, never a gap
	p0 := time.Now()
	command("play", 0)
	c.cfg.Log(fmt.Sprintf("hand-over here: opening the song took %d ms, seek took %d ms, pause sent %d ms before the moment, play sent %d ms before it and took %d ms",
		opened.Milliseconds(), seeked.Milliseconds(), wait.Milliseconds(), at.Sub(p0).Milliseconds(), time.Since(p0).Milliseconds()))
}

// swapLead is how far ahead a hand-over to this computer plans the change; swapOverlap how much earlier than the
// phone's stop this computer starts (its player needs a moment before sound comes out, and a short overlap is
// better than a gap).
const (
	swapLead    = 400 * time.Millisecond
	swapOverlap = 150 * time.Millisecond
)

// playsearchQueue is how many songs up next go with a hand-over's song to the phone; the rest follow in `mqueue`.
const playsearchQueue = 5

// playHere opens the phone's song (and what was up next) on a source here, from where the phone would be now,
// playing or paused. It returns the source's id ("" when it couldn't) and whether the song opened is the one the
// phone plays (not the next one).
func (c *Core) playHere(pm PhoneMedia, queue []QueueItem, paused bool) (string, bool) {
	t, ok := c.handOverTarget()
	if !ok {
		c.Say("Moving music here needs a player that takes it, such as GoobMusic")
		return "", false
	}
	items := append([]QueueItem{{Title: pm.Title, Artist: pm.Artist, Album: pm.Album, Duration: pm.Duration}}, queue...)
	if len(items) > 200 {
		items = items[:200]
	}
	pos := pm.now()
	start := 0
	// Past the end of that song while it went on playing: from the next one.
	if pm.Duration > 0 && pos >= pm.Duration-1 && len(items) > 1 {
		start, pos = 1, 0
	}
	c.Say("Looking for " + items[start].Title + "…")
	if err := c.cfg.Media.PlayItems(t.ID, items, start, pos, paused); err != nil {
		c.Say(t.Name + " couldn't play it: " + err.Error())
		return "", false
	}
	c.Say("Playing on this computer in " + t.Name)
	return t.ID, start == 0
}

// MoveToPhone carries on on the phone with what plays here: the phone's player is asked for the song by name,
// with what was up next, and this computer pauses once the phone plays it.
func (c *Core) MoveToPhone() { c.moveToPhone("") }

// moveToPhone: what the source from plays ("": what computerNow picks).
func (c *Core) moveToPhone(from string) {
	if !c.canHandOff() {
		return
	}
	m, ok := c.computerNow()
	if from != "" && c.cfg.Media != nil {
		m, ok = c.cfg.Media.State(from)
	}
	if !ok {
		c.Say("Nothing is playing on this computer")
		return
	}
	c.mu.Lock()
	var pm PhoneMedia
	have := c.s.PhoneMedia != nil
	if have {
		pm = *c.s.PhoneMedia
	}
	c.mu.Unlock()
	if !have {
		c.Say("Open a music app on the phone first")
		return
	}
	if !pm.Search && !pm.Queue {
		c.Say(pm.App + " can't be asked to play a song by name")
		return
	}
	queue := []any{}
	for _, q := range c.cfg.Media.Upcoming(m.Source) {
		if len(queue) == 100 {
			break
		}
		queue = append(queue, map[string]any{"t": q.Title, "a": q.Artist, "al": q.Album})
	}
	c.mu.Lock()
	c.media.moving, c.media.movingUntil = m.Title, time.Now().Add(15*time.Second)
	c.media.movingGen++
	c.media.movingFrom = from
	gen := c.media.movingGen
	c.media.snapGen++ // no snapshot of the queue on the link while the song goes over
	c.mu.Unlock()
	// The link carries about 10 KB a second, so 100 songs would hold the song itself back for a second or more:
	// the song goes with the first few, and the rest follows in `mqueue` (an older phone app ignores it).
	head, rest := queue, []any(nil)
	if len(queue) > playsearchQueue {
		head, rest = queue[:playsearchQueue], queue[playsearchQueue:]
	}
	c.send(proto.M("mcmd", "cmd", "playsearch", "title", m.Title, "artist", m.Artist, "album", m.Album,
		"pos", int64(m.Now()*1000), "playing", m.Playing, "pkg", pm.Pkg, "queue", head))
	if len(rest) > 0 {
		c.send(proto.M("mqueue", "queue", rest))
	}
	c.cfg.Log(fmt.Sprintf("hand-over to the phone: %d songs up next sent along (%d with the song, %d after it)", len(queue), len(head), len(rest)))
	c.Say("Asking " + pm.App + " for " + m.Title + "…")
	time.AfterFunc(15*time.Second, func() {
		c.mu.Lock()
		// only this hand-over's: an earlier one's timer must not end a newer one of the same song
		missed := c.media.movingGen == gen && c.media.moving == m.Title
		if missed {
			c.media.moving = ""
		}
		c.mu.Unlock()
		if missed {
			c.Say(pm.App + " didn't find " + m.Title)
		}
	})
}

// leftBehind is what the phone was playing when it went out of reach, offered for a day while it stays away. Only
// a song playing in the last update heard before the link dropped counts: one paused then isn't offered.
// Called with c.mu held.
func (c *Core) leftBehind() *PhoneMedia {
	l := c.media.left
	if p := c.cfg.Prefs; !c.media.wokeAt.IsZero() && time.Since(c.media.wokeAt) < wakeSettle && p.Bool("offerOnWake") {
		return nil // just woken: the link is on its way back, and the offer after waking follows it
	}
	if l == nil || !l.Playing || c.s.Link.Phase == link.PhaseReady || l.Title == "" || !c.cfg.Prefs.Bool("handoff") ||
		!c.cfg.Prefs.Bool("offerLeftBehind") || time.Since(l.At) > 24*time.Hour {
		return nil
	}
	cp := *l
	cp.Sessions = nil
	return &cp
}

// TakeLeftBehind carries on here with what the phone played when it was last heard.
func (c *Core) TakeLeftBehind() {
	if !c.canHandOff() {
		return
	}
	c.mu.Lock()
	left, queue := c.media.left, c.media.leftQueue
	c.mu.Unlock()
	if left == nil {
		c.Say("Nothing was playing on the phone")
		return
	}
	if id, _ := c.playHere(*left, queue, !left.Playing); id != "" {
		c.mu.Lock()
		if c.media.left == left {
			c.media.left = nil
		}
		c.mu.Unlock()
		c.changed()
	}
}

// ---- the offer after waking ----

// carryOnWindow is how long after this computer wakes the offer to carry on here may still be made (the link has
// to come back first); carryOnShown how long it stands once made (the Touch Bar banner's time).
var (
	carryOnWindow = time.Minute
	carryOnShown  = 20 * time.Second
	// wakeSettle is how long after waking the left-behind offer waits for the link, so the Touch Bar isn't given
	// that offer and then, seconds later, the one after waking.
	wakeSettle = 30 * time.Second
)

// computerWoke starts the one offer this wake may make.
func (c *Core) computerWoke() {
	c.mu.Lock()
	c.media.wokeAt, c.media.carryOn = time.Now(), nil
	c.mu.Unlock()
	time.AfterFunc(wakeSettle, c.changed) // the left-behind offer, held back meanwhile, if the phone stayed away
}

// computerSleeps withdraws the offer.
func (c *Core) computerSleeps() {
	c.mu.Lock()
	c.media.wokeAt, c.media.carryOn = time.Time{}, nil
	c.mu.Unlock()
}

// checkCarryOn makes or withdraws the offer after waking: made once per wake, within carryOnWindow, when the link
// is ready, the phone's player has a song (playing or paused), nothing plays here and the screen is unlocked; withdrawn when any of that stops
// being so, the moving-music switches go off, or carryOnShown has passed. Runs before the windows hear of a change.
func (c *Core) checkCarryOn() {
	p := c.cfg.Prefs
	on := p.Bool("handoff") && p.Bool("offerOnWake")
	c.mu.Lock()
	defer c.mu.Unlock()
	pm := c.s.PhoneMedia
	ok := on && c.s.Link.Phase == link.PhaseReady && pm != nil && pm.Title != "" &&
		(c.s.Computer == nil || !c.s.Computer.Playing) && !c.presence.screenLocked && !c.presence.asleep
	if c.media.carryOn != nil {
		if !ok || !time.Now().Before(c.media.carryOnUntil) {
			c.media.carryOn = nil
		}
		return
	}
	if !ok || c.media.wokeAt.IsZero() || time.Since(c.media.wokeAt) > carryOnWindow {
		return
	}
	cp := *pm
	cp.Sessions = nil
	c.media.carryOn, c.media.carryOnUntil, c.media.wokeAt = &cp, time.Now().Add(carryOnShown), time.Time{}
	time.AfterFunc(carryOnShown, c.changed)
}

// TakeCarryOn answers the offer after waking: the phone's music moves here as with MoveToComputer.
func (c *Core) TakeCarryOn() {
	c.mu.Lock()
	c.media.startTaken = true // "Play Here" on a song the phone had paused plays it here
	c.mu.Unlock()
	c.DeclineCarryOn()
	c.MoveToComputer()
}

// DeclineCarryOn withdraws the offer after waking ("Not Now").
func (c *Core) DeclineCarryOn() {
	c.mu.Lock()
	had := c.media.carryOn != nil
	c.media.carryOn = nil
	c.mu.Unlock()
	if had {
		c.changed()
	}
}

// ---- what the phone carries on with while this computer sleeps ----

func (c *Core) snapshotSoon() {
	c.mu.Lock()
	c.media.snapGen++
	gen := c.media.snapGen
	c.mu.Unlock()
	time.AfterFunc(2*time.Second, func() {
		m, _ := c.computerNow()
		key := m.Title + "|" + m.Artist + "|" + boolStr(m.Playing)
		c.mu.Lock()
		go_ := c.media.snapGen == gen && key != c.media.snapKey
		if go_ {
			c.media.snapKey = key
		}
		c.mu.Unlock()
		if go_ {
			c.sendSnapshot(false)
		}
	})
}

func (c *Core) snapshotToPhone() { c.sendSnapshot(false) }

func (c *Core) sendSnapshot(sleeping bool) {
	p := c.cfg.Prefs
	if !c.ready() || !p.Bool("handoff") || !p.Bool("sleepSnapshot") || c.cfg.Media == nil {
		return
	}
	m, _ := c.computerNow()
	queue := []any{}
	if m.Title != "" {
		for _, q := range c.cfg.Media.Upcoming(m.Source) {
			if len(queue) == 100 {
				break
			}
			queue = append(queue, map[string]any{"t": q.Title, "a": q.Artist, "al": q.Album})
		}
	}
	c.send(proto.M("mac_snap", "title", m.Title, "artist", m.Artist, "album", m.Album, "pos", int64(m.Now()*1000),
		"dur", int64(m.Duration*1000), "playing", m.Playing, "sleeping", sleeping, "queue", queue))
}
