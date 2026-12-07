package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	ms "goobkit/mediasource"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"gooblink/internal/ble"
	"gooblink/internal/core"
	"gooblink/internal/link"
	"gooblink/internal/media"
	"gooblink/internal/mirror"
	"gooblink/internal/platform"
)

// prefs reads the settings file through the core's defaults.
type prefs struct{ s *Settings }

func (p prefs) get(k string) any {
	if v, ok := p.s.Get(k); ok {
		return v
	}
	return core.Defaults[k]
}
func (p prefs) Bool(k string) bool        { return core.AsBool(p.get(k)) }
func (p prefs) Int(k string) int          { return core.AsInt(p.get(k)) }
func (p prefs) Str(k string) string       { return core.AsStr(p.get(k)) }
func (p prefs) Strings(k string) []string { return core.AsStrings(p.get(k)) }
func (p prefs) Set(k string, v any) error { return p.s.Set(k, v, "core") }

// notifier shows the phone's notifications with the system's own (Wails' notifications service: UserNotifications
// on macOS, toasts on Windows, the D-Bus notification service on Linux). The buttons of a notification are a
// category, registered once for each set of buttons.
type notifier struct {
	ns    *notifications.NotificationService
	mu    sync.Mutex
	cats  map[string]bool
	asked bool
}

func (n *notifier) Post(x core.Notice) error {
	n.mu.Lock()
	if !n.asked {
		n.asked = true
		n.mu.Unlock()
		if ok, _ := n.ns.CheckNotificationAuthorization(); !ok {
			n.ns.RequestNotificationAuthorization()
		}
	} else {
		n.mu.Unlock()
	}
	opt := notifications.NotificationOptions{ID: x.ID, Title: x.Title, Subtitle: x.Subtitle, Body: x.Body,
		Data: map[string]any{"id": x.ID}}
	if !x.Sound {
		opt.Sound = &notifications.NotificationSound{Silent: true}
	}
	if x.Icon != "" {
		opt.Attachments = []notifications.NotificationAttachment{{ID: "icon", Path: x.Icon}}
	}
	if len(x.Actions) == 0 && !x.Reply {
		return n.ns.SendNotification(opt)
	}
	sum := sha256.Sum256([]byte(strings.Join(x.Actions, "\x00") + map[bool]string{true: "\x01r"}[x.Reply]))
	cat := "gl-" + hex.EncodeToString(sum[:6])
	n.mu.Lock()
	known := n.cats[cat]
	n.cats[cat] = true
	n.mu.Unlock()
	if !known {
		c := notifications.NotificationCategory{ID: cat, HasReplyField: x.Reply, ReplyPlaceholder: "Reply", ReplyButtonTitle: "Send"}
		for _, a := range x.Actions {
			c.Actions = append(c.Actions, notifications.NotificationAction{ID: a, Title: a})
		}
		if err := n.ns.RegisterNotificationCategory(c); err != nil {
			return err
		}
	}
	opt.CategoryID = cat
	return n.ns.SendNotificationWithActions(opt)
}

func (n *notifier) Remove(ids ...string) {
	for _, id := range ids {
		n.ns.RemoveDeliveredNotification(id)
	}
}

// quietNotifier writes to the log instead (the development simulator: nothing reaches the system).
type quietNotifier struct{}

func (quietNotifier) Post(x core.Notice) error { log.Printf("notification %s", x.ID); return nil }
func (quietNotifier) Remove(...string)         {}

// memKeys holds the pairing key only while the app runs (GOOBLINK_KEYCHAIN=memory: a development build signed
// ad hoc changes identity every build, and the keychain would ask each time).
type memKeys struct{ k []byte }

func (m *memKeys) Load() ([]byte, error) { return m.k, nil }
func (m *memKeys) Save(b []byte) error   { m.k = b; return nil }
func (m *memKeys) Delete() error         { m.k = nil; return nil }

// The keychain service and account of the pairing key: not the legacy app's, so the two never meet.
const keyService, keyAccount = "dev.goob.link", "pairing-key"

// start builds the core with this system's parts and runs it.
func start(app *application.App, settings *Settings, ns *notifications.NotificationService, svc *Link) {
	dir, _ := os.UserCacheDir()
	cache := filepath.Join(dir, appSettings)
	cfg := core.Config{
		Prefs:     prefs{settings},
		Clipboard: platform.NewClipboard(),
		Screen:    platform.NewScreen(),
		System:    platform.NewSystem(),
		Banners:   platform.NewBanners(appName),
		WiFi:      platform.NewWiFi(),
		Temp:      filepath.Join(cache, "tmp"),
		Icons:     filepath.Join(cache, "icons"),
		Log:       func(s string) { log.Print(s) },
		OnChange:  svc.changed,
	}
	n := &notifier{ns: ns, cats: map[string]bool{}}
	cfg.Notifier = n
	if os.Getenv("GOOBLINK_KEYCHAIN") == "memory" {
		cfg.Keys = &memKeys{}
	} else {
		cfg.Keys = platform.NewKeyStore(keyService, keyAccount)
	}
	if sim := simulate(&cfg); sim {
		cfg.Notifier = quietNotifier{}
	} else {
		cfg.Radio = ble.NewRadio()
		cfg.Mirror = mirror.New("", "", cfg.Log) // never in the simulator: it would reach a real phone through adb
		// The legacy app and this one can't share the phone (one LE connection, one pairing slot): while it runs,
		// this one keeps off and says so.
		cfg.Held = func() string {
			if platform.LegacyRunning() {
				return "The older GoobLink app is using the phone. Quit it to use this one."
			}
			return ""
		}
	}
	id, _ := ms.OwnIdentity()
	if id == "" {
		id = appID
	}
	svc.sources = media.New(media.Config{Me: ms.ConsumerInfo{ID: id, Name: appName}, Log: cfg.Log,
		OnMove: func(source string, m ms.Move) {
			if c := svc.running.Load(); c != nil {
				c.MoveFor(source, m.Device, m.To)
			}
		}})
	cfg.Media = svc.sources
	svc.banners = cfg.Banners
	svc.app = app
	cfg.Announce = func(a core.Announcement) { svc.bar.announce(a) }
	if svc.suiteTheme != nil {
		cfg.Theme = func() core.SuiteColour {
			s := svc.suiteTheme.Get()
			return core.SuiteColour{Seed: s.Seed, Tint: s.Tint}
		}
	}
	c := core.New(cfg)
	svc.core = c
	settings.onChange = c.SettingChanged
	// "Send to Phone" in the Services menu (macOS; Windows and Linux planned: see internal/platform/other.go).
	platform.RegisterServices(c.SendFilesFromService, c.SendText)
	ns.OnNotificationResponse(func(r notifications.NotificationResult) {
		if r.Error != nil {
			return
		}
		action := r.Response.ActionIdentifier
		switch action {
		case notifications.DefaultActionIdentifier:
			action = ""
		case "TEXT_REPLY":
			action = "reply"
		}
		c.Respond(r.Response.ID, action, r.Response.UserText)
	})
	ctx := context.Background()
	svc.sources.Run(ctx)
	c.Start(ctx)
	svc.running.Store(c)
	go func() {
		for range time.Tick(time.Second) {
			svc.changed() // positions and countdowns move on
		}
	}()
}

var _ link.Radio = nil
