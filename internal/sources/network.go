package sources

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"stats-api/internal/metrics"
)

// virtualIfacePrefixes are interface name prefixes excluded from totals.
var virtualIfacePrefixes = []string{"veth", "docker", "br-", "virbr", "tun", "tap", "vnet", "bond", "dummy"}

// NetworkSource collects aggregate network throughput from /proc/net/dev,
// summing physical interfaces (excluding loopback and common virtual ones).
type NetworkSource struct {
	procPath string
	rxRate   *metrics.VariableMetric
	txRate   *metrics.VariableMetric

	prevRx, prevTx uint64
	last           time.Time
	intervalSecs   float64
	clock          func() time.Time // overridable in tests
}

// NewNetworkSource registers network throughput metrics.
func NewNetworkSource(reg *metrics.Registry, procPath string) *NetworkSource {
	return &NetworkSource{
		procPath:     procPath,
		intervalSecs: reg.Config().Interval.Seconds(),
		clock:        time.Now,
		rxRate: reg.NewVariable("network/rx_rate", metrics.ValueTypeBytesPerSec, nil).
			WithDescription("Network receive throughput"),
		txRate: reg.NewVariable("network/tx_rate", metrics.ValueTypeBytesPerSec, nil).
			WithDescription("Network transmit throughput"),
	}
}

func (s *NetworkSource) Update(ctx context.Context) error {
	f, err := os.Open(s.procPath + "/net/dev")
	if err != nil {
		return err
	}
	defer f.Close()

	var totalRx, totalTx uint64
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Text()
		colon := strings.IndexByte(line, ':')
		if colon < 0 {
			continue // header lines have no colon
		}
		name := strings.TrimSpace(line[:colon])
		if name == "lo" || hasAnyPrefix(name, virtualIfacePrefixes) {
			continue
		}
		fields := strings.Fields(line[colon+1:])
		if len(fields) < 9 {
			continue
		}
		rx, _ := strconv.ParseUint(fields[0], 10, 64)
		tx, _ := strconv.ParseUint(fields[8], 10, 64)
		totalRx += rx
		totalTx += tx
	}
	if err := scanner.Err(); err != nil {
		return err
	}

	now := s.clock()
	if !s.last.IsZero() {
		elapsed := now.Sub(s.last).Seconds()
		if elapsed <= 0 {
			elapsed = s.intervalSecs
		}
		s.rxRate.UpdateValue(float64(totalRx-s.prevRx) / elapsed)
		s.txRate.UpdateValue(float64(totalTx-s.prevTx) / elapsed)
	}
	s.prevRx, s.prevTx, s.last = totalRx, totalTx, now
	return nil
}

func (s *NetworkSource) Close() error { return nil }

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}
