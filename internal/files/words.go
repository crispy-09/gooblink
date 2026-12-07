package files

import (
	"fmt"
	"math"
	"strconv"
)

// The words for a transfer, the same on every surface: the window and the panel (frontend/src/lib/transfer.js),
// the Touch Bar's toasts (internal/barplugin) and the phone's notification (android … Words.kt). Change all four
// together; each has a test with the same cases.

// TimeLeft says how long is left the way a person reads it: "" while there is no estimate (seconds < 0), "a few
// seconds left" under 10 s, "about 25 s left" (to 5 s) under a minute, "about 3 min left" under an hour, then
// "about 1 h 20 min left".
func TimeLeft(seconds int) string {
	switch {
	case seconds < 0:
		return ""
	case seconds < 10:
		return "a few seconds left"
	}
	if s := int(math.Round(float64(seconds)/5) * 5); s < 60 {
		return "about " + strconv.Itoa(s) + " s left"
	}
	m := int(math.Round(float64(seconds) / 60))
	if m < 60 {
		return "about " + strconv.Itoa(max(m, 1)) + " min left"
	}
	if m%60 == 0 {
		return fmt.Sprintf("about %d h left", m/60)
	}
	return fmt.Sprintf("about %d h %d min left", m/60, m%60)
}

// Words are a transfer's two lines: the label ("Sending photo.jpg", "Receiving clip.mov (2 of 5)") and the detail
// ("120 MB of 1.4 GB · about 3 min left"). short leaves the sizes out, for narrow places (the menu bar panel).
func Words(p Progress, short bool) (label, detail string) {
	label = "Receiving " + p.Name
	if p.Sending {
		label = "Sending " + p.Name
	}
	if p.Count > 1 {
		label += fmt.Sprintf(" (%d of %d)", max(1, p.Index), p.Count)
	}
	if !short && p.Total > 0 {
		detail = Bytes(p.Bytes) + " of " + Bytes(p.Total)
	}
	if left := TimeLeft(p.SecondsLeft); left != "" {
		if detail != "" {
			detail += " · "
		}
		detail += left
	}
	return label, detail
}

// Outcome is the line for a transfer that has ended (Progress.Done): "Sent photo.jpg to the phone", "Received 5
// files", "Sending photo.jpg cancelled", "Receiving 5 files cancelled on the phone", "photo.jpg wasn't sent".
func Outcome(p Progress) string {
	what := p.Name
	if p.Count > 1 {
		what = strconv.Itoa(p.Count) + " files"
	}
	switch {
	case p.Cancelled:
		s := "Receiving " + what + " cancelled"
		if p.Sending {
			s = "Sending " + what + " cancelled"
		}
		if p.ByPhone {
			s += " on the phone"
		}
		return s
	case p.OK && p.Sending:
		return "Sent " + what + " to the phone"
	case p.OK:
		return "Received " + what
	case p.Count > 1 && p.Sending:
		return "Not every file reached the phone"
	case p.Count > 1:
		return "Not every file arrived"
	case p.Sending:
		return what + " wasn't sent"
	}
	return what + " didn't arrive"
}
