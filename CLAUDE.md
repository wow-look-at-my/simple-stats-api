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

This is a Fastify-based system metrics API that collects hardware stats from Linux `/proc`, `/sys`, and NVIDIA NVML, exposing them as JSON with rich metadata (history, averages, standard deviation, ranges).

### Metric Source Pattern

New metric sources are created by extending `MetricSource` in `src/metric_sources/`:

```typescript
class MySource extends MetricSource {
  private myMetric = this.variable("category/name", ValueType.Percent, [0, 100]);

  async update() {
    this.myMetric.updateValue(someValue);
  }
}
MetricSource.register(new MySource());
```

- `variable()` creates metrics that change over time (tracks history, avg, stddev)
- `constant()` creates metrics that never change (like total RAM)
- Paths use `/` separators and support arrays via numeric indices (e.g., `gpu/0/memory`)
- Sources are imported in `src/metric_sources/index.ts`

### Metric Types

- `ValueType.Percent`, `Bytes`, `Time`, `Count`
- `rangePossible` defines min/max bounds; if set, `percent` is auto-calculated
- History is a circular buffer (300 samples at 1-second intervals)

### API Endpoints

- `/api/v1/stats.json` - All metrics with metadata (Cache-Control: max-age=1)
- `/api/v1/stats.schema.json` - Dynamically generated JSON Schema
- `/api/v1/health.json` - Health check
- `/`, `/api`, `/api/v1` - Redirect chain to stats endpoint
- CORS enabled for all origins

## Testing

BATS integration tests run against the live container. They validate:
- Health and schema endpoints
- Stats response structure (schema link, sampling metadata, metrics)
- CPU metric fields and value types
- That the live schema covers every category the live response returns
- Redirect chain, 404, and CORS behavior

## Docker Notes

Container mounts `/proc` and `/mnt/user` as read-only at `/host/` prefix. GPU access requires NVIDIA runtime. The `HOST_PROC` environment variable points to `/host/proc`.
