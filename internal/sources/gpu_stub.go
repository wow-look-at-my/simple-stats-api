//go:build !gpu

package sources

import (
	"log"

	"stats-api/internal/metrics"
)

// InitGPUSources is a no-op when built without the gpu build tag.
func InitGPUSources(reg *metrics.Registry, manager *Manager) (cleanup func(), err error) {
	log.Println("GPU support not compiled in (build with -tags gpu)")
	return func() {}, nil
}
