package metrics

import "math"

// HistorySize is the maximum number of samples to keep
const HistorySize = 300

// ValueHistory is a circular buffer with lazy stat calculation
type ValueHistory struct {
	buffer []float64
	count  int // Current number of samples (up to HistorySize)

	observedMin float64
	observedMax float64
	minSet      bool
	maxSet      bool

	// Lazy-computed stats
	cachedAvg    *float64
	cachedStddev *float64
}

// NewValueHistory creates a new ValueHistory
func NewValueHistory() *ValueHistory {
	return &ValueHistory{
		buffer: make([]float64, 0, HistorySize),
	}
}

// Sample adds a value to the history
func (h *ValueHistory) Sample(v float64) {
	// Add to buffer (newest at front)
	if len(h.buffer) < HistorySize {
		// Grow the buffer
		h.buffer = append([]float64{v}, h.buffer...)
	} else {
		// Shift everything and insert at front
		copy(h.buffer[1:], h.buffer[:len(h.buffer)-1])
		h.buffer[0] = v
	}
	h.count = len(h.buffer)

	// Update observed min/max
	if !h.minSet || v < h.observedMin {
		h.observedMin = v
		h.minSet = true
	}
	if !h.maxSet || v > h.observedMax {
		h.observedMax = v
		h.maxSet = true
	}

	// Invalidate cache
	h.cachedAvg = nil
	h.cachedStddev = nil
}

// History returns samples excluding the newest (matches TypeScript's slice(1))
func (h *ValueHistory) History() []float64 {
	if h.count <= 1 {
		return []float64{}
	}
	// Return all except index 0 (newest)
	result := make([]float64, h.count-1)
	copy(result, h.buffer[1:h.count])
	return result
}

func (h *ValueHistory) recalculate() {
	if h.count == 0 {
		return
	}

	// Calculate average
	var sum float64
	for i := 0; i < h.count; i++ {
		sum += h.buffer[i]
	}
	avg := sum / float64(h.count)

	// Calculate population stddev
	var sumSq float64
	for i := 0; i < h.count; i++ {
		diff := h.buffer[i] - avg
		sumSq += diff * diff
	}
	stddev := math.Sqrt(sumSq / float64(h.count))

	h.cachedAvg = &avg
	h.cachedStddev = &stddev
}

// Avg returns the average of all values in history
func (h *ValueHistory) Avg() *float64 {
	if h.count == 0 {
		return nil
	}
	if h.cachedAvg == nil {
		h.recalculate()
	}
	return h.cachedAvg
}

// Stddev returns the population standard deviation
func (h *ValueHistory) Stddev() *float64 {
	if h.count == 0 {
		return nil
	}
	if h.cachedStddev == nil {
		h.recalculate()
	}
	return h.cachedStddev
}

// ObservedMin returns the minimum value ever observed
func (h *ValueHistory) ObservedMin() *float64 {
	if !h.minSet {
		return nil
	}
	return &h.observedMin
}

// ObservedMax returns the maximum value ever observed
func (h *ValueHistory) ObservedMax() *float64 {
	if !h.maxSet {
		return nil
	}
	return &h.observedMax
}
