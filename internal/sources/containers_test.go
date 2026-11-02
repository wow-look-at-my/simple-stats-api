package sources

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// fakeDaemon serves the Docker Engine API calls the source makes over
// a unix socket, from state the test mutates between ticks.
type fakeDaemon struct {
	mu         sync.Mutex
	containers []dockerContainer
	stats      map[string]dockerStats
	listErr    bool
	sizeErr    bool
	sizeCalls  int
	sizeDelay  time.Duration
}

func (d *fakeDaemon) serve(t *testing.T) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "docker.sock")
	ln, err := net.Listen("unix", sock)
	require.NoError(t, err)
	mux := http.NewServeMux()
	mux.HandleFunc("/containers/json", func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.listErr {
			http.Error(w, "daemon down", http.StatusInternalServerError)
			return
		}
		if r.URL.Query().Get("size") == "true" {
			d.sizeCalls++
			time.Sleep(d.sizeDelay)
			if d.sizeErr {
				http.Error(w, "size walk failed", http.StatusInternalServerError)
				return
			}
			_ = json.NewEncoder(w).Encode(d.containers)
			return
		}
		// Like the daemon, a plain listing carries no sizes.
		plain := make([]dockerContainer, len(d.containers))
		for i, c := range d.containers {
			c.SizeRw = nil
			plain[i] = c
		}
		_ = json.NewEncoder(w).Encode(plain)
	})
	mux.HandleFunc("/containers/", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/containers/"), "/")
		require.Len(t, parts, 2)
		id, op := parts[0], parts[1]
		d.mu.Lock()
		defer d.mu.Unlock()
		switch op {
		case "stats":
			assert.Equal(t, "true", r.URL.Query().Get("one-shot"))
			st, ok := d.stats[id]
			if !ok {
				http.NotFound(w, r)
				return
			}
			_ = json.NewEncoder(w).Encode(st)
		default:
			http.NotFound(w, r)
		}
	})
	srv := &http.Server{Handler: mux}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return sock
}

func itoa(i int) string { return strconv.Itoa(i) }

// statsAt builds a stats reading with the given counters.
func statsAt(cpu, system uint64, memUsage, memLimit, cache, rx, rd uint64, pids uint64) dockerStats {
	var s dockerStats
	s.CPUStats.CPUUsage.TotalUsage = cpu
	s.CPUStats.SystemCPUUsage = system
	s.CPUStats.OnlineCPUs = 4
	s.MemoryStats.Usage = memUsage
	s.MemoryStats.Limit = memLimit
	s.MemoryStats.Stats = map[string]uint64{"inactive_file": cache}
	s.PidsStats.Current = pids
	s.Networks = map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	}{"eth0": {RxBytes: rx, TxBytes: rx / 2}}
	s.BlkioStats.IOServiceBytesRecursive = []struct {
		Op    string `json:"op"`
		Value uint64 `json:"value"`
	}{{Op: "read", Value: rd}, {Op: "write", Value: rd * 3}}
	return s
}

func writeCgroup(t *testing.T, procDir string, pid int, content string) {
	t.Helper()
	dir := filepath.Join(procDir, itoa(pid))
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cgroup"), []byte(content), 0o644))
}

type fakeGPU struct{ usage map[int]GPUProcessUsage }

func (g fakeGPU) ProcessUsage() (map[int]GPUProcessUsage, error) { return g.usage, nil }

func metricValue(t *testing.T, reg *metrics.Registry, path string) (float64, bool) {
	t.Helper()
	for _, m := range reg.AllMetrics() {
		if m.Path() == path {
			return m.Value(), true
		}
	}
	return 0, false
}

func TestContainersSourceLifecycle(t *testing.T) {
	d := &fakeDaemon{
		containers: []dockerContainer{{ID: "aaa", Names: []string{"/web"}, State: "running"}},
		stats:      map[string]dockerStats{"aaa": statsAt(1_000_000_000, 100_000_000_000, 300<<20, 1<<30, 100<<20, 1000, 2000, 7)},
	}
	sock := d.serve(t)
	reg := testRegistry()
	// Host /proc: pid 42 is in the container under cgroup v2, pid 43 under v1, pid 50 is a host process.
	procDir := t.TempDir()
	writeCgroup(t, procDir, 42, "0::/system.slice/docker-aaa.scope\n")
	writeCgroup(t, procDir, 43, "12:pids:/docker/aaa\n11:memory:/docker/aaa\n")
	writeCgroup(t, procDir, 50, "0::/user.slice/user-1000.slice\n")
	gpu := fakeGPU{usage: map[int]GPUProcessUsage{
		42: {SMPercent: 30, VRAMBytes: 512 << 20},
		43: {SMPercent: 5, VRAMBytes: 1 << 20},
		50: {SMPercent: 60, VRAMBytes: 1 << 30},
		60: {SMPercent: 10, VRAMBytes: 1 << 20},
	}}
	s, err := NewContainersSource(reg, sock, procDir, 8, gpu, DefaultContainerDiskInterval)
	require.NoError(t, err)
	s.clock = secondTicker()

	// The initial tick registers metrics. Memory and pids are immediate, rates need a delta.
	require.NoError(t, s.Update(context.Background()))
	v, ok := metricValue(t, reg, "docker/containers")
	require.True(t, ok)
	assert.Equal(t, 1.0, v)
	v, ok = metricValue(t, reg, "containers/web/ram/used")
	require.True(t, ok)
	assert.Equal(t, float64(200<<20), v, "usage minus inactive_file")
	v, _ = metricValue(t, reg, "containers/web/ram/percent")
	assert.InDelta(t, 19.53, v, 0.01)
	v, _ = metricValue(t, reg, "containers/web/pids")
	assert.Equal(t, 7.0, v)
	v, ok = metricValue(t, reg, "containers/web/gpu/utilization")
	require.True(t, ok, "pids 42 and 43 are in the container and on the GPU")
	assert.Equal(t, 35.0, v, "the host process and the exited one are not the container's")
	v, _ = metricValue(t, reg, "containers/web/gpu/vram")
	assert.Equal(t, float64(513<<20), v)

	d.mu.Lock()
	d.stats["aaa"] = statsAt(3_000_000_000, 108_000_000_000, 300<<20, 1<<30, 100<<20, 2000, 6000, 7)
	d.mu.Unlock()
	require.NoError(t, s.Update(context.Background()))
	v, _ = metricValue(t, reg, "containers/web/cpu/percent")
	assert.InDelta(t, 100.0, v, 0.001, "2/8 of the system * 4 cpus * 100")
	v, _ = metricValue(t, reg, "containers/web/network/rx_rate")
	assert.Equal(t, 1000.0, v)
	v, _ = metricValue(t, reg, "containers/web/network/tx_rate")
	assert.Equal(t, 500.0, v)
	v, _ = metricValue(t, reg, "containers/web/disk/io/read_rate")
	assert.Equal(t, 4000.0, v)
	v, _ = metricValue(t, reg, "containers/web/disk/io/write_rate")
	assert.Equal(t, 12000.0, v)

	// Another container appears and the earlier stops: its metrics go with it.
	d.mu.Lock()
	d.containers = []dockerContainer{{ID: "bbb", Names: []string{"/db"}, State: "running"}}
	d.stats["bbb"] = statsAt(0, 1, 10<<20, 0, 0, 0, 0, 1)
	d.mu.Unlock()
	require.NoError(t, s.Update(context.Background()))
	_, ok = metricValue(t, reg, "containers/web/cpu/percent")
	assert.False(t, ok, "a stopped container must not keep reporting")
	_, ok = metricValue(t, reg, "containers/db/ram/used")
	assert.True(t, ok)
	_, ok = metricValue(t, reg, "containers/db/ram/percent")
	assert.True(t, ok, "registered, unset until the daemon reports a limit")
	v, _ = metricValue(t, reg, "docker/containers")
	assert.Equal(t, 1.0, v)

	// The daemon goes away: nothing docker-derived may survive as a stale value.
	d.mu.Lock()
	d.listErr = true
	d.mu.Unlock()
	require.Error(t, s.Update(context.Background()))
	_, ok = metricValue(t, reg, "docker/containers")
	assert.False(t, ok)
	_, ok = metricValue(t, reg, "containers/db/ram/used")
	assert.False(t, ok)

	// And comes back.
	d.mu.Lock()
	d.listErr = false
	d.mu.Unlock()
	require.NoError(t, s.Update(context.Background()))
	v, ok = metricValue(t, reg, "docker/containers")
	require.True(t, ok)
	assert.Equal(t, 1.0, v)
}

// A recreated container keeps its name under a new ID, and a single listing can
// be the first to show the change.
func TestContainersSourceRecreatedWithSameName(t *testing.T) {
	d := &fakeDaemon{
		containers: []dockerContainer{{ID: "old", Names: []string{"/web"}, State: "running"}},
		stats: map[string]dockerStats{
			"old": statsAt(0, 1, 100, 0, 0, 0, 0, 1),
			"new": statsAt(0, 1, 200, 0, 0, 0, 0, 1),
		},
	}
	reg := testRegistry()
	s, err := NewContainersSource(reg, d.serve(t), t.TempDir(), 2, nil, DefaultContainerDiskInterval)
	require.NoError(t, err)
	require.NoError(t, s.Update(context.Background()))

	d.mu.Lock()
	d.containers = []dockerContainer{{ID: "new", Names: []string{"/web"}, State: "running"}}
	d.mu.Unlock()
	require.NoError(t, s.Update(context.Background()))
	v, ok := metricValue(t, reg, "containers/web/ram/used")
	require.True(t, ok)
	assert.Equal(t, 200.0, v, "the metrics belong to the new container")
	v, _ = metricValue(t, reg, "docker/containers")
	assert.Equal(t, 1.0, v)
}

// Compose renames the old container while it creates the replacement, so the
// name can move from one listed ID to another.
func TestContainersSourceNameMovesToNewContainer(t *testing.T) {
	d := &fakeDaemon{
		containers: []dockerContainer{{ID: "old", Names: []string{"/web"}, State: "running"}},
		stats: map[string]dockerStats{
			"old": statsAt(0, 1, 100, 0, 0, 0, 0, 1),
			"new": statsAt(0, 1, 200, 0, 0, 0, 0, 1),
		},
	}
	reg := testRegistry()
	s, err := NewContainersSource(reg, d.serve(t), t.TempDir(), 2, nil, DefaultContainerDiskInterval)
	require.NoError(t, err)
	require.NoError(t, s.Update(context.Background()))

	d.mu.Lock()
	d.containers = []dockerContainer{
		{ID: "old", Names: []string{"/old_web"}, State: "running"},
		{ID: "new", Names: []string{"/web"}, State: "running"},
	}
	d.mu.Unlock()
	require.NoError(t, s.Update(context.Background()))
	v, _ := metricValue(t, reg, "containers/web/ram/used")
	assert.Equal(t, 200.0, v)
	v, _ = metricValue(t, reg, "containers/old_web/ram/used")
	assert.Equal(t, 100.0, v)
}

func TestContainersSourceSkipsNumericNames(t *testing.T) {
	d := &fakeDaemon{
		containers: []dockerContainer{
			{ID: "aaa", Names: []string{"/12345"}, State: "running"},
			{ID: "bbb", Names: []string{"/ok-1"}, State: "running"},
		},
		stats: map[string]dockerStats{"aaa": statsAt(0, 1, 1, 0, 0, 0, 0, 1), "bbb": statsAt(0, 1, 1, 0, 0, 0, 0, 1)},
	}
	reg := testRegistry()
	s, err := NewContainersSource(reg, d.serve(t), t.TempDir(), 2, nil, DefaultContainerDiskInterval)
	require.NoError(t, err)
	require.NoError(t, s.Update(context.Background()))
	_, ok := metricValue(t, reg, "containers/12345/pids")
	assert.False(t, ok, "an all-digit name would render as an array index")
	_, ok = metricValue(t, reg, "containers/ok-1/pids")
	assert.True(t, ok)
	v, _ := metricValue(t, reg, "docker/containers")
	assert.Equal(t, 1.0, v, "only the containers actually reported count")
}

func TestNewContainersSourceMissingSocket(t *testing.T) {
	_, err := NewContainersSource(testRegistry(), filepath.Join(t.TempDir(), "nope.sock"), t.TempDir(), 1, nil, DefaultContainerDiskInterval)
	require.Error(t, err)
}

func TestNewContainersSourceRejectsNonPositiveDiskInterval(t *testing.T) {
	d := &fakeDaemon{}
	_, err := NewContainersSource(testRegistry(), d.serve(t), t.TempDir(), 1, nil, 0)
	require.Error(t, err)
}

func size(n int64) *int64 { return &n }

// historyLen counts the samples a metric holds before its current value.
func historyLen(t *testing.T, reg *metrics.Registry, path string) int {
	t.Helper()
	for _, m := range reg.AllMetrics() {
		if m.Path() == path {
			return len(m.ToJSON().History)
		}
	}
	t.Fatalf("metric %s is not registered", path)
	return 0
}

func TestContainersSourceDiskUsed(t *testing.T) {
	d := &fakeDaemon{
		containers: []dockerContainer{
			{ID: "aaa", Names: []string{"/web"}, State: "running", SizeRw: size(4096)},
			{ID: "bbb", Names: []string{"/db"}, State: "running"},
		},
		stats: map[string]dockerStats{"aaa": statsAt(0, 1, 1, 0, 0, 0, 0, 1), "bbb": statsAt(0, 1, 1, 0, 0, 0, 0, 1)},
	}
	reg := testRegistry()
	s, err := NewContainersSource(reg, d.serve(t), t.TempDir(), 2, nil, 3*time.Second)
	require.NoError(t, err)
	s.clock = secondTicker()
	s.spawn = func(f func()) { f() }
	ctx := context.Background()
	sizeCalls := func() int {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.sizeCalls
	}
	setWebSize := func(v *int64) {
		d.mu.Lock()
		d.containers[0].SizeRw = v
		d.mu.Unlock()
	}

	// Its result lands on the next tick.
	require.NoError(t, s.Update(ctx))
	assert.Equal(t, 1, sizeCalls())
	_, ok := metricValue(t, reg, "containers/web/disk/used")
	assert.False(t, ok)

	require.NoError(t, s.Update(ctx))
	v, ok := metricValue(t, reg, "containers/web/disk/used")
	require.True(t, ok)
	assert.Equal(t, 4096.0, v)
	assert.Equal(t, 0, historyLen(t, reg, "containers/web/disk/used"))
	_, ok = metricValue(t, reg, "containers/db/disk/used")
	assert.False(t, ok, "a container without SizeRw has no size")

	// The daemon's new size is not read, and the one is not re-fed.
	setWebSize(size(8192))
	require.NoError(t, s.Update(ctx))
	assert.Equal(t, 1, sizeCalls())
	v, _ = metricValue(t, reg, "containers/web/disk/used")
	assert.Equal(t, 4096.0, v)
	assert.Equal(t, 0, historyLen(t, reg, "containers/web/disk/used"), "a stale size must not become a new sample")

	require.NoError(t, s.Update(ctx))
	assert.Equal(t, 2, sizeCalls())
	require.NoError(t, s.Update(ctx))
	v, _ = metricValue(t, reg, "containers/web/disk/used")
	assert.Equal(t, 8192.0, v)
	assert.Equal(t, 1, historyLen(t, reg, "containers/web/disk/used"))

	// The daemon stops reporting the size: the metric goes.
	setWebSize(nil)
	for i := 0; i < 3; i++ {
		require.NoError(t, s.Update(ctx))
	}
	assert.Equal(t, 3, sizeCalls())
	_, ok = metricValue(t, reg, "containers/web/disk/used")
	assert.False(t, ok)

	// A failed refresh removes the sizes and reports the error.
	setWebSize(size(100))
	for i := 0; i < 3; i++ {
		require.NoError(t, s.Update(ctx))
	}
	_, ok = metricValue(t, reg, "containers/web/disk/used")
	require.True(t, ok)
	d.mu.Lock()
	d.sizeErr = true
	d.mu.Unlock()
	require.NoError(t, s.Update(ctx), "not due")
	require.NoError(t, s.Update(ctx), "the failed refresh runs")
	require.Error(t, s.Update(ctx), "the failure is applied")
	_, ok = metricValue(t, reg, "containers/web/disk/used")
	assert.False(t, ok)

	// The container stops: its size goes with the rest of its metrics.
	d.mu.Lock()
	d.sizeErr = false
	d.mu.Unlock()
	for i := 0; i < 3; i++ {
		require.NoError(t, s.Update(ctx))
	}
	_, ok = metricValue(t, reg, "containers/web/disk/used")
	require.True(t, ok)
	d.mu.Lock()
	d.containers = d.containers[1:]
	d.mu.Unlock()
	require.NoError(t, s.Update(ctx))
	for _, m := range reg.AllMetrics() {
		assert.NotContains(t, m.Path(), "containers/web/")
	}
}

// The default spawn runs the refresh off the tick goroutine.
func TestContainersSourceDiskUsedBackground(t *testing.T) {
	d := &fakeDaemon{
		containers: []dockerContainer{{ID: "aaa", Names: []string{"/web"}, State: "running", SizeRw: size(512)}},
		stats:      map[string]dockerStats{"aaa": statsAt(0, 1, 1, 0, 0, 0, 0, 1)},
	}
	reg := testRegistry()
	s, err := NewContainersSource(reg, d.serve(t), t.TempDir(), 2, nil, time.Hour)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		if s.Update(context.Background()) != nil {
			return false
		}
		v, ok := metricValue(t, reg, "containers/web/disk/used")
		return ok && v == 512
	}, 5*time.Second, 10*time.Millisecond)
	d.mu.Lock()
	defer d.mu.Unlock()
	assert.Equal(t, 1, d.sizeCalls, "one refresh per interval")
}

// A slow listing pushes the next one out to sizeDuty times its duration.
func TestContainersSourceDiskUsedPacing(t *testing.T) {
	d := &fakeDaemon{
		containers: []dockerContainer{{ID: "aaa", Names: []string{"/web"}, State: "running", SizeRw: size(512)}},
		stats:      map[string]dockerStats{"aaa": statsAt(0, 1, 1, 0, 0, 0, 0, 1)},
		sizeDelay:  100 * time.Millisecond,
	}
	s, err := NewContainersSource(testRegistry(), d.serve(t), t.TempDir(), 2, nil, time.Second)
	require.NoError(t, err)
	s.spawn = func(f func()) { f() }
	require.NoError(t, s.Update(context.Background()))
	s.sizeMu.Lock()
	defer s.sizeMu.Unlock()
	assert.GreaterOrEqual(t, s.sizeGap, sizeDuty*d.sizeDelay, "a 100ms listing waits at least 2s, more than the 1s interval")
}

func TestSizesByID(t *testing.T) {
	got := sizesByID([]dockerContainer{
		{ID: "a", SizeRw: size(10)},
		{ID: "b"},
		{ID: "c", SizeRw: size(0)},
		{ID: "d", SizeRw: size(-1)},
	})
	assert.Equal(t, map[string]int64{"a": 10, "c": 0}, got)
}

func TestContainerCPUPercent(t *testing.T) {
	pct, ok := containerCPUPercent(100, 300, 1000, 1800, 4, 8)
	require.True(t, ok)
	assert.InDelta(t, 100.0, pct, 0.001)

	_, ok = containerCPUPercent(300, 100, 1000, 1800, 4, 8)
	assert.False(t, ok, "cpu counter went backwards")
	_, ok = containerCPUPercent(100, 300, 1800, 1800, 4, 8)
	assert.False(t, ok, "no system delta")

	pct, ok = containerCPUPercent(0, 100, 0, 100, 0, 2)
	require.True(t, ok)
	assert.Equal(t, 200.0, pct, "online_cpus absent falls back to host cpus")

	pct, _ = containerCPUPercent(0, 100, 0, 10, 16, 8)
	assert.Equal(t, 800.0, pct, "clamped to the host's ceiling")
}

func TestDockerStatsHelpers(t *testing.T) {
	var s dockerStats
	s.MemoryStats.Usage = 1000
	s.MemoryStats.Stats = map[string]uint64{"cache": 300}
	assert.Equal(t, uint64(700), s.memUsed(), "cgroup v1 subtracts cache")
	s.MemoryStats.Stats = map[string]uint64{"inactive_file": 2000}
	assert.Equal(t, uint64(0), s.memUsed(), "never underflows")
	s.MemoryStats.Stats = nil
	assert.Equal(t, uint64(1000), s.memUsed())

	s.BlkioStats.IOServiceBytesRecursive = []struct {
		Op    string `json:"op"`
		Value uint64 `json:"value"`
	}{{Op: "Read", Value: 5}, {Op: "read", Value: 6}, {Op: "Write", Value: 1}, {Op: "Total", Value: 99}}
	rd, wr := s.blockTotals()
	assert.Equal(t, uint64(11), rd)
	assert.Equal(t, uint64(1), wr)

	assert.Equal(t, "web", dockerContainer{ID: "x", Names: []string{"/web"}}.name())
	assert.Equal(t, "x", dockerContainer{ID: "x"}.name())
	assert.True(t, validSegment("web-1"))
	assert.False(t, validSegment("42"))
	assert.False(t, validSegment(""))
	assert.False(t, validSegment("a/b"))
}
