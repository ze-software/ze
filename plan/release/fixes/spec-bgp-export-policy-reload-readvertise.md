# Spec: bgp-export-policy-reload-readvertise

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Committed export policy changes must reconcile previously advertised routes, not only future updates. |
| RFC gaps | rfc4271 |
| Depends | - (prior dependency `spec-bgp-refresh-reapplies-export-policy` landed pre-policy Adj-RIB-Out storage, transactional replay, ordinary refresh denial withdrawal, and `bgp:filter-definition-changed`) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-03 |

Scope is protocol: the wire change is the BGP UPDATEs and withdrawals a peer receives after a committed export-policy reload (outbound soft reconfiguration). No YANG config syntax or user-facing CLI command changes.

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Created by design review round 1 of `spec-plugin-reload-applies-or-refuses` (finding I4), 2026-10-14, as the named owner of export re-advertisement. Rebased on HEAD (2026-12-03) after `spec-bgp-refresh-reapplies-export-policy` landed. Three parts of live export reload already exist on HEAD:

1. **Export `final` transition reconciliation** (`policy_reload.go::reconcileExportFinalKinds`, `policy_final_kinds.go::reconcileSelectedExport`, `policy_selected_retire.go::retireOrdinaryLearned`, `server/export_policy_event.go::OnPeerExportPolicy`, `rib/rib_selected_policy.go::reofferExportPolicy`): changing `export { final accept|reject }` or adding/removing an explicit export policy reconciles ordinary selected destinations (`bgp-rib`), explicit RS/RR destinations (`bgp-adj-rib-in` + FlowSpec), and configured static/default/plugin routes.
2. **In-place filter-chain swap and live plugin config apply** (`peer_settings_apply.go::applyHotSwappableSettingsWithGraphDiff` and `filterapi.DefinitionPublisher` across all 5 egress filter plugins: `filter_community`, `filter_family`, `filter_modify`, `filter_remove_private_as`, and `role`): editing an export filter chain or an egress filter plugin's definition applies live without restarting the session, and `bgp:filter-definition-changed` synchronously advances matching peers' `exportGeneration` / `exportPolicyFrom` watermarks before `Apply` or `Rollback` acknowledges (`reactor_filter_events.go::onFilterDefinitionChanged`, using the lock-free `r.publishedPeers()` slice per the 2026-11-30 ruling).
3. **Pre-policy Adj-RIB-Out storage & replay denial withdrawal** (`rib_sent_input.go`, `rib_replay_input.go::stampReplayInput`/`replayRequestMeta`, `session_write.go::writeUpdateGated` -> `writeHeldReplayDenialWithdrawal`): `bgp-rib` retains pre-policy export inputs (`InputKind`/`InputHandle`, fail-closed on `ribOutInputUnrecorded`), and held replays (`adjOutExpected`) withdraw denied routes on the wire.

What remains broken on HEAD:

1. **Non-`final` export chain edits never reconcile previously advertised routes:** `peer_settings_apply.go:670-672` invokes `reconcileExportFinalKinds` only when `finalChanged.local || finalChanged.learned` is true. Editing `export { filters [...] }` (adding, removing, or reordering filters), editing a built-in `next-hop:*` step, editing an in-process compiled condition (`prefix-list`, `as-path-list`, `as-path-length`, `community-match`, `reject-asn`, `match`), or editing `bgp { defaults { attribute } }` changes `ExportPolicy` without flipping `final`, so previously advertised routes keep their old attributes or acceptance until the source sends a new UPDATE, a ROUTE-REFRESH arrives, or the session resets.
2. **External egress filter plugin definition edits never reconcile previously advertised routes:** editing `filter_community` (`community` definitions, per-peer `egress` tag/strip/scrub, or RFC 7999 `blackhole` agreement), `filter_modify`, `filter_remove_private_as`, `filter_family`, `role` (`export` or `upstream-asn`), or a third-party external filter plugin's config currently only advances the peer's refresh watermark (`onFilterDefinitionChanged`) and emits zero re-advertisements or withdrawals. Note: `bgp-filter-irr` is import-only (`Direction: sdk.FilterImport`) and is outside egress scope.
3. **Commit-boundary safety without breaking AC-8 watermarks or the 2026-11-30 lock-free ruling:** watermark advancement MUST remain synchronous during `OnConfigApply` and `OnConfigRollback` (so live traffic written under a rolled-back candidate stays below the watermark), while wire re-advertisement MUST run ONLY after commit (`OnConfigCommitted` / `config-complete(accepted=true)`), asynchronously on a single long-lived coalescing worker, and `onFilterDefinitionChanged` MUST never acquire `r.mu`.
4. **Full route-class coverage:** committed export-policy reconciliation must cover ordinary selected routes (`bgp-rib`), RS/RR received routes (`bgp-adj-rib-in` + FlowSpec), peer-configured local routes (`static`, `default-originate`, registered plugin routes — distinguishing genuine policy denial from fail-closed filter errors), and non-selected non-config-static `LocalOrigin` routes in `bgp-rib` `ribOut` (using HEAD's fail-closed `stampReplayInput` / `replayRequestMeta`).

Goal (Option A, chosen by Thomas on 2026-12-03): on a committed reload that changes any egress rule (whether in a peer's compiled `ExportPolicy`, an in-process filter definition, one of the 5 in-tree egress filter plugins via commit-phase `bgp:filter-definition-changed`, or a third-party external filter plugin emitting `bgp:filter-definition-changed`), enqueue each affected established peer onto one long-lived coalescing reactor worker (never touching `r.mu` in `onFilterDefinitionChanged`), re-evaluate the committed export chain across all four route classes, and send the UPDATEs and withdrawals the difference requires (RFC 4271 Sections 3.1, 9.1.3, and 9.2), with zero session flap, zero emission on rolled-back reloads, preserved synchronous Apply/Rollback watermarks, and zero traffic to unaffected peers. Import re-evaluation is out of scope and belongs to `plan/post-release/features/spec-bgp-filtered-route-storage.md` AC-3.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process split, registration rules
  → Constraint: every cross-boundary hop (`EmitEvent` with declared `Sends`, `OnPeerExportPolicy`, hidden `reconcile-export-local` command, `ReplayRoutesCommand`) must work identically internal and forked over TLS RPC.
- [ ] `ai/doors/bgp-engine.md` - BGP engine boundaries, lock-free filter-definition subscriber, buffer/pool discipline
  → Constraint: reactor never imports any BGP plugin package; `onFilterDefinitionChanged` reads `r.publishedPeers()` and never takes `r.mu` (`docs/architecture/core-design.md:4559`).
- [ ] `ai/doors/bgp-plugins.md` - dual command/send registration (`registry.Registration` and Stage 1 `sdk.Registration`)
  → Constraint: `bgp-rib` declares hidden `request bgp rib reconcile-export-local` in both compiled and Stage 1 `Commands` lists via `commandDecls()`; all 5 egress filter plugins already share `filterapi.DefinitionSends()`.
- [ ] `docs/guide/config-reload.md` - "What Can Change Live" ("Plugin config changed" line 46 and export-final prose line 85)
  → Decision: currently documents next-update-only for arbitrary filter-definition changes; updated in the same change to document committed egress re-advertisement while keeping import next-update-only and synchronous Apply/Rollback watermarks.
- [ ] `docs/architecture/core-design.md` - Section 18a ("BGP Peer Reload: Swap or Restart"), "Policy Filter Chain", and `## Design decisions` (including 2026-11-30 lock-free `onFilterDefinitionChanged` ruling)
  → Decision: `onFilterDefinitionChanged` must never take `r.mu`; Section 18a is updated in the same change for committed egress reconciliation.
- [ ] `docs/guide/bgp-policy.md` - "Policy model" (line 138), "Conditional defaults and stale readvertisement" (lines 294–309), and "Ingress community rules" (lines 612–615 blackhole reload)
  → Decision: lines 138 and 613–615 currently assert next-update-only; updated in the same change.
- [ ] `docs/architecture/api/process-protocol.md` - "Filter Insertion" (line 999), "Engine to Plugin (Callbacks)" (`config-committed`, `config-complete`), and "Export filter definition change" (lines 4028–4078)
  → Constraint: document additive `"phase"` (`"apply"`, `"rollback"`, `"commit"`) and optional `"peers"`/`"groups"` scoping on `bgp:filter-definition-changed`, and update line 999.
- [ ] `docs/architecture/config/transaction-protocol.md` - verify, apply, rollback, `config-committed`, `config-complete`
  → Constraint: watermark notices stay on `Apply`/`Rollback`; export re-advertisement triggers strictly from `OnConfigCommitted` / `config-complete(accepted=true)`.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - `selectedDispatch` reoffer and `ribOut` pre-policy storage (`rib_sent_input.go`, `rib_replay_input.go`)
  → Constraint: `ribOutInputUnrecorded` fails closed under `doctor-bgp-selected-output` and NEVER falls back to post-policy sent `AttrHandle` bytes.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - Sections 3.1, 3.2, 4.3, 9.1.3, and 9.2 (Adj-RIB-Out, replacement UPDATEs, exclusion withdrawals, and duplicate suppression)
  → Constraint: RFC 4271 Section 9.1.3 (`[RFC4271-9.2-3]`) requires withdrawing a previously advertised route that is now excluded from Adj-RIB-Out; Section 3.1/4.3 forbids withdrawing a route never advertised on the connection and makes a replacement UPDATE update attributes in place; Section 9.2 (`[RFC4271-9.2-1]`) suppresses unchanged local re-advertisements.
- [ ] `standards/rfc/short/rfc7911.md` - ADD-PATH per-path identification
  → Constraint: each advertised `(prefix, egress path id)` is re-evaluated and updated or withdrawn independently on ADD-PATH destinations.
- [ ] `standards/rfc/short/rfc7947.md` - Route Server selective forwarding and multi-source Decision Process
  → Constraint: contested prefixes on an RS destination without ADD-PATH route through `oweAnnouncement` / `owesWithdrawal` recovery election so a losing source never overwrites the winner.
- [ ] `standards/rfc/short/rfc9234.md` - BGP Roles and OTC egress procedures
  → Constraint: `bgp-role` already uses `filterapi.DefinitionPublisher`; wiring its `OnConfigCommitted` to `Committed(ctx)` reconciles destination peers carrying `bgp-role:otc-egress` / `bgp-role:upstream-asn` on committed role edits while keeping learned roles intact.

**Key insights:**
- All 5 in-tree egress filter plugins (`filter_community`, `filter_family`, `filter_modify`, `filter_remove_private_as`, `role`) ALREADY use `filterapi.DefinitionSends()` and `filterapi.NewDefinitionPublisher(...)` to emit `bgp:filter-definition-changed` synchronously on `Apply` and `Rollback` (`internal/component/bgp/filterapi/definition_notice.go:1-155`). Extending `DefinitionPublisher` with `phase: "apply"` / `"rollback"` on `Publish` and a `Committed(ctx)` method emitting `phase: "commit"` from `OnConfigCommitted` preserves AC-8 watermarks, preserves `DefinitionPublisher` rollback-on-emit-failure, adds zero new bus event types, and keeps third-party plugins emitting bare `{"refs":[...]}` working out of the box.
- `Reactor.onFilterDefinitionChanged` (`reactor_filter_events.go:60-77`) reads `r.publishedPeers()` without `r.mu` (2026-11-30 ruling, `core-design.md:4559`). Adding non-blocking enqueue onto `exportReconcileWorker` (which has its own mutex `exportReconcile.mu`, never `r.mu`) preserves lock-freedom completely.
- Export `final` reconciliation (`policy_reload.go`, `policy_final_kinds.go`, `server/export_policy_event.go`, `rib/rib_selected_policy.go`) ALREADY solves ordinary selected reoffer (`ReasonExportPolicyAll`), RS/RR stored-route replay (`RelayStoredRoute` using `authority = adjOutForwarded` with `InitialUpdate: true`), and the `beginPolicyReplay` / `flushPolicyReplay` live-update fence.
- `configCommittedTimeout` is 5 seconds (`internal/component/plugin/server/config_tx_bridge.go:816`), so full-table re-advertisement MUST NOT block `OnConfigCommitted`; it runs asynchronously on one long-lived coalescing worker on `Reactor` (started in `StartWithContext`, stopped and joined in `Stop`/`Wait`).
- `bgp-rib` ALREADY stores fail-closed pre-policy inputs (`ribOutEntry.InputKind`/`InputHandle` in `ribout_entry.go` / `rib_sent_input.go`, replayed via `stampReplayInput` / `replayRequestMeta` in `rib_replay_input.go`), and `session_write.go:648-654` (`writeHeldReplayDenialWithdrawal`) ALREADY withdraws denied held `adjOutExpected` replays; `egress_inject_filter.go::exportFilterFromFacts` currently collapses fail-closed `res.failed` and clean reject `!res.accept && !res.failed` into one `suppress bool` and needs an explicit `failed bool` so fail-closed never withdraws held configured or replayed routes.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/filterapi/definition_notice.go` - `DefinitionSends` (`:36-38`), `NotifyDefinitionsChanged` (`:69-85`), `DefinitionPublisher.Publish` (`:132-155`) emits `bgp:filter-definition-changed` synchronously on `Apply` and `Rollback` with rollback-on-emit-failure and `d.owed` retry.
- [ ] `internal/core/bgp/events/events.go` - `FilterDefinitionChanged` (`:36-44`) currently carries `Refs []string` only (no `Phase`, `Peers`, or `Groups`).
- [ ] `internal/component/bgp/reactor/reactor_filter_events.go` - `onFilterDefinitionChanged` (`:60-77`) reads `r.publishedPeers()` (no `r.mu`) and calls `peer.noteFilterDefinitionsChanged(refs)` to bump `exportGeneration`/`exportPolicyFrom` without enqueuing reconciliation.
- [ ] `internal/component/bgp/reactor/policy_reload.go` - `reconcileExportFinalKinds` (`:36-239`), `drainReceiveStore` (`:258`), `beginPolicyReplay` (`:276`), `endPolicyReplay` (`:284`), `flushPolicyReplay` (`:292`), `policyReplayOwners` (`:334`) reconcile `final` flips only.
- [ ] `internal/component/bgp/reactor/policy_final_kinds.go` - `ordinarySelectedExport` (`:41-44`), `reconcileSelectedExport` (`:53-98`) deliver `OnPeerExportPolicy(ctx, &peer, owner, includeLocal)` to the exact live selecting process.
- [ ] `internal/component/bgp/reactor/peer_settings_apply.go` - `applyHotSwappableSettingsWithGraphDiff` (`:487-684`) swaps `ExportPolicy` in place for static and dynamic peers, calls `noteExportPolicyChangeLocked()` (`:604-607`), and calls `reconcileExportFinalKinds(finalChanged)` ONLY when `finalChanged.local || finalChanged.learned` (`:670-672`).
- [ ] `internal/component/bgp/reactor/peer_static_wire.go` - `sendStaticRoutes` (`:51`), `deliverStaticRouteDelta` (`:238`), `withdrawStaticRoutes` (`:306`), `configuredRecipeEpoch` (`:251`), `configuredStaticRecipeForKey` (`:516-563`) track static routes under `p.staticMu` with no export-policy re-evaluation helper.
- [ ] `internal/component/bgp/reactor/session_write.go` - `writeUpdateGated` (`:630-655`) already calls `writeHeldReplayDenialWithdrawal` (`replay_transition.go:237`) on `suppress && s.isHeldReplay()`, but returns `nil` on `suppress` for configured local routes (`!s.isHeldReplay()`).
- [ ] `internal/component/bgp/reactor/egress_inject_filter.go` - `exportFilterFromFacts` (`:86-214`) collapses both `!res.accept && !res.failed` and `res.failed == true` into `return true, nil, nil` (`:127`).
- [ ] `internal/component/bgp/reactor/session_ownership.go` - `adjOutForwarded` (`:444-481`), `adjOutExpected` (`:482-537`), `ownRouteWithdrawal` (`:644-658`, sparing received and RIB-selected routes), `holdsLocal` (`:661-719`, suppressing unchanged local routes only when `!metaReplayKind(w.session.sentMeta).IsReplay()`).
- [ ] `internal/component/bgp/reactor/reactor_api_forward.go` (`:1466`) and `reactor_api_relay.go` (`:376`) - `RelayStoredRoute` sets `authority = adjOutForwarded` and `initialUpdate = routes[i].InitialUpdate`.
- [ ] `internal/component/bgp/plugin/register.go` (`:427-563`) and `operation.go` (`:129-157`) - BGP registers `OnConfigVerify`/`OnConfigApply`/`OnConfigRollback`/`OnConfigOperation*`/`OnConfigComplete` (no `OnConfigCommitted` yet).
- [ ] `internal/component/bgp/plugins/{filter_community,filter_modify,filter_remove_private_as,filter_family,role}/*` - all 5 egress filter plugins already declare `filterapi.DefinitionSends()` and use `filterapi.NewDefinitionPublisher` inside `ConfigTx`; `role` already registers `OnConfigCommitted` for `pruneLearnedRoles()`; `filter_community`'s `changedCommunityExports` currently returns filter names without peer/group scoping.
- [ ] `internal/component/bgp/plugins/filter_irr/{register.go,filter_irr.go}` - confirmed import-only (`Direction: sdk.FilterImport` at `:964-971`, tested at `filter_definition_event_registration_test.go:460` to emit zero notices).
- [ ] `internal/component/bgp/plugins/rib/{ribout_entry.go,rib_sent_input.go,rib_replay_input.go,rib_replay.go,rib_selected_policy.go,rib_selected_dispatch.go,rib_commands.go,rib.go}` - `selectedDispatch` already handles `ReasonExportPolicyAll`; `ribOutEntry` stores fail-closed pre-policy input (`InputKind`/`InputHandle`, replayed via `stampReplayInput`/`replayRequestMeta`, refusing `ribOutInputUnrecorded`); `rib_commands.go` registers hidden commands via `registerCommand` + `commandDecls()`.
- [ ] `internal/component/plugin/server/config_tx_bridge.go` (`:816`) - `configCommittedTimeout = 5 * time.Second`.
- [ ] `test/reload/{bgp-filter-export-reload-next-update-only.ci,bgp-role-export-reload.ci,bgp-filter-community-reload.ci}` - all three encode the old next-update-only expectation (`bgp-role-export-reload.ci:97` rejects U1 re-advertisement; `bgp-filter-community-reload.ci:58` expects `10.0.1.0/24` at `seq=2`).

**Behavior to preserve:**
- Synchronous `OnConfigApply` and `OnConfigRollback` watermark advancement via `bgp:filter-definition-changed` (AC-8 of `spec-bgp-refresh-reapplies-export-policy`) and `DefinitionPublisher`'s rollback-on-emit-failure stay intact.
- `Reactor.onFilterDefinitionChanged` reads `r.publishedPeers()` and NEVER acquires `r.mu` (2026-11-30 ruling).
- Export `final` transition reconciliation (`reconcileExportFinalKinds`, including rollback on apply failure and refusal when RS/RR final restoration lacks `bgp-adj-rib-in`) stays intact.
- Sessions never restart for export policy or filter-definition edits.
- A rolled-back or refused reload transaction sends zero re-advertisements and zero withdrawals.
- An unaffected peer (whose `ExportPolicy` did not change and does not match any changed external filter ref/scope) receives zero UPDATEs and zero withdrawals.
- A fail-closed filter error (`res.failed == true`) during reconciliation never withdraws a currently advertised route.
- `ribOutInputUnrecorded` fails closed under `doctor-bgp-selected-output` and never falls back to post-policy `AttrHandle` bytes.
- Third-party external filter plugins emitting bare `{"refs":[...]}` (empty `phase`, omitted `peers`/`groups`) match all peers referencing those refs, advance their watermarks, and enqueue reconciliation.
- `bgp-filter-irr` remains import-only and emits zero `bgp:filter-definition-changed` notices.

**Behavior to change:**
- Committed reloads that change any egress rule (peer `ExportPolicy` chain/condition/next-hop/defaults change, or one of the 5 in-tree egress filter plugins, or a third-party external filter plugin) reconcile previously advertised and eligible routes for each affected established peer asynchronously on one long-lived coalescing `Reactor` worker without waiting for a new source UPDATE.
- `filterapi.DefinitionPublisher` emits `phase: "apply"` / `"rollback"` synchronously inside `Publish` (watermark-only, zero wire reconciliation), records pending committed changes across tentative `Apply` (discarded on `Rollback`), and emits `phase: "commit"` (with optional `"peers"`/`"groups"` scope for `filter_community`) from `Committed(ctx)` wired to `OnConfigCommitted` in all 5 egress filter plugins (`filter_community`, `filter_modify`, `filter_remove_private_as`, `filter_family`, `role`).
- Configured local routes (`static`, `default-originate`, registered plugin routes) re-evaluate under the new export policy: modified routes re-advertise, unchanged routes are suppressed by `adjOut` signature equality, genuine policy denials (`!res.failed`) withdraw held local slots under `ownRouteWithdrawal`, and fail-closed filter errors (`res.failed == true`) leave existing advertisements untouched.
- Non-selected, non-config-static `LocalOrigin` routes in `bgp-rib` `ribOut` reconcile via hidden command `request bgp rib reconcile-export-local` using HEAD's fail-closed `stampReplayInput` / `replayRequestMeta` with `metaKeyReconcile` duplicate suppression for unchanged signatures and `writeHeldReplayDenialWithdrawal` (`adjOutExpected`) on genuine policy denial.
- Update the 3 reload `.ci` tests encoding next-update-only (`bgp-filter-export-reload-next-update-only.ci`, `bgp-role-export-reload.ci`, `bgp-filter-community-reload.ci`) under independent `ze-test-judge` approval, add 2 new reload `.ci` tests + 1 FRR interop scenario, and update all 4 departed documentation pages.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Export `final` reconciliation | `internal/component/bgp/reactor/policy_reload.go` (`reconcileExportFinalKinds`, `policyReplayOwners`, `drainReceiveStore`, `beginPolicyReplay`, `flushPolicyReplay`) | Reconciles `final` flips for ordinary selected destinations, RS/RR stored routes (`bgp-adj-rib-in` + FlowSpec), and configured local routes | Extends: reuses the exact same ordinary-selected reoffer, RS/RR `RelayReplay`/`FlowSpecRoutes`/`RelayStoredRoute` + `beginPolicyReplay`/`flushPolicyReplay` fence, and configured-route paths for non-`final` committed export-policy changes |
| Ordinary selected policy reoffer | `internal/component/bgp/reactor/policy_final_kinds.go` (`reconcileSelectedExport`), `server/export_policy_event.go` (`OnPeerExportPolicy`), `plugins/rib/rib_selected_policy.go` (`reofferExportPolicy`), `rib_selected_dispatch.go` (`reofferAll`), `reactor/selected_flush.go` (`writeSelected`/`retireSelected`) | Reoffers every elected received and local-origin route through `SelectRoutes`, transmitting attribute changes and retiring newly suppressed slots | Extends (reuses unchanged): invoked by `exportReconcileWorker` with `includeLocal=true` (`ReasonExportPolicyAll`) whenever an ordinary selected destination's export policy changes |
| Forwarded & local `adjOut` ownership & election | `internal/component/bgp/reactor/session_ownership.go` (`adjOutWrite.allow`: `adjOutForwarded`, `adjOutExpected`, `ownRouteWithdrawal`, `holdsLocal`) | Overwrites updated announcements, withdraws owned slots on egress reject, suppresses unchanged local routes when `!IsReplay()`, spares received and RIB-selected routes on `ownRouteWithdrawal` | Extends: `holdsLocal` also suppresses unchanged signatures when `metaKeyReconcile` is set on a local `ribOut` replay while preserving normal RFC 2918 forced re-send |
| Export policy comparison & watermark | `internal/component/bgp/reactor/peer_settings_apply.go` (`applyHotSwappableSettingsWithGraphDiff`), `filterapi/policy.go` (`Policy.SameDecisions`), `stale_readvertise_chain.go` (`noteExportPolicyChangeLocked`) | Compares compiled `ExportPolicy` semantically on reload and bumps `exportGeneration` / `exportPolicyFrom` | Extends: records affected static and dynamic peers in a transaction-scoped pending set alongside `noteExportPolicyChangeLocked()`, drained into `exportReconcileWorker` on commit and discarded on rollback |
| External filter definition-changed publisher & lock-free subscriber | `internal/component/bgp/filterapi/definition_notice.go` (`DefinitionSends`, `DefinitionPublisher`), `internal/core/bgp/events/events.go` (`FilterDefinitionChanged`), `internal/component/bgp/reactor/reactor_filter_events.go` (`onFilterDefinitionChanged` reading `r.publishedPeers()`) | All 5 egress filter plugins (`filter_community`, `filter_modify`, `filter_remove_private_as`, `filter_family`, `role`) synchronously emit `bgp:filter-definition-changed` on `Apply`/`Rollback` to raise peer watermarks without taking `r.mu` | Extends: adds additive `phase` (`"apply"`, `"rollback"`, `"commit"`) and optional `peers`/`groups` scoping to `FilterDefinitionChanged`, adds `DefinitionPublisher.Committed(ctx)` called from `OnConfigCommitted` (clearing pending changes on rollback), and enqueues matching peers on `exportReconcileWorker` in `onFilterDefinitionChanged` without touching `r.mu` |
| Pre-policy Adj-RIB-Out storage & held-replay denial withdrawal | `internal/component/bgp/plugins/rib/{ribout_entry.go,rib_sent_input.go,rib_replay_input.go}` (`InputKind`/`InputHandle`, `stampReplayInput`, `replayRequestMeta`), `internal/component/bgp/reactor/{session_write.go,replay_transition.go,egress_inject_filter.go}` (`writeUpdateGated`, `writeHeldReplayDenialWithdrawal`, `exportFilterFromFacts`) | Stores fail-closed pre-policy export inputs in `bgp-rib` and withdraws denied held `adjOutExpected` replays | Extends: hidden `reconcile-export-local` replays non-selected non-config-static `LocalOrigin` entries via `stampReplayInput` + `replayRequestMeta` (fail-closed on `ribOutInputUnrecorded`); `exportFilterFromFacts` surfaces `failed bool` so fail-closed filter errors never withdraw held configured or replayed routes |
| Config transaction commit/complete callbacks | `pkg/plugin/sdk/sdk_callbacks.go` (`OnConfigCommitted`, `OnConfigComplete`), `internal/component/bgp/plugin/operation.go` (`completeBGPTransaction`), `plugins/role/config_tx.go` (`OnConfigCommitted`) | Delivers commit confirmation after all participants applied (and never on rollback) | Extends: all 5 egress filter plugins call `DefinitionPublisher.Committed(ctx)` from `OnConfigCommitted`, and BGP flushes pending export-policy reconciles from `OnConfigCommitted` (section reloads) and `completeBGPTransaction(..., accepted=true)` (operation transactions) |
| Hidden RIB internal plugin commands | `internal/component/bgp/plugins/rib/rib.go` (`commandDecls` with `Hidden: true`), `rib_commands.go` (`registerCommand`), `internal/core/bgp/ribevents/replay.go` | Exposes cross-boundary plugin commands identically internal and forked without polluting operator CLI | Extends: adds hidden `ribevents.ReconcileExportLocalCommand` (`request bgp rib reconcile-export-local`) in `bgp-rib` |
| Static route wire tracking | `internal/component/bgp/reactor/peer_static_wire.go` (`Peer.staticMu`, `Peer.staticWire`, `sendStaticRoutes`) | Serializes static route delivery and records routes that reached the wire | Extends: adds `reconcileStaticRoutes` under `p.staticMu` to re-evaluate configured static routes through `writeUpdateGated` in reconcile mode and update `staticWire.routes` |
| Long-lived coalescing worker pattern | `internal/component/bgp/plugins/rib/rib_selected_dispatch.go`, `internal/component/bgp/reactor/aigp_readvertise.go` | One goroutine per component with mutex-guarded pending map and buffered wake channel, cancelled and joined on stop | Extends (mirrors pattern): one `exportReconcileWorker` on `Reactor` started in `StartWithContext` and stopped/joined in `Stop`/`Wait` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Reach another unit through the boundary that survives a process split:" | agrees | Filter plugins notify the reactor via `EmitEvent` (`bgp:filter-definition-changed`), `bgp-rib` receives `OnPeerExportPolicy` and hidden `reconcile-export-local` over the plugin protocol, and `bgp-adj-rib-in` answers `ReplayRoutesCommand` identically internal and forked |
| `ai/doors/bgp-engine.md` | Boundaries | door covering `internal/component/bgp/{reactor,plugin,filterapi}`, `internal/core/bgp/{events,ribevents}` | "The engine reaches plugin features only through what they register:" | agrees | Reactor names no BGP plugin package; it discovers `bgp-adj-rib-in` via `ribevents.ReplayRoutesCommand`, `bgp-rib` via `ribevents.ReconcileExportLocalCommand` and `selectedOwnerSnapshot()`, and filter plugins via `ExportPolicy.NamesExternalFilter` |
| `ai/doors/bgp-plugins.md` | Boundaries | door covering `internal/component/bgp/plugins/{filter_community,filter_modify,filter_remove_private_as,filter_family,role,rib}` | "A plugin declares its commands twice, and both must agree." | agrees | `bgp-rib` registers hidden `reconcile-export-local` through `commandDecls()` feeding both `registry.Registration.Commands` and Stage 1 `sdk.Registration.Commands`; all 5 egress filter plugins already share `filterapi.DefinitionSends()` |
| `ai/doors/le-tooling.md` | Where it sits | door covering `internal/le/interoplab/bgp`, `test/reload`, `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr` | "Functional `.ci` files live under `test/<suite>/` and run through `./le test <suite>` on the functional runner" | agrees | New reload `.ci` tests live in `test/reload/`, all 3 updated boundary `.ci` tests go through `ze-test-judge`, and the FRR interop scenario lives in `test/interop/scenarios/` |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | `// Design:` and anchors of `reactor/*`, `plugin/*`, `filter_*`, `role/*`; modified by this spec | "Arbitrary filter-definition changes do not generally re-evaluate existing routes." | departs | This spec delivers live reconciliation and re-advertisement of previously advertised routes on committed export-policy and external egress filter-definition changes across all four route classes without restarting sessions; `docs/architecture/core-design.md` Section 18a is updated in the same change |
| `docs/architecture/core-design.md` | Policy Filter Chain | `// Design:` and anchors of `reactor_filter_events.go`, `filterapi/definition_notice.go`; modified by this spec | "the notice schedules no RIB scan and sends no UPDATE: the stale routes re-judge whole-chain on their next pass." | departs | Synchronous `apply`/`rollback` notices continue scheduling no RIB scan and sending no UPDATE (watermark-only), while commit-phase (and empty-phase) notices enqueue affected established peers onto `exportReconcileWorker` to reconcile and send UPDATEs/withdrawals; `docs/architecture/core-design.md` Policy Filter Chain is updated in the same change |
| `docs/guide/config-reload.md` | What Can Change Live | guide page modified by this spec | "a route already sent to a peer is not sent again by the edit itself, which starts no general resend." | departs | This spec triggers committed egress reconciliation on affected established peers for export filter and policy edits while keeping synchronous Apply/Rollback watermarks and import next-update-only behavior; `docs/guide/config-reload.md` line 46 and line 85 ("This does not re-evaluate existing routes for arbitrary filter-definition changes.") are updated in the same change |
| `docs/guide/bgp-policy.md` | Policy model | guide page modified by this spec | "Arbitrary filter-definition changes do not generally re-evaluate existing routes." | departs | Committed egress policy and filter-definition edits now re-evaluate and reconcile previously advertised routes on affected peers; `docs/guide/bgp-policy.md` line 138 is updated in the same change |
| `docs/guide/bgp-policy.md` | Ingress community rules | guide page modified by this spec | "A reload that changes a `blackhole` container takes effect on the next UPDATE of the route; it does not re-judge what a peer already holds." | departs | Committed reloads editing a peer's RFC 7999 `blackhole` container emit peer-scoped `bgp:filter-definition-changed` (`phase: "commit"`) from `filter_community` and re-judge what that peer already holds; `docs/guide/bgp-policy.md` lines 613–615 are updated in the same change |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | anchors of `reactor/*`, `plugin/*`, `rib/*`; modified by this spec | "Arbitrary filter-definition changes do not generally re-evaluate existing routes." | departs | Committed egress filter-definition edits now reconcile affected peers via commit-phase `bgp:filter-definition-changed` and `exportReconcileWorker`; `docs/architecture/api/process-protocol.md` line 999 is updated in the same change |
| `docs/architecture/api/process-protocol.md` | Export filter definition change | anchors of `reactor_filter_events.go`, `filterapi/definition_notice.go`; modified by this spec | "The notice starts no RIB scan and sends no UPDATE." | departs | `apply`/`rollback` notices remain watermark-only (starting no RIB scan and sending no UPDATE), while commit-phase notices emitted from `config-committed` (and legacy empty-phase notices) enqueue affected peers onto `exportReconcileWorker`; `docs/architecture/api/process-protocol.md` Export filter definition change is updated in the same change |
| `docs/architecture/api/architecture.md` | Data Flow: Config to Delivery | anchors of `reactor_filter_events.go`, `policy_reload.go`, `policy_final_kinds.go`; modified by this spec | "A filter-definition change re-evaluates no existing route by itself." | departs | Committed egress filter-definition changes now trigger asynchronous reconciliation on affected established peers after `config-committed` while preserving synchronous Apply/Rollback watermarks; `docs/architecture/api/architecture.md` Data Flow: Config to Delivery is updated in the same change |
| `docs/architecture/api/architecture.md` | RIB Ownership | `// Design:` of `internal/core/bgp/ribevents/replay.go` and anchors of `reactor/*`, `plugin/*` | "**API programs own all RIB data and logic.** The engine is a minimal BGP speaker." | agrees | The engine holds no RIB or received-route store; reconciliation queries `bgp-rib` (`OnPeerExportPolicy` and hidden `reconcile-export-local`) and `bgp-adj-rib-in` (`ReplayRoutesCommand`) across the plugin boundary |
| `docs/architecture/config/transaction-protocol.md` | Completion | `// Design:` of `role/config_tx.go` and anchors of `reactor/*`, `plugin/*` | "All plugins applied" | agrees | Watermark advancement stays synchronous during `Apply`/`Rollback` (preserving AC-8), while wire re-advertisement triggers strictly after all participants applied and committed (`OnConfigCommitted` / `config-complete(accepted=true)`) and discards pending sets on rollback |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | `// Design:` of `rib/*` and anchors of `reactor/*`, `ribevents/*` | "Each explicitly admitted destination Session has one long-lived worker and at most one final-writer batch in flight." | agrees | Ordinary selected destinations reconcile through `selectedDispatch`'s existing long-lived destination worker via `ReasonExportPolicyAll`; non-selected local `ribOut` entries replay via hidden `reconcile-export-local` using fail-closed `stampReplayInput` without duplicating selected output |
| `docs/architecture/update-building.md` | One final ownership and duplicate boundary | `// Design:` of `session_ownership.go` and anchors of `reactor/*`, `rib/*` | "The writer checks the captured session and source-policy admission under its socket lock; a retained source uses its captured facts, never a replacement session's OPEN or encoding context." | agrees | Reconciled selected, forwarded, configured, and local `ribOut` writes all pass through the existing `adjOut` ownership boundary and captured session checks |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | `// Design:` of `internal/le/interoplab/bgp` | "A scenario directory carries only declarative inputs its runner reads: `ze.conf` plus the peer configuration and argument files that topology needs. Assertions never live there. They are typed Go checkers under `internal/le/interoplab/`: BGP builds its registry from `scenarioOperations` in `internal/le/interoplab/bgp/checkers.go`" | agrees | `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/` carries only declarative Ze and FRR configs, and assertions live in a typed Go checker registered in `internal/le/interoplab/bgp` |
| `docs/plugin-development/handlers.md` | EmitEvent | modified by this spec | "The BGP reactor then re-judges, on their next reoffer, the routes it sent through that filter." | departs | `docs/plugin-development/handlers.md` currently instructs third-party filter plugins to emit bare `{"refs":[...]}` from `OnConfigApply`/`OnConfigRollback` for next-reoffer re-judging only; updated in the same change to document `phase: "apply"` / `"rollback"` (watermark-only in Apply/Rollback) and `phase: "commit"` with optional `"peers"`/`"groups"` (reconciliation in `OnConfigCommitted`), noting that empty `phase` triggers immediate commit-equivalent reconciliation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No kernel/VPP data-plane configuration or commit validation rule is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | No backend mismatch verdict is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set`" | agrees | No VPP firewall verifier or YANG backend annotation is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No data-plane selector or backend registration name is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | Editing a peer's export chain next-hop step changes `Policy.SameDecisions` and triggers export reconciliation without introducing any session-level knob |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Both next-hop authoring forms reconcile live on committed reloads (built-in via `SameDecisions`, `modify` via commit-phase `bgp:filter-definition-changed`) |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Built-in `next-hop:*` steps remain compiled in `policychain.Chain` and trigger reconciliation when edited via `Policy.SameDecisions` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address)" | agrees | Reconciled routes re-evaluate from pre-policy input, preserving exact raw-override next-hop provenance folding |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }`" | agrees | IPv4 and IPv6/MP_REACH next-hop handling and import-chain refusals are preserved unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Originated vs forwarded next-hop behavior stays unchanged during reconciliation |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | No change to implied-filter insertion or `\| implied` display |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | No daemon startup refusal is introduced; reload transaction refusal semantics stay intact and rolled-back reloads emit zero re-advertisements |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No kernel/VPP startup or commit gate behavior is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No essential-service boot-holding behavior is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | No mandatory-plugin boot failure handling is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | `onFilterDefinitionChanged` continues loading `r.publishedPeers()`, taking only each peer's `p.mu` and `exportReconcile.mu` (never `r.mu`) to enqueue matching peers onto `exportReconcileWorker` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members" | agrees | No incomplete peer definition handling is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | Export-policy edits stay live-applicable and keep established BGP sessions up while reconciling routes in place |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Preserves `flowspec-redirect-next-hop` opt-in gating unchanged during FlowSpec reconciliation |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | Reconciling local `ribOut` entries preserves owner/revision on unchanged permit, withdraws and ends the held sent receipt on genuine policy denial, and uses existing ownership fences |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No refusal-class accounting is altered |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | No RIB dependency loading is altered |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line" | agrees | No change to `\| implied` config rendering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | All 5 egress filter plugins already declare `filterapi.DefinitionSends()`, and `bgp-rib` registers hidden `request bgp rib reconcile-export-local` in both `Commands` lists |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | No change to `send > to` bus routing semantics |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant." | agrees | No change to `receive > from` bus filtering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | No change to bus allow-list enforcement |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | No change to bus filter compilation or disagreement refusal |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | No exclusive-role arbitration added on the bus; `reconcile-export-local` limits itself to non-selected, non-config-static `LocalOrigin` entries |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No change to bus defaults display |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | No gNMI listener behavior is touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | All 5 egress filter plugins already declare `filterapi.DefinitionSends()` (`bgp:filter-definition-changed`) so `bus_op_gate.go` authorizes both apply/rollback and commit emissions |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | `OnPeerExportPolicy` and `bgp:filter-definition-changed` travel over existing lossless delivery; coalescing happens on `exportReconcileWorker` without dropping notifications |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | No optional-plugin boot handling is altered |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No operator CLI command path or pipe grammar is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operations or generic overrides are added or changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | No GR restart marker reservation behavior is altered |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP bridge behavior is altered |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | No ExaBGP wire framing is altered |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | External filter plugins declare `Sends: [{Message: "bgp:filter-definition-changed"}]` purely in Stage 1 declaration mode without starting their run loop |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | No flap dampening is introduced |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | `exportReconcileWorker` follows the same coalescing principle: the first committed reload reconciles immediately and overlapping reloads coalesce into at most one trailing re-pass per peer |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | Interface/neighbor link-event family re-advertisement is unchanged |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | Link-scope publication ordering is unchanged |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | No GR configuration schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | No YANG cache changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | No YANG cache generation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No CLI/editor keybinding changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | New `bgp-export-policy-reload-readvertise-frr` scenario declares no unrelated kernel capabilities |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | No historical ExaBGP interop changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | No VPN helper startup changes |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "A reload that changes the certificate a serving hub's managed listener presents installs it on the running listener at that reload" | agrees | No hub managed-listener certificate reload behavior is altered |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”." | agrees | No fleet web Config tab provisioning behavior is altered |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **Config reload changing a peer's compiled `ExportPolicy`:** SIGHUP or CLI/API `commit` -> `bgp` plugin `OnConfigOperationApply` (`applyHotSwappableSettingsWithGraphDiff` for static and dynamic peers) -> `OnConfigComplete(accepted=true)`, or `OnConfigApply` -> `OnConfigCommitted` for section reloads.
- **Config reload changing an external egress filter plugin's definition:** `filter_community`, `filter_modify`, `filter_remove_private_as`, `filter_family`, `role` -> `DefinitionPublisher.Publish` during `OnConfigApply`/`OnConfigRollback` (`phase: "apply"` / `"rollback"`, synchronous watermark-only) -> `DefinitionPublisher.Committed(ctx)` during `OnConfigCommitted` (`phase: "commit"`, with optional `"peers"`/`"groups"` scoping for `filter_community`). Third-party external filter plugins emit `bgp:filter-definition-changed` with empty `phase` (triggers both watermark advance and async reconciliation).

### Transformation Path
1. **Tentative apply / rollback (watermarks advance synchronously; zero wire re-advertisement):**
   - In `bgp`: `applyHotSwappableSettingsWithGraphDiff` swaps `ExportPolicy`, bumps `noteExportPolicyChangeLocked()`, refreshes forward facts, and runs existing `reconcileExportFinalKinds` if `final` flipped. When `!exportBefore.SameDecisions(p.settings.ExportPolicy)` and non-`final` rules changed (or at least one route kind remains eligible), BGP records `p` in `r.pendingExportReconcile[txID]` (or the section-reload bucket). On rollback, the pending set is discarded.
   - In each of the 5 in-tree egress filter plugins (`filter_community`, `filter_modify`, `filter_remove_private_as`, `filter_family`, `role`): `DefinitionPublisher.Publish` installs the candidate snapshot and emits `bgp:filter-definition-changed` with `phase: "apply"` (or `"rollback"` on restore) synchronously, preserving AC-8 watermark safety and rollback-on-emit-failure. `DefinitionPublisher` records the tentative changed refs (and optional `peers`/`groups` scopes for `filter_community`) for commit, and clears them on rollback.
2. **Commit notification (all participants now hold the committed config; zero `r.mu` on subscriber path):**
   - For operation transactions, `completeBGPTransaction(..., accepted=true)` calls `CompleteSourcePolicyTx` -> drains `r.pendingExportReconcile[txID]` and calls `r.enqueueExportReconcile(peers)`. For section reloads, `bgp`'s `OnConfigCommitted` drains the section bucket and calls `r.enqueueExportReconcile(peers)`.
   - Each of the 5 egress filter plugins' `OnConfigCommitted` calls `DefinitionPublisher.Committed(ctx)`, draining its pending changed refs/scopes and emitting `bgp:filter-definition-changed` with `phase: "commit"`.
   - `Reactor.onFilterDefinitionChanged` parses `notice.Refs` (`<plugin>:<filter>`), `notice.Phase`, and optional `notice.Peers` / `notice.Groups`. It loads `r.publishedPeers()` (NEVER acquiring `r.mu`, obeying the 2026-11-30 ruling!):
     - On `phase == "apply"` or `"rollback"`: advances watermarks only (`noteFilterDefinitionsChanged`), schedules zero reconciliation.
     - On `phase == "commit"`: collects every established peer matching `refs` (and optional `peers`/`groups` when non-empty) under `p.mu` and calls `r.enqueueExportReconcile(matchingPeers)`.
     - On `phase == ""` (third-party external filter plugin): advances watermarks AND calls `r.enqueueExportReconcile(matchingPeers)`.
3. **Coalesced asynchronous execution (`exportReconcileWorker`):**
   - `enqueueExportReconcile` inserts each peer into `r.exportReconcile.pending` under `r.exportReconcile.mu` (never `r.mu`) and performs a non-blocking send on `r.exportReconcile.wake` (buffered 1). Neither `OnConfigCommitted` nor `OnConfigComplete` blocks waiting for full-table wire I/O (respecting `configCommittedTimeout = 5s`).
   - The single long-lived worker goroutine dequeues one peer at a time with a bounded context derived from `r.ctx` and cancelled if the peer's session closes. If a second commit (or combined BGP + filter-plugin commit) marks the same peer while it is reconciling, the peer stays in `pending` and runs at most one trailing re-pass after the active pass finishes.
4. **Per-peer route reconciliation (`reconcilePeerExportPolicy`):**
   - Verifies `p.State() == PeerStateEstablished` and captures `session := p.currentSession()`.
   - **(a) Peer-configured local routes:** under `p.staticMu`, runs `reconcileStaticRoutes`, `sendDefaultOriginateRoutes`, and `sendPluginRoutesVia` with reconcile mode active in `writeUpdateGated`: modified attributes emit replacement UPDATEs, unchanged routes are suppressed by `adjOut` signature equality, genuine policy denials (`!failed`, surfaced explicitly by `exportFilterFromFacts`) synthesize bare withdrawals under `ownRouteWithdrawal` (sparing received and RIB-selected routes), and fail-closed filter errors (`failed == true`) leave existing advertisements untouched. `p.staticWire.routes` updates to the surviving set.
   - **(b) Ordinary selected destinations (`p.ordinarySelectedExport() == true`):** calls `p.reconcileSelectedExport(ctx, session, true)` -> delivers `ReasonExportPolicyAll` to the exact live selecting process (`bgp-rib`) -> `selectedDispatch` reoffers every elected received and local-origin key via `SelectRoutes` -> `stageSelected` runs the new export chain over original pre-policy routes -> `writeSelected` writes updated UPDATEs and `retireSelected` withdraws newly rejected slots.
   - **(c) Explicit RS / RR / non-selected destinations (`!p.ordinarySelectedExport()`):** resolves `owners := p.policyReplayOwners()`. If `receiveStore` (`ribevents.ReplayRoutesCommand`) is registered, drains it (`drainReceiveStore`), raises `beginPolicyReplay(session)`, replays ordinary routes via `ribevents.RelayReplay` -> `RelayStoredRoute` (`InitialUpdate: true`, `authority: adjOutForwarded`) and FlowSpec routes via `ribevents.FlowSpecRoutes()` -> `RelayStoredRoute`, then runs `flushPolicyReplay(ctx, session)` and `endPolicyReplay()`. If `receiveStore == nil` for negotiated ordinary families, reconciles FlowSpec routes and logs a structured WARN naming the peer, why ordinary received routes could not be re-evaluated, and the exact `bus { endpoint adj-rib-in { internal bgp-adj-rib-in; } }` fix when `p.adjOut` holds source-owned ordinary routes.
   - **(d) Non-selected, non-config-static local/API routes in `bgp-rib` `ribOut`:** if `ribevents.ReconcileExportLocalCommand` is registered, dispatches it via `Dispatcher().ForwardToPlugin` for `(p.addrString, p.sourceOwner, session.initialReplay.Load())`. `bgp-rib` replays ONLY `entry.LocalOrigin && !entry.ConfigStatic && entry.DestinationSession == session` entries not owned by `selectedDispatch`, stamping pre-policy inputs via HEAD's `stampReplayInput` + `replayRequestMeta` (failing closed under `doctor-bgp-selected-output` if `InputKind == ribOutInputUnrecorded`, NEVER falling back to post-policy `AttrHandle`) with `metaKeyReconcile: true` and `SentOwnerMessageMeta`. `writeUpdateGated` evaluates the new export chain once, suppresses unchanged signatures (`adjOutWrite.allow` `holdsLocal`), writes changed attributes, withdraws genuine policy denials via `writeHeldReplayDenialWithdrawal` (`adjOutExpected`), and preserves routes on fail-closed filter errors (`failed == true`).

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Filter plugin ↔ Engine (`bgp:filter-definition-changed`) | `sdk.Plugin.EmitEvent` (DirectBridge internal, `emit-event` RPC forked), authorized by existing `filterapi.DefinitionSends()` dual `Sends` declaration | Yes: proven by `TestDefinitionPublisherCommitAndRollback`, `TestFilterCommunityEmitsScopedOnCommitOnly`, `TestRoleFilterDefinitionCommitAndRollback`, and `test/reload/bgp-filter-export-reload-readvertise.ci` |
| Engine ↔ Selecting RIB (`OnPeerExportPolicy`) | Existing `ReasonExportPolicyAll` delivery over structured / JSON transport + `SelectRoutes` RPC | Yes: proven by `TestExportPolicyReloadReconcilesSelectedDestination` and `test/reload/bgp-rib-export-policy-reload-readvertise.ci` |
| Engine ↔ Receive store (`bgp-adj-rib-in`) | Existing `ribevents.ReplayRoutesCommand` via `ForwardToPlugin` + `RelayStoredRoute` | Yes: proven by `TestExportPolicyReloadReconcilesRSRoutes` and `test/reload/bgp-filter-export-reload-readvertise.ci` |
| Engine ↔ RIB (non-selected local `ribOut`) | Hidden plugin command `ribevents.ReconcileExportLocalCommand` via `ForwardToPlugin` + `update-route` with `metaKeyReconcile` and `SentOwnerMessageMeta` | Yes: proven by `TestReconcileExportLocalReplaysOnlyNonSelectedLocal` and `cmd/update` reconcile meta tests |

### Changed-Wire Census

**Search evidence:** scope `internal`, `pkg`, `test`, `docs`. Terms: `EventFilterDefinitionChanged`, `filter-definition-changed`, `DefinitionPublisher`, `onFilterDefinitionChanged`, `ReasonExportPolicyAll`, `ReplayRoutesCommand`, `ReconcileExportLocalCommand`, `metaKeyReplay`, `reconcileExportFinalKinds`, `next-update-only`, `do not generally re-evaluate`, `does not re-evaluate existing routes`. Controls: `internal/component/bgp/filterapi/definition_notice.go::DefinitionPublisher.Publish` (filter-definition writer), `internal/component/bgp/reactor/reactor_filter_events.go::onFilterDefinitionChanged` (filter-definition reader), `internal/component/bgp/server/export_policy_event.go::OnPeerExportPolicy` (selected policy event writer), `internal/component/bgp/plugins/rib/rib_selected_policy.go::consumeExportPolicy` (selected policy event reader), `internal/component/bgp/plugins/rib/rib.go::commandDecls` (hidden RIB command registry), `internal/component/bgp/reactor/session_write.go::writeUpdateGated` (originated UPDATE writer).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Filter definition-changed event (`bgp:filter-definition-changed`) | writer | `internal/component/bgp/filterapi/definition_notice.go` (`DefinitionPublisher.Publish`, `DefinitionPublisher.Committed`), used by `filter_community`, `filter_modify`, `filter_remove_private_as`, `filter_family`, `role`; third-party external filter plugins via Stage 1 `Sends` + `sdk.Plugin.EmitEvent` | Extends `bgpevents.FilterDefinitionChanged` (`{"refs":[...]}`) with additive `"phase"` (`"apply"`, `"rollback"`, `"commit"`) and optional `"peers"`/`"groups"` arrays | Additive backward-compatible extension; `Publish` sends `"apply"`/`"rollback"` (watermark-only), `Committed` sends `"commit"` (reconcile); third-party empty `phase` triggers both; omitted `"peers"`/`"groups"` keep all-matching-peers semantics |
| Filter definition-changed event (`bgp:filter-definition-changed`) | reader | `internal/component/bgp/reactor/reactor_filter_events.go::onFilterDefinitionChanged` | Subscribes to `bgpevents.Namespace` / `bgpevents.EventFilterDefinitionChanged` using lock-free `r.publishedPeers()` | Change: honors `"phase"` and optional `"peers"`/`"groups"`; keeps synchronous watermark bump on `"apply"`/`"rollback"`/`""`, enqueues matching peers onto `exportReconcileWorker` on `"commit"`/`""`, never acquires `r.mu` |
| Hidden RIB command `request bgp rib reconcile-export-local` | writer | `internal/component/bgp/reactor/` (`reconcilePeerExportPolicy` via `Dispatcher().ForwardToPlugin`) | New hidden internal command constant in `internal/core/bgp/ribevents/replay.go::ReconcileExportLocalCommand` | New: passes destination address, peer owner ID, and session ID; skipped cleanly when `bgp-rib` is not loaded |
| Hidden RIB command `request bgp rib reconcile-export-local` | reader | `internal/component/bgp/plugins/rib/` (`reconcileExportLocalCommand`, dual-registered via `registerCommand` and `commandDecls()` with `Hidden: true`) | Same dual-declared hidden-command contract as `flowSpecGateCommand` and `drain-replay` | New: replays only `LocalOrigin && !ConfigStatic` non-selected `ribOut` entries via `stampReplayInput` + `replayRequestMeta` (fail-closed on `ribOutInputUnrecorded`) with `metaKeyReconcile` and `SentOwnerMessageMeta` |
| Replay `update-route` metadata `reconcile` (`metaKeyReconcile`) | writer | `internal/component/bgp/plugins/rib/` (`reconcileExportLocalCommand`) | Travels in existing `rpc.UpdateRouteInput.Meta` map beside `SentOwnerMessageMeta` and `PrePolicyRailMeta` | New additive metadata key; absent on normal RFC 2918 refreshes so normal refreshes continue forcing re-send |
| Replay `update-route` metadata `reconcile` (`metaKeyReconcile`) | reader | `internal/component/bgp/reactor/session_ownership.go::adjOutWrite.allow` (`holdsLocal`) | Reads `w.session.sentMeta` under `writeMu` | New: allows `adjOut` signature duplicate suppression for unchanged local routes during export reconciliation while `writeHeldReplayDenialWithdrawal` withdraws genuine policy denials |
| BGP UPDATE to a peer | writer | `internal/component/bgp/reactor/session_write.go::writeUpdateGated`, `selected_flush.go::writeSelected`/`retireSelected`, `reactor_api_forward.go::forwardUpdateCore` (via `RelayStoredRoute`) | Existing egress writers previously never ran on non-`final` export-policy reloads | Change: committed export-policy reload emits replacement UPDATEs (modified or newly accepted routes) and withdrawals (newly rejected held routes) without session restart |
| BGP UPDATE to a peer | reader | External BGP peer UPDATE receivers, including FRR in `bgp-export-policy-reload-readvertise-frr` and `ze-peer` in `test/reload/{bgp-filter-export-reload-readvertise,bgp-rib-export-policy-reload-readvertise,bgp-filter-export-reload-next-update-only,bgp-role-export-reload,bgp-filter-community-reload}.ci` | Receives BGP UPDATE announcements and withdrawals over TCP | Preserve RFC 4271/7911/7947/9234 wire framing; peer observes updated attributes and withdrawals on reload |

### Integration Points
- `internal/component/bgp/filterapi` (`DefinitionPublisher.Publish` / `Committed`, `ChangedScoped` callback for optional peer/group scoping) and `internal/core/bgp/events` (`FilterDefinitionChanged` additive `Phase`, `Peers`, `Groups`).
- `internal/component/bgp/reactor` (`applyHotSwappableSettingsWithGraphDiff`, `onFilterDefinitionChanged` lock-free `r.publishedPeers()`, `Reactor` `exportReconcileWorker` started in `StartWithContext` and stopped/joined in `Stop`/`Wait`, `reconcilePeerExportPolicy`, `reconcileStaticRoutes`, `exportFilterFromFacts` returning explicit `failed bool`, `writeUpdateGated` reconcile mode, `adjOutWrite.allow` `metaKeyReconcile`).
- `internal/component/bgp/plugin` (`OnConfigCommitted`, `OnConfigRollback`, `completeBGPTransaction` flushing/discarding pending export reconciles).
- `internal/component/bgp/plugins/{filter_community,filter_modify,filter_remove_private_as,filter_family,role}` (wire `OnConfigCommitted` to `DefinitionPublisher.Committed(ctx)`, clear pending state on rollback; `filter_community` populates peer/group scope when edits are peer- or group-scoped).
- `internal/core/bgp/ribevents` & `internal/component/bgp/plugins/rib` (dual-registered hidden `request bgp rib reconcile-export-local` reusing `stampReplayInput` / `replayRequestMeta`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every reconciled route passes through the existing export chain (`SelectRoutes` -> `forwardUpdateSelected`, `RelayStoredRoute` -> `forwardUpdateCore`, or `writeUpdateGated`) and final `adjOut` ownership fence |
| No unintended coupling (components stay isolated) | Yes | Reactor never imports any BGP plugin package; it reaches `bgp-rib` via `OnPeerExportPolicy` / `ribevents.ReconcileExportLocalCommand`, `bgp-adj-rib-in` via `ribevents.ReplayRoutesCommand`, and filter plugins via `bgp:filter-definition-changed` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `DefinitionPublisher`, `r.publishedPeers()`, `reconcileSelectedExport`, `RelayReplay`/`RelayStoredRoute`/`beginPolicyReplay`/`flushPolicyReplay`, `stampReplayInput`/`replayRequestMeta`, `writeHeldReplayDenialWithdrawal`, and `Policy.SameDecisions` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Unchanged local routes allocate no wire UPDATE via `adjOut` signature comparison; `selectedDispatch` borrows immutable captures; `RelayStoredRoute` reuses the recent-update cache and pooled buffers; unaffected peers run zero work |
| Registration over hardcoding, outbound | Yes | `ReconcileExportLocalCommand` registers via `registerCommand`/`commandDecls`; all 5 egress filter plugins opt in via `filterapi.DefinitionSends()` + `EmitEvent("bgp", "filter-definition-changed", ...)` |
| Registration over hardcoding, inbound | Yes | Searched `internal/component/bgp/{reactor,plugin,plugins/rib}` for hardcoded plugin or filter names: zero added; reactor matches peers strictly via `Policy.NamesExternalFilter` and `policyReplayOwners()` / `selectedOwnerSnapshot()` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `spec-bgp-refresh-reapplies-export-policy` landed before this spec and delivered fail-closed pre-policy Adj-RIB-Out storage (`InputKind`/`InputHandle`, `stampReplayInput`), `writeHeldReplayDenialWithdrawal`, `filterapi.DefinitionPublisher` across all 5 egress filter plugins, and lock-free `r.publishedPeers()` in `onFilterDefinitionChanged` | Verified on HEAD (`rib_sent_input.go`, `rib_replay_input.go`, `definition_notice.go`, `reactor_filter_events.go`) | Would require implementing prerequisite storage/event plumbing first | Source-verified on HEAD 2026-12-03 | confirmed |
| A-2 | `RelayStoredRoute` with `InitialUpdate: true` runs under `authority = adjOutForwarded`, so it updates modified attributes, withdraws newly denied held routes, and stays silent on never-advertised denials | Verified on HEAD at `reactor_api_forward.go:1466`, `reactor_api_relay.go:376`, and `session_ownership.go:444-481` | Would silently drop updates/withdrawals if routed to `adjOutInitial` | `TestExportPolicyReloadReconcilesRSRoutes` (`-race` PASS) and `test/reload/bgp-filter-export-reload-readvertise.ci` (80/80 stress-repro + promoted PASS) | confirmed |
| A-3 | `OnConfigCommitted` runs synchronously in `dispatchCommitted` with a 5-second timeout (`config_tx_bridge.go:816`), so enqueuing onto `exportReconcileWorker` must be non-blocking | `internal/component/plugin/server/config_tx_bridge.go:816` | Blocking `OnConfigCommitted` on full-table replay would time out at 5 seconds and trip `CodeDoctorPluginConfigUnapplied` | `TestExportReconcileWorkerCoalesceCancelAndNonBlocking` (`-race` PASS; `enqueueExportReconcile` returns immediately on buffered wake channel while hook blocks) | confirmed |
| A-4 | All 5 egress `filter-update` plugins (`filter_community`, `filter_modify`, `filter_remove_private_as`, `filter_family`, `role`) receive `OnConfigCommitted` on committed reloads and `OnConfigRollback` on aborted reloads | `pkg/plugin/sdk/sdk_callbacks.go`, `internal/component/bgp/plugins/role/config_tx.go` | A plugin not receiving `OnConfigCommitted` would never trigger commit reconciliation | `TestDefinitionPublisherCommitAndRollback`, `TestFilterCommunityEmitsScopedOnCommitOnly`, `TestRoleFilterDefinitionCommitAndRollback`, `TestModifyConfigTxCommitAndRollback`, `TestFamilyConfigTxCommitAndRollback`, `TestRemovePrivateASConfigTxCommitAndRollback`, and `test/reload/bgp-filter-export-reload-readvertise.ci` + `bgp-role-export-reload.ci` + `bgp-rib-export-policy-reload-readvertise.ci` | confirmed |
| A-5 | Re-advertising unchanged forwarded routes on an affected RS/RR or selected peer (for which `adjOut` deliberately holds no forwarded attribute signature) is RFC-compliant and acceptable; unaffected peers receive zero traffic | RFC 4271 Section 3.1 (idempotent replacement) and `adj_rib_out.go:422` (deliberate memory invariant); RFC 4271 Section 9.2 is `SHOULD NOT` | Full-table re-send on affected peer only; mitigated by scoping `"peers"`/`"groups"` on `bgp:filter-definition-changed` and matching only affected peers | `TestExportPolicyReloadUnaffectedPeerSilent` (`-race` PASS) and `test/reload/bgp-filter-export-reload-readvertise.ci` (unaffected peer C stays at `updates-sent:2`) | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Reload rolls back after `OnConfigApply`, leaking re-advertisements from uncommitted candidate rules, OR moving Apply emission off `Apply` breaks AC-8 synchronous watermarks | `TestExportPolicyReloadRollbackEmitsNothing` or `TestFilterDefinitionEventRaisesWatermark` red | Keep `phase: "apply"` / `"rollback"` synchronous inside `DefinitionPublisher.Publish` (watermark-only, zero wire reconciliation) and emit `phase: "commit"` strictly from `OnConfigCommitted`; clear pending commit state on rollback |
| R-2 | `onFilterDefinitionChanged` acquires `r.mu` and re-introduces the 2026-11-30 three-way refresh/reload deadlock | `TestFilterDefinitionEventTakesNoReactorLock` red | Keep reading `r.publishedPeers()`, acquire only per-peer `p.mu` and `exportReconcile.mu` (never `r.mu`), and verify with `TestFilterDefinitionEventTakesNoReactorLock` under `-race` |
| R-3 | Combined BGP chain edit + filter-plugin edit in one commit, or overlapping committed reloads, race or duplicate work on one peer | `go test -race` or duplicate/out-of-order frames | Single long-lived `exportReconcileWorker` coalesces pending peers in a mutex-guarded set; if a peer is re-enqueued while active, it runs at most one trailing re-pass after the active pass finishes |
| R-4 | Peer session drops or restarts while `exportReconcileWorker` is mid-reconciliation | Deadlock, hang on shutdown, or writes leaking to a replacement session | Per-peer reconcile context cancels on `r.ctx.Done()` and session close; every write checks captured `session == p.currentSession()` and `adjOut` session token |
| R-5 | A fail-closed filter error (`res.failed == true`) during reconciliation withdraws valid routes held by the peer (today `exportFilterFromFacts` collapses `res.failed` and clean reject into one `suppress bool`) | Route disappears on simulated plugin error | Surface `failed bool` from `exportFilterFromFacts` / `egressRouteFilter` so `writeUpdateGated` withdraws ONLY on genuine policy reject (`!failed`) and preserves held routes when `failed == true` |
| R-6 | Three existing reload `.ci` tests (`bgp-filter-export-reload-next-update-only.ci`, `bgp-role-export-reload.ci`, `bgp-filter-community-reload.ci`) fail because U1 is now re-advertised on reload | Reload functional suite red | Update all three under independent `ze-test-judge` approval (`ai/META-DECISIONS.md`) and re-validate sibling `test/reload/bgp-filter-*-reload.ci` |
| R-7 | An explicit RS/RR deployment runs without `bgp-adj-rib-in`, so received ordinary routes have no stored pre-policy copy | Operator sees no re-advertisement of received RS routes | Reconcile configured local and FlowSpec routes anyway, and log a structured WARN naming the peer, why ordinary received routes could not be re-evaluated, and the exact `bus { endpoint adj-rib-in { internal bgp-adj-rib-in; } }` fix |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Peers could receive stale or spurious withdrawals on export-policy reload, rolled-back reloads could leak wire updates, AC-8 watermarks could regress, or `onFilterDefinitionChanged` could deadlock on `r.mu` |
| How is it reverted? | Single commit revert restores watermark-only behavior for non-`final` export edits; no YANG schema or persistent state changes |
| Who else touches this path? | `spec-bgp-refresh-reapplies-export-policy` (upstream dependency, closed), `spec-bgp-unowned-stale-withdrawal-origin-fence` (closed), `spec-bgp-filtered-route-storage.md` (import side, separate) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Committed reload editing `community` tag on an RS peer | → | `filter_community` `OnConfigCommitted` -> `DefinitionPublisher.Committed` -> `bgp:filter-definition-changed` (`phase: "commit"`) -> `onFilterDefinitionChanged` (`r.publishedPeers()`) -> `exportReconcileWorker` -> `reconcilePeerExportPolicy` -> `RelayStoredRoute` | `test/reload/bgp-filter-export-reload-readvertise.ci` |
| Committed reload editing export filter chain on an ordinary selected `bgp-rib` peer | → | `applyHotSwappableSettingsWithGraphDiff` -> `completeBGPTransaction` / `OnConfigCommitted` -> `exportReconcileWorker` -> `reconcileSelectedExport` -> `SelectRoutes` | `test/reload/bgp-rib-export-policy-reload-readvertise.ci` |
| Committed reload editing `role { export ... }` on a source peer | → | `role` `OnConfigCommitted` -> `DefinitionPublisher.Committed` (`bgp-role:otc-egress`, `phase: "commit"`) -> `exportReconcileWorker` -> destination peer reconciliation | `TestRoleFilterDefinitionCommitAndRollback`, `test/reload/bgp-role-export-reload.ci` |
| Committed reload editing export filter on a peer with configured static routes | → | `exportReconcileWorker` -> `reconcileStaticRoutes` -> `writeUpdateGated` reconcile mode | `TestExportPolicyReloadReconcilesConfiguredStatic` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A committed reload edits an external egress filter definition (`filter_community` tag/strip/scrub/blackhole, `filter_modify`, `filter_remove_private_as`, `filter_family`, or `role` export/upstream-asn) for an established RS/RR peer with routes already advertised (and `bgp-adj-rib-in` attached) | The affected peer receives updated UPDATEs carrying the new post-policy attributes and withdrawals for routes now rejected by the new rule, without any new UPDATE from the source and without restarting the session; `OnConfigApply`/`OnConfigRollback` synchronous watermarks stay intact and `onFilterDefinitionChanged` takes no `r.mu` | Unchanged received routes on the affected RS/RR peer may be re-advertised idempotently (RFC 4271 §3.1) because `adjOut` intentionally holds no forwarded attribute signatures (`adj_rib_out.go:422`); routes never advertised to the peer produce zero withdrawals |
| AC-2 | A committed reload edits a peer's `ExportPolicy` chain (adding/removing/reordering filters, changing a built-in `next-hop:*` step, or editing an in-process compiled `prefix-list`/`as-path-list`/`as-path-length`/`community-match`/`reject-asn`/`match` or `defaults attribute`) on an established ordinary selected `bgp-rib` peer | The affected peer receives updated UPDATEs for modified or newly accepted routes and withdrawals for newly rejected routes (RFC 4271 §9.1.3) without restarting the session or receiving a new source UPDATE | Unchanged elected routes on the affected peer may be re-advertised idempotently through `SelectRoutes` |
| AC-3 | A committed reload edits an egress rule on a peer holding configured static routes, default-originate routes, or registered plugin routes | Modified configured routes emit replacement UPDATEs, unchanged configured routes are suppressed by `adjOut` signature equality (zero wire frames), newly accepted configured routes are announced, newly rejected held configured routes (`!failed`) are withdrawn under `ownRouteWithdrawal` (sparing received and RIB-selected slots), and `p.staticWire.routes` reflects the surviving advertised set | Fail-closed filter errors (`failed == true`) preserve existing advertisements rather than withdrawing them |
| AC-4 | A committed reload edits an egress rule on a peer holding non-selected, non-config-static `LocalOrigin` routes in `bgp-rib` `ribOut` (internal or forked `bgp-rib`) | `reconcile-export-local` replays only those `LocalOrigin && !ConfigStatic` routes via `stampReplayInput` + `replayRequestMeta` with `metaKeyReconcile`, emitting updated UPDATEs when attributes change, suppressing unchanged signatures (`holdsLocal`), and withdrawing genuine policy denials under `adjOutExpected` | Entries with `InputKind == ribOutInputUnrecorded` fail closed under `doctor-bgp-selected-output` (never falling back to post-policy `AttrHandle`); one-shot API routes sent without `bgp-rib` loaded have no stored copy |
| AC-5 | A reload transaction that modifies an egress rule fails verification or apply and rolls back | Watermarks still advance on Apply/Rollback (preserving AC-8 of `spec-bgp-refresh-reapplies-export-policy`), while neither BGP nor any in-tree filter plugin enqueues reconciliation or emits `phase: "commit"`, and the peer receives zero UPDATEs and zero withdrawals | A third-party external filter plugin that ignores `phase` and emits bare `{"refs":[...]}` (empty `phase`) from tentative `OnConfigApply` is treated as an immediate commit-equivalent trigger; third-party plugins wanting rollback-safe reconciliation emit `phase: "apply"`/`"rollback"` in Apply/Rollback and `phase: "commit"` in `OnConfigCommitted` (documented in `docs/plugin-development/handlers.md`) |
| AC-6 | A committed reload changes an egress rule that affects peer B (via peer-scoped `filter_community` edit or a named filter referenced only by peer B) while peer C is established and does not reference the changed rule or peer scope | Peer B reconciles its advertised routes while peer C receives zero UPDATEs and zero withdrawals | A global filter change affecting a shared un-scoped filter ref (such as `bgp-role:otc-egress` or global `bgp`-level community config) reconciles all peers naming that ref |
| AC-7 | A committed reload edits an egress filter on a dynamic group template with running dynamic peers | Each running dynamic peer whose resolved `ExportPolicy` changed (or matches the changed external filter ref/group) reconciles in place, emitting updated UPDATEs for modified or newly accepted routes and withdrawals for newly rejected routes without session restart | Dynamic peers not yet Established take the new policy on next establishment |
| AC-8 | Two overlapping committed reloads (or a combined BGP chain edit + external filter edit in one commit) target the same peer, or the peer/reactor stops mid-reconciliation | `exportReconcileWorker` coalesces pending work per peer, runs at most one trailing re-pass if re-marked while active, cancels cleanly on session close or `Reactor.Stop`, and never blocks `OnConfigCommitted` beyond enqueue | None |
| AC-9 | A committed reload edits an egress rule on an explicit RS/RR peer with negotiated ordinary families and source-owned ordinary routes in `adjOut`, when `bgp-adj-rib-in` is not loaded | Configured local and FlowSpec routes still reconcile, the daemon stays up and healthy, and a structured WARN is logged naming the peer and the exact `bus { endpoint adj-rib-in { internal bgp-adj-rib-in; } }` fix | Ordinary received routes on that peer cannot be re-evaluated without `bgp-adj-rib-in` and remain until their next source UPDATE or session reset |
| AC-10 | A third-party external filter plugin running forked over TLS RPC declares `{Message: "bgp:filter-definition-changed"}` in Stage 1 `sdk.Registration.Sends` and emits `bgp:filter-definition-changed` (either with `phase: "commit"` or legacy empty `phase`) | The reactor reconciles every established peer whose `ExportPolicy` names that external `<plugin>:<filter>` identically to an in-tree filter plugin (and also advances watermarks when `phase` is empty) | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Edits a community tag on an RS peer and reloads | `config2.conf` -> `ConfigTx` -> `filter_community` `OnConfigCommitted` -> `bgp:filter-definition-changed` (`phase: "commit"`) -> `exportReconcileWorker` -> `RelayStoredRoute` -> Peer B receives U1 with new tag before any new source UPDATE | `test/reload/bgp-filter-export-reload-readvertise.ci`, `test/reload/bgp-filter-export-reload-next-update-only.ci`, `test/reload/bgp-filter-community-reload.ci` |
| 2 | Tightens an export prefix-list or modify rule on a `bgp-rib` peer and reloads | `config2.conf` -> `bgp` `applyHotSwappableSettingsWithGraphDiff` -> `completeBGPTransaction` -> `exportReconcileWorker` -> `reconcileSelectedExport` -> `SelectRoutes` -> peer receives updated attributes and withdrawals of newly denied prefixes without session flap | `test/reload/bgp-rib-export-policy-reload-readvertise.ci`, `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/` |
| 3 | Edits `role { export ... }` on a source peer and reloads | `config2.conf` -> `role` `OnConfigCommitted` -> `bgp:filter-definition-changed` (`bgp-role:otc-egress`, `phase: "commit"`) -> `exportReconcileWorker` -> destination peer receives newly permitted routes and withdrawals of newly denied routes | `TestRoleFilterDefinitionCommitAndRollback`, `test/reload/bgp-role-export-reload.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestDefinitionPublisherCommitAndRollback` | `internal/component/bgp/filterapi/definition_notice_test.go` | AC-1, AC-5: `Publish` emits `phase: "apply"` / `"rollback"` synchronously preserving rollback-on-emit-failure; `Committed` emits `phase: "commit"` once with optional peer/group scope; rollback clears pending commit state | PASS |
| `TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-2, AC-5: operation and section commits enqueue affected peers; rollbacks discard pending set and emit nothing; `apply`/`rollback` notices bump watermarks without enqueuing | PASS |
| `TestExportPolicyReloadReconcilesSelectedDestination` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-2: ordinary selected peer receives `ReasonExportPolicyAll`, emits updated attributes, and withdraws newly rejected routes | PASS |
| `TestExportPolicyReloadReconcilesRSRoutes` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-1, AC-9: RS/RR peer updates modified routes, withdraws held newly rejected routes, stays silent on never-advertised rejections, triggers recovery on contested keys, and logs WARN when `bgp-adj-rib-in` is absent | PASS |
| `TestExportPolicyReloadReconcilesConfiguredStatic` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-3: static/default/plugin routes update on change, suppress when unchanged, withdraw held routes on genuine policy reject (`!failed`), preserve on fail-closed error (`failed == true`), and update `staticWire.routes` | PASS |
| `TestExportPolicyReloadUnaffectedPeerSilent` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-6: peer-scoped/group-scoped `bgp:filter-definition-changed` and single-peer chain edits leave unrelated peers untouched | PASS |
| `TestExportPolicyReloadDynamicGroupTemplate` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-7: dynamic group template export edit reconciles running dynamic peers in place | PASS |
| `TestExportReconcileWorkerCoalesceCancelAndNonBlocking` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-8: single worker coalesces overlapping triggers (including combined BGP + filter-plugin commit), runs one trailing pass on re-mark, cancels cleanly on session close or `Reactor.Stop`, never blocks `OnConfigCommitted`, and `onFilterDefinitionChanged` takes no `r.mu` | PASS |
| `TestExportPolicyReloadExternalFilterEvent` | `internal/component/bgp/reactor/policy_reload_reconcile_test.go` | AC-10: external `<plugin>:<filter>` event (both `phase: "commit"` and empty `phase`) triggers reconciliation for matching peers identically to in-tree filters | PASS |
| `TestReconcileExportLocalReplaysOnlyNonSelectedLocal` | `internal/component/bgp/plugins/rib/rib_reconcile_local_test.go` | AC-4: hidden `reconcile-export-local` replays only `LocalOrigin && !ConfigStatic` non-selected entries via `stampReplayInput` with `metaKeyReconcile`, fails closed on `ribOutInputUnrecorded`, suppresses unchanged signatures, and withdraws genuine policy denials | PASS |
| `TestRoleFilterDefinitionCommitAndRollback` | `internal/component/bgp/plugins/role/filter_event_test.go` | AC-1, AC-5: `bgp-role` emits `phase: "apply"` / `"rollback"` during `Apply`/`Rollback` and `phase: "commit"` on `OnConfigCommitted`, discarding pending commit refs on rollback | PASS |
| `TestFilterCommunityEmitsScopedOnCommitOnly` | `internal/component/bgp/plugins/filter_community/config_tx_test.go` | AC-1, AC-5, AC-6: `filter_community` computes affected refs and optional peer/group scopes, emits `phase: "apply"` / `"rollback"` for watermarks and `phase: "commit"` on `OnConfigCommitted` only | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| N-A (no new numeric config or CLI inputs) | - | - | - | - |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bgp-filter-export-reload-readvertise` | `test/reload/bgp-filter-export-reload-readvertise.ci` | AC-1, AC-6: RS peer B receives re-advertised U1 with edited community `65000:2` and withdrawal when prefix-list rejects, with zero new UPDATE from source A; unaffected peer C receives nothing | PASS (80/80 stress-repro + promoted) |
| `bgp-filter-export-reload-next-update-only` | `test/reload/bgp-filter-export-reload-next-update-only.ci` | AC-1 (updated under `ze-test-judge`): confirms U1 re-advertises with `65000:2` on reload and U2/U3 also carry `65000:2` | PASS |
| `bgp-role-export-reload` | `test/reload/bgp-role-export-reload.ci` | AC-1 (updated under `ze-test-judge`): confirms U1 re-advertises when `role { export ... }` widens on reload while learned roles stay intact | PASS |
| `bgp-filter-community-reload` | `test/reload/bgp-filter-community-reload.ci` | AC-1 (updated under `ze-test-judge`): confirms U1 `10.0.0.0/24` re-advertises with `65000:2` at `seq=2` and U2 `10.0.1.0/24` arrives at `seq=3` | PASS |
| `bgp-rib-export-policy-reload-readvertise` | `test/reload/bgp-rib-export-policy-reload-readvertise.ci` | AC-2, AC-3: ordinary selected `bgp-rib` peer receives updated attributes for learned and static routes and withdraws newly rejected routes on committed reload without session reset | PASS (80/80 stress-repro + promoted) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-export-policy-reload-readvertise-frr` | `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/` | FRR | FRR's `show bgp ipv4 unicast json` observes updated community/MED attributes on an already-advertised route AND route removal when an export filter tightens after a committed Ze reload, while the BGP session uptime stays continuous (no reset); verified RED on revert | PASS (`claude` 3m52s GREEN; revert RED at assertion 6) |

## Subsystems changed
- `internal/core/bgp/events` - add additive `Phase`, `Peers`, and `Groups` fields to `FilterDefinitionChanged`
- `internal/core/bgp/ribevents` - add hidden `ReconcileExportLocalCommand` constant
- `internal/component/bgp/filterapi` - extend `DefinitionPublisher` with `phase: "apply"` / `"rollback"` on `Publish`, pending commit tracking, optional peer/group scope support, and `Committed(ctx)` emitting `phase: "commit"`
- `internal/component/bgp/reactor` - add single long-lived coalescing `exportReconcileWorker`, commit/rollback pending-peer tracking in `applyHotSwappableSettingsWithGraphDiff`, lock-free commit-phase handling in `onFilterDefinitionChanged` (`r.publishedPeers()`), `reconcilePeerExportPolicy` across all four route classes, explicit `failed bool` from `exportFilterFromFacts` for fail-closed safety in `writeUpdateGated` reconcile mode, `reconcileStaticRoutes`, and `metaKeyReconcile` duplicate suppression in `adjOutWrite.allow`
- `internal/component/bgp/plugin` - wire `OnConfigCommitted` and `OnConfigRollback` (section reloads) and `completeBGPTransaction` (operation transactions) to flush/discard pending export reconciles
- `internal/component/bgp/plugins/filter_community` - wire `OnConfigCommitted` to `DefinitionPublisher.Committed(ctx)` with optional peer/group scoping on per-peer/per-group community and blackhole edits
- `internal/component/bgp/plugins/filter_modify` - wire `OnConfigCommitted` to `DefinitionPublisher.Committed(ctx)`
- `internal/component/bgp/plugins/filter_remove_private_as` - wire `OnConfigCommitted` to `DefinitionPublisher.Committed(ctx)`
- `internal/component/bgp/plugins/filter_family` - wire `OnConfigCommitted` to `DefinitionPublisher.Committed(ctx)`
- `internal/component/bgp/plugins/role` - wire `OnConfigCommitted` to `DefinitionPublisher.Committed(ctx)` alongside existing `pruneLearnedRoles()`
- `internal/component/bgp/plugins/rib` - dual-register hidden `request bgp rib reconcile-export-local` command replaying non-selected non-config-static `LocalOrigin` `ribOut` entries via fail-closed `stampReplayInput` + `replayRequestMeta`
- `internal/le/interoplab/bgp` - register typed Go checker for `bgp-export-policy-reload-readvertise-frr`
- `test/reload` - add 2 new reload `.ci` tests (`bgp-filter-export-reload-readvertise.ci`, `bgp-rib-export-policy-reload-readvertise.ci`) and update 3 existing boundary `.ci` tests (`bgp-filter-export-reload-next-update-only.ci`, `bgp-role-export-reload.ci`, `bgp-filter-community-reload.ci`) under `ze-test-judge`
- `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr` - add declarative Ze and FRR configs for FRR interop scenario

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No new config syntax or user-facing RPC; hidden internal RIB command follows `flowSpecGateCommand` / `drain-replay` pattern |
| YANG validation constraints | N-A | No new YANG leaves |
| YANG custom validators | N-A | No new YANG leaves |
| CLI commands/flags | N-A | No operator CLI commands added or changed |
| CLI grammar (keyword before value) | N-A | No operator CLI commands added; hidden internal command follows `request bgp rib <action>` grammar |
| Editor autocomplete | N-A | No config schema or CLI surface change |
| Functional test for new RPC/API | Yes | `test/reload/bgp-filter-export-reload-readvertise.ci` and `test/reload/bgp-rib-export-policy-reload-readvertise.ci` exercise the full reload-to-wire path |
| Pipe completeness | N-A | Hidden internal command returns structured map and declares no pipe operations |
| Env var registration | N-A | No new env vars |
| Doctor check for runtime dependencies | N-A | No new runtime dependency or service startup gate |
| Doctor code per problem class | No | Absent `bgp-adj-rib-in` on non-selected RS/RR peer logs a structured WARN with exact operator fix (not a persistent startup service block); existing `doctor-bgp-selected-output` covers `ribOutInputUnrecorded` and `CodeDoctorPluginConfigUnapplied` covers commit RPC failures |
| Prometheus counters/metrics | N-A | Existing UPDATE/withdrawal and Adj-RIB-Out counters (`wireBytesSent`, `adjRIBOutSuppressed`, `adjRIBOutWithheld`) already measure reconciled traffic |
| BGP family surface (new SAFI / capability / attribute) | N-A | Family-agnostic; uses existing `SelectRoutes`, `RelayStoredRoute`, `writeUpdateGated`, and `stampReplayInput` |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Behavior fix closing the reload-reconciliation gap already described on `docs/guide/config-reload.md` |
| 2 | Config syntax changed? | No | Existing YANG config unchanged |
| 3 | CLI command added/changed? | No | Hidden internal command only; no operator CLI change |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md` (line 999 departure + additive `phase` and optional `peers`/`groups` on `bgp:filter-definition-changed`) |
| 5 | Plugin added/changed? | Yes | `docs/plugin-development/handlers.md` (apply/rollback vs commit-phase `bgp:filter-definition-changed` and optional `peers`/`groups` scoping) |
| 6 | Has a user guide page? | Yes | `docs/guide/config-reload.md` (lines 46 & 85) and `docs/guide/bgp-policy.md` (lines 138, 294–309, 613–615) |
| 7 | Wire format changed? | No | Standard RFC 4271/4760/7911 UPDATEs and withdrawals |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/handlers.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | RFC 4271 Sections 3.1/9.1.3/9.2 are already enrolled and implemented; this spec extends enforcement to non-`final` export-policy reloads |
| 10 | Test infrastructure changed? | No | Reuses existing `ze-peer` expectations and `interoplab` BGP checker registry |
| 11 | Affects daemon comparison? | No | `docs/comparison.md` makes no claim contradicted by live export re-advertisement |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md` (Section 18a line 4257 and Policy Filter Chain line 2090) and `docs/architecture/api/architecture.md` (Data Flow: Config to Delivery line 500) |
| 13 | Route metadata keys added/changed? | No | `metaKeyReconcile` is an internal `CommandContext.Meta` replay flag beside `metaKeyReplay`, not a route policy metadata key |
| 14 | Prometheus counters added/changed? | No | Reuses existing counters |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `bgp-rib` adds hidden `request bgp rib reconcile-export-local`; reflected in `docs/architecture/api/process-protocol.md` and plugin declarations checks |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Updated in the same work: `docs/architecture/core-design.md` (Section 18a and Policy Filter Chain), `docs/architecture/api/process-protocol.md` (Filter Insertion and Export filter definition change), `docs/architecture/api/architecture.md` (Data Flow: Config to Delivery), `docs/guide/config-reload.md`, `docs/guide/bgp-policy.md`, `docs/plugin-development/handlers.md` (EmitEvent), `docs/architecture/plugin/plugin-relationships.md` (row for `bgp:filter-definition-changed`). Declared `// Design:` pages checked and unaffected: `docs/architecture/config/apply-ordering.md`, `docs/architecture/testing/interop.md`, `docs/architecture/update-building.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/config-reload.md`, `docs/guide/bgp-policy.md`, and `docs/plugin-development/handlers.md` updated in the same work |

## Design presentation

### What changes

When an operator edits any BGP egress rule and commits or reloads (SIGHUP or CLI `commit`), Ze now reconciles the routes already advertised to every affected established peer without restarting its session and without waiting for a new source UPDATE. Ordinary selected peers (`bgp-rib`), route-server and route-reflector peers (`bgp-rs`/`bgp-rr` with `bgp-adj-rib-in`), peer-configured static/default/plugin routes, and non-selected local `ribOut` routes are all re-evaluated under the committed export chain on a single long-lived coalescing worker: routes whose attributes changed are re-advertised, routes newly permitted are announced, routes newly denied are withdrawn, unchanged local routes are suppressed, fail-closed filter errors never withdraw held routes, unaffected peers receive zero traffic, synchronous Apply/Rollback watermarks remain intact, `onFilterDefinitionChanged` remains lock-free (`r.publishedPeers()`), and rolled-back reloads send nothing.

### Before and after

1. **Editing an egress community tag (`community { standard TAG { value [ 65000:1 -> 65000:2 ] } }`) and reloading:**
   - Before: routes sent after the reload carry `65000:2`, while `10.0.0.0/24` advertised before the reload stays at peer B with `65000:1` until peer A sends a new UPDATE, a ROUTE-REFRESH arrives, or the session resets.
   - After: `filter_community` still emits `phase: "apply"` during Apply to advance watermarks synchronously, and once the reload commits emits `phase: "commit"` (scoped to peer B) from `OnConfigCommitted`; Ze's export-reconcile worker re-evaluates peer B's routes, peer B immediately receives an UPDATE for `10.0.0.0/24` carrying `65000:2`, and unaffected peer C receives nothing.
2. **Tightening an export prefix-list, `modify`, `blackhole`, or `role export` rule and reloading:**
   - Before: previously advertised routes that the tightened rule now rejects remain in the peer's table until the source withdraws/re-announces or a refresh runs.
   - After: once the reload commits, Ze withdraws every previously advertised route the new rule rejects (and sends no withdrawal for routes the peer never held), while keeping the BGP session up.
3. **Rolling back a failed reload that included an egress rule edit:**
   - Before: watermarks moved on Apply/Rollback and no re-advertisement ran.
   - After: watermarks still move on Apply/Rollback (preserving AC-8) and still zero re-advertisements and zero withdrawals run, because reconciliation triggers only on `OnConfigCommitted` / `config-complete(accepted=true)`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Move `bgp:filter-definition-changed` completely off `OnConfigApply` onto `OnConfigCommitted` | Breaks AC-8 of `spec-bgp-refresh-reapplies-export-policy` (routes written under a rolled-back tentative candidate would not be marked stale against the watermark) and breaks `DefinitionPublisher`'s Apply-time rollback-on-emit-failure |
| Invent a second bus event (`bgp:filter-definition-committed`) separate from `bgp:filter-definition-changed` | Forces every in-tree and third-party external filter plugin to declare and subscribe to a second bus event; an additive `phase` field keeps `DefinitionSends()` and third-party plugins backward-compatible |
| Run export reconciliation synchronously inside `OnConfigApply` or `OnConfigCommitted` | `OnConfigApply` risks uncommitted route leaks on rollback; `OnConfigCommitted` has a 5-second RPC timeout (`config_tx_bridge.go:816`), which full-table reconciliation would exceed |
| Trigger reconciliation by bouncing/restarting the BGP session | Violates soft reconfiguration expectations and drops customer/peer traffic on routine policy edits; Ze already swaps `ExportPolicy` in place |
| Fall back to sent `AttrHandle` when `ribOutInputUnrecorded` | Violates `rib_sent_input.go`'s fail-closed invariant (re-judging post-policy attributes double-prepends/corrupts output); fail-closed `doctor-bgp-selected-output` is preserved |
| Keep a per-peer attribute signature copy for every forwarded route in `adjRIBOut` to suppress unchanged RS/RR routes | Violates `adj_rib_out.go:422`'s deliberate memory invariant at 1.2M routes × 100 peers; scoping affected peers via `SameDecisions` and optional `"peers"`/`"groups"` already keeps unaffected peers silent |
| Spawn one goroutine per peer or per reload event | Violates `ai/rules/goroutine-lifecycle.md` ("long-lived worker on a channel, never one per event") and risks unbounded concurrency during reload storms |

### Documents departed from

- `docs/architecture/core-design.md`, section `18a. BGP Peer Reload: Swap or Restart` and section `Policy Filter Chain`: currently states "Arbitrary filter-definition changes do not generally re-evaluate existing routes." (line 4257) and "the notice schedules no RIB scan and sends no UPDATE: the stale routes re-judge whole-chain on their next pass." (line 2090). After this work, both sections document that `apply`/`rollback` notices remain watermark-only while committed export-policy and external egress filter-definition changes reconcile affected established peers through the reactor's long-lived export-reconcile worker across all four route classes (keeping import next-update-only and `onFilterDefinitionChanged` lock-free).
- `docs/guide/config-reload.md`, section `What Can Change Live`: currently states "a route already sent to a peer is not sent again by the edit itself, which starts no general resend." (line 46) and "This does not re-evaluate existing routes for arbitrary filter-definition changes." (line 85). After this work, the page documents that committed egress filter and policy edits reconcile previously advertised routes to affected peers (while import edits remain next-update-only and RS/RR ordinary-family reconciliation requires `bgp-adj-rib-in`).
- `docs/guide/bgp-policy.md`, section `Policy model` (line 138) and section `Ingress community rules` (lines 613–615): currently states "Arbitrary filter-definition changes do not generally re-evaluate existing routes." and "A reload that changes a `blackhole` container takes effect on the next UPDATE of the route; it does not re-judge what a peer already holds." After this work, both sections document committed egress reconciliation including peer-scoped RFC 7999 `blackhole` agreement reloads.
- `docs/architecture/api/process-protocol.md`, section `Filter Insertion` (line 999) and section `Export filter definition change` (lines 4050–4064): currently states "Arbitrary filter-definition changes do not generally re-evaluate existing routes." and "The notice starts no RIB scan and sends no UPDATE." After this work, both sections document that `apply`/`rollback` notices stay watermark-only while commit-phase notices emitted from `config-committed` (and legacy empty-phase notices) enqueue affected peers onto `exportReconcileWorker`, along with optional `"peers"`/`"groups"` scoping.
- `docs/architecture/api/architecture.md`, section `Data Flow: Config to Delivery` (line 500): currently states "A filter-definition change re-evaluates no existing route by itself." After this work, the section documents that committed egress filter-definition changes trigger asynchronous reconciliation on affected established peers after `config-committed` while preserving synchronous Apply/Rollback watermarks.
- `docs/plugin-development/handlers.md`, section `EmitEvent` (lines 756–772): currently instructs third-party filter plugins to emit bare `{"refs":[...]}` from `OnConfigApply`/`OnConfigRollback` and states "The BGP reactor then re-judges, on their next reoffer, the routes it sent through that filter." After this work, the section documents `phase: "apply"` / `"rollback"` for synchronous watermark-only notices during Apply/Rollback and `phase: "commit"` (with optional `"peers"`/`"groups"`) from `OnConfigCommitted` for rollback-safe export reconciliation, noting that empty `phase` triggers immediate commit-equivalent reconciliation.

### Choices for Thomas

- 2026-12-03: Chose **Option A** (additive `phase` + optional `"peers"`/`"groups"` on `bgp:filter-definition-changed` keeping synchronous Apply/Rollback watermarks intact, drop import-only `filter_irr`, keep `ribOutInputUnrecorded` fail-closed in AC-4, update all 4 departed doc pages and all 3 affected reload `.ci` tests under `ze-test-judge`).

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- add additive `Phase`/`Peers`/`Groups` to `bgpevents.FilterDefinitionChanged`, `ReconcileExportLocalCommand` in `ribevents`, `exportReconcileWorker` skeleton on `Reactor` (started in `StartWithContext`, stopped/joined in `Stop`/`Wait`), hidden command dual-registration in `bgp-rib`, and failing wiring/unit tests
   - Tests: `TestDefinitionPublisherCommitAndRollback`, `TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards`, `TestReconcileExportLocalReplaysOnlyNonSelectedLocal`
   - Subsystems: `internal/core/bgp/events`, `internal/core/bgp/ribevents`, `internal/component/bgp/filterapi`, `internal/component/bgp/reactor`, `internal/component/bgp/plugins/rib`
   - Verify: entry points compile and are reachable; wiring tests fail while reconciliation body is a stub
2. **Phase: Commit-scoped triggering & lock-free filter-plugin emission** -- extend `filterapi.DefinitionPublisher` with `phase: "apply"` / `"rollback"` on `Publish`, pending commit tracking, optional scoped diff (`peers`/`groups`), and `Committed(ctx)` emitting `phase: "commit"`; wire `OnConfigCommitted` in all 5 egress filter plugins (`filter_community` with peer/group scoping, `filter_modify`, `filter_remove_private_as`, `filter_family`, `role`); record pending export-policy peer changes in `applyHotSwappableSettingsWithGraphDiff`, flush on `OnConfigCommitted` / `completeBGPTransaction(..., accepted=true)` and discard on rollback; handle `phase` and optional `peers`/`groups` in `onFilterDefinitionChanged` using `r.publishedPeers()` (zero `r.mu`)
   - Tests: `TestDefinitionPublisherCommitAndRollback`, `TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards`, `TestExportPolicyReloadUnaffectedPeerSilent`, `TestExportPolicyReloadDynamicGroupTemplate`, `TestExportPolicyReloadExternalFilterEvent`, `TestExportReconcileWorkerCoalesceCancelAndNonBlocking`, `TestFilterDefinitionEventTakesNoReactorLock`, `TestRoleFilterDefinitionCommitAndRollback`, `TestFilterCommunityEmitsScopedOnCommitOnly`
   - Subsystems: `internal/component/bgp/filterapi`, `internal/component/bgp/reactor`, `internal/component/bgp/plugin`, `internal/component/bgp/plugins/{filter_community,filter_modify,filter_remove_private_as,filter_family,role}`
   - Verify: unit tests fail -> implement -> pass under `-race -tags ze_bgp`
3. **Phase: Per-peer route reconciliation (selected, RS/RR, configured local, non-selected local `ribOut`)** -- implement `reconcilePeerExportPolicy`, `reconcileStaticRoutes`, explicit `failed bool` from `exportFilterFromFacts` and `writeUpdateGated` reconcile-mode withdrawal on genuine policy reject (`!failed`), `adjOutWrite.allow` `metaKeyReconcile` duplicate suppression, RS/RR `RelayReplay`/`FlowSpecRoutes`/`RelayStoredRoute` + missing-store WARN, and `bgp-rib` hidden `reconcile-export-local` handler reusing `stampReplayInput` / `replayRequestMeta`
   - Tests: `TestExportPolicyReloadReconcilesSelectedDestination`, `TestExportPolicyReloadReconcilesRSRoutes`, `TestExportPolicyReloadReconcilesConfiguredStatic`, `TestReconcileExportLocalReplaysOnlyNonSelectedLocal`
   - Subsystems: `internal/component/bgp/reactor`, `internal/component/bgp/plugins/rib`
   - Verify: unit tests fail -> implement -> pass under `-race -tags ze_bgp`
4. **Phase: Functional reload tests, FRR interop scenario, and docs** -- add `test/reload/bgp-filter-export-reload-readvertise.ci` and `test/reload/bgp-rib-export-policy-reload-readvertise.ci`, update `test/reload/bgp-filter-export-reload-next-update-only.ci`, `test/reload/bgp-role-export-reload.ci`, and `test/reload/bgp-filter-community-reload.ci` (each judged by independent `ze-test-judge`) and re-validate sibling `test/reload/bgp-filter-*-reload.ci`, add `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/` + checker in `internal/le/interoplab/bgp` (verified RED on revert on `claude`), and update `docs/guide/config-reload.md`, `docs/guide/bgp-policy.md`, `docs/architecture/core-design.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/handlers.md`, and `docs/architecture/plugin/plugin-relationships.md`
   - Tests: `./le test reload bgp-filter-export-reload-readvertise`, `./le test reload bgp-rib-export-policy-reload-readvertise`, `./le test reload bgp-filter-export-reload-next-update-only`, `./le test reload bgp-role-export-reload`, `./le test reload bgp-filter-community-reload`, `./le test integration interop bgp-export-policy-reload-readvertise-frr`
   - Subsystems: `test/reload`, `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr`, `internal/le/interoplab/bgp`
   - Verify: all functional reload tests, FRR interop scenario (with revert discrimination), plugin declaration/boundary/tier checks, and doc checks pass

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-10 has an implementation at file:line and a passing test |
| Feature completeness | Every user story works end-to-end across RS/RR, ordinary selected `bgp-rib`, configured local, and external filter plugins |
| Correctness | Rolled-back reloads emit zero UPDATEs and zero withdrawals while still advancing AC-8 watermarks; fail-closed filter errors never withdraw held routes; never-advertised routes never produce withdrawals |
| Naming | Event payload keys (`refs`, `phase`, `peers`, `groups`) and command path (`request bgp rib reconcile-export-local`) follow kebab-case and existing grammar |
| Data flow | Reactor never imports any BGP plugin package; every cross-boundary hop works identically internal and forked |
| Lock safety (2026-11-30 ruling) | `Reactor.onFilterDefinitionChanged` reads `r.publishedPeers()` and never acquires `r.mu` |
| Operator errors and doctor codes | Missing `bgp-adj-rib-in` WARN names the peer, why ordinary received routes could not be re-evaluated, and the exact `bus { endpoint adj-rib-in { internal bgp-adj-rib-in; } }` fix; `ribOutInputUnrecorded` fails closed under existing `doctor-bgp-selected-output` |
| Rule: goroutine-lifecycle | Exactly one long-lived `exportReconcileWorker` per `Reactor`, started in `StartWithContext` and stopped/joined in `Stop`/`Wait`; zero per-event or per-peer goroutines |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Long-lived export reconciliation worker & commit-scoped trigger | `./le test unit pkg path ./internal/component/bgp/reactor/ run "TestExportPolicyReload\|TestExportReconcileWorker\|TestFilterDefinitionEvent"` |
| Hidden `bgp-rib` local reconciliation command | `./le test unit pkg path ./internal/component/bgp/plugins/rib/ run "TestReconcileExportLocal"` and `./le plugin declarations check` |
| Commit-phase `bgp:filter-definition-changed` emission across `filterapi` and all 5 in-tree egress filter plugins | `./le test unit pkg path ./internal/component/bgp/filterapi/` + `./le test unit pkg path ./internal/component/bgp/plugins/{role,filter_community,filter_modify,filter_remove_private_as,filter_family}/` and `./le plugin boundary check` |
| Reload functional tests (2 new + 3 updated under `ze-test-judge`) | `./le test reload` for all 5 reload `.ci` tests |
| FRR interop scenario (with revert discrimination) | `./le test integration interop bgp-export-policy-reload-readvertise-frr` on `claude` |
| Updated documentation (all 4 departed pages + `handlers.md` + `plugin-relationships.md`) | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | Reactor validates `<plugin>:<filter>` syntax and ignores unknown/malformed `bgp:filter-definition-changed` payloads or unknown `phase` values without panic or spurious broad peer reconciliation |
| Authorization | `bgp:filter-definition-changed` is gated by `bus_op_gate.go` requiring declared `Sends`; `reconcile-export-local` and `OnPeerExportPolicy` verify exact peer owner and session ID |
| Resource exhaustion | Single coalescing worker prevents reload storms from spawning unbounded goroutines or queuing duplicate per-peer work; per-peer context bounds each pass |
| Fail-closed safety | Transient filter errors (`failed == true`) never synthesize withdrawals that would blackhole valid routes; `ribOutInputUnrecorded` fails closed without re-evaluating post-policy attributes |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- `RelayStoredRoute` already uses `authority = adjOutForwarded` even when `InitialUpdate: true` (the flag only passes `policyReplayHolds`), so extending RS/RR policy reconciliation requires zero new ownership authority modes.
- Separating `phase: "apply"` / `"rollback"` (synchronous watermark-only inside `DefinitionPublisher.Publish`) from `phase: "commit"` (asynchronous reconciliation from `DefinitionPublisher.Committed` in `OnConfigCommitted`) preserves AC-8 watermark safety, rollback-on-emit-failure, and the 2026-11-30 lock-free `r.publishedPeers()` invariant simultaneously.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Reconcile asynchronously on one long-lived `Reactor` coalescing worker triggered at `OnConfigCommitted` / `config-complete(accepted=true)` | Synchronous reconciliation inside `OnConfigApply` or `OnConfigCommitted`; per-peer goroutines | Avoids uncommitted route leaks on rollback, avoids `configCommittedTimeout` (5s) timeouts on full tables, and obeys `ai/rules/goroutine-lifecycle.md` |
| Keep `bgp:filter-definition-changed` on `Apply`/`Rollback` with `phase: "apply"`/`"rollback"` (watermark-only) and emit `phase: "commit"` (with optional `peers`/`groups`) from `OnConfigCommitted` | Move emission completely to `OnConfigCommitted`; invent a second bus event | Preserves AC-8 synchronous watermarks and `DefinitionPublisher` rollback-on-emit-failure, avoids a second bus event, and stays 100% backward-compatible with third-party plugins emitting bare `{"refs":[...]}` |
| Reuse existing `reconcileSelectedExport`, `RelayStoredRoute` (`adjOutForwarded`), `stampReplayInput`/`replayRequestMeta` (fail-closed), and `reconcileStaticRoutes` + hidden `reconcile-export-local` | Build a reactor-side Adj-RIB-Out attribute cache; fall back to sent `AttrHandle` | Preserves Ze's modular split (`bgp-rib` owns RIB, `bgp-adj-rib-in` owns receive store, `adjOut` stays memory-bounded) and keeps pre-policy storage fail-closed |
| Warn (do not fail) when an explicit RS/RR peer lacks `bgp-adj-rib-in` during post-commit reconciliation | Refuse every egress filter edit at commit when `bgp-adj-rib-in` is absent | Post-commit reconciliation cannot roll back an already-committed reload, and configured/FlowSpec routes still reconcile cleanly; `final` restoration keeps its existing commit-time refusal |

## Known Limitations
- Import policy re-evaluation on reload is out of scope and owned by `plan/post-release/features/spec-bgp-filtered-route-storage.md` AC-3.
- `bgp-filter-irr` is import-only (`Direction: sdk.FilterImport`) and does not participate in egress reconciliation.
- An explicit RS/RR peer with negotiated ordinary families and no `bgp-adj-rib-in` loaded cannot re-evaluate previously forwarded ordinary received routes (it logs a structured WARN naming the `bgp-adj-rib-in` fix and still reconciles configured local and FlowSpec routes).
- Direct one-shot API routes (`send bgp ... update text`) sent on a daemon where `bgp-rib` is not loaded have no retained pre-policy copy to re-evaluate.
- Test-tooling note: `internal/test/peer/reject.go` (`ParseRejectRule`) has no `attribute=` or `after_seq=` qualifier, so negative assertions proving an unchanged route is not re-sent after `seq=1` are verified in Go reactor tests (exact TCP frame counts) while `.ci` tests verify positive re-advertisement, denial withdrawal, and unaffected-peer silence.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 3.1 & 4.3 | Replacement UPDATEs overwrite existing routes on the connection; withdrawals name only routes previously advertised on the current connection | ADD-PATH per-path identification (RFC 7911); `adjOut` ownership fences | `TestExportPolicyReloadReconcilesRSRoutes`, `TestExportPolicyReloadReconcilesConfiguredStatic` | `TestExportPolicyReloadReconcilesSelectedDestination` |
| RFC 4271 Section 9.1.3 | A previously advertised route excluded from Adj-RIB-Out by the updated export policy MUST be withdrawn by an UPDATE message | Fail-closed filter errors (`failed == true`) preserve existing routes rather than withdrawing on transient plugin failure | `TestExportPolicyReloadReconcilesSelectedDestination`, `TestExportPolicyReloadReconcilesRSRoutes`, `bgp-export-policy-reload-readvertise-frr` | `TestExportPolicyReloadReconcilesConfiguredStatic` (fail-closed subtest) |
| RFC 4271 Section 9.2 | Unchanged locally originated routes are suppressed on re-evaluation via `adjOut` signature comparison | Normal RFC 2918 ROUTE-REFRESH (`metaKeyReplay` without `metaKeyReconcile`) continues forcing re-advertisement | `TestExportPolicyReloadReconcilesConfiguredStatic`, `TestReconcileExportLocalReplaysOnlyNonSelectedLocal` | `spec-bgp-refresh-reapplies-export-policy` refresh tests |
| RFC 9234 Section 5 | Committed `role { export ... }` changes re-evaluate OTC egress policy across destination peers without dropping learned roles | Learned role retention on edits that remove no peer (`bgp-role-export-reload.ci`) | `TestRoleFilterDefinitionCommitAndRollback` | `test/reload/bgp-role-export-reload.ci` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] A `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] `## Subsystems changed` lists the narrowest directories (no file lists)
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions and permitted survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-10 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. GitHub CI verifies the pushed commit, and full whole-tree verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs (or N-A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + operator news fragment + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/release/fixes/spec-bgp-export-policy-reload-readvertise.md` only

---

## Implementation Summary

### What Was Implemented
- **Commit `b941c9ee13` (Phases 1–2a):** Extended `bgpevents.FilterDefinitionChanged` (`internal/core/bgp/events/events.go`) with additive `Phase` (`apply`, `rollback`, `commit`) and optional `Peers`/`Groups` scoping; extended `filterapi.DefinitionPublisher` and added `filterapi.DefinitionTx` (`internal/component/bgp/filterapi/definition_notice.go`) so `Publish` emits synchronous `apply`/`rollback` watermarks (preserving rollback-on-emit-failure) and `Committed` emits `phase: "commit"` once from `OnConfigCommitted` across all 5 egress filter plugins (`filter_community` with peer/group scoping, `filter_family`, `filter_modify`, `filter_remove_private_as`, `role`); added `ribevents.ReconcileExportLocalCommand` (`internal/core/bgp/ribevents/replay.go`), dual-registered hidden `request bgp rib reconcile-export-local` in `bgp-rib` (`internal/component/bgp/plugins/rib/rib_reconcile_local.go`, `rib.go`, `rib_commands.go`) using fail-closed `stampReplayInput` + `replayRequestMeta` and `bgptypes.ReconcileMeta` (`internal/component/bgp/types/types.go`, `internal/component/bgp/plugins/cmd/update/update_text.go`).
- **Commit `12708ed264` (Phases 2b–3):** Added one long-lived coalescing `exportReconcileWorker` on `Reactor` (`internal/component/bgp/reactor/policy_reload_reconcile.go`, `reactor.go`) with leaf mutex `exportReconcile.mu` and zero-goroutine per-session cancellation via `context.AfterFunc` (`session.go`, `session_connection.go`, `session_flow.go`); staged affected peers on hot-swapped `ExportPolicy` edits (`peer_settings_apply.go`, `source_policy_relax.go`, `source_policy_reload.go`, `reactor_api.go`) and flushed on commit / discarded on rollback (`internal/component/bgp/plugin/register.go`, `operation.go`); extended lock-free `Reactor.onFilterDefinitionChanged` (`reactor_filter_events.go`, reading `r.publishedPeers()` with zero `r.mu`) for `apply`/`rollback`/`commit`/empty phases and optional peer/group scoping; implemented four-class per-peer reconciliation (`reconcileConfiguredRoutes` / `reconcileStaticRouteList` in `peer_static_wire.go` and `sendDefaultOriginateRoutesWithMode` in `peer_initial_sync.go` with explicit fail-closed `gateFailed` in `egress_inject_filter.go` and `session_write.go`, `reconcileSelectedExport`, `replayNonSelectedRoutes` in `policy_reload.go` with coded WARN when `bgp-adj-rib-in` is absent, and `reconcileLocalRIBOutExport` + `metaKeyReconcile` duplicate suppression in `session_ownership.go`).
- **Commit `2681120c93` (Departed & affected docs):** Updated all 6 departed documentation pages (`docs/architecture/core-design.md`, `docs/guide/config-reload.md`, `docs/guide/bgp-policy.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/api/architecture.md`, `docs/plugin-development/handlers.md`) plus `docs/architecture/plugin/plugin-relationships.md` and `docs/architecture/meta/filter-community.md` (alongside `docs/architecture/meta/README.md` and `docs/architecture/plugin/rib-storage-design.md` in `b941c9ee13`).
- **Commit `52c8a64960` + Commit A (Tests, FRR interop, lint fixes, closure):** Added `test/reload/bgp-filter-export-reload-readvertise.ci` and `test/reload/bgp-rib-export-policy-reload-readvertise.ci` (80/80 stress-repro each under load), updated the 3 boundary `.ci` tests (`bgp-filter-export-reload-next-update-only.ci`, `bgp-role-export-reload.ci`, `bgp-filter-community-reload.ci`) under independent `ze-test-judge` approval, added FRR interop scenario `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/` + typed checker in `internal/le/interoplab/bgp/` (verified GREEN and revert-RED on `claude`), updated `docs/architecture/testing/interop.md` row 78, cleaned 4 scoped lint findings in `rib_reconcile_local.go` and `filter_community/config_tx_test.go`, and added operator news fragment `website/changes/fragments/bgp-export-policy-reload-readvertise.md`.

### Bugs Found/Fixed
- **4 scoped `golangci-lint` items in `rib_reconcile_local.go` and `filter_community/config_tx_test.go`:** Simplified `replayDestination(req)` conversion, replaced value-copy range over `dest.inFlight` with index iteration, replaced `len(entry.NativeNLRI) > 0` with `entry.NativeNLRI != ""`, and removed constant unused parameter `p2Tag` in `scopedCommunitySection`. Re-verified with `go test -race -tags ze_core,ze_bgp` on `rib` (`1.528s`) and `filter_community` (`1.419s`) and scoped `golangci-lint` (0 findings).

### Documentation Updates
- `docs/architecture/core-design.md` (Section 18a + Policy Filter Chain, commit `2681120c93`) — source anchors: `policy_reload_reconcile.go`, `reactor_filter_events.go`, `definition_notice.go`, `peer_static_wire.go`, `rib_reconcile_local.go`.
- `docs/guide/config-reload.md` ("What Can Change Live", commit `2681120c93`) — source anchors: `definition_notice.go`, `reactor_filter_events.go`, `policy_reload_reconcile.go`, `policy_reload.go`, `peer_static_wire.go`, `rib_reconcile_local.go`.
- `docs/guide/bgp-policy.md` ("Policy model", "Conditional defaults and stale readvertisement", "Ingress community rules" blackhole reload, commit `2681120c93`) — source anchors: `policy_reload.go`, `policy_final_kinds.go`, `policy_reload_reconcile.go`, `reactor_filter_events.go`, `definition_notice.go`.
- `docs/architecture/api/process-protocol.md` ("Filter Insertion" + "Export filter definition change", commit `2681120c93`) — source anchors: `definition_notice.go`, `events.go`, `reactor_filter_events.go`, `policy_reload_reconcile.go`, `replay.go`, `rib_reconcile_local.go`.
- `docs/architecture/api/architecture.md` ("Data Flow: Config to Delivery", commit `2681120c93`) — source anchors: `reactor_filter_events.go`, `policy_reload.go`, `policy_reload_reconcile.go`, `replay.go`.
- `docs/plugin-development/handlers.md` ("EmitEvent", commit `2681120c93`) — source anchors: `definition_notice.go`, `events.go`, `reactor_filter_events.go`.
- `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/meta/filter-community.md`, `docs/architecture/meta/README.md`, `docs/architecture/plugin/rib-storage-design.md` (commits `b941c9ee13` & `2681120c93`) — updated `bgp:filter-definition-changed` phases, `ReconcileMeta`, and `reconcile-export-local` design notes.
- `docs/architecture/testing/interop.md` (Commit A) — row 78 for `bgp-export-policy-reload-readvertise-frr` with verified FRR 10.7.1 image SHA, GREEN/RED discrimination evidence, and source anchors (`check_export_policy_reload.go`, `check_export_policy_reload_predicate.go`, `register_export_policy_reload.go`).
- `./le doc check all`: validated all 597 YANG commands, source anchors, and 3,178 digest anchors across 23 digests with 0 errors in any Spec 2 file (only unrelated pre-existing `docs/guide/dataplane-features.md` drift and sandbox `../wiki`/`../gh-pages` stat notices).

### Deviations from Plan
- Added `internal/component/bgp/types/types.go` (`ReconcileMeta`, `NLRIBatch.Reconcile`) and `internal/component/bgp/plugins/cmd/update/update_text.go` (`reconcileFromMeta`) to carry and validate `meta["reconcile"]` across the `update-route` boundary for AC-4 (the spec named `metaKeyReconcile` in the reactor/RIB; placing the canonical constant in `bgptypes` and validating it in `cmd/update` keeps the contract fail-closed across both internal and forked transports).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| none | | | | |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Non-`final` export chain edits reconcile previously advertised routes on commit without session flap | Done | `internal/component/bgp/reactor/peer_settings_apply.go:704`, `policy_reload_reconcile.go:200`, `internal/component/bgp/plugin/register.go:498`, `source_policy_reload.go:1085` | Stages peers on `SameDecisions` diff; drains on commit, discards on rollback |
| All 5 external egress filter plugins trigger reconciliation on commit (and keep synchronous Apply/Rollback watermarks) | Done | `internal/component/bgp/filterapi/definition_notice.go:199,214,311`, `plugins/{filter_community,filter_family,filter_modify,filter_remove_private_as,role}/*` | `DefinitionTx` wires `Apply`/`Rollback`/`Committed`; `filter_community` adds peer/group scoping |
| Commit-boundary safety & 2026-11-30 lock-free `onFilterDefinitionChanged` ruling | Done | `internal/component/bgp/reactor/reactor_filter_events.go:70-141`, `policy_reload_reconcile.go:28-241` | `r.publishedPeers()` with zero `r.mu`; leaf `exportReconcile.mu`; single coalescing worker |
| Full four-route-class coverage (configured local, ordinary selected, RS/RR `bgp-adj-rib-in`+FlowSpec, non-selected local `ribOut`) | Done | `internal/component/bgp/reactor/policy_reload_reconcile.go:288-391`, `peer_static_wire.go:297-440`, `policy_reload.go:121-260`, `plugins/rib/rib_reconcile_local.go:41-483` | Explicit fail-closed `gateFailed` (`egress_inject_filter.go:98`, `session_write.go:644`) and `ribOutInputUnrecorded` fail-closed |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestDefinitionPublisherCommitAndRollback`, `TestRoleFilterDefinitionCommitAndRollback`, `TestFilterCommunityEmitsScopedOnCommitOnly`, `TestExportPolicyReloadReconcilesRSRoutes`, `test/reload/bgp-filter-export-reload-readvertise.ci`, `test/reload/bgp-role-export-reload.ci`, `test/reload/bgp-filter-community-reload.ci`, `test/reload/bgp-filter-export-reload-next-update-only.ci` | All 5 egress filter plugins emit `apply`/`rollback` watermarks and `commit` reconciliation; lock-free `onFilterDefinitionChanged` |
| AC-2 | Done | `TestExportPolicyReloadReconcilesSelectedDestination`, `test/reload/bgp-rib-export-policy-reload-readvertise.ci`, `bgp-export-policy-reload-readvertise-frr` | Ordinary selected `bgp-rib` peer receives updated attributes and withdrawals without session restart |
| AC-3 | Done | `TestExportPolicyReloadReconcilesConfiguredStatic`, `test/reload/bgp-rib-export-policy-reload-readvertise.ci`, `bgp-export-policy-reload-readvertise-frr` | Static/default/plugin routes update, suppress unchanged, withdraw on genuine reject (`!failed`), preserve on fail-closed (`failed == true`), update `staticWire.routes` |
| AC-4 | Done | `TestReconcileExportLocalReplaysOnlyNonSelectedLocal`, `internal/component/bgp/plugins/cmd/update/update_text_test.go` (`reconcileFromMeta` tests), `./le plugin declarations check` | Hidden `request bgp rib reconcile-export-local` dual-registered; replays only `LocalOrigin && !ConfigStatic` non-selected entries with fail-closed `stampReplayInput` + `ReconcileMeta` |
| AC-5 | Done | `TestDefinitionPublisherCommitAndRollback`, `TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards`, `TestFilterCommunityEmitsScopedOnCommitOnly`, `TestRoleFilterDefinitionCommitAndRollback`, `TestBGPExportReconcileSectionCompletion` | Rollbacks advance Apply/Rollback watermarks and discard pending commit state; zero UPDATEs/withdrawals emitted |
| AC-6 | Done | `TestExportPolicyReloadUnaffectedPeerSilent`, `TestFilterCommunityEmitsScopedOnCommitOnly`, `test/reload/bgp-filter-export-reload-readvertise.ci` | Peer-scoped and single-peer edits leave unaffected peer C at zero extra frames (`updates-sent:2`) |
| AC-7 | Done | `TestExportPolicyReloadDynamicGroupTemplate`, `TestFilterCommunityEmitsScopedOnCommitOnly` | Dynamic group template export edits reconcile running dynamic peers in place |
| AC-8 | Done | `TestExportReconcileWorkerCoalesceCancelAndNonBlocking`, `TestFilterDefinitionEventTakesNoReactorLock` | Coalescing single worker, one trailing re-pass on overlap, clean cancel on session close / `Reactor.Stop`, non-blocking enqueue, zero `r.mu` |
| AC-9 | Done | `TestExportPolicyReloadReconcilesRSRoutes` (missing `bgp-adj-rib-in` subtest) | Logs coded WARN (`codeDoctorBGPConfigNotInEffect`) with exact `bus { endpoint adj-rib-in { internal bgp-adj-rib-in; } }` fix while still reconciling configured and FlowSpec routes |
| AC-10 | Done | `TestExportPolicyReloadExternalFilterEvent` | External `<plugin>:<filter>` notices work identically for both `phase: "commit"` and legacy empty `phase` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestDefinitionPublisherCommitAndRollback` | Done | `internal/component/bgp/filterapi/definition_notice_test.go:36` | `-race` PASS (`1.41s`) |
| `TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:174` | `-race` PASS (`10.89s` suite, 20x stress 0 races) |
| `TestExportPolicyReloadReconcilesSelectedDestination` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:292` | `-race` PASS |
| `TestExportPolicyReloadReconcilesRSRoutes` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:476` | `-race` PASS |
| `TestExportPolicyReloadReconcilesConfiguredStatic` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:649` | `-race` PASS |
| `TestExportPolicyReloadUnaffectedPeerSilent` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:767` | `-race` PASS |
| `TestExportPolicyReloadDynamicGroupTemplate` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:862` | `-race` PASS |
| `TestExportReconcileWorkerCoalesceCancelAndNonBlocking` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:962` | `-race` PASS |
| `TestExportPolicyReloadExternalFilterEvent` | Done | `internal/component/bgp/reactor/policy_reload_reconcile_test.go:1104` | `-race` PASS |
| `TestReconcileExportLocalReplaysOnlyNonSelectedLocal` | Done | `internal/component/bgp/plugins/rib/rib_reconcile_local_test.go:44` | `-race` PASS (`1.528s`) |
| `TestRoleFilterDefinitionCommitAndRollback` | Done | `internal/component/bgp/plugins/role/filter_event_test.go:29` | `-race` PASS (`2.34s`) |
| `TestFilterCommunityEmitsScopedOnCommitOnly` | Done | `internal/component/bgp/plugins/filter_community/config_tx_test.go:128` | `-race` PASS (`1.419s`) |
| `bgp-filter-export-reload-readvertise` | Done | `test/reload/bgp-filter-export-reload-readvertise.ci` | 80/80 stress-repro + promoted PASS |
| `bgp-rib-export-policy-reload-readvertise` | Done | `test/reload/bgp-rib-export-policy-reload-readvertise.ci` | 80/80 stress-repro + promoted PASS |
| `bgp-filter-export-reload-next-update-only` | Done | `test/reload/bgp-filter-export-reload-next-update-only.ci` | Updated under `ze-test-judge`; PASS |
| `bgp-role-export-reload` | Done | `test/reload/bgp-role-export-reload.ci` | Updated under `ze-test-judge`; PASS |
| `bgp-filter-community-reload` | Done | `test/reload/bgp-filter-community-reload.ci` | Updated under `ze-test-judge`; PASS |
| `bgp-export-policy-reload-readvertise-frr` | Done | `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/`, `internal/le/interoplab/bgp/check_export_policy_reload.go` | Live FRR 10.7.1 GREEN (3m52s) and revert RED at assertion 6 on `claude` |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/core/bgp/events/events.go` | Done | Additive `Phase`, `Peers`, `Groups` on `FilterDefinitionChanged` (`b941c9ee13`) |
| `internal/core/bgp/ribevents/replay.go` | Done | `ReconcileExportLocalCommand` constant (`b941c9ee13`) |
| `internal/component/bgp/filterapi/definition_notice.go` & `definition_notice_test.go` | Done | `DefinitionChange`, `DefinitionPublisher.Committed`, `DefinitionTx` (`b941c9ee13`) |
| `internal/component/bgp/types/types.go` & `plugins/cmd/update/update_text.go` | Done | `ReconcileMeta`, `NLRIBatch.Reconcile`, `reconcileFromMeta` (`b941c9ee13`; Deviation recorded above) |
| `internal/component/bgp/plugins/{filter_community,filter_family,filter_modify,filter_remove_private_as,role}/*` | Done | `DefinitionTx` + `OnConfigCommitted` wiring and unit tests (`b941c9ee13` + Commit A lint fix) |
| `internal/component/bgp/plugins/rib/{rib.go,rib_commands.go,rib_reconcile_local.go,rib_reconcile_local_test.go}` | Done | Dual-registered hidden `reconcile-export-local` (`b941c9ee13` + Commit A lint fix) |
| `internal/component/bgp/reactor/{policy_reload_reconcile.go,policy_reload_reconcile_test.go,reactor_filter_events.go,peer_settings_apply.go,peer_static_wire.go,peer_initial_sync.go,policy_reload.go,egress_inject_filter.go,session_write.go,session_ownership.go,replay_transition.go,adj_rib_out.go,forward_pool.go,reactor.go,reactor_api.go,reactor_api_batch.go,session.go,session_connection.go,session_flow.go,source_policy_relax.go,source_policy_reload.go}` | Done | Worker, commit staging, lock-free subscriber, four-class reconciliation, fail-closed safety (`12708ed264`) |
| `internal/component/bgp/plugin/{register.go,operation.go,operation_complete_test.go}` | Done | `OnConfigCommitted` / `OnConfigRollback` section wiring (`12708ed264`) |
| `internal/le/interoplab/bgp/{bgp_test.go,check_export_policy_reload.go,check_export_policy_reload_predicate.go,check_export_policy_reload_test.go,register_export_policy_reload.go}` | Done | Typed FRR interop checker and unit tests (`52c8a64960`) |
| `test/reload/{bgp-filter-export-reload-readvertise,bgp-rib-export-policy-reload-readvertise,bgp-filter-export-reload-next-update-only,bgp-role-export-reload,bgp-filter-community-reload}.ci` | Done | 2 new + 3 judged reload `.ci` tests (`52c8a64960`) |
| `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/{ze.conf,ze-reload.conf,frr.conf}` | Done | Declarative Ze + FRR configs (`52c8a64960`) |
| `docs/{architecture/core-design.md,guide/config-reload.md,guide/bgp-policy.md,architecture/api/process-protocol.md,architecture/api/architecture.md,plugin-development/handlers.md,architecture/plugin/plugin-relationships.md,architecture/meta/filter-community.md,architecture/meta/README.md,architecture/plugin/rib-storage-design.md,architecture/testing/interop.md}` | Done | All departed and affected doc pages updated (`b941c9ee13`, `2681120c93`, Commit A) |
| `website/changes/fragments/bgp-export-policy-reload-readvertise.md` | Done | Operator news fragment (Commit A) |

### Audit Summary
- **Total items:** 32 (4 Task requirements, 10 ACs, 18 TDD/functional/interop tests)
- **Done:** 32
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (additive `bgptypes.ReconcileMeta` + `cmd/update` validation recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Committed reload editing an egress filter definition or export chain reconciles previously advertised routes on affected RS/RR peers without session restart or new source UPDATE, keeping unaffected peers silent | Functional `.ci` + Unit `-race` | `test/reload/bgp-filter-export-reload-readvertise.ci` (80/80 `stress-repro` under load `burners=32 parallel=8`, promoted PASS `3.0s`): peer B receives re-tagged `10.0.0.0/24` (`65000:2`) then withdrawal on prefix-list tighten while peer A stays at `updates-received:1`, peer B stays at `connections-established:1`/`connections-dropped:0`, and unaffected peer C stays at `updates-sent:2`; `TestExportPolicyReloadReconcilesRSRoutes` + `TestExportPolicyReloadUnaffectedPeerSilent` PASS under `-race` |
| Committed reload editing export policy reconciles ordinary selected `bgp-rib` and peer-configured static routes without session restart, updating attributes in place and withdrawing newly denied prefixes | Functional `.ci` + Live FRR 10.7.1 Interop (GREEN & RED revert) | `test/reload/bgp-rib-export-policy-reload-readvertise.ci` (80/80 `stress-repro`, promoted PASS `2.6s`) proves both learned `10.0.0.0/24` and static `10.99.0.0/24` update MED `100 -> 200` and `10.0.0.0/24` withdraws on prefix-list tighten with `connections-established:1`/`connections-dropped:0`; live FRR 10.7.1 (`quay.io/frrouting/frr@sha256:e995beaa50fdc9edb35eadcfefa29b7f062cc06f2b812613789b68fa541554d2`) interop `bgp-export-policy-reload-readvertise-frr` on `claude`: GREEN in `3m52s` (`1 passed, 0 failed`), revert discrimination (early return in `Reactor.reconcilePeerExportPolicy`) RED at assertion 6 (`route 10.85.1.0/24 MED is 100, want 200`, community `65001:1`) |
| Commit-boundary safety (zero wire emission on rolled-back reloads while preserving AC-8 synchronous Apply/Rollback watermarks and lock-free `onFilterDefinitionChanged`) | Unit `-race` + 20x `-race` stress | `TestDefinitionPublisherCommitAndRollback`, `TestFilterCommunityEmitsScopedOnCommitOnly`, `TestRoleFilterDefinitionCommitAndRollback`, `TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards`, `TestExportReconcileWorkerCoalesceCancelAndNonBlocking`, `TestFilterDefinitionEventTakesNoReactorLock` (reactor `-race` `10.89s`, 20x stress `16.11s`, 0 races) |
| Full route-class coverage including fail-closed filter safety and non-selected local `bgp-rib` `ribOut` reconciliation | Unit `-race` + Declarations/Boundary gates | `TestExportPolicyReloadReconcilesConfiguredStatic` (static/default/plugin + fail-closed `failed == true` preservation), `TestReconcileExportLocalReplaysOnlyNonSelectedLocal` (`1.528s`, fail-closed `ribOutInputUnrecorded` + `ReconcileMeta` duplicate suppression), `./le plugin declarations check` clean, `./le plugin boundary check` OK |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None — every in-scope item (AC-1..AC-10, all 4 route classes, all 5 egress filter plugins, 2 new + 3 judged `.ci` tests, live FRR interop with revert discrimination, and all departed docs) is implemented and verified. Out-of-scope import policy re-evaluation remains in its existing spec. | Out of scope per Task | `plan/post-release/features/spec-bgp-filtered-route-storage.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-export-policy-reload-readvertise-4e9a13f7-e52d-42fd-9c35-652724d82815.md` |
| `./le spec review check` | clean |
| Rounds | 1 |
| Reviewer lenses used | Lens 1 (logic, wiring, removed-behavior, lock-safety), Lens 2 (security, edge-cases, concurrency, allocations, 7-question Go style pass), Lens 3 (spec completeness AC-1..AC-10, all 9 departed design documents, RFC 4271/7911/7947/9234, docs & test coverage) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | NOTE | `parseBGPBlackhole` returns `(bgpBlackholeConfig, bool, error)` where its sole caller ignores the `bool` presence flag (return width style note; no correctness/safety impact) | `internal/component/bgp/plugins/filter_community/filter_community.go:552` | Recorded as non-blocking NOTE |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/filterapi/definition_notice.go`, `definition_notice_test.go` | Yes | `ls -l`: 14731 bytes, 8816 bytes (2026-12-03) |
| `internal/component/bgp/plugins/rib/rib_reconcile_local.go`, `rib_reconcile_local_test.go` | Yes | `ls -l`: 15363 bytes, 14637 bytes (2026-12-03) |
| `internal/component/bgp/plugins/role/filter_event_test.go` | Yes | `ls -l`: 5516 bytes (2026-12-03) |
| `internal/component/bgp/reactor/policy_reload_reconcile.go`, `policy_reload_reconcile_test.go` | Yes | `ls -l`: 10797 bytes, 47678 bytes (2026-12-03) |
| `internal/le/interoplab/bgp/{check_export_policy_reload.go,check_export_policy_reload_predicate.go,check_export_policy_reload_test.go,register_export_policy_reload.go}` | Yes | `ls -l`: 6867, 8586, 13142, 403 bytes (2026-12-03) |
| `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/{ze.conf,ze-reload.conf,frr.conf}` | Yes | `ls -l`: 2343, 1632, 1036 bytes (2026-12-03) |
| `test/reload/{bgp-filter-export-reload-readvertise,bgp-rib-export-policy-reload-readvertise,bgp-filter-export-reload-next-update-only,bgp-role-export-reload,bgp-filter-community-reload}.ci` | Yes | `ls -l`: 11532, 10264, 8859, 11757, 6848 bytes (2026-12-03) |
| `website/changes/fragments/bgp-export-policy-reload-readvertise.md` | Yes | Created in Commit A with valid front matter (`spec`, `topic: BGP`, `feature: bgp-protocol`, `found-by: review`) and all 6 headings |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | External egress filter edits emit `apply`/`rollback` watermarks and `commit` reconciliation on RS/RR peers without taking `r.mu` | Source verified: `filterapi/definition_notice.go:214,316`, `reactor/reactor_filter_events.go:70-141`, `plugins/{filter_community,filter_family,filter_modify,filter_remove_private_as,role}/*`; `-race` PASS + `bgp-filter-export-reload-readvertise.ci` (80/80 stress-repro) + `bgp-role-export-reload.ci` + `bgp-filter-community-reload.ci` + `bgp-filter-export-reload-next-update-only.ci` |
| AC-2 | Non-`final` `ExportPolicy` edits reconcile ordinary selected `bgp-rib` peers without session flap | Source verified: `reactor/peer_settings_apply.go:704`, `policy_reload_reconcile.go:211,315`; `TestExportPolicyReloadReconcilesSelectedDestination` `-race` PASS, `bgp-rib-export-policy-reload-readvertise.ci` (80/80 stress-repro), FRR interop GREEN (`3m52s`) & revert RED |
| AC-3 | Peer-configured static/default/plugin routes reconcile, suppress unchanged, withdraw on genuine reject (`!failed`), preserve on fail-closed (`failed == true`) | Source verified: `reactor/peer_static_wire.go:297-440`, `peer_initial_sync.go:1284`, `egress_inject_filter.go:98`, `session_write.go:644`; `TestExportPolicyReloadReconcilesConfiguredStatic` `-race` PASS, `bgp-rib-export-policy-reload-readvertise.ci`, FRR interop |
| AC-4 | Hidden `reconcile-export-local` replays non-selected non-config-static `LocalOrigin` `ribOut` entries via fail-closed `stampReplayInput` + `ReconcileMeta` | Source verified: `plugins/rib/rib_reconcile_local.go:41-483`, `rib.go:2189`, `rib_commands.go:230`, `cmd/update/update_text.go:1400`, `reactor/session_ownership.go:678`; `TestReconcileExportLocalReplaysOnlyNonSelectedLocal` `-race` PASS (`1.528s`), `./le plugin declarations check` clean |
| AC-5 | Rolled-back reloads preserve Apply/Rollback watermarks and emit zero UPDATEs/withdrawals | Source verified: `filterapi/definition_notice.go:239,267`, `reactor/policy_reload_reconcile.go:122`, `plugin/register.go:474,486`; `TestDefinitionPublisherCommitAndRollback`, `TestExportPolicyReloadCommitEnqueuesAndRollbackDiscards`, `TestFilterCommunityEmitsScopedOnCommitOnly`, `TestRoleFilterDefinitionCommitAndRollback` `-race` PASS |
| AC-6 | Peer/group-scoped filter edits and single-peer edits leave unaffected peers silent | Source verified: `plugins/filter_community/filter_community.go:396-547`, `reactor/reactor_filter_events.go:104-200`; `TestExportPolicyReloadUnaffectedPeerSilent` `-race` PASS, `bgp-filter-export-reload-readvertise.ci` (peer C `updates-sent:2`) |
| AC-7 | Dynamic group template export edits reconcile running dynamic peers in place | Source verified: `reactor/reactor_dynamic.go:367-395`, `peer_settings_apply.go:704`; `TestExportPolicyReloadDynamicGroupTemplate` `-race` PASS |
| AC-8 | Single coalescing worker handles overlapping commits, session/reactor stop cancellation, non-blocking enqueue, zero `r.mu` | Source verified: `reactor/policy_reload_reconcile.go:28-277`, `reactor.go:1694`, `session.go:1002`, `session_connection.go:442`; `TestExportReconcileWorkerCoalesceCancelAndNonBlocking` + `TestFilterDefinitionEventTakesNoReactorLock` `-race` PASS (20x stress 0 races) |
| AC-9 | Explicit RS/RR peer lacking `bgp-adj-rib-in` reconciles configured & FlowSpec routes and logs coded WARN with exact fix | Source verified: `reactor/policy_reload.go:138-145`, `adj_rib_out.go:585`; `TestExportPolicyReloadReconcilesRSRoutes` `-race` PASS |
| AC-10 | Third-party external filter plugin emitting `bgp:filter-definition-changed` (`phase: "commit"` or empty `phase`) reconciles matching peers identically | Source verified: `reactor/reactor_filter_events.go:72-82`; `TestExportPolicyReloadExternalFilterEvent` `-race` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Committed reload editing `community` tag on an RS peer -> `filter_community` `OnConfigCommitted` -> `exportReconcileWorker` -> `RelayStoredRoute` | `test/reload/bgp-filter-export-reload-readvertise.ci` | Read file lines 1-431: reloads `config2.conf` (peer-b tag `TAG1 -> TAG2`) and `config3.conf` (`DENY-10-MATCH`), asserts B re-tag (`FDE80002`) and withdrawal (`180A0000`) while A has `updates-received:1` and unaffected C stays at `updates-sent:2`; 80/80 stress-repro + promoted PASS |
| Committed reload editing export filter chain on an ordinary selected `bgp-rib` peer -> `completeBGPTransaction` / `OnConfigCommitted` -> `reconcileSelectedExport` + `reconcileConfiguredRoutes` | `test/reload/bgp-rib-export-policy-reload-readvertise.ci` | Read file lines 1-384: reloads `config2.conf` (`modify EXPORT-ATTRS` MED `100 -> 200`) and `config3.conf` (`EXPORT-ALLOW` rejects `10.0.0.0/24`), asserts both learned and static routes update and `10.0.0.0/24` withdraws without session reset; 80/80 stress-repro + promoted PASS |
| Committed reload editing `role { export ... }` -> `role` `OnConfigCommitted` -> `bgp-role:otc-egress` `phase: "commit"` -> destination reconciliation | `test/reload/bgp-role-export-reload.ci` | Read diff in `52c8a64960`: asserts U1 re-advertises at `seq=2` after `config2.conf` while keeping pre-reload suppression, never-withdrawn reject, and learned-role preservation across `config3.conf`; `ze-test-judge` approved, PASS |
| Committed reload editing export filter on a peer with configured static routes -> `reconcileConfiguredRoutes` -> FRR wire observation | `test/interop/scenarios/bgp-export-policy-reload-readvertise-frr/` + `test/reload/bgp-rib-export-policy-reload-readvertise.ci` | Read `check_export_policy_reload.go` & `check_export_policy_reload_predicate.go` + `bgp-rib-export-policy-reload-readvertise.ci`; verified live on FRR 10.7.1 (GREEN 3m52s, revert RED at assertion 6) and in `TestExportPolicyReloadReconcilesConfiguredStatic` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Prerequisite storage/event/lock-free plumbing verified on HEAD (`rib_sent_input.go`, `rib_replay_input.go`, `definition_notice.go`, `reactor_filter_events.go`) |
| A-2 | confirmed | `RelayStoredRoute` (`InitialUpdate: true`, `authority: adjOutForwarded`) proven in `TestExportPolicyReloadReconcilesRSRoutes` and `test/reload/bgp-filter-export-reload-readvertise.ci` |
| A-3 | confirmed | Non-blocking buffered enqueue proven in `TestExportReconcileWorkerCoalesceCancelAndNonBlocking` (`-race` PASS) |
| A-4 | confirmed | All 5 egress filter plugins wired via `filterapi.DefinitionTx` / `OnConfigCommitted` and proven in unit tests (`filterapi`, `filter_community`, `filter_family`, `filter_modify`, `filter_remove_private_as`, `role`) and reload `.ci` suite |
| A-5 | confirmed | Unaffected peer silence proven in `TestExportPolicyReloadUnaffectedPeerSilent` and `test/reload/bgp-filter-export-reload-readvertise.ci` (peer C `updates-sent:2`) |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| `docs/architecture/core-design.md` (Section 18a & Policy Filter Chain — 2 `departs` rows) | Read lines 2070-2135 & 4240-4300; both sections updated in `2681120c93` with source anchors to `policy_reload_reconcile.go`, `reactor_filter_events.go`, `definition_notice.go` | Yes |
| `docs/guide/config-reload.md` ("What Can Change Live" — 1 `departs` row) | Read lines 25-120; updated in `2681120c93` with source anchors for committed egress reconciliation, apply/rollback watermarks, and `bgp-adj-rib-in` requirement | Yes |
| `docs/guide/bgp-policy.md` ("Policy model", "Conditional defaults", "Ingress community rules" — 2 `departs` rows) | Read lines 125-160, 285-330, 595-640; updated in `2681120c93` including peer-scoped RFC 7999 `blackhole` reload reconciliation | Yes |
| `docs/architecture/api/process-protocol.md` ("Filter Insertion" & "Export filter definition change" — 2 `departs` rows) | Read lines 990-1030 & 4050-4150; updated in `2681120c93` with `phase`, `peers`, `groups`, and hidden `reconcile-export-local` | Yes |
| `docs/architecture/api/architecture.md` ("Data Flow: Config to Delivery" — 1 `departs` row) | Verified diff in `2681120c93` lines 491-528; updated with commit-phase reconciliation and source anchors | Yes |
| `docs/plugin-development/handlers.md` ("EmitEvent" — 1 `departs` row) | Verified diff in `2681120c93` lines 754-798; updated with two-phase `apply`/`rollback` + `commit` protocol and legacy empty-phase guidance | Yes |
| `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/meta/{README,filter-community}.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/testing/interop.md` | Updated in `b941c9ee13`, `2681120c93`, and Commit A (interop row 78 with verified FRR 10.7.1 SHA and GREEN/RED discrimination); `./le doc check all` validated all source & digest anchors with 0 Spec 2 errors | Yes |
| Categories answered No (config syntax, CLI commands, wire format, RFC status, metrics, comparison) | Grep confirms zero YANG schema edits, zero new operator CLI commands, zero new metrics, and no `docs/comparison.md` or `standards/rfc/short/` claim contradicted | Yes |

## Core Insight
Separating `bgp:filter-definition-changed` by transaction phase (`"apply"`/`"rollback"` synchronously for AC-8 watermarks vs `"commit"` asynchronously with optional `"peers"`/`"groups"` scoping for wire reconciliation) lets a single backward-compatible event preserve synchronous rollback safety, lock-free `r.publishedPeers()` handling, and non-blocking `OnConfigCommitted` execution simultaneously without inventing a second bus event or duplicating RIB state in the reactor.
