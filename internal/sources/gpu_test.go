package sources

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func newTestRegistry() *metrics.Registry {
	return metrics.NewRegistry(metrics.Config{Interval: time.Second, HistorySize: 10})
}

// fakeSMI answers each nvidia-smi query from a table keyed by its first argument.
type fakeSMI map[string]string

func (f fakeSMI) run(_ context.Context, args ...string) ([]byte, error) {
	out, ok := f[args[0]]
	if !ok {
		return nil, errors.New("unexpected nvidia-smi call " + args[0])
	}
	return []byte(out), nil
}

func TestParseGPUQuery(t *testing.T) {
	rows, err := parseGPUQuery([]byte("0, 8192, 45, 1024, 61, 30\n1, 24576, 0, 3, 40, [N/A]\n"))
	require.NoError(t, err)
	require.Len(t, rows, 2)

	assert.Equal(t, 0, rows[0].index)
	assert.InDelta(t, 8192*mib, *rows[0].totalVRAM, 0)
	assert.InDelta(t, 45, *rows[0].utilization, 0)
	assert.InDelta(t, 1024*mib, *rows[0].vram, 0)
	assert.InDelta(t, 61, *rows[0].temp, 0)
	assert.InDelta(t, 30, *rows[0].fanSpeed, 0)

	assert.Equal(t, 1, rows[1].index)
	assert.Nil(t, rows[1].fanSpeed, "[N/A] is unknown, never zero")
}

func TestParseGPUQueryRejectsWrongShape(t *testing.T) {
	_, err := parseGPUQuery([]byte("0, 8192, 45\n"))
	require.ErrorContains(t, err, "want 6 fields")
	_, err = parseGPUQuery([]byte("x, 1, 2, 3, 4, 5\n"))
	require.ErrorContains(t, err, "bad index")
}

// fakeStarter records each long-running nvidia-smi start and serves canned stdout.
type fakeStarter struct {
	mu     sync.Mutex
	out    map[string]string
	starts [][]string
}

func (f *fakeStarter) start(_ context.Context, args ...string) (io.Reader, func() error, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, args)
	return strings.NewReader(f.out[args[0]]), func() error { return nil }, nil
}

func (f *fakeStarter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.starts)
}

func TestInitGPUSourcesStartsOneLoopPerStream(t *testing.T) {
	reg := newTestRegistry()
	smi := fakeSMI{gpuQueryArgs[0]: "0, 8192, 45, 1024, 61, [Not Supported]\n"}
	st := &fakeStarter{out: map[string]string{computeAppsArgs[0]: "GPU-a, 42, 512\n"}}
	m := NewManager(reg)
	cleanup, procs, err := initGPUSources(context.Background(), reg, m, smi.run, st.start)
	require.NoError(t, err)
	defer cleanup()
	require.NotNil(t, procs)

	require.Eventually(t, func() bool { return st.count() == 3 }, time.Second, 5*time.Millisecond)
	st.mu.Lock()
	firsts := []string{}
	for _, args := range st.starts {
		firsts = append(firsts, args[0])
		if args[0] != "pmon" {
			assert.Equal(t, []string{"-lms", "1000"}, args[len(args)-2:], "a query loops inside one process")
		}
	}
	st.mu.Unlock()
	assert.ElementsMatch(t, []string{gpuQueryArgs[0], computeAppsArgs[0], "pmon"}, firsts)

	m.Tick(context.Background())
	v, ok := metricValue(t, reg, "gpu/0/utilization")
	require.True(t, ok, "the detection reading seeds the first tick")
	assert.InDelta(t, 45, v, 0)
	v, ok = metricValue(t, reg, "gpu/0/vram")
	require.True(t, ok)
	assert.InDelta(t, 1024*mib, v, 0)
	_, ok = metricValue(t, reg, "gpu/0/fan_speed")
	assert.False(t, ok, "a field the device does not report stays unregistered")

	require.Eventually(t, func() bool {
		u, _ := procs.ProcessUsage()
		return u[42].VRAMBytes == 512*mib
	}, time.Second, 5*time.Millisecond)
	assert.Equal(t, 3, st.count(), "reads start no process")
}

func TestGPUSourceUpdate(t *testing.T) {
	reg := newTestRegistry()
	first, err := parseGPUQuery([]byte("0, 8192, 45, 1024, 61, 30\n"))
	require.NoError(t, err)
	s := newGPUSource(reg, 3*time.Second, first)
	now := time.Unix(1000, 0)
	s.now = func() time.Time { return now }

	require.ErrorContains(t, s.Update(context.Background()), "gpu 0: no reading in the last 3s")

	s.onLine("0, 8192, 50, 2048, 62, 31", now)
	require.NoError(t, s.Update(context.Background()))
	v, _ := metricValue(t, reg, "gpu/0/vram")
	assert.InDelta(t, 2048*mib, v, 0)

	s.onLine("not, a, row", now)
	s.onLine("0, 8192, [N/A], 1024, 61, 30", now)
	require.ErrorContains(t, s.Update(context.Background()), "gpu 0 utilization: not reported")

	now = now.Add(4 * time.Second)
	require.ErrorContains(t, s.Update(context.Background()), "gpu 0: no reading in the last 3s")
}

func TestStreamSMIGivesEveryLine(t *testing.T) {
	var lines []string
	var up atomic.Bool
	upWhileRunning := false
	st := &fakeStarter{out: map[string]string{"x": "a\nb\n"}}
	err := streamSMI(context.Background(), st.start, []string{"x"}, func(l string, _ time.Time) {
		lines = append(lines, l)
		upWhileRunning = up.Load()
	}, &up)
	require.ErrorContains(t, err, "stream ended")
	assert.Equal(t, []string{"a", "b"}, lines)
	assert.True(t, upWhileRunning, "up is set while the child runs")
	assert.False(t, up.Load(), "up clears when the child ends")

	fail := func(context.Context, ...string) (io.Reader, func() error, error) {
		return nil, nil, errors.New("no binary")
	}
	require.ErrorContains(t, streamSMI(context.Background(), fail, []string{"x"}, nil, &up), "no binary")
	assert.False(t, up.Load(), "a child that never started is not up")
}

func TestFollowSMIStopsWithContext(t *testing.T) {
	st := &fakeStarter{out: map[string]string{}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		followSMI(ctx, st.start, []string{"x"}, func(string, time.Time) {}, nil, t.Logf)
		close(done)
	}()
	require.Eventually(t, func() bool { return st.count() == 1 }, time.Second, 5*time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("followSMI did not stop on cancel")
	}
	assert.Equal(t, 1, st.count(), "no restart inside the fixed delay")
}

func TestLoopArgsAndFreshWindow(t *testing.T) {
	assert.Equal(t, []string{"q", "-lms", "250"}, loopArgs([]string{"q"}, 250*time.Millisecond))
	assert.Equal(t, 3*time.Second, freshWindow(time.Second))
	assert.Equal(t, 30*time.Second, freshWindow(10*time.Second))
}

func TestInitGPUSourcesWithoutNvidiaSMI(t *testing.T) {
	reg := newTestRegistry()
	fail := func(context.Context, ...string) ([]byte, error) { return nil, errors.New("executable file not found") }
	cleanup, procs, err := initGPUSources(context.Background(), reg, NewManager(reg), fail, startSMI(nil))
	require.NoError(t, err, "a host without a GPU is not an error")
	assert.Nil(t, procs)
	cleanup()
	assert.Empty(t, reg.AllMetrics())
}

func TestParsePmonLine(t *testing.T) {
	for _, tc := range []struct {
		line string
		ok   bool
		gpu  int
		pid  int
		sm   float64
	}{
		{"# gpu        pid  type    sm   mem   enc   dec   command", false, 0, 0, 0},
		{"# Idx          #   C/G     %     %     %     %   name", false, 0, 0, 0},
		{"    0          -     -     -     -     -     -   -", false, 0, 0, 0},
		{"    0      12345     C     -     -     -     -   python", false, 0, 0, 0},
		{"    1      12345     C    45    10     -     -   python", true, 1, 12345, 45},
	} {
		gpu, pid, sm, ok := parsePmonLine(tc.line)
		require.Equal(t, tc.ok, ok, tc.line)
		if ok {
			assert.Equal(t, tc.gpu, gpu)
			assert.Equal(t, tc.pid, pid)
			assert.InDelta(t, tc.sm, sm, 0)
		}
	}
}

func TestGPUProcessUsageMergesVRAMAndPmon(t *testing.T) {
	r := newGPUProcessReader(3*time.Second, t.Logf)
	now := time.Unix(1000, 0)
	r.now = func() time.Time { return now }

	_, err := r.ProcessUsage()
	require.ErrorContains(t, err, "compute-apps stream is down", "a dead stream is an error, not an idle GPU")
	require.ErrorContains(t, err, "pmon stream is down")
	r.appsUp.Store(true)
	r.pmonUp.Store(true)

	for _, l := range []string{"GPU-a, 42, 512", "GPU-b, 42, 256", "GPU-a, 43, [N/A]", "garbage", "GPU-a, x, 1"} {
		r.onAppsLine(l, now)
	}
	for _, l := range []string{
		"# gpu pid type sm mem enc dec command",
		"    0   42    C   30   5   -   -   python",
		"    1   42    C   10   5   -   -   python",
		"    0   44    C   20   5   -   -   render",
	} {
		r.onPmonLine(l, now)
	}

	usage, err := r.ProcessUsage()
	require.EqualError(t, err, "pid 43: memory not reported")
	assert.InDelta(t, 40, usage[42].SMPercent, 0, "SM use sums across GPUs")
	assert.Equal(t, uint64(768*mib), usage[42].VRAMBytes, "VRAM sums across GPUs")
	assert.InDelta(t, 20, usage[44].SMPercent, 0)
	_, has43 := usage[43]
	assert.False(t, has43, "unknown memory is not recorded as zero")

	now = now.Add(4 * time.Second)
	usage, err = r.ProcessUsage()
	require.NoError(t, err)
	assert.Empty(t, usage, "stale samples drop out")
}
