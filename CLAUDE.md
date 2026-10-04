# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
go-toolchain                       # mod tidy, vet, unit tests, build, then the dats suite
dats test dats                     # the API suite alone, against build/stats-api
```

The server listens on port 3847 by default. The dats suite starts the built binary itself, on a private port per test. No container is needed to build or test. The default branch publishes the binary to buildhost through go-toolchain's autorelease.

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

Go unit tests cover the metrics, API, and sources packages. Run with `go-toolchain` (handles mod tidy, vet, test, coverage, and build).

`api/tree_test.go` renders the data and the schema from one tree and walks the
response against it, so a category that appears in one and not the other fails the
build (the schema closes objects with `additionalProperties: false`).

`dats/api.dats` is the HTTP contract. It covers health, the schema, the sampling block, every host category's fields and value types, and the schema covering every category the response returns. It also covers redirects, 404, CORS, the `history` cap, and the containers category being absent without a daemon socket. Each test runs `dats/with-server.sh <port> '<command>'`. That script starts `build/stats-api` on the port with `SAMPLE_INTERVAL=0.2`, waits for health, runs the command with `BASE_URL` set, and stops the server. Give every new test its own port. The suite is sandboxed with `network: false`. A test can only reach its own loopback server. Container metrics cannot be exercised there: that path is the fake-daemon unit test in `internal/sources/containers_test.go`.

BATS integration tests run against the live container. They validate:
- Health and schema endpoints
- Stats response structure (schema link, sampling metadata, metrics)
- CPU metric fields and value types
- That the live schema covers every category the live response returns
- Redirect chain, 404, and CORS behavior

## Docker Notes

Container mounts `/proc`, `/mnt/user` and the Docker socket as read-only at `/host/` prefix. GPU access requires NVIDIA runtime. The `HOST_PROC` environment variable points to `/host/proc`.

GPU access uses `docker-compose.override.yml` which adds the NVIDIA device reservation. Memory limit is 64 MiB.

## CI/CD

One workflow, `.github/workflows/go.yml`, runs `go-toolchain` on every push: vet, unit tests with coverage, the build, and the dats suite. Locally: `go-toolchain`. On the default branch go-toolchain's autorelease publishes the binary to buildhost.
`go.yml`'s permissions block is load-bearing and must stay exactly as written: go-toolchain hard-fails without `contents: write` (dependency-graph
submission), `deployments: write` + `artifact-metadata: write` (it registers each buildhost publish as a GitHub Deployment and on the org's linked
artifacts page), or `checks: read` + `actions: read` (its all-builds guard).
