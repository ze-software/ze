# Traffic Feature Signals (internal/component/trafficfeature)

Owns the neutral per-entity traffic feature extraction layer subscribed to `observation.Feed`: computes domain-neutral measurements (fan-out, fan-in, out/in ratio, destination-port and per-source entropy, new-peer, rare port/protocol, coarse beaconing, and publisher-supplied `SrcAS`) across source-address, destination-address, and destination-port axes, plus `show traffic feature` commands. Does not apply attack or anomaly verdicts or mitigation responses (`internal/plugins/anomaly`, `internal/plugins/ddos`).

## Primary design document (read first)

- `docs/architecture/traffic/traffic-analysis-layers.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and component-boundary contracts |
| `ai/doors/forwarding.md` | Traffic observation layer boundaries and dataplane contracts |
| `docs/architecture/observation-feed.md` | `observation.Feed` 5-tuple stream contract and `SrcAS` attribution |
| `docs/architecture/traffic/traffic-usage-monitor.md` | Sibling `trafficstat` aggregation layer and shared consumer model |
| `docs/architecture/api/commands.md` | Command registration and JSON answer shapes for `show traffic feature` |
| `docs/guide/anomaly.md` | Downstream anomaly detection usage of neutral feature snapshots |
| `features/traffic-feature-signals.md` | Feature contract for neutral per-entity traffic signals |
| `ai/digests/observation-telemetry.md` | Observation feed and telemetry data flow |

## Packages here

- `.` (`internal/component/trafficfeature`) -- `observation.Feed` subscriber, three-axis (`src`, `dst`, `port`) feature aggregator, cardinality bounds, and `Snapshot` API
- `cmd` -- Daemon `show traffic feature` RPC handler and tabular/JSON output formatting
- `cmd/yang` -- Compiled `ze-traffic-feature-cmd.yang` command schema registration
