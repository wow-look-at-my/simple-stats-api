//go:build linux

// Package priority sets the CPU and I/O priority of threads. Linux keeps both
// per thread, and a new thread copies them from the thread that creates it.

package priority

import (
	"fmt"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// I/O priority values from linux/ioprio.h.
const (
	ioprioWhoProcess = 1
	ioprioClassShift = 13
	ioprioClassBE    = 2
	ioprioClassIdle  = 3
)

func ioprioSet(tid, class, level int) error {
	_, _, errno := unix.Syscall(unix.SYS_IOPRIO_SET, ioprioWhoProcess, uintptr(tid), uintptr(class<<ioprioClassShift|level))
	if errno != 0 {
		return errno
	}
	return nil
}

// Background puts the calling thread in the idle CPU and idle I/O classes. It
// gets CPU and disk time only when nothing else wants them.
func Background() error {
	if err := unix.SchedSetAttr(0, &unix.SchedAttr{Policy: unix.SCHED_IDLE}, 0); err != nil {
		return fmt.Errorf("set SCHED_IDLE: %w", err)
	}
	if err := ioprioSet(0, ioprioClassIdle, 0); err != nil {
		return fmt.Errorf("set idle I/O class: %w", err)
	}
	return nil
}

// Raise sets every thread of the process to the nice value and to the highest
// best-effort I/O level. Threads that start later copy the setting. A negative
// nice value needs CAP_SYS_NICE.
func Raise(nice int) error {
	tasks, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return err
	}
	for _, t := range tasks {
		tid, err := strconv.Atoi(t.Name())
		if err != nil {
			continue
		}
		if err := unix.Setpriority(unix.PRIO_PROCESS, tid, nice); err != nil {
			return fmt.Errorf("set nice %d on thread %d: %w", nice, tid, err)
		}
		if err := ioprioSet(tid, ioprioClassBE, 0); err != nil {
			return fmt.Errorf("set I/O priority on thread %d: %w", tid, err)
		}
	}
	return nil
}
