//go:build !linux

// DockerDiskSource is a no-op stub on non-Linux platforms.

package sources

import (
	"context"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// DockerDiskSource is a no-op stub on non-Linux platforms.
type DockerDiskSource struct{}

// NewDockerDiskSource returns a no-op source on non-Linux platforms.
func NewDockerDiskSource(reg *metrics.Registry, path string) *DockerDiskSource {
	return &DockerDiskSource{}
}

func (s *DockerDiskSource) Update(_ context.Context) error { return nil }
func (s *DockerDiskSource) Close() error                   { return nil }
