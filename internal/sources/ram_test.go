package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestRAMSourceUpdate(t *testing.T) {
	dir := t.TempDir()
	meminfo := `MemTotal:        8000000 kB
MemFree:         2000000 kB
MemAvailable:    4000000 kB
Buffers:          500000 kB
Cached:          1500000 kB
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"), []byte(meminfo), 0644))

	s := NewRAMSource(dir)
	require.NoError(t, s.Update(context.Background()))

	// used = total - available = 8000000 - 4000000 = 4000000 kB = 50%
	pct := s.percent.Value()
	assert.Equal(t, float64(50), pct)

	used := s.used.Value()
	expected := float64(4000000 * 1024)	// kB to bytes
	assert.Equal(t, expected, used)

	// total constant should be registered
	assert.NotNil(t, s.totalMetric)

}

func TestRAMSourceMissingFile(t *testing.T) {
	s := NewRAMSource("/nonexistent")
	err := s.Update(context.Background())
	assert.NotNil(t, err)

}

func TestParseMemValue(t *testing.T) {
	tests := []struct {
		line	string
		want	uint64
	}{
		{"MemTotal:        8000000 kB", 8000000 * 1024},
		{"MemFree:         2000000 kB", 2000000 * 1024},
		{"Bad", 0},
	}
	for _, tc := range tests {
		got := parseMemValue(tc.line)
		assert.Equal(t, tc.want, got)

	}
}
