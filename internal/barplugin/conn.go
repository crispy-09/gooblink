package barplugin

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"
)

// Msg is one JSON message.
type Msg = map[string]any

// maxLine is the protocol's limit on a line, both ways.
const maxLine = 1 << 20

// Conn is a JSON-lines connection with requests (id) and replies (re), as GoobBar's plugin protocol and GoobLink's
// control channel both frame them. A `ping` request from the other side is answered here.
type Conn struct {
	nc      net.Conn
	wmu     sync.Mutex
	mu      sync.Mutex
	next    int
	waiting map[int]chan Msg
	events  chan Msg
	done    chan struct{}
}

// NewConn starts reading nc.
func NewConn(nc net.Conn) *Conn {
	c := &Conn{nc: nc, waiting: map[int]chan Msg{}, events: make(chan Msg, 256), done: make(chan struct{})}
	go c.read()
	return c
}

// RemoteError is an error reply: {"type":"error","code","message"}.
type RemoteError struct{ Code, Message string }

func (e *RemoteError) Error() string { return e.Message }

func (c *Conn) read() {
	defer close(c.done)
	defer c.nc.Close()
	r := bufio.NewReaderSize(c.nc, 64<<10)
	for {
		var line []byte
		for {
			part, more, err := r.ReadLine()
			if err != nil {
				return
			}
			line = append(line, part...)
			if len(line) > maxLine {
				return
			}
			if !more {
				break
			}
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
		if m["type"] == "ping" && m["id"] != nil {
			c.Send(Msg{"type": "ok", "re": m["id"]})
			continue
		}
		select {
		case c.events <- m:
		case <-c.done:
			return
		}
	}
}

// Send writes one message.
func (c *Conn) Send(m Msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(b) >= maxLine {
		return errors.New("message too long")
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.nc.SetWriteDeadline(time.Now().Add(5 * time.Second))
	_, err = c.nc.Write(append(b, '\n'))
	return err
}

// Request sends a request and waits for its reply. An error reply comes back as *RemoteError.
func (c *Conn) Request(ctx context.Context, m Msg) (Msg, error) {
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
	if err := c.Send(out); err != nil {
		c.forget(id)
		return nil, err
	}
	select {
	case r := <-ch:
		if r["type"] == "error" {
			code, _ := r["code"].(string)
			msg, _ := r["message"].(string)
			return r, &RemoteError{Code: code, Message: msg}
		}
		return r, nil
	case <-c.done:
		return nil, fmt.Errorf("connection ended")
	case <-ctx.Done():
		c.forget(id)
		return nil, ctx.Err()
	}
}

func (c *Conn) forget(id int) {
	c.mu.Lock()
	delete(c.waiting, id)
	c.mu.Unlock()
}

// Events are the other side's events (not replies, not pings).
func (c *Conn) Events() <-chan Msg { return c.events }

// Done is closed when the connection has ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Close ends the connection.
func (c *Conn) Close() { c.nc.Close() }
