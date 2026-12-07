package core_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gooblink/internal/files"
	"gooblink/internal/phonesim"
	"gooblink/internal/proto"
)

// Cancelling a transfer (PROTOCOL.md, "Cancelling a transfer"), against the simulated phone: each direction, from
// each side, over Wi-Fi and Bluetooth, several files at once, and the races.

var routes = []string{files.RouteWiFi, files.RouteBluetooth}

// phoneResult waits for the phone's word on a file (any of ids, or any file with none given).
func phoneResult(t *testing.T, r *rig, ids ...string) phonesim.FileResult {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case res := <-r.phone.FileResults():
			if len(ids) == 0 || contains(ids, res.ID) {
				return res
			}
		case <-deadline:
			t.Fatal("no word from the phone")
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// crossing waits until a transfer is under way and has moved something, and returns it.
func crossing(t *testing.T, r *rig) files.Progress {
	t.Helper()
	var p files.Progress
	r.wait(t, "a transfer under way", func() bool {
		s := r.c.Snapshot()
		if len(s.Transfers) == 0 || s.Transfers[0].Bytes == 0 {
			return false
		}
		p = s.Transfers[0]
		return true
	})
	return p
}

// ended waits for the transfer to be gone from the snapshot and returns how it ended.
func ended(t *testing.T, r *rig, id string) files.Progress {
	t.Helper()
	var e files.Progress
	r.wait(t, "the transfer's end", func() bool {
		s := r.c.Snapshot()
		if len(s.Transfers) != 0 || s.Ended == nil || s.Ended.ID != id {
			return false
		}
		e = *s.Ended
		return true
	})
	return e
}

// emptyDownloads: nothing at all, not even a hidden part file.
func emptyDownloads(t *testing.T, r *rig) {
	t.Helper()
	r.wait(t, "nothing left in Downloads", func() bool { e, _ := os.ReadDir(r.dl); return len(e) == 0 })
}

// noFailureNotice: a cancel is not reported as a failure.
func noFailureNotice(t *testing.T, r *rig) {
	t.Helper()
	r.notes.mu.Lock()
	defer r.notes.mu.Unlock()
	for _, n := range r.notes.posted {
		if strings.HasPrefix(n.ID, "local.file.") {
			t.Fatalf("a notification for a cancelled transfer: %+v", n)
		}
	}
}

// healthy: the link is up and the next transfer, each way, goes through.
func healthy(t *testing.T, r *rig) {
	t.Helper()
	r.phone.StallFiles(0)
	r.wait(t, "the link", func() bool { return r.c.Link().Ready() && r.phone.Ready() })
	p := filepath.Join(t.TempDir(), "after.txt")
	os.WriteFile(p, []byte("next one"), 0o600)
	r.c.SendFiles([]string{p})
	for {
		res := phoneResult(t, r)
		if res.Sent {
			continue // a late word about an earlier file
		}
		if !res.OK || string(res.Data) != "next one" {
			t.Fatalf("the next file to the phone: %+v", res)
		}
		break
	}
	r.phone.ShareFile("back.txt", []byte("and back"), "")
	r.wait(t, "the next file from the phone", func() bool {
		b, err := os.ReadFile(filepath.Join(r.dl, "back.txt"))
		return err == nil && string(b) == "and back"
	})
}

func bigFile(t *testing.T, name string, n int) string {
	p := filepath.Join(t.TempDir(), name)
	os.WriteFile(p, proto.Random(n), 0o600)
	return p
}

func TestCancelToPhoneFromComputer(t *testing.T) {
	for _, route := range routes {
		t.Run(route, func(t *testing.T) {
			r := newRig(t, map[string]any{"transferRoute": route})
			r.phone.StallFiles(100_000)
			r.c.SendFiles([]string{bigFile(t, "big.bin", 2<<20)})
			p := crossing(t, r)
			if !p.Sending || p.Name != "big.bin" || p.Count != 1 || p.Total != 2<<20 {
				t.Fatalf("progress %+v", p)
			}
			if !r.c.CancelTransfer(p.ID) {
				t.Fatal("nothing cancelled")
			}
			res := phoneResult(t, r)
			if !res.Cancelled || !res.ByComputer || res.OK {
				t.Fatalf("the phone saw %+v", res)
			}
			if e := ended(t, r, p.ID); !e.Cancelled || e.ByPhone || files.Outcome(e) != "Sending big.bin cancelled" {
				t.Fatalf("ended %+v", e)
			}
			if r.c.CancelTransfer(p.ID) {
				t.Fatal("cancelled twice")
			}
			if n := len(r.sent("file_cancel")); n != 1 {
				t.Fatalf("%d file_cancel sent", n)
			}
			noFailureNotice(t, r)
			healthy(t, r)
		})
	}
}

func TestCancelToPhoneFromPhone(t *testing.T) {
	for _, route := range routes {
		t.Run(route, func(t *testing.T) {
			r := newRig(t, map[string]any{"transferRoute": route})
			r.phone.StallFiles(100_000)
			r.c.SendFiles([]string{bigFile(t, "big.bin", 2<<20)})
			p := crossing(t, r)
			offer := r.sent("file_offer")[0].Str("id")
			if !r.phone.Cancel(offer) {
				t.Fatal("nothing cancelled on the phone")
			}
			if r.phone.Cancel(offer) {
				t.Fatal("cancelled twice on the phone")
			}
			if res := phoneResult(t, r); !res.Cancelled || res.ByComputer {
				t.Fatalf("the phone saw %+v", res)
			}
			if e := ended(t, r, p.ID); !e.Cancelled || !e.ByPhone || files.Outcome(e) != "Sending big.bin cancelled on the phone" {
				t.Fatalf("ended %+v", e)
			}
			if len(r.phone.Rec().Messages) == 0 || len(r.sent("file_cancel")) != 0 {
				t.Fatal("the computer answered the phone's cancel")
			}
			noFailureNotice(t, r)
			healthy(t, r)
		})
	}
}

func TestCancelFromPhoneByComputer(t *testing.T) {
	for _, route := range routes {
		t.Run(route, func(t *testing.T) {
			r := newRig(t, map[string]any{"transferRoute": route})
			r.phone.StallFiles(100_000)
			id := r.phone.ShareFile("film.mov", proto.Random(2<<20), "")
			p := crossing(t, r)
			if p.Sending || p.ID != id {
				t.Fatalf("progress %+v", p)
			}
			if !r.c.CancelTransfer("") { // all of them, as --cancel-transfer does
				t.Fatal("nothing cancelled")
			}
			res := phoneResult(t, r, id)
			if !res.Cancelled || !res.ByComputer {
				t.Fatalf("the phone saw %+v", res)
			}
			if e := ended(t, r, id); !e.Cancelled || e.ByPhone {
				t.Fatalf("ended %+v", e)
			}
			emptyDownloads(t, r)
			noFailureNotice(t, r)
			healthy(t, r)
		})
	}
}

func TestCancelFromPhoneByPhone(t *testing.T) {
	for _, route := range routes {
		t.Run(route, func(t *testing.T) {
			r := newRig(t, map[string]any{"transferRoute": route})
			r.phone.StallFiles(100_000)
			id := r.phone.ShareFile("film.mov", proto.Random(2<<20), "")
			crossing(t, r)
			if !r.phone.Cancel(id) {
				t.Fatal("nothing cancelled on the phone")
			}
			if res := phoneResult(t, r, id); !res.Cancelled || res.ByComputer {
				t.Fatalf("the phone saw %+v", res)
			}
			if e := ended(t, r, id); !e.Cancelled || !e.ByPhone || files.Outcome(e) != "Receiving film.mov cancelled on the phone" {
				t.Fatalf("ended %+v", e)
			}
			emptyDownloads(t, r)
			noFailureNotice(t, r)
			healthy(t, r)
		})
	}
}

// A file offered but not fetched yet shows (nothing moved) and is cancelled too.
func TestCancelBeforeItCrosses(t *testing.T) {
	r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
	r.phone.HoldOffers(true) // the phone takes the offer and does nothing yet
	r.c.SendFiles([]string{bigFile(t, "waits.bin", 1000)})
	var p files.Progress
	r.wait(t, "the offer shown", func() bool {
		s := r.c.Snapshot()
		if len(s.Transfers) != 1 {
			return false
		}
		p = s.Transfers[0]
		return true
	})
	if p.Bytes != 0 || p.SecondsLeft != -1 || p.Name != "waits.bin" {
		t.Fatalf("progress %+v", p)
	}
	if !r.c.CancelTransfer(p.ID) {
		t.Fatal("nothing cancelled")
	}
	if e := ended(t, r, p.ID); !e.Cancelled {
		t.Fatalf("ended %+v", e)
	}
	r.phone.HoldOffers(false) // the phone comes to it late: the computer no longer listens for it
	time.Sleep(300 * time.Millisecond)
	if len(r.c.Snapshot().Transfers) != 0 {
		t.Fatal("under way again")
	}
}

// Several files at once: one row (which file of how many, the bytes of them all), cancelled as a whole, from either
// side and either way.
func TestCancelBatch(t *testing.T) {
	t.Run("to the phone, by the computer", func(t *testing.T) {
		r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
		r.phone.StallFiles(100_000)
		r.c.SendFiles([]string{bigFile(t, "a.bin", 1<<20), bigFile(t, "b.bin", 1<<20), bigFile(t, "c.bin", 1<<20)})
		p := crossing(t, r)
		if p.Count != 3 || p.Index != 1 || p.Total != 3<<20 || !strings.HasSuffix(mustLabel(p), "(1 of 3)") {
			t.Fatalf("progress %+v", p)
		}
		offers := r.sent("file_offer")
		if len(offers) != 3 || offers[0].Str("batch") != p.ID || offers[2].Int("of", 0) != 3 {
			t.Fatalf("offers %v", offers)
		}
		r.c.CancelTransfer(p.ID)
		for range 3 {
			if res := phoneResult(t, r); !res.Cancelled || !res.ByComputer {
				t.Fatalf("the phone saw %+v", res)
			}
		}
		if e := ended(t, r, p.ID); !e.Cancelled || files.Outcome(e) != "Sending 3 files cancelled" {
			t.Fatalf("ended %+v", e)
		}
		if c := r.sent("file_cancel"); len(c) != 1 || c[0].Str("batch") != p.ID {
			t.Fatalf("file_cancel %v", c)
		}
		healthy(t, r)
	})
	t.Run("from the phone, by the phone", func(t *testing.T) {
		r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
		r.phone.StallFiles(100_000)
		batch, ids := r.phone.ShareFiles([]phonesim.SharedFile{{Name: "a.bin", Data: proto.Random(1 << 20)}, {Name: "b.bin", Data: proto.Random(1 << 20)}, {Name: "c.bin", Data: proto.Random(1 << 20)}})
		p := crossing(t, r)
		if p.ID != batch || p.Count != 3 || p.Total != 3<<20 {
			t.Fatalf("progress %+v", p)
		}
		r.phone.Cancel(batch)
		for range 3 {
			if res := phoneResult(t, r, ids...); !res.Cancelled {
				t.Fatalf("the phone saw %+v", res)
			}
		}
		if e := ended(t, r, batch); !e.Cancelled || !e.ByPhone || files.Outcome(e) != "Receiving 3 files cancelled on the phone" {
			t.Fatalf("ended %+v", e)
		}
		emptyDownloads(t, r)
		healthy(t, r)
	})
	t.Run("from the phone, by the computer, one file named", func(t *testing.T) {
		r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
		r.phone.StallFiles(100_000)
		batch, ids := r.phone.ShareFiles([]phonesim.SharedFile{{Name: "a.bin", Data: proto.Random(1 << 20)}, {Name: "b.bin", Data: proto.Random(1 << 20)}})
		crossing(t, r)
		r.c.CancelTransfer(ids[1]) // a file of the batch: the whole batch goes
		for range 2 {
			if res := phoneResult(t, r, ids...); !res.Cancelled || !res.ByComputer {
				t.Fatalf("the phone saw %+v", res)
			}
		}
		ended(t, r, batch)
		emptyDownloads(t, r)
		// A file of the cancelled batch offered late is refused with another file_cancel.
		r.phone.SendMsg(proto.M("file_req", "id", "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE", "name", "late.bin", "size", 10, "batch", batch, "n", 3, "of", 3))
		r.wait(t, "the late file refused", func() bool {
			for _, m := range r.sent("file_cancel") {
				if m.Str("id") == "AAAAAAAA-BBBB-CCCC-DDDD-EEEEEEEEEEEE" {
					return true
				}
			}
			return false
		})
		if len(r.c.Snapshot().Transfers) != 0 {
			t.Fatal("the late file is under way")
		}
	})
}

func mustLabel(p files.Progress) string { l, _ := files.Words(p, false); return l }

// Both sides cancel at the same moment: both say cancelled, nothing is kept, nothing more is sent.
func TestCancelFromBothSidesAtOnce(t *testing.T) {
	for _, toPhone := range []bool{true, false} {
		r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
		r.phone.StallFiles(100_000)
		var id string
		if toPhone {
			r.c.SendFiles([]string{bigFile(t, "big.bin", 2<<20)})
		} else {
			r.phone.ShareFile("big.bin", proto.Random(2<<20), "")
		}
		p := crossing(t, r)
		id = p.ID
		if toPhone {
			id = r.sent("file_offer")[0].Str("id")
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); r.c.CancelTransfer(p.ID) }()
		go func() { defer wg.Done(); r.phone.Cancel(id) }()
		wg.Wait()
		if res := phoneResult(t, r); !res.Cancelled || res.OK {
			t.Fatalf("the phone saw %+v", res)
		}
		if e := ended(t, r, p.ID); !e.Cancelled {
			t.Fatalf("ended %+v", e)
		}
		emptyDownloads(t, r)
		noFailureNotice(t, r)
		healthy(t, r)
	}
}

// Cancel just as the file completes: whichever comes first wins, and both sides agree. Kept and "arrived" on both,
// or gone and "cancelled" on both; never a file kept on one side and cancelled on the other.
func TestCancelAsItCompletes(t *testing.T) {
	data := proto.Random(300_000)
	for i := range 12 {
		for _, who := range []string{"computer", "phone"} {
			r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
			delay := time.Duration(i) * 3 * time.Millisecond
			// phone → computer
			id := r.phone.ShareFile("f.bin", data, "")
			time.Sleep(delay)
			if who == "computer" {
				r.c.CancelTransfer(id)
			} else {
				r.phone.Cancel(id)
			}
			res := phoneResult(t, r, id)
			e := ended(t, r, id)
			got, err := os.ReadFile(filepath.Join(r.dl, "f.bin"))
			kept := err == nil && bytes.Equal(got, data)
			switch {
			case res.OK && e.OK && kept:
			case res.Cancelled && e.Cancelled && !kept:
				emptyDownloads(t, r)
			default:
				t.Fatalf("from the phone, %s cancels after %v: phone %+v, computer %+v, kept %v", who, delay, res, e, kept)
			}
			// computer → phone
			r.c.SendFiles([]string{bigFile(t, "g.bin", 300_000)})
			time.Sleep(delay)
			if who == "computer" {
				r.c.CancelTransfer("")
			} else {
				r.wait(t, "the offer", func() bool { return len(r.sent("file_offer")) > 0 })
				r.phone.Cancel(r.sent("file_offer")[0].Str("id"))
			}
			res = phoneResult(t, r)
			r.wait(t, "the end", func() bool { s := r.c.Snapshot(); return len(s.Transfers) == 0 && s.Ended != nil && s.Ended.Sending })
			e = *r.c.Snapshot().Ended
			if !(res.OK && e.OK) && !(res.Cancelled && e.Cancelled) {
				t.Fatalf("to the phone, %s cancels after %v: phone %+v, computer %+v", who, delay, res, e)
			}
		}
	}
}

// The link drops while cancelling: the data stops anyway (its connection is closed), nothing half-written is kept,
// and once the phone is back the next transfer goes through. The other side, not told, calls it failed.
func TestCancelWhileTheLinkDrops(t *testing.T) {
	r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
	r.phone.StallFiles(100_000)
	id := r.phone.ShareFile("film.mov", proto.Random(2<<20), "")
	crossing(t, r)
	r.phone.SetInRange(false)
	r.c.CancelTransfer(id)
	if res := phoneResult(t, r, id); res.OK {
		t.Fatalf("the phone saw %+v", res)
	}
	if e := ended(t, r, id); !e.Cancelled {
		t.Fatalf("ended %+v", e)
	}
	emptyDownloads(t, r)
	r.phone.SetInRange(true)
	healthy(t, r)
}

// An older phone app ignores file_cancel: cancelling on the computer still stops the data and keeps nothing; the
// phone calls it failed.
func TestCancelWithAnOlderPhoneApp(t *testing.T) {
	r := newRig(t, map[string]any{"transferRoute": files.RouteWiFi})
	r.phone.IgnoreCancel(true)
	r.phone.StallFiles(100_000)
	id := r.phone.ShareFile("film.mov", proto.Random(2<<20), "")
	crossing(t, r)
	r.c.CancelTransfer(id)
	if res := phoneResult(t, r, id); res.OK || res.Cancelled {
		t.Fatalf("the phone saw %+v", res)
	}
	emptyDownloads(t, r)
	r.c.SendFiles([]string{bigFile(t, "big.bin", 2<<20)})
	p := crossing(t, r)
	r.c.CancelTransfer(p.ID)
	if res := phoneResult(t, r); res.OK || res.Cancelled {
		t.Fatalf("the phone saw %+v", res)
	}
	if e := ended(t, r, p.ID); !e.Cancelled {
		t.Fatalf("ended %+v", e)
	}
	r.phone.IgnoreCancel(false)
	healthy(t, r)
}
