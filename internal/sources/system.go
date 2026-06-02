package sources

import (
	"context"
	"os"
	"strconv"
	"strings"

	"stats-api/internal/metrics"
)

// SystemSource reports OS-level stats: load average and uptime.
type SystemSource struct {
	procPath string
	load1    *metrics.VariableMetric
	load5    *metrics.VariableMetric
	load15   *metrics.VariableMetric
	uptime   *metrics.VariableMetric
}

// NewSystemSource registers load-average and uptime metrics.
func NewSystemSource(reg *metrics.Registry, procPath string) *SystemSource {
	return &SystemSource{
		procPath: procPath,
		load1: reg.NewVariable("system/load/1m", metrics.ValueTypeCount, nil).
			WithDescription("1-minute load average"),
		load5: reg.NewVariable("system/load/5m", metrics.ValueTypeCount, nil).
			WithDescription("5-minute load average"),
		load15: reg.NewVariable("system/load/15m", metrics.ValueTypeCount, nil).
			WithDescription("15-minute load average"),
		uptime: reg.NewVariable("system/uptime", metrics.ValueTypeSeconds, nil).
			WithDescription("Time since boot"),
	}
}

func (s *SystemSource) Update(ctx context.Context) error {
	if data, err := os.ReadFile(s.procPath + "/loadavg"); err == nil {
		if fields := strings.Fields(string(data)); len(fields) >= 3 {
			s.load1.UpdateValue(parseFloat(fields[0]))
			s.load5.UpdateValue(parseFloat(fields[1]))
			s.load15.UpdateValue(parseFloat(fields[2]))
		}
	} else {
		return err
	}

	if data, err := os.ReadFile(s.procPath + "/uptime"); err == nil {
		if fields := strings.Fields(string(data)); len(fields) >= 1 {
			s.uptime.UpdateValue(parseFloat(fields[0]))
		}
	}
	return nil
}

func (s *SystemSource) Close() error { return nil }

func parseFloat(s string) float64 {
	v, _ := strconv.ParseFloat(s, 64)
	return v
}
