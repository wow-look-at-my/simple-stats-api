package metrics

// ConstantMetric is a metric that never changes
type ConstantMetric struct {
	path          string
	value         float64
	valueType     ValueType
	rangePossible *Range
}

// NewConstantMetric creates a new ConstantMetric
func NewConstantMetric(path string, value float64, vt ValueType, rangePossible *Range) *ConstantMetric {
	return &ConstantMetric{
		path:          path,
		value:         value,
		valueType:     vt,
		rangePossible: rangePossible,
	}
}

func (m *ConstantMetric) Path() string          { return m.path }
func (m *ConstantMetric) Type() MetricType      { return MetricTypeConstant }
func (m *ConstantMetric) Value() float64        { return m.value }
func (m *ConstantMetric) ValueType() ValueType  { return m.valueType }
func (m *ConstantMetric) RangePossible() *Range { return m.rangePossible }

func (m *ConstantMetric) ToJSON() MetricJSON {
	var percent *float64
	if m.rangePossible != nil {
		p := (m.value - m.rangePossible[0]) / (m.rangePossible[1] - m.rangePossible[0]) * 100
		percent = &p
	}

	avg := m.value
	stddev := 0.0

	return MetricJSON{
		Value:         m.value,
		ValueType:     m.valueType,
		RangePossible: m.rangePossible,
		RangeObserved: Range{m.value, m.value},
		Percent:       percent,
		History:       []float64{},
		Avg:           &avg,
		Stddev:        &stddev,
	}
}
