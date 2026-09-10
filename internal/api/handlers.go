package api

import (
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"time"

	"stats-api/internal/metrics"
)

// StatsResponse is the top-level response for /api/v1/stats.json.
type StatsResponse struct {
	Schema   string                 `json:"$schema"`
	Sampling SamplingInfo           `json:"sampling"`
	Metrics  map[string]interface{} `json:"metrics"`
}

// SamplingInfo contains metadata about sampling.
type SamplingInfo struct {
	IntervalSeconds float64 `json:"intervalSeconds"`
	LastSampleTime  *string `json:"lastSampleTime"`
	MaxHistorySize  int     `json:"maxHistorySize"`
}

// Health returns a static health status.
func (a *API) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]string{"status": "ok"})
}

// Stats returns all metrics with sampling metadata. The optional `history`
// query parameter caps every metric's history array, so a poller can skip the window it already holds.
func (a *API) Stats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "max-age=1")
	cfg := a.reg.Config()

	historyCap := -1
	if raw := r.URL.Query().Get("history"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			http.Error(w, "history must be a non-negative integer", http.StatusBadRequest)
			return
		}
		historyCap = n
	}

	var lastSampleTime *string
	if t := a.reg.LastSampleTime(); t != nil {
		s := t.Format(time.RFC3339Nano)
		lastSampleTime = &s
	}

	resp := StatsResponse{
		Schema: schemaURL(r),
		Sampling: SamplingInfo{
			IntervalSeconds: cfg.Interval.Seconds(),
			LastSampleTime:  lastSampleTime,
			MaxHistorySize:  cfg.HistorySize,
		},
		Metrics: buildNestedMetrics(a.reg.AllMetrics(), historyCap),
	}
	writeJSON(w, resp)
}

// buildNestedMetrics nests flat paths like "cpu/percent". A negative historyCap keeps every sample.
func buildNestedMetrics(all []metrics.Metric, historyCap int) map[string]interface{} {
	return buildTree(all).renderData(historyCap).(map[string]interface{})
}

// schemaURL builds an absolute schema URL. It honors a forwarding proxy's scheme.
func schemaURL(r *http.Request) string {
	scheme := "http"
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = proto
	} else if r.TLS != nil {
		scheme = "https"
	}
	host := r.Host
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + "/api/v1/stats.schema.json"
}

// writeJSON marshals before it touches the response. A stream encoder would
// commit a success status and then truncate the body on a NaN or Inf value.
func writeJSON(w http.ResponseWriter, v interface{}) {
	body, err := json.Marshal(v)
	if err != nil {
		log.Printf("JSON encoding failed: %v", err)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error":"response encoding failed"}`))
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	// A write failure means the client went away. The status is already committed.
	_, _ = w.Write(body)
}
