package core

import (
	"context"
	"errors"
	"time"

	"gooblink/internal/proto"
)

// The direct link: when the two aren't on one Wi-Fi network, a rooted phone starts one of its own (no internet,
// a new name and password each time) and this computer joins it for as long as files need it, then goes back
// to its usual Wi-Fi. NOT RUN tonight: it takes the computer off its Wi-Fi.

type directLink struct {
	up      bool
	ssid    string
	before  string
	waiters []chan error
	answer  chan proto.Msg
	downGen int
}

func randomWord(n int) string {
	const letters = "abcdefghjkmnpqrstuvwxyz23456789"
	b := proto.Random(n)
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

// directLinkFor is the files' way out when the phone can't reach this computer. nil when the switch is off or
// the system can't join networks: the transfer then fails with the usual message.
func (c *Core) directLinkFor(ctx context.Context) error {
	if !c.cfg.Prefs.Bool("directLink") || c.cfg.WiFi == nil {
		return errors.New("not on the same Wi-Fi (direct links are off)")
	}
	c.mu.Lock()
	d := &c.direct
	d.downGen++
	if d.up {
		c.mu.Unlock()
		return nil
	}
	w := make(chan error, 1)
	d.waiters = append(d.waiters, w)
	first := len(d.waiters) == 1
	var ssid, pass string
	if first {
		ssid, pass = "GoobLink-"+randomWord(4), randomWord(20)
		d.ssid, d.before = ssid, c.cfg.WiFi.Address()
		d.answer = make(chan proto.Msg, 1)
	}
	answer := d.answer
	c.mu.Unlock()
	if first {
		go c.makeDirectLink(ssid, pass, answer)
	}
	select {
	case err := <-w:
		return err
	case <-ctx.Done():
		return errors.New("the direct link took too long")
	}
}

func (c *Core) makeDirectLink(ssid, pass string, answer chan proto.Msg) {
	done := func(err error) {
		c.mu.Lock()
		ws := c.direct.waiters
		c.direct.waiters = nil
		c.direct.up = err == nil
		c.mu.Unlock()
		for _, w := range ws {
			w <- err
		}
	}
	c.send(proto.M("softap", "on", true, "ssid", ssid, "pass", pass, "mode", "root"))
	var m proto.Msg
	select {
	case m = <-answer:
	case <-time.After(20 * time.Second):
		done(errors.New("the phone didn't start a direct link"))
		return
	}
	if !m.Bool("on", false) {
		done(errors.New(orDefault(m.Str("err"), "the phone couldn't start a direct link")))
		return
	}
	if m.Bool("real", false) {
		// The phone fell back on its ordinary hotspot, which can't be joined from here.
		c.Say("The phone's hotspot is on: choose it in the Wi-Fi menu")
		done(errors.New("join the phone's hotspot in the Wi-Fi menu, then try again"))
		return
	}
	if err := c.cfg.WiFi.Join(ssid, pass); err != nil {
		c.directDown()
		done(err)
		return
	}
	c.mu.Lock()
	before := c.direct.before
	c.mu.Unlock()
	for range 30 {
		time.Sleep(500 * time.Millisecond)
		if a := c.cfg.WiFi.Address(); a != "" && a != before {
			c.cfg.Log("direct link up")
			done(nil)
			return
		}
	}
	c.directDown()
	done(errors.New("this computer couldn't join the phone's direct link"))
}

func (c *Core) softapState(m proto.Msg) {
	c.mu.Lock()
	ch := c.direct.answer
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- m:
		default:
		}
	}
	if !m.Bool("on", false) {
		c.mu.Lock()
		c.direct.up = false
		c.mu.Unlock()
	}
}

// directDownSoon takes the link down a little after the last use, in case another file follows.
func (c *Core) directDownSoon() {
	c.mu.Lock()
	if !c.direct.up {
		c.mu.Unlock()
		return
	}
	c.direct.downGen++
	gen := c.direct.downGen
	c.mu.Unlock()
	time.AfterFunc(6*time.Second, func() {
		c.mu.Lock()
		still := c.direct.downGen == gen && !c.tr.Busy()
		c.mu.Unlock()
		if still {
			c.directDown()
		}
	})
}

func (c *Core) directDown() {
	c.mu.Lock()
	ssid := c.direct.ssid
	c.direct.up = false
	c.direct.answer = nil
	c.mu.Unlock()
	c.send(proto.M("softap", "on", false, "mode", "root"))
	c.cfg.Log("direct link down")
	go c.cfg.WiFi.Leave(ssid)
}
