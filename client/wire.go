// Package client is both ends of the stats.json contract: the server encodes
// these types, and a reader decodes them with Fetch.
package client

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

// Range represents [min, max] bounds.
type Range [2]float64

// Metric is one metric as stats.json carries it.
type Metric struct {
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

// Sampling is the sampling block of stats.json.
type Sampling struct {
	IntervalSeconds float64 `json:"intervalSeconds"`
	LastSampleTime  *string `json:"lastSampleTime"`
	MaxHistorySize  int     `json:"maxHistorySize"`
}

// Response is the top-level stats.json document. Metrics is the nested tree
// of the flat metric paths; Fetch turns it back into paths.
type Response struct {
	Schema   string                 `json:"$schema"`
	Sampling Sampling               `json:"sampling"`
	Metrics  map[string]interface{} `json:"metrics"`
}
