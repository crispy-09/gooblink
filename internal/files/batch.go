package files

import (
	"errors"
	"math"
	"sort"
	"time"

	"gooblink/internal/proto"
)

// Files sent together (several chosen or dropped at once, several shared on the phone) are one batch: one row of
// progress ("photo.jpg (2 of 5)", the bytes of them all, one time left), cancelled as a whole. The batch is named
// in the announcements (file_offer, file_req: batch, n, of; PROTOCOL.md); a file announced without one is a batch
// of its own, under its own id.

// Part places a file in its batch: Batch "" makes it a batch of its own.
type Part struct {
	Batch string
	N, Of int
}

// ErrCancelled: the file belongs to a batch that was cancelled before it was offered.
var ErrCancelled = errors.New("cancelled")

// cancelGrace is how long a side whose data connection broke waits for the other's file_cancel (it travels over
// Bluetooth, the connection's end over Wi-Fi is faster) before calling the transfer failed.
var cancelGrace = 3 * time.Second

// remembered is how long a cancelled batch is remembered, so a file of it offered late is refused.
const remembered = 10 * time.Minute

type batch struct {
	id      string
	sending bool
	of      int
	jobs    map[string]*bfile
	began   time.Time
	ended   int
	failed  bool
	cancel  bool
	byPeer  bool
	waiting *time.Timer // all files known have ended, fewer than announced: ended after a pause unless one comes

	// the estimate of what is left (smoothed)
	at    time.Time
	moved int64
	rate  float64 // bytes a second
	left  int
	shown time.Time
}

type bfile struct {
	name  string
	n     int
	size  int64
	moved int64
	over  bool
}

// join puts a new job in its batch. Called with t.mu held.
func (t *Transfers) join(j *job, sending bool) {
	if j.clip {
		return // copied pictures are said nothing about
	}
	if j.batch == "" {
		j.batch, j.n, j.of = j.id, 1, 1
	}
	b := t.batches[j.batch]
	if b == nil {
		b = &batch{id: j.batch, sending: sending, jobs: map[string]*bfile{}, began: time.Now(), left: -1}
		t.batches[j.batch] = b
	}
	if b.waiting != nil {
		b.waiting.Stop()
		b.waiting = nil
	}
	b.of = max(b.of, j.of, len(b.jobs)+1)
	b.jobs[j.id] = &bfile{name: j.name, n: j.n, size: j.size}
}

// moved notes how far a job has got and passes the batch's progress on (at most twice a second).
func (t *Transfers) moved(j *job, done int64) {
	t.emit.Lock()
	defer t.emit.Unlock()
	t.mu.Lock()
	b := t.batches[j.batch]
	if b == nil || b.jobs[j.id] == nil {
		t.mu.Unlock()
		return
	}
	b.jobs[j.id].moved = done
	now := time.Now()
	p := b.progress(now)
	if now.Sub(b.shown) < 500*time.Millisecond && p.Fraction < 1 {
		t.mu.Unlock()
		return
	}
	b.shown = now
	t.mu.Unlock()
	t.cfg.OnProgress(p)
}

// show passes a batch's progress on as it stands (a file has joined it, nothing has moved yet).
func (t *Transfers) show(id string) {
	t.emit.Lock()
	defer t.emit.Unlock()
	t.mu.Lock()
	b := t.batches[id]
	if b == nil || id == "" {
		t.mu.Unlock()
		return
	}
	p := b.progress(time.Now())
	t.mu.Unlock()
	t.cfg.OnProgress(p)
}

// progress is the batch as it stands, with the time left estimated from a smoothed speed. Called with t.mu held.
func (b *batch) progress(now time.Time) Progress {
	p := Progress{ID: b.id, Sending: b.sending, SecondsLeft: -1, Count: max(b.of, len(b.jobs)), Index: min(b.ended+1, max(b.of, len(b.jobs)))}
	files := make([]*bfile, 0, len(b.jobs))
	for _, f := range b.jobs {
		files = append(files, f)
	}
	sort.Slice(files, func(i, k int) bool { return files[i].n < files[k].n })
	for _, f := range files {
		if f.size > 0 {
			p.Total += f.size
			p.Bytes += min(f.moved, f.size)
		} else {
			p.Bytes += f.moved
		}
		if p.Name == "" && !f.over {
			p.Name = f.name
		}
	}
	if p.Name == "" && len(files) > 0 {
		p.Name = files[len(files)-1].name
	}
	if p.Total > 0 {
		p.Fraction = min(1, float64(p.Bytes)/float64(p.Total))
	} else if p.Count > 0 {
		p.Fraction = float64(b.ended) / float64(p.Count)
	}
	b.estimate(now, p.Bytes, p.Total)
	p.SecondsLeft = b.left
	return p
}

// estimate follows the speed with an exponential average (about 3 s), so the time left doesn't jump with each
// piece, and lets the figure rise only when the speed has really dropped (by more than a fifth and 3 s), so it
// doesn't go up and down from one moment to the next. Called with t.mu held.
func (b *batch) estimate(now time.Time, moved, total int64) {
	if total <= 0 || moved <= 0 {
		return
	}
	if b.at.IsZero() {
		if now.Sub(b.began) < time.Second {
			return
		}
		b.rate = float64(moved) / now.Sub(b.began).Seconds()
	} else if dt := now.Sub(b.at).Seconds(); dt > 0 {
		inst := float64(moved-b.moved) / dt
		b.rate += (inst - b.rate) * (1 - math.Exp(-dt/3))
	}
	b.at, b.moved = now, moved
	if b.rate <= 0 {
		return
	}
	left := int(math.Ceil(float64(total-moved) / b.rate))
	if b.left >= 0 && left > b.left && float64(left) < float64(b.left)*1.2+3 {
		return
	}
	b.left = left
}

// ended notes a job's end in its batch; the batch's own end is said once every file of it has ended. Called
// without t.mu.
func (t *Transfers) ended(j *job, ok bool) {
	t.emit.Lock()
	defer t.emit.Unlock()
	t.mu.Lock()
	b := t.batches[j.batch]
	if b == nil || b.jobs[j.id] == nil || b.jobs[j.id].over {
		t.mu.Unlock()
		return
	}
	f := b.jobs[j.id]
	f.over = true
	if ok && f.size > 0 {
		f.moved = f.size
	}
	b.ended++
	b.failed = b.failed || (!ok && !j.cancelled)
	if j.cancelled {
		b.cancel, b.byPeer = true, b.byPeer || j.byPeer
	}
	for _, g := range b.jobs {
		if !g.over {
			t.mu.Unlock()
			return
		}
	}
	if b.ended < b.of && !b.cancel {
		// A file announced but not offered (yet): wait a little for it before calling the batch done.
		id := b.id
		b.waiting = time.AfterFunc(3*time.Second, func() { t.closeBatch(id) })
		t.mu.Unlock()
		return
	}
	p := t.done(b)
	t.mu.Unlock()
	t.cfg.OnProgress(p)
}

func (t *Transfers) closeBatch(id string) {
	t.emit.Lock()
	defer t.emit.Unlock()
	t.mu.Lock()
	b := t.batches[id]
	if b == nil || b.waiting == nil {
		t.mu.Unlock()
		return
	}
	b.of = b.ended
	p := t.done(b)
	t.mu.Unlock()
	t.cfg.OnProgress(p)
}

// done ends a batch: its last word. Called with t.mu held.
func (t *Transfers) done(b *batch) Progress {
	delete(t.batches, b.id)
	p := b.progress(time.Now())
	p.Index, p.Done, p.Cancelled, p.ByPhone = p.Count, true, b.cancel, b.cancel && b.byPeer
	p.OK = !b.failed && !b.cancel
	p.SecondsLeft = -1
	return p
}

// ---- cancelling ----

// Cancel stops a transfer from this side: id is a batch's (Progress.ID) or one file's, and the whole batch goes.
// What is still on its way stops at once, a file arriving here is deleted, and the phone is told (file_cancel). A
// file already whole here is past cancelling. A file sent whose last piece has gone (it may still be in the
// network's buffers) is the phone's to decide: its file_done says whether it kept it (the cancel came too late)
// or threw it away (cancelled). It reports whether anything was cancelled.
func (t *Transfers) Cancel(id string) bool {
	t.mu.Lock()
	batch := id
	if j := t.jobs[id]; j != nil && j.batch != "" {
		batch = j.batch
	}
	var hit, late []*job
	for _, j := range t.jobs {
		if (j.id != id && (batch == "" || j.batch != batch)) || j.cancelled || j.late {
			continue
		}
		switch {
		case !j.committed:
			hit = append(hit, j)
		case j.send != "":
			j.late = true
			late = append(late, j)
		}
	}
	if batch != "" {
		t.forget(batch)
	}
	if len(hit)+len(late) == 0 {
		t.mu.Unlock()
		return false
	}
	first := append(hit, late...)[0]
	m := proto.M("file_cancel", "id", first.id)
	if first.batch != "" && first.batch != first.id {
		m["batch"] = first.batch
	}
	now := t.cancelLocked(hit, false)
	t.mu.Unlock()
	t.cfg.Send(m)
	for _, j := range now {
		t.finishCancelled(j)
	}
	return true
}

// PeerCancelled handles file_cancel: the phone cancelled a file, and with batch, every file of that batch. Nothing
// is sent back. A file already whole here is kept.
func (t *Transfers) PeerCancelled(m proto.Msg) {
	id, batch := m.Str("id"), m.Str("batch")
	t.mu.Lock()
	if batch != "" {
		t.forget(batch)
	}
	var hit []*job
	for _, j := range t.jobs {
		if j.cancelled || (j.committed && j.send == "") {
			continue // a file kept here stays kept
		}
		if j.id == id || (batch != "" && j.batch == batch) {
			hit = append(hit, j)
		}
	}
	now := t.cancelLocked(hit, true)
	t.mu.Unlock()
	for _, j := range now {
		t.finishCancelled(j)
	}
}

// Cancellable is every transfer that can be cancelled now, by batch id.
func (t *Transfers) Cancellable() []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, j := range t.jobs {
		if !(j.committed && j.send == "") && !j.cancelled && !j.late && !j.clip && !seen[j.batch] {
			seen[j.batch] = true
			out = append(out, j.batch)
		}
	}
	sort.Strings(out)
	return out
}

// forget remembers a cancelled batch for a while, so a file of it offered late is refused. Called with t.mu held.
func (t *Transfers) forget(batch string) {
	now := time.Now()
	for b, at := range t.gone {
		if now.Sub(at) > remembered {
			delete(t.gone, b)
		}
	}
	t.gone[batch] = now
}

func (t *Transfers) cancelledBatch(batch string) bool {
	_, ok := t.gone[batch]
	return ok && batch != ""
}

// cancelLocked marks jobs cancelled and stops their connections; it returns those no connection serves, to be
// finished by the caller (the others are finished by the goroutine serving them). Called with t.mu held.
func (t *Transfers) cancelLocked(jobs []*job, byPeer bool) []*job {
	var now []*job
	for _, j := range jobs {
		j.cancelled, j.byPeer = true, byPeer
		close(j.gone)
		if j.stop != nil {
			go j.stop()
		} else {
			now = append(now, j)
		}
	}
	return now
}

func (t *Transfers) finishCancelled(j *job) {
	who := ""
	if j.byPeer {
		who = " on the phone"
	}
	verb := "Receiving "
	if j.send != "" {
		verb = "Sending "
	}
	t.finish(j.id, false, verb+j.name+" cancelled"+who, "", "")
}

// broke is called by the goroutine serving a job whose connection failed: a cancel from the phone may be on its
// way over Bluetooth, so it waits a little for it before calling it a failure. It reports whether the job was
// cancelled (and is finished as such).
func (t *Transfers) broke(j *job) bool {
	t.mu.Lock()
	c := j.cancelled
	t.mu.Unlock()
	if !c {
		select {
		case <-j.gone:
		case <-time.After(cancelGrace):
		}
	}
	t.mu.Lock()
	j.stop = nil
	c = j.cancelled
	t.mu.Unlock()
	if c {
		t.finishCancelled(j)
	}
	return c
}
