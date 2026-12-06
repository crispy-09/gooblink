//go:build linux

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Linux. BUILT, NOT RUN.

type linuxScreen struct{}

// NewScreen is the logind session.
func NewScreen() Screen { return linuxScreen{} }

func (linuxScreen) Lock() error { return exec.Command("loginctl", "lock-session").Run() }

// IdleSeconds: plan — org.freedesktop.ScreenSaver.GetSessionIdleTime (KDE) or org.gnome.Mutter.IdleMonitor
// (GNOME) over D-Bus. Until then 0, so "someone is at the computer" always holds.
func (linuxScreen) IdleSeconds() float64 { return 0 }
func (linuxScreen) FrontApp() string     { return "" }

// Watch: plan — logind's Session.Lock/Unlock signals and Manager.PrepareForSleep over D-Bus. Not written yet.
func (linuxScreen) Watch(func(bool), func(), func()) {}

func battery() (int, bool, bool) {
	dirs, _ := filepath.Glob("/sys/class/power_supply/BAT*")
	for _, d := range dirs {
		c, err := os.ReadFile(filepath.Join(d, "capacity"))
		if err != nil {
			continue
		}
		level, err := strconv.Atoi(strings.TrimSpace(string(c)))
		if err != nil {
			continue
		}
		st, _ := os.ReadFile(filepath.Join(d, "status"))
		s := strings.TrimSpace(string(st))
		return level, s == "Charging" || s == "Full", true
	}
	return -1, false, false
}

// markDownloaded: Linux has no such mark.
func markDownloaded(string) {}
