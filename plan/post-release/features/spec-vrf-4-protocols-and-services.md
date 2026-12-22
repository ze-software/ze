# Spec: vrf-4-protocols-and-services -- Per-instance routing protocols, outbound clients, and feature gates

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 4 runs routing protocols and outbound clients inside non-default instances after Phase 3 creates devices, tables, and `vrfnet`. |
| RFC gaps | - |
| Depends | spec-vrf.md |
| Phase | 4 |
| Handoff | - |
| Updated | 2026-12-22 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 4 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Companion to `spec-vrf-management-listeners.md` (inbound `zt:listener` services). Owns **nested list config delivery** AND **list-nested `DataPlaneFeature` / selector verdict walking + `dataplane_start_exclude.go` wildcard removal paths** (both moved from Phase 1 because routing protocols are their first reachable consumer) and augments `bgp`, `ospf`, `isis`, and `static` onto `/ni:network/ni:instance`:

- **Nested list config delivery & YANG `import` reuse:** extend the config loader to walk inside `network { instance <name> }` list entries and deliver nested `bgp`, `ospf`, `isis`, and `static` subtrees to per-instance protocols and shared components. When augmenting `bgp`, `ospf`, `isis`, and `static` onto `/ni:network/ni:instance`, factor shared subtrees into reusable YANG `grouping`s and reuse them via `import` + `uses` (per the 2026-12-21 `docs/architecture/config/yang-config-design.md` ruling) rather than duplicating YANG.
- **List-nested `DataPlaneFeature` / selector walk & start exclusion (moved from Phase 1):** extend `internal/component/config/dataplane_verdict.go` (`presentPathSet`, keeping `CollectContainerPaths` unchanged for auto-loading) and `internal/component/config/backend_gate.go` (`walkSubtreeWithSelectors` descending `ListNode` / `InlineListNode` for `registry.AnyEntry` `"*"` segments with concrete `[key]` removal paths), AND extend `internal/component/config/dataplane_start_exclude.go` so `disablePaths` / removal paths understand wildcard `"*"` ("any instance") and exclude a single mismatched nested feature at `LoadConfigForStart` instead of refusing daemon startup.
- **Per-instance routing protocols:** instantiate `bgp`, `ospf`, and `isis` separately per `network { instance }` using valid plugin identifiers without `:` colons (`bgp:<name>` is invalid), passing each instance's `TableID` over both in-process and forked-plugin RPC paths (`spec-vrf-2-route-tables.md`).
- **Instance-first CLI handlers:** own `show network instance <name> <command>` (e.g., `show network instance red route`, `show network instance red bgp ...`), `clear network instance <name> <command>`, and `request network instance <name> <command>` (e.g., clearing a BGP peer in `red` leaves `default`'s identical peer address untouched).
- **Shared VRF-aware components:** extend `static`, `sysctl`, `policy route` (`then { network-instance }`), and metrics labels (`network_instance="..."`).
- **BFD rename:** rename `leaf vrf` in `internal/component/bfd/yang/ze-bfd-conf.yang` to `network-instance` (binding via Phase 3's `internal/core/vrfnet`). Verify refusals for `VRRP`, `DHCP`, `LDP`, `RSVP-TE`, and `IPsec` on enslaved units already land in Phase 3 (`spec-vrf.md`).
- **Outbound clients:** add `network-instance <name>;` per server/profile entry (defaulting to `default`) on `TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, and `syslog`, dialing via Phase 3's `internal/core/vrfnet`.
- **The table of `inject-wire-route` and of `route-metrics` (AC-5, AC-6):** both serve the BGP RIB, which has one instance until this phase. Phase 2 therefore leaves both answering for the main table, `254`, and `route-metrics` refuses another. This phase gives both a table, with per-instance BGP. Thomas agreed to this on 2026-12-22: choice C-2 of `spec-vrf-2-route-tables.md`.
- **`show rib rpf` of an instance (AC-7):** the command answers for a protocol's view of an instance, so it belongs to this phase and not to Phase 3 (decision of the main session, 2026-12-22). Until then it answers for the main table.
- **Other readers the Phase 3 design leaves answering for the default instance only:** the `show ip route` commands, with the support bundle and the web route page that read the same list; the route lookup; `show mtu`; and the DDoS check for local addresses. `spec-vrf-3-linux-instances.md` ("Known Limitations") names this spec as their owner. Thomas has not answered that design yet, so the design of this spec writes their acceptance criteria.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - unowned features matrix and Phase 4 scope
- [ ] `plan/post-release/features/spec-vrf-management-listeners.md` - inbound management listeners companion
- [ ] `docs/architecture/cli/command-namespacing.md` - instance-first `show`/`clear`/`request network instance`

### RFC Summaries
- [ ] N/A - orchestration and socket binding.

## Current Behavior

**Source files verified / to read at design time:**
- [x] `internal/component/bfd/yang/ze-bfd-conf.yang` - carries `leaf vrf` (to rename to `network-instance`).
- [x] `internal/component/plugin/server/dispatch_route_metrics.go` (`opRouteMetrics`) - resolves every address in the one Loc-RIB (`locrib.Default`).
- [x] `pkg/plugin/rpc/types.go` - `InjectWireRouteInput` and `RouteInstallEntry`, which `route-metrics` reuses, have no table field.
- [x] `internal/component/sysrib/show_rib_children.go` (`showRIBRPF`) - looks the address up in the one Loc-RIB and takes no table.
- [x] `internal/component/iface/dispatch.go` - `ListKernelRoutes`, `RouteLookup`, and `AddressIsLocal` take no table.
- [ ] Outbound client dialers for `TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog` - read at design time.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| `internal/core/vrfnet/` | Phase 3 (`spec-vrf.md`) | `SO_BINDTODEVICE` helper | Reused by protocols, BFD, and outbound clients |
| Config loader | `internal/component/config/` | Does not walk inside list entries | Extends: delivers nested `bgp`/`ospf`/`isis`/`static` subtrees from `network { instance <name> }` |
| Data-plane verdict, backend gate & start exclusion | `internal/component/config/dataplane_verdict.go`, `backend_gate.go`, `dataplane_start_exclude.go` | Does not descend lists for selectors/`DataPlaneFeature`; `dataplane_start_exclude.go` does not understand `"*"` any-instance removal paths | Extends: list-nested verdict walk with concrete `[key]` paths + wildcard `"*"` start-time exclusion (moved from Phase 1) |
| Forked-plugin RPC `TableID` | Phase 2 (`spec-vrf-2-route-tables.md`) | Carries explicit `TableID` | Reused by per-instance OSPF/IS-IS |
| BFD `leaf vrf` | `internal/component/bfd/yang/ze-bfd-conf.yang` | Names VRF | Renamed to `network-instance` |
| `inject-wire-route` | `internal/component/plugin/server/dispatch_registry.go` (`injectWireRoute`) | Hands an UPDATE to the one BGP RIB, inside the daemon or forked | Extends: the request names a table, and the BGP RIB of that instance gets the UPDATE |
| `route-metrics` | `internal/component/plugin/server/dispatch_route_metrics.go` (`opRouteMetrics`) | Answers next-hop costs from the one Loc-RIB; from Phase 2, from the main table's | Extends: the request names a table, and that table's Loc-RIB answers |
| `show rib rpf` | `internal/component/sysrib/show_rib_children.go` (`showRIBRPF`) | Longest-prefix match in the one Loc-RIB; from Phase 2, in the main table's | Extends: the per-instance form reads the instance's Loc-RIB |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Two `network { instance }` blocks with `bgp`/`ospf`/`isis`/`static` | Config loader delivers each nested subtree; each protocol runs independently with valid plugin names (no `:`) and installs routes only in its own table |
| AC-2 | `show`/`clear`/`request network instance red ...` (e.g., `show network instance red route`) with same peer IP in `default` | Operates on `red` only; `default` untouched |
| AC-3 | Outbound clients (`TACACS+`, `RADIUS`, `DNS`, `RPKI`, `NTP`, `syslog`) and `BFD` with `network-instance mgmt` | Dial via `vrfnet` inside `mgmt`; BFD `leaf vrf` renamed to `network-instance` |
| AC-4 | Kernel-only `DataPlaneFeature` or secondary selector nested inside `network { instance <name> }` under `interface backend vpp` | Refused at commit/reload/validate with concrete `network/instance[<name>]/...` path; `LoadConfigForStart` excludes the single mismatched nested feature via wildcard `"*"` removal paths instead of refusing daemon startup; `CollectContainerPaths` stays unchanged |
| AC-5 | BGP runs in `default` and in `red` (table `1001`). A plugin calls `inject-wire-route` with the same protocol, peer key and prefix for table `254` and for table `1001`, then withdraws the one for `1001`. The same is done with the plugin forked, and with the BGP RIB forked | Each BGP RIB holds only the route injected for its table, and the route for `254` stays after the withdrawal. A call that names no table, or a table in which no BGP instance runs, is refused with an error that says which, and no BGP RIB changes |
| AC-6 | `192.0.2.1` has a cover of metric 10 in table `254` and of metric 20 in table `1001`. The forked BGP RIB of `default` and of `red` each asks `route-metrics` for it, with and without a prospective route. The cover in `1001` then changes | `default` gets the cost from table `254` and `red` the cost from table `1001`; a prospective route counts in the table asked for and in no other. After the change `red` selects again and the cost for `default` is the same. A request that names no table is refused. This lifts the Phase 2 refusal of a table other than main |
| AC-7 | `10.0.0.0/8` is in table `254` through one next hop and in table `1001` through another, and `172.16.0.0/12` is in table `254` alone. The operator runs `show network instance red rib rpf family ipv4/unicast address 10.0.0.1`, the same for `172.16.0.1`, and the bare `show rib rpf` for each, with the system RIB in the daemon and forked | The first names the next hop of table `1001`. The second answers `found` false, with every lookup field null, and does not use the main table's route. The bare command answers from table `254`, as today |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestNestedInstanceConfigDelivery` | `internal/component/config/network_instance_test.go` | AC-1 | |
| `TestPerInstanceProtocolPluginNames` | `internal/component/config/network_instance_test.go` | AC-1 | |
| `TestDataPlaneVerdictListNestedWiring` | `internal/component/config/dataplane_verdict_test.go` | AC-4 | |
| `TestDataPlaneStartExcludeListNestedWildcard` | `internal/component/config/dataplane_start_exclude_test.go` | AC-4 | |
| `TestInjectWireRoutePerTable` | `internal/component/plugin/server/dispatch_registry_test.go` | AC-5 | |
| `TestRouteMetricsPerTable` | `internal/component/plugin/server/dispatch_route_metrics_test.go` | AC-6 | |
| `TestShowRIBRPFAnswersInstanceTable` | `internal/component/sysrib/show_rib_children_test.go` | AC-7 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-basic` | `test/plugin/ni-basic.ci` | AC-1 | |
| `ni-cli` | `test/plugin/ni-cli.ci` | AC-2, AC-7 | |
| `ni-bgp-route-tables` | `test/plugin/ni-bgp-route-tables.ci` | AC-5, AC-6, with the BGP RIB in the daemon and forked | |

## Files to Modify
- `internal/component/config/` (nested list config delivery loader, `dataplane_verdict.go`, `backend_gate.go`, `dataplane_start_exclude.go`)
- `internal/component/bfd/yang/ze-bfd-conf.yang`
- Protocol plugin instantiation (`import` + `grouping`/`uses` augments onto `/ni:network/ni:instance`), `static`, `sysctl`, `policyroute`, metrics, outbound clients, CLI `show`/`clear`/`request` per-instance handlers

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Unit and functional tests pass
