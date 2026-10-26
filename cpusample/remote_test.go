package cpusample

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var remoteNow = time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)

// statsServer answers stats.json with body, and records the query it got.
func statsServer(t *testing.T, status int, body string) (*remoteReader, *string) {
	t.Helper()
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	rr := NewRemoteReader(srv.URL+"/", nil).(*remoteReader)
	rr.now = func() time.Time { return remoteNow }
	return rr, &query
}

type obj = map[string]any

func statsDoc(t *testing.T, last time.Time, metrics obj) string {
	t.Helper()
	b, err := json.Marshal(obj{
		"sampling": obj{"intervalSeconds": 1, "lastSampleTime": last.Format(time.RFC3339Nano)},
		"metrics":  metrics,
	})
	require.NoError(t, err)
	return string(b)
}

var fullMetrics = obj{
	"cpu":    obj{"percent": obj{"value": 250, "valueType": "count"}, "count": obj{"value": 4, "valueType": "count"}},
	"system": obj{"procs_running": obj{"value": 6, "valueType": "count"}},
}

func TestRemoteReaderReadsTheHostLoad(t *testing.T) {
	rr, query := statsServer(t, http.StatusOK, statsDoc(t, remoteNow.Add(-time.Second), fullMetrics))
	h, err := rr.ReadHost()
	require.NoError(t, err)
	assert.Equal(t, HostReading{Busy: 2.5, CPUs: 4, Runnable: 5, OK: true}, h, "250% over 4 CPUs is 2.5 busy; the server's own read is not runnable work")
	assert.Equal(t, "categories=cpu%2Csystem&history=0", *query, "only the two categories, no history")
}

func TestRemoteReaderRefusesAStaleSample(t *testing.T) {
	rr, _ := statsServer(t, http.StatusOK, statsDoc(t, remoteNow.Add(-10*time.Second), fullMetrics))
	_, err := rr.ReadHost()
	assert.ErrorContains(t, err, "took its last sample 10s ago", "a stuck server must not read as a quiet host")
}

func TestRemoteReaderNamesAMissingMetric(t *testing.T) {
	rr, _ := statsServer(t, http.StatusOK, statsDoc(t, remoteNow, obj{"cpu": obj{"percent": obj{"value": 250, "valueType": "count"}}, "system": obj{}}))
	_, err := rr.ReadHost()
	assert.ErrorContains(t, err, "needs a newer simple-stats-api")
}

func TestRemoteReaderReportsAFailedAnswer(t *testing.T) {
	rr, _ := statsServer(t, http.StatusBadGateway, "")
	_, err := rr.ReadHost()
	assert.ErrorContains(t, err, "502")
}

// A remote host feeds the sampler like the local counters do, and the process trees still come from this host.
func TestRemoteSamplerFillsTheHostFields(t *testing.T) {
	rr, _ := statsServer(t, http.StatusOK, statsDoc(t, remoteNow, fullMetrics))
	s := &Sampler{Procs: failingSource{}, Host: rr}
	r := s.Sample(nil)
	assert.True(t, r.HostOK)
	assert.InDelta(t, 2.5, r.HostBusy, 1e-9)
	assert.Equal(t, 4, r.HostCPUs)
	assert.Equal(t, 5, r.HostRunnable)
}
