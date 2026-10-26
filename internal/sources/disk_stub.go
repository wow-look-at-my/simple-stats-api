//go:build !linux

// DiskSource is a no-op stub on non-Linux platforms.

package sources

import (
	"context"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// DiskSource is a no-op stub on non-Linux platforms.
type DiskSource struct{}

// NewDiskSource returns a no-op disk source on non-Linux platforms.
func NewDiskSource(reg *metrics.Registry, procPath, mountPath string) *DiskSource {
	return &DiskSource{}
}

func (s *DiskSource) Update(_ context.Context) error { return nil }
func (s *DiskSource) Close() error                   { return nil }
