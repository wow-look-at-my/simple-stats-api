package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"stats-api/internal/metrics"
)

func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()

	HealthHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("expected application/json, got %s", ct)
	}

	var resp map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp["status"] != "ok" {
		t.Errorf("expected status ok, got %s", resp["status"])
	}
}

func TestStatsHandler(t *testing.T) {
	// Register a metric for the test
	m := metrics.NewVariableMetric("test/value", metrics.ValueTypeCount, nil)
	metrics.Global().RegisterVariable(m)
	m.UpdateValue(42)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats.json", nil)
	req.Host = "localhost:3847"
	w := httptest.NewRecorder()

	StatsHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}
	if cc := w.Header().Get("Cache-Control"); cc != "max-age=1" {
		t.Errorf("expected Cache-Control max-age=1, got %s", cc)
	}

	var resp StatsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp.Schema != "http://localhost:3847/api/v1/stats.schema.json" {
		t.Errorf("unexpected schema: %s", resp.Schema)
	}
	if resp.Sampling.IntervalSeconds != 1 {
		t.Errorf("expected intervalSeconds 1, got %d", resp.Sampling.IntervalSeconds)
	}
	if resp.Sampling.MaxHistorySize != 300 {
		t.Errorf("expected maxHistorySize 300, got %d", resp.Sampling.MaxHistorySize)
	}
	if resp.Metrics == nil {
		t.Fatal("expected non-nil metrics")
	}
}

func TestBuildNestedMetrics(t *testing.T) {
	m1 := metrics.NewConstantMetric("cpu/percent", 50, metrics.ValueTypePercent, nil)
	m2 := metrics.NewConstantMetric("ram/used", 1024, metrics.ValueTypeBytes, nil)
	m3 := metrics.NewConstantMetric("ram/total", 2048, metrics.ValueTypeBytes, nil)

	result := buildNestedMetrics([]metrics.Metric{m1, m2, m3})

	// cpu should be an object with percent key
	cpu, ok := result["cpu"].(map[string]interface{})
	if !ok {
		t.Fatal("expected cpu to be a map")
	}
	if _, ok := cpu["percent"]; !ok {
		t.Error("expected cpu.percent to exist")
	}

	// ram should have used and total
	ram, ok := result["ram"].(map[string]interface{})
	if !ok {
		t.Fatal("expected ram to be a map")
	}
	if _, ok := ram["used"]; !ok {
		t.Error("expected ram.used to exist")
	}
	if _, ok := ram["total"]; !ok {
		t.Error("expected ram.total to exist")
	}
}

func TestBuildNestedMetricsWithArray(t *testing.T) {
	m1 := metrics.NewConstantMetric("gpu/0/utilization", 75, metrics.ValueTypePercent, nil)
	m2 := metrics.NewConstantMetric("gpu/0/vram", 4096, metrics.ValueTypeBytes, nil)
	m3 := metrics.NewConstantMetric("gpu/1/utilization", 50, metrics.ValueTypePercent, nil)

	result := buildNestedMetrics([]metrics.Metric{m1, m2, m3})

	gpu, ok := result["gpu"].([]interface{})
	if !ok {
		t.Fatal("expected gpu to be an array")
	}
	if len(gpu) != 2 {
		t.Fatalf("expected 2 GPU entries, got %d", len(gpu))
	}

	gpu0, ok := gpu[0].(map[string]interface{})
	if !ok {
		t.Fatal("expected gpu[0] to be a map")
	}
	if _, ok := gpu0["utilization"]; !ok {
		t.Error("expected gpu[0].utilization")
	}
	if _, ok := gpu0["vram"]; !ok {
		t.Error("expected gpu[0].vram")
	}
}

func TestSetNestedValueEmptyParts(t *testing.T) {
	root := make(map[string]interface{})
	setNestedValue(root, []string{}, "val")
	if len(root) != 0 {
		t.Error("expected empty map for empty parts")
	}
}

func TestIsNumeric(t *testing.T) {
	tests := []struct {
		input string
		want  bool
	}{
		{"0", true},
		{"123", true},
		{"", false},
		{"abc", false},
		{"1a", false},
	}
	for _, tc := range tests {
		if got := isNumeric(tc.input); got != tc.want {
			t.Errorf("isNumeric(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]int{"a": 1})

	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("expected application/json, got %s", ct)
	}

	var resp map[string]int
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if resp["a"] != 1 {
		t.Errorf("expected a=1, got %d", resp["a"])
	}
}
