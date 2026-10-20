package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func TestSchemaHandler(t *testing.T) {
	a, reg := testAPI()
	reg.NewConstant("cpu/percent", 50, metrics.ValueTypePercent, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats.schema.json", nil)
	w := httptest.NewRecorder()
	a.Schema(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	var schema map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &schema))
	assert.Equal(t, "http://json-schema.org/draft-07/schema#", schema["$schema"])
	assert.Equal(t, "object", schema["type"])
}

func TestRenderSchemaNested(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	reg.NewConstant("cpu/percent", 50, metrics.ValueTypePercent, nil)
	reg.NewConstant("disk/io/read_rate", 0, metrics.ValueTypeBytesPerSec, nil)

	result := buildTree(reg.AllMetrics()).renderSchema()
	props := result["properties"].(map[string]interface{})

	cpu := props["cpu"].(map[string]interface{})
	assert.Equal(t, "object", cpu["type"])
	cpuProps := cpu["properties"].(map[string]interface{})
	_, ok := cpuProps["percent"]
	assert.True(t, ok)

	// disk.properties.io.properties.read_rate
	disk := props["disk"].(map[string]interface{})
	io := disk["properties"].(map[string]interface{})["io"].(map[string]interface{})
	ioProps := io["properties"].(map[string]interface{})
	_, ok = ioProps["read_rate"]
	assert.True(t, ok)
}

func TestRenderSchemaArray(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	reg.NewConstant("gpu/0/utilization", 75, metrics.ValueTypePercent, nil)

	result := buildTree(reg.AllMetrics()).renderSchema()
	gpu := result["properties"].(map[string]interface{})["gpu"].(map[string]interface{})
	assert.Equal(t, "array", gpu["type"])

	items := gpu["items"].(map[string]interface{})
	itemProps := items["properties"].(map[string]interface{})
	_, ok := itemProps["utilization"]
	assert.True(t, ok)
}

func TestMetricSchemaIncludesUnit(t *testing.T) {
	props := metricJSONSchema["properties"].(map[string]interface{})
	_, hasUnit := props["unit"]
	_, hasDesc := props["description"]
	assert.True(t, hasUnit)
	assert.True(t, hasDesc)
}
