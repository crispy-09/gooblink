package main

// The command line and the private control channel (internal/control): a second launch with a command connects
// to the running GoobLink, gives it the command and prints the answer, without starting a second app.
//
//	GoobLink --status [--json]          the link, the phone's battery, Do Not Disturb, what plays, a transfer
//	GoobLink --login [on|off]           start at login (no argument: say whether it does)
//	GoobLink --ring | --phone-dnd on|off | --settings [pane] | notify <title> [text]
//	GoobLink --photo                    a photo from the phone's camera: prints the JPEG's path (2 minutes at most)
//	GoobLink --dial <number>            the phone calls the number (off unless Settings › General allows it)
//	GoobLink --cancel-transfer [id]     cancels the files crossing (all of them, or the one --status --json names)

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"gooblink/internal/control"
	"gooblink/internal/core"
	"gooblink/internal/files"
)

func isCommand(a string) bool {
	switch a {
	case "notify", "--ring", "--phone-dnd", "--settings", "--status", "--login", "--photo", "--dial", "--move", "--cancel-transfer":
		return true
	}
	return false
}

// request turns command-line arguments into a request, or says what is wrong with them.
func request(args []string) (control.Msg, error) {
	arg := func(i int) string {
		if i < len(args) {
			return args[i]
		}
		return ""
	}
	onOff := func(s string) (bool, error) {
		switch s {
		case "on":
			return true, nil
		case "off":
			return false, nil
		}
		return false, fmt.Errorf("%s takes on or off", args[0])
	}
	switch args[0] {
	case "--status":
		return control.Msg{"type": "status"}, nil
	case "--login":
		if arg(1) == "" {
			return control.Msg{"type": "login"}, nil
		}
		on, err := onOff(arg(1))
		return control.Msg{"type": "login", "on": on}, err
	case "--ring":
		return control.Msg{"type": "ring"}, nil
	case "--move":
		if arg(1) != "here" && arg(1) != "phone" {
			return nil, fmt.Errorf("--move takes here or phone")
		}
		return control.Msg{"type": "move", "to": arg(1)}, nil
	case "--photo":
		return control.Msg{"type": "photo"}, nil
	case "--cancel-transfer":
		m := control.Msg{"type": "cancelTransfer"}
		if id := arg(1); id != "" {
			m["id"] = id
		}
		return m, nil
	case "--dial":
		if strings.TrimSpace(arg(1)) == "" {
			return nil, fmt.Errorf("--dial needs a number")
		}
		return control.Msg{"type": "dial", "number": arg(1)}, nil
	case "--phone-dnd":
		on, err := onOff(arg(1))
		return control.Msg{"type": "phoneDND", "on": on}, err
	case "--settings":
		return control.Msg{"type": "settings", "pane": arg(1)}, nil
	case "notify":
		if strings.TrimSpace(arg(1)) == "" {
			return nil, fmt.Errorf("notify needs a title: notify <title> [text]")
		}
		return control.Msg{"type": "notify", "title": arg(1), "text": strings.Join(args[2:], " ")}, nil
	}
	return nil, fmt.Errorf("unknown command %s", args[0])
}

// runCommand is a launch with a command: it never starts the app. Exit codes: 0 done, 1 not done (the phone out of
// reach, a switch off), 2 a mistake in the command, 3 GoobLink isn't running.
func runCommand(args []string, stdout, stderr io.Writer) int {
	asJSON := false
	var rest []string
	for _, a := range args {
		if a == "--json" {
			asJSON = true
		} else {
			rest = append(rest, a)
		}
	}
	req, err := request(rest)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	c, err := control.Dial(control.Folder(appID), controlChecker(), []string{appID})
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 3
	}
	defer c.Close()
	wait := 10 * time.Second
	switch req["type"] {
	case "photo":
		wait = 125 * time.Second // the person takes the picture on the phone
	case "dial":
		wait = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	r, err := c.Request(ctx, req)
	if err != nil {
		if asJSON && r != nil {
			json.NewEncoder(stdout).Encode(r)
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	delete(r, "re")
	delete(r, "type")
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(r)
		return 0
	}
	if req["type"] == "status" {
		fmt.Fprint(stdout, statusText(r))
	} else if p, _ := r["path"].(string); p != "" {
		fmt.Fprintln(stdout, p)
	} else if s, _ := r["said"].(string); s != "" {
		fmt.Fprintln(stdout, s)
	}
	return 0
}

// ---- the running app's side ----

// status is what --status reports.
type status struct {
	Link          string          `json:"link"` // ready, searching, connecting, pairing, needsRepair, unpaired, off
	Reason        string          `json:"reason,omitempty"`
	Phone         string          `json:"phone,omitempty"`
	Battery       *int            `json:"battery,omitempty"`
	Charging      bool            `json:"charging,omitempty"`
	DND           bool            `json:"dnd,omitempty"`
	Signal        *int            `json:"signal,omitempty"` // dBm, smoothed
	Notifications int             `json:"notifications"`
	PhonePlaying  *playing        `json:"phonePlaying,omitempty"`
	HerePlaying   *playing        `json:"herePlaying,omitempty"`
	Transfer      *transferStatus `json:"transfer,omitempty"`
	StartAtLogin  *bool           `json:"startAtLogin,omitempty"`
}

type playing struct {
	Title   string `json:"title"`
	Artist  string `json:"artist,omitempty"`
	App     string `json:"app,omitempty"`
	Playing bool   `json:"playing"`
}

type transferStatus struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Sending  bool    `json:"sending"`
	Fraction float64 `json:"fraction"`
	Text     string  `json:"text"` // as the window says it: "Sending a.zip (2 of 3) · 120 MB of 1.4 GB · about 3 min left"
}

func statusOf(s core.Snapshot, login *bool) status {
	st := status{Link: string(s.Link.Phase), Reason: s.Link.Reason, Phone: s.PhoneName, Charging: s.Charging, DND: s.DND,
		Signal: s.Signal, Notifications: len(s.Notifs), StartAtLogin: login}
	if s.Battery >= 0 && s.Link.Phase == "ready" {
		b := s.Battery
		st.Battery = &b
	}
	if m := s.PhoneMedia; m != nil && m.Title != "" {
		st.PhonePlaying = &playing{Title: m.Title, Artist: m.Artist, App: m.App, Playing: m.Playing}
	}
	if m := s.Computer; m != nil && m.Title != "" {
		st.HerePlaying = &playing{Title: m.Title, Artist: m.Artist, App: m.App, Playing: m.Playing}
	}
	if t := s.Transfer; t != nil {
		label, detail := files.Words(*t, false)
		if detail != "" {
			label += " · " + detail
		}
		st.Transfer = &transferStatus{ID: t.ID, Name: t.Name, Sending: t.Sending, Fraction: t.Fraction, Text: label}
	}
	return st
}

func statusText(r control.Msg) string {
	b, _ := json.Marshal(r)
	var s status
	json.Unmarshal(b, &s)
	var out strings.Builder
	line := func(k, v string) { fmt.Fprintf(&out, "%-14s %s\n", k, v) }
	phone := s.Phone
	if phone == "" {
		phone = "The phone"
	}
	switch s.Link {
	case "ready":
		line("Phone", phone+": connected")
	case "searching":
		line("Phone", phone+": out of reach")
	case "unpaired":
		line("Phone", "not paired")
	case "held":
		line("Phone", "paused: "+s.Reason)
	case "needsRepair":
		line("Phone", phone+": needs pairing again")
	case "off":
		line("Phone", "Bluetooth off"+strings.TrimPrefix(" ("+s.Reason+")", " ()"))
	default:
		line("Phone", phone+": "+s.Link)
	}
	if s.Battery != nil {
		v := fmt.Sprintf("%d%%", *s.Battery)
		if s.Charging {
			v += ", charging"
		}
		line("Battery", v)
	}
	if s.Link == "ready" {
		line("Do Not Disturb", map[bool]string{true: "on", false: "off"}[s.DND])
		line("Notifications", fmt.Sprint(s.Notifications))
	}
	play := func(k string, p *playing) {
		if p == nil {
			return
		}
		v := p.Title
		if p.Artist != "" {
			v += " · " + p.Artist
		}
		if !p.Playing {
			v += " (paused)"
		}
		line(k, v)
	}
	play("Phone plays", s.PhonePlaying)
	play("Here plays", s.HerePlaying)
	if t := s.Transfer; t != nil {
		line("Transfer", fmt.Sprintf("%s, %d%%", t.Text, int(t.Fraction*100)))
	}
	if s.StartAtLogin != nil {
		line("Start at login", map[bool]string{true: "on", false: "off"}[*s.StartAtLogin])
	}
	return out.String()
}

// controlHandler answers the channel's requests in the running app.
type controlHandler struct {
	svc      *Link
	settings *Settings
	main     *application.WebviewWindow
	bar      *barFeed
}

func (h *controlHandler) handle(m control.Msg, sub func([]string)) (control.Msg, error) {
	typ, _ := m["type"].(string)
	str := func(k string) string { s, _ := m[k].(string); return s }
	boolean := func(k string) (bool, bool) { b, ok := m[k].(bool); return b, ok }
	if typ == "settings" {
		showMain(h.main)
		if p := str("pane"); p != "" {
			h.main.EmitEvent("navigate", p)
		}
		return nil, nil
	}
	if typ == "login" {
		return h.login(m)
	}
	if h.bar == nil && (typ == "subscribe" || strings.HasPrefix(typ, "bar.")) {
		// No bar feed on this system (barFeedOn): nothing of the phone's notifications is served here.
		return nil, control.Errf("denied", "The Touch Bar feed exists only on macOS")
	}
	c := h.svc.core
	if c == nil {
		return nil, control.Errf("busy", "GoobLink is still starting")
	}
	ready := c.Link().Ready()
	outOfReach := control.Errf("notFound", "The phone is out of reach")
	switch typ {
	case "status":
		var login *bool
		if on, err := h.settings.LaunchAtLogin(); err == nil {
			login = &on
		}
		b, _ := json.Marshal(statusOf(c.Snapshot(), login))
		var out control.Msg
		json.Unmarshal(b, &out)
		return out, nil
	case "move":
		if !ready {
			return nil, outOfReach
		}
		switch to, _ := m["to"].(string); to {
		case "here":
			go c.MoveToComputer()
			return control.Msg{"said": "Moving the phone's music here"}, nil
		case "phone":
			go c.MoveToPhone()
			return control.Msg{"said": "Moving this computer's music to the phone"}, nil
		}
		return nil, control.Errf("invalid", "to must be here or phone")
	case "ring":
		if !ready {
			return nil, outOfReach
		}
		c.Ring(true)
		return control.Msg{"said": "Ringing the phone"}, nil
	case "phoneDND":
		on, ok := boolean("on")
		if !ok {
			return nil, control.Errf("invalid", "on must be true or false")
		}
		if !ready {
			return nil, outOfReach
		}
		c.SetPhoneDND(on)
		return control.Msg{"said": "Do Not Disturb on the phone " + map[bool]string{true: "on", false: "off"}[on]}, nil
	case "photo":
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		path, err := c.TakePhoto(ctx)
		if err != nil {
			return nil, control.Errf("notFound", "%s", err.Error())
		}
		return control.Msg{"path": path}, nil
	case "dial":
		if err := c.Dial(str("number")); err != nil {
			code := "notFound"
			if err == core.ErrDialOff {
				code = "denied"
			}
			return nil, control.Errf(code, "%s", err.Error())
		}
		return control.Msg{"said": "The phone is calling"}, nil
	case "cancelTransfer":
		if !c.CancelTransfer(str("id")) {
			return nil, control.Errf("notFound", "No transfer to cancel")
		}
		return control.Msg{"said": "Cancelled"}, nil
	case "notify":
		if str("title") == "" {
			return nil, control.Errf("invalid", "A notification needs a title")
		}
		if !c.NotifyPhone("", str("title"), str("text")) {
			return nil, control.Errf("denied", "Not sent: notifications to the phone are off (Settings › Notifications), or the phone is out of reach")
		}
		return control.Msg{"said": "Sent to the phone"}, nil
	}
	if h.bar != nil {
		if r, err, ok := h.bar.handle(typ, m, sub); ok {
			return r, err
		}
	}
	return nil, control.Errf("unsupported", "Unknown request %q", typ)
}

func (h *controlHandler) login(m control.Msg) (control.Msg, error) {
	if os.Getenv("GOOBLINK_SIM") == "1" {
		// The simulator never registers itself with the system.
		return nil, control.Errf("unsupported", "Not in the simulator")
	}
	if on, ok := m["on"].(bool); ok {
		if err := h.settings.SetLaunchAtLogin(on); err != nil {
			return nil, control.Errf("internal", "%v", err)
		}
		return control.Msg{"startAtLogin": on, "said": "Start at login " + map[bool]string{true: "on", false: "off"}[on]}, nil
	}
	on, err := h.settings.LaunchAtLogin()
	if err != nil {
		return nil, control.Errf("internal", "%v", err)
	}
	return control.Msg{"startAtLogin": on, "said": "Start at login is " + map[bool]string{true: "on", false: "off"}[on]}, nil
}
