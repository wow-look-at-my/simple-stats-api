//go:build linux

// VolumesSource sizes each Docker volume with a parallel walk, as `du -s` does.

package sources

import (
	"context"
	"errors"
	"fmt"
	"golang.org/x/sys/unix"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wow-look-at-my/go-containers/set"
	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// DefaultVolumeDiskInterval is how often the volume sizes refresh.
const DefaultVolumeDiskInterval = 60 * time.Second

// volumeWalkWorkers is above the core count: a walk waits on the disk.
const volumeWalkWorkers = 32

// VolumesSource reports the disk use of each Docker volume under the data root.
// A walk of a large volume is slow. It runs in the background every interval,
// and a tick applies the newest finished walk.
type VolumesSource struct {
	reg      *metrics.Registry
	dir      string
	interval time.Duration
	workers  int
	spawn    func(func())
	clock    func() time.Time

	used  map[string]*metrics.VariableMetric
	count *metrics.VariableMetric
	took  *metrics.VariableMetric

	mu      sync.Mutex
	busy    bool
	started time.Time
	done    *volumeWalk
}

// volumeWalk is one finished walk of the volumes directory, not yet applied.
type volumeWalk struct {
	sizes  map[string]uint64
	failed map[string]error
	took   time.Duration
	err    error
}

// NewVolumesSource reads the volumes under root/volumes. It registers nothing
// until the first walk finishes.
func NewVolumesSource(reg *metrics.Registry, root string, interval time.Duration) (*VolumesSource, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("volume disk interval must be positive, got %s", interval)
	}
	return &VolumesSource{
		reg:      reg,
		dir:      filepath.Join(root, "volumes"),
		interval: interval,
		workers:  volumeWalkWorkers,
		spawn:    func(f func()) { go f() },
		clock:    time.Now,
		used:     map[string]*metrics.VariableMetric{},
	}, nil
}

// Update applies the newest finished walk and starts the next one when it is due.
func (s *VolumesSource) Update(_ context.Context) error {
	err := s.apply()
	s.startWalk()
	return err
}

func (s *VolumesSource) startWalk() {
	now := s.clock()
	s.mu.Lock()
	due := !s.busy && (s.started.IsZero() || now.Sub(s.started) >= s.interval)
	if due {
		s.busy, s.started = true, now
	}
	s.mu.Unlock()
	if !due {
		return
	}
	s.spawn(func() {
		w := walkVolumes(s.dir, s.workers)
		s.mu.Lock()
		s.done = &w
		s.busy = false
		s.mu.Unlock()
	})
}

// apply feeds one finished walk. A volume the walk could not size loses its
// metric, because its last size would read as live.
func (s *VolumesSource) apply() error {
	s.mu.Lock()
	w := s.done
	s.done = nil
	s.mu.Unlock()
	if w == nil {
		return nil
	}
	if w.err != nil {
		s.reg.RemovePrefix(strings.TrimSuffix(client.VolumesPrefix, "/"))
		s.reg.RemovePrefix(client.DockerVolumes)
		s.reg.RemovePrefix(client.DockerVolumeScan)
		s.used, s.count, s.took = map[string]*metrics.VariableMetric{}, nil, nil
		return fmt.Errorf("volumes: %w", w.err)
	}
	if s.count == nil {
		s.count = s.reg.NewVariable(client.DockerVolumes, metrics.ValueTypeCount, nil).
			WithDescription("Docker volumes under the data root")
		s.took = s.reg.NewVariable(client.DockerVolumeScan, metrics.ValueTypeSeconds, nil).
			WithDescription("Time the last walk of every volume took")
	}
	s.count.UpdateValue(float64(len(w.sizes) + len(w.failed)))
	s.took.UpdateValue(w.took.Seconds())
	for name := range s.used {
		if _, ok := w.sizes[name]; !ok {
			s.reg.RemovePrefix(client.VolumePrefix(name))
			delete(s.used, name)
		}
	}
	for name, size := range w.sizes {
		m, ok := s.used[name]
		if !ok {
			m = s.reg.NewVariable(client.VolumeUsed(name), metrics.ValueTypeBytes, nil).
				WithDescription("Disk space the volume's files take")
			s.used[name] = m
		}
		m.UpdateValue(float64(size))
	}
	if len(w.failed) == 0 {
		return nil
	}
	msgs := make([]string, 0, len(w.failed))
	for name, err := range w.failed {
		msgs = append(msgs, name+": "+err.Error())
	}
	sort.Strings(msgs)
	return fmt.Errorf("volumes: %s", strings.Join(msgs, "; "))
}

// walkVolumes sizes every volume in dir at the same time. The workers bound is
// shared, so one large volume cannot hold up the others.
func walkVolumes(dir string, workers int) volumeWalk {
	start := time.Now()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return volumeWalk{err: err}
	}
	out := volumeWalk{sizes: map[string]uint64{}, failed: map[string]error{}}
	sem := make(chan struct{}, workers)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, e := range entries {
		data := filepath.Join(dir, e.Name(), "_data")
		if !e.IsDir() || !isDir(data) {
			continue
		}
		name := e.Name()
		if !validSegment(name) {
			log.Printf("volumes: %q skipped: its name cannot be a metric path segment", name)
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			size, err := diskUsage(data, sem)
			mu.Lock()
			if err != nil {
				out.failed[name] = err
			} else {
				out.sizes[name] = size
			}
			mu.Unlock()
		}()
	}
	wg.Wait()
	out.took = time.Since(start)
	return out
}

func isDir(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.IsDir()
}

// usageWalk sums the allocated blocks under one root, as `du -s` does. A file
// with several hard links counts once.
type usageWalk struct {
	sem   chan struct{}
	wg    sync.WaitGroup
	total atomic.Uint64

	mu    sync.Mutex
	links set.Set[[2]uint64]
	err   error
}

// diskUsage walks root. Directories go to new goroutines while sem has room,
// and the caller reads them itself when it is full.
func diskUsage(root string, sem chan struct{}) (uint64, error) {
	var st unix.Stat_t
	if err := unix.Lstat(root, &st); err != nil {
		return 0, err
	}
	w := &usageWalk{sem: sem, links: set.New[[2]uint64]()}
	w.add(&st)
	w.dir(root)
	w.wg.Wait()
	if w.err != nil {
		return 0, w.err
	}
	return w.total.Load(), nil
}

func (w *usageWalk) add(st *unix.Stat_t) {
	if uint64(st.Nlink) > 1 && st.Mode&unix.S_IFMT != unix.S_IFDIR {
		key := [2]uint64{uint64(st.Dev), st.Ino}
		w.mu.Lock()
		first := w.links.Add(key)
		w.mu.Unlock()
		if !first {
			return
		}
	}
	w.total.Add(uint64(st.Blocks) * 512)
}

func (w *usageWalk) fail(path string, err error) {
	// A file that a container deletes during the walk is not an error.
	if errors.Is(err, unix.ENOENT) {
		return
	}
	w.mu.Lock()
	if w.err == nil {
		w.err = fmt.Errorf("%s: %w", path, err)
	}
	w.mu.Unlock()
}

// dir stats each entry relative to the open directory, which skips a path
// lookup per file. It closes the directory before it descends, so the open
// files stay bounded by the depth times the workers.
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
		select {
		case w.sem <- struct{}{}:
			w.wg.Add(1)
			go func(p string) {
				defer func() { <-w.sem; w.wg.Done() }()
				w.dir(p)
			}(sub)
		default:
			w.dir(sub)
		}
	}
}

func (s *VolumesSource) Close() error { return nil }
