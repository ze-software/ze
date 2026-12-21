# Spec: fib-nexthop-objects-vpp-metric -- Linux nexthop objects, VPP metric, TableID production and table install

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Owner-separated nexthop groups, VPP metric mapping and VRF table production extend the existing rich-route path. |
| Scope | plugin |
| Depends | spec-vrf-0-umbrella.md (Track B only; Track A has no VRF dependency) |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split out of `spec-fib-depth` by the owner on 2026-10-08.

-> Decision (owner, 2026-10-08): AC-4 (Linux nexthop objects) and AC-8 (VPP metric), plus the TableID production they need, move out of `spec-fib-depth` into this spec, which depends on `plan/post-release/features/spec-vrf-0-umbrella.md`.

Three pieces of FIB programming differ from what `spec-fib-depth` originally
required, and the owner moved them here. To break any circular dependency with
`plan/post-release/features/spec-vrf-0-umbrella.md`, this spec is split into
**two independent tracks**:

- **Track A (VRF-independent, ready to start immediately except AC-12 which awaits owner choice C-2):** AC-4 (Linux nexthop objects), AC-8 (VPP metric; note kernel `RTA_PRIORITY` deliberately uses `routePriority(r.Distance, r.Metric)` in `nexthop_linux.go`, not raw `metric`), AC-10 (kernel/VPP parity), AC-11 (VPP blackhole drop), and AC-12 (VPP LFA/TI-LFA backup — awaits Thomas's C-2 decision (a) vs (b) at design time).
- **Track B (table-addressed FIB contract for `network { instance }`, Phase 2 of umbrella):** AC-9 and AC-13 below, covering **both** `internal/core/rib/locrib/` AND `internal/component/sysrib/`.

1. **Linux nexthop objects (AC-4, Track A).** The kernel backend's `buildRichRoute`
   (`internal/plugins/fib/kernel/`) emits per-route `MultiPath` for an ECMP
   change. The requirement is a Linux nexthop group, with the route pointing
   at the group ID. Existing per-route multipath does not prove it.
2. **VPP metric (AC-8, Track A).** The VPP backend's `richRouteAddDel`
   (`internal/plugins/fib/vpp/backend.go`) uses explicit next-hop weights and
   does not read `r.Metric`. Explicit path weight and route metric are separate
   inputs today.
3. **Table-addressed FIB contract (`locrib` -> `sysrib` -> `fib-kernel` and `fib-vpp`, Track B).**
   This spec is the single owner of the table-addressed FIB contract referenced
   by `plan/post-release/features/spec-vrf-0-umbrella.md` and
   `plan/post-release/features/spec-vrf.md` (with no duplication between them):
   - **Shared `locrib` table isolation (missing in earlier draft):** BGP, OSPF,
     IS-IS, and static routes all enter the single process-wide
     `internal/core/rib/locrib/` store BEFORE `sysrib`. Track B adds
     `TableID` / instance identity to `locrib`'s entry keys (`pathKey` in
     `candidate.go`, `RemoveKey` in `manager.go`, and `locrib.Manager` lookups)
     so `10.0.0.0/8` from `red` and `default` never compete before reaching
     `sysrib`.
   - **Relax `sysrib` publication gate:** `internal/component/sysrib/route_view_output.go`
     (`routeViewValidateOutputEntry`) currently refuses any `TableID` other than
     `0` or `254` ("This session owns only main-table forwarding"). Track B lifts
     that restriction for registered `network { instance }` table IDs
     (`1000..1999`).
   - **Unambiguous wire `TableID` (fixes omitted-zero ambiguity on withdraw):**
     Because JSON/protobuf omit zero values, wire `TableID = 0` cannot
     distinguish `default` from "missing / omitted". Every `BestChangeEntry`
     emitted by `sysrib` (add, update, AND withdraw) MUST carry an explicit
     unambiguous table (either `HasTableID bool` beside `TableID`, or encoding
     `default` explicitly as `254` on the wire so `0` always means missing and
     is refused on withdraw). Neither `fib-kernel` nor `fib-vpp` may infer the
     route table from egress `Interface`/`SwIfIndex`, nor guess an omitted table
     on withdraw.
   - **Eliminate Table `0` double-meaning for leaks:** cross-instance leaked
     routes carry both `NextHopTableID` AND an explicit `HasNextHopTable bool`
     (or sentinel `NextHopTableUnset = ^uint32(0)`) on `BestChangeEntry` and
     `ECMPPath`, so a route leaked from `default` (`TableID = 0`,
     `HasNextHopTable = true`) into a non-default instance (`1001`) explicitly
     resolves its next hop in `default` (VPP table `0` / Linux main `254`)
     instead of falling back to `1001`.
   - **Static `next-table <instance>` routes (owner choices 2026-12-20, 2026-12-21):**
     use a native VPP table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop
     address, `FibPath.TableID = targetTable`, family derived from destination
     prefix) on VPP and a Ze kernel patch (`lwtunnel` action in
     `deploy/kernel/runtime/patches/` with bounded depth and route-cache
     invalidation, refused via capability check on stock distro kernels) on
     Linux. Overlapping two-way `next-table` routes (e.g., `red`: `0.0.0.0/0 ->
     default`, `default`: `10.1.0.0/24 -> red`) are allowed and protected by the
     runtime recursion depth cap plus mandatory non-deferrable bounce-drop tests
     below.
   - VPP `linux_nl_plugin.so` multicast-safe resolution, table/device creation,
     interface binding/rebinding order, Linux unreachable defaults, `l3mdev`
     sysctls, `ip rule` layout, LCP mirroring, and `cross-connect` pairs stay
     owned by `spec-vrf.md` (Phase 3).

The source facts for items 1 and 2 above are the parent spec's 2026-09-19
reading, carried as claims; the design phase re-reads each producer before
writing Current Behavior. The table-addressed gaps in item 3 were verified
directly from live source on 2026-12-20 (see `## Current Behavior` below).

## Acceptance Criteria

Moved verbatim from `spec-fib-depth`:

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-4 | ECMP change emitted to kernel backend | Linux nexthop group created, route points to nhg ID |
| AC-8 | BestChangeEntry with Metric set | Kernel: preserves `routePriority(r.Distance, r.Metric)` (`internal/plugins/fib/kernel/nexthop_linux.go`, administrative distance takes precedence over metric — never overwrite with raw metric); VPP: route weight |
| AC-9 | BestChangeEntry with unambiguous TableID (`HasTableID` or explicit `254` for `default`, or `N` in `1000..1999`) on add, update, or withdraw | `internal/core/rib/locrib/` keys paths by table/instance so `10.0.0.0/8` in `default` and `red` never collide before `sysrib`; `sysrib/route_view_output.go` accepts registered `network { instance }` tables; same prefix installed, updated, and withdrawn independently across IP unicast, MPLS push, and SRv6 on both `fib-kernel` and `fib-vpp`; withdraw refuses missing/omitted table (never conflating `default` with omitted `0`) and never infers table from egress `Interface`/`SwIfIndex`; `FibPath.TableID` uses `NextHopTableID` when `HasNextHopTable` is true (preserving `default` `0`) and otherwise defaults to the route's own `TableID`; `fib-vpp` keeps the single shared `"ze-fib-vpp"` FIB source across all instances and scopes `markStale`/stale sweep strictly to owned tables |
| AC-13 | Cross-instance leaked route (including `default` -> `red`) or overlapping two-way static `next-table <instance>` programmed on VPP and Ze's patched kernel | Leaked route encodes `IPRouteV2.TableID = dstTable`, `HasNextHopTable = true`, `FibPath.TableID = srcTable` (including `0` for `default`), and explicit `SwIfIndex` (or `~0` for recursive resolution in `srcTable`); static `next-table <instance>` encodes `SwIfIndex = ~0`, zero next-hop address, `FibPath.TableID = targetTable`, and family from destination prefix; unmatched packets bouncing across overlapping two-way `next-table` routes drop cleanly at the runtime depth cap with zero panic, lockup, or VPP hang |

| AC-10 | The same RIB selection under `interface backend kernel` and under `interface backend vpp` | Both backends program the same route set; `test/plugin/fib-kernel-vpp-parity.ci` proves it |
| AC-11 | A route honored as RFC 7999 BLACKHOLE under `interface backend vpp` | VPP holds a drop route for the prefix; `test/vpp/vpp-blackhole-drop.ci` proves it |

-> Decision (main thread, 2026-11-28): AC-10 and AC-11 move here from the Extra criteria of `features/route-installation.md` and `features/rfc-7999-blackhole.md`, which gated Supported on these two VPP tests. Neither test exists. The owner ruling of 2026-11-28 (`ai/META-DECISIONS.md`, Goal and scope: no VPP work holds the first release) makes the VPP proof post-release work, so each declaration now lists it as a Scope gap naming this spec. Both tests drive the rich-route path this spec extends.

-> Decision (main thread, 2026-10-08): AC-9 moves here with the TableID producer. A route installed in table N cannot be proven end to end while `BestChangeEntry.TableID` is never populated, so the AC follows the producer it depends on.

The parent's wording on TableID production, moved verbatim: "Populate the
table dimension end to end under the VRF design, including safe per-table
route identity; backend TableID consumption alone does not satisfy AC-9."

Moved from `plan/release/fixes/spec-fib-lfa-backup-takeover.md` on 2026-11-28, because VPP is post-release (owner ruling, `ai/META-DECISIONS.md` Goal and scope). It extends the same `fib-vpp` rich-route path and does not wait for the VRF umbrella:

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-12 | A route carrying `BestChangeEntry.Backup` (an OSPF LFA or TI-LFA backup) is delivered to `fib-vpp`; today `hasRichFields` and `changeToRichRoute` (`internal/plugins/fib/vpp/fibvpp.go`) and `vppRichRoute`, `addRichRouteInTable` (`internal/plugins/fib/vpp/backend.go`) ignore it with no warning | Per choice C-2, settled with Thomas at design: (a) VPP programs the backup path with its native mechanism (vendored GoVPP `fib_types` has no `FIB_API_PATH_FLAG_BACKUP`; read the VPP v26.06 source for `FibPath.Preference` first) so a primary failure swings in VPP with no steady-state load-sharing, or (b) `fib-vpp` installs the primary only and raises a warning matching the kernel's `doctor-fib-backup-not-programmed`. Tests: `TestFibVPPBackupHandling` (`internal/plugins/fib/vpp/fibvpp_test.go`), `test/vpp/vpp-fib-lfa-backup.ci` (OSPF `fast-reroute` on VPP: SPF, Loc-RIB, sysrib `Backup`, `fib-vpp`). The kernel takeover, the metric and C-1 and C-3 stay in the release spec |

## Related

| Spec | Relation |
|------|----------|
| `spec-fib-depth` | Parent; it keeps every other AC, including AC-14 |
| `plan/post-release/features/spec-vrf-0-umbrella.md` | Dependency; the VRF design decides how a table reaches `BestChangeEntry.TableID` |

<!-- Skeleton: every section below is written at design time (plan/templates/TEMPLATE.md). -->

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/<doc>.md` - [chosen at design time]

### RFC Summaries
Moved verbatim from `spec-fib-depth` (2026-10-09):
- [ ] `rfc/short/rfc4364.md` -- BGP/MPLS IP VPNs (VRF route installation)
  → Constraint: VPN routes install into per-VRF tables identified by RD

## Current Behavior (MANDATORY)

**Source files read (table-addressed items verified 2026-12-20; AC-4/AC-8 pending design phase):**
- [ ] `internal/plugins/fib/kernel/backend_linux.go` - [`buildRichRoute` per-route MultiPath; read at design time]
- [x] `internal/plugins/fib/kernel/fibkernel.go` - `installed`, `forwarding`, `forwardingEpoch`, `retained`, `pending`, `pendingChanges`, `backups`, and `mplsInstalled` are all keyed by `string` (`prefix` only), causing cross-VRF collisions and false `movedTable` deletions when the same prefix exists in two tables.
- [x] `internal/core/rib/locrib/candidate.go` and `internal/core/rib/locrib/manager.go` - `pathKey` and `RemoveKey` have no `tableID` / instance field; `10.0.0.0/8` from `default` and `red` collide in the shared `locrib` store before reaching `sysrib`.
- [x] `internal/component/sysrib/sysrib.go` and `internal/component/sysrib/fibimport.go` - `prefixKey` lacks `tableID`; `fibChange`, `recordWithheldWinner`, and `applyFIBImport` leave `BestChangeEntry.TableID` unset on adds, updates, and withdraws.
- [x] `internal/component/sysrib/route_view_output.go` - refuses any `TableID` other than `0` or `254` ("This session owns only main-table forwarding"), blocking publication to any named `network { instance }` table.
- [x] `internal/plugins/fib/vpp/fibvpp.go` - `mplsInstalled` is keyed by `prefix` only; `delVPPRoute` calls `srv6ChangeKey(..., recoverTable=true)` to guess an omitted `TableID == 0` and fails when a prefix is installed in multiple tables.
- [x] `internal/plugins/fib/vpp/backend.go` and `internal/plugins/static/vpp/backend.go` - `toFibPath` leaves `FibPath.TableID` at Go zero `0`, so recursive next hops in non-default VPP table `N` would silently resolve in table `0` instead of table `N` (or `NextHopTableID`); `addRichRoute`/`delRichRoute` conflate explicit table `0` with "default to `b.tableID`".
- [x] `internal/plugins/fib/vpp/mpls.go` - `govppMPLSBackend.addMPLSRoute`/`delMPLSRoute` hardcode `b.tableID` instead of `c.TableID`; `labelRoute.ipTableID` is fixed to `f.ipTableID` rather than a per-VRF pop table (required by umbrella Phase 9 L3VPN).
- [x] `internal/plugins/fib/vpp/routesource.go` - registers one shared `"ze-fib-vpp"` VPP FIB source (must stay single: VPP allocates at most 255 sources and never frees them), but `dumpRoutes()` dumps and sweeps EVERY VPP IP table (`ip_table_dump`); multi-VRF requires scoping `markStale`/stale sweep to the table(s) owned by that writer.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| `BestChangeEntry.TableID` | `internal/component/sysrib/events/events.go` | Carries a `uint32` table ID on the wire (`table-id`), left zero by `sysrib` | Extends: populated on every add, update, and withdraw; adds `NextHopTableID` plus `HasNextHopTable` (or `NextHopTableUnset = ^uint32(0)`) so `default` (`0`) is never conflated with "unset" |
| `buildRichRoute` and `forwardingTable` | `internal/plugins/fib/kernel/nexthop_linux.go`, `richroute.go` | Consumes supplied `TableID` and normalizes main table 254 to 0 | Reuses; pairs with per-`(table, prefix)` ownership maps in `fibkernel.go` |
| `routeSource` (`"ze-fib-vpp"`) and `srv6RouteKey` | `internal/plugins/fib/vpp/routesource.go`, `srv6_state.go` | Single shared VPP FIB source for `ip_route_add_del_v2`; SRv6 already keys state by `(prefix, table)` | Extends: keep single source, scope stale sweep to owned table(s), key IP and MPLS maps by `(table, prefix)` too |
| `toFibPath` | `internal/plugins/fib/vpp/backend.go`, `internal/plugins/static/vpp/backend.go` | Builds `fib_types.FibPath` leaving `TableID` at 0 | Extends: sets `FibPath.TableID` to `NextHopTableID` (defaulting to owning `TableID`), and encodes native `next-table` paths (`SwIfIndex = ~0`, zero next-hop) |

## Data Flow (MANDATORY)

### Entry Point
- [Where data enters: written at design time]

### Transformation Path
1. [written at design time]

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| [written at design time] | | No |

### Integration Points
- [written at design time]

## Risks & Assumptions

[written at design time]

Design decisions moved verbatim from `spec-fib-depth` (2026-10-09):

| Decision | Detail | Rationale |
|----------|--------|-----------|
| Kernel backend uses nexthop objects | Linux 5.3+ `ip nexthop` API for NH groups rather than per-route multipath expansion | Atomic failover, shared NH state across routes, matches FRR/iproute2 direction |
| VRF table wired through BestChangeEntry.TableID | FIB backends use this to program into the correct kernel table or VPP table | Unblocks vrf-0-umbrella FIB programming without changing backend interfaces |

Security review rows moved verbatim from `spec-fib-depth` (2026-10-09):

| Check | What to look for |
|-------|-----------------|
| Input validation | TableID from untrusted BGP peer must be ignored (only config/sysrib sets it) |
| Privilege | Nexthop object creation requires CAP_NET_ADMIN (already held by fib-kernel) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| BestChangeEntry with TableID | → | kernel backend route in table N | `TestKernelVRFTable` (AC-9, carried from the parent; confirmed at design time) |
| [rest written at design time] | → | | |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestKernelMetric` | `internal/plugins/fib/kernel/fibkernel_test.go` | Priority field set | |
| `TestKernelTable` | `internal/plugins/fib/kernel/fibkernel_test.go` | Route in specified table | |
| `TestKernelNexhopGroup` | `internal/plugins/fib/kernel/fibkernel_test.go` | ECMP via nexthop objects | |
| `TestVPPTable` | `internal/plugins/fib/vpp/fibvpp_test.go` | Per-change table override | |
| `TestKernelPerTableRouteIdentity` | `internal/plugins/fib/kernel/fibkernel_test.go` | AC-9: same prefix in two tables added, updated, and withdrawn independently without false `movedTable` delete | |
| `TestVPPPerTableRouteIdentity` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-9: same prefix in two tables across IP, MPLS push, and SRv6; withdraw refuses omitted table | |
| `TestVPPFibPathTableIDIntraAndCrossVRF` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-9, AC-13: `FibPath.TableID` set to owning table for intra-VRF, source table for leaks, and target table for `next-table` | |
| `TestVPPStaleSweepScopedToOwnedTables` | `internal/plugins/fib/vpp/routesource_test.go` | AC-9: single `"ze-fib-vpp"` source retained and stale sweep touches only owned table(s) | |
| `TestSysRIBExplicitTableIDOnWithdraw` | `internal/component/sysrib/fibimport_test.go` | AC-9: add, update, and withdraw carry unambiguous `TableID` (`HasTableID` or `254` for `default`), missing table is refused on withdraw, and `route_view_output.go` accepts registered `network { instance }` tables | |
| `TestLocRIBPerTableKey` | `internal/core/rib/locrib/locrib_test.go` | AC-9: `10.0.0.0/8` from `default` and `red` coexist independently in shared `locrib` (`pathKey`, `RemoveKey`) | |
| `TestLeakFromDefaultPreservesNextHopTableZero` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-13: `HasNextHopTable = true` with `NextHopTableID = 0` resolves in table `0`, never falling back to owning table `1001` | |
| [rest written at design time] | | | |

The four rows above moved verbatim from `spec-fib-depth` (2026-10-09).

### Boundary Tests
Moved verbatim from `spec-fib-depth` (2026-10-09):

| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| TableID | 0-4294967295 | 4294967295 | N/A (0=default) | N/A (uint32) |
| Metric | 0-4294967295 | 4294967295 | N/A (0=best) | N/A (uint32) |

### Functional Tests
Moved verbatim from `spec-fib-depth` with AC-9 (2026-10-09):

| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `test-fib-vrf-table` | `test/bgp/fib-vrf-table.ci` | Route installed in non-default table (kernel) | |
| `vpp-fib-vrf-table` | `test/vpp/vpp-fib-vrf-table.ci` | AC-9, AC-13: same prefix in two VPP tables, single `"ze-fib-vpp"` source, table-scoped sweep, `FibPath.TableID` intra- and cross-instance | |
| `ni-next-table-bounce-drop` | `test/integration/ni-next-table-bounce-drop.ci` | AC-13 (mandatory, non-deferrable): overlapping two-way `next-table` (`red` `0.0.0.0/0 -> default`, `default` `10.1.0.0/24 -> red`) drops unmatched bouncing packet at runtime depth cap on Ze's patched kernel with zero panic or lockup | |
| `vpp-next-table-bounce-drop` | `test/vpp/vpp-next-table-bounce-drop.ci` | AC-13 (mandatory, non-deferrable): same overlapping two-way `next-table` drops unmatched bouncing packet at VPP recursion limit with zero hang | |
| `fib-kernel-vpp-parity` | `test/plugin/fib-kernel-vpp-parity.ci` | AC-10: kernel and VPP program the same route set for the same RIB, including multi-table parity | |
| `vpp-blackhole-drop` | `test/vpp/vpp-blackhole-drop.ci` | AC-11: a honored BLACKHOLE route becomes a VPP drop | |

## Files to Modify
- `internal/core/rib/locrib/candidate.go` and `internal/core/rib/locrib/manager.go` -- add `tableID` / instance to `pathKey`, `RemoveKey`, and `locrib.Manager` lookups
- `internal/component/sysrib/route_view_output.go` -- relax main-table-only check to accept registered `network { instance }` table IDs (`1000..1999`)
- `internal/component/sysrib/events/events.go` -- unambiguous wire `TableID` (`HasTableID` or `254` for `default`) plus `NextHopTableID` and `HasNextHopTable`
- `test/bgp/fib-vrf-table.ci` -- functional test (moved from `spec-fib-depth` with AC-9)
- `internal/plugins/fib/kernel/nexthop_linux.go` -- Linux nexthop object management (moved verbatim from `spec-fib-depth` Files to Create, 2026-10-09)
- `internal/plugins/fib/kernel/backend_linux.go` -- kernel nexthop objects via netlink, table, metric (split from `spec-fib-depth`, which keeps route types and MPLS)
- `internal/plugins/fib/vpp/backend.go` -- table override (split from `spec-fib-depth`, which keeps multi-path FibPath); AC-12: carry `Backup` on `vppRichRoute`, and program it under C-2 (a)
- `internal/plugins/fib/vpp/fibvpp.go` -- AC-12: inspect `c.Backup` in `hasRichFields` and `changeToRichRoute`, with the warning under C-2 (b)
- `test/vpp/vpp-fib-lfa-backup.ci` -- AC-12 functional proof (moved from `plan/release/fixes/spec-fib-lfa-backup-takeover.md`)
- `internal/plugins/fib/kernel/fibkernel_test.go`, `internal/plugins/fib/vpp/fibvpp_test.go` -- `TestKernelMetric`, `TestKernelTable`, `TestKernelNexhopGroup`, `TestVPPTable`
- `test/plugin/fib-kernel-vpp-parity.ci`, `test/vpp/vpp-blackhole-drop.ci` -- AC-10 and AC-11, to be created
- [rest written at design time]

Deliverable check moved verbatim from `spec-fib-depth` (2026-10-09):

| Deliverable | Verification method |
|-------------|---------------------|
| Kernel backend creates nexthop objects | `grep -rn "nexthop" internal/plugins/fib/kernel/` shows implementation |

### Integration Checklist
- [written at design time]

### Documentation Update Checklist (BLOCKING)
- [written at design time]

## Implementation Steps
1. [written at design time]

## Checklist

### Goal Gates (MUST pass)
- [ ] `./le verify worktree` passes

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
