// A HostReading is the whole host's load at one read.

package cpusample

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// A HostReading is the whole host's load at one read.
type HostReading struct {
	// Busy is how many CPUs the host used. It is valid only when OK is set.
	Busy float64
	// CPUs is how many CPUs the host has.
	CPUs int
	// Runnable is how many tasks wanted a CPU, not counting the reader.
	Runnable int
	// OK is false on a read that only set a baseline.
	OK bool
}

// A HostReader reads the whole host's load: every process and kernel thread,
// whatever PID namespace the reader is in.
type HostReader interface {
	ReadHost() (HostReading, error)
}

// A HostStat is one read of the host's own CPU counters, in clock ticks.
type HostStat struct {
	Busy  uint64
	Total uint64
	// CPUs is how many per-CPU lines the read had.
	CPUs int
	// Running is how many tasks wanted a CPU at the read, the reader included.
	Running int
}

// HostCounters reads the host's own cumulative CPU counters.
type HostCounters interface {
	HostStat() (HostStat, error)
}

// procStatSource reads /proc/stat. It is what a Linux host offers.
type procStatSource struct{ path string }

func (s procStatSource) HostStat() (HostStat, error) {
	body, err := os.ReadFile(s.path)
	if err != nil {
		return HostStat{}, err
	}
	return parseHostStat(string(body))
}

// NewProcStatReader reads this host's /proc/stat. A host without it has
// none, and the sampler sums the process table there.
func NewProcStatReader() HostReader {
	if _, err := os.Stat("/proc/stat"); err != nil {
		return nil
	}
	return NewCounterReader(procStatSource{path: "/proc/stat"})
}

// NewCounterReader turns cumulative counters into a load. The first read, and the first after an error, only sets the baseline.
func NewCounterReader(c HostCounters) HostReader {
	return &counterReader{src: c}
}

type counterReader struct {
	src  HostCounters
	prev HostStat
	base bool
}

func (c *counterReader) ReadHost() (HostReading, error) {
	st, err := c.src.HostStat()
	if err != nil {
		c.base = false
		return HostReading{}, err
	}
	prev, had := c.prev, c.base
	c.prev, c.base = st, true
	h := HostReading{CPUs: st.CPUs, Runnable: max(st.Running-1, 0)}
	if !had || st.Total <= prev.Total || st.Busy < prev.Busy {
		return h, nil
	}
	busy, total := st.Busy-prev.Busy, st.Total-prev.Total
	// The kernel documents that iowait can decrease, which can put busy above the total.
	h.Busy = min(float64(busy)/float64(total), 1) * float64(st.CPUs)
	h.OK = true
	return h, nil
}

// parseHostStat reads the aggregate cpu line of /proc/stat, counts the
// per-CPU lines and reads the procs_running line. The columns are user, nice,
// system, idle, iowait, irq, softirq, steal, guest and guest_nice. An old
// kernel stops early.
func parseHostStat(text string) (HostStat, error) {
	var st HostStat
	found, running := false, false
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "procs_running" {
			n, err := strconv.Atoi(fields[1])
			if err != nil || n < 0 {
				return HostStat{}, fmt.Errorf("cpusample: the procs_running line %q is not a count", line)
			}
			st.Running, running = n, true
			continue
		}
		if len(fields) == 0 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		if fields[0] != "cpu" {
			if isDigits(strings.TrimPrefix(fields[0], "cpu")) {
				st.CPUs++
			}
			continue
		}
		var col [8]uint64
		n := min(len(fields)-1, len(col))
		if n < 4 {
			return HostStat{}, fmt.Errorf("cpusample: the cpu line %q is too short", line)
		}
		for i := range n {
			v, err := strconv.ParseUint(fields[i+1], 10, 64)
			if err != nil {
				return HostStat{}, fmt.Errorf("cpusample: the cpu line %q: %w", line, err)
			}
			col[i] = v
		}
		user, nice, system, idle, iowait, irq, softirq, steal := col[0], col[1], col[2], col[3], col[4], col[5], col[6], col[7]
		// Guest time is already inside user and nice, so the guest columns are not added.
		st.Busy = user + nice + system + irq + softirq + steal
		st.Total = st.Busy + idle + iowait
		found = true
	}
	if !found {
		return HostStat{}, errors.New("cpusample: no aggregate cpu line")
	}
	if st.CPUs == 0 {
		return HostStat{}, errors.New("cpusample: no per-CPU lines")
	}
	if !running {
		return HostStat{}, errors.New("cpusample: no procs_running line")
	}
	return st, nil
}
