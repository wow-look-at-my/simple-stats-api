package sources

import _ "embed"

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRAMSourceUpdate(t *testing.T) {
	dir := t.TempDir()
	meminfo := testRAMSourceUpdateYml
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"), []byte(meminfo), 0644))

	reg := testRegistry()
	s := NewRAMSource(reg, dir)
	require.NoError(t, s.Update(context.Background()))

	assert.Equal(t, float64(50), s.percent.Value())
	assert.Equal(t, float64(4000000*1024), s.used.Value())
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

// An old kernel has no MemAvailable. A missing key must not read as a
// confident, permanent report of full memory usage.
func TestRAMSourceRequiresMemAvailable(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"),
		[]byte("MemTotal:        8000000 kB\nMemFree:         2000000 kB\n"), 0644))

	s := NewRAMSource(testRegistry(), dir)
	err := s.Update(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "MemAvailable")
	assert.Equal(t, float64(0), s.percent.Value())
}

func TestRAMSourceRejectsMalformedValue(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"),
		[]byte("MemTotal:        eight kB\nMemAvailable:    4000000 kB\n"), 0644))

	_, err := readMemInfo(dir)
	assert.Error(t, err)
}

// Totals are constants: an unreadable total is left out of the metric set.
func TestRAMSourceOmitsTotalsWhenMeminfoUnreadable(t *testing.T) {
	reg := testRegistry()
	NewRAMSource(reg, "/nonexistent")
	for _, m := range reg.AllMetrics() {
		assert.NotEqual(t, "ram/total", m.Path())
		assert.NotEqual(t, "ram/swap_total", m.Path())
	}
}

// A meminfo that parses but lacks a total leaves that constant out rather than
// reporting a machine with no memory.
func TestRAMSourceOmitsAbsentTotals(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"),
		[]byte("MemAvailable:    4000000 kB\n"), 0644))

	reg := testRegistry()
	NewRAMSource(reg, dir)
	for _, m := range reg.AllMetrics() {
		assert.NotEqual(t, "ram/total", m.Path())
		assert.NotEqual(t, "ram/swap_total", m.Path())
	}
}

// Swap turned off reports an empty SwapTotal, which is a real reading and must be
// registered rather than treated as missing.
func TestRAMSourceKeepsZeroSwapTotal(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "meminfo"),
		[]byte(testRAMSourceKeepsZeroSwapTotalYml), 0644))

	reg := testRegistry()
	NewRAMSource(reg, dir)
	var found bool
	for _, m := range reg.AllMetrics() {
		if m.Path() == "ram/swap_total" {
			found = true
			assert.Equal(t, float64(0), m.Value())
		}
	}
	assert.True(t, found, "ram/swap_total must be registered when swap is off")
}

//go:embed testdata/test-ram-source-update.yml
var testRAMSourceUpdateYml string

//go:embed testdata/test-ram-source-keeps-zero-swap-total.yml
var testRAMSourceKeepsZeroSwapTotalYml string
