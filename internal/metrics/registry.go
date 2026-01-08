package metrics

import (
	"sync"
	"time"
)

// Registry holds all registered metrics
type Registry struct {
	mu             sync.RWMutex
	variables      []*VariableMetric
	constants      []*ConstantMetric
	lastSampleTime *time.Time
}

var globalRegistry = &Registry{}

// Global returns the global metric registry
func Global() *Registry {
	return globalRegistry
}

// RegisterVariable adds a variable metric to the registry
func (r *Registry) RegisterVariable(m *VariableMetric) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.variables = append(r.variables, m)
}

// RegisterConstant adds a constant metric to the registry
func (r *Registry) RegisterConstant(m *ConstantMetric) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.constants = append(r.constants, m)
}

// Variables returns all variable metrics
func (r *Registry) Variables() []*VariableMetric {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.variables
}

// Constants returns all constant metrics
func (r *Registry) Constants() []*ConstantMetric {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.constants
}

// AllMetrics returns all metrics (variables and constants)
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

// SetLastSampleTime updates the last sample time
func (r *Registry) SetLastSampleTime(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastSampleTime = &t
}

// LastSampleTime returns the last sample time
func (r *Registry) LastSampleTime() *time.Time {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.lastSampleTime
}

// Constants for sampling configuration
const (
	IntervalSeconds = 1
	MaxHistorySize  = HistorySize
)
