//go:build !gpu

package sources

import (
	"log"

	"stats-api/internal/metrics"
)

// InitGPUSources is a no-op when built without the gpu build tag. The nil
// process reader leaves containers without GPU metrics.
func InitGPUSources(reg *metrics.Registry, manager *Manager) (cleanup func(), procs GPUProcessReader, err error) {
	log.Println("GPU support not compiled in (build with -tags gpu)")
	return func() {}, nil, nil
}
