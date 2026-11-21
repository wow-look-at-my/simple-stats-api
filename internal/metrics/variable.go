// VariableMetric changes over time.

package metrics

import "sync"

// VariableMetric changes over time. Safe for concurrent use: every read locks and mutates nothing.
type VariableMetric struct {
	path          string
	valueType     ValueType
	description   string
	rangePossible *Range

	mu      sync.RWMutex
	value   float64
	history *ValueHistory
}

func newVariableMetric(path string, vt ValueType, rangePossible *Range, historySize int) *VariableMetric {
	return &VariableMetric{
		path:          path,
		valueType:     vt,
		rangePossible: rangePossible,
		history:       NewValueHistory(historySize),
	}
}

// WithDescription attaches a human-readable description and returns the metric
// for fluent registration.
func (m *VariableMetric) WithDescription(d string) *VariableMetric {
	m.description = d
	return m
}

func (m *VariableMetric) Path() string          { return m.path }
func (m *VariableMetric) Type() MetricType      { return MetricTypeVariable }
func (m *VariableMetric) ValueType() ValueType  { return m.valueType }
func (m *VariableMetric) Description() string   { return m.description }
func (m *VariableMetric) RangePossible() *Range { return m.rangePossible }

func (m *VariableMetric) Value() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.value
}

// HasValue is true once UpdateValue has run.
func (m *VariableMetric) HasValue() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.history.Len() > 0
}

// UpdateValue sets the current value and records it in history.
func (m *VariableMetric) UpdateValue(v float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.value = v
	m.history.Sample(v)
}

// RecentSum returns the sum of up to the k most recent samples.
func (m *VariableMetric) RecentSum(k int) float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.history.RecentSum(k)
}

func (m *VariableMetric) ToJSON() MetricJSON {
	m.mu.RLock()
	defer m.mu.RUnlock()

	avg, stddev, min, max, ok := m.history.Stats()
	rangeObserved := Range{m.value, m.value}
	var avgPtr, stddevPtr *float64
	if ok {
		rangeObserved = Range{min, max}
		avgPtr, stddevPtr = &avg, &stddev
	}

	return MetricJSON{
		Value:         m.value,
		ValueType:     m.valueType,
		Unit:          m.valueType.Unit(),
		Description:   m.description,
		RangePossible: m.rangePossible,
		RangeObserved: rangeObserved,
		Percent:       percentOf(m.value, m.rangePossible),
		History:       m.history.History(),
		Avg:           avgPtr,
		Stddev:        stddevPtr,
	}
}
