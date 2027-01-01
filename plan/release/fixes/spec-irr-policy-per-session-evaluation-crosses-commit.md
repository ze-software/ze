# Spec: irr-policy-per-session-evaluation-crosses-commit

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | config |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Plugin import filters ship in the first release. A commit that changes two parts of an import policy can let in a route that neither the old nor the new configuration accepts, and the route stays. Additionally, a late import evaluation on a peer removed or restarted by a commit currently leaks orphaned routes into `bgp-adj-rib-in` and `bgp-rib`. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Problem.** BGP judges a received UPDATE by a chain of filters. It takes the
session's chain once, before the first filter runs. A plugin filter later in
that chain answers from the configuration the plugin holds when it is asked. If
a commit completes (or partially applies) between those two moments, one route is
judged partly by the old configuration and partly by the new one. It can then
be accepted although neither configuration accepts it.

**Example.** `acme-check` is a third-party filter running in its own process.
`AS-LON` does not hold `198.51.100.0/24`, and policy statement `NO-TEST-NETS`
rejects that prefix.

| Stage | Session IRR config (`london`) | Import filter chain (`london`) |
|-------|-------------------------------|--------------------------------|
| Before commit | `session { irr { as-set AS-LON; } }` | `filters [ acme-check:origin bgp-filter-irr ]; final accept;` |
| After commit | `session { irr { enabled false; } }` | `filters [ acme-check:origin bgp-filter-irr NO-TEST-NETS ]; final accept;` |

1. An UPDATE for `198.51.100.0/24` arrives. BGP copies the old chain, and the route waits in `acme-check`'s queue.
2. The commit applies and completes. `bgp-filter-irr` drops the old configuration from its `commitWindow` at `config-complete(true)` and now holds only the opt-out configuration.
3. `acme-check` accepts. BGP asks the next member of the old chain, `bgp-filter-irr`. It answers from the new configuration, where the peer is opted out, so the route passes.
4. The old chain holds no `NO-TEST-NETS`, so the route enters `bgp-adj-rib-in` and `bgp-rib`.

Neither configuration accepts this route: the old one rejects it in `bgp-filter-irr`,
and the new one rejects it in `NO-TEST-NETS`. The route stays until the peer
sends it again, because an ordinary import policy change does not re-evaluate
accepted routes.

**Source.** `spec-irr-policy-per-session` (closed in `ee92e1137b`) identified
this gap as Risk `R-6`. Option (a) of Choice `C-2` stated: *"accept it here,
document it, and fix it for all those filters in a spec of its own, written
before this one closes"*. Thomas (2026-12-19): *"approved, number form removed
now, C-2 option a"*. That placed the work in this spec without choosing a
mechanism.

**Goal.** A received route is admitted only when one consistent configuration
accepts it whole. This holds for every import filter whose verdict or route
modification depends on plugin configuration (Ze built-in or third-party, in
the daemon or in its own process), across forward commits and rollbacks, and
a removed or restarted session never leaks a late in-flight evaluation into
`bgp-adj-rib-in` or `bgp-rib`.

**Out of scope:**
- Re-evaluating previously accepted routes already in `bgp-adj-rib-in` / Loc-RIB when an ordinary non-falling import policy edits an unrelated term (`docs/guide/bgp-policy.md`, "Reload behavior").
- Export-side permanent rollback leaks and third-party export `bgp:filter-definition-changed` omissions (`### HEAD Reconciliation (2026-12-31)` Q-7; split into a separate follow-up release fix spec per Thomas's 2026-12-31 `C-3(a)` approval).

### HEAD Reconciliation (2026-12-31)

Read-only verification against current `HEAD` established:

1. **Nothing from this spec has landed on `HEAD`:** `docs/architecture/bgp/filter-irr.md` and `docs/guide/irr-filtering.md` still document the `R-6` limit verbatim; `peer_settings_apply.go` (`swapPeerByImportDecision`) still swaps ordinary import changes via `applyHotSwappableSettingsTracked` without waiting for running evaluations or bumping a commit-crossing generation; `test/reload/` contains no `import-evaluation-crosses-*` tests.
2. **A-1 confirmed (`session_read.go`, `session_coalesce.go`, `filter_ordered.go`):** `runIngressPolicyChainMeta` has a single production caller (`notifyOneMessage` in `reactor_notify.go`), reached for `TypeUPDATE` solely inside `dispatchFrame` or `readAndProcessCoalesced` between `beginFrameAdmission(true)` and `defer endAdmission()`. At most one import evaluation runs per `Session`.
3. **A-2 confirmed forward, INVERTED on rollback (`solver.go`, `executor.go`, `reload_compensation.go`):** Forward `placeZone3Nodes` places all non-routing filter plugins (`!HasRoutingPriority()`) in Phase 5a before BGP (Phase 5b). However, both in-transaction rollback (`OperationExecutor.rollbackApplied`) and outer-reload compensation (`restoreReload`) undo BGP's decomposed operations **first**, and undo coarse filter sections **afterwards**. Any design relying on apply-time state alone hits an inverted window during rollback.
4. **A-3 and Q-1 resolved (`reload.go`, `reload_tx.go`, `restore_reload.go`, `orchestrator.go`):** On diff-bearing reloads where BGP is active (`!deferredRoutingSet`), `appendDecomposingPlugins` adds `bgp` to `affected`, **but**: (a) when only a third-party filter root (`acme-check`) changes, BGP receives zero `OnConfigVerify`, `OnConfigApply`, `OnConfigOperationApply`, or `OnConfigOperationCommit` callbacks; (b) when only `policy/family-filter` or `policy/remove-private-as` changes, BGP receives only a no-op coarse `OnConfigApply` and zero `OnConfigOperationCommit`; (c) on `hasDiff == false` input-operation restores, `bgp` is not added at all; and (d) `sendTransactionReceipt` delivers `config-complete` in alphabetical plugin-name order (`"acme-check"` before `"bgp"`). Therefore `internal/component/plugin/server` (crossing to `bgp/reactor` via a narrow interface type-asserted on `s.Reactor()`, zero `plugin -> bgp` import, matching `restoreImportHolder` in `restore_reload.go`) is the only layer that covers all four commit/rollback paths.
5. **Q-2 and Q-3 resolved (exact import filter census):** Five in-tree plugins (6 filters) judge or modify imports from plugin configuration: `bgp-filter-irr` (`default` / `<AS-SET>`, reject+modify, the only plugin holding `commitWindow` until `config-complete`), `bgp-filter-family` (`<name>`, reject+modify+teardown, installs at `config-apply`), `bgp-filter-remove-private-as` (`<name>`, modify only, installs at `config-apply`), `bgp-filter-community` (`ingress` & `relation`, modify only, installs at `config-apply`), and `bgp-role` (`otc-ingress` reject+modify AND `upstream-asn` reject only, both installed at `config-apply` by `roleConfigTx`). Drift correction: `bgp-gr:llgr-ingress` reads **no** plugin config (only engine fact `llgr-advertised` and `route.Raw()`), and the 5 pure-data policy plugins (`filter_prefix`, `filter_aspath`, `filter_aspath_length`, `filter_community_match`, `filter_path_asn`) compile directly into the chain closure (no gap). Modify-only filters still cause cross-commit phantom accepts via `policyview` read-after-set with downstream statements, and modifying filters cannot intersect two configs like `bgp-filter-irr`'s `commitWindow`.
6. **Q-5 resolved (`sdk_filter_worker.go`, `feea6dd174`):** External Go SDK plugins now execute `filter-update` on a dedicated `filterWorker` goroutine (`filterQueueDepth = 16`) independent of `eventLoop` (`config-*`). Internal `DirectBridge.CallFilterSlot` runs on the session read goroutine with zero `r.mu`, `peer.mu`, or server reload locks held. Three deadlock rules remain mandatory: (a) never wait while any plugin RPC or `EmitEvent` is open (single-threaded non-Go plugins deadlock until `FilterUpdateTimeout`); (b) external queue + exchange latency is up to `5s` admission + `25s` across 5 unsplit 64-route batches = `30s` unsplit (more on frame split), exceeding BGP's `30s` default apply budget; (c) AC-1's phrasing (*"holding its answer until the commit completes"*) deadlocks Candidate A against itself, whereas Candidate B never blocks commits.
7. **Q-6 resolved (orphaned-route bug confirmed on `HEAD`):** When a commit removes/restarts a peer (`P1` -> `P2` at same address/name), `completeRemovals` stops `S1` without waiting for `S1.admissionActive == 0` (`ExternalCaller.CallFilter` takes no `context.Context`) and emits `ReasonPeerRemoved`, deleting `sourceLive[O1]` in `bgp-adj-rib-in` and `peerMeta[O1]` in `bgp-rib` without a tombstone. When the slow filter later answers `accept`, `notifyOneMessage` does not check `captured.tearingDown`, `peer.stopping`, or `peer.removed`; it enqueues the late UPDATE to `deliverChan`, which `DeliveryGraph` routes by `(address, name)` to `P2`'s subscribers, permanently re-creating orphaned routes under `O1` in `bgp-adj-rib-in` and Loc-RIB (whose trailing `announceDown` is then ignored because `O1` was missing / `Session == 0`). Guarding `notifyOneMessage` on teardown/removal fixes this cleanly under any candidate.
8. **Q-7 resolved (export rollback leak discovered on `HEAD`):** Committed export filter edits reconcile via `runExportReconcileWorker` (`phase: "commit"`), but if a commit loosens an export filter at Phase 5a (`config-apply`) and rolls back after sending speculative UPDATEs, `DefinitionTx.Rollback` emits `phase: "rollback"` (`enqueue = false` in `reactor_filter_events.go`) and `CompleteExportReconcileTx(txID, false)` discards pending entries, leaving those routes permanently advertised on the wire. Third-party export filters omitting `bgp:filter-definition-changed` also miss reconciliation. Per Thomas's 2026-12-31 approval (`C-3(a)`), this is split into a separate follow-up release fix spec rather than folded here.
9. **Multi-VRF alignment:** `bgp/reactor` and `bgp-filter-irr` are VRF-aware across `default` and named network instances (`Option B2`), whereas `restore_admission.go` still iterates only `r.peers` and `r.dynamicGroups`. Because settled `C-1(a)` brackets the shared reload seqlock/generation fence globally on `Reactor`, it covers every network instance uniformly without touching `restore_admission.go`.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - "Captured-session admission stops", "Configuration restore admission", "In-place import invalidation (RFC 8212 D-2)"
  -> Constraint: a receipt proves no admission is active on one session (`PauseAdmission`), not downstream subscribers/writers, and caps deadline to `min(txDeadline, HoldBudget.Expires) - reserve` (cannot extend unarmed/expired timers)
  -> Constraint: `PauseAdmission` pauses new incoming UPDATE admission on that session for the duration of the wait; unaffected peers continue normally
- [ ] `docs/architecture/config/transaction-protocol.md` - "Completion", "Rollback ordering", "Operation commit"
  -> Constraint: `config-complete` runs in alphabetical participant order (`reload_tx.go`), **after** outer candidate publication is already irreversible on acceptance, and **after** both BGP op undo and coarse section rollback on rejection
  -> Constraint: on rollback (`rollbackApplied` and `restoreReload`), BGP restores its old chain **before** coarse filter plugins receive `config-rollback`
  -> Constraint: third-party filter root edits and `policy/<type>` edits never invoke BGP `OnConfigOperationCommit`, so any commit-wide coordination belongs in `plugin/server`, not `OnConfigOperationCommit`
- [ ] `docs/architecture/core-design.md` - "Policy Filter Chain", and Design decisions rows of 2026-11-30 and 2026-12-01 on peer list and live changes
  -> Constraint: never take `r.mu` or wait for a plugin under `r.mu` inside event handlers (`onFilterDefinitionChanged`); a live-swappable neighbor keeps its session
- [ ] `docs/architecture/api/process-protocol.md` - "Export filter definition change", "Filter Declaration"
  -> Constraint: ordinary import policy swaps have no post-commit re-evaluation of already-accepted routes, unlike export reconciliation
- [ ] `docs/architecture/bgp/filter-irr.md` - "While a commit applies, every configuration in play must accept a route."
  -> Constraint: `bgp-filter-irr` uses `commitWindow` (`config-apply` -> `config-complete`) and already states the R-6 cross-commit limit that this spec retires
- [ ] `docs/plugin-development/protocol.md` - "The filter-update batch"
  -> Constraint: `filter-update` is a published wire protocol (`pkg/plugin/rpc` + JSON batch RPC) used by non-Go external plugins; changing it forces protocol updates across non-Go plugins

**Key insights:**
- Every received UPDATE's import evaluation runs inside `beginFrameAdmission` / `endAdmission` (`A-1` confirmed), giving a single choke point in `bgp/reactor`.
- Waiting inside `config-complete` cannot refuse a commit because candidate publication happens *before* `completeBatches` in `finishWithLock`; under settled `C-1(a)` (Candidate B), bumping/fencing a reload generation in `plugin/server` across `config-apply -> completeBatches` / `rollback` cleanly avoids alphabetical `config-complete` races and covers every VRF, filter plugin, and rollback path without importing `bgp` into `plugin`.
- `filter_irr`'s multi-config `commitWindow` cannot generalize to modify-only filters (`filter_community`, `filter_remove_private_as`) or non-Go third-party plugins.

## Current Behavior (MANDATORY)

**Source files verified on `HEAD`:**
- [ ] `internal/component/bgp/reactor/filter_ordered.go` - `runIngressPolicyChainMeta` reads `peer.settings.ImportPolicy`, `peerAS`, `external`, `localAS` under `peer.mu.RLock()`, releases `peer.mu`, and calls `runLibraryChain` (sole production caller: `notifyOneMessage` in `reactor_notify.go`)
- [ ] `internal/component/bgp/reactor/session_read.go` - `dispatchFrame` opens `beginFrameAdmission(TypeUPDATE)` .. `defer endAdmission()` around `processMessage` / `processValidatedMessage`
- [ ] `internal/component/bgp/reactor/session_coalesce.go` - `readAndProcessCoalesced` merges equal-attribute IPv4 unicast UPDATEs inside `beginFrameAdmission` .. `defer endAdmission()` (including early buffer-exhaustion flushes)
- [ ] `internal/component/bgp/reactor/peer_settings_apply.go` - `swapPeerByImportDecision` dispatches `importDecisionFalls` (`swapImportFalling`), `importDecisionRises` (`swapImportRising`), or `applyHotSwappableSettingsTracked` (no admission pause or generation bump on ordinary import edits)
- [ ] `internal/component/bgp/reactor/peer_removal.go` - `removalLocked` / `completeRemovals` stops `Session` (`Teardown`, `stopAdmission`, `ReasonPeerRemoved`) without waiting for `admissionActive == 0`
- [ ] `internal/component/bgp/reactor/reactor_notify.go` - `notifyOneMessage` does not re-check `captured.tearingDown`, `peer.stopping`, or `peer.removed` after `runIngressPolicyChainMeta` returns, causing Q-6 orphaned routes on peer removal/restart
- [ ] `internal/component/bgp/reactor/session_flow.go` - `PauseAdmission`, `beginFrameAdmission`, `endAdmission`, `stopAdmission`
- [ ] `internal/component/bgp/reactor/restore_admission.go` - `HoldRestoreImports` pauses affected peers in `default` instance only (unchanged under settled `C-1(a)`)
- [ ] `internal/component/bgp/reactor/source_policy_reload.go` - `prepareImportInvalidation`, `CheckSourcePolicyTx`, `CompleteSourcePolicyTx` (bounded wait + operation commit refusal precedent for D-2 falling-import transitions)
- [ ] `internal/component/bgp/reactor/reactor_filter_events.go` - `onFilterDefinitionChanged` handles export policies only; `phase: "rollback"` bumps watermark with `enqueue = false`
- [ ] `internal/component/bgp/policychain/external.go` - `judgeExternal` invokes `route.Caller.CallFilter` with no `context.Context` (returns `decl.OnError` on transport error)
- [ ] `internal/component/plugin/ipc/filter_slot.go` - `PluginConn.CallFilter`: synchronous `DirectBridge.CallFilterSlot` internal; `5s` admission timeout + `SendFilterUpdate` external
- [ ] `internal/component/plugin/ipc/filter_batch.go` & `filter_batch_bytes.go` - `filterQueueDepth = 256`, `rpc.FilterUpdateBatchMax = 64`, `rpc.FilterUpdateTimeout = 5s`, `exchange` frame splitting at `16 MiB`
- [ ] `pkg/plugin/sdk/sdk_filter_worker.go` - `filterWorker` runs external `filter-update` batches on a dedicated goroutine (`filterQueueDepth = 16`) independent of `eventLoop` (`config-*`)
- [ ] `internal/component/plugin/server/reload.go` & `reload_tx.go` & `reload_compensation.go` - `appendDecomposingPlugins`, `finishWithLock`, `completeBatches`, `completeRolledBack`, `restoreReload`, `sendTransactionReceipt` (alphabetical plugin order)
- [ ] `internal/component/plugin/server/restore_reload.go` - `restoreCutover` / `RestoreBGPAdmission` via narrow `restoreImportHolder` interface on `s.Reactor()`
- [ ] `internal/component/config/transaction/orchestrator.go` & `solver.go` & `executor.go` - `runOperationPath`, `placeZone3Nodes`, `rollbackApplied`, `Commit`
- [ ] `internal/component/bgp/filterapi/definition_notice.go` & `plugins/role/config_tx.go` & `plugins/filter_irr/{snapshot,window,live_restore}.go` - `DefinitionTx` installs immediately at `config-apply` (export notice on `config-committed`); only `filter_irr` keeps `commitWindow` through `config-complete`

**Queue bound for one external filter on `HEAD`:**

| Step | Bound (`HEAD`) |
|------|----------------|
| Wait for queue admission in `CallFilter` | `5s` (`rpc.FilterUpdateTimeout`), then `on-error` |
| Queue depth (`filterQueueDepth`) | `256` routes (`4 * rpc.FilterUpdateBatchMax`) |
| Routes in one exchange (`rpc.FilterUpdateBatchMax`) | `64` routes (or fewer if `exchange` splits at `rpc.MaxMessageSize` = 16 MiB) |
| Timeout per exchange | `5s` (`rpc.FilterUpdateTimeout`) |

Worst-case unsplit wait once admitted is `5` exchanges (`1` running + `4` queued batches) = `25s` (`30s` including admission wait; longer when large routes split into sub-batches). Each additional external process filter adds its own queue bound.

**Import plugin filter census (`HEAD`, Q-2 / Q-3):**

| Plugin | Import filters | Own config? | Verdict capability (`Q-3`) | Apply timing (`HEAD`) |
|--------|----------------|-------------|--------------------------|-----------------------|
| `bgp-filter-irr` | `default`, `<AS-SET>` | Yes | Reject + Modify | `commitWindow` until `config-complete` |
| `bgp-filter-family` | `<name>` (`NamePattern`) | Yes | Reject (+ Teardown) + Modify | Immediate at `config-apply` |
| `bgp-filter-remove-private-as` | `<name>` (`NamePattern`) | Yes | Modify only (`as-path` strip) | Immediate at `config-apply` |
| `bgp-filter-community` | `ingress`, `relation` | Yes | Modify only (communities) | Immediate at `config-apply` |
| `bgp-role` | `otc-ingress`, `upstream-asn` | Yes | Reject/Withdraw + Modify (`otc-ingress`), Reject (`upstream-asn`) | Immediate at `config-apply` |
| `bgp-gr` | `llgr-ingress` | **No** (reads `llgr-advertised` + wire only) | Modify only (`stale=2`) | N/A (no config dependency on import) |

**Behavior to preserve:**
- A live-swappable import policy commit keeps the BGP session up (`2026-12-01` ruling).
- Peers untouched by a reload keep processing UPDATEs (no global reactor pause; `r.mu` never waits on plugins).
- Live restore holds, deadlines, and fail-closed recovery (`HoldRestoreImports`, `restoreCutover`).
- Accepted UPDATEs with no commit running take zero new locks and make zero new allocations in the steady state.

**Behavior to change:**
- No received UPDATE may enter `bgp-adj-rib-in` / `bgp-rib` on a verdict mixed from two configurations (across apply, completion, or rollback), across all 5 config-driven import plugins, third-party Go SDK filters, and non-Go external filters.
- A removed or restarted peer never publishes an in-flight import evaluation result after teardown starts (`Q-6`).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Session admission counter | `internal/component/bgp/reactor/session_flow.go` `beginFrameAdmission`, `endAdmission`, `PauseAdmission` | Counts the running UPDATE evaluation on a session and lets a caller pause new ones | extends: `beginFrameAdmission` / `endAdmission` already fence every received UPDATE (`A-1`), preserving admission tracking around the generation-fenced `notifyOneMessage` loop under `C-1(a)` |
| Restore import hold | `internal/component/bgp/reactor/restore_admission.go` `HoldRestoreImports` | Pauses peers referencing filter owners (default instance only) across restore cutover | does not apply to normal filter commits (remains unchanged for live restore `AC-7` under settled `C-1(a)`) |
| Server -> Reactor interface bridge | `internal/component/plugin/server/restore_reload.go` `restoreImportHolder`, `reload_tx.go` `BindConfigTransaction` | Coordinates BGP reactor hooks from `plugin/server` without `plugin -> bgp` package imports | extends: adds narrow reload-generation / import-fence methods on `s.Reactor()` |
| Import invalidation | `internal/component/bgp/reactor/source_policy_reload.go` `prepareImportInvalidation`, `CheckSourcePolicyTx` | Pauses one session on falling import decision (`D-2`) and fails commit if budget expires | does not apply to general filter commits (not invoked on third-party or `policy/<type>` edits), remains unchanged for D-2 |
| IRR commit window | `internal/component/bgp/plugins/filter_irr/window.go` `commitWindow`, `snapshot.go` `rulingOf` | Keeps prior IRR configs in play from `config-apply` through `config-complete` | does not extend to other filters (cannot intersect modifying filters or non-Go external plugins); remains for `bgp-filter-irr` |
| Dedicated SDK filter worker | `pkg/plugin/sdk/sdk_filter_worker.go` `filterWorker` | Runs external `filter-update` batches on a separate goroutine from `eventLoop` (`config-*`) | does not apply as a cross-commit guard, but prevents Go SDK `filter-update`/`config-*` self-deadlock (`Q-5`) |
| Export reconciliation | `internal/component/bgp/reactor/reactor_filter_events.go` `onFilterDefinitionChanged` | Re-evaluates sent routes on committed export filter edits (`phase: "commit"`) | does not apply to inbound acceptance; `phase: "rollback"` permanent leak split to a separate follow-up release fix spec per `C-3(a)` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | "With no daemon running, a command that parses a config starts each declared external progr" | agrees | Unaffected by server reload fence and reactor import guard. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | "Every Ze routing plugin (" | agrees | Unaffected by server reload fence and reactor import guard. |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-sessi" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "A condition-flip rebuild of a direct row (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Preserve LLGR_STALE on every further advertisement of a route whose received COMMUNITIES c" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Toward an IBGP neighbour without LLGR whose" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "Record the exact count, latest reason and time for each peer and route refusal class. Upda" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "When next-hop self resolves to an IPv6 address for an IPv4 nlri add route, the BGP reactor" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A commit fails when it configures a feature that programs only the Linux kernel, or that r" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Every data-plane selector names the plane it programs," | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under se" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "are BGP engine steps compiled into" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Within an export chain, explicit next-hop sets (" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Explicit next-hop addresses in" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Auto-appended trailing" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "published through one queryable implied-filter seam carrying direction, position," | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze always starts. The configuration of one service never makes" | agrees | Preserved (failed reloads roll back whole cleanly without accepting half-applied import policy). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "reports the mismatch with its fix. A commit, a reload and" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two rows of 2026-11-26 above hold for the additional services only. The essential serv" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Each plugin registers its own implied entry in" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "When a plugin whose" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The reactor's subscriber of" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cann" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An accepted configuration commit retries every BGP neighbour whose effective definition re" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A firewall term's" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Table-0 MPLS ingress pushes flow through" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze provides the built-in" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A BGP prefix-list entry may name an address group (" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze accepts by default a second BGP session whose neighbor presents a router-id that anothe" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze never starts with a policy route (" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start pa" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "By default a long-lived stale route is to be withheld from every BGP neighbor that did not" | agrees | Unaffected by server reload fence, reactor re-evaluation, and peer-removal teardown guard. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `## Subsystems changed` | "The RIB owes no order between different prefixes it sends together: selected output to one" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/route-selection.md` | Design decisions | `## Subsystems changed` | "The BGP RIB resolves next hops against directly connected networks without the operator wr" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "modifies an existing config line (such as inserting automatic members into a" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Everything on the bus is a participant named by its configuration path. A participant regi" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list written on a participant replaces the destinations its messages have by registration;" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list limits who may address a participant. Absent means everybody; present and empty means" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "A send and a receive allow-list of message names (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "What is written on the participant and what is written in the" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "One display shows every registered default beside what the operator wrote, the defaults a" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only, while continuing to requi" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "REST, gRPC and" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Route distribution that is not normal BGP distribution is controlled on the bus only, neve" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "An origin NLRI that carries an explicit" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The dissemination role" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "An API config" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Every engine operation names the message it carries or" | agrees | Unaffected (`filter-update` event/profile contracts unchanged under settled `C-1(a)`). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect eve" | agrees | Unaffected (`filter-update` event/profile contracts unchanged under settled `C-1(a)`). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "At boot, a plugin that only an optional dependency edge loads (one the config does not nam" | agrees | Unaffected (`filter-update` event/profile contracts unchanged under settled `C-1(a)`). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Narrow exception to the 2026-11-23 bus-filter profile rule:" | agrees | Unaffected (`filter-update` event/profile contracts unchanged under settled `C-1(a)`). |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | `## Subsystems changed` | "should treat process" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The pipe wins: a command path names the subject and stops; scope, presentation and format" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A pipe operation works on the answer of the command before it. It may narrow that answer," | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "output, a record holding scalar keys beside a nested list renders its scalar key-value blo" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "are retired into" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Interface admin state (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The shell commands" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Each operational subject owns one rich, logically nested data tree. Its bare default print" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Human rendering (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Identity-keyed maps no longer exist in" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "field names across all five" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Uniform route payload shape and pipe lookup: every BGP route row," | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every command that has" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "When the one word typed after a command names a view that command registers (one of its pi" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A word left over after a command's declared grammar, and after the view-word or default-se" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every command declares, for each of its" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "key has the BGP address family as its type (the" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Before the first release Ze owes no backward compatibility to its own earlier command spel" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A command may not" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A configured object whose name is the word of a child command, below a command that select" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The one word typed after" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "is pre-processing: it narrows the command's own data, in the daemon or the plugin, before" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The BGP peers are their own subject," | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answers the peer rows themselves, a list, not the overview record, so pipes act on the row" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answers the BGP summary as the summary command of the other NOSes does (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ", the state cell of each peer of" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A transition row of" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every operational JSON key and every displayed CLI table heading is plain English, lowerca" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | ", the default key is" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Thomas said (voice-transcribed) “we also want to be able to filter per the destination ip" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "selects peers in remote AS 65001." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "selects a configured name only. A remote address, list or address pattern belongs to" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A named commit holds announcements through its own action," | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "The short form at the edge of the tree is a screen display only. On a screen an operator r" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A list the printer groups into one multi-entry block prints its entry on the list's own li" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A validation hint whose line is the line that opens a context (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A deactivated list entry never shares its key with another entry of the same list. Every e" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "refuses a config name the folder's store holds as a stored config, before the editor opens" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "of a BGP peer, a group and a dynamic group holds" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A BGP configuration where the address of a single peer is inside the" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know, in" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "we should use/store the hash of the yang we pre-compiled and check against it to prevent t" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A fresh download generates the built-in YANG cache on its first build. Git tracks the sour" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The interactive CLI and config editor follow shell key conventions: Ctrl+C cancels active" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses)" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "BGP BFD leaves (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes: Standardize all BFD clien" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A session editor (SSH, attached console) offers adoption when it opens: it lists the other" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The adoption offer" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Adopting requires the" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Only the sessions" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The config editor's session verbs are verb first:" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The allow and" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "WireGuard, whose socket" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "is Ze's one named list of addresses and prefixes. Every config leaf where an operator writ" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Refuse the commit:" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ", may stand alone in any address list and means nobody:" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A deny, drop or reject rule whose own address list is the literal" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ": a deny, drop or reject rule that names an address group holding" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Every named definition a config references by" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An address group names each source of its members by the form of its entries:" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A list may name a defined empty group alongside other members. With" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Keep `address-group` with" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A nonempty group with no address of the table’s family is refused even beside usable liter" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The longest matching prefix wins across service" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Equal-length matches on both service lists deny access. This applies to literals and expan" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A management access change that would lock out the committing session requires a confirmed" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Protect the entire" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Investigate chained set lookups and XFRM marks before setting any expansion limit on local" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An address group has at most one membership source among" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "accepts HTTP and HTTPS without a scheme warning. HTTPS verifies the certificate and hostna" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Use the group-level" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ". Refuse inversion on an empty placeholder or explicit" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The 2026-12-12 row above is narrowed under the Linux" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | ", referenced as" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "as a 6th mutually exclusive firewall-augmented membership source (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-12-18 rows above are superseded where they add" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When the same" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "for the fixed MSS in firewall and policy routing rules, and" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Every service that contacts a configured server states the source address of its packets:" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The source address of the row above is set on each server, not once for the service, and i" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Ze has no built-in" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An IPsec peer that Ze connects to follows the source address rule of a server: its" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Completion lists the" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "On a service that binds its own listeners (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "root protection row above stands with the earlier-configuration start path: startup never" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The shared draft" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Pending changes carry" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When Ze cannot tell what the operator meant, or a commit would override something a collea" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An entry renamed," | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When you delete" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "clears a shared draft that Ze cannot read. It names the users who would lose saved setting" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "works the same way and that the web shows the same message with a checkbox." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Resuming a session" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/meta/role.md` | Design decisions | `## Subsystems changed` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge: the route is with" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "A peer with `rib from disable`" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config sect" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never o" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "ExaBGP wrapper endpoints request" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/guide/graceful-restart.md` | Design decisions | `## Subsystems changed` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "A peer filtered by IRR does not start until its list is downloaded. On a listen range, whe" | agrees | Preserved (`bgp-filter-irr` `PeersWait` startup readiness and `commitWindow` stay intact while R-6 exception is closed). |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "Lists refresh at the configured interval. A refresh that fails keeps the stored list, and" | agrees | Preserved (`bgp-filter-irr` `PeersWait` startup readiness and `commitWindow` stay intact while R-6 exception is closed). |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "A RADIUS or TACACS+ server that stops answering is handled as Nokia SR OS handles it, with" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "Nothing goes to" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support. This supersedes" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Interface and neighbor" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The unit of an" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A peer's link scope is published by the watch fan-out, the configuration reload and the es" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A commit that" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The loss of its" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start interfaces first, then configured SSH independently of BGP, then routing protocols i" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start eligible routing protocols in ascending order of configured" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start configured SSH without waiting for VPP firewall programming. Enforce service access" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Stagger eligible routing protocol starts by one second, starting the first immediately." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "The three ordering decisions of 2026-12-13 govern configuration apply order on boot, recov" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Order BGP in the routing configuration apply sequence by" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "(IP + MPLS) drift checks compare" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "Dataplane drift checks use one subsystem name per dataplane owner (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Whenever a setting has an environment variable, precedence is strictly: (1) command-line o" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Configuration settings remain in their own configuration blocks rather than being placed u" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "The precedence order in the first 2026-12-24 row above is superseded: precedence is strict" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "An environment-only bootstrap variable (with its automatic matching command-line option un" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Syslog accepts hostnames as well as addresses (resolving them through Ze's own DNS client" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Logging configuration lives under" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "supports multiple syslog hosts (each with its own address or hostname and" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `## Subsystems changed` | "Thomas said (voice-transcribed):" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually req" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "End the historical 4.2 api-flow comparison when the first route has been added back after" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "Repair the scoped VPN helper startup race in spec #4. Thomas chose “Fix it within #4”." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "Configuration restore uses the active saved filter records in an existing backup. If a req" | agrees | Preserved (`AC-7` retains `HoldRestoreImports` and `restoreCutover` intact across live restores). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "During a live configuration restore, stage the selected configuration with its filter inpu" | agrees | Preserved (`AC-7` retains `HoldRestoreImports` and `restoreCutover` intact across live restores). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "Keep the BGP graceful-restart marker beside the database: a private host-local record the" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/cli/command-completion.md` | Design decisions | `## Subsystems changed` | "key that declares a value check completes its value from that declaration: the check is th" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | "with an address group: a list fed by DNS names becomes a member source of" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | "Move the bounded change log for sourced address groups from" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | `## Subsystems changed` | "code should only" | agrees | Aligned (`plugin/server` calls `bgp/reactor` only through a narrow interface assertion on `s.Reactor()`, zero cross-package import). |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "A reload that changes the certificate a serving hub's managed listener presents installs i" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "Thomas chose “Allow first provisioning and later edits from the device’s web Config tab”." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `## Subsystems changed` | "The token-position rule for operational commands stays unchanged. BGP family selection fol" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `## Subsystems changed` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `## Subsystems changed` | "rule must declare an explicit disposition (" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `## Subsystems changed` | "run in the order they are written, as firewall terms do, and" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Ze itself never reads or uses" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Ze CLI commands obtain their DNS servers from the local Ze configuration rather than from" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Local CLI DNS configuration lives in the standard" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Static policy groups hold values without per-entry expiry. This applies when policy groups" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "The 2026-12-13 cross-table row above is narrowed under the Linux" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Preserve learned" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `## Subsystems changed` | "The IPsec engine (the" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `## Subsystems changed` | "is a dependent gate of" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `## Subsystems changed` | "Every shipped optional feature is default-on and compile-out-able: it lives in" | agrees | Unaffected by inbound cross-commit policy fencing and peer-removal teardown guard. |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `internal/component/bgp/reactor` | "An UPDATE that waits on a separate-process filter of the old chain while the whole commit completes" | agrees | This spec eliminates the documented `R-6` limit; Phase 4 updates this paragraph once implemented. |
| `docs/architecture/behavior/peer-lifecycle.md` | Captured-session admission stops | `internal/component/bgp/reactor` | "`Session.PauseAdmission(ctx, reserve)` returns an owned receipt only after no semantic admission is active." | agrees | Preserved untouched (`C-1(a)` uses an atomic generation fence on `notifyOneMessage` rather than `PauseAdmission` for normal commits). |
| `docs/architecture/behavior/peer-lifecycle.md` | Configuration restore admission | `internal/component/bgp/reactor` | "Live restore selects peers from both the running and candidate import policies." | agrees | `HoldRestoreImports` restore path remains untouched (`AC-7`) and informs multi-VRF parity. |
| `standards/rfc/short/rfc8212.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC8212-3-1] [SHALL NOT] Routes contained in an Adj-RIB-In associated with an EBGP peer SHALL NOT be considered eligible in the Decision Process if no explicit Import Policy has been applied. (§3)" | agrees | Server fence ensures unconfigured-import EBGP denials cannot be bypassed mid-commit (`AC-1..AC-4`). |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC4271-9.2-8] [SHALL] Any routes in the Loc-RIB marked as unfeasible SHALL be removed (§9.2)" | agrees | `Q-6` teardown guard prevents delayed post-removal evaluations from leaving orphaned unfeasible routes in Loc-RIB (`AC-9`). |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Received UPDATE frame arriving at `Session.readAndProcessMessage` / `readAndProcessCoalesced` (`internal/component/bgp/reactor/`).
- Configuration reload transaction entering `(*Server).reloadConfigLocked` / `runTxCoordinator` / `completeBatches` / `completeRolledBack` / `restoreReload` (`internal/component/plugin/server/`).

### Transformation Path
1. **Steady state (no commit in flight):**
   - `Session` opens `beginFrameAdmission(true)` -> `notifyOneMessage` -> `runIngressPolicyChainMeta` reads generation `g0 = gen.Load()` before reading `ImportPolicy` -> evaluates chain (`CallFilter` internal `DirectBridge` or external `filterBatcher`) -> checks `captured.tearingDown` / `peer.removed` and generation fence (`g0 == gen.Load()`, with reload-active flag false) -> admits routes to `deliverChan`. Zero locks and zero allocations added on fast path.
2. **Settled `C-1(a)` + `C-2(a)` (Server-fenced generation seqlock + re-evaluation + fail-closed retry cap):**
   - `plugin/server` brackets **every** config apply window on `s.Reactor()` (`BeginImportConfigWindow` before Phase 5a section applies start; `EndImportConfigWindow` strictly **after** outer publication + before `completeBatches` `config-complete(true)` on accept, and strictly **after** reverse coarse section rollback + before `completeRolledBack` / `completeBatchesBounded(false)` `config-complete(false)` on rollback), advancing an odd/even monotonic `importGeneration` across all VRFs.
   - Any UPDATE whose `g0` was odd (reload active) OR differs from `gen.Load()` after `runIngressPolicyChainMeta` completes discards that speculative result (does not forward to `recentUpdates`, RS fast path, or `deliverChan`), waits briefly for any in-flight `odd` generation to finish (bounded by `HoldBudget` reserve and `maxCrossCommitRetries`), and re-runs `runIngressPolicyChainMeta` against the settled consistent chain and filter configs.
   - If `maxCrossCommitRetries` or `HoldBudget` reserve exhausts across back-to-back reloads (`C-2(a)`), `notifyOneMessage` fails closed (drops/rejects that UPDATE cleanly without tearing down the Established BGP session). After any passing chain run, `notifyOneMessage` checks `captured.tearingDown`, `peer.stopping`, and `peer.removed` (`Q-6`) before touching `recentUpdates` or `deliverChan`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `plugin/server` -> `bgp/reactor` | Narrow interface type-asserted on `s.Reactor()` (zero `plugin -> bgp` import) | No (design phase) |
| Engine <-> Plugin (`filter-update`) | Existing `DirectBridge` slot / `FilterUpdateBatchInput` RPC (unchanged under settled `C-1(a)`) | No |
| Engine <-> Plugin (`config-*`) | Existing transaction verify/apply/rollback/complete sequence (ordered around `BeginImportConfigWindow`/`EndImportConfigWindow`) | No |

### Changed-Wire Census

**Search evidence:** scope `internal/`, `pkg/`, `examples/plugin/`, `test/`, `docs/plugin-development/` (Go, YANG, Python, `.ci`, and Markdown); terms `filter-update`, `FilterUpdate`, `OnFilter`. Positive controls and exact site census:
- **Schema & Public API (`pkg/`):** `internal/core/ipc/yang/ze-plugin-callback.yang` (`rpc filter-update`), `internal/core/ipc/yang/ze-plugin-engine.yang` (`FilterDecl`), `pkg/plugin/rpc/types.go` (`FilterUpdateInput`, `FilterUpdateOutput`, `FilterUpdateBatchInput`, `FilterUpdateBatchOutput`), `pkg/plugin/rpc/filter_batch_size.go` (`JSONSizeBound`), `pkg/plugin/rpc/filter_slot.go`, `pkg/plugin/sdk/sdk_callbacks.go` (`answerFilterBatch`), `pkg/plugin/sdk/sdk_filter_worker.go` (`filterWorker`), `pkg/plugin/sdk/filter_conformance.go`.
- **Engine Writers:** `internal/component/bgp/policychain/external.go` (`judgeExternal`), `internal/component/bgp/reactor/filter_library.go` (`CallFilter`), `internal/component/plugin/server/server.go` (`CallFilterUpdate`), `internal/component/plugin/ipc/filter_slot.go`, `internal/component/plugin/ipc/filter_batch.go`, `internal/component/plugin/ipc/filter_batch_bytes.go`.
- **In-Tree Plugin Readers (7):** `filter_irr`, `filter_family`, `filter_remove_private_as`, `filter_community`, `role`, `gr`, `rs`.
- **Examples, Interop, Fixtures & `.ci` Tests:** **0** occurrences in `examples/plugin/`; **1** inline Python doc example (`docs/plugin-development.md` `Watch`); **9** Python external plugin `.ci` tests under `test/plugin/filter-wire-*.ci`; **14** Go fixtures under `internal/test/fixture/`; `internal/test/plugins/fakefilter/fakefilter.go`; `internal/test/plugins/filterwirecases/filter.go`; **3** interop helpers (`internal/le/interoplab/bgp/`).
- **No wire changes:** under settled `C-1(a)` (Candidate B generation seqlock), **zero** wire schemas, `pkg/plugin/rpc` structs, or non-Go wire parsers change (`filter-update` bytes on the wire remain identical).

### Integration Points
- `internal/component/plugin/server/reload_tx.go`, `reload_compensation.go`, `reload.go` -> new `s.Reactor()` narrow interface methods (`importCommitFencer`) bracketing apply and rollback/completion.
- `internal/component/bgp/reactor/reactor.go`, `filter_ordered.go`, `reactor_notify.go`, `peer_settings_apply.go` -> atomic reload seqlock/generation fence + `Q-6` post-chain teardown/removal guard.
- `internal/component/bgp/reactor/reactor_api.go` -> `reactorAPIAdapter` implementing the narrow server interface across all VRF instances.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Every received UPDATE enters `beginFrameAdmission`/`notifyOneMessage` (`A-1`), and every config apply/rollback flows through `plugin/server` reload brackets (`A-3`) |
| No unintended coupling (components stay isolated) | Yes | `internal/component/plugin` MUST NOT import `internal/component/bgp`; coordinates solely via narrow `importCommitFencer` interface assertion on `s.Reactor()` matching `restoreImportHolder` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `beginFrameAdmission`/`endAdmission` and `plugin/server` -> `s.Reactor()` interface assertion pattern; no per-plugin `commitWindow` copies |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Fast-path `notifyOneMessage` / `runIngressPolicyChainMeta` reads one atomic `uint64` load (`0` locks, `0` allocs/op) and `filter-update` wire bytes stay unchanged |
| Registration over hardcoding, outbound (`ai/rules/plugins.md`) | Yes | No per-plugin/filter switch or registry change needed; `plugin/server` brackets all reload participants uniformly |
| Registration over hardcoding, inbound (`ai/rules/principles.md`) | Yes | Searched `internal/component/plugin/server/` (`reload.go`, `reload_tx.go`, `reload_compensation.go`, `restore_reload.go`) and `internal/component/bgp/reactor/`; fencing applies generically to every filter plugin (internal, external Go SDK, third-party wire) without naming individual plugins |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Every import evaluation of a received UPDATE runs inside `beginFrameAdmission` / `endAdmission` | Exhaustive trace: `runIngressPolicyChainMeta` (`filter_ordered.go`) has sole prod caller `notifyOneMessage`, reached for `TypeUPDATE` only from `dispatchFrame` (`session_read.go`) or `readAndProcessCoalesced` (`session_coalesce.go`) | An unguarded entry point would bypass re-evaluation | Unit test verifying `admissionActive == 1` across both coalesced and non-coalesced readers | confirmed by source |
| A-2 | Forward `placeZone3Nodes` applies non-routing filters before BGP (`Phase 5a` -> `5b`), whereas rollback reverses order (`BGP` before filters) | Verified in `solver.go`, `executor.go` (`rollbackApplied`), and `reload_compensation.go` (`restoreReload`) | Any rollback window assumption assuming filter rollback precedes BGP fails | Unit/functional test covering in-flight evaluation across rollback (`AC-2`) | confirmed by source |
| A-3 | A commit can mutate a filter plugin without running BGP's `OnConfigVerify`, `OnConfigApply`, or `OnConfigOperationCommit` (third-party root or `policy/<type>`) | Verified in `reload.go` (`appendDecomposingPlugins`), `orchestrator.go`, `executor_ack.go` (`owners(ops)`) | Placing the fence in BGP apply/operation-commit would silently miss third-party and `policy/<type>` filters | Functional `.ci` tests covering standalone third-party root and `bgp-filter-family` (`AC-1`, `AC-4`) | confirmed by source |
| A-4 | Under settled `C-1(a)` (Candidate B), re-evaluated filters are pure functions or idempotent across aborted evaluations (only held/rejected side-effects re-apply cleanly on the winning pass) | Audited 6 import plugins: `filter_family`, `filter_remove_private_as`, `filter_community`, `role` are pure per-UPDATE; `filter_irr` holds/drops per-prefix in `readmitter` cleanly on retry; `bgp-gr:llgr-ingress` is stateless | Third-party external filter counting routes may increment counters twice on commit-crossing UPDATEs | Document double-evaluation possibility for cross-commit retries in `docs/plugin-development/protocol.md` (`AC-5`) | verified for in-tree plugins |
| A-5 | `finishWithLock` completes all `config-apply` / rollback steps before `sendTransactionReceipt(..., accepted)` lets plugins retire old `commitWindow` state | Verified in `reload_tx.go`, `reload_compensation.go`, `filter_irr/window.go` | Early dropping of old `commitWindow` before fence settles reopens race | Functional test `import-evaluation-crosses-commit` / `rollback` | confirmed by source |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Under `C-1(a)` (Candidate B), back-to-back commits cause unbounded re-evaluation retries or HoldTimer expiry | Retry loop on rapid config pushes | Cap retries per UPDATE (`maxCrossCommitRetries`) and wait/re-check under bounded session `HoldBudget` reserve; fail closed without dropping BGP session (`C-2(a)`) |
| R-2 | Waiting inside an open plugin callback or `EmitEvent` deadlocks single-threaded non-Go external plugins (`Q-5`) | Filter times out at `5s` during commit | Fence/wait strictly in `plugin/server` *outside* all plugin RPC calls, never under `r.mu` or `onFilterDefinitionChanged` |
| R-3 | Slow filter returns after `completeRemovals` stops `P1` and installs `P2` at same address, leaking orphaned routes under `O1` (`Q-6`) | Orphaned routes remain in `bgp-adj-rib-in` / `bgp-rib` after peer restart | Guard `notifyOneMessage` after `runIngressPolicyChainMeta` (`captured.tearingDown`, `peer.stopping`, `peer.removed`) so late evaluations are discarded (`AC-9`) |
| R-4 | Fix closes the gap for `bgp-filter-irr` only while leaving `filter_community`, `filter_family`, `filter_remove_private_as`, `role:otc-ingress`, `role:upstream-asn`, or non-Go filters vulnerable | Tests only exercise `bgp-filter-irr` | `AC-3` and `AC-4` explicitly test modifying filters (`filter_community`, `filter_remove_private_as`), `filter_family`, `bgp-role`, and Python external filter |
| R-5 | Default-only iteration misses named VRFs (`network/instance/*`) as `restore_admission.go` does today | VRF peer misses cross-commit guard | Server-fenced generation seqlock on `Reactor` is global across all VRFs; test a named VRF peer alongside `default` (`AC-4`) |
| R-6 | Rolled-back export filter changes (`Q-7`) remain out of scope here | Peer retains speculative route sent during failed commit apply | Split to a separate follow-up release fix spec per `C-3(a)` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Cross-commit mixed route admission, deadlocked/hung config commits, HoldTimer session flaps, or orphaned Loc-RIB routes after peer removal (`Q-6`) |
| How is it reverted? | Single revertable commit under `C-1(a)` (zero wire format or SDK changes) |
| Who else touches this path? | `spec-irr-policy-per-session` (closed), `spec-config-restore-filter-inputs` (closed), `plan/post-release/features/spec-irr-filtering-both-directions.md` (no overlap on commit boundary) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|-------------|----|--------------|------|
| `commit` while an import UPDATE waits inside an external separate-process filter | -> | server reload fence + reactor cross-commit guard (`notifyOneMessage` / `runIngressPolicyChainMeta`) | `test/reload/import-evaluation-crosses-commit.ci` |
| `commit` removes/restarts peer while import UPDATE is delayed in external filter | -> | `notifyOneMessage` teardown/removal post-chain guard | `test/reload/import-evaluation-dropped-on-peer-restart.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Task example (`acme-check` + `bgp-filter-irr`), commit drops IRR filtering and adds `NO-TEST-NETS` while `198.51.100.0/24` (rejected by old IRR and new `NO-TEST-NETS`) and `203.0.113.0/24` (permitted by both) are held in `acme-check` across the commit | `198.51.100.0/24` is refused and absent from `bgp-adj-rib-in` and `bgp-rib`; `203.0.113.0/24` is accepted under a single consistent configuration | `203.0.113.0/24`: both old and new configurations accept it whole |
| AC-2 | Same commit aborted/rolled back by a later participant (or outer publication failure) while both prefixes wait in `acme-check` | Both routes are evaluated whole under the restored previous configuration; neither uncommitted half takes effect, and the session stays Established | Routes the previous configuration accepts whole (`203.0.113.0/24` under `AS-LON`; `198.51.100.0/24` rejected) |
| AC-3 | Import chain `[ P1 P2 ]` stays unchanged in `bgp`, while one commit tightens `P1` and loosens `P2` (both reject-type e.g. `bgp-role:upstream-asn` and modify+statement e.g. `bgp-filter-community:ingress` + downstream community deny) while a route waits after `P1` | Route is admitted only if either old whole config or new whole config accepts it; mixed `(old P1, new P2)` verdict is rejected | Routes accepted whole by old config alone or new config alone |
| AC-4 | Each config-driven import filter plugin (`bgp-filter-irr`, `bgp-filter-family`, `bgp-filter-remove-private-as`, `bgp-filter-community`, `bgp-role:otc-ingress`, `bgp-role:upstream-asn`) plus a named-VRF peer (`network/instance/blue`) | Both internal `DirectBridge` and `process separate` external modes reject mixed cross-commit routes identically | Routes accepted whole by one complete configuration |
| AC-5 | Third-party external filters built on `pkg/plugin/sdk` AND written in Python directly speaking the wire protocol (`ze-plugin-callback:filter-update`) | Protected across commits (zero wire change under `C-1(a)`), and `docs/plugin-development/protocol.md` + `docs/plugin-development/handlers.md` document the exact commit/re-evaluation contract | Routes accepted whole by one complete configuration |
| AC-6 | Commit changes one peer's import filter while a slow external filter holds an UPDATE; another peer runs an independent policy; commit completes or back-to-back reloads exhaust retry/HoldBudget bound | Touched Established session stays Established (`2026-12-01` ruling), untouched peers continue admitting UPDATEs unblocked, and retry-cap or `HoldBudget` reserve exhaustion (`C-2(a)`) fails closed by rejecting the crossing UPDATE without dropping the session or hanging `ze` | Untouched peers' valid routes; routes admitted once the settled config permits them |
| AC-7 | Live filter-input restore (`HoldRestoreImports`, `restoreCutover`) with an active import-filter change | Existing restore hold, HoldTimer completion bounds, and rollback recovery behave identically to HEAD | Routes accepted by the restored configuration |
| AC-8 | Steady-state accepted UPDATEs benchmarked before and after when no commit is running | Zero new mutexes taken and zero heap allocations added per UPDATE in `notifyOneMessage` / `runIngressPolicyChainMeta` | Steady-state allocations equal baseline (`0 allocs/op` delta) |
| AC-9 | Commit deletes or replaces peer `P1` with `P2` at the same address/name (`completeRemovals`) while `P1`'s `S1` is blocked in a slow import filter that later returns `accept` (`Q-6`) | `S1`'s late evaluation is discarded in `notifyOneMessage` before `recentUpdates`/RS fast path/`deliverChan`; zero orphaned routes under `O1` appear in `bgp-adj-rib-in` or `bgp-rib`, while `P2` operates cleanly | Routes freshly received on `P2`'s new session (`O2`, `C2`) admitted by `P2`'s policy |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Atomically opt a peer out of IRR filtering and add a stricter filter statement (`NO-TEST-NETS`) in one `commit` | `plugin/server` `BeginImportConfigWindow` -> `notifyOneMessage` seqlock retry after `EndImportConfigWindow` -> settled chain (`acme-check` + `bgp-filter-irr` + `NO-TEST-NETS`) | `test/reload/import-evaluation-crosses-commit.ci` |
| 2 | Modify multiple `policy` or third-party filter settings in a commit that a later participant rejects and rolls back | `EndImportConfigWindow` after coarse filter rollback -> `notifyOneMessage` discards uncommitted window verdict -> re-evaluates under restored policy while keeping BGP Established | `test/reload/import-evaluation-crosses-rollback.ci` |
| 3 | Restart or recreate a peer across a reload while a slow external filter is evaluating a route | `completeRemovals` marks teardown/removal -> `notifyOneMessage` discards late `runIngressPolicyChainMeta` result before `deliverChan` (`Q-6`) | `test/reload/import-evaluation-dropped-on-peer-restart.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestImportEvaluationCrossesReloadWindowReEvaluates` | `notifyOneMessage` discards stale verdict when reload generation moved or commit active (`C-1(a)`) and re-evaluates under settled policy (`AC-1`, `AC-3`) | planned |
| `TestImportEvaluationCrossesRollbackWindow` | Reload opened then aborted/rolled back discards uncommitted verdict (`AC-2`) | planned |
| `TestImportEvaluationRetryCapFailsClosedWithoutTeardown` | Rapid back-to-back reloads hitting `maxCrossCommitRetries` / `HoldBudget` exhaustion settle fail-closed without dropping Established session (`C-2(a)`, `AC-6`) | planned |
| `TestNotifyOneMessageDropsLateResultAfterPeerRemovalOrTeardown` | Removed/restarted `P1 -> P2` session discards delayed `runIngressPolicyChainMeta` accept before `deliverChan`, leaving zero `O1` orphans in `bgp-adj-rib-in`/`bgp-rib` (`AC-9`) | planned |
| `TestAllReceivedUpdatesEnterFrameAdmission` | Verifies `admissionActive == 1` across coalesced and non-coalesced readers (`A-1`) | planned |
| `BenchmarkSteadyStateImportEvaluationNoCommit` | Proves zero extra allocations when no commit is active (`AC-8`) | planned |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `maxCrossCommitRetries` (`C-1(a)`) | `1..16` (exact constant settled in Phase 2) | `maxCrossCommitRetries` (retries and succeeds) | `0` (refused/clamped at compile-time check) | `maxCrossCommitRetries + 1` (fails closed without session drop per `C-2(a)`) |
| `HoldBudget` wait reserve | `1ms..HoldBudget.Expires` | `HoldBudget.Expires - 1ms` | `0` (no wait past expired budget) | `> HoldBudget.Expires` (clamped; fails closed per `C-2(a)`) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `import-evaluation-crosses-commit` | `test/reload/import-evaluation-crosses-commit.ci` | `AC-1` + `AC-6` + `AC-5` (Python third-party `filter-update` process holds route across full commit switching IRR opt-out + `NO-TEST-NETS`) | planned |
| `import-evaluation-crosses-rollback` | `test/reload/import-evaluation-crosses-rollback.ci` | `AC-2` (commit rolled back while held route waits) | planned |
| `import-two-filters-change-in-one-commit` | `test/reload/import-two-filters-change-in-one-commit.ci` | `AC-3` + `AC-4` (in-chain modifying `bgp-filter-community` + statement, unchanged chain list in `bgp`, internal + separate process + VRF) | planned |
| `import-evaluation-dropped-on-peer-restart` | `test/reload/import-evaluation-dropped-on-peer-restart.ci` | `AC-9` (commit replaces peer while slow external filter holds route; verifies zero orphaned Loc-RIB routes) | planned |

### Interop Tests (Scope: config)
No wire message toward BGP peers changes under settled `C-1(a)` + `C-2(a)` + `C-3(a)` (`AC-6` forbids `NOTIFICATION` teardown on live commits, and `C-2(a)` omits `ROUTE-REFRESH`). Therefore no FRR/BIRD interop scenario is owed.

## Subsystems changed
- `internal/component/bgp/reactor` - Server-fenced generation seqlock / bounded re-evaluation loop (`C-1(a)`, fail-closed per `C-2(a)`), plus `Q-6` post-chain teardown/removal guard in `notifyOneMessage`
- `internal/component/plugin/server` - Bracket reload apply/rollback/completion around `s.Reactor()` narrow interface (`importCommitFencer`) before `sendTransactionReceipt` / rollback completion
- `test/reload` - End-to-end functional `.ci` tests covering commit, rollback, two-filter chain mutation, VRF, Python plugin, and peer-restart orphan prevention

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | No new config knobs or RPCs under settled `C-1(a)` |
| YANG validation constraints | N-A | No new config leaves |
| YANG custom validators | N-A | No new config leaves |
| CLI commands/flags | N-A | No new CLI verbs |
| CLI grammar (keyword before value) | N-A | No new CLI syntax |
| Editor autocomplete | N-A | No new schema nodes |
| Functional test for new RPC/API | Yes | `test/reload/import-evaluation-crosses-commit.ci` (tests reload + external `filter-update` interaction) |
| Pipe completeness | N-A | No new `show` / pipe commands |
| Env var registration | N-A | No new `ze.*` env variables |
| Doctor check for runtime dependencies | N-A | No new binary, socket, path, or runtime dependency |
| Doctor code per problem class | Yes | Register/emit a diagnostic warning or doctor code if `maxCrossCommitRetries` / `HoldBudget` exhaustion drops a crossing UPDATE under `C-2(a)` (`internal/component/bgp/reactor/`) |
| Prometheus counters/metrics | No | Existing filter/session counters suffice unless retry counter is added during implementation |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new BGP family, capability, or attribute |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | `features/irr-bgp-import-filtering.md` checked (no R-6 limit text; optionally add `.ci` test references to `Real-path tests`) |
| 2 | Config syntax changed? | No | Zero config syntax changes |
| 3 | CLI command added/changed? | No | Zero CLI command changes |
| 4 | API/RPC added/changed? | N-A | No RPC change under settled `C-1(a)` |
| 5 | Plugin added/changed? | No | No plugins added or removed |
| 6 | Has a user guide page? | Yes | `docs/guide/irr-filtering.md` ("While a commit applies" -- retire the R-6 cross-commit exception text) |
| 7 | Wire format changed? | N-A | `filter-update` wire bytes unchanged under settled `C-1(a)` |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/protocol.md` & `docs/plugin-development/handlers.md` (document cross-commit evaluation/re-evaluation contract per `AC-5`) |
| 9 | RFC behavior implemented, changed, or newly proven? | N-A | `Scope: config`; enforces existing RFC 4271 Section 9 + RFC 8212 Section 3 invariants |
| 10 | Test infrastructure changed? | No | Uses existing `test/reload/` runner untouched |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | `docs/comparison.md` and `website/compare/` checked: no cross-commit caveat mentioned |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bgp/filter-irr.md` (retire R-6 limit paragraph), `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/config/transaction-protocol.md` |
| 13 | Route metadata keys added/changed? | No | Zero route metadata key changes |
| 14 | Prometheus counters added/changed? | No | No new metrics planned |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | Unchanged under settled `C-1(a)` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors` before implementing and keep `<!-- source: ... -->` lines accurate across `peer-lifecycle.md` and `transaction-protocol.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/guide/irr-filtering.md` and `docs/plugin-development.md` examples stay accurate |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/irr-bgp-import-filtering.md` (`rg -n "filter-update\|commitWindow\|crosses" features/`) | Current prose has no false caveat; optionally list new `.ci` tests | Phase 4 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/irr-filtering.md` ("While a commit applies") | Explicitly warns operators of the R-6 cross-commit exception and manual two-commit workaround; replace with guaranteed cross-commit consistency | Phase 4 |
| Developer documentation (`docs/plugin-development/`) | `docs/plugin-development/protocol.md`, `docs/plugin-development/handlers.md` | Does not document cross-commit evaluation/re-evaluation contract (`AC-5`) | Phase 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: rg -n -i "filter-update\|commitWindow\|crosses" website/` | No affected website copy | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: rg -n -i "commit window\|mixed configuration\|cross-commit" docs/comparison.md website/compare/` | No affected comparison claim (`filter-update` RPC unchanged under `C-1(a)`) | - |
| Wiki (`../wiki/`) | Unavailable in sandbox (`../wiki/.git` inaccessible); sync `docs/guide/irr-filtering.md` and `docs/plugin-development/*.md` downstream | Update wiki mirror during release doc sync | wiki sync |

## Design presentation

### What changes
1. **Settled `C-1(a)` + `C-2(a)` (Candidate B, server-fenced generation seqlock + re-evaluation, fail-closed on exhaustion):** `internal/component/plugin/server` brackets every config transaction (`Phase 5a` pre-apply through outer publication/`config-complete`, and through coarse section rollback on aborted commits) via a narrow `importCommitFencer` interface on `s.Reactor()`, advancing an odd/even monotonic reload generation across all VRFs. Before `runIngressPolicyChainMeta` reads `ImportPolicy`, `notifyOneMessage` snapshots the generation; if the reload was active (`odd`) or the generation changed before completion, `notifyOneMessage` discards the mixed verdict without entering `recentUpdates` or `deliverChan` and re-evaluates once the settled configuration is installed (bounded by `maxCrossCommitRetries` / `HoldBudget` reserve; if exhausted across back-to-back reloads, fails closed by rejecting the crossing UPDATE without dropping the Established BGP session).
2. **`Q-6` teardown guard:** `notifyOneMessage` verifies `captured.tearingDown`, `peer.stopping`, and `peer.removed` after `runIngressPolicyChainMeta` returns so a late evaluation from a deleted/restarted peer (`P1 -> P2`) never leaks orphaned routes under old `PeerOwner` into `bgp-adj-rib-in` or `bgp-rib`.
3. **`C-3(a)` export rollback split:** Export-side permanent rollback leaks (`phase: "rollback"` in `reactor_filter_events.go`) and third-party export `bgp:filter-definition-changed` documentation remain outside this P1 spec and will be tracked in a separate follow-up release fix spec (not created while `./le spec wip > 0`).

### Before and after
1. **Commit opting out IRR + adding `NO-TEST-NETS` (`acme-check` slow):**
   - Before: `198.51.100.0/24` clears `acme-check` after commit finishes, skips `bgp-filter-irr` under opt-out, misses `NO-TEST-NETS` on the old chain copy, and stays in `show bgp rib`.
   - After (`C-1(a)`): BGP sees reload generation changed during `acme-check`'s evaluation, discards the mixed result, re-evaluates cleanly on the new chain (`acme-check` + opt-out + `NO-TEST-NETS`), and rejects `198.51.100.0/24`.
2. **Aborted/rolled-back commit while `acme-check` holds an UPDATE:**
   - Before: `ROLLBACK` restores BGP before coarse filters undo (`A-2`), allowing a brief mixed-config window on rollback too.
   - After (`C-1(a)`): Reload generation stays in window across the entire rollback (`EndImportConfigWindow` runs after coarse filter `config-rollback`), so BGP discards the crossing result and re-judges whole under the restored configuration; session stays Established.
3. **Commit changing two in-tree plugins (`bgp-filter-community` + downstream statement, or `bgp-role:upstream-asn`) without changing the BGP chain list:**
   - Before: Because `filter_community`, `filter_family`, `filter_remove_private_as`, and `role` install immediately at `config-apply` while BGP still holds the old chain, an in-flight route passes both half-tightened rules.
   - After: Server brackets `Phase 5a` (`config-apply`) through `completeBatches`/`completeRolledBack` regardless of whether BGP owns ops (`A-3`), catching every plugin filter including non-Go Python processes.
4. **Peer restarted (`P1 -> P2`) during a slow external filter (`Q-6`):**
   - Before: `S1`'s delayed `accept` runs past `completeRemovals` and permanently orphans routes under `O1` in `bgp-adj-rib-in` and Loc-RIB.
   - After: `notifyOneMessage` drops `S1`'s late evaluation on `tearingDown` / `removed`; zero orphans enter either RIB.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| (`C-1(b)`) Candidate A2 (pre-apply VRF-wide admission pause before `Phase 5a` applies) | Delays commits up to `25-30s+` on slow external filters (can breach BGP `30s` apply budget and tight `HoldTimer`s) and pauses incoming peer UPDATEs during commit (rejected by Thomas, 2026-12-31) |
| (`C-1(c)`) Candidate C (protocol generation in `FilterUpdateInput` + `sdk.ConfigTx` versioning) | Mutates published wire contract `ze-plugin-callback:filter-update` / `pkg/plugin/rpc` and forces non-Go external plugins to retain old configs (rejected by Thomas, 2026-12-31) |
| (`C-2(b)`) Send `ROUTE-REFRESH` alongside fail-closed drop when `maxCrossCommitRetries` / `HoldBudget` exhausts | Unnecessary complexity and ineffective if peer lacks RFC 2918 capability; fail-closed drop without session teardown suffices (rejected by Thomas, 2026-12-31) |
| (`C-3(b)`) Fold export rollback reconciliation (`phase: "rollback"` leak and third-party export `bgp:filter-definition-changed` gap) into this spec | Keeps this P1 release fix focused on inbound cross-commit acceptance and `Q-6` teardown guard; export rollback reconciliation splits to a separate follow-up release fix spec (approved by Thomas, 2026-12-31) |
| Candidate A1 (wait after `config-apply` without pausing pre-apply or holding all filters until `config-complete`) | Leaves `filter_community`, `filter_family`, `filter_remove_private_as`, `role`, and non-Go filters applying at `config-apply` while old evaluations already ran, and `completeBatches` runs *after* irreversible candidate publication |
| Intersecting old + new configs inside `sdk.ConfigTx` / `DefinitionTx` (`filter_irr`-style `commitWindow`) | Only works for pure accept/reject predicates (`Q-3` modify-only filters cannot AND two configs) and fails completely for non-Go third-party plugins |
| Candidate D (drop crossing evaluation and send `ROUTE-REFRESH`) | Drops valid routes when peer does not negotiate RFC 2918 Route Refresh |
| Placing fence in BGP `OnConfigApply` or `OnConfigOperationCommit` | Neither runs for standalone third-party filter roots (`A-3`), and `OnConfigOperationCommit` does not run for `policy/family-filter`, `policy/remove-private-as`, or rollbacks (`Q-1`) |
| Waiting inside `r.mu` or an open plugin callback / `EmitEvent` | Deadlocks single-threaded non-Go external filters and violates `2026-11-30` `r.mu` rule (`Q-5`) |

### Documents departed from

`none`. (`docs/architecture/bgp/filter-irr.md` and `docs/guide/irr-filtering.md` update their obsolete `R-6` limit note when implementation lands.)

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Core mechanism across all import filters (Ze built-in + Go SDK + non-Go external) and rollbacks | **(a) Recommended (Candidate B -- generation seqlock + re-evaluate):** Server brackets `config-apply -> completeBatches`/`rollback` across all VRFs via a narrow `s.Reactor()` interface; `notifyOneMessage` snapshots generation and re-evaluates on overlap. Zero wire changes (`filter-update` untouched), zero plugin multi-config state, works for modify-only and Python external filters, never blocks commits on a hung filter. Trade-off: an UPDATE crossing a commit is sent to filters twice. **(b) (Candidate A2 -- pre-apply VRF-wide admission pause):** Pause affected peers (`HoldRestoreImports`-style) across all VRFs before `Phase 5a` applies through `config-complete`/rollback. Zero double-evaluation and zero wire changes, but delays commits up to `25-30s+` on slow external filters (can breach BGP `30s` apply budget and tight `HoldTimer`s) and pauses incoming peer UPDATEs during commit. **(c) (Candidate C -- protocol generation + `sdk.ConfigTx` versioning):** Add generation ID to `FilterUpdateInput` (`ze-plugin-callback.yang`) and version every Go/third-party filter config until `config-complete`. Zero double-evaluation and zero commit wait, but changes the published wire contract and requires non-Go plugins to retain old configs | **(a) Approved (Thomas, 2026-12-31)** |
| C-2 | Exhausted wait / retry-cap outcome (`Q-4` -- no standing ruling settles this; ending session forbidden by `2026-12-01`) | When back-to-back commits exhaust `maxCrossCommitRetries` or `HoldBudget` reserve expires mid-reload under `C-1(a)`: **(a) Recommended:** fail-closed (drop/reject that UPDATE cleanly without dropping the BGP session); **(b)** fail-closed plus `ROUTE-REFRESH` when negotiated. | **(a) Approved (Thomas, 2026-12-31)** |
| C-3 | Rolled-back export filter leak & third-party export notice doc gap (`Q-7`) | Auditing HEAD showed committed export edits reconcile (`phase: "commit"`), but loosening an export filter at `Phase 5a` and then rolling back permanently leaks speculative UPDATEs on the wire because `phase: "rollback"` sets `enqueue = false` (`reactor_filter_events.go`) and `CompleteExportReconcileTx(txID, false)` discards pending entries; third-party export filters also lack `bgp:filter-definition-changed` guidance in `docs/plugin-development/`. **(a) Recommended:** keep this P1 spec focused on inbound acceptance + `Q-6` teardown guard, and track export rollback reconciliation in a separate follow-up release fix spec; **(b)** fold the export rollback fix into this spec | **(a) Approved (Thomas, 2026-12-31)** *(separate follow-up release fix spec recorded here; file creation deferred while `./le spec wip > 0`)* |

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- Add narrow `importCommitFencer` interface methods on `s.Reactor()` in `internal/component/plugin/server/`, implement them on `reactorAPIAdapter` (`internal/component/bgp/reactor/reactor_api.go`) backed by atomic `importGeneration` / reload window state on `Reactor` across all network instances, and write failing unit/wiring tests (`TestImportEvaluationCrossesReloadWindowReEvaluates`, `TestNotifyOneMessageDropsLateResultAfterPeerRemovalOrTeardown`).
2. **Phase 2: Reactor Fence, Re-Evaluation & Q-6 Guard** -- Update `runIngressPolicyChainMeta` and `notifyOneMessage` (`internal/component/bgp/reactor/`) to snapshot `importGeneration`, retry settled re-evaluation under bounded `maxCrossCommitRetries` / `HoldBudget` reserve on overlap, fail closed by dropping/rejecting the crossing UPDATE without dropping the BGP session (`C-2(a)`), drop late evaluations when `captured.tearingDown` / `peer.stopping` / `peer.removed` is set (`Q-6`), and benchmark steady-state zero-alloc path (`AC-8`).
3. **Phase 3: Server Bracketing Across Commit & Rollback** -- Wire `BeginImportConfigWindow` / `EndImportConfigWindow` in `internal/component/plugin/server/` around every config transaction (`runOperationPath`, coarse section reload, `completeRolledBack`, `restoreReload`, and before `completeBatches` calls `sendTransactionReceipt`), verifying zero `r.mu` or plugin-RPC lock cycles (`Q-5`).
4. **Phase 4: Functional Tests & Documentation** -- Author and prove `test/reload/import-evaluation-crosses-commit.ci`, `test/reload/import-evaluation-crosses-rollback.ci`, `test/reload/import-two-filters-change-in-one-commit.ci`, and `test/reload/import-evaluation-dropped-on-peer-restart.ci` across internal, `process separate`, VRF, and Python external filters; update `docs/guide/irr-filtering.md`, `docs/architecture/bgp/filter-irr.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/config/transaction-protocol.md`, `docs/plugin-development/protocol.md`, and `docs/plugin-development/handlers.md`.

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | All 9 `AC-1..AC-9` covered, including all 5 config-driven import plugins, VRF instance peers, and Python wire plugin |
| Feature completeness | Every user story reaches `notifyOneMessage` and `plugin/server` brackets |
| Correctness | Rollback ordering inverse (`A-2`) protected end-to-end until after coarse filter `config-rollback` finishes |
| Naming | Zero `plugin -> bgp` package imports; narrow `s.Reactor()` interface follows `restoreImportHolder` |
| Data flow | Steady-state UPDATE path takes zero new locks and makes zero new allocations (`AC-8`) |
| Operator errors and doctor codes | Retry-cap exhaustion (`C-2(a)`) names the peer, transaction state, and fail-closed action (`ai/rules/user-facing-errors.md`) |
| Rule: No wait inside `r.mu` or plugin callbacks | Wait/retry happens in `notifyOneMessage` outside `r.mu` and `peer.mu` (`Q-5`) |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| Reactor cross-commit guard + `Q-6` teardown check | `./le test unit pkg path ./internal/component/bgp/reactor/ vet` |
| Server reload fence wiring (`plugin/server` <-> `bgp`) | `./le test unit pkg path ./internal/component/plugin/server/ vet` & `./le arch tier check` |
| Steady-state zero-alloc proof | `go test -bench=BenchmarkSteadyStateImportEvaluationNoCommit -benchmem ./internal/component/bgp/reactor/` |
| End-to-end reload & Python external `.ci` tests | `./le test functional reload import-evaluation-crosses-commit import-evaluation-crosses-rollback import-two-filters-change-in-one-commit import-evaluation-dropped-on-peer-restart` |
| Updated operator/plugin docs | `./le doc check all` & `./le spec citation check` |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Fail-closed bypass under churn | Retry/HoldBudget exhaustion (`C-2(a)`) MUST never fall back to admitting an unverified or mixed-config UPDATE |
| Resource / retry bounding | Bounded `maxCrossCommitRetries` prevents CPU/infinite retry loops under rapid consecutive commits (`R-1`) |
| Peer removal / teardown race | Late slow-filter responses for a deleted peer MUST NOT poison `bgp-adj-rib-in` or Loc-RIB (`Q-6`) |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error / tier import cycle | Fix in Phase 1 (`s.Reactor()` interface in `plugin/server`) |
| Test fails for wrong reason / Python timing flake | Check `.ci` deterministic synchronization (`await=`) |
| Test fails on behavior mismatch | Re-read `peer_settings_apply.go` / `reload_tx.go`; if assumption broken -> RESEARCH |
| Lint failure | Fix inline; if architectural -> DESIGN |
| Audit finds missing AC / plugin coverage | Back to Phase 2/3 and cover missing plugin/VRF |
| 3 fix attempts failed | STOP and report all 3 approaches to user |

## Design Insights
- Separating `config-apply` / `config-rollback` from `sendTransactionReceipt` in `internal/component/plugin/server` is strictly stronger than hooks inside `bgp` apply/commit because third-party filter root commits and `policy/<type>` edits do not run BGP operation commit (`A-3`), and rollback restores coarse filters *after* BGP (`A-2`).
- Auditing `Q-6` uncovered a silent permanent Loc-RIB orphan leak (`P1 -> P2` restart during a slow external filter) that is fixed unconditionally by guarding `notifyOneMessage` regardless of retry/reload state.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| none | - | No open journal row is assigned to this spec |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Bracket reload windows in `plugin/server` over `s.Reactor()` rather than `bgp` `OnConfigOperationCommit` | BGP `OnConfigApply` or `OnConfigOperationCommit` | `A-3` and `Q-1` proved third-party root edits, `policy/<type>` edits, and rollbacks bypass `bgp` operation commit |
| Protect inbound `notifyOneMessage` against removed/restarted peers unconditionally (`AC-9`) | Only fencing active commits | `Q-6` proved a peer restart (`P1 -> P2`) leaks orphaned `O1` routes into Loc-RIB even if a filter commit isn't ambiguous |

## Known Limitations
- Under `C-1(a)` (Candidate B), an external filter that tracks stateful per-evaluation counters sees one crossing UPDATE evaluated twice (once discarded, once settled).
- Rolled-back export filter reconciliation (`Q-7`) stays outside this spec under settled `C-3(a)` and will be tracked in its own follow-up release fix spec.

## RFC Documentation (Scope: config)

`Scope: config` (crosses internal transaction reload and policy admission boundaries rather than wire protocol). Related baseline RFC invariants preserved on default and explicit configurations:

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 9 / Section 9.1.3 & RFC 8212 Section 3 | Received announcements violating the single complete inbound policy chain are rejected/withdrawn (`notifyOneMessage`), and `bgp-filter-irr` fails closed by default on eBGP | `session irr enabled false`, `on-error accept` on external filters, `final accept` explicit import policies | `import-evaluation-crosses-commit`, `TestImportEvaluationCrossesReloadWindowReEvaluates` | Tests with explicit `session irr enabled false` + statement denial and `on-error` preserved |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Scope, Priority, Subsystem, Release reason, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] A `standards/rfc/short/` summary exists for any referenced RFC (`rfc4271.md`, `rfc8212.md`)
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never ticked
- [ ] No code snippets
- [ ] `## Subsystems changed` names directories of feature code, never files
- [ ] Current Behavior and Data Flow sections completed with Changed-Wire Census
- [ ] AC-N rows carry testable assertions and permitted survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist and Documentation Update Checklist answered Yes/No/N-A with evidence

### Goal Gates (MUST pass)
- [ ] AC-1..AC-9 all demonstrated (per settled `C-1(a)`, `C-2(a)`, `C-3(a)`)
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] Targeted tests pass in main checkout (`./le test unit pkg path ./internal/component/bgp/reactor/ vet`, `./le test unit pkg path ./internal/component/plugin/server/ vet`, `./le arch tier check`, `./le test functional reload ...`) -- no `./le verify`
- [ ] Feature code integrated (`internal/component/plugin/server`, `internal/component/bgp/reactor`), not library-only
- [ ] Integration and Documentation checklists updated with evidence
- [ ] Architectural Verification table filled
- [ ] Critical Review passes, and `ai/rules/quality.md` satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests: N-A (no wire-visible changes under settled `C-1(a)` + `C-2(a)` + `C-3(a)`)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`
- [ ] **Commit A:** code + tests + docs + edited spec
- [ ] **Commit B:** `remove plan/release/fixes/spec-irr-policy-per-session-evaluation-crosses-commit.md` only, in the same `./le commit create` script
