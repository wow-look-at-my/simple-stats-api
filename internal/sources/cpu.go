// CPUSource collects aggregate and per-core CPU usage from /proc/stat.

package sources

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"

	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

type cpuTimes struct {
	idle, total uint64
	set         bool
}

// CPUSource collects aggregate and per-core CPU usage from /proc/stat.
type CPUSource struct {
	procPath string

	aggregate *metrics.VariableMetric
	cores     []*metrics.VariableMetric

	prevAgg  cpuTimes
	prevCore []cpuTimes
}

// NewCPUSource registers the aggregate cpu/percent and per-core cpu/cores/{n}/percent metrics.
func NewCPUSource(reg *metrics.Registry, procPath string, coreCount int) *CPUSource {
	s := &CPUSource{
		procPath: procPath,
		cores:    make([]*metrics.VariableMetric, coreCount),
		prevCore: make([]cpuTimes, coreCount),
	}

	s.aggregate = reg.NewVariable(client.CPUPercent, metrics.ValueTypePercent, &metrics.Range{0, float64(coreCount) * 100}).
		WithDescription("Aggregate CPU usage across all cores")
	reg.NewConstant(client.CPUCount, float64(coreCount), metrics.ValueTypeCount, nil).
		WithDescription("Logical CPUs. cpu/percent reaches 100 per CPU")

	for i := range s.cores {
		s.cores[i] = reg.NewVariable(client.CPUCorePercent(i), metrics.ValueTypePercent, &metrics.Range{0, 100}).
			WithDescription("Per-core CPU usage")
	}

	return s
}

func (s *CPUSource) Update(ctx context.Context) error {
	f, err := os.Open(s.procPath + "/stat")
	if err != nil {
		return err
	}
	defer f.Close()

	coreCount := len(s.cores)
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 8 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}

		idle, total, ok := parseCPUTimes(fields)
		if !ok {
			continue
		}

		if fields[0] == "cpu" {
			if v := usageFromDelta(idle, total, &s.prevAgg); v != nil {
				s.aggregate.UpdateValue(*v * float64(coreCount))
			}
			continue
		}

		idx, err := strconv.Atoi(strings.TrimPrefix(fields[0], "cpu"))
		if err != nil || idx < 0 || idx >= coreCount {
			continue
		}
		if v := usageFromDelta(idle, total, &s.prevCore[idx]); v != nil {
			s.cores[idx].UpdateValue(*v)
		}
	}
	return scanner.Err()
}

func (s *CPUSource) Close() error { return nil }

// parseCPUTimes extracts idle (idle+iowait) and total jiffies from a /proc/stat cpu line.
func parseCPUTimes(fields []string) (idle, total uint64, ok bool) {
	var v [7]uint64
	for i := 0; i < 7; i++ {
		parsed, err := strconv.ParseUint(fields[i+1], 10, 64)
		if err != nil {
			return 0, 0, false
		}
		v[i] = parsed
	}
	idle = v[3] + v[4]
	total = v[0] + v[1] + v[2] + v[3] + v[4] + v[5] + v[6]
	return idle, total, true
}

// usageFromDelta returns busy percent since the reading and updates prev. It
// returns nil without a previous reading, or when the jiffy counters went
// backwards.
func usageFromDelta(idle, total uint64, prev *cpuTimes) *float64 {
	var pct *float64
	if prev.set && idle >= prev.idle && total >= prev.total {
		idleDelta := idle - prev.idle
		totalDelta := total - prev.total
		if totalDelta > 0 {
			v := (1.0 - float64(idleDelta)/float64(totalDelta)) * 100
			pct = &v
		}
	}
	prev.idle, prev.total, prev.set = idle, total, true
	return pct
}
