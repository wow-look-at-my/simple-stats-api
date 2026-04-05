package metrics

import (
	"testing"
	"time"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func newTestRegistry() *Registry {
	return &Registry{}
}

func TestRegistryRegisterVariable(t *testing.T) {
	r := newTestRegistry()
	m := NewVariableMetric("test/var", ValueTypePercent, nil)
	r.RegisterVariable(m)

	vars := r.Variables()
	require.Equal(t, 1, len(vars))

	assert.Equal(t, "test/var", vars[0].Path())

}

func TestRegistryRegisterConstant(t *testing.T) {
	r := newTestRegistry()
	m := NewConstantMetric("test/const", 42, ValueTypeCount, nil)
	r.RegisterConstant(m)

	consts := r.Constants()
	require.Equal(t, 1, len(consts))

	assert.Equal(t, float64(42), consts[0].Value())

}

func TestRegistryAllMetrics(t *testing.T) {
	r := newTestRegistry()
	r.RegisterVariable(NewVariableMetric("a/b", ValueTypePercent, nil))
	r.RegisterConstant(NewConstantMetric("c/d", 1, ValueTypeCount, nil))

	all := r.AllMetrics()
	require.Equal(t, 2, len(all))

}

func TestRegistryLastSampleTime(t *testing.T) {
	r := newTestRegistry()
	assert.Nil(t, r.LastSampleTime())

	now := time.Now()
	r.SetLastSampleTime(now)
	got := r.LastSampleTime()
	require.NotNil(t, got)

	assert.True(t, got.Equal(now))

}
