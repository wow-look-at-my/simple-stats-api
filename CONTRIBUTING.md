# Contributing

## Prerequisites

- `go-toolchain` (the org build tool. It fetches Go itself)
- [dats](https://github.com/wow-look-at-my/dats), `curl` and `jq` for the API suite
- A C compiler: go-nvml is cgo-only, and vet must reach the `gpu`-tagged files

For the GPU-capable container build: Docker, and an NVIDIA GPU with drivers.

## Development Workflow

1. Make your changes
2. Run `CGO_ENABLED=1 go-toolchain --cgo`: mod tidy, vet, unit tests, the build, then the dats suite
3. Push. CI runs the same command, and the default branch publishes the binary to buildhost.

To run the API suite alone against an existing build:

```bash
dats test dats
```

## Adding a New Metric Source

1. Create a new file in `internal/sources/` (e.g., `temperature.go`)
2. Implement the `Source` interface:
   - `Update(ctx context.Context) error` - called every tick
   - `Close() error` - cleanup on shutdown
3. The constructor takes a `*metrics.Registry` and creates+registers its metrics with `reg.NewVariable(...)` / `reg.NewConstant(...)` (optionally `.WithDescription(...)`)
4. Register the source in `cmd/stats-api/main.go`: `manager.Register(sources.NewMySource(reg))`

There is no global registry: the registry is constructed in `main` and injected, so sources and tests stay isolated.

### Metric naming conventions

- Use `/` to separate category from metric name: `category/name`
- Use lowercase with underscores: `disk/io/read_rate`
- Numeric path segments create JSON arrays: `gpu/0/utilization` becomes `gpu[0].utilization`
- Paths must be unique and must not nest under each other. Registering both `disk/io` and `disk/io/read_rate` panics at startup, because the response tree can only keep one of them

### Choosing metric types

| Type | Use for |
|---|---|
| `VariableMetric` | Values that change over time (updated every tick) |
| `ConstantMetric` | Values set once at startup (e.g., total RAM, disk size) |

### Value types

| ValueType | When to use |
|---|---|
| `ValueTypePercent` | Percentage values (0-100 or 0-N*100 for multi-core) |
| `ValueTypeBytes` | Memory, disk, I/O sizes |
| `ValueTypeBytesPerSec` | Throughput / rates (compute from measured elapsed time) |
| `ValueTypeSeconds` | Durations, uptime |
| `ValueTypeCelsius` | Temperatures |
| `ValueTypeCount` | Counts, load average, other unitless numbers |

The `unit` string in the response is derived automatically from the value type.

## Testing

Go unit tests live next to the code. `dats/api.dats` holds the HTTP contract tests. To add one:

1. Add a test to `dats/api.dats` with a port nobody else in the file uses
2. Run the check through `dats/with-server.sh <port> '<command>'`, which starts the built binary on that port and sets `BASE_URL`
3. Assert on stdout with dats' `outputs` block (list entries are substrings, map entries are regexes by line)
4. Run `dats test dats`

The suite is sandboxed without network. A test can only reach its own server.

## Code Style

- Standard Go formatting (`gofmt`). `go-toolchain` applies it and will rewrite your files
- No runtime dependencies beyond `go-nvml` unless necessary (`testify` is test-only)
- Thread safety: use `sync.RWMutex` for shared state
- Read system data from `/proc` using the `HOST_PROC` environment variable path
- Never report a value you cannot measure. If a reading is unavailable, return an error from `Update` and leave the metric unregistered. A `0` is indistinguishable from a real zero.
