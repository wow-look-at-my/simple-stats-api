//go:build linux

package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// blocksOf is what `du` charges for one path.
func blocksOf(t *testing.T, path string) uint64 {
	t.Helper()
	var st unix.Stat_t
	require.NoError(t, unix.Lstat(path, &st))
	return uint64(st.Blocks) * 512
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

	for _, threads := range []int{1, 4} {
		got, err := diskUsage(context.Background(), root, threads)
		require.NoError(t, err)
		assert.Equal(t, want, got, "threads=%d: the hard link counts once and the symlink is not followed", threads)
	}
}

func TestDiskUsageStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := diskUsage(ctx, t.TempDir(), 1)
	assert.ErrorIs(t, err, context.Canceled)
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

func TestDatasetUsageOfAPlainDirectory(t *testing.T) {
	root := t.TempDir()
	var st unix.Stat_t
	require.NoError(t, unix.Stat(root, &st))
	_, ok, err := datasetUsage(root, uint64(st.Dev))
	require.NoError(t, err)
	assert.False(t, ok)
	_, _, err = datasetUsage(filepath.Join(root, "gone"), 0)
	assert.Error(t, err)
}

func TestDiskUsageMissingRoot(t *testing.T) {
	_, err := diskUsage(context.Background(), filepath.Join(t.TempDir(), "gone"), 1)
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
	_, err := diskUsage(context.Background(), root, 1)
	assert.ErrorContains(t, err, "1 directories and 0 entries could not be read")
}
