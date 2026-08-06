package sources

import (
	"log"
	"time"
)

// rateTracker turns a monotonic byte counter into a per-second rate.
type rateTracker struct {
	name     string
	fallback float64 // elapsed to assume when the clock did not advance

	last time.Time
	prev uint64
}

// rate records a counter reading taken at now and returns the per-second rate
// since the previous reading. ok is false on the first reading, and whenever
// the counter went backwards -- a device disappearing from the sum or a counter
// reset would otherwise underflow the uint64 subtraction into a ~1.8e19 B/s
// spike that then sits in the metric's history for a full window.
func (t *rateTracker) rate(cur uint64, now time.Time) (float64, bool) {
	prev, last := t.prev, t.last
	t.prev, t.last = cur, now

	if last.IsZero() {
		return 0, false
	}
	if cur < prev {
		log.Printf("%s: counter went backwards (%d -> %d), skipping this sample", t.name, prev, cur)
		return 0, false
	}

	elapsed := now.Sub(last).Seconds()
	if elapsed <= 0 {
		elapsed = t.fallback
	}
	return float64(cur-prev) / elapsed, true
}
