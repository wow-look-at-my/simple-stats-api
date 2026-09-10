package sources

import (
	"context"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/wow-look-at-my/go-containers/set"
	"stats-api/internal/metrics"
)

// GPUProcessUsage is one process's share of the GPUs, keyed by host PID.
type GPUProcessUsage struct {
	SMPercent float64 // streaming-multiprocessor utilization, 0..100
	VRAMBytes uint64
}

// GPUProcessReader reports per-process GPU use. The NVML-backed GPU sources
// implement it. Without one, containers get no GPU metrics, and that absence
// is the honest answer.
type GPUProcessReader interface {
	ProcessUsage() (map[int]GPUProcessUsage, error)
}

// containerMetrics is the metric set registered for one running container.
type containerMetrics struct {
	id   string
	name string

	cpu       *metrics.VariableMetric
	ramUsed   *metrics.VariableMetric
	ramPct    *metrics.VariableMetric
	pids      *metrics.VariableMetric
	rxRate    *metrics.VariableMetric
	txRate    *metrics.VariableMetric
	readRate  *metrics.VariableMetric
	writeRate *metrics.VariableMetric
	gpuUtil   *metrics.VariableMetric // nil until a GPU reader attributes work to it
	gpuVRAM   *metrics.VariableMetric

	prevCPU    uint64
	prevSystem uint64
	cpuSet     bool
	rx, tx     rateTracker
	rd, wr     rateTracker
}

// ContainersSource registers per-container metrics under containers/<name>/
// from the Docker Engine API, and docker/containers with the running count.
// Containers come and go, so the metric set is reconciled on every tick.
type ContainersSource struct {
	reg      *metrics.Registry
	client   *dockerClient
	gpu      GPUProcessReader
	cpuCount int
	interval float64
	clock    func() time.Time

	running *metrics.VariableMetric
	byID    map[string]*containerMetrics
}

// DefaultDockerSocket is where the daemon listens on a stock install.
const DefaultDockerSocket = "/var/run/docker.sock"

// NewContainersSource registers the docker/containers count and prepares the
// per-container set. It returns an error when the socket is not there, so the
// caller can leave the whole category out rather than serve an empty one.
func NewContainersSource(reg *metrics.Registry, socketPath string, cpuCount int, gpu GPUProcessReader) (*ContainersSource, error) {
	if _, err := os.Stat(socketPath); err != nil {
		return nil, fmt.Errorf("docker socket %s: %w", socketPath, err)
	}
	s := &ContainersSource{
		reg:      reg,
		client:   newDockerClient(socketPath),
		gpu:      gpu,
		cpuCount: cpuCount,
		interval: reg.Config().Interval.Seconds(),
		clock:    time.Now,
		byID:     map[string]*containerMetrics{},
	}
	s.running = reg.NewVariable("docker/containers", metrics.ValueTypeCount, nil).
		WithDescription("Running containers reported by the Docker daemon")
	return s, nil
}

// Update lists the running containers, registers metrics for new ones, drops
// the metrics of ones that stopped, and samples the rest concurrently.
func (s *ContainersSource) Update(ctx context.Context) error {
	list, err := s.client.listRunning(ctx)
	if err != nil {
		// The daemon is unreachable: every container figure is now unknown.
		for id, cm := range s.byID {
			s.reg.RemovePrefix("containers/" + cm.name)
			delete(s.byID, id)
		}
		s.reg.RemovePrefix("docker/containers")
		s.running = nil
		return fmt.Errorf("docker: list containers: %w", err)
	}
	if s.running == nil {
		s.running = s.reg.NewVariable("docker/containers", metrics.ValueTypeCount, nil).
			WithDescription("Running containers reported by the Docker daemon")
	}

	seen := set.New[string]()
	for _, c := range list {
		if c.State != "" && c.State != "running" {
			continue
		}
		name := c.name()
		if !validSegment(name) {
			log.Printf("docker: container %q skipped: its name cannot be a metric path segment", name)
			continue
		}
		seen.Add(c.ID)
		if _, ok := s.byID[c.ID]; !ok {
			s.byID[c.ID] = s.register(c.ID, name)
		}
	}
	for id, cm := range s.byID {
		if !seen.Contains(id) {
			s.reg.RemovePrefix("containers/" + cm.name)
			delete(s.byID, id)
		}
	}
	s.running.UpdateValue(float64(len(s.byID)))

	var gpuByPID map[int]GPUProcessUsage
	if s.gpu != nil {
		m, err := s.gpu.ProcessUsage()
		if err != nil {
			log.Printf("docker: gpu process usage: %v", err)
		} else {
			gpuByPID = m
		}
	}

	// Sample every container in parallel. The socket is local, so the cost
	// is the daemon's own cgroup reads, and a tick must not take N times that.
	var wg sync.WaitGroup
	errs := make([]error, 0, len(s.byID))
	var errMu sync.Mutex
	now := s.clock()
	for _, cm := range s.byID {
		wg.Add(1)
		go func(cm *containerMetrics) {
			defer wg.Done()
			if err := s.sample(ctx, cm, now, gpuByPID); err != nil {
				errMu.Lock()
				errs = append(errs, err)
				errMu.Unlock()
			}
		}(cm)
	}
	wg.Wait()
	if len(errs) > 0 {
		msgs := make([]string, len(errs))
		for i, e := range errs {
			msgs[i] = e.Error()
		}
		sort.Strings(msgs)
		return fmt.Errorf("docker: %s", strings.Join(msgs, "; "))
	}
	return nil
}

func (s *ContainersSource) register(id, name string) *containerMetrics {
	p := "containers/" + name
	cm := &containerMetrics{
		id:   id,
		name: name,
		rx:   rateTracker{name: p + "/network/rx_rate", fallback: s.interval},
		tx:   rateTracker{name: p + "/network/tx_rate", fallback: s.interval},
		rd:   rateTracker{name: p + "/disk/io/read_rate", fallback: s.interval},
		wr:   rateTracker{name: p + "/disk/io/write_rate", fallback: s.interval},
	}
	cm.cpu = s.reg.NewVariable(p+"/cpu/percent", metrics.ValueTypePercent, &metrics.Range{0, float64(s.cpuCount) * 100}).
		WithDescription("Container CPU usage across all host cores")
	cm.ramUsed = s.reg.NewVariable(p+"/ram/used", metrics.ValueTypeBytes, nil).
		WithDescription("Container memory in use, excluding page cache")
	cm.ramPct = s.reg.NewVariable(p+"/ram/percent", metrics.ValueTypePercent, &metrics.Range{0, 100}).
		WithDescription("Container memory in use as a share of its limit")
	cm.pids = s.reg.NewVariable(p+"/pids", metrics.ValueTypeCount, nil).
		WithDescription("Processes in the container")
	cm.rxRate = s.reg.NewVariable(p+"/network/rx_rate", metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Container network receive throughput")
	cm.txRate = s.reg.NewVariable(p+"/network/tx_rate", metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Container network transmit throughput")
	cm.readRate = s.reg.NewVariable(p+"/disk/io/read_rate", metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Container block device read throughput")
	cm.writeRate = s.reg.NewVariable(p+"/disk/io/write_rate", metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Container block device write throughput")
	return cm
}

func (s *ContainersSource) sample(ctx context.Context, cm *containerMetrics, now time.Time, gpuByPID map[int]GPUProcessUsage) error {
	st, err := s.client.stats(ctx, cm.id)
	if err != nil {
		return fmt.Errorf("%s: stats: %w", cm.name, err)
	}

	total := st.CPUStats.CPUUsage.TotalUsage
	system := st.CPUStats.SystemCPUUsage
	if cm.cpuSet {
		if pct, ok := containerCPUPercent(cm.prevCPU, total, cm.prevSystem, system, int(st.CPUStats.OnlineCPUs), s.cpuCount); ok {
			cm.cpu.UpdateValue(pct)
		}
	}
	cm.prevCPU, cm.prevSystem, cm.cpuSet = total, system, true

	used := st.memUsed()
	cm.ramUsed.UpdateValue(float64(used))
	if limit := st.MemoryStats.Limit; limit > 0 {
		cm.ramPct.UpdateValue(100 * float64(used) / float64(limit))
	}
	cm.pids.UpdateValue(float64(st.PidsStats.Current))

	rx, tx := st.netTotals()
	if v, ok := cm.rx.rate(rx, now); ok {
		cm.rxRate.UpdateValue(v)
	}
	if v, ok := cm.tx.rate(tx, now); ok {
		cm.txRate.UpdateValue(v)
	}
	rd, wr := st.blockTotals()
	if v, ok := cm.rd.rate(rd, now); ok {
		cm.readRate.UpdateValue(v)
	}
	if v, ok := cm.wr.rate(wr, now); ok {
		cm.writeRate.UpdateValue(v)
	}

	if len(gpuByPID) > 0 {
		pids, err := s.client.top(ctx, cm.id)
		if err != nil {
			return fmt.Errorf("%s: top: %w", cm.name, err)
		}
		var sm float64
		var vram uint64
		var hit bool
		for _, pid := range pids {
			if u, ok := gpuByPID[pid]; ok {
				sm += u.SMPercent
				vram += u.VRAMBytes
				hit = true
			}
		}
		if hit {
			p := "containers/" + cm.name
			if cm.gpuUtil == nil {
				cm.gpuUtil = s.reg.NewVariable(p+"/gpu/utilization", metrics.ValueTypePercent, &metrics.Range{0, 100}).
					WithDescription("GPU utilization of this container's processes")
				cm.gpuVRAM = s.reg.NewVariable(p+"/gpu/vram", metrics.ValueTypeBytes, nil).
					WithDescription("GPU memory held by this container's processes")
			}
			cm.gpuUtil.UpdateValue(sm)
			cm.gpuVRAM.UpdateValue(float64(vram))
		} else if cm.gpuUtil != nil {
			// Its GPU work ended: zero is the true reading now.
			cm.gpuUtil.UpdateValue(0)
			cm.gpuVRAM.UpdateValue(0)
		}
	}
	return nil
}

// containerCPUPercent is the docker CLI's formula: the container's share of
// the system's CPU time over the interval, scaled to online CPUs, so 100 is
// one full core. The range is 0..hostCores*100, the same convention as the
// host's cpu/percent. ok is false without a usable delta.
func containerCPUPercent(prevCPU, curCPU, prevSystem, curSystem uint64, onlineCPUs, hostCPUs int) (float64, bool) {
	if curCPU < prevCPU || curSystem <= prevSystem {
		return 0, false
	}
	cpus := onlineCPUs
	if cpus <= 0 {
		cpus = hostCPUs
	}
	pct := float64(curCPU-prevCPU) / float64(curSystem-prevSystem) * float64(cpus) * 100
	if lim := float64(hostCPUs) * 100; pct > lim {
		pct = lim
	}
	return pct, true
}

// validSegment reports whether name can be a metric path segment: not empty,
// no slash, and not all digits, which the response tree would read as an
// array index.
func validSegment(name string) bool {
	if name == "" || strings.Contains(name, "/") {
		return false
	}
	for _, c := range name {
		if c < '0' || c > '9' {
			return true
		}
	}
	return false
}

func (s *ContainersSource) Close() error {
	s.client.http.CloseIdleConnections()
	return nil
}
