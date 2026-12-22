// SystemSource reports OS-level stats: load average, context switches and uptime.

package sources

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// SystemSource reports OS-level stats: load average, context switches and uptime.
type SystemSource struct {
	procPath  string
	coreCount int
	load1     *metrics.VariableMetric
	load1Core *metrics.VariableMetric
	load5     *metrics.VariableMetric
	load15    *metrics.VariableMetric
	ctxt      *metrics.VariableMetric
	ctxtRate  rateTracker
	running   *metrics.VariableMetric
	uptime    *metrics.VariableMetric
	now       func() time.Time
	logf      func(format string, args ...any)
	// told is set once the log names what /proc/stat leaves out.
	told bool
}

// NewSystemSource registers load-average, context switch and uptime metrics.
func NewSystemSource(reg *metrics.Registry, procPath string, coreCount int) *SystemSource {
	return &SystemSource{
		procPath:  procPath,
		coreCount: coreCount,
		now:       time.Now,
		logf:      reg.Logf,
		ctxtRate:  rateTracker{name: "system/context_switches", fallback: 1, logf: reg.Logf},
		load1: reg.NewVariable(client.SystemLoad1m, metrics.ValueTypeCount, nil).
			WithDescription("1-minute load average"),
		load1Core: reg.NewVariable(client.SystemLoad1mCore, metrics.ValueTypeCount, nil).
			WithDescription("1-minute load average divided by the core count. Above 1, tasks wait for a CPU"),
		ctxt: reg.NewVariable(client.SystemCtxt, metrics.ValueTypePerSec, nil).
			WithDescription("Context switches per second, from the ctxt counter in /proc/stat"),
		running: reg.NewVariable(client.SystemRunning, metrics.ValueTypeCount, nil).
			WithDescription("Tasks that wanted a CPU at the sample, this reader included, from procs_running in /proc/stat"),
		load5: reg.NewVariable(client.SystemLoad5m, metrics.ValueTypeCount, nil).
			WithDescription("5-minute load average"),
		load15: reg.NewVariable(client.SystemLoad15m, metrics.ValueTypeCount, nil).
			WithDescription("15-minute load average"),
		uptime: reg.NewVariable(client.SystemUptime, metrics.ValueTypeSeconds, nil).
			WithDescription("Time since boot"),
	}
}

func (s *SystemSource) Update(ctx context.Context) error {
	data, err := os.ReadFile(s.procPath + "/loadavg")
	if err != nil {
		return err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 3 {
		return fmt.Errorf("loadavg: want 3+ fields, got %d", len(fields))
	}
	s.load1.UpdateValue(parseFloat(fields[0]))
	s.load1Core.UpdateValue(parseFloat(fields[0]) / float64(s.coreCount))
	s.load5.UpdateValue(parseFloat(fields[1]))
	s.load15.UpdateValue(parseFloat(fields[2]))

	stat, err := readStatCounters(s.procPath + "/stat")
	if err != nil {
		return err
	}
	if stat.running != nil {
		s.running.UpdateValue(float64(*stat.running))
	}
	if stat.ctxt != nil {
		if rate, ok := s.ctxtRate.rate(*stat.ctxt, s.now()); ok {
			s.ctxt.UpdateValue(rate)
		}
	}
	s.tellMissing(stat)

	data, err = os.ReadFile(s.procPath + "/uptime")
	if err != nil {
		return err
	}
	fields = strings.Fields(string(data))
	if len(fields) < 1 {
		return fmt.Errorf("uptime: file is empty")
	}
	s.uptime.UpdateValue(parseFloat(fields[0]))
	return nil
}

func (s *SystemSource) Close() error { return nil }

// tellMissing says one time which metrics this host has no counter for.
func (s *SystemSource) tellMissing(stat statCounters) {
	if s.told {
		return
	}
	s.told = true
	if stat.ctxt == nil {
		s.logf("system: %s/stat has no ctxt line; %s will not be reported", s.procPath, client.SystemCtxt)
	}
	if stat.running == nil {
		s.logf("system: %s/stat has no procs_running line; %s will not be reported", s.procPath, client.SystemRunning)
	}
}

// statCounters is what a /proc/stat file counts for the whole system. A nil counter is one the host does not
// report. The /proc of a cosmo program on macOS has neither line.
type statCounters struct {
	// ctxt is the context switches since boot.
	ctxt *uint64
	// running is procs_running.
	running *int
}

// readStatCounters reads the counters of a /proc/stat file. A line that is there and does not parse is an error.
func readStatCounters(path string) (statCounters, error) {
	var stat statCounters
	data, err := os.ReadFile(path)
	if err != nil {
		return stat, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		switch f[0] {
		case "ctxt":
			ctxt, err := strconv.ParseUint(f[1], 10, 64)
			if err != nil {
				return stat, fmt.Errorf("%s: ctxt %q: %w", path, f[1], err)
			}
			stat.ctxt = &ctxt
		case "procs_running":
			running, err := strconv.Atoi(f[1])
			if err != nil || running < 0 {
				return stat, fmt.Errorf("%s: procs_running %q is not a count", path, f[1])
			}
			stat.running = &running
		}
	}
	return stat, nil
}

func parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}
