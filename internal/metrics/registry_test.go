package metrics

import (
	"testing"
	"time"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestRegistryNewVariable(t *testing.T) {
	r := NewRegistry(DefaultConfig())
	m := r.NewVariable("test/var", ValueTypePercent, nil)
	require.NotNil(t, m)

	all := r.AllMetrics()
	require.Equal(t, 1, len(all))
	assert.Equal(t, "test/var", all[0].Path())
	assert.Equal(t, MetricTypeVariable, all[0].Type())
}

func TestRegistryNewConstant(t *testing.T) {
	r := NewRegistry(DefaultConfig())
	r.NewConstant("test/const", 42, ValueTypeCount, nil)

	all := r.AllMetrics()
	require.Equal(t, 1, len(all))
	assert.Equal(t, float64(42), all[0].Value())
}

func TestRegistryAllMetrics(t *testing.T) {
	r := NewRegistry(DefaultConfig())
	r.NewVariable("a/b", ValueTypePercent, nil)
	r.NewConstant("c/d", 1, ValueTypeCount, nil)
	assert.Equal(t, 2, len(r.AllMetrics()))
}

func TestRegistryHistorySizeInjection(t *testing.T) {
	r := NewRegistry(Config{Interval: time.Second, HistorySize: 5})
	m := r.NewVariable("test/var", ValueTypeCount, nil)
	for i := 0; i < 20; i++ {
		m.UpdateValue(float64(i))
	}
	// History excludes current; capacity is 5, so 4 retained past samples.
	assert.Equal(t, 4, len(m.ToJSON().History))
}

func TestRegistryConfigDefaults(t *testing.T) {
	r := NewRegistry(Config{}) // zero values
	assert.Equal(t, time.Second, r.Config().Interval)
	assert.Equal(t, DefaultHistorySize, r.Config().HistorySize)
}

func TestRegistryLastSampleTime(t *testing.T) {
	r := NewRegistry(DefaultConfig())
	assert.Nil(t, r.LastSampleTime())

	now := time.Now()
	r.SetLastSampleTime(now)
	got := r.LastSampleTime()
	require.NotNil(t, got)
	assert.True(t, got.Equal(now))
}
