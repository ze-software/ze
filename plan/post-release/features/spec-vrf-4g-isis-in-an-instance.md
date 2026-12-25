# Spec: vrf-4g-isis-in-an-instance -- IS-IS runs inside a named network instance

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | protocol |
| Priority | P3 |
| Subsystem | isis |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). This is child 4g of Phase 4: it runs IS-IS (Level 1 and Level 2, IPv4 and IPv6) inside named network instances under the Option B2 single-process architecture (`plan/records/ruling-vrf-single-process-protocols.md`). |
| RFC gaps | - |
| Depends | spec-vrf-4a-instance-base-and-static (closed) |
| Phase | 5/5 |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4g of `plan/post-release/features/spec-vrf-4-protocols-and-services.md` (referred to as "the parent"), updated to Thomas's 2026-12-25 Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`). Under Option B2, `isis` stays a **single VRF-aware plugin process** serving the default instance and every configured named network instance — matching the proven 4a pattern in `internal/plugins/static/instance.go`. Consequently, 4g depends only on `4a` (closed), and has **no dependency on `4e-1`** (and no dependency on `4d`, since IS-IS has no BFD client).

An operator writes `network { instance <name> { isis { ... } } }`. The single `isis` plugin process holds a `map[string]*vrfISIS` wrapping one `*engine` per configured network instance (keeping `loggerPtr`, `metricsPtr`, `eventBusPtr`, `issueQueue`, `enginePanics`, and `routeInstallPtr` cleanly single-process). Each `vrfISIS` binds to its instance's member interfaces, routing table (`locrib.DefaultTables().Table(table)` in-process or `routeinstall.NewForTable(ctx, p, table)` when forked), per-table redistribution consumer (with its own per-consumer export chain, removing the package-level `exportChain` global) and IPv4/IPv6 producer (`Table: table`), `vrffollow` device-recreation watcher, doctor config-sanity checks, Prometheus `network_instance` metric labels, and CLI command scope. The default instance and each named instance can run Level 1, Level 2, IPv4, and IPv6 independently — even with the same System ID or overlapping prefixes, since their links never overlap — with zero cross-VRF leakage.

### Operator's view

An operator configures IS-IS inside `red` alongside (or without) a top-level `isis` block:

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
        isis {
            net [ 49.0001.0000.0000.0001.00 ];
            level l1-l2;
            interfaces {
                interface eth1 {
                    circuit-type point-to-point;
                    address-family ipv6-unicast { }
                }
            }
            filter {
                export { filters [ customer-export ]; final accept; }
            }
        }
        redistribute {
            destination isis { import static; }
        }
    }
}
```

Each instance states its own `net` (and optional `system-id`); nothing is inherited from a top-level `isis` block. Two instances may reuse the same System ID because their interfaces never share a Layer-2 link (AC-24). Per-instance `key-chains` stay scoped to their own instance through relative YANG `leafref` paths. Per-instance `filter { export { ... } }` compiles against top-level `policy { statement ... }` and applies strictly to that VRF's redistribution consumer.

Inspection and operational commands use the instance-first form from 4a:

```text
ze> show network instance red isis
ze> show network instance red isis neighbor
ze> show network instance red isis database
ze> show network instance red isis interface
ze> show network instance red isis hostname
ze> show network instance red isis spf-log
ze> show network instance red rib isis
ze> clear network instance red isis adjacency all
ze> clear network instance red isis counters
```

Bare `show isis ...` and `clear isis ...` commands continue to answer for the default instance. Bare `show rib isis` lists routes across all instances with `table` naming the instance (`default` or `<name>`, and `attributes.table-id` for named instances), while `show network instance red rib isis` lists `red` alone — matching `show rib static` from 4a.

### What Ze refuses

| The operator writes | Refusal (commit, reload, `ze config validate`) |
|---------------------|------------------------------------------------|
| `network { instance red { isis { interfaces { interface eth0 { } } } } }` where `eth0` is not a member of `red` | Refused by `InterfaceUse.InInstance`, naming the full path `network instance red isis interfaces interface eth0`, interface, and instance |
| `isis { interfaces { interface eth1 { } } }` where `eth1` belongs to `red`, OR `isis { interfaces { interface red { } } }` naming a VRF master device | Refused by `InterfaceUse.Values` (with `SendsPackets: true` matching `static` and `4f` OSPF so a VRF device name is also refused) |
| `network { instance red { isis { filter { import { ... } } } } }` | Refused at YANG schema parse as unknown under a named instance (matching `static`, because Loc-RIB `ribpolicy.Snapshot` currently carries one global source chain per protocol rather than per-table chains); `filter { export { ... } }` is supported per instance |
| Any SRv6 locator configuration inside a named instance's `isis` block (parent P-11) | `ze-isis-conf.yang` defines no SRv6 locator configuration under `grouping isis-instance-config` (refused at schema parse if written, and any future SRv6 locator config stays default-instance-only); named-instance engines never start `locator-origin` or `bgpls`, so received TLV 27 SRv6 locators in `red`'s LSDB never publish into the default-instance `locator-origin:snapshot` or BGP-LS feed |
| Invalid `drain-on-shutdown`, incompatible interface level, narrow metric > 63, missing/mismatched `system-id`, or invalid key chain under `network { instance red { isis { ... } } }` | Refused with the exact same validation checks as top-level `isis`, with problem and `fix` naming the full `network instance red isis ...` path |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform contracts, process boundary, compile-tag (`ze_isis`) rules
  → Decision: Every plugin must work identically in-process and forked (`routeinstall.NewForTable`, `issuequeue`, `OnExecuteInstanceCommand`).
  → Constraint: Core and `network-instance` never import `internal/plugins/isis`; IS-IS declares its own YANG augment, `registry.AddConfigNeed`, `InterfaceUse.InInstance`, and `policy.MustRegisterRouteChainPath`.
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 single-process routing plugins
  → Decision: `isis` runs as one VRF-aware process across all configured network instances; no `(instance, name)` plugin-host process duplication and no dependency on `4e-1`.
- [ ] `plan/post-release/features/spec-vrf-4-protocols-and-services.md` - Phase 4 contracts (`K-1`..`K-3`, `K-6`..`K-10`, `K-13`, `K-20`), proposals (`P-5`, `P-11`), and acceptance criteria (`AC-1`, `AC-10`, `AC-21`, `AC-24`, `AC-25`, `AC-30`)
  → Constraint: Each instance installs only into its own Loc-RIB table, redistributes only within its own table, labels all 31 `ze_isis_*` metrics with `network_instance`, refuses circuits outside the instance, recovers on VRF device recreation via `vrffollow`, and keeps SRv6 `locator-origin` / BGP-LS in the default instance only.
- [ ] `internal/plugins/isis/README.md` - IS-IS package layout and boundaries
  → Constraint: IS-IS owns PDU/TLV codec, transport, circuits, LSDB, SPF, redistribution wiring, and CLI; it never writes kernel routes directly (`sysrib` and `fib-*` own FIB programming).
- [ ] `docs/architecture/isis/README.md` - IS-IS architecture index
- [ ] `docs/architecture/isis/isis-4-component-config.md` - IS-IS registration, `ConfigTx`, `OnRoutingActivate`, incremental circuit reconcile, logger hook, and SRv6 `locator-origin` publisher
  → Constraint: `locator-origin:snapshot` publishes the router's default-instance SRv6 locator-to-originator map for BGP-MUP validation; named instances must not overwrite or pollute that snapshot (P-11).
- [ ] `docs/architecture/isis/isis-9-spf-rib.md` - Per-level IPv4/IPv6 SPF and Loc-RIB / forked route installation
  → Constraint: `initSPF()` currently hardcodes `locrib.Default()` and `routeinstall.New`; each `vrfISIS` must bind to its own table's Loc-RIB or `routeinstall.NewForTable(ctx, p, table)`.
- [ ] `docs/architecture/isis/isis-11-redistribution.md` - Bidirectional IS-IS redistribution
  → Constraint: `RegisterISISSources` must set `InstanceRoutes: true`, consumers must register per table via `ReregisterConsumer(table, consumer)` and unregister via `UnregisterConsumer(table, consumer)` on VRF removal, `exportChain` must live per `Consumer` (not package-global), and `Source` must stamp `Table: table` for IPv4 and IPv6 deltas and replays.
- [ ] `docs/architecture/isis/isis-12-ipv6.md` - Dual-stack IPv6 reachability (TLV 236) and `ze_isis_routes_installed` / redistribution metrics
  → Constraint: IPv4 and IPv6 installers share one `routeinstall.Sink` per VRF table when forked and one `ze_isis_routes_installed` metric handle labeled with `network_instance`.
- [ ] `docs/architecture/isis/isis-13-cli-diag-interop.md` - IS-IS CLI proxies, `show rib isis` provider, doctor checks, and canonical metric parity tests
  → Constraint: `register_shapes.go` must call `command.RegisterDeclaredCommandDeclarations(commandDecls())` so instance-capability is declared in-core before Stage 1, and `metrics_doc_test.go` enforces exact parity with `docs/plugin-development/metrics.md`.
- [ ] `docs/architecture/static-routes.md` - Proven 4a single-process multi-instance pattern (`ConfigRoots` with `*`, `AddConfigNeed`, `localInstanceStores`/`forkedInstanceStores`, `InterfaceUse.InInstance`, `OnExecuteInstanceCommand`, `show rib static` multi-instance rows)
  → Decision: Mirror `internal/plugins/static/instance.go` directly for `instanceRoot`, `AddConfigNeed`, per-table Loc-RIB/forked sink selection, `InterfaceUse.InInstance`, and `show rib` table labeling.
- [ ] `docs/architecture/forked-route-install.md` - `routeinstall.NewForTable(ctx, client, table)` for forked plugins
  → Constraint: Every forked `route-install` / `route-remove` entry must carry mandatory `table-id` (254 or 1000..1999).
- [ ] `docs/architecture/plugin/plugin-system.md` - Plugin registration, Option B2 decision, `ConfigRoots` wildcard semantics, `AddConfigNeed`, `JudgeDataPlaneWriter`
  → Constraint: Wildcard `ConfigRoots` (`network/instance/*/isis`) does not auto-load on its own; `registry.AddConfigNeed("network-instance", ...)` drives auto-load and `JudgeDataPlaneWriter`.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc1195.md` - Integrated IS-IS for IPv4, TLV 129/132/128/130, next-hop derivation, connected prefix advertisement
  → Constraint: Each VRF IS-IS engine emits TLV 129 and TLV 132 from its own member interfaces only and computes IPv4 routes over its own LSDB.
- [ ] `standards/rfc/short/rfc5305.md` - Wide metrics (TLV 22, TLV 135), `MAX_PATH_METRIC`, up/down bit
  → Constraint: Wide-metric origination, SPF bounds, and level-2-to-level-1 up/down bit apply unchanged inside each VRF engine.
- [ ] `standards/rfc/short/rfc5308.md` - Routing IPv6 with IS-IS (TLV 232, TLV 236, external X-bit, no link-local prefixes)
  → Constraint: Each VRF engine advertises only non-link-local IPv6 prefixes of its own member interfaces in TLV 236, sets the X-bit on redistributed IPv6 prefixes, and installs IPv6 routes into its own table.

**Key insights:**
- `internal/plugins/static/instance.go` proves the 4a Option B2 single-process multi-instance pattern (`instanceRoot`, `registry.AddConfigNeed("network-instance", ...)`, `localInstanceStores`/`forkedInstanceStores`, `InterfaceUse.InInstance`, `CommandDecl.Instance: true`, `RegisterDeclaredCommandDeclarations`, `OnExecuteInstanceCommand`). IS-IS mirrors it directly.
- IS-IS keeps all per-engine protocol state inside `*engine` (`server.go`), while `loggerPtr`, `eventBusPtr`, `metricsPtr`, `issueQueue`, `enginePanics`, and `routeInstallPtr` in `register.go` are naturally process-wide. Wrapping `*engine` in `map[string]*vrfISIS` requires zero plugin-host changes.
- Auditing every package-level `var` in `internal/plugins/isis/` exposed one cross-VRF hazard: `isisredistribute.exportChain` (`internal/plugins/isis/redistribute/export.go`) is a package-level `atomic.Pointer[exportPolicy]`. Moving it onto `*isisredistribute.Consumer` (deleting the package-level global per `ai/rules/no-layering.md`) makes per-VRF `filter { export }` cleanly isolated.
- Auditing `internal/component/config/redistribute/consumer.go` exposed that `ReregisterConsumer` has no symmetric `UnregisterConsumer(table uint32, c RedistConsumer) bool`. Adding it prevents a dead VRF `Consumer` from staying registered after a reload removes `isis` from one VRF while leaving `default` running.
- `internal/component/config/redistribute/destination.go` already supports named instances via `Destination{Name: "isis", ConfigRoot: "isis"}`; setting `InstanceRoutes: true` in `RegisterISISSources()` enables both directions (`destination isis` and `import isis`) inside `network { instance <name> { redistribute } }`.
- In `internal/plugins/isis/yang/ze-isis-conf.yang` and `ze-types.yang`, `grouping instance-level` uses `leafref { path "../../key-chains/name"; }` and `zt:interface-key-chain` uses `leafref { path "../../../../key-chains/name"; }`. Both are relative paths, so factoring `grouping isis-instance-config` scopes key-chain references to each VRF automatically.
- `internal/component/policy/yang/ze-policy-conf.yang` factors `grouping igp-export-chain` and `grouping igp-export-filter` (paralleling `rib-import-chain` / `rib-import-filter`), reused by `grouping igp-filter` and by `ze-isis-conf.yang`'s `/network/instance` augment (`uses policy:igp-export-filter;`, obeying Thomas's 2026-12-21 YANG-reuse ruling and reusable by `4f` OSPF). `policy.MustRegisterRouteChainPath` already supports `"*"` wildcards (`["network", "instance", "*", "isis", "filter", "export", "filters"]`). Omitting `filter { import }` inside the `/network/instance` augment matches `ze-static-conf.yang`, because `policy.RIBImport` currently compiles one global source chain per protocol.
- All 31 `ze_isis_*` Prometheus series (listed in `internal/plugins/isis/metrics_test.go`) gain the `network_instance` label (`default` or VRF name); `ze_isis_sockets_open` promotes from `Gauge` to `GaugeVec{network_instance}` and `ze_isis_lsp_change_events_refused_total` promotes from `Counter` to `CounterVec{network_instance}`. `internal/plugins/isis/metrics_doc_test.go` enforces exact parity with `docs/plugin-development/metrics.md`.
- `internal/plugins/isis/locator_origin.go` and `internal/plugins/isis/bgpls_export.go` handle received TLV 27 SRv6 locators and BGP-LS export for the default instance only; named-instance engines never start `locator-origin` or `bgpls` (P-11).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/isis/register.go` - Registers `isis` with `ConfigRoots: ["isis"]`, `WantsConfig: ["isis", "policy"]`, process-wide `loggerPtr`/`eventBusPtr`/`metricsPtr`/`routeInstallPtr`, single `*engine`, single `configredist.ReregisterConsumer(redistTable, consumer)` on table 254, single `isisredistribute.Source`, and `OnExecuteCommand` (no instance parameter). None of `commandDecls()` sets `Instance: true`.
- [ ] `internal/plugins/isis/register_shapes.go` - Registers `command.RegisterDeclaredShapes(commandDecls())` in `init()`, without calling `command.RegisterDeclaredCommandDeclarations(commandDecls())`.
- [ ] `internal/plugins/isis/config.go` - `parseISISConfig` reads only `section.Root == "isis"`, validates NET/system-id/levels/drain-on-shutdown/narrow metrics with hardcoded `"isis ..."` paths in errors and fixes.
- [ ] `internal/plugins/isis/config_tx.go` - `parseClockFreeConfig` checks only `section.Root == "isis"`, builds one `runtimeConfig{cfg, export}`, and enforces clock-dependent key-chain send-gap rules via `configParser`.
- [ ] `internal/plugins/isis/server.go` - `engine` owns one `transport.Transport`, `dispatcher`, `lsdb.LSDB`, `originator`, `circuits` maps, `spf.Computer`, `bgpls`, `locatorOrigin`, and registers adjacency/DIS/auth/reorigination/refusal metrics without a `network_instance` label.
- [ ] `internal/plugins/isis/spf_wiring.go` - `initSPF()` calls `initSPFWithLocRIB(locrib.Default())`; forked path calls `routeinstall.New(runCtx, client)` (main table 254 only, shared across IPv4 and IPv6 installers).
- [ ] `internal/plugins/isis/cmd_show.go` - Registers 9 builtin proxy RPCs (`ze-isis:show-*`, `ze-isis:clear-*`, `ze-isis:show-rib`) forwarding via `d.ForwardToPlugin(ctx, cmd, nil, ctx.PeerSelector())`.
- [ ] `internal/plugins/isis/show_views.go` - Renders overview, neighbor, database, interface, hostname, spf-log, and clear views on the single `*engine`.
- [ ] `internal/plugins/isis/show.go` - Builds hostname, interface, and SPF-log snapshots plus `clearAdjacencies` and `clearCounters` on the single `*engine`.
- [ ] `internal/plugins/isis/show_rib_provider.go` - `appendRIBRows` hardcodes `Table: ribrows.Text(routingtable.MainTableName)` ("default") and answers from a single `*engine`.
- [ ] `internal/plugins/isis/register_interface_use.go` - Registers `InterfaceUse` for default-instance `isis/interfaces/interface/name` only (no `InInstance` callback and `SendsPackets` currently unset).
- [ ] `internal/plugins/isis/events.go` - Emits `session-up`/`session-down`/`lsp-change` and raises `doctor-internal-defect` on bus refusal using bare subjects (`<sysID> <level>` / `<lspID>`) without instance scoping.
- [ ] `internal/plugins/isis/export_chain.go` - Compiles `isis filter export` and installs it via the package-level `isisredistribute.SetExportChain`.
- [ ] `internal/plugins/isis/redist_wiring.go` - Hardcodes `const redistTable = networkinstance.DefaultTableID`; `refreshConnectedPrefixes` reads `iface.Addresses(ic.Name)` per circuit interface directly.
- [ ] `internal/plugins/isis/redistribute/source.go` - `RegisterISISSources()` omits `InstanceRoutes: true`; `addEntry` hardcodes `Table: networkinstance.DefaultTableID` (254).
- [ ] `internal/plugins/isis/redistribute/ipv6.go` - `emitDeltaFamily` hardcodes `Table: networkinstance.DefaultTableID` (254) for IPv4/IPv6 removals.
- [ ] `internal/plugins/isis/redistribute/consumer.go` - Registers `ze_isis_redist_*` metrics without `network_instance` and reads the package-level `exportChain`.
- [ ] `internal/plugins/isis/redistribute/export.go` - Holds `exportChain` as a package-level `atomic.Pointer[exportPolicy]`.
- [ ] `internal/plugins/isis/locator_origin.go` - Publishes two-level SRv6 locator-originator snapshots on `locator-origin:snapshot` for the sole engine.
- [ ] `internal/plugins/isis/bgpls_export.go` - Publishes BGP-LS link-state snapshots for the sole engine.
- [ ] `internal/plugins/isis/drain.go` - Runs shutdown drain on the single `*engine`.
- [ ] `internal/plugins/isis/doctor.go` - `checkISISConfigSanity` inspects only top-level `tree.GetContainer("isis")`.
- [ ] `internal/plugins/isis/transport/metrics.go` - Registers the four transport metrics without `network_instance` (`ze_isis_sockets_open` as an unlabeled `Gauge`).
- [ ] `internal/plugins/isis/metrics_test.go` - Asserts the canonical set of 31 `ze_isis_*` series and labels.
- [ ] `internal/plugins/isis/metrics_doc_test.go` - Asserts exact type and label parity between registered `ze_isis_*` series and `docs/plugin-development/metrics.md`.
- [ ] `internal/plugins/isis/yang/ze-isis-conf.yang` - Declares top-level `container isis` only, with no `ze-network-instance-conf` import or augment.
- [ ] `internal/plugins/isis/yang/ze-isis-cmd.yang` - Declares `show isis*` and `clear isis*` command nodes.
- [ ] `internal/component/config/redistribute/consumer.go` - `ReregisterConsumer` keys by `(table, name)` with no `UnregisterConsumer`.
- [ ] `internal/component/config/redistribute/registry.go` - `RouteSource.InstanceRoutes` gates `import <source>` in named instances.
- [ ] `internal/component/config/redistribute/destination.go` - `Destination.ConfigRoot` already checks for the destination block inside named instances.
- [ ] `internal/plugins/static/instance.go` - Proven 4a single-process multi-instance pattern (`instanceRoot`, `localInstanceStores`, `forkedInstanceStores`, `answersFor`).
- [ ] `internal/plugins/static/register_shapes.go` - Calls `command.RegisterDeclaredCommandDeclarations(commandDecls())` in `init()`.
- [ ] `internal/plugins/static/register_interface_use.go` - Implements `InterfaceUse.InInstance` for named instances.
- [ ] `internal/plugins/static/cmd_show.go` - Builtin proxy forwarding via `d.ForwardToPlugin(ctx, cmd, nil, ctx.PeerSelector())`.
- [ ] `internal/plugins/static/yang/ze-static-conf.yang` - Augments `/network-instance:network/network-instance:instance` omitting `filter import`.
- [ ] `internal/core/vrffollow/follower.go` - Generic VRF device follower watching `iface:created` / `iface:down` and calling per-device callbacks with the current ifindex.
- [ ] `internal/component/policy/rib.go` - `policy.RIBImport` compiles one top-level source chain per protocol.
- [ ] `internal/component/policy/rib_compile.go` - Compiles Loc-RIB import chains into one global `ribpolicy.Snapshot`.
- [ ] `internal/component/policy/export_chain.go` - Compiles IGP `filter export` chains with `CompileExportChain`.
- [ ] `internal/component/policy/route_chain_path.go` - `MustRegisterRouteChainPath` supports `"*"` wildcards for list keys.
- [ ] `internal/component/policy/yang/ze-policy-conf.yang` - Defines `grouping rib-import-chain`, `grouping rib-import-filter`, and `grouping igp-filter` (which inlines `container export { uses filter-chain; }` directly instead of factoring `igp-export-chain` / `igp-export-filter`).

**Behavior to preserve:**
- A configuration without `network { instance ... { isis } }` preserves identical L2 PDUs, Hello/LSP/CSNP/PSNP timing, DIS elections, key-chain auth, IPv4/IPv6 SPF, `locator-origin` snapshots, BGP-LS export, shutdown drain, and bare CLI commands.
- All existing IS-IS unit, functional, and interop tests continue to pass (with the `network_instance="default"` label added to all 31 `ze_isis_*` Prometheus metrics per P-5).

**Behavior to change:**
- IS-IS runs inside any configured `network { instance <name> { isis { ... } } }` block within the single `isis` plugin process, with full per-VRF isolation of engines, Loc-RIB tables, redistribution (including per-VRF export chains and clean consumer unregistration on VRF removal), `vrffollow` device-loss recovery, doctor checks, CLI commands, and Prometheus metrics.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Wildcard config root & per-instance section delivery | `internal/plugins/static/instance.go` (`instanceRoot`), `internal/component/config/plugin_verify.go` (`ExtractConfigSubtree`) | Delivers one `sdk.ConfigSection` per network instance carrying `NetworkInstance`, `Table`, and `Interfaces` | Extends: `isis` declares `ConfigRoots: ["isis", "network/instance/*/isis"]` and `WantsConfig: ["isis", "network/instance/*/isis", "policy"]` and parses each delivered instance section |
| Order-independent config need | `internal/component/plugin/registry/config_need.go` (`AddConfigNeed`, `AnyEntry`, `AnyValue`) | Auto-loads a plugin only when an instance actually contains its block, and feeds `JudgeDataPlaneWriter` | Extends: `isis` calls `registry.AddConfigNeed("network-instance", ...)` in `registerISIS()` |
| Per-table Loc-RIB & forked route-install sink | `internal/core/rib/locrib/table_set.go` (`TableSet.Table`), `internal/core/rib/routeinstall/sink.go` (`NewForTable`), `internal/plugins/static/instance.go` (`localInstanceStores`, `forkedInstanceStores`) | Opens Loc-RIB table 254 or 1000..1999 in-process, or one RPC sink per table when forked | Extends: each `vrfISIS` passes its table's Loc-RIB or `routeinstall.NewForTable(ctx, p, table)` to `initSPFWithLocRIB` (shared by IPv4 and IPv6 installers) |
| Per-VRF interface membership validation | `internal/core/networkinstance/interface_use.go` (`InterfaceUse.InInstance`, `SendsPackets`), `internal/plugins/static/register_interface_use.go` | Refuses at commit/validate any interface outside the instance that names it, and refuses VRF master devices when `SendsPackets: true` | Extends: `internal/plugins/isis/register_interface_use.go` adds schema path `network/instance/isis/interfaces/interface/name`, sets `SendsPackets: true`, and populates `InInstance` |
| Reusable policy YANG filter groupings | `internal/component/policy/yang/ze-policy-conf.yang` (`grouping rib-import-chain`, `grouping rib-import-filter`, `grouping igp-filter`) | Shares `rib-import-chain` / `rib-import-filter` across protocols while `igp-filter` inlines `container export` | Extends: factors `grouping igp-export-chain` and `grouping igp-export-filter`, updates `igp-filter` to `uses rib-import-chain; uses igp-export-chain;`, and reuses `policy:igp-export-filter` in `ze-isis-conf.yang` (reusable by `4f` OSPF) |
| Instance-aware command dispatch & in-core declarations | `pkg/plugin/sdk/sdk_callbacks.go` (`OnExecuteInstanceCommand`), `pkg/plugin/rpc/types.go` (`CommandDecl.Instance`), `internal/plugins/static/register_shapes.go` (`RegisterDeclaredCommandDeclarations`) | Routes `<verb> network instance <name> <cmd>` with `sdk.CommandInstance{Name, TableID}` and advertises instance capability before Stage 1 | Extends: `isis` marks all 9 IS-IS commands `Instance: true`, registers declarations in `register_shapes.go`, switches to `OnExecuteInstanceCommand`, and dispatches to the matching `vrfISIS` (or aggregates all instances for bare `show rib isis`) |
| Table-keyed redistribution registry & destination declaration | `internal/component/config/redistribute/consumer.go` (`ReregisterConsumer`), `registry.go` (`RouteSource.InstanceRoutes`), `destination.go` (`Destination.ConfigRoot`) | Keys redistribution consumers by `(table, name)`, filters `RouteChangeEntry.Table`, and checks `Destination.ConfigRoot` inside named instances | Extends: adds `UnregisterConsumer(table, c)` to `consumer.go`; sets `InstanceRoutes: true` in `RegisterISISSources`; registers/unregisters one consumer per `vrfISIS` table and stamps `Table: table` on IPv4/IPv6 `Source` deltas and replays |
| Wildcard route-chain path registration | `internal/component/policy/route_chain_path.go` (`MustRegisterRouteChainPath`), `export_chain.go` (`CompileExportChain`) | Validates and completes `policy-filter` references at wildcarded list paths offline and compiles export chains | Extends: `isis` registers `["network", "instance", "*", "isis", "filter", "export", "filters"]` with `exportAttachment` and compiles per-VRF export chains installed on each `Consumer` (replacing the package-level `exportChain` global) |
| VRF device follower | `internal/core/vrffollow/follower.go` (`NewFollower`, `Follower.Register`) | Watches `iface:created` / `iface:down` (or clock fallback) and calls subscribers with the VRF device's current ifindex | Extends: `isis` runs one `vrffollow.Follower` and registers one callback per named `vrfISIS` to reopen circuits when its VRF device returns under a new ifindex (AC-10) |
| Per-engine IS-IS runtime | `internal/plugins/isis/server.go` (`engine`) | Self-contained IS-IS runtime (L2 transport, dispatcher, circuits, LSDB, SPF, drain) | Extends: held per VRF in `map[string]*vrfISIS` with `networkInstance` and `table` identity; `startBGPLS` and `startLocatorOrigin` run on `default` only (P-11) |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/isis` | "With no daemon running, a command that parses a config starts each declared external program in query mode" | agrees | `isis` is a built-in plugin and keeps `InProcessConfigVerifier` without starting external run loops |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/isis` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | `isis` stays a single VRF-aware plugin process holding `map[string]*vrfISIS` across all network instances |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "Every engine operation names the message it carries or `none` with a reason" | agrees | IS-IS uses existing declared engine operations (`route-install`, `route-remove`, `execute-command`, `report-issue`) with no undeclared message |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | IS-IS changes no engine-to-plugin event queue policy; `locator-origin` and `iface` subscriptions remain lossless |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "At boot, a plugin that only an optional dependency edge loads (one the config does not name) is dropped when it fails" | agrees | IS-IS auto-loads from a written `isis` or `network instance <name> isis` block via `AddConfigNeed` and stays fail-closed as an essential IGP |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/isis` | "Narrow exception to the 2026-11-23 bus-filter profile rule: `process.NewProcess` mints one internal, non-wire boolean grant" | agrees | IS-IS does not touch `process.NewProcess` or ExaBGP `AS_SET` grants |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | Network instances remain refused under `interface backend vpp` by `networkInstanceDataPlane`; IS-IS preserves that verdict |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | `networkinstance` enforces the single data-plane verdict uniformly across validate, commit, reload, and start |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP." | agrees | Firewall-specific VPP verifier; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Every data-plane selector names the plane it programs, `kernel` or `vpp`" | agrees | IS-IS keeps `NeedsDataPlane: true` and introduces no implementation-named data-plane selector |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | BGP-specific export next-hop ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent" | agrees | BGP-specific policychain ruling; IS-IS export chains reuse `policy.CompileExportChain` over `policy statement` |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps" | agrees | BGP-specific engine step ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding" | agrees | BGP-specific export chain ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Explicit next-hop addresses in `policy { statement <name> { rule <name> { set { next-hop <ip>; } } } }`" | agrees | BGP-specific next-hop address ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes" | agrees | BGP-specific export chain ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps" | agrees | IS-IS adds no automatic hidden filter-chain members |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start" | agrees | Applies to additional services; IS-IS keeps its existing essential-IGP startup contract |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel" | agrees | Additional-service startup exclusion; IS-IS is an essential IGP and never runs pruned |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The two rows of 2026-11-26 above hold for the additional services only. The essential services, which are the interfaces, the firewall, the FIB, the RIB, the IGPs (OSPF, IS-IS)" | agrees | IS-IS remains an essential IGP that holds boot rather than starting partially configured |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Each plugin registers its own implied entry in `plugin { mandatory { } }`." | agrees | Superseded by the 2026-12-14 row below; IS-IS adds no `mandatory` declaration |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "When a plugin whose `mandatory` value is `yes` fails at boot, ze keeps only the management plane running" | agrees | Superseded by the 2026-12-14 row below; IS-IS adds no management-only recovery mode |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Keep existing plugin failure handling. This supersedes both plugin proposals of 2026-11-30 above. Configuration apply order is independent of process startup." | agrees | IS-IS keeps existing plugin failure handling and applies at its single `rib distance isis` (115) step across all VRFs |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The reactor's subscriber of `bgp:filter-definition-changed` (`Reactor.onFilterDefinitionChanged`) reaches the peers without the reactor lock" | agrees | BGP reactor locking ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The two reactor commands that write to a peer's session under the reactor lock" | agrees | BGP reactor locking ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group that cannot construct its members is reported" | agrees | BGP peer failure ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | BGP peer retry ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "A firewall term's `source-address` and `destination-address` are leaf-lists" | agrees | Firewall YANG ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib` in the hybrid router model" | agrees | IS-IS keeps `RegisterLDPDecoratable` on main-table routes; `sysrib` already restricts LDP decoration to table 254 |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Ze provides the built-in `admin` and `read-only` authorization profiles" | agrees | Authz profiles; IS-IS instance commands obey existing authorization via the dispatcher |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "A BGP prefix-list entry may name an address group (`policy address-group`) in place of its one prefix." | agrees | BGP prefix-list ruling; IS-IS export chains reuse `policy statement` unchanged |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Ze accepts by default a second BGP session whose neighbor presents a router-id" | agrees | BGP router-id ruling; unaffected by IS-IS |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "Ze never starts with a policy route (`policy route`) left out because its configuration was refused" | agrees | Config rescue ruling; IS-IS changes no startup rescue path |
| `docs/architecture/core-design.md` | Design decisions | `internal/plugins/isis` | "The two 2026-11-26 and 2026-11-29 rows above stand with the earlier-configuration start path" | agrees | Config rescue ruling; an invalid named-instance IS-IS config fails parse/verify cleanly without partial pruning |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/isis` | "The token-position rule for operational commands stays unchanged." | agrees | IS-IS uses 4a's `<verb> network instance <name> isis ...` prefix and changes no token-position rule |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/isis` | "The BGP Egress Peer Engineering and link-state exporter configuration paths are `bgp epe` and `bgp ls-export`." | agrees | BGP config paths; IS-IS keeps default-instance BGP-LS export unchanged and does not export named instances |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it" | agrees | All `show network instance <name> isis ...` commands keep existing pipe-based scope, views, and formatting |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A pipe operation works on the answer of the command before it. It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | `show rib isis` and `show network instance <name> rib isis` flow through the registered `isis` protocol provider and return `show rib`'s routes envelope |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "When BGP graceful restart is enabled, reserve storage for its restart marker before it is needed." | agrees | BGP graceful-restart ruling; IS-IS has no graceful restart |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | IS-IS keeps its existing structured JSON shapes unchanged and lets the shared renderer format text/table |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | BGP command ruling (superseded below); IS-IS keeps `RegisterChildBoundary(cmdShowISIS)` unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Interface admin state (`up`/`down`), MTU, MAC address, and interface/IP migration are declarative through configuration editing" | agrees | IS-IS adds no imperative interface mutation command |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Interface CLI ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Each operational subject owns one rich, logically nested data tree. Its bare default prints what an operator needs with no pipe." | agrees | `show network instance <name> isis` and its subcommands return the exact same rich trees scoped to `<name>` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "are standard pipe commands across subjects. Server-side indexed narrowing uses" | agrees | IS-IS keeps `status`, `summary`, and `limit` pipes identically in default and named instances |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Human rendering" | agrees | IS-IS returns structured JSON rows and lets the shared renderer fit terminal width |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Identity-keyed maps no longer exist in `show bgp*` or anywhere in Ze." | agrees | Every IS-IS operational answer remains a list of rows with explicit identity fields |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "`peer` vs `address` field names across all five `show bgp` peer-row commands" | agrees | BGP peer-row ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Uniform route payload shape and pipe lookup: every BGP route row" | agrees | `show rib isis` uses `ribrows.Row[ribRowAttributes]` with core keys at top level (`table`) and IS-IS fields under `attributes` (`table-id` for named instances) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Every command that has" | agrees | IS-IS commands keep their declared `DefaultSelector` (`system-id`, `lsp-id`, `name`) on both bare and instance-scoped forms |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "When the one word typed after a command names a view that command registers" | agrees | Handled uniformly by the dispatcher before `OnExecuteInstanceCommand` runs |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A word left over after a command's declared grammar, and after the view-word or default-selector rewrite, is refused by the dispatcher" | agrees | IS-IS handlers still take no free positional words; the dispatcher refuses leftover words before forwarding |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Every command declares, for each of its" | agrees | IS-IS `pipeDecls()` keeps typed `KeyValues` (`system-id`, `lsp-id`, `name`) unchanged for instance commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "On `show bgp` and `show bgp rib`, whose" | agrees | BGP family value-kind ruling; `show rib isis` uses canonical `ipv4/unicast` and `ipv6/unicast` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Before the first release Ze owes no backward compatibility to its own earlier command spellings." | agrees | IS-IS adds no legacy aliases or compatibility shims; `isisredistribute.exportChain` global is replaced directly |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A command may not register a view (a pipe operation or a pipe alias of that command) whose name is the name of one of that command's child commands" | agrees | IS-IS registers no new views clashing with child commands |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A configured object whose name is the word of a child command, below a command that selects that object" | agrees | Derived from the command registry; IS-IS adds no hand-maintained reserved-word list |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "The one word typed after `show bgp rib` is an IP form and only an IP form" | agrees | `show rib isis` / `show network instance <name> rib isis` uses the registered `isis` provider on `show rib` |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "is pre-processing: it narrows the command's own data, in the daemon or the plugin, before the command answers." | agrees | Enforced by the dispatcher pipeline builder before forwarding to IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "The BGP peers are their own subject, `show bgp peer`, singular as every command is" | agrees | BGP CLI ruling; IS-IS commands are already singular (`neighbor`, `interface`, `hostname`) |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "`show bgp peer` answers the peer rows themselves, a list, not the overview record" | agrees | BGP peer-row ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "answers the BGP summary as the summary command of the other NOSes does" | agrees | BGP summary ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "the state cell of each peer of" | agrees | BGP summary state-cell ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A transition row of" | agrees | BGP history ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "Every operational JSON key and every displayed CLI table heading is plain English, lowercase, hyphen-connected (`kebab-case`)" | agrees | All IS-IS JSON keys (including `table` and `table-id` on `show rib isis` rows) are lowercase kebab-case with no display-only heading overrides |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "On `show bgp peer`, the default key is `name`." | agrees | BGP peer default-key ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "we also want to be able to filter per the destination ip (ip)" | agrees | BGP peer IP-filter ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "selects peers in remote AS 65001." | agrees | BGP peer ASN-filter ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "On `show bgp peer`, `name` selects a configured name only." | agrees | BGP peer name-vs-ip ruling; unaffected by IS-IS |
| `docs/architecture/api/commands.md` | Design decisions | `internal/plugins/isis` | "A named commit holds announcements through its own action, `request commit announce <name> peer <selector> text <update text>`." | agrees | BGP commit-announce ruling; unaffected by IS-IS |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/isis` | "The RIB code the reactor code are based on the same commit compile" | agrees | IS-IS uses built-in IPv4/IPv6 unicast families compiled from the same commit in both in-process and forked runs |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "The short form at the edge of the tree is a screen display only." | agrees | IS-IS changes no config printer or edge-collapse behavior |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | IS-IS changes no grouped-list printing rule |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "A validation hint whose line is the line that opens a context" | agrees | Editor validation-hint placement is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "A deactivated list entry never shares its key with another entry of the same list." | agrees | Deactivated list-entry rules apply unchanged to `network instance` and `isis` lists |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "`ze config edit -f` refuses a config name the folder's store holds as a stored config" | agrees | Editor `-f` store-name refusal is untouched |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "`connection md5` of a BGP peer, a group and a dynamic group holds `password` alone." | agrees | BGP TCP-MD5 ruling; unaffected by IS-IS |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "A BGP configuration where the address of a single peer is inside the `range` of a dynamic group is refused" | agrees | BGP dynamic-group overlap ruling; unaffected by IS-IS |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/isis` | "A duplicate watchdog route, or a watchdog route of an address family Ze does not know" | agrees | BGP watchdog startup ruling; unaffected by IS-IS |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "we should use/store the hash of the yang we pre-compiled and check against it" | agrees | `ze-isis-conf.yang` edits follow the standard YANG compiler hash pipeline |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A fresh download generates the built-in YANG cache on its first build." | agrees | No generated YANG cache files are committed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The interactive CLI and config editor follow shell key conventions" | agrees | Editor key handling is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The settings a client gives feature X (the BFD timers or the BFD profile a BGP peer uses) are X's configuration." | agrees | `ze-isis-conf.yang` augments `/network-instance:network/network-instance:instance` itself so removing `ze_isis` removes `isis` from instances cleanly |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "BGP BFD leaves (`strict`, `hold-down`, `hold-time`)" | agrees | BGP BFD ruling; unaffected by IS-IS |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "BFD client grammar across BGP, OSPFv2/OSPFv3, and static routes" | agrees | IS-IS has no BFD client |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Editor session adoption is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The adoption offer is by identity (account and origin)." | agrees | Editor session adoption is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Adopting requires the `config set` permission" | agrees | Editor session adoption is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Only the sessions of the same user and the same origin are offered for adoption" | agrees | Editor session adoption is untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The config editor's session verbs are verb first" | agrees | Editor session verbs are untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The allow and deny source lists of a service are checked by the service itself" | agrees | Service source-access lists; IS-IS is L2 and has no IP socket source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "WireGuard, whose socket the kernel holds, offers the same allow and deny source lists" | agrees | WireGuard ruling; unaffected by IS-IS |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "`policy { address-group <name> }` is Ze's one named list of addresses and prefixes." | agrees | IS-IS export chains reuse `policy { statement }` and its `@address-group` support unchanged |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Refuse the commit: a deny, drop or reject rule that names an empty address group" | agrees | Address-group validation; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Address-group validation; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A deny, drop or reject rule whose own address list is the literal `[ none ]`" | agrees | Address-group validation; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The row above that begins" | agrees | Address-group validation; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Every named definition a config references by `@name` lives under `policy`" | agrees | IS-IS introduces no `@name` definitions outside `policy` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "An address group names each source of its members by the form of its entries" | agrees | Address-group syntax; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A list may name a defined empty group alongside other members." | agrees | Address-group validation; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Policy group names; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A nonempty group with no address of the table’s family is refused" | agrees | Firewall group family check; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The longest matching prefix wins across service `allow-from` and `deny-from`." | agrees | Service ACL ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Equal-length matches on both service lists deny access." | agrees | Service ACL ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A management access change that would lock out the committing session requires a confirmed commit" | agrees | Commit lockout guard; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | `policy` root protection; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Investigate chained set lookups and XFRM marks before setting any expansion limit" | agrees | IPsec/firewall ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "An address group has at most one membership source among `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Address-group ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "An address group `url` accepts HTTP and HTTPS without a scheme warning." | agrees | Address-group URL ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Use the group-level `invert yes` modifier for the complement of membership." | agrees | Address-group invert ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "`invert yes` applies to `cidr`, `dns`, `url`, `country` and `dynamic`." | agrees | Address-group invert ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The 2026-12-12 row above is narrowed under the Linux `nf_tables` limit" | agrees | Firewall dynamic-set invert ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Correlated `(source, destination)` 2-tuples stay separate from unary `address-group` so BGP prefix-lists and service ACLs never encounter pairs." | agrees | Superseded by 2026-12-20 row below; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Add `external` as a 6th mutually exclusive firewall-augmented membership source" | agrees | Firewall external-set ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The two 2026-12-18 rows above are superseded where they add `policy address-pair-group`" | agrees | Firewall address-group ruling; untouched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "When the same YANG structure or type is needed in two places, factor it into a reusable grouping or typedef and reach it through YANG import (uses / type) rather than defining the same YANG twice." | agrees | `ze-isis-conf.yang` factors `grouping isis-instance-config` once and reuses it via `uses` in both top-level `container isis` and the `/network-instance:network/network-instance:instance` augment, and `ze-policy-conf.yang` factors `grouping igp-export-chain` / `grouping igp-export-filter` so neither `ze-isis-conf.yang` nor `igp-filter` duplicates `container export` |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Use `tcp-mss` for the fixed MSS in firewall and policy routing rules, and `key-chain` for IS-IS and OSPF key references." | agrees | `grouping isis-instance-config` keeps `key-chain` spelling unchanged in both default and named instances |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Every service that contacts a configured server states the source address of its packets" | agrees | IS-IS runs over raw Layer 2 and contacts no configured remote IP server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The source address of the row above is set on each server, not once for the service" | agrees | Outbound server source-address ruling; unaffected by IS-IS |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Ze has no built-in server. It contacts no outside service" | agrees | IS-IS contacts no built-in external server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "An IPsec peer that Ze connects to follows the source address rule of a server" | agrees | IPsec ruling; unaffected by IS-IS |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Completion lists the well-known public DNS servers" | agrees | DNS/whois completion ruling; unaffected by IS-IS |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "On a service that binds its own listeners (`service dns-resolver`, `environment mcp`, `l2tp auth radius`), outbound `source-address` also accepts `listener`" | agrees | Outbound listener source-address ruling; unaffected by IS-IS |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The 2026-12-12 `policy` root protection row above stands with the earlier-configuration start path" | agrees | `policy` root rescue ruling; unaffected by IS-IS |
| `docs/architecture/isis/isis-3-l2-transport.md` | Owned metrics | `internal/plugins/isis/transport` | "`ze_isis_frames_received_total{interface}`," | departs | All four transport series gain the `network_instance` label (`default` or VRF name), and `ze_isis_sockets_open` becomes `GaugeVec{network_instance}` (P-5) |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: registration, never a switch | `internal/plugins/isis` | "name `isis`, the embedded YANG, `ConfigRoots ["isis"]`, dependencies on" | departs | `ConfigRoots` adds `"network/instance/*/isis"` beside `"isis"` with `registry.AddConfigNeed("network-instance", ...)` for multi-VRF auto-loading |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: one transaction owns runtime config and the export chain | `internal/plugins/isis` | "`sdk.ConfigTx` retains the parsed IS-IS config and its compiled export chain as" | departs | `sdk.ConfigTx` retains `multiRuntimeConfig` (per-instance map of parsed IS-IS config, table ID, and compiled export chain across default and named instances) and reconciles added, changed, and removed `vrfISIS` entries atomically with self-undo |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: SRv6 locator-originator snapshots cross the EventBus | `internal/plugins/isis` | "its two-level SRv6 locator-to-originator map on the EventBus through" | departs | `locator-origin:snapshot` publication and `locator-origin:snapshot-request` replay run on the `default` `vrfISIS` engine only; named-instance engines never start `locator-origin` or publish into the default-instance locator table (parent P-11) |
| `docs/architecture/isis/isis-5-adjacency.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_adjacencies_up{level,interface}` and `ze_isis_adjacencies_total{level}`." | departs | Both adjacency series gain the `network_instance` label (P-5) |
| `docs/architecture/isis/isis-6-lsdb.md` | Decision: engine glue lives in its own root file | `internal/plugins/isis/lsdb` | "`ze_isis_lsp_change_events_refused_total` and logs only the first, because the" | departs | `ze_isis_lsp_change_events_refused_total` becomes `CounterVec{network_instance}`, and all five LSDB series (`ze_isis_lsps`, `ze_isis_lsp_fragments`, `ze_isis_lsp_originations_total`, `ze_isis_sequence_wraps_total`, `ze_isis_purges_total`) gain the `network_instance` label (P-5) |
| `docs/architecture/isis/isis-7-flooding.md` | Decision: metrics behind one atomic pointer | `internal/plugins/isis/lsdb` | "Owned series: `ze_isis_lsps_received_total{level}`," | departs | All eight flooding/SNP series gain the `network_instance` label (P-5) |
| `docs/architecture/isis/isis-8-dis-broadcast.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_dis_elections_total{level}` and `ze_isis_pseudonode_lsps{level}`." | departs | Both DIS series gain the `network_instance` label (P-5) |
| `docs/architecture/isis/isis-9-spf-rib.md` | Owned metrics | `internal/plugins/isis/spf` | "`ze_isis_routes_installed{level,afi}` on the installer." | departs | All four SPF/installer series gain the `network_instance` label (P-5), and each `vrfISIS` installs into its own Loc-RIB table or `routeinstall.NewForTable(ctx, p, table)` |
| `docs/architecture/isis/isis-10-auth.md` | Owned metric | `internal/plugins/isis` | "`ze_isis_auth_failures_total{level,interface}`." | departs | Gains the `network_instance` label (P-5) |
| `docs/architecture/isis/isis-11-redistribution.md` | Decision: the export chain decides what enters the LSP | `internal/plugins/isis/redistribute` | "`isis filter export` chain first (`redistribute/export.go`, `exportVerdict`). A" | departs | Export chains move from the package-level `exportChain` global (`SetExportChain`) onto each per-VRF `*Consumer` (`c.SetExportChain`), and the package-level global is deleted so default and named instances judge redistributed routes independently |
| `docs/architecture/isis/isis-11-redistribution.md` | Owned metrics | `internal/plugins/isis/redistribute` | "`ze_isis_redist_injected_total{source,afi}`," | departs | All four redistribution series gain the `network_instance` label (P-5), redistribution scopes per table (K-9), and export chains live per consumer |
| `docs/architecture/isis/isis-12-ipv6.md` | Consequences | `internal/plugins/isis` | "`ze_isis_routes_installed{level,afi}` and the redistribution counters. Both" | departs | Both `ze_isis_routes_installed` and the IPv6 redistribution counters carry `network_instance` so multiple VRFs stay distinct on the shared registry (P-5) |
| `docs/architecture/isis/isis-13-cli-diag-interop.md` | Decision: IS-IS routes are the isis provider of `show rib` | `internal/plugins/isis` | "- `table` is `default`." | departs | `table` is `default` for the default instance and `<name>` for a named instance (with `attributes.table-id` for named instances); bare `show rib isis` lists all instances while `show network instance <name> rib isis` lists `<name>` alone |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/plugins/isis` | "main table. Two of them, `connected` and `static`, also install the routes of a" | departs | `isis` also installs its computed IPv4 and IPv6 routes into the Loc-RIB of each named network instance's table |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/plugins/isis` | "the missing option, `CONFIG_NET_VRF`. Any other key inside an instance (`bgp`, `ospf`, `isis`," | departs | `isis` becomes a supported key inside `network { instance <name> }`, and `redistribute` accepts `destination isis` and `import isis` in an instance |
| `docs/architecture/forked-route-install.md` | A sink per installer, not a remote Loc-RIB | `internal/plugins/isis` | "The connected plugin opens one sink for each instance that has a prefix, and static one for each instance that has a static route." | departs | Forked `isis` also opens one `routeinstall.NewForTable(ctx, client, table)` sink per named network instance (shared between its IPv4 and IPv6 installers) |
| `docs/architecture/cli/command-namespacing.md` | Why the shipped CLI isn't `router`-rooted, and what VRF changes | `internal/plugins/isis` | "Because the routing protocols of Ze run in the default instance only, and so do its" | departs | IS-IS now runs inside named network instances (`network { instance <name> { isis } }`) in a single VRF-aware process (Option B2), and all 9 IS-IS commands (`show isis*`, `clear isis*`, `show rib isis`) declare `CommandDecl.Instance: true` to join the instance-enabled command set |
| `standards/rfc/short/rfc1195.md` | Compliance Checklist | `internal/plugins/isis` | "[RFC1195-5.2-2] [MUST] In Link State Packets, this field contains a list of one or more IP addresses corresponding to one or more interfaces of the router which originates the LSP. Each IP-capable router must include this field in its LSPs. (§5.2)" | agrees | Each `vrfISIS` collects IPv4 interface addresses strictly from its own configured member circuits (`iface.Addresses(ic.Name)`), never leaking addresses from other instances |
| `standards/rfc/short/rfc5305.md` | Compliance Checklist | `internal/plugins/isis` | "[RFC5305-4.1-2] [SHALL] The up/down bit SHALL be set to 0 when a prefix is first injected into IS-IS (Section 4.1)" | agrees | Per-VRF redistribution consumers inject TLV 135 prefixes into that VRF's LSPs with the up/down bit clear |
| `standards/rfc/short/rfc5308.md` | Compliance Checklist | `internal/plugins/isis` | "[RFC5308-2-3] [SHALL] If the prefix was distributed into IS-IS from another routing protocol, the external bit SHALL be set to 1. (§2)" | agrees | Per-VRF redistribution consumers inject IPv6 prefixes into that VRF's LSPs in TLV 236 with the external bit set and link-local prefixes excluded |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Diagram

```text
  network { instance red { table 1001; interface [ eth1 ]; isis { ... } } }
                                     |
                      config verify / configure / apply
                      (section: root="network/instance/*/isis",
                       network-instance="red", table=1001, interfaces=[eth1])
                                     |
                                     v
                     +-------------------------------+
                     |    single `isis` plugin       |
                     |  (shared logger/metrics/bus,  |
                     |   issueQueue, enginePanics,   |
                     |   routeInstallPtr, vrffollow) |
                     +---------------+---------------+
                                     |
          +--------------------------+--------------------------+
          | vrfISIS["default"] (table 254)                      | vrfISIS["red"] (table 1001)
          |  - *engine (L2 transport, LSDB, SPF)                |  - *engine (L2 transport, LSDB, SPF)
          |  - bgpls & locator-origin enabled                   |  - locator-origin & bgpls disabled (P-11)
          |  - locrib table 254 / sink(254)                     |  - locrib table 1001 / sink(1001)
          |  - redist consumer(254, exportChain) / source(254)  |  - redist consumer(1001, exportChain) / source(1001)
          |  - metrics labeled network_instance="default"       |  - metrics labeled network_instance="red"
          +--------------------------+--------------------------+  - vrffollow("red") circuit reopen hook
                                     |                                        |
                                     v                                        v
                               Loc-RIB 254                              Loc-RIB 1001
                                     |                                        |
                                     +---------------> sysrib <---------------+
                                                         |
                                             fib-kernel: table 254, table 1001
```

### Entry Point
- Configuration: `network { instance <name> { isis { ... } } }` delivered as `sdk.ConfigSection` with `Root: "network/instance/*/isis"`, `NetworkInstance: "<name>"`, `Table: <1000..1999>`, and `Interfaces: [...]` alongside top-level `isis` and `policy`.
- Commands: `<verb> network instance <name> isis ...` and `show network instance <name> rib isis`, delivered via `OnExecuteInstanceCommand` with `sdk.CommandInstance{Name, TableID}`.
- Events: `vrffollow` link events (`iface:created`, `iface:down`) for named instances (reopening L2 circuits when a VRF device is deleted and recreated with a new ifindex), plus default-only `locator-origin:snapshot-request` and `link-state` replay events.

### Transformation Path
1. `internal/component/policy/yang/ze-policy-conf.yang` factors `grouping igp-export-chain` and `grouping igp-export-filter` (paralleling `rib-import-chain` / `rib-import-filter`) and updates `grouping igp-filter` to `uses rib-import-chain; uses igp-export-chain;`. `internal/plugins/isis/yang/ze-isis-conf.yang` extracts `grouping isis-instance-config` from `container isis` and augments `/network-instance:network/network-instance:instance` with `container isis` using `isis-instance-config` plus `uses policy:igp-export-filter;` (omitting `filter import` under `/network/instance` to match `ze-static-conf.yang`, avoiding any duplicated `container export` definition, and keeping `key-chains/name` `leafref` relative to each instance).
2. `registry.AddConfigNeed("network-instance", ...)` loads `isis` whenever any network instance contains an `isis` block, and `policy.MustRegisterRouteChainPath([]string{"network", "instance", "*", "isis", "filter", "export", "filters"}, exportAttachment)` validates and completes named-instance export chains offline.
3. Config verification parses top-level `isis` and every `network/instance/*/isis` section independently (validating `ni.ValidateTableID(section.NetworkInstance, section.Table)` on every named instance, running `validateConfig`, `validateInterfaceLevels`, `validateDrainOnShutdown`, `validateKeyChains`, `sendGaps`, and per-instance `policy.CompileExportChain`), formatting every refusal and fix with the full `network instance <name> isis ...` path for named instances.
4. `InterfaceUse.InInstance` verifies every circuit under an instance's `isis` block names an interface belonging to that instance, while `Values` with `SendsPackets: true` refuses both VRF member interfaces and VRF master devices under top-level `isis`.
5. `sdk.ConfigTx` holds `multiRuntimeConfig` (`map[string]vrfRuntimeConfig` keyed by instance name) so apply and rollback reconcile added, changed, and removed `vrfISIS` entries atomically with self-undo on partial failure (`ErrRunningConfigLost` if undo also fails).
6. Each `vrfISIS` constructs its `*engine` wired to its table's Loc-RIB (`locrib.DefaultTables().Table(table)`) or forked sink (`routeinstall.NewForTable(ctx, p, table)`), binds all 31 `ze_isis_*` metrics with `network_instance` (`"default"` or VRF name), scopes `events.go` report-bus refusal subjects (`warnSessionEventRefused` / `noteLSPChangeRefused`) by instance when in a named instance (preserving default-instance subjects verbatim), registers its own redistribution `Consumer` (holding its own `exportChain`) on `table` (unregistering via `configredist.UnregisterConsumer` when removed) and IPv4/IPv6 `Source` (`Table: table`), and for named instances registers a `vrffollow.Follower` callback while never starting `locator-origin` or `bgpls` (P-11).
7. `OnExecuteInstanceCommand` dispatches `show/clear isis*` to the matching `vrfISIS` (defaulting to `"default"` when `instance.Name == ""`) and answers `show isis rib` with all instances on bare `show rib isis` (stamping `table` and `attributes.table-id`) or strictly `<name>` on `show network instance <name> rib isis`.
8. `OnDrain` fans out `v.eng.drain(drainCtx, input)` concurrently across all active `vrfISIS` entries within the shared drain deadline.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ `isis` plugin | `sdk.ConfigSection` carrying `Root`, `NetworkInstance`, `Table`, `Interfaces` | Yes |
| `isis` plugin ↔ Engine (forked routes) | `routeinstall.NewForTable(ctx, p, table)` over `route-install` / `route-remove` RPC with mandatory `table-id` | Yes |
| `isis` plugin ↔ Engine (commands) | `OnExecuteInstanceCommand` with `sdk.CommandInstance{Name, TableID}` | Yes |
| `isis` plugin ↔ `redistribute` | `configredist.ReregisterConsumer(table, c)` / `UnregisterConsumer(table, c)` and `redistevents.RouteChangeEntry{Table: table}` (IPv4 and IPv6) | Yes |
| `isis` plugin ↔ `iface` / kernel | Raw `AF_PACKET` Layer-2 sockets bound per member interface; `vrffollow` device-recreation notifications (`iface:created`, `iface:down`) | Yes |

### Changed-Wire Census

No IS-IS Layer-2 PDU or TLV wire format (ISO/IEC 10589, RFC 1195, RFC 5305, RFC 5308, RFC 5301, RFC 5310) changes, and no new plugin-engine RPC wire schema is introduced: `sdk.ConfigSection` (`network-instance`, `table`, `interfaces`), `ExecuteCommandInput` (`network-instance`), `RouteInstallEntry.TableID`, and `redistevents.RouteChangeEntry.Table` already exist from Phase 2 and Phase 4a. Only the values populated by IS-IS on those existing internal wires change so named instances carry their table ID and instance name.

**Search evidence:** Searched `internal/plugins/isis/` and `internal/component/config/redistribute/` with `rg` for `routeinstall.New`, `locrib.Default`, `ReregisterConsumer`, `OnExecuteCommand`, `DefaultTableID`, `locator-origin`, `linkstateevents`, and `SetExportChain`. Positive controls confirmed: `internal/plugins/isis/spf_wiring.go` (`initSPF`, `initSPFWithLocRIB`), `internal/plugins/isis/register.go` (`runISISPluginWithFactory`, `OnExecuteCommand`), `internal/plugins/isis/redistribute/source.go` (`addEntry`) and `internal/plugins/isis/redistribute/ipv6.go` (`emitDeltaFamily`), `internal/plugins/isis/redistribute/export.go` (`exportChain`), `internal/plugins/isis/locator_origin.go` (`startLocatorOrigin`), and `internal/plugins/isis/bgpls_export.go` (`startBGPLS`).

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `redistevents.RouteChangeEntry.Table` | writer | `internal/plugins/isis/redistribute/source.go` (`addEntry`, `Source.Replay`), `internal/plugins/isis/redistribute/ipv6.go` (`emitDeltaFamily`) | Currently stamps `networkinstance.DefaultTableID` (254) unconditionally | Change: add `table uint32` on `Source` (`NewSourceForTable(bus, table)`) and stamp `s.table` on IPv4/IPv6 adds, removes, and replays |
| `redistevents.RouteChangeEntry.Table` | reader | `internal/plugins/redistribute/` (orchestrator) & `internal/component/config/redistribute/consumer.go` (`ReregisterConsumer`, `UnregisterConsumer`, `LookupConsumer`) | Already filters and dispatches by `RouteChangeEntry.Table` to `(table, destination)` consumers | Preserve reader behavior; add `UnregisterConsumer(table, c)` so removed VRF instances unregister cleanly |
| `ze-plugin-engine:route-install` / `:route-remove` (`table-id`) | writer | `internal/plugins/isis/spf_wiring.go` (`initSPFWithLocRIB`) | Currently calls `routeinstall.New(runCtx, client)` (hardcodes table 254) | Change: call `routeinstall.NewForTable(runCtx, client, table)` per `vrfISIS` (shared across IPv4 and IPv6 installers) |
| `ze-plugin-engine:route-install` / `:route-remove` (`table-id`) | reader | `internal/component/plugin/server/dispatch_route.go` (`applyRouteInstall`, `applyRouteRemove`) | Already requires `table-id` (254 or 1000..1999) and writes to `locrib.DefaultTables().Table(tableID)` | Preserve unchanged (already proven in Phase 2 and 4a) |
| `ze-plugin-engine:execute-command` (`network-instance`) | writer | `internal/component/plugin/server/command.go` (`Dispatcher.ForwardToPlugin`) & `internal/plugins/isis/cmd_show.go` (`forwardToISIS`) | `ForwardToPlugin` already forwards `ctx.Instance()` on `ExecuteCommandInput` when `CommandDecl.Instance` is true | Preserve proxy forwarding; set `Instance: true` in `commandDecls()` and register in-core declarations in `register_shapes.go` |
| `ze-plugin-engine:execute-command` (`network-instance`) | reader | `internal/plugins/isis/register.go` (`runISISPluginWithFactory`) | Currently uses `OnExecuteCommand`, whose SDK wrapper refuses non-default instances | Change: switch to `OnExecuteInstanceCommand` and route to the target `vrfISIS` (or aggregate all instances for bare `show rib isis`) |
| `locator-origin:snapshot` & `locator-origin:snapshot-request` | writer / reader | `internal/plugins/isis/locator_origin.go` (`startLocatorOrigin`, `handleLocatorOriginEvent`), `internal/component/bgp/reactor/register_locator_origin.go` (`subscribeLocatorOrigins`) | Currently wired on the single engine | Preserve for `default` `vrfISIS` only; named-instance engines never call `startLocatorOrigin` or answer replay requests (P-11) |
| `isis:link-state` (`linkstateevents`) | writer / reader | `internal/plugins/isis/bgpls_export.go` (`startBGPLS`, `publishBGPLS`), `internal/component/bgp/plugins/ls_export/` | Currently wired on the single engine | Preserve for `default` `vrfISIS` only; named-instance engines never call `startBGPLS` (P-11) |
| `iface:created` / `iface:down` | writer / reader | `internal/component/iface/` (emitter), `internal/core/vrffollow/follower.go` (`Follower.Start`, `onLinkEvent`) | `vrffollow.Follower` already subscribes and notifies registered device callbacks | Preserve wire; `isis` registers one `vrffollow` callback per named `vrfISIS` to reopen circuits when its VRF device returns |

### Integration Points
- `internal/plugins/networkinstance` — receives `registry.AddConfigNeed` from `isis` and YANG augment onto `/network-instance:network/network-instance:instance` (zero edits to `networkinstance` itself).
- `internal/core/rib/locrib` & `internal/core/rib/routeinstall` — per-VRF table lookup (`locrib.DefaultTables().Table(table)`) and forked sink creation (`routeinstall.NewForTable`).
- `internal/component/config/redistribute` — per-table `ReregisterConsumer` / `UnregisterConsumer`, `InstanceRoutes: true` source declaration, and existing `Destination.ConfigRoot: "isis"`.
- `internal/core/vrffollow` — device-loss and device-recreation recovery per named instance.
- `internal/component/policy` — `policy.MustRegisterRouteChainPath` for wildcarded `network/instance/*/isis/filter/export/filters` and `policy.CompileExportChain` per VRF; `policy.RIBImport` stays top-level (`isis`) only.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Config flows through YANG -> `ConfigSection` -> `ConfigTx` -> `vrfISIS`; routes flow through SPF -> `locrib.TableSet.Table(table)` (or `routeinstall.NewForTable`) -> `sysrib` -> `fib-kernel`; redistribution flows through `redistevents` -> orchestrator -> per-table `Consumer` |
| No unintended coupling (components stay isolated) | Yes | `networkinstance`, `plugin/server`, `sysrib`, and `policy` never import `internal/plugins/isis`; all hooks register from `internal/plugins/isis/init()` |
| No duplicated functionality (extends existing, does not recreate) | Yes | Reuses `*engine`, `grouping isis-instance-config`, `policy:igp-export-filter` (factored in `ze-policy-conf.yang` and reused by `policy:igp-filter`), `vrffollow.Follower`, `locrib.TableSet`, `routeinstall.NewForTable`, and `ribrows.AnswerCounting`; deletes package-level `exportChain` global instead of layering a fallback |
| Zero-copy preserved where applicable (refs, not copies) | Yes | L2 PDU RX/TX path (`transport.RawFrame`, `dispatcher`, `packet.DecodePDU`) is unchanged inside each `*engine` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | YANG augment, `registry.AddConfigNeed`, `InterfaceUse.InInstance`, `CommandDecl.Instance: true`, `RegisterDeclaredCommandDeclarations`, `policy.MustRegisterRouteChainPath`, and `RouteSource.InstanceRoutes: true` all self-register from `internal/plugins/isis`; zero per-feature edits to core/shared packages |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Verified via `rg` across `internal/component/config/`, `internal/plugins/networkinstance/`, `internal/plugins/redistribute/`, and `internal/component/policy/`: instance blocks derive from YANG augments (`ze-isis-conf.yang`), auto-load derives from `registry.AddConfigNeed`, interface membership derives from `ni.RegisterInterfaceUse`, redistribute sources/destinations derive from `configredist.RegisterSource`/`RegisterDestination`, CLI instance capability derives from `CommandDecl.Instance`, and policy filter completion derives from `policy.MustRegisterRouteChainPath` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Raw `AF_PACKET` Layer-2 sockets bound to a member interface operate unchanged when the member interface is enslaved to a Linux VRF master device | Parent spec A-3; `internal/plugins/isis/transport/backend_linux.go` | Adjust socket bind or L2 receive/transmit path for VRF-enslaved links | `INTEROP_SCENARIO=ni-isis-frr ./le test integration interop` at `7bb69b7d93` (`1 passed, 0 failed`, 4m28s against FRR 10.7.1) and `./le test qemu ci test test/plugin/ni-isis.ci` at `42d213e8a5` (`1/1 PASS`, Linux 7.4.0-ze) | confirmed |
| A-2 | Connected IPv4/IPv6 prefixes advertised in TLV 135 / TLV 236 (`refreshConnectedPrefixes` -> `interfaceIPv4Prefixes` / `interfaceIPv6Prefixes`) read per-interface addresses directly from `iface.Addresses(ic.Name)` for the circuit's own interface, so they see only addresses of the VRF's member interfaces | Verified in `internal/plugins/isis/redist_wiring.go` (`refreshConnectedPrefixes`, `interfaceIPv4Prefixes`) and `circuits.go` (`interfaceIPv6Prefixes`) | Filter or scope connected prefix collection per VRF | `TestISISInstanceConnectedPrefixesScoped` (`internal/plugins/isis/instance_config_test.go`, PASS in `./le test unit pkg path ./internal/plugins/isis`) and `test/plugin/ni-isis.ci` | confirmed |
| A-3 | `isis filter export` scopes cleanly per VRF via `policy.MustRegisterRouteChainPath` + per-`Consumer` `exportChain`, while `filter import` is omitted from `/network/instance/isis` (matching `ze-static-conf.yang`) because `policy.RIBImport` compiles one global source chain per protocol | Verified in `internal/component/policy/route_chain_path.go`, `rib_compile.go`, and `internal/plugins/static/yang/ze-static-conf.yang` | Per-VRF Loc-RIB import policy would require extending `ribpolicy.Snapshot` (out of scope for 4g, same as 4a) | `TestISISInstanceExportChainIsolation` (`internal/plugins/isis/instance_runtime_test.go`, PASS) and `test/plugin/ni-isis.ci` (`red-export` vs `default-export` verdicts) | confirmed |
| A-4 | Adding the `network_instance` label to all 31 `ze_isis_*` metric series (and promoting `ze_isis_sockets_open` to `GaugeVec` and `ze_isis_lsp_change_events_refused_total` to `CounterVec`) passes both `TestISISMetricsRegistered` and `TestISISMetricsDocumented` once `docs/plugin-development/metrics.md` is updated in the same phase | Verified in `internal/plugins/isis/metrics_test.go` and `metrics_doc_test.go`; parent P-5 | Fix any metric registration mismatch or doc row | `TestISISMetricsRegistered`, `TestISISMetricsDocumented`, `TestISISInstanceMetricsLabel` (`internal/plugins/isis/instance_cli_metrics_doctor_test.go`, PASS), and `/metrics` assertions in `test/plugin/ni-isis.ci` | confirmed |
| A-5 | `cmd_show.go` proxies automatically forward `CommandInstance` through `d.ForwardToPlugin(ctx, cmd, nil, ctx.PeerSelector())` when `CommandDecl.Instance` is true, and calling `command.RegisterDeclaredCommandDeclarations(commandDecls())` in `register_shapes.go` advertises instance capability before plugin startup | Verified in `internal/plugins/static/cmd_show.go` and `internal/plugins/static/register_shapes.go` | Adjust `cmd_show.go` forwarding if needed | `TestISISInstanceCommandsAndShowRIB` (`internal/plugins/isis/instance_cli_metrics_doctor_test.go`, PASS) and all 9 CLI views + `show rib isis` in `test/plugin/ni-isis.ci` | confirmed |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Shared package-level `isisredistribute.exportChain` leaks export policy between VRFs | Export filter of `red` affects default-instance IS-IS in two-VRF tests | Delete package-level `exportChain` global and store it on each `*isisredistribute.Consumer` (`c.SetExportChain`), tested by `TestISISInstanceExportChainIsolation` |
| R-2 | Deleting and recreating VRF device `red` externally leaves IS-IS circuits stale or unable to reinstall routes into table 1001 | `ni-isis` AC-10 test fails to restore adjacencies/routes after VRF delete/recreate | Register each named `vrfISIS` with `vrffollow.Follower` to reopen circuits/reconcile on VRF device return, verified under `test/plugin/ni-isis.ci` |
| R-3 | Reload removing one VRF's `isis` block leaks its `*engine`, goroutines, redistribution consumer, replay subscription, or `vrffollow` registration | Leaked goroutines or stale consumer calls after reload removal | Add `configredist.UnregisterConsumer(table, c)` and tie consumer unregister, replay unsub, `vrffollow` withdraw, and `e.shutdown()` strictly to `vrfISIS.close()` inside `ConfigTx` reconcile and rollback |
| R-4 | A named-instance IS-IS engine emits `locator-origin:snapshot` or `bgpls` events and overwrites the default instance's SRv6 locator table | BGP-MUP sees SRv6 locators from `red` or loses default-instance locators | Wire `startLocatorOrigin` and `startBGPLS` for the default `vrfISIS` only (P-11) |
| R-5 | Removing a VRF's `isis` block leaves stale `ze_isis_*` gauge series (`ze_isis_adjacencies_up`, `ze_isis_lsps`, `ze_isis_sockets_open`, `ze_isis_routes_installed`) with old non-zero values for the removed `network_instance` | Metrics scrape reports non-zero gauges for a deleted VRF | Zero/reset the `vrfISIS` engine's gauges (shutdown closes circuits/sockets and withdraws routes, zeroing gauges before close) |
| R-6 | Two VRFs reusing the same System ID both suffer a refused bus event and collide on `report.warningKey` (`subject = "<sysID> <level>"` or `"<lspID>"`) | One VRF's report warning overwrites or clears the other VRF's warning in `show warnings` | Prefix `warnSessionEventRefused` and `noteLSPChangeRefused` report subjects with `<instance>: ` when in a named instance (preserving default-instance subjects verbatim) and emit instance-scoped fix commands |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IS-IS adjacencies or routes in the default instance could be disturbed, customer VRF routes could leak across routing tables, or Prometheus scrapes could see mismatched `ze_isis_*` label sets. |
| How is it reverted? | Single-commit revert of 4g; configs with `network { instance <name> { isis } }` are then refused at parse time while default-instance IS-IS stays unaffected. |
| Who else touches this path? | `spec-vrf-4f-ospf-in-an-instance.md` (independent sibling; can also reuse `configredist.UnregisterConsumer`), `spec-vrf-5-dynamic.md` (graceful VRF drain and table-ID change), `spec-vrf-6-redistribution.md` (cross-VRF leaking). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { isis { ... } } }` | → | `registry.AddConfigNeed` loads `isis`; `vrfISIS["red"]` opens circuits on `red`'s interfaces and installs routes in table 1001 | `test/plugin/ni-isis.ci` |
| `show network instance red isis neighbor` & `show network instance red rib isis` | → | `OnExecuteInstanceCommand` dispatches to `vrfISIS["red"]` | `test/plugin/ni-isis.ci` |
| `network { instance red { isis { interfaces { interface eth0 { } } } } }` (outside `red`) | → | `InterfaceUse.InInstance` refuses commit and `ze config validate` | `TestISISInstanceInterfaceOutsideRefused` |

## Acceptance Criteria

Maps parent criteria `AC-1`, `AC-10`, `AC-21`, `AC-24`, `AC-25`, `AC-30`, plus Option B2 single-process and metric/command/SRv6 isolation contracts:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `red` and `blue` each configure `isis` (L1/L2, IPv4 and IPv6) alongside the default instance, using overlapping prefixes and even the same System ID (AC-24) | One `isis` plugin process serves all three instances; each `vrfISIS` receives only its own config block, forms L1/L2 adjacencies on its own member interfaces, and installs IPv4 and IPv6 routes only in its own routing table (254, 1001, 1002), both in-process and forked (`routeinstall.NewForTable`). `show network instance <name> isis ...` and `clear network instance <name> isis ...` act strictly on `<name>`; bare `show rib isis` lists all instances with `table` naming each instance (`default` or `<name>`) and `show network instance <name> rib isis` lists `<name>` alone | Shared `isis` process serves all VRFs per Option B2 ruling (`ruling-vrf-single-process-protocols.md`); identical System IDs across distinct VRFs are permitted because links never overlap |
| AC-2 | (Parent AC-21, K-9) `red` redistributes `static` into `isis` (with an instance-specific `filter export`) and exports `isis` into another protocol; the default instance has the same IPv4 and IPv6 prefixes in `static` and `isis` with a different export filter | `red`'s IS-IS injects only table 1001's redistributed routes judged by `red`'s own `Consumer` export chain into its LSPs (TLV 135 / TLV 236 with X-bit) and emits/replays its IPv4 and IPv6 SPF routes with `Table: 1001`; default-instance IS-IS sees only table 254 and its own export chain. Reloading to remove `red`'s `isis` block unregisters `(1001, "isis")` via `configredist.UnregisterConsumer` | Cross-VRF route leaking belongs to Phase 6 (`spec-vrf-6-redistribution.md`) |
| AC-3 | (Interface membership & P-11) `red` configures an IS-IS circuit naming an interface outside `red`, OR top-level `isis` names the VRF master device `red`, OR `red` receives TLV 27 SRv6 locators in `red`'s LSDB, OR writes `filter import` or an unknown SRv6 container under `red`'s `isis` | Commit, reload, and `ze config validate` refuse the foreign interface (via `InterfaceUse.InInstance`) and the VRF master device on top-level `isis` (via `SendsPackets: true`) naming the full path, interface, and instance, and refuse unknown keys under `/network/instance/isis` at schema validation. Named-instance engines never start `locator-origin` or `bgpls` and never publish `locator-origin:snapshot` or overwrite default-instance SRv6 locators | Default-instance IS-IS keeps `locator-origin` and BGP-LS publication unchanged |
| AC-4 | (Parent AC-10, AC-30) (a) VRF device `red` is absent at startup; (b) VRF device `red` is deleted externally while IS-IS is running and later recreated with the same table and a new ifindex; (c) while `red` is missing, a commit adds `isis` to `red` | (a) Interfaces create `red` before IS-IS activates; IS-IS opens cleanly. (b) IS-IS stays running, `show doctor` reports the missing device, default-instance IS-IS keeps its adjacencies, and `red`'s IS-IS recovers automatically via `vrffollow` when `red` returns with no commit. (c) Commit recreates `red` in Zone 2 before IS-IS applies in Zone 3 (or refuses if another device type holds the name `red`) | Adjacencies over the deleted VRF device drop while the device is gone and re-form when it returns |
| AC-5 | (Parent AC-25, K-13) Router starts and commits with SSH in `mgmt`, BGP, OSPF, and IS-IS across default and named instances | Interfaces and SSH apply before routing; `isis` activates/applies at its configured `rib distance isis` (115) step after BGP (20) and OSPF (110), reconciling all VRF IS-IS instances within the single `isis` step without adding per-VRF stagger delays | None |
| AC-6 | (Parent P-5) IS-IS runs in default and `red` with Prometheus metrics enabled | All 31 `ze_isis_*` metric series (transport, adjacency, events, LSDB, flooding, DIS, SPF, auth, redistribution) carry `network_instance="default"` or `network_instance="red"`, `TestISISMetricsRegistered` passes, and `TestISISMetricsDocumented` passes against `docs/plugin-development/metrics.md` | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs dual-stack Level 1/2 IS-IS in customer VRF `red` alongside default-instance IS-IS and peers with FRR | YANG augment -> `AddConfigNeed` -> `vrfISIS["red"]` -> raw L2 sockets on member link -> SPF -> Loc-RIB 1001 -> sysrib -> fib-kernel table 1001 | `test/plugin/ni-isis.ci`, `test/interop/scenarios/ni-isis-frr` |
| 2 | Redistributes `red`'s static routes into `red`'s IS-IS with a per-VRF export filter and inspects `red` from CLI | `static` (table 1001) -> `redistribute` (table 1001) -> `vrfISIS["red"]` consumer + export chain -> TLV 135/236 -> `show network instance red isis database` / `show network instance red rib isis` | `test/plugin/ni-isis.ci` |
| 3 | Recovers `red` IS-IS automatically after external deletion and recreation of VRF device `red` | Kernel link down/create -> `vrffollow.Follower` -> `vrfISIS["red"]` circuit reopen -> adjacencies and table 1001 routes restored | `test/plugin/ni-isis.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestISISInstanceConfigNeedAndDelivery` | K-1, K-2, K-3: `network/instance/*/isis` loads `isis` via `AddConfigNeed`, delivers isolated per-VRF sections, and validates table bounds (1000..1999) | |
| `TestISISInstanceInterfaceOutsideRefused` | AC-3: `InterfaceUse.InInstance` refuses circuits naming an interface outside the instance and names the full path; `SendsPackets: true` refuses top-level `isis` naming a VRF master device | |
| `TestISISInstanceConnectedPrefixesScoped` | A-2: connected IPv4/IPv6 prefixes in TLV 135/236 come strictly from the VRF's own member circuits | |
| `TestISISInstanceSameSystemIDAllowed` | AC-1 (AC-24): default instance and `red` run concurrently with the same System ID and isolated LSDBs | |
| `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink` | AC-1, K-9: in-process uses `locrib.DefaultTables().Table(table)` and forked uses `routeinstall.NewForTable(ctx, p, table)` for both IPv4 and IPv6 | |
| `TestISISInstanceRedistributionIsolation` | AC-2 (AC-21, K-9): per-table `ReregisterConsumer`/`UnregisterConsumer` and IPv4/IPv6 `Source` (`Table: table`) + `InstanceRoutes: true` | |
| `TestISISInstanceExportChainIsolation` | AC-2, R-1: distinct `filter export` chains in `default` and `red` judge each VRF's redistributed routes independently with zero cross-VRF leakage | |
| `TestISISInstanceNoSRv6LocatorPublication` | AC-3 (P-11): named-instance IS-IS never starts `locator-origin` or `bgpls` and never publishes `locator-origin:snapshot` | |
| `TestISISInstanceCommandsAndShowRIB` | AC-1: `OnExecuteInstanceCommand` routes `show`/`clear` to the target `vrfISIS`; bare `show rib isis` lists all instances and `show network instance red rib isis` lists `red` alone | |
| `TestISISInstanceMetricsLabel` | AC-6 (P-5): all 31 `ze_isis_*` series carry `network_instance` label and `TestISISMetricsRegistered` + `TestISISMetricsDocumented` pass | |
| `TestISISInstanceRollbackAndRemoval` | R-3: `ConfigTx` rollback and removal of a VRF `isis` block cleanly shuts down `*engine`, unregisters consumer (`UnregisterConsumer`), unsubscribes replay, and withdraws `vrffollow` | |
| `TestISISInstanceVRFFollowReopensCircuits` | AC-4 (AC-10): `vrffollow` device-index change reopens named-instance circuits without disturbing default-instance IS-IS | |
| `TestISISInstanceDoctorConfigSanity` | Doctor check validates named-instance `isis` blocks and emits instance-scoped fixes | |
| `TestISISInstanceReportSubjectScoped` | R-6: `warnSessionEventRefused` and `noteLSPChangeRefused` scope report subjects and fix commands by instance for named instances while keeping default-instance subjects verbatim | |
| `TestISISInstanceAppliesAfterInterfaces` | AC-4, AC-5 (AC-25, AC-30, K-10): commit adding `isis` to `red` recreates lost VRF device in Zone 2 before IS-IS applies in Zone 3 | |
| `TestUnregisterConsumerMatchesInstanceOnly` | `internal/component/config/redistribute`: `UnregisterConsumer(table, c)` removes only the matching consumer instance and never drops a newer replacement | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `section.Table` (named instance) | 1000..1999 | 1999 | 999 (and 0 refused) | 2000 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-isis` | `test/plugin/ni-isis.ci` | AC-1, AC-10, AC-21, AC-24, AC-25, AC-30 for dual-stack Level 1/2 IS-IS in named instances (in-process and forked) | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ni-isis-frr` | `test/interop/scenarios/` | FRR | Level 1/2 IPv4 and IPv6 adjacencies, LSP exchange, and table 1001 installation inside a Linux VRF against FRR `router isis <tag> vrf red` (AC-24, A-1) | |

## Subsystems changed
- `internal/plugins/isis` - Multi-VRF `vrfISIS` container (`map[string]*vrfISIS`), `ConfigRoots` + `AddConfigNeed`, per-VRF `ConfigTx`, Loc-RIB/forked route install, `vrffollow` integration, `InterfaceUse.InInstance` + `SendsPackets: true`, `OnExecuteInstanceCommand` + in-core declarations, `show rib isis` multi-instance rows, default-only `locator-origin`/`bgpls` guard, instance-scoped report subjects in `events.go`, per-VRF export chain compilation, per-VRF doctor checks, and `network_instance` metric labels
- `internal/plugins/isis/redistribute` - `InstanceRoutes: true`, per-table IPv4/IPv6 `Source` (`Table: table`) and replay scoping, per-`Consumer` `exportChain` (replacing package global), `network_instance` metric labels
- `internal/plugins/isis/transport` - `network_instance` metric labels (including `ze_isis_sockets_open` as `GaugeVec`) and circuit reopen support for `vrffollow`
- `internal/plugins/isis/lsdb` - `network_instance` metric labels on all LSDB and flooding series
- `internal/plugins/isis/spf` - `network_instance` metric labels on all SPF and route-installer series
- `internal/plugins/isis/yang` - `ze-isis-conf.yang` `grouping isis-instance-config` and `/network-instance:network/network-instance:instance` augment (`uses policy:igp-export-filter;`)
- `internal/component/policy/yang` - Factor `grouping igp-export-chain` and `grouping igp-export-filter` in `ze-policy-conf.yang` (paralleling `rib-import-chain` / `rib-import-filter`) and reuse them in `grouping igp-filter` and `ze-isis-conf.yang` (reusable by `4f` OSPF)
- `internal/component/config/redistribute` - Symmetric `UnregisterConsumer(table uint32, c RedistConsumer) bool` for clean VRF removal on reload

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/policy/yang/ze-policy-conf.yang` (`grouping igp-export-chain`, `grouping igp-export-filter`) and `internal/plugins/isis/yang/ze-isis-conf.yang` (`grouping isis-instance-config` and `augment "/network-instance:network/network-instance:instance"` with `uses policy:igp-export-filter;`) |
| YANG validation constraints | Yes | Preserved via `grouping isis-instance-config` with relative `key-chains/name` `leafref` and `policy:igp-export-filter` |
| YANG custom validators | Yes | Existing `isis-net`, `isis-system-id`, `isis-hostname` validators apply inside the grouping; `policy.MustRegisterRouteChainPath` registers `network/instance/*/isis/filter/export/filters` |
| CLI commands/flags | Yes | Instance form `<verb> network instance <name> isis ...` and `show network instance <name> rib isis` via `CommandDecl.Instance: true`, `RegisterDeclaredCommandDeclarations`, and `OnExecuteInstanceCommand` |
| CLI grammar (keyword before value) | Yes | Follows 4a `<verb> network instance <name> <command>` grammar |
| Editor autocomplete | Yes | Automatic from YANG augment + existing `CompleteFn` + `policy.MustRegisterRouteChainPath` + `CommandDecl.Instance: true` |
| Functional test for new RPC/API | Yes | `test/plugin/ni-isis.ci` |
| Pipe completeness | Yes | Existing IS-IS pipe handlers run per target `vrfISIS` |
| Env var registration | No | No new `environment/` leaf |
| Doctor check for runtime dependencies | Yes | Extend `isis-config-sanity` in `internal/plugins/isis/doctor.go` to validate named-instance `isis` blocks and report instance-scoped fixes |
| Doctor code per problem class | Yes | Reuse existing IS-IS doctor codes (`doctor-isis-net-missing`, `doctor-isis-system-id-mismatch`, `doctor-isis-interface-level-mismatch`, `doctor-isis-key-chain-no-usable-key`, `doctor-isis-hello-send-failed`, `doctor-isis-raw-socket`) with instance context |
| Prometheus counters/metrics | Yes | Add `network_instance` label (`default` or VRF name) to all 31 `ze_isis_*` series (P-5; `ze_isis_sockets_open` -> `GaugeVec`, `ze_isis_lsp_change_events_refused_total` -> `CounterVec`) and update `docs/plugin-development/metrics.md` |
| BGP family surface (new SAFI / capability / attribute) | N-A | IS-IS spec, not a BGP SAFI |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md`, `features/is-is.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md`, `docs/guide/operations.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (if listing instance-enabled commands) |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` (IS-IS multi-VRF single-process behavior) |
| 6 | Has a user guide page? | Yes | `docs/guide/isis.md`, `docs/guide/network-instances.md`, `docs/guide/redistribution.md` |
| 7 | Wire format changed? | No | IS-IS Layer-2 PDU/TLV wire format is unchanged (`docs/architecture/wire/isis.md` unaffected) |
| 8 | Plugin SDK/protocol changed? | No | Uses existing 4a SDK `OnExecuteInstanceCommand`, `CommandDecl.Instance`, and `ConfigSection` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Existing RFC summaries (`rfc1195.md`, `rfc5305.md`, `rfc5308.md`) remain accurate |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and interop lab infrastructure (`docs/functional-tests.md` unaffected) |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/compare/igp.md`, `website/compare/nos.md`, `website/data/comparisons/nos.json` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/isis/isis-3-l2-transport.md`, `isis-4-component-config.md`, `isis-5-adjacency.md`, `isis-6-lsdb.md`, `isis-7-flooding.md`, `isis-8-dis-broadcast.md`, `isis-9-spf-rib.md`, `isis-10-auth.md`, `isis-11-redistribution.md`, `isis-12-ipv6.md`, `isis-13-cli-diag-interop.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/forked-route-install.md`, `docs/architecture/config/syntax.md`, `docs/architecture/cli/command-namespacing.md` |
| 13 | Route metadata keys added/changed? | No | No new route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` (`network_instance` label on all 31 `ze_isis_*` series, verified by `metrics_doc_test.go`) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | `docs/features/interfaces.md` (VRF capability note, if it states protocols are default-only) |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Checked with `./le spec citation anchors`: `docs/architecture/isis/isis-3..13`, `docs/architecture/core-design.md`, `docs/guide/redistribution.md`, `docs/guide/operations.md`, `docs/guide/plugins.md` are updated where affected; `docs/DESIGN.md`, `docs/architecture.md`, `docs/architecture/overview.md`, `docs/architecture/diagnostics/crash-capture.md`, `docs/architecture/iface/management.md`, `docs/architecture/plugin/plugin-relationships.md`, `docs/architecture/wire/isis.md`, `docs/architecture/wire/nlri-bgpls.md`, `docs/architecture/isis/isis-1-types.md`, `docs/architecture/cli/command-verbs.md`, `docs/architecture/cli/output-and-pipes.md`, `docs/architecture/cli/root-namespace-grammar.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/guide/cli.md`, `docs/guide/monitoring.md`, `docs/guide/production-diagnostics.md`, `docs/guide/route-policy.md`, `features/daemon-drain-before-stop.md`, `features/route-policy.md` are unaffected because their documented mechanisms (wire codec, crash guard, CLI grammar, drain semantics, route-policy syntax) do not change |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | Update `docs/guide/isis.md` and `docs/guide/network-instances.md` with named-instance IS-IS config and CLI examples |

### Public Pages (BLOCKING when an operator sees the change)
Derived from `./le doc pages list path internal/plugins/isis` (main-thread run required for wiki checkout; local sandbox cannot stat `../wiki/.git`) plus `rg -in "isis"` across `docs/guide/`, `docs/features/`, `features/`, `website/compare/`, `website/use-cases/`, and `website/data/comparisons/`:

| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/is-is.md` | `network-instance.md` states routing protocols work in the default instance only; `is-is.md` omits named-instance support and `network_instance` metric labels | Phase 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/isis.md`, `docs/guide/network-instances.md`, `docs/guide/configuration.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, `docs/guide/redistribution.md`, `docs/plugin-development/metrics.md`, `docs/features/interfaces.md` | `isis.md` says IS-IS runs in default instance only and lists unlabeled/pre-VRF metric labels; `network-instances.md` lists IS-IS and `import isis` as default-only; `metrics.md` omits `network_instance` on all 31 `ze_isis_*` rows (checked by `metrics_doc_test.go`); `configuration.md`, `operations.md`, `plugins.md`, `redistribution.md`, and `interfaces.md` need named-instance IS-IS updates | Phase 4 (`metrics.md`, `isis.md`, `network-instances.md`, `redistribution.md`) & Phase 5 (remaining guides) |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | `website/use-cases/igp-edge/index.md` | Derived by `./le doc pages list path internal/plugins/isis`; review and update if it states IS-IS is default-instance-only | Phase 5 |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/igp.md`, `website/compare/nos.md`, `website/data/comparisons/nos.json` | `nos.md` and `nos.json` state Ze has no routing protocol in a VRF ("connected and static routes, but no routing protocol"); `igp.md` needs review for IS-IS VRF coverage | Phase 5 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | Wiki pages following `docs/guide/isis.md`, `docs/guide/network-instances.md`, `docs/guide/configuration.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, `docs/plugin-development/metrics.md` (confirm exact filenames in main thread via `grep -il "isis\|network-instance" ../wiki/*.md` since subagent sandbox cannot read `../wiki/`) | Synced from `docs/` by `/ze-doc-update` with the next update report | wiki sync |

## Design presentation

### What changes

Operators can configure Level 1 and Level 2 IPv4/IPv6 IS-IS inside any named network instance using `network { instance <name> { isis { ... } } }`, alongside or independent of a top-level `isis` block. Under Thomas's Option B2 ruling, `isis` remains a single VRF-aware plugin process holding one `*vrfISIS` (wrapping one `*engine`) per configured network instance, with per-table Loc-RIB / forked `routeinstall.NewForTable` route installation, per-table redistribution consumers (each with its own `filter export` chain) and IPv4/IPv6 producers, automatic circuit recovery via `vrffollow` when a VRF device is deleted and recreated, instance-scoped `show`/`clear network instance <name> isis` and `show network instance <name> rib isis` commands, instance-scoped doctor checks, and the `network_instance` label on all 31 `ze_isis_*` Prometheus metrics. Default-instance SRv6 `locator-origin` snapshots and BGP-LS export remain strictly on the default instance (P-11).

Example operator configuration:

```text
network {
    instance red {
        table 1001;
        interface [ eth1 ];
        static { route 198.51.100.0/24 { blackhole { } } }
        isis {
            net [ 49.0001.0000.0000.0001.00 ];
            level l1-l2;
            interfaces {
                interface eth1 {
                    circuit-type point-to-point;
                    address-family ipv6-unicast { }
                }
            }
            filter {
                export { filters [ customer-export ]; final accept; }
            }
        }
        redistribute {
            destination isis { import static; }
        }
    }
}
```

Example operator commands:

```text
ze> show network instance red isis
ze> show network instance red isis neighbor
ze> show network instance red isis database
ze> show network instance red rib isis
ze> clear network instance red isis adjacency all
```

### Before and after

High-level integration flow:

```text
  config (`isis` + `network/instance/*/isis`)
       |
       v
  single `isis` plugin (`map[string]*vrfISIS`)
       |---> default (table 254): *engine + Loc-RIB 254 + redist(254) + locator-origin + bgpls
       |---> red (table 1001):    *engine + Loc-RIB 1001 + redist(1001) + vrffollow("red")
       |---> blue (table 1002):   *engine + Loc-RIB 1002 + redist(1002) + vrffollow("blue")
       v
  sysrib (per-table best selection) -> fib-kernel (tables 254, 1001, 1002)
```

1. **Configuring IS-IS in a named instance:**
   - Before: `network { instance red { isis { ... } } }` fails schema validation as an unknown key, and referencing a VRF member interface under top-level `isis` is refused.
   - After: `isis` inside `red` auto-loads the single `isis` plugin via `registry.AddConfigNeed`, opens circuits on `red`'s member interfaces, forms L1/L2 IPv4/IPv6 adjacencies, and installs computed routes into table 1001 (even if `red` uses the same System ID or overlapping prefixes as `default` or `blue`).
2. **Redistributing inside a named instance:**
   - Before: `network { instance red { redistribute { destination isis { import static; } } } }` is refused because `red` has no `isis` block, and `import isis` is refused because `isis` does not set `InstanceRoutes: true`.
   - After: `red`'s IS-IS consumer imports table 1001 static/connected routes filtered by `red`'s own `isis filter export` chain into `red`'s LSPs, and `red`'s IS-IS producer emits IPv4/IPv6 SPF routes tagged with `Table: 1001`, with zero leakage to table 254.
3. **Inspecting and clearing IS-IS per instance:**
   - Before: `show network instance red isis neighbor` and `clear network instance red isis adjacency all` are refused as unsupported for a network instance, and `show rib isis` always sets `table` to `default`.
   - After: `show network instance red isis ...` and `clear network instance red isis ...` act strictly on `red`; bare `show isis ...` stays scoped to `default`; bare `show rib isis` lists all instances with `table` naming each instance (`default`, `red`, `blue`), while `show network instance red rib isis` lists `red` alone.
4. **Metrics and VRF device recovery:**
   - Before: all 31 `ze_isis_*` series carry no `network_instance` label, so two VRFs would collide on Prometheus series.
   - After: every `ze_isis_*` series carries `network_instance="default"` or `network_instance="<vrf>"`, and deleting/recreating VRF device `red` externally is detected by `vrffollow` so `red`'s IS-IS circuits reopen automatically when `red` returns.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Forking one `isis` plugin process per VRF via `4e-1` (Option A) | Reversed by Thomas's Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`): `isis`'s `*engine` is already self-contained inside a single process, keeping `loggerPtr`, `metricsPtr`, `issueQueue`, `enginePanics`, and `routeInstallPtr` cleanly shared and removing the `4e-1` blocker |
| Keeping a package-level `exportChain` global in `isis/redistribute` | Two VRFs with distinct `isis filter export` chains would overwrite each other; moving `exportChain` onto `*Consumer` isolates every VRF cleanly and obeys `ai/rules/no-layering.md` |
| Enabling `filter import` under `network/instance/*/isis` in 4g | `policy.RIBImport` and `ribpolicy.Snapshot` currently hold one global source chain per protocol rather than per-table chains; omitting `filter import` from the instance augment matches 4a `ze-static-conf.yang` |
| Publishing SRv6 locators or BGP-LS from named-instance IS-IS | Ze holds SRv6 service SIDs and locators in the default instance only (parent P-11) |

### Documents departed from

All 18 departures below follow directly from Thomas's Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`), parent spec 4 (`P-5`, `P-11`, `K-1`..`K-20`), and Phase 4a's multi-instance `static` precedent; none departs from any `## Design decisions` row:

1. `docs/architecture/isis/isis-3-l2-transport.md`, section `Owned metrics`, statement "`ze_isis_frames_received_total{interface}`," — after this work, all four transport series carry `network_instance`, and `ze_isis_sockets_open` is a `GaugeVec{network_instance}`.
2. `docs/architecture/isis/isis-4-component-config.md`, section `Decision: registration, never a switch`, statement "name `isis`, the embedded YANG, `ConfigRoots ["isis"]`, dependencies on" — after this work, `ConfigRoots` holds `["isis", "network/instance/*/isis"]` paired with `registry.AddConfigNeed("network-instance", ...)` and one `vrfISIS` engine per configured instance.
3. `docs/architecture/isis/isis-4-component-config.md`, section `Decision: one transaction owns runtime config and the export chain`, statement "`sdk.ConfigTx` retains the parsed IS-IS config and its compiled export chain as" — after this work, `sdk.ConfigTx` retains `multiRuntimeConfig` (a per-instance map of parsed IS-IS config, table ID, and compiled export chain across default and named instances) and reconciles added, changed, and removed `vrfISIS` entries atomically with self-undo.
4. `docs/architecture/isis/isis-4-component-config.md`, section `Decision: SRv6 locator-originator snapshots cross the EventBus`, statement "its two-level SRv6 locator-to-originator map on the EventBus through" — after this work, `locator-origin:snapshot` publication and `locator-origin:snapshot-request` replay run on the `default` `vrfISIS` engine only; named-instance engines never start `locator-origin` or publish into the default-instance locator table (P-11).
5. `docs/architecture/isis/isis-5-adjacency.md`, section `Owned metrics`, statement "`ze_isis_adjacencies_up{level,interface}` and `ze_isis_adjacencies_total{level}`." — after this work, both series carry the `network_instance` label.
6. `docs/architecture/isis/isis-6-lsdb.md`, section `Decision: engine glue lives in its own root file`, statement "`ze_isis_lsp_change_events_refused_total` and logs only the first, because the" — after this work, `ze_isis_lsp_change_events_refused_total` is a `CounterVec{network_instance}` and all five LSDB series carry the `network_instance` label.
7. `docs/architecture/isis/isis-7-flooding.md`, section `Decision: metrics behind one atomic pointer`, statement "Owned series: `ze_isis_lsps_received_total{level}`," — after this work, all eight flooding/SNP series carry the `network_instance` label.
8. `docs/architecture/isis/isis-8-dis-broadcast.md`, section `Owned metrics`, statement "`ze_isis_dis_elections_total{level}` and `ze_isis_pseudonode_lsps{level}`." — after this work, both DIS series carry the `network_instance` label.
9. `docs/architecture/isis/isis-9-spf-rib.md`, section `Owned metrics`, statement "`ze_isis_routes_installed{level,afi}` on the installer." — after this work, all four SPF/installer series carry the `network_instance` label and each `vrfISIS` installs into its own Loc-RIB table or `routeinstall.NewForTable(ctx, p, table)`.
10. `docs/architecture/isis/isis-10-auth.md`, section `Owned metric`, statement "`ze_isis_auth_failures_total{level,interface}`." — after this work, the auth failure counter carries the `network_instance` label.
11. `docs/architecture/isis/isis-11-redistribution.md`, section `Decision: the export chain decides what enters the LSP`, statement "`isis filter export` chain first (`redistribute/export.go`, `exportVerdict`). A" — after this work, export chains live on each per-VRF `*Consumer` (`c.SetExportChain`) and the package-level `exportChain` global (`SetExportChain`) is deleted so default and named instances judge redistributed routes independently.
12. `docs/architecture/isis/isis-11-redistribution.md`, section `Owned metrics`, statement "`ze_isis_redist_injected_total{source,afi}`," — after this work, all four redistribution series carry the `network_instance` label, redistribution consumers/producers scope per routing table, and export chains live per consumer.
13. `docs/architecture/isis/isis-12-ipv6.md`, section `Consequences`, statement "`ze_isis_routes_installed{level,afi}` and the redistribution counters. Both" — after this work, `ze_isis_routes_installed` and the IPv6 redistribution counters carry the `network_instance` label.
14. `docs/architecture/isis/isis-13-cli-diag-interop.md`, section `Decision: IS-IS routes are the isis provider of \`show rib\``, statement "- `table` is `default`." — after this work, `table` is `default` for the default instance and `<name>` for a named instance (with `attributes.table-id` for named instances), bare `show rib isis` lists all instances, and `show network instance <name> rib isis` lists `<name>` alone.
15. `docs/architecture/rib/unified-locrib.md`, section `The decisions`, statement "main table. Two of them, `connected` and `static`, also install the routes of a" — after this work, `connected`, `static`, and `isis` install named-instance routes into each instance's Loc-RIB table.
16. `docs/architecture/config/syntax.md`, section `network (network instances)`, statement "the missing option, `CONFIG_NET_VRF`. Any other key inside an instance (`bgp`, `ospf`, `isis`," — after this work, `isis` is a supported key inside `network { instance <name> }` alongside `static` and `redistribute`.
17. `docs/architecture/forked-route-install.md`, section `A sink per installer, not a remote Loc-RIB`, statement "The connected plugin opens one sink for each instance that has a prefix, and static one for each instance that has a static route." — after this work, forked `isis` also opens one `routeinstall.NewForTable(ctx, client, table)` sink per named network instance.
18. `docs/architecture/cli/command-namespacing.md`, section `Why the shipped CLI isn't \`router\`-rooted, and what VRF changes`, statement "Because the routing protocols of Ze run in the default instance only, and so do its" — after this work, IS-IS runs inside named network instances (`network { instance <name> { isis } }`) in a single VRF-aware process (Option B2), and all 9 IS-IS commands (`show isis*`, `clear isis*`, `show rib isis`) declare `CommandDecl.Instance: true` to join the instance-enabled command set.

### Choices for Thomas

none — every design decision is already settled by Thomas's Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`), parent spec 4 (`K-1`..`K-20`, `P-5`, `P-11`), Phase 4a's proven `static` pattern (`internal/plugins/static/instance.go`), and the governing IS-IS RFCs (`RFC 1195`, `RFC 5305`, `RFC 5308`).

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- Register entry points (`ConfigRoots: ["isis", "network/instance/*/isis"]`, `WantsConfig`, `registry.AddConfigNeed("network-instance", ...)`, stubbed `OnExecuteInstanceCommand` + `CommandDecl.Instance: true` + `RegisterDeclaredCommandDeclarations`) and draft the failing functional wiring test `test/plugin/ni-isis.ci`.
   - Tests: `TestISISInstanceConfigNeedAndDelivery` (initial wiring check), `test/plugin/ni-isis.ci` (fails on stubbed multi-VRF execution)
   - Verify: the entry point exists and compiles cleanly; wiring tests fail because multi-VRF parsing and runtime are still stubbed.
2. **Phase 2: YANG grouping/augment, interface membership & validation** -- Factor `grouping igp-export-chain` and `grouping igp-export-filter` in `internal/component/policy/yang/ze-policy-conf.yang` (paralleling `rib-import-chain` / `rib-import-filter`, updating `grouping igp-filter` to `uses rib-import-chain; uses igp-export-chain;`, reusable by `spec-vrf-4f-ospf-in-an-instance.md`), factor `grouping isis-instance-config` in `internal/plugins/isis/yang/ze-isis-conf.yang`, augment `/network-instance:network/network-instance:instance` with `container isis` (`uses isis-instance-config; uses policy:igp-export-filter;`, omitting `filter import` and any SRv6 locator config per P-11), register `policy.MustRegisterRouteChainPath` for `network/instance/*/isis/filter/export/filters`, extend `register_interface_use.go` with `InterfaceUse.InInstance` and `SendsPackets: true`, and parse/validate multi-instance `ConfigSection` entries with full `network instance <name> isis ...` error/fix paths and `ni.ValidateTableID` checks.
   - Tests: `TestISISInstanceConfigNeedAndDelivery`, `TestISISInstanceInterfaceOutsideRefused`, `TestISISInstanceConnectedPrefixesScoped`
   - Verify: schema parses named-instance IS-IS blocks cleanly with zero duplicated YANG definitions, refuses foreign interfaces, VRF master devices on top-level `isis`, and out-of-range table IDs, and validates export chains offline.
3. **Phase 3: Multi-VRF engine container, Loc-RIB/forked route install, redistribution & `vrffollow`** -- Introduce `vrfISIS` (`map[string]*vrfISIS`) wrapping `*engine`, multi-instance `ConfigTx` verify/configure/apply/rollback with atomic self-undo, per-VRF `locrib.DefaultTables().Table(table)` / `routeinstall.NewForTable(ctx, p, table)` for IPv4 and IPv6 installers, default-only `startLocatorOrigin` / `startBGPLS` guard (P-11), instance-scoped report subjects and fix commands in `events.go` (`warnSessionEventRefused` / `noteLSPChangeRefused`, preserving default-instance subjects verbatim), concurrent multi-VRF `OnDrain`, `configredist.UnregisterConsumer(table, c)`, `RouteSource.InstanceRoutes: true`, per-table `isisredistribute.Source` (`Table: table`), per-`Consumer` `exportChain` (deleting the package-level global), and `vrffollow.Follower` registration per named `vrfISIS` (AC-10).
   - Tests: `TestUnregisterConsumerMatchesInstanceOnly`, `TestISISInstanceSameSystemIDAllowed`, `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestISISInstanceRedistributionIsolation`, `TestISISInstanceExportChainIsolation`, `TestISISInstanceNoSRv6LocatorPublication`, `TestISISInstanceRollbackAndRemoval`, `TestISISInstanceVRFFollowReopensCircuits`, `TestISISInstanceReportSubjectScoped`, `TestISISInstanceAppliesAfterInterfaces`
   - Verify: multi-VRF engines, Loc-RIB/forked sinks, redistribution, export chains, rollback/removal, report subjects, and `vrffollow` all pass with zero cross-VRF leakage.
4. **Phase 4: Instance CLI commands, `network_instance` metrics, doctor & architecture docs** -- Complete `OnExecuteInstanceCommand` dispatch across all 9 IS-IS commands (with multi-instance `show rib isis` rows carrying `table` and `attributes.table-id`), add `network_instance` label to all 31 `ze_isis_*` series across root, `transport`, `lsdb`, `spf`, and `redistribute` (`ze_isis_sockets_open` -> `GaugeVec`, `ze_isis_lsp_change_events_refused_total` -> `CounterVec`), extend `checkISISConfigSanity` in `doctor.go` for named instances, and update `docs/plugin-development/metrics.md` plus all 18 departed architecture doc sections (including `docs/architecture/cli/command-namespacing.md`) in the same diff.
   - Tests: `TestISISInstanceCommandsAndShowRIB`, `TestISISInstanceMetricsLabel`, `TestISISMetricsRegistered`, `TestISISMetricsDocumented`, `TestISISInstanceDoctorConfigSanity`, `TestCommandShapesDeclaredInCore`
   - Verify: all CLI views, metric parity tests, and doctor checks pass cleanly.
5. **Phase 5: Functional tests, FRR interop & public pages** -- Complete `test/plugin/ni-isis.ci` (in-process and forked), build and prove `test/interop/scenarios/ni-isis-frr` against FRR `router isis <tag> vrf red` (L1/L2 IPv4/IPv6 + table 1001 verification), and update all remaining public pages (`features/network-instance.md`, `features/is-is.md`, `docs/guide/isis.md`, `docs/guide/network-instances.md`, `docs/guide/configuration.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, `docs/guide/redistribution.md`, `docs/features/interfaces.md`, `website/use-cases/igp-edge/index.md`, `website/compare/igp.md`, `website/compare/nos.md`, `website/data/comparisons/nos.json`).
   - Tests: `test/plugin/ni-isis.ci`, `test/interop/scenarios/ni-isis-frr`
   - Verify: real-kernel functional tests and FRR VRF interop prove end-to-end dual-stack L1/L2 IS-IS in named network instances, and `./le doc check all` is clean.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 and parent AC-1/10/21/24/25/30 has an implementation and test |
| Feature completeness | Every user story works end-to-end both in-process and forked |
| Correctness | Overlapping prefixes and identical System IDs in `default` and `red` remain fully isolated; `exportChain` lives per `Consumer` with no package-level global |
| Naming | `network-instance` in YANG/JSON/CLI, `network_instance` in Prometheus metrics |
| Data flow | Named-instance engines never touch `locrib.Default()`, `routeinstall.New`, `locator-origin`, or `bgpls` |
| Operator errors and doctor codes | Refusals use `opererr` naming the full `network instance <name> isis ...` path and fix; `isis-config-sanity` validates every named instance |
| Rule: single-process Option B2 | One `isis` process serves all VRFs; `loggerPtr`, `metricsPtr`, `issueQueue`, `enginePanics`, and `routeInstallPtr` stay cleanly single-process |
| Rule: clean VRF teardown | Reload removing one VRF's `isis` block closes `*engine`, calls `configredist.UnregisterConsumer`, unsubscribes replay, and withdraws `vrffollow` |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| YANG groupings & augment in `internal/component/policy/yang/ze-policy-conf.yang` and `internal/plugins/isis/yang/ze-isis-conf.yang` | `./le yang duplicates check` and unit config-parse tests |
| Symmetric `UnregisterConsumer` in `internal/component/config/redistribute` | `./le test unit pkg path internal/component/config/redistribute` |
| Multi-VRF IS-IS unit test suite + `metrics_doc_test.go` | `./le test unit pkg path internal/plugins/isis` |
| Functional test `ni-isis.ci` | `./le test functional plugin` |
| FRR interop scenario `ni-isis-frr` | `./le test integration` targeting `ni-isis-frr` |
| Updated architecture docs, metrics inventory, and public pages | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Cross-VRF isolation | PDUs, LSPs, redistributed routes, export chains, and SRv6 locator snapshots never cross between instances |
| Secret scoping | `isis` key-chain secrets of one instance are delivered and resolved only inside that instance via relative `leafref` (K-1) |
| Input validation | Named instances validate table ID (`1000..1999`), interface membership (`InterfaceUse.InInstance`), and refuse foreign interfaces or out-of-range parameters before opening circuits |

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
- Under Option B2, `isis`'s `*engine` is already self-contained, so wrapping it in `map[string]*vrfISIS` keeps `loggerPtr`, `metricsPtr`, `eventBusPtr`, `issueQueue`, `enginePanics`, and `routeInstallPtr` single-process and eliminates any dependency on `4e-1`.
- Because `ze-isis-conf.yang` uses relative `leafref { path "../../key-chains/name"; }` and `ze-types.yang` uses `leafref { path "../../../../key-chains/name"; }`, factoring `grouping isis-instance-config` scopes key-chain references automatically per VRF.
- Source inspection of `internal/plugins/isis/redistribute/export.go` revealed a package-level `exportChain` atomic pointer; moving it onto `*Consumer` (and deleting the package global) prevents cross-VRF export filter collisions.
- Source inspection of `internal/component/config/redistribute/consumer.go` revealed no `UnregisterConsumer`; adding `UnregisterConsumer(table uint32, c RedistConsumer) bool` prevents stale consumer leaks when a reload removes `isis` from one VRF while `default` remains active.
- Source inspection of `internal/plugins/isis/metrics_test.go` confirmed 31 `ze_isis_*` series, two of which (`ze_isis_sockets_open`, `ze_isis_lsp_change_events_refused_total`) are currently unlabeled `Gauge`/`Counter` and promote to `GaugeVec`/`CounterVec` when gaining `network_instance`.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Single VRF-aware `isis` process with `map[string]*vrfISIS` | Per-VRF `isis` process copies (`4e-1`, Option A) | Owner ruling 2026-12-25 (`plan/records/ruling-vrf-single-process-protocols.md`); mirrors proven 4a `static` pattern and keeps `*engine` isolation clean |
| Move `exportChain` onto `*isisredistribute.Consumer` and remove package global | Keep package-level `exportChain` or add a map fallback | Prevents cross-VRF export filter leakage and obeys `ai/rules/no-layering.md` |
| Add `UnregisterConsumer(table, c)` to `config/redistribute` | Leave removed VRF consumers registered as no-ops | Cleanly stops orchestrator dispatch and replay to removed VRF engines on live reload |
| Keep `locator-origin` and BGP-LS export default-instance-only | Publish per-VRF SRv6 locators and BGP-LS | Ze holds SRv6 service SIDs and locators in the default instance only (parent P-11) |
| Omit `filter import` under `/network/instance/isis` while factoring `policy:igp-export-filter` for `filter export` | Duplicate `container export` inline in `ze-isis-conf.yang`, or extend `ribpolicy.Snapshot` to per-table import chains inside 4g | Factoring `igp-export-chain` / `igp-export-filter` in `ze-policy-conf.yang` obeys Thomas's 2026-12-21 YANG-reuse ruling and lets `4f` OSPF reuse the same grouping, while omitting `filter import` matches 4a `ze-static-conf.yang` |

## Known Limitations
- SRv6 locators, `locator-origin` snapshots, and BGP-LS export stay default-instance-only (P-11).
- Per-VRF Loc-RIB `filter import` chains wait for per-table `ribpolicy.Snapshot` support (matching 4a `static`).
- BFD for IS-IS does not exist yet in Ze and is not added by this spec.
- Graceful VRF drain on instance deletion and hitless `table` ID change belong to Phase 5 (`spec-vrf-5-dynamic.md`).
- Cross-VRF route leaking belongs to Phase 6 (`spec-vrf-6-redistribution.md`).
- VPP data-plane support for named instances waits for `spec-vrf-vpp-advanced.md`.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| ISO/IEC 10589 / RFC 1195 (§5.2, §4.4) | Level 1 and Level 2 adjacencies, LSDB, TLV 129/132 origination from member interfaces only, SPF, and IPv4 route installation operate per network instance on that instance's member interfaces and routing table | Narrow/transition/wide `metric-style`, per-level overrides, key-chain authentication, `drain-on-shutdown`, `filter export` | `TestISISInstanceConnectedPrefixesScoped`, `ni-isis`, `ni-isis-frr` | Existing IS-IS tests |
| RFC 5305 (§3, §4, §4.1) / RFC 5308 (§2, §3, §4, §5) | Wide metrics (TLV 22/135, up/down bit clear on first injection) and single-topology IPv6 (TLV 232/236, external X-bit on redistributed routes, no link-local prefixes) operate per network instance and install into the instance's Loc-RIB table | Per-interface `address-family ipv6-unicast` opt-in | `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestISISInstanceRedistributionIsolation`, `ni-isis-frr` | Existing RFC 5305 / RFC 5308 tests |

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
- [ ] AC-1..AC-6 all demonstrated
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
- [ ] **Commit B:** `remove plan/post-release/features/spec-vrf-4g-isis-in-an-instance.md` only, in the same `./le commit create` script

## Implementation Summary

### What Was Implemented
- **Phases 1 & 2 (`f51eb5f7fc`):** Factored `grouping igp-export-chain` and `grouping igp-export-filter` in `internal/component/policy/yang/ze-policy-conf.yang` (reused by `grouping igp-filter` and `ze-isis-conf.yang`), factored `grouping isis-instance-config` and added `augment "/network-instance:network/network-instance:instance"` in `internal/plugins/isis/yang/ze-isis-conf.yang` (omitting `filter import` and any SRv6 locator config per P-11), registered `ConfigRoots: ["isis", "network/instance/*/isis"]`, `WantsConfig`, `registry.AddConfigNeed("network-instance", ...)`, `policy.MustRegisterRouteChainPath` for wildcarded `network/instance/*/isis/filter/export/filters`, `CommandDecl.Instance: true` + `command.RegisterDeclaredCommandDeclarations(commandDecls())`, `InterfaceUse.InInstance` + `SendsPackets: true`, and multi-instance `ConfigSection` parsing/validation with `ni.ValidateTableID` and full `network instance <name> isis ...` refusal/fix paths.
- **Phase 3 (`365ce0ef78`):** Built `isisRuntime` and `vrfISIS` (`internal/plugins/isis/instance.go`) managing one `*engine` per configured network instance inside the single `isis` plugin process (Option B2), atomic multi-instance `ConfigTx` reconcile/rollback with self-undo and `sdk.ErrRunningConfigLost`, per-table Loc-RIB (`locrib.DefaultTables().Table(table)`) and forked sink (`routeinstall.NewForTable(ctx, client, table)`) shared across IPv4 and IPv6 installers (`spf_wiring.go`), default-only `startLocatorOrigin` and `startBGPLS` guards (P-11), instance-scoped report subjects and fix commands in `events.go` (R-6), concurrent multi-VRF `drainEngines` (`drain.go`), symmetric `configredist.UnregisterConsumer(table, c)` (`internal/component/config/redistribute/consumer.go`), `RouteSource.InstanceRoutes: true`, per-table `isisredistribute.NewSourceForTable(bus, table)`, per-`Consumer` `exportChain` (deleting the package-level global in `internal/plugins/isis/redistribute/export.go`), and lazy `vrffollow.Follower` device-loss/recreation recovery per named instance.
- **Phase 4 (`ba5787859c`):** Wired `OnExecuteInstanceCommand` across all 9 IS-IS commands, multi-instance `show rib isis` rows with `table` (`default` or `<name>`) and `attributes.table-id` (`show_rib_provider.go`), the `network_instance` label across all 31 `ze_isis_*` Prometheus metrics (promoting `ze_isis_sockets_open` to `GaugeVec` and `ze_isis_lsp_change_events_refused_total` to `CounterVec`, with gauge-cell deletion on VRF removal), named-instance validation in `checkISISConfigSanity` (`doctor.go`), and updates to `docs/plugin-development/metrics.md` plus all 18 departed architecture documentation sections.
- **Phase 5 (`15ad040814`, `a1b40a32ca`, `58283add9f`, `7bb69b7d93`, `b337da5f80`, `9fcd9cce1e`, `13398858b6`, `4fc713603f`, `266188d702`, `42d213e8a5`):** Added and proved the real-FRR VRF interop scenario `test/interop/scenarios/ni-isis-frr/` + `internal/le/interoplab/bgp/*ni_isis_frr*.go`, added and proved the QEMU kernel functional test `test/plugin/ni-isis.ci` (covering in-process and forked modes, overlapping System IDs, per-VRF export filters, all 9 CLI views, Prometheus metrics, and `vrffollow` device-deletion recovery), updated `test/parse/ni-config-refusals.ci`, and updated all public docs, feature declarations, and comparison pages.

### Bugs Found/Fixed
- **Link-down then link-up left reopened raw socket without adjacency binding (`f0f06ca6d6`):** During `test/plugin/ni-isis.ci` AC-4 (`ip link del dev red` then recreate), `Transport` reopened raw sockets on link-up or periodic rescan without notifying the engine, leaving reopened sockets silent and unreachable in `handleIIH`. Fixed by adding `Transport.OnCircuitUp` (symmetric with `OnCircuitDown`) and `engine.onCircuitUp` with raw-circuit identity idempotency, covered by `internal/plugins/isis/transport/open_ownership_test.go`, `transport_test.go`, `circuits_test.go`, and `test/plugin/ni-isis.ci`.
- **Interop checker decoding & main-table check (`58283add9f`, `7bb69b7d93`):** Updated `check_ni_isis_frr.go` to decode Ze IS-IS neighbor/database array envelopes directly and check empty `main` table via `Lab.Exec`, covered by `internal/le/interoplab/bgp/check_ni_isis_frr_test.go` and passing `ni-isis-frr` interop.
- **Closure documentation review fixes (Commit A):** Renewed stale `Doc review` dates in `features/is-is.md` and `features/network-instance.md` to `2026-12-25`, and added the matching named-network-instance IS-IS paragraph with source anchors to `website/compare/igp.md`.

### Documentation Updates
- **Architecture docs (`ba5787859c`, `15ad040814`, `f0f06ca6d6`):** Updated all 18 departed sections across `docs/architecture/isis/isis-3-l2-transport.md` through `isis-13-cli-diag-interop.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/config/syntax.md`, `docs/architecture/forked-route-install.md`, and `docs/architecture/cli/command-namespacing.md`, with source anchors naming `internal/plugins/isis/instance.go`, `show_rib_provider.go`, `config_tx.go`, `circuits.go`, `transport/transport.go`, `redistribute/export.go`, and `yang/ze-isis-conf.yang`.
- **`./le doc check all` result:** Passed for every IS-IS, network-instance, YANG/handler, command usage/help, source-anchor, hierarchy, coverage, and digest check (0 issues in `4g` files; only 2 unrelated sibling-session items reported on `show log levels` catalog drift and 2 unrelated `CAPTURE UNRESOLVED` journal rows).
- **Public pages:**
  - `features/is-is.md` and `features/network-instance.md`: updated in `15ad040814`, `b337da5f80`, and Commit A (renewed `Doc review` dates).
  - `docs/guide/isis.md`, `docs/guide/network-instances.md`, `docs/guide/redistribution.md`, `docs/plugin-development/metrics.md`: updated in `ba5787859c` and `15ad040814`.
  - `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, `website/use-cases/igp-edge/index.md`, `website/compare/nos.md`, `website/data/comparisons/nos.json`: updated in `15ad040814`.
  - `docs/features/interfaces.md`: verified updated in the VRF capability table with `internal/plugins/isis/instance.go` source anchors.
  - `website/compare/igp.md`: updated in Commit A with named-instance IS-IS coverage and source anchors.
  - `website/compare/bgp.md` (named under `checked` in fragment): verified accurate against `4g` changes (redistribution, policy statements, and drain statements still hold).
- **Wiki pages left behind until next wiki sync:** Wiki checkout `../wiki/.git` is outside the agent sandbox; based on `docs/` updates, wiki pages mirroring `docs/guide/isis.md`, `docs/guide/network-instances.md`, `docs/guide/redistribution.md`, `docs/guide/configuration.md`, `docs/guide/command-reference.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, and `docs/plugin-development/metrics.md` owe sync on the next `/ze-doc-update` (main thread runs `./le doc pages list spec vrf-4g-isis-in-an-instance` to confirm exact wiki filenames).

### Deviations from Plan
- **Transport `OnCircuitUp` addition (`f0f06ca6d6`):** Added `Transport.OnCircuitUp` and `engine.onCircuitUp` when real Linux VRF deletion/recreation testing revealed that link-down followed by link-up reopened raw sockets without re-binding adjacency circuits or Hello workers.
- **`Spec-work:` trailer attribution:** Commits `365ce0ef78` through `42d213e8a5` landed while sibling `spec-vrf-4f-ospf-in-an-instance` was claimed, so Commit A carries the clean departed architecture docs alongside the closure edits so `departureRefusal` and `newsClosurePagesProblem` verify the complete change set cleanly.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `Transport` reopened raw sockets on link-up / periodic rescan without notifying `engine`, so VRF delete+recreate left reopened sockets silent | `engine` needs `Transport.OnCircuitUp` symmetric with `OnCircuitDown` to re-attach adjacency circuits and Hello workers idempotently | Real Linux QEMU run of `test/plugin/ni-isis.ci` AC-4 (`ip link del dev red` + recreate) | Fixed in `f0f06ca6d6` with unit tests (`open_ownership_test.go`, `transport_test.go`, `circuits_test.go`) and architecture docs (`isis-3`, `isis-4`) |
| approach | `features/is-is.md` and `features/network-instance.md` kept pre-4g `Doc review` dates and `website/compare/igp.md` omitted IS-IS VRF coverage | Editing `Docs` pages owes renewed `Doc review` rows and `website/compare/igp.md` owes symmetrical IS-IS VRF coverage beside OSPF | `/ze-close` Step 4 public-page audit | Fixed in Commit A |
| approach | Commits `365ce0ef78`..`42d213e8a5` landed with `Spec-work: vrf-4f-ospf-in-an-instance` because `4f` was claimed during parallel VRF work | Closure gates (`SpecWorkPopulation`, `departureRefusal`) attribute commits by `Spec-work: <stem>` | `/ze-close` git log inspection | Recorded full 69-file review artifact and carried the clean departed architecture docs in Commit A; claimed `vrf-4g-isis-in-an-instance` before closure |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Single VRF-aware `isis` process holding `map[string]*vrfISIS` (Option B2) | Done | `internal/plugins/isis/instance.go` (`isisRuntime`, `vrfISIS`) | Single process verified in `test/plugin/ni-isis.ci` seq=15 |
| YANG grouping `isis-instance-config` + `/network/instance` augment + `policy:igp-export-filter` | Done | `internal/plugins/isis/yang/ze-isis-conf.yang`, `internal/component/policy/yang/ze-policy-conf.yang` | Zero duplicated YANG; omits `filter import` and SRv6 locators |
| Per-table Loc-RIB and forked `routeinstall.NewForTable` (IPv4 + IPv6) | Done | `internal/plugins/isis/spf_wiring.go` (`initSPFWithLocRIB`), `server.go` (`newEngineForInstance`) | Proven in unit test and `test/plugin/ni-isis.ci` forked mode |
| Per-table redistribution (`InstanceRoutes: true`, `NewSourceForTable`, per-`Consumer` `exportChain`, `UnregisterConsumer`) | Done | `internal/plugins/isis/redistribute/source.go`, `consumer.go`, `export.go`, `internal/component/config/redistribute/consumer.go` | Package-level `exportChain` global deleted |
| `InterfaceUse.InInstance` + `SendsPackets: true` | Done | `internal/plugins/isis/register_interface_use.go` | Refuses foreign interfaces and VRF master devices on top-level `isis` |
| `vrffollow` device-recreation recovery + `OnCircuitUp` | Done | `internal/plugins/isis/instance.go` (`onVRFDevice`, `registerFollow`), `circuits.go` (`onCircuitUp`), `transport/transport.go` (`OnCircuitUp`) | Proven live in `test/plugin/ni-isis.ci` seq=50..60 |
| All 9 instance-scoped CLI commands + multi-instance `show rib isis` | Done | `internal/plugins/isis/register.go` (`commandDecls`), `register_shapes.go`, `instance.go` (`executeCommand`), `show_rib_provider.go` | Refuses unconfigured instances instead of falling back to default |
| All 31 `ze_isis_*` Prometheus metrics carry `network_instance` | Done | `internal/plugins/isis/metrics_test.go`, `metrics_doc_test.go`, `transport/metrics.go`, `lsdb/`, `spf/`, `redistribute/`, `docs/plugin-development/metrics.md` | `ze_isis_sockets_open` -> `GaugeVec`, `ze_isis_lsp_change_events_refused_total` -> `CounterVec` |
| Default-only `locator-origin` and `bgpls` (P-11) | Done | `internal/plugins/isis/instance.go` (`startWiring`), `locator_origin.go`, `bgpls_export.go`, `spf_wiring.go` | Named instances never start or emit locator-origin or BGP-LS |
| Named-instance doctor config sanity checks | Done | `internal/plugins/isis/doctor.go` (`checkISISConfigSanity`, `checkISISBlockSanity`) | Emits instance-scoped `set`/`delete` fix commands |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestISISInstanceSameSystemIDAllowed`, `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestISISInstanceCommandsAndShowRIB`, `test/plugin/ni-isis.ci`, `ni-isis-frr` | In-process + forked, overlapping System IDs, all 9 CLI views + `show rib isis` |
| AC-2 | Done | `TestISISInstanceRedistributionIsolation`, `TestISISInstanceExportChainIsolation`, `TestUnregisterConsumerMatchesInstanceOnly`, `test/plugin/ni-isis.ci` | Per-table consumer/source, isolated export chains, clean unregister on removal |
| AC-3 | Done | `TestISISInstanceInterfaceOutsideRefused`, `TestISISInstanceNoSRv6LocatorPublication`, `test/plugin/ni-isis.ci` (`foreign.conf`), `test/parse/ni-config-refusals.ci` | Foreign interfaces, VRF master device, unknown keys, and P-11 SRv6 isolation verified |
| AC-4 | Done | `TestISISInstanceVRFFollowReopensCircuits`, `TestISISInstanceAppliesAfterInterfaces`, `test/plugin/ni-isis.ci` seq=50..60 | Startup ordering, `ip link del dev red` + `show doctor` + `vrffollow` auto-recovery without commit |
| AC-5 | Done | `TestISISInstanceAppliesAfterInterfaces` (`internal/plugins/isis/instance_runtime_test.go`), `register.go` (`StartAfter: ["interface"]`, `RoutingDistance: {Key: "isis"}`) | Single `isis` apply step at configured `rib distance isis` (115) across all VRFs |
| AC-6 | Done | `TestISISInstanceMetricsLabel`, `TestISISMetricsRegistered`, `TestISISMetricsDocumented`, `test/plugin/ni-isis.ci` seq=40..43 | All 31 `ze_isis_*` series carry `network_instance` and match `docs/plugin-development/metrics.md` |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestISISInstanceConfigNeedAndDelivery` | Done | `internal/plugins/isis/instance_wiring_test.go` (`TestISISInstanceConfigNeedAndDelivery`) | Exact name; passes |
| `TestISISInstanceInterfaceOutsideRefused` | Done | `internal/plugins/isis/register_interface_use_test.go` (`TestISISInstanceInterfaceOutsideRefused`) | Exact name; passes |
| `TestISISInstanceConnectedPrefixesScoped` | Done | `internal/plugins/isis/instance_config_test.go` (`TestISISInstanceConnectedPrefixesScoped`) | Exact name; passes |
| `TestISISInstanceSameSystemIDAllowed` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceSameSystemIDAllowed`) | Exact name; passes |
| `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceSPFUsesOwnLocRIBAndForkedSink`) | Exact name; passes |
| `TestISISInstanceRedistributionIsolation` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceRedistributionIsolation`) | Exact name; passes |
| `TestISISInstanceExportChainIsolation` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceExportChainIsolation`) | Exact name; passes |
| `TestISISInstanceNoSRv6LocatorPublication` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceNoSRv6LocatorPublication`) | Exact name; passes |
| `TestISISInstanceCommandsAndShowRIB` | Done | `internal/plugins/isis/instance_cli_metrics_doctor_test.go` (`TestISISInstanceCommandsAndShowRIB`) | Exact name; passes |
| `TestISISInstanceMetricsLabel` | Done | `internal/plugins/isis/instance_cli_metrics_doctor_test.go` (`TestISISInstanceMetricsLabel`) | Exact name; passes |
| `TestISISInstanceRollbackAndRemoval` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceRollbackAndRemoval`) | Exact name; passes |
| `TestISISInstanceVRFFollowReopensCircuits` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceVRFFollowReopensCircuits`) | Exact name; passes |
| `TestISISInstanceDoctorConfigSanity` | Done | `internal/plugins/isis/instance_cli_metrics_doctor_test.go` (`TestISISInstanceDoctorConfigSanity`) | Exact name; passes |
| `TestISISInstanceReportSubjectScoped` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceReportSubjectScoped`) | Exact name; passes |
| `TestISISInstanceAppliesAfterInterfaces` | Done | `internal/plugins/isis/instance_runtime_test.go` (`TestISISInstanceAppliesAfterInterfaces`) | Exact name; passes |
| `TestUnregisterConsumerMatchesInstanceOnly` | Done | `internal/component/config/redistribute/consumer_test.go` (`TestUnregisterConsumerMatchesInstanceOnly`) | Exact name; passes |
| `ni-isis` (functional `.ci`) | Done | `test/plugin/ni-isis.ci` | PASS on Linux 7.4.0-ze QEMU at `42d213e8a5` (`29.6s 1/1 PASS 1119 ni-isis`) |
| `ni-isis-frr` (FRR interop) | Done | `test/interop/scenarios/ni-isis-frr/`, `internal/le/interoplab/bgp/check_ni_isis_frr.go` | PASS against FRR 10.7.1 at `7bb69b7d93` (`1 passed, 0 failed`, 4m28s) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| `internal/plugins/isis/` (multi-VRF runtime, config, doctor, metrics, CLI, tests) | Done | All files within declared `Subsystems changed` |
| `internal/plugins/isis/redistribute/`, `transport/`, `lsdb/`, `spf/`, `yang/` | Done | All files within declared `Subsystems changed` |
| `internal/component/policy/yang/ze-policy-conf.yang` | Done | Factored `igp-export-chain` and `igp-export-filter` |
| `internal/component/config/redistribute/consumer.go` & `consumer_test.go` | Done | Symmetric `UnregisterConsumer` |
| `test/plugin/ni-isis.ci`, `test/parse/ni-config-refusals.ci`, `test/interop/scenarios/ni-isis-frr/`, `internal/le/interoplab/bgp/*ni_isis_frr*` | Done | Functional, parse refusal, and FRR interop suites |
| Architecture docs (`docs/architecture/isis/isis-3..13`, `unified-locrib.md`, `syntax.md`, `forked-route-install.md`, `command-namespacing.md`) & public pages (`features/`, `docs/guide/`, `docs/plugin-development/metrics.md`, `website/`) | Done | All 18 departures and all public pages accounted for |

### Audit Summary
- **Total items:** 34 (10 task requirements, 6 ACs, 18 tests)
- **Done:** 34
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 1 (`OnCircuitUp` addition recorded in Deviations)

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Run Level 1/2 IPv4 and IPv6 IS-IS inside named network instances in a single VRF-aware `isis` plugin process (Option B2), isolating engines, LSDBs, and routing tables in-process and forked | Functional test + Interop test + Unit tests | `./le test qemu ci test test/plugin/ni-isis.ci` at `42d213e8a5` (`29.6s 1/1 PASS 1119 ni-isis (100.0%)`, `ALL PHASES PASSED`: `show system subsystem list` proves single `isis` process; table 1001 vs `main` vs 1002 isolation; overlapping System ID `0000.0000.0001` on `red` and `blue`; forked `process separate` `rib` + `isis` installing `203.0.113.1` and `2001:db8:113::1` into kernel table 1001 `proto 250`); `TestISISInstanceSameSystemIDAllowed`, `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink` |
| Prove real L1/L2 dual-stack IS-IS interoperability over Linux VRF-enslaved raw `AF_PACKET` sockets against FRR (confirming A-1) | Interop test | `INTEROP_SCENARIO=ni-isis-frr ./le test integration interop` at `7bb69b7d93`: `interop: [1/1] ni-isis-frr: pass (4m28s)`, `1 passed, 0 failed` against FRR 10.7.1 (`router isis RED vrf red`), verifying L1/L2 adjacency, L1/L2 LSP exchange, FRR VRF route install, Ze `show network instance red rib isis` (`table: red`, `table-id: 1001`), Ze kernel table 1001 `proto 250` routes, and zero leakage into `main` |
| Isolate per-VRF redistribution (`destination isis`, `import isis`), per-VRF `filter export` chains, and clean consumer unregistration on VRF removal | Functional test + Unit tests | `test/plugin/ni-isis.ci` seq=20..33 (`red-export` denies `198.51.101.0/24` into `default` while accepting `198.51.100.0/24`, and `default-export` advertises `198.51.101.0/24` into `red`); `TestISISInstanceRedistributionIsolation`, `TestISISInstanceExportChainIsolation`, `TestISISInstanceRollbackAndRemoval`, `TestUnregisterConsumerMatchesInstanceOnly` |
| Enforce per-VRF interface membership, default-only SRv6 `locator-origin`/BGP-LS (P-11), and instance-scoped doctor checks | Functional test + Unit tests | `test/plugin/ni-isis.ci` (`foreign.conf` refused with `config-network-instance` and `network instance red isis interfaces interface eth1`), `test/parse/ni-config-refusals.ci`, `TestISISInstanceInterfaceOutsideRefused`, `TestISISInstanceNoSRv6LocatorPublication`, `TestISISInstanceDoctorConfigSanity` |
| Recover named-instance IS-IS circuits automatically when a Linux VRF device is deleted and recreated externally without a commit (AC-10) | Functional test + Unit tests | `test/plugin/ni-isis.ci` seq=50..60 (`ip link del dev red` -> `show doctor` reports `doctor-instance-device` + `ze_isis_sockets_open{network_instance="red"} 0` + unrelated `blue` stays `1` -> `ip link add red type vrf table 1001` + enslave `eth0` -> adjacency `up` and `203.0.113.0/24` restored in kernel table 1001 with no commit); `TestISISInstanceVRFFollowReopensCircuits`, `internal/plugins/isis/transport/open_ownership_test.go`, `circuits_test.go` |
| Expose instance-scoped CLI commands and `network_instance`-labeled Prometheus metrics across all 31 `ze_isis_*` series (P-5) | Functional test + Unit tests | `test/plugin/ni-isis.ci` seq=24..43 (all 9 CLI views + `show rib isis` + `/metrics` checks for `network_instance="red"`, `"default"`, `"blue"`); `TestISISInstanceCommandsAndShowRIB`, `TestISISInstanceMetricsLabel`, `TestISISMetricsRegistered`, `TestISISMetricsDocumented` |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| Per-VRF Loc-RIB `filter import` chains | Out of scope for 4g (matches 4a `static`; `ribpolicy.Snapshot` currently holds one global source chain per protocol) | `plan/post-release/features/spec-vrf-4-protocols-and-services.md` |
| Graceful VRF drain on instance deletion and hitless `table` ID change | Planned for Phase 5 dynamic VRF lifecycle | `plan/post-release/features/spec-vrf-5-dynamic.md` |
| Cross-VRF route leaking | Planned for Phase 6 cross-VRF redistribution | `plan/post-release/features/spec-vrf-6-redistribution.md` |
| VPP data-plane support for named instances | Post-release VPP VRF work | `plan/post-release/features/spec-vrf-vpp-advanced.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-4g-isis-in-an-instance-f17d96d4-2294-4771-89a6-1ab7dfb881e9.md` |
| `./le spec review check` | clean (`review_gate: OK (69 code files, clean, hashes match ...)`) |
| Rounds | 1 (0 BLOCKER, 0 code ISSUE; 3 doc ISSUEs fixed in Commit A, 0 Go edits) |
| Reviewer lenses used | wiring+logic+spec-completeness, security+edge-cases+allocation+go-style-7-questions, design-documents+docs+public-pages |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | `features/is-is.md` kept stale `Doc review` date `2026-11-28` after `docs/guide/isis.md` was updated | `features/is-is.md` (`Doc review`) | Renewed `Doc review` to `2026-12-25` in Commit A |
| doc-2 | ISSUE | `features/network-instance.md` kept stale `Doc review` date `2026-12-24` after `docs/guide/network-instances.md` and `command-namespacing.md` were updated | `features/network-instance.md` (`Doc review`) | Renewed `Doc review` to `2026-12-25` in Commit A |
| doc-3 | ISSUE | `website/compare/igp.md` documented VRF support under OSPF but omitted matching named-network-instance IS-IS coverage under `## IS-IS` | `website/compare/igp.md` (`## IS-IS`) | Added named-network-instance IS-IS paragraph with source anchors in Commit A |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `internal/plugins/isis/instance.go` | Yes | 755 lines, committed in `365ce0ef78` / `ba5787859c` |
| `internal/plugins/isis/instance_wiring_test.go`, `instance_config_test.go`, `instance_runtime_test.go`, `instance_cli_metrics_doctor_test.go` | Yes | Verified via `rg` and unit runs (`./le test unit pkg path ./internal/plugins/isis` PASS) |
| `internal/plugins/isis/transport/open_ownership_test.go` | Yes | Committed in `f0f06ca6d6`, passes in `./le test unit pkg path ./internal/plugins/isis/transport` (7.6s) |
| `test/plugin/ni-isis.ci` | Yes | 552 lines, PASS on Linux 7.4.0-ze QEMU at `42d213e8a5` |
| `test/interop/scenarios/ni-isis-frr/ze.conf`, `frr.conf` & `internal/le/interoplab/bgp/check_ni_isis_frr.go` | Yes | PASS on `INTEROP_SCENARIO=ni-isis-frr ./le test integration interop` at `7bb69b7d93` |
| `website/changes/fragments/vrf-4g-isis-in-an-instance.md` | Yes | Written in Commit A with all 6 required headings and front matter |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Single `isis` process serves default + named instances with overlapping System IDs, per-table Loc-RIB/forked install, and instance-scoped CLI | `TestISISInstanceSameSystemIDAllowed`, `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestISISInstanceCommandsAndShowRIB` PASS; `ni-isis.ci` PASS (in-process + forked); `ni-isis-frr` PASS |
| AC-2 | Per-table redistribution (`InstanceRoutes: true`, `NewSourceForTable`, per-`Consumer` `exportChain`, `UnregisterConsumer`) with zero cross-VRF leak | `TestISISInstanceRedistributionIsolation`, `TestISISInstanceExportChainIsolation`, `TestISISInstanceRollbackAndRemoval`, `TestUnregisterConsumerMatchesInstanceOnly` PASS; `ni-isis.ci` seq=20..33 PASS |
| AC-3 | Foreign interfaces, VRF master devices on top-level `isis`, unknown instance keys refused; named instances never emit `locator-origin` or `bgpls` | `TestISISInstanceInterfaceOutsideRefused`, `TestISISInstanceNoSRv6LocatorPublication` PASS; `ni-isis.ci` `foreign.conf` (`config-network-instance`) PASS |
| AC-4 | Startup ordering + external VRF delete/recreate automatic recovery via `vrffollow` + `OnCircuitUp` without commit | `TestISISInstanceVRFFollowReopensCircuits`, `TestISISInstanceAppliesAfterInterfaces` PASS; `ni-isis.ci` seq=50..60 PASS |
| AC-5 | Single `isis` apply step at configured `rib distance isis` (115) after interfaces/SSH | `register.go` (`StartAfter: ["interface"]`, `RoutingDistance: {Key: "isis"}`) + `TestISISInstanceAppliesAfterInterfaces` PASS |
| AC-6 | All 31 `ze_isis_*` Prometheus series carry `network_instance` and match `docs/plugin-development/metrics.md` | `rg -n "ze_isis_" docs/plugin-development/metrics.md` confirms all 31 rows; `TestISISMetricsRegistered`, `TestISISMetricsDocumented`, `TestISISInstanceMetricsLabel` PASS; `ni-isis.ci` seq=40..43 PASS |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `network { instance red { isis { ... } } }` -> `registry.AddConfigNeed` -> `vrfISIS["red"]` -> kernel table 1001 | `test/plugin/ni-isis.ci` | Yes (in-process seq=14..23 and forked seq=70..80, PASS on Linux 7.4.0-ze) |
| `show`/`clear network instance red isis ...` & `show network instance red rib isis` -> `OnExecuteInstanceCommand` -> `vrfISIS["red"]` | `test/plugin/ni-isis.ci` | Yes (seq=24..36, PASS on Linux 7.4.0-ze) |
| `network { instance red { isis { interfaces { interface eth1 { } } } } }` (outside `red`) -> `InterfaceUse.InInstance` refusal | `test/plugin/ni-isis.ci` (`foreign.conf`) & `test/parse/ni-config-refusals.ci` | Yes (`config-network-instance` verified + `TestISISInstanceInterfaceOutsideRefused` PASS) |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `INTEROP_SCENARIO=ni-isis-frr ./le test integration interop` PASS at `7bb69b7d93` (4m28s against FRR 10.7.1) and `test/plugin/ni-isis.ci` PASS at `42d213e8a5` on Linux 7.4.0-ze |
| A-2 | confirmed | `TestISISInstanceConnectedPrefixesScoped` PASS in `./le test unit pkg path ./internal/plugins/isis` and `ni-isis.ci` |
| A-3 | confirmed | `TestISISInstanceExportChainIsolation` PASS and `ni-isis.ci` seq=20..33 (`red-export` vs `default-export`) |
| A-4 | confirmed | `TestISISMetricsRegistered`, `TestISISMetricsDocumented`, `TestISISInstanceMetricsLabel` PASS and `ni-isis.ci` seq=40..43 |
| A-5 | confirmed | `TestISISInstanceCommandsAndShowRIB` PASS and `ni-isis.ci` seq=24..36 |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature declarations (`features/is-is.md`, `features/network-instance.md`) | Verified `Real-path tests`, `Interop`, `Description`, source anchors (`internal/plugins/isis/instance.go`), and renewed `Doc review` dates (`2026-12-25`) | Yes |
| Architecture docs (all 18 departures across `isis-3..13`, `unified-locrib.md`, `syntax.md`, `forked-route-install.md`, `command-namespacing.md`) | Read each departed section directly against producing Go files (`instance.go`, `show_rib_provider.go`, `spf_wiring.go`, `redistribute/export.go`, `transport/metrics.go`, `circuits.go`) | Yes |
| Metrics inventory (`docs/plugin-development/metrics.md`) | `rg -n "ze_isis_" docs/plugin-development/metrics.md` confirms all 31 rows carry `network_instance`; enforced by `TestISISMetricsDocumented` | Yes |
| User guides & website (`docs/guide/isis.md`, `network-instances.md`, `redistribution.md`, `plugins.md`, `configuration.md`, `command-reference.md`, `operations.md`, `docs/features/interfaces.md`, `website/use-cases/igp-edge/index.md`, `website/compare/igp.md`, `nos.md`, `bgp.md`) | Read and verified against `instance.go`, `ze-isis-conf.yang`, `ze-policy-conf.yang`; `./le doc check all` clean on all `4g` pages | Yes |
| Unchanged categories (wire format, plugin SDK, RFC summaries, test infra, route metadata) | `rg` across `docs/architecture/wire/isis.md`, `standards/rfc/short/rfc1195.md`, `rfc5305.md`, `rfc5308.md` confirms no wire/SDK/RFC-row changes | Yes |
