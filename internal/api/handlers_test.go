package api

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func testAPI() (*API, *metrics.Registry) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	return &API{reg: reg}, reg
}

func TestHealthHandler(t *testing.T) {
	a, _ := testAPI()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/health.json", nil)
	w := httptest.NewRecorder()

	a.Health(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))

	var resp map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "ok", resp["status"])
}

func TestStatsHandler(t *testing.T) {
	a, reg := testAPI()
	reg.NewVariable("test/value", metrics.ValueTypeCount, nil).UpdateValue(42)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats.json", nil)
	req.Host = "localhost:3847"
	w := httptest.NewRecorder()

	a.Stats(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "max-age=1", w.Header().Get("Cache-Control"))

	var resp StatsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "http://localhost:3847/api/v1/stats.schema.json", resp.Schema)
	assert.Equal(t, float64(1), resp.Sampling.IntervalSeconds)
	assert.Equal(t, 300, resp.Sampling.MaxHistorySize)
	require.NotNil(t, resp.Metrics)
}

func TestStatsHandlerHonorsForwardedProto(t *testing.T) {
	a, _ := testAPI()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats.json", nil)
	req.Host = "example.com"
	req.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()

	a.Stats(w, req)

	var resp StatsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, "https://example.com/api/v1/stats.schema.json", resp.Schema)
}

func TestBuildNestedMetrics(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	reg.NewConstant("cpu/percent", 50, metrics.ValueTypePercent, nil)
	reg.NewConstant("ram/used", 1024, metrics.ValueTypeBytes, nil)
	reg.NewConstant("ram/total", 2048, metrics.ValueTypeBytes, nil)

	result := buildNestedMetrics(reg.AllMetrics(), -1)

	cpu, ok := result["cpu"].(map[string]interface{})
	require.True(t, ok)
	_, ok = cpu["percent"]
	assert.True(t, ok)

	ram, ok := result["ram"].(map[string]interface{})
	require.True(t, ok)
	_, hasUsed := ram["used"]
	_, hasTotal := ram["total"]
	assert.True(t, hasUsed)
	assert.True(t, hasTotal)
}

func TestBuildNestedMetricsWithArray(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	reg.NewConstant("gpu/0/utilization", 75, metrics.ValueTypePercent, nil)
	reg.NewConstant("gpu/0/vram", 4096, metrics.ValueTypeBytes, nil)
	reg.NewConstant("gpu/1/utilization", 50, metrics.ValueTypePercent, nil)

	result := buildNestedMetrics(reg.AllMetrics(), -1)

	gpu, ok := result["gpu"].([]interface{})
	require.True(t, ok)
	require.Equal(t, 2, len(gpu))

	gpu0, ok := gpu[0].(map[string]interface{})
	require.True(t, ok)
	_, hasUtil := gpu0["utilization"]
	_, hasVram := gpu0["vram"]
	assert.True(t, hasUtil)
	assert.True(t, hasVram)
}

func TestIsNumeric(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want bool
	}{{"0", true}, {"123", true}, {"", false}, {"abc", false}, {"1a", false}, {"1m", false}} {
		assert.Equal(t, tc.want, isNumeric(tc.in), tc.in)
	}
}

func TestWriteJSON(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]int{"a": 1})

	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	var resp map[string]int
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Equal(t, 1, resp["a"])
}

// A NaN or Inf value cannot be marshaled. The failure must surface as an error status.
func TestWriteJSONFailsLoudOnUnencodableValue(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]float64{"broken": math.NaN()})

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	var resp map[string]string
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp), "error body must still be valid JSON")
	assert.NotEmpty(t, resp["error"])
}

func TestWriteJSONSetsContentLength(t *testing.T) {
	w := httptest.NewRecorder()
	writeJSON(w, map[string]int{"a": 1})
	assert.Equal(t, strconv.Itoa(w.Body.Len()), w.Header().Get("Content-Length"))
}

func TestStatsHandlerCategories(t *testing.T) {
	a, reg := testAPI()
	reg.NewVariable("cpu/percent", metrics.ValueTypePercent, nil).UpdateValue(10)
	reg.NewVariable("ram/percent", metrics.ValueTypePercent, nil).UpdateValue(20)
	reg.NewVariable("containers/big/cpu", metrics.ValueTypePercent, nil).UpdateValue(30)

	get := func(query string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.Stats(w, httptest.NewRequest(http.MethodGet, "/api/v1/stats.json"+query, nil))
		return w
	}
	w := get("?categories=cpu,ram,gpu")
	require.Equal(t, http.StatusOK, w.Code)
	var resp StatsResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
	assert.Contains(t, resp.Metrics, "cpu")
	assert.Contains(t, resp.Metrics, "ram")
	assert.NotContains(t, resp.Metrics, "containers", "an unnamed category must be left out")
	assert.NotContains(t, resp.Metrics, "gpu", "a named category the host does not report stays absent")

	assert.Equal(t, http.StatusBadRequest, get("?categories=").Code, "an empty filter is a 400, not an empty document")
	assert.Equal(t, http.StatusBadRequest, get("?categories=,").Code)
}
