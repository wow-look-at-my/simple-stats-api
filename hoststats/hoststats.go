// Package hoststats runs the host metric sources inside another program and
// hands out readings in the shape client.Fetch returns. A reader can switch
// between this sampler and a remote stats-api with no other change.
package hoststats

import (
	"context"
	"os/exec"
	"runtime"
	"sync"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
	"github.com/wow-look-at-my/simple-stats-api/internal/sources"
)

const defaultHistorySize = 60

// Options configure Start. The zero value samples /proc every second.
type Options struct {
	// Interval is the time between samples. Zero means one second.
	Interval time.Duration
	// HistorySize is how many past samples each metric keeps.
	HistorySize int
	// ProcPath is the proc filesystem to read. Empty means /proc.
	ProcPath string
	// GPU also starts the nvidia-smi readers when nvidia-smi answers. Off by default because it starts child processes.
	GPU bool
	// Logf receives a line when a source starts to fail, fails another way, or works again. Nil discards them.
	Logf func(format string, args ...any)
	// Start starts each program the sampler runs, nvidia-smi among them.
	Start func(cmd *exec.Cmd) error
}

// Sampler samples the host on its own goroutine until Close.
type Sampler struct {
	reg        *metrics.Registry
	manager    *sources.Manager
	gpuCleanup func()
	cancel     context.CancelFunc
	done       chan struct{}

	closeOnce sync.Once
	closeErr  error
}

// Start registers the host sources (CPU, RAM, network, system; GPU when asked
// and available), takes one sample at once, and then samples every Interval.
func Start(opts Options) (*Sampler, error) {
	s := start(opts)
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		s.manager.Loop(ctx)
	}()
	return s, nil
}

// start builds the sampler and takes the first sample. It starts no loop.
func start(opts Options) *Sampler {
	if opts.Interval <= 0 {
		opts.Interval = time.Second
	}
	if opts.HistorySize <= 0 {
		opts.HistorySize = defaultHistorySize
	}
	if opts.ProcPath == "" {
		opts.ProcPath = "/proc"
	}
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	reg := metrics.NewRegistry(metrics.Config{Interval: opts.Interval, HistorySize: opts.HistorySize, Logf: logf})
	manager := sources.NewManager(reg)
	manager.Register(sources.NewCPUSource(reg, opts.ProcPath, runtime.NumCPU()))
	manager.Register(sources.NewRAMSource(reg, opts.ProcPath))
	manager.Register(sources.NewNetworkSource(reg, opts.ProcPath))
	manager.Register(sources.NewSystemSource(reg, opts.ProcPath, runtime.NumCPU()))

	s := &Sampler{reg: reg, manager: manager, gpuCleanup: func() {}, cancel: func() {}}
	if opts.GPU {
		// A host without nvidia-smi gives a no-op cleanup and a logged line, not an error.
		s.gpuCleanup, _, _ = sources.InitGPUSources(reg, manager, opts.Start)
	}
	s.tick()
	return s
}

// tick takes one sample of every source.
func (s *Sampler) tick() {
	s.manager.Tick(context.Background())
}

// Snapshot is the current reading of every metric, in the shape client.Fetch
// returns. history caps the past samples each metric carries: zero keeps none,
// a negative value keeps all.
func (s *Sampler) Snapshot(history int) *client.Snapshot {
	reported := s.reg.Reported()
	snap := &client.Snapshot{Sampling: s.reg.Sampling(), Metrics: make(map[string]client.Metric, len(reported))}
	for _, m := range reported {
		snap.Metrics[m.Path()] = metrics.Render(m, history)
	}
	return snap
}

// Metric is one metric by its path (the client package's path constants), with
// up to history past samples. ok is false for a path the host does not offer.
func (s *Sampler) Metric(path string, history int) (m client.Metric, ok bool) {
	for _, r := range s.reg.Reported() {
		if r.Path() == path {
			return metrics.Render(r, history), true
		}
	}
	return client.Metric{}, false
}

// Close stops sampling and closes the sources. It is safe to call more than once.
func (s *Sampler) Close() error {
	s.closeOnce.Do(func() {
		s.cancel()
		if s.done != nil {
			<-s.done
		}
		s.gpuCleanup()
		s.closeErr = s.manager.Close()
	})
	return s.closeErr
}
