//go:build darwin

package platform

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework AppKit -framework ApplicationServices -framework IOKit -framework Security -framework SystemConfiguration
#include <stdlib.h>
#include "platform_darwin.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/unix"

	"gooblink/internal/heur"
	"gooblink/internal/link"
)

func goString(p *C.char) string {
	if p == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(p))
	return C.GoString(p)
}

// ---- clipboard ----

type macClipboard struct{}

// NewClipboard is NSPasteboard's general pasteboard.
func NewClipboard() Clipboard { return macClipboard{} }

func (macClipboard) Seq() int64      { return int64(C.pf_pb_seq()) }
func (macClipboard) Concealed() bool { return C.pf_pb_concealed() != 0 }
func (macClipboard) HasFiles() bool  { return C.pf_pb_has_files() != 0 }
func (macClipboard) Text() (string, bool) {
	p := C.pf_pb_text()
	if p == nil {
		return "", false
	}
	return goString(p), true
}
func (macClipboard) SetText(s string) error {
	cs := C.CString(s)
	defer C.free(unsafe.Pointer(cs))
	C.pf_pb_set_text(cs)
	return nil
}
func (macClipboard) PNG() ([]byte, bool) {
	var n C.int
	p := C.pf_pb_png(&n)
	if p == nil {
		return nil, false
	}
	defer C.free(p)
	return C.GoBytes(p, n), true
}
func (macClipboard) SetPNG(b []byte) error {
	if len(b) == 0 || C.pf_pb_set_png(unsafe.Pointer(&b[0]), C.int(len(b))) == 0 {
		return errors.New("not a picture")
	}
	return nil
}

// ---- screen ----

type macScreen struct{}

// NewScreen is the macOS session's screen.
func NewScreen() Screen { return macScreen{} }

func (macScreen) Lock() error {
	if C.pf_lock() != 0 {
		return nil
	}
	// Putting the display to sleep locks when a password is required right after sleep.
	return exec.Command("/usr/bin/pmset", "displaysleepnow").Run()
}

func (macScreen) IdleSeconds() float64 { return float64(C.pf_idle()) }
func (macScreen) FrontApp() string     { return goString(C.pf_front_app()) }

var watchers struct {
	sync.Mutex
	lock        []func(bool)
	sleep, wake []func()
}

func (macScreen) Watch(onLock func(bool), onSleep, onWake func()) {
	watchers.Lock()
	if onLock != nil {
		watchers.lock = append(watchers.lock, onLock)
	}
	if onSleep != nil {
		watchers.sleep = append(watchers.sleep, onSleep)
	}
	if onWake != nil {
		watchers.wake = append(watchers.wake, onWake)
	}
	watchers.Unlock()
	C.pf_watch()
}

//export goScreenLocked
func goScreenLocked(locked C.int) {
	watchers.Lock()
	fs := append([]func(bool){}, watchers.lock...)
	watchers.Unlock()
	for _, f := range fs {
		go f(locked != 0)
	}
}

//export goSleep
func goSleep() {
	watchers.Lock()
	fs := append([]func(){}, watchers.sleep...)
	watchers.Unlock()
	for _, f := range fs {
		f() // synchronously: the system gives a moment before sleeping, and a snapshot must leave first
	}
}

//export goWake
func goWake() {
	watchers.Lock()
	fs := append([]func(){}, watchers.wake...)
	watchers.Unlock()
	for _, f := range fs {
		go f()
	}
}

// ---- system ----

type macSystem struct{}

// NewSystem is macOS.
func NewSystem() System { return macSystem{} }

func (macSystem) ComputerName() string {
	n := goString(C.pf_computer_name())
	if n == "Unknown Device" {
		return ""
	}
	return n
}

func (macSystem) Battery() (int, bool, bool) {
	var level, charging C.int
	if C.pf_battery(&level, &charging) == 0 {
		return -1, false, false
	}
	return int(level), charging != 0, true
}

func (macSystem) RunShortcut(name string) error {
	if strings.TrimSpace(name) == "" {
		return nil
	}
	return exec.Command("/usr/bin/shortcuts", "run", name).Start()
}

func (macSystem) OpenURL(u string) error {
	if heur.WebAddress(u) == "" {
		return errors.New("not a web address")
	}
	return exec.Command("/usr/bin/open", heur.WebAddress(u)).Run()
}

// MarkDownloaded sets the quarantine attribute, as a browser does for a download.
func (macSystem) MarkDownloaded(path string) {
	mark := fmt.Sprintf("0083;%x;GoobLink;", time.Now().Unix())
	_ = unix.Setxattr(path, "com.apple.quarantine", []byte(mark), 0)
}

func (macSystem) Downloads() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, "Downloads")
}

// ---- keychain ----

type keychain struct{ service, account string }

// NewKeyStore keeps the pairing key in the login keychain as a generic password of service/account.
func NewKeyStore(service, account string) link.KeyStore { return keychain{service, account} }

func (k keychain) cs() (*C.char, *C.char, func()) {
	s, a := C.CString(k.service), C.CString(k.account)
	return s, a, func() { C.free(unsafe.Pointer(s)); C.free(unsafe.Pointer(a)) }
}

func (k keychain) Load() ([]byte, error) {
	s, a, free := k.cs()
	defer free()
	var out unsafe.Pointer
	var n, st C.int
	switch C.pf_kc_load(s, a, &out, &n, &st) {
	case 0:
		return nil, nil
	case 1:
		defer C.free(out)
		return C.GoBytes(out, n), nil
	default:
		return nil, fmt.Errorf("keychain error %d", int(st))
	}
}

func (k keychain) Save(b []byte) error {
	if len(b) == 0 {
		return errors.New("empty key")
	}
	s, a, free := k.cs()
	defer free()
	if st := C.pf_kc_save(s, a, unsafe.Pointer(&b[0]), C.int(len(b))); st != 0 {
		return fmt.Errorf("keychain error %d", int(st))
	}
	return nil
}

func (k keychain) Delete() error {
	s, a, free := k.cs()
	defer free()
	if st := C.pf_kc_delete(s, a); st != 0 {
		return fmt.Errorf("keychain error %d", int(st))
	}
	return nil
}

// ---- banners ----

type macBanners struct{ own string }

// NewBanners reads Notification Center's banners; own is this app's name, whose banners are left out.
func NewBanners(own string) Banners { return macBanners{own} }

func (macBanners) Allowed() bool { return C.pf_ax_allowed() != 0 }
func (macBanners) Ask()          { C.pf_ax_ask() }
func (b macBanners) Current() []heur.Banner {
	lines := strings.Split(goString(C.pf_banners()), "\n")
	var out []heur.Banner
	for i := 0; i+3 < len(lines); i += 4 {
		if lines[i] == b.own {
			continue
		}
		out = append(out, heur.Banner{App: lines[i], Title: lines[i+1], Body: lines[i+2], All: lines[i+3]})
	}
	return out
}

// ---- Wi-Fi (the direct link) ----

type macWiFi struct{ dev string }

// NewWiFi joins networks with networksetup.
func NewWiFi() WiFi { return &macWiFi{} }

func (w *macWiFi) device() string {
	if w.dev != "" {
		return w.dev
	}
	w.dev = "en0"
	out, _ := exec.Command("/usr/sbin/networksetup", "-listallhardwareports").Output()
	lines := strings.Split(string(out), "\n")
	for i, l := range lines {
		if strings.Contains(l, "Wi-Fi") && i+1 < len(lines) {
			if _, d, ok := strings.Cut(lines[i+1], ": "); ok && d != "" {
				w.dev = strings.TrimSpace(d)
			}
		}
	}
	return w.dev
}

func (w *macWiFi) Address() string {
	i, err := net.InterfaceByName(w.device())
	if err != nil {
		return ""
	}
	addrs, _ := i.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			if v4 := n.IP.To4(); v4 != nil && !v4.IsLinkLocalUnicast() {
				return v4.String()
			}
		}
	}
	return ""
}

func (w *macWiFi) Join(ssid, pass string) error {
	// The network takes a moment to show up after the phone starts it.
	for range 4 {
		out, _ := exec.Command("/usr/sbin/networksetup", "-setairportnetwork", w.device(), ssid, pass).CombinedOutput()
		if strings.TrimSpace(string(out)) == "" {
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return errors.New("this computer couldn't join the phone's direct link")
}

func (w *macWiFi) Leave(ssid string) {
	onLink := w.Address()
	if ssid != "" {
		exec.Command("/usr/sbin/networksetup", "-removepreferredwirelessnetwork", w.device(), ssid).Run()
	}
	back := func() bool { a := w.Address(); return a != "" && a != onLink }
	for range 4 {
		time.Sleep(time.Second)
		if back() {
			return
		}
	}
	// Left to itself the Mac takes up to half a minute to notice; Wi-Fi off and on makes it look at once. (The
	// usual network's name can't be asked for without Location access, so it can't be rejoined directly.)
	exec.Command("/usr/sbin/networksetup", "-setairportpower", w.device(), "off").Run()
	time.Sleep(time.Second)
	exec.Command("/usr/sbin/networksetup", "-setairportpower", w.device(), "on").Run()
}

// LegacyAppID is the bundle id of the legacy GoobLink app (Swift, the legacy GoobLink checkout).
const LegacyAppID = "dev.gooblink.mac"

// LegacyRunning reports whether the legacy GoobLink app is running on this computer. The two can't share the
// phone: one LE connection and one pairing slot.
func LegacyRunning() bool {
	cs := C.CString(LegacyAppID)
	defer C.free(unsafe.Pointer(cs))
	return C.pf_app_running(cs) != 0
}
