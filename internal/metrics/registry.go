package metrics

import (
	"sync"
	"time"
)

// Config holds sampling parameters shared by the registry, the tick loop, and
// the API's sampling metadata.
type Config struct {
	Interval    time.Duration // time between sample ticks
	HistorySize int           // samples retained per variable metric
}

// DefaultConfig returns the standard 1-second / 300-sample configuration.
func DefaultConfig() Config {
	return Config{Interval: time.Second, HistorySize: DefaultHistorySize}
}

// Registry holds all registered metrics for one server instance. There is no
// global registry: the owner constructs one with NewRegistry and injects it
// into sources and handlers, which keeps instances and tests isolated.
type Registry struct {
	cfg Config

	mu             sync.RWMutex
	variables      []*VariableMetric
	constants      []*ConstantMetric
	lastSampleTime *time.Time
}

// NewRegistry creates an empty registry with the given configuration.
func NewRegistry(cfg Config) *Registry {
	if cfg.Interval <= 0 {
		cfg.Interval = time.Second
	}
	if cfg.HistorySize <= 0 {
		cfg.HistorySize = DefaultHistorySize
	}
	return &Registry{cfg: cfg}
}

// Config returns the registry's sampling configuration.
func (r *Registry) Config() Config { return r.cfg }

// NewVariable creates a variable metric sized to this registry's history
// configuration and registers it. The returned pointer supports WithDescription.
func (r *Registry) NewVariable(path string, vt ValueType, rangePossible *Range) *VariableMetric {
	m := newVariableMetric(path, vt, rangePossible, r.cfg.HistorySize)
	r.mu.Lock()
	r.variables = append(r.variables, m)
	r.mu.Unlock()
	return m
}

// NewConstant creates a constant metric and registers it.
func (r *Registry) NewConstant(path string, value float64, vt ValueType, rangePossible *Range) *ConstantMetric {
	m := newConstantMetric(path, value, vt, rangePossible)
	r.mu.Lock()
	r.constants = append(r.constants, m)
	r.mu.Unlock()
	return m
}

// AllMetrics returns all metrics (variables then constants), sorted by path so
// the response and schema have a stable shape regardless of registration order.
func (r *Registry) AllMetrics() []Metric {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make([]Metric, 0, len(r.variables)+len(r.constants))
	for _, m := range r.variables {
		result = append(result, m)
	}
	for _, m := range r.constants {
		result = append(result, m)
	}
	return result
}

// SetLastSampleTime records when the most recent tick completed.
func (r *Registry) SetLastSampleTime(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastSampleTime = &t
}

// LastSampleTime returns the most recent tick time, or nil before the first tick.
func (r *Registry) LastSampleTime() *time.Time {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.lastSampleTime
}
