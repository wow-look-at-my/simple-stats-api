// ValueType describes the kind of quantity a metric holds.

package metrics

// ValueType describes the kind of quantity a metric holds. It drives Unit and the schema enum.
type ValueType string

const (
	ValueTypePercent     ValueType = "percent"
	ValueTypeBytes       ValueType = "bytes"
	ValueTypeBytesPerSec ValueType = "bytes_per_sec"
	ValueTypeSeconds     ValueType = "seconds"
	ValueTypeCelsius     ValueType = "celsius"
	ValueTypeCount       ValueType = "count"
	ValueTypePerSec      ValueType = "per_sec"
)

// AllValueTypes lists every valid value type, used to build the schema enum.
var AllValueTypes = []ValueType{
	ValueTypePercent,
	ValueTypeBytes,
	ValueTypeBytesPerSec,
	ValueTypeSeconds,
	ValueTypeCelsius,
	ValueTypeCount,
	ValueTypePerSec,
}

// Unit returns a short, ASCII-only unit string for the value type.
func (vt ValueType) Unit() string {
	switch vt {
	case ValueTypePercent:
		return "%"
	case ValueTypeBytes:
		return "B"
	case ValueTypeBytesPerSec:
		return "B/s"
	case ValueTypeSeconds:
		return "s"
	case ValueTypeCelsius:
		return "C"
	case ValueTypePerSec:
		return "/s"
	default:
		return ""
	}
}

// MetricType distinguishes between constant and variable metrics.
type MetricType string

const (
	MetricTypeConstant MetricType = "constant"
	MetricTypeVariable MetricType = "variable"
)

// Range represents [min, max] bounds.
type Range [2]float64

// MetricJSON is the JSON output format for each metric.
type MetricJSON struct {
	Value         float64   `json:"value"`
	ValueType     ValueType `json:"valueType"`
	Unit          string    `json:"unit"`
	Description   string    `json:"description,omitempty"`
	RangePossible *Range    `json:"rangePossible"`
	RangeObserved Range     `json:"rangeObserved"`
	Percent       *float64  `json:"percent"`
	History       []float64 `json:"history"`
	Avg           *float64  `json:"avg"`
	Stddev        *float64  `json:"stddev"`
}

// Metric is implemented by both VariableMetric and ConstantMetric.
type Metric interface {
	Path() string
	Type() MetricType
	Value() float64
	ValueType() ValueType
	RangePossible() *Range
	ToJSON() MetricJSON
}

// percentOf maps value onto a percentage of the possible range, or nil without a range.
func percentOf(value float64, rangePossible *Range) *float64 {
	if rangePossible == nil {
		return nil
	}
	span := rangePossible[1] - rangePossible[0]
	if span == 0 {
		return nil
	}
	p := (value - rangePossible[0]) / span * 100
	return &p
}
