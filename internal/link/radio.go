// Package link is the computer's end of the Bluetooth link, independent of any system's Bluetooth: it finds the
// phone through a Radio, pairs, proves it holds the key, and carries sealed JSON messages both ways (the same
// behaviour as the legacy Mac app's Link.swift, see PROTOCOL.md in the legacy GoobLink checkout).
package link

import (
	"context"
	"errors"
	"io"
)

// Power is the state of the computer's Bluetooth.
type Power int

const (
	PowerUnknown Power = iota
	PowerOn
	PowerOff
	PowerUnauthorized // the system hasn't allowed this app to use Bluetooth
	PowerUnsupported  // no Bluetooth LE
)

// Radio is a system's Bluetooth LE central, reduced to what GoobLink needs. Implementations: internal/ble (macOS
// through CoreBluetooth, Windows through WinRT, Linux through BlueZ) and the simulated phone (internal/phonesim).
type Radio interface {
	// Power sends the adapter's state now and on every change. Called once.
	Power() <-chan Power
	// Connect scans for a phone advertising GoobLink's service, connects to the first one found, finds RX and TX
	// and subscribes to TX. It calls found (if not nil) when a phone has been seen, and returns once the pipe is
	// ready to carry frames, or with an error (ctx ended, the connection failed). The radio applies its own
	// timeout between finding and a ready pipe.
	Connect(ctx context.Context, found func()) (Pipe, error)
	// Renew starts the system's Bluetooth object afresh (seen to be needed on macOS after waking, when a phone
	// is found again and again and no connection completes). A no-op where it isn't needed.
	Renew()
}

// Pipe is one connection to the phone.
type Pipe interface {
	// MaxWrite is the largest piece Write takes: one packet (a longer value would be a "long write", which the
	// phone refuses).
	MaxWrite() int
	// Write sends one piece to RX as a write with response, and returns once the phone has confirmed it.
	Write(piece []byte) error
	// Notifications carries what the phone notifies on TX, piece by piece. Closed when the connection ends.
	Notifications() <-chan []byte
	// Done is closed when the connection has ended.
	Done() <-chan struct{}
	// Close ends the connection.
	Close()
}

// SignalReader is a pipe that can say how strongly the phone is heard (dBm).
type SignalReader interface {
	RSSI(ctx context.Context) (int, error)
}

// ServiceWatcher is a pipe that reports the phone announcing a change of its services. Android announces one to
// everyone whenever any app adds or removes a service, so the pipe finds the service again by itself and then
// sends on the channel; the session asks for a sign of life and drops only if none comes. A pipe that can't find
// the service again ends itself.
type ServiceWatcher interface {
	ServicesChanged() <-chan struct{}
}

// ChannelOpener is a pipe that can open a Bluetooth data channel (LE L2CAP, insecure) to the phone on the
// existing connection.
type ChannelOpener interface {
	OpenChannel(ctx context.Context, psm uint16) (io.ReadWriteCloser, error)
}

// Identified is a pipe that knows which peripheral it is connected to (the system's identifier for it).
type Identified interface {
	Peer() string
}

// Preferring is a radio that can be told which peripheral to try first: the one of the last proven session, so
// that something else advertising the service isn't picked before the phone.
type Preferring interface {
	Prefer(peer string)
}

// ErrNoChannel is returned where data channels aren't available.
var ErrNoChannel = errors.New("no Bluetooth data channel on this system")
