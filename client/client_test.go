package client_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/api"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// serve runs the real handler, so the test proves the two ends agree.
func serve(t *testing.T, reg *metrics.Registry) *client.Client {
	t.Helper()
	srv := httptest.NewServer(api.NewRouter(reg))
	t.Cleanup(srv.Close)
	return client.New(srv.URL+"/", nil)
}

func TestFetchReadsWhatTheServerEncodes(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	reg.NewVariable(client.CPUPercent, metrics.ValueTypePercent, &metrics.Range{0, 400}).UpdateValue(150)
	reg.NewConstant(client.CPUCount, 4, metrics.ValueTypeCount, nil)
	reg.NewVariable(client.CPUCorePercent(1), metrics.ValueTypePercent, &metrics.Range{0, 100}).UpdateValue(70)
	reg.NewVariable(client.GPUMetric(0, "vram"), metrics.ValueTypeBytes, nil).UpdateValue(9)
	web := client.Container("web")
	reg.NewVariable(web.CPUPercent, metrics.ValueTypePercent, nil).UpdateValue(12)
	reg.NewVariable(web.RAMUsed, metrics.ValueTypeBytes, nil).UpdateValue(512)
	reg.NewVariable(client.Container("db").DiskUsed, metrics.ValueTypeBytes, nil).UpdateValue(3)
	reg.NewVariable(client.VolumeUsed("data"), metrics.ValueTypeBytes, nil).UpdateValue(2048)
	at := time.Date(2026, 10, 26, 3, 0, 0, 0, time.UTC)
	reg.SetLastSampleTime(at)

	snap, err := serve(t, reg).Fetch(context.Background(), client.Options{})
	require.NoError(t, err)

	v, ok := snap.Value(client.CPUPercent)
	assert.True(t, ok)
	assert.Equal(t, 150.0, v)
	assert.Equal(t, client.ValueTypePercent, snap.Metrics[client.CPUPercent].ValueType)
	assert.Equal(t, 70.0, *snap.ValuePtr(client.CPUCorePercent(1)), "an array element is a path segment again")
	assert.Equal(t, 9.0, *snap.ValuePtr(client.GPUMetric(0, "vram")))
	assert.Equal(t, 512.0, *snap.ValuePtr(web.RAMUsed))
	assert.Equal(t, 2048.0, *snap.ValuePtr(client.VolumeUsed("data")))
	assert.Nil(t, snap.ValuePtr(client.RAMUsed), "a metric the server does not report is absent, not zero")
	assert.Equal(t, []string{"db", "web"}, snap.Names(client.ContainersPrefix))
	assert.Equal(t, []string{"data"}, snap.Names(client.VolumesPrefix))
	last, ok := snap.LastSample()
	assert.True(t, ok)
	assert.True(t, at.Equal(last))
	assert.Equal(t, 1.0, snap.Sampling.IntervalSeconds)
	assert.Empty(t, snap.Metrics[client.CPUPercent].History, "the default read keeps no history")
}

func TestFetchHonorsTheOptions(t *testing.T) {
	reg := metrics.NewRegistry(metrics.DefaultConfig())
	cpu := reg.NewVariable(client.CPUPercent, metrics.ValueTypePercent, nil)
	cpu.UpdateValue(1)
	cpu.UpdateValue(2)
	reg.NewVariable(client.RAMUsed, metrics.ValueTypeBytes, nil).UpdateValue(5)
	c := serve(t, reg)

	snap, err := c.Fetch(context.Background(), client.Options{History: -1, Categories: []string{"cpu"}})
	require.NoError(t, err)
	assert.Equal(t, []float64{1}, snap.Metrics[client.CPUPercent].History)
	assert.Nil(t, snap.ValuePtr(client.RAMUsed), "the category filter left ram out")
	_, ok := snap.LastSample()
	assert.False(t, ok, "no tick has run")
}

func TestFetchFailures(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"status":   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"json":     func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("not json")) },
		"scalar":   func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"metrics":{"cpu":5}}`)) },
		"badleaf":  func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"metrics":{"cpu":{"valueType":"x","value":"high"}}}`)) },
		"badarray": func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"metrics":{"gpu":[5]}}`)) },
	} {
		srv := httptest.NewServer(h)
		_, err := client.New(srv.URL, nil).Fetch(context.Background(), client.Options{})
		assert.Error(t, err, name)
		srv.Close()
	}
	_, err := client.New("http://127.0.0.1:1", nil).Fetch(context.Background(), client.Options{})
	assert.ErrorContains(t, err, "unreachable")
	_, err = client.New("http://bad host", nil).Fetch(context.Background(), client.Options{})
	assert.Error(t, err)
}

func TestFetchSkipsANullArrayElement(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"metrics":{"gpu":[null,{"vram":{"value":1,"valueType":"bytes"}}]}}`))
	}))
	defer srv.Close()
	snap, err := client.New(srv.URL, nil).Fetch(context.Background(), client.Options{})
	require.NoError(t, err)
	assert.Equal(t, 1.0, *snap.ValuePtr(client.GPUMetric(1, "vram")))
	assert.Len(t, snap.Metrics, 1)
}

func TestUnitsAndPaths(t *testing.T) {
	units := map[client.ValueType]string{}
	for _, vt := range client.AllValueTypes {
		units[vt] = vt.Unit()
	}
	assert.Equal(t, map[client.ValueType]string{
		"percent": "%", "bytes": "B", "bytes_per_sec": "B/s", "seconds": "s", "celsius": "C", "count": "", "per_sec": "/s",
	}, units)
	assert.Equal(t, "containers/x/disk/io/write_rate", client.Container("x").DiskWriteRate)
	assert.Equal(t, "containers/x/gpu/utilization", client.Container("x").GPUUtil)
	assert.Equal(t, "http://h/api/v1/stats.json?history=0", client.New("http://h/", nil).URL(client.Options{}))
	assert.Equal(t, "http://h/api/v1/stats.json", client.New("http://h", nil).URL(client.Options{History: -1}))
}
