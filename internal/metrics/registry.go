package metrics

import (
	"fmt"
	"strings"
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
	paths          []string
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
	defer r.mu.Unlock()
	r.claimPath(path)
	r.variables = append(r.variables, m)
	return m
}

// NewConstant creates a constant metric and registers it.
func (r *Registry) NewConstant(path string, value float64, vt ValueType, rangePossible *Range) *ConstantMetric {
	m := newConstantMetric(path, value, vt, rangePossible)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.claimPath(path)
	r.constants = append(r.constants, m)
	return m
}

// claimPath records path, panicking if it is malformed or collides with one
// already registered. The response is a tree keyed by path segments, so a
// duplicate or a path that nests under another (ram/total vs ram/total/x) would
// drop one of the two metrics from /stats.json with no other symptom. Paths are
// compile-time constants, so this fires at startup, before serving. Caller
// holds the write lock.
func (r *Registry) claimPath(path string) {
	if path == "" {
		panic("metrics: empty metric path")
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			panic(fmt.Sprintf("metrics: path %q has an empty segment", path))
		}
	}
	for _, p := range r.paths {
		if p == path || strings.HasPrefix(p, path+"/") || strings.HasPrefix(path, p+"/") {
			panic(fmt.Sprintf("metrics: path %q collides with registered path %q", path, p))
		}
	}
	r.paths = append(r.paths, path)
}

// AllMetrics returns all metrics, variables first then constants. Order does
// not reach the response: the tree keys everything by path, and encoding/json
// emits map keys sorted, so the rendered shape is stable either way.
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
