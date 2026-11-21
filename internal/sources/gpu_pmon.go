// The field order here is the column order onAppsLine reads.

package sources

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// The field order here is the column order onAppsLine reads.
var computeAppsArgs = []string{"--query-compute-apps=gpu_uuid,pid,used_memory", "--format=csv,noheader,nounits"}

// pmon writes one row per GPU process each second, in one long-running process.
var pmonArgs = []string{"pmon", "-s", "u"}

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

// procKey names one process on one GPU. A process on GPUs has keys.
type procKey struct {
	gpu string
	pid int
}

type smSample struct {
	pct float64
	at  time.Time
}

// vramSample holds a nil bytes value when nvidia-smi reports the memory as [N/A].
type vramSample struct {
	bytes *float64
	at    time.Time
}

// gpuProcessReader merges long-running streams: per-process VRAM from a
// looping compute-apps query, and SM utilization from pmon.
type gpuProcessReader struct {
	fresh time.Duration
	now   func() time.Time
	logf  func(format string, args ...any)
	// An idle GPU gives no compute-apps rows, so only these flags tell idle from a dead stream.
	appsUp, pmonUp atomic.Bool

	mu   sync.Mutex
	sm   map[procKey]smSample
	vram map[procKey]vramSample
}

func newGPUProcessReader(fresh time.Duration, logf func(format string, args ...any)) *gpuProcessReader {
	return &gpuProcessReader{fresh: fresh, now: time.Now, logf: logf, sm: map[procKey]smSample{}, vram: map[procKey]vramSample{}}
}

func (r *gpuProcessReader) onPmonLine(line string, at time.Time) {
	gpu, pid, sm, ok := parsePmonLine(line)
	if !ok {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sm[procKey{strconv.Itoa(gpu), pid}] = smSample{pct: sm, at: at}
}

// onAppsLine stores one compute-apps row. A row that does not parse is logged and dropped.
func (r *gpuProcessReader) onAppsLine(line string, at time.Time) {
	rows, err := csvRows([]byte(line))
	if err != nil || len(rows) != 1 || len(rows[0]) != 3 {
		r.logf("gpu: unreadable compute-apps row %q", line)
		return
	}
	pid, err := strconv.Atoi(rows[0][1])
	if err != nil {
		r.logf("gpu: bad pid in compute-apps row %q", line)
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.vram[procKey{rows[0][0], pid}] = vramSample{bytes: scaled(smiValue(rows[0][2]), mib), at: at}
}

// ProcessUsage returns GPU use by host PID from the fresh stream samples, and drops stale ones.
// Memory reported as [N/A] is an error, and the other figures still return.
func (r *gpuProcessReader) ProcessUsage() (map[int]GPUProcessUsage, error) {
	out := map[int]GPUProcessUsage{}
	var failed []string
	cutoff := r.now().Add(-r.fresh)
	if !r.appsUp.Load() {
		failed = append(failed, "nvidia-smi compute-apps stream is down")
	}
	if !r.pmonUp.Load() {
		failed = append(failed, "nvidia-smi pmon stream is down")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	for k, s := range r.vram {
		if s.at.Before(cutoff) {
			delete(r.vram, k)
			continue
		}
		if s.bytes == nil {
			failed = append(failed, fmt.Sprintf("pid %d: memory not reported", k.pid))
			continue
		}
		u := out[k.pid]
		u.VRAMBytes += uint64(*s.bytes)
		out[k.pid] = u
	}
	for k, s := range r.sm {
		if s.at.Before(cutoff) {
			delete(r.sm, k)
			continue
		}
		u := out[k.pid]
		u.SMPercent += s.pct
		out[k.pid] = u
	}

	if len(failed) > 0 {
		sort.Strings(failed)
		return out, errors.New(strings.Join(failed, "; "))
	}
	return out, nil
}
