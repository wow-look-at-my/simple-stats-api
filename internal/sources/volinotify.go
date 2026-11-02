//go:build linux

// inotifyWatch tells which volume changed without any capability.

package sources

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

// inotifyMask is every change in a directory that can alter the space its tree takes.
const inotifyMask = unix.IN_MODIFY | unix.IN_ATTRIB | unix.IN_CREATE | unix.IN_DELETE |
	unix.IN_MOVED_FROM | unix.IN_MOVED_TO | unix.IN_DELETE_SELF | unix.IN_ONLYDIR

// inotifyShare is the part of fs.inotify.max_user_watches the watch may take.
const inotifyShare = 2

// inotifyDir is what one watch descriptor watches.
type inotifyDir struct {
	vol  string // "" for the volumes directory itself
	path string
}

// inotifyWatch holds one inotify watch per directory under the volumes
// directory. A volume counts as covered only when every one of its
// directories has a watch. The other volumes stay on timed walks.
type inotifyWatch struct {
	fd     int
	stopFd int
	dir    string
	budget int
	mark   func(string)
	all    func()
	done   chan struct{}
	closer sync.Once
	stop   atomic.Bool

	mu     sync.Mutex
	wds    map[int32]inotifyDir
	full   map[string]bool
	warned bool
}

// watchInotify starts the watch. The reader thread runs at idle priority and
// adds the watches before it reads events, so startup does not wait for it.
func watchInotify(dir string, mark func(string), all func(), lower func() error) (*inotifyWatch, error) {
	max, err := os.ReadFile("/proc/sys/fs/inotify/max_user_watches")
	if err != nil {
		return nil, fmt.Errorf("read the inotify watch limit: %w", err)
	}
	limit, err := strconv.Atoi(strings.TrimSpace(string(max)))
	if err != nil {
		return nil, fmt.Errorf("inotify watch limit %q: %w", max, err)
	}
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC | unix.IN_NONBLOCK)
	if err != nil {
		return nil, fmt.Errorf("inotify_init1: %w", err)
	}
	stopFd, err := unix.Eventfd(0, unix.EFD_CLOEXEC)
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	w := &inotifyWatch{fd: fd, stopFd: stopFd, dir: dir, budget: limit / inotifyShare, mark: mark, all: all,
		done: make(chan struct{}), wds: map[int32]inotifyDir{}, full: map[string]bool{}}
	if _, err := w.add("", dir); err != nil {
		w.release()
		return nil, fmt.Errorf("inotify_add_watch %s: %w", dir, err)
	}
	ready := make(chan error)
	go w.read(lower, ready)
	if err := <-ready; err != nil {
		return nil, err
	}
	return w, nil
}

// Covers tells whether every directory of the volume has a watch.
func (w *inotifyWatch) Covers(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.full[name]
}

// add puts one watch on path. It reports false when the budget is spent.
func (w *inotifyWatch) add(vol, path string) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.wds) >= w.budget {
		return false, nil
	}
	wd, err := unix.InotifyAddWatch(w.fd, path, inotifyMask)
	if errors.Is(err, unix.ENOSPC) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	w.wds[int32(wd)] = inotifyDir{vol: vol, path: path}
	return true, nil
}

// addVolume watches a volume directory and the tree under its _data.
func (w *inotifyWatch) addVolume(name string) {
	path := filepath.Join(w.dir, name)
	if ok, err := w.add(name, path); err != nil || !ok {
		w.setFull(name, false)
		return
	}
	data := filepath.Join(path, "_data")
	if !isDir(data) {
		// Docker makes _data after the volume directory. Its IN_CREATE adds it.
		w.setFull(name, false)
		return
	}
	w.setFull(name, w.addTree(name, data))
}

// addTree watches every directory under root. It reports false when a
// directory has no watch: the budget ran out, or it could not be read.
func (w *inotifyWatch) addTree(vol, root string) bool {
	full := true
	stack := []string{root}
	for len(stack) > 0 {
		if w.stop.Load() {
			return false
		}
		path := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		ok, err := w.add(vol, path)
		if errors.Is(err, unix.ENOENT) {
			continue
		}
		if err != nil || !ok {
			if err == nil {
				w.warnBudget()
			}
			return false
		}
		entries, err := os.ReadDir(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			full = false
			continue
		}
		for _, e := range entries {
			if e.IsDir() {
				stack = append(stack, filepath.Join(path, e.Name()))
			}
		}
	}
	return full
}

func (w *inotifyWatch) warnBudget() {
	w.mu.Lock()
	first := !w.warned
	w.warned = true
	n := len(w.wds)
	w.mu.Unlock()
	if first {
		log.Printf("ERROR: volumes: the inotify watch stopped at %d directories (half of fs.inotify.max_user_watches). The volumes it does not cover are walked on a timer. Raise fs.inotify.max_user_watches on the host to cover them.", n)
	}
}

func (w *inotifyWatch) setFull(name string, full bool) {
	w.mu.Lock()
	w.full[name] = full
	w.mu.Unlock()
}

// read adds the watches, then reads events until Close.
func (w *inotifyWatch) read(lower func() error, ready chan<- error) {
	defer close(w.done)
	// Never unlocked: the runtime destroys the idle thread when read returns.
	runtime.LockOSThread()
	if err := lower(); err != nil {
		ready <- fmt.Errorf("lower watch priority: %w", err)
		return
	}
	close(ready)
	entries, _ := os.ReadDir(w.dir)
	for _, e := range entries {
		if e.IsDir() && validSegment(e.Name()) {
			w.addVolume(e.Name())
		}
	}
	w.mu.Lock()
	n, covered := len(w.wds), 0
	for _, f := range w.full {
		if f {
			covered++
		}
	}
	vols := len(w.full)
	w.mu.Unlock()
	log.Printf("volumes: inotify watch on %d directories covers %d of %d volumes.", n, covered, vols)
	// Changes during the setup have no event. A walk of each volume catches them.
	w.all()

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
			if err != nil || n <= 0 {
				break
			}
			w.parse(buf[:n])
		}
	}
}

// parse reads every event in b.
func (w *inotifyWatch) parse(b []byte) {
	for len(b) >= unix.SizeofInotifyEvent {
		wd := int32(binary.NativeEndian.Uint32(b[0:]))
		mask := binary.NativeEndian.Uint32(b[4:])
		n := int(binary.NativeEndian.Uint32(b[12:]))
		if unix.SizeofInotifyEvent+n > len(b) {
			return
		}
		name := strings.TrimRight(string(b[unix.SizeofInotifyEvent:unix.SizeofInotifyEvent+n]), "\x00")
		b = b[unix.SizeofInotifyEvent+n:]
		w.event(wd, mask, name)
	}
}

func (w *inotifyWatch) event(wd int32, mask uint32, name string) {
	if mask&unix.IN_Q_OVERFLOW != 0 {
		w.all()
		return
	}
	w.mu.Lock()
	d, ok := w.wds[wd]
	if mask&unix.IN_IGNORED != 0 {
		delete(w.wds, wd)
	}
	w.mu.Unlock()
	if !ok {
		return
	}
	newDir := mask&unix.IN_ISDIR != 0 && mask&(unix.IN_CREATE|unix.IN_MOVED_TO) != 0 && name != ""
	if d.vol == "" {
		// A change in the volumes directory: a volume came or went.
		if newDir && validSegment(name) {
			w.addVolume(name)
		} else if mask&unix.IN_ISDIR != 0 && mask&(unix.IN_DELETE|unix.IN_MOVED_FROM) != 0 {
			w.mu.Lock()
			delete(w.full, name)
			w.mu.Unlock()
		}
		w.mark("")
		return
	}
	if newDir {
		child := filepath.Join(d.path, name)
		if child == filepath.Join(w.dir, d.vol, "_data") {
			w.setFull(d.vol, w.addTree(d.vol, child))
		} else if !w.addTree(d.vol, child) {
			w.setFull(d.vol, false)
		}
	}
	w.mark(d.vol)
}

// Close stops the reader and releases the descriptors.
func (w *inotifyWatch) Close() error {
	w.closer.Do(func() {
		w.stop.Store(true)
		var one [8]byte
		binary.NativeEndian.PutUint64(one[:], 1)
		unix.Write(w.stopFd, one[:])
		<-w.done
		w.release()
	})
	return nil
}

func (w *inotifyWatch) release() {
	unix.Close(w.stopFd)
	unix.Close(w.fd)
}
