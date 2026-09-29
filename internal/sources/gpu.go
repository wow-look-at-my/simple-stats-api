package sources

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/wow-look-at-my/go-containers/set"
	"stats-api/internal/metrics"
)

// GPU readings come from nvidia-smi, so the binary needs no cgo and no build tag.

const smiTimeout = 5 * time.Second

// smiRunner runs nvidia-smi with args and returns its stdout.
type smiRunner func(ctx context.Context, args ...string) ([]byte, error)

func execSMI(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, smiTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", args...).Output()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return out, fmt.Errorf("nvidia-smi %s: %w: %s", args[0], err, strings.TrimSpace(string(exitErr.Stderr)))
	}
	return out, err
}

// The field order here is the column order parseGPUQuery reads.
var gpuQueryArgs = []string{
	"--query-gpu=index,memory.total,utilization.gpu,memory.used,temperature.gpu,fan.speed",
	"--format=csv,noheader,nounits",
}

const mib = 1024 * 1024

// gpuReading holds one device's row. A nil field is a value the device does not report.
type gpuReading struct {
	index                              int
	totalVRAM, utilization, vram, temp *float64
	fanSpeed                           *float64
}

// csvRows reads nvidia-smi CSV output, which puts a space after each comma.
func csvRows(out []byte) ([][]string, error) {
	r := csv.NewReader(strings.NewReader(string(out)))
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = -1
	return r.ReadAll()
}

// smiValue parses one field. nvidia-smi writes "[N/A]" or "[Not Supported]" for a missing value.
func smiValue(field string) *float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(field), 64)
	if err != nil {
		return nil
	}
	return &v
}

func scaled(v *float64, factor float64) *float64 {
	if v == nil {
		return nil
	}
	s := *v * factor
	return &s
}

func parseGPUQuery(out []byte) ([]gpuReading, error) {
	rows, err := csvRows(out)
	if err != nil {
		return nil, fmt.Errorf("parse gpu query: %w", err)
	}
	readings := make([]gpuReading, 0, len(rows))
	for _, row := range rows {
		if len(row) != 6 {
			return nil, fmt.Errorf("parse gpu query: want 6 fields, got %d in %q", len(row), strings.Join(row, ","))
		}
		idx, err := strconv.Atoi(row[0])
		if err != nil {
			return nil, fmt.Errorf("parse gpu query: bad index %q", row[0])
		}
		readings = append(readings, gpuReading{
			index:       idx,
			totalVRAM:   scaled(smiValue(row[1]), mib),
			utilization: smiValue(row[2]),
			vram:        scaled(smiValue(row[3]), mib),
			temp:        smiValue(row[4]),
			fanSpeed:    smiValue(row[5]),
		})
	}
	return readings, nil
}

// gpuMetric pairs a registered metric with the reading field that feeds it.
type gpuMetric struct {
	name   string
	metric *metrics.VariableMetric
	get    func(gpuReading) *float64
}

// GPUSource collects metrics for every NVIDIA GPU with one nvidia-smi query per tick.
type GPUSource struct {
	smi     smiRunner
	devices map[int][]gpuMetric
}

// newGPUSource registers metrics under gpu/{index}/ for each field the first reading holds.
// An absent metric says "not measurable".
func newGPUSource(reg *metrics.Registry, smi smiRunner, first []gpuReading) *GPUSource {
	s := &GPUSource{smi: smi, devices: map[int][]gpuMetric{}}
	for _, g := range first {
		var vramRange *metrics.Range
		if g.totalVRAM != nil {
			vramRange = &metrics.Range{0, *g.totalVRAM}
		}
		specs := []struct {
			name, desc string
			vt         metrics.ValueType
			rng        *metrics.Range
			get        func(gpuReading) *float64
		}{
			{"utilization", "GPU core utilization", metrics.ValueTypePercent, &metrics.Range{0, 100}, func(r gpuReading) *float64 { return r.utilization }},
			{"vram", "GPU VRAM in use", metrics.ValueTypeBytes, vramRange, func(r gpuReading) *float64 { return r.vram }},
			{"temperature", "GPU core temperature", metrics.ValueTypeCelsius, &metrics.Range{0, 100}, func(r gpuReading) *float64 { return r.temp }},
			{"fan_speed", "GPU fan speed", metrics.ValueTypePercent, &metrics.Range{0, 100}, func(r gpuReading) *float64 { return r.fanSpeed }},
		}
		for _, sp := range specs {
			if sp.get(g) == nil {
				log.Printf("GPU %d: %s unavailable", g.index, sp.name)
				continue
			}
			m := reg.NewVariable(fmt.Sprintf("gpu/%d/%s", g.index, sp.name), sp.vt, sp.rng).WithDescription(sp.desc)
			s.devices[g.index] = append(s.devices[g.index], gpuMetric{name: sp.name, metric: m, get: sp.get})
		}
	}
	return s
}

func (s *GPUSource) Update(ctx context.Context) error {
	out, err := s.smi(ctx, gpuQueryArgs...)
	if err != nil {
		return fmt.Errorf("gpu: %w", err)
	}
	readings, err := parseGPUQuery(out)
	if err != nil {
		return fmt.Errorf("gpu: %w", err)
	}
	seen := set.New[int]()
	var failed []string
	for _, g := range readings {
		seen.Add(g.index)
		for _, m := range s.devices[g.index] {
			if v := m.get(g); v != nil {
				m.metric.UpdateValue(*v)
			} else {
				failed = append(failed, fmt.Sprintf("gpu %d %s: not reported", g.index, m.name))
			}
		}
	}
	for idx := range s.devices {
		if !seen.Contains(idx) {
			failed = append(failed, fmt.Sprintf("gpu %d: missing from nvidia-smi output", idx))
		}
	}
	if len(failed) > 0 {
		return fmt.Errorf("gpu: %s", strings.Join(failed, "; "))
	}
	return nil
}

func (s *GPUSource) Close() error { return nil }

// InitGPUSources registers the GPU source and returns a per-process usage reader and its cleanup.
// Without nvidia-smi or a GPU the reader is nil. A missing GPU is not an error.
func InitGPUSources(reg *metrics.Registry, manager *Manager) (cleanup func(), procs GPUProcessReader, err error) {
	return initGPUSources(context.Background(), reg, manager, execSMI, startPmon)
}

func initGPUSources(ctx context.Context, reg *metrics.Registry, manager *Manager, smi smiRunner, pmon pmonStarter) (func(), GPUProcessReader, error) {
	out, err := smi(ctx, gpuQueryArgs...)
	if err != nil {
		log.Printf("GPU metrics disabled: %v", err)
		return func() {}, nil, nil
	}
	readings, err := parseGPUQuery(out)
	if err != nil {
		log.Printf("GPU metrics disabled: %v", err)
		return func() {}, nil, nil
	}
	if len(readings) == 0 {
		log.Printf("GPU metrics disabled: nvidia-smi reports no GPUs")
		return func() {}, nil, nil
	}
	manager.Register(newGPUSource(reg, smi, readings))
	log.Printf("Registered %d GPU(s)", len(readings))

	pctx, cancel := context.WithCancel(ctx)
	r := newGPUProcessReader(smi)
	go r.follow(pctx, pmon)
	return cancel, r, nil
}
