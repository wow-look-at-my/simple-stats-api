package metrics

import "math"

// DefaultHistorySize is the sample count retained when no size is given.
const DefaultHistorySize = 300

// ValueHistory is a fixed-capacity ring buffer of recent samples. Not safe for
// concurrent use: VariableMetric provides the locking. Stats are computed on
// read, never cached, so reads mutate nothing and never race each other.
type ValueHistory struct {
	buf  []float64
	size int
	head int // index of the next write
	n    int // count of valid samples (<= size)
}

// NewValueHistory creates a ring buffer holding up to size samples. A size that
// is not positive falls back to DefaultHistorySize.
func NewValueHistory(size int) *ValueHistory {
	if size <= 0 {
		size = DefaultHistorySize
	}
	return &ValueHistory{buf: make([]float64, size), size: size}
}

// Sample appends a value. A full buffer overwrites the oldest sample.
func (h *ValueHistory) Sample(v float64) {
	h.buf[h.head] = v
	h.head = (h.head + 1) % h.size
	if h.n < h.size {
		h.n++
	}
}

// idxFromNewest returns the buffer index of the k-th newest sample, where the
// most recent sample is at k = 0. Caller must ensure k < h.n.
func (h *ValueHistory) idxFromNewest(k int) int {
	return ((h.head-1-k)%h.size + h.size) % h.size
}

// History returns retained samples newest-first, without the current value,
// which callers expose separately as `value`.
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

// RecentSum returns the sum of up to the k most recent samples, including the
// current value. Windowed aggregates derive from it without a separate buffer.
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
// full retained window, including the current value. ok is false when empty.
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

// Len returns the count of retained samples.
func (h *ValueHistory) Len() int { return h.n }
