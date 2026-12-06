//go:build darwin

package platform

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The Services provider, called as the Services menu would (a private pasteboard; the system's registration of
// the menu item isn't touched).
func TestSendToPhoneService(t *testing.T) {
	files := make(chan []string, 1)
	texts := make(chan string, 1)
	services.files = func(p []string) { files <- p }
	services.text = func(s string) { texts <- s }
	a := filepath.Join(t.TempDir(), "a.txt")
	b := filepath.Join(t.TempDir(), "b c.png")
	os.WriteFile(a, nil, 0o600)
	os.WriteFile(b, nil, 0o600)
	if e := tryService([]string{a, b}, ""); e != "" {
		t.Fatal(e)
	}
	select {
	case got := <-files:
		if len(got) != 2 || filepath.Base(got[1]) != "b c.png" {
			t.Fatalf("%q", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no files")
	}
	if e := tryService(nil, "https://example.org/x"); e != "" {
		t.Fatal(e)
	}
	if s := <-texts; s != "https://example.org/x" {
		t.Fatalf("%q", s)
	}
	if e := tryService(nil, ""); e == "" {
		t.Fatal("an empty pasteboard wasn't refused")
	}
}
