# BGP Architecture

Parent: [Architecture Documentation](../README.md)

Primary design document for the BGP engine subsystem (`internal/component/bgp`), plus topic-specific design notes for BGP forwarding, filters, origination, event capture, and plugin coordination.

## Subsystem Scope and Boundaries

`internal/component/bgp` owns the BGP protocol engine: TCP transport, RFC 4271 Finite State Machine, peer session lifecycle, lazy zero-copy UPDATE parsing and forwarding, policy filter chain evaluation, the attribute tables that the route stores use, YANG configuration and CLI tools, and event dispatch to plugins.

- **No policy or RIB state in the engine:** Adj-RIB-In, Loc-RIB, best-path selection, route server, route reflector, Graceful Restart state, RPKI, and BMP live in removable plugins under `internal/component/bgp/plugins/`.
- **Compile-out feature gate:** `internal/component/bgp` compiles under build tag `ze_bgp` through the generated `internal/component/plugin/all/all_ze_bgp.go`. Always-on code never imports it.
- **VPP `cross-connect` BGP admission:** When `interface backend vpp` is active with host LCP mirroring enabled (`vpp.lcp.enabled` true and `vpp.lcp.netns` empty), unbridged `cross-connect` ports and per-VLAN `cross-connect` units receive BVI-wrapped LCP TAPs (`HostSideTunnel`) in Ze's mirrored Linux VRFs, so `validateBGPVPPCrossConnect` admits single-hop eBGP/iBGP across them while continuing to refuse sessions over non-LCP or bridged `cross-connect` ports.
- **Core wire leaves stay separate:** Pure wire codecs, registries, and encoding contexts with no config lifecycle live in `internal/core/bgp/` (documented in [../wire/README.md](../wire/README.md)).

## Architecture Overview

### Reactor, Peer Lifecycle, and FSM

A single multi-VRF `Reactor` manages BGP peer sessions, listeners, outbound dialing, session read/write loops, the recent-UPDATE cache (`msg-id`), shared kernel address and neighbor watches, and callbacks into the plugin event dispatcher across `default` and every configured named network instance. Peers and listeners are keyed by `(network-instance, address)` (`peerKey`, `listenerKey`), with per-instance `instanceBGPConfig` (`router-id`, `local-as`, timers, dynamic groups, and GR deadlines), VRF-bound `vrffollow` listeners and dialers (`SO_BINDTODEVICE`), per-instance GTSM publisher slices, and `network_instance`-labeled metrics. Peers start only after all plugin phases finish. A peer whose import filter still lacks its data, such as an IRR prefix list, waits for that data before its session comes up ([the wait for a filter's data](../behavior/peer-lifecycle.md#the-wait-for-a-filters-data)). Each peer runs an RFC 4271 Section 8 `FSM` tracking state transitions, hold/keepalive/connect-retry timers, passive mode, graceful drain, and BFD strict gating. See [../behavior/fsm.md](../behavior/fsm.md) and `ai/digests/bgp-reactor.md`.

<!-- source: internal/component/bgp/reactor/reactor.go -- Reactor, New, Reactor.Start -->
<!-- source: internal/component/bgp/reactor/instance.go -- instanceBGPConfig, peerKey, listenerKey -->
<!-- source: internal/component/bgp/fsm/fsm.go -- FSM, New, StateCallback -->

### Zero-Copy Wire Path (`wireu`, `EncodingContext`, `message`)

Received UPDATE payloads are wrapped in `wireu.WireUpdate`, which lazily locates section boundaries (withdrawn routes, path attributes, NLRI) without copying or materializing attributes. Received slices are borrowed from the session read buffer (`RawMessage.IsAsyncSafe()` is false) and must be copied before crossing goroutine boundaries.

Forwarding compares the source and destination `EncodingContext` values via their interned `ContextID` after validating the destination's maximum message size. Equal contexts forward unchanged wire bytes; mismatched contexts transcode or split through `wireu` (`SplitWireUpdate`), while originated routes build directly into caller-owned buffers via `message.UpdateBuilder` (`WriteTo(buf, off) int`). See [../encoding-context.md](../encoding-context.md), [../buffer-architecture.md](../buffer-architecture.md), [../update-building.md](../update-building.md), [structural-forwarding.md](structural-forwarding.md), and [egress-attribute-rules.md](egress-attribute-rules.md).

<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate, NewWireUpdate, NewOwnedWireUpdate -->
<!-- source: internal/component/bgp/message/update_build.go -- UpdateBuilder, NewUpdateBuilder, GetUpdateBuilder -->

### Attribute Tables (`attrtable`)

`internal/component/bgp/attrtable` stores each attribute value, AS path and attribute list once, with the number of its references. `bgp-rib` and `bgp-adj-rib-in` use it, and each plugin process has tables of its own. A released value waits until no reader can see it, and then its position takes another value. Nothing is compacted. See [../pool-architecture.md](../pool-architecture.md), "Design decisions", and [how the plugins use it](../plugin/rib-storage-design.md#how-the-attributes-of-a-route-are-stored).

<!-- source: internal/component/bgp/attrtable/group.go -- Group, NewGroup -->
<!-- source: internal/component/bgp/attrtable/values.go -- Values, ValueRef -->
<!-- source: internal/component/bgp/attrtable/paths.go -- Paths, PathRef -->
<!-- source: internal/component/bgp/attrtable/lists.go -- Lists, ListRef -->

### Policy Filter Chain and Lazy Route View (`filterapi`, `policyview`, `policychain`, `reactor/loopdetect`)

- `filterapi` holds the near-leaf policy, implied-filter, and attribute-modification types shared by the reactor, `policychain`, and filter plugins without import cycles, including `PeerFilterInfo.NetworkInstance`.
- `policyview` exposes a lazy, read-after-set view over a `WireUpdate` with a tentative overlay journal so failed chain members roll back atomically.
- `policychain` compiles and evaluates import/export chains: built-in engine steps (`loop-detection` via `reactor/loopdetect`, and egress `next-hop:auto`, `next-hop:self`, `next-hop:unchanged`) run in-process with zero RPC, while plugin filters evaluate over the batched `filter-update` RPC on both internal and external transports, threading `ExternalRoute.NetworkInstance` into `rpc.FilterUpdateInput`.

<!-- source: internal/component/bgp/filterapi/filterapi.go -- PeerFilterInfo -->
<!-- source: internal/component/bgp/policychain/chain.go -- Decision, Evaluator, MustRegisterEvaluator -->
<!-- source: internal/component/bgp/policychain/external.go -- ExternalRoute, judgeExternal -->
<!-- source: internal/component/bgp/policyview/view.go -- Session, ErrMalformed, ErrNoUpdate -->

### Plugin Boundary, Registries, and Event Dispatch (`plugin`, `server`, `config`, `cli`)

`internal/component/bgp/plugin/register.go` registers the BGP component, its YANG configuration/API modules, and coordinator lifecycle hooks. `server.EventDispatcher` fans peer state changes and wire messages out to plugins over EventBus and DirectBridge, and invokes registered plugin codecs (in-process `InProcess*` hooks or external RPC). New families, capabilities, attributes, and filters register from their own `init()` rather than editing central switches. See [../api/architecture.md](../api/architecture.md) and [../api/process-protocol.md](../api/process-protocol.md).

Under Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`), each built-in VRF-capable BGP plugin runs as **one VRF-aware process** serving `default` and all named network instances from `bgp` and `network/instance/*/bgp` sections:

- **`bgp-rib`** (`ribPlugin`) holds one `RIBManager` per configured instance (bound to `locrib.Table(tableID)` and `routeinstall.NewForTable(tableID)`) over one shared set of attribute tables and one worker that frees what routes released, positioning `bgp-rib` for in-memory RFC 4364 L3VPN and EVPN Route-Target import/export.
- **`bgp-rpki`** (`rPKIPlugin`) shares one `ROACache`, one `aSPACache`, and one default-instance RTR session group across all VRFs while isolating per-instance trackers, retention verdicts, delivered updates, and peer actions in `rpkiInstanceState`.
- **`bgp-filter-irr`** (`irrPlugin`) shares one compiled `datasets` cache, one `storeReader`, and one `statestore` key (`meta/irr-interest/bgp-filter-irr`) across all VRFs while keeping per-instance policies, commit windows, members, re-admission state, and peer waits in `irrInstanceState`.
- **`bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`, `bgp-filter-path-asn`, `bgp-filter-family`, `bgp-rpki-decorator`, `bgp-aigp`, and capability plugins (`bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh`)** each isolate state by instance inside one process. Default-only plugins (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`) and non-unicast families remain default-instance-only and are refused by name inside a VRF.

Across the boundary, `importobserve.Session` carries `NetworkInstance`, `bgp/server` keys its per-event `formatCache` (`fmtCache` through `instanceFormatCacheKey` and `peerForFormatting`) and `updateEnvelopeCache` on `(encoding, format, omitInstance)` (8 slots) so VRF-aware plugins receive `"network-instance":"<vrf>"` / `network-instance <vrf>` while `default` and VRF-pinned external endpoints (`omitInstance = true`) stay byte-identical, and `ze-bgp-conf.yang` shares `grouping bgp-instance-config` between top-level `bgp` and `/network/instance/*/bgp`.

<!-- source: internal/component/bgp/plugin/register.go -- init, runBGPEngine, parseBGPSection -->
<!-- source: internal/component/bgp/server/event_dispatcher.go -- EventDispatcher, NewEventDispatcher -->
<!-- source: internal/component/bgp/server/events.go -- formatCache, instanceFormatCacheKey, peerForFormatting -->
<!-- source: internal/component/bgp/server/event_update_receipt.go -- updateEnvelopeCache -->
<!-- source: internal/component/bgp/importobserve/receive.go -- Session -->
<!-- source: internal/component/bgp/yang/ze-bgp-conf.yang -- grouping bgp-instance-config -->
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- ribPlugin -->
<!-- source: internal/component/bgp/plugins/rpki/rpki_instance.go -- rpkiInstanceState -->
<!-- source: internal/component/bgp/plugins/filter_irr/instance.go -- irrInstanceState -->
<!-- source: internal/component/bgp/config/instance_validate.go -- validateInstanceBGPBlocks -->

## Dynamic Network-Instance Lifecycle (Phase 3a)

- **Pre-Zone-2 withdrawal and rollback (`bgp-rib`):** `bgp-rib` declares `OperationSectionRetire` on `network-instances/network-instance/bgp`. In `phaseStopBinder`, before Zone 2 tears down VRF devices or tables, `ribPlugin.handleConfigOperationApply` removes only the retired instance's `RIBManager`, withdraws its cross-instance leaks, tears down its local table handles, and snapshots its config so `handleConfigOperationRollback` restores it if Zone 2 aborts (and `applyConfigTx` recreates surviving rebound instances even when `ribPluginConfig` is unchanged).
- **Scoped graceful shutdown drain (`bgp` + `reactor`):** When `rpc.DrainInput.NetworkInstances` names removed or rebound instances, `handleBGPDrain` delegates exclusively to `Reactor.RunInstanceDrain` (never falling back to whole-daemon `RunStopDrain`). `RunInstanceDrain` publishes per-instance scopes in `instanceDrainScopes` (isolated from `default` and surviving VRFs) and forwards `request bgp rib drain-replay generation <G> epoch <N> cut <M> instance <name...>`. Drained VRF peer/instance teardown sends RFC 4486 Cease Administrative Shutdown (`NotifyCeaseAdminShutdown`), while undrained removal sends Peer De-configured (`NotifyCeasePeerDeconfigured`).
- **Decomposed live add/remove/rebind ordering:** Named-instance `AddPeer` and `ReconcilePeers` carry `table` and `interfaces` placement in `Params.Spec`, allowing live instance creation and rebind in Zone 3 (`ensureInstanceForOperation`). When a named instance's `bgp` section is removed, `RemovePeer` consumes `ResourceNetworkInstance` and `ReconcilePeers` runs as a `VerbDestroy` producer of `ResourceNetworkInstance` so both execute in `phaseStopBinder` (`RemovePeer -> ReconcilePeers -> Zone 2`), while dynamic group replacement closes unclaimed listeners (`stopUnclaimedListenersInInstanceLocked`) and stops departed dynamic peers (`SetDynamicGroupsInInstance`).
<!-- source: internal/component/bgp/plugins/rib/rib_vrf_runtime.go -- handleConfigOperationApply, handleConfigOperationRollback, applyConfigTx, drainReplayCommand -->
<!-- source: internal/component/bgp/plugins/rib/rib_drain.go -- parseDrainReplayArgs, drainReplayMatchesInstance -->
<!-- source: internal/component/bgp/plugin/drain.go -- handleBGPDrain, bgpInstanceDrainReactor -->
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations, bgpResidualOperation -->
<!-- source: internal/component/bgp/reactor/drain.go -- RunInstanceDrain, loadSessionDrainScope, clearInstanceDrainScope -->
<!-- source: internal/component/bgp/reactor/instance.go -- ConfigureInstance, RemoveInstance, SetDynamicGroupsInInstance -->
<!-- source: internal/component/bgp/reactor/operation.go -- ensureInstanceForOperation, removeInstanceForOperation -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- installDynamicGroupsInInstanceLocked, stopUnclaimedListenersInInstanceLocked -->

## Load-Bearing Wire and Filter Invariants

- **65535-octet extended message ceiling:** RFC 4271's 4096-octet cap is deliberately not enforced as a hard ceiling because RFC 8654 extended messages permit up to 65535 octets (and peer/attribute limits follow the negotiated peer maximum rather than a fixed 4096 cap). An RFC pass reading only RFC 4271 must not re-impose a 4096-byte rejection.
- **Received bytes are borrowed:** A received UPDATE points into a reusable read buffer; values parsed lazily from it (such as `policyview` fields) are valid only during the synchronous call that holds the view.
- **Two disjoint UPDATE split paths:** `Session.sendUpdateWithSplit` (`internal/component/bgp/reactor/peer_send.go`) splits locally built `message.Update` values, while `wireu.SplitWireUpdate` (`internal/component/bgp/wireu/split.go`) splits forwarded wire bytes. Neither path may serve the other's traffic.
- **Filter `modify` must rewrite both IPv4 body NLRI and `MP_REACH_NLRI`:** Rewriting only the IPv4 body NLRI while copying `MP_REACH_NLRI` verbatim leaks dropped IPv6 or multiprotocol prefixes. Every filter `modify` path must handle both halves of the pair.
<!-- source: internal/component/bgp/reactor/peer_send.go -- Session.sendUpdateWithSplit -->
<!-- source: internal/component/bgp/wireu/split.go -- SplitWireUpdate -->

## Topic Documents

| Document | Summary |
|----------|---------|
| [as112-coordination.md](as112-coordination.md) | Layering between AS112 health signals and BGP watchdog groups |
| [egress-attribute-rules.md](egress-attribute-rules.md) | RFC 4271 provenance and final wire admission rules for relayed UPDATEs |
| [fanout-dedup.md](fanout-dedup.md) | Sharing the forwarding plan across destinations to avoid per-peer rework |
| [filter-irr.md](filter-irr.md) | `bgp-filter-irr` plugin applying IRR AS-SET prefix lists in the filter chain |
| [filter-path-asn.md](filter-path-asn.md) | `reject-asn` filter plugin stopping transit leaks without dropping the session |
| [healthcheck-plugin.md](healthcheck-plugin.md) | Healthcheck plugin monitoring services and driving BGP watchdog announcements |
| [interface-event-reactions.md](interface-event-reactions.md) | BGP reactor reactions to kernel interface address changes |
| [on-demand-origination.md](on-demand-origination.md) | Tracked on-demand CLI route origination and withdrawal by reference |
| [peeringdb-prefix-update.md](peeringdb-prefix-update.md) | PeeringDB max-prefix refresh through the editor with `update bgp peer` |
| [protocol-event-capture.md](protocol-event-capture.md) | Capturing and replaying BGP session events through the state machine |
| [replay-cursor.md](replay-cursor.md) | Batching Adj-RIB-Out replay from the RIB plugin to the engine |
| [structural-forwarding.md](structural-forwarding.md) | Structural changes that moved work off the route-server forwarding path |
