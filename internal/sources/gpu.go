//go:build gpu

package sources

import (
	"context"
	"fmt"
	"log"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"stats-api/internal/metrics"
)

// GPUSource collects metrics for one NVIDIA GPU via NVML.
type GPUSource struct {
	device      nvml.Device
	utilization *metrics.VariableMetric
	vram        *metrics.VariableMetric
	temperature *metrics.VariableMetric
	fanSpeed    *metrics.VariableMetric
}

// NewGPUSource registers metrics for a single GPU under gpu/{index}/.
func NewGPUSource(reg *metrics.Registry, index int, device nvml.Device, totalVRAM uint64) *GPUSource {
	prefix := fmt.Sprintf("gpu/%d", index)
	return &GPUSource{
		device: device,
		utilization: reg.NewVariable(prefix+"/utilization", metrics.ValueTypePercent, &metrics.Range{0, 100}).
			WithDescription("GPU core utilization"),
		vram: reg.NewVariable(prefix+"/vram", metrics.ValueTypeBytes, &metrics.Range{0, float64(totalVRAM)}).
			WithDescription("GPU VRAM in use"),
		temperature: reg.NewVariable(prefix+"/temperature", metrics.ValueTypeCelsius, &metrics.Range{0, 100}).
			WithDescription("GPU core temperature"),
		fanSpeed: reg.NewVariable(prefix+"/fan_speed", metrics.ValueTypePercent, &metrics.Range{0, 100}).
			WithDescription("GPU fan speed"),
	}
}

func (s *GPUSource) Update(ctx context.Context) error {
	if util, ret := s.device.GetUtilizationRates(); ret == nvml.SUCCESS {
		s.utilization.UpdateValue(float64(util.Gpu))
	}
	if mem, ret := s.device.GetMemoryInfo(); ret == nvml.SUCCESS {
		s.vram.UpdateValue(float64(mem.Used))
	}
	if temp, ret := s.device.GetTemperature(nvml.TEMPERATURE_GPU); ret == nvml.SUCCESS {
		s.temperature.UpdateValue(float64(temp))
	}
	if fan, ret := s.device.GetFanSpeed(); ret == nvml.SUCCESS {
		s.fanSpeed.UpdateValue(float64(fan))
	}
	return nil
}

func (s *GPUSource) Close() error { return nil }

// InitGPUSources initializes NVML and registers a source per detected GPU.
// Returns a cleanup function that shuts NVML down. A missing GPU is not an
// error -- GPU support is optional.
func InitGPUSources(reg *metrics.Registry, manager *Manager) (cleanup func(), err error) {
	if ret := nvml.Init(); ret != nvml.SUCCESS {
		log.Printf("NVML not available: %v", nvml.ErrorString(ret))
		return func() {}, nil
	}

	count, ret := nvml.DeviceGetCount()
	if ret != nvml.SUCCESS {
		nvml.Shutdown()
		return func() {}, nil
	}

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
		log.Printf("Registered GPU %d with %d MiB VRAM", i, mem.Total/1024/1024)
	}

	return func() { nvml.Shutdown() }, nil
}
