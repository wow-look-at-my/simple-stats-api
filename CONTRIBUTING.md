# Contributing

## Prerequisites

- [Docker](https://docs.docker.com/get-docker/) and Docker Compose
- [just](https://github.com/casey/just) command runner
- [bats](https://github.com/bats-core/bats-core) for running tests
- [jq](https://jqlang.github.io/jq/) (used by tests)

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

1. Create a new file in `internal/sources/` (e.g., `network.go`)
2. Implement the `Source` interface:
   - `Update(ctx context.Context) error` - called every second
   - `Close() error` - cleanup on shutdown
3. Register metrics in the constructor using the global registry
4. Register the source in `cmd/stats-api/main.go`

### Metric naming conventions

- Use `/` to separate category from metric name: `category/name`
- Use lowercase with underscores: `disk/io/read_rate`
- Numeric path segments create JSON arrays: `gpu/0/utilization` becomes `gpu[0].utilization`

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
| `ValueTypeTime` | Durations |
| `ValueTypeCount` | Counts, temperatures, other numeric values |

## Testing

Tests are integration tests that validate the live API. To add a test:

1. Edit `tests/api.bats`
2. Follow the existing pattern using `curl` and `jq`
3. Run with `just test`

If your changes affect the response structure, update the reference JSON files in `tests/`.

## Code Style

- Standard Go formatting (`gofmt`)
- No external dependencies beyond `go-nvml` unless necessary
- Thread safety: use `sync.RWMutex` for shared state
- Read system data from `/proc` using the `HOST_PROC` environment variable path
