package api

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"stats-api/internal/metrics"
)

// StatsResponse is the top-level response for /api/v1/stats.json
type StatsResponse struct {
	Schema   string                 `json:"$schema"`
	Sampling SamplingInfo           `json:"sampling"`
	Metrics  map[string]interface{} `json:"metrics"`
}

// SamplingInfo contains metadata about sampling
type SamplingInfo struct {
	IntervalSeconds int     `json:"intervalSeconds"`
	LastSampleTime  *string `json:"lastSampleTime"`
	MaxHistorySize  int     `json:"maxHistorySize"`
}

// HealthHandler returns health status
func HealthHandler(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"status": "ok"})
}

// StatsHandler returns all metrics
func StatsHandler(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "max-age=1")

	host := r.Host
	if host == "" {
		host = "localhost"
	}

	reg := metrics.Global()

	var lastSampleTime *string
	if t := reg.LastSampleTime(); t != nil {
		s := t.Format(time.RFC3339Nano)
		lastSampleTime = &s
	}

	resp := StatsResponse{
		Schema: "http://" + host + "/api/v1/stats.schema.json",
		Sampling: SamplingInfo{
			IntervalSeconds: metrics.IntervalSeconds,
			LastSampleTime:  lastSampleTime,
			MaxHistorySize:  metrics.MaxHistorySize,
		},
		Metrics: buildNestedMetrics(reg.AllMetrics()),
	}

	writeJSON(w, resp)
}

// buildNestedMetrics converts flat paths like "cpu/percent" to nested objects
func buildNestedMetrics(allMetrics []metrics.Metric) map[string]interface{} {
	result := make(map[string]interface{})

	for _, m := range allMetrics {
		parts := strings.Split(m.Path(), "/")
		setNestedValue(result, parts, m.ToJSON())
	}

	return result
}

// setNestedValue sets a value at a nested path, creating arrays or objects as needed
func setNestedValue(root map[string]interface{}, parts []string, value interface{}) {
	if len(parts) == 0 {
		return
	}

	if len(parts) == 1 {
		root[parts[0]] = value
		return
	}

	key := parts[0]
	nextKey := parts[1]
	isNextIndex := isNumeric(nextKey)

	if isNextIndex {
		// Next segment is an array index
		arr, ok := root[key].([]interface{})
		if !ok {
			arr = make([]interface{}, 0)
		}

		idx := parseInt(nextKey)
		// Ensure array is large enough
		for len(arr) <= idx {
			arr = append(arr, make(map[string]interface{}))
		}
		root[key] = arr

		// Recurse into the array element
		if obj, ok := arr[idx].(map[string]interface{}); ok {
			setNestedValue(obj, parts[2:], value)
		}
	} else {
		// Next segment is an object key
		obj, ok := root[key].(map[string]interface{})
		if !ok {
			obj = make(map[string]interface{})
			root[key] = obj
		}
		setNestedValue(obj, parts[1:], value)
	}
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func isNumeric(s string) bool {
	if len(s) == 0 {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func parseInt(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}
