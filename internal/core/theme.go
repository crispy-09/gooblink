package core

import (
	"regexp"
	"strings"

	"gooblink/internal/proto"
)

// SuiteColour is what the phone needs of the suite theme (GoobKit's contracts/theme.md) to draw the same colours as
// this computer with its own port of paletteFromSeed: the seed in force and whether backgrounds are tinted. Seed is
// "" when the theme has no single seed (each app's own accent, or a wallpaper or system colour not found yet).
type SuiteColour struct {
	Seed string
	Tint bool
}

var hexColour = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// themeMsg is the theme message (PROTOCOL.md, "The computer's colours on the phone"): the seed and tint, or
// seed "" for "use your own colour" (the switch off, or no seed on this computer).
func (c *Core) themeMsg() proto.Msg {
	var s SuiteColour
	if c.cfg.Theme != nil && c.cfg.Prefs.Bool("phoneTheme") {
		s = c.cfg.Theme()
	}
	s.Seed = strings.ToLower(s.Seed)
	if !hexColour.MatchString(s.Seed) {
		s = SuiteColour{}
	}
	if s.Seed == "" {
		s.Tint = false
	}
	return proto.M("theme", "seed", s.Seed, "tint", s.Tint)
}

// sendTheme tells the phone the colours, when they differ from what it was last told on this connection (or
// always, with force: the link has just become ready).
func (c *Core) sendTheme(force bool) {
	if c.cfg.Theme == nil || !c.ready() {
		return
	}
	m := c.themeMsg()
	key := m.Str("seed") + map[bool]string{true: "+tint"}[m.Bool("tint", false)]
	c.mu.Lock()
	same := c.themeSent == key
	c.themeSent = key
	c.mu.Unlock()
	if same && !force {
		return
	}
	c.send(m)
}

// ThemeChanged is called by the app whenever the suite theme changes (any Goob app, or a newly found wallpaper
// colour). The phone hears about it only when its colours change.
func (c *Core) ThemeChanged() { c.sendTheme(false) }
