# Spec: Compact Adj-RIB-In storage and binary stored-route replay

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | plugin |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Memory, GC, and replay efficiency optimization for bgp-adj-rib-in and stored-route replay; does not block first-release correctness or proof. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`bgp-adj-rib-in` currently stores every received route as a 128-byte heap-allocated `RawRoute` carrying three hex strings (`AttrHex`, `NHopHex`, `NLRIHex`) inside a per-peer `seqmap.Map` keyed by a 48-byte `compactRouteKey` (`internal/component/bgp/plugins/adj_rib_in/rib.go`, `compact_key.go`, `internal/core/seqmap/seqmap.go`). Each installed route creates 4 to 5 GC-scanned heap objects (`RawRoute`, `seqmap` entry, map bucket slot, log pointer, and per-route `NLRIHex` string), consuming 317 to 643 bytes per route across table shapes (398–399 bytes/route on a synthetic 1,000-member exchange table; up to 844 bytes/route after full churn) and forcing ~9–10 ms garbage-collection cycles at 200,000 routes. Meanwhile, `rpc.StoredRoute` (`pkg/plugin/rpc/types.go`) carries those same fields as hex strings, forcing `bgp-adj-rib-in` to hex-encode attributes, next hops, and NLRIs on replay and forcing `reactor` (`relay_payload.go`) to hex-decode them right back even over `DirectBridge`.

This spec combines three owner-approved design choices into one cohesive replacement:

1. **Compact binary Adj-RIB-In store (from `tmp/adj-rib-in-eval/` with prototype fixes):** Replace `seqmap` + `RawRoute` inside `internal/component/bgp/plugins/adj_rib_in` with pointer-free, arrival-ordered record chunks and a 5-byte `(uint32 ref, uint8 tag)` open-addressing hash index, achieving a large practical reduction in heap footprint and GC pause time without enforcing a rigid byte cutoff. Incorporate the review refinements:
   - **Per-peer 16-byte UPDATE (`arrival`) records** instead of a global 32-byte array: delta-encode `msgID` (`dMsgID` uint32 against chunk base), use a per-peer session/provenance index (`uint8`) and per-peer next-hop index (`uint16`), and keep optional `FilterStep` in a sparse side map so `DropPeer` reclaims 100% of a departing peer's UPDATE records in O(1).
   - **Inline record classes for common labeled/VPN families plus a non-deduped per-peer opaque arena:** Use unused class tags for inline single-label `cV4Lab` (8 bytes: 4-byte IPv4 + 3-byte label + 1-byte pad; +4 bytes with ADD-PATH) and `cV4VPN` (16 bytes: 8-byte RD + 4-byte IPv4 + 3-byte label + 1-byte flags; +4 bytes with ADD-PATH), and store remaining variable/opaque NLRIs (multi-label stacks, EVPN, FlowSpec, VPNv6, non-canonical prefix lengths) once in a per-peer non-deduplicated byte arena keyed on demand via `nlrisplit` without hash-index overhead.
   - **Bounded compaction and churn reclamation:** Track per-chunk `live uint16` counts for O(1) drop of completely dead 1024-entry record chunks, raise the class compaction threshold (`dead > live/2 + 256`) to cut repeated rehash rewrites during full withdrawals, guard malformed attribute tails (`nextAttr` returning `ok == false`) and zero handles in `RaiseEpoch`, and return bounded errors + doctor reports instead of panicking on capacity limits.
   - **ABA-safe `source_policy.go` pinning:** Replace `*RawRoute` pointer pins in `sourcePolicyTxn` with `(msgID, connectionID)` identity pins so freed and reused `arrival` slots cannot cause false matches while surviving `Validate()` recovery sequence bumps.
2. **Base attributes only — drop sibling routes (Decision 1, Option A):** Strip `MP_REACH_NLRI` (type 14), `MP_UNREACH_NLRI` (type 15), and legacy `NEXT_HOP` (type 3) before pooling attributes, and never store or replay sibling-prefix lists from multi-NLRI MP UPDATEs. Keeping base attributes identical across routes of one UPDATE preserves `relaySameRun` multi-prefix UPDATE coalescing in `reactor_api_relay.go`, eliminates `O(K²)` IPC replay bloat, and handles multi-family UPDATEs (body IPv4 + IPv6 `MP_REACH_NLRI`) and RFC 8950 (IPv4 with 16/32-byte IPv6 next hop) accurately.
3. **Binary `rpc.StoredRoute` across the replay boundary (Decision 2, Option B):** Replace `AttrHex`, `NextHopHex`, and `NLRIHex` (`string`) on `pkg/plugin/rpc.StoredRoute` and `internal/core/ipc/yang/ze-plugin-engine.yang` (`grouping stored-route-attributes`) with binary `[]byte` fields `Attr`, `NextHop`, and `NLRI` (`type binary` in YANG, matching `SelectedRoute.KeyNLRI`). Compiled-in `DirectBridge` `RelayStoredRoute` passes raw `[]byte` slices directly (~4× faster replay with zero hex encode/decode and zero JSON), while forked TLS/RPC and plugin-to-plugin `DispatchCommand` (`ribevents.ReplayPage`) marshal `[]byte` as standard base64 (~33% smaller than hex) through the exact same `engineOps` entry and bus permission gate.
4. **Plugin-private `attrpool.Pool` reuse (Decision 3, Option A):** Deduplicate binary attribute and next-hop slices using a private `internal/component/bgp/attrpool.Pool` instance inside `bgp-adj-rib-in` (never shared across plugins, and never passing pool handles over the bus). This keeps one pool codebase across Ze with sharded incremental double-buffer compaction and `memguard` integration out of the box.

### Access-performance impact summary

| Operation | Expected impact vs today | Cause |
|---|---|---|
| Table load, re-announce, `Facts`, `Range`, `admits` | ~1.5× to 4× faster | Contiguous pointer-free records, 5-byte tagged open-addressing index, zero per-route hex encoding |
| Filtered `show rib` and GR `rawNoLLGR` | Faster (zero hex decode) | Direct reads of binary pool slices; per-handle attribute filter memoization during `queryRoutes` |
| Peer-up replay (`DirectBridge` & `ReplayPage`) | ~4× faster compiled-in; ~33% smaller JSON over forked RPC | Raw `[]byte` passed directly over `DirectBridge` and base64 over JSON, preserving full `relaySameRun` coalescing |
| GC pause time | ~2× to 2.5× shorter | Eliminates hundreds of thousands of GC-scanned Go pointers and hex strings |
| Cold `show` hex display and `revalidate` | ~1.5× to 2.2× slower | Encodes hex on demand only for displayed/revalidated routes |
| Random withdraw & compaction tail latency | Bounded | O(1) dead-chunk drop, raised `tidy` threshold (`live/2 + 256`), and `attrpool` incremental double-buffer compaction |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform-wide `pkg/` public contract, process boundary, and shared-machinery rules
  → Constraint: Changes to `pkg/plugin/rpc.StoredRoute` are intentional public contract changes updated cleanly across all callers and documented on `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/README.md` - `bgp-adj-rib-in` ownership boundary
  → Constraint: `bgp-adj-rib-in` owns received storage, validation gating, replay paging, and runtime doctor checks; it never imports `rib` or `reactor` internals.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - primary design doc for RIB storage, validation, and source-policy provenance
  → Decision: `RawRoute` carries `SourcePolicyEpoch`, `SourceOwner`, `SourceReceipt`, and `ConnectionID`; zero `SourcePolicyEpoch` never reads the source's current epoch.
  → Constraint: `source_policy.go` restores only unreplaced, unwithdrawn routes at `abortSourcePolicy`.
- [ ] `docs/architecture/pool-architecture.md` - sharded double-buffered `attrpool` design
  → Decision: Attribute deduplication pays off across IBGP and same-peer UPDATEs; `attrpool` provides incremental compaction without stop-the-world pauses.
  → Constraint: `bgp-adj-rib-in` uses its own private `attrpool.Pool` instance; no pool or `attrpool.Handle` is shared across plugins.
- [ ] `docs/architecture/bgp/replay-cursor.md` - sequence and family-tuple replay paging
  → Constraint: `buildReplayPage` resumes strictly past `fromIndex` (`seq > fromIndex`) and `buildFamilyReplayPage` orders by `(MsgID, seq)`.
- [ ] `docs/architecture/api/process-protocol.md` - plugin RPC framing, `MaxMessageSize`, and `source-policy` contract
  → Constraint: `relayChunkEnd` (`relay_chunk.go`) must bound serialized `RelayStoredRouteInput` JSON using base64-encoded sizes of `Attr`, `NextHop`, and `NLRI` so forked chunks stay below `rpc.MaxMessageSize`.
- [ ] `docs/architecture/plugin/plugin-system.md` - `DirectBridge`, cross-boundary value types, and Option B2 single-process VRF isolation
  → Decision: Cross-boundary payloads are self-contained values (or borrowed read-only slices until return on `DirectBridge`, like `SelectedRoute`), never pointers/handles into another plugin's allocator.
  → Constraint: All `engineOps` paths (`DirectBridge` and JSON socket) share one `dispatch_registry.go` entry and identical bus permission enforcement.
- [ ] `docs/architecture/plugin/component-boundaries.md` - component isolation and `ze.EventBus`
  → Constraint: Plugins communicate only over the bus (`EventBus`, `DispatchCommand`, or `DirectBridge` engine ops); `bgp-rs` and `bgp-rr` keep reading replay pages via `DispatchCommand`.
- [ ] `ai/rules/performance.md` - hot-path allocation and buffer rules
  → Constraint: Per-UPDATE ingest, replay reconstruction, and relay serialization must reuse caller-owned scratch/pooled buffers.
- [ ] `ai/rules/no-layering.md` - single-implementation replacement rule
  → Constraint: Delete `*Hex` fields on `rpc.StoredRoute` and `RawRoute` / `seqmap` usage inside `adj_rib_in`; never carry dual hex+binary shims.

### RFC Summaries (Scope: plugin)
- [ ] `standards/rfc/short/rfc4271.md` - BGP-4 UPDATE withdrawal-before-announcement rule (Section 4.3)
  → Constraint: Withdrawals apply before announcements for the same prefix within an UPDATE.
- [ ] `standards/rfc/short/rfc4760.md` - Multiprotocol Extensions (`MP_REACH_NLRI` 14, `MP_UNREACH_NLRI` 15, Section 3 & 4)
  → Constraint: Preserve exact `NH Length` and `Next Hop` octets (4, 12, 16, 24, 32, or 48 bytes) verbatim.
- [ ] `standards/rfc/short/rfc7911.md` - ADD-PATH (Section 3)
  → Constraint: Track `HasPathID` separately from `PathID` because `PathID == 0` is a valid path identifier.
- [ ] `standards/rfc/short/rfc8212.md` - Default EBGP policy and `source_policy.go` denial bounds (Section 3)
  → Constraint: Denial bound `policyDenied[owner]` excludes routes at or below the bound; abort restamps only unreplaced pinned arrivals.
- [ ] `standards/rfc/short/rfc8277.md` - Labeled Unicast and VPN Compatibility field withdrawals (Section 2.4)
  → Constraint: Withdrawals ignore Compatibility bytes and match by `(family, PathID, normalized route key)`.
- [ ] `standards/rfc/short/rfc8950.md` - IPv4 NLRI with IPv6 next hop
  → Constraint: Legacy `NEXT_HOP` (type 3) is absent when IPv4 arrives in `MP_REACH_NLRI` with a 16- or 32-byte IPv6 next hop; `relay_payload.go` continues dispatching on `len(NextHop)`.

**Key insights:**
- `reactor_api_relay.go` (`relaySameRun`) coalesces consecutive `StoredRoute` entries into one wire UPDATE only when their `Attr` bytes are identical; stripping `MP_REACH_NLRI` and `MP_UNREACH_NLRI` into base attributes only preserves coalescing across all routes of an MP UPDATE.
- `DirectBridge.RelayStoredRoute` already bypasses JSON and sockets for compiled-in plugins; replacing `AttrHex`/`NextHopHex`/`NLRIHex` strings with `[]byte` fields (following `SelectedRoute.KeyNLRI` in `pkg/plugin/rpc/selected.go`) eliminates the remaining hex encode/decode overhead on both `DirectBridge` (raw slice borrow) and forked JSON (base64, ~33% smaller than hex).
- `attrpool.Pool` already provides sharded double-buffered incremental compaction and `memguard` integration; using a private `attrpool.Pool` inside `adj_rib_in` keeps one pool codebase while isolating plugin memory cleanly.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go` - defines 128-byte `RawRoute`, `seqmap.Map` storage, structured/JSON ingest, `walkReplayRoutes`, `selfReplayRoutes`, and `replayStoredRoute`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/compact_key.go` - defines 48-byte `compactRouteKey` and `routeKeyFromNLRI`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_complex.go` - handles complex/labeled/VPN/EVPN/FlowSpec NLRIs via `nlrisplit`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_validation.go` - manages `pending`, `earlyDecisions`, `applyDecision`, and `Validate()` recovery re-sequencing.
- [ ] `internal/component/bgp/plugins/adj_rib_in/replay_page.go` - builds sequence-paged and `(MsgID, seq)` family-scoped `ribevents.ReplayPage` responses.
- [ ] `internal/component/bgp/plugins/adj_rib_in/source_policy.go` - pins `*RawRoute` pointers at `prepareSourcePolicy` and restamps on `abortSourcePolicy`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/retained_validation.go` - `rawNoLLGR` hex-decodes `RawRoute.AttrHex` per route during GR cleanup.
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` - `queryRoutes` (`show rib bgp | adj-rib-in`), `decodeRawRouteAttributes`, and `revalidateCommand`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/query_filters.go` - `rawRouteAttrBytes` hex-decodes `AttrHex` on filtered walks.
- [ ] `internal/component/bgp/plugins/adj_rib_in/relay_chunk.go` - computes `relayRouteJSONMax` to bound `RelayStoredRouteInput` under `rpc.MaxMessageSize`.
- [ ] `internal/component/bgp/plugins/adj_rib_in/host.go` - `adjRIBHost` isolates one `AdjRIBInManager` per network instance.
- [ ] `internal/core/seqmap/seqmap.go` - sequence-indexed map + sorted log used by `adj_rib_in` and `RecentUpdateCache`.
- [ ] `internal/component/bgp/attrpool/pool.go` - sharded double-buffered pool with incremental compaction.
- [ ] `internal/component/bgp/reactor/reactor_api_relay.go` - `relaySameRun` coalescing and `buildRelayUpdateWithScratch` hex-decoding `StoredRoute` fields into `relayPayloadLen`/`writeRelayPayload`.
- [ ] `internal/component/bgp/reactor/relay_payload.go` - strips types 14/15 and `NEXT_HOP` (when non-legacy-IPv4) and synthesizes single-run `MP_REACH_NLRI`.
- [ ] `pkg/plugin/rpc/types.go` and `pkg/plugin/rpc/selected.go` - `StoredRoute` (currently `*Hex` strings) and `SelectedRoute` (already using `[]byte` `KeyNLRI` with borrow-until-return contract).
- [ ] `internal/core/ipc/yang/ze-plugin-engine.yang` - defines `grouping stored-route-attributes` (`attr-hex`, `next-hop-hex`, `nlri-hex`) and `rpc relay-stored-route`.
- [ ] `internal/component/bgp/plugins/rs/retained_membership.go`, `internal/component/bgp/plugins/rr/stored_admission.go`, `internal/component/bgp/plugins/rib/rib_selected_dispatch.go`, `internal/core/bgp/ribevents/replay.go` - relay, inspect, and pack `rpc.StoredRoute`.

**Behavior to preserve:**
- Per-peer `(address, owner)` isolation in `ribIn` and per-network-instance isolation in `adjRIBHost`.
- Withdrawal-before-announcement order (`RFC 4271` §4.3), non-canonical prefix lengths stored by Ze today, ADD-PATH `HasPathID` vs `PathID == 0`, RFC 2545 32-byte IPv6 next hops, RFC 8950 IPv4-with-IPv6 next hops, and RFC 8277 / RFC 4364 identity keys.
- Sequence-paged (`buildReplayPage`) and family-scoped `(MsgID, seq)` (`buildFamilyReplayPage`) replay semantics, including `Undecided` source-policy windows, `IngestedMsgID` cuts, and `Validate()` recovery re-sequencing past existing replay cursors.
- `show rib bgp | adj-rib-in` row schema, `| limit` predicates, `revalidate` JSON fields (`attr-hex`, `nhop-hex`, `nlri-hex`), GR retention / `rawNoLLGR`, import-filtered counters, and both DirectBridge structured ingest (`handleReceivedStructured`) and forked JSON ingest (`handleReceived`).
- All bus send-permission checks (`send [ update ]`) and Option B2 single-process multi-VRF boundaries across both internal and `process separate;` plugins.

**Behavior to change:**
- Replace `seqmap.Map[compactRouteKey, *RawRoute]` inside `AdjRIBInManager` with the compact binary columnar store backed by a plugin-private `attrpool.Pool` instance.
- Store and emit base path attributes only (stripping `MP_REACH_NLRI` 14, `MP_UNREACH_NLRI` 15, and legacy `NEXT_HOP` 3); `show rib bgp | adj-rib-in` raw `attr-hex` no longer embeds sibling prefixes from multi-NLRI MP UPDATEs.
- Replace `AttrHex`, `NextHopHex`, and `NLRIHex` on `pkg/plugin/rpc.StoredRoute` (and `attr-hex`, `next-hop-hex`, `nlri-hex` in `ze-plugin-engine.yang`) with binary `[]byte` fields `Attr`, `NextHop`, and `NLRI` (`attr`, `next-hop`, `nlri`), updating all in-tree producers, consumers, chunk sizing, and test fixtures cleanly without layering.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|---|---|---|---|
| `attrpool.Pool` | `internal/component/bgp/attrpool/pool.go` (`Pool`, `Handle`, `Intern`) | Sharded double-buffered binary byte pool with incremental compaction and `memguard` | Extends/reuses: `bgp-adj-rib-in` owns a private `attrpool.Pool` instance (shared codebase across Ze, isolated memory per plugin, zero cross-plugin handles) |
| `seqmap.Map` | `internal/core/seqmap/seqmap.go` (`Map`) | Stores `(key, seq, *RawRoute)` in Go map + sorted pointer slice | Replaces its use inside `adj_rib_in` with pointer-free arrival-ordered record chunks and a 5-byte index (`seqmap` stays unchanged for `RecentUpdateCache`) |
| `RawRoute` | `internal/component/bgp/plugins/adj_rib_in/rib.go` (`RawRoute`) | 128-byte heap struct with 3 hex strings and 5 uint64 IDs | Replaces inside `adj_rib_in` with per-peer 16-byte `arrival` + 12-byte `hdr` + inline body (4–20 bytes) + per-peer provenance |
| `SelectedRoute.KeyNLRI` | `pkg/plugin/rpc/selected.go` (`SelectedRoute`, `SelectRoutesInput`) | Carries binary `[]byte` over `DirectBridge` (borrowed until return) and base64 over JSON | Extends pattern to `rpc.StoredRoute` (`Attr`, `NextHop`, `NLRI` `[]byte`) and `ze-plugin-engine.yang` (`type binary`) |
| `DirectBridge.RelayStoredRoute` | `pkg/plugin/rpc/bridge.go` (`RelayStoredRoute`), `internal/component/plugin/server/dispatch_cached.go` | Already passes `RelayStoredRouteInput` directly without JSON for compiled-in plugins | Reuses unchanged; switching `StoredRoute` fields to `[]byte` makes this existing fast path zero-hex |
| `relay_payload.go` & `relaySameRun` | `internal/component/bgp/reactor/relay_payload.go`, `reactor_api_relay.go` | Strips 14/15/3, coalesces runs sharing `Attr`, synthesizes wire UPDATE | Simplifies and preserves: `StoredRoute` already supplies base `Attr` without 14/15, skipping hex decode and keeping full run coalescing |
| `compactRouteKey` & `nlrisplit` | `internal/component/bgp/plugins/adj_rib_in/compact_key.go`, `internal/core/bgp/nlri/nlrisplit` | 48-byte lookup key and family framing/key extraction | Extends/reuses at API boundary and for on-demand opaque key derivation without storing 48-byte keys in every table slot |
| `sourcePolicyTxn` | `internal/component/bgp/plugins/adj_rib_in/source_policy.go` (`sourcePolicyTxn`) | Pins `*RawRoute` pointers at `prepare` | Extends to pin `(msgID, connectionID)` without Go pointers |
| `prePolicyStore` | `internal/component/bgp/plugins/adj_rib_in/pre_policy_store.go` | Opt-in bounded pre-import store | Does not apply: separate opt-in lifecycle, unchanged in this spec |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|---|---|---|---|---|---|
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "that depend on that order are relaxed to accept either order" | agrees | Preserves arrival/sequence ordering per source and per prefix without imposing cross-prefix selection-order constraints on `bgp-rib`. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "running, a command that parses a config starts each declared" | agrees | Single VRF-aware `bgp-adj-rib-in` process (`adjRIBHost`) keeps one compact store per VRF with private `attrpool.Pool` and uniform `DirectBridge`/JSON `engineOps`. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "serving all network instances (Option B2): one multi-VRF BGP" | agrees | Single VRF-aware `bgp-adj-rib-in` process (`adjRIBHost`) keeps one compact store per VRF with private `attrpool.Pool` and uniform `DirectBridge`/JSON `engineOps`. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "refusal class. Update these together when a route is refused" | agrees | `reactor_api_relay.go` and `relay_payload.go` keep exact refusal accounting and length-based IPv4/IPv6/RFC 8950 next-hop dispatch on binary `StoredRoute`. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "the BGP reactor encodes the route in MP_REACH_NLRI (RFC 8950" | agrees | `reactor_api_relay.go` and `relay_payload.go` keep exact refusal accounting and length-based IPv4/IPv6/RFC 8950 next-hop dispatch on binary `StoredRoute`. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "plugin identity is authorized by a profile compiled from its" | agrees | Event ingest remains synchronous and lossless, pool exhaustion fails closed without panics, and bus identity/filter grants stay untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "on queue overflow; endpoints expect every subscribed network" | agrees | Event ingest remains synchronous and lossless, pool exhaustion fails closed without panics, and bus identity/filter grants stay untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "not name) is dropped when it fails, and ze starts without it" | agrees | Event ingest remains synchronous and lossless, pool exhaustion fails closed without panics, and bus identity/filter grants stay untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "only migrated ExaBGP scripts may originate RFC 9774 Section 3" | agrees | Event ingest remains synchronous and lossless, pool exhaustion fails closed without panics, and bus identity/filter grants stay untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "traffic, while the interfaces run on VPP. Two host-side uses" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "that holds such a mismatch is refused at daemon start as well" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "second implementation on the same plane, such as eBPF, takes" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "the received next hop. In Thomas's words (voice-transcribed)" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "statement <name> { rule <name> { when { ... } set { next-hop" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "at the tail of every export chain unless an unconditional" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding while the auto-appended" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "on both export and import chains. Egress-only next-hop modes" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "to forwarded routes and preserves the originator-chosen next" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "through one queryable implied-filter seam carrying direction" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "ze runs with its other services, and the service is reported" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "that programs only the Linux kernel while the interfaces run" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "would leave it out, or prune a node under its roots, refuses" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "the risk. Each essential plugin declares that warning itself" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "when one of the management-plane plugins itself fails, since" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "proposals of 2026-11-30 above. Configuration apply order is" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "watermark raised to the next message id and has sent nothing" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "their peers under the lock, release it, and then write. This" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "construct its members is reported for the affected peers. Ze" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "message encoding. A neighbour that can apply its change live" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "value the editor cannot edit one entry of. In Thomas's words" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "when the resolved next hop matches the advertising peer (RFC" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "promises: every authorization store the configuration builds" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "yields entries of both. A prefix-list stays the route-filter" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "whose neighbor presents a router-id that another neighbor of" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "start is not the answer either: Ze gets a rescue feature, as" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "with whatever that earlier version itself left out), reports" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "withheld from every BGP neighbor that did not advertise LLGR" | agrees | Preserves Ze startup resilience, error-reporting guarantees, locking/policy invariants, and reactor command semantics. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "pipe wins: a command path names the subject and stops; scope" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "to a file, and it never changes what the command does. Every" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "restart marker before it is needed. If Ze cannot persist the" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "scalar key-value block above and each nested list full-width" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "are retired into" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "interface/IP migration are declarative through configuration" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "the Unix commands. The CLI has no such command: an interface" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "with no pipe. Default rendering stops at a bounded depth and" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "status` and `" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Human rendering" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "in Ze. Every operational answer uses lists of rows carrying" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "peer-row commands: Carry both fields with distinct meanings" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup: every BGP route" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "Every command that has" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "the one word typed after a command names a view that command" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "word, so no word of such a line is left over. This is not an" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "Every command declares, for each of its" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "On `show bgp` and `show bgp rib`, whose" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "word or a spelling a command does not take gets the ordinary" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "with a problem, a why and a fix that names renaming the view" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "of a child command, below a command that selects that object" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "word after the route-table command is an address or a prefix" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data, in the" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "singular as every command is: one word after it is the peer" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "themselves, a list, not the overview record, so pipes act on" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the table version, the RIB entries, and the peers configured" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "with no abbreviations outside standard protocol acronyms, and" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "the default key is" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "per the destination ip (ip)”. The main session reads this as" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "name only. A remote address, list or address pattern belongs" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "whether a commit is open or not. The line is checked when it" | agrees | Preserves the adj-rib-in show row schema, server-side limit filtering, and pipe behavior; binary `StoredRoute` removes hex shims before first release. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "statement naming what was added and why, rather than placing" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "named by its configuration path. A participant registers the" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "the destinations its messages have by registration; it never" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "participant. Absent means everybody; present and empty means" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "exist on every participant: absent means everything declared" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "two places, or between an allow-list and a destination on one" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "rule, no commit refusal and no silent winner. A plugin that" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "every registered default beside what the operator wrote, the" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "loopback (127.0.0.1 / ::1) only, while continuing to require" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "that did not log in, on loopback too, as MCP does not. Asked" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "the peer as written, outside the RIB's election; a peer with" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "two paths of one prefix reach it as two (RFC 7911 Section 5)" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "the central bus configuration and the endpoint declarations)" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "when an edited key or section overlaps, interactive UIs (SSH" | agrees | Preserves all bus participant isolation, direct-rail ADD-PATH rules, role-graph caching, and API session semantics. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled and" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "fresh download generates the built-in YANG cache on its first" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "without quitting, and Ctrl+D on an empty line acts like exit" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "them MUST be defined by X's module, attached to the client's" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "them together with BGP BFD into BFD's compound-gated augment" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "the other sessions of the same user@origin that hold pending" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "offer is by identity (account and origin). It does not check" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "it is offered nothing. In Thomas's words (voice-transcribed)" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "user and the same origin are offered for adoption or can be" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "web and local origins. In Thomas's words (voice-transcribed)" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "service are checked by the service itself, on the connection" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "deny source lists, and the firewall enforces them; the lists" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "writes addresses or prefixes to match, in every protocol and" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "an empty address group is refused at commit, and the refusal" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "nobody. An empty list or an empty group never means anything" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "said nobody on purpose, for example as a placeholder. Thomas" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The row above that begins" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "the firewall builds the kernel set itself in each table that" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "prefixes and bare host addresses (each host its /32 or /128)" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "the rule. This qualifies the earlier empty-group refusals. A" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "`port-group` with `port`, `interface-group` with `interface`" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "with no address of the table’s family is refused even beside" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "overrides a broader deny and a host deny overrides a broader" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "both service lists deny access. This applies to literals and" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "change that would lock out the committing session requires a" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "that pruning would change policy. Keep separate handling for" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "setting any expansion limit on local IPsec bypass or discard" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "match list are alternatives (OR). Different match conditions" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "without a scheme warning. HTTPS verifies the certificate and" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "complement of membership. The default is ordinary membership" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "or unavailable source data must never yield a universal match" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "an empty set and has no packet-path check for non-empty sets" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "{ address-pair-group <name> { pair <id> { source <cidr" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "a 6th mutually exclusive firewall-augmented membership source" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "type) rather than defining the same YANG twice. Thomas wrote" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "references. Thomas wrote “Use TCP-MSS.” and “use key-chain”" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "configuration when neither is written, and the refusal names" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "on each server, not once for the service, and it is required" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "that the configuration does not name. The known servers of a" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "refuses the peer when neither is written. Asked exactly that" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "and others) and the known whois servers, each with a comment" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "the listener's binding address without duplicating it, and a" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "text, Ze runs the last configuration that ran on this router" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "this as option A, beside a rebuild from numbers only (B) and" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "This supersedes two answers Thomas gave earlier the same day" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "something a colleague did that the operator has not seen, it" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "shows as two pending changes. Asked whether it is one or two" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "their edit stays pending, and you are asked at commit. Shown" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "that Ze cannot read. It names the users who would lose saved" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped. Thomas answered" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "session that clashes with the current one saves the deletes" | agrees | Only internal IPC `ze-plugin-engine.yang` changes to `type binary`; operator YANG configuration, CLI, and policy rules are untouched. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "source itself, as a dependency its own registration declares" | agrees | Preserves connected-source resolution and route-selection behavior; `bgp-rib` reads binary `StoredRoute`/`SelectedRoute` cleanly. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "runtime on any platform: the daemon obtains DNS servers from" | agrees | Internal `bgp-adj-rib-in` storage and `StoredRoute` wire format do not touch DNS resolver behavior or CLI configuration. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "the operator, but while Ze (including the CLI) is running it" | agrees | Internal `bgp-adj-rib-in` storage and `StoredRoute` wire format do not touch DNS resolver behavior or CLI configuration. |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "populate it from the host's DNS on demand. In Thomas's words" | agrees | Internal `bgp-adj-rib-in` storage and `StoredRoute` wire format do not touch DNS resolver behavior or CLI configuration. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "Thomas said (voice-transcribed)" | agrees | `reactor`, `rib`, and `ribevents` are updated in the same commit to read binary `StoredRoute` across compiled families. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "its plugin are removed, with every config, test and doc that" | agrees | Address-group ownership and state storage are unrelated and remain unchanged. |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "owner plugin works identically internal and forked without a" | agrees | Address-group ownership and state storage are unrelated and remain unchanged. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "uses Simpson actions or serves an API process on a FlowSpec" | agrees | Preserves direct-rail rebuild semantics, `LLGR_STALE`/`NO_EXPORT` GR preservation (`rawNoLLGR`), and egress attribute rules. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "writer sets the path's revision to the rebuild's own receipt" | agrees | Preserves direct-rail rebuild semantics, `LLGR_STALE`/`NO_EXPORT` GR preservation (`rawNoLLGR`), and egress attribute rules. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "a policy Set/Suppress or a raw-override policy response says" | agrees | Preserves direct-rail rebuild semantics, `LLGR_STALE`/`NO_EXPORT` GR preservation (`rawNoLLGR`), and egress attribute rules. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "is not dropped by the Suppress: the fix is folded into D5 of" | agrees | Preserves direct-rail rebuild semantics, `LLGR_STALE`/`NO_EXPORT` GR preservation (`rawNoLLGR`), and egress attribute rules. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "with nothing beneath it: a list entry with a key and nothing" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "under the edge rule: the screen shows a static route through" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "for a missing mandatory field or a duplicate remote address)" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "wrote, so a refusal, a fix line and a typed path all name it" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "the stored config through the daemon. A loose file, a folder" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "to another address, is removed before the first release. The" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "to the peer or to the group, never to both. Before, the peer" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "watchdog route of an address family Ze does not know, in the" | agrees | No operator configuration syntax, validation rules, or display collapsing rules change. |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "stripped. Non-compliance must have a justification, and this" | agrees | OTC handling and attributes remain preserved in pooled base attributes and reactor filters. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "setting gets the same answer, with no rule of its own and no" | agrees | Preserves bus-controlled ExaBGP `rib from disable` behavior, route-refresh replay, and wrapper wire formats. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Preserves bus-controlled ExaBGP `rib from disable` behavior, route-refresh replay, and wrapper wire formats. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "runs the wrapper; the bridge config section and the internal" | agrees | Preserves bus-controlled ExaBGP `rib from disable` behavior, route-refresh replay, and wrapper wire formats. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "the switch: no migrated source feeds the RIB, so the RIB has" | agrees | Preserves bus-controlled ExaBGP `rib from disable` behavior, route-refresh replay, and wrapper wire formats. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "batching while keeping low-frequency control/session events" | agrees | Preserves bus-controlled ExaBGP `rib from disable` behavior, route-refresh replay, and wrapper wire formats. |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | GR/LLGR retention and stale-time config/state handling are preserved across compact storage and binary replay. |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "to that OPEN until the list is there, and after a long delay" | agrees | IRR filter readiness and refresh behavior remain unaffected by compact storage. |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "that fails keeps the stored list, and only raises a warning" | agrees | IRR filter readiness and refresh behavior remain unaffected by compact storage. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "with nothing to configure. A server that fails to answer one" | agrees | AAA failover and reporting live outside BGP route storage and remain unchanged. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "opt-in support. This supersedes the dampening clause of the" | agrees | Interface and link-scope re-advertisement reads and replays stored routes cleanly with identical protocol output. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "separate concept and, if ever implemented, must be an option" | agrees | Interface and link-scope re-advertisement reads and replays stored routes cleanly with identical protocol output. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "whole family at a time. Thomas approved the rewording of the" | agrees | Interface and link-scope re-advertisement reads and replays stored routes cleanly with identical protocol output. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "the establishment, each from the address and neighbor tables" | agrees | Interface and link-scope re-advertisement reads and replays stored routes cleanly with identical protocol output. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "in another way, Ze handles it, on every backend. In Thomas's" | agrees | Interface and link-scope re-advertisement reads and replays stored routes cleanly with identical protocol output. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "the address is gone, the peer is dormant and Ze does not try" | agrees | Interface and link-scope re-advertisement reads and replays stored routes cleanly with identical protocol output. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of" | agrees | Daemon startup sequencing and `rib distance` apply order remain unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "eligible routing protocols in ascending order of configured" | agrees | Daemon startup sequencing and `rib distance` apply order remain unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "waiting for VPP firewall programming. Enforce service access" | agrees | Daemon startup sequencing and `rib distance` apply order remain unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "eligible routing protocol starts by one second, starting the" | agrees | Daemon startup sequencing and `rib distance` apply order remain unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "second between the beginnings of successive protocol applies" | agrees | Daemon startup sequencing and `rib distance` apply order remain unchanged. |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence by" | agrees | Daemon startup sequencing and `rib distance` apply order remain unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "variable, (3) configuration (then default, if any) — updated" | agrees | CLI/env/config precedence and logging configuration remain unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "variables and warns if any variable is invalid, unrecognized" | agrees | CLI/env/config precedence and logging configuration remain unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "takes priority over underscore. When a higher-priority layer" | agrees | CLI/env/config precedence and logging configuration remain unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "the configuration file itself, because it is read before the" | agrees | CLI/env/config precedence and logging configuration remain unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "unboundedly. The buffer carries a configuration setting, and" | agrees | CLI/env/config precedence and logging configuration remain unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "canonical names) and omit internal implementation words such" | agrees | CLI/env/config precedence and logging configuration remain unchanged. |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "supports multiple syslog hosts (each with its own address or" | agrees | CLI/env/config precedence and logging configuration remain unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "selected scenarios require none run without unrelated kernel" | agrees | Interop suite requirements and comparison boundaries remain unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "“Approve exact wire allowances, full fixture comparison, and" | agrees | Interop suite requirements and comparison boundaries remain unchanged. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "scoped VPN helper startup race in spec #4. Thomas chose “Fix" | agrees | Interop suite requirements and comparison boundaries remain unchanged. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "is missing or invalid, refuse the restore before publication" | agrees | Backup/restore staging and graceful-restart disk marker handling remain unchanged. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "switches the complete rules and sets. While managed delivery" | agrees | Backup/restore staging and graceful-restart disk marker handling remain unchanged. |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "tree that full-store recovery replaces, never under a key of" | agrees | Backup/restore staging and graceful-restart disk marker handling remain unchanged. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "web and looking glass listeners do. The certificate stays in" | agrees | Hub listener TLS and fleet provisioning behavior remain unchanged. |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "web Config tab”. An authorized operator can commit the first" | agrees | Hub listener TLS and fleet provisioning behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "start Looking Glass unless auth-mode (open, token, or user)" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "+ session cookie (matching the web UI), plus header auth for" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "the JSON API under the same per-user authentication as HTML" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "show commands Looking Glass dispatches (instead of admitting" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "web UI always requires a login, while a looking glass may be" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "names, and the operator-visible fields and messages of these" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "public service that needs neither TLS nor authentication. In" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "the row above, which kept the 2026-11-23 ruling that the API" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "the audit row of a confirmed discard lists what it took from" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "row, forced or not. Asked whether it does, Thomas answered" | agrees | Looking glass authentication, RBAC, and web editor audit behavior remain unchanged. |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "we should treat process creating routes like peers when looking at the EOR marker." | agrees | Preserves EOR marker semantics and initial-sync replay fences across `bgp-rib`, `bgp-rs`, and `bgp-rr`. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Internal BGP Adj-RIB-In storage and binary `StoredRoute` replay do not touch dataplane drift diagnostics. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "storing compact intended MPLS/VPP forwarding specs and comparing normalized VPP paths" | agrees | Internal BGP Adj-RIB-In storage and binary `StoredRoute` replay do not touch dataplane drift diagnostics. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | Internal BGP Adj-RIB-In storage and binary `StoredRoute` replay do not touch dataplane drift diagnostics. |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | governing standard of `adj_rib_in` & `reactor` | "[RFC4271-4.3-5] [MUST] However, a BGP speaker MUST be able to process UPDATE messages in this form." | agrees | Withdrawals in an UPDATE execute before announcements in `compactStore`, matching RFC 4271 Section 4.3. |
| `standards/rfc/short/rfc4760.md` | Compliance Checklist | governing standard of `adj_rib_in` & `reactor` | "[RFC4760-3-2] [MUST] If the Next Hop is allowed to be from more than one Network Layer protocol, the encoding of the Next Hop MUST provide a way to determine its Network Layer protocol." | agrees | Next-hop octets (4, 12, 16, 24, 32, or 48 bytes) are stored and carried verbatim in `attrpool` and binary `StoredRoute.NextHop`. |
| `standards/rfc/short/rfc7911.md` | Compliance Checklist | governing standard of `adj_rib_in` & `reactor` | "[RFC7911-3-1] [MUST] In order to carry the Path Identifier in an UPDATE message, the NLRI encoding MUST be extended by prepending the Path Identifier field, which is of four octets." | agrees | `HasPathID` and `PathID` (including `PathID == 0`) are preserved as first-class keys in inline record chunks and `NLRI` framing. |
| `standards/rfc/short/rfc8212.md` | Compliance Checklist | governing standard of `adj_rib_in` | "[RFC8212-3-1] [SHALL NOT] Routes contained in an Adj-RIB-In associated with an EBGP peer SHALL NOT be considered eligible in the Decision Process if no explicit Import Policy has been applied." | agrees | Default-deny bounds (`policyDenied[owner]`) and `(msgID, connectionID)` source-policy pins keep unimported EBGP routes ineligible. |
| `standards/rfc/short/rfc8277.md` | Compliance Checklist | governing standard of `adj_rib_in` & `reactor` | "[RFC8277-2.4-1] [MUST] Upon reception, the value of the Compatibility field MUST be ignored. (§2.4)" | agrees | Labeled unicast and VPN withdrawals key by `(family, PathID, normalized route key)` regardless of Compatibility field octets. |
| `standards/rfc/short/rfc8950.md` | Compliance Checklist | governing standard of `adj_rib_in` & `reactor` | "[RFC8950-3-1] [MUST] The BGP speaker receiving the advertisement MUST use the Length of Next Hop Address field to determine which network-layer protocol the next-hop address belongs to" | agrees | Stripping legacy `NEXT_HOP` (type 3) while storing verbatim binary `NextHop` preserves 16- and 32-byte IPv6 next hops for IPv4 NLRIs across `relay_payload.go`. |

## Data Flow (MANDATORY)

### Entry Point
- Structured ingest (`handleReceivedStructured`) receiving `*rpc.StructuredEvent` (`WireUpdate` and `AttrsWire` raw bytes) over `DirectBridge`.
- Legacy/external JSON ingest (`handleReceived`) receiving `*bgp.Event` (hex strings + `RawUpdateBytes` / `RawNLRIBytes`) over JSON RPC.
- Control/query/replay entry points: `applyDecision`, `handleSourcePolicy`, `replayRoutesCommand`, `selfReplayRoutes`, `replayPathCommand`, `queryRoutes`, `revalidateCommand`, and `cleanupValidationConnectionLocked`.

### Transformation Path
1. **Ingest & withdrawal pass (`RFC 4271` §4.3):** Resolve `peerTable` for `receivedPeer{address, owner}`. Process all body and `MP_UNREACH_NLRI` withdrawals first: resolve slot in `peerTable.idx`, remove via backward-shift deletion, mark `hdr` dead (`fDead`), decrement chunk `live` count (dropping empty chunks in O(1)), release opaque NLRI arena span if any, and decrement `arrival` refcount (releasing `attrpool` handles on zero).
2. **Base-attribute separation & private `attrpool` interning:** Scan the raw attribute block (`scanAttrBlock` / `splitMP`) to separate `MP_REACH_NLRI` (14), `MP_UNREACH_NLRI` (15), and legacy `NEXT_HOP` (3) from base attributes (keeping `NEXT_HOP` stripped on base attributes so identical AS_PATH/community sets share handles across next hops; preserving malformed tails verbatim). Intern base attributes and next-hop bytes into `bgp-adj-rib-in`'s private `attrpool.Pool` (handle `InvalidHandle` for empty slices).
3. **Per-peer 16-byte `arrival` record:** Intern `(owner, conn, receipt, epoch)` in the peer's small provenance table (`uint8` handle) and optional `FilterStep` in a sparse step dictionary (`uint16`). Append a 16-byte `arrival` record (`dMsgID`, `attr` handle, `nh` index, `prov`, flags) into the peer's `arrival` chunk.
4. **NLRI classification & record storage:** Classify each NLRI into fixed-stride inline classes (`cV4` 4 B, `cV4P` 8 B, `cV6` 16 B, `cV6P` 20 B, `cV4Lab` 8 B/12 B, `cV4VPN` 16 B/20 B) or append variable/opaque NLRI wire bytes once into the peer's non-deduped byte arena (`cOpaque`). Push 12-byte `hdr` + body into the class's arrival-ordered chunk (`dseq` relative to chunk base) and update `peerTable.idx`.
5. **Read, filter, and binary replay:**
   - `Facts`, `Range`, `admits`: read `hdr` + `arrival` + `prov` directly with zero allocations and zero hex conversion.
   - `query_filters.go` & `rawNoLLGR`: read binary attribute bytes from the private `attrpool.Pool`; `queryRoutes` memoizes predicate verdicts per `attr` handle for the duration of the walk.
   - `buildReplayPage`, `buildFamilyReplayPage`, `selfReplayRoutes`, `replayPathCommand`: construct `rpc.StoredRoute` with binary `Attr`, `NextHop`, and `NLRI` slices directly from pool/record bytes (on `DirectBridge`, `RelayStoredRoute` reads them without JSON or hex conversion; on `ReplayPage` / forked RPC, `encoding/json` serializes them as base64).
   - `reactor_api_relay.go` (`relaySameRun` and `buildRelayUpdateWithScratch`): coalesce consecutive routes sharing identical binary `Attr` + `NextHop` + source provenance and feed `relayPayloadLen` / `writeRelayPayload` directly without hex decoding.

### Boundaries Crossed
| Boundary | How | Verified |
|---|---|---|
| Engine ↔ `bgp-adj-rib-in` (internal) | `DirectBridge` `StructuredEvent` in; `DirectBridge.RelayStoredRoute` (`rpc.StoredRoute` with `[]byte` fields, borrowed until return) out | No |
| Engine ↔ `bgp-adj-rib-in` (forked) | JSON `bgp.Event` in; JSON `RelayStoredRouteInput` (`[]byte` encoded as base64) out via same `engineOps` entry | No |
| `bgp-adj-rib-in` ↔ `bgp-rs` / `bgp-rr` | `DispatchCommand` (`ReplayRoutesCommand` / `ReplayPathCommand`) returning `ribevents.ReplayPage` (`[]rpc.StoredRoute` with base64-encoded `Attr`, `NextHop`, `NLRI`) | No |
| `bgp-rib` ↔ Engine (`DirectBridge` / JSON) | `SelectRoutesInput` carrying `*rpc.StoredRoute` with binary `Attr`, `NextHop`, `NLRI` | No |
| `bgp-adj-rib-in` ↔ `bgp-rpki` | `BatchValidate` in; `revalidate` JSON (`attr-hex`, `nhop-hex`, `nlri-hex`) out | No |

### Changed-Wire Census

**Search evidence:** Searched `pkg/`, `internal/`, `cmd/`, `test/`, and `docs/` for `StoredRoute`, `.AttrHex`, `.NextHopHex`, `.NLRIHex`, `attr-hex`, `next-hop-hex`, `nlri-hex`, and `relay-stored-route` across all Go, YANG, and `.ci` files. Positive controls: `replayStoredRoute` (`internal/component/bgp/plugins/adj_rib_in/rib.go`) as writer of `rpc.StoredRoute`, `buildRelayUpdateWithScratch` (`internal/component/bgp/reactor/reactor_api_relay.go`) as reader, and `ze-plugin-engine.yang` (`grouping stored-route-attributes`) as the schema. No external non-Go scripts under `scripts/`, `tools/`, or `examples/` reference `relay-stored-route` or `next-hop-hex`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| `ze-plugin-engine:relay-stored-route` (`rpc.StoredRoute`) | writer | `internal/component/bgp/plugins/adj_rib_in/rib.go` (`replayStoredRoute`), `rib_replay_path.go` (`replayPathCommand`, `replayFlowSpecsTo`), `relay_chunk.go` (`relayRouteJSONMax`) | Constructs `StoredRoute` from stored routes and bounds JSON chunk size against `rpc.MaxMessageSize` | Change: populate binary `Attr` (base attrs only, no 14/15), `NextHop`, `NLRI` and update `relayRouteJSONMax` for base64 lengths (`4*((n+2)/3)`) |
| `ze-plugin-engine:relay-stored-route` (`rpc.StoredRoute`) | writer | `internal/component/bgp/plugins/rib/rib_selected_dispatch.go`, `rib_origins.go`, `rib_query_selected.go`, `internal/core/bgp/ribevents/recovery.go` | Builds `*rpc.StoredRoute` inside `SelectedRoute` and recovery snapshots | Change: populate binary `Attr`, `NextHop`, `NLRI` |
| `ze-plugin-engine:relay-stored-route` (`rpc.StoredRoute`) | reader | `internal/core/ipc/yang/ze-plugin-engine.yang` (`grouping stored-route-attributes`), `pkg/plugin/rpc/types.go` (`StoredRoute`), `internal/component/plugin/server/dispatch_cached*.go` | Validates and unmarshals `attr-hex`, `next-hop-hex`, `nlri-hex` on the JSON RPC boundary | Change: replace with `attr`, `next-hop`, `nlri` (`type binary` in YANG, `[]byte` in `StoredRoute`) |
| `ze-plugin-engine:relay-stored-route` (`rpc.StoredRoute`) | reader | `internal/component/bgp/reactor/reactor_api_relay.go` (`relaySameRun`, `buildRelayUpdateWithScratch`), `relay_bound.go`, `relay_cold_source.go`, `relay_original_source.go`, `relay_recovery.go`, `relay_retire_original.go`, `reactor_api_selected.go`, `selected_origin.go` | Coalesces runs on `AttrHex` and hex-decodes `AttrHex`/`NextHopHex`/`NLRIHex` before `writeRelayPayload` | Change: read binary `Attr`, `NextHop`, `NLRI` directly (`bytes.Equal` in `relaySameRun`, zero `hex.DecodeString`) |
| `ze-plugin-engine:relay-stored-route` (`rpc.StoredRoute`) | reader | `internal/component/bgp/plugins/rs/` (`replay_read.go`, `server_validation.go`, `retained_membership.go`, `target_snapshot.go`), `internal/component/bgp/plugins/rr/` (`stored_admission.go`, `stored_flow_query.go`, `stored_membership.go`, `replay_run.go`, `validation.go`), external `.ci` replay suites (`test/plugin/adj-rib-in-replay-*.ci`, `bgp-rs-relay-aspath-transparency-forked.ci`) | Inspects `NLRIHex`/`AttrHex`/`NextHopHex` from `ReplayPage` and passes `StoredRoute` to `RelayStoredRoute` | Change Go readers to use binary `NLRI`/`Attr`/`NextHop` directly; `.ci` suites preserve end-to-end wire/CLI assertions unchanged |
| `adj-rib-in JSON (show and revalidate)` | writer | `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` (`queryRoutes`, `revalidateCommand`) | Emits `attr-hex`, `nhop-hex`, `nlri-hex` strings in JSON command answers | Preserve JSON keys (`attr-hex`, `nhop-hex`, `nlri-hex`) encoded on demand from binary; under Decision 1A, `attr-hex` omits types 14/15 sibling lists |
| `adj-rib-in JSON (show and revalidate)` | reader | `internal/component/bgp/plugins/rpki/rpki_reload.go` (`revalidateConfigSnapshotInInstance`), `test/plugin/adj-rib-in-query.ci` | Decodes `attr-hex` via `hex.DecodeString` and `attribute.NewAttributesWire` | Preserve: `AS_PATH` and base attributes are identical under Decision 1A |

### Integration Points
- `AdjRIBInManager` (`internal/component/bgp/plugins/adj_rib_in/rib.go`) - own private `attrpool.Pool` and per-peer `peerTable` compact store.
- `adjRIBHost` (`internal/component/bgp/plugins/adj_rib_in/host.go`) - isolate per-instance `AdjRIBInManager` while sharing process-private `attrpool.Pool` safely.
- `pkg/plugin/rpc.StoredRoute` & `ze-plugin-engine.yang` - binary `Attr`, `NextHop`, `NLRI` contract with `DirectBridge` borrow-until-return lifetime semantics.
- `reactor_api_relay.go` - direct binary read and `bytes.Equal` run coalescing in `relaySameRun`.

### Architectural Verification
| Check | Holds? | Evidence |
|---|---|---|
| No bypassed layers (data flows through the intended path) | Yes | Both `DirectBridge` and forked JSON routes pass through the single `engineOps` entry (`MethodRelayStoredRoute`), `DispatchCommand` (`ReplayRoutesCommand`), and bus send-permission gates; no plugin-to-plugin shared memory shortcut is added |
| No unintended coupling (components stay isolated) | Yes | `bgp-adj-rib-in` keeps its own private `attrpool.Pool`; no `attrpool.Handle` or internal pointer crosses the bus; `seqmap` stays untouched for `RecentUpdateCache` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `attrpool.Pool`, `DirectBridge.RelayStoredRoute`, `SelectedRoute` binary pattern, `nlrisplit`, and `relay_payload.go`; deletes `RawRoute` + `*Hex` fields |
| Zero-copy preserved where applicable (refs, not copies) | Yes | `DirectBridge` borrows `Attr`/`NextHop`/`NLRI` slices until `RelayStoredRoute` returns; filter/GR walks read pool bytes directly |
| Registration over hardcoding, outbound | Yes | Inline classes optimize common families while `cOpaque` + `nlrisplit` handles any registered family uniformly |
| Registration over hardcoding, inbound | Yes | YANG `grouping stored-route-attributes` updates in one place (`ze-plugin-engine.yang` + regen); no duplicate command lists or switches |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|---|---|---|---|---|---|
| A-1 | Real BGP tables exhibit substantial attribute sharing and multi-route UPDATE packing | `docs/architecture/pool-architecture.md` and `tmp/adj-rib-in-eval/findings.md` | Memory reduction depends more heavily on record/index shrinking (~3.5–5× instead of ~6×) | Benchmark on real RouteViews/RIPE RIS MRT dumps via `./le mrt` | unvalidated |
| A-2 | No consumer or `.ci` test requires sibling prefixes inside `attr-hex` for multi-NLRI MP UPDATEs | `relay_payload.go`, `rib_commands.go`, `query_filters.go`, `rawNoLLGR`, `rpki_reload.go` all skip/strip 14/15 | Any test asserting multi-NLRI `MP_REACH_NLRI` inside `show rib bgp \| adj-rib-in` `attr-hex` fails | Run full `adj_rib_in`, `rs`, `rr`, `rpki` unit + `.ci` suites | unvalidated |
| A-3 | `DirectBridge.RelayStoredRoute` consumes or copies borrowed `Attr`/`NextHop`/`NLRI` slices synchronously before returning (`RecentUpdateCache` / `SessionBuffer`) | `reactor_api_relay.go` (`buildRelayUpdateWithScratch` writes into reactor-owned `SessionBuffer` before returning) | Reactor holding a slice beyond `RelayStoredRoute` return would race with `attrpool` compaction or buffer reuse | Audit `reactor_api_relay.go` and test with `-race` + concurrent `attrpool` compaction | unvalidated |
| A-4 | `(msgID, connectionID)` uniquely identifies a received route generation across `Validate()` recovery sequence bumps | `rib.go` (`MsgID`, `ConnectionID`), `rib_validation.go` | Zero `MsgID` in legacy unit tests could tie two announcements on one connection | Supply monotonic per-store fallback generation when `msgID == 0` | unvalidated |
| A-5 | Using `attrpool.Pool` meets practical memory goals with non-blocking compaction | `attrpool/pool.go` (~50 B/unique blob overhead vs ~22 B custom pool) | High-cardinality 1-route/UPDATE tables exceed acceptable heap target | Measure on real MRT dumps in Phase 5; if needed, compact `attrpool`'s index in a shared improvement | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|---|---|---|---|
| R-1 | Multi-family UPDATE (IPv4 body NLRI + IPv6 `MP_REACH_NLRI`) or RFC 8950 IPv4-over-IPv6 next hop misclassified during attribute stripping | Wrong next-hop or missing/extra attribute on IPv4/IPv6 combined UPDATE | Strip `MP_REACH_NLRI` (14), `MP_UNREACH_NLRI` (15), and legacy `NEXT_HOP` (3) uniformly into `attrpool`, keeping each route's exact `NextHop` bytes (4, 16, or 32) so `relay_payload.go` reconstructs body vs `MP_REACH` cleanly |
| R-2 | Malformed attribute tail causes `scanAttrBlock` / `nextAttr` infinite loop or mis-split | Hang/timeout in randomized malformed-input test | Check `ok == false` immediately and preserve tail verbatim once in base attrs |
| R-3 | `DirectBridge` caller modifies or holds borrowed `StoredRoute` byte slices after `RelayStoredRoute` returns, or `attrpool` compacts concurrently | Data race under `-race` or corrupted wire UPDATE | Copy into `SessionBuffer` synchronously inside `buildRelayUpdateWithScratch` (already how `writeRelayPayload` works) and hold `attrpool` read/ref guard during slice build |
| R-4 | `source_policy.go` ABA false match on recycled `arrival` slot | Replaced route restamped in `abortSourcePolicy` | Pin `(msgID, connectionID)` (plus per-store fallback generation for zero `msgID`) |
| R-5 | Synchronous `tidy` pauses on 1M-route withdraw bursts | High max single-op latency in withdraw benchmark | Track chunk `live uint16` for O(1) dead-chunk drop and raise `tidy` threshold to `live/2 + 256`; `attrpool` already compacts incrementally |
| R-6 | Post-churn bloat in `arrival` / opaque arena | Heap/route stays high after 50% peer drop | Keep `arrival` chunks and opaque arena inside `peerTable` so `DropPeer` frees 100% in O(1) |
| R-7 | Network-reachable panic on `attrpool.ErrPoolFull` or `ErrDataTooLarge` | Crash on large/flooded table | Return error cleanly, fail closed for the update, and report under `bgp-adj-rib-in` doctor code |
| R-8 | Base64 expansion in `relayChunkEnd` (`relay_chunk.go`) miscalculates JSON frame size and overflows `rpc.MaxMessageSize` | Forked `RelayStoredRoute` frame rejected as >16 MB | Update `relayRouteJSONFixed` and `relayRouteJSONMax` for `attr`/`next-hop`/`nlri` base64 lengths (`4*((n+2)/3)`) and pin with `TestRelayRouteJSONMaxBoundsMarshal` |

## Blast Radius

| Question | Answer |
|---|---|
| What breaks if this is wrong? | Adj-RIB-In storage, RPKI validation eligibility, source-policy abort/restore, GR cleanup, `show rib bgp \| adj-rib-in`, or `StoredRoute` relay/replay across `reactor`, `rib`, `rs`, `rr` could drop, corrupt, or fail to coalesce routes. |
| How is it reverted? | Git revert of this spec's commits across the listed subsystems; no persistent on-disk `statestore` schema or operator config syntax changes. |
| Who else touches this path? | `bgp-rs`, `bgp-rr`, `bgp-rib`, `bgp-rpki`, `bgp-gr`, `reactor`, `pkg/plugin/rpc`, and `ze-plugin-engine.yang` consumers. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|---|---|---|---|
| `handleReceivedStructured` (DirectBridge UPDATE) | → | Compact store ingest, `attrpool` interning, binary `selfReplayRoutes` + `DirectBridge.RelayStoredRoute` | `TestCompactStoreStructuredIngestAndBinaryRelay` |
| `handleReceived` (forked JSON UPDATE) | → | Compact store ingest, `buildReplayPage` (base64 `ReplayPage`), and JSON `RelayStoredRoute` | `TestCompactStoreJSONIngestAndReplay` |
| `show rib bgp \| adj-rib-in` (`queryRoutes`) | → | Direct binary attribute filter with per-handle memoization | `TestCompactStoreShowQueryAndBinaryFilter` |
| `handleSourcePolicy` (`source_policy.go`) | → | `(msgID, connectionID)` pin prepare/apply/abort/finalize | `TestCompactStoreSourcePolicyAbortNoABA` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | Randomized and targeted sequences covering announce, replace, withdraw, multi-family UPDATE (body IPv4 + IPv6 `MP_REACH`), RFC 2545 32-byte IPv6 next hop, RFC 8950 IPv4-with-IPv6 next hop, ADD-PATH (including `PathID == 0`), labeled IPv4/IPv6, VPNv4/VPNv6, EVPN/FlowSpec, non-canonical prefix lengths, RPKI validate + recovery re-sequencing, `ImportFiltered`, GR `retain`/`NO_LLGR` cleanup, `source_policy` abort/finalize, and `DropPeer` | Every field of `Facts`, `Stored`, `Range`, `FilteredCount`, `Len`, and relayed wire UPDATEs matches current behavior (with base attributes only stored for `Attr` per Decision 1A), leaving zero live entries or leaks after draining all peers | Base `Attr` omits `MP_REACH_NLRI` (14), `MP_UNREACH_NLRI` (15), and legacy `NEXT_HOP` (3) per Decision 1A; no other field or count may differ |
| AC-2 | Binary `rpc.StoredRoute` (`Attr`, `NextHop`, `NLRI` `[]byte`) across `DirectBridge.RelayStoredRoute`, forked JSON `RelayStoredRoute`, `ribevents.ReplayPage` (`bgp-rs` / `bgp-rr`), and `rpc.SelectedRoute` (`bgp-rib`) | Both compiled-in (`DirectBridge` zero-hex borrow) and forked (JSON base64) paths deliver identical wire UPDATEs in `reactor`, preserve `relaySameRun` multi-route UPDATE coalescing, and pass `TestRelayRouteJSONMaxBoundsMarshal` under `rpc.MaxMessageSize` | Only legacy `*Hex` fields are removed per `ai/rules/no-layering.md`; no route or family may fall back to hex transport |
| AC-3 | Loading real recorded RouteViews/RIPE RIS MRT tables (grouped and ungrouped) and synthetic exchange, full IPv4/IPv6, labeled, VPN, and 50%-peer-drop churn tables | Live heap/route, GC pause time, and peer-up replay time improve substantially vs today; `DropPeer` frees 100% of departed peer `arrival`, `hdr`, index, and opaque-arena memory in O(1); `attrpool` compacts incrementally without blocking | Remaining attributes/provenance actively referenced by surviving peers stay allocated inside the plugin-private `attrpool.Pool` |
| AC-4 | `show rib bgp \| limit ... \| adj-rib-in` attribute filters (`community`, `path`, `regexp`, `origin`, `community-list`, `as-path-list`) and GR `rawNoLLGR` | Both inspect binary `attrpool` slices directly with zero per-route `hex.DecodeString` calls, and `queryRoutes` memoizes filter verdicts per `attr` handle per walk | Hex encoding runs only for final `show` / `revalidate` JSON string fields (`attr-hex`, `nhop-hex`, `nlri-hex`) of emitted rows |
| AC-5 | Malformed attribute tails, empty attr/nhop slices, non-AFI-1 short prefixes, full-table withdrawals, and simulated `attrpool` exhaustion | Zero panics and zero infinite loops; full withdrawals drop dead chunks in O(1) with bounded max single-op latency; `attrpool` errors fail closed and raise a doctor report | Rejected malformed/overflow entries are excluded cleanly while healthy peers and routes continue |
| AC-6 | Multi-VRF (`adjRIBHost`) DirectBridge and forked JSON runs | All VRFs isolate route keys, provenance, validation state, and replay cursors identically across both transports | None |
| AC-7 | Source inspection across changed packages after implementation | `RawRoute` and `seqmap` usage inside `adj_rib_in`, and `*Hex` fields on `rpc.StoredRoute` / `ze-plugin-engine.yang`, are completely deleted (`ai/rules/no-layering.md`) | `seqmap.Map` stays in `internal/core/seqmap` for non-`adj_rib_in` callers; `show`/`revalidate` JSON keys (`attr-hex`, `nhop-hex`, `nlri-hex`) stay preserved |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|---|---|---|
| 1 | Runs a route server or transit router with large tables and reconnects a peer (internal or `process separate;`) | `reactor` -> `DirectBridge`/JSON -> `adj_rib_in` compact store + private `attrpool` -> binary `ReplayPage` / `RelayStoredRoute` -> `relaySameRun` coalesced `writeRelayPayload` | `test/plugin/adj-rib-in-replay-on-peerup.ci`, `test/plugin/bgp-rs-relay-aspath-transparency-forked.ci`, `TestCompactStoreStructuredIngestAndBinaryRelay` |
| 2 | Queries `show rib bgp \| limit community 65000:100 \| adj-rib-in` | `cli`/`api` -> `adj_rib_in` `queryRoutes` -> binary `matchesWireAttrs` (memoized per attr handle) -> JSON rows | `test/plugin/adj-rib-in-query.ci`, `TestCompactStoreShowQueryAndBinaryFilter` |
| 3 | Runs RPKI validation, GR `NO_LLGR` cleanup, and RFC 8212 source-policy abort | `batch-validate` / `cleanupValidationConnectionLocked` / `handleSourcePolicy` -> binary `rawNoLLGR` and `(msgID, connectionID)` pin verification | `test/plugin/rfc8212-ebgp-no-import-policy.ci`, `test/plugin/gr-retained-count-on-tcp-loss.ci`, `TestCompactStoreSourcePolicyAbortNoABA` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|---|---|---|
| `TestCompactStoreRandomizedEquivalence` | 60k+ random ops across all families, multi-family UPDATEs, RFC 8950, RFC 2545, ADD-PATH zero PathID, malformed tails, empty blobs, and `DropPeer` drain | |
| `TestCompactStoreStructuredIngestAndBinaryRelay` | DirectBridge `handleReceivedStructured` -> compact store -> binary `selfReplayRoutes` + `relaySameRun` coalescing | |
| `TestCompactStoreJSONIngestAndReplay` | Forked JSON `handleReceived` -> compact store -> base64 `ReplayPage` / `RelayStoredRoute` | |
| `TestCompactStoreShowQueryAndBinaryFilter` | Zero-hex-decode `query_filters.go` + per-handle caching + `rawNoLLGR` | |
| `TestCompactStoreSourcePolicyAbortNoABA` | `prepareSourcePolicy` -> `Withdraw` + slot reuse -> `abortSourcePolicy` ABA rejection | |
| `TestCompactStoreChunkReclaimAndLatency` | Per-peer `DropPeer` O(1) reclamation, O(1) dead chunk drop, and bounded max op latency | |
| `TestCompactStorePoolExhaustionFailsClosed` | `attrpool` exhaustion fails closed with doctor diagnostic without panicking | |
| `TestRelayRouteJSONMaxBoundsMarshal` | Exact `relayRouteJSONMax` bound against `encoding/json` with base64 `Attr`/`NextHop`/`NLRI` | |
| `BenchmarkCompactStoreMemoryAndReplayMRT` | Real MRT dump memory/route, GC pause, ingest, filter, binary replay, and withdraw max latency | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|---|---|---|---|---|
| `prefixLen` (IPv4/IPv6 inline vs opaque) | 0–32 (IPv4 inline) / 0–128 (IPv6 inline) / 0–253 (opaque) | 32 / 128 / 253 | N/A (`uint8`) | 254 (`plenNLRI` sentinel) / 255 (invalid) |
| `dseq` / `dMsgID` | 0–4294967295 delta from chunk base | 4294967295 | N/A | > 4294967295 starts new chunk |
| `StoredRoute` base64 JSON chunk bound | 1 to `relayChunkBudget` bytes (`rpc.MaxMessageSize - 4096`) | `relayChunkBudget` | 0 (empty slice = no-op) | `> relayChunkBudget` splits to next chunk |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|---|---|---|---|
| `adj-rib-in-replay-on-peerup` | `test/plugin/adj-rib-in-replay-on-peerup.ci` | Peer-up replay via binary `StoredRoute` | |
| `adj-rib-in-replay-addpath-source` | `test/plugin/adj-rib-in-replay-addpath-source.ci` | ADD-PATH binary replay framing | |
| `bgp-rs-relay-aspath-transparency-forked` | `test/plugin/bgp-rs-relay-aspath-transparency-forked.ci` | Forked `bgp-rs` / `bgp-adj-rib-in` base64 replay over JSON-RPC | |
| `adj-rib-in-query` | `test/plugin/adj-rib-in-query.ci` | `show rib bgp \| adj-rib-in` queries and binary attribute filters | |
| `rfc8212-ebgp-no-import-policy` | `test/plugin/rfc8212-ebgp-no-import-policy.ci` | Source-policy prepare/apply/abort/finalize | |
| `gr-retained-count-on-tcp-loss` | `test/plugin/gr-retained-count-on-tcp-loss.ci` | GR retention and `NO_LLGR` cleanup | |
| `rfc2545-condition-flip-forked-adj-rib-in` | `test/plugin/rfc2545-condition-flip-forked-adj-rib-in.ci` | Forked 32-byte IPv6 global+link-local next-hop replay | |

### Interop Tests (Scope: plugin)
N-A — External BGP wire packets are unchanged; existing FRR/BIRD/GoBGP interop suites continue validating wire behavior across `relay_payload.go`.

## Subsystems changed
- `internal/component/bgp/plugins/adj_rib_in` - replace `seqmap`/`RawRoute` hex storage with compact binary columnar store + private `attrpool.Pool`, base-attribute pooling, binary filters/GR, and binary `StoredRoute` production.
- `pkg/plugin/rpc` - replace `AttrHex`/`NextHopHex`/`NLRIHex` on `StoredRoute` with binary `Attr`/`NextHop`/`NLRI` (`[]byte`) and document `DirectBridge` slice lifetime contract.
- `internal/core/ipc/yang` - replace `attr-hex`/`next-hop-hex`/`nlri-hex` in `ze-plugin-engine.yang` (`grouping stored-route-attributes`) with `attr`/`next-hop`/`nlri` (`type binary`) and regenerate compiled schema.
- `internal/component/bgp/reactor` - read binary `StoredRoute` fields directly in `relay_api_relay.go` and `selected` paths without hex decoding.
- `internal/component/bgp/plugins/rib` - update `SelectedRoute` / `StoredRoute` producers to pass binary `Attr`/`NextHop`/`NLRI`.
- `internal/component/bgp/plugins/rs` - update `StoredRoute` readers to consume binary `Attr`/`NextHop`/`NLRI`.
- `internal/component/bgp/plugins/rr` - update `StoredRoute` readers to consume binary `Attr`/`NextHop`/`NLRI`.
- `internal/core/bgp/ribevents` - update `StoredRoute` recovery/replay helpers if referencing `*Hex` fields.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|---|---|---|
| YANG schema (new RPCs/config) | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` (`grouping stored-route-attributes`: replace `attr-hex`/`next-hop-hex`/`nlri-hex` with `attr`/`next-hop`/`nlri` `type binary`, regenerate `compiled.go`) |
| YANG validation constraints | Yes | `internal/core/ipc/yang/ze-plugin-engine.yang` (`nlri` carries `type binary { length "1..max"; }`, `mandatory true`, matching `key-nlri`) |
| YANG custom validators | N-A | No custom YANG validator needed |
| CLI commands/flags | No | Operator CLI commands unchanged |
| CLI grammar (keyword before value) | N-A | No CLI grammar changes |
| Editor autocomplete | N-A | No config or command token additions |
| Functional test for new RPC/API | Yes | Existing `test/plugin/adj-rib-in-replay-*.ci` and `bgp-rs-relay-aspath-transparency-forked.ci` prove both `DirectBridge` and JSON base64 `relay-stored-route` |
| Pipe completeness | No | Existing `queryRoutes` pipe handling preserved |
| Env var registration | N-A | No new environment variables |
| Doctor check for runtime dependencies | Yes | `internal/component/bgp/plugins/adj_rib_in/register_doctor_codes.go` — report `attrpool` exhaustion via existing `bgp-adj-rib-in` doctor/issuequeue diagnostics |
| Doctor code per problem class | Yes | `internal/component/bgp/plugins/adj_rib_in/register_doctor_codes.go` — ensure pool-capacity error reports under a registered code rather than panicking |
| Prometheus counters/metrics | No | Existing `adj_rib_in` gauges unchanged |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new BGP family, capability, or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|---|---|---|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Internal memory & RPC efficiency optimization |
| 2 | Config syntax changed? | No | No config changes |
| 3 | CLI command added/changed? | No | No CLI command changes |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md` (`StoredRoute` fields `attr`, `next-hop`, `nlri` base64 binary) |
| 5 | Plugin added/changed? | No | `bgp-adj-rib-in` registration unchanged |
| 6 | Has a user guide page? | No | `docs/guide/route-reflection.md` describes behavior without naming `StoredRoute` hex fields |
| 7 | Wire format changed? | No | BGP wire format unchanged |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md` (`StoredRoute` schema) |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Preserves RFC 4271/4760/7911/8212/8277/8950 behavior |
| 10 | Test infrastructure changed? | No | Standard Go unit/bench + `.ci` tests |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/architecture.md`, `docs/architecture/bgp/structural-forwarding.md` |
| 13 | Route metadata keys added/changed? | No | `show` JSON keys unchanged |
| 14 | Prometheus counters added/changed? | No | Unchanged |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Unchanged |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `170` anchored docs + `80` declared design docs via `./le spec citation anchors`; `18` docs reference `AttrHex`/`NextHopHex`/`NLRIHex`/`RawRoute`/`StoredRoute`, led by `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/architecture/api/ipc_protocol.md`, `docs/architecture/api/architecture.md`, `docs/architecture/plugin/plugin-system.md`, and `docs/architecture/bgp/structural-forwarding.md` (updated in Phase 5; remaining docs reference unchanged boundaries) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Check `docs/architecture/api/process-protocol.md` and `docs/plugin-development/protocol.md` for `attr-hex` examples |

### Public Pages

Operators see no CLI or config change; external plugin authors using `rpc.StoredRoute` / `ze-plugin-engine:relay-stored-route` see binary/base64 `attr`, `next-hop`, and `nlri` fields documented in `docs/plugin-development/protocol.md` and `docs/architecture/api/process-protocol.md`.

## Design presentation

### What changes

`bgp-adj-rib-in` replaces per-route heap-allocated `RawRoute` hex structs and `seqmap` Go maps with pointer-free, arrival-ordered binary record chunks, per-peer 16-byte UPDATE records, a 5-byte tagged open-addressing index, and a plugin-private `attrpool.Pool` storing base attributes only (with `MP_REACH_NLRI` 14, `MP_UNREACH_NLRI` 15, and legacy `NEXT_HOP` 3 stripped). At the same time, `rpc.StoredRoute` and `ze-plugin-engine.yang` switch from hex strings to binary `[]byte` fields (`Attr`, `NextHop`, `NLRI`), so compiled-in `DirectBridge` `RelayStoredRoute` passes slices directly without hex encoding/decoding (~4× faster replay) and separate-process JSON RPC uses compact base64 (~33% smaller).

### Before and after

1. **Memory footprint on a 400k-route exchange table (1,000 peers, 25% IPv6):**
   - Before: ~398–399 bytes/route (~159 MB live heap, ~1.8M heap objects, ~9 ms GC pause), rising to ~844 bytes/route after full churn.
   - After: compact pointer-free chunks + private `attrpool` shrink heap by ~5–6× and GC pauses by ~2–2.5×, and `DropPeer` reclaims 100% of a departed peer's `arrival`, `hdr`, index, and opaque-arena memory in O(1).
2. **Peer-up replay (`DirectBridge` and forked JSON):**
   - Before: `adj_rib_in` stored and sent hex strings (including duplicated multi-NLRI `MP_REACH_NLRI` lists) over `RelayStoredRoute`, and `reactor` hex-decoded them back into bytes and stripped 14/15.
   - After: `adj_rib_in` stores base binary attributes once in `attrpool` and passes `[]byte` directly over `DirectBridge` (or base64 over forked JSON), keeping `relaySameRun` UPDATE coalescing intact and eliminating per-route hex encode/decode.
3. **Filtered `show rib bgp | limit community ... | adj-rib-in` and GR `rawNoLLGR`:**
   - Before: hex-decoded `RawRoute.AttrHex` on every visited route.
   - After: inspects binary `attrpool` slices directly with zero hex decode and caches filter predicates per `attr` handle during a walk.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Keep `rpc.StoredRoute` as hex strings first (two-step migration) | Leaves compiled-in replay paying avoidable hex encode/decode overhead across `DirectBridge` when `DirectBridge` and `SelectedRoute` already show the clean binary `[]byte` pattern |
| Build a second custom attribute pool in `adj_rib_in` | Adds a second pool implementation with stop-the-world copy compaction instead of reusing `attrpool`'s existing sharded non-blocking double-buffer compaction |
| Keep verbatim multi-NLRI `MP_REACH_NLRI` / `MP_UNREACH_NLRI` per route | Wastes memory (~20 B/route on IPv6), bloats IPC replay frames, and breaks `relaySameRun` UPDATE coalescing |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|---|---|---|
| C-1 | `MP_REACH_NLRI` storage & sibling prefixes | (a) Base attributes only — drop sibling routes (Recommended); (b) Keep verbatim | Option A (Thomas, 2026-12-31) |
| C-2 | Replay wire contract (`rpc.StoredRoute`) | (a) Keep hex strings now; (b) Switch to binary `[]byte` together in this spec | Option B (Thomas, 2026-12-31) |
| C-3 | Attribute pool implementation | (a) Reuse private `attrpool.Pool` instance (Recommended); (b) Custom compact pool | Option A (Thomas, 2026-12-31) |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- define the store interface inside `adj_rib_in`, declare any pool-exhaustion doctor code, and add failing wiring/equivalence tests (`TestCompactStoreStructuredIngestAndBinaryRelay`, `TestCompactStoreJSONIngestAndReplay`, `TestCompactStoreShowQueryAndBinaryFilter`, `TestCompactStoreSourcePolicyAbortNoABA`).
   - Tests: `TestCompactStoreStructuredIngestAndBinaryRelay`, `TestCompactStoreJSONIngestAndReplay`, `TestCompactStoreShowQueryAndBinaryFilter`, `TestCompactStoreSourcePolicyAbortNoABA`
   - Verify: wiring tests compile against the new seams and fail before implementation.
2. **Phase: Binary `rpc.StoredRoute` & `ze-plugin-engine.yang` contract** -- replace `AttrHex`/`NextHopHex`/`NLRIHex` with `Attr`/`NextHop`/`NLRI` (`[]byte` / YANG `type binary`), regenerate YANG compiled Go, update `DirectBridge` lifetime docs, `reactor_api_relay.go` (`relaySameRun` + `buildRelayUpdateWithScratch`), `relay_payload.go` (`writeRelayPayload` inserting re-synthesized `NEXT_HOP` type 3 in ascending RFC 4271 §5 type-code order before the first attribute with type > 3 when no `MP_REACH_NLRI` span is present, verified against exact-hex relay tests), `rib`, `rs`, `rr`, `ribevents`, `relay_chunk.go` base64 bounds, and test fixtures.
   - Tests: `TestRelayRouteJSONMaxBoundsMarshal`, `adj-rib-in-replay-on-peerup.ci`, `bgp-rs-relay-aspath-transparency-forked.ci`
   - Verify: scoped `rpc`, `reactor`, `rib`, `rs`, `rr`, `adj_rib_in` tests pass.
3. **Phase: Compact binary store core in `adj_rib_in`** -- implement 5-byte open-addressing `index`, per-peer arrival-ordered `class` chunks (`cV4`, `cV4P`, `cV6`, `cV6P`, `cV4Lab`, `cV4VPN`, `cOpaque` with O(1) empty-chunk drop and `live/2 + 256` compaction), per-peer 16-byte `arrival` + `prov` + opaque arena, and private `attrpool.Pool` integration with base-attribute stripping and non-panicking capacity handling.
   - Tests: `TestCompactStoreRandomizedEquivalence`, `TestCompactStoreChunkReclaimAndLatency`, `TestCompactStorePoolExhaustionFailsClosed`
   - Verify: randomized equivalence passes across all families, multi-family UPDATEs, malformed tails, and drain checks.
4. **Phase: Ingest, validation, source-policy, replay, and binary query filters** -- delete `RawRoute` and `seqmap` usage inside `adj_rib_in`; wire structured/JSON ingest, `applyDecision` / `Validate()` recovery, `(msgID, connectionID)` `source_policy.go` pins, binary `rawNoLLGR`, `buildReplayPage`/`buildFamilyReplayPage`, and memoized binary `queryRoutes`.
   - Tests: all `adj_rib_in` unit tests and `.ci` suites (`adj-rib-in-query.ci`, `rfc8212-ebgp-no-import-policy.ci`, `gr-retained-count-on-tcp-loss.ci`, `rfc2545-condition-flip-forked-adj-rib-in.ci`)
   - Verify: all scoped unit and `.ci` tests pass.
5. **Phase: Real-MRT verification & documentation updates** -- benchmark heap/route, GC pause, replay throughput, and max withdraw op latency on real recorded MRT tables via `./le mrt`, and update `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, and anchored pages.
   - Tests: `BenchmarkCompactStoreMemoryAndReplayMRT`
   - Verify: `./le doc check` passes and benchmark figures are recorded.

### Critical Review Checklist

| Check | What to verify for this spec |
|---|---|
| Completeness | Every AC-1..AC-7 has an implementation and test |
| No layering | Zero `RawRoute`, `seqmap`, or `*Hex` fields on `rpc.StoredRoute` remain |
| Bus & process boundaries | Private `attrpool.Pool` per plugin (no shared handles across bus); `bgp-rs`/`bgp-rr` still fetch pages via `DispatchCommand` |
| DirectBridge slice safety | `buildRelayUpdateWithScratch` copies borrowed slices synchronously before returning |
| ABA-free `source_policy.go` | Pinned routes match `(msgID, connectionID)` rather than recycled `arr` indices |

### Deliverables Checklist

| Deliverable | Verification method |
|---|---|
| Compact binary store + private `attrpool` in `internal/component/bgp/plugins/adj_rib_in` | `go test ./internal/component/bgp/plugins/adj_rib_in/...` |
| Binary `rpc.StoredRoute` + `ze-plugin-engine.yang` + `reactor`/`rib`/`rs`/`rr` updates | `go test ./pkg/plugin/rpc/... ./internal/component/bgp/...` |
| Updated `process-protocol.md`, `protocol.md`, and `rib-storage-design.md` | `./le doc check` / `./le spec citation anchors` |
| Real-MRT benchmark figures | `go test -bench=BenchmarkCompactStore ./internal/component/bgp/plugins/adj_rib_in` |

### Security Review Checklist

| Check | What to look for |
|---|---|
| Hash-collision DoS | Random per-process seed in open-addressing hash index prevents peer-crafted collision storms |
| Malformed wire input | Malformed attribute tails (`scanAttrBlock` / `nextAttr` `ok == false`) never loop or slice out of bounds |
| Resource exhaustion | `attrpool` limits fail closed with doctor diagnostic instead of panicking; departing peers free 100% of peer tables in O(1) |

### Failure Routing

| Failure | Route To |
|---|---|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read Current Behavior and existing tests; if misunderstood → RESEARCH |
| Lint failure | Fix inline; if architectural → DESIGN |
| Functional test fails | Check AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- Auditing the bus and `DirectBridge` showed two crucial things: `tmp/adj-rib-in-eval`'s per-route `MP_REACH_NLRI` synthesis would break `relaySameRun` UPDATE coalescing (`Attr == Attr`), whereas stripping 14/15/3 to base attributes preserves full coalescing; and `DirectBridge.RelayStoredRoute` already bypasses JSON, so switching `rpc.StoredRoute` from hex strings to `[]byte` (like `SelectedRoute.KeyNLRI`) unlocks zero-hex fast-path replay cleanly on both transports.

## Owned journal rows

| Class file | Date | Surface (short) |
|---|---|---|

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|---|---|---|
| Base attributes only (Decision 1A) | Single-route `MP_REACH_NLRI` per route, or verbatim 14/15 | Preserves `relaySameRun` coalescing, cuts IPv6 memory, avoids `O(K²)` IPC bloat, and `relay_payload.go` already strips 14/15 |
| Binary `[]byte` `rpc.StoredRoute` (Decision 2B) | Keep hex `rpc.StoredRoute` for a later spec | `DirectBridge.RelayStoredRoute` already exists; replacing `*Hex` with `[]byte` eliminates hex encode/decode immediately and shrinks forked JSON via base64 |
| Private `attrpool.Pool` instance (Decision 3A) | Custom `adj_rib_in` blob pool | Keeps one pool codebase with incremental compaction and `memguard`, with zero cross-plugin handle sharing |
| Per-peer 16 B `arrival` + inline `cV4Lab`/`cV4VPN` + non-deduped opaque arena | Global 32 B `arrival` + deduped `nlris` `blobPool` | Reclaims 100% of departed peer records in O(1) and removes ~40–50 B/route of labeled/VPN padding and duplicate storage |
| Pin `(msgID, connectionID)` in `source_policy.go` | Pin `arr` index or keep `*RawRoute` pointers | Prevents ABA false matches across slot reuse while surviving `Validate()` sequence bumps |

## Known Limitations

- `prePolicyStore` (`pre_policy_store.go`) is an opt-in bounded view with a separate lifecycle and is left unchanged in this spec.

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
- [ ] Feature code integrated (`internal/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A with reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/engineering/spec-compact-adj-rib-in-storage.md` only, in the same `./le commit create` script
