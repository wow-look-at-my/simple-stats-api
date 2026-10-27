//go:build linux

// The size of one volume: a ZFS dataset check, else a du walk.

package sources

import (
	"context"
	"fmt"
	"os"

	"github.com/wow-look-at-my/go-containers/set"
	fstree "github.com/wow-look-at-my/go-fs-tree-fast"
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

// duSink sums the allocated blocks of a walk, as `du -s` does. A file with
// several hard links counts once.
type duSink struct {
	total uint64
	links set.Set[[2]uint64]
}

func (s *duSink) AddDir(_ string, entries []fstree.Entry) {
	for _, e := range entries {
		if !e.Stat.Valid {
			continue
		}
		if e.Stat.Nlink > 1 && !e.IsDir && !s.links.Add([2]uint64{e.Stat.Dev, e.Stat.Ino}) {
			continue
		}
		s.total += e.Stat.Blocks
	}
}

// diskUsage walks root with the given number of idle-priority threads. A
// directory or file it cannot read fails the result, because a partial sum
// reads as a real size.
func diskUsage(ctx context.Context, root string, workers int) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Lstat(root, &st); err != nil {
		return 0, err
	}
	sink := &duSink{total: uint64(st.Blocks) * 512, links: set.New[[2]uint64]()}
	stats, err := fstree.Walk(ctx, sink, []string{root}, fstree.Options{Stat: true, Background: true, Workers: workers})
	if err != nil {
		return 0, err
	}
	if stats.Errors > 0 || stats.StatErrors > 0 {
		return 0, fmt.Errorf("%s: %d directories and %d entries could not be read", root, stats.Errors, stats.StatErrors)
	}
	return sink.total, nil
}
