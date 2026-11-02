//go:build linux

package sources

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// waitMark reads marks until want arrives. Another volume's mark fails the
// test. It then drains the marks that the same change also raised.
func waitMark(t *testing.T, marks <-chan string, want string, other string) {
	t.Helper()
	defer func() {
		for {
			select {
			case <-marks:
			case <-time.After(100 * time.Millisecond):
				return
			}
		}
	}()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case n := <-marks:
			if n == want {
				return
			}
			require.NotEqual(t, other, n, "a change in %s marks only %s", want, want)
		case <-deadline:
			t.Fatalf("no mark for %q", want)
		}
	}
}

// inotify needs no capability, so this test runs everywhere.
func TestInotifyWatchSeesChanges(t *testing.T) {
	root := makeVolumes(t, "iw", "other")
	dir := filepath.Join(root, "volumes")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "iw", "_data", "deep", "er"), 0o755))
	marks := make(chan string, 1024)
	w, err := watchInotify(dir, func(n string) { marks <- n }, func() { marks <- "*" }, func() error { return nil })
	require.NoError(t, err)
	defer w.Close()
	waitMark(t, marks, "*", "")
	assert.True(t, w.Covers("iw"))
	assert.True(t, w.Covers("other"))

	// A write in a directory that existed at the start.
	require.NoError(t, os.WriteFile(filepath.Join(dir, "iw", "_data", "deep", "er", "f"), []byte("x"), 0o644))
	waitMark(t, marks, "iw", "other")

	// A write in a directory made after the start.
	sub := filepath.Join(dir, "other", "_data", "new", "sub")
	require.NoError(t, os.MkdirAll(sub, 0o755))
	waitMark(t, marks, "other", "iw")
	require.Eventually(t, func() bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		for _, d := range w.wds {
			if d.path == sub {
				return true
			}
		}
		return false
	}, 5*time.Second, 5*time.Millisecond, "the new directory gets a watch")
	require.NoError(t, os.WriteFile(filepath.Join(sub, "f"), []byte("x"), 0o644))
	waitMark(t, marks, "other", "iw")

	// A new volume: Docker makes the directory, then _data.
	require.NoError(t, os.Mkdir(filepath.Join(dir, "late"), 0o755))
	require.NoError(t, os.Mkdir(filepath.Join(dir, "late", "_data"), 0o755))
	require.Eventually(t, func() bool { return w.Covers("late") }, 5*time.Second, 5*time.Millisecond, "a new volume is covered")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "late", "_data", "f"), []byte("x"), 0o644))
	waitMark(t, marks, "late", "iw")

	require.NoError(t, w.Close())
	require.NoError(t, w.Close(), "a second Close is safe")
}

// A volume that does not fit the watch budget is not covered.
func TestInotifyWatchBudget(t *testing.T) {
	root := makeVolumes(t, "small")
	dir := filepath.Join(root, "volumes")
	big := filepath.Join(dir, "big", "_data")
	for i := 0; i < 10; i++ {
		require.NoError(t, os.MkdirAll(filepath.Join(big, "d"+itoa(i)), 0o755))
	}
	w := &inotifyWatch{dir: dir, budget: 6, wds: map[int32]inotifyDir{}, full: map[string]bool{}}
	fd, err := watchInotify(dir, func(string) {}, func() {}, func() error { return nil })
	require.NoError(t, err)
	w.fd = fd.fd
	defer fd.Close()
	w.addVolume("small")
	w.addVolume("big")
	assert.True(t, w.Covers("small"), "small and small/_data take 2 of the 6 watches")
	assert.False(t, w.Covers("big"), "big needs 12 watches and 4 are left")
}
