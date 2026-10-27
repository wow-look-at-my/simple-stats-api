//go:build linux

package sources

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestVolumeOf(t *testing.T) {
	assert.Equal(t, "", volumeOf("/d/volumes", "/d/volumes"))
	assert.Equal(t, "ws", volumeOf("/d/volumes", "/d/volumes/ws"))
	assert.Equal(t, "ws", volumeOf("/d/volumes", "/d/volumes/ws/_data/a/b"))
	assert.Equal(t, outsideVolumes, volumeOf("/d/volumes", "/d/volumes-old/ws"))
	assert.Equal(t, outsideVolumes, volumeOf("/d/volumes", "/d/image"))
}

func TestWatchParseOverflow(t *testing.T) {
	var all int
	w := &volumeWatch{all: func() { all++ }, mark: func(string) { t.Fatal("an overflow names no volume") }}
	ev := make([]byte, fanEventHeader)
	binary.NativeEndian.PutUint32(ev[0:], fanEventHeader)
	binary.NativeEndian.PutUint16(ev[6:], fanEventHeader)
	binary.NativeEndian.PutUint64(ev[8:], unix.FAN_Q_OVERFLOW)
	binary.NativeEndian.PutUint32(ev[16:], ^uint32(0))
	w.parse(append(ev, ev...))
	assert.Equal(t, 2, all)

	// A short or broken record stops the parse instead of reading past the buffer.
	w.parse(ev[:10])
	bad := append([]byte(nil), ev...)
	binary.NativeEndian.PutUint32(bad[0:], 1000)
	w.parse(bad)
	assert.Equal(t, 2, all)
}

// The kernel test needs CAP_SYS_ADMIN and CAP_DAC_READ_SEARCH. Without them
// the source uses the walk on a timer, which the other tests cover.
func TestWatchVolumesSeesAWrite(t *testing.T) {
	root := makeVolumes(t, "ws", "other")
	dir := filepath.Join(root, "volumes")
	marks := make(chan string, 64)
	w, err := watchVolumes(dir, []string{dir}, func(n string) { marks <- n }, func() { marks <- "*" }, func() error { return nil })
	if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EXDEV) || errors.Is(err, unix.ENODEV) || errors.Is(err, unix.EOPNOTSUPP) {
		t.Skipf("this kernel or sandbox has no filesystem watch here: %v", err)
	}
	require.NoError(t, err)
	defer w.Close()

	require.NoError(t, os.MkdirAll(filepath.Join(dir, "ws", "_data", "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ws", "_data", "sub", "f"), []byte("x"), 0o644))
	deadline := time.After(5 * time.Second)
	for {
		select {
		case n := <-marks:
			if n == "ws" {
				require.NoError(t, w.Close())
				require.NoError(t, w.Close(), "a second Close is safe")
				return
			}
			assert.NotEqual(t, "other", n, "a write in ws marks only ws")
		case <-deadline:
			t.Fatal("no mark for the write in ws")
		}
	}
}
