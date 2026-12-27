# Spec: vrf-4e-2-bgp-vrf-engine -- Multi-VRF BGP engine, VRF-scoped BGP plugins, and operator BGP-in-VRF

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). Child 4e-2 implements the Option B2 single-process multi-VRF BGP engine, VRF-scoped BGP plugins, and all operator-facing BGP-in-VRF features after `spec-vrf-4e-1-bgp-vrf-foundation` (closed in `c5ae557255`). |
| RFC gaps | - |
| Depends | `spec-vrf-4e-1-bgp-vrf-foundation` (closed, `c5ae557255`, 2026-12-26), `spec-bgp-local-address-lifecycle` (closed, `350d5f85e5`), spec-vrf-4d-bfd.md |
| Phase | 4e-2 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-27 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4e-2 of `plan/post-release/features/spec-vrf-4-protocols-and-services.md` ("the parent"), re-architected onto **Option B2** per Thomas's 2026-12-25 ruling (`plan/records/ruling-vrf-single-process-protocols.md`). It builds directly on `spec-vrf-4e-1-bgp-vrf-foundation` ("4e-1", closed in `c5ae557255`, which delivered the VRF-aware wire contract, `DirectBridge`, `DeliveryGraph`, `CapabilityInjector`, `FilterInsertions`, `Claims`, `report`, BGP YANG groupings, and `bus endpoint <name> { network-instance <vrf>; }` for unmodified external plugins), `spec-bgp-local-address-lifecycle` ("the lifecycle spec", closed in `350d5f85e5`), and `spec-vrf-4d-bfd.md` ("4d").

When an operator configures `network { instance red { bgp { ... } } }`, BGP runs inside `red` using `red`'s Linux VRF device, routing table, interfaces, and addresses, alongside the default instance and any other named network instances. Two instances can configure the exact same neighbor IP, local IP, and prefixes with zero cross-leakage.

Under Option B2, Ze runs **one VRF-aware process per built-in BGP plugin across all VRFs** rather than spawning per-VRF plugin copies:
- One `bgp` process hosts one multi-VRF `Reactor` managing peers and listeners keyed by `(network-instance, addr)`, with per-instance BGP configuration, shared netlink watches, shared caches/pools, and a single metrics loop.
- One `bgp-rib` process holds per-instance `RIBManager` state (wired to `locrib.Table(tableID)` / `routeinstall.NewForTable`) over shared `attrpool` shards and one compaction scheduler, positioning `bgp-rib` for direct in-memory RFC 4364 L3VPN and EVPN Route-Target import/export in Phase 8b.
- One `bgp-rpki` process shares one `ROACache`, one `aSPACache`, and one RTR session group across all VRFs while keying validation trackers, delivered updates, retention verdicts, and per-peer policy actions by instance — avoiding 2.5–15 GiB of VRP duplication at PE scale.
- One `bgp-filter-irr` process shares one compiled dataset cache, one `storeReader`, and one `statestore` interest key (`meta/irr-interest/bgp-filter-irr`) across all VRFs while keying per-VRF policies, commit windows, dynamic members, re-admission state, and peer waits by instance.
- One process each for `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`, `bgp-filter-path-asn`, `bgp-filter-family`, `bgp-rpki-decorator`, `bgp-aigp`, and the lightweight capability plugins (`bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh`) maintains clean per-VRF state driven by `ConfigSection.NetworkInstance`.
- Every operator-facing contract, refusal, kernel feature (GTSM, CoPP, `ZGR2` restart marker, local-address lifecycle, disturbed-address decomposition, per-VRF routing distance, redistribution, BFD, CLI commands, Prometheus `network_instance` label, and FRR interop) is preserved intact and verified up to 50 VRFs with flat process, goroutine, and RPKI memory overhead.

Words: an **instance** is one entry of `network { instance <name> }` (or `default` for the top-level instance). A **VRF BGP scope** is the per-instance state for one instance inside the single `Reactor` and inside each single-process VRF-aware BGP plugin. A **default-only plugin** declares no multi-VRF support and runs in the default instance only (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`, or an external plugin without a `network-instance` bus endpoint).

## Operator's view

### Two customers with one address and one prefix

Both customers use the neighbor address `192.0.2.2` and announce `10.0.0.0/8`. The router has no top-level `bgp` here, and could have one with the same addresses again.

```text
interface {
    ethernet eth1 { unit 0 { ipv4 { address [ 192.0.2.1/24 ] } } }
    ethernet eth2 { unit 0 { ipv4 { address [ 192.0.2.1/24 ] } } }
}
network {
    instance red {
        table 1001;
        interface [ eth1 ];
        static { route 203.0.113.0/24 { blackhole { } } }
        bgp {
            router-id 192.0.2.1;
            session { asn { local 65000; } }
            peer customer-a {
                connection {
                    local { ip 192.0.2.1; }
                    remote { ip 192.0.2.2; }
                }
                session {
                    asn { remote 65010; }
                    family { ipv4/unicast { prefix { maximum 1000; } } }
                }
                filter { import { final accept; } export { final accept; } }
            }
        }
        redistribute { destination bgp { import static; } }
    }
    instance blue {
        table 1002;
        interface [ eth2 ];
        bgp {
            router-id 192.0.2.1;
            session { asn { local 65100; } }
            peer customer-b {
                connection {
                    local { ip 192.0.2.1; }
                    remote { ip 192.0.2.2; }
                }
                session {
                    asn { remote 65020; }
                    family { ipv4/unicast { prefix { maximum 1000; } } }
                }
                filter { import { final accept; } export { final accept; } }
            }
        }
    }
}
```

`router-id` and the local AS are written in each block, and nothing is inherited from a top-level `bgp`. `filter` is present because an eBGP peer with no policy exchanges no routes (RFC 8212). Policy definitions under `policy`, BFD profiles under `bfd`, and PKI certificates under `pki` remain global and are referenced by name.

### Reading and controlling each instance

```text
ze> show network instance red bgp peer | select name address remote-as state
name         address     remote-as   state
customer-a   192.0.2.2   65010       established

ze> show network instance blue bgp peer | select name address remote-as state
name         address     remote-as   state
customer-b   192.0.2.2   65020       established

ze> show network instance red rib bgp | select prefix next-hop table
prefix       next-hop    table
10.0.0.0/8   192.0.2.2   red
```

A bare command operates on the default instance. On the router above (which has no top-level `bgp`), `show bgp peer` returns today's answer for a router with no `bgp` block. Every BGP verb supports the instance form immediately after the verb: `show network instance red bgp ...`, `request network instance red peer 192.0.2.2 teardown 4`, `clear network instance red bgp rib out 192.0.2.2`, `monitor network instance red bgp`, `update network instance red bgp peer 192.0.2.2 prefix`, `create network instance red bgp peer`, and `delete network instance red bgp peer`.

### What Ze refuses

Each refusal fires at commit, during `ze config validate`, and on reload. The last line is always the exact operator fix.

| The operator writes | The answer |
|---------------------|------------|
| `instance red { bgp { bmp { ... } } }` | `network instance red bgp bmp: BMP runs in the default instance only` / `fix: delete network instance red bgp bmp` |
| `family { l2vpn/evpn { } }` on a peer of `red` | `network instance red bgp peer customer-a session family l2vpn/evpn: EVPN runs in the default instance only` / `fix: delete` with that path |
| A peer of `red` whose `bus` block or filter chain names a default-only plugin (neither VRF-aware nor bound to `red` via `bus { endpoint <name> { network-instance red; } }`) | The path of the reference, `the plugin runs in the default instance only` / `fix: delete` with that path |
| `bgp { }` in `red` with no router ID | `network instance red bgp router-id: missing, and every peer needs one` / `fix: set network instance red bgp router-id <address>` |
| A commit that deletes `192.0.2.1/24` from `eth1` while `customer-a` in `red` binds `192.0.2.1` | Names `red`, `customer-a`, and `192.0.2.1`; operator removes the peer or changes its local address (both may happen in one commit) |

### A router with no VRF

Configuration, commands, command output, wire packets, kernel rules, and log lines remain unchanged. Three intentional differences apply router-wide:
1. Every BGP, RIB, RPKI, and BGP filter Prometheus metric carries the `network_instance` label, set to `"default"` on the default instance (parent P-5).
2. `table-id` is mandatory on `route-metrics` and `inject-wire-route` RPCs.
3. The two redistribution fixes (`import connected` auto-loading `connected`, and refused-import fix commands naming the destination when all imports are refused) apply at the top level too.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform-wide boundaries, process split, registration, `statestore`, and public `pkg/` contracts
  → Constraint: Every plugin change must work over both `DirectBridge` and external RPC; new features register rather than editing central switches.
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 architectural ruling
  → Decision: One VRF-aware process per Ze built-in routing plugin across all VRFs; one multi-VRF BGP `Reactor`; shared `attrpool`, shared RPKI VRP/ASPA cache, shared IRR dataset cache; explicit `bus { endpoint <name> { network-instance <vrf>; } }` for unmodified external plugins.
- [ ] `internal/component/bgp/README.md` and `docs/architecture/bgp/README.md` - BGP reactor, wire path, pools, policy chain, and plugin boundaries
  → Constraint: Received UPDATE bytes are borrowed (`RawMessage.IsAsyncSafe()`); zero-copy forwarding (`ContextID`) and `attrpool` dedup must stay intact across VRFs.
- [ ] `internal/component/bgp/plugins/rib/README.md` and `docs/architecture/plugin/rib-storage-design.md` - `bgp-rib` storage, source-policy lifecycle, bounded selected output, and Loc-RIB mirroring
  → Constraint: Existing `uint64` peer owner keys and `SourceReceipt` / `SourcePolicyEpoch` provenance stay intact inside each instance's `RIBManager`.
- [ ] `internal/component/bgp/plugins/rpki/README.md` - `bgp-rpki` RTR sessions, `ROACache`, `aSPACache`, and validation trackers
  → Decision: Share one `ROACache`, `aSPACache`, and RTR session group across VRFs while isolating per-instance trackers and policy verdicts.
- [ ] `internal/component/bgp/plugins/filter_irr/README.md` and `docs/architecture/irr-owner.md` - `bgp-filter-irr` compiled dataset cache, `storeReader`, and `meta/irr-interest/bgp-filter-irr`
  → Decision: Single process keeps one `meta/irr-interest/bgp-filter-irr` key (union of all VRFs' referenced AS-SETs) and one compiled `datasets` map.
- [ ] `docs/architecture/plugin/plugin-system.md` - Registration, wildcard `ConfigRoots` (`network/instance/*/<block>`), `ConfigReads`, `ConfigNeeds`, `RoutingDistance`, and Stage 1 checks
  → Constraint: `ConfigRoots` with `*` delivers per-instance sections without auto-loading on its own; `ConfigNeeds` on `network/instance/*/bgp` drives auto-load.
- [ ] `docs/architecture/config/apply-ordering.md` and `docs/architecture/config/transaction-protocol.md` - Disturbed addresses, operation graph solver, coverage guard, and Phase 5b routing stagger
  → Constraint: `checkOperationRootCoverage` checks `(root, network-instance)` pairs; `solver.go` orders routing groups by `rib distance` and `OperationExecutor` staggers distinct routing steps.
- [ ] `docs/architecture/gtsm.md` - GTSM publisher, `ze_gtsm` rule order, `RTAX_HOPLIMIT` host routes, and VRF `iifname` behavior for link-local peers
  → Constraint: `MatchProtocol("tcp")` stays first for IKE ESP fast path; `iifname` at the input hook is the VRF device, not the enslaved port.
- [ ] `docs/architecture/traffic/cp-survival-2-copp-port179.md` - CoPP chain ordering and `ConfigReads`
  → Constraint: `copp` reads `bgp` and `network/instance/*/bgp` via `ConfigReads` so a `bgp` block never auto-loads CoPP.
- [ ] `docs/architecture/bgp/interface-event-reactions.md` - Kernel address and IPv6 neighbor table watches, `readLinkTables`, and `verifyLocalAddressKept`
  → Decision: One shared kernel address watch and one shared IPv6 neighbor watch in the single `Reactor` serve every VRF, avoiding N-reactor `refreshPeerLinkScopesMu` serialization storms.
- [ ] `docs/architecture/cli/command-namespacing.md` - Instance-first CLI grammar `<verb> network instance <name> <command>`
  → Constraint: Only commands declaring instance support answer in an instance; all others are refused by name.
- [ ] `docs/guide/redistribution.md` - Per-instance redistribution rules and replay coordinator
  → Constraint: A redistribution rule acts strictly within its instance's routing table.

### RFC Summaries (Scope: protocol)

Every BGP RFC requirement holds in a named network instance exactly as in the default instance. Summaries under `standards/rfc/short/` whose code paths change here:

| Summary | What changes |
|---------|--------------|
| `rfc4271.md` | Connections, collision detection (Section 6.8), next-hop resolution, best-path selection, and session teardown scoped to `(network-instance, addr)` |
| `rfc4724.md` | RFC4724-4.1-4 and RFC4724-4.2-6: per-instance Restart State and Forwarding State bits from `ZGR2` |
| `rfc5082.md` | RFC5082-3-4: per-instance GTSM input rules and per-table `RTAX_HOPLIMIT` host routes |
| `rfc2385.md` | TCP-MD5 keys on VRF-device-bound listeners and dialers |
| `rfc5882.md`, `rfc5881.md`, `rfc5883.md` | RFC5882-4.4-1: BGP BFD client requests naming the peer's `network-instance` |
| `rfc7454.md` | Control-plane protection accepting only each instance's configured neighbors on that instance's VRF device |
| `rfc8212.md` | eBGP default-reject import/export policy and source-policy lifecycle inside each instance |
| `rfc6811.md`, `rfc8893.md`, `rfc8210.md` | Shared VRP/ASPA cache feeding per-instance origin/ASPA trackers and per-table local origin AS |
| `rfc9234.md`, `rfc7947.md` | BGP Role and Route Server state scoped per instance inside one plugin process |
| `rfc4760.md` | Non-unicast families refused in named instances, so OPEN advertises unicast families only |
| `rfc9494.md` | Long-Lived Graceful Restart (LLGR) inside the single `bgp-gr` process per instance |

**Key insights:**
- Option B2 eliminates ~600 files of multi-copy process-manager plumbing and keeps built-in BGP plugin process count constant (~13) from 1 VRF to 200 VRFs.
- Inside the single `bgp` reactor, keying peers and listeners by `(network-instance, addr)` allows one netlink address watch, one IPv6 neighbor watch, one `RecentUpdateCache`, one `fwdOverflowMux`, one `metricsUpdateLoop`, and one GTSM publisher slice owner per instance.
- Inside `bgp-rib`, holding `map[string]*RIBManager` in one process over shared `attrpool` shards and one `runCompaction` goroutine both cuts memory/CPU overhead and directly unlocks Phase 8b L3VPN / EVPN Route-Target import/export without cross-process serialization.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/reactor.go` - `Reactor` holds a single flat `peers map[netip.AddrPort]*Peer`, single `listeners map[string]*Listener`, single `config *Config` (`RouterID`, `LocalAS`, `SharedRouterID`, `UpdateDelay`, `DrainOnShutdownSec`, `RestartUntil`, `ForwardingPreserved`), single `replacements`, `passwordChanges`, `createdPeers`, `bindFailures`, and global `routerIDs`. `newListenerFactory` sets no `Device`.
- [ ] `internal/component/bgp/reactor/reload_globals.go` - `setGlobals` publishes `LocalAS` for the main table only when non-zero; nothing clears it when an instance's BGP stops or loses its local AS.
- [ ] `internal/component/bgp/reactor/gtsm_publisher.go` - Assumes one reactor owns all GTSM kernel state; `takeOverGTSMPublications` closes the prior publisher globally.
- [ ] `internal/component/bgp/reactor/reactor_address_watch.go` - Single address watch reads `network.InterfacePrefixes` for the default instance only, excluding named-instance interfaces.
- [ ] `internal/component/bgp/config/local_address_removed.go` - `verifyLocalAddressKept` checks only top-level `bgp` against default-instance addresses.
- [ ] `internal/component/bgp/config/loader.go`, `internal/component/bgp/config/register.go`, `internal/component/config/storage/restart_record.go` - Single 4096-byte `ZGR1` restart record carrying one router-wide expiry.
- [ ] `internal/component/bgp/plugin/register.go`, `internal/component/bgp/plugin/operation.go` - `bgp` registers `ConfigRoots: ["bgp"]`, runs one single-instance reactor, and decomposes operations without `NetworkInstance` on `ResourceRef` or instance-prefixed operation IDs.
- [ ] `internal/component/bgp/plugins/rib/rib.go`, `internal/component/bgp/plugins/rib/compaction.go`, `internal/component/bgp/plugins/rib/rib_remote.go` - Single `RIBManager` wired to `locrib.Default()` and `routeinstall.New`, one `runCompaction`, process-wide `activeManager` and route injector, metrics without `network_instance` label.
- [ ] `internal/component/bgp/plugins/rpki/rpki.go` - Single `rPKIPlugin` holding one `ROACache`, `aSPACache`, `originTracker`, `aspaTracker`, `perPeerActions`, `delivered`, `retentionVerdicts`, and RTR sessions for the default instance.
- [ ] `internal/component/bgp/plugins/filter_irr/filter_irr.go` - Single `irrPlugin` holding one `config`, `datasets`, `window`, `members`, `reader`, `readmit`, and `waits` for the default instance.
- [ ] `internal/component/bgp/plugins/filter_path_asn/register.go`, `internal/component/bgp/plugins/filter_family/register.go` - Both declare `ConfigReads: [policy, bgp]` and parse peer references from top-level `bgp` only; neither reads `network/instance/*/bgp` yet.
- [ ] `internal/component/bgp/plugins/rpki_decorator/decorator.go` - Uses `sdk.NewUnion("update", "rpki", ...)` and emits `update-rpki` without propagating `network-instance`; overlapping peer IPs across VRFs would cross-correlate without an instance key.
- [ ] `internal/component/bgp/plugins/rr/doctor.go`, `internal/component/bgp/plugins/bmp/bmp.go` - `rr/doctor.go` reads `tree.GetContainer("bgp")` directly; `bmp.go` calls `InjectWireRoute` without `table-id`.
- [ ] `internal/component/bgp/plugins/aigp/register.go`, `internal/component/bgp/plugins/aigp/aigp.go` - Registers the AIGP attribute JSON formatter and a minimal SDK plugin; session policy and forwarding live in `bgp/reactor`, best-path selection in `bgp-rib`.
- [ ] `internal/component/bgp/plugins/hostname/hostname.go`, `internal/component/bgp/plugins/softver/softver.go`, `internal/component/bgp/plugins/llnh/llnh.go`, `internal/component/bgp/plugins/route_refresh/route_refresh.go` - Lightweight capability plugins reading top-level `bgp` sections only.
- [ ] `internal/component/config/infra/bgp.go`, `internal/component/config/validate_mandatory_bgp.go`, `internal/component/config/bgp_peer_in_range.go`, `internal/component/config/bgp_neighbor_sources.go` - `ResolveBGPTree`, `SummarizeBGPPeers`, `ReserveGRMarker`, `PrepareGRMarker`, `bgpMandatoryFailures`, and peer-range/source validators inspect only `tree.GetContainer("bgp")` and hardcode `"bgp ..."` error prefixes; a BGP-in-VRF-only router fails `request restart` and doctor checks today.
- [ ] `internal/component/kernelcap/predicate.go`, `internal/component/doctor/checks_listener.go` - `SRv6InUse`, `mplsConfigured`, and listener doctor checks inspect only top-level `bgp`.
- [ ] `internal/core/family/registry.go`, `internal/core/network/connected.go` - `family.MustRegister` carries no instance-capable mark (`IPv4Unicast` and `IPv6Unicast` are registered here); `network.InterfacePrefixes` / `InterfaceAddrs` / `AddressInDetection` / `AddressOwed` assume the default instance only.
- [ ] `internal/component/iface/instance_operation.go`, `internal/component/config/transaction/depgraph.go`, `internal/component/config/transaction/operation.go` - Named-instance interface address operations set `op.Produces = nil`; `ResourceRef` carries no `NetworkInstance`; `resourceIdentity` and `DisturbedAddresses` ignore network instance.
- [ ] `internal/component/config/transaction/solver.go`, `internal/component/config/transaction/orchestrator.go`, `internal/component/config/transaction/executor.go` - `spec-vrf-4e-0-unwind-plugin-copies` is closed (`9d6f1a7174`), so `instancekey.Key` from the six early Option A commits is already unwound. `RoutingPriorities` and `OperationExecutor` key Phase 5b by single plugin name; `checkOperationRootCoverage` checks `rpc.SectionKey{Root, NetworkInstance}` per owner, so a single `bgp` process owning both `bgp` and `network/instance/*/bgp` must emit covering operations for every changed `(root, network-instance)` section whenever it decomposes any section.
- [ ] `internal/component/plugin/server/routing_activate.go`, `internal/component/plugin/server/dispatch_route_metrics.go`, `internal/component/plugin/process/` - `routing-activate` carries no `network-instances` selector and `process.Process` tracks activation as a single one-shot boolean; `opRouteMetrics` reads `locrib.Default()` only.
- [ ] `internal/component/bgp/redistribute/consumer.go`, `internal/component/config/loader_redistribute.go` - One BGP consumer on the main table; `OnOriginAdmissionLookup` registers once per consumer; refused-import fixes always print `delete ... import <source>`.
- [ ] `internal/component/plugin/registry/config_need.go`, `internal/plugins/connected/register.go` - `ConfigNeed` matches leaves/leaf-lists/containers but not list keys; `import connected` does not pull `connected`.

**Behavior to preserve:**
- Every configuration, CLI command, output format, nftables rule name, host route, log line, and error message on a router with no named network instances (except the intentional additions under "A router with no VRF").
- `MatchProtocol("tcp")` remains first in every GTSM listener term (IKE ESP fast-path invariant).
- Existing `uint64` peer owner keys, `SourceReceipt`, `SourcePolicyEpoch`, and zero-copy `ContextID` forwarding inside each VRF.
- Default-instance behavior for moved, deleted, or runtime-lost local addresses.

**Behavior to change:**
- `bgp` becomes valid inside `network { instance <name> { ... } }` with the unicast + filter feature set (parent C-1 (a)).
- The single `bgp` reactor and all VRF-capable BGP plugins become multi-VRF in one process each.
- `table-id` becomes mandatory on `route-metrics` and `inject-wire-route`.
- Every BGP/RIB/RPKI/filter metric carries `network_instance`.
- `ZGR2` replaces `ZGR1` for per-table graceful restart deadlines.
- Published local origin AS is maintained per table and cleared on VRF BGP stop/reload.
- Refused-import fix path and `import connected` auto-load apply in both default and named instances.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Device-bound sockets | `internal/core/network/network.go`, `RealListenerFactory.Device`, `RealDialer.Device` | Binds TCP listeners and dialers to a VRF device via `SO_BINDTODEVICE` | Extends: per-instance listeners and dialers in the single `Reactor` set `Device` to the VRF name |
| VRF-following listeners | `internal/core/vrffollow/listener.go`, `ListenNow`, `ListenNowOrLater` | Reopens sockets when a Linux VRF device is recreated with a new ifindex | Extends: named-instance BGP listeners wrap `vrffollow.Listener` and re-apply MD5 keys and GTSM hop limits |
| Per-table Loc-RIB & forked sinks | `internal/core/rib/locrib/table_set.go`, `TableSet.Table`; `internal/core/rib/routeinstall/sink.go`, `NewForTable` | Holds one Loc-RIB and one forked route-install sink per routing table | Extends: each per-instance `RIBManager` inside the single `bgp-rib` process binds `Table(tableID)` / `NewForTable(tableID)` |
| Wildcard `ConfigRoots` delivery | `internal/component/config/declared_root.go`, `DeclaredRootEntries`; `docs/architecture/plugin/plugin-system.md` | Delivers per-instance `ConfigSection` slices with `NetworkInstance`, table ID, and member interfaces to one single-process plugin | Extends: `bgp` and VRF-aware BGP plugins declare `network/instance/*/bgp` alongside `bgp` (and `ConfigNeeds` on `network/instance/*/bgp`) |
| BGP YANG groupings & VRF wire contract | `spec-vrf-4e-1-bgp-vrf-foundation` (closed in `c5ae557255`) | Provides reusable `grouping bgp-instance-config`, the `/network/instance/*/bgp` YANG augment (plus 14 purely per-VRF and 3 split sub-plugin augments), `network-instance` on RPCs/`DirectBridge`/`StructuredEvent`/`CapabilityInjector`/`FilterInsertions`/`Claims`/`report`, and `bus endpoint` VRF binding | Extends: 4e-2 consumes `4e-1`'s YANG augments and VRF-tagged contracts directly, enforces unicast-only family admission (`Parent C-1`), and wires the live multi-VRF engine and plugins |
| Walk over per-instance blocks | `internal/component/config/loader_redistribute.go`, `redistributeBlocks` | Iterates top-level and per-instance blocks with path, table, and interfaces | Extends: generalized in `internal/component/config` so BGP checks, doctor checks, `kernelcap`, `gtsm`, and `copp` share one walk |
| Local-address removal check & dormant peers | `internal/component/bgp/config/local_address_removed.go`, `verifyLocalAddressKept`; `networkinstance.AddressesOf` | Refuses commits removing a BGP peer's local address in the default instance; makes peers dormant on runtime loss | Extends: judges each instance's BGP block against that instance's addresses; probes bind on the VRF device |
| Per-table origin AS | `internal/core/rib/policy/rpki.go`, `PublishLocalOriginAS` | Stores one local origin AS per routing table; `0` clears | Extends: single `Reactor` publishes/clears per-instance table AS on start, reload, and instance removal |
| Per-table redistribution replay | `internal/plugins/redistribute/replay.go`, `replayCoordinator` | Keys replay state by `(table, peer)` but currently passes main table | Extends: passes the instance's table ID from VRF-tagged peer state events |
| List-key `ConfigNeed` | `internal/component/plugin/registry/config_need.go`, `ConfigNeed` | Pulls optional provider when a config leaf/leaf-list holds `Value` | Extends: matches list keys when the path ends at a YANG list so `import connected` pulls `connected` |
| Instance-first CLI dispatch | `internal/component/command/instance_line.go`, `SplitInstance`; `CommandDecl.Instance` | Parses `<verb> network instance <name> ...` and passes `instance` to handlers | Extends: BGP verbs (including streaming `monitor`, `create`, `update`, `delete`) declare `Instance: true` |
| Operation decomposition & routing solver | `internal/component/config/transaction/solver.go`, `orchestrator.go`; `internal/component/plugin/server/routing_activate.go` | Decomposes `bgp` and `interface` ops, checks root coverage, orders Phase 5b by `rib distance` | Extends: `ResourceRef.NetworkInstance`, instance-prefixed op IDs, mixed-instance coverage guard handling, and per-`(owner, distance)` routing buckets + optional `network-instances` on `routing-activate` |
| Restart record | `internal/component/config/storage/restart_record.go` | 4096-byte atomic file (`ZGR1`) storing one restart expiry | Extends: `ZGR2` layout storing router restart time plus 2 bytes per routing table inside the same 4096 bytes |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | `internal/component/bgp/reactor` | "**The read covers the default network instance.**" | departs | One shared kernel address + neighbor watch in the single `Reactor` reads per-instance address/neighbor views for every active VRF |
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | `internal/component/bgp/reactor` | "and neither does an interface of a named network instance." | departs | An interface of a named instance owes its addresses to listeners of that instance, and DAD detection checks the peer's instance (AC-40) |
| `docs/architecture/bgp/interface-event-reactions.md` | A commit that removes an address BGP uses | `internal/component/bgp/config` | "an interface of the default network instance had that address before, and none has" | departs | `verifyLocalAddressKept` walks every BGP block and judges each instance against `networkinstance.AddressesOf(instance)` before and after the commit (AC-32) |
| `docs/architecture/bgp/interface-event-reactions.md` | Constraints | `internal/component/bgp/reactor` | "BGP sends `bgp/listener-ready` for an address once every listener the address" | departs | `(bgp, listener-ready)` carries optional `network-instance` (`omitempty`, absent for `default`) so operation settlement wakes only the matching instance's wait |
| `docs/architecture/bgp/protocol-event-capture.md` | Enabling it | `internal/component/bgp/reactor` | "One file per peer, named `bgp-<peer-address>.jsonl`." | departs | Named-instance peer captures write `bgp-<instance>-<peer-address>.jsonl` while default-instance captures keep `bgp-<peer-address>.jsonl` (AC-45) |
| `docs/architecture/gtsm.md` | Entry point and data-plane registration | `internal/component/gtsm` | "One reactor at a time publishes, because the kernel state belongs to the process." | agrees | Under Option B2, one multi-VRF `Reactor` publishes per-instance GTSM slices to one GTSM publisher in the daemon process |
| `docs/architecture/gtsm.md` | Firewall table `ze_gtsm` and rule ordering | `internal/component/gtsm` | "Static peer terms (and any `claimTerm` for a static peer inside a wider GTSM range) come first, followed by ranges ordered by `narrowestFirst`" | departs | `ze_gtsm` places named-instance rules (`MatchProtocol("tcp")` then `iifname <vrf>`) first, followed by one VRF-accept term, then unchanged default-instance rules; within each part static peers and `narrowestFirst` order stay intact (AC-26) |
| `docs/architecture/gtsm.md` | Rules of a group with a local address | `internal/component/gtsm` | "The address ends the name after `__to-`, ahead of the interface:" | departs | Named-instance GTSM rule names also include `<instance>` so identical peer/range/port/local addresses in two VRFs keep distinct names; default-instance rule names are unchanged (AC-26, AC-47) |
| `docs/architecture/gtsm.md` | Rules of a link-local peer | `internal/component/gtsm` | "Ze has no such peer: BGP runs in the default network instance only, and a peer that names an interface of another one is refused." | departs | BGP runs in named instances with GTSM rules matching `iifname <vrf>`, and Phase 2 settles link-local GTSM in a VRF via the first passing kernel candidate or refusal by name (AC-48) |
| `docs/architecture/gtsm.md` | Per-peer `RTAX_HOPLIMIT` host routes | `internal/component/gtsm` | "by destination, in the main table, with the protocol `rtproto.GTSM`." | departs | `ownRoutes`, install, withdrawal, and earlier-run startup sweep (`listHopLimitRoutes`) run per instance in that instance's routing table (`RT_TABLE_MAIN` plus each VRF table) (AC-26) |
| `docs/architecture/gtsm.md` | What a stop leaves | `internal/component/gtsm` | "A reload that removes `bgp` from a running daemon removes both." | departs | Removing one instance's `bgp` block withdraws only that instance's GTSM rules and host routes; `ze_gtsm` is removed only when the last instance's `bgp` block is removed |
| `docs/architecture/gtsm.md` | Doctor checks and diagnostic codes | `internal/component/gtsm` | "ip -4 route flush table main proto 249; ip -6 route flush table main proto 249" | departs | GTSM doctor checks inspect every BGP instance's table and print that instance's table ID (`table <id>`) in route inspection and flush fix commands (AC-22, AC-26) |
| `docs/architecture/route-selection.md` | Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2) | `internal/component/bgp/plugins/rib` | "a next hop up in the main route table alone. A forked RIB asks the engine through" | departs | Each per-instance `RIBManager` resolves next hops in its own table (`locrib.Table(tableID)` / `route-metrics` with mandatory `table-id`) (AC-6) |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/component/bgp/plugins/cmd` | "Most routing protocols and services of Ze still run in the default instance only," | departs | Alongside OSPF and IS-IS, BGP now runs in named network instances too, and every BGP verb (`show`, `clear`, `request`, `monitor`, `update`, `create`, `delete`) declares `Instance: true` under `<verb> network instance <name> bgp ...` (AC-2, AC-39) |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin/server` | "Activate a deferred routing protocol in ascending `rib distance` order after Stage 2" | departs | `RoutingActivateInput` adds optional `network-instances` (`omitempty`, absent = default/all) and `process.Process` tracks activation per `(owner, distance)` bucket so one `bgp` process activates eBGP and iBGP VRF classes at their own `rib distance` step while keeping `{}` byte-identical on default/single-bucket routers (AC-25) |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | `internal/component/plugin/server` | "For the root `network/instance/*/<block>` the engine asks once for each network instance" | departs | `config-operation-decompose` for `network/instance/*/<block>` also carries that instance's `disturbed-addresses` so `bgp` stops/restarts only peers disturbed in that VRF (AC-32) |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | `internal/component/plugin/server` | "It reads the main table (254) only, and a prospective route that names another" | departs | `route-metrics` requires explicit `table-id` (`254` or `1000..1999`) and resolves against `locrib.Table(tableID)` (AC-6) |
| `docs/architecture/api/process-protocol.md` | Plugin to Engine | `internal/component/plugin/server` | "Inject a raw BGP UPDATE body into the RIB" | departs | `inject-wire-route` requires explicit `table-id` (`254` or `1000..1999`), dispatches to `ribs[instanceForTable(tableID)]`, and refuses cross-VRF table injection from VRF-pinned external endpoints (AC-5, AC-51) |
| `docs/architecture/config/apply-ordering.md` | A change of the network instances | `internal/component/iface` | "An address in a named instance is no address of the default one, so its two operations have" | departs | Named-instance address operations populate `Produces` with `ResourceRef.NetworkInstance` so disturbed-address ordering protects BGP peers in that VRF (AC-32) |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config` | "in Phase 5a and sort routing protocol groups in Phase 5b by ascending" | departs | Solver keys Phase 5b routing groups by `(owner, distance)` bucket so one `bgp` process applies eBGP VRFs at `rib distance ebgp` and iBGP VRFs at `rib distance ibgp` with zero intra-bucket stagger (AC-25) |
| `docs/architecture/config/transaction-protocol.md` | Estimate Lifecycle | `internal/component/config` | "`RoutingStaggerAllowance` (`computeApplyDeadline`), which adds `(routingOwners - 1) * routingStagger`" | departs | Counts distinct routing distance steps (buckets), not one stagger per VRF inside the same `(owner, distance)` bucket (AC-25) |
| `docs/architecture/config/transaction-protocol.md` | Derived edges: produces and consumes | `internal/component/config` | "name, a peer by its name, an address by its IP. The prefix length is no part of" | departs | Named-instance addresses and BGP peers carry `NetworkInstance` on `ResourceRef`; the default instance omits it so default-only keys stay unchanged |
| `docs/architecture/config/transaction-protocol.md` | Zone 2 to Zone 3 management hook and Phase 5b routing stagger | `internal/component/config` | "`OperationExecutor.Execute` spaces distinct routing owners by" | departs | Spaces distinct `(owner, distance)` routing buckets by `DefaultRoutingStagger` (1 s) with zero intra-bucket stagger across VRFs sharing one `(owner, distance)` bucket (AC-25) |
| `docs/architecture/config/transaction-protocol.md` | Settlement waiter protocol | `internal/component/config` | "The waiter's callback checks whether the event payload contains the expected" | departs | Settlement waiters match both resource value and `network-instance` (absent for `default`) so `(bgp, listener-ready)` wakes only the matching instance's operation |
| `docs/architecture/config/transaction-protocol.md` | Side-Effect Events (produced during apply) | `internal/component/config` | "BGP listener bound to address" | departs | `(bgp, listener-ready)` carries optional `network-instance` (`omitempty`, absent for `default`) |
| `docs/architecture/forked-route-install.md` | Scope | `internal/component/plugin/server` | "The metrics answer for the main table alone: a prospective entry that names" | departs | `route-metrics` and `inject-wire-route` require explicit `table-id` (`254` or `1000..1999`), isolating each instance's `RIBManager` to its own table (AC-5, AC-6, AC-51) |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | Decisions | `internal/plugins/copp` | "It lists `bgp` under `ConfigReads`, not `ConfigRoots`:" | departs | `copp` adds `network/instance/*/bgp` to `ConfigReads` and emits per-VRF neighbor terms (`iifname <vrf>`) ahead of a VRF unknown-source drop and default-instance terms (AC-37) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/component/bgp/plugins/rib` | "Four of them — `connected`, `static`, `isis`, and `ospf` — also install the routes of a network instance in the table of that instance." | departs | Single `bgp-rib` now also installs selected routes of named instances into `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)` alongside `connected`, `static`, `isis`, and `ospf` (AC-1) |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/component/config` | "Any other key inside an instance (`bgp`, `import`, `route-distinguisher`, `route-target`) is an unknown field," | departs | `bgp` becomes a live runtime block inside `network { instance <name> }` on top of `4e-1`'s YANG augments; default-only sub-blocks are refused by name (AC-20) |
| `docs/architecture/config/syntax.md` | Peer Name Rules | `internal/component/config` | "Two peers with the same name produce a config validation error" | departs | Peer-name uniqueness is enforced per BGP block (within one network instance), so `red` and `blue` may each define a peer of the same name |
| `docs/architecture/iface/management.md` | A host address is an address of the default network instance | `internal/component/iface` | "A feature that chooses or checks an address of its own does it for the default network" | departs | BGP local-address checks, DAD waits, and dormant probes evaluate each instance against that instance's own addresses (AC-32, AC-40) |
| `docs/features/interfaces.md` | Capability Table | `internal/component/iface` | "BGP, firewall rules, and the other services run in the default instance only." | departs | Alongside static routes, IS-IS, and OSPF, BGP now runs in named instances, and `redistribute` rules naming `bgp` are accepted when the instance has a `bgp` block (AC-21) |
| `docs/architecture/core-design.md` | Redistribution Bus Requirements (Replacing Derived Bindings) | `internal/component/bgp/config` | "Only the rules of table 254 are counted, because every peer is in the default" | departs | Redistribution bus requirement checks run per BGP block/table across `default` and every configured named instance (AC-21) |
| `docs/architecture/core-design.md` | Redistribution stays in one routing table | `internal/component/bgp/reactor` | "The AS stays when BGP is removed" | departs | Single multi-VRF `Reactor` clears `PublishLocalOriginAS(tableID, 0)` (and triggers table replay) when an instance's `bgp` block or `local-as` is removed so redistributed routes in that table evaluate unvalidated while other instances keep their origin AS (AC-42) |
| `docs/architecture/core-design.md` | Redistribution stays in one routing table | `internal/plugins/redistribute` | "Every consumer and peer of today belongs to table `254`, so the config check refuses each rule of a named instance, whose destination cannot run there yet" | departs | Per-table BGP consumers and BGP peers run in both `default` (table `254`) and configured named instances (tables `1000..1999`), and `redistribute` rules naming `bgp` in a named instance are accepted when that instance configures `bgp` (AC-21, AC-41) |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin/registry` | "A need holds when the leaf at `Path`, reached through containers in the `ToPluginMap` form, carries `Value`" | departs | Extends `ConfigNeed` evaluation to also match list keys when `Path` ends at a YANG list so `import connected` auto-loads `connected` without a `connected` or top-level `bgp` block (AC-44, Phase 10) |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | `internal/component/plugin/registry` | "`Register` refuses `*` as the first or last element, and each owner's `TestConfigNeedPathsExistInSchema` (`configneedtest.PathFault`) refuses a list not followed by it." | departs | Extends `ConfigNeed` and `configneedtest.PathFault` to allow a `ConfigNeed` path ending at a YANG list (matching its list key against `Value`) so `import connected` auto-loads `connected` (AC-44, Phase 10) |
| `docs/architecture/core-design.md` | Redistribute Late-Join Replay | `internal/plugins/redistribute` | "Replays increment `ze_bgp_redistribute_replay_total{source}`." | departs | Late-join replay targets `(table, peer)` / `(network-instance, peer)` and `ze_bgp_redistribute_replay_total` carries label `network_instance` (AC-21, parent P-5) |
| `docs/architecture/core-design.md` | Route Metadata and Modification Accumulator | `internal/component/bgp/reactor` | "Each suppression increments `ze_bgp_update_modify_failed_total{reason}`" | departs | BGP Prometheus metrics carry label `network_instance` (`"default"` for the default instance, parent P-5) |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | `internal/component/bgp/reactor` | "plus the per-peer counter `ze_bgp_adj_rib_out_suppressed_total{peer}` on `/metrics`" | departs | Adj-RIB-Out BGP metrics (`suppressed`, `withheld`, `held_for_rib`) carry label `network_instance` alongside `peer` (`"default"` on default instance, parent P-5) |
| `docs/architecture/doctor-and-health-checks.md` | The BGP engine's runtime check | `internal/component/bgp/reactor` | "A peer has waited more than one minute because no interface has its local address." | departs | Single multi-VRF `Reactor.doctorSnapshot` covers every configured VRF; findings (including `doctor-bgp-peer-awaits-address`) name the instance and print `network instance <name>` paths and fix commands (AC-22) |
| `docs/architecture/behavior/peer-lifecycle.md` | What a refused listener tells the operator | `internal/component/bgp/reactor` | "configured address and port and what configured them (`listenOwner`: the peer" | departs | Refused listeners in a named instance also name that instance in the first line and fix command (AC-22) |
| `docs/architecture/api/commands.md` | Monitor Commands | `internal/component/bgp/plugins/cmd` | "monitor event                                                     # All events, all peers" | departs | Bare `monitor event` / `monitor bgp` streams the default instance; `monitor network instance <name> bgp` streams events for that named instance (AC-39) |
| `docs/architecture/web-interface.md` | Per-User Editor | `internal/component/plugin/server` | "schema checks, remote pipe validation, original command authorization and START/STOP" | departs | For instance-form streams (`monitor network instance <name> bgp`, the first instance-capable stream), authorization judges the bare command while START/STOP accounting records the full instance-form line (AC-39) |
| `docs/architecture/irr-owner.md` | Who may touch which key | `internal/component/bgp/plugins/filter_irr` | "`meta/irr-interest/bgp-filter-irr` alone (`RegisterPluginKeyInstance`)" | agrees | Under Option B2, the single `bgp-filter-irr` process keeps the single `meta/irr-interest/bgp-filter-irr` key holding the union of AS-SETs across all VRFs (AC-54) |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | `internal/component/config` | "At startup BGP can use an unexpired permission once, after the owner durably" | agrees | `ZGR2` is prepared once and consumed once at startup, handing each instance in the single `Reactor` its own restart deadline (AC-27) |
| `docs/architecture/bfd.md` | Design | `internal/component/bgp/reactor` | "A loop can start before the VRF device exists, for a session of the configuration and" | agrees | BGP peers in a named instance pass `network-instance` on BFD client requests, joining that VRF's BFD loop (AC-18) |
| `docs/architecture/bfd.md` | Facts | `internal/component/bgp/reactor` | "The BFD session that a BGP peer asks for gets the VRF of its BGP: FRR 10.7.1 takes it from the BGP instance of the peer, and BIRD 3.4.1 from the BGP protocol." | agrees | Matches FRR 10.7.1 and BIRD 3.4.1: BGP peer BFD requests carry the peer's network instance (AC-18) |
| `standards/rfc/short/rfc5082.md` | Compliance Checklist | `internal/component/gtsm` | "[RFC5082-3-2] [MUST] RFC 3682 [RFC3682] did not specify how to handle" | agrees | Per-table `RTAX_HOPLIMIT` host routes set TTL=255 for GTSM-protected peers and their related ICMP errors in each instance's table (AC-26) |
| `standards/rfc/short/rfc5082.md` | Compliance Checklist | `internal/component/gtsm` | "[RFC5082-3-4] [MUST NOT] + MUST NOT drop (as part of GTSM processing) packets classified as Trusted or Unknown. (§3)" | agrees | `ze_gtsm` judges each instance's rules by `iifname <vrf>` so GTSM on a peer in `red` never drops Trusted or Unknown packets in `blue` or `default` (AC-26) |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC4724-4.1-4] [MUST] To re-establish the session with its peer, the Restarting Speaker MUST" | agrees | Each instance with a nonzero `ZGR2` restart time sets the Restart State bit on re-establishment; instances with restart time 0 do not (AC-27) |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC4724-4.2-6] [MUST NOT] In re-establishing the session, the" | agrees | An instance with no `ZGR2` record (or on cold start) never sets the Restart State bit even when another instance restarted (AC-27) |
| `standards/rfc/short/rfc5882.md` | Compliance Checklist | `internal/component/bgp/reactor` | "[RFC5882-4.4-1] [MUST] If multiple control protocols wish to establish BFD sessions with the same remote system for the same data protocol, all MUST share a single BFD session. (§4.4)" | agrees | Reactor BFD client requests include `network-instance`, sharing one VRF BFD session with other clients to the same remote system (`TestMultiHopClientsInAVRFShareOneSession`, AC-18) |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The RIB owes no order between" | agrees | Preserved inside each instance's `RIBManager` in the single `bgp-rib` process |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/rs` | "Record the exact count, latest reason" | agrees | Per-peer refusal counters stay keyed by `(network-instance, addr)` inside the single `Reactor` |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/plugins/role` | "Follow the RFC, BIRD and FRR" | agrees | Single `bgp-role` process preserves RFC 9234 OTC withholding inside each instance |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Every engine operation names the message" | agrees | Every engine operation (`route-metrics`, `inject-wire-route`, `routing-activate`) keeps its declared authorization and adds VRF/table scope checks |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Engine-to-plugin event delivery never drops events" | agrees | Single-process VRF-aware plugins receive lossless VRF-tagged events over `DirectBridge` and RPC |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "At boot, a plugin that only" | agrees | Boot failure and reload fail-closed semantics stay unchanged; `network/instance/*/bgp` is a written block |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/plugin/server` | "Narrow exception to the 2026-11-23 bus-filter" | agrees | ExaBGP `AS_SET` origination grant is unchanged and remains scoped to verified `ze exabgp plugin` endpoints |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp/plugins/filter_irr` | "A peer filtered by IRR does" | agrees | Single `bgp-filter-irr` process keeps per-instance peer waits and dynamic-range OPEN holds |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | `internal/component/bgp/plugins/filter_irr` | "Lists refresh at the configured interval." | agrees | Single `bgp-filter-irr` process shares one refresh/cache lifecycle across VRFs and raises doctor/metric warnings on refresh failure |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The BGP RIB resolves next hops" | agrees | Preserved; `bgp-rib` resolves per-table connected next hops and `import connected` auto-loads `connected` via list-key `ConfigNeed` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "The pipe wins: a command path" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "answer of the command before it." | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "When BGP graceful restart is enabled," | agrees | Reserved 4096-byte `ZGR2` record stores per-table restart times ahead of restart and keeps peers up if persistence fails |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "output, a record holding scalar keys" | agrees | Unchanged by BGP-in-VRF; operational CLI grammar and rendering rules stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "and `show bgp family` are retired" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Unchanged by BGP-in-VRF; operational CLI grammar and rendering rules stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "The shell commands `ze interface up`," | agrees | Unchanged by BGP-in-VRF; operational CLI grammar and rendering rules stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Each operational subject owns one rich," | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "are standard pipe commands across subjects." | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "fits the terminal horizontally. Ze uses" | agrees | Unchanged by BGP-in-VRF; operational CLI grammar and rendering rules stay intact |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Identity-keyed maps no longer exist in" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "`peer` vs `address` field names across" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Uniform route payload shape and pipe" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "keys declares one default selector: one" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "When the one word typed after" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "A word left over after a" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Every command declares, for each of" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "`show bgp` and `show bgp rib`," | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Before the first release Ze owes" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "A command may not register a" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "A configured object whose name is" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "word typed after `show bgp rib`" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "is pre-processing: it narrows the command's" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "The BGP peers are their own" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "`show bgp peer` answers the peer" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "answers the BGP summary as the" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "the state cell of each peer" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "names the configured peer in `name`," | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Every operational JSON key and every" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "On `show bgp peer`, the default" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Thomas said (voice-transcribed) “we also want" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "selects peers in remote AS 65001." | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "On `show bgp peer`, `name` selects" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "A named commit holds announcements through" | agrees | Preserved unchanged; `<verb> network instance <name>` prefixes the command and pipes/selectors/field names act identically inside that instance |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/redistribute` | "RIB code the reactor code are" | agrees | Single `bgp` and single `bgp-rib` come from the same build and share the same registered family set |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "we should use/store the hash of" | agrees | New `/network/instance/*/bgp` and `ze-plugin-engine.yang` changes flow through the same hashed YANG cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A fresh download generates the built-in" | agrees | New `/network/instance/*/bgp` and `ze-plugin-engine.yang` changes flow through the same hashed YANG cache |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The interactive CLI and config editor" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The settings a client gives feature" | agrees | `4e-2` reuses `4e-1`'s `grouping bgp-instance-config` (inheriting the existing inline `container bfd` and `ze:reference "bfd-profile"` in `ze-bgp-conf.yang` without duplicating it or introducing a new cross-feature dependency); relocating BGP BFD into a separate compound-gated augment is outside `4e-2`'s scope |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`):" | agrees | `4e-2` reuses `4e-1`'s `grouping bgp-instance-config` (inheriting the existing inline `container bfd` subtree in `ze-bgp-conf.yang` without duplicating it or introducing a new cross-feature dependency); moving those leaves out of `ze-bgp-conf.yang` is outside `4e-2`'s scope |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "BFD client grammar across BGP, OSPFv2/OSPFv3," | agrees | Named-instance BGP peers reuse the existing `bfd { profile <name>; }` form inherited through `4e-1`'s `grouping bgp-instance-config` with global BFD profiles |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A session editor (SSH, attached console)" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The adoption offer is by identity" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Adopting requires the `config set` permission," | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Only the sessions of the same" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The config editor's session verbs are" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The allow and deny source lists" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "WireGuard, whose socket the kernel holds," | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`policy { address-group <name> }` is" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Refuse the commit: a deny, drop" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "One keyword, `none`, may stand alone" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A deny, drop or reject rule" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "is superseded where it refuses a" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every named definition a config references" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group names each source" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A list may name a defined" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Keep `address-group` with `cidr`, `port-group` with" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A nonempty group with no address" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The longest matching prefix wins across" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Equal-length matches on both service lists" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "A management access change that would" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Protect the entire `policy` root against" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Investigate chained set lookups and XFRM" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group has at most" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An address group `url` accepts HTTP" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use the group-level `invert yes` modifier" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "`invert yes` applies to `cidr`, `dns`," | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The 2026-12-12 row above is narrowed" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "{ address-pair-group <name> { pair <id>" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Add `external` as a 6th mutually" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The two 2026-12-18 rows above are" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "When the same YANG structure or" | agrees | Implemented directly: `/network/instance/*/bgp` augments reuse the BGP YANG groupings from 4e-1 via YANG import (`uses`) |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Use `tcp-mss` for the fixed MSS" | agrees | Unchanged by BGP-in-VRF; firewall/policy-routing `tcp-mss` and IGP `key-chain` naming are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Every service that contacts a configured" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The source address of the row" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Ze has no built-in server. It" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "An IPsec peer that Ze connects" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "Completion lists the well-known public DNS" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "On a service that binds its" | agrees | Unchanged by BGP-in-VRF; config editor, service ACL, and source-address rules are not altered here |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config` | "The 2026-12-12 `policy` root protection row" | agrees | `policy` definitions stay global and are referenced by name from any instance's `bgp` block; group/firewall semantics are unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server` | "With no daemon running, a command" | agrees | Offline external plugin query validation is unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin/server` | "Every Ze routing plugin (`bgp`, `bgp-rib`," | agrees | Implements Option B2 directly: one multi-VRF BGP `Reactor`, one `bgp-rib` with per-VRF `RIBManager`, shared RPKI/IRR caches, and one process per built-in BGP plugin |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop" | agrees | FlowSpec remains default-instance-only (AC-20); default-instance behavior is unchanged |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "A condition-flip rebuild of a direct" | agrees | Direct refeed-local and replay provenance (`SourceReceipt`, owner keys) stay preserved inside each instance's `RIBManager` |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A commit fails when it configures" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A configuration that holds such a" | agrees | Refusal parity across commit, reload, and `ze config validate` is preserved for single-walk BGP checks |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The VPP firewall verifier, not a" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Every data-plane selector names the plane" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "BGP egress next-hop rewriting belongs exclusively" | agrees | Export chain `next-hop:auto` and implied-filter reporting apply identically inside each VRF's BGP peer chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Egress export chains configure next-hop rewriting" | agrees | Export chain `next-hop:auto` and implied-filter reporting apply identically inside each VRF's BGP peer chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are" | agrees | Export chain `next-hop:auto` and implied-filter reporting apply identically inside each VRF's BGP peer chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Within an export chain, explicit next-hop" | agrees | Export chain `next-hop:auto` and implied-filter reporting apply identically inside each VRF's BGP peer chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "<name> { rule <name> { set" | agrees | Export chain `next-hop:auto` and implied-filter reporting apply identically inside each VRF's BGP peer chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Auto-appended trailing `next-hop:auto` applies only to" | agrees | Export chain `next-hop:auto` and implied-filter reporting apply identically inside each VRF's BGP peer chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Every automatic filter-chain member Ze inserts" | agrees | Export chain `next-hop:auto` and implied-filter reporting apply identically inside each VRF's BGP peer chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Ze always starts. The configuration of" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The rule of 2026-11-23 above, that" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The two rows of 2026-11-26 above" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Each plugin registers its own implied" | agrees | Unchanged (superseded by 2026-12-14 existing plugin failure handling) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "When a plugin whose `mandatory` value" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Keep existing plugin failure handling. This" | agrees | Unchanged by BGP-in-VRF; MPLS, firewall, and authorization-profile rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the" | agrees | Single multi-VRF `Reactor` keeps the atomic published peer slice and lock-free write path across all instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The two reactor commands that write" | agrees | Single multi-VRF `Reactor` keeps the atomic published peer slice and lock-free write path across all instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An incomplete BGP peer definition, an" | agrees | Per-peer error isolation and live-vs-reestablish reload behavior apply per `(network-instance, addr)` peer |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An accepted configuration commit retries every" | agrees | Per-peer error isolation and live-vs-reestablish reload behavior apply per `(network-instance, addr)` peer |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A firewall term's `source-address` and `destination-address`" | agrees | Unchanged by BGP-in-VRF; MPLS, firewall, and authorization-profile rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Table-0 MPLS ingress pushes flow through" | agrees | Unchanged by BGP-in-VRF; MPLS, firewall, and authorization-profile rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Ze provides the built-in `admin` and" | agrees | Unchanged by BGP-in-VRF; MPLS, firewall, and authorization-profile rules are untouched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A BGP prefix-list entry may name" | agrees | Global `policy` prefix-lists and address groups work identically in VRF BGP chains |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Ze accepts by default a second" | agrees | Router-ID collision tracking (`routerIDs`) is scoped per instance inside `instanceBGPConfig` with the same default warn behavior |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Ze never starts with a policy" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The two 2026-11-26 and 2026-11-29 rows" | agrees | Boot, rescue, VPP/kernel backend checks, and plugin failure rules are preserved; single-walk BGP checks apply uniformly across instances |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "modifies an existing config line (such" | agrees | Inline `# implied:` formatting applies identically to filter lists inside named instances |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Everything on the bus is a" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "A `send > to` list written" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "A `receive > from` list limits" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "A send and a receive allow-list" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "What is written on the participant" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "The bus does not arbitrate between" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "One display shows every registered default" | agrees | Preserved; bus effective-entry display lists single-process participants and VRF-pinned endpoints too |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Keep allowing plaintext gNMI on loopback" | agrees | Unchanged by BGP-in-VRF; REST/gRPC/gNMI auth and delta-commit rules stay intact |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "REST, gRPC and gNMI give no" | agrees | Unchanged by BGP-in-VRF; REST/gRPC/gNMI auth and delta-commit rules stay intact |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Route distribution that is not normal" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "An origin NLRI that carries an" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "The dissemination role graph is compiled" | agrees | Preserved under 4e-1/4e-2: single-process participants and VRF-pinned bus endpoints compile into one VRF-scoped graph with no peer-level RIB switches |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "An API config session (REST, gRPC," | agrees | Unchanged by BGP-in-VRF; REST/gRPC/gNMI auth and delta-commit rules stay intact |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "The short form at the edge" | agrees | Unchanged by BGP-in-VRF; config printing and editor rules stay intact |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A list the printer groups into" | agrees | Unchanged by BGP-in-VRF; config printing and editor rules stay intact |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A validation hint whose line is" | agrees | Unchanged by BGP-in-VRF; config printing and editor rules stay intact |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A deactivated list entry never shares" | agrees | Active/inactive key uniqueness holds inside each instance's BGP block; inactive instance blocks start nothing |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "`ze config edit -f` refuses a" | agrees | Unchanged by BGP-in-VRF; config printing and editor rules stay intact |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "`connection md5` of a BGP peer," | agrees | TCP-MD5 password binds to the peer's `remote ip` on that instance's VRF-bound listener/dialer (A-2) |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A BGP configuration where the address" | agrees | Peer-in-range overlap check runs per BGP block through the single walk so distinct instances never collide |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/config` | "A duplicate watchdog route, or a" | agrees | Watchdog remains default-instance-only (refused in named instances); default-instance behavior is unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "A peer with `rib from disable`" | agrees | Preserved unchanged; ExaBGP scripts stay bus endpoints and may bind to a VRF via 4e-1 `bus endpoint { network-instance <vrf>; }` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "Use the 5.0 format for API" | agrees | Preserved unchanged; ExaBGP scripts stay bus endpoints and may bind to a VRF via 4e-1 `bus endpoint { network-instance <vrf>; }` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "An ExaBGP script is an ordinary" | agrees | Preserved unchanged; ExaBGP scripts stay bus endpoints and may bind to a VRF via 4e-1 `bus endpoint { network-instance <vrf>; }` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "The routes of a migrated ExaBGP" | agrees | Preserved unchanged; ExaBGP scripts stay bus endpoints and may bind to a VRF via 4e-1 `bus endpoint { network-instance <vrf>; }` |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/component/bgp/reactor` | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`)" | agrees | Preserved unchanged; ExaBGP scripts stay bus endpoints and may bind to a VRF via 4e-1 `bus endpoint { network-instance <vrf>; }` |
| `docs/architecture/aaa-tacacs.md` | Design decisions | `internal/component/config` | "A RADIUS or TACACS+ server that" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Ze excludes BGP route-flap dampening (RFC" | agrees | Route-flap dampening remains excluded in all instances |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Interface and neighbor change re-advertisement runs" | agrees | Single `Reactor` preserves immediate first-flip and per-peer cooldown coalescing inside each VRF; route-flap dampening remains excluded |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The unit of an interface or" | agrees | Per-peer family re-advertisement and cooldown behavior stay unchanged inside each VRF |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "A peer's link scope is published" | agrees | Single `Reactor` runs one shared address/neighbor watch and publishes per-instance link scopes via `scopePublishMu` |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "A commit that removes an address" | agrees | Extended per instance: `verifyLocalAddressKept` refuses removing a peer's local IP in its VRF, and runtime loss makes only that VRF's peer dormant until restored (AC-32) |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The loss of its local address" | agrees | Extended per instance: `verifyLocalAddressKept` refuses removing a peer's local IP in its VRF, and runtime loss makes only that VRF's peer dormant until restored (AC-32) |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr` | "Graceful Restart and Long-Lived Graceful Restart" | agrees | Single `bgp-gr` process preserves symmetric `short-lived`/`long-lived` config, `LLGR_STALE`, and `NO_EXPORT` rules inside each VRF |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr` | "Preserve LLGR_STALE on every further advertisement" | agrees | Single `bgp-gr` process preserves symmetric `short-lived`/`long-lived` config, `LLGR_STALE`, and `NO_EXPORT` rules inside each VRF |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/gr` | "Toward an IBGP neighbour without LLGR" | agrees | Single `bgp-gr` process preserves symmetric `short-lived`/`long-lived` config, `LLGR_STALE`, and `NO_EXPORT` rules inside each VRF |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Whenever a setting has an environment" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Configuration settings remain in their own" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "The precedence order in the first" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "An environment-only bootstrap variable (with its" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "Syslog accepts hostnames as well as" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "{ ... } }` (outside `environment" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/environment.md` | Design decisions | `internal/component/config` | "{ log { syslog { ..." | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "Each Docker interop suite and scenario" | agrees | New `ni-bgp-frr` scenario declares only the kernel capabilities it needs (VRF, TCP-MD5, BFD) |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "End the historical 4.2 api-flow comparison" | agrees | Unchanged by BGP-in-VRF; historical ExaBGP and VPN helper test rulings are untouched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "Repair the scoped VPN helper startup" | agrees | Unchanged by BGP-in-VRF; historical ExaBGP and VPN helper test rulings are untouched |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start interfaces first, then configured SSH" | agrees | Preserved for multi-VRF single-process `bgp`: interfaces, then SSH, then Phase 5b routing buckets ordered by per-VRF `rib distance` (`ebgp` vs `ibgp`) with 1 s stagger between distinct distance steps and 0 s within a bucket (AC-25) |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start eligible routing protocols in ascending" | agrees | Preserved for multi-VRF single-process `bgp`: interfaces, then SSH, then Phase 5b routing buckets ordered by per-VRF `rib distance` (`ebgp` vs `ibgp`) with 1 s stagger between distinct distance steps and 0 s within a bucket (AC-25) |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Start configured SSH without waiting for" | agrees | SSH startup independence from VPP firewall is unchanged |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Stagger eligible routing protocol starts by" | agrees | Preserved for multi-VRF single-process `bgp`: interfaces, then SSH, then Phase 5b routing buckets ordered by per-VRF `rib distance` (`ebgp` vs `ibgp`) with 1 s stagger between distinct distance steps and 0 s within a bucket (AC-25) |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "The three ordering decisions of 2026-12-13" | agrees | Preserved for multi-VRF single-process `bgp`: interfaces, then SSH, then Phase 5b routing buckets ordered by per-VRF `rib distance` (`ebgp` vs `ibgp`) with 1 s stagger between distinct distance steps and 0 s within a bucket (AC-25) |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/config` | "Order BGP in the routing configuration" | agrees | Preserved for multi-VRF single-process `bgp`: interfaces, then SSH, then Phase 5b routing buckets ordered by per-VRF `rib distance` (`ebgp` vs `ibgp`) with 1 s stagger between distinct distance steps and 0 s within a bucket (AC-25) |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Configuration restore uses the active saved" | agrees | Backup/restore filter-record rules are unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "During a live configuration restore, stage" | agrees | Backup/restore filter-record rules are unchanged |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/config` | "Keep the BGP graceful-restart marker beside" | agrees | `ZGR2` remains a single 4096-byte private host-local file beside `database.lock`, outside restorable backups, storing per-table restart times |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "The token-position rule for operational commands" | agrees | Token-position rule is preserved under `<verb> network instance <name> bgp ...` |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "The BGP Egress Peer Engineering and" | agrees | `bgp epe` and `bgp ls-export` remain default-instance-only and are refused by name inside named instances (AC-20) |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib` | "A reload that changes the certificate" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Thomas chose “Allow first provisioning and" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "No default: refuse to start Looking" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Login form + session cookie (matching" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Gate the JSON API under the" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "Enforce each authenticated user's RBAC profile" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "A browser that presents no credential" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The shared-secret authentication mode, and the" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The looking glass is a public" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib` | "The RFC 8522 API follows the" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Ze itself never reads or uses" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Ze CLI commands obtain their DNS" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/resolve.md` | Design decisions | `internal/component/bgp/plugins/cmd` | "Local CLI DNS configuration lives in" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/gtsm` | "Static policy groups hold values without" | agrees | Unchanged by BGP-in-VRF; GTSM and CoPP use their own tables (`ze_gtsm`, `ze_copp`) and do not alter policy dynamic sets |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/gtsm` | "All firewall tables referencing a dynamic" | agrees | Unchanged by BGP-in-VRF; GTSM and CoPP use their own tables (`ze_gtsm`, `ze_copp`) and do not alter policy dynamic sets |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/gtsm` | "Refresh the shared expiry of a" | agrees | Unchanged by BGP-in-VRF; GTSM and CoPP use their own tables (`ze_gtsm`, `ze_copp`) and do not alter policy dynamic sets |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/gtsm` | "The 2026-12-13 cross-table row above is" | agrees | Unchanged by BGP-in-VRF; GTSM and CoPP use their own tables (`ze_gtsm`, `ze_copp`) and do not alter policy dynamic sets |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/component/gtsm` | "Preserve learned `dynamic` group entries and" | agrees | Unchanged by BGP-in-VRF; GTSM and CoPP use their own tables (`ze_gtsm`, `ze_copp`) and do not alter policy dynamic sets |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/config` | "The IPsec engine (the `ike` plugin)" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/component/config` | "key that declares a value check" | agrees | Keyed limit completion from registries stays unchanged after `<verb> network instance <name>` |
| `docs/architecture/appliance/self-update.md` | Design decisions | `internal/component/config` | "The automatic update is for Linux" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "`ze_exabgp` is a dependent gate of" | agrees | All BGP VRF augments and plugin gates stay default-on and compile-out-able under `ze_bgp` and existing feature tags |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | `internal/component/config` | "Every shipped optional feature is default-on" | agrees | All BGP VRF augments and plugin gates stay default-on and compile-out-able under `ze_bgp` and existing feature tags |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The looking glass may serve plain" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "The web and looking glass use" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "A certificate that cannot be presented" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/pki/tls-listeners.md` | Design decisions | `internal/component/config` | "In `open` mode the RFC 8522" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/fleet-alarms.md` | Design decisions | `internal/component/config` | "For a declared device that has" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/mcp/overview.md` | Design decisions | `internal/component/config` | "MCP gives no access to a" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Replace `firewall domain-group` with an address" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/component/config` | "Move the bounded change log for" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `internal/component/config` | "An enabled image server names the" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "A Ze release is named YY.WW.DR:" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/config/system-update.md` | Design decisions | `internal/component/config` | "R in YY.WW.DR is the build's" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered device" | agrees | Unchanged by BGP-in-VRF; `ze init` and declarative interface mutation rules stay intact |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only an" | agrees | Unchanged by BGP-in-VRF; `ze init` and declarative interface mutation rules stay intact |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`), MTU, MAC" | agrees | Unchanged by BGP-in-VRF; `ze init` and declarative interface mutation rules stay intact |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged." | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "manage and restart an external VPP:" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "when the VPP process is alive," | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "could have crashed or stopped forwarding," | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "soon as a loss is declared," | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "has exactly two forms. (1) Inside" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted." | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "systemd configuration: Ze cannot be sure" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Two limits. The alive test and" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "to the configured systemd unit is" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "build is always installed with Ze:" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP," | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's VPP," | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "means this: nFPM stays the tool" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "VPP is post-release. The first release" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts VPP only in a" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Who starts VPP and which VPP" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "On a Linux server the `ze`" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Without Ze's own VPP, Ze refuses" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A DEB, an RPM and every" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze does not work with a" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The time between two tries to" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal for repeated crashes," | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "An install of Ze that is" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The launcher runs the latest installed" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The systemd unit that ze install" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Old versions are kept: installing a" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "The version commands take the spelling" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "There is no install.sh. The Linux" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "Ze does not require root to" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "A first-release version directory holds ze" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | `pkg/plugin/sdk` | "On vendor Linux kernels, the generated" | agrees | Unchanged by BGP-in-VRF; outside this spec's scope |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### How the pieces plug together (Option B2)

```text
 network { instance red { table 1001; interface [ eth1 ]; bgp {..} redistribute {..} } }
 network { instance blue { table 1002; interface [ eth2 ]; bgp {..} } }
        |
        | ConfigSection per instance: (root, network-instance, table-id, members)
        v
 +================ SINGLE bgp PROCESS (multi-VRF Reactor) =====================+
 | instances: map[instance]*instanceBGPConfig (router-id, local-as, timers...) |
 | peers:     map[(instance, addr)]*Peer                                       |
 | listeners: map[(instance, addr:port)]*vrffollow.Listener (SO_BINDTODEVICE)  |
 | shared:    1 addr watch, 1 neigh watch, 1 RecentUpdateCache,                |
 |            1 fwdOverflowMux, 1 metricsUpdateLoop (label network_instance)   |
 +========+=====================+======================+=======================+
          | VRF-tagged events & | DirectBridge / RPC   | per-instance
          | DirectBridge (4e-1) | (network-instance)   | requests
          v                     v                      v
 +--- SINGLE bgp-rib ---+  +-- SINGLE bgp-rpki --+  +-- SINGLE bgp-filter-irr -+
 | map[inst]*RIBManager |  | 1 ROACache +        |  | 1 datasets cache +       |
 | 1 attrpool +         |  | 1 aSPACache +       |  | 1 storeReader +          |
 | 1 runCompaction      |  | 1 RTR session group |  | 1 statestore interest key|
 | -> locrib.Table(tid) |  | map[inst]trackers & |  | map[inst]config/window/  |
 | -> routeinstall(tid) |  |   policy actions    |  |   members/readmit/waits  |
 +----------+-----------+  +---------------------+  +--------------------------+
            |  +--- SINGLE-PROCESS VRF-SCOPED PLUGINS -------------------------+
            |  | bgp-adj-rib-in, bgp-rs, bgp-rr, bgp-gr, bgp-role,             |
            |  | bgp-filter-community: map[inst]*state (uint64 owner keys)     |
            |  | bgp-hostname, bgp-softver, bgp-llnh, bgp-route-refresh:       |
            |  |   per-instance CapabilityDecl extraction                      |
            |  +---------------------------------------------------------------+
            v
 +--- SHARED ROUTER SERVICES --------------------------------------------------+
 | sysrib / FIB: kernel tables 254, 1001, 1002 (existing)                      |
 | redistribute: 1 process, per-table BGP consumers, 1 admission lookup        |
 | GTSM: 1 publisher with per-instance slices -> ze_gtsm + per-table host rts  |
 | CoPP: reads bgp + network/instance/*/bgp -> ze_copp (1 rate limiter)        |
 | BFD: per-peer requests carry network-instance -> VRF-bound BFD loops        |
 | Restart marker ZGR2: 1 record (2 bytes/table) prepared & consumed once      |
 +-----------------------------------------------------------------------------+
```

### Entry Point
- Top-level `bgp` and `network { instance <name> { bgp { ... } } }` blocks via startup, candidate commit, SIGHUP reload, or API.
- Inbound TCP packets delivered by Linux to VRF-device-bound `vrffollow.Listener` sockets (`SO_BINDTODEVICE`).
- Operator commands in `<verb> network instance <name> ...` form on CLI, SSH, REST, gRPC, Web, or MCP.

### Transformation Path
1. `ConfigNeed` on `network/instance/*/bgp` auto-loads the single `bgp` plugin and its single-process BGP plugin dependencies (`bgp-rib`, etc.).
2. `DeclaredRootEntries` delivers one `ConfigSection` per configured instance (carrying `NetworkInstance`, table ID, and member interfaces) to `bgp` and every VRF-aware BGP plugin.
3. Single-walk BGP validators check every instance's block using the operator's full path in refusals.
4. At `routing-activate` (per instance / distance group) or operation apply, the single `Reactor` opens `vrffollow.Listener` sockets bound to each VRF device and starts per-instance peers.
5. Received UPDATEs carry `NetworkInstance` across `EventDispatcher` / `DirectBridge` into each plugin's `state[instance]`; `bgp-rib` selects winners into `locrib.Table(tableID)` (or `routeinstall.NewForTable(tableID)` when forked), which `sysrib` and `fib-kernel` install in kernel table `tableID`.
6. Redistribution consumers keyed by `(tableID, "bgp")` emit `update-route` stamped with `network-instance` to the single `bgp` reactor, which routes them to that instance's peers only.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ single-process BGP plugins | VRF-tagged `ConfigSection`, `StructuredEvent`, `DirectBridge`, `update-route`, `route-metrics`, `inject-wire-route`, `routing-activate`, `config-operation-decompose` | No |
| Ze ↔ Linux kernel | `SO_BINDTODEVICE` TCP sockets, `vrffollow` netlink link events, shared address/neighbor watches, `ze_gtsm`, `ze_copp`, per-table `RTAX_HOPLIMIT` host routes | No |
| One daemon run ↔ next | Atomic `ZGR2` restart record beside `database.lock` | No |

### Changed-Wire Census

**Search evidence:** Repo-wide `rg` searches run across `internal/`, `pkg/`, `cmd/`, `test/`, and `docs/` (Go, YANG, `.ci`, and Markdown; no shell globs) for:
1. `route-metrics|RouteMetrics|inject-wire-route|InjectWireRoute|RegisterRouteInjector` (control: `pkg/plugin/sdk/sdk_engine.go`, `internal/component/plugin/server/dispatch_route_metrics.go`, `internal/component/bgp/plugins/rib/rib_inject.go`).
2. `listener-ready|ListenerReady|routing-activate|RoutingActivate|PrepareRestartMarker|ConsumeRestartMarker|ZGR1|ResourceRef` (control: `internal/component/plugin/server/routing_activate.go`, `internal/component/config/storage/restart_record.go`, `internal/component/config/transaction/depgraph.go`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `inject-wire-route` | writer | `pkg/plugin/sdk/sdk_engine.go` (`InjectWireRoute`); `internal/component/bgp/plugins/bmp/bmp.go` (L1229); `internal/component/bgp/plugins/rib/rib_inject.go` (`cmdInjectWireRoute` / `request bgp rib wire-inject`); `internal/component/plugin/server/dispatch_registry.go` (`opInjectWireRoute`); `internal/test/fixture/bus_send_op_cap_probe.go` (L128, L168); `test/plugin/bus-send-operation-capability.ci`, `test/plugin/show-rib-bmp-without-bmp-plugin.ci` | `rpc.InjectWireRouteInput` lacks `table-id`; BMP and probe fixtures omit it | Add mandatory `table-id` (254 or 1000..1999); BMP and existing default-table fixtures/commands write `254`; `request network instance <name> bgp rib wire-inject` passes that instance's table |
| `inject-wire-route` | reader | `pkg/plugin/rpc/bridge.go` (`RegisterRouteInjector`, `InjectWireRoute`); `internal/component/bgp/plugins/rib/rib_inject.go` (`handleInjectWireRoute`) | Single process-wide injector today | Route by `table-id` to `ribs[instanceForTable(tableID)]`; refuse absent, `0`, out-of-range, unauthorized (external VRF-bound plugin targeting another table), or unconfigured tables |
| `inject-wire-route` | writer outside repo | Third-party plugins documented in `docs/plugin-development/protocol.md` and `docs/architecture/api/process-protocol.md` | Protocol pages describe `inject-wire-route` without `table-id` | Update both docs; refusal names missing `table-id` and valid range (`254` or `1000..1999`) |
| `route-metrics` | writer | `pkg/plugin/sdk/sdk_engine.go` (`RouteMetrics`); `internal/component/bgp/plugins/rib/rib_remote.go`, `rib_next_hop.go`; 8 test fixtures under `internal/test/fixture/` (`blackhole_honor.go`, `sysrib_recursive_daemon_fixture.go`, `register_drain_protocol.go`, `bgp_best_route_redistribution.go`, `rfc8212_reload.go`, `terminal_cover_fixture.go`, `sysrib_bgp_metrics_daemon_fixture.go`, `rfc4271_prospective_readers.go`) | Queries main table implicitly via `rpc.RouteMetricsInput` | Add mandatory `table-id` matching the querying `RIBManager`'s table; update the 8 test fixtures to pass `254` (or their VRF table) |
| `route-metrics` | reader | `internal/component/plugin/server/dispatch_route_metrics.go` (`opRouteMetrics`) | Reads `locrib.Default()` only | Look up requested `table-id` in `locrib.Table(tableID)`; refuse absent, `0`, or out-of-range table |
| `ze-plugin-engine.yang` | writer / reader | `internal/core/ipc/yang/ze-plugin-engine.yang` and generated `compiled.go` | Defines `route-metrics` and `inject-wire-route` without `table-id` | Add mandatory `table-id` leaf (`254 \| 1000..1999`) and regenerate |
| `ResourceRef` & `ConfigOperation` | writer / reader | `internal/component/iface/instance_operation.go`, `internal/component/bgp/plugin/operation.go`, `internal/component/config/transaction/depgraph.go` (`resourceIdentity`), `internal/component/config/transaction/operation.go` (`DisturbedAddresses`), `pkg/plugin/rpc/` | `ResourceRef` lacks `NetworkInstance`; `instance_operation.go` leaves `op.Produces = nil` | Add `NetworkInstance` (`omitempty`, absent for default) to `ResourceRef`, populate `Produces` for named-instance addresses, instance-prefix op IDs, and compare `(instance, id)` in `depgraph.go` and `DisturbedAddresses` |
| `routing-activate` | writer / reader | `internal/component/plugin/server/routing_activate.go` (`ActivateRouting`), `internal/component/plugin/process/` (activation state), `pkg/plugin/rpc/types.go` (`RoutingActivateInput`), `pkg/plugin/sdk/` (`OnRoutingActivate`) | Carries empty `{}` today; `process.Process` tracks a single one-shot boolean | Add optional `network-instances` list (`omitempty`, absent = default/all so `{}` stays byte-identical on default/single-bucket routers); track activation per `(owner, distance)` bucket in `process.Process` so one `bgp` process activates eBGP VRFs at `rib distance ebgp` and iBGP VRFs at `rib distance ibgp` |
| `(bgp, listener-ready)` | writer / reader | `internal/component/bgp/reactor/reactor_iface.go`, `internal/component/bgp/plugin/operation.go`, `internal/component/config/transaction/gateway.go` | No instance field today | Add `network-instance` (`omitempty`, absent for default); operation settlement matches instance and address |
| Restart record (`ZGR2`) | writer / reader | `internal/component/config/storage/restart_record.go` (`encode`, `readRestartRecord`, `PrepareRestartMarker`, `ConsumeRestartMarker`), `internal/component/config/infra/bgp.go` (`ReserveGRMarker`, `PrepareGRMarker`), `internal/test/fixture/plugin_shell_extra_3.go` (L93), `internal/test/fixture/ldp_label_ownership_linux.go` (L1256), `test/plugin/gr-marker-restart.ci` | 4096-byte `ZGR1` holds one router-wide expiry; `infra/bgp.go` skips when top-level `bgp` is nil | Bump to `ZGR2`: restart timestamp + 2 bytes per routing table inside the same 4096 bytes; unknown version logs and cold-starts; walk all BGP blocks in `infra/bgp.go`; update marker fixtures and `gr-marker-restart.ci` |

### Integration Points
- `internal/component/bgp/plugin/register.go` (`runBGPEngine`) - Configures and updates the single multi-VRF `Reactor` across all `bgp` and `network/instance/*/bgp` sections.
- `internal/core/vrffollow` - Notifies the single `Reactor` when any VRF device is created/recreated/deleted so listeners and dialers follow automatically.
- `internal/core/network` & `internal/core/vrfnet` & `internal/core/networkinstance` - Provide per-instance address lists, DAD status, owed addresses, and VRF link membership.
- `internal/core/rib/locrib` & `internal/core/rib/routeinstall` - Provide per-table Loc-RIBs and forked install sinks to `bgp-rib`.
- `internal/component/config/transaction` & `internal/component/plugin/server` - Coordinate per-instance operations, coverage guard, and per-VRF `rib distance` ordering.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | Pending design/implementation verification |
| No unintended coupling (components stay isolated) | No | Pending design/implementation verification |
| No duplicated functionality (extends existing, does not recreate) | No | Pending design/implementation verification |
| Zero-copy preserved where applicable (refs, not copies) | No | Pending design/implementation verification |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | Pending design/implementation verification |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | Pending design/implementation verification |

## Architecture and Design (Option B2)

### 1. Single multi-VRF `Reactor` (`internal/component/bgp/reactor`)

One `bgp` plugin process runs one `Reactor` serving `default` and every configured named network instance:
- **Per-instance configuration (`instanceBGPConfig`):** `instances map[string]*instanceBGPConfig` holds `router-id`, `local-as`, timers, `UpdateDelay`, `DrainOnShutdownSec`, `SharedRouterID`, `dynamicGroups`, `routerIDs` (RFC 6286 claims scoped per instance), `tableID`, `vrfDevice`, `memberIfaces`, `restartUntil`, and `forwardingPreserved`. Removing an instance's `bgp` block tears down only that instance's peers, listeners, dynamic groups, GTSM slice, and local origin AS while leaving all other instances established.
- **Composite peer and listener keys:** `peers`, `replacements`, `passwordChanges`, `createdPeers`, `createdPeerMeta`, and `bindFailures` are keyed by `(network-instance, addr)` / `(network-instance, addr:port)` (using canonical `""` for `default`). Two instances with the same neighbor IP (`192.0.2.2`) or same local IP (`192.0.2.1:179`) have disjoint keys and zero shared FSM or session state.
- **Device-bound listeners and dialers (`vrffollow`):** Every named-instance listener is wrapped in `vrffollow.Listener` bound with `SO_BINDTODEVICE` to the VRF device; its opener re-applies TCP-MD5 keys and GTSM hop limits whenever the kernel recreates the VRF device. Outbound dialers set `RealDialer.Device` to the VRF name. Link-local peers (`fe80::1%eth1`) bind the socket to the VRF device while retaining the port's scope index on the address. When a VRF device is absent, only that instance's listeners/dialers wait, `show doctor` names the device and fix, `request restart` still works, and recreation brings sessions up without a commit.
- **Capture file naming:** Capture files remain `bgp-<peer-address>.jsonl` in `default` and become `bgp-<instance>-<peer-address>.jsonl` in named instances.
- **Shared watches and shared hot-path infrastructure:** One kernel address watch and one IPv6 neighbor watch run in the single `Reactor`, reading link/address/neighbor state once per kernel notification and fanning out per-instance link scopes without N-reactor contention on `refreshPeerLinkScopesMu`. One `RecentUpdateCache`, one `fwdOverflowMux` (buffer budget summed across all active peers), one `fwdPool`, and one `metricsUpdateLoop` (emitting `network_instance` label on every series) serve all instances.

### 2. Single-process VRF-scoped BGP plugins

Every VRF-capable built-in BGP plugin declares `network/instance/*/bgp` alongside `bgp` in its config roots/reads and runs as one process across all VRFs:

| Plugin | Shared across VRFs (1 per process) | Keyed by `instance` (`map[string]*...`) | Notes |
|--------|------------------------------------|-----------------------------------------|-------|
| `bgp-rib` | `attrpool` shards, single `runCompaction` scheduler, single `sdk.Plugin` IPC connection | `ribs map[string]*RIBManager` (each bound to `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)`), per-instance `selectedDispatch`, `bestPrevStore`, `peerMetadata`, `sourceLeases`, `originIntake` | Preserves `uint64` peer owner keys; directly enables Phase 8b RFC 4364 L3VPN & EVPN Route-Target import/export between `default` and VRF tables in memory |
| `bgp-adj-rib-in` | Process, IPC connection | `instances map[string]*adjRIBState` (stores, pending validation, source-policy ledgers, denial bounds) | Preserves `uint64` owner keys and physical connection IDs; clean per-instance add/remove/rollback on `ConfigSection` |
| `bgp-rs`, `bgp-rr` | Process, IPC connection, worker pools | `instances map[string]*rsState` / `*rrState` (actors, inventories, withdrawal stores, source-policy ledgers) | Preserves `uint64` physical actor keys; per-instance `Claims` / `Dissemination` |
| `bgp-gr` | Process, IPC connection | `instances map[string]*grState` (per-peer GR/LLGR timers, retention verdicts, capability declarations) | Per-instance `CapabilityDecl` carrying `NetworkInstance` |
| `bgp-role` | Process, IPC connection | `instances map[string]*roleState` (per-peer OTC/role checks, capability declarations) | Per-instance `CapabilityDecl` carrying `NetworkInstance` |
| `bgp-filter-community` | Process, IPC connection | `instances map[string]*communityState` (per-peer community/blackhole/scrub rules) | Filter requests carry `NetworkInstance` from 4e-1 |
| `bgp-filter-path-asn`, `bgp-filter-family` | Process, IPC connection, global `policy` definitions | `instances map[string]*peerRefs` (per-instance peer policy references read from `bgp` and `network/instance/*/bgp`) | Add `network/instance/*/bgp` to `ConfigReads` alongside `policy` and `bgp` |
| `bgp-rpki` | **ONE `ROACache`**, **ONE `aSPACache`**, **ONE RTR session group** (`sessions`, `groupStopCh`, `dataLease`), `pki` read root | `originTracker`, `aspaTracker`, `perPeerActions`, `delivered`, `retentionVerdicts`, per-VRF origin/ASPA policy actions | Prevents 2.5–15 GiB VRP duplication across 50–200 VRFs; ROA/ASPA change callbacks re-validate each instance's tracker independently |
| `bgp-rpki-decorator` | Process, IPC connection | `sdk.Union` correlation keyed by `(network-instance, peer, msg-id)` | Propagates `network-instance` on emitted `update-rpki` events so identical peer IPs across VRFs never cross-correlate |
| `bgp-filter-irr` | **ONE compiled `datasets` cache**, **ONE `storeReader`**, **ONE `statestore` key** (`meta/irr-interest/bgp-filter-irr`, union of all VRFs' AS-SET references) | `config`, `window`, `members`, `readmit`, `waits`, `snapshot` per instance | Eliminates N-way dataset recompilation and interest-key collisions |
| `bgp-aigp` | Process, IPC connection, global attribute JSON formatter | Stateless (session policy/forwarding live in `Reactor`, best-path in `bgp-rib`) | Marked VRF-capable so peers in named instances may enable AIGP |
| `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh` | Process, IPC connection | Stateless per-section extractors emitting `CapabilityDecl` tagged with each section's `NetworkInstance` | Zero per-VRF goroutines |

### 3. Phased opening and refusal gate

`4e-1` already factors `grouping bgp-instance-config` and adds the `/network/instance/*/bgp` YANG augment (plus its 14 purely per-VRF and 3 split sub-plugin augments). Until `4e-2`'s multi-VRF engine and plugins are wired in Phases 1–8, a single temporary runtime-admission gate refuses `network { instance <name> { bgp { ... } } }` at commit/validate. Phase 9 lifts that opening gate while keeping a temporary refusal table for the four remaining sub-features until each sub-feature's phase lands, deleted completely once the CoPP phase lands (AC-49):

| Refused when runtime gate opens | Reason until its phase lands | Removed when |
|---------------------------------|------------------------------|--------------|
| `redistribute` with `destination bgp` or `bgp` source in an instance | Per-table consumer and admission lookup not yet wired | Redistribution phase |
| `connection bfd` on a peer of an instance | BFD client request does not yet pass `network-instance` | BFD phase |
| `connection ttl max` on a peer of an instance | GTSM publisher and `ze_gtsm` VRF rules not yet wired | GTSM phase |
| `control-plane-protection` alongside an instance `bgp` block | CoPP would drop instance neighbors | CoPP phase |

### 4. One walk over BGP blocks and what runs in an instance

One shared helper in `internal/component/config` (generalizing `redistributeBlocks`) yields every BGP block — top-level first, then named instances sorted by name — with `(instance, tableID, memberIfaces, tree, operatorPath)`. Every BGP config verifier, BGP/plugin doctor check, `kernelcap/predicate.go`, `doctor/checks_listener.go`, `gtsm/doctor.go`, `copp`, and `config/infra` uses this walk so peer-uniqueness and overlap checks run per block and error messages print the exact operator path.

Feature admission inside a named instance follows parent choice C-1 (a) using registration metadata (no central allowlist/denylist):
- **Accepted:** `ipv4/unicast`, `ipv6/unicast`, static & dynamic peers, groups, TCP-MD5, `ttl`, timers, multipath, ADD-PATH, aggregates, unicast `update` blocks, filters, global `policy` references, communities, role, RPKI peer policy, IRR, route server peer policy, route reflection, AIGP, link-local next hop, hostname, software version, `pre-policy-rib` (`bgp-adj-rib-in`), graceful restart, and route refresh.
- **Refused by name:** Every family whose registration lacks the instance-capable mark (`l2vpn/evpn`, `ipv4/vpn`, `ipv4/flow`, `ipv4/mpls-label`, `ipv4/mvpn`, `ipv4/mup`, `ipv4/sr-policy`, `l2vpn/vpls`, etc.), router-global top-level-only blocks kept outside `/network/instance/*/bgp` by `4e-1` (`bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`, `as-notation`, `drain-on-shutdown`, RPKI RTR servers, `route-server` worker queue size), and any plugin (built-in or external) that is neither VRF-aware nor bound to that VRF via `bus { endpoint <name> { network-instance <vrf>; } }`.
- **Default-only key parser diagnostic:** Because `4e-1` puts only per-VRF groupings under `/network/instance/*/bgp` and keeps router-global modules and leaves (`bmp`, `ls-export`, `epe`, `healthcheck`, `as-notation`, `drain-on-shutdown`, RPKI RTR servers) at top-level `/bgp` only, when the parser sees an unknown key under `network instance <name> bgp`, it checks whether the same path without `network instance <name>` exists in the schema; if so, it emits the "runs in the default instance only" refusal with the `delete` fix rather than a misleading "unknown field" error.
- **`as-notation` and `drain-on-shutdown`:** Per `4e-1` Choice C-1, both stay router-global under top-level `bgp` only; writing `as-notation` inside `network { instance <name> { bgp { ... } } }` is refused by the default-only key diagnostic with exact `delete` fix, while top-level `bgp as-notation` formats AS numbers across all VRFs (AC-46).

### 5. `route-metrics` and `inject-wire-route` with mandatory `table-id`

Both RPCs gain a mandatory `table-id` leaf (valid values: `254` or `1000..1999`). Absent `table-id`, `0`, out-of-range values, and tables without BGP each produce a distinct operator error naming the field and fix.
- The single VRF-aware `bgp-rib` process (internal or forked) supplies the querying `RIBManager`'s `table-id` on `route-metrics` and dispatches `inject-wire-route` to `ribs[instanceForTable(tableID)]`.
- An external plugin bound to a specific VRF via `bus endpoint { network-instance <vrf>; }` may only name that VRF's table; naming another table is refused naming both the instance and both tables (AC-51).
- Shared/default-only plugins (`bmp`) name `254` (or any BGP table for shared injectors).

### 6. Addresses, disturbed-address decomposition, coverage guard, and per-VRF `rib distance`

- **Per-instance address readers:** `network.InterfacePrefixes`, `InterfaceAddrs`, `AddressInDetection`, and `AddressOwed` accept `instance` (existing callers pass default). The single `Reactor` uses them per instance for the shared address/neighbor watch, RFC 2545 common-subnet evaluation, DAD/owed-address listener waits, and dormant-peer bind probes (`SO_BINDTODEVICE` on the VRF device).
- **Local-address removal check:** `verifyLocalAddressKept` walks every BGP block and compares against `networkinstance.AddressesOf(instance)` before and after. Moving an address from `red` to `blue` (or to `default`) counts as removal from `red` and is refused while a peer in `red` names it.
- **`config-operation-decompose` and `disturbed-addresses`:**
  - `ResourceRef` carries `NetworkInstance` (omitted for default). Interface address operations inside named instances declare their address with `NetworkInstance`.
  - `bgp` decomposes each changed or disturbed instance into instance-prefixed operation IDs (`<instance>:<op>` or unchanged `<op>` for default), stamping `op.NetworkInstance` and matching disturbed addresses strictly within the same instance.
  - `(bgp, listener-ready)` carries `network-instance` so operation settlement wakes only the matching instance's wait.
  - **Coverage guard fix (`checkOperationRootCoverage`):** Because one `bgp` process owns both `bgp` and `network/instance/*/bgp`, a mixed-instance commit (e.g., editing a peer in `red` while removing `blue`'s whole `bgp` block or editing `default` alongside `red`) must emit covering operations for every changed `(root, network-instance)` section owned by `bgp` — including an instance-level `reconcile-peers` / add / remove operation for any changed instance section not already covered by peer operations — so `checkOperationRootCoverage` never rejects valid mixed-instance commits and never silently drops an unapplied instance diff.
- **Per-VRF eBGP/iBGP `rib distance` ordering (`solver.go`, `executor.go` & `routing-activate`):**
  - `solver.go` and `executor.go` key Phase 5b routing groups by `(owner, distance)` bucket instead of `owner` alone, resolving each configured instance's `rib distance` (`ebgp` vs `ibgp`) independently. All VRFs in the same `(owner, distance)` bucket execute in one step with zero intra-bucket stagger; distinct distance steps stagger by 1 second as today.
  - `routing-activate` (`rpc.RoutingActivateInput`) gains an optional `network-instances` list (`omitempty`, absent = default/all so `{}` stays byte-identical on default and single-bucket routers), and `process.Process` tracks activation per bucket rather than as a single one-shot boolean. Boot and auto-load can therefore activate eBGP VRFs at `rib distance ebgp` and iBGP VRFs at `rib distance ibgp` inside the single `bgp` process without paying N-second stagger across N VRFs of the same class.

### 7. Redistribution, BFD, GTSM, CoPP, and Restart Marker `ZGR2`

- **Redistribution:** `redistribute` registers one `OnOriginAdmissionLookup` on its single connection and hands each per-table BGP consumer a scoped updater stamping `network-instance` on `update-route` and drawing admission IDs from one shared monotonic counter. Peer state events carry `network-instance`, mapping directly to `replayCoordinator`'s `(table, peer)` key. The single `Reactor` publishes and clears `PublishLocalOriginAS(tableID, localAS)` per instance and triggers table replay on change. Refused-import fixes name the destination when every import of that destination is refused, and `import connected` declares list-key `ConfigNeed` entries pulling `connected`.
- **BFD:** The reactor passes the peer's `network-instance` on every BFD client request; profiles stay global. `TestMultiHopClientsInAVRFShareOneSession` is wired to the real reactor BFD request builder with a refreshed RFC5882-4.4-1 record.
- **GTSM and Phase 2 link-local experiment:** One GTSM publisher holds a per-instance map of peer/range slices inside the single `Reactor`; updating or removing one VRF touches only that VRF's slice. `ze_gtsm` orders: (1) named-instance rules (`MatchProtocol("tcp")` first, then `iifname <vrf>`), (2) one accept for other packets arriving on any VRF device, (3) unchanged default-instance rules. `RTAX_HOPLIMIT` host routes and startup sweeps run in each instance's routing table; rule names include `<instance>` for named instances. Phase 2 runs a dedicated Linux kernel namespace experiment (positive control + 3 candidates: input original-port match, prerouting drop, prerouting mark + input match) to settle whether Linux can distinguish two `fe80::1` link-local peers on two ports of one VRF; if a candidate passes, GTSM uses the first passing one (preferring mark-free prerouting over marks), otherwise GTSM on link-local peers in a named instance is refused by name.
- **CoPP:** `copp` adds `network/instance/*/bgp` to `ConfigReads` and emits: established → trusted sources → per-instance BGP neighbors matching `iifname <vrf>` → drop other VRF packets to protected ports → default-instance neighbors → final drop, sharing one rate limiter.
- **Restart marker `ZGR2`:** Same 4096-byte atomic file beside `database.lock`, bumped from `ZGR1` to `ZGR2` with restart timestamp plus 2 bytes per routing table (max GR restart time 0..4095 s). `request restart` collects the max restart time per active instance from the single `Reactor` and writes once; startup consumes once and hands each instance its deadline. Each instance's RFC 4724 Forwarding State bit requires both an unexpired deadline and `iface` confirming that the instance's VRF device already existed with its table rather than being newly created.

### 8. CLI, Metrics, Reports, and 50-VRF Scale Target

- **CLI:** Every BGP command (`show`, `clear`, `request`, `monitor` streaming, `update`, `create`, `delete`) declares `Instance: true` and passes `instance` to the single `bgp` / `bgp-rib` / `bgp-rpki` / `bgp-adj-rib-in` / `bgp-filter-irr` / `bgp-rs` / `bgp-rr` / `bgp-gr` handler. Printed fix commands and doctor diagnostics include `network instance <name>` whenever the subject belongs to a named instance.
- **Metrics & Reports:** Every BGP, RIB, RPKI, and BGP filter Prometheus metric carries label `network_instance` (`"default"` for the default instance). Report-bus warnings/errors scope by `network-instance` (via 4e-1) so one VRF's recovery clears only its own findings.
- **50-VRF Scale Verification:** A dedicated scale test runs 50 configured BGP VRFs (with RPKI VRP cache populated) and asserts flat Option B2 resource usage: constant built-in BGP plugin process count (no linear scaling with VRF count), bounded goroutine growth, and a single shared `ROACache` allocation (zero per-VRF VRP duplication).

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `4e-1` delivers `ConfigSection.NetworkInstance`, all 22 BGP RPC/callback carriers, VRF-tagged `DirectBridge`/`StructuredEvent`/`DeliveryGraph`/`CapabilityInjector`/`FilterInsertions`/`Claims`/`report`, BGP YANG groupings, and `bus endpoint` VRF pinning | `spec-vrf-4e-1-bgp-vrf-foundation` (closed in `c5ae557255`, 2026-12-26), `plan/records/ruling-vrf-single-process-protocols.md` | 4e-2 cannot compile or wire VRF dispatch | 4e-1 landed (`c5ae557255`) with all 22 BGP RPC/callback carriers, `DirectBridge`, `DeliveryGraph`, `CapabilityInjector`, `FilterInsertions`, `Claims`, `report`, BGP YANG groupings, and `bus endpoint` VRF pinning | confirmed |
| A-2 | Linux kernel keeps TCP-MD5 keys scoped per VRF-device-bound listener so two VRFs can use different MD5 keys for the same peer IP | `docs/architecture/behavior/peer-lifecycle.md` and `docs/architecture/iface/management.md` | Commits must refuse differing MD5 keys for the same remote IP across VRFs | Phase 5 real-kernel MD5 test + `ni-bgp-frr` | confirmed |
| A-3 | Linux nftables can distinguish two `fe80::1` link-local peers on two enslaved ports of one VRF via one of the 3 Phase 2 candidates | `docs/architecture/gtsm.md` notes input hook sees `iifname <vrf>` | Refuse `connection ttl max` on link-local peers in named instances by name | Phase 2 kernel namespace experiment (`CAND2_PREROUTING_FILTER_DROP`, `TestGTSMLinkLocalPeersOfInstance`) | confirmed |
| A-4 | Kernel routes in VRF tables `1000..1999` survive a Ze restart when the VRF device persists | Linux VRF table semantics | Per-instance Forwarding State bit stays 0 | `TestForwardingStatePerInstance`, `ni-basic.ci`, `ni-bgp-frr` | confirmed |
| A-5 | `import connected` without top-level `bgp` or `connected` block currently loads nothing | Read `internal/plugins/connected/register.go` and `internal/component/bgp/plugins/rib/register_connected_linux.go` | Skip adding the need and keep test as proof | `TestImportConnectedLoadsConnected` (red before fix, green after list-key `ConfigNeed`) | confirmed |
| A-6 | Sharing one `ROACache`/`aSPACache` and one RTR session group across VRFs satisfies RFC 6811/8210 under Option B2 (cache servers connect via default instance or 4c `network-instance` leaf) | `plan/records/ruling-vrf-single-process-protocols.md`, `internal/component/bgp/plugins/rpki/rpki.go` | Per-VRF isolated RTR feeds would be a separate follow-on spec if an operator ever needs distinct trust anchors per VRF | `TestRPKISharesCacheAcrossVRFs`, `TestBGP50VRFScaleFootprint` | confirmed |
| A-7 | Existing `redistribute` replay path can re-evaluate routes for one table when `PublishLocalOriginAS(tableID, asn)` changes | `docs/guide/redistribution.md` | Add explicit per-table replay trigger | `TestLocalOriginASPerTable` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A validator or doctor check reads only top-level `bgp`, silently accepting invalid config in `red` | Missing refusal in `TestBGPChecksRunForInstanceBlocks` | Phase 6 inventories every `bgp` config reader in the repo and routes every check through the single walk |
| R-2 | Cross-VRF state leak in single-process `Reactor`, `bgp-rib`, `bgp-rpki`, `bgp-filter-irr`, or `bgp-rs`/`bgp-rr` when two VRFs share identical neighbor IP, local IP, and prefix | Same-IP/same-prefix test fails or withdraws wrong VRF's route | Every unit, `.ci`, and interop test deliberately uses identical neighbor IPs (`192.0.2.2`), local IPs (`192.0.2.1`), and prefixes (`10.0.0.0/8`) across two VRFs |
| R-3 | Mixed-instance config commits fail `checkOperationRootCoverage` or leave an instance unapplied | Coverage guard error on commits touching `default` + `red` or `red` + `blue` | Decompose every changed `(root, network-instance)` owned by `bgp` with instance-prefixed op IDs and test mixed-instance commits explicitly |
| R-4 | Single-process `bgp-rib` / `bgp-rpki` / `Reactor` lock contention or goroutine leak at 50 VRFs | Scale test shows linear process/goroutine/memory growth or lock stall | Shared `attrpool`, shared `runCompaction`, shared netlink watches, shared `ROACache`, and dedicated 50-VRF scale verification test |
| R-5 | GTSM or CoPP nftables rule changes alter behavior on a router with no VRFs | Diff in `TestDefaultInstanceKeepsItsBytes` | Preserve exact default-instance rule order, names, and bytes; verify before/after snapshot |
| R-6 | Third-party external plugin sends `inject-wire-route` or `route-metrics` without `table-id` | Refusal on external plugin test | Clear operator error naming `table-id` and update `docs/plugin-development/protocol.md` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | Cross-VRF route or session leakage, dropped default-instance BGP sessions on reload, broken GTSM/CoPP rules, or rejected external `inject-wire-route`/`route-metrics` calls |
| How is it reverted? | Phased commits on `main`; until Phase 9 lifts the runtime VRF BGP gate (on top of `4e-1`'s YANG augments), no operator can activate `bgp` in a VRF, and the default-instance byte-parity test guards non-VRF routers at every phase |
| Who else touches this path? | `spec-vrf-4e-1-bgp-vrf-foundation` (closed in `c5ae557255`), `spec-bgp-local-address-lifecycle` (closed in `350d5f85e5`, `local_address_removed.go`), `spec-vrf-4d-bfd.md` (BFD client), and future `spec-vrf-8b-l3vpn-pe.md` (which builds directly on `bgp-rib`'s multi-VRF `map[instance]*RIBManager`) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red/blue { bgp { ... } } }` in config | → | `ConfigNeed`, single multi-VRF `Reactor`, single `bgp-rib` per-table `RIBManager`, VRF sockets | `test/plugin/ni-basic.ci` |
| External/forked plugin sending `inject-wire-route` and `route-metrics` | → | Mandatory `table-id`, per-table `RIBManager` lookup & authorization | `test/plugin/ni-bgp-route-tables.ci` |
| Commit moving or deleting an address of `red` | → | `ResourceRef.NetworkInstance`, disturbed-address decomposition, `verifyLocalAddressKept` | `test/reload/ni-address-move.ci` |
| `ip address del` on `red`'s interface with no commit | → | Shared address watch per-instance fan-out, VRF-bound dormant peer | `test/plugin/ni-address-lost.ci` |
| Start while IPv6 DAD runs on an address in `red` | → | Per-instance `AddressInDetection` listener wait | `test/plugin/ni-address-detection.ci` |
| `connection bfd` on a peer of `red` | → | Reactor BFD client passing `network-instance` | `test/plugin/ni-bfd-clients.ci` |
| 50 VRFs configured with BGP + RPKI | → | Option B2 single-process `Reactor` + `bgp-rib` + `bgp-rpki` shared `ROACache` | `TestBGP50VRFScaleFootprint` |
| Two-VRF peering against FRR with overlapping IPs, MD5, BFD, GR | → | Full VRF BGP stack end-to-end | `test/interop/scenarios/ni-bgp-frr` |

## Acceptance Criteria

AC-1 through AC-40 preserve the parent's numbered criteria (adapted to Option B2's single-process model where parent assumed copies). AC-41 through AC-54 cover 4e-2 specifics and Option B2 guarantees.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Two VRFs `red` (table 1001) and `blue` (table 1002) with identical neighbor IP, local IP, and announced prefix alongside `static` | Both sessions establish inside the single `Reactor` and install routes strictly into tables 1001 and 1002 via the single `bgp-rib` process. Proof: `ni-basic.ci` | Shared router components (`sysrib`, `fib-kernel`, `iface`) serve both |
| AC-2 | `request`/`clear`/`show` in `network instance red` form while default instance is established | Only `red`'s session tears down/clears and reconnects; default instance preserves uptime. Proof: `ni-basic.ci`, `ni-bgp-frr` | Bare commands act on the default instance |
| AC-5 | Internal and forked `bgp-rib` receiving `inject-wire-route` for tables 254, 1001, and an absent/invalid table | Each table's `RIBManager` stores only routes for its table; absent or invalid `table-id` is refused naming `table-id`. Proof: `ni-bgp-route-tables.ci` | None: a silent default would hide a buggy plugin |
| AC-6 | Next-hop IGP cost lookup (`route-metrics`) in `red` (1001) vs `default` (254) | Each `RIBManager` reads only its own table's Loc-RIB; changing table 1001 re-runs selection only in `red`. Proof: `ni-bgp-route-tables.ci` | None |
| AC-10 | Linux VRF device `red` deleted and recreated while BGP runs in `red` and `default` | Only `red`'s listeners/dialers wait via `vrffollow`, `show doctor` names `red` and fix, `default` is unaffected, and `red` reconnects automatically on recreation with no commit. Proof: `ni-basic.ci`, `TestClientSessionFollowsInstance` | Active TCP sessions on the deleted VRF device drop because Linux destroyed the device |
| AC-11 | `show system subsystem list` / process table with BGP configured in `red` and `blue` vs `static`-only VRFs | Built-in BGP plugins run as **one process each** serving all VRFs (no duplicate per-VRF processes); `static`-only VRFs load zero BGP plugins. Proof: `ni-basic.ci`, `TestBGP50VRFScaleFootprint` | `network-instance` and `interface` plugins run as required |
| AC-18 | BGP peer in `red` configured with `connection bfd` using a global BFD profile | BFD session runs in `red`'s VRF loop; BFD failure tears down only `red`'s BGP peer. Proof: `ni-bfd-clients.ci`, `ni-bgp-frr` | BFD profiles remain global |
| AC-19 | Live commit adding a new BGP peer in `red` while peers in `default`, `red`, and `blue` are established | New peer establishes while all existing peers keep their uptime and zero unrelated instances reset. Proof: `ni-basic.ci` | None |
| AC-20 | Config placing `bmp`, `l2vpn/evpn`, or a default-only plugin inside `red { bgp }` | Refused at validate/commit/reload naming the full operator path, feature, default-instance restriction, and `delete` fix. Proof: `ni-basic.ci`, `TestDefaultOnlyKeyNamedInInstance` | Identical configuration at top-level `bgp` remains accepted |
| AC-21 | `red { redistribute { destination bgp { import static; } } }` and `blue` with different local AS | Each instance announces only its own table's static routes, evaluated against that table's local origin AS. Proof: `ni-basic.ci`, `TestLocalOriginASPerTable` | Cross-VRF route leaking is Phase 6 |
| AC-22 | Fault, refusal, or doctor finding on a peer/listener in `red` | Default instance sessions stay up; every printed fix command uses the `network instance red` form. Proof: `ni-basic.ci`, `TestPrintedCommandNamesInstance` | Process-fatal daemon errors affect the daemon as a whole |
| AC-25 | BGP configured across 10+ VRFs with both eBGP-only VRFs (`rib distance ebgp`) and iBGP-only VRFs (`rib distance ibgp`) | All VRFs of the same distance class activate/apply in one step with zero inter-VRF stagger; distinct distance steps stagger by 1 s. Proof: `ni-basic.ci`, `TestPerVRFRoutingDistanceOrdering` | A VRF whose device is missing waits independently |
| AC-26 | GTSM configured on a peer in `red` and not on the same-IP peer in `blue` / `default` | Low-TTL SYN is dropped in `red` and accepted in `blue`/`default`; `RTAX_HOPLIMIT` host route exists only in table 1001. Proof: `ni-basic.ci`, `TestGTSMRulesJudgeOneInstance` | None |
| AC-27 | `request restart` with different GR restart times in `default` and `red`, plus intact vs recreated VRF device | `ZGR2` delivers each instance its own R-bit deadline; F-bit is set only for instances whose VRF device and table persisted. Proof: `ni-basic.ci`, `TestRestartMarkerServesEachSet`, `TestForwardingStatePerInstance` | None |
| AC-30 | Commit affecting `red` while VRF device `red` was deleted externally | Commit recreates `red` and establishes BGP, or refuses naming the missing device. Proof: `ni-basic.ci` | Default instance sessions stay up |
| AC-32 | Commit moving/deleting an address in `red`, or `ip address del` outside Ze in `red` | Commit deleting a bound local IP is refused naming `red` and peer; moving/re-binding stops and restarts only `red`'s peer; runtime address loss marks `red`'s peer dormant and restores it when address returns. Proof: `ni-address-move.ci`, `ni-address-lost.ci` | Wildcard/service listeners follow existing apply-ordering rules |
| AC-34 | Peers in `red` and `blue` using `bgp-role`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-rpki`, `bgp-filter-community`, `bgp-filter-irr`, `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh` | Each single-process plugin evaluates OPEN capabilities, filters, and route state strictly within the peer's instance with zero cross-VRF bleed. Proof: `ni-basic.ci`, `TestSingleProcessPluginsIsolateVRFs` | Default-only plugins remain in default instance only |
| AC-37 | CoPP enabled alongside BGP peers in `default` and `red` | `red`'s neighbor is accepted on `iifname red` and dropped+counted if spoofed on default; `default`'s neighbor is accepted on default and dropped on `red`. Proof: `ni-basic.ci`, `TestCoppJudgesOneInstance` | One shared CoPP rate limiter serves all instances |
| AC-38 | Report-bus warning/error raised for identical peer IP in `default` and `red` | Two distinct entries exist; resolving `red` clears only `red`'s entry. Proof: `ni-basic.ci` | None |
| AC-39 | `create`, `update`, `monitor`, and `delete` invoked with `network instance red` | Each acts strictly on `red` (and `update` writes under `network instance red bgp`). Proof: `ni-basic.ci` | Bare forms act on `default` |
| AC-40 | IPv6 DAD in progress or interface-owed address in `red` at startup/reload | `red`'s listener waits and binds once DAD clears without affecting other instances. Proof: `ni-address-detection.ci`, `TestReactorReadsAddressesOfItsInstance` | Owed-address path is Go-tested only because VPP refuses named instances |
| AC-41 | `default` and `red` both redistribute the same static prefix into BGP (including adding `red`'s rule via live commit) | Single `redistribute` admission lookup returns the exact table's record with unique admission IDs. Proof: `ni-basic.ci`, `TestAdmissionLookupServesEachConsumer` | None |
| AC-42 | RPKI filter evaluates a redistributed static route in `red`, then `red { bgp }` or its `local-as` is removed | Table 1001's published local origin AS clears (route evaluates unvalidated) while `default`'s table AS remains active. Proof: `TestLocalOriginASPerTable` | None |
| AC-43 | `red { redistribute { destination bgp { import kernel; } } }` (all imports refused) vs partial refusal | All-refused fix prints `delete ... destination bgp`; partial prints `delete ... import <src>`; applying the fix commits cleanly. Proof: `TestRefusedImportFixIsAccepted` | The refusal itself remains |
| AC-44 | `import connected` with no `connected` block and no top-level `bgp` (in `red { bgp }` and in top-level `ospf`) | `connected` auto-loads via list-key `ConfigNeed` and prefixes are redistributed. Proof: `ni-basic.ci`, `TestImportConnectedLoadsConnected` | A build without `connected` refuses the import |
| AC-45 | Peer `192.0.2.2` in both `default` and `red` with `capture` enabled in one directory | Writes separate `bgp-192.0.2.2.jsonl` and `bgp-red-192.0.2.2.jsonl` files. Proof: `TestCaptureFileNamesInstance` | Default filename unchanged |
| AC-46 | `as-notation asdot` written at top-level `bgp` vs written inside `network instance red bgp` (`4e-1` Choice C-1 keeps `as-notation` router-global under `/bgp` only) | Top-level `bgp as-notation` formats AS numbers across all VRFs; writing `as-notation` inside `red { bgp }` is refused by the default-only key diagnostic naming `network instance red bgp as-notation` and its `delete` fix. Proof: `TestASNotationRouterGlobalOnly` | Top-level `bgp as-notation` remains accepted |
| AC-47 | Router with no `network` block before vs after 4e-2 | nftables rules (`ze_gtsm`, `ze_copp`), host routes, CLI output, and error messages are byte-identical. Proof: `TestDefaultInstanceKeepsItsBytes` | Prometheus series carry `network_instance="default"` (parent P-5) |
| AC-48 | Two `fe80::1` link-local peers on two ports of `red`, one with GTSM | Follows Phase 2 verdict: either isolates per port on real kernel, or refuses with exact path and `delete` fix. Proof: `TestGTSMLinkLocalPeersOfInstance` | Non-link-local GTSM peers in `red` work in either case |
| AC-49 | Pending sub-features (`redistribute`, `bfd`, `ttl max`, `copp`) when block opens vs after each phase | Refused by name until its phase lands; temporary refusal table is completely deleted once all four phases land. Proof: `TestPendingPartsOfInstanceBGP` | Permanent C-1 (a) refusals remain |
| AC-50 | Router with BGP in `red` only (no top-level `bgp`) running `request restart`, `show doctor`, and graceful shutdown | All three succeed cleanly with `red`-scoped actions. Proof: `ni-basic.ci` | None |
| AC-51 | External plugin bound to `red` sends `inject-wire-route` for table 254 | Refused naming `red`, table 1001, and table 254; both RIBs unchanged. Proof: `ni-bgp-route-tables.ci` | VRF-aware built-in `bgp-rib` and shared plugins may target authorized tables |
| AC-52 | Test registers a new family without instance mark and a new plugin without VRF support, then configures both in `red` | Both refused by name automatically with zero changes to validator code. Proof: `TestPluginWithoutInstanceSupportRefused`, `TestFamilyWithoutInstanceMarkRefused` | Both remain valid in default instance |
| AC-53 | Mixed-instance commit editing peers in `default` and adding/removing `bgp` in `red` and `blue` | `bgp` decomposes every changed `(root, network-instance)` section; `checkOperationRootCoverage` accepts and applies all instances cleanly (and rolls back atomically on failure). Proof: `TestMixedInstanceBGPOperationCoverage` | None |
| AC-54 | 50 VRFs with BGP peers and populated RPKI VRP cache (`bgp-rpki`) + IRR datasets (`bgp-filter-irr`) | Built-in BGP plugin process count stays flat (constant, independent of VRF count), goroutines do not multiply by 50x plugin stacks, `bgp-rpki` holds exactly one `ROACache`/`aSPACache`, and `bgp-filter-irr` holds one compiled `datasets` cache and one `meta/irr-interest/bgp-filter-irr` key. Proof: `TestBGP50VRFScaleFootprint` | Per-peer session/FSM goroutines scale with total peer count as expected |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs BGP for two customers in `red` and `blue` with overlapping IPs and prefixes | YANG augment → single multi-VRF `Reactor` → single `bgp-rib` per-table `RIBManager` → `locrib.Table` → kernel tables 1001/1002 | `ni-basic.ci`, `ni-bgp-frr` |
| 2 | Redistributes `red`'s static and connected routes into `red`'s BGP with RPKI origin check | `redistribute` per-table consumer → `update-route` (`network-instance: red`) → single `Reactor` → `red` peers | `ni-basic.ci` |
| 3 | Protects VRF BGP sessions with GTSM, TCP-MD5, BFD, and CoPP | VRF-bound `vrffollow` sockets, GTSM publisher, BFD client instance, CoPP VRF chain | `ni-basic.ci`, `ni-bfd-clients.ci`, `ni-bgp-frr` |
| 4 | Attempts to delete or move an IP bound by a customer BGP peer in `red` | `verifyLocalAddressKept` refusal or disturbed-address stop/move/start in `red` only | `ni-address-move.ci`, `ni-address-lost.ci` |
| 5 | Gracefully restarts Ze with established VRFs | `ZGR2` per-table marker → single `Reactor` restores per-VRF R/F bits | `ni-basic.ci`, `ni-bgp-frr` |
| 6 | Scales a PE router to 50 BGP VRFs with RPKI and IRR filtering | Single process per BGP plugin, shared `ROACache` and IRR dataset cache, flat process footprint | `TestBGP50VRFScaleFootprint` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestNestedInstanceConfigDelivery`, `TestInstanceEngineAppliesAfterInterfaces` | Wiring: `network/instance/*/bgp` reaches single `bgp` + BGP plugins after interfaces | |
| `TestSingleReactorIsolatesOverlappingVRFs` | Composite `(instance, addr)` keys, `instanceBGPConfig`, independent teardown/reload | |
| `TestSingleProcessPluginsIsolateVRFs` | `bgp-rib`, `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`, `bgp-rpki`, `bgp-filter-irr`, `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh` isolate VRFs in one process | |
| `TestRPKISharesCacheAcrossVRFs`, `TestIRRSharesDatasetsAndInterestKeyAcrossVRFs` | Single `ROACache`/`aSPACache` and single compiled IRR dataset + `meta/irr-interest/bgp-filter-irr` | |
| `TestBGPChecksRunForInstanceBlocks`, `TestPluginWithoutInstanceSupportRefused`, `TestFamilyWithoutInstanceMarkRefused` | AC-20, AC-52 | |
| `TestDefaultOnlyKeyNamedInInstance` | Default-only key diagnostic vs genuine typo | |
| `TestBGPMetricsNameTheInstance`, `TestDefaultInstanceKeepsItsBytes` | Parent P-5, AC-47 | |
| `TestClientSessionFollowsInstance`, `TestCaptureFileNamesInstance` | AC-10, AC-45, VRF-bound MD5/GTSM sockets on real kernel | |
| `TestInjectWireRoutePerTable`, `TestRouteMetricsPerTable` | AC-5, AC-6, AC-51 | |
| `TestReactorReadsAddressesOfItsInstance` | Shared address/neighbor watch per-VRF views, DAD & owed addresses (AC-40) | |
| `TestDisturbedAddressStaysInItsInstance`, `TestMixedInstanceBGPOperationCoverage`, `TestPerVRFRoutingDistanceOrdering` | Disturbed-address isolation, coverage guard (AC-53), per-VRF `(owner, op.NetworkInstance)` distance + `routing-activate` (AC-25) | |
| `TestCommitThatTakesPeerAddressIsRefusedInItsInstance`, `TestPeerOfInstanceIsDormantWithoutItsAddress` | AC-32 | |
| `TestInstanceFormForEachVerb`, `TestPrintedCommandNamesInstance` | AC-2, AC-22, AC-39 | |
| `TestReplayTargetsPeerOfInstance`, `TestLocalOriginASPerTable`, `TestAdmissionLookupServesEachConsumer` | AC-21, AC-41, AC-42 | |
| `TestRefusedImportFixIsAccepted`, `TestImportConnectedLoadsConnected` | AC-43, AC-44 | |
| `TestASNotationRouterGlobalOnly`, `TestPendingPartsOfInstanceBGP` | AC-46, AC-49 | |
| `TestGTSMRulesJudgeOneInstance` (RFC5082-3-4), `TestGTSMLinkLocalPeersOfInstance` | AC-26, AC-48 on real kernel | |
| `TestCoppJudgesOneInstance` | AC-37 on real kernel | |
| `TestRestartMarkerServesEachSet` (RFC4724-4.1-4, RFC4724-4.2-6), `TestForwardingStatePerInstance` | AC-27 | |
| `TestBGP50VRFScaleFootprint` | AC-54: 50 VRFs, constant process count, bounded goroutines, single `ROACache` memory footprint | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `table-id` on `route-metrics` / `inject-wire-route` | 254, 1000..1999 | 254, 1000, 1999 | 0, 253, 999 | 255, 2000 |
| GR restart time per table in `ZGR2` | 0..4095 | 4095 | N/A (unsigned) | 4096 |
| VRF scale count | 1..50+ | 50 | N/A | N/A (validated for flat process/cache footprint) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-basic.ci` | `test/plugin/` | Two VRFs with overlapping IPs/prefixes + default instance, CLI verbs, GTSM, CoPP, redistribution, GR, single-process verification | |
| `ni-bgp-route-tables.ci` | `test/plugin/` | `inject-wire-route` and `route-metrics` per-table isolation and authorization refusals | |
| `ni-address-move.ci` | `test/reload/` | Commit moving or deleting an address bound by a VRF BGP peer | |
| `ni-address-lost.ci` | `test/plugin/` | Runtime address deletion and restoration on a VRF interface (dormant peer) | |
| `ni-address-detection.ci` | `test/plugin/` | Startup while IPv6 DAD runs in a named instance | |
| `ni-bfd-clients.ci` | `test/plugin/` | BFD liveness for a peer inside a VRF | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ni-bgp-frr` | `test/interop/scenarios/ni-bgp-frr` | FRR (two VRFs) | Overlapping peer IP across two VRFs on both routers, distinct TCP-MD5 keys per VRF, BFD in VRF, Graceful Restart (`ZGR2`), and overlapping prefix with distinct next hops in each kernel table | |

## Subsystems changed

- `internal/component/bgp/reactor` - multi-VRF single `Reactor`, per-instance `instanceBGPConfig`, composite `(instance, addr)` keys, VRF-bound `vrffollow` listeners/dialers, shared address/neighbor watch fan-out, GTSM publisher per-instance slices, BFD client `network-instance`, per-table local origin AS publish/clear, capture filenames, and `network_instance` metrics
- `internal/component/bgp/config` - per-instance `verifyLocalAddressKept` and VRF-scoped BGP config resolution/validation helpers
- `internal/component/bgp/plugin` - `network/instance/*/bgp` wildcard `ConfigRoots`/`ConfigNeeds`, per-instance operation decomposition with instance-prefixed op IDs, mixed-instance coverage guard operations, `(bgp, listener-ready)` instance field, and multi-VRF `routing-activate` handling
- `internal/component/bgp/redistribute` - per-table BGP consumer wiring and VRF-tagged `update-route` emission
- `internal/component/bgp/plugins/rib` - single-process `map[instance]*RIBManager` over shared `attrpool` and one `runCompaction`, `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)`, mandatory `table-id` on `route-metrics` and `inject-wire-route`, per-table injector dispatch/authorization, and `network_instance` metrics
- `internal/component/bgp/plugins/adj_rib_in` - single-process per-instance `adjRIBState`, CLI `Instance: true`, and `network_instance` metrics
- `internal/component/bgp/plugins/rs` - single-process per-instance route-server state and CLI `Instance: true`
- `internal/component/bgp/plugins/rr` - single-process per-instance route-reflector state, single-walk doctor check, and CLI `Instance: true`
- `internal/component/bgp/plugins/gr` - single-process per-instance GR/LLGR timers, retention verdicts, VRF-tagged `CapabilityDecl`, and CLI `Instance: true`
- `internal/component/bgp/plugins/role` - single-process per-instance role/OTC state and VRF-tagged `CapabilityDecl`
- `internal/component/bgp/plugins/rpki` - single-process shared `ROACache`/`aSPACache`/RTR session group with per-instance trackers/actions/verdicts, CLI `Instance: true`, and `network_instance` metrics
- `internal/component/bgp/plugins/rpki_decorator` - `(network-instance, peer, msg-id)` union correlation and `network-instance` propagation on emitted `update-rpki` events
- `internal/component/bgp/plugins/filter_community` - single-process per-instance community/blackhole/scrub rules and `network_instance` metrics
- `internal/component/bgp/plugins/filter_irr` - single-process shared `datasets`/`storeReader`/`meta/irr-interest/bgp-filter-irr` with per-instance policies/windows/members/readmit/waits, CLI `Instance: true`, and `network_instance` metrics
- `internal/component/bgp/plugins/filter_path_asn` - add `network/instance/*/bgp` to `ConfigReads` and track per-instance peer references
- `internal/component/bgp/plugins/filter_family` - add `network/instance/*/bgp` to `ConfigReads` and track per-instance peer references
- `internal/component/bgp/plugins/hostname` - per-instance `CapabilityDecl` extraction
- `internal/component/bgp/plugins/softver` - per-instance `CapabilityDecl` extraction
- `internal/component/bgp/plugins/llnh` - per-instance `CapabilityDecl` extraction
- `internal/component/bgp/plugins/route_refresh` - per-instance route-refresh capability/command handling with CLI `Instance: true`
- `internal/component/bgp/plugins/aigp` - VRF-capable registration mark for AIGP attribute support in named instances
- `internal/component/bgp/plugins/cmd` - `Instance: true` across BGP CLI verbs (`show`, `clear`, `request`, `monitor`, `update`, `create`, `delete`) and `network instance <name>` printed fixes
- `internal/component/bgp/plugins/bmp` - supply mandatory `table-id: 254` on `inject-wire-route` calls
- `internal/component/gtsm` - per-instance slices, VRF `ze_gtsm` rule ordering, per-table `RTAX_HOPLIMIT` host routes and sweeps, link-local experiment/handling, and doctor checks
- `internal/plugins/copp` - `network/instance/*/bgp` `ConfigReads` and per-VRF CoPP chain ordering
- `internal/plugins/redistribute` - per-table BGP consumers, single shared admission lookup, and VRF-tagged state events to `replayCoordinator`
- `internal/plugins/connected` - `import connected` list-key `ConfigNeed` declarations
- `internal/component/config` - shared per-instance BGP block walk, `config/infra` multi-instance BGP resolution/GR preparation, default-only key parser diagnostic, refused-import destination fix, `ResourceRef.NetworkInstance`, mixed-instance coverage guard, per-`(owner, distance)` routing buckets in `solver.go`/`executor.go`, and `ZGR2` restart record
- `internal/component/plugin/server` - mandatory `table-id` on `opRouteMetrics` and `opInjectWireRoute`, per-instance disturbed addresses, and optional `network-instances` on `routing-activate`
- `internal/component/plugin/registry` - list-key `ConfigNeed` matching and VRF-capable plugin registration metadata
- `internal/component/plugin/process` - per-bucket `routing-activate` state tracking so one `bgp` process can activate distinct eBGP/iBGP distance buckets
- `internal/component/iface` - `NetworkInstance` on named-instance address operation `Produces`, per-instance `AddressOwed`, and VRF device found-vs-created reporting for GR F-bit
- `internal/component/doctor` - single BGP block walk in listener checks and `network instance <name>` form in printed fixes
- `internal/component/kernelcap` - per-instance BGP block walk for kernel capability requirements
- `internal/core/network` - instance parameter on `InterfacePrefixes`, `InterfaceAddrs`, `AddressInDetection`, `AddressOwed`
- `internal/core/family` - instance-capable registration mark on `IPv4Unicast` and `IPv6Unicast`
- `internal/core/ipc/yang` - mandatory `table-id` in `ze-plugin-engine.yang`, optional `network-instances` in `ze-plugin-callback.yang`, and regenerated `compiled.go`
- `pkg/plugin/rpc` - mandatory `table-id` on `RouteMetricsInput` / `InjectWireRouteInput`, per-table route injector on `DirectBridge`, `ResourceRef.NetworkInstance`, and optional `network-instances` on `RoutingActivateInput`
- `pkg/plugin/sdk` - `table-id` on `RouteMetrics` / `InjectWireRoute`, `(network-instance, peer, msg-id)` keying in `sdk.Union`, and optional `network-instances` on `OnRoutingActivate`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Mandatory `table-id` in `internal/core/ipc/yang/ze-plugin-engine.yang` and optional `network-instances` on `routing-activate` in `internal/core/ipc/yang/ze-plugin-callback.yang`; `/network/instance/*/bgp` config augments landed in `spec-vrf-4e-1-bgp-vrf-foundation` (`c5ae557255`) |
| YANG validation constraints | Yes | `table-id` range (`254` or `1000..1999`) enforced in `ze-plugin-engine.yang`; BGP config groupings from `4e-1` keep existing native constraints |
| YANG custom validators | Yes | Single-walk BGP validators, family instance-mark check, default-only plugin check, default-only key parser diagnostic (including router-global `as-notation`/`drain-on-shutdown`), and `verifyLocalAddressKept` per instance |
| CLI commands/flags | Yes | `Instance: true` across all BGP command registrations (`show`, `clear`, `request`, `monitor`, `update`, `create`, `delete`) |
| CLI grammar (keyword before value) | Yes | `<verb> network instance <name> bgp ...` per `docs/architecture/cli/command-namespacing.md` |
| Editor autocomplete | Yes | Automatic from YANG augment + existing `CompleteFn` extended for instance context |
| Functional test for new RPC/API | Yes | `test/plugin/ni-basic.ci`, `ni-bgp-route-tables.ci`, `ni-address-lost.ci`, `ni-address-detection.ci`, `ni-bfd-clients.ci`, `test/reload/ni-address-move.ci` |
| Pipe completeness | Yes | Existing BGP command pipes preserved identically under `network instance <name>` |
| Env var registration | No | No new env vars; `environment { bgp }` remains router-wide |
| Doctor check for runtime dependencies | Yes | Missing VRF device wait check, per-table GTSM route/rule doctor checks, per-instance listener checks |
| Doctor code per problem class | Yes | Existing BGP/GTSM/listener doctor codes extended with `network instance <name>` subject and fix |
| Prometheus counters/metrics | Yes | Add `network_instance` label to every BGP, RIB, RPKI, and BGP filter metric (`"default"` on default instance) |
| BGP family surface (new SAFI / capability / attribute) | No | No new AFI/SAFI, capability, or attribute; adds instance-capable registration mark to existing unicast families |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md`, `features/bfd-liveness-detection.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/architecture/cli/command-namespacing.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md` |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md`, `docs/architecture/plugin/plugin-system.md` |
| 6 | Has a user guide page? | Yes | `docs/guide/network-instances.md`, `docs/guide/bgp-peering.md`, `docs/guide/redistribution.md`, `docs/guide/rpki.md`, `docs/guide/graceful-restart.md`, `docs/guide/firewall.md`, `docs/guide/config-reload.md`, `docs/guide/monitoring.md`, `docs/guide/operational-reports.md` |
| 7 | Wire format changed? | No | BGP wire format unchanged; internal RPC/marker wire changes covered in row 4 & row 12 |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md`, `docs/architecture/forked-route-install.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc5882.md`, `rfc5082.md`, `rfc4724.md` (updated test links/records) |
| 10 | Test infrastructure changed? | Yes | `internal/le/interoplab/bgp` for `ni-bgp-frr` scenario if needed |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `docs/comparison.md`, `website/compare/bgp.md`, `website/compare/nos.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/bgp/README.md`, `docs/architecture/bgp/interface-event-reactions.md`, `docs/architecture/bgp/protocol-event-capture.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/gtsm.md`, `docs/architecture/traffic/cp-survival-2-copp-port179.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/storage-backends.md`, `docs/architecture/route-selection.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/core-design.md` |
| 13 | Route metadata keys added/changed? | No | No new route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md`, `docs/guide/monitoring.md` |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/guide/command-reference.md`, `docs/architecture/api/commands.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Ran `./le spec citation anchors spec plan/post-release/features/spec-vrf-4e-2-bgp-vrf-engine.md` (advisory: 324 mentioning docs across the 40 subsystems; non-blocking because `## Subsystems changed` names directories rather than files). Every architecture/guide/RFC doc made wrong by this change is named in rows 1–15 above and in `### Documents departed from`. |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update VRF examples in `docs/guide/network-instances.md` and `docs/features/interfaces.md` |

### Public Pages (BLOCKING when an operator sees the change)
<!-- Searched across `features/`, `docs/guide/`, `docs/features/`, `website/use-cases/`, `website/faq/`, `website/labs/`, `website/guides/`, `website/compare/`, and `docs/comparison.md` via `rg -il 'network instance|network-instance|vrf|table-id|network_instance|bgp'` (the sibling `../wiki` checkout is outside the sandbox boundary; its matching page list is carried forward from `spec-vrf-4-protocols-and-services.md` and verified during wiki sync). -->
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/bfd-liveness-detection.md` | Currently state BGP and BGP-BFD run in the default instance only | Phase 9 (opening) / Phase 11 (BFD) |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md`, `docs/guide/bgp-peering.md`, `docs/guide/redistribution.md`, `docs/guide/rpki.md`, `docs/guide/graceful-restart.md`, `docs/guide/firewall.md`, `docs/guide/config-reload.md`, `docs/guide/monitoring.md`, `docs/guide/operational-reports.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/guide/plugins.md`, `docs/features/interfaces.md` | State BGP runs in default instance only, omit `network_instance` metric label and VRF BGP/BFD/GTSM/CoPP/redistribution/GR examples, or omit `network instance <name>` CLI verb forms | Phases 8–15 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/guides/index.md` (`rg -il 'network instance\|network-instance\|vrf' website/use-cases website/faq website/labs website/guides` returned no other BGP-in-VRF pages) | Update guide index summary when VRF BGP guide lands | Phase 15 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `docs/comparison.md`, `website/compare/bgp.md`, `website/compare/nos.md` | BGP-in-VRF / multi-VRF routing capability rows | Phase 15 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `bfd.md`, `cli.md`, `command-reference.md`, `comparison.md`, `configuration-reference.md` (carried from parent `spec-vrf-4-protocols-and-services.md`; `../wiki` is outside the agent sandbox) | Synced from `docs/` at update report | wiki sync |

## Design presentation

### What changes

An operator can configure `bgp` inside any `network { instance <name> { ... } }` block with overlapping neighbor IPs, local IPs, and prefixes, protected by TCP-MD5, GTSM, BFD, CoPP, local-address lifecycle checks, per-table redistribution, and `ZGR2` graceful restart, and manage each VRF through `<verb> network instance <name> bgp ...` commands and `network_instance`-labeled metrics. Under Option B2, every built-in BGP plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-filter-irr`, `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`, and capability plugins) runs as **one VRF-aware process**, keeping process count, netlink watches, and RPKI/IRR cache memory flat across 50+ VRFs while preparing `bgp-rib` for in-memory Phase 8b L3VPN and EVPN Route-Target import/export.

### Before and after

1. **Overlapping customer BGP in VRFs:** Before: `network { instance red { bgp { ... } } }` is rejected as an unknown key. After: `red` and `blue` establish independent sessions to the same `192.0.2.2`, install routes into tables 1001 and 1002, and answer `show network instance red bgp peer` separately.
2. **Default-only feature in a VRF:** Before: unknown-field parse error. After: `network instance red bgp bmp: BMP runs in the default instance only` with exact `delete` fix.
3. **PE resource footprint at 50 VRFs:** Before (abandoned Option A): 650+ BGP plugin processes, 3,250+ idle goroutines, 2.5+ GiB duplicated RPKI VRP tables. After (Option B2): constant ~13 built-in BGP plugin processes, one shared `ROACache`/`aSPACache`, one shared IRR dataset cache, one netlink address/neighbor watch pair.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Option A: spawn one copy of all 13 BGP plugins per VRF (`spec-vrf-4e-1-plugin-by-instance.md`, `spec-vrf-4e-2-bgp-in-an-instance.md`) | Hit PE scaling wall (650–2,600 processes, 2.5–15 GiB RPKI VRP duplication, N-way `attrpool` compactors and netlink watch storms), broke RFC 4364 L3VPN/EVPN in-memory `bgp-rib` RT import/export, and forced ~600 files of plugin-host multi-copy rewrites (`plan/records/ruling-vrf-single-process-protocols.md`) |
| Separate `Reactor` struct per VRF inside one `bgp` process | Duplicates `RecentUpdateCache`, `fwdOverflowMux`, `metricsUpdateLoop`, and kernel address/neighbor watches (`refreshPeerLinkScopesMu` serialization) without isolating anything that composite `(instance, addr)` keys plus `instanceBGPConfig` do not already isolate |
| Per-VRF `ROACache` and `meta/irr-interest` keys inside single processes | Reintroduces 2.5–15 GiB VRP memory multiplication and multiplies IRR dataset compilation and `statestore` write churn across VRFs |

### Documents departed from

| Page | Section | Before (binding statement) | After this work |
|------|---------|----------------------------|-----------------|
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | "**The read covers the default network instance.**" | One shared kernel address and neighbor watch in the single multi-VRF `Reactor` reads per-instance address and neighbor views for `default` and every configured named instance. |
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | "and neither does an interface of a named network instance." | An interface of a named network instance owes its addresses to listeners of that instance (and no other), and IPv6 DAD detection checks the listener's own instance. |
| `docs/architecture/bgp/interface-event-reactions.md` | A commit that removes an address BGP uses | "an interface of the default network instance had that address before, and none has" | `verifyLocalAddressKept` walks every BGP block and compares each BGP instance's configured addresses against `networkinstance.AddressesOf(instance)` before and after the commit. |
| `docs/architecture/bgp/interface-event-reactions.md` | Constraints | "BGP sends `bgp/listener-ready` for an address once every listener the address" | `(bgp, listener-ready)` carries optional `network-instance` (`omitempty`, absent for `default`) so operation settlement wakes only the matching instance's wait. |
| `docs/architecture/bgp/protocol-event-capture.md` | Enabling it | "One file per peer, named `bgp-<peer-address>.jsonl`." | Peer capture files stay `bgp-<peer-address>.jsonl` in `default` and become `bgp-<instance>-<peer-address>.jsonl` in named instances. |
| `docs/architecture/gtsm.md` | Firewall table `ze_gtsm` and rule ordering | "Static peer terms (and any `claimTerm` for a static peer inside a wider GTSM range) come first, followed by ranges ordered by `narrowestFirst`" | `ze_gtsm` places named-instance rules (`MatchProtocol("tcp")` then `iifname <vrf>`) first, followed by one accept term for other packets arriving on any VRF device, then unchanged default-instance rules; within each part static peers and `narrowestFirst` range ordering remain intact. |
| `docs/architecture/gtsm.md` | Rules of a group with a local address | "The address ends the name after `__to-`, ahead of the interface:" | Named-instance GTSM rule names also include `<instance>` so identical peer/range/port/local addresses in two VRFs have distinct names; default-instance rule names stay unchanged. |
| `docs/architecture/gtsm.md` | Rules of a link-local peer | "Ze has no such peer: BGP runs in the default network instance only, and a peer that names an interface of another one is refused." | BGP runs in named instances with GTSM rules matching `iifname <vrf>`, and Phase 2 settles link-local GTSM inside a VRF via the first passing kernel nftables candidate or explicit refusal by name. |
| `docs/architecture/gtsm.md` | Per-peer `RTAX_HOPLIMIT` host routes | "by destination, in the main table, with the protocol `rtproto.GTSM`." | `ownRoutes`, install, withdrawal, and the earlier-run startup sweep (`listHopLimitRoutes`) run in each instance's routing table (`RT_TABLE_MAIN` plus each configured VRF table). |
| `docs/architecture/gtsm.md` | What a stop leaves | "A reload that removes `bgp` from a running daemon removes both." | Removing one instance's `bgp` block withdraws only that instance's GTSM rules and host routes; `ze_gtsm` is withdrawn only when the last instance's `bgp` block is removed. |
| `docs/architecture/gtsm.md` | Doctor checks and diagnostic codes | "ip -4 route flush table main proto 249; ip -6 route flush table main proto 249" | GTSM doctor checks inspect every BGP instance's routing table and print that instance's table ID (`table <id>`) in route inspection and flush fix commands. |
| `docs/architecture/route-selection.md` | Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2) | "a next hop up in the main route table alone. A forked RIB asks the engine through" | Each per-instance `RIBManager` resolves next hops against its own table (`locrib.Table(tableID)` in-process, or `route-metrics` with mandatory `table-id` when forked). |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | "Most routing protocols and services of Ze still run in the default instance only," | Alongside OSPF and IS-IS, BGP now runs in named network instances too, and every BGP verb (`show`, `clear`, `request`, `monitor`, `update`, `create`, `delete`) declares `Instance: true` under `<verb> network instance <name> bgp ...`. |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | "Activate a deferred routing protocol in ascending `rib distance` order after Stage 2" | `RoutingActivateInput` adds optional `network-instances` (`omitempty`, absent = default/all) and `process.Process` tracks activation per `(owner, distance)` bucket so one `bgp` process activates eBGP and iBGP VRF classes at their own `rib distance` step while keeping `{}` byte-identical on default/single-bucket routers. |
| `docs/architecture/api/process-protocol.md` | Engine to Plugin (Callbacks) | "For the root `network/instance/*/<block>` the engine asks once for each network instance" | `config-operation-decompose` for `network/instance/*/<block>` also carries that instance's `disturbed-addresses` so the single `bgp` plugin stops and restarts only peers disturbed in that VRF. |
| `docs/architecture/api/process-protocol.md` | Forked route install (`route-install` / `route-remove`) | "It reads the main table (254) only, and a prospective route that names another" | `route-metrics` requires an explicit `table-id` (`254` or `1000..1999`) and resolves against `locrib.Table(tableID)`. |
| `docs/architecture/api/process-protocol.md` | Plugin to Engine | "Inject a raw BGP UPDATE body into the RIB" | `inject-wire-route` requires an explicit `table-id` (`254` or `1000..1999`), dispatches to `ribs[instanceForTable(tableID)]`, and refuses cross-VRF table injection from VRF-pinned external endpoints. |
| `docs/architecture/config/apply-ordering.md` | A change of the network instances | "An address in a named instance is no address of the default one, so its two operations have" | Named-instance interface address operations populate `Produces` with `ResourceRef.NetworkInstance`, so disturbed-address ordering stops and restarts BGP peers bound to that address in that VRF only. |
| `docs/architecture/config/apply-ordering.md` | Management and routing | "in Phase 5a and sort routing protocol groups in Phase 5b by ascending" | `solver.go` and `executor.go` sort Phase 5b routing groups by `(owner, distance)` bucket, allowing the single `bgp` process to apply eBGP VRFs at `rib distance ebgp` and iBGP VRFs at `rib distance ibgp` with zero stagger within a bucket and 1 s between distinct distance steps. |
| `docs/architecture/config/transaction-protocol.md` | Estimate Lifecycle | "`RoutingStaggerAllowance` (`computeApplyDeadline`), which adds `(routingOwners - 1) * routingStagger`" | `RoutingStaggerAllowance` counts distinct routing distance steps (buckets), so multiple VRFs sharing one `(owner, distance)` bucket add no extra stagger to the deadline. |
| `docs/architecture/config/transaction-protocol.md` | Derived edges: produces and consumes | "name, a peer by its name, an address by its IP. The prefix length is no part of" | Named-instance address and BGP peer `ResourceRef` entries carry `NetworkInstance` (`omitempty`, absent for `default`), so edges and disturbed-address checks never cross VRF boundaries. |
| `docs/architecture/config/transaction-protocol.md` | Zone 2 to Zone 3 management hook and Phase 5b routing stagger | "`OperationExecutor.Execute` spaces distinct routing owners by" | `OperationExecutor.Execute` spaces distinct `(owner, distance)` routing buckets by `DefaultRoutingStagger` (1 s) with zero intra-bucket stagger across VRFs sharing one `(owner, distance)` bucket. |
| `docs/architecture/config/transaction-protocol.md` | Settlement waiter protocol | "The waiter's callback checks whether the event payload contains the expected" | Settlement waiters match both the resource value and `network-instance` (absent for `default`), so `(bgp, listener-ready)` wakes only the matching instance's operation. |
| `docs/architecture/config/transaction-protocol.md` | Side-Effect Events (produced during apply) | "BGP listener bound to address" | `(bgp, listener-ready)` carries optional `network-instance` (`omitempty`, absent for `default`). |
| `docs/architecture/forked-route-install.md` | Scope | "The metrics answer for the main table alone: a prospective entry that names" | `route-metrics` and `inject-wire-route` require an explicit `table-id` (`254` or `1000..1999`) so each per-instance `RIBManager` queries and writes only its own table. |
| `docs/architecture/traffic/cp-survival-2-copp-port179.md` | Decisions | "It lists `bgp` under `ConfigReads`, not `ConfigRoots`:" | `copp` lists both `bgp` and `network/instance/*/bgp` under `ConfigReads` and emits per-VRF neighbor terms (`iifname <vrf>`) followed by a VRF unknown-source drop ahead of default-instance neighbor terms, sharing one rate limiter. |
| `docs/architecture/rib/unified-locrib.md` | The decisions | "Four of them — `connected`, `static`, `isis`, and `ospf` — also install the routes of a network instance in the table of that instance." | `bgp-rib` also installs selected routes of named instances into `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)` alongside `connected`, `static`, `isis`, and `ospf`. |
| `docs/architecture/config/syntax.md` | network (network instances) | "Any other key inside an instance (`bgp`, `import`, `route-distinguisher`, `route-target`) is an unknown field," | `bgp` becomes a live runtime block inside `network { instance <name> }` on top of `4e-1`'s YANG augments; default-only sub-blocks (`bmp`, non-unicast families, default-only plugins) are refused by name with exact `delete` fixes. |
| `docs/architecture/config/syntax.md` | Peer Name Rules | "Two peers with the same name produce a config validation error" | Peer-name uniqueness is enforced per BGP block (within one network instance), so `red` and `blue` may each define a peer with the same name. |
| `docs/architecture/iface/management.md` | A host address is an address of the default network instance | "A feature that chooses or checks an address of its own does it for the default network" | BGP local-address checks (`verifyLocalAddressKept`), DAD waits, and dormant-peer bind probes evaluate each BGP instance against that instance's own addresses. |
| `docs/features/interfaces.md` | Capability Table | "BGP, firewall rules, and the other services run in the default instance only." | Alongside static routes, IS-IS, and OSPF, BGP now runs in named network instances, and per-instance `redistribute` rules naming `bgp` are accepted whenever that instance configures `bgp`. |
| `docs/architecture/core-design.md` | Redistribution Bus Requirements (Replacing Derived Bindings) | "Only the rules of table 254 are counted, because every peer is in the default" | Redistribution bus requirement checks run per BGP block/table across `default` and every configured named instance. |
| `docs/architecture/core-design.md` | Redistribution stays in one routing table | "The AS stays when BGP is removed" | Single multi-VRF `Reactor` clears `PublishLocalOriginAS(tableID, 0)` (and triggers table replay) when an instance's `bgp` block or `local-as` is removed so redistributed routes in that table evaluate unvalidated while other instances keep their origin AS (AC-42). |
| `docs/architecture/core-design.md` | Redistribution stays in one routing table | "Every consumer and peer of today belongs to table `254`, so the config check refuses each rule of a named instance, whose destination cannot run there yet" | Per-table BGP consumers and BGP peers run in both `default` (table `254`) and configured named instances (tables `1000..1999`), and `redistribute` rules naming `bgp` in a named instance are accepted when that instance configures `bgp` (AC-21, AC-41). |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | "A need holds when the leaf at `Path`, reached through containers in the `ToPluginMap` form, carries `Value`" | `ConfigNeed` evaluation also matches list keys when `Path` ends at a YANG list so `import connected` auto-loads `connected` without a `connected` or top-level `bgp` block (AC-44, Phase 10). |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | "`Register` refuses `*` as the first or last element, and each owner's `TestConfigNeedPathsExistInSchema` (`configneedtest.PathFault`) refuses a list not followed by it." | `ConfigNeed` and `configneedtest.PathFault` accept a `ConfigNeed` path ending at a YANG list (matching its list key against `Value`) so `import connected` auto-loads `connected` (AC-44, Phase 10). |
| `docs/architecture/core-design.md` | Redistribute Late-Join Replay | "Replays increment `ze_bgp_redistribute_replay_total{source}`." | Late-join replay maps `ReplayID` to `(table, peer)` / `(network-instance, peer)` and `ze_bgp_redistribute_replay_total` carries label `network_instance`. |
| `docs/architecture/core-design.md` | Route Metadata and Modification Accumulator | "Each suppression increments `ze_bgp_update_modify_failed_total{reason}`" | BGP Prometheus metrics carry label `network_instance` (`"default"` for the default instance). |
| `docs/architecture/update-building.md` | Local Duplicate Evidence in the Shared Adj-RIB-Out | "plus the per-peer counter `ze_bgp_adj_rib_out_suppressed_total{peer}` on `/metrics`" | Adj-RIB-Out BGP metrics (`suppressed`, `withheld`, `held_for_rib`) carry label `network_instance` alongside `peer` (`"default"` for the default instance). |
| `docs/architecture/doctor-and-health-checks.md` | The BGP engine's runtime check | "A peer has waited more than one minute because no interface has its local address." | Single multi-VRF `Reactor.doctorSnapshot` covers every configured VRF; findings (including `doctor-bgp-peer-awaits-address`) name the peer's instance and print `network instance <name>` paths and fix commands. |
| `docs/architecture/behavior/peer-lifecycle.md` | What a refused listener tells the operator | "configured address and port and what configured them (`listenOwner`: the peer" | Listener bind refusals in a named instance also name that instance in the first line and fix command. |
| `docs/architecture/api/commands.md` | Monitor Commands | "monitor event                                                     # All events, all peers" | Bare `monitor event` / `monitor bgp` streams the default instance; `monitor network instance <name> bgp` streams events for that named instance. |
| `docs/architecture/web-interface.md` | Per-User Editor | "schema checks, remote pipe validation, original command authorization and START/STOP" | For instance-form streams (`monitor network instance <name> bgp`, the first instance-capable stream), authorization judges the bare command while START/STOP accounting records the full instance-form line. |

### Choices for Thomas

(`as-notation` / `drain-on-shutdown` / `healthcheck` router-global placement was already decided in `spec-vrf-4e-1-bgp-vrf-foundation` Choice C-1, closed in `c5ae557255`; Option B2 single-process `bgp-adj-rib-in`, `bgp-rr`, `bgp-rpki`, `bgp-filter-irr`, and capability plugins are already settled by `plan/records/ruling-vrf-single-process-protocols.md`.)

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| Parent C-1 | Which BGP features run in a VRF first? | (a) Unicast (`ipv4/unicast`, `ipv6/unicast`) + filters + AIGP + Option B2 unicast plugins (`bgp-rib`, `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-rpki`, `bgp-filter-*`, `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh`) (recommended); (b) All BGP families; (c) Unicast without RPKI/IRR | Decided (a) by Thomas (2026-12-26: "all (a)") — unicast (ipv4/unicast, ipv6/unicast) + filters + AIGP + Option B2 unicast plugins first |

## Implementation Steps

Each phase is scoped to one coherent unit of work following TDD (write failing test → implement → pass).

1. **Phase 1: Wiring (MANDATORY FIRST)** — Register `network/instance/*/bgp` wildcard `ConfigRoots`/`ConfigReads` and `ConfigNeed` on `bgp` and every VRF-aware BGP plugin; create draft `.ci` files; verify `TestNestedInstanceConfigDelivery` and `TestInstanceEngineAppliesAfterInterfaces`.
2. **Phase 2: GTSM link-local-in-VRF Linux kernel experiment** — Run the isolated network-namespace experiment for A-3 (positive control + 3 candidates) and record kernel version, counters, and chosen mechanism in this spec and `docs/architecture/gtsm.md`.
3. **Phase 3: Single multi-VRF `Reactor` core & sockets** — Introduce `instanceBGPConfig`, composite `(instance, addr)` keys for peers/listeners/replacements/passwords/createdPeers/bindFailures, `vrffollow` device-bound listeners & dialers with MD5/GTSM re-application, link-local port scope, and instance capture filenames.
4. **Phase 4: Single-process VRF-scoped `bgp-rib` + `table-id` RPCs** — Convert `bgp-rib` to `map[instance]*RIBManager` over shared `attrpool` and single `runCompaction`, bound to `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)`; add mandatory `table-id` to `route-metrics` and `inject-wire-route` with per-table injector and authorization checks.
5. **Phase 5: Remaining single-process VRF-scoped BGP plugins** — Convert `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community` to `map[instance]*state`; add `network/instance/*/bgp` `ConfigReads` and per-instance peer-reference tracking to `bgp-filter-path-asn` and `bgp-filter-family`; key `sdk.Union` correlation by `(network-instance, peer, msg-id)` and propagate `network-instance` in `bgp-rpki-decorator`; mark `bgp-aigp` VRF-capable; convert `bgp-rpki` to shared `ROACache`/`aSPACache`/RTR group + per-instance trackers/actions; convert `bgp-filter-irr` to shared `datasets`/`storeReader`/`meta/irr-interest/bgp-filter-irr` + per-instance policies/windows/members/readmit/waits; update `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh` for per-instance `CapabilityDecl`.
6. **Phase 6: Single BGP block walk & refusals by name** — Generalize per-instance BGP block walk in `internal/component/config`; migrate all BGP validators (`validate_mandatory_bgp.go`, `bgp_peer_in_range.go`, `bgp_neighbor_sources.go`), `config/infra/bgp.go`, doctor checks (`rr/doctor.go`, `doctor/checks_listener.go`), and `kernelcap/predicate.go`; add family instance-capable mark in `internal/core/family`, default-only plugin refusal, default-only key parser diagnostic (covering router-global `bmp`, `ls-export`, `epe`, `healthcheck`, `as-notation`, `drain-on-shutdown`, RPKI RTR servers), and per-instance router-ID check.
7. **Phase 7: Shared address/neighbor watch, disturbed addresses, local-address lifecycle & per-VRF `rib distance`** — Add instance argument to `network.InterfacePrefixes`/`InterfaceAddrs`/`AddressInDetection`/`AddressOwed`; fan out single Reactor watches per instance; add `ResourceRef.NetworkInstance`, instance-prefixed op IDs, mixed-instance `checkOperationRootCoverage` support (emitting instance-level `reconcile-peers`/add/remove ops for every changed `(root, network-instance)`), `(bgp, listener-ready)` instance field, `iface` instance address `ResourceRef` on `Produces`, per-instance `verifyLocalAddressKept` and VRF-bound dormant probe, per-`(owner, distance)` routing buckets in `solver.go`/`executor.go`, optional `network-instances` on `routing-activate`, and per-bucket activation in `process.Process`.
8. **Phase 8: CLI verbs, printed fixes, metrics, and reports** — Enable `Instance: true` across all BGP CLI verbs (including streaming `monitor`, `create`, `update`, `delete`), update printed fix commands, add `network_instance` label to all BGP/RIB/RPKI/filter metrics, and verify per-instance report-bus isolation.
9. **Phase 9: Lift the runtime VRF BGP gate** — On top of `4e-1`'s `/network/instance/*/bgp` YANG augments, lift the runtime-admission gate while keeping the temporary pending-parts refusal table (redistribution, BFD, GTSM, CoPP) and enforcing `Parent C-1` unicast-only family admission; promote `ni-basic.ci` (base cases), `ni-bgp-route-tables.ci`, `ni-address-move.ci`, `ni-address-lost.ci`, `ni-address-detection.ci`.
10. **Phase 10: Redistribution** — Per-table BGP consumers, single `OnOriginAdmissionLookup` with shared admission counter, VRF-tagged peer state events into `replayCoordinator`, per-table `PublishLocalOriginAS` publish/clear/replay, refused-import destination fix, list-key `ConfigNeed` for `import connected`; remove redistribution row from refusal table.
11. **Phase 11: BFD** — Pass `network-instance` on reactor BFD client requests; update `TestMultiHopClientsInAVRFShareOneSession` and RFC5882-4.4-1 record; promote `ni-bfd-clients.ci`; remove BFD row from refusal table.
12. **Phase 12: GTSM** — Per-instance GTSM publisher slices, `ze_gtsm` VRF rule ordering, per-table `RTAX_HOPLIMIT` host routes/sweeps/doctor, and Phase 2 link-local decision; update RFC5082-3-4 record; remove GTSM row from refusal table.
13. **Phase 13: CoPP** — Add `network/instance/*/bgp` to `copp` `ConfigReads` and VRF chain ordering; remove CoPP row and delete the temporary refusal table completely.
14. **Phase 14: Restart marker `ZGR2` & Forwarding State** — Implement `ZGR2` 4096-byte per-table marker, single-reactor prepare/consume, and `iface` VRF found-vs-created signal for per-instance F-bit; update RFC4724-4.1-4 and RFC4724-4.2-6 records.
15. **Phase 15: FRR interop (`ni-bgp-frr`), 50-VRF scale verification & comparisons** — Build and verify `test/interop/scenarios/ni-bgp-frr`, run `TestBGP50VRFScaleFootprint` proving flat Option B2 process/goroutine/RPKI memory footprint across 50 VRFs, and finish public comparison/website/guide docs.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-54 maps to producing code and a passing test |
| Feature completeness | Every user story works end-to-end across both `DirectBridge` and forked RPC |
| Correctness | Overlapping neighbor IP (`192.0.2.2`), local IP (`192.0.2.1`), and prefix (`10.0.0.0/8`) tested in every isolation suite |
| Naming | `network-instance` in YANG/JSON/RPC, `network_instance` in Prometheus metrics, `table-id` on `route-metrics`/`inject-wire-route` |
| Data flow | Zero cross-VRF leakage in `Reactor`, `bgp-rib`, `bgp-rpki`, `bgp-filter-irr`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-adj-rib-in`, `bgp-filter-community` |
| Option B2 footprint | Built-in BGP plugins run as 1 process each at 50 VRFs; single `ROACache`/`aSPACache`; single IRR dataset cache and `meta/irr-interest/bgp-filter-irr` key |
| Operator errors and doctor codes | Every refusal is an `opererr` naming the full `network instance <name>` path and exact fix; doctor checks name the instance |
| Rule: refuse by default | Unknown family, default-only plugin, missing/unauthorized `table-id`, or failed VRF device bind fails closed and never falls back to `default` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Single multi-VRF `Reactor` and VRF-scoped single-process BGP plugins | `./le test unit` on `internal/component/bgp/...` |
| `table-id` on `route-metrics` & `inject-wire-route` | `./le test functional test/plugin/ni-bgp-route-tables.ci` |
| Disturbed addresses, mixed-instance coverage, per-VRF `rib distance` | `./le test unit` on `internal/component/config/transaction` + `test/reload/ni-address-move.ci` |
| GTSM, CoPP, BFD, Redistribution, `ZGR2` in VRFs | `./le test unit` on Linux + `ni-basic.ci` + `ni-bfd-clients.ci` |
| 50-VRF Option B2 scale footprint | `./le test unit` running `TestBGP50VRFScaleFootprint` |
| FRR two-VRF interop | `./le test integration` scenario `ni-bgp-frr` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Cross-VRF isolation | Packets, CLI commands, `inject-wire-route`, `route-metrics`, and external bus endpoints bound to `red` cannot read or mutate `default` or `blue` |
| Fail-closed socket binding | Failed `SO_BINDTODEVICE` on a missing VRF device never opens an unbound socket in the default instance |
| Secret isolation | TCP-MD5 keys and RPKI/PKI credentials stay scoped to their authorized sections and are never leaked in errors or logs |
| Kernel rule boundaries | `ze_gtsm` VRF-accept terminates only the `ze_gtsm` chain and is never placed in `ze_copp` |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| A-2 fails on Linux kernel (MD5 keys clash across VRF listeners) | DESIGN: refuse conflicting MD5 keys for identical peer IP across VRFs and consult Thomas |
| Phase 2 finds no passing nftables candidate for VRF link-local GTSM | Apply the documented refusal for link-local GTSM in named instances |
| Test fails on behavior mismatch | Re-read producing source in Current Behavior; if misunderstood → RESEARCH |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches and ask the user |

## Design Insights
- Option B2 eliminates ~600 files of plugin-host multi-copy plumbing while keeping all operator semantics from `spec-vrf-4-protocols-and-services.md` intact.
- Placing `map[string]*RIBManager` inside one `bgp-rib` process over shared `attrpool` shards avoids cross-process route copying when Phase 8b (`spec-vrf-8b-l3vpn-pe.md`) imports/exports VPNv4/VPNv6/EVPN routes by Route Target between `default` and VRF tables.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Single multi-VRF `Reactor` with composite `(instance, addr)` keys | One `Reactor` per VRF or one `bgp` process per VRF | Shares netlink address/neighbor watches, `RecentUpdateCache`, `fwdOverflowMux`, and metrics loop while preserving strict per-VRF config and session isolation |
| Single `bgp-rpki` process with shared `ROACache`/`aSPACache`/RTR group and per-VRF trackers | Per-VRF `bgp-rpki` copies or per-VRF VRP caches | Avoids 2.5–15 GiB VRP memory duplication at 50–200 VRFs while isolating per-VRF validation trackers and policy actions |
| Single `bgp-filter-irr` process with shared compiled `datasets` and one `meta/irr-interest/bgp-filter-irr` key | Per-VRF `bgp-filter-irr` copies and per-VRF interest keys | Eliminates duplicate prefix-list compilation and keeps `docs/architecture/irr-owner.md` single-key contract unchanged |
| Per-`(owner, distance)` Phase 5b routing buckets in `solver.go`/`executor.go` + optional `network-instances` on `routing-activate` + per-bucket activation in `process.Process` | Process-only routing priority or per-VRF 1-second stagger | Preserves distinct `rib distance ebgp` vs `rib distance ibgp` ordering across VRFs inside one `bgp` process while keeping zero intra-bucket stagger across VRFs of the same class and keeping `{}` byte-identical on default/single-bucket routers |

## Known Limitations
- BMP, `ls-export`, `epe`, `healthcheck`, `watchdog`, and MRT operate on the default instance only.
- Only unicast families (`ipv4/unicast`, `ipv6/unicast`) run in named instances in 4e-2; VPN/EVPN PE integration is Phase 8b (`spec-vrf-8b-l3vpn-pe.md`).
- BGP web UI pages show the default instance; named instances are managed via CLI, SSH, REST, gRPC, and MCP.
- Cross-VRF route leaking is Phase 6 (`spec-vrf-6-redistribution.md`).
- VPP refuses named network instances (`spec-vrf-vpp-advanced.md`), so the owed-address path (AC-40) is verified by unit test only.
- One CoPP rate limit and one BGP forward buffer budget serve the router across all instances.

## RFC Documentation (Scope: protocol)

Every enforced MUST/MUST NOT carries `// RFC NNNN Section X.Y: "<quoted requirement>"`. Phases touching tagged tests (`RFC5882-4.4-1`, `RFC5082-3-4`, `RFC4724-4.1-4`, `RFC4724-4.2-6`) owe fresh `./le rfc record` runs by the main thread.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4271 Sections 6.8, 9 | Independent FSM, collision detection, next-hop resolution, and best-path selection per VRF | Per-peer `next-hop`, multipath, ADD-PATH, `allow-shared-router-id` per instance | `ni-basic.ci`, `ni-bgp-frr` | `TestSingleReactorIsolatesOverlappingVRFs` |
| RFC 4724 Sections 4.1, 4.2 | Per-instance R-bit from `ZGR2`; F-bit set only when instance VRF device and table persisted | Per-instance GR restart time and LLGR timers | `TestRestartMarkerServesEachSet`, `TestForwardingStatePerInstance` | `ni-bgp-frr` |
| RFC 5082 Section 3 | GTSM drops below-floor packets strictly inside configured VRF and leaves non-GTSM VRFs untouched | Per-peer/range `ttl` settings and link-local GTSM (subject to Phase 2) | `TestGTSMRulesJudgeOneInstance` | `TestGTSMLinkLocalPeersOfInstance`, `TestDefaultInstanceKeepsItsBytes` |
| RFC 5882 Section 4.4 | BGP BFD client requests bind to the peer's VRF loop | Global BFD profiles referenced from any VRF | `TestMultiHopClientsInAVRFShareOneSession`, `ni-bfd-clients.ci` | `ni-bgp-frr` |
| RFC 8212 | eBGP peers in a VRF exchange no routes without explicit import/export policy | Explicit `filter { import ... export ... }` and global `policy` chains | `ni-basic.ci` | `TestSingleProcessPluginsIsolateVRFs` |
| RFC 6811, 8210 | Shared VRP/ASPA cache validates routes per VRF with each VRF's configured policy actions and local origin AS | Per-peer RPKI action overrides and blackhole handling | `TestRPKISharesCacheAcrossVRFs`, `TestLocalOriginASPerTable` | `TestBGP50VRFScaleFootprint` |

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
- [ ] AC-1..AC-54 all demonstrated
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-4e-2-bgp-vrf-engine.md` only, in the same `./le commit create` script

---

## Implementation Summary

### What Was Implemented
- Implemented Option B2 single-process multi-VRF BGP across 18 landed commits (`111277f068..bb48df0b52`):
  - Single multi-VRF BGP `Reactor` keyed by `(network-instance, addr)` with per-instance `instanceBGPConfig`, VRF-bound `vrffollow` listeners/dialers (`SO_BINDTODEVICE`, `TCP_MD5SIG`), shared netlink address/neighbor watches fanned out per instance, and per-instance capture files (`111277f068`, `60e84c4db5`, `4002691029`, `47de56038d`, `37700fbd4a`, `e8649878c2`, `ab8a563028`, `3bff0ad888`, `8f732d7b14`).
  - Single-process VRF-aware `bgp-rib` (`map[string]*RIBManager` over shared `attrpool` and one compaction worker) bound to `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)`, plus mandatory `table-id` (`254` or `1000..1999`) on `route-metrics` and `inject-wire-route` with per-table authorization enforcement (`d73dbdb215`).
  - Single-process VRF-aware `bgp-rpki` (shared `ROACache`/`aSPACache`/RTR sessions, per-instance trackers), `bgp-filter-irr` (shared compiled datasets and `meta/irr-interest/bgp-filter-irr` key), `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`, `bgp-filter-path-asn`, `bgp-filter-family`, `bgp-rpki-decorator` (`(network-instance, peer, msg-id)` union key), `bgp-aigp`, `bgp-hostname`, `bgp-softver`, `bgp-llnh`, and `bgp-route-refresh` (`0dc0ccfc7c`, `4002691029`).
  - Shared single BGP block walk across validators (`validate_mandatory_bgp.go`, `bgp_peer_in_range.go`, `bgp_neighbor_sources.go`), `config/infra`, `doctor`, `kernelcap`, default-only key parser refusal, instance-capable family registration, default-only plugin refusal, `verifyLocalAddressKept` per VRF, `ResourceRef.NetworkInstance`, mixed-instance coverage guard, per-`(owner, distance)` Phase 5b buckets with `routing-activate` `network-instances`, and `ZGR2` per-table GR restart marker (`0e10f94624`, `4002691029`, `002d526bb3`).
  - VRF GTSM slices, `ze_gtsm` ordering + mark-free `prerouting` link-local isolation (`CAND2_PREROUTING_FILTER_DROP`), per-VRF `RTAX_HOPLIMIT` routes, CoPP `network/instance/*/bgp` chain ordering, BFD `network-instance` requests, per-table `redistribute` + `import connected` list-key `ConfigNeed` + `PublishLocalOriginAS` per table, `Instance: true` CLI verbs, `network_instance` metrics, 6 promoted `.ci` functional tests, and FRR 10.7.1 `ni-bgp-frr` interop (`4d62f58a7d`, `0dc0ccfc7c`, `e490dcb3e1`, `038b8bc852`, `bb48df0b52`).

### Bugs Found/Fixed
- Per-VRF TCP-MD5 binding (`TCP_MD5SIG` (`l3index=0`) on dedicated per-VRF `SO_BINDTODEVICE` sockets on Linux `6.19+` / `7.4`, avoiding `TCP_MD5SIG_EXT` + `TCP_MD5SIG_FLAG_IFINDEX` IPv4 loopback rejection): verified distinct keys for identical peer IP across VRFs in `TestDialAndListenDistinctMD5KeysAcrossVRFs` (`internal/core/network`) and `ni-bgp-frr`.
- VRF socket unwrap, listener install race, collision window tracking during `Connect`, `(bgp, listener-ready)` missing `NetworkInstance`, and config operation scoping per VRF: fixed in `37700fbd4a`, `ab8a563028`, `3bff0ad888`, `8f732d7b14`; verified by `TestClientSessionFollowsInstance`, `TestMixedInstanceBGPOperationCoverage`, and 3/3 consecutive Linux 7.4 `ni-bfd-clients.ci` passes.
- `AS_SET` origination metric missing `network_instance` label + 4 `RFC9774-3-1` mutant proofs: fixed and recorded in `038b8bc852`.
- Closure-stage fixes (Commit A): repaired stale source anchors across 19 clean docs after `*InInstance`/`outboundSnapshotForKey` renames; updated stale `numberparse-allowlist.txt` entries (`loader_redistribute.go` removed; `bgp_blocks.go`, `rib_inject.go`, `rib_vrf_runtime.go` added); updated stale VRF-BGP absence claims in `website/compare/bgp.md`, `website/data/comparisons/bgp.json`, `website/data/comparisons/nos.json`, and `features/network-instance.md`.

### Documentation Updates
- Architecture and guide updates landed in `e490dcb3e1`, `e32a49eb61`, and closure Commit A: `docs/architecture/api/{commands,process-protocol}.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/bgp/{filter-irr,filter-path-asn,interface-event-reactions,protocol-event-capture,README}.md`, `docs/architecture/cli/command-namespacing.md`, `docs/architecture/config/{apply-ordering,syntax,transaction-protocol}.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/edge-cases/as4.md`, `docs/architecture/forked-route-install.md`, `docs/architecture/gtsm.md`, `docs/architecture/iface/management.md`, `docs/architecture/plugin/{plugin-system,rib-storage-design}.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/route-selection.md`, `docs/architecture/storage-backends.md`, `docs/architecture/traffic/cp-survival-2-copp-port179.md`, `docs/architecture/update-building.md`, `docs/architecture/web-interface.md`, `docs/architecture/wire/messages.md`, `docs/features/interfaces.md`, `docs/guide/{bgp-peering,command-reference,config-reload,configuration,firewall,health-checks,irr-filtering,network-instances,operational-reports,plugins,redistribution,rpki,vrrp}.md`, `docs/plugin-development/{metrics,protocol}.md`.
- `./le doc check all`: zero `4e-2` issues on all clean documentation files after Commit A repairs; one remaining line (`docs/architecture/core-design.md`, `sendRouteRefreshContext` source anchor) sits on a concurrent session's uncommitted file left untouched, alongside unrelated concurrent-session anchor/repo hits and sandbox-inaccessible `../wiki/.git`.
- Public pages (`### Public Pages`): `features/network-instance.md` updated in `e490dcb3e1` + Commit A (with 5 promoted `.ci` tests added); `features/bfd-liveness-detection.md` already lists `ni-bfd-clients.ci` and BGP peer VRF opt-in (`4d`); published guides/features updated in `e490dcb3e1` + Commit A; `website/compare/bgp.md`, `website/data/comparisons/bgp.json`, `website/data/comparisons/nos.json` updated in Commit A; unchanged owed pages verified accurate and listed under `checked` in `website/changes/fragments/vrf-4e-2-bgp-vrf-engine.md` (`docs/guide/policy-routing.md`, `docs/guide/graceful-restart.md`, `docs/guide/monitoring.md`, `website/guides/index.md`, `website/use-cases/{as112,flowspec-injection,igp-edge,route-server,transit-edge-rpki}/index.md`).
- Wiki pages needing sync when `../wiki` is reachable outside the sandbox: `bfd.md`, `cli.md`, `command-reference.md`, `comparison.md`, `configuration-reference.md`.

### Deviations from Plan
- Phase 2 Linux kernel experiment proved `CAND2_PREROUTING_FILTER_DROP` (mark-free `inet` `prerouting` filter base chain matching `MatchProtocol("tcp")` + `MatchInputInterface(portName)`), so link-local GTSM peers in named VRFs are supported and isolated rather than refused.
- AC-49 temporary pending-parts refusal table and its `TestPendingPartsOfInstanceBGP` guard were deleted as planned once Redistribution, BFD, GTSM, and CoPP phases all landed.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `4e-2` renamed `*InInstance` and `outboundSnapshotForKey` helpers and replaced `loader_redistribute.go` with `bgp_blocks.go`/`rib_inject.go`/`rib_vrf_runtime.go`, leaving 19 clean doc anchors and `numberparse-allowlist.txt` stale at closure | `./le doc check all` and `./le repo check` validate every doc anchor and `table-id` number-parse allowlist entry against HEAD | Ran `./le doc check all` and `./le repo check` during closure review | Repaired all 19 clean doc anchors and updated `numberparse-allowlist.txt` in Commit A (`docs/architecture/core-design.md` `sendRouteRefreshContext` anchor left untouched due to concurrent dirty file) |
| approach | `website/compare/bgp.md` and `website/data/comparisons/{bgp,nos}.json` still reported BGP as default-only / lacking VRF support while `4e-2` landed | Published comparison pages and JSON tables are checked as part of public-page closure verification | Audited `website/compare/` and `website/data/comparisons/` during closure | Updated `website/compare/bgp.md`, `website/data/comparisons/bgp.json`, and `website/data/comparisons/nos.json` in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Single multi-VRF `Reactor` with composite `(instance, addr)` keys | Done | `internal/component/bgp/reactor/instance.go` | Shared watches, `RecentUpdateCache`, `fwdOverflowMux`, `metricsUpdateLoop`, VRF `vrffollow` sockets |
| Single-process VRF-aware `bgp-rib` + `table-id` RPCs | Done | `internal/component/bgp/plugins/rib/rib_vrf_runtime.go` | `map[string]*RIBManager`, shared `attrpool`, `locrib.Table(tableID)`, `route-metrics`/`inject-wire-route` |
| Shared-cache single-process `bgp-rpki` and `bgp-filter-irr` | Done | `internal/component/bgp/plugins/rpki/`, `internal/component/bgp/plugins/filter_irr/` | Single `ROACache`/`aSPACache`, single compiled IRR dataset and `meta/irr-interest/bgp-filter-irr` |
| Remaining single-process VRF BGP plugins & capability isolation | Done | `internal/component/bgp/plugins/{adj_rib_in,rs,rr,gr,role,filter_community,filter_path_asn,filter_family,rpki_decorator,aigp,hostname,softver,llnh,route_refresh}/` | Per-instance state and `(network-instance, peer, msg-id)` decorator correlation |
| Single BGP block walk, validators, default-only refusals, per-VRF local-address & distance buckets | Done | `internal/component/config/`, `internal/component/bgp/config/`, `internal/component/config/transaction/solver.go` | `validate_mandatory_bgp.go`, `verifyLocalAddressKept`, `(owner, distance)` Phase 5b buckets |
| GTSM, CoPP, BFD, Redistribution, `ZGR2`, CLI verbs, `network_instance` metrics | Done | `internal/component/gtsm/instance.go`, `internal/plugins/copp/`, `internal/component/bgp/reactor/peer_bfd.go`, `internal/plugins/redistribute/`, `internal/component/config/storage/restart_record.go` | Kernel isolation, RFC proofs, CLI `Instance: true`, metrics labeled |
| 50-VRF scale footprint and FRR dual-VRF interop | Done | `internal/component/bgp/plugin/vrf_scale_test.go`, `test/interop/scenarios/ni-bgp-frr/` | Flat process/cache footprint and 7/7 FRR assertions |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `test/plugin/ni-basic.ci`, `TestSingleReactorIsolatesOverlappingVRFs` | Overlapping IPs/prefixes isolated in tables 1001/1002 |
| AC-2 | Done | `test/plugin/ni-basic.ci`, `test/interop/scenarios/ni-bgp-frr` | Instance-scoped `request`/`clear`/`show` leaves `default` intact |
| AC-5 | Done | `test/plugin/ni-bgp-route-tables.ci`, `TestInjectWireRoutePerTable` | Per-table `inject-wire-route` dispatch and missing/invalid `table-id` refusal |
| AC-6 | Done | `test/plugin/ni-bgp-route-tables.ci`, `TestRouteMetricsPerTable` | Per-table `route-metrics` resolution against `locrib.Table(tableID)` |
| AC-10 | Done | `test/plugin/ni-basic.ci`, `TestClientSessionFollowsInstance` | VRF device delete/recreate via `vrffollow` leaves `default` intact |
| AC-11 | Done | `test/plugin/ni-basic.ci`, `TestBGP50VRFScaleFootprint` | Single process per built-in BGP plugin; zero BGP plugins on static-only VRF |
| AC-18 | Done | `test/plugin/ni-bfd-clients.ci`, `test/interop/scenarios/ni-bgp-frr`, `TestMultiHopClientsInAVRFShareOneSession` | VRF-scoped BFD client loop and `RFC5882-4.4-1` proof |
| AC-19 | Done | `test/plugin/ni-basic.ci` | Live commit adds VRF peer without resetting existing peers |
| AC-20 | Done | `test/plugin/ni-basic.ci`, `TestDefaultOnlyKeyNamedInInstance` | Default-only plugins/families refused by operator path + `delete` fix |
| AC-21 | Done | `test/plugin/ni-basic.ci`, `TestLocalOriginASPerTable` | Per-table static redistribution evaluated under each VRF's local AS |
| AC-22 | Done | `test/plugin/ni-basic.ci`, `TestPrintedCommandNamesInstance` | Findings/fixes use `network instance <name>` form |
| AC-25 | Done | `test/plugin/ni-basic.ci`, `TestPerVRFRoutingDistanceOrdering` | Per-`(owner, distance)` buckets with 1s stagger only between distances |
| AC-26 | Done | `test/plugin/ni-basic.ci`, `TestGTSMRulesJudgeOneInstance` | Per-VRF `ze_gtsm` + `RTAX_HOPLIMIT` isolation (`RFC5082-3-4`) |
| AC-27 | Done | `test/plugin/ni-basic.ci`, `TestRestartMarkerServesEachSet`, `TestForwardingStatePerInstance` | `ZGR2` per-table R/F bits |
| AC-30 | Done | `test/plugin/ni-basic.ci` | Missing VRF device recreation or named refusal on commit |
| AC-32 | Done | `test/reload/ni-address-move.ci`, `test/plugin/ni-address-lost.ci`, `TestCommitThatTakesPeerAddressIsRefusedInItsInstance`, `TestPeerOfInstanceIsDormantWithoutItsAddress` | Commit local-IP refusal, move/rebind, runtime dormant recovery |
| AC-34 | Done | `test/plugin/ni-basic.ci`, `TestSingleProcessPluginsIsolateVRFs` | All single-process BGP plugins isolate VRFs |
| AC-37 | Done | `test/plugin/ni-basic.ci`, `TestCoppJudgesOneInstance` | Per-VRF CoPP neighbor terms (`iifname <vrf>`) sharing one limiter |
| AC-38 | Done | `test/plugin/ni-basic.ci` | Independent report-bus issues per `(source, instance, code, subject)` |
| AC-39 | Done | `test/plugin/ni-basic.ci`, `TestInstanceFormForEachVerb` | `create`/`update`/`monitor`/`delete`/`show`/`clear`/`request` VRF routing |
| AC-40 | Done | `test/plugin/ni-address-detection.ci`, `TestReactorReadsAddressesOfItsInstance` | Per-instance IPv6 DAD and owed-address listener wait |
| AC-41 | Done | `test/plugin/ni-basic.ci`, `TestAdmissionLookupServesEachConsumer` | Shared admission counter and per-table lookup |
| AC-42 | Done | `test/plugin/ni-basic.ci`, `TestLocalOriginASPerTable` | Removing VRF `bgp`/`local-as` clears that table's published origin AS |
| AC-43 | Done | `TestRefusedImportFixIsAccepted` | All-refused import fix prints `delete ... destination bgp` |
| AC-44 | Done | `test/plugin/ni-basic.ci`, `TestImportConnectedLoadsConnected` | `import connected` auto-loads `connected` via list-key `ConfigNeed` |
| AC-45 | Done | `TestCaptureFileNamesInstance` | Capture files named `bgp-<instance>-<peer>.jsonl` |
| AC-46 | Done | `TestASNotationRouterGlobalOnly` | Top-level `bgp as-notation` applies router-wide; VRF placement refused |
| AC-47 | Done | `TestDefaultInstanceKeepsItsBytes` | Non-VRF rules, routes, CLI output, errors byte-identical |
| AC-48 | Done | `TestGTSMLinkLocalPeersOfInstance` | `CAND2_PREROUTING_FILTER_DROP` isolates link-local VRF peers on real kernel |
| AC-49 | Done | Temporary table removed | Deleted as designed after Redistribution, BFD, GTSM, CoPP all landed |
| AC-50 | Done | `test/plugin/ni-basic.ci` | VRF-only BGP router handles restart, doctor, and graceful shutdown |
| AC-51 | Done | `test/plugin/ni-bgp-route-tables.ci`, `TestInjectWireRoutePerTable` | VRF-pinned external plugin refused from injecting into table 254 |
| AC-52 | Done | `TestPluginWithoutInstanceSupportRefused`, `TestFamilyWithoutInstanceMarkRefused` | Automatic refusal from registration metadata |
| AC-53 | Done | `TestMixedInstanceBGPOperationCoverage` | All changed `(root, network-instance)` sections decomposed cleanly |
| AC-54 | Done | `TestBGP50VRFScaleFootprint` | 50 VRFs verified with flat process/goroutine/RPKI/IRR footprint |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestNestedInstanceConfigDelivery`, `TestInstanceEngineAppliesAfterInterfaces` | Done | `internal/component/bgp/plugin/vrf_wiring_test.go`, `internal/component/plugin/server/` | Wiring & post-interface apply order |
| `TestSingleReactorIsolatesOverlappingVRFs`, `TestClientSessionFollowsInstance`, `TestCaptureFileNamesInstance`, `TestReactorReadsAddressesOfItsInstance`, `TestPeerOfInstanceIsDormantWithoutItsAddress`, `TestBGPMetricsNameTheInstance`, `TestLocalOriginASPerTable` | Done | `internal/component/bgp/reactor/vrf_reactor_test.go` | Single-Reactor VRF isolation & lifecycle |
| `TestSingleProcessPluginsIsolateVRFs`, `TestRPKISharesCacheAcrossVRFs`, `TestIRRSharesDatasetsAndInterestKeyAcrossVRFs` | Done | `internal/component/bgp/plugins/rs/vrf_isolation_test.go`, `rpki/vrf_shared_cache_test.go`, `filter_irr/vrf_shared_datasets_test.go` | Single-process plugin isolation & shared caches |
| `TestBGPChecksRunForInstanceBlocks`, `TestPluginWithoutInstanceSupportRefused`, `TestFamilyWithoutInstanceMarkRefused`, `TestCommitThatTakesPeerAddressIsRefusedInItsInstance` | Done | `internal/component/bgp/config/instance_validate_test.go`, `local_address_removed_test.go` | Per-VRF validation & local-IP removal |
| `TestDefaultOnlyKeyNamedInInstance`, `TestASNotationRouterGlobalOnly`, `TestRefusedImportFixIsAccepted` | Done | `internal/component/config/parser_default_only_test.go`, `loader_redistribute_instance_test.go` | Parser & redistribute refusal fixes |
| `TestInjectWireRoutePerTable`, `TestRouteMetricsPerTable`, `TestDefaultInstanceKeepsItsBytes`, `TestInstanceFormForEachVerb`, `TestPrintedCommandNamesInstance` | Done | `internal/component/plugin/server/vrf_wire_contract_test.go`, `default_instance_bytes_test.go`, `instance_command_test.go`, `cmd/peer/vrf_verbs_test.go` | Wire contract, CLI forms, default parity |
| `TestDisturbedAddressStaysInItsInstance`, `TestMixedInstanceBGPOperationCoverage`, `TestPerVRFRoutingDistanceOrdering` | Done | `internal/component/config/transaction/vrf_transaction_test.go` | Transaction isolation & Phase 5b buckets |
| `TestReplayTargetsPeerOfInstance`, `TestAdmissionLookupServesEachConsumer`, `TestImportConnectedLoadsConnected` | Done | `internal/plugins/redistribute/vrf_bgp_redistribute_test.go`, `internal/plugins/connected/import_connected_test.go` | Per-table redistribution & `import connected` |
| `TestGTSMRulesJudgeOneInstance`, `TestGTSMLinkLocalPeersOfInstance`, `TestCoppJudgesOneInstance` | Done | `internal/component/gtsm/vrf_gtsm_test.go`, `internal/plugins/copp/vrf_copp_test.go` | Kernel security chains |
| `TestRestartMarkerServesEachSet`, `TestForwardingStatePerInstance`, `TestMultiHopClientsInAVRFShareOneSession` | Done | `internal/component/config/storage/restart_record_test.go`, `internal/component/iface/instance_startup_state_test.go`, `internal/component/bgp/reactor/rfc5882_vrf_bfd_test.go` | `ZGR2` + RFC 4724/5882 proofs |
| `TestBGP50VRFScaleFootprint`, `TestDialAndListenDistinctMD5KeysAcrossVRFs` | Done | `internal/component/bgp/plugin/vrf_scale_test.go`, `internal/core/network/` | 50-VRF footprint + Linux TCP-MD5 |
| `test/plugin/ni-basic.ci`, `ni-bgp-route-tables.ci`, `ni-address-detection.ci`, `ni-address-lost.ci`, `ni-bfd-clients.ci`, `test/reload/ni-address-move.ci` | Done | `test/plugin/`, `test/reload/` | Promoted in `bb48df0b52`; all 6 PASS on Linux 7.4 |
| `ni-bgp-frr` | Done | `test/interop/scenarios/ni-bgp-frr/`, `internal/le/interoplab/bgp/check_ni_bgp.go` | PASS (`INTEROP_EXIT=0`, 7/7 assertions vs FRR 10.7.1) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| Core & registry (`internal/core/family`, `network`, `vrfnet`, `rib/policy`, `opid`, `report`) | Done | Landed across `111277f068..3bff0ad888` |
| Plugin wire/RPC/SDK/server/process (`pkg/plugin/rpc`, `sdk`, `internal/core/ipc/yang`, `internal/component/plugin/{registry,server,process}`) | Done | Landed across `111277f068`, `d73dbdb215`, `4002691029` |
| Config, storage `ZGR2`, transactions, doctor, kernelcap | Done | Landed across `0e10f94624`, `4002691029`, `37700fbd4a` |
| BGP reactor, config, plugin wiring, and all VRF-aware BGP plugins | Done | Landed across `d73dbdb215..8f732d7b14` |
| Security & service integration (`gtsm`, `copp`, `redistribute`, `connected`, `bfd`, `iface`) | Done | Landed across `4d62f58a7d..3bff0ad888` |
| Tests, interop, docs, comparison & closure files | Done | Landed in `e32a49eb61`, `e490dcb3e1`, `002d526bb3`, `bb48df0b52`, plus Commit A closure files |

### Audit Summary
- **Total items:** 7 Task areas, 39 ACs, 30 TDD unit suites + 6 `.ci` suites + 1 interop scenario, 5 subsystem groups
- **Done:** 100% of active scope (with `TestPendingPartsOfInstanceBGP` removed as planned per AC-49)
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 2 planned adaptations (`CAND2_PREROUTING_FILTER_DROP` chosen by Phase 2 experiment; AC-49 temporary table deleted on completion)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Single-process multi-VRF BGP `Reactor` isolating overlapping VRFs on Linux | Functional & Interop | `test/plugin/ni-basic.ci` PASS (121.0s, Linux 7.4); `ni-bgp-frr` PASS (`INTEROP_EXIT=0`, 7/7 assertions vs FRR 10.7.1 including overlapping `192.0.2.2` MD5 + `10.0.0.0/8` distinct next hops in tables 1001/1002 and zero `main` leak); `TestDialAndListenDistinctMD5KeysAcrossVRFs` PASS (`-race`, Linux 7.4) |
| Option B2 single-process BGP plugins (`bgp-rib`, `bgp-rpki`, `bgp-filter-irr`, `adj-rib-in`, `rs`, `rr`, `gr`, `role`, capabilities) scaling to 50 VRFs | Benchmark / Scale Unit | `TestBGP50VRFScaleFootprint` (`internal/component/bgp/plugin/vrf_scale_test.go`, `TestBGP50VRFScaleFootprint`) PASS (`-race`, Linux 7.4) asserting constant built-in BGP plugin process count, bounded goroutines, single `ROACache`/`aSPACache`, and single IRR dataset + interest key |
| Mandatory `table-id` on `route-metrics` & `inject-wire-route` with fail-closed isolation | Functional & Unit | `test/plugin/ni-bgp-route-tables.ci` PASS (17.2s, Linux 7.4); `TestInjectWireRoutePerTable`, `TestRouteMetricsPerTable` |
| Kernel protection & liveness per VRF (GTSM, CoPP, BFD, local-address lifecycle, `ZGR2` GR) | Functional, Unit & RFC | `test/plugin/ni-address-detection.ci` PASS (13.7s), `test/plugin/ni-address-lost.ci` PASS (21.1s), `test/reload/ni-address-move.ci` PASS (21.4s), `test/plugin/ni-bfd-clients.ci` PASS 3/3 runs at `8f732d7b14` (38.1s, 31.2s, 31.1s); `TestGTSMRulesJudgeOneInstance`, `TestGTSMLinkLocalPeersOfInstance`, `TestCoppJudgesOneInstance`; `RFC5882-4.4-1` (`partial` audit at `standards/rfc/audit/rfc5882/RFC5882-4.4-1.json`) and 4 `RFC9774-3-1` mutant records (`038b8bc852`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| — | All in-scope `4e-2` work is complete across `111277f068..bb48df0b52`; VPN/EVPN PE families and cross-VRF route leaking are separate phases by design | `plan/post-release/features/spec-vrf-8b-l3vpn-pe.md`, `plan/post-release/features/spec-vrf-6-redistribution.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-4e-2-bgp-vrf-engine-f17d96d4-2294-4771-89a6-1ab7dfb881e9.md` |
| `./le spec review check` | `clean` (`530 code files, clean, hashes match`) |
| Rounds | 1 |
| Reviewer lenses used | Inline `/ze-review` + `/ze-review-spec` across `111277f068..bb48df0b52` and Commit A edits (logic+wiring, security+VRF-isolation, `ze-go-style`, Design documents departures, documentation & public pages, repo/weakened checks) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | 19 clean docs carried stale pre-`4e-2` anchor names (`*InInstance`, `outboundSnapshotForKey`, `parseRejectASNConfigByInstance`, `renderIRRStatusInInstance`, etc.) | 19 `docs/` files listed in Documentation Updates | Updated source anchors in Commit A (`./le doc check all` clean across all Commit A docs; concurrent dirty `docs/architecture/core-design.md` `sendRouteRefreshContext` anchor left untouched) |
| repo-1 | ISSUE | `numberparse-allowlist.txt` retained deleted `loader_redistribute.go` and omitted `bgp_blocks.go`, `rib_inject.go`, `rib_vrf_runtime.go` `table-id` parsers | `internal/le/repo/numberparse-allowlist.txt` | Updated allowlist entries in Commit A (`./le repo check` clean on all `4e-2` files) |
| site-1 | ISSUE | `website/compare/bgp.md`, `website/data/comparisons/{bgp,nos}.json`, and `features/network-instance.md` lagged `4e-2` VRF BGP status and promoted `.ci` tests | `website/compare/bgp.md`, `website/data/comparisons/{bgp,nos}.json`, `features/network-instance.md` | Updated comparison prose/cells, feature test list, and added `website/changes/fragments/vrf-4e-2-bgp-vrf-engine.md` in Commit A |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/ni-basic.ci` | Yes | Verified on disk (lines 1-120 inspected; PASS 121.0s on Linux 7.4) |
| `test/plugin/ni-bgp-route-tables.ci` | Yes | Verified on disk (lines 1-120 inspected; PASS 17.2s on Linux 7.4) |
| `test/plugin/ni-address-detection.ci` | Yes | Verified on disk (lines 1-80 inspected; PASS 13.7s on Linux 7.4) |
| `test/plugin/ni-address-lost.ci` | Yes | Verified on disk (lines 1-80 inspected; PASS 21.1s on Linux 7.4) |
| `test/plugin/ni-bfd-clients.ci` | Yes | Verified on disk (lines 1-80 inspected; PASS 3/3 on Linux 7.4) |
| `test/reload/ni-address-move.ci` | Yes | Verified on disk (lines 1-80 inspected; PASS 21.4s on Linux 7.4) |
| `test/interop/scenarios/ni-bgp-frr/{ze.conf,frr.conf}` & `internal/le/interoplab/bgp/check_ni_bgp.go` | Yes | Verified on disk (`ni-bgp-frr` `INTEROP_EXIT=0`) |
| `website/changes/fragments/vrf-4e-2-bgp-vrf-engine.md` | Yes | Created in Commit A (`spec: vrf-4e-2-bgp-vrf-engine`, `feature: network-instance`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1..AC-40, AC-50..AC-53 | Full VRF BGP isolation, `table-id` RPC enforcement, local-address lifecycle, DAD wait, BFD, GTSM, CoPP, CLI, metrics, `ZGR2`, mixed-instance ops | Direct `rg` confirmed every TDD unit test symbol in `internal/`; all 6 promoted `.ci` tests & `ni-bgp-frr` PASS on Linux 7.4 |
| AC-41..AC-48, AC-54 | Per-table redistribution/origin AS, `import connected` auto-load, capture naming, router-global `as-notation`, default-byte parity, link-local GTSM (`CAND2_PREROUTING_FILTER_DROP`), 50-VRF scale | `rg` confirmed `TestAdmissionLookupServesEachConsumer`, `TestLocalOriginASPerTable`, `TestImportConnectedLoadsConnected`, `TestCaptureFileNamesInstance`, `TestASNotationRouterGlobalOnly`, `TestDefaultInstanceKeepsItsBytes`, `TestGTSMLinkLocalPeersOfInstance`, `TestBGP50VRFScaleFootprint` (`vrf_scale_test.go`, `TestBGP50VRFScaleFootprint`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `network { instance red/blue { bgp { ... } } }` | `test/plugin/ni-basic.ci` | Read `.ci` (verified two VRFs with identical neighbor/local/prefix, CLI, GTSM, CoPP, redistribution, GR, single-process invariant) |
| External `inject-wire-route` & `route-metrics` with `table-id` | `test/plugin/ni-bgp-route-tables.ci` | Read `.ci` (verified per-table route isolation and cross-VRF table 254 refusal) |
| Commit moving/deleting bound local IP in VRF | `test/reload/ni-address-move.ci` | Read `.ci` (verified commit refusal and move sequencing) |
| Runtime `ip address del` & restore on VRF | `test/plugin/ni-address-lost.ci` | Read `.ci` (verified dormant recovery on address return) |
| Startup with IPv6 DAD running in VRF | `test/plugin/ni-address-detection.ci` | Read `.ci` (verified per-instance listener wait until DAD clears) |
| BFD liveness for peer inside a VRF | `test/plugin/ni-bfd-clients.ci` | Read `.ci` (verified BFD client teardown isolation) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | Confirmed | `4e-1` closed in `c5ae557255` delivering `ConfigSection.NetworkInstance`, wire carriers, `DirectBridge`, `DeliveryGraph`, YANG groupings, `bus endpoint` pinning |
| A-2 | Confirmed | `internal/core/network/md5_vrf_linux.go` binds `TCP_MD5SIG` (`l3index=0`) on dedicated per-VRF `SO_BINDTODEVICE` sockets; `TestDialAndListenDistinctMD5KeysAcrossVRFs` + `ni-bgp-frr` PASS |
| A-3 | Confirmed | Phase 2 experiment selected `CAND2_PREROUTING_FILTER_DROP`; `internal/component/gtsm/instance.go` + `TestGTSMLinkLocalPeersOfInstance` verified |
| A-4 | Confirmed | `TestForwardingStatePerInstance` (`internal/component/iface/instance_startup_state_test.go`, `TestForwardingStatePerInstance`) + `ni-bgp-frr` `ZGR2` PASS |
| A-5 | Confirmed | List-key `ConfigNeed` added for `import connected`; `TestImportConnectedLoadsConnected` (`internal/plugins/connected/import_connected_test.go`, `TestImportConnectedLoadsConnected`) + `ni-basic.ci` PASS |
| A-6 | Confirmed | Single shared `ROACache`/`aSPACache`/RTR sessions verified by `TestRPKISharesCacheAcrossVRFs` & `TestBGP50VRFScaleFootprint` |
| A-7 | Confirmed | Single `Reactor` clears `PublishLocalOriginAS(tableID, 0)` and replays table; `TestLocalOriginASPerTable` (`vrf_reactor_test.go` and `rpki_table_test.go`, `TestLocalOriginASPerTable`) PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Architecture docs & guides (`19` repaired anchors + `docs/architecture/web-interface.md` + `e490dcb3e1` docs) | `./le doc check all` clean across all Commit A docs (`docs/guide/vrrp.md`, `bgp-peering.md`, `gtsm.md`, `peer-lifecycle.md`, `metrics.md`, etc.); `docs/architecture/web-interface.md` `serverStreamCommand` section directly verified | Yes |
| Public comparison & feature pages (`website/compare/bgp.md`, `website/data/comparisons/{bgp,nos}.json`, `features/network-instance.md`) | Read `website/compare/bgp.md`, `website/data/comparisons/bgp.json`, `website/data/comparisons/nos.json`, `features/network-instance.md`; all updated in Commit A | Yes |
| Unchanged owed pages (`checked:` in news fragment) | Directly verified `docs/guide/{policy-routing,graceful-restart,monitoring}.md`, `website/guides/index.md`, `website/use-cases/{as112,flowspec-injection,igp-edge,route-server,transit-edge-rpki}/index.md`, `website/developers/index.md`, and `website/project/first-release/index.html` remain accurate | Yes |
| RFC proof ledger (`RFC5882-4.4-1`, `RFC5082-3-4`, `RFC4724-4.1-4`, `RFC4724-4.2-6`, `RFC9774-3-1`) | `./le rfc check` verified zero discrimination errors across all `4e-2` commits and zero stale/shifted errors on `RFC5882-4.4-1`, `RFC5082-3-4`, `RFC4724-4.1-4`, `RFC4724-4.2-6`, and `RFC9774-3-1`; 15 `gr` verdicts in `rfc4724`/`rfc9494` independently re-judged (`RFC4724-4-2` `weak` on pre-existing outbound-NOTIFICATION gap; other 14 `enforced`; zero `0dc0ccfc7c` defects), and 28 shifted verdicts resealed (`rfc1997`, `rfc5082`, `rfc4271`) in Commit A | Yes |

## Core Insight
- Keying one multi-VRF `Reactor`, one `bgp-rib` (`map[string]*RIBManager` over shared `attrpool`), one `bgp-rpki` (`ROACache`/`aSPACache`), and one `bgp-filter-irr` (`datasets` + single `statestore` key) by network instance preserves full control-plane, forwarding, security, and restart isolation across overlapping VRFs with constant ~13-process overhead at 50 VRFs while unlocking zero-copy Phase 8b L3VPN/EVPN Route-Target import/export.
