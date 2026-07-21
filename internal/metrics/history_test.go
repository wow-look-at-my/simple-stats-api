package metrics

import (
	"math"
	"testing"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestNewValueHistoryEmpty(t *testing.T) {
	h := NewValueHistory(DefaultHistorySize)
	assert.Equal(t, 0, h.Len())

	_, _, _, _, ok := h.Stats()
	assert.False(t, ok)

	assert.Equal(t, 0, len(h.History()))
}

func TestNewValueHistoryDefaultsSize(t *testing.T) {
	h := NewValueHistory(0)
	for i := 0; i < DefaultHistorySize+10; i++ {
		h.Sample(float64(i))
	}
	assert.Equal(t, DefaultHistorySize, h.Len())
}

func TestSampleAndHistory(t *testing.T) {
	h := NewValueHistory(DefaultHistorySize)

	h.Sample(10)
	// Single sample: History() excludes the newest -> empty
	assert.Equal(t, 0, len(h.History()))

	h.Sample(20)
	hist := h.History()
	require.Equal(t, 1, len(hist))
	assert.Equal(t, float64(10), hist[0])

	h.Sample(30)
	// Newest-first excluding current: [20, 10]
	hist = h.History()
	require.Equal(t, 2, len(hist))
	assert.Equal(t, float64(20), hist[0])
	assert.Equal(t, float64(10), hist[1])
}

func TestRingBufferOverflow(t *testing.T) {
	h := NewValueHistory(DefaultHistorySize)
	for i := 0; i < DefaultHistorySize+10; i++ {
		h.Sample(float64(i))
	}
	assert.Equal(t, DefaultHistorySize, h.Len())
	assert.Equal(t, DefaultHistorySize-1, len(h.History()))

	// Most recent retained value is the last sampled; oldest has rotated out.
	hist := h.History()
	assert.Equal(t, float64(DefaultHistorySize+8), hist[0]) // second newest
}

func TestStatsAvgStddevMinMax(t *testing.T) {
	h := NewValueHistory(DefaultHistorySize)
	h.Sample(10)
	h.Sample(20)
	h.Sample(30)

	avg, stddev, min, max, ok := h.Stats()
	require.True(t, ok)
	assert.Equal(t, float64(20), avg)
	assert.Equal(t, float64(10), min)
	assert.Equal(t, float64(30), max)

	// population stddev of [10,20,30] = sqrt(200/3)
	assert.LessOrEqual(t, math.Abs(stddev-math.Sqrt(200.0/3.0)), 1e-9)
}

func TestStatsWindowedMinMax(t *testing.T) {
	// min/max are windowed: an extreme that rotates out no longer counts.
	h := NewValueHistory(3)
	h.Sample(100) // will rotate out
	h.Sample(5)
	h.Sample(6)
	h.Sample(7) // evicts 100

	_, _, min, max, ok := h.Stats()
	require.True(t, ok)
	assert.Equal(t, float64(5), min)
	assert.Equal(t, float64(7), max)
}

func TestRecentSum(t *testing.T) {
	h := NewValueHistory(DefaultHistorySize)
	for i := 1; i <= 5; i++ {
		h.Sample(float64(i)) // 1,2,3,4,5
	}
	assert.Equal(t, float64(5+4+3), h.RecentSum(3)) // 3 most recent
	assert.Equal(t, float64(15), h.RecentSum(100))  // clamped to available
}
