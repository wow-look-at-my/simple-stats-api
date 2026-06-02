package metrics

import "math"

// DefaultHistorySize is the number of samples retained when no size is given
// (300 = 5 minutes at a 1-second interval).
const DefaultHistorySize = 300

// ValueHistory is a fixed-capacity ring buffer of recent samples. It is not
// safe for concurrent use; callers (VariableMetric) provide the locking.
//
// Statistics (avg, stddev, min, max) are computed on demand from the buffer
// rather than cached. Each metric holds at most a few hundred samples, so a
// linear scan on read is trivial, and computing on read keeps reads pure --
// no read-path mutation, hence no data race between concurrent readers.
type ValueHistory struct {
	buf  []float64
	size int
	head int // index of the next write
	n    int // number of valid samples (<= size)
}

// NewValueHistory creates a ring buffer holding up to size samples. A size <= 0
// falls back to DefaultHistorySize.
func NewValueHistory(size int) *ValueHistory {
	if size <= 0 {
		size = DefaultHistorySize
	}
	return &ValueHistory{buf: make([]float64, size), size: size}
}

// Sample appends a value, overwriting the oldest once full. O(1).
func (h *ValueHistory) Sample(v float64) {
	h.buf[h.head] = v
	h.head = (h.head + 1) % h.size
	if h.n < h.size {
		h.n++
	}
}

// idxFromNewest returns the buffer index of the k-th newest sample (k=0 is the
// most recent). Caller must ensure k < h.n.
func (h *ValueHistory) idxFromNewest(k int) int {
	return ((h.head-1-k)%h.size + h.size) % h.size
}

// History returns retained samples newest-first, excluding the current value
// (which callers expose separately as `value`). The full series newest-first
// is therefore [value, History()...].
func (h *ValueHistory) History() []float64 {
	if h.n <= 1 {
		return []float64{}
	}
	out := make([]float64, 0, h.n-1)
	for k := 1; k < h.n; k++ {
		out = append(out, h.buf[h.idxFromNewest(k)])
	}
	return out
}

// RecentSum returns the sum of up to the k most recent samples (including the
// current value). Used to derive windowed aggregates without a second buffer.
func (h *ValueHistory) RecentSum(k int) float64 {
	if k > h.n {
		k = h.n
	}
	var sum float64
	for j := 0; j < k; j++ {
		sum += h.buf[h.idxFromNewest(j)]
	}
	return sum
}

// Stats computes avg, population stddev, and the observed [min,max] over the
// full retained window (including the current value). ok is false when empty.
func (h *ValueHistory) Stats() (avg, stddev, min, max float64, ok bool) {
	if h.n == 0 {
		return 0, 0, 0, 0, false
	}
	min = math.Inf(1)
	max = math.Inf(-1)
	var sum float64
	for k := 0; k < h.n; k++ {
		v := h.buf[h.idxFromNewest(k)]
		sum += v
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
	}
	avg = sum / float64(h.n)

	var sumSq float64
	for k := 0; k < h.n; k++ {
		d := h.buf[h.idxFromNewest(k)] - avg
		sumSq += d * d
	}
	stddev = math.Sqrt(sumSq / float64(h.n))
	return avg, stddev, min, max, true
}

// Len returns the number of retained samples.
func (h *ValueHistory) Len() int { return h.n }
