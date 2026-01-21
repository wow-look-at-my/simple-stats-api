package api

import (
	"net/http"
	"strings"

	"stats-api/internal/metrics"
)

// metricJSONSchema is the JSON Schema for a single metric
var metricJSONSchema = map[string]interface{}{
	"type":                 "object",
	"additionalProperties": false,
	"required":             []string{"value", "valueType", "rangePossible", "rangeObserved", "percent", "history", "avg", "stddev"},
	"properties": map[string]interface{}{
		"value":     map[string]interface{}{"type": "number"},
		"valueType": map[string]interface{}{"type": "string", "enum": []string{"percent", "bytes", "time", "count"}},
		"rangePossible": map[string]interface{}{
			"oneOf": []interface{}{
				map[string]interface{}{"type": "null"},
				map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "number"}, "minItems": 2, "maxItems": 2},
			},
		},
		"rangeObserved": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "number"}, "minItems": 2, "maxItems": 2},
		"percent": map[string]interface{}{
			"oneOf": []interface{}{
				map[string]interface{}{"type": "null"},
				map[string]interface{}{"type": "number"},
			},
		},
		"history": map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "number"}},
		"avg": map[string]interface{}{
			"oneOf": []interface{}{
				map[string]interface{}{"type": "null"},
				map[string]interface{}{"type": "number"},
			},
		},
		"stddev": map[string]interface{}{
			"oneOf": []interface{}{
				map[string]interface{}{"type": "null"},
				map[string]interface{}{"type": "number"},
			},
		},
	},
}

// SchemaHandler returns the JSON Schema for /api/v1/stats.json
func SchemaHandler(w http.ResponseWriter, r *http.Request) {
	reg := metrics.Global()
	allMetrics := reg.AllMetrics()
	metricsSchema := buildNestedSchema(allMetrics)

	schema := map[string]interface{}{
		"$schema":              "http://json-schema.org/draft-07/schema#",
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"$schema", "sampling", "metrics"},
		"properties": map[string]interface{}{
			"$schema": map[string]interface{}{"type": "string", "format": "uri"},
			"sampling": map[string]interface{}{
				"type":                 "object",
				"additionalProperties": false,
				"required":             []string{"intervalSeconds", "lastSampleTime", "maxHistorySize"},
				"properties": map[string]interface{}{
					"intervalSeconds": map[string]interface{}{"type": "number"},
					"lastSampleTime": map[string]interface{}{
						"oneOf": []interface{}{
							map[string]interface{}{"type": "null"},
							map[string]interface{}{"type": "string", "format": "date-time"},
						},
					},
					"maxHistorySize": map[string]interface{}{"type": "number"},
				},
			},
			"metrics": map[string]interface{}{
				"type":                 "object",
				"additionalProperties": false,
				"properties":           metricsSchema,
			},
		},
	}

	writeJSON(w, schema)
}

// buildNestedSchema creates the schema structure for all metrics
func buildNestedSchema(allMetrics []metrics.Metric) map[string]interface{} {
	result := make(map[string]interface{})

	for _, m := range allMetrics {
		parts := strings.Split(m.Path(), "/")
		setNestedSchemaValue(result, parts)
	}

	return result
}

// setNestedSchemaValue sets a metric schema at a nested path
func setNestedSchemaValue(root map[string]interface{}, parts []string) {
	if len(parts) == 0 {
		return
	}

	if len(parts) == 1 {
		root[parts[0]] = metricJSONSchema
		return
	}

	key := parts[0]
	nextKey := parts[1]
	isNextIndex := isNumeric(nextKey)

	if isNextIndex {
		// This key holds an array
		if _, ok := root[key]; !ok {
			root[key] = map[string]interface{}{
				"type": "array",
				"items": map[string]interface{}{
					"type":                 "object",
					"additionalProperties": false,
					"properties":           make(map[string]interface{}),
				},
			}
		}
		// Recurse into items.properties
		arr := root[key].(map[string]interface{})
		items := arr["items"].(map[string]interface{})
		props := items["properties"].(map[string]interface{})
		setNestedSchemaValue(props, parts[2:])
	} else {
		// This key holds an object
		if _, ok := root[key]; !ok {
			root[key] = map[string]interface{}{
				"type":                 "object",
				"additionalProperties": false,
				"properties":           make(map[string]interface{}),
			}
		}
		obj := root[key].(map[string]interface{})
		props := obj["properties"].(map[string]interface{})
		setNestedSchemaValue(props, parts[1:])
	}
}
