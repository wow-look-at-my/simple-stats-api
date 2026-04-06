//go:build gpu

package sources

import (
	"context"
	"fmt"
	"log"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
	"stats-api/internal/metrics"
)

// GPUSource collects GPU metrics via NVML
type GPUSource struct {
	index       int
	device      nvml.Device
	utilization *metrics.VariableMetric
	vram        *metrics.VariableMetric
	temperature *metrics.VariableMetric
	fanSpeed    *metrics.VariableMetric
}

// NewGPUSource creates a new GPU source for a specific device
func NewGPUSource(index int, device nvml.Device, totalVRAM uint64) *GPUSource {
	s := &GPUSource{
		index:  index,
		device: device,
	}

	prefix := fmt.Sprintf("gpu/%d", index)
	s.utilization = metrics.NewVariableMetric(prefix+"/utilization", metrics.ValueTypePercent, &metrics.Range{0, 100})
	s.vram = metrics.NewVariableMetric(prefix+"/vram", metrics.ValueTypeBytes, &metrics.Range{0, float64(totalVRAM)})
	s.temperature = metrics.NewVariableMetric(prefix+"/temperature", metrics.ValueTypeCount, &metrics.Range{0, 100})
	s.fanSpeed = metrics.NewVariableMetric(prefix+"/fan_speed", metrics.ValueTypePercent, &metrics.Range{0, 100})

	reg := metrics.Global()
	reg.RegisterVariable(s.utilization)
	reg.RegisterVariable(s.vram)
	reg.RegisterVariable(s.temperature)
	reg.RegisterVariable(s.fanSpeed)

	return s
}

func (s *GPUSource) Update(ctx context.Context) error {
	// Utilization
	util, ret := s.device.GetUtilizationRates()
	if ret == nvml.SUCCESS {
		s.utilization.UpdateValue(float64(util.Gpu))
	}

	// VRAM
	mem, ret := s.device.GetMemoryInfo()
	if ret == nvml.SUCCESS {
		s.vram.UpdateValue(float64(mem.Used))
	}

	// Temperature
	temp, ret := s.device.GetTemperature(nvml.TEMPERATURE_GPU)
	if ret == nvml.SUCCESS {
		s.temperature.UpdateValue(float64(temp))
	}

	// Fan speed
	fan, ret := s.device.GetFanSpeed()
	if ret == nvml.SUCCESS {
		s.fanSpeed.UpdateValue(float64(fan))
	}

	return nil
}

func (s *GPUSource) Close() error { return nil }

// InitGPUSources initializes NVML and creates GPU sources for all detected GPUs.
// Returns a cleanup function to call nvml.Shutdown().
func InitGPUSources(manager *Manager) (cleanup func(), err error) {
	ret := nvml.Init()
	if ret != nvml.SUCCESS {
		log.Printf("NVML not available: %v", nvml.ErrorString(ret))
		return func() {}, nil // Not an error - GPU is optional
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

		source := NewGPUSource(i, device, mem.Total)
		manager.Register(source)
		log.Printf("Registered GPU %d with %d MiB VRAM", i, mem.Total/1024/1024)
	}

	return func() { nvml.Shutdown() }, nil
}
