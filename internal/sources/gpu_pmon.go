package sources

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

var computeAppsArgs = []string{"--query-compute-apps=pid,used_memory", "--format=csv,noheader,nounits"}

const (
	// pmonRestart is the fixed delay before a dead pmon stream starts again.
	pmonRestart = 5 * time.Second
	// pmonFresh is how old a pmon sample may be. pmon writes one line per process each second.
	pmonFresh = 3 * time.Second
)

// pmonStarter starts a streaming `nvidia-smi pmon` and returns its stdout and a wait function.
type pmonStarter func(ctx context.Context) (io.Reader, func() error, error)

func startPmon(ctx context.Context) (io.Reader, func() error, error) {
	cmd := exec.CommandContext(ctx, "nvidia-smi", "pmon", "-s", "u")
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return out, cmd.Wait, nil
}

// parsePmonLine reads one pmon data row: "gpu pid type sm mem ...".
// A header, an idle row ("-" for the pid) or a row with no SM sample gives ok=false.
func parsePmonLine(line string) (gpu, pid int, sm float64, ok bool) {
	f := strings.Fields(line)
	if len(f) < 4 || strings.HasPrefix(f[0], "#") {
		return 0, 0, 0, false
	}
	gpu, err1 := strconv.Atoi(f[0])
	pid, err2 := strconv.Atoi(f[1])
	sm, err3 := strconv.ParseFloat(f[3], 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return 0, 0, 0, false
	}
	return gpu, pid, sm, true
}

type smSample struct {
	pct float64
	at  time.Time
}

// gpuProcessReader merges per-process VRAM from a compute-apps query with SM
// utilization from a long-running pmon stream.
type gpuProcessReader struct {
	smi smiRunner
	now func() time.Time

	mu sync.Mutex
	sm map[[2]int]smSample // keyed by {gpu, pid}
}

func newGPUProcessReader(smi smiRunner) *gpuProcessReader {
	return &gpuProcessReader{smi: smi, now: time.Now, sm: map[[2]int]smSample{}}
}

// follow keeps a pmon stream alive until ctx ends, and restarts it on a fixed delay.
func (r *gpuProcessReader) follow(ctx context.Context, start pmonStarter) {
	for {
		err := r.stream(ctx, start)
		if ctx.Err() != nil {
			return
		}
		log.Printf("gpu: nvidia-smi pmon stopped (%v); per-container GPU utilization is stale until it restarts in %s", err, pmonRestart)
		select {
		case <-ctx.Done():
			return
		case <-time.After(pmonRestart):
		}
	}
}

func (r *gpuProcessReader) stream(ctx context.Context, start pmonStarter) error {
	out, wait, err := start(ctx)
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		gpu, pid, sm, ok := parsePmonLine(sc.Text())
		if !ok {
			continue
		}
		r.mu.Lock()
		r.sm[[2]int{gpu, pid}] = smSample{pct: sm, at: r.now()}
		r.mu.Unlock()
	}
	return errors.Join(sc.Err(), wait(), errors.New("stream ended"))
}

// ProcessUsage returns GPU use by host PID. A failed VRAM query is an error, and the SM figures still return.
func (r *gpuProcessReader) ProcessUsage() (map[int]GPUProcessUsage, error) {
	out := map[int]GPUProcessUsage{}
	var failed []string

	if raw, err := r.smi(context.Background(), computeAppsArgs...); err != nil {
		failed = append(failed, fmt.Sprintf("compute apps: %v", err))
	} else if rows, err := csvRows(raw); err != nil {
		failed = append(failed, fmt.Sprintf("compute apps: %v", err))
	} else {
		for _, row := range rows {
			if len(row) != 2 {
				failed = append(failed, fmt.Sprintf("compute apps: want 2 fields in %q", strings.Join(row, ",")))
				continue
			}
			pid, err := strconv.Atoi(row[0])
			if err != nil {
				failed = append(failed, fmt.Sprintf("compute apps: bad pid %q", row[0]))
				continue
			}
			mem := smiValue(row[1])
			if mem == nil {
				failed = append(failed, fmt.Sprintf("pid %d: memory not reported", pid))
				continue
			}
			u := out[pid]
			u.VRAMBytes += uint64(*mem * mib)
			out[pid] = u
		}
	}

	cutoff := r.now().Add(-pmonFresh)
	r.mu.Lock()
	for k, s := range r.sm {
		if s.at.Before(cutoff) {
			delete(r.sm, k)
			continue
		}
		u := out[k[1]]
		u.SMPercent += s.pct
		out[k[1]] = u
	}
	r.mu.Unlock()

	if len(failed) > 0 {
		return out, errors.New(strings.Join(failed, "; "))
	}
	return out, nil
}
