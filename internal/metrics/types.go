// The registry metric interface. Its wire types alias the client package.

package metrics

import "github.com/wow-look-at-my/simple-stats-api/client"

// The wire types live in the client package, so the server and its readers share one definition.
type (
	ValueType  = client.ValueType
	Range      = client.Range
	MetricJSON = client.Metric
)

const (
	ValueTypePercent     = client.ValueTypePercent
	ValueTypeBytes       = client.ValueTypeBytes
	ValueTypeBytesPerSec = client.ValueTypeBytesPerSec
	ValueTypeSeconds     = client.ValueTypeSeconds
	ValueTypeCelsius     = client.ValueTypeCelsius
	ValueTypeCount       = client.ValueTypeCount
	ValueTypePerSec      = client.ValueTypePerSec
)

// AllValueTypes lists every valid value type, used to build the schema enum.
var AllValueTypes = client.AllValueTypes

// MetricType distinguishes between constant and variable metrics.
type MetricType string

const (
	MetricTypeConstant MetricType = "constant"
	MetricTypeVariable MetricType = "variable"
)

// Metric is implemented by both VariableMetric and ConstantMetric.
type Metric interface {
	Path() string
	Type() MetricType
	Value() float64
	ValueType() ValueType
	RangePossible() *Range
	ToJSON() MetricJSON
	// HasValue is false until the metric holds a reading. A metric without one is unknown, not zero.
	HasValue() bool
}

// Render is the wire form of m. A negative historyCap keeps every sample;
// otherwise the history keeps at most historyCap newest entries.
func Render(m Metric, historyCap int) MetricJSON {
	j := m.ToJSON()
	if historyCap >= 0 && len(j.History) > historyCap {
		j.History = j.History[:historyCap]
	}
	return j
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
