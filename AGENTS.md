# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
go-toolchain                       # mod tidy, vet, unit tests, build, then the dats suite
dats test dats                     # the API suite alone, against build/stats-api
```

The server listens on port 3847 by default. The dats suite starts the built binary itself, on a private port per test. No container is needed to build or test. The default branch publishes the binary to buildhost through go-toolchain's autorelease.

## Architecture

Go-based system metrics API that collects hardware stats from Linux `/proc`, `/sys`, and `nvidia-smi`, exposing them as JSON with rich metadata (history, averages, standard deviation, ranges).

No cgo. GPU stats come from `nvidia-smi`, because go-toolchain type-checks for a target without cgo. The runtime dependencies are `go-containers` and `go-fs-tree-fast`, which walks volumes on idle-priority threads (`stretchr/testify` is test-only).

### Project Structure

```
cmd/stats-api/main.go     # Entry point, env config, graceful shutdown
client/                   # PUBLIC library: the stats.json wire types, metric paths and a Fetch that flattens the tree
hoststats/                # PUBLIC library: the host sources in-process; Snapshot has the shape client.Fetch returns
cpusample/                # PUBLIC library: host load + process-tree CPU for schedulers (go-jobserver imports it)
  sampler.go              # Sampler.Sample(roots) -> Reading; process table from /proc or ps
  host.go                 # HostReader: /proc/stat counters -> busy CPUs, CPU count, runnable
  remote.go               # HostReader over a running stats-api's stats.json
internal/
  metrics/                # Core metrics framework
    types.go              # Metric, ValueType (+Unit), Range, MetricJSON
    registry.go           # Per-instance Registry + Config (NewVariable/NewConstant)
    variable.go           # VariableMetric with history
    constant.go           # ConstantMetric (immutable)
    history.go            # Ring buffer; avg/stddev/min/max computed on read
  sources/                # Metric collectors
    manager.go            # Source interface, tick loop
    rate.go               # rateTracker: byte counters -> per-second rates
    cpu.go, ram.go, network.go, system.go, self.go
    disk.go, disk_stub.go # Filesystem + I/O (//go:build linux / !linux)
    smi_stream.go         # Long-running nvidia-smi children, restarted after a fixed delay
    gpu.go                # GPU via a looping nvidia-smi --query-gpu
    gpu_pmon.go           # Per-process GPU use: looping compute-apps query + pmon; feeds containers
    docker.go             # Docker Engine API client over the unix socket (stdlib only)
    containers.go         # containers/<name>/* and docker/containers, reconciled per tick
    docker_disk.go, docker_disk_stub.go # docker/disk/* statfs of DOCKER_ROOT_PATH (//go:build linux / !linux)
    volsource.go, volumes_stub.go # volumes/<name>/used: idle-priority scheduler, most overdue volume first; ZFS statfs, else a walk
    volwatch.go           # fanotify superblock watch: which volume changed (needs CAP_SYS_ADMIN + CAP_DAC_READ_SEARCH)
    volinotify.go         # inotify per-directory watch when fanotify is denied; uncovered volumes use timed walks
    du.go                 # ZFS dataset check, else a du sum over fstree.Walk (Stat + Background)
  priority/               # Thread CPU + I/O priority: Background (walker) and Raise (server, needs CAP_SYS_NICE)
  api/                    # HTTP layer
    router.go, handlers.go, schema.go
    tree.go               # Shared flat->nested tree (renders data + schema)
dats/                     # HTTP contract tests (org dats runner; go-toolchain's dats phase)
  api.dats                # one server per test through with-server.sh
  with-server.sh          # starts build/stats-api on a port, runs one command, stops it
```

### Key Design Patterns

- **One contract, ends**: `client/` owns the wire types (`Metric`, `Response`, `ValueType`) and every metric path. `internal/metrics` and `internal/api` alias those types, and sources register under `client` path constants. A reader never declares its own copy.
- **No global state**: `main` constructs one `*metrics.Registry` (via `metrics.NewRegistry(cfg)`) and injects it into every source and into the API. This keeps instances and tests isolated -- there is no package-level registry.
- **Thread safety**: an RWMutex guards the registry. Each `VariableMetric` has its own RWMutex. Stats are computed on read with no read-path mutation, so concurrent `/stats.json` requests are race-free.
- **Ring buffer**: `history.go` is a real O(1) ring buffer sized by `Config.HistorySize` (default 300 = 5 min at 1s). `avg`/`stddev`/`rangeObserved` are computed on demand over the retained window. `History()` returns the window newest-first **excluding** the current value.
- **Flat-to-nested conversion**: metrics use flat paths (e.g. `cpu/percent`). `api/tree.go` builds one nested tree per request and renders both the data response and the JSON schema from it (so they cannot drift). Numeric segments (`gpu/0`, `cpu/cores/0`) become arrays.
- **Rates**: I/O and network rates are `bytes_per_sec`, computed from measured elapsed time, so they stay correct if `SAMPLE_INTERVAL` changes. `disk/io/*_1m` aggregates are derived from the rate metric's own history (`VariableMetric.RecentSum`), not a second buffer. Every counter goes through `sources/rate.go`, which drops (and logs) a backwards reading instead of underflowing the uint64 delta.
- **Unique, non-nesting paths**: the registry panics at registration if a path repeats or nests under another (`disk/io` under `disk/io/read_rate`). The response is a tree keyed by path segments. As a result, a collision will silently drop one metric.
- **Unknown is not zero**: a value the host cannot give stays unregistered, and its `Update` returns an error. Examples: unreadable meminfo, a failed statfs, a GPU field that `nvidia-smi` reports as `[N/A]`. Nothing invents a `0`. `Registry.Reported` leaves out a variable metric that has no reading yet.
- **Dynamic metric sets**: containers come and go. `containers.go` registers a container's metrics when it first appears. It calls `Registry.RemovePrefix` when the container stops or the daemon stops answering, because a stale last value reads as a live reading. Removal runs before registration on every tick, because a recreated container keeps its name under a new ID. The container NAME is the path segment, so an all-digit name is skipped (the tree reads a numeric segment as an array index). Per-container GPU use comes from `GPUProcessReader`, which maps `nvidia-smi` host PIDs to containers through `HOST_PROC/<pid>/cgroup` (never a per-tick `docker top`, which forks `ps` in the daemon). A container gets GPU metrics only when `nvidia-smi` attributes work to it. `containers/<name>/disk/used` (`SizeRw`) comes from a background `size=true` listing every `CONTAINER_DISK_INTERVAL`, fed once per refresh. Volume sizes work the same way: a background walk, applied on the next tick. By cost: a walk rests 19× its CPU time, both are paced, a size listing waits 20× its duration.
- **`?history=N`** caps every history array in the response. Pollers use `history=0`.
- **`?categories=cpu,ram`** keeps only the named top-level categories, so a reader of host gauges skips the per-container tree. An empty filter is a 400.
- **No process per tick**: `nvidia-smi` runs one time at startup to find the GPUs. After that, three long-running children stream every reading, and a tick reads their newest rows. Never add a per-tick `exec`.
- **Optional GPU / OS portability**: GPU metrics register only when `nvidia-smi` answers at startup. `disk.go` is `//go:build linux`, with a stub for other targets.

### Adding New Metric Sources

Implement the `Source` interface in `internal/sources/`. The constructor takes the registry and creates+registers metrics via `reg.NewVariable` / `reg.NewConstant`:

```go
type MySource struct {
    myMetric *metrics.VariableMetric
}

func NewMySource(reg *metrics.Registry) *MySource {
    return &MySource{
        myMetric: reg.NewVariable("category/name", metrics.ValueTypePercent, &metrics.Range{0, 100}).
            WithDescription("What this measures"),
    }
}

func (s *MySource) Update(ctx context.Context) error {
    s.myMetric.UpdateValue(someValue)
    return nil
}

func (s *MySource) Close() error { return nil }
```

Register in `cmd/stats-api/main.go`: `manager.Register(sources.NewMySource(reg))`. For values that never change, use `reg.NewConstant(...)`.

### Metric Types

- `ValueTypePercent`, `ValueTypeBytes`, `ValueTypeBytesPerSec`, `ValueTypeSeconds`, `ValueTypeCelsius`, `ValueTypeCount`, `ValueTypePerSec` (see `AllValueTypes`. Each maps to a short `unit` via `ValueType.Unit()`)
- `RangePossible` defines min/max bounds. If set, `percent` is auto-calculated
- History size and tick interval come from `metrics.Config` (env: `HISTORY_SIZE`, `SAMPLE_INTERVAL`)

### API Endpoints

- `/api/v1/stats.json` - All metrics with metadata (Cache-Control: max-age=1)
- `/api/v1/stats.schema.json` - Dynamically generated JSON Schema
- `/api/v1/health.json` - Health check
- `/`, `/api`, `/api/v1` - Redirect chain to stats endpoint
- CORS enabled for all origins

## Testing

Go unit tests cover the metrics, API, and sources packages. Run with `go-toolchain` (handles mod tidy, vet, test, coverage, and build).

`api/tree_test.go` renders the data and the schema from one tree. It walks the response against it, so a category that appears in one and not the other fails the build (the schema closes objects with `additionalProperties: false`).

`dats/api.dats` is the HTTP contract. It covers health, the schema, the sampling block, every host category's fields and value types, and the schema covering every category the response returns. It also covers redirects, 404, CORS, the `history` cap, and the containers category being absent without a daemon socket. Each test runs `dats/with-server.sh <port> '<command>'`. That script starts `build/stats-api` on the port with `SAMPLE_INTERVAL=0.2`, waits for health, runs the command with `BASE_URL` set, and stops the server. Give every new test its own port.

The suite is sandboxed with `network: false`. A test can only reach its own loopback server. Container metrics cannot be exercised there: that path is the fake-daemon unit test in `internal/sources/containers_test.go`.

## Docker Notes

`docker-compose.yml` is the GPU-capable deployment of `oci.pazer.build/simple-stats-api`, which CI builds from `Dockerfile`: `ubuntu:24.04` plus the binary go-toolchain just tested. The NVIDIA runtime mounts `nvidia-smi` because of `NVIDIA_DRIVER_CAPABILITIES=utility`, and that `nvidia-smi` needs Ubuntu's glibc. Container mounts `/proc` and `/mnt/user` as read-only at `/host/` prefix. The `HOST_PROC` environment variable points to `/host/proc`.

The real Docker socket stays out of `stats-api`. The `docker-proxy` service holds it and serves a filtered socket at `DOCKER_SOCKET`. A new request in `docker.go` has to be added to `deploy/stats-docker-proxy.conf`, or it gets a 403. The seccomp profile pins the flags `volwatch.go` passes to `fanotify_init`, `fanotify_mark` and `open_by_handle_at`. A change to them has to change `deploy/stats-api-seccomp.jq` and the generated `deploy/stats-api-seccomp.json`. Otherwise the watch fails with EPERM and volumes fall back to timed walks.

`docker-compose.yml` also holds the NVIDIA device reservation. Memory limit is 64 MiB. Typical usage is ~3.5 MiB.

## CI/CD

One workflow, `.github/workflows/go.yml`, runs `go-toolchain` on every push: vet, unit tests with coverage, the build, and the dats suite. Locally: `go-toolchain`. On the default branch go-toolchain's autorelease publishes the binary to buildhost. Its `image` job then builds `Dockerfile` from that run's `build/` and publishes the image, moving `:latest` only on the default branch. `go.yml`'s permissions block is load-bearing. It must stay exactly as written: go-toolchain hard-fails without `contents: write` (dependency-graph submission), `deployments: write` + `artifact-metadata: write` (it registers each buildhost publish as a GitHub Deployment and on the org's linked artifacts page), or `checks: read` + `actions: read` (its all-builds guard).
