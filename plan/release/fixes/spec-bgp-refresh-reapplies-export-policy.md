# Spec: bgp-refresh-reapplies-export-policy

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | A route refresh reapplies export policy to its prior output; pre-policy input and reconciliation gaps remain |
| RFC gaps | rfc2918 |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-26 |

Scope is protocol: the wire change is the attributes of a re-advertised route, and
a withdrawal where a denied route used to stay. No config or CLI surface changes.

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`bgp-rib` keeps Adj-RIB-Out as sent, after export policy. A refresh hands those
bytes back, and `sendBatchUpdate` writes them with `writeUpdate`, which runs the
export gate again with no replay exemption. A prepend member therefore applies one
extra time on each refresh. It does not accumulate, because `handleSent` drops a
sent event that carries `metaKeyReplay`, so `ribOut` keeps the first bytes. The
whole-chain run of the stale rail reads the same bytes and inherits the defect.

Skipping the chain on a refresh is wrong. RFC 2918 Section 4: "Otherwise, the BGP
speaker shall re-advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried
in the message, based on its outbound route filtering policy." The fix gives the
chain the original export input. Adj-RIB-Out retains the producer, input encoding, packed attributes and original next-hop field beside the sent view. Each refresh or whole-chain stale run applies current policy once through the same producer.
The same rule covers fresh auxiliary output from `clear bgp rib out-excluding-owner`: it already runs the full export gate. A stale auxiliary group takes its saved sent view only when the reactor runs the opted-member-only readvertise chain. Every full evaluation uses the recorded original input.
A held receipt owns enough input to repeat that export. Replacing or withdrawing the receipt releases it. A one-shot API producer must still reannounce a route after rejection removes its last sent entry.

This spec tracks the six original reconciliation defects (rebased against HEAD on
2026-11-26) plus the raw-injection watermark sibling from its owned journal rows:

| # | Defect | Producer | HEAD Status (2026-11-26) |
|---|--------|----------|--------------------------|
| D-1 | Refresh and whole-chain stale pass reapply export policy over post-policy `ribOut` attributes | `writeUpdateGated`, `writeUpdateBody`, `forwardUpdateCore`, `reactorForwardRS`, `onMessageReceived`, `handleSent` / `handleSentStructured`, `ribOutEntry`, `replayLegacyRefresh`, `replayConfiguredSent` | **Open** |
| D-2 | Policy denial on re-advertisement suppresses instead of withdrawing a held route | `decideStaleReadvertise` (stale rail) and `writeUpdateGated` (ordinary refresh gate) | **Partial**: stale-rail whole-chain denial now returns `staleWithdraw` (`reactor_api_batch.go:2747`); ordinary refresh suppression in `session_write.go:633` remains **Open** (AC-7) |
| D-3 | Definition change inside an external filter plugin is invisible to the export policy watermark | `filterapi.Policy.SameDecisions`, `policychain.member.sameDecisions`, in-tree `filter-update` plugins | **Open** (AC-8) |
| D-4 | Rebuilt policy chain with an in-process func member never compares equal under `reflect.DeepEqual` | `applyHotSwappableSettingsWithGraphDiff`, `peerSettingsEqual`, `peerSettingsSwapPlan` | **Partial**: `applyHotSwappableSettingsWithGraphDiff` (`peer_settings_apply.go:590`) already uses `Policy.SameDecisions`; `reactor_api.go::peerSettingsEqual` (including its false no-funcs comment) and `peer_settings_apply.go::peerSettingsSwapPlan` field walk remain **Open** (AC-9) |
| D-5 | Stale decision taken before `writeMu` can write under the old chain after a reload | `sendStaleReadvertiseUnit`, `Session.noteExportWrite` | **Partial**: `Session.noteExportWrite` (`stale_readvertise_chain.go:102`) already raises the watermark past a late old receipt; pre-write generation check under `writeMu` preventing the old-chain write itself remains **Open** (AC-11) |
| D-6 | Reload changing policy during an initial-sync hold stalled at `joinExportWriters` and rested at `MaxUint64` | `policy_reload.go`, `stale_readvertise_chain.go::noteExportPolicyChangeLocked` | **Already resolved on HEAD**: `joinExportWriters` and `MaxUint64` are gone; `noteExportPolicyChangeLocked` uses lock-free atomic `exportGeneration.Add(1)` and `raiseExportPolicyFrom(nextMsgID())`. Original AC-12/AC-13 are retired |
| D-7 | Explicit raw injection (`raw=true`) carries generation zero and falsely raises the export watermark once `exportGeneration > 0` | `session_write.go::writeUpdateBody` (`:988`), `stale_readvertise_chain.go::noteExportWrite` | **Open** (new AC-12) |

Goal: one chain run over pre-policy attributes on every re-advertisement, the peer
left holding what the current policy produces (withheld or withdrawn when denied),
and an export policy watermark that moves on real definition changes (including
external filter plugins) and never on no-op rebuilds or raw diagnostic writes.

## Current investigation (2026-11-26)

This section updates the 2026-11-15 investigation against HEAD. It is a source
investigation, not a fresh test pass or implementation sign-off. The reported CI
failure is `TestOrdinaryRefreshDoesNotDoublePrepend` at
`reactor/refresh_prepend_double_test.go:89`: the first AS_PATH is
`02030000fde80000fde80000fde9`, and refresh produces
`02040000fde80000fde80000fde80000fde9`.

**Diagnosis.** `Session.writeUpdateGated` runs `s.egressRouteFilter` over the
input body; `Session.writeUpdateBody` reports only the final emitted body through
`s.onMessageReceived`. Forward rails (`reactor_api_forward.go::forwardUpdateCore`
and `forward_rs.go::reactorForwardRS`) run the export chain on received wire and
then apply the RFC 4271 Section 9.1.2 local-AS prepend, also reporting only the
final emitted body. `Reactor.onMessageReceived` (`reactor_notify.go:650-683`)
copies that final body and derives `RawMessage.AttrsWire` from it. Both
`RIBManager.handleSent` (`rib.go:1085`) and `handleSentStructured`
(`rib_structured.go:545`) intern only those post-policy attributes into
`ribOutEntry.AttrHandle`. Refresh enters `handleRefresh` / `handleRefreshStructured`
-> `queueSelectedRefresh` (`rib_selected_refresh.go:493`): legacy/non-selected
recipients call `replayLegacyRefresh` -> `collectRibOutRoutes` -> `sendRoutes`,
and ordinary selected recipients replay configured static routes through
`replayConfiguredSent` (`rib_selected_refresh_configured.go:42`), both reading
`reconstructRoute` and feeding post-policy attributes back into
`announceTarget.sendBatchUpdate` -> `Session.writeUpdate`, which runs the export
chain a second time. Both sent consumers discard `metaKeyReplay` feedback, so
successive refreshes repeat one extra prepend rather than growing unboundedly.

The owning layer is the sent-event and RIB refresh-input boundary. **[workaround]**
Skip the chain for a receipt that appears current, or strip one leading ASN. That
bypasses current or stateful policy, or destroys legitimate AS_PATH edits.
**[source]** Capture the input before export, report it on successful accountable announcements and let the RIB retain it alongside the sent route. The isolated red test `TestOrdinaryRefreshDoesNotDoublePrepend` supplies post-policy bytes directly to `sendBatchUpdate`, bypassing the RIB boundary. Its replacement goes to `ze-test-judge`.

**Capture and ownership.** Both `Session.writeUpdateGated` and `Session.SendAnnounce` encode the input body into `s.writeBuf`. Own its immutable input projection **before** calling `egressRouteFilter`: the filter can cause nested writes, and `writeUpdateBody` resets and overwrites the buffer before calling `onMessageReceived`. On both received rails, capture from the admitted source section before `runEgressPolicyChain`, any raw replacement, and direct or queued dispatch. The source is the admitted post-import section, including any import-policy rewrite. Share an immutable projection or retain an immutable received-buffer reference while its owner is live. Associate it with each surviving NLRI and actual sent receipt through splitting and deferred writes. Retire temporary ownership on rejection, cancellation, queue failure and last completion. Only a successful send publishes it. Before callback return, transfer ownership to the sent event or copy from the retained projection for asynchronous DirectBridge/JSON delivery. Compare packed output bytes for deduplication only after the input is safe.

**Cost of retaining a forward.** `forwardUpdateCore` and `reactorForwardRS` already retain the received update for queued fan-out. Reuse that ownership for all destinations reading the same immutable source section. An import rewrite, transient split buffer or asynchronous callback can have a different lifetime. If no existing owner covers those bytes, copy the needed input once per source section before the borrow ends and share it across its writes. The local writer’s reusable `s.writeBuf` likewise needs an owned projection before a nested write. Temporary ownership can hold a whole receive buffer until the last queued consumer finishes. The long-lived RIB owns only the replay fields. The sent callback already copies the final body for asynchronous delivery in `onMessageReceived`.

The asynchronous overflow queue can outlive a recent-update retain. `RecentUpdateCache.runGapScan` can evict a passed-over entry while it still has consumers. `dispatchOverflow` and `requeueForwardHold` already call `ownOverflowBodies` to copy final output into the item's MixedBufMux buffer or heap storage. Those bytes may already contain policy edits. Before either handoff, detach a replay input that still aliases evictable storage into independently owned immutable bytes and share that projection across matching items. A projection already independently owned needs no new copy. A bound carrier can borrow its stage only when the stage’s actual input owner survives through the joined final flush. `ownOverflowBodies` replaces the raw-body slice headers and constructs new `message.Update` values from withdrawn, attribute and NLRI sections. Keep the replay projection on the item with its per-body/per-NLRI association so neither clone path drops it. Preserve that identity and return owner references on cancellation, refusal and completion.

Use `policyview.MetadataNamed` to select the registered export inputs. With zero eligible values, keep the snapshot nil and omit `pre-policy-meta`, including when the event contains only control keys. Share an existing immutable, policy-only snapshot where its lifetime permits. Otherwise allocate once for the nonempty source snapshot and share it among its entries. Preserve present false, zero and empty text. Never retain or clone a general event map per prefix. Each held entry still needs the producer and width, a way to select the packed input, and references to any original MP next-hop bytes or nonempty metadata. Count this storage separately from pooled attribute bytes.

**Pinned wire and event contracts.**

- On an accountable sent announcement, `format=full` JSON `bgp.raw` contains `pre-policy-rail` (`announce` or `forward`) and `pre-policy-asn4` (input AS_PATH width, boolean, including false). Both are independent of attribute equality. `pre-policy-attributes` contains the hex-encoded input path attributes excluding MP_REACH/MP_UNREACH when they differ from `raw.attributes`. Absence means reuse the sent packed block, while a present empty string means the actual input block was empty. Legacy NEXT_HOP (attribute 3) stays in that packed input.
- Compare ordered non-MP attribute spans without building two contiguous blocks to test equality. Reuse a proven comparison for the same immutable source section and final output attributes across fan-out. If splitting, rewriting or ASN-width conversion changes those attributes, compare the actual final result. Materialize distinct non-MP input only when interning or serializing requires contiguous bytes. Structured `handleSentStructured` interns `AttrsWire.Packed()`, which may include MP attributes and NLRI. Full JSON filters attributes 14 and 15 in `appendRawSectionsJSON`. If the non-MP bytes match, one owned sent handle serves both views. On replay, skip MP attributes in that handle and use the independently saved original MP field for the route. When the input is empty, preserve its presence even if the full JSON event carries no `raw.attributes`. A fallback from `packEventAttrs` is a display reconstruction and cannot supply a purported original empty wire block. Preserve the existing displayed sent route.
- For an original MP announcement, `pre-policy-mp-next-hop` is hex of AFI (two octets), SAFI (one), next-hop length (one) and **all** original next-hop octets, with no reserved octet or NLRI. It is present even if packed attributes match, including a declared length of zero. Its absence identifies a legacy input section. Preserve global plus link-local addresses, VPN next-hop RDs and any coexisting legacy attribute 3. Keep the baseline per source section/route. Never derive it from the displayed IP, destination family defaults or `ribOutEntry.NextHop`. The route metadata that fed `WithExportMetadata` already crosses the boundary in `RawMessage.Meta` and full JSON `bgp.route-meta`. The RIB retains the registered policy metadata values there, separately from sent-only control keys, using the existing metadata registry. Keep the JSON and structured input equivalent, including presence, octets and numeric values.
- RIB refresh producers pass the actual input packed block (including the empty case) as `pre-policy-attributes` in `CommandContext.Meta` on `update-route` along with the same rail, input width and original MP field. Pass the original route metadata object as `pre-policy-meta` when nonempty, keeping it distinct from replay command controls. This carries opaque attributes intact past cursor/text formatting. Copy the stored source owner/connection, source path framing and revision, destination identity/session and expected sent receipt with the route. Replay markers, metadata or a rail string confer no write authority. The command parser validates presence, types, field lengths and scope before handing the input to the reactor. Missing or conflicting provenance on a held received route withholds the replay without a write. Regular new local announcements keep their existing entry point.
- `ownerExcludedResend.capture` snapshots live owners under `peerMu`. For an auxiliary target, retain the grouped sent view and the matching replay input from that same entry and receipt. `resendExcludedSent` keeps the native sent command self-contained and adds the original input to its existing per-group request metadata. The engine determines which view to evaluate: fresh or stale with no opted-in stale rail runs full export once on the original input, as does a taken stale rail with `judgeAll`. A taken opted-only pass uses the sent view. Only the matched destination is eligible. Begin and End retain the same target/deadline and carry no route projection. Ordinary targets still use their selected worker, including configured-only families, before End.
- For a local route the stored input is the announce builder's finished pre-gate body. Reassemble it for the held NLRI and call its ordinary export gate once, without rebuilding AS_PATH. For a received route the input is the original received section. Dispatch only to the held destination, under the existing authenticated sender, source ownership and destination receipt checks. The reactor derives export kind from authenticated authority, as `forwardSourceInfo.exportKind` does. Descriptive route data cannot select a privileged export kind. Share the per-destination general/route-server transformation with `forwardUpdateSection` and `reactorForwardRSSectionResult`. Resolve source facts against the original identity, carry original route metadata and source ASN/add-path context, and use current destination policy, session and negotiated encoding. Do not pass a forwarded route through the originate builder or its gate. The transformed result takes the existing prefiltered writer under the held ownership fence.
- The forward evaluator reads received MED, LOCAL_PREF and NEXT_HOP (`payloadMED`, `payloadHasLocalPref`, `payloadNextHop`) before running policy. Compare a raw override against that baseline. Reuse `applyFactsMED`, `applyFactsLocalPref` and `applyEgressNextHopIntent` for typed edits, raw replacement, and implied `next-hop:auto`. The same destination facts apply iBGP, ordinary eBGP and route-server exceptions, next-hop scope/withholding and the other existing forwarding rules. Apply the effective AS-path intent after policy with the original input and negotiated destination widths: ordinary eBGP adds the configured local AS as on first send, iBGP omits that prepend and route-server peers follow their existing policy. This dispatch changes neither the source of an originated MED nor the source of a received MED.
- **External filter definition-changed event (D-3):** Namespace `"bgp"` (`bgpevents.Namespace`), event type `"filter-definition-changed"` (`bgpevents.EventFilterDefinitionChanged`), message token `"bgp:filter-definition-changed"`, emitted over `sdk.Plugin.EmitEvent` (DirectBridge in-process, `emit-event` RPC when forked) with JSON payload `{"refs":["<plugin>:<filter>", ...]}` (each entry a registered `<plugin>:<filter>` reference whose definition changed). Because `internal/component/plugin/server/bus_op_gate.go` fails closed on `emit-event` unless the emitting participant declared the message, every emitting filter plugin MUST declare `{Message: "bgp:filter-definition-changed"}` in both its compiled `registry.Registration.Sends` (for in-tree plugins) and its Stage 1 `sdk.Registration.Sends` (for both in-tree and third-party external plugins). The reactor subscribes and raises `peer.noteExportPolicyChangeLocked()` for each peer whose `ExportPolicy.NamesExternalFilter(plugin, filter)` matches; unknown or unmatched references raise nothing.

**D-5 decision (AC-11 vs `noteExportWrite`).** `Session.noteExportWrite`
(`stale_readvertise_chain.go:102`) already closes the watermark-assurance hole by
raising `exportPolicyFrom` past a late old receipt (`receipt + 1`), so a future
stale pass will not mistake it for current. It does NOT prevent a stale unit
decided under the old chain from writing old-chain bytes to TCP after a reload
replaced the policy. Running filter RPCs under `writeMu` would stall KEEPALIVEs,
so the clean design keeps decision outside `writeMu` and adds a pre-write
generation check under `writeMu` in `sendBatchUpdatePreFiltered`: if
`owner.exportGeneration != peer.exportGeneration.Load()`, the writer returns a
typed sentinel `errExportGenerationChanged` without writing bytes, and
`sendStaleReadvertiseUnit` re-reads `staleChainFor` and re-decides under the new
chain (bounded by a fixed retry cap of 8 attempts, failing closed with a logged
withhold on a sustained reload storm). `noteExportWrite` remains as the
defense-in-depth receipt watermark guard across all rails.

**Preserve the sent view.** `reconstructRoute` (`ribout_entry.go:113`) is shared
by the sent pipeline (`rib_pipeline.go`), grouped replay (`rib_replay.go`), abort
restoration (`source_policy.go::restoreSentLocked`), and lifecycle withdrawals
(`rib_sent_lifecycle.go::sentRemoval`). Keep `reconstructRoute` returning the sent
view and add an explicit pre-policy selection helper (`reconstructRefreshRoute` /
`collectRibOutRefreshRoutes`) for `replayLegacyRefresh`, `replayConfiguredSent`,
and whole-chain stale/resend callers. Group only routes with equal input attributes, producer, input encoding, exact MP next-hop field and export metadata, as well as the same existing source/destination identity, framing, revision and receipt restrictions. A cache of complete replay inputs needs the same distinctions. A cache of decoded attributes alone can share a result for the same handle, non-MP projection and decoding context. Attach the group’s original MP field, policy values and ownership facts separately.

**Verification of the extra owned journal rows against HEAD (2026-11-26).**
| Journal row (2026-11-06) | HEAD verification | Disposition in this spec |
|--------------------------|-------------------|--------------------------|
| `state-event-emitted-without-comparing-state.md`: `peerSettingsEqual` runs `DeepEqual` over the policies and reads `refused` | Still open at `reactor_api.go:1648-1666` and `peer_settings_apply.go:261-267` | Fixed in this spec (D-4, AC-9) |
| `state-event-emitted-without-comparing-state.md`: raw injection carries no generation and raises the export watermark | Still open at `session_write.go:988` (`s.noteExportWrite(receipt, body)` runs even when `raw == true`) | Fixed in this spec (D-7, AC-12) |
| `policy-change-never-re-evaluates-what-it-admitted.md`: a filter's Withdraw on a no-owner stale batch removes whatever the key holds | `sendOwnRouteWithdrawal` (`session_ownership.go:512-518`) already spares received routes (`entry.owner.source != nil`); residual two-originated-routes case applies only when `SentOwnerMessage == 0`, while all RIB refresh/stale batches carry `SentOwnerMessage` (`adjOutExpected`) | Kept in owned rows; verified residual documented in Known Limitations (a caller with no receipt cannot name one originated revision over another) |
| `guard-added-to-one-half-of-a-pair.md`: import member strips `LLGR_STALE`; forward-rail `LOCAL_PREF` and `NO_EXPORT` undo | `filter_community/handler.go:87-97,108-126,198-202` already preserves `LLGR_STALE` (0xFFFF0006) across `Suppress`, `Set`, and `Remove` on both import and export (`filter_community/rfc9494_llgr_stale_preserve_test.go`), and `runFinalJudges` protects export-rail `LLGR_STALE`/`LOCAL_PREF`/`NO_EXPORT` (`stale_export_stamp_test.go`). Only a raw external import override could still drop `LLGR_STALE` | Kept in owned rows; note residual raw-override import case in Known Limitations |
| `guard-added-to-one-half-of-a-pair.md`: RFC4271-5.1.2-2 no tagged unit reaches the route-server rail AS_PATH guards | **Already resolved on HEAD** by `internal/component/bgp/reactor/rfc4271_rs_aspath_export_test.go::TestRouteServerIBGPASPathExportEdits` and `TestRouteServerIBGPASPathProtocolEdits` (cited in `rfc/requirements/rfc4271.md:39`) and owned by `plan/release/validation/spec-rfc-weak-verdict-proof-gaps.md` | Duplicate row removed from this spec's owned table |
| `green-that-could-not-have-been-red.md`: `TestRFC4271LocalPrefIncludedForInternalPeers` claims more than its body checks | Still open at `internal/component/bgp/reactor/rfc4271_test.go:88-90` (tag claims general `RFC4271-9.1.1-2` stored LOCAL_PREF while body checks only default 100) | Kept in owned rows; narrow its tag claim under `ze-test-judge` in Phase 5 |

**Peer implementation evidence, read locally.** FRR `cd39d029` handles refresh in
`bgpd/bgp_packet.c::bgp_route_refresh_receive` -> `bgp_announce_route` ->
`bgpd/bgp_updgrp_adv.c::subgroup_announce_table` ->
`bgpd/bgp_route.c::subgroup_announce_check`, reading `pi->attr` into the outbound
attribute work area and applying `ROUTE_MAP_OUT` once. BIRD `02d082a7` calls
`channel_request_feeding` from `proto/bgp/packets.c::bgp_rx_route_refresh` ->
`nest/rt-table.c::rt_feed_channel` -> `rt_notify_basic`, evaluating `c->out_filter`
over the table route. Both re-evaluate policy from routing input, never from prior
post-policy output bytes.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/core-design.md` "Policy Filter Chain", "18a. BGP Peer Reload: Swap or Restart", and `## Design decisions`
  → Decision: the engine holds no policy and no Loc-RIB; a chain member is reached through `filter-update` on both transports, and `Policy.SameDecisions` compares chain definitions.
  → Constraint: every route-processing step is a filter in the peer's filter list (`ai/META-DECISIONS.md`). No special case may name one member, such as prepend.
- [ ] `docs/architecture/bgp/egress-attribute-rules.md` - the order of egress rules
  → Constraint: received replay compares raw replacements against the received MED, LOCAL_PREF and original legacy or MP next hop. Share general and route-server forward transformations, including effective AS-path intent. Local replay uses the announce export gate.
- [ ] `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/pool-architecture.md`, `ai/digests/rib.md` - `pool.RibOut`, interned attributes
  → Constraint: one live `pool.RibOut` reference per distinct nonempty packed block owned by an entry. Identical input reuses the sent reference. Release every owned reference once.
- [ ] `docs/architecture/api/process-protocol.md`, `docs/architecture/api/json-format.md` - the sent event and `emit-event`
  → Constraint: a sent event member and an emitted event type are published contracts for third-party plugins. New members are additive, kebab-case, and documented on their pages.

### RFC Summaries (Scope: protocol)
- [ ] `rfc/short/rfc2918.md` - re-advertisement
  → Constraint: RFC 2918 Section 4: the BGP speaker re-advertises Adj-RIB-Out based on its outbound route filtering policy. The chain runs once over pre-policy input on every refresh.
- [ ] `rfc/short/rfc7313.md` - BoRR and EoRR
  → Constraint: RFC 7313 Section 4: a speaker removes routes still marked stale at EoRR, so enhanced refresh already removes an omitted route. Without RFC 7313, nothing removes a denied route unless an explicit withdrawal is sent (AC-7).
- [ ] `rfc/short/rfc9494.md` - LLGR
  → Constraint: `llgr-egress` keeps its own suppress and withdraw verdicts on the opted-member run over the sent body.

**Key insights:**
- An originated UPDATE and a received route have different export inputs. The RIB preserves both the actual input and the producing rail, including the original MP next-hop field and ASN encoding. Received replay must reach the forwarding transformation that knows the source and destination.
- D-6 (`joinExportWriters` / `MaxUint64`) is already gone on HEAD; the lock-free `exportGeneration` + `raiseExportPolicyFrom` watermark model is the foundation D-3, D-4, D-5, and D-7 complete.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/reactor_api_batch.go` - `sendBatchUpdate` passes `(*Session).writeUpdate` whether or not `batch.Replay`; `decideStaleReadvertise` now returns `staleWithdraw` for a whole-chain (`chain.judgeAll`) rejection (`:2747`) while `sendStaleReadvertiseUnit` decides outside `writeMu` and does not re-check `exportGeneration` under `writeMu` before writing
- [ ] `internal/component/bgp/reactor/session_write.go` - `writeUpdateGated` runs `egressRouteFilter` when `gate` is true and returns `nil` on `suppress` (`:633`) even for a replay of a held route; `writeUpdateBody` reports only the final emitted body to `onMessageReceived` (`:1051`) and calls `s.noteExportWrite(receipt, body)` unconditionally at `:988` even when `raw == true`
- [ ] `internal/component/bgp/reactor/stale_readvertise_chain.go` - `staleChainFor` reads policy, `exportGeneration`, and `exportPolicyNewerThan(message)` together; `noteExportPolicyChangeLocked` atomically increments `exportGeneration` and raises `exportPolicyFrom` to `nextMsgID()` (lock-free, no barrier); `Session.noteExportWrite` raises the watermark past a late old receipt (`:102`); `runStaleChain` runs the whole chain over the rebuilt sent body when `judgeAll` is set
- [ ] `internal/component/bgp/reactor/reactor_api_forward.go`, `internal/component/bgp/reactor/forward_rs.go` - forward rails run `runEgressPolicyChain` on received wire before applying EBGP local-AS prepend, without recording pre-policy attributes or rail/ASN4 provenance for the sent event
- [ ] `internal/component/bgp/reactor/reactor_notify.go` - `onMessageReceived` (`:650-683`) constructs sent `bgptypes.RawMessage` with only final `RawBytes` / `WireUpdate` / `AttrsWire`
- [ ] `internal/component/bgp/reactor/peer_settings_apply.go` - `applyHotSwappableSettingsWithGraphDiff` (`:590`) already compares export policy via `!exportBefore.SameDecisions(p.settings.ExportPolicy)`; `peerSettingsSwapPlan` (`:261-267`) still runs raw `reflect.DeepEqual` across every struct field including `ImportPolicy` and `ExportPolicy`
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `peerSettingsEqual` (`:1623`) still runs `reflect.DeepEqual` over `ImportPolicy` and `ExportPolicy` (reading evaluator funcs and mutable `refused` counters) and carries a false comment claiming `PeerSettings` holds no funcs (`:1645`)
- [ ] `internal/component/bgp/reactor/policy_reload.go` - verified `joinExportWriters` and `MaxUint64` are absent on HEAD; only export-final reconciliation remains here
- [ ] `internal/component/bgp/filterapi/policy.go` - `Policy.SameDecisions` (`:191`) compares final, refs, bindings, template, and `LibraryChain.SameDecisions`; lacks a predicate to test whether an export policy references a given external `(plugin, filter)`
- [ ] `internal/component/bgp/policychain/chain.go` - `Chain.SameDecisions` (`:333`) ignores evaluator funcs and `refused` counters, while `member.sameDecisions` (`:311`) notes external member definition changes are invisible to it
- [ ] `internal/component/bgp/types/rawmessage.go`, `internal/component/bgp/types/types.go`, `internal/component/bgp/event.go`, `internal/component/bgp/format/text_update.go` - sent event (`format=full` `"raw"` object and structured `RawMessage`) carries only post-policy `raw.attributes` / `AttrsWire`; no pre-policy attributes or rail/ASN4 provenance
- [ ] `internal/component/bgp/plugins/rib/ribout_entry.go`, `rib.go`, `rib_structured.go`, `rib_replay.go`, `rib_commands.go`, `rib_selected_refresh.go`, `rib_selected_refresh_configured.go` - `ribOutEntry` holds one `AttrHandle` (sent bytes); `handleSent` and `handleSentStructured` intern only sent attributes; `replayLegacyRefresh` and `replayConfiguredSent` replay `reconstructRoute`'s sent attributes
- [ ] `internal/component/bgp/plugins/rib/rib_resend_excluding_owner.go` (`capture`, `resendExcludedSent`) - auxiliary snapshots use grouped sent attributes and emit `replay`, the held sent receipt, source-policy epoch and any stale level through a bound route request. `sendConfiguredRefreshRoute` separately requires exactly one clean acknowledged announce request before consuming a configured pending key.
- [ ] `internal/component/bgp/reactor/refresh_prepend_double_test.go` - isolated red test feeding post-policy bytes directly to `sendBatchUpdate`, bypassing the RIB boundary
- [ ] `internal/component/bgp/reactor/rfc4271_test.go` - `TestRFC4271LocalPrefIncludedForInternalPeers` (`:88-90`) overclaims general `RFC4271-9.1.1-2` stored LOCAL_PREF while checking only default 100

**Behavior to preserve:**
- The export chain runs on every refresh, for every member, under the current policy.
- `ribOut` and `reconstructRoute` continue to present what the peer was sent for `show`, lifecycle withdrawals, abort restoration, and Section 9.2 suppression.
- The opted-member stale run (`!judgeAll`) continues to read the sent body, so `llgr-egress` keeps its verdicts over what the peer holds.
- On forwarding, policy sees the admitted post-import section. The destination-specific RFC edits and AS-path treatment follow that evaluation as on the original send.
- Lock-free `noteExportPolicyChangeLocked` and `Session.noteExportWrite` receipt watermark protection remain intact.

**Behavior to change:**
- Every accountable advertisement keeps producer and input width. Retain original MP next-hop bytes only for an MP section and registered policy metadata only when present. Share the sent handle when its non-MP projection matches. A distinct nonempty input owns a second pooled reference, and an empty input needs no handle.
- Ordinary refresh and whole-chain stale evaluate the stored local or received input through its producing rail, using current policy and destination facts.
- An ordinary refresh denial on either producer withdraws the held revision under the same ownership fence.
- External filter plugins (in-tree `filter-update` plugins and third-party plugins) emit `bgp/filter-definition-changed` when a definition changes, and the reactor raises the export watermark of matching peers.
- `peerSettingsEqual` and `peerSettingsSwapPlan` compare `ImportPolicy` and `ExportPolicy` via `Policy.SameDecisions` (and `Implied()`), removing the remaining `reflect.DeepEqual` over policy funcs/counters.
- `sendBatchUpdatePreFiltered` / `sendStaleReadvertiseUnit` re-checks `exportGeneration` under `writeMu` before writing stale-rail bytes, re-deciding outside `writeMu` if the generation moved (bounded retry, fail-closed).
- Raw diagnostic writes (`raw == true`) skip `Session.noteExportWrite` so they never falsely raise `exportPolicyFrom`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Adj-RIB-Out store | `internal/component/bgp/plugins/rib/ribout_entry.go` (`ribOutEntry.release`), `rib_structured.go` (`handleSentStructured`, `storeSentEntries`), `rib.go` (`handleSent`), `attrpool/pool.go` (`Pool.Intern`) | Each sent nonempty block is interned before entry insertion. Stored entries acquire their own references and the handler releases its temporary reference. A pool hit increments a reference. A miss appends bytes to pool storage. | Reuse the held sent reference for equal non-MP input. For distinct nonempty input, intern once per shared block in the event and acquire one additional reference per stored entry. An empty input owns no additional reference. Release unique references exactly once and preserve `reconstructRoute` as the sent view. |
| Sent event | `format/text_update.go` `appendRawSectionsJSON`, `event.go` `parseRawFields`, `types/rawmessage.go` `RawMessage`, `rib.go` `handleSent`, `rib_structured.go` `handleSentStructured` | Delivers final emitted attributes in `raw.attributes` / `AttrsWire` | Deliver the four pinned raw fields and existing route metadata on structured and full JSON sent paths. Only the duplicate packed block is elided on equality. Preserve a present zero-length MP next hop. |
| Replay command metadata | `plugins/rib/rib.go` (`updateRouteWithProvenanceContext`, `updateRouteRequest`), `rib_replay.go` (`replayRoutesWithCursorContext`), `internal/component/plugin/server/dispatch_registry.go` (`CommandContext.Meta`), `plugins/cmd/update/update_text.go` (`DispatchNLRIGroups`) | The RIB sends `rpc.UpdateRouteInput.Meta` with the command and separate source policy epoch. The dispatcher assigns `input.Meta` to the command context. Text, cursor and hex handlers converge on `DispatchNLRIGroups`, which validates sent receipts, replay tokens, source and destination ownership, and stale level. | Extend this same command metadata with the actual input block, producer, width, original MP field and optional nested policy values. Decode once per compatible group. Keep sender identity, owner/receipt checks and epoch independent of descriptive metadata. The ordinary forward creates no replay-command map. |
| Export gate | `internal/component/bgp/reactor/session_write.go` `writeUpdateGated`, `egressRouteFilter` | Runs the export chain on an originated/replayed body and returns `nil` on `suppress` | Own the originated input before the filter can call another writer. Use the originate gate on local refresh and synthesize a receipt-fenced withdrawal for a held denial. |
| Forward rails | `reactor_api_forward.go` `forwardUpdateCore`, `forward_rs.go` `reactorForwardRS` | Runs export chain on received wire, then applies EBGP local-AS prepend | Share the real destination-specific general/RS forwarding transformation with received refresh. Snapshot the received section before replacement or queuing. Its source MED, LOCAL_PREF, raw next hop and AS_PATH framing remain authoritative for evaluating current policy. |
| Queued forward ownership | `internal/component/bgp/reactor/forward_pool.go` (`fwdItem`, `fwdPool.releaseItem`, `safeBatchHandle`, `dispatchOverflow`, `Stop`), `relay_bound.go` (`boundForwardStage.release`) | A destination item can hold several split bodies. Its `done` callback releases the recent-update cache reference. `releaseItem` separately releases provenance, staged recovery items and peer/overflow buffers. Batch completion (including panic), overflow replacement and pool shutdown discharge both obligations. A bound stage releases its items after admitted flushes join. | Attach one retained input reference to each independently completed item and associate its split announcements with their original source section. Bodies completed together borrow that reference. On a successful write, give the sent event stable input before item cleanup. Extend `releaseItem` to drop the item’s reference once on completion, cancellation or discard. The last owner releases the shared input. Dropped work publishes no receipt. |
| Overflow body ownership | `internal/component/bgp/reactor/forward_body.go` (`ownOverflowBodies`), `forward_pool.go` (`dispatchOverflow`, `requeueForwardHold`), `recent_cache.go` (`cacheEntry.isGapEvictable`) | Asynchronous overflow and channel items parked behind a hold copy outgoing raw bodies or update sections into item-owned storage. Gap eviction can reclaim the original buffer despite a cache retain. Bound carriers can borrow a stage through its joined flush. | Keep that final-output copy and protect the separate pre-policy input at both handoffs. Reuse an independently owned projection or detach it before eviction can invalidate it, including without a pool handle. The item and event must each keep their reads alive through completion. |
| Owner-excluded operational replay | `internal/component/bgp/plugins/rib/rib_resend_excluding_owner.go` (`ownerExcludedResend.capture`, `resend`, `resendExcludedSent`), `rib_replay.go` (`collectGroupedRibOutRoutesFiltered`, `formatCursorCommands`) | Omits one configured owner, snapshots the live destination and UP receipt, joins ordinary selected workers and brackets each auxiliary family with bound Begin/End. Auxiliary command metadata carries `replay`, the original sent receipt and optional `stale`. The RPC carries the source epoch. Today fresh input takes `sendBatchUpdate` and runs the export gate on sent bytes. | Capture both views of the same revision. Add the original-input fields to the bounded update request. Preserve the receiver/owner/session/receipt and source epoch, self-contained sent hex, deadline, destination success/refusal counts and absence of same-session readiness. Current-policy full evaluation uses the original input. The opted-only stale pass uses sent attributes. |
| Configured refresh completion | `rib_selected_refresh_configured.go` (`replayConfiguredSent`, `sendConfiguredRefreshRoute`), `reactor_api_batch.go` (`announceNLRIBatch`) | A configured key settles after a clean bound announce result with `Announced=1`, `Withdrawn=0`. The announce RPC counts acknowledged input NLRIs. Its final writer can send a policy withdrawal for an announce request. Unconfirmed cancellation keeps the captured operation unresolved. | Preserve the one-key request acknowledgment for a settled policy denial. Prove at the destination that the withdrawal removed exactly the held revision. A warning, failure, missing/wrong counts or unsettled result cannot complete the pending key or release End. |
| Receive store replay | `policy_reload.go` `reconcileExportFinalKinds`, `RelayReplay`, `RelayStoredRoute` | Restores retained received routes from `bgp-adj-rib-in` on export-final change | Does not apply to refresh: holds received routes only and is optional; originated/configured routes have no receive-store entry. Unchanged |
| Stale rail | `stale_readvertise_chain.go` `staleChainFor`, `runStaleChain`, `reactor_api_batch.go` `decideStaleReadvertise`, `sendStaleReadvertiseUnit` | Opted-member or whole-chain run over a rebuilt body; whole-chain rejection already returns `staleWithdraw` | Use each producer's original input and facts on `judgeAll`, with opted members last. The opted-only pass retains its sent input. Preserve the generation check and bounded re-decision at the prefiltered writer. |
| Policy watermark & generation | `stale_readvertise_chain.go` `noteExportPolicyChangeLocked`, `raiseExportPolicyFrom`, `Session.noteExportWrite` | Lock-free atomic `exportGeneration` + `exportPolicyFrom` watermark; `noteExportWrite` raises watermark past late old receipts | Extends: skips `noteExportWrite` for `raw == true` diagnostic writes (AC-12); raises watermark on `bgp/filter-definition-changed` events for peers naming the changed external filter (AC-8) |
| Withdraw path & ownership fence | `reactor_api_batch.go` `staleWithdraw`, `buildBatchWithdrawUpdate`, `session_ownership.go` `adjOutWrite.allow` | Sends bare withdrawal gated by `adjOutExpected` / `ownRouteWithdrawal` | Extends: ordinary refresh denial (AC-7) takes the same bare-withdrawal synthesis and ownership fence so unheld or replaced keys are never falsely withdrawn |
| Config transaction & `EmitEvent` | `docs/architecture/config/transaction-protocol.md`, `pkg/plugin/sdk/sdk_engine.go` `EmitEvent`, `internal/component/plugin/server/bus_op_gate.go` | Each filter plugin applies its own config via `ConfigTx` / `OnConfigApply`; `EmitEvent` works on DirectBridge and external RPC and requires a declared `Sends` entry | Extends: in-tree `filter-update` plugins declare `{Message: "bgp:filter-definition-changed"}` in both `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends` and emit `bgp:filter-definition-changed` after a real definition change; third-party filter plugins use the same Stage 1 `Sends` + `EmitEvent` contract |
| Reload settings comparison | `peer_settings_apply.go` `applyHotSwappableSettingsWithGraphDiff`, `peerSettingsSwapPlan`, `reactor_api.go` `peerSettingsEqual`, `filterapi/policy.go` `Policy.SameDecisions` | `applyHotSwappableSettingsWithGraphDiff` already uses `Policy.SameDecisions`; `peerSettingsEqual` and `peerSettingsSwapPlan` still use raw `reflect.DeepEqual` | Extends: `peerSettingsEqual` and `peerSettingsSwapPlan` compare `ImportPolicy` and `ExportPolicy` via `SameDecisions` (and `Implied()`), and `filterapi.Policy` gains `NamesExternalFilter` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "Reach another unit through the boundary that survives a process split:" | agrees | Sent pre-policy fields cross both DirectBridge and `format=full` JSON, replay provenance crosses `update-route` metadata, and external filter changes cross `EmitEvent` (`bgp/filter-definition-changed`) identically for internal and forked plugins |
| `docs/architecture/core-design.md` | Policy Filter Chain | `// Design:` and anchors of `reactor/*`, `types/*`, `filterapi/policy.go`, `filter_*`; modified by this spec | "A write no export chain judged carries no stamp, which reads as generation zero: it raises the watermark once the peer's generation is above zero, and at generation zero, before any change, it matches and raises nothing. Message ids are one global counter, so this needs no new field on the plugin protocol and a forked RIB changes nothing. A change inside an external plugin's own data is not a policy change here and stays invisible to the comparison." | departs | Departs on four points: (1) D-7/AC-12 skips `noteExportWrite` on explicit `raw == true` diagnostic writes instead of letting generation zero raise the watermark once `exportGeneration > 0`; (2) D-3/AC-8 adds `bgp:filter-definition-changed` (declared in `Sends` and emitted via `EmitEvent`) so external filter plugins notify the reactor when definitions change instead of staying invisible; (3) D-1 carries the original export input on accountable sent events and scoped replay commands, including the full original MP next-hop field across the plugin protocol; (4) D-5/AC-11 refuses an old-generation stale write under `writeMu` and re-decides outside `writeMu` rather than writing old-chain bytes and relying solely on `noteExportWrite` afterwards. `docs/architecture/core-design.md` is updated in `Files to Modify` |
| `docs/architecture/core-design.md` | Policy Filter Chain | `ribout_entry.go` and the policy-reload account this spec changes | "because consumed operations and sent state retain no original desired input." | departs | A held accountable advertisement retains the input its producer needs for a current-policy refresh or whole-chain stale pass. The consumed operation supplies no independent desired inventory. Once rejection or withdrawal removes the held receipt, a direct one-shot producer must still reannounce. |
| `docs/architecture/core-design.md` | Policy Filter Chain | `noteExportPolicyChangeLocked` and the proposed filter-definition event | "Arbitrary filter-definition changes do not generally re-evaluate existing routes." | agrees | A matching definition-change event advances the watermark and generation. It schedules no table scan or send. The next eligible refresh or whole-chain stale pass uses current policy. |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | same rule beside `reconcileExportFinalKinds` | "Arbitrary filter-definition changes do not generally re-evaluate existing routes." | agrees | Keep the existing export-final reconciliation driver. The definition-change signal invalidates decisions for subsequent evaluation and does not start reconciliation itself. |
| `docs/architecture/api/process-protocol.md` | Cached-write errors and joined output | `// Design:` of `internal/core/bgp/events/events.go` and anchors of `reactor/*`, `rib.go`, `event.go`; modified by this spec | "Actual SENT UPDATE events carry the original producing session's `destination-session` as descriptive provenance on both the structured and full JSON transports." | agrees | Carry the pinned pre-policy input on both transports and specify `bgp:filter-definition-changed` in the existing `emit-event` contract. |
| `docs/architecture/api/process-protocol.md` | Published source generation | `resendExcludedSent` and `update-route` | "for markers and immutable raw route groups" | agrees | Preserve the bound owner/session/deadline on each family marker and self-contained sent group. Extend the separate request metadata with the original policy input so the receiving reactor can choose the correct view. |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | anchored to `types/rawmessage.go`, `reactor_api_forward.go`, `forward_rs.go`, `reactor_notify.go` | "To use bytes past the boundary a consumer must **retain** them (take a reference) or **own** a copy — always *before* the boundary." | agrees | `writeUpdateGated` owns its input before calling `egressRouteFilter`, ahead of nested writes or the reset in `writeUpdateBody`. Both forwarding rails pin or copy before replacing the base or queuing. The sent callback transfers already-stable bytes to its asynchronous consumer, and the RIB owns its retained references. |
| `ai/doors/bgp-engine.md` | Boundaries | door covering `internal/component/bgp/*`, `internal/core/bgp/events/events.go` | "The engine reaches plugin features only through what they register:" | agrees | Reactor names no filter plugin package; it matches `<plugin>:<filter>` refs declared in `ExportPolicy` and subscribes to the registered `bgp/filter-definition-changed` event |
| `docs/architecture/api/architecture.md` | RIB Ownership | anchored to `types/types.go`, `reactor/*`, `ribout_entry.go`, `update_text.go` | "**API programs own all RIB data and logic.** The engine is a minimal BGP speaker." | agrees | The engine holds no pre-policy route store; `bgp-rib` owns `ribOutEntry.PrePolicyAttrHandle` and replays it on refresh |
| `docs/architecture/api/commands.md` | Overview | `// Design:` of `cmd/update/update_text.go` and anchors of `reactor/*`, `rib_commands.go` | "Ze uses verb-first command paths with JSON or text encoding." | agrees | The authenticated `update-route` carrier returns the pinned pre-policy projection and source restrictions beside its existing held-receipt fence. No verb or authorisation is added. |
| `docs/architecture/api/update-syntax.md` | Overview | anchored to `types/types.go`, `reactor/*`, `cmd/update/update_text.go` | "Unified syntax for API commands and config files to send/receive BGP UPDATE messages." | agrees | No change to `update text`/`hex`/`b64`/`cursor` command grammar; replay provenance travels in `CommandContext.Meta` |
| `docs/architecture/plugin/plugin-system.md` | Cross-boundary value types | anchored to `reactor/forward_pool.go` | "A payload that crosses a plugin or component boundary is a self-contained value type." | agrees | The received-buffer hold is reactor-local. Only owned route input, encoding facts and source identity cross to the RIB, with equivalent JSON and DirectBridge values. |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-11-23 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Refresh is a live BGP session operation. Its new data fields do not alter offline plugin query or config validation. |
| `docs/architecture/route-types.md` | Overview | anchored to `types/types.go` | | silent | Covers general route type wrappers; does not speak to export policy evaluation, pre-policy Adj-RIB-Out storage, or watermark comparison |
| `docs/architecture/plugin/rib-storage-design.md` | Received source-policy provenance | `// Design:` of `event.go`, `rib.go`, `rib_structured.go`, `rib_commands.go`, `rib_selected_refresh*.go`; modified by this spec | "The sent inventory retains the epoch beside its received-owner receipt. Attribute grouping keeps different epochs separate." | agrees | Store sent and original views separately and group by the actual input, original MP field and route metadata along with source owner, path and session fences. |
| `docs/architecture/plugin/rib-storage-design.md` | Owner-excluded operational replay | `rib_resend_excluding_owner.go` (`capture`, `resendExcludedSent`) | "Auxiliary destinations replay immutable SENT attributes through bound markers and route requests" | departs | Keep the immutable sent command and owner-bound bracket. For fresh or other full policy runs, replay original export input from the same held revision. An opted-only stale run consumes sent attributes. Clarify the two inputs in this section. |
| `docs/guide/graceful-restart.md` | Readvertising a Stale Route | GR triggers `clear bgp rib out-excluding-owner` in `gr_consecutive.go` | "destinations replay immutable SENT attributes with bound Begin, route and End requests." | departs | Explain when an auxiliary destination reevaluates the original route and when opted stale filters consume its sent version. Preserve source exclusion and the captured recipient bracket. |
| `docs/guide/command-reference.md` | RIB Commands | operator entry for `clear bgp rib out-excluding-owner` | "auxiliary destinations use retained SENT attributes." | departs | Clarify that auxiliary output is scoped to the held sent revision. Current full policy reads original input, and the opted-only pass reads sent attributes. Command grammar, destination counts and endpoint fencing stay as documented. |
| `docs/architecture/api/json-format.md` | Structure | `// Design:` of `format/text_update.go` and anchored to `event.go`; modified by this spec | "Full-format raw bytes are inside `bgp.raw`, alongside `bgp.update`." | agrees | The four new sent fields belong inside `bgp.raw`. Policy metadata continues in `bgp.route-meta`. For accountable announcements rail and width are explicit. The MP field is present for original MP sections even with a zero-length hop. An identical packed block can be omitted independently of either field. |
| `docs/architecture/api/text-coverage.md` | Message Type Coverage | anchored to `format/text_update.go` | | silent | Tracks text-encoding field coverage; pre-policy attributes are added only to `format=full` JSON and structured `RawMessage` |
| `docs/architecture/api/text-parser.md` | Current Parser | anchored to `format/text_update.go` | | silent | Covers text-format line parsing; does not govern `format=full` JSON `bgp.raw` fields or export policy reconciliation |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | `// Design:` of `forward_rs.go` and anchored to `reactor/*`, `format/text_update.go` | "Both forwarding rails key body reuse on effective opaque-attribute treatment, not on a plugin or peer role." | agrees | Keep existing per-destination materialized-body sharing. Keep the cache-hit builder free of a new attribute scan or copy. Share the original source section and perform any required comparison at the sent-event boundary against the final emitted attributes. The RIB retains the input after successful delivery. The final writer’s ownership table keeps its compact key. |
| `docs/architecture/buffer-architecture.md` | When a copy is deliberate | `// Design:` of `reactor_api_forward.go` and anchored to `format/text_update.go`, `session_write.go`; modified by this spec | "A copy on the wire path MUST match one of the triggers below. A copy that fits none of them is a defect until this table names the new trigger." | agrees | `s.writeBuf` must be copied or projected into owned immutable storage before `egressRouteFilter` or another write. Forwarding can retain immutable source input before queuing. Deduplicating the packed block after a successful write saves long-lived RIB storage. |
| `docs/architecture/behavior/fsm-established.md` | TL;DR | anchored to `session_write.go`, `rib.go` | | silent | Covers Established-state FSM event transitions; this spec does not alter FSM states or transitions |
| `docs/architecture/behavior/fsm.md` | TL;DR (Read This First) | anchored to `session_write.go`, `reactor_notify.go`, `reactor_api.go` | | silent | Covers BGP FSM state machine transitions; no FSM transition changes |
| `docs/architecture/behavior/peer-lifecycle.md` | TL;DR | anchored to `session_write.go`, `reactor_notify.go`, `reactor_api_batch.go`, `reactor_api.go`, `peer_settings_apply.go` | "A peer outlives its sessions, so the `Peer` also carries the two counters that fence its forwarded routes across them." | agrees | Export generation and watermark live on `Peer` across sessions, and `peerSettingsEqual`/`peerSettingsSwapPlan` preserve hot-swap vs restart lifecycle semantics |
| `docs/architecture/congestion-industry.md` | Sources | anchored to `session_write.go` | | silent | Surveys industry congestion handling; does not speak to export policy refresh or watermark comparison |
| `docs/architecture/edge-cases/extended-message.md` | TL;DR | anchored to `session_write.go` | | silent | Covers RFC 8654 65535-octet message limits; this spec preserves existing message sizing and splitting |
| `docs/architecture/forward-congestion-pool.md` | Buffer Ownership: Zero-Copy with Copy-on-Modify | `forward_body.go` (`ownOverflowBodies`), `forward_pool.go` (`dispatchOverflow`, `requeueForwardHold`) | "Ordinary asynchronous forwarding copies UPDATE bodies that move into overflow, including unmodified bodies." | agrees | Keep the current copy of final bodies, including its heap fallback, and detach original input from any evictable cache backing before parking or overflow. A projection already independently owned is shared. A borrowed bound-stage input lives through the joined operation. |
| `docs/architecture/route-selection.md` | Overview | anchored to `session_write.go`, `forward_rs.go`, `rib.go`, `rib_commands.go` | | silent | Covers Loc-RIB best-path selection; this spec changes Adj-RIB-Out refresh input and export policy reconciliation, not best-path selection |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | `// Design:` of `internal/le/interoplab/bgp/checkers.go` and anchored to `session_write.go` | "A scenario directory carries only declarative inputs its runner reads: `ze.conf` plus the peer configuration and argument files that topology needs. Assertions never live there. They are typed Go checkers under `internal/le/interoplab/`: BGP builds its registry from `scenarioOperations` in `internal/le/interoplab/bgp/checkers.go`" | agrees | The new `test/interop/scenarios/bgp-route-refresh-prepend-frr/` directory carries only declarative Ze and FRR config files, and its assertions live in a typed Go checker registered in `internal/le/interoplab/bgp/checkers.go` so `Discover` joins scenario and checker cleanly |
| `docs/architecture/update-building.md` | TL;DR (Read This First) | anchored to `session_write.go`, `reactor_api_forward.go`, `reactor_notify.go`, `reactor_api_batch.go`, `rib_replay.go`, `rib_commands.go` | | silent | Covers low-level UPDATE wire section construction; this spec reuses existing builders and splitters unchanged |
| `docs/architecture/wire/messages.md` | TL;DR (Read This First) | anchored to `session_write.go` | | silent | Documents RFC 4271 message header and type byte layouts; wire framing is unchanged |
| `docs/architecture/wire/mp-nlri-ordering.md` | Key Insight | anchored to `session_write.go` | | silent | Covers RFC 7606 Section 5.1 MP attribute ordering; preserved by `writeOrdinaryUpdateBody` |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | anchored to `session_write.go`, `reactor_api.go` | "SAFI 72 prefixes **each** address with an eight-octet zero RD, giving 12, 24, or 48 octets." | agrees | The length-bearing original MP field carries all octets, preserving both RDs in a two-address LS-VPN next hop. |
| `docs/architecture/bgp/egress-attribute-rules.md` | How provenance is established | anchored to `reactor_api_forward.go`, `forward_rs.go`, `reactor_notify.go`, `stale_readvertise_chain.go` | "Both forward rails relay an UPDATE another speaker sent, after import policy has had a chance to rewrite it." | agrees | The source for `payloadMED`, `payloadHasLocalPref` and `payloadNextHop` on a received replay is the original received section. Share `applyFactsMED`, `applyFactsLocalPref` and `applyEgressNextHopIntent` with normal general/RS forwarding, including raw-override comparison and trailing `next-hop:auto`. Announce policy sees the originator's chosen attributes. Dispatch to each producer also preserves its AS-path intent and destination encoding. |
| `docs/architecture/bgp/fanout-dedup.md` | The decisions | anchored to `reactor_api_forward.go` | | silent | Covers per-policy-group forward materialization deduplication; unaffected by carrying pre-policy input on sent events |
| `docs/architecture/encoding-context.md` | TL;DR (Read This First) | anchored to `reactor_api_forward.go` | | silent | Covers `ContextID` zero-copy equivalence; pre-policy ASN4 provenance complements encoding context without altering `ContextID` |
| `docs/architecture/meta/role.md` | Keys Set | anchored to `reactor_api_forward.go`, `reactor_notify.go` | | silent | Documents RFC 9234 OTC `src-role` route metadata; unchanged |
| `docs/architecture/exabgp-bridge.md` | The bridge translates in two directions | anchored to `reactor_notify.go` | | silent | Covers `ze exabgp plugin` bridge and `base64` wire stream; additive `format=full` JSON sent fields do not alter the ExaBGP bridge |
| `docs/architecture/mrt.md` | Packages | anchored to `reactor_notify.go` | | silent | Covers MRT table/message dumping; unaffected by Adj-RIB-Out pre-policy storage |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | `// Design:` of `rib_replay.go` and anchored to `reactor_api_batch.go`, `ribout_entry.go`, `rib_structured.go`, `update_text.go` | "Config-static advertisements are retained in Adj-RIB-Out with their origin flag. A ROUTE-REFRESH includes them, subject to the current outbound policy, just like other routes of the requested family (RFC 2918 Section 4)." | agrees | The grouped and individual paths select the same input projection. Include original MP bytes, source framing, producer, ASN width, policy metadata and ownership distinctions in the group key. Share a pure attribute decode only when its own inputs match. |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | `rib_replay.go`, sent handlers and `ribout_entry.go` | "No generic metadata map is created or cloned for an ordinary forward, no attributes are copied, and no second route inventory is created." | departs | Keep one inventory and avoid a metadata map for empty policy input. Accountable forwards may need owned input bytes before a borrow expires, and a nonempty policy snapshot or distinct pooled input may survive the send. Equal input reuses the sent reference. These costs are shared per source section or distinct block where possible. |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | grouping in `collectGroupedRibOutRoutesFiltered` | "where M is the number of distinct attribute sets" | departs | Batch only compatible replay inputs. Equal attributes can produce multiple groups when their original MP fields, policy metadata, producing rails or ownership constraints differ. In the worst case every route has a distinct group. The published timing describes the earlier workload. |
| `docs/architecture/wire/capabilities.md` | TL;DR (Read This First) | anchored to `reactor_api_batch.go` | | silent | Documents BGP OPEN capability wire layouts; no capability encoding changes |
| `docs/architecture/wire/rfc7606-relay-shape.md` | The requirement | anchored to `reactor_api_batch.go` | | silent | Covers RFC 7606 Section 5.1 single-NLRI-field relay splitting; preserved unchanged |
| `docs/architecture/api/text-format.md` | Current Format | anchored to `reactor_api.go` | | silent | Documents human-readable text event format; pre-policy fields apply to `format=full` JSON and structured events |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | anchored to `reactor_api.go` | "Config transactions use the same `(namespace, event-type)` pub/sub backbone as all other cross-component coordination (interface events, RIB changes, BGP events)." | agrees | Filter plugins apply config through the existing transaction protocol (`ConfigTx`) and emit `bgp/filter-definition-changed` over the shared event bus when a definition actually changes |
| `docs/architecture/config/apply-ordering.md` | The requirement | anchored to `peer_settings_apply.go` | | silent | Covers multi-component config apply dependency tiers; reload apply order is unchanged |
| `docs/architecture/config/syntax.md` | TL;DR (Read This First) | anchored to `filterapi/policy.go` | | silent | Covers YANG configuration block syntax; no config syntax changes |
| `docs/architecture/rib-transition.md` | Executive Summary | anchored to `filterapi/policy.go`, `rib.go`, `rib_selected_refresh.go` | | silent | Historical overview of moving RIB storage out of the engine into `bgp-rib`; this spec stays within that split by storing pre-policy attributes in `bgp-rib` |
| `docs/architecture/pool-architecture.md` | Intern (Deduplicate and Store) | `// Design:` of `ribout_entry.go`; modified by this spec | "Intern stores data with deduplication." | agrees | Only distinct nonempty packed input needs a second pooled block. A distinct empty input has an explicit marker. Original MP data, metadata and producer identity have independent lifetimes. |
| `ai/doors/bgp-plugins.md` | Boundaries | door covering `plugins/rib/*`, `plugins/cmd/update/*`, `plugins/filter_*` | "Reach the engine through the bus, DirectBridge or a text command, never a plain call into `reactor` or another component." | agrees | `bgp-rib` receives pre-policy bytes over sent events and returns provenance over `update-route` metadata; filter plugins notify the reactor via `EmitEvent` |
| `docs/architecture/decisions/001-pull-model-metrics.md` | The Question | anchored to `rib.go` | | silent | Covers Prometheus pull-model metrics architecture; no new metrics architecture introduced |
| `docs/architecture/doctor-and-health-checks.md` | BGP policy absences in the supplied configuration | anchored to `rib.go` | | silent | Covers `ze doctor` check registration; no doctor checks added or changed |
| `docs/architecture/rib/forward-handle.md` | The decisions | anchored to `rib.go`, `rib_structured.go` | | silent | Covers lazy-copy `ribForwardHandle` for received state trackers; Adj-RIB-Out uses `pool.RibOut` handles |
| `docs/architecture/bgp/as112-coordination.md` | The layering rule | anchored to `cmd/update/update_text.go` | | silent | Covers AS112 service coordination; unrelated to BGP export-policy refresh |
| `docs/architecture/wire/nlri-evpn.md` | Common Header | anchored to `cmd/update/update_text.go` | | silent | Covers EVPN NLRI wire layout; this spec is family-agnostic |
| `docs/architecture/meta/filter-community.md` | Keys Set | anchored to `filter_community/filter_community.go` | | silent | Documents community filter route metadata keys; emitting `bgp/filter-definition-changed` adds no route metadata key to `filter_community` |
| `docs/architecture/bgp/filter-irr.md` | The decisions | `// Design:` and anchor of `filter_irr/config_tx.go` | "A commit reaches the filter through the reload pair, not through `OnConfigure`." | agrees | `filter_irr` emits `bgp:filter-definition-changed` after `ConfigTx` apply or stored-list refresh changes a definition, preserving its reload and store-reader contract |
| `docs/architecture/irr-owner.md` | Where it sits | anchored to `internal/component/bgp/plugins/filter_irr/register.go` | | silent | Covers the `irr` owner plugin, stored datasets, and `irr/dataset-stored` / `irr/interest-changed` notices; adding `{Message: "bgp:filter-definition-changed"}` to `filter_irr`'s `Sends` does not alter IRR owner storage or notices |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | anchored to `internal/le/interoplab/bgp/checkers.go` | | silent | Covers RFC 4552 OSPFv3 IPsec AH/ESP authentication; anchored only because `checkers.go` sits in the interop harness, unrelated to BGP export-policy refresh or FRR route-refresh interop |
| `ai/doors/le-tooling.md` | Where it sits | door covering `test/plugin/*.ci`, `test/reload/*.ci` | "Functional `.ci` files live under `test/<suite>/` and run through `./le test <suite>` on the functional runner" | agrees | New `.ci` tests live under `test/plugin/` and `test/reload/` and follow the functional runner contract |
| `docs/plugin-development/handlers.md` | EmitEvent | modified by this spec | "Pushes an event into the engine's delivery pipeline for plugin-to-plugin communication." | agrees | Documents that a filter plugin whose internal definitions change at runtime emits `bgp/filter-definition-changed` via `EmitEvent` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | No kernel/VPP data-plane configuration or commit validation rule is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | No backend mismatch verdict is altered |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | No VPP firewall verifier or YANG backend annotation is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | No data-plane selector or backend registration name is touched |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | Refresh and whole-chain stale runs evaluate the export filter chain (including built-in `next-hop:*` steps) over pre-policy attributes without adding any session-level next-hop knob |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs")." | agrees | Both next-hop authoring forms remain untouched and evaluate once per refresh over pre-policy attributes |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Built-in `next-hop:*` steps remain compiled in `policychain.Chain`, compared by `Policy.SameDecisions` in `peerSettingsEqual` and `peerSettingsSwapPlan` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Rebuild the original legacy attribute 3 and original family-specific MP_REACH next-hop field before comparing a raw UPDATE replacement. The received transformer compares the actual bytes, including both IPv6 addresses or a VPN RD, before deciding whether trailing auto still applies. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load")." | agrees | The input extension retains each MP next-hop length and all octets along with its family and the separate legacy field. Normal policy semantics still govern either family and existing import restrictions remain. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Dispatch held received routes through the shared received transformer with source/destination facts and original next-hop baselines. Trailing `auto` can then act on forwarded routes. The announce gate retains the originator's chosen next hop unless export policy explicitly changes it. |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | `peerSettingsEqual` and `peerSettingsSwapPlan` compare `Policy.Implied()` beside `SameDecisions` without altering the implied-filter seam |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | No daemon startup refusal or service-disable change is introduced; reload transaction refusal semantics remain intact |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | No kernel/VPP startup or commit gate behavior is altered |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | `bgp:filter-definition-changed` uses the existing dynamic `emit-event` operation (`bus_op_gate.go`), requires `{Message: "bgp:filter-definition-changed"}` in both `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends` for every emitting plugin so the compiled bus profile authorizes it, and validates declared `<plugin>:<filter>` refs against each peer's `ExportPolicy` |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Pre-policy attributes travel on existing lossless sent event delivery with no drop-on-full behavior |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | No change to `| implied` config rendering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | `bgp:filter-definition-changed` registers through `events.RegisterEventType`, and every emitting filter plugin (the 5 in-tree `filter-update` plugins in both `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends`, plus third-party filter plugins in Stage 1 `sdk.Registration.Sends`) declares `{Message: "bgp:filter-definition-changed"}` so `bus_op_gate.go` authorizes `emit-event` by default |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | No change to `send > to` bus routing semantics |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | No change to `receive > from` bus filtering |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | No change to bus allow-list enforcement |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | No change to bus filter compilation or disagreement refusal |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | No exclusive-role arbitration added on the bus |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | No change to bus defaults display |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | No CLI command path or pipe grammar is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-20 | "A command may override any generic pipe operation that acts on its data, as long as the answer keeps the generic's data format: every data operator of the catalog is overridable, each held to its generic's answer shape; a format, paging, `save` and `log` are the data format or its display, and stay the generic's. In Thomas's words: "I believe it should be possible to overwrite more command as long as their data format is not changed."" | agrees | No command pipe overrides are added or changed |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-23 | "A pipe operation works on the answer of the command before it. It may narrow the answer, extend it, transform it, or deliver it somewhere, such as saving it to a file. It never changes what the command does" | agrees | No pipe operations are altered |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | New `bgp-route-refresh-prepend-frr` scenario declares no unrelated kernel capabilities |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | Preserves `announceFacts.flowSpecRedirectNextHop` and Simpson opt-in gating unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | No change to ExaBGP wrapper endpoint architecture |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's positional wire grammar (`upd <flags> <local-as> <remote-as> <conn-id> <peer> <local> <router-id> <extra-addpath> <n>:<b64-body>`, zero key names, `-` for absent metadata tokens, `0:` for an empty body) over pooled `WriteBatchFrame` `MuxConn` batching while keeping low-frequency control/session events as JSON; `ze exabgp plugin` renders hot IPv4/IPv6 unicast UPDATEs directly into a `[]byte` buffer from wire bytes and falls back to the wire-backed `Event` renderer for non-unicast families and error cases" | agrees | ExaBGP keeps its positional base64 UPDATE grammar. The RIB receives the extra pre-policy attributes through full JSON events or the in-process `RawMessage`. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A peer sends ROUTE-REFRESH (or stale replay / manual resend runs). The RIB selects its held route and returns the full replay input described above on the existing `update-route` request, scoped to the destination and sent receipt.
- A config reload reaching `peerSettingsEqual`, `peerSettingsSwapPlan`, and `applyHotSwappableSettingsWithGraphDiff`.
- A filter plugin's `OnConfigApply` (or external data refresh) emitting `bgp/filter-definition-changed` via `EmitEvent`.
- An explicit raw diagnostic write (`Session.SendRawMessage` -> `writeUpdateBody(body, true)`).

### Transformation Path
1. Own the originated input before `egressRouteFilter` can overwrite `s.writeBuf`. Pin or own the received input before both forward rails run policy, replace the base or dispatch work. Preserve it through split writes, transferring stable event data only for successful advertised routes.
2. Both sent consumers keep the rail, input ASN width, any original MP field and nonempty registered policy facts independently of attribute equality. Equal non-MP input reuses the entry’s sent reference with no second `Intern` or `AddRef`. A distinct nonempty input owns a second reference. An empty input needs only its presence state. Preserve the correct byte projection in both structured and full JSON storage and release unique references on replacement, removal or purge.
3. Both refresh paths and grouped resend select the original per-route input for whole policy evaluation. Display, abort recovery, withdrawals and the opted-only stale pass take the sent projection. Group boundaries respect original next hops, metadata, path identities and receipts. Only the attribute decode may be reused independently across groups. For an owner-excluded auxiliary request the group carries both views of the same receipt: fresh/whole-chain evaluation uses the original and opted-only stale uses sent. Do not infer replay semantics from the address, caller-supplied `replay` flag or presence of an immutable hex group.
4. Pass that input intact across `update-route`. Validate forward source identity, path framing, destination scope and expected receipt at dispatch and at the existing wire admission boundary.
5. The originating writer evaluates its prepared body under current policy. The received-route path shares the general/RS per-destination evaluation, including received vs policy-authored attributes, implicit next-hop handling, AS_PATH editing and width conversion. Write its finished bytes once through the prefiltered writer. A current policy denial withdraws only a still-held matching receipt.
6. On whole-chain stale evaluation, share the appropriate producer's facts and transformation with the stale scheduler: ordinary members once, opted members last, and existing final-judge/RPKI ordering. Supply the genuine source session and original export metadata to forwarded policy, plus the current stale level. The opted-only pass keeps its sent input. The prefiltered write under `writeMu` checks `owner.exportGeneration` against the current peer generation and re-decides outside the lock on mismatch, up to eight attempts.
7. On config reload, `peerSettingsEqual` and `peerSettingsSwapPlan` compare `ImportPolicy` and `ExportPolicy` via `Policy.SameDecisions` (and `Implied()`), so a no-op rebuild never flags a change or moves the watermark. Each emitting filter plugin declares `{Message: "bgp:filter-definition-changed"}` in both compiled `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends` (satisfying `bus_op_gate.go`), and when it changes a definition and emits `bgp:filter-definition-changed` with `{"refs":["<plugin>:<filter>", ...]}`, the reactor raises `peer.noteExportPolicyChangeLocked()` for each peer whose `ExportPolicy.NamesExternalFilter(plugin, filter)` holds.
8. Explicit raw writes (`raw == true`) skip `Session.noteExportWrite` in `writeUpdateBody`, leaving `exportPolicyFrom` untouched.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine to RIB (sent event) | Owned structured `RawMessage` and matching `format=full` JSON `bgp.raw` fields as specified above | Pending `TestSentEventCarriesPrePolicyAttributes`, `TestPrePolicyInputSurvivesWriterReuse` and `TestRefreshOriginalMPNextHop` |
| RIB to engine (`update-route`) | Per-route or grouped original packed input, rail, width, original MP field, policy metadata and stored receipt restrictions in `CommandContext.Meta` | Pending `TestRefreshReplaysPrePolicyAttributes`, `TestRefreshForwardedRouteKeepsRailOrder` and `TestRefreshOriginalMPNextHop` |
| Filter plugin to engine | `EmitEvent` (`bgp:filter-definition-changed`) declared in `Sends` (`registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends`) with JSON payload `{"refs":["<plugin>:<filter>", ...]}` over DirectBridge and external RPC | No: proven by `TestFilterDefinitionEventRaisesWatermark` |
| Reactor to filter member | Existing `filter-update` RPC / DirectBridge slot, unchanged | Yes: `runLibraryChain` |

### Changed-Wire Census

**Search evidence:** scope `internal`, `pkg`, `test`. Terms: `raw-attributes`, `appendRawSectionsJSON`, `parseRawFields`, `GetRawAttributesHex`, `RawAttributes`, `handleSent`, `handleSentStructured`, `SentOwnerMessageMeta`, `EmitEvent`, `EventUpdate`, `busMsgDynamicEmit`. Controls: `format/text_update.go::appendRawSectionsJSON` (JSON writer), `event.go::parseRawFields` (JSON reader), `server/events.go::onMessageSent` (dispatch), `plugins/rib/rib.go::handleSent` and `rib_structured.go::handleSentStructured` (RIB consumers), `plugins/cmd/update/update_text.go` (`SentOwnerMessageMeta` parser), `internal/component/plugin/server/bus_op_gate.go` (`emit-event` `Sends` gate).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Sent event `raw.pre-policy-attributes`, `raw.pre-policy-rail`, `raw.pre-policy-asn4`, `raw.pre-policy-mp-next-hop` and existing `bgp.route-meta` (JSON `format=full` and `RawMessage`) | writer | `internal/component/bgp/reactor/session_write.go`: `writeUpdateGated`, `writeUpdateBody`; `reactor_api_forward.go`: `forwardUpdateCore`; `forward_rs.go`: `reactorForwardRS`; `reactor_notify.go`: `onMessageReceived`; `format/text_update.go`: `appendRawSectionsJSON`; `server/events.go`: `onMessageSent`, `getStructuredEvent` | Existing sent paths publish only final emitted attributes (`AttrsWire` / `raw.attributes`) | Acquire the immutable per-route input before policy/reuse/dispatch. Publish the pinned fields only with actual successful sent announcements, on both transports. |
| Sent event `raw.pre-policy-attributes`, `raw.pre-policy-rail`, `raw.pre-policy-asn4`, `raw.pre-policy-mp-next-hop` and existing `bgp.route-meta` (JSON `format=full` and `RawMessage`) | reader | `internal/component/bgp/event.go`: `parseRawFields`; `internal/component/bgp/plugins/rib/rib.go`: `handleSent`; `rib_structured.go`: `handleSentStructured`, `storeSentEntries`; third-party `format=full` plugins | Existing readers decode only `raw.attributes` / `AttrsWire` | JSON and structured readers preserve presence including false ASN4, distinct empty attributes and original zero-length MP next hop. They retain the source projection independently of the sent view. Older readers ignore additive fields. |
| Sent event `raw.attributes` | writer | `internal/component/bgp/format/text_update.go`: `appendRawSectionsJSON` (`"attributes"`) | Writes packed sent attributes with MP_REACH/MP_UNREACH excluded | Preserve exact sent-attribute bytes and meaning |
| Sent event `raw.attributes` | reader | `internal/component/bgp/event.go`: `parseRawFields`; `plugins/rib/rib.go`: `handleSent`; `plugins/adj_rib_in/`; third-party plugins | Reads sent attributes for `ribOut` show/withdraw/suppression | Preserve unchanged |
| Replay `update-route` metadata `pre-policy-rail`, `pre-policy-asn4`, `pre-policy-attributes`, `pre-policy-mp-next-hop`, `pre-policy-meta` | writer | `internal/component/bgp/plugins/rib/rib_commands.go`: `sendRoutes`; `rib_replay.go`: `resendRoutesWithCursor`, `replayRoutesWithCursorContext`; `rib_selected_refresh_configured.go`: `sendConfiguredRefreshRoute`; `rib_resend_excluding_owner.go`: `resendExcludedSent` | Existing replay callers pass `metaKeyReplay` and `SentOwnerMessageMeta` in `Meta` | Per route or homogeneous group, send the full packed input, producer, width, original MP field/metadata and stored source identity/framing under the expected sent receipt. The auxiliary command keeps its self-contained sent hex and includes the original view in the same bound route request. Its Begin/End markers, deadline and destination result counts keep their current meaning. Cursor deltas cannot stand in for the opaque input. |
| Replay `update-route` metadata `pre-policy-rail`, `pre-policy-asn4`, `pre-policy-attributes`, `pre-policy-mp-next-hop`, `pre-policy-meta` | reader | `internal/component/bgp/plugins/cmd/update/update_text.go`: replay metadata decoder into `bgptypes.NLRIBatch` | Existing parser reads `SentOwnerMessageMeta` and `stale` from `CommandContext.Meta` | Validate the original input fields and both source/destination scope. Dispatch a held received route to general/RS forwarding. Never select originate as a fallback for missing or invalid received provenance. |
| Filter definition-changed event (`bgp:filter-definition-changed`) | writer | `internal/component/bgp/plugins/filter_community/{register.go,filter_community.go}`, `filter_family/{register.go,filter_family.go,config_tx.go}`, `filter_irr/{register.go,filter_irr.go,config_tx.go}`, `filter_modify/{register.go,filter_modify.go,config_tx.go}`, `filter_remove_private_as/{register.go,filter_remove_private_as.go,config_tx.go}`; any third-party external filter plugin via Stage 1 `Sends` + `sdk.Plugin.EmitEvent` | Existing filter plugins install new definitions in `ConfigTx` without declaring `Sends` or notifying the reactor | New: declared in `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends`, emitted after a real definition change with `{"refs":["<plugin>:<filter>", ...]}` |
| Filter definition-changed event (`bgp:filter-definition-changed`) | reader | `internal/component/bgp/reactor/reactor_filter_events.go`: reactor subscriber | New subscriber on `bgpevents.Namespace` / `bgpevents.EventFilterDefinitionChanged` | New: validates `<plugin>:<filter>` against each peer's `ExportPolicy.NamesExternalFilter` and calls `noteExportPolicyChangeLocked` |
| BGP UPDATE to a peer | writer | `internal/component/bgp/reactor/session_write.go`: `writeUpdateGated`, `writeUpdateBody`; `reactor_api_batch.go`: `sendBatchUpdate`, `sendStaleReadvertiseUnit`, `forwardUpdateSection`, `reactorForwardRSSectionResult` | Existing refresh path writes double-prepended AS_PATH and suppresses denied held routes | Emit the current producer's single-pass final bytes on permitted routes, or the held route's ownership-fenced withdrawal on policy denial. |
| BGP UPDATE to a peer | reader | External BGP peer UPDATE receiver, including FRR in `bgp-route-refresh-prepend-frr` | Receives BGP announcements and withdrawals over TCP | Preserve RFC 4271/2918/7313 framing; peer observes single-pass attributes and withdrawals of denied routes |

### Integration Points
- `writeUpdateGated` owns the input before any filter or reuse; `forwardUpdateSection` and `reactorForwardRSSectionResult` acquire it from the original section and pass it with the queued obligation.
- Both RIB consumers retain section-specific original input and sent view; refresh, grouped replay and configured replay select the former and return it to the authenticated reactor.
- The dispatcher selects the local gate or the shared received-route transformation. Whole-chain stale uses that producer with its stale ordering, retaining the pre-write generation fence.
- `reactor_api.go::peerSettingsEqual`, `peer_settings_apply.go::peerSettingsSwapPlan` - compare policies semantically via `Policy.SameDecisions` (and `Implied()`).
- `reactor_filter_events.go` + `internal/core/bgp/events/events.go` - register and subscribe to `bgp/filter-definition-changed`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Locally originated input uses the originate gate. Forwarded input uses the source-aware general/route-server transformation and its prefiltered write |
| No unintended coupling (components stay isolated) | Yes | The RIB stores opaque route input. The reactor owns the sender checks, destination facts, policy evaluation and final write |
| No duplicated functionality (extends existing, does not recreate) | Yes | Extends `pool.RibOut`, `appendRawSectionsJSON`, `CommandContext.Meta`, `EmitEvent`, `Policy.SameDecisions`, and `noteExportPolicyChangeLocked` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Retain immutable source buffers where possible and share identical packed blocks in the RIB. The reused announce buffer needs a projection acquired before filtering |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | `bgp/filter-definition-changed` registers through `events.RegisterEventType`, and any internal or external filter plugin opts in by emitting it over `EmitEvent` |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/component/bgp/reactor/`, `policychain/`, `filterapi/` for hardcoded filter names (such as `prepend` or `filter-modify`): zero added; reactor matches only `<plugin>:<filter>` refs declared in each peer's `ExportPolicy` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The original route is available before its producer releases or overwrites it | `writeUpdateGated` encodes into `s.writeBuf` before `egressRouteFilter`. Each forward producer owns or borrows its received section before dispatch | A reference acquired later can point at new data. Acquire ownership before the first reuse or hand-off | `TestPrePolicyInputSurvivesWriterReuse` | unvalidated |
| A-2 | A stateless export chain run once over pre-policy bytes reproduces the first send when policy is unchanged | `policychain` compiles immutable chains | A stateful external filter may legitimately answer differently per RFC 2918 | `test/plugin/route-refresh-export-prepend.ci` | unvalidated |
| A-3 | Incremental memory depends on held entries, distinct input bytes, original MP fields, nonempty policy snapshots and in-flight source ownership. Equal packed input and nil policy metadata avoid a second pool reference and a metadata allocation. | `handleSentStructured`, `storeSentEntries`, `Pool.Intern`, `forward_pool.go` | Frequent distinct edits or deep queues increase retained bytes, and finer replay groups can increase command count. | Inspect refs and empty/nonempty snapshots through both readers. Compare `BenchmarkFanoutFloor` and `BenchmarkFanoutDedup` with `-benchmem` on the same toolchain and workload. Measure the sent consumer separately with `BenchmarkRefreshInputStorage` and record the before/after live refs and bytes; reactor fan-out figures do not measure retained RIB bytes. | unvalidated |
| A-4 | A live `SentOwnerMessage` receipt from the current session proves the peer holds the route | `adjOutExpected` in `session_ownership.go` | Without the fence a withdrawal would fire for an unheld or replaced route; `adjOutWrite.allow` drops unheld or foreign-owned keys | `TestOrdinaryRefreshDenialWithdrawsHeldRoute`, `TestStaleDenialOnNewSessionSendsNothing` | unvalidated |
| A-5 | `Policy.SameDecisions` already compares compiled in-process `match` conditions and their resolved policy instances | `policychain/chain.go:333` (`Chain.SameDecisions`) and `filterapi/policy.go:191` | If any in-process evaluator hides mutable state outside `config`/`resolved`, `SameDecisions` misses it | `TestNoOpReloadKeepsExportWatermark`, `TestDefinitionChangeRaisesWatermark` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A received replay is mistaken for an announcement, or an emitted next hop for the received next hop | A peer sees leaked MED/LOCAL_PREF, wrong next hop or a changed AS_PATH on an otherwise identical refresh | Reuse the single-destination forwarding transformation with original route data and exact receipt. Check legacy and MP, source/destination widths, iBGP, ordinary eBGP and route server |
| R-2 | A third-party external filter plugin does not emit `bgp/filter-definition-changed` | Its stale routes keep prior judgments until next config reload or refresh | Documented contract in `docs/plugin-development/handlers.md` and `docs/architecture/api/process-protocol.md`; failure mode is stale judgment on that plugin's own edit, never a policy bypass |
| R-3 | Sustained reload storm causes unbounded re-decision loop in `sendStaleReadvertiseUnit` | Repeated `errExportGenerationChanged` retries on one unit | Cap retries at 8 attempts; on exhaustion log a warning and withhold the unit fail-closed |
| R-4 | An overwrite, withdrawal or purge leaks a distinct input or releases a shared sent handle twice. | Held output becomes unreadable or pool references remain above baseline after churn. | Check one owning reference for equal bytes, two for distinct nonempty blocks, no extra reference for an empty input, and release back to baseline on all retirement paths. |
| R-5 | Ordinary refresh withdrawal (AC-7) accidentally removes a replacement route installed concurrently | Ownership unit test withdraws wrong route | Synthesized withdrawal carries the same `s.sentForward` (`adjOutExpected` / `ownRouteWithdrawal`) fence so `adjOutWrite.allow` spares any newer or foreign owner |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A peer sees wrong attributes on refresh, or a withdrawal of a route it should keep, or `pool.RibOut` leaks slots on route churn. Live non-refresh forwarding paths keep their existing wire output |
| How is it reverted? | Single commit revert per phase; no persistent state or YANG schema change |
| Who else touches this path? | `plan/release/fixes/spec-bgp-export-policy-reload-readvertise.md` (skeleton) re-runs the chain over advertised routes and needs these pre-policy attributes, so it depends on this spec. `plan/release/fixes/spec-rfc2545-readvertise-on-condition-flip.md` and `plan/release/fixes/spec-bgp-withdraw-only-exported-routes.md` touch `ribOut` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A peer sends ROUTE-REFRESH with export prepending active | → | Actual local or received first send, held RIB entry, legacy/configured refresh, scoped producer and final wire | `test/plugin/route-refresh-export-prepend.ci`, `TestRefreshForwardedRouteKeepsRailOrder` |
| GR asks for `out-excluding-owner` while held auxiliary routes have export edits | → | `capture` and `resendExcludedSent` → bound `update-route` → full or opted-only rail → held destination and End | `TestOwnerExcludedResendRegisteredKeepsSameAddressSibling`, proposed `TestOwnerExcludedReofferUsesCurrentExportInput`. Retain `test/plugin/llgr-readvertise-multipeer.ci` and `test/plugin/llgr-readvertise-multipeer-forked.ci` coverage. |
| A peer sends ROUTE-REFRESH after policy denies a held route | → | Both local and received refresh, held-receipt withdrawal synthesis, final `adjOut` admission | `test/plugin/route-refresh-export-denied.ci`, `TestOrdinaryRefreshDenialWithdrawsHeldRoute` |
| A reload that changes nothing on a peer with an in-process policy chain | → | `peerSettingsEqual`, `peerSettingsSwapPlan`, `applyHotSwappableSettingsWithGraphDiff` | `TestNoOpReloadKeepsExportWatermark` |
| An external filter plugin emits `bgp/filter-definition-changed` | → | `reactor_filter_events.go`, `Policy.NamesExternalFilter`, `noteExportPolicyChangeLocked` | `TestFilterDefinitionEventRaisesWatermark` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A route sent through an export prepend member, followed by any number of ROUTE-REFRESH messages with policy unchanged | Each refresh emits an UPDATE carrying the exact AS_PATH of the first send (single prepend, never doubled) | A stateful external member may answer differently: RFC 2918 Section 4 makes the current outbound policy authoritative |
| AC-2 | A ROUTE-REFRESH after the export policy changed (e.g., prepend count or community edit changed) | The re-advertised route carries the attributes the new chain produces from the stored pre-policy attributes | None |
| AC-3 | Compare identical, changed and empty non-MP input on structured and full JSON paths, including MP-only edits, multi-NLRI fan-out and absent or control-only metadata. | Equal input uses the sent handle without a second ref. Distinct nonempty input is interned once per block with one additional ref per entry. Empty input needs no extra handle. No policy snapshot or nested replay map is allocated for zero registered values. Preserve original MP bytes, present zero/false metadata, and sent display. Replacing and purging returns refs to baseline. | One required ownership copy before reuse may still be needed even when subsequent comparison proves byte equality. |
| AC-4 | Refresh the same locally originated and received routes on ordinary eBGP, iBGP and route-server sessions, including mixed ASN widths | The local gate preserves originated MED and implicit next-hop behavior. Received policy evaluates original MED, LOCAL_PREF, legacy/MP next-hop bytes and metadata. General/RS transformations reproduce first-send wire behavior with unchanged inputs, including typed versus raw edits, trailing auto and the applicable AS_PATH intent. A replay lacking a valid held/source fence writes nothing | A stateful member or changed current export inputs can legitimately produce a different verdict |
| AC-5 | A whole-chain stale pass after an export policy change, and an opted-only stale pass on the same entry | Whole-chain uses the producer's original route and source facts, ordinary members once and opted members last. Opted-only keeps the actual sent body. Both retain final judges, stale metadata and generation fences. Exercise the owner-excluded auxiliary command. Fresh and stale-without-an-opted-rail run full policy once from original input. Preserve each included owner/session, source epoch, sent receipt, family Begin/End, per-destination count and absence of readiness. A same-address successor cannot finish the bracket. | Ordinary targets still join their selected/configured refresh worker. |
| AC-6 | A whole-chain stale readvertise pass denies a route with a live receipt | The peer receives a withdrawal for that NLRI (building on HEAD's `decideStaleReadvertise` `staleWithdraw` branch, now evaluated over pre-policy input) | On a new session with no receipt, nothing is sent because the peer holds nothing; an opted-member `llgr-egress` suppress verdict keeps its meaning |
| AC-7 | An ordinary ROUTE-REFRESH without RFC 7313 denies a held route on either producer | The receipt-fenced denial sends a bare withdrawal for the held NLRI. A stale or foreign receipt cannot remove a replacement. For a configured reoffer, observe the wire withdrawal and one clean bound acknowledgement (`Announced=1`, `Withdrawn=0`) before the key settles. Missing, wrong-count, warning, failed or unconfirmed results cannot release End. | With RFC 7313, EoRR also removes un-refreshed routes |
| AC-8 | An external filter plugin (in-tree `filter-update` plugin or third-party process) changes a filter definition and emits `bgp/filter-definition-changed` | Each peer whose export policy names that `<plugin>:<filter>` raises its export generation and watermark so stale routes re-judge whole-chain on their next pass. The event alone starts no RIB scan and emits no UPDATE. Peers not naming it and unknown references leave watermarks unchanged | None |
| AC-9 | A config reload rebuilds an unchanged policy chain containing an in-process evaluator func (including after live traffic increments `refused`), followed by route output | `peerSettingsEqual` reports equal, `peerSettingsSwapPlan` reports no restart reason for policies, the export watermark stays unchanged, and subsequent routes continue to be advertised under the retained chain | Existing advertisements remain valid because policy did not change |
| AC-10 | A config reload adds, removes, reorders, or re-parameterizes a policy member, or changes the final | `peerSettingsEqual` detects the change and `applyHotSwappableSettingsWithGraphDiff` raises the export generation and watermark | None |
| AC-11 | A stale readvertise unit decided under generation G reaches `writeMu` after a reload advanced `exportGeneration` to G+1 | The pre-write generation check under `writeMu` refuses the old-chain write without emitting bytes, and `sendStaleReadvertiseUnit` re-decides outside `writeMu` under G+1 so TCP receives only what the new chain produces (or a withdrawal if G+1 denies it) | On a sustained reload storm exceeding the 8-attempt retry cap, the unit is withheld fail-closed and logged rather than spinning indefinitely |
| AC-12 | Explicit raw diagnostic injection (`Session.SendRawMessage` -> `writeUpdateBody(..., raw=true)`) writes a reachable UPDATE on a peer whose `exportGeneration > 0` | `writeUpdateBody` transmits the raw UPDATE while skipping `Session.noteExportWrite`, leaving `exportPolicyFrom` unchanged so existing stale routes do not spuriously re-judge | None |

*(Original AC-12 and AC-13 for D-6 `joinExportWriters` / `MaxUint64` are retired because HEAD already replaced that mechanism with lock-free atomic `noteExportPolicyChangeLocked`.)*

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | A peer operator runs a soft inbound reset against Ze with a prepend export policy | ROUTE-REFRESH -> `handleRefresh` -> pre-policy input -> export gate once -> UPDATE | `test/plugin/route-refresh-export-prepend.ci`, interop `bgp-route-refresh-prepend-frr` |
| 2 | An operator reloads an unchanged config | reload -> `peerSettingsEqual` (`Policy.SameDecisions`) -> no swap, no watermark move | `test/reload/export-policy-noop.ci` |
| 3 | An operator tightens an export filter so a held route is denied, then the peer sends ROUTE-REFRESH | reload → refresh → producer denial → scoped withdrawal → peer removes route | `test/plugin/route-refresh-export-denied.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestSentEventCarriesPrePolicyAttributes` | `internal/component/bgp/reactor/session_write_prepolicy_test.go` | A-1, AC-3: compare first-send input to structured and serialized full JSON data, including unchanged packed bytes, explicit false ASN width, distinct empty input, opaque attributes and preserved export metadata | |
| `TestPrePolicyInputSurvivesWriterReuse` | `internal/component/bgp/reactor/session_write_prepolicy_test.go` | Exercise both writeUpdateGated and the direct SendAnnounce entry. Trigger a filter-mediated nested write and same-buffer overwrite before the sent callback, then reuse the buffer again before deferred delivery. Split, reject or cancel queued forwarding; only actually sent routes retain the correct original input and every hold is released | |
| `TestRefreshForwardedRouteKeepsRailOrder` | `internal/component/bgp/reactor/session_write_prepolicy_test.go` | AC-4: compare actual first-send and refresh AS_PATH on general eBGP, iBGP and RS-client rails across two-/four-octet ASNs, with policy prepend, transparent RS and configured exceptions | |
| `TestOwnerExcludedResendRegisteredKeepsSameAddressSibling`, `TestOwnerExcludedResendDoesNotRebindLegacySuccessor`, `TestOwnerExcludedOrdinaryResendJoinsCapturedEnd` | `internal/component/bgp/plugins/rib/rib_resend_excluding_owner_test.go` | Retain the existing bracket, exclusion and failure oracles. Add distinct original/sent attributes on auxiliary input and inspect both values, receipt, stale level and source epoch on its bounded route request. Leave same-session readiness absent. | |
| Proposed `TestOwnerExcludedReofferUsesCurrentExportInput` | `internal/component/bgp/reactor/session_write_prepolicy_test.go` | Dispatch auxiliary-style bound command metadata through the actual gate. Compare final bytes on fresh, stale without an opted rail, opted-only stale and whole-chain stale. A changed prepend/denial distinguishes original input, double application and an accidental bypass. | |
| Extend `TestSelectedRefreshJoinsOnlyCurrentConfiguredOutput` with a wire assertion in `TestOrdinaryRefreshDenialWithdrawsHeldRoute` | `internal/component/bgp/plugins/rib/rib_selected_configured_refresh_test.go`, `internal/component/bgp/reactor/session_write_prepolicy_test.go` | Assert both the bare withdrawal for the exact held route and the clean one-key announce acknowledgment. Retain the unresolved cancellation oracle. A missing or uncertain completion blocks End, and an unrelated replacement remains present. | |
| Extend `TestOverflowItemSurvivesSafetyValveEviction`, `TestOverflowItemOwnsBytesWithoutAHandle`, `TestOverflowItemOwnsUpdateSections` | `internal/component/bgp/reactor/forward_overflow_own_bytes_test.go` | Use different original/sent attributes and metadata. Poison or recycle the original cache backing after overflow and replay-hold admission, check the final sent receipt's original input on completion, and check release on cancellation. Exercise raw body slices and reconstructed `message.Update` values, pool and heap fallback, and the point where the event acquires the right original section. | |
| `TestRefreshReceivedAttributeProvenance` | `internal/component/bgp/reactor/session_write_prepolicy_test.go` | AC-2/4: inspect final UPDATEs for received MED suppression vs locally set/changed MED, iBGP MED preservation, eBGP LOCAL_PREF removal including a policy override, and source-sensitive policy metadata. Compare local vs forwarded trailing auto, unchanged vs changed raw next hops and explicit next-hop choices on the real first and refresh paths | |
| `TestRefreshOriginalMPNextHop` | `internal/component/bgp/plugins/rib/rib_refresh_prepolicy_test.go` | AC-3/4: round trip full JSON and DirectBridge through RIB grouping and replay decoding. Compare complete input and emitted hop bytes across one-/two-address IPv6, VPN RD and valid zero-length forms. Exercise identical packed attributes with distinct original MP fields, a coexisting attribute 3, and malformed/truncated or absent required fields | |
| `TestOrdinaryRefreshDenialWithdrawsHeldRoute` | `internal/component/bgp/reactor/session_write_prepolicy_test.go` | AC-7: ordinary refresh denial withdraws held route and spares unheld or foreign-owned keys | |
| `TestRawWriteDoesNotRaiseExportWatermark` | `internal/component/bgp/reactor/session_write_prepolicy_test.go` | AC-12: `raw=true` reachable UPDATE leaves `exportPolicyFrom` unchanged when `exportGeneration > 0` | |
| `TestRefreshReplaysPrePolicyAttributes` | `internal/component/bgp/plugins/rib/rib_refresh_prepolicy_test.go` | AC-1/2/3 and R-4. Exercise both sent handlers, equal and distinct nonempty blocks, empty original versus a nonempty sent block, an all-MP input, and multiple prefixes sharing one section. Compare pool refs before/after replacement, withdrawal and purge. Check nil metadata for empty/control-only inputs, shared nonempty snapshots, separate groups for distinct metadata and correct sent display and replay. | |
| `BenchmarkRefreshInputStorage` | `internal/component/bgp/plugins/rib/rib_refresh_prepolicy_test.go` | Feed the same sent-event corpus to the baseline and changed consumer on one toolchain. Measure allocations/bytes per operation for no policy metadata and unchanged, changed and MP-only packed attributes, then repeat with nonempty metadata. Record entry count, extra live pool refs/bytes and their return after purge. A measured increase must be traceable to input ownership, pooling or metadata retention. | |
| `TestStaleRailReadsPrePolicyOnWholeRun` | `internal/component/bgp/reactor/stale_export_change_test.go` | AC-5: exercise local/received whole-chain runs with counted members, real source identity, raw override, next-hop auto and opted members last. Compare opted-only input to the prior sent UPDATE | |
| `TestStaleDenialWithdrawsHeldRoute` | `internal/component/bgp/reactor/stale_export_change_test.go` | AC-6: whole-chain denial over pre-policy input withdraws held route | |
| `TestStaleDenialOnNewSessionSendsNothing` | `internal/component/bgp/reactor/stale_export_change_test.go` | AC-6 survivor: new session with no receipt sends nothing | |
| `TestStaleWriteRecheckedUnderWriteMu` | `internal/component/bgp/reactor/stale_export_change_test.go` | AC-11: generation advance before `writeMu` suppresses old-chain write and re-decides under new chain (plus retry-cap fail-closed test) | |
| `TestNoOpReloadKeepsExportWatermark` | `internal/component/bgp/reactor/policy_reload_test.go` | AC-9: `peerSettingsEqual`, `peerSettingsSwapPlan`, and `applyHotSwappableSettingsWithGraphDiff` treat rebuilt unchanged chain (even with nonzero `refused`) as equal | |
| `TestDefinitionChangeRaisesWatermark` | `internal/component/bgp/reactor/policy_reload_test.go` | AC-10: add, remove, reorder, re-parameterize, or final change moves generation and watermark | |
| `TestFilterDefinitionEventRaisesWatermark` | `internal/component/bgp/reactor/policy_reload_test.go` | AC-8: `bgp/filter-definition-changed` raises watermark only for peers whose export chain names `<plugin>:<filter>`, ignoring unknown refs. Assert zero unsolicited UPDATEs before triggering the reoffer and inspect the result of that later pass | |
| `TestPolicyNamesExternalFilter` | `internal/component/bgp/filterapi/policy_test.go` | AC-8: `NamesExternalFilter` matches active external refs and ignores inactive/unrelated refs | |

`TestOrdinaryRefreshDoesNotDoublePrepend` (`reactor/refresh_prepend_double_test.go`)
feeds post-policy bytes directly into `sendBatchUpdate` with no RIB involved, so a
RIB-level pre-policy fix cannot turn it green and the only change that could is the
replay exemption RFC 2918 Section 4 rules out. Its obligation moves to
`TestRefreshReplaysPrePolicyAttributes`, `TestRefreshForwardedRouteKeepsRailOrder`,
and `test/plugin/route-refresh-export-prepend.ci`. Replacing it (and narrowing
`TestRFC4271LocalPrefIncludedForInternalPeers`'s `RFC4271-9.1.1-2` comment in
`reactor/rfc4271_test.go`) goes through `ze-test-judge`.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Sent receipt against watermark | uint64 message ids | `message == exportPolicyFrom` is current | `message == exportPolicyFrom-1` (and `0`) is stale (`judgeAll`) | N/A |
| Stale pre-write re-decision retry count | 1..8 | attempt 8 succeeds if generation matches | 0 (never skips initial decision) | attempt 9 withholds fail-closed and logs |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `route-refresh-export-prepend` | `test/plugin/route-refresh-export-prepend.ci` | Two consecutive ROUTE-REFRESH requests each return the exact single-prepend AS_PATH (wire hex asserted) | |
| `route-refresh-export-denied` | `test/plugin/route-refresh-export-denied.ci` | Export filter tightened to deny a held route; ROUTE-REFRESH without RFC 7313 emits a withdrawal | |
| `export-policy-noop` | `test/reload/export-policy-noop.ci` | No-op reload on a peer with an in-process filter leaves session, watermark, and wire advertisements unchanged | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-route-refresh-prepend-frr` | `test/interop/scenarios/` | FRR | FRR's `clear bgp ... soft in` ends with the single-prepend AS_PATH in FRR's BGP table, verified against FRR `bgpd` soft-inbound handling | |

## Files to Modify
- `internal/component/bgp/types/rawmessage.go` - represent the owned original packed block with explicit presence, producing rail, width, MP header/next-hop bytes, and original export metadata
- `internal/component/bgp/types/types.go` - define replay keys for the five pinned fields and typed, presence-aware `NLRIBatch` input
- `internal/component/bgp/event.go` - decode the full JSON input in `parseRawFields`, including distinct absent, empty and false
- `internal/component/bgp/format/text_update.go` - emit the pinned fields on accountable sent announcements with the same values as the structured producer
- `internal/component/bgp/reactor/session_write.go` - acquire before `egressRouteFilter` or shared-buffer reuse, hand off the owned projection on receipt, fence local denial (AC-7), and skip raw diagnostic watermarks (AC-12)
- `internal/component/bgp/reactor/reactor_api_forward.go` - acquire received section before policy, then share its source-aware per-target transformation with received refresh
- `internal/component/bgp/reactor/forward_rs.go` - acquire the admitted received input before policy or queuing and use the same route-server destination rules on replay
- `internal/component/bgp/reactor/forward_pool.go` - associate the retained input with each queued item, its successful sent events and its completion/cancellation lifetime
- `internal/component/bgp/reactor/reactor_notify.go` - publish the earlier-owned immutable projection with each actual sent receipt on both transports
- `internal/component/bgp/reactor/reactor_api_batch.go` - dispatch scoped replay to the appropriate producer, share receipt-fenced denials, and implement the AC-11 generation check and bounded stale re-decision
- `internal/component/bgp/reactor/stale_readvertise_chain.go` - select original source-aware evaluation for whole-chain stale, preserving opted-member/final-judge ordering and opted-only sent input
- `internal/component/bgp/reactor/reactor_api.go` - `peerSettingsEqual` compares `ImportPolicy` and `ExportPolicy` via `Policy.SameDecisions` (and `Implied()`), correcting its false no-funcs comment
- `internal/component/bgp/reactor/peer_settings_apply.go` - `peerSettingsSwapPlan` field walk compares `ImportPolicy` and `ExportPolicy` via `Policy.SameDecisions` (and `Implied()`)
- `internal/component/bgp/filterapi/policy.go` - `Policy.NamesExternalFilter(plugin, filter string) bool`
- `internal/core/bgp/events/events.go` - `EventFilterDefinitionChanged = "filter-definition-changed"`
- `internal/component/bgp/plugins/rib/ribout_entry.go` - store and release distinct packed blocks, preserve original MP next hop and metadata, select explicitly between sent and original views
- `internal/component/bgp/plugins/rib/rib.go` - store original route input, original next-hop section and source restrictions in `handleSent`
- `internal/component/bgp/plugins/rib/rib_structured.go` - store the same typed input and source restrictions from `handleSentStructured` / `storeSentEntries`
- `internal/component/bgp/plugins/rib/rib_replay.go` - group by complete replay inputs and existing ownership restrictions. Reuse the pure attribute decode across compatible groups, keep per-group policy metadata and original MP bytes, and send the actual input through the existing command metadata.
- `internal/component/bgp/plugins/rib/rib_commands.go` - send the pinned original fields and source/destination receipt restrictions from `sendRoutes`
- `internal/component/bgp/plugins/rib/rib_resend_excluding_owner.go`, `internal/component/bgp/plugins/rib/rib_resend_excluding_owner_test.go` - capture both views of each auxiliary group and send original-input metadata under its original owner/session, leaving the marker and acknowledgment contract intact.
- `internal/component/bgp/plugins/rib/rib_selected_configured_refresh_test.go` - extend the existing configured completion test to separate request-level counts from the actual policy withdrawal.
- `internal/component/bgp/reactor/forward_body.go`, `internal/component/bgp/reactor/forward_overflow_own_bytes_test.go` - keep the original input valid through asynchronous body clones and forced recent-cache eviction. Reuse independently owned projections and retain the existing final-body copy.
- `internal/component/bgp/plugins/rib/rib_selected_refresh.go` - `replayLegacyRefresh` selects pre-policy refresh input
- `internal/component/bgp/plugins/rib/rib_selected_refresh_configured.go` - `replayConfiguredSent` selects pre-policy refresh input and passes provenance metadata
- `internal/component/bgp/plugins/cmd/update/update_text.go` - decode and validate scoped original fields, exact MP next-hop length/family, and distinct empty attributes on `NLRIBatch`
- `internal/component/bgp/plugins/filter_community/register.go` - declare `{Message: "bgp:filter-definition-changed"}` in `registry.Registration.Sends`
- `internal/component/bgp/plugins/filter_community/filter_community.go` - declare `{Message: "bgp:filter-definition-changed"}` in Stage 1 `sdk.Registration.Sends` and emit `bgp:filter-definition-changed` when `ConfigTx` changes definitions
- `internal/component/bgp/plugins/filter_family/register.go` - declare `{Message: "bgp:filter-definition-changed"}` in `registry.Registration.Sends`
- `internal/component/bgp/plugins/filter_family/filter_family.go` - declare `{Message: "bgp:filter-definition-changed"}` in Stage 1 `sdk.Registration.Sends`
- `internal/component/bgp/plugins/filter_family/config_tx.go` - emit `bgp:filter-definition-changed` when `ConfigTx` changes definitions
- `internal/component/bgp/plugins/filter_irr/register.go` - add `{Message: "bgp:filter-definition-changed"}` to `filterIRRBusSends()` (`registry.Registration.Sends`)
- `internal/component/bgp/plugins/filter_irr/filter_irr.go` - include `{Message: "bgp:filter-definition-changed"}` in Stage 1 `sdk.Registration.Sends`
- `internal/component/bgp/plugins/filter_irr/config_tx.go` - emit `bgp:filter-definition-changed` when `ConfigTx` or stored list refresh changes definitions
- `internal/component/bgp/plugins/filter_modify/register.go` - declare `{Message: "bgp:filter-definition-changed"}` in `registry.Registration.Sends`
- `internal/component/bgp/plugins/filter_modify/filter_modify.go` - declare `{Message: "bgp:filter-definition-changed"}` in Stage 1 `sdk.Registration.Sends`
- `internal/component/bgp/plugins/filter_modify/config_tx.go` - emit `bgp:filter-definition-changed` when `ConfigTx` changes definitions
- `internal/component/bgp/plugins/filter_remove_private_as/register.go` - declare `{Message: "bgp:filter-definition-changed"}` in `registry.Registration.Sends`
- `internal/component/bgp/plugins/filter_remove_private_as/filter_remove_private_as.go` - declare `{Message: "bgp:filter-definition-changed"}` in Stage 1 `sdk.Registration.Sends`
- `internal/component/bgp/plugins/filter_remove_private_as/config_tx.go` - emit `bgp:filter-definition-changed` when `ConfigTx` changes definitions
- `internal/component/bgp/reactor/refresh_prepend_double_test.go` - replaced under `ze-test-judge`
- `internal/component/bgp/reactor/rfc4271_test.go` - narrow `TestRFC4271LocalPrefIncludedForInternalPeers` `RFC4271-9.1.1-2` claim under `ze-test-judge`
- `internal/le/interoplab/bgp/checkers.go` - register typed Go checker for `bgp-route-refresh-prepend-frr` in `scenarioOperations` / `specialCheckers`
- `docs/architecture/core-design.md` - revise “Policy Filter Chain” to document held original export input, the one-shot producer’s responsibility after its receipt is removed, and the stale, external-filter and raw-write watermark changes.
- `docs/architecture/bgp/replay-cursor.md` - revise “What it buys” to document conditional input copies, immutable metadata sharing, per-entry ownership and grouping by compatible replay inputs. Keep the previous workload’s timing attributed to that workload.
- `docs/architecture/buffer-architecture.md` - document the immutable projection before `egressRouteFilter` reuses the announce writer and the retained source before forwarding hand-off
- `docs/architecture/api/process-protocol.md` - document `raw.pre-policy-*` sent-event fields, the existing `update-route` command metadata carrying the refresh input, and `bgp:filter-definition-changed` (including Stage 1 `Sends` declaration requirement)
- `docs/architecture/api/json-format.md` - document the four new raw fields and reuse of existing route metadata on full JSON sent events, including original MP_REACH next hop and presence semantics
- `docs/plugin-development/handlers.md` - document filter plugin obligation to declare `{Message: "bgp:filter-definition-changed"}` in Stage 1 `sdk.Registration.Sends` and emit it via `EmitEvent` after changing definitions
- `docs/architecture/plugin/rib-storage-design.md` - document the two projections, field lifetimes, deduplication and grouping Update “Owner-excluded operational replay” with the policy input selection and “Bounded selected output” with the one-key configured completion after denial.
- `docs/guide/graceful-restart.md` (“Readvertising a Stale Route”), `docs/guide/command-reference.md` (“RIB Commands”) - explain auxiliary fresh and stale reoffers and preserve the captured recipient/bracket and completion semantics.
- `docs/architecture/forward-congestion-pool.md` - document how `ownOverflowBodies` handles the final bytes and where evictable original input must become independently owned at either overflow entry.
- `docs/architecture/pool-architecture.md` - document the single sent reference for identical non-MP input, distinct nonempty input’s additional pooled reference, pool-hit reuse and pool-miss byte storage. MP-only changes and empty input need no second packed handle.
- `docs/guide/config-reload.md` - note reload watermark truth (definition change vs no-op rebuild, external filter notification)
- `rfc/short/rfc2918.md` - note pre-policy refresh evaluation and denial withdrawal

## Files to Create
- `internal/component/bgp/reactor/reactor_filter_events.go` - subscribe to `bgp:filter-definition-changed` and raise matching peers' export generation/watermark
- `internal/component/bgp/plugins/rib/rib_refresh_prepolicy_test.go` - RIB pre-policy storage, refcounting, sent-view preservation, and refresh replay tests
- `internal/component/bgp/reactor/session_write_prepolicy_test.go` - cover source lifetime, both transports, real received vs local policy provenance, AS_PATH intent, ordinary denial and raw diagnostic watermark
- `test/plugin/route-refresh-export-prepend.ci` - end-to-end single-prepend refresh test
- `test/plugin/route-refresh-export-denied.ci` - end-to-end refresh denial withdrawal test
- `test/reload/export-policy-noop.ci` - end-to-end no-op reload test
- `test/interop/scenarios/bgp-route-refresh-prepend-frr/` - declarative Ze (`ze.conf`) and FRR configuration files for the `bgp-route-refresh-prepend-frr` interop scenario

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No config or RPC schema changes |
| YANG validation constraints | No | No new config leaves |
| YANG custom validators | No | No new config leaves |
| CLI commands/flags | No | No CLI surface changes |
| CLI grammar (keyword before value) | No | No CLI grammar changes |
| Editor autocomplete | No | No config or CLI surface changes |
| Functional test for new RPC/API | Yes | `test/plugin/route-refresh-export-prepend.ci`, `test/plugin/route-refresh-export-denied.ci`, `test/reload/export-policy-noop.ci` |
| Pipe completeness | No | No command output added or changed |
| Env var registration | No | No environment variables added |
| Doctor check for runtime dependencies | No | No new external runtime dependency |
| Doctor code per problem class | No | No new operator problem class or doctor code; stale retry-cap exhaustion logs with existing logger |
| Prometheus counters/metrics | No | Existing `refused` and `pool-stats` (`rib-out`) metrics cover this path |
| BGP family surface (new SAFI / capability / attribute) | No | Family-agnostic attribute bytes and refresh flow |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Protocol fix; no feature catalog change |
| 2 | Config syntax changed? | No | None |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/architecture/api/json-format.md` |
| 5 | Plugin added/changed? | No | Existing filter plugins emit a new event; no new plugin |
| 6 | Has a user guide page? | Yes | `docs/guide/config-reload.md`, `docs/guide/graceful-restart.md`, `docs/guide/command-reference.md` |
| 7 | Wire format changed? | No | Standard RFC 4271/2918/7313 BGP UPDATE wire framing preserved |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/plugin-development/handlers.md`, `docs/architecture/api/process-protocol.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `rfc/short/rfc2918.md` |
| 10 | Test infrastructure changed? | No | None |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/core-design.md`, `docs/architecture/bgp/replay-cursor.md`, `docs/architecture/buffer-architecture.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/pool-architecture.md` |
| 13 | Route metadata keys added/changed? | No | `docs/architecture/meta/README.md` (registered route metadata is reused. The new request keys are command controls documented in the process protocol) |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/architecture/api/process-protocol.md` (`bgp:filter-definition-changed` event and `Sends` declaration) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `docs/architecture/pool-architecture.md`, `docs/architecture/core-design.md`, `docs/architecture/bgp/replay-cursor.md`, `docs/architecture/buffer-architecture.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/api/json-format.md`; verified via `./le spec citation anchors spec plan/release/fixes/spec-bgp-refresh-reapplies-export-policy.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/config-reload.md`, `docs/architecture/api/json-format.md` |

## Design presentation

### What changes

Route refresh needs the route as export policy first saw it. The local writer saves its input before a filter can overwrite the working buffer. Both forwarding paths retain the received section before they run policy or move work to another goroutine. The sent event records which producer ran, the original AS-path width and the complete MP next-hop field for that section. Zero registered policy values need no snapshot. With values present, the RIB retains an immutable snapshot shared by the relevant entries. When the ordered non-MP path attributes match, the RIB reuses its sent reference. A distinct nonempty input holds one additional reference per stored entry and requires pool byte storage on an intern miss. Entry fields, original MP bytes, nonempty policy values and temporarily pinned receive buffers also cost memory.

Refresh sends the retained input back to the producer for the held destination. Local routes pass through the originate export gate. Received routes pass through the same per-destination transformation that decided MED, LOCAL_PREF, next-hop handling and AS_PATH on the first advertisement. Whole-chain stale runs use that input with their established member ordering. Display and opted-only stale evaluation use the sent route. A denial withdraws a route only under its existing destination ownership fence. External filter plugins notify the reactor of definition changes

For the owner-excluded operational command, the submitted auxiliary group still describes what the destination last received. Its original route travels alongside that command under the same sent receipt. Use it when current policy runs in full. Use the sent group when only the opted stale members run. For a configured reoffer, a clean acknowledgement counts the one input announcement. Policy may settle it by sending a withdrawal. End waits for that result.
through `bgp/filter-definition-changed` over `EmitEvent`, `peerSettingsEqual`
and `peerSettingsSwapPlan` switch from raw `reflect.DeepEqual` to
`Policy.SameDecisions`, stale-rail writes re-check `exportGeneration` under
`writeMu` (re-deciding outside `writeMu` on mismatch), and explicit raw writes
(`raw=true`) stop raising the export watermark.

### Before and after

1. **ROUTE-REFRESH on a peer with an export `as-path prepend 1` filter**
   - Before: first UPDATE carries AS_PATH `[65000, 65000, 65001]`; ROUTE-REFRESH replays those post-policy bytes into the export gate and sends `[65000, 65000, 65000, 65001]`.
   - After: `ribOutEntry` retains the pre-policy attributes; every ROUTE-REFRESH runs the export chain once over pre-policy input and sends `[65000, 65000, 65001]`.
2. **ROUTE-REFRESH after tightening an export filter to deny a held route (no RFC 7313)**
   - Before: `writeUpdateGated` returns `nil` on `suppress`, emitting nothing, so the peer retains the denied route indefinitely.
   - After: a denial on either producer sends a bare withdrawal under the held destination receipt fence, and the peer removes the denied route.
3. **Config reload that changes nothing on a peer with an in-process filter chain**
   - Before: `peerSettingsEqual` runs `reflect.DeepEqual` over evaluator funcs and mutable `refused` counters, reporting a false change on every reload.
   - After: `peerSettingsEqual` and `peerSettingsSwapPlan` compare policies via `Policy.SameDecisions` (and `Implied()`), reporting no change and leaving the watermark untouched.
4. **Definition change inside an external or in-tree `filter-update` plugin**
   - Before: `SameDecisions` sees only `<plugin>:<filter>` names, so the peer's export watermark never rises and stale routes are not re-judged.
   - After: the filter plugin emits `bgp/filter-definition-changed` naming `{"refs":["<plugin>:<filter>"]}`, raising `exportGeneration` and `exportPolicyFrom` on peers whose export chain references it.
5. **Stale unit decided just before a policy reload, or explicit raw UPDATE injection**
   - Before: a stale unit decided under generation G could write old-chain bytes after generation G+1 published; a reachable `raw=true` diagnostic write raised `exportPolicyFrom` once `exportGeneration > 0`.
   - After: stale writes verify `exportGeneration` under `writeMu` before emitting and re-decide outside `writeMu` on mismatch; `raw=true` writes skip `noteExportWrite`.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Add a replay exemption in `Session.writeUpdateGated` to skip the export chain on `metaKeyReplay` | Violates RFC 2918 Section 4 ("based on its outbound route filtering policy"): policy edits and stateful filters would be bypassed on refresh |
| Replay from `bgp-adj-rib-in` receive store on ROUTE-REFRESH | Holds received routes only and is optional; locally originated and config-static routes have no receive-store entry |
| Store two attribute handles unconditionally for every route in `ribOutEntry` | An input equal to the sent non-MP attributes can be replayed from the same reference. An empty input can be represented explicitly. Only distinct nonempty input needs another reference. |
| Run stale-rail `decideStaleReadvertise` while holding `Session.writeMu` | An external filter's `filter-update` RPC under `writeMu` stalls BGP KEEPALIVEs and risks hold-timer expiry |
| Rebuild D-6's `joinExportWriters` with a deferred-join barrier | Obsolete on HEAD: `noteExportPolicyChangeLocked` already replaced the barrier with lock-free atomic `exportGeneration` + `raiseExportPolicyFrom` |

### Documents departed from

| Document | Section | Before (current statement) | After (what the page says after this work) |
|----------|---------|----------------------------|--------------------------------------------|
| `docs/architecture/plugin/rib-storage-design.md` | Owner-excluded operational replay | "Auxiliary destinations replay immutable SENT attributes through bound markers and route requests" | Auxiliary groups remain bound to their captured owner/session. A full policy run consumes the original export input, while an opted-only stale run consumes the sent attributes. A denial is scoped to the held sent receipt. Begin/End, selected-worker completion and destination counts keep their meaning. |
| `docs/guide/graceful-restart.md` | Readvertising a Stale Route | "destinations replay immutable SENT attributes with bound Begin, route and End requests." | Keep the captured-session bracket. On an auxiliary target use original input for fresh or whole-chain policy, and the sent view for the opted-only pass. Source exclusion still uses the exact owner. |
| `docs/guide/command-reference.md` | RIB Commands | "auxiliary destinations use retained SENT attributes." | The command reoffers held auxiliary output under the captured receipt. Full policy uses original input and opted-only stale policy uses sent input. The command still reports completion per captured destination. |
| `docs/architecture/core-design.md` | Policy Filter Chain | "because consumed operations and sent state retain no original desired input." | A successful accountable sent entry retains the original export input for its own held receipt. A rejected one-shot route with no remaining receipt has no desired entry to replay. Its producer still reannounces. |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | "No generic metadata map is created or cloned for an ordinary forward, no attributes are copied, and no second route inventory is created." | Keep one Adj-RIB-Out. On a held forward, pin existing immutable source bytes if possible and acquire a shared projection if the source would expire. Store original MP fields and only nonempty registered policy metadata. Equal non-MP attributes share the sent reference. Distinct nonempty inputs take another pool reference, with bytes copied into pool storage on a miss. A nil or control-only input allocates no policy map. |
| `docs/architecture/bgp/replay-cursor.md` | What it buys | "where M is the number of distinct attribute sets" | The cursor batches routes whose export inputs and ownership restrictions agree. Identical attributes with different MP, policy or provenance facts form separate groups. A fully distinct workload can approach one group per route. |
| `docs/architecture/core-design.md` | Policy Filter Chain | "The writer therefore compares the decision's stamp with the current generation when it takes the receipt, and a write of an older decision raises the watermark past its own receipt." | Stale readvertisement checks `owner.exportGeneration == peer.exportGeneration.Load()` under `writeMu` before emitting to TCP and re-decides outside `writeMu` on mismatch (capped at 8 retries, fail-closed); `Session.noteExportWrite` stays as the defense-in-depth receipt watermark guard across all rails |
| `docs/architecture/core-design.md` | Policy Filter Chain | "A write no export chain judged carries no stamp, which reads as generation zero: it raises the watermark once the peer's generation is above zero, and at generation zero, before any change, it matches and raises nothing." | Explicit raw diagnostic writes (`raw == true`) run no export chain and skip `Session.noteExportWrite`, leaving `exportPolicyFrom` untouched so raw injections do not trigger spurious whole-chain re-judging |
| `docs/architecture/core-design.md` | Policy Filter Chain | "Message ids are one global counter, so this needs no new field on the plugin protocol and a forked RIB changes nothing." | Watermarks still use message IDs. Sent events carry four additional raw fields for rail, ASN width, packed attributes and the original MP next hop. Replay includes those fields and the policy metadata already carried by sent events. |
| `docs/architecture/core-design.md` | Policy Filter Chain | "A change inside an external plugin's own data is not a policy change here and stays invisible to the comparison." | External and in-tree `filter-update` plugins declare `{Message: "bgp:filter-definition-changed"}` in `Sends` and emit `bgp:filter-definition-changed` with `{"refs":["<plugin>:<filter>", ...]}` when a definition changes; the reactor raises `exportGeneration` and `exportPolicyFrom` on peers whose `ExportPolicy` references any changed member |

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- sent event pre-policy fields (`RawMessage`, `format=full` JSON, `Event`) and the shared sent reference, distinct-input reference and explicit empty state in `ribOutEntry`
   - Tests: `TestSentEventCarriesPrePolicyAttributes`, `TestPrePolicyInputSurvivesWriterReuse`, `TestRefreshReplaysPrePolicyAttributes`, `TestRefreshOriginalMPNextHop`
   - Files: `types/rawmessage.go`, `types/types.go`, `event.go`, `format/text_update.go`, `session_write.go`, `forward_pool.go`, `reactor_api_forward.go`, `forward_rs.go`, `reactor_notify.go`, `ribout_entry.go`, `rib.go`, `rib_structured.go`
   - Verify source ownership across nested writes and queue boundaries, non-MP equality on both readers without a second ref, explicit empty input, nil/control-only metadata without a map, shared nonempty snapshots, complete MP next hops, both transports, and all store release paths.
2. **Phase: Refresh reads pre-policy & ordinary refresh withdrawal** -- D-1, D-2 (AC-7), D-7 (AC-12)
   - Tests: `TestRefreshForwardedRouteKeepsRailOrder`, `TestRefreshReceivedAttributeProvenance`, `TestRefreshOriginalMPNextHop`, `TestOrdinaryRefreshDenialWithdrawsHeldRoute`, `TestRawWriteDoesNotRaiseExportWatermark`, `test/plugin/route-refresh-export-prepend.ci`, `test/plugin/route-refresh-export-denied.ci`, `TestOwnerExcludedReofferUsesCurrentExportInput`, `TestSelectedRefreshJoinsOnlyCurrentConfiguredOutput`
   - Files: `ribout_entry.go`, `rib_replay.go`, `rib_commands.go`, `rib_selected_refresh.go`, `rib_selected_refresh_configured.go`, `rib_resend_excluding_owner.go`, `cmd/update/update_text.go`, `reactor_api_batch.go`, `reactor_api_forward.go`, `forward_rs.go`, `session_write.go`, `refresh_prepend_double_test.go` (under `ze-test-judge`)
   - Verify: tests fail before fix, pass after fix; revert-check confirms red without fix
3. **Phase: Stale rail pre-policy & pre-write generation check** -- AC-5, AC-6, D-5 (AC-11)
   - Tests: `TestStaleRailReadsPrePolicyOnWholeRun`, `TestStaleDenialWithdrawsHeldRoute`, `TestStaleDenialOnNewSessionSendsNothing`, `TestStaleWriteRecheckedUnderWriteMu`
   - Files: `stale_readvertise_chain.go`, `reactor_api_batch.go`
   - Verify: tests fail, implement, tests pass
4. **Phase: Watermark truth & external filter notification** -- D-3 (AC-8), D-4 (AC-9, AC-10)
   - Tests: `TestPolicyNamesExternalFilter`, `TestNoOpReloadKeepsExportWatermark`, `TestDefinitionChangeRaisesWatermark`, `TestFilterDefinitionEventRaisesWatermark`, `test/reload/export-policy-noop.ci`
   - Files: `filterapi/policy.go`, `internal/core/bgp/events/events.go`, `reactor/reactor_filter_events.go`, `reactor/reactor_api.go`, `reactor/peer_settings_apply.go`, `plugins/filter_community/{register.go,filter_community.go}`, `plugins/filter_family/{register.go,filter_family.go,config_tx.go}`, `plugins/filter_irr/{register.go,filter_irr.go,config_tx.go}`, `plugins/filter_modify/{register.go,filter_modify.go,config_tx.go}`, `plugins/filter_remove_private_as/{register.go,filter_remove_private_as.go,config_tx.go}`
   - Verify: tests fail, implement, tests pass; `./le plugin declarations check` confirms `registry.Registration.Sends` and Stage 1 `sdk.Registration.Sends` agree
5. **Phase: Interop, RFC test hygiene, and docs** -- `test/interop/scenarios/bgp-route-refresh-prepend-frr/`, `internal/le/interoplab/bgp/checkers.go`, `rfc4271_test.go` (under `ze-test-judge`), and all updated architecture/guide/RFC pages (including `docs/architecture/buffer-architecture.md` "When a copy is deliberate")

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-12 has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | Each producer evaluates current policy once on the correct input, and the prefiltered writer emits only the appropriately fenced result |
| Correctness | `ribOutEntry.release()` releases each owned packed reference exactly once on overwrite, withdrawal and purge. Equal non-MP input shares the sent reference. Empty input has no second reference. |
| Naming | The four raw sent fields, replay metadata keys and `filter-definition-changed` have documented kebab-case spellings on both transports |
| Data flow | The reactor keeps no pre-policy route store; `bgp-rib` is the only store |
| Rule: one chain | Nothing names prepend or any specific filter member (`ai/META-DECISIONS.md`) |
| Rule: stale comments | Comments on `peerSettingsEqual`, `peerSettingsSwapPlan`, `writeUpdateBody` / `noteExportWrite`, and `core-design.md` reflect the new behavior |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Refresh prepend & denial paths | `./le test bgp plugin route-refresh-export-prepend`, `./le test bgp plugin route-refresh-export-denied` |
| Reload path | `./le test functional reload` |
| Scoped unit tests | `./le job run label refresh-unit command go test -race -tags ze_bgp ./internal/component/bgp/reactor/ ./internal/component/bgp/plugins/rib/ ./internal/component/bgp/filterapi/ ./internal/component/bgp/format/ ./internal/component/bgp/plugins/cmd/update/` |
| Peer proof | `./le test integration interop` with scenario `bgp-route-refresh-prepend-frr` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Fail-closed | A failed comparison, invalid pre-policy rail metadata, or exhausted stale retry cap fails closed (re-judges or withholds, never bypasses policy) |
| Resource exhaustion | Verify pool hits, misses and refcounts on the same inputs before and after churn. Report retained entry/MP/metadata storage separately from transient queued buffers and JSON encoding. Pool slots alone cannot account for those costs. |
| Input validation | `bgp/filter-definition-changed` validates `<plugin>:<filter>` against each peer's registered export chain; unknown or malformed refs raise nothing |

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

- `sendBatchUpdate` passes `writeUpdate`, `handleSent` drops replays so prepends do not accumulate across refreshes, and RFC 2918 Section 4 rules out skipping the chain.
- The isolated red test `TestOrdinaryRefreshDoesNotDoublePrepend` cannot go green under the RIB fix because it supplies post-policy bytes directly to `sendBatchUpdate`, bypassing the RIB boundary; its replacement requires `ze-test-judge`.
- D-2 is narrower under RFC 7313 where EoRR removes un-refreshed routes, but remains a live defect on plain RFC 2918 ROUTE-REFRESH without RFC 7313 (AC-7).
- D-6 (`joinExportWriters` / `MaxUint64`) was already replaced on HEAD by lock-free atomic `noteExportPolicyChangeLocked`, eliminating the barrier stall without needing a deferred-join mechanism.
- `Session.noteExportWrite` already closes the watermark-assurance hole for late old receipts, while AC-11 closes the stronger wire behavior by preventing an old-chain stale decision from writing to TCP after a reload.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `non-idempotent-append-duplicates-the-record.md` | 2026-11-06 | refresh re-applies export policy over post-policy `ribOut` bytes |
| `policy-change-never-re-evaluates-what-it-admitted.md` | 2026-11-06 | stale rail denial suppresses and leaves the peer's route |
| `memo-suppresses-a-change-it-cannot-see.md` | 2026-11-06 | external plugin definition change invisible to `exportChanged` |
| `state-event-emitted-without-comparing-state.md` | 2026-11-06 | rebuilt chain with a func member never compares equal |
| `late-write-lands-on-the-successor.md` | 2026-11-06 | stale decision before `writeMu` writes under the old chain |
| `grace-bound-hides-a-missing-signal.md` | 2026-11-06 | export policy reload stalls at the barrier, then `MaxUint64` (already resolved on HEAD by lock-free `noteExportPolicyChangeLocked`; mark closed at Commit A) |
| `state-event-emitted-without-comparing-state.md` | 2026-11-06 | `peerSettingsEqual` runs `DeepEqual` over the policies and reads `refused` |
| `state-event-emitted-without-comparing-state.md` | 2026-11-06 | raw injection carries no generation and raises the export watermark |
| `policy-change-never-re-evaluates-what-it-admitted.md` | 2026-11-06 | a filter's Withdraw on a no-owner stale batch removes whatever the key holds (received routes already spared by `sendOwnRouteWithdrawal`; see Known Limitations for unowned originated residual) |
| `guard-added-to-one-half-of-a-pair.md` | 2026-11-06 | import member strips LLGR_STALE; forward-rail LOCAL_PREF and NO_EXPORT undo (`filter_community` AttrMod and export `runFinalJudges` already landed on HEAD; see Known Limitations for raw import override residual) |
| `guard-added-to-one-half-of-a-pair.md` | 2026-11-06 | RFC4271-5.1.2-2: no tagged unit reaches the route-server rail AS_PATH guards (already resolved on HEAD by `rfc4271_rs_aspath_export_test.go`; mark closed in `plan/journal/guard-added-to-one-half-of-a-pair.md` at Commit A) |
| `green-that-could-not-have-been-red.md` | 2026-11-06 | `TestRFC4271LocalPrefIncludedForInternalPeers` claims more than its body checks |

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Retain original export input and let the local or received producer re-evaluate it | Replay exemption, receive-store dependency or treating received routes as announcements | This satisfies RFC 2918 for both stored origins and preserves source-sensitive forwarding policy |
| Share identical packed attributes, keep an explicit empty-input marker and retain MP next-hop wire bytes separately | Always two handles or reconstructing next hop from the sent route | MP_REACH is outside `raw.attributes`. The source's next hop, producer, width and metadata may differ independently of packed bytes |
| `Policy.SameDecisions` in `peerSettingsEqual` and `peerSettingsSwapPlan` | Removing funcs from `policychain.Chain`; hashing compiled chains | Evaluator funcs exist by design; `SameDecisions` already compares compiled config/resolved definitions cleanly |
| `bgp/filter-definition-changed` event via `EmitEvent` | Polling external plugins on reload; reading plugin config in reactor | Reactor never names plugins; `EmitEvent` works identically over DirectBridge and external plugin RPC |
| Pre-write `exportGeneration` re-check under `writeMu` with bounded re-decision outside `writeMu`, keeping `noteExportWrite` | Running filter RPCs under `writeMu`; relying solely on `noteExportWrite` | RPCs under `writeMu` stall KEEPALIVEs; `noteExportWrite` alone still permits one old-chain TCP write after reload |
| Skip `noteExportWrite` when `raw == true` | Stamping raw writes with current generation | Explicit raw diagnostic writes run no export policy chain and hold no policy decision for a reload to supersede |

## Known Limitations
- A stateful external filter can answer a refresh differently from the first send; RFC 2918 Section 4 permits this.
- An unowned stale batch carrying `SentOwnerMessage == 0` cannot distinguish two locally originated routes under one prefix key because no receipt identifies the older revision; all RIB-generated refresh and stale batches carry `SentOwnerMessage` and use `adjOutExpected`.
- While `filter_community` preserves `LLGR_STALE` (0xFFFF0006) across all typed `AttrMod` operations on both import and export and `runFinalJudges` protects export chains, a raw whole-UPDATE external import rewrite that omits `LLGR_STALE` is not separately restored at ingress in this spec.

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code. RFC 2918 Section 4 stays above the refresh path; the ordinary refresh denial withdrawal branch quotes RFC 2918 Section 4, RFC 4271 Section 9.1.3, and RFC 7313 Section 4 where relevant.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 2918 Section 4 | On receiving ROUTE-REFRESH for a negotiated `<AFI, SAFI>`, re-advertise Adj-RIB-Out evaluated once under the current outbound filtering policy over pre-policy attributes | Stateful external filters may return updated verdicts on refresh | `TestRefreshReplaysPrePolicyAttributes`, `TestRefreshForwardedRouteKeepsRailOrder`, `test/plugin/route-refresh-export-prepend.ci`, `bgp-route-refresh-prepend-frr` | `TestOrdinaryRefreshDenialWithdrawsHeldRoute`, `test/plugin/route-refresh-export-denied.ci` |
| RFC 7313 Section 4 | Enhanced Route Refresh brackets refresh with BoRR/EoRR; without RFC 7313, a route denied on refresh is explicitly withdrawn | Enhanced refresh BoRR/EoRR markers remain intact | `TestOrdinaryRefreshDenialWithdrawsHeldRoute`, `test/plugin/route-refresh-export-denied.ci` | Existing RFC 7313 BoRR/EoRR tests in `reactor/` and `plugins/rib/` |
| RFC 9494 Sections 4.3, 4.6 | Opted-only stale passes keep reading the sent body; whole-chain stale passes after policy change evaluate pre-policy attributes and run opted-in members last | `llgr-egress` suppress and withdraw semantics preserved | `TestStaleRailReadsPrePolicyOnWholeRun`, `TestStaleDenialWithdrawsHeldRoute`, `TestStaleDenialOnNewSessionSendsNothing` | Existing `stale_export_stamp_test.go` LLGR tests |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | pending implementation and independent `/ze-review` |
| Verdict | pending |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-12 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test bgp plugin route-refresh-export-prepend`, `./le test bgp plugin route-refresh-export-denied`, `./le test functional reload`, and the scoped package tests above. GitHub CI verifies the pushed commit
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
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script
