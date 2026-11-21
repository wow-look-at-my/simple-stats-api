// ConstantMetric is a metric whose value never changes (e.g. total RAM).

package metrics

// ConstantMetric is a metric whose value never changes (e.g. total RAM).
type ConstantMetric struct {
	path          string
	value         float64
	valueType     ValueType
	description   string
	rangePossible *Range
}

func newConstantMetric(path string, value float64, vt ValueType, rangePossible *Range) *ConstantMetric {
	return &ConstantMetric{
		path:          path,
		value:         value,
		valueType:     vt,
		rangePossible: rangePossible,
	}
}

// WithDescription attaches a human-readable description and returns the metric
// for fluent registration.
func (m *ConstantMetric) WithDescription(d string) *ConstantMetric {
	m.description = d
	return m
}

func (m *ConstantMetric) Path() string          { return m.path }
func (m *ConstantMetric) Type() MetricType      { return MetricTypeConstant }
func (m *ConstantMetric) Value() float64        { return m.value }
func (m *ConstantMetric) ValueType() ValueType  { return m.valueType }
func (m *ConstantMetric) Description() string   { return m.description }
func (m *ConstantMetric) RangePossible() *Range { return m.rangePossible }
func (m *ConstantMetric) HasValue() bool        { return true }

func (m *ConstantMetric) ToJSON() MetricJSON {
	avg := m.value
	stddev := 0.0
	return MetricJSON{
		Value:         m.value,
		ValueType:     m.valueType,
		Unit:          m.valueType.Unit(),
		Description:   m.description,
		RangePossible: m.rangePossible,
		RangeObserved: Range{m.value, m.value},
		Percent:       percentOf(m.value, m.rangePossible),
		History:       []float64{},
		Avg:           &avg,
		Stddev:        &stddev,
	}
}
