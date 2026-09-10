//go:build gpu

package sources

import (
	"fmt"
	"strings"

	"github.com/NVIDIA/go-nvml/pkg/nvml"
)

// gpuProcessReader reads per-process GPU use across every device via NVML,
// keyed by host PID. Sample timestamps are tracked per device so each call
// returns only utilization measured since the last one.
type gpuProcessReader struct {
	devices  []nvml.Device
	lastSeen []uint64
}

func newGPUProcessReader(devices []nvml.Device) *gpuProcessReader {
	return &gpuProcessReader{devices: devices, lastSeen: make([]uint64, len(devices))}
}

// ProcessUsage merges compute-process memory with the per-process
// utilization samples. A device that lacks one of the two calls reports the
// other; a device that fails both is an error.
func (r *gpuProcessReader) ProcessUsage() (map[int]GPUProcessUsage, error) {
	out := map[int]GPUProcessUsage{}
	var failed []string
	for i, dev := range r.devices {
		procs, ret := dev.GetComputeRunningProcesses()
		if ret != nvml.SUCCESS {
			failed = append(failed, fmt.Sprintf("gpu %d processes: %s", i, nvml.ErrorString(ret)))
		}
		for _, p := range procs {
			u := out[int(p.Pid)]
			u.VRAMBytes += p.UsedGpuMemory
			out[int(p.Pid)] = u
		}
		samples, ret := dev.GetProcessUtilization(r.lastSeen[i])
		if ret != nvml.SUCCESS && ret != nvml.ERROR_NOT_FOUND {
			// NOT_FOUND is NVML's answer for "no samples yet", not a failure.
			failed = append(failed, fmt.Sprintf("gpu %d utilization: %s", i, nvml.ErrorString(ret)))
		}
		for _, s := range samples {
			if s.TimeStamp > r.lastSeen[i] {
				r.lastSeen[i] = s.TimeStamp
			}
			u := out[int(s.Pid)]
			u.SMPercent += float64(s.SmUtil)
			out[int(s.Pid)] = u
		}
	}
	if len(failed) > 0 {
		return out, fmt.Errorf("%s", strings.Join(failed, "; "))
	}
	return out, nil
}
