package metrics

import (
	"testing"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestConstantMetricBasic(t *testing.T) {
	m := NewConstantMetric("ram/total", 1024, ValueTypeBytes, nil)

	assert.Equal(t, "ram/total", m.Path())

	assert.Equal(t, MetricTypeConstant, m.Type())

	assert.Equal(t, float64(1024), m.Value())

	assert.Equal(t, ValueTypeBytes, m.ValueType())

	assert.Nil(t, m.RangePossible())

}

func TestConstantMetricToJSON(t *testing.T) {
	m := NewConstantMetric("test/c", 50, ValueTypeCount, nil)
	j := m.ToJSON()

	assert.Equal(t, float64(50), j.Value)

	assert.Nil(t, j.RangePossible)

	assert.Nil(t, j.Percent)

	assert.Equal(t, 0, len(j.History))

	assert.False(t, j.Avg == nil || *j.Avg != 50)

	assert.False(t, j.Stddev == nil || *j.Stddev != 0)

	assert.False(t, j.RangeObserved[0] != 50 || j.RangeObserved[1] != 50)

}

func TestConstantMetricWithRange(t *testing.T) {
	r := &Range{0, 200}
	m := NewConstantMetric("test/c", 100, ValueTypeBytes, r)
	j := m.ToJSON()

	require.NotNil(t, j.RangePossible)

	require.NotNil(t, j.Percent)

	// 100/200 * 100 = 50%
	assert.Equal(t, float64(50), *j.Percent)

}
