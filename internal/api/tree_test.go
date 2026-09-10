package api

import (
	"encoding/json"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"stats-api/internal/metrics"
)

// A path whose last segment is numeric makes the array element the metric
// itself. Before this was handled, building the tree indexed past the end of
// the segment list and panicked, taking down every /stats.json request.
func TestTreeNumericLastSegment(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	reg.NewConstant("fans/0", 1200, metrics.ValueTypeCount, nil)
	reg.NewConstant("fans/1", 900, metrics.ValueTypeCount, nil)

	data := buildNestedMetrics(reg.AllMetrics(), -1)
	arr, ok := data["fans"].([]interface{})
	require.True(t, ok, "fans should render as an array")
	require.Equal(t, 2, len(arr))
	assert.Equal(t, float64(1200), arr[0].(metrics.MetricJSON).Value)

	schema := buildTree(reg.AllMetrics()).renderSchema()
	fans := schema["properties"].(map[string]interface{})["fans"].(map[string]interface{})
	assert.Equal(t, "array", fans["type"])
	items := fans["items"].(map[string]interface{})
	assert.Equal(t, "object", items["type"])
	_, hasValue := items["properties"].(map[string]interface{})["value"]
	assert.True(t, hasValue, "array-of-metric items should use the metric schema")
}

// The rendered response must validate against the schema rendered from the same
// tree: both come from renderData/renderSchema, and the schema closes objects
// with additionalProperties:false, so any divergence is a client-visible break.
func TestDataMatchesGeneratedSchema(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	reg.NewVariable("cpu/percent", metrics.ValueTypePercent, &metrics.Range{0, 400}).UpdateValue(12.5)
	reg.NewVariable("cpu/cores/0/percent", metrics.ValueTypePercent, &metrics.Range{0, 100}).UpdateValue(3)
	reg.NewVariable("cpu/cores/1/percent", metrics.ValueTypePercent, &metrics.Range{0, 100}).UpdateValue(4)
	reg.NewVariable("disk/io/read_rate", metrics.ValueTypeBytesPerSec, nil).UpdateValue(1024)
	reg.NewConstant("ram/total", 8<<30, metrics.ValueTypeBytes, nil).WithDescription("Total physical memory")
	reg.NewConstant("gpu/0/vram", 4<<30, metrics.ValueTypeBytes, &metrics.Range{0, 8 << 30})

	tree := buildTree(reg.AllMetrics())
	checkAgainstSchema(t, roundTrip(t, tree.renderData(-1)), roundTrip(t, tree.renderSchema()).(map[string]interface{}), "metrics")
}

// roundTrip marshals and unmarshals so data and schema are both plain JSON
// values, comparable without caring which Go type produced them.
func roundTrip(t *testing.T, v interface{}) interface{} {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	var out interface{}
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func checkAgainstSchema(t *testing.T, data interface{}, schema map[string]interface{}, path string) {
	t.Helper()
	switch schema["type"] {
	case "object":
		obj, ok := data.(map[string]interface{})
		require.True(t, ok, "%s: schema says object, data is %T", path, data)

		props, _ := schema["properties"].(map[string]interface{})
		if req, ok := schema["required"].([]interface{}); ok {
			for _, name := range req {
				_, present := obj[name.(string)]
				assert.True(t, present, "%s: schema requires %q but the response omits it", path, name)
			}
		}
		for key, value := range obj {
			sub, ok := props[key].(map[string]interface{})
			require.True(t, ok, "%s: response has %q but the schema does not (additionalProperties is false)", path, key)
			checkAgainstSchema(t, value, sub, path+"/"+key)
		}
	case "array":
		arr, ok := data.([]interface{})
		require.True(t, ok, "%s: schema says array, data is %T", path, data)
		items, ok := schema["items"].(map[string]interface{})
		require.True(t, ok, "%s: array schema has no items", path)
		for i, item := range arr {
			checkAgainstSchema(t, item, items, path+"/"+strconv.Itoa(i))
		}
	}
}
