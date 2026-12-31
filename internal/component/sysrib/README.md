# System RIB (internal/component/sysrib)

Owns the system RIB plugin that consumes the daemon Loc-RIB's selected routes (locally or over the authenticated `route-view-*` external projection protocol), performs recursive next-hop resolution and ECMP forwarding-group assembly in each route table, applies per-protocol `fib-withhold` filtering and LDP label decoration, and publishes `(system-rib, best-change)` forwarding events to FIB writers alongside `show rib` operational commands. Does not own cross-protocol route admission or best-path selection (`internal/core/rib/locrib`) or kernel/VPP route programming (`internal/plugins/fib`).

## Primary design document (read first)

- `docs/architecture/rib/unified-locrib.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and internal/external process-boundary contracts |
| `docs/architecture/rib/README.md` | Index of local RIB internals and related design pages |
| `docs/architecture/forked-route-install.md` | How routes from forked producers reach Loc-RIB and `sysrib` |
| `docs/architecture/route-selection.md` | Administrative distance and best-path selection rules feeding `sysrib` |
| `docs/architecture/api/process-protocol.md` | Authenticated `route-view-*` protocol for external `sysrib` subprocesses |
| `docs/architecture/api/commands.md` | `show rib`, `show rib rpf` and `show rib nexthop` proxy registration, and `show rib`'s keys, views and default selector; its children take none of them |
| `docs/architecture/doctor-and-health-checks.md` | Route-view doctor diagnostics and health check registration |
| `docs/architecture/fib/README.md`, "One stale sweep for each network instance" | When the FIB writers remove the routes of a previous run (`stalesweep`) |
| `docs/plugin-development/protocol.md` | Plugin wire framing and RPC payload sizing limits |
| `ai/digests/rib.md` | End-to-end RIB architecture and load-bearing invariants |
| `ai/digests/fib-programming.md` | Forwarding handoff from `sysrib` to FIB plugins |

## Packages here

- `.` (`internal/component/sysrib`) -- System RIB plugin, internal and external `route-view` workers and selected projection, recursive next-hop resolver, ECMP forwarding-group builder, LDP binding decorator, `fib-withhold` filter, and `show` proxy handlers
- `events` -- Typed event constants and handles for `(system-rib, best-change)` forwarding publication
- `stalesweep` -- The schedule `fib-kernel` and `fib-vpp` share. It says when the routes a previous run left go, for each network instance, from BGP's selection events and the system RIB's answers to a replay. It registers nothing and holds nothing of a data plane
- `yang` -- Compiled `ze-rib-conf.yang`, `ze-sysrib-api.yang`, and `ze-sysrib-cmd.yang` schema registrations
