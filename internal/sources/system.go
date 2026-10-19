package sources

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"stats-api/internal/metrics"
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
	uptime    *metrics.VariableMetric
	now       func() time.Time
}

// NewSystemSource registers load-average, context switch and uptime metrics.
func NewSystemSource(reg *metrics.Registry, procPath string, coreCount int) *SystemSource {
	return &SystemSource{
		procPath:  procPath,
		coreCount: coreCount,
		now:       time.Now,
		ctxtRate:  rateTracker{name: "system/context_switches", fallback: 1},
		load1: reg.NewVariable("system/load/1m", metrics.ValueTypeCount, nil).
			WithDescription("1-minute load average"),
		load1Core: reg.NewVariable("system/load/1m_per_core", metrics.ValueTypeCount, nil).
			WithDescription("1-minute load average divided by the core count. Above 1, tasks wait for a CPU"),
		ctxt: reg.NewVariable("system/context_switches", metrics.ValueTypePerSec, nil).
			WithDescription("Context switches per second, from the ctxt counter in /proc/stat"),
		load5: reg.NewVariable("system/load/5m", metrics.ValueTypeCount, nil).
			WithDescription("5-minute load average"),
		load15: reg.NewVariable("system/load/15m", metrics.ValueTypeCount, nil).
			WithDescription("15-minute load average"),
		uptime: reg.NewVariable("system/uptime", metrics.ValueTypeSeconds, nil).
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

	ctxt, err := readCtxt(s.procPath + "/stat")
	if err != nil {
		return err
	}
	if rate, ok := s.ctxtRate.rate(ctxt, s.now()); ok {
		s.ctxt.UpdateValue(rate)
	}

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

// readCtxt returns the ctxt counter of a /proc/stat file: the context switches since boot.
func readCtxt(path string) (uint64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "ctxt" {
			n, err := strconv.ParseUint(f[1], 10, 64)
			if err != nil {
				return 0, fmt.Errorf("%s: ctxt %q: %w", path, f[1], err)
			}
			return n, nil
		}
	}
	return 0, fmt.Errorf("%s: no ctxt line", path)
}

func parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}
