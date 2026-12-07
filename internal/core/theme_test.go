package core_test

import (
	"testing"

	"gooblink/internal/core"
	"gooblink/internal/proto"
)

func lastTheme(r *rig) proto.Msg {
	l := r.sent("theme")
	if len(l) == 0 {
		return nil
	}
	return l[len(l)-1]
}

func themeIs(r *rig, seed string, tint bool) func() bool {
	return func() bool {
		m := lastTheme(r)
		return m != nil && m.Str("seed") == seed && m.Bool("tint", !tint) == tint
	}
}

// The phone is told the suite's colour when the link is ready and whenever it changes; nothing when it doesn't;
// "no seed" when the theme has none or the switch is off.
func TestThemeToPhone(t *testing.T) {
	r := newRig(t, nil)
	r.wait(t, "the colour at ready", themeIs(r, "#3a6ea5", true))

	// A change of the theme that leaves the colour as it was (light/dark, for one) sends nothing.
	n := len(r.sent("theme"))
	r.c.ThemeChanged()
	if got := len(r.sent("theme")); got != n {
		t.Fatalf("an unchanged colour was sent again (%d → %d)", n, got)
	}

	r.theme.set(core.SuiteColour{Seed: "#C2185B", Tint: false}) // read in lower case, as the theme contract says
	r.c.ThemeChanged()
	r.wait(t, "the new colour", themeIs(r, "#c2185b", false))

	// "Each app's own" (no seed): the phone goes back to its own choice.
	r.theme.set(core.SuiteColour{})
	r.c.ThemeChanged()
	r.wait(t, "no seed", themeIs(r, "", false))

	// Something that isn't a colour is never passed on.
	r.theme.set(core.SuiteColour{Seed: "blue", Tint: true})
	r.c.ThemeChanged()
	r.wait(t, "still no seed", themeIs(r, "", false))

	// The switch: off tells the phone to use its own colour; on again sends the colour.
	r.theme.set(core.SuiteColour{Seed: "#2e7d4f", Tint: true})
	r.prefs.Set("phoneTheme", false)
	r.wait(t, "off", themeIs(r, "", false))
	r.c.ThemeChanged()
	if m := lastTheme(r); m.Str("seed") != "" {
		t.Fatalf("sent %v with the switch off", m)
	}
	r.prefs.Set("phoneTheme", true)
	r.wait(t, "on again", themeIs(r, "#2e7d4f", true))
}

// A phone that comes back is told again, even if the colour didn't change while it was away.
func TestThemeAgainAfterReconnect(t *testing.T) {
	r := newRig(t, nil)
	r.wait(t, "the colour at ready", themeIs(r, "#3a6ea5", true))
	n := len(r.sent("theme"))
	r.phone.SetInRange(false)
	r.wait(t, "gone", func() bool { return !r.c.Link().Ready() })
	r.phone.SetInRange(true)
	r.wait(t, "told again", func() bool { return len(r.sent("theme")) > n && themeIs(r, "#3a6ea5", true)() })
}

// With the switch off from the start the phone is only ever told "no seed".
func TestThemeSwitchOff(t *testing.T) {
	r := newRig(t, map[string]any{"phoneTheme": false})
	r.wait(t, "no seed at ready", themeIs(r, "", false))
}
