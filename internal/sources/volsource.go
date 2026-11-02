//go:build linux

// VolumesSource sizes each Docker volume at idle priority.

package sources

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wow-look-at-my/go-containers/set"
	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
	"github.com/wow-look-at-my/simple-stats-api/internal/priority"
	"golang.org/x/sys/unix"
)

// DefaultVolumeDiskInterval is the target time between sizings of one volume.
const DefaultVolumeDiskInterval = 5 * time.Minute

// volumeDriftInterval is the longest a watched volume goes without a walk, so a change the watch missed still shows up.
const volumeDriftInterval = 24 * time.Hour

// walkDuty caps the walks at 1/walkDuty of one CPU.
const walkDuty = 20

// volumeWatcher tells which volume changed. Covers reports whether the
// watch sees every change in a volume.
type volumeWatcher interface {
	Close() error
	Covers(name string) bool
}

// watchFunc starts a fanotify watch. It is a field so a test can replace it.
type watchFunc func(dir string, paths []string, mark func(string), all func(), lower func() error) (volumeWatcher, error)

// inotifyFunc starts the inotify watch that replaces a denied fanotify watch.
type inotifyFunc func(dir string, mark func(string), all func(), lower func() error) (volumeWatcher, error)

// VolumesSource reports the disk use of each Docker volume under the data
// root.
type VolumesSource struct {
	reg      *metrics.Registry
	dir      string
	interval time.Duration
	spawn    func(func())
	lower    func() error
	clock    func() time.Time
	cpu      func() time.Duration
	watch    watchFunc
	inotify  inotifyFunc

	used  map[string]*metrics.VariableMetric
	count *metrics.VariableMetric
	took  *metrics.VariableMetric

	start   sync.Once
	stopped sync.Once
	stop    chan struct{}
	wake    chan struct{}
	ctx     context.Context // ends on Close, which stops a walk in progress
	cancel  context.CancelFunc

	mu         sync.Mutex
	pending    []volumeEvent
	dead       error // set when the worker could not start; every tick reports it
	vols       map[string]*volState
	watcher    volumeWatcher // nil without a watch
	volumesDev uint64
}

// volState is the schedule of one volume.
type volState struct {
	last    time.Time // start of the last sizing, zero before the first
	dirty   bool      // the watch saw a change since last
	busy    bool      // a walker has it now
	dataset bool      // the last sizing came from ZFS
}

// volumeEvent is one result that a tick has not applied yet.
type volumeEvent struct {
	name string
	size uint64
	err  error
	took time.Duration

	removed  bool
	count    int
	hasCount bool
	passErr  error
}

// NewVolumesSource reads the volumes under root/volumes. It registers nothing
// until the worker sizes the first volume.
func NewVolumesSource(reg *metrics.Registry, root string, interval time.Duration) (*VolumesSource, error) {
	if interval <= 0 {
		return nil, fmt.Errorf("volume disk interval must be positive, got %s", interval)
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &VolumesSource{
		reg:      reg,
		dir:      filepath.Clean(filepath.Join(root, "volumes")),
		interval: interval,
		spawn:    func(f func()) { go f() },
		lower:    priority.Background,
		clock:    time.Now,
		cpu:      processCPU,
		watch: func(dir string, paths []string, mark func(string), all func(), lower func() error) (volumeWatcher, error) {
			return watchVolumes(dir, paths, mark, all, lower)
		},
		inotify: func(dir string, mark func(string), all func(), lower func() error) (volumeWatcher, error) {
			return watchInotify(dir, mark, all, lower)
		},
		used:   map[string]*metrics.VariableMetric{},
		ctx:    ctx,
		cancel: cancel,
		stop:   make(chan struct{}),
		wake:   make(chan struct{}, 1),
		vols:   map[string]*volState{},
	}, nil
}

// Update starts the worker on the first tick and applies what it reported since.
func (s *VolumesSource) Update(_ context.Context) error {
	s.start.Do(func() { s.spawn(s.run) })
	return s.apply()
}

func (s *VolumesSource) fail(err error) {
	s.mu.Lock()
	if s.dead == nil {
		s.dead = err
	}
	s.mu.Unlock()
}

func (s *VolumesSource) post(e volumeEvent) {
	s.mu.Lock()
	s.pending = append(s.pending, e)
	s.mu.Unlock()
}

func (s *VolumesSource) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// markDirty records a change in one volume. An unknown name or "" is a change
// in the volumes directory, so the scheduler reads it again.
func (s *VolumesSource) markDirty(name string) {
	s.mu.Lock()
	if v, ok := s.vols[name]; ok {
		if v.dirty {
			s.mu.Unlock()
			return
		}
		v.dirty = true
	}
	s.mu.Unlock()
	s.poke()
}

// markAll runs when the watch lost events: any volume can be stale.
func (s *VolumesSource) markAll() {
	s.mu.Lock()
	for _, v := range s.vols {
		v.dirty = true
	}
	s.mu.Unlock()
	s.poke()
}

// run is the scheduler. It holds its thread and never unlocks it: the runtime
// then destroys the thread when run returns, so the idle priority never
// reaches other goroutines.
func (s *VolumesSource) run() {
	runtime.LockOSThread()
	if err := s.lower(); err != nil {
		s.fail(fmt.Errorf("volumes: not sized, the scheduler cannot lower its priority: %w", err))
		return
	}
	threads := 1
	if w := s.startWatch(); w != nil {
		defer w.Close()
		threads = runtime.NumCPU()
	}
	jobs := make(chan string)
	var wg sync.WaitGroup
	wg.Add(1)
	go s.walker(jobs, threads, &wg)
	defer func() {
		close(jobs)
		wg.Wait()
	}()
	for {
		if err := s.refresh(); err != nil {
			s.post(volumeEvent{passErr: err})
			if !s.sleep(s.interval) {
				return
			}
			continue
		}
		name, wait := s.next(s.clock())
		if name == "" {
			if !s.sleep(wait) {
				return
			}
			continue
		}
		if !s.size(name, jobs) {
			return
		}
	}
}

// startWatch starts a fanotify watch, else an inotify watch. It returns nil
// when neither starts, and the log says why.
func (s *VolumesSource) startWatch() volumeWatcher {
	w, err := s.startFanotify()
	if err != nil {
		log.Printf("volumes: no fanotify watch (%v).%s An inotify watch, one per directory, takes its place.", err, capsHint(err))
		if w, err = s.inotify(s.dir, s.markDirty, s.markAll, s.lower); err != nil {
			log.Printf("ERROR: volumes: no filesystem watch (%v). One idle-priority thread walks each volume about every %s, with at most 1/%d of one CPU.", err, s.interval, walkDuty)
			return nil
		}
	}
	s.mu.Lock()
	s.watcher = w
	s.mu.Unlock()
	return w
}

// startFanotify marks the filesystem of the volumes directory and of each
// volume on another device that is not a ZFS dataset.
func (s *VolumesSource) startFanotify() (volumeWatcher, error) {
	var root unix.Stat_t
	if err := unix.Stat(s.dir, &root); err != nil {
		return nil, err
	}
	paths := []string{s.dir}
	devs := set.Of(uint64(root.Dev))
	entries, _ := os.ReadDir(s.dir)
	for _, e := range entries {
		data := filepath.Join(s.dir, e.Name(), "_data")
		var st unix.Stat_t
		if unix.Stat(data, &st) != nil || devs.Contains(uint64(st.Dev)) {
			continue
		}
		if _, ds, err := datasetUsage(data, uint64(root.Dev)); err != nil || ds {
			continue
		}
		devs.Add(uint64(st.Dev))
		paths = append(paths, data)
	}
	w, err := s.watch(s.dir, paths, s.markDirty, s.markAll, s.lower)
	if err != nil {
		return nil, err
	}
	log.Printf("volumes: fanotify watch on %d filesystem(s). A changed volume is walked at most every %s, a quiet one every %s, with at most 1/%d of one CPU.", len(paths), s.interval, volumeDriftInterval, walkDuty)
	return w, nil
}

// watchCaps are the capabilities a fanotify watch needs, by number.
var watchCaps = []struct {
	bit  uint
	name string
}{{21, "SYS_ADMIN"}, {2, "DAC_READ_SEARCH"}}

// capsHint names the capability a denied fanotify watch needs, when it can.
func capsHint(err error) string {
	status, _ := os.ReadFile("/proc/self/status")
	if missing := missingCaps(string(status)); len(missing) > 0 {
		return fmt.Sprintf(" For one mark per filesystem, add cap_add: [%s].", strings.Join(missing, ", "))
	}
	if errors.Is(err, unix.EPERM) {
		return " The container has the capabilities, so a user namespace or a security profile denies fanotify."
	}
	return ""
}

// missingCaps gives the watchCaps that a /proc/<pid>/status text does not
// have in CapEff. It gives nil when the text cannot tell.
func missingCaps(status string) []string {
	for _, line := range strings.Split(status, "\n") {
		hex, ok := strings.CutPrefix(line, "CapEff:")
		if !ok {
			continue
		}
		eff, err := strconv.ParseUint(strings.TrimSpace(hex), 16, 64)
		if err != nil {
			return nil
		}
		var out []string
		for _, c := range watchCaps {
			if eff&(1<<c.bit) == 0 {
				out = append(out, c.name)
			}
		}
		return out
	}
	return nil
}

// refresh reads the volumes directory. It adds new volumes and drops the
// ones that are gone.
func (s *VolumesSource) refresh() error {
	var root unix.Stat_t
	if err := unix.Stat(s.dir, &root); err != nil {
		return err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return err
	}
	seen := set.New[string]()
	for _, e := range entries {
		if !e.IsDir() || !isDir(filepath.Join(s.dir, e.Name(), "_data")) || !validSegment(e.Name()) {
			continue
		}
		seen.Add(e.Name())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.volumesDev = uint64(root.Dev)
	for name := range seen.All() {
		if _, ok := s.vols[name]; !ok {
			s.vols[name] = &volState{}
		}
	}
	for name := range s.vols {
		if !seen.Contains(name) {
			delete(s.vols, name)
			s.pending = append(s.pending, volumeEvent{name: name, removed: true})
		}
	}
	s.pending = append(s.pending, volumeEvent{count: seen.Len(), hasCount: true})
	return nil
}

// dueAt is when a volume should be sized next. The caller holds s.mu.
func (s *VolumesSource) dueAt(name string, v *volState) time.Time {
	switch {
	case v.last.IsZero():
		return time.Time{}
	case v.dataset || s.watcher == nil || !s.watcher.Covers(name) || v.dirty:
		return v.last.Add(s.interval)
	default:
		return v.last.Add(volumeDriftInterval)
	}
}

// next gives the most overdue volume that no walker has. With none due, it
// gives the time until the next one, at most one interval, so a new volume
// waits no longer than that.
func (s *VolumesSource) next(now time.Time) (string, time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	best, bestDue := "", time.Time{}
	wait := s.interval
	for name, v := range s.vols {
		if v.busy {
			continue
		}
		due := s.dueAt(name, v)
		if due.After(now) {
			wait = min(wait, due.Sub(now))
			continue
		}
		if best == "" || due.Before(bestDue) || (due.Equal(bestDue) && name < best) {
			best, bestDue = name, due
		}
	}
	return best, wait
}

// size reads a dataset at once on this thread and hands a walk to a walker.
// It returns false when Close stops the source.
func (s *VolumesSource) size(name string, jobs chan<- string) bool {
	data := filepath.Join(s.dir, name, "_data")
	s.mu.Lock()
	v := s.vols[name]
	v.last, v.dirty = s.clock(), false
	dev := s.volumesDev
	s.mu.Unlock()

	start := time.Now()
	used, ds, err := datasetUsage(data, dev)
	if err != nil || ds {
		s.finish(name, used, ds, err, time.Since(start))
		return true
	}
	s.mu.Lock()
	v.busy = true
	s.mu.Unlock()
	select {
	case jobs <- name:
		return true
	case <-s.stop:
		return false
	}
}

// walker walks one volume at a time. The walk itself runs on fstree's
// idle-priority threads, so this goroutine only waits. After each walk it
// rests in proportion to the CPU time of the walk. This keeps the walks under
// the walkDuty cap for any volume size.
func (s *VolumesSource) walker(jobs <-chan string, threads int, wg *sync.WaitGroup) {
	defer wg.Done()
	for name := range jobs {
		start, cpu0 := time.Now(), s.cpu()
		used, err := diskUsage(s.ctx, filepath.Join(s.dir, name, "_data"), threads)
		s.finish(name, used, false, err, time.Since(start))
		rest := time.NewTimer((walkDuty - 1) * (s.cpu() - cpu0))
		select {
		case <-rest.C:
		case <-s.ctx.Done():
			rest.Stop()
		}
	}
}

// processCPU is the user and system CPU time of the whole process. It also
// counts the other sources, so the walk cost it gives is an upper bound.
func processCPU() time.Duration {
	var ru unix.Rusage
	if err := unix.Getrusage(unix.RUSAGE_SELF, &ru); err != nil {
		panic(fmt.Sprintf("getrusage: %v", err))
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// finish records one sizing. A volume that went away during the walk is dropped.
func (s *VolumesSource) finish(name string, used uint64, dataset bool, err error, took time.Duration) {
	s.mu.Lock()
	if v, ok := s.vols[name]; ok {
		v.busy, v.dataset = false, dataset
		s.pending = append(s.pending, volumeEvent{name: name, size: used, err: err, took: took})
	}
	s.mu.Unlock()
	s.poke()
}

// sleep waits for d, a wake, or Close. It returns false on Close.
func (s *VolumesSource) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-s.wake:
	case <-s.stop:
		return false
	}
	return true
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
		case e.hasCount:
			if s.count == nil {
				s.count = s.reg.NewVariable(client.DockerVolumes, metrics.ValueTypeCount, nil).
					WithDescription("Docker volumes under the data root")
			}
			s.count.UpdateValue(float64(e.count))
		case e.removed || e.err != nil:
			if _, ok := s.used[e.name]; ok {
				s.reg.RemovePrefix(client.VolumePrefix(e.name))
				delete(s.used, e.name)
			}
			if e.err != nil {
				msgs = append(msgs, e.name+": "+e.err.Error())
			}
		default:
			m, ok := s.used[e.name]
			if !ok {
				m = s.reg.NewVariable(client.VolumeUsed(e.name), metrics.ValueTypeBytes, nil).
					WithDescription("Disk space the volume takes")
				s.used[e.name] = m
			}
			m.UpdateValue(float64(e.size))
			if s.took == nil {
				s.took = s.reg.NewVariable(client.DockerVolumeScan, metrics.ValueTypeSeconds, nil).
					WithDescription("Time the most recent volume sizing took")
			}
			s.took.UpdateValue(e.took.Seconds())
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	sort.Strings(msgs)
	return fmt.Errorf("volumes: %s", strings.Join(msgs, "; "))
}

// Close stops the scheduler and cancels a walk in progress.
func (s *VolumesSource) Close() error {
	s.stopped.Do(func() {
		close(s.stop)
		s.cancel()
	})
	return nil
}
