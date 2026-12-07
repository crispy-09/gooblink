package barplugin

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// peer is the far end of a pipe: GoobBar or GoobLink as the plugin sees them.
type peer struct {
	t      *testing.T
	nc     net.Conn
	mu     sync.Mutex
	got    []Msg
	answer func(Msg) Msg // reply to a request (nil reply: plain ok)
	wmu    sync.Mutex
}

func newPeer(t *testing.T, answer func(Msg) Msg) (*peer, *Conn) {
	a, b := net.Pipe()
	p := &peer{t: t, nc: a, answer: answer}
	go p.read()
	c := NewConn(b)
	t.Cleanup(func() { a.Close(); b.Close() })
	return p, c
}

func (p *peer) read() {
	r := bufio.NewReader(p.nc)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var m Msg
		json.Unmarshal(line, &m)
		p.mu.Lock()
		p.got = append(p.got, m)
		p.mu.Unlock()
		if id, ok := m["id"]; ok {
			var r Msg
			if p.answer != nil {
				r = p.answer(m)
			}
			if r == nil {
				r = Msg{"type": "ok"}
			}
			r["re"] = id
			p.send(r)
		}
	}
}

func (p *peer) send(m Msg) {
	b, _ := json.Marshal(m)
	p.wmu.Lock()
	defer p.wmu.Unlock()
	p.nc.Write(append(b, '\n'))
}

// find waits for a message of type typ matching ok.
func (p *peer) find(typ string, ok func(Msg) bool) Msg {
	p.t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		p.mu.Lock()
		for _, m := range p.got {
			if m["type"] == typ && (ok == nil || ok(m)) {
				p.mu.Unlock()
				return m
			}
		}
		p.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	p.t.Fatalf("no %s arrived; got %v", typ, p.types())
	return nil
}

func (p *peer) count(typ string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, m := range p.got {
		if m["type"] == typ {
			n++
		}
	}
	return n
}

func (p *peer) types() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	var s []string
	for _, m := range p.got {
		s = append(s, m["type"].(string))
	}
	return s
}

func (p *peer) reset() { p.mu.Lock(); p.got = nil; p.mu.Unlock() }

var allGrants = []any{"toast", "takeover", "ask"}

func host(t *testing.T, answer func(Msg) Msg) (*peer, *Conn) {
	return newPeer(t, func(m Msg) Msg {
		if answer != nil {
			if r := answer(m); r != nil {
				return r
			}
		}
		switch m["type"] {
		case "hello":
			return Msg{"type": "welcome", "protocol": 1, "host": Msg{"id": "dev.goob.bar"}, "grants": allGrants}
		case "ask":
			return Msg{"type": "answer", "text": "On my way"}
		}
		return nil
	})
}

func start(t *testing.T, hostAnswer, linkAnswer func(Msg) Msg) (*peer, *peer, *Plugin) {
	h, hc := host(t, hostAnswer)
	l, lc := newPeer(t, linkAnswer)
	p := New(func(s string) { t.Log(s) })
	grants, err := Hello(context.Background(), hc, "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go p.Run(ctx, hc, grants)
	p.SetFeed(lc)
	time.Sleep(50 * time.Millisecond)
	return h, l, p
}

func items(m Msg) map[string]Msg {
	out := map[string]Msg{}
	for _, it := range m["items"].([]any) {
		i := it.(map[string]any)
		out[i["id"].(string)] = i
	}
	return out
}

func png() string {
	return base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nsmall icon"))
}

// A notification: its icon, title and text, reply, its buttons and dismiss, on the whole bar for the chosen time.
func TestNotificationBanner(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	if s := h.find("settings", nil); len(s["items"].([]any)) != len(declared) {
		t.Fatal("settings not declared")
	}
	l.send(Msg{"type": "notif", "icon": png(), "notif": Msg{"key": "k1", "pkg": "dev.example.chat", "app": "Chat", "title": "Sam",
		"text": "Are we still on?", "canReply": true, "actions": []any{Msg{"i": 0, "title": "Mark as read"}}}})
	h.find("putImage", func(m Msg) bool { return m["imageId"] == "icon-dev.example.chat" })
	r := items(h.find("render", nil))
	if r["icon"]["kind"] != "image" || r["reply"] == nil || r["act-0"]["title"] != "Mark as read" || r["dismiss"] == nil {
		t.Fatalf("%v", r)
	}
	if runs := r["text"]["runs"].([]any); runs[0].(map[string]any)["text"] != "Sam" || !strings.Contains(runs[1].(map[string]any)["text"].(string), "Are we still on?") {
		t.Fatalf("%v", runs)
	}
	if to := h.find("takeover", nil); to["seconds"] != 8.0 || to["priority"] != "normal" {
		t.Fatal(to)
	}
	// A tap on the text opens it on the phone and gives the bar back.
	h.send(Msg{"type": "gesture", "item": "text", "kind": "tap"})
	l.find("bar.open", func(m Msg) bool { return m["key"] == "k1" })
	h.find("release", nil)
	h.find("toast", func(m Msg) bool { return m["text"] == "Opened on the phone" })
}

// Quick reply: GoobBar asks on the bar itself; the text goes to GoobLink; a reply that couldn't go says so.
func TestQuickReply(t *testing.T) {
	notSent := false
	h, l, _ := start(t, nil, func(m Msg) Msg {
		if m["type"] == "bar.reply" && notSent {
			return Msg{"type": "error", "code": "notFound", "message": "Not sent: the phone is out of reach. Kept as a draft."}
		}
		return nil
	})
	post := func() {
		l.send(Msg{"type": "notif", "notif": Msg{"key": "k1", "pkg": "p", "app": "Chat", "title": "Sam", "text": "Hi", "canReply": true}})
		h.find("takeover", nil)
	}
	post()
	h.send(Msg{"type": "press", "item": "reply"})
	if a := h.find("ask", nil); a["prompt"] != "Reply to Sam" || a["after"] != "reply" {
		t.Fatal(a)
	}
	l.find("bar.reply", func(m Msg) bool { return m["text"] == "On my way" && m["key"] == "k1" })
	h.find("toast", func(m Msg) bool { return m["text"] == "Sent" })

	notSent = true
	h.reset()
	l.reset()
	post()
	h.send(Msg{"type": "press", "item": "reply"})
	h.find("toast", func(m Msg) bool { return strings.HasPrefix(m["text"].(string), "Not sent") })
}

// A login code: the copy button shows it (or not, with hidden content) and the copy happens in GoobLink.
func TestLoginCode(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	l.send(Msg{"type": "notif", "notif": Msg{"key": "c1", "pkg": "p", "app": "Bank", "title": "Bank", "text": "Your code is 482913", "hasCode": true, "code": "482913"}})
	if r := items(h.find("render", nil)); r["code"]["title"] != "Copy 482913" {
		t.Fatal(r)
	}
	if to := h.find("takeover", nil); to["seconds"] != 20.0 {
		t.Fatal(to)
	}
	h.send(Msg{"type": "press", "item": "code"})
	l.find("bar.copyCode", func(m Msg) bool { return m["key"] == "c1" })
	h.find("toast", func(m Msg) bool { return m["text"] == "Copied" })

	h.reset()
	l.send(Msg{"type": "notif", "notif": Msg{"key": "c2", "pkg": "p", "app": "Bank", "hidden": true, "hasCode": true}})
	r := items(h.find("render", nil))
	if r["code"]["title"] != "Copy Code" || strings.Contains(r["text"]["runs"].([]any)[0].(map[string]any)["text"].(string), "4829") {
		t.Fatal(r)
	}
}

// A call takes the bar at high priority with the phone's own buttons and keeps it while it rings; other news meanwhile
// is a toast; it goes when the call ends.
func TestCallBanner(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	l.send(Msg{"type": "notif", "notif": Msg{"key": "call", "pkg": "dialer", "app": "Phone", "title": "Sam", "text": "Incoming call", "call": true,
		"actions": []any{Msg{"i": 0, "title": "Answer"}, Msg{"i": 1, "title": "Decline"}}}})
	r := items(h.find("render", nil))
	if r["act-0"]["title"] != "Answer" || r["act-1"]["title"] != "Decline" || r["dismiss"] != nil || r["reply"] != nil {
		t.Fatal(r)
	}
	if to := h.find("takeover", nil); to["priority"] != "high" {
		t.Fatal(to)
	}
	l.send(Msg{"type": "notif", "notif": Msg{"key": "k9", "pkg": "p", "app": "Mail", "title": "Weekly summary"}})
	h.find("toast", func(m Msg) bool { return m["text"] == "Mail: Weekly summary" })
	h.send(Msg{"type": "takeoverEnded", "reason": "timeout"})
	time.Sleep(100 * time.Millisecond)
	if h.count("takeover") != 2 {
		t.Fatal("a ringing call let the bar go")
	}
	h.send(Msg{"type": "press", "item": "act-1"})
	l.find("bar.act", func(m Msg) bool { return m["i"] == 1.0 })
	l.send(Msg{"type": "notifGone", "key": "call"})
	h.find("release", nil)
}

// Files crossing: toasts in the window's words, at most one a second, and one when done.
func TestTransferToasts(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	for i := 1; i <= 5; i++ {
		l.send(Msg{"type": "transfer", "id": "t", "name": "map.zip", "sending": true, "fraction": float64(i) / 10, "secondsLeft": 9})
		time.Sleep(20 * time.Millisecond)
	}
	h.find("toast", func(m Msg) bool { return m["text"] == "Sending map.zip · 10% · a few seconds left" })
	time.Sleep(100 * time.Millisecond)
	if n := h.count("toast"); n != 1 {
		t.Fatalf("%d toasts in a tenth of a second", n)
	}
	l.send(Msg{"type": "transfer", "id": "t", "name": "map.zip", "sending": true, "fraction": 1, "done": true, "ok": true})
	h.find("toast", func(m Msg) bool { return m["text"] == "Sent map.zip to the phone" })
}

// Several files at once: which one of how many, minutes rather than seconds; cancelled on the phone is said so.
func TestTransferToastsBatchAndCancel(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	l.send(Msg{"type": "transfer", "id": "b", "name": "clip.mov", "sending": false, "fraction": 0.4, "secondsLeft": 200.0,
		"bytes": 400.0 * (1 << 20), "total": 1000.0 * (1 << 20), "index": 2.0, "count": 5.0})
	h.find("toast", func(m Msg) bool { return m["text"] == "Receiving clip.mov (2 of 5) · 40% · about 3 min left" })
	l.send(Msg{"type": "transfer", "id": "b", "name": "clip.mov", "sending": false, "fraction": 0.4, "count": 5.0, "index": 5.0,
		"done": true, "ok": false, "cancelled": true, "byPhone": true})
	h.find("toast", func(m Msg) bool { return m["text"] == "Receiving 5 files cancelled on the phone" })
	// A GoobLink from before "ok": done meant arrived.
	l.send(Msg{"type": "transfer", "id": "c", "name": "a.txt", "sending": false, "fraction": 1, "done": true})
	h.find("toast", func(m Msg) bool { return m["text"] == "Received a.txt" })
}

// The offer to carry on the phone's music here.
func TestHandoffPrompt(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	l.send(Msg{"type": "handoff", "title": "Sample Song", "artist": "Sample Artist"})
	r := items(h.find("render", nil))
	if r["take"]["title"] != "Play Here" || r["notnow"] == nil {
		t.Fatal(r)
	}
	h.send(Msg{"type": "press", "item": "take"})
	l.find("bar.takeLeft", nil)
	h.find("release", nil)
}

// The offer after this computer wakes, with the phone here and playing: the same banner, and "Play Here" asks for
// the live hand-over (bar.takeHere), not what was left behind.
func TestHandoffPromptAfterWake(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	l.send(Msg{"type": "handoff", "title": "Sample Song", "artist": "Sample Artist", "live": true})
	r := items(h.find("render", nil))
	if r["take"]["title"] != "Play Here" || r["notnow"] == nil {
		t.Fatal(r)
	}
	h.send(Msg{"type": "press", "item": "take"})
	l.find("bar.takeHere", nil)
	h.find("release", nil)
	if l.count("bar.takeLeft") != 0 {
		t.Fatal("asked for what was left behind")
	}
}

// The user's settings in GoobBar are kept to; a bar taken by another plugin turns a banner into a toast.
func TestSettingsAndBusyBar(t *testing.T) {
	busy := true
	h, l, _ := start(t, func(m Msg) Msg {
		if m["type"] == "takeover" && busy {
			return Msg{"type": "error", "code": "busy", "message": "Held by another plugin"}
		}
		return nil
	}, nil)
	l.send(Msg{"type": "notif", "notif": Msg{"key": "k1", "pkg": "p", "app": "Chat", "title": "Sam", "text": "Hi"}})
	h.find("toast", func(m Msg) bool { return m["text"] == "Chat: Sam · Hi" })
	busy = false
	h.send(Msg{"type": "settings", "values": Msg{"notifs": false, "seconds": "12"}})
	time.Sleep(50 * time.Millisecond)
	h.reset()
	l.send(Msg{"type": "notif", "notif": Msg{"key": "k2", "pkg": "p", "app": "Chat", "title": "Sam", "text": "Hi"}})
	time.Sleep(200 * time.Millisecond)
	if h.count("render")+h.count("toast") != 0 {
		t.Fatal("shown with notifications switched off")
	}
	h.send(Msg{"type": "settings", "values": Msg{"notifs": true, "seconds": "12"}})
	time.Sleep(50 * time.Millisecond)
	l.send(Msg{"type": "notif", "notif": Msg{"key": "k3", "pkg": "p", "app": "Chat", "title": "Sam", "text": "Hi"}})
	if to := h.find("takeover", nil); to["seconds"] != 12.0 {
		t.Fatal(to)
	}
}

// Without the takeover grant (the user turned it off in GoobBar), banners become toasts.
func TestWithoutTakeover(t *testing.T) {
	h, l, _ := start(t, nil, nil)
	h.send(Msg{"type": "grants", "grants": []any{"toast"}})
	time.Sleep(50 * time.Millisecond)
	l.send(Msg{"type": "notif", "notif": Msg{"key": "k1", "pkg": "p", "app": "Chat", "title": "Sam"}})
	h.find("toast", nil)
	if h.count("takeover") != 0 {
		t.Fatal("took the bar without the grant")
	}
}

// GoobBar refusing the plugin (switched off, or another copy connected) ends the attempt with its reason.
func TestRefused(t *testing.T) {
	_, hc := host(t, func(m Msg) Msg {
		if m["type"] == "hello" {
			return Msg{"type": "error", "code": "denied", "message": "Switched off in GoobBar's settings"}
		}
		return nil
	})
	_, err := Hello(context.Background(), hc, "test")
	if e, ok := err.(*RemoteError); !ok || e.Code != "denied" {
		t.Fatal(err)
	}
}

// A ping from GoobBar is answered at once, whatever the plugin is doing.
func TestPing(t *testing.T) {
	h, _, _ := start(t, nil, nil)
	h.send(Msg{"type": "ping", "id": 99})
	h.find("ok", func(m Msg) bool { return m["re"] == 99.0 })
}

// GoobBar makes a plugin wait 15 s between two takeovers: a login code (or a call) that comes meanwhile is a toast
// at once, and takes the bar when it may, if it is still there.
func TestCodeWaitsOutTheCooldown(t *testing.T) {
	var cool atomic.Bool
	cool.Store(true)
	h, l, _ := start(t, func(m Msg) Msg {
		if m["type"] == "takeover" && cool.Swap(false) {
			return Msg{"type": "error", "code": "busy", "message": "It had the bar a moment ago; again in 1 s"}
		}
		return nil
	}, nil)
	l.send(Msg{"type": "notif", "notif": Msg{"key": "c1", "pkg": "p", "app": "Bank", "title": "Bank", "text": "Your code is 482913", "hasCode": true, "code": "482913"}})
	h.find("toast", func(m Msg) bool { return m["text"] == "Bank · code 482913" })
	time.Sleep(1500 * time.Millisecond)
	if h.count("takeover") != 2 {
		t.Fatal("the code didn't take the bar once it could")
	}
	// One that went meanwhile isn't shown.
	cool.Store(true)
	h.reset()
	l.send(Msg{"type": "notif", "notif": Msg{"key": "c2", "pkg": "p", "app": "Bank", "hasCode": true, "code": "1111"}})
	h.find("toast", nil)
	l.send(Msg{"type": "notifGone", "key": "c2"})
	time.Sleep(1500 * time.Millisecond)
	if h.count("takeover") != 1 {
		t.Fatal("a code that went was shown")
	}
}
