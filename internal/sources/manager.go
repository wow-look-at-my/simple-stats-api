// Source is the interface for metric collectors.

package sources

import (
	"context"
	"sync"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// Source is the interface for metric collectors.
type Source interface {
	Update(ctx context.Context) error
	Close() error
}

// Manager owns the registered sources and the sampling tick loop. It records
// each completed tick's time on the registry.
type Manager struct {
	reg      *metrics.Registry
	interval time.Duration

	mu      sync.Mutex
	sources []*managed
}

// managed is a source with the failure of its last update, or "" after one that worked.
type managed struct {
	Source
	failure string
}

// note logs an update that fails in a new way, and the first that works again. A source that keeps failing the
// same way says it one time, so a program that runs for weeks does not fill its log.
func (s *managed) note(err error, logf func(format string, args ...any)) {
	failure := ""
	if err != nil {
		failure = err.Error()
	}
	if failure == s.failure {
		return
	}
	if failure == "" {
		logf("Source update works again after: %s", s.failure)
	} else {
		logf("Source update failed: %s", failure)
	}
	s.failure = failure
}

// NewManager creates a manager that ticks at the registry's configured interval.
func NewManager(reg *metrics.Registry) *Manager {
	return &Manager{reg: reg, interval: reg.Config().Interval}
}

// Register adds a source to the manager.
func (m *Manager) Register(s Source) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sources = append(m.sources, &managed{Source: s})
}

// Tick updates all sources concurrently and records the tick time.
func (m *Manager) Tick(ctx context.Context) {
	m.mu.Lock()
	sources := m.sources
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, s := range sources {
		wg.Add(1)
		go func(src *managed) {
			defer wg.Done()
			src.note(src.Update(ctx), m.reg.Logf)
		}(s)
	}
	wg.Wait()

	m.reg.SetLastSampleTime(time.Now())
}

// Run ticks immediately, then on every interval until ctx is cancelled.
func (m *Manager) Run(ctx context.Context) {
	m.Tick(ctx)
	m.Loop(ctx)
}

// Loop ticks on every interval until ctx is cancelled. It does not tick at once.
func (m *Manager) Loop(ctx context.Context) {
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.Tick(ctx)
		}
	}
}

// Close shuts down all sources, returning the last error encountered.
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var lastErr error
	for _, s := range m.sources {
		if err := s.Close(); err != nil {
			lastErr = err
			m.reg.Logf("Source close failed: %v", err)
		}
	}
	return lastErr
}
