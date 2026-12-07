package main

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"goobkit/theme"

	"gooblink/internal/core"
	"gooblink/internal/link"
	"gooblink/internal/media"
	"gooblink/internal/platform"
)

// Link is the frontend's way to the core: what the windows show (Snapshot, pushed as "link:changed") and what
// they can do. Bound as a Wails service.
type Link struct {
	app     *application.App
	core    *core.Core
	sources *media.Sources
	banners platform.Banners
	bar     *barFeed
	// suiteTheme is the shared theme, whose colour the phone app follows.
	suiteTheme *theme.Service
	running    atomic.Pointer[core.Core] // the core once it runs, for callbacks from other goroutines

	mu      sync.Mutex
	pending bool
}

// themeChanged passes a change of the suite theme to the core, once it runs.
func (l *Link) themeChanged() {
	if c := l.running.Load(); c != nil {
		c.ThemeChanged()
	}
}

// changed pushes a fresh snapshot to the windows, at most every 100 ms.
func (l *Link) changed() {
	l.mu.Lock()
	if l.pending || l.app == nil {
		l.mu.Unlock()
		return
	}
	l.pending = true
	l.mu.Unlock()
	time.AfterFunc(100*time.Millisecond, func() {
		l.mu.Lock()
		l.pending = false
		l.mu.Unlock()
		v := l.Snapshot()
		l.app.Event.Emit("link:changed", v)
		l.bar.snapshot(v.Snapshot)
	})
}

// View is what the windows show.
type View struct {
	core.Snapshot
	Paired       bool   `json:"paired"`
	MediaProblem string `json:"mediaProblem"`
}

// Snapshot is the state now.
func (l *Link) Snapshot() View {
	v := View{Snapshot: l.core.Snapshot(), Paired: l.core.Link().Paired()}
	if l.sources != nil {
		v.MediaProblem = l.sources.Problem()
	}
	return v
}

// ---- pairing ----

func (l *Link) BeginPairing()   { l.core.Link().BeginPairing() }
func (l *Link) ConfirmPairing() { l.core.Link().ConfirmPairing() }
func (l *Link) CancelPairing()  { l.core.Link().CancelPairing() }
func (l *Link) Unpair()         { l.core.Link().Unpair() }

// ---- the phone ----

func (l *Link) Ring(on bool)                     { l.core.Ring(on) }
func (l *Link) SetPhoneDND(on bool)              { l.core.SetPhoneDND(on) }
func (l *Link) SilenceCall()                     { l.core.SilenceCall() }
func (l *Link) LockPhone()                       { l.core.LockPhone() }
func (l *Link) SetHotspot(on bool)               { l.core.SetHotspot(on) }
func (l *Link) ShowPhone(kind, pkg, name string) { l.core.ShowPhone(kind, pkg, name) }
func (l *Link) CanMirror() bool                  { return l.core != nil && l.core.CanMirror() }
func (l *Link) ScreenshotPhone()                 { l.core.ScreenshotPhone() }
func (l *Link) SendLink(url string)              { l.core.SendLink(url) }
func (l *Link) Dismiss(key string)               { l.core.Dismiss(key) }

// Reply answers a notification; false when the phone is out of reach (the text is kept as a draft).
func (l *Link) Reply(key, text string) bool { return l.core.Reply(key, text) }
func (l *Link) Act(key string, i int)       { l.core.Act(key, i) }
func (l *Link) OpenOnPhone(key string)      { l.core.OpenOnPhone(key) }

// AskBanners opens the system's request for reading other apps' banners (macOS: Accessibility).
func (l *Link) AskBanners() {
	if l.banners != nil {
		l.banners.Ask()
	}
}

// ---- music ----

func (l *Link) PhoneCommand(cmd string, value float64, pkg string) {
	l.core.PhoneCommand(cmd, value, pkg)
}
func (l *Link) ComputerCommand(cmd string, value float64) { l.core.ComputerCommand(cmd, value) }
func (l *Link) MoveToComputer()                           { l.core.MoveToComputer() }
func (l *Link) MoveToPhone()                              { l.core.MoveToPhone() }
func (l *Link) TakeLeftBehind()                           { l.core.TakeLeftBehind() }

// ---- files ----

// ChooseAndSend lets the user pick files and sends them to the phone.
func (l *Link) ChooseAndSend() {
	paths, err := l.app.Dialog.OpenFile().
		SetTitle("Send to the phone").
		CanChooseFiles(true).
		CanChooseDirectories(false).
		PromptForMultipleSelection()
	if err != nil || len(paths) == 0 {
		return
	}
	l.core.SendFiles(paths)
}

// SendFiles sends files dropped on a window.
func (l *Link) SendFiles(paths []string) { l.core.SendFiles(paths) }

// CancelTransfer cancels a transfer under way, either way (id: a transfer's id from the snapshot); the phone is told.
func (l *Link) CancelTransfer(id string) bool { return l.core.CancelTransfer(id) }

var _ = link.PhaseReady
