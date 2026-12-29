# Core RIB (`internal/core/rib`)

Owns the protocol-neutral unified Loc-RIB store, cross-source best-path arbitration, generic BART prefix store, shared forwarding value types, and core-leaf seams for administrative distance, IGP next-hop cost, import policy, and forked route installation. Does not own BGP Adj-RIB-In/Adj-RIB-Out storage (`internal/component/bgp/plugins/rib/`) or kernel/VPP FIB programming (`internal/component/sysrib/`).

## Primary design document (read first)

`docs/architecture/rib/unified-locrib.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/rib/forward-handle.md` | Optional zero-copy `ForwardHandle` contract on `InsertForward` and `Change` |
| `docs/architecture/route-selection.md` | Cross-source distance, metric, and recursive IGP/AIGP cost selection rules |
| `docs/architecture/plugin/rib-storage-design.md` | How `bgp-rib` consumes `store`, `locrib`, and `PreferenceFor` |
| `docs/architecture/forked-route-install.md` | RPC route-installation contract used by `routeinstall.RouteSink` in forked plugins |
| `docs/architecture/memory/lifetime-contracts.md` | Ownership and lock rules for `OnChange`, `Inspect`, and `ForwardHandle` |
| `docs/architecture/api/process-protocol.md` | Cross-process `route-view-*` and route-install contracts |
| `ai/digests/rib.md` | Traced RIB and Loc-RIB flow |
| `ai/rules/performance.md` | Zero-allocation hot-path and lock-scope rules |
| `standards/rfc/short/rfc7311.md` | AIGP metric accumulation and missing-AIGP requirements enforced in `igpcost` |

## Packages here

- `distance` — Process-global administrative distance seam (`Set`, `Of`, `Resolve`, `Bootstrap`) connecting `sysrib` configuration to `locrib`.
- `igpcost` — Recursive IGP next-hop metric and RFC 7311 AIGP cost resolver (`Resolve`, `Lookup`, `Add`, prospective evaluation) over selected Loc-RIB paths.
- `locrib` — Sharded unified Loc-RIB, one store per route table (`TableSet`, `DefaultTables`, `RIB`, `Path`, `PathGroup`, `selectBest`, `ForwardingMembers`, import policy gate, `Reselect`, `LPM`, change stream, the stale routes of the previous run through `InsertStale` and `RemoveStale`, and `TableSet.RefuseSource`).
- `nexthop` — Leaf `NextHop` value type shared across Loc-RIB paths, BGP best-change events, and FIB multipath groups.
- `policy` — Process-global compiled route import policy snapshot seam (`Snapshot`, `Evaluate`, `ChainRole`, RPKI status) applied on every Loc-RIB insert.
- `ribrows` — The `show rib` row (`Row`, its fourteen core keys and null encoding) and the shared `| limit` keys and views (`Query`, `Narrow`, `Answer`, `AnswerKeeping` for a provider's own narrowing view, `RoutesOf`, `TotalsOf`, `HistogramOf`) that the system RIB and every protocol provider apply to their own rows, `Counter`, the one counting rule of the envelope's counters, fed a row at a time by `RoutesOf` and by `show rib`'s finisher over a streamed answer, `TotalsCounter` and `HistogramCounter` (with nullable `PrefixLength` / `PrefixLengthOf` for families whose routes carry no prefix length) built on `Counter` and used by both `TotalsOf`/`HistogramOf` and streamed protocol walks, and `AnswerCounting` with `PrefixCounter` for a provider whose envelope carries counters of its own; `RegisterKeyExamples` is the seam through which the system RIB hands in each key's example, read from its value kind, for the query's refusal fixes; `TableNumber` and `NumberedTable` turn a table name into its number for the daemon's proxies.
- `routeinstall` — `RouteSink` RPC bridge used by forked route-installing plugins when `locrib.Default()` is nil.
- `routetype` — Leaf forwarding action vocabulary (`Type`) shared by Loc-RIB paths, BGP events, and FIB backends.
- `store` — Generic BART-backed prefix store (`Store[T]`, `NLRIToPrefix`, `PrefixToNLRI`, and `-tags maprib` parity fallback) with zero BGP imports.
