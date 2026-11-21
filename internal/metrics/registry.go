// Config holds sampling parameters shared by the registry, the tick loop, and the API's sampling metadata.

package metrics

import (
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/client"
)

// Config holds sampling parameters shared by the registry, the tick loop, and
// the API's sampling metadata.
type Config struct {
	Interval    time.Duration // time between sample ticks
	HistorySize int           // samples retained per variable metric
	// Logf receives each problem line the sources report. Nil means the standard log package.
	Logf func(format string, args ...any)
}

// DefaultConfig returns the standard interval and history size.
func DefaultConfig() Config {
	return Config{Interval: time.Second, HistorySize: DefaultHistorySize}
}

// Registry holds the metrics of a server instance. No global exists: the owner injects it, so tests stay isolated.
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

// Logf writes one problem line through Config.Logf.
func (r *Registry) Logf(format string, args ...any) {
	if r.cfg.Logf != nil {
		r.cfg.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// Sampling is the sampling block of stats.json for this registry.
func (r *Registry) Sampling() client.Sampling {
	var last *string
	if t := r.LastSampleTime(); t != nil {
		s := t.Format(time.RFC3339Nano)
		last = &s
	}
	return client.Sampling{
		IntervalSeconds: r.cfg.Interval.Seconds(),
		LastSampleTime:  last,
		MaxHistorySize:  r.cfg.HistorySize,
	}
}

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

// claimPath records path. It panics on a malformed path, a duplicate, or a
// path that nests under a registered path: the response tree would silently
// drop a metric. Caller holds the write lock.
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

// RemovePrefix unregisters every metric at prefix or nested under it and frees
// those paths. A stopped container must not keep a frozen value. Returns the count removed.
func (r *Registry) RemovePrefix(prefix string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	match := func(p string) bool { return p == prefix || strings.HasPrefix(p, prefix+"/") }
	n := 0
	keepVars := r.variables[:0]
	for _, m := range r.variables {
		if match(m.path) {
			n++
			continue
		}
		keepVars = append(keepVars, m)
	}
	r.variables = keepVars
	keepConsts := r.constants[:0]
	for _, m := range r.constants {
		if match(m.path) {
			n++
			continue
		}
		keepConsts = append(keepConsts, m)
	}
	r.constants = keepConsts
	keepPaths := r.paths[:0]
	for _, p := range r.paths {
		if !match(p) {
			keepPaths = append(keepPaths, p)
		}
	}
	r.paths = keepPaths
	return n
}

// AllMetrics returns every metric. Order never reaches the response: the tree
// keys everything by path and encoding/json sorts map keys.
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

// Reported returns every metric that holds a reading. stats.json carries these and no others.
func (r *Registry) Reported() []Metric {
	all := r.AllMetrics()
	out := all[:0]
	for _, m := range all {
		if m.HasValue() {
			out = append(out, m)
		}
	}
	return out
}

// SetLastSampleTime records when the most recent tick completed.
func (r *Registry) SetLastSampleTime(t time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastSampleTime = &t
}

// LastSampleTime returns the most recent tick time, or nil before any tick.
func (r *Registry) LastSampleTime() *time.Time {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.lastSampleTime
}
