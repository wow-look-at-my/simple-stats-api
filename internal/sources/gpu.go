//go:build gpu

package sources

import (
	"context"
	"fmt"
	"log"
	"strings"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"stats-api/internal/metrics"
)

// GPUSource collects metrics for one NVIDIA GPU via NVML.
type GPUSource struct {
	index       int
	device      nvml.Device
	utilization *metrics.VariableMetric
	vram        *metrics.VariableMetric
	temperature *metrics.VariableMetric
	fanSpeed    *metrics.VariableMetric
}

// NewGPUSource registers metrics for a single GPU under gpu/{index}/. Each
// reading is probed once here and only registered if the device supports it:
// passively cooled cards have no fan and some virtualized devices report no
// temperature, and a metric pinned at 0 forever reads as "fan stopped" rather
// than "not measurable". Anything registered is expected to keep working, so a
// later failure is reported as an error.
func NewGPUSource(reg *metrics.Registry, index int, device nvml.Device, totalVRAM uint64) *GPUSource {
	prefix := fmt.Sprintf("gpu/%d", index)
	s := &GPUSource{index: index, device: device}

	if _, ret := device.GetUtilizationRates(); ret == nvml.SUCCESS {
		s.utilization = reg.NewVariable(prefix+"/utilization", metrics.ValueTypePercent, &metrics.Range{0, 100}).
			WithDescription("GPU core utilization")
	} else {
		log.Printf("GPU %d: utilization unavailable (%s)", index, nvml.ErrorString(ret))
	}
	if _, ret := device.GetMemoryInfo(); ret == nvml.SUCCESS {
		s.vram = reg.NewVariable(prefix+"/vram", metrics.ValueTypeBytes, &metrics.Range{0, float64(totalVRAM)}).
			WithDescription("GPU VRAM in use")
	} else {
		log.Printf("GPU %d: VRAM usage unavailable (%s)", index, nvml.ErrorString(ret))
	}
	if _, ret := device.GetTemperature(nvml.TEMPERATURE_GPU); ret == nvml.SUCCESS {
		s.temperature = reg.NewVariable(prefix+"/temperature", metrics.ValueTypeCelsius, &metrics.Range{0, 100}).
			WithDescription("GPU core temperature")
	} else {
		log.Printf("GPU %d: temperature unavailable (%s)", index, nvml.ErrorString(ret))
	}
	if _, ret := device.GetFanSpeed(); ret == nvml.SUCCESS {
		s.fanSpeed = reg.NewVariable(prefix+"/fan_speed", metrics.ValueTypePercent, &metrics.Range{0, 100}).
			WithDescription("GPU fan speed")
	} else {
		log.Printf("GPU %d: fan speed unavailable (%s)", index, nvml.ErrorString(ret))
	}

	return s
}

func (s *GPUSource) Update(ctx context.Context) error {
	var failed []string

	if s.utilization != nil {
		if util, ret := s.device.GetUtilizationRates(); ret == nvml.SUCCESS {
			s.utilization.UpdateValue(float64(util.Gpu))
		} else {
			failed = append(failed, "utilization: "+nvml.ErrorString(ret))
		}
	}
	if s.vram != nil {
		if mem, ret := s.device.GetMemoryInfo(); ret == nvml.SUCCESS {
			s.vram.UpdateValue(float64(mem.Used))
		} else {
			failed = append(failed, "vram: "+nvml.ErrorString(ret))
		}
	}
	if s.temperature != nil {
		if temp, ret := s.device.GetTemperature(nvml.TEMPERATURE_GPU); ret == nvml.SUCCESS {
			s.temperature.UpdateValue(float64(temp))
		} else {
			failed = append(failed, "temperature: "+nvml.ErrorString(ret))
		}
	}
	if s.fanSpeed != nil {
		if fan, ret := s.device.GetFanSpeed(); ret == nvml.SUCCESS {
			s.fanSpeed.UpdateValue(float64(fan))
		} else {
			failed = append(failed, "fan_speed: "+nvml.ErrorString(ret))
		}
	}

	if len(failed) > 0 {
		return fmt.Errorf("gpu %d: %s", s.index, strings.Join(failed, "; "))
	}
	return nil
}

func (s *GPUSource) Close() error { return nil }

// InitGPUSources initializes NVML and registers a source per detected GPU.
// Returns a cleanup function that shuts NVML down, and a per-process usage
// reader for the containers source (nil when no GPU was registered). A
// missing GPU is not an error -- GPU support is optional.
func InitGPUSources(reg *metrics.Registry, manager *Manager) (cleanup func(), procs GPUProcessReader, err error) {
	if ret := nvml.Init(); ret != nvml.SUCCESS {
		log.Printf("NVML not available: %v", nvml.ErrorString(ret))
		return func() {}, nil, nil
	}

	count, ret := nvml.DeviceGetCount()
	if ret != nvml.SUCCESS {
		nvml.Shutdown()
		return func() {}, nil, nil
	}

	var devices []nvml.Device
	for i := 0; i < count; i++ {
		device, ret := nvml.DeviceGetHandleByIndex(i)
		if ret != nvml.SUCCESS {
			continue
		}
		mem, ret := device.GetMemoryInfo()
		if ret != nvml.SUCCESS {
			continue
		}
		manager.Register(NewGPUSource(reg, i, device, mem.Total))
		devices = append(devices, device)
		log.Printf("Registered GPU %d with %d MiB VRAM", i, mem.Total/1024/1024)
	}

	if len(devices) == 0 {
		return func() { nvml.Shutdown() }, nil, nil
	}
	return func() { nvml.Shutdown() }, newGPUProcessReader(devices), nil
}
