# BGP Healthcheck Plugin (`internal/component/bgp/plugins/healthcheck`)

Owns the `bgp-healthcheck` plugin: shell-command probe execution, rise/fall health state machine, optional loopback IP setup via `iface`, lifecycle hooks, and BGP route control dispatched to `bgp-watchdog` with per-state MED overrides. Does not own watchdog route pool storage or BGP announcement dispatch (`internal/component/bgp/plugins/watchdog/`) or interface netlink programming (`internal/component/iface/`).

## Primary design document (read first)

`docs/architecture/bgp/healthcheck-plugin.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/guide/healthcheck.md` | Operator configuration, metric vs withdraw-on-down modes, and probe lifecycle |
| `docs/architecture/bgp/as112-coordination.md` | Watchdog coordination layering and subprocess environment traps |
| `docs/architecture/rib-transition.md` | Watchdog plugin ownership and initial announcement semantics |
| `docs/architecture/api/commands.md` | `show bgp healthcheck` and `clear bgp healthcheck` answer shapes and pipe declarations |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback transaction contract for probe reconciliation |
| `docs/architecture/doctor-and-health-checks.md` | Config and runtime doctor checks and diagnostic code registration |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |

## Packages here

- `.` — `bgp-healthcheck` plugin runtime, probe runner, rise/fall FSM, hook execution, interface IP management, config transactions, show/clear commands, and doctor checks.
- `yang` — Embedded compiled YANG schema for `bgp healthcheck` configuration and operational commands.
