// Package files moves files between the computer and the phone, as the legacy apps do (PROTOCOL.md, "Files"):
// the two agree over the Bluetooth link on where to connect and a one-time key; the computer always listens and
// the phone always connects, over Wi-Fi (TCP) or over a Bluetooth data channel (LE L2CAP) the phone opens; the
// file then travels in pieces sealed with that key.
package files

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gooblink/internal/proto"
)

// Routes (the "Files cross over" setting).
const (
	RouteAuto      = "auto"      // shared Wi-Fi; pictures by Bluetooth when chosen; a direct link when needed
	RouteWiFi      = "wifi"      // the Wi-Fi the computer is on, nothing else
	RouteBluetooth = "bluetooth" // the Bluetooth link only, whatever the size
)

const (
	chunk   = 64 * 1024
	btChunk = 16 * 1024
)

// Config connects the transfers to the rest of the app. Functions are read each time, so settings apply at once.
type Config struct {
	Send        func(proto.Msg)
	OpenChannel func(ctx context.Context, psm uint16) (io.ReadWriteCloser, error)
	Route       func() string // RouteAuto, RouteWiFi, RouteBluetooth
	ImagesByBT  func() bool   // pictures go over Bluetooth when the route is auto
	Receive     func() bool   // files from the phone are taken
	ClipImages  func() bool   // copied pictures from the phone are taken
	// DirectLink makes a network of the phone's own and joins it (nil: not offered on this system).
	DirectLink func(ctx context.Context) error
	Downloads  string
	Temp       string
	// Addresses are this computer's addresses the phone may connect to (default: every IPv4 address of an
	// interface that is up, loopback and link-local left out).
	Addresses func() []string
	// MarkDownloaded marks a received file as come from elsewhere (the macOS quarantine attribute, the Windows
	// zone identifier) so the system asks before running it.
	MarkDownloaded func(path string)
	OnProgress     func(Progress)
	OnDone         func(Result)
	// Wait is how long an offer may go unanswered (3 minutes) and a sent file unconfirmed (45 s).
	OfferTimeout, ConfirmTimeout time.Duration
	// MaxFile is the largest file taken from the phone (DefaultMaxFile); MaxIncoming the most taken at once, all
	// files under way together (DefaultMaxIncoming). Reserve is the free space always left on the disk the files
	// go to (DefaultReserve). FreeSpace says how much a folder's disk has free (default: the system's; -1 unknown).
	MaxFile, MaxIncoming, Reserve int64
	FreeSpace                     func(dir string) int64
}

// Limits on what the phone may send (Config.MaxFile, MaxIncoming, Reserve).
const (
	DefaultMaxFile     = 16 << 30 // 16 GiB in one file
	DefaultMaxIncoming = 32 << 30 // 32 GiB under way at once
	DefaultReserve     = 2 << 30  // 2 GiB always left free
)

// spaceCheckEvery: while a file arrives, the free space is looked at again after this much.
var spaceCheckEvery int64 = 64 << 20

// Progress is one batch crossing: a file, or several sent together (batch.go). Words (words.go) puts it in words.
type Progress struct {
	ID          string  `json:"id"`   // the batch's id (a lone file's own id): what Cancel takes
	Name        string  `json:"name"` // the file crossing now
	Sending     bool    `json:"sending"`
	Fraction    float64 `json:"fraction"`
	SecondsLeft int     `json:"secondsLeft"` // -1 until there is a speed to judge by; from a smoothed speed
	Bytes       int64   `json:"bytes"`       // crossed so far, all files of the batch
	Total       int64   `json:"total"`       // their sizes (0: not known)
	Index       int     `json:"index"`       // the file crossing now, from 1 …
	Count       int     `json:"count"`       // … of how many
	Done        bool    `json:"done"`
	OK          bool    `json:"ok,omitempty"`        // with Done: every file arrived
	Cancelled   bool    `json:"cancelled,omitempty"` // with Done: cancelled (here or on the phone)
	ByPhone     bool    `json:"byPhone,omitempty"`   // with Cancelled: on the phone
}

// Result is a finished transfer.
type Result struct {
	ID      string
	Name    string
	Sending bool
	OK      bool
	Note    string // a line for the user: what happened
	Path    string // where a received file is
	Clip    bool   // a copied picture (no notice; goes to the clipboard)
	Photo   string // the photo request it answers
	Via     string
	// Cancelled: stopped by a cancel, here or (ByPhone) on the phone; Note says so. Not a failure to report.
	Cancelled, ByPhone bool
}

type job struct {
	id          string
	key         []byte
	send        string // path, computer → phone
	name        string
	size        int64
	clip        bool
	photo       string
	temporary   bool
	triedDirect bool
	active      bool
	timer       *time.Timer

	batch     string // its batch (batch.go); n of of
	n, of     int
	cancelled bool          // cancelled, here or (byPeer) by the phone
	byPeer    bool          //
	committed bool          // receiving: kept whole (past cancelling); sending: the last piece written
	late      bool          // sending: cancelled here after the last piece went; the phone's file_done decides
	stop      func()        // closes the data connection, while a goroutine serves it
	gone      chan struct{} // closed when cancelled
}

// Transfers runs the computer's side of every transfer.
type Transfers struct {
	cfg Config

	mu     sync.Mutex
	jobs   map[string]*job
	lns    map[string]net.Listener // address → listener, all on one port; only while a transfer may use Wi-Fi
	port   int
	conns  chan struct{} // at most maxConns connections served at once
	photos map[string]bool

	emit    sync.Mutex // progress goes out in order, one at a time
	batches map[string]*batch
	gone    map[string]time.Time // batches cancelled lately
}

// New makes the transfers; nothing listens until a file is to cross.
func New(cfg Config) *Transfers {
	if cfg.Addresses == nil {
		cfg.Addresses = Addresses
	}
	if cfg.OfferTimeout == 0 {
		cfg.OfferTimeout = 3 * time.Minute
	}
	if cfg.ConfirmTimeout == 0 {
		cfg.ConfirmTimeout = 45 * time.Second
	}
	for _, f := range []*func() bool{&cfg.ImagesByBT, &cfg.Receive, &cfg.ClipImages} {
		if *f == nil {
			*f = func() bool { return true }
		}
	}
	if cfg.Route == nil {
		cfg.Route = func() string { return RouteAuto }
	}
	if cfg.OnProgress == nil {
		cfg.OnProgress = func(Progress) {}
	}
	if cfg.OnDone == nil {
		cfg.OnDone = func(Result) {}
	}
	if cfg.MaxFile == 0 {
		cfg.MaxFile = DefaultMaxFile
	}
	if cfg.MaxIncoming == 0 {
		cfg.MaxIncoming = DefaultMaxIncoming
	}
	if cfg.Reserve == 0 {
		cfg.Reserve = DefaultReserve
	}
	if cfg.FreeSpace == nil {
		cfg.FreeSpace = freeSpace
	}
	if cfg.MarkDownloaded == nil {
		cfg.MarkDownloaded = func(string) {}
	}
	return &Transfers{cfg: cfg, jobs: map[string]*job{}, photos: map[string]bool{}, lns: map[string]net.Listener{},
		conns: make(chan struct{}, maxConns), batches: map[string]*batch{}, gone: map[string]time.Time{}}
}

// Busy reports whether any transfer is under way.
func (t *Transfers) Busy() bool { t.mu.Lock(); defer t.mu.Unlock(); return len(t.jobs) > 0 }

// Close stops listening and drops every job.
func (t *Transfers) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopListening()
	for _, j := range t.jobs {
		if j.timer != nil {
			j.timer.Stop()
		}
	}
	clear(t.jobs)
}

// Addresses are this computer's IPv4 addresses on its networks.
func Addresses() []string {
	var out []string
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				if v4 := n.IP.To4(); v4 != nil && !v4.IsLinkLocalUnicast() {
					out = append(out, v4.String())
				}
			}
		}
	}
	return out
}

// maxConns bounds the Wi-Fi connections served at once (a transfer needs one; the rest is someone knocking).
const maxConns = 4

// listen makes sure something listens on each of these addresses (the networks in use now: a direct link adds
// one), all on one port, and returns the addresses it listens on. Nothing listens on every interface, and nothing
// at all while no transfer is under way. Called with t.mu held.
func (t *Transfers) listen(addrs []string) ([]string, error) {
	var out []string
	for _, a := range addrs {
		if _, ok := t.lns[a]; ok {
			out = append(out, a)
			continue
		}
		port := t.port
		if len(t.lns) == 0 {
			port = 0
		}
		ln, err := net.Listen("tcp4", net.JoinHostPort(a, strconv.Itoa(port)))
		if err != nil {
			continue // that address is gone, or the port is taken there: the others still serve
		}
		if len(t.lns) == 0 {
			t.port = ln.Addr().(*net.TCPAddr).Port
		}
		t.lns[a] = ln
		out = append(out, a)
		go t.accept(ln)
	}
	if len(out) == 0 {
		return nil, errors.New("no network to listen on")
	}
	return out, nil
}

func (t *Transfers) accept(ln net.Listener) {
	for {
		c, err := ln.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return
		}
		select {
		case t.conns <- struct{}{}:
			go func() {
				defer func() { <-t.conns }()
				t.serveTCP(c)
			}()
		default:
			c.Close()
		}
	}
}

// stopListening closes every listener. Called with t.mu held.
func (t *Transfers) stopListening() {
	for a, ln := range t.lns {
		ln.Close()
		delete(t.lns, a)
	}
	t.port = 0
}

func newID() string {
	b := proto.Random(16)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return strings.ToUpper(fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]))
}

// SendFile offers a file to the phone. clip marks a copied picture (said nothing about, never worth a direct
// link); temporary files are removed once done.
func (t *Transfers) SendFile(path, name string, clip, temporary bool) (string, error) {
	return t.SendPart(path, name, Part{}, clip, temporary)
}

// SendPart offers a file that is one of several sent together (part.Batch; ErrCancelled once that is cancelled).
func (t *Transfers) SendPart(path, name string, part Part, clip, temporary bool) (string, error) {
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return "", fmt.Errorf("couldn't read %s", name)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cancelledBatch(part.Batch) {
		return "", ErrCancelled
	}
	j := &job{id: newID(), key: proto.Random(32), send: path, name: name, size: fi.Size(), clip: clip, temporary: temporary,
		batch: part.Batch, n: part.N, of: part.Of, gone: make(chan struct{})}
	t.jobs[j.id] = j
	t.join(j, true)
	t.offer(j, false)
	go t.show(j.batch)
	return j.id, nil
}

// NewBatch is an id for files sent together.
func NewBatch() string { return newID() }

// ExpectPhoto notes a photo asked of the phone (photo_req): the file that comes with this tag is it.
func (t *Transfers) ExpectPhoto(id string) { t.mu.Lock(); t.photos[id] = true; t.mu.Unlock() }

// Incoming handles file_req: the phone offers a file.
func (t *Transfers) Incoming(m proto.Msg) {
	id, name := m.Str("id"), m.Str("name")
	if !validID(id) || name == "" {
		return
	}
	tag := m.Str("tag")
	clip := tag == "clip"
	t.mu.Lock()
	defer t.mu.Unlock()
	photo := ""
	if tag != "" && t.photos[tag] {
		photo = tag
	}
	if clip && !t.cfg.ClipImages() {
		t.cfg.Send(proto.M("file_refused", "id", id, "why", "", "quiet", true))
		return
	}
	if photo == "" && !clip && !t.cfg.Receive() {
		t.cfg.Send(proto.M("file_refused", "id", id, "why", "The computer isn't accepting files (GoobLink Settings › Files)"))
		return
	}
	if _, dup := t.jobs[id]; dup {
		return
	}
	batch := m.Str("batch")
	if batch != "" && !validID(batch) {
		batch = ""
	}
	if t.cancelledBatch(batch) {
		// One more file of a batch cancelled here: the phone is told again, and nothing is taken.
		t.cfg.Send(proto.M("file_cancel", "id", id, "batch", batch))
		return
	}
	size := m.Int("size", 0)
	if why := t.tooBig(size, clip, photo != ""); why != "" {
		t.cfg.Send(proto.M("file_refused", "id", id, "why", why))
		// Said here too, outside the lock (OnDone may ask whether transfers are busy).
		go t.cfg.OnDone(Result{ID: id, Name: name, Note: name + " wasn't taken: " + why, Clip: clip, Photo: photo})
		return
	}
	j := &job{id: id, key: proto.Random(32), name: name, size: size, clip: clip, photo: photo, gone: make(chan struct{})}
	if batch != "" {
		j.batch, j.n, j.of = batch, int(min(max(m.Int("n", 1), 1), 10000)), int(min(max(m.Int("of", 1), 1), 10000))
	}
	t.jobs[id] = j
	t.join(j, false)
	t.offer(j, false)
	go t.show(j.batch)
}

// tooBig says why a file of this announced size (-1 or 0: not said) can't be taken now, or "". Called with t.mu held.
func (t *Transfers) tooBig(size int64, clip, photo bool) string {
	if size > t.cfg.MaxFile {
		return fmt.Sprintf("too big (%s; this computer takes files up to %s)", Bytes(size), Bytes(t.cfg.MaxFile))
	}
	var under int64 // what is already on its way here
	for _, j := range t.jobs {
		if j.send == "" && j.size > 0 {
			under += j.size
		}
	}
	if size > 0 && under+size > t.cfg.MaxIncoming {
		return fmt.Sprintf("too much at once (%s already on its way; at most %s together)", Bytes(under), Bytes(t.cfg.MaxIncoming))
	}
	dir := t.cfg.Downloads
	if clip || photo {
		dir = t.cfg.Temp
	}
	if free := t.cfg.FreeSpace(existing(dir)); free >= 0 && under+max(size, 0) > free-t.cfg.Reserve {
		return "not enough free space on this computer"
	}
	return ""
}

// existing is dir or the nearest folder above it that exists (the free space of a folder not made yet).
func existing(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(d); err == nil || filepath.Dir(d) == d {
			return d
		}
	}
}

// Bytes is a size for people: "512 KB", "3.2 MB", "16 GB".
func Bytes(n int64) string {
	one := func(f float64, unit string) string {
		return strings.TrimSuffix(strconv.FormatFloat(f, 'f', 1, 64), ".0") + " " + unit
	}
	switch {
	case n >= 1<<30:
		return one(float64(n)/(1<<30), "GB")
	case n >= 1<<20:
		return one(float64(n)/(1<<20), "MB")
	case n >= 1<<10:
		return strconv.FormatInt(n>>10, 10) + " KB"
	}
	return strconv.FormatInt(n, 10) + " bytes"
}

func (t *Transfers) offer(j *job, direct bool) {
	m := proto.M("file_offer", "id", j.id, "port", 0, "ips", []any{},
		"key", base64.StdEncoding.EncodeToString(j.key), "name", j.name, "size", j.size)
	if j.send == "" {
		m["t"] = "file_go"
	}
	if direct {
		m["direct"] = true
	}
	if j.clip {
		m["tag"] = "clip"
	}
	if j.batch != "" && j.batch != j.id {
		m["batch"], m["n"], m["of"] = j.batch, j.n, j.of
	}
	switch t.cfg.Route() {
	case RouteBluetooth:
		m["via"], m["only"] = "bluetooth", true
	case RouteWiFi:
		m["via"] = "wifi"
	default:
		if (j.photo != "" || j.clip) && t.cfg.ImagesByBT() {
			m["via"] = "bluetooth"
		} else {
			m["via"] = "wifi"
		}
	}
	// Wi-Fi only when the phone may use it: a listener on the addresses in use, for as long as transfers last.
	if !m.Bool("only", false) {
		if addrs, err := t.listen(t.cfg.Addresses()); err == nil {
			m["port"], m["ips"] = t.port, anySlice(addrs)
		}
	}
	t.cfg.Send(m)
	// A phone that never answers shouldn't keep the job alive.
	if j.timer != nil {
		j.timer.Stop()
	}
	id := j.id
	j.timer = time.AfterFunc(t.cfg.OfferTimeout, func() {
		t.mu.Lock()
		jj := t.jobs[id]
		stale := jj != nil && !jj.active
		t.mu.Unlock()
		if stale {
			t.finish(id, false, jj.name+": the phone didn't fetch it", "", "")
		}
	})
}

func anySlice(s []string) []any {
	out := make([]any, len(s))
	for i, v := range s {
		out[i] = v
	}
	return out
}

// Unreachable handles net_fail: the phone reached none of the addresses.
func (t *Transfers) Unreachable(m proto.Msg) {
	id := m.Str("id")
	t.mu.Lock()
	j := t.jobs[id]
	if j == nil {
		t.mu.Unlock()
		return
	}
	if j.clip { // no way across, and too big for Bluetooth: the picture stays where it was copied
		t.mu.Unlock()
		t.finish(id, false, "", "", "")
		return
	}
	route := t.cfg.Route()
	switch route {
	case RouteBluetooth:
		t.mu.Unlock()
		t.finish(id, false, j.name+": no Bluetooth channel could be opened (files are set to Bluetooth only)", "", "")
		return
	case RouteWiFi:
		t.mu.Unlock()
		t.finish(id, false, j.name+": not on the same Wi-Fi (files are set to Wi-Fi only)", "", "")
		return
	}
	if j.triedDirect || t.cfg.DirectLink == nil {
		t.mu.Unlock()
		if !j.triedDirect {
			t.finish(id, false, j.name+": the phone can't reach this computer (not on the same Wi-Fi)", "", "")
		}
		return
	}
	j.triedDirect = true
	t.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if err := t.cfg.DirectLink(ctx); err != nil {
			t.finish(id, false, j.name+": "+err.Error(), "", "")
			return
		}
		t.mu.Lock()
		if jj := t.jobs[id]; jj != nil {
			t.offer(jj, true)
		}
		t.mu.Unlock()
	}()
}

// ChannelOffered handles l2cap: the phone listens on a Bluetooth data channel for this file.
func (t *Transfers) ChannelOffered(m proto.Msg) {
	id, psm := m.Str("id"), m.Int("psm", 0)
	t.mu.Lock()
	ok := t.jobs[id] != nil && psm > 0 && psm <= 0xffff && t.cfg.OpenChannel != nil
	t.mu.Unlock()
	if !ok {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		c, err := t.cfg.OpenChannel(ctx, uint16(psm))
		cancel()
		if err != nil {
			// No channel after all: the usual way out (Wi-Fi, then a direct link) is still there; the phone
			// tries Wi-Fi itself unless told Bluetooth only, and says net_fail when that fails too.
			return
		}
		// 30 s without a piece moving either way ends it, as the Swift app's streams: a phone stalled mid-file
		// mustn't hold the transfer (or the link) for ever.
		idle := time.AfterFunc(idleLimit, func() { c.Close() })
		touch := func() { idle.Reset(idleLimit) }
		t.serve(wire{r: bufio.NewReaderSize(c, chunk+64), w: c, close: func() { idle.Stop(); time.Sleep(300 * time.Millisecond); c.Close() },
			piece: btChunk, via: "bluetooth", touch: touch, abort: func() { c.Close() }})
	}()
}

// Finished handles file_done: the phone says whether a file it fetched arrived whole.
func (t *Transfers) Finished(m proto.Msg) {
	id := m.Str("id")
	t.mu.Lock()
	j := t.jobs[id]
	t.mu.Unlock()
	if j == nil || j.send == "" {
		return
	}
	t.mu.Lock()
	late := j.late
	if late && !m.Bool("ok", false) {
		j.cancelled = true // the phone threw it away: cancelled after all
	}
	t.mu.Unlock()
	if m.Bool("ok", false) {
		t.finish(id, true, "Sent "+j.name+" to the phone", "", "") // a cancel that came too late: it is there
	} else if late {
		t.finishCancelled(j)
	} else {
		why := m.Str("err")
		if why == "" {
			why = "unknown problem"
		}
		t.finish(id, false, j.name+" didn't arrive: "+why, "", "")
	}
}

// PhotoCancelled handles photo_fail.
func (t *Transfers) PhotoCancelled(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	had := t.photos[id]
	delete(t.photos, id)
	return had
}

func (t *Transfers) finish(id string, ok bool, note, path, via string) {
	t.mu.Lock()
	j := t.jobs[id]
	delete(t.jobs, id)
	if j != nil && j.photo != "" {
		delete(t.photos, j.photo)
	}
	if len(t.jobs) == 0 {
		t.stopListening() // nothing listens between transfers
	}
	t.mu.Unlock()
	if j == nil {
		return
	}
	if j.timer != nil {
		j.timer.Stop()
	}
	if j.temporary && j.send != "" {
		os.Remove(j.send)
	}
	t.mu.Lock()
	cancelled, byPeer := j.cancelled, j.byPeer
	t.mu.Unlock()
	t.cfg.OnDone(Result{ID: id, Name: j.name, Sending: j.send != "", OK: ok, Note: note,
		Path: path, Clip: j.clip, Photo: j.photo, Via: via, Cancelled: cancelled, ByPhone: byPeer})
	t.ended(j, ok)
}

// ---- the connection ----

// idleLimit is how long a transfer may go without a piece moving before it is given up.
var idleLimit = 30 * time.Second

// validID: file ids are UUIDs (the phone's are upper case). Anything else is refused: the id names a part file.
func validID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, r := range id {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !('0' <= r && r <= '9' || 'a' <= r && r <= 'f' || 'A' <= r && r <= 'F') {
				return false
			}
		}
	}
	return true
}

type wire struct {
	r     io.Reader
	w     io.Writer
	close func()
	piece int
	via   string
	touch func() // pushes the deadline on (TCP)
	abort func() // closes the connection at once (a cancel)
}

func (t *Transfers) serveTCP(c net.Conn) {
	touch := func() { c.SetDeadline(time.Now().Add(idleLimit)) }
	touch()
	t.serve(wire{r: bufio.NewReaderSize(c, chunk+64), w: c, close: func() { c.Close() }, piece: chunk, via: "wifi", touch: touch,
		abort: func() { c.Close() }})
}

func (t *Transfers) serve(w wire) {
	defer w.close()
	if w.touch == nil {
		w.touch = func() {}
	}
	// "GET <id>\n" or "PUT <id>\n": 41 bytes. The id is only a name; the key is what admits the caller.
	head := make([]byte, 41)
	if _, err := io.ReadFull(w.r, head); err != nil || head[40] != '\n' {
		return
	}
	verb, id := string(head[:3]), string(head[4:40])
	t.mu.Lock()
	j := t.jobs[id]
	if j == nil || j.active || j.cancelled {
		t.mu.Unlock()
		return
	}
	j.active = true
	if w.abort != nil {
		j.stop = w.abort
	}
	t.mu.Unlock()
	s, _ := proto.NewSealer(j.key)
	switch {
	case verb == "GET" && j.send != "":
		t.serveGet(w, j, s)
	case verb == "PUT" && j.send == "":
		t.servePut(w, j, s)
	default:
		t.mu.Lock()
		j.active, j.stop = false, nil
		c := j.cancelled
		t.mu.Unlock()
		if c {
			t.finishCancelled(j)
		}
	}
}

// stopped is how the goroutine serving a job ends when the connection failed: cancelled (finished as such), or
// not, and then the caller says what went wrong.
func (t *Transfers) stopped(j *job) bool { return t.broke(j) }

// served is how it ends otherwise: a cancel that came after the last piece still has to be finished.
func (t *Transfers) served(j *job) {
	t.mu.Lock()
	j.stop = nil
	c := j.cancelled
	t.mu.Unlock()
	if c {
		t.finishCancelled(j)
	}
}

func (t *Transfers) serveGet(w wire, j *job, s *proto.Sealer) {
	f, err := os.Open(j.send)
	if err != nil {
		t.served(j)
		t.finish(j.id, false, "Couldn't open "+j.name, "", "")
		return
	}
	defer f.Close()
	buf := make([]byte, w.piece)
	var sent int64
	for {
		n, rerr := io.ReadFull(f, buf)
		if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
			t.served(j)
			t.finish(j.id, false, "Couldn't read "+j.name, "", "")
			return
		}
		if n == 0 {
			// The last piece: once it is written the file is the phone's to keep or drop, and a cancel from
			// here is too late (one from the phone still counts: it hasn't kept it).
			t.mu.Lock()
			c := j.cancelled
			j.committed = !c
			t.mu.Unlock()
			if c {
				t.served(j)
				return
			}
		}
		sealed := s.Seal(buf[:n])
		var hdr [4]byte
		binary.BigEndian.PutUint32(hdr[:], uint32(len(sealed)))
		w.touch()
		if _, err := w.w.Write(append(hdr[:], sealed...)); err != nil {
			if !t.stopped(j) {
				t.finish(j.id, false, j.name+": the connection to the phone broke", "", "")
			}
			return
		}
		if n == 0 {
			break // an empty piece, sealed, ends the file
		}
		sent += int64(n)
		t.moved(j, sent)
	}
	t.served(j)
	// The phone says over Bluetooth whether it has it all (file_done).
	id := j.id
	time.AfterFunc(t.cfg.ConfirmTimeout, func() {
		t.mu.Lock()
		late := j.late
		j.cancelled = j.cancelled || late
		t.mu.Unlock()
		if late {
			t.finishCancelled(j)
			return
		}
		t.finish(id, false, j.name+" was sent, but the phone never confirmed it", "", "")
	})
}

// SafeName makes a name from the phone safe as a file name on every system.
func SafeName(name string) string {
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimLeft(strings.TrimSpace(name), ".")
	if len(name) > 200 {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = name[:200-len(ext)] + ext
	}
	if name == "" {
		name = "From phone"
	}
	return name
}

func (t *Transfers) servePut(w wire, j *job, s *proto.Sealer) {
	dir := t.cfg.Downloads
	if j.photo != "" || j.clip {
		dir = t.cfg.Temp
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.finish(j.id, false, "Couldn't write to "+dir, "", "")
		return
	}
	part := filepath.Join(dir, "."+j.id+".gooblink-part")
	out, err := os.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.served(j)
		t.finish(j.id, false, "Couldn't write to "+dir, "", "")
		return
	}
	var total, checked int64
	ended := false
	tooBig := ""
	for {
		var hdr [4]byte
		w.touch()
		if _, err := io.ReadFull(w.r, hdr[:]); err != nil {
			break
		}
		n := binary.BigEndian.Uint32(hdr[:])
		if n < 16 || n > chunk+64 {
			break
		}
		sealed := make([]byte, n)
		if _, err := io.ReadFull(w.r, sealed); err != nil {
			break
		}
		plain, err := s.Open(sealed)
		if err != nil {
			break
		}
		if len(plain) == 0 {
			ended = true
			break
		}
		total += int64(len(plain))
		// A phone that sends more than it said, or more than the disk can spare, is stopped.
		if total > t.cfg.MaxFile {
			tooBig = fmt.Sprintf("%s was stopped: bigger than the %s this computer takes", j.name, Bytes(t.cfg.MaxFile))
			break
		}
		if total-checked >= spaceCheckEvery {
			checked = total
			if free := t.cfg.FreeSpace(dir); free >= 0 && free-int64(len(plain)) < t.cfg.Reserve {
				tooBig = j.name + " was stopped: not enough free space on this computer"
				break
			}
		}
		if _, err := out.Write(plain); err != nil {
			break
		}
		t.moved(j, total)
	}
	cerr := out.Close()
	if ended && cerr == nil {
		// Whole: kept from here on, unless a cancel came first.
		t.mu.Lock()
		ended = !j.cancelled
		j.committed = ended
		t.mu.Unlock()
	}
	if !ended || cerr != nil {
		os.Remove(part) // nothing half-written stays
		if tooBig != "" {
			t.served(j)
			t.finish(j.id, false, tooBig, "", "")
			return
		}
		if !t.stopped(j) {
			t.finish(j.id, false, j.name+" didn't arrive whole", "", "")
		}
		return
	}
	t.served(j)
	w.w.Write([]byte{1})
	// Don't overwrite: "photo.jpg" becomes "photo 2.jpg".
	safe := SafeName(j.name)
	dest := filepath.Join(dir, safe)
	ext := filepath.Ext(safe)
	base := strings.TrimSuffix(safe, ext)
	for n := 2; ; n++ {
		if _, err := os.Lstat(dest); errors.Is(err, os.ErrNotExist) {
			break
		}
		dest = filepath.Join(dir, fmt.Sprintf("%s %d%s", base, n, ext))
	}
	if err := os.Rename(part, dest); err != nil {
		os.Remove(part)
		t.finish(j.id, false, "Couldn't save "+j.name, "", "")
		return
	}
	if j.photo == "" && !j.clip {
		t.cfg.MarkDownloaded(dest)
	}
	t.finish(j.id, true, "Received "+filepath.Base(dest), dest, w.via)
}
