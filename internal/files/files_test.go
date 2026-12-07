package files_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gooblink/internal/files"
	"gooblink/internal/link"
	"gooblink/internal/phonesim"
	"gooblink/internal/proto"
)

type keys struct{ k []byte }

func (k *keys) Load() ([]byte, error) { return k.k, nil }
func (k *keys) Save(b []byte) error   { k.k = b; return nil }
func (k *keys) Delete() error         { k.k = nil; return nil }

type rig struct {
	phone *phonesim.Phone
	l     *link.Link
	tr    *files.Transfers
	dl    string
	done  chan files.Result
	route string
	recv  bool
	addrs []string
	free  int64 // what the disk has free (-1 unknown)
	mu    sync.Mutex
	sent  []proto.Msg
}

func newRig(t *testing.T, limits ...func(*files.Config)) *rig {
	key := proto.Random(32)
	r := &rig{phone: phonesim.New(phonesim.Options{Silence: 5 * time.Second}), dl: t.TempDir(), done: make(chan files.Result, 8),
		route: files.RouteAuto, recv: true, addrs: []string{"127.0.0.1"}, free: -1}
	r.phone.SetKey(key)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r.l = link.New(link.Config{Radio: r.phone.Radio(), Keys: &keys{key}, Timing: link.Timing{Tick: 100 * time.Millisecond,
		Silence: 3 * time.Second, Ping: time.Second, Write: 2 * time.Second, Prove: time.Second, Probe: time.Second, Retry: 50 * time.Millisecond},
		OnMessage: func(m proto.Msg) {
			switch m.T() {
			case "file_req":
				r.tr.Incoming(m)
			case "file_done":
				r.tr.Finished(m)
			case "l2cap":
				r.tr.ChannelOffered(m)
			case "net_fail":
				r.tr.Unreachable(m)
			}
		}})
	cfg := files.Config{
		Send:        func(m proto.Msg) { r.mu.Lock(); r.sent = append(r.sent, m); r.mu.Unlock(); r.l.Send(m) },
		OpenChannel: r.l.OpenChannel,
		Route:       func() string { r.mu.Lock(); defer r.mu.Unlock(); return r.route },
		Receive:     func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.recv },
		Downloads:   r.dl, Temp: t.TempDir(),
		Addresses: func() []string { r.mu.Lock(); defer r.mu.Unlock(); return r.addrs },
		OnDone:    func(res files.Result) { r.done <- res },
		FreeSpace: func(string) int64 { r.mu.Lock(); defer r.mu.Unlock(); return r.free },
	}
	for _, f := range limits {
		f(&cfg)
	}
	r.tr = files.New(cfg)
	t.Cleanup(r.tr.Close)
	r.l.Run(ctx)
	deadline := time.Now().Add(5 * time.Second)
	for !(r.l.Ready() && r.phone.Ready()) {
		if time.Now().After(deadline) {
			t.Fatal("never ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	return r
}

func (r *rig) result(t *testing.T) files.Result {
	t.Helper()
	select {
	case res := <-r.done:
		return res
	case <-time.After(15 * time.Second):
		t.Fatal("no result")
	}
	return files.Result{}
}

func (r *rig) phoneResult(t *testing.T) phonesim.FileResult {
	t.Helper()
	select {
	case res := <-r.phone.FileResults():
		return res
	case <-time.After(15 * time.Second):
		t.Fatal("no phone result")
	}
	return phonesim.FileResult{}
}

func TestToPhoneOverWiFi(t *testing.T) {
	r := newRig(t)
	data := proto.Random(300_000)
	path := filepath.Join(t.TempDir(), "a.bin")
	os.WriteFile(path, data, 0o600)
	if _, err := r.tr.SendFile(path, "a.bin", false, false); err != nil {
		t.Fatal(err)
	}
	pr := r.phoneResult(t)
	if !pr.OK || !bytes.Equal(pr.Data, data) || pr.Via != "wifi" {
		t.Fatalf("phone got %d bytes ok=%v via %s: %s", len(pr.Data), pr.OK, pr.Via, pr.Err)
	}
	res := r.result(t)
	if !res.OK || !res.Sending {
		t.Fatalf("%+v", res)
	}
}

func TestFromPhoneOverWiFiNoOverwrite(t *testing.T) {
	r := newRig(t)
	os.WriteFile(filepath.Join(r.dl, "photo.jpg"), []byte("already here"), 0o600)
	data := proto.Random(200_000)
	r.phone.ShareFile("photo.jpg", data, "")
	res := r.result(t)
	if !res.OK || filepath.Base(res.Path) != "photo 2.jpg" {
		t.Fatalf("%+v", res)
	}
	got, _ := os.ReadFile(res.Path)
	if !bytes.Equal(got, data) {
		t.Fatal("content differs")
	}
	if pr := r.phoneResult(t); !pr.OK || !pr.Sent {
		t.Fatalf("phone side %+v", pr)
	}
}

func TestBluetoothOnlyBothWays(t *testing.T) {
	r := newRig(t)
	r.route = files.RouteBluetooth
	data := proto.Random(100_000)
	r.phone.ShareFile("over-bt.bin", data, "")
	res := r.result(t)
	got, _ := os.ReadFile(res.Path)
	if !res.OK || res.Via != "bluetooth" || !bytes.Equal(got, data) {
		t.Fatalf("%+v", res)
	}
	<-r.phone.FileResults()
	path := filepath.Join(t.TempDir(), "b.bin")
	os.WriteFile(path, data, 0o600)
	r.tr.SendFile(path, "b.bin", false, false)
	pr := r.phoneResult(t)
	if !pr.OK || pr.Via != "bluetooth" || !bytes.Equal(pr.Data, data) {
		t.Fatalf("%+v", pr)
	}
}

func TestClipPictureGoesByBluetoothAndQuietly(t *testing.T) {
	r := newRig(t)
	r.phone.ShareFile("Clipboard.png", proto.Random(5000), "clip")
	res := r.result(t)
	if !res.OK || !res.Clip || res.Via != "bluetooth" || filepath.Dir(res.Path) == r.dl {
		t.Fatalf("%+v", res)
	}
}

func TestReceivingOff(t *testing.T) {
	r := newRig(t)
	r.recv = false
	r.phone.ShareFile("x.bin", []byte("x"), "")
	pr := r.phoneResult(t)
	if pr.OK || pr.Err == "" {
		t.Fatalf("%+v", pr)
	}
}

func TestWiFiOnlyUnreachable(t *testing.T) {
	r := newRig(t)
	r.route = files.RouteWiFi
	r.addrs = nil // the phone reaches none
	path := filepath.Join(t.TempDir(), "c.bin")
	os.WriteFile(path, []byte("hello"), 0o600)
	r.tr.SendFile(path, "c.bin", false, false)
	res := r.result(t)
	if res.OK || res.Note == "" {
		t.Fatalf("%+v", res)
	}
}

func TestUnsafeNamesStayInDownloads(t *testing.T) {
	r := newRig(t)
	r.phone.ShareFile("../../evil.sh", []byte("#!/bin/sh"), "")
	res := r.result(t)
	if !res.OK || filepath.Dir(res.Path) != r.dl {
		t.Fatalf("%+v", res)
	}
	for in, want := range map[string]string{"a/b": "a_b", `..\x`: "_x", "": "From phone", "...": "From phone", "c:d?.txt": "c_d_.txt"} {
		if got := files.SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

// A caller with the wrong key, a wrong id or a cut-off file gets nothing saved.
func TestWrongKeyAndCutOff(t *testing.T) {
	r := newRig(t)
	r.mu.Lock()
	r.route = files.RouteWiFi
	r.mu.Unlock()
	r.phone.Freeze() // the phone takes the offer but doesn't act, so the test plays the phone's socket itself
	r.tr.Incoming(proto.M("file_req", "id", "11111111-2222-3333-4444-555555555555", "name", "x.bin", "size", 10))
	var port int64
	for i := 0; i < 100 && port == 0; i++ {
		r.mu.Lock()
		for _, m := range r.sent {
			if m.T() == "file_go" {
				port = m.Int("port", 0)
			}
		}
		r.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	put := func(id string, key []byte, pieces [][]byte) byte {
		c, err := net.Dial("tcp", "127.0.0.1:"+strconv.FormatInt(port, 10))
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(3 * time.Second))
		w := bufio.NewWriter(c)
		w.WriteString("PUT " + id + "\n")
		s, _ := proto.NewSealer(key)
		for _, p := range pieces {
			sealed := s.Seal(p)
			binary.Write(w, binary.BigEndian, uint32(len(sealed)))
			w.Write(sealed)
		}
		w.Flush()
		var b [1]byte
		c.Read(b[:])
		return b[0]
	}
	// unknown id: hung up on
	if put("99999999-2222-3333-4444-555555555555", proto.Random(32), [][]byte{[]byte("a"), nil}) == 1 {
		t.Fatal("unknown id accepted")
	}
	// wrong key: nothing saved, the job ends
	if put("11111111-2222-3333-4444-555555555555", proto.Random(32), [][]byte{[]byte("a"), nil}) == 1 {
		t.Fatal("wrong key accepted")
	}
	res := r.result(t)
	if res.OK {
		t.Fatal("saved under the wrong key")
	}
	entries, _ := os.ReadDir(r.dl)
	if len(entries) != 0 {
		t.Fatalf("left %d files", len(entries))
	}
}

// Review 3: a phone that stalls mid-file over Bluetooth is given up on after the idle limit, and the stall doesn't
// keep the link alive: only real traffic counts as hearing the phone.
func TestStalledBluetoothTransfer(t *testing.T) {
	old := *files.IdleLimit
	*files.IdleLimit = 700 * time.Millisecond
	defer func() { *files.IdleLimit = old }()
	r := newRig(t)
	r.route = files.RouteBluetooth
	r.phone.StallChannels(40_000)
	r.phone.ShareFile("stalls.bin", proto.Random(200_000), "")
	res := r.result(t)
	if res.OK {
		t.Fatal("a stalled transfer finished")
	}
}

func TestStalledChannelDoesNotKeepLinkAlive(t *testing.T) {
	r := newRig(t)
	r.route = files.RouteBluetooth
	r.phone.StallChannels(40_000)
	r.phone.ShareFile("stalls.bin", proto.Random(200_000), "")
	time.Sleep(500 * time.Millisecond)
	r.phone.Freeze() // and the phone answers nothing else either
	deadline := time.Now().Add(8 * time.Second)
	for r.l.Ready() {
		if time.Now().After(deadline) {
			t.Fatal("an open, stalled channel kept the session up")
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// Review 7: a file id that isn't a UUID is refused before it names anything on disk.
func TestFileIDMustBeUUID(t *testing.T) {
	r := newRig(t)
	for _, id := range []string{"/../../../../../../../../../tmp/x1", "../" + strings.Repeat("A", 33), strings.Repeat("Z", 36)} {
		r.phone.SendMsg(proto.M("file_req", "id", id, "name", "x.bin", "size", 10, "mime", "application/octet-stream"))
	}
	time.Sleep(500 * time.Millisecond)
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.sent {
		if m.T() == "file_go" || m.T() == "file_refused" {
			t.Fatalf("answered a bad id: %v", m.T())
		}
	}
}

// Review 10: the Wi-Fi listener is there only for a transfer, only on the addresses offered, and closes after;
// a Bluetooth-only transfer opens none.
func TestListenerOnlyForATransfer(t *testing.T) {
	r := newRig(t)
	data := proto.Random(50_000)
	path := filepath.Join(t.TempDir(), "w.bin")
	os.WriteFile(path, data, 0o600)
	r.tr.SendFile(path, "w.bin", false, false)
	if pr := r.phoneResult(t); !pr.OK || pr.Via != "wifi" {
		t.Fatalf("%+v", pr)
	}
	r.result(t)
	r.mu.Lock()
	offer := r.sent[len(r.sent)-1]
	r.mu.Unlock()
	if ips := offer.Strings("ips"); len(ips) != 1 || ips[0] != "127.0.0.1" {
		t.Fatalf("offered %v", ips)
	}
	addr := net.JoinHostPort("127.0.0.1", strconv.FormatInt(offer.Int("port", 0), 10))
	time.Sleep(100 * time.Millisecond)
	if c, err := net.DialTimeout("tcp", addr, 300*time.Millisecond); err == nil {
		c.Close()
		t.Fatal("still listening after the transfer")
	}
	r.route = files.RouteBluetooth
	r.tr.SendFile(path, "w.bin", false, false)
	r.phoneResult(t)
	r.mu.Lock()
	offer = r.sent[len(r.sent)-1]
	r.mu.Unlock()
	if offer.Int("port", 0) != 0 || len(offer.Strings("ips")) != 0 {
		t.Fatalf("Bluetooth-only offer listened: %v", offer)
	}
}

// A file bigger than the limit, as announced or as it arrives, is refused and nothing of it stays on disk; too
// much at once and too little free space are refused before anything crosses.
func TestSizeLimits(t *testing.T) {
	small := func(c *files.Config) { c.MaxFile, c.MaxIncoming, c.Reserve = 100_000, 150_000, 1000 }
	noFiles := func(t *testing.T, dir string) {
		t.Helper()
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Fatalf("left %d files", len(entries))
		}
	}

	t.Run("announced too big", func(t *testing.T) {
		r := newRig(t, small)
		r.phone.ShareFile("big.bin", proto.Random(100_001), "")
		pr := r.phoneResult(t)
		if pr.OK || !strings.Contains(pr.Err, "too big") {
			t.Fatalf("%+v", pr)
		}
		if res := r.result(t); res.OK || !strings.Contains(res.Note, "too big") {
			t.Fatalf("%+v", res)
		}
		noFiles(t, r.dl)
	})

	t.Run("bigger than announced", func(t *testing.T) {
		r := newRig(t, small)
		r.phone.ShareFileSaying("liar.bin", proto.Random(300_000), "", 1000)
		res := r.result(t)
		if res.OK || !strings.Contains(res.Note, "stopped") {
			t.Fatalf("%+v", res)
		}
		noFiles(t, r.dl)
	})

	t.Run("size not said", func(t *testing.T) {
		r := newRig(t, small)
		data := proto.Random(50_000)
		r.phone.ShareFileSaying("unsaid.bin", data, "", -1)
		res := r.result(t)
		got, _ := os.ReadFile(res.Path)
		if !res.OK || !bytes.Equal(got, data) {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("too much at once", func(t *testing.T) {
		r := newRig(t, small)
		r.phone.Freeze() // the first stays on its way
		r.tr.Incoming(proto.M("file_req", "id", "11111111-2222-3333-4444-555555555555", "name", "a.bin", "size", 90_000))
		r.tr.Incoming(proto.M("file_req", "id", "11111111-2222-3333-4444-555555555556", "name", "b.bin", "size", 90_000))
		res := r.result(t)
		if res.OK || res.Name != "b.bin" || !strings.Contains(res.Note, "too much at once") {
			t.Fatalf("%+v", res)
		}
	})

	t.Run("disk nearly full", func(t *testing.T) {
		r := newRig(t, small)
		r.free = 50_000
		r.phone.ShareFile("fits-limit.bin", proto.Random(49_500), "")
		pr := r.phoneResult(t)
		if pr.OK || !strings.Contains(pr.Err, "free space") {
			t.Fatalf("%+v", pr)
		}
		r.result(t)
		noFiles(t, r.dl)
	})

	t.Run("disk fills while it arrives", func(t *testing.T) {
		old := *files.SpaceCheckEvery
		*files.SpaceCheckEvery = 10_000
		defer func() { *files.SpaceCheckEvery = old }()
		r := newRig(t, small)
		r.free = 1500 // enough for the offer of a file whose size wasn't said, not for its pieces
		r.phone.ShareFileSaying("unsaid.bin", proto.Random(80_000), "", -1)
		res := r.result(t)
		if res.OK || !strings.Contains(res.Note, "free space") {
			t.Fatalf("%+v", res)
		}
		noFiles(t, r.dl)
	})

	if got := files.Bytes(16 << 30); got != "16 GB" {
		t.Errorf("Bytes: %q", got)
	}
	if got := files.Bytes(3_300_000); got != "3.1 MB" {
		t.Errorf("Bytes: %q", got)
	}
}

// Cancelling frees what the limits held for the file: the next file as big is taken.
func TestCancelFreesTheLimits(t *testing.T) {
	r := newRig(t, func(c *files.Config) { c.MaxFile, c.MaxIncoming, c.Reserve = 1<<20, 1<<20, 1000 })
	r.mu.Lock()
	r.route = files.RouteWiFi
	r.mu.Unlock()
	r.phone.StallFiles(50_000)
	id := r.phone.ShareFile("first.bin", proto.Random(900_000), "")
	time.Sleep(300 * time.Millisecond)
	if !r.tr.Cancel(id) {
		t.Fatal("nothing cancelled")
	}
	if res := r.result(t); !res.Cancelled || res.ByPhone || res.OK {
		t.Fatalf("%+v", res)
	}
	r.phone.StallFiles(0)
	data := proto.Random(900_000)
	r.phone.ShareFile("second.bin", data, "")
	res := r.result(t)
	got, _ := os.ReadFile(res.Path)
	if !res.OK || !bytes.Equal(got, data) {
		t.Fatalf("the next file after a cancel: %+v", res)
	}
	if entries, _ := os.ReadDir(r.dl); len(entries) != 1 {
		t.Fatalf("%d files in Downloads", len(entries))
	}
}
