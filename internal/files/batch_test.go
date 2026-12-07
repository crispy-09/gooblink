package files

import (
	"testing"
	"time"
)

// The time left follows a smoothed speed: pieces arriving unevenly don't make it jump, it doesn't creep back up
// for a small slowdown, and it does rise when the speed really drops.
func TestTimeLeftIsSmoothed(t *testing.T) {
	start := time.Now()
	b := &batch{began: start, left: -1}
	total := int64(100 << 20)
	at := func(sec float64, moved int64) int {
		b.estimate(start.Add(time.Duration(sec*float64(time.Second))), moved, total)
		return b.left
	}
	if at(0.5, 1<<20) != -1 {
		t.Fatal("an estimate before a second has passed")
	}
	// 1 MB a second, in uneven pieces (2 MB, then nothing, then 2 MB, …): the estimate stays near 100 s and
	// never rises from one half-second to the next.
	moved, prev := int64(0), -1
	for i := 2; i <= 40; i++ {
		if i%2 == 0 {
			moved += 1 << 20
		}
		left := at(float64(i)/2, moved)
		if left < 0 {
			t.Fatalf("no estimate at %.1f s", float64(i)/2)
		}
		if prev >= 0 && left > prev {
			t.Fatalf("went up from %d to %d at %.1f s", prev, left, float64(i)/2)
		}
		prev = left
	}
	if prev < 60 || prev > 110 {
		t.Fatalf("estimate %d s, about 80 expected", prev)
	}
	// The speed falls to a tenth: the estimate rises, a lot.
	for i := 41; i <= 60; i++ {
		moved += 100 << 10
		at(float64(i)/2, moved)
	}
	if b.left < 3*prev {
		t.Fatalf("after a slowdown still %d s", b.left)
	}
}
