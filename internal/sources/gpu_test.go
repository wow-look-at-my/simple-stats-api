package sources

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"stats-api/internal/metrics"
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

func TestGPUSourceRegistersOnlyReportedFields(t *testing.T) {
	reg := newTestRegistry()
	smi := fakeSMI{gpuQueryArgs[0]: "0, 8192, 45, 1024, 61, [Not Supported]\n"}
	m := NewManager(reg)
	_, procs, err := initGPUSources(context.Background(), reg, m, smi.run, func(context.Context) (io.Reader, func() error, error) {
		return nil, nil, errors.New("no pmon in test")
	})
	require.NoError(t, err)
	require.NotNil(t, procs)

	m.Tick(context.Background())
	v, ok := metricValue(t, reg, "gpu/0/utilization")
	require.True(t, ok)
	assert.InDelta(t, 45, v, 0)
	v, ok = metricValue(t, reg, "gpu/0/vram")
	require.True(t, ok)
	assert.InDelta(t, 1024*mib, v, 0)
	_, ok = metricValue(t, reg, "gpu/0/fan_speed")
	assert.False(t, ok, "a field the device does not report stays unregistered")
}

func TestGPUSourceUpdateReportsLostField(t *testing.T) {
	reg := newTestRegistry()
	first, err := parseGPUQuery([]byte("0, 8192, 45, 1024, 61, 30\n"))
	require.NoError(t, err)
	smi := fakeSMI{gpuQueryArgs[0]: "0, 8192, [N/A], 1024, 61, 30\n"}
	s := newGPUSource(reg, smi.run, first)
	require.ErrorContains(t, s.Update(context.Background()), "gpu 0 utilization: not reported")

	smi[gpuQueryArgs[0]] = ""
	require.ErrorContains(t, s.Update(context.Background()), "gpu 0: missing from nvidia-smi output")
}

func TestInitGPUSourcesWithoutNvidiaSMI(t *testing.T) {
	reg := newTestRegistry()
	fail := func(context.Context, ...string) ([]byte, error) { return nil, errors.New("executable file not found") }
	cleanup, procs, err := initGPUSources(context.Background(), reg, NewManager(reg), fail, startPmon)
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
	smi := fakeSMI{computeAppsArgs[0]: "42, 512\n43, [N/A]\n"}
	r := newGPUProcessReader(smi.run)
	now := time.Unix(1000, 0)
	r.now = func() time.Time { return now }

	pmon := "# gpu pid type sm mem enc dec command\n" +
		"    0   42    C   30   5   -   -   python\n" +
		"    1   42    C   10   5   -   -   python\n" +
		"    0   44    C   20   5   -   -   render\n"
	err := r.stream(context.Background(), func(context.Context) (io.Reader, func() error, error) {
		return strings.NewReader(pmon), func() error { return nil }, nil
	})
	require.ErrorContains(t, err, "stream ended")

	usage, err := r.ProcessUsage()
	require.ErrorContains(t, err, "pid 43: memory not reported")
	assert.InDelta(t, 40, usage[42].SMPercent, 0, "SM use sums across GPUs")
	assert.Equal(t, uint64(512*mib), usage[42].VRAMBytes)
	assert.InDelta(t, 20, usage[44].SMPercent, 0)
	_, has43 := usage[43]
	assert.False(t, has43, "unknown memory is not recorded as zero")

	now = now.Add(pmonFresh + time.Second)
	delete(smi, computeAppsArgs[0])
	smi[computeAppsArgs[0]] = ""
	usage, err = r.ProcessUsage()
	require.NoError(t, err)
	assert.Empty(t, usage, "stale pmon samples drop out")
}
