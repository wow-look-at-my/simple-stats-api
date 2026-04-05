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

func TestSchemaHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats.schema.json", nil)
	w := httptest.NewRecorder()

	SchemaHandler(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	var schema map[string]interface{}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &schema))

	assert.Equal(t, "http://json-schema.org/draft-07/schema#", schema["$schema"])

	assert.Equal(t, "object", schema["type"])

}

func TestBuildNestedSchema(t *testing.T) {
	m1 := metrics.NewConstantMetric("cpu/percent", 50, metrics.ValueTypePercent, nil)
	m2 := metrics.NewConstantMetric("disk/io/read_rate", 0, metrics.ValueTypeBytes, nil)

	result := buildNestedSchema([]metrics.Metric{m1, m2})

	// cpu should be an object schema with percent property
	cpu, ok := result["cpu"].(map[string]interface{})
	require.True(t, ok)

	assert.Equal(t, "object", cpu["type"])

	props, ok := cpu["properties"].(map[string]interface{})
	require.True(t, ok)

	_, ok = props["percent"]
	assert.True(t, ok)

	// disk should be nested: disk.properties.io.properties.read_rate
	disk, ok := result["disk"].(map[string]interface{})
	require.True(t, ok)

	diskProps := disk["properties"].(map[string]interface{})
	io, ok := diskProps["io"].(map[string]interface{})
	require.True(t, ok)

	ioProps := io["properties"].(map[string]interface{})
	_, ok = ioProps["read_rate"]
	assert.True(t, ok)

}

func TestBuildNestedSchemaWithArray(t *testing.T) {
	m := metrics.NewConstantMetric("gpu/0/utilization", 75, metrics.ValueTypePercent, nil)
	result := buildNestedSchema([]metrics.Metric{m})

	gpu, ok := result["gpu"].(map[string]interface{})
	require.True(t, ok)

	assert.Equal(t, "array", gpu["type"])

	items, ok := gpu["items"].(map[string]interface{})
	require.True(t, ok)

	itemProps, ok := items["properties"].(map[string]interface{})
	require.True(t, ok)

	_, ok = itemProps["utilization"]
	assert.True(t, ok)

}
