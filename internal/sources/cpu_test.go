package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func testRegistry() *metrics.Registry {
	return metrics.NewRegistry(metrics.DefaultConfig())
}

func TestCPUSourceUpdate(t *testing.T) {
	dir := t.TempDir()
	statContent := "cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 100 0 50 800 50 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent), 0644))

	s := NewCPUSource(testRegistry(), dir, 1)

	// The initial update sets the baseline only, no value yet.
	require.NoError(t, s.Update(context.Background()))

	statContent2 := "cpu  200 0 100 900 50 0 0 0 0 0\ncpu0 200 0 100 900 50 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent2), 0644))

	// The next update computes usage for the aggregate and the core.
	require.NoError(t, s.Update(context.Background()))
	assert.Greater(t, s.aggregate.Value(), float64(0))
	assert.Greater(t, s.cores[0].Value(), float64(0))
}

func TestCPUSourceMissingFile(t *testing.T) {
	s := NewCPUSource(testRegistry(), "/nonexistent", 1)
	assert.Error(t, s.Update(context.Background()))
}

func TestCPUSourceClose(t *testing.T) {
	s := NewCPUSource(testRegistry(), "/tmp", 1)
	assert.NoError(t, s.Close())
}

func TestParseCPUTimesRejectsMalformedLine(t *testing.T) {
	_, _, ok := parseCPUTimes([]string{"cpu", "100", "0", "50", "800", "50", "0", "0"})
	assert.True(t, ok)

	// A non-numeric field must not be reported as a real reading.
	_, _, ok = parseCPUTimes([]string{"cpu", "100", "0", "bogus", "800", "50", "0", "0"})
	assert.False(t, ok)
}

func TestUsageFromDeltaIgnoresCounterReset(t *testing.T) {
	prev := cpuTimes{}
	assert.Nil(t, usageFromDelta(100, 1000, &prev), "first reading is a baseline")

	v := usageFromDelta(150, 1200, &prev)
	require.NotNil(t, v)
	assert.InDelta(t, 75.0, *v, 1e-9)

	// Counters restart lower: the uint64 deltas would underflow.
	assert.Nil(t, usageFromDelta(10, 20, &prev))

	// Baseline moved to the new counters, so the next reading is usable again.
	v = usageFromDelta(20, 40, &prev)
	require.NotNil(t, v)
	assert.InDelta(t, 50.0, *v, 1e-9)
}
