// smiRestart is the fixed delay before a dead nvidia-smi child starts again.

package sources

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os/exec"
	"strconv"
	"sync/atomic"
	"time"
)

// smiRestart is the fixed delay before a dead nvidia-smi child starts again.
const smiRestart = 5 * time.Second

// smiStarter starts a long-running nvidia-smi and returns its stdout and a wait function.
type smiStarter func(ctx context.Context, args ...string) (io.Reader, func() error, error)

func startSMI(start Starter) smiStarter {
	return func(ctx context.Context, args ...string) (io.Reader, func() error, error) {
		cmd := exec.CommandContext(ctx, "nvidia-smi", args...)
		out, err := cmd.StdoutPipe()
		if err != nil {
			return nil, nil, err
		}
		if err := start.start(cmd); err != nil {
			return nil, nil, err
		}
		return out, cmd.Wait, nil
	}
}

// loopArgs makes a query repeat inside one nvidia-smi process at the sample interval.
func loopArgs(query []string, interval time.Duration) []string {
	ms := max(interval.Milliseconds(), 1)
	return append(append([]string{}, query...), "-lms", strconv.FormatInt(ms, 10))
}

// freshWindow is how old a streamed reading may be before it counts as missing.
func freshWindow(interval time.Duration) time.Duration {
	return max(3*interval, 3*time.Second)
}

// followSMI keeps one nvidia-smi child alive until ctx ends, and gives each stdout line to onLine.
// up, when set, is true only while the child runs. logf receives a line for each stop.
func followSMI(ctx context.Context, start smiStarter, args []string, onLine func(line string, at time.Time), up *atomic.Bool, logf func(format string, args ...any)) {
	for {
		err := streamSMI(ctx, start, args, onLine, up)
		if ctx.Err() != nil {
			return
		}
		logf("gpu: nvidia-smi %s stopped (%v); its metrics go stale until it restarts in %s", args[0], err, smiRestart)
		select {
		case <-ctx.Done():
			return
		case <-time.After(smiRestart):
		}
	}
}

func streamSMI(ctx context.Context, start smiStarter, args []string, onLine func(string, time.Time), up *atomic.Bool) error {
	out, wait, err := start(ctx, args...)
	if err != nil {
		return err
	}
	if up != nil {
		up.Store(true)
		defer up.Store(false)
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		onLine(sc.Text(), time.Now())
	}
	return errors.Join(sc.Err(), wait(), errors.New("stream ended"))
}
