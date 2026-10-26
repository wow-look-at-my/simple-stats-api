// The server registers its metrics under these paths, and a reader looks them up by the same names.

package client

import "strconv"

// The server registers its metrics under these paths, and a reader looks them
// up by the same names.
const (
	CPUPercent = "cpu/percent"
	CPUCount   = "cpu/count"

	RAMPercent   = "ram/percent"
	RAMUsed      = "ram/used"
	RAMTotal     = "ram/total"
	RAMSwapUsed  = "ram/swap_used"
	RAMSwapTotal = "ram/swap_total"

	DiskPercent      = "disk/percent"
	DiskUsed         = "disk/used"
	DiskTotal        = "disk/total"
	DiskIOReadRate   = "disk/io/read_rate"
	DiskIOWriteRate  = "disk/io/write_rate"
	DiskIORead1m     = "disk/io/read_1m"
	DiskIOWrite1m    = "disk/io/write_1m"
	NetworkRxRate    = "network/rx_rate"
	NetworkTxRate    = "network/tx_rate"
	SystemLoad1m     = "system/load/1m"
	SystemLoad1mCore = "system/load/1m_per_core"
	SystemLoad5m     = "system/load/5m"
	SystemLoad15m    = "system/load/15m"
	SystemCtxt       = "system/context_switches"
	SystemRunning    = "system/procs_running"
	SystemUptime     = "system/uptime"

	SelfHeapAlloc  = "self/heap_alloc"
	SelfSys        = "self/sys"
	SelfGoroutines = "self/goroutines"

	DockerContainers  = "docker/containers"
	DockerDiskPercent = "docker/disk/percent"
	DockerDiskUsed    = "docker/disk/used"
	DockerDiskTotal   = "docker/disk/total"
	DockerVolumes     = "docker/volumes"
	DockerVolumeScan  = "docker/volume_scan"
)

// Category prefixes of the per-object metrics.
const (
	ContainersPrefix = "containers/"
	VolumesPrefix    = "volumes/"
)

// CPUCorePercent is the path of one core's usage.
func CPUCorePercent(core int) string { return "cpu/cores/" + strconv.Itoa(core) + "/percent" }

// GPUMetric is the path of one field of one GPU.
func GPUMetric(gpu int, field string) string { return "gpu/" + strconv.Itoa(gpu) + "/" + field }

// ContainerPaths names the metrics of one container.
type ContainerPaths struct {
	Prefix, CPUPercent, RAMUsed, RAMPercent, Pids                           string
	RxRate, TxRate, DiskReadRate, DiskWriteRate, DiskUsed, GPUUtil, GPUVRAM string
}

// Container returns the paths of the container called name.
func Container(name string) ContainerPaths {
	p := ContainersPrefix + name
	return ContainerPaths{
		Prefix:        p,
		CPUPercent:    p + "/cpu/percent",
		RAMUsed:       p + "/ram/used",
		RAMPercent:    p + "/ram/percent",
		Pids:          p + "/pids",
		RxRate:        p + "/network/rx_rate",
		TxRate:        p + "/network/tx_rate",
		DiskReadRate:  p + "/disk/io/read_rate",
		DiskWriteRate: p + "/disk/io/write_rate",
		DiskUsed:      p + "/disk/used",
		GPUUtil:       p + "/gpu/utilization",
		GPUVRAM:       p + "/gpu/vram",
	}
}

// VolumePrefix is the prefix of every metric of the volume called name.
func VolumePrefix(name string) string { return VolumesPrefix + name }

// VolumeUsed is the path of the disk use of the volume called name.
func VolumeUsed(name string) string { return VolumePrefix(name) + "/used" }
