// rateTracker turns a monotonic byte counter into a throughput rate.

package sources

import "time"

// rateTracker turns a monotonic byte counter into a throughput rate.
type rateTracker struct {
	name     string
	fallback float64 // elapsed to assume when the clock did not advance
	logf     func(format string, args ...any)

	last time.Time
	prev uint64
}

// rate records a counter reading taken at now and returns the rate since the
// reading. ok is false without a previous reading, and when the counter went
// backwards: the uint64 subtraction would underflow into a spike.
func (t *rateTracker) rate(cur uint64, now time.Time) (float64, bool) {
	prev, last := t.prev, t.last
	t.prev, t.last = cur, now

	if last.IsZero() {
		return 0, false
	}
	if cur < prev {
		t.logf("%s: counter went backwards (%d -> %d), skipping this sample", t.name, prev, cur)
		return 0, false
	}

	elapsed := now.Sub(last).Seconds()
	if elapsed <= 0 {
		elapsed = t.fallback
	}
	return float64(cur-prev) / elapsed, true
}
