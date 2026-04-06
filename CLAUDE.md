# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
just build       # Build Docker container
just up          # Build, test, and deploy (includes restart)
just test        # Run bats tests (requires running container)
just logs        # Follow container logs
just down        # Stop container
```

The container runs on port 3847. Tests use curl against the live API.

## Architecture

Go-based system metrics API that collects hardware stats from Linux `/proc`, `/sys`, and NVIDIA NVML, exposing them as JSON with rich metadata (history, averages, standard deviation, ranges).

Single external dependency: `github.com/NVIDIA/go-nvml` for GPU monitoring. Everything else uses the Go standard library.

### Project Structure

```
cmd/stats-api/main.go     # Entry point, graceful shutdown
internal/
  metrics/                # Core metrics framework
    types.go              # Metric, ValueType, Range, MetricJSON
    registry.go           # Global registry with RWMutex
    variable.go           # VariableMetric with history
    constant.go           # ConstantMetric (immutable)
    history.go            # Circular buffer, lazy avg/stddev
  sources/                # Metric collectors
    manager.go            # Source interface, tick loop
    cpu.go, ram.go, disk.go, self.go
    gpu.go              # GPU via NVML (//go:build gpu)
    gpu_stub.go         # No-op stub (//go:build !gpu)
  api/                    # HTTP layer
    router.go, handlers.go, schema.go
tests/                    # BATS integration tests
  api.bats                # Test cases against live API
  reference-*.json        # Example API responses
```

### Key Design Patterns

- **Thread safety**: RWMutex on the global registry and each variable metric
- **Circular buffer**: 300-sample history (5 minutes at 1-second intervals), newest first. `History()` returns all except the newest sample
- **Lazy stats**: Average and standard deviation are computed on read, not on write
- **Flat-to-nested conversion**: Metrics register with flat paths (e.g., `cpu/percent`) and the API converts them to nested JSON objects. Numeric path segments create arrays (used for GPU indexing)
- **Optional GPU**: `gpu.go` uses `//go:build gpu` tag; the Docker build passes `-tags gpu`. Without the tag, `gpu_stub.go` provides a no-op `InitGPUSources()`

### Adding New Metric Sources

Implement the `Source` interface in `internal/sources/`:

```go
type MySource struct {
    myMetric *metrics.VariableMetric
}

func NewMySource() *MySource {
    s := &MySource{}
    s.myMetric = metrics.NewVariableMetric("category/name", metrics.ValueTypePercent, &metrics.Range{0, 100})
    metrics.Global().RegisterVariable(s.myMetric)
    return s
}

func (s *MySource) Update(ctx context.Context) error {
    s.myMetric.UpdateValue(someValue)
    return nil
}

func (s *MySource) Close() error { return nil }
```

Register in `cmd/stats-api/main.go`: `manager.Register(sources.NewMySource())`

For constant metrics (values that don't change), use `metrics.NewConstantMetric()` and `registry.RegisterConstant()` instead.

### Metric Types

- `ValueTypePercent`, `ValueTypeBytes`, `ValueTypeTime`, `ValueTypeCount`
- `RangePossible` defines min/max bounds; if set, `percent` is auto-calculated
- History is a circular buffer (300 samples at 1-second intervals)

### API Endpoints

- `/api/v1/stats.json` - All metrics with metadata (Cache-Control: max-age=1)
- `/api/v1/stats.schema.json` - Dynamically generated JSON Schema
- `/api/v1/health.json` - Health check
- `/`, `/api`, `/api/v1` - Redirect chain to stats endpoint
- CORS enabled for all origins

## Testing

Go unit tests cover the metrics, API, and sources packages. Run with `go-toolchain` (handles mod tidy, vet, test, coverage, and build).

BATS integration tests run against the live container. They validate:
- Health endpoint response
- Stats response structure (schema link, sampling metadata, metrics)
- CPU metric fields and value types
- Redirect chain behavior

Reference JSON files in `tests/` document the expected response shapes.

## Docker Notes

Multi-stage build: Go 1.22 builder with `CGO_ENABLED=1` and `-tags gpu` (required for NVML), then NVIDIA CUDA 12.6.3 base runtime.

Container mounts `/proc` and `/mnt/user` as read-only at `/host/` prefix. The `HOST_PROC` environment variable points to `/host/proc`.

GPU access uses `docker-compose.override.yml` which adds the NVIDIA device reservation. CI removes this file before starting the container since GitHub Actions runners don't have NVIDIA drivers.

Memory limit is 64 MiB; typical usage is ~3.5 MiB.

## CI/CD

Two GitHub Actions workflows run on every push:
- `.github/workflows/go.yml` — Go unit tests via `go-toolchain` (vet, test, coverage, build)
- `.github/workflows/ci.yml` — Docker build + BATS integration tests; on `go-rewrite` branch, publishes to GHCR with SHA and `latest` tags
