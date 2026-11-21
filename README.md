# simple-stats-api

A lightweight Go-based system metrics API that collects hardware stats from Linux systems and exposes them as JSON. Monitors CPU (aggregate + per-core), RAM + swap, disk usage + I/O, network throughput, system load + uptime, NVIDIA GPUs, and its own runtime, with built-in history tracking. This is averages, standard deviation, and range metadata.

A single static binary with a ~3.5 MiB memory footprint.

## Quick Start

Every default-branch build is published to [buildhost](https://pazer.build). Install it as a package or fetch the raw binary:

```bash
curl -fsSL https://apt.pazer.build/simple-stats-api/install.sh | sudo sh && sudo apt-get install simple-stats-api
# or
curl -fSL "https://dl.pazer.build/simple-stats-api?os=linux&arch=amd64" -o stats-api && chmod +x stats-api
DISK_PATH=/ ./stats-api
```

The API is available at `http://localhost:3847`. The buildhost binary is built without cgo. GPU metrics come from `nvidia-smi`. The Docker image below mounts it.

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
        "unit": "%",
        "description": "Aggregate CPU usage across all cores",
        "rangePossible": [0, 800],
        "rangeObserved": [2.1, 45.3],
        "percent": 1.5625,
        "history": [11.8, 13.2],
        "avg": 12.5,
        "stddev": 0.7
      },
      "cores": [{ "percent": { } }]
    },
    "ram": { "percent": { }, "used": { }, "total": { }, "swap_used": { }, "swap_total": { } },
    "disk": { "percent": { }, "used": { }, "total": { },
              "io": { "read_rate": { }, "write_rate": { }, "read_1m": { }, "write_1m": { } } },
    "network": { "rx_rate": { }, "tx_rate": { } },
    "system": { "load": { "1m": { }, "1m_per_core": { }, "5m": { }, "15m": { } }, "context_switches": { }, "uptime": { } },
    "gpu": [{ "utilization": { }, "vram": { }, "temperature": { }, "fan_speed": { } }],
    "self": { "heap_alloc": { }, "sys": { }, "goroutines": { } }
  }
}
```

Each metric object contains:

| Field | Description |
|---|---|
| `value` | Current value |
| `valueType` | One of `percent`, `bytes`, `bytes_per_sec`, `seconds`, `celsius`, `count` |
| `unit` | Short unit string derived from `valueType` (e.g. `%`, `B`, `B/s`, `s`) |
| `description` | Human-readable description (omitted when empty) |
| `rangePossible` | `[min, max]` bounds (`null` if unbounded) |
| `rangeObserved` | `[min, max]` over the retained history window |
| `percent` | Value as percentage of `rangePossible` (if set) |
| `history` | Past samples, newest first, **excluding** the current `value` (up to `maxHistorySize - 1`) |
| `avg` | Mean over the retained window (including the current value) |
| `stddev` | Population standard deviation over the retained window |

The full newest-first series is `[value, ...history]`.

### CORS

All origins, methods, and headers are allowed.

### Caching

`Cache-Control: max-age=1` on the stats endpoint.

## Metrics

| Path | Type | Description |
|---|---|---|
| `cpu/percent` | percent | Aggregate CPU usage across all cores (0..cores*100) |
| `cpu/cores/{n}/percent` | percent | Per-core CPU usage (0..100) |
| `ram/percent` | percent | Memory usage percentage |
| `ram/used` | bytes | Used memory (MemTotal - MemAvailable) |
| `ram/total` | bytes | Total memory (constant) |
| `ram/swap_used` | bytes | Used swap (SwapTotal - SwapFree) |
| `ram/swap_total` | bytes | Total swap (constant) |
| `disk/percent` | percent | Filesystem usage percentage |
| `disk/used` | bytes | Used disk space (total minus free, so root-reserved blocks count as used) |
| `disk/total` | bytes | Total disk space (constant) |
| `disk/io/read_rate` | bytes_per_sec | Disk read throughput |
| `disk/io/write_rate` | bytes_per_sec | Disk write throughput |
| `disk/io/read_1m` | bytes | Bytes read over the last 60 seconds |
| `disk/io/write_1m` | bytes | Bytes written over the last 60 seconds |
| `network/rx_rate` | bytes_per_sec | Network receive throughput of the network that owns `HOST_PROC`. A container with the host `/proc` mounted reports the host |
| `network/tx_rate` | bytes_per_sec | Network transmit throughput |
| `system/load/{1m,5m,15m}` | count | Load average |
| `system/load/1m_per_core` | count | 1-minute load divided by the core count. Above 1, tasks wait for a CPU |
| `system/context_switches` | per_sec | Context switches per second, from `ctxt` in `/proc/stat` |
| `system/procs_running` | count | Tasks that wanted a CPU at the sample, this reader included |
| `cpu/count` | count | Logical CPUs. `cpu/percent` reaches 100 per CPU |
| `system/uptime` | seconds | Time since boot |
| `gpu/{n}/utilization` | percent | GPU core utilization |
| `gpu/{n}/vram` | bytes | GPU VRAM usage |
| `gpu/{n}/temperature` | celsius | GPU temperature |
| `gpu/{n}/fan_speed` | percent | GPU fan speed |
| `docker/containers` | count | Running containers reported by the Docker daemon |
| `docker/disk/used` | bytes | Used space on the filesystem at `DOCKER_ROOT_PATH` (total minus free) |
| `docker/disk/total` | bytes | Capacity of the filesystem at `DOCKER_ROOT_PATH` |
| `docker/disk/percent` | percent | Usage percentage of the filesystem at `DOCKER_ROOT_PATH` |
| `docker/volumes` | count | Volumes under `DOCKER_ROOT_PATH/volumes` |
| `docker/volume_scan` | seconds | Time the most recent volume sizing took |
| `volumes/{name}/used` | bytes | Disk space a volume takes: the dataset's own usage when the volume is a ZFS dataset, else a `du -s` walk. Target refresh: `VOLUME_DISK_INTERVAL` |
| `containers/{name}/cpu/percent` | percent | Container CPU usage across all host cores (0..cores*100) |
| `containers/{name}/ram/used` | bytes | Container memory in use, excluding page cache |
| `containers/{name}/ram/percent` | percent | Container memory as a share of its limit |
| `containers/{name}/pids` | count | Processes in the container |
| `containers/{name}/network/{rx_rate,tx_rate}` | bytes_per_sec | Container network throughput |
| `containers/{name}/disk/io/{read_rate,write_rate}` | bytes_per_sec | Container block device throughput |
| `containers/{name}/disk/used` | bytes | Container writable-layer size (`SizeRw`), refreshed every `CONTAINER_DISK_INTERVAL` |
| `containers/{name}/gpu/utilization` | percent | GPU utilization of the container's processes |
| `containers/{name}/gpu/vram` | bytes | GPU memory held by the container's processes |
| `self/heap_alloc` | bytes | Live heap memory in use |
| `self/sys` | bytes | Total memory obtained from the OS |
| `self/goroutines` | count | Number of running goroutines |

GPU metrics show only when `nvidia-smi` reports NVIDIA GPUs at startup. Disk and network metrics require Linux. Numeric path segments (`cpu/cores/0`, `gpu/0`) become JSON arrays.

Container metrics come from the Docker Engine API over `DOCKER_SOCKET`. The category is absent when the socket is not there. A container's metrics show while it runs and go away when it stops. Per-container GPU figures come from `nvidia-smi`. A container gets them only when `nvidia-smi` attributes GPU work to its processes. A container whose name is all digits is skipped and logged, because the response tree reads a numeric segment as an array index.

`containers/{name}/disk/used` appears after the first size refresh, and only for a container the daemon reports a `SizeRw` for. `docker/disk/*` is absent unless `DOCKER_ROOT_PATH` is set and readable. The same holds for `volumes` and `docker/volumes`. A walk reads the volumes in parallel and counts a hard-linked file once.

`GET /api/v1/stats.json?history=N` caps every metric's `history` array at N samples. A client that polls every second uses `history=0` for the current values alone.

`?categories=cpu,ram,disk,network,gpu` keeps only those top-level categories. A host with many containers otherwise sends the whole `containers` tree on every read.

A metric the host cannot report is **left out** of the response rather than sent as `0`. This is an absent `ram/total` or `gpu/0/fan_speed` means "not measurable here", not "zero". Read the schema endpoint to see what the running instance actually exposes.

## Go library: `client`

A Go program that reads stats-api imports `github.com/wow-look-at-my/simple-stats-api/client` instead of declaring its own structs. The server encodes the same types. The ends cannot drift.

```go
c := client.New("http://localhost:3847", nil)
snap, err := c.Fetch(ctx, client.Options{Categories: []string{"cpu", "containers"}})
busy, ok := snap.Value(client.CPUPercent)           // ok is false when the host cannot measure it
for _, name := range snap.Names(client.ContainersPrefix) {
	ram := snap.ValuePtr(client.Container(name).RAMUsed) // nil, never 0, when absent
}
```

`Fetch` turns the nested tree back into flat paths. The path constants and builders (`client.CPUPercent`, `client.Container(name)`, `client.VolumeUsed(name)`) are the names the server registers its metrics under. `Options.History` is zero by default. A poller gets current values only.

## Go library: `hoststats`

A program that wants the host metrics without a server imports `github.com/wow-look-at-my/simple-stats-api/hoststats`. It runs the CPU, RAM, network and system sources in-process. `Snapshot` returns the same `*client.Snapshot` that `Fetch` does, so a reader can switch between the two.

```go
s, err := hoststats.Start(hoststats.Options{Logf: myLog}) // nil Logf discards the lines
defer s.Close()
busy, ok := s.Snapshot(0).Value(client.CPUPercent)        // rates need a second sample
```

## Go library: `cpusample`

A scheduler that needs CPU readings imports `github.com/wow-look-at-my/simple-stats-api/cpusample` instead of reading `/proc` itself. [go-jobserver](https://github.com/wow-look-at-my/go-jobserver) does. `Sampler.Sample(roots)` returns one `Reading`: the host's busy CPUs, CPU count and runnable tasks, and the CPU of each process tree in `roots`.

- `NewSampler()` reads this host: `/proc/stat` and the process table (`/proc`, or `ps` where there is no `/proc`).
- `NewRemoteSampler(url)` reads the host load from a running stats-api instead, through `client`, so a scheduler and a dashboard show the same numbers. Process trees still come from the caller's host, because a PID only means something in the caller's PID namespace.

## Development

### Build and test

```bash
go-toolchain                       # mod tidy, vet, unit tests with coverage, build, then the dats suite
dats test dats                     # the API suite alone, against build/stats-api
```

The API suite in `dats/api.dats` starts the built binary on a private port per test and checks the HTTP contract with `curl` and `jq`. No container is involved. Container metrics need a Docker daemon, which a sandboxed test never has. The fake-daemon unit test in `internal/sources` covers that path.
### Project Structure

```
cmd/stats-api/main.go       # Entry point, config, graceful shutdown
internal/
  metrics/
    types.go                 # Metric interface, ValueType + units, Range, MetricJSON
    registry.go              # Per-instance registry + Config (NewVariable/NewConstant)
    variable.go              # Variable metrics with history tracking
    constant.go              # Immutable metrics
    history.go               # Ring buffer; avg/stddev/min/max computed on read
  sources/
    manager.go               # Source interface, tick loop
    rate.go                  # Byte counters -> per-second rates
    cpu.go                   # Aggregate + per-core CPU from /proc/stat
    ram.go                   # Memory + swap from /proc/meminfo
    disk.go / disk_stub.go   # Filesystem + I/O from /proc/diskstats (Linux only)
    network.go               # Network throughput from /proc/net/dev
    system.go                # Load average, context switches + uptime from /proc
    smi_stream.go            # Long-running nvidia-smi children
    gpu.go                   # NVIDIA GPU via a looping nvidia-smi query
    gpu_pmon.go              # Per-process GPU use via nvidia-smi
    docker.go                # Docker Engine API client over the unix socket
    containers.go            # Per-container metrics, reconciled every tick
    self.go                  # Go runtime stats
  api/
    router.go                # HTTP routing and CORS
    handlers.go              # Stats/health handlers (registry-injected)
    schema.go                # Dynamic JSON Schema generation
    tree.go                  # Shared flat->nested tree (renders data + schema)
dats/
  api.dats                   # HTTP contract tests against the built binary
  with-server.sh             # starts the binary on a port for one test
Dockerfile                   # The published image: ubuntu plus the binary CI built
docker-compose.yml           # GPU-capable runtime configuration
deploy/                      # Seccomp profile and the filtered Docker socket proxy
```

## Docker (GPU deployment)

CI publishes the image to buildhost as `oci.pazer.build/simple-stats-api`, after the build passes. It is `ubuntu:24.04` plus the tested binary. The NVIDIA hook mounts `nvidia-smi` into it. Ubuntu supplies the glibc that `nvidia-smi` needs. buildhost's synthesized `simple-stats-api/stats-api` image has no glibc. That image reports no GPU metrics.

### Volumes

| Host | Container | Purpose |
|---|---|---|
| `/proc` | `/host/proc` | System metrics (read-only) |
| `/mnt/user` | `/host/mnt/user` | Disk stats (read-only) |
| `docker-proxy-sock` volume | `/docker-proxy` | Per-container metrics, through the `docker-proxy` service's filtered socket (read-only) |
| `/var/lib/docker` | `/host/var/lib/docker` | Docker data root disk stats (read-only) |

### Privileges

The `stats-api` service drops every default capability. It adds `SYS_NICE`, plus `SYS_ADMIN` and `DAC_READ_SEARCH` for fanotify. The kernel gives filesystem marks no narrower capability than `SYS_ADMIN`, so `deploy/stats-api-seccomp.json` takes the rest of it back. That profile is docker's default without `mount`, `setns`, `unshare`, `bpf`, `ptrace` and xattr writes. It allows `fanotify_init`, `fanotify_mark` and `open_by_handle_at` only with the exact flags `volwatch.go` passes. `deploy/stats-api-seccomp.jq` generates it. A change to those flags has to change there too.

`stats-api` does not mount the real Docker socket. Even a read-only mount of it allows every API call. That is root on the host. The `docker-proxy` service holds the socket. It has no network and no capabilities. `deploy/stats-docker-proxy.conf` answers only the requests `docker.go` makes.

`DAC_READ_SEARCH` still lets the container read any file on its mounted paths.

### Resource Limits

- Memory: 64 MiB limit (typical usage ~3.5 MiB)
- Priority: the server runs at nice -10 so it answers on a loaded host. Compose grants `CAP_SYS_NICE` for this. Without it, the log shows an error and the server runs at normal priority.
- Volume sizes come from threads in the idle CPU and I/O classes. A ZFS dataset volume is one `statfs` call. With `CAP_SYS_ADMIN` and `CAP_DAC_READ_SEARCH`, a fanotify watch per filesystem says which volume changed, and only that volume is walked again (plus once a day). Without them, an inotify watch (one per directory, no capability needed, at most half of the host's `fs.inotify.max_user_watches`) does the same job, and the log names the missing capability. A volume that does not fit the inotify budget, or a host with no watch at all, falls back to one thread. That thread walks each volume in turn. Walks use at most 1/20 of one CPU: after each walk the walker rests several times the CPU time the walk took. A larger volume set makes the sizes older, not the load heavier.
- Container sizes. The daemon walks every writable layer for a size listing, so a listing that took `d` waits at least `20 × d` before the next one.
- Per-container GPU use maps each `nvidia-smi` PID to its container through `HOST_PROC/<pid>/cgroup`. A tick starts no process in the daemon.

### GPU Support

`docker-compose.yml` reserves the GPU under `deploy.resources.reservations.devices`. On a host without NVIDIA drivers, remove that reservation. The container then runs normally but collects no GPU metrics.

### Environment Variables

| Variable | Default | Description |
|---|---|---|
| `PORT` | `3847` | Server listen port |
| `HOST_PROC` | `/proc` (compose sets `/host/proc`) | Path to mounted `/proc` |
| `DISK_PATH` | `/host/mnt/user` (falls back to `/mnt/user`) | Filesystem to report usage for |
| `DOCKER_SOCKET` | `/var/run/docker.sock` | Docker daemon socket for per-container metrics |
| `DOCKER_ROOT_PATH` | unset (compose sets `/host/var/lib/docker`) | Docker data root to report `docker/disk/*` for |
| `CONTAINER_DISK_INTERVAL` | `300` | Shortest seconds between container size refreshes; a slow listing makes it wait longer (accepts fractions) |
| `VOLUME_DISK_INTERVAL` | `300` | Target seconds between two sizings of one volume; a long queue makes it wait longer (accepts fractions) |
| `SAMPLE_INTERVAL` | `1` | Seconds between sample ticks (accepts fractions) |
| `HISTORY_SIZE` | `300` | Samples retained per metric |

`SAMPLE_INTERVAL`, `HISTORY_SIZE`, `CONTAINER_DISK_INTERVAL` and `VOLUME_DISK_INTERVAL` must be positive numbers. A set-but-unusable value stops startup rather than silently reverting to the default.

## CI/CD

One GitHub Actions workflow, `go.yml`, runs `go-toolchain` on every push: vet, unit tests with coverage, the build, and the dats suite. On the default branch it also publishes the binary to buildhost (autorelease), which is where the Quick Start downloads come from.

## License

See repository for license details.
