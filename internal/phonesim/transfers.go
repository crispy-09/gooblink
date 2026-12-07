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
	name string
	data []byte
	tag  string
}

// ShareFile shares a file from the phone to the computer ("Send File to Mac"); tag is "" for a file, "clip" for
// a copied picture, or the id of a photo the computer asked for. It returns the transfer's id.
func (p *Phone) ShareFile(name string, data []byte, tag string) string {
	return p.ShareFileSaying(name, data, tag, int64(len(data)))
}

// ShareFileSaying shares a file but announces size for it (-1: unknown), as an app that misreports a file's size
// (or a phone that lies) would.
func (p *Phone) ShareFileSaying(name string, data []byte, tag string, size int64) string {
	id := strings.ToUpper(fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", proto.Random(4), proto.Random(2), proto.Random(2), proto.Random(2), proto.Random(6)))
	p.mu.Lock()
	defer p.mu.Unlock()
	p.outgoing[id] = &outgoing{name: name, data: data, tag: tag}
	m := proto.M("file_req", "id", id, "name", name, "size", size, "mime", "application/octet-stream")
	if tag != "" {
		m["tag"] = tag
	}
	p.sendMsg(m)
	return id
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
	return overWifi(m)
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
	c := p.connect(m, id, m.Int("size", -1))
	if c == nil {
		p.say(proto.M("net_fail", "id", id))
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
				return out, nil
			}
			out = append(out, plain...)
		}
	}()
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
	if o == nil {
		return
	}
	go func() {
		c := p.connect(m, id, int64(len(o.data)))
		if c == nil {
			p.say(proto.M("net_fail", "id", id))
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
		p.mu.Lock()
		delete(p.outgoing, id)
		p.mu.Unlock()
		p.files <- FileResult{ID: id, Name: o.name, OK: ok, Via: c.via, Sent: true}
	}()
}

// stalling is a data channel that stops moving after so many bytes, without closing.
type stalling struct {
	io.ReadWriteCloser
	mu     sync.Mutex
	left   int
	closed chan struct{}
	once   sync.Once
}

func (s *stalling) budget(n int) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n = min(n, s.left)
	s.left -= n
	return n
}

func (s *stalling) Read(b []byte) (int, error) {
	if n := s.budget(len(b)); n > 0 {
		return s.ReadWriteCloser.Read(b[:n])
	}
	<-s.closed
	return 0, io.EOF
}

func (s *stalling) Write(b []byte) (int, error) {
	if n := s.budget(len(b)); n > 0 {
		w, err := s.ReadWriteCloser.Write(b[:n])
		if err != nil || w < len(b) {
			<-s.closed
			return w, io.ErrClosedPipe
		}
		return w, nil
	}
	<-s.closed
	return 0, io.ErrClosedPipe
}

func (s *stalling) Close() error {
	s.once.Do(func() { close(s.closed) })
	return s.ReadWriteCloser.Close()
}
