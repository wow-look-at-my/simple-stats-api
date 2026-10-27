//go:build linux

package sources

import (
	"context"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// blocksOf is what `du` charges for one path.
func blocksOf(t *testing.T, path string) uint64 {
	t.Helper()
	var st unix.Stat_t
	require.NoError(t, unix.Lstat(path, &st))
	return uint64(st.Blocks) * 512
}

func volumePaths(reg *metrics.Registry) []string {
	var out []string
	for _, m := range reg.AllMetrics() {
		if strings.HasPrefix(m.Path(), "volumes/") {
			out = append(out, m.Path())
		}
	}
	return out
}

// syncVolumes runs every walk inline, so one Update both walks and the next applies.
func syncVolumes(t *testing.T, reg *metrics.Registry, root string) *VolumesSource {
	t.Helper()
	s, err := NewVolumesSource(reg, root, time.Second)
	require.NoError(t, err)
	s.spawn = func(f func()) { f() }
	s.clock = secondTicker()
	return s
}

func TestDiskUsageCountsEveryBlockOnce(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "a", "b", "c"), 0o755))
	big := filepath.Join(root, "a", "b", "c", "big")
	require.NoError(t, os.WriteFile(big, make([]byte, 1<<20), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "small"), []byte("x"), 0o644))
	require.NoError(t, os.Link(big, filepath.Join(root, "a", "hardlink")))
	require.NoError(t, os.Symlink("/nonexistent", filepath.Join(root, "dangling")))

	want := uint64(0)
	for _, p := range []string{root, filepath.Join(root, "a"), filepath.Join(root, "a", "b"), filepath.Join(root, "a", "b", "c"), big, filepath.Join(root, "small"), filepath.Join(root, "dangling")} {
		want += blocksOf(t, p)
	}

	got, err := diskUsage(root)
	require.NoError(t, err)
	assert.Equal(t, want, got, "the hard link counts once and the symlink is not followed")
}

func TestDatasetUsed(t *testing.T) {
	zfs := unix.Statfs_t{Type: zfsSuperMagic, Bsize: 4096, Blocks: 100, Bfree: 40}
	used, ok := datasetUsed(&zfs, 2, 1)
	assert.True(t, ok, "a ZFS volume on its own device is a dataset")
	assert.Equal(t, uint64(60*4096), used)

	_, ok = datasetUsed(&zfs, 1, 1)
	assert.False(t, ok, "a volume on the device of the volumes directory needs a walk")

	ext4 := unix.Statfs_t{Type: 0xef53, Bsize: 4096, Blocks: 100, Bfree: 40}
	_, ok = datasetUsed(&ext4, 2, 1)
	assert.False(t, ok, "statfs of another mount reports the whole filesystem")
}

func TestDiskUsageMissingRoot(t *testing.T) {
	_, err := diskUsage(filepath.Join(t.TempDir(), "gone"))
	assert.Error(t, err)
}

func TestDiskUsageUnreadableDirectoryFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a mode 000 directory")
	}
	root := t.TempDir()
	locked := filepath.Join(root, "locked")
	require.NoError(t, os.Mkdir(locked, 0o000))
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	_, err := diskUsage(root)
	assert.ErrorContains(t, err, "locked")
}

func TestVolumesSource(t *testing.T) {
	root := t.TempDir()
	vols := filepath.Join(root, "volumes")
	for _, name := range []string{"ws-one", "ws-two", "123"} {
		require.NoError(t, os.MkdirAll(filepath.Join(vols, name, "_data"), 0o755))
	}
	require.NoError(t, os.WriteFile(filepath.Join(vols, "ws-one", "_data", "f"), make([]byte, 64<<10), 0o644))
	// Docker keeps these beside the volumes. Neither is a volume.
	require.NoError(t, os.WriteFile(filepath.Join(vols, "metadata.db"), []byte("db"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(vols, "no-data"), 0o755))

	reg := testRegistry()
	s := syncVolumes(t, reg, root)
	assert.Empty(t, volumePaths(reg), "nothing is registered before a walk")

	require.NoError(t, s.Update(context.Background()), "the first update starts the walk")
	assert.Empty(t, volumePaths(reg))
	require.NoError(t, s.Update(context.Background()), "the second update applies it")
	assert.ElementsMatch(t, []string{"volumes/ws-one/used", "volumes/ws-two/used"}, volumePaths(reg), "an all-digit name is skipped")

	one, _ := metricValue(t, reg, "volumes/ws-one/used")
	two, _ := metricValue(t, reg, "volumes/ws-two/used")
	// Some filesystems allocate blocks after the write returns, so only the order is stable.
	assert.Greater(t, one, 0.0)
	assert.GreaterOrEqual(t, one, two)
	count, _ := metricValue(t, reg, "docker/volumes")
	assert.Equal(t, 2.0, count)
	_, ok := metricValue(t, reg, "docker/volume_scan")
	assert.True(t, ok)

	// A removed volume loses its metric on the next applied walk.
	require.NoError(t, os.RemoveAll(filepath.Join(vols, "ws-two")))
	require.NoError(t, s.Update(context.Background()), "this applies the walk from before the removal")
	require.NoError(t, s.Update(context.Background()))
	assert.ElementsMatch(t, []string{"volumes/ws-one/used"}, volumePaths(reg))

	// An unreadable volumes directory removes the whole category.
	require.NoError(t, os.RemoveAll(vols))
	require.NoError(t, s.Update(context.Background()))
	assert.Error(t, s.Update(context.Background()))
	assert.Empty(t, volumePaths(reg))
	_, ok = metricValue(t, reg, "docker/volumes")
	assert.False(t, ok)
}

func TestVolumesSourceWalksOnlyWhenDue(t *testing.T) {
	reg := testRegistry()
	s, err := NewVolumesSource(reg, t.TempDir(), time.Minute)
	require.NoError(t, err)
	var walks int
	s.spawn = func(f func()) { walks++; f() }
	now := time.Unix(0, 0)
	s.clock = func() time.Time { return now }

	s.Update(context.Background())
	s.Update(context.Background())
	assert.Equal(t, 1, walks, "a walk that ended under a minute ago is not repeated")
	now = now.Add(time.Minute)
	s.Update(context.Background())
	assert.Equal(t, 2, walks)
}

// A walk that takes longer than the interval must not start again at once.
func TestVolumesSourceWaitsAfterASlowWalk(t *testing.T) {
	reg := testRegistry()
	s, err := NewVolumesSource(reg, t.TempDir(), time.Minute)
	require.NoError(t, err)
	now := time.Unix(0, 0)
	s.clock = func() time.Time { return now }
	var walks int
	s.spawn = func(f func()) {
		walks++
		now = now.Add(2 * time.Minute)
		f()
	}

	s.Update(context.Background())
	now = now.Add(30 * time.Second)
	s.Update(context.Background())
	assert.Equal(t, 1, walks, "the interval counts from the end of the walk")
	now = now.Add(30 * time.Second)
	s.Update(context.Background())
	assert.Equal(t, 2, walks)
}

func TestVolumesSourceRejectsZeroInterval(t *testing.T) {
	_, err := NewVolumesSource(testRegistry(), t.TempDir(), 0)
	assert.Error(t, err)
}

func TestVolumesSourceReportsAFailedVolume(t *testing.T) {
	reg := testRegistry()
	s := syncVolumes(t, reg, t.TempDir())
	s.done = &volumeWalk{sizes: map[string]uint64{"ok": 10}, failed: map[string]error{"bad": os.ErrPermission}}
	err := s.apply()
	assert.ErrorContains(t, err, "bad")
	assert.ElementsMatch(t, []string{"volumes/ok/used"}, volumePaths(reg))
	count, _ := metricValue(t, reg, "docker/volumes")
	assert.Equal(t, 2.0, count)
	assert.NoError(t, s.Close())
}
