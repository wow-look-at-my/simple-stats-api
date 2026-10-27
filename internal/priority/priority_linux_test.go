//go:build linux

package priority

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func ioprioGet(t *testing.T, tid int) int {
	t.Helper()
	const ioprioGetSyscall = unix.SYS_IOPRIO_GET
	v, _, errno := unix.Syscall(ioprioGetSyscall, ioprioWhoProcess, uintptr(tid), 0)
	require.Zero(t, errno)
	return int(v)
}

// The test goroutine keeps its thread locked, so the runtime destroys the
// thread at the end and no other test runs at idle priority.
func TestBackgroundLowersOnlyThisThread(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		require.NoError(t, Background())
		attr, err := unix.SchedGetAttr(0, 0)
		require.NoError(t, err)
		assert.Equal(t, uint32(unix.SCHED_IDLE), attr.Policy)
		assert.Equal(t, ioprioClassIdle, ioprioGet(t, 0)>>ioprioClassShift)
	}()
	<-done

	// The lowered thread is gone or parked, so this goroutine runs on another.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	attr, err := unix.SchedGetAttr(0, 0)
	require.NoError(t, err)
	assert.NotEqual(t, uint32(unix.SCHED_IDLE), attr.Policy, "other threads keep their policy")
}

func TestRaiseSetsEveryThread(t *testing.T) {
	nice, err := unix.Getpriority(unix.PRIO_PROCESS, 0)
	require.NoError(t, err)
	// Raise to the current value needs no privilege.
	require.NoError(t, Raise(20-nice))
	assert.Equal(t, ioprioClassBE, ioprioGet(t, unix.Getpid())>>ioprioClassShift)
}
