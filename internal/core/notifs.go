package core

import (
	"strconv"
	"strings"
	"time"

	"gooblink/internal/heur"
	"gooblink/internal/proto"
)

// Notifications from the phone: the list the panel shows, banners on the computer, and what the person does with
// them (dismiss, reply, a button, open on the phone).

const maxNotifs = 200

func (c *Core) gotNotif(m proto.Msg) {
	p := c.cfg.Prefs
	key, pkg := m.Str("key"), m.Str("pkg")
	if !p.Bool("mirrorNotifs") || key == "" || pkg == "" || contains(p.Strings("blocked"), pkg) {
		return
	}
	call := m.Bool("call", false)
	old := m.Bool("old", false)
	c.mu.Lock()
	firstCall := false
	if call && !old && !c.callKeys[key] {
		c.callKeys[key] = true
		firstCall = len(c.callKeys) == 1 && !c.callOn
	}
	c.mu.Unlock()
	if firstCall {
		c.callStarted()
	}
	if call && !p.Bool("callAlerts") {
		return
	}
	n := Notif{Key: key, Pkg: pkg, App: orDefault(m.Str("app"), pkg), Title: m.Str("title"), Text: m.Str("text"),
		Time: m.Int("time", time.Now().UnixMilli()), Hash: m.Int("h", 0), Call: call, Live: m.Bool("live", false),
		Progress: int(m.Int("progress", -1))}
	reply := int(m.Int("reply", -1))
	n.CanReply = reply >= 0
	for _, a := range m.List("actions") {
		if a.Str("title") != "" && int(a.Int("i", -1)) != reply {
			n.Actions = append(n.Actions, Action{Index: int(a.Int("i", 0)), Title: a.Str("title")})
		}
	}
	if sub := m.Str("sub"); sub != "" && n.Title != "" {
		n.Title += " · " + sub
	}
	c.mu.Lock()
	replaced := false
	for i := range c.s.Notifs {
		if c.s.Notifs[i].Key == key {
			c.s.Notifs[i] = n
			replaced = true
		}
	}
	if !replaced {
		c.s.Notifs = append([]Notif{n}, c.s.Notifs...)
		if len(c.s.Notifs) > maxNotifs {
			c.s.Notifs = c.s.Notifs[:maxNotifs]
		}
	}
	shown, had := c.delivered[key]
	_, haveIcon := c.icons[pkg]
	c.mu.Unlock()
	if !haveIcon {
		c.needIcon(pkg)
	}
	// A banner only for news: not for what was already there on connecting, not again for the same content, and
	// for an ongoing one (a download, a timer) only when it first appears, without a sound; its updates change
	// its line in the list (as the Swift app).
	if old || (had && shown == n.Hash) || (n.Live && had) {
		return
	}
	c.mu.Lock()
	c.delivered[key] = n.Hash
	dnd := c.s.DND
	c.mu.Unlock()
	quiet := (p.Bool("quietWhenPhoneDND") && dnd && !call) || n.Live
	post := func() { c.postNotif(n, !quiet && p.Bool("notifSound")) }
	// The same message may already be on screen from the app on this computer (the same chat app on both).
	if p.Bool("skipMacCopies") && !call && c.cfg.Banners != nil && c.cfg.Banners.Allowed() {
		go func() {
			time.Sleep(1200 * time.Millisecond)
			for _, b := range c.cfg.Banners.Current() {
				if heur.SameNotification(b, n.App, n.Title, n.Text) {
					c.cfg.Log("a phone notification is already shown by an app here")
					return
				}
			}
			post()
		}()
		return
	}
	go post()
}

// copyCodeHidden is the code button's title when notification content is hidden.
const copyCodeHidden = "Copy Code"

// The notification's id on this computer: "phone." and the phone's key.
func noticeID(key string) string { return "phone." + key }

func (c *Core) postNotif(n Notif, sound bool) {
	p := c.cfg.Prefs
	note := Notice{ID: noticeID(n.Key), Title: orDefault(n.Title, n.App), Subtitle: n.App, Body: n.Text, Sound: sound, Reply: n.CanReply}
	if n.Title == "" {
		note.Subtitle = ""
	}
	if p.Bool("hideContent") {
		note.Title, note.Subtitle, note.Body = n.App, "", "New notification"
	}
	for _, a := range n.Actions {
		note.Actions = append(note.Actions, a.Title)
	}
	if code := heur.OneTimeCode(n.Title + " " + n.Text); code != "" && p.Bool("showCodes") {
		if p.Bool("hideContent") {
			note.Actions = append(note.Actions, copyCodeHidden) // the code isn't shown, only copied
		} else {
			note.Actions = append(note.Actions, "Copy "+code)
		}
	}
	if path := c.iconPath(n.Pkg); fileHasData(path) {
		note.Icon = path
	}
	if err := c.cfg.Notifier.Post(note); err != nil {
		c.cfg.Log("couldn't show a notification: " + err.Error())
	}
	if c.cfg.Announce != nil {
		a := Announcement{Key: n.Key, Pkg: n.Pkg, App: n.App, Title: n.Title, Text: n.Text, Call: n.Call, CanReply: n.CanReply,
			Actions: n.Actions, Icon: note.Icon}
		if code := heur.OneTimeCode(n.Title + " " + n.Text); code != "" && p.Bool("showCodes") {
			a.HasCode, a.Code = true, code
		}
		if p.Bool("hideContent") {
			a.Title, a.Text, a.Code, a.Hidden = "", "", "", true // the app's name only; a code can still be copied
		}
		c.cfg.Announce(a)
	}
}

// Announcement is a banner for another display (GoobLink's GoobBar plugin), with the privacy settings applied.
type Announcement struct {
	Key      string   `json:"key"`
	Pkg      string   `json:"pkg"`
	App      string   `json:"app"`
	Title    string   `json:"title"`
	Text     string   `json:"text"`
	Hidden   bool     `json:"hidden,omitempty"` // content hidden (Settings › Notifications): only the app is named
	Call     bool     `json:"call,omitempty"`
	CanReply bool     `json:"canReply,omitempty"`
	Actions  []Action `json:"actions,omitempty"`
	HasCode  bool     `json:"hasCode,omitempty"` // a login code, copied with CopyCode
	Code     string   `json:"code,omitempty"`    // the code itself, unless content is hidden
	Icon     string   `json:"-"`                 // the app's icon file (PNG)
	Gone     bool     `json:"gone,omitempty"`    // taken down on the phone
}

// CopyCode puts a notification's login code on this computer's clipboard.
func (c *Core) CopyCode(key string) bool {
	c.mu.Lock()
	code := ""
	for _, n := range c.s.Notifs {
		if n.Key == key {
			code = heur.OneTimeCode(n.Title + " " + n.Text)
		}
	}
	c.mu.Unlock()
	if code == "" {
		return false
	}
	c.setClipboard(code)
	return true
}

func (c *Core) notifGone(key string) {
	c.mu.Lock()
	c.s.Notifs = removeNotif(c.s.Notifs, key)
	delete(c.delivered, key)
	draft, hadDraft := c.drafts[key]
	delete(c.drafts, key)
	callEnded := false
	if c.callKeys[key] {
		delete(c.callKeys, key)
		callEnded = len(c.callKeys) == 0
	}
	c.mu.Unlock()
	if hadDraft {
		// The conversation went away with an unsent reply on it: hand the text back rather than lose it.
		c.setClipboard(draft)
		c.Say("Your unsent reply is on the clipboard")
	}
	if c.cfg.Prefs.Bool("syncDismiss") {
		c.cfg.Notifier.Remove(noticeID(key))
	}
	if c.cfg.Announce != nil {
		c.cfg.Announce(Announcement{Key: key, Gone: true})
	}
	if callEnded {
		c.callMaybeOver()
	}
}

func (c *Core) notifSync(keys []string) {
	have := map[string]bool{}
	for _, k := range keys {
		have[k] = true
	}
	var gone []string
	c.mu.Lock()
	for _, n := range c.s.Notifs {
		if !have[n.Key] {
			gone = append(gone, n.Key)
		}
	}
	for k := range c.callKeys {
		if !have[k] {
			gone = append(gone, k)
		}
	}
	c.mu.Unlock()
	for _, k := range gone {
		c.notifGone(k)
	}
}

func removeNotif(list []Notif, key string) []Notif {
	out := list[:0]
	for _, n := range list {
		if n.Key != key {
			out = append(out, n)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// ---- what the person does ----

// Dismiss removes a notification on the phone (and here).
func (c *Core) Dismiss(key string) {
	c.send(proto.M("notif_dismiss", "key", key))
	c.mu.Lock()
	c.s.Notifs = removeNotif(c.s.Notifs, key)
	c.mu.Unlock()
	c.cfg.Notifier.Remove(noticeID(key))
	c.changed()
}

// Reply answers a notification with text, through the phone app's own reply.
// It reports false when the phone is out of reach: the reply is then kept as a draft on the notification
// (the panel opens its reply field with the text in it) and the computer says it wasn't sent. Nothing typed
// is ever dropped silently.
func (c *Core) Reply(key, text string) bool {
	if strings.TrimSpace(text) == "" {
		return true
	}
	if c.link.TrySend(proto.M("notif_reply", "key", key, "text", text)) {
		c.mu.Lock()
		delete(c.drafts, key)
		c.mu.Unlock()
		c.changed()
		return true
	}
	c.mu.Lock()
	c.drafts[key] = text
	name := orDefault(c.s.PhoneName, "The phone")
	c.mu.Unlock()
	c.changed()
	c.Say("Reply not sent: " + name + " is out of reach")
	if c.cfg.Notifier != nil {
		go c.cfg.Notifier.Post(Notice{ID: "local.unsent." + key, Title: "Reply not sent",
			Body: name + " is out of reach. Your reply is kept in GoobLink's panel; send it again when the phone is back."})
	}
	return false
}

// Act presses one of a notification's buttons.
func (c *Core) Act(key string, index int) { c.send(proto.M("notif_action", "key", key, "i", index)) }

// OpenOnPhone opens the notification on the phone (its own tap action).
func (c *Core) OpenOnPhone(key string) {
	if c.cfg.Prefs.Bool("clickOpensOnPhone") {
		c.send(proto.M("notif_open", "key", key))
	}
}

// Respond is a response to a banner on the computer: the notifier's action (the button's title as posted, ""
// for a click on the banner itself, "reply" with text). id is the banner's id.
func (c *Core) Respond(id, action, text string) {
	key, ok := strings.CutPrefix(id, "phone.")
	if !ok {
		return
	}
	switch {
	case action == "":
		c.OpenOnPhone(key)
	case action == "reply":
		c.Reply(key, text)
	case action == copyCodeHidden:
		c.CopyCode(key)
	case strings.HasPrefix(action, "Copy "):
		if code := strings.TrimPrefix(action, "Copy "); code != "" {
			c.setClipboard(code)
		}
	default:
		c.mu.Lock()
		idx := -1
		for _, n := range c.s.Notifs {
			if n.Key == key {
				for _, a := range n.Actions {
					if a.Title == action {
						idx = a.Index
					}
				}
			}
		}
		c.mu.Unlock()
		if idx < 0 {
			if i, err := strconv.Atoi(action); err == nil {
				idx = i
			}
		}
		if idx >= 0 {
			c.Act(key, idx)
		}
	}
}

// ClearAll dismisses every notification shown on the computer, on the phone too.
func (c *Core) ClearAll() {
	c.mu.Lock()
	keys := []string{}
	for _, n := range c.s.Notifs {
		if !n.Call {
			keys = append(keys, n.Key)
		}
	}
	c.mu.Unlock()
	for _, k := range keys {
		c.Dismiss(k)
	}
}

// ---- calls ----

func (c *Core) callStarted() {
	c.mu.Lock()
	c.callOn = true
	c.mu.Unlock()
	c.cfg.Log("a call on the phone")
	if s := c.cfg.Prefs.Str("callStartShortcut"); strings.TrimSpace(s) != "" {
		go c.cfg.System.RunShortcut(s)
	}
	if c.cfg.Prefs.Bool("pauseForCalls") && c.computerPlaying() {
		c.mu.Lock()
		c.pausedForCall = true
		c.mu.Unlock()
		c.computerCommand("pause", 0)
	}
}

// The dialler swaps its "incoming" notification for an "ongoing" one: the call is over only when none has come
// back for a moment.
func (c *Core) callMaybeOver() {
	time.AfterFunc(2*time.Second, func() {
		c.mu.Lock()
		if len(c.callKeys) > 0 || !c.callOn {
			c.mu.Unlock()
			return
		}
		c.callOn = false
		resume := c.pausedForCall
		c.pausedForCall = false
		c.mu.Unlock()
		c.cfg.Log("the call is over")
		if s := c.cfg.Prefs.Str("callEndShortcut"); strings.TrimSpace(s) != "" {
			go c.cfg.System.RunShortcut(s)
		}
		if resume {
			c.computerCommand("play", 0)
		}
	})
}

// ---- computer → phone (PROPOSED: see PROTOCOL.md, "Proposed") ----

// NotifyPhone shows a notification on the phone from this computer (the `notify` command), when the switch
// "notifyPhone" is on (off by default: the phone app doesn't take `mnotif` yet). id lets a later call replace or
// remove it; "" makes a new one.
func (c *Core) NotifyPhone(id, title, text string) bool {
	if !c.cfg.Prefs.Bool("notifyPhone") || !c.ready() || strings.TrimSpace(title+text) == "" {
		return false
	}
	if id == "" {
		id = strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	c.send(proto.M("mnotif", "id", "computer."+id, "app", "GoobLink", "title", title, "text", text, "time", time.Now().UnixMilli()))
	return true
}

// UnnotifyPhone removes a notification NotifyPhone showed.
func (c *Core) UnnotifyPhone(id string) {
	if c.cfg.Prefs.Bool("notifyPhone") {
		c.send(proto.M("mnotif_rm", "id", "computer."+id))
	}
}
