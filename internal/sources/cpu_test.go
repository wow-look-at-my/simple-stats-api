package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
	"stats-api/internal/metrics"
)

func testRegistry() *metrics.Registry {
	return metrics.NewRegistry(metrics.DefaultConfig())
}

func TestCPUSourceUpdate(t *testing.T) {
	dir := t.TempDir()
	statContent := "cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 100 0 50 800 50 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent), 0644))

	s := NewCPUSource(testRegistry(), dir, 1)

	// First update: baseline only, no value yet.
	require.NoError(t, s.Update(context.Background()))

	statContent2 := "cpu  200 0 100 900 50 0 0 0 0 0\ncpu0 200 0 100 900 50 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent2), 0644))

	// Second update computes usage for both aggregate and core 0.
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
