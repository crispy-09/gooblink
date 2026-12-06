package core

import (
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"gooblink/internal/proto"
)

// The clipboard both ways, with the legacy app's rules (Features.swift, ClipboardSync):
//   - what a password manager marks as secret, what is copied in a password manager, and copied files stay here;
//   - a copy is sent once it has settled (0.6 s), at most 32000 characters;
//   - a copy made while the phone is away or asleep waits (up to 10 minutes) and goes with its age, so the side
//     with the newer copy keeps its own;
//   - what came from the phone isn't sent back.

const clipMax = 32000

// Apps whose copies are never sent, whatever they mark them as.
var secretApps = []string{
	"com.agilebits.onepassword", "com.1password.1password", "com.bitwarden.desktop", "com.lastpass.LastPass",
	"com.dashlane.dashlanephonefinal", "org.keepassxc.keepassxc", "com.apple.keychainaccess", "com.apple.Passwords",
	"in.sinew.Enpass-Desktop", "com.nordpass.macos.NordPass", "com.proton.pass",
	// Windows and Linux executable names
	"1password", "bitwarden", "keepassxc", "keepass",
}

type clipState struct {
	seq        int64
	fromPhone  string // the last text that came from the phone (not to be sent back)
	sent       string // the last text sent
	waiting    string // a copy made while the phone couldn't take it
	waitingPNG []byte
	copiedAt   time.Time // when the newest local copy was made
	settleSeq  int64
	imgSeq     int64 // the clipboard state a picture last came from the phone in
}

func (c *Core) startClipboard() {
	if c.cfg.Clipboard == nil {
		return
	}
	c.mu.Lock()
	c.clip.seq = c.cfg.Clipboard.Seq()
	c.mu.Unlock()
	go func() {
		t := time.NewTicker(c.cfg.ClipEvery)
		defer t.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-t.C:
				c.pollClipboard()
			}
		}
	}()
}

func (c *Core) pollClipboard() {
	seq := c.cfg.Clipboard.Seq()
	c.mu.Lock()
	if seq == c.clip.seq {
		c.mu.Unlock()
		return
	}
	c.clip.seq = seq
	c.clip.settleSeq = seq
	c.mu.Unlock()
	// Let it settle: some apps write the clipboard several times in a row.
	time.AfterFunc(600*time.Millisecond, func() {
		c.mu.Lock()
		stale := c.clip.settleSeq != seq || c.clip.imgSeq == seq
		c.mu.Unlock()
		if !stale && c.cfg.Clipboard.Seq() == seq {
			c.copied()
		}
	})
}

func (c *Core) copied() {
	if !c.cfg.Prefs.Bool("clipToPhone") {
		return
	}
	cb := c.cfg.Clipboard
	if cb.Concealed() || cb.HasFiles() {
		return
	}
	if front := strings.ToLower(c.cfg.Screen.FrontApp()); front != "" {
		for _, s := range secretApps {
			if strings.ToLower(s) == front {
				return
			}
		}
	}
	text, ok := cb.Text()
	if !ok {
		if c.cfg.Prefs.Bool("clipImages") {
			if png, ok := cb.PNG(); ok {
				c.sendClipImage(png)
			}
		}
		return
	}
	if strings.TrimSpace(text) == "" || len(text) > clipMax*4 || utf8.RuneCountInString(text) > clipMax {
		return
	}
	c.mu.Lock()
	if text == c.clip.fromPhone || text == c.clip.sent {
		c.mu.Unlock()
		return
	}
	c.clip.copiedAt = time.Now()
	if !c.ready() || !c.s.Awake {
		// An asleep phone drops what it is sent: it gets it when it wakes.
		c.clip.waiting = text
		c.mu.Unlock()
		return
	}
	c.clip.sent = text
	c.clip.waiting = ""
	c.mu.Unlock()
	c.send(proto.M("clip", "text", text))
}

// phoneWoke sends a copy that waited for the phone.
func (c *Core) phoneWoke() {
	c.mu.Lock()
	text, at := c.clip.waiting, c.clip.copiedAt
	if text == "" || !c.ready() {
		c.mu.Unlock()
		return
	}
	c.clip.waiting = ""
	age := time.Since(at)
	if age > 10*time.Minute || text == c.clip.fromPhone {
		c.mu.Unlock()
		return
	}
	c.clip.sent = text
	c.mu.Unlock()
	c.send(proto.M("clip", "text", text, "age", max(age.Milliseconds(), 1)))
}

func (c *Core) clipReceived(text string, age time.Duration) {
	if strings.TrimSpace(text) == "" || c.cfg.Clipboard == nil {
		return
	}
	c.mu.Lock()
	// A copy made here after the phone's (it waited for the link) is newer: ours stays.
	if age > 0 && !c.clip.copiedAt.IsZero() && time.Since(c.clip.copiedAt) < age {
		c.mu.Unlock()
		return
	}
	c.clip.fromPhone = text
	c.clip.waiting = ""
	c.mu.Unlock()
	c.setClipboard(text)
}

func (c *Core) setClipboard(text string) {
	if err := c.cfg.Clipboard.SetText(text); err != nil {
		return
	}
	c.mu.Lock()
	c.clip.seq = c.cfg.Clipboard.Seq() // not taken for a copy made here
	c.mu.Unlock()
}

func (c *Core) clipImageReceived(png []byte) {
	if c.cfg.Clipboard.SetPNG(png) == nil {
		c.mu.Lock()
		c.clip.seq = c.cfg.Clipboard.Seq()
		c.clip.imgSeq = c.clip.seq
		c.mu.Unlock()
		c.Say("Copied a picture from the phone")
	}
}

// A copied picture goes as a file tagged "clip": the phone puts it on its clipboard. Bluetooth carries it when
// pictures are set to go that way (they are small).
func (c *Core) sendClipImage(png []byte) {
	if !c.ready() || len(png) > 20<<20 {
		return
	}
	dir := filepath.Join(c.cfg.Temp, "transfers")
	os.MkdirAll(dir, 0o700)
	f, err := os.CreateTemp(dir, "clip-*.png")
	if err != nil {
		return
	}
	f.Write(png)
	f.Close()
	if _, err := c.tr.SendFile(f.Name(), "Clipboard.png", true, true); err != nil {
		os.Remove(f.Name())
	}
}

func fileHasData(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && fi.Size() > 0
}
