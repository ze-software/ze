# Spec: vrf-bgp-reactor-instance-keying -- Key remaining BGP reactor, dispatch, view, graph, and metrics lookups by network instance

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Post-release multi-instance VRF BGP reactor, dispatch, view, config graph, and metrics instance-keying defects transferred from `spec-vrf-0-umbrella` at umbrella closure (VRF itself is post-release per `ai/META-DECISIONS.md`). |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Fix the eight classes of multi-instance VRF BGP and cross-instance keying defects reconciled against committed `HEAD`:

1. **Instance-blind lookups that can answer for another instance's peer (`internal/component/bgp/reactor/`, `internal/component/plugin/dispatch/`):** congestion teardown (`forward_pool_congestion.go`, `forward_pool.go`, `forward_pool_weight_tracker.go`, `reactor.go`), `emitCongestionEvent` (`reactor_notify.go`, `reactor.go`, `forward_pool.go`), `resolveSourceInfo` (`reactor_api_forward_batch.go`), `SendRoutes` (`reactor_api_batch.go`), `dynamic_peer_idle` (`dynamic_peer_idle.go`), `verifyImportRelaxation` and `verifyDynamicRelaxations` (`source_policy_relax.go`), `pre_policy_adj_out` (`pre_policy_adj_out.go`), and `findSenderPeerRefusal` (`internal/component/plugin/dispatch/command.go`) look up peers, weights, or policy by IP address or peer key without passing the owning `network-instance`. Four additional instance-blind lookups found during `HEAD` reconciliation belong here too: `Reactor.PeerFSMHistory` (`reactor.go`, `reactor_api.go`), `retryHeldOpenSizePeers` (`register_doctor_open_size.go`), `drainRestoreImportSubscribers` / `restoreImportIdentity` (`restore_admission.go`), and `resolveDisseminationSettingsWithRIB` / `previewDeliveryPeers` / `Server.ResolveDisseminationOwnersWithRIB` (`dissemination_snapshot.go`, `internal/component/plugin/server/dissemination.go`). On a nearly full pool a congested VRF peer can end a default peer's session at the same address, an ended VRF dynamic member is never removed and keeps its `max-peers` slot, import relaxation checks run against the wrong instance, and a plugin granted a VRF peer by name is refused.
2. **Loops visiting only `r.peers` (`internal/component/bgp/reactor/`):** `register_process_replacement.go`, `register_peer_start.go` (partially fixed: dynamic groups and released dynamic members still default-only), `source_policy_reload.go` (partially fixed: `destinationsOf(nil)` still default-only), `restore_admission.go`, `selected_cleanup.go`, `doctor_recovery_owner.go`, `reactor_dynamic.go` (partially fixed: `removeRefusedMembersLocked` and `planDynamicGroupsLocked` still default-only), and `dissemination_snapshot.go` iterate only the default-instance peer or dynamic-group maps, omitting non-default VRF peers so restarted plugins omit them, dead owners' routes remain stale, and restore holds skip VRF peers. Three additional `r.peers`-only loops found on `HEAD` belong here too: `repeated_open.go` (`repeatOpens`), `register_doctor_open_size.go` (`openSizeDiagnostics`, `hasHeldOpenSizePeers`, `retryHeldOpenSizePeers`), and `doctor_plugin_readiness.go` (`pluginReadinessFindings`). One named file (`reactor_rib_refresh.go`) is already fixed on `HEAD` and covered by `rib_refresh_instance_test.go`.
3. **VRF views, commit checks, config graph, and metrics (`internal/component/bgp/config/`, `internal/component/config/graph.go`, `internal/component/plugin/server/autoload_reasons.go`, `internal/core/bgp/busparticipant/declarations.go`, `internal/component/bgp/reactor/`):** `collectBGPImpliedFilters` (`implied_filters.go`) returns early when top-level `bgp` is absent and reads default-only `buildPeerPopulations`, while `busparticipant.Peers()` still assigns `SecondaryIPPath` `"/bgp/ip"` to VRF peers (colliding in `CompileOfflineBusFromTree`); `validateBGPBusRequirements` (`bus_requirements.go`) skips VRF `bgp` blocks, hardcodes `peerRouteTable = networkinstance.DefaultTableID` in `checkRedistributionRequirements`, and queries default-only graph methods; the config graph lives in `internal/component/config/graph.go` (not `internal/component/bgp/config/graph.go`) alongside `provideGraphBusEdges` in `autoload_reasons.go`, reads only top-level `bgp`, and collapses multi-segment bus paths via `segs[len(segs)-2] + "/" + segs[len(segs)-1]` so same-named peers in two instances merge into one node; and in `reactor_metrics.go` / `forward_pool.go`, while `ze_bgp_overflow_items` is already fixed (`overflowDepthsByInstance`), `ze_bgp_overflow_ratio` (`srcStats` keyed by bare `netip.Addr`) and `ze_forward_congestion_events_total` / `ze_forward_congestion_resumed_total` hardcode `networkinstance.DefaultName` (AC-3).
4. **Events lacking `events.InstancePayload`:** IS-IS (`SessionEvent`, `LSPChangeEvent`), OSPF (`neighborEvent`, `interfaceEvent`, `spfRunEvent`, `lsdbChangeEvent`, `lastKeyExpirationEvent`), interface events (`interface:*` currently raw JSON strings read via `events.AsString`), BGP reactor End-of-RIB/congestion/resume events (`bgp:eor`, `bgp:congested`, `bgp:resumed` currently raw JSON `map[string]string`), and all four DDoS attack events (`internal/core/ddosevent`: `AttackDetected` and `AttackCharacterized` carry `Instance` without implementing `events.InstancePayload`, while `AttackOngoing` and `AttackCleared` carry no instance field at all and `internal/plugins/ddos/detect/detector.go` does not retain `attackInstance` across ticks/clears) fail to state their network instance to `events.PayloadNetworkInstance`. An endpoint pinned to `default` receives VRF events, an endpoint pinned to `red` misses them or misses attack clear signals, and the gap row in `docs/architecture/api/process-protocol.md` remains open (AC-4).
5. **RPKI reload and rollback ordering with newly added VRF (`internal/component/bgp/plugins/rpki/`, `internal/component/config/transaction/orchestrator.go`):** `bgp-rpki` owns `network/instance/*/bgp` and lacks a dependency on `network-instance`, so `participantsWithoutOperations` sorts `"bgp-rpki"` alphabetically before `"network-instance"`. When RPKI is active and a commit adds `network { instance red { bgp { ... } } }`, `changePerInstancePolicy` dispatches `request bgp adj-rib-in enable-validation` in `"red"` before `network-instance` publishes `"red"` into the registry, so `Dispatcher.InstanceTableOf` refuses the commit. In addition, `HEAD` has two rollback defects: `changePerInstancePolicy` removes instance state without sending `disable-validation` in `"red"` (`bgp-adj-rib-in` only drops removed instances on `OnConfigCommitted`), and `publishRollback` broadcasts rollback simultaneously so `network-instance` can unpublish `"red"` before `bgp-rpki` finishes `disable-validation`. Commands for an unconfigured instance must remain refused (AC-5).
6. **BMP Loc-RIB monitoring and Flow Export BGP enrichment ignore best-change instance/table (`internal/component/bgp/plugins/bmp/bmp_locrib.go`, `internal/plugins/flowexport/enrichbgp.go`):** neither `bmpPlugin.handleBestChange` nor `bgpEnrichBuilder.applyBatch` reads `batch.NetworkInstance` or `batch.Table`. `bgp-bmp` runs only in `default` today (and `plan/release/fixes/spec-bmp-late-attach-and-forked.md` routes forked JSON events into the same `handleBestChange` handler) yet forwards every VRF's best changes under the `"global"` Loc-RIB emulated peer. Flow export folds every instance's routes into a single prefix map/radix tree so VRF routes overwrite or delete `default` AS data, while `conntrack.FlowEntry` / `flowexport.ConntrackFlow` do not yet carry a conntrack zone (`ze_vrf_conntrack` table ID) and `ribPlugin.replayAllBestPaths` / `RIBManager.replayBestPaths` stamps `NetworkInstance` but leaves `Table` at `0`. Design Choice C-1 (BMP) and Design Choice C-2 (Flow Export) settle how `red` is treated (AC-6).
7. **`import { from <instance> }` leaks VPN-imported routes unlabeled and resolved in the wrong table (`internal/component/bgp/plugins/rib/rib_leak.go`, `internal/core/bgp/ribevents/ribevents.go`, `internal/component/bgp/redistribute/producer.go`):** `captureLeakSnapshot` blocks `newBest.leakedFromTable != 0` but not `newBest.vpnImported`, sets `sourceTable = r.tableNumber()`, drops `newBest.vpnLabels` on SAFI 1, and lets `gatherLeakedCandidatesLocked` resolve the remote PE next hop against `red`'s table instead of table `254` (either dropping the route or installing it without its MPLS VPN label when `red` has a default route). A sibling EventBus leak path exists for BGP-to-non-BGP targets: `ribevents.BestChangeEntry` omits `NextHopTableID`, so `bgpredist.EmitBestChange` stamps `NextHopTableID: 0` and `redistribute/instance_import.go`'s non-transitive guard fails to catch `vpnImported` routes from a BGP VRF. Design Choice C-3 settles whether cross-VRF import skips VPN-imported routes (directing operators to RFC 4364 Route Targets) or preserves VPN labels and underlay next-hop resolution (AC-7).
8. **Mixed-protocol VRF with `bgp` block exports only BGP-selected routes to L3VPN (`internal/component/bgp/plugins/rib/rib_l3vpn_nonbgp.go`, `internal/component/bgp/plugins/rib/rib_l3vpn_pe.go`):** `reconcileConfig`, `startL3VPN`, `processNonBGPLocChange`, and `applyNonBGPRouteBatch` all short-circuit on `vcfg.hasBGP`, so connected, static, OSPF, and IS-IS routes in a BGP-enabled customer VRF never reach remote PEs or importing local VRFs, while `redistribute { destination bgp }` feeds only the VRF's CE BGP peers (`BGPConsumer`). Removing `vcfg.hasBGP` alone would cause `processNonBGPLocChange` to withdraw CE BGP routes (since `isNonExportableLocRIBPath` rejects `best.Source == bgpProtocolID`). Design Choices C-4, C-5, and C-6 settle export gating, dual-protocol prefix ownership, and post-restart deferral (AC-8).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform registration, compile-tag (`ze_bgp`, `ze_flowexport`, `ze_isis`, `ze_ospf`), and process-boundary contracts
  -> Decision: Internal and forked plugins share one wire/DirectBridge boundary and one `events.InstancePayload` contract.
  -> Constraint: `internal/core/` packages (`events`, `ddosevent`, `bgp/ribevents`, `iface/events`) must not import `internal/component/` or `internal/plugins/`.
- [ ] `docs/architecture/bgp/README.md` - Primary design doc for multi-VRF `Reactor`, Option B2 single-process BGP plugins, and per-instance keys
  -> Decision: Built-in BGP plugins serve all configured network instances in one process while default-only plugins (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`) stay in `default`.
  -> Constraint: Preserve the published read-only peer list invariant (`r.mu` is never taken on filter-definition or readiness subscriber paths).
- [ ] `docs/architecture/plugin/plugin-system.md` - Option B2 decision, external plugin pinning, and Stage 1-5 startup protocol
  -> Constraint: Keep `bus { endpoint <name> { network-instance <vrf>; } }` pin enforcement intact in `Dispatcher.InstanceTableOf`, and never spawn per-VRF copies of built-in plugins.
- [ ] `docs/architecture/plugin/plugin-relationships.md` - EventBus topic contracts across `bgp`, `interface`, `sysrib`, `redistribute`, and `bmp`
  -> Constraint: Updating `interface:*` or `bgp:*` EventBus payload types must preserve in-process and external plugin event consumers without dropping subscribed events.
- [ ] `docs/architecture/plugin/rib-storage-design.md` - `bgp-rib` storage, L3VPN PE controller, cross-VRF leak snapshots, and best-change emission
  -> Constraint: Multi-VRF `RIBManager` state shares `attrpool` shards zero-copy (`Entry.Clone()` / refcounts) and never re-exports transitive leaks or imported VPN routes unless explicitly preserved with label and underlay table.
- [ ] `docs/architecture/rib/unified-locrib.md` - System Loc-RIB multi-table storage (`locrib.Table(tableID)`) and forked `route-view-*` boundary
  -> Constraint: `locrib.Table.Best(fam, pfx)` is the daemon authority in-process; forked `bgp-rib` must compute an equivalent winner from cached distance/metric state without inventing a second RIB policy.
- [ ] `docs/architecture/api/process-protocol.md` - Pinned-endpoint `events.InstancePayload` filtering and the open gap row for IS-IS, OSPF, interface, and DDoS events
  -> Decision: `events.PayloadNetworkInstance` dispatches every daemon event generically without event-type switches in `internal/component/plugin/server/`.
  -> Constraint: Implementing `events.InstancePayload` across all five AC-4 event families closes and removes the documented gap row in the pinned-endpoint event table.
- [ ] `docs/architecture/api/architecture.md` - `DeliveryGraph`, `CompiledBus`, `InstanceBusPath`, and per-instance bus validation
  -> Constraint: VRF peer paths (`/network/instance/<vrf>/bgp/peer/<name>`) must remain distinct from `/bgp/peer/<name>` and `/bgp/ip/<addr>` across `bus_requirements.go`, `config/graph.go`, and `autoload_reasons.go`.
- [ ] `docs/architecture/config/transaction-protocol.md` - `TxCoordinator` zone apply ordering, `participantsWithoutOperations`, and broadcast rollback phases
  -> Decision: Configuration apply order is governed by dependency order in the transaction protocol, independent of process startup order.
  -> Constraint: AC-5 must order coarse apply and rollback relative to `network-instance` using existing dependency metadata cleanly without coupling apply order to process startup order or breaking rollback teardown.
- [ ] `docs/architecture/flowexport/flow-export-2-flow-records.md` - Conntrack flow reading, `DeltaTracker`, `bgpEnrichBuilder` radix tree swap, and `ConntrackFlow` pipeline
  -> Constraint: Conntrack enrichment must isolate per-instance routing tables cleanly and never attribute `default` AS data to a named-instance flow.
- [ ] `docs/architecture/mpls/mpls-kernel.md` - MPLS L3VPN `OpPop` table binding and `[transport, vpn]` label stacking
  -> Constraint: `sysrib` (`crossTableL3VPNTransport`), `fib-kernel`, and `fib-vpp` already stack labels for VRF routes carrying `Labels` and `NextHopTableID: 254`; unlabeled cross-VRF leak installation of remote VPN routes violates RFC 4364 §5.
- [ ] `docs/guide/network-instances.md` - Operator contract for VRF BGP, default-only plugins (`bmp`), cross-instance `import`, and current mixed-protocol L3VPN limit
  -> Constraint: Update the documented limits and rules in `docs/guide/network-instances.md` to match the final decisions on C-1 through C-6.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc9069.md` - BMP Loc-RIB Peer Type 3 requirements (`RFC9069-x-2`, `RFC9069-x-7`, `RFC9069-5.2.1-1`, `RFC9069-6.1.3-1`)
  -> Constraint: Every Loc-RIB instance conveyed to BMP requires its own emulated Peer Type 3 peer with its instance router-id and VRF/Table Name TLV ("global" for default with zero distinguisher), or else non-default VRFs must not be sent under the default Loc-RIB header.
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPN PE export, §4.3.1 CE RT sanitization, §4.3.2 RT import filtering, §4.3.6 same-PE VRF exchange, and §5 label stacking
  -> Constraint: A remote-PE VPN route forwarded by an intermediate VRF must never be installed unlabeled in another VRF; mixed-protocol VRF export follows installed VRF routes (§4.3.2).
- [ ] `standards/rfc/short/rfc4724.md` - Graceful Restart route selection deferral (`RFC4724-4.1-5`) and stale forwarding preservation
  -> Constraint: Route selection deferral after restart (`Selection_Deferral_Timer` / EoR) governs when restarting CE BGP routes become eligible; AC-8 choice C-6 settles whether non-BGP VRF exports wait with it or export immediately.
- [ ] `standards/rfc/short/rfc7854.md` - BMP Session Lifecycle, Peer Down reason codes, and pre/post-policy framing
  -> Constraint: BMP collectors must never receive VRF Loc-RIB Route Monitoring updates misattributed to default Peer Type 3.

**Key insights:**
- Reconciled against `HEAD`: `reactor_rib_refresh.go` (AC-2) and `ze_bgp_overflow_items` (AC-3) are already fixed; all other items in AC-1..AC-8 remain unfixed or partially fixed, with extra defects uncovered in the same code (`PeerFSMHistory`, `retryHeldOpenSizePeers`, `restore_admission.go`, `ResolveDisseminationOwnersWithRIB`, `repeated_open.go::repeatOpens`, `doctor_plugin_readiness.go`, `busparticipant` VRF `SecondaryIPPath`, AC-4 `AttackOngoing`/`AttackCleared` missing `attackInstance` tracking in `detector.go`, AC-5 `bgp-rpki` rollback missing `disable-validation` + rollback race, AC-6 `replayAllBestPaths` leaving `Table: 0`, and AC-7 BGP-to-non-BGP EventBus leak).
- Note path correction in spec: the config graph is in `internal/component/config/graph.go` (and `internal/component/plugin/server/autoload_reasons.go`), not `internal/component/bgp/config/graph.go`.
- Six genuine design choices (C-1..C-6) remain open for Thomas across AC-6, AC-7, and AC-8; all AC-1..AC-5 behaviors are already fully determined by existing specs, journal contracts, and Option B2 / `events.InstancePayload` invariants.

## Current Behavior (MANDATORY)

**Source files read (against committed HEAD):**
- `internal/component/bgp/reactor/instance.go` - Multi-instance `Reactor` maps (`r.instances`), `canonicalInstance`, `forEachPeerLocked`, `peerMapLocked`, `dynamicGroupsLocked`, `peerKey`, `fwdKey`
- `internal/component/bgp/reactor/forward_pool_congestion.go` - `congestionController` keys `overflowDepths`, `teardownPeer`, `peerGRCapable`, `onTeardown` by bare IP string / `netip.AddrPort`
- `internal/component/bgp/reactor/reactor.go` & `reactor_notify.go` - `New` wires `r.peers`-only `onTeardown` and `peerGRCapable`; `onCongested` / `onResumed` drop instance from callbacks, metrics, and `emitCongestionEvent`; `PeerFSMHistory` reads `r.peers` only; `emitCongestionEventBus` emits raw JSON `map[string]string` with no instance
- `internal/component/bgp/reactor/reactor_api_forward_batch.go` & `reactor_api_batch.go` - `resolveSourceInfo` calls `r.findPeerByAddr` (default-only); `SendRoutes` calls `getMatchingPeersSel` (default-only) with no `SendRoutesInInstance`
- `internal/component/bgp/reactor/dynamic_peer_idle.go` - `scheduleDynamicPeerCleanup` calls `r.findPeerByAddr` instead of `findPeerByAddrInInstance`, stranding idle VRF dynamic members in `max-peers`
- `internal/component/bgp/reactor/source_policy_relax.go` - `verifyImportRelaxation` reads `a.r.peers[next.PeerKey()]` and `verifyDynamicRelaxations` loops `r.dynamicGroups` and `r.peers`
- `internal/component/bgp/reactor/pre_policy_adj_out.go` - `hasPrePolicyAdjRIBOutSubscriber` calls `r.api.PeerScopedProcs` instead of `PeerScopedProcsInInstance`
- `internal/component/bgp/reactor/register_process_replacement.go`, `register_peer_start.go`, `source_policy_reload.go`, `restore_admission.go`, `selected_cleanup.go`, `doctor_recovery_owner.go`, `reactor_dynamic.go`, `dissemination_snapshot.go`, `repeated_open.go`, `register_doctor_open_size.go`, `doctor_plugin_readiness.go` - Default-only `r.peers` and `r.dynamicGroups` loops/maps (`reactor_rib_refresh.go` already uses `*InInstance` helpers)
- `internal/component/plugin/dispatch/command.go` - `findSenderPeerRefusal` builds `"/bgp/ip/" + addr` and calls `ParticipantPathForAddr` without command instance
- `internal/component/bgp/config/implied_filters.go` & `bus_requirements.go` & `internal/component/config/graph.go` & `internal/component/plugin/server/autoload_reasons.go` & `internal/core/bgp/busparticipant/declarations.go` - Implied filters, bus requirement validator (`peerRouteTable = DefaultTableID`, default graph queries), offline `SecondaryIPPath` collision, and `graphNodeIDForBusPath` last-2-segment collapse
- `internal/component/bgp/reactor/reactor_metrics.go` & `forward_pool.go` - `ze_bgp_overflow_items` already uses `overflowDepthsByInstance`; `srcStats` (`ze_bgp_overflow_ratio`) and congestion counters drop instance
- `internal/core/events/instance.go`, `internal/plugins/isis/events.go`, `internal/plugins/ospf/events.go`, `internal/core/ddosevent/event.go`, `internal/plugins/ddos/detect/detector.go`, `internal/component/iface/iface.go`, `internal/core/iface/events/events.go`, `internal/component/bgp/server/events.go`, `internal/component/plugin/server/dispatch.go` - `InstancePayload` dispatcher vs five event families lacking `EventNetworkInstance()`
- `internal/component/bgp/plugins/rpki/rpki_reload.go`, `internal/component/config/transaction/orchestrator.go`, `internal/plugins/networkinstance/register.go` - `changePerInstancePolicy` fails when `participantsWithoutOperations` sorts `"bgp-rpki"` ahead of `"network-instance"`, plus missing rollback `disable-validation` and rollback race
- `internal/component/bgp/plugins/bmp/bmp_locrib.go`, `internal/core/bgp/ribevents/ribevents.go`, `internal/plugins/flowexport/enrichbgp.go`, `internal/plugins/flowexport/exporter.go`, `internal/component/firewall/conntrack_zones.go` - `handleBestChange` and `applyBatch` ignore `NetworkInstance`/`Table`; `conntrack` lacks zone propagation; `replayAllBestPaths` leaves `Table: 0`
- `internal/component/bgp/plugins/rib/rib_leak.go`, `rib_l3vpn_import.go`, `rib_l3vpn_nonbgp.go`, `rib_l3vpn_pe.go`, `internal/plugins/redistribute/instance_import.go` - `captureLeakSnapshot` passes `vpnImported` routes without label or underlay `nextHopTable`; `vcfg.hasBGP` skips all non-BGP VRF L3VPN exports

| AC / Area | HEAD Reconciliation Status | Summary of What Works vs What Remains Broken |
|---|---|---|
| AC-1 (`bgp/reactor`, `plugin/dispatch`) | **STILL UNFIXED** (plus 4 sibling sites) | Composite keys and `*InInstance` helpers exist (`peerMapLocked`, `findPeerByAddrInInstance`, `PeerScopedProcsInInstance`, `ParticipantPathForAddrInInstance`, `peersOfCommandInstance`), and `doctor_congestion.go` already uses `fwdKey`; all 8 named AC-1 sites plus `PeerFSMHistory`, `retryHeldOpenSizePeers`, `restore_admission.go`, and `ResolveDisseminationOwnersWithRIB` still omit instance. |
| AC-2 (`bgp/reactor` loops) | **PARTIALLY FIXED** (1 of 9 fixed, 3 partial, 5 unfixed + 3 extra) | `reactor_rib_refresh.go` is **ALREADY FIXED** (`rib_refresh_instance_test.go`). `register_peer_start.go`, `source_policy_reload.go`, `reactor_dynamic.go` are partially fixed (`forEachPeerLocked` used in some helpers, dynamic group maps/loops still default-only). `register_process_replacement.go`, `restore_admission.go`, `selected_cleanup.go`, `doctor_recovery_owner.go`, `dissemination_snapshot.go` remain unfixed, along with `repeated_open.go::repeatOpens`, `register_doctor_open_size.go`, and `doctor_plugin_readiness.go`. |
| AC-3 (`bgp/config`, `config/graph.go`, `reactor` metrics) | **PARTIALLY FIXED** (`ze_bgp_overflow_items` fixed; views/checks/graph/ratio/counters unfixed) | `ze_bgp_overflow_items` already keys via `overflowDepthsByInstance`. `impliedTargetPathForPeer` already formats `/network/instance/<vrf>/...`, and `provideImpliedBus` visits VRF peers (though colliding on `SecondaryIPPath: "/bgp/ip"`). Implied filter collection, `validateBGPBusRequirements`, `config/graph.go` + `autoload_reasons.go`, `srcStats` (`ze_bgp_overflow_ratio`), and congestion counters remain default-only or instance-colliding. |
| AC-4 (events & `process-protocol.md`) | **STILL UNFIXED** | `events.InstancePayload` and `deliverEventCapturedInInstance` work generically once payloads implement the interface, but IS-IS, OSPF, interface, BGP EoR/congestion/resume, and all four `ddosevent` payloads still return default/`("", true)`, `AttackOngoing`/`AttackCleared` lack `Instance`, `detector.go` omits `attackInstance`, and the gap row in `docs/architecture/api/process-protocol.md` stands. |
| AC-5 (`bgp-rpki` + `network-instance` commit & rollback) | **STILL UNFIXED** | `Dispatcher.InstanceTableOf` still refuses unknown instances correctly, but `participantsWithoutOperations` applies `"bgp-rpki"` before `"network-instance"`, `changePerInstancePolicy` omits `disable-validation` on removed/rolled-back VRFs, and `publishRollback` races `"network-instance"` registry unpublish against `"bgp-rpki"` rollback. |
| AC-6 (`bmp_locrib.go`, `flowexport/enrichbgp.go`) | **STILL UNFIXED** | `ribevents.BestChangeBatch` already carries `NetworkInstance` and `Table` (though `replayAllBestPaths` / `replayBestPaths` leave `Table: 0`), `ze_vrf_conntrack` assigns per-VRF ctnetlink zones `1000..1999`, and `handleBestChange` / `applyBatch` still ignore instance and table. |
| AC-7 (`rib_leak.go`, `ribevents`, `redistribute`) | **STILL UNFIXED** | `l3vpnPEController` skips `vpnImported` routes on re-export (`captureL3VPNSnapshotLocked`), but `captureLeakSnapshot` leaks `vpnImported` routes unlabeled against the wrong table, and `ribevents.BestChangeEntry` omits `NextHopTableID` so BGP-to-non-BGP EventBus leaking also lets `vpnImported` routes slip past `instanceLeaks.applyBatch`. |
| AC-8 (`rib_l3vpn_nonbgp.go`, `rib_l3vpn_pe.go`) | **STILL UNFIXED** | `hasBGP` still disables all non-BGP VRF L3VPN export; `redistribute { destination bgp }` feeds CE peers only; dropping `hasBGP` without separating BGP/non-BGP ownership would withdraw CE BGP routes. |

**Behavior to preserve:**
- Default-instance (`""` / `"default"`) wire formats, EventBus topic names, JSON keys, and single-instance fast paths remain unchanged and zero-allocation where already optimized (`formatCache`, `updateEnvelopeCache`).
- The published read-only peer list discipline (`Reactor.onFilterDefinitionChanged` never takes `r.mu`) and lock-ordering discipline (`r.mu` never held across `fwdPool` waits or blocking session writes).
- `Dispatcher.InstanceTableOf` continues to refuse any command targeting an instance not present in the running configuration, even after AC-5 fixes valid commit ordering.
- `redistribute { destination bgp }` continues to advertise routes to BGP peers of the configured instance via `BGPConsumer`.
- Built-in BGP plugins remain single-process Option B2 servers serving all instances (`plan/records/ruling-vrf-single-process-protocols.md`); external pinned endpoints continue receiving only their pinned instance's events.
- `bmp_locrib.go::handleBestChange` keeps compatibility with both in-process `EventBus` and `plan/release/fixes/spec-bmp-late-attach-and-forked.md` enveloped JSON delivery.

**Behavior to change:**
- Key all remaining AC-1..AC-3 lookups, loops, dynamic-group maps, config graph node IDs, implied filter views, bus-requirement checks, and forward/overflow metrics by canonical network instance (`""` for default, `<vrf>` for named instances).
- Implement `events.InstancePayload` across all five AC-4 event families (including `Instance` tracking on `AttackOngoing` / `AttackCleared` in `detector.go` and removing the gap row in `docs/architecture/api/process-protocol.md`).
- Order coarse `SectionApplyNode` execution in `participantsWithoutOperations` by plugin dependency tiers so `network-instance` publishes instances before dependent consumers apply, dispatch `disable-validation` on removed/rolled-back VRFs in `changePerInstancePolicy`, and hold `network-instance` registry removal until dependent rollbacks finish.
- Implement the selected Thomas design choices for AC-6 (`C-1`, `C-2`), AC-7 (`C-3`), and AC-8 (`C-4`, `C-5`, `C-6`) across `bmp_locrib.go`, `flowexport`, `rib_leak.go`, `ribevents`/`redistribute`, and `rib_l3vpn_*.go`, plus accompanying `docs/guide/` updates.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|---|---|---|---|
| Multi-VRF `Reactor` instance store & iterators | `internal/component/bgp/reactor/instance.go` (`peerKey`, `fwdKey`, `canonicalInstance`, `forEachPeerLocked`, `peerMapLocked`, `dynamicGroupsLocked`, `createdPeersLocked`, `createdPeerMetaLocked`) | Stores per-instance peer, dynamic group, created peer, and listener maps alongside `r.peers` | **Extends:** converts the remaining `r.peers` / `r.dynamicGroups` / `r.releasedDynamicGroups` lookups and loops in AC-1/AC-2 to instance-scoped maps and `forEachPeerLocked` |
| Instance-aware forward overflow key | `internal/component/bgp/reactor/forward_pool.go` (`fwdKey`, `instanceOverflowKey`, `overflowDepthsByInstance`) | Tracks per-`(instance, peerAddr)` worker queues and `ze_bgp_overflow_items` | **Extends:** keys `congestionController`, `weightTracker`, `fwdPool.srcStats`, and `onCongested`/`onResumed` by `(instance, addr)` instead of adding a parallel congestion tracker |
| Instance-scoped delivery graph & dispatch helpers | `internal/component/plugin/busgraph/delivery_graph.go` (`InstanceBusPath`, `ParticipantPathForAddrInInstance`, `ReceiversInInstance`, `PeerRIBFromDisabledAddrInInstance`), `internal/component/plugin/server/delivery_graph.go` (`PeerScopedProcsInInstance`), `internal/component/plugin/dispatch/command.go` (`peersOfCommandInstance`) | Formats and queries VRF-scoped participant paths (`/network/instance/<vrf>/bgp/...`) cleanly | **Extends:** routes `findSenderPeerRefusal`, `hasPrePolicyAdjRIBOutSubscriber`, `drainRestoreImportSubscribers`, `bus_requirements.go`, and `ResolveDisseminationOwnersWithRIB` through these instance-aware helpers |
| Multi-instance `bgp` tree collector & implied-filter seam | `internal/component/config/tree.go` (`config.BGPBlocks`), `internal/component/bgp/config/implied_filters.go` (`ImpliedFiltersFromPeers`, `impliedTargetPathForPeer`), `internal/core/bgp/busparticipant/declarations.go` (`Peers`) | Enumerates top-level and `network/instance/*/bgp` blocks and publishes automatic filters on `\| implied` | **Extends:** iterates `config.BGPBlocks(tree)` in `collectBGPImpliedFilters`, `validateBGPBusRequirements`, and `config/graph.go`, and drops colliding VRF `SecondaryIPPath` in `busparticipant` |
| Generic event instance filter | `internal/core/events/instance.go` (`events.InstancePayload`, `events.PayloadNetworkInstance`), `internal/component/plugin/server/dispatch.go` (`deliverEventCapturedInInstance`) | Filters every daemon event toward pinned external endpoints via `EventNetworkInstance()` without event-type switches | **Extends:** implements `events.InstancePayload` on IS-IS, OSPF, interface, BGP EoR/congestion/resume, and all four DDoS attack event types |
| Plugin topological dependency tiers in transactions | `internal/component/plugin/registry/plugin_graph.go` (`TopologicalTiers`), `internal/component/config/transaction/orchestrator.go` (`tierFn`, `participantsWithoutOperations`) | Orders plugin startup/shutdown and rollback ack collection by plugin dependencies (`Dependencies` / `StartAfter`) | **Extends:** orders `participantsWithoutOperations` coarse apply (and rollback sequencing) using `tierFn` and declares `bgp-rpki -> network-instance` dependency rather than building a second ordering system |
| `BestChangeBatch` instance & table metadata + L3VPN label stacking | `internal/core/bgp/ribevents/ribevents.go` (`BestChangeBatch`), `internal/component/sysrib/sysrib.go` (`crossTableL3VPNTransport`), `internal/component/firewall/conntrack_zones.go` (`BuildVRFConntrackTables`) | Carries `NetworkInstance` and `Table` on best-path events; stacks `[transport, vpn]` MPLS labels in `sysrib`; stamps per-VRF ctnetlink zone `<tableID>` | **Extends:** stamps `Table` on replays too, uses `ze_vrf_conntrack` zones in `flowexport` (`C-2`), uses `NextHopTableID` in `ribevents`/`redistribute` (`C-3`), and reuses unified `locrib.Table.Best` / `selection_deferral.go` for `C-4..C-6` |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "A RADIUS or TACACS+ server that" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `## Subsystems changed` | "Nothing goes to a TACACS+ server" | agrees | Instance-keying design preserves this rule (2026-12-31). |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | "with an address group: a list" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/address-group-owner.md` | Design decisions | `## Subsystems changed` | "Move the bounded change log for" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "modifies an existing config line (such" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Everything on the bus is a" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list written on a participant replaces" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "list limits who may address a" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "A send and a receive allow-list" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "What is written on the participant" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The bus does not arbitrate between" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "One display shows every registered default" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Keep allowing plaintext gNMI on loopback" | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "REST, gRPC and gNMI give no" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "Route distribution that is not normal" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "An origin NLRI that carries an" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "The dissemination role graph is compiled" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/api/architecture.md` | Design decisions | `## Subsystems changed` | "An API config session (REST, gRPC," | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The pipe wins: a command path" | agrees | Instance-keying design preserves this rule (2026-08-21). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answer of the command before it." | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "When BGP graceful restart is enabled," | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "output, a record holding scalar keys" | agrees | Instance-keying design preserves this rule (2026-12-06). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "declared pipes away from" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "MTU, MAC address, and interface/IP migration" | agrees | Instance-keying design preserves this rule (2026-12-06). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "stay: they change the machine's state" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Each operational subject owns one rich," | agrees | Instance-keying design preserves this rule (2026-12-07). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "are standard pipe commands across subjects." | agrees | Instance-keying design preserves this rule (2026-12-07). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "fits the terminal horizontally. Ze uses" | agrees | Instance-keying design preserves this rule (2026-12-07). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Identity-keyed maps no longer exist in" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "peer-row commands: Carry both fields with" | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Uniform route payload shape and pipe" | agrees | Instance-keying design preserves this rule (2026-12-17). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "keys declares one default selector: one" | agrees | Instance-keying design preserves this rule (2026-12-09). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "When the one word typed after" | agrees | Instance-keying design preserves this rule (2026-12-09). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A word left over after a" | agrees | Instance-keying design preserves this rule (2026-12-09). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every command declares, for each of" | agrees | Instance-keying design preserves this rule (2026-12-10). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "key has the BGP address family" | agrees | Instance-keying design preserves this rule (2026-12-10). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Before the first release Ze owes" | agrees | Instance-keying design preserves this rule (2026-12-13). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A command may not register a" | agrees | Instance-keying design preserves this rule (2026-12-10). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A configured object whose name is" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "is an IP form and only" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "is pre-processing: it narrows the command's" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The BGP peers are their own" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answers the peer rows themselves, a" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "answers the BGP summary as the" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "the state cell of each peer" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "as the peer rows do under" | agrees | Instance-keying design preserves this rule (2026-12-15). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "Every operational JSON key and every" | agrees | Instance-keying design preserves this rule (2026-12-17). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "The key still accepts peer selectors," | agrees | Instance-keying design preserves this rule (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "we also want to be able to" | agrees | Instance-keying design preserves this rule (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "selects peers in remote AS 65001." | agrees | Instance-keying design preserves this rule (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "selects a configured name only. A" | agrees | Instance-keying design preserves this rule (2026-12-19). |
| `docs/architecture/api/commands.md` | Design decisions | `## Subsystems changed` | "A named commit holds announcements through" | agrees | Instance-keying design preserves this rule (2026-12-21). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Every engine operation names the message" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Engine-to-plugin event delivery never drops events" | agrees | Instance-keying design preserves this rule (2026-11-25). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "At boot, a plugin that only" | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/architecture/api/process-protocol.md` | Design decisions | `## Subsystems changed` | "Narrow exception to the 2026-11-23 bus-filter" | agrees | Instance-keying design preserves this rule (2026-12-06). |
| `docs/architecture/appliance/device-config.md` | Design decisions | `## Subsystems changed` | "A valid pushed file runs once" | agrees | Instance-keying design preserves this rule (2026-12-31). |
| `docs/architecture/appliance/ota-push.md` | Design decisions | `## Subsystems changed` | "An appliance that has accepted an" | agrees | Instance-keying design preserves this rule (2026-12-31). |
| `docs/architecture/appliance/self-update.md` | Design decisions | `## Subsystems changed` | "The automatic update is for Linux" | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | `## Subsystems changed` | "we should treat process creating routes" | agrees | Instance-keying design preserves this rule (2026-09-18). |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "A peer filtered by IRR does" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `## Subsystems changed` | "Lists refresh at the configured interval." | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Ze excludes BGP route-flap dampening (RFC" | agrees | Instance-keying design preserves this rule (2026-12-02). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "Interface and neighbor change re-advertisement runs" | agrees | Instance-keying design preserves this rule (2026-11-22). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The unit of an interface or" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A peer's link scope is published" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "A commit that removes an address" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `## Subsystems changed` | "The loss of its local address" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "Record the exact count, latest reason" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `## Subsystems changed` | "When next-hop self resolves to an" | agrees | Instance-keying design preserves this rule (2026-12-29). |
| `docs/architecture/cli/command-completion.md` | Design decisions | `## Subsystems changed` | "key that declares a value check" | agrees | Instance-keying design preserves this rule (2026-12-10). |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `## Subsystems changed` | "The token-position rule for operational commands" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `## Subsystems changed` | "The BGP Egress Peer Engineering and" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Whenever a setting has an environment" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Configuration settings remain in their own" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "The precedence order in the first" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "An environment-only bootstrap variable (with its" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Syslog accepts hostnames as well as" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "Ze's logging subsystem names do not" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/environment.md` | Design decisions | `## Subsystems changed` | "{ log { syslog { ..." | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "The short form at the edge" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A list the printer groups into" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A validation hint whose line is" | agrees | Instance-keying design preserves this rule (2026-12-05). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A deactivated list entry never shares" | agrees | Instance-keying design preserves this rule (2026-12-05). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "refuses a config name the folder's" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "of a BGP peer, a group" | agrees | Instance-keying design preserves this rule (2026-12-18). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A BGP configuration where the address" | agrees | Instance-keying design preserves this rule (2026-12-23). |
| `docs/architecture/config/syntax.md` | Design decisions | `## Subsystems changed` | "A duplicate watchdog route, or a" | agrees | Instance-keying design preserves this rule (2026-12-25). |
| `docs/architecture/config/system-update.md` | Design decisions | `## Subsystems changed` | "A Ze release is named YY.WW.DR:" | agrees | Instance-keying design preserves this rule (2026-12-09). |
| `docs/architecture/config/system-update.md` | Design decisions | `## Subsystems changed` | "R in YY.WW.DR is the build's" | agrees | Instance-keying design preserves this rule (2026-12-17). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "we should use/store the hash of" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A fresh download generates the built-in" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The interactive CLI and config editor" | agrees | Instance-keying design preserves this rule (2026-12-02). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The settings a client gives feature" | agrees | Instance-keying design preserves this rule (2026-10-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Move them together with BGP BFD" | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A session editor (SSH, attached console)" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The adoption offer is by identity" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "permission, the one typing the same" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Only the sessions of the same" | agrees | Instance-keying design preserves this rule (2026-12-08). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The config editor's session verbs are" | agrees | Instance-keying design preserves this rule (2026-12-09). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The allow and deny source lists" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "WireGuard, whose socket the kernel holds," | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "is Ze's one named list of" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Refuse the commit: a deny, drop" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "may stand alone in any address" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A deny, drop or reject rule" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The row above that begins" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Every named definition a config references" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An address group names each source" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A list may name a defined" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Alternate names for these lists or" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A nonempty group with no address" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The longest matching prefix wins across" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Equal-length matches on both service lists" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "A management access change that would" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "root against data-plane pruning at startup." | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Investigate chained set lookups and XFRM" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An address group has at most" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "accepts HTTP and HTTPS without a" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "modifier for the complement of membership." | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Refuse inversion on an empty placeholder" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The 2026-12-12 row above is narrowed" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "{ address-pair-group <name> { pair <id>" | agrees | Instance-keying design preserves this rule (2026-12-18). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "as a 6th mutually exclusive firewall-augmented" | agrees | Instance-keying design preserves this rule (2026-12-18). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-12-18 rows above are" | agrees | Instance-keying design preserves this rule (2026-12-20). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When the same YANG structure or" | agrees | Instance-keying design preserves this rule (2026-12-21). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "for the fixed MSS in firewall" | agrees | Instance-keying design preserves this rule (2026-12-21). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Every service that contacts a configured" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The source address of the row" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Ze has no built-in server. It" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An IPsec peer that Ze connects" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Completion lists the well-known public DNS" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "On a service that binds its" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "root protection row above stands with" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "The shared draft of the session" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Pending changes carry no numbers: a" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When Ze cannot tell what the" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "An entry renamed, saved, and renamed" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "When you delete an entry in" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "clears a shared draft that Ze" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "confirms a discard that Ze stopped." | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `## Subsystems changed` | "Resuming a session that clashes with" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A commit fails when it configures" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A configuration that holds such a" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The VPP firewall verifier, not a" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Every data-plane selector names the plane" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "BGP egress next-hop rewriting belongs exclusively" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Egress export chains configure next-hop rewriting" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "are BGP engine steps compiled into" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Within an export chain, explicit next-hop" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "<name> { rule <name> { set" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "applies only to forwarded routes and" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Every automatic filter-chain member Ze inserts" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze always starts. The configuration of" | agrees | Instance-keying design preserves this rule (2026-11-26). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The rule of 2026-11-23 above, that" | agrees | Instance-keying design preserves this rule (2026-11-26). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two rows of 2026-11-26 above" | agrees | Instance-keying design preserves this rule (2026-11-29). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Each plugin registers its own implied" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "fails at boot, ze keeps only" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Keep existing plugin failure handling. This" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "reaches the peers without the reactor" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two reactor commands that write" | agrees | Instance-keying design preserves this rule (2026-12-18). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An incomplete BGP peer definition, an" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "An accepted configuration commit retries every" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "are leaf-lists, so the config editor" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Table-0 MPLS ingress pushes flow through" | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "promises: every authorization store the configuration" | agrees | Instance-keying design preserves this rule (2026-12-09). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "A BGP prefix-list entry may name" | agrees | Instance-keying design preserves this rule (2026-12-11). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze accepts by default a second" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "Ze never starts with a policy" | agrees | Instance-keying design preserves this rule (2026-12-23). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "The two 2026-11-26 and 2026-11-29 rows" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/core-design.md` | Design decisions | `## Subsystems changed` | "By default a long-lived stale route" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "Proactive dataplane drift sweep interval is" | agrees | Instance-keying design preserves this rule (2026-12-31). |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "(IP + MPLS) drift checks compare" | agrees | Instance-keying design preserves this rule (2026-12-31). |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | `## Subsystems changed` | "Dataplane drift checks use one subsystem" | agrees | Instance-keying design preserves this rule (2026-12-31). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "answers a route refresh the way" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "Use the 5.0 format for API" | agrees | Instance-keying design preserves this rule (2026-12-03). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "An ExaBGP script is an ordinary" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "The routes of a migrated ExaBGP" | agrees | Instance-keying design preserves this rule (2026-12-05). |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `## Subsystems changed` | "<flags> <local-as> <remote-as> <conn-id> <peer> <local>" | agrees | Instance-keying design preserves this rule (2026-11-27). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Static policy groups hold values without" | agrees | Instance-keying design preserves this rule (2026-12-12). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "All firewall tables referencing a dynamic" | agrees | Instance-keying design preserves this rule (2026-12-13). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "Refresh the shared expiry of a" | agrees | Instance-keying design preserves this rule (2026-12-13). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "The 2026-12-13 cross-table row above is" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `## Subsystems changed` | "group entries and remaining timeouts across" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/fleet-alarms.md` | Design decisions | `## Subsystems changed` | "For a declared device that has" | agrees | Instance-keying design preserves this rule (2026-11-25). |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "A reload that changes the certificate" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/fleet-config.md` | Design decisions | `## Subsystems changed` | "Thomas chose “Allow first provisioning and" | agrees | Instance-keying design preserves this rule (2026-11-25). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start interfaces first, then configured SSH" | agrees | Instance-keying design preserves this rule (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start eligible routing protocols in ascending" | agrees | Instance-keying design preserves this rule (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Start configured SSH without waiting for" | agrees | Instance-keying design preserves this rule (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Stagger eligible routing protocol starts by" | agrees | Instance-keying design preserves this rule (2026-12-13). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "The three ordering decisions of 2026-12-13" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/hub-architecture.md` | Design decisions | `## Subsystems changed` | "Order BGP in the routing configuration" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `## Subsystems changed` | "plugin) runs inside the daemon only," | agrees | Instance-keying design preserves this rule (2026-12-18). |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `## Subsystems changed` | "D-1, a VPP API loss with" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `## Subsystems changed` | "When Ze adopts the VPP, retained" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `## Subsystems changed` | "inside the single VPP loss timer:" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `## Subsystems changed` | "D-1 (a VPP API loss with" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `## Subsystems changed` | "E-1 (unknown-outcome PPPoE session creation during" | agrees | Instance-keying design preserves this rule (2026-12-30). |
| `docs/architecture/l2tp/bng-5-pppoe.md` | Design decisions | `## Subsystems changed` | "C-1 (configured subscriber rate for PPPoE" | agrees | Instance-keying design preserves this rule (2026-12-30). |
| `docs/architecture/mcp/overview.md` | Design decisions | `## Subsystems changed` | "MCP gives no access to a" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/meta/role.md` | Design decisions | `## Subsystems changed` | "Follow the RFC, BIRD and FRR" | agrees | Instance-keying design preserves this rule (2026-12-07). |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `## Subsystems changed` | "When a primary link fails, fib-kernel" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `## Subsystems changed` | "Fast-reroute metrics are split by layer:" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `## Subsystems changed` | "The looking glass may serve plain" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `## Subsystems changed` | "The web and looking glass use" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `## Subsystems changed` | "A certificate that cannot be presented" | agrees | Instance-keying design preserves this rule (2026-11-26). |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `## Subsystems changed` | "mode the RFC 8522 API under" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | `## Subsystems changed` | "the code should only import subsystem/plugin" | agrees | Instance-keying design preserves this rule (2026-10-21). |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `## Subsystems changed` | "dispatch root are linked only when" | agrees | Instance-keying design preserves this rule (2026-12-19). |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `## Subsystems changed` | "Every shipped optional feature is default-on" | agrees | Instance-keying design preserves this rule (2026-12-21). |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | "With no daemon running, a command" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `## Subsystems changed` | "runs as one VRF-aware process serving" | agrees | Instance-keying design preserves this rule (2026-12-25). |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `## Subsystems changed` | "The RIB owes no order between" | agrees | Instance-keying design preserves this rule (2026-12-04). |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `## Subsystems changed` | "rule must declare an explicit disposition" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `## Subsystems changed` | "rules of a `policy route` run" | agrees | Instance-keying design preserves this rule (2026-12-27). |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `## Subsystems changed` | "An enabled image server names the" | agrees | Instance-keying design preserves this rule (2026-12-22). |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Ze itself never reads or uses" | agrees | Instance-keying design preserves this rule (2026-12-14). |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Ze CLI commands obtain their DNS" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/resolve.md` | Design decisions | `## Subsystems changed` | "Local CLI DNS configuration lives in" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `## Subsystems changed` | "based on the same commit compile and" | agrees | Instance-keying design preserves this rule (2026-12-16). |
| `docs/architecture/route-selection.md` | Design decisions | `## Subsystems changed` | "The BGP RIB resolves next hops" | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/architecture/ssh/fixit-bcrypt-hash-credential.md` | Design decisions | `## Subsystems changed` | "A configuration that no parser reads" | agrees | Instance-keying design preserves this rule (2026-12-29). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "Configuration restore uses the active saved" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "During a live configuration restore, stage" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/storage-backends.md` | Design decisions | `## Subsystems changed` | "Keep the BGP graceful-restart marker beside" | agrees | Instance-keying design preserves this rule (2026-12-01). |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "Each Docker interop suite and scenario" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "End the historical 4.2 api-flow comparison" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/testing/interop.md` | Design decisions | `## Subsystems changed` | "Repair the scoped VPN helper startup" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "A condition-flip rebuild of a direct" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Preserve LLGR_STALE on every further advertisement" | agrees | Instance-keying design preserves this rule (2026-10-14). |
| `docs/architecture/update-building.md` | Design decisions | `## Subsystems changed` | "Toward an IBGP neighbour without LLGR" | agrees | Instance-keying design preserves this rule (2026-10-14). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "No default: refuse to start Looking" | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Login form + session cookie (matching" | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Gate the JSON API under the" | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "Enforce each authenticated user's RBAC profile" | agrees | Instance-keying design preserves this rule (2026-11-24). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "A browser that presents no credential" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The shared-secret authentication mode, and the" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The looking glass is a public" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The RFC 8522 API follows the" | agrees | Instance-keying design preserves this rule (2026-11-30). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "The daemon's own web editor passes" | agrees | Instance-keying design preserves this rule (2026-12-29). |
| `docs/architecture/web-interface.md` | Design decisions | `## Subsystems changed` | "writes an audit row, forced or" | agrees | Instance-keying design preserves this rule (2026-12-29). |
| `docs/features/interfaces.md` | Design decisions | `## Subsystems changed` | "claims every discovered device by default," | agrees | Instance-keying design preserves this rule (2026-11-22). |
| `docs/features/interfaces.md` | Design decisions | `## Subsystems changed` | "Anything else, an empty line included," | agrees | Instance-keying design preserves this rule (2026-11-22). |
| `docs/features/interfaces.md` | Design decisions | `## Subsystems changed` | "MTU, MAC address, and interface/IP migration" | agrees | Instance-keying design preserves this rule (2026-12-06). |
| `docs/guide/graceful-restart.md` | Design decisions | `## Subsystems changed` | "Graceful Restart and Long-Lived Graceful Restart" | agrees | Instance-keying design preserves this rule (2026-11-22). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Ze refuses to run VPP unmanaged." | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Ze knows how to manage and" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "when the VPP process is alive," | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "could have crashed or stopped forwarding," | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "One timer: the alive test and" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "soon as a loss is declared," | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "has exactly two forms. (1) Inside" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Blackholing during the restart is accepted." | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "systemd configuration: Ze cannot be sure" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Two limits. The alive test and" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Form (1) adopts on the presence" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "A recovery deadline and a crash-loop" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "After a withdrawal Ze keeps retrying" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "The VPP loss itself triggers no" | agrees | Instance-keying design preserves this rule (2026-11-23). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "and used while it works; any" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "own VPP build is always shipped" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Ze starts only its own VPP," | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Every Ze patch is ported to" | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "no setting that leaves it out." | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "package follows Debian Policy for file" | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "VPP is post-release. The first release" | agrees | Instance-keying design preserves this rule (2026-11-28). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Ze starts VPP only in a" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Who starts VPP and which VPP" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "program carries Ze's VPP and the" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Without Ze's own VPP, Ze refuses" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "A DEB, an RPM and every" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Ze does not work with a" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "The time between two tries to" | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "After a withdrawal for repeated crashes," | agrees | Instance-keying design preserves this rule (2026-12-24). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "Ze detects how to start VPP," | agrees | Instance-keying design preserves this rule (2026-12-28). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "When a new Ze finds the" | agrees | Instance-keying design preserves this rule (2026-12-28). |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `## Subsystems changed` | "appliance image carries Ze's VPP unless" | agrees | Instance-keying design preserves this rule (2026-12-31). |
| `docs/architecture/api/process-protocol.md` | Optional `network-instance` Wire Contract | `## Subsystems changed` (`internal/component/plugin/server`) | "Any other, `isis`, `ospf` and `interface` events included" | agrees | AC-4 implements `events.InstancePayload` on IS-IS, OSPF, interface, BGP EoR/congestion/resume, and all four DDoS payloads and removes this documented gap row in the same change. |
| `standards/rfc/short/rfc9069.md` | Compliance Checklist | `## Subsystems changed` (`internal/component/bgp/plugins/bmp`) | "[RFC9069-x-2] [MUST] There MUST be at least one emulated peer for each Loc-RIB instance, such as with VRFs. (§6.1.1)" | agrees | Design Choice C-1 decides between keeping `bgp-bmp` strictly default-only (filtering non-default batches out before emitting under `"global"`) or adding per-VRF emulated Peer Type 3 peers; never emits VRF routes under the default Loc-RIB header. |
| `standards/rfc/short/rfc9069.md` | Compliance Checklist | `## Subsystems changed` (`internal/component/bgp/plugins/bmp`) | "[RFC9069-x-7] [MUST] Peer BGP ID: Set the ID to the router-id of the VRF instance if VRF is used; otherwise, set to the global instance router-id. (§5.1)" | agrees | Under C-1(a) only the global instance is conveyed using the global router-id; under C-1(b) each VRF emulated peer sets Peer BGP ID to that VRF instance's configured router-id. |
| `standards/rfc/short/rfc9069.md` | Compliance Checklist | `## Subsystems changed` (`internal/component/bgp/plugins/bmp`) | "[RFC9069-5.2.1-1] [MUST] Type = 3: VRF/Table Name. The Information field contains a UTF-8 string whose value MUST be equal to the value of the VRF or table name" | agrees | Preserves `"global"` with zero distinguisher exclusively for the default Loc-RIB and never tags non-default VRF routes with `"global"`. |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | `## Subsystems changed` (`internal/component/bgp/plugins/rib`) | "[RFC4364-4.3.1-1] [MUST] If the CE is allowed to attach RTs to its routes, the PE MUST filter out all routes that contain RTs that the customer is not allowed to use. (§4.3.1)" | agrees | Preserves `sanitizeCEExtCommunities` (`allow-ce` filtering) on CE-originated routes under AC-8 (`ceBest` slot) while leaving non-BGP VRF routes free of CE RT leakage. |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | `## Subsystems changed` (`internal/component/bgp/plugins/rib`) | "[RFC4364-4.3.1-2] [MUST] If the CE is not allowed to attach RTs to its routes, but does so anyway, the PE MUST remove the RT before converting the customer's route to a VPN- IPv4 route. (§4.3.1)" | agrees | Keeps CE RT stripping intact when a BGP-enabled VRF exports CE BGP routes alongside connected, static, OSPF, and IS-IS routes under AC-8. |
| `standards/rfc/short/rfc4364.md` | Compliance Checklist | `## Subsystems changed` (`internal/component/bgp/plugins/rib`) | "[RFC4364-4.3.2-6] [MAY] The PE may distribute the exact set of routes that appears in the VRF, or it may perform summarization and distribute aggregates of those routes, or it may do some of one and some of the other. (§4.3.2)" | agrees | Authorizes exporting non-BGP VRF routes (`C-4`) installed in a BGP-enabled VRF (`C-5`) to VPNv4/VPNv6 and importing VRFs cleanly. |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- **AC-1 / AC-2 / AC-3:** YANG configuration commits under `bgp` and `network { instance <vrf> { bgp { ... } } }`, forward pool worker backpressure/teardown/resume callbacks, peer FSM/idle/hold transitions, process restart recovery, and CLI/plugin commands dispatched via `Dispatcher`.
- **AC-4:** Protocol state transitions and attack lifecycle callbacks emitted through EventBus / `deliverEventCapturedInInstance` (`internal/plugins/isis`, `internal/plugins/ospf`, `internal/plugins/iface/{netlink,vpp,dhcp}`, `internal/component/iface`, `internal/component/bgp/{server,reactor}`, `internal/plugins/ddos/detect`).
- **AC-5:** Config reload and late-failure rollback transactions in `TxCoordinator` (`internal/component/config/transaction/orchestrator.go`) when adding/removing `network { instance <vrf> { bgp { rpki { ... } } } }` alongside active RPKI caches.
- **AC-6 / AC-7 / AC-8:** `bgp-rib` best-path elections and full-table replays (`ribevents.BestChangeBatch`), Linux conntrack dumps and destroy events (`flowexport/conntrack`), `vrfLeaks` (`rib_leak.go`, `redistribute/instance_import.go`), and `locrib.Table(tableID)` / `redistevents` changes entering `l3vpnPEController` (`rib_l3vpn_pe.go`, `rib_l3vpn_nonbgp.go`).

### Transformation Path
1. **AC-1 / AC-2 (`bgp/reactor`, `plugin/dispatch`):** Every peer lookup and congestion/weight key normalizes `instance := canonicalInstance(name)` into composite `(instance, addr)` / `peerKey` / `fwdKey` / `instanceOverflowKey`; every reactor sweep iterates `r.forEachPeerLocked` and per-instance dynamic-group maps (`dynamicGroupsLocked`, `releasedDynamicGroupsLocked`); `findSenderPeerRefusal` qualifies paths using `peersOfCommandInstance` and `ParticipantPathForAddrInInstance`.
2. **AC-3 (`bgp/config`, `config/graph.go`, `plugin/server`, `reactor`):** `collectBGPImpliedFilters` and `validateBGPBusRequirements` iterate `config.BGPBlocks(tree)`, carrying each block's instance and `tableID` into `checkRedistributionRequirements` and `*InInstance` graph queries; `busparticipant.Peers()` omits colliding `/bgp/ip` secondary paths on VRF templates; `config/graph.go` (`addBGPEdges`, `addAddressUsageEdges`, `graphNodeIDForBusPath`) and `autoload_reasons.go` (`graphNodeIDForOfflineBusPath`) key nodes by full canonical instance-prefixed ID; `fwdPool.srcStats` and congestion metrics pass `key.instance` cleanly to `metricInstanceLabel`.
3. **AC-4 (`core/events`, protocol/ddos/iface emitters):** Each payload struct implements `events.InstancePayload` (`EventNetworkInstance() (string, bool)`), emitting JSON `"network-instance"` (omitted for default) so `Server.deliverEventCapturedInInstance` routes events only to matching pinned endpoints (and unpinned endpoints). For `interface:*`, typed structs replace untyped `map[string]any` / raw JSON strings after migrating in-process `events.AsString` subscribers (or carrying typed decoding cleanly). For DDoS, `detector.go` records `attackInstance` per active incident so `AttackOngoing` and `AttackCleared` carry the same `Instance` as `AttackDetected` and `AttackCharacterized`.
4. **AC-5 (`rpki`, `config/transaction`):** `bgp-rpki` declares `"network-instance"` in its dependencies; `participantsWithoutOperations` orders coarse section applies via `tierFn` so `network-instance` always publishes newly added instances before `bgp-rpki` calls `DispatchCommandArgsInInstance(..., "request bgp adj-rib-in enable-validation", ...)`. On rollback, `changePerInstancePolicy` dispatches `disable-validation` for removed/added-then-rolled-back VRFs and `network-instance` finishes dependent rollbacks before removing the instance from its registry.
5. **AC-6 (`bmp`, `flowexport`, `rib`):** `ribPlugin.replayAllBestPaths` and `RIBManager.replayBestPaths` stamp `Table` on replay batches alongside `NetworkInstance`. Under C-1 and C-2, `bmpPlugin.handleBestChange` and `flowexport/enrichbgp.go::applyBatch` isolate default vs VRF best-path streams so neither pollutes `default` collectors or flow enrichment.
6. **AC-7 (`rib_leak.go`, `ribevents`, `redistribute`):** Under C-3, `captureLeakSnapshot`, `collectNativeBestLeaks`, and `ribevents.BestChangeEntry -> redistevents.RouteChangeEntry` keep transitive `vpnImported` isolation uniform (`NextHopTableID != 0`) across both direct BGP-to-BGP leaks and EventBus leaks.
7. **AC-8 (`rib_l3vpn_pe.go`, `rib_l3vpn_nonbgp.go`):** Under C-4, C-5, and C-6, `l3vpnPEController` maintains distinct `ceBest` and `nonBGPBest` slots per `(vrfName, fam, pfx)` and runs one `reconcileVRFExport` driven by the unified Loc-RIB winner (respecting C-6 deferral during restart).

### Boundaries Crossed
| Boundary | How | Verified |
|---|---|---|
| Core leaf packages <-> Daemon engine | `events.InstancePayload`, `ribevents.BestChangeBatch`, `ddosevent`, `iface/events` | No (at implementation) |
| Daemon `Server` <-> Internal / Forked plugins (`bgp-bmp`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-rib`, `ddos-*`, external endpoints) | `deliverEventCapturedInInstance` (EventBus + JSON envelope), `DispatchCommandArgsInInstance`, `applyBatch` | No (at implementation) |
| `bgp-rib` <-> `sysrib` <-> `fib-kernel` / `fib-vpp` | `locrib.Table(tableID)`, `routeinstall.Sink`, `NextHopTableID` + `Labels` | No (at implementation) |
| Linux kernel ctnetlink <-> `flowexport` (`ze_vrf_conntrack`) | Netlink conntrack dump / destroy zone attribute -> `ConntrackFlow` | No (at implementation) |

### Changed-Wire Census

**Search evidence:** Whole-repository search via `git grep` across `internal/`, `pkg/`, `cmd/`, `test/`, `scripts/`, `examples/`, `docs/`, and non-Go files (`*.sh`, `*.py`, `*.ci`, `*.yaml`, `*.yml`, `*.json`). Positive controls verified: search terms `ddosevent.`, `attack-detected`, `ifaceevents.`, `EventSessionUp`, `EventNeighborUp`, `EventEOR`, `EventCongested`, `EventResumed`, and `BestChangeBatch` matched every known Go producer (`internal/plugins/ddos/detect/register.go`, `internal/plugins/isis/events.go`, `internal/plugins/ospf/events.go`, `internal/component/bgp/server/events.go`, `internal/component/bgp/reactor/reactor.go`, `internal/component/bgp/plugins/rib/rib_bestchange.go`) and known Go consumers (`internal/plugins/ddos/{local,flowspec,flowtriq,observe}`, `internal/plugins/flowexport/register.go`, `internal/plugins/connected/eventbus.go`, `internal/plugins/ospf/transport/transport.go`, `internal/component/bgp/plugins/bmp/bmp_locrib.go`, `internal/test/fixture/register_vpp_event_subscription.go`). Zero shell scripts or Python scripts in the repo parse these internal EventBus JSON payloads directly.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|---|---|---|---|---|
| `ddos-detect:attack-{detected,characterized,ongoing,cleared}` | writer | `internal/plugins/ddos/detect/characterize.go` (`emitDetected`, `emitCharacterized`, `characterizeFromFlows`) & `detector.go` (`applyTick`, `emitPending`, `emitCleared`) & `internal/core/ddosevent/delivery.go` (`Deliver`, `emitDelivered`) | Emits typed `ddosevent.Attack*` payloads; `Detected`/`Characterized` set `Instance` without `InstancePayload`; `Ongoing`/`Cleared` omit `Instance` | Change: implement `events.InstancePayload` on all 4 structs in `internal/core/ddosevent/event.go`, persist `attackInstance` in `detector.go` for `Ongoing`/`Cleared`; preserve JSON tags |
| `ddos-detect:attack-{detected,characterized,ongoing,cleared}` | writer (test fixture) | `internal/test/fixture/register_flowtriq_server.go`, `internal/test/plugins/fakeddos/fakeddos.go` | Emits test JSON payloads via `EmitEventApplied` | Preserve compatible JSON shape (`network-instance` optional) |
| `ddos-detect:attack-{detected,characterized,ongoing,cleared}` | reader | `internal/plugins/ddos/{local,flowspec,flowtriq,observe}`, `internal/plugins/flowexport/register.go`, external pinned endpoints | Subscribe via `ddosevent` typed handles (`observe/store.go` already reads `e.Instance`); external endpoints receive filtered JSON envelopes via `deliverEventCapturedInInstance` | Preserve existing Go field consumers; pinned endpoints now gain VRF isolation and receive `Ongoing`/`Cleared` accurately |
| `isis:{session-up,session-down,lsp-change}` | writer | `internal/plugins/isis/events.go` (`eventSink.SessionUp`, `SessionDown`), `lsdb_wiring.go` (`publishLSPChange`) | Typed `events.Register[*SessionEvent]` / `LSPChangeEvent`; `eventSink` already holds `s.instance` (`lsdb_wiring.go` holds `e.networkInstance`) without copying into payloads | Change: add `NetworkInstance` (`json:"network-instance,omitempty"`) and `EventNetworkInstance()` on `SessionEvent` and `LSPChangeEvent` |
| `isis:{session-up,session-down,lsp-change}` | reader | External/pinned plugin endpoints via process protocol (`Server.deliverEventCapturedInInstance`); zero non-test Go EventBus readers found | `git grep` confirms only test/process-protocol consumers | Change delivery scoping cleanly via `events.InstancePayload`; JSON wire keeps existing fields plus optional `network-instance` |
| `ospf:{neighbor-up,neighbor-down,spf-run,lsdb-change,interface-state,dr-change,neighbor-change,last-key-expiration}` | writer | `internal/plugins/ospf/events.go` (`emitNeighbor`, `lastKeyExpired`, `emit`) | Typed `events.Register`; `eventSink` currently takes `bus` without `instance` | Change: pass `instance` into `newEventSink`, stamp `NetworkInstance` (`json:"network-instance,omitempty"`), implement `events.InstancePayload` on all 5 structs |
| `ospf:*` | reader | External/pinned plugin endpoints via process protocol (`Server.deliverEventCapturedInInstance`); zero non-test Go EventBus readers found | `git grep` confirms only test/process-protocol consumers | Change delivery scoping cleanly via `events.InstancePayload`; JSON wire keeps existing fields plus optional `network-instance` |
| `bgp:{eor,congested,resumed}` | writer | `internal/component/bgp/server/events.go` (`onEORReceived` -> `eorEventBus.Emit`), `internal/component/bgp/reactor/reactor.go` (`emitCongestionEventBus`) | Both emit raw JSON `string` (`map[string]string`) with `emitter == nil`; `onEORReceived`/`onPeerCongestionChange` separately format peer-scoped lines with `NetworkInstance` | Change: register typed EventBus payloads with `NetworkInstance` + `events.InstancePayload` so EventBus `bgp:{eor,congested,resumed}` carries `network-instance` too |
| `bgp:{eor,congested,resumed}` | reader | Process protocol / pinned endpoints via `deliverEventCapturedInInstance` (and peer-scoped `formatCache`); zero non-test Go EventBus subscribers found | `git grep` confirms external/plugin subscribers read JSON | Preserve existing keys (`peer` / EOR fields) plus optional `network-instance` |
| `interface:{created,up,down,addr-added,addr-removed,instance-addr-added,instance-addr-removed,dhcp-*,router-*,nd-user-option,rollback}` | writer | `internal/plugins/iface/netlink/{monitor_linux.go,monitor_instance_linux.go,monitor_router_linux.go,nduseropt_linux.go}`, `internal/plugins/iface/vpp/{monitor.go,ifacevpp.go}`, `internal/plugins/iface/dhcp/{dhcp_linux.go,dhcp_replay_linux.go}`, `internal/component/iface/register.go` | Currently emit raw JSON `string` (`eb.Emit`) without `network-instance` or `events.InstancePayload` | Change: stamp `network-instance` and resolve `InstancePayload` via typed event registration (plus migrate in-process `events.AsString` readers or decode uniformly) |
| `interface:*` | reader | `internal/component/iface/{link_queue.go,register.go,resolve.go,unnumbered_donor.go}`, `internal/component/bgp/plugins/{bmp,rpki}/vrf_follow.go`, `internal/component/ike/engine/dynamic_wan.go`, `internal/component/sysctl/devices.go`, `internal/core/vrffollow/follower.go`, `internal/plugins/{connected,fib/kernel,firewall/vpp,ntp,ospf/transport,ospf/v3/transport,policyroute,rsvpte}`, `internal/test/fixture/{register_vpp_event_subscription.go,vpp_fixture_firewall_wait.go}`, external endpoints | Non-test Go readers use `events.AsString` -> `json.Unmarshal`; fixtures/external endpoints read enveloped JSON | Migrate/preserve all readers cleanly so neither `doctor-internal-defect` (`AsString` type mismatch) nor external JSON format breaks |
| `bgp-rib:best-change` | writer | `internal/component/bgp/plugins/rib/rib_bestchange.go` (`emitBestChanges`), `rib_vrf_runtime.go` (`replayAllBestPaths`, `replayBestPaths`) | Incremental batches set both `NetworkInstance` and `Table`; replay paths leave `Table: 0`; `BestChangeEntry` omits `NextHopTableID` | Change: populate `Table` on replays (`C-2`), add `NextHopTableID` on `BestChangeEntry` if `C-3(a)` or `Labels` if `C-3(b)` |
| `bgp-rib:best-change` | reader | `internal/component/bgp/plugins/bmp/bmp_locrib.go` (`handleBestChange`), `internal/plugins/flowexport/enrichbgp.go` (`applyBatch`), `internal/component/bgp/redistribute/producer.go` (`EmitBestChange`), `internal/plugins/redistribute/instance_import.go`, external endpoints | `handleBestChange` and `applyBatch` ignore `NetworkInstance`/`Table`; `EmitBestChange` sets `NextHopTableID: 0` | Change per `C-1`, `C-2`, and `C-3` so default and VRF best changes remain isolated and non-transitive |

### Integration Points
- `internal/component/bgp/reactor/instance.go` (`forEachPeerLocked`, `peerMapLocked`, `dynamicGroupsLocked`, `findPeerByAddrInInstance`) - Single source of truth for per-instance peer and dynamic-group state across AC-1 and AC-2.
- `internal/component/plugin/server/dissemination.go` (`ResolveDisseminationOwnersWithRIB`) & `internal/component/bgp/reactor/dissemination_snapshot.go` - Key dissemination owner resolution by `(instance, addr)` instead of bare IP so overlapping IPs never overwrite each other.
- `internal/component/bgp/config/implied_filters.go`, `bus_requirements.go`, `internal/component/config/graph.go`, `internal/component/plugin/server/autoload_reasons.go`, `internal/core/bgp/busparticipant/declarations.go` - Enumerate `config.BGPBlocks(tree)` uniformly and isolate bus/graph IDs by instance.
- `internal/component/config/transaction/orchestrator.go` (`participantsWithoutOperations`, rollback sequencing) & `internal/component/bgp/plugins/rpki/` (`register.go`, `rpki_reload.go`) - Coordinate `network-instance` and `bgp-rpki` across both apply and rollback.
- `internal/component/bgp/plugins/rib/` (`rib_leak.go`, `rib_l3vpn_pe.go`, `rib_l3vpn_nonbgp.go`), `internal/component/bgp/plugins/bmp/bmp_locrib.go`, `internal/plugins/flowexport/{enrichbgp.go,exporter.go,conntrack/}` - Implement the Thomas decisions C-1 through C-6.

### Architectural Verification
| Check | Holds? | Evidence |
|---|---|---|
| No bypassed layers (data flows through the intended path) | Yes | Events flow through `events.PayloadNetworkInstance` and `deliverEventCapturedInInstance`; RPKI ordering uses `TxCoordinator` dependency tiers rather than direct `ni.GetRegistry` shortcuts |
| No unintended coupling (components stay isolated) | Yes | `internal/core/{events,ddosevent,iface/events,bgp/ribevents}` remain dependency-free leaf packages; `bgp-rpki` continues reaching `bgp-adj-rib-in` via `DispatchCommandArgsInInstance` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `forEachPeerLocked`, `overflowDepthsByInstance`, `InstanceBusPath`, `ParticipantPathForAddrInInstance`, `PeerScopedProcsInInstance`, `config.BGPBlocks`, `TopologicalTiers`, and `events.InstancePayload` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Shared `attrpool.Handle` and pooled buffers (`WireUpdate`, `UpdateBuilder`) stay untouched; AC-8 reuses `storage.RouteEntry` refs cleanly |
| Registration over hardcoding, outbound | Yes | Events register through typed `events.Register`; `bgp-rpki` dependency declares via existing `registry.Registration.Dependencies` |
| Registration over hardcoding, inbound | Yes | `Server.deliverEventCapturedInInstance` and `TxCoordinator` query `events.InstancePayload` and `tierFn` generically without naming `isis`, `ospf`, `bgp-rpki`, or `ddos-detect` in switches |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|---|---|---|---|---|---|
| A-1 | Linux `ze_vrf_conntrack` assigns original-direction conntrack zone `<tableID>` (`1000..1999`) for VRF traffic while keeping `default` in zone `0`, and ctnetlink exposes that zone via `CTA_TUPLE_ZONE` / `CTA_ZONE` | `internal/component/firewall/conntrack_zones.go` (`BuildVRFConntrackTables`), `github.com/vishvananda/netlink` `ConntrackFlow.Zone` | Under `C-2(a)` VRF flows arrive as zone `0` and fall back or miss enrichment; under `C-2(b)` zone gating fails when firewall/conntrack zones are absent | Linux netns integration test verifying live `ze_vrf_conntrack` `ConntrackFlow.Zone` readback | unvalidated |
| A-2 | Migrating `interface:*` events from raw JSON `string` (`eb.Emit`) to typed `events.Register[T]` payloads will not trigger `doctor-internal-defect` once every non-test `events.AsString` caller is updated to typed handles or `PayloadNetworkInstance` extraction handles typed events without breaking string subscribers | `internal/core/events/typed.go`, `internal/component/iface/`, `internal/plugins/ospf/transport/` | Any unmigrated `events.AsString` subscriber silently drops `interface:*` events and logs `doctor-internal-defect` | Repo-wide `git grep events.AsString` check plus unit/integration suite across interface/OSPF/VRF followers | unvalidated |
| A-3 | `plan/release/fixes/spec-bmp-late-attach-and-forked.md` routes forked JSON `bgp-rib:best-change` batches into `bmpPlugin.handleBestChange` after unmarshaling `ribevents.BestChangeBatch` | `plan/release/fixes/spec-bmp-late-attach-and-forked.md`, `internal/component/bgp/plugins/bmp/bmp_locrib.go` | A separate JSON handler would miss the `C-1` instance guard | Inspection + unit test covering both EventBus and JSON `OnEvent` paths | unvalidated |
| A-4 | Stamping `Table: mgr.tableNumber()` inside `ribPlugin.replayAllBestPaths` and `RIBManager.replayBestPaths` keeps all external `bgp-rib:best-change` consumers backward-compatible (`table` is already an optional field on `BestChangeBatch`) | `internal/core/bgp/ribevents/ribevents.go` (`BestChangeBatch`), `internal/component/bgp/plugins/rib/rib_vrf_runtime.go` | Minimal JSON addition (`"table": 1001`); zero schema breakage expected | Unit test asserting `replayAllBestPaths` carries `Table` for both `default` (`254`) and VRF (`1000..1999`) | unvalidated |
| A-5 | `Server.ResolveDisseminationOwnersWithRIB` can be refactored to key by `(instance, addr)` or called strictly per-instance without breaking non-VRF dissemination callers | `internal/component/plugin/server/dissemination.go`, `internal/component/bgp/reactor/dissemination_snapshot.go` | Simultaneous `default` + `red` overlapping-IP peer batches overwrite each other's owner maps | Unit test running `ResolveDisseminationOwnersWithRIB` with overlapping IPs across `default` and `red` | unvalidated |
| A-6 | Ordering `participantsWithoutOperations` by plugin dependency tier and ordering `network-instance` rollback after dependent rollbacks requires no new registry field beyond `Dependencies` / `tierFn` | `internal/component/config/transaction/orchestrator.go`, `internal/component/plugin/registry/plugin_graph.go` | Another dependency cycle or a separate non-`Dependencies` participant would mis-order | Unit test adding and rolling back `network { instance red { bgp { rpki ... } } }` | unvalidated |
| A-7 | In forked `bgp-rib` mode (`locrib.DefaultTables() == nil`), `ctrl.distances`, `redistevents` entries, and `ceBest` hold sufficient information for `C-5` (`reconcileVRFExport`) to match in-process `locrib.Table.Best` unless daemon-side import filters alter AD (then documented as a forked caveat) | `internal/component/bgp/plugins/rib/rib_l3vpn_pe.go`, `rib_l3vpn_nonbgp.go` | Forked mode could diverge from in-process only if an import policy overrides admin distance | Paired unit tests comparing in-process and forked L3VPN export precedence | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|---|---|---|---|
| R-1 | Deadlock or race between `fwdPool` workers and `r.mu` when looking up peer instance inside `onCongested` / `onResumed` / `teardownPeer` | Lock-order sanitizer or hang under congestion unit test | Store `instance` directly in `fwdKey`, `weightTracker`, and `congestionController` keys so `shouldDeny`, `overflowDepthsByInstance`, and `weightTracker` never need `r.mu` |
| R-2 | Partial migration of `interface:*` from raw strings breaks a subscriber still using `events.AsString` | `doctor-internal-defect` logged during `test/plugin/` or `test/vpp/` runs | Exhaustively enumerate every `events.AsString` site in the Changed-Wire Census and convert or test every subscriber in Phase 4 |
| R-3 | Dropping `red` replay batches in `bmp_locrib.go` under `C-1(a)` starves a collector's default dump idle deadline during a large VRF replay | `bmp-locrib` dump times out at 30s (`locRIBDumpIdleTimeout`) when VRFs hold many routes | Touch `claimDumpScope(batch.ReplayID)` timer heartbeat (or send dump scopes default-filtered from `bgp-rib`) before discarding non-default routes |
| R-4 | `resolveDisseminationSettingsWithRIB` or `config/graph.go` node-ID disambiguation breaks callers expecting `/bgp/peer/<name>` to appear as `peer/<name>` in single-instance graphs | Existing `config/graph_test.go` or web topology tests fail | Keep `default` instance node IDs (`peer/<name>`, `group/<name>`) stable while qualifying non-default instances (`network/instance/<vrf>/peer/<name>`, `network/instance/<vrf>/group/<name>`) |
| R-5 | Removing `vcfg.hasBGP` under AC-8 causes CE BGP routes to be withdrawn by `processNonBGPLocChange` or non-BGP routes to churn during GR | `ni-l3vpn-pe` or `l3vpn-pe-frr` loses CE routes after non-BGP route change or restart | Keep separate `ceBest` and `nonBGPBest` state behind single `reconcileVRFExport` (`C-5`) and gate non-BGP export on per-family deferral (`C-6`) |
| R-6 | Under `C-3(b)` (if chosen instead of `C-3(a)`), table `254` next-hop withdrawal does not re-evaluate leaked VPN routes in `blue` | Stale leaked route remains installed in `blue` after underlay LSP/route disappears | Extend `reevaluateDefaultTableBGPVRFImports` to trigger leak re-selection for VRF leaks with `nextHopTable == 254` (or avoid entirely via recommended `C-3(a)`) |
| R-7 | `flowexport` conntrack `CTA_TUPLE_ZONE` vs `CTA_ZONE` differs across Linux kernel / `vishvananda/netlink` versions when `ze_vrf_conntrack` sets `ct original zone` | `FlowEntry.Zone` reads `0` for VRF traffic on Linux | Verify attribute parsing in a real netns Linux integration test with `ze_vrf_conntrack` active and parse both `CTA_ZONE` and `CTA_TUPLE_ORIG/CTA_TUPLE_ZONE` as needed |
| R-8 | RPKI `changePerInstancePolicy` rollback leaves `bgp-adj-rib-in` validation stuck on if `disable-validation` is omitted or refused during rollback | `show bgp adj-rib-in` or `test/reload/` shows VRF still validating after rolled-back commit | Dispatch `disable-validation` for removed/added-then-rolled-back VRFs before `network-instance` unpublishes registry entries on rollback |

## Blast Radius

| Question | Answer |
|---|---|
| What breaks if this is wrong? | Cross-instance session teardowns, stranded dynamic peer limits, silently rejected VRF commits with RPKI active, leaked VPN or AS enrichment data across VRFs, or missed pinned-endpoint DDoS/IGP/interface events |
| How is it reverted? | Pure Go/spec changes across internal packages and leaf event structs; revertible via standard git commit revert without persistent schema or disk migration |
| Who else touches this path? | `plan/release/fixes/spec-bmp-late-attach-and-forked.md` also calls `bmpPlugin.handleBestChange` (shared handler, compatible contract) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | -> | Feature Code | Test |
|---|---|---|---|
| `fwdPool` congestion / teardown / `EmitCongestionEvent` / `SendRoutesInInstance` / `scheduleDynamicPeerCleanup` / `verifyImportRelaxations` / `hasPrePolicyAdjRIBOutSubscriber` / `findSenderPeerRefusal` | -> | Instance-keyed `Reactor` & `Dispatcher` lookups (`AC-1`) | `TestAC1InstanceKeyedLookupsIsolateOverlappingDefaultAndVRF` |
| Process replacement, peer start, source policy reload, restore admission, selected cleanup, recovery owner, dynamic swap, dissemination snapshot, open-size doctor | -> | `forEachPeerLocked` & per-instance maps across every VRF (`AC-2`) | `TestAC2ReactorLoopsVisitNonDefaultVRFPeers` |
| `ze show config \| implied`, commit `BusRequirementValidator`, `config.BuildGraph`, `fwdPool` metrics | -> | `BGPBlocks` iteration, instance-scoped graph IDs, instance-labeled metrics (`AC-3`) | `TestAC3VRFImpliedBusChecksGraphAndMetrics` |
| `Server.deliverEventCapturedInInstance` with pinned `default` and `red` endpoints | -> | `events.InstancePayload` across IS-IS, OSPF, interface, BGP EoR/congestion, DDoS events (`AC-4`) | `TestAC4PinnedEndpointsFilterAllEventFamiliesByInstance` |
| `TxCoordinator` commit + late-failure rollback adding `network { instance red { bgp { rpki ... } } }` | -> | Tier-ordered `participantsWithoutOperations` + rollback `disable-validation` (`AC-5`) | `TestAC5RPKICommitAndRollbackWithNewNetworkInstance` |
| `bgp-rib` `BestChangeBatch` + `bmpPlugin.handleBestChange` + `flowexport` (`C-1`, `C-2`) | -> | Instance-isolated BMP Loc-RIB and conntrack zone BGP enrichment (`AC-6`) | `TestAC6BMPLocRIBAndFlowExportIsolateVRFBestChanges` |
| `RIBManager.captureLeakSnapshot` + `gatherLeakedCandidatesLocked` + `bgpredist.EmitBestChange` (`C-3`) | -> | RT-imported VPN leak handling across `red` -> `blue` (`AC-7`) | `TestAC7CrossVRFImportNeverInstallsUnlabeledVPNRoute` |
| `l3vpnPEController` mixed `bgp` + connected/static/OSPF/IS-IS VRF (`C-4`..`C-6`) | -> | `reconcileVRFExport` unified Loc-RIB export to remote PEs and importing VRFs (`AC-8`) | `TestAC8MixedProtocolBGPVRFExportsAllActiveVRFPaths` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|---|---|---|---|
| AC-1 | Overlapping peer address across `default` and named `network { instance red }` exercising congestion teardown (plus weight tracker), `emitCongestionEvent`, `resolveSourceInfo`, `SendRoutesInInstance`, `dynamic_peer_idle`, `verifyImportRelaxation`/`verifyDynamicRelaxations`, `pre_policy_adj_out`, `findSenderPeerRefusal`, `PeerFSMHistory`, `retryHeldOpenSizePeers`, `drainRestoreImportSubscribers`, and `ResolveDisseminationOwnersWithRIB` | Every lookup resolves strictly within the caller's `(network-instance, peer)` scope without affecting or misattributing the peer in the other instance; VRF dynamic member expiry releases its `max-peers` slot cleanly | None; overlapping addresses in two VRFs share zero runtime peer state |
| AC-2 | Non-default VRF peers present during plugin process replacement (`repeated_open` + `register_process_replacement`), dynamic peer start (`register_peer_start`), `source_policy_reload` (`destinationsOf(nil)`), `restore_admission`, `selected_cleanup`, `doctor_recovery_owner`, `reactor_dynamic` (`removeRefusedMembersLocked`, `planDynamicGroupsLocked`), `dissemination_snapshot`, `register_doctor_open_size`, and `doctor_plugin_readiness` (`reactor_rib_refresh.go` already verified fixed on `HEAD`) | All loops in `internal/component/bgp/reactor/` iterate across every network instance (`forEachPeerLocked` and per-instance dynamic-group maps) so VRF peers receive identical lifecycle, cleanup, doctor, and refresh operations as `default` peers | None; every active VRF must participate equally in daemon lifecycle hooks |
| AC-3 | Multi-instance BGP config with overlapping peer names/addresses under `default` and `red` | Implied pipe views (`\| implied` filters and bus participants without colliding `/bgp/ip` VRF secondary paths) include VRF peers cleanly, commit validates bus requirements for VRF `network { instance }` blocks (using VRF table ID and `*InInstance` graph checks), `internal/component/config/graph.go` + `autoload_reasons.go` separate peers/groups by instance, and `ze_bgp_overflow_ratio` + `ze_forward_congestion_*_total` (beside already-fixed `ze_bgp_overflow_items`) carry accurate `network_instance` labels | None; `default` instance node IDs stay `peer/<name>` and `group/<name>` while named instances carry instance-qualified graph IDs |
| AC-4 | An endpoint pinned to `default` and one pinned to `red`, with IS-IS, OSPF, an interface, a BGP peer (`bgp:eor`, `bgp:congested`, `bgp:resumed`) in `red`, and a DDoS attack on an address of `red` that triggers `detected`, `characterized`, `ongoing`, and `cleared` | Every payload implements `events.InstancePayload`: the endpoint pinned to `red` receives every `red` event (including attack `ongoing` and `cleared`) and the endpoint pinned to `default` receives none of them. The gap row in `docs/architecture/api/process-protocol.md` is removed | An endpoint with no pin receives events of both `default` and `red` because an unpinned endpoint serves every instance |
| AC-5 | RPKI is active with a cache server, and a reload adds `network { instance red { bgp { ... } } }`; the same commit is then rolled back by a late failure in another run | The commit succeeds (`network-instance` publishes `red` before `bgp-rpki` enables validation) and routes of `red` are validated. Rollback ends validation in `red` (`disable-validation`) before `red` leaves the registry with no refused command. A command naming an unconfigured instance stays refused | None; only valid configured instances are admitted |
| AC-6 | One prefix is best in `default` and in `red`, with different next hops and origin AS numbers. BMP monitors Loc-RIB, and flow export has BGP enrichment on. Then `red` withdraws the prefix | Under C-1/C-2, collectors never receive a route of `red` (or its withdrawal) under the default `"global"` Loc-RIB header, and flow export keeps `default`'s AS data intact after `red`'s withdrawal while never applying `default`'s AS data to a `red` flow (or VRF-enriched per zone under C-2(a)) | Under C-1(a) `red` routes are omitted from Loc-RIB; under C-2(b) `red` flows stay unenriched rather than misattributed |
| AC-7 | `blue` has `import { from red }`, and `red` took a route by Route Target from a VPN neighbor with an MPLS label; tested both with and without a default route in `red` | Under C-3(a), neither BGP-to-BGP (`captureLeakSnapshot`) nor BGP-to-non-BGP EventBus leaking passes the RT-imported route from `red` to `blue` and `docs/guide/network-instances.md` points operators to shared Route Targets; under C-3(b), `blue` installs it with its MPLS VPN label and underlay `NextHopTableID: 254` resolved cleanly. Never installed without its label | Under C-3(a), only routes native to `red` are leaked by `import { from red }` |
| AC-8 | VRF `blue` has a `bgp` block with a CE neighbor, `route-distinguisher`, and `route-target { export ... }`, plus a connected, static, and OSPF/IS-IS route; `green` on the same PE and a remote PE import that target; CE also announces one prefix matching `blue`'s static route | Under C-4..C-6, `green` and the remote PE receive the CE BGP routes and every active non-BGP route matching the design rule, with overlapping prefixes exported once from the path installed in `blue` (`reconcileVRFExport`) and withdrawn cleanly on removal; misconfigured VRFs with zero exported routes report clearly to the operator | Under C-4(b), non-BGP routes not matched by an explicit `redistribute` rule stay local to `blue` |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|---|---|
| 1 | Runs overlapping customer peers at `192.0.2.2` in `default` and `red` under heavy fanout and dynamic scaling | `fwdPool` / `congestionController` / `weightTracker` / `dynamic_peer_idle` / `findSenderPeerRefusal` scope strictly by `(instance, addr)` | `TestAC1InstanceKeyedLookupsIsolateOverlappingDefaultAndVRF` |
| 2 | Restarts plugin processes, triggers source policy reloads, or runs `ze show doctor` with active VRF peers | `forEachPeerLocked` and instance-keyed dynamic group maps visit both `default` and `red` peers | `TestAC2ReactorLoopsVisitNonDefaultVRFPeers` |
| 3 | Runs `show config \| implied`, commits VRF BGP bus filters, inspects config graph, and scrapes Prometheus metrics | `config.BGPBlocks`, `*InInstance` graph queries, instance-qualified graph IDs, and `network_instance` metric labels | `TestAC3VRFImpliedBusChecksGraphAndMetrics` |
| 4 | Pins an automation script or DDoS responder to VRF `red` via `bus { endpoint ... { network-instance red; } }` | IS-IS, OSPF, interface, BGP EoR/congestion/resume, and DDoS start/update/clear events implement `events.InstancePayload` | `TestAC4PinnedEndpointsFilterAllEventFamiliesByInstance` |
| 5 | Commits a new BGP VRF while RPKI validation is already running (and rolls back on a late failure) | `TxCoordinator` orders `network-instance` apply ahead of `bgp-rpki`, and rollback cleanly disables validation before registry removal | `TestAC5RPKICommitAndRollbackWithNewNetworkInstance` |
| 6 | Monitors default Loc-RIB over BMP and exports conntrack IPFIX flows across overlapping `default` and `red` prefixes | `bmp_locrib.go` and `flowexport/enrichbgp.go` + `conntrack` isolate instances per C-1 and C-2 | `TestAC6BMPLocRIBAndFlowExportIsolateVRFBestChanges` |
| 7 | Configures `import { from red }` on `blue` while `red` receives remote VPNv4/VPNv6 prefixes by Route Target | `captureLeakSnapshot` and `ribevents` / `redistribute` enforce C-3 without ever installing unlabeled remote VPN routes | `TestAC7CrossVRFImportNeverInstallsUnlabeledVPNRoute` |
| 8 | Configures an L3VPN PE customer VRF with both CE BGP and connected/static/IGP routes | `l3vpnPEController` reconciles `ceBest` and `nonBGPBest` per unified Loc-RIB winner across in-process and forked modes | `TestAC8MixedProtocolBGPVRFExportsAllActiveVRFPaths` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|---|---|---|
| `TestAC1InstanceKeyedLookupsIsolateOverlappingDefaultAndVRF` | Congestion denial/teardown, weights, `emitCongestionEvent`, `SendRoutesInInstance`, `dynamic_peer_idle`, `verifyImportRelaxation`, `pre_policy_adj_out`, `PeerFSMHistory`, `retryHeldOpenSizePeers`, `findSenderPeerRefusal` with overlapping IPs across `default` and `red` | |
| `TestAC2ReactorLoopsVisitNonDefaultVRFPeers` | Process replacement + `repeatOpens`, dynamic peer start barrier release, `destinationsOf(nil)`, `restore_admission`, `retireSelectedOwner`, `recoveryOwnerFindings`, `planDynamicGroupsLocked`, `reconcileRunningDisseminationOwners` / `ResolveDisseminationOwnersWithRIB`, `openSizeDiagnostics`, `pluginReadinessFindings` | |
| `TestAC3VRFImpliedBusChecksGraphAndMetrics` | VRF `\| implied` filters & offline bus paths (no `/bgp/ip` collision), VRF `validateBGPBusRequirements` + `checkRedistributionRequirements`, `config.BuildGraph` distinct VRF peer/group nodes, `ze_bgp_overflow_ratio` & congestion metrics carry `network_instance="red"` | |
| `TestAC4PinnedEndpointsFilterAllEventFamiliesByInstance` | `events.PayloadNetworkInstance` and `deliverEventCapturedInInstance` routing for IS-IS, OSPF, interface, BGP EoR/congestion/resume, and all 4 DDoS events across `default`-pinned, `red`-pinned, and unpinned endpoints | |
| `TestAC5RPKICommitAndRollbackWithNewNetworkInstance` | Active RPKI commit adding `network { instance red { bgp ... } }` succeeds and enables validation; rolled-back commit cleanly disables validation without `no network instance` error; unknown instance command remains refused | |
| `TestAC6BMPLocRIBAndFlowExportIsolateVRFBestChanges` | Overlapping prefix in `default` and `red`: BMP default collector isolation (or RFC 9069 VRF peer per C-1), flow export `default` AS retention after `red` withdraw and zero cross-VRF leakage (per C-2), `replayAllBestPaths` `Table` populated | |
| `TestAC7CrossVRFImportNeverInstallsUnlabeledVPNRoute` | `blue` `import { from red }` when `red` has RT-imported VPN route (with and without default route in `red`), testing both BGP-to-BGP (`rib_leak.go`) and BGP-to-non-BGP (`redistribute/instance_import.go`) paths per C-3 | |
| `TestAC8MixedProtocolBGPVRFExportsAllActiveVRFPaths` | Mixed BGP + connected/static/OSPF/IS-IS VRF exports active paths once, promotes surviving path on withdrawal, handles planned restart deferral per C-4..C-6 (both in-process and forked) | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|---|---|---|---|---|
| VRF / conntrack table ID | `1000..1999` (default `0` / `254`) | `1999` | `999` (outside VRF table range) | `2000` (outside VRF table range) |
| Dynamic peer `max-peers` slot count | `1..N` | `N` (freed on `dynamic_peer_idle` expiry in VRF) | `0` | `N+1` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|---|---|---|---|
| `vrf-bgp-reactor-keying` | `test/plugin/vrf-bgp-reactor-keying.ci` | Overlapping `default`/`red` BGP peers exercising `clear bgp rib out`, RPKI hot-add + rollback, pinned endpoint event filtering, and `\| implied` / metrics checks | |
| `ni-l3vpn-mixed-protocols` | `test/plugin/ni-l3vpn-mixed-protocols.ci` | End-to-end mixed BGP + connected/static/OSPF VRF exporting all eligible routes to remote PE / local VRF without losing CE routes | |
| `ni-flowexport-vrf-zone` | `test/flow-export/ni-flowexport-vrf-zone.ci` | Linux netns proof with `ze_vrf_conntrack` confirming flow export preserves `default` AS data across `red` churn without misattribution | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|---|---|---|---|---|
| `l3vpn-pe-frr` | `test/interop/scenarios/` | FRR | Remote FRR PE receives both CE BGP prefixes and PE-CE / static / IGP routes from Ze's mixed-protocol BGP VRF cleanly (`AC-8`) | |
| `bmp-locrib-pmacct` | `test/interop/scenarios/` | pmacct | Collector receives default Loc-RIB (or distinct RFC 9069 VRF emulated peers under `C-1(b)`) with zero VRF route leakage into `"global"` (`AC-6`) | |

## Subsystems changed
- `internal/component/bgp/reactor` - Instance-key congestion controller, weight tracker, dynamic idle cleanup, import relaxation, pre-policy adj-out checks, `PeerFSMHistory`, congestion/overflow ratio metrics, EoR/congestion EventBus payloads, and `r.peers`-only loops
- `internal/component/bgp/config` - Iterate `config.BGPBlocks` across named instances in `collectBGPImpliedFilters` and `validateBGPBusRequirements` (using VRF table IDs and `*InInstance` graph queries)
- `internal/component/bgp/server` - Emit typed `events.InstancePayload` payloads on `bgp:eor` and instance-aware dissemination snapshots
- `internal/component/bgp/redistribute` - Propagate `NextHopTableID` / VPN isolation fields on `EmitBestChange` (`AC-7`)
- `internal/component/bgp/plugins/bmp` - Isolate `handleBestChange` per `batch.NetworkInstance` according to Choice C-1 (`AC-6`)
- `internal/component/bgp/plugins/rib` - Stamp `Table` on replays (`AC-6`), enforce `C-3` on `rib_leak.go` (`AC-7`), and reconcile mixed BGP + non-BGP VRF L3VPN exports per `C-4..C-6` (`AC-8`)
- `internal/component/bgp/plugins/rpki` - Declare `network-instance` dependency and emit `disable-validation` cleanly on removed/rolled-back VRFs (`AC-5`)
- `internal/component/plugin/dispatch` - Scope `findSenderPeerRefusal` by `peersOfCommandInstance` and `ParticipantPathForAddrInInstance` (`AC-1`)
- `internal/component/plugin/server` - Key `ResolveDisseminationOwnersWithRIB` by `(instance, addr)`, isolate `graphNodeIDForOfflineBusPath` node IDs, and ensure typed `InstancePayload` extraction works uniformly across EventBus types
- `internal/component/config` - Include VRF BGP blocks in `graph.go` (`addBGPEdges`, `addAddressUsageEdges`), preserve instance separation in `graphNodeIDForBusPath`, and order `participantsWithoutOperations` / rollback cleanly with `network-instance` (`AC-3`, `AC-5`)
- `internal/core/bgp/busparticipant` - Remove colliding `/bgp/ip` `SecondaryIPPath` from VRF peer templates (`AC-3`)
- `internal/core/bgp/ribevents` - Carry `NextHopTableID` (or C-3 fields) on `BestChangeEntry` (`AC-7`)
- `internal/core/ddosevent` - Implement `events.InstancePayload` on all four attack structs and add `Instance` field to `AttackOngoing` and `AttackCleared` (`AC-4`)
- `internal/plugins/ddos/detect` - Retain `attackInstance` per incident across ticks and clear emissions (`AC-4`)
- `internal/plugins/isis` - Stamp `NetworkInstance` and implement `events.InstancePayload` on `SessionEvent` and `LSPChangeEvent` (`AC-4`)
- `internal/plugins/ospf` - Pass instance into `eventSink` and implement `events.InstancePayload` on all 5 OSPF event structs (`AC-4`)
- `internal/core/iface/events` - Add `NetworkInstance` and `events.InstancePayload` onto interface event structs (`AC-4`)
- `internal/component/iface` - Emit/consume typed interface events cleanly (`AC-4`)
- `internal/plugins/iface/netlink` - Stamp `NetworkInstance` on netlink/instance/router/ND interface events (`AC-4`)
- `internal/plugins/iface/vpp` - Stamp `NetworkInstance` on VPP monitor interface events (`AC-4`)
- `internal/plugins/iface/dhcp` - Stamp `NetworkInstance` on DHCP interface events (`AC-4`)
- `internal/plugins/flowexport` - Isolate BGP enrichment by instance/conntrack zone per Choice C-2 (`AC-6`)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|---|---|---|
| YANG schema (new RPCs/config) | No | Unless Thomas selects `C-1(b)` or `C-4(b)` (`redistribute destination l3vpn`), no new YANG schema leaves are needed |
| YANG validation constraints | No | Existing YANG types and bounds (`1000..1999`, `network-instance` ref) already validate all inputs |
| YANG custom validators | Yes | `internal/component/bgp/config/bus_requirements.go` extended to validate VRF `bgp` blocks (`AC-3`) |
| CLI commands/flags | N-A | Existing `show`/`clear`/`network instance` commands already accept `network-instance` |
| CLI grammar (keyword before value) | N-A | No new CLI grammar added |
| Editor autocomplete | N-A | `ze show config \| implied` updates automatically via `collectBGPImpliedFilters` (`AC-3`) |
| Functional test for new RPC/API | Yes | `test/plugin/vrf-bgp-reactor-keying.ci`, `test/plugin/ni-l3vpn-mixed-protocols.ci`, `test/flow-export/ni-flowexport-vrf-zone.ci` |
| Pipe completeness | N-A | Existing `\| implied` pipe already routes through `ApplyPipes` |
| Env var registration | N-A | No new `ze.*` environment variables added |
| Doctor check for runtime dependencies | Yes | `doctor_recovery_owner.go` and `register_doctor_open_size.go` extended to cover VRF peers (`AC-2`); existing VRF `vrffollow` / conntrack checks remain unchanged |
| Doctor code per problem class | Yes | Existing `codeDoctorBGPPeerCongested`, `codeDoctorBGPRecoveryProviderMiss`, `codeDoctorBGPL3VPNLabel` reused cleanly for VRF peers; if `C-4(b)` is selected, add doctor/warning diagnostic for un-redistributed mixed-protocol VRF routes |
| Prometheus counters/metrics | Yes | `ze_bgp_overflow_ratio`, `ze_forward_congestion_events_total`, `ze_forward_congestion_resumed_total` fixed to emit accurate `network_instance` label (`AC-3`) |
| BGP family surface (new SAFI / capability / attribute) | N-A | No new AFI/SAFI, capability code, or path attribute added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|---|---|---|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md` (plus `features/bmp-delivery.md` if `C-1(b)` adds VRF Loc-RIB, and `features/flow-export.md` noting VRF BGP enrichment scope under `C-2`) |
| 2 | Config syntax changed? | No | Only if `C-4(b)` adds `destination l3vpn`; then update `docs/guide/redistribution.md` and `docs/guide/configuration.md` |
| 3 | CLI command added/changed? | No | No new command verbs added |
| 4 | API/RPC added/changed? | No | Existing RPCs gain complete multi-instance coverage |
| 5 | Plugin added/changed? | No | No plugin added or removed |
| 6 | Has a user guide page? | Yes | `docs/guide/network-instances.md` (update AC-7 cross-VRF VPN leak rule and AC-8 mixed-protocol VRF limit; update `docs/guide/bmp.md` / `docs/guide/flow-export.md` / `docs/guide/ddos-mitigation.md` if C-1/C-2/AC-4 change user-visible behavior) |
| 7 | Wire format changed? | No | Standard BGP/BMP/IPFIX wire formats stay intact; `C-1(b)` if selected uses standard RFC 9069 TLVs |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md` (remove the pinned-endpoint instance payload gap row in AC-4) |
| 9 | RFC behavior implemented, changed, or newly proven? | Conditional | `standards/rfc/short/rfc9069.md` if `C-1(b)` adds VRF emulated peers |
| 10 | Test infrastructure changed? | No | Uses existing test harness (`test/plugin/*.ci`, `test/flow-export/*.ci`, interop) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | No | Search of `docs/comparison.md` and `website/compare/` shows no feature entry made wrong unless `C-1(b)` / `C-4` changes BMP/L3VPN feature summary |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bgp/README.md`, `docs/architecture/flowexport/flow-export-2-flow-records.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/api/architecture.md` (only if symbol contracts change during implementation) |
| 13 | Route metadata keys added/changed? | Yes | `ribevents.BestChangeEntry` (`NextHopTableID`) if `C-3` / `AC-7` adds it; update `docs/architecture/plugin/rib-storage-design.md` |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` already lists `ze_bgp_overflow_*` and `ze_forward_congestion_*`; verify exact label docs if needed |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/ddos-mitigation.md` / `docs/architecture/api/process-protocol.md` note `network-instance` on `AttackOngoing` and `AttackCleared` (`AC-4`) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | `./le spec citation anchors spec plan/post-release/features/spec-vrf-bgp-reactor-instance-keying.md` lists 201 docs referencing touched packages (mainly `docs/architecture/api/process-protocol.md`, `docs/architecture/bgp/README.md`, `docs/architecture/plugin/plugin-relationships.md`, `docs/guide/network-instances.md`, `docs/guide/bmp.md`, `docs/guide/flow-export.md`, `docs/guide/rpki.md`, `docs/guide/ddos-mitigation.md`); review each modified file's anchors at implementation and update only pages whose documented behavior changes |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Verify examples in `docs/guide/network-instances.md` (especially `L3VPN PE in a network instance` and `Limit of a VRF with a bgp block`) match final AC-7 / AC-8 implementation |

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---|---|---|---|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/bmp-delivery.md`, `features/flow-export.md` | Update `network-instance.md` L3VPN/BGP scope and real-path tests once AC-7/AC-8 land; update `bmp-delivery.md` / `flow-export.md` if `C-1(b)` or `C-2` widens VRF support | Same phase as C-1..C-6 code |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md`, `docs/guide/ddos-mitigation.md` (and `docs/guide/bmp.md`, `docs/guide/flow-export.md` per C-1/C-2) | Remove/update the documented limit on mixed BGP + non-BGP VRF L3VPN export (`AC-8`), document `import { from <vrf> }` VPN-route behavior (`AC-7`), and note `network-instance` on `AttackOngoing`/`AttackCleared` (`AC-4`) | Same phase as code |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `none: git grep -n "network-instance" website/` checked fragments/pages; site pages carry no internal reactor/leak/BMP-LocRIB caveats | No website prose claims the broken AC-1..AC-8 behavior today | N-A |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `none: git grep -n "network-instance" docs/comparison.md website/compare/` found no VRF L3VPN/BMP internal caveat rows | No comparison row is contradicted by AC-1..AC-8 | N-A |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `Network-Instances.md`, `BMP.md`, `Flow-Export.md`, `DDoS-Mitigation.md` (synced from `docs/` via `/ze-doc-update`) | Follows `docs/guide/` changes at wiki sync | wiki sync |

## Design presentation

### What changes

Every remaining multi-instance gap in BGP reactor peer lookups/loops, implied views, bus requirement checks, config graph node IDs, forward overflow/congestion metrics, pinned-endpoint event filtering across all five daemon event families, RPKI VRF commit/rollback ordering, BMP/flowexport isolation, cross-VRF import of RT-learned VPN routes, and mixed BGP + non-BGP VRF L3VPN export is closed cleanly by keying existing single-process VRF structures by `(network-instance, peer)` and resolving six open design choices (`C-1`..`C-6`) with Thomas.

### Before and after

1. **Before (AC-1/AC-2/AC-3):** A congested or idle dynamic peer in VRF `red` sharing IP `192.0.2.2` with a `default` peer can trigger congestion teardown checks against `default`, strand `red`'s `max-peers` slot after disconnect, misattribute `ze_bgp_overflow_ratio` and congestion metrics to `default`, disappear from `ze show config | implied`, skip commit-time bus checks, and collide with `default/peer/p1` in `config/graph.go`. **After:** Every lookup, loop, implied view, bus check, config graph node, and metric label resolves strictly within its own network instance.
2. **Before (AC-4):** An external endpoint pinned to `default` still receives IS-IS, OSPF, interface, BGP EoR/congestion, and DDoS events from `red`, while an endpoint pinned to `red` receives `AttackDetected`/`AttackCharacterized` but never `AttackOngoing`/`AttackCleared`. **After:** Every payload implements `events.InstancePayload` and `docs/architecture/api/process-protocol.md`'s gap row is removed.
3. **Before (AC-5):** Adding `network { instance red { bgp { ... } } }` while RPKI is active aborts commit with `no network instance is named "red"`, and rollback never disables validation in `red`. **After:** `network-instance` applies before `bgp-rpki` and stays registered until dependent rollbacks disable validation.
4. **Before (AC-6/AC-7/AC-8):** VRF best changes leak into BMP's `"global"` Loc-RIB and overwrite Flow Export AS tables; `import { from red }` strips labels and resolves VPN next hops in `red`; a BGP VRF never exports its PE-CE connected, static, or IGP routes to L3VPN. **After:** Resolved per Thomas's choices `C-1`..`C-6`, closing every leak and documenting exact operator semantics.

### Alternatives set aside

| Alternative | Why set aside |
|---|---|
| Duplicate `Reactor` / `bgp-rpki` / `bgp-rib` processes per VRF | Explicitly forbidden by Option B2 (`docs/architecture/plugin/plugin-system.md` decision of 2026-12-25) |
| Keep `interface:*` as untyped JSON strings alongside a parallel `InstancePayload` registry map | Breaks the single-method `events.PayloadNetworkInstance` contract in `docs/architecture/api/process-protocol.md`; typed event registration solves all event types uniformly |
| Decompose `network-instance` into fine-grained operations while keeping `bgp-rpki` as a coarse section apply | In `OperationExecutor.Rollback`, decomposed operation inverses run before coarse section rollbacks (`afterRollback`), which would unpublish `"red"` before `bgp-rpki` disables validation |
| Filter `flowexport` `applyBatch` to `default` without reading conntrack zones (`C-2` option A2) | Would still apply `default` AS data to overlapping-IP VRF flows, violating AC-6 ("never gives a flow the AS data of an instance it does not belong to") |
| Overload `redistribute { destination bgp }` in a BGP VRF to also trigger L3VPN VPNv4 export (`AC-8`) | `destination bgp` already advertises routes to CE BGP peers via `BGPConsumer`; conflating them prevents separate CE vs backbone export control |

### Documents departed from

none (all derived `## Design decisions` rows agree; the two changes to `docs/architecture/api/process-protocol.md` and `docs/guide/network-instances.md` retire explicitly recorded implementation gaps/limits).

### Choices for Thomas

| # | Choice | Options | Decision |
|---|---|---|---|
| C-1 | **AC-6 (BMP Loc-RIB across VRFs):** `bgp-bmp` currently runs in `default` only, while `bgp-rib` sends best-change batches for all VRFs and `handleBestChange` emits every VRF's routes under the `"global"` Loc-RIB header. Should `red` be excluded from `default` BMP Loc-RIB or receive its own RFC 9069 emulated peers? | (a) **(Recommended)** Filter `handleBestChange` (and refresh dump idle timers on targeted replays) to the `default` instance only, keeping `bgp-bmp` default-only (`docs/guide/network-instances.md`) with zero VRF RD/router-id guessing; (b) Implement full RFC 9069 per-VRF Loc-RIB emulated peers (`network` config read in `bgp-bmp`, VRF router-id, Peer Distinguisher for VRFs without RD, VRF/Table Name TLV, per-VRF Peer Up/Down/EoR) | |
| C-2 | **AC-6 (Flow Export BGP enrichment across VRFs):** Flow export currently stores one prefix table and conntrack flows carry no zone. When `ze_vrf_conntrack` stamps `<tableID>` (`1000..1999`) as the conntrack zone, how should BGP AS/next-hop enrichment isolate VRFs? | (a) **(Recommended)** Maintain per-zone/table enrichment radix trees (`Table` stamped on replays too; ctnetlink zone plumbed onto `FlowEntry`/`DeltaTracker`/`ConntrackFlow`, with no fallback to `default` for non-zero zones); (b) Filter `applyBatch` to `default` only and only enrich `flow.Zone == 0` flows (VRF flows keep `SrcAS=0`, `DstAS=0`) | |
| C-3 | **AC-7 (`import { from <instance> }` of VPN-imported routes):** When VRF `red` imports a remote VPN route by Route Target, should `blue` (`import { from red }`) refuse/skip forwarding it or re-originate it with its VPN label and underlay table? | (a) **(Recommended)** Skip/refuse leaking VPN-imported routes in both `captureLeakSnapshot` (withdraw if displacing a native route) and BGP-to-non-BGP EventBus leaking (`NextHopTableID != 0`), and document in `docs/guide/network-instances.md` to use matching `route-target { import ... }` per RFC 4364; (b) Propagate `vpnLabels` and underlay `NextHopTableID` (`254` or source table) through `vrfLeakEntry` and EventBus + re-evaluate leaked routes on table `254` changes | |
| C-4 | **AC-8 Question 1 (Export trigger for connected/static/OSPF/IS-IS routes in a BGP VRF):** Should a VRF with both `bgp` and `route-target { export ... }` export its non-BGP routes automatically or require an explicit rule? | (a) **(Recommended)** Export eligible VRF Loc-RIB routes by `route-target { export ... }` alone, matching non-BGP customer VRFs; (b) Require an explicit opt-in rule (`redistribute { destination l3vpn { import ... } }`, keeping `destination bgp` strictly for CE peers) and warn/diagnose when a BGP VRF exports zero routes because no rule matches | |
| C-5 | **AC-8 Question 2 (Prefix ownership when both CE BGP and another protocol offer the same prefix in one VRF):** Since dropping `vcfg.hasBGP` alone causes `processNonBGPLocChange` to withdraw CE BGP routes, who owns L3VPN export for a contested prefix? | (a) **(Recommended)** Track `ceBest` and `nonBGPBest` separately per `(vrfName, fam, pfx)` and export from whichever protocol won the VRF's installed Loc-RIB path (`locrib.Table.Best` in-process; `(AdminDistance, Metric)` in forked mode) via one `reconcileVRFExport`; (b) Always give CE BGP export priority over static/connected/IGP when a BGP path exists | |
| C-6 | **AC-8 Question 3 (Post-restart route selection deferral for non-BGP exports in a BGP VRF):** After a router/BGP restart, should non-BGP route exports in a BGP-enabled VRF wait for that VRF's per-family route selection deferral or export immediately? | (a) **(Recommended)** Hold non-BGP VRF L3VPN exports per family while `mgr.selectionDefer.isDeferred(fam)` is active and flush when `reselectDeferredFamily(fam)` runs (matching `selection_completion.go::routeTargetFeeds` and preventing transient OSPF/IS-IS exports for prefixes normally owned by restarting CE eBGP); (b) Export non-BGP routes immediately on installation | |

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- write failing TDD wiring tests covering AC-1..AC-5 plus `TestAC6*..TestAC8*` stubs matching Thomas's settled choices C-1..C-6
   - Tests: `TestAC1InstanceKeyedLookupsIsolateOverlappingDefaultAndVRF` .. `TestAC8MixedProtocolBGPVRFExportsAllActiveVRFPaths`
   - Verify: tests compile and FAIL on `HEAD` defects
2. **Phase: AC-1 & AC-2 (`bgp/reactor`, `plugin/dispatch`, `plugin/server`)** -- key congestion teardown, weight tracker, dynamic idle cleanup, import relaxation, pre-policy adj-out, `PeerFSMHistory`, dissemination snapshot (`ResolveDisseminationOwnersWithRIB`), `findSenderPeerRefusal`, and all remaining `r.peers` / `r.dynamicGroups` loops (`register_process_replacement.go`, `repeated_open.go`, `register_peer_start.go`, `source_policy_reload.go`, `restore_admission.go`, `selected_cleanup.go`, `doctor_recovery_owner.go`, `reactor_dynamic.go`, `register_doctor_open_size.go`, `doctor_plugin_readiness.go`) by network instance
   - Tests: AC-1 and AC-2 unit tests pass
3. **Phase: AC-3 (`bgp/config`, `config/graph.go`, `autoload_reasons.go`, `busparticipant`, `reactor_metrics`)** -- iterate `config.BGPBlocks(tree)` in implied filters and `validateBGPBusRequirements` (using VRF table ID and `*InInstance` graph checks), remove VRF `SecondaryIPPath: "/bgp/ip"`, fix `config/graph.go` & `autoload_reasons.go` multi-instance peer/group node IDs, and key `fwdPool.srcStats` / congestion counters by instance
   - Tests: AC-3 unit tests pass
4. **Phase: AC-4 (`core/events`, `ddosevent`, `ddos/detect`, `isis`, `ospf`, `iface`, `bgp/server`, `bgp/reactor`, `process-protocol.md`)** -- implement `events.InstancePayload` across all five families, track `attackInstance` in `ddos/detect/detector.go` for `Ongoing`/`Cleared`, migrate typed `interface:*` readers cleanly, remove the gap row in `docs/architecture/api/process-protocol.md`
   - Tests: AC-4 unit tests + plugin pinned-endpoint `.ci` tests pass
5. **Phase: AC-5 (`rpki`, `config/transaction`)** -- declare `bgp-rpki` dependency on `network-instance`, order `participantsWithoutOperations` apply and rollback safely so `network-instance` publishes first and tears down last, and emit `disable-validation` on removed/rolled-back VRFs while preserving unknown-instance refusal
   - Tests: AC-5 unit + reload/rollback `.ci` tests pass
6. **Phase: AC-6, AC-7, AC-8 (`bmp`, `flowexport`, `rib`, `ribevents`, `redistribute`, `docs/guide/`, `features/`)** -- implement settled Choices C-1..C-6 cleanly, update `docs/guide/network-instances.md` (and affected `docs/`/`features/` pages in the same phase), and run Linux netns + `.ci` + interop proofs

### Critical Review Checklist
| Check | What to verify for this spec |
|---|---|
| Completeness | Every AC-1..AC-8 and all extra HEAD-discovered sibling loops/lookups have concrete code + unit tests |
| Feature completeness | All 8 End-to-End User Stories pass without cross-instance contamination |
| Correctness | Overlapping peer IPs/names across `default` and `red` isolate session teardown, dynamic slots, graph nodes, metrics, event streams, BMP, Flow Export, leaks, and L3VPN export |
| Naming | JSON field `"network-instance"` and Prometheus label `network_instance` match Ze conventions (`default` vs VRF name) |
| Data flow | Zero `r.mu` lock-inversion introduced on congestion callbacks or subscriber paths |
| Operator errors and doctor codes | `Dispatcher.InstanceTableOf` keeps refusing unknown instances with exact fix; doctor checks cover VRF peers |
| Rule: `ai/rules/plugins.md` | One process per built-in plugin (Option B2); pinned-endpoint event dispatch uses generic `events.InstancePayload` |

### Deliverables Checklist
| Deliverable | Verification method |
|---|---|
| Instance-keyed reactor lookups, loops, bus checks, graph, metrics (`AC-1`..`AC-3`) | Scoped unit tests under `./internal/component/bgp/...`, `./internal/component/plugin/...`, `./internal/component/config/...` |
| `events.InstancePayload` on IS-IS, OSPF, interface, BGP, DDoS (`AC-4`) & updated `docs/architecture/api/process-protocol.md` | AC-4 unit tests + `./le doc check all` |
| Ordered RPKI VRF add & rollback (`AC-5`) | Unit test + `test/plugin/vrf-bgp-reactor-keying.ci` |
| Settled C-1..C-6 implementations across BMP, Flow Export, RIB leak, mixed-VRF L3VPN (`AC-6`..`AC-8`) & updated `docs/guide/network-instances.md` | Unit tests, `test/flow-export/ni-flowexport-vrf-zone.ci`, `test/plugin/ni-l3vpn-mixed-protocols.ci`, `l3vpn-pe-frr`, `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|---|---|
| Cross-VRF route / event isolation | Confirm pinned endpoints in `default` or `red` never receive another VRF's DDoS, IGP, interface, or BGP events, and RT-imported VPN routes never leak into `blue` unlabeled or bypass RT policy |
| Unknown-instance command refusal | Confirm `Dispatcher.InstanceTableOf` stays fail-closed on unconfigured instances |

### Failure Routing
| Failure | Route To |
|---|---|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read Current Behavior and source; escalate if an assumption (`A-1`..`A-7`) broke |
| Lint failure | Fix inline |
| Functional test fails | Check AC alignment; fix root cause before moving to next phase |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Path correction verified on `HEAD`: the configuration dependency graph lives in `internal/component/config/graph.go` (paired with `provideGraphBusEdges` in `internal/component/plugin/server/autoload_reasons.go`), not `internal/component/bgp/config/graph.go`.
- `interface:*` events are emitted as raw JSON strings and consumed through `events.AsString`, which raises `doctor-internal-defect` on non-string values; upgrading `interface:*` to `events.InstancePayload` requires updating all in-process `AsString` callers together.
- In `TxCoordinator`, decomposing `network-instance` while `bgp-rpki` stays a coarse section participant would run `network-instance` rollback before `bgp-rpki` rollback; keeping coarse dependency-tier ordering (apply forward, rollback reverse) protects both directions cleanly.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `view-reads-one-instance-of-several.md` | 2026-12-28 | BGP reactor lookups that can answer for another instance's peer |
| `view-reads-one-instance-of-several.md` | 2026-12-28 | BGP reactor loops over the default instance's peers alone |
| `view-reads-one-instance-of-several.md` | 2026-12-28 | Views and checks of VRF peers: implied pipe, bus requirements at commit, config graph, forward and overflow metrics |
| `view-reads-one-instance-of-several.md` | 2026-12-29 | Event payloads that state no instance: IS-IS, OSPF, interface, and the reactor's End-of-RIB, congestion and resume |
| `announced-before-it-is-installed.md` | 2026-12-29 | Commit that adds a VRF while RPKI validates |
| `view-reads-one-instance-of-several.md` | 2026-12-30 | BMP Loc-RIB monitoring and flow export mix the best changes of all instances (AC-6) |
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-29 | `import { from <instance> }` of a route its source took by route target (AC-7) |
| `silent-fall-through.md` | 2026-12-31 | L3VPN export of the connected, static, OSPF and IS-IS routes of a VRF with `bgp` (AC-8) |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|---|---|---|
| Keep `Status: skeleton` until Thomas resolves Choices C-1 through C-6 | Assume one option silently and move to `ready` | `ai/META-DECISIONS.md` and `## Task` explicitly identify AC-6, AC-7, and three AC-8 design questions as open choices for Thomas before implementation starts |

## Known Limitations
- Default-only BGP plugins outside Loc-RIB (`ls-export`, `epe`, `healthcheck`, `watchdog`, and non-Loc-RIB `bmp` Adj-RIB monitoring) remain `default`-only unless Thomas selects `C-1(b)` for BMP Loc-RIB.
- Under `C-2(b)` (if chosen), VRF conntrack flows stay unenriched rather than carrying VRF AS numbers; under both `C-2(a)` and `C-2(b)`, distinguishing VRF vs `default` kernel conntrack flows relies on `ze_vrf_conntrack` (`firewall` + Linux `kernel` + `CONFIG_NF_CONNTRACK_ZONES`).

## RFC Documentation (Scope: protocol)
| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---|---|---|---|---|
| `RFC 9069 §4.2, §5.1, §5.2.1, §5.3, §6.1.1, §6.1.3` | Loc-RIB Peer Type 3 carries instance router-id, VRF/Table Name TLV (`"global"` with zero distinguisher for default), and per-instance Peer Up/Down isolation (`AC-6`, `C-1`) | Global `"global"` default Loc-RIB stream (`bgp { bmp { sender { loc-rib true; } } }`) | `TestAC6BMPLocRIBAndFlowExportIsolateVRFBestChanges` | Existing `TestLocRIB*` and `test/plugin/bmp-locrib*.ci` |
| `RFC 4364 §4.3.1, §4.3.2, §4.3.6, §5` | CE RT sanitization/stripping on PE export (`allow-ce`), RT-based cross-VRF sharing, same-PE exchange, MPLS label stacking (`AC-7`, `AC-8`) | `allow-ce`, explicit `route-target { import / export / both }`, same-PE exchange | `TestAC7CrossVRFImportNeverInstallsUnlabeledVPNRoute`, `TestAC8MixedProtocolBGPVRFExportsAllActiveVRFPaths` | Existing `ni-l3vpn-pe`, `l3vpn-pe-frr`, `TestL3VPN*` |
| `RFC 4724 §4.1` | Per-family route selection deferral (`Selection_Deferral_Timer` / EoR) across mixed-protocol BGP VRF exports (`AC-8`, `C-6`) | Configurable `bgp update-delay max-delay` | `TestAC8MixedProtocolBGPVRFExportsAllActiveVRFPaths` | Existing GR deferral tests (`selection_completion_test.go`) |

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
- [ ] Required Reading carries `-> Decision:` / `-> Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test (N-A when Scope is tooling or docs, which delete that section)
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
- [ ] Boundary tests for all numeric inputs (or N/A when the feature takes none)
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N/A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)
