package metrics

import (
	"sync"
	"testing"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestVariableMetricBasic(t *testing.T) {
	m := newVariableMetric("cpu/percent", ValueTypePercent, &Range{0, 100}, DefaultHistorySize).
		WithDescription("CPU usage")

	assert.Equal(t, "cpu/percent", m.Path())
	assert.Equal(t, MetricTypeVariable, m.Type())
	assert.Equal(t, ValueTypePercent, m.ValueType())
	assert.Equal(t, "CPU usage", m.Description())
	require.NotNil(t, m.RangePossible())
	assert.Equal(t, float64(0), m.Value())
}

func TestVariableMetricUpdateValue(t *testing.T) {
	m := newVariableMetric("test/m", ValueTypePercent, nil, DefaultHistorySize)
	m.UpdateValue(42.5)
	assert.Equal(t, 42.5, m.Value())
}

func TestVariableMetricToJSON(t *testing.T) {
	m := newVariableMetric("test/m", ValueTypeBytes, &Range{0, 200}, DefaultHistorySize)
	m.UpdateValue(50)
	m.UpdateValue(100)

	j := m.ToJSON()
	assert.Equal(t, float64(100), j.Value)
	assert.Equal(t, ValueTypeBytes, j.ValueType)
	assert.Equal(t, "B", j.Unit)
	require.NotNil(t, j.RangePossible)
	require.NotNil(t, j.Percent)
	assert.Equal(t, float64(50), *j.Percent) // 100/200*100

	// rangeObserved is windowed over retained samples [50,100]
	assert.Equal(t, float64(50), j.RangeObserved[0])
	assert.Equal(t, float64(100), j.RangeObserved[1])

	// History excludes the current value
	require.Equal(t, 1, len(j.History))
	assert.Equal(t, float64(50), j.History[0])

	require.NotNil(t, j.Avg)
	assert.Equal(t, float64(75), *j.Avg)
	require.NotNil(t, j.Stddev)
}

func TestVariableMetricNoRange(t *testing.T) {
	m := newVariableMetric("test/m", ValueTypeCount, nil, DefaultHistorySize)
	m.UpdateValue(42)
	j := m.ToJSON()
	assert.Nil(t, j.RangePossible)
	assert.Nil(t, j.Percent)
	assert.Equal(t, "", j.Unit) // count has no unit
}

// TestVariableMetricConcurrentReadWrite exercises concurrent ToJSON reads
// alongside writes. The stats are computed on read with no read-path mutation,
// so this is race-free; run with `-race` to verify.
func TestVariableMetricConcurrentReadWrite(t *testing.T) {
	m := newVariableMetric("test/m", ValueTypePercent, &Range{0, 100}, DefaultHistorySize)

	done := make(chan struct{})
	go func() {
		for i := 0; i < 1000; i++ {
			m.UpdateValue(float64(i % 100))
		}
		close(done)
	}()

	var wg sync.WaitGroup
	for r := 0; r < 8; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-done:
					return
				default:
					_ = m.ToJSON()
				}
			}
		}()
	}
	wg.Wait()
}

func TestVariableMetricRecentSum(t *testing.T) {
	m := newVariableMetric("test/m", ValueTypeBytesPerSec, nil, DefaultHistorySize)
	m.UpdateValue(100)
	m.UpdateValue(200)
	m.UpdateValue(300)
	assert.Equal(t, float64(600), m.RecentSum(10))
	assert.Equal(t, float64(500), m.RecentSum(2)) // 300+200
}
