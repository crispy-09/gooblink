//go:build goobdev

package main

import (
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"gooblink/internal/core"
	"gooblink/internal/heur"
	"gooblink/internal/phonesim"
	"gooblink/internal/proto"
)

// simulate runs the app against the simulated phone (GOOBLINK_SIM=1, development builds only): no Bluetooth, no
// system notifications, a clipboard and a screen of its own, so nothing on this computer or any real phone is
// touched. The phone starts paired, with sample notifications and music.
func simulate(cfg *core.Config) bool {
	if os.Getenv("GOOBLINK_SIM") != "1" {
		return false
	}
	phone := phonesim.New(phonesim.Options{Name: "Test Phone"})
	key := proto.Random(32)
	phone.SetKey(key)
	cfg.Radio = phone.Radio()
	cfg.Keys = &memKeys{k: key}
	cfg.Clipboard = &simClipboard{}
	cfg.Screen = simScreen{}
	cfg.Banners = simBanners{}
	cfg.WiFi = nil
	go func() {
		for !phone.Ready() {
			time.Sleep(100 * time.Millisecond)
		}
		phone.SetRSSI(-58)
		phone.SetBattery(76, false)
		now := time.Now().UnixMilli()
		phone.Post(phonesim.Notif{Key: "s1", Pkg: "dev.example.chat", App: "Chat", Title: "Sam", Text: "Are we still on for six?", Time: now - 60_000, CanReply: true, Actions: []string{"Mark as read"}})
		phone.Post(phonesim.Notif{Key: "s2", Pkg: "dev.example.mail", App: "Mail", Title: "Weekly summary", Text: "Your report for the week is ready.", Time: now - 600_000})
		phone.Post(phonesim.Notif{Key: "s3", Pkg: "dev.example.bank", App: "Bank", Title: "Bank", Text: "Your verification code is 482913", Time: now - 1_200_000})
		phone.SetMedia(proto.M("media", "pkg", "dev.example.player", "app", "Player", "title", "Sample Song", "artist", "Sample Artist",
			"album", "Sample Album", "dur", 214000, "pos", 83000, "playing", true, "rate", 1.0, "art", "", "search", true, "queue", true,
			"sessions", []any{map[string]any{"pkg": "dev.example.player", "app": "Player", "playing": true}}))
		log.Print("simulated phone ready")
		if os.Getenv("GOOBLINK_SIM_DEMO") == "1" {
			// News arriving later, for trying the Touch Bar plugin and the banners: a message, a login code, a call.
			go func() {
				time.Sleep(10 * time.Second)
				phone.Post(phonesim.Notif{Key: "d1", Pkg: "dev.example.chat", App: "Chat", Title: "Alex", Text: "Lunch at one?", CanReply: true, Actions: []string{"Mark as read"}})
				time.Sleep(15 * time.Second)
				phone.Post(phonesim.Notif{Key: "d2", Pkg: "dev.example.bank", App: "Bank", Title: "Bank", Text: "Your sign-in code is 731904"})
				time.Sleep(25 * time.Second)
				phone.Post(phonesim.Notif{Key: "d3", Pkg: "dev.example.dialer", App: "Phone", Title: "Alex", Text: "Incoming call", Call: true, Actions: []string{"Answer", "Decline"}})
				time.Sleep(20 * time.Second)
				phone.Remove("d3")
			}()
		}
		seen := 0
		for range time.Tick(500 * time.Millisecond) {
			if n := len(phone.Received("mnotif")); n != seen {
				seen = n
				log.Printf("the simulated phone has %d notification(s) from the computer", n)
			}
		}
	}()
	return true
}

type simClipboard struct {
	mu   sync.Mutex
	seq  int64
	text string
}

func (c *simClipboard) Seq() int64 { c.mu.Lock(); defer c.mu.Unlock(); return c.seq }
func (c *simClipboard) Text() (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text, c.text != ""
}
func (c *simClipboard) Concealed() bool     { return false }
func (c *simClipboard) HasFiles() bool      { return false }
func (c *simClipboard) PNG() ([]byte, bool) { return nil, false }
func (c *simClipboard) SetPNG([]byte) error { return nil }
func (c *simClipboard) SetText(s string) error {
	c.mu.Lock()
	c.text = s
	c.seq++
	c.mu.Unlock()
	return nil
}

type simScreen struct{}

func (simScreen) Lock() error                      { log.Print("(simulator) would lock the screen"); return nil }
func (simScreen) IdleSeconds() float64             { return 0 }
func (simScreen) FrontApp() string                 { return "" }
func (simScreen) Watch(func(bool), func(), func()) {}

type simBanners struct{}

func (simBanners) Allowed() bool          { return false }
func (simBanners) Ask()                   {}
func (simBanners) Current() []heur.Banner { return nil }

// devView opens the window at a pane (GOOBLINK_PANE) or shows the menu bar panel (GOOBLINK_PANEL=1), so
// screenshots can be taken without clicking.
func devView() (pane string, panel bool) {
	return os.Getenv("GOOBLINK_PANE"), os.Getenv("GOOBLINK_PANEL") == "1"
}

// devSize opens the window at GOOBLINK_WINDOW=<width>x<height> (points), for screenshots at a narrow or wide size.
func devSize() (w, h int) {
	fmt.Sscanf(os.Getenv("GOOBLINK_WINDOW"), "%dx%d", &w, &h)
	return w, h
}

// instanceID is the single-instance key. The simulator has its own, so it runs beside an installed GoobLink
// instead of handing over to it (which would bring that app's window forward and quit).
func instanceID() string {
	if os.Getenv("GOOBLINK_SIM") == "1" {
		return appID + ".sim"
	}
	return appID
}
