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
	"github.com/wow-look-at-my/go-containers/set"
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

// syncVolumes never starts the worker. The test runs each pass itself.
func syncVolumes(t *testing.T, reg *metrics.Registry, root string) *VolumesSource {
	t.Helper()
	s, err := NewVolumesSource(reg, root, time.Second)
	require.NoError(t, err)
	s.spawn = func(func()) {}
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

	require.NoError(t, s.Update(context.Background()))
	assert.Empty(t, volumePaths(reg))
	s.pass()
	require.NoError(t, s.Update(context.Background()), "the update applies the pass")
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

	// A removed volume loses its metric at the end of the next pass.
	require.NoError(t, os.RemoveAll(filepath.Join(vols, "ws-two")))
	s.pass()
	require.NoError(t, s.Update(context.Background()))
	assert.ElementsMatch(t, []string{"volumes/ws-one/used"}, volumePaths(reg))

	// An unreadable volumes directory removes the whole category.
	require.NoError(t, os.RemoveAll(vols))
	s.pass()
	assert.Error(t, s.Update(context.Background()))
	assert.Empty(t, volumePaths(reg))
	_, ok = metricValue(t, reg, "docker/volumes")
	assert.False(t, ok)
}

// Only one worker ever walks: every Update after the first starts nothing.
func TestVolumesSourceStartsOneWorker(t *testing.T) {
	s := syncVolumes(t, testRegistry(), t.TempDir())
	var spawns int
	s.spawn = func(func()) { spawns++ }
	for i := 0; i < 3; i++ {
		s.Update(context.Background())
	}
	assert.Equal(t, 1, spawns)
}

// The worker waits the full interval after each pass, and stops on Close.
func TestVolumesSourceWorkerLoop(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "volumes", "ws", "_data"), 0o755))
	reg := testRegistry()
	s, err := NewVolumesSource(reg, root, time.Minute)
	require.NoError(t, err)
	var lowered bool
	s.lower = func() error { lowered = true; return nil }
	var waits []time.Duration
	s.sleep = func(d time.Duration) bool {
		waits = append(waits, d)
		return len(waits) < 2
	}
	done := make(chan struct{})
	go func() { s.run(); close(done) }()
	<-done

	assert.True(t, lowered, "the worker lowers its priority before it walks")
	assert.Equal(t, []time.Duration{time.Minute, time.Minute}, waits, "each pass is followed by the interval")
	require.NoError(t, s.Update(context.Background()))
	assert.ElementsMatch(t, []string{"volumes/ws/used"}, volumePaths(reg))
}

// Close ends the wait between passes at once.
func TestVolumesSourceCloseStopsTheWait(t *testing.T) {
	s := syncVolumes(t, testRegistry(), t.TempDir())
	require.NoError(t, s.Close())
	require.NoError(t, s.Close(), "a second Close is safe")
	assert.False(t, s.wait(time.Hour))
}

// A worker that cannot lower its priority does not walk, and every tick says so.
func TestVolumesSourceRefusesToWalkAtNormalPriority(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(root, "volumes", "ws", "_data"), 0o755))
	reg := testRegistry()
	s := syncVolumes(t, reg, root)
	s.lower = func() error { return os.ErrPermission }
	done := make(chan struct{})
	s.spawn = func(f func()) { go func() { f(); close(done) }() }
	s.Update(context.Background())
	<-done
	for i := 0; i < 2; i++ {
		assert.ErrorContains(t, s.Update(context.Background()), "cannot lower its priority")
	}
	assert.Empty(t, volumePaths(reg))
}

func TestVolumesSourceRejectsZeroInterval(t *testing.T) {
	_, err := NewVolumesSource(testRegistry(), t.TempDir(), 0)
	assert.Error(t, err)
}

func TestVolumesSourceReportsAFailedVolume(t *testing.T) {
	reg := testRegistry()
	s := syncVolumes(t, reg, t.TempDir())
	s.post(volumeEvent{name: "ok", size: 10})
	s.post(volumeEvent{name: "bad", err: os.ErrPermission})
	s.post(volumeEvent{passEnd: true, seen: set.Of("ok", "bad")})
	err := s.apply()
	assert.ErrorContains(t, err, "bad")
	assert.ElementsMatch(t, []string{"volumes/ok/used"}, volumePaths(reg))
	count, _ := metricValue(t, reg, "docker/volumes")
	assert.Equal(t, 2.0, count)
	assert.NoError(t, s.Close())
}
