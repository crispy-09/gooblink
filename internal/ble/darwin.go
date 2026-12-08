//go:build darwin

package ble

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework CoreBluetooth -framework Foundation
#include <stdlib.h>
#include "central_darwin.h"
*/
import "C"

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"time"
	"unsafe"

	"gooblink/internal/link"
)

// The macOS radio is one CoreBluetooth central per process (central_darwin.m), driven from here. The phone is
// found by its service, as the legacy app does.

type darwinRadio struct {
	power chan link.Power

	mu      sync.Mutex
	req     *connectReq
	pipe    *darwinPipe
	rssi    chan rssiResult
	channel chan channelResult
	seen    func(id string, rssi int)
	peer    string // the peripheral of the attempt now
}

type connectReq struct {
	found  func()
	result chan connectResult
	timer  *time.Timer
}

type connectResult struct {
	pipe *darwinPipe
	err  error
}

type rssiResult struct {
	v  int
	ok bool
}

type channelResult struct {
	c   io.ReadWriteCloser
	err error
}

var radio = &darwinRadio{power: make(chan link.Power, 8)}
var initOnce sync.Once

// NewRadio returns the system's Bluetooth central. The first call starts CoreBluetooth, which asks the user for
// Bluetooth permission if the app doesn't have it yet.
func NewRadio() link.Radio {
	initOnce.Do(func() { C.gl_init() })
	return radio
}

func (r *darwinRadio) Power() <-chan link.Power { return r.power }

func (r *darwinRadio) Renew() { C.gl_renew() }

// Prefer makes the next scans wait a few seconds for this peripheral before taking another that advertises the
// service.
func (r *darwinRadio) Prefer(peer string) {
	cs := C.CString(peer)
	defer C.free(unsafe.Pointer(cs))
	C.gl_prefer(cs)
}

// connectTimeout runs from finding the phone to a subscribed pipe. It is a backstop: the link's own 12 s budget
// from finding the phone to a proven session (as the Swift app's) runs out first and counts the stall.
const connectTimeout = 20 * time.Second

func (r *darwinRadio) Connect(ctx context.Context, found func()) (link.Pipe, error) {
	req := &connectReq{found: found, result: make(chan connectResult, 1)}
	r.mu.Lock()
	if r.req != nil || r.pipe != nil {
		r.mu.Unlock()
		return nil, errors.New("already connecting")
	}
	r.req = req
	r.mu.Unlock()
	C.gl_connect()
	select {
	case res := <-req.result:
		if res.pipe == nil {
			// a plain nil, not a nil *darwinPipe inside the interface: the link checks `p != nil` before closing,
			// and a typed nil passed that check and crashed the app when Bluetooth went off mid-connect
			return nil, res.err
		}
		return res.pipe, res.err
	case <-ctx.Done():
		r.mu.Lock()
		if r.req == req {
			r.req = nil
		}
		r.mu.Unlock()
		C.gl_cancel()
		// a pipe that became ready meanwhile is closed by the session (it checks its generation)
		select {
		case res := <-req.result:
			if res.pipe != nil {
				res.pipe.Close()
			}
		default:
		}
		return nil, ctx.Err()
	}
}

//export goBLEPower
func goBLEPower(state C.int) {
	p := link.PowerUnknown
	switch state {
	case 1:
		p = link.PowerOn
	case 2:
		p = link.PowerOff
	case 3:
		p = link.PowerUnauthorized
	case 4:
		p = link.PowerUnsupported
	}
	select {
	case radio.power <- p:
	default:
	}
}

//export goBLEFound
func goBLEFound(rssi C.int, ident *C.char) {
	id := C.GoString(ident)
	radio.mu.Lock()
	req := radio.req
	radio.peer = id
	radio.mu.Unlock()
	if req == nil {
		return
	}
	if req.found != nil {
		go req.found()
	}
	req.timer = time.AfterFunc(connectTimeout, func() {
		radio.mu.Lock()
		still := radio.req == req
		if still {
			radio.req = nil
		}
		radio.mu.Unlock()
		if still {
			C.gl_cancel()
			req.result <- connectResult{err: errors.New("connecting timed out")}
		}
	})
}

//export goBLEReady
func goBLEReady(maxWrite C.int) {
	radio.mu.Lock()
	req := radio.req
	radio.req = nil
	var p *darwinPipe
	if req != nil {
		if req.timer != nil {
			req.timer.Stop()
		}
		p = &darwinPipe{peer: radio.peer, maxWrite: int(maxWrite), notes: make(chan []byte, 8192), done: make(chan struct{}),
			wrote: make(chan error, 1), changed: make(chan struct{}, 1)}
		radio.pipe = p
	}
	radio.mu.Unlock()
	if req == nil {
		C.gl_cancel() // nobody is waiting for it any more
		return
	}
	req.result <- connectResult{pipe: p}
}

//export goBLEFailed
func goBLEFailed(why *C.char) {
	msg := C.GoString(why)
	radio.mu.Lock()
	req, p := radio.req, radio.pipe
	radio.req, radio.pipe = nil, nil
	radio.mu.Unlock()
	if req != nil {
		if req.timer != nil {
			req.timer.Stop()
		}
		req.result <- connectResult{err: errors.New(msg)}
	}
	if p != nil {
		p.end()
	}
}

//export goBLEValue
func goBLEValue(data unsafe.Pointer, n C.int) {
	radio.mu.Lock()
	p := radio.pipe
	radio.mu.Unlock()
	if p == nil {
		return
	}
	b := C.GoBytes(data, n)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	select {
	case p.notes <- b:
	default:
		go p.Close() // the session can't keep up: start over rather than lose a piece of the stream
	}
}

//export goBLEWrote
func goBLEWrote(err *C.char) {
	radio.mu.Lock()
	p := radio.pipe
	radio.mu.Unlock()
	if p == nil {
		return
	}
	var e error
	if err != nil {
		e = errors.New(C.GoString(err))
	}
	select {
	case p.wrote <- e:
	default:
	}
}

//export goBLEServicesChanged
func goBLEServicesChanged() {
	radio.mu.Lock()
	p := radio.pipe
	radio.mu.Unlock()
	if p == nil {
		return
	}
	// A write in flight is written again on the new characteristic by the shim (or fails after a bounded wait),
	// so it isn't confirmed here.
	select {
	case p.changed <- struct{}{}:
	default:
	}
}

//export goBLERSSI
func goBLERSSI(v C.int, ok C.int) {
	radio.mu.Lock()
	c := radio.rssi
	radio.rssi = nil
	radio.mu.Unlock()
	if c != nil {
		c <- rssiResult{int(v), ok != 0}
	}
}

//export goBLEChannel
func goBLEChannel(fd C.int, err *C.char) {
	radio.mu.Lock()
	c := radio.channel
	radio.channel = nil
	radio.mu.Unlock()
	if fd < 0 {
		if c != nil {
			c <- channelResult{err: errors.New(C.GoString(err))}
		}
		return
	}
	f := os.NewFile(uintptr(fd), "l2cap")
	conn, e := net.FileConn(f)
	f.Close()
	if c == nil {
		if conn != nil {
			conn.Close()
		}
		return
	}
	c <- channelResult{c: conn, err: e}
}

//export goBLESeen
func goBLESeen(id *C.char, rssi C.int) {
	radio.mu.Lock()
	f := radio.seen
	radio.mu.Unlock()
	if f != nil {
		f(C.GoString(id), int(rssi))
	}
}

// ScanAll reports every Bluetooth LE device advertising nearby (by the system's random identifier for it) until
// stop is called. It never connects to anything: it is for checking that the radio works.
func ScanAll(seen func(id string, rssi int)) (stop func()) {
	NewRadio()
	radio.mu.Lock()
	radio.seen = seen
	radio.mu.Unlock()
	C.gl_scan_all(1)
	return func() {
		C.gl_scan_all(0)
		radio.mu.Lock()
		radio.seen = nil
		radio.mu.Unlock()
	}
}

type darwinPipe struct {
	peer     string
	maxWrite int
	notes    chan []byte
	done     chan struct{}
	wrote    chan error
	changed  chan struct{}
	writeMu  sync.Mutex
	mu       sync.Mutex
	closed   bool
}

func (p *darwinPipe) Peer() string                     { return p.peer }
func (p *darwinPipe) MaxWrite() int                    { return p.maxWrite }
func (p *darwinPipe) Notifications() <-chan []byte     { return p.notes }
func (p *darwinPipe) Done() <-chan struct{}            { return p.done }
func (p *darwinPipe) ServicesChanged() <-chan struct{} { return p.changed }

func (p *darwinPipe) end() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.notes)
		close(p.done)
	}
}

func (p *darwinPipe) Close() {
	if p == nil {
		return
	}
	radio.mu.Lock()
	mine := radio.pipe == p
	if mine {
		radio.pipe = nil
	}
	radio.mu.Unlock()
	if mine {
		C.gl_cancel()
	}
	p.end()
}

func (p *darwinPipe) Write(piece []byte) error {
	p.writeMu.Lock()
	defer p.writeMu.Unlock()
	select {
	case <-p.wrote: // a stale confirmation
	default:
	}
	if len(piece) == 0 {
		return nil
	}
	C.gl_write(unsafe.Pointer(&piece[0]), C.int(len(piece)))
	select {
	case err := <-p.wrote:
		return err
	case <-p.done:
		return errors.New("disconnected")
	}
}

func (p *darwinPipe) RSSI(ctx context.Context) (int, error) {
	c := make(chan rssiResult, 1)
	radio.mu.Lock()
	if radio.rssi != nil {
		radio.mu.Unlock()
		return 0, errors.New("busy")
	}
	radio.rssi = c
	radio.mu.Unlock()
	C.gl_read_rssi()
	select {
	case r := <-c:
		if !r.ok {
			return 0, errors.New("no reading")
		}
		return r.v, nil
	case <-ctx.Done():
		radio.mu.Lock()
		if radio.rssi == c {
			radio.rssi = nil
		}
		radio.mu.Unlock()
		return 0, ctx.Err()
	}
}

func (p *darwinPipe) OpenChannel(ctx context.Context, psm uint16) (io.ReadWriteCloser, error) {
	c := make(chan channelResult, 1)
	radio.mu.Lock()
	if radio.channel != nil {
		radio.mu.Unlock()
		return nil, errors.New("a channel is already being opened")
	}
	radio.channel = c
	radio.mu.Unlock()
	C.gl_open_channel(C.int(psm))
	select {
	case r := <-c:
		return r.c, r.err
	case <-ctx.Done():
		radio.mu.Lock()
		if radio.channel == c {
			radio.channel = nil
		}
		radio.mu.Unlock()
		return nil, ctx.Err()
	case <-p.done:
		return nil, errors.New("disconnected")
	}
}
