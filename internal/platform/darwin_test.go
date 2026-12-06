//go:build darwin

package platform

import (
	"bytes"
	"os"
	"testing"
)

// Runs against the real system only with GOOBLINK_TEST_SYSTEM=1. It reads (never changes) the clipboard, never
// locks the screen, and writes one keychain item under a test service, removing it again.
func TestDarwinSystem(t *testing.T) {
	if os.Getenv("GOOBLINK_TEST_SYSTEM") != "1" {
		t.Skip("set GOOBLINK_TEST_SYSTEM=1")
	}
	s := NewSystem()
	// "" is right for a Mac whose name is "Unknown Device" (as this one's is): the phone then says "your Mac".
	t.Logf("computer name known: %v", s.ComputerName() != "")
	lvl, _, ok := s.Battery()
	t.Logf("battery ok=%v level in range=%v", ok, lvl >= 0 && lvl <= 100)
	sc := NewScreen()
	if sc.IdleSeconds() < 0 {
		t.Error("idle")
	}
	t.Logf("front app known: %v", sc.FrontApp() != "")
	c := NewClipboard()
	if c.Seq() <= 0 {
		t.Error("pasteboard change count")
	}
	k := NewKeyStore("dev.goob.link.test", "pairing-key")
	key := bytes.Repeat([]byte{7}, 32)
	if err := k.Save(key); err != nil {
		t.Fatal(err)
	}
	got, err := k.Load()
	if err != nil || !bytes.Equal(got, key) {
		t.Fatalf("load: %v", err)
	}
	if err := k.Delete(); err != nil {
		t.Fatal(err)
	}
	if got, _ := k.Load(); got != nil {
		t.Fatal("still there")
	}
	t.Logf("accessibility allowed: %v", NewBanners("GoobLink").Allowed())
	t.Logf("wifi address known: %v", NewWiFi().Address() != "")
}

func TestLegacyDetection(t *testing.T) {
	// Only reads the list of running apps. On the development Mac the legacy app runs, so this says true there.
	t.Logf("legacy GoobLink running: %v", LegacyRunning())
}
