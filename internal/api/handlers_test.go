package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"stats-api/internal/metrics"
	"github.com/wow-look-at-my/testify/assert"
	"github.com/wow-look-at-my/testify/require"
)

func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()

	HealthHandler(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	ct := w.Header().Get("Content-Type")
	assert.Equal(t, "application/json", ct)

	var resp map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

	assert.Equal(t, "ok", resp["status"])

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

	assert.Equal(t, http.StatusOK, w.Code)

	cc := w.Header().Get("Cache-Control")
	assert.Equal(t, "max-age=1", cc)

	var resp StatsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

	assert.Equal(t, "http://localhost:3847/api/v1/stats.schema.json", resp.Schema)

	assert.Equal(t, 1, resp.Sampling.IntervalSeconds)

	assert.Equal(t, 300, resp.Sampling.MaxHistorySize)

	require.NotNil(t, resp.Metrics)

}

func TestBuildNestedMetrics(t *testing.T) {
	m1 := metrics.NewConstantMetric("cpu/percent", 50, metrics.ValueTypePercent, nil)
	m2 := metrics.NewConstantMetric("ram/used", 1024, metrics.ValueTypeBytes, nil)
	m3 := metrics.NewConstantMetric("ram/total", 2048, metrics.ValueTypeBytes, nil)

	result := buildNestedMetrics([]metrics.Metric{m1, m2, m3})

	// cpu should be an object with percent key
	cpu, ok := result["cpu"].(map[string]interface{})
	require.True(t, ok)

	_, ok = cpu["percent"]
	assert.True(t, ok)

	// ram should have used and total
	ram, ok := result["ram"].(map[string]interface{})
	require.True(t, ok)

	_, ok = ram["used"]
	assert.True(t, ok)

	_, ok = ram["total"]
	assert.True(t, ok)

}

func TestBuildNestedMetricsWithArray(t *testing.T) {
	m1 := metrics.NewConstantMetric("gpu/0/utilization", 75, metrics.ValueTypePercent, nil)
	m2 := metrics.NewConstantMetric("gpu/0/vram", 4096, metrics.ValueTypeBytes, nil)
	m3 := metrics.NewConstantMetric("gpu/1/utilization", 50, metrics.ValueTypePercent, nil)

	result := buildNestedMetrics([]metrics.Metric{m1, m2, m3})

	gpu, ok := result["gpu"].([]interface{})
	require.True(t, ok)

	require.Equal(t, 2, len(gpu))

	gpu0, ok := gpu[0].(map[string]interface{})
	require.True(t, ok)

	_, ok = gpu0["utilization"]
	assert.True(t, ok)

	_, ok = gpu0["vram"]
	assert.True(t, ok)

}

func TestSetNestedValueEmptyParts(t *testing.T) {
	root := make(map[string]interface{})
	setNestedValue(root, []string{}, "val")
	assert.Equal(t, 0, len(root))

}

func TestIsNumeric(t *testing.T) {
	tests := []struct {
		input	string
		want	bool
	}{
		{"0", true},
		{"123", true},
		{"", false},
		{"abc", false},
		{"1a", false},
	}
	for _, tc := range tests {
		got := isNumeric(tc.input)
		assert.Equal(t, tc.want, got)

	}
}

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]int{"a": 1})

	ct := w.Header().Get("Content-Type")
	assert.Equal(t, "application/json", ct)

	var resp map[string]int
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))

	assert.Equal(t, 1, resp["a"])

}
