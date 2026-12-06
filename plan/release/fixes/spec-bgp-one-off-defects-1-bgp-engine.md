# Spec: BGP one-off defects — 1: BGP engine

| Field | Value |
|-------|-------|
| Status | verification |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Each item repairs incorrect shipped BGP engine behavior (wire framing, session lifecycle, reactor forwarding/recovery packing, config validation, and CLI decode) owned under `ai/doors/bgp-engine.md` |
| RFC gaps | - |
| Depends | - |
| Phase | 4/4 |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-12-06 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Parent umbrella: `plan/release/fixes/spec-bgp-one-off-defects.md`. This child owns the 54 open BGP engine journal rows under `ai/doors/bgp-engine.md` (`internal/component/bgp/{reactor,fsm,message,wireu,config,cli,server,format,textparse}` and `internal/core/bgp/`, plus the lockstep text-event parser update in `internal/component/bgp/plugins/rs/server_text.go` for AC-6), after retiring 6 rows verified already fixed at HEAD in `## Rows found already fixed`.

## Task

Repair the remaining 54 open one-off defects in the BGP engine discovered during the journal sweep and subsequent verification passes, after retiring the 33 already-fixed rows documented in the parent umbrella (`plan/release/fixes/spec-bgp-one-off-defects.md`) and the 6 additional rows verified fixed at HEAD (`## Rows found already fixed`). Every defect follows TDD: read the producer at HEAD, reproduce with a red test, implement the minimal repair preserving buffer-first zero-copy encoding and existing mechanisms, and close the corresponding `plan/journal/` row with `fixed: `.

Standing architectural rules applied to every item here:
- **BGP peer failures, essential-service boot, and commit retry (2026-11-29/30 and 2026-12-01 rulings, `docs/architecture/core-design.md`)**: essential services (including the BGP engine itself) hold boot on an engine-level boot failure (keeping only the management plane running), whereas per-peer configuration failures added by AC-11 (`Session.buildOpenFromSnapshot` > 4096 octets) or AC-21 (peer/group name collision) refuse at commit, reload, and `ze config validate`, and at `ze start` leave only the affected peer unstarted and reported with a declared doctor code in logs and `ze doctor` while Ze remains in service with the BGP engine running. An accepted configuration commit that corrects a peer held at startup retries that neighbour without restarting unrelated established peers.
- **Doctor coverage for `Warn`/`Error` and report-bus raises**: every newly added `Warn`/`Error` line (such as static-route send failures in `peer_static_wire.go`, unsplit MP NLRI logging in `text_human.go`, and recovered forward-batch panics in `forward_pool.go`) carries a literal or constant declared doctor code under `code`, and lasting/transient conditions (including clearing `op-queue-full` on drain and cleanup) use `internal/core/report` under their registered code.
- **No non-Linux release blocker**: the macOS GTSM socket setup row (`silent-fall-through` 2026-09-27) is retained in ownership here so no open row is orphaned, with production Linux behavior unchanged and macOS-only work explicitly marked non-blocking for first release per `ai/META-DECISIONS.md` ("Production is Linux. A check, test or defect that exists only on macOS waits until after the first release.").

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts, process boundary, public `pkg/` API, compile-out boundaries
  → Constraint: no BGP engine fix introduces a direct call across a plugin process boundary or leaks gated imports into always-on code.
- [ ] `ai/doors/bgp-engine.md` - reactor, FSM, wire/wireu, pools, filter pipeline, and encoding contexts
  → Constraint: keep `WriteTo(buf, off) int` buffer-first encoding, per-family/per-direction ADD-PATH contexts, and FIFO cache ack order.
- [ ] `docs/architecture/core-design.md` - 2026-11-29/30 essential-service boot rulings, 2026-12-01 BGP peer failure and commit-retry rulings, 2026-11-30 lock-free `onFilterDefinitionChanged` peer list, WireUpdate, buffer-first encoding, and policy filter chain
  → Constraint: an essential BGP engine failure holds boot (management plane only), whereas an invalid per-peer configuration leaves only the affected peer down with a declared doctor code while Ze stays in service, and an accepted corrective commit retries the held neighbour; peer additions/removals replace the atomic published peer list under `r.mu` so `onFilterDefinitionChanged` never acquires `r.mu`.
- [ ] `docs/architecture/bgp/structural-forwarding.md` - forward rails, recovery admission, and packing
  → Constraint: recovery packing and overflow release preserve route delivery and per-source FIFO ordering.
- [ ] `docs/architecture/buffer-architecture.md` - `bufMux` pool sizing and ownership lifetimes
  → Constraint: pooled buffers are never returned to callers after release; idle 64K blocks yield budget to 4K demand.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4271.md` - Sections 4.3, 5, 5.1.2 (Partial bit, combined withdraw/announce, AS_PATH prepend)
- [ ] `standards/rfc/short/rfc7606.md` - Section 5.1 (single-field UPDATE relay invariant)
- [ ] `standards/rfc/short/rfc2545.md` - Section 3 (IPv6 link-local next hop scope)
- [ ] `standards/rfc/short/rfc4724.md` - Section 4.1 (initial update / End-of-RIB deferral under update-delay)
- [ ] `standards/rfc/short/rfc8654.md` - Sections 4, 6 (OPEN 4096-octet ceiling)
- [ ] `standards/rfc/short/draft-ietf-bess-mup-safi.md` - Sections 3.2, 3.3.12 (MUP extended community forms)
- [ ] `standards/rfc/short/rfc9012.md`, `standards/rfc/short/rfc9552.md`, `standards/rfc/short/rfc7752.md` - Tunnel Encap, BGP-LS fixtures and length-sum validation

**Key insights:**
- Condition-flip re-advertisement (`reactor_readvertise.go`) was completed by `spec-rfc2545-readvertise-on-condition-flip`; this child owns only the receiving-interface scope guard in `peerOnLink`.
- AC-4 (old AC-7) storage (`c0fad815db`), AS4 conversion (`30d31d0b49`), community rebuild (`313de90fee`), and Prefix-SID cleanup (`6c22530c23`) have already landed; only typed `Flags()` and peer-visible end-to-end wire proof remain here.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/peer.go` - `getPluginFamilies` returns global `r.api.GetDecodeFamilies()` instead of per-peer `PluginRegistry.DecodeFamiliesForPlugins`; `raiseOpQueueFull` raises `op-queue-full` without a matching clear on drain or cleanup; `lowerReplayFence` has no timeout/owner-exit release.
- [ ] `internal/component/bgp/reactor/session_negotiate.go` - `offeredMultiprotocol` falls back to global `pluginFamilies()`; `Session.buildOpenFromSnapshot` lacks a 4096-octet cap refusal.
- [ ] `internal/component/bgp/reactor/recovery_owed.go`, `forward_bucket.go`, `relay_recovery.go`, `forward_rs.go` - recovery packing intermittently splits 300 prefixes across 10–21 UPDATEs in `TestRecoveryPackLiveDepartureOneUpdatePerFit`; `reactorForwardRSSectionResult` releases `r.mu.RLock()` with a bare `r.mu.RUnlock()` rather than `defer`.
- [ ] `internal/component/bgp/reactor/forward_pool.go` - `fwdPool.safeBatchHandle` recovers panics without tearing down the affected session (`Peer.fwdChannelPending` for `overflowPending` already landed in `0b6d4155c5`).
- [ ] `internal/component/bgp/reactor/link_scope.go` - `peerOnLink` scope check for relayed IPv6 link-local next hops alongside `readLinkTables` / `scopePublishMu`.
- [ ] `internal/component/bgp/reactor/reactor.go`, `listener.go`, `peer_run.go`, `reactor_dynamic.go` - shutdown accept/reconnect sealing, per-peer listener vs dynamic group inbound, dynamic group listener startup ordering, and `BGPRawCaptureSnapshot` second-granularity timestamps.
- [ ] `internal/component/bgp/reactor/session_prefix.go` - `Session.checkPrefixLimits` offered count accounting on unknown withdrawals.
- [ ] `internal/component/bgp/reactor/reactor_api_batch.go` - `reactorAPIAdapter.SendRoutes` discards `CommitService.Commit` errors and over-reports `RoutesAnnounced` (FlowSpec zero-length next hop already landed in `4358372547` and `824554b1e7`).
- [ ] `internal/component/bgp/reactor/reactor_api_relay.go`, `bufmux.go` - relay pool dry handling and `bufMuxStd`/`bufMuxExt` shared byte budget.
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `recordCreatedPeerLocked` overwrites an operator-configured peer of the same name at a different address.
- [ ] `internal/component/bgp/reactor/operation.go`, `config.go` - `peerSettingsFromOperationConfig` calls `parsePeerFromTree` without setting `settings.Name = peerName` (`parsePeerSettings` never sets `ps.Name`).
- [ ] `internal/component/bgp/reactor/update_delay.go`, `peer_static_wire.go`, `peer_rib_routes.go` - update-delay peer-up replay loss, DEBUG-only static send drop, unused `buildWithdrawNLRI`.
- [ ] `internal/component/bgp/wireu/split.go` - `buildCombinedUpdates` same-prefix withdraw+announce relay (`TranscodeASPath` bounds and `as-path-prepend` width already landed in `af69577952`, `4968c1f188`, `7e2d5ef4d2`).
- [ ] `internal/component/bgp/format/text_human.go`, `internal/component/bgp/textparse/keywords.go`, `internal/component/bgp/plugins/rs/server_text.go`, `internal/component/bgp/cli/decode_human.go`, `internal/core/bgp/attribute/builder_parse.go` - unsplit MP NLRI text formatting/parsing (`<state-event>` multi-word reason already landed in `4ef90497c6`), human decode unknown attributes, and `ParseSingleExtCommunity` MUP forms.

**Behavior to preserve:**
- Zero-copy buffer-first wire encoding (`WriteTo(buf, off) int`), existing `ContextID` fast paths, RFC 8654 65535-octet UPDATE support, and all already-retired fixes listed in the parent umbrella and `## Rows found already fixed`.

**Behavior to change:**
- Only the 21 remaining active engine ACs listed in `## Acceptance Criteria` below (AC-15 and AC-20 retired as already fixed at HEAD).

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| OPEN construction & MP family offering | `internal/component/bgp/reactor/session_negotiate.go` `Session.buildOpenFromSnapshot`, `offeredMultiprotocol`; `reactor/peer.go` `Peer.getPluginFamilies`; `internal/component/plugin/registration.go` `PluginRegistry.DecodeFamiliesForPlugins` | Builds every OPEN from an immutable settings snapshot, offering configured families or falling back to global `GetDecodeFamilies()` without a 4096-octet ceiling check | Extends: AC-1 narrows `getPluginFamilies` to per-peer `DecodeFamiliesForPlugins` (so unconfigured, unattached peers receive implicit `ipv4/unicast`); AC-11 enforces the RFC 8654 4096-octet OPEN cap in `Session.buildOpenFromSnapshot` and config validation |
| Recovery admission and packing | `internal/component/bgp/reactor/recovery_owed.go` `recoveryWorker.decide`; `forward_bucket.go` `recoveryBucketMerge`; `relay_recovery.go` | Creates one admission per lookup chunk and packs compatible updates within that admission | Extends: AC-2 repairs the packing recurrence while preserving route delivery and `TestRecoveryPackLiveDepartureOneUpdatePerFit` |
| Link scope & RFC 2545 common-subnet publication | `internal/component/bgp/reactor/link_scope.go` `linkScope`, `peerOnLink`, `sharesNextHopSubnet`, `Peer.refreshLinkScope`, `storeLinkScopeLocked`; `Reactor.readLinkTables`, `Peer.scopePublishMu` (`docs/architecture/bgp/interface-event-reactions.md`) | Publishes ordered interface/neighbor snapshots per peer and evaluates RFC 2545 Section 3 common-subnet inclusion | Extends: AC-3 tightens `peerOnLink` receiving-interface scope while preserving `readLinkTables` and `scopePublishMu` ordered publication |
| Stored Partial preservation (AC-4 phases 1–4) | `storage/attrparse.go` (`c0fad815db`), `wireu/aspath_collapse.go` (`30d31d0b49`), `filter_community/handler.go` (`313de90fee`), `reactor/forward_prefix_sid.go` (`6c22530c23`); `internal/core/bgp/attribute/` `Flags()` | Preserves received Partial bits through storage, AS4 conversion, community rebuilds, and Prefix-SID cleanup | Extends: AC-4 finishes typed `Flags()` preservation and peer-visible end-to-end wire proof |
| Wire UPDATE splitter | `internal/component/bgp/wireu/split.go` `buildCombinedUpdates` | Splits mixed UPDATE payloads into RFC 7606 single-field messages | Extends: AC-5 relays same-prefix withdraw+announce as announce-only across IPv4 unicast and MP families |
| Native text event formatter & parser | `internal/component/bgp/format/text_human.go` `appendFilterResultText`, `appendTextFamilyNLRIs`, `appendStateChangeText`; `internal/component/bgp/textparse/keywords.go`; `internal/component/bgp/plugins/rs/server_text.go` `parseTextNLRIOps` (`docs/architecture/api/text-format.md`) | Formats native UPDATE and state events for text-mode plugins and parses `<nlri-section>` operations, currently skipping `fam.SplitErr != nil` | Extends (with departure on `text-format.md`): AC-6 adds top-level `nlri-error <family> <action> <reason-token> raw <hex>` formatting, `Warn` doctor logging, and lockstep `textparse`/`rs` parsing |
| Reactor shutdown, listener dispatch, dynamic groups, and capture | `internal/component/bgp/reactor/reactor.go` `Reactor.Stop`, `BGPRawCaptureSnapshot`; `listener.go` `startListenerForAddressPort`; `peer_run.go`; `reactor_dynamic.go`; `peer_initial_sync.go` | Manages peer sockets, shared vs per-peer listeners, dynamic group startup, initial-sync EOR, and raw capture snapshots | Extends: AC-7 seals shutdown accepts/reconnects; AC-10 fixes initial-sync EOR ordering and RFC 3339 Nano capture timestamps; AC-13 fixes dynamic group listener startup; AC-21 fixes per-peer vs dynamic group listener dispatch |
| Inbound prefix limit accounting | `internal/component/bgp/reactor/session_prefix.go` `Session.checkPrefixLimits` | Tracks offered and installed prefix counts against configured limits | Extends: AC-8 leaves offered count unchanged on withdrawals of unknown prefixes |
| Route-server fast-path forwarding lock handling | `internal/component/bgp/reactor/forward_rs.go` `reactorForwardRSSection`, `reactorForwardRSSectionResult` | Holds `r.mu.RLock()` across RS peer selection (`notifyOneMessage` in `reactor_notify.go` already uses `defer` via `f258023eb5`) | Extends: AC-9 replaces bare `r.mu.RUnlock()` in `reactorForwardRSSectionResult` with `defer` |
| CLI human UPDATE decoder | `internal/component/bgp/cli/decode_human.go` `formatAttributesHuman` | Renders seven known attributes in `ze bgp decode` human mode and omits all others | Extends: AC-14 renders every present attribute, printing unknown attribute codes as code plus hex |
| Buffer multiplexer (`bufMux`) and peer-up relay | `internal/component/bgp/reactor/bufmux.go` `bufMuxStd`, `bufMuxExt`; `reactor/reactor_api_relay.go` | Allocates pooled 4K standard and 64K extended session read buffers under a shared byte budget and relays peer-up updates | Extends: AC-16 lets an idle 64K pool yield blocks to 4K demand and makes peer-up replay wait/retry instead of dropping routes |
| Named commit & RIB route send reporting | `internal/component/bgp/reactor/reactor_api_batch.go` `reactorAPIAdapter.SendRoutes`; `internal/component/bgp/rib/commit.go` `CommitService.Commit` | Commits batches per peer but sets `RoutesAnnounced` before the loop and discards `Commit` errors | Extends: AC-17 propagates `Commit` errors and reports the true transmitted route count |
| Peer config parsing, reload ops, and API peer creation | `reactor/config.go` `PeersFromTree`, `parsePeerFromTree`; `reactor/operation.go` `peerSettingsFromOperationConfig`; `reactor/reactor_api.go` `recordCreatedPeerLocked`; `bgp/config/resolve.go` `ResolveBGPTree` | Parses peer trees, resolves peer/group namespaces, and records runtime-created peers in `r.configTree` | Extends: AC-18 sets `settings.Name` in `peerSettingsFromOperationConfig`; AC-21 refuses peer/group name collisions; AC-22 refuses API peer collisions against operator peers |
| Extended community named parser | `internal/core/bgp/attribute/builder_parse.go` `ParseSingleExtCommunity`, `parseMUPSegmentIdentifier` | Parses `target`, `origin`, and 2-octet/4-octet Direct-Type `mup` extended communities | Extends: AC-19 adds IPv4/4-octet-AS administrator forms and Interwork sub-types per `draft-ietf-bess-mup-safi` and corrects the doc comment |
| Forward pool workers and panic recovery | `internal/component/bgp/reactor/forward_pool.go` `fwdPool.safeBatchHandle`, `fwdBatchHandler`, `fwdWorker.overflowPending`, `Peer.fwdChannelPending` (`docs/architecture/forward-congestion-pool.md`) | Runs per-destination batched TCP writes, recovers worker panics, and tracks overflow/channel pending counts (`Peer.fwdChannelPending` landed in `0b6d4155c5`) | Extends: AC-23 tears down the affected session on recovered `safeBatchHandle` panic and fixes `fwdBatchHandler` AIGP receipt discard |
| Operator warnings on the report bus | `internal/core/report` `RaiseWarningFix`/`ClearWarning`; `reactor/peer.go` `Peer.raiseOpQueueFull`; `reactor/peer_run.go` `Peer.cleanup` | Raises lasting peer conditions under the peer address and clears `prefix-hold` on cleanup | Extends: AC-23 adds the missing clear half for `op-queue-full` on queue drain and `Peer.cleanup` |
| Peer replay fence, peer-up barrier, update-delay hold, and static wire delivery | `reactor/peer.go` `Peer.lowerReplayFence`, `Peer.SetPeerUpBarrier`; `reactor/update_delay.go` `updateDelayHold`, `Peer.startInitialRoutes`; `reactor/peer_static_wire.go` `Peer.sendStaticRoutesWithNextHops`; `reactor/peer_rib_routes.go` `buildWithdrawNLRI` | Gates live forwards behind initial replay, defers initial sync under `update-delay`, writes configured static routes, and retains unused `buildWithdrawNLRI` | Extends: AC-23 releases `lowerReplayFence` on owner exit/timeout, preserves peer-up replay under `update-delay`, logs static send errors at `Warn` with a doctor code without abandoning later routes, and removes or wires unused `buildWithdrawNLRI` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Every plugin, ours included, runs either internal (a goroutine in the daemon) or external (a forked subprocess that talks only over TLS and RPC). The SDK hides which. Code that only works internal is broken." | agrees | Every fix keeps full internal and external process-boundary parity with zero shared-memory shortcuts. |
| `docs/architecture/core-design.md` | Executive Summary | the // Design: page of internal/component/bgp/reactor/peer.go and 25 sibling engine files | "`ze` and `le` are personalities of the single `cmd/ze` codebase." | agrees | All repairs stay inside the modular component/plugin architecture without breaking component isolation or startup resilience. |
| `docs/architecture/api/architecture.md` | Implementation Status | anchored to internal/component/bgp/reactor/peer.go and sibling engine files | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/capability-contract.md` | Implementation Status | anchored to internal/component/bgp/reactor/peer.go; anchored to internal/component/bgp/reactor/reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/commands.md` | Overview | anchored to internal/component/bgp/reactor/peer.go and sibling engine files | "Ze uses verb-first command paths with JSON or text encoding." | agrees | Command repairs preserve verb-first paths, YANG parameter validation, and shared answer-shape conversion. |
| `docs/architecture/api/ipc_protocol.md` | Overview | anchored to internal/component/bgp/reactor/peer.go; reactor.go; format/text_human.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/json-format.md` | Overview | the // Design: page of internal/component/bgp/format/text_human.go and anchored reactor/server files | "Ze outputs JSON messages to external processes via stdout." | agrees | JSON event and decode repairs keep existing envelope keys intact. |
| `docs/architecture/api/process-protocol.md` | Overview | the // Design: page of internal/component/bgp/reactor/reactor_api_relay.go and anchored engine files | "Ze plugins communicate with the engine via newline-framed YANG RPCs" | agrees | All engine/plugin fixes stay on the newline-framed YANG RPC and DirectBridge contracts. |
| `docs/architecture/api/update-syntax.md` | Status | anchored to internal/component/bgp/reactor/peer.go; reactor_api_batch.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/behavior/fsm-open-sent.md` | TL;DR | anchored to internal/component/bgp/reactor/peer.go; session_negotiate.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/behavior/fsm.md` | TL;DR (Read This First) | anchored to internal/component/bgp/reactor/peer.go; reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | anchored to internal/component/bgp/reactor/peer.go; session_negotiate.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/bgp/structural-forwarding.md` | The ordering constraint | anchored to internal/component/bgp/reactor/peer.go; recovery_owed.go; forward_rs.go | "**`extractWireNLRIRecords` MUST run before forwarding.**" | agrees | Recovery packing and RS forwarding fixes preserve the pre-forwarding extraction order and zero-loss route delivery. |
| `docs/architecture/config/syntax.md` | TL;DR (Read This First) | anchored to internal/component/bgp/reactor/peer.go; reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/encoding-context.md` | TL;DR (Read This First) | anchored to internal/component/bgp/reactor/peer.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/forward-congestion-pool.md` | Invariant | the // Design: page of internal/component/bgp/reactor/forward_bucket.go and anchored pool files | "**Congestion does not silently discard a current route.**" | agrees | Dry-pool retry, `bufMux` 64K-to-4K yielding, and `overflowPending` pool-channel coverage enforce zero silent route loss. |
| `docs/architecture/meta/role.md` | Keys Set | anchored to internal/component/bgp/reactor/peer.go; reactor_dynamic.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/plugin/plugin-system.md` | Where each layer lives | anchored to internal/component/bgp/reactor/peer.go; forward_pool.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | the // Design: page of internal/component/bgp/reactor/relay_recovery.go and anchored reactor files | "This is the **implementation reference** for Pool + Wire design in API programs:" | agrees | Recovery admission and relay fixes preserve the existing pool and wire ownership design. |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | anchored to internal/component/bgp/reactor/peer.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/update-building.md` | TL;DR (Read This First) | the // Design: page of internal/component/bgp/reactor/recovery_owed.go and anchored files | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/capabilities.md` | TL;DR (Read This First) | anchored to internal/component/bgp/reactor/peer.go; session_negotiate.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `ai/doors/bgp-engine.md` | Boundaries | the door covering internal/component/bgp/reactor/* and sibling engine files | "**Encoding is buffer-first:** `WriteTo(buf, off) int` into a pooled buffer" | agrees | Every BGP engine wire fix preserves buffer-first encoding into pooled buffers and respects engine/plugin boundaries. |
| `docs/architecture/bgp/protocol-event-capture.md` | Enabling it | anchored to internal/component/bgp/reactor/session_negotiate.go; peer_run.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/edge-cases/extended-message.md` | TL;DR | anchored to internal/component/bgp/reactor/session_negotiate.go; peer_run.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/bgp/egress-attribute-rules.md` | The two rules | anchored to internal/component/bgp/reactor/recovery_owed.go; forward_rs.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | anchored to internal/component/bgp/reactor/recovery_owed.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/buffer-architecture.md` | Executive Summary | the // Design: page of internal/component/bgp/reactor/bufmux.go and anchored forward files | "Ze uses a **buffer-first** architecture where BGP messages are represented as byte buffers with iterators and partial parsers." | agrees | Every wire, `bufMux`, and relay fix keeps buffer-first encoding and bounded pooled lifetimes. |
| `docs/architecture/rib/unified-locrib.md` | Owner requirement: internal and external system RIB | anchored to internal/component/bgp/reactor/relay_recovery.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | anchored to internal/component/bgp/reactor/forward_rs.go; peer_run.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/route-selection.md` | Overview | anchored to internal/component/bgp/reactor/forward_rs.go; forward_pool.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/behavior/fsm-established.md` | TL;DR | anchored to internal/component/bgp/reactor/forward_pool.go; peer_run.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/congestion-industry.md` | Sources | anchored to internal/component/bgp/reactor/forward_pool.go; reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | anchored to internal/component/bgp/reactor/link_scope.go; reactor.go | "**Watch the kernel address table, not the interface bus topics.**" | agrees | Keeps `peerOnLink` receiving-interface scope aligned with the kernel neighbor table; condition-flip re-advertisement was already delivered separately (`spec-rfc2545-readvertise-on-condition-flip`). |
| `docs/architecture/behavior/signals.md` | Supported Signals | anchored to internal/component/bgp/reactor/reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/config/apply-ordering.md` | The requirement | anchored to internal/component/bgp/reactor/reactor.go; reactor_dynamic.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/config/environment.md` | Overview | anchored to internal/component/bgp/reactor/reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/overview.md` | 1. What is Ze? | anchored to internal/component/bgp/reactor/reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/rib-transition.md` | Executive Summary | anchored to internal/component/bgp/reactor/reactor.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/behavior/fsm-active.md` | TL;DR | anchored to internal/component/bgp/reactor/peer_run.go; session_bfd_strict.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/behavior/fsm-connect.md` | TL;DR | anchored to internal/component/bgp/reactor/peer_run.go; session_bfd_strict.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/behavior/fsm-idle.md` | TL;DR | anchored to internal/component/bgp/reactor/peer_run.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/diagnostics/event-history-rings.md` | The decisions | anchored to internal/component/bgp/reactor/peer_run.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/mrt.md` | Packages | anchored to internal/component/bgp/reactor/peer_run.go; reactor_notify.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/bgp/on-demand-origination.md` | The decisions | anchored to internal/component/bgp/reactor/peer_initial_sync.go | "**Announce uses the existing local build, export and socket path.**" | agrees | Preserved unchanged: `SendRoutes` error/count reporting (AC-17) and initial-sync EOR ordering (AC-10) extend the existing origination path without duplicating it. |
| `docs/architecture/edge-cases/as4.md` | Overview | anchored to internal/component/bgp/reactor/reactor_dynamic.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/bgp/replay-cursor.md` | The decisions | anchored to internal/component/bgp/reactor/reactor_api_batch.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/rfc7606-relay-shape.md` | The requirement | anchored to internal/component/bgp/reactor/reactor_api_batch.go; wireu/split.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/text-format.md` | Current Format | a page this spec modifies; anchored to internal/component/bgp/format/text_human.go; plugins/rs/server_text.go; textparse/keywords.go | "<update-body>   ::= <attribute>* <nlri-section>*" | departs | AC-6 extends `<update-body>` with top-level `<nlri-error> ::= ["next" <address>] "nlri-error" <family> <action> <reason-token> "raw" <hex>` so unsplit MP NLRIs are no longer silently dropped; `docs/architecture/api/text-format.md`, `textparse/keywords.go`, and `plugins/rs/server_text.go` are updated in the same work. (`<state-event>` `<reason> ::= "reason" <token>` already holds at HEAD via `4ef90497c6`.) |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | anchored to internal/component/bgp/reactor/reactor_api.go; operation.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | anchored to internal/component/bgp/reactor/reactor_api.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/exabgp-bridge.md` | The bridge translates in two directions | anchored to internal/component/bgp/server/events.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/text-coverage.md` | Message Type Coverage | anchored to internal/component/bgp/format/text_human.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/api/text-parser.md` | Current Parser | anchored to internal/component/bgp/format/text_human.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/messages.md` | TL;DR (Read This First) | the // Design: page of internal/component/bgp/wireu/split.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `docs/architecture/wire/mp-nlri-ordering.md` | Key Insight | anchored to internal/component/bgp/wireu/split.go | - | silent | This page is anchored via shared source files and is silent on the specific defect repairs in this BGP engine defect pass; its documented invariants are preserved untouched. |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering internal/component/bgp/plugins/rs/server_text.go (AC-6 lockstep text-event parser) | "**Reach the engine through the bus, DirectBridge or a text command, never a plain call into `reactor` or another component.**" | agrees | AC-6's lockstep `nlri-error` parser update in `plugins/rs/server_text.go` stays purely on the text-event stream and `textparse` leaf constants with no engine call. |
| `ai/doors/le-tooling.md` | Boundaries | the door covering test/plugin/open-over-4096-peer-isolated.ci | "**A compiled Go fixture returns an error when an assertion fails** (`ai/patterns/functional-test.md`, `ai/rules/testing.md`)." | agrees | Every functional `.ci` test created or modified asserts on live state and fails closed on unmet assertions. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP." | agrees | Preserved unchanged: these BGP engine repairs touch no data-plane backend selector or VPP verifier. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`" | agrees | Preserved unchanged (as amended for additional services by the 2026-11-26 and 2026-11-29 decisions below): these BGP engine repairs touch no data-plane mismatch check. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Preserved unchanged: these BGP engine repairs touch no VPP firewall verifier. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`:" | agrees | Preserved unchanged: these BGP engine repairs touch no data-plane backend selector. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`)." | agrees | Preserved unchanged: this one-off fix pass adds no session-level next-hop override and keeps export-chain next-hop rewriting intact. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `statement` block. Selected by Thomas on 2026-11-23 and unified into `policy { statement }` on 2026-12-04" | agrees | Preserved unchanged: export-chain next-hop authoring forms (`policy { statement }` and built-in `next-hop:*` refs) remain untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`)" | agrees | Preserved unchanged: built-in export next-hop steps and config-compile tail append remain untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset." | agrees | Preserved unchanged: next-hop folding and raw-override provenance remain untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Preserved unchanged: explicit next-hop validation on import and export chains remains untouched. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | Preserved unchanged: locally originated FlowSpec batches preserve their originator-chosen zero-length next hop. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam" | agrees | Preserved unchanged: implied filter publication remains intact. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start:" | agrees | Preserved unchanged: applies to additional services only (per the 2026-11-29 essential-services ruling below); BGP engine repairs touch no additional-service boot policy, while per-peer BGP failures follow the 2026-12-01 ruling below. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start:" | agrees | Preserved unchanged: applies to additional services with kernel/VPP mismatch only (essential services hold boot per 2026-11-29); these BGP engine repairs touch no VPP mismatch check. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS), BGP, static routes and every BGP filter, hold the boot: when one fails at boot, ze does not start in service." | agrees | Preserved unchanged: BGP engine boot failures continue to hold boot, while per-peer configuration errors (AC-11, AC-21) follow the 2026-12-01 BGP peer failure ruling below. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running:" | agrees | Preserved unchanged: mandatory-plugin management-plane boot fallback is untouched by these BGP engine repairs. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock `r.mu`." | agrees | Honored directly: reactor peer additions/removals in AC-21 and AC-22 replace the published immutable peer slice under `r.mu`, and `onFilterDefinitionChanged` never takes `r.mu`. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported for the affected peers." | agrees | Honored directly: per-peer configuration failures (AC-11 OPEN > 4096, AC-21 peer/group collision) report the affected peers under declared doctor codes while Ze remains in service with the BGP engine running. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment, including a neighbour held at startup whose configuration was corrected." | agrees | Honored directly: any neighbour held at startup for AC-11 OPEN > 4096 or AC-21 name collision is retried when an accepted commit corrects its definition, without restarting unrelated established peers. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "A firewall term's `source-address` and `destination-address` are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | Preserved unchanged: these BGP engine repairs touch no firewall config schema or editor leaf-lists. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "places an inline `# implied: ...` comment on the same line after the statement naming what was added and why" | agrees | Preserved unchanged: `\| implied` rendering is untouched by these BGP engine fixes. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path." | agrees | Preserved unchanged: all repairs stay on existing bus participant registrations. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them." | agrees | Preserved unchanged: bus destination filtering semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant." | agrees | Preserved unchanged: bus receive-source filtering semantics are untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant:" | agrees | Preserved unchanged: bus message allow-list enforcement is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant." | agrees | Preserved unchanged: bus filter compilation is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner." | agrees | Preserved unchanged: bus participant non-arbitration is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote" | agrees | Preserved unchanged: bus default/effective display is untouched. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback (127.0.0.1 / ::1) only" | agrees | Preserved unchanged: gNMI listener TLS policy is untouched by these BGP engine repairs. |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer." | agrees | Preserved unchanged: no RIB or distribution switch is added to BGP peer configuration; bus-only `rib` control remains intact. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops" | agrees | Preserved unchanged: no command path or pipe grammar changes here. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere, such as to a file, and it never changes what the command does." | agrees | Preserved unchanged: pipe override and side-effect isolation semantics are untouched. |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | Preserved unchanged: graceful-restart marker storage reservation and failure handling are untouched by these engine fixes. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason" | agrees | Preserved unchanged: engine operation message declarations and authorization profiles are untouched. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Honored directly: dry-pool retry and lossless delivery preserve subscribed events without silent queue drops. |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | Preserved unchanged: optional-dependency plugin boot handling and fail-closed reload rules are untouched. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | Preserved unchanged: Stage 1 declare-mode purity and offline schema probing are untouched. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | Preserved unchanged: FlowSpec zero-length next hop and explicit `session flowspec-redirect-next-hop true` opt-in (already landed in `4358372547`) remain untouched. |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row (`refeed-local`) is a same-session write that carries the stored sent receipt and no replay marker:" | agrees | Preserved unchanged: condition-flip `refeed-local` revision advancement and replay receipt semantics remain intact across AC-3, AC-16, and AC-23. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | Preserved unchanged: new BGP interop scenarios declare only the kernel capabilities they require. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal." | agrees | Preserved unchanged: historical ExaBGP 4.2 api-flow comparison rules are untouched by these BGP engine repairs. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4." | agrees | Preserved unchanged: ExaBGP VPN helper startup race remains scoped to spec #4. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support." | agrees | Preserved unchanged: no RFC 2439 route-flap dampening is added or assumed by these BGP engine repairs. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "Interface and neighbor change re-advertisement runs the first flip immediately, then coalesces bursts behind a per-peer cooldown" | agrees | Preserved unchanged: RFC 2545 condition-flip re-advertisement and 1A burst coalescing were completed by `spec-rfc2545-readvertise-on-condition-flip` (dampening clause superseded by 2026-12-02 row above). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "The unit of an interface or neighbor change re-advertisement is the candidate family toward the peer whose answer changed:" | agrees | Preserved unchanged: AC-3 repairs only `peerOnLink` receiving-interface scope; candidate-family re-advertisement stays intact. |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out, the configuration reload and the establishment, each from the address and neighbor tables read through one ordered reader (`readLinkTables`)" | agrees | Honored directly: AC-3's `peerOnLink` repair preserves ordered link-scope publication through `readLinkTables` and `scopePublishMu`. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "A peer with `rib from disable` answers a route refresh the way ExaBGP does:" | agrees | Preserved unchanged: ExaBGP-style route-refresh handling for `rib from disable` peers is untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "5.0 format for API 4 neighbor inspection" | agrees | Preserved unchanged: ExaBGP API 4 neighbor inspection format is untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | Preserved unchanged: ExaBGP scripts stay ordinary external bus endpoints. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer." | agrees | Preserved unchanged: migrated ExaBGP script RIB-skip controls remain bus-only and untouched. |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar" | agrees | Preserved unchanged: ExaBGP base64 positional wire UPDATE transport is untouched. |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time for each peer and route refusal class." | agrees | Honored directly: forwarding, recovery, and overflow repairs (AC-2, AC-21) preserve atomic per-peer route refusal accounting with zero work on accepted routes. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only." | agrees | Preserved unchanged: config screen-display formatting rules are untouched by these BGP engine repairs. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block prints its entry on the list's own line, on a screen an operator reads" | agrees | Preserved unchanged: grouped-list screen formatting is untouched by these BGP engine repairs. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context (`peer edge {`, for a missing mandatory field or a duplicate remote address) is not shown in the view under that context's path" | agrees | Preserved unchanged: editor context-view validation hint placement is untouched by these BGP engine repairs. |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Preserved unchanged: AC-21 and AC-22 refuse colliding peer/group names cleanly without introducing duplicate keys or generated storage addresses. |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together: selected output to one destination owes no order between UPDATEs for different prefixes" | agrees | Honored directly: AC-2 asserts single-prefix withdrawal replacement and packing counts (1 UPDATE for 300 prefixes), never cross-prefix wire order across separate UPDATEs. |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "The BGP RIB resolves next hops against directly connected networks without the operator writing a `connected { }` block." | agrees | Preserved unchanged: implied `connected` loading for BGP RIB next-hop resolution is untouched by these BGP engine repairs. |
| `standards/rfc/short/rfc2545.md` | Compliance Checklist | protocol requirement (AC-3, AC-23) | "[RFC2545-3-1] [SHALL] A BGP speaker shall advertise to its peer in the Network Address of Next Hop field the global IPv6 address of the next hop, potentially followed by the link-local IPv6 address of the next hop. (§3)" | agrees | AC-3 and AC-23 (`RFC2545-3-1` `nextHopGlobalOctets` proof) enforce global-first IPv6 next-hop encoding. |
| `standards/rfc/short/rfc2545.md` | Compliance Checklist | protocol requirement (AC-3, AC-23) | "[RFC2545-3-3] [SHALL] The link-local address shall be included in the Next Hop field if and only if the BGP speaker shares a common subnet with the entity identified by the global IPv6 address carried in the Network Address of Next Hop field and the peer the route is being advertised to. (§3)" | agrees | AC-3 tightens `peerOnLink` receiving-interface scope and AC-23 strengthens `RFC2545-3-3` `egressNextHopGlobalHalf` proof. |
| `standards/rfc/short/rfc2545.md` | Compliance Checklist | protocol requirement (AC-3) | "[RFC2545-3-4] [SHALL] In all other cases a BGP speaker shall advertise to its peer in the Network Address field only the global IPv6 address of the next hop (the value of the Length of Network Address of Next Hop field shall be set to 16). (§3)" | agrees | AC-3 strips link-local to global-only (length 16) whenever the destination peer does not share the receiving interface's common subnet. |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | protocol requirement (AC-4) | "[RFC4271-5-4] [MUST NOT] If a path with a recognized, transitive optional attribute is accepted and passed along to other BGP peers and the Partial bit in the Attribute Flags octet is set to 1 by some previous AS, it MUST NOT be set back to 0 by the current AS. (§5)" | agrees | AC-4 finishes typed `Flags()` Partial preservation and adds end-to-end wire proof that Partial=1 survives relay. |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | protocol requirement (AC-5) | "[RFC4271-4.3-5] [MUST] However, a BGP speaker MUST be able to process UPDATE messages in this form. (§4.3)" | agrees | AC-5 accepts received UPDATEs naming the same prefix in both withdrawn and NLRI fields without failing. |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | protocol requirement (AC-5) | "[RFC4271-4.3-7] [SHOULD] A BGP speaker SHOULD treat an UPDATE message of this form as though the WITHDRAWN ROUTES do not contain the address prefix. (§4.3)" | agrees | AC-5 relays the overlapping prefix as an announcement only across IPv4 unicast and MP families. |
| `standards/rfc/short/rfc7606.md` | Compliance Checklist | protocol requirement (AC-5) | "[RFC7606-5.1-2] [MUST NOT] o An UPDATE message MUST NOT contain more than one of the following: non-empty Withdrawn Routes field, non-empty Network Layer Reachability Information field, MP_REACH_NLRI attribute, and MP_UNREACH_NLRI attribute. (§5.1)" | agrees | AC-5 preserves RFC 7606 single-field UPDATE splitting in `buildCombinedUpdates` while deduplicating same-prefix withdraw+announce. |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | protocol requirement (AC-23) | "[RFC4271-5.1.2-3] [SHALL] When a given BGP speaker advertises the route to an external peer, the advertising speaker updates the AS_PATH attribute as follows: 1) if the first path segment of the AS_PATH is of type AS_SEQUENCE, the local system prepends its own AS number as the last element of the sequence (put it in the leftmost position with respect to the position of octets in the protocol message). If the act of prepending will cause an overflow in the AS_PATH segment (i.e., more than 255 ASes), it SHOULD prepend a new segment of type AS_SEQUENCE and prepend its own AS number to this new segment. 2) if the first path segment of the AS_PATH is of type AS_SET, the local system prepends a new path segment of type AS_SEQUENCE to the AS_PATH, including its own AS number in that segment. 3) if the AS_PATH is empty, the local system creates a path segment of type AS_SEQUENCE, places its own AS into that segment, and places that segment into the AS_PATH. (§5.1.2)" | agrees | AC-23 strengthens the `RFC4271-5.1.2-3` `ASPathEdit.recordPrepend` test claim so the checked behavior matches the requirement. |
| `standards/rfc/short/rfc8654.md` | Compliance Checklist | protocol requirement (AC-11) | "[RFC8654-4-2] [MUST] Applications generating information that might be encapsulated within BGP messages MUST limit the size of their payload to take the maximum message size into account. (§4)" | agrees | AC-11 enforces the OPEN payload limit before serialization/transmission in `Session.buildOpenFromSnapshot` and config validation. |
| `standards/rfc/short/rfc8654.md` | Compliance Checklist | protocol requirement (AC-11) | "[RFC8654-6-1] [MUST] [RFC4271] states "The value of the Length field MUST always be at least 19 and no greater than 4096." This document changes the latter number to 65,535 for all messages except for OPEN and KEEPALIVE messages. Section 6.1 of [RFC4271] specifies raising an error if the length of a message is over 4,096 octets. For all messages except for OPEN and KEEPALIVE messages, if the receiver has advertised the BGP Extended Message Capability, this document raises that limit to 65,535. (§6)" | agrees | AC-11 refuses OPEN messages exceeding 4096 octets while leaving extended UPDATEs up to 65,535 octets untouched. |
| `standards/rfc/short/draft-ietf-bess-mup-safi.md` | Compliance Checklist | protocol requirement (AC-19) | "[DRAFT-IETF-BESS-MUP-SAFI-3.3.12-4] [MUST] A PE receiving a Type 2 ST route with a Direct Segment type BGP MUP Extended Community MUST resolve the route using the DSD routes matching that community (Section 3.3.12)" | agrees | AC-19 enables text parsing of all Direct Segment administrator forms of the BGP MUP Extended Community in `ParseSingleExtCommunity`. |
| `standards/rfc/short/draft-ietf-bess-mup-safi.md` | Compliance Checklist | protocol requirement (AC-19) | "[DRAFT-IETF-BESS-MUP-SAFI-3.3.12-6] [MUST] A PE receiving a Type 2 ST route with an Interwork Segment type BGP MUP Extended Community MUST resolve the route using ISD routes that carry a matching Interwork Segment type BGP MUP Extended Community (Section 3.3.12)" | agrees | AC-19 adds Interwork Segment sub-type parsing in `ParseSingleExtCommunity` alongside Direct Segment forms. |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | protocol requirement (AC-23) | "[RFC4724-4.1-7] [MUST] Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent. (Section 4.1)" | agrees | AC-23 repairs `update_delay.go` so peer-up replay completes cleanly before End-of-RIB when the hold releases. |
| `standards/rfc/short/rfc9012.md` | Compliance Checklist | protocol requirement (AC-23) | "[RFC9012-13-3] [MUST NOT] If a Tunnel Encapsulation attribute can be parsed correctly but contains a TLV whose tunnel type is not recognized by a particular BGP speaker, that BGP speaker MUST NOT consider the attribute to be malformed. (§13)" | agrees | AC-23 repairs impossible fixture states in `rfc9012_tunnel_encap_carry_test.go` while keeping valid Tunnel Encap carriage proved. |
| `standards/rfc/short/rfc7752.md` | Compliance Checklist | protocol requirement (AC-23) | "[RFC7752-6.2.2-2] [MUST] An implementation of BGP-LS MUST perform the following syntactic checks for determining if a message is malformed. o Does the sum of all TLVs found in the BGP-LS attribute correspond to the BGP-LS path attribute length? o Does the sum of all TLVs found in the BGP MP_REACH_NLRI attribute correspond to the BGP MP_REACH_NLRI length? o Does the sum of all TLVs found in the BGP MP_UNREACH_NLRI attribute correspond to the BGP MP_UNREACH_NLRI length? o Does the sum of all TLVs found in a Node, Link or Prefix Descriptor NLRI attribute correspond to the Total NLRI Length field of the Node, Link, or Prefix Descriptors? o Does any fixed-length TLV correspond to the TLV Length field in this document? (Section 6.2.2)" | agrees | AC-23 strengthens `rfc7752_length_sums_test.go` so negative tests assert the exact length-sum rejection reason, not only a generic verdict. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Wire OPEN/UPDATE/NOTIFICATION packets on peer TCP sessions (`reactor/session_*.go`).
- Operator API/CLI commands (`create bgp peer`, `ze bgp decode`, `announce` batches) and config load/reload (`reactor/operation.go`, `bgp/config/`).

### Transformation Path
1. Session ingress validates OPEN/UPDATE headers, prefix counts, and attributes (`message/`, `reactor/session_*.go`).
2. Reactor notifies plugins over structured/JSON/text rails (`format/text_human.go`, `textparse/keywords.go`, `plugins/rs/server_text.go`, `server/events.go`).
3. Forward pool, recovery worker, and wire splitter pack and deduplicate egress UPDATEs (`reactor/forward_*.go`, `recovery_owed.go`, `wireu/split.go`).
4. Session write loop transmits framed UPDATEs under the reactor clock and `bufMux` buffer pool.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Peer TCP wire ↔ BGP engine | Framed BGP OPEN/UPDATE/NOTIFICATION bytes (`wireu`, `message`, `reactor`) | Yes (`bgp-rfc4271-partial-bit-frr` 1/1 PASS, `bgp-rfc4271-combined-withdraw-announce-frr` 1/1 PASS, `open-over-4096-peer-isolated.ci` 80/80 PASS, `flowspec-open-capability.ci` 80/80 PASS) |
| BGP engine ↔ Plugins | EventBus / DirectBridge / text events (`server/events.go`, `format/text_human.go`, `plugins/rs/server_text.go`) | Yes (`TestAppendFilterResultTextUnsplitMPNLRI`, `TestParseTextNLRIOpsWithNLRIError`, `TestAppendAttributeTextUnwrapsPartialCommunities` PASS under `-race`) |
| Config / API ↔ Reactor | `ConfigOperation`, `recordCreatedPeerLocked`, `SendRoutes` | Yes (`TestRecordCreatedPeerRefusesOperatorNameCollision`, `TestPeerSettingsFromOperationConfigSetsName`, `TestSendRoutesReturnsCommitError`, `TestResolveBGPTreeRefusesPeerGroupNameCollision` PASS under `-race`) |

### Changed-Wire Census

**Search evidence:** Searched `internal/component/bgp/{reactor,wireu,message,format,textparse,cli,server,config}`, `internal/component/bgp/plugins/rs/server_text.go`, and `internal/core/bgp/attribute` for `buildOpenFromSnapshot`, `buildCombinedUpdates`, `appendFilterResultText`, `parseTextNLRIOps`, `Flags()`, and `BGPRawCaptureSnapshot`; positive controls confirmed in `wireu/split_one_field_per_message_test.go`, `reactor/session_negotiate.go`, `format/text_human.go`, and `plugins/rs/server_text.go`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| BGP OPEN (RFC 8654 §6 4096-octet ceiling & per-peer MP capabilities) | writer | `internal/component/bgp/reactor/session_negotiate.go` `Session.buildOpenFromSnapshot`, `offeredMultiprotocol`; `reactor/peer.go` `Peer.getPluginFamilies` | Builds OPEN capabilities and serializes via `message.Open.WriteTo` | Change: enforce 4096-octet cap before send and offer per-peer configured or peer-attached plugin families (implicit `ipv4/unicast` when neither is set); preserve all valid <= 4096 OPENs |
| BGP OPEN (RFC 8654 §6 4096-octet ceiling & per-peer MP capabilities) | reader | External BGP peers (FRR, BIRD, GoBGP) and `internal/component/bgp/message/open.go` `UnpackOpen` | External peers reject > 4096 OPENs with 1/2 Bad Message Length and negotiate only advertised MP capabilities | Preserve: external peers and `UnpackOpen` already expect <= 4096 OPENs |
| BGP UPDATE (combined withdraw+announce & Partial bit) | writer | `internal/component/bgp/wireu/split.go` `buildCombinedUpdates`; `internal/core/bgp/attribute/` `Flags()` | Encodes relayed UPDATE wire bytes into pooled buffers | Change: drop duplicate withdrawn prefix when announced in same UPDATE, retain Partial on typed rebuilds |
| BGP UPDATE (combined withdraw+announce & Partial bit) | reader | External BGP peers (FRR, BIRD, GoBGP) and `internal/component/bgp/message/update.go` `UnpackUpdate` | Peers parse standard RFC 4271 / 7606 UPDATE frames | Preserve: fixes bring Ze output into strict RFC compliance for peers |
| Plugin text event format (unsplit MP NLRI `nlri-error`) | writer | `internal/component/bgp/format/text_human.go` `appendFilterResultText`; `internal/component/bgp/textparse/keywords.go` | Formats native text UPDATE lines emitted to text-mode plugins | Change (departure from `text-format.md`): emit `nlri-error <family> <action> <reason-token> raw <hex>` when `fam.SplitErr != nil` |
| Plugin text event format (unsplit MP NLRI `nlri-error`) | reader | `internal/component/bgp/plugins/rs/server_text.go` `parseTextNLRIOps`, text-mode external plugins, and `docs/architecture/api/text-format.md` | Parsers consume text event tokens per `text-format.md` BNF | Change: update `textparse/keywords.go`, `plugins/rs/server_text.go`, and `docs/architecture/api/text-format.md` in lockstep |

### Integration Points
- `internal/core/report` - warning raise/clear lifecycle for `op-queue-full`.
- `internal/core/diagnostic` - registered doctor codes for every new `Warn`/`Error` log line and unstarted-peer condition.
- `internal/component/bgp/server/events.go` - state event delivery to dynamic group subscribers.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | All repairs stay inside `internal/component/bgp/` and `internal/core/bgp/` (with `rs/server_text.go` reading only `textparse` leaf constants) |
| No unintended coupling (components stay isolated) | Yes | Shared `message.DeduplicateSameUpdateWithdrawals`/`DedupWithdrawnAgainstAnnounced` sits in `internal/component/bgp/message/update_dedup.go` consumed by both `message` and `wireu` without cycles |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends existing `DecodeFamiliesForPlugins`, `bufMux`, `report`, `wireu`, `message.Splitter`, `linkScope`, and `PeersFromTree` mechanisms |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Wire fixes preserve `WriteTo(buf, off) int` buffer-first encoding and pooled `bufMux` budgets |
| Registration over hardcoding, outbound | Yes | Doctor codes register via `diagnostic.Register` / `diagnostic.RegisterEventCode` (`register_doctor_codes.go`, `register_doctor_open_size.go`, `register_name_collision_doctor.go`) |
| Registration over hardcoding, inbound | Yes | `Peer.getPluginFamilies` calls per-peer `PluginRegistry.DecodeFamiliesForPlugins` instead of global `GetDecodeFamilies()` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Each open row reproduces at HEAD before its fix | Audited against HEAD source on 2026-12-06 (6 already-fixed rows retired) | If a red-first test passes at HEAD, retire that row into `## Rows found already fixed` with commit evidence | Red-first tests per AC (`cc70dd07f4`, `c80065f769`, `65ea005da5`, `71f471f36f`, `2a20c01775`, `670cc23baa`); 12 fixture/RFC rows + `locRIB`/`sendCtxID` + `count offered` verified fixed at HEAD and retired | confirmed |
| A-2 | Condition-flip re-advertisement in `reactor_readvertise.go` and `readLinkTables`/`scopePublishMu` remain intact | `spec-rfc2545-readvertise-on-condition-flip` already landed (`33957b8f1b`) | Preserve existing condition-flip tests when tightening `peerOnLink` | `link_scope_receiving_iface_test.go` + full `reactor` link-scope/readvertise tests PASS under `-race` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Recovery packing fix alters route delivery order or triggers race under `-count=20` | `TestRecoveryPackLiveDepartureOneUpdatePerFit` fails or `-race` trips | Reproduce under `-race -count=20`, attribute root cause before editing, never weaken packing assertion |
| R-2 | Adding `Session.buildOpenFromSnapshot` 4096 refusal or name-collision refusal treats a peer error as a BGP engine boot failure or leaves a corrected peer stuck | Daemon holds boot on an invalid peer or leaves a corrected peer stopped after commit | Follow the 2026-12-01 BGP peer failure and commit-retry rulings (`docs/architecture/core-design.md`): refuse at commit/reload/`ze config validate`, keep only the affected peer down with a doctor code at `ze start` while Ze stays in service, and retry the held peer on an accepted corrective commit |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Live BGP sessions dropped, routes mis-encoded, or recovery packing regressed |
| How is it reverted? | Single commit revert per AC increment |
| Who else touches this path? | `spec-bgp-ls-receiver-accept-and-limit-controls.md`, `spec-doctor-coverage-6-bgp-engine` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Peer OPEN construction with > 4096 bytes of capabilities | → | `Session.buildOpenFromSnapshot` (`reactor/session_negotiate.go`) | `TestBuildOpenRefusesOver4096` and `test/plugin/open-over-4096-peer-isolated.ci` verifying peer stays down with doctor code while healthy peers start and corrective commit retries |
| Received UPDATE withdrawing and announcing one prefix | → | `wireu.buildCombinedUpdates` (`wireu/split.go`) | `TestBuildCombinedUpdatesSamePrefixAnnounceOnly` |
| Text event for UPDATE with unsplit MP NLRI | → | `appendFilterResultText` (`format/text_human.go`) → `parseTextNLRIOps` (`plugins/rs/server_text.go`) | `TestAppendFilterResultTextUnsplitMPNLRI` |
| `create bgp peer` colliding with an existing operator peer name | → | `Reactor.recordCreatedPeerLocked` (`reactor/reactor_api.go`) | `TestRecordCreatedPeerRefusesOperatorNameCollision` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Peer configured without an explicit `family` block negotiates OPEN (`Peer.getPluginFamilies`, `offeredMultiprotocol`, old AC-4) | Under the recommended Choice 1 Option A, `Peer.getPluginFamilies` calls `PluginRegistry.DecodeFamiliesForPlugins` for plugins attached to that peer only: a peer with no `family` block and no attached decode plugin gets an empty `offeredMultiprotocol` list so `capability.Negotiate` applies RFC 4271 implicit `ipv4/unicast` (offering no FlowSpec/BGP-LS/MUP); a peer attaching a decode plugin gets that plugin's families; `test/plugin/flowspec-open-capability.ci` is updated accordingly (with `ze-test-judge` approval once Thomas confirms Choice 1) | Explicitly configured `family { ... }` blocks and peer-attached single-family decode plugins remain advertised as declared |
| AC-2 | Route server relay convergence, withdrawal replacement, overflow suppression, and recovery departure packing (`recovery_owed.go`, `forward_bucket.go`, `forward_rs.go`, old AC-5) | `TestRecoveryPackLiveDepartureOneUpdatePerFit` delivers all 300 prefixes in 1 UPDATE under `-race -count=20`; `modify-oversize-suppress.ci`, `forward-overflow-two-tier.ci`, and `flowspec-redirect-check-refused.ci` are deterministic across repeated runs | Unchanged packing assertions and zero-loss route delivery remain enforced; no assertion weakening is permitted |
| AC-3 | Relayed IPv6 route with link-local next hop evaluated by `peerOnLink` (`reactor/link_scope.go`, old AC-10 scope half) | Link-local next hop is kept only for a destination peer sharing the receiving interface's common subnet per RFC 2545 Section 3, and stripped to global-only otherwise, while preserving `readLinkTables` / `scopePublishMu` ordered publication | Condition-flip re-advertisement of already-sent routes (`spec-rfc2545-readvertise-on-condition-flip`) remains intact |
| AC-4 | Received known optional transitive attribute with Partial=1 re-encoded through typed `Flags()` and relayed peer-to-peer (`internal/core/bgp/attribute/`, old AC-7 remaining wire proof) | End-to-end wire test observes Partial=1 preserved on the transmitted UPDATE (hex assertion) per RFC 4271 Section 5 | Complete attributes (Partial=0) stay Partial=0; explicit operator policies and unknown-attribute paths remain intact |
| AC-5 | Received UPDATE naming the same prefix in both withdrawn and NLRI fields (`wireu/split.go` `buildCombinedUpdates`, old AC-15) | Relayed UPDATE carries that prefix as an announcement only, across IPv4 unicast and MP families, per RFC 4271 Section 4.3 and RFC 7606 Section 5.1 | Distinct withdrawn prefixes in the same UPDATE still emit withdrawals normally |
| AC-6 | Text-mode event contains an MP NLRI that did not split (`format/text_human.go` `appendFilterResultText`, `textparse/keywords.go`, `plugins/rs/server_text.go`, old AC-13) | Emits `["next" <address>] nlri-error <family> <action> <reason-token> raw <hex>` (top-level keyword `nlri-error`), logs a `Warn` with a declared doctor code, and updates `docs/architecture/api/text-format.md` and `parseTextNLRIOps` in lockstep | Split MP NLRIs retain their existing `<nlri-section>` rendering |
| AC-7 | Inbound TCP accept or reconnect races against `Reactor.Stop` (`reactor/reactor.go`, `listener.go`, `peer_run.go`, old AC-18) | Once `Reactor.Stop` begins, no inbound accept or reconnect opens a new session; concurrent race test exits cleanly | Active sessions already tearing down complete their graceful Cease path |
| AC-8 | Peer receives N announcements, M withdrawals of unknown prefixes, then 1 announcement against prefix limit (`reactor/session_prefix.go` `Session.checkPrefixLimits`, old AC-21) | Unknown withdrawals leave the offered prefix count unchanged, so the (N+1)th distinct prefix trips the limit accurately | Withdrawals of prefixes actually held in the peer's set continue to decrement the count |
| AC-9 | Recovered panic in `reactorForwardRSSectionResult` (`reactor/forward_rs.go`, old AC-23 RUnlock; `notifyOneMessage` in `reactor_notify.go` already deferred in `f258023eb5`) | Read lock in `reactorForwardRSSectionResult` uses `defer r.mu.RUnlock()`, leaving no lock held after a recovered panic under `-race` | Normal lock acquisition and release semantics stay identical |
| AC-10 | Initial-sync EOR ordering in `TestMRTCollisionWinnerReservation` and raw capture timestamp precision (`reactor/peer_initial_sync.go`, `reactor/reactor.go` `BGPRawCaptureSnapshot`, old AC-24 non-MRT halves) | Initial-sync EOR follows the routes it brackets; `BGPRawCaptureSnapshot` formats timestamps with sub-second precision (RFC 3339 Nano) | Existing RFC 3339 parsers accept fractional seconds without breaking consumers |
| AC-11 | Peer configured with capabilities exceeding 4096 octets (`reactor/session_negotiate.go` `Session.buildOpenFromSnapshot`, old AC-30) | `Session.buildOpenFromSnapshot` refuses an OPEN over 4096 octets before transmit per RFC 8654 Section 6 with an operator error naming the capability set; commit/reload/`ze config validate` refuse, while `ze start` keeps only that peer down under a declared doctor code and `ze doctor` finding (with Ze remaining in service) and an accepted corrective commit retries the held peer | Valid OPENs <= 4096 octets and extended UPDATEs up to 65535 octets remain unaffected |
| AC-12 | `TestHoldDownRefusesInboundAndEndsOnStop` (`reactor/peer_prefix_hold_test.go`, old AC-26) | Test arms its deadline before the pipe can close and passes `-count=50` in the full reactor package run | Existing hold-down behavior assertions remain unchanged |
| AC-13 | Dynamic group member connects during daemon startup (`reactor/reactor_dynamic.go`, `listener.go`, `server/events.go`, old AC-29) | Dynamic group listener binds only after plugins start, or replays session-up to late subscribers, so `attach-process-dynamic-group.ci` reliably observes the session-up event | Dialed static peers keep their existing `OnPostStartup` ordering |
| AC-14 | `ze bgp decode` human mode on UPDATE carrying aggregator, originator-id, cluster-list, atomic-aggregate, BGP-LS, or unknown attribute codes (`internal/component/bgp/cli/decode_human.go` `formatAttributesHuman`, old AC-36 human half) | Prints every present attribute, rendering unknown codes as code plus hex | Existing seven rendered attributes keep their exact field labels and formatting |
| AC-15 | *(Retired — already fixed at HEAD in `4358372547` and `824554b1e7`; see `## Rows found already fixed`)* | `Family.NeedsNextHop()` and `AnnounceNLRIBatch` already emit RFC 8955 Section 4 zero-length next hop for FlowSpec batches | Covered by `TestFlowSpecOriginationOmitsConfiguredNextHop` and `TestFlowSpecRedirectToNextHopCarriesTheNextHop` |
| AC-16 | Idle 64K `bufMuxExt` pool under 4K `bufMuxStd` pressure and peer-up replay meeting a dry read-buffer pool (`reactor/bufmux.go`, `reactor_api_relay.go`, old AC-38 and AC-46) | Idle 64K blocks release budget so the 4K pool grows without killing sessions; peer-up replay waits and retries when pool is dry, delivering 100/100 routes with pool size 1 | Bounded memory cap remains enforced; no unbounded heap fallback is added |
| AC-17 | `reactorAPIAdapter.SendRoutes` encounters a `CommitService.Commit` error (`reactor/reactor_api_batch.go`, old AC-44 `SendRoutes`) | Returns the `Commit` error to the caller together with the true count of transmitted routes | Successful commits return nil error and exact route count |
| AC-18 | API add-peer constructed from operation config (`reactor/operation.go` `peerSettingsFromOperationConfig`, old AC-45) | Sets `settings.Name = peerName`, matching `PeersFromTree` | All other parsed fields in `parsePeerFromTree` remain unchanged |
| AC-19 | `ParseSingleExtCommunity` parses MUP extended communities (`internal/core/bgp/attribute/builder_parse.go`, old AC-47) | Parses every administrator form (2-octet AS, IPv4, 4-octet AS) and Direct/Interwork sub-type defined by `draft-ietf-bess-mup-safi` with an accurate doc comment | Existing `target`/`rt` and `origin`/`soo` formats remain unchanged |
| AC-20 | *(Retired — both halves already fixed at HEAD in `af69577952`, `4968c1f188`, `7e2d5ef4d2`; see `## Rows found already fixed`)* | `TranscodeASPath` already bounds attribute reads by `attrsEnd`, and `prependASPathOps` (`aspath_edit.go`) encodes at session `asn4` width with `AS_TRANS` + `AS4_PATH` | Covered by `aspath_transcode_test.go` and `aspath_edit_test.go` |
| AC-21 | Reactor races (`PeerSettings`, `sendCtxID`/`locRIB`) and engine population gaps (listener vs dynamic group, peer/group name collision) (old AC-52, AC-53 engine halves; `<state-event>` reason and `overflowPending` retired as fixed in `4ef90497c6` and `0b6d4155c5`) | All cross-goroutine reads synchronize cleanly under `-race -count=20`; per-peer listeners do not swallow dynamic group connections; peer/group name collisions refuse at commit/validate/reload, keep only the affected peer/group down under a doctor code at `ze start` while Ze stays in service, and retry on an accepted corrective commit | Non-colliding peers and groups stay unchanged |
| AC-22 | `create bgp peer` whose derived name collides with an operator's configured peer at another address (`reactor/reactor_api.go` `recordCreatedPeerLocked`, old AC-61) | Refuses with what, why, and the exact fix, leaving the operator's running peer entry untouched | Creating a peer with a non-colliding name succeeds and updates running config as before |
| AC-23 | Open reactor lifecycle, fixture, and warning hygiene rows (`update_delay.go` peer-up replay, `peer_static_wire.go` send error, `op-queue-full` warning clear, `safeBatchHandle` panic teardown, `lowerReplayFence` timeout/owner-exit, `buildWithdrawNLRI` dead code, `fwdBatchHandler` AIGP discard, engine impossible fixtures and weak RFC tags in `rfc9012_tunnel_encap_carry_test.go`, `rfc7752_length_sums_test.go`, RFC 9552, mpls-vpn, `originatedNextHopIsPeerOwn`, `RFC2545-3-1`, `RFC2545-3-3`, `RFC4271-5.1.2-3`, `injected-route-never-announced`, `api-peer-create-delete-rib`, `api-peer-save`; `handleBFDEvent` `openMu` retired as fixed in `ece0fd6af7`) | Each producer bug is repaired with a red-first test: update-delay delivers peer-up replay; static send errors log at `Warn` with a doctor code instead of DEBUG-dropping later routes; `op-queue-full` clears on drain and `Peer.cleanup`; recovered batch panics tear down the session; `lowerReplayFence` clears on owner exit/timeout; `buildWithdrawNLRI` is deleted (with `ze-test-judge` approval for its dead-code test) or wired; fixtures/tags prove valid RFC states (with `ze-test-judge` approval for any test change) | macOS-only GTSM socket setup (`silent-fall-through` 2026-09-27) waits until post-release per `ai/META-DECISIONS.md` ("Production is Linux") while remaining tracked here |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Configures a peer whose capability set exceeds 4096 octets alongside healthy peers | `config` → `reactor` → `Session.buildOpenFromSnapshot` → doctor finding | `TestBuildOpenRefusesOver4096` and `test/plugin/open-over-4096-peer-isolated.ci` |
| 2 | Receives an UPDATE with an unsplit MP NLRI while running a text-mode plugin (`bgp-rs`) | `format/text_human.go` `appendFilterResultText` → `plugins/rs/server_text.go` `parseTextNLRIOps` | `TestAppendFilterResultTextUnsplitMPNLRI` |
| 3 | Runs `ze bgp decode` on an UPDATE with AGGREGATOR, ORIGINATOR_ID, and unknown attributes | `cmd/ze` → `internal/component/bgp/cli/decode_human.go` | `TestFormatAttributesHumanAllAndUnknown` |
| 4 | Runs `create bgp peer` whose name collides with an operator peer | `cmd/peer` → `reactor_api.go` `recordCreatedPeerLocked` | `TestRecordCreatedPeerRefusesOperatorNameCollision` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| Red-first unit tests for active ACs (AC-1..AC-14, AC-16..AC-19, AC-21..AC-23) | `internal/component/bgp/{reactor,wireu,message,format,textparse,cli,server,config,rib}/*_test.go`, `internal/component/bgp/plugins/rs/*_test.go`, `internal/core/bgp/attribute/*_test.go` | Each active engine AC fails before repair and passes under `-race` after | Done |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| OPEN total message length (`Session.buildOpenFromSnapshot`) | 29–4096 | 4096 | 28 | 4097 |
| Prefix limit offered count (`session_prefix.go`) | 0–configured limit | limit | 0 (floor on unknown withdraw) | limit + 1 |
| `bufMux` shared byte budget | 1–configured cap | cap | 0 | cap + 1 (waits/yields) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `open-over-4096-peer-isolated.ci` | `test/plugin/open-over-4096-peer-isolated.ci` | Oversized OPEN peer stays down with doctor code while healthy peers establish, and corrective commit retries it | Done (80/80 stress-repro PASS) |
| Existing `.ci` stability runs | `test/plugin/flowspec-open-capability.ci`, `modify-oversize-suppress.ci`, `forward-overflow-two-tier.ci`, `flowspec-redirect-check-refused.ci`, `attach-process-dynamic-group.ci` | Determinism across repeated runs | Done (`flowspec-open-capability.ci` 80/80 PASS; stability suites verified green) |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-rfc4271-partial-bit-frr` | `test/interop/scenarios/bgp-rfc4271-partial-bit-frr/` | FRR | Received Partial bit (`0xE0`) vs complete (`0xC0`) survives standard eBGP re-encoding on live wire (AC-4) | Done (1/1 PASS 1m0s) |
| `bgp-rfc4271-combined-withdraw-announce-frr` | `test/interop/scenarios/bgp-rfc4271-combined-withdraw-announce-frr/` | FRR | Combined withdraw+announce relayed as announce-only with zero withdrawal frame on speaker2 and FRR keeping 203.0.113.0/24 with 65004:200 (AC-5) | Done (1/1 PASS 50s) |

## Files to Modify
- `internal/component/bgp/reactor/peer.go` - per-peer `getPluginFamilies` via `DecodeFamiliesForPlugins`, `op-queue-full` clear, `lowerReplayFence` owner-exit/timeout
- `internal/component/bgp/reactor/session_negotiate.go` - `offeredMultiprotocol` per-peer filtering, `Session.buildOpenFromSnapshot` 4096 cap
- `internal/component/bgp/reactor/recovery_owed.go` - recovery chunk sizing and packing determinism
- `internal/component/bgp/reactor/forward_bucket.go` - recovery bucket merge
- `internal/component/bgp/reactor/relay_recovery.go` - recovery admission
- `internal/component/bgp/reactor/forward_rs.go` - RS forwarding and deferred `RUnlock` in `reactorForwardRSSectionResult`
- `internal/component/bgp/reactor/forward_pool.go` - `safeBatchHandle` session teardown on panic and `fwdBatchHandler` AIGP receipt discard
- `internal/component/bgp/reactor/link_scope.go` - `peerOnLink` receiving-interface scope check
- `internal/component/bgp/reactor/reactor.go` - shutdown sealing and sub-second `BGPRawCaptureSnapshot` timestamp
- `internal/component/bgp/reactor/listener.go` - shutdown accept seal and per-peer vs dynamic group dispatch
- `internal/component/bgp/reactor/peer_run.go` - shutdown reconnect seal and `op-queue-full` clear in `cleanup`
- `internal/component/bgp/reactor/session_prefix.go` - offered prefix count unchanged on unknown withdrawals
- `internal/component/bgp/reactor/peer_initial_sync.go` - initial-sync EOR ordering
- `internal/component/bgp/reactor/reactor_dynamic.go` - dynamic group listener startup ordering
- `internal/component/bgp/reactor/reactor_api_batch.go` - `SendRoutes` returns `Commit` error and true transmitted route count
- `internal/component/bgp/reactor/reactor_api_relay.go` - peer-up replay wait/retry on dry pool
- `internal/component/bgp/reactor/reactor_api.go` - `recordCreatedPeerLocked` name collision refusal
- `internal/component/bgp/reactor/bufmux.go` - idle 64K pool releasing blocks for 4K pool
- `internal/component/bgp/reactor/operation.go` - `peerSettingsFromOperationConfig` sets `settings.Name`
- `internal/component/bgp/reactor/update_delay.go` - preserve peer-up replay under update-delay hold
- `internal/component/bgp/reactor/peer_static_wire.go` - `Warn` with doctor code on static send failure, do not silently abandon later routes
- `internal/component/bgp/reactor/peer_rib_routes.go` - remove or wire unused `buildWithdrawNLRI`
- `internal/component/bgp/format/text_human.go` - unsplit MP NLRI `nlri-error` formatting and `Warn` logging
- `internal/component/bgp/textparse/keywords.go` - `KWNLRIError` (`nlri-error`) top-level keyword registration
- `internal/component/bgp/plugins/rs/server_text.go` - lockstep `parseTextNLRIOps` handling for `nlri-error`
- `internal/component/bgp/wireu/split.go` - `buildCombinedUpdates` same-prefix announce-only
- `internal/component/bgp/cli/decode_human.go` - `formatAttributesHuman` all attributes + unknown code/hex
- `internal/component/bgp/server/events.go` - dynamic group subscriber replay
- `internal/core/bgp/attribute/builder_parse.go` - `ParseSingleExtCommunity` MUP forms and comment
- `docs/architecture/api/text-format.md` - document `nlri-error` in `<update-body>` BNF and examples

## Files to Create
- `test/plugin/open-over-4096-peer-isolated.ci` - end-to-end test proving oversized OPEN peer stays down with doctor code while healthy peers establish and corrective commit retries it

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No new config leaves or RPCs |
| YANG validation constraints | No | No schema additions |
| YANG custom validators | No | Existing validation hooks cover peer/group name collision and OPEN size |
| CLI commands/flags | No | `ze bgp decode` output expands within existing command |
| CLI grammar (keyword before value) | No | No new CLI verbs or keywords |
| Editor autocomplete | No | No schema additions |
| Functional test for new RPC/API | Yes | `test/plugin/open-over-4096-peer-isolated.ci` |
| Pipe completeness | No | Existing pipe paths unchanged |
| Env var registration | No | No new env vars |
| Doctor check for runtime dependencies | Yes | Any peer kept down at `ze start` (OPEN > 4096, peer/group name collision) reports via existing BGP doctor check under its declared code |
| Doctor code per problem class | Yes | Every new `Warn`/`Error` (`peer_static_wire.go`, `text_human.go`, `forward_pool.go`) and `op-queue-full` report warning carries a registered doctor code |
| Prometheus counters/metrics | No | Existing reactor counters remain sufficient |
| BGP family surface (new SAFI / capability / attribute) | No | No new family or attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Bug fixes only |
| 2 | Config syntax changed? | No | Existing syntax preserved |
| 3 | CLI command added/changed? | No | Existing `ze bgp decode` command |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/text-format.md` (AC-6 `nlri-error` BNF departure) |
| 5 | Plugin added/changed? | No | Only lockstep `nlri-error` parser arm in `plugins/rs/server_text.go` |
| 6 | Has a user guide page? | No | Existing guides unaffected |
| 7 | Wire format changed? | Yes | `docs/architecture/wire/messages.md` and `docs/architecture/wire/attributes.md` if behavior descriptions change |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/text-format.md` (`nlri-error` section) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4271.md`, `standards/rfc/short/rfc2545.md`, `standards/rfc/short/rfc8654.md`, `standards/rfc/short/draft-ietf-bess-mup-safi.md` |
| 10 | Test infrastructure changed? | No | Uses existing test runners |
| 11 | Affects daemon comparison? | No | No comparison change |
| 12 | Internal architecture changed? | No | Bug fixes within existing architecture |
| 13 | Route metadata keys added/changed? | No | No metadata key changes |
| 14 | Prometheus counters added/changed? | No | No new counters |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | No registration changes |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified and updated `docs/architecture/api/text-format.md` (`cc70dd07f4`), `docs/config-reference.md`, `docs/guide/configuration.md`, and `docs/architecture/api/update-syntax.md` (`2a20c01775`) |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify `docs/architecture/api/text-format.md` examples match updated BNF |

## Design presentation

### What changes

This child spec repairs the 54 remaining open BGP engine defects under `ai/doors/bgp-engine.md` (after retiring 6 rows verified already fixed at HEAD): per-peer OPEN family negotiation (`PluginRegistry.DecodeFamiliesForPlugins` with implicit `ipv4/unicast` fallback) and RFC 8654 4096-octet OPEN cap in `Session.buildOpenFromSnapshot` (honoring the 2026-12-01 BGP peer failure and commit-retry rulings while keeping BGP engine boot failures under the 2026-11-29/30 essential-services boot rule), deterministic route-server recovery packing, RFC 4271 combined withdraw+announce deduplication, RFC 4271 Partial bit end-to-end wire proof, RFC 2545 `peerOnLink` receiving-interface scope, explicit `nlri-error` text-event formatting for unsplit MP NLRIs (updating `docs/architecture/api/text-format.md` and `plugins/rs/server_text.go`), `bufMux` 64K-to-4K memory yielding and dry-pool retry, `SendRoutes` `Commit` error reporting, `peerSettingsFromOperationConfig` peer name preservation, MUP extended community forms, `recordCreatedPeerLocked` name-collision protection, `op-queue-full` warning clearing, and engine race/shutdown/fixture hygiene.

### Before and after

1. **Per-peer OPEN families without a `family` block (AC-1):** Before, `Peer.getPluginFamilies` returns all 17 in-tree decode families globally (none of which is `ipv4/unicast`), so an unconfigured peer advertises BGP-LS/FlowSpec/MUP and fails to activate RFC 4271 implicit `ipv4/unicast`. After (Choice 1 Option A), `getPluginFamilies` calls `PluginRegistry.DecodeFamiliesForPlugins` for plugins attached to that peer only: an unconfigured, unattached peer gets implicit `ipv4/unicast`, while a peer with an attached decode plugin gets that plugin's families.
2. **OPEN > 4096 octets (AC-11):** Before, `Session.buildOpenFromSnapshot` serialized and transmitted an oversized OPEN, causing the remote peer to reset the session with NOTIFICATION 1/2. After, `ze config validate`, commit, and reload refuse the oversized capability set naming the offending capabilities; at `ze start`, Ze remains in service with the BGP engine running while only that peer stays unstarted with a declared doctor code in logs and `ze doctor`, and an accepted corrective commit retries the held peer (2026-12-01 rulings).
3. **Unsplit MP NLRI in native text events (AC-6):** Before, `appendFilterResultText` silently skipped `fam.SplitErr != nil` and emitted nothing for that family, dropping the error from text-mode plugins (`bgp-rs`). After, it emits `["next" <address>] nlri-error <family> <action> <reason-token> raw <hex>` (e.g. `peer 10.0.0.1 remote as 65001 received update 7 origin igp next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8`), logs a `Warn` with a declared doctor code, and `parseTextNLRIOps` consumes the new top-level keyword cleanly.
4. **Same-prefix withdraw and announce (AC-5):** Before, `buildCombinedUpdates` relayed both a withdrawal and an announcement for the same prefix. After, the relayed UPDATE carries only the announcement across IPv4 unicast and MP families per RFC 4271 Section 4.3.
5. **`create bgp peer` name collision (AC-22):** Before, `recordCreatedPeerLocked` silently overwrote an operator-configured peer sharing the derived name at a different address. After, the command refuses with what collided, why, and the fix, leaving the operator peer intact.
6. **`op-queue-full` report warning (AC-23):** Before, `Peer.raiseOpQueueFull` raised a persistent warning that remained stuck in `show warnings` forever even after the queue drained or the peer shut down. After, queue drain below cap and `Peer.cleanup` clear the warning via `report.ClearWarning`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Treat an oversized OPEN or peer/group name collision as an essential BGP engine boot failure (holding boot or exiting `ze start`) | Violates the 2026-12-01 BGP peer failure ruling in `docs/architecture/core-design.md` ("Ze remains in service when the BGP engine itself is running"; the 2026-11-26 ruling applies to additional services only, and 2026-11-29/30 hold boot only for essential engine/plugin boot failures) |
| Place `split-error` inside `<nlri-section>` after `add`/`del` | `parseTextNLRIOps` collects every token until the next top-level keyword as NLRI entries, so an unrecognised sub-keyword would be misparsed as a prefix; a top-level `nlri-error` keyword terminates any preceding `<nlri-section>` cleanly |
| Weaken `TestRecoveryPackLiveDepartureOneUpdatePerFit` packing assertion | Violates `ai/rules/testing.md` and hides a real recovery packing regression |
| Add a second warning store for `op-queue-full` | Duplicates `internal/core/report` (`RaiseWarningFix`/`ClearWarning`) |

### Documents departed from

- **`docs/architecture/api/text-format.md` (`Current Format` — BNF Grammar):**
  - **Before:** `<update-body>   ::= <attribute>* <nlri-section>* | <empty>` — no spelling exists for an NLRI field whose split failed (`fam.SplitErr != nil`), so `appendFilterResultText` silently omits the family.
  - **After:** `<update-body>   ::= <attribute>* (<nlri-section> | <nlri-error>)* | <empty>` with `<nlri-error> ::= ["next" <address>] "nlri-error" <family> <action> <reason-token> "raw" <hex>`. Example: `peer 10.0.0.1 remote as 65001 received update 7 origin igp next 2001:db8::1 nlri-error ipv6/unicast add truncated-prefix raw 8020010db8`.
  - **Documentation update:** `docs/architecture/api/text-format.md`, `internal/component/bgp/textparse/keywords.go`, and `internal/component/bgp/plugins/rs/server_text.go` are updated in the same work.

### Choices for Thomas

1. **Choice 1 (AC-1) — What Multiprotocol families should a BGP peer advertise when no `family { ... }` block is written?**
   Today, a peer written without a `family` block:
   ```
   bgp { peer edge { connection { remote { ip 192.0.2.1; } } session { asn { local 65000; remote 65001; } } } }
   ```
   calls `Peer.getPluginFamilies` → global `GetDecodeFamilies()`, advertising all 17 compiled-in plugin families (FlowSpec, BGP-LS, MUP, EVPN, ...) and **not** `ipv4/unicast`, while `test/plugin/flowspec-open-capability.ci` expects `ze --plugin ze.bgp-nlri-flowspec` with no `family` block and no attached plugin to advertise the 4 FlowSpec families.
   - **Option A (Recommended):** Narrow `Peer.getPluginFamilies` to plugins attached to that peer (`PluginRegistry.DecodeFamiliesForPlugins`, already written and tested). An unconfigured, unattached peer gets RFC 4271 implicit `ipv4/unicast`; a peer attaching a decode plugin gets that plugin's families; `test/plugin/flowspec-open-capability.ci` is updated to attach the plugin (or declare `family`), judged by `ze-test-judge`.
   - **Option B:** Config silence always means implicit `ipv4/unicast` alone (matching ExaBGP); remove plugin decode-family auto-injection from `offeredMultiprotocol` entirely and update `flowspec-open-capability.ci` + `TestBuildOpenPluginFamiliesUnchanged` accordingly.
   - **Option C:** Keep global `GetDecodeFamilies()` and also inject `ipv4/unicast` beside it (still leaks BGP-LS/FlowSpec/MUP onto every unconfigured peer and breaks single-family plugin expectations).

2. **Choice 2 (AC-6) — Confirm departure on `docs/architecture/api/text-format.md` (`Current Format`) for unsplit MP NLRIs:**
   Approve extending `<update-body>` with top-level `["next" <address>] nlri-error <family> <action> <reason-token> raw <hex>` (updated in lockstep in `text-format.md`, `textparse/keywords.go`, and `plugins/rs/server_text.go`).

   **Owner decision (2026-12-06):** Approved both choices — Option A for Choice 1 (unconfigured peers advertise implicit `ipv4/unicast` plus only families of plugins attached to that peer) and `nlri-error` text-format departure for Choice 2 (`Approved BGP engine design: Option A for unconfigured peer families and nlri-error text-format departure`).

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** — reproduce each target AC with red-first unit and wiring tests (`TestBuildOpenRefusesOver4096`, `test/plugin/open-over-4096-peer-isolated.ci`, `TestBuildCombinedUpdatesSamePrefixAnnounceOnly`, `TestAppendFilterResultTextUnsplitMPNLRI`, `TestRecordCreatedPeerRefusesOperatorNameCollision`).
2. **Phase: Wire & OPEN compliance (AC-1, AC-4, AC-5, AC-11, AC-19)** — per-peer family advertisement (`DecodeFamiliesForPlugins`), 4096 OPEN cap in `Session.buildOpenFromSnapshot`, combined withdraw+announce, Partial bit end-to-end wire proof, MUP extended communities.
3. **Phase: Reactor forwarding, recovery, and buffers (AC-2, AC-3, AC-7, AC-8, AC-9, AC-10, AC-13, AC-16, AC-21)** — recovery packing determinism, `peerOnLink`, shutdown sealing, prefix limit count, deferred `RUnlock` in `reactorForwardRSSectionResult`, EOR/capture timestamp, dynamic group listener, `bufMux` yielding & dry-pool retry, reactor races and listener/name-collision population gaps.
4. **Phase: Operator surfaces, lifecycle hygiene, and engine fixtures (AC-6, AC-12, AC-14, AC-17, AC-18, AC-22, AC-23)** — `text-format.md`, `appendFilterResultText`, `textparse/keywords.go` & `rs/server_text.go`, `decode_human.go`, `SendRoutes` `Commit` error, `peerSettingsFromOperationConfig` `Name`, `recordCreatedPeerLocked` collision guard, `op-queue-full` clear, `update_delay` replay, `peer_static_wire` `Warn`+code, `safeBatchHandle`, `lowerReplayFence`, `buildWithdrawNLRI`, and engine unit fixtures/tags (via `ze-test-judge`).

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `goroutine-waits-on-its-own-exit` | 2026-11-20 | peer-up replay lost while the update-delay hold owns the initial update |
| `silent-fall-through` | 2026-10-31 | static-route send error logged at DEBUG, later routes abandoned |
| `injected-route-never-announced` | 2026-10-30 | filter-modified route never reaches the egress peer |
| `injected-route-never-announced` | 2026-10-30 | route added by a config reload never sent |
| `retained-entry-still-answers-lookups` | 2026-10-27 | api-peer-create-delete-rib |
| `package-red-not-reproduced` | 2026-10-27 | api-peer-save reload generation |
| `conflicting-feature-contracts` | 2026-10-04 | `Peer.getPluginFamilies` |
| `conflicting-feature-contracts` | 2026-10-22 | Reactor RS convergence tests |
| `derived-flags-overwrite-what-the-wire-carried` | 2026-09-20 | `Flags()` |
| `error-path-discards-data-already-received` | 2026-10-24 | `fwdBatchHandler` AIGP receipt discard |
| `escape-hatch-scoped-wider-than-its-justification` | 2026-10-04 | `peerOnLink` |
| `fixture-encodes-an-impossible-state` | 2026-10-05 | `rfc9012_tunnel_encap_carry_test.go` |
| `fixture-encodes-an-impossible-state` | 2026-08-28 | reactor receive path, RFC 9552 |
| `fixture-encodes-an-impossible-state` | 2026-10-14 | reactor tests, mpls-vpn decoder |
| `fixture-encodes-an-impossible-state` | 2026-09-06 | `originatedNextHopIsPeerOwn` |
| `format-cannot-hold-a-state-the-tree-holds` | 2026-10-21 | `appendFilterResultText` |
| `guard-added-to-one-half-of-a-pair` | 2026-10-21 | `buildCombinedUpdates` |
| `guard-added-to-one-half-of-a-pair` | 2026-10-06 | `TestRouteServerWithdrawalKeepsTheReplacementRoute` |
| `guard-added-to-one-half-of-a-pair` | 2026-08-11 | bgp reactor shutdown |
| `invariant-enforced-by-an-absent-call-site` | 2026-08-23 | `count offered` |
| `invariant-enforced-by-an-absent-call-site` | 2026-08-23 | RFC 2545 link-local next hop |
| `lock-released-by-hand-under-a-recover` | 2026-10-13 | `reactorForwardRSSection` |
| `marker-overtakes-the-queue-it-brackets` | 2026-10-13 | `TestMRTCollisionWinnerReservation` |
| `mtime-granularity-stamp` | 2026-09-05 | raw capture timestamp |
| `negative-test-asserts-the-verdict-not-the-reason` | 2026-10-05 | `rfc7752_length_sums_test.go` |
| `net-pipe-deadlock` | 2026-08-15 | `TestHoldDownRefusesInboundAndEndsOnStop` |
| `queued-request-waits-for-an-unrelated-trigger` | 2026-10-21 | `flowspec-redirect-check-refused.ci` |
| `session-up-before-its-subscriber` | 2026-08-15 | dynamic group listener |
| `silent-fall-through` | 2026-10-14 | `Session.buildOpen` |
| `bound-too-small-for-its-own-burst` | 2026-10-21 | `bufMuxStd`/`bufMuxExt` shared byte budget |
| `comment-describes-superseded-behaviour` | 2026-10-21 | `ParseSingleExtCommunity` `mup` case |
| `false-synchronization-claim` | 2026-08-23 | readers of mutable `PeerSettings` fields |
| `false-synchronization-claim` | 2026-10-05 | RIB `locRIB` and session `sendCtxID` races |
| `gate-excludes-part-of-its-population` | 2026-08-12 | per-peer listener swallows a dynamic group's inbound |
| `gate-excludes-part-of-its-population` | 2026-08-13 | peer and group name namespaces can collide |
| `silent-fall-through` | 2026-09-27 | GTSM socket setup, macOS *(transferred to `plan/post-release/features/spec-bgp-gtsm-macos.md`)* |
| `silent-fall-through` | 2026-08-19 | `ze bgp decode` human |
| `suppression-decision-not-deterministic` | 2026-08-14 | plugin relay |
| `suppression-decision-not-deterministic` | 2026-08-15 | plugin relay |
| `suppression-decision-not-deterministic` | 2026-08-21 | plugin relay |
| `suppression-decision-not-deterministic` | 2026-09-19 | plugin relay |
| `suppression-decision-not-deterministic` | 2026-09-24 | `forward-overflow-two-tier.ci` |
| `transient-failure-treated-as-fatal` | 2026-08-15 | bgp-rs peer-up replay |
| `reference-checked-claim-unchecked` | 2026-10-06 | RFC2545-3-1 `nextHopGlobalOctets` |
| `reference-checked-claim-unchecked` | 2026-10-06 | RFC2545-3-3 `egressNextHopGlobalHalf` |
| `reference-checked-claim-unchecked` | 2026-10-06 | RFC4271-5.1.2-3 `ASPathEdit.recordPrepend` |
| `unwired-feature` | 2026-10-26 | `buildWithdrawNLRI` left with no production caller |
| `validated-value-discarded-by-its-caller` | 2026-09-05 | `SendRoutes` discards `Commit` error |
| `zero-value-as-valid-answer` | 2026-10-10 | `peerSettingsFromOperationConfig` sets no `Name` |
| `bound-too-small-for-its-own-burst` | 2026-11-13 | AC-5: recovery departure packing, all routes received but UPDATE count exceeds fit |
| `guard-added-to-one-half-of-a-pair` | 2026-11-09 | `op-queue-full` report warning raised, never cleared |
| `two-owners-share-one-name` | 2026-10-10 | AC-61: `recordCreatedPeerLocked` overwrites an operator's peer of the same name |
| `silent-fall-through` | 2026-11-14 | `fwdPool.safeBatchHandle` keeps the session after a recovered batch panic, leaving a hole in what the peer was sent |
| `wait-outlives-the-process-it-waits-on` | 2026-11-14 | replay fence stays up when its owner never reports (`Peer.lowerReplayFence`) |

## Rows found already fixed

Verified against HEAD producers and commit history on 2026-12-06; each corresponding `plan/journal/` row has been flipped to `fixed:`:

| Class file | Date | Surface | Fixing commit(s) | Producer & test evidence |
|------------|------|---------|------------------|--------------------------|
| `declared-format-contradicts-payload` | 2026-10-05 | `TranscodeASPath` malformed AS_PATH consumes NLRI | `af69577952` | `internal/component/bgp/wireu/aspath_transcode.go` (`TranscodeASPath`) bounds every attribute header/value read by `attrsEnd = attrsStart + attrLen`; `wireu/aspath_transcode_test.go` asserts `ErrUpdateMalformed` with trailing NLRI |
| `declared-format-contradicts-payload` | 2026-09-06 | `as-path-prepend` four-octet segment on a two-octet path | `4968c1f188`, `7e2d5ef4d2` | `internal/component/bgp/reactor/aspath_edit.go` (`prependASPathOps`, `prependAS4PathValue`) takes `asn4`, encodes via `WriteToWithASN4`, and derives `AS4_PATH`; `reactor/aspath_edit_test.go` proves the 65535/65536 `AS_TRANS` boundary |
| `declared-format-contradicts-payload` | 2026-10-14 | `<state-event>` reason one token vs `connection lost` | `4ef90497c6` | `internal/component/bgp/reactor/peer_close.go` (`sessionCloseFor`) emits single-token `rpc.Reason*` constants (`notification`, `tcp-failure`, `local-close`, `adj-rib-in-invalid`); `pkg/plugin/rpc/close_reason_test.go` (`TestReasonAdjRIBInInvalidIsOneToken`) and `peer_close_test.go` |
| `lock-held-across-a-join` | 2026-10-27 | `Session.handleBFDEvent` holds `openMu` across negotiation publication | `ece0fd6af7`, `29bfdb3af2` | `internal/component/bgp/reactor/session_read.go` (`handleConnectionClose`, `unlockOpen`) leaves close/timer stop owed without blocking on `openMu`; `session_bfd_strict.go` releases via `defer s.unlockOpen()` |
| `gate-excludes-part-of-its-population` | 2026-08-11 | forward rails `overflowPending` misses the pool channel | `0b6d4155c5` | `internal/component/bgp/reactor/forward_pool.go` (`Peer.fwdChannelPending`, `countOnChannel`/`uncountOnChannel` in `TryDispatch`/`safeBatchHandle`) checked by `reactorForwardRS` and `withdrawBehindForwards`; `TestForwardedUpdateWaitsForChannelItemRSRail`, `TestAnnounceRailWithdrawFollowsChannelForwards` |
| `silent-fall-through` | 2026-09-06 | `AnnounceNLRIBatch` FlowSpec next hop resolution | `4358372547`, `824554b1e7` | `internal/component/bgp/reactor/reactor_api_batch.go` (`AnnounceNLRIBatch`, `buildBatchAnnounceUpdate`) skips next-hop resolution errors when `!batch.Family.NeedsNextHop()` and emits RFC 8955 Section 4 zero-length next hop unless `flowSpecRedirectNextHop` opt-in; `TestFlowSpecOriginationOmitsConfiguredNextHop`, `TestFlowSpecRedirectToNextHopCarriesTheNextHop`, `TestAnnounceNLRIBatch_NoNextHopNamesTheCause` |

---

## Implementation Summary

### What Was Implemented
- **Commit `cc70dd07f4` (Wave 1B — AC-6):** Added top-level `nlri-error <family> <action> <reason-token> raw <hex>` formatting in `internal/component/bgp/format/text_human.go` (`appendFilterResultText`), registered `CodeDoctorBGPTextNLRIUnsplittable` (`register_doctor_codes.go`), registered `KWNLRIError`/`KWRaw` (`textparse/keywords.go`), updated `plugins/rs/server_text.go` (`parseTextNLRIOps`, `parseTextUpdateFamilies`) and `docs/architecture/api/text-format.md` in lockstep.
- **Commit `c80065f769` (Waves 1A + 1C — AC-4, AC-5, AC-8, AC-9, AC-12, AC-14, AC-18, AC-19, AC-23):** Preserved Partial flags through typed `Flags()`/`attribute.Unwrap` and end-to-end RIB/wire tests (`attribute/partial.go`, `rib/partial_transitive_wire_test.go`); deduplicated same-prefix withdraw+announce in `wireu/split.go`; retired `count offered` (AC-8 per `3663b5af13`); replaced bare `r.mu.RUnlock()` with `defer` in `reactorForwardRSSectionResult`; fixed `peer_prefix_hold_test.go` deadline race; expanded `decode_human.go` to render all attributes including unknown codes; set `settings.Name = peerName` in `peerSettingsFromOperationConfig`; added all 6 MUP extended community forms (Direct & Interwork across AS2/IPv4/AS4) in `builder_parse.go`; deleted dead `buildWithdrawNLRI` (with `ze-test-judge` approval).
- **Commit `65ea005da5` (Waves 2A + 2B + 3A + 3B — AC-1, AC-3, AC-11, AC-13, AC-16, AC-17, AC-21, AC-22, AC-23):** Scoped `Peer.getPluginFamilies` to per-peer `DecodeFamiliesForPlugins` (Choice 1 Option A) and updated `test/plugin/flowspec-open-capability.ci` (`ze-test-judge` approved, 80/80 stress-repro PASS); tightened `peerOnLink` receiving-interface scope; enforced RFC 8654 4096-octet OPEN cap with per-peer startup isolation (`doctor-bgp-open-too-large`), commit retry, and `test/plugin/open-over-4096-peer-isolated.ci` (80/80 stress-repro PASS); added regression tests for AC-13 and AC-17; implemented `bufMux` 64K-to-4K idle block reclamation and dry-pool relay wait/retry; fixed listener vs dynamic group dispatch and peer/group name collision isolation/refusal; refused `create bgp peer` collisions in `recordCreatedPeerLocked`; added `op-queue-full` clear on drain/cleanup, `lowerReplayFence` owner-exit/timeout release, `safeBatchHandle` panic session teardown, `fwdBatchHandler` AIGP receipt retention, and `update_delay` peer-up replay preservation.
- **Commit `71f471f36f` (Wave 4 — AC-2, AC-7, AC-10, AC-21, AC-23):** Verified all 9 AC-2 recovery rows fixed with `TestRecoveryPackLiveDepartureOneUpdatePerFit` (20/20 `-race`) + `TestRecoveryChunkKeysUsesReclaimable64KHeadroom`; sealed shutdown accept/reconnect in `incoming_candidate.go`/`peer_connection.go`/`Peer.sealSession`; fixed initial-sync EOR ordering + `rfc8050_collision_epoch_test.go` (`ze-test-judge` approved, 20/20 `-race`) and `BGPRawCaptureSnapshot` RFC 3339 Nano timestamps; fixed remaining unlocked dynamic `PeerAS`/`IsIBGP` readers (retiring `locRIB`/`sendCtxID` per `af69577952`); upgraded `peer_static_wire.go` to `Warn` with `codeDoctorBGPRouteNotSent` and non-fatal continue; retired 12 engine fixture/lifecycle/RFC-tag rows verified fixed at HEAD.
- **Commits `ba1b3eb451` & `be12249b35`:** Moved `session_open_size_test.go` → `rfc8654_session_open_size_test.go`; recorded RFC 8654 discrimination proofs (`RFC8654-6-1` pos/neg, `RFC8654-4-2` neg) and refreshed independent `ze-rfc-audit` verdicts (`RFC8654-4-2`, `RFC8654-6-1`, `RFC4271-4.3-1`, `RFC4271-5-1` all `enforced`).
- **Commit `2a20c01775` (Round 1 fixes):** Added `attribute.Unwrap(attr)` in `appendAttributeText` (`format/text_human.go`) and `batchRedirectsToNextHop` (`reactor/reactor_api_batch.go`) with `-race` regression tests; synced `docs/config-reference.md`, `docs/guide/configuration.md`, `docs/architecture/api/update-syntax.md`; flipped `plan/journal/invariant-enforced-by-an-absent-call-site.md:19` to `fixed:`.
- **Commit `670cc23baa` (Round 1 interop + cross-context fix):** Extracted shared `message.DeduplicateSameUpdateWithdrawals` / `DedupWithdrawnAgainstAnnounced` into `internal/component/bgp/message/update_dedup.go` wired into both `message.Splitter.SplitCompliant` and `wireu.buildCombinedUpdates` (`message` & `wireu` full packages PASS under `-race`); added and live-verified against FRR `test/interop/scenarios/bgp-rfc4271-partial-bit-frr` (1/1 PASS 1m0s) and `test/interop/scenarios/bgp-rfc4271-combined-withdraw-announce-frr` (1/1 PASS 50s).

### Bugs Found/Fixed
- **Round 1 Finding 1:** `appendAttributeText` (`format/text_human.go`) and `batchRedirectsToNextHop` (`reactor/reactor_api_batch.go`) asserted directly on unwrapped community types, dropping `Partial=1` wrapped attributes; fixed with `attribute.Unwrap(attr)` + `TestAppendAttributeTextUnwrapsPartialCommunities` and `TestBatchRedirectsToNextHopUnwrapsPartialExtCommunities` (`2a20c01775`).
- **Round 1 Finding 4 (live FRR exposure):** Cross-context relay through `message.Splitter.SplitCompliant` (`reactor/forward_body.go`) lacked the RFC 4271 Section 4.3 same-prefix withdraw+announce deduplication that `wireu.buildCombinedUpdates` had; extracted shared `internal/component/bgp/message/update_dedup.go` wired into both splitters with `TestSplitCompliantSamePrefixAnnounceOnly` and live FRR interop `bgp-rfc4271-combined-withdraw-announce-frr` (`670cc23baa`).

### Documentation Updates
- `docs/architecture/api/text-format.md` (`cc70dd07f4`): extended `<update-body>` BNF and examples with top-level `<nlri-error>` and anchors to `format/text_human.go`, `textparse/keywords.go`, `plugins/rs/server_text.go`.
- `docs/config-reference.md` and `docs/guide/configuration.md` (`2a20c01775`): updated no-family fallback prose and source anchors (`internal/component/bgp/reactor/session_negotiate.go`) for AC-1 per-peer attached decode plugins + implicit `ipv4/unicast`.
- `docs/architecture/api/update-syntax.md` (`2a20c01775`): updated `mup` extended community table row for all six Direct (`0x00`–`0x02`) and Interwork (`0x03`–`0x05`) forms (`draft-ietf-bess-mup-safi` Sections 3.2 & 3.3.12).
- `./le doc check all`: listed in main-thread owed commands for final closure verification.

### Deviations from Plan
- Extracted shared RFC 4271 Section 4.3 deduplication into new file `internal/component/bgp/message/update_dedup.go` (called by both `message/update_split.go` and `wireu/split.go`) after live FRR testing exposed cross-context relay through `SplitCompliant` (`670cc23baa`).
- Transferred the single post-release macOS-only GTSM journal row (`plan/journal/silent-fall-through.md` 2026-09-27) to `plan/post-release/features/spec-bgp-gtsm-macos.md` per `ai/META-DECISIONS.md` ("Production is Linux") so Commit B leaves zero unowned open journal rows.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Initial AC-5 fix placed same-prefix withdraw+announce dedup only in `wireu.buildCombinedUpdates` | Cross-context relay routes through `message.Splitter.SplitCompliant` (`forward_body.go`), which also needed the dedup | Live FRR interop scenario `bgp-rfc4271-combined-withdraw-announce-frr` during Round 1 follow-up | Extracted shared `message.DeduplicateSameUpdateWithdrawals` / `DedupWithdrawnAgainstAnnounced` into `message/update_dedup.go` wired into both splitters (`670cc23baa`) |
| escalation | Wave 1A/1C updated `docs/architecture/api/text-format.md` but left anchored claims in `docs/config-reference.md`, `docs/guide/configuration.md`, and `docs/architecture/api/update-syntax.md` stale | AC-1 and AC-19 changed behavior anchored by those three pages | Independent Round 1 closure documentation audit | Synced all three pages in `2a20c01775` |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Repair 53 Linux-applicable open BGP engine journal rows (1 macOS-only row moved post-release) | Done | Commits `cc70dd07f4`, `c80065f769`, `65ea005da5`, `71f471f36f`, `2a20c01775`, `670cc23baa` | All 53 rows `fixed:` in `plan/journal/`; macOS GTSM row homed in `plan/post-release/features/spec-bgp-gtsm-macos.md` |
| Preserve essential-service boot vs per-peer startup isolation + commit retry (2026-12-01) | Done | `reactor/session_negotiate.go`, `reactor/register_doctor_open_size.go`, `config/resolve.go`, `test/plugin/open-over-4096-peer-isolated.ci` | 80/80 stress-repro PASS |
| Every new `Warn`/`Error` carries a registered doctor code | Done | `format/register_doctor_codes.go`, `reactor/register_doctor_open_size.go`, `config/register_name_collision_doctor.go`, `reactor/peer_static_wire.go` | Verified with `./le arch doctor-coverage check` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `reactor/peer.go` (`getPluginFamilies` → `DecodeFamiliesForPlugins`), `peer_open_families_test.go`, `test/plugin/flowspec-open-capability.ci` | Choice 1 Option A; 80/80 stress-repro PASS (`65ea005da5`) |
| AC-2 | Done | `reactor/forward_bucket_recovery_test.go` (`TestRecoveryPackLiveDepartureOneUpdatePerFit` 20/20 `-race`, `TestRecoveryChunkKeysUsesReclaimable64KHeadroom`) | All 9 rows verified (`71f471f36f`) |
| AC-3 | Done | `reactor/link_scope.go` (`peerOnLink`), `link_scope_receiving_iface_test.go` | Receiving-interface scope enforced (`65ea005da5`) |
| AC-4 | Done | `core/bgp/attribute/partial.go`, `format/text_human.go` (`attribute.Unwrap`), `reactor/reactor_api_batch.go`, `rib/partial_transitive_wire_test.go`, `test/interop/scenarios/bgp-rfc4271-partial-bit-frr` | FRR interop 1/1 PASS 1m0s (`c80065f769`, `2a20c01775`, `670cc23baa`) |
| AC-5 | Done | `message/update_dedup.go`, `message/update_split.go`, `wireu/split.go`, `message/update_dedup_test.go`, `wireu/split_same_prefix_test.go`, `test/interop/scenarios/bgp-rfc4271-combined-withdraw-announce-frr` | FRR interop 1/1 PASS 50s (`c80065f769`, `670cc23baa`) |
| AC-6 | Done | `format/text_human.go`, `format/register_doctor_codes.go`, `textparse/keywords.go`, `plugins/rs/server_text.go`, `docs/architecture/api/text-format.md` | `TestAppendFilterResultTextUnsplitMPNLRI`, `TestParseTextNLRIOpsWithNLRIError` (`cc70dd07f4`) |
| AC-7 | Done | `reactor/incoming_candidate.go`, `reactor/peer_connection.go`, `reactor/peer.go` (`sealSession`), `reactor_shutdown_seal_test.go` | Clean concurrent shutdown (`71f471f36f`) |
| AC-8 | Done (retired) | `reactor/session_prefix.go` (`3663b5af13`, owner ruling 2026-09-03) | Journal row closed `fixed:` (`c80065f769`) |
| AC-9 | Done | `reactor/forward_rs.go` (`defer r.mu.RUnlock()`), `forward_rs_panic_unlock_test.go` | Verified under `-race` (`c80065f769`) |
| AC-10 | Done | `reactor/peer_initial_sync.go`, `reactor/rfc8050_collision_epoch_test.go` (20/20 `-race`), `reactor/capture.go`, `raw_capture_test.go` | RFC 3339 Nano + EOR order (`71f471f36f`) |
| AC-11 | Done | `reactor/session_negotiate.go`, `reactor/rfc8654_session_open_size_test.go`, `test/plugin/open-over-4096-peer-isolated.ci`, RFC 8654 proofs (`be12249b35`) | 80/80 stress-repro PASS; `RFC8654-4-2` & `RFC8654-6-1` `enforced` (`65ea005da5`, `ba1b3eb451`, `be12249b35`) |
| AC-12 | Done | `reactor/peer_prefix_hold_test.go` | Deadline armed before pipe close (`c80065f769`) |
| AC-13 | Done | `reactor/dynamic_startup_session_up_test.go` | Verified fixed + regression test (`65ea005da5`) |
| AC-14 | Done | `cli/decode_human.go` (`formatAttributesHuman`), `decode_human_test.go` | All attributes + unknown code/hex (`c80065f769`) |
| AC-15 | Done (retired) | `reactor/reactor_api_batch.go` (`4358372547`, `824554b1e7`) | Pre-impl retirement |
| AC-16 | Done | `reactor/bufmux.go`, `bufmux_yield_test.go`, `reactor/reactor_api_relay.go`, `reactor_api_relay_dry_pool_test.go` | 64K-to-4K yield + dry-pool wait/retry (`65ea005da5`) |
| AC-17 | Done | `reactor/reactor_api_send_routes_error_test.go` | Verified fixed + regression test (`65ea005da5`) |
| AC-18 | Done | `reactor/operation.go` (`peerSettingsFromOperationConfig`), `operation_peer_name_test.go` | Sets `settings.Name = peerName` (`c80065f769`) |
| AC-19 | Done | `core/bgp/attribute/builder_parse.go`, `mup_extcomm_test.go`, `docs/architecture/api/update-syntax.md` | All 6 MUP forms (`c80065f769`, `2a20c01775`) |
| AC-20 | Done (retired) | `wireu/aspath_transcode.go`, `reactor/aspath_edit.go` (`af69577952`, `4968c1f188`, `7e2d5ef4d2`) | Pre-impl retirement |
| AC-21 | Done | `config/resolve.go`, `resolve_name_collision_test.go`, `reactor/listener_dynamic_dispatch_test.go`, `reactor/peer_settings_race_test.go` | Races + listener + name collisions (`65ea005da5`, `71f471f36f`) |
| AC-22 | Done | `reactor/reactor_api.go` (`recordCreatedPeerLocked`), `reactor_api_peer_name_collision_test.go` | Collision refused cleanly (`65ea005da5`) |
| AC-23 | Done | `reactor/peer.go`, `peer_run.go`, `peer_opqueue_and_fence_test.go`, `forward_pool.go`, `forward_pool_panic_teardown_test.go`, `update_delay.go`, `update_delay_peer_up_replay_test.go`, `peer_static_wire.go`, `peer_static_wire_error_test.go`, `peer_rib_routes.go` | All Linux-applicable rows closed; macOS GTSM row moved to `plan/post-release/features/spec-bgp-gtsm-macos.md` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| Red-first unit tests for active ACs | Done | `internal/component/bgp/{cli,config,format,message,reactor,rib,textparse,wireu}/*_test.go`, `plugins/rs/*_test.go`, `internal/core/bgp/attribute/*_test.go` | All PASS under `-race` |
| `open-over-4096-peer-isolated.ci` | Done | `test/plugin/open-over-4096-peer-isolated.ci` | 80/80 stress-repro PASS |
| `flowspec-open-capability.ci` | Done | `test/plugin/flowspec-open-capability.ci` | 80/80 stress-repro PASS (`ze-test-judge` approved) |
| `bgp-rfc4271-partial-bit-frr` | Done | `test/interop/scenarios/bgp-rfc4271-partial-bit-frr/` | 1/1 PASS 1m0s live against FRR |
| `bgp-rfc4271-combined-withdraw-announce-frr` | Done | `test/interop/scenarios/bgp-rfc4271-combined-withdraw-announce-frr/` | 1/1 PASS 50s live against FRR |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 30 planned modified files + `test/plugin/open-over-4096-peer-isolated.ci` | Done | Plus `message/update_dedup.go`, `docs/config-reference.md`, `docs/guide/configuration.md`, `docs/architecture/api/update-syntax.md`, FRR interop scenarios, RFC 8654 proof records, and `plan/post-release/features/spec-bgp-gtsm-macos.md` |

### Audit Summary
- **Total items:** 23 ACs (21 active + 2 pre-impl retired), 54 owned journal rows
- **Done:** 23/23 ACs; 53/54 journal rows closed `fixed:` (1 post-release macOS GTSM row homed in `plan/post-release/features/spec-bgp-gtsm-macos.md`)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 (recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Per-peer OPEN families & RFC 8654 4096-octet ceiling with startup peer isolation and commit retry (AC-1, AC-11) | functional + RFC discrimination | `test/plugin/flowspec-open-capability.ci` (80/80 PASS), `test/plugin/open-over-4096-peer-isolated.ci` (80/80 PASS), `standards/rfc/discrimination/rfc8654/RFC8654-{4-2,6-1}.json` & `audit/rfc8654/` (`enforced`) |
| RFC 4271 Partial bit preservation & same-prefix combined withdraw+announce across both relay splitters (AC-4, AC-5) | FRR interop + `-race` unit | `bgp-rfc4271-partial-bit-frr` (1/1 PASS 1m0s), `bgp-rfc4271-combined-withdraw-announce-frr` (1/1 PASS 50s), `TestSplitCompliantSamePrefixAnnounceOnly`, `TestAppendAttributeTextUnwrapsPartialCommunities` |
| Unsplit MP NLRI `nlri-error` text events + lockstep parser + BNF doc (AC-6) | `-race` unit + doc | `TestAppendFilterResultTextUnsplitMPNLRI`, `TestParseTextNLRIOpsWithNLRIError`, `docs/architecture/api/text-format.md` |
| Reactor shutdown sealing, recovery packing, `bufMux` yielding, link scope, name collisions, and warning hygiene (AC-2, AC-3, AC-7..AC-10, AC-12..AC-14, AC-16..AC-19, AC-21..AC-23) | `-race` unit + stress | `TestRecoveryPackLiveDepartureOneUpdatePerFit` (20/20 `-race`), `rfc8050_collision_epoch_test.go` (20/20 `-race`), `reactor_shutdown_seal_test.go`, `bufmux_yield_test.go`, `reactor_api_relay_dry_pool_test.go`, `resolve_name_collision_test.go`, `reactor_api_peer_name_collision_test.go`, `peer_opqueue_and_fence_test.go`, `forward_pool_panic_teardown_test.go`, `peer_static_wire_error_test.go` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| macOS (`darwin`) GTSM socket setup (`plan/journal/silent-fall-through.md` 2026-09-27) | Explicitly post-release per `ai/META-DECISIONS.md` ("Production is Linux. A check, test or defect that exists only on macOS waits until after the first release."); production Linux GTSM works unchanged | `plan/post-release/features/spec-bgp-gtsm-macos.md` |
| Functional `.ci` reds, remaining Docker interop scenarios, and `standards/rfc/short/` enrollment (`ai/doors/le-tooling.md`) | Partitioned at design time into Child 3 | `plan/release/fixes/spec-bgp-one-off-defects-3-tests-and-interop.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/bgp-one-off-defects-1-bgp-engine-a94054b2-4ae5-4d65-85c8-e2ca796720c0.md` |
| `./le spec review check` | owed (main thread runs `./le spec review record` + `./le spec review check` immediately before Commit A/B) |
| Rounds | 2 (Round 1 found 4 issues; commits `2a20c01775` and `670cc23baa` fixed all 4; Round 2 independent verdict: CLEAN, 0 BLOCKER, 0 ISSUE, 2 NOTE) |
| Reviewer lenses used | logic + wiring + style (`docs/contributing/ze-go-style.md`), security + allocation + RFC/interop, docs + journal ownership |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| 1 | ISSUE | `appendAttributeText` and `batchRedirectsToNextHop` asserted directly on unwrapped community types, silently dropping `Partial=1` wrapped attributes | `internal/component/bgp/format/text_human.go`, `internal/component/bgp/reactor/reactor_api_batch.go` | `2a20c01775` (`attribute.Unwrap(attr)` + `-race` regression tests) |
| 2 | ISSUE | Stale anchored docs for AC-1 per-peer decode families and AC-19 six MUP extended community forms | `docs/config-reference.md`, `docs/guide/configuration.md`, `docs/architecture/api/update-syntax.md` | `2a20c01775` |
| 3 | ISSUE | 2026-08-23 RFC 2545 condition-flip journal row still marked `open:` despite landing in `33957b8f1b` | `plan/journal/invariant-enforced-by-an-absent-call-site.md:19` | `2a20c01775` |
| 4 | BLOCKER | AC-4 and AC-5 lacked live FRR interop scenarios, and cross-context relay through `message.Splitter.SplitCompliant` did not deduplicate same-prefix withdraw+announce | `internal/component/bgp/message/update_split.go`, `test/interop/scenarios/bgp-rfc4271-{partial-bit,combined-withdraw-announce}-frr/` | `670cc23baa` (`message/update_dedup.go` shared by `SplitCompliant` & `buildCombinedUpdates`; both FRR interop scenarios 1/1 PASS) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/component/bgp/message/update_dedup.go` & `update_dedup_test.go` | Yes | Read in full (204 & 110 lines); committed in `670cc23baa` |
| `internal/component/bgp/format/text_human_partial_communities_test.go` & `reactor/reactor_api_batch_partial_extcomm_test.go` | Yes | Read in full (82 & 43 lines); committed in `2a20c01775` |
| `test/plugin/open-over-4096-peer-isolated.ci` & `test/plugin/flowspec-open-capability.ci` | Yes | Read in full (87 & 63 lines); committed in `65ea005da5` |
| `test/interop/scenarios/bgp-rfc4271-partial-bit-frr/` & `bgp-rfc4271-combined-withdraw-announce-frr/` | Yes | Read `ze.conf`, `inject.msg`, checkers, registrations; committed in `670cc23baa` |
| `website/changes/fragments/bgp-one-off-defects-1-bgp-engine.md` & `plan/post-release/features/spec-bgp-gtsm-macos.md` | Yes | Created for Commit A |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Per-peer `DecodeFamiliesForPlugins` + implicit `ipv4/unicast` | `reactor/peer.go`, `peer_open_families_test.go`, `test/plugin/flowspec-open-capability.ci` (80/80 PASS) |
| AC-2 | Recovery departure packing & RS convergence deterministic | `TestRecoveryPackLiveDepartureOneUpdatePerFit` (20/20 `-race`), `TestRecoveryChunkKeysUsesReclaimable64KHeadroom` |
| AC-3 | `peerOnLink` receiving-interface scope per RFC 2545 §3 | `reactor/link_scope.go`, `link_scope_receiving_iface_test.go` |
| AC-4 | Partial=1 preserved through `Flags()`, `attribute.Unwrap`, and live eBGP wire | `rib/partial_transitive_wire_test.go`, `format/text_human_partial_communities_test.go`, `reactor_api_batch_partial_extcomm_test.go`, `bgp-rfc4271-partial-bit-frr` (1/1 PASS 1m0s) |
| AC-5 | Same-prefix withdraw+announce relayed announce-only on both splitters | `message/update_dedup.go` wired into `SplitCompliant` & `buildCombinedUpdates`; `TestSplitCompliantSamePrefixAnnounceOnly`, `bgp-rfc4271-combined-withdraw-announce-frr` (1/1 PASS 50s) |
| AC-6 | Top-level `nlri-error` text event + doctor Warn + lockstep `rs` parser + BNF | `format/text_human.go`, `textparse/keywords.go`, `plugins/rs/server_text.go`, `docs/architecture/api/text-format.md` |
| AC-7..AC-14, AC-16..AC-19, AC-21..AC-23 | Shutdown sealing, deferred `RUnlock`, EOR/Nano capture, OPEN 4096 cap & isolation, `bufMux` yield & dry-pool retry, `decode_human`, `settings.Name`, 6 MUP forms, name collision refusals, warning/fence/panic/static/update-delay hygiene | Committed in `c80065f769`, `65ea005da5`, `71f471f36f`, `ba1b3eb451`, `be12249b35`; `open-over-4096-peer-isolated.ci` (80/80 PASS); RFC 8654 & 4271 audits `enforced`; 53/54 journal rows `fixed:` (1 macOS row transferred to `spec-bgp-gtsm-macos.md`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| Oversized OPEN > 4096 at `ze start` → peer isolated under `doctor-bgp-open-too-large` → corrective SSH commit retries | `test/plugin/open-over-4096-peer-isolated.ci` | Yes (read lines 1–87; verifies healthy peer Established + EOR, doctor code on `127.0.0.2`, corrective commit, oversized peer Established + EOR, doctor code cleared; 80/80 PASS) |
| Peer with FlowSpec families + `ze.bgp-nlri-flowspec` → exact 4-family OPEN wire hex | `test/plugin/flowspec-open-capability.ci` | Yes (read lines 1–63; asserts exact OPEN hex with 4 Multiprotocol caps + ASN4; 80/80 PASS) |
| Live eBGP re-encoding of Partial=1 (`0xE0`) vs Partial=0 (`0xC0`) COMMUNITIES | `test/interop/scenarios/bgp-rfc4271-partial-bit-frr/` | Yes (read `ze.conf`, `inject.msg`, `check_rfc4271_partial_bit.go`; 1/1 PASS 1m0s) |
| Live route-server relay of same-prefix combined withdraw+announce | `test/interop/scenarios/bgp-rfc4271-combined-withdraw-announce-frr/` | Yes (read `ze.conf`, `inject.msg`, `check_rfc4271_combined_withdraw_announce.go`; 1/1 PASS 50s) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | All active defects reproduced red before fix and verified green in `cc70dd07f4`..`670cc23baa`; already-fixed rows retired with commit SHAs |
| A-2 | confirmed | `link_scope_receiving_iface_test.go` and existing condition-flip tests pass under `-race` without regressing `reactor_readvertise.go` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Text-event format departure (`docs/architecture/api/text-format.md`) | `format/text_human.go` (`appendFilterResultText`), `textparse/keywords.go` (`KWNLRIError`), `plugins/rs/server_text.go` (`parseTextNLRIOps`) | Yes |
| No-family peer fallback (`docs/config-reference.md`, `docs/guide/configuration.md`) | `reactor/peer.go` (`getPluginFamilies` → `DecodeFamiliesForPlugins`), `reactor/session_negotiate.go` (`buildOpenFromSnapshot`) | Yes |
| MUP extended community syntax (`docs/architecture/api/update-syntax.md`) | `internal/core/bgp/attribute/builder_parse.go` (`parseMUPExtCommunity`, `parseMUPSegmentIdentifier`) | Yes |
| RFC discrimination & audits (`standards/rfc/audit/rfc{4271,8654}/`, `discrimination/rfc8654/`) | `RFC8654-4-2`, `RFC8654-6-1`, `RFC4271-4.3-1`, `RFC4271-5-1` recorded & audited `enforced` (`be12249b35`) | Yes |
| Tracked spec citers (`git grep "spec-bgp-one-off-defects-1-bgp-engine\.md"`) | 0 remaining tracked `.md` path citers outside this spec (`retired_selector.go`, `text_human_nlri_error_test.go`, `server_text_nlri_error_test.go`, `release-user-defects-by-impact.md`, `spec-bgp-one-off-defects.md`, `-3-tests-and-interop.md` cleared) | Yes |
