# Traffic Statistics (internal/component/trafficstat)

Owns the shared live traffic aggregation layer between raw collectors and consumers: subscribes lazily (by consumer refcount) to `observation.Feed`, aggregates per-key rolling byte/packet rates over `internal/core/stats.Window`, merges per-interface rates from `iface.ListRates`, exposes `Snapshot` and `SubscribeRates` for detection plugins, and serves `show traffic-stat` and `monitor traffic-stat` commands. Does not own raw packet/flow collection (`internal/plugins/trafficusage`, `internal/plugins/flowexport`) or attack judgment (`internal/plugins/ddos`, `internal/plugins/anomaly`).

## Primary design document (read first)

- `docs/architecture/traffic/traffic-usage-monitor.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and component-boundary contracts |
| `ai/doors/forwarding.md` | Traffic observation placement and `iface` component dependency rules |
| `docs/architecture/traffic/traffic-analysis-layers.md` | Split across `internal/core/stats`, `trafficstat`, and `trafficfeature` |
| `docs/architecture/observation-feed.md` | `observation.Feed` event substrate consumed by `Service` |
| `docs/architecture/traffic/traffic-usage.md` | eBPF TCX byte accounting producer feeding `observation.Feed` |
| `docs/architecture/api/commands.md` | `ze-trafficstat:show-traffic-stat` and `monitor` provider registration |
| `features/traffic-monitor.md` | Feature contract for live traffic usage views and monitoring |
| `ai/digests/observation-telemetry.md` | Observation and telemetry data flow |

## Packages here

- `.` (`internal/component/trafficstat`) -- Refcounted `Service`, `observation.Feed` subscriber, four-map rolling window aggregator, `Snapshot`, and `SubscribeRates` fan-out
- `cmd` -- Daemon `show traffic-stat` and `monitor traffic-stat` RPC handlers, display severity derivation, and CLI/TUI rendering
- `cmd/yang` -- Compiled `ze-traffic-stat-cmd.yang` command schema registration
