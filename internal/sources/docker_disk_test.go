//go:build linux

package sources

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

func dockerDiskPaths(reg *metrics.Registry) []string {
	var out []string
	for _, m := range reg.AllMetrics() {
		if strings.HasPrefix(m.Path(), "docker/disk/") {
			out = append(out, m.Path())
		}
	}
	return out
}

func TestDockerDiskSource(t *testing.T) {
	root := filepath.Join(t.TempDir(), "docker")
	require.NoError(t, os.Mkdir(root, 0o755))
	reg := testRegistry()
	s := NewDockerDiskSource(reg, root)
	assert.Empty(t, dockerDiskPaths(reg), "nothing is registered before a reading")

	require.NoError(t, s.Update(context.Background()))
	assert.ElementsMatch(t, []string{"docker/disk/used", "docker/disk/total", "docker/disk/percent"}, dockerDiskPaths(reg))
	total, _ := metricValue(t, reg, "docker/disk/total")
	used, _ := metricValue(t, reg, "docker/disk/used")
	pct, _ := metricValue(t, reg, "docker/disk/percent")
	assert.Greater(t, total, 0.0)
	assert.Greater(t, used, 0.0)
	assert.LessOrEqual(t, used, total)
	assert.InDelta(t, used/total*100, pct, 1e-9)

	// The path goes away: the metrics go too, never frozen or zero.
	require.NoError(t, os.Remove(root))
	err := s.Update(context.Background())
	require.Error(t, err)
	assert.Contains(t, err.Error(), root)
	assert.Empty(t, dockerDiskPaths(reg))

	// And come back when it is readable again.
	require.NoError(t, os.Mkdir(root, 0o755))
	require.NoError(t, s.Update(context.Background()))
	assert.Len(t, dockerDiskPaths(reg), 3)
}

func TestDockerDiskSourceUnreadablePath(t *testing.T) {
	reg := testRegistry()
	s := NewDockerDiskSource(reg, "/nonexistent/docker/root")
	require.Error(t, s.Update(context.Background()))
	assert.Empty(t, dockerDiskPaths(reg))
	assert.NoError(t, s.Close())
}

// docker/disk/* sits beside docker/containers without a path collision.
func TestDockerDiskBesideContainerCount(t *testing.T) {
	reg := testRegistry()
	reg.NewVariable(client.DockerContainers, metrics.ValueTypeCount, nil)
	require.NoError(t, NewDockerDiskSource(reg, t.TempDir()).Update(context.Background()))
	assert.Len(t, dockerDiskPaths(reg), 3)
}
