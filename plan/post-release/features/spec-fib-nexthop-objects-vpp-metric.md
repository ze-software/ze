# Spec: fib-nexthop-objects-vpp-metric -- Linux nexthop objects, VPP metric, TableID production and table install

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Owner-separated nexthop groups, VPP metric mapping and VRF table production extend the existing rich-route path. |
| Scope | plugin |
| Depends | spec-vrf-0-umbrella.md |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-28 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split out of `spec-fib-depth` by the owner on 2026-10-08.

-> Decision (owner, 2026-10-08): AC-4 (Linux nexthop objects) and AC-8 (VPP metric), plus the TableID production they need, move out of `spec-fib-depth` into this spec, which depends on `plan/post-release/features/spec-vrf-0-umbrella.md`.

Three pieces of FIB programming differ from what `spec-fib-depth` originally
required, and the owner moved them here:

1. **Linux nexthop objects (AC-4).** The kernel backend's `buildRichRoute`
   (`internal/plugins/fib/kernel/`) emits per-route `MultiPath` for an ECMP
   change. The requirement is a Linux nexthop group, with the route pointing
   at the group ID. Existing per-route multipath does not prove it.
2. **VPP metric (AC-8).** The VPP backend's `richRouteAddDel`
   (`internal/plugins/fib/vpp/backend.go`) uses explicit next-hop weights and
   does not read `r.Metric`. Explicit path weight and route metric are separate
   inputs today.
3. **TableID production.** `fibChange` (`internal/component/sysrib/fibimport.go`)
   leaves `BestChangeEntry.TableID` zero, although both backends can consume a
   supplied value. Populating the table dimension end to end, including safe
   per-table route identity, waits on the VRF design in
   `plan/post-release/features/spec-vrf-0-umbrella.md`.

The source facts above are the parent spec's 2026-09-19 reading, carried as
claims; the design phase re-reads each producer before writing Current
Behavior.

## Acceptance Criteria

Moved verbatim from `spec-fib-depth`:

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-4 | ECMP change emitted to kernel backend | Linux nexthop group created, route points to nhg ID |
| AC-8 | BestChangeEntry with Metric set | Kernel: route.Priority = metric, VPP: route weight |
| AC-9 | BestChangeEntry with TableID != 0 | Kernel: route installed in table N, VPP: route in table N |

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

**Source files read:** (the design phase reads each before writing this section)
- [ ] `internal/plugins/fib/kernel/backend_linux.go` - [`buildRichRoute` per-route MultiPath; read at design time]
- [ ] `internal/plugins/fib/vpp/backend.go` - [`richRouteAddDel` weights; read at design time]
- [ ] `internal/component/sysrib/fibimport.go` - [`fibChange` TableID; read at design time]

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
| `test-fib-vrf-table` | `test/bgp/fib-vrf-table.ci` | Route installed in non-default table | |
| `fib-kernel-vpp-parity` | `test/plugin/fib-kernel-vpp-parity.ci` | AC-10: kernel and VPP program the same route set for the same RIB | |
| `vpp-blackhole-drop` | `test/vpp/vpp-blackhole-drop.ci` | AC-11: a honored BLACKHOLE route becomes a VPP drop | |

## Files to Modify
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
