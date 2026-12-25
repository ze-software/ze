# Spec: vrf-4g-isis-in-an-instance -- IS-IS runs inside a named network instance

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | isis |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`). This is child 4g of Phase 4: it runs IS-IS (Level 1 and Level 2, IPv4 and IPv6) inside named network instances under the Option B2 single-process architecture (`plan/records/ruling-vrf-single-process-protocols.md`). |
| RFC gaps | - |
| Depends | spec-vrf-4a-instance-base-and-static (closed) |
| Phase | 4g |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This is child 4g of `plan/post-release/features/spec-vrf-4-protocols-and-services.md` (referred to as "the parent"), updated to Thomas's 2026-12-25 Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`). Under Option B2, `isis` stays a **single VRF-aware plugin process** serving the default instance and every configured named network instance — matching the proven 4a pattern in `internal/plugins/static/instance.go`. Consequently, 4g depends only on `4a` (closed), and has **no dependency on `4e-1`** (and no dependency on `4d`, since IS-IS has no BFD client).

An operator writes `network { instance <name> { isis { ... } } }`. The single `isis` plugin process holds a `map[string]*vrfISIS` wrapping one `*engine` per configured network instance (keeping `loggerPtr`, `metricsPtr`, `eventBusPtr`, `issueQueue`, and `routeInstallPtr` cleanly single-process). Each `vrfISIS` binds to its instance's member interfaces, routing table (`locrib.DefaultTables().Table(table)` in-process or `routeinstall.NewForTable(ctx, p, table)` when forked), redistribution consumer and producer, `vrffollow` device-recreation watcher, and CLI command scope. The default instance and each named instance can run Level 1, Level 2, IPv4, and IPv6 independently — even with the same System ID or overlapping prefixes, since their links never overlap — with zero cross-VRF leakage.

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
        }
        redistribute {
            destination isis { import static; }
        }
    }
}
```

Each instance states its own `net` (and optional `system-id`); nothing is inherited from a top-level `isis` block. Two instances may reuse the same System ID because their interfaces never share a Layer-2 link (AC-24).

Inspection and operational commands use the instance-first form from 4a:

```text
ze> show network instance red isis
ze> show network instance red isis neighbor
ze> show network instance red isis database
ze> show network instance red isis interface
ze> show network instance red rib isis
ze> clear network instance red isis adjacency all
ze> clear network instance red isis counters
```

Bare `show isis ...` and `clear isis ...` commands continue to answer for the default instance. Bare `show rib isis` lists routes with `table` naming the instance (`default` or `<name>`), while `show network instance red rib isis` lists `red` alone.

### What Ze refuses

| The operator writes | Refusal (commit, reload, `ze config validate`) |
|---------------------|------------------------------------------------|
| `network { instance red { isis { interfaces { interface eth0 { } } } } }` where `eth0` is not a member of `red` | Refused by `InterfaceUse.InInstance`, naming the full path, interface, and instance |
| `isis { interfaces { interface eth1 { } } }` where `eth1` belongs to `red` | Refused as today by `InterfaceUse.Values` |
| Any SRv6 locator configuration inside a named instance's `isis` block (parent P-11) | Refused with an operator error naming the full path and that SRv6 locators run in the default instance only, with fix `delete <path>`; named-instance engines never publish into the default-instance `locator-origin` snapshot or BGP-LS SRv6 feed |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - Platform contracts, process boundary, compile-tag (`ze_isis`) rules
  → Decision: Every plugin must work identically in-process and forked (`routeinstall.NewForTable`, `issuequeue`, `OnExecuteInstanceCommand`).
  → Constraint: Core and `network-instance` never import `internal/plugins/isis`; IS-IS declares its own YANG augment and `registry.AddConfigNeed`.
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 single-process routing plugins
  → Decision: `isis` runs as one VRF-aware process across all configured network instances; no `(instance, name)` plugin-host process duplication and no dependency on `4e-1`.
- [ ] `plan/post-release/features/spec-vrf-4-protocols-and-services.md` - Phase 4 contracts (`K-1`..`K-3`, `K-6`..`K-10`, `K-13`, `K-20`), proposals (`P-5`, `P-11`), and acceptance criteria (`AC-1`, `AC-10`, `AC-21`, `AC-24`, `AC-25`, `AC-30`)
  → Constraint: Each instance installs only into its own Loc-RIB table, redistributes only within its own table, labels metrics with `network_instance`, refuses circuits outside the instance, and keeps SRv6 locators in the default instance only.
- [ ] `internal/plugins/isis/README.md` - IS-IS package layout and boundaries
- [ ] `docs/architecture/isis/README.md` - IS-IS architecture index
- [ ] `docs/architecture/isis/isis-4-component-config.md` - IS-IS registration, `ConfigTx`, `OnRoutingActivate`, incremental circuit reconcile, logger hook, and SRv6 `locator-origin` publisher
  → Constraint: `locator-origin:snapshot` publishes the router's default-instance SRv6 locator-to-originator map for BGP-MUP validation; named instances must not overwrite or pollute that snapshot (P-11).
- [ ] `docs/architecture/isis/isis-9-spf-rib.md` - Per-level IPv4/IPv6 SPF and Loc-RIB / forked route installation
  → Constraint: `initSPF()` currently hardcodes `locrib.Default()` and `routeinstall.New`; each `vrfISIS` must bind to its own table's Loc-RIB or `routeinstall.NewForTable(ctx, p, table)`.
- [ ] `docs/architecture/isis/isis-11-redistribution.md` - Bidirectional IS-IS redistribution
  → Constraint: `RegisterISISSources` must set `InstanceRoutes: true`, consumers must register per table via `ReregisterConsumer(table, consumer)`, and `Source` must stamp `Table: table` for IPv4 and IPv6 deltas and replays.
- [ ] `docs/architecture/isis/isis-12-ipv6.md` - Dual-stack IPv6 reachability (TLV 236) and `ze_isis_routes_installed` / redistribution metrics
- [ ] `docs/architecture/static-routes.md` - Proven 4a single-process multi-instance pattern (`ConfigRoots` with `*`, `AddConfigNeed`, `localInstanceStores`/`forkedInstanceStores`, `InterfaceUse.InInstance`, `OnExecuteInstanceCommand`)
- [ ] `docs/architecture/forked-route-install.md` - `routeinstall.NewForTable(ctx, client, table)` for forked plugins

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc1195.md` - Integrated IS-IS for IPv4, TLV 132 next-hop derivation, connected prefix advertisement
- [ ] `standards/rfc/short/rfc5305.md` - Wide metrics (TLV 22, TLV 135)
- [ ] `standards/rfc/short/rfc5308.md` - Routing IPv6 with IS-IS (TLV 232, TLV 236, external X-bit, no link-local prefixes)

**Key insights:**
- `internal/plugins/static/instance.go` proves the 4a Option B2 single-process multi-instance pattern (`instanceRoot`, `registry.AddConfigNeed("network-instance", ...)`, `localInstanceStores`/`forkedInstanceStores`, `CommandDecl.Instance: true`, `OnExecuteInstanceCommand`). IS-IS mirrors it directly.
- IS-IS keeps all per-engine state inside `*engine` (`server.go`), while `loggerPtr`, `eventBusPtr`, `metricsPtr`, `issueQueue`, and `routeInstallPtr` in `register.go` are naturally process-wide. Wrapping `*engine` in `map[string]*vrfISIS` requires zero plugin-host changes and leaves single-process internals intact.
- In `internal/plugins/isis/yang/ze-isis-conf.yang`, `grouping instance-level` uses relative `leafref { path "../../key-chains/name"; }`, so factoring `container isis` into a reusable `grouping isis-instance-config` keeps key-chain references strictly scoped to the same VRF instance automatically.
- `internal/plugins/isis/metrics_doc_test.go` asserts exact parity between registered `ze_isis_*` series and `docs/plugin-development/metrics.md`, so adding the `network_instance` label updates both code and metrics documentation in lockstep.
- `internal/plugins/isis/locator_origin.go` and `bgpls_export.go` handle SRv6 Locator TLV 27 (RFC 9352) for the default instance; named-instance engines must not start `locator-origin` or `bgpls` publication and must refuse any SRv6 locator configuration (P-11).

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/plugins/isis/register.go` - Registers `isis` with `ConfigRoots: ["isis"]`, process-wide `loggerPtr`/`eventBusPtr`/`metricsPtr`/`routeInstallPtr`, single `*engine`, single `configredist.ReregisterConsumer(redistTable, consumer)`, single `isisredistribute.Source`, and `OnExecuteCommand` (no instance parameter).
- [ ] `internal/plugins/isis/server.go` - `engine` owns one `transport.Transport`, `dispatcher`, `lsdb.LSDB`, `originator`, `circuits` maps, `spf.Computer`, `bgpls`, and `locatorOrigin`.
- [ ] `internal/plugins/isis/config_tx.go` - `parseClockFreeConfig` checks only `section.Root == "isis"`, builds one `runtimeConfig{cfg, export}`, and enforces clock-dependent key-chain send-gap rules via `configParser`.
- [ ] `internal/plugins/isis/spf_wiring.go` - `initSPF()` calls `initSPFWithLocRIB(locrib.Default())`; forked path calls `routeinstall.New(runCtx, client)` (main table 254 only, shared across IPv4 and IPv6 installers).
- [ ] `internal/plugins/isis/cmd_show.go` - Registers builtin proxy RPCs (`ze-isis:show-*`, `ze-isis:clear-*`, `ze-isis:show-rib`) forwarding via `ForwardToPlugin`. None of `commandDecls()` sets `Instance: true`.
- [ ] `internal/plugins/isis/register_interface_use.go` - Registers `InterfaceUse` for default-instance `isis/interfaces/interface/name` only (no `InInstance` callback).
- [ ] `internal/plugins/isis/redistribute/source.go` & `ipv6.go` - `RegisterISISSources()` does not set `InstanceRoutes: true`; `addEntry` and `emitDeltaFamily` hardcode `Table: networkinstance.DefaultTableID` (254).
- [ ] `internal/plugins/isis/locator_origin.go` - Publishes two-level SRv6 locator-originator snapshots on `locator-origin:snapshot` for the single engine.
- [ ] `internal/plugins/isis/yang/ze-isis-conf.yang` - Declares top-level `container isis` only, with no `ze-network-instance-conf` import or augment.
- [ ] `internal/plugins/static/instance.go` & `register.go` & `register_interface_use.go` & `register_shapes.go` - Proven 4a single-process multi-instance pattern.

**Behavior to preserve:**
- A configuration without `network { instance ... { isis } }` preserves identical L2 PDUs, Hello/LSP/CSNP/PSNP timing, DIS elections, key-chain auth, IPv4/IPv6 SPF, `locator-origin` snapshots, BGP-LS export, shutdown drain, and bare CLI commands.
- All existing IS-IS unit, functional, and interop tests continue to pass (with the `network_instance="default"` label added to `ze_isis_*` Prometheus metrics per P-5).

**Behavior to change:**
- IS-IS runs inside any configured `network { instance <name> { isis { ... } } }` block within the single `isis` plugin process, with full per-VRF isolation of engines, Loc-RIB tables, redistribution, `vrffollow` device-loss recovery, CLI commands, and metrics.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Wildcard config root & per-instance section delivery | `internal/plugins/static/instance.go` (`instanceRoot`), `internal/component/config/plugin_verify.go` (`ExtractConfigSubtree`) | Delivers one `sdk.ConfigSection` per network instance carrying `NetworkInstance`, `Table`, and `Interfaces` | Reused: `isis` declares `ConfigRoots: ["isis", "network/instance/*/isis"]` and parses each delivered instance section |
| Order-independent config need | `internal/component/plugin/registry/config_need.go` (`AddConfigNeed`, `AnyEntry`, `AnyValue`) | Auto-loads a plugin only when an instance actually contains its block | Reused: `isis` calls `registry.AddConfigNeed("network-instance", ...)` in `registerISIS()` |
| Per-table Loc-RIB & forked route-install sink | `internal/core/rib/locrib/table_set.go` (`TableSet.Table`), `internal/core/rib/routeinstall/sink.go` (`NewForTable`), `internal/plugins/static/instance.go` (`localInstanceStores`, `forkedInstanceStores`) | Opens Loc-RIB table 254 or 1000..1999 in-process, or one RPC sink per table when forked | Reused: each `vrfISIS` passes its table's Loc-RIB or `routeinstall.NewForTable(ctx, p, table)` to `initSPFWithLocRIB` (shared by IPv4 and IPv6 installers) |
| Per-VRF interface membership validation | `internal/core/networkinstance/interface_use.go` (`InterfaceUse.InInstance`) | Refuses at commit/validate any interface outside the instance that names it | Extends: `register_interface_use.go` populates `InInstance` for `network/instance/isis/interfaces/interface/name` |
| Instance-aware command dispatch | `pkg/plugin/sdk/sdk_callbacks.go` (`OnExecuteInstanceCommand`), `pkg/plugin/rpc/types.go` (`CommandDecl.Instance`), `internal/plugins/static/register_shapes.go` | Routes `<verb> network instance <name> <cmd>` with `sdk.CommandInstance{Name, TableID}` | Extends: `isis` switches from `OnExecuteCommand` to `OnExecuteInstanceCommand`, marks IS-IS commands `Instance: true`, and dispatches to the matching `vrfISIS` |
| Table-keyed redistribution registry | `internal/component/config/redistribute/consumer.go` (`ReregisterConsumer`), `registry.go` (`RouteSource.InstanceRoutes`) | Keys redistribution consumers by `(table, name)` and filters `RouteChangeEntry.Table` per table | Extends: each `vrfISIS` registers its own consumer on its table and emits/replays IPv4/IPv6 `Source` batches with `Table: table`; `RegisterISISSources` sets `InstanceRoutes: true` |
| VRF device follower | `internal/core/vrffollow/follower.go` (`NewFollower`, `Follower.Register`) | Notifies subscribers when a VRF device disappears or returns with a new ifindex | Reused: `isis` registers one callback per named `vrfISIS` to reopen its transport/circuits when the VRF device returns (AC-10) |
| Per-engine IS-IS runtime | `internal/plugins/isis/server.go` (`engine`) | Self-contained IS-IS runtime (L2 transport, dispatcher, circuits, LSDB, SPF, drain) | Extends: held per VRF in `map[string]*vrfISIS` with `networkInstance` and `table` identity |

## Design documents

<!-- Skeleton stage: run `./le spec design documents spec plan/post-release/features/spec-vrf-4g-isis-in-an-instance.md` before moving to `design` to derive the complete mandatory list of pages and Design decisions rows. Known key pages to verify: -->

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/isis` | "Every Ze routing plugin (`bgp`, `bgp-rib`, `bgp-rpki`, `bgp-adj-rib-in`, `bgp-gr`, `bgp-role`, `bgp-rs`, `bgp-rr`, BGP filters and capability plugins, `ospf`, `isis`) runs as one VRF-aware process serving all network instances (Option B2)" | agrees | `isis` stays a single VRF-aware plugin process holding `map[string]*vrfISIS` across all network instances |
| `docs/architecture/isis/isis-4-component-config.md` | Decision: registration, never a switch | `internal/plugins/isis` | "`ConfigRoots ["isis"]`" | departs | `ConfigRoots` adds `"network/instance/*/isis"` beside `"isis"` with `registry.AddConfigNeed("network-instance", ...)` |
| `docs/architecture/isis/isis-3-l2-transport.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_frames_received_total{interface}`," | departs | Every `ze_isis_*` series gains the `network_instance` label (`default` for the default instance, P-5) |
| `docs/architecture/isis/isis-5-adjacency.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_adjacencies_up{level,interface}` and `ze_isis_adjacencies_total{level}`." | departs | Both series gain the `network_instance` label (P-5) |
| `docs/architecture/isis/isis-9-spf-rib.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_routes_installed{level,afi}` on the installer." | departs | Gains the `network_instance` label (P-5) and installs into the instance's own Loc-RIB table |
| `docs/architecture/isis/isis-11-redistribution.md` | Owned metrics | `internal/plugins/isis` | "`ze_isis_redist_injected_total{source,afi}`," | departs | Gains the `network_instance` label (P-5) and scopes redistribution per table (K-9) |
| `docs/architecture/rib/unified-locrib.md` | The decisions | `internal/plugins/isis` | "main table. Two of them, `connected` and `static`, also install the routes of a" | departs | IS-IS in a named instance installs its computed IPv4 and IPv6 routes into the Loc-RIB of that instance's table |
| `docs/architecture/config/syntax.md` | network (network instances) | `internal/plugins/isis` | "the missing option, `CONFIG_NET_VRF`. Any other key inside an instance (`bgp`, `ospf`, `isis`," | departs | `isis` becomes a supported key inside `network { instance <name> }` |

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
                     |   issueQueue, routeInstall)   |
                     +---------------+---------------+
                                     |
          +--------------------------+--------------------------+
          | vrfISIS["default"] (table 254)                      | vrfISIS["red"] (table 1001)
          |  - *engine (L2 transport, LSDB, SPF)                |  - *engine (L2 transport, LSDB, SPF)
          |  - bgpls & locator-origin enabled                   |  - SRv6 locators/locator-origin disabled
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
- Configuration: `network { instance <name> { isis { ... } } }` delivered as `sdk.ConfigSection` with `Root: "network/instance/*/isis"`, `NetworkInstance: "<name>"`, `Table: <1000..1999>`, and `Interfaces: [...]` alongside top-level `isis`.
- Commands: `<verb> network instance <name> isis ...` and `show network instance <name> rib isis`, delivered via `OnExecuteInstanceCommand` with `sdk.CommandInstance{Name, TableID}`.
- Events: `vrffollow` device-index callbacks for named instances (reopening L2 circuits/sockets if the VRF device is deleted and recreated).

### Transformation Path
1. `ze-isis-conf.yang` extracts `grouping isis-instance-config` from `container isis` and augments `/network-instance:network/network-instance:instance` with `container isis` using that grouping (keeping `key-chains/name` `leafref` relative to each instance).
2. `registry.AddConfigNeed("network-instance", ...)` loads `isis` whenever any network instance contains an `isis` block.
3. Config verification parses top-level `isis` and each `network/instance/*/isis` section independently (including `validateConfig`, `validateInterfaceLevels`, `validateDrainOnShutdown`, `validateKeyChains`, `sendGaps`, and per-instance export chain compilation), and refuses any SRv6 locator configuration in a named instance (P-11).
4. `InterfaceUse.InInstance` verifies every circuit under an instance's `isis` block names an interface that belongs to that instance.
5. `sdk.ConfigTx` holds the full multi-instance transaction map (`map[string]vrfRuntimeConfig`) so apply and rollback reconcile added, changed, and removed `vrfISIS` entries atomically with self-undo on partial failure.
6. Each `vrfISIS` wires its `*engine` to its table's Loc-RIB (`locrib.DefaultTables().Table(table)`) or forked sink (`routeinstall.NewForTable(ctx, p, table)`), its table's redistribution consumer and IPv4/IPv6 producer, and (for named instances) its `vrffollow.Follower` callback while omitting `locator-origin` and BGP-LS SRv6 publication (P-11).
7. `OnExecuteInstanceCommand` looks up the target `vrfISIS` by `instance.Name` (defaulting to the default instance when empty) and executes the show/clear/show-rib handler against only that VRF's `*engine`.
8. `OnDrain` runs `engine.drain` across all active `vrfISIS` engines concurrently within the shared drain deadline.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Config ↔ `isis` plugin | `sdk.ConfigSection` carrying `Root`, `NetworkInstance`, `Table`, `Interfaces` | No |
| `isis` plugin ↔ Engine (forked routes) | `routeinstall.NewForTable(ctx, p, table)` over `route-install` / `route-remove` RPC with `table-id` | No |
| `isis` plugin ↔ Engine (commands) | `OnExecuteInstanceCommand` with `sdk.CommandInstance` | No |
| `isis` plugin ↔ `redistribute` | `configredist.ReregisterConsumer(table, consumer)` and `redistevents.RouteChangeEntry{Table: table}` (IPv4 and IPv6) | No |
| `isis` plugin ↔ `iface` / kernel | Raw `AF_PACKET` Layer-2 sockets bound per member interface; `vrffollow` device-recreation notifications | No |

### Changed-Wire Census

No IS-IS Layer-2 PDU or TLV wire format (ISO/IEC 10589, RFC 1195, RFC 5305, RFC 5308, RFC 5301, RFC 5310) changes; IS-IS frames on member interfaces carry identical 802.3+LLC encapsulation and PDUs inside a VRF. Internal RPC/event wires (`sdk.ConfigSection`, `route-install`, `execute-command`, `redistevents.RouteChangeEntry`) were already extended in Phase 4a.

**Search evidence:** Skeleton stage — `rg` over `internal/plugins/isis/` for `routeinstall.New`, `locrib.Default`, `ReregisterConsumer`, `OnExecuteCommand`, and `DefaultTableID`; positive control: found `spf_wiring.go` `initSPF`, `register.go` `runISISPluginWithFactory`, and `redistribute/source.go` + `ipv6.go` (`addEntry`, `emitDeltaFamily`). Full census to be confirmed during `design`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `redistevents.RouteChangeEntry.Table` | writer | `internal/plugins/isis/redistribute/source.go` (`addEntry`), `ipv6.go` (`emitDeltaFamily`) | Currently stamps `networkinstance.DefaultTableID` (254) unconditionally | Change: stamp the owning `vrfISIS`'s table ID (254 or 1000..1999) for both IPv4 and IPv6 deltas and replays |
| `ze-plugin-engine:execute-command` | reader | `internal/plugins/isis/register.go` (`runISISPluginWithFactory`) | Currently registers `OnExecuteCommand` (rejects non-default instances via SDK wrapper) | Change: switch to `OnExecuteInstanceCommand` and mark IS-IS `CommandDecl` entries `Instance: true` |
| `locator-origin:snapshot` | writer | `internal/plugins/isis/locator_origin.go` (`startLocatorOrigin`, `publishLocatorOrigin`) | Currently starts on the sole engine | Preserve for default instance only; never start on named `vrfISIS` engines (P-11) |

### Integration Points
- `internal/plugins/networkinstance` — receives `registry.AddConfigNeed` from `isis` and YANG augment onto `/network-instance:network/network-instance:instance` (zero edits to `networkinstance` itself).
- `internal/core/rib/locrib` & `internal/core/rib/routeinstall` — per-VRF table lookup and forked sink creation.
- `internal/component/config/redistribute` — per-table consumer registration and `InstanceRoutes: true` source declaration.
- `internal/core/vrffollow` — device-loss and device-recreation recovery per named instance.
- `internal/component/policy` — per-VRF export filter chain compilation and RIB import filter scoping (verify during `design` whether `policy.RIBImport` already supports `network/instance/*/isis`).

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | To be verified during design/implementation |
| No unintended coupling (components stay isolated) | No | To be verified: `networkinstance` and `plugin/server` never import `isis` |
| No duplicated functionality (extends existing, does not recreate) | No | To be verified: reuses `*engine`, `vrffollow`, `routeinstall.NewForTable`, `grouping isis-instance-config` |
| Zero-copy preserved where applicable (refs, not copies) | No | To be verified on L2 PDU RX/TX paths |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | To be verified: YANG augment, `AddConfigNeed`, `InterfaceUse.InInstance`, `CommandDecl.Instance` all self-register |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | To be verified during design |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Raw `AF_PACKET` Layer-2 sockets bound to a member interface operate unchanged when the member interface is enslaved to a Linux VRF master device | Parent spec A-3; `internal/plugins/isis/transport/backend_linux.go` | Adjust socket bind or L2 receive/transmit path for VRF-enslaved links | Interop test `ni-isis-frr` on Linux kernel | unvalidated |
| A-2 | Connected IPv4/IPv6 prefixes advertised in TLV 135 / TLV 236 (`connectedPrefixInfos` / `connectedPrefixInfosV6`) read per-interface addresses directly from the circuit's own interface, so they already see only addresses of the VRF's member interfaces | `internal/plugins/isis/circuits.go` / `redist_wiring.go` | Audit connected-prefix collection during `design` to ensure zero default-instance address leakage | Design code inspection + `TestISISInstanceConnectedPrefixesScoped` | unvalidated |
| A-3 | `policy.RIBImport` / Loc-RIB import filtering and `isis filter export` can be scoped per network instance without cross-VRF leakage | `internal/plugins/isis/register.go` (`policy.MustRegisterRIBImport`, `parseExportChain`) | Extend policy import registration or per-VRF export chain binding during `design` | Design audit of `internal/component/policy` and unit test | unvalidated |
| A-4 | Adding the `network_instance` label to every `ze_isis_*` metric series passes `internal/plugins/isis/metrics_doc_test.go` once `docs/plugin-development/metrics.md` is updated in the same phase | Parent P-5; `internal/plugins/isis/metrics_doc_test.go` | Audit every `ze_isis_*` metric across root, `transport`, `lsdb`, `spf`, `redistribute` | `TestISISMetricsDocParity` + `TestISISInstanceMetricsLabel` | unvalidated |
| A-5 | `isis` command proxies in `cmd_show.go` automatically forward `CommandInstance` through `d.ForwardToPlugin` when `CommandDecl.Instance` is true, and in-core declaration registration (`register_shapes.go` pattern) satisfies completion before plugin startup | `internal/plugins/static/register_shapes.go`, `internal/plugins/isis/cmd_show.go` | Wire instance forwarding in `cmd_show.go` proxies | Unit test + `test/plugin/ni-isis.ci` | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Any package-level `exportChain` or state variable in `internal/plugins/isis/` is shared across VRFs | Export filter of `red` affects default-instance IS-IS in two-VRF tests | Audit every package-level `var` in `internal/plugins/isis/` during `design`; move per-VRF export chain into `vrfISIS` / `*engine` |
| R-2 | Deleting and recreating VRF device `red` externally leaves IS-IS circuits stale or unable to reinstall routes into table 1001 | `ni-isis` AC-10 test fails to restore adjacencies/routes after VRF delete/recreate | Register each named `vrfISIS` with `vrffollow.Follower` to reopen circuits/reconcile on VRF device return, verified under `test/plugin/ni-isis.ci` |
| R-3 | Reload removing one VRF's `isis` block leaks its `*engine`, goroutines, redistribution consumer, replay subscription, or `vrffollow` registration | Leaked goroutines or stale routes after reload removal | Tie consumer unregister, replay unsub, `vrffollow` withdraw, and `e.shutdown()` strictly to `vrfISIS.close()` inside `ConfigTx` reconcile and rollback |
| R-4 | A named-instance IS-IS engine emits `locator-origin:snapshot` or `bgpls` events and overwrites the default instance's SRv6 locator table | BGP-MUP sees SRv6 locators from `red` or loses default-instance locators | Wire `startLocatorOrigin` and `startBGPLS` for the default `vrfISIS` only (P-11) |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IS-IS adjacencies or routes in the default instance could be disturbed, or customer VRF routes could leak across routing tables. |
| How is it reverted? | Single-commit revert of 4g; configs with `network { instance <name> { isis } }` are then refused at parse time while default-instance IS-IS stays unaffected. |
| Who else touches this path? | `spec-vrf-4f-ospf-in-an-instance.md` (independent sibling), `spec-vrf-5-dynamic.md` (graceful VRF drain and table-ID change), `spec-vrf-6-redistribution.md` (cross-VRF leaking). |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `network { instance red { isis { ... } } }` | → | `registry.AddConfigNeed` loads `isis`; `vrfISIS["red"]` opens circuits on `red`'s interfaces and installs routes in table 1001 | `test/plugin/ni-isis.ci` |
| `show network instance red isis neighbor` & `show network instance red rib isis` | → | `OnExecuteInstanceCommand` dispatches to `vrfISIS["red"]` | `test/plugin/ni-isis.ci` |

## Acceptance Criteria

Maps parent criteria `AC-1`, `AC-10`, `AC-21`, `AC-24`, `AC-25`, `AC-30`, plus Option B2 single-process and metric/command/SRv6 isolation contracts:

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | `red` and `blue` each configure `isis` (L1/L2, IPv4 and IPv6) alongside the default instance, using overlapping prefixes and even the same System ID (AC-24) | One `isis` plugin process serves all three instances; each `vrfISIS` receives only its own config block, forms L1/L2 adjacencies on its own member interfaces, and installs IPv4 and IPv6 routes only in its own routing table (254, 1001, 1002), both in-process and forked (`routeinstall.NewForTable`). `show network instance <name> isis ...` and `clear network instance <name> isis ...` act strictly on `<name>` | Shared `isis` process serves all VRFs per Option B2 ruling (`ruling-vrf-single-process-protocols.md`); identical System IDs across distinct VRFs are permitted because links never overlap |
| AC-2 | (Parent AC-21, K-9) `red` redistributes `static` into `isis` and `isis` into another protocol; the default instance has the same IPv4 and IPv6 prefixes in `static` and `isis` | `red`'s IS-IS injects only table 1001's redistributed routes into its LSPs (TLV 135 / TLV 236) and emits/replays its IPv4 and IPv6 SPF routes with `Table: 1001`; default-instance IS-IS sees only table 254 | Cross-VRF route leaking belongs to Phase 6 (`spec-vrf-6-redistribution.md`) |
| AC-3 | (Interface membership & P-11) `red` configures an IS-IS circuit naming an interface outside `red`, OR configures any SRv6 locator feature inside `red`, OR receives TLV 27 SRv6 locators in `red`'s LSDB | Commit, reload, and `ze config validate` refuse the foreign interface (via `InterfaceUse.InInstance`) and any SRv6 locator configuration in a named instance with an operator error naming the full path and fix. Named-instance engines never publish `locator-origin:snapshot` or overwrite default-instance SRv6 locators | Default-instance IS-IS keeps `locator-origin` and BGP-LS publication unchanged |
| AC-4 | (Parent AC-10, AC-30) (a) VRF device `red` is absent at startup; (b) VRF device `red` is deleted externally while IS-IS is running and later recreated with the same table and a new ifindex; (c) while `red` is missing, a commit adds `isis` to `red` | (a) Interfaces create `red` before IS-IS activates; IS-IS opens cleanly. (b) IS-IS stays running, `show doctor` reports the missing device, default-instance IS-IS keeps its adjacencies, and `red`'s IS-IS recovers automatically via `vrffollow` when `red` returns with no commit. (c) Commit recreates `red` in Zone 2 before IS-IS applies in Zone 3 (or refuses if another device type holds the name `red`) | Adjacencies over the deleted VRF device drop while the device is gone and re-form when it returns |
| AC-5 | (Parent AC-25, K-13) Router starts and commits with SSH in `mgmt`, BGP, OSPF, and IS-IS across default and named instances | Interfaces and SSH apply before routing; `isis` activates/applies at its configured `rib distance isis` (115) step after BGP (20) and OSPF (110), reconciling all VRF IS-IS instances within the single `isis` step without adding per-VRF stagger delays | None |
| AC-6 | (Parent P-5) IS-IS runs in default and `red` with Prometheus metrics enabled | Every `ze_isis_*` metric series (transport, adjacency, LSDB, flooding, DIS, SPF, auth, redistribution) carries `network_instance="default"` or `network_instance="red"`, and `metrics_doc_test.go` passes against `docs/plugin-development/metrics.md` | None |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Runs dual-stack Level 1/2 IS-IS in customer VRF `red` alongside default-instance IS-IS and peers with FRR | YANG augment -> `AddConfigNeed` -> `vrfISIS["red"]` -> raw L2 sockets on member link -> SPF -> Loc-RIB 1001 -> sysrib -> fib-kernel table 1001 | `test/plugin/ni-isis.ci`, `test/interop/scenarios/ni-isis-frr` |
| 2 | Redistributes `red`'s static routes into `red`'s IS-IS and inspects `red` from CLI | `static` (table 1001) -> `redistribute` (table 1001) -> `vrfISIS["red"]` consumer -> TLV 135/236 -> `show network instance red isis database` / `show network instance red rib isis` | `test/plugin/ni-isis.ci` |
| 3 | Recovers `red` IS-IS automatically after external deletion and recreation of VRF device `red` | Kernel link down/create -> `vrffollow.Follower` -> `vrfISIS["red"]` circuit reopen -> adjacencies and table 1001 routes restored | `test/plugin/ni-isis.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestISISInstanceConfigNeedAndDelivery` | K-1, K-2, K-3: `network/instance/*/isis` loads `isis` via `AddConfigNeed` and delivers isolated per-VRF sections | |
| `TestISISInstanceInterfaceOutsideRefused` | AC-3: `InterfaceUse.InInstance` refuses circuits naming an interface outside the instance | |
| `TestISISInstanceSameSystemIDAllowed` | AC-1 (AC-24): default instance and `red` run concurrently with the same System ID and isolated LSDBs | |
| `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink` | AC-1, K-9: in-process uses `locrib.DefaultTables().Table(table)` and forked uses `routeinstall.NewForTable(ctx, p, table)` for both IPv4 and IPv6 | |
| `TestISISInstanceRedistributionIsolation` | AC-2 (AC-21, K-9): per-table `ReregisterConsumer` and IPv4/IPv6 `Source` (`Table: table`) + `InstanceRoutes: true` | |
| `TestISISInstanceNoSRv6LocatorPublication` | AC-3 (P-11): named-instance IS-IS never publishes `locator-origin:snapshot` and refuses SRv6 locator config in named instances | |
| `TestISISInstanceCommandsAndShowRIB` | AC-1: `OnExecuteInstanceCommand` routes `show`/`clear` and `show rib isis` to the target `vrfISIS` | |
| `TestISISInstanceMetricsLabel` | AC-6 (P-5): every `ze_isis_*` series carries `network_instance` label and matches `docs/plugin-development/metrics.md` | |
| `TestISISInstanceRollbackAndRemoval` | R-3: `ConfigTx` rollback and removal of a VRF `isis` block cleanly tears down the `*engine`, consumer, replay sub, and `vrffollow` registration | |
| `TestISISInstanceAppliesAfterInterfaces` | AC-4, AC-5 (AC-25, AC-30, K-10): commit adding `isis` to `red` recreates lost VRF device in Zone 2 before IS-IS applies in Zone 3 | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `section.Table` (named instance) | 1000..1999 | 1999 | 999 (and 0 refused) | 2000 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-isis` | `test/plugin/ni-isis.ci` | AC-1, AC-10, AC-21, AC-24, AC-25, AC-30 for dual-stack Level 1/2 IS-IS in named instances | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `ni-isis-frr` | `test/interop/scenarios/` | FRR | Level 1/2 IPv4 and IPv6 adjacencies, LSP exchange, and table 1001 installation inside a Linux VRF against FRR `router isis <tag> vrf red` (AC-24, A-1/A-3) | |

## Subsystems changed
- `internal/plugins/isis` - Multi-VRF `vrfISIS` container (`map[string]*vrfISIS`), `ConfigRoots` + `AddConfigNeed`, per-VRF `ConfigTx`, Loc-RIB/forked route install, `vrffollow` integration, `InterfaceUse.InInstance`, `OnExecuteInstanceCommand`, default-only `locator-origin`/`bgpls` guard, per-VRF doctor checks, and `network_instance` metric labels
- `internal/plugins/isis/redistribute` - `InstanceRoutes: true`, per-table IPv4/IPv6 `Source` (`Table: table`) and replay scoping, `network_instance` metric labels
- `internal/plugins/isis/transport` - `network_instance` metric labels and circuit reopen hook for `vrffollow`
- `internal/plugins/isis/lsdb` - `network_instance` metric labels
- `internal/plugins/isis/spf` - `network_instance` metric labels on `ze_isis_routes_installed`
- `internal/plugins/isis/yang` - `ze-isis-conf.yang` `grouping isis-instance-config` and `/network-instance:network/network-instance:instance` augment

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/plugins/isis/yang/ze-isis-conf.yang` (`augment "/network-instance:network/network-instance:instance"`) |
| YANG validation constraints | Yes | Preserved via `grouping isis-instance-config` with relative `key-chains/name` `leafref` |
| YANG custom validators | Yes | Existing `isis-net`, `isis-system-id`, `isis-hostname` validators apply inside the grouping |
| CLI commands/flags | Yes | Instance form `<verb> network instance <name> isis ...` via `CommandDecl.Instance: true` and `OnExecuteInstanceCommand` |
| CLI grammar (keyword before value) | Yes | Follows 4a `<verb> network instance <name> <command>` grammar |
| Editor autocomplete | Yes | Automatic from YANG augment + existing `CompleteFn` registrations |
| Functional test for new RPC/API | Yes | `test/plugin/ni-isis.ci` |
| Pipe completeness | Yes | Existing IS-IS pipe handlers run per target `vrfISIS` |
| Env var registration | No | No new `environment/` leaf |
| Doctor check for runtime dependencies | Yes | Extend `isis-config-sanity` to validate named-instance `isis` blocks and report instance-scoped fixes |
| Doctor code per problem class | Yes | Reuse existing IS-IS doctor codes with instance context |
| Prometheus counters/metrics | Yes | Add `network_instance` label (`default` or VRF name) to all `ze_isis_*` series (P-5) and update `docs/plugin-development/metrics.md` |
| BGP family surface (new SAFI / capability / attribute) | N-A | IS-IS spec, not a BGP SAFI |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/network-instance.md`, `features/is-is.md` |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | Yes | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md` (if listing instance-enabled commands) |
| 5 | Plugin added/changed? | No | `isis` plugin already documented; confirm during `design` |
| 6 | Has a user guide page? | Yes | `docs/guide/isis.md`, `docs/guide/network-instances.md` |
| 7 | Wire format changed? | No | IS-IS wire format is unchanged |
| 8 | Plugin SDK/protocol changed? | No | Uses existing 4a SDK `OnExecuteInstanceCommand` and `ConfigSection` |
| 9 | RFC behavior implemented, changed, or newly proven? | No | Existing RFC summaries stay accurate; check `docs/features/rfc-status.md` during `design` |
| 10 | Test infrastructure changed? | No | Uses existing `.ci` and interop lab infrastructure |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/data/comparisons/nos.json` (VRF routing protocols note) |
| 12 | Internal architecture changed? | Yes | `docs/architecture/isis/isis-3-l2-transport.md`, `isis-4-component-config.md`, `isis-5-adjacency.md`, `isis-7-flooding.md`, `isis-8-dis-broadcast.md`, `isis-9-spf-rib.md`, `isis-10-auth.md`, `isis-11-redistribution.md`, `isis-12-ipv6.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/cli/command-namespacing.md` |
| 13 | Route metadata keys added/changed? | No | No new route metadata keys |
| 14 | Prometheus counters added/changed? | Yes | `docs/plugin-development/metrics.md` (`network_instance` label on all `ze_isis_*` series, verified by `metrics_doc_test.go`) |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | Yes | Verify `docs/features/interfaces.md` capability row for VRF |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Run `./le spec citation anchors spec plan/post-release/features/spec-vrf-4g-isis-in-an-instance.md` during `design` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/isis.md`, `docs/guide/network-instances.md` |

### Public Pages (BLOCKING when an operator sees the change)
<!-- Skeleton stage: verify full list with `./le doc pages list path internal/plugins/isis` during `design`. -->
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/network-instance.md`, `features/is-is.md` | Says routing protocols work in the default instance only; update for IS-IS in named instances | Implementation final phase |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/isis.md`, `docs/guide/network-instances.md`, `docs/features/interfaces.md` | `isis.md` says IS-IS runs in default instance only; `network-instances.md` lists IS-IS and `import isis` as default-only | Implementation final phase |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | To confirm via `./le doc pages list` and grep during `design` | Check for any VRF/IS-IS default-only claim | Design / Implementation |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/data/comparisons/nos.json` | VRF notes state routing protocols run in default instance only | Implementation final phase |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | To list during `design` / closure | Synced by `/ze-doc-update` after `docs/` updates | wiki sync |

## Design presentation

<!-- To be completed in full when advancing from `skeleton` to `design`, after running `./le spec design documents` and auditing package-level state in `internal/plugins/isis`. -->

### What changes

Operators can configure Level 1 and Level 2 IPv4/IPv6 IS-IS inside any `network { instance <name> { isis { ... } } }` block. The single `isis` plugin process isolates each network instance's `*engine`, Loc-RIB table, redistribution consumer/source, `vrffollow` device-recreation recovery, CLI commands, and Prometheus metrics (`network_instance` label), while keeping SRv6 locators and `locator-origin` snapshots strictly in the default instance.

### Before and after

1. **Configuring IS-IS in a VRF:** Before, `network { instance red { isis { ... } } }` fails schema validation as an unknown key, and referencing a VRF member interface under top-level `isis` is refused. After, `isis` inside `red` brings up L1/L2 adjacencies on `red`'s interfaces and installs IPv4/IPv6 routes into table 1001.
2. **Inspecting IS-IS in a VRF:** Before, `show network instance red isis neighbor` is refused as unsupported for an instance. After, it returns only `red`'s IS-IS adjacencies while `show isis neighbor` continues to answer for the default instance.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Forking one `isis` plugin process per VRF via `4e-1` (Option A) | Reversed by Thomas's Option B2 ruling (`plan/records/ruling-vrf-single-process-protocols.md`): `isis`'s `*engine` is already self-contained inside a single process, keeping `loggerPtr`, `metricsPtr`, `issueQueue`, and `routeInstallPtr` cleanly shared and removing the `4e-1` blocker |
| Publishing SRv6 locators from named-instance IS-IS into `locator-origin` | Ze holds SRv6 service SIDs and locators in the default instance only (parent P-11) |

### Documents departed from

To be populated verbatim from `./le spec design documents` during `design` (expected: `isis-3-l2-transport.md`, `isis-4-component-config.md`, `isis-5-adjacency.md`, `isis-7-flooding.md`, `isis-8-dis-broadcast.md`, `isis-9-spf-rib.md`, `isis-10-auth.md`, `isis-11-redistribution.md`, `isis-12-ipv6.md`, `unified-locrib.md`, `syntax.md`, `command-namespacing.md`, `interfaces.md`).

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | None expected beyond parent spec 4 approvals; confirm during `design` if any `policy.RIBImport` or `show isis` detail requires a choice | - | |

## Implementation Steps

1. **Phase 1: Wiring (MANDATORY FIRST)** -- Extract `grouping isis-instance-config` + `/network/instance` augment in `ze-isis-conf.yang`, declare `ConfigRoots: ["isis", "network/instance/*/isis"]`, call `registry.AddConfigNeed("network-instance", ...)`, wire `InterfaceUse.InInstance`, mark `CommandDecl.Instance: true` + `OnExecuteInstanceCommand` stub, and add failing wiring test `test/plugin/ni-isis.ci`.
   - Tests: `TestISISInstanceConfigNeedAndDelivery`, `TestISISInstanceInterfaceOutsideRefused`, `test/plugin/ni-isis.ci`
   - Verify: entry points parse and route to IS-IS, failing on stubbed multi-VRF execution.
2. **Phase 2: Multi-VRF Engine Container & Config Transactions** -- Introduce `vrfISIS` (`map[string]*vrfISIS`) wrapping `*engine`, multi-instance `ConfigTx` verify/configure/apply/rollback, per-VRF `locrib.DefaultTables().Table(table)` / `routeinstall.NewForTable(ctx, p, table)` for IPv4 and IPv6 SPF installers, default-only `locator-origin`/`bgpls` gating and SRv6 refusal (P-11), and multi-VRF `OnDrain`.
   - Tests: `TestISISInstanceSameSystemIDAllowed`, `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink`, `TestISISInstanceNoSRv6LocatorPublication`, `TestISISInstanceRollbackAndRemoval`
3. **Phase 3: Redistribution, `vrffollow`, CLI Commands, Doctor & Metrics** -- Per-table `ReregisterConsumer` and IPv4/IPv6 `Source` (`Table: table`, `InstanceRoutes: true`), `vrffollow.Follower` registration per named `vrfISIS` (AC-10), full `OnExecuteInstanceCommand` dispatch for all `show`/`clear` and `show rib isis` views, instance-aware `isis-config-sanity` doctor checks, and `network_instance` label on all `ze_isis_*` metrics (updating `docs/plugin-development/metrics.md`).
   - Tests: `TestISISInstanceRedistributionIsolation`, `TestISISInstanceCommandsAndShowRIB`, `TestISISInstanceMetricsLabel`, `TestISISInstanceAppliesAfterInterfaces`
4. **Phase 4: Functional Tests, FRR Interop & Documentation** -- Complete `test/plugin/ni-isis.ci`, build and prove `test/interop/scenarios/ni-isis-frr`, and update all architecture docs, user guides, feature declarations, metrics docs, and comparison rows.
   - Tests: `test/plugin/ni-isis.ci`, `test/interop/scenarios/ni-isis-frr`

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-6 and parent AC-1/10/21/24/25/30 has an implementation and test |
| Feature completeness | Every user story works end-to-end both in-process and forked |
| Correctness | Overlapping prefixes and identical System IDs in default and `red` remain fully isolated |
| Naming | `network-instance` in YANG/JSON/CLI, `network_instance` in Prometheus metrics |
| Data flow | Named-instance engines never touch `locrib.Default()`, `routeinstall.New`, or default-instance `locator-origin` |
| Operator errors and doctor codes | Refusals use `opererr` naming the full `network instance <name> isis ...` path and fix |
| Rule: single-process Option B2 | One `isis` process serves all VRFs; `loggerPtr`, `metricsPtr`, `issueQueue`, `routeInstallPtr` stay cleanly single-process |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| YANG augment & grouping in `internal/plugins/isis/yang/ze-isis-conf.yang` | `./le yang duplicates check` and unit config-parse tests |
| Multi-VRF IS-IS unit test suite + `metrics_doc_test.go` | `./le test unit pkg path internal/plugins/isis` |
| Functional test `ni-isis.ci` | `./le test functional plugin` |
| FRR interop scenario `ni-isis-frr` | `./le test integration` targeting `ni-isis-frr` |
| Updated docs and public pages | `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Cross-VRF isolation | PDUs, LSPs, redistributed routes, and SRv6 locator snapshots never cross between instances |
| Secret scoping | `isis` key-chain secrets of one instance are delivered and resolved only inside that instance (K-1) |
| Input validation | Named instances validate table ID (`1000..1999`), interface membership (`InterfaceUse.InInstance`), and refuse SRv6 locators before opening circuits |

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
- Under Option B2, `isis`'s `*engine` is already self-contained, so wrapping it in `map[string]*vrfISIS` keeps `loggerPtr`, `metricsPtr`, `eventBusPtr`, `issueQueue`, and `routeInstallPtr` single-process and eliminates any dependency on `4e-1`.
- Because `ze-isis-conf.yang` already uses relative `leafref { path "../../key-chains/name"; }` in `grouping instance-level`, factoring `container isis` into `grouping isis-instance-config` keeps key-chain references automatically scoped per VRF.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Single VRF-aware `isis` process with `map[string]*vrfISIS` | Per-VRF `isis` process copies (`4e-1`, Option A) | Owner ruling 2026-12-25 (`plan/records/ruling-vrf-single-process-protocols.md`); mirrors proven 4a `static` pattern and keeps `*engine` isolation clean |
| Keep `locator-origin` and BGP-LS SRv6 export default-instance-only | Publish per-VRF SRv6 locators | Ze holds SRv6 service SIDs and locators in the default instance only (parent P-11) |

## Known Limitations
- SRv6 locators and `locator-origin` snapshots stay default-instance-only (P-11).
- BFD for IS-IS does not exist yet in Ze and is not added by this spec.
- Graceful VRF drain on instance deletion and hitless `table` ID change belong to Phase 5 (`spec-vrf-5-dynamic.md`).
- Cross-VRF route leaking belongs to Phase 6 (`spec-vrf-6-redistribution.md`).
- VPP data-plane support for named instances waits for `spec-vrf-vpp-advanced.md`.

## RFC Documentation (Scope: protocol)

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| ISO/IEC 10589 / RFC 1195 | Level 1 and Level 2 adjacencies, LSDB, SPF, and IPv4 route installation operate per network instance on that instance's member interfaces and routing table | Narrow/transition/wide `metric-style`, per-level overrides, key-chain authentication, `drain-on-shutdown` | `ni-isis`, `ni-isis-frr` | Existing IS-IS tests |
| RFC 5305 / RFC 5308 | Wide metrics (TLV 22/135) and single-topology IPv6 (TLV 232/236, external X-bit on redistributed routes, no link-local prefixes) operate per network instance and install into the instance's Loc-RIB table | Per-interface `address-family ipv6-unicast` opt-in | `TestISISInstanceSPFUsesOwnLocRIBAndForkedSink`, `ni-isis-frr` | Existing RFC 5305 / RFC 5308 tests |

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
