# Spec: vrf-4e-2-bgp-vrf-engine -- Multi-VRF BGP engine, VRF-scoped BGP plugins, and operator BGP-in-VRF

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). Child 4e-2 implements the Option B2 single-process multi-VRF BGP engine, VRF-scoped BGP plugins, and all operator-facing BGP-in-VRF features after `spec-vrf-4e-1-bgp-vrf-foundation.md`. |
| RFC gaps | - |
| Depends | spec-vrf-4e-1-bgp-vrf-foundation.md, spec-bgp-local-address-lifecycle, spec-vrf-4d-bfd.md |
| Phase | 4e-2 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4e-2 of `plan/post-release/features/spec-vrf-4-protocols-and-services.md` ("the parent"), re-architected onto **Option B2** per Thomas's 2026-12-25 ruling (`plan/records/ruling-vrf-single-process-protocols.md`). It builds directly on `spec-vrf-4e-1-bgp-vrf-foundation.md` ("4e-1", which delivers the VRF-aware wire contract, `DirectBridge`, `DeliveryGraph`, `CapabilityInjector`, `FilterInsertions`, `Claims`, `report`, BGP YANG groupings, and `bus endpoint <name> { network-instance <vrf>; }` for unmodified external plugins), `spec-bgp-local-address-lifecycle` ("the lifecycle spec"), and `spec-vrf-4d-bfd.md` ("4d").

When an operator configures `network { instance red { bgp { ... } } }`, BGP runs inside `red` using `red`'s Linux VRF device, routing table, interfaces, and addresses, alongside the default instance and any other named network instances. Two instances can configure the exact same neighbor IP, local IP, and prefixes with zero cross-leakage.

Under Option B2, Ze runs **one VRF-aware process per built-in BGP plugin across all VRFs** rather than spawning per-VRF plugin copies:
- One `bgp` process hosts one multi-VRF `Reactor` managing peers and listeners keyed by `(network-instance, addr)`, with per-instance BGP configuration, shared netlink watches, shared caches/pools, and a single metrics loop.
- One `bgp-rib` process holds per-instance `RIBManager` state (wired to `locrib.Table(tableID)` / `routeinstall.NewForTable`) over shared `attrpool` shards and one compaction scheduler, positioning `bgp-rib` for direct in-memory RFC 4364 L3VPN and EVPN Route-Target import/export in Phase 8b.
- One `bgp-rpki` process shares one `ROACache`, one `aSPACache`, and one RTR session group across all VRFs while keying validation trackers, delivered updates, retention verdicts, and per-peer policy actions by instance — avoiding 2.5–15 GiB of VRP duplication at PE scale.
- One `bgp-filter-irr` process shares one compiled dataset cache, one `storeReader`, and one `statestore` interest key (`meta/irr-interest/bgp-filter-irr`) across all VRFs while keying per-VRF policies, commit windows, dynamic members, re-admission state, and peer waits by instance.
- One process each for `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community`, and the lightweight capability plugins (`bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh`) maintains clean per-VRF state driven by `ConfigSection.NetworkInstance`.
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
| `rfc8538.md`, `rfc9494.md` | Graceful Restart with NOTIFICATION and LLGR inside the single `bgp-gr` process per instance |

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
- [ ] `internal/component/bgp/plugins/hostname/hostname.go`, `internal/component/bgp/plugins/softver/softver.go`, `internal/component/bgp/plugins/llnh/llnh.go`, `internal/component/bgp/plugins/route_refresh/route_refresh.go` - Lightweight capability plugins reading top-level `bgp` sections only.
- [ ] `internal/component/config/transaction/solver.go`, `internal/component/config/transaction/orchestrator.go` - `RoutingPriorities` is keyed by `instancekey.Key` (participant owner, not `(owner, op.NetworkInstance)`); `checkOperationRootCoverage` checks `(root, network-instance)` per participant, so a single `bgp` participant with diffs in two instances must emit covering operations for every changed instance (or coarse-apply none).
- [ ] `internal/component/plugin/server/routing_activate.go` - `routing-activate` carries no `network-instance` field and resolves one routing distance per process.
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
| BGP YANG groupings & VRF wire contract | `spec-vrf-4e-1-bgp-vrf-foundation.md` | Provides reusable BGP YANG groupings, `network-instance` on RPCs/`DirectBridge`/`StructuredEvent`/`CapabilityInjector`/`FilterInsertions`/`Claims`/`report`, and `bus endpoint` VRF binding | Extends: 4e-2 augments `/network/instance` using 4e-1 groupings and consumes every VRF-tagged contract |
| Walk over per-instance blocks | `internal/component/config/loader_redistribute.go`, `redistributeBlocks` | Iterates top-level and per-instance blocks with path, table, and interfaces | Extends: generalized in `internal/component/config` so BGP checks, doctor checks, `kernelcap`, `gtsm`, and `copp` share one walk |
| Local-address removal check & dormant peers | `internal/component/bgp/config/local_address_removed.go`, `verifyLocalAddressKept`; `networkinstance.AddressesOf` | Refuses commits removing a BGP peer's local address in the default instance; makes peers dormant on runtime loss | Extends: judges each instance's BGP block against that instance's addresses; probes bind on the VRF device |
| Per-table origin AS | `internal/core/rib/policy/rpki.go`, `PublishLocalOriginAS` | Stores one local origin AS per routing table; `0` clears | Extends: single `Reactor` publishes/clears per-instance table AS on start, reload, and instance removal |
| Per-table redistribution replay | `internal/plugins/redistribute/replay.go`, `replayCoordinator` | Keys replay state by `(table, peer)` but currently passes main table | Extends: passes the instance's table ID from VRF-tagged peer state events |
| List-key `ConfigNeed` | `internal/component/plugin/registry/config_need.go`, `ConfigNeed` | Pulls optional provider when a config leaf/leaf-list holds `Value` | Extends: matches list keys when the path ends at a YANG list so `import connected` pulls `connected` |
| Instance-first CLI dispatch | `internal/component/command/instance_line.go`, `SplitInstance`; `CommandDecl.Instance` | Parses `<verb> network instance <name> ...` and passes `instance` to handlers | Extends: BGP verbs (including streaming `monitor`, `create`, `update`, `delete`) declare `Instance: true` |
| Operation decomposition & routing solver | `internal/component/config/transaction/solver.go`, `orchestrator.go`; `internal/component/plugin/server/routing_activate.go` | Decomposes `bgp` and `interface` ops, checks root coverage, orders Phase 5b by `rib distance` | Extends: `ResourceRef.NetworkInstance`, instance-prefixed op IDs, mixed-instance coverage guard handling, and per-VRF `(owner, op.NetworkInstance)` routing distance + optional `network-instance` on `routing-activate` |
| Restart record | `internal/component/config/storage/restart_record.go` | 4096-byte atomic file (`ZGR1`) storing one restart expiry | Extends: `ZGR2` layout storing router restart time plus 2 bytes per routing table inside the same 4096 bytes |

## Design documents

<!-- Skeleton seed: run `./le spec design documents spec plan/post-release/features/spec-vrf-4e-2-bgp-vrf-engine.md` when moving to `design` to derive and verify every decision row. -->

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/plugin` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | Implements Option B2 directly: one multi-VRF BGP `Reactor`, one `bgp-rib` with per-VRF `RIBManager`, shared RPKI/IRR caches, and one process per built-in BGP plugin |
| `docs/architecture/bgp/interface-event-reactions.md` | The decisions | `internal/component/bgp` | "**The read covers the default network instance.**" | departs | One shared kernel address + neighbor watch reads per-instance address/neighbor views for every active VRF in the single `Reactor` |
| `docs/architecture/gtsm.md` | Entry point and data-plane registration | `internal/component/gtsm` | "One reactor at a time publishes, because the kernel state belongs to the process." | departs | Single `Reactor` publishes per-instance GTSM slices to one GTSM publisher; `ze_gtsm` orders named-instance rules ahead of VRF-accept and default-instance rules |
| `docs/architecture/config/apply-ordering.md` | A change of the network instances | `internal/component/iface` | "An address in a named instance is no address of the default one, so its two operations have" | departs | Named-instance address operations declare `ResourceRef` with `NetworkInstance` so disturbed-address ordering protects BGP peers in that VRF |
| `docs/architecture/config/apply-ordering.md` | Management and routing | `internal/component/config` | "in Phase 5a and sort routing protocol groups in Phase 5b by ascending" | departs | Solver keys Phase 5b routing groups by `(owner, op.NetworkInstance)` so one `bgp` process can apply eBGP VRFs at `rib distance ebgp` and iBGP VRFs at `rib distance ibgp` |
| `docs/architecture/forked-route-install.md` | Scope | `internal/component/plugin` | "The metrics answer for the main table alone: a prospective entry that names" | departs | `route-metrics` and `inject-wire-route` require explicit `table-id` (254 or 1000..1999) |
| `docs/architecture/irr-owner.md` | Who may touch which key | `internal/component/bgp` | "`meta/irr-interest/bgp-filter-irr` alone (`RegisterPluginKeyInstance`)" | agrees | Under Option B2, the single `bgp-filter-irr` process keeps the single `meta/irr-interest/bgp-filter-irr` key holding the union of AS-SETs across all VRFs |
| `docs/architecture/storage-backends.md` | BGP graceful-restart permission | `internal/component/config` | "At startup BGP can use an unexpired permission once, after the owner durably" | agrees | `ZGR2` is prepared once and consumed once at startup, handing each instance in the single `Reactor` its own restart deadline |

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

**Search evidence:** Skeleton seed derived from `spec-vrf-4e-2-bgp-in-an-instance.md` and `spec-vrf-4-protocols-and-services.md` censuses; full re-grep over `internal/`, `pkg/`, `cmd/`, `test/`, and `docs/plugin-development/` for `route-metrics`, `inject-wire-route`, `RegisterRouteInjector`, `listener-ready`, `routing-activate`, `PrepareRestartMarker`, `ConsumeRestartMarker`, and `ResourceRef` is owed before moving from `skeleton` to `design`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `inject-wire-route` | writer | `pkg/plugin/sdk/sdk_engine.go`; `internal/component/bgp/plugins/bmp/bmp.go`; `internal/component/plugin/server/dispatch_registry.go` (`opInjectWireRoute`); test fixtures | `rpc.InjectWireRouteInput` currently lacks `table-id` | Add mandatory `table-id` (254 or 1000..1999); BMP writes 254 |
| `inject-wire-route` | reader | `pkg/plugin/rpc/bridge.go` (`RegisterRouteInjector`); `internal/component/bgp/plugins/rib/rib_inject.go` (`handleInjectWireRoute`) | Single process-wide injector today | Route to `RIBManager` for `table-id`; refuse absent, out-of-range, unauthorized, or unconfigured tables |
| `inject-wire-route` | writer outside repo | Third-party plugins documented in `docs/plugin-development/protocol.md` | Protocol page describes request | Update doc; refusal names missing `table-id` |
| `route-metrics` | writer | `pkg/plugin/sdk/sdk_engine.go`; `internal/component/bgp/plugins/rib/rib_remote.go`, `rib_next_hop.go` | Queries main table implicitly | Add mandatory `table-id` matching the querying `RIBManager`'s table |
| `route-metrics` | reader | `internal/component/plugin/server/dispatch_route_metrics.go` (`opRouteMetrics`) | Reads main table only | Look up requested `table-id` in `locrib.Table(tableID)`; refuse absent or out-of-range table |
| `ze-plugin-engine.yang` | writer / reader | `internal/core/ipc/yang/ze-plugin-engine.yang` and generated `compiled.go` | Defines `route-metrics` and `inject-wire-route` | Add mandatory `table-id` leaf (254, 1000..1999) and regenerate |
| `ResourceRef` & `ConfigOperation` | writer / reader | `internal/component/iface/instance_operation.go`, `internal/component/bgp/plugin/operation.go`, `internal/component/config/transaction/depgraph.go` (`resourceIdentity`), `operation.go` (`DisturbedAddresses`) | `ResourceRef` lacks `NetworkInstance` | Add `NetworkInstance` (omitted for default) to `ResourceRef`, instance-prefix op IDs, compare `(instance, id)` in `depgraph.go` and `DisturbedAddresses` |
| `routing-activate` | writer / reader | `internal/component/plugin/server/routing_activate.go`, `pkg/plugin/rpc/types.go`, `pkg/plugin/sdk/` | Carries no `network-instance` today | Add optional `network-instance` (`omitempty`, absent = default/all) so `bgp` can activate eBGP vs iBGP VRFs at their own `rib distance` step |
| `(bgp, listener-ready)` | writer / reader | `internal/component/bgp/reactor/reactor_iface.go`, `internal/component/bgp/plugin/operation.go`, `internal/component/config/transaction/gateway.go` | No instance field today | Add `network-instance` (`omitempty`); operation settlement matches instance and address |
| Restart record (`ZGR2`) | writer / reader | `internal/component/config/storage/restart_record.go` (`encode`, `readRestartRecord`) | 4096-byte `ZGR1` holds single expiry | Bump to `ZGR2`: timestamp + 2 bytes per table in same 4096 bytes; unknown version logs and cold-starts |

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
| `bgp-rpki` | **ONE `ROACache`**, **ONE `aSPACache`**, **ONE RTR session group** (`sessions`, `groupStopCh`, `dataLease`), `pki` read root | `originTracker`, `aspaTracker`, `perPeerActions`, `delivered`, `retentionVerdicts`, per-VRF origin/ASPA policy actions | Prevents 2.5–15 GiB VRP duplication across 50–200 VRFs; ROA/ASPA change callbacks re-validate each instance's tracker independently |
| `bgp-filter-irr` | **ONE compiled `datasets` cache**, **ONE `storeReader`**, **ONE `statestore` key** (`meta/irr-interest/bgp-filter-irr`, union of all VRFs' AS-SET references) | `config`, `window`, `members`, `readmit`, `waits`, `snapshot` per instance | Eliminates N-way dataset recompilation and interest-key collisions |
| `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh` | Process, IPC connection | Stateless per-section extractors emitting `CapabilityDecl` tagged with each section's `NetworkInstance` | Zero per-VRF goroutines |

### 3. Phased opening and refusal gate

No operator can configure `network { instance <name> { bgp { ... } } }` until the YANG augment lands in the opening phase. Any sub-feature whose phase has not yet landed is refused by name at commit/validate from a single temporary refusal table, deleted once the final sub-feature phase lands (AC-49):

| Refused when block opens | Reason until its phase lands | Removed when |
|--------------------------|------------------------------|--------------|
| `redistribute` with `destination bgp` or `bgp` source in an instance | Per-table consumer and admission lookup not yet wired | Redistribution phase |
| `connection bfd` on a peer of an instance | BFD client request does not yet pass `network-instance` | BFD phase |
| `connection ttl max` on a peer of an instance | GTSM publisher and `ze_gtsm` VRF rules not yet wired | GTSM phase |
| `control-plane-protection` alongside an instance `bgp` block | CoPP would drop instance neighbors | CoPP phase |

### 4. One walk over BGP blocks and what runs in an instance

One shared helper in `internal/component/config` (generalizing `redistributeBlocks`) yields every BGP block — top-level first, then named instances sorted by name — with `(instance, tableID, memberIfaces, tree, operatorPath)`. Every BGP config verifier, BGP/plugin doctor check, `kernelcap/predicate.go`, `doctor/checks_listener.go`, `gtsm/doctor.go`, `copp`, and `config/infra` uses this walk so peer-uniqueness and overlap checks run per block and error messages print the exact operator path.

Feature admission inside a named instance follows parent choice C-1 (a) using registration metadata (no central allowlist/denylist):
- **Accepted:** `ipv4/unicast`, `ipv6/unicast`, static & dynamic peers, groups, TCP-MD5, `ttl`, timers, multipath, ADD-PATH, aggregates, unicast `update` blocks, filters, global `policy` references, communities, role, RPKI, IRR, route server, route reflection, AIGP, link-local next hop, hostname, software version, `pre-policy-rib` (choice D-2), graceful restart, and route refresh.
- **Refused by name:** Every family whose registration lacks the instance-capable mark (`l2vpn/evpn`, `ipv4/vpn`, etc.), `bmp`, `ls-export`, `epe`, `healthcheck`, `watchdog`, and any plugin (built-in or external) that is neither VRF-aware nor bound to that VRF via `bus { endpoint <name> { network-instance <vrf>; } }`.
- **Default-only key parser diagnostic:** Because YANG groupings do not carry other modules' `augment`s, only VRF-capable modules (`rib`, `adj_rib_in`, `filter_community`, `filter_irr`, `role`, `rpki`, `rs`, `gr`, `hostname`, `softver`, `llnh`) augment `/network/instance/*/bgp`. When the parser sees an unknown key under `network instance <name>`, it checks whether the same path without `network instance <name>` exists in the schema; if so, it emits the "runs in the default instance only" refusal with the `delete` fix rather than a misleading "unknown field" error.
- **`as-notation`:** Accepted in any `bgp` block; two blocks specifying different values are refused naming both paths (choice D-1).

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
  - **Coverage guard fix (`checkOperationRootCoverage`):** Because one `bgp` process owns both `bgp` and `network/instance/*/bgp`, a mixed-instance commit (e.g., editing a peer in `red` while removing `blue`'s whole `bgp` block or editing `default` alongside `red`) must emit covering operations for every changed `(root, network-instance)` section owned by `bgp` — including instance-level add/remove/reconcile operations — so `checkOperationRootCoverage` never rejects valid mixed-instance commits and never silently drops an unapplied instance diff.
- **Per-VRF eBGP/iBGP `rib distance` ordering (`solver.go` & `routing-activate`):**
  - `solver.go` keys Phase 5b routing groups by `(owner, op.NetworkInstance)` instead of `owner` alone, resolving each instance's `rib distance` (`ebgp` vs `ibgp`) independently. Operations for VRFs sharing the same protocol and distance execute in one step with zero inter-VRF stagger; distinct `(distance, protocol)` steps stagger by 1 second as today.
  - `routing-activate` gains optional `network-instance` (`omitempty`) so boot/auto-load can activate eBGP VRFs at `rib distance ebgp` and iBGP VRFs at `rib distance ibgp` within the single `bgp` process without waiting N seconds across N VRFs of the same class.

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
| A-1 | `4e-1` delivers `ConfigSection.NetworkInstance`, VRF-tagged `DirectBridge`/`StructuredEvent`/`CapabilityInjector`/`FilterInsertions`/`Claims`/`report`, BGP YANG groupings, and `bus endpoint` VRF binding | `spec-vrf-4e-1-bgp-vrf-foundation.md`, `plan/records/ruling-vrf-single-process-protocols.md` | 4e-2 cannot compile or wire VRF dispatch | 4e-1 test suite + Phase 1 wiring tests | unvalidated |
| A-2 | Linux kernel keeps TCP-MD5 keys scoped per VRF-device-bound listener so two VRFs can use different MD5 keys for the same peer IP | `docs/architecture/behavior/peer-lifecycle.md` and `docs/architecture/iface/management.md` | Commits must refuse differing MD5 keys for the same remote IP across VRFs | Phase 5 real-kernel MD5 test + `ni-bgp-frr` | unvalidated |
| A-3 | Linux nftables can distinguish two `fe80::1` link-local peers on two enslaved ports of one VRF via one of the 3 Phase 2 candidates | `docs/architecture/gtsm.md` notes input hook sees `iifname <vrf>` | Refuse `connection ttl max` on link-local peers in named instances by name | Phase 2 kernel namespace experiment | unvalidated |
| A-4 | Kernel routes in VRF tables `1000..1999` survive a Ze restart when the VRF device persists | Linux VRF table semantics | Per-instance Forwarding State bit stays 0 | `TestForwardingStatePerInstance`, AC-27 | unvalidated |
| A-5 | `import connected` without top-level `bgp` or `connected` block currently loads nothing | Read `internal/plugins/connected/register.go` and `internal/component/bgp/plugins/rib/register_connected_linux.go` | Skip adding the need and keep test as proof | `TestImportConnectedLoadsConnected` (written red first) | unvalidated |
| A-6 | Sharing one `ROACache`/`aSPACache` and one RTR session group across VRFs satisfies RFC 6811/8210 when cache servers are global or unified | `plan/records/ruling-vrf-single-process-protocols.md`, `internal/component/bgp/plugins/rpki/rpki.go` | Need per-VRF RTR cache groups if Thomas chooses per-VRF isolated RPKI feeds (Choice D-3) | Choice D-3 confirmation + RPKI unit/scale tests | unvalidated |
| A-7 | Existing `redistribute` replay path can re-evaluate routes for one table when `PublishLocalOriginAS(tableID, asn)` changes | `docs/guide/redistribution.md` | Add explicit per-table replay trigger | `TestLocalOriginASPerTable` | unvalidated |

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
| How is it reverted? | Phased commits on `main`; until the YANG augment opens in the opening phase, no operator can configure `bgp` in a VRF, and the default-instance byte-parity test guards non-VRF routers at every phase |
| Who else touches this path? | `spec-vrf-4e-1-bgp-vrf-foundation.md` (prerequisite), `spec-bgp-local-address-lifecycle` (`local_address_removed.go`), `spec-vrf-4d-bfd.md` (BFD client), and future `spec-vrf-8b-l3vpn-pe.md` (which builds directly on `bgp-rib`'s multi-VRF `map[instance]*RIBManager`) |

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
| AC-46 | `as-notation asdot` in `red` only, then conflicting value in `blue` or `default` | Single setting accepted router-wide; conflicting values refused naming both paths. Proof: `TestASNotationOfTwoBlocks` | Identical values across blocks accepted |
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
| `TestASNotationOfTwoBlocks`, `TestPendingPartsOfInstanceBGP` | AC-46, AC-49 | |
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

- `internal/component/bgp` - multi-VRF single `Reactor`, per-instance `instanceBGPConfig`, VRF-bound `vrffollow` sockets, shared address/neighbor watch, BGP config walk/refusals, local-address lifecycle per instance, per-instance operation decomposition, `bgp-rib` / `bgp-adj-rib-in` / `bgp-rs` / `bgp-rr` / `bgp-gr` / `bgp-role` / `bgp-filter-community` / `bgp-rpki` / `bgp-filter-irr` / `bgp-hostname` / `bgp-softver` / `bgp-llnh` / `bgp-route-refresh` multi-VRF state, CLI commands, `network_instance` metrics, and `ZGR2` consumption/preparation
- `internal/component/gtsm` - per-instance slices, VRF `ze_gtsm` rule ordering, per-table `RTAX_HOPLIMIT` host routes and sweeps, link-local experiment/handling, doctor checks
- `internal/plugins/copp` - `network/instance/*/bgp` `ConfigReads` and per-VRF CoPP chain ordering
- `internal/plugins/redistribute` - per-table BGP consumers, single shared admission lookup, VRF-tagged state events to `replayCoordinator`
- `internal/plugins/connected` - `import connected` list-key `ConfigNeed` declarations
- `internal/component/config` - shared per-instance block walk, default-only key parser diagnostic, refused-import fix path, `ResourceRef.NetworkInstance`, mixed-instance coverage guard, per-VRF `(owner, op.NetworkInstance)` routing priority in `solver.go`, and `ZGR2` restart record
- `internal/component/plugin` - `table-id` on `route-metrics` and `inject-wire-route`, per-instance disturbed addresses, optional `network-instance` on `routing-activate`, list-key `ConfigNeed` matching
- `internal/component/iface` - `NetworkInstance` on named-instance address operations, per-instance `AddressOwed`, VRF device found-vs-created reporting for GR F-bit
- `internal/component/doctor` - `network instance <name>` form in printed fixes
- `internal/component/kernelcap` - per-instance BGP block walk for kernel capability requirements
- `internal/core/network` - instance parameter on `InterfacePrefixes`, `InterfaceAddrs`, `AddressInDetection`, `AddressOwed`
- `internal/core/ipc` - mandatory `table-id` in `ze-plugin-engine.yang` and regenerated `compiled.go`
- `pkg/plugin` - `table-id` on `RouteMetrics` / `InjectWireRoute`, per-table route injector on `DirectBridge`, optional `network-instance` on `routing-activate`

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | Augment `/network/instance` with `bgp` using 4e-1 groupings across `internal/component/bgp/yang/` and VRF-capable plugin `yang/` dirs; `table-id` in `internal/core/ipc/yang/ze-plugin-engine.yang` |
| YANG validation constraints | Yes | `table-id` range (`254` or `1000..1999`) enforced in YANG; BGP groupings inherit existing native constraints |
| YANG custom validators | Yes | Single-walk BGP validators, family instance-mark check, default-only plugin check, `as-notation` conflict check, `verifyLocalAddressKept` per instance |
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
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec plan/post-release/features/spec-vrf-4e-2-bgp-vrf-engine.md` when entering `design` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update VRF examples in `docs/guide/network-instances.md` and `docs/features/interfaces.md` |

### Public Pages (BLOCKING when an operator sees the change)
<!-- Refine via `./le doc pages list path <dir>` and grep when advancing from `skeleton` to `design`. -->
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/bfd-liveness-detection.md` | Currently state BGP and BGP-BFD run in default instance only | Opening / BFD phases |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/network-instances.md`, `docs/guide/bgp-peering.md`, `docs/guide/redistribution.md`, `docs/guide/graceful-restart.md`, `docs/guide/firewall.md`, `docs/guide/monitoring.md`, `docs/features/interfaces.md` | List BGP as default-instance-only or omit `network_instance` metric label and VRF examples | Opening / feature phases |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/guides/index.md` (full grep owed in `design`) | Pending full search in `design` | Interop & docs phase |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `docs/comparison.md`, `website/compare/bgp.md`, `website/compare/nos.md` | BGP-in-VRF capability rows | Interop & docs phase |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | Pending grep in `design` | Synced from `docs/` at update report | wiki sync |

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

To be finalized with exact derived decision rows via `./le spec design documents` when advancing from `skeleton` to `design`. Known non-decision section departures: `docs/architecture/bgp/interface-event-reactions.md`, `docs/architecture/gtsm.md`, `docs/architecture/config/apply-ordering.md`, `docs/architecture/forked-route-install.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/route-selection.md`, `docs/architecture/config/syntax.md`, `docs/architecture/rib/unified-locrib.md`.

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| Parent C-1 | Which BGP features run in a VRF first? | (a) Unicast + filters + unicast plugins (recommended); (b) All BGP families; (c) Unicast without RPKI/IRR | Recommended (a) |
| Parent C-2 | Where is per-VRF redistribution configured? | (a) Inside `network { instance <name> { redistribute } }` (recommended, built in 4a); (b) Top level; (c) Inside each protocol | Recommended (a) |
| D-1 | Router-wide `bgp as-notation` inside a VRF | (a) Accepted in any `bgp` block, conflicting values across blocks refused naming both paths (recommended); (b) Refused in named instances | Recommended (a) |
| D-2 | Unicast plugins not named in parent's lists (`rr`, `aigp`, `llnh`, `hostname`, `softver`, `pre-policy-rib`) | (a) Supported in VRFs (recommended); (b) Refused until requested | Recommended (a) |
| D-3 | RPKI cache server reachability & sharing under Option B2 | (a) One shared `ROACache`/`aSPACache` and RTR session group across VRFs, connecting via default instance unless 4c `network-instance` leaf specifies another (recommended); (b) Isolated per-VRF RTR cache groups and VRP caches | Recommended (a) |

## Implementation Steps

Each phase is scoped to one coherent unit of work following TDD (write failing test → implement → pass). Exact phase splits will be locked during `design`.

1. **Phase 1: Wiring (MANDATORY FIRST)** — Register `network/instance/*/bgp` wildcard `ConfigRoots`/`ConfigReads` and `ConfigNeed` on `bgp` and every VRF-aware BGP plugin; create draft `.ci` files; verify `TestNestedInstanceConfigDelivery` and `TestInstanceEngineAppliesAfterInterfaces`.
2. **Phase 2: GTSM link-local-in-VRF Linux kernel experiment** — Run the isolated network-namespace experiment for A-3 (positive control + 3 candidates) and record kernel version, counters, and chosen mechanism in this spec and `docs/architecture/gtsm.md`.
3. **Phase 3: Single multi-VRF `Reactor` core & sockets** — Introduce `instanceBGPConfig`, composite `(instance, addr)` keys for peers/listeners/replacements/passwords/createdPeers/bindFailures, `vrffollow` device-bound listeners & dialers with MD5/GTSM re-application, link-local port scope, and instance capture filenames.
4. **Phase 4: Single-process VRF-scoped `bgp-rib` + `table-id` RPCs** — Convert `bgp-rib` to `map[instance]*RIBManager` over shared `attrpool` and single `runCompaction`, bound to `locrib.Table(tableID)` / `routeinstall.NewForTable(tableID)`; add mandatory `table-id` to `route-metrics` and `inject-wire-route` with per-table injector and authorization checks.
5. **Phase 5: Remaining single-process VRF-scoped BGP plugins** — Convert `bgp-adj-rib-in`, `bgp-rs`, `bgp-rr`, `bgp-gr`, `bgp-role`, `bgp-filter-community` to `map[instance]*state`; convert `bgp-rpki` to shared `ROACache`/`aSPACache`/RTR group + per-instance trackers/actions; convert `bgp-filter-irr` to shared `datasets`/`storeReader`/`meta/irr-interest/bgp-filter-irr` + per-instance policies/windows/members/readmit/waits; update `bgp-hostname`, `bgp-softver`, `bgp-llnh`, `bgp-route-refresh` for per-instance `CapabilityDecl`.
6. **Phase 6: Single BGP block walk & refusals by name** — Generalize per-instance BGP block walk in `internal/component/config`; migrate all BGP validators, doctor checks, `kernelcap`, `doctor/checks_listener.go`; add family instance-capable mark, default-only plugin refusal, default-only key parser diagnostic, router-ID check, and `as-notation` agreement check.
7. **Phase 7: Shared address/neighbor watch, disturbed addresses, local-address lifecycle & per-VRF `rib distance`** — Add instance argument to `network.InterfacePrefixes`/`InterfaceAddrs`/`AddressInDetection`/`AddressOwed`; fan out single Reactor watches per instance; add `ResourceRef.NetworkInstance`, instance-prefixed op IDs, mixed-instance `checkOperationRootCoverage` support, `(bgp, listener-ready)` instance field, `iface` instance address `ResourceRef`, per-instance `verifyLocalAddressKept` and VRF-bound dormant probe, `(owner, op.NetworkInstance)` routing groups in `solver.go`, and optional `network-instance` on `routing-activate`.
8. **Phase 8: CLI verbs, printed fixes, metrics, and reports** — Enable `Instance: true` across all BGP CLI verbs (including streaming `monitor`, `create`, `update`, `delete`), update printed fix commands, add `network_instance` label to all BGP/RIB/RPKI/filter metrics, and verify per-instance report-bus isolation.
9. **Phase 9: Open the YANG block** — Add `/network/instance/*/bgp` YANG augments (reusing 4e-1 groupings + VRF-capable plugin augments) and temporary pending-parts refusal table; promote `ni-basic.ci` (base cases), `ni-bgp-route-tables.ci`, `ni-address-move.ci`, `ni-address-lost.ci`, `ni-address-detection.ci`.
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
| Per-VRF `(owner, op.NetworkInstance)` Phase 5b routing groups in `solver.go` + optional `network-instance` on `routing-activate` | Process-only routing priority | Preserves distinct `rib distance ebgp` vs `rib distance ibgp` ordering across VRFs inside one `bgp` process without paying N-second stagger across VRFs of the same class |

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
