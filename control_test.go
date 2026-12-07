//go:build goobdev

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ms "goobkit/mediasource"

	"gooblink/internal/control"
)

func TestCommandLineRequests(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
		bad  bool
	}{
		{[]string{"--status"}, "status", false},
		{[]string{"--login"}, "login", false},
		{[]string{"--login", "on"}, "login", false},
		{[]string{"--login", "maybe"}, "", true},
		{[]string{"--phone-dnd", "off"}, "phoneDND", false},
		{[]string{"--phone-dnd"}, "", true},
		{[]string{"notify"}, "", true},
		{[]string{"notify", "Build done", "in", "3 min"}, "notify", false},
		{[]string{"--photo"}, "photo", false},
		{[]string{"--dial"}, "", true},
		{[]string{"--dial", "+15550100"}, "dial", false},
		{[]string{"--cancel-transfer"}, "cancelTransfer", false},
		{[]string{"--cancel-transfer", "AB"}, "cancelTransfer", false},
	} {
		r, err := request(tc.args)
		if (err != nil) != tc.bad || (!tc.bad && r["type"] != tc.want) {
			t.Errorf("%v: %v %v", tc.args, r, err)
		}
	}
	if r, _ := request([]string{"notify", "T", "a", "b"}); r["text"] != "a b" {
		t.Errorf("%v", r)
	}
	if r, _ := request([]string{"--cancel-transfer", "AB"}); r["id"] != "AB" {
		t.Errorf("%v", r)
	}
	if r, _ := request([]string{"--login", "off"}); r["on"] != false {
		t.Errorf("%v", r)
	}
}

func TestStatusAgainstARunningApp(t *testing.T) {
	d, _ := os.MkdirTemp("", "glm")
	defer os.RemoveAll(d)
	t.Setenv("GOOBLINK_RUN_DIR", filepath.Join(d, "run"))
	var out, errb bytes.Buffer
	if code := runCommand([]string{"--status"}, &out, &errb); code != 3 || !strings.Contains(errb.String(), "isn't running") {
		t.Fatalf("not running: %d %q", code, errb.String())
	}
	battery := 64
	srv, err := control.Listen(control.Folder(appID), ms.SameUserOnly(), nil, func(m control.Msg, _ func([]string)) (control.Msg, error) {
		switch m["type"] {
		case "status":
			return control.Msg{"link": "ready", "phone": "Test Phone", "battery": battery, "charging": true, "notifications": 2,
				"phonePlaying": control.Msg{"title": "Song", "artist": "Band", "playing": false}}, nil
		case "ring":
			return nil, control.Errf("notFound", "The phone is out of reach")
		case "photo":
			return control.Msg{"path": "/tmp/x/Photos/1.jpg"}, nil
		case "dial":
			return nil, control.Errf("denied", "Starting calls from other apps is switched off (Settings › General)")
		}
		return control.Msg{"said": "Sent to the phone"}, nil
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	out.Reset()
	if code := runCommand([]string{"--status"}, &out, &errb); code != 0 {
		t.Fatalf("status: %d", code)
	}
	for _, want := range []string{"Test Phone: connected", "64%, charging", "Notifications  2", "Song · Band (paused)"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("missing %q in:\n%s", want, out.String())
		}
	}
	out.Reset()
	runCommand([]string{"--status", "--json"}, &out, &errb)
	if !strings.Contains(out.String(), `"battery": 64`) {
		t.Errorf("json: %s", out.String())
	}
	errb.Reset()
	if code := runCommand([]string{"--ring"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "out of reach") {
		t.Errorf("ring: %d %q", code, errb.String())
	}
	out.Reset()
	if code := runCommand([]string{"notify", "Hi"}, &out, &errb); code != 0 || out.String() != "Sent to the phone\n" {
		t.Errorf("notify: %d %q", code, out.String())
	}
	out.Reset()
	if code := runCommand([]string{"--photo"}, &out, &errb); code != 0 || out.String() != "/tmp/x/Photos/1.jpg\n" {
		t.Errorf("photo: %d %q", code, out.String())
	}
	errb.Reset()
	if code := runCommand([]string{"--dial", "+15550100"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "switched off") {
		t.Errorf("dial: %d %q", code, errb.String())
	}
	if code := runCommand([]string{"--phone-dnd", "sideways"}, &out, &errb); code != 2 {
		t.Errorf("bad args: %d", code)
	}
}

// Without a bar feed (Windows and Linux, where the peer is only checked to be the same user) nothing of the
// phone's notifications is served: subscribing and every bar request are refused, before anything else is asked.
func TestBarFeedOnlyOnMacOS(t *testing.T) {
	if !barFeedOn("darwin") || barFeedOn("linux") || barFeedOn("windows") {
		t.Fatal("the bar feed is for macOS only")
	}
	h := &controlHandler{svc: &Link{}}
	for _, m := range []control.Msg{
		{"type": "subscribe", "topics": []any{"bar"}},
		{"type": "bar.reply", "key": "k", "text": "hi"},
		{"type": "bar.copyCode", "key": "k"},
		{"type": "bar.act", "key": "k", "i": float64(0)},
		{"type": "bar.open", "key": "k"},
	} {
		subscribed := false
		r, err := h.handle(m, func([]string) { subscribed = true })
		e, ok := err.(*control.Error)
		if r != nil || !ok || e.Code != "denied" || subscribed {
			t.Errorf("%v: %v %v (subscribed %v)", m["type"], r, err, subscribed)
		}
	}
	// Other requests still get past (here to "still starting": no core in this test).
	if _, err := h.handle(control.Msg{"type": "ring"}, nil); err == nil || err.(*control.Error).Code != "busy" {
		t.Errorf("ring: %v", err)
	}
}
