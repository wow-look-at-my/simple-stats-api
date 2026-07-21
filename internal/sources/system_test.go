package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestSystemSourceUpdate(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loadavg"), []byte("0.50 1.25 2.00 1/234 5678\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "uptime"), []byte("12345.67 98765.43\n"), 0644))

	s := NewSystemSource(testRegistry(), dir)
	require.NoError(t, s.Update(context.Background()))

	assert.Equal(t, 0.50, s.load1.Value())
	assert.Equal(t, 1.25, s.load5.Value())
	assert.Equal(t, 2.00, s.load15.Value())
	assert.Equal(t, 12345.67, s.uptime.Value())
}

func TestSystemSourceMissingLoadavg(t *testing.T) {
	s := NewSystemSource(testRegistry(), "/nonexistent")
	assert.Error(t, s.Update(context.Background()))
}

func TestSystemSourceClose(t *testing.T) {
	assert.NoError(t, NewSystemSource(testRegistry(), "/tmp").Close())
}
