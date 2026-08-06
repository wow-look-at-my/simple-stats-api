//go:build linux

package sources

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// secondTicker returns a clock that advances exactly one second per call, so
// rate = delta / 1s = delta, keeping byte-rate assertions exact.
func secondTicker() func() time.Time {
	base := time.Unix(0, 0)
	return func() time.Time {
		base = base.Add(time.Second)
		return base
	}
}

func writeDiskstats(t *testing.T, dir, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "diskstats"), []byte(content), 0644))
}

func TestNewDiskSource(t *testing.T) {
	s := NewDiskSource(testRegistry(), "/proc", "/tmp")
	assert.NotNil(t, s.percent)
	assert.NotNil(t, s.readRate)
	assert.NotNil(t, s.read1m)
}

func TestDiskSourceUpdate(t *testing.T) {
	dir, procDir := t.TempDir(), t.TempDir()
	writeDiskstats(t, procDir, "   8       0 sda 100 0 2000 0 200 0 4000 0 0 0 0 0 0 0 0 0 0\n")

	s := NewDiskSource(testRegistry(), procDir, dir)
	require.NoError(t, s.Update(context.Background()))

	assert.Greater(t, s.percent.Value(), float64(0))
	assert.Greater(t, s.used.Value(), float64(0))
}

func TestDiskSourceUpdateIO(t *testing.T) {
	dir, procDir := t.TempDir(), t.TempDir()
	s := NewDiskSource(testRegistry(), procDir, dir)
	s.clock = secondTicker()

	writeDiskstats(t, procDir, "   8       0 sda 100 0 2000 0 200 0 4000 0 0 0 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))

	writeDiskstats(t, procDir, "   8       0 sda 200 0 4000 0 300 0 8000 0 0 0 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))

	// (4000-2000) sectors * 512 / 1s
	assert.Equal(t, float64(2000*sectorSize), s.readRate.Value())
	assert.Equal(t, float64(4000*sectorSize), s.writeRate.Value())
}

func TestDiskSourceFiltersPartitions(t *testing.T) {
	dir, procDir := t.TempDir(), t.TempDir()
	s := NewDiskSource(testRegistry(), procDir, dir)
	s.clock = secondTicker()

	writeDiskstats(t, procDir, `   8       0 sda 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
   8       1 sda1 50 0 500 0 100 0 1000 0 0 0 0 0 0 0 0 0 0
 259       0 nvme0n1 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
 252       0 vda 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
`)
	require.NoError(t, s.Update(context.Background()))

	writeDiskstats(t, procDir, `   8       0 sda 200 0 2000 0 400 0 4000 0 0 0 0 0 0 0 0 0 0
   8       1 sda1 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
 259       0 nvme0n1 200 0 2000 0 400 0 4000 0 0 0 0 0 0 0 0 0 0
 252       0 vda 200 0 2000 0 400 0 4000 0 0 0 0 0 0 0 0 0 0
`)
	require.NoError(t, s.Update(context.Background()))

	// sda + nvme0n1 + vda (not sda1): 3*1000 sectors read, 3*2000 written.
	assert.Equal(t, float64(3000*sectorSize), s.readRate.Value())
	assert.Equal(t, float64(6000*sectorSize), s.writeRate.Value())
}

func TestDiskSourceOneMinuteDerivedFromHistory(t *testing.T) {
	dir, procDir := t.TempDir(), t.TempDir()
	s := NewDiskSource(testRegistry(), procDir, dir)
	s.clock = secondTicker()

	// Three steady ticks of +1000 read sectors each (after the baseline).
	for i := 0; i < 4; i++ {
		sectors := 1000 * (i + 1)
		writeDiskstats(t, procDir, "   8       0 sda 100 0 "+strconv.Itoa(sectors)+" 0 200 0 "+strconv.Itoa(sectors)+" 0 0 0 0 0 0 0 0 0 0\n")
		require.NoError(t, s.Update(context.Background()))
	}

	// Each post-baseline tick read 1000 sectors. read_1m sums the per-second
	// rates over the window: 3 ticks * 1000 sectors * 512 bytes.
	assert.Equal(t, float64(3*1000*sectorSize), s.read1m.Value())
}

func TestDiskSourceMissingMount(t *testing.T) {
	s := NewDiskSource(testRegistry(), "/proc", "/nonexistent/mount/path")
	assert.Error(t, s.Update(context.Background()))
}

func TestDiskSourceClose(t *testing.T) {
	assert.NoError(t, NewDiskSource(testRegistry(), "/proc", "/tmp").Close())
}

func TestPhysicalDiskRegex(t *testing.T) {
	tests := []struct {
		name  string
		match bool
	}{
		{"sda", true}, {"sdb", true}, {"sda1", false},
		{"nvme0n1", true}, {"nvme0n1p1", false},
		{"vda", true}, {"vda1", false},
		{"xvda", true}, {"xvda1", false},
		{"mmcblk0", true}, {"mmcblk0p1", false},
		{"loop0", false}, {"dm-0", false}, {"sr0", false},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.match, physicalDiskRegex.MatchString(tc.name), "regex mismatch for %s", tc.name)
	}
}

// A disk leaving /proc/diskstats drops the summed counter; the underflowed
// delta would be a ~1.8e19 B/s spike, so the sample is dropped instead.
func TestDiskSourceIgnoresCounterReset(t *testing.T) {
	dir, procDir := t.TempDir(), t.TempDir()
	s := NewDiskSource(testRegistry(), procDir, dir)
	s.clock = secondTicker()

	writeDiskstats(t, procDir, "   8       0 sda 100 0 2000 0 200 0 4000 0 0 0 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	writeDiskstats(t, procDir, "   8       0 sda 200 0 4000 0 300 0 8000 0 0 0 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	require.Equal(t, float64(2000*sectorSize), s.readRate.Value())

	writeDiskstats(t, procDir, "   8       0 sda 1 0 10 0 2 0 20 0 0 0 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	assert.Equal(t, float64(2000*sectorSize), s.readRate.Value(), "reset sample must not be recorded")
	assert.Equal(t, float64(4000*sectorSize), s.writeRate.Value())

	writeDiskstats(t, procDir, "   8       0 sda 2 0 110 0 3 0 120 0 0 0 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	assert.Equal(t, float64(100*sectorSize), s.readRate.Value())
}

// disk/total is a constant; an unreadable mount would otherwise pin it at 0.
func TestDiskSourceOmitsTotalWhenStatfsFails(t *testing.T) {
	reg := testRegistry()
	NewDiskSource(reg, "/proc", "/nonexistent/mount/path")
	for _, m := range reg.AllMetrics() {
		assert.NotEqual(t, "disk/total", m.Path())
	}
}
