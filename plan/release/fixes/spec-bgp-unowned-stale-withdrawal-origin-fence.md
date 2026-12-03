# Spec: bgp-unowned-stale-withdrawal-origin-fence

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | An unowned (`SentOwnerMessage == 0`) stale-rail withdrawal cannot distinguish two locally originated routes under one prefix key and can withdraw a fresher local route |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-03 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Carried out of `spec-bgp-refresh-reapplies-export-policy` (Known Limitations / Work Not Done) to home the remaining open row of `plan/journal/policy-change-never-re-evaluates-what-it-admitted.md` (2026-11-06).

Today, when a stale readvertisement batch (`Stale > 0`) arrives without a sent receipt (`SentOwnerMessage == 0`, so `chain.unowned == true` and `owner.authority == adjOutUnspecified`):

1. `sendStaleWithdrawal` (`internal/component/bgp/reactor/reactor_api_batch.go:3061`) calls `target.sendOwnRouteWithdrawal`, which sets `owner.ownRouteWithdrawal = true` with `owner.authority == adjOutUnspecified`.
2. `sendBatchUpdatePreFiltered` (`reactor_api_batch.go:405`) and `sendStalePolicyRemovals` (`reactor_api_batch.go:480-498`) also emit partial policy `removals` with `owner.ownRouteWithdrawal = true` when `owner.authority == adjOutUnspecified`.
3. Under `writeMu`, `adjOutWrite.allow` (`internal/component/bgp/reactor/session_ownership.go:644-657`) spares `entry == nil` and `entry.owner.source != nil` (received routes), but withdraws any slot where `entry.owner.source == nil`. Because two locally originated routes under the same prefix key (e.g., an older API/static route replaced by a fresher API/static route or a RIB-selected local output) both hold `entry.owner.source == nil`, an unowned stale withdrawal or unowned stale partial policy removal for the older route withdraws the fresher local route. Furthermore, `adjOutWrite.allow:641` only checks `entry.selection.owner.Done() != nil` for `item.registryRetirement`, not for `item.ownRouteWithdrawal`.

Repo-wide caller audit confirmed zero live production callers send `Stale > 0` with `SentOwnerMessage == 0`: `bgp-rib` (`rib_replay.go`, `rib_commands.go`, `rib_resend_excluding_owner.go`, `rib_replay_pending.go`, `rib_drain.go`) and `bgp-gr` always attach a nonzero `SentOwnerMessage` (matched against `entry.revision` via `adjOutExpected`) or use revision-fenced `SelectRoutes` / `InitialReplay`.

Goal (Option A, chosen by Thomas on 2026-12-03): fail closed on unowned (`SentOwnerMessage == 0`) stale-rail withdrawals and unowned stale partial policy removals so a stale batch without a sent receipt emits zero wire withdrawal and spares every held route (originated, selected local, or received). Delete `sendOwnRouteWithdrawal` and `fwdItem.ownRouteWithdrawn`; keep `adjOutExpected` (`SentOwnerMessage != 0`) as the sole stale-rail withdrawal fence; and guard any remaining non-stale `ownRouteWithdrawal` (`policyRemovalItem` / `writeOriginPolicyRemovals`) so it also spares RIB-selected local outputs (`entry.selection.owner.Done() != nil`).

## Required Reading

- [ ] `ai/doors/system.md` - platform boundaries, process split, registration rules
  → Constraint: ownership fencing is purely inside the BGP engine reactor (`internal/component/bgp/reactor`); no plugin protocol, SDK, or external contract changes.
- [ ] `ai/doors/bgp-engine.md` - reactor ownership fences and stale readvertise rail
  → Constraint: preserve `adjOutExpected` (`entry.revision == batch.SentOwnerMessage`) and `adjOutSelected` fences with zero added per-key `adjRIBOutRoute` memory; follow `ai/rules/no-layering.md` by deleting `sendOwnRouteWithdrawal` and `fwdItem.ownRouteWithdrawn`.
- [ ] `docs/architecture/core-design.md` - Section 9 ("Policy Filter Chain", lines 2012–2039)
  → Decision: currently documents the `sendOwnRouteWithdrawal` limitation ("two originated routes under one key share that owner"); updated in the same change to document fail-closed refusal of unowned (`SentOwnerMessage == 0`) stale-rail withdrawals.
- [ ] `docs/architecture/update-building.md` - "One final ownership and duplicate boundary" and `## Design decisions` (2026-11-30)
  → Decision: every held route is identified on the session by its sent receipt (`entry.revision`), and replay denial withdraws only the matching held receipt.
- [ ] `standards/rfc/short/rfc4271.md` - Sections 3.1, 4.3, 9.1.3, 9.2
  → Constraint: RFC 4271 Section 9.1.3 (`[RFC4271-9.2-3]`) withdraws the specific previously advertised route excluded from Adj-RIB-Out; Section 4.3 identifies a withdrawn route unambiguously on the connection, so an unowned stale batch that cannot identify which local revision it refers to must not withdraw an unrelated fresher route.

## Current Behavior

**Source files read:**
- [ ] `internal/component/bgp/reactor/reactor_api_batch.go` - `initBatchOwner` (`:318-352`), `sendOwnRouteWithdrawal` (`:354-387`), `sendBatchUpdatePreFiltered` (`:395-467`), `sendStalePolicyRemovals` (`:480-498`), `writeDirectAnnounceNLRIBatch` (`:785-860`), `sendStaleReadvertise` / `sendStaleReadvertiseUnit` (`:2737-2860`), `applyStaleOutcome` (`:2956-3030`), `sendStaleWithdrawal` (`:3035-3067`), `decideStaleReadvertiseWithMeta` (`:3106-3146`)
- [ ] `internal/component/bgp/reactor/session_ownership.go` - `adjOutWrite.allow` (`:383-660`), `adjOutExpected` (`:482-537`), `adjOutSelected` (`:597-631`), `ownRouteWithdrawal` (`:641-660`)
- [ ] `internal/component/bgp/reactor/forward_pool.go` - `fwdItem.ownRouteWithdrawal` and `fwdItem.ownRouteWithdrawn` (`:84-88`)
- [ ] `internal/component/bgp/reactor/forward_policy_removal.go` - `policyRemovalItem` (`:35-59`), `writeOriginPolicyRemovals` (`:63-78`), `prepareOriginPolicyRemovals` (`:87-100`)
- [ ] `internal/component/bgp/reactor/stale_readvertise_chain.go` - `staleChain.unowned` (`:73-86`)
- [ ] `internal/component/bgp/reactor/adj_rib_out.go` - `adjRIBOutRoute` (`:427-440`)
- [ ] `internal/component/bgp/reactor/stale_export_stamp_test.go` - `TestStaleRailAnswerAfterExportChange` (`:58-157`), `TestStaleRailWithdrawalOfAnEmptyKey` (`:167-203`)
- [ ] `internal/component/bgp/reactor/origin_runtime_direct_retirement_test.go` - `TestOriginRuntimeDirectRegistryCannotWithdrawSelectedLocal` (`:130-245`)
- [ ] `internal/component/bgp/reactor/filter_atomic_stale_failure_test.go` - `TestAtomicRetirementStaleFailureKeepsRemovals` (`:28-129`)
- [ ] `internal/component/bgp/reactor/filter_atomic_stale_encoding_failure_test.go` - `TestAtomicRetirementStaleEncodingFailure` (`:27-168`)
- [ ] `internal/component/bgp/plugins/cmd/update/update_text.go` - `DispatchNLRIGroups` (`:1355-1489`), `sentOwnerMessageFromMeta` (`:1681-1701`)
- [ ] `internal/component/bgp/plugins/rib/{rib_replay.go,rib_commands.go,rib_resend_excluding_owner.go,rib_replay_pending.go,rib_drain.go,rib_selected_dispatch.go,rib_selected_refresh.go,rib_selected_refresh_configured.go}` - verified every live `Stale > 0` producer attaches nonzero `SentOwnerMessage` (or `InitialReplay` / `SelectRoutes`)

**Behavior to preserve:**
- Held stale batches carrying a nonzero `SentOwnerMessage` continue using `adjOutExpected` (`entry.revision == batch.SentOwnerMessage`) to withdraw the exact matching local or received revision when denied by export policy or non-LLGR rules, and continue sparing any newer revision (`entry.revision != batch.SentOwnerMessage`).
- Stale batches accepted (`staleKeep`) or modified (`staleModify`) without policy removals continue working identically.
- Non-stale partial policy removals (`writeOriginPolicyRemovals` / `policyRemovalItem`) continue sparing received routes (`entry.owner.source != nil`) and now also spare RIB-selected local outputs (`entry.selection.owner.Done() != nil`).
- Legacy direct-registry retirements (`item.registryRetirement == true`) continue sparing RIB-selected local outputs (`entry.selection.owner.Done() != nil`) across all remaining live direct rails (`synchronous`, `queued-before-selection`, `prefiltered`, `policy-child`).

**Behavior to change:**
- `sendStaleWithdrawal` (`reactor_api_batch.go:3061`): when `chain.unowned` (`batch.SentOwnerMessage == 0`), return `(false, nil)` immediately without building or sending any wire withdrawal, sparing every route held under the key (originated, selected local, or received).
- `applyStaleOutcome` (`reactor_api_batch.go:2988-3026`), `sendStalePolicyRemovals` (`reactor_api_batch.go:480-498`), and `sendBatchUpdatePreFiltered` (`reactor_api_batch.go:395-467`): when a stale batch (`batch.Stale > 0`) carries no receipt (`batch.SentOwnerMessage == 0` and `batch.InitialReplay == 0`, i.e., `owner.authority == adjOutUnspecified`), drop/skip unowned partial policy `removals` rather than sending them under `ownRouteWithdrawal`, so neither full stale withdrawals nor partial stale policy removals can remove an unrelated local route without a receipt.
- Delete `announceTarget.sendOwnRouteWithdrawal` (`reactor_api_batch.go:354-387`) and `fwdItem.ownRouteWithdrawn` (`forward_pool.go:88`, `session_ownership.go:655-657`).
- In `adjOutWrite.allow` (`session_ownership.go:644-650`): when `own` (`item.ownRouteWithdrawal`) is true (remaining non-stale `policyRemovalItem` / `writeOriginPolicyRemovals` callers), also return `(false, nil)` when `entry.selection.owner.Done() != nil` so a non-stale unowned partial policy removal never withdraws a RIB-selected local output.
- Update `docs/architecture/core-design.md` Section 9 ("Policy Filter Chain", lines 2012–2039) to reflect fail-closed unowned stale withdrawals and the removal of `sendOwnRouteWithdrawal`.

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Exact-receipt Adj-RIB-Out fence | `internal/component/bgp/reactor/session_ownership.go` (`adjOutWrite.allow`, `adjOutExpected`) and `reactor_api_batch.go` (`initBatchOwner`) | Matches `batch.SentOwnerMessage` against `entry.revision`, uniquely distinguishing every local and received revision on the session | Preserves unchanged as the sole stale-rail withdrawal fence |
| Unowned stale withdrawal helper | `internal/component/bgp/reactor/reactor_api_batch.go` (`sendOwnRouteWithdrawal`, `sendStaleWithdrawal`), `forward_pool.go` (`fwdItem.ownRouteWithdrawn`) | Sends a bare withdrawal with `owner.authority == adjOutUnspecified` and `owner.ownRouteWithdrawal = true`, removing any `entry.owner.source == nil` route | Replaces (deletes): fails closed in `sendStaleWithdrawal` when `chain.unowned` (`SentOwnerMessage == 0`), deletes `sendOwnRouteWithdrawal` and `ownRouteWithdrawn`, and drops unowned stale policy `removals` |
| Policy removal withdrawal guard | `internal/component/bgp/reactor/forward_policy_removal.go` (`policyRemovalItem`, `writeOriginPolicyRemovals`) and `session_ownership.go` (`adjOutWrite.allow`, `ownRouteWithdrawal`) | Spares `entry == nil` and `entry.owner.source != nil` on unowned partial policy removals, but does not spare `entry.selection.owner.Done() != nil` | Extends: adds `entry.selection.owner.Done() != nil` spare guard on `ownRouteWithdrawal` for remaining non-stale policy removals while gating stale `removals` on `SentOwnerMessage != 0` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/bgp-engine.md` | Boundaries | door covering `internal/component/bgp/reactor` | "The engine reaches plugin features only through what they register:" | agrees | Ownership fencing stays entirely inside `internal/component/bgp/reactor` with no plugin coupling |
| `docs/architecture/core-design.md` | Policy Filter Chain | `// Design:` and anchors of `reactor_api_batch.go`, `stale_readvertise_chain.go`; modified by this spec | "So the writer sends it only for a key that holds this speaker's own route (`sendOwnRouteWithdrawal`, `adjOutWrite.allow`), and two originated routes under one key share that owner." | departs | Replaces the unowned fallback with fail-closed withholding when `SentOwnerMessage == 0` so two locally originated routes under one key can never collide, deletes `sendOwnRouteWithdrawal`, and updates `docs/architecture/core-design.md` Section 9 in the same change |
| `docs/architecture/update-building.md` | One final ownership and duplicate boundary | `// Design:` of `session_ownership.go` and anchors of `reactor_api_batch.go` | "The writer checks the captured session and source-policy admission under its socket lock; a retained source uses its captured facts, never a replacement session's OPEN or encoding context." | agrees | Every stale-rail withdrawal now requires a captured `SentOwnerMessage` receipt checked against `entry.revision` under `writeMu` |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Preserves FlowSpec next-hop emission unchanged |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write" | agrees | Reinforces that held local routes are fenced by their sent receipt (`entry.revision`); stale batches carrying `SentOwnerMessage` keep withdrawing and ending the matching held receipt |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | No refusal-class accounting is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | No kernel/VPP validation is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start" | agrees | No backend mismatch verdict is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set`" | agrees | No VPP firewall code is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | No data-plane selector is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | No next-hop rewriting rule is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | Both next-hop authoring forms stay unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain`" | agrees | Built-in next-hop chain steps stay unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address)" | agrees | Next-hop folding and provenance checks stay unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }`" | agrees | Import/export next-hop validation stays unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | Originated vs forwarded next-hop behavior stays unchanged |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | No implied-filter seam behavior changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit" | agrees | No daemon startup or reload refusal behavior changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | No startup mismatch behavior changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The two rows of 2026-11-26 above hold for the additional services only." | agrees | No boot-holding behavior changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | No boot failure recovery changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | `onFilterDefinitionChanged` and `r.publishedPeers` are untouched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members" | agrees | No peer startup error handling changes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | No peer reload/retry behavior changes |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | No RIB dependency loading changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line" | agrees | No config display rendering changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | No bus participant registration changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration" | agrees | No bus routing changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant." | agrees | No bus receive filtering changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant" | agrees | No bus allow-list enforcement changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | No bus filter compilation changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | No bus arbitration added |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | No bus default display changes |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | No gNMI listener changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | No engine RPC operation changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | No event delivery queue changes |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads" | agrees | No plugin startup dependency changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | No CLI command path changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it." | agrees | No pipe operator changes |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | No GR marker storage changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No ExaBGP bridge changes |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready`" | agrees | No ExaBGP wire format changes |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | No plugin declare-mode changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | No flap dampening introduced |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | No interface event reaction changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed" | agrees | No link-event family re-advertisement changes |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment" | agrees | No link-scope publication changes |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "Graceful Restart and Long-Lived Graceful Restart use symmetric `short-lived` and `long-lived` containers inside `graceful-restart`" | agrees | No GR configuration schema changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "we should use/store the hash of the yang we pre-compiled and check against it to prevent to use changed yang cache" | agrees | No YANG cache changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache on its first build." | agrees | No YANG cache generation changes |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "The interactive CLI and config editor follow shell key conventions" | agrees | No CLI/editor keybinding changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | No interop kernel capability checks touched |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | No historical ExaBGP interop changes |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | No VPN helper startup changes |

## Data Flow

### Entry Point
- Stale readvertisement batch (`batch.Stale > 0`) reaching `sendStaleReadvertiseUnit` -> `sendStaleReadvertiseAttempt` -> `applyStaleOutcome` with `SentOwnerMessage == 0` (`chain.unowned == true`, `owner.authority == adjOutUnspecified`).
- Non-stale partial policy removal reaching `writeOriginPolicyRemovals` -> `policyRemovalItem` (`ownRouteWithdrawal == true`) -> `adjOutWrite.allow`.

### Transformation Path
1. `decideStaleReadvertiseWithMeta` returns `staleWithdraw` -> `applyStaleOutcome` -> `sendStaleWithdrawal`: checks `if chain.unowned { return false, nil }` and emits zero wire withdrawal, leaving any held route in `adjOut` untouched.
2. `decideStaleReadvertiseWithMeta` returns `staleModify` or `staleKeep` with partial policy `removals` -> `applyStaleOutcome` / `sendStalePolicyRemovals` / `sendBatchUpdatePreFiltered`: when `chain.unowned` (or `batch.Stale > 0 && owner.authority == adjOutUnspecified`), skips/drops unowned `removals` rather than sending them under `ownRouteWithdrawal`.
3. Held stale batch carrying `SentOwnerMessage != 0` (`!chain.unowned`): continues unchanged through `sendBatchUpdatePreFiltered` with `owner.authority = adjOutExpected` and `owner.expectedMessage = batch.SentOwnerMessage`, so `adjOutWrite.allow` withdraws if and only if `entry != nil && entry.revision == batch.SentOwnerMessage`.
4. Remaining non-stale `ownRouteWithdrawal` (`policyRemovalItem` / `writeOriginPolicyRemovals`): `adjOutWrite.allow` spares `entry == nil`, `entry.owner.source != nil`, and `entry.selection.owner.Done() != nil`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `reactor_api_batch.go` -> `session_ownership.go` | `sendStaleWithdrawal`, `sendStalePolicyRemovals`, `sendBatchUpdatePreFiltered` -> `fwdItem` (`adjOutExpected` / `ownRouteWithdrawal`) -> `adjOutWrite.allow` under `writeMu` | No |

### Changed-Wire Census
No wire format, plugin RPC schema, or external protocol changes. Search scope: `internal/`, `pkg/`, `test/` for `sendOwnRouteWithdrawal`, `ownRouteWithdrawal`, `ownRouteWithdrawn`, `Stale:`, `"stale"`, and `chain.unowned`; known controls verified: `internal/component/bgp/plugins/cmd/update/update_text.go::DispatchNLRIGroups` (RPC-to-batch reader), `internal/component/bgp/plugins/rib/rib_replay_input.go::replayRequestMeta` (live RIB producer — always sets nonzero `SentOwnerMessage`), `internal/component/bgp/reactor/reactor_api_batch.go::sendStaleWithdrawal` (stale withdrawal writer), `internal/component/bgp/reactor/session_ownership.go::adjOutWrite.allow` (final wire admission gate). The only observable change is that unowned (`SentOwnerMessage == 0`) stale-rail withdrawals no longer emit BGP withdrawal UPDATEs on the wire, preserving any held route on the peer.

### Integration Points
- `internal/component/bgp/reactor/reactor_api_batch.go` (`sendStaleWithdrawal`, `applyStaleOutcome`, `sendStalePolicyRemovals`, `sendBatchUpdatePreFiltered`, deletion of `sendOwnRouteWithdrawal`)
- `internal/component/bgp/reactor/session_ownership.go` (`adjOutWrite.allow` `ownRouteWithdrawal` selected-output guard, deletion of `ownRouteWithdrawn` assignment)
- `internal/component/bgp/reactor/forward_pool.go` (deletion of `fwdItem.ownRouteWithdrawn`)

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | Zero live production callers in Ze submit a stale batch (`Stale > 0`) with `SentOwnerMessage == 0`; `bgp-rib` and `bgp-gr` always attach nonzero `SentOwnerMessage` (or `InitialReplay` / `SelectRoutes`) | Repo-wide `rg` audit of `Stale:`, `"stale"`, `replayRequestMeta`, `rib_replay.go`, `rib_commands.go`, `rib_resend_excluding_owner.go`, `rib_replay_pending.go`, `rib_drain.go` | Verified by source audit; confirmed by running reactor + rib + gr unit suites and LLGR functional tests | confirmed |
| R-1 | Three existing unit subcases in `stale_export_stamp_test.go` (`unknown-owner-after-change`, `unknown-owner-member-withdraws`, `no-watermark-unknown-owner-member-withdraws`), two local-owner subcases in `filter_atomic_stale_failure_test.go` / `filter_atomic_stale_encoding_failure_test.go`, and the deleted `own-route` rail in `origin_runtime_direct_retirement_test.go` fail under Option A | Direct read of all four test files during design | Obtain independent `ze-test-judge` approval for each test change (and preserve owned `SentOwnerMessage != 0` local-owner withdrawal/retirement assertions alongside new unowned-spares-fresher-local assertions) | open |
| R-2 | A partial policy removal (`removals` from an atomic subset filter during `staleModify`/`staleKeep` or normalization/encoding failure cleanup) on an unowned stale batch could bypass `sendStaleWithdrawal` and withdraw a fresher local route via `sendStalePolicyRemovals` or `sendBatchUpdatePreFiltered` | Direct read of `reactor_api_batch.go:403-498, 2988-3026` | Fence `chain.unowned` / `batch.Stale > 0 && owner.authority == adjOutUnspecified` in `applyStaleOutcome`, `sendStalePolicyRemovals`, and `sendBatchUpdatePreFiltered`, proven by `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute` | open |
| R-3 | A non-stale `writeOriginPolicyRemovals` (`ownRouteWithdrawal == true`) could still withdraw a RIB-selected local output because `session_ownership.go:641` only checked `item.registryRetirement` | Direct read of `session_ownership.go:641-650` | Add `if own && entry.selection.owner.Done() != nil { return false, nil }` in `adjOutWrite.allow`, proven by unit test | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Unowned stale batch (`Stale > 0`, `SentOwnerMessage == 0`) rejected by export policy while a fresher locally originated route (direct or RIB-selected) holds the prefix key | → | `sendStaleReadvertise` -> `sendStaleReadvertiseUnit` -> `applyStaleOutcome` -> `sendStaleWithdrawal` | `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute` |
| Unowned stale batch (`Stale > 0`, `SentOwnerMessage == 0`) producing partial policy `removals` while a fresher locally originated route holds the prefix key | → | `sendStaleReadvertiseUnit` -> `applyStaleOutcome` -> `sendStalePolicyRemovals` / `sendBatchUpdatePreFiltered` | `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute` |
| Owned stale batch (`Stale > 0`, `SentOwnerMessage == rev`) rejected by export policy while revision `rev` still holds the key | → | `sendStaleReadvertise` -> `sendStaleWithdrawal` -> `sendBatchUpdatePreFiltered` (`adjOutExpected`) -> `adjOutWrite.allow` | `TestStaleRailAnswerAfterExportChange` (`sent-before-change-rejected`), `TestStaleDenialWithdrawsHeldRoute` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Peer holds a fresher locally originated route B (direct local or RIB-selected local) under prefix P after replacing older originated route A under P, and an unowned stale batch (`Stale > 0`, `SentOwnerMessage == 0`) for A is denied by export policy (either whole-chain reject or readvertise-member `FilterWithdraw`) | `sendStaleWithdrawal` returns `(false, nil)`, emits zero wire withdrawal, and leaves route B intact in `adjOut`; a subsequent owned stale withdrawal carrying `SentOwnerMessage == revB` still withdraws B cleanly | None — no unowned (`SentOwnerMessage == 0`) stale batch may emit a withdrawal because without a receipt two originated revisions under one key are indistinguishable |
| AC-2 | Peer holds a locally originated route under prefix P, and an unowned stale batch (`Stale > 0`, `SentOwnerMessage == 0`) produces partial policy `removals` (on `staleModify`/`staleKeep` or normalization/encoding failure cleanup) | `applyStaleOutcome` / `sendStalePolicyRemovals` / `sendBatchUpdatePreFiltered` emit zero withdrawal for the unowned removal and leave the held local route intact in `adjOut`; an owned stale batch (`SentOwnerMessage == rev`) with matching receipt still emits the authorized partial removal | None — an unowned stale partial removal lacks the sent receipt required to prove it owns the held local revision |
| AC-3 | Peer holds a RIB-selected local output (`entry.selection.owner.Done() != nil`) under prefix P, and a non-stale unowned partial policy removal (`ownRouteWithdrawal == true`, `registryRetirement == false`) targets P | `adjOutWrite.allow` spares the RIB-selected local output and emits zero wire withdrawal | Non-selected local routes (`entry.owner.source == nil && entry.selection.owner.Done() == nil`) remain removable by non-stale `writeOriginPolicyRemovals` as today |
| AC-4 | Dead unowned stale withdrawal helper cleanup | `announceTarget.sendOwnRouteWithdrawal` and `fwdItem.ownRouteWithdrawn` are deleted from `internal/component/bgp/reactor`, and `docs/architecture/core-design.md` Section 9 ("Policy Filter Chain") documents fail-closed withholding for unowned stale withdrawals | `fwdItem.ownRouteWithdrawal` remains solely for non-stale `policyRemovalItem` / `writeOriginPolicyRemovals` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute` | AC-1: reproduces false withdrawal of fresher direct and RIB-selected originated routes under `SentOwnerMessage == 0` RED before fix, passes GREEN after fix, and confirms owned `SentOwnerMessage == revB` still withdraws B | |
| `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute` | AC-2: reproduces false withdrawal via unowned stale partial policy `removals` (both `staleModify` survivor path and normalization/encoding failure cleanup) RED before fix, passes GREEN after fix, and confirms owned `SentOwnerMessage == rev` still retires excluded prefix A | |
| `TestOwnRoutePolicyRemovalSparesSelectedLocal` | AC-3: proves non-stale `ownRouteWithdrawal` (`writeOriginPolicyRemovals`) spares a RIB-selected local output (`entry.selection.owner.Done() != nil`) while still withdrawing a non-selected local route | |
| Updated `TestStaleRailAnswerAfterExportChange` (`unknown-owner-*`), `TestAtomicRetirementStaleFailureKeepsRemovals`, `TestAtomicRetirementStaleEncodingFailure`, `TestOriginRuntimeDirectRegistryCannotWithdrawSelectedLocal` | AC-1, AC-2, AC-4 (each test update judged by independent `ze-test-judge`): confirms unowned stale withdrawals fail closed, owned local stale removals still work and propagate cleanup write failures, and live direct-registry retirement rails still spare selected local outputs | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| N-A | N-A | Internal reactor ownership fence; no operator command, config leaf, or live-RIB wire change (verified by existing LLGR/refresh functional tests remaining green) | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| N-A | - | - | Every live peer-triggered RIB/LLGR stale path already carries nonzero `SentOwnerMessage` (`adjOutExpected`) or `SelectRoutes`; no external BGP peer can cause Ze to emit a `SentOwnerMessage == 0` stale batch on the wire (`ai/rules/interop-and-goal-validation.md`) | |

## Subsystems changed
- `internal/component/bgp/reactor` - fail closed on unowned (`SentOwnerMessage == 0`) stale-rail withdrawals and partial stale policy removals, delete `sendOwnRouteWithdrawal` and `fwdItem.ownRouteWithdrawn`, and spare RIB-selected local outputs on remaining non-stale `ownRouteWithdrawal`

### Integration Checklist
- [ ] Applicable surfaces checked (YANG, CLI grammar, doctor check, docs) or N-A: internal reactor ownership fence with no YANG, CLI, API, env var, or doctor check changes; `docs/architecture/core-design.md` Section 9 updated in the same change.

### Documentation Update Checklist
- [ ] Updated `docs/architecture/core-design.md` Section 9 ("Policy Filter Chain", lines 2012–2039) whose claim about `sendOwnRouteWithdrawal` and two originated routes sharing an owner changes; verified remaining `// Design:` and `<!-- source: -->` anchors via `./le spec citation anchors spec plan/release/fixes/spec-bgp-unowned-stale-withdrawal-origin-fence.md`.

## Design presentation

### What changes
- A stale readvertisement batch with no sent receipt (`SentOwnerMessage == 0`) now fails closed on policy denial or partial policy removal, emitting zero wire withdrawal and leaving any held route (originated, selected local, or received) intact in Adj-RIB-Out; stale withdrawals require a matching `SentOwnerMessage` receipt (`adjOutExpected`), and `sendOwnRouteWithdrawal` is deleted.

### Before and after
- **Before:** If Ze locally originates `10.0.0.0/24` (route A) to a peer and replaces it with fresher locally originated `10.0.0.0/24` (route B), both hold `entry.owner.source == nil`. An unowned stale batch for A (`SentOwnerMessage == 0`) rejected by export policy calls `sendOwnRouteWithdrawal` and withdraws B from the peer.
- **After:** The unowned stale batch fails closed with zero wire withdrawal, leaving B intact on the peer. Owned stale batches carrying `SentOwnerMessage` (which every live RIB/LLGR path already supplies) continue withdrawing only the exact matching revision (`entry.revision == SentOwnerMessage`).

### Alternatives set aside
- **Originator-ID + watermark fencing on `adjOut` while keeping `SentOwnerMessage == 0` withdrawals:** adds per-key memory to `adjRIBOutRoute` (1.2M routes × 100 peers) and still cannot distinguish two pre-reload (or no-reload) revisions from the same unowned originator.
- **Pre-denial wire signature matching on `adjOut`:** fails closed wrongly when export policy modified post-policy attributes (`entry.signature` holds post-policy bytes while whole-chain stale evaluation reads pre-policy bytes) and still collides when two originated routes share identical attributes.

### Documents departed from
- `docs/architecture/core-design.md`, section `Policy Filter Chain`: currently states "So the writer sends it only for a key that holds this speaker's own route (`sendOwnRouteWithdrawal`, `adjOutWrite.allow`), and two originated routes under one key share that owner." After this fix, the section states that a stale-rail withdrawal or partial stale policy removal naming no sent receipt (`SentOwnerMessage == 0`) fails closed and emits no withdrawal, sparing any held route (received, selected local, or originated), and only a stale batch carrying a matching `SentOwnerMessage` receipt (`adjOutExpected`) withdraws the exact held revision.

### Choices for Thomas
- 2026-12-03: Chose **Option A** (fail closed on unowned `SentOwnerMessage == 0` stale-rail withdrawals, delete `sendOwnRouteWithdrawal`, and update the affected `unknown-owner-*` / `local-owner` unit tests under `ze-test-judge`).

## Implementation Steps

1. **Phase: Fix and prove** -- write failing regression tests (`TestUnownedStaleWithdrawalSparesFresherOriginatedRoute`, `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute`, `TestOwnRoutePolicyRemovalSparesSelectedLocal`), obtain `ze-test-judge` approval for updating the affected existing unit subcases (`stale_export_stamp_test.go`, `filter_atomic_stale_failure_test.go`, `filter_atomic_stale_encoding_failure_test.go`, `origin_runtime_direct_retirement_test.go`), implement the fail-closed unowned stale fences and delete `sendOwnRouteWithdrawal` / `fwdItem.ownRouteWithdrawn`, update `docs/architecture/core-design.md` Section 9, and verify scoped `-race` tests, lint, and `./le doc check all` pass.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `policy-change-never-re-evaluates-what-it-admitted.md` | 2026-11-06 | `decideStaleReadvertise`, `sendStaleReadvertiseUnit` (`reactor_api_batch.go`), a stale batch with no receipt |

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Section 9.1.3 & Section 4.3 | Withdraw only the exact previously advertised route excluded from Adj-RIB-Out (`SentOwnerMessage == entry.revision`); fail closed when an unowned stale batch (`SentOwnerMessage == 0`) cannot identify which local revision it refers to | Held `SentOwnerMessage != 0` (`adjOutExpected`) withdrawals, `InitialReplay` (`adjOutInitial`), and `SelectRoutes` (`adjOutSelected`) unchanged; non-stale `writeOriginPolicyRemovals` spares received and RIB-selected routes | `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute`, `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute`, `TestOwnRoutePolicyRemovalSparesSelectedLocal` | `TestStaleRailAnswerAfterExportChange` (`sent-before-change-rejected`), `TestStaleDenialWithdrawsHeldRoute`, `TestAtomicRetirementStaleFailureKeepsRemovals` (`local-owner`, `current-exact-receipt`) |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Scoped verification run by main thread: `./le test unit pkg path internal/component/bgp/reactor/` and `./le go lint run scope "internal/component/bgp/reactor"`
- [ ] Closure: append `plan/templates/TEMPLATE-CLOSURE.md`, complete `/ze-review` gate, land Commit A + Commit B (`remove plan/release/fixes/spec-bgp-unowned-stale-withdrawal-origin-fence.md`)

---

## Implementation Summary

### What Was Implemented
- `internal/component/bgp/reactor/reactor_api_batch.go`: deleted `announceTarget.sendOwnRouteWithdrawal`; made `sendStaleWithdrawal` return `(false, nil)` immediately when `chain.unowned` (`SentOwnerMessage == 0`); cleared `removals = nil` in `applyStaleOutcome` when `chain.unowned` and in `sendBatchUpdatePreFiltered` when `owner.forbidWithdrawals`; made `sendStalePolicyRemovals` fail closed when `batch != nil && batch.Stale > 0 && batch.SentOwnerMessage == 0 && batch.InitialReplay == 0`; added `announceTarget.forbidWithdrawals` set in `writeDirectAnnounceNLRIBatch` before the non-opted `PrePolicyRailAnnounce` path clears `peerBatch.Stale`, and propagated it in `initBatchOwner` alongside `batch.Stale > 0 && owner.authority == adjOutUnspecified`.
- `internal/component/bgp/reactor/forward_pool.go`: deleted `fwdItem.ownRouteWithdrawn` and added `fwdItem.forbidWithdrawals` to block every withdrawal under `writeMu` for unowned stale batches.
- `internal/component/bgp/reactor/forward_policy_removal.go`: propagated `parent.forbidWithdrawals` in `policyRemovalItem` and updated `writeOriginPolicyRemovals` contract comment for sparing RIB-selected local outputs.
- `internal/component/bgp/reactor/session_ownership.go`: added `if item != nil && item.forbidWithdrawals { return false, nil }` and `if own && entry.selection.owner.Done() != nil { return false, nil }` in `adjOutWrite.allow`, and deleted `w.session.sentForward.ownRouteWithdrawn = true`.
- `internal/component/bgp/reactor/stale_readvertise_chain.go`: updated `staleChain.unowned` doc comment to describe fail-closed unowned stale handling.
- `internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go`: added `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute`, `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute`, `TestOwnRoutePolicyRemovalSparesSelectedLocal`, and `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes`.
- `internal/component/bgp/reactor/stale_export_stamp_test.go`, `filter_atomic_stale_failure_test.go`, `filter_atomic_stale_encoding_failure_test.go`, `origin_runtime_direct_retirement_test.go`: updated the `unknown-owner-*` expectations to fail closed, supplied `exact: true` for owned `local-owner`/`cleanup-write-failure` subcases while adding `local-unowned` subcases, and removed the deleted `own-route` rail while keeping all four live direct-retirement rails.
- `plan/journal/policy-change-never-re-evaluates-what-it-admitted.md`: marked the 2026-11-06 row `fixed:`.

### Bugs Found/Fixed
- Unowned stale `FilterModify` carrying explicit `WithdrawnRoutes` or `MP_UNREACH_NLRI` inside the returned raw body could still emit withdrawals under `writeMu` (Review Run 1 BLOCKER): fixed via `fwdItem.forbidWithdrawals` checked in `adjOutWrite.allow`, covered by `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` (`opted-rail/ipv4-explicit-withdrawn`, `opted-rail/ipv6-explicit-mp-unreach`).
- Non-opted peer stale path in `writeDirectAnnounceNLRIBatch` cleared `peerBatch.Stale = 0` on `PrePolicyRailAnnounce` before `initBatchOwner` ran, dropping the unowned stale fence (Review Run 1 ISSUE): fixed by setting `target.forbidWithdrawals = true` before the branch and propagating it through `initBatchOwner` and `policyRemovalItem`, covered by `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` (`non-opted-peer/pre-policy-announce`, `non-opted-peer/no-pre-policy-rail`).
- Non-stale `writeOriginPolicyRemovals` (`ownRouteWithdrawal`) did not spare RIB-selected local outputs (`entry.selection.owner.Done() != nil`): fixed in `adjOutWrite.allow`, covered by `TestOwnRoutePolicyRemovalSparesSelectedLocal` (which also covers `own && entry == nil`).

### Documentation Updates
- `docs/architecture/core-design.md` (Section 9, "Policy Filter Chain", lines 2012–2040): replaced the old `sendOwnRouteWithdrawal` / shared-local-owner claim with fail-closed unowned stale-rail behavior and added source anchor `reactor_api_batch.go -- sendStaleWithdrawal, applyStaleOutcome, sendStalePolicyRemovals, sendBatchUpdatePreFiltered` and test anchor `unowned_stale_withdrawal_fence_test.go`.
- `docs/guide/bgp-policy.md` (lines 303–308): updated stale rejection paragraph to state that `SentOwnerMessage == 0` fails closed and spares received, selected local, and originated routes alike.
- `docs/architecture/bgp/structural-forwarding.md` (lines 1163–1167): updated replay-receipt paragraph to document fail-closed unowned stale batches and non-stale unowned local policy removals sparing received and RIB-selected local outputs.
- `./le doc check all`: 0 issues on any file changed by this spec (`Source anchors` 0 errors on changed files; `Rules render/round-trip/format/digest` all clean; `Digest anchors` 3178/3178 resolved; unrelated pre-existing failures only on `docs/guide/dataplane-features.md` drift, sandbox-blocked sibling `../wiki` and `../gh-pages`, and pre-existing `buildUnitFile`/`fetchRibRouteCounts`/`CreateVXLAN`/`bmpRuntimeDoctorCheck` anchors).

### Deviations from Plan
- Added `announceTarget.forbidWithdrawals` and `fwdItem.forbidWithdrawals` beyond the original `removals = nil` fence so explicit `WithdrawnRoutes`/`MP_UNREACH_NLRI` inside a `FilterModify` raw body and non-opted peer `writeDirectAnnounceNLRIBatch` paths also fail closed under `writeMu` (motivated by Review Run 1 BLOCKER and ISSUE 1).
- Also updated sibling prose in `docs/guide/bgp-policy.md` and `docs/architecture/bgp/structural-forwarding.md` alongside `docs/architecture/core-design.md` Section 9 so no doc retains the superseded `sendOwnRouteWithdrawal` claim.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Draft 1 fenced only `sendStaleWithdrawal` and partial `removals`, leaving explicit `WithdrawnRoutes`/`MP_UNREACH_NLRI` inside `FilterModify` bodies and the non-opted `PrePolicyRailAnnounce` path (which zeroes `peerBatch.Stale`) unguarded | An unowned stale batch can still reach `adjOutWrite.allow` with a withdrawal through `FilterModify` raw bytes or the non-opted peer path | Independent Review Gate Run 1 (`5f0196c4`) | Added `announceTarget.forbidWithdrawals` and `fwdItem.forbidWithdrawals` checked in `adjOutWrite.allow`, plus `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` |
| approach | Draft 1 updated only `docs/architecture/core-design.md` Section 9 | `docs/guide/bgp-policy.md` and `docs/architecture/bgp/structural-forwarding.md` also repeated the old unowned-local-withdrawal rule | Independent Review Gate Run 1 (`5f0196c4`) | Updated both sibling pages in the same change |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Fail closed on unowned (`SentOwnerMessage == 0`) stale-rail withdrawals | Done | `internal/component/bgp/reactor/reactor_api_batch.go:3037-3050` | `sendStaleWithdrawal` returns `(false, nil)` when `chain.unowned` |
| Fail closed on unowned stale partial policy removals and explicit withdrawals | Done | `internal/component/bgp/reactor/reactor_api_batch.go:355-383,463-468,816-821,2983-2989`; `forward_policy_removal.go:56`; `session_ownership.go:635-637` | Covers `applyStaleOutcome`, `sendBatchUpdatePreFiltered`, `sendStalePolicyRemovals`, non-opted peer path, and `adjOutWrite.allow` |
| Delete `sendOwnRouteWithdrawal` and `fwdItem.ownRouteWithdrawn` | Done | `internal/component/bgp/reactor/reactor_api_batch.go`, `forward_pool.go`, `session_ownership.go` | `git grep` across `internal/ pkg/ docs/ test/` returns 0 hits |
| Guard remaining non-stale `ownRouteWithdrawal` to spare RIB-selected local outputs | Done | `internal/component/bgp/reactor/session_ownership.go:647-656` | Checks `entry == nil`, `entry.owner.source != nil`, and `entry.selection.owner.Done() != nil` |
| Keep `adjOutExpected` (`SentOwnerMessage != 0`) as sole stale-rail withdrawal fence | Done | `internal/component/bgp/reactor/reactor_api_batch.go:325-333`; `session_ownership.go:482-537` | Preserved unchanged; verified by owned subtests |
| Update `docs/architecture/core-design.md` Section 9 and mark journal row `fixed:` | Done | `docs/architecture/core-design.md:2012-2040`; `docs/guide/bgp-policy.md:303-308`; `docs/architecture/bgp/structural-forwarding.md:1163-1167`; `plan/journal/policy-change-never-re-evaluates-what-it-admitted.md:8` | Verified via `./le spec journal check` and `./le doc check all` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute`, `TestStaleRailAnswerAfterExportChange` (`unknown-owner-*`), `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` | Unowned stale withdrawals emit 0 bytes and spare fresher direct/selected local routes; owned `SentOwnerMessage == revB` still withdraws cleanly |
| AC-2 | Done | `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute`, `TestAtomicRetirementStaleFailureKeepsRemovals`, `TestAtomicRetirementStaleEncodingFailure`, `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` | Unowned stale partial removals emit 0 withdrawals on survivor-succeeds and normalization/encoding failures; owned `SentOwnerMessage == revB` still retires excluded prefix |
| AC-3 | Done | `TestOwnRoutePolicyRemovalSparesSelectedLocal` | `writeOriginPolicyRemovals` spares RIB-selected `10.0.1.0/24` and empty `10.0.3.0/24` while withdrawing non-selected direct `10.0.2.0/24` |
| AC-4 | Done | `git grep -n "sendOwnRouteWithdrawal\|ownRouteWithdrawn" internal/ pkg/ docs/ test/` (0 hits); `docs/architecture/core-design.md:2012-2040` | Dead helper and flag deleted; Section 9 updated with source and test anchors |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute` | Done | `internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go:104` | 4 subtests RED before fix (`job-unit-pkg-25e0042a.log`), GREEN after fix (`job-unit-pkg-27834b72.log`) |
| `TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute` | Done | `internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go:204` | 2 subtests RED before fix, GREEN after fix |
| `TestOwnRoutePolicyRemovalSparesSelectedLocal` | Done | `internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go:344` | RED before fix (withdrew both `10.0.1.0/24` and `10.0.2.0/24`), GREEN after fix |
| `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` | Done | `internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go:422` | Added from Review Run 1 findings; 4 subtests GREEN |
| `TestStaleRailAnswerAfterExportChange`, `TestStaleRailWithdrawalOfAnEmptyKey` | Done | `internal/component/bgp/reactor/stale_export_stamp_test.go:61,169` | Updated `unknown-owner-*` expectations and comments; GREEN |
| `TestAtomicRetirementStaleFailureKeepsRemovals`, `TestAtomicRetirementStaleEncodingFailure` | Done | `internal/component/bgp/reactor/filter_atomic_stale_failure_test.go:28`, `filter_atomic_stale_encoding_failure_test.go:27` | Preserved owned `local-owner`/`cleanup-write-failure` with `exact: true`, added `local-unowned`; GREEN |
| `TestOriginRuntimeDirectRegistryCannotWithdrawSelectedLocal` | Done | `internal/component/bgp/reactor/origin_runtime_direct_retirement_test.go:130` | Removed deleted `own-route` rail; kept all 4 live direct rails; GREEN |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/component/bgp/reactor/reactor_api_batch.go` | Done | Fail-closed unowned stale fences, `forbidWithdrawals`, deleted `sendOwnRouteWithdrawal` |
| `internal/component/bgp/reactor/stale_readvertise_chain.go` | Done | Updated `staleChain.unowned` comment |
| `internal/component/bgp/reactor/forward_pool.go` | Done | Replaced `ownRouteWithdrawn` with `forbidWithdrawals` |
| `internal/component/bgp/reactor/forward_policy_removal.go` | Done | Propagated `forbidWithdrawals`, updated `writeOriginPolicyRemovals` doc comment |
| `internal/component/bgp/reactor/session_ownership.go` | Done | Enforced `forbidWithdrawals` and `own && entry.selection.owner.Done() != nil`, removed `ownRouteWithdrawn` |
| `internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go` | Done | New regression suite covering AC-1, AC-2, AC-3, and Review Run 1 edge paths |
| `internal/component/bgp/reactor/stale_export_stamp_test.go` | Done | Updated `unknown-owner-*` expectations |
| `internal/component/bgp/reactor/filter_atomic_stale_failure_test.go` | Done | Added `exact: true` on owned local cases and new `local-unowned` case |
| `internal/component/bgp/reactor/filter_atomic_stale_encoding_failure_test.go` | Done | Added `exact: true` on owned local cases and new `local-unowned` case |
| `internal/component/bgp/reactor/origin_runtime_direct_retirement_test.go` | Done | Removed deleted `own-route` rail |
| `docs/architecture/core-design.md` | Done | Updated Section 9 Policy Filter Chain departure |
| `docs/guide/bgp-policy.md` | Done | Updated stale unowned rejection prose |
| `docs/architecture/bgp/structural-forwarding.md` | Done | Updated unowned stale and non-stale policy removal prose |
| `plan/journal/policy-change-never-re-evaluates-what-it-admitted.md` | Done | Marked 2026-11-06 row `fixed:` (568 chars <= 600) |

### Audit Summary
- **Total items:** 14 files, 4 ACs, 6 task requirements, 7 test suites
- **Done:** 14/14 files, 4/4 ACs, 6/6 requirements, 7/7 test suites
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations: `forbidWithdrawals` for explicit `FilterModify`/non-opted withdrawals; sibling doc updates in `bgp-policy.md` and `structural-forwarding.md`)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Unowned (`SentOwnerMessage == 0`) stale-rail withdrawals fail closed and spare every held route (originated, selected local, received) while owned (`SentOwnerMessage == rev`) withdrawals keep working | Unit TDD RED -> GREEN | RED: `tmp/session/2026-12-02-184130/scratch/job-unit-pkg-25e0042a.log` (`TestUnownedStaleWithdrawalSparesFresherOriginatedRoute` failed 4/4 emitting 1 withdrawal instead of 0). GREEN: `job-unit-pkg-27834b72.log` (`ok github.com/ze-software/ze/internal/component/bgp/reactor 7.013s`, 9 targeted tests including `TestUnownedStaleWithdrawalSparesFresherOriginatedRoute`, `TestStaleRailAnswerAfterExportChange`, `TestStaleRailWithdrawalOfAnEmptyKey`) |
| Unowned stale partial policy removals and explicit withdrawals in `FilterModify`/non-opted peer paths emit zero wire withdrawal | Unit TDD RED -> GREEN | RED: `job-unit-pkg-25e0042a.log` (`TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute` failed 2/2 emitting unowned `MP_UNREACH`). GREEN: `job-unit-pkg-27834b72.log` (`TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute`, `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes`, `TestAtomicRetirementStaleFailureKeepsRemovals`, `TestAtomicRetirementStaleEncodingFailure`) |
| Non-stale `ownRouteWithdrawal` (`writeOriginPolicyRemovals`) spares RIB-selected local outputs while keeping non-selected direct local retirement | Unit TDD RED -> GREEN | RED: `job-unit-pkg-25e0042a.log` (`TestOwnRoutePolicyRemovalSparesSelectedLocal` withdrew both `10.0.1.0/24` and `10.0.2.0/24`). GREEN: `job-unit-pkg-27834b72.log` (spared `10.0.1.0/24` and empty `10.0.3.0/24`, withdrew `10.0.2.0/24` only) |
| Delete `sendOwnRouteWithdrawal` and `fwdItem.ownRouteWithdrawn` and update departed documentation | Source grep + doc check | `git grep -n "sendOwnRouteWithdrawal\|ownRouteWithdrawn" internal/ pkg/ docs/ test/` -> 0 matches; `docs/architecture/core-design.md:2012-2040`, `docs/guide/bgp-policy.md:303-308`, `docs/architecture/bgp/structural-forwarding.md:1163-1167` updated |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| None | All in-scope ACs, review findings, docs updates, and the owned journal row are complete in this change | None |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-unowned-stale-withdrawal-origin-fence-9a81f97f-712e-417e-92a4-33b7b8edf663.md` (main-thread re-pin owed before commit) |
| `./le spec review check` | `review_gate: OK (10 code files, clean, hashes match)` |
| Rounds | 2 (Run 1 by independent `ze-read` `5f0196c4` found 1 BLOCKER, 3 ISSUEs, 1 NOTE; Run 2 by `5f0196c4` + closure verification by `9a81f97f` CLEAN: 0 BLOCKER, 0 ISSUE, 0 NOTE) |
| Reviewer lenses used | logic+wiring+guard-audit, security+edge-cases+test-rewrite, design-documents+style-pass (`docs/contributing/ze-go-style.md`)+RFC-4271 |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | BLOCKER | Unowned stale `FilterModify` returning explicit `WithdrawnRoutes` or `MP_UNREACH_NLRI` in its raw body bypassed `removals = nil` and withdrew held routes | `reactor_api_batch.go`, `forward_pool.go`, `session_ownership.go` | Added `fwdItem.forbidWithdrawals` set in `initBatchOwner`, propagated in `policyRemovalItem`, enforced in `adjOutWrite.allow`; tested in `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` |
| 2 | ISSUE | Non-opted peer stale path cleared `peerBatch.Stale = 0` on `PrePolicyRailAnnounce` before `initBatchOwner`, dropping `forbidWithdrawals` | `reactor_api_batch.go:816-821` | Set `announceTarget.forbidWithdrawals = true` before the `staleRailToward` / `PrePolicyRailAnnounce` branch; tested in `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes` (`non-opted-peer/*`) |
| 3 | ISSUE | Sibling docs `docs/guide/bgp-policy.md` and `docs/architecture/bgp/structural-forwarding.md` still documented the superseded unowned-local-withdrawal rule | `docs/guide/bgp-policy.md:303-308`, `docs/architecture/bgp/structural-forwarding.md:1163-1167` | Updated both pages to match fail-closed unowned stale behavior and non-stale selected-local sparing |
| 4 | ISSUE | Stale comments in `stale_export_stamp_test.go` and missing explicit `own && entry == nil` assertion under `writeOriginPolicyRemovals` | `stale_export_stamp_test.go:44-59,162-169`, `unowned_stale_withdrawal_fence_test.go:344-407` | Updated test comments and added `emptyPrefix` (`10.0.3.0/24`) assertion in `TestOwnRoutePolicyRemovalSparesSelectedLocal` |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go` | Yes | `-rw-r--r--@ 1 thomas staff 28K 3 Dec 02:11 internal/component/bgp/reactor/unowned_stale_withdrawal_fence_test.go` |
| `internal/component/bgp/reactor/reactor_api_batch.go` | Yes | `-rw-r--r--@ 1 thomas staff 144K 3 Dec 02:06 internal/component/bgp/reactor/reactor_api_batch.go` |
| `internal/component/bgp/reactor/stale_readvertise_chain.go` | Yes | `-rw-r--r--@ 1 thomas staff 34K 3 Dec 01:53 internal/component/bgp/reactor/stale_readvertise_chain.go` |
| `internal/component/bgp/reactor/forward_pool.go` | Yes | `-rw-r--r--@ 1 thomas staff 75K 3 Dec 02:08 internal/component/bgp/reactor/forward_pool.go` |
| `internal/component/bgp/reactor/forward_policy_removal.go` | Yes | `-rw-r--r--@ 1 thomas staff 12K 3 Dec 02:06 internal/component/bgp/reactor/forward_policy_removal.go` |
| `internal/component/bgp/reactor/session_ownership.go` | Yes | `-rw-r--r--@ 1 thomas staff 49K 3 Dec 02:06 internal/component/bgp/reactor/session_ownership.go` |
| `docs/architecture/core-design.md`, `docs/guide/bgp-policy.md`, `docs/architecture/bgp/structural-forwarding.md`, `plan/journal/policy-change-never-re-evaluates-what-it-admitted.md` | Yes | Verified via `ls -lh` (`334K`, `50K`, `91K`, `2.3K`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Unowned stale withdrawal fails closed; owned `revB` still withdraws | `reactor_api_batch.go:3038` (`if chain.unowned { return false, nil }`); `job-unit-pkg-27834b72.log` PASS (`TestUnownedStaleWithdrawalSparesFresherOriginatedRoute`, `TestStaleRailAnswerAfterExportChange`, `TestUnownedStaleExplicitWithdrawalInModifyBodySparesRoutes`) |
| AC-2 | Unowned stale partial policy removals fail closed; owned `revB` still retires excluded prefix | `reactor_api_batch.go:355-383,464-468,816-821,2983-2989`, `session_ownership.go:635-637`; `job-unit-pkg-27834b72.log` PASS (`TestUnownedStalePolicyRemovalSparesFresherOriginatedRoute`, `TestAtomicRetirementStaleFailureKeepsRemovals`, `TestAtomicRetirementStaleEncodingFailure`) |
| AC-3 | Non-stale `ownRouteWithdrawal` spares RIB-selected local outputs and empty keys while withdrawing non-selected direct local | `session_ownership.go:647-656`; `job-unit-pkg-27834b72.log` PASS (`TestOwnRoutePolicyRemovalSparesSelectedLocal`) |
| AC-4 | `sendOwnRouteWithdrawal` and `fwdItem.ownRouteWithdrawn` deleted; `core-design.md` Section 9 updated | `git grep -n "sendOwnRouteWithdrawal\|ownRouteWithdrawn" internal/ pkg/ docs/ test/` -> 0 matches; `docs/architecture/core-design.md:2012-2040` verified |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `writeDirectAnnounceNLRIBatch` -> `sendStaleReadvertise` / `sendStaleForwardWithoutOptedRail` / non-opted ordinary announce -> `initBatchOwner` / `sendStaleWithdrawal` / `applyStaleOutcome` / `sendBatchUpdatePreFiltered` / `sendStalePolicyRemovals` -> `policyRemovalItem` -> `adjOutWrite.allow` | N-A (internal reactor ownership fence; zero live production callers emit `Stale > 0` with `SentOwnerMessage == 0`; exercised end-to-end across all reactor entry points in `unowned_stale_withdrawal_fence_test.go`) | Yes (`git grep` confirms all callers of `forbidWithdrawals`, `sendStaleWithdrawal`, `sendStalePolicyRemovals`, and `writeOriginPolicyRemovals` are wired and exercised) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | Source audit of `internal/component/bgp/plugins/rib/{rib_replay.go,rib_replay_input.go,rib_commands.go,rib_resend_excluding_owner.go,rib_replay_pending.go,rib_drain.go,rib_selected_dispatch.go,rib_selected_refresh.go,rib_selected_refresh_configured.go}` and `bgp-gr` confirmed zero live production callers send `Stale > 0` with `SentOwnerMessage == 0`; no live LLGR or refresh caller regressed |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture design (`docs/architecture/core-design.md` Section 9, departed page) | Lines 2012–2040 updated to document fail-closed `SentOwnerMessage == 0` stale withdrawals/removals and delete `sendOwnRouteWithdrawal`, with source and test anchors | Yes |
| User guide (`docs/guide/bgp-policy.md`) | Lines 303–308 updated to match fail-closed unowned stale withdrawal behavior | Yes |
| Structural forwarding (`docs/architecture/bgp/structural-forwarding.md`) | Lines 1163–1167 updated to match fail-closed unowned stale batches and non-stale `ownRouteWithdrawal` sparing selected local | Yes |
| Other categories (YANG/config, CLI, API/RPC, plugin SDK, wire format, doctor checks, RFC status) | `git grep -n -E "(ownRouteWithdrawal\|sendOwnRouteWithdrawal\|ownRouteWithdrawn\|two originated\|no sent owner)" docs/` returned zero remaining stale claims; `./le doc check all` reported 0 errors on changed files; zero RFC-tagged tests changed | Yes |
