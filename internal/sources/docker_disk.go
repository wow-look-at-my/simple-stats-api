//go:build linux

// DockerDiskSource reports the filesystem that holds Docker's data root.

package sources

import (
	"context"
	"fmt"
	"syscall"

	"github.com/wow-look-at-my/simple-stats-api/client"
	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// DockerDiskSource reports the filesystem that holds Docker's data root.
type DockerDiskSource struct {
	reg  *metrics.Registry
	path string

	used    *metrics.VariableMetric // nil while the path cannot be read
	percent *metrics.VariableMetric
}

// NewDockerDiskSource registers nothing up front. The first readable statfs registers the metrics.
func NewDockerDiskSource(reg *metrics.Registry, path string) *DockerDiskSource {
	return &DockerDiskSource{reg: reg, path: path}
}

// Update reads the filesystem the same way DiskSource does. A failed statfs
// removes the metrics, because the last reading would read as live.
func (s *DockerDiskSource) Update(_ context.Context) error {
	var stat syscall.Statfs_t
	if err := syscall.Statfs(s.path, &stat); err != nil {
		s.drop()
		return fmt.Errorf("docker disk: statfs %s: %w", s.path, err)
	}
	total := stat.Blocks * uint64(stat.Bsize)
	if total == 0 {
		s.drop()
		return fmt.Errorf("docker disk: %s reports zero capacity", s.path)
	}
	used := total - stat.Bfree*uint64(stat.Bsize)
	if s.used == nil {
		s.reg.NewConstant(client.DockerDiskTotal, float64(total), metrics.ValueTypeBytes, nil).
			WithDescription("Capacity of the filesystem that holds Docker's data root")
		s.used = s.reg.NewVariable(client.DockerDiskUsed, metrics.ValueTypeBytes, nil).
			WithDescription("Used space on the filesystem that holds Docker's data root")
		s.percent = s.reg.NewVariable(client.DockerDiskPercent, metrics.ValueTypePercent, &metrics.Range{0, 100}).
			WithDescription("Usage percentage of the filesystem that holds Docker's data root")
	}
	s.used.UpdateValue(float64(used))
	s.percent.UpdateValue(float64(used) / float64(total) * 100)
	return nil
}

func (s *DockerDiskSource) drop() {
	if s.used != nil {
		s.reg.RemovePrefix("docker/disk")
		s.used, s.percent = nil, nil
	}
}

func (s *DockerDiskSource) Close() error { return nil }
