// Package barplugin is GoobLink's GoobBar plugin (cmd/gooblinkbar): it shows the phone's banners on the Touch Bar.
// It has no region of its own: it takes the whole bar for a moment (GoobBar's takeover) for a notification, a
// login code, a call or the offer to carry on the phone's music here, and shows files crossing as toasts. What it
// shows comes from the running GoobLink over its control channel (the "bar" topic); what is tapped goes back the
// same way. The GoobBar side is docs/plugin-protocol.md in GoobBar; the GoobLink side is docs/control.md here.
package barplugin

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"
	"sync"
	"time"

	"gooblink/internal/files"
)

// ID is the plugin's id, equal to its signing identifier (GoobBar's first-party list has it).
const ID = "dev.goob.link.bar"

// Settings the plugin declares; GoobBar shows them under "GoobLink" and stores the user's values.
var declared = []Msg{
	{"key": "notifs", "title": "Phone Notifications", "kind": "switch", "default": true, "section": "Show"},
	{"key": "calls", "title": "Calls", "kind": "switch", "default": true, "section": "Show"},
	{"key": "transfers", "title": "Files Crossing", "kind": "switch", "default": true, "section": "Show"},
	{"key": "handoff", "title": "Offer to Carry On the Phone's Music", "kind": "switch", "default": true, "section": "Show"},
	{"key": "quickReply", "title": "Quick Reply", "kind": "switch", "default": true, "section": "Banners"},
	{"key": "seconds", "title": "Banner Time", "kind": "choice", "default": "8", "section": "Banners",
		"options": []Msg{{"value": "5", "title": "5 s"}, {"value": "8", "title": "8 s"}, {"value": "12", "title": "12 s"}}},
}

type settings struct {
	notifs, calls, transfers, handoff, quickReply bool
	seconds                                       int
}

func defaults() settings {
	return settings{notifs: true, calls: true, transfers: true, handoff: true, quickReply: true, seconds: 8}
}

// banner is what holds the bar.
type banner struct {
	kind    string // notif, code, call, handoff
	key     string
	pkg     string
	app     string
	title   string
	text    string
	reply   bool
	actions []action
	code    string // the code shown on its button ("" with hidden content)
	live    bool   // a hand-over offer made while the phone is here: "Play Here" moves the music live
	gen     int
}

type action struct {
	i     int
	title string
}

// Plugin is one run of the plugin against one GoobBar connection.
type Plugin struct {
	log func(string)
	do  chan func()

	fmu  sync.Mutex
	next *Conn // the newest connection to GoobLink, taken up by the loop

	bar     *Conn
	feed    *Conn
	set     settings
	grants  map[string]bool
	cur     *banner
	waiting *banner // a call or code to show once GoobBar lets the bar be taken again
	gen     int
	toastAt time.Time
	icons   map[string]string // pkg → base64 PNG, the latest from GoobLink
}

// New makes a plugin.
func New(log func(string)) *Plugin {
	if log == nil {
		log = func(string) {}
	}
	return &Plugin{log: log, do: make(chan func(), 64), set: defaults(), icons: map[string]string{}}
}

// SetFeed hands the plugin a new connection to GoobLink, already subscribed to the bar topic (nil: none).
func (p *Plugin) SetFeed(c *Conn) {
	p.fmu.Lock()
	p.next = c
	p.fmu.Unlock()
	p.post(func() {})
}

// post runs f on the plugin's loop; dropped when the loop is busy or not running (only what is on screen is lost).
func (p *Plugin) post(f func()) {
	select {
	case p.do <- f:
	default:
	}
}

// Hello opens the session with GoobBar: hello, welcome, and the settings. A refusal comes back as *RemoteError
// (denied: switched off, or waiting for the user; busy: another copy is connected).
func Hello(ctx context.Context, bar *Conn, version string) (grants map[string]bool, err error) {
	r, err := bar.Request(ctx, Msg{"type": "hello", "protocols": []int{1}, "plugin": Msg{"id": ID, "name": "GoobLink", "version": version}})
	if err != nil {
		return nil, err
	}
	if r["type"] != "welcome" {
		return nil, fmt.Errorf("GoobBar answered %v", r["type"])
	}
	grants = map[string]bool{}
	list, _ := r["grants"].([]any)
	for _, g := range list {
		if s, ok := g.(string); ok {
			grants[s] = true
		}
	}
	if _, err := bar.Request(ctx, Msg{"type": "settings", "items": declared}); err != nil {
		return nil, err
	}
	return grants, nil
}

// Run serves one GoobBar connection, opened with Hello, until it ends or ctx is done.
func (p *Plugin) Run(ctx context.Context, bar *Conn, grants map[string]bool) {
	p.bar, p.grants, p.cur = bar, grants, nil
	var feedEvents <-chan Msg
	for {
		p.fmu.Lock()
		if p.next != p.feed {
			p.feed = p.next
			p.clear()
		}
		p.fmu.Unlock()
		if p.feed != nil {
			feedEvents = p.feed.Events()
		} else {
			feedEvents = nil
		}
		select {
		case <-ctx.Done():
			bar.Send(Msg{"type": "bye"})
			return
		case <-bar.Done():
			return
		case f := <-p.do:
			f()
		case m := <-bar.Events():
			p.fromBar(m)
		case m, ok := <-feedEvents:
			if !ok {
				p.fmu.Lock()
				if p.next == p.feed {
					p.next = nil
				}
				p.fmu.Unlock()
				p.feed = nil
				continue
			}
			p.fromLink(m)
		}
	}
}

// ---- from GoobLink ----

func str(m Msg, k string) string   { s, _ := m[k].(string); return s }
func boolean(m Msg, k string) bool { b, _ := m[k].(bool); return b }
func num(m Msg, k string) float64  { f, _ := m[k].(float64); return f }

func (p *Plugin) fromLink(m Msg) {
	switch str(m, "type") {
	case "notif":
		n, _ := m["notif"].(map[string]any)
		if n == nil {
			return
		}
		if icon := str(m, "icon"); Icon(icon) {
			p.icons[str(n, "pkg")] = icon
		}
		b := &banner{kind: "notif", key: str(n, "key"), app: str(n, "app"), title: str(n, "title"), text: str(n, "text"),
			reply: boolean(n, "canReply")}
		pkg := str(n, "pkg")
		if acts, ok := n["actions"].([]any); ok {
			for _, a := range acts {
				if am, ok := a.(map[string]any); ok && str(am, "title") != "" {
					b.actions = append(b.actions, action{i: int(num(am, "i")), title: str(am, "title")})
				}
			}
		}
		if boolean(n, "hidden") {
			b.title, b.text = "", "New notification"
		}
		switch {
		case boolean(n, "call"):
			if !p.set.calls {
				return
			}
			b.kind, b.reply = "call", false
		case boolean(n, "hasCode"):
			if !p.set.notifs {
				return
			}
			b.kind, b.code = "code", str(n, "code")
		default:
			if !p.set.notifs {
				return
			}
		}
		p.show(b, pkg)
	case "notifGone":
		if p.waiting != nil && p.waiting.key == str(m, "key") {
			p.waiting = nil
		}
		if p.cur != nil && p.cur.key == str(m, "key") && p.cur.kind != "handoff" {
			p.release()
		}
	case "transfer":
		if !p.set.transfers || boolean(m, "gone") {
			return
		}
		t := transferOf(m)
		symbol := map[bool]string{true: "arrow.up.doc", false: "arrow.down.doc"}[t.Sending]
		if t.Done {
			p.toast(files.Outcome(t), symbol, 3, true)
			return
		}
		if time.Since(p.toastAt) < time.Second {
			return // a toast a second is plenty; the next one carries the newer figure
		}
		p.toast(TransferText(t), symbol, 2, false)
	case "handoff":
		if boolean(m, "gone") {
			if p.waiting != nil && p.waiting.kind == "handoff" {
				p.waiting = nil
			}
			if p.cur != nil && p.cur.kind == "handoff" {
				p.release()
			}
			return
		}
		if !p.set.handoff || (p.cur != nil && p.cur.kind != "handoff") {
			return
		}
		what := str(m, "title")
		if a := str(m, "artist"); a != "" {
			what += " · " + a
		}
		if p.cur != nil {
			// The offer already up changes (left behind, then the phone is back): the same banner, redrawn, and
			// no second takeover, which GoobBar would refuse so soon after the first.
			p.cur.text, p.cur.live = what, boolean(m, "live")
			p.bar.Send(Msg{"type": "render", "items": p.items(p.cur, "")})
			return
		}
		p.show(&banner{kind: "handoff", title: "Carry on here?", text: what, live: boolean(m, "live")}, "")
	}
}

// transferOf reads a transfer event (docs/control.md, "Bar events").
func transferOf(m Msg) files.Progress {
	t := files.Progress{ID: str(m, "id"), Name: str(m, "name"), Sending: boolean(m, "sending"), Fraction: num(m, "fraction"),
		SecondsLeft: int(num(m, "secondsLeft")), Bytes: int64(num(m, "bytes")), Total: int64(num(m, "total")),
		Index: int(num(m, "index")), Count: int(num(m, "count")), Done: boolean(m, "done"), OK: boolean(m, "ok"),
		Cancelled: boolean(m, "cancelled"), ByPhone: boolean(m, "byPhone")}
	if _, said := m["ok"]; !said && !t.Cancelled {
		t.OK = true // a GoobLink from before "ok" sent "done" only for a file that arrived
	}
	return t
}

// TransferText is a transfer's toast: the window's words, short (no sizes), with the percentage the bar can't draw.
// "Sending map.zip (2 of 3) · 40% · about 25 s left".
func TransferText(t files.Progress) string {
	label, detail := files.Words(t, true)
	s := fmt.Sprintf("%s · %d%%", label, int(t.Fraction*100))
	if detail != "" {
		s += " · " + detail
	}
	return s
}

// ---- the bar ----

func (p *Plugin) clear() {
	if p.cur != nil {
		p.release()
	}
}

func (p *Plugin) show(b *banner, pkg string) {
	// A ringing call keeps the bar: anything else meanwhile is a toast.
	if p.cur != nil && p.cur.kind == "call" && b.kind != "call" {
		p.toast(oneLine(b), "", 4, false)
		return
	}
	if !p.grants["takeover"] {
		p.toast(oneLine(b), "", 4, false)
		return
	}
	p.gen++
	b.gen, b.pkg = p.gen, pkg
	if p.waiting == b {
		p.waiting = nil
	}
	p.cur = b
	items := p.items(b, pkg)
	seconds, priority := float64(p.set.seconds), "normal"
	switch b.kind {
	case "code":
		seconds = max(seconds, 20) // time to read it and tap
	case "handoff":
		seconds = 20
	case "call":
		seconds, priority = 120, "high" // GoobBar's longest; a call rings for less
	}
	icon := p.icons[pkg]
	bar, gen := p.bar, b.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		if icon != "" {
			if _, err := bar.Request(ctx, Msg{"type": "putImage", "imageId": "icon-" + pkg, "mime": "image/png", "data": icon}); err != nil {
				items = items[1:] // the icon was refused: without it
			}
		}
		bar.Send(Msg{"type": "render", "items": items})
		_, err := bar.Request(ctx, Msg{"type": "takeover", "seconds": seconds, "priority": priority})
		if err != nil {
			p.log("the bar wasn't given: " + err.Error())
			wait := againIn(err)
			p.post(func() {
				if p.cur != nil && p.cur.gen == gen {
					p.cur = nil
					p.bar.Send(Msg{"type": "render", "items": []Msg{}}) // nothing of the banner stays drawn without the bar
					// Another plugin holds the bar, or it is too soon: a toast instead. Not for the offer to carry
					// on, which is nothing without its buttons: it waits for the bar or isn't shown.
					if b.kind != "handoff" {
						p.toast(oneLine(b), "", 4, false)
					}
					// A call, a code or the offer to carry on is worth the bar once GoobBar allows it again, if it is still there.
					if (b.kind == "call" || b.kind == "code" || b.kind == "handoff") && wait > 0 && wait <= 20*time.Second {
						p.waiting = b
						time.AfterFunc(wait+200*time.Millisecond, func() {
							p.post(func() {
								if p.waiting == b && p.cur == nil {
									p.waiting = nil
									p.show(b, b.pkg)
								}
							})
						})
					}
				}
			})
		}
	}()
}

// oneLine is a banner as a toast: the app, the title and the start of the text.
func oneLine(b *banner) string {
	if b.kind == "handoff" {
		return b.title + " " + b.text
	}
	s := b.app
	if b.title != "" && b.title != b.app {
		s = strings.TrimPrefix(s+": "+b.title, ": ")
	}
	if b.code != "" {
		return s + " · code " + b.code
	}
	if b.text != "" {
		s += " · " + b.text
	}
	if r := []rune(s); len(r) > 90 {
		s = string(r[:89]) + "…"
	}
	return s
}

// againIn reads GoobBar's "again in N s" (the pause it makes a plugin take between two takeovers).
func againIn(err error) time.Duration {
	var n int
	if e, ok := err.(*RemoteError); ok {
		if i := strings.Index(e.Message, "again in "); i >= 0 {
			fmt.Sscanf(e.Message[i:], "again in %d s", &n)
		}
	}
	return time.Duration(n) * time.Second
}

func (p *Plugin) items(b *banner, pkg string) []Msg {
	var items []Msg
	if pkg != "" && p.icons[pkg] != "" {
		items = append(items, Msg{"kind": "image", "id": "icon", "imageId": "icon-" + pkg, "size": 22, "corner": 5})
	} else {
		sym := map[string]string{"call": "phone.fill", "handoff": "iphone.and.arrow.forward", "code": "key.fill"}[b.kind]
		if sym == "" {
			sym = "iphone.gen3"
		}
		items = append(items, Msg{"kind": "symbol", "id": "icon", "name": sym, "size": 16})
	}
	head := b.title
	if head == "" {
		head = b.app
	}
	runs := []Msg{{"text": head, "weight": "semibold"}}
	if b.text != "" {
		runs = append(runs, Msg{"text": "  " + b.text, "weight": "regular", "alpha": 0.75})
	}
	text := Msg{"kind": "text", "id": "text", "width": "flex", "runs": runs, "size": 14, "transition": "fade"}
	if b.kind != "handoff" {
		text["gestures"] = []string{"tap"} // opens it on the phone
	}
	items = append(items, text)
	pill := func(id, title string) Msg {
		return Msg{"kind": "button", "id": id, "title": title, "style": "pill", "width": "fit"}
	}
	switch b.kind {
	case "code":
		title := "Copy Code"
		if b.code != "" {
			title = "Copy " + b.code
		}
		items = append(items, pill("code", title))
	case "handoff":
		items = append(items, pill("take", "Play Here"), pill("notnow", "Not Now"))
		return items
	}
	if b.reply && p.set.quickReply && p.grants["ask"] {
		items = append(items, Msg{"kind": "button", "id": "reply", "symbol": "arrowshape.turn.up.left.fill", "width": 44})
	}
	for i, a := range b.actions {
		if i == 3 {
			break // room for three at most beside the text
		}
		items = append(items, pill(fmt.Sprintf("act-%d", a.i), a.title))
	}
	if b.kind != "call" {
		// GoobBar draws its own ✕ (it only closes the banner); this one clears the notification on the phone.
		items = append(items, pill("dismiss", "Clear"))
	}
	return items
}

func (p *Plugin) release() {
	if p.cur != nil {
		p.log("giving the bar back")
	}
	p.cur = nil
	p.bar.Send(Msg{"type": "release"})
}

func (p *Plugin) toast(text, symbol string, seconds float64, force bool) {
	if !p.grants["toast"] || (!force && time.Since(p.toastAt) < 300*time.Millisecond) {
		return
	}
	p.toastAt = time.Now()
	m := Msg{"type": "toast", "text": text, "seconds": seconds}
	if symbol != "" {
		m["symbol"] = symbol
	}
	bar := p.bar
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		bar.Request(ctx, m)
	}()
}

// ask GoobLink to do something; a refusal is shown as a toast.
func (p *Plugin) tell(m Msg, done string) {
	feed := p.feed
	if feed == nil {
		p.toast("GoobLink isn't running", "", 3, true)
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_, err := feed.Request(ctx, m)
		p.post(func() {
			if err != nil {
				p.toast(err.Error(), "exclamationmark.triangle", 4, true)
			} else if done != "" {
				p.toast(done, "checkmark", 2, true)
			}
		})
	}()
}

func (p *Plugin) fromBar(m Msg) {
	switch str(m, "type") {
	case "settings":
		v, _ := m["values"].(map[string]any)
		s := defaults()
		get := func(k string, d bool) bool {
			if b, ok := v[k].(bool); ok {
				return b
			}
			return d
		}
		s.notifs, s.calls, s.transfers = get("notifs", true), get("calls", true), get("transfers", true)
		s.handoff, s.quickReply = get("handoff", true), get("quickReply", true)
		fmt.Sscan(str(v, "seconds"), &s.seconds)
		if s.seconds < 1 {
			s.seconds = 8
		}
		p.set = s
	case "grants":
		g := map[string]bool{}
		list, _ := m["grants"].([]any)
		for _, x := range list {
			if s, ok := x.(string); ok {
				g[s] = true
			}
		}
		p.grants = g
	case "takeoverEnded":
		p.log("the bar was given back: " + str(m, "reason"))
		if p.cur != nil && p.cur.kind == "call" && str(m, "reason") == "timeout" {
			p.show(p.cur, p.cur.pkg) // still ringing: keep the bar
			return
		}
		p.cur = nil
	case "gesture":
		if str(m, "item") == "text" && str(m, "kind") == "tap" && p.cur != nil {
			p.tell(Msg{"type": "bar.open", "key": p.cur.key}, "Opened on the phone")
			p.release()
		}
	case "press":
		b := p.cur
		if b == nil {
			return
		}
		item := str(m, "item")
		switch {
		case item == "dismiss":
			p.tell(Msg{"type": "bar.dismiss", "key": b.key}, "")
			p.release()
		case item == "code":
			p.tell(Msg{"type": "bar.copyCode", "key": b.key}, "Copied")
			p.release()
		case item == "take":
			if b.live {
				p.tell(Msg{"type": "bar.takeHere"}, "")
			} else {
				p.tell(Msg{"type": "bar.takeLeft"}, "")
			}
			p.release()
		case item == "notnow":
			p.tell(Msg{"type": "bar.notNow"}, "")
			p.release()
		case item == "reply":
			p.askReply(b)
		case strings.HasPrefix(item, "act-"):
			var i int
			fmt.Sscan(strings.TrimPrefix(item, "act-"), &i)
			p.tell(Msg{"type": "bar.act", "key": b.key, "i": i}, "")
			if b.kind != "call" {
				p.release()
			}
		}
	}
}

// askReply asks GoobBar for a line of text and sends it. The reply is typed on the Touch Bar itself, in GoobBar's
// own line (the press on Reply is the touch GoobBar wants before it takes the keyboard: the ask names that button
// in "after", and GoobBar goes straight to typing only right after a press on that very item); the keystrokes
// never come here.
func (p *Plugin) askReply(b *banner) {
	bar := p.bar
	prompt := "Reply to " + b.app
	if b.title != "" {
		prompt = "Reply to " + b.title
	}
	p.release()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
		defer cancel()
		r, err := bar.Request(ctx, Msg{"type": "ask", "prompt": prompt, "placeholder": "Message", "seconds": 120, "after": "reply"})
		if err != nil {
			return // cancelled, timed out, or another plugin is asking
		}
		text := str(r, "text")
		if strings.TrimSpace(text) == "" {
			return
		}
		p.post(func() { p.tell(Msg{"type": "bar.reply", "key": b.key, "text": text}, "Sent") })
	}()
}

// Icon checks a PNG the way GoobBar will (a base64 PNG, at most 512 KB).
func Icon(b64 string) bool {
	data, err := base64.StdEncoding.DecodeString(b64)
	return err == nil && len(data) <= 512<<10 && len(data) > 8 && string(data[1:4]) == "PNG"
}
