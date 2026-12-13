# BGP Performance Benchmarks (`internal/perf`)

Measures BGP UPDATE throughput and route-propagation latency against any BGP device under test (`./le perf send`, `./le perf compare`, `./le perf track`), checks hot-path `allocs/op` ceilings, and renders comparison and trend reports. The `./le perf` launcher wiring lives in `internal/le/perf/`, and containerized multi-DUT benchmark execution lives in `internal/test/perfrunner/`.

## Primary design document (read first)

`docs/architecture/perf-round-3.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide boundaries and zero-allocation encoding contracts |
| `docs/architecture/perf-round-3.md` | Hot-path allocation and lock optimization targets and benchmark methodology |
| `docs/guide/benchmarking.md` | `le perf send`, `compare`, and `track` sender/receiver architecture and workflow |
| `docs/architecture/system-architecture.md` | Action-first `le perf` dispatch and output contracts |
| `docs/architecture/buffer-architecture.md` | Buffer-first encoding patterns exercised by throughput and allocation gates |
| `docs/functional-tests.md` | Allocation-ceiling verification (`allocgate.go`) and stress profiling |
| `ai/rules/performance.md` | Allocation, pooling, and hot-path measurement rules |
| `ai/rules/go-standards.md` | Ze Go conventions and `textbuf` string-building rules |

## Packages here

- `.` (`package perf`) — BGP sender/receiver benchmark harness, route generators, timing metrics, sample history, regression checks, and `allocs/op` ceiling verification.
- `cli` — Action-first CLI subcommands (`send`, `compare`, `track`) and flag dispatch for `le perf`.
- `report` — Human-readable, Markdown, HTML, and trend-history report renderers for benchmark results.
