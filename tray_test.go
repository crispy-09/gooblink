package main

import "testing"

func TestBatteryIcon(t *testing.T) {
	for _, c := range []struct {
		on, ready bool
		level     int
		charging  bool
		want      string
	}{
		{false, true, 80, false, ""},
		{true, false, 80, false, "away"},
		{true, true, -1, false, ""},
		{true, true, 0, false, "000"},
		{true, true, 4, false, "000"},
		{true, true, 5, false, "010"},
		{true, true, 86, false, "090"},
		{true, true, 100, true, "100-charging"},
		{true, true, 64, true, "060-charging"},
	} {
		if got := batteryIcon(c.on, c.ready, c.level, c.charging); got != c.want {
			t.Errorf("batteryIcon(%v, %v, %d, %v) = %q, want %q", c.on, c.ready, c.level, c.charging, got, c.want)
		}
		if c.want != "" {
			if _, err := batteryIcons.ReadFile("build/tray/battery/" + c.want + ".png"); err != nil {
				t.Errorf("no image for %q", c.want)
			}
		}
	}
}
