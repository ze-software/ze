# Spec: vrf-4f-ospf-in-an-instance -- OSPFv2 and OSPFv3 run inside a named network instance

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | ospf |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). This is child 4f of Phase 4: it runs OSPFv2 and OSPFv3 inside named network instances under the Option B2 single-process architecture (`plan/records/ruling-vrf-single-process-protocols.md`). |
| RFC gaps | - |
| Depends | spec-vrf-4a-instance-base-and-static (closed), spec-vrf-4d-bfd.md |
| Phase | 6/6 |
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
| `network { instance red { ospf { segment-routing { ... } } } }` or `fast-reroute { mode ti-lfa; }` (OSPFv2 or OSPFv3) | Names the full path and states that OSPF Segment Routing and TI-LFA run in the default instance only, with fix `delete <path>` (AC-28, P-11) |
| `network { instance red { ospf { opaque ... / extended-prefix ... / extended-link ... / router-address ... / router-information ... / interfaces { interface eth1 { traffic-engineering ... / ldp-sync ... } } } } }` | Names the full path and states that OSPF opaque consumers, Traffic Engineering, Router Information, and LDP-IGP sync run in the default instance only, with fix `delete <path>` (P-11) |
| `network { instance red { ospf { address-family { ipv6 { interfaces { interface eth1 { ipsec { ... } } } } } } } }` | Names the full path and states that OSPFv3 IPsec (RFC 4552) runs in the default instance only, with fix `delete <path>` |
| `network { instance red { ospf { filter { import { ... } } } } }` | Refused at YANG schema validation (`network/instance/*/ospf` uses `policy:igp-export-filter`, omitting `filter import` to match `4a` `static` and `4g` `isis`, while `filter export` runs per instance) |
| `network { instance red { ospf { interfaces { interface eth0 { area 0.0.0.0; } } } } }` where `eth0` is not a member of `red` (or names a VRF device such as `red`) | Refused by `InterfaceUse.InInstance` (with `SendsPackets: true`), naming the path, interface, and instance |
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
- [ ] `internal/plugins/ospf/register_multiaf.go` - `v6EngineSet` manages `map[addressFamily]*engine` for RFC 5838 OSPFv3 address families and constructs a fresh `newSharedIPsecDataplane` per set.
- [ ] `internal/plugins/ospf/ipsec_shared.go` - `sharedIPsecDataplane.open()` runs `removeLeftovers(dp)` against kernel XFRM SAs/policies not tracked in its own `states`/`policies` maps; constructing a second `sharedIPsecDataplane` for a named-instance `v6EngineSet` would wipe active default-instance OSPFv3 XFRM SAs/policies.
- [ ] `internal/plugins/ospf/config.go` - `systemRouterIDSource.Interfaces()` calls `iface.ListDefaultInstanceInterfaces()`. `parseOSPFConfig` parses only the top-level `"ospf"` section.
- [ ] `internal/plugins/ospf/config_transaction.go` - `parseOSPFTransactionSections` checks only `section.Root == "ospf"`, compiles one export chain, and validates SR against top-level sections.
- [ ] `internal/plugins/ospf/spf_wiring.go` - `initSPF()` calls `initSPFWithLocRIB(locrib.Default())`; forked path calls `routeinstall.New(runCtx, client)` (main table 254 only) and unconditionally wires `srFib` / `srInstaller` / `srAdj` / `srTILFAResolver`.
- [ ] `internal/plugins/ospf/default.go` - `hasNonOSPFDefault` and `watchDefaultRoute` read `locrib.Default()` directly.
- [ ] `internal/plugins/ospf/bfd_client.go` - `bfdRequestForNeighbor` constructs `api.SessionRequest` without setting `VRF`. `checkBFDOptIns` walks only top-level `ospf`.
- [ ] `internal/plugins/ospf/bfd_client_v6.go` - `bfdRequestForNeighborV6` delegates to `bfdRequestForNeighbor` without setting `VRF`.
- [ ] `internal/plugins/ospf/gr.go` - `e.grStorageKey()` returns `"v4-<id>"` or `"v6-<af>"` under `zefs.KeyOSPFGRFact` (`meta/ospf/gr-fact-{instance}`), with no network-instance prefix; `registerGraceConsumer` binds Opaque Type 3 receive in the package-global opaque registry to the single default-instance base engine.
- [ ] `internal/plugins/ospf/opaque_registry.go` - Package-global `opaqueConsumers` map registers `opaqueReceiveFunc` without passing the receiving `*engine` or tagging an instance scope (per-instance vs default-only).
- [ ] `internal/plugins/ospf/opaque.go` - `deliverOpaque` and `originateOpaqueLSAs` consult `opaqueConsumers` unconditionally for every engine; extending `opaqueReceiveFunc` to receive `*engine` and adding an instance-scope tag (per-instance for GR, default-only for TE/RI/Ext/SR) keeps the carrier consumer-agnostic while isolating per-VRF Grace-LSA helper state.
- [ ] `internal/plugins/ospf/export_chain.go` - `exportChainConfig.install()` writes the package-global `ospfredistribute.SetExportChain` rather than per-VRF consumer state.
- [ ] `internal/plugins/ospf/redistribute/export.go` - `exportChain` is a package-level `atomic.Pointer[exportPolicy]` shared by every redistribution consumer; must move onto `Consumer` so each `vrfOSPF` applies its own `ospf filter export` chain.
- [ ] `internal/plugins/ospf/boot_count.go` - Each engine constructs its own `bootCounter` against `zefs.KeyOSPFAuthBootCount`; under Option B2, all `vrfOSPF` engines share one process-wide `bootCounter` so `KeyOSPFAuthBootCount` increments once per router boot.
- [ ] `internal/plugins/ospf/cmd_show.go` - Registers builtin proxy RPCs (`ze-ospf:show-*`, `ze-ospf:clear-*`, `ze-ospf:graceful-restart-prepare`, `ze-ospf:show-rib`) forwarding via `ForwardToPlugin`. None of `commandDecls()` sets `Instance: true`.
- [ ] `internal/plugins/ospf/register_shapes.go` - Calls `command.RegisterDeclaredShapes(commandDecls())` only; must also call `command.RegisterDeclaredCommandDeclarations(commandDecls())` (matching `internal/plugins/static/register_shapes.go`) so the daemon knows OSPF commands accept `Instance: true` before Stage 1.
- [ ] `internal/plugins/ospf/show_rib_provider.go` - Answers `show rib ospf` from the single `instanceManager` and `v6EngineSet`, always reporting `routingtable.MainTableName` (`default`).
- [ ] `internal/plugins/ospf/register_interface_use.go` - Registers `InterfaceUse` for default-instance `ospf` only (no `InInstance` callback and no `SendsPackets: true`).
- [ ] `internal/plugins/ospf/register_router_address.go` - Registers `InterfaceUseLocalAddress` for top-level `ospf/router-address`.
- [ ] `internal/plugins/ospf/interface_addr.go` - Resolves per-interface IPv4/IPv6 addresses, mask, MTU, and ifindex via `ifcomp.Addresses` / `ifcomp.ListInterfaces`.
- [ ] `internal/plugins/ospf/transport/transport.go` - Subscribes to default-instance `addr-added`/`addr-removed` and `iface.Subscribe` link events; no table-filtered `instance-addr-added`/`removed` subscription and no `vrffollow.Follower` reopen hook.
- [ ] `internal/plugins/ospf/v3/transport/transport.go` - Subscribes to `iface.Subscribe` link events only; no table-filtered `instance-addr-added`/`removed` subscription and no `vrffollow.Follower` reopen hook.
- [ ] `internal/plugins/ospf/redistribute/source.go` - `RegisterOSPFSources()` does not set `InstanceRoutes: true`; `emitDelta` hardcodes `Table: networkinstance.DefaultTableID` (254); `Source.current` and `Replay` track one table only.
- [ ] `internal/plugins/ospf/redistribute/redistribute.go` - Defines `ExternalInjector` and `OptionalInjector` consumed per VRF by `ospfredistribute.Consumer`.
- [ ] `internal/plugins/ospf/yang/ze-ospf-conf.yang` - Declares top-level `container ospf` only (using `policy:igp-filter`), with no `ze-network-instance-conf` import, shared grouping, or `/network-instance:network/network-instance:instance` augment.
- [ ] `internal/component/config/redistribute/consumer.go` - Keys redistribution consumers by `(table, name)` via `ReregisterConsumer` with no symmetric `UnregisterConsumer(table, c)` for removing a retired VRF consumer.
- [ ] `internal/component/policy/yang/ze-policy-conf.yang` - Defines `grouping igp-filter` combining `rib-import-chain` and inline `container export`; factoring `grouping igp-export-filter` lets both `igp-filter` and `/network/instance/*/{ospf,isis}` reuse one export-filter definition without duplicating `container export`.
- [ ] `internal/component/policy/rib.go` - Declares `RIBImport` keyed by `Root` and `Protocol` across all Loc-RIB tables.
- [ ] `internal/component/policy/rib_compile.go` - Compiles one global `ribpolicy.Snapshot` across all Loc-RIB tables (`ospf filter import` stays default-instance-only until per-table Loc-RIB import policy exists).
- [ ] `internal/component/iface/instance_members.go` - Exports `ListDefaultInstanceInterfaces()` using `vrfnet.LinksInside`; has no `ListInstanceInterfaces(name)` helper yet.
- [ ] `internal/plugins/static/instance.go` - Proven 4a single-process multi-instance pattern (`instanceRoot`, `localInstanceStores`/`forkedInstanceStores`, `answersFor`).
- [ ] `internal/plugins/static/register.go` - Proven 4a `ConfigRoots` with `*`, `registry.AddConfigNeed("network-instance", ...)`, `OnExecuteInstanceCommand`.
- [ ] `internal/plugins/static/register_interface_use.go` - Proven 4a `InterfaceUse.InInstance` with `SendsPackets: true`.
- [ ] `internal/plugins/static/register_shapes.go` - Proven 4a `command.RegisterDeclaredShapes` + `command.RegisterDeclaredCommandDeclarations` in `init()`.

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
| Per-VRF interface membership validation | `internal/core/networkinstance/interface_use.go` (`InterfaceUse.InInstance`, `SendsPackets`) | Refuses at commit/validate any interface outside the instance that names it or naming a VRF device itself | Extends: `register_interface_use.go` sets `SendsPackets: true` and populates `InInstance` for `network/instance/ospf/interfaces/interface/name` and all OSPFv3 AF interface lists |
| Instance-aware command dispatch | `pkg/plugin/sdk/sdk_callbacks.go` (`OnExecuteInstanceCommand`), `pkg/plugin/rpc/types.go` (`CommandDecl.Instance`), `internal/plugins/static/register_shapes.go` (`RegisterDeclaredCommandDeclarations`) | Routes `<verb> network instance <name> <cmd>` with `sdk.CommandInstance{Name, TableID}` | Extends: `ospf` switches from `OnExecuteCommand` to `OnExecuteInstanceCommand`, marks OSPF commands `Instance: true` in `commandDecls()`, registers them in `register_shapes.go` via `RegisterDeclaredCommandDeclarations`, and dispatches to the matching `vrfOSPF` |
| Table-keyed redistribution registry & export policy | `internal/component/config/redistribute/consumer.go` (`ReregisterConsumer`), `registry.go` (`RouteSource.InstanceRoutes`), `internal/plugins/ospf/redistribute/export.go` (`exportChain`) | Keys redistribution consumers by `(table, name)` with no `UnregisterConsumer`, filters `RouteChangeEntry.Table` per table; OSPF currently holds one global `exportChain` | Extends: adds symmetric `UnregisterConsumer(table, c)` to `consumer.go` (shared with `4g` IS-IS); each `vrfOSPF` registers/unregisters its own `Consumer` on its table with a per-consumer `exportChain`, and emits/replays `Source` batches with `Table: table`; `RegisterOSPFSources` sets `InstanceRoutes: true` |
| Shared IGP filter YANG grouping | `internal/component/policy/yang/ze-policy-conf.yang` (`grouping igp-filter`) | Declares `container filter` with both `import` and `export` chains | Extends: factors `grouping igp-export-filter` (reused by `igp-filter` and by both `ze-ospf-conf.yang` and `4g` `ze-isis-conf.yang` under `/network/instance/*`) so `container export` is never duplicated |
| VRF device follower | `internal/core/vrffollow/follower.go` (`NewFollower`, `Follower.Register`) | Notifies subscribers when a VRF device disappears or returns with a new ifindex | Reused: `ospf` registers one callback per named `vrfOSPF` to close/reopen its OSPFv2/OSPFv3 transports when the VRF device returns (AC-10) |
| VRF-aware BFD client API | `internal/component/bfd/api/events.go` (`SessionRequest.VRF`), `internal/plugins/ospf/bfd_client.go` | BFD opens single-hop sessions in the named VRF loop and preserves them across VRF device recreation (4d) | Extends: `bfdRequestForNeighbor` and `bfdRequestForNeighborV6` populate `SessionRequest.VRF` from the engine's `networkInstance` (AC-18) |
| RFC 6549 multi-instance & RFC 5838 multi-AF managers | `internal/plugins/ospf/multi_instance.go` (`instanceManager`), `register_multiaf.go` (`v6EngineSet`) | Manages multiple OSPFv2 Instance IDs and multiple OSPFv3 AF engines inside one process | Extends: wrapped per VRF inside `map[string]*vrfOSPF` so both extensions work inside every network instance |
| Shared OSPFv3 IPsec XFRM dataplane | `internal/plugins/ospf/ipsec_shared.go` (`sharedIPsecDataplane`, `removeLeftovers`) | Refcounts OSPFv3 XFRM SAs/policies across AF engines and sweeps kernel leftovers on first open | Constrained to default instance: named-instance `v6EngineSet`s omit the IPsec installer (nil) and never construct a `sharedIPsecDataplane` or call `removeLeftovers()`, preventing them from wiping default-instance XFRM SAs/policies while OSPFv3 `ipsec` config is refused in named instances |
| OSPF Graceful Restart state-store keys & opaque consumer carrier | `pkg/zefs/keys.go` (`KeyOSPFGRFact`), `internal/plugins/ospf/gr.go` (`grStorageKey`, `graceOnReceive`), `internal/plugins/ospf/opaque_registry.go` (`registerOpaqueConsumer`), `internal/plugins/ospf/opaque.go` (`deliverOpaque`) | Persists per-engine restart facts under `meta/ospf/gr-fact-{instance}` and dispatches opaque LSAs through a consumer-agnostic process-global registry | Extends: `grStorageKey()` namespaces named instances (`<vrf>-v4-<id>`, `<vrf>-v6-<af>`) while keeping default-instance keys unchanged; `opaqueReceiveFunc` receives the target `*engine` and each consumer registers its instance scope (per-instance for GR, default-only for TE/RI/Ext/SR), keeping the carrier consumer-agnostic |
| RFC 7474 cryptographic auth boot counter | `pkg/zefs/keys.go` (`KeyOSPFAuthBootCount`), `internal/plugins/ospf/boot_count.go` (`bootCounter`) | Persists monotonic router-reboot counter | Reused: one shared process-wide `bootCounter` is shared across all `vrfOSPF` engines so `KeyOSPFAuthBootCount` increments once per router boot |
| Default-instance interface listing | `internal/component/iface/instance_members.go` (`ListDefaultInstanceInterfaces`) | Returns interfaces outside any Ze VRF device | Extends: add sibling `ListInstanceInterfaces(name)` returning the VRF device and members of one named Ze VRF for Router ID derivation |

## Design documents

Derived via `./le spec design documents spec plan/post-release/features/spec-vrf-4f-ospf-in-an-instance.md` (17 derived pages carrying 173 decision rows, plus relied-upon and departed architecture sections and governing RFC checklist requirements).

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/ospf/ospf-4-component-config.md` | Constraints on callers | `internal/plugins/ospf` | "instance (`iface.ListDefaultInstanceInterfaces`), so no address of a named" | departs | Each `vrfOSPF` derives its Router ID from the interfaces of its own network instance via `iface.ListInstanceInterfaces(name)` while default keeps `iface.ListDefaultInstanceInterfaces()` (K-20, AC-2) |
| `docs/architecture/ospf/ospf-10-as-external-asbr.md` | Decisions | `internal/plugins/ospf` | "Loc-RIB change watcher. OSPF runs in-process and shares the `locrib.Default()`" | departs | Each `vrfOSPF` reads and watches the Loc-RIB of its own routing table via `locrib.DefaultTables().Table(table)` (K-9, AC-4) |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | `internal/plugins/ospf` | "transport owns receive-side malformed IPv4 drops before dispatch, counted as" | departs | Transport and engine `ze_ospf_*` metrics gain the `network_instance` label (`default` for the default instance, P-5, AC-8) |
| `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` | Decisions | `internal/plugins/ospf` | "get-or-create by name, so the two transports share one series and the" | departs | Shared `ze_ospf_*` transport metrics gain the `network_instance` label (`default` or VRF name, P-5), and named-instance OSPFv3 transports subscribe to table-filtered `instance-addr-added`/`removed` events and `vrffollow` device-recreation hooks (K-20, AC-2, AC-6) |
| `docs/architecture/ospf/ospf-ext-1-opaque-framework.md` | Decisions | `internal/plugins/ospf` | "Consumers register process-globally at `init()`, not per engine." | departs | Consumer registration remains process-global and consumer-agnostic (carrier names no consumer), but `opaqueReceiveFunc` takes the receiving `*engine` and each registration declares an instance scope (per-instance for Graceful Restart vs default-only for TE/RI/Ext/SR) |
| `docs/architecture/ospf/ospf-13-cli-diag-interop.md` | Decision: OSPF routes are the ospf provider of `show rib` | `internal/plugins/ospf` | "`distance`, `age` and `hidden-reason` are null; `hidden` is false; `table` is" | departs | `show rib ospf` lists all configured instances with `table` set to `default` or `<instance>` (and `attributes.table-id` for named instances), and `show network instance <name> rib ospf` returns only that instance's routes |
| `docs/architecture/ospf/ospf-12-auth.md` | Traps | `internal/plugins/ospf` | "the write runs on one worker per engine (`bootCounter`), outside the plugin" | departs | Under Option B2, all `vrfOSPF` engines in the single `ospf` process share one process-wide `bootCounter` worker against the router-global `zefs.KeyOSPFAuthBootCount` so it increments once per router boot |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | `internal/plugins/ospf` | "**One installer per v6 engine**, hooked into the per-address-family engine" | departs | OSPFv3 IPsec runs in the default instance only (refused in named instances); named-instance `v6EngineSet`s omit the IPsec installer and never construct a `sharedIPsecDataplane` or call `removeLeftovers()`, preventing them from sweeping default-instance XFRM SAs/policies |
| `docs/architecture/iface/management.md` | A host address is an address of the default network instance | `internal/component/iface` | "A feature that chooses or checks an address of its own does it for the default network" | departs | A feature running in a named network instance reads the interfaces of its own instance via `iface.ListInstanceInterfaces(name)` (K-20, AC-2) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/plugins/ospf` | "main table. Two of them, `connected` and `static`, also install the routes of a" | departs | OSPF in a named instance also installs its computed IPv4 and IPv6 routes into the Loc-RIB of that instance's table (K-9, AC-1) |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/plugins/ospf` | "the missing option, `CONFIG_NET_VRF`. Any other key inside an instance (`bgp`, `ospf`, `isis`," | departs | `ospf` becomes an accepted key inside `network { instance <name> }` (K-1, AC-1) |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/ospf` | "Today `show rib`, `show rib connected`, `show rib static`, `show rib rpf`, `show route`," | departs | OSPF's `show`/`clear`/`request` commands and `show rib ospf` also declare `CommandDecl.Instance: true` and answer in named instances (K-7, AC-1) |
| `docs/architecture/bfd.md` | A loop follows the VRF device of its instance | `internal/plugins/ospf` | "A session keeps its discriminator, its counters, its timers, its authentication" | agrees | OSPF BFD clients populate `SessionRequest.VRF` and inherit 4d's VRF-device session continuity without custom BFD recovery logic (AC-3) |
| `docs/architecture/ospf/bfd-client.md` | Decisions | `internal/plugins/ospf` | "Only a path failure tears the adjacency; AdminDown does not." | agrees | Named-instance OSPF BFD clients keep identical RFC 5882 Section 4.2 AdminDown suppression and per-neighbor subscriber teardown |
| `docs/architecture/ospf/ospf-ext-9-graceful-restart.md` | Decisions | `internal/plugins/ospf` | "The restart facts persist through daemon state RPCs" | agrees | Per-VRF GR restart facts persist via SDK `StateGet`/`StatePut` under isolated `<vrf>-v4-<id>` / `<vrf>-v6-<af>` keys while keeping default keys unchanged (AC-8) |
| `docs/architecture/ospf/ospf-ext-12-multi-instance.md` | Decisions | `internal/plugins/ospf` | "An instance manager owns a map of Instance ID to engine." | agrees | Each `vrfOSPF` wraps its own `instanceManager` so RFC 6549 Instance IDs work independently inside each VRF (AC-1) |
| `docs/architecture/static-routes.md` | A route of a network instance goes the same way, in its own table | `internal/plugins/static` | "The engine delivers one section for each instance, with" | agrees | `ospf` follows the exact 4a single-process `network/instance/*/ospf` delivery, `AddConfigNeed`, `localInstanceStores`/`forkedInstanceStores`, and `InterfaceUse.InInstance` pattern |
| `docs/architecture/forked-route-install.md` | A sink per installer, not a remote Loc-RIB | `internal/plugins/ospf` | "A sink names one table in every entry it sends" | agrees | Forked `ospf` opens `routeinstall.NewForTable(runCtx, client, table)` per `vrfOSPF` (AC-1) |
| `standards/rfc/short/rfc5882.md` | Compliance Checklist | `internal/plugins/ospf` | "[RFC5882-4.4-1] [MUST] If multiple control protocols wish to establish BFD sessions with the same remote system for the same data protocol, all MUST share a single BFD session." | agrees | Setting `SessionRequest.VRF` keeps OSPF and other protocols in the same VRF sharing one BFD session while preventing cross-VRF collisions (AC-3) |
| `standards/rfc/short/rfc5882.md` | Compliance Checklist | `internal/plugins/ospf` | "[RFC5882-4.2-1] [SHOULD NOT] If a BFD session transitions from Up state to AdminDown, or the session transitions from Up to Down because the remote system is indicating that the session is in state AdminDown, clients SHOULD NOT take any control protocol action." | agrees | Preserved identically across default and named-instance OSPF BFD subscribers |
| `standards/rfc/short/rfc5881.md` | Compliance Checklist | `internal/plugins/ospf` | "[RFC5881-6-1] [MUST] Implementations MUST ensure that all BFD Control packets are transmitted over the one-hop path being protected by BFD." | agrees | OSPF passes member `Interface` and `VRF` on every single-hop `SessionRequest` so BFD transmits inside the matching VRF (AC-3) |
| `standards/rfc/short/rfc5838.md` | Compliance Checklist | `internal/plugins/ospf` | "[RFC5838-2.3-1] [MUST NOT] Prefixes that don't conform to the AF of an OSPFv3 instance MUST NOT be used in the route computation for that instance." | agrees | Each `vrfOSPF` holds its own `v6EngineSet` with per-AF isolation inside that VRF (AC-1) |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/iface` | "With no daemon running, a command" | agrees | `ospf` is a built-in plugin; external query-mode validation during offline config parsing is unchanged |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/iface` | "Every Ze routing plugin (`bgp`," | agrees | Governs 4f directly: `ospf` stays a single VRF-aware plugin process holding `map[string]*vrfOSPF` across all network instances (Option B2) |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/ospf` | "When a primary link fails, fib-kernel" | agrees | Base LFA works in the instance's Loc-RIB/FIB table; TI-LFA requiring SR labels is refused in named instances (P-11, AC-5) |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/ospf` | "Fast-reroute metrics are split by" | agrees | `ze_ospf_fast_reroute_backups_computed` stays SPF-computed and gains the `network_instance` label (P-5, AC-8) |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/ospf` | "The RIB code the reactor code are" | agrees | 4f adds no new address family; forked OSPF uses `routeinstall.NewForTable` over existing compiled-in families |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The pipe wins: a command path names" | agrees | Instance-scoped OSPF commands keep the pipe model intact (`show network instance red ospf neighbor \| limit ...`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A pipe operation works on the answer of the command before it." | agrees | `show network instance <name> rib ospf` keeps the registered `ospf` protocol-provider hand-off and `show rib` data format |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "When BGP graceful restart is enabled," | agrees | BGP restart marker reservation is untouched; OSPF GR facts stay in `statestore` under `zefs.KeyOSPFGRFact` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "output, a record holding scalar" | agrees | OSPF command rendering keeps the shared `\| text` / `\| table` nested-list layout and unchanged structured JSON/YAML payloads |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "`show bgp peer` and `show bgp family`" | agrees | BGP-specific command retirement; `RegisterChildBoundary` on OSPF parent commands stays unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Interface admin state (`up`/`down`), MTU," | agrees | 4f adds no interface mutation command; `iface.ListInstanceInterfaces` is a read-only helper |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The shell commands `ze interface up`," | agrees | Offline shell interface commands are untouched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Each operational subject owns one" | agrees | Instance-scoped OSPF commands reuse existing rich subject trees and `\| depth` / `\| recursive` pipes without adding subcommands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "are standard pipe commands across" | agrees | OSPF keeps `\| status`, `\| summary`, and `\| limit` uniformly in default and named instances |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "fits the terminal horizontally. Ze" | agrees | OSPF answers use the shared renderer and keep structured formats invariant to terminal width |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Identity-keyed maps no longer exist" | agrees | All OSPF instance answers return row lists, never identity-keyed maps |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "`peer` vs `address` field names" | agrees | BGP peer-row naming rule; OSPF rows keep their declared lowercase kebab-case keys |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Uniform route payload shape and" | agrees | `show rib ospf` and `show network instance <name> rib ospf` keep the uniform `ribrows.Row` shape with OSPF fields under `attributes` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "keys declares one default selector:" | agrees | Existing OSPF `DefaultSelector` declarations in `commandDecls()` apply unchanged to instance-prefixed lines |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "When the one word typed after a" | agrees | View-word rewrite in the dispatcher applies unchanged after `SplitInstance` strips `network instance <name>` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A word left over after a command's" | agrees | Leftover-word refusal in the dispatcher applies unchanged to instance-prefixed OSPF commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Every command declares, for each" | agrees | Existing `registerLimitKinds()` key types apply identically to instance-prefixed OSPF commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "On `show bgp` and `show bgp rib`," | agrees | BGP family value-kind rule; `show rib ospf` keeps registered canonical families |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Before the first release Ze owes" | agrees | 4f adds no backward-compatibility shims or retired-spelling aliases |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A command may not register a view" | agrees | 4f adds no new view/child name clashes |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A configured object whose name" | agrees | Child-command name warning derivation from the command registry is unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The one word typed after `show bgp rib`" | agrees | `show rib ospf` and `show network instance <name> rib ospf` follow the registered protocol-provider selector |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "is pre-processing: it narrows the" | agrees | `\| limit` pre-processing ordering before views stays enforced on all OSPF commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The BGP peers are their own subject," | agrees | BGP peer subject split is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "`show bgp peer` answers the peer" | agrees | BGP peer row shape is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "answers the BGP summary as the" | agrees | BGP summary view placement is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "takes the Junos" | agrees | BGP summary state cell formatting is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "names the configured peer in `name`," | agrees | BGP peer history field naming is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Every operational JSON key and" | agrees | All OSPF JSON keys and table headings stay plain lowercase kebab-case (`network-instance`, `table-id`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "On `show bgp peer`, the default" | agrees | BGP peer default key is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Thomas said (voice-transcribed) “we also" | agrees | BGP `\| limit ip` filter is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "selects peers in remote AS 65001." | agrees | BGP `\| limit asn` filter is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "On `show bgp peer`, `name` selects" | agrees | BGP peer `name` vs `ip` selector split is untouched by OSPF 4f |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A named commit holds announcements" | agrees | BGP commit-announce workflow is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A commit fails when it configures" | agrees | Network instances remain refused on VPP at commit (4a), so `network instance <name> ospf` stays refused on VPP |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A configuration that holds such" | agrees | Same unified data-plane verdict applies across commit, reload, and `ze config validate` |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The VPP firewall verifier, not" | agrees | Firewall VPP verifier is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Every data-plane selector names the" | agrees | OSPF keeps `NeedsDataPlane: true` with `kernel`/`vpp` data-plane naming |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "BGP egress next-hop rewriting belongs" | agrees | BGP export next-hop policy is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Egress export chains configure next-hop" | agrees | BGP export next-hop authoring forms are untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged`" | agrees | BGP built-in next-hop chain steps are untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Within an export chain, explicit" | agrees | BGP export-chain next-hop provenance rules are untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Explicit next-hop addresses in" | agrees | BGP next-hop address handling is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Auto-appended trailing `next-hop:auto` applies only" | agrees | BGP trailing `next-hop:auto` scope is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Every automatic filter-chain member Ze" | agrees | Implied-filter seam is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Ze always starts. The configuration" | agrees | Additional-service startup resilience is unchanged; a missing VRF device after start leaves `vrfOSPF` waiting rather than crashing Ze (AC-6) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The rule of 2026-11-23 above, that" | agrees | Non-essential service data-plane start rule is unchanged; `network/instance` keeps `BootHoldRoots` |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The two rows of 2026-11-26 above" | agrees | OSPF and `network/instance` hold boot as essential routing services; invalid named-instance OSPF configs are refused rather than silently pruned |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Each plugin registers its own implied" | agrees | Superseded by 2026-12-14 row below; 4f adds no `plugin mandatory` declarations |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "When a plugin whose `mandatory`" | agrees | Superseded by 2026-12-14 row below; 4f adds no management-only recovery mode |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Keep existing plugin failure handling." | agrees | 4f keeps existing plugin failure handling and distance-ordered config apply (AC-7) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The reactor's subscriber of `bgp:filter-definition-changed`" | agrees | BGP reactor lock discipline is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The two reactor commands that write" | agrees | BGP reactor write lock release is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "An incomplete BGP peer definition," | agrees | BGP peer failure isolation is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "An accepted configuration commit retries" | agrees | BGP peer commit retry is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A firewall term's `source-address` and" | agrees | Firewall address leaf-lists are untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Table-0 MPLS ingress pushes flow" | agrees | Default-instance OSPF SR keeps table-0 Loc-RIB Prefix-SID push; named instances refuse SR (P-11, AC-5) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Ze provides the built-in `admin`" | agrees | Built-in authz profiles apply identically to `network instance <name> ospf` commands (K-8) |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A BGP prefix-list entry may name" | agrees | Policy address-group references in prefix-lists are untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Ze accepts by default a second" | agrees | BGP shared router-id warning is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Ze never starts with a policy route" | agrees | Rescue-config boot path is untouched by OSPF 4f |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The two 2026-11-26 and 2026-11-29" | agrees | Refused `network instance <name> ospf` startup config text falls back through the existing earlier-configuration rescue path (K-14) |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Every engine operation names the" | agrees | 4f uses existing declared engine RPCs (`route-install`, `execute-command`, `state-get`/`state-put`) with no undeclared operations |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Engine-to-plugin event delivery never drops" | agrees | `iface:instance-addr-added`/`removed` delivery keeps lossless engine-to-plugin event delivery |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "At boot, a plugin that only an" | agrees | OSPF is loaded explicitly by `ospf` or `network/instance/*/ospf` via `AddConfigNeed`, so startup remains fail-closed |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "Narrow exception to the 2026-11-23" | agrees | ExaBGP `AS_SET` grant is untouched by OSPF 4f |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/ospf` | "Each Docker interop suite and scenario" | agrees | `ni-ospf-frr` declares only the Linux VRF kernel capability it requires |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/ospf` | "End the historical 4.2 api-flow" | agrees | Historical ExaBGP 4.2 api-flow fixture is untouched by OSPF 4f |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/plugins/ospf` | "Repair the scoped VPN helper startup" | agrees | Historical ExaBGP VPN helper fixture is untouched by OSPF 4f |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The short form at the edge of the" | agrees | Screen-only edge short form applies automatically to `network instance <name> ospf` via the shared printer |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A list the printer groups into" | agrees | Grouped one-line screen display applies automatically with no custom printer changes |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A validation hint whose line is" | agrees | Config editor validation hint placement is untouched by OSPF 4f |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A deactivated list entry never" | agrees | Shared YANG list-key uniqueness applies unchanged under `network instance <name> ospf` |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "`ze config edit -f` refuses a config" | agrees | Config file-mode edit refusal is untouched by OSPF 4f |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "`connection md5` of a BGP peer," | agrees | BGP TCP-MD5 config rule is untouched by OSPF 4f |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A BGP configuration where the address" | agrees | BGP single-peer-in-dynamic-group validation is untouched by OSPF 4f |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "A duplicate watchdog route, or" | agrees | BGP watchdog startup behavior is untouched by OSPF 4f |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The token-position rule for operational" | agrees | Instance-prefixed OSPF commands follow `<verb> network instance <name> ospf ...` with family as trailing token |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/ospf`, `internal/component/iface` | "The BGP Egress Peer Engineering" | agrees | BGP EPE / LS-export config paths are untouched by OSPF 4f |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init` claims every discovered" | agrees | `ze init` interface discovery is untouched; 4f adds only read-only `iface.ListInstanceInterfaces` |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "`ze init --confirm` takes only" | agrees | `ze init --confirm` interaction is untouched by OSPF 4f |
| `docs/features/interfaces.md` | Design decisions | `internal/component/iface` | "Interface admin state (`up`/`down`), MTU," | agrees | Declarative interface configuration model is untouched by OSPF 4f |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/iface` | "Ze excludes BGP route-flap dampening" | agrees | BGP route-flap dampening exclusion is untouched by OSPF 4f |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/iface` | "Interface and neighbor change re-advertisement" | agrees | BGP interface-change re-advertisement is untouched by OSPF 4f |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/iface` | "The unit of an interface or neighbor" | agrees | BGP candidate-family re-advertisement is untouched by OSPF 4f |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/iface` | "A peer's link scope is published" | agrees | BGP link-scope publication is untouched by OSPF 4f |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/iface` | "A commit that removes an address" | agrees | BGP local-address removal refusal is untouched by OSPF 4f |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/iface` | "The loss of its local address does" | agrees | BGP dormant-peer lifecycle is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "we should use/store the hash of" | agrees | Precompiled YANG hash verification applies automatically when `ze-ospf-conf.yang` is updated |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A fresh download generates the" | agrees | Built-in YANG cache remains generated, never checked into Git |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The interactive CLI and config" | agrees | Interactive CLI keybindings are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The settings a client gives feature" | agrees | OSPF augments `/network-instance:network/network-instance:instance` from its own `ze-ospf-conf.yang` so compiling out `ze_ospf` removes it completely |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "BGP BFD leaves (`strict`, `hold-down`," | agrees | BGP BFD augment is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "BFD client grammar across BGP," | agrees | 4f adds no new inline BFD leaves and reuses the existing `ospf-interface-bfd` grouping; standardizing OSPF/static onto `bfd { profile <name>; }` belongs to its own spec |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A session editor (SSH, attached" | agrees | Session adoption UX is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The adoption offer is by identity" | agrees | Session adoption identity rules are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Adopting requires the `config set`" | agrees | Session adoption permission rules are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Only the sessions of the same user" | agrees | Session adoption scope is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The config editor's session verbs" | agrees | Config editor session verbs are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The allow and deny source lists" | agrees | Service socket source ACLs are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "WireGuard, whose socket the kernel" | agrees | WireGuard firewall source lists are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "`policy { address-group <name> }`" | agrees | OSPF adds no custom address-list container; global `policy` definitions stay shared by name across VRFs |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Refuse the commit: a deny, drop" | agrees | Empty address-group refusal is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "One keyword, `none`, may stand" | agrees | Address-list `none` keyword is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A deny, drop or reject rule whose" | agrees | Literal `[ none ]` acceptance is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "is superseded where it refuses" | agrees | Blocking rule naming a `none` group is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Every named definition a config" | agrees | `policy` remains the single global home for named definitions referenced from every VRF's `ospf filter export` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An address group names each source" | agrees | Address-group `cidr`/`dns` leaf names are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A list may name a defined empty" | agrees | Empty placeholder group in mixed lists is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Keep `address-group` with `cidr`, `port-group`" | agrees | Policy group names are untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A nonempty group with no address" | agrees | Family-incompatible address-group refusal is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The longest matching prefix wins" | agrees | Service ACL longest-prefix rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Equal-length matches on both service" | agrees | Service ACL tie-break rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "A management access change that" | agrees | Management lockout confirmed-commit guard is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Protect the entire `policy` root" | agrees | `policy` root boot-hold protection is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Investigate chained set lookups and" | agrees | IPsec XFRM policy investigation is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An address group has at most one" | agrees | Address-group single-source rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An address group `url` accepts" | agrees | Address-group URL fetching is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Use the group-level `invert yes`" | agrees | Address-group inversion is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "`invert yes` applies to `cidr`," | agrees | Address-group inversion scope is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The 2026-12-12 row above is narrowed" | agrees | Dynamic address-group inversion limit is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Correlated `(source, destination)` 2-tuples stay separate" | agrees | Superseded pair-group row is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Add `external` as a 6th mutually" | agrees | External firewall address-group source is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The two 2026-12-18 rows above are" | agrees | Removal of pair-groups is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "When the same YANG structure or" | agrees | Directly followed: `ze-ospf-conf.yang` factors `container ospf` into one reusable grouping and augments `/network-instance:network/network-instance:instance` via `import` and `uses` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Use `tcp-mss` for the fixed MSS" | agrees | OSPF keeps the `key-chain` leaf spelling unchanged in the shared grouping |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Every service that contacts a configured" | agrees | Outbound server `source-address` rule is untouched; OSPF binds to configured member interfaces |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The source address of the row above" | agrees | Per-server outbound `source-address` rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Ze has no built-in server. It contacts" | agrees | No built-in external server rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "An IPsec peer that Ze connects" | agrees | IPsec peer `local-address` rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "Completion lists the well-known public" | agrees | Public DNS/whois completion rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "On a service that binds its own" | agrees | Listener-bound `source-address listener` rule is untouched by OSPF 4f |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/iface` | "The 2026-12-12 `policy` root protection" | agrees | `policy` root rescue-start protection is untouched by OSPF 4f |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "A reload that changes the certificate" | agrees | Fleet managed-listener TLS reload is untouched by OSPF 4f |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/iface` | "Thomas chose “Allow first provisioning" | agrees | Fleet web offline config editing is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze refuses to run VPP unmanaged." | agrees | VPP lifecycle is untouched; network instances remain Linux kernel-only in Phase 4 |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze knows how to manage and restart an external VPP:" | agrees | VPP process management is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a failure, when the VPP process is alive," | agrees | VPP recovery is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "When VPP could have crashed or stopped forwarding," | agrees | VPP failure propagation is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "One timer: the alive test and the" | agrees | VPP alive-test timer is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "As soon as a loss is declared," | agrees | VPP terminal kill before restart is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Inside the single timer Ze reconnects to the same pidfd-proven process" | agrees | VPP recovery forms are untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Blackholing during the restart is accepted." | agrees | VPP restart withdrawal policy is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "systemd configuration: Ze cannot be" | agrees | VPP systemd adaptation is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Two limits. The alive test and" | agrees | VPP two-limit recovery is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Form (1) adopts on the presence" | agrees | VPP data-presence adoption is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A recovery deadline and a crash-loop" | agrees | VPP crash-loop limit is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal Ze keeps retrying" | agrees | VPP post-withdrawal backoff is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The VPP loss itself triggers no" | agrees | VPP protocol-timer independence is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "API socket whose pidfd does not resolve to the configured systemd unit is" | agrees | VPP foreign-unit reporting is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze's own VPP build is always installed with Ze:" | agrees | VPP packaging is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts only its own VPP, the" | agrees | VPP binary selection is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every Ze patch is ported to VPP" | agrees | VPP v26.06 patching is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Every appliance image carries Ze's" | agrees | Appliance VPP bundling is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "means this: nFPM stays the tool" | agrees | Debian/RPM nFPM packaging is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "VPP is post-release. The first" | agrees | Both VPP and network instances are post-release; 4f stays under `plan/post-release/` and targets Linux kernel VRFs |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze starts VPP only in a way that" | agrees | VPP start control is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Who starts VPP and which VPP runs" | agrees | VPP systemd delegation is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "On a Linux server the `ze` program" | agrees | Embedded VPP extraction is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Without Ze's own VPP, Ze refuses" | agrees | VPP backend refusal is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "A DEB, an RPM and every other package" | agrees | Single-binary packaging is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "Ze does not work with a VPP that" | agrees | Non-Ze VPP refusal is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "The time between two tries to start" | agrees | VPP start retry cap is untouched by OSPF 4f |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/component/iface` | "After a withdrawal for repeated" | agrees | VPP post-crash-loop soak wait is untouched by OSPF 4f |
| `docs/architecture/provisioning/image-server.md` | Design decisions | `internal/component/iface` | "An enabled image server names the" | agrees | Image-server listener binding is untouched; OSPF interfaces remain explicitly configured per area |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH" | agrees | BGP FlowSpec encoding is untouched by OSPF 4f |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/iface` | "A condition-flip rebuild of a direct" | agrees | BGP direct-row rebuild revision is untouched by OSPF 4f |
| `docs/features/dns-resolver.md` | Design decisions | `internal/component/iface` | "Ze itself never reads or uses `resolv.conf`" | agrees | DNS resolver configuration is untouched by OSPF 4f |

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
1. `ze-ospf-conf.yang` factors `grouping ospf-config` (without `filter`) and augments `/network-instance:network/network-instance:instance` with `container ospf` using `ospf-config` plus `policy:igp-export-filter` (factored in `ze-policy-conf.yang` and shared with `4g` IS-IS), while top-level `container ospf` uses `ospf-config` plus `policy:igp-filter`.
2. `registry.AddConfigNeed("network-instance", ...)` loads `ospf` whenever any network instance contains an `ospf` block.
3. Config verification parses top-level `ospf` and each `network/instance/*/ospf` section independently, refusing default-instance-only features (`segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`, `ldp-sync`, and OSPFv3 `ipsec`) in named instances, validating BFD opt-ins and unnumbered network types per instance, and deriving missing Router IDs strictly from the instance's own interfaces.
4. `InterfaceUse.InInstance` verifies every interface named under an instance's OSPFv2 and OSPFv3 blocks belongs to that instance.
5. `sdk.ConfigTx` holds the full multi-instance transaction map (`map[string]ospfInstanceTxConfig`) so apply and rollback reconcile added, changed, and removed `vrfOSPF` entries atomically with self-undo on partial failure.
6. Each `vrfOSPF` wires its `instanceManager` and `v6EngineSet` to its table's Loc-RIB (`locrib.DefaultTables().Table(table)`) or forked sink (`routeinstall.NewForTable(ctx, p, table)`), its table's redistribution consumer and producer, its VRF-tagged BFD client, its VRF-filtered address events, its VRF-namespaced GR state keys, and its `vrffollow.Follower` callback.
7. `OnExecuteInstanceCommand` looks up the target `vrfOSPF` by `instance.Name` (defaulting to the default instance when empty) and executes the show/clear/request/show-rib handler against only that VRF's engines.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ `ospf` plugin | `sdk.ConfigSection` carrying `Root`, `NetworkInstance`, `Table`, `Interfaces` | Yes |
| `ospf` plugin ↔ Engine (forked routes) | `routeinstall.NewForTable(ctx, p, table)` over `route-install` / `route-remove` RPC with `table-id` | Yes |
| `ospf` plugin ↔ Engine (commands) | `OnExecuteInstanceCommand` with `sdk.CommandInstance` | Yes |
| `ospf` plugin ↔ Engine (state store) | SDK `StateGet`/`StatePut` for per-VRF `zefs.KeyOSPFGRFact` and global `zefs.KeyOSPFAuthBootCount` | Yes |
| `ospf` plugin ↔ `bfd` component | `bfdapi.SessionRequest` with `VRF` set to the engine's `networkInstance` | Yes |
| `ospf` plugin ↔ `redistribute` | `configredist.ReregisterConsumer(table, consumer)` and `redistevents.RouteChangeEntry{Table: table}` | Yes |
| `ospf` plugin ↔ `iface` / kernel | Raw IPv4/IPv6 sockets bound per member interface; `instance-addr-added`/`removed` events; `vrffollow` device-recreation notifications | Yes |

### Changed-Wire Census

No OSPF protocol wire format (RFC 2328, RFC 5340, RFC 5838, RFC 6549) changes; OSPF packets on member interfaces carry identical IPv4/IPv6 headers, multicast destinations, and LSA encodings inside a VRF. Internal RPC/event wires (`sdk.ConfigSection`, `route-install`, `execute-command`, `redistevents.RouteChangeEntry`, `bfdapi.SessionRequest`, `ifaceevents.EventInstanceAddrAdded`/`Removed`) were already extended in Phases 4a and 4d; below are all writer and reader carriers of each wire touched by 4f.

**Search evidence:** Searched `internal/plugins/ospf/`, `internal/plugins/redistribute/`, `internal/plugins/iface/`, `internal/component/bfd/`, `internal/component/plugin/server/`, and `pkg/plugin/sdk/` with `rg` for `routeinstall.New`, `locrib.Default`, `ReregisterConsumer`, `handleBatch`, `EventAddrAdded`, `EventInstanceAddrAdded`, `KeyOSPFGRFact`, `EnsureSession(`, `OnExecuteCommand`, `OnExecuteInstanceCommand`, and `ForwardToPlugin`. Positive controls confirmed: `internal/plugins/ospf/spf_wiring.go` (`initSPF`), `internal/plugins/ospf/default.go` (`watchDefaultRoute`, `hasNonOSPFDefault`), `internal/plugins/ospf/register.go` (`runOSPFEngine`), `internal/plugins/ospf/transport/transport.go` (`subscribeIfaceEventsWithRescan`), `internal/plugins/ospf/gr.go` (`grFactKey`), `internal/plugins/redistribute/redistribute.go` (`handleBatch`), `internal/plugins/iface/netlink/monitor_instance_linux.go` (`EventInstanceAddrAdded`), `internal/component/bfd/bfd.go` (`pluginService.EnsureSession`), and `internal/component/plugin/server/command.go` (`ForwardToPlugin`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `redistevents.RouteChangeEntry.Table` | writer | `internal/plugins/ospf/redistribute/source.go` (`emitDelta`, `addEntry`) | Currently stamps `networkinstance.DefaultTableID` (254) unconditionally | Change: stamp the owning `vrfOSPF`'s table ID (254 or 1000..1999) in both deltas and `Replay` |
| `redistevents.RouteChangeEntry.Table` | reader | `internal/plugins/redistribute/redistribute.go` (`handleBatch`, `handleReplayBatch`), `internal/component/config/redistribute/consumer.go` (`ReregisterConsumer`, `UnregisterConsumer`) | Already filters routes by `entry.Table` and dispatches only to consumers registered for that table (4a) | Preserve reader behavior; add `UnregisterConsumer(table, c)` so removed VRF instances unregister cleanly |
| `bfdapi.SessionRequest.VRF` | writer | `internal/plugins/ospf/bfd_client.go` (`bfdRequestForNeighbor`), `internal/plugins/ospf/bfd_client_v6.go` (`bfdRequestForNeighborV6`) | Currently leaves `VRF` empty on both IPv4 and IPv6 requests | Change: populate `VRF` from the engine's `networkInstance` (empty for default, instance name for named) |
| `bfdapi.SessionRequest.VRF` | reader | `internal/component/bfd/bfd.go` (`pluginService.EnsureSession`, `loopFor`) | Already normalizes `VRF` via `Canonical` and opens/joins a session on the named VRF's `Loop` (4d) | Preserve: no change needed |
| `iface:instance-addr-added` / `removed` | writer | `internal/plugins/iface/netlink/monitor_instance_linux.go` (`emitInstanceAddrEvent`) | Already publishes `InstanceAddrPayload` carrying `Name`, `Family`, and `TableID` for named-instance interfaces (4a) | Preserve: no change needed |
| `iface:instance-addr-added` / `removed` | reader | `internal/plugins/ospf/transport/transport.go` & `internal/plugins/ospf/v3/transport/transport.go` (`SubscribeIfaceEvents`) | OSPFv2 currently subscribes only to default-instance `addr-added`/`addr-removed`; OSPFv3 subscribes only to `iface.Subscribe` link events | Change: named-instance OSPFv2 and OSPFv3 transports subscribe to `instance-addr-added`/`removed` filtered by their VRF table ID; default keeps `addr-added`/`removed` |
| `zefs.KeyOSPFGRFact` | writer | `internal/plugins/ospf/gr.go` (`grFactKey`, `grStorageKey`), `internal/plugins/ospf/gr_nvs.go` (`writeRestartFact`) | Currently formats `meta/ospf/gr-fact-v4-<id>` and `v6-<af>` without an instance prefix | Preserve default keys byte-for-byte; prefix named instances (`<instance>-v4-<id>`, `<instance>-v6-<af>`) |
| `zefs.KeyOSPFGRFact` | reader | `internal/plugins/ospf/gr_nvs.go` (`resumeFromNVS`), `internal/plugins/ospf/doctor.go` (`checkGRState`), `internal/component/plugin/server/dispatch_state.go` (daemon state RPC) | Reads `grFactKey()` on engine start/resume and inspects `KeyOSPFGRFact` keys in doctor | Change: `grFactKey()` matches writer key; doctor inspects default and named-instance keys |
| `ze-plugin-engine:execute-command` | writer | `internal/component/plugin/server/command.go` (`Dispatcher.ForwardToPlugin`) | Already forwards `CommandInstance{Name, TableID}` when `CommandDecl.Instance` is true (4a) | Preserve: no change needed; `internal/plugins/ospf/register_shapes.go` registers `CommandDecl` in-core via `command.RegisterDeclaredCommandDeclarations` |
| `ze-plugin-engine:execute-command` | reader | `internal/plugins/ospf/register.go` (`runOSPFEngine`), `pkg/plugin/sdk/sdk_callbacks.go` (`OnExecuteInstanceCommand`) | Currently registers `OnExecuteCommand`, which refuses non-default instances via `refuseInstance` | Change: switch to `OnExecuteInstanceCommand`, mark OSPF `CommandDecl` entries `Instance: true`, and dispatch to the matching `vrfOSPF` |
| `ze-plugin-engine:route-install` / `route-remove` | writer | `internal/plugins/ospf/spf_wiring.go` (`initSPFWithLocRIB`), `internal/core/rib/routeinstall/sink.go` (`NewForTable`) | Forked OSPF currently calls `routeinstall.New(runCtx, client)` (hardcodes table 254) | Change: call `routeinstall.NewForTable(runCtx, client, table)` per `vrfOSPF` |
| `ze-plugin-engine:route-install` / `route-remove` | reader | `internal/component/plugin/server/dispatch_route.go` (`applyRouteInstall`, `applyRouteRemove`) | Already validates `table-id` (254 or 1000..1999) and writes `locrib.DefaultTables().Table(table)` (4a) | Preserve: no change needed |

### Integration Points
- `internal/plugins/networkinstance` — receives `registry.AddConfigNeed` from `ospf` and YANG augment onto `/network-instance:network/network-instance:instance` (zero edits to `networkinstance` itself).
- `internal/core/rib/locrib` & `internal/core/rib/routeinstall` — per-VRF table lookup and forked sink creation.
- `internal/component/config/redistribute` — per-table `ReregisterConsumer` / symmetric `UnregisterConsumer(table, c)` (shared with `4g` IS-IS) and `InstanceRoutes: true` source declaration.
- `internal/component/bfd/api` — `SessionRequest.VRF` populated per engine.
- `internal/core/vrffollow` — device-loss and device-recreation recovery per named instance.
- `internal/component/iface` — per-instance interface listing for Router ID derivation (`ListInstanceInterfaces`) and `instance-addr-added`/`removed` events.
- `internal/component/policy` & `internal/component/policy/yang` — `grouping igp-export-filter` in `ze-policy-conf.yang` (shared with `4g` IS-IS) reused under `/network/instance/*/ospf`, `policy.MustRegisterRouteChainPath` for `network/instance/*/ospf/filter/export/filters`, and per-VRF `ospf filter export` compilation stored per `vrfOSPF` on its `ospfredistribute.Consumer` (global `policy` definitions shared by name across VRFs); `filter import` is omitted from `/network/instance/*/ospf` because `policy.RIBImport` / `ribpolicy.Snapshot` is currently table-agnostic.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config enters via `sdk.ConfigSection` (`internal/plugins/ospf/instance_config.go` `parseInstanceSectionConfigs`), SPF installs into `locrib.DefaultTables().Table(table)` or `routeinstall.NewForTable` (`internal/plugins/ospf/spf_wiring.go` `initSPFWithLocRIB`), and commands route through `OnExecuteInstanceCommand` (`internal/plugins/ospf/vrf_runtime.go` `vrfRuntime.executeCommand`) |
| No unintended coupling (components stay isolated) | Yes | Zero imports of `internal/plugins/ospf` in `internal/plugins/networkinstance`, `internal/component/plugin/server`, `internal/component/bfd`, `internal/component/iface`, or `internal/component/config/redistribute` |
| No duplicated functionality (extends existing, does not recreate) | Yes | `vrfOSPF` wraps existing `instanceManager` and `v6EngineSet`, reuses `vrffollow.New`, `routeinstall.NewForTable`, `policy:igp-export-filter`, and `configredist.ReregisterConsumer` / `UnregisterConsumer` |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Packet RX/TX wire paths in `internal/plugins/ospf/transport/` and `internal/plugins/ospf/v3/transport/` are unchanged; VRF scoping adds only address-event table filtering and `network_instance` metric labels |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | YANG augment in `ze-ospf-conf.yang`, `registry.AddConfigNeed("network-instance", ...)` in `internal/plugins/ospf/register.go`, `InterfaceUse.InInstance` in `internal/plugins/ospf/register_interface_use.go`, `CommandDecl.Instance: true` + `command.RegisterDeclaredCommandDeclarations` in `internal/plugins/ospf/register_shapes.go`, `policy.MustRegisterRouteChainPath` in `internal/plugins/ospf/export_chain.go`, and `InstanceRoutes: true` in `internal/plugins/ospf/redistribute/source.go` all self-register |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `internal/plugins/networkinstance/`, `internal/component/config/`, `internal/component/plugin/server/`, and `internal/plugins/redistribute/` via `rg`; core derives OSPF instance support dynamically from YANG augment, `AddConfigNeed`, `InterfaceUse`, `CommandDecl.Instance`, `configredist.Source.InstanceRoutes` (guarded by `TestInstanceRouteSourcesAreThoseThatStateThem`), and `policy.MustRegisterRouteChainPath` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Raw IPv4 OSPF sockets (`IP_ADD_MEMBERSHIP` / `SO_BINDTODEVICE` on member interface) and raw IPv6 OSPFv3 sockets (`IPV6_JOIN_GROUP` / `IPV6_PKTINFO` on member interface) operate inside a Linux VRF when bound to a VRF member interface without binding directly to the VRF master device | Parent spec A-3; `internal/plugins/ospf/transport/backend_linux.go`, `v3/transport/backend_linux.go` | Must also bind or adjust socket options when a member is enslaved to a VRF master | `INTEROP_SCENARIO=ni-ospf-frr ./le test integration interop` at `92a00fabaa` (`1 passed, 0 failed`, `3m19s`) against FRR 10.7.1 + `./le test qemu ci test test/draft/plugin/ni-ospf.ci` on Linux 7.4.0-ze (`ALL PHASES PASSED`) | confirmed |
| A-2 | `ListInstanceInterfaces(name)` fits cleanly beside `ListDefaultInstanceInterfaces()` in `internal/component/iface/instance_members.go` using `ListInterfaces()` + `vrfnet.LinkKindVRF` / `vrfnet.OwnedAliasPrefix` matching | Verified in `internal/component/iface/instance_members.go` and `internal/core/vrfnet/members.go`; parent K-20 | Derive via `iface.ListInterfaces()` + `vrfnet` helper directly | `TestListInstanceInterfaces` (`internal/component/iface/instance_members_test.go`) and `TestOSPFRouterIDDerivedFromInstanceOnly` (`internal/plugins/ospf/instance_runtime_test.go`), plus offline config fallback (`deriveRouterIDFromConfig` in `internal/plugins/ospf/instance_config.go`, commit `92a00fabaa`) | confirmed |
| A-3 | `ospf filter export` scopes cleanly per `vrfOSPF` by using `policy:igp-export-filter` (shared with `4g` IS-IS), `policy.MustRegisterRouteChainPath`, and moving `exportChain` from package-global onto `ospfredistribute.Consumer`, while `filter import` is omitted from `/network/instance/*/ospf` (matching `4a` `static` and `4g` `isis`) because `policy.RIBImport` (`internal/component/policy/rib_compile.go`) compiles one table-agnostic `ribpolicy.Snapshot` | Verified in `internal/plugins/ospf/redistribute/export.go`, `internal/component/policy/yang/ze-policy-conf.yang`, and `internal/component/policy/rib_compile.go` | Extend `ribpolicy.Snapshot` per table if per-VRF import filtering is later requested | `TestOSPFInstanceExportChainIsolated` (`internal/plugins/ospf/instance_runtime_test.go`), `TestOSPFInstanceRefusesSegmentRoutingAndOpaque` (`internal/plugins/ospf/instance_config_test.go`), and `test/plugin/ni-ospf.ci` per-VRF export filter phase | confirmed |
| A-4 | Adding the `network_instance` label to all `ze_ospf_*` metrics works across `engine`, `transport`, `v3/transport`, `bfd_client`, `gr`, and `redistribute/consumer` with single-registry dedup between OSPFv2 and OSPFv3 | Audited every `ze_ospf_*` registration site across `internal/plugins/ospf/`; parent P-5 | Update label lists and `metrics_doc_test.go` / `docs/plugin-development/metrics.md` together | `TestOSPFInstanceMetricsLabel` (`internal/plugins/ospf/instance_phase4_test.go`), `TestOSPFMetricsDocumentedAndInstanceLabeled` (`internal/plugins/ospf/metrics_doc_test.go`), and `test/plugin/ni-ospf.ci` Prometheus scrape phase | confirmed |
| A-5 | `ospf` command proxies in `cmd_show.go` forward `CommandInstance` through `d.ForwardToPlugin` automatically when `CommandDecl.Instance` is true AND `register_shapes.go` calls `command.RegisterDeclaredCommandDeclarations(commandDecls())` (matching `internal/plugins/static/register_shapes.go`) | Verified in `internal/plugins/static/register_shapes.go` and `internal/component/plugin/server/command.go` (`ForwardToPlugin`) | Wire explicit instance forwarding in `cmd_show.go` if any proxy drops it | `TestOSPFInstanceCommandsAndShowRIB` (`internal/plugins/ospf/instance_phase4_test.go`) and `test/plugin/ni-ospf.ci` CLI views + `show network instance red rib ospf` + bare `show rib ospf` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Shared mutable globals and process-wide kernel sweeps in `internal/plugins/ospf/` leak or destroy state across VRFs. Design audit identified: `redistribute/export.go` `exportChain` (must move onto `*Consumer`), `opaque_registry.go` `opaqueConsumers` (`opaqueReceiveFunc` must take receiving `*engine` + instance-scope tag: per-instance for GR, default-only for TE/RI/Ext/SR), `srWire`/`srLabelSources` (default-instance-only), `boot_count.go` `bootCounter` (share one process-wide counter so `KeyOSPFAuthBootCount` increments once per boot), and `ipsec_shared.go` `sharedIPsecDataplane` (a fresh `sharedIPsecDataplane` in a named-instance `v6EngineSet` would run `removeLeftovers()` and wipe active default-instance OSPFv3 XFRM SAs/policies!) | Routes, external LSAs, GR helper sessions, export filters, or default-instance OSPFv3 IPsec XFRM entries disturbed in two-VRF tests | Move `exportChain` onto `*Consumer`, pass `*engine` + instance-scope tag in `opaqueConsumers` (keeping carrier consumer-agnostic), gate SR/opaque consumers to default instance only, share one `bootCounter` per process, and leave IPsec installer nil (no `sharedIPsecDataplane`) in named-instance `v6EngineSet`s |
| R-2 | Deleting a VRF device externally leaves stale raw sockets or wedged neighbor state when the VRF device returns with a new ifindex | `ni-ospf` AC-10 test fails to re-establish Full adjacency after VRF delete/recreate | Drive `vrffollow.Follower` per named `vrfOSPF` to close/reopen active transports on device index change, verified under `test/plugin/ni-ospf.ci` |
| R-3 | Reload removing one VRF's `ospf` block leaves behind its redistribution consumer, `vrffollow` registration, Loc-RIB routes, or default-route watcher | Stale routes or leaked goroutines after reload removal | Add `configredist.UnregisterConsumer(table, c)` and tie consumer unregister, `vrffollow` withdraw, replay unsub, and `shutdownAll` strictly to `vrfOSPF.close()` inside `ConfigTx` reconcile and rollback |
| R-4 | Redistributed routes from `red` leak into default-instance OSPF or vice versa, or `default-information originate` reacts to another VRF's default route | Cross-VRF prefix appears in `show ospf database` | Enforce per-table `ReregisterConsumer(table, ...)`, per-table `Source` (`Table: table`), and per-table `locrib.DefaultTables().Table(table)` watcher |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | OSPF adjacencies or routes in the default instance could be disturbed, or customer VRF routes could leak across routing tables. |
| How is it reverted? | Single-commit revert of 4f; configs with `network { instance <name> { ospf } }` are then refused at parse time while default-instance OSPF stays unaffected. |
| Who else touches this path? | `spec-vrf-4g-isis-in-an-instance` (independent sibling), `spec-vrf-4e-2-bgp-in-an-instance.md` (shares `redistribute`, `vrffollow`, `ni-bfd-clients.ci`), `spec-vrf-5-dynamic.md` (graceful VRF drain and table-ID change). |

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
| AC-5 | (Parent AC-28, P-11) `red` configures `segment-routing`, `fast-reroute { mode ti-lfa }`, `opaque`, `extended-prefix`, `extended-link`, `traffic-engineering`, `router-address`, `router-information`, `ldp-sync`, or OSPFv3 `ipsec` under `ospf`, OR writes `filter import` under `red`'s `ospf`, OR references an interface outside `red` (or a VRF device name); meanwhile default-instance OSPFv3 runs with active IPsec XFRM SAs/policies while `red`'s OSPFv3 starts | Commit, reload, and `ze config validate` refuse each default-only feature with an operator error naming the full config path, why it runs in the default instance only, and the exact `delete` fix (and schema refuses `filter import`; `InterfaceUse.InInstance` refuses foreign/VRF-device interfaces). Starting `red`'s OSPFv3 engine leaves default-instance OSPFv3 XFRM SAs and policies completely intact (never triggers `removeLeftovers()`) | The exact same blocks remain accepted under top-level `ospf`, and `filter { export ... }` plus base `fast-reroute { mode lfa }` remain accepted inside `red` |
| AC-6 | (Parent AC-10, AC-30) (a) VRF device `red` is absent at startup; (b) VRF device `red` is deleted externally while OSPF is running and later recreated with the same table and a new ifindex; (c) while `red` is missing, a commit adds `ospf` to `red` | (a) Interfaces create `red` before OSPF activates; OSPF opens cleanly. (b) OSPF stays running, `show doctor` reports the missing device, default-instance OSPF keeps its adjacencies, and `red`'s OSPF reopens automatically via `vrffollow` when `red` returns with no commit. (c) Commit recreates `red` in Zone 2 before OSPF applies in Zone 3 (or refuses if another device type holds the name `red`) | Adjacencies across the deleted VRF device drop while the device is gone and re-form when it returns |
| AC-7 | (Parent AC-25, K-13) Router starts and commits with SSH in `mgmt`, BGP, and OSPF across default and named instances | Interfaces and SSH apply before routing; `ospf` activates/applies at its configured `rib distance ospf` (110) step after BGP (20), reconciling all VRF OSPF instances within the single `ospf` step without adding per-VRF stagger delays | None: single-process `ospf` always activates and applies in one distance step after interfaces, SSH, and lower-distance protocols |
| AC-8 | (Parent P-5 & GR keys) OSPF runs in default and `red` with Prometheus metrics enabled and Graceful Restart restarter and helper enabled in both | Every `ze_ospf_*` metric series carries `network_instance="default"` or `network_instance="red"`. Graceful Restart facts persist under distinct keys (`meta/ospf/gr-fact-v4-0` vs `meta/ospf/gr-fact-red-v4-0`, and OSPFv3 equivalents) so a restart or cancel in `red` never overwrites or clears the default instance's restart fact, and an OSPFv2 Grace-LSA received in `red` drives only `red`'s helper session | `zefs.KeyOSPFAuthBootCount` remains router-global and increments once per process boot via a shared `bootCounter` |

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
| `TestOSPFInstanceConfigNeedAndDelivery` | K-1, K-2, K-3: `network/instance/*/ospf` loads `ospf` via `AddConfigNeed` and delivers isolated per-VRF sections | PASS |
| `TestOSPFInstanceRefusesSegmentRoutingAndOpaque` | AC-5 (AC-28, P-11): `segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `traffic-engineering`, `router-address`, `router-information`, `ldp-sync`, and OSPFv3 `ipsec` refused in named instances with path + fix; accepted at top level; starting a named-instance `v6EngineSet` never invokes `sharedIPsecDataplane.removeLeftovers()` | PASS |
| `TestOSPFInstanceInterfaceOutsideRefused` | AC-5: `InterfaceUse.InInstance` refuses OSPFv2 and OSPFv3 interfaces outside the instance | PASS |
| `TestOSPFRouterIDDerivedFromInstanceOnly` | AC-2 (AC-23, K-20): Router ID derives strictly from the VRF's own interfaces | PASS |
| `TestListInstanceInterfaces` | A-2, K-20: `iface.ListInstanceInterfaces(name)` returns only the Ze-owned VRF device and its enslaved members without leaking default or other VRF interfaces | PASS |
| `TestOSPFFollowsAddressesOfItsInstance` | AC-2 (AC-23, K-20): `instance-addr-added`/`removed` for table 1001 drives `red`, while default `addr-added` and other tables are ignored | PASS |
| `TestOSPFInstanceSPFUsesOwnLocRIBAndForkedSink` | AC-1, K-9: in-process uses `locrib.DefaultTables().Table(table)` and forked uses `routeinstall.NewForTable(ctx, p, table)` | PASS |
| `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB` | AC-4: `hasNonOSPFDefault` and `watchDefaultRoute` inspect/watch only the VRF's table | PASS |
| `TestOSPFInstanceRedistributionIsolation` | AC-4 (AC-21, K-9): per-table `ReregisterConsumer`/`UnregisterConsumer` and `Source` (`Table: table`) + `InstanceRoutes: true` | PASS |
| `TestUnregisterConsumerMatchesInstanceOnly` | `internal/component/config/redistribute`: `UnregisterConsumer(table, c)` removes only the matching consumer instance and never drops a newer replacement | PASS |
| `TestOSPFInstanceExportChainIsolated` | A-3, R-1: per-consumer `exportChain` on `ospfredistribute.Consumer` isolates `ospf filter export` between VRFs | PASS |
| `TestOSPFClientBFDSessionFollowsInstance` | AC-3 (AC-18): `bfdRequestForNeighbor` and `bfdRequestForNeighborV6` populate `VRF` from engine's `networkInstance` | PASS |
| `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal` | AC-8: `grFactKey()` isolates named instances while keeping default keys unchanged and `KeyOSPFAuthBootCount` global | PASS |
| `TestOSPFInstanceCommandsAndShowRIB` | AC-1: `OnExecuteInstanceCommand` routes `show`/`clear`/`request` and `show rib ospf` to the target `vrfOSPF` | PASS |
| `TestOSPFInstanceMetricsLabel` | AC-8 (P-5): `ze_ospf_*` metrics carry `network_instance` label (`default` or VRF name) | PASS |
| `TestOSPFInstanceRollbackAndRemoval` | R-3: `ConfigTx` rollback and removal of a VRF `ospf` block cleanly tears down engines, consumers, watchers, and `vrffollow` registrations | PASS |
| `TestOSPFInstanceAppliesAfterInterfaces` | AC-6, AC-7 (AC-25, AC-30, K-10): commit adding `ospf` to `red` recreates lost VRF device in Zone 2 before OSPF applies in Zone 3 | PASS |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `section.Table` (named instance) | 1000..1999 | 1999 | 999 (and 0 refused) | 2000 |
| RFC 6549 `instance-id` inside a VRF | 0..255 | 255 | N/A (uint8) | N/A |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-ospf` | `test/plugin/ni-ospf.ci` | AC-1, AC-10, AC-21, AC-23, AC-25, AC-28, AC-30 for OSPFv2 and OSPFv3 in named instances | PASS |
| `ni-bfd-clients` | `test/plugin/ni-bfd-clients.ci` | AC-18 OSPF interface BFD session in `red` alongside default instance | PASS |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ni-ospf-frr` | `test/interop/scenarios/` | FRR | OSPFv2 and OSPFv3 Full adjacencies, route exchange, and table 1001 installation inside a Linux VRF against FRR `router ospf vrf red` / `router ospf6 vrf red` (AC-23, A-1/A-3) | PASS |

## Subsystems changed
- `internal/plugins/ospf` - Multi-VRF `vrfOSPF` container, `ConfigRoots` + `AddConfigNeed`, per-VRF `ConfigTx`, Loc-RIB/forked route install, default-route watcher, BFD `VRF` propagation, GR key namespacing, `vrffollow` integration, `InterfaceUse.InInstance`, `OnExecuteInstanceCommand`, `network_instance` metric labels, and SR/opaque refusal in named instances
- `internal/plugins/ospf/redistribute` - `InstanceRoutes: true`, per-table `Source` (`Table: table`) and replay scoping
- `internal/plugins/ospf/transport` - Per-instance `instance-addr-added`/`removed` event filtering, `network_instance` metric labels, and transport reopen hook for `vrffollow`
- `internal/plugins/ospf/v3/transport` - Per-instance `instance-addr-added`/`removed` event filtering, `network_instance` metric labels, and transport reopen hook for `vrffollow`
- `internal/plugins/ospf/yang` - `ze-ospf-conf.yang` `grouping ospf-config` and `/network-instance:network/network-instance:instance` augment (reusing `policy:igp-export-filter`)
- `internal/component/policy/yang` - Factor `grouping igp-export-filter` in `ze-policy-conf.yang` (reused by `grouping igp-filter` and by both `ze-ospf-conf.yang` and `4g` `ze-isis-conf.yang` under `/network/instance/*`)
- `internal/component/config/redistribute` - Add symmetric `UnregisterConsumer(table uint32, c RedistConsumer) bool` in `consumer.go` (shared with `4g` IS-IS) for clean VRF removal on reload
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
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/operations.md` |
| 4 | API/RPC added/changed? | No | Uses existing OSPF proxy RPCs and 4a `ExecuteCommandInput.Instance` (`docs/architecture/api/commands.md` unchanged) |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` (note `ospf` runs in named network instances alongside `static`) |
| 6 | Has a user guide page? | Yes | `docs/guide/ospf.md`, `docs/guide/network-instances.md`, `docs/guide/redistribution.md` |
| 7 | Wire format changed? | No | OSPF wire format is unchanged |
| 8 | Plugin SDK/protocol changed? | No | Uses existing 4a SDK `OnExecuteInstanceCommand` and `ConfigSection` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Existing RFC summaries (`rfc2328`, `rfc5340`, `rfc5838`, `rfc6549`, `rfc3623`, `rfc5187`, `rfc5881`, `rfc5882`, `rfc7474`) stay accurate |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and interop lab infrastructure |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/data/comparisons/nos.json`, `website/compare/nos.md`, `website/compare/igp.md` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/ospf/ospf-4-component-config.md`, `docs/architecture/ospf/ospf-3-ip-transport.md`, `docs/architecture/ospf/ospfv3-3-ipv6-transport.md`, `docs/architecture/ospf/ospf-10-as-external-asbr.md`, `docs/architecture/ospf/ospf-12-auth.md`, `docs/architecture/ospf/ospf-13-cli-diag-interop.md`, `docs/architecture/ospf/ospf-ext-1-opaque-framework.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `docs/architecture/forked-route-install.md`, `docs/architecture/iface/management.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/cli/command-namespacing.md` |
| 13 | Route metadata keys added/changed? | No | No new route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` (`network_instance` label on `ze_ospf_*`) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/features/interfaces.md` (VRF capability row states routing protocols run in default only) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Verified via `./le spec citation anchors spec plan/post-release/features/spec-vrf-4f-ospf-in-an-instance.md`; every departed anchored doc is listed in row 12 and `### Documents departed from` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/ospf.md`, `docs/guide/network-instances.md`, `docs/guide/redistribution.md`, `website/use-cases/igp-edge/index.md` |

### Public Pages (BLOCKING when an operator sees the change)
Search run: `./le doc pages list path internal/plugins/ospf` (known ties: `docs/guide/ospf.md`, `docs/guide/configuration.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, `docs/guide/network-instances.md`, `docs/plugin-development/metrics.md`, `features/ospf.md`, `website/compare/igp.md`, `website/compare/nos.md`, `website/use-cases/igp-edge/index.md`) plus `rg` across `features/`, `docs/guide/`, `docs/features/`, `docs/plugin-development/`, `website/compare/`, `website/use-cases/`, and `website/data/comparisons/` for `ospf`, `default instance`, `network instance`, and `VRF`.

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/ospf.md` | `network-instance.md` states routing protocols work in the default instance only; `ospf.md` omits named network instance support and FRR VRF interop evidence | Phase 5 |
| User documentation (`docs/guide/`, `docs/features/`, `docs/plugin-development/`) | `docs/guide/ospf.md`, `docs/guide/network-instances.md`, `docs/guide/configuration.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, `docs/guide/redistribution.md`, `docs/features/interfaces.md`, `docs/plugin-development/metrics.md` | `ospf.md` says "OSPF runs in the default instance only"; `network-instances.md` and `redistribution.md` list `ospf` and `import ospf` as default-only; `interfaces.md` VRF row says routing protocols run in default only; `metrics.md` omits the `network_instance` label on `ze_ospf_*`; `configuration.md`/`operations.md`/`plugins.md` omit `network instance <name> ospf` examples and commands | Phase 5 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/igp-edge/index.md` | Add note/cross-link if VRF OSPF edge deployment is mentioned; checked all `website/use-cases/` pages via `rg` for `ospf` (no other use-case page states OSPF is default-only) | Phase 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/data/comparisons/nos.json`, `website/compare/nos.md`, `website/compare/igp.md` | `nos.json` and `nos.md` state "no routing protocol" runs in a network instance; `igp.md` needs to reflect OSPF running inside named network instances | Phase 5 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | Pending main-thread check (`grep -il "ospf\|network.instance" ../wiki/*.md`; sandbox prevents stat of `../wiki/.git`) | Synced from `docs/` by `/ze-doc-update` with the next update report; main thread lists exact behind wiki pages at closure | wiki sync |

## Design presentation

### What changes

Operators can configure OSPFv2 and OSPFv3 inside any `network { instance <name> { ospf { ... } } }` block alongside or independently of top-level `ospf`. Under Option B2 (`plan/records/ruling-vrf-single-process-protocols.md`), Ze runs a single VRF-aware `ospf` plugin process holding `map[string]*vrfOSPF` across the default instance and every configured named instance. Each `vrfOSPF` isolates its RFC 6549 `instanceManager` (OSPFv2) and RFC 5838 `v6EngineSet` (OSPFv3), Loc-RIB routing table (or forked `routeinstall.NewForTable` sink), `default-information originate` watcher, redistribution consumer (with its own per-consumer `ospf filter export` chain, unregistered cleanly via `configredist.UnregisterConsumer` on VRF removal) and producer (`Table: table`), VRF-tagged single-hop BFD client (`SessionRequest.VRF`), Router ID derivation (`iface.ListInstanceInterfaces`), table-filtered `instance-addr-added`/`removed` subscriptions, `vrffollow` device-recreation recovery, Graceful Restart NVS keys (`<vrf>-v4-<id>` / `<vrf>-v6-<af>`) with consumer-agnostic per-engine opaque receive dispatch (`*engine` + instance-scope tag), instance-scoped CLI commands (`<verb> network instance <name> ospf ...` and `show network instance <name> rib ospf`), and `network_instance`-labeled Prometheus metrics. Default-instance-only features (`segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`, `ldp-sync`, and OSPFv3 `ipsec`) are refused inside named instances with an operator error naming the full path and `delete` fix, named-instance `v6EngineSet`s omit the IPsec installer so they never run `sharedIPsecDataplane.removeLeftovers()`, and `filter import` is omitted from `/network/instance/*/ospf` via the shared `policy:igp-export-filter` grouping.

Concrete operator configuration:

```text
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

Concrete operator CLI commands:

```text
ze> show network instance red ospf neighbor
ze> show network instance red ospf ipv6 neighbor
ze> show network instance red ospf database
ze> show network instance red rib ospf
ze> clear network instance red ospf neighbor all
ze> request network instance red ospf graceful-restart
```

### Before and after

High-level integration diagram:

```text
  config (`ospf`, `network/instance/*/ospf`) + CLI (`<verb> network instance <name> ospf ...`)
                                            |
                                            v
                    +-----------------------------------------------+
                    |        single `ospf` plugin process           |
                    |  shared logger / metrics / bus / bootCounter  |
                    +-----------------------+-----------------------+
                                            |
            +-------------------------------+-------------------------------+
            | vrfOSPF["default"] (table 254)                                | vrfOSPF["red"] (table 1001)
            |  - instanceManager (v2) + v6EngineSet (v3)                    |  - instanceManager (v2) + v6EngineSet (v3)
            |  - SR / opaque / TE / RI / LDP-sync enabled                   |  - SR / opaque / TE / RI / LDP-sync refused
            |  - ListDefaultInstanceInterfaces + addr-added/removed         |  - ListInstanceInterfaces("red") + instance-addr-*(1001)
            |  - BFD VRF="" + GR key gr-fact-v4-0                           |  - BFD VRF="red" + GR key gr-fact-red-v4-0
            |  - Loc-RIB 254 / sink(254) + redist(254)                      |  - Loc-RIB 1001 / sink(1001) + redist(1001) + vrffollow("red")
            +-------------------------------+-------------------------------+
                                            |
                                            v
                         Loc-RIB TableSet (254, 1001) -> sysrib -> fib-kernel
```

1. **Configuring OSPF in a VRF:** Before, `network { instance red { ospf { ... } } }` fails schema validation as an unknown key, and referencing a VRF member interface under top-level `ospf` is refused. After, `ospf` inside `red` starts OSPFv2 and OSPFv3 on `red`'s member interfaces, derives a Router ID from `red`'s interfaces alone when omitted, and installs routes into table 1001.
2. **Inspecting and operating OSPF in a VRF:** Before, `show network instance red ospf neighbor`, `show network instance red rib ospf`, and `clear network instance red ospf neighbor all` are refused as unsupported for an instance. After, each command acts strictly on `red` while bare `show ospf ...` / `clear ospf ...` keep answering for the default instance and bare `show rib ospf` lists all tables with `table` naming the instance.
3. **BFD and redistribution in a VRF:** Before, OSPF BFD sessions open in the default instance only, `ospf` redistribution emits table 254 only (`InstanceRoutes` false), `exportChain` is process-global, and `default-information originate` watches `locrib.Default()`. After, OSPF BFD on `eth1` in `red` opens in `red` automatically, redistribution and `ospf filter export` stay scoped to table 1001, and conditional `default-information originate` watches table 1001 alone.
4. **Refusing default-instance-only extensions in a VRF:** Before, none of `network instance red ospf` parsed. After, `network instance red ospf segment-routing` (and `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`, `ldp-sync`, and OSPFv3 `ipsec`) is refused at commit, reload, and `ze config validate` with the full path, why it runs in the default instance only, and `delete <path>`, while `filter import` is omitted from `/network/instance/*/ospf` via `policy:igp-export-filter` (matching `4a` `static` and `4g` `isis`).

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Forking one `ospf` plugin process per VRF via `4e-1` (Option A) | Reversed by Thomas's Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`): `ospf` already hosts multiple engines (`instanceManager`, `v6EngineSet`) in one process, avoids plugin-host `(instance, name)` complexity, and removes the `4e-1` blocker |
| Allowing Segment Routing / TE / RI / opaque consumers / LDP-sync inside named instances | Ze holds MPLS labels, SRGB/SRLB, and TE TED in the main table only (parent P-11, AC-28) |
| Omitting `segment-routing` and opaque containers from the named-instance YANG grouping instead of refusing them in Go verification | YANG would emit a generic unknown-keyword parse error rather than AC-28's required operator error naming the path and stating that the feature runs in the default instance only; sharing one grouping also directly satisfies the 2026-12-21 YANG reuse ruling |
| Extending `ribpolicy.Snapshot` per-table inside 4f to support `ospf filter import` in named instances | Cross-cuts `internal/component/policy` and `internal/core/rib/policy` for all protocols (`static`, `connected`, `isis`, `ospf`, `rib`), matching 4a's scope where `static` did not expose per-VRF Loc-RIB import chains; using `policy:igp-export-filter` under `/network/instance/*/ospf` omits `filter import` cleanly (matching `4a` `static` and `4g` `isis`) while per-VRF `filter export` works natively without duplicating `container export` |
| Hardcoding Opaque Type 3 (Grace-LSA) dispatch directly inside `deliverOpaque` | Breaks `docs/architecture/ospf/ospf-ext-1-opaque-framework.md`'s rule that the opaque carrier names no consumer; passing the receiving `*engine` into `opaqueReceiveFunc` and tagging registrations by instance scope (per-instance vs default-only) keeps the carrier consumer-agnostic |
| Allowing OSPFv3 `ipsec` in named instances or allocating a `sharedIPsecDataplane` per VRF | Phase 3/Phase 4 refuse IPsec on named-instance interfaces, and a second `sharedIPsecDataplane`'s `removeLeftovers()` would wipe active default-instance OSPFv3 XFRM SAs/policies; leaving the IPsec installer nil on named-instance `v6EngineSet`s eliminates the sweep hazard completely |

### Documents departed from

| Document | Section | Current statement | After this work |
|----------|---------|-------------------|-----------------|
| `docs/architecture/ospf/ospf-4-component-config.md` | Constraints on callers | Router-id derivation reads the interfaces of the default network instance (`iface.ListDefaultInstanceInterfaces`), so no address of a named instance becomes the Router ID | Default-instance OSPF keeps reading `iface.ListDefaultInstanceInterfaces()`; each named `vrfOSPF` reads its own instance's interfaces via `iface.ListInstanceInterfaces(name)` (K-20, AC-2) |
| `docs/architecture/ospf/ospf-10-as-external-asbr.md` | Decisions | `default-information originate` shares the `locrib.Default()` singleton and reads the main table directly | Each `vrfOSPF` reads and watches `locrib.DefaultTables().Table(table)` for its own routing table (K-9, AC-4) |
| `docs/architecture/ospf/ospf-3-ip-transport.md` | Decisions | Transport metrics carry `interface` and `type`/`reason` labels only (no network-instance label) | All `ze_ospf_*` transport and engine metrics carry the `network_instance` label (`default` for the default instance, VRF name for named instances; P-5, AC-8) |
| `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` | Decisions | Shared `ze_ospf_*` metrics distinguish traffic by `interface` only, and the transport subscribes to `iface.Subscribe` link events only | Shared `ze_ospf_*` metrics also carry the `network_instance` label (P-5), and named-instance OSPFv3 transports subscribe to table-filtered `instance-addr-added`/`removed` events and `vrffollow` device-recreation hooks (K-20, AC-2, AC-6) |
| `docs/architecture/ospf/ospf-ext-1-opaque-framework.md` | Decisions | Consumers register process-globally without a receiving `*engine` parameter or instance-scope tag | Consumer registration stays process-global and consumer-agnostic, while `opaqueReceiveFunc` takes the receiving `*engine` and each registration declares an instance scope (per-instance for Graceful Restart, default-only for TE/RI/Ext/SR) |
| `docs/architecture/ospf/ospf-13-cli-diag-interop.md` | Decision: OSPF routes are the ospf provider of `show rib` | `show rib ospf` always reports `table: "default"` for every route | Bare `show rib ospf` lists every configured instance with `table` set to `default` or `<instance>` (and `attributes.table-id` for named instances), and `show network instance <name> rib ospf` answers for `<name>` alone |
| `docs/architecture/ospf/ospf-12-auth.md` | Traps | Boot-count persistence runs on one `bootCounter` worker per engine | All `vrfOSPF` engines inside the single `ospf` process share one process-wide `bootCounter` worker against the router-global `zefs.KeyOSPFAuthBootCount` so it increments once per router boot |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | Every OSPFv3 `v6EngineSet` spawns an `ipsecInstaller` backed by `sharedIPsecDataplane` | OSPFv3 IPsec runs in the default instance only (refused in named instances); named-instance `v6EngineSet`s omit the IPsec installer and never construct a `sharedIPsecDataplane` or run `removeLeftovers()` |
| `docs/architecture/iface/management.md` | A host address is an address of the default network instance | A feature that chooses or checks an address of its own does it for the default network instance (`iface.ListDefaultInstanceInterfaces`) | A feature running in a named network instance reads the interfaces of its own instance through `iface.ListInstanceInterfaces(name)` beside `ListDefaultInstanceInterfaces()` (K-20, AC-2) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | Only `connected` and `static` install the routes of a network instance into that instance's Loc-RIB table | `ospf` also installs the routes of each configured network instance into that instance's Loc-RIB table (both in-process and forked via `routeinstall.NewForTable`; K-9, AC-1) |
| `docs/architecture/config/syntax.md` | network (network instances) | Any other key inside an instance (`bgp`, `ospf`, `isis`, `import`, `route-distinguisher`, `route-target`) is an unknown field | `ospf` is an accepted block inside `network { instance <name> }`, reusing `grouping ospf-config` + `policy:igp-export-filter` with default-only extensions refused by verifier |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | Lists only `show rib`, `show rib connected`, `show rib static`, `show rib rpf`, `show route`, `show route lookup`, and `show mtu` as declaring `CommandDecl.Instance` | OSPF's `show`/`clear`/`request` commands and `show rib ospf` also declare `CommandDecl.Instance: true` and answer for named instances |

### Choices for Thomas

none — every design question is settled by Thomas's Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`), the Phase 4 parent contracts (`K-1`..`K-20`, `P-5`, `P-11`, `AC-1`, `AC-10`, `AC-18`, `AC-21`, `AC-23`, `AC-25`, `AC-28`, `AC-30`), the 2026-12-21 YANG reuse ruling, and the governing RFCs.

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- Factor `grouping igp-export-filter` in `internal/component/policy/yang/ze-policy-conf.yang` (reused by `grouping igp-filter`), factor `grouping ospf-config` in `internal/plugins/ospf/yang/ze-ospf-conf.yang` and augment `/network-instance:network/network-instance:instance` using `ospf-config` + `policy:igp-export-filter`, register `policy.MustRegisterRouteChainPath` for `network/instance/*/ospf/filter/export/filters`, add `"network/instance/*/ospf"` to `ConfigRoots`, register `registry.AddConfigNeed("network-instance", ...)`, extend `register_interface_use.go` with `InInstance` + `SendsPackets: true`, mark OSPF `commandDecls()` with `Instance: true`, call `command.RegisterDeclaredCommandDeclarations(commandDecls())` in `register_shapes.go`, switch `runOSPFEngine` to `OnExecuteInstanceCommand` stub, and add failing wiring test `test/plugin/ni-ospf.ci`.
   - Tests: `TestOSPFInstanceConfigNeedAndDelivery`, `TestOSPFInstanceInterfaceOutsideRefused`, `test/plugin/ni-ospf.ci`
   - Verify: entry points parse and route to OSPF, failing on stubbed multi-VRF execution.
2. **Phase 2: Multi-VRF Engine Container, Config Transactions & Loc-RIB** -- Add `iface.ListInstanceInterfaces(name)` beside `ListDefaultInstanceInterfaces()` in `internal/component/iface/instance_members.go`; add symmetric `configredist.UnregisterConsumer(table, c)` in `internal/component/config/redistribute/consumer.go`; introduce `vrfOSPF` (`map[string]*vrfOSPF`) wrapping `instanceManager` and `v6EngineSet` (with nil IPsec installer / no `sharedIPsecDataplane` in named-instance `v6EngineSet`s so `removeLeftovers()` never touches default-instance XFRM entries); extend `ConfigTx` to parse, verify, apply, self-undo, and roll back multi-instance configs atomically; refuse default-only features (`segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `router-address`, `router-information`, `traffic-engineering`, `ldp-sync`, and OSPFv3 `ipsec`) in named instances with `opererr`; move `exportChain` onto `ospfredistribute.Consumer` for per-VRF `ospf filter export`; wire per-VRF `deriveRouterID`, `locrib.DefaultTables().Table(table)` / `routeinstall.NewForTable`, and per-table `default.go` watcher.
   - Tests: `TestListInstanceInterfaces`, `TestUnregisterConsumerMatchesInstanceOnly`, `TestOSPFInstanceRefusesSegmentRoutingAndOpaque`, `TestOSPFRouterIDDerivedFromInstanceOnly`, `TestOSPFInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB`, `TestOSPFInstanceExportChainIsolated`, `TestOSPFInstanceRollbackAndRemoval`
3. **Phase 3: Transport Address Events, `vrffollow`, BFD, Graceful Restart & Boot Counter** -- Add table-filtered `instance-addr-added`/`removed` subscriptions to OSPFv2 and OSPFv3 transports for named instances, wire `vrffollow.Follower` per named `vrfOSPF` to close/reopen active transports when the VRF device disappears/returns (AC-10), populate `SessionRequest.VRF` in `bfd_client.go`/`bfd_client_v6.go` (AC-18), namespace `grFactKey()` per VRF while passing the receiving `*engine` into `opaqueReceiveFunc` with an instance-scope tag on opaque registrations (per-instance for GR, default-only for TE/RI/Ext/SR, keeping the carrier consumer-agnostic), and share one process-wide `bootCounter` across all VRFs for global `zefs.KeyOSPFAuthBootCount`.
   - Tests: `TestOSPFFollowsAddressesOfItsInstance`, `TestOSPFClientBFDSessionFollowsInstance`, `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal`
4. **Phase 4: Redistribution, CLI Commands, Doctor & Metrics** -- Set `InstanceRoutes: true` in `RegisterOSPFSources()`, register/unregister per-table `ReregisterConsumer(table, consumer)` / `UnregisterConsumer(table, consumer)` and per-table `Source` (`Table: table`) per `vrfOSPF`, complete `OnExecuteInstanceCommand` dispatch across all OSPF `show`/`clear`/`request` commands and `show rib ospf` (reporting instance name in `table` and `table-id` in `attributes` when named), extend OSPF doctor checks for named instances, and add the `network_instance` label to all `ze_ospf_*` metrics.
   - Tests: `TestOSPFInstanceRedistributionIsolation`, `TestOSPFInstanceCommandsAndShowRIB`, `TestOSPFInstanceMetricsLabel`, `TestOSPFInstanceAppliesAfterInterfaces`
5. **Phase 5: Functional Tests, FRR Interop & Documentation** -- Complete `test/plugin/ni-ospf.ci`, add OSPF VRF case to `test/plugin/ni-bfd-clients.ci`, build and prove `test/interop/scenarios/ni-ospf-frr` (reversing the behavior to confirm red before restoring green), and update all architecture docs, user guides, feature declarations, metrics docs, and comparison rows listed in `### Public Pages` and `### Documentation Update Checklist`.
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

---

## Implementation Summary

### What Was Implemented
- **Phase 1 (`4cdc60b8e6`):** Factored `grouping ospf-config` in `internal/plugins/ospf/yang/ze-ospf-conf.yang` and augmented `/network-instance:network/network-instance:instance` with `container ospf` reusing `policy:igp-export-filter` (factored in `ze-policy-conf.yang`). Registered `network/instance/*/ospf` in `ConfigRoots`, `registry.AddConfigNeed("network-instance", ...)`, `InterfaceUse.InInstance` + `SendsPackets: true` (`internal/plugins/ospf/register_interface_use.go`), `CommandDecl.Instance: true` + `command.RegisterDeclaredCommandDeclarations` (`internal/plugins/ospf/register_shapes.go`), and `policy.MustRegisterRouteChainPath` for `network/instance/*/ospf/filter/export/filters`. Added `internal/plugins/ospf/instance_config.go` (`validateInstanceOSPFConfig`, `parseInstanceSectionConfigs`) refusing default-instance-only extensions (`segment-routing`, `fast-reroute mode ti-lfa`, `opaque`, `extended-prefix`, `extended-link`, `traffic-engineering`, `router-address`, `router-information`, `ldp-sync`, and OSPFv3 `ipsec`) in named instances with `opererr` naming the full config path and `delete` fix.
- **Phase 2 (`c174609330`, plus shared `365ce0ef78`):** Added `iface.ListInstanceInterfaces(name)` (`internal/component/iface/instance_members.go`) and `configredist.UnregisterConsumer(table, c)` (`internal/component/config/redistribute/consumer.go`). Added `vrfRuntime` and `vrfOSPF` (`internal/plugins/ospf/vrf_runtime.go`) hosting per-VRF `instanceManager` (OSPFv2) and `v6EngineSet` (OSPFv3, leaving `ipsecInstaller` nil so named instances never instantiate `sharedIPsecDataplane` or run `removeLeftovers()`). Extended `ConfigTx` (`internal/plugins/ospf/config_transaction.go`) for multi-instance verify/apply/rollback/self-undo, moved `exportChain` onto `ospfredistribute.Consumer` (`internal/plugins/ospf/redistribute/export.go`), wired per-table `locrib.DefaultTables().Table(table)` and forked `routeinstall.NewForTable(ctx, p, table)` (`internal/plugins/ospf/spf_wiring.go`), and scoped `hasNonOSPFDefault`/`watchDefaultRoute` (`internal/plugins/ospf/default.go`) to each VRF's Loc-RIB table.
- **Phase 3 (`aaa3eb20cb`):** Added table-filtered `iface:instance-addr-added`/`removed` subscriptions and transport reopen hooks to OSPFv2 (`internal/plugins/ospf/transport/transport.go`) and OSPFv3 (`internal/plugins/ospf/v3/transport/transport.go`), wired `vrffollow.Follower` per named `vrfOSPF` to reopen transports on VRF device index change, populated `bfdapi.SessionRequest.VRF` (`internal/plugins/ospf/bfd_client.go`, `bfd_client_v6.go`), namespaced `grFactKey`/`grStorageKey` per VRF (`internal/plugins/ospf/gr.go`) with consumer-agnostic `*engine` + `opaqueScope` dispatch in `internal/plugins/ospf/opaque_registry.go`, and shared one process-wide `bootCounter` (`internal/plugins/ospf/boot_count.go`) against global `zefs.KeyOSPFAuthBootCount`.
- **Phase 4 (`e494c93d32`):** Marked OSPF redistribution sources `InstanceRoutes: true` and stamped `Source` entries and replay batches with the owning VRF's table ID (`internal/plugins/ospf/redistribute/source.go`), wired per-table `ReregisterConsumer`/`UnregisterConsumer` (`internal/plugins/ospf/redist_wiring.go`), completed `OnExecuteInstanceCommand` dispatch across all OSPF `show`/`clear`/`request` commands and `show rib ospf` (`internal/plugins/ospf/show_rib_provider.go`, `cmd_show.go`, `vrf_runtime.go`), extended OSPF doctor checks for named instances (`internal/plugins/ospf/doctor.go`), and added the `network_instance` label to all `ze_ospf_*` metrics (`internal/plugins/ospf/metrics_doc_test.go`, `transport/metrics.go`, `v3/transport/metrics.go`). Re-recorded `standards/rfc/discrimination/rfc7684/RFC7684-5-1.json` (with `ze-test-judge` approval for `ospf.TestExtPrefixMalformedCounted`).
- **Phase 5 (`1819400ba9`, `92a00fabaa`, `6eedb9070b`):** Built and proved FRR VRF interop scenario `ni-ospf-frr` (`test/interop/scenarios/ni-ospf-frr/`, `internal/le/interoplab/bgp/check_ni_ospf_frr.go`, `prepare_ni_ospf_frr.go`, `register_ni_ospf_frr.go`), promoted Linux-proven functional tests `test/plugin/ni-ospf.ci` and `test/plugin/ni-bfd-clients.ci`, and updated all feature declarations, guides, comparison tables, and architecture docs.

### Bugs Found/Fixed
- **Offline named-instance Router ID derivation (`92a00fabaa`):** In `ze config validate` (offline mode with no live kernel VRF device), `iface.ListInstanceInterfaces(name)` returned empty, causing `deriveRouterIDForInstance` to fail offline validation when no explicit `router-id` was configured. Fixed by falling back to configured addresses on the instance's member interfaces via `deriveRouterIDFromConfig` (`internal/plugins/ospf/instance_config.go`), covered by `TestOSPFRouterIDDerivedFromInstanceOnly` (`internal/plugins/ospf/instance_runtime_test.go`) and `test/plugin/ni-ospf.ci`.
- **FRR interop JSON array decoding (`92a00fabaa`):** `check_ni_ospf_frr.go` decoded Ze OSPF JSON outputs using an outdated envelope shape; fixed in `internal/le/interoplab/bgp/check_ni_ospf_frr.go`, covered by `internal/le/interoplab/bgp/check_ni_ospf_frr_test.go` and live `ni-ospf-frr` interop run.
- **Closure architecture doc gaps (Commit A):** During closure Documentation Review, `docs/architecture/forked-route-install.md` (listed in Documentation Checklist row 12), `docs/architecture/ospf/bfd-client.md`, `docs/architecture/ospf/ospf-ext-9-graceful-restart.md`, and the opening paragraph of `docs/architecture/cli/command-namespacing.md` lacked updated OSPF multi-VRF details and source anchors. Updated in Commit A (`internal/plugins/ospf/spf_wiring.go -- engine.initSPFWithLocRIB`, `internal/plugins/ospf/bfd_client.go -- engine.bfdVRF, bfdRequestForNeighborInVRF`, `internal/plugins/ospf/bfd_client_v6.go -- bfdRequestForNeighborV6InVRF`, `internal/plugins/ospf/gr.go -- engine.grStorageKey, engine.grFactKey`).

### Documentation Updates
- **Architecture docs updated (`e494c93d32`, `1819400ba9`, and Commit A):**
  - `docs/architecture/ospf/ospf-4-component-config.md` (`internal/plugins/ospf/instance_config.go -- deriveRouterIDForInstance, validateInstanceOSPFConfig`)
  - `docs/architecture/ospf/ospf-10-as-external-asbr.md` (`internal/plugins/ospf/default.go -- hasNonOSPFDefault, watchDefaultRoute`)
  - `docs/architecture/ospf/ospf-3-ip-transport.md` (`internal/plugins/ospf/transport/metrics.go -- NewMetrics`)
  - `docs/architecture/ospf/ospfv3-3-ipv6-transport.md` (`internal/plugins/ospf/v3/transport/metrics.go -- NewMetrics`; `internal/plugins/ospf/v3/transport/transport.go -- SubscribeIfaceEvents`)
  - `docs/architecture/ospf/ospf-ext-1-opaque-framework.md` (`internal/plugins/ospf/opaque_registry.go -- opaqueScope, registerOpaqueConsumer`)
  - `docs/architecture/ospf/ospf-13-cli-diag-interop.md` (`internal/plugins/ospf/show_rib_provider.go -- showRIBRoutes`)
  - `docs/architecture/ospf/ospf-12-auth.md` (`internal/plugins/ospf/boot_count.go -- newBootCounter`)
  - `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` (`internal/plugins/ospf/register_multiaf.go -- newV6EngineSetForInstance`)
  - `docs/architecture/ospf/bfd-client.md` (`internal/plugins/ospf/bfd_client.go -- engine.bfdVRF, bfdRequestForNeighborInVRF`; `internal/plugins/ospf/bfd_client_v6.go -- bfdRequestForNeighborV6InVRF`)
  - `docs/architecture/ospf/ospf-ext-9-graceful-restart.md` (`internal/plugins/ospf/gr.go -- engine.grStorageKey, engine.grFactKey`)
  - `docs/architecture/iface/management.md` (`internal/component/iface/instance_members.go -- ListInstanceInterfaces`)
  - `docs/architecture/rib/unified-locrib.md` (`internal/plugins/ospf/spf_wiring.go -- engine.initSPFWithLocRIB`)
  - `docs/architecture/config/syntax.md` (`internal/plugins/ospf/yang/ze-ospf-conf.yang -- ospf-config`)
  - `docs/architecture/cli/command-namespacing.md` (`internal/plugins/ospf/register_shapes.go -- commandDecls`)
  - `docs/architecture/forked-route-install.md` (`internal/plugins/ospf/spf_wiring.go -- engine.initSPFWithLocRIB`)
- **`./le doc check all` result:** 0 findings on any `4f` page or source anchor (verified 8,091 code paths, 525 website links, 588 YANG commands, and 3,242 digest anchors; all reported errors belong to unrelated concurrent sessions in `docs/architecture/firewall/fw-6-firewall-vpp.md`, `docs/guide/firewall.md`, `docs/architecture/testing/functional-tests.md`, `docs/guide/configuration.md` `internal/component/ssh/ssh.go` `bindListeners`, `internal/le/cli/catalog/catalog.go` `show log levels`, and two pre-existing journal headers).
- **Public pages:**
  - Feature declarations: `features/ospf.md` (`1819400ba9`, `6eedb9070b`), `features/network-instance.md` (`1819400ba9`, `6eedb9070b`).
  - User documentation: `docs/guide/ospf.md` (`e494c93d32`, `1819400ba9`), `docs/guide/network-instances.md` (`1819400ba9`), `docs/guide/redistribution.md` (`1819400ba9`), `docs/guide/configuration.md` (`1819400ba9`), `docs/guide/operations.md` (`1819400ba9`), `docs/guide/plugins.md` (`1819400ba9`), `docs/guide/command-reference.md` (`1819400ba9`), `docs/features/interfaces.md` (`1819400ba9`), `docs/plugin-development/metrics.md` (`e494c93d32`).
  - Website-only & comparisons: `website/use-cases/igp-edge/index.md` (`1819400ba9`), `website/compare/igp.md` (`1819400ba9`), `website/compare/nos.md` (`1819400ba9`), `website/data/comparisons/igp.json` (`1819400ba9`), `website/data/comparisons/nos.json` (`1819400ba9`).
  - Fragment `checked` pages: `website/compare/bgp.md` (read against `4f` diff; BGP-only comparison unaffected).
- **Wiki pages:** Sandbox restricts `stat ../wiki/.git`; main thread runs `./le doc pages list spec vrf-4f-ospf-in-an-instance` (in `Owed commands`) to emit the exact `wiki=` list for `/ze-doc-update`.

### Deviations from Plan
- **Offline Router ID derivation fallback (`92a00fabaa`):** Added `deriveRouterIDFromConfig` in `internal/plugins/ospf/instance_config.go` so offline `ze config validate` derives a deterministic Router ID from configured interface addresses when no live kernel VRF device exists yet (still strictly restricted to the instance's own member interfaces).

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | Phase 4/5 commits updated 11 of 12 departed architecture docs and omitted `docs/architecture/forked-route-install.md`, `docs/architecture/ospf/bfd-client.md`, `docs/architecture/ospf/ospf-ext-9-graceful-restart.md`, and the opening paragraph of `docs/architecture/cli/command-namespacing.md` | All four pages carried OSPF/CLI claims affected by `4f` and needed source anchors naming the new per-VRF symbols | Closure Documentation Review (step 4) | Repaired all four pages with source anchors in Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Single VRF-aware `ospf` process serving default and named instances (Option B2) | Done | `internal/plugins/ospf/vrf_runtime.go` (`vrfRuntime`, `vrfOSPF`) | Shared logger, metrics, event bus, and `bootCounter`; no `4e-1` dependency |
| `network { instance <name> { ospf { ... } } }` YANG schema + `AddConfigNeed` + `InterfaceUse.InInstance` | Done | `internal/plugins/ospf/yang/ze-ospf-conf.yang`, `internal/plugins/ospf/register.go`, `internal/plugins/ospf/register_interface_use.go` | Reuses `grouping ospf-config` + `policy:igp-export-filter` |
| Isolated OSPFv2 (`instanceManager`) & OSPFv3 (`v6EngineSet`) with overlapping prefixes/areas/RFC 6549 IDs | Done | `internal/plugins/ospf/vrf_runtime.go`, `internal/plugins/ospf/multi_instance.go`, `internal/plugins/ospf/register_multiaf.go` | Proven in `test/plugin/ni-ospf.ci` and `ni-ospf-frr` |
| Per-VRF Loc-RIB (in-process & forked `routeinstall.NewForTable`), default-route watcher, redistribution, and `filter export` | Done | `internal/plugins/ospf/spf_wiring.go`, `internal/plugins/ospf/default.go`, `internal/plugins/ospf/redist_wiring.go`, `internal/plugins/ospf/redistribute/source.go`, `internal/plugins/ospf/redistribute/export.go` | `UnregisterConsumer` cleans up on VRF removal |
| Per-VRF Router ID derivation, `instance-addr-added`/`removed` events, and `vrffollow` recovery | Done | `internal/component/iface/instance_members.go`, `internal/plugins/ospf/instance_config.go`, `internal/plugins/ospf/transport/transport.go`, `internal/plugins/ospf/v3/transport/transport.go`, `internal/plugins/ospf/vrf_runtime.go` | Includes offline config fallback (`deriveRouterIDFromConfig`) |
| Per-VRF BFD (`SessionRequest.VRF`), GR NVS key isolation, consumer-agnostic opaque dispatch, and global boot counter | Done | `internal/plugins/ospf/bfd_client.go`, `internal/plugins/ospf/bfd_client_v6.go`, `internal/plugins/ospf/gr.go`, `internal/plugins/ospf/opaque_registry.go`, `internal/plugins/ospf/boot_count.go` | Named `v6EngineSet` omits IPsec installer so `removeLeftovers()` never runs |
| Refusal of default-only features (`segment-routing`, `ti-lfa`, `opaque`, `extended-prefix`/`-link`, `traffic-engineering`, `router-address`/`-information`, `ldp-sync`, OSPFv3 `ipsec`) | Done | `internal/plugins/ospf/instance_config.go` (`validateInstanceOSPFConfig`) | `opererr` with full `network instance <name> ospf ...` path and `delete` fix |
| Instance-scoped CLI commands, `show rib ospf`, doctor checks, and `network_instance`-labeled Prometheus metrics | Done | `internal/plugins/ospf/register_shapes.go`, `internal/plugins/ospf/cmd_show.go`, `internal/plugins/ospf/show_rib_provider.go`, `internal/plugins/ospf/doctor.go`, `internal/plugins/ospf/metrics_doc_test.go` | Verified in unit tests and `test/plugin/ni-ospf.ci` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestOSPFInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestOSPFInstanceCommandsAndShowRIB`, `test/plugin/ni-ospf.ci`, `ni-ospf-frr` | Overlapping prefixes + RFC 6549 IDs `0`/`5`; both in-process and forked `process separate` verified on Linux 7.4.0-ze |
| AC-2 | Done | `TestListInstanceInterfaces`, `TestOSPFRouterIDDerivedFromInstanceOnly`, `TestOSPFFollowsAddressesOfItsInstance`, `test/plugin/ni-ospf.ci`, `ni-ospf-frr` | Router ID derived strictly from instance interfaces; table-filtered `instance-addr-added`/`removed` |
| AC-3 | Done | `TestOSPFClientBFDSessionFollowsInstance`, `test/plugin/ni-bfd-clients.ci` | `red` vs `default` peering `192.0.2.2`; blackhole drops only `red` (`ze_ospf_bfd_session_down_total{interface="eth0",network_instance="red"} 1`) |
| AC-4 | Done | `TestOSPFInstanceRedistributionIsolation`, `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB`, `TestOSPFInstanceExportChainIsolated`, `TestUnregisterConsumerMatchesInstanceOnly`, `test/plugin/ni-ospf.ci` | Per-table redistribution, export filter, and conditional `default-information originate` isolation |
| AC-5 | Done | `TestOSPFInstanceRefusesSegmentRoutingAndOpaque`, `TestOSPFInstanceInterfaceOutsideRefused`, `test/plugin/ni-ospf.ci` | Default-only extensions and foreign interfaces refused; named `v6EngineSet` leaves default IPsec XFRM untouched |
| AC-6 | Done | `TestOSPFInstanceAppliesAfterInterfaces`, `test/plugin/ni-ospf.ci` | `ip link del dev red` + `show doctor` + `vrffollow` recovery without commit; Zone 2 creates VRF before Zone 3 OSPF |
| AC-7 | Done | `TestOSPFInstanceAppliesAfterInterfaces`, `test/plugin/ni-ospf.ci` | Single `ospf` plugin applies at distance 110 after interfaces and SSH with no per-VRF stagger |
| AC-8 | Done | `TestOSPFInstanceMetricsLabel`, `TestOSPFMetricsDocumentedAndInstanceLabeled`, `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal`, `test/plugin/ni-ospf.ci` | Every `ze_ospf_*` series carries `network_instance`; GR keys prefixed per VRF; boot counter global |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestOSPFInstanceConfigNeedAndDelivery` | Done | `internal/plugins/ospf/instance_wiring_test.go` | PASS |
| `TestOSPFInstanceRefusesSegmentRoutingAndOpaque` | Done | `internal/plugins/ospf/instance_config_test.go` | PASS |
| `TestOSPFInstanceInterfaceOutsideRefused` | Done | `internal/plugins/ospf/register_interface_use_test.go` | PASS |
| `TestOSPFRouterIDDerivedFromInstanceOnly` | Done | `internal/plugins/ospf/instance_runtime_test.go` | PASS |
| `TestListInstanceInterfaces` | Done | `internal/component/iface/instance_members_test.go` | PASS |
| `TestOSPFFollowsAddressesOfItsInstance` | Done | `internal/plugins/ospf/instance_phase3_test.go` | PASS |
| `TestOSPFInstanceSPFUsesOwnLocRIBAndForkedSink` | Done | `internal/plugins/ospf/instance_runtime_test.go` | PASS |
| `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB` | Done | `internal/plugins/ospf/instance_runtime_test.go` | PASS |
| `TestOSPFInstanceRedistributionIsolation` | Done | `internal/plugins/ospf/instance_phase4_test.go` | PASS |
| `TestUnregisterConsumerMatchesInstanceOnly` | Done | `internal/component/config/redistribute/consumer_test.go` | PASS |
| `TestOSPFInstanceExportChainIsolated` | Done | `internal/plugins/ospf/instance_runtime_test.go` | PASS |
| `TestOSPFClientBFDSessionFollowsInstance` | Done | `internal/plugins/ospf/instance_phase3_test.go` | PASS |
| `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal` | Done | `internal/plugins/ospf/instance_phase3_test.go` | PASS |
| `TestOSPFInstanceCommandsAndShowRIB` | Done | `internal/plugins/ospf/instance_phase4_test.go` | PASS |
| `TestOSPFInstanceMetricsLabel` | Done | `internal/plugins/ospf/instance_phase4_test.go` | PASS |
| `TestOSPFInstanceRollbackAndRemoval` | Done | `internal/plugins/ospf/instance_runtime_test.go` | PASS |
| `TestOSPFInstanceAppliesAfterInterfaces` | Done | `internal/plugins/ospf/instance_phase4_test.go` | PASS |
| `TestOSPFMetricsDocumentedAndInstanceLabeled` | Done | `internal/plugins/ospf/metrics_doc_test.go` | PASS (extra parity test) |
| `TestInstanceRouteSourcesAreThoseThatStateThem` | Done | `internal/component/plugin/all/redistribute_parity_test.go` | PASS (extra parity test) |
| `ni-ospf` | Done | `test/plugin/ni-ospf.ci` | PASS on Linux 7.4.0-ze (`61.1s 1/1 PASS 4 ni-ospf (100.0%)`, `ALL PHASES PASSED`) |
| `ni-bfd-clients` | Done | `test/plugin/ni-bfd-clients.ci` | PASS on Linux 7.4.0-ze (`25.1s 1/1 PASS 4 ni-bfd-clients (100.0%)`, `ALL PHASES PASSED`) |
| `ni-ospf-frr` | Done | `test/interop/scenarios/ni-ospf-frr/`, `internal/le/interoplab/bgp/check_ni_ospf_frr.go` | PASS against FRR 10.7.1 (`interop: [1/1] ni-ospf-frr: pass (3m19s)`, `1 passed, 0 failed`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/ospf/` (multi-VRF runtime, config, tx, BFD, GR, opaque, doctor, CLI, metrics) | Done | Commits `4cdc60b8e6`, `c174609330`, `aaa3eb20cb`, `e494c93d32`, `1819400ba9`, `92a00fabaa` |
| `internal/plugins/ospf/redistribute/` (`source.go`, `consumer.go`, `export.go`) | Done | Commits `c174609330`, `e494c93d32` |
| `internal/plugins/ospf/transport/` & `internal/plugins/ospf/v3/transport/` | Done | Commits `aaa3eb20cb`, `e494c93d32` |
| `internal/plugins/ospf/yang/ze-ospf-conf.yang` | Done | Commit `4cdc60b8e6` |
| `internal/component/policy/yang/ze-policy-conf.yang` | Done | Shared `grouping igp-export-filter` landed cleanly on `main` |
| `internal/component/config/redistribute/consumer.go` | Done | Shared `UnregisterConsumer` (`365ce0ef78`) |
| `internal/component/iface/instance_members.go` | Done | `ListInstanceInterfaces` (`c174609330`, `1819400ba9`) |
| `test/plugin/ni-ospf.ci` & `test/plugin/ni-bfd-clients.ci` | Done | Promoted at `6eedb9070b` |
| `test/interop/scenarios/ni-ospf-frr/` & `internal/le/interoplab/bgp/check_ni_ospf_frr.go` | Done | Commits `1819400ba9`, `92a00fabaa` |
| Architecture docs, guides, feature declarations, comparisons, news fragment | Done | Commits `e494c93d32`, `1819400ba9`, `6eedb9070b`, and Commit A |

### Audit Summary
- **Total items:** 48 (8 Task requirements, 8 ACs, 22 tests, 10 file groups)
- **Done:** 48
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (offline Router ID config fallback in `92a00fabaa`, recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Single VRF-aware `ospf` process runs isolated OSPFv2 and OSPFv3 inside named network instances with overlapping prefixes/areas/RFC 6549 IDs and installs routes only into each instance's routing table (in-process and forked) | Interop + functional test | `INTEROP_SCENARIO=ni-ospf-frr ./le test integration interop` at `92a00fabaa` (`1 passed, 0 failed`, `3m19s`: dual-stack Full adjacencies with FRR 10.7.1 `router ospf vrf red` / `router ospf6 vrf red`, Ze table 1001 `proto 250` IPv4+IPv6 routes, zero `main` leakage); `./le test qemu ci test test/draft/plugin/ni-ospf.ci` (`61.1s 1/1 PASS 4 ni-ospf`, `ALL PHASES PASSED`, including forked `process separate` dual-stack table 1001 routes) |
| Per-VRF Router ID derivation, table-filtered address events, and `vrffollow` device-recreation recovery work without touching default-instance OSPF | Functional + unit test | `test/plugin/ni-ospf.ci` (`ALL PHASES PASSED`: per-VRF derived Router IDs, `ip link del dev red` + `show doctor` + `vrffollow` automatic recovery without commit); `TestListInstanceInterfaces`, `TestOSPFRouterIDDerivedFromInstanceOnly`, `TestOSPFFollowsAddressesOfItsInstance` all PASS |
| Per-VRF BFD client isolation drops only the affected VRF's OSPF adjacency on path loss | Functional + unit test | `./le test qemu ci test test/draft/plugin/ni-bfd-clients.ci` at `42d213e8a5` (`25.1s 1/1 PASS 4 ni-bfd-clients`, `ALL PHASES PASSED`: `red` vs `default` both peering `192.0.2.2`, blackhole increments `ze_ospf_bfd_session_down_total{interface="eth0",network_instance="red"} 1` while `default` never flaps); `TestOSPFClientBFDSessionFollowsInstance` PASS |
| Per-VRF redistribution, export filter, conditional default-information, GR key isolation, CLI views, and `network_instance`-labeled Prometheus metrics are isolated | Functional + unit test | `test/plugin/ni-ospf.ci` (`ALL PHASES PASSED`); `TestOSPFInstanceRedistributionIsolation`, `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB`, `TestOSPFInstanceExportChainIsolated`, `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal`, `TestOSPFInstanceCommandsAndShowRIB`, `TestOSPFInstanceMetricsLabel`, `TestOSPFMetricsDocumentedAndInstanceLabeled`, `TestInstanceRouteSourcesAreThoseThatStateThem` all PASS |
| Default-instance-only extensions (`segment-routing`, `opaque`, OSPFv3 `ipsec`, etc.) and foreign interfaces are refused offline and at commit without disturbing default-instance IPsec | Functional + unit test | `test/plugin/ni-ospf.ci` (`ALL PHASES PASSED` offline refusals); `TestOSPFInstanceRefusesSegmentRoutingAndOpaque`, `TestOSPFInstanceInterfaceOutsideRefused` PASS |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Graceful VRF drain on instance deletion and hitless `table` ID change | Explicitly out of Phase 4 scope (Phase 5 dynamic lifecycle) | `plan/post-release/features/spec-vrf-5-dynamic.md` |
| Cross-VRF route leaking between network instances | Explicitly out of Phase 4 scope (Phase 6 redistribution) | `plan/post-release/features/spec-vrf-6-redistribution.md` |
| VPP data-plane support for OSPF inside named network instances | Explicitly out of Phase 4 scope (Linux VRF first) | `plan/post-release/features/spec-vrf-vpp-advanced.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-4f-ospf-in-an-instance-f17d96d4-2294-4771-89a6-1ab7dfb881e9.md` |
| `./le spec review check` | `OK (175 code files, clean, hashes match)` |
| Rounds | 1 |
| Reviewer lenses used | `/ze-review` (logic+wiring, security+edge-cases, design-documents lens, 7-question Go style pass, `./le repo check`, `./le test weakened check`) + `/ze-review-spec` (AC, files, tests, subsystems) |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | NOTE | Four architecture pages lacked updated OSPF multi-VRF details and source anchors (`forked-route-install.md`, `ospf/bfd-client.md`, `ospf/ospf-ext-9-graceful-restart.md`, opening paragraph of `cli/command-namespacing.md`) | `docs/architecture/` | Added VRF OSPF notes and source anchors in Commit A (0 code changes, 0 BLOCKERs, 0 ISSUEs) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/ospf/vrf_runtime.go` | Yes | `ls -la`: 34,968 bytes |
| `internal/plugins/ospf/instance_config.go` | Yes | `ls -la`: 11,379 bytes |
| `internal/plugins/ospf/config_transaction.go` | Yes | `ls -la`: 4,388 bytes |
| `internal/plugins/ospf/show_rib_provider.go` | Yes | `ls -la`: 14,662 bytes |
| `internal/le/interoplab/bgp/check_ni_ospf_frr.go` | Yes | `ls -la`: 18,344 bytes |
| `test/plugin/ni-ospf.ci` | Yes | `ls -la`: 26,104 bytes |
| `test/plugin/ni-bfd-clients.ci` | Yes | `ls -la`: 8,437 bytes |
| `website/changes/fragments/vrf-4f-ospf-in-an-instance.md` | Yes | `ls -la`: 2,963 bytes |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Multi-VRF OSPFv2/OSPFv3 in one `ospf` process, in-process + forked Loc-RIB, instance CLI | `vrfRuntime` (`internal/plugins/ospf/vrf_runtime.go`), `initSPFWithLocRIB` (`internal/plugins/ospf/spf_wiring.go`); `TestOSPFInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestOSPFInstanceCommandsAndShowRIB`, `test/plugin/ni-ospf.ci` PASS, `ni-ospf-frr` PASS |
| AC-2 | Router ID derived strictly from instance interfaces; table-filtered `instance-addr-added`/`removed` | `ListInstanceInterfaces` (`internal/component/iface/instance_members.go`), `deriveRouterIDForInstance` (`internal/plugins/ospf/instance_config.go`), `SubscribeIfaceEvents` (`transport/transport.go`, `v3/transport/transport.go`); `TestListInstanceInterfaces`, `TestOSPFRouterIDDerivedFromInstanceOnly`, `TestOSPFFollowsAddressesOfItsInstance` PASS |
| AC-3 | BFD client sets `SessionRequest.VRF` and isolates path loss to the VRF | `bfdRequestForNeighborInVRF` (`internal/plugins/ospf/bfd_client.go`), `bfdRequestForNeighborV6InVRF` (`internal/plugins/ospf/bfd_client_v6.go`); `TestOSPFClientBFDSessionFollowsInstance` PASS; `test/plugin/ni-bfd-clients.ci` PASS (`25.1s`) |
| AC-4 | Per-table redistribution, export filter, and conditional `default-information originate` isolation | `Source` (`internal/plugins/ospf/redistribute/source.go`), `Consumer` (`internal/plugins/ospf/redistribute/export.go`), `hasNonOSPFDefault`/`watchDefaultRoute` (`internal/plugins/ospf/default.go`); `TestOSPFInstanceRedistributionIsolation`, `TestOSPFInstanceExportChainIsolated`, `TestOSPFInstanceDefaultInfoWatchesOwnLocRIB` PASS |
| AC-5 | Default-only extensions and foreign interfaces refused; named `v6EngineSet` omits IPsec installer | `validateInstanceOSPFConfig` (`internal/plugins/ospf/instance_config.go`), `register_interface_use.go` (`InInstance`), `newV6EngineSetForInstance` (`internal/plugins/ospf/register_multiaf.go`); `TestOSPFInstanceRefusesSegmentRoutingAndOpaque`, `TestOSPFInstanceInterfaceOutsideRefused` PASS |
| AC-6 | VRF absent at startup, deleted/recreated externally via `vrffollow`, or recreated in Zone 2 before Zone 3 | `vrfRuntime` `vrffollow` wiring (`internal/plugins/ospf/vrf_runtime.go`); `TestOSPFInstanceAppliesAfterInterfaces` PASS; `test/plugin/ni-ospf.ci` `ip link del dev red` + `show doctor` + recovery PASS |
| AC-7 | Single `ospf` plugin applies at distance 110 after interfaces and SSH without per-VRF stagger | `ConfigRoots` + `AddConfigNeed` (`internal/plugins/ospf/register.go`); `TestOSPFInstanceAppliesAfterInterfaces` PASS; `test/plugin/ni-ospf.ci` PASS |
| AC-8 | `network_instance` label on all `ze_ospf_*` metrics, per-VRF GR keys, global boot counter | `grStorageKey`/`grFactKey` (`internal/plugins/ospf/gr.go`), `opaqueScope` (`internal/plugins/ospf/opaque_registry.go`), `bootCounter` (`internal/plugins/ospf/boot_count.go`); `TestOSPFInstanceMetricsLabel`, `TestOSPFMetricsDocumentedAndInstanceLabeled`, `TestOSPFInstanceGRKeysIsolatedAndBootCountGlobal` PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `network { instance red { ospf { ... } } }` -> `AddConfigNeed` -> `vrfOSPF["red"]` -> table 1001 | `test/plugin/ni-ospf.ci` | Read file directly: exercises offline refusals, multi-VRF OSPFv2/OSPFv3 with overlapping RFC 6549 IDs `0`/`5`, per-VRF Router IDs, export filters, conditional default-information, `vrffollow` recovery, GR isolation, and forked `process separate` table 1001 routes (`ALL PHASES PASSED`) |
| `network { instance red { ospf { interfaces { interface eth1 { bfd { enabled true; } } } } } }` -> BFD `VRF: "red"` | `test/plugin/ni-bfd-clients.ci` | Read file directly: exercises `red` vs `default` both peering `192.0.2.2`, `show bfd` separation, blackhole triggering `ze_ospf_bfd_session_down_total{interface="eth0",network_instance="red"} 1` while `default` stays Up, and recovery (`ALL PHASES PASSED`) |
| `show network instance red ospf neighbor` & `show network instance red rib ospf` -> `OnExecuteInstanceCommand` | `test/plugin/ni-ospf.ci` | Read file directly: verifies `show network instance red ospf ...`, `show network instance red rib ospf`, and bare `show rib ospf` table isolation (`ALL PHASES PASSED`) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `ni-ospf-frr` interop PASS against FRR 10.7.1 (`3m19s`) + `test/plugin/ni-ospf.ci` PASS on Linux 7.4.0-ze |
| A-2 | confirmed | `TestListInstanceInterfaces` + `TestOSPFRouterIDDerivedFromInstanceOnly` PASS (`internal/component/iface/instance_members.go`, `internal/plugins/ospf/instance_config.go`) |
| A-3 | confirmed | `TestOSPFInstanceExportChainIsolated` + `TestOSPFInstanceRefusesSegmentRoutingAndOpaque` + `test/plugin/ni-ospf.ci` PASS |
| A-4 | confirmed | `TestOSPFInstanceMetricsLabel` + `TestOSPFMetricsDocumentedAndInstanceLabeled` + `test/plugin/ni-ospf.ci` Prometheus scrape PASS |
| A-5 | confirmed | `TestOSPFInstanceCommandsAndShowRIB` + `test/plugin/ni-ospf.ci` CLI views & `show rib ospf` PASS |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declarations (`features/ospf.md`, `features/network-instance.md`) | Updated in `1819400ba9` and `6eedb9070b`; verified against `vrfRuntime`, `ni-ospf.ci`, `ni-bfd-clients.ci`, `ni-ospf-frr` | Yes |
| User guides & plugin/metrics/interface docs (`docs/guide/{ospf,network-instances,redistribution,configuration,operations,plugins,command-reference}.md`, `docs/features/interfaces.md`, `docs/plugin-development/metrics.md`) | Updated in `e494c93d32` and `1819400ba9`; `TestOSPFMetricsDocumentedAndInstanceLabeled` PASS; `./le doc check all` 0 findings on `4f` pages | Yes |
| Website & comparisons (`website/use-cases/igp-edge/index.md`, `website/compare/{igp,nos}.md`, `website/data/comparisons/{igp,nos}.json`, fragment `website/changes/fragments/vrf-4f-ospf-in-an-instance.md`) | Updated in `1819400ba9` and Commit A; `website/compare/bgp.md` read and listed under `checked` | Yes |
| Departed & related architecture docs (15 pages under `docs/architecture/`) | Updated in `e494c93d32`, `1819400ba9`, and Commit A with source anchors verified by `./le doc check all` (0 findings on `4f` anchors) | Yes |
| Unchanged categories (API/RPC, wire format, plugin SDK, RFC summaries, test infra, route metadata keys) | Verified by `git show --name-status` across all `4f` commits: zero changes to OSPF wire encoding, SDK callback types, route metadata keys, or `standards/rfc/short/`; `RFC7684-5-1.json` re-recorded for added `network_instance` metric label | Yes |
