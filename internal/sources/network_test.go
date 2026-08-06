package sources

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeNetDev(t *testing.T, dir, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "net"), 0755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "net", "dev"), []byte(content), 0644))
}

func TestNetworkSourceRates(t *testing.T) {
	dir := t.TempDir()
	s := NewNetworkSource(testRegistry(), dir)
	s.clock = secondTicker()

	header := "Inter-|   Receive                                                |  Transmit\n face |bytes\n"
	// eth0 counts; lo and virtual interfaces are excluded.
	writeNetDev(t, dir, header+
		"    lo: 1000 0 0 0 0 0 0 0 1000 0 0 0 0 0 0 0\n"+
		"  eth0: 1000 0 0 0 0 0 0 0 500 0 0 0 0 0 0 0\n"+
		"docker0: 9999 0 0 0 0 0 0 0 9999 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))

	writeNetDev(t, dir, header+
		"    lo: 5000 0 0 0 0 0 0 0 5000 0 0 0 0 0 0 0\n"+
		"  eth0: 3000 0 0 0 0 0 0 0 1500 0 0 0 0 0 0 0\n"+
		"docker0: 99999 0 0 0 0 0 0 0 99999 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))

	// Only eth0 counts: rx delta 2000, tx delta 1000, over 1s.
	assert.Equal(t, float64(2000), s.rxRate.Value())
	assert.Equal(t, float64(1000), s.txRate.Value())
}

func TestNetworkSourceMissingFile(t *testing.T) {
	s := NewNetworkSource(testRegistry(), "/nonexistent")
	assert.Error(t, s.Update(context.Background()))
}

func TestNetworkSourceFirstTickNoRate(t *testing.T) {
	dir := t.TempDir()
	s := NewNetworkSource(testRegistry(), dir)
	s.clock = func() time.Time { return time.Unix(100, 0) }
	writeNetDev(t, dir, "h\nh\n  eth0: 1000 0 0 0 0 0 0 0 500 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	assert.Equal(t, float64(0), s.rxRate.Value()) // no baseline yet
}

func TestHasAnyPrefix(t *testing.T) {
	assert.True(t, hasAnyPrefix("docker0", virtualIfacePrefixes))
	assert.True(t, hasAnyPrefix("veth1234", virtualIfacePrefixes))
	assert.False(t, hasAnyPrefix("eth0", virtualIfacePrefixes))
	assert.False(t, hasAnyPrefix("enp3s0", virtualIfacePrefixes))
}

// An interface disappearing from the sum (unplugged NIC, torn-down container
// bridge) makes the total drop. The uint64 delta would underflow into a ~1.8e19
// B/s spike that stays in the metric's history for a whole window, so the
// sample is dropped instead.
func TestNetworkSourceIgnoresCounterReset(t *testing.T) {
	dir := t.TempDir()
	s := NewNetworkSource(testRegistry(), dir)
	s.clock = secondTicker()

	header := "h\nh\n"
	writeNetDev(t, dir, header+"  eth0: 1000 0 0 0 0 0 0 0 500 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	writeNetDev(t, dir, header+"  eth0: 3000 0 0 0 0 0 0 0 1500 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	require.Equal(t, float64(2000), s.rxRate.Value())

	// Counters restart from zero.
	writeNetDev(t, dir, header+"  eth0: 10 0 0 0 0 0 0 0 5 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	assert.Equal(t, float64(2000), s.rxRate.Value(), "reset sample must not be recorded")
	assert.Equal(t, float64(1000), s.txRate.Value())

	// The next sample rebases on the new counter rather than staying stuck.
	writeNetDev(t, dir, header+"  eth0: 110 0 0 0 0 0 0 0 25 0 0 0 0 0 0 0\n")
	require.NoError(t, s.Update(context.Background()))
	assert.Equal(t, float64(100), s.rxRate.Value())
	assert.Equal(t, float64(20), s.txRate.Value())
}
