package mirror

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Stubs stand in for scrcpy and adb: these tests never run the real ones, and never reach a phone.

const stubScrcpy = `#!/bin/sh
echo "$@" >> "$STUB_LOG.scrcpy"
case "$STUB_SCRCPY" in
fail) echo "INFO: scrcpy 3.1"; echo "ERROR: Could not find any ADB device"; echo "ERROR: Server connection failed"; exit 1;;
*) trap 'exit 0' INT TERM; while :; do sleep 0.05; done;;
esac
`

const stubAdb = `#!/bin/sh
echo "$@" >> "$STUB_LOG.adb"
case "$1" in
devices) printf 'List of devices attached\n'; for d in $STUB_DEVICES; do printf '%s\tdevice\n' "$d"; done; printf 'emulator-5554\toffline\n\n';;
connect) case " $STUB_REACHABLE " in *" $2 "*) echo "connected to $2";; *) echo "failed to connect to $2";; esac;;
-s) echo ok;;
esac
`

func stubs(t *testing.T) (*Mirror, string) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stubs")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "scrcpy"), []byte(stubScrcpy), 0o755)
	os.WriteFile(filepath.Join(dir, "adb"), []byte(stubAdb), 0o755)
	logp := filepath.Join(dir, "log")
	t.Setenv("STUB_LOG", logp)
	return New(filepath.Join(dir, "scrcpy"), filepath.Join(dir, "adb"), nil), logp
}

func read(p string) string { b, _ := os.ReadFile(p); return string(b) }

func TestArgs(t *testing.T) {
	for _, tc := range []struct {
		r        Request
		wireless bool
		want     string
	}{
		{Request{Kind: Screen}, false, "-s S --window-title Phone --stay-awake"},
		{Request{Kind: Camera, Quality: "smooth"}, true, "-s S --window-title Phone Camera --video-source=camera --camera-facing=back --no-audio --video-bit-rate=2M --max-size=1024 --max-fps=60"},
		{Request{Kind: App, Pkg: "dev.example.maps", Name: "Maps", Quality: "sharp"}, true, "-s S --window-title Maps --new-display --start-app=dev.example.maps --no-audio --video-bit-rate=8M --max-fps=30"},
		{Request{Kind: Screen}, true, "-s S --window-title Phone --stay-awake --video-bit-rate=4M --max-size=1600 --max-fps=30"},
	} {
		if got := strings.Join(Args("S", tc.r, tc.wireless), " "); got != tc.want {
			t.Errorf("%+v %v:\n got %s\nwant %s", tc.r, tc.wireless, got, tc.want)
		}
	}
	// The title is one argument even with spaces.
	if a := Args("S", Request{Kind: Camera}, false); a[3] != "Phone Camera" {
		t.Fatal(a)
	}
}

func TestDevicesAndCable(t *testing.T) {
	m, _ := stubs(t)
	t.Setenv("STUB_DEVICES", "adb-XYZ._adb-tls-connect._tcp 00AA11 10.0.0.1:5555")
	d := m.Devices()
	if !reflect.DeepEqual(d, []string{"adb-XYZ._adb-tls-connect._tcp", "00AA11", "10.0.0.1:5555"}) {
		t.Fatalf("%q", d)
	}
	if s, w := Cable(d); s != "00AA11" || w {
		t.Fatal(s, w)
	}
	if s, w := Cable(d[:1]); s != d[0] || !w {
		t.Fatal(s, w)
	}
	if s, _ := Cable(nil); s != "" {
		t.Fatal(s)
	}
}

func TestReachTriesEachAndLetsGo(t *testing.T) {
	m, logp := stubs(t)
	t.Setenv("STUB_REACHABLE", "10.0.0.1:5555")
	if got := m.Reach([]string{"192.168.1.20", "10.0.0.1"}, 5555); got != "10.0.0.1:5555" {
		t.Fatal(got)
	}
	l := read(logp + ".adb")
	if !strings.Contains(l, "disconnect 192.168.1.20:5555") || !strings.Contains(l, "-s 10.0.0.1:5555 shell echo ok") {
		t.Fatal(l)
	}
	if m.Reach([]string{"192.168.1.20"}, 5555) != "" {
		t.Fatal("reached what doesn't answer")
	}
}

func TestLaunchRunsAndStops(t *testing.T) {
	m, logp := stubs(t)
	ended := make(chan string, 1)
	if err := m.Launch("10.0.0.1:5555", Request{Kind: Screen}, true, func(_ time.Duration, why string) { ended <- why }); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if m.Running() != 1 {
		t.Fatal("not running")
	}
	if !strings.Contains(read(logp+".scrcpy"), "-s 10.0.0.1:5555 --window-title Phone --stay-awake --video-bit-rate=4M") {
		t.Fatal(read(logp + ".scrcpy"))
	}
	m.StopAll()
	select {
	case why := <-ended:
		if why != "" {
			t.Fatalf("a closed window reported %q", why)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("didn't stop")
	}
	if m.Running() != 0 || !strings.Contains(read(logp+".adb"), "disconnect 10.0.0.1:5555") {
		t.Fatal("the wireless connection wasn't let go of")
	}
}

func TestLaunchFailureSaysWhy(t *testing.T) {
	m, logp := stubs(t)
	t.Setenv("STUB_SCRCPY", "fail")
	ended := make(chan string, 1)
	m.Launch("00AA11", Request{Kind: Camera}, false, func(_ time.Duration, why string) { ended <- why })
	select {
	case why := <-ended:
		if why != "ERROR: Could not find any ADB device | ERROR: Server connection failed" {
			t.Fatalf("%q", why)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no end")
	}
	if strings.Contains(read(logp+".adb"), "disconnect") {
		t.Fatal("a cable was disconnected")
	}
}

func TestNoTool(t *testing.T) {
	m := &Mirror{running: map[*exec.Cmd]bool{}}
	if m.Available() || m.Launch("S", Request{}, false, nil) != ErrNoTool {
		t.Fatal("ran without scrcpy")
	}
}
