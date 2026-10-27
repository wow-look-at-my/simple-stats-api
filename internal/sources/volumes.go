//go:build linux

// VolumesSource sizes each Docker volume with one serial walk, as `du -s` does.

package sources

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wow-look-at-my/go-containers/set"
	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
	"github.com/wow-look-at-my/simple-stats-api/internal/priority"
)

// DefaultVolumeDiskInterval is the pause between the end of one pass over the volumes and the start of the next.
const DefaultVolumeDiskInterval = 5 * time.Minute

// VolumesSource reports the disk use of each Docker volume under the data root.
// One worker goroutine, locked to one OS thread, does all the walks. It sizes
// the volumes one at a time and publishes each size when it is done. More files
// make a pass slower. They never add a thread.
type VolumesSource struct {
	reg      *metrics.Registry
	dir      string
	interval time.Duration
	spawn    func(func())
	sleep    func(time.Duration) bool
	lower    func() error

	used  map[string]*metrics.VariableMetric
	count *metrics.VariableMetric
	took  *metrics.VariableMetric

	start  sync.Once
	closer sync.Once
	stop   chan struct{}

	mu      sync.Mutex
	pending []volumeEvent
	dead    error // set when the worker could not start; every tick reports it
}

// volumeEvent is one result from the worker that a tick has not applied yet.
// A pass end carries the names the pass saw.
type volumeEvent struct {
	name string
	size uint64
	err  error

	passEnd bool
	seen    set.Set[string]
	took    time.Duration
	passErr error
}

// NewVolumesSource reads the volumes under root/volumes. It registers nothing
// until the worker sizes the first volume.
func NewVolumesSource(reg *metrics.Registry, root string, interval time.Duration) (*VolumesSource, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("volume disk interval must be positive, got %s", interval)
	}
	s := &VolumesSource{
		reg:      reg,
		dir:      filepath.Join(root, "volumes"),
		interval: interval,
		spawn:    func(f func()) { go f() },
		lower:    priority.Background,
		used:     map[string]*metrics.VariableMetric{},
		stop:     make(chan struct{}),
	}
	s.sleep = s.wait
	return s, nil
}

// Update starts the worker on the first tick and applies what it reported since.
func (s *VolumesSource) Update(_ context.Context) error {
	s.start.Do(func() { s.spawn(s.run) })
	return s.apply()
}

// run is the worker. It does a pass, waits the interval, and repeats until Close.
// It holds its thread and never unlocks it: the runtime then destroys the
// thread when run returns, so the idle priority never reaches other goroutines.
func (s *VolumesSource) run() {
	runtime.LockOSThread()
	if err := s.lower(); err != nil {
		s.mu.Lock()
		s.dead = fmt.Errorf("volumes: walker not started, it cannot lower its priority: %w", err)
		s.mu.Unlock()
		return
	}
	for {
		s.pass()
		if !s.sleep(s.interval) {
			return
		}
	}
}

// wait sleeps for d, and returns false when Close stops the worker first.
func (s *VolumesSource) wait(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-s.stop:
		return false
	}
}

func (s *VolumesSource) post(e volumeEvent) {
	s.mu.Lock()
	s.pending = append(s.pending, e)
	s.mu.Unlock()
}

// pass sizes every volume in the directory, one after the other, and posts
// each result as soon as it has it.
func (s *VolumesSource) pass() {
	start := time.Now()
	var root unix.Stat_t
	if err := unix.Stat(s.dir, &root); err != nil {
		s.post(volumeEvent{passEnd: true, passErr: err})
		return
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		s.post(volumeEvent{passEnd: true, passErr: err})
		return
	}
	seen := set.New[string]()
	for _, e := range entries {
		data := filepath.Join(s.dir, e.Name(), "_data")
		if !e.IsDir() || !isDir(data) {
			continue
		}
		name := e.Name()
		if !validSegment(name) {
			log.Printf("volumes: %q skipped: its name cannot be a metric path segment", name)
			continue
		}
		seen.Add(name)
		size, err := volumeUsage(data, uint64(root.Dev))
		s.post(volumeEvent{name: name, size: size, err: err})
	}
	s.post(volumeEvent{passEnd: true, seen: seen, took: time.Since(start)})
}

// apply feeds the worker's results in order. A volume the worker could not
// size loses its metric, because its last size would read as live.
func (s *VolumesSource) apply() error {
	s.mu.Lock()
	events := s.pending
	s.pending = nil
	dead := s.dead
	s.mu.Unlock()
	if dead != nil {
		return dead
	}
	var msgs []string
	for _, e := range events {
		switch {
		case e.passErr != nil:
			s.reg.RemovePrefix(strings.TrimSuffix(client.VolumesPrefix, "/"))
			s.reg.RemovePrefix(client.DockerVolumes)
			s.reg.RemovePrefix(client.DockerVolumeScan)
			s.used, s.count, s.took = map[string]*metrics.VariableMetric{}, nil, nil
			msgs = append(msgs, e.passErr.Error())
		case e.passEnd:
			for name := range s.used {
				if !e.seen.Contains(name) {
					s.reg.RemovePrefix(client.VolumePrefix(name))
					delete(s.used, name)
				}
			}
			if s.count == nil {
				s.count = s.reg.NewVariable(client.DockerVolumes, metrics.ValueTypeCount, nil).
					WithDescription("Docker volumes under the data root")
				s.took = s.reg.NewVariable(client.DockerVolumeScan, metrics.ValueTypeSeconds, nil).
					WithDescription("Time the last pass over every volume took")
			}
			s.count.UpdateValue(float64(e.seen.Len()))
			s.took.UpdateValue(e.took.Seconds())
		case e.err != nil:
			if _, ok := s.used[e.name]; ok {
				s.reg.RemovePrefix(client.VolumePrefix(e.name))
				delete(s.used, e.name)
			}
			msgs = append(msgs, e.name+": "+e.err.Error())
		default:
			m, ok := s.used[e.name]
			if !ok {
				m = s.reg.NewVariable(client.VolumeUsed(e.name), metrics.ValueTypeBytes, nil).
					WithDescription("Disk space the volume takes")
				s.used[e.name] = m
			}
			m.UpdateValue(float64(e.size))
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	sort.Strings(msgs)
	return fmt.Errorf("volumes: %s", strings.Join(msgs, "; "))
}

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

// volumeUsage reads a dataset's usage from ZFS, and walks the files otherwise.
func volumeUsage(data string, volumesDev uint64) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Stat(data, &st); err != nil {
		return 0, err
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(data, &fs); err != nil {
		return 0, err
	}
	if used, ok := datasetUsed(&fs, uint64(st.Dev), volumesDev); ok {
		return used, nil
	}
	return diskUsage(data)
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

// Close stops the worker after its current pass.
func (s *VolumesSource) Close() error {
	s.closer.Do(func() { close(s.stop) })
	return nil
}
