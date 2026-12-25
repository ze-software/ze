# Spec: vrf-4f-ospf-in-an-instance -- OSPFv2 and OSPFv3 run inside a named network instance

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ospf |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). This is child 4f of Phase 4: it runs OSPFv2 and OSPFv3 inside named network instances under the Option B2 single-process architecture (`plan/records/ruling-vrf-single-process-protocols.md`). |
| RFC gaps | - |
| Depends | spec-vrf-4a-instance-base-and-static (closed), spec-vrf-4d-bfd.md |
| Phase | 4f |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4f of `plan/post-release/features/spec-vrf-4-protocols-and-services.md` (referred to as "the parent"), updated to Thomas's 2026-12-25 Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`). Under Option B2, `ospf` stays a **single VRF-aware plugin process** serving the default instance and every configured named network instance — matching the proven 4a pattern in `internal/plugins/static/instance.go`. Consequently, 4f depends only on `4a` (closed) and `4d` (BFD VRF support), and has **no dependency on `4e-1`**.

An operator writes `network { instance <name> { ospf { ... } } }`. The single `ospf` plugin process stands up an isolated `vrfOSPF` engine set for that network instance — wrapping both its own RFC 6549 `instanceManager` (OSPFv2) and its own RFC 5838 `v6EngineSet` (OSPFv3) — bound to the instance's interfaces, addresses, Loc-RIB routing table, redistribution scope, BFD sessions, and Graceful Restart storage namespace. The default instance and each named instance can run OSPFv2 and OSPFv3 side by side, even with overlapping addresses, prefixes, areas, or RFC 6549 Instance IDs, with zero route or state leakage between instances.

### Operator's view

An operator configures OSPFv2 and OSPFv3 inside `red` alongside (or without) a top-level `ospf` block:

```text
interface {
    ethernet eth1 {
        unit 0 {
            ipv4 { address [ 192.0.2.1/24 ] }
            ipv6 { address [ 2001:db8:1::1/64 ] }
        }
    }
}
network {
    instance red {
        table 1001;
        interface [ eth1 ];
        static { route 198.51.100.0/24 { blackhole { } } }
        ospf {
            areas { area 0.0.0.0 { } }
            interfaces {
                interface eth1 {
                    area 0.0.0.0;
                    bfd { enabled true; }
                }
            }
            address-family {
                ipv6 {
                    areas { area 0.0.0.0 { } }
                    interfaces {
                        interface eth1 {
                            area 0.0.0.0;
                            bfd { enabled true; }
                        }
                    }
                }
            }
        }
        redistribute {
            destination ospf { import static; }
        }
    }
}
```

When `router-id` is omitted inside `red`, OSPF derives it from the interfaces of `red` alone (never from the default instance or another VRF). BFD on `eth1` automatically opens its session in `red` with no extra leaf on the OSPF interface.

Inspection and operational commands use the instance-first form from 4a:

```text
ze> show network instance red ospf neighbor
ze> show network instance red ospf ipv6 neighbor
ze> show network instance red ospf database
ze> show network instance red rib ospf
ze> clear network instance red ospf neighbor all
ze> request network instance red ospf graceful-restart
```

Bare `show ospf ...` / `clear ospf ...` / `request ospf ...` commands continue to answer for the default instance. Bare `show rib ospf` keeps listing routes with `table` naming the instance (`default` or `<name>`), while `show network instance red rib ospf` lists `red` alone.

### What Ze refuses

| The operator writes | Refusal (commit, reload, `ze config validate`) |
|---------------------|------------------------------------------------|
| `network { instance red { ospf { segment-routing { ... } } } }` (OSPFv2 or OSPFv3) | Names the full path and states that OSPF Segment Routing runs in the default instance only, with fix `delete <path>` (AC-28, P-11) |
| `network { instance red { ospf { opaque ... / router-address ... / traffic-engineering ... / ldp-sync ... } } }` | Names the full path and states that OSPF opaque consumers, Traffic Engineering, and LDP-IGP sync run in the default instance only, with fix `delete <path>` (P-11) |
| `network { instance red { ospf { interfaces { interface eth0 { area 0.0.0.0; } } } } }` where `eth0` is not a member of `red` | Refused by `InterfaceUse.InInstance`, naming the path, interface, and instance |
| `ospf { interfaces { interface eth1 { area 0.0.0.0; } } }` where `eth1` belongs to `red` | Refused as today by `InterfaceUse.Values` |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform contracts, process boundary, compile-tag (`ze_ospf`) rules, `statestore` persistence
  → Decision: Every plugin must work identically in-process and forked (`routeinstall.NewForTable`, SDK `StateGet`/`StatePut`, `issuequeue`, `OnExecuteInstanceCommand`).
  → Constraint: Core and `network-instance` never import `internal/plugins/ospf`; OSPF declares its own YANG augment and `registry.AddConfigNeed`.
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 single-process routing plugins
  → Decision: `ospf` runs as one VRF-aware process across all configured network instances; no `(instance, name)` plugin-host process duplication and no dependency on `4e-1`.
- [ ] `plan/post-release/features/spec-vrf-4-protocols-and-services.md` - Phase 4 contracts (`K-1`..`K-3`, `K-6`..`K-10`, `K-13`, `K-20`), proposals (`P-5`, `P-11`), and acceptance criteria (`AC-1`, `AC-10`, `AC-18`, `AC-21`, `AC-23`, `AC-25`, `AC-28`, `AC-30`)
  → Constraint: Each instance installs only into its own Loc-RIB table, redistributes only within its own table, reads only its own interfaces and address events, labels metrics with `network_instance`, and refuses Segment Routing / opaque consumers in named instances.
- [ ] `internal/plugins/ospf/README.md` - OSPF package layout and boundaries
- [ ] `docs/architecture/ospf/README.md` - OSPF architecture index
- [ ] `docs/architecture/ospf/ospf-4-component-config.md` - OSPF registration, `ConfigTx`, `OnRoutingActivate`, router-id derivation, `interface_addr`, stop drain, and logger wiring
  → Constraint: `deriveRouterID` today calls `iface.ListDefaultInstanceInterfaces()`; named instances must read only their own instance's interfaces.
- [ ] `docs/architecture/ospf/ospf-ext-12-multi-instance.md` - RFC 6549 OSPFv2 multi-instance (`instanceManager`)
  → Decision: RFC 6549 Instance ID is a wire demux field inside one VRF and is kept intact inside each `vrfOSPF`.
- [ ] `docs/architecture/ospf/ospf-ext-9-graceful-restart.md` - RFC 3623 / RFC 5187 Graceful Restart storage keys and restarter/helper lifecycle
  → Constraint: Per-VRF GR restart-fact keys must not collide across VRFs while `zefs.KeyOSPFAuthBootCount` remains router-global.
- [ ] `docs/architecture/ospf/ospf-10-as-external-asbr.md` - OSPF redistribution and `default-information originate` Loc-RIB watcher
  → Constraint: `hasNonOSPFDefault` and `watchDefaultRoute` today read `locrib.Default()`; named instances must inspect and watch `locrib.DefaultTables().Table(table)`.
- [ ] `docs/architecture/ospf/bfd-client.md` - OSPF single-hop BFD client lifecycle
  → Constraint: BFD session requests must pass the engine's `networkInstance` so `bfd` opens the session in the matching VRF loop (4d, AC-18).
- [ ] `docs/architecture/static-routes.md` - Proven 4a single-process multi-instance pattern (`ConfigRoots` with `*`, `AddConfigNeed`, `localInstanceStores`/`forkedInstanceStores`, `InterfaceUse.InInstance`, `OnExecuteInstanceCommand`)
- [ ] `docs/architecture/forked-route-install.md` - `routeinstall.NewForTable(ctx, client, table)` for forked plugins

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc2328.md` - OSPFv2 base protocol, Router ID selection, interface subnet matching, SPF, AS-External origination
- [ ] `standards/rfc/short/rfc5340.md` - OSPFv3 base protocol and link-local / global forwarding address selection
- [ ] `standards/rfc/short/rfc5838.md` - OSPFv3 multi-address-family support (`v6EngineSet`)
- [ ] `standards/rfc/short/rfc6549.md` - OSPFv2 multi-instance (`instanceManager`, preserved per VRF)
- [ ] `standards/rfc/short/rfc3623.md` - OSPFv2 Graceful Restart (per-VRF NVS restart-fact isolation)
- [ ] `standards/rfc/short/rfc5187.md` - OSPFv3 Graceful Restart (per-VRF NVS restart-fact isolation)
- [ ] `standards/rfc/short/rfc5881.md` - Single-hop BFD over IPv4/IPv6 inside a VRF
- [ ] `standards/rfc/short/rfc5882.md` - BFD client interaction (failure detector, not session driver)
- [ ] `standards/rfc/short/rfc7474.md` - OSPF cryptographic authentication boot count (stays router-global)

**Key insights:**
- `internal/plugins/static/instance.go` already implements the exact 4a single-process Option B2 plumbing (`instanceRoot = "network/instance/*/static"`, `registry.AddConfigNeed("network-instance", ...)`, `localInstanceStores`/`forkedInstanceStores`, `CommandDecl.Instance: true`, `OnExecuteInstanceCommand`). OSPF mirrors this directly.
- OSPF already runs multiple engines inside one process via `instanceManager` (OSPFv2 RFC 6549) and `v6EngineSet` (OSPFv3 RFC 5838), sharing one `loggerPtr`, `metricsPtr`, `eventBusPtr`, `issueQueue`, and `routeInstallPtr`. Wrapping `(instanceManager, v6EngineSet)` in `map[string]*vrfOSPF` fits the existing architecture cleanly without any plugin-host rewrite.
- `bfdapi.SessionRequest` carries `VRF string` (empty for default, named instance otherwise); `bfd_client.go` currently leaves it empty.
- `transport/transport.go` currently subscribes to `ifaceevents.EventAddrAdded` and `ifaceevents.EventAddrRemoved` (default instance only); named instances must subscribe to `instance-addr-added` / `instance-addr-removed` filtered by the instance's table ID (K-20, AC-23).
- `default.go` (`hasNonOSPFDefault`, `watchDefaultRoute`) and `spf_wiring.go` (`initSPF`) currently hardcode `locrib.Default()` and `routeinstall.New`; both must become table-scoped per `vrfOSPF`.
- `internal/component/iface/instance_members.go` currently exports `ListDefaultInstanceInterfaces()` only; a sibling `ListInstanceInterfaces(name string)` is needed for per-VRF Router ID derivation.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/ospf/register.go` - Registers `ospf` with `ConfigRoots: ["ospf"]`, process-wide `loggerPtr`/`eventBusPtr`/`metricsPtr`/`routeInstallPtr`, single `instanceManager` + `v6EngineSet`, single `configredist.ReregisterConsumer(redistTable, consumer)`, single `ospfredistribute.Source`, and `OnExecuteCommand` (no instance parameter).
- [ ] `internal/plugins/ospf/multi_instance.go` - `instanceManager` manages `map[uint8]*engine` for RFC 6549 Instance IDs within one OSPF instance; base engine 0 owns redistribution and default-route watching.
- [ ] `internal/plugins/ospf/register_multiaf.go` - `v6EngineSet` manages `map[addressFamily]*engine` for RFC 5838 OSPFv3 address families and shared IPsec dataplane state.
- [ ] `internal/plugins/ospf/config.go` - `systemRouterIDSource.Interfaces()` calls `iface.ListDefaultInstanceInterfaces()`. `parseOSPFConfig` parses only the top-level `"ospf"` section.
- [ ] `internal/plugins/ospf/config_transaction.go` - `parseOSPFTransactionSections` checks only `section.Root == "ospf"`, compiles one export chain, and validates SR against top-level sections.
- [ ] `internal/plugins/ospf/spf_wiring.go` - `initSPF()` calls `initSPFWithLocRIB(locrib.Default())`; forked path calls `routeinstall.New(runCtx, client)` (main table 254 only) and unconditionally wires `srFib` / `srInstaller` / `srAdj` / `srTILFAResolver`.
- [ ] `internal/plugins/ospf/default.go` - `hasNonOSPFDefault` and `watchDefaultRoute` read `locrib.Default()` directly.
- [ ] `internal/plugins/ospf/bfd_client.go` - `bfdRequestForNeighbor` and `bfdRequestForNeighborV6` construct `api.SessionRequest` without setting `VRF`. `checkBFDOptIns` walks only top-level `ospf`.
- [ ] `internal/plugins/ospf/gr.go` - `e.grStorageKey()` returns `"v4-<id>"` or `"v6-<af>"` under `zefs.KeyOSPFGRFact` (`meta/ospf/gr-fact-{instance}`), with no network-instance prefix.
- [ ] `internal/plugins/ospf/cmd_show.go` - Registers builtin proxy RPCs (`ze-ospf:show-*`, `ze-ospf:clear-*`, `ze-ospf:graceful-restart-prepare`, `ze-ospf:show-rib`) forwarding via `ForwardToPlugin`. None of `commandDecls()` sets `Instance: true`.
- [ ] `internal/plugins/ospf/show_rib_provider.go` - Answers `show rib ospf` from the single `instanceManager` and `v6EngineSet`, always reporting default table.
- [ ] `internal/plugins/ospf/register_interface_use.go` & `register_router_address.go` - Register `InterfaceUse` for default-instance `ospf` only (no `InInstance` callback).
- [ ] `internal/plugins/ospf/interface_addr.go` - Resolves per-interface IPv4/IPv6 addresses, mask, MTU, and ifindex via `ifcomp.Addresses` / `ifcomp.ListInterfaces`.
- [ ] `internal/plugins/ospf/transport/transport.go` & `v3/transport/transport.go` - Subscribe to default-instance `addr-added`/`addr-removed` and `iface.Subscribe` link events; no `vrffollow.Follower` for VRF device recreation.
- [ ] `internal/plugins/ospf/redistribute/source.go` & `redistribute.go` - `RegisterOSPFSources()` does not set `InstanceRoutes: true`; `emitDelta` hardcodes `Table: networkinstance.DefaultTableID` (254); `Source.current` and `Replay` track one table only.
- [ ] `internal/plugins/ospf/yang/ze-ospf-conf.yang` - Declares top-level `container ospf` only, with no `ze-network-instance-conf` import or augment.
- [ ] `internal/component/iface/instance_members.go` - Exports `ListDefaultInstanceInterfaces()` using `vrfnet.LinksInside`; has no `ListInstanceInterfaces(name)` helper yet.
- [ ] `internal/plugins/static/instance.go` & `register.go` & `register_interface_use.go` & `register_shapes.go` - Proven 4a single-process multi-instance pattern.

**Behavior to preserve:**
- A configuration without `network { instance ... { ospf } }` preserves identical packets, LSAs, timers, RFC 6549 multi-instance IDs, RFC 5838 multi-AF engines, Segment Routing, opaque consumers, TE, LDP-IGP sync, Graceful Restart storage keys (`meta/ospf/gr-fact-v4-0`, `meta/ospf/gr-fact-v6-ipv6-unicast`), and bare CLI commands.
- RFC 7474 `zefs.KeyOSPFAuthBootCount` stays router-global across all instances.
- All existing OSPF unit, functional, and interop tests continue to pass (with the `network_instance="default"` label added to OSPF Prometheus metrics per P-5).

**Behavior to change:**
- OSPF runs inside any configured `network { instance <name> { ospf { ... } } }` block within the single `ospf` plugin process, with full per-VRF isolation of engines, Loc-RIB tables, redistribution, BFD sessions, router-ID derivation, address-event tracking, GR restart facts, device-loss recovery, CLI commands, and metrics.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Wildcard config root & per-instance section delivery | `internal/plugins/static/instance.go` (`instanceRoot`), `internal/component/config/plugin_verify.go` (`ExtractConfigSubtree`) | Delivers one `sdk.ConfigSection` per network instance carrying `NetworkInstance`, `Table`, and `Interfaces` | Reused: `ospf` declares `ConfigRoots: ["ospf", "network/instance/*/ospf"]` and parses each delivered instance section |
| Order-independent config need | `internal/component/plugin/registry/config_need.go` (`AddConfigNeed`, `AnyEntry`, `AnyValue`) | Auto-loads a plugin only when an instance actually contains its block | Reused: `ospf` calls `registry.AddConfigNeed("network-instance", ...)` in `registerOSPF()` |
| Per-table Loc-RIB & forked route-install sink | `internal/core/rib/locrib/table_set.go` (`TableSet.Table`), `internal/core/rib/routeinstall/sink.go` (`NewForTable`), `internal/plugins/static/instance.go` (`localInstanceStores`, `forkedInstanceStores`) | Opens Loc-RIB table 254 or 1000..1999 in-process, or one RPC sink per table when forked | Reused: each `vrfOSPF` binds its engines' SPF installers and default-route watcher to its own table's Loc-RIB or forked sink |
| Per-VRF interface membership validation | `internal/core/networkinstance/interface_use.go` (`InterfaceUse.InInstance`) | Refuses at commit/validate any interface outside the instance that names it | Extends: `register_interface_use.go` populates `InInstance` for `network/instance/ospf/interfaces/interface/name` and all OSPFv3 AF interface lists |
| Instance-aware command dispatch | `pkg/plugin/sdk/sdk_callbacks.go` (`OnExecuteInstanceCommand`), `pkg/plugin/rpc/types.go` (`CommandDecl.Instance`), `internal/plugins/static/register_shapes.go` | Routes `<verb> network instance <name> <cmd>` with `sdk.CommandInstance{Name, TableID}` | Extends: `ospf` switches from `OnExecuteCommand` to `OnExecuteInstanceCommand`, marks OSPF commands `Instance: true`, and dispatches to the matching `vrfOSPF` |
| Table-keyed redistribution registry | `internal/component/config/redistribute/consumer.go` (`ReregisterConsumer`), `registry.go` (`RouteSource.InstanceRoutes`) | Keys redistribution consumers by `(table, name)` and filters `RouteChangeEntry.Table` per table | Extends: each `vrfOSPF` registers its own consumer on its table and emits/replays `Source` batches with `Table: table`; `RegisterOSPFSources` sets `InstanceRoutes: true` |
| VRF device follower | `internal/core/vrffollow/follower.go` (`NewFollower`, `Follower.Register`) | Notifies subscribers when a VRF device disappears or returns with a new ifindex | Reused: `ospf` registers one callback per named `vrfOSPF` to reopen its OSPFv2/OSPFv3 transports when the VRF device returns (AC-10) |
| VRF-aware BFD client API | `internal/component/bfd/api/events.go` (`SessionRequest.VRF`), `internal/plugins/ospf/bfd_client.go` | BFD opens single-hop sessions in the named VRF loop and preserves them across VRF device recreation (4d) | Extends: `bfdRequestForNeighbor` and `bfdRequestForNeighborV6` populate `SessionRequest.VRF` from the engine's `networkInstance` (AC-18) |
| RFC 6549 multi-instance & RFC 5838 multi-AF managers | `internal/plugins/ospf/multi_instance.go` (`instanceManager`), `register_multiaf.go` (`v6EngineSet`) | Manages multiple OSPFv2 Instance IDs and multiple OSPFv3 AF engines inside one process | Extends: wrapped per VRF inside `map[string]*vrfOSPF` so both extensions work inside every network instance |
| OSPF Graceful Restart state-store keys | `pkg/zefs/keys.go` (`KeyOSPFGRFact`), `internal/plugins/ospf/gr.go` (`grStorageKey`) | Persists per-engine restart facts under `meta/ospf/gr-fact-{instance}` | Extends: `grStorageKey()` namespaces named instances (`<vrf>-v4-<id>`, `<vrf>-v6-<af>`) while keeping default-instance keys unchanged |
| Default-instance interface listing | `internal/component/iface/instance_members.go` (`ListDefaultInstanceInterfaces`) | Returns interfaces outside any Ze VRF device | Extends: add sibling `ListInstanceInterfaces(name)` returning members of one named VRF for Router ID derivation |

## Design documents

<!-- Skeleton stage: run `./le spec design documents spec plan/post-release/features/spec-vrf-4f-ospf-in-an-instance.md` before moving to `design` to derive the complete mandatory list of pages and Design decisions rows. Known key pages to verify: -->

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/ospf` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | `ospf` stays a single VRF-aware plugin process holding `map[string]*vrfOSPF` across all network instances |
| `docs/architecture/ospf/ospf-4-component-config.md` | Constraints on callers | `internal/plugins/ospf` | "instance (`iface.ListDefaultInstanceInterfaces`), so no address of a named" | departs | Each `vrfOSPF` derives its Router ID from the interfaces of its own network instance (K-20, AC-23) |
| `docs/architecture/ospf/ospf-10-as-external-asbr.md` | Decisions | `internal/plugins/ospf` | "Loc-RIB change watcher. OSPF runs in-process and shares the `locrib.Default()`" | departs | Each `vrfOSPF` reads and watches the Loc-RIB of its own routing table via `locrib.DefaultTables().Table(table)` |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | `internal/plugins/ospf` | "transport owns receive-side malformed IPv4 drops before dispatch, counted as" | departs | Transport and engine metrics gain the `network_instance` label (`default` for the default instance, P-5) |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/ospf` | "fib-kernel itself rewrites each protected kernel route to its precomputed LFA or TI-LFA backup" | agrees | Base LFA without labels works in the VRF's table; TI-LFA requiring Segment Routing labels is refused in named instances (P-11, AC-28) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/plugins/ospf` | "main table. Two of them, `connected` and `static`, also install the routes of a" | departs | OSPF in a named instance installs its computed routes into the Loc-RIB of that instance's table |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/plugins/ospf` | "the missing option, `CONFIG_NET_VRF`. Any other key inside an instance (`bgp`, `ospf`, `isis`," | departs | `ospf` becomes a supported key inside `network { instance <name> }` |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Diagram

```text
  network { instance red { table 1001; interface [ eth1 ]; ospf { ... } } }
                                     |
                      config verify / configure / apply
                      (section: root="network/instance/*/ospf",
                       network-instance="red", table=1001, interfaces=[eth1])
                                     |
                                     v
                     +-------------------------------+
                     |    single `ospf` plugin       |
                     |  (shared logger/metrics/bus)  |
                     +---------------+---------------+
                                     |
          +--------------------------+--------------------------+
          | vrfOSPF["default"] (table 254)                      | vrfOSPF["red"] (table 1001)
          |  - instanceManager (v2, RFC 6549)                   |  - instanceManager (v2, RFC 6549)
          |  - v6EngineSet (v3, RFC 5838)                       |  - v6EngineSet (v3, RFC 5838)
          |  - opaque/SR/TE/LDP-sync enabled                    |  - opaque/SR/TE/LDP-sync disabled
          |  - addr-added / addr-removed                        |  - instance-addr-added/removed (table 1001)
          |  - BFD VRF=""                                       |  - BFD VRF="red"
          |  - GR key: gr-fact-v4-0                             |  - GR key: gr-fact-red-v4-0
          |  - locrib table 254 / sink(254)                     |  - locrib table 1001 / sink(1001)
          |  - redist consumer/source (254)                     |  - redist consumer/source (1001)
          +--------------------------+--------------------------+  - vrffollow("red") reopen hook
                                     |                                        |
                                     v                                        v
                               Loc-RIB 254                              Loc-RIB 1001
                                     |                                        |
                                     +---------------> sysrib <---------------+
                                                         |
                                             fib-kernel: table 254, table 1001
```

### Entry Point
- Configuration: `network { instance <name> { ospf { ... } } }` delivered as `sdk.ConfigSection` with `Root: "network/instance/*/ospf"`, `NetworkInstance: "<name>"`, `Table: <1000..1999>`, and `Interfaces: [...]` alongside top-level `ospf`.
- Commands: `<verb> network instance <name> ospf ...` and `show network instance <name> rib ospf`, delivered via `OnExecuteInstanceCommand` with `sdk.CommandInstance{Name, TableID}`.
- Events: `iface:instance-addr-added` / `iface:instance-addr-removed` (filtered by VRF table ID) and `vrffollow` device-index callbacks for named instances.

### Transformation Path
1. `ze-ospf-conf.yang` augments `/network-instance:network/network-instance:instance` with `container ospf`, reusing a shared grouping.
2. `registry.AddConfigNeed("network-instance", ...)` loads `ospf` whenever any network instance contains an `ospf` block.
3. Config verification parses top-level `ospf` and each `network/instance/*/ospf` section independently, refusing default-instance-only features (`segment-routing`, opaque consumers, TE, `router-address`, `ldp-sync`) in named instances, validating BFD opt-ins and unnumbered network types per instance, and deriving missing Router IDs strictly from the instance's own interfaces.
4. `InterfaceUse.InInstance` verifies every interface named under an instance's OSPFv2 and OSPFv3 blocks belongs to that instance.
5. `sdk.ConfigTx` holds the full multi-instance transaction map (`map[string]ospfInstanceTxConfig`) so apply and rollback reconcile added, changed, and removed `vrfOSPF` entries atomically with self-undo on partial failure.
6. Each `vrfOSPF` wires its `instanceManager` and `v6EngineSet` to its table's Loc-RIB (`locrib.DefaultTables().Table(table)`) or forked sink (`routeinstall.NewForTable(ctx, p, table)`), its table's redistribution consumer and producer, its VRF-tagged BFD client, its VRF-filtered address events, its VRF-namespaced GR state keys, and its `vrffollow.Follower` callback.
7. `OnExecuteInstanceCommand` looks up the target `vrfOSPF` by `instance.Name` (defaulting to the default instance when empty) and executes the show/clear/request/show-rib handler against only that VRF's engines.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ `ospf` plugin | `sdk.ConfigSection` carrying `Root`, `NetworkInstance`, `Table`, `Interfaces` | No |
| `ospf` plugin ↔ Engine (forked routes) | `routeinstall.NewForTable(ctx, p, table)` over `route-install` / `route-remove` RPC with `table-id` | No |
| `ospf` plugin ↔ Engine (commands) | `OnExecuteInstanceCommand` with `sdk.CommandInstance` | No |
| `ospf` plugin ↔ Engine (state store) | SDK `StateGet`/`StatePut` for per-VRF `zefs.KeyOSPFGRFact` and global `zefs.KeyOSPFAuthBootCount` | No |
| `ospf` plugin ↔ `bfd` component | `bfdapi.SessionRequest` with `VRF` set to the engine's `networkInstance` | No |
| `ospf` plugin ↔ `redistribute` | `configredist.ReregisterConsumer(table, consumer)` and `redistevents.RouteChangeEntry{Table: table}` | No |
| `ospf` plugin ↔ `iface` / kernel | Raw IPv4/IPv6 sockets bound per member interface; `instance-addr-added`/`removed` events; `vrffollow` device-recreation notifications | No |

### Changed-Wire Census

No OSPF protocol wire format (RFC 2328, RFC 5340, RFC 5838, RFC 6549) changes; OSPF packets on member interfaces carry identical IPv4/IPv6 headers, multicast destinations, and LSA encodings inside a VRF. Internal RPC/event wires (`sdk.ConfigSection`, `route-install`, `execute-command`, `redistevents.RouteChangeEntry`, `bfdapi.SessionRequest`, `ifaceevents.EventInstanceAddrAdded`/`Removed`) were already extended in Phases 4a and 4d.

**Search evidence:** Skeleton stage — `rg` over `internal/plugins/ospf/` for `routeinstall.New`, `locrib.Default`, `ReregisterConsumer`, `EventAddrAdded`, `KeyOSPFGRFact`, and `OnExecuteCommand`; positive control: found `spf_wiring.go` `initSPF`, `default.go` `watchDefaultRoute`, `register.go` `runOSPFEngine`, `transport/transport.go` `subscribeIfaceEventsWithRescan`, and `gr.go` `grFactKey`. Full census to be confirmed during `design`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `redistevents.RouteChangeEntry.Table` | writer | `internal/plugins/ospf/redistribute/source.go` (`emitDelta`, `addEntry`) | Currently stamps `networkinstance.DefaultTableID` (254) unconditionally | Change: stamp the owning `vrfOSPF`'s table ID (254 or 1000..1999) |
| `bfdapi.SessionRequest.VRF` | writer | `internal/plugins/ospf/bfd_client.go` (`bfdRequestForNeighbor`, `bfdRequestForNeighborV6`) | Currently leaves `VRF` empty | Change: populate `VRF` from the engine's `networkInstance` (empty for default, instance name for named) |
| `iface:instance-addr-added` / `removed` | reader | `internal/plugins/ospf/transport/transport.go` & `v3/transport/transport.go` (`SubscribeIfaceEvents`) | Currently subscribes only to default-instance `addr-added`/`addr-removed` | Change: named-instance transports subscribe to `instance-addr-added`/`removed` filtered by their table ID; default keeps `addr-added`/`removed` |
| `zefs.KeyOSPFGRFact` | writer / reader | `internal/plugins/ospf/gr.go` (`grFactKey`, `grStorageKey`), `gr_restarter.go` | Currently formats `meta/ospf/gr-fact-v4-<id>` and `v6-<af>` | Preserve default keys byte-for-byte; prefix named instances (`<instance>-v4-<id>`, `<instance>-v6-<af>`) |
| `ze-plugin-engine:execute-command` | reader | `internal/plugins/ospf/register.go` (`runOSPFEngine`) | Currently registers `OnExecuteCommand` (rejects non-default instances via SDK wrapper) | Change: switch to `OnExecuteInstanceCommand` and mark OSPF `CommandDecl` entries `Instance: true` |

### Integration Points
- `internal/plugins/networkinstance` — receives `registry.AddConfigNeed` from `ospf` and YANG augment onto `/network-instance:network/network-instance:instance` (zero edits to `networkinstance` itself).
- `internal/core/rib/locrib` & `internal/core/rib/routeinstall` — per-VRF table lookup and forked sink creation.
- `internal/component/config/redistribute` — per-table consumer registration and `InstanceRoutes: true` source declaration.
- `internal/component/bfd/api` — `SessionRequest.VRF` populated per engine.
- `internal/core/vrffollow` — device-loss and device-recreation recovery per named instance.
- `internal/component/iface` — per-instance interface listing for Router ID derivation (`ListInstanceInterfaces`) and `instance-addr-added`/`removed` events.
- `internal/component/policy` — per-VRF export filter chain compilation and RIB import filter scoping (verify during `design` whether `policy.RIBImport` already supports `network/instance/*/ospf`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | To be verified during design/implementation |
| No unintended coupling (components stay isolated) | No | To be verified: `networkinstance` and `plugin/server` never import `ospf` |
| No duplicated functionality (extends existing, does not recreate) | No | To be verified: reuses `instanceManager`, `v6EngineSet`, `vrffollow`, `routeinstall.NewForTable` |
| Zero-copy preserved where applicable (refs, not copies) | No | To be verified on packet RX/TX paths |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | To be verified: YANG augment, `AddConfigNeed`, `InterfaceUse.InInstance`, `CommandDecl.Instance` all self-register |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | To be verified during design |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Raw IPv4 OSPF sockets (`IP_ADD_MEMBERSHIP` / `SO_BINDTODEVICE` on member interface) and raw IPv6 OSPFv3 sockets (`IPV6_JOIN_GROUP` / `IPV6_PKTINFO` on member interface) operate inside a Linux VRF when bound to a VRF member interface without binding directly to the VRF master device | Parent spec A-3; `internal/plugins/ospf/transport/backend_linux.go`, `v3/transport/backend_linux.go` | Must also bind or adjust socket options when a member is enslaved to a VRF master | Interop test `ni-ospf-frr` on Linux kernel | unvalidated |
| A-2 | `ListInstanceInterfaces(name)` can be added cleanly beside `ListDefaultInstanceInterfaces()` in `internal/component/iface/instance_members.go` using `vrfnet` link membership | `internal/component/iface/instance_members.go`; parent K-20 | Derive via `iface.ListInterfaces()` + `vrfnet` helper directly | Code inspection during `design` and `TestOSPFRouterIDDerivedFromInstanceOnly` | unvalidated |
| A-3 | `policy.RIBImport` / Loc-RIB import filtering and `ospf filter export` can be scoped per network instance without cross-VRF leakage | `internal/plugins/ospf/register.go` (`policy.MustRegisterRIBImport`, `parseExportChain`) | Extend policy import registration or per-VRF export chain binding during `design` | Design audit of `internal/component/policy` and unit test | unvalidated |
| A-4 | Adding the `network_instance` label to all `ze_ospf_*` metrics can be done cleanly via a per-engine label binding without breaking single-registry dedup between OSPFv2 and OSPFv3 | Parent P-5; `internal/plugins/ospf/register.go`, `bfd_client.go`, `v3/transport/metrics.go` | Audit every `ze_ospf_*` registration site and update `metrics_doc_test.go` / docs | Unit test + `docs/plugin-development/metrics.md` parity test | unvalidated |
| A-5 | `ospf` command proxies in `cmd_show.go` automatically forward `CommandInstance` through `d.ForwardToPlugin` when `CommandDecl.Instance` is true, and in-core declaration registration (`register_shapes.go` pattern) satisfies completion before plugin startup | `internal/plugins/static/register_shapes.go`, `internal/plugins/ospf/cmd_show.go` | Wire instance forwarding in `cmd_show.go` proxies | Unit test + `test/plugin/ni-ospf.ci` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Shared process-wide state in `internal/plugins/ospf/` (such as `srWire`, `srLabelSources`, opaque consumer registries, or `exportChain` globals) leaks between VRFs | Routes, external LSAs, or export filters of `red` affect the default instance in two-VRF tests | Audit every package-level `var` in `internal/plugins/ospf/` during `design`; move per-VRF state into `vrfOSPF` and disable opaque/SR consumers on named-instance engines |
| R-2 | Deleting a VRF device externally leaves stale raw sockets or wedged neighbor state when the VRF device returns with a new ifindex | `ni-ospf` AC-10 test fails to re-establish Full adjacency after VRF delete/recreate | Drive `vrffollow.Follower` per named `vrfOSPF` to close/reopen active transports on device index change, verified under `test/plugin/ni-ospf.ci` |
| R-3 | Reload removing one VRF's `ospf` block leaves behind its redistribution consumer, `vrffollow` registration, Loc-RIB routes, or default-route watcher | Stale routes or leaked goroutines after reload removal | Tie consumer unregister, `vrffollow` withdraw, replay unsub, and `shutdownAll` strictly to `vrfOSPF.close()` inside `ConfigTx` reconcile and rollback |
| R-4 | Redistributed routes from `red` leak into default-instance OSPF or vice versa, or `default-information originate` reacts to another VRF's default route | Cross-VRF prefix appears in `show ospf database` | Enforce per-table `ReregisterConsumer(table, ...)`, per-table `Source` (`Table: table`), and per-table `locrib.DefaultTables().Table(table)` watcher |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | OSPF adjacencies or routes in the default instance could be disturbed, or customer VRF routes could leak across routing tables. |
| How is it reverted? | Single-commit revert of 4f; configs with `network { instance <name> { ospf } }` are then refused at parse time while default-instance OSPF stays unaffected. |
| Who else touches this path? | `spec-vrf-4g-isis-in-an-instance.md` (independent sibling), `spec-vrf-4e-2-bgp-in-an-instance.md` (shares `redistribute`, `vrffollow`, `ni-bfd-clients.ci`), `spec-vrf-5-dynamic.md` (graceful VRF drain and table-ID change). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { ospf { ... } } }` | → | `registry.AddConfigNeed` loads `ospf`; `vrfOSPF["red"]` runs OSPFv2/OSPFv3 and installs routes in table 1001 | `test/plugin/ni-ospf.ci` |
| `network { instance red { ospf { interfaces { interface eth1 { bfd { enabled true; } } } } } }` | → | `bfd_client.go` opens BFD session with `VRF: "red"` | `test/plugin/ni-bfd-clients.ci` |
| `show network instance red ospf neighbor` & `show network instance red rib ospf` | → | `OnExecuteInstanceCommand` dispatches to `vrfOSPF["red"]` | `test/plugin/ni-ospf.ci` |

## Acceptance Criteria

Maps parent criteria `AC-1`, `AC-10`, `AC-18`, `AC-21`, `AC-23`, `AC-25`, `AC-28`, `AC-30`, plus Option B2 single-process and metric/command isolation contracts:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `red` and `blue` each configure `ospf` (OSPFv2 and OSPFv3) alongside the default instance, using overlapping prefixes and the same RFC 6549 Instance ID | One `ospf` plugin process serves all three instances; each `vrfOSPF` receives only its own config block, forms Full adjacencies on its own member interfaces, and installs routes only in its own routing table (254, 1001, 1002), both in-process and forked (`routeinstall.NewForTable`). `show network instance <name> ospf ...` and `clear network instance <name> ospf ...` act strictly on `<name>` | Shared `ospf` process serves all VRFs per Option B2 ruling (`ruling-vrf-single-process-protocols.md`); `zefs.KeyOSPFAuthBootCount` remains router-global |
| AC-2 | (Parent AC-23, K-20) `red` runs OSPFv2 and OSPFv3 with no `router-id`, next to OSPF in the default instance; an interface of `red` receives its IPv4/IPv6 address after OSPF starts, while another interface in the default instance receives/loses an address | The Router ID of `red` is derived strictly from interfaces of `red` (never from the default instance). Neighbors in `red` reach Full and install routes in table 1001. `instance-addr-added` / `instance-addr-removed` for table 1001 opens/rebinds `red`'s interface, while default-instance `addr-added`/`addr-removed` and events for other tables change nothing in `red` | An explicit `router-id` in `red`'s `ospf` block overrides derivation |
| AC-3 | (Parent AC-18) An OSPF interface in `red` enables `bfd { enabled true; }` while the default instance has a BFD session to the same neighbor address | BFD opens a single-hop session in `red` (with no instance leaf on the OSPF interface), `show bfd` lists both sessions with their respective `network-instance`, and a BFD path failure in `red` tears down only `red`'s OSPF neighbor while leaving the default instance's session Up | BFD profiles remain a single global list referenced by name |
| AC-4 | (Parent AC-21, K-9) `red` redistributes `static` into `ospf` and `ospf` into another protocol; the default instance has the same prefix in `static` and `ospf`. `default-information originate` (without `always`) is configured in `red` while only the default instance has a `0.0.0.0/0` route | `red`'s OSPF originates external LSAs only for table 1001's redistributed routes and exports its SPF routes with `Table: 1001`; default-instance OSPF sees only table 254. `red`'s conditional `default-information originate` originates a default LSA only when table 1001's Loc-RIB holds a non-OSPF default route | Cross-VRF route leaking belongs to Phase 6 (`spec-vrf-6-redistribution.md`) |
| AC-5 | (Parent AC-28, P-11) `red` configures `segment-routing`, `traffic-engineering`, `router-address`, `ldp-sync`, or opaque-consumer features under `ospf`, OR references an interface outside `red` | Commit, reload, and `ze config validate` refuse the configuration with an operator error naming the full config path, why it runs in the default instance only (or why the interface is outside `red`), and the exact `delete` fix | The exact same blocks remain accepted under top-level `ospf` |
| AC-6 | (Parent AC-10, AC-30) (a) VRF device `red` is absent at startup; (b) VRF device `red` is deleted externally while OSPF is running and later recreated with the same table and a new ifindex; (c) while `red` is missing, a commit adds `ospf` to `red` | (a) Interfaces create `red` before OSPF activates; OSPF opens cleanly. (b) OSPF stays running, `show doctor` reports the missing device, default-instance OSPF keeps its adjacencies, and `red`'s OSPF reopens automatically via `vrffollow` when `red` returns with no commit. (c) Commit recreates `red` in Zone 2 before OSPF applies in Zone 3 (or refuses if another device type holds the name `red`) | Adjacencies across the deleted VRF device drop while the device is gone and re-form when it returns |
| AC-7 | (Parent AC-25, K-13) Router starts and commits with SSH in `mgmt`, BGP, and OSPF across default and named instances | Interfaces and SSH apply before routing; `ospf` activates/applies at its configured `rib distance ospf` (110) step after BGP (20), reconciling all VRF OSPF instances within the single `ospf` step without adding per-VRF stagger delays | None |
| AC-8 | (Parent P-5 & GR keys) OSPF runs in default and `red` with Prometheus metrics enabled and Graceful Restart restarter enabled in both | Every `ze_ospf_*` metric series carries `network_instance="default"` or `network_instance="red"`. Graceful Restart facts persist under distinct keys (`meta/ospf/gr-fact-v4-0` vs `meta/ospf/gr-fact-red-v4-0`, and OSPFv3 equivalents) so a restart or cancel in `red` never overwrites or clears the default instance's restart fact | `zefs.KeyOSPFAuthBootCount` remains global |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs OSPFv2 and OSPFv3 in customer VRF `red` alongside default-instance OSPF and peers with FRR | YANG augment -> `AddConfigNeed` -> `vrfOSPF["red"]` -> raw IPv4/IPv6 sockets on member link -> SPF -> Loc-RIB 1001 -> sysrib -> fib-kernel table 1001 | `test/plugin/ni-ospf.ci`, `test/interop/scenarios/ni-ospf-frr` |
| 2 | Protects an OSPF adjacency in `red` with BFD | `ospf` interface `bfd { enabled true }` -> `bfd_client.go` (`VRF: "red"`) -> BFD `red` loop -> path down -> `red` OSPF neighbor down | `test/plugin/ni-bfd-clients.ci` |
| 3 | Redistributes `red`'s static routes into `red`'s OSPF and inspects `red` from CLI | `static` (table 1001) -> `redistribute` (table 1001) -> `vrfOSPF["red"]` consumer -> Type 5 LSA -> `show network instance red ospf database` / `show network instance red rib ospf` | `test/plugin/ni-ospf.ci` |
| 4 | Recovers `red` OSPF automatically after external deletion and recreation of VRF device `red` | Kernel link down/create -> `vrffollow.Follower` -> `vrfOSPF["red"]` transport reopen -> Full adjacency restored | `test/plugin/ni-ospf.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestOSPFInstanceConfigNeedAndDelivery` | K-1, K-2, K-3: `network/instance/*/ospf` loads `ospf` via `AddConfigNeed` and delivers isolated per-VRF sections | |
| `TestOSPFInstanceRefusesSegmentRoutingAndOpaque` | AC-5 (AC-28, P-11): `segment-routing`, `traffic-engineering`, `router-address`, `ldp-sync` refused in named instances with path + fix; accepted at top level | |
| `TestOSPFInstanceInterfaceOutsideRefused` | AC-5: `InterfaceUse.InInstance` refuses OSPFv2 and OSPFv3 interfaces outside the instance | |
| `TestOSPFRouterIDDerivedFromInstanceOnly` | AC-2 (AC-23, K-20): Router ID derives strictly from the VRF's own interfaces | |
| `TestOSPFFollowsAddressesOfItsInstance` | AC-2 (AC-23, K-20): `instance-addr-added`/`removed` for table 1001 drives `red`, while default `addr-added` and other tables are ignored | |
| `TestOSPFInstanceSPFUsesOwnLocRIBAndForkedSink` | AC-1, K-9: in-process uses `locrib.DefaultTables().Table(table)` and forked uses `routeinstall.NewForTable(ctx, p, table)` | |
| `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB` | AC-4: `hasNonOSPFDefault` and `watchDefaultRoute` inspect/watch only the VRF's table | |
| `TestOSPFInstanceRedistributionIsolation` | AC-4 (AC-21, K-9): per-table `ReregisterConsumer` and `Source` (`Table: table`) + `InstanceRoutes: true` | |
| `TestOSPFClientBFDSessionFollowsInstance` | AC-3 (AC-18): `bfdRequestForNeighbor` and `bfdRequestForNeighborV6` populate `VRF` from engine's `networkInstance` | |
| `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal` | AC-8: `grFactKey()` isolates named instances while keeping default keys unchanged and `KeyOSPFAuthBootCount` global | |
| `TestOSPFInstanceCommandsAndShowRIB` | AC-1: `OnExecuteInstanceCommand` routes `show`/`clear`/`request` and `show rib ospf` to the target `vrfOSPF` | |
| `TestOSPFInstanceMetricsLabel` | AC-8 (P-5): `ze_ospf_*` metrics carry `network_instance` label (`default` or VRF name) | |
| `TestOSPFInstanceRollbackAndRemoval` | R-3: `ConfigTx` rollback and removal of a VRF `ospf` block cleanly tears down engines, consumers, watchers, and `vrffollow` registrations | |
| `TestOSPFInstanceAppliesAfterInterfaces` | AC-6, AC-7 (AC-25, AC-30, K-10): commit adding `ospf` to `red` recreates lost VRF device in Zone 2 before OSPF applies in Zone 3 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `section.Table` (named instance) | 1000..1999 | 1999 | 999 (and 0 refused) | 2000 |
| RFC 6549 `instance-id` inside a VRF | 0..255 | 255 | N/A (uint8) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-ospf` | `test/plugin/ni-ospf.ci` | AC-1, AC-10, AC-21, AC-23, AC-25, AC-28, AC-30 for OSPFv2 and OSPFv3 in named instances | |
| `ni-bfd-clients` | `test/plugin/ni-bfd-clients.ci` | AC-18 OSPF interface BFD session in `red` alongside default instance | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ni-ospf-frr` | `test/interop/scenarios/` | FRR | OSPFv2 and OSPFv3 Full adjacencies, route exchange, and table 1001 installation inside a Linux VRF against FRR `router ospf vrf red` / `router ospf6 vrf red` (AC-23, A-1/A-3) | |

## Subsystems changed
- `internal/plugins/ospf` - Multi-VRF `vrfOSPF` container, `ConfigRoots` + `AddConfigNeed`, per-VRF `ConfigTx`, Loc-RIB/forked route install, default-route watcher, BFD `VRF` propagation, GR key namespacing, `vrffollow` integration, `InterfaceUse.InInstance`, `OnExecuteInstanceCommand`, `network_instance` metric labels, and SR/opaque refusal in named instances
- `internal/plugins/ospf/redistribute` - `InstanceRoutes: true`, per-table `Source` (`Table: table`) and replay scoping
- `internal/plugins/ospf/transport` - Per-instance `instance-addr-added`/`removed` event filtering, `network_instance` metric labels, and transport reopen hook for `vrffollow`
- `internal/plugins/ospf/v3/transport` - Per-instance `instance-addr-added`/`removed` event filtering, `network_instance` metric labels, and transport reopen hook for `vrffollow`
- `internal/plugins/ospf/yang` - `ze-ospf-conf.yang` grouping and `/network-instance:network/network-instance:instance` augment
- `internal/component/iface` - `ListInstanceInterfaces(name)` beside `ListDefaultInstanceInterfaces()` in `instance_members.go` for per-VRF Router ID derivation

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/ospf/yang/ze-ospf-conf.yang` (`augment "/network-instance:network/network-instance:instance"`) |
| YANG validation constraints | Yes | Preserved via shared grouping in `ze-ospf-conf.yang` |
| YANG custom validators | Yes | Existing `ospf-router-id`, `ospf-area-id` validators apply inside the grouping |
| CLI commands/flags | Yes | Instance form `<verb> network instance <name> ospf ...` via `CommandDecl.Instance: true` and `OnExecuteInstanceCommand` |
| CLI grammar (keyword before value) | Yes | Follows 4a `<verb> network instance <name> <command>` grammar |
| Editor autocomplete | Yes | Automatic from YANG augment + existing `CompleteFn` registrations |
| Functional test for new RPC/API | Yes | `test/plugin/ni-ospf.ci` and `test/plugin/ni-bfd-clients.ci` |
| Pipe completeness | Yes | Existing OSPF pipe handlers run per target `vrfOSPF` |
| Env var registration | No | No new `environment/` leaf |
| Doctor check for runtime dependencies | Yes | Extend `ospf-config-sanity`, `ospf-graceful-restart-nvs`, `ospf-state`, and `interfaceAddressDoctorFindings` to check named instances and report instance-scoped fixes |
| Doctor code per problem class | Yes | Reuse existing OSPF doctor codes with instance context; add missing-VRF-device report if not already covered by `iface`/`vrffollow` |
| Prometheus counters/metrics | Yes | Add `network_instance` label (`default` or VRF name) to all `ze_ospf_*` series (P-5) |
| BGP family surface (new SAFI / capability / attribute) | N-A | OSPF spec, not a BGP SAFI |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md`, `features/ospf.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (if listing instance-enabled commands) |
| 5 | Plugin added/changed? | No | `ospf` plugin already documented; confirm during `design` |
| 6 | Has a user guide page? | Yes | `docs/guide/ospf.md`, `docs/guide/network-instances.md` |
| 7 | Wire format changed? | No | OSPF wire format is unchanged |
| 8 | Plugin SDK/protocol changed? | No | Uses existing 4a SDK `OnExecuteInstanceCommand` and `ConfigSection` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Existing RFC summaries stay accurate; check `docs/features/rfc-status.md` during `design` |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and interop lab infrastructure |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/data/comparisons/nos.json` (VRF routing protocols note) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ospf/ospf-4-component-config.md`, `ospf-3-ip-transport.md`, `ospf-10-as-external-asbr.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/cli/command-namespacing.md` |
| 13 | Route metadata keys added/changed? | No | No new route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` (`network_instance` label on `ze_ospf_*`) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Verify `docs/features/interfaces.md` capability row for VRF |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec plan/post-release/features/spec-vrf-4f-ospf-in-an-instance.md` during `design` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/ospf.md`, `docs/guide/network-instances.md` |

### Public Pages (BLOCKING when an operator sees the change)
<!-- Skeleton stage: verify full list with `./le doc pages list path internal/plugins/ospf` during `design`. -->
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/ospf.md` | Says routing protocols work in the default instance only; update for OSPF in named instances | Implementation final phase |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/ospf.md`, `docs/guide/network-instances.md`, `docs/features/interfaces.md` | `ospf.md` says OSPF runs in default instance only; `network-instances.md` lists OSPF and `import ospf` as default-only | Implementation final phase |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | To confirm via `./le doc pages list` and grep during `design` | Check for any VRF/OSPF default-only claim | Design / Implementation |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/data/comparisons/nos.json` | VRF notes state routing protocols run in default instance only | Implementation final phase |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | To list during `design` / closure | Synced by `/ze-doc-update` after `docs/` updates | wiki sync |

## Design presentation

<!-- To be completed in full when advancing from `skeleton` to `design`, after running `./le spec design documents` and auditing package-level state in `internal/plugins/ospf`. -->

### What changes

Operators can configure OSPFv2 and OSPFv3 inside any `network { instance <name> { ospf { ... } } }` block. The single `ospf` plugin process isolates each network instance's engines, Loc-RIB table, redistribution consumer/source, BFD sessions, Router ID derivation, address-event tracking, Graceful Restart restart facts, CLI commands, and Prometheus metrics (`network_instance` label), while refusing Segment Routing and opaque consumers in named instances.

### Before and after

1. **Configuring OSPF in a VRF:** Before, `network { instance red { ospf { ... } } }` fails schema validation as an unknown key, and referencing a VRF member interface under top-level `ospf` is refused. After, `ospf` inside `red` starts OSPFv2/OSPFv3 on `red`'s interfaces and installs routes into table 1001.
2. **Inspecting OSPF in a VRF:** Before, `show network instance red ospf neighbor` is refused as unsupported for an instance. After, it returns only `red`'s OSPF neighbors while `show ospf neighbor` continues to answer for the default instance.
3. **BFD for OSPF in a VRF:** Before, OSPF BFD sessions run in the default instance only. After, enabling `bfd` on an OSPF interface in `red` opens the BFD session in `red` automatically.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Forking one `ospf` plugin process per VRF via `4e-1` (Option A) | Reversed by Thomas's Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`): `ospf` already hosts multiple engines (`instanceManager`, `v6EngineSet`) in one process, avoids plugin-host `(instance, name)` complexity, and removes the `4e-1` blocker |
| Allowing Segment Routing / TE / LDP-sync inside named instances | Ze holds MPLS labels and SRGB/SRLB in the main table only (parent P-11, AC-28) |

### Documents departed from

To be populated verbatim from `./le spec design documents` during `design` (expected: `ospf-4-component-config.md`, `ospf-10-as-external-asbr.md`, `ospf-3-ip-transport.md`, `unified-locrib.md`, `syntax.md`, `command-namespacing.md`, `interfaces.md`).

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | How should Segment Routing and opaque-consumer containers (`segment-routing`, `traffic-engineering`, `router-address`, `ldp-sync`) be refused in named instances? | (a) Include them in the shared grouping and refuse them in Go verification with an explicit `opererr` naming the path and "runs in the default instance only" (satisfies AC-28's exact message), **recommended**; (b) Omit them from the named-instance YANG grouping so YANG rejects them as unknown keywords | |

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- YANG grouping + `/network/instance` augment, `ConfigRoots: ["ospf", "network/instance/*/ospf"]`, `registry.AddConfigNeed("network-instance", ...)`, `InterfaceUse.InInstance`, `CommandDecl.Instance: true` + `OnExecuteInstanceCommand` stub, and failing wiring test `test/plugin/ni-ospf.ci`.
   - Tests: `TestOSPFInstanceConfigNeedAndDelivery`, `TestOSPFInstanceInterfaceOutsideRefused`, `test/plugin/ni-ospf.ci`
   - Verify: entry points parse and route to OSPF, failing on stubbed multi-VRF execution.
2. **Phase 2: Multi-VRF Engine Container & Config Transactions** -- Introduce `vrfOSPF` (`map[string]*vrfOSPF`) wrapping `instanceManager` and `v6EngineSet`, multi-instance `ConfigTx` verify/configure/apply/rollback, refusal of `segment-routing`/opaque/TE/`router-address`/`ldp-sync` in named instances, per-VRF `deriveRouterID` (`iface.ListInstanceInterfaces`), and per-VRF `locrib.DefaultTables().Table(table)` / `routeinstall.NewForTable` + `default.go` watcher.
   - Tests: `TestOSPFInstanceRefusesSegmentRoutingAndOpaque`, `TestOSPFRouterIDDerivedFromInstanceOnly`, `TestOSPFInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB`, `TestOSPFInstanceRollbackAndRemoval`
3. **Phase 3: Transport Address Events, `vrffollow`, BFD & Graceful Restart** -- Per-instance `instance-addr-added`/`removed` subscription in OSPFv2 and OSPFv3 transports, `vrffollow.Follower` reopen on VRF device recreation (AC-10), `bfd_client.go` `VRF` propagation (AC-18), and per-VRF `grFactKey()` isolation (keeping `KeyOSPFAuthBootCount` global).
   - Tests: `TestOSPFFollowsAddressesOfItsInstance`, `TestOSPFClientBFDSessionFollowsInstance`, `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal`
4. **Phase 4: Redistribution, CLI Commands, Doctor & Metrics** -- Per-table `ReregisterConsumer` and `Source` (`Table: table`, `InstanceRoutes: true`), full `OnExecuteInstanceCommand` dispatch for all `show`/`clear`/`request` and `show rib ospf` views, instance-aware doctor checks, and `network_instance` label on all `ze_ospf_*` metrics.
   - Tests: `TestOSPFInstanceRedistributionIsolation`, `TestOSPFInstanceCommandsAndShowRIB`, `TestOSPFInstanceMetricsLabel`, `TestOSPFInstanceAppliesAfterInterfaces`
5. **Phase 5: Functional Tests, FRR Interop & Documentation** -- Complete `test/plugin/ni-ospf.ci`, add OSPF case to `test/plugin/ni-bfd-clients.ci`, build and prove `test/interop/scenarios/ni-ospf-frr`, and update all architecture docs, user guides, feature declarations, metrics docs, and comparison rows.
   - Tests: `test/plugin/ni-ospf.ci`, `test/plugin/ni-bfd-clients.ci`, `test/interop/scenarios/ni-ospf-frr`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-8 and parent AC-1/10/18/21/23/25/28/30 has an implementation and test |
| Feature completeness | Every user story works end-to-end both in-process and forked |
| Correctness | Overlapping addresses, prefixes, areas, and RFC 6549 Instance IDs in default and `red` remain fully isolated |
| Naming | `network-instance` in YANG/JSON/CLI, `network_instance` in Prometheus metrics |
| Data flow | Named-instance engines never touch `locrib.Default()`, `routeinstall.New`, `iface.ListDefaultInstanceInterfaces()`, or default `addr-added` |
| Operator errors and doctor codes | Refusals use `opererr` naming the full `network instance <name> ospf ...` path and fix |
| Rule: single-process Option B2 | One `ospf` process serves all VRFs; no `(instance, name)` plugin-host coupling |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| YANG augment & grouping in `internal/plugins/ospf/yang/ze-ospf-conf.yang` | `./le yang duplicates check` and unit config-parse tests |
| Multi-VRF OSPF unit test suite | `./le test unit pkg path internal/plugins/ospf` |
| Functional tests `ni-ospf.ci` and `ni-bfd-clients.ci` | `./le test functional plugin` |
| FRR interop scenario `ni-ospf-frr` | `./le test integration` targeting `ni-ospf-frr` |
| Updated docs and public pages | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Cross-VRF isolation | Packets, LSAs, redistributed routes, default-route triggers, BFD notifications, and GR state never cross between instances |
| Secret scoping | `ospf` key-chain secrets of one instance are delivered and resolved only inside that instance (K-1) |
| Input validation | Named instances validate table ID (`1000..1999`), interface membership (`InterfaceUse.InInstance`), and refuse default-only features before any socket opens |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional or interop test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Under Option B2, wrapping `instanceManager` and `v6EngineSet` in `map[string]*vrfOSPF` keeps `loggerPtr`, `metricsPtr`, `eventBusPtr`, `issueQueue`, and `routeInstallPtr` cleanly single-process, eliminating the `4e-1` dependency entirely.
- `default.go` (`hasNonOSPFDefault`, `watchDefaultRoute`) is a subtle `locrib.Default()` caller outside `spf_wiring.go` that must be per-VRF table-scoped so conditional `default-information originate` does not react to another VRF's default route.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Single VRF-aware `ospf` process with `map[string]*vrfOSPF` | Per-VRF `ospf` process copies (`4e-1`, Option A) | Owner ruling 2026-12-25 (`plan/records/ruling-vrf-single-process-protocols.md`); mirrors proven 4a `static` pattern and keeps RFC 6549 / RFC 5838 multi-engine management clean |
| Keep `zefs.KeyOSPFAuthBootCount` global and namespace `zefs.KeyOSPFGRFact` per VRF | Per-VRF boot count | RFC 7474 boot count is a monotonic router-reboot counter; GR restart facts are per-instance protocol state |
| Disable Segment Routing and opaque consumers (TE, Ext, SR) in named instances | Enable SR/opaque per VRF | MPLS label spaces and TE TED stay default-instance-only in Phase 4 (parent P-11, AC-28) |

## Known Limitations
- Segment Routing (RFC 8665/8666), TI-LFA label stacks, opaque consumers (TE RFC 3630/5392, Extended Prefix/Link RFC 7684), `router-address`, and LDP-IGP sync (RFC 5443/6138) remain default-instance-only (P-11, AC-28).
- Graceful VRF drain on instance deletion and hitless `table` ID change belong to Phase 5 (`spec-vrf-5-dynamic.md`).
- Cross-VRF route leaking belongs to Phase 6 (`spec-vrf-6-redistribution.md`).
- VPP data-plane support for named instances waits for `spec-vrf-vpp-advanced.md`.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 2328 / RFC 5340 | OSPFv2 and OSPFv3 adjacencies, LSDB, SPF, and route installation operate per network instance on that instance's member interfaces and routing table | RFC 6549 multi-instance IDs and RFC 5838 multi-AF engines continue to work inside each VRF | `ni-ospf`, `ni-ospf-frr` | `TestOSPFInstanceConfigNeedAndDelivery`, existing RFC 6549 / RFC 5838 tests |
| RFC 3623 / RFC 5187 | Graceful Restart restarter facts are isolated per network instance and address family/instance ID | Existing default-instance key names preserved unchanged | `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal` | Existing GR tests |
| RFC 5881 / RFC 5882 | Single-hop BFD sessions follow the network instance of the OSPF interface without altering OSPF adjacency state on AdminDown | Existing per-interface BFD timers (`min-tx`, `min-rx`, `multiplier`) | `TestOSPFClientBFDSessionFollowsInstance`, `ni-bfd-clients` | Existing OSPF BFD tests |
| RFC 7474 | Cryptographic authentication boot counter remains monotonically increasing across router restarts globally | Existing key-chain and extended-sequence options work identically inside a VRF | `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal` | Existing RFC 7474 tests |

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
- [ ] AC-1..AC-8 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread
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
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-4f-ospf-in-an-instance.md` only, in the same `./le commit create` script
