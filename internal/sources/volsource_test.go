//go:build linux

package sources

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func volumePaths(reg *metrics.Registry) []string {
	var out []string
	for _, m := range reg.AllMetrics() {
		if strings.HasPrefix(m.Path(), "volumes/") {
			out = append(out, m.Path())
		}
	}
	return out
}

func makeVolumes(t *testing.T, names ...string) string {
	t.Helper()
	root := t.TempDir()
	for _, n := range names {
		require.NoError(t, os.MkdirAll(filepath.Join(root, "volumes", n, "_data"), 0o755))
	}
	return root
}

// fakeWatch stands in for fanotify. It keeps the callbacks so a test can fire them.
type fakeWatch struct {
	mu     sync.Mutex
	mark   func(string)
	all    func()
	closed bool
}

func (f *fakeWatch) Covers(string) bool { return true }

func (f *fakeWatch) start(_ string, _ []string, mark func(string), all func(), _ func() error) (volumeWatcher, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mark, f.all = mark, all
	return f, nil
}

func (f *fakeWatch) Close() error {
	f.mu.Lock()
	f.closed = true
	f.mu.Unlock()
	return nil
}

// newTestVolumes runs the worker in the background at normal priority and
// stops it when the test ends.
func newTestVolumes(t *testing.T, reg *metrics.Registry, root string, interval time.Duration, watch watchFunc) *VolumesSource {
	t.Helper()
	s, err := NewVolumesSource(reg, root, interval)
	require.NoError(t, err)
	s.lower = func() error { return nil }
	s.watch = watch
	s.inotify = func(string, func(string), func(), func() error) (volumeWatcher, error) {
		return nil, errors.New("no inotify in this test")
	}
	done := make(chan struct{})
	s.spawn = func(f func()) { go func() { f(); close(done) }() }
	t.Cleanup(func() {
		s.Close()
		<-done
	})
	return s
}

func noWatch(string, []string, func(string), func(), func() error) (volumeWatcher, error) {
	return nil, errors.New("no watch in this test")
}

// eventually runs Update until cond holds.
func eventually(t *testing.T, s *VolumesSource, cond func() bool, msg string) {
	t.Helper()
	require.Eventually(t, func() bool {
		s.Update(context.Background())
		return cond()
	}, 5*time.Second, 5*time.Millisecond, msg)
}

func TestVolumesSourceWithoutAWatch(t *testing.T) {
	root := makeVolumes(t, "ws-one", "ws-two", "123")
	vols := filepath.Join(root, "volumes")
	require.NoError(t, os.WriteFile(filepath.Join(vols, "ws-one", "_data", "f"), make([]byte, 64<<10), 0o644))
	// Docker keeps these beside the volumes. Neither is a volume.
	require.NoError(t, os.WriteFile(filepath.Join(vols, "metadata.db"), []byte("db"), 0o644))
	require.NoError(t, os.Mkdir(filepath.Join(vols, "no-data"), 0o755))

	reg := testRegistry()
	s := newTestVolumes(t, reg, root, time.Hour, noWatch)
	eventually(t, s, func() bool { return len(volumePaths(reg)) == 2 }, "both volumes are sized, the all-digit name is skipped")
	assert.ElementsMatch(t, []string{"volumes/ws-one/used", "volumes/ws-two/used"}, volumePaths(reg))
	one, _ := metricValue(t, reg, "volumes/ws-one/used")
	two, _ := metricValue(t, reg, "volumes/ws-two/used")
	// Some filesystems allocate blocks after the write returns, so only the order is stable.
	assert.Greater(t, one, 0.0)
	assert.GreaterOrEqual(t, one, two)
	count, _ := metricValue(t, reg, "docker/volumes")
	assert.Equal(t, 2.0, count)
	_, ok := metricValue(t, reg, "docker/volume_scan")
	assert.True(t, ok)

	// A removed volume loses its metric when the scheduler reads the directory again.
	require.NoError(t, os.RemoveAll(filepath.Join(vols, "ws-two")))
	s.poke()
	eventually(t, s, func() bool { return len(volumePaths(reg)) == 1 }, "the removed volume goes")

	// An unreadable volumes directory removes the whole category.
	require.NoError(t, os.RemoveAll(vols))
	s.poke()
	require.Eventually(t, func() bool { return s.Update(context.Background()) != nil }, 5*time.Second, 5*time.Millisecond)
	assert.Empty(t, volumePaths(reg))
	_, ok = metricValue(t, reg, "docker/volumes")
	assert.False(t, ok)
}

func TestVolumesSourceNext(t *testing.T) {
	s, err := NewVolumesSource(testRegistry(), t.TempDir(), time.Minute)
	require.NoError(t, err)
	now := time.Unix(10000, 0)
	s.vols = map[string]*volState{
		"new":    {},
		"late":   {last: now.Add(-3 * time.Minute)},
		"later":  {last: now.Add(-5 * time.Minute)},
		"fresh":  {last: now.Add(-20 * time.Second)},
		"walked": {last: now.Add(-time.Hour), busy: true},
	}
	order := func() []string {
		var got []string
		for {
			name, _ := s.next(now)
			if name == "" {
				return got
			}
			got = append(got, name)
			s.vols[name].busy = true
		}
	}
	assert.Equal(t, []string{"new", "later", "late"}, order(), "never sized first, then the most overdue; busy and fresh volumes wait")
	_, wait := s.next(now)
	assert.Equal(t, 40*time.Second, wait, "the scheduler sleeps until the fresh volume is due")

	s.vols = map[string]*volState{}
	_, wait = s.next(now)
	assert.Equal(t, time.Minute, wait, "with no volumes it reads the directory again after an interval")
}

func TestVolumesSourceDueWithAWatch(t *testing.T) {
	s, err := NewVolumesSource(testRegistry(), t.TempDir(), time.Minute)
	require.NoError(t, err)
	now := time.Unix(10000, 0)
	last := now.Add(-time.Hour)
	s.watcher = partialWatch{"seen": true}
	assert.Equal(t, last.Add(volumeDriftInterval), s.dueAt("seen", &volState{last: last}), "a quiet watched volume waits for the drift walk")
	assert.Equal(t, last.Add(time.Minute), s.dueAt("seen", &volState{last: last, dirty: true}), "a changed volume is due one interval after its last walk")
	assert.Equal(t, last.Add(time.Minute), s.dueAt("seen", &volState{last: last, dataset: true}), "a dataset costs nothing, so it keeps the interval")
	assert.Equal(t, last.Add(time.Minute), s.dueAt("unseen", &volState{last: last}), "a volume the watch does not cover stays on the interval")
	s.watcher = nil
	assert.Equal(t, last.Add(time.Minute), s.dueAt("seen", &volState{last: last}))
}

// partialWatch covers the volumes it names.
type partialWatch map[string]bool

func (p partialWatch) Close() error            { return nil }
func (p partialWatch) Covers(name string) bool { return p[name] }

// A denied fanotify watch falls back to the inotify watch.
func TestVolumesSourceFallsBackToInotify(t *testing.T) {
	root := makeVolumes(t, "fb")
	reg := testRegistry()
	s := newTestVolumes(t, reg, root, time.Hour, noWatch)
	fw := &fakeWatch{}
	s.inotify = func(_ string, mark func(string), all func(), _ func() error) (volumeWatcher, error) {
		return fw.start("", nil, mark, all, nil)
	}
	eventually(t, s, func() bool { return len(volumePaths(reg)) == 1 }, "the first walk sizes the volume")
	s.mu.Lock()
	defer s.mu.Unlock()
	assert.Same(t, fw, s.watcher)
}

func TestVolumesSourceWalksAChangedVolume(t *testing.T) {
	root := makeVolumes(t, "ws")
	data := filepath.Join(root, "volumes", "ws", "_data")
	reg := testRegistry()
	fw := &fakeWatch{}
	s := newTestVolumes(t, reg, root, 20*time.Millisecond, fw.start)
	eventually(t, s, func() bool { return len(volumePaths(reg)) == 1 }, "the first walk sizes the volume")
	before, _ := metricValue(t, reg, "volumes/ws/used")

	require.NoError(t, os.WriteFile(filepath.Join(data, "f"), make([]byte, 256<<10), 0o644))
	time.Sleep(100 * time.Millisecond)
	s.Update(context.Background())
	quiet, _ := metricValue(t, reg, "volumes/ws/used")
	assert.Equal(t, before, quiet, "with a watch, an unchanged volume is not walked again before the drift interval")

	fw.mu.Lock()
	mark := fw.mark
	fw.mu.Unlock()
	mark("ws")
	eventually(t, s, func() bool {
		v, _ := metricValue(t, reg, "volumes/ws/used")
		return v > before
	}, "a marked volume is walked again")

	fw.mu.Lock()
	all := fw.all
	fw.mu.Unlock()
	require.NoError(t, os.WriteFile(filepath.Join(data, "g"), make([]byte, 256<<10), 0o644))
	after, _ := metricValue(t, reg, "volumes/ws/used")
	all()
	eventually(t, s, func() bool {
		v, _ := metricValue(t, reg, "volumes/ws/used")
		return v > after
	}, "a lost-events report walks every volume again")
}

func TestVolumesSourceRefusesToWalkAtNormalPriority(t *testing.T) {
	root := makeVolumes(t, "ws")
	reg := testRegistry()
	s := newTestVolumes(t, reg, root, time.Hour, noWatch)
	s.lower = func() error { return os.ErrPermission }
	require.Eventually(t, func() bool { return s.Update(context.Background()) != nil }, 5*time.Second, 5*time.Millisecond)
	for i := 0; i < 2; i++ {
		assert.ErrorContains(t, s.Update(context.Background()), "cannot lower its priority")
	}
	assert.Empty(t, volumePaths(reg))
}

func TestVolumesSourceReportsAFailedVolume(t *testing.T) {
	reg := testRegistry()
	s, err := NewVolumesSource(reg, t.TempDir(), time.Minute)
	require.NoError(t, err)
	s.post(volumeEvent{count: 2, hasCount: true})
	s.post(volumeEvent{name: "ok", size: 10})
	s.post(volumeEvent{name: "bad", err: os.ErrPermission})
	err = s.apply()
	assert.ErrorContains(t, err, "bad")
	assert.ElementsMatch(t, []string{"volumes/ok/used"}, volumePaths(reg))
	count, _ := metricValue(t, reg, "docker/volumes")
	assert.Equal(t, 2.0, count)
	assert.NoError(t, s.Close())
	assert.NoError(t, s.Close(), "a second Close is safe")
}

// A walk that used CPU time c holds the next walk back by (walkDuty-1)*c.
func TestVolumesSourceRestsAfterAWalk(t *testing.T) {
	root := makeVolumes(t, "rest-a", "rest-b")
	reg := testRegistry()
	s := newTestVolumes(t, reg, root, time.Hour, noWatch)
	var mu sync.Mutex
	var spent time.Duration
	s.cpu = func() time.Duration {
		mu.Lock()
		defer mu.Unlock()
		spent += time.Hour
		return spent
	}
	eventually(t, s, func() bool { return len(volumePaths(reg)) == 1 }, "the first walk sizes one volume")
	time.Sleep(200 * time.Millisecond)
	s.Update(context.Background())
	assert.Len(t, volumePaths(reg), 1, "a walk that cost an hour of CPU holds the next one back for 19 hours")
}

func TestMissingCaps(t *testing.T) {
	// CapEff a later bit is CAP_SYS_ADMIN, a later bit is CAP_DAC_READ_SEARCH.
	assert.Empty(t, missingCaps("Name:\tx\nCapEff:\t0000000000200004\n"))
	assert.Equal(t, []string{"SYS_ADMIN", "DAC_READ_SEARCH"}, missingCaps("CapEff:\t00000000a80425fb\n"), "the Docker default set has neither")
	assert.Equal(t, []string{"DAC_READ_SEARCH"}, missingCaps("CapEff:\t0000000000200000\n"))
	assert.Nil(t, missingCaps("Name:\tx\n"), "no CapEff line tells nothing")
}

func TestVolumesSourceRejectsZeroInterval(t *testing.T) {
	_, err := NewVolumesSource(testRegistry(), t.TempDir(), 0)
	assert.Error(t, err)
}
