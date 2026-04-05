//go:build !gpu

package sources

import "log"

// InitGPUSources is a no-op stub when built without GPU support.
func InitGPUSources(manager *Manager) (cleanup func(), err error) {
	log.Println("GPU support not compiled in (build with -tags gpu)")
	return func() {}, nil
}
