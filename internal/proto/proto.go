// Package proto is GoobLink's wire format, the same bytes as the legacy apps (the legacy GoobLink checkout: Swift
// mac/Sources/BridgeCore/Proto.swift, Kotlin android/.../Proto.kt; PROTOCOL.md there is the reference).
//
// Each direction of the Bluetooth link is a byte stream of frames, `[length: 4 bytes BE][type: 1 byte][body]`,
// where length counts the type and the body, cut into pieces that fit one packet. At most 1 MiB per frame.
package proto

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// The phone's GATT service and characteristics.
const (
	Service = "fa0672b9-cf33-4a0f-a42c-19be6ff008da"
	RX      = "fa0672b9-cf33-4a0f-a42c-19be6ff008db" // the computer writes here (with response)
	TX      = "fa0672b9-cf33-4a0f-a42c-19be6ff008dc" // the phone notifies here
)

// Frame types.
const (
	Hello      byte = 1  // computer → phone: nonce (16)
	HelloAck   byte = 2  // phone → computer: nonce (16)
	PairCommit byte = 3  // computer → phone: SHA-256 of the computer's public key
	PairKey    byte = 4  // phone → computer: phone's public key (65)
	PairReveal byte = 5  // computer → phone: computer's public key (65)
	Data       byte = 16 // either way: AES-GCM sealed JSON
	Err        byte = 17 // phone → computer: one byte, below
)

// ERR codes.
const (
	ErrNotPairing byte = 1
	ErrNotPaired  byte = 2
	ErrBadKey     byte = 3
)

// MaxFrame is the largest frame either side accepts (type and body).
const MaxFrame = 1 << 20

// MaxMessage is the largest JSON message that fits a DATA frame once sealed.
const MaxMessage = MaxFrame - 1 - TagSize

// HeaderSize is a frame's length and type in front of its body.
const HeaderSize = 5

// NewFrame makes one frame.
func NewFrame(typ byte, body []byte) []byte {
	out := make([]byte, HeaderSize+len(body))
	binary.BigEndian.PutUint32(out, uint32(len(body)+1))
	out[4] = typ
	copy(out[5:], body)
	return out
}

// Frame is one frame read back.
type Frame struct {
	Type byte
	Body []byte
}

// ErrFrameLength is returned by Framer.Feed for a frame whose declared length is 0 or over MaxFrame.
var ErrFrameLength = errors.New("bad frame length")

// Framer puts the pieces of one direction's byte stream back together into frames. It never holds more than one
// frame's worth of bytes (MaxFrame + 4) plus one piece.
type Framer struct {
	buf []byte
}

// Reset forgets a partly received frame.
func (f *Framer) Reset() { f.buf = nil }

// Feed adds one piece and returns the frames it completed. A frame whose declared length is 0 or over MaxFrame
// is an error: the buffer is dropped (the stream can't be trusted after it) and nothing is returned.
func (f *Framer) Feed(piece []byte) ([]Frame, error) {
	f.buf = append(f.buf, piece...)
	var out []Frame
	at := 0
	for len(f.buf)-at >= 4 {
		n := binary.BigEndian.Uint32(f.buf[at:])
		if n < 1 || n > MaxFrame {
			f.buf = nil
			return nil, fmt.Errorf("%w %d", ErrFrameLength, n)
		}
		if uint32(len(f.buf)-at-4) < n {
			break
		}
		body := make([]byte, n-1)
		copy(body, f.buf[at+5:at+4+int(n)])
		out = append(out, Frame{Type: f.buf[at+4], Body: body})
		at += 4 + int(n)
	}
	if at > 0 {
		f.buf = append([]byte(nil), f.buf[at:]...)
	}
	return out, nil
}

// Pending is how many bytes of an unfinished frame are held.
func (f *Framer) Pending() int { return len(f.buf) }
