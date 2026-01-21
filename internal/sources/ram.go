package sources

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"

	"stats-api/internal/metrics"
)

// RAMSource collects memory usage metrics
type RAMSource struct {
	procPath    string
	percent     *metrics.VariableMetric
	used        *metrics.VariableMetric
	totalMetric *metrics.ConstantMetric
}

// NewRAMSource creates a new RAM source
func NewRAMSource(procPath string) *RAMSource {
	s := &RAMSource{procPath: procPath}
	s.percent = metrics.NewVariableMetric("ram/percent", metrics.ValueTypePercent, &metrics.Range{0, 100})
	s.used = metrics.NewVariableMetric("ram/used", metrics.ValueTypeBytes, nil)

	metrics.Global().RegisterVariable(s.percent)
	metrics.Global().RegisterVariable(s.used)

	return s
}

func (s *RAMSource) Update(ctx context.Context) error {
	f, err := os.Open(s.procPath + "/meminfo")
	if err != nil {
		return err
	}
	defer f.Close()

	var memTotal, memAvailable uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "MemTotal:") {
			memTotal = parseMemValue(line)
		} else if strings.HasPrefix(line, "MemAvailable:") {
			memAvailable = parseMemValue(line)
		}
	}

	if memTotal == 0 {
		return nil
	}

	used := memTotal - memAvailable

	// Register constant on first successful read
	if s.totalMetric == nil {
		s.totalMetric = metrics.NewConstantMetric("ram/total", float64(memTotal), metrics.ValueTypeBytes, nil)
		metrics.Global().RegisterConstant(s.totalMetric)
	}

	s.percent.UpdateValue(float64(used) / float64(memTotal) * 100)
	s.used.UpdateValue(float64(used))

	return scanner.Err()
}

func parseMemValue(line string) uint64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	val, _ := strconv.ParseUint(fields[1], 10, 64)
	return val * 1024 // Convert from kB to bytes
}

func (s *RAMSource) Close() error { return nil }
