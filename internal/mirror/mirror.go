// Package mirror shows the phone's screen, its camera, or one of its apps in a window on the computer, through
// scrcpy, as the legacy app does. scrcpy reaches the phone through adb: a cable with USB debugging on, or Wireless
// debugging on one network. Choosing the route (cable, wireless, or the phone's own network made for it) is the
// core's job (internal/core/mirror.go); this package finds the tools, builds scrcpy's command line, runs adb's
// small commands and looks after the scrcpy processes.
//
// macOS: implemented (Homebrew's scrcpy and adb). Windows and Linux: planned, see tools_other.go.
package mirror

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Kind is what the window shows.
type Kind string

const (
	Screen Kind = "screen"
	Camera Kind = "camera"
	App    Kind = "app" // one app, on a display the phone makes up for it: the phone's own screen stays as it is
)

// Request is one window.
type Request struct {
	Kind    Kind
	Pkg     string // App: the app's package
	Name    string // App: its name, for the window's title
	Quality string // without a cable: sharp, balanced (default), smooth
}

// Args is scrcpy's command line for a request on a device (serial: a cable's serial or "ip:port"). Without a cable
// there is less room, and what to give up is a matter of taste: detail, or frames.
func Args(serial string, r Request, wireless bool) []string {
	title := "Phone"
	switch r.Kind {
	case Camera:
		title = "Phone Camera"
	case App:
		title = r.Name
		if title == "" {
			title = r.Pkg
		}
	}
	args := []string{"-s", serial, "--window-title", title}
	switch r.Kind {
	case Camera:
		args = append(args, "--video-source=camera", "--camera-facing=back", "--no-audio")
	case App:
		args = append(args, "--new-display", "--start-app="+r.Pkg, "--no-audio")
	default:
		args = append(args, "--stay-awake")
	}
	if wireless {
		switch r.Quality {
		case "sharp": // full size
			args = append(args, "--video-bit-rate=8M", "--max-fps=30")
		case "smooth":
			args = append(args, "--video-bit-rate=2M", "--max-size=1024", "--max-fps=60")
		default:
			args = append(args, "--video-bit-rate=4M", "--max-size=1600", "--max-fps=30")
		}
	}
	return args
}

// Mirror runs scrcpy and adb.
type Mirror struct {
	scrcpy, adb string
	log         func(string)

	mu      sync.Mutex
	running map[*exec.Cmd]bool
}

// ErrNoTool: scrcpy (or adb) isn't installed.
var ErrNoTool = errors.New("this needs scrcpy: brew install scrcpy")

// New finds the tools where this system keeps them (see tools_*.go). Paths given win (tests use stubs).
func New(scrcpy, adb string, log func(string)) *Mirror {
	if scrcpy == "" {
		scrcpy = findTool("scrcpy")
	}
	if adb == "" {
		adb = findTool("adb")
	}
	if log == nil {
		log = func(string) {}
	}
	return &Mirror{scrcpy: scrcpy, adb: adb, log: log, running: map[*exec.Cmd]bool{}}
}

// Available reports whether scrcpy and adb are there.
func (m *Mirror) Available() bool { return m.scrcpy != "" && m.adb != "" }

// run runs adb with a time limit and returns what it printed.
func (m *Mirror) run(timeout time.Duration, args ...string) string {
	if m.adb == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, m.adb, args...)
	cmd.Env = toolEnv()
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Run()
	return out.String()
}

// Devices are the phones adb sees, ready to use.
func (m *Mirror) Devices() []string {
	var list []string
	lines := strings.Split(m.run(6*time.Second, "devices"), "\n")
	for _, l := range lines[min(1, len(lines)):] {
		f := strings.Split(strings.TrimSpace(l), "\t")
		if len(f) == 2 && f[1] == "device" {
			list = append(list, f[0])
		}
	}
	return list
}

// Cable is the device to use without asking the phone: a cable when there is one (quicker and steadier), else a
// wireless connection adb already has; "" for none.
func Cable(devices []string) (serial string, wireless bool) {
	for _, d := range devices {
		if !strings.Contains(d, "._adb-tls") && !strings.Contains(d, ":") {
			return d, false
		}
	}
	if len(devices) > 0 {
		return devices[0], true
	}
	return "", false
}

// Reach tries each address in turn and returns the first adb reaches, as "ip:port".
func (m *Mirror) Reach(ips []string, port int) string {
	for _, ip := range ips {
		target := fmt.Sprintf("%s:%d", ip, port)
		if strings.Contains(m.run(4*time.Second, "connect", target), "connected to") &&
			strings.Contains(m.run(4*time.Second, "-s", target, "shell", "echo", "ok"), "ok") {
			return target
		}
		m.run(2*time.Second, "disconnect", target)
	}
	return ""
}

// Launch starts scrcpy. ended is called once it has ended, with a short reason when it failed (the last errors it
// printed: what it says is kept only for that); a wireless connection is let go of then.
func (m *Mirror) Launch(serial string, r Request, wireless bool, ended func(ran time.Duration, why string)) error {
	if m.scrcpy == "" {
		return ErrNoTool
	}
	cmd := exec.Command(m.scrcpy, Args(serial, r, wireless)...)
	cmd.Env = toolEnv()
	tail := &tailBuffer{max: 2000}
	cmd.Stdout, cmd.Stderr = tail, tail
	started := time.Now()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("couldn't start scrcpy: %w", err)
	}
	m.mu.Lock()
	m.running[cmd] = true
	m.mu.Unlock()
	go func() {
		err := cmd.Wait()
		m.mu.Lock()
		delete(m.running, cmd)
		m.mu.Unlock()
		why := ""
		if err != nil {
			why = tail.problems()
			if why == "" {
				why = err.Error()
			}
		}
		m.log(fmt.Sprintf("scrcpy ended after %d s%s", int(time.Since(started).Seconds()), map[bool]string{true: ": " + why, false: ""}[why != ""]))
		if wireless && strings.Contains(serial, ":") {
			m.run(3*time.Second, "disconnect", serial)
		}
		if ended != nil {
			ended(time.Since(started), why)
		}
	}()
	return nil
}

// Running is how many windows are open.
func (m *Mirror) Running() int { m.mu.Lock(); defer m.mu.Unlock(); return len(m.running) }

// StopAll closes every window (on quitting).
func (m *Mirror) StopAll() {
	m.mu.Lock()
	defer m.mu.Unlock()
	for cmd := range m.running {
		if cmd.Process != nil {
			cmd.Process.Signal(os.Interrupt)
		}
	}
}

// tailBuffer keeps the end of what a process prints.
type tailBuffer struct {
	mu  sync.Mutex
	b   []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if len(t.b) > t.max {
		t.b = t.b[len(t.b)-t.max:]
	}
	return len(p), nil
}

// problems: its last ERROR and WARN lines.
func (t *tailBuffer) problems() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	var keep []string
	for _, l := range strings.Split(string(t.b), "\n") {
		if strings.Contains(l, "ERROR") || strings.Contains(l, "WARN") {
			keep = append(keep, strings.TrimSpace(l))
		}
	}
	return strings.Join(keep[max(0, len(keep)-3):], " | ")
}
