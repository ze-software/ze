# Spec: withdraw only the routes a peer was sent

| Field | Value |
|-------|-------|
| Status | ready |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Egress withdrawal bookkeeping must reflect routes actually advertised to each destination. In four active cases (three direct/forward egress bookkeeping gaps and one full `bgp-rib` best-path interner table), a peer keeps a route it must lose or receives an announcement after withdrawing it. |
| Scope | protocol |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Bucket: release fix. Originally opened for spurious egress withdrawals (`AC-1..AC-10`, superseded on HEAD by `010e649057` and `c8a2168953`); now owns four active unfixed held-route / best-path-purge withdrawal defects (`AC-11..AC-14`) plus the remaining GR/LLGR export-deny interop scenario `bgp-stale-route-export-deny-frr`.

## Task

### Original scope (`AC-1..AC-10`, landed on HEAD; see Disposition)

Commit `f93a30fbfc` made every forward withhold gate convert a refused UPDATE into an unconditional withdrawal. Owner decision (Thomas, 2026-10-04, "Track exported routes") and RFC 4271 Section 9.1.3 require Ze to track, per destination peer, which paths were actually advertised and withdraw only those. Commit `010e649057` ("bgp: withdraw a withheld route only where it was advertised") and `c8a2168953` ("halve adjRIBOutRoute and reclaim mass-withdrawal memory") landed that core mechanism via `Session.beginAdjOut`, `adjOutWrite.allow`, `adjOutWrite.filter`, and `adjRIBOut`.

### Added on 2026-12-23: held routes that must be withdrawn and are not (`AC-11..AC-13`)

Three egress withdrawal defects still leave a peer holding (or later receiving) a route it must lose:

1. **A plugin's withdraw command with a closed and full queue (`AC-11`).** A peer's operation queue (`Peer.opQueue`, queued when not established or draining initial routes) is closed and full. A plugin withdraws a route that no other plugin holds. `withdrawDirectWithOwnership` removes the plugin's record from `directOriginTable`, and `writeWithdrawNLRIBatch` cannot queue the withdrawal into `Peer.opQueue` (`ErrOpQueueFull`). The plugin's own announcement may still sit in `Peer.opQueue` and be sent on drain, and any version the peer already holds stays on the wire. Ending the plugin already settles both through `endPastQueue` and `replacePastQueue` (`origin_behind.go`). When `batch.RestoreConfigured` is set while queued, `restoreConfiguredWhere` also removes kept NLRIs without retiring `owner`'s queued announcements.
2. **An older version denied while a newer command writes (`AC-12`).** `recordAnnounced` inserts a command's version into `directOriginTable` just before `sendBatchUpdate` writes, so `directOriginTable.behind` treats it as live. If export policy denies another participant's older version during that window, `offerBehind` stops without withdrawing the older held route. If the newer command then ends without writing (session/context deadline or cancellation), `restoreUnsent` calls `restoreEarlier` and settles nothing (and if the newer command gets an unanswered filter `markUnanswered`, `passOverVersion` marks it `withheld` and settles nothing either), leaving the peer with the route that the denied version was to replace.
3. **A forwarded route whose export change cannot be built (`AC-13`).** Every export filter answered and accepted the route, but the requested rewrite failed to build (`runEgressPolicyChainASN4ForPeer` returns `egressStepResult{failed: true, unbuilt: true}`). `forwardUpdateSection` reads `res.failed` alone, treats it like an unanswered filter drop (`tally.owed++`), keeps the peer's held version, and reports a retry as owed even though retrying yields the same build failure. `reactorForwardRSSectionResult` likewise checks `if res.failed` alone and defers the destination via `skipped` to the plugin rail. Originated routes already withdraw the held version via `errExportRewriteUnbuilt`; unanswered filters (no filter answer yet) must still drop without withdrawing.

### Added on 2026-12-30: a full best-path table keeps a removed route (`AC-14`)

4. **A full `bestPrevInterner` table in `bgp-rib` (`AC-14`).** `bgp-rib` encodes each best path using 16-bit indices into three 65536-entry tables on `bestPrevInterner`: peers (`peers`, `peerOwners`, `peerRefs`, `peersFree`), next hops (`nextHops`), and metrics (`metrics`, storing MED/AIGP). `internNextHop` and `internMetric` never free unused slots, and all three tables reject new values at 65536 (`doctor-bgp-best-change-untracked`). When any table fails to intern a surviving best path, `checkRouteBestChangeLocked` marks the prefix `unrecorded` and returns before updating `bestPrevStore`, Loc-RIB, or neighbor advertisements. On a non-session purge leaving another path, the removed route remains in Loc-RIB and neighbors; on a session-end purge, `purgeBestPrevSlot` removes the record first and `emitPurgedWithdraws` + `withdrawIfUnheld` drop the removed route but withdraw the prefix completely instead of failing over to the surviving path.

### HEAD Reconciliation (`2026-12-31`)

Read-only verification against `HEAD` confirmed:
- `AC-1..AC-10` remain settled on `HEAD`: an exhaustive scan of `bufWriter.Write` and `conn.Write` under `internal/component/bgp/` confirmed zero BGP UPDATE writers bypass `Session.beginAdjOut` (`session_write.go` `writeUpdateBodyWithOptions`, `writeMessageHeld`, `SendRawMessage`, `writeRawPacketHeld`). `AC-8` (BoRR/EoRR bracket + explicit withdrawal) and `AC-10` (`adj_rib_out_reclaim_test.go`) are unit-tested. Per Thomas's 2026-12-31 ruling (`C-2(a)`), this spec adds the missing `AC-7` duplicate-LLGR-withdrawal unit test and accepts `010e649057` + `c8a2168953` as settling `AC-1..AC-10`, omitting extra `AC-1..AC-10` FRR/`.ci`/perf validation campaigns from this P1 fix.
- `AC-11`, `AC-12`, `AC-13`, and `AC-14` are all **UNFIXED** on `HEAD`. Per Thomas's 2026-12-31 ruling (`C-1(a)`), `AC-14` eliminates the 65536 cap via widened pointer-free 24-byte `bestPrevRecord` indices plus refcount/free-lists and retires `doctor-bgp-best-change-untracked`, `unrecorded`/`opaqueUnrecorded` maps, and unrecorded interner-overflow `show rib` UI rows.
- `bgp-stale-route-export-deny-frr` (moved here 2026-12-30 for commit `1e65b6d4bb`: `decideStaleReadvertise`, `sendStaleReadvertiseUnit`, `runStaleChain`) is **ABSENT** from both `test/interop/scenarios/` and `internal/le/interoplab/bgp/`.

**Goal:** Every withdrawal defect in `AC-11..AC-14` is resolved so a peer never holds (or later receives) a route withdrawn by an ended/withdrawing plugin, a superseded older denied version whose successor failed to write, a forwarded route whose export rewrite could not be built, or a purged best path when `bestPrevInterner` faces churn or >65536 distinct values; `AC-7` duplicate-LLGR-withdrawal dedup is unit-tested; and `bgp-stale-route-export-deny-frr` proves stale export denial on the wire against FRR before closing this spec.

**Out of scope:**
- Changing the behavior of unanswered egress filters (RPC timeout/error where no policy verdict arrived): held routes remain on the peer and retry remains owed.
- Changes to non-source-bound operator/manual API withdrawals (`!w.sourceBound()`), which retain session-level `hasAdvertised` gating.
- Per-UPDATE wire/RPC schema changes (none of `AC-11..AC-14` alters BGP wire framing or `pkg/plugin/rpc` structs).

## Required Reading

### Doors and Subsystem Indices
- [ ] `ai/doors/system.md` - platform-wide boundaries, `pkg/plugin/rpc` invariants, internal vs external plugin equivalence
- [ ] `internal/component/bgp/README.md` - BGP engine package boundaries (`reactor`, `policychain`, `wireu`) and primary design docs
- [ ] `internal/component/bgp/plugins/rib/README.md` - `bgp-rib` storage, best-path selection, Loc-RIB mirroring, and runtime doctor checks
- [ ] `internal/le/README.md`, `test/README.md` - interop lab tooling and `.ci` / Docker scenario boundaries

### Architecture Docs
- [ ] `docs/architecture/bgp/structural-forwarding.md` - sections "Withheld routes are withdrawn" and direct-origin / RS fast-path forwarding
  -> Decision: `adjOutWrite.allow` admits withdrawals per destination session (`Session.beginAdjOut`), keeping non-advertised routes silent.
  -> Decision: `egressStepResult.unbuilt` withdraws originated routes via `errExportRewriteUnbuilt` and clears prior held state; forwarded routes currently lag behind on `res.failed` alone and MUST adopt the same refusal-withdrawal rule (`errForwardWithdrawn`) plus update the documented one-write `restoreUnsent` gap (`AC-12`, `AC-13`).
- [ ] `docs/architecture/update-building.md` - section "The Adj-RIB-Out on the API Rails"
  -> Decision: per-peer `adjRIBOut` carries all origination rails and suppression vs withdrawal ownership semantics under `Session.writeMu`.
  -> Constraint: withdrawal settlement that cannot take `Peer.opQueue` (when closed and full) must settle via `endPastQueue` / `replacePastQueue` rather than leaving queued `PeerOpAnnounce` active (`AC-11`).
- [ ] `docs/architecture/plugin/rib-storage-design.md` - `bestPathRecord`, `bestPrevInterner`, `bestPrevStore`, and peer-down purge
  -> Decision: `bestPrevRecord` is 24 bytes with 0 GC pointers so BART fringe nodes stay scan-free at 1M-prefix scale.
  -> Constraint: `bestPrevInterner` (`nextHops`, `metrics`, `peers`) MUST keep `bestPrevRecord` pointer-free within 24 bytes while recycling freed slots (`AC-14`) and removing interner-saturation `unrecorded` paths (`C-1(a)`).
- [ ] `docs/architecture/doctor-and-health-checks.md` - runtime health check `bgp-rib-runtime-health` (`doctor-bgp-best-change-untracked`)
  -> Decision: per Thomas's 2026-12-31 ruling (`C-1(a)`), `doctor-bgp-best-change-untracked` and the interner-overflow `unrecorded` maps/UI are retired because 65536 saturation disappears; update `bgp-rib-runtime-health` docs and `internal/component/plugin/all` wiring tests accordingly.
- [ ] `docs/architecture/testing/interop.md` - Docker interop rules and FRR GR/LLGR facts
  -> Constraint: writing `bgp-stale-route-export-deny-frr` requires reading FRR 10.7.1 source first for GR/LLGR source stale behavior (`ai/rules/interop-and-goal-validation.md`).

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - Sections 3.2, 4.3, 9.1.3, 9.2
  -> Constraint: `RFC4271-9.2-3` requires withdrawing any previously advertised route excluded from Adj-RIB-Out (governs `AC-12`, `AC-13`, `AC-14`); `RFC4271-9.2-7` requires advertising newly selected/unfeasible routes cleanly on purge failover (`AC-14`).
- [ ] `standards/rfc/short/rfc7606.md` - Section 2 treat-as-withdraw
  -> Constraint: egress withhold/refusal conversion reuses full-section withdrawal framing constrained by `adjOut` ownership.
- [ ] `standards/rfc/short/rfc7911.md` - ADD-PATH path identifiers
  -> Constraint: `adjOutWrite.allow` keys ADD-PATH paths by Ze's egress `fwdPathIDs`; `bestPrevRecord` retains received `pathID` per winner (`AC-5`, `AC-14`).
- [ ] `standards/rfc/short/rfc4724.md`, `standards/rfc/short/rfc9494.md` - GR and LLGR stale purges and export policy
  -> Constraint: GR/LLGR non-session source purges (`removePhysicalSource`) and stale export-deny reloads must withdraw held versions and fail over cleanly (`AC-7`, `AC-14`, `bgp-stale-route-export-deny-frr`).
- [ ] `standards/rfc/short/rfc7313.md` - Enhanced Route Refresh BoRR/EoRR
  -> Constraint: refresh brackets preserve `adjOut` accuracy via inline explicit withdrawals (`SelectRefresh`, `denyExpected`, `retireSelected`).

**Key insights:**
- **AC-11 reuse:** `Peer.retireQueuedVersions` (`queued_refused.go`), `Peer.replaceRetired`, and `endPastQueue` / `replacePastQueue` already perform past-queue retirement and withdrawal for ended plugins (`endDirectOriginOwner`); `writeWithdrawNLRIBatch` simply drops to `CommitReasonQueueFull` instead of invoking them when `owner` is tracked.
- **AC-12 invariant:** Ignoring in-flight entries in `directOriginTable.behind` would break duplicate-bytes suppression (`holdsLocal`) and `noteTaken` ordering. Adding per-contribution `inFlight` / `shielded` / `shieldedNewest` hand-off under `directOriginTable.mu` keeps duplicate suppression intact while closing both `restoreUnsent` and `markUnanswered` windows.
- **AC-13 reuse:** `egressStepResult.unbuilt` (`filter_ordered.go`), `mods.SetWithdraw`, `groupRefused`, and `errForwardWithdrawn` already exist. `forwardUpdateSection` only needs `stepUnbuilt := res.unbuilt`, `stepFailed := res.failed && !res.unbuilt`, and `groupRefused = stepUnbuilt`, while `forward_rs.go` changes `if res.failed` to `if res.failed && !res.unbuilt`.
- **AC-14 layout gift:** `bestPrevRecord` currently wastes 3 trailing padding bytes plus 13 unused bits in `flags`, allowing 32-bit `metricIdx`, 32-bit `nextHopIdx`, and 24-bit `peerIdx` + 8-bit `flags` inside the exact same 24-byte, 0-GC-pointer struct alongside refcount/free-list recycling on `nextHops` and `metrics` (plus fixing a minor leak where `checkRouteBestChangeLocked` captures `snaps.leak`/`snaps.l3vpn` before `internNextHop`/`internMetric` saturation returns).

## Current Behavior (MANDATORY)

### AC-1..AC-10 (Superseded on HEAD)
- Every BGP UPDATE writer routes through `Session.writeUpdateBodyWithOptions` -> `Session.beginAdjOut` -> `adjOutWrite.filter` -> `adjOutWrite.record` / `recordDeletion` (`internal/component/bgp/reactor/session_ownership.go`, `session_write.go`, `adj_rib_out.go`).
- Exhaustive check of `bufWriter.Write` / `conn.Write` under `internal/component/bgp/` confirms no UPDATE writer bypasses `beginAdjOut`. `TestValidationHeldPathWithdrawsOnlyAdvertised`, `TestSelectedFlipLive/static-route-unresolved-withdrawal`, and `adj_rib_out_reclaim_test.go` pass in tree (`AC-8`, `AC-10`). Per settled `C-2(a)`, only the missing `AC-7` duplicate-LLGR-withdrawal unit test (`TestRFC9494SecondLLGRWithdrawalOfSameRouteSendsNothing`) is added under this spec.

### AC-11: Plugin withdrawal on closed and full `Peer.opQueue`
- `withdrawDirectWithOwnership` (`internal/component/bgp/reactor/origin_direct.go`) removes `owner`'s entry from `directOriginTable`. When another participant holds a surviving entry, `replaceDirectOrigin` (`origin_behind.go`) calls `replacePastQueue` on `ErrOpQueueFull`.
- When NO survivor exists (or for `plan.toWithdraw`), `withdrawDirectWithOwnership` calls `writeWithdrawNLRIBatch` (`reactor_api_batch.go`), which does not receive `owner`. When `queueWithdrawForPeer` returns `(taken, ErrOpQueueFull)`, `writeWithdrawNLRIBatch` records `CommitReasonQueueFull` for `peerBatch.NLRIs[taken:]` and continues without calling `endPastQueue` or `retireQueuedVersions` (and collapses `lastErr` to `route.ErrNoPeersAcceptedFamily` when `acceptedCount == 0`).
- When `batch.RestoreConfigured == true` while `queued == true`, `restoreConfiguredWhere` removes kept NLRIs from `peerBatch.NLRIs` before queuing, leaving `owner`'s queued `PeerOpAnnounce` unretired in `Peer.opQueue`.

### AC-12: Denied older version shielded by an uncompleted newer write
- `announceBatchToPeers` (`reactor_api_batch.go`) calls `recordAnnounced` (`origin_announced.go`) before `sendBatchUpdate`, placing `B1` (`withheld = false`) in `directOriginTable`.
- Concurrent denial of plugin A's `A2` calls `withdrawRefusedBatch` -> `settleRefusedOrigins` (`origin_refused.go`) -> `offerBehind` -> `directOriginTable.behind` (`origin_behind.go`), sees `B1`, and exits `settled = true` without withdrawing `A1`.
- If `B1`'s `sendBatchUpdate` then fails without writing (context timeout/cancellation) via `restoreUnsent` -> `restoreEarlier`, or receives `withheldUnanswered` via `markUnanswered` -> `passOverVersion`, neither path settles what `B1` shielded, stranding `A1` on the peer.

### AC-13: Forwarded route whose export rewrite is `unbuilt`
- `runEgressPolicyChainASN4ForPeer` (`internal/component/bgp/reactor/filter_ordered.go`) already sets `egressStepResult{failed: true, unbuilt: true}` when all filters accept yet payload rewrite fails (`filter_library.go` `libraryResult.failed`), and `egress_inject_filter.go` + `session_write.go` (`errExportRewriteUnbuilt`) withdraw originated routes.
- `forwardUpdateSection` (`reactor_api_forward.go`) reads only `stepFailed = res.failed`, taking the unanswered-filter `stepCarried` drop branch (`tally.owed++`, held version stays, returns `errNoEstablishedPeersToForwardTo`).
- `reactorForwardRSSectionResult` (`forward_rs.go`) checks `if res.failed` alone and defers via `skipped` to `bgp-rs` -> `ForwardUpdatesDirect` -> `forwardUpdateSection`, hitting the same drop bug (and risking double chain run / double refusal counts).

### AC-14: Full `bestPrevInterner` table in `bgp-rib`
- `bestPrevInterner` (`internal/component/bgp/plugins/rib/rib_bestchange.go`) caps `peers`, `nextHops`, and `metrics` at `internerCap = 65536`. Only `peers` recycles via `releasePeer` / `peersFree`; `internNextHop` and `internMetric` are append-only.
- On saturation, `checkRouteBestChangeLocked` sets `unrecorded` (`doctor-bgp-best-change-untracked`) and returns early before `sh.store.insert`, `mirrorToLocRIB()`, and `commitReceivedAdvertise()` (after already populating `snaps.leak` and `snaps.l3vpn`, which `electRoute` then dispatches anyway).
- Non-session purge (`removePhysicalSource` / withdrawal) leaving a surviving candidate leaves the removed route in Loc-RIB and neighbors; session-end purge (`purgeBestPrevSlot` + `emitPurgedWithdraws` + `withdrawIfUnheld`) removes the old best record first and withdraws the prefix rather than failing over to the survivor.

### `bgp-stale-route-export-deny-frr`
- Stale decision engine landed in commit `1e65b6d4bb` (`decideStaleReadvertise`, `sendStaleReadvertiseUnit` in `reactor_api_batch.go`; `runStaleChain` in `stale_readvertise_chain.go`), noted unproved by interop. No scenario exists in `test/interop/scenarios/` or `internal/le/interoplab/bgp/`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `adjRIBOut` / `Session.beginAdjOut` / `adjOutWrite.allow` | `internal/component/bgp/reactor/adj_rib_out.go`, `session_ownership.go` | Per-session sent inventory gating every UPDATE withdrawal (`AC-1..AC-10`) | Does not alter mechanism (relies on it): already enforces per-destination withdrawal only for sent routes across all UPDATE writers; add `AC-7` duplicate-LLGR-withdrawal unit test (`C-2(a)`) |
| `retireQueuedVersions` / `replaceRetired` / `endPastQueue` / `replacePastQueue` | `internal/component/bgp/reactor/queued_refused.go`, `origin_direct.go`, `origin_behind.go` | Retires queued `PeerOpAnnounce` and settles held versions past a full `Peer.opQueue` on plugin exit | Extends (`AC-11`): `writeWithdrawNLRIBatch` calls the same past-queue settlement when a tracked `owner` hits `ErrOpQueueFull` or `restoreConfiguredWhere` keeps a prefix |
| `directOriginTable` (`recordAnnounced`, `behind`, `restoreUnsent`, `withdrawRefusedBatch`) | `internal/component/bgp/reactor/origin_direct.go`, `origin_announced.go`, `origin_behind.go`, `origin_refused.go` | Coordinates concurrent direct plugin originations and version settlement | Extends (`AC-12`): adds `inFlight` / `shielded` / `shieldedNewest` hand-off and extracts shared settlement tail for `restoreUnsent` and `markUnanswered` |
| `egressStepResult.unbuilt` / `mods.SetWithdraw` / `errForwardWithdrawn` | `internal/component/bgp/reactor/filter_ordered.go`, `reactor_api_forward.go`, `forward_rs.go`, `forward_result.go` | Marks unbuilt accepted rewrites (`unbuilt: true`) and models refusal withdrawal without retry | Extends (`AC-13`): handles `res.unbuilt` directly (`groupRefused = stepUnbuilt` on cached rail; direct withdrawal on RS fast rail) |
| `bestPrevInterner` (`peersFree`, `peerRefs`) & `bestPrevRecord` / `bestPrevSibling` | `internal/component/bgp/plugins/rib/rib_bestchange.go` | Packs peer/next-hop/metric indices into 24-byte pointer-free `bestPrevRecord` with `65536` cap | Extends & replaces cap (`AC-14`, `C-1(a)`): adds refcount/free-list recycling to `nextHops` and `metrics`, widens indices inside 24 bytes, and retires `doctor-bgp-best-change-untracked` / `unrecorded` maps |
| `decideStaleReadvertise` / `sendStaleReadvertiseUnit` / `runStaleChain` | `internal/component/bgp/reactor/reactor_api_batch.go`, `stale_readvertise_chain.go` | Re-evaluates stale routes on export policy change (`1e65b6d4bb`) | Does not alter code (adds interop proof): producer code already landed; `bgp-stale-route-export-deny-frr` proves it against FRR |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A commit fails when it configures a feature that programs only the Linux kernel, or that" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A configuration that holds such a mismatch is refused at daemon start as well as at" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "annotation names are the same word. A second implementation on the same plane, such as" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "I would think that all the rewrite should be in the prefix export and not under" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "policy { statement <name> { rule <name> { when { ... } set { next-hop self" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Option A: Built-in BGP engine step appended at config compile time (like loop-detection;" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | ", are refused on import chains at config load. Selected by Thomas on 2026-11-23 and moved" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Option A: Trailing next-hop:auto applies to forwarded routes only (preserves" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "displays every extra chain member alongside the operator's written filter list. In" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "entry with no certificate to present, and a looking-glass address list that does not" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "(voice-transcribed). The reason is the one of the row above: a daemon that does not start" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two rows of 2026-11-26 above hold for the additional services only. The essential" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "is accepted, with a doctor warning about the risk. Each essential plugin declares that" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "with its fixes; a commit of the corrected config brings ze into service without a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Keep existing plugin failure handling. This supersedes both plugin proposals of" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | ". A peer added after the load is safe: it starts with its watermark raised to the next" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | ") choose their peers under the lock, release it, and then write. This is done beside the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An accepted configuration commit retries every BGP neighbour whose effective definition" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "), and a single member is still written bare. This was chosen over comma text such as the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | ") when the resolved next hop matches the advertising peer (RFC 5036 Section 3.5.7)." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "may name them with no definition. An operator profile with the same name replaces the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "bounds, or matches its exact length when neither is set, and a group that holds both" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | ", which names both neighbors and the fix. Approved by Thomas in answer to the question" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | ") left out because its configuration was refused, and refusing to start is not the answer" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "By default a long-lived stale route is to be withheld from every BGP neighbor that did" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "When next-hop self resolves to an IPv6 address for an IPv4 nlri add route, the BGP" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `## Subsystems changed` | "The RIB owes no order between different prefixes it sends together: selected output to" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | ", the answer to a ROUTE-REFRESH, the Configured phase of the selected refresh) of a route" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "suppresses standard communities, the Section 4.6 NO_EXPORT the GR egress filter adds is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | "With no daemon running, a command that parses a config starts each declared external" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | ") runs as one VRF-aware process serving all network instances (Option B2): one multi-VRF" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/le-tooling.md` | Design decisions | `## Subsystems changed` | "for each release. Project pages showcase the latest features." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/le-tooling.md` | Design decisions | `## Subsystems changed` | "Use the feature catalogue for discovery, a primary operator guide for instructions and" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/le-tooling.md` | Design decisions | `## Subsystems changed` | "Validate rendered examples using the checkout's daemon and the CLI parser for laptop" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/le-tooling.md` | Design decisions | `## Subsystems changed` | "For Codex CLI, use the in-process adapter and verified reads. Keep one check chain with" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/le-tooling.md` | Design decisions | `## Subsystems changed` | "built from the same commit and reads the list it prints. A test that runs Ze's code" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/le-tooling.md` | Design decisions | `## Subsystems changed` | "keeps only the shared toolbox: the code that reads commands and prints their answers, and" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/le-tooling.md` | Design decisions | `## Subsystems changed` | "When a child spec closes, a page corrected in a commit of its own umbrella counts as" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/route-selection.md` | Design decisions | `## Subsystems changed` | "block. It loads the connected routes source itself, as a dependency its own registration" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "comment on the same line after the statement naming what was added and why, rather than" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Everything on the bus is a participant named by its configuration path. A participant" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list written on a participant replaces the destinations its messages have by" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list limits who may address a participant. Absent means everybody; present and empty" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | ") exist on every participant: absent means everything declared, empty means nothing. The" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "section compile into one filter per participant. A disagreement between the two places," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The bus does not arbitrate between participants: no exclusive-role rule, no commit" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "One display shows every registered default beside what the operator wrote, the defaults a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "REST, gRPC and gNMI give no access to a caller that did not log in, on loopback too, as" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Route distribution that is not normal BGP distribution is controlled on the bus only," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "(Path Identifier 0 included) goes to a destination peer on the direct rail, outside the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The dissemination role graph is compiled once per input generation (the published node" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "An API config session (REST, gRPC, gNMI) commits its recorded changes (delta against its" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "At boot, a plugin that only an optional dependency edge loads (one the config does not" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "external endpoint, so only migrated ExaBGP scripts may originate RFC 9774 Section 3" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | `## Subsystems changed` | "we should treat process creating routes like peers when looking at the EOR marker. We" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The pipe wins: a command path names the subject and stops; scope, presentation and format" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A pipe operation works on the answer of the command before it. It may narrow that answer," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "output, a record holding scalar keys beside a nested list renders its scalar key-value" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "'s declared pipes away from sibling" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "), MTU, MAC address, and interface/IP migration are declarative through configuration" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "stay: they change the machine's state directly, in place of the Unix commands. The CLI" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Each operational subject owns one rich, logically nested data tree. Its bare default" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ") fits the terminal horizontally. Ze uses horizontal columns when they fit and switches" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "or anywhere in Ze. Every operational answer uses lists of rows carrying identity fields (" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "peer-row commands: Carry both fields with distinct meanings on all five commands (" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ") nested attribute lookup. Amended 2026-12-17 by spec-show-rib-5-bgp-rib C-2, which" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "key types). The plugin declares it where it registers its pipe filters. One word typed" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ", and each gives the same answer as its pipe form. The word is judged in this order: a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "groups: the dispatcher recognises a modifier group's words from the model before the" | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "keys, the type of the key's value, and has its default key: a word typed after the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "are accepted nowhere and named by no message (the 2026-12-13 row on former command" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Before the first release Ze owes no backward compatibility to its own earlier command" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A command may not register a view (a pipe operation or a pipe alias of that command)" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "runs the RIB command. It is a warning and never a refusal: the configuration keeps the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "is an IP form and only an IP form, as on other routers, where the word after the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "limit family ipv4/unicast .. the status output would be passed to limit, if there is a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "itself becomes a branch whose words are only its child subjects, so a word typed after it" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answers the whole BGP data (the speaker figures and the rest of the tree), with no peer" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "on Junos, IOS XR, EOS, FRR and the others): the speaker header (the router id, the local" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "; when it is established, that peer's active, received, accepted and damped route counts," | agrees | Preserved (`AC-13` keeps policy rewrite semantics and withdraws unbuilt exports). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ", as the peer rows do under the second 2026-12-14 row above. Shown a history example" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ", and offline CLI tables) print those exact keys rather than renaming or abbreviating" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ". This supersedes the key spelling in the two 2026-12-14 decisions about peer rows." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Thomas said (voice-transcribed) “we also want to be able to filter per the destination ip" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ". This clarifies the first decision of this date. Thomas said (voice-transcribed) “yes" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "selects a configured name only. A remote address, list or address pattern belongs to" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ". This is an agent's design, made under Thomas's order to fix the reported defects; he" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | ", the web config view), the hierarchical printer drops the braces where a block holds one" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A list the printer groups into one multi-entry block prints its entry on the list's own" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "draws the hint on its line. Thomas was asked what the view under a context's path does" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | ", and the editor and every other door refuse the command that would create such a pair," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | ", which edits the stored config through the daemon. A loose file, a folder with no store," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | ", which bound the password to another address, is removed before the first release. The" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | ". The reason is that a peer Ze does not run was otherwise admitted by the group, without" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "reads leaves down only the peers that route reaches, and each one is reported. Ze runs" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses)" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "): Move them together with BGP BFD into BFD's compound-gated augment (" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". The offer never blocks on a yes/no prompt. Anything else declines: the changes stay" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The adoption offer is by identity (account and origin). It does not check whether the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "permission, the one typing the same changes needs; a user whose profile refuses it is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Only the sessions of the same user and the same origin are offered for adoption or can be" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "), because editing sessions come from SSH, web and local origins. In Thomas's words" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The allow and deny source lists of a service are checked by the service itself, on the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "wireguard should allow this rule and merge it with the firewall if the firewall is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "is Ze's one named list of addresses and prefixes. Every config leaf where an operator" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Refuse the commit: a deny, drop or reject rule that names an empty address group is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "is a group deliberately holding nobody. An empty list or an empty group never means" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "is explicit, so the operator said nobody on purpose, for example as a placeholder. Thomas" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "is: the group says nobody on purpose. Only a group holding nothing at all is refused in a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "from any firewall table, service or protocol, and the firewall builds the kernel set" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "policy { address-group noc { cidr [ 198.51.100.0/24 192.0.2.7 ]; } address-group partners" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "without editing the rule. This qualifies the earlier empty-group refusals. A sole empty" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Keep `address-group` with `cidr`, `port-group` with `port`, `interface-group` with `interface`, `mark-group` with `mark` and `mac-group` with `mac` under `policy`." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A nonempty group with no address of the table’s family is refused even beside usable" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". A host allow overrides a broader deny and a host deny overrides a broader allow." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Equal-length matches on both service lists deny access. This applies to literals and" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A management access change that would lock out the committing session requires a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "root against data-plane pruning at startup. Refuse startup if that pruning would change" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". A placeholder has none. Members of a bracketed match list are alternatives (OR)." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "accepts HTTP and HTTPS without a scheme warning. HTTPS verifies the certificate and" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "modifier for the complement of membership. The default is ordinary membership." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". Empty or unavailable source data must never yield a universal match." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "matches every packet on an empty set and has no packet-path check for non-empty sets." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "policy { address-pair-group <name> { pair <id> { source <cidr" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "refused at commit, prefix-only readers refused, and live elements preserved in place" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-12-18 rows above are superseded where they add" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When the same YANG structure or type is needed in two places, factor it into a reusable" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "for IS-IS and OSPF key references. Thomas wrote “Use TCP-MSS.” and “use key-chain”." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ", which lets the operating system choose. Ze refuses the configuration when neither is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The source address of the row above is set on each server, not once for the service, and" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Ze has no built-in server. It contacts no outside service, a DNS or whois server for" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ", and Ze refuses the peer when neither is written. Asked exactly that, shown a peer with" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Completion lists the well-known public DNS servers (Google, Cloudflare and others) and" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "so better if we express the concept and the logic of us, wanting to use the source IP" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". When data-plane pruning or a post-parse refusal inside a policy route rejects startup" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The shared draft of the session editor keeps the full text of every saved change, and is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "to a marker in the user's pending-change file, and yes to the shared draft listing the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When Ze cannot tell what the operator meant, or a commit would override something a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An entry renamed, saved, and renamed again shows as two pending changes. Asked whether it" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When you delete an entry in which a colleague had saved an edit, their edit stays" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "clears a shared draft that Ze cannot read. It names the users who would lose saved" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "works the same way and that the web shows the same message with a checkbox." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". Told that the alternative was to refuse the resume until one side is discarded, Thomas" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/meta/role.md` | Design decisions | `## Subsystems changed` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge: the route is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "answers a route refresh the way ExaBGP does: Ze re-sends the routes the scripts announced" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | ", so the operator sees the switch: no migrated source feeds the RIB, so the RIB has" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "upd <flags> <local-as> <remote-as> <conn-id> <peer> <local> <router-id> <extra-addpath>" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/guide/graceful-restart.md` | Design decisions | `## Subsystems changed` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "A peer filtered by IRR does not start until its list is downloaded. On a listen range," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "Lists refresh at the configured interval. A refresh that fails keeps the stored list, and" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "Nothing goes to a TACACS+ server for a command that no operator gave: neither an" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support. This" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Interface and neighbor change re-advertisement runs the first flip immediately, then" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A peer's link scope is published by the watch fan-out, the configuration reload and the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A commit that removes an address BGP uses is refused. When the address goes away in" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The loss of its local address does not stop an established session. When the session" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start interfaces first, then configured SSH independently of BGP, then routing protocols" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start eligible routing protocols in ascending order of configured" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start configured SSH without waiting for VPP firewall programming. Enforce service access" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot," | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Order BGP in the routing configuration apply sequence by" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "(storing compact intended MPLS/VPP forwarding specs and comparing normalized VPP paths)" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "), reporting IP and MPLS findings under the owning FIB subsystem rather than splitting" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Whenever a setting has an environment variable, precedence is strictly: (1) command-line" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "I believe perhaps having an ARM section for things which are part of the configuration" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "The precedence order in the first 2026-12-24 row above is superseded: precedence is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "We should probably have another env value to change what configuration is being used by" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "). While syslog is not yet online (at early boot before DNS is ready or during a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "maps ExaBGP topics onto Ze's canonical names) and omit internal implementation words such" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "), and ExaBGP compatibility for logging/log-subsystem naming is dropped rather than" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `## Subsystems changed` | "The RIB code the reactor code are based on the same commit compile and therefore the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "); suites whose selected scenarios require none run without unrelated kernel features" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "End the historical 4.2 api-flow comparison when the first route has been added back after" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within #4”." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "Configuration restore uses the active saved filter records in an existing backup. If a" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "During a live configuration restore, stage the selected configuration with its filter" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | ", outside the tree that full-store recovery replaces, never under a key of the restorable" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "A reload that changes the certificate a serving hub's managed listener presents installs" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "No default: refuse to start Looking Glass unless auth-mode (open, token, or user) is" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Login form + session cookie (matching the web UI), plus header auth for scripts/programs." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Gate the JSON API under the same per-user authentication as HTML pages." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Enforce each authenticated user's RBAC profile against the underlying show commands" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "for an htmx request. The web UI always requires a login, while a looking glass may be" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | ". No alias accepts the old names, and the operator-visible fields and messages of these" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "I TOLD YOU THE LOOKING GLASS IS A PUBLIC NON-PRIVATE SERVICE. IT DOES NOT REQUIRE TLS OR" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "mode a listener on a non-loopback address is served over TLS only. This replaces the last" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | ", and the audit row of a confirmed discard lists what it took from others. Asked whether" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | ". The rest of this row is the main session's wording: the row names the session and lists" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/container/runtime.md` | Design decisions | `## Subsystems changed` | "Container workloads ship in the first release (" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "An install of Ze that is not a package lives under /usr/local, as the Filesystem" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "The launcher runs the latest installed version, unless an environment variable set in the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "The systemd unit that ze install systemd writes runs the launcher. In Thomas's words" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "Old versions are kept: installing a version removes no other. The ze script provides the" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | ". In Thomas's words (voice-transcribed), asked whether the commands take the grammar's" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "There is no install.sh. The Linux tarball holds its files under the paths where they are" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "Ze does not require root to run. It runs as the ze user, provided the capabilities its" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "A first-release version directory holds ze alone: the VPP folder beside ze" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "On vendor Linux kernels, the generated ze.service unit emits the root-privileged" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `## Subsystems changed` | "VPP is supported in the first release alongside the Linux kernel dataplane, so" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | ", its commands and its plugin are removed, with every config, test and doc that uses it" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | "so the owner plugin works identically internal and forked without a raw-disk path or" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Static policy groups hold values without per-entry expiry. This applies when policy" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "address group to at most one firewall table, keeping Ze's 1:1 kernel table model. Chains" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "group entries and remaining timeouts across unrelated firewall reloads via in-place chain" | agrees | Unaffected by `AC-11..AC-14` egress bookkeeping and best-path interner fixes. |
| `docs/architecture/bgp/structural-forwarding.md` | Withheld routes are withdrawn | `internal/component/bgp/reactor` | "Every egress gate that refuses a destination an announcement sends it the withdrawal of every route the UPDATE names instead" | agrees | Preserves `adjOutWrite.allow` per-destination admission and adds `AC-11..AC-13` direct/forward withdrawal bookkeeping. |
| `docs/architecture/bgp/structural-forwarding.md` | Withheld routes are withdrawn | `internal/component/bgp/reactor` | "An UPDATE that passed every gate and then cannot be built for the destination is withdrawn the same way, on both rails." | agrees | Closes `AC-13` where `forwardUpdateSection` and `reactorForwardRSSectionResult` previously ignored `res.unbuilt`. |
| `docs/architecture/plugin/rib-storage-design.md` | Generic `Store[T]` and bestPrev Consolidation | `internal/component/bgp/plugins/rib` | "The record is 24 bytes per prefix." | agrees | Widens `bestPathRecord` indices (`uint32` metric/next-hop, 24-bit peer) inside the same 24-byte pointer-free struct (`AC-14`). |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/bgp/reactor`, `internal/component/bgp/plugins/rib` | "[RFC4271-9.2-3] [MUST] If a route in Loc-RIB is excluded from a particular Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE message (§9.1.3)" | agrees | Enforces Section 9.1.3 withdrawal across `AC-12`, `AC-13`, and `AC-14` non-session purges. |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/bgp/plugins/rib` | "[RFC4271-9.2-7] [SHALL] All newly installed routes and all newly unfeasible routes for which there is no replacement route SHALL be advertised to its peers by means of an UPDATE message. (§9.2)" | agrees | Ensures `AC-14` fails over to surviving paths or withdraws cleanly even after 65536 values. |
| `standards/rfc/short/draft-ietf-idr-linklocal-capability.md` | Compliance | `internal/component/bgp/reactor` | "[DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-1] [MUST] If, after completing these procedures, there are no IPv6 next hop addresses included in the next hop, the BGP route MUST not be advertised to its peer. (§4)" | agrees | Preserved by `AC-1..AC-10` `adjOutWrite.allow` withhold-withdraw gating. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **AC-11:** Plugin `withdraw` command -> `withdrawNLRIBatch` -> `withdrawDirectWithOwnership` -> `writeWithdrawNLRIBatch` -> `Peer.opQueue` (when closed & full) -> `endPastQueue` -> `replacePastQueue`.
- **AC-12:** Concurrent plugin `announce` commands -> `announceBatchToPeers` -> `recordAnnounced` (`inFlight: true`) -> `sendBatchUpdate` fails (`restoreUnsent`) or filter unanswered (`markUnanswered`) -> shared shielded settlement -> `offerBehind` / `sendRefusedRoutes`.
- **AC-13:** Forwarded UPDATE -> `forwardUpdateSection` / `reactorForwardRSSectionResult` -> `runEgressPolicyChainASN4ForPeer` (`res.failed: true, res.unbuilt: true`) -> `mods.SetWithdraw()` + `groupRefused = stepUnbuilt` -> `buildWithdrawalPayload` + `errForwardWithdrawn`.
- **AC-14:** Best-path purge or UPDATE election -> `checkRouteBestChangeLocked` -> `bestPrevInterner` (`internPeer`, `internNextHop`, `internMetric`, `release*`) -> `bestPrevStore` -> `mirrorToLocRIB` + `commitReceivedAdvertise`.

### Transformation Path
1. **`AC-11` (Full `opQueue` withdrawal):** `withdrawDirectWithOwnership` removes `owner` -> calls `writeWithdrawNLRIBatch` with `owner` -> on `ErrOpQueueFull` or `RestoreConfigured && queued`, invokes `endPastQueue` -> `retireQueuedVersions` (retiring `PeerOpAnnounce`, including retained exited incarnations via `SameIssuer`) and `replacePastQueue` (withdrawing held slots owned by `owner`).
2. **`AC-12` (Shielded older denied version):** `recordAnnounced` marks `inFlight = true` -> concurrent `directOriginTable.behind` marks `shielded = true` and records `shieldedNewest` -> on `restoreUnsent` or `markUnanswered`, shared settlement hands off `shielded` or settles the held slot up to `max(newest_B, shieldedNewest)` via `offerBehind` / `sendRefusedRoutes`.
3. **`AC-13` (Unbuilt forwarded export rewrite):** `runEgressPolicyChainASN4ForPeer` returns `egressStepResult{failed: true, unbuilt: true}` -> `forwardUpdateSection` (and `reactorForwardRSSectionResult`) separates `stepUnbuilt := res.unbuilt` from `stepFailed := res.failed && !res.unbuilt`, sets `mods.SetWithdraw()` (guarded by `!IsEOR()`) + `groupRefused = stepUnbuilt` -> `buildWithdrawalPayload` + `errForwardWithdrawn` (zero retry owed).
4. **`AC-14` (Best-path interner recycling & widening):** `checkRouteBestChangeLocked` interns peer (`24`-bit `peerIdx`), next hop (`32`-bit `nextHopIdx`), and metrics (`32`-bit `metricIdx`) into 24-byte `bestPrevRecord`, releases old indices to free lists on purge (`purgeBestPrevSlot`, `removePhysicalSource`), clears `snaps.leak`/`snaps.l3vpn` on any early exit, and removes `doctor-bgp-best-change-untracked` and `unrecorded` fallback maps (`C-1(a)`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine <-> Plugin (`opQueue` / `withdraw`) | Plugin RPC `UpdateRoute` enters `reactorAPIAdapter`; past-queue settlement stays inside `reactor` over existing `Session` / `adjRIBOut` | Yes |
| `bgp-rib` <-> `locrib` / neighbors | `bestPrevInterner` stays private to `bgp-rib`; `mirrorToLocRIB` and `BestChange` events keep identical shapes (`C-1(a)` retires interner-overflow `selected: null` rows) | Yes |

### Changed-Wire Census

**Search evidence:** scope `internal/component/bgp/`, `pkg/plugin/rpc/`, `internal/component/bgp/plugins/rib/`, `test/` (Go and `.ci` files); terms `Session.writeUpdateBodyWithOptions`, `FilterUpdateInput`, `FilterUpdateOutput`, `UpdateRouteOutput`, `ribevents.BestChangeEntry`; positive controls verified at `internal/component/bgp/reactor/session_write.go` (`Session.writeUpdateBodyWithOptions`), `pkg/plugin/rpc/types.go` (`UpdateRouteOutput`), and `internal/component/bgp/plugins/rib/` (`BestChangeEntry`). **No wire changes:** zero BGP wire frame layouts, wire attribute encodings, or `pkg/plugin/rpc` wire messages change under `AC-11..AC-14`; all four fixes emit standard RFC 4271 withdrawal or announcement UPDATEs over existing writers (`Session.beginAdjOut` / `writeUpdateBodyWithOptions`).

### Integration Points
- `writeWithdrawNLRIBatch` & `endPastQueue` (`origin_direct.go`, `reactor_api_batch.go`, `queued_refused.go`) - AC-11.
- `directOriginContribution`, `behind`, `restoreUnsent`, `markUnanswered`, `settleRefusedOrigins` (`origin_direct.go`, `origin_announced.go`, `origin_behind.go`, `origin_refused.go`) - AC-12.
- `forwardUpdateSection` (`reactor_api_forward.go`) and `reactorForwardRSSectionResult` (`forward_rs.go`) - AC-13.
- `bestPrevInterner`, `bestPathRecord`, `bestPrevRecord`, `bestPrevSibling`, `checkRouteBestChangeLocked`, `doctor_codes.go`, `doctor_runtime.go` (`internal/component/bgp/plugins/rib/`) - AC-14 (`C-1(a)` retires `codeDoctorBGPBestChangeUntracked`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every withdrawal/announcement passes `Session.beginAdjOut`; `bgp-rib` publishes only through `mirrorToLocRIB` and `commitReceivedAdvertise` |
| No unintended coupling (components stay isolated) | Yes | `AC-11..AC-13` stay confined to `internal/component/bgp/reactor`; `AC-14` stays confined to `internal/component/bgp/plugins/rib` plus doctor wiring tests in `internal/component/plugin/all/` (`C-1(a)`) |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `endPastQueue`/`retireQueuedVersions`, shared refusal settlement tail, existing `res.unbuilt` flag, and existing `peersFree` pattern |
| Zero-copy preserved where applicable (refs, not copies) | Yes | `AC-14` preserves 24-byte, 0-GC-pointer `bestPrevRecord`; `AC-13` reuses existing `withdrawals.of` / `buildWithdrawalPayload` |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | No per-feature field, switch case, or factory added to a core/shared package; `C-1(a)` removes `codeDoctorBGPBestChangeUntracked` from `bgp-rib`'s own `doctorDiagnosticCodes` slice and `doctorRuntime` checks |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | Searched `internal/component/plugin/all/` and `internal/component/bgp/plugins/rib/` for `doctor-bgp-best-change-untracked`: no dispatcher/core switch or validator hardcodes this check; only `bgp_doctor_codes_test.go` and `bgp_doctor_runtime_wiring_test.go` assert `bgp-rib`'s own registered list, updated cleanly when retired (`C-1(a)`) |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1..A-4 (original) | `AC-1..AC-10` forward gating assumptions | `010e649057` settled `adjRIBOut` across `Session.beginAdjOut` | N/A | Exhaustive writer scan + `TestValidationHeldPathWithdrawsOnlyAdvertised` | superseded (done) |
| A-5 | `writeWithdrawNLRIBatch` can safely accept an optional `owner plugin.SelectedOwner` (zero for operator/untracked withdrawals) without changing untracked operator behavior | `withdrawDirectWithOwnership` is the tracked caller; operator callers pass zero `owner` | Operator full-queue withdrawal behavior would alter unexpectedly | Guard `owner.Done() != nil` + existing operator queue tests | open |
| A-6 | A retained (`keep`) route whose exited incarnation queued a `PeerOpAnnounce` may be withdrawn by its restarted successor (`SameIssuer` + closed `Done()`) while `opQueue` is closed and full | `removeForWithdraw` matches `c.retained && sameIssuer`; `retireQueuedVersions` currently checks `SameIncarnation` | Restarted successor's withdrawal leaves old incarnation's queued announce active | Unit test for retained exited incarnation + closed full queue | open |
| A-7 | Using `limit = max(newest_B, shieldedNewest)` covers the case where `B1` loaded `newest_B` before `A1` wrote and before `A2` loaded `newest_A` | `directOriginTable.mu` coordinates concurrent commands sharing `currentMsgID()` | `heldSlot` check skips settling `A1` due to `rev > newest_B` | Unit test reproducing overlapping `newest_B < A1_rev <= newest_A` | open |
| A-8 | Settled `C-1(a)` widened 24B `bestPrevRecord` indices (`32b` metric, `32b` next hop, `24b` peer = 16.7M live peers, 4.29B live next hops/metrics) cannot overflow in practice before system RAM/FD exhaustion, so retiring `doctor-bgp-best-change-untracked` and `unrecorded` maps is safe | Size comparison on `bestPrevRecord` (`24B`) and `bestPrevSibling` (`8B`), plus Thomas 2026-12-31 approval (`C-1(a)`) | Theoretical >16.7M distinct live concurrent peers | `BenchmarkBestPathRecordHeapFootprint` + 24B layout unit test + overflow cap unit check | open |
| A-9 | FRR 10.7.1 GR/LLGR source stale behavior matches Ze's `bgp-stale-route-export-deny-frr` test setup | Prior FRR 10.7.1 reads recorded in `docs/architecture/testing/interop.md` | Scenario expectation mis-specifies FRR withdrawal/timer behavior | Mandatory FRR 10.7.1 source read in Phase 5 before creating `bgp-stale-route-export-deny-frr` | open |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1..R-9 (original) | `AC-1..AC-10` forward record risks | `010e649057` / `c8a2168953` | Settled in `adj_rib_out.go` / `session_ownership.go` / `adj_rib_out_reclaim_test.go`; `AC-7` dedup unit test added in Phase 3 (`C-2(a)`) |
| R-10 | `forwardUpdateSection` sets `mods.SetWithdraw()` for `stepUnbuilt` without setting `groupRefused = stepUnbuilt`, causing `tally.outcome()` to return `nil` instead of `errForwardWithdrawn` | Caller (`ForwardUpdate` / `SendSelectedRoutes` / `replayForwardPlan`) treats refused update as announced | Always set `groupRefused = stepUnbuilt` and assert `errForwardWithdrawn` / caller outcomes in `export_rewrite_unbuilt_test.go` |
| R-11 | `reactor_api_forward.go` `stepUnbuilt` branch receives an End-of-RIB marker (`IsEOR()`), hitting `errWithdrawalLayout` in `buildWithdrawalPayload` | Unexpected error on empty EOR | Guard `mods.SetWithdraw()` with `if _, isEOR := sourceWire.IsEOR(); !isEOR` matching `forward_rs.go` |
| R-12 | Two-family RS fast-path handback on `withdrawalBySection` runs `evaluateLibraryChain` once on RS rail and again on cached rail, double-counting refusal stats | Refusal counter = 2 instead of 1 on two-family RS unbuilt route | Share/preserve `rejudged` refusal accounting guard consistent with `buildForwardPayload` |
| R-13 | Adding `Lock()` in `internNextHop` / `releaseNextHop` could alter lock ordering with `TestRIBPeerDownDoesNotMissPendingFirstPublication` (which locks `nextHopsMu`) | Deadlock or race in `rib_shutdown_test.go` | Never hold `peersMu`, `nextHopsMu`, or `metricsMu` across another interner lock or shard lock; verify with `-race` |
| R-14 | `checkRouteBestChangeLocked` populates `snaps.leak` and `snaps.l3vpn` before `internNextHop`/`internMetric` could fail, leaking snapshots even on aborted election | `electRoute` dispatches leak/L3VPN snapshot for uncommitted best path | Clear/defer `snaps` capture or zero `snaps` whenever interning refuses an election |
| R-15 | `rib_best_owner_test.go` inserts synthetic `0` next-hop/metric indices into `shard.store.insert`; adding `release*` calls on `purgeBestPrevSlot` could underflow un-interned synthetic `0` refs | Panic or test failure in `rib_best_owner_test.go` | Guard/handle zero or unallocated index cleanly in `release*` so synthetic index `0` never underflows refcounts |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if wrong? | Peers retain stale/withdrawn routes (`AC-11`, `AC-12`, `AC-13`), receive withdrawn plugin routes later (`AC-11`), or retain removed best paths when interner tables saturate (`AC-14`) |
| How is it reverted? | Single phase commit revert per fix |
| Who else touches this path? | `internal/component/bgp/reactor/` (`adjOutWrite`, `directOriginTable`, forward rails) and `internal/component/bgp/plugins/rib/` (`bestPrevInterner`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|---|--------------|------|
| Plugin withdraws while `opQueue` closed & full (`AC-11`) | -> | `withdrawDirectWithOwnership` -> `writeWithdrawNLRIBatch` -> `endPastQueue` | `TestWithdrawFullQueueRetiresQueuedAndWithdrawsHeld` (planned) |
| Older denied version shielded by in-flight write that cancels (`AC-12`) | -> | `recordAnnounced` / `directOriginTable.behind` / `restoreUnsent` | `TestDeniedOlderVersionWithdrawnAfterShieldingWriteCancels` (planned) |
| Forwarded route with `egressStepResult.unbuilt == true` (`AC-13`) | -> | `forwardUpdateSection` / `reactorForwardRSSectionResult` -> `mods.SetWithdraw` | `TestForwardUnbuiltExportChangeWithdrawsHeldRoute` (planned) |
| Full `bestPrevInterner` on non-session & session-end purge (`AC-14`) | -> | `bestPrevInterner` (recycled + widened indices) -> `checkRouteBestChangeLocked` | `TestRIBBestChangeFullInternerPurgeUpdatesLocRIBAndNeighbors` (planned) |

## Acceptance Criteria

*(Note: `AC-1..AC-10` were settled on `HEAD` by `010e649057` and `c8a2168953`; per Thomas's 2026-12-31 approval (`C-2(a)`), this spec adds the missing `AC-7` duplicate-LLGR-withdrawal unit proof (`TestRFC9494SecondLLGRWithdrawalOfSameRouteSendsNothing`) and fixes the active release defects `AC-11..AC-14` plus `bgp-stale-route-export-deny-frr`.)*

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1..AC-10 | Spurious egress withdrawals for routes never sent, plus duplicate LLGR withdrawal after stale demotion (`AC-7`) | `AC-1..AC-10` route through `Session.beginAdjOut` / `adjOutWrite.allow` / `adjOutWrite.filter`, and `TestRFC9494SecondLLGRWithdrawalOfSameRouteSendsNothing` passes proving a second LLGR withdrawal for an already-withdrawn route emits empty wire bytes | Non-source-bound bare operator withdrawals (`!w.sourceBound()`) retain session-level `hasAdvertised` gating |
| AC-11 | A tracked plugin withdraws a prefix with no surviving participant while `Peer.opQueue` is closed and full (partial `taken > 0`, `taken == 0`, or `RestoreConfigured` keeping a configured route), including a queued `PeerOpAnnounce` and/or an already-held route on `currentSession` | Queued `PeerOpAnnounce` versions of the withdrawing plugin are retired before drain, and any held version owned by that participant on `currentSession` is withdrawn past the queue (or replaced by a newer participant survivor) | `originSlotStatic`, `originSlotDefault`, `originSlotOperator`, RIB-selected, and received slots remain installed; non-tracked (`owner.Done() == nil`) operator commands retain existing queue-full behavior |
| AC-12 | Plugin A's older version `A2` is denied by export policy while plugin B's in-flight write `B1` is recorded in `directOriginTable`, and `B1` then ends without writing (`restoreUnsent` / `restoreEarlier`) or hits `withheldUnanswered` (`markUnanswered`), including `newest_B < rev <= newest_A` | `B1`'s cleanup settles the shielded obligation (`offerBehind` -> hand-back -> withdrawal of `A1`), sending the withdrawal of `A1` promptly under `settleContext` | Routes written after `max(newest_B, shieldedNewest)` or owned by another origin kind remain held; identical-bytes `holdsLocal` suppression remains intact when `B1` succeeds |
| AC-13 | Export filters accept a forwarded UPDATE (`Action == OutcomeAccept`) and rewrite building fails (`egressStepResult{failed: true, unbuilt: true}`), on both `forwardUpdateSection` (including replay/selected/AIGP/recovery callers) and `reactorForwardRSSectionResult` | Previously advertised versions of the announced prefixes are withdrawn once (`mods.SetWithdraw()` + `groupRefused = stepUnbuilt`), `forwardTally.outcome()` returns `errForwardWithdrawn` (zero retry owed), carried withdrawals go out, and RS fast path withdraws directly without bouncing to `bgp-rs` | Unanswered filters (`res.failed && !res.unbuilt`, no policy verdict) leave held versions untouched and still owe retry; End-of-RIB markers pass unchanged; fanout peers whose rewrite succeeds receive announcements via isolated `fwdBodyCache` / `fwdDedupTable` |
| AC-14 | `bestPrevInterner` faces high churn (>65536 historical peers/next-hops/metrics) or >65536 simultaneously live values, followed by non-session purge (`removePhysicalSource` / withdrawal) or session-end purge leaving an alternate valid path (or no path) | Unused `nextHops` and `metrics` slots are freed and recycled, indices accommodate >65536 live entries within the 24-byte pointer-free `bestPrevRecord`, Loc-RIB and neighbors fail over cleanly to the surviving best path (or withdraw when none remains), aborted elections skip `snaps.leak`/`snaps.l3vpn`, and `doctor-bgp-best-change-untracked`, interner-overflow `unrecorded` maps, and interner-overflow `selected: null` UI rows are retired (`C-1(a)`) | Routes with unchanged winner (`sameBest`) incur zero allocations using `RLock` reads; `show rib` still emits `selected: null` for routes whose own wire NLRI yields no route key (unrelated to interner overflow) |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | A dynamic plugin withdraws a route while a peer queue is full during session startup/drain (`AC-11`) | `withdrawDirectWithOwnership` -> `writeWithdrawNLRIBatch` -> `endPastQueue` -> `replacePastQueue` | `TestWithdrawFullQueueRetiresQueuedAndWithdrawsHeld` |
| 2 | Two plugins update a prefix concurrently; one gets denied by export policy while the other times out (`AC-12`) | `announceBatchToPeers` -> `recordAnnounced` -> `behind` -> `restoreUnsent` -> shared settlement | `TestDeniedOlderVersionWithdrawnAfterShieldingWriteCancels` |
| 3 | An operator configures an export rewrite that cannot be encoded for a forwarded route (`AC-13`) | `forwardUpdateSection` / `reactorForwardRSSectionResult` -> `res.unbuilt` -> `errForwardWithdrawn` | `TestForwardUnbuiltExportChangeWithdrawsHeldRoute` |
| 4 | A core router sees >65536 churned or live next hops/MEDs in `bgp-rib` and loses one path (`AC-14`) | `removePhysicalSource` / `purgeBestPrevSlot` -> `checkRouteBestChangeLocked` -> Loc-RIB + neighbors | `TestRIBBestChangeFullInternerPurgeUpdatesLocRIBAndNeighbors` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestWithdrawFullQueueRetiresQueuedAndWithdrawsHeld`, partial `taken`, `RestoreConfigured && queued`, exited retained `SameIssuer` | `internal/component/bgp/reactor/origin_announced_test.go` | `AC-11` | |
| `TestDeniedOlderVersionWithdrawnAfterShieldingWriteCancels`, `markUnanswered` after shielding, `newest_B < rev <= newest_A`, chain hand-off across 2+ in-flight writes, `holdsLocal` regression | `internal/component/bgp/reactor/origin_announced_test.go` | `AC-12` | |
| `TestForwardUnbuiltExportChangeWithdrawsHeldRoute`, unanswered contrast, mixed-UPDATE carried withdrawals, `SendSelectedRoutes` / `replayForwardPlan` / `replayAIGP` callers, fanout-dedup isolation, RS fast-path unbuilt | `internal/component/bgp/reactor/export_rewrite_unbuilt_test.go`, `forward_refused_outcome_test.go`, `forward_refused_callers_test.go`, `forward_rs_export_chain_test.go` | `AC-13` | |
| `TestRIBBestChangeFullInternerPurgeUpdatesLocRIBAndNeighbors` (>65536 live next hops, metrics, peers; non-session & session-end purges), churn free-list tests, `bestPrevRecord` 24B layout test | `internal/component/bgp/plugins/rib/rfc4271_rib_bestchange_test.go`, `rib_shutdown_test.go`, `doctor_test.go`, `rib_bestchange_bench_test.go` | `AC-14` | |
| `TestRFC9494SecondLLGRWithdrawalOfSameRouteSendsNothing` | `internal/component/bgp/reactor/rfc9494_llgr_cached_forward_test.go` | `AC-7` dedup (`C-2(a)`) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `bestPathRecord` indices (`AC-14`, `C-1(a)`) | `metricIdx` `0..MaxUint32`, `nextHopIdx` `0..MaxUint32`, `peerIdx` `0..(1<<24)-1` | `MaxUint32`, `MaxUint32`, `(1<<24)-1` | negative (unsigned) | `MaxUint32 + 1` / `1<<24` (`peerIdx` bitfield ceiling) |
| Partial full `opQueue` batch index `taken` (`AC-11`) | `0..len(NLRIs)` | `0`, `taken=1`, `taken=len(NLRIs)` | N/A | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| Route-server / route-reflector withdrawal replacement (`AC-1..AC-10`, `AC-13`) | `test/plugin/bgp-rs-withdrawal-replacement-fastpath.ci`, `test/plugin/bgp-rr-withdrawal-replacement.ci` | Egress refusal/withdrawal replacement on direct and fast-path rails (`C-2(a)`) | existing |
| `bgp-rib` runtime health & retired `doctor-bgp-best-change-untracked` (`AC-14`, `C-1(a)`) | `test/plugin/doctor-bgp-rib-runtime.ci` | `bgp-rib-runtime-health` check reports healthy without `doctor-bgp-best-change-untracked` | existing (verify/update in Phase 4 if referencing retired code) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-stale-route-export-deny-frr` | `test/interop/scenarios/bgp-stale-route-export-deny-frr/` | FRR (`10.7.1`) | Commit `1e65b6d4bb` on the wire: export-deny reload on GR/LLGR stale routes withdraws held routes and never sends stale ones (`decideStaleReadvertise`, `sendStaleReadvertiseUnit`, `runStaleChain`) after reading FRR 10.7.1 source | planned (moved 2026-12-30) |

## Subsystems changed

- `internal/component/bgp/reactor` -- AC-11 `writeWithdrawNLRIBatch` past-queue retirement/settlement with tracked `owner` and `RestoreConfigured`, AC-12 `directOriginTable` `inFlight`/`shielded`/`shieldedNewest` hand-off and shared settlement in `restoreUnsent`/`markUnanswered`, AC-13 `res.unbuilt` withdrawal + `errForwardWithdrawn` on `forwardUpdateSection` and direct unbuilt withdrawal on `reactorForwardRSSectionResult`, plus `AC-7` duplicate-LLGR-withdrawal unit test (`C-2(a)`).
- `internal/component/bgp/plugins/rib` -- AC-14 24-byte widened `bestPrevRecord` indices (`uint32` metric/next-hop, 24-bit peer + 8-bit flags), refcount/free-list recycling for `nextHops` and `metrics`, aborted-election snapshot leak fix, `ze_rib_bestpath_interner_size` description update, and retirement of `doctor-bgp-best-change-untracked` plus `unrecorded` / `opaqueUnrecorded` maps (`C-1(a)`).
- `internal/component/plugin/all` -- Retire `doctor-bgp-best-change-untracked` assertions in `bgp_doctor_codes_test.go` and `bgp_doctor_runtime_wiring_test.go` (`C-1(a)`).
- `internal/le/interoplab/bgp` -- Add `bgp-stale-route-export-deny-frr` checker, pure predicate, unit tests, and registration.
- `test/interop/scenarios` -- Add `bgp-stale-route-export-deny-frr` FRR scenario configuration.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Behavior fixes only; no config leaves or RPCs added |
| YANG validation constraints | N-A | No new leaf |
| YANG custom validators | N-A | No new leaf |
| CLI commands/flags | N-A | None added |
| CLI grammar (keyword before value) | N-A | None added |
| Editor autocomplete | N-A | None added |
| Functional test for new RPC/API | N-A | No new RPC |
| Pipe completeness | Yes | `internal/component/bgp/plugins/rib/rib_pipeline_best.go`, `rib_bestchange.go` -- retire interner-overflow `unrecorded` `selected: null` / `| best` doctor row (`C-1(a)`); unrelated `show rib` wire-NLRI-unkeyed `null` rows stay untouched |
| Env var registration | N-A | None added |
| Doctor check for runtime dependencies | Yes | `internal/component/bgp/plugins/rib/doctor_codes.go`, `doctor_runtime.go` -- retire `doctor-bgp-best-change-untracked` (`C-1(a)`) |
| Doctor code per problem class | Yes | Retire `doctor-bgp-best-change-untracked` (`codeDoctorBGPBestChangeUntracked`) in `bgp-rib-runtime-health` (`doctor_codes.go`, `doctor_runtime.go`, `internal/component/plugin/all/bgp_doctor_*_test.go`) because the 65536 cap is structurally eliminated (`C-1(a)`) |
| Prometheus counters/metrics | Yes | `internal/component/bgp/plugins/rib/rib.go` (`ze_rib_bestpath_interner_size` help string references 65536 cap today) |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new family |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | No | Egress bookkeeping bug fixes |
| 2 | Config syntax changed? | No | No syntax change |
| 3 | CLI command added/changed? | No | No CLI change |
| 4 | API/RPC added/changed? | No | `UpdateRoute` / `FilterUpdate` unchanged |
| 5 | Plugin added/changed? | Yes | `internal/component/bgp/plugins/rib/README.md` (`bestPrevInterner` unchanged boundary; docs in `rib-storage-design.md`) |
| 6 | Has a user guide page? | Yes | `docs/guide/redistribution.md`, `docs/features/bgp-protocol.md` (clarify `unbuilt` export rewrite withdraws held forwarded route, matching originated routes) |
| 7 | Wire format changed? | No | Standard RFC 4271 UPDATE withdrawals |
| 8 | Plugin SDK/protocol changed? | No | No SDK/RPC change |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4271.md` (`RFC4271-9.2-3` / `9.2-7` links if newly added tests verify them) |
| 10 | Test infrastructure changed? | No | Existing FRR Docker harness reused (`test/interop/scenarios/`, `internal/le/interoplab/bgp/`) |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md` (verify RS/forward rail export-refusal wording at line covering RS fast path deferral) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bgp/structural-forwarding.md` (retire one-write `restoreUnsent` gap, update full-queue withdraw and forwarded `unbuilt` prose), `docs/architecture/plugin/rib-storage-design.md` (update `uint16` / 65536 `bestPathRecord` description and retire interner-overflow `doctor-bgp-best-change-untracked` / `unrecorded` prose), `docs/architecture/doctor-and-health-checks.md` (remove `doctor-bgp-best-change-untracked` from `bgp-rib-runtime-health` per `C-1(a)`), `docs/architecture/testing/interop.md` (Phase 5 scenario) |
| 13 | Route metadata keys added/changed? | No | No metadata key changes |
| 14 | Prometheus counters added/changed? | Yes | `internal/component/bgp/plugins/rib/rib.go` (`ze_rib_bestpath_interner_size` description) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Retire `doctor-bgp-best-change-untracked` from `bgp-rib-runtime-health` (`docs/architecture/doctor-and-health-checks.md`, `internal/component/plugin/all/bgp_doctor_*_test.go`, `C-1(a)`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors` during Phase 2..4 edits to refresh `<!-- source: ... -->` lines |
| 17 | Existing docs show config/CLI/API examples for this area? | No | Internal protocol/bookkeeping invariants only |

### Public Pages

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `none: rg -n -i "best-change-untracked\|spurious withdrawal\|restoreUnsent\|unbuilt" features/` | Internal edge-case bookkeeping; feature page accurate | - |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/features/bgp-protocol.md`, `docs/guide/redistribution.md`; `none: rg -n -i "best-change-untracked\|bestPrevInterner" docs/guide/ docs/features/` | Both state `"suppresses"` / `"withheld from that destination"` for unapplyable modification (`AC-13` withdraws held version on unbuilt rewrite) | Phase 3 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -n -i "best-change-untracked\|spurious withdrawal\|restoreUnsent\|unbuilt" website/` | No affected website copy | - |
| Comparison (`docs/comparison.md`, `website/compare/`) | `docs/comparison.md`; `none: rg -n "export.*fail\|unbuilt" website/compare/` | `docs/comparison.md` notes RS fast path hands export failure back to plugin rail; clarify direct withdrawal on `unbuilt` (`AC-13`) | Phase 3 |
| Wiki (`../wiki/`) | Unavailable in sandbox (`../wiki/.git` inaccessible); sync `docs/features/bgp-protocol.md` and `docs/guide/redistribution.md` downstream | Update wiki mirrors during release doc sync | post-close |

## Design presentation

### What changes
1. **`AC-11` (Full `opQueue` withdrawal):** When a tracked plugin withdraws while `Peer.opQueue` is closed and full (or while `RestoreConfigured` keeps a configured route), `writeWithdrawNLRIBatch` settles unqueued/kept NLRIs via `endPastQueue`, retiring the plugin's queued `PeerOpAnnounce` and withdrawing any held version owned by that plugin on the wire while sparing static/default/operator/RIB/received slots.
2. **`AC-12` (Cancelled newer write):** `directOriginTable` tracks `inFlight`, `shielded`, and `shieldedNewest` on in-flight writes (`recordAnnounced`), handing the shield to the lowest higher `seq` or transferring it on overwrite, and invoking the shared settlement tail from `restoreUnsent` and `markUnanswered` under `settleContext` so an older denied plugin version's held route is promptly withdrawn when the shielding write never lands.
3. **`AC-13` (Unbuilt forwarded export rewrite):** Forwarded routes whose export filters accepted (`Action == OutcomeAccept`) yet failed rewrite construction (`res.unbuilt == true`) withdraw any held prior route (`mods.SetWithdraw()`, `groupRefused = stepUnbuilt`, `errForwardWithdrawn`, zero retry owed) on both `forwardUpdateSection` and direct on `reactorForwardRSSectionResult`, while unanswered filters (`res.failed && !res.unbuilt`) still drop without withdrawing.
4. **`AC-14` (`bestPrevInterner` capacity & recycling, `C-1(a)`):** All three reverse tables recycle released slots via refcounts/free-lists, indices widen inside the existing 24-byte pointer-free `bestPrevRecord` (`uint32` metrics, `uint32` next hops, 24-bit peers + 8-bit flags), non-session and session-end purges always fail over to surviving paths or withdraw cleanly, aborted elections no longer dispatch leaked `leak`/`l3vpn` snapshots, and `doctor-bgp-best-change-untracked`, interner-overflow `unrecorded` maps, and interner-overflow `show rib` `selected: null` UI rows are retired cleanly.
5. **Settled `AC-1..AC-10` & Interop (`C-2(a)` & `bgp-stale-route-export-deny-frr`):** Add `TestRFC9494SecondLLGRWithdrawalOfSameRouteSendsNothing` (`AC-7`), accept `010e649057` + `c8a2168953` as settling `AC-1..AC-10`, read FRR 10.7.1 GR/LLGR source, and prove stale export-deny reloads against FRR on the wire (`1e65b6d4bb`) before closing this spec.

### Before and after
1. **`AC-11` (Plugin withdraw on full closed queue):**
   - Before: Plugin withdraws `203.0.113.0/24`; `writeWithdrawNLRIBatch` returns queue-full, old route stays on peer, and plugin's queued announcement drains when session finishes sync.
   - After: Queued `PeerOpAnnounce` is retired immediately, held slot is withdrawn past the queue (or replaced by a survivor), and no drained announcement ever leaves.
2. **`AC-12` (Shielding write times out):**
   - Before: Plugin A's `A2` is denied by export policy while Plugin B's `B1` is recorded before writing; `B1` hits deadline before acquiring `writeMu`, calls `restoreUnsent`, and peer keeps `A1` indefinitely.
   - After: `B1` saw `behind` rely on its `inFlight` entry (`shielded = true`), so `B1`'s `restoreUnsent` settles the slot (offers any survivor or withdraws `A1`).
3. **`AC-13` (Forwarded export rewrite cannot be built):**
   - Before: Filter accepts UPDATE and asks for a modification that exceeds attr limits / fails build; `forwardUpdateSection` treats it like a hung filter (`owed++`), leaves peer holding the old route, and `rs` bounces it back.
   - After: Both `forwardUpdateSection` and `reactorForwardRSSectionResult` convert the UPDATE to a withdrawal (`adjOut` emits only if peer holds it) and settle with `errForwardWithdrawn` (no retry).
4. **`AC-14` (>65536 next hops / MEDs on purge leaving another path):**
   - Before: Peer 1's path is purged (`removePhysicalSource`) leaving Peer 2 with a new MED; `internMetric` saturates at 65536, raises `doctor-bgp-best-change-untracked`, and Peer 1's dead next hop remains in Loc-RIB and neighbor Adj-RIB-Out (or session-end purge drops the prefix completely).
   - After: Freed metrics/next-hops are recycled, indices widen to 32-bit/24-bit without extra memory per route, `doctor-bgp-best-change-untracked` and interner-overflow `unrecorded` maps are retired (`C-1(a)`), and Loc-RIB and neighbors immediately switch to Peer 2.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| (`AC-12`) Have `directOriginTable.behind` skip `inFlight` entries instead of hand-off tracking | Breaks duplicate-bytes suppression (`holdsLocal` withdraws `A1` even if `B1` carries identical bytes) and breaks `noteTaken` ordering |
| (`AC-13`) Bounce `res.unbuilt` from `forward_rs.go` to `bgp-rs` via `skipped` | Evaluates the export chain twice and double-counts modification failures; direct `mods.SetWithdraw()` matches every other RS build refusal |
| (`AC-14`) Refcount + free-list only while keeping 16-bit indices (65536 cap) | Fails when >65536 distinct next hops or MEDs are simultaneously live |
| (`AC-14`) Keep 16-bit tables + per-shard overflow side-map | Duplicates every `bestPrevStore` reader/writer (`collectBestPaths`, `gatherAggregateContributors`, `rib_leak`, `withdrawIfUnheld`, `show rib`) with higher memory/route than widening in place |
| (`AC-14`) Elect & install into Loc-RIB without a `bestPrev` record on overflow | Breaks `purgeBestPrevSlot`, `withdrawIfUnheld`, BMP/redistribution `collectBestPaths`, aggregates, VRF leak reloads, and `show rib \| best` invariants |
| (`C-1(b)`) Keep `doctor-bgp-best-change-untracked` and `unrecorded` maps behind a raised 16.7M/4.29B cap | Retains dead `unrecorded`/`opaqueUnrecorded` maps and UI paths for a limit practically unreachable after `bestPrevRecord` widening (rejected by Thomas, 2026-12-31) |
| (`C-2(b)`) Require `bgp-export-filter-withdraw-only-exported-frr`, `bgp-export-filter-no-spurious-withdraw.ci`, and `./le perf` RSS before closing this P1 release fix | Core `AC-1..AC-10` mechanism already landed and unit-tested (`010e649057`, `c8a2168953`); adding `TestRFC9494SecondLLGRWithdrawalOfSameRouteSendsNothing` suffices (rejected by Thomas, 2026-12-31) |

### Documents departed from

`none`. Existing `docs/architecture/bgp/structural-forwarding.md` ("One gap is known" at `restoreUnsent`, and forwarded `unbuilt` scope), `docs/architecture/plugin/rib-storage-design.md` (`uint16` / 65536 `bestPathRecord` narrative and interner-overflow `unrecorded` prose), and `docs/architecture/doctor-and-health-checks.md` (`bgp-rib-runtime-health` `doctor-bgp-best-change-untracked`) are updated in the implementing phases to match fixed code (`ai/rules/documentation.md`).

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Fate of the 65536 cap and `doctor-bgp-best-change-untracked` after `AC-14` (`internal/component/bgp/plugins/rib/doctor_codes.go`, `rib_bestchange.go`) | With `bestPrevRecord` widened in its existing 24 bytes to 32-bit next-hops/metrics (4.29B), 24-bit peers (16.7M), and refcount/free-lists on all three tables, 65536 saturation disappears. **(a) Recommended:** Retire `doctor-bgp-best-change-untracked`, `unrecorded` maps, and unrecorded `show rib` `selected: null` UI (`bgp_doctor_codes_test.go`, `bgp_doctor_runtime_wiring_test.go`) because the cap is structurally gone; **(b)** Keep `doctor-bgp-best-change-untracked` + `unrecorded` maps wired behind a raised cap field (16.7M peers / 4.29B next-hops & metrics, overridable in unit tests) to preserve `spec-show-rib-5` AC-20 UI contracts and doctor check parity | **(a) Approved (Thomas, 2026-12-31)** |
| C-2 | Remaining historical `AC-1..AC-10` verification artifacts (`bgp-export-filter-withdraw-only-exported-frr` FRR scenario, `bgp-export-filter-no-spurious-withdraw.ci`, `./le perf` RSS bound; Note: `AC-7` duplicate-LLGR-withdrawal unit test adds directly to `internal/component/bgp/reactor/`) | **(a) Recommended:** Add the cheap `AC-7` duplicate-LLGR-withdrawal unit test here, accept `010e649057` + `c8a2168953` (`TestValidationHeldPathWithdrawsOnlyAdvertised` + `adj_rib_out_reclaim_test.go`) as settling `AC-1..AC-10`, and close this spec once `AC-11..AC-14` + `bgp-stale-route-export-deny-frr` land (splitting any desired extra `AC-1..AC-10` `.ci`/FRR/perf campaign into `plan/post-release/` or `plan/release/validation/` validation work per Disposition); **(b)** Keep `bgp-export-filter-withdraw-only-exported-frr`, `bgp-export-filter-no-spurious-withdraw.ci`, and `./le perf` RSS inside this P1 release spec before closing it | **(a) Approved (Thomas, 2026-12-31)** |

## Implementation Steps

1. **Phase 1: Wiring (`AC-11..AC-14` failing tests)** -- Write failing unit tests in `internal/component/bgp/reactor` (`origin_announced_test.go`, `export_rewrite_unbuilt_test.go`, `forward_rs_export_chain_test.go`) and `internal/component/bgp/plugins/rib` (`rfc4271_rib_bestchange_test.go`) proving each of the four defects fails on HEAD for its exact root cause.
   - Verify: new tests compile and fail specifically for `AC-11..AC-14`.
2. **Phase 2: `AC-11` & `AC-12` (unblocked direct-origin fixes in `internal/component/bgp/reactor`)** -- Thread optional `owner` into `writeWithdrawNLRIBatch` to run `endPastQueue` on `ErrOpQueueFull` / `RestoreConfigured && queued` (plus `SameIssuer` retained check in `retireQueuedVersions`); add `inFlight`/`shielded`/`shieldedNewest` hand-off in `directOriginTable` and call shared settlement helper from `restoreUnsent` / `markUnanswered`; update `docs/architecture/bgp/structural-forwarding.md` and the three owned reactor journal rows.
   - Verify: scoped `./le test unit pkg path ./internal/component/bgp/reactor/ vet`.
3. **Phase 3: `AC-13` & `AC-7` (`internal/component/bgp/reactor`)** -- Handle `res.unbuilt` explicitly in `forwardUpdateSection` (`groupRefused = stepUnbuilt`, `IsEOR()` guard, `errForwardWithdrawn`) and `reactorForwardRSSectionResult` (`if res.failed && !res.unbuilt`, avoiding double refusal counting); add `TestRFC9494SecondLLGRWithdrawalOfSameRouteSendsNothing` (`AC-7`, `C-2(a)`); update `docs/architecture/bgp/structural-forwarding.md`, `docs/features/bgp-protocol.md`, `docs/guide/redistribution.md`, `docs/comparison.md`, and the `AC-13` journal row.
   - Verify: scoped `./le test unit pkg path ./internal/component/bgp/reactor/ vet`.
4. **Phase 4: `AC-14` (`internal/component/bgp/plugins/rib` & `internal/component/plugin/all`, `C-1(a)`)** -- Widen `bestPrevRecord` / `bestPrevSibling` indices inside 24B/8B pointer-free layout, add refcount/free-list recycling on `nextHops` and `metrics`, clear aborted `snaps`, update `ze_rib_bestpath_interner_size`, retire `doctor-bgp-best-change-untracked`, `unrecorded` / `opaqueUnrecorded` maps, and interner-overflow `show rib` `selected: null` UI (`bgp_doctor_codes_test.go`, `bgp_doctor_runtime_wiring_test.go`), update `docs/architecture/plugin/rib-storage-design.md` and `docs/architecture/doctor-and-health-checks.md`, and mark journal row fixed.
   - Verify: scoped `./le test unit pkg path ./internal/component/bgp/plugins/rib/ vet`, `./le test unit pkg path ./internal/component/plugin/all/ vet`, and `BenchmarkBestPathRecordHeapFootprint`.
5. **Phase 5: Interop (`bgp-stale-route-export-deny-frr`)** -- Read FRR 10.7.1 GR/LLGR source and record facts in `docs/architecture/testing/interop.md`; author `bgp-stale-route-export-deny-frr` in `test/interop/scenarios/` and `internal/le/interoplab/bgp/` verifying commit `1e65b6d4bb` on the wire; run `./le doc check all` and `./le rfc check`.
   - Verify: live Docker interop scenario passes on Linux (`claude` via `./le coord host`), scoped Go tests + lint green.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | `AC-11..AC-14` and `bgp-stale-route-export-deny-frr` implemented and proven |
| Correctness | Zero UPDATE writers bypass `Session.beginAdjOut`; failed `opQueue` withdrawals retire queued announces and settle held routes; shielded in-flight writes settle on cancel/unanswered; `unbuilt` returns `errForwardWithdrawn`; purged best paths never stick in Loc-RIB or neighbors |
| Data flow | `forwardUpdateSection` and `reactorForwardRSSectionResult` agree on `unbuilt` vs `failed`; `bestPrevStore` remains single source of truth |
| Memory & Locks | `bestPrevRecord` remains 24B with 0 pointers; `-race` passes on `reactor` and `rib` (`nextHopsMu` / `metricsMu` / `peersMu` lock ordering) |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| `AC-11..AC-13` reactor fixes + tests | `./le test unit pkg path ./internal/component/bgp/reactor/ vet` + `./le go lint run scope ./internal/component/bgp/reactor` |
| `AC-14` `bgp-rib` interner fix + tests | `./le test unit pkg path ./internal/component/bgp/plugins/rib/ vet` + `./le go lint run scope ./internal/component/bgp/plugins/rib` |
| `bgp-stale-route-export-deny-frr` interop | Live Docker run of `bgp-stale-route-export-deny-frr` + `./le doc check all` + `./le rfc check` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Resource exhaustion (`AC-14`) | Unbounded next-hop / MED churn from external peers can no longer saturate 65536 slots or lock out Loc-RIB failover |
| Route hijack / zombie route containment (`AC-11`, `AC-12`, `AC-13`) | Withdrawn or unbuildable routes cannot linger on peer Adj-RIB-Out or drain out after plugin revocation |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for wrong reason | Fix test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior; if misunderstood -> RESEARCH |
| Lint failure | Fix inline; if architectural -> DESIGN |
| Interop scenario fails | Check FRR 10.7.1 source facts (`interop.md`) and scenario config |
| 2 failed verification attempts in execution | Hand back with `enter_plan_mode` |

## Design Insights

- The API rail's `adjRIBOut` and forward gates now share one per-session table (`Session.beginAdjOut`), while the four remaining defects sit at queue boundaries (`Peer.opQueue` vs `adjOut`), write-window concurrency (`recordAnnounced` vs `offerBehind`), filter outcome classification (`res.unbuilt` vs `res.failed`), and fixed-width 16-bit interning (`bestPrevInterner`).

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| (`AC-11`) Thread optional `owner` into `writeWithdrawNLRIBatch` to reuse `endPastQueue` | Duplicate `replacePastQueue` loop directly in `withdrawDirectWithOwnership` | Single settlement path covering both `!anySurvivor` and `plan.toWithdraw`, plus `RestoreConfigured` |
| (`AC-12`) Add `inFlight`/`shielded`/`shieldedNewest` hand-off in `directOriginTable` | Ignore `inFlight` in `behind` | Preserves `holdsLocal` duplicate-bytes suppression and `noteTaken` ordering |
| (`AC-13`) Separate `res.unbuilt` from unanswered `res.failed` directly on both forward rails | Hand `res.unbuilt` from RS fast path back via `skipped` | Avoids double chain evaluation and double refusal counting; achieves parity with `errExportRewriteUnbuilt` |
| (`AC-14`) Widen indices inside 24B `bestPrevRecord` + add refcount/free-lists to `nextHops` and `metrics` | Keep 65536 cap; overflow side-map; elect without record | Eliminates 65536 limit with 0 extra bytes/route and 0 GC pointers while bounding churn memory |

## Known Limitations
- `bestPrevInterner` retains an architectural bound of `16,777,216` simultaneously live distinct peer slots (`24`-bit `peerIdx`) and `4,294,967,296` live distinct next hops / metric tuples (`32`-bit indices) once `AC-14` lands.

## Owned journal rows

| Class file | Date | Surface (short) | Status at HEAD |
|------------|------|-----------------|----------------|
| `plan/journal/guard-added-to-one-half-of-a-pair.md` | 2026-12-23 | `writeWithdrawNLRIBatch`: a plugin's withdrawal with a full queue (`AC-11`) | open |
| `plan/journal/record-written-before-the-operation-succeeds.md` | 2026-12-23 | `recordAnnounced`: an older version denied while a newer command writes (`AC-12`) | open |
| `plan/journal/guard-added-to-one-half-of-a-pair.md` | 2026-12-23 | `forwardUpdateSection`: a forwarded route whose export change cannot be built (`AC-13`) | open |
| `plan/journal/guard-addition-drops-what-it-refuses.md` | 2026-12-30 | `internNextHop`, `internMetric` of `bgp-rib`: a full best-path table keeps a removed route (`AC-14`) | open |

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 9.1.3 & Section 4.3 | Excluded routes previously advertised MUST be withdrawn; routes not held send nothing | Unanswered export filter (`failed && !unbuilt`) preserves held route and owes retry; non-source-bound bare API withdrawals preserve `hasAdvertised` | `TestForwardUnbuiltExportChangeWithdrawsHeldRoute`, `TestDeniedOlderVersionWithdrawnAfterShieldingWriteCancels`, `TestRIBBestChangeFullInternerPurgeUpdatesLocRIBAndNeighbors`, `TestWithdrawFullQueueRetiresQueuedAndWithdrawsHeld` | Unanswered filter contrast test, `holdsLocal` duplicate-bytes test |

## Disposition

| Field | Value |
|-------|-------|
| Date | 2026-12-07 (re-checked 2026-12-31) |
| Checked at | `ab1b1789a4` (re-checked against current `HEAD`) |
| Verdict | SUPERSEDED for `AC-1..AC-10`; OPEN for `AC-11..AC-14` + `bgp-stale-route-export-deny-frr` |
| Evidence | Commit `010e649057` (`Session.beginAdjOut`, `adjOutWrite.allow`, `adjOutWrite.filter`, `adjRIBOut`) and `c8a2168953` (`adj_rib_out_reclaim_test.go`) settled `AC-1..AC-10`; zero BGP UPDATE writers bypass `beginAdjOut` on current `HEAD` |
| Evidence | `AC-11` (`writeWithdrawNLRIBatch`), `AC-12` (`recordAnnounced`/`restoreUnsent`), `AC-13` (`forwardUpdateSection`/`reactorForwardRSSectionResult` ignoring `res.unbuilt`), `AC-14` (`bestPrevInterner` 65536 cap / no free-list on `nextHops` and `metrics`), and `bgp-stale-route-export-deny-frr` remain unfixed/absent on `HEAD` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Subsystem, Priority, Scope, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] A `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never ticked
- [ ] No code snippets
- [ ] `## Subsystems changed` names directories, never files
- [ ] Current Behavior and Data Flow sections completed with Changed-Wire Census
- [ ] AC-N rows carry testable assertions and permitted survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration and Documentation checklists answered cleanly

### Goal Gates (MUST pass)
- [ ] Active `AC-11..AC-14`, `AC-7` duplicate-LLGR-withdrawal dedup unit test, and `bgp-stale-route-export-deny-frr` all demonstrated (`AC-1..AC-10` settled per Disposition and `C-2(a)`)
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Scoped package unit tests (`./le test unit pkg path ./internal/component/bgp/reactor/ vet`, `./le test unit pkg path ./internal/component/bgp/plugins/rib/ vet`, `./le test unit pkg path ./internal/component/plugin/all/ vet`), lint, and Docker interop (`bgp-stale-route-export-deny-frr`) pass after edits (no `./le verify`)
- [ ] Integration and Documentation checklists updated with evidence
- [ ] Architectural Verification table filled
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every `A-N` confirmed or broken, none `open`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Interop test `bgp-stale-route-export-deny-frr` passes against FRR
