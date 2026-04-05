package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"stats-api/internal/metrics"
)

func TestSchemaHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/stats.schema.json", nil)
	w := httptest.NewRecorder()

	SchemaHandler(w, req)

	if w.Code != http.StatusOK {
		t.Errorf("expected 200, got %d", w.Code)
	}

	var schema map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &schema); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if schema["$schema"] != "http://json-schema.org/draft-07/schema#" {
		t.Errorf("unexpected $schema: %v", schema["$schema"])
	}
	if schema["type"] != "object" {
		t.Errorf("expected type object, got %v", schema["type"])
	}
}

func TestBuildNestedSchema(t *testing.T) {
	m1 := metrics.NewConstantMetric("cpu/percent", 50, metrics.ValueTypePercent, nil)
	m2 := metrics.NewConstantMetric("disk/io/read_rate", 0, metrics.ValueTypeBytes, nil)

	result := buildNestedSchema([]metrics.Metric{m1, m2})

	// cpu should be an object schema with percent property
	cpu, ok := result["cpu"].(map[string]interface{})
	if !ok {
		t.Fatal("expected cpu to be a schema object")
	}
	if cpu["type"] != "object" {
		t.Errorf("expected cpu type object, got %v", cpu["type"])
	}
	props, ok := cpu["properties"].(map[string]interface{})
	if !ok {
		t.Fatal("expected cpu.properties to be a map")
	}
	if _, ok := props["percent"]; !ok {
		t.Error("expected cpu.properties.percent")
	}

	// disk should be nested: disk.properties.io.properties.read_rate
	disk, ok := result["disk"].(map[string]interface{})
	if !ok {
		t.Fatal("expected disk schema")
	}
	diskProps := disk["properties"].(map[string]interface{})
	io, ok := diskProps["io"].(map[string]interface{})
	if !ok {
		t.Fatal("expected disk.io schema")
	}
	ioProps := io["properties"].(map[string]interface{})
	if _, ok := ioProps["read_rate"]; !ok {
		t.Error("expected disk.io.read_rate")
	}
}

func TestBuildNestedSchemaWithArray(t *testing.T) {
	m := metrics.NewConstantMetric("gpu/0/utilization", 75, metrics.ValueTypePercent, nil)
	result := buildNestedSchema([]metrics.Metric{m})

	gpu, ok := result["gpu"].(map[string]interface{})
	if !ok {
		t.Fatal("expected gpu schema")
	}
	if gpu["type"] != "array" {
		t.Errorf("expected gpu type array, got %v", gpu["type"])
	}
	items, ok := gpu["items"].(map[string]interface{})
	if !ok {
		t.Fatal("expected gpu.items")
	}
	itemProps, ok := items["properties"].(map[string]interface{})
	if !ok {
		t.Fatal("expected gpu.items.properties")
	}
	if _, ok := itemProps["utilization"]; !ok {
		t.Error("expected gpu.items.properties.utilization")
	}
}
