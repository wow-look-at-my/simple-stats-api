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
    cpu.go, ram.go, disk.go, gpu.go, self.go
  api/                    # HTTP layer
    router.go, handlers.go, schema.go
```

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

### Metric Types

- `ValueTypePercent`, `ValueTypeBytes`, `ValueTypeTime`, `ValueTypeCount`
- `RangePossible` defines min/max bounds; if set, `percent` is auto-calculated
- History is a circular buffer (300 samples at 1-second intervals)

### API Endpoints

- `/api/v1/stats.json` - All metrics with metadata
- `/api/v1/stats.schema.json` - JSON Schema for validation
- `/api/v1/health.json` - Health check

## Docker Notes

Container mounts `/proc` and `/mnt/user` as read-only at `/host/` prefix. GPU access requires NVIDIA runtime. The `HOST_PROC` environment variable points to `/host/proc`.

Memory limit is 32 MiB; typical usage is ~3.5 MiB (11%).
