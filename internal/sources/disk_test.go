//go:build linux

package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestNewDiskSource(t *testing.T) {
	s := NewDiskSource("/proc", "/tmp")
	assert.NotNil(t, s.percent)
	assert.NotNil(t, s.used)
	assert.NotNil(t, s.readRate)
	assert.NotNil(t, s.writeRate)
	assert.NotNil(t, s.read1m)
	assert.NotNil(t, s.write1m)
}

func TestDiskSourceUpdate(t *testing.T) {
	// Use a real mount path that exists for Statfs
	dir := t.TempDir()
	procDir := t.TempDir()

	// Create a fake diskstats
	diskstats := "   8       0 sda 100 0 2000 0 200 0 4000 0 0 0 0 0 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(diskstats), 0644))

	s := NewDiskSource(procDir, dir)
	err := s.Update(context.Background())
	require.NoError(t, err)

	// Filesystem stats should be set
	assert.Greater(t, s.percent.Value(), float64(0))
	assert.Greater(t, s.used.Value(), float64(0))
	assert.NotNil(t, s.totalMetric)
}

func TestDiskSourceUpdateIO(t *testing.T) {
	dir := t.TempDir()
	procDir := t.TempDir()

	// First tick - baseline
	diskstats1 := "   8       0 sda 100 0 2000 0 200 0 4000 0 0 0 0 0 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(diskstats1), 0644))

	s := NewDiskSource(procDir, dir)
	require.NoError(t, s.Update(context.Background()))

	// Second tick - should compute deltas
	diskstats2 := "   8       0 sda 200 0 4000 0 300 0 8000 0 0 0 0 0 0 0 0 0 0\n"
	require.NoError(t, os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(diskstats2), 0644))
	require.NoError(t, s.Update(context.Background()))

	// readRate should be (4000-2000)*512 = 1024000
	assert.Equal(t, float64(2000*sectorSize), s.readRate.Value())
	// writeRate should be (8000-4000)*512 = 2048000
	assert.Equal(t, float64(4000*sectorSize), s.writeRate.Value())
}

func TestDiskSourceMultipleDiskTypes(t *testing.T) {
	dir := t.TempDir()
	procDir := t.TempDir()

	// Include physical disks and partitions (partitions should be filtered out)
	diskstats := `   8       0 sda 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
   8       1 sda1 50 0 500 0 100 0 1000 0 0 0 0 0 0 0 0 0 0
 259       0 nvme0n1 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
 252       0 vda 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
`
	require.NoError(t, os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(diskstats), 0644))

	s := NewDiskSource(procDir, dir)
	require.NoError(t, s.Update(context.Background()))

	// Second tick
	diskstats2 := `   8       0 sda 200 0 2000 0 400 0 4000 0 0 0 0 0 0 0 0 0 0
   8       1 sda1 100 0 1000 0 200 0 2000 0 0 0 0 0 0 0 0 0 0
 259       0 nvme0n1 200 0 2000 0 400 0 4000 0 0 0 0 0 0 0 0 0 0
 252       0 vda 200 0 2000 0 400 0 4000 0 0 0 0 0 0 0 0 0 0
`
	require.NoError(t, os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(diskstats2), 0644))
	require.NoError(t, s.Update(context.Background()))

	// Should sum only physical disks: sda + nvme0n1 + vda (not sda1)
	// Each has delta of 1000 sectors read, 2000 sectors write
	// Total: 3000 * 512 read, 6000 * 512 write
	assert.Equal(t, float64(3000*sectorSize), s.readRate.Value())
	assert.Equal(t, float64(6000*sectorSize), s.writeRate.Value())
}

func TestDiskSourceOneminuteAccumulation(t *testing.T) {
	dir := t.TempDir()
	procDir := t.TempDir()

	s := NewDiskSource(procDir, dir)

	// Simulate multiple ticks
	for i := 0; i < 5; i++ {
		sectors := 1000 * (i + 1)
		diskstats := "   8       0 sda 100 0 " + itoa(sectors) + " 0 200 0 " + itoa(sectors) + " 0 0 0 0 0 0 0 0 0 0\n"
		require.NoError(t, os.WriteFile(filepath.Join(procDir, "diskstats"), []byte(diskstats), 0644))
		require.NoError(t, s.Update(context.Background()))
	}

	// read1m and write1m should have accumulated deltas
	assert.Greater(t, s.read1m.Value(), float64(0))
	assert.Greater(t, s.write1m.Value(), float64(0))
}

func itoa(n int) string {
	s := ""
	if n == 0 {
		return "0"
	}
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}

func TestDiskSourceClose(t *testing.T) {
	s := NewDiskSource("/proc", "/tmp")
	assert.NoError(t, s.Close())
}

func TestDiskSourceMissingMount(t *testing.T) {
	s := NewDiskSource("/proc", "/nonexistent/mount/path")
	err := s.Update(context.Background())
	assert.Error(t, err)
}

func TestPhysicalDiskRegex(t *testing.T) {
	tests := []struct {
		name  string
		match bool
	}{
		{"sda", true},
		{"sdb", true},
		{"sda1", false},
		{"nvme0n1", true},
		{"nvme0n1p1", false},
		{"vda", true},
		{"vda1", false},
		{"loop0", false},
		{"dm-0", false},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.match, physicalDiskRegex.MatchString(tc.name), "regex mismatch for %s", tc.name)
	}
}
