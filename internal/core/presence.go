package core

import (
	"strings"
	"time"

	"gooblink/internal/link"
	"gooblink/internal/proto"
)

// Arriving and leaving: locking when the phone goes (the link dropping, or its signal staying weak), keeping
// the phone quiet while someone is at the computer, locking the phone with the computer, the arrive/leave
// shortcuts, and telling the phone what plays here before the two part.

const partingLevel = -70

type presence struct {
	smoothed      float64
	haveSmoothed  bool
	weakSince     time.Time
	lockedForWeak bool
	parting       bool
	partingSync   time.Time
	goneAt        time.Time
	goneGen       int
	leftFired     bool
	lockedByUs    time.Time
	screenLocked  bool
	quietSent     *bool
}

func (c *Core) startPresence() {
	if c.cfg.Screen == nil {
		return
	}
	c.cfg.Screen.Watch(func(locked bool) {
		c.mu.Lock()
		c.presence.screenLocked = locked
		byUs := time.Since(c.presence.lockedByUs) < 5*time.Second
		c.mu.Unlock()
		c.updateQuiet()
		// Locked by the person at the computer (not by this app): the phone too.
		if locked && !byUs && c.cfg.Prefs.Bool("lockPhoneWithMac") && c.ready() {
			c.send(proto.M("lock"))
		}
	}, func() {
		c.sendSnapshot(true)
	}, func() {
		// After sleep the radio's connection is usually dead without saying so.
		c.link.Reset()
	})
	go func() {
		t := time.NewTicker(20 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-t.C:
				c.updateQuiet()
			}
		}
	}()
}

// heard is a signal reading of the connected phone (dBm), every few seconds while ready.
func (c *Core) heard(rssi int) {
	p := c.cfg.Prefs
	c.mu.Lock()
	pr := &c.presence
	if !pr.haveSmoothed {
		pr.smoothed, pr.haveSmoothed = float64(rssi), true
	} else {
		pr.smoothed = 0.6*pr.smoothed + 0.4*float64(rssi)
	}
	s := int(pr.smoothed)
	c.s.Signal = &s
	// Before the two part: what plays here, and the phone's queue, while they still can.
	sync := false
	if s < partingLevel {
		if !pr.parting || time.Since(pr.partingSync) > 30*time.Second {
			pr.parting, pr.partingSync, sync = true, time.Now(), true
		}
	} else if s > partingLevel+5 {
		pr.parting = false
	}
	lock := false
	if p.Bool("lockWhenAway") && p.Bool("lockBySignal") {
		level := p.Int("lockLevel")
		switch {
		case s < level:
			if pr.weakSince.IsZero() {
				pr.weakSince = time.Now()
			}
			delay := time.Duration(max(5, p.Int("lockDelay"))) * time.Second
			if !pr.lockedForWeak && time.Since(pr.weakSince) >= delay {
				pr.lockedForWeak, lock = true, true
			}
		case s > level+5:
			pr.weakSince, pr.lockedForWeak = time.Time{}, false
		}
	} else {
		pr.weakSince, pr.lockedForWeak = time.Time{}, false
	}
	c.mu.Unlock()
	if sync {
		go c.syncBeforeParting()
	}
	if lock {
		go c.lockComputer("the phone's signal stayed weak")
	}
	c.changed()
}

func (c *Core) syncBeforeParting() {
	c.sendSnapshot(false)
	if c.cfg.Prefs.Bool("handoff") && c.cfg.Prefs.Bool("sleepSnapshot") {
		c.send(proto.M("queue_req"))
	}
}

func (c *Core) lockComputer(why string) {
	c.mu.Lock()
	if c.presence.screenLocked {
		c.mu.Unlock()
		return
	}
	c.presence.lockedByUs = time.Now()
	c.mu.Unlock()
	c.cfg.Log("locking the computer: " + why)
	if err := c.cfg.Screen.Lock(); err != nil {
		c.cfg.Log("couldn't lock: " + err.Error())
	}
}

// watchForLeaving runs on every change of the link.
func (c *Core) watchForLeaving(was, now link.State) {
	p := c.cfg.Prefs
	c.mu.Lock()
	pr := &c.presence
	if now.Phase == link.PhaseReady {
		pr.goneAt = time.Time{}
		pr.goneGen++
		pr.haveSmoothed = false
		pr.weakSince, pr.lockedForWeak, pr.parting = time.Time{}, false, false
		pr.quietSent = nil
		arrived := pr.leftFired
		pr.leftFired = false
		c.mu.Unlock()
		if arrived {
			if s := p.Str("arriveShortcut"); strings.TrimSpace(s) != "" {
				go c.cfg.System.RunShortcut(s)
			}
		}
		time.AfterFunc(2*time.Second, c.updateQuiet)
		return
	}
	if was.Phase != link.PhaseReady || !pr.goneAt.IsZero() {
		c.mu.Unlock()
		return
	}
	pr.goneAt = time.Now()
	pr.goneGen++
	gen := pr.goneGen
	pr.quietSent = nil
	c.mu.Unlock()
	// Locking when the link drops: after the chosen delay, unless it came back.
	if p.Bool("lockWhenAway") {
		delay := time.Duration(max(5, p.Int("lockDelay"))) * time.Second
		time.AfterFunc(delay, func() {
			c.mu.Lock()
			still := c.presence.goneGen == gen
			c.mu.Unlock()
			if still && p.Bool("lockWhenAway") {
				c.lockComputer("the phone went away")
			}
		})
	}
	// The link drops for a moment now and then: gone means gone for a minute.
	time.AfterFunc(time.Minute, func() {
		c.mu.Lock()
		fire := c.presence.goneGen == gen && !c.presence.leftFired
		if fire {
			c.presence.leftFired = true
		}
		c.mu.Unlock()
		if fire {
			if s := p.Str("leaveShortcut"); strings.TrimSpace(s) != "" {
				c.cfg.System.RunShortcut(s)
			}
		}
	})
}

// updateQuiet: while someone is at the computer the phone needn't buzz for what the computer shows anyway. The
// phone drops this by itself when the link goes, so it can't be left silent.
func (c *Core) updateQuiet() {
	if !c.ready() || c.cfg.Screen == nil {
		return
	}
	p := c.cfg.Prefs
	c.mu.Lock()
	want := p.Bool("quietPhoneAtMac") && p.Bool("mirrorNotifs") && !c.presence.screenLocked && c.cfg.Screen.IdleSeconds() < 300
	if c.presence.quietSent != nil && *c.presence.quietSent == want {
		c.mu.Unlock()
		return
	}
	c.presence.quietSent = &want
	c.mu.Unlock()
	c.send(proto.M("quiet", "on", want))
}

// LockPhone locks the phone's screen.
func (c *Core) LockPhone() { c.send(proto.M("lock")) }
