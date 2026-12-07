// Package core is GoobLink's desktop side above the link: what each message from the phone does, the state the
// windows show, and the features (notifications, clipboard, status, ring, Do Not Disturb, files, locking when the
// phone leaves, music through media sources). A port of the legacy Mac app's Bridge.swift and its helpers onto
// the portable link, using internal/platform for what differs per system. Nothing in it draws anything.
package core

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gooblink/internal/files"
	"gooblink/internal/link"
	"gooblink/internal/platform"
	"gooblink/internal/proto"
	"gooblink/internal/slim"
)

// Prefs are the user's settings, with the defaults (Defaults) applied by the implementation.
type Prefs interface {
	Bool(key string) bool
	Int(key string) int
	Str(key string) string
	Strings(key string) []string
	Set(key string, value any) error
}

// Notice is one notification shown on the computer.
type Notice struct {
	ID       string   `json:"id"`
	Title    string   `json:"title"`
	Subtitle string   `json:"subtitle,omitempty"`
	Body     string   `json:"body,omitempty"`
	Icon     string   `json:"icon,omitempty"` // a PNG file
	Sound    bool     `json:"sound"`
	Reply    bool     `json:"reply"`
	Actions  []string `json:"actions,omitempty"`
}

// Notifier shows notifications on the computer (Wails' notifications service in the app; a recorder in tests).
// Responses come back through Core.Respond.
type Notifier interface {
	Post(Notice) error
	Remove(ids ...string)
}

// Config sets the core up.
type Config struct {
	Radio     link.Radio
	Keys      link.KeyStore
	Timing    link.Timing
	Prefs     Prefs
	Notifier  Notifier
	Clipboard platform.Clipboard
	Screen    platform.Screen
	System    platform.System
	Banners   platform.Banners
	WiFi      platform.WiFi
	Mirror    Mirrorer // nil: no phone screen in a window
	// Announce, when set, gets each banner as it is shown, and its going (GoobLink's GoobBar plugin). Called
	// outside the core's lock; it must not block.
	Announce func(Announcement)
	// Held says why GoobLink must keep off the phone now ("" when it needn't): the legacy app running.
	Held  func() string
	Media MediaSource // nil: no music on the computer
	// Theme, when set, is the suite theme's colour now, sent to the phone (phoneTheme); the app calls
	// ThemeChanged when it changes.
	Theme func() SuiteColour
	// Folders: temporary files (copied pictures, photos), app icons from the phone.
	Temp, Icons string
	// Addresses for file transfers (nil: every network address).
	Addresses func() []string
	OnChange  func() // something the windows show changed; called often, never blocks for long
	Log       func(string)
	// ClipEvery is how often the clipboard is looked at (0.5 s); tests shorten it.
	ClipEvery time.Duration
}

// Notif is a phone notification as the windows list it.
type Notif struct {
	Key      string   `json:"key"`
	Pkg      string   `json:"pkg"`
	App      string   `json:"app"`
	Title    string   `json:"title"`
	Text     string   `json:"text"`
	Time     int64    `json:"time"`
	Hash     int64    `json:"-"`
	Call     bool     `json:"call"`
	CanReply bool     `json:"canReply"`
	Actions  []Action `json:"actions"`
	Live     bool     `json:"live"`
	Progress int      `json:"progress"`
	Icon     string   `json:"icon,omitempty"`  // data: URL of the app's icon, when known
	Draft    string   `json:"draft,omitempty"` // a reply that couldn't be sent while the phone was out of reach
}

// Action is one of a notification's buttons.
type Action struct {
	Index int    `json:"i"`
	Title string `json:"title"`
}

// PhoneApp is an app on the phone that can post notifications.
type PhoneApp struct {
	Pkg  string `json:"pkg"`
	Name string `json:"name"`
}

// Snapshot is everything the windows show.
type Snapshot struct {
	Link        link.State       `json:"link"`
	PhoneName   string           `json:"phoneName"`
	Battery     int              `json:"battery"`
	Charging    bool             `json:"charging"`
	DND         bool             `json:"dnd"`
	Awake       bool             `json:"awake"`
	ListenerOK  bool             `json:"listenerOK"`
	AutoClip    bool             `json:"autoClip"`
	Signal      *int             `json:"signal"`
	Ringing     bool             `json:"ringing"`
	Notifs      []Notif          `json:"notifs"`
	LeftBehind  *PhoneMedia      `json:"leftBehind"` // what the phone played when it went out of reach, to carry on with here
	CarryOn     *PhoneMedia      `json:"carryOn"`    // what the phone plays, offered once after this computer wakes (the Touch Bar)
	PhoneMedia  *PhoneMedia      `json:"phoneMedia"`
	Computer    *ComputerMedia   `json:"computerMedia"`
	Sources     []SourceInfo     `json:"sources"`
	Transfers   []files.Progress `json:"transfers"` // what crosses now, oldest first; each can be cancelled by its ID
	Transfer    *files.Progress  `json:"transfer"`  // the first of them (the Touch Bar, --status)
	Ended       *files.Progress  `json:"-"`         // the last one to end, with how (the Touch Bar's last word)
	Notice      string           `json:"notice"`
	Apps        []PhoneApp       `json:"apps"`
	Hotspot     bool             `json:"hotspot"`
	BannersOK   bool             `json:"bannersOK"`
	ComputerBat int              `json:"computerBattery"`
}

// Core is the desktop side.
type Core struct {
	offerMu sync.Mutex // one devices offer at a time, each with the state as it is then

	cfg  Config
	link *link.Link
	tr   *files.Transfers
	ctx  context.Context

	mu            sync.Mutex
	s             Snapshot
	noticeGen     int
	icons         map[string]string // pkg → data URL
	drafts        map[string]string // notification key → reply not yet sent
	delivered     map[string]int64  // phone notification key → hash shown
	callKeys      map[string]bool
	callOn        bool
	pausedForCall bool

	presence  presence
	clip      clipState
	media     mediaState
	direct    directLink
	adbAnswer chan proto.Msg
	themeSent string // the colours the phone was last told on this connection
	photos    map[string]chan photoAnswer
}

// New makes the core; Start runs it.
func New(cfg Config) *Core {
	if cfg.Log == nil {
		cfg.Log = func(string) {}
	}
	if cfg.OnChange == nil {
		cfg.OnChange = func() {}
	}
	if cfg.ClipEvery == 0 {
		cfg.ClipEvery = 500 * time.Millisecond
	}
	c := &Core{cfg: cfg, icons: map[string]string{}, drafts: map[string]string{}, delivered: map[string]int64{}, callKeys: map[string]bool{}}
	c.s = Snapshot{Battery: -1, Awake: true, ListenerOK: true, ComputerBat: -1, PhoneName: cfg.Prefs.Str("phoneName")}
	c.link = link.New(link.Config{
		Radio: cfg.Radio, Keys: cfg.Keys, Timing: cfg.Timing, Name: cfg.System.ComputerName,
		OnState: c.stateChanged, OnMessage: c.handle, OnSignal: c.heard, OnLog: cfg.Log, Held: cfg.Held,
	})
	c.tr = files.New(files.Config{
		Send:           c.link.Send,
		OpenChannel:    c.link.OpenChannel,
		Route:          func() string { return cfg.Prefs.Str("transferRoute") },
		ImagesByBT:     func() bool { return cfg.Prefs.Str("imageRoute") == "bluetooth" },
		Receive:        func() bool { return cfg.Prefs.Bool("receiveFiles") },
		ClipImages:     func() bool { return cfg.Prefs.Bool("clipFromPhone") && cfg.Prefs.Bool("clipImages") },
		DirectLink:     c.directLinkFor,
		Downloads:      cfg.System.Downloads(),
		Temp:           filepath.Join(cfg.Temp, "transfers"),
		Addresses:      cfg.Addresses,
		MarkDownloaded: cfg.System.MarkDownloaded,
		OnProgress:     c.progress,
		OnDone:         c.transferDone,
	})
	return c
}

// Start runs the core until ctx ends.
func (c *Core) Start(ctx context.Context) {
	c.ctx = ctx
	os.RemoveAll(filepath.Join(c.cfg.Temp, "transfers")) // what is left from last time was someone else's to take
	c.loadIcons()
	c.link.Run(ctx)
	c.mu.Lock()
	c.s.Link = c.link.State()
	c.mu.Unlock()
	c.startPresence()
	c.startClipboard()
	c.startMedia()
	go func() {
		t := time.NewTicker(60 * time.Second)
		defer t.Stop()
		for {
			c.sendComputerStatus()
			select {
			case <-t.C:
			case <-ctx.Done():
				c.tr.Close()
				if c.cfg.Mirror != nil {
					c.cfg.Mirror.StopAll() // the windows close with the app, as the legacy app's do
				}
				return
			}
		}
	}()
}

// Link is the link, for pairing from the settings.
func (c *Core) Link() *link.Link { return c.link }

// Snapshot is what the windows show now.
func (c *Core) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.s
	s.Notifs = slices.Clone(s.Notifs)
	for i := range s.Notifs {
		s.Notifs[i].Icon = c.icons[s.Notifs[i].Pkg]
		s.Notifs[i].Draft = c.drafts[s.Notifs[i].Key]
	}
	s.Apps = slices.Clone(s.Apps)
	s.Sources = slices.Clone(s.Sources)
	s.Transfers = slices.Clone(s.Transfers)
	if len(s.Transfers) > 0 {
		s.Transfer = &s.Transfers[0]
	}
	if c.cfg.Banners != nil {
		s.BannersOK = c.cfg.Banners.Allowed()
	}
	s.LeftBehind = c.leftBehind()
	if co := c.media.carryOn; co != nil {
		cp := *co
		s.CarryOn = &cp
	}
	return s
}

func (c *Core) changed() {
	go func() {
		c.checkCarryOn()
		c.cfg.OnChange()
	}()
	if c.cfg.Media != nil {
		go c.offerDevices()
	}
}

func (c *Core) ready() bool { return c.link.Ready() }

func (c *Core) send(m proto.Msg) { c.link.Send(m) }

// Say shows a short line about something that just happened, for a few seconds.
func (c *Core) Say(text string) {
	c.mu.Lock()
	c.s.Notice = text
	c.noticeGen++
	gen := c.noticeGen
	c.mu.Unlock()
	c.changed()
	d := 5 * time.Second
	if len(text) > 60 {
		d = 10 * time.Second
	}
	time.AfterFunc(d, func() {
		c.mu.Lock()
		if c.noticeGen == gen {
			c.s.Notice = ""
		}
		c.mu.Unlock()
		c.changed()
	})
}

// ForPhone is the cfg message: what the phone should send at all.
func (c *Core) forPhone() proto.Msg {
	p := c.cfg.Prefs
	blocked := []any{}
	for _, b := range p.Strings("blocked") {
		blocked = append(blocked, b)
	}
	return proto.M("cfg", "blocked", blocked, "skipSilent", p.Bool("skipSilent"), "notifs", p.Bool("mirrorNotifs"), "media", p.Bool("showPhoneMedia"))
}

// SettingChanged is called by the app when a setting changes.
func (c *Core) SettingChanged(key string) {
	switch key {
	case "blocked", "skipSilent", "mirrorNotifs", "showPhoneMedia":
		c.send(c.forPhone())
		if key == "showPhoneMedia" && !c.cfg.Prefs.Bool("showPhoneMedia") {
			c.mu.Lock()
			c.s.PhoneMedia = nil
			c.mu.Unlock()
			c.changed()
		}
		c.resendMedia()
	case "sendMacMedia", "macMediaSource":
		c.resendMedia()
	case "quietPhoneAtMac":
		c.updateQuiet()
	case "handoff", "offerOnWake", "offerLeftBehind":
		c.changed()
	case "phoneTheme":
		c.sendTheme(false)
	}
}

func (c *Core) stateChanged(s link.State) {
	c.mu.Lock()
	was := c.s.Link
	c.s.Link = s
	if s.Phase != link.PhaseReady && was.Phase == link.PhaseReady {
		c.s.PhoneMedia, c.s.Ringing, c.s.Battery, c.s.Awake, c.s.Signal = nil, false, -1, true, nil
		clear(c.callKeys)
		c.callOn, c.pausedForCall = false, false
	}
	c.mu.Unlock()
	if s.Phase == link.PhaseReady {
		// Again here: the one sent during pairing arrives before the phone accepts messages.
		c.send(proto.M("hi", "name", c.cfg.System.ComputerName(), "v", 1))
		c.send(c.forPhone())
		c.sendTheme(true)
		c.mu.Lock()
		c.s.ComputerBat = -2 // forces the next status out
		c.mu.Unlock()
		c.sendComputerStatus()
		c.send(proto.M("apps_req"))
		c.resendMedia()
		time.AfterFunc(3*time.Second, c.snapshotToPhone)
	}
	c.watchForLeaving(was, s)
	c.changed()
}

// handle runs on the link's goroutine: quick work only.
func (c *Core) handle(m proto.Msg) {
	switch m.T() {
	case "hi":
		name := m.Str("name")
		if name == "" {
			name = "Phone"
		}
		c.mu.Lock()
		c.s.PhoneName = name
		c.mu.Unlock()
		go c.cfg.Prefs.Set("phoneName", name)
	case "status":
		c.gotStatus(m)
	case "notif":
		c.gotNotif(m)
	case "notif_rm":
		c.notifGone(m.Str("key"))
	case "notif_sync":
		c.notifSync(m.Strings("keys"))
	case "icon":
		c.gotIcon(m.Str("pkg"), m.Str("d"))
	case "apps":
		var list []PhoneApp
		for _, a := range m.List("list") {
			if a.Str("pkg") != "" && a.Str("name") != "" {
				list = append(list, PhoneApp{Pkg: a.Str("pkg"), Name: a.Str("name")})
			}
		}
		if len(list) > 0 {
			c.mu.Lock()
			c.s.Apps = list
			c.mu.Unlock()
		}
	case "clip":
		if c.cfg.Prefs.Bool("clipFromPhone") {
			c.clipReceived(m.Str("text"), time.Duration(m.Int("age", 0))*time.Millisecond)
		}
	case "ring_state":
		c.mu.Lock()
		c.s.Ringing = m.Bool("on", false)
		c.mu.Unlock()
	case "open":
		// A page shared on the phone with "Open on Mac": web addresses only.
		if c.cfg.Prefs.Bool("openLinks") {
			go func() {
				if c.cfg.System.OpenURL(m.Str("url")) == nil {
					c.Say("Opened a page from the phone")
				}
			}()
		}
	case "file_req":
		c.tr.Incoming(m)
	case "file_done":
		c.tr.Finished(m)
	case "file_cancel":
		c.tr.PeerCancelled(m)
	case "l2cap":
		c.tr.ChannelOffered(m)
	case "net_fail":
		c.tr.Unreachable(m)
	case "shot_fail":
		c.Say(orDefault(m.Str("why"), "The phone couldn't take a screenshot"))
	case "photo_fail":
		c.tr.PhotoCancelled(m.Str("id"))
		c.photoEnded(m.Str("id"), photoAnswer{err: errors.New(orDefault(m.Str("why"), "The phone didn't take a photo"))})
	case "lock_mac":
		if c.cfg.Prefs.Bool("phoneCanLockMac") {
			c.lockComputer("asked from the phone")
		}
	case "softap_state":
		c.softapState(m)
	case "adb_info":
		c.adbInfo(m)
	case "media", "art", "art_req", "mcmd", "handoff", "queue":
		c.mediaMessage(m)
	}
	c.changed()
}

func orDefault(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// ---- status ----

func (c *Core) gotStatus(m proto.Msg) {
	dnd := m.Bool("dnd", false)
	awake := m.Bool("awake", true)
	c.mu.Lock()
	c.s.Battery = int(m.Int("battery", -1))
	c.s.Charging = m.Bool("charging", false)
	c.s.ListenerOK = m.Bool("listener", true)
	c.s.AutoClip = m.Bool("autoClip", false)
	wasDND := c.s.DND
	c.s.DND = dnd
	c.s.Awake = awake
	c.mu.Unlock()
	if awake {
		c.phoneWoke()
	}
	if dnd != wasDND {
		name := c.cfg.Prefs.Str("dndOffShortcut")
		if dnd {
			name = c.cfg.Prefs.Str("dndOnShortcut")
		}
		if strings.TrimSpace(name) != "" {
			go c.cfg.System.RunShortcut(name)
		}
	}
	c.checkBattery()
}

var lowWarned struct {
	sync.Mutex
	on bool
}

func (c *Core) checkBattery() {
	p := c.cfg.Prefs
	c.mu.Lock()
	b, ch, name := c.s.Battery, c.s.Charging, c.s.PhoneName
	c.mu.Unlock()
	if !p.Bool("lowBatteryAlert") || b < 0 {
		return
	}
	lowWarned.Lock()
	defer lowWarned.Unlock()
	level := p.Int("lowBatteryLevel")
	if b <= level && !ch {
		if !lowWarned.on {
			lowWarned.on = true
			go c.cfg.Notifier.Post(Notice{ID: "local.battery", Title: orDefault(name, "Phone") + " battery is low", Body: "Time to charge it.", Sound: true})
		}
	} else if ch || b > level+3 {
		lowWarned.on = false
	}
}

func (c *Core) sendComputerStatus() {
	if !c.ready() {
		return
	}
	level, charging, ok := c.cfg.System.Battery()
	if !ok {
		level = -1
	}
	c.mu.Lock()
	key := level*2 + map[bool]int{true: 1}[charging]
	same := c.s.ComputerBat == key
	c.s.ComputerBat = key
	c.mu.Unlock()
	if !same {
		c.send(proto.M("status", "battery", level, "charging", charging))
	}
}

// ---- simple actions ----

// Ring makes the phone ring (or stop).
func (c *Core) Ring(on bool) {
	c.send(proto.M("ring", "on", on))
	c.mu.Lock()
	c.s.Ringing = on
	c.mu.Unlock()
	c.changed()
}

// SetPhoneDND switches the phone's Do Not Disturb.
func (c *Core) SetPhoneDND(on bool) { c.send(proto.M("dnd", "on", on)) }

// SilenceCall silences the phone's ringer for the call now.
func (c *Core) SilenceCall() { c.send(proto.M("call_cmd", "cmd", "silence")) }

// ScreenshotPhone asks the phone for a picture of its screen onto this clipboard (root on the phone).
func (c *Core) ScreenshotPhone() {
	if !c.ready() {
		c.Say("The phone isn't connected")
		return
	}
	c.send(proto.M("shot_req"))
	c.Say("Taking a screenshot of the phone…")
}

// SendLink sends a web address to the phone, which shows it as a notification.
func (c *Core) SendLink(url string) {
	if !c.ready() {
		c.Say("The phone isn't connected")
		return
	}
	c.send(proto.M("link", "url", url))
	c.Say("Sent the page to the phone")
}

// SendFiles sends files to the phone.
// SendText is "Send to Phone" with text chosen in another app: a link opens on the phone, other text lands on the
// phone's clipboard. Off with its switch (sendToPhone).
func (c *Core) SendText(text string) {
	text = strings.TrimSpace(text)
	if text == "" || !c.cfg.Prefs.Bool("sendToPhone") {
		return
	}
	if !c.ready() {
		c.Say("The phone isn't connected")
		return
	}
	if u, err := url.Parse(text); err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && !strings.ContainsAny(text, " \n") {
		c.SendLink(text)
		return
	}
	c.send(proto.M("clip", "text", text))
	c.Say("On the phone's clipboard")
}

// SendFilesFromService is "Send to Phone" with files chosen in another app (its own switch, sendToPhone).
func (c *Core) SendFilesFromService(paths []string) {
	if c.cfg.Prefs.Bool("sendToPhone") {
		c.SendFiles(paths)
	}
}

func (c *Core) SendFiles(paths []string) {
	if !c.ready() {
		c.Say("The phone isn't connected")
		return
	}
	// Files sent together are one batch: one row of progress, cancelled as a whole.
	var batch string
	if len(paths) > 1 {
		batch = files.NewBatch()
		c.Say(fmt.Sprintf("Sending %d files…", len(paths)))
	}
	for i, p := range paths {
		name := filepath.Base(p)
		if batch == "" {
			c.Say("Sending " + name + "…")
		}
		go c.sendPart(p, name, files.Part{Batch: batch, N: i + 1, Of: len(paths)}, false, false)
	}
}

// CancelTransfer cancels a transfer under way, either way: id is a Snapshot.Transfers ID ("" cancels them all).
// The phone is told; it reports whether there was anything to cancel.
func (c *Core) CancelTransfer(id string) bool {
	if id != "" {
		return c.tr.Cancel(id)
	}
	any := false
	for _, b := range c.tr.Cancellable() {
		any = c.tr.Cancel(b) || any
	}
	return any
}

// sendFile sends one file; a PNG is first made smaller as chosen (Settings › Files), off the caller's goroutine
// (a full-screen screenshot takes a second or so).
func (c *Core) sendFile(path, name string, clip, temporary bool) {
	c.sendPart(path, name, files.Part{}, clip, temporary)
}

func (c *Core) sendPart(path, name string, part files.Part, clip, temporary bool) {
	if mode := c.cfg.Prefs.Str("imageShrink"); mode != slim.Off && strings.EqualFold(filepath.Ext(path), ".png") {
		if data, err := os.ReadFile(path); err == nil {
			if small, ext, err := slim.PNG(data, mode); err == nil {
				dir := filepath.Join(c.cfg.Temp, "transfers")
				os.MkdirAll(dir, 0o700)
				if f, err := os.CreateTemp(dir, "slim-*"+ext); err == nil {
					_, werr := f.Write(small)
					f.Close()
					if werr == nil {
						c.cfg.Log(fmt.Sprintf("a picture was made %d%% smaller before sending (%s)", 100-100*len(small)/max(1, len(data)), mode))
						if temporary {
							os.Remove(path)
						}
						path, temporary = f.Name(), true
						if ext == ".jpg" {
							name = strings.TrimSuffix(name, filepath.Ext(name)) + ".jpg"
						}
					} else {
						os.Remove(f.Name())
					}
				}
			}
		}
	}
	if _, err := c.tr.SendPart(path, name, part, clip, temporary); err != nil {
		if temporary {
			os.Remove(path)
		}
		if !clip && err != files.ErrCancelled {
			c.Say("Couldn't read " + name)
		}
	}
}

// ---- icons ----

func (c *Core) iconPath(pkg string) string {
	return filepath.Join(c.cfg.Icons, strings.NewReplacer("/", "_", `\`, "_", "..", "_").Replace(pkg)+".png")
}

func (c *Core) loadIcons() {
	entries, _ := os.ReadDir(c.cfg.Icons)
	for _, e := range entries {
		if b, err := os.ReadFile(filepath.Join(c.cfg.Icons, e.Name())); err == nil && len(b) > 0 && len(b) < 256<<10 {
			c.icons[strings.TrimSuffix(e.Name(), ".png")] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		}
	}
}

func (c *Core) gotIcon(pkg, d string) {
	if pkg == "" {
		return
	}
	b, err := base64.StdEncoding.DecodeString(d)
	if err != nil || len(b) > 256<<10 {
		return
	}
	// An empty file records "the phone has no icon for this", so it isn't asked for again.
	os.MkdirAll(c.cfg.Icons, 0o700)
	os.WriteFile(c.iconPath(pkg), b, 0o600)
	if len(b) > 0 {
		c.mu.Lock()
		c.icons[pkg] = "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
		c.mu.Unlock()
	}
}

func (c *Core) needIcon(pkg string) {
	if _, err := os.Stat(c.iconPath(pkg)); err != nil {
		c.send(proto.M("icon_req", "pkg", pkg))
	}
}

// ---- files ----

func (c *Core) progress(p files.Progress) {
	c.mu.Lock()
	i := slices.IndexFunc(c.s.Transfers, func(q files.Progress) bool { return q.ID == p.ID })
	switch {
	case p.Done:
		if i >= 0 {
			c.s.Transfers = slices.Delete(slices.Clone(c.s.Transfers), i, i+1)
		}
		pp := p
		c.s.Ended = &pp
	case i >= 0:
		c.s.Transfers = slices.Clone(c.s.Transfers)
		c.s.Transfers[i] = p
	default:
		c.s.Transfers = append(slices.Clone(c.s.Transfers), p)
	}
	c.mu.Unlock()
	if p.Done && p.Cancelled {
		c.Say(files.Outcome(p)) // said once for the batch; its files' own ends say nothing
	}
	c.changed()
}

func (c *Core) transferDone(r files.Result) {
	switch {
	case r.Clip:
		if r.OK && r.Path != "" {
			if b, err := os.ReadFile(r.Path); err == nil {
				c.clipImageReceived(b)
			}
			os.Remove(r.Path)
		}
	case r.Photo != "":
		c.photoArrived(r)
	case r.Cancelled:
		// Not a failure: the batch's end says it (progress), with no notification.
	default:
		c.Say(r.Note)
		if !r.Sending && r.OK {
			go c.cfg.Notifier.Post(Notice{ID: "local.file." + r.ID, Title: "From the phone", Body: r.Note})
		} else if c.cfg.Prefs.Bool("transferNotif") || !r.OK {
			title := "Sent to the phone"
			if !r.OK {
				title = "Not sent"
			}
			go c.cfg.Notifier.Post(Notice{ID: "local.file." + r.ID, Title: title, Body: r.Note})
		}
	}
	if !c.tr.Busy() {
		c.directDownSoon()
	}
}
