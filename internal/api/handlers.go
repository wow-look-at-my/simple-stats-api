package api

import (
	"encoding/json"
	"net/http"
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

// Stats returns all metrics with sampling metadata.
func (a *API) Stats(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "max-age=1")
	cfg := a.reg.Config()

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
		Metrics: buildNestedMetrics(a.reg.AllMetrics()),
	}
	writeJSON(w, resp)
}

// buildNestedMetrics converts flat paths like "cpu/percent" into nested objects.
func buildNestedMetrics(all []metrics.Metric) map[string]interface{} {
	return buildTree(all).renderData().(map[string]interface{})
}

// schemaURL builds an absolute URL to the schema endpoint, honoring a
// forwarding proxy's scheme so the link is correct behind TLS.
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

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	// A write failure here means the client went away; the status/headers are
	// already committed, so there's nothing actionable to do.
	_ = json.NewEncoder(w).Encode(v)
}
