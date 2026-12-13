# BGP Watchdog Plugin (`internal/component/bgp/plugins/watchdog`)

Owns the `bgp-watchdog` plugin: named watchdog route pools collected from BGP `update` blocks and ExaBGP `give` commands, initial withdraw/announce state tracking, selective replay on peer-up, `request bgp watchdog announce`/`withdraw`/`give` RPC handlers (including per-dispatch MED overrides), participant-exit cleanup for given routes, config reload reconciliation, and doctor checks. Does not own service health probes (`internal/component/bgp/plugins/healthcheck/`), AS112 DNS health signals (`internal/plugins/as112/`), or BGP wire UPDATE dispatch (`internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/bgp/as112-coordination.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/rib-transition.md` | Watchdog initial announcement state semantics and extraction from the BGP reactor |
| `docs/architecture/bgp/healthcheck-plugin.md` | How `bgp-healthcheck` drives watchdog announce/withdraw and per-state MED overrides |
| `docs/architecture/exabgp-bridge.md` | ExaBGP `watchdog <name>` route handoff (`give`) and `bus:participant-exit` cleanup rules |
| `docs/architecture/api/commands.md` | `request bgp watchdog` proxy command declarations |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback preserving runtime announce state across reloads |
| `docs/architecture/doctor-and-health-checks.md` | Config and runtime doctor checks (`bgp-watchdog-runtime`) and diagnostic codes |
| `docs/guide/healthcheck.md` | Operator configuration for watchdog groups and healthcheck integration |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |

## Packages here

- `.` — `bgp-watchdog` plugin runtime, watchdog route pools, config parsing and reload transactions, ExaBGP given-route tracking, request RPC handlers, and doctor checks.
- `yang` — Embedded compiled YANG schema for `bgp watchdog` operational commands.
