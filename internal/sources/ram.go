package sources

import (
	"bufio"
	"context"
	"fmt"
	"log"
	"os"
	"strconv"
	"strings"

	"github.com/wow-look-at-my/go-containers/set"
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

	// Totals are constants, so an unreadable meminfo here would freeze a made-up
	// 0 into the response for the process's lifetime. Leave them unregistered
	// instead: absent says "unknown", 0 says "this machine has no memory".
	info, err := readMemInfo(procPath)
	if err != nil {
		log.Printf("ram: cannot read meminfo (%v); ram/total and ram/swap_total will not be reported", err)
		return s
	}
	if total, ok := info["MemTotal"]; ok {
		reg.NewConstant("ram/total", float64(total), metrics.ValueTypeBytes, nil).
			WithDescription("Total physical memory")
	} else {
		log.Print("ram: meminfo has no MemTotal; ram/total will not be reported")
	}
	// SwapTotal is present and 0 on a machine with swap off, which is a real
	// reading; only an absent key means unknown.
	if swap, ok := info["SwapTotal"]; ok {
		reg.NewConstant("ram/swap_total", float64(swap), metrics.ValueTypeBytes, nil).
			WithDescription("Total swap space")
	} else {
		log.Print("ram: meminfo has no SwapTotal; ram/swap_total will not be reported")
	}

	return s
}

func (s *RAMSource) Update(ctx context.Context) error {
	info, err := readMemInfo(s.procPath)
	if err != nil {
		return err
	}

	memTotal, ok := info["MemTotal"]
	if !ok || memTotal == 0 {
		return fmt.Errorf("meminfo has no usable MemTotal")
	}
	avail, ok := info["MemAvailable"]
	if !ok {
		// Kernels before 3.14 lack it. Guessing from MemFree would report a
		// wrong number as confidently as a right one.
		return fmt.Errorf("meminfo has no MemAvailable")
	}
	used := memTotal - avail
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

	want := set.Of[string]("MemTotal", "MemAvailable", "SwapTotal", "SwapFree")
	out := make(map[string]uint64, want.Len())
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 2 {
			continue
		}
		key := strings.TrimSuffix(fields[0], ":")
		if !want.Contains(key) {
			continue
		}
		// values are in kB
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("meminfo %s: %w", key, err)
		}
		out[key] = v * 1024
	}
	return out, scanner.Err()
}
