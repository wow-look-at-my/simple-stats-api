// GPU readings come from nvidia-smi, so the binary needs no cgo and no build tag.

package sources

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// GPU readings come from nvidia-smi, so the binary needs no cgo and no build tag.

const smiTimeout = 5 * time.Second

// smiRunner runs nvidia-smi once and returns its stdout. Only startup detection uses it.
type smiRunner func(ctx context.Context, args ...string) ([]byte, error)

// Starter starts a program that a source runs.
type Starter func(cmd *exec.Cmd) error

func (s Starter) start(cmd *exec.Cmd) error {
	if s == nil {
		return cmd.Start()
	}
	return s(cmd)
}

func execSMI(start Starter) smiRunner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, smiTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "nvidia-smi", args...)
		var out, said bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &said
		err := start.start(cmd)
		if err == nil {
			err = cmd.Wait()
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return out.Bytes(), fmt.Errorf("nvidia-smi %s: %w: %s", args[0], err, strings.TrimSpace(said.String()))
		}
		return out.Bytes(), err
	}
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

type gpuSample struct {
	reading gpuReading
	at      time.Time
}

// GPUSource publishes the newest row of a looping nvidia-smi query. A tick starts no process.
type GPUSource struct {
	fresh   time.Duration
	now     func() time.Time
	logf    func(format string, args ...any)
	devices map[int][]gpuMetric

	mu     sync.Mutex
	latest map[int]gpuSample
}

// newGPUSource registers metrics under gpu/{index}/ for each field the first reading holds.
// An absent metric says "not measurable".
func newGPUSource(reg *metrics.Registry, fresh time.Duration, first []gpuReading) *GPUSource {
	s := &GPUSource{fresh: fresh, now: time.Now, logf: reg.Logf, devices: map[int][]gpuMetric{}, latest: map[int]gpuSample{}}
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
				reg.Logf("GPU %d: %s unavailable", g.index, sp.name)
				continue
			}
			m := reg.NewVariable(client.GPUMetric(g.index, sp.name), sp.vt, sp.rng).WithDescription(sp.desc)
			s.devices[g.index] = append(s.devices[g.index], gpuMetric{name: sp.name, metric: m, get: sp.get})
		}
	}
	return s
}

// onLine stores one streamed row. A row that does not parse is logged and dropped.
func (s *GPUSource) onLine(line string, at time.Time) {
	readings, err := parseGPUQuery([]byte(line))
	if err != nil {
		s.logf("gpu: %v", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range readings {
		s.latest[g.index] = gpuSample{reading: g, at: at}
	}
}

func (s *GPUSource) Update(ctx context.Context) error {
	cutoff := s.now().Add(-s.fresh)
	s.mu.Lock()
	defer s.mu.Unlock()
	var failed []string
	for idx, ms := range s.devices {
		sample, ok := s.latest[idx]
		if !ok || sample.at.Before(cutoff) {
			failed = append(failed, fmt.Sprintf("gpu %d: no reading in the last %s", idx, s.fresh))
			continue
		}
		for _, m := range ms {
			if v := m.get(sample.reading); v != nil {
				m.metric.UpdateValue(*v)
			} else {
				failed = append(failed, fmt.Sprintf("gpu %d %s: not reported", idx, m.name))
			}
		}
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		return fmt.Errorf("gpu: %s", strings.Join(failed, "; "))
	}
	return nil
}

func (s *GPUSource) Close() error { return nil }

// InitGPUSources registers the GPU source and returns a per-process usage reader and its cleanup.
// Without nvidia-smi or a GPU the reader is nil. A missing GPU is not an error.
// start starts each nvidia-smi.
func InitGPUSources(reg *metrics.Registry, manager *Manager, start Starter) (cleanup func(), procs GPUProcessReader, err error) {
	return initGPUSources(context.Background(), reg, manager, execSMI(start), startSMI(start))
}

// initGPUSources runs nvidia-smi once to find the GPUs. After that, long-running children feed every reading.
func initGPUSources(ctx context.Context, reg *metrics.Registry, manager *Manager, smi smiRunner, start smiStarter) (func(), GPUProcessReader, error) {
	out, err := smi(ctx, gpuQueryArgs...)
	if err != nil {
		reg.Logf("GPU metrics disabled: %v", err)
		return func() {}, nil, nil
	}
	readings, err := parseGPUQuery(out)
	if err != nil {
		reg.Logf("GPU metrics disabled: %v", err)
		return func() {}, nil, nil
	}
	if len(readings) == 0 {
		reg.Logf("GPU metrics disabled: nvidia-smi reports no GPUs")
		return func() {}, nil, nil
	}
	interval := reg.Config().Interval
	fresh := freshWindow(interval)
	src := newGPUSource(reg, fresh, readings)
	src.onLine(string(out), time.Now())
	manager.Register(src)
	reg.Logf("Registered %d GPU(s)", len(readings))

	sctx, cancel := context.WithCancel(ctx)
	go followSMI(sctx, start, loopArgs(gpuQueryArgs, interval), src.onLine, nil, reg.Logf)
	r := newGPUProcessReader(fresh, reg.Logf)
	go followSMI(sctx, start, loopArgs(computeAppsArgs, interval), r.onAppsLine, &r.appsUp, reg.Logf)
	go followSMI(sctx, start, pmonArgs, r.onPmonLine, &r.pmonUp, reg.Logf)
	return cancel, r, nil
}
