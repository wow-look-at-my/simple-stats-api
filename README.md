# simple-stats-api

A lightweight Go-based system metrics API that collects hardware stats from Linux systems and exposes them as JSON. Monitors CPU, RAM, disk, GPU (NVIDIA), and its own memory usage, with built-in history tracking, averages, standard deviation, and range metadata.

Runs in Docker with a ~3.5 MiB memory footprint.

## Quick Start

Requires [Docker](https://docs.docker.com/get-docker/) and [just](https://github.com/casey/just).

```bash
just up      # Build, start, and test
```

The API is available at `http://localhost:3847`.

## API

### Endpoints

| Endpoint | Description |
|---|---|
| `GET /api/v1/stats.json` | All metrics with metadata |
| `GET /api/v1/stats.schema.json` | JSON Schema for the stats response |
| `GET /api/v1/health.json` | Health check (`{"status":"ok"}`) |

`/` and `/api` redirect to `/api/v1/stats.json`.

### Response Format

```jsonc
{
  "$schema": "http://localhost:3847/api/v1/stats.schema.json",
  "sampling": {
    "intervalSeconds": 1,
    "maxHistorySize": 300,
    "lastSampleTime": "2025-01-15T12:00:00Z"
  },
  "metrics": {
    "cpu": {
      "percent": {
        "value": 12.5,
        "valueType": "percent",
        "rangePossible": [0, 800],
        "rangeObserved": [2.1, 45.3],
        "percent": 1.5625,
        "history": [12.5, 11.8, 13.2],
        "avg": 12.5,
        "stddev": 0.7
      }
    },
    "ram": { "percent": { }, "used": { }, "total": { } },
    "disk": { "percent": { }, "used": { }, "total": { }, "io": { } },
    "gpu": [{ "utilization": { }, "vram": { }, "temperature": { }, "fan_speed": { } }],
    "self": { "heap_alloc": { }, "alloc": { } }
  }
}
```

Each metric object contains:

| Field | Description |
|---|---|
| `value` | Current value |
| `valueType` | One of `percent`, `bytes`, `time`, `count` |
| `rangePossible` | `[min, max]` bounds (if applicable) |
| `rangeObserved` | `[min, max]` seen in history |
| `percent` | Value as percentage of `rangePossible` (if set) |
| `history` | Array of up to 300 samples (1-second intervals, newest first) |
| `avg` | Mean of history |
| `stddev` | Population standard deviation of history |

### CORS

All origins, methods, and headers are allowed.

### Caching

`Cache-Control: max-age=1` on the stats endpoint.

## Metrics

| Path | Type | Description |
|---|---|---|
| `cpu/percent` | percent | Aggregate CPU usage across all cores |
| `ram/percent` | percent | Memory usage percentage |
| `ram/used` | bytes | Used memory (MemTotal - MemAvailable) |
| `ram/total` | bytes | Total memory (constant) |
| `disk/percent` | percent | Filesystem usage percentage |
| `disk/used` | bytes | Used disk space |
| `disk/total` | bytes | Total disk space (constant) |
| `disk/io/read_rate` | bytes | Disk read bytes/sec |
| `disk/io/write_rate` | bytes | Disk write bytes/sec |
| `disk/io/read_1m` | bytes | Disk reads over last 60 seconds |
| `disk/io/write_1m` | bytes | Disk writes over last 60 seconds |
| `gpu/{n}/utilization` | percent | GPU core utilization |
| `gpu/{n}/vram` | bytes | GPU VRAM usage |
| `gpu/{n}/temperature` | count | GPU temperature |
| `gpu/{n}/fan_speed` | percent | GPU fan speed |
| `self/heap_alloc` | bytes | Go heap allocation |
| `self/alloc` | bytes | Go total allocation |

GPU metrics are only present when NVIDIA GPUs are detected via NVML.

## Development

### Commands

```bash
just build    # Build Docker container
just up       # Build, test, and deploy
just test     # Run integration tests (requires running container)
just logs     # Follow container logs
just down     # Stop container
```

### Running Tests

**Unit tests** (Go):

```bash
go-toolchain    # Runs mod tidy, vet, tests with coverage, and build
```

**Integration tests** ([bats](https://github.com/bats-core/bats-core)) against the live API:

```bash
just up       # Start the container
just test     # Run tests
```

### Project Structure

```
cmd/stats-api/main.go       # Entry point, graceful shutdown
internal/
  metrics/
    types.go                 # Metric interfaces, ValueType, Range, MetricJSON
    registry.go              # Global metric registry (thread-safe)
    variable.go              # Variable metrics with history tracking
    constant.go              # Immutable metrics
    history.go               # Circular buffer with lazy avg/stddev
  sources/
    manager.go               # Source interface, 1-second tick loop
    cpu.go                   # CPU usage from /proc/stat
    ram.go                   # Memory from /proc/meminfo
    disk.go                  # Filesystem + I/O from /proc/diskstats
    gpu.go                   # NVIDIA GPU via NVML (build tag: gpu)
    gpu_stub.go              # No-op GPU stub (default)
    self.go                  # Go runtime memory stats
  api/
    router.go                # HTTP routing and CORS
    handlers.go              # JSON response builders
    schema.go                # Dynamic JSON Schema generation
tests/
  api.bats                   # Integration tests
  reference-stats.json       # Example stats response
  reference-schema.json      # Example schema response
  reference-health.json      # Example health response
docker-compose.yml           # Build and runtime configuration
justfile                     # Task runner commands
```

## Docker

The container uses a multi-stage build:
1. **Builder**: `golang:1.22` compiles the binary with CGO and `-tags gpu`
2. **Runtime**: `nvidia/cuda:12.6.3-base-ubuntu24.04` for NVML support

### Volumes

| Host | Container | Purpose |
|---|---|---|
| `/proc` | `/host/proc` | System metrics (read-only) |
| `/mnt/user` | `/host/mnt/user` | Disk stats (read-only) |

### Resource Limits

- Memory: 64 MiB limit (typical usage ~3.5 MiB)

### GPU Support

NVIDIA GPU metrics are enabled by default via `docker-compose.override.yml`, which adds the GPU device reservation. The override file contents:

```yaml
services:
  stats-api:
    deploy:
      resources:
        reservations:
          devices:
            - driver: nvidia
              count: all
              capabilities: [gpu]
```

CI removes this file before starting the container since GitHub Actions runners don't have NVIDIA drivers. Without it, the container runs normally but GPU metrics are not collected.

### Environment Variables

| Variable | Default | Description |
|---|---|---|
| `PORT` | `3847` | Server listen port |
| `HOST_PROC` | `/host/proc` | Path to mounted `/proc` |

## CI/CD

Two GitHub Actions workflows run on every push:
- **Go CI** (`go.yml`): Unit tests via `go-toolchain` (vet, test, coverage, build)
- **Docker CI** (`ci.yml`): Docker build + BATS integration tests

On the `go-rewrite` branch, the Docker image is published to GitHub Container Registry (GHCR) tagged with the commit SHA and `latest`.

## License

See repository for license details.
