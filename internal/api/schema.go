// valueTypeEnum is the list of valid valueType strings, derived from the metrics package so the schema can never drift from the code.

package api

import (
	"net/http"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// valueTypeEnum is the list of valid valueType strings, derived from the
// metrics package so the schema can never drift from the code.
var valueTypeEnum = func() []string {
	out := make([]string, len(metrics.AllValueTypes))
	for i, vt := range metrics.AllValueTypes {
		out[i] = string(vt)
	}
	return out
}()

func nullableNumber() map[string]interface{} {
	return map[string]interface{}{"oneOf": []interface{}{
		map[string]interface{}{"type": "null"},
		map[string]interface{}{"type": "number"},
	}}
}

func numberPair() map[string]interface{} {
	return map[string]interface{}{
		"type": "array", "items": map[string]interface{}{"type": "number"}, "minItems": 2, "maxItems": 2,
	}
}

// metricJSONSchema is the JSON Schema for a single metric object.
var metricJSONSchema = map[string]interface{}{
	"type":                 "object",
	"additionalProperties": false,
	"required":             []string{"value", "valueType", "unit", "rangePossible", "rangeObserved", "percent", "history", "avg", "stddev"},
	"properties": map[string]interface{}{
		"value":       map[string]interface{}{"type": "number"},
		"valueType":   map[string]interface{}{"type": "string", "enum": valueTypeEnum},
		"unit":        map[string]interface{}{"type": "string"},
		"description": map[string]interface{}{"type": "string"},
		"rangePossible": map[string]interface{}{"oneOf": []interface{}{
			map[string]interface{}{"type": "null"},
			numberPair(),
		}},
		"rangeObserved": numberPair(),
		"percent":       nullableNumber(),
		"history":       map[string]interface{}{"type": "array", "items": map[string]interface{}{"type": "number"}},
		"avg":           nullableNumber(),
		"stddev":        nullableNumber(),
	},
}

// Schema returns the JSON Schema describing the current /stats.json shape.
func (a *API) Schema(w http.ResponseWriter, r *http.Request) {
	metricsSchema := buildTree(a.reg.AllMetrics()).renderSchema()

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
					"lastSampleTime": map[string]interface{}{"oneOf": []interface{}{
						map[string]interface{}{"type": "null"},
						map[string]interface{}{"type": "string", "format": "date-time"},
					}},
					"maxHistorySize": map[string]interface{}{"type": "number"},
				},
			},
			"metrics": metricsSchema,
		},
	}
	writeJSON(w, schema)
}
