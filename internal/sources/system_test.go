package sources

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func writeStat(t *testing.T, dir string, ctxt string) {
	t.Helper()
	body := "cpu  1 2 3 4 5 6 7 0 0 0\ncpu0 1 2 3 4 5 6 7 0 0 0\nintr 1 2\n" + ctxt + "btime 1\nprocs_running 3\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(body), 0644))
}

func systemDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loadavg"), []byte("6.00 1.25 2.00 1/234 5678\n"), 0644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "uptime"), []byte("12345.67 98765.43\n"), 0644))
	writeStat(t, dir, "ctxt 1000\n")
	return dir
}

func TestSystemSourceUpdate(t *testing.T) {
	dir := systemDir(t)
	s := NewSystemSource(testRegistry(), dir, 4)
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	require.NoError(t, s.Update(context.Background()))

	assert.Equal(t, 6.00, s.load1.Value())
	assert.Equal(t, 1.5, s.load1Core.Value(), "6 runnable on 4 cores")
	assert.Equal(t, 1.25, s.load5.Value())
	assert.Equal(t, 2.00, s.load15.Value())
	assert.Equal(t, 12345.67, s.uptime.Value())
	assert.Equal(t, 3.0, s.running.Value())
	assert.Equal(t, 0.0, s.ctxt.Value(), "a rate needs two readings")

	writeStat(t, dir, "ctxt 5000\n")
	now = now.Add(2 * time.Second)
	require.NoError(t, s.Update(context.Background()))
	assert.Equal(t, 2000.0, s.ctxt.Value(), "4000 switches over 2s")
}

// A ctxt counter that went backwards, as after a host change, must not read as a huge rate.
func TestSystemSourceCtxtBackwards(t *testing.T) {
	dir := systemDir(t)
	s := NewSystemSource(testRegistry(), dir, 4)
	require.NoError(t, s.Update(context.Background()))
	writeStat(t, dir, "ctxt 10\n")
	require.NoError(t, s.Update(context.Background()))
	assert.Equal(t, 0.0, s.ctxt.Value())
}

// The /proc of a cosmo program on macOS has no ctxt and no procs_running line. The other metrics still read.
func TestSystemSourceWithoutTheCountersMacOSLacks(t *testing.T) {
	dir := systemDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte("cpu  1 2 3 4 0 0 0 0 0 0\ncpu0 1 2 3 4 0 0 0 0 0 0\nbtime 1\n"), 0644))
	var lines []string
	reg := metrics.NewRegistry(metrics.Config{Interval: time.Second, HistorySize: 5, Logf: func(format string, args ...any) {
		lines = append(lines, fmt.Sprintf(format, args...))
	}})
	s := NewSystemSource(reg, dir, 4)
	for range 3 {
		require.NoError(t, s.Update(context.Background()))
	}

	assert.Equal(t, 12345.67, s.uptime.Value(), "what comes after the counters is still read")
	var paths []string
	for _, m := range reg.Reported() {
		paths = append(paths, m.Path())
	}
	assert.Contains(t, paths, client.SystemUptime)
	assert.NotContains(t, paths, client.SystemCtxt, "unknown is not zero")
	assert.NotContains(t, paths, client.SystemRunning, "unknown is not zero")
	require.Len(t, lines, 2, "each missing counter is named one time")
	assert.Contains(t, lines[0], "no ctxt line")
	assert.Contains(t, lines[1], "no procs_running line")
}

func TestSystemSourceMalformedCounters(t *testing.T) {
	for _, line := range []string{"ctxt many", "procs_running many", "procs_running -1"} {
		dir := systemDir(t)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(line+"\n"), 0644))
		name, _, _ := strings.Cut(line, " ")
		assert.ErrorContains(t, NewSystemSource(testRegistry(), dir, 4).Update(context.Background()), name)
	}
}

func TestSystemSourceMissingLoadavg(t *testing.T) {
	s := NewSystemSource(testRegistry(), "/nonexistent", 4)
	assert.Error(t, s.Update(context.Background()))
}

func TestSystemSourceClose(t *testing.T) {
	assert.NoError(t, NewSystemSource(testRegistry(), "/tmp", 4).Close())
}

// A missing /proc/uptime must fail the tick instead of leaving uptime stale
// while the tick reports success.
func TestSystemSourceMissingUptime(t *testing.T) {
	dir := systemDir(t)
	require.NoError(t, os.Remove(filepath.Join(dir, "uptime")))

	s := NewSystemSource(testRegistry(), dir, 4)
	assert.Error(t, s.Update(context.Background()))
}

func TestSystemSourceMalformedLoadavg(t *testing.T) {
	dir := systemDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "loadavg"), []byte("0.50\n"), 0644))

	s := NewSystemSource(testRegistry(), dir, 4)
	assert.Error(t, s.Update(context.Background()))
}
