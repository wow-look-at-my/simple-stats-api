package metrics

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
	assert.Equal(t, 0, len(h.History()))

	h.Sample(20)
	hist := h.History()
	require.Equal(t, 1, len(hist))
	assert.Equal(t, float64(10), hist[0])

	h.Sample(30)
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

	hist := h.History()
	assert.Equal(t, float64(DefaultHistorySize+8), hist[0])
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

	assert.LessOrEqual(t, math.Abs(stddev-math.Sqrt(200.0/3.0)), 1e-9)
}

func TestStatsWindowedMinMax(t *testing.T) {
	// min/max are windowed: an extreme that rotates out no longer counts.
	h := NewValueHistory(3)
	h.Sample(100)
	h.Sample(5)
	h.Sample(6)
	h.Sample(7)

	_, _, min, max, ok := h.Stats()
	require.True(t, ok)
	assert.Equal(t, float64(5), min)
	assert.Equal(t, float64(7), max)
}

func TestRecentSum(t *testing.T) {
	h := NewValueHistory(DefaultHistorySize)
	for i := 1; i <= 5; i++ {
		h.Sample(float64(i))
	}
	assert.Equal(t, float64(5+4+3), h.RecentSum(3))
	assert.Equal(t, float64(15), h.RecentSum(100), "k above the sample count clamps to what is available")
}
