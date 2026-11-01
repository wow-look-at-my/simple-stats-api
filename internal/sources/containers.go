// GPUProcessUsage is a process's share of the GPUs, keyed by host PID.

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

	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// GPUProcessUsage is a process's share of the GPUs, keyed by host PID.
type GPUProcessUsage struct {
	SMPercent float64 // streaming-multiprocessor utilization percent
	VRAMBytes uint64
}

// GPUProcessReader reports per-process GPU use. Without a reader, containers get no GPU metrics.
type GPUProcessReader interface {
	ProcessUsage() (map[int]GPUProcessUsage, error)
}

// containerMetrics is the metric set registered for a running container.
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
	diskUsed  *metrics.VariableMetric // nil until a size refresh reports its SizeRw

	prevCPU    uint64
	prevSystem uint64
	cpuSet     bool
	rx, tx     rateTracker
	rd, wr     rateTracker
}

// ContainersSource registers per-container metrics from the Docker Engine API, reconciled on every tick.
type ContainersSource struct {
	reg      *metrics.Registry
	client   *dockerClient
	gpu      GPUProcessReader
	cpuCount int
	interval float64
	clock    func() time.Time

	running *metrics.VariableMetric
	byID    map[string]*containerMetrics

	// Writable-layer sizes refresh in the background every diskInterval, so a slow layer walk never holds up a tick.
	sizeClient   *dockerClient
	diskInterval time.Duration
	spawn        func(func())
	sizeMu       sync.Mutex
	sizeBusy     bool
	sizeStarted  time.Time
	sizeDone     *sizeRefresh
}

// sizeRefresh is one finished size listing, not yet applied.
type sizeRefresh struct {
	sizes map[string]int64
	err   error
}

// DefaultDockerSocket is where the daemon listens on a stock install.
const DefaultDockerSocket = "/var/run/docker.sock"

// DefaultContainerDiskInterval is how often writable-layer sizes refresh.
const DefaultContainerDiskInterval = time.Minute

// NewContainersSource registers the docker/containers count. A missing socket is
// an error, so the caller leaves the whole category out.
func NewContainersSource(reg *metrics.Registry, socketPath string, cpuCount int, gpu GPUProcessReader, diskInterval time.Duration) (*ContainersSource, error) {
	if _, err := os.Stat(socketPath); err != nil {
		return nil, fmt.Errorf("docker socket %s: %w", socketPath, err)
	}
	if diskInterval <= 0 {
		return nil, fmt.Errorf("container disk interval must be positive, got %s", diskInterval)
	}
	s := &ContainersSource{
		reg:          reg,
		client:       newDockerClient(socketPath, dockerTimeout),
		gpu:          gpu,
		cpuCount:     cpuCount,
		interval:     reg.Config().Interval.Seconds(),
		clock:        time.Now,
		byID:         map[string]*containerMetrics{},
		sizeClient:   newDockerClient(socketPath, dockerSizeTimeout),
		diskInterval: diskInterval,
		spawn:        func(f func()) { go f() },
	}
	s.running = reg.NewVariable(client.DockerContainers, metrics.ValueTypeCount, nil).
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
			s.reg.RemovePrefix(client.Container(cm.name).Prefix)
			delete(s.byID, id)
		}
		s.reg.RemovePrefix(client.DockerContainers)
		s.running = nil
		s.sizeMu.Lock()
		s.sizeDone, s.sizeStarted = nil, time.Time{}
		s.sizeMu.Unlock()
		return fmt.Errorf("docker: list containers: %w", err)
	}
	if s.running == nil {
		s.running = s.reg.NewVariable(client.DockerContainers, metrics.ValueTypeCount, nil).
			WithDescription("Running containers reported by the Docker daemon")
	}

	current := make(map[string]string, len(list))
	for _, c := range list {
		if c.State != "" && c.State != "running" {
			continue
		}
		name := c.name()
		if !validSegment(name) {
			log.Printf("docker: container %q skipped: its name cannot be a metric path segment", name)
			continue
		}
		current[c.ID] = name
	}
	// Free paths before claiming any: a recreated container keeps its name under
	// a new ID, and the registry panics on a path its predecessor still holds.
	for id, cm := range s.byID {
		if current[id] != cm.name {
			s.reg.RemovePrefix(client.Container(cm.name).Prefix)
			delete(s.byID, id)
		}
	}
	for id, name := range current {
		if _, ok := s.byID[id]; !ok {
			s.byID[id] = s.register(id, name)
		}
	}
	s.running.UpdateValue(float64(len(s.byID)))

	now := s.clock()
	sizeErr := s.applySizes()
	s.startSizeRefresh(ctx, now)

	var gpuByPID map[int]GPUProcessUsage
	if s.gpu != nil {
		m, err := s.gpu.ProcessUsage()
		if err != nil {
			log.Printf("docker: gpu process usage: %v", err)
		} else {
			gpuByPID = m
		}
	}

	// Sample every container in parallel, so a tick does not scale with the container count.
	var wg sync.WaitGroup
	errs := make([]error, 0, len(s.byID)+1)
	if sizeErr != nil {
		errs = append(errs, sizeErr)
	}
	var errMu sync.Mutex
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

// applySizes feeds the latest finished size refresh, once. A container the
// refresh did not size loses its metric, because its last size would read as live.
func (s *ContainersSource) applySizes() error {
	s.sizeMu.Lock()
	r := s.sizeDone
	s.sizeDone = nil
	s.sizeMu.Unlock()
	if r == nil {
		return nil
	}
	for _, cm := range s.byID {
		size, ok := r.sizes[cm.id]
		if r.err == nil && ok {
			if cm.diskUsed == nil {
				cm.diskUsed = s.reg.NewVariable(client.Container(cm.name).DiskUsed, metrics.ValueTypeBytes, nil).
					WithDescription("Size of the container's writable layer")
			}
			cm.diskUsed.UpdateValue(float64(size))
		} else if cm.diskUsed != nil {
			s.reg.RemovePrefix(client.Container(cm.name).DiskUsed)
			cm.diskUsed = nil
		}
	}
	if r.err != nil {
		return fmt.Errorf("container sizes: %w", r.err)
	}
	return nil
}

// startSizeRefresh starts a size listing when diskInterval has passed since the
// last one started and none is running.
func (s *ContainersSource) startSizeRefresh(ctx context.Context, now time.Time) {
	s.sizeMu.Lock()
	due := !s.sizeBusy && (s.sizeStarted.IsZero() || now.Sub(s.sizeStarted) >= s.diskInterval)
	if due {
		s.sizeBusy, s.sizeStarted = true, now
	}
	s.sizeMu.Unlock()
	if !due {
		return
	}
	s.spawn(func() {
		sizes, err := s.sizeClient.writableSizes(ctx)
		s.sizeMu.Lock()
		s.sizeDone = &sizeRefresh{sizes: sizes, err: err}
		s.sizeBusy = false
		s.sizeMu.Unlock()
	})
}

func (s *ContainersSource) register(id, name string) *containerMetrics {
	cp := client.Container(name)
	cm := &containerMetrics{
		id:   id,
		name: name,
		rx:   rateTracker{name: cp.RxRate, fallback: s.interval},
		tx:   rateTracker{name: cp.TxRate, fallback: s.interval},
		rd:   rateTracker{name: cp.DiskReadRate, fallback: s.interval},
		wr:   rateTracker{name: cp.DiskWriteRate, fallback: s.interval},
	}
	cm.cpu = s.reg.NewVariable(cp.CPUPercent, metrics.ValueTypePercent, &metrics.Range{0, float64(s.cpuCount) * 100}).
		WithDescription("Container CPU usage across all host cores")
	cm.ramUsed = s.reg.NewVariable(cp.RAMUsed, metrics.ValueTypeBytes, nil).
		WithDescription("Container memory in use, excluding page cache")
	cm.ramPct = s.reg.NewVariable(cp.RAMPercent, metrics.ValueTypePercent, &metrics.Range{0, 100}).
		WithDescription("Container memory in use as a share of its limit")
	cm.pids = s.reg.NewVariable(cp.Pids, metrics.ValueTypeCount, nil).
		WithDescription("Processes in the container")
	cm.rxRate = s.reg.NewVariable(cp.RxRate, metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Container network receive throughput")
	cm.txRate = s.reg.NewVariable(cp.TxRate, metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Container network transmit throughput")
	cm.readRate = s.reg.NewVariable(cp.DiskReadRate, metrics.ValueTypeBytesPerSec, nil).
		WithDescription("Container block device read throughput")
	cm.writeRate = s.reg.NewVariable(cp.DiskWriteRate, metrics.ValueTypeBytesPerSec, nil).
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
			cp := client.Container(cm.name)
			if cm.gpuUtil == nil {
				cm.gpuUtil = s.reg.NewVariable(cp.GPUUtil, metrics.ValueTypePercent, &metrics.Range{0, 100}).
					WithDescription("GPU utilization of this container's processes")
				cm.gpuVRAM = s.reg.NewVariable(cp.GPUVRAM, metrics.ValueTypeBytes, nil).
					WithDescription("GPU memory held by this container's processes")
			}
			cm.gpuUtil.UpdateValue(sm)
			cm.gpuVRAM.UpdateValue(float64(vram))
		} else if cm.gpuUtil != nil {
			// Its GPU work ended: an empty reading is the true reading now.
			cm.gpuUtil.UpdateValue(0)
			cm.gpuVRAM.UpdateValue(0)
		}
	}
	return nil
}

// containerCPUPercent is the docker CLI's formula: the container's share of
// system CPU time, scaled to online CPUs, the same convention as the host's cpu/percent.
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

// validSegment rejects an empty name, a slash, and an all-digit name, which the
// response tree would read as an array index.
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
	s.sizeClient.http.CloseIdleConnections()
	return nil
}
