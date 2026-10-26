// DefaultTimeout bounds one read when New gets no http.Client.

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/wow-look-at-my/go-containers/set"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// DefaultTimeout bounds one read when New gets no http.Client.
const DefaultTimeout = 5 * time.Second

// Client reads a running stats-api.
type Client struct {
	base string
	http *http.Client
}

// New reads the stats-api at baseURL, for example http://localhost:3847.
func New(baseURL string, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: DefaultTimeout}
	}
	return &Client{base: strings.TrimRight(baseURL, "/"), http: httpClient}
}

// Options select what one read returns. History is the number of past
// samples to keep per metric: zero keeps none, and a negative value keeps all.
// Categories, when set, keeps only those top-level categories.
type Options struct {
	History    int
	Categories []string
}

// URL is the stats.json address Fetch reads for opts.
func (c *Client) URL(opts Options) string {
	q := url.Values{}
	if opts.History >= 0 {
		q.Set("history", strconv.Itoa(opts.History))
	}
	if len(opts.Categories) > 0 {
		q.Set("categories", strings.Join(opts.Categories, ","))
	}
	u := c.base + "/api/v1/stats.json"
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// Fetch reads one stats.json.
func (c *Client) Fetch(ctx context.Context, opts Options) (*Snapshot, error) {
	u := c.URL(opts)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("stats-api unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("stats-api answered GET %s: %s", u, resp.Status)
	}
	var doc struct {
		Sampling Sampling        `json:"sampling"`
		Metrics  json.RawMessage `json:"metrics"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		return nil, fmt.Errorf("stats-api GET %s: bad JSON: %w", u, err)
	}
	snap := &Snapshot{Sampling: doc.Sampling, Metrics: map[string]Metric{}}
	if err := flatten("", doc.Metrics, snap.Metrics); err != nil {
		return nil, fmt.Errorf("stats-api GET %s: %w", u, err)
	}
	return snap, nil
}

// flatten undoes the server's tree: an object with a valueType is a metric,
// and an array index is a path segment.
func flatten(path string, raw json.RawMessage, out map[string]Metric) error {
	raw = bytes.TrimSpace(raw)
	join := func(seg string) string {
		if path == "" {
			return seg
		}
		return path + "/" + seg
	}
	switch {
	case len(raw) > 0 && raw[0] == '[':
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for i, it := range items {
			if err := flatten(join(strconv.Itoa(i)), it, out); err != nil {
				return err
			}
		}
	case len(raw) > 0 && raw[0] == '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if _, leaf := obj["valueType"]; leaf {
			var m Metric
			if err := json.Unmarshal(raw, &m); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			out[path] = m
			return nil
		}
		for k, v := range obj {
			if err := flatten(join(k), v, out); err != nil {
				return err
			}
		}
	case string(raw) == "null":
		// An absent array element: the server reports nothing there.
	default:
		return fmt.Errorf("%s: a metric tree holds objects and arrays only", path)
	}
	return nil
}

// Snapshot is one read, keyed by flat metric path.
type Snapshot struct {
	Sampling Sampling
	Metrics  map[string]Metric
}

// Value is the current value at path. A missing metric is one the server
// cannot measure, which is not zero.
func (s *Snapshot) Value(path string) (float64, bool) {
	m, ok := s.Metrics[path]
	return m.Value, ok
}

// ValuePtr is Value as a pointer that is nil when the metric is missing.
func (s *Snapshot) ValuePtr(path string) *float64 {
	if v, ok := s.Value(path); ok {
		return &v
	}
	return nil
}

// Names lists the distinct segments that follow prefix, sorted. With
// ContainersPrefix it lists the containers, with VolumesPrefix the volumes.
func (s *Snapshot) Names(prefix string) []string {
	seen := set.New[string]()
	for p := range s.Metrics {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(rest, "/")
		seen.Add(name)
	}
	out := make([]string, 0, seen.Len())
	for n := range seen.All() {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// LastSample is when the server finished its newest tick.
func (s *Snapshot) LastSample() (time.Time, bool) {
	if s.Sampling.LastSampleTime == nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339Nano, *s.Sampling.LastSampleTime)
	return t, err == nil
}
