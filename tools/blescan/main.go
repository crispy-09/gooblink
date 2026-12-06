//go:build darwin

// blescan checks that this computer's Bluetooth layer works, without touching any phone: it scans for every
// Bluetooth LE advertisement nearby for a few seconds and prints how many devices it heard. It never connects
// and never looks for GoobLink's service in particular.
//
//	go build -ldflags "-linkmode=external -extldflags '-sectcreate __TEXT __info_plist Info.plist'" ./tools/blescan
package main

import (
	"flag"
	"fmt"
	"sync"
	"time"

	"gooblink/internal/ble"
	"gooblink/internal/link"
)

func main() {
	secs := flag.Int("s", 8, "seconds to listen")
	flag.Parse()
	r := ble.NewRadio()
	select {
	case p := <-r.Power():
		if p != link.PowerOn {
			fmt.Println("Bluetooth state:", p, "(1 on, 2 off, 3 not allowed, 4 unsupported)")
			return
		}
	case <-time.After(5 * time.Second):
		fmt.Println("no Bluetooth state reported")
		return
	}
	var mu sync.Mutex
	seen := map[string]int{}
	stop := ble.ScanAll(func(id string, rssi int) { mu.Lock(); seen[id] = rssi; mu.Unlock() })
	time.Sleep(time.Duration(*secs) * time.Second)
	stop()
	mu.Lock()
	defer mu.Unlock()
	best := -999
	for _, v := range seen {
		best = max(best, v)
	}
	fmt.Printf("heard %d devices in %d s (strongest %d dBm)\n", len(seen), *secs, best)
}
