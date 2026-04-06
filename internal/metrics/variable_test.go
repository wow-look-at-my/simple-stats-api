package metrics

import (
	"testing"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestVariableMetricBasic(t *testing.T) {
	r := &Range{0, 100}
	m := NewVariableMetric("cpu/percent", ValueTypePercent, r)

	assert.Equal(t, "cpu/percent", m.Path())

	assert.Equal(t, MetricTypeVariable, m.Type())

	assert.Equal(t, ValueTypePercent, m.ValueType())

	require.NotNil(t, m.RangePossible())

	assert.Equal(t, float64(0), m.Value())

}

func TestVariableMetricUpdateValue(t *testing.T) {
	m := NewVariableMetric("test/m", ValueTypePercent, nil)
	m.UpdateValue(42.5)

	assert.Equal(t, 42.5, m.Value())

}

func TestVariableMetricToJSON(t *testing.T) {
	r := &Range{0, 200}
	m := NewVariableMetric("test/m", ValueTypeBytes, r)
	m.UpdateValue(50)
	m.UpdateValue(100)

	j := m.ToJSON()
	assert.Equal(t, float64(100), j.Value)

	assert.Equal(t, ValueTypeBytes, j.ValueType)

	require.NotNil(t, j.RangePossible)

	require.NotNil(t, j.Percent)

	// 100/200 * 100 = 50%
	assert.Equal(t, float64(50), *j.Percent)

	// History should have 1 entry (all except newest)
	require.Equal(t, 1, len(j.History))

	assert.Equal(t, float64(50), j.History[0])

	require.NotNil(t, j.Avg)

	require.NotNil(t, j.Stddev)

}

func TestVariableMetricNoRange(t *testing.T) {
	m := NewVariableMetric("test/m", ValueTypeCount, nil)
	m.UpdateValue(42)
	j := m.ToJSON()

	assert.Nil(t, j.RangePossible)

	assert.Nil(t, j.Percent)

}
