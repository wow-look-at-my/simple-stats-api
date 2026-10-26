// remoteTimeout bounds one read of a remote stats-api, so a hung server cannot hold up a scheduler tick.

package cpusample

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// remoteTimeout bounds one read of a remote stats-api, so a hung server cannot hold up a scheduler tick.
const remoteTimeout = 2 * time.Second

// NewRemoteReader reads the host load from a simple-stats-api at baseURL. A nil client means a default one with a short timeout.
func NewRemoteReader(baseURL string, client *http.Client) HostReader {
	if client == nil {
		client = &http.Client{Timeout: remoteTimeout}
	}
	return &remoteReader{url: strings.TrimRight(baseURL, "/") + "/api/v1/stats.json?history=0&categories=cpu,system", client: client}
}

type remoteReader struct {
	url    string
	client *http.Client
	now    func() time.Time
}

type remoteValue struct {
	Value *float64 `json:"value"`
}

type remoteDoc struct {
	Sampling struct {
		IntervalSeconds float64 `json:"intervalSeconds"`
		LastSampleTime  string  `json:"lastSampleTime"`
	} `json:"sampling"`
	Metrics struct {
		CPU struct {
			Percent *remoteValue `json:"percent"`
			Count   *remoteValue `json:"count"`
		} `json:"cpu"`
		System struct {
			ProcsRunning *remoteValue `json:"procs_running"`
		} `json:"system"`
	} `json:"metrics"`
}

// ReadHost reads one stats.json. A reading older than sample intervals is an error, because a stuck server must not read as a quiet host.
func (r *remoteReader) ReadHost() (HostReading, error) {
	resp, err := r.client.Get(r.url)
	if err != nil {
		return HostReading{}, fmt.Errorf("cpusample: stats-api unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return HostReading{}, fmt.Errorf("cpusample: stats-api answered GET %s: %s", r.url, resp.Status)
	}
	var doc remoteDoc
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return HostReading{}, fmt.Errorf("cpusample: stats-api GET %s: bad JSON: %w", r.url, err)
	}
	m := doc.Metrics
	if m.CPU.Percent == nil || m.CPU.Percent.Value == nil || m.CPU.Count == nil || m.CPU.Count.Value == nil ||
		m.System.ProcsRunning == nil || m.System.ProcsRunning.Value == nil {
		return HostReading{}, fmt.Errorf("cpusample: stats-api at %s reports no cpu/percent, cpu/count or system/procs_running; it needs a newer simple-stats-api", r.url)
	}
	at, err := time.Parse(time.RFC3339Nano, doc.Sampling.LastSampleTime)
	if err != nil {
		return HostReading{}, fmt.Errorf("cpusample: stats-api at %s has no sample yet", r.url)
	}
	now := time.Now
	if r.now != nil {
		now = r.now
	}
	maxAge := 3 * time.Duration(doc.Sampling.IntervalSeconds*float64(time.Second))
	if age := now().Sub(at); age > maxAge {
		return HostReading{}, fmt.Errorf("cpusample: stats-api at %s took its last sample %s ago", r.url, age.Round(time.Second))
	}
	cpus := int(*m.CPU.Count.Value)
	return HostReading{
		Busy:     min(*m.CPU.Percent.Value/100, float64(cpus)),
		CPUs:     cpus,
		Runnable: max(int(*m.System.ProcsRunning.Value)-1, 0),
		OK:       true,
	}, nil
}
