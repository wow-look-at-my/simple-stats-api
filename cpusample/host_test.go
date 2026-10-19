package cpusample

import (
	"math"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// scriptedHost serves host counters that move by a set busy share at each read.
type scriptedHost struct {
	mu      sync.Mutex
	cpus    int
	share   float64
	running int
	err     error
	busy    uint64
	total   uint64
}

func (h *scriptedHost) HostStat() (HostStat, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.err != nil {
		return HostStat{}, h.err
	}
	const step = 1000
	h.total += step
	h.busy += uint64(math.Round(h.share * step))
	return HostStat{Busy: h.busy, Total: h.total, CPUs: h.cpus, Running: h.running + 1}, nil
}

func (h *scriptedHost) set(share float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.share = share
}

// setRunning sets how many tasks want a CPU, not counting the reader.
func (h *scriptedHost) setRunning(n int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.running = n
}

// snapshotHost serves fixed host reads in order, then the last one again.
type snapshotHost struct {
	reads []HostStat
	next  int
}

func (h *snapshotHost) HostStat() (HostStat, error) {
	st := h.reads[min(h.next, len(h.reads)-1)]
	h.next++
	return st, nil
}

func TestParseHostStatReadsTheAggregateLineAndCountsTheCPUs(t *testing.T) {
	text := "cpu  100 20 30 400 50 6 7 8 90 10\n" +
		"cpu0 50 10 15 200 25 3 3 4 45 5\n" +
		"cpu1 50 10 15 200 25 3 4 4 45 5\n" +
		"intr 12345 0 0\n" +
		"ctxt 999\n" +
		"btime 1700000000\n" +
		"procs_running 3\n"
	st, err := parseHostStat(text)
	require.NoError(t, err)
	assert.Equal(t, 2, st.CPUs)
	assert.Equal(t, uint64(100+20+30+6+7+8), st.Busy)
	assert.Equal(t, uint64(100+20+30+6+7+8+400+50), st.Total)
	assert.Equal(t, 3, st.Running)
}

func TestParseHostStatNeedsTheCountOfTasksThatWantACPU(t *testing.T) {
	_, err := parseHostStat("cpu 1 2 3 4\ncpu0 1 2 3 4\n")
	assert.ErrorContains(t, err, "procs_running", "a text with no such line is not a usable /proc/stat")
	_, err = parseHostStat("cpu 1 2 3 4\ncpu0 1 2 3 4\nprocs_running many\n")
	assert.ErrorContains(t, err, "procs_running")
}

func TestParseHostStatReadsAnOldKernelsShortLine(t *testing.T) {
	st, err := parseHostStat("cpu 100 20 30 400\ncpu0 100 20 30 400\nprocs_running 1\n")
	require.NoError(t, err)
	assert.Equal(t, uint64(150), st.Busy)
	assert.Equal(t, uint64(550), st.Total)
	assert.Equal(t, 1, st.CPUs)
}

func TestParseHostStatRefusesTextThatIsNotProcStat(t *testing.T) {
	for _, text := range []string{
		"",
		"cpu0 1 2 3 4\n",
		"cpu 1 2 3 4\n",
		"cpu 1 2 3\ncpu0 1 2 3\n",
		"cpu 1 2 x 4\ncpu0 1 2 3 4\n",
	} {
		_, err := parseHostStat(text)
		assert.Error(t, err, "%q", text)
	}
}

func TestTheHostSourceReadsThisHost(t *testing.T) {
	_, err := procStatSource{path: filepath.Join(t.TempDir(), "stat")}.HostStat()
	assert.Error(t, err, "a missing file is an error, not an idle host")

	if NewProcStatReader() == nil {
		assert.NotEqual(t, "linux", runtime.GOOS, "a Linux host has /proc/stat")
		return
	}
	st, err := procStatSource{path: "/proc/stat"}.HostStat()
	require.NoError(t, err)
	assert.Positive(t, st.CPUs)
	assert.GreaterOrEqual(t, st.Total, st.Busy)
}

func TestHostBusyComesFromTheChangeBetweenTwoReads(t *testing.T) {
	for _, tc := range []struct {
		name       string
		prev, next HostStat
		ok         bool
		busy       float64
	}{
		{"a quarter busy", HostStat{100, 400, 4, 1}, HostStat{200, 800, 4, 1}, true, 1},
		{"iowait went back, so busy is above the total", HostStat{100, 400, 2, 1}, HostStat{300, 500, 2, 1}, true, 2},
		{"no tick between the reads", HostStat{100, 400, 2, 1}, HostStat{100, 400, 2, 1}, false, 0},
		{"busy went back", HostStat{300, 400, 2, 1}, HostStat{200, 900, 2, 1}, false, 0},
	} {
		s := &Sampler{Host: NewCounterReader(&snapshotHost{reads: []HostStat{tc.prev, tc.next}})}
		var first, second Reading
		require.True(t, s.readHost(&first), tc.name)
		require.True(t, s.readHost(&second), tc.name)
		assert.False(t, first.HostOK, "%s: the first read is only a baseline", tc.name)
		assert.Equal(t, tc.ok, second.HostOK, tc.name)
		assert.InDelta(t, tc.busy, second.HostBusy, 1e-9, tc.name)
		assert.Equal(t, tc.next.CPUs, second.HostCPUs, tc.name)
	}
}
