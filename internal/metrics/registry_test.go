package metrics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestRegistryRejectsDuplicatePath(t *testing.T) {
	r := NewRegistry(DefaultConfig())
	r.NewConstant("ram/total", 1, ValueTypeBytes, nil)
	assert.Panics(t, func() { r.NewVariable("ram/total", ValueTypeBytes, nil) })
}

func TestRegistryRejectsNestedPath(t *testing.T) {
	// A leaf and an object cannot share a path: the response tree would keep
	// only one of the two metrics.
	r := NewRegistry(DefaultConfig())
	r.NewVariable("disk/io", ValueTypeBytes, nil)
	assert.Panics(t, func() { r.NewVariable("disk/io/read_rate", ValueTypeBytesPerSec, nil) })

	r2 := NewRegistry(DefaultConfig())
	r2.NewVariable("disk/io/read_rate", ValueTypeBytesPerSec, nil)
	assert.Panics(t, func() { r2.NewVariable("disk/io", ValueTypeBytes, nil) })
}

func TestRegistryRejectsMalformedPath(t *testing.T) {
	r := NewRegistry(DefaultConfig())
	assert.Panics(t, func() { r.NewVariable("", ValueTypeCount, nil) })
	assert.Panics(t, func() { r.NewVariable("cpu//percent", ValueTypeCount, nil) })
	assert.Panics(t, func() { r.NewVariable("cpu/percent/", ValueTypeCount, nil) })
}

func TestRegistryAcceptsSharedPrefixSegment(t *testing.T) {
	// "ram/total" and "ram/swap_total" share a segment but neither nests under
	// the other, so both are fine.
	r := NewRegistry(DefaultConfig())
	r.NewConstant("ram/total", 1, ValueTypeBytes, nil)
	assert.NotPanics(t, func() { r.NewConstant("ram/swap_total", 2, ValueTypeBytes, nil) })
	assert.Equal(t, 2, len(r.AllMetrics()))
}

func TestRegistryRemovePrefix(t *testing.T) {
	reg := NewRegistry(DefaultConfig())
	reg.NewVariable("containers/web/cpu/percent", ValueTypePercent, nil)
	reg.NewVariable("containers/web/ram/used", ValueTypeBytes, nil)
	reg.NewConstant("containers/webby/ram/total", 1, ValueTypeBytes, nil)
	reg.NewVariable("cpu/percent", ValueTypePercent, nil)

	if got := reg.RemovePrefix("containers/web"); got != 2 {
		t.Fatalf("removed %d, want 2 (the sibling prefix must not match)", got)
	}
	var paths []string
	for _, m := range reg.AllMetrics() {
		paths = append(paths, m.Path())
	}
	if len(paths) != 2 {
		t.Fatalf("left %v", paths)
	}
	// The freed path can be claimed again without a collision panic.
	reg.NewVariable("containers/web/cpu/percent", ValueTypePercent, nil)
}
