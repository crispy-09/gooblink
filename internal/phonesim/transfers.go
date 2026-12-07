package phonesim

import (
	"bufio"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"gooblink/internal/proto"
)

// Transfers, as the phone app does them (Transfers in Continuity.kt): the computer always listens, the phone
// connects (over Wi-Fi to one of the computer's addresses, or over a Bluetooth data channel it opens and asks the
// computer to connect to), says "GET <id>" or "PUT <id>", and the file follows in sealed pieces.

const (
	chunk          = 64 * 1024
	btChunk        = 16 * 1024
	bluetoothLimit = 1536 * 1024
	simPSM         = 0x0081
)

type outgoing struct {
	name  string
	data  []byte
	tag   string
	batch string
	n, of int
	going bool // file_go came: a connection is being made or used
}

// xfer is a file crossing, either way, as far as cancelling goes (Transfers.cancel in Continuity.kt).
type xfer struct {
	batch      string
	c          io.Closer
	cancelled  bool
	byComputer bool
	committed  bool // receiving: whole and kept (past cancelling); sending: the last piece handed over
	late       bool // sending: cancelled after the last piece went; the computer's answer decides
	sending    bool
	gone       chan struct{}
}

// cancelGrace: a connection that broke may be the other side's cancel, whose file_cancel comes over Bluetooth.
var cancelGrace = 3 * time.Second

func newFileID() string {
	return strings.ToUpper(fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", proto.Random(4), proto.Random(2), proto.Random(2), proto.Random(2), proto.Random(6)))
}

// ShareFile shares a file from the phone to the computer ("Send File to Mac"); tag is "" for a file, "clip" for
// a copied picture, or the id of a photo the computer asked for. It returns the transfer's id.
func (p *Phone) ShareFile(name string, data []byte, tag string) string {
	return p.ShareFileSaying(name, data, tag, int64(len(data)))
}

// ShareFileSaying shares a file but announces size for it (-1: unknown), as an app that misreports a file's size
// (or a phone that lies) would.
func (p *Phone) ShareFileSaying(name string, data []byte, tag string, size int64) string {
	id := newFileID()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.offerLocked(id, &outgoing{name: name, data: data, tag: tag}, size)
	return id
}

// SharedFile is one of several files shared at once.
type SharedFile struct {
	Name string
	Data []byte
}

// ShareFiles shares several files at once (the share sheet with several picked): one batch, announced with batch,
// n and of. It returns the batch's id and the files' ids.
func (p *Phone) ShareFiles(list []SharedFile) (string, []string) {
	batch := newFileID()
	p.mu.Lock()
	defer p.mu.Unlock()
	var ids []string
	for i, f := range list {
		id := newFileID()
		p.offerLocked(id, &outgoing{name: f.Name, data: f.Data, batch: batch, n: i + 1, of: len(list)}, int64(len(f.Data)))
		ids = append(ids, id)
	}
	return batch, ids
}

func (p *Phone) offerLocked(id string, o *outgoing, size int64) {
	p.outgoing[id] = o
	m := proto.M("file_req", "id", id, "name", o.name, "size", size, "mime", "application/octet-stream")
	if o.tag != "" {
		m["tag"] = o.tag
	}
	if o.batch != "" {
		m["batch"], m["n"], m["of"] = o.batch, o.n, o.of
	}
	p.sendMsg(m)
}

// HoldOffers makes the phone take the computer's file_offer and file_go without acting on them (as while it is
// busy); off acts on those held.
func (p *Phone) HoldOffers(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.holdOffers = on
	if !on {
		for _, m := range p.held {
			p.offered(m)
		}
		p.held = nil
	}
}

// offered handles file_offer and file_go. Called with p.mu held.
func (p *Phone) offered(m proto.Msg) {
	if p.holdOffers {
		p.held = append(p.held, m)
		return
	}
	if m.T() == "file_go" {
		p.goFile(m)
	} else {
		go p.receive(m)
	}
}

// IgnoreCancel makes the phone behave as an app from before file_cancel: it neither sends nor heeds one.
func (p *Phone) IgnoreCancel(on bool) { p.mu.Lock(); p.ignoreCancel = on; p.mu.Unlock() }

// StallFiles makes every data connection (Wi-Fi or Bluetooth) stop moving after n bytes, without closing, so a
// test can cancel a file midway; 0 undoes it.
func (p *Phone) StallFiles(n int) { p.mu.Lock(); p.stallFiles = n; p.mu.Unlock() }

// Cancel cancels a transfer from the phone, as the notification's Cancel does: id is a file's or a batch's, and the
// whole batch goes. Files still waiting to be fetched are dropped, those crossing are cut off (a file arriving is
// thrown away), and the computer is told. It reports whether anything was cancelled; a file already handed over
// entirely, or already whole here, is past cancelling.
func (p *Phone) Cancel(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	batch := id
	if x := p.xfers[id]; x != nil && x.batch != "" {
		batch = x.batch
	} else if o := p.outgoing[id]; o != nil && o.batch != "" {
		batch = o.batch
	}
	first := ""
	hit := false
	for fid, x := range p.xfers {
		if (fid != id && x.batch != batch) || x.cancelled || x.late {
			continue
		}
		switch {
		case !x.committed:
			p.cancelLocked(fid, x, false)
			first, hit = fid, true
		case x.sending:
			x.late = true // all of it went: the computer's ack decides
			first, hit = fid, true
		}
	}
	for fid, o := range p.outgoing {
		if (fid == id || (o.batch != "" && o.batch == batch)) && !o.going {
			delete(p.outgoing, fid)
			go func() { p.files <- FileResult{ID: fid, Name: o.name, Sent: true, Cancelled: true, Err: "cancelled"} }()
			first, hit = fid, true
		}
	}
	if !hit {
		return false
	}
	p.goneBatches[batch] = true
	if !p.ignoreCancel {
		m := proto.M("file_cancel", "id", first)
		if batch != first && batch != "" {
			m["batch"] = batch
		}
		p.sendMsg(m)
	}
	return true
}

// cancelled: the computer's file_cancel. Called with p.mu held.
func (p *Phone) cancelled(m proto.Msg) {
	if p.ignoreCancel {
		return
	}
	id, batch := m.Str("id"), m.Str("batch")
	if batch != "" {
		p.goneBatches[batch] = true
	}
	for fid, x := range p.xfers {
		if (fid == id || (batch != "" && x.batch == batch)) && !x.cancelled && !(x.committed && x.c == nil) {
			p.cancelLocked(fid, x, true)
		}
	}
	for fid, o := range p.outgoing {
		if (fid == id || (batch != "" && o.batch == batch)) && !o.going {
			delete(p.outgoing, fid)
			go func() {
				p.files <- FileResult{ID: fid, Name: o.name, Sent: true, Cancelled: true, ByComputer: true, Err: "cancelled"}
			}()
		}
	}
}

func (p *Phone) cancelLocked(id string, x *xfer, byComputer bool) {
	x.cancelled, x.byComputer = true, byComputer
	close(x.gone)
	if x.c != nil {
		x.c.Close()
	}
}

// track notes a file starting to cross; nil when its batch was cancelled already.
func (p *Phone) track(id, batch string) *xfer {
	p.mu.Lock()
	defer p.mu.Unlock()
	if batch != "" && p.goneBatches[batch] {
		return nil
	}
	x := &xfer{batch: batch, gone: make(chan struct{})}
	p.xfers[id] = x
	return x
}

// attach gives a file its connection, or closes it when the file was cancelled while it was being made.
func (p *Phone) attach(x *xfer, c io.Closer) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if x.cancelled {
		c.Close()
		return false
	}
	x.c = c
	return true
}

// settle is how a file's crossing ends: cancelled (waiting a little, after a broken connection, for the
// computer's word), or not.
func (p *Phone) settle(id string, x *xfer, broke bool) (cancelled, byComputer bool) {
	p.mu.Lock()
	c := x.cancelled
	p.mu.Unlock()
	if broke && !c {
		select {
		case <-x.gone:
		case <-time.After(cancelGrace):
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.xfers, id)
	return x.cancelled, x.byComputer
}

// commit marks a file past cancelling, unless it was cancelled first (false).
func (p *Phone) commit(x *xfer) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if x.cancelled {
		return false
	}
	x.committed = true
	return true
}

// FileResults delivers each transfer as it finishes, either way.
func (p *Phone) FileResults() <-chan FileResult { return p.files }

func (p *Phone) refused(m proto.Msg) {
	id := m.Str("id")
	if o := p.outgoing[id]; o != nil {
		delete(p.outgoing, id)
		go func() { p.files <- FileResult{ID: id, Name: o.name, Sent: true, Err: "refused: " + m.Str("why")} }()
	}
}

type conn struct {
	io.ReadWriteCloser
	via string
}

func (p *Phone) connect(m proto.Msg, id string, size int64) *conn {
	if m.Str("via") == "bluetooth" && m.Bool("only", false) {
		return p.overBluetooth(id)
	}
	if m.Str("via") == "bluetooth" && size <= bluetoothLimit {
		if c := p.overBluetooth(id); c != nil {
			return c
		}
	}
	c := overWifi(m)
	p.mu.Lock()
	stall := p.stallFiles
	p.mu.Unlock()
	if c != nil && stall > 0 {
		c.ReadWriteCloser = &stalling{ReadWriteCloser: c.ReadWriteCloser, left: stall, closed: make(chan struct{})}
	}
	return c
}

func overWifi(m proto.Msg) *conn {
	port := m.Int("port", 0)
	rounds := 1
	if m.Bool("direct", false) {
		rounds = 4
	}
	for r := 0; r < rounds; r++ {
		for _, ip := range m.Strings("ips") {
			c, err := net.DialTimeout("tcp", net.JoinHostPort(ip, strconv.FormatInt(port, 10)), 1500*time.Millisecond)
			if err == nil {
				_ = c.SetDeadline(time.Now().Add(30 * time.Second))
				return &conn{c, "wifi"}
			}
		}
		if r < rounds-1 {
			time.Sleep(time.Second)
		}
	}
	return nil
}

func (p *Phone) overBluetooth(id string) *conn {
	p.mu.Lock()
	p.psm = simPSM
	for len(p.l2cap) > 0 {
		(<-p.l2cap).Close()
	}
	p.sendMsg(proto.M("l2cap", "id", id, "psm", simPSM))
	p.mu.Unlock()
	select {
	case c := <-p.l2cap:
		p.mu.Lock()
		stall := p.stallAt
		if p.stallFiles > 0 {
			stall = p.stallFiles
		}
		p.mu.Unlock()
		if stall > 0 {
			return &conn{&stalling{ReadWriteCloser: c, left: stall, closed: make(chan struct{})}, "bluetooth"}
		}
		return &conn{c, "bluetooth"}
	case <-time.After(9 * time.Second):
		return nil
	}
}

func (p *Phone) say(m proto.Msg) { p.mu.Lock(); p.sendMsg(m); p.mu.Unlock() }

// receive: the computer offers a file (file_offer).
func (p *Phone) receive(m proto.Msg) {
	id, name := m.Str("id"), strings.ReplaceAll(m.Str("name"), "/", "_")
	batch := m.Str("batch")
	p.mu.Lock()
	gone := batch != "" && p.goneBatches[batch] && !p.ignoreCancel
	p.mu.Unlock()
	if gone {
		// A file of a batch cancelled here: the computer is told again, nothing is fetched.
		p.say(proto.M("file_cancel", "id", id, "batch", batch))
		return
	}
	x := p.track(id, batch)
	if x == nil {
		return
	}
	c := p.connect(m, id, m.Int("size", -1))
	if c == nil {
		p.settle(id, x, false)
		p.say(proto.M("net_fail", "id", id))
		return
	}
	if !p.attach(x, c) {
		_, by := p.settle(id, x, false)
		p.files <- FileResult{ID: id, Name: name, Cancelled: true, ByComputer: by, Err: "cancelled", Via: c.via}
		return
	}
	data, err := func() ([]byte, error) {
		defer c.Close()
		key, err := base64.StdEncoding.DecodeString(m.Str("key"))
		if err != nil {
			return nil, err
		}
		s, err := proto.NewSealer(key)
		if err != nil {
			return nil, err
		}
		if _, err := c.Write([]byte("GET " + id + "\n")); err != nil {
			return nil, err
		}
		r := bufio.NewReaderSize(c, chunk+64)
		var out []byte
		for {
			var n uint32
			if err := binary.Read(r, binary.BigEndian, &n); err != nil {
				return nil, errors.New("cut short")
			}
			if n < 16 || n > chunk+64 {
				return nil, errors.New("bad piece")
			}
			sealed := make([]byte, n)
			if _, err := io.ReadFull(r, sealed); err != nil {
				return nil, errors.New("cut short")
			}
			plain, err := s.Open(sealed)
			if err != nil {
				return nil, err
			}
			if len(plain) == 0 {
				if !p.commit(x) {
					return nil, errors.New("cancelled")
				}
				return out, nil
			}
			out = append(out, plain...)
		}
	}()
	if cancelled, by := p.settle(id, x, err != nil); cancelled && err != nil {
		// Nothing kept; the computer hears it as for any file that didn't arrive, which settles a cancel of its
		// own that came after its last piece.
		p.say(proto.M("file_done", "id", id, "ok", false, "err", "cancelled"))
		p.files <- FileResult{ID: id, Name: name, Cancelled: true, ByComputer: by, Err: "cancelled", Via: c.via}
		return
	}
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	p.say(proto.M("file_done", "id", id, "ok", err == nil, "err", msg))
	if m.Str("tag") == "clip" && err == nil {
		p.mu.Lock()
		p.lastFromMac = "\x00image"
		p.mu.Unlock()
	}
	p.files <- FileResult{ID: id, Name: name, Data: data, OK: err == nil, Err: msg, Via: c.via}
}

// goFile: the computer is ready for a file this phone offered (file_go).
func (p *Phone) goFile(m proto.Msg) {
	id := m.Str("id")
	o := p.outgoing[id]
	if o == nil || o.going {
		return
	}
	o.going = true
	x := &xfer{batch: o.batch, gone: make(chan struct{}), sending: true}
	p.xfers[id] = x
	go func() {
		c := p.connect(m, id, int64(len(o.data)))
		if c == nil {
			cancelled, by := p.settle(id, x, false)
			p.mu.Lock()
			o.going = false
			if cancelled {
				delete(p.outgoing, id)
			}
			p.mu.Unlock()
			if cancelled {
				p.files <- FileResult{ID: id, Name: o.name, Sent: true, Cancelled: true, ByComputer: by, Err: "cancelled"}
				return
			}
			p.say(proto.M("net_fail", "id", id))
			return
		}
		if !p.attach(x, c) {
			_, by := p.settle(id, x, false)
			p.mu.Lock()
			delete(p.outgoing, id)
			p.mu.Unlock()
			p.files <- FileResult{ID: id, Name: o.name, Via: c.via, Sent: true, Cancelled: true, ByComputer: by, Err: "cancelled"}
			return
		}
		ok := func() bool {
			defer c.Close()
			key, err := base64.StdEncoding.DecodeString(m.Str("key"))
			if err != nil {
				return false
			}
			s, err := proto.NewSealer(key)
			if err != nil {
				return false
			}
			w := bufio.NewWriterSize(c, chunk+64)
			w.WriteString("PUT " + id + "\n")
			piece := chunk
			if c.via == "bluetooth" {
				piece = btChunk
			}
			for at := 0; ; at += piece {
				end := min(at+piece, len(o.data))
				var plain []byte
				if at < len(o.data) {
					plain = o.data[at:end]
				} else if !p.commit(x) {
					return false // cancelled before the last piece
				}
				sealed := s.Seal(plain)
				binary.Write(w, binary.BigEndian, uint32(len(sealed)))
				w.Write(sealed)
				if err := w.Flush(); err != nil {
					return false
				}
				if len(plain) == 0 {
					break
				}
			}
			var b [1]byte
			_, err = io.ReadFull(c, b[:])
			return err == nil && b[0] == 1
		}()
		cancelled, by := p.settle(id, x, !ok)
		p.mu.Lock()
		delete(p.outgoing, id)
		cancelled = cancelled || x.late
		p.mu.Unlock()
		if cancelled && !ok {
			p.files <- FileResult{ID: id, Name: o.name, Via: c.via, Sent: true, Cancelled: true, ByComputer: by, Err: "cancelled"}
			return
		}
		p.files <- FileResult{ID: id, Name: o.name, OK: ok, Via: c.via, Sent: true}
	}()
}

// stalling is a data channel that stops moving after so many bytes, without closing. Once stalled it notices the
// other end hanging up (as a real connection would fail a write or end a read then).
type stalling struct {
	io.ReadWriteCloser
	mu     sync.Mutex
	left   int
	closed chan struct{}
	once   sync.Once
	watch  sync.Once
}

func (s *stalling) budget(n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n = min(n, s.left)
	s.left -= n
	return n
}

// stalled waits until this end closes or the other end hangs up.
func (s *stalling) stalled() {
	s.watch.Do(func() {
		go func() {
			io.Copy(io.Discard, s.ReadWriteCloser) // what still comes is never looked at: this end is stuck
			s.once.Do(func() { close(s.closed) })
		}()
	})
	<-s.closed
}

func (s *stalling) Read(b []byte) (int, error) {
	if n := s.budget(len(b)); n > 0 {
		return s.ReadWriteCloser.Read(b[:n])
	}
	s.stalled()
	return 0, io.EOF
}

func (s *stalling) Write(b []byte) (int, error) {
	if n := s.budget(len(b)); n > 0 {
		w, err := s.ReadWriteCloser.Write(b[:n])
		if err != nil || w < len(b) {
			s.stalled()
			return w, io.ErrClosedPipe
		}
		return w, nil
	}
	s.stalled()
	return 0, io.ErrClosedPipe
}

func (s *stalling) Close() error {
	s.once.Do(func() { close(s.closed) })
	return s.ReadWriteCloser.Close()
}
