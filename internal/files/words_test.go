package files_test

import (
	"testing"

	"gooblink/internal/files"
)

// The same cases as frontend/src/lib/transfer.test.js and the phone's WordsTest.kt.
func TestTimeLeft(t *testing.T) {
	for _, c := range []struct {
		s    int
		want string
	}{
		{-1, ""}, {0, "a few seconds left"}, {9, "a few seconds left"}, {10, "about 10 s left"}, {12, "about 10 s left"},
		{13, "about 15 s left"}, {47, "about 45 s left"}, {57, "about 55 s left"}, {58, "about 1 min left"}, {89, "about 1 min left"},
		{90, "about 2 min left"}, {200, "about 3 min left"}, {3569, "about 59 min left"}, {3570, "about 1 h left"},
		{4800, "about 1 h 20 min left"}, {7200, "about 2 h left"}, {36000, "about 10 h left"},
	} {
		if got := files.TimeLeft(c.s); got != c.want {
			t.Errorf("TimeLeft(%d) = %q, want %q", c.s, got, c.want)
		}
	}
}

func TestWords(t *testing.T) {
	mb := int64(1 << 20)
	for _, c := range []struct {
		p             files.Progress
		short         bool
		label, detail string
	}{
		{files.Progress{Name: "photo.jpg", Sending: true, SecondsLeft: -1, Bytes: 0, Total: 3 * mb, Count: 1, Index: 1}, false,
			"Sending photo.jpg", "0 bytes of 3 MB"},
		{files.Progress{Name: "photo.jpg", Sending: true, SecondsLeft: -1, Total: 3 * mb, Count: 1, Index: 1}, true,
			"Sending photo.jpg", ""},
		{files.Progress{Name: "film.mov", SecondsLeft: 200, Bytes: 120 * mb, Total: 1434 * mb, Count: 1, Index: 1}, false,
			"Receiving film.mov", "120 MB of 1.4 GB · about 3 min left"},
		{files.Progress{Name: "film.mov", SecondsLeft: 200, Bytes: 120 * mb, Total: 1434 * mb, Count: 1, Index: 1}, true,
			"Receiving film.mov", "about 3 min left"},
		{files.Progress{Name: "b.png", Sending: true, SecondsLeft: 25, Bytes: 512 << 10, Total: 2 * mb, Count: 5, Index: 2}, false,
			"Sending b.png (2 of 5)", "512 KB of 2 MB · about 25 s left"},
		{files.Progress{Name: "x", SecondsLeft: 4, Count: 0}, false, "Receiving x", "a few seconds left"},
	} {
		l, d := files.Words(c.p, c.short)
		if l != c.label || d != c.detail {
			t.Errorf("Words(%+v, %v) = %q, %q; want %q, %q", c.p, c.short, l, d, c.label, c.detail)
		}
	}
}

func TestOutcome(t *testing.T) {
	for _, c := range []struct {
		p    files.Progress
		want string
	}{
		{files.Progress{Name: "a.jpg", Sending: true, Count: 1, Done: true, OK: true}, "Sent a.jpg to the phone"},
		{files.Progress{Name: "a.jpg", Count: 3, Done: true, OK: true}, "Received 3 files"},
		{files.Progress{Name: "a.jpg", Sending: true, Count: 1, Done: true, Cancelled: true}, "Sending a.jpg cancelled"},
		{files.Progress{Name: "a.jpg", Count: 4, Done: true, Cancelled: true, ByPhone: true}, "Receiving 4 files cancelled on the phone"},
		{files.Progress{Name: "a.jpg", Sending: true, Count: 1, Done: true}, "a.jpg wasn't sent"},
		{files.Progress{Name: "a.jpg", Count: 1, Done: true}, "a.jpg didn't arrive"},
		{files.Progress{Name: "a.jpg", Count: 2, Done: true}, "Not every file arrived"},
	} {
		if got := files.Outcome(c.p); got != c.want {
			t.Errorf("Outcome(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
}
