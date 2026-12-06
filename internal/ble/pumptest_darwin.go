//go:build darwin

package ble

/*
int gl_test_pump(int delayMs);
*/
import "C"

import (
	"errors"
	"net"
	"os"
)

// testPump starts the L2CAP pump against a stand-in phone that sends back everything (for tests: the pump is
// the part that can be tried without a radio).
func testPump(delayMs int) (net.Conn, error) {
	fd := C.gl_test_pump(C.int(delayMs))
	if fd < 0 {
		return nil, errors.New("socketpair failed")
	}
	f := os.NewFile(uintptr(fd), "pump")
	defer f.Close()
	return net.FileConn(f)
}
