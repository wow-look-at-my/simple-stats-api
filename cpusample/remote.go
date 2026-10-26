// A HostReader over a running stats-api, read through its client package.

package cpusample

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/client"
)

// remoteTimeout bounds one read of a remote stats-api, so a hung server cannot hold up a scheduler tick.
const remoteTimeout = 2 * time.Second

// NewRemoteReader reads the host load from a simple-stats-api at baseURL. A nil client means a default one with a short timeout.
func NewRemoteReader(baseURL string, httpClient *http.Client) HostReader {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: remoteTimeout}
	}
	return &remoteReader{stats: client.New(baseURL, httpClient)}
}

type remoteReader struct {
	stats *client.Client
	now   func() time.Time
}

var remoteOptions = client.Options{Categories: []string{"cpu", "system"}}

// ReadHost reads one stats.json. A reading older than sample intervals is an error, because a stuck server must not read as a quiet host.
func (r *remoteReader) ReadHost() (HostReading, error) {
	snap, err := r.stats.Fetch(context.Background(), remoteOptions)
	if err != nil {
		return HostReading{}, fmt.Errorf("cpusample: %w", err)
	}
	url := r.stats.URL(remoteOptions)
	percent, okP := snap.Value(client.CPUPercent)
	count, okC := snap.Value(client.CPUCount)
	running, okR := snap.Value(client.SystemRunning)
	if !okP || !okC || !okR {
		return HostReading{}, fmt.Errorf("cpusample: stats-api at %s reports no cpu/percent, cpu/count or system/procs_running; it needs a newer simple-stats-api", url)
	}
	at, ok := snap.LastSample()
	if !ok {
		return HostReading{}, fmt.Errorf("cpusample: stats-api at %s has no sample yet", url)
	}
	now := time.Now
	if r.now != nil {
		now = r.now
	}
	maxAge := 3 * time.Duration(snap.Sampling.IntervalSeconds*float64(time.Second))
	if age := now().Sub(at); age > maxAge {
		return HostReading{}, fmt.Errorf("cpusample: stats-api at %s took its last sample %s ago", url, age.Round(time.Second))
	}
	cpus := int(count)
	return HostReading{
		Busy:     min(percent/100, float64(cpus)),
		CPUs:     cpus,
		Runnable: max(int(running)-1, 0),
		OK:       true,
	}, nil
}
