//go:build !darwin

package platform

import (
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/zalando/go-keyring"

	"gooblink/internal/heur"
	"gooblink/internal/link"
)

// Windows and Linux. BUILT, NOT RUN: none of this has been run on either system.

// ---- keystore: Windows Credential Manager, Linux Secret Service (through go-keyring) ----

type keyring_ struct{ service, account string }

// NewKeyStore keeps the pairing key in the system's credential store.
func NewKeyStore(service, account string) link.KeyStore { return keyring_{service, account} }

func (k keyring_) Load() ([]byte, error) {
	s, err := keyring.Get(k.service, k.account)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return hex.DecodeString(s) // stored as hex text: the stores hold strings
}

func (k keyring_) Save(b []byte) error {
	return keyring.Set(k.service, k.account, hex.EncodeToString(b))
}
func (k keyring_) Delete() error {
	err := keyring.Delete(k.service, k.account)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// ---- clipboard ----
// Plan: Windows — GetClipboardSequenceNumber for Seq, CF_UNICODETEXT, "ExcludeClipboardContentFromMonitorProcessing"
// and "CanIncludeInClipboardHistory" formats as the concealed marker, CF_HDROP for files, the "PNG" format for
// pictures. Linux — the Wayland/X11 data-control protocols (wl-clipboard), "x-kde-passwordManagerHint" as the
// concealed marker. Until then: text only, through the clipboard tools.

type textClipboard struct {
	mu   sync.Mutex
	seq  int64
	last string
}

// NewClipboard is a text-only clipboard: its Seq moves when the text changes (read by polling).
func NewClipboard() Clipboard { return &textClipboard{} }

func (c *textClipboard) read() (string, bool) {
	var out []byte
	var err error
	if runtime.GOOS == "windows" {
		out, err = exec.Command("powershell", "-NoProfile", "-Command", "Get-Clipboard -Raw").Output()
	} else if _, e := exec.LookPath("wl-paste"); e == nil && os.Getenv("WAYLAND_DISPLAY") != "" {
		out, err = exec.Command("wl-paste", "--no-newline", "--type", "text").Output()
	} else {
		out, err = exec.Command("xclip", "-selection", "clipboard", "-o").Output()
	}
	if err != nil {
		return "", false
	}
	return strings.TrimRight(string(out), "\r\n"), true
}

func (c *textClipboard) Seq() int64 {
	s, _ := c.read()
	c.mu.Lock()
	defer c.mu.Unlock()
	if s != c.last {
		c.last = s
		c.seq++
	}
	return c.seq
}
func (c *textClipboard) Text() (string, bool) { return c.read() }
func (c *textClipboard) Concealed() bool      { return false }
func (c *textClipboard) HasFiles() bool       { return false }
func (c *textClipboard) PNG() ([]byte, bool)  { return nil, false }
func (c *textClipboard) SetPNG([]byte) error  { return ErrUnsupported }
func (c *textClipboard) SetText(s string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell", "-NoProfile", "-Command", "$input | Set-Clipboard")
	} else if _, e := exec.LookPath("wl-copy"); e == nil && os.Getenv("WAYLAND_DISPLAY") != "" {
		cmd = exec.Command("wl-copy")
	} else {
		cmd = exec.Command("xclip", "-selection", "clipboard")
	}
	cmd.Stdin = strings.NewReader(s)
	err := cmd.Run()
	if err == nil {
		c.mu.Lock()
		c.last = s // so it isn't taken for a new copy
		c.mu.Unlock()
	}
	return err
}

// ---- system ----

type otherSystem struct{}

// NewSystem is Windows or Linux.
func NewSystem() System { return otherSystem{} }

func (otherSystem) ComputerName() string       { n, _ := os.Hostname(); return n }
func (otherSystem) Battery() (int, bool, bool) { return battery() }
func (otherSystem) RunShortcut(string) error   { return ErrUnsupported } // no Shortcuts app; plan: run a script the user picks
func (otherSystem) OpenURL(u string) error {
	u = heur.WebAddress(u)
	if u == "" {
		return errors.New("not a web address")
	}
	if runtime.GOOS == "windows" {
		return exec.Command("rundll32", "url.dll,FileProtocolHandler", u).Start()
	}
	return exec.Command("xdg-open", u).Start()
}
func (otherSystem) MarkDownloaded(path string) { markDownloaded(path) }
func (otherSystem) Downloads() string {
	h, _ := os.UserHomeDir()
	if runtime.GOOS == "linux" {
		if out, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output(); err == nil && strings.TrimSpace(string(out)) != "" {
			return strings.TrimSpace(string(out))
		}
	}
	return filepath.Join(h, "Downloads")
}

// ---- banners ----
// Plan: Windows — UI Automation can read toasts, but Windows' own notification listener API
// (UserNotificationListener) is the better route and needs a packaged app. Linux — no general way (AT-SPI can see
// some desktops' popups); likely dropped there.

type noBanners struct{}

// NewBanners has nothing to read on this system yet.
func NewBanners(string) Banners { return noBanners{} }

func (noBanners) Allowed() bool          { return false }
func (noBanners) Ask()                   {}
func (noBanners) Current() []heur.Banner { return nil }

// ---- Wi-Fi ----
// Plan: Windows — `netsh wlan add profile` with a generated profile XML, `netsh wlan connect`, then `netsh wlan
// delete profile` and reconnect. Linux — NetworkManager over D-Bus (`nmcli dev wifi connect … password …`,
// `nmcli connection delete`).

type noWiFi struct{}

// NewWiFi can't join networks on this system yet.
func NewWiFi() WiFi { return noWiFi{} }

func (noWiFi) Address() string           { return "" }
func (noWiFi) Join(string, string) error { return ErrUnsupported }
func (noWiFi) Leave(string)              {}

// LegacyRunning: the legacy GoobLink exists only on macOS.
func LegacyRunning() bool { return false }

// RegisterServices: "Send to Phone" from other apps.
//
// Windows (planned): a "GoobLink (phone)" shortcut in the user's SendTo folder (shell:sendto) pointing at
// `GoobLink.exe send <files…>`, which reaches the running app over the control channel; for packaged (MSIX)
// installs, a share target (uap:ShareTarget in the manifest) for files and links instead.
// Linux (planned): a desktop file with a MimeType of */* and `Exec=gooblink send %F` for file managers' "Open
// With", plus Nautilus/Dolphin/Thunar actions (a .desktop service menu or a nautilus-python script) calling the
// same command; on Flatpak, the portal's file chooser for the same.
func RegisterServices(files func([]string), text func(string)) error { return ErrUnsupported }
