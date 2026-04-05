package metrics

import (
	"math"
	"testing"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestNewValueHistory(t *testing.T) {
	h := NewValueHistory()
	assert.Equal(t, 0, h.count)

	assert.Nil(t, h.Avg())

	assert.Nil(t, h.Stddev())

	assert.Nil(t, h.ObservedMin())

	assert.Nil(t, h.ObservedMax())

	hist := h.History()
	assert.Equal(t, 0, len(hist))

}

func TestSampleAndHistory(t *testing.T) {
	h := NewValueHistory()
	h.Sample(10)
	// Single sample: History() returns all except newest → empty
	got := h.History()
	assert.Equal(t, 0, len(got))

	h.Sample(20)
	hist := h.History()
	require.Equal(t, 1, len(hist))

	assert.Equal(t, float64(10), hist[0])

	h.Sample(30)
	hist = h.History()
	require.Equal(t, 2, len(hist))

	// Newest first: buffer is [30, 20, 10], History returns [20, 10]
	assert.False(t, hist[0] != 20 || hist[1] != 10)

}

func TestCircularBufferOverflow(t *testing.T) {
	h := NewValueHistory()
	for i := 0; i < HistorySize+10; i++ {
		h.Sample(float64(i))
	}
	assert.Equal(t, HistorySize, h.count)

	hist := h.History()
	assert.Equal(t, HistorySize-1, len(hist))

}

func TestObservedMinMax(t *testing.T) {
	h := NewValueHistory()
	h.Sample(50)
	h.Sample(10)
	h.Sample(90)

	assert.Equal(t, float64(10), *h.ObservedMin())

	assert.Equal(t, float64(90), *h.ObservedMax())

}

func TestAvgAndStddev(t *testing.T) {
	h := NewValueHistory()
	h.Sample(10)
	h.Sample(20)
	h.Sample(30)

	avg := *h.Avg()
	assert.Equal(t, float64(20), avg)

	// Population stddev of [30, 20, 10]
	// variance = ((30-20)^2 + (20-20)^2 + (10-20)^2) / 3 = 200/3
	expected := math.Sqrt(200.0 / 3.0)
	stddev := *h.Stddev()
	assert.LessOrEqual(t, math.Abs(stddev-expected), 0.0001)

}

func TestLazyCacheInvalidation(t *testing.T) {
	h := NewValueHistory()
	h.Sample(10)
	h.Sample(20)

	avg1 := *h.Avg()

	h.Sample(30)
	avg2 := *h.Avg()

	assert.NotEqual(t, avg2, avg1)

}
