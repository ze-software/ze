# Spec: fib-vpp-enabled-and-batching-leaves

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | vpp |
| Release reason | Post-release by owner ruling of 2026-11-28 (voice-transcribed: "VPP is for post-release"; "we do not have the time to complete VPP before the release"; `ai/META-DECISIONS.md`, Goal and scope): the first release ships the kernel dataplane and does not present VPP as supported, so this VPP work no longer holds it. It stays owed before VPP is announced as supported. Earlier release reason: VPP enable and batching schema promises must agree with actual application and refusal behavior. |
| RFC gaps | - |
| Depends | AC-1 and AC-2: `spec-fib-kernel-label-ownership` (landed in `main`: added `BestChangeEntry.PathMTU`, moved RSVP-TE ingress LSPs into `locrib` at distance 100, moved LDP label bindings into `sysrib` decoration, and deleted `fib-vpp`'s table-0 push). The batching leaves depend on nothing. |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-26 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions (2026-11-24)

| Leaves | Decision |
|--------|----------|
| `fib { vpp { enabled } }` | Delete the leaf; presence of the `fib { vpp }` block plus Junos-style `deactivate`/`activate` controls whether VPP FIB programming is active. Already completed in `main` (2026-12-21, YANG revision `2026-12-21`, `TestFibVPPConfigHoldsNoEnabledSwitch`). |
| `fib { vpp { batch-size; batch-interval-ms; } }` | Keep both leaves and implement VPP FIB route batching in `internal/plugins/fib/vpp/`, removing the deferred-error refusal in `parseFibVPPConfig` (updated 2026-11-24). |

## Task

**What is already resolved for `enabled`.**
On 2026-12-21 `fib { vpp { enabled } }` was deleted from `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` (revision `2026-12-21`), `parseFibVPPConfig` (`internal/plugins/fib/vpp/fibvpp.go`) rejects `enabled` as an unknown key, `TestFibVPPConfigHoldsNoEnabledSwitch` (`internal/plugins/fib/vpp/register_test.go`) and `test/parse/fib-vpp-config-valid.ci` (`stdin=switch`) prove the refusal, and `docs/guide/vpp.md` documents that container presence is the switch. This spec preserves that deletion and its tests unchanged.

**What remains broken for `batch-size` and `batch-interval-ms`.**
`internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` still declares `batch-size` (uint16, default 256) and `batch-interval-ms` (uint16, default 10) with descriptions stating that the plugin implements no batching and refuses any configuration that writes either leaf. `parseFibVPPConfig` (`internal/plugins/fib/vpp/fibvpp.go`) actively refuses both leaves with `opererr.New("fib vpp "+leaf+" is not implemented", ..., "delete fib vpp "+leaf)`. Per the owner decision of 2026-11-24, Ze must implement VPP FIB route batching in `internal/plugins/fib/vpp/`, tighten the YANG range constraints (`batch-size` `1..65535` default `256`, `batch-interval-ms` `1..60000` default `10` with `units milliseconds`), accept and apply both leaves live on reload without restarting VPP or raising a doctor warning, and update the YANG descriptions and operator guide.

Because GoVPP's `api.Channel` (`internal/component/vpp/conn.go`, `NewChannel`) carries strictly one request in flight at a time and VPP has no multi-route `ip_route_add_del_v2` message, route batching in `fib-vpp` provides two concrete operational benefits driven by the writer's existing `fibVPP.run` goroutine (zero per-event goroutines):
1. Cross-emission per-`(routeTable, prefix)` coalescing within `batch-interval-ms` while preserving first-seen slot order (preserving `sysrib`'s cover-before-dependent order). Rapid updates to the same prefix across consecutive emissions collapse into a single VPP API write.
2. Bounded-chunk dispatch of at most `batch-size` entries per `f.mu` lock acquisition so large replays and bursts release `f.mu` between chunks and do not starve `show fib vpp`, synchronous `handleMPLSEntry`, runtime doctor checks, or VPP reconnects.

Setting `batch-size 1` dispatches immediately with no cross-emission accumulation. `(mpls-fib, entry)` handling (`handleMPLSEntry`) remains synchronous with `EntryBatch.Acknowledge` and never passes through the IP route batcher.

**Also carried here: the VPP halves of the label-ownership fix (AC-1 and AC-2).**
On 2026-11-28 the owner ruled VPP post-release (`ai/META-DECISIONS.md`, Goal and scope), so `spec-fib-kernel-label-ownership` (now landed in `main`) handed this spec its two VPP-only obligations:
- **AC-1 (`BestChangeEntry.PathMTU` warning):** RSVP-TE ingress LSPs now reach `fib-vpp` as labeled `(system-rib, best-change)` entries carrying `BestChangeEntry.PathMTU`. VPP has no per-route MTU, and `fib-vpp` currently warns only on `(mpls-fib, entry)` via `warnPathMTULocked` (`internal/plugins/fib/vpp/mplsentry.go`). This spec wires the shared once-per-writer `pathMTUWarned` warning and `doctor-fib-vpp-mpls-path-mtu` finding onto the best-change install/replace path (clearing `PathMTU` on discard routes in `vppChangeOf`), widens `doctor_label.go` text, and updates `docs/architecture/mpls/mpls-kernel.md`.
- **AC-2 (selected route preserved under label sources):** Proves in both unit tests and a portable daemon-to-VPP-stub `.ci` functional test that when BGP labeled-unicast (or `static`) wins a prefix in VPP, LDP label bindings (and RSVP-TE / table-0 `OpPush`) leave the winning route in VPP untouched while a positive-control eligible static prefix IS decorated with its LDP label.

`plan/post-release/features/spec-finish-vpp-stub.md` covers the VPP stub itself and does not overlap this spec.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts: registration, process boundary, `ze_vpp` compile tag, long-lived worker goroutines
  → Decision: every plugin runs internal or external; goroutines are long-lived workers on a channel, never one per event; config backends enforce exact-or-reject at verify.
  → Constraint: `fib-vpp` stays behind `ze_vpp`, adds no per-event goroutines, and drives batching from the existing `fibVPP.run` worker.
- [ ] `internal/plugins/fib/README.md` and `docs/architecture/fib/README.md` - FIB writer plugin boundaries
  → Decision: FIB writers own dataplane programming only; route selection, next-hop resolution, and LDP decoration stay in `locrib`/`sysrib`.
  → Constraint: `fib-vpp` never re-implements route selection or table-0 push outside `(system-rib, best-change)`.
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - VPP FIB source `ze-fib-vpp`, stale IP route sweep, table-id atomic reload, reply timeouts
  → Decision: `fib vpp table-id` is stored atomically outside `fibMu` so `OnConfigApply`'s 1s budget never blocks behind VPP reconnects or route batches; `sweepStaleRoutes` runs after `labelSweepDelay`.
  → Constraint: `batch-size` and `batch-interval-ms` MUST also be stored atomically outside `fibMu`, and `fibVPP.run` MUST drain all queued coalesced entries BEFORE `sweepStaleRoutes()` runs so replayed routes are never swept as stale.
- [ ] `docs/architecture/fib/fib-depth-4-srv6.md` - VPP SRv6 policy, steering, fallback, and former-table cleanup
  → Decision: `processEvent` reconciles SRv6 ownership and cleans former-main steering after applying each main-table change; withdrawals still run on the replacement writer during restore.
  → Constraint: coalescing MUST preserve `VerbRemove` (never silently dropping a withdrawal that may remove an installed VPP route or former-main SRv6 steering) and MUST NOT lose `retired` fences.
- [ ] `docs/architecture/mpls/mpls-kernel.md` - table-0 push ownership in `sysrib`, VPP MPLS table 0, path-MTU warning, `fib-vpp-label-entries` doctor check
  → Decision: `sysrib` is the sole IP-table arbiter for both `fib-kernel` and `fib-vpp`; `(mpls-fib, entry)` carries only `OpSwap`/`OpPop` and `TableID != 0` bypasses, with synchronous `mplsfib.Apply` acceptance; VPP has no per-route MTU and warns once per writer under `doctor-fib-vpp-mpls-path-mtu`.
  → Constraint: `handleMPLSEntry` MUST stay synchronous outside the IP batcher; `BestChangeEntry.PathMTU > 0` on a successful install/replace shares `f.pathMTUWarned` with `(mpls-fib, entry)` and updates the "VPP has no per-route MTU" paragraph in `mpls-kernel.md`.
- [ ] `docs/architecture/config/transaction-protocol.md` - `sdk.ConfigTx` lifecycle, verify/apply/rollback, empty `{}` section on block deletion
  → Decision: `sdk.ConfigTx` distinguishes absent root (no change) from empty `{}` root (block deleted, revert to defaults).
  → Constraint: `parseFibVPPSections` MUST return default `fibVPPConfig{tableID: 0, batchSize: 256, batchIntervalMs: 10}` on `""` / `"{}"` and as the initial value of `sdk.NewConfigTx`, so deleting `fib { vpp }` restores defaults `256` and `10`, not `0`.
- [ ] `docs/architecture/rib/unified-locrib.md` - cover-before-dependent publication order in `sysrib`, LDP binding decoration, `PathMTU` propagation
  → Decision: `sysrib` orders covering routes ahead of routes resolving through them; LDP decorates `ospf`, `isis`, `static` only, never `bgp` or already-labeled routes.
  → Constraint: the batcher MUST preserve first-seen slot order on coalescing so a covering route queued ahead of a dependent route never moves behind it.
- [ ] `docs/research/vpp-deployment-reference.md` and `docs/guide/vpp.md` - GoVPP 1-in-flight channel, `fib vpp` operator documentation
  → Decision: GoVPP `api.Channel` carries one request at a time; `docs/guide/vpp.md` documents every `fib.vpp.*` leaf.
  → Constraint: update `docs/guide/vpp.md` in the same diff as the YANG and parser changes so operator documentation never says `batch-size` and `batch-interval-ms` are unimplemented after they ship.
- [ ] `docs/architecture/testing/ci-format.md` and `docs/architecture/testing/runner-architecture.md` - `.ci` directives, compiled fixture drivers, state-based fences
  → Decision: functional tests assert on observed state (VPP stub JSONL log), never sleeps; modifying existing test expectations requires prior `ze-test-judge` approval.

### RFC Summaries (Scope: plugin)
- [ ] `standards/rfc/short/rfc3032.md` - MPLS label stack encoding and tunnel/path MTU obligations (Section 3.6)
  → Constraint: VPP has no per-route MTU (`RFC3032-3.6-2` remains a documented VPP gap in `rfc3032.md`), so `fib-vpp` MUST warn once per writer under `doctor-fib-vpp-mpls-path-mtu` whenever an RSVP-TE ingress route on `(system-rib, best-change)` carries `PathMTU > 0`, just as it already warns for `(mpls-fib, entry)`.

**Key insights:**
- `fib { vpp { enabled } }` is already deleted in `main` (2026-12-21); do not re-do it and keep `TestFibVPPConfigHoldsNoEnabledSwitch` and `test/parse/fib-vpp-config-valid.ci` (`stdin=switch`) intact.
- `sdk.ConfigTx` passes a zero/default struct as its initial state and sets `cfg = defaultFibVPPConfig()` when `s.Data` is `""` or `"{}"` (block removed); forgetting to initialize `batchSize: 256, batchIntervalMs: 10` there would silently leave `0` on block removal or startup without a `fib { vpp }` block.
- `TestSRv6SubscriptionResolvesCurrentWriter` and `TestSRv6SubscriptionWaitsForPublication` call `subscribeFibVPP` on a `newFibVPP(...)` that never starts `f.run(...)`, so `f.enqueueEvent(batch)` MUST dispatch synchronously via `f.processEvent(batch)` whenever the writer's batcher loop is not active (`f.batcher == nil`) or when `batchSize == 1` with an empty queue.
- Updating existing test assertions in `test/parse/fib-vpp-config-valid.ci` (`stdin=batchsize`, `stdin=batchinterval`) and `TestFibVPPValidationRefusesWhatStartRefuses` (`internal/plugins/fib/vpp/register_test.go`) requires independent `ze-test-judge` approval (`./le test weakened approve`) before editing.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` - revision `2026-12-21` already removed `enabled`. Declares `table-id` (uint32, default 0), `batch-size` (uint16, no range, default 256, description says not implemented/refused), and `batch-interval-ms` (uint16, no range, no units, default 10, description says not implemented/refused).
- [ ] `internal/plugins/fib/vpp/fibvpp.go` - `fibVPPConfig` holds `tableID uint32` only; `parseFibVPPConfig` refuses `batch-size` and `batch-interval-ms` with `opererr.New("fib vpp "+leaf+" is not implemented", ..., "delete fib vpp "+leaf)` and rejects any unknown key (including `enabled`). `processEvent` processes an entire `incomingBatch` under one `f.mu.Lock()` hold and never inspects `c.PathMTU`. `run` emits replay requests and waits on `time.NewTimer(labelSweepDelay)` to call `sweepStaleRoutes`, `sweepStaleLabels`, and `finishReplayWindow`.
- [ ] `internal/plugins/fib/vpp/register.go` - `runFibVPPWithOpener` stores `tableID atomic.Uint32` outside `fibMu`, registers `newFibVPPConfigTx`, starts `go next.run(runCtx, false)`, subscribes `subscribeFibVPP` (which calls `(*current).processEvent(batch)` under `fibMu`), and subscribes `subscribeFibVPPLabels` (which calls `(*current).handleMPLSEntry(batch)` synchronously under `fibMu`).
- [ ] `internal/plugins/fib/vpp/mplsentry.go` - `warnPathMTULocked(e *mplsfib.Entry)` sets `f.pathMTUWarned = true` and logs once with `codePathMTUUnenforced`; called only from `addLabelEntryLocked` on `(mpls-fib, entry)`.
- [ ] `internal/plugins/fib/vpp/tables.go` - `vppChangeOf` clears `c.Labels` and `c.SRv6SID` when `c.RouteType.Discards()`, leaving `c.PathMTU` untouched.
- [ ] `internal/plugins/fib/vpp/doctor_label.go` - `pathMTUCodeMeta` and `labelDoctorFindings` mention only label entries requested by a label source (RSVP-TE), not RSVP-TE ingress routes on `(system-rib, best-change)`.
- [ ] `internal/plugins/fib/vpp/register_test.go` - `TestFibVPPConfigHoldsNoEnabledSwitch` proves `enabled` is rejected; `TestFibVPPValidationRefusesWhatStartRefuses` asserts `batch-size` and `batch-interval-ms` are refused as not implemented.
- [ ] `internal/plugins/fib/vpp/apply_test.go`, `doctor_label_test.go`, `register_doctor_test.go`, `mplsentry_table0_test.go`, `table_pending_test.go`, `config_tx_test.go` - unit coverage for `processEvent`, `warnPathMTULocked`, table-0 `OpPush` refusal, atomic `table-id` config tx, and doctor findings.
- [ ] `internal/component/sysrib/events/events.go` - `BestChangeEntry.PathMTU uint32` (`json:"path-mtu,omitempty"`) is already present and populated by `sysrib`.
- [ ] `internal/component/vpp/conn.go` - `Connector.NewChannel` documents that a GoVPP `api.Channel` carries one request at a time.
- [ ] `test/parse/fib-vpp-config-valid.ci`, `test/vpp/vpp-mpls-push.ci`, `internal/test/fixture/misc_fixture_vpp.go`, `internal/test/fixture/register_vpp_mpls_ldp_pop.go` - existing parse and VPP stub functional tests and fixture drivers.

**Behavior to preserve:**
- `fib { vpp { enabled } }` stays absent from YANG and rejected by `ze config validate`, commit, and `parseFibVPPConfig` (`TestFibVPPConfigHoldsNoEnabledSwitch`, `test/parse/fib-vpp-config-valid.ci` `stdin=switch`).
- `fib { vpp { table-id } }` keeps its existing range check (`1000..1999` refused), atomic store outside `fibMu`, wait-for-next-writer semantics, and `doctor-fib-vpp-table-id-pending` check (`TestFibVPPCommitDoesNotWaitForVPP`, `TestFibVPPDoctorReportsAPendingTable`).
- `handleMPLSEntry` stays synchronous with `EntryBatch.Acknowledge` and never enters the IP batcher.
- `f.processEvent(batch)` stays a synchronous chunk executor so every existing unit test calling `processEvent` directly or calling `subscribeFibVPP` without `f.run` keeps working unchanged.
- `sysrib` cover-before-dependent ordering, SRv6 ownership reconciliation and former-main cleanup, stale-route and stale-label sweeps at `labelSweepDelay`, `show fib vpp` output schema, and `doctor-fib-vpp-mpls-path-mtu` code/severity/fix all remain preserved.

**Behavior to change:**
- `ze-fib-vpp-conf.yang` (and regenerated `compiled.go`): add `range "1..65535"` to `batch-size` (default `256`), add `range "1..60000"` and `units milliseconds;` to `batch-interval-ms` (default `10`), and replace the "not implemented / refused" descriptions and `ze:help` strings with the real behavior.
- `parseFibVPPConfig`, `parseFibVPPSections`, `fibVPPConfig`, `newFibVPPConfigTx`: accept `batch-size` (`1..65535`, default `256`) and `batch-interval-ms` (`1..60000`, default `10`), refuse out-of-range values with `opererr` naming the leaf, bounds, and fix, store both atomically outside `fibMu` on live apply/rollback, and wake the active batcher non-blockingly without restarting VPP or raising a doctor warning.
- `fibVPP.run` and new `batcher.go`: coalesce `(system-rib, best-change)` entries across emissions by `(routeTable, prefix)` in first-seen order within `batch-interval-ms` (armed on empty-to-non-empty transition, never reset on subsequent enqueues) and dispatch bounded chunks of at most `batch-size` entries per `f.mu` lock acquisition, with flush barrier before `sweepStaleRoutes()` and immediate discard on `retired`/`ctx.Done()`.
- `mplsentry.go`, `tables.go`, `fibvpp.go`, `doctor_label.go`, `docs/architecture/mpls/mpls-kernel.md`: share `warnPathMTULocked(pathMTU uint32, inLabel uint32, fec netip.Prefix)` across `(mpls-fib, entry)` and `(system-rib, best-change)` installs/replaces, clear `PathMTU` on discard routes, widen doctor text, and update the architecture doc and `docs/guide/vpp.md`.
- Add unit tests for batching, coalescing, live reload, AC-1, and AC-2, plus portable `.ci` functional tests `test/vpp/vpp-mpls-push-keeps-selected-route.ci` and `test/vpp/vpp-fib-batching.ci`; update `test/parse/fib-vpp-config-valid.ci` and `TestFibVPPValidationRefusesWhatStartRefuses` after independent `ze-test-judge` approval.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| `fib-vpp` config transaction (`sdk.ConfigTx`) | `internal/plugins/fib/vpp/fibvpp.go` `newFibVPPConfigTx`, `parseFibVPPSections`, `verifyFibVPPConfig`; `internal/plugins/fib/vpp/register.go` `runFibVPPWithOpener` | Parses `fib/vpp` sections for `ze config validate`, Stage 2 configure, verify, apply, and rollback; stores `tableID` atomically outside `fibMu` without blocking `OnConfigApply`'s 1s budget | Extends: parses `batch-size` and `batch-interval-ms` with defaults (`256`, `10`), stores them atomically outside `fibMu`, and signals the active batcher non-blockingly on apply/rollback |
| `fib-vpp` writer worker goroutine | `internal/plugins/fib/vpp/fibvpp.go` `fibVPP.run`; `internal/plugins/fib/vpp/register.go` `runFibVPPWithOpener` | Single long-lived goroutine per writer that emits replay requests, waits `labelSweepDelay`, runs stale sweeps and `finishReplayWindow`, and exits on `ctx.Done()` | Extends: turns `fibVPP.run`'s `select` loop into the event-driven route batcher + sweep loop with flush-before-sweep and discard-on-retire barriers, adding zero new goroutines (`ai/rules/goroutine-lifecycle.md`) |
| `fib-vpp` route chunk executor | `internal/plugins/fib/vpp/fibvpp.go` `fibVPP.processEvent`, `applyChange`, `processMPLSChange` | Acquires `f.mu`, converts each entry via `vppChangeOf`, reconciles SRv6, installs/replaces/withdraws via VPP/MPLS/SRv6 backends, tracks failures, and cleans former-main SRv6 steering | Extends: stays the synchronous chunk executor called by the batcher in chunks of at most `batch-size` and by direct unit tests; adds `warnPathMTULocked(c.PathMTU, 0, c.Prefix)` after successful `VerbInstall`/`VerbReplace` when `c.PathMTU > 0` |
| `fib-vpp` path-MTU once-per-writer warning & doctor check | `internal/plugins/fib/vpp/mplsentry.go` `warnPathMTULocked`; `internal/plugins/fib/vpp/doctor_label.go` `pathMTUCodeMeta`, `labelDoctorFindings` | Logs once per writer (`f.pathMTUWarned`) and reports one `doctor-fib-vpp-mpls-path-mtu` warning in `fib-vpp-label-entries` when an `(mpls-fib, entry)` carries `PathMTU > 0` | Extends: widens `warnPathMTULocked` signature to `(pathMTU uint32, inLabel uint32, fec netip.Prefix)` and updates doctor text so `(system-rib, best-change)` RSVP-TE ingress routes share the exact same once-per-writer flag and doctor code |
| `fib-vpp` discard normalization | `internal/plugins/fib/vpp/tables.go` `vppChangeOf` | Strips `Labels` and `SRv6SID` when `c.RouteType.Discards()` so discard routes never forward traffic | Extends: also clears `c.PathMTU = 0` on discard routes so a blackhole/unreachable/prohibit route never raises a path-MTU warning |
| `sysrib` LDP label-binding decoration & table-0 push refusal | `internal/component/sysrib/ldp_binding.go` `handleMPLSFIBEvent`, `decorateLDPPath`; `internal/core/mplsfib/label.go` `ValidateEntry`; `internal/plugins/fib/vpp/mplsentry.go` `handleMPLSEntry` | `sysrib` decorates only eligible unlabeled routes (`ospf`, `isis`, `static`) on `(mpls-fib, label-binding)` and never overwrites BGP-LU; `ValidateEntry` and `fib-vpp` refuse table-0 `OpPush` on `(mpls-fib, entry)` | Does not replace (already landed): AC-2 adds the VPP unit and portable `.ci` daemon-to-VPP-stub proofs pinning that BGP-LU in VPP survives LDP bindings and table-0 `OpPush` while a static control prefix gets decorated |
| VPP functional stub & fixture harness | `internal/test/fixture/misc_fixture_vpp.go` `startVPPStub`, `startVPPPeer`, `startVPPZe`, `vppLogMatches` | Runs `le test vpp stub`, `le test peer`, and `ze start` with `vpp { external true; }` and asserts on the stub's JSONL log | Extends: adds fixture drivers for `vpp/vpp-mpls-push-keeps-selected-route` (with an external `mpls-fib:label-binding` bus endpoint) and `vpp/vpp-fib-batching` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | One schema, one command registry, every interface | the door every change reads | "A backend that cannot apply a config exactly refuses it at verify. It never approximates" | agrees | `verifyFibVPPConfig` and `parseFibVPPConfig` enforce the exact YANG bounds (`batch-size` `1..65535`, `batch-interval-ms` `1..60000`) with `opererr` refusals at validate, commit, and start; valid values are honored live rather than ignored or approximated. |
| `ai/doors/system.md` | Shared machinery you use rather than rebuild | the door every change reads | "A long-lived worker on a channel, never one per event" | agrees | Route batching runs inside the existing `fibVPP.run` goroutine using a single buffered wakeup channel and reusable timer; zero per-event goroutines are spawned. |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | A committed table-id waits for the next writer | `internal/plugins/fib/vpp/doctor_table.go` | "The value is an atomic, outside the lifecycle lock. A restart holds that lock while it waits for VPP, and the event path holds it for a whole route batch, while an apply has one second." | agrees | `batch-size` and `batch-interval-ms` follow the exact same lock-free atomic pattern outside `fibMu`, and chunking each `processEvent` hold to at most `batch-size` entries further reduces lock contention. |
| `docs/architecture/fib/fib-vpp-route-ownership.md` | The sweep | `internal/plugins/fib/vpp/routesource.go` | "After 30 seconds (`labelSweepDelay`, fib-kernel's `sweepDelay`) the writer removes each listed route nobody re-announced." | agrees | `fibVPP.run` drains all queued coalesced entries before calling `sweepStaleRoutes()` at `labelSweepDelay`, so every replayed route is claimed before stale removal runs. |
| `docs/architecture/mpls/mpls-kernel.md` | Constraint: the push shares the FIB with other writers | `internal/plugins/fib/vpp/mplsentry.go` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` (owner decision of 2026-11-28), so `sysrib` is the single IP-table arbiter for both `fib-kernel` and `fib-vpp`" | agrees | AC-1 reads `PathMTU` from `(system-rib, best-change)` and AC-2 proves that BGP-LU in VPP stays untouched under LDP bindings and table-0 `OpPush`, preserving `sysrib` as the sole table-0 arbiter. |
| `docs/architecture/mpls/mpls-kernel.md` | Label entries on VPP | a page this spec modifies | "VPP has no per-route MTU, so neither a label entry's `PathMTU` on `(mpls-fib, entry)` nor a labeled ingress route's `BestChangeEntry.PathMTU` on `(system-rib, best-change)` (for example an RSVP-TE ingress LSP) is installed: both share one once-per-writer warning and one `doctor-fib-vpp-mpls-path-mtu` finding in `fib-vpp-label-entries` stating that labeled frames are bounded by the interface MTU alone." | agrees | Extends this behavior (and updates this paragraph in the same diff) so `(system-rib, best-change)` RSVP-TE ingress routes carrying `PathMTU` share the exact same once-per-writer warning and `doctor-fib-vpp-mpls-path-mtu` finding. |
| `docs/architecture/config/transaction-protocol.md` | Phase 3: Rollback (conditional) | `internal/plugins/fib/vpp/config_tx_test.go` | "A plugin whose whole config is one parsed value takes the transaction from `sdk.ConfigTx` rather than writing the four handlers." | agrees | `fib-vpp` continues to use `newFibVPPConfigTx` built on `sdk.ConfigTx`, extending `fibVPPConfig` with `batchSize` and `batchIntervalMs` so verify, apply, rollback, and block-deletion `{}` semantics all flow through the single transaction helper. |
| `standards/rfc/short/rfc3032.md` | Compliance Checklist | `internal/plugins/fib/vpp/rfc3032_mplsentry_test.go` | "[RFC3032-3.6-2] [MUST] - Any time the transmitting endpoint of the tunnel needs to send a packet into the tunnel, and that packet has the DF bit set, and it exceeds the tunnel MTU, the transmitting endpoint of the tunnel MUST send the ICMP Destination Unreachable message to the source" | agrees | VPP has no per-route MTU (already recorded as an explicit VPP gap on `RFC3032-3.6-2` in `rfc3032.md`); AC-1 ensures `fib-vpp` does not silently drop `BestChangeEntry.PathMTU` on ingress LSPs and instead surfaces the once-per-writer warning and `doctor-fib-vpp-mpls-path-mtu` finding naming the interface-MTU remedy. |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `test/parse` | "Replace `firewall domain-group` with an address group" | agrees | Unchanged; this spec does not touch firewall domain-groups or address groups. |
| `docs/architecture/address-group-owner.md` | Design decisions | anchored to `test/parse` | "Move the bounded change log for sourced address groups from `<config-dir>/firewall-domain-group.dns.jsonl` into managed `statestore`" | agrees | Unchanged; `fib-vpp` writes no raw disk files and does not touch address-group history. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Ze refuses to run VPP unmanaged." | agrees | This spec changes `fib-vpp` batching and path-MTU warnings only and introduces no unmanaged VPP supervision mode. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Ze knows how to manage and restart an external VPP: through a systemd unit, or by starting the binary directly" | agrees | Unchanged; this spec does not alter VPP supervision or restart mechanisms. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "After a failure, when the VPP process is alive, forwarding continued, and Ze reconnects and can read the state it configured, Ze continues from where it is" | agrees | Unchanged; live `batch-size`/`batch-interval-ms` reloads never restart VPP and `fibVPP` reconnect handling keeps its existing replay and stale-sweep contract. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "When VPP could have crashed or stopped forwarding, Ze reflects it in its own model and makes sure IGP and BGP peers are updated" | agrees | Unchanged; VPP crash detection and peer notification belong to `internal/component/vpp` and `spec-vpp-failure-lifecycle.md`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "One timer: the alive test and the loss declaration use the same time" | agrees | Unchanged; `batch-interval-ms` is a `fib-vpp` route-coalescing timer, not a VPP liveness timer. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "As soon as a loss is declared, Ze makes sure the process is terminal (kill through the retained pidfd, then wait for the exit proof), then restarts and reconfigures VPP." | agrees | Unchanged; this spec touches neither pidfd termination nor VPP restart orchestration. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Inside the single timer Ze reconnects to the same pidfd-proven process and a full readback of what it installed" | agrees | Unchanged; on writer retirement or reconnect, the batcher discards stale pending entries immediately and the new writer replays cleanly. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Blackholing during the restart is accepted. Routes are withdrawn (VPP-backed interfaces down in Ze's model, so IGP and BGP react) only when neither recovery form succeeds" | agrees | Unchanged; this spec does not alter route withdrawal timing on VPP failure. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "systemd configuration: Ze cannot be sure that an OS update will not change the unit's settings, so it detects the settings and adapts." | agrees | Unchanged; `fib-vpp` does not inspect or require systemd unit settings. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Two limits. The alive test and the loss declaration use the same time: a probe missed inside it is not a loss" | agrees | Unchanged; this spec does not modify VPP connection liveness or reconnect limits. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Form (1) adopts on the presence of data" | agrees | Unchanged; `fib-vpp` background replay and stale sweep are preserved with a drain barrier ahead of stale sweep. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "A recovery deadline and a crash-loop limit (N restarts inside a window) bound recovery." | agrees | Unchanged; VPP recovery deadlines and crash-loop limits live in `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "After a withdrawal Ze keeps retrying recovery with a growing backoff." | agrees | Unchanged; VPP crash-recovery backoff lives in `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "The VPP loss itself triggers no withdrawal: no VPP-backed interface goes down in Ze's model while Ze recovers." | agrees | Unchanged; `fib-vpp` does not take interfaces down or modify protocol timers. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "A process on VPP's API socket whose pidfd does not resolve to the configured systemd unit is reported, never refused or killed" | agrees | Unchanged; process witness verification belongs to `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Ze's own VPP build is always installed with Ze: no installation of Ze is without it." | agrees | Unchanged; VPP packaging and installation are out of scope for `fib-vpp` route batching. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Ze starts only its own VPP, the one installed with Ze." | agrees | Unchanged; VPP binary discovery belongs to `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Every Ze patch is ported to VPP version 26, and that one version is used everywhere." | agrees | Unchanged; `fib-vpp` uses the existing VPP v26.06 GoVPP bindings (`ip_route_add_del_v2`). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Every appliance image carries Ze's VPP, test images included, by one path and with no setting that leaves it out." | agrees | Unchanged; appliance image assembly is out of scope. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "nFPM stays the tool that assembles the package, the package follows Debian Policy, and the APT and DNF repository comes after the first release." | agrees | Unchanged; package assembly is out of scope. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "VPP is post-release. The first release ships the Linux kernel data plane and carries no VPP" | agrees | This spec lives under `plan/post-release/features/` and keeps VPP marked unsupported in the first release. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Ze starts VPP only in a way that it controls: it spawns the process itself, which the appliance needs, or it drives a systemd unit" | agrees | Unchanged; VPP startup ownership belongs to `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Who starts VPP and which VPP runs are two questions. Ze controls how VPP runs and starts" | agrees | Unchanged; VPP startup and version checks belong to `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "On a Linux server the `ze` program carries Ze's VPP and the hashes of its files, so one file is deployed." | agrees | Unchanged; embedded VPP extraction is out of scope. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Without Ze's own VPP, Ze refuses to run the VPP backend." | agrees | Unchanged; VPP binary checks belong to `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "A DEB, an RPM and every other package carry the same single `ze` program, with VPP inside it" | agrees | Unchanged; packaging is out of scope. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "Ze does not work with a VPP that is not its own: it reports it and does not use it." | agrees | Unchanged; VPP process validation belongs to `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "The time between two tries to start VPP doubles, up to a maximum that is not long." | agrees | Unchanged; VPP restart backoff belongs to `internal/component/vpp`. |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/fibvpp.go` | "After a withdrawal for repeated crashes, the VPP-backed interfaces come up in Ze's model only when VPP has stayed up for a wait." | agrees | Unchanged; VPP crash-recovery hold-down belongs to `internal/component/vpp`. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "The pipe wins: a command path names the subject and stops" | agrees | This spec adds no CLI subcommands and leaves `show fib vpp` unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "A pipe operation works on the answer of the command before it." | agrees | Unchanged; `show fib vpp` keeps its existing table answer shape and generic pipe handling. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Unchanged; out of scope for `fib-vpp` batching and path-MTU warnings. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "In `\| text` and `\| table` output, a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | Unchanged; `show fib vpp` returns a flat list of route entries. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Unchanged; this spec does not touch BGP show commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing and `commit`" | agrees | The `doctor-fib-vpp-mpls-path-mtu` fix directs the operator to declarative configuration (`set interface <type> <name> mtu <bytes>`), not an imperative mutation command. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Unchanged; this spec does not alter interface shell commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Each operational subject owns one rich, logically nested data tree." | agrees | Unchanged; `show fib vpp` keeps its single flat table subject with no split view subcommands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "`\| status` and `\| summary` are standard pipe commands across subjects." | agrees | Unchanged; this spec adds no path-baked status or summary subcommands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally." | agrees | Unchanged; `show fib vpp` relies on the standard renderer. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Unchanged; `show fib vpp` already returns a JSON array of row objects. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | Unchanged; this spec does not touch `show bgp` commands. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | Unchanged; this spec does not touch `show rib` or BGP route payload shapes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Every command that has `\| limit` keys declares one default selector" | agrees | Unchanged; `show fib vpp` declares no `\| limit` keys and no positional words. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "When the one word typed after a command names a view that command registers" | agrees | Unchanged; `show fib vpp` registers no custom views. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | Unchanged; `show fib vpp` grammar is unchanged. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Every command declares, for each of its `\| limit` keys, the type of the key's value" | agrees | Unchanged; no `\| limit` keys are added. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "On `show bgp` and `show bgp rib`, whose `\| limit family` key has the BGP address family as its type" | agrees | Unchanged; BGP address-family limits are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | Consistent with pre-release cleanup: `fib vpp enabled` stays deleted with no compatibility shim. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | Unchanged; no views or child commands are added. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "A configured object whose name is the word of a child command, below a command that selects that object by its default `\| limit` key" | agrees | Unchanged; `fib vpp` adds scalar numeric leaves only, no named list objects. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | Unchanged; `show bgp rib` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "`\| limit` is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Unchanged; no pipe behavior changes. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | Unchanged; `show bgp peer` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | Unchanged; `show bgp peer` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "`show bgp \| summary` answers the BGP summary as the summary command of the other NOSes does" | agrees | Unchanged; `show bgp \| summary` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "In `\| text` and `\| table`, the state cell of each peer of `show bgp \| summary` takes the Junos" | agrees | Unchanged; `show bgp \| summary` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "A transition row of `show bgp peer \| history` names the configured peer in `name`, not `peer`" | agrees | Unchanged; `show bgp peer \| history` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected" | agrees | All `fib vpp` YANG leaves (`batch-size`, `batch-interval-ms`) and `show fib vpp` JSON keys are lowercase kebab-case. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "On `show bgp peer`, the default key is `name`." | agrees | Unchanged; `show bgp peer` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "we also want to be able to filter per the destination ip (ip)" | agrees | Unchanged; `show bgp peer` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "On `show bgp peer`, `\| limit asn 65001` selects peers in remote AS 65001." | agrees | Unchanged; `show bgp peer` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "On `show bgp peer`, `name` selects a configured name only." | agrees | Unchanged; `show bgp peer` is untouched. |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/fib/vpp/cmd_show.go` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | Unchanged; `request commit announce` is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | `fib vpp` is a VPP-dataplane block; `fib kernel` beside `fib vpp` remains accepted and `fib kernel` alone under `interface backend vpp` remains refused. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | `verifyFibVPPConfig` and `parseFibVPPSections` share one parser so `ze config validate`, commit, reload, and start apply the exact same `batch-size` and `batch-interval-ms` validation verdict. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Unchanged; this spec does not touch firewall verifiers or `ze:backend` annotations. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | `fib-vpp` continues to register `DataPlane: "vpp"`. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Unchanged; BGP export policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Unchanged; BGP export policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Unchanged; BGP export policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | Unchanged; BGP export policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | Unchanged; BGP export policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Unchanged; BGP export policy is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions`" | agrees | Unchanged; filter insertion and `\| implied` are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Unchanged; `fib-vpp` uses the existing config transaction and keeps Ze running even when VPP is unreachable. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration" | agrees | Unchanged; data-plane mismatch handling at start is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB" | agrees | Unchanged; `fib-vpp` startup failure semantics are unchanged. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Unchanged; plugin mandatory registration is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Unchanged; superseded by the 2026-12-14 row below and untouched here. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above." | agrees | `fib-vpp` keeps its existing plugin lifecycle and failure handling without introducing new declarations. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Unchanged; BGP reactor locking is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "The two reactor commands that write to a peer's session under the reactor lock `r.mu` (`sendRouteRefreshContext`, `SoftClearPeer`)" | agrees | Unchanged; BGP reactor commands are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Unchanged; BGP peer startup is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Unchanged; BGP neighbor retry is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Unchanged; firewall schema is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model rather than bypassing system-RIB arbitration on `(mpls-fib, entry)`" | agrees | AC-1 completes the `fib-vpp` warning path for `BestChangeEntry.PathMTU` arriving through `locrib`/`sysrib`, and AC-2 proves that BGP-LU in VPP is never clobbered by LDP label bindings or table-0 `OpPush`. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Unchanged; authorization profiles are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "A BGP prefix-list entry may name an address group (`policy address-group`)" | agrees | Unchanged; BGP prefix-lists are untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that another neighbor of the same AS already uses" | agrees | Unchanged; BGP router-id handling is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Unchanged; policy-route rescue is untouched. |
| `docs/architecture/core-design.md` | Design decisions | anchored to `internal/plugins/fib/vpp` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Unchanged; startup rescue handling is untouched. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Configuration leaves (`fib/vpp`):** operator config (`ze config validate`, editor/API/SSH/web commit, SIGHUP reload, daemon start) enters YANG parsing (`ze-fib-vpp-conf.yang`), `verifyFibVPPConfig` (in-process validation), and `newFibVPPConfigTx` (Stage 2 configure, `config-verify`, `config-apply`, `config-rollback`) as JSON section `{"fib":{"vpp":{"table-id":...,"batch-size":...,"batch-interval-ms":...}}}` (or `{}` on block deletion).
- **Route best-change events (`(system-rib, best-change)`):** typed `*sysribevents.BestChangeBatch` emitted by `sysrib` (carrying `Action`, `Prefix`, `NextHop`, `Interface`, `Labels`, `PathMTU`, `RouteType`, `Metric`, `TableID`, `NextHopTableID`, `SRv6SID`, `ECMPPaths`) enters `subscribeFibVPP` (`internal/plugins/fib/vpp/register.go`).
- **MPLS label entries (`(mpls-fib, entry)`):** typed `*mplsfib.EntryBatch` with synchronous `Acknowledge` callback enters `subscribeFibVPPLabels` -> `handleMPLSEntry` directly, bypassing the IP route batcher.

### Transformation Path
1. **Config parse & live publication:** `parseFibVPPSections` -> `parseFibVPPConfig` parses `table-id`, `batch-size` (`1..65535`, default `256`), and `batch-interval-ms` (`1..60000`, default `10`), rejecting invalid values via `opererr`. On `OnConfigApply` / `OnConfigRollback`, `runFibVPPWithOpener` stores `tableID` atomically and packs `(batchSize, batchIntervalMs)` atomically outside `fibMu`, then sends a non-blocking signal on the active batcher's wakeup channel (stored via an atomic pointer) so live changes take effect immediately without acquiring `fibMu` or restarting VPP.
2. **Event enqueue & coalescing (`batcher.go`):** `subscribeFibVPP` resolves `*current` under `fibMu` and calls `f.enqueueEvent(batch)`.
   - When no batcher loop is active (`f.batcher == nil`, e.g., direct unit tests) or when `batchSize == 1` and the batcher queue is empty, `enqueueEvent` dispatches synchronously via `f.processEvent` (chunking into 1-entry batches when `batchSize == 1` so `f.mu` releases between entries).
   - Otherwise, `enqueueEvent` acquires `batcher.mu` (never `f.mu`, never blocking on VPP I/O), appends or coalesces each entry in `batch.Changes` into the batcher's ordered queue, and wakes `fibVPP.run` non-blockingly.
   - Coalescing key is `routeTableKey{prefix: change.Prefix.Masked(), table: change.TableID}` for entries with a valid prefix and nonzero `TableID` (entries with invalid prefix or `TableID == 0` append without merging so refusal/skip logging and `doctor-fib-vpp-route-refused` are never lost). When a key already sits in the queue, its slot is updated in place (preserving first-seen slot order so covering routes stay ahead of dependent routes):
     - `VerbInstall` + `VerbReplace` -> `VerbInstall` with the newer entry's fields.
     - `VerbInstall` + `VerbRemove` -> `VerbRemove` with the newer entry's fields.
     - `VerbReplace` + `VerbInstall` or `VerbReplace` -> newer verb and newer entry's fields.
     - `VerbRemove` + `VerbInstall` or `VerbReplace` -> newer verb and newer entry's fields.
     - `VerbSkip` -> never overwrites an existing queued mutation; if queued alone, retained so `errActionUnknown` warning fires.
3. **Timer, bounded-chunk dispatch, and barriers (`fibVPP.run`):**
   - When the queue transitions empty -> non-empty, `fibVPP.run` arms a single reusable `time.Timer` for `batchIntervalMs` milliseconds; subsequent enqueues while non-empty do NOT reset the timer (preventing trickle starvation).
   - Whenever `len(queue) >= batchSize`, or the batch timer fires, or a live config reload wakeup observes `len(queue) >= newBatchSize` or elapsed age `>= newBatchIntervalMs`, `fibVPP.run` pops at most `batchSize` entries in FIFO order from `batcher` and calls `f.processEvent(&incomingBatch{Changes: chunk})`. `f.mu` is acquired and released per chunk so `show fib vpp`, `handleMPLSEntry`, doctor checks, and reconnects can interleave cleanly.
   - When `labelSweepDelay` fires, `fibVPP.run` first drains all pending coalesced entries in chunks of `batchSize` until empty, and only then calls `sweepStaleRoutes()`, `sweepStaleLabels()`, and `finishReplayWindow()`.
   - When `ctx.Done()` fires or `f.retired` is set, `fibVPP.run` stops the batch timer and discards all pending entries immediately before optional `flushRoutes()`.
4. **Chunk execution & AC-1 PathMTU warning (`fibVPP.processEvent` / `applyChange` / `vppChangeOf`):**
   - `vppChangeOf` maps `routeTable` -> VPP `TableID` and clears `Labels`, `SRv6SID`, AND `PathMTU = 0` when `c.RouteType.Discards()`.
   - `applyChange` programs SRv6, single-path MPLS push, or rich/plain IP route via GoVPP `api.Channel`.
   - On `err == nil` and `c.Action.Verb() == VerbInstall || VerbReplace` with `c.PathMTU > 0`, `processEvent` calls `f.warnPathMTULocked(c.PathMTU, 0, c.Prefix)`, setting `f.pathMTUWarned = true` once per writer, logging one `Warn` line tagged `code=doctor-fib-vpp-mpls-path-mtu`, and surfacing one `doctor-fib-vpp-mpls-path-mtu` warning in `fib-vpp-label-entries`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config Engine ↔ `fib-vpp` plugin | `fib/vpp` YANG JSON section over `sdk.ConfigTx` (`OnConfigure`, `OnConfigVerify`, `OnConfigApply`, `OnConfigRollback`) and `InProcessConfigVerifier` (`verifyFibVPPConfig`) | No |
| `sysrib` ↔ `fib-vpp` plugin | Typed EventBus `(system-rib, best-change)` carrying `*sysribevents.BestChangeBatch` (including `PathMTU` and `Labels`) | No |
| Label sources (LDP, RSVP-TE, OSPF-SR, BGP-EPE) ↔ `fib-vpp` plugin | Synchronous EventBus `(mpls-fib, entry)` carrying `*mplsfib.EntryBatch` with `Acknowledge` (bypasses IP batcher) | No |
| `fib-vpp` plugin ↔ VPP daemon | GoVPP Unix-socket binary API (`api.Channel`, 1-in-flight `ip_route_add_del_v2`, `mpls_route_add_del`, `sr_policy_add`, `sr_steer_policy`) | No |
| `ze show doctor` ↔ `fib-vpp` plugin | Runtime doctor callback `OnDoctorCheck` for `fib-vpp-label-entries` (`doctor-fib-vpp-mpls-path-mtu`) | No |

### Changed-Wire Census

No network protocol wire format, GoVPP binary API message, or EventBus event wire format changes in this spec: `(system-rib, best-change)` already carries `path-mtu` (`BestChangeEntry.PathMTU`, added by `spec-fib-kernel-label-ownership`), `(mpls-fib, entry)` and `(mpls-fib, label-binding)` are unchanged, and VPP `ip_route_add_del_v2` is unchanged. The only configuration payload surface whose accepted schema changes is the `fib/vpp` YANG config section JSON (`batch-size` and `batch-interval-ms` moving from refused-at-verify to accepted with bounds `1..65535` and `1..60000`).

**Search evidence:** Searched `internal/`, `test/`, `docs/`, `features/`, and `website/` with `rg -n 'batch-size|batch-interval-ms|batchSize|batchInterval'` and checked all `fib/vpp` config consumers (`configRoot = "fib/vpp"`). Positive control: found `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang`, `internal/plugins/fib/vpp/fibvpp.go`, `internal/plugins/fib/vpp/register_test.go`, `test/parse/fib-vpp-config-valid.ci`, and `docs/guide/vpp.md`. No shell, Python, or external non-Go carrier writes or reads `fib/vpp/batch-size` or `fib/vpp/batch-interval-ms`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `fib/vpp` config section JSON (`{"fib":{"vpp":{...}}}`) | writer | `internal/component/config/plugin_verify.go` `BuildReloadSections` and `ExtractConfigSubtree`; YANG schema `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` (compiled in `compiled.go`) | Read `ze-fib-vpp-conf.yang` and `config_tx_test.go` `reloadSections`; engine lowers YANG tree leaf values as JSON strings | Change YANG constraints (`range "1..65535"`, `range "1..60000"`, `units milliseconds`) and regenerate `compiled.go`; JSON key names `batch-size` and `batch-interval-ms` stay unchanged |
| `fib/vpp` config section JSON (`{"fib":{"vpp":{...}}}`) | reader | `internal/plugins/fib/vpp/fibvpp.go` `parseFibVPPSections`, `parseFibVPPConfigSection`, `parseFibVPPConfig`, `verifyFibVPPConfig` | Read `fibvpp.go`: currently refuses `batch-size` and `batch-interval-ms` as unimplemented | Change: parse both keys from JSON strings or numbers, enforce `1..65535` and `1..60000`, default to `256` and `10` when absent or `{}` |
| `(system-rib, best-change)` JSON / typed `*BestChangeBatch` | writer | `internal/component/sysrib/fibimport.go` `fibChange`; `internal/component/sysrib/events/events.go` `BestChangeEntry.PathMTU` (`json:"path-mtu,omitempty"`) | Read `events.go`: `PathMTU uint32` already emitted by `sysrib` | Preserve unchanged: no wire change; `fib-vpp` now reads existing `PathMTU` |
| `(system-rib, best-change)` JSON / typed `*BestChangeBatch` | reader | `internal/plugins/fib/vpp/fibvpp.go` `processEvent`, `tables.go` `vppChangeOf`; `internal/plugins/fib/kernel/fibkernel.go` (unchanged); `internal/plugins/fib/dummy/` (unchanged) | Read `fibvpp.go` and `tables.go`: `fib-vpp` already decodes `BestChangeBatch` | Preserve wire unchanged; `fib-vpp` adds batching/coalescing on ingest and reads `c.PathMTU` on successful install/replace |

### Integration Points
- `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` + `compiled.go` - YANG schema registration (`fibvppyang.ZeFibVPPConf`) regenerated via `./le yang compile`.
- `internal/plugins/fib/vpp/register.go` (`runFibVPPWithOpener`, `subscribeFibVPP`, `newFibVPPConfigTx`) - atomic live reload of `(batchSize, batchIntervalMs)` outside `fibMu`, non-blocking batcher wakeup, and `enqueueEvent` wiring.
- `internal/plugins/fib/vpp/fibvpp.go` (`fibVPP`, `fibVPP.run`, `processEvent`, `applyChange`, `parseFibVPPConfig`, `parseFibVPPSections`) - batcher ownership on `fibVPP`, flush barriers before sweep and discard on retire, and `warnPathMTULocked` call on `BestChangeEntry.PathMTU > 0`.
- `internal/plugins/fib/vpp/mplsentry.go` (`warnPathMTULocked`) and `doctor_label.go` (`pathMTUCodeMeta`, `labelDoctorFindings`) - shared once-per-writer path-MTU warning and `fib-vpp-label-entries` doctor reporting.
- `internal/plugins/fib/vpp/tables.go` (`vppChangeOf`) - clears `c.PathMTU = 0` on discard routes.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config enters through YANG -> `verifyFibVPPConfig` / `sdk.ConfigTx` -> atomic settings -> `fibVPP.run` batcher -> `processEvent` -> GoVPP backend. Label pushes still enter exclusively through `locrib` -> `sysrib` -> `(system-rib, best-change)`; `(mpls-fib, entry)` stays synchronous on `handleMPLSEntry`. |
| No unintended coupling (components stay isolated) | Yes | All production changes live inside `internal/plugins/fib/vpp/` (behind `ze_vpp`); zero imports added to `internal/component/config`, `internal/component/sysrib`, or `internal/component/vpp`. |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `sdk.ConfigTx`, `fibVPP.run`, `fibVPP.processEvent`, and `warnPathMTULocked` rather than adding a second config handler, worker goroutine, or doctor code. |
| Zero-copy preserved where applicable (refs, not copies) | Yes | `BestChangeBatch` entries are value-copied per queued prefix only when coalescing is active (bounded by distinct dirty prefixes); `vppChangeOf` already copies per change so sibling subscribers on the EventBus are never mutated. |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `fib-vpp` already registers its YANG schema, `InProcessConfigVerifier`, commands, and doctor checks from `internal/plugins/fib/vpp/register.go` `init()`; no core/shared package is edited. |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/` for `batch-size`, `batch-interval-ms`, and `fib-vpp`: completion, config parsing, and CLI help all derive automatically from `ze-fib-vpp-conf.yang` (`fibvppyang.ZeFibVPPConf`), and `verifyFibVPPConfig` is discovered via `registry.Registration.InProcessConfigVerifier`. No central switch, seed map, or completion table is edited. |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `fib { vpp { enabled } }` is already deleted in `main` and no caller depends on it | `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` (rev `2026-12-21`), `TestFibVPPConfigHoldsNoEnabledSwitch`, `test/parse/fib-vpp-config-valid.ci` | Re-introducing or leaving references to `enabled` would break config validation | `TestFibVPPConfigHoldsNoEnabledSwitch` and `test/parse/fib-vpp-config-valid.ci` (`stdin=switch`) pass | confirmed |
| A-2 | `BestChangeEntry.PathMTU` is already populated by `sysrib` for RSVP-TE ingress LSPs and `mplsfib.ValidateEntry` already refuses table-0 `OpPush` | `internal/component/sysrib/events/events.go`, `internal/plugins/fib/vpp/mplsentry_table0_test.go`, `docs/architecture/mpls/mpls-kernel.md` | AC-1 would never fire on live RSVP-TE ingress routes or AC-2 could be clobbered by table-0 `OpPush` | `TestFibVPPRefusesTableZeroPush`, `TestFibVPPBestChangePathMTUWarnsOnce`, `TestFibVPPKeepsSelectedRouteUnderLabelSources`, `test/vpp/vpp-mpls-push-keeps-selected-route.ci` pass | confirmed |
| A-3 | `sysrib` emits covering routes ahead of dependent routes within a batch, and in-place slot update in the batcher preserves that relative order | `docs/architecture/rib/unified-locrib.md` ("The system RIB resolves, orders and publishes per table") | Re-ordering a dependent route ahead of its cover could fail or mis-resolve in VPP | `TestFibVPPBatcherCoalescesPreservingOrder` passes under `-race` on macOS and Linux | confirmed |
| A-4 | An external bus endpoint in a `.ci` fixture declaring `Sends: ["mpls-fib:label-binding"]` can deliver `LabelBindingAdd` through the daemon bus to `sysrib` on both Linux and macOS | `internal/core/mplsfib/register.go` (`mpls-fib:label-binding` registered in `ValidEvents`) and `internal/component/sysrib/ldp_binding.go` (`handleMPLSFIBEvent`) | `vpp-mpls-push-keeps-selected-route.ci` would fail to reach `sysrib` and the positive-control static prefix `10.31.0.0/24` would never get label `201` | Bus delivery works on Linux (`vpp-mpls-push-keeps-selected-route.ci` 15/15 PASS under load on `claude`), but VPP socket peer ownership requires Linux `SO_PEERPIDFD`/`pidfs` so both new `test/vpp/*.ci` files require `option=needs-linux` (not portable to macOS) | broken |
| A-5 | Storing `(batchSize, batchIntervalMs)` atomically outside `fibMu` and waking the batcher through an atomic pointer to a buffered-1 channel never races writer retirement or blocks `OnConfigApply` | `internal/plugins/fib/vpp/register.go` `runFibVPPWithOpener`, `table_pending_test.go` `TestFibVPPCommitDoesNotWaitForVPP` | Data race under `-race` or commit timeout during VPP reconnect | `TestFibVPPBatchConfigLiveReload` and `TestFibVPPCommitDoesNotWaitForVPP` pass under `-race` on macOS and Linux | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Pending coalesced routes still sitting in the batcher when `labelSweepDelay` fires get deleted as stale by `sweepStaleRoutes()` | `TestFibVPPBatcherDrainsBeforeStaleSweep` fails or VPP stub logs delete of a replayed route | `fibVPP.run` drains all queued batcher entries in chunks of `batchSize` BEFORE calling `sweepStaleRoutes()`, `sweepStaleLabels()`, and `finishReplayWindow()`. |
| R-2 | Trickle starvation: continuous single-route updates arrive faster than `batch-interval-ms`, resetting the timer forever so routes never flush | `TestFibVPPBatcherTimerDoesNotResetOnTrickle` hangs or exceeds `batch-interval-ms` | Arm the timer once on empty -> non-empty transition; subsequent enqueues while non-empty NEVER reset the timer. |
| R-3 | Live reload reducing `batch-size` (e.g., `256 -> 1`) while entries sit queued could invert ordering if a new event ran synchronously ahead of queued entries | Out-of-order writes in `TestFibVPPBatchConfigLiveReload` | `enqueueEvent` dispatches synchronously only when `f.batcher == nil` OR when `batchSize == 1` AND the batcher queue is empty (checked under `batcher.mu`); otherwise it enqueues behind pending entries and wakes `f.run`, which immediately drains them in chunks of 1. |
| R-4 | Retiring a writer or closing VPP leaves queued entries dispatched to a closed/replaced channel | Errors or stale writes on a retired backend in unit tests under `-race` | On `ctx.Done()` or `f.retired`, `fibVPP.run` stops the timer and clears the queue immediately; `processEvent` already re-checks `f.retired` under `f.mu`. |
| R-5 | Existing tests (`test/parse/fib-vpp-config-valid.ci`, `TestFibVPPValidationRefusesWhatStartRefuses`) assert that `batch-size` and `batch-interval-ms` are refused as unimplemented; editing them without `ze-test-judge` approval violates `ai/rules/testing.md` | Commit/edit hook refuses test weakening | Obtain independent `ze-test-judge` approval (`./le test weakened approve`) before modifying those assertions, replacing the "not implemented" checks with valid-bounds acceptance plus out-of-range (`0`, `60001`) refusal checks. |
| R-6 | Coalescing `VerbInstall` followed by `VerbRemove` for a prefix already installed in VPP from an earlier flushed chunk: dropping both entries would leave the old route stranded in VPP | Stale route left in `f.installed` / VPP after install -> flush -> install+withdraw coalesced | Never drop `VerbInstall + VerbRemove` to a no-op: coalesce to `VerbRemove` so VPP and `f.installed` cleanly remove any existing route (and VPP deleting an absent route is already a safe no-op per `fib-vpp-route-ownership.md`). |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | VPP FIB route programming could delay or drop route updates, sweep replayed routes prematurely, starve `show fib vpp`/`handleMPLSEntry`, reject valid `fib vpp` configs, or silently drop RSVP-TE ingress `PathMTU` warnings. Kernel dataplane (`fib-kernel`), BGP, and all first-release features are completely unaffected (`ze_vpp` post-release scope). |
| How is it reverted? | Single commit revert restores the previous refusal behavior and YANG schema; no persistent on-disk `zefs` format or wire protocol changes. |
| Who else touches this path? | `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md`, `plan/post-release/features/spec-finish-vpp-stub.md`, and `plan/post-release/features/spec-rsvpte-vpp-dataplane.md` touch `internal/plugins/fib/vpp/` and `test/vpp/` (none currently in conflict). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `ze config validate -` with `fib { vpp { batch-size ...; batch-interval-ms ...; } }` | → | `ze-fib-vpp-conf.yang` + `verifyFibVPPConfig` -> `parseFibVPPSections` -> `parseFibVPPConfig` | `test/parse/fib-vpp-config-valid.ci` and `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` |
| `ze start` with `fib { vpp { batch-size ...; batch-interval-ms ...; } }` and BGP routes against VPP stub | → | `runFibVPPWithOpener` -> `subscribeFibVPP` -> `fibVPP.enqueueEvent` -> `fibVPP.run` batcher -> `fibVPP.processEvent` -> `ip_route_add_del_v2` | `test/vpp/vpp-fib-batching.ci` |
| Live config reload (`config-verify` + `config-apply` + `config-rollback`) changing `batch-size` and `batch-interval-ms` | → | `newFibVPPConfigTx` -> atomic batch-setting store + non-blocking batcher wakeup -> `fibVPP.run` | `TestFibVPPBatchConfigLiveReload` |
| `(system-rib, best-change)` entry carrying `PathMTU > 0` (RSVP-TE ingress LSP) | → | `fibVPP.processEvent` -> `vppChangeOf` -> `applyChange` -> `warnPathMTULocked` -> `labelDoctorFindings` (`doctor-fib-vpp-mpls-path-mtu`) | `TestFibVPPBestChangePathMTUWarnsOnce` |
| BGP-LU (`10.30.0.0/24` label `100`) + static (`10.31.0.0/24`) + `ldp` + `(mpls-fib, label-binding)` (`10.30.0.0/24 -> 200`, `10.31.0.0/24 -> 201`) in daemon against VPP stub | → | `sysrib` (`handleMPLSFIBEvent`, `decorateLDPPath`) -> `(system-rib, best-change)` -> `fib-vpp` -> VPP stub JSONL | `test/vpp/vpp-mpls-push-keeps-selected-route.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | RSVP-TE signals a table-0 ingress LSP with `PathMTU = 1400` and label `200` for a prefix also learned via OSPF (`110`), with `interface { backend vpp; }`, so `fib-vpp` receives the winning `rsvp-te` route as a `(system-rib, best-change)` entry carrying `Labels: [200]` and `PathMTU: 1400`; a second ingress LSP then arrives with `PathMTU = 1300`, a discard route arrives with `PathMTU = 1200`, and an ordinary route arrives with `PathMTU = 0` | `fib-vpp` installs the first prefix in VPP as a labeled route with label `200`, installs the second labeled route, clears `PathMTU` on the discard route in `vppChangeOf`, and raises `doctor-fib-vpp-mpls-path-mtu` exactly once for the writer (shared with `(mpls-fib, entry)`): one warning log line and one `fib-vpp-label-entries` finding in `ze show doctor` whose message covers both label entries and ingress routes with fix `set interface <type> <name> mtu <bytes>`. A writer receiving only `PathMTU = 0` or discard entries raises zero findings. Moved from `spec-fib-kernel-label-ownership` AC-7 (its `fib-vpp` half) on 2026-11-28 | VPP itself still receives no per-route MTU field because VPP has no per-route MTU API (`RFC3032-3.6-2` documented VPP gap); only one warning per writer lifetime is emitted rather than one per route to avoid log/doctor flood on large LSP tables. |
| AC-2 | BGP labeled-unicast (`10.30.0.0/24`, label `100`, next-hop `10.0.0.1`) and `static` (`10.31.0.0/24`, next-hop `10.0.0.1`) are programmed into VPP by `fib-vpp`, then an LDP binding arrives on `(mpls-fib, label-binding)` advertising `10.30.0.0/24 -> 200` and `10.31.0.0/24 -> 201` via `10.0.0.1` (and in the unit test, a table-0 `OpPush` also arrives on `(mpls-fib, entry)` for both prefixes) | The VPP stub receives the positive-control update programming `10.31.0.0/24` with label `[201]`, proving the binding path is live, while `10.30.0.0/24` appears in the VPP stub log with `is_add=true` and `labels=[100]` once, with zero calls carrying label `200` and zero deletes for `10.30.0.0/24`; in the unit test, `fib-vpp`'s `installed` and `mplsInstalled` records keep the original winners and table-0 `OpPush` returns an error naming `sysrib`. Moved from `spec-fib-kernel-label-ownership` AC-1 (its VPP clause) on 2026-11-28 | LDP's own egress pop routes in MPLS table 0 (`mpls_route_add_del`) remain programmed because LDP still runs beside BGP-LU and owns its local label table; only table-0 IP route pushes are arbitrated by `sysrib`. |
| AC-3 | `ze config validate -` and `parseFibVPPSections` receive `fib { vpp { batch-size <N>; batch-interval-ms <M>; } }` across valid values (`1`, `256`, `65535` for `batch-size`; `1`, `10`, `60000` for `batch-interval-ms`), omitted leaves, deleted `fib { vpp }` block (`{}`), out-of-range values (`0`, `65536` for `batch-size`; `0`, `60001` for `batch-interval-ms`), and `enabled false` | Valid values pass `ze config validate`, commit verify, and `parseFibVPPSections` with parsed values matching input; omitted leaves or deleted `fib { vpp }` resolve to defaults `batchSize = 256` and `batchIntervalMs = 10`; out-of-range values fail at both YANG validation and `parseFibVPPConfig` with an `opererr` naming the leaf, allowed range, and fix command; `enabled` continues to fail as an unknown field (`TestFibVPPConfigHoldsNoEnabledSwitch`) | No permitted survivors: every invalid value and `enabled` is rejected at validate, commit, and start with one consistent verdict. |
| AC-4 | With `fib { vpp { batch-size 4; batch-interval-ms 50; } }` on a running `fibVPP` writer (`fibVPP.run` active), consecutive `(system-rib, best-change)` emissions deliver: (a) a covering prefix `10.0.0.0/24` followed by a dependent prefix `10.1.0.0/24`, then an update to `10.0.0.0/24` before the batch flushes; (b) a 10-prefix burst; and (c) single-prefix updates arriving every 10ms while `batch-interval-ms` is 50ms | (a) The two changes for `10.0.0.0/24` coalesce into one VPP write at slot 0 (ahead of `10.1.0.0/24` at slot 1) with `VerbInstall` preserved over `VerbReplace` and the newer next-hop applied; (b) the 10-prefix burst dispatches in bounded chunks of `4`, `4`, and `2` entries with `f.mu` released between chunks so concurrent `show fib vpp` and synchronous `handleMPLSEntry` succeed without waiting for the whole burst; (c) the single-prefix trickle flushes once the initial 50ms interval from the first enqueue elapses without resetting the timer on later enqueues. With `batch-size 1`, each change dispatches immediately without waiting for `batch-interval-ms` | Within a single chunk of up to `batch-size` entries, `f.mu` stays held while those entries execute sequentially over the 1-in-flight GoVPP `api.Channel`, because GoVPP serializes channel requests; coalescing merges only entries queued before a chunk is popped. |
| AC-5 | A live config reload (`config-verify` + `config-apply`, then `config-rollback`) changes `fib { vpp { batch-size; batch-interval-ms; } }` on a running `fib-vpp` plugin (including while a VPP reconnect holds `fibMu` and while routes sit queued in the batcher) | `OnConfigApply` and `OnConfigRollback` complete immediately without waiting on `fibMu` or restarting VPP, raise zero `doctor-fib-vpp-table-id-pending` findings, atomically publish the new `(batchSize, batchIntervalMs)`, and wake the running writer's batcher so queued entries immediately honor a reduced `batch-size` (including `1`) or shortened `batch-interval-ms` | Changing `table-id` in the same commit still waits for the next writer and raises `doctor-fib-vpp-table-id-pending` per `docs/architecture/fib/fib-vpp-route-ownership.md`; only `batch-size` and `batch-interval-ms` apply live. |
| AC-6 | A running `fibVPP` writer holds queued coalesced routes in its batcher when (a) `labelSweepDelay` expires, or (b) the writer is retired / `ctx` is cancelled | (a) `fibVPP.run` drains all queued entries to VPP BEFORE `sweepStaleRoutes()` runs so every queued replayed route is marked claimed and never deleted as stale; (b) on retirement or cancellation, `fibVPP.run` stops the batch timer and discards all queued unsent entries immediately without sending them to the closed backend | Routes already sent to VPP before cancellation remain subject to `flushOnStop` (false in production, true only when explicitly requested by tests), preserving VPP forwarding across Ze restarts. |
| AC-7 | Operator runs `ze start` with `fib { vpp { batch-size 2; batch-interval-ms 20; } }` and BGP routes against the VPP stub (`test/vpp/vpp-fib-batching.ci`) | `ze config validate` accepts the config, the daemon starts cleanly with `fib-vpp`, programs the announced BGP prefixes into the VPP stub (`ip_route_add_del_v2 is_add=true`), and `show fib vpp` lists every installed route cleanly with zero errors or warnings | Stub JSONL logs one `ip_route_add_del_v2` per distinct programmed prefix because VPP's binary API is one route per request; coalescing is additionally proven directly in unit tests where emission timing is deterministic. |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures `fib { vpp { batch-size 64; batch-interval-ms 25; } }`, runs `ze config validate`, and starts Ze against VPP with BGP routes | CLI/config -> YANG (`ze-fib-vpp-conf.yang`) -> `verifyFibVPPConfig` -> `newFibVPPConfigTx` -> `fibVPP.enqueueEvent` -> `fibVPP.run` batcher -> `processEvent` -> GoVPP `ip_route_add_del_v2` | `test/parse/fib-vpp-config-valid.ci`, `test/vpp/vpp-fib-batching.ci` |
| 2 | Edits `fib vpp batch-size` and `batch-interval-ms` live via config commit (or rolls back) while Ze is running against VPP | Config transaction (`config-verify`, `config-apply`, `config-rollback`) -> `newFibVPPConfigTx` -> atomic batch config + non-blocking batcher wakeup -> `fibVPP.run` | `TestFibVPPBatchConfigLiveReload` |
| 3 | Runs RSVP-TE ingress LSPs with a path MTU on `interface { backend vpp; }` and inspects `ze show doctor` | `rsvp-te` -> `locrib` -> `sysrib` `(system-rib, best-change)` with `PathMTU` -> `fib-vpp` `processEvent` -> `warnPathMTULocked` -> `fib-vpp-label-entries` (`doctor-fib-vpp-mpls-path-mtu`) | `TestFibVPPBestChangePathMTUWarnsOnce` |
| 4 | Runs BGP labeled-unicast beside `static` and `ldp` on `interface { backend vpp; }` while remote LDP label bindings arrive for both prefixes | BGP peer + `static` + `ldp` + `(mpls-fib, label-binding)` -> `sysrib` (`decorateLDPPath`) -> `(system-rib, best-change)` -> `fib-vpp` -> VPP stub (`10.30.0.0/24` keeps `[100]`, `10.31.0.0/24` gets `[201]`) | `test/vpp/vpp-mpls-push-keeps-selected-route.ci`, `TestFibVPPKeepsSelectedRouteUnderLabelSources` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestFibVPPConfigHoldsNoEnabledSwitch` (`internal/plugins/fib/vpp/register_test.go`, existing — preserve unchanged) | AC-3: `fib { vpp { enabled } }` remains rejected as an unknown key | |
| `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` (replaces `TestFibVPPValidationRefusesWhatStartRefuses` in `internal/plugins/fib/vpp/register_test.go` after independent `ze-test-judge` approval) | AC-3: `InProcessConfigVerifier` and `parseFibVPPSections` accept valid `batch-size` (`1`, `256`, `65535`) and `batch-interval-ms` (`1`, `10`, `60000`), default to `(256, 10)` when absent or `{}`, and refuse `0`, `65536`, `60001`, and non-numeric values with identical `opererr` messages naming the leaf and fix | |
| `TestFibVPPBatcherCoalescesPreservingOrder` (`internal/plugins/fib/vpp/batcher_test.go`) | AC-4: coalesces repeated `(routeTable, prefix)` entries across emissions in-place while preserving first-seen cover-before-dependent order; verifies all verb transitions (`Install+Replace->Install`, `Install+Remove->Remove`, `Remove+Install->Install`, `Replace+Replace->Replace`, `Skip` does not clobber real mutation); verifies same prefix in different route tables (`254` vs `1001`) do not collide | |
| `TestFibVPPBatcherBoundedChunkAndLockRelease` (`internal/plugins/fib/vpp/batcher_test.go`) | AC-4: a 10-entry burst with `batch-size 4` dispatches in chunks of `4`, `4`, `2` releasing `f.mu` between chunks so concurrent `show fib vpp` and synchronous `handleMPLSEntry` complete between chunks; `batch-size 1` dispatches immediately without waiting on `batch-interval-ms` | |
| `TestFibVPPBatcherTimerDoesNotResetOnTrickle` (`internal/plugins/fib/vpp/batcher_test.go`) | AC-4: single-entry emissions arriving faster than `batch-interval-ms` flush when the first entry's interval expires rather than starving indefinitely; timer disarms when queue empties | |
| `TestFibVPPBatcherDrainsBeforeStaleSweep` (`internal/plugins/fib/vpp/batcher_test.go`) | AC-6: queued replayed routes still waiting in the batcher when `labelSweepDelay` fires are drained and claimed before `sweepStaleRoutes()` executes, so zero replayed routes are deleted as stale | |
| `TestFibVPPBatcherDiscardsOnRetireOrCancel` (`internal/plugins/fib/vpp/batcher_test.go`) | AC-6: cancelling `ctx` or setting `f.retired` discards queued entries immediately without invoking backend add/del calls | |
| `TestFibVPPBatchConfigLiveReload` (`internal/plugins/fib/vpp/config_tx_test.go`) | AC-5: live `config-verify` + `config-apply` + `config-rollback` over `tableProbe` updates `batch-size` and `batch-interval-ms` atomically without opening a new writer, without raising `doctor-fib-vpp-table-id-pending`, without blocking during a stalled VPP reconnect, and immediately wakes the active batcher to flush queued entries when shrunk; removing `fib { vpp }` (`{}`) restores defaults `(256, 10)` | |
| `TestFibVPPBestChangePathMTUWarnsOnce` (`internal/plugins/fib/vpp/apply_test.go`) | AC-1: drives `processEvent` with two labeled single-path best-change installs carrying `PathMTU` `1400` and `1300`, a discard route carrying `PathMTU = 1200`, and an entry carrying `PathMTU = 0`; asserts MPLS backend received label `200`, `labelDoctorFindings` holds exactly one `doctor-fib-vpp-mpls-path-mtu` warning naming both label entries and ingress routes, and a fresh writer seeing only `PathMTU = 0` and discard entries raises zero findings | |
| `TestFibVPPKeepsSelectedRouteUnderLabelSources` (`internal/plugins/fib/vpp/apply_test.go`) | AC-2: after `processEvent` installs a BGP labeled-unicast route (`10.30.0.0/24`, label `100`) and a `static` route (`10.31.0.0/24`), a table-0 `OpPush` on `(mpls-fib, entry)` for each FEC returns an error naming `sysrib`, sends zero calls to mock IP/MPLS backends, and leaves `installed` and `mplsInstalled` unchanged | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `fib.vpp.batch-size` | `1..65535` | `1` and `65535` | `0` | `65536` |
| `fib.vpp.batch-interval-ms` | `1..60000` | `1` and `60000` | `0` | `60001` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fib-vpp-config-valid` (updated after independent `ze-test-judge` approval) | `test/parse/fib-vpp-config-valid.ci` | AC-3: `ze config validate -` accepts `table-id`, `batch-size` (`1`, `256`, `65535`), and `batch-interval-ms` (`1`, `10`, `60000`), refuses `enabled false` as unknown field, and refuses `batch-size 0`, `batch-interval-ms 0`, and `batch-interval-ms 60001` | |
| `vpp-mpls-push-keeps-selected-route` | `test/vpp/vpp-mpls-push-keeps-selected-route.ci` (driver `vpp/vpp-mpls-push-keeps-selected-route` + external bus endpoint helper in `internal/test/fixture/misc_fixture_vpp.go`) | AC-2 end-to-end (portable on Linux and macOS against VPP stub): boots `le test vpp stub`, `le test peer` (BGP-LU `10.30.0.0/24` label `100` next-hop `10.0.0.1`), `static` control prefix `10.31.0.0/24` next-hop `10.0.0.1`, real `ldp`, and an external bus endpoint declaring `Sends: ["mpls-fib:label-binding"]` emitting `LabelBindingAdd` for both `10.30.0.0/24 -> 200` and `10.31.0.0/24 -> 201`; fences on stub JSONL showing `10.30.0.0/24 labels=[100]` AND positive control `10.31.0.0/24 labels=[201]`, then asserts `10.30.0.0/24` appears once with `[100]` and zero label `200` or delete calls | |
| `vpp-fib-batching` | `test/vpp/vpp-fib-batching.ci` (driver `vpp/vpp-fib-batching` in `internal/test/fixture/misc_fixture_vpp.go`) | AC-7 end-to-end (portable on Linux and macOS against VPP stub): validates and boots Ze with `fib { vpp { batch-size 2; batch-interval-ms 20; } }` and BGP routes via `le test peer` against `le test vpp stub`, polls stub JSONL until all announced prefixes are programmed (`ip_route_add_del_v2 is_add=true`), and verifies zero errors | |

### Interop Tests (Scope: protocol)
N-A: Scope is `plugin`. No wire protocol encoding or peer-facing protocol behavior changes; GoVPP binary API calls (`ip_route_add_del_v2`) are identical to before and verified through the VPP stub and scripted `api.Channel` tests (`ai/rules/testing.md`).

## Subsystems changed
- `internal/plugins/fib/vpp` - YANG schema bounds/descriptions and regenerated `compiled.go`, `parseFibVPPConfig`/`parseFibVPPSections` parsing and range validation, atomic live-reload wiring in `register.go`, coalescing bounded-chunk route batcher in `batcher.go` driven by `fibVPP.run`, shared `warnPathMTULocked` on `(system-rib, best-change)` `PathMTU > 0`, `vppChangeOf` discard `PathMTU` clearing, `doctor_label.go` text update, and unit tests.
- `test/parse` - update `fib-vpp-config-valid.ci` (after independent `ze-test-judge` approval) to assert valid `batch-size`/`batch-interval-ms` acceptance and out-of-range refusal while preserving `enabled` refusal.
- `test/vpp` - add portable `.ci` functional tests `vpp-mpls-push-keeps-selected-route.ci` and `vpp-fib-batching.ci`.
- `docs/architecture/mpls` - update the "VPP has no per-route MTU" paragraph under `## Label entries on VPP` in `mpls-kernel.md` to cover `(system-rib, best-change)` RSVP-TE ingress routes as well.
- `docs/guide` - update the `fib.vpp.batch-size` and `fib.vpp.batch-interval-ms` rows in `docs/guide/vpp.md` to document the implemented batching, coalescing, range bounds, and live-reload behavior.

The two new `.ci` tests under `test/vpp` also add compiled fixture drivers in `internal/test/fixture` (`misc_fixture_vpp.go`, test code named in the TDD Test Plan above).

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` and regenerated `compiled.go` (`./le yang compile`) |
| YANG validation constraints | Yes | `batch-size`: `type uint16 { range "1..65535"; }`, `default 256`; `batch-interval-ms`: `type uint16 { range "1..60000"; }`, `default 10`, `units milliseconds;`; distinct `ze:help` and `description` checked by `./le doc yang-contract help-shape` |
| YANG custom validators | No | Native YANG `range` constraints plus `verifyFibVPPConfig` (`InProcessConfigVerifier`) cover exact bounds without needing a custom `ze:validate` callback |
| CLI commands/flags | No | No new CLI commands or flags; `show fib vpp` is unchanged |
| CLI grammar (keyword before value) | N-A | No CLI command grammar changes |
| Editor autocomplete | Yes | Automatic from `ze-fib-vpp-conf.yang` (`ze:help` updated for `batch-size` and `batch-interval-ms`) |
| Functional test for new RPC/API | Yes | `test/parse/fib-vpp-config-valid.ci`, `test/vpp/vpp-fib-batching.ci`, and `test/vpp/vpp-mpls-push-keeps-selected-route.ci` |
| Pipe completeness | N-A | No operational command output or handler changes |
| Env var registration | No | Both tunables are YANG leaves under `fib/vpp`, not environment-only variables (`ai/rules/config.md`) |
| Doctor check for runtime dependencies | No | No new host binary, socket, service, kernel module, or runtime dependency added |
| Doctor code per problem class | Yes | Reuses existing `doctor-fib-vpp-mpls-path-mtu` on runtime check `fib-vpp-label-entries` (`internal/plugins/fib/vpp/doctor_label.go`) for `BestChangeEntry.PathMTU > 0`; config range refusals are `opererr` errors at validate/commit/start |
| Prometheus counters/metrics | No | Existing `ze_fibvpp_routes_installed`, `ze_fibvpp_route_installs_total`, `ze_fibvpp_route_updates_total`, `ze_fibvpp_route_removals_total`, and `ze_fibvpp_reply_timeouts_total` (`internal/plugins/fib/vpp/stats.go`) remain accurate because every flushed route executes through `processEvent` |
| BGP family surface (new SAFI / capability / attribute) | N-A | No BGP address family, capability, or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/route-installation.md` keeps VPP marked post-release / unsupported in first release; no feature level or scope gap changes |
| 2 | Config syntax changed? | No | `docs/guide/configuration.md` and `docs/architecture/config/syntax.md` do not list `fib.vpp.batch-size` or `fib.vpp.batch-interval-ms` (verified via `rg`) |
| 3 | CLI command added/changed? | No | No CLI commands added or changed |
| 4 | API/RPC added/changed? | No | `docs/architecture/api/commands.md` unaffected |
| 5 | Plugin added/changed? | No | `docs/guide/plugins.md` does not list `fib-vpp` leaves |
| 6 | Has a user guide page? | Yes | `docs/guide/vpp.md` — update `fib.vpp.batch-size` and `fib.vpp.batch-interval-ms` table rows under `### Enabling FIB programming` to document ranges (`1..65535`, `1..60000`), defaults (`256`, `10`), coalescing/chunking behavior, and live reload |
| 7 | Wire format changed? | No | No wire format changes |
| 8 | Plugin SDK/protocol changed? | No | Uses existing `sdk.ConfigTx` and EventBus unchanged |
| 9 | RFC behavior implemented, changed, or newly proven? | No | `standards/rfc/short/rfc3032.md` already accurately records VPP's lack of per-route MTU; AC-1 adds a diagnostic warning only |
| 10 | Test infrastructure changed? | No | Reuses existing `.ci` runner and VPP stub harness |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Searched `docs/comparison.md` and `website/compare/` for `batch-size`, `batch-interval-ms`, `fib-vpp`, `fib vpp`: zero hits |
| 12 | Internal architecture changed? | Yes | `docs/architecture/mpls/mpls-kernel.md` — update "VPP has no per-route MTU" paragraph under `## Label entries on VPP` to include `(system-rib, best-change)` RSVP-TE ingress routes |
| 13 | Route metadata keys added/changed? | No | No route metadata keys added |
| 14 | Prometheus counters added/changed? | No | Existing `ze_fibvpp_*` metrics unchanged |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | `fib-vpp` registration, sends, commands, and doctor check names stay unchanged |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived via `./le spec citation anchors`: `docs/architecture/mpls/mpls-kernel.md` (updated here), `docs/guide/vpp.md` (updated here); `docs/architecture/fib/fib-vpp-route-ownership.md` (unaffected: table-id reload and stale sweep contracts hold), `docs/architecture/fib/fib-depth-4-srv6.md` (unaffected: SRv6 ownership/steering unchanged), `docs/research/vpp-deployment-reference.md` (unaffected: process/API reference), `docs/architecture/doctor-and-health-checks.md` (unaffected: code name `doctor-fib-vpp-mpls-path-mtu` unchanged), `docs/guide/mpls.md` (unaffected: already states VPP has no per-route MTU), `docs/architecture.md` and `features/route-installation.md` (unaffected: high-level references only) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/vpp.md` table rows for `fib.vpp.batch-size` and `fib.vpp.batch-interval-ms` updated to match YANG and parser |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `none: rg -n 'batch-size\|batch-interval-ms\|fib-vpp\|fib vpp' features/ returned only features/route-installation.md, which does not mention batching leaves or path-MTU warnings` | No change owed | N-A |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/vpp.md` | Table under `### Enabling FIB programming` currently says `fib.vpp.batch-size` and `fib.vpp.batch-interval-ms` are "Not implemented. Leave it unset: `ze config validate` and commit refuse a configuration that writes it." Must describe implemented ranges (`1..65535`, `1..60000`), defaults (`256`, `10`), coalescing/chunking, and live reload. | Phase 2 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -n 'batch-size\|batch-interval-ms\|fib-vpp\|fib vpp' website/use-cases/ website/faq/ website/labs/ website/guides/ returned only bgp-performance --batch-size flag and labs/vpp-dataplane/index.html overview` | No change owed | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -n 'batch-size\|batch-interval-ms\|fib-vpp\|fib vpp' docs/comparison.md website/compare/ returned zero matches` | No change owed | N-A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `vpp.md` (follows `docs/guide/vpp.md`; `../wiki` outside workspace sandbox was unreadable by `./le doc pages list` during design, so `/ze-close` will verify exact wiki filenames and leave updates to `/ze-doc-update`) | Mirrors `docs/guide/vpp.md` `fib.vpp.batch-size` and `fib.vpp.batch-interval-ms` rows | wiki sync |

## Design presentation

### What changes

`fib { vpp { enabled } }` is already deleted in `main` (2026-12-21), so presence of the `fib { vpp }` container (and `deactivate`/`activate`) stays the sole switch. This spec completes the remaining 2026-11-24 and 2026-11-28 VPP FIB work in `internal/plugins/fib/vpp/`:
1. Implements `fib { vpp { batch-size; batch-interval-ms; } }` with YANG range constraints (`1..65535` default `256`, and `1..60000` default `10` ms), live non-blocking config reload (no VPP restart, no doctor warning), and a single-worker coalescing and bounded-chunk batcher inside `fibVPP.run` that collapses repeated `(routeTable, prefix)` updates in first-seen order within `batch-interval-ms` and releases `f.mu` every `batch-size` routes so `show fib vpp`, synchronous `handleMPLSEntry`, and doctor checks never starve during large bursts.
2. Completes AC-1 (`BestChangeEntry.PathMTU` once-per-writer warning and `doctor-fib-vpp-mpls-path-mtu` finding for RSVP-TE ingress routes on VPP, clearing `PathMTU` on discards) and AC-2 (unit + portable VPP-stub `.ci` proof that BGP-LU in VPP stays untouched under LDP label bindings while an eligible static prefix is decorated).

### Before and after

1. **Configuring VPP FIB batching:**
   - Before: configuring `fib { vpp { batch-size 64; batch-interval-ms 25; } }` fails `ze config validate`, commit, and start with `fib vpp batch-size is not implemented` / `delete fib vpp batch-size`.
   - After: `ze config validate` and commit accept `batch-size` in `1..65535` (default `256`) and `batch-interval-ms` in `1..60000` (default `10`), apply changes live without restarting VPP, coalesce rapid updates per `(routeTable, prefix)` within the interval, and dispatch chunks of at most `batch-size` routes per lock hold. Out-of-range values such as `0` or `60001` are refused with an `opererr` naming the leaf, allowed range, and `set fib vpp ...` fix.
2. **Large burst / replay responsiveness under `fib-vpp`:**
   - Before: `processEvent` holds `f.mu` for the entire incoming batch while sending one-by-one GoVPP `ip_route_add_del_v2` requests, blocking `show fib vpp`, `handleMPLSEntry`, and runtime doctor checks until the full batch finishes, and repeated updates across back-to-back emissions each trigger separate VPP calls.
   - After: `fibVPP.run` coalesces repeated `(routeTable, prefix)` updates in first-seen order within `batch-interval-ms` and dispatches at most `batch-size` entries per `f.mu` hold, draining all pending entries before `sweepStaleRoutes()` runs.
3. **RSVP-TE ingress LSP carrying `PathMTU` on VPP (AC-1):**
   - Before: after `spec-fib-kernel-label-ownership` moved RSVP-TE ingress LSPs onto `(system-rib, best-change)`, `BestChangeEntry.PathMTU` is silently ignored by `fib-vpp` with no log warning and no `ze show doctor` finding.
   - After: `fib-vpp` installs the labeled route and raises `doctor-fib-vpp-mpls-path-mtu` once per writer (shared with `(mpls-fib, entry)`), telling the operator to set `set interface <type> <name> mtu <bytes>`.
4. **BGP-LU vs LDP on VPP (AC-2):**
   - Before: no VPP unit or `.ci` daemon test proves that BGP-LU routes in VPP survive remote LDP label bindings for the same prefix while eligible static routes receive their LDP labels.
   - After: `TestFibVPPKeepsSelectedRouteUnderLabelSources` and `test/vpp/vpp-mpls-push-keeps-selected-route.ci` prove both the preservation of BGP-LU (`10.30.0.0/24` label `100`) and the positive-control decoration of static (`10.31.0.0/24` label `201`) against the VPP stub.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Delete `batch-size` and `batch-interval-ms` from YANG instead of implementing them | Rejected by Thomas's explicit owner decision of 2026-11-24: keep both leaves and implement VPP FIB route batching in `internal/plugins/fib/vpp/`. |
| Spawn a separate batcher goroutine beside `fibVPP.run` (or per-event timer goroutines) | Violates `ai/rules/goroutine-lifecycle.md` and `ai/doors/system.md` ("long-lived worker on a channel, never one per event"); `fibVPP.run` already exists per writer and cleanly coordinates flush-before-sweep and discard-on-retire barriers in one `select` loop. |
| Put `(mpls-fib, entry)` batches through the IP route batcher | Violates `docs/architecture/mpls/mpls-kernel.md`: `mplsfib.Apply` requires synchronous acknowledgement before a label source advertises its label to peers. |
| Restart the VPP writer (or raise `doctor-fib-vpp-table-id-pending`) when `batch-size` or `batch-interval-ms` changes | Unnecessary disruption: unlike `table-id` (which changes which VPP FIB table owns all routes), batching thresholds are purely scheduling parameters that can update atomically and take effect immediately on the running writer. |
| Require a live Linux LDP peer over veth/netns for `vpp-mpls-push-keeps-selected-route.ci` | Would make the VPP stub test Linux-only and heavy; an external bus endpoint declaring `Sends: ["mpls-fib:label-binding"]` paired with real `ldp`, `static`, and `le test peer` (BGP-LU) exercises the real daemon bus -> `sysrib` -> `fib-vpp` -> VPP stub path portably on both Linux and macOS, with `10.31.0.0/24 -> 201` as a positive control. |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Disposition of `fib { vpp { enabled } }` and `fib { vpp { batch-size; batch-interval-ms; } }` | (a) Delete `enabled` and implement `batch-size` + `batch-interval-ms` in `internal/plugins/fib/vpp/`; (b) refuse or delete all three leaves | Decided by Thomas on 2026-11-24: (a) delete `enabled` (already landed 2026-12-21) and implement `batch-size` and `batch-interval-ms`. No open choices remain. |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- update `ze-fib-vpp-conf.yang` (`batch-size` `range "1..65535"` default `256`, `batch-interval-ms` `range "1..60000"` default `10` `units milliseconds`, updated `description` and `ze:help`), regenerate `compiled.go` (`./le yang compile`), extend `fibVPPConfig` with `batchSize`/`batchIntervalMs` and `defaultFibVPPConfig()`, wire atomic batch-config storage and batcher hook into `runFibVPPWithOpener` and `subscribeFibVPP`, and write failing wiring tests (`TestFibVPPBestChangePathMTUWarnsOnce`, `TestFibVPPBatchConfigLiveReload`, `TestFibVPPBatcherCoalescesPreservingOrder`).
   - Tests: `TestFibVPPBatchConfigLiveReload`, `TestFibVPPBatcherCoalescesPreservingOrder`, `TestFibVPPBestChangePathMTUWarnsOnce`
   - Verify: new schema compiles and wiring tests fail against stubbed/unimplemented batcher and PathMTU hook.
2. **Phase: Config Parsing, Range Validation, Live Reload, and Docs** -- implement `parseFibVPPConfig` / `parseFibVPPSections` parsing and range validation (`1..65535`, `1..60000`) with `opererr` fixes, atomic `(batchSize, batchIntervalMs)` live reload + non-blocking wakeup in `register.go`, update `docs/guide/vpp.md` table rows for `batch-size` and `batch-interval-ms`, obtain independent `ze-test-judge` approval for updating `TestFibVPPValidationRefusesWhatStartRefuses` -> `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` and `test/parse/fib-vpp-config-valid.ci`, and update both tests while preserving `TestFibVPPConfigHoldsNoEnabledSwitch` and `stdin=switch`.
   - Tests: `TestFibVPPConfigHoldsNoEnabledSwitch`, `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange`, `TestFibVPPBatchConfigLiveReload`, `TestFibVPPCommitDoesNotWaitForVPP`, `test/parse/fib-vpp-config-valid.ci`
   - Verify: tests fail -> implement -> tests pass; `./le doc yang-contract help-shape` passes.
3. **Phase: Coalescing & Bounded-Chunk Route Batcher** -- implement `internal/plugins/fib/vpp/batcher.go` and integrate it into `fibVPP.run` and `fibVPP.enqueueEvent`: first-seen-order per-`(routeTable, prefix)` coalescing, verb-merge table, non-resetting `batch-interval-ms` timer, bounded `batch-size` chunk dispatch per `f.mu` lock hold, immediate synchronous fast path when `f.batcher == nil` or (`batchSize == 1` and queue empty), drain-before-`sweepStaleRoutes()` barrier, and discard-on-retire/cancel barrier; keep `handleMPLSEntry` synchronous outside the batcher.
   - Tests: `TestFibVPPBatcherCoalescesPreservingOrder`, `TestFibVPPBatcherBoundedChunkAndLockRelease`, `TestFibVPPBatcherTimerDoesNotResetOnTrickle`, `TestFibVPPBatcherDrainsBeforeStaleSweep`, `TestFibVPPBatcherDiscardsOnRetireOrCancel`, plus all existing `internal/plugins/fib/vpp` tests under `-race`
   - Verify: tests fail -> implement -> tests pass under `-race`.
4. **Phase: AC-1 (`BestChangeEntry.PathMTU` Warning) and AC-2 (Selected Route Preserved)** -- refactor `warnPathMTULocked(pathMTU uint32, inLabel uint32, fec netip.Prefix)` in `mplsentry.go` (updating the two direct test callers in `doctor_label_test.go` and `register_doctor_test.go`), clear `c.PathMTU = 0` on discards in `tables.go`, invoke `warnPathMTULocked(c.PathMTU, 0, c.Prefix)` after successful `VerbInstall`/`VerbReplace` in `fibvpp.go`, widen `doctor_label.go` text, update `docs/architecture/mpls/mpls-kernel.md`, and add `TestFibVPPBestChangePathMTUWarnsOnce` and `TestFibVPPKeepsSelectedRouteUnderLabelSources` in `apply_test.go`.
   - Tests: `TestFibVPPBestChangePathMTUWarnsOnce`, `TestFibVPPKeepsSelectedRouteUnderLabelSources`, `TestFibVPPLabelDoctorReportsPathMTU`, `TestFibVPPDoctorCallbackAnswers`, `TestFibVPPLabelPathMTUWarnsOnce`
   - Verify: `TestFibVPPBestChangePathMTUWarnsOnce` fails before `fibvpp.go` change -> passes after; `TestFibVPPKeepsSelectedRouteUnderLabelSources` passes (discrimination proved by temporarily accepting table-0 `OpPush`).
5. **Phase: End-to-End VPP Stub Functional Tests** -- draft in `test/draft/vpp/` and promote to `test/vpp/vpp-mpls-push-keeps-selected-route.ci` and `test/vpp/vpp-fib-batching.ci` with compiled fixture drivers in `internal/test/fixture/misc_fixture_vpp.go` (including the external `mpls-fib:label-binding` sender helper for AC-2's positive control `10.31.0.0/24 -> 201` beside BGP-LU `10.30.0.0/24 -> 100`).
   - Tests: `test/vpp/vpp-mpls-push-keeps-selected-route.ci`, `test/vpp/vpp-fib-batching.ci`, `test/parse/fib-vpp-config-valid.ci`
   - Verify: draft passes under repeated load, promoted cleanly to `test/vpp/`, and `test/draft/` cleaned up.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 has an implementation at file:line and a passing test |
| Feature completeness | Every user story 1..4 has a working entry-to-dataplane path with no broken links |
| Correctness | Coalescing preserves first-seen order (`cover` before `dependent`), `Install+Replace->Install`, `Install+Remove->Remove`, distinct route tables never collide, `batch-interval-ms` timer never resets on trickle, `drain` precedes `sweepStaleRoutes()`, discard routes clear `PathMTU = 0` |
| Naming | YANG leaves `batch-size` and `batch-interval-ms`, doctor code `doctor-fib-vpp-mpls-path-mtu`, kebab-case JSON keys unchanged |
| Data flow | Live batch-config apply never acquires `fibMu` or `f.mu`; `handleMPLSEntry` never enters the IP batcher; `sysrib` remains sole table-0 push arbiter |
| Operator errors and doctor codes | Out-of-range `batch-size`/`batch-interval-ms` refusals are `opererr` errors with fix on the last line (`set fib vpp ...`); `PathMTU` warning logs with `code=doctor-fib-vpp-mpls-path-mtu` and surfaces in `fib-vpp-label-entries` with fix `set interface <type> <name> mtu <bytes>` |
| Rule: `ai/rules/goroutine-lifecycle.md` | Zero new goroutines spawned; `fibVPP.run` exits cleanly on `ctx.Done()` with timer stopped |
| Rule: `ai/rules/testing.md` | Independent `ze-test-judge` approval recorded before modifying `TestFibVPPValidationRefusesWhatStartRefuses` and `test/parse/fib-vpp-config-valid.ci`; `TestFibVPPConfigHoldsNoEnabledSwitch` untouched |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| `ze-fib-vpp-conf.yang` bounds/descriptions + regenerated `compiled.go` | `./le yang compile` clean, `./le doc yang-contract help-shape` pass |
| `parseFibVPPConfig` + `verifyFibVPPConfig` + live atomic reload | `./le test unit pkg path internal/plugins/fib/vpp/ run 'TestFibVPP(Config|Validation|BatchConfig|CommitDoesNotWait)'` |
| Coalescing & bounded-chunk batcher in `internal/plugins/fib/vpp/batcher.go` + `fibvpp.go` | `./le test unit pkg path internal/plugins/fib/vpp/ run TestFibVPPBatcher` (`-race`) |
| AC-1 `BestChangeEntry.PathMTU` warning & AC-2 unit proof | `./le test unit pkg path internal/plugins/fib/vpp/ run 'TestFibVPP(BestChangePathMTU|KeepsSelectedRoute|LabelDoctor|DoctorCallback|LabelPathMTU)'` |
| Functional tests (`test/parse/fib-vpp-config-valid.ci`, `test/vpp/vpp-fib-batching.ci`, `test/vpp/vpp-mpls-push-keeps-selected-route.ci`) | `./le test functional parse` (pattern `fib-vpp-config-valid`) and `./le test functional vpp` |
| Updated docs (`docs/guide/vpp.md`, `docs/architecture/mpls/mpls-kernel.md`) | `rg -n 'not implemented' docs/guide/vpp.md` zero matches for `batch-size`/`batch-interval-ms`; `docs/architecture/mpls/mpls-kernel.md` names best-change path under `## Label entries on VPP` |
| Lint clean on changed packages | `./le go lint run scope "./internal/plugins/fib/vpp/..."` and `./le go lint run scope "./internal/test/fixture/..."` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | `batch-size` (`1..65535`) and `batch-interval-ms` (`1..60000`) validated as unsigned integers with zero rejected at both YANG schema and Go parser (`parseFibVPPConfig`), handling JSON string coercion without panic or silent fallback to `0` |
| Resource exhaustion / DoS | Bounded-chunk dispatch caps `f.mu` hold duration to `batch-size` routes per acquisition; per-`(routeTable, prefix)` coalescing bounds queue memory to distinct dirty prefixes rather than unbounded event history; non-resetting timer prevents trickle starvation; discard-on-retire frees queued slices immediately on reconnect/shutdown |
| Lock-ordering / deadlock | Atomic config store + non-blocking buffered-1 wakeup channel never acquires `fibMu` or `f.mu` inside `OnConfigApply`; `batcher.mu` is strictly a leaf lock never held across `f.mu` or VPP I/O |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup (with `ze-test-judge` approval for any existing test) |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- `fib { vpp { enabled } }` was already removed in `main` (2026-12-21, revision `2026-12-21`); verifying producing code before designing prevented re-implementing completed work or accidentally clobbering `TestFibVPPConfigHoldsNoEnabledSwitch`.
- Because `sdk.NewConfigTx` initializes its running config from its first argument and `parseFibVPPSections` returns a fresh struct on `""`/`"{}"`, `defaultFibVPPConfig()` (`batchSize: 256, batchIntervalMs: 10`) MUST be used at every zero-value construction site so deleting `fib { vpp }` never leaves `batchSize == 0`.
- `internal/test/fixture` is a flat package holding fixtures for ~150 unrelated design pages, so the two new VPP fixture drivers are listed in prose under `## Subsystems changed` and in the TDD Test Plan rather than declaring `internal/test/fixture` as a subsystem directory bullet.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `unwired-feature.md` | 2026-09-04 | `fib/vpp/*` half (`enabled` already deleted; `batch-size` and `batch-interval-ms` implemented here; `fib/p4/*` half remains open for its own spec) |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Drive the route batcher from the existing `fibVPP.run` goroutine with a single reusable timer and buffered-1 wakeup channel | Dedicated second batcher goroutine or per-event timer goroutines | Obeys `ai/rules/goroutine-lifecycle.md`, avoids goroutine leak risk on writer replacement, and naturally enforces the drain-before-`sweepStaleRoutes()` and discard-on-retire barriers in one `select` loop. |
| Coalesce by `(routeTable, prefix)` in-place preserving first-seen slot order, and coalesce `Install + Remove -> Remove` | Append-only queue (no coalescing), map iteration (unordered), or dropping `Install + Remove` | In-place update preserves `sysrib`'s cover-before-dependent ordering while collapsing rapid churn; keeping `VerbRemove` prevents stranding a route already installed in an earlier flushed chunk. |
| Apply `batch-size` and `batch-interval-ms` live via atomic storage outside `fibMu` + non-blocking wakeup | Wait for next VPP restart like `table-id`, or acquire `fibMu` during `OnConfigApply` | `OnConfigApply` has a 1s budget and must never block behind a VPP reconnect (`TestFibVPPCommitDoesNotWaitForVPP`); batching bounds need no VPP restart and take effect immediately with zero doctor warning. |
| Keep `handleMPLSEntry` synchronous outside the IP route batcher | Funnel MPLS entries through the same batcher | `mplsfib.Apply` requires synchronous `Acknowledge` before LDP/RSVP-TE/OSPF-SR/BGP-EPE advertise labels to peers (`docs/architecture/mpls/mpls-kernel.md`). |
| Synchronous fast path in `enqueueEvent` when `f.batcher == nil` or (`batchSize == 1` and queue empty) | Always require `f.run` goroutine to be running | Preserves every existing unit test that constructs `newFibVPP` without starting `f.run`, gives `batch-size 1` zero timer latency, and preserves strict FIFO ordering across live reloads from `>1` to `1`. |
| Portable `vpp-mpls-push-keeps-selected-route.ci` using an external `mpls-fib:label-binding` bus endpoint + real `ldp` + `static` positive control (`10.31.0.0/24 -> 201`) + BGP-LU (`10.30.0.0/24 -> 100`) | Linux-only netns/veth LDP wire peer | Proves the real daemon `bus -> sysrib -> fib-vpp -> VPP stub` arbitration path on both Linux and macOS without vacuity (positive control proves bindings reached VPP while BGP-LU stayed untouched). |

## Known Limitations

- VPP has no per-route MTU API, so `BestChangeEntry.PathMTU` cannot be enforced per route in VPP (`RFC3032-3.6-2` gap in `standards/rfc/short/rfc3032.md`); `fib-vpp` warns once per writer under `doctor-fib-vpp-mpls-path-mtu` directing the operator to bound the outgoing interface MTU.
- VPP has no multi-route `ip_route_add_del_v2` binary API message and GoVPP `api.Channel` is 1-in-flight; batching reduces redundant VPP writes through cross-emission coalescing and bounds `f.mu` lock-hold time through chunked dispatch rather than packing multiple prefixes into one VPP wire message.
- Real-VPP deployment verification (beyond the VPP stub and scripted `api.Channel` tests) remains post-release per the 2026-11-28 owner ruling and is covered alongside VPP deployment proofs in `plan/post-release/features/spec-rsvpte-vpp-dataplane.md` and `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md`.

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
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (`batch-size`, `batch-interval-ms`)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (N-A: scope is `plugin`, no wire-protocol change)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-fib-vpp-enabled-and-batching-leaves.md` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

## Implementation Summary

### What Was Implemented
- **YANG schema & config validation (`6d9300be64`):** Tightened `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` (rev `2026-12-26`) with `batch-size` (`uint16`, `range "1..65535"`, default `256`) and `batch-interval-ms` (`uint16`, `range "1..60000"`, `units milliseconds`, default `10`) and replaced the "not implemented / refused" descriptions and `ze:help` text. Implemented `defaultFibVPPConfig`, `parseBoundedLeaf`, and `batchLeafRangeError` in `internal/plugins/fib/vpp/fibvpp.go`, sharing one `parseFibVPPSections` verdict across `ze config validate` (`verifyFibVPPConfig`), `sdk.ConfigTx`, and plugin startup while preserving `enabled` rejection (`TestFibVPPConfigHoldsNoEnabledSwitch`).
- **Lock-free live reload (`6d9300be64`):** Stored `(batchSize, batchIntervalMs)` atomically in `atomicBatchConfig` outside `fibMu` (`internal/plugins/fib/vpp/batcher.go`, `internal/plugins/fib/vpp/register.go`), waking the running writer's batcher non-blockingly via `activeBatcher.Load().notifyConfig()` on `OnConfigApply` and `OnConfigRollback` without restarting VPP or raising `doctor-fib-vpp-table-id-pending`. Deleting `fib { vpp }` (`{}`) restores defaults `(256, 10)` live.
- **Coalescing & bounded-chunk route batcher (`6d9300be64`):** Added `routeBatcher` (`internal/plugins/fib/vpp/batcher.go`) driven by `fibVPP.run` / `runBatchLoop` (`internal/plugins/fib/vpp/fibvpp.go`) with zero new goroutines: in-place `(routeTable, prefix)` coalescing preserving first-seen cover-before-dependent order and keeping `Install+Remove -> Remove`, non-resetting `batch-interval-ms` timer, bounded `batch-size` chunk dispatch per `f.mu` lock hold, synchronous fast path when `f.batcher == nil` or (`batchSize == 1` and nothing queued or in flight), `drainAllQueued` barrier ahead of `sweepStaleRoutes()`, and `discard()` barrier on cancellation or writer retirement. `(mpls-fib, entry)` handling (`handleMPLSEntry`) stayed synchronous outside the batcher.
- **AC-1 `BestChangeEntry.PathMTU` warning (`6d9300be64`):** Generalized `warnPathMTULocked(pathMTU, inLabel uint32, fec netip.Prefix)` (`internal/plugins/fib/vpp/mplsentry.go`), invoked it on successful `VerbInstall`/`VerbReplace` in `applyChange` and `processMPLSChange` (`internal/plugins/fib/vpp/fibvpp.go`), cleared `c.PathMTU = 0` on discard routes in `vppChangeOf` (`internal/plugins/fib/vpp/tables.go`), and updated `pathMTUCodeMeta` and `labelDoctorFindings` (`internal/plugins/fib/vpp/doctor_label.go`) to cover both label entries and labeled ingress routes under `doctor-fib-vpp-mpls-path-mtu`.
- **AC-2 & AC-7 VPP stub functional tests (`7f64229ef9`, `b8b0abc21c`, `c8750c9427`):** Added compiled fixture drivers (`internal/test/fixture/register_vpp_fib_batching.go`, `internal/test/fixture/vpp_fib_batching_fixture.go`) and `.ci` tests `test/vpp/vpp-mpls-push-keeps-selected-route.ci` (AC-2, with positive control `10.31.0.0/24 -> 201` beside BGP-LU `10.30.0.0/24 -> 100`) and `test/vpp/vpp-fib-batching.ci` (AC-7, verifying `ze config validate`, VPP stub programming of 4 BGP prefixes, `show fib vpp | json`, and zero error log lines). Updated `test/parse/fib-vpp-config-valid.ci` and `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` under independent `ze-test-judge` approvals.
- **Owned journal row (`plan/journal/unwired-feature.md`, 2026-09-04):** The `fib/vpp/*` half (`enabled` deleted 2026-12-21; `batch-size` and `batch-interval-ms` implemented in `6d9300be64`) is now resolved; the `fib/p4/*` half remains open under `plan/release/fixes/spec-yang-single-source-of-truth.md`.

### Bugs Found/Fixed
- **`test/vpp/vpp-fib-route.ci` peer close race inside 10ms batching window (`c8750c9427`):** With `fib-vpp`'s default 10ms `batch-interval-ms`, `ModeCheck` in `vpp-fib-route.ci` closed the BGP TCP session ~6ms after EOR, causing `sysrib` to emit a withdrawal for `10.20.0.0/24` that coalesced `Install+Remove -> Remove` inside the 10ms window before the VPP stub saw `is_add=true`. Fixed by adding `option=linger:value=true` in `test/vpp/vpp-fib-route.ci` (matching `fib-dummy-vpp-backend.ci`); full VPP stub suite (`./le test vpp -a`) passed 13/13 on Linux (`claude`).
- **Closure documentation drift (repaired in Commit A):** `docs/architecture/doctor-and-health-checks.md` (`fib-vpp-label-entries` row) and `docs/guide/vpp.md` (`vpp-3` status row) still described `doctor-fib-vpp-mpls-path-mtu` as covering label entries alone without mentioning labeled ingress routes, and `docs/architecture/fib/fib-vpp-route-ownership.md` lacked a `## Route batching and lock-free reload` section matching `batcher.go`'s `// Design:` header. Repaired all three in Commit A.

### Documentation Updates
- `docs/guide/vpp.md` (`6d9300be64` + Commit A): updated `fib.vpp.batch-size` and `fib.vpp.batch-interval-ms` rows under `### Enabling FIB programming` with `<!-- source: internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang -- augments /fib:fib -->` and `<!-- source: internal/plugins/fib/vpp/batcher.go -- routeBatcher, coalesceChange -->`, updated live-reload prose under `### Enabling FIB programming`, and updated the `vpp-3` row under `## Implementation status` to cover both label entries and labeled ingress routes.
- `docs/architecture/mpls/mpls-kernel.md` (`6d9300be64`): updated the `VPP has no per-route MTU` paragraph under `## Label entries on VPP` with `<!-- source: internal/plugins/fib/vpp/mplsentry.go -- warnPathMTULocked -->`, `<!-- source: internal/plugins/fib/vpp/fibvpp.go -- applyChange, processMPLSChange -->`, `<!-- source: internal/plugins/fib/vpp/tables.go -- vppChangeOf -->`, and updated the `fib-vpp-label-entries` doctor table row.
- `docs/architecture/doctor-and-health-checks.md` (Commit A): updated the `fib-vpp-label-entries` row to state `label entries or labeled ingress routes installed without their path MTU`.
- `docs/architecture/fib/fib-vpp-route-ownership.md` (Commit A): added `## Route batching and lock-free reload` with `<!-- source: internal/plugins/fib/vpp/batcher.go -- atomicBatchConfig, routeBatcher, coalesceChange -->` and `<!-- source: internal/plugins/fib/vpp/fibvpp.go -- enqueueEvent, runBatchLoop, drainAllQueued -->`.
- `./le doc check all`: zero issues in any file touched by this spec (`ze-fib-vpp-conf.yang`, `docs/guide/vpp.md`, `docs/architecture/mpls/mpls-kernel.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/fib/fib-vpp-route-ownership.md`; only unrelated dirty-tree issues in `internal/plugins/ldp/local.go` and `internal/plugins/iface/vpp/*`).
- Public pages:
  - `features/`: `none` (`features/route-installation.md` keeps VPP marked post-release / unsupported in first release; no scope or level change).
  - `docs/guide/vpp.md`: updated in `6d9300be64` and Commit A (listed under `pages:` in `website/changes/fragments/fib-vpp-enabled-and-batching-leaves.md`).
  - `docs/guide/configuration.md`: read against the change (`features/route-installation.md` `Docs` page) and confirmed still accurate (listed under `checked:` in `website/changes/fragments/fib-vpp-enabled-and-batching-leaves.md`).
  - `website/` (use-cases, faq, labs, guides): `none` (`grep -rnE 'batch-size|batch-interval-ms|fib-vpp|fib vpp' website/ --exclude-dir=blog --exclude-dir=changes` returned only `website/use-cases/bgp-performance/index.md` `--batch-size` flag and `website/labs/vpp-dataplane/index.html` linking untouched `backend.go`).
  - `compare`: `none` (`docs/comparison.md` and `website/compare/` make no claims about `fib vpp batch-size`, `batch-interval-ms`, or VPP MPLS path-MTU warnings).
  - Wiki pages left behind until the next wiki sync: `vpp.md` (follows `docs/guide/vpp.md`; `../wiki` is outside the sandbox and confirmed via the main thread's `./le doc pages list` owed command).

### Deviations from Plan
- **VPP stub `.ci` tests require Linux (`option=needs-linux`) (A-4 broken for macOS):** The spec initially expected `test/vpp/vpp-mpls-push-keeps-selected-route.ci` and `test/vpp/vpp-fib-batching.ci` to run portably on both Linux and macOS. Because VPP API socket peer ownership verification requires Linux `SO_PEERPIDFD`/`pidfs`, both `.ci` files carry `option=needs-linux` (matching the other VPP stub tests) and were verified green on Linux (`claude`): `./le test vpp -a` 13/13 PASS plus stress runs under load (`burners=64 parallel=16`: 15/15 PASS for `vpp-mpls-push-keeps-selected-route` and 10/10 PASS for `vpp-fib-batching`).
- **Separate fixture files instead of appending to `misc_fixture_vpp.go`:** Placed the 3 new compiled fixture drivers (`vpp/vpp-mpls-push-keeps-selected-route`, `vpp/vpp-mpls-label-binding-sender`, `vpp/vpp-fib-batching`) in dedicated sibling files `internal/test/fixture/register_vpp_fib_batching.go` and `internal/test/fixture/vpp_fib_batching_fixture.go` to keep `misc_fixture_vpp.go` focused and under file-length thresholds.
- **Kept `vpp-fib-route.ci` session open with `option=linger:value=true` (`c8750c9427`):** Required so `ModeCheck` peer does not withdraw `10.20.0.0/24` inside `fib-vpp`'s new 10ms batching window before VPP stub observes the add.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-4 assumed `vpp-mpls-push-keeps-selected-route.ci` and `vpp-fib-batching.ci` could run on macOS against `le test vpp stub` | VPP API socket peer ownership requires Linux `SO_PEERPIDFD`/`pidfs`, so VPP stub `.ci` tests must run on Linux with `option=needs-linux` | Running the new `.ci` tests on macOS vs Linux (`claude`) | Added `option=needs-linux` to both `.ci` files, proved both on Linux (`13/13` suite + `15/15` and `10/10` load stress), and recorded A-4 as `broken` with deviation note |
| approach | `test/vpp/vpp-fib-route.ci` had no `option=linger:value=true`, so `ModeCheck` closed TCP ~6ms after EOR and withdrew `10.20.0.0/24` inside the new 10ms batching window | Coalescing `Install+Remove -> Remove` within 10ms meant VPP stub never saw `is_add=true` for a route withdrawn 6ms after announcement | Running full `./le test vpp -a` on Linux (`claude`) after landing batching | Added `option=linger:value=true` in `c8750c9427` (matching `fib-dummy-vpp-backend.ci`); full suite passed 13/13 |
| approach | `6d9300be64` updated `docs/architecture/mpls/mpls-kernel.md` and `docs/guide/vpp.md` table rows, but left `docs/architecture/doctor-and-health-checks.md` (`fib-vpp-label-entries`), `docs/guide/vpp.md` (`vpp-3` status row), and `docs/architecture/fib/fib-vpp-route-ownership.md` (missing batching section) slightly behind | Every doc mentioning `doctor-fib-vpp-mpls-path-mtu` and the page named in `batcher.go`'s `// Design:` header should stay in sync in the same change set | Closure Step 4 documentation audit grepping for `doctor-fib-vpp-mpls-path-mtu` and checking `batcher.go`'s `// Design:` header | Repaired all three doc pages in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Preserve `fib { vpp { enabled } }` deletion and refusal | Done | `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang`, `internal/plugins/fib/vpp/fibvpp.go` (`parseFibVPPConfig`), `internal/plugins/fib/vpp/register_test.go` (`TestFibVPPConfigHoldsNoEnabledSwitch`), `test/parse/fib-vpp-config-valid.ci` (`stdin=switch`) | Untouched and verified green |
| Tighten YANG ranges (`batch-size` `1..65535` default `256`, `batch-interval-ms` `1..60000` default `10` `units milliseconds`) and update descriptions/`ze:help` | Done | `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` (`batch-size`, `batch-interval-ms`) | `./le doc yang-contract help-shape` PASS |
| Accept and live-reload `batch-size` and `batch-interval-ms` without restarting VPP or raising doctor warning; restore defaults on `{}` | Done | `internal/plugins/fib/vpp/fibvpp.go` (`defaultFibVPPConfig`, `parseFibVPPSections`, `parseFibVPPConfig`, `parseBoundedLeaf`, `batchLeafRangeError`), `internal/plugins/fib/vpp/register.go` (`runFibVPPWithOpener`), `internal/plugins/fib/vpp/batcher.go` (`atomicBatchConfig`) | Atomic `atomicBatchConfig` outside `fibMu` + non-blocking `notifyConfig()` |
| Implement coalescing and bounded-chunk route batcher in `fibVPP.run` (zero extra goroutines), keeping `handleMPLSEntry` synchronous | Done | `internal/plugins/fib/vpp/batcher.go` (`routeBatcher`, `enqueueOrDirect`, `coalesceChange`, `drainChunk`, `finishChunk`, `discard`), `internal/plugins/fib/vpp/fibvpp.go` (`enqueueEvent`, `run`, `runBatchLoop`, `drainAllQueued`), `internal/plugins/fib/vpp/register.go` (`subscribeFibVPP`, `subscribeFibVPPLabels`) | Drain-before-sweep and discard-on-retire barriers verified under `synctest` + `-race` |
| AC-1: `BestChangeEntry.PathMTU` shared once-per-writer warning & `doctor-fib-vpp-mpls-path-mtu`, discard clearing, docs | Done | `internal/plugins/fib/vpp/mplsentry.go` (`warnPathMTULocked`), `internal/plugins/fib/vpp/fibvpp.go` (`applyChange`, `processMPLSChange`), `internal/plugins/fib/vpp/tables.go` (`vppChangeOf`), `internal/plugins/fib/vpp/doctor_label.go` (`pathMTUCodeMeta`, `labelDoctorFindings`), `docs/architecture/mpls/mpls-kernel.md` | Plus `docs/architecture/doctor-and-health-checks.md` and `docs/guide/vpp.md` |
| AC-2: Prove selected BGP-LU route preserved in VPP under LDP label bindings & table-0 `OpPush` while static positive control is decorated | Done | `internal/plugins/fib/vpp/apply_test.go` (`TestFibVPPKeepsSelectedRouteUnderLabelSources`), `internal/test/fixture/vpp_fib_batching_fixture.go` (`vppMPLSPushKeepsSelectedRouteDriver`, `vppMPLSLabelBindingSenderDriver`), `test/vpp/vpp-mpls-push-keeps-selected-route.ci` | Linux `option=needs-linux`; 15/15 PASS under load on `claude` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestFibVPPBestChangePathMTUWarnsOnce` (`apply_test.go`), `TestFibVPPLabelDoctorReportsPathMTU` (`doctor_label_test.go`), `TestFibVPPDoctorCallbackAnswers` (`register_doctor_test.go`) | Verified once-per-writer sharing with `(mpls-fib, entry)`, discard `PathMTU = 0` clearing, zero findings on `PathMTU = 0`/failed/withdraw |
| AC-2 | Done | `TestFibVPPKeepsSelectedRouteUnderLabelSources` (`apply_test.go`), `test/vpp/vpp-mpls-push-keeps-selected-route.ci` (`vpp_fib_batching_fixture.go`, `vppMPLSPushKeepsSelectedRouteDriver`) | Linux `./le test vpp -a` PASS (`5.2s`) and 15/15 PASS under load (`burners=64 parallel=16`) |
| AC-3 | Done | `TestFibVPPConfigHoldsNoEnabledSwitch` (`register_test.go`), `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` (`register_test.go`), `test/parse/fib-vpp-config-valid.ci` | Parse suite `1/1` PASS (`2.9s`); unit suite PASS on macOS and Linux under `-race` |
| AC-4 | Done | `TestFibVPPBatcherCoalescesPreservingOrder`, `TestFibVPPBatcherBoundedChunkAndLockRelease`, `TestFibVPPBatcherTimerDoesNotResetOnTrickle` (`batcher_test.go`) | Covers cover-before-dependent coalescing, all verb transitions, chunked lock release with concurrent `show fib vpp` & `handleMPLSEntry`, `batch-size 1`, and trickle non-reset |
| AC-5 | Done | `TestFibVPPBatchConfigLiveReload` (`config_tx_test.go`), `TestFibVPPCommitDoesNotWaitForVPP` (`table_pending_test.go`) | Live apply, immediate wakeup on shrink, rollback, block deletion `{}` restoring `(256, 10)`, zero VPP restarts, zero `doctor-fib-vpp-table-id-pending` |
| AC-6 | Done | `TestFibVPPBatcherDrainsBeforeStaleSweep`, `TestFibVPPBatcherDiscardsOnRetireOrCancel` (`batcher_test.go`) | Verified drain barrier before `sweepStaleRoutes()` and immediate discard on cancel/retire |
| AC-7 | Done | `test/vpp/vpp-fib-batching.ci` (`vpp_fib_batching_fixture.go`, `vppFIBBatchingDriver`) | Linux `./le test vpp -a` PASS (`5.2s`) and 10/10 PASS under load (`burners=64 parallel=16`) |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestFibVPPConfigHoldsNoEnabledSwitch` | Done | `internal/plugins/fib/vpp/register_test.go` | Preserved unchanged |
| `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` | Done | `internal/plugins/fib/vpp/register_test.go` | Replaced `TestFibVPPValidationRefusesWhatStartRefuses` with `ze-test-judge` approval (`Weakening-approved:` in `6d9300be64`) |
| `TestFibVPPBatcherCoalescesPreservingOrder` | Done | `internal/plugins/fib/vpp/batcher_test.go` | Exact name |
| `TestFibVPPBatcherBoundedChunkAndLockRelease` | Done | `internal/plugins/fib/vpp/batcher_test.go` | Exact name |
| `TestFibVPPBatcherTimerDoesNotResetOnTrickle` | Done | `internal/plugins/fib/vpp/batcher_test.go` | Exact name |
| `TestFibVPPBatcherDrainsBeforeStaleSweep` | Done | `internal/plugins/fib/vpp/batcher_test.go` | Exact name |
| `TestFibVPPBatcherDiscardsOnRetireOrCancel` | Done | `internal/plugins/fib/vpp/batcher_test.go` | Exact name |
| `TestFibVPPBatchConfigLiveReload` | Done | `internal/plugins/fib/vpp/config_tx_test.go` | Exact name |
| `TestFibVPPBestChangePathMTUWarnsOnce` | Done | `internal/plugins/fib/vpp/apply_test.go` | Exact name |
| `TestFibVPPKeepsSelectedRouteUnderLabelSources` | Done | `internal/plugins/fib/vpp/apply_test.go` | Exact name |
| `test/parse/fib-vpp-config-valid.ci` | Done | `test/parse/fib-vpp-config-valid.ci` | Updated with `ze-test-judge` approval (`Weakening-approved:` in `6d9300be64`) |
| `test/vpp/vpp-mpls-push-keeps-selected-route.ci` | Done | `test/vpp/vpp-mpls-push-keeps-selected-route.ci` | Linux `option=needs-linux` (Deviation recorded) |
| `test/vpp/vpp-fib-batching.ci` | Done | `test/vpp/vpp-fib-batching.ci` | Linux `option=needs-linux` (Deviation recorded) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/fib/vpp/yang/ze-fib-vpp-conf.yang` | Done | `6d9300be64` (`compiled.go` is gitignored and regenerated on build) |
| `internal/plugins/fib/vpp/batcher.go` | Done | `6d9300be64` |
| `internal/plugins/fib/vpp/batcher_test.go` | Done | `6d9300be64` |
| `internal/plugins/fib/vpp/fibvpp.go` | Done | `6d9300be64` |
| `internal/plugins/fib/vpp/register.go` | Done | `6d9300be64` |
| `internal/plugins/fib/vpp/mplsentry.go` | Done | `6d9300be64` |
| `internal/plugins/fib/vpp/tables.go` | Done | `6d9300be64` |
| `internal/plugins/fib/vpp/doctor_label.go` | Done | `6d9300be64` |
| `internal/plugins/fib/vpp/apply_test.go`, `config_tx_test.go`, `doctor_label_test.go`, `register_doctor_test.go`, `register_test.go` | Done | `6d9300be64` |
| `internal/test/fixture/register_vpp_fib_batching.go`, `internal/test/fixture/vpp_fib_batching_fixture.go` | Done | `7f64229ef9` (split cleanly from `misc_fixture_vpp.go`) |
| `test/parse/fib-vpp-config-valid.ci` | Done | `6d9300be64` |
| `test/vpp/vpp-fib-batching.ci`, `test/vpp/vpp-mpls-push-keeps-selected-route.ci` | Done | `b8b0abc21c` |
| `test/vpp/vpp-fib-route.ci` | Done | `c8750c9427` (added `option=linger:value=true` for 10ms batch window) |
| `docs/guide/vpp.md`, `docs/architecture/mpls/mpls-kernel.md` | Done | `6d9300be64` (+ `vpp.md` `vpp-3` row in Commit A) |
| `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/fib/fib-vpp-route-ownership.md` | Done | Commit A closure doc-sync repairs |
| `website/changes/fragments/fib-vpp-enabled-and-batching-leaves.md` | Done | Commit A operator news fragment |

### Audit Summary
- **Total items:** 26 (6 Task requirements, 7 ACs, 13 TDD tests)
- **Done:** 26
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: `option=needs-linux` on new `test/vpp/*.ci` tests; dedicated fixture files instead of appending to `misc_fixture_vpp.go`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Preserve `fib { vpp { enabled } }` deletion while accepting & enforcing `batch-size` (`1..65535`, default `256`) and `batch-interval-ms` (`1..60000` ms, default `10`) identically across validate, commit, reload, and start | Unit test + Parse `.ci` + YANG contract check | `./le test bgp parse --pattern fib-vpp-config-valid -v`: `1/1 PASS (2.9s)`; `./le doc yang-contract help-shape`: PASS; `TestFibVPPConfigHoldsNoEnabledSwitch` & `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` PASS under `-race` on macOS (`9.669s`) and Linux (`47.695s`) |
| Coalesce repeated `(routeTable, prefix)` updates in first-seen order within `batch-interval-ms` and dispatch bounded chunks of at most `batch-size` entries per `f.mu` lock hold in `fibVPP.run` with drain-before-sweep and discard-on-retire barriers | Race unit tests (`synctest`) + VPP stub `.ci` + Load stress | `TestFibVPPBatcherCoalescesPreservingOrder`, `TestFibVPPBatcherBoundedChunkAndLockRelease`, `TestFibVPPBatcherTimerDoesNotResetOnTrickle`, `TestFibVPPBatcherDrainsBeforeStaleSweep`, `TestFibVPPBatcherDiscardsOnRetireOrCancel` PASS under `-race`; Linux `./le test vpp -a` `vpp-fib-batching` PASS (`5.2s`) and 10/10 PASS under load (`burners=64 parallel=16`); full VPP suite 13/13 PASS (`60.9s`) |
| Apply `batch-size` and `batch-interval-ms` live on commit/rollback without restarting VPP or raising `doctor-fib-vpp-table-id-pending` | Race unit test over real plugin RPC pipe | `TestFibVPPBatchConfigLiveReload` and `TestFibVPPCommitDoesNotWaitForVPP` PASS under `-race` on macOS and Linux |
| Warn once per writer under `doctor-fib-vpp-mpls-path-mtu` on RSVP-TE ingress `(system-rib, best-change)` routes carrying `PathMTU > 0` (shared with `(mpls-fib, entry)`, clearing `PathMTU` on discards) | Race unit tests | `TestFibVPPBestChangePathMTUWarnsOnce`, `TestFibVPPLabelDoctorReportsPathMTU`, `TestFibVPPDoctorCallbackAnswers` PASS under `-race` on macOS and Linux |
| Prove BGP-LU selected route in VPP stays untouched under LDP label bindings and table-0 `OpPush` while eligible static control prefix gets decorated | Race unit test + VPP stub `.ci` + Load stress | `TestFibVPPKeepsSelectedRouteUnderLabelSources` PASS under `-race`; Linux `./le test vpp -a` `vpp-mpls-push-keeps-selected-route` PASS (`5.2s`) and 15/15 PASS under load (`burners=64 parallel=16`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — all in-scope items (AC-1..AC-7) are complete; real-VPP deployment verification (explicitly outside this spec under Known Limitations) remains post-release | Out of scope for this spec per 2026-11-28 owner ruling | `plan/post-release/features/spec-rsvpte-vpp-dataplane.md` and `plan/post-release/features/spec-fib-nexthop-objects-vpp-metric.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/fib-vpp-enabled-and-batching-leaves-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md` |
| `./le spec review check` | `review_gate: OK (19 code files, clean, hashes match tmp/review/fib-vpp-enabled-and-batching-leaves-fe0a1b5d-cb7c-4432-93d0-3708fbb44360.md)` |
| Rounds | 1 (0 BLOCKER, 0 ISSUE in Go/YANG/test code; 3 closure doc-drift findings repaired in Commit A) |
| Reviewer lenses used | logic+concurrency+wiring, security+allocation+style-pass (`docs/contributing/ze-go-style.md` 7-question pass + `./le go style check`), spec-completeness+docs+design-documents |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | `fib-vpp-label-entries` row still said "label entries installed without their path MTU" without mentioning labeled ingress routes | `docs/architecture/doctor-and-health-checks.md` (`fib-vpp-label-entries` row) | Updated row in Commit A to "label entries or labeled ingress routes installed without their path MTU" |
| doc-2 | ISSUE | `vpp-3` status row still said "an entry's path MTU" without mentioning labeled ingress routes | `docs/guide/vpp.md` (`Implementation status`, `vpp-3` row) | Updated row in Commit A to "neither a label entry's nor a labeled ingress route's path MTU" |
| doc-3 | ISSUE | `batcher.go`'s `// Design:` header pointed at `docs/architecture/fib/fib-vpp-route-ownership.md` for VPP FIB route batching and lock-free reload, which lacked a batching section | `docs/architecture/fib/fib-vpp-route-ownership.md` | Added `## Route batching and lock-free reload` with `batcher.go` and `fibvpp.go` source anchors in Commit A |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/fib/vpp/batcher.go` | Yes | `-rw-r--r--@ 1 thomas staff 7328 26 Dec 01:48 internal/plugins/fib/vpp/batcher.go` |
| `internal/plugins/fib/vpp/batcher_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 17456 26 Dec 01:54 internal/plugins/fib/vpp/batcher_test.go` |
| `internal/test/fixture/register_vpp_fib_batching.go` | Yes | `-rw-r--r--@ 1 thomas staff 455 26 Dec 02:05 internal/test/fixture/register_vpp_fib_batching.go` |
| `internal/test/fixture/vpp_fib_batching_fixture.go` | Yes | `-rw-r--r--@ 1 thomas staff 21056 26 Dec 03:42 internal/test/fixture/vpp_fib_batching_fixture.go` |
| `test/parse/fib-vpp-config-valid.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2081 26 Dec 01:55 test/parse/fib-vpp-config-valid.ci` |
| `test/vpp/vpp-fib-batching.ci` | Yes | `-rw-r--r--@ 1 thomas staff 2038 26 Dec 02:18 test/vpp/vpp-fib-batching.ci` |
| `test/vpp/vpp-mpls-push-keeps-selected-route.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1835 26 Dec 02:18 test/vpp/vpp-mpls-push-keeps-selected-route.ci` |
| `test/vpp/vpp-fib-route.ci` | Yes | `-rw-r--r--@ 1 thomas staff 1478 26 Dec 09:46 test/vpp/vpp-fib-route.ci` |
| `website/changes/fragments/fib-vpp-enabled-and-batching-leaves.md` | Yes | `-rw-r--r--@ 1 thomas staff 1946 26 Dec 10:10 website/changes/fragments/fib-vpp-enabled-and-batching-leaves.md` |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | `BestChangeEntry.PathMTU > 0` warns once per writer under `doctor-fib-vpp-mpls-path-mtu` (shared with `(mpls-fib, entry)`), discards clear `PathMTU = 0` | Read `fibvpp.go` (`applyChange`, `processMPLSChange` calling `f.warnPathMTULocked(c.PathMTU, 0, c.Prefix)`), `tables.go` (`vppChangeOf` clearing `c.PathMTU = 0` on discards), `mplsentry.go` (`warnPathMTULocked`), `doctor_label.go` (`pathMTUCodeMeta`, `labelDoctorFindings`); `TestFibVPPBestChangePathMTUWarnsOnce` PASS (`-race` macOS & Linux) |
| AC-2 | BGP-LU `10.30.0.0/24 [100]` stays untouched in VPP under LDP bindings & table-0 `OpPush` while static `10.31.0.0/24` gets `[201]` | Read `apply_test.go` (`TestFibVPPKeepsSelectedRouteUnderLabelSources`) and `vpp_fib_batching_fixture.go` (`vppMPLSPushKeepsSelectedRouteDriver`); Linux `./le test vpp -a` PASS (`5.2s`) and 15/15 PASS under load |
| AC-3 | Valid `batch-size` (`1..65535`, default `256`) and `batch-interval-ms` (`1..60000`, default `10`) accepted, out-of-range refused with `opererr`, `enabled` still rejected | Read `ze-fib-vpp-conf.yang` (`batch-size`, `batch-interval-ms`), `fibvpp.go` (`parseFibVPPConfig`, `parseBoundedLeaf`, `batchLeafRangeError`), `test/parse/fib-vpp-config-valid.ci`; parse test `1/1 PASS (2.9s)`, `./le doc yang-contract help-shape` PASS, `TestFibVPPConfigHoldsNoEnabledSwitch` & `TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange` PASS |
| AC-4 | In-place `(routeTable, prefix)` coalescing preserving cover-before-dependent order, bounded `batch-size` chunking releasing `f.mu`, non-resetting `batch-interval-ms` timer, `batch-size 1` immediate dispatch | Read `batcher.go` (`enqueueOrDirect`, `enqueueOneLocked`, `coalesceChange`, `drainChunk`, `finishChunk`), `fibvpp.go` (`enqueueEvent`, `runBatchLoop`); `TestFibVPPBatcherCoalescesPreservingOrder`, `TestFibVPPBatcherBoundedChunkAndLockRelease`, `TestFibVPPBatcherTimerDoesNotResetOnTrickle` PASS under `-race` |
| AC-5 | Live config apply/rollback updates `atomicBatchConfig` outside `fibMu` and wakes active batcher without VPP restart or `doctor-fib-vpp-table-id-pending` | Read `register.go` (`runFibVPPWithOpener`), `batcher.go` (`atomicBatchConfig`, `notifyConfig`); `TestFibVPPBatchConfigLiveReload` and `TestFibVPPCommitDoesNotWaitForVPP` PASS under `-race` |
| AC-6 | Drain-before-`sweepStaleRoutes()` barrier and discard-on-retire/cancel barrier | Read `fibvpp.go` (`runBatchLoop`, `drainAllQueued`), `batcher.go` (`discard`); `TestFibVPPBatcherDrainsBeforeStaleSweep` and `TestFibVPPBatcherDiscardsOnRetireOrCancel` PASS under `-race` |
| AC-7 | `ze start` with `fib { vpp { batch-size 2; batch-interval-ms 20; } }` validates, programs 4 BGP routes into VPP stub, and answers `show fib vpp | json` cleanly | Read `test/vpp/vpp-fib-batching.ci` and `vpp_fib_batching_fixture.go` (`vppFIBBatchingDriver`); Linux `./le test vpp -a` PASS (`5.2s`) and 10/10 PASS under load (`burners=64 parallel=16`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `ze config validate -` with `fib { vpp { batch-size; batch-interval-ms; } }` and `enabled` refusal | `test/parse/fib-vpp-config-valid.ci` | Yes — read `test/parse/fib-vpp-config-valid.ci`; exercises valid (`256`, `10`), `enabled false` refusal, and out-of-range (`0`, `0`, `60001`) refusals (`1/1 PASS`) |
| `ze start` with `fib { vpp { batch-size 2; batch-interval-ms 20; } }` + BGP routes -> VPP stub + `show fib vpp | json` | `test/vpp/vpp-fib-batching.ci` | Yes — read `test/vpp/vpp-fib-batching.ci` and `vpp_fib_batching_fixture.go` (`vppFIBBatchingDriver`); runs `ze config validate`, `ze init`, `le test vpp stub`, `le test peer`, `ze start`, polls stub JSONL and `show fib vpp | json`, checks zero error lines (Linux `PASS`, 10/10 under load) |
| BGP-LU (`10.30.0.0/24 [100]`) + static (`10.31.0.0/24`) + `ldp` + external `mpls-fib:label-binding` endpoint -> `sysrib` -> `fib-vpp` -> VPP stub | `test/vpp/vpp-mpls-push-keeps-selected-route.ci` | Yes — read `test/vpp/vpp-mpls-push-keeps-selected-route.ci` and `vpp_fib_batching_fixture.go` (`vppMPLSPushKeepsSelectedRouteDriver`); asserts positive control `10.31.0.0/24 [201]` programmed while BGP-LU `10.30.0.0/24 [100]` has zero label-200 writes or deletes (Linux `PASS`, 15/15 under load) |
| Existing `fib-vpp` BGP route programming under new 10ms batching default | `test/vpp/vpp-fib-route.ci` | Yes — read `test/vpp/vpp-fib-route.ci`; `option=linger:value=true` keeps BGP session open past 10ms batch window; full `./le test vpp -a` 13/13 PASS on Linux |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestFibVPPConfigHoldsNoEnabledSwitch` (`register_test.go`) and `test/parse/fib-vpp-config-valid.ci` (`stdin=switch`) pass unchanged |
| A-2 | confirmed | `TestFibVPPRefusesTableZeroPush`, `TestFibVPPBestChangePathMTUWarnsOnce`, `TestFibVPPKeepsSelectedRouteUnderLabelSources`, and `test/vpp/vpp-mpls-push-keeps-selected-route.ci` pass |
| A-3 | confirmed | `TestFibVPPBatcherCoalescesPreservingOrder` (`batcher_test.go`) proves slot-0 cover stays ahead of slot-1 dependent across in-place coalescing |
| A-4 | broken | External `mpls-fib:label-binding` bus endpoint works on Linux (`vpp-mpls-push-keeps-selected-route.ci` 15/15 PASS under load), but VPP socket peer ownership requires Linux `SO_PEERPIDFD`/`pidfs`, so both new `test/vpp/*.ci` files require `option=needs-linux` (recorded in Mistake Log and Deviations) |
| A-5 | confirmed | `TestFibVPPBatchConfigLiveReload` (`config_tx_test.go`) and `TestFibVPPCommitDoesNotWaitForVPP` (`table_pending_test.go`) pass under `-race` on macOS and Linux |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| User guide (`docs/guide/vpp.md`): `fib.vpp.batch-size`, `fib.vpp.batch-interval-ms`, live reload, and `vpp-3` path-MTU wording | Verified against `ze-fib-vpp-conf.yang`, `batcher.go`, `fibvpp.go`, `register.go`, `mplsentry.go` (`warnPathMTULocked`) | Yes |
| Architecture (`docs/architecture/mpls/mpls-kernel.md`): `Label entries on VPP` and `fib-vpp-label-entries` doctor table | Verified against `mplsentry.go` (`warnPathMTULocked`), `fibvpp.go` (`applyChange`, `processMPLSChange`), `tables.go` (`vppChangeOf`), `doctor_label.go` (`pathMTUCodeMeta`, `labelDoctorFindings`) | Yes |
| Architecture (`docs/architecture/doctor-and-health-checks.md`): `fib-vpp-label-entries` row | Verified against `doctor_label.go` (`labelDoctorFindings`) (repaired in Commit A) | Yes |
| Architecture (`docs/architecture/fib/fib-vpp-route-ownership.md`): `Route batching and lock-free reload` section | Verified against `batcher.go` (`atomicBatchConfig`, `routeBatcher`, `coalesceChange`) and `fibvpp.go` (`enqueueEvent`, `runBatchLoop`, `drainAllQueued`) (added in Commit A) | Yes |
| Feature declaration (`features/route-installation.md`) & `docs/guide/configuration.md` | Read both files; VPP stays post-release / unsupported in first release and `configuration.md` FIB section remains accurate (`checked:` in news fragment) | Yes |
| Comparisons & website (`docs/comparison.md`, `website/compare/`, `website/` excl. blog/changes) | `grep -rnE 'batch-size\|batch-interval-ms\|fib-vpp\|fib vpp' docs/ website/ --exclude-dir=blog --exclude-dir=changes` found no stale claims | Yes |
| Citers across whole tracked tree | `git grep -n 'fib-vpp-enabled-and-batching-leaves'` found only the spec itself plus bare-stem `VALIDATES:` comments in `test/vpp/vpp-fib-batching.ci` and `test/vpp/vpp-mpls-push-keeps-selected-route.ci` (zero dangling `plan/` paths) | Yes |
