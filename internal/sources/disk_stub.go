//go:build !linux

package sources

import "context"

// DiskSource is a no-op stub on non-Linux platforms.
type DiskSource struct{}

// NewDiskSource returns a no-op disk source on non-Linux platforms.
func NewDiskSource(procPath, mountPath string) *DiskSource {
	return &DiskSource{}
}

func (s *DiskSource) Update(_ context.Context) error { return nil }
func (s *DiskSource) Close() error                   { return nil }
