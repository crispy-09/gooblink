// Package control is GoobLink's private local channel: how a second launch on the command line (`GoobLink
// --status`, `notify`, …) and GoobLink's own GoobBar plugin talk to the running app. A Unix stream socket in a
// folder only this user can open, with the same checks on every connection as the media source contract (same
// user; on macOS, the peer's running code signed as a GoobLink identifier the way this program is: by its team, or
// with its own certificate when it has no Team ID), and the same
// framing: one JSON object per line, at most 1 MiB, every message with a `type`, requests with an `id`, replies
// with `re`. The wire is described in docs/control.md.
package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"time"

	ms "goobkit/mediasource"
)

// MaxLine is the longest line either side reads.
const MaxLine = 1 << 20

// maxConns is how many connections the server holds at once; more are closed unread.
const maxConns = 16

// SocketName is the socket's file name in the folder.
const SocketName = "link.sock"

// Msg is one message.
type Msg = map[string]any

// Handler answers one request. It returns the reply's fields (its `type` defaults to "ok") or an error, which goes
// back as {"type":"error","code":…,"message":…}. sub is the connection's subscription switch: a handler for
// "subscribe" calls it.
type Handler func(req Msg, sub func(topics []string)) (Msg, error)

// Error is an error with one of the contract's codes (unsupported, invalid, notFound, denied, busy, internal).
type Error struct{ Code, Message string }

func (e *Error) Error() string { return e.Message }

// Errf makes an *Error.
func Errf(code, format string, a ...any) error {
	return &Error{Code: code, Message: fmt.Sprintf(format, a...)}
}

// Server is the running app's end.
type Server struct {
	ln      *net.UnixListener
	path    string
	checker ms.Checker
	allowed []string
	handle  Handler
	log     func(string)

	mu    sync.Mutex
	conns map[*sconn]bool
}

type sconn struct {
	nc     *net.UnixConn
	out    chan []byte
	topics map[string]bool
	once   sync.Once
	done   chan struct{}
}

// Listen starts the server in folder. A socket file left by a copy that ended is replaced; one that answers is
// someone else's (another copy running) and is left alone. checker nil refuses every connection.
func Listen(folder string, checker ms.Checker, allowed []string, h Handler, log func(string)) (*Server, error) {
	if log == nil {
		log = func(string) {}
	}
	if err := ensureFolder(folder); err != nil {
		return nil, err
	}
	path := filepath.Join(folder, SocketName)
	if c, err := net.DialTimeout("unix", path, 300*time.Millisecond); err == nil {
		c.Close()
		return nil, errors.New("another copy is listening")
	}
	os.Remove(path)
	old := umask(0o077)
	ln, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	umask(old)
	if err != nil {
		return nil, err
	}
	ln.SetUnlinkOnClose(true)
	os.Chmod(path, 0o600)
	s := &Server{ln: ln, path: path, checker: checker, allowed: allowed, handle: h, log: log, conns: map[*sconn]bool{}}
	go s.accept()
	return s, nil
}

// Close stops the server and closes every connection.
func (s *Server) Close() {
	s.ln.Close()
	s.mu.Lock()
	for c := range s.conns {
		c.close()
	}
	s.mu.Unlock()
}

// Publish sends an event to every connection subscribed to topic.
func (s *Server) Publish(topic string, ev Msg) {
	line := encode(ev)
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		if c.topics[topic] {
			select {
			case c.out <- line:
			default: // fell behind: it gets the next one
			}
		}
	}
}

// Subscribers reports whether anyone listens to topic.
func (s *Server) Subscribers(topic string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		if c.topics[topic] {
			return true
		}
	}
	return false
}

func (s *Server) accept() {
	for {
		nc, err := s.ln.AcceptUnix()
		if err != nil {
			return
		}
		s.mu.Lock()
		full := len(s.conns) >= maxConns
		s.mu.Unlock()
		if full {
			nc.Close()
			continue
		}
		go s.serve(nc)
	}
}

func (s *Server) serve(nc *net.UnixConn) {
	if s.checker == nil {
		s.log("control: refused a connection (this build can't check who connects)")
		nc.Close()
		return
	}
	if _, err := s.checker.Check(nc, s.allowed); err != nil {
		s.log("control: refused a connection: " + err.Error())
		nc.Close()
		return
	}
	c := &sconn{nc: nc, out: make(chan []byte, 256), topics: map[string]bool{}, done: make(chan struct{})}
	s.mu.Lock()
	s.conns[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		c.close()
	}()
	go c.writer()
	r := bufio.NewReaderSize(nc, 64<<10)
	for {
		line, err := readLine(r)
		if err != nil {
			return
		}
		var m Msg
		if json.Unmarshal(line, &m) != nil {
			return
		}
		typ, _ := m["type"].(string)
		if typ == "" {
			return
		}
		id, hasID := m["id"]
		if typ == "bye" {
			return
		}
		if !hasID {
			continue // events from a client: none are defined
		}
		sub := func(topics []string) {
			s.mu.Lock()
			c.topics = map[string]bool{}
			for _, t := range topics {
				c.topics[t] = true
			}
			s.mu.Unlock()
		}
		reply, err := s.handle(m, sub)
		var out Msg
		if err != nil {
			code := "internal"
			var e *Error
			if errors.As(err, &e) {
				code = e.Code
			}
			out = Msg{"type": "error", "code": code, "message": err.Error()}
		} else {
			out = Msg{"type": "ok"}
			for k, v := range reply {
				out[k] = v
			}
		}
		out["re"] = id
		select {
		case c.out <- encode(out):
		case <-c.done:
			return
		}
	}
}

func (c *sconn) writer() {
	for {
		select {
		case line := <-c.out:
			c.nc.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if _, err := c.nc.Write(line); err != nil {
				c.close()
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *sconn) close() { c.once.Do(func() { close(c.done); c.nc.Close() }) }

func encode(m Msg) []byte {
	b, err := json.Marshal(m)
	if err != nil {
		b, _ = json.Marshal(Msg{"type": "error", "code": "internal", "message": "unencodable"})
	}
	return append(b, '\n')
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var buf []byte
	for {
		part, isPrefix, err := r.ReadLine()
		if err != nil {
			return nil, err
		}
		buf = append(buf, part...)
		if len(buf) > MaxLine {
			return nil, errors.New("line too long")
		}
		if !isPrefix {
			return buf, nil
		}
	}
}

// ---- the client ----

// Client is a connection to the running app.
type Client struct {
	nc      *net.UnixConn
	mu      sync.Mutex
	next    int
	waiting map[int]chan Msg
	events  chan Msg
	done    chan struct{}
}

// ErrNotRunning: nothing listens in the folder.
var ErrNotRunning = errors.New("GoobLink isn't running")

// Dial connects to the running app and checks it is one (checker against allowed; nil skips the check, for
// tests only).
func Dial(folder string, checker ms.Checker, allowed []string) (*Client, error) {
	nc, err := net.DialTimeout("unix", filepath.Join(folder, SocketName), 2*time.Second)
	if err != nil {
		return nil, ErrNotRunning
	}
	uc := nc.(*net.UnixConn)
	if checker != nil {
		if _, err := checker.Check(uc, allowed); err != nil {
			uc.Close()
			return nil, fmt.Errorf("the GoobLink that answered isn't trusted: %w", err)
		}
	}
	c := &Client{nc: uc, waiting: map[int]chan Msg{}, events: make(chan Msg, 64), done: make(chan struct{})}
	go c.read()
	return c, nil
}

func (c *Client) read() {
	defer close(c.done)
	r := bufio.NewReaderSize(c.nc, 64<<10)
	for {
		line, err := readLine(r)
		if err != nil {
			return
		}
		var m Msg
		if json.Unmarshal(line, &m) != nil {
			return
		}
		if re, ok := m["re"].(float64); ok {
			c.mu.Lock()
			ch := c.waiting[int(re)]
			delete(c.waiting, int(re))
			c.mu.Unlock()
			if ch != nil {
				ch <- m
			}
			continue
		}
		select {
		case c.events <- m:
		default: // a slow reader gets the newest later
		}
	}
}

// Request sends a request and waits for its reply; an error reply comes back as *Error.
func (c *Client) Request(ctx context.Context, m Msg) (Msg, error) {
	c.mu.Lock()
	c.next++
	id := c.next
	ch := make(chan Msg, 1)
	c.waiting[id] = ch
	c.mu.Unlock()
	out := Msg{"id": id}
	for k, v := range m {
		out[k] = v
	}
	c.nc.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.nc.Write(encode(out)); err != nil {
		return nil, err
	}
	select {
	case r := <-ch:
		if r["type"] == "error" {
			code, _ := r["code"].(string)
			msg, _ := r["message"].(string)
			return r, &Error{Code: code, Message: msg}
		}
		return r, nil
	case <-c.done:
		return nil, io.EOF
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.waiting, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

// Events are the events of the topics subscribed to.
func (c *Client) Events() <-chan Msg { return c.events }

// Done is closed when the connection ends.
func (c *Client) Done() <-chan struct{} { return c.done }

// Close ends the connection.
func (c *Client) Close() error { return c.nc.Close() }
