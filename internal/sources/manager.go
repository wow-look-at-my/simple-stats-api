package sources

import (
	"context"
	"log"
	"sync"
	"time"

	"stats-api/internal/metrics"
)

// Source is the interface for metric collectors
type Source interface {
	Update(ctx context.Context) error
	Close() error
}

// Manager handles all metric sources and the tick loop
type Manager struct {
	mu      sync.Mutex
	sources []Source
}

// NewManager creates a new source manager
func NewManager() *Manager {
	return &Manager{}
}

// Register adds a source to the manager
func (m *Manager) Register(s Source) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sources = append(m.sources, s)
}

// Tick updates all sources once
func (m *Manager) Tick(ctx context.Context) {
	m.mu.Lock()
	sources := m.sources
	m.mu.Unlock()

	var wg sync.WaitGroup
	for _, s := range sources {
		wg.Add(1)
		go func(src Source) {
			defer wg.Done()
			if err := src.Update(ctx); err != nil {
				log.Printf("Source update failed: %v", err)
			}
		}(s)
	}
	wg.Wait()

	metrics.Global().SetLastSampleTime(time.Now())
}

// Run starts the tick loop
func (m *Manager) Run(ctx context.Context) {
	// Initial tick
	m.Tick(ctx)

	ticker := time.NewTicker(time.Duration(metrics.IntervalSeconds) * time.Second)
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

// Close shuts down all sources
func (m *Manager) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var lastErr error
	for _, s := range m.sources {
		if err := s.Close(); err != nil {
			lastErr = err
			log.Printf("Source close failed: %v", err)
		}
	}
	return lastErr
}
