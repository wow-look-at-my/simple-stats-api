package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestSystemSourceMissingCtxt(t *testing.T) {
	dir := systemDir(t)
	writeStat(t, dir, "")
	assert.ErrorContains(t, NewSystemSource(testRegistry(), dir, 4).Update(context.Background()), "no ctxt line")
}

func TestSystemSourceMissingProcsRunning(t *testing.T) {
	dir := systemDir(t)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte("cpu  1 2 3 4\ncpu0 1 2 3 4\nctxt 5\n"), 0644))
	assert.ErrorContains(t, NewSystemSource(testRegistry(), dir, 4).Update(context.Background()), "no procs_running line")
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
