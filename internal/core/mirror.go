package core

import (
	"context"
	"strings"
	"time"

	"gooblink/internal/mirror"
	"gooblink/internal/proto"
)

// Mirrorer shows the phone in a window (internal/mirror: scrcpy through adb). nil where it isn't built.
type Mirrorer interface {
	Available() bool
	Devices() []string
	Reach(ips []string, port int) string
	Launch(serial string, r mirror.Request, wireless bool, ended func(ran time.Duration, why string)) error
	StopAll()
}

// CanMirror: the buttons show only where scrcpy is there to use.
func (c *Core) CanMirror() bool { return c.cfg.Mirror != nil && c.cfg.Mirror.Available() }

// ShowPhone opens the phone's screen, its camera, or one of its apps (kind "app", with its package and name) in a
// window, choosing the way to reach it as the legacy app does:
//
//  1. a cable, or a wireless connection adb already has;
//  2. else the phone says where its Wireless debugging listens (adb_info) and the addresses on this computer's
//     network are tried first;
//  3. else (the phone on mobile data, where Wireless debugging doesn't run, or a network that keeps the two apart)
//     the phone's own network is made and held for as long as the window is open, and a rooted phone opens adb
//     on it (adb_info with open).
func (c *Core) ShowPhone(kind, pkg, name string) {
	if !c.cfg.Prefs.Bool("mirror") {
		return
	}
	if !c.CanMirror() {
		c.Say("This needs scrcpy: brew install scrcpy")
		return
	}
	r := mirror.Request{Kind: mirror.Kind(kind), Pkg: pkg, Name: name, Quality: c.cfg.Prefs.Str("mirrorQuality")}
	go c.showPhone(r)
}

func (c *Core) showPhone(r mirror.Request) {
	m := c.cfg.Mirror
	if serial, wireless := mirror.Cable(m.Devices()); serial != "" {
		c.launchMirror(serial, r, wireless, false)
		return
	}
	if !c.ready() {
		c.Say("adb doesn't see the phone, and it isn't connected either")
		return
	}
	c.Say("Looking for the phone's wireless debugging…")
	ips, port := c.askAdb(false)
	if port > 0 {
		if target := m.Reach(c.orderedIPs(ips, false), port); target != "" {
			c.launchMirror(target, r, true, false)
			return
		}
	}
	if !c.cfg.Prefs.Bool("directLink") || c.cfg.WiFi == nil {
		c.Say("adb can't reach the phone from here (direct links are off)")
		return
	}
	c.Say("adb can't reach the phone from here: making a direct link…")
	ctx, cancel := context.WithTimeout(c.ctx, 40*time.Second)
	err := c.directUp(ctx)
	cancel()
	if err != nil {
		c.Say("No direct link: " + err.Error())
		return
	}
	c.hold()
	ips, port = c.askAdb(true)
	target := ""
	if port > 0 {
		target = m.Reach(c.orderedIPs(ips, true), port)
	}
	if target == "" {
		c.release()
		if port > 0 {
			c.Say("adb couldn't reach the phone over the direct link (has this computer been allowed USB debugging on it?)")
		} else {
			c.Say("The phone couldn't open adb on its network (GoobLink needs root there)")
		}
		return
	}
	c.launchMirror(target, r, true, true)
}

func (c *Core) launchMirror(serial string, r mirror.Request, wireless, overLink bool) {
	what := map[mirror.Kind]string{mirror.Camera: "camera", mirror.App: "app"}[r.Kind]
	if what == "" {
		what = "screen"
	}
	err := c.cfg.Mirror.Launch(serial, r, wireless, func(ran time.Duration, why string) {
		if overLink {
			c.release()
		}
		if why != "" && ran < 10*time.Second {
			c.Say("The phone's " + what + " couldn't be shown: " + why)
		}
	})
	if err != nil {
		if overLink {
			c.release()
		}
		c.Say(err.Error())
		return
	}
	route := "cable"
	if overLink {
		route = "direct link"
	} else if wireless {
		route = "wireless"
	}
	c.cfg.Log("showing the phone's " + what + " (" + route + ")")
	if overLink {
		c.Say("Opening the phone's " + what + " over a direct link. This computer is off its usual Wi-Fi until the window is closed.")
	} else {
		c.Say("Opening the phone's " + what + "…")
	}
}

// askAdb asks the phone where adb listens: its addresses and the port (0: none).
func (c *Core) askAdb(open bool) ([]string, int) {
	ch := make(chan proto.Msg, 1)
	c.mu.Lock()
	c.adbAnswer = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.adbAnswer == ch {
			c.adbAnswer = nil
		}
		c.mu.Unlock()
	}()
	c.send(proto.M("adb_info", "open", open))
	select {
	case m := <-ch:
		return m.Strings("ips"), int(m.Int("port", 0))
	case <-time.After(10 * time.Second):
		return nil, 0
	case <-c.ctx.Done():
		return nil, 0
	}
}

func (c *Core) adbInfo(m proto.Msg) {
	c.mu.Lock()
	ch := c.adbAnswer
	c.adbAnswer = nil
	c.mu.Unlock()
	if ch != nil {
		ch <- m
	}
}

// orderedIPs: the phone's addresses on this computer's Wi-Fi first; over a direct link only those when there are
// any (an address on some other network, a VPN, may answer too, but slowly or not for long).
func (c *Core) orderedIPs(ips []string, linkOnly bool) []string {
	mine := ""
	if c.cfg.WiFi != nil {
		if a := c.cfg.WiFi.Address(); a != "" {
			if i := strings.LastIndex(a, "."); i > 0 {
				mine = a[:i+1]
			}
		}
	}
	var near, far []string
	for _, ip := range ips {
		if mine != "" && strings.HasPrefix(ip, mine) {
			near = append(near, ip)
		} else {
			far = append([]string{ip}, far...)
		}
	}
	if linkOnly && len(near) > 0 {
		return near
	}
	return append(near, far...)
}
