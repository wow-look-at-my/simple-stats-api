//go:build linux

// watchMask is every change that can alter the space a directory tree takes.

package sources

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// watchMask is every change that can alter the space a directory tree takes.
const watchMask = unix.FAN_MODIFY | unix.FAN_ATTRIB | unix.FAN_CREATE | unix.FAN_DELETE |
	unix.FAN_MOVED_FROM | unix.FAN_MOVED_TO | unix.FAN_ONDIR

// watchCacheSize bounds the map from a directory handle to its volume.
const watchCacheSize = 1 << 16

// fanotify event layout from linux/fanotify.h.
const (
	fanEventHeader = 24 // struct fanotify_event_metadata
	fanInfoHeader  = 4  // struct fanotify_event_info_header
	fanFidOffset   = fanInfoHeader + 8
	fanHandleData  = fanFidOffset + 8
)

// volumeWatch tells which volume changed. It marks each filesystem as a whole
// with fanotify, so it holds one descriptor per filesystem, not one per file.
type volumeWatch struct {
	fd     int
	stopFd int
	dir    string
	mounts map[[2]int32]int
	cache  map[string]string
	mark   func(name string)
	all    func()
	done   chan struct{}
	closer sync.Once
}

// watchVolumes marks the filesystem of each path. mark gets the volume name
// of each change, or "" for a change in the volumes directory itself. all
// runs when the kernel drops events, because then any volume can be stale.
func watchVolumes(dir string, paths []string, mark func(string), all func(), lower func() error) (_ *volumeWatch, err error) {
	fd, err := unix.FanotifyInit(unix.FAN_CLASS_NOTIF|unix.FAN_CLOEXEC|unix.FAN_NONBLOCK|unix.FAN_REPORT_DFID_NAME, unix.O_RDONLY|unix.O_LARGEFILE)
	if err != nil {
		return nil, fmt.Errorf("fanotify_init: %w", err)
	}
	w := &volumeWatch{fd: fd, stopFd: -1, dir: dir, mounts: map[[2]int32]int{}, cache: map[string]string{}, mark: mark, all: all, done: make(chan struct{})}
	defer func() {
		if err != nil {
			w.release()
		}
	}()
	for _, p := range paths {
		if err := unix.FanotifyMark(fd, unix.FAN_MARK_ADD|unix.FAN_MARK_FILESYSTEM, watchMask, unix.AT_FDCWD, p); err != nil {
			return nil, fmt.Errorf("fanotify_mark %s: %w", p, err)
		}
		var fs unix.Statfs_t
		if err := unix.Statfs(p, &fs); err != nil {
			return nil, err
		}
		if _, ok := w.mounts[fs.Fsid.Val]; ok {
			continue
		}
		mfd, err := unix.Open(p, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
		if err != nil {
			return nil, err
		}
		w.mounts[fs.Fsid.Val] = mfd
	}
	if err := w.probe(); err != nil {
		return nil, err
	}
	if w.stopFd, err = unix.Eventfd(0, unix.EFD_CLOEXEC); err != nil {
		return nil, err
	}
	ready := make(chan error)
	go w.read(lower, ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return w, nil
}

// probe proves that a directory handle opens, which needs CAP_DAC_READ_SEARCH.
func (w *volumeWatch) probe() error {
	h, _, err := unix.NameToHandleAt(unix.AT_FDCWD, w.dir, 0)
	if err != nil {
		return fmt.Errorf("name_to_handle_at %s: %w", w.dir, err)
	}
	var fs unix.Statfs_t
	if err := unix.Statfs(w.dir, &fs); err != nil {
		return err
	}
	mfd, ok := w.mounts[fs.Fsid.Val]
	if !ok {
		return fmt.Errorf("%s is not on a marked filesystem", w.dir)
	}
	fd, err := unix.OpenByHandleAt(mfd, h, unix.O_PATH|unix.O_CLOEXEC)
	if err != nil {
		return fmt.Errorf("open_by_handle_at: %w", err)
	}
	return unix.Close(fd)
}

// read runs on its own thread at idle priority. When it falls behind, the
// kernel reports an overflow and every volume is walked again.
func (w *volumeWatch) read(lower func() error, ready chan<- error) {
	defer close(w.done)
	// Never unlocked: the runtime destroys the idle thread when read returns.
	runtime.LockOSThread()
	if err := lower(); err != nil {
		ready <- fmt.Errorf("lower watch priority: %w", err)
		return
	}
	close(ready)
	buf := make([]byte, 64<<10)
	fds := []unix.PollFd{{Fd: int32(w.fd), Events: unix.POLLIN}, {Fd: int32(w.stopFd), Events: unix.POLLIN}}
	for {
		if _, err := unix.Poll(fds, -1); err != nil && !errors.Is(err, unix.EINTR) {
			w.all()
			return
		}
		if fds[1].Revents != 0 {
			return
		}
		for {
			n, err := unix.Read(w.fd, buf)
			if err != nil {
				break
			}
			w.parse(buf[:n])
		}
	}
}

// parse reads every event in b.
func (w *volumeWatch) parse(b []byte) {
	for len(b) >= fanEventHeader {
		n := int(binary.NativeEndian.Uint32(b[0:]))
		meta := int(binary.NativeEndian.Uint16(b[6:]))
		if n < fanEventHeader || n > len(b) || meta > n {
			return
		}
		if fd := int32(binary.NativeEndian.Uint32(b[16:])); fd >= 0 {
			unix.Close(int(fd))
		}
		if binary.NativeEndian.Uint64(b[8:])&unix.FAN_Q_OVERFLOW != 0 {
			w.all()
		} else {
			w.info(b[meta:n])
		}
		b = b[n:]
	}
}

// info finds the directory handle in the info records of one event.
func (w *volumeWatch) info(rec []byte) {
	for len(rec) >= fanInfoHeader {
		typ := rec[0]
		n := int(binary.NativeEndian.Uint16(rec[2:]))
		if n < fanInfoHeader || n > len(rec) {
			return
		}
		if (typ == unix.FAN_EVENT_INFO_TYPE_FID || typ == unix.FAN_EVENT_INFO_TYPE_DFID || typ == unix.FAN_EVENT_INFO_TYPE_DFID_NAME) && n >= fanHandleData {
			var fsid [2]int32
			fsid[0] = int32(binary.NativeEndian.Uint32(rec[fanInfoHeader:]))
			fsid[1] = int32(binary.NativeEndian.Uint32(rec[fanInfoHeader+4:]))
			size := int(binary.NativeEndian.Uint32(rec[fanFidOffset:]))
			kind := int32(binary.NativeEndian.Uint32(rec[fanFidOffset+4:]))
			if fanHandleData+size <= n {
				w.resolve(fsid, kind, rec[fanHandleData:fanHandleData+size])
			}
		}
		rec = rec[n:]
	}
}

// resolve maps a directory handle to its volume and marks it. A handle
// outside the volumes directory maps to nothing.
func (w *volumeWatch) resolve(fsid [2]int32, kind int32, handle []byte) {
	key := strconv.Itoa(int(fsid[0])) + ":" + strconv.Itoa(int(fsid[1])) + ":" + strconv.Itoa(int(kind)) + ":" + string(handle)
	name, ok := w.cache[key]
	if !ok {
		name = w.lookup(fsid, kind, handle)
		if len(w.cache) >= watchCacheSize {
			clear(w.cache)
		}
		w.cache[key] = name
	}
	if name != outsideVolumes {
		w.mark(name)
	}
}

// outsideVolumes is a cache value for a directory that no volume contains.
const outsideVolumes = "\x00"

func (w *volumeWatch) lookup(fsid [2]int32, kind int32, handle []byte) string {
	mfd, ok := w.mounts[fsid]
	if !ok {
		return outsideVolumes
	}
	fd, err := unix.OpenByHandleAt(mfd, unix.NewFileHandle(kind, handle), unix.O_PATH|unix.O_CLOEXEC)
	if err != nil {
		// The directory is gone. Its parent gets an event of its own.
		return outsideVolumes
	}
	path, err := os.Readlink("/proc/self/fd/" + strconv.Itoa(fd))
	unix.Close(fd)
	if err != nil {
		return outsideVolumes
	}
	return volumeOf(w.dir, path)
}

// volumeOf gives the volume that contains path, "" for dir itself, and
// outsideVolumes for a path outside dir.
func volumeOf(dir, path string) string {
	if path == dir {
		return ""
	}
	rel, ok := strings.CutPrefix(path, dir+string(filepath.Separator))
	if !ok {
		return outsideVolumes
	}
	name, _, _ := strings.Cut(rel, string(filepath.Separator))
	return name
}

// Covers is true for every volume: the marks cover whole filesystems.
func (w *volumeWatch) Covers(string) bool { return true }

// Close stops the reader and releases every descriptor.
func (w *volumeWatch) Close() error {
	w.closer.Do(func() {
		var one [8]byte
		binary.NativeEndian.PutUint64(one[:], 1)
		unix.Write(w.stopFd, one[:])
		<-w.done
		w.release()
	})
	return nil
}

func (w *volumeWatch) release() {
	for _, fd := range w.mounts {
		unix.Close(fd)
	}
	if w.stopFd >= 0 {
		unix.Close(w.stopFd)
	}
	unix.Close(w.fd)
}
