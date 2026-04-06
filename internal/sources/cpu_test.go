package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestCPUSourceUpdate(t *testing.T) {
	// Create a fake /proc/stat
	dir := t.TempDir()
	statContent := "cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 100 0 50 800 50 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent), 0644))

	s := NewCPUSource(dir, 1)

	// First update: sets baseline, no value yet
	require.NoError(t, s.Update(context.Background()))

	// Update stat with more usage
	statContent2 := "cpu  200 0 100 900 50 0 0 0 0 0\ncpu0 200 0 100 900 50 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(statContent2), 0644))

	// Second update: should compute CPU usage
	require.NoError(t, s.Update(context.Background()))

	val := s.percent.Value()
	assert.Greater(t, val, float64(0))

}

func TestCPUSourceMissingFile(t *testing.T) {
	s := NewCPUSource("/nonexistent", 1)
	err := s.Update(context.Background())
	assert.NotNil(t, err)

}

func TestCPUSourceClose(t *testing.T) {
	s := NewCPUSource("/tmp", 1)
	assert.NoError(t, s.Close())

}
