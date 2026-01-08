package metrics

// ValueType represents the type of value a metric holds
type ValueType string

const (
	ValueTypePercent ValueType = "percent"
	ValueTypeBytes   ValueType = "bytes"
	ValueTypeTime    ValueType = "time"
	ValueTypeCount   ValueType = "count"
)

// MetricType distinguishes between constant and variable metrics
type MetricType string

const (
	MetricTypeConstant MetricType = "constant"
	MetricTypeVariable MetricType = "variable"
)

// Range represents [min, max] bounds
type Range [2]float64

// MetricJSON is the JSON output format for each metric
type MetricJSON struct {
	Value         float64   `json:"value"`
	ValueType     ValueType `json:"valueType"`
	RangePossible *Range    `json:"rangePossible"`
	RangeObserved Range     `json:"rangeObserved"`
	Percent       *float64  `json:"percent"`
	History       []float64 `json:"history"`
	Avg           *float64  `json:"avg"`
	Stddev        *float64  `json:"stddev"`
}

// Metric is the interface implemented by both VariableMetric and ConstantMetric
type Metric interface {
	Path() string
	Type() MetricType
	Value() float64
	ValueType() ValueType
	RangePossible() *Range
	ToJSON() MetricJSON
}
