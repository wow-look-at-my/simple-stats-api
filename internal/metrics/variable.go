package metrics

import "sync"

// VariableMetric is a metric that changes over time
type VariableMetric struct {
	path          string
	valueType     ValueType
	rangePossible *Range

	mu      sync.RWMutex
	value   float64
	history *ValueHistory
}

// NewVariableMetric creates a new VariableMetric
func NewVariableMetric(path string, vt ValueType, rangePossible *Range) *VariableMetric {
	return &VariableMetric{
		path:          path,
		valueType:     vt,
		rangePossible: rangePossible,
		history:       NewValueHistory(),
	}
}

func (m *VariableMetric) Path() string          { return m.path }
func (m *VariableMetric) Type() MetricType      { return MetricTypeVariable }
func (m *VariableMetric) ValueType() ValueType  { return m.valueType }
func (m *VariableMetric) RangePossible() *Range { return m.rangePossible }

func (m *VariableMetric) Value() float64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.value
}

// UpdateValue sets the current value and adds it to history
func (m *VariableMetric) UpdateValue(v float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.value = v
	m.history.Sample(v)
}

func (m *VariableMetric) ToJSON() MetricJSON {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var percent *float64
	if m.rangePossible != nil {
		p := (m.value - m.rangePossible[0]) / (m.rangePossible[1] - m.rangePossible[0]) * 100
		percent = &p
	}

	observedMin := m.history.ObservedMin()
	observedMax := m.history.ObservedMax()
	rangeObserved := Range{m.value, m.value}
	if observedMin != nil {
		rangeObserved[0] = *observedMin
	}
	if observedMax != nil {
		rangeObserved[1] = *observedMax
	}

	return MetricJSON{
		Value:         m.value,
		ValueType:     m.valueType,
		RangePossible: m.rangePossible,
		RangeObserved: rangeObserved,
		Percent:       percent,
		History:       m.history.History(),
		Avg:           m.history.Avg(),
		Stddev:        m.history.Stddev(),
	}
}
