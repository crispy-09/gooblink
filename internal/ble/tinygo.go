//go:build linux || windows

package ble

import (
	"context"
	"errors"
	"sync"
	"time"

	"tinygo.org/x/bluetooth"

	"gooblink/internal/link"
	"gooblink/internal/proto"
)

// Windows (WinRT) and Linux (BlueZ over D-Bus) through tinygo.org/x/bluetooth, which is pure Go on both, so
// they cross-compile from any system. BUILT, NOT RUN: nothing here has been run on either system.
//
// What these systems lack compared with macOS, through this library: no signal reading on a connected device
// (lock-by-signal then has nothing to go by), no services-changed event, and no L2CAP data channel (files go
// over Wi-Fi).

var (
	serviceUUID = mustUUID(proto.Service)
	rxUUID      = mustUUID(proto.RX)
	txUUID      = mustUUID(proto.TX)
)

func mustUUID(s string) bluetooth.UUID {
	u, err := bluetooth.ParseUUID(s)
	if err != nil {
		panic(err)
	}
	return u
}

type tgRadio struct {
	a     *bluetooth.Adapter
	power chan link.Power

	mu   sync.Mutex
	pipe *tgPipe
}

var (
	theRadio *tgRadio
	once     sync.Once
)

// NewRadio returns the system's Bluetooth central.
func NewRadio() link.Radio {
	once.Do(func() {
		r := &tgRadio{a: bluetooth.DefaultAdapter, power: make(chan link.Power, 4)}
		r.a.SetConnectionStateHandler(func(d bluetooth.Device, st bluetooth.ConnectionState) {
			if st.Connected {
				return
			}
			r.mu.Lock()
			p := r.pipe
			if p != nil && p.dev.Address == d.Address {
				r.pipe = nil
			} else {
				p = nil
			}
			r.mu.Unlock()
			if p != nil {
				p.end()
			}
		})
		theRadio = r
		go func() {
			if err := r.a.Enable(); err != nil {
				r.power <- link.PowerOff
				return
			}
			r.power <- link.PowerOn
		}()
	})
	return theRadio
}

func (r *tgRadio) Power() <-chan link.Power { return r.power }
func (r *tgRadio) Renew()                   {}

func (r *tgRadio) Connect(ctx context.Context, found func()) (link.Pipe, error) {
	results := make(chan bluetooth.ScanResult, 1)
	scanErr := make(chan error, 1)
	go func() {
		scanErr <- r.a.Scan(func(a *bluetooth.Adapter, res bluetooth.ScanResult) {
			if res.HasServiceUUID(serviceUUID) {
				a.StopScan()
				select {
				case results <- res:
				default:
				}
			}
		})
	}()
	var res bluetooth.ScanResult
	select {
	case res = <-results:
	case err := <-scanErr:
		if err == nil {
			err = errors.New("scan ended")
		}
		return nil, err
	case <-ctx.Done():
		r.a.StopScan()
		return nil, ctx.Err()
	}
	if found != nil {
		found()
	}
	dev, err := r.a.Connect(res.Address, bluetooth.ConnectionParams{ConnectionTimeout: bluetooth.NewDuration(12 * time.Second)})
	if err != nil {
		return nil, err
	}
	fail := func(err error) (link.Pipe, error) { dev.Disconnect(); return nil, err }
	svcs, err := dev.DiscoverServices([]bluetooth.UUID{serviceUUID})
	if err != nil || len(svcs) == 0 {
		return fail(errors.New("the phone's service is missing"))
	}
	chars, err := svcs[0].DiscoverCharacteristics([]bluetooth.UUID{rxUUID, txUUID})
	if err != nil {
		return fail(err)
	}
	var rx, tx *bluetooth.DeviceCharacteristic
	for i := range chars {
		switch chars[i].UUID() {
		case rxUUID:
			rx = &chars[i]
		case txUUID:
			tx = &chars[i]
		}
	}
	if rx == nil || tx == nil {
		return fail(errors.New("the phone's characteristics are missing"))
	}
	maxWrite := 20
	if mtu, err := rx.GetMTU(); err == nil && mtu > 23 {
		maxWrite = min(int(mtu)-3, 512)
	}
	p := &tgPipe{dev: dev, rx: rx, maxWrite: maxWrite, notes: make(chan []byte, 8192), done: make(chan struct{})}
	if err := tx.EnableNotifications(func(buf []byte) {
		b := append([]byte(nil), buf...)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.closed {
			return
		}
		select {
		case p.notes <- b:
		default:
			go p.Close()
		}
	}); err != nil {
		return fail(err)
	}
	if ctx.Err() != nil {
		return fail(ctx.Err())
	}
	r.mu.Lock()
	r.pipe = p
	r.mu.Unlock()
	return p, nil
}

type tgPipe struct {
	dev      bluetooth.Device
	rx       *bluetooth.DeviceCharacteristic
	maxWrite int
	notes    chan []byte
	done     chan struct{}
	mu       sync.Mutex
	closed   bool
}

func (p *tgPipe) MaxWrite() int                { return p.maxWrite }
func (p *tgPipe) Notifications() <-chan []byte { return p.notes }
func (p *tgPipe) Done() <-chan struct{}        { return p.done }

func (p *tgPipe) Write(piece []byte) error {
	_, err := p.rx.Write(piece) // with response
	return err
}

func (p *tgPipe) end() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.closed {
		p.closed = true
		close(p.notes)
		close(p.done)
	}
}

func (p *tgPipe) Close() {
	p.dev.Disconnect()
	if theRadio != nil {
		theRadio.mu.Lock()
		if theRadio.pipe == p {
			theRadio.pipe = nil
		}
		theRadio.mu.Unlock()
	}
	p.end()
}

// ScanAll isn't offered on these systems.
func ScanAll(func(id string, rssi int)) (stop func()) { return func() {} }
