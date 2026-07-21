package metrics

import (
	"testing"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestConstantMetricBasic(t *testing.T) {
	m := newConstantMetric("ram/total", 1024, ValueTypeBytes, nil).
		WithDescription("Total memory")

	assert.Equal(t, "ram/total", m.Path())
	assert.Equal(t, MetricTypeConstant, m.Type())
	assert.Equal(t, float64(1024), m.Value())
	assert.Equal(t, ValueTypeBytes, m.ValueType())
	assert.Equal(t, "Total memory", m.Description())
	assert.Nil(t, m.RangePossible())
}

func TestConstantMetricToJSON(t *testing.T) {
	m := newConstantMetric("test/c", 50, ValueTypeCount, nil)
	j := m.ToJSON()

	assert.Equal(t, float64(50), j.Value)
	assert.Nil(t, j.RangePossible)
	assert.Nil(t, j.Percent)
	assert.Equal(t, 0, len(j.History))
	require.NotNil(t, j.Avg)
	assert.Equal(t, float64(50), *j.Avg)
	require.NotNil(t, j.Stddev)
	assert.Equal(t, float64(0), *j.Stddev)
	assert.Equal(t, Range{50, 50}, j.RangeObserved)
}

func TestConstantMetricWithRange(t *testing.T) {
	m := newConstantMetric("test/c", 100, ValueTypeBytes, &Range{0, 200})
	j := m.ToJSON()

	require.NotNil(t, j.RangePossible)
	require.NotNil(t, j.Percent)
	assert.Equal(t, float64(50), *j.Percent) // 100/200*100
}
