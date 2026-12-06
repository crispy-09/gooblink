package core

import (
	"context"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"

	"gooblink/internal/files"
	"gooblink/internal/proto"
)

// photoAnswer is what a photo request ended with.
type photoAnswer struct {
	path string
	err  error
}

// TakePhoto asks the phone's camera for one photo (photo_req: the phone opens its camera, the person takes the
// picture there, and it comes back as a file tagged with the request). It returns the JPEG's path in a folder of
// this app's own (Photos, under the temporary folder), which the caller may move or delete. For another app on
// this computer: `GoobLink --photo` (GoobMessages' camera button).
func (c *Core) TakePhoto(ctx context.Context) (string, error) {
	if !c.ready() {
		return "", errors.New("The phone is out of reach")
	}
	id := hex.EncodeToString(proto.Random(8))
	ch := make(chan photoAnswer, 1)
	c.mu.Lock()
	if c.photos == nil {
		c.photos = map[string]chan photoAnswer{}
	}
	c.photos[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.photos, id)
		c.mu.Unlock()
		c.tr.PhotoCancelled(id)
	}()
	c.tr.ExpectPhoto(id)
	c.send(proto.M("photo_req", "id", id))
	select {
	case a := <-ch:
		return a.path, a.err
	case <-ctx.Done():
		return "", errors.New("No photo came from the phone in time")
	}
}

func (c *Core) photoEnded(id string, a photoAnswer) bool {
	c.mu.Lock()
	ch := c.photos[id]
	c.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- a:
	default:
	}
	return true
}

// photoArrived keeps a photo asked for: moved out of the transfers' folder (emptied at each start) to Photos.
func (c *Core) photoArrived(r files.Result) {
	if !r.OK {
		c.photoEnded(r.Photo, photoAnswer{err: errors.New(orDefault(r.Note, "The photo didn't arrive"))})
		return
	}
	dir := filepath.Join(c.cfg.Temp, "Photos")
	os.MkdirAll(dir, 0o700)
	dst := filepath.Join(dir, r.Photo+".jpg")
	if err := os.Rename(r.Path, dst); err != nil {
		dst = r.Path
	}
	if !c.photoEnded(r.Photo, photoAnswer{path: dst}) {
		os.Remove(dst) // nobody waits for it any more
	}
}

// validNumber: digits with an optional leading +, as the protocol's dial takes them (spaces and dashes removed).
func validNumber(n string) (string, bool) {
	var b []byte
	for i, r := range n {
		switch {
		case r >= '0' && r <= '9':
			b = append(b, byte(r))
		case r == '+' && len(b) == 0 && i == indexFirstNonSpace(n):
			b = append(b, '+')
		case r == ' ' || r == '-' || r == '(' || r == ')' || r == '.':
		default:
			return "", false
		}
	}
	digits := len(b)
	if len(b) > 0 && b[0] == '+' {
		digits--
	}
	return string(b), digits >= 3 && digits <= 20
}

func indexFirstNonSpace(s string) int {
	for i, r := range s {
		if r != ' ' {
			return i
		}
	}
	return 0
}

// ErrDialOff: starting calls from other apps is switched off (allowDial, Settings › General; off by default).
var ErrDialOff = errors.New("Starting calls from other apps is switched off (Settings › General)")

// Dial asks the phone to call a number (dial {number}), for another app on this computer (`GoobLink --dial`,
// GoobMessages' call button). Off by default behind allowDial; the phone itself shows the dialler.
func (c *Core) Dial(number string) error {
	if !c.cfg.Prefs.Bool("allowDial") {
		return ErrDialOff
	}
	n, ok := validNumber(number)
	if !ok {
		return errors.New("Not a phone number")
	}
	if !c.ready() {
		return errors.New("The phone is out of reach")
	}
	c.cfg.Log("asked the phone to call a number")
	c.send(proto.M("dial", "number", n))
	return nil
}
