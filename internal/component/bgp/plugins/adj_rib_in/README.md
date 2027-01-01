# BGP Adj-RIB-In Plugin (`internal/component/bgp/plugins/adj_rib_in`)

Owns the `bgp-adj-rib-in` plugin: per-peer received Adj-RIB-In storage (held and replayed as wire bytes, shown as hex text), opt-in pre-policy route storage, RPKI and FlowSpec validation gating, retained Graceful Restart lifetimes, peer-up replay paging, and runtime doctor checks. Does not own best-path selection or Loc-RIB mirroring (`internal/component/bgp/plugins/rib/`), or the BGP FSM and wire transport (`internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/plugin/rib-storage-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `ai/digests/rib.md` | Entry-to-exit flow for route storage, validation, and replay |
| `docs/architecture/memory/lifetime-contracts.md` | How long stored octets may be read: mark, reference, or lock |
| `docs/architecture/bgp/README.md` | BGP engine architecture, wire path, and plugin event dispatch |
| `docs/architecture/bgp/replay-cursor.md` | Family-scoped and sequence-paged replay pages |
| `docs/architecture/bgp/structural-forwarding.md` | Forwarding path interaction with received-route validation |
| `docs/architecture/plugin/plugin-system.md` | Registration fields, claims, barriers, and process boundary rules |
| `docs/architecture/api/process-protocol.md` | Plugin RPC framing, replay cuts, and source-policy lifecycle |
| `docs/architecture/api/commands.md` | Command declarations and per-command failure contracts |
| `docs/architecture/doctor-and-health-checks.md` | Runtime doctor checks and owned diagnostic codes |
| `docs/plugin-development/metrics.md` | Plugin Prometheus metrics registration and counters |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `standards/rfc/short/rfc4271.md` | Core BGP-4 Adj-RIB-In requirements |

## Packages here

- `.` — `bgp-adj-rib-in` plugin runtime, per-peer received and pre-policy storage, validation gating, replay paging, metrics, and runtime doctor checks.
- `yang` — Embedded compiled YANG schema module for the BGP Adj-RIB-In plugin.
