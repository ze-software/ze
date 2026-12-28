# Spec: vrf-6-redistribution -- Cross-instance route leaking and static next-table

| Field | Value |
|-------|-------|
| Status | in-progress |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 6 adds cross-instance route leaking, Option B2 BGP-to-BGP leaking, kernel table-specific route import, static `next-table`, and `policy route ... then { network-instance }`. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md |
| Phase | 1/7 |
| Handoff | - |
| Updated | 2026-12-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition

- **Verdict:** REWORK
- **Date:** 2026-12-27
- **Checked at:** `8ca8c43ca6`
- **Target verification:** Named targets `internal/component/sysrib/route_view_output.go`, `internal/plugins/fib/vpp/backend.go`, `internal/plugins/kernel/kernel.go`, `internal/plugins/static/locrib.go`, `internal/plugins/policyroute/`, `internal/plugins/networkinstance/`, `internal/component/bgp/plugins/rib/rib_vrf_runtime.go`, and `deploy/kernel/runtime/patches/series` still exist. Prerequisites `spec-vrf-2-route-tables`, `spec-vrf-3-linux-instances`, `spec-vrf-4e-2-bgp-vrf-engine`, `spec-vrf-4f-ospf-in-an-instance`, and `spec-vrf-4g-isis-in-an-instance` are closed; `spec-vrf-4-protocols-and-services.md` is `ready`.
- **Rework causes:** Since the `2026-12-25` skeleton (`29862238e9`), static routes in main and named instances flow through `locrib` -> `sysrib` -> `fib-kernel`/`fib-vpp` (`internal/plugins/static/locrib.go`), intra-instance `redistribute` already occupies `/network/instance/*/redistribute` (`ze-redistribute-conf.yang`), `policyroute` enforces mandatory `accept`/`drop`/`continue` dispositions (`66bd93ea82`), and Option B2 single-process `bgp-rib` (`ribPlugin`) has landed. Reworked from skeleton into full DESIGN.

## Task

Phase 6 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Adds five integrated capabilities across network instances:

1. **Cross-instance EventBus leaking (`network { instance <name> { import { ... } } }` and `network { import { ... } }`):**
   Per-family (`ipv4`, `ipv6`) import blocks sharing one YANG grouping (`grouping instance-import`, container `import` containing list `from` keyed by `instance` of `zt:network-instance-name` with `container ipv4` and `container ipv6` carrying `zt:filter-references` and `leaf final`) so both named instances (`default -> red`, `blue -> red`) and `default` (`red -> default`) import routes cleanly without duplicating `network/instance/*/redistribute` (which remains intra-instance protocol-to-protocol injection). Refuse self-import (`X -> X`) and require at least one family block per `from` entry. Leaked routes flow over explicit table-tagged `redistevents.RouteChangeEntry` payloads carrying `Table` (source instance table ID) and value-typed `NextHopTableID` (`254` = `default`, `1000..1999` = named source table, `0` = inherit owning table on non-leaked intra-table paths; `fib-vpp` maps `254` at its boundary to `fib vpp table-id`, `0` by default). `redistribute-orchestrator` matches incoming `redistevents.RouteChangeBatch` entries with `entry.Table == rule.SourceTable` and `entry.NextHopTableID == 0` (preventing multi-hop transitive EventBus leaks), runs per-family compiled `ribpolicy.Chain`, and installs accepted routes into target `locrib` via `locrib.DefaultTables().Table(targetTable)` when in-process or `routeinstall.NewForTable(ctx, sdkClient, targetTable)` (`internal/core/rib/routeinstall/` `Sink`) when running in a forked subprocess (`ai/doors/system.md`), preserving process-boundary parity (`docs/architecture/forked-route-install.md`). Leaked paths use dedicated non-redistributable `ProtocolID` `"vrf-leak"` keyed by `Instance = (sourceTable << 16) | uint32(origProtocolID)` with `DistanceOverride` (`HasDistanceOverride = true`) carrying the source route's effective administrative distance so leaked routes never collide with native `(Source, Instance = 0)` paths in the target table and rank at true AD. `Path.NextHopTableID = sourceTable` lets `sysrib` resolve next hops via `nhResolvers` (`gatewayTable`) and program `fib-kernel` and `fib-vpp` without topic-prefix subscriptions. Skip EventBus BGP leaking when target instance runs `bgp-rib` Option B2 BGP-to-BGP leaking so a single authoritative path with full BGP attributes wins, and ensure connected-route emissions carry resolvable interface/prefix fields for target `locrib`/`sysrib`.
2. **In-process Option B2 BGP-to-BGP VRF leaking:**
   Under the single-process ruling (`plan/records/ruling-vrf-single-process-protocols.md`), cross-instance BGP-to-BGP leaking runs directly in-memory inside the single VRF-aware `bgp-rib` (`ribPlugin`), projecting matching best paths between per-VRF `RIBManager`s by calling `RouteEntry.Clone()` to share `attrpool.Handle` references with zero attribute-byte copying, attaching `NextHopTableID = sourceMgr.tableNumber()` to target `locrib.Path`, stamping direct-import source provenance so leaked BGP routes preserve full path attributes across VRFs while blocking transitive re-leaking (`default -> red -> blue`), and handling live reload updates/withdrawals with balanced `attrpool.Handle` reference counts.
3. **Kernel routes of other tables (AC-5):**
   Extends `internal/plugins/kernel/` (`InstanceRoutes: true` in `registerKernelSources`, reading `networkinstance.ConfigRoot`) to watch kernel tables of configured instances (`1000..1999`) via `routewatch.OpenTable` alongside `default` (`254`), keying `routeObserver` state (`routes` and `announced`) by `(TableID, Prefix)` and emitting explicit `Table` on every `RouteChangeEntry`. Routes in tables without a configured network instance are ignored, and `import kernel` inside `network instance <name> redistribute` becomes valid.
4. **Static `next-table <instance>` + Ze kernel `lwtunnel` patch (AC-2, AC-3, AC-4):**
   Adds `case next-table` (`leaf next-table` of `zt:network-instance-name`: `default` or any declared instance) under `grouping static-routes` (`internal/plugins/static/yang/ze-static-conf.yang`), allowed in `default` (`static/table/default`) and `network/instance/*/static` and refused in named routing tables (`/routing/table/*/static`, which bypass `locrib` via `unanswered.go`). Lowered through `locrib.Path` (`RouteType = Unicast`, `NextHopTableID = targetTable`, empty gateway/interface) -> `sysrib` (accepts `NextHopTableID != 0` in `routeViewUnicastMissingTarget` and `ecmp.go`, skipping gateway resolution when no gateway/device is set) -> `fib-vpp` (native `FibPath` with `SwIfIndex = ~0`, zero next-hop, `TableID = vppTable(NextHopTableID)`) and `fib-kernel` + Ze Linux v7.4 `lwtunnel` patch (`deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch`, `CONFIG_LWTUNNEL_NEXT_TABLE`, `def_bool y` pinned in `runtime.require`/`runtime.config`). Verify-time validation in `internal/plugins/static/` refuses direct self-loops (`X -> X`) and exact-same-prefix cycles across instances, while accepting overlapping two-way `next-table` routes (e.g. `red` `0.0.0.0/0 -> default`, `default` `10.1.0.0/24 -> red`) protected by per-CPU BH-guarded runtime recursion depth cap (`NEXT_TABLE_MAX_DEPTH = 16` in Linux, dropping cleanly with `-ELOOP`, and VPP's native table-lookup limit) and mandatory non-deferrable bounce-drop tests on both dataplanes. Enrolls `static-next-table` in `kernelcap` (`SourceZeKernelOnly`, no `Degrades`, throwaway-netns behavioral probe) so configuring static `next-table` on a stock kernel refuses startup/validation/reload with `"run Ze on Ze's own kernel (-ze)"`. Includes LNS Surfprotect return-path static `next-table default` in `surfprotect` (`table 1001`, AC-4); full end-to-end stateful NAT return completes in Phase 7 (`spec-vrf-7-firewall-and-conntrack.md`).
5. **`policy route ... then { network-instance <name>; }` (Option (a) of Phase 4 choice C-5):**
   Extends `ze-policyroute-conf.yang` `container then` with `leaf network-instance` (`zt:network-instance-name`) paired with mandatory `accept` or `continue` (mutually exclusive with `table`, `next-hop`, `drop`), keeping `Planes: ["kernel"]` VPP refusal. Steering sets a `fwmark` (`0x50000..0x5FFFF`) and `ip rule` directly pointing to the target instance's kernel table (`254` or `1000..1999`, allocating no extra `2000..2999` table), fixes bare/addressless `when` rule emission so matching instances emit applicable IPv4/IPv6 `ip rule`s cleanly, and documents/enforces Linux v7.4 IPv6 `bandMember` `vrf_process_v6_outbound` mark-retention circling bounds.

## Required Reading

### Architecture Docs
- [x] `ai/doors/system.md` - Platform composition, EventBus boundaries, single-process VRF contract
- [x] `plan/post-release/features/spec-vrf-0-umbrella.md` - Phase 6 leaking, `next-table`, LNS return-path, and C-5(a) scope
- [x] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 single VRF-aware `bgp-rib` ruling
- [x] `docs/architecture/core-design.md` - Zero-copy buffer conventions, EventBus, and `redistevents`
- [x] `docs/architecture/rib/unified-locrib.md` & `docs/architecture/forked-route-install.md` - Per-table `locrib`, `routeinstall.NewForTable`, and `sysrib` forwarding contract
- [x] `docs/architecture/plugin/rib-storage-design.md` - Single-process `ribPlugin`, `RIBManager`, and `attrpool.Handle`
- [x] `docs/architecture/static-routes.md` - Static route YANG, validation, `locrib` lowering, and skipping semantics
- [x] `docs/architecture/policyroute/policy-routing.md` - `ze_pr` marks, `bandMember`/`bandDefault` priorities, and IPv6 VRF circling guard
- [x] `docs/architecture/fib/README.md` & `docs/architecture/fib/fib-vpp-route-ownership.md` - `fib-kernel`, `fib-vpp`, and VPP table ownership
- [x] `docs/architecture/doctor-and-health-checks.md` - `kernelcap` tier and `SourceZeKernelOnly` enforcement
- [x] `docs/architecture/linux-limitations.md` & `docs/architecture/appliance/kernel-profiles.md` - Linux kernel patches and `runtime.require` pinning

### RFC Summaries
- [ ] N/A - local cross-table route leaking, kernel `lwtunnel` lookup redirection, and policy routing.

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | `internal/plugins/networkinstance` | "A plain Go call into another component's package is the classic defect." | agrees | Cross-instance leaking uses `redistevents` and `sysribevents` value types and falls back to `routeinstall.NewForTable` RPC when `locrib.DefaultTables()` is nil in a forked subprocess; BGP-to-BGP attribute sharing stays inside `bgp-rib` |
| `docs/architecture/forked-route-install.md` | The wire carries a name, the engine resolves it | `internal/plugins/redistribute` | "The engine applies each entry to the real Loc-RIB of the route" | agrees | `redistribute-orchestrator` mirrors `static`/`connected`/`ospf`/`isis` by falling back to `routeinstall.NewForTable` per target table |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | `internal/component/bgp/plugins/rib` | "[RFC4271-5-3] [MUST] If a path with an unrecognized transitive optional attribute is accepted and passed to other BGP peers, then the unrecognized transitive optional attribute of that path MUST be passed, along with the path, to other BGP peers with the Partial bit in the Attribute Flags octet set to 1. (§5)" | agrees | Option B2 BGP-to-BGP VRF leaking preserves transitive BGP path attributes zero-copy via `RouteEntry.Clone()` and evaluates per-family `import` chains |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "The token-position rule for" | agrees | Follows existing decision |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | `internal/plugins/networkinstance` | "BGP Egress Peer Engineering" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "should use/store the hash" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A fresh download generates" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "interactive CLI and config" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "uses) are X's configuration." | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "BGP BFD leaves (`strict`," | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "BFD client grammar across" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "session editor (SSH, attached" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "identity (account and origin)." | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "permission, the one typing" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "adopted. In Thomas's words" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The config editor's session" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "itself, on the connection" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "wireguard should allow this" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "is Ze's one named" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Refuse the commit: a deny," | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "keyword, `none`, may stand" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "accepted and blocks nobody:" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "superseded where it refuses" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "named definition a config" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "bare host addresses (each" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "defined empty group alongside" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Keep `address-group` with `cidr`," | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "table’s family is refused" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The longest matching prefix" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Equal-length matches on both" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "A management access change" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Protect the entire `policy`" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Investigate chained set lookups" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "most one membership source" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "address group `url` accepts" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "modifier for the complement" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "applies to `cidr`, `dns`," | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "under the Linux `nf_tables`" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "policy { address-pair-group <name>" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "refused at commit, prefix-only" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "two 2026-12-18 rows above" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "reusable grouping or typedef" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "firewall and policy routing" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Every service that contacts" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "required where Ze initiates" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "built-in server. It contacts" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "follows the source address" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "Completion lists the well-known" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "so better if we" | agrees | Follows existing decision |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/config/redistribute` | "The 2026-12-12 `policy` root" | agrees | Follows existing decision |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | `internal/plugins/redistribute` | "commit compile and therefore" | agrees | Follows existing decision |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/plugins/rib` | "no order between different" | agrees | Follows existing decision |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "daemon running, a command" | agrees | Follows existing decision |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "Ze routing plugin (`bgp`," | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "operator reads (the editor's" | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "groups into one multi-entry" | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "validation hint whose line" | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "deactivated list entry never" | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "stored config, before the" | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "dynamic group holds `password`" | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "run was otherwise admitted" | agrees | Follows existing decision |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/plugins/networkinstance/dataplane.go` | "A duplicate watchdog route," | agrees | Follows existing decision |
| `docs/architecture/cli/command-completion.md` | Design decisions | `internal/plugins/networkinstance/register.go` | ", enumerates the registered" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "configures a feature that" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "A configuration that holds" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "The VPP firewall verifier," | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Every data-plane selector names" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "BGP egress next-hop rewriting" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "rule <name> { when" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Built-in `next-hop:auto`, `next-hop:self`, and" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "an export chain, explicit" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Explicit next-hop addresses in" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Auto-appended trailing `next-hop:auto` applies" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Every automatic filter-chain member" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "always starts. The configuration" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "superseded for the start:" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "2026-11-26 above hold for" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Each plugin registers its" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "a plugin whose `mandatory`" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Keep existing plugin failure" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "The reactor's subscriber of" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "two reactor commands that" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "incomplete BGP peer definition," | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "An accepted configuration commit" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "A firewall term's `source-address`" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "Table-0 MPLS ingress pushes" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "provides the built-in `admin`" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "BGP prefix-list entry may" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "BGP session whose neighbor" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "policy route (`policy route`)" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "two 2026-11-26 and 2026-11-29" | agrees | Follows existing decision |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/config/redistribute/consumer.go` | "default a long-lived stale" | agrees | Follows existing decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/redistribute/accepted_noop_reload_test.go` | "Every engine operation names" | agrees | Follows existing decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/redistribute/accepted_noop_reload_test.go` | "Engine-to-plugin event delivery never" | agrees | Follows existing decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/redistribute/accepted_noop_reload_test.go` | "only an optional dependency" | agrees | Follows existing decision |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/plugins/redistribute/accepted_noop_reload_test.go` | "exception to the 2026-11-23" | agrees | Follows existing decision |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/plugins/rib/aggregate.go` | "resolves next hops against" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "subject and stops; scope," | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "narrow that answer, extend" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "When BGP graceful restart" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "record holding scalar keys" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "'s declared pipes away" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "Interface admin state (`up`/`down`)," | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "stay: they change the" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "Each operational subject owns" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "are standard pipe commands" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | ") fits the terminal" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "Identity-keyed maps no longer" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "`peer` vs `address` field" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "and BGP's path attributes" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "types). The plugin declares" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | ", and each gives" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "after a command's declared" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "different type on another" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "are accepted nowhere and" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "owes no backward compatibility" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "that command's child commands," | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "runs the RIB command." | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "key listing every covering" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "limit family ipv4/unicast .." | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "itself becomes a branch" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "data (the speaker figures" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "others): the speaker header" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "; when it is" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "`peer` field, neither beside" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "offline CLI tables) print" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "still accepts peer selectors," | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "Thomas said (voice-transcribed) “we" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "the peer named `as65001`." | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "selects a configured name" | agrees | Follows existing decision |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/plugins/rib/asn_notation_test.go` | "named commit holds announcements" | agrees | Follows existing decision |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib/fleet_samples.go` | "that changes the certificate" | agrees | Follows existing decision |
| `docs/architecture/fleet-config.md` | Design decisions | `internal/component/bgp/plugins/rib/fleet_samples.go` | "Thomas chose “Allow first" | agrees | Follows existing decision |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib/llgr_refresh_fingerprint_test.go` | "Graceful Restart and Long-Lived" | agrees | Follows existing decision |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib/llgr_refresh_fingerprint_test.go` | "Preserve LLGR_STALE on every" | agrees | Follows existing decision |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/plugins/rib/llgr_refresh_fingerprint_test.go` | "an IBGP neighbour without" | agrees | Follows existing decision |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_commands.go` | "Gate draft-simpson 0x0800 FlowSpec" | agrees | Follows existing decision |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_commands.go` | "A condition-flip rebuild of" | agrees | Follows existing decision |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_flowspec_validation.go` | "exact count, latest reason" | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "start Looking Glass unless" | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "+ session cookie (matching" | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "the same per-user authentication" | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "Enforce each authenticated user's" | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "that presents no credential" | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "The shared-secret authentication mode," | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "public service that needs" | agrees | Follows existing decision |
| `docs/architecture/web-interface.md` | Design decisions | `internal/component/bgp/plugins/rib/rib_pipeline_row.go` | "answers on every listener" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "comment on the same" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "named by its configuration" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "on a participant replaces" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "may address a participant." | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "receive allow-list of message" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "written on the participant" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "does not arbitrate between" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "display shows every registered" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "Keep allowing plaintext gNMI" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "Asked whether those three" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "Route distribution that is" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "carries an explicit `path-information`" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "The dissemination role graph" | agrees | Follows existing decision |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/plugins/rib/ribout_entry.go` | "API config session (REST," | agrees | Follows existing decision |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | `internal/plugins/static/register_interface_use.go` | "Every `policy route` rule" | agrees | Follows existing decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib/sysrib.go` | "Start interfaces first, then" | agrees | Follows existing decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib/sysrib.go` | "Start eligible routing protocols" | agrees | Follows existing decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib/sysrib.go` | "Start configured SSH without" | agrees | Follows existing decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib/sysrib.go` | "Stagger eligible routing protocol" | agrees | Follows existing decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib/sysrib.go` | "The three ordering decisions" | agrees | Follows existing decision |
| `docs/architecture/hub-architecture.md` | Design decisions | `internal/component/sysrib/sysrib.go` | "in the routing configuration" | agrees | Follows existing decision |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel/nexthop_linux.go` | "primary link fails, fib-kernel" | agrees | Follows existing decision |
| `docs/architecture/ospf/ospf-ext-6-ti-lfa.md` | Design decisions | `internal/plugins/fib/kernel/nexthop_linux.go` | "Fast-reroute metrics are split" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "is external, the operator" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "starting the binary directly," | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "process is alive, forwarding" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "crashed or stopped forwarding," | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "One timer: the alive test" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "process is terminal (kill" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "single timer Ze reconnects" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "restart is accepted. Routes" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "systemd configuration: Ze cannot" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "loss declaration. A second," | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "). Inside the reconnect-and-verify" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "deadline and a crash-loop" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "withdrawal Ze keeps retrying" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "itself triggers no withdrawal:" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "the customers have changed" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "always installed with Ze:" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "/usr/bin/vpp is never started" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "version is used everywhere." | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "Every appliance image carries" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "stays, the package follows" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "is post-release. The first" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "spawns the process itself," | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "two questions. Ze controls" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "`ze` program carries Ze's" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "backend. In Thomas's words" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "every other package carry" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "We changed the requirement" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "The time between two tries" | agrees | Follows existing decision |
| `docs/research/vpp-deployment-reference.md` | Design decisions | `internal/plugins/fib/vpp/backend.go` | "a withdrawal for repeated" | agrees | Follows existing decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute/installer.go` | "Static policy groups hold" | agrees | Follows existing decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute/installer.go` | "All firewall tables referencing" | agrees | Follows existing decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute/installer.go` | "Refresh the shared expiry" | agrees | Follows existing decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute/installer.go` | "The 2026-12-13 cross-table row" | agrees | Follows existing decision |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | `internal/plugins/policyroute/installer.go` | "Preserve learned `dynamic` group" | agrees | Follows existing decision |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute/sets.go` | "Replace `firewall domain-group` with" | agrees | Follows existing decision |
| `docs/architecture/address-group-owner.md` | Design decisions | `internal/plugins/policyroute/sets.go` | "for sourced address groups" | agrees | Follows existing decision |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | `internal/component/kernelcap/predicate.go` | "refused. The main session" | agrees | Follows existing decision |

### Design divergence

None. Static routes flow through `locrib` -> `sysrib` prior to Phase 6; this spec follows that unified forwarding path instead of adding direct `static` FIB writers.

## Current Behavior

**Source files read:**
- `internal/plugins/networkinstance/yang/ze-network-instance-conf.yang` & `internal/plugins/networkinstance/validate.go` - `network { instance <name> }` has `table` (`1000..1999`) and `interface`, with no `import` block today.
- `internal/component/config/redistribute/yang/ze-redistribute-conf.yang`, `internal/component/config/loader_redistribute.go`, `internal/plugins/redistribute/register.go`, & `redistribute.go` - `network/instance/*/redistribute` handles intra-instance protocol imports only, enforcing `entry.Table == target.Table` in `handleBatch`; `redistribute-orchestrator` does not set `RunsInProcessOnly` (`register.go`), and `internal/core/rib/locrib/default.go` (`DefaultTables`) returns nil in forked subprocesses.
- `internal/core/rib/locrib/entry.go` & `internal/core/rib/routeinstall/sink.go` - `PathGroup.upsert` keys paths by `(Source, Instance)`, and `routeinstall.NewForTable` provides the process-boundary RPC sink carrying `NextHopTableID` and `DistanceOverride`.
- `internal/core/redistevents/events.go` - `RouteChangeEntry` carries `Table` (`uint32`) and `NextHop` (`netip.Addr`), with no `NextHopTableID` or destination-table targeting.
- `internal/component/bgp/plugins/rib/rib_vrf_runtime.go` & `rib_bestchange.go` - `ribPlugin` holds per-VRF `RIBManager`s sharing one 16-shard `attrpool.Pool`; `electRoute` inserts best paths only into its own `RIBManager`'s `locrib` and `ribevents`/`bgpredist`.
- `internal/plugins/kernel/kernel.go` & `register.go` - `routeObserver.handleRouteEvent` ignores `ev.TableID != networkinstance.DefaultTableID`, `routes`/`announced` key by `netip.Prefix` alone, and `registerKernelSources` omits `InstanceRoutes: true`.
- `internal/plugins/static/yang/ze-static-conf.yang`, `internal/plugins/static/locrib.go`, `internal/component/sysrib/route_view_output.go`, `internal/component/sysrib/route_tables.go`, `internal/plugins/fib/vpp/backend.go`, `internal/plugins/fib/kernel/richroute.go` & `nexthop_linux.go` - `locrib.Path.NextHopTableID`, `rpc.RouteInstallEntry.NextHopTableID`, `sysribevents.BestChangeEntry.NextHopTableID`, `routeViewValidateNextHopTable`, and `fib/vpp` `toFibPath` already carry `NextHopTableID`, while `static` lacks `next-table`, `routeViewUnicastMissingTarget` refuses unicast routes without `NextHop`/`Interface`/`SRv6SID`/`ECMPPaths`, `fib/vpp` `addRichRoute` filters on `namesATarget(r.NextHop, r.Interface)`, and `fib/kernel` lacks `NextHopTableID` and kernel `lwtunnel` encap.
- `internal/plugins/policyroute/yang/ze-policyroute-conf.yang`, `config.go`, `translate.go`, `rules_linux.go` - `container then` supports `accept`/`drop`/`continue`, `table`, `next-hop`, and `tcp-mss`, with no `network-instance` leaf.
- `internal/component/kernelcap/kernelcap.go`, `probe_linux.go`, `probe_srv6_linux.go`, `internal/plugins/fib/kernel/kernelcap_linux.go`, `deploy/kernel/runtime/runtime.require` - compiled-in kernel patch probes run throwaway-netns tests via `SourceZeKernelOnly` and pin `def_bool y` symbols in `runtime.require`.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Wire & `locrib` `NextHopTableID` | `internal/core/rib/locrib/candidate.go`, `pkg/plugin/rpc/types.go`, `internal/component/sysrib/route_view_output.go` | `254` = `default`, `0` = inherit; `sysrib` validates `NextHopTableID` but rejects unicast paths lacking next-hop/device | Reused for leaked routes and static `next-table`; allows `NextHopTableID != 0` as a valid unicast target in `sysrib` |
| Static `next-table` in FIB writers | `internal/plugins/fib/vpp/backend.go`, `internal/plugins/fib/kernel/richroute.go` | `toFibPath` passes `tableID` to VPP `FibPath`; `addRichRoute` skips paths failing `namesATarget`; `fib-kernel` has no `NextHopTableID` | `fib-vpp` emits `FibPath` with `SwIfIndex = ~0` and `TableID = vppTable(NextHopTableID)`; `fib-kernel` encodes `LWTUNNEL_ENCAP_NEXT_TABLE` |
| Ze kernel `lwtunnel` patch | `deploy/kernel/runtime/patches/`, `internal/component/kernelcap/` | Patches `0014`/`0015` exist for seg6; `SourceZeKernelOnly` probes compiled-in kernel features | Adds `0016-lwtunnel-next-table.patch` (`CONFIG_LWTUNNEL_NEXT_TABLE`) + `kernelcap` probe refusing stock kernels when configured |
| Kernel route importer | `internal/plugins/kernel/kernel.go`, `follow.go`, `register.go` | Watches main table only (`DefaultTableID`); keys state by prefix alone | Watches configured instance tables via `routewatch.OpenTable`, keys by `(TableID, Prefix)`, sets `InstanceRoutes: true` |
| Single VRF-aware `bgp-rib` | `internal/component/bgp/plugins/rib/rib_vrf_runtime.go`, `storage/routeentry.go` | Holds all VRF `RIBManager`s sharing `attrpool.Pool`; `RouteEntry.Clone()` shares `attrpool.Handle` refs | Adds in-process BGP-to-BGP VRF leaking via `RouteEntry.Clone()` across `RIBManager`s with target `NextHopTableID` |
| Intra-instance `redistribute` & EventBus | `internal/component/config/redistribute/`, `internal/plugins/redistribute/`, `internal/core/redistevents/` | Handles per-table protocol redistribution (`Table`-matched batches); `network` has no `import` container | Adds `network/instance/*/import` and `network/import` cross-instance EventBus leaking carrying `NextHopTableID`, keyed by `(vrf-leak, sourceTable<<16\|origProto)` in target `locrib` |
| Forked-plugin `routeinstall` sink | `internal/core/rib/routeinstall/sink.go` (`NewForTable`, `InsertForward`), `internal/core/rib/locrib/default.go` | Delivers `locrib.Path` (`NextHopTableID`, `DistanceOverride`) across process boundary when `locrib.DefaultTables()` is nil | Reused as subprocess fallback in `redistribute-orchestrator` beside `locrib.DefaultTables().Table(targetTable)` |
| Policy routing (`policyroute`) | `internal/plugins/policyroute/` | `then` carries `accept`/`drop`/`continue` plus `table`/`next-hop` allocating fwmarks + `ip rule` | Adds `then { network-instance <name>; }` mapped directly to the instance's kernel table (`254` or `1000..1999`) |

## Changed-Wire Census

- **`redistevents.RouteChangeEntry` (`internal/core/redistevents/events.go`):** Adds `NextHopTableID` (`uint32`, value type, zero-initialized on `Clear()`, preserving `sync.Pool` zero-alloc guarantees). Existing intra-table producers leave it `0` (inherit owning `Table`); cross-instance/VRF-leaked consumers preserve or stamp source `Table`.
- **`sysribevents.BestChangeEntry` (`internal/component/sysrib/events/events.go`):** Already carries `NextHopTableID` (`uint32`); unchanged wire layout.
- **`rpc.RouteInstallEntry` / `RouteViewPath` (`pkg/plugin/rpc/types.go`):** Already carries `NextHopTableID` (`uint32`); unchanged wire layout.
- **Linux rtnetlink (`deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch`, `fib/kernel`):** Adds `LWTUNNEL_ENCAP_NEXT_TABLE` encap type and nested attribute `LWT_NEXT_TABLE_ID` (`u32`, `254` or `1000..1999`). Only emitted when static `next-table` is configured; stock kernels refuse startup via `kernelcap` before programming routes.
- **YANG schemas:**
  - `ze-network-instance-conf.yang` (or shared `ze-instance-import-conf.yang` augmenting `/network` and `/network/instance`): adds `container import` holding `list from` (key `instance`) with `container ipv4` and `container ipv6` (`zt:filter-references` + `leaf final`).
  - `ze-static-conf.yang`: adds `case next-table` (`leaf next-table` of `zt:network-instance-name`) to `grouping static-routes` choice `action`.
  - `ze-policyroute-conf.yang`: adds `leaf network-instance` (`type zt:network-instance-name`) to `container then`.

## Risks & Assumptions

- **Kernel build & native execution (`ai/META-DECISIONS-SITUATIONAL.md`):** Kernel compilation follows the host architecture (arm64 on Mac QEMU, native arch on `Rex Claude`), inspecting Linux v7.4's actual `include/uapi/linux/lwtunnel.h`, `net/core/lwtunnel.c`, `net/ipv4/fib_semantics.c`, and `net/ipv6/route.c` before authoring patch `0016`. A cold kernel cache rebuild for patch `0016` runs as its own single `./le` build step outside short test timeouts, and only one heavy `./le` job runs at a time.
- **`Depends: spec-vrf-4-protocols-and-services.md` closure ordering:** `spec-vrf-4-protocols-and-services.md` is `ready` (sibling `4c` finishing). If `./le spec claim` or closure refuses `spec-vrf-6-redistribution.md` while Phase 4 stays open, Phase 6 stops cleanly at `ready` and reports to the coordinator.
- **IPv6 `bandMember` policy routing circle hazard:** As established in `docs/architecture/policyroute/policy-routing.md`, Linux v7.4 retains packet fwmark on VRF outbound (`vrf_process_v6_outbound`), so IPv6 packets steered from a member interface (`bandMember` `100..999` < `l3mdev` `1000`) back into another VRF device hit the kernel mark-retention limit; default-instance policies (`bandDefault` `10000..19999`, e.g. `policy route` -> `surfprotect`) execute after `l3mdev` `1000` and `local` `1001` cleanly for both IPv4 and IPv6.
- **LNS Surfprotect stateful NAT completion:** Phase 6 proves static `next-table default` installation and packet return lookup in `surfprotect` (`table 1001`, AC-4); full stateful conntrack/NAT zone return completes in Phase 7 (`spec-vrf-7-firewall-and-conntrack.md`).
- **Transitive BGP leak prevention:** Option B2 BGP-to-BGP leaking checks direct source provenance so a route leaked into `red` from `default` cannot re-leak from `red` into `blue` unless independently re-originated, preventing control-plane routing loops.

## Wiring Test

Before production implementation begins, Phase 1 adds failing wiring tests proving all entry points are currently unimplemented/refused on HEAD:
1. Config schema & validation wiring tests in `internal/plugins/networkinstance/`, `internal/plugins/static/`, and `internal/plugins/policyroute/` confirming `network instance red import from default`, `static route ... next-table default`, and `policy route ... then network-instance red` fail schema/validation before wiring lands.
2. `sysrib` / `fib-vpp` / `fib-kernel` unit wiring tests confirming a unicast `RouteView` / `RichRoute` carrying `NextHopTableID = 254` with no `NextHop`/`Interface` fails `routeViewUnicastMissingTarget` and `addRichRoute`.

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Route leaked from `default` into `red` via `import { from default { ipv4 { ... } ipv6 { ... } } }` (EventBus and Option B2 BGP-to-BGP) | Carries `NextHopTableID = 254` (`fib-vpp` maps `254` to the VPP table named by `fib vpp table-id`, `0` by default), resolves next hop in `default`, respects per-family (`ipv4`/`ipv6`) `filters` and `final`, shares `attrpool.Handle` zero-copy for BGP-to-BGP with full path attributes preserved, and blocks transitive re-leaking (`default -> red -> blue`) |
| AC-2 | Direct self-loop (`red` `next-table red` or `default` `next-table default`) or exact-same-prefix `next-table` cycle (`red` `10.9.0.0/24 -> blue`, `blue` `10.9.0.0/24 -> red`) | Refused at config load/validate/commit naming the cyclic prefix and instances |
| AC-3 | Overlapping two-way `next-table` (`red` `0.0.0.0/0 -> default`, `default` `10.1.0.0/24 -> red`) | Accepted at config verify; unmatched bouncing packet drops cleanly at runtime recursion depth cap (`NEXT_TABLE_MAX_DEPTH`) on both Ze's patched kernel and VPP with zero panic, soft lockup, or hang; `kernelcap` refuses static `next-table` on stock distro kernels |
| AC-4 | `surfprotect` (`table 1001`) configured with static subscriber prefix `next-table default` | Installs in table `1001` via `locrib` -> `sysrib` -> `fib-kernel`/`fib-vpp` and redirects return lookups to `default` |
| AC-5 | `red` has table `1001` and redistributes `kernel`. Another program installs `10.7.0.0/16` in table `1001` and `main` with distinct next hops, then removes `1001`, and adds `10.8.0.0/16` to unowned table `1050` | `red` receives `10.7.0.0/16` from `1001` and its withdrawal; `default` keeps `main`'s `10.7.0.0/16` throughout; neither sees the other's next hop; `10.8.0.0/16` in `1050` is never imported |
| AC-6 | `policy route p1 interface [ eth0 ] rule r1 then { network-instance red; accept; }` (or `continue;`) | Validates instance reference, emits `fwmark` (`0x50000..0x5FFFF`) + `ip rule` directly targeting `red`'s table (`1001`, or `254` for `default`) for applicable IPv4/IPv6 families, steers matching ingress traffic into `red`'s routing table, and refuses VPP dataplane via `Planes: ["kernel"]` |

### Permitted Survivors

- **End-to-end stateful NAT return in `ni-lns-return`:** Full stateful conntrack-zone survival across `default <-> surfprotect` waits for Phase 7 (`spec-vrf-7-firewall-and-conntrack.md`); Phase 6 proves static `next-table default` installation and stateless return lookup in `surfprotect` (`1001`).
- **IPv6 member-interface `bandMember` policy routing across VRF devices:** On Linux v7.4, packets routed outbound through a VRF master device retain their `fwmark` (`vrf_process_v6_outbound`). Member-interface IPv6 rules with `then { network-instance ...; }` document and test the `bandDefault` (`10000..19999`) clean path and kernel limit on IPv6 member cross-VRF egress.

## End-to-End User Stories

1. **Operator leaks routes between `default` and a tenant VRF (`red`):** Operator writes `network instance red import from default ipv4 ...`, commits cleanly, verifies via `show network instance red rib` that routes carry `NextHopTableID = 254`, and confirms traffic entering `red` reaches destinations behind `default`'s gateway without duplicating attribute bytes in `bgp-rib`.
2. **Operator redistributes kernel-injected routes inside `red`:** An external agent programs `10.7.0.0/16` into kernel table `1001`; `red`'s `redistribute destination bgp import kernel` advertises it in `red` while `default`'s `10.7.0.0/16` stays isolated.
3. **Operator configures `static next-table` and protects against loops:** Exact cycles are rejected before commit; asymmetric overlapping `next-table` routes commit cleanly, forward valid traffic across instances on both VPP and Ze's patched kernel, and drop unroutable bouncing packets at the depth cap instead of hanging the router.
4. **Operator steers ingress traffic into a VRF via `policy route`:** `policy route subscriber-in interface [ eth0 ] rule to-surfprotect then { network-instance surfprotect; accept; }` steers incoming packets directly into `surfprotect`'s table `1001` via a single `fwmark` and `ip rule`.

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestNextTableCycleValidation` | `internal/plugins/static/validate_test.go` | AC-2, AC-3 (self-loop, exact cycle, overlapping allowed) | [x] |
| `TestStaticNextTableLocRIBLowering` | `internal/plugins/static/locrib_test.go` | Static `next-table` sets `NextHopTableID` and default `surfprotect` lowering | [x] |
| `TestSysribUnicastNextHopTableAllowed` | `internal/component/sysrib/route_view_output_test.go` | `routeViewUnicastMissingTarget` accepts `NextHopTableID != 0` without gateway/oif | [x] |
| `TestFIBVPPNextTableFibPath` | `internal/plugins/fib/vpp/backend_test.go` | AC-1, AC-3 (`SwIfIndex = ~0`, `TableID = vppTable(NextHopTableID)`) | [x] |
| `TestFIBKernelNextTableEncapAndCap` | `internal/plugins/fib/kernel/next_table_wiring_linux_test.go` | AC-3 (`LWTUNNEL_ENCAP_NEXT_TABLE` encoding and `kernelcap` probe classification) | [x] |
| `TestKernelImporterNamesInstanceTable` | `internal/plugins/kernel/kernel_test.go` | AC-5 (per-table tracking and unowned table ignore) | [x] |
| `TestCrossInstanceImportPolicyAndTable` | `internal/plugins/redistribute/instance_import_test.go` | AC-1 (`NextHopTableID` stamping, per-family filter/final, loop refusal) | [x] |
| `TestBGPRIBOptionB2LeakZeroCopy` | `internal/component/bgp/plugins/rib/vrf_leak_test.go` | AC-1 (`RouteEntry.Clone()` shared `attrpool.Handle`, transitive-leak prevention) | [x] |
| `TestPolicyRouteNetworkInstance` | `internal/plugins/policyroute/network_instance_test.go` | AC-6 (YANG, table resolution, dual-stack rule, VPP refusal) | [x] |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-leak-isolation` | `test/plugin/ni-leak-isolation.ci` | AC-1 cross-instance IPv4/IPv6 EventBus + BGP leak (`option=needs-linux`) | [x] |
| `ni-kernel-import` | `test/plugin/ni-kernel-import.ci` | AC-5 external kernel routes in `1001` vs `main` vs `1050` (`option=needs-linux`) | [x] |
| `vpp-ni-leak-next-table` | `test/vpp/vpp-ni-leak-next-table.ci` | AC-1, AC-3 cross-instance leak + static `next-table` on VPP | [x] |
| `ni-next-table-bounce-drop` | `test/plugin/ni-next-table-bounce-drop.ci` | AC-3 mandatory non-deferrable bounce-drop on Ze's patched kernel (`option=needs-linux`) | [x] |
| `vpp-next-table-bounce-drop` | `test/vpp/vpp-next-table-bounce-drop.ci` | AC-3 mandatory non-deferrable bounce-drop on VPP | [x] |
| `ni-policy-instance` | `test/plugin/ni-policy-instance.ci` | AC-6 `policy route ... then { network-instance }` steering (`option=needs-linux`) | [x] |
| `ni-surfprotect-next-table` | `test/plugin/ni-surfprotect-next-table.ci` | AC-4 static `next-table default` inside `surfprotect` (`table 1001`) (`option=needs-linux`) | [x] |

## Subsystems changed

- `internal/plugins/networkinstance/`
- `internal/component/config/redistribute/`
- `internal/core/redistevents/`
- `internal/plugins/redistribute/`
- `internal/component/bgp/plugins/rib/`
- `internal/plugins/kernel/`
- `internal/plugins/static/`
- `internal/component/sysrib/`
- `internal/plugins/fib/kernel/`
- `internal/plugins/fib/vpp/`
- `internal/plugins/policyroute/`
- `internal/component/kernelcap/`
- `deploy/kernel/runtime/`

## Integration Checklist

- [x] `network { instance <name> { import ... } }`, `network { import ... }`, `static route ... next-table`, and `policy route ... then network-instance` are registered in YANG, schema order tests, `config`, `doctor`, and optional-provider tests
- [x] `internal/plugins/redistribute` reads `network/instance/*/import` and `network/import` across instance tables, preserves `NextHopTableID`, and leaves intra-instance `redistribute` unchanged
- [x] `bgp-rib` (`ribPlugin`) leaks best paths across VRF `RIBManager`s in-process sharing `attrpool.Handle`s and withdraws cleanly when source route disappears or import rules change on live reload
- [x] `kernel` importer watches configured instance tables via `routewatch.OpenTable` and replays per-table on late-join peers
- [x] `sysrib`, `fib-vpp`, and `fib-kernel` handle `NextHopTableID != 0` with empty next-hop/device on add, replace, withdraw, and restart replay
- [x] `deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch` builds cleanly in Linux v7.4 runtime kernel (`CONFIG_LWTUNNEL_NEXT_TABLE=y` pinned in `runtime.require`) and `kernelcap` blocks `next-table` cleanly on stock kernels

## Documentation Update Checklist

- [x] Update `docs/guide/network-instances.md` (cross-instance `import`, `static next-table`, `kernel` table redistribution, and `policy route ... then network-instance`; remove obsolete `import kernel` refusal note in `docs/guide/redistribution.md`)
- [x] Update `docs/guide/static-routes.md` & `docs/architecture/static-routes.md` (`next-table` action, cycle rules, bounce-drop behavior)
- [x] Update `docs/guide/policy-routing.md` & `docs/architecture/policyroute/policy-routing.md` (`then network-instance` syntax and table resolution)
- [x] Update `docs/architecture/appliance/kernel-profiles.md` & `docs/architecture/linux-limitations.md` (`0016-lwtunnel-next-table.patch` / `CONFIG_LWTUNNEL_NEXT_TABLE`)
- [x] Refresh generated schema/docs via `./le repo update` as needed for new YANG leaves

### Public Pages

- `docs/guide/network-instances.md`
- `docs/guide/redistribution.md`
- `docs/guide/static-routes.md`
- `docs/guide/policy-routing.md`
- `docs/guide/route-policy.md`
- `docs/guide/configuration.md`
- `docs/guide/command-reference.md`
- `docs/architecture/static-routes.md`
- `docs/architecture/policyroute/policy-routing.md`
- `docs/architecture/appliance/kernel-profiles.md`
- `docs/architecture/linux-limitations.md`

## Design presentation

### What changes

Phase 6 adds five coordinated inter-instance features across Ze's control and forwarding planes:
1. Per-family cross-instance route leaking under `network { instance <name> { import { ... } } }` and `network { import { ... } }`, carrying explicit `NextHopTableID` (`254` = `default`, `1000..1999` = named table) over table-tagged `redistevents`.
2. In-process Option B2 BGP-to-BGP VRF leaking inside `bgp-rib` (`ribPlugin`), sharing `attrpool.Handle`s via `RouteEntry.Clone()` with transitive-leak prevention.
3. Multi-table kernel route importing (`AC-5`) in `internal/plugins/kernel/` via `routewatch.OpenTable` keyed by `(TableID, Prefix)`, unlocking `import kernel` in named instances.
4. Static `next-table <instance>` (`AC-2`, `AC-3`, `AC-4`) lowered via `locrib` -> `sysrib` -> `fib-vpp` (`FibPath` with `SwIfIndex = ~0`) and `fib-kernel` + Ze Linux v7.4 `0016-lwtunnel-next-table.patch` (`CONFIG_LWTUNNEL_NEXT_TABLE`, `NEXT_TABLE_MAX_DEPTH = 16`, refused on stock kernels via `kernelcap`).
5. `policy route ... then { network-instance <name>; accept|continue; }` (`AC-6`), binding `fwmark` + `ip rule` directly to the instance's table (`254` or `1000..1999`) on the kernel dataplane.

### Before and after

| Area | Before Phase 6 | After Phase 6 |
|------|----------------|---------------|
| Cross-instance leaking | No `network ... import` block; `redistribute` handles intra-table protocols only (`entry.Table == target.Table`) | `network/instance/*/import` and `network/import` leak routes per family with explicit `NextHopTableID` across tables |
| BGP-to-BGP VRF leaking | `ribPlugin` keeps each `RIBManager` isolated inside `bgp-rib` | Best paths leak directly between VRF `RIBManager`s sharing `attrpool.Handle`s zero-copy with full path attributes and loop provenance |
| Kernel importer (`kernel`) | Watches `DefaultTableID` (`254`) only; `InstanceRoutes` disabled | Watches each configured instance table via `routewatch.OpenTable`; `import kernel` works inside named instances |
| Static `next-table` | `ze-static-conf.yang` has forward/blackhole/reject/local only; `sysrib` and `fib-vpp` reject empty-nhop unicast; `fib-kernel` lacks lwtunnel next-table | `next-table <instance>` validates cycles at verify, installs VPP `FibPath` or Linux `LWTUNNEL_ENCAP_NEXT_TABLE`, drops bounce loops at depth cap, and gates stock kernels |
| `policy route` target | `then` accepts `table`, `next-hop`, or disposition only | `then { network-instance <name>; accept|continue; }` steers directly into the instance's table without allocating `2000..2999` |

### Alternatives set aside

- Reusing `network/instance/*/redistribute` for cross-instance leaking was set aside because `redistribute` already models same-table `destination <proto> { import <src> }`; a separate `grouping instance-import` under `/network/instance` and `/network` avoids overloading intra-instance protocol injection.
- Passing BGP routes between VRFs exclusively via flattened `redistevents` was set aside under Option B2 because flattening drops transitive BGP attributes (`AS_PATH`, communities, MED) and copies attribute bytes instead of sharing `attrpool.Handle`s.
- Emulating `static next-table` on Linux using veth pairs or policy-routing hacks was set aside per owner ruling C-1 (`spec-vrf-3-linux-instances.md`), which deferred Linux `next-table` specifically to Ze's `lwtunnel` kernel patch in Phase 6.

### Documents departed from

none

### Choices for Thomas

None. All cross-cutting architectural choices follow existing owner rulings (`spec-vrf-0-umbrella.md`, `spec-vrf-2-route-tables` C-1..C-4, `spec-vrf-3-linux-instances.md` C-1 kernel patch deferral, `ruling-vrf-single-process-protocols.md` Option B2, and `spec-vrf-4-protocols-and-services.md` C-5(a) policy route move).

### Design summary

Phase 6 completes VRF inter-instance reachability on top of the per-table `locrib`/`sysrib`/`bgp-rib` foundation without duplicating intra-instance `redistribute` blocks or copying BGP attributes across processes:
- **Control-plane leaking:** `network/instance/*/import` (and `network/import` for `default`) drives per-family EventBus leaking over table-tagged `redistevents` carrying `NextHopTableID`, while `bgp-rib` handles BGP-to-BGP VRF leaking directly in-memory via `RouteEntry.Clone()` sharing `attrpool.Handle`s with transitive-leak prevention.
- **External kernel tables & policy steering:** `kernel` observes configured instance tables `1000..1999` independently alongside `main`, and `policy route ... then { network-instance <name>; accept|continue; }` steers ingress packets directly into the named instance's kernel table.
- **Static `next-table` & loop protection:** Static `next-table <instance>` enforces compile/commit cycle checks (refusing self-loops and exact-prefix cycles while permitting asymmetric overlapping entries) and lowers uniformly through `locrib` -> `sysrib` -> `fib-vpp` (`FibPath` with `SwIfIndex = ~0`) and `fib-kernel` (`0016-lwtunnel-next-table.patch` `CONFIG_LWTUNNEL_NEXT_TABLE` with runtime recursion depth cap `NEXT_TABLE_MAX_DEPTH = 16`), gated by `kernelcap` on stock kernels and verified by mandatory bounce-drop tests on both dataplanes.

## Implementation Steps

### Phase 1: Wiring & Schema Entry Points (MANDATORY FIRST)
- **Step 1.1:** Add failing wiring tests in `internal/plugins/networkinstance/`, `internal/plugins/static/`, `internal/plugins/policyroute/`, `internal/component/sysrib/`, `internal/plugins/fib/vpp/`, and `internal/plugins/fib/kernel/` verifying the unimplemented entry points fail before wiring lands.
- **Step 1.2:** Add YANG definitions (`ze-network-instance-conf.yang` / `ze-instance-import-conf.yang` `container import`, `ze-static-conf.yang` `case next-table`, `ze-policyroute-conf.yang` `leaf network-instance`), wire schema order & optional-provider tests, and run `./le repo update`.

### Phase 2: Static `next-table`, `sysrib`, and `fib-vpp`
- **Step 2.1:** Implement `static` `next-table` parsing, verify-time graph cycle checks (refusing self-loops and exact-same-prefix cycles, permitting overlapping prefixes), and `locrib.Path.NextHopTableID` lowering in `internal/plugins/static/`.
- **Step 2.2:** Update `internal/component/sysrib/` (`routeViewUnicastMissingTarget` in `route_view_output.go`, `ecmp.go`, `fibimport.go`, and recursive next-hop resolution guards) so unicast `NextHopTableID != 0` routes without `NextHop`/`Interface` validate and propagate cleanly.
- **Step 2.3:** Update `internal/plugins/fib/vpp/` (`addRichRoute`, `hasRichFields`, `toFibPath` mapping `254` -> `fib vpp table-id`, `SwIfIndex = ~0`, `TableID = targetVPPTable`) and verify `vpp-ni-leak-next-table` + `vpp-next-table-bounce-drop` on real VPP (`Rex Claude`).

### Phase 3: Ze Linux Kernel `lwtunnel` Patch, `fib-kernel`, & `kernelcap`
- **Step 3.1:** Author `deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch` (`CONFIG_LWTUNNEL_NEXT_TABLE`, `LWTUNNEL_ENCAP_NEXT_TABLE`, `LWT_NEXT_TABLE_ID`, IPv4/IPv6 input/output lookup redirection, `NEXT_TABLE_MAX_DEPTH = 16` bounce-drop guard), add to `series`, pin `CONFIG_LWTUNNEL_NEXT_TABLE` in `deploy/kernel/runtime/runtime.require` and `runtime.config`, and verify kernel build & `TestEveryRuntimeConfigSymbolIsAssertedOrAcknowledged`.
- **Step 3.2:** Add `NextHopTableID` + `LWTUNNEL_ENCAP_NEXT_TABLE` encoding in `internal/plugins/fib/kernel/` (`richroute.go`, `nexthop_linux.go`) and enroll `static-next-table` in `internal/component/kernelcap/` (`SourceZeKernelOnly`, no `Degrades`, throwaway-netns behavioral probe) refusing stock distro kernels when `static next-table` is configured.
- **Step 3.3:** Add unit tests plus `test/plugin/ni-next-table-bounce-drop.ci` and `test/plugin/ni-surfprotect-next-table.ci` and prove green on Ze's patched QEMU kernel (`Rex Claude` and/or local QEMU).

### Phase 4: Kernel Table Import (AC-5) & Cross-Instance EventBus Leaking (AC-1)
- **Step 4.1:** Add `NextHopTableID` (`uint32`) to `redistevents.RouteChangeEntry` (`internal/core/redistevents/`).
- **Step 4.2:** Update `internal/plugins/kernel/` (`register.go` `InstanceRoutes: true` and `networkinstance.ConfigRoot`, `follow.go` multi-table `routewatch.OpenTable` subscriptions, `kernel.go` `(TableID, Prefix)`-keyed `routeObserver` and table-tagged emissions) + `internal/component/config/loader_redistribute.go` so `import kernel` works inside named instances and `ni-kernel-import.ci` passes.
- **Step 4.3:** Implement `network/instance/*/import` and `network/import` extraction, validation (self-import refusal, filter/final compilation), and cross-instance EventBus leaking + live-reload held-state synchronization in `internal/plugins/redistribute/` and `internal/component/config/redistribute/`, preserving `NextHopTableID` for `locrib`.

### Phase 5: In-Process Option B2 BGP-to-BGP VRF Leaking
- **Step 5.1:** Extend `internal/component/bgp/plugins/rib/` (`rib_vrf_runtime.go`, `rib_bestchange.go`, storage provenance) to project matching BGP best paths across `RIBManager`s via `RouteEntry.Clone()` sharing `attrpool.Handle`s zero-copy, tagging target `locrib.Path.NextHopTableID = sourceMgr.tableNumber()`, applying per-family `import` chains, handling live config reloads/withdrawals, and blocking transitive re-leaking.
- **Step 5.2:** Add `vrf_leak_test.go` and `test/plugin/ni-leak-isolation.ci` proving BGP path-attribute preservation, zero attribute copy, and per-VRF isolation on Linux and VPP.

### Phase 6: `policy route ... then { network-instance <name>; }`
- **Step 6.1:** Update `internal/plugins/policyroute/` (`config.go`, `placement.go`, `translate.go`, `verify_risk.go`, `hold.go`, `rules_linux.go`) to validate `then network-instance`, resolve target instance table (`254` or `1000..1999`) directly without `2000..2999` table allocation, emit `ip rule`s for IPv4/IPv6 when `when` omits address family, keep VPP refusal (`Planes: ["kernel"]`), and enforce IPv6 VRF-mark circling guards.
- **Step 6.2:** Add `network_instance_test.go` and `test/plugin/ni-policy-instance.ci` proving traffic steering on Linux.

### Phase 7: Documentation, Full Verification, & Cleanup
- **Step 7.1:** Update owned documentation pages under `docs/guide/` and `docs/architecture/`.
- **Step 7.2:** Re-run all new and affected unit tests and `.ci` suites across Mac, Linux QEMU (Ze patched v7.4 kernel), and VPP (`Rex Claude`), ensuring zero regressions and all checklists satisfied before `/ze-close`.

## Critical Review Checklist

- [x] Every changed `redistevents.RouteChangeEntry` / `sysribevents.BestChangeEntry` field is value-typed with zero per-event heap allocations
- [x] `attrpool.Handle` reference counts stay balanced across BGP-to-BGP VRF leak adds, replacements, withdrawals, and reload cleanups
- [x] Transitive BGP leak loops and static `next-table` exact-prefix / self cycles are prevented, and overlapping `next-table` bounce packets drop deterministically on both kernel and VPP
- [x] `kernelcap` cleanly refuses static `next-table` on stock distro kernels without false-refusing configs that do not use `next-table`

## Deliverables Checklist

- [x] Cross-instance EventBus leaking (`network/instance/*/import`, `network/import`) with per-family filters and explicit `NextHopTableID`
- [x] In-process Option B2 BGP-to-BGP VRF leaking inside `bgp-rib` sharing `attrpool.Handle`s zero-copy
- [x] Kernel routes of instance tables imported independently (`AC-5`)
- [x] Static `next-table` validation, `locrib`/`sysrib`/`fib-vpp`/`fib-kernel` lowering, `0016-lwtunnel-next-table.patch`, `kernelcap` gate, and `surfprotect` return route (`AC-2`, `AC-3`, `AC-4`)
- [x] `policy route ... then { network-instance <name>; }` (`AC-6`)
- [x] Unit tests and `.ci` functional tests (`ni-leak-isolation`, `ni-kernel-import`, `ni-next-table-bounce-drop`, `vpp-ni-leak-next-table`, `vpp-next-table-bounce-drop`, `ni-policy-instance`, `ni-surfprotect-next-table`) green

## Security Review Checklist

- [x] `ze-network-instance-conf.yang` / `import` and `policyroute` validate instance names against `zt:network-instance-name`, refusing spoofed/nonexistent tables and cross-VRF leakage when no `import` rule permits it
- [x] `0016-lwtunnel-next-table.patch` validates target `fib_table` existence/range, disables BH/enforces `NEXT_TABLE_MAX_DEPTH` recursion bound safely on untrusted packet floods, and drops packets without leaking kernel stack or skb references
- [x] BGP-to-BGP leaking stamps source provenance and checks per-family import policy before exposing routes into another VRF's Loc-RIB

## Implementation Summary

### What Was Implemented
- Cross-instance route leaking under `network { import { from <instance> { ipv4|ipv6 ... } } }` and `network { instance <name> { import ... } }` (`ze-instance-import-conf.yang`, `internal/component/config/redistribute/instance_import.go`, `internal/plugins/redistribute/instance_import.go`), propagating `redistevents.RouteChangeEntry.NextHopTableID` and installing via `locrib.DefaultTables().Table(targetTable)` or `routeinstall.NewForTable` fallback with non-redistributable `"vrf-leak"` paths (`Instance = (sourceTable << 16) | uint32(origProto)`).
- In-process Option B2 BGP-to-BGP VRF leaking inside `bgp-rib` (`internal/component/bgp/plugins/rib/rib_leak.go`), projecting best paths across VRF `RIBManager`s via `RouteEntry.Clone()` zero-copy `attrpool.Handle` sharing with `leakedStoreOwner` transitive-leak suppression and per-family `ribpolicy.Chain` evaluation.
- Multi-table kernel route importing (`internal/plugins/kernel/register.go` `InstanceRoutes: true`, `follow.go` `routewatch.OpenTable`, `kernel.go` `(TableID, Prefix)` observer keying).
- Static `next-table <instance>` (`internal/plugins/static/validate.go` `resolveAndValidateNextTables`, `locrib.go`), `sysrib` (`routeViewUnicastMissingTarget`), `fib-vpp` (`backend.go` `SwIfIndex = ~0`, `TableID = vppTable(NextHopTableID)`), `fib-kernel` (`nexthop_linux.go` `LWTUNNEL_ENCAP_NEXT_TABLE`), Ze kernel patch `deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch` (`CONFIG_LWTUNNEL_NEXT_TABLE=y`, `NEXT_TABLE_MAX_DEPTH = 16`), and `kernelcap` probe (`internal/component/kernelcap/probe_next_table_linux.go`).
- Policy routing into an instance (`internal/plugins/policyroute/placement.go` `resolveNetworkInstanceTable`, `translate.go`, `rules_linux.go`, `Planes: ["kernel"]`).
- Commits landed on `main`: `ef56d16ff3`, `5c83a4c38b`, `2da7c6a23a`, `8e32cb9e3b`; closure Commit A adds `test/plugin/ni-leak-isolation.ci`, `website/changes/fragments/vrf-6-redistribution.md`, and documentation/feature/comparison repairs.

### Bugs Found/Fixed
- Fixed Linux `kernelcap` probe handling (`5c83a4c38b`) for `policyroute` next-table gating and added `test/plugin/ni-kernel-import.ci`.
- Asserted clean `ze-fib-vpp` removal on VPP default-route teardown (`2da7c6a23a` / `TestVPPNextTableAndLeakDeployment`).
- Resolved all added-line `golangci-lint` findings (`8e32cb9e3b`, `compile=OK (51 packages)`, `lint=OK (9 packages)`).
- Fixed stale documentation/feature/comparison claims during `/ze-close` Step 4 across `docs/guide/static-routes.md`, `docs/guide/route-policy.md`, `docs/architecture/config/syntax.md`, `features/network-instance.md`, `features/static-routes.md`, `features/policy-routing.md`, `features/kernel-routes.md`, `website/compare/nos.md`, `website/compare/nos/routing.md`, `website/compare/bgp.md`, `website/data/comparisons/bgp.json`, and `website/data/comparisons/nos.json`.

### Documentation Updates
- `ef56d16ff3` updated `docs/guide/redistribution.md`, `docs/guide/policy-routing.md`, `docs/guide/static-routes.md`, `docs/architecture/static-routes.md`, `docs/architecture/policyroute/policy-routing.md`, `docs/architecture/appliance/kernel-profiles.md`, `docs/architecture/linux-limitations.md`, `docs/architecture/core-design.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/rib/unified-locrib.md`, `docs/architecture/plugin/rib-storage-design.md`, and `features/kernel-routes.md`.
- Closure Commit A updated `docs/guide/static-routes.md`, `docs/guide/route-policy.md`, `docs/architecture/config/syntax.md`, `features/network-instance.md` (`ExtractInstanceImportRules`, `leakManager.applyBatch`, `ribPlugin.projectLeakChange`, `resolveAndValidateNextTables`, `NextTable`, `resolveNetworkInstanceTable`), `features/static-routes.md` (`resolveAndValidateNextTables`), `features/policy-routing.md` (`resolveNetworkInstanceTable`), `features/kernel-routes.md`, `website/compare/nos.md`, `website/compare/nos/routing.md`, `website/compare/bgp.md`, `website/data/comparisons/bgp.json`, and `website/data/comparisons/nos.json`.
- `./le doc check all`: zero issues in any `vrf-6` document, `docs/features.md` table build, or source anchor (pre-existing concurrent working-tree issues in `docs/guide/dataplane-features.md` and `cmd/ze/help_command.go` are outside `vrf-6`).
- Public pages (`website/changes/fragments/vrf-6-redistribution.md`): `pages: docs/guide/redistribution.md, docs/guide/static-routes.md, docs/guide/policy-routing.md, docs/guide/route-policy.md`; `compare: website/compare/nos.md, website/compare/nos/routing.md, website/compare/bgp.md, website/compare/bgp/policy.md`; `checked: docs/guide/network-instances.md, docs/guide/vpp.md, website/faq/faq.md, website/labs/vpp-dataplane/index.html, website/use-cases/site-to-site-vpn/index.md, website/use-cases/transit-edge-rpki/index.md`.
- Wiki pages left behind until next wiki sync (`./le doc pages list` blocked in sandbox on `../wiki/.git`; inspected `features/` + `docs/` directly): `Network instances`, `Static routes`, `Policy routing`, `Route Filters and Redistribution`, `Comparison`.

### Deviations from Plan
- EventBus leaking was refined into `internal/plugins/redistribute/instance_import.go` (`leakManager`) with build-tagged `register_bgp.go` / `register_nobgp.go` so non-BGP builds never import `bgp/plugins/rib` (`AC-1` preserves EventBus leaking for non-BGP builds and BGP-to-BGP Option B2 when `bgp-rib` is compiled in).
- Wiring negative tests live in dedicated `*_next_table_wiring_test.go` / `network_instance_wiring_test.go` files across `static`, `sysrib`, `fib/vpp`, `fib/kernel`, `redistribute`, and `policyroute`.
- Kernel `fib` unit tests for `next-table` encap and `kernelcap` error wrapping live in `internal/plugins/fib/kernel/next_table_wiring_linux_test.go` (`TestNextTableEncapRoundtripAndEquality`, `TestFIBKernelNextTableBuildRichRoute`, `TestNextTableInstallEOPNOTSUPPWrapsOperatorError`) alongside `internal/component/kernelcap/probe_next_table_linux_test.go`.

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| approach | `ef56d16ff3` updated `docs/guide/` and `docs/architecture/` files but left stale "not implemented/not imported yet" claims in `docs/guide/static-routes.md`, `docs/architecture/config/syntax.md`, `docs/guide/route-policy.md`, `features/{network-instance,static-routes,policy-routing}.md`, `website/compare/{nos.md,nos/routing.md,bgp.md}`, and `website/data/comparisons/{bgp,nos}.json` | Closing a spec that adds user-visible cross-VRF leaking, `next-table`, and `policy route ... network-instance` requires updating feature declarations, config syntax reference, route-policy attachment docs, and router comparisons alongside the guides | `/ze-close` Step 4 grep + review of `docs/`, `features/`, and `website/compare/` | Updated all listed files and added `website/changes/fragments/vrf-6-redistribution.md` in closure Commit A |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| Cross-instance EventBus leaking (`network/import`, `network/instance/*/import`) | Done | `internal/component/config/redistribute/instance_import.go` (`ExtractInstanceImportRules`), `internal/plugins/redistribute/instance_import.go` (`leakManager.applyBatch`) | Value-typed `NextHopTableID`, `"vrf-leak"` `ProtocolID`, `routeinstall.NewForTable` fallback |
| In-process Option B2 BGP-to-BGP VRF leaking zero-copy | Done | `internal/component/bgp/plugins/rib/rib_leak.go` (`RIBManager.applyLeakToTarget`, `ribPlugin.projectLeakChange`) | `RouteEntry.Clone()` shares `attrpool.Handle`; `leakedStoreOwner` blocks transitive loops |
| Kernel routes of other instance tables (`AC-5`) | Done | `internal/plugins/kernel/register.go` (`registerKernelSources`), `kernel.go`, `follow.go` | `InstanceRoutes: true`, `routewatch.OpenTable`, `(TableID, Prefix)` keying |
| Static `next-table <instance>` + `0016-lwtunnel-next-table.patch` (`AC-2`, `AC-3`, `AC-4`) | Done | `internal/plugins/static/validate.go` (`resolveAndValidateNextTables`), `internal/component/sysrib/route_view_output.go` (`routeViewUnicastMissingTarget`), `internal/plugins/fib/vpp/backend.go` (`addRichRoute`), `internal/plugins/fib/kernel/nexthop_linux.go`, `internal/component/kernelcap/probe_next_table_linux.go` (`NextTable`), `deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch` | Cycle refusal, `fib-vpp` `SwIfIndex = ~0`, Linux `NEXT_TABLE_MAX_DEPTH = 16`, `kernelcap` probe |
| `policy route ... then { network-instance <name>; }` (`AC-6`) | Done | `internal/plugins/policyroute/placement.go` (`resolveNetworkInstanceTable`), `translate.go`, `rules_linux.go` | Direct target table (`254` or `1000..1999`), `Planes: ["kernel"]` |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Done | `TestCrossInstanceImportPolicyAndTable`, `TestCrossInstanceImportForkedFallbackAndReplay`, `TestBGPRIBOptionB2LeakZeroCopy` (`TestVRFLeak*`), `test/plugin/ni-leak-isolation.ci`, `test/vpp/vpp-ni-leak-next-table.ci`, `TestVPPNextTableAndLeakDeployment` | Confirmed on Mac unit tests, Linux `Rex Claude`, live VPP v26.06, and 2/2 Linux QEMU |
| AC-2 | Done | `TestNextTableCycleValidation`, `TestPolicyRouteNetworkInstance` | Self-loops and exact-same-prefix cycles refused |
| AC-3 | Done | `TestNextTableEncapRoundtripAndEquality`, `TestFIBKernelNextTableBuildRichRoute`, `TestNextTableInstallEOPNOTSUPPWrapsOperatorError`, `TestVPPNextTableAndLeakDeployment`, `test/plugin/ni-next-table-bounce-drop.ci`, `test/vpp/vpp-next-table-bounce-drop.ci` | Bounded `NEXT_TABLE_MAX_DEPTH = 16` + VPP lookup-drop verified |
| AC-4 | Done | `TestStaticNextTableLocRIBLowering`, `test/plugin/ni-surfprotect-next-table.ci` | Static `next-table default` in `surfprotect` (`1001`) |
| AC-5 | Done | `TestKernelImporterNamesInstanceTable`, `test/plugin/ni-kernel-import.ci` | `1001` vs `main` isolated, `1050` ignored |
| AC-6 | Done | `TestPolicyRouteNetworkInstance`, `test/plugin/ni-policy-instance.ci` | Kernel `fwmark` + `ip rule` directly targeting instance table |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| `TestNextTableCycleValidation` | Done | `internal/plugins/static/validate_test.go`, `TestNextTableCycleValidation()` | Pass on Mac unit suite |
| `TestStaticNextTableLocRIBLowering` | Done | `internal/plugins/static/locrib_test.go`, `TestStaticNextTableLocRIBLowering()` | Pass on Mac unit suite |
| `TestSysribUnicastNextHopTableAllowed` | Done | `internal/component/sysrib/route_view_output_test.go`, `TestSysribUnicastNextHopTableAllowed()` | Pass on Mac unit suite |
| `TestFIBVPPNextTableFibPath` | Done | `internal/plugins/fib/vpp/backend_test.go`, `TestFIBVPPNextTableFibPath()` | Pass on Mac & Linux `Rex Claude` |
| `TestFIBKernelNextTableEncapAndCap` | Done | `internal/plugins/fib/kernel/next_table_wiring_linux_test.go`, `TestNextTableEncapRoundtripAndEquality()` | Pass on Mac & Linux `Rex Claude` |
| `TestKernelImporterNamesInstanceTable` | Done | `internal/plugins/kernel/kernel_test.go`, `TestKernelImporterNamesInstanceTable()` | Pass on Mac unit suite |
| `TestCrossInstanceImportPolicyAndTable` | Done | `internal/plugins/redistribute/instance_import_test.go`, `TestCrossInstanceImportPolicyAndTable()` | Pass on Mac unit suite |
| `TestBGPRIBOptionB2LeakZeroCopy` | Done | `internal/component/bgp/plugins/rib/vrf_leak_test.go`, `TestVRFLeakZeroCopyAndLocRIBNextHopTableID()` | Pass on Mac & Linux `Rex Claude` |
| `TestPolicyRouteNetworkInstance` | Done | `internal/plugins/policyroute/network_instance_test.go`, `TestPolicyRouteNetworkInstance()` | Pass on Mac & Linux `Rex Claude` |
| 7 `.ci` functional tests (`ni-leak-isolation`, `ni-kernel-import`, `vpp-ni-leak-next-table`, `ni-next-table-bounce-drop`, `vpp-next-table-bounce-drop`, `ni-policy-instance`, `ni-surfprotect-next-table`) | Done | `test/plugin/`, `test/vpp/` | All 7/7 passed 2/2 consecutive runs in Linux QEMU (`7.4.0-ze`) |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| All 13 declared subsystems + `deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch` | Done | Landed across `ef56d16ff3..8e32cb9e3b`; `test/plugin/ni-leak-isolation.ci` + docs/fragment added in closure Commit A |

### Audit Summary
- **Total items:** 21
- **Done:** 21
- **Partial:** 0
- **Skipped:** 0
- **Changed:** 0

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| Cross-instance EventBus + Option B2 BGP leaking (`AC-1`) | Unit + Functional + Live VPP | `TestVRFLeak*` pass (`322.437s` on `Rex Claude`, `163.882s` Mac post-`8e32cb9e3b`); `test/plugin/ni-leak-isolation.ci` 2/2 PASS (`4.6s`, `6.4s`); `TestVPPNextTableAndLeakDeployment` PASS (`11.46s`) showing leaked `10.32.0.0/24` (`NextHopTableID=254 -> VPP table 0`) |
| Instance kernel table import (`AC-5`) | Unit + Functional | `TestKernelImporterNamesInstanceTable` pass; `test/plugin/ni-kernel-import.ci` 2/2 PASS (`3.6s`, `3.4s` in QEMU) proving `1001` vs `main` isolation and `1050` ignored |
| Static `next-table` + loop protection + `kernelcap` (`AC-2`, `AC-3`, `AC-4`) | Unit + Functional + Live VPP | `TestNextTableCycleValidation` + `TestVPPNextTableAndLeakDeployment` (`11.46s`, bounded `lookup-ip4-dst` -> `ip4-drop` -> `drop`, zero packets to `pg0`, clean `delRichRoute`); `test/vpp/vpp-ni-leak-next-table.ci` 2/2 (`9.0s`, `9.1s`), `test/vpp/vpp-next-table-bounce-drop.ci` 2/2 (`5.6s`, `5.8s`), `test/plugin/ni-next-table-bounce-drop.ci` 2/2 (`5.9s`, `7.0s`), `test/plugin/ni-surfprotect-next-table.ci` 2/2 (`4.6s`, `12.4s`) |
| `policy route ... then network-instance` (`AC-6`) | Unit + Functional | `TestPolicyRouteNetworkInstance` pass (`37.073s` on `Rex Claude`); `test/plugin/ni-policy-instance.ci` 2/2 PASS (`7.2s`, `8.0s`) |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| End-to-end stateful LNS Surfprotect NAT / conntrack zone return | Conntrack zones and `when { input/output-network-instance }` belong to Phase 7 firewall/conntrack; Phase 6 delivers static `next-table default` return routing | `plan/post-release/features/spec-vrf-7-firewall-and-conntrack.md` |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | `tmp/review/vrf-6-redistribution-7ac6227b-0a8b-4039-926e-a224b10d7773.md` (`./le spec review record`) |
| `./le spec review check` | clean (`review_gate: OK (113 code files, clean, hashes match)`) |
| Rounds | 1 |
| Reviewer lenses used | logic+wiring, security+edge-cases, design-documents, documentation, go-style, feature risk area |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| doc-1 | ISSUE | Stale pre-Phase-6 claims ("not implemented/not imported yet") and missing `.ci`/source coverage across feature files, `syntax.md`, `route-policy.md`, `static-routes.md`, `website/compare/*`, and `website/data/comparisons/*` | `docs/guide/static-routes.md`, `docs/guide/route-policy.md`, `docs/architecture/config/syntax.md`, `features/{network-instance,static-routes,policy-routing,kernel-routes}.md`, `website/compare/{nos.md,nos/routing.md,bgp.md}`, `website/data/comparisons/{bgp,nos}.json` | Updated all listed files and added `website/changes/fragments/vrf-6-redistribution.md` before Run 1 gate; product Go/C/YANG code had 0 BLOCKER and 0 ISSUE (1 minor defensive NOTE in `internal/plugins/fib/vpp/backend.go` `namesRichTarget`: safe in production via `lookupTableOf` mapping `0 -> own`) |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| All 32 Phase 6 added files (`ef56d16ff3..8e32cb9e3b`) + `test/plugin/ni-leak-isolation.ci` + `website/changes/fragments/vrf-6-redistribution.md` | Yes | `ls -la`: `0016-lwtunnel-next-table.patch` (`19448B`), `rib_leak.go` (`28257B`), `vrf_leak_test.go` (`32684B`), `ze-instance-import-conf.yang` (`3244B`), `probe_next_table_linux.go` (`6196B`), `instance_import.go` (`12674B`), `validate.go` (`7156B`), `ni-leak-isolation.ci` (`10848B`), `vrf-6-redistribution.md` (`2984B`) |

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | Cross-instance `import` + Option B2 zero-copy BGP-to-BGP leak | `git grep`: `internal/component/config/redistribute/instance_import.go` (`ExtractInstanceImportRules`), `internal/plugins/redistribute/instance_import.go` (`applyBatch`), `internal/component/bgp/plugins/rib/rib_leak.go` (`applyLeakToTarget`, `projectLeakChange`); `vrf_leak_test.go` + `test/plugin/ni-leak-isolation.ci` 2/2 PASS (`4.6s`, `6.4s`) |
| AC-2 | Static `next-table` cycle refusal | `git grep`: `internal/plugins/static/validate.go` (`resolveAndValidateNextTables`, `detectNextTableCycle`); `TestNextTableCycleValidation` (`validate_test.go`) PASS |
| AC-3 | `next-table` kernel patch + depth cap + `kernelcap` + VPP `FibPath` | `git grep`: `deploy/kernel/runtime/patches/0016-lwtunnel-next-table.patch` (`LWTUNNEL_ENCAP_NEXT_TABLE`, `NEXT_TABLE_MAX_DEPTH`), `internal/component/kernelcap/probe_next_table_linux.go` (`NextTable`); `ni-next-table-bounce-drop.ci` 2/2 (`5.9s`, `7.0s`), `vpp-next-table-bounce-drop.ci` 2/2 (`5.6s`, `5.8s`), `TestVPPNextTableAndLeakDeployment` PASS (`11.46s`) |
| AC-4 | `surfprotect` return `next-table default` | `git grep`: `internal/plugins/static/locrib_test.go` (`TestStaticNextTableLocRIBLowering`); `ni-surfprotect-next-table.ci` 2/2 PASS (`4.6s`, `12.4s`) |
| AC-5 | Kernel instance table import isolated from `main` / unowned `1050` | `git grep`: `internal/plugins/kernel/register.go` (`InstanceRoutes`), `kernel_test.go` (`TestKernelImporterNamesInstanceTable`); `ni-kernel-import.ci` 2/2 PASS (`3.6s`, `3.4s`) |
| AC-6 | `policy route ... then network-instance` | `git grep`: `internal/plugins/policyroute/placement.go` (`resolveNetworkInstanceTable`), `network_instance_test.go`; `ni-policy-instance.ci` 2/2 PASS (`7.2s`, `8.0s`) |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| `network instance ... import from ...` -> `redistribute` + `bgp-rib` -> `locrib` -> `sysrib` -> `fib-kernel`/`fib-vpp` | `test/plugin/ni-leak-isolation.ci`, `test/vpp/vpp-ni-leak-next-table.ci` | Read `.ci` files in full; both exercise config load, leaking, VRF isolation, and dataplane forwarding; 2/2 QEMU PASS |
| `static route ... next-table` -> `kernelcap` -> `fib-kernel`/`fib-vpp` | `test/plugin/ni-next-table-bounce-drop.ci`, `test/vpp/vpp-next-table-bounce-drop.ci`, `test/plugin/ni-surfprotect-next-table.ci` | Read `.ci` files in full; verify bounce drop and `surfprotect` return route in `1001`; 2/2 QEMU PASS |
| `redistribute destination bgp import kernel` in VRF -> `kernel` `routewatch.OpenTable` | `test/plugin/ni-kernel-import.ci` | Read `.ci` file in full; verifies `1001` vs `main` isolation and `1050` ignore; 2/2 QEMU PASS |
| `policy route ... then network-instance` -> `fwmark` + `ip rule` | `test/plugin/ni-policy-instance.ci` | Read `.ci` file in full; verifies direct instance table steering; 2/2 QEMU PASS |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| Risk-1 (Kernel build & native execution) | validated | `0016-lwtunnel-next-table.patch` built in Linux v7.4 runtime kernel (`7ccf945f-dba0ed11`), all Linux `.ci` tests PASS 2/2 |
| Risk-2 (Closure ordering vs Phase 4) | validated | Phase 4 (`spec-vrf-4-protocols-and-services`) closed on `main`; `Depends` satisfied |
| Risk-3 (IPv6 `bandMember` policy routing circle) | validated | Documented in `docs/architecture/policyroute/policy-routing.md` and `ni-policy-instance.ci` |
| Risk-4 (LNS Surfprotect stateful NAT) | validated | Routing half proven in `ni-surfprotect-next-table.ci`; stateful return explicitly owned by `spec-vrf-7-firewall-and-conntrack.md` |
| Risk-5 (Transitive BGP leak prevention) | validated | `leakedStoreOwner` verified by `TestVRFLeakTransitiveBlocked` and `ni-leak-isolation.ci` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| Feature specs (`features/network-instance.md`, `static-routes.md`, `policy-routing.md`, `kernel-routes.md`) | `ExtractInstanceImportRules`, `leakManager.applyBatch`, `ribPlugin.projectLeakChange`, `resolveAndValidateNextTables`, `NextTable`, `resolveNetworkInstanceTable`, `InstanceRoutes` | Yes |
| User guides & architecture docs (`docs/guide/redistribution.md`, `static-routes.md`, `policy-routing.md`, `route-policy.md`, `docs/architecture/config/syntax.md`, `static-routes.md`, `policyroute/policy-routing.md`, `appliance/kernel-profiles.md`, `linux-limitations.md`) | Checked against `instance_import.go`, `rib_leak.go`, `validate.go`, `placement.go`, `probe_next_table_linux.go`, `0016-lwtunnel-next-table.patch`; `route-policy.md` cites `instanceImportAttachment` (`internal/component/bgp/plugins/rib/register.go`) | Yes |
| Router comparisons (`website/compare/{nos.md,nos/routing.md,bgp.md}`, `website/data/comparisons/{bgp,nos}.json`) | Replaced stale pre-Phase-6 claims with `ef56d16ff3` sources (`ze-instance-import-yang`, `ze-rib-leak-go`) | Yes |
| Unchanged tied pages (`docs/guide/network-instances.md`, `docs/guide/vpp.md`, `website/faq/faq.md`, `website/labs/vpp-dataplane/index.html`, `website/use-cases/site-to-site-vpn/index.md`, `website/use-cases/transit-edge-rpki/index.md`) | Read all 6 pages directly; claims remain accurate and listed in fragment `checked:` (`website/compare/bgp/policy.md` draws from `bgp.json` and sits under `compare:`) | Yes |
