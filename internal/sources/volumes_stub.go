//go:build !linux

// VolumesSource is a no-op on platforms without the Linux statfs and fstatat calls.

package sources

import (
	"context"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// DefaultVolumeDiskInterval is the target time between sizings of one volume.
const DefaultVolumeDiskInterval = 5 * time.Minute

// VolumesSource is a no-op stub on non-Linux platforms.
type VolumesSource struct{}

// NewVolumesSource returns a no-op source on non-Linux platforms.
func NewVolumesSource(reg *metrics.Registry, root string, interval time.Duration) (*VolumesSource, error) {
	return &VolumesSource{}, nil
}

func (s *VolumesSource) Update(_ context.Context) error { return nil }
func (s *VolumesSource) Close() error                   { return nil }
