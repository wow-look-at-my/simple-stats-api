// SelfSource reports this process's own runtime stats.

package sources

import (
	"context"
	"runtime"

	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// SelfSource reports this process's own runtime stats.
type SelfSource struct {
	heapAlloc  *metrics.VariableMetric
	sys        *metrics.VariableMetric
	goroutines *metrics.VariableMetric
}

// NewSelfSource registers the process self-metrics.
func NewSelfSource(reg *metrics.Registry) *SelfSource {
	return &SelfSource{
		heapAlloc: reg.NewVariable(client.SelfHeapAlloc, metrics.ValueTypeBytes, nil).
			WithDescription("Live heap memory in use"),
		sys: reg.NewVariable(client.SelfSys, metrics.ValueTypeBytes, nil).
			WithDescription("Total memory obtained from the OS"),
		goroutines: reg.NewVariable(client.SelfGoroutines, metrics.ValueTypeCount, nil).
			WithDescription("Number of running goroutines"),
	}
}

func (s *SelfSource) Update(ctx context.Context) error {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	s.heapAlloc.UpdateValue(float64(m.HeapAlloc))
	s.sys.UpdateValue(float64(m.Sys))
	s.goroutines.UpdateValue(float64(runtime.NumGoroutine()))
	return nil
}

func (s *SelfSource) Close() error { return nil }
