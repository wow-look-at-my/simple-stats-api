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
SwapTotal:       1000000 kB
SwapFree:         600000 kB
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"), []byte(meminfo), 0644))

	reg := testRegistry()
	s := NewRAMSource(reg, dir)
	require.NoError(t, s.Update(context.Background()))

	// used = 8000000 - 4000000 = 4000000 kB = 50%
	assert.Equal(t, float64(50), s.percent.Value())
	assert.Equal(t, float64(4000000*1024), s.used.Value())
	// swap used = 1000000 - 600000 = 400000 kB
	assert.Equal(t, float64(400000*1024), s.swapUsed.Value())

	// ram/total and ram/swap_total registered up front as constants.
	totals := map[string]float64{}
	for _, m := range reg.AllMetrics() {
		if m.Type() == "constant" {
			totals[m.Path()] = m.Value()
		}
	}
	assert.Equal(t, float64(8000000*1024), totals["ram/total"])
	assert.Equal(t, float64(1000000*1024), totals["ram/swap_total"])
}

func TestRAMSourceMissingFile(t *testing.T) {
	s := NewRAMSource(testRegistry(), "/nonexistent")
	assert.Error(t, s.Update(context.Background()))
}

func TestReadMemInfo(t *testing.T) {
	dir := t.TempDir()
	meminfo := "MemTotal:        8000000 kB\nMemAvailable:    4000000 kB\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"), []byte(meminfo), 0644))

	info, err := readMemInfo(dir)
	require.NoError(t, err)
	assert.Equal(t, uint64(8000000*1024), info["MemTotal"])
	assert.Equal(t, uint64(4000000*1024), info["MemAvailable"])
}
