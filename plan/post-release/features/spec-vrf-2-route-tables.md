# Spec: vrf-2-route-tables -- Table-addressed Loc-RIB, forked RPCs, sysrib, and FIB contract

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); this spec owns the full table-addressed route contract decoupled from VRF-independent FIB work in `spec-fib-nexthop-objects-vpp-metric.md`. |
| RFC gaps | - |
| Depends | spec-vrf-1-config-delivery.md |
| Phase | 2 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 2 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Owns the complete table-addressed route contract from every route producer (in-process and forked) through `locrib`, `sysrib`, `fib-kernel`, and `fib-vpp`. Moved out of `spec-fib-nexthop-objects-vpp-metric.md` on 2026-12-21 so `spec-vrf.md` does not wait on unrelated Linux nexthop objects or VPP LFA/TI-LFA backup (C-2).

- **Shared `locrib` outer map key:** key `locrib.RIB.families` / `familyShardsFor` (`internal/core/rib/locrib/manager.go`) by `(tableID, family.Family)` beside the address family (NOT inside `pathKey`/`RemoveKey`, which would still let `10.0.0.0/8` from `default` and `red` compete in one `PathGroup`). Thread `tableID` through `Insert`, `InsertForward`, `Remove`, `RemoveBatch`, `Lookup`, `Inspect`, `Best`, `LPM`, `Iterate`, `Len`, `PreviewSelected`, and `Change`. Cover all route sources: BGP, OSPF, IS-IS, static, connected routes, and imported kernel routes (RSVP-TE stays in `default` table `254`).
- **Forked-plugin route RPCs:** add wire `TableID` (`254` = `default`, `0` = missing/unset) to `RouteInstallEntry`, `RouteRemoveEntry`, `RouteMetricsInput`, and `InjectWireRouteInput` in `pkg/plugin/rpc/types.go`. Update `internal/component/plugin/server/dispatch_route.go` (`routeKey`, `applyRouteInstall`, `applyRouteRemove`, and disconnect cleanup via `locrib.RemoveKey`) so forked plugins (e.g., out-of-process OSPF or IS-IS running for `red`) insert, resolve metrics, withdraw, and clean up strictly in their owning table rather than silently landing in `default`.
- **Relax `sysrib` publication gate:** lift the main-table-only check in `internal/component/sysrib/route_view_output.go` (`routeViewValidateOutputEntry`) to accept `254` AND the entire reserved VRF range `iprule.VRFTables` (`1000..1999`) in Phase 2 (NOT only registered instances, because no named instance can be registered before Phase 3 lifts Phase 1's refusal, so Phase 2's test-plugin functional tests using table `1001` would otherwise fail), and add `tableID` to `prefixKey` (`internal/component/sysrib/sysrib.go`, `internal/component/sysrib/fibimport.go`).
- **Single unambiguous wire `TableID` and `NextHopTableID` encoding:** use **one** encoding in `internal/component/sysrib/events/events.go` with no extra boolean flags: **`254` = `default` (main table)** and **`0` = missing/unset** for both `TableID` and `NextHopTableID`. Every add, update, and withdraw carries an explicit `TableID`; **`TableID == 0` is refused on add, update, AND withdraw** (for both `BestChangeEntry.TableID` and forked-plugin RPC `RouteInstallEntry`/`RouteRemoveEntry`, so no plugin can ever insert or remove a route without an explicit table). Neither `fib-kernel` nor `fib-vpp` may infer the route table from egress `Interface`/`SwIfIndex`, nor guess an omitted table. For leaks, `NextHopTableID == 0` inherits the owning route's `TableID`, while `NextHopTableID == 254` explicitly resolves the next hop in `default` (`fib-vpp` maps `254 <-> VPP table 0` at its boundary). Explicit table-tagged EventBus messages (no topic-prefix matching).
- **Per-`(table, prefix)` FIB ownership:**
  - `fib-kernel` (`internal/plugins/fib/kernel/fibkernel.go`): key `installed`, `forwarding`, `forwardingEpoch`, `retained`, `pending`, `pendingChanges`, `backups`, and `mplsInstalled` by `(table, prefix)`.
  - `fib-vpp` (`internal/plugins/fib/vpp/fibvpp.go`, `internal/plugins/fib/vpp/backend.go`, `internal/plugins/fib/vpp/mpls.go`, `internal/plugins/fib/vpp/routesource.go`): key IP and MPLS state by `(table, prefix)`; keep the single shared `"ze-fib-vpp"` FIB source across all instances and scope `markStale`/stale sweep strictly to owned tables; set `FibPath.TableID` to `NextHopTableID` when non-zero (mapping `254` to VPP table `0`) and otherwise to the owning route's `TableID`; encode static `next-table` paths with `SwIfIndex = ~0`, zero next-hop address, `FibPath.TableID = targetTable`, and family derived from destination prefix.
  - Note on deadlock break: end-to-end bounce-drop runtime tests for overlapping two-way static `next-table` routes depend on Phase 3's kernel patch and Phase 6's static `next-table` config, so both tests (`ni-next-table-bounce-drop` and `vpp-next-table-bounce-drop`) are owned solely by Phase 6 (`spec-vrf-6-redistribution.md`), NOT Phase 2.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/rib/unified-locrib.md` - shared Loc-RIB before `sysrib`
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - single `"ze-fib-vpp"` FIB source
- [ ] `docs/architecture/forked-route-install.md` - forked plugin route-install RPC path
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - umbrella architecture

### RFC Summaries
- [ ] `standards/rfc/short/rfc4364.md` - VPN routes install into per-VRF tables

## Current Behavior

**Source files verified:**
- [x] `internal/core/rib/locrib/manager.go` - `RIB.families` / `familyShardsFor` are keyed by `family.Family` only (no `tableID`).
- [x] `pkg/plugin/rpc/types.go` - `RouteInstallEntry`, `RouteRemoveEntry`, `RouteMetricsInput`, and `InjectWireRouteInput` carry no `TableID` field.
- [x] `internal/component/plugin/server/dispatch_route.go` - `routeKey`, `applyRouteInstall`, `applyRouteRemove`, and disconnect cleanup carry no `TableID`.
- [x] `internal/component/sysrib/sysrib.go` and `internal/component/sysrib/fibimport.go` - `prefixKey` lacks `tableID`; `BestChangeEntry.TableID` left unset.
- [x] `internal/component/sysrib/route_view_output.go` (`routeViewValidateOutputEntry`) - refuses any `TableID` other than `0` or `254`.
- [x] `internal/plugins/fib/kernel/fibkernel.go` - ownership maps keyed by `prefix` only.
- [x] `internal/plugins/fib/vpp/fibvpp.go`, `internal/plugins/fib/vpp/backend.go`, `internal/plugins/fib/vpp/mpls.go`, and `internal/plugins/fib/vpp/routesource.go` - `mplsInstalled` keyed by `prefix` only, `toFibPath` leaves `FibPath.TableID` at `0`, `dumpRoutes()` sweeps every VPP table.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Shared `locrib` | `internal/core/rib/locrib/manager.go` | Keyed by `family.Family` only | Extends: `(tableID, family.Family)` outer map |
| Forked-plugin route RPCs | `pkg/plugin/rpc/types.go`, `internal/component/plugin/server/dispatch_route.go` | No `TableID` field | Extends: carries wire `TableID` (`254` = `default`, `0` = missing/unset) |
| `BestChangeEntry.TableID` | `internal/component/sysrib/events/events.go` | Left zero by `sysrib` | Extends: populated on every add/update/withdraw + `NextHopTableID` |
| `routeSource` (`"ze-fib-vpp"`) | `internal/plugins/fib/vpp/routesource.go` | Single shared source, sweeps all tables | Extends: scopes stale sweep to owned table(s) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | `BestChangeEntry` with unambiguous wire `TableID` (`254` = `default`, `N` in `1000..1999`; `0` = missing/unset) on add, update, or withdraw | `locrib.RIB.families` / `familyShardsFor` isolate `(tableID, family.Family)` across BGP, OSPF, IS-IS, static, connected, and imported kernel routes (RSVP-TE stays in `default` `254`); `routeViewValidateOutputEntry` accepts `254` and the whole reserved range `iprule.VRFTables` (`1000..1999`) in Phase 2; same prefix installed, updated, and withdrawn independently across IP unicast, MPLS push, and SRv6 on `fib-kernel` and `fib-vpp`; **add, update, AND withdraw all refuse `TableID == 0`** and never infer table from egress `Interface`/`SwIfIndex`; `FibPath.TableID` uses `NextHopTableID` when non-zero (`254` -> VPP `0`) and otherwise owning `TableID`; `fib-vpp` keeps single `"ze-fib-vpp"` source with table-scoped sweep |
| AC-2 | Forked plugin sends `RouteInstallEntry`, `RouteRemoveEntry`, `RouteMetricsInput`, or `InjectWireRouteInput` for table `1001` (or omitting `TableID`) | Inserts, resolves metrics, withdraws, and cleans up on disconnect strictly in table `1001`; **`TableID == 0` is refused on add, update, AND withdraw** (never silently lands in `default`) |
| AC-3 | Cross-instance leaked route (`default` -> `red`) or static `next-table` FIB-layer encoding on VPP and kernel | Leaked route encodes `IPRouteV2.TableID = dstTable`, `NextHopTableID = 254` (mapped to VPP table `0` at `fib-vpp`; `0` inherits `dstTable`), `FibPath.TableID = srcTable`; static `next-table` encodes `SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`. End-to-end runtime bounce-drop tests are owned by Phase 6 (`spec-vrf-6-redistribution.md`) once Phase 3's kernel patch and Phase 6's static `next-table` config exist |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestLocRIBPerTableKey` | `internal/core/rib/locrib/locrib_test.go` | AC-1 | |
| `TestForkedPluginRouteRPCTableID` | `internal/component/plugin/server/dispatch_route_test.go` | AC-2 (`TableID == 0` refused on add, update, AND withdraw) | |
| `TestSysRIBExplicitTableIDAddUpdateWithdraw` | `internal/component/sysrib/fibimport_test.go` | AC-1 (`TableID == 0` refused on add, update, AND withdraw) | |
| `TestKernelPerTableRouteIdentity` | `internal/plugins/fib/kernel/fibkernel_test.go` | AC-1 | |
| `TestVPPPerTableRouteIdentity` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-1 | |
| `TestVPPFibPathTableIDIntraAndCrossVRF` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-1, AC-3 | |
| `TestVPPStaleSweepScopedToOwnedTables` | `internal/plugins/fib/vpp/routesource_test.go` | AC-1 | |
| `TestLeakFromDefaultUsesNextHopTable254` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-3 | |

### Functional Tests
Because named `network { instance }` blocks remain refused at config verify until Phase 3 (`spec-vrf.md`), Phase 2 functional tests drive routes for table `1001` through a **test plugin / direct route-install RPC**.

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fib-vrf-table` | `test/plugin/fib-vrf-table.ci` | Route installed in non-default table `1001` via test plugin RPC (kernel, `option=needs-linux`) | |
| `vpp-fib-vrf-table` | `test/vpp/vpp-fib-vrf-table.ci` | AC-1, AC-3 FIB-layer encoding on VPP via test plugin RPC | |

## Files to Modify
- `internal/core/rib/locrib/manager.go`
- `pkg/plugin/rpc/types.go` and `internal/component/plugin/server/dispatch_route.go`
- `internal/component/sysrib/sysrib.go`, `internal/component/sysrib/fibimport.go`, `internal/component/sysrib/route_view_output.go`, `internal/component/sysrib/events/events.go`
- `internal/plugins/fib/kernel/fibkernel.go`
- `internal/plugins/fib/vpp/fibvpp.go`, `internal/plugins/fib/vpp/backend.go`, `internal/plugins/fib/vpp/mpls.go`, `internal/plugins/fib/vpp/routesource.go`

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] All unit and test-plugin functional tests pass (bounce-drop runtime tests live in Phase 6)
