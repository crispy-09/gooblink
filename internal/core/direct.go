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
	pass    string
	answer  chan proto.Msg
	downGen int
	holders int           // the hotspot button (and later the phone's screen) holding the link up
	holdT   chan struct{} // closed to stop the hold's reminders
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
	return c.directUp(ctx)
}

// directUp asks the phone for its network and joins it (or finds it up already).
func (c *Core) directUp(ctx context.Context) error {
	if c.cfg.WiFi == nil {
		return errors.New("this computer can't join networks")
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
		d.ssid, d.pass, d.before = ssid, pass, c.cfg.WiFi.Address()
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
		hot := c.s.Hotspot
		c.s.Hotspot = false
		c.mu.Unlock()
		if hot {
			c.changed()
			c.Say("The phone's hotspot went off")
		}
	}
}

// SetHotspot is the panel's hotspot button: the phone's network, joined and held until pressed again, to get
// this computer online through the phone (Android tethers it like its ordinary hotspot, so it carries mobile data
// when the plan allows hotspot use). It needs a rooted phone; without root the phone falls back on its ordinary
// hotspot, which has to be chosen by hand.
func (c *Core) SetHotspot(on bool) {
	if !c.ready() {
		c.Say("The phone isn't connected")
		return
	}
	c.mu.Lock()
	was := c.s.Hotspot
	c.mu.Unlock()
	if !on {
		if was {
			c.mu.Lock()
			c.s.Hotspot = false
			c.mu.Unlock()
			c.changed()
			c.release()
		}
		return
	}
	if was {
		return
	}
	c.Say("Starting the phone's hotspot…")
	go func() {
		ctx, cancel := context.WithTimeout(c.ctx, 40*time.Second)
		defer cancel()
		if err := c.directUp(ctx); err != nil {
			c.Say("No hotspot: " + err.Error())
			return
		}
		c.mu.Lock()
		if c.s.Hotspot {
			c.mu.Unlock()
			return
		}
		c.s.Hotspot = true
		c.mu.Unlock()
		c.hold()
		c.Say("On the phone's hotspot. Press again to leave it.")
	}()
}

// hold keeps the direct link up for as long as something needs it: it isn't taken down for want of a file, and
// the phone is told every minute that it is still wanted (it drops an idle one after 3 minutes with hold).
func (c *Core) hold() {
	c.mu.Lock()
	defer c.mu.Unlock()
	d := &c.direct
	d.holders++
	d.downGen++
	if d.holdT != nil {
		return
	}
	d.holdT = make(chan struct{})
	stop, ssid, pass := d.holdT, d.ssid, d.pass
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			c.send(proto.M("softap", "on", true, "ssid", ssid, "pass", pass, "mode", "root", "hold", true))
			select {
			case <-t.C:
			case <-stop:
				return
			}
		}
	}()
}

func (c *Core) release() {
	c.mu.Lock()
	d := &c.direct
	d.holders = max(0, d.holders-1)
	if d.holders > 0 {
		c.mu.Unlock()
		return
	}
	if d.holdT != nil {
		close(d.holdT)
		d.holdT = nil
	}
	c.mu.Unlock()
	if !c.tr.Busy() {
		c.directDownSoon()
	}
}

// directDownSoon takes the link down a little after the last use, in case another file follows.
func (c *Core) directDownSoon() {
	c.mu.Lock()
	if !c.direct.up || c.direct.holders > 0 {
		c.mu.Unlock()
		return
	}
	c.direct.downGen++
	gen := c.direct.downGen
	c.mu.Unlock()
	time.AfterFunc(6*time.Second, func() {
		c.mu.Lock()
		still := c.direct.downGen == gen && !c.tr.Busy() && c.direct.holders == 0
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
	c.direct.holders = 0
	if c.direct.holdT != nil {
		close(c.direct.holdT)
		c.direct.holdT = nil
	}
	c.s.Hotspot = false
	c.mu.Unlock()
	c.changed()
	c.send(proto.M("softap", "on", false, "mode", "root"))
	c.cfg.Log("direct link down")
	go c.cfg.WiFi.Leave(ssid)
}
