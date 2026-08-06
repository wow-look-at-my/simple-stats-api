# Contributing

## Prerequisites

- [Docker](https://docs.docker.com/get-docker/) and Docker Compose
- [just](https://github.com/casey/just) command runner
- [bats](https://github.com/bats-core/bats-core) for running tests
- [jq](https://jqlang.github.io/jq/) (used by tests)
- `chronic` from [moreutils](https://joeyh.name/code/moreutils/) — `just build` and
  `just test` run through it, so they fail with `chronic: command not found` without it

For local Go development (optional):
- Go 1.22+
- NVIDIA GPU + NVML library (for GPU metrics)

## Development Workflow

1. Make your changes
2. Build and deploy: `just up`
3. Tests run automatically as part of `just up`

To run tests separately against an already-running container:

```bash
just test
```

## Adding a New Metric Source

1. Create a new file in `internal/sources/` (e.g., `temperature.go`)
2. Implement the `Source` interface:
   - `Update(ctx context.Context) error` - called every tick
   - `Close() error` - cleanup on shutdown
3. The constructor takes a `*metrics.Registry` and creates+registers its metrics
   with `reg.NewVariable(...)` / `reg.NewConstant(...)` (optionally `.WithDescription(...)`)
4. Register the source in `cmd/stats-api/main.go`: `manager.Register(sources.NewMySource(reg))`

There is no global registry: the registry is constructed in `main` and injected,
so sources and tests stay isolated.

### Metric naming conventions

- Use `/` to separate category from metric name: `category/name`
- Use lowercase with underscores: `disk/io/read_rate`
- Numeric path segments create JSON arrays: `gpu/0/utilization` becomes `gpu[0].utilization`
- Paths must be unique and must not nest under each other: registering both
  `disk/io` and `disk/io/read_rate` panics at startup, because the response tree
  could only keep one of them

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

Go unit tests live next to the code and run with `go-toolchain` (mod tidy, vet,
tests with coverage, build). Run it before pushing; CI runs the same thing.

`tests/api.bats` holds integration tests that validate the live API. To add one:

1. Edit `tests/api.bats`
2. Follow the existing pattern using `curl` and `jq`
3. Run with `just test` (needs a running container)

If your changes affect the response structure, update the reference JSON files in `tests/`.

## Code Style

- Standard Go formatting (`gofmt`); `go-toolchain` applies it and will rewrite your files
- No runtime dependencies beyond `go-nvml` unless necessary (`testify` is test-only)
- Thread safety: use `sync.RWMutex` for shared state
- Read system data from `/proc` using the `HOST_PROC` environment variable path
- Never report a value you could not measure. If a reading is unavailable, return an
  error from `Update` and leave the metric unregistered — a `0` is indistinguishable
  from a real zero, and constants freeze that lie in for the process's lifetime
