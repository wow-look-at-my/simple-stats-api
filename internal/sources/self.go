package sources

import (
	"context"
	"runtime"

	"stats-api/internal/metrics"
)

// SelfSource collects process memory metrics
type SelfSource struct {
	heapAlloc *metrics.VariableMetric
	alloc     *metrics.VariableMetric
}

// NewSelfSource creates a new self metrics source
func NewSelfSource() *SelfSource {
	s := &SelfSource{}
	s.heapAlloc = metrics.NewVariableMetric("self/heap_alloc", metrics.ValueTypeBytes, nil)
	s.alloc = metrics.NewVariableMetric("self/alloc", metrics.ValueTypeBytes, nil)

	reg := metrics.Global()
	reg.RegisterVariable(s.heapAlloc)
	reg.RegisterVariable(s.alloc)

	return s
}

func (s *SelfSource) Update(ctx context.Context) error {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	s.heapAlloc.UpdateValue(float64(m.HeapAlloc))
	s.alloc.UpdateValue(float64(m.Alloc))

	return nil
}

func (s *SelfSource) Close() error { return nil }
