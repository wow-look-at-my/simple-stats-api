//go:build linux

// zfsSuperMagic is the statfs f_type of a ZFS dataset.

package sources

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/wow-look-at-my/go-containers/set"
	"golang.org/x/sys/unix"
)

// zfsSuperMagic is the statfs f_type of a ZFS dataset.
const zfsSuperMagic = 0x2fc12fc1

// datasetUsed gives the used bytes of a volume that is its own ZFS dataset.
// ZFS reports a dataset's own usage through statfs, so no walk is necessary.
func datasetUsed(st *unix.Statfs_t, dataDev, volumesDev uint64) (uint64, bool) {
	if st.Type != zfsSuperMagic || dataDev == volumesDev || st.Bfree > st.Blocks {
		return 0, false
	}
	return (st.Blocks - st.Bfree) * uint64(st.Bsize), true
}

// datasetUsage reads the size of a volume from ZFS. It reports false for a
// volume that needs a walk.
func datasetUsage(data string, volumesDev uint64) (uint64, bool, error) {
	var st unix.Stat_t
	if err := unix.Stat(data, &st); err != nil {
		return 0, false, err
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(data, &fs); err != nil {
		return 0, false, err
	}
	used, ok := datasetUsed(&fs, uint64(st.Dev), volumesDev)
	return used, ok, nil
}

func isDir(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir()
}

// usageWalk sums the allocated blocks under one root, as `du -s` does. A file
// with several hard links counts once.
type usageWalk struct {
	total uint64
	links set.Set[[2]uint64]
	err   error
}

// diskUsage walks root on the calling goroutine.
func diskUsage(root string) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Lstat(root, &st); err != nil {
		return 0, err
	}
	w := &usageWalk{links: set.New[[2]uint64]()}
	w.add(&st)
	w.dir(root)
	if w.err != nil {
		return 0, w.err
	}
	return w.total, nil
}

func (w *usageWalk) add(st *unix.Stat_t) {
	if uint64(st.Nlink) > 1 && st.Mode&unix.S_IFMT != unix.S_IFDIR {
		if !w.links.Add([2]uint64{uint64(st.Dev), st.Ino}) {
			return
		}
	}
	w.total += uint64(st.Blocks) * 512
}

func (w *usageWalk) fail(path string, err error) {
	// A file that a container deletes during the walk is not an error.
	if errors.Is(err, unix.ENOENT) {
		return
	}
	if w.err == nil {
		w.err = fmt.Errorf("%s: %w", path, err)
	}
}

// dir stats each entry relative to the open directory, which skips a path
// lookup per file. It closes the directory before it descends, so the open
// files stay bounded by the depth.
func (w *usageWalk) dir(path string) {
	f, err := os.Open(path)
	if err != nil {
		w.fail(path, err)
		return
	}
	names, err := f.Readdirnames(-1)
	if err != nil {
		f.Close()
		w.fail(path, err)
		return
	}
	fd := int(f.Fd())
	var subdirs []string
	for _, n := range names {
		var st unix.Stat_t
		if err := unix.Fstatat(fd, n, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			w.fail(filepath.Join(path, n), err)
			continue
		}
		w.add(&st)
		if st.Mode&unix.S_IFMT == unix.S_IFDIR {
			subdirs = append(subdirs, filepath.Join(path, n))
		}
	}
	f.Close()
	for _, sub := range subdirs {
		w.dir(sub)
	}
}
