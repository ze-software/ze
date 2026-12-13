# MRT Dump Plugin (internal/plugins/mrt)

Implements MRT routing information export (RFC 6396) for BGP by subscribing to peer state changes and observing raw BGP wire messages across three independent streams: async BGP4MP updates, async BGP4MP all-messages/state-changes, and periodic or on-demand `TABLE_DUMP_V2` RIB snapshots. Does not own the low-level MRT binary format encoder (`internal/mrt/`) or the BGP RIB store (`internal/component/bgp/plugins/rib/`).

## Primary design document (read first)

`docs/architecture/mrt.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag boundaries |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, declarations, and smoke checks |
| `docs/architecture/api/commands.md` | On-demand MRT dump command registration and dispatch |
| `docs/architecture/doctor-and-health-checks.md` | MRT readiness checks and diagnostic reporting |
| `docs/architecture/plugin/plugin-system.md` | Plugin lifecycle, config transactions, and RIB dump callback seam |
| `docs/guide/mrt-analysis.md` | Operator MRT configuration and analysis workflow |
| `ai/rules/plugins.md` | Pure plugin declarations and self-containment obligations |

## Packages here

- `.` -- MRT plugin registration, component lifecycle, non-blocking async stream writers, periodic and on-demand RIB snapshot dumping, config parsing, and doctor checks.
- `yang` -- Embedded compiled YANG command (`ze-mrt-cmd.yang`) and configuration (`ze-mrt-conf.yang`) schemas for MRT dumping.
