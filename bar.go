package main

// GoobLink's GoobBar plugin (cmd/gooblinkbar) is fed from here, over the control channel: it subscribes to the
// "bar" topic and gets the phone's banners (with the privacy settings applied), file transfers and the hand-over
// prompt, and answers with what was tapped on the Touch Bar. The wire is in docs/control.md.

import (
	"encoding/base64"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"

	"gooblink/internal/control"
	"gooblink/internal/core"
	"gooblink/internal/files"
)

// barTopic is the plugin's topic on the control channel.
const barTopic = "bar"

// barPluginID is the plugin's signing identifier (and its id towards GoobBar).
const barPluginID = "dev.goob.link.bar"

// barFeedOn says whether this system has the bar feed at all: only macOS, where GoobBar runs (it is Touch Bar
// only) and where the control channel checks the peer's code signature, so notification content, replies and login
// codes reach nobody but the signed plugin. On Windows and Linux the channel can only check that the peer is the
// same user, so the feed isn't created there and `subscribe` and every `bar.*` request are refused.
func barFeedOn(goos string) bool { return goos == "darwin" }

// barFeedHere is barFeedOn for this system.
var barFeedHere = barFeedOn(runtime.GOOS)

// barFeed feeds GoobLink's GoobBar plugin over the control channel.
type barFeed struct {
	svc      *Link
	srv      *control.Server
	settings *Settings

	mu       sync.Mutex
	transfer string // the last transfer event sent (id, percent, done)
	left     string // the hand-over offer shown ("" none)
}

func newBarFeed(svc *Link, settings *Settings) *barFeed {
	return &barFeed{svc: svc, settings: settings}
}

// on: the switch (Settings › General › Touch Bar) and someone listening.
func (b *barFeed) on() bool {
	return b != nil && b.srv != nil && b.settings.Bool("touchBar", true) && b.srv.Subscribers(barTopic)
}

// announce passes a banner on (or its going).
func (b *barFeed) announce(a core.Announcement) {
	if !b.on() {
		return
	}
	ev := control.Msg{"type": "notif", "notif": a}
	if a.Gone {
		ev = control.Msg{"type": "notifGone", "key": a.Key}
	} else if a.Icon != "" {
		// The app's icon, small enough for the bar's image limit (512 KB).
		if data, err := os.ReadFile(a.Icon); err == nil && len(data) <= 256<<10 {
			ev["icon"] = base64.StdEncoding.EncodeToString(data)
		}
	}
	b.srv.Publish(barTopic, ev)
}

// snapshot follows what the panel shows for the transfer and the hand-over prompt.
func (b *barFeed) snapshot(s core.Snapshot) {
	if !b.on() {
		return
	}
	var tr control.Msg
	key := ""
	b.mu.Lock()
	last := b.transfer
	b.mu.Unlock()
	if t := s.Transfer; t != nil && b.settings.Bool("transferPanel", true) {
		pc := int(t.Fraction * 100)
		key = fmt.Sprintf("%s/%d/%d", t.ID, pc, t.Index) // a new event for each whole percent and each file
		tr = transferEvent(*t)
	} else if e := s.Ended; e != nil && strings.HasPrefix(last, e.ID+"/") && b.settings.Bool("transferPanel", true) {
		// The one the bar was following has ended: its last word (sent, cancelled, not sent).
		key = "ended:" + e.ID
		tr = transferEvent(*e)
	}
	left := ""
	var lm control.Msg
	if l := s.LeftBehind; l != nil {
		left = l.Title + "\x00" + l.Artist
		lm = control.Msg{"type": "handoff", "title": l.Title, "artist": l.Artist, "app": l.App}
	} else if l := s.CarryOn; l != nil {
		// After waking, with the phone here and playing: "Play Here" moves the music live (bar.takeHere).
		left = "live\x00" + l.Title + "\x00" + l.Artist
		lm = control.Msg{"type": "handoff", "title": l.Title, "artist": l.Artist, "app": l.App, "live": true}
	}
	b.mu.Lock()
	sendTr := key != b.transfer
	b.transfer = key
	sendLeft := left != b.left
	b.left = left
	b.mu.Unlock()
	if sendTr {
		if tr == nil {
			tr = control.Msg{"type": "transfer", "gone": true}
		}
		b.srv.Publish(barTopic, tr)
	}
	if sendLeft {
		if lm == nil {
			lm = control.Msg{"type": "handoff", "gone": true}
		}
		b.srv.Publish(barTopic, lm)
	}
}

// transferEvent is a transfer as the bar feed sends it (docs/control.md).
func transferEvent(t files.Progress) control.Msg {
	return control.Msg{"type": "transfer", "id": t.ID, "name": t.Name, "sending": t.Sending, "fraction": t.Fraction,
		"secondsLeft": t.SecondsLeft, "bytes": t.Bytes, "total": t.Total, "index": t.Index, "count": t.Count,
		"done": t.Done, "ok": t.OK, "cancelled": t.Cancelled, "byPhone": t.ByPhone}
}

// handle answers the plugin's requests; ok false: not one of these.
func (b *barFeed) handle(typ string, m control.Msg, sub func([]string)) (control.Msg, error, bool) {
	str := func(k string) string { s, _ := m[k].(string); return s }
	if typ == "subscribe" {
		var topics []string
		list, _ := m["topics"].([]any)
		for _, t := range list {
			if s, _ := t.(string); s == barTopic {
				topics = append(topics, s)
			} else {
				return nil, control.Errf("invalid", "Unknown topic %v", t), true
			}
		}
		sub(topics)
		// What is going on now, for a plugin that has just come.
		b.mu.Lock()
		b.transfer, b.left = "", ""
		b.mu.Unlock()
		if c := b.svc.core; c != nil {
			go b.snapshot(c.Snapshot())
		}
		return control.Msg{"touchBar": b.settings.Bool("touchBar", true)}, nil, true
	}
	if !strings.HasPrefix(typ, "bar.") {
		return nil, nil, false
	}
	c := b.svc.core
	if c == nil {
		return nil, control.Errf("busy", "GoobLink is still starting"), true
	}
	key := str("key")
	switch typ {
	case "bar.open":
		c.OpenOnPhone(key)
	case "bar.dismiss":
		c.Dismiss(key)
	case "bar.act":
		i, ok := m["i"].(float64)
		if !ok {
			return nil, control.Errf("invalid", "i must be a number"), true
		}
		c.Act(key, int(i))
	case "bar.reply":
		if strings.TrimSpace(str("text")) == "" {
			return nil, control.Errf("invalid", "Nothing to send"), true
		}
		if !c.Reply(key, str("text")) {
			return nil, control.Errf("notFound", "Not sent: the phone is out of reach. Kept as a draft."), true
		}
	case "bar.copyCode":
		if !c.CopyCode(key) {
			return nil, control.Errf("notFound", "That code has gone"), true
		}
	case "bar.takeLeft":
		if s := c.Snapshot(); s.LeftBehind == nil && s.CarryOn != nil {
			c.TakeCarryOn() // a plugin from before bar.takeHere, answering the offer after waking
		} else {
			c.TakeLeftBehind()
		}
	case "bar.takeHere":
		c.TakeCarryOn()
	case "bar.notNow":
		// The prompt goes away on the bar; the panel keeps its left-behind offer, the offer after waking ends.
		c.DeclineCarryOn()
	default:
		return nil, control.Errf("unsupported", "Unknown request %q", typ), true
	}
	return nil, nil, true
}
