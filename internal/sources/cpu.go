package sources

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"

	"stats-api/internal/metrics"
)

// CPUSource collects CPU usage metrics
type CPUSource struct {
	procPath  string
	coreCount int
	percent   *metrics.VariableMetric
	prevIdle  uint64
	prevTotal uint64
}

// NewCPUSource creates a new CPU source
func NewCPUSource(procPath string, coreCount int) *CPUSource {
	maxPercent := float64(coreCount) * 100
	s := &CPUSource{
		procPath:  procPath,
		coreCount: coreCount,
	}

	s.percent = metrics.NewVariableMetric("cpu/percent", metrics.ValueTypePercent, &metrics.Range{0, maxPercent})
	metrics.Global().RegisterVariable(s.percent)

	return s
}

func (s *CPUSource) Update(ctx context.Context) error {
	f, err := os.Open(s.procPath + "/stat")
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	if !scanner.Scan() {
		return scanner.Err()
	}

	line := scanner.Text()
	fields := strings.Fields(line)
	if len(fields) < 8 || fields[0] != "cpu" {
		return nil
	}

	// Parse fields: user, nice, system, idle, iowait, irq, softirq
	var values [7]uint64
	for i := 0; i < 7; i++ {
		values[i], _ = strconv.ParseUint(fields[i+1], 10, 64)
	}

	idle := values[3] + values[4] // idle + iowait
	total := values[0] + values[1] + values[2] + values[3] + values[4] + values[5] + values[6]

	if s.prevTotal > 0 {
		idleDelta := idle - s.prevIdle
		totalDelta := total - s.prevTotal
		if totalDelta > 0 {
			usage := (1.0 - float64(idleDelta)/float64(totalDelta)) * 100 * float64(s.coreCount)
			s.percent.UpdateValue(usage)
		}
	}

	s.prevIdle = idle
	s.prevTotal = total
	return nil
}

func (s *CPUSource) Close() error { return nil }
