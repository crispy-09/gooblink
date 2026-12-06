//go:build darwin

package ble

import (
	"bytes"
	"crypto/rand"
	"io"
	"testing"
	"time"
)

// Review 12: the L2CAP pump moves bytes both ways through run-loop-scheduled streams, whole and in order, holds
// back when the far side is slow, and ends cleanly when the computer's end closes.
func TestPumpEchoesWholeAndInOrder(t *testing.T) {
	c, err := testPump(0)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	data := make([]byte, 3<<20)
	rand.Read(data)
	go func() {
		for i := 0; i < len(data); i += 50_000 {
			c.Write(data[i:min(i+50_000, len(data))])
		}
	}()
	c.SetReadDeadline(time.Now().Add(30 * time.Second))
	got := make([]byte, len(data))
	if _, err := io.ReadFull(c, got); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, data) {
		t.Fatal("bytes changed on the way")
	}
}

func TestPumpHoldsBackForASlowPhone(t *testing.T) {
	c, err := testPump(20) // 20 ms per 2 KiB piece: about 100 KiB/s
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	// Writing far more than the phone takes must block (bounded buffering), not be swallowed.
	c.SetWriteDeadline(time.Now().Add(time.Second))
	n := 0
	chunk := make([]byte, 64<<10)
	for {
		w, err := c.Write(chunk)
		n += w
		if err != nil {
			break
		}
		if n > 16<<20 {
			t.Fatal("16 MiB accepted for a phone taking 100 KiB/s: nothing holds back")
		}
	}
	t.Logf("accepted %d KiB before holding back", n>>10)
}

func TestPumpEndsWhenTheComputerCloses(t *testing.T) {
	c, err := testPump(0)
	if err != nil {
		t.Fatal(err)
	}
	c.Write([]byte("bye"))
	buf := make([]byte, 3)
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.ReadFull(c, buf); err != nil || string(buf) != "bye" {
		t.Fatalf("%q %v", buf, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}
