// dockerClient talks to the Docker Engine API over a unix socket with the standard library only.

package sources

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// dockerClient talks to the Docker Engine API over a unix socket with the standard library only.
type dockerClient struct {
	http *http.Client
}

// Request timeouts. A size listing walks every container's writable layer, so
// it gets a much longer bound than the per-tick calls.
const (
	dockerTimeout     = 5 * time.Second
	dockerSizeTimeout = 2 * time.Minute
)

// newDockerClient dials socketPath for every request. The host part of each
// URL is a placeholder the transport ignores.
func newDockerClient(socketPath string, timeout time.Duration) *dockerClient {
	return &dockerClient{http: &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", socketPath)
			},
		},
		Timeout: timeout,
	}}
}

// dockerContainer is the subset of `GET /containers/json` the source reads.
// SizeRw is present only when the request asks for sizes.
type dockerContainer struct {
	ID     string   `json:"Id"`
	Names  []string `json:"Names"`
	State  string   `json:"State"`
	SizeRw *int64   `json:"SizeRw,omitempty"`
}

// name returns the container's primary name without the leading slash.
func (c dockerContainer) name() string {
	if len(c.Names) == 0 {
		return c.ID
	}
	n := c.Names[0]
	if len(n) > 0 && n[0] == '/' {
		n = n[1:]
	}
	return n
}

// dockerStats is the subset of `GET /containers/{id}/stats` the source reads.
type dockerStats struct {
	CPUStats struct {
		CPUUsage struct {
			TotalUsage uint64 `json:"total_usage"`
		} `json:"cpu_usage"`
		SystemCPUUsage uint64 `json:"system_cpu_usage"`
		OnlineCPUs     uint32 `json:"online_cpus"`
	} `json:"cpu_stats"`
	MemoryStats struct {
		Usage uint64            `json:"usage"`
		Limit uint64            `json:"limit"`
		Stats map[string]uint64 `json:"stats"`
	} `json:"memory_stats"`
	PidsStats struct {
		Current uint64 `json:"current"`
	} `json:"pids_stats"`
	BlkioStats struct {
		IOServiceBytesRecursive []struct {
			Op    string `json:"op"`
			Value uint64 `json:"value"`
		} `json:"io_service_bytes_recursive"`
	} `json:"blkio_stats"`
	Networks map[string]struct {
		RxBytes uint64 `json:"rx_bytes"`
		TxBytes uint64 `json:"tx_bytes"`
	} `json:"networks"`
}

// memUsed is the working set the docker CLI reports: usage minus the page
// cache, which the kernel can drop at any time. cgroup v2 names it
// inactive_file; v1 named it cache.
func (s *dockerStats) memUsed() uint64 {
	u := s.MemoryStats.Usage
	if v, ok := s.MemoryStats.Stats["inactive_file"]; ok {
		if v > u {
			return 0
		}
		return u - v
	}
	if v, ok := s.MemoryStats.Stats["cache"]; ok && v <= u {
		return u - v
	}
	return u
}

// netTotals sums every interface's byte counters.
func (s *dockerStats) netTotals() (rx, tx uint64) {
	for _, n := range s.Networks {
		rx += n.RxBytes
		tx += n.TxBytes
	}
	return rx, tx
}

// blockTotals sums block reads and writes across devices. cgroup v1 reports
// the op capitalized, v2 in lowercase.
func (s *dockerStats) blockTotals() (read, write uint64) {
	for _, e := range s.BlkioStats.IOServiceBytesRecursive {
		switch e.Op {
		case "read", "Read":
			read += e.Value
		case "write", "Write":
			write += e.Value
		}
	}
	return read, write
}

// dockerTop is `GET /containers/{id}/top`: a header row and a row per process.
type dockerTop struct {
	Titles    []string   `json:"Titles"`
	Processes [][]string `json:"Processes"`
}

// pids returns the PID column as integers.
func (t dockerTop) pids() ([]int, error) {
	col := -1
	for i, title := range t.Titles {
		if title == "PID" {
			col = i
		}
	}
	if col < 0 {
		return nil, fmt.Errorf("docker top: no PID column in %v", t.Titles)
	}
	out := make([]int, 0, len(t.Processes))
	for _, row := range t.Processes {
		if col >= len(row) {
			return nil, fmt.Errorf("docker top: short row %v", row)
		}
		pid, err := strconv.Atoi(row[col])
		if err != nil {
			return nil, fmt.Errorf("docker top: pid %q: %w", row[col], err)
		}
		out = append(out, pid)
	}
	return out, nil
}

func (c *dockerClient) get(ctx context.Context, path string, query url.Values, into interface{}) error {
	u := "http://docker" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("docker %s: HTTP %d: %s", path, resp.StatusCode, body)
	}
	return json.NewDecoder(resp.Body).Decode(into)
}

// listRunning returns the running containers.
func (c *dockerClient) listRunning(ctx context.Context) ([]dockerContainer, error) {
	var out []dockerContainer
	err := c.get(ctx, "/containers/json", nil, &out)
	return out, err
}

// writableSizes lists the running containers with their writable-layer size
// in bytes, keyed by ID.
func (c *dockerClient) writableSizes(ctx context.Context) (map[string]int64, error) {
	var out []dockerContainer
	if err := c.get(ctx, "/containers/json", url.Values{"size": {"true"}}, &out); err != nil {
		return nil, err
	}
	return sizesByID(out), nil
}

// sizesByID leaves out a container without a usable SizeRw.
func sizesByID(list []dockerContainer) map[string]int64 {
	out := make(map[string]int64, len(list))
	for _, c := range list {
		if c.SizeRw != nil && *c.SizeRw >= 0 {
			out[c.ID] = *c.SizeRw
		}
	}
	return out
}

// stats takes an immediate reading. The query skips the daemon's precpu_stats
// wait, so the source keeps its own previous reading instead.
func (c *dockerClient) stats(ctx context.Context, id string) (dockerStats, error) {
	var out dockerStats
	err := c.get(ctx, "/containers/"+id+"/stats", url.Values{"stream": {"false"}, "one-shot": {"true"}}, &out)
	return out, err
}

// top lists the container's processes by host PID.
func (c *dockerClient) top(ctx context.Context, id string) ([]int, error) {
	var out dockerTop
	if err := c.get(ctx, "/containers/"+id+"/top", url.Values{"ps_args": {"-eo pid"}}, &out); err != nil {
		return nil, err
	}
	return out.pids()
}
