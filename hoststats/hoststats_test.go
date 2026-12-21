package hoststats

import _ "embed"

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/api"
)

// fakeProc writes the proc files the host sources read. step moves every counter forward.
func fakeProc(t *testing.T, dir string, step int) {
	t.Helper()
	write := func(name, body string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0644))
	}
	busy, idle := 100+50*step, 1000+50*step
	stat := fmt.Sprintf("cpu  %d 0 0 %d 0 0 0 0 0 0\ncpu0 %d 0 0 %d 0 0 0 0 0 0\nctxt %d\nprocs_running 2\n", busy, idle, busy, idle, 1000+500*step)
	write("stat", stat)
	write("meminfo", fakeProcYml)
	write("loadavg", "1.50 1.25 1.00 1/234 5678\n")
	write("uptime", "12345.67 98765.43\n")
	write("1/net/dev", fmt.Sprintf("Inter-|   Receive |  Transmit\n face |bytes\n  eth0: %d 0 0 0 0 0 0 0 %d 0 0 0 0 0 0 0\n", 1000+4000*step, 500+2000*step))
}

// A program that embeds the sampler can give each program it starts a score or a control group of its own. The
// sampler starts each nvidia-smi through Options.Start: the one that finds the GPUs, and each that streams.
func TestTheSamplerStartsEachProgramThroughStart(t *testing.T) {
	dir := t.TempDir()
	smi, err := os.ReadFile("testdata/nvidia-smi.sh")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "nvidia-smi"), smi, 0o755))
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var mu sync.Mutex
	var started [][]string
	s := testSampler(t, Options{GPU: true, Start: func(cmd *exec.Cmd) error {
		mu.Lock()
		started = append(started, cmd.Args[1:])
		mu.Unlock()
		return cmd.Start()
	}})
	_, ok := s.Snapshot(0).Value(client.GPUMetric(0, "utilization"))
	assert.True(t, ok, "the reading of the GPU came from the nvidia-smi that Start started")
	assert.Eventually(t, func() bool {
		mu.Lock()
		defer mu.Unlock()
		return len(started) == 4
	}, 5*time.Second, 10*time.Millisecond, "one nvidia-smi finds the GPUs, and three stream: %v", started)
	mu.Lock()
	defer mu.Unlock()
	assert.Equal(t, "--query-gpu=index,memory.total,utilization.gpu,memory.used,temperature.gpu,fan.speed", started[0][0])
}

// testSampler starts a sampler over a fake proc tree with no background loop, and ticks it a second time.
func testSampler(t *testing.T, opts Options) *Sampler {
	t.Helper()
	dir := t.TempDir()
	fakeProc(t, dir, 0)
	opts.ProcPath = dir
	s := start(opts)
	t.Cleanup(func() { assert.NoError(t, s.Close()) })
	fakeProc(t, dir, 1)
	s.tick()
	return s
}

func TestSnapshotHostMetrics(t *testing.T) {
	s := testSampler(t, Options{HistorySize: 10})
	snap := s.Snapshot(-1)

	cpu, ok := snap.Metrics[client.CPUPercent]
	require.True(t, ok, "cpu/percent after a second tick")
	assert.Equal(t, client.ValueTypePercent, cpu.ValueType)
	assert.InDelta(t, 50*float64(runtime.NumCPU()), cpu.Value, 1e-9, "half the delta is busy")

	ram, ok := snap.Value(client.RAMPercent)
	require.True(t, ok)
	assert.InDelta(t, 50.0, ram, 1e-9)
	total, ok := snap.Value(client.RAMTotal)
	require.True(t, ok)
	assert.Equal(t, 8000000.0*1024, total)

	rx, ok := snap.Value(client.NetworkRxRate)
	require.True(t, ok)
	assert.Greater(t, rx, 0.0)
	tx, ok := snap.Value(client.NetworkTxRate)
	require.True(t, ok)
	assert.Greater(t, tx, 0.0)

	load, ok := snap.Value(client.SystemLoad1m)
	require.True(t, ok)
	assert.Equal(t, 1.5, load)

	assert.Equal(t, 1.0, snap.Sampling.IntervalSeconds)
	assert.Equal(t, 10, snap.Sampling.MaxHistorySize)
	_, ok = snap.LastSample()
	assert.True(t, ok)
	assert.NotContains(t, snap.Metrics, client.DiskPercent, "the embedded sampler has no disk source")
}

func TestHistoryCap(t *testing.T) {
	s := testSampler(t, Options{})
	s.tick()
	s.tick()

	m, ok := s.Metric(client.RAMPercent, -1)
	require.True(t, ok)
	assert.Len(t, m.History, 3, "every past sample")

	m, ok = s.Metric(client.RAMPercent, 1)
	require.True(t, ok)
	assert.Len(t, m.History, 1)

	for path, m := range s.Snapshot(0).Metrics {
		assert.Empty(t, m.History, path)
	}
}

func TestMissingProcPath(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	s := start(Options{ProcPath: filepath.Join(t.TempDir(), "absent"), Logf: func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(format, args...))
	}})
	defer s.Close()
	s.tick()

	snap := s.Snapshot(-1)
	for _, p := range []string{client.CPUPercent, client.RAMPercent, client.RAMTotal, client.NetworkRxRate, client.SystemLoad1m, client.SystemUptime} {
		assert.NotContains(t, snap.Metrics, p, "unknown is not zero")
	}
	// cpu/count is the core count, which needs no proc file.
	assert.Contains(t, snap.Metrics, client.CPUCount)

	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(lines, "\n")
	assert.Contains(t, joined, "Source update failed")
	assert.Contains(t, joined, "meminfo")
}

func TestUnknownMetric(t *testing.T) {
	s := testSampler(t, Options{})
	_, ok := s.Metric("no/such/metric", -1)
	assert.False(t, ok)
	_, ok = s.Metric(client.CPUPercent, 0)
	assert.True(t, ok)
}

func TestCloseTwice(t *testing.T) {
	dir := t.TempDir()
	fakeProc(t, dir, 0)
	s, err := Start(Options{ProcPath: dir, Interval: time.Hour})
	require.NoError(t, err)
	assert.NoError(t, s.Close())
	assert.NoError(t, s.Close())
}

func TestStartTakesFirstSample(t *testing.T) {
	dir := t.TempDir()
	fakeProc(t, dir, 0)
	s, err := Start(Options{ProcPath: dir, Interval: time.Hour})
	require.NoError(t, err)
	defer s.Close()
	v, ok := s.Snapshot(0).Value(client.RAMPercent)
	require.True(t, ok, "a read right after Start has values")
	assert.InDelta(t, 50.0, v, 1e-9)
}

func TestCloseLeaksNoGoroutines(t *testing.T) {
	dir := t.TempDir()
	fakeProc(t, dir, 0)
	before := runtime.NumGoroutine()
	s, err := Start(Options{ProcPath: dir, Interval: time.Millisecond})
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		_, ok := s.Snapshot(0).Value(client.NetworkRxRate)
		return ok
	}, 5*time.Second, time.Millisecond, "the loop ticks on its own")
	require.NoError(t, s.Close())
	// The count runs on the test goroutine: an Eventually check runs on a goroutine of its own and counts itself.
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	assert.LessOrEqual(t, runtime.NumGoroutine(), before)
}

// The embedded snapshot equals what client.Fetch reads from the HTTP API for the same registry.
func TestSnapshotEqualsHTTPFetch(t *testing.T) {
	s := testSampler(t, Options{HistorySize: 5})
	s.tick()
	srv := httptest.NewServer(api.NewRouter(s.reg))
	defer srv.Close()

	for _, history := range []int{-1, 0, 2} {
		fetched, err := client.New(srv.URL, nil).Fetch(context.Background(), client.Options{History: history})
		require.NoError(t, err)
		snap := s.Snapshot(history)
		require.NotEmpty(t, snap.Metrics)
		assert.Equal(t, fetched.Sampling, snap.Sampling, "history=%d", history)
		assert.Equal(t, fetched.Metrics, snap.Metrics, "history=%d", history)
	}
}

//go:embed testdata/fake-proc.yml
var fakeProcYml string
