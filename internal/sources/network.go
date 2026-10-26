// virtualIfacePrefixes are interface name prefixes excluded from totals.

package sources

import (
	"bufio"
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// virtualIfacePrefixes are interface name prefixes excluded from totals.
var virtualIfacePrefixes = []string{"veth", "docker", "br-", "virbr", "tun", "tap", "vnet", "bond", "dummy"}

// NetworkSource sums physical-interface throughput from /proc/1/net/dev. The
// file of PID 1 shows the namespace of the procfs owner. A container with the
// host /proc at HOST_PROC thus reads the host network, not its own.
type NetworkSource struct {
	procPath string
	rxRate   *metrics.VariableMetric
	txRate   *metrics.VariableMetric

	rxTracker rateTracker
	txTracker rateTracker
	clock     func() time.Time // overridable in tests
}

// NewNetworkSource registers network throughput metrics.
func NewNetworkSource(reg *metrics.Registry, procPath string) *NetworkSource {
	interval := reg.Config().Interval.Seconds()
	return &NetworkSource{
		procPath:  procPath,
		rxTracker: rateTracker{name: "network/rx_rate", fallback: interval},
		txTracker: rateTracker{name: "network/tx_rate", fallback: interval},
		clock:     time.Now,
		rxRate: reg.NewVariable("network/rx_rate", metrics.ValueTypeBytesPerSec, nil).
			WithDescription("Network receive throughput"),
		txRate: reg.NewVariable("network/tx_rate", metrics.ValueTypeBytesPerSec, nil).
			WithDescription("Network transmit throughput"),
	}
}

func (s *NetworkSource) Update(ctx context.Context) error {
	f, err := os.Open(s.procPath + "/1/net/dev")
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
	if v, ok := s.rxTracker.rate(totalRx, now); ok {
		s.rxRate.UpdateValue(v)
	}
	if v, ok := s.txTracker.rate(totalTx, now); ok {
		s.txRate.UpdateValue(v)
	}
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
