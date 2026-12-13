# Traffic Control (internal/component/traffic)

Owns Ze's backend-agnostic traffic-control (QoS) data model, YANG schema, configuration parser, `Backend` and verifier registries, per-OS default backend selection, RADIUS `Filter-Id` rate parsing, 1-second qdisc/class metrics poller, and CLI/daemon `show traffic-control` commands. Does not implement Linux `tc`/netlink or VPP policer programming, which live under `internal/plugins/traffic`.

## Primary design document (read first)

- `docs/architecture/traffic/README.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/forwarding.md` | Pluggable backend registry, exact-or-reject verifier rules, and tc ownership |
| `docs/architecture/traffic/fw-7-traffic-vpp.md` | VPP traffic-control backend contract and exact-or-reject policy |
| `docs/architecture/traffic/fw-7b-backend-hardening.md` | Backend context propagation and testing seams |
| `docs/architecture/traffic/tc-original-qdisc-restore.md` | Persisting and restoring an interface's original root tc qdisc |
| `docs/architecture/l2tp/bng-1-radius-attributes.md` | RADIUS `Filter-Id` rate syntax parsed by `filterid_rate.go` |
| `docs/architecture/decisions/001-pull-model-metrics.md` | Push-model `metrics.Registry` contract for qdisc/class metrics polling |
| `docs/architecture/api/commands.md` | Daemon `show` RPC registration and answer shapes |
| `docs/architecture/core-design.md` | Section 14a/14b backend split and `ze:backend` commit-time capability gate |
| `docs/guide/traffic-control.md` | Operator `traffic-control { }` configuration and show output guide |
| `features/traffic-control-lifecycle.md` | Feature contract for traffic-control lifecycle and telemetry |
| `ai/rules/config.md` | YANG schema and configuration validation rules |

## Packages here

- `.` (`internal/component/traffic`) -- Backend-agnostic qdisc/class/filter data model, YANG config parser, `Backend` and verifier registries, per-OS default backend selector, RADIUS `Filter-Id` rate parser, and qdisc/class metrics poller
- `cli` -- Offline `ze traffic` subcommand for inspecting tc qdisc, class, and filter state
- `cmd` -- Daemon `show` RPC registration and CLI formatting helpers (`FormatQoS`, `FormatQoSMap`)
- `yang` -- Compiled `ze-traffic-control-conf.yang` schema registration
