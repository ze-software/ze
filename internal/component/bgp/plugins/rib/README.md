# BGP RIB Plugin (`internal/component/bgp/plugins/rib`)

Owns the `bgp-rib` plugin: per-peer Adj-RIB-In and Adj-RIB-Out storage, BGP best-path selection, selected-output dispatch and route refresh replay, source-policy lifecycle ownership, mirroring of selected BGP winners into the unified Loc-RIB, and BGP's route inspection pipeline (`request bgp rib query-routes` answering `show rib bgp` and `show rib bmp` in the unified `show rib` row shape from `ribrows`, including `| limit origin`, `| limit rpki`, and `| limit stale` filters, plus `request bgp rib query-selected` batch selection lookups for `bgp-adj-rib-in`). Does not own the cross-protocol unified Loc-RIB (`internal/core/rib/`) or the BGP FSM and wire transport (`internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/plugin/rib-storage-design.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/rib/unified-locrib.md` | Cross-protocol Loc-RIB contract that `bgp-rib` mirrors BGP winners into and reads preferences from |
| `docs/architecture/rib/forward-handle.md` | Zero-copy `ForwardHandle` lifecycle and refcount contract between RIB and Loc-RIB |
| `docs/architecture/route-selection.md` | BGP best-path decision process, multipath, AIGP, and next-hop resolvability rules |
| `docs/architecture/pool-architecture.md` | "Design decisions": the attribute tables, and why they have this form |
| `docs/architecture/memory/lifetime-contracts.md` | How long a stored attribute may be read: mark, reference, or lock |
| `docs/architecture/bgp/replay-cursor.md` | Replay cursor grouping, epoch separation, and bounded resend mechanics |
| `docs/architecture/config/transaction-protocol.md` | Config verify, apply, and rollback transaction contract |
| `docs/architecture/api/process-protocol.md` | Plugin RPC wire format, source-policy phases, and process boundary rules |
| `docs/architecture/rib-transition.md` | Division of responsibility between the BGP engine, `bgp-rib`, and `sysrib` |
| `ai/digests/rib.md` | Traced entry-to-exit flow for route storage, selection, and replay |
| `ai/rules/plugins.md` | Pure declarations, cross-boundary value types, and registration rules |
| `ai/rules/performance.md` | Hot-path allocation and buffer rules |
| `standards/rfc/short/rfc4271.md` | Core BGP-4 decision process and attribute handling requirements |
| `standards/rfc/short/rfc8212.md` | eBGP import/export policy invalidation requirements |
| `standards/rfc/short/rfc8277.md` | Labeled unicast (SAFI 4) NLRI framing and key semantics |

## Packages here

- `.` — `bgp-rib` plugin runtime, Adj-RIB-In/Adj-RIB-Out management, best-path selection, selected output dispatch, replay, source-policy ownership, Loc-RIB mirroring, and hidden inspection commands (`request bgp rib query-routes` emitting unified `ribrows`-shaped rows with `origin`/`rpki`/`stale` filters for `show rib bgp` and `show rib bmp`, and `request bgp rib query-selected` answering batch selection queries for `bgp-adj-rib-in`, and `request bgp rib query-retained` counting what Graceful Restart retains of one address for the reactor, and `request bgp rib purge-retained` deleting the paths of a retention the reactor ended).
- `pool` — The attribute tables of the process: one for each attribute that is not a number (`NextHop`, communities, `ClusterList`, `Aggregator`, `OtherAttrs`), the label stacks (`Labels`) and the sent attribute blocks (`RibOut`). It also reads SRv6 SIDs out of stored attributes.
- `poolcmd` — `pool-stats` (`ze-bgp:pool-stats`) operator command reporting the occupancy and the deduplication rate of each attribute table.
- `poolcmd/yang` — Embedded compiled YANG schema for the `pool-stats` command.
- `storage` — Per-peer, per-family RIB storage (`PeerRIB`, `FamilyRIB`, `RouteEntry`, `pathSet`) backed by the generic BART store, with the tables of AS paths and attribute lists.
- `yang` — Embedded compiled YANG schema modules for the BGP RIB plugin.
