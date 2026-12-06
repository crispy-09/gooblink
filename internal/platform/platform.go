// Package platform holds what GoobLink needs from the system it runs on, one interface per job (the plan's table
// "What is tied to macOS today"). macOS implements each; Windows and Linux implement what is simple and say
// ErrUnsupported for the rest, with the plan for them written beside the stub.
//
// Not here: Bluetooth (internal/ble), notifications (Wails' notifications service, which already covers
// UserNotifications, Windows toasts and D-Bus notifications, wrapped in the app), what plays on the computer
// (media sources, internal/media).
package platform

import (
	"errors"

	"gooblink/internal/heur"
)

// ErrUnsupported is returned by a feature this system doesn't have (yet).
var ErrUnsupported = errors.New("not available on this system")

// Clipboard is the system clipboard.
type Clipboard interface {
	// Seq moves on with every change to the clipboard, by any app.
	Seq() int64
	Text() (string, bool)
	// Concealed: a password manager marked what is there as secret or transient.
	Concealed() bool
	// HasFiles: files were copied (in a file manager).
	HasFiles() bool
	// PNG is a copied picture (none when there is text as well).
	PNG() ([]byte, bool)
	SetText(string) error
	SetPNG([]byte) error
}

// Screen is the session's screen: locking it, and what the person at it is doing.
type Screen interface {
	// Lock locks the screen the way the system's own Lock Screen does.
	Lock() error
	// IdleSeconds since the last keyboard or mouse input.
	IdleSeconds() float64
	// FrontApp is the app in front (a bundle id on macOS, an executable name elsewhere).
	FrontApp() string
	// Watch reports the screen locking and unlocking, and the computer going to sleep and waking. Callbacks come
	// on any goroutine.
	Watch(onLock func(locked bool), onSleep, onWake func())
}

// System is the rest.
type System interface {
	// ComputerName is the name set in the system's settings, "" when none worth showing.
	ComputerName() string
	// Battery: level in percent and charging; ok false on a computer without one.
	Battery() (level int, charging, ok bool)
	// RunShortcut runs a shortcut by name (macOS Shortcuts).
	RunShortcut(name string) error
	// OpenURL opens an http or https address in the default browser.
	OpenURL(url string) error
	// MarkDownloaded marks a file as come from elsewhere, so the system asks before running it.
	MarkDownloaded(path string)
	// Downloads is the user's Downloads folder.
	Downloads() string
}

// Banners reads other apps' notifications on screen (macOS: the Accessibility permission), so a phone
// notification an app on the computer already shows isn't shown twice.
type Banners interface {
	Allowed() bool
	// Ask opens the system's permission request.
	Ask()
	Current() []heur.Banner
}

// WiFi joins the phone's own network for a direct link and returns to the usual one.
type WiFi interface {
	// Address is this computer's IPv4 address on Wi-Fi ("" for none).
	Address() string
	Join(ssid, pass string) error
	// Leave forgets the phone's network and gets back on the usual Wi-Fi.
	Leave(ssid string)
}
