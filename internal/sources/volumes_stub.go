//go:build !linux

package sources

import (
	"context"
	"time"

	"github.com/wow-look-at-my/simple-stats-api/internal/metrics"
)

// DefaultVolumeDiskInterval is how often the volume sizes refresh.
const DefaultVolumeDiskInterval = 60 * time.Second

// VolumesSource is a no-op stub on non-Linux platforms.
type VolumesSource struct{}

// NewVolumesSource returns a no-op source on non-Linux platforms.
func NewVolumesSource(reg *metrics.Registry, root string, interval time.Duration) (*VolumesSource, error) {
	return &VolumesSource{}, nil
}

func (s *VolumesSource) Update(_ context.Context) error { return nil }
func (s *VolumesSource) Close() error                   { return nil }
