package sources

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"

	"stats-api/internal/metrics"
)

// RAMSource collects memory and swap usage from /proc/meminfo.
type RAMSource struct {
	procPath string
	percent  *metrics.VariableMetric
	used     *metrics.VariableMetric
	swapUsed *metrics.VariableMetric
}

// NewRAMSource registers memory metrics. Totals are read once up front so the
// metric set is stable from startup.
func NewRAMSource(reg *metrics.Registry, procPath string) *RAMSource {
	s := &RAMSource{procPath: procPath}
	s.percent = reg.NewVariable("ram/percent", metrics.ValueTypePercent, &metrics.Range{0, 100}).
		WithDescription("Memory usage percentage")
	s.used = reg.NewVariable("ram/used", metrics.ValueTypeBytes, nil).
		WithDescription("Used memory (MemTotal - MemAvailable)")
	s.swapUsed = reg.NewVariable("ram/swap_used", metrics.ValueTypeBytes, nil).
		WithDescription("Used swap (SwapTotal - SwapFree)")

	info, _ := readMemInfo(procPath)
	reg.NewConstant("ram/total", float64(info["MemTotal"]), metrics.ValueTypeBytes, nil).
		WithDescription("Total physical memory")
	reg.NewConstant("ram/swap_total", float64(info["SwapTotal"]), metrics.ValueTypeBytes, nil).
		WithDescription("Total swap space")

	return s
}

func (s *RAMSource) Update(ctx context.Context) error {
	info, err := readMemInfo(s.procPath)
	if err != nil {
		return err
	}

	memTotal := info["MemTotal"]
	if memTotal == 0 {
		return nil
	}
	used := memTotal - info["MemAvailable"]
	s.percent.UpdateValue(float64(used) / float64(memTotal) * 100)
	s.used.UpdateValue(float64(used))
	s.swapUsed.UpdateValue(float64(info["SwapTotal"] - info["SwapFree"]))
	return nil
}

func (s *RAMSource) Close() error { return nil }

// readMemInfo parses the relevant /proc/meminfo fields into bytes.
func readMemInfo(procPath string) (map[string]uint64, error) {
	f, err := os.Open(procPath + "/meminfo")
	if err != nil {
		return nil, err
	}
	defer f.Close()

	want := map[string]bool{"MemTotal": true, "MemAvailable": true, "SwapTotal": true, "SwapFree": true}
	out := make(map[string]uint64, len(want))
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		if !want[key] {
			continue
		}
		// values are in kB
		v, _ := strconv.ParseUint(fields[1], 10, 64)
		out[key] = v * 1024
	}
	return out, scanner.Err()
}
