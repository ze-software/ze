# Spec: fib-nexthop-objects-vpp-metric -- Linux nexthop objects and VRF-independent FIB parity

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Owner-separated nexthop groups, kernel/VPP parity, VPP blackhole drops, and VPP backup handling extend the existing rich-route path independently of VRFs. |
| Scope | plugin |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Split out of `spec-fib-depth` by the owner on 2026-10-08.

-> Decision (owner, 2026-10-08; decoupled 2026-12-21): The table-addressed FIB contract (`AC-9`, `AC-13`, `locrib` outer map, forked-plugin route RPCs, `sysrib` publication gate, and per-table FIB ownership) moved into `plan/post-release/features/spec-vrf-2-route-tables.md` (Phase 2) so `spec-vrf.md` does not wait on unrelated Linux nexthop objects or VPP LFA/TI-LFA backup (C-2). This spec keeps only the **VRF-independent** FIB items:

- AC-4 (Linux nexthop objects)
- AC-8 (kernel `RTA_PRIORITY` preserves `routePriority(r.Distance, r.Metric)` in `nexthop_linux.go`, not raw `metric`; VPP `FibPath.Weight` is ECMP load-sharing ratio, not route metric, so the bogus path-weight mapping is dropped)
- AC-10 (kernel/VPP parity)
- AC-11 (VPP blackhole drop)
- AC-12 (VPP LFA/TI-LFA backup — awaits Thomas's C-2 decision (a) vs (b) at design time)

1. **Linux nexthop objects (AC-4).** The kernel backend's `buildRichRoute`
   (`internal/plugins/fib/kernel/`) emits per-route `MultiPath` for an ECMP
   change. The requirement is a Linux nexthop group, with the route pointing
   at the group ID. Existing per-route multipath does not prove it.
2. **Route metric preservation (AC-8).** The kernel backend sets
   `RTA_PRIORITY` from `routePriority(r.Distance, r.Metric)` in
   `internal/plugins/fib/kernel/nexthop_linux.go` (administrative distance takes
   precedence over metric). VPP's `FibPath.Weight` controls **ECMP load-sharing
   ratio**, NOT route metric, so `richRouteAddDel`
   (`internal/plugins/fib/vpp/backend.go`) keeps explicit path weight strictly
   separate from `r.Metric` (the earlier VPP path-weight mapping is dropped).

The source facts for items 1 and 2 above are the parent spec's 2026-09-19
reading, carried as claims; the design phase re-reads each producer before
writing Current Behavior.

## Acceptance Criteria

Moved verbatim from `spec-fib-depth`:

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-4 | ECMP change emitted to kernel backend | Linux nexthop group created, route points to nhg ID |
| AC-8 | BestChangeEntry with Metric set | Kernel: preserves `routePriority(r.Distance, r.Metric)` (`internal/plugins/fib/kernel/nexthop_linux.go`, administrative distance takes precedence over metric — never overwrite with raw metric); VPP: does not map `r.Metric` onto `FibPath.Weight` (which controls ECMP load-sharing ratio, not route metric) |
| AC-10 | The same RIB selection under `interface backend kernel` and under `interface backend vpp` | Both backends program the same route set; `test/plugin/fib-kernel-vpp-parity.ci` proves it |
| AC-11 | A route honored as RFC 7999 BLACKHOLE under `interface backend vpp` | VPP holds a drop route for the prefix; `test/vpp/vpp-blackhole-drop.ci` proves it |

-> Decision (main thread, 2026-11-28): AC-10 and AC-11 move here from the Extra criteria of `features/route-installation.md` and `features/rfc-7999-blackhole.md`, which gated Supported on these two VPP tests. Neither test exists. The owner ruling of 2026-11-28 (`ai/META-DECISIONS.md`, Goal and scope: no VPP work holds the first release) makes the VPP proof post-release work, so each declaration now lists it as a Scope gap naming this spec. Both tests drive the rich-route path this spec extends.

-> Decision (2026-12-21): Former AC-9 and AC-13 (table-addressed FIB contract, `locrib`, forked-plugin route RPCs, `sysrib`, and `next-table`) moved to `plan/post-release/features/spec-vrf-2-route-tables.md`.

Moved from `plan/release/fixes/spec-fib-lfa-backup-takeover.md` on 2026-11-28, because VPP is post-release (owner ruling, `ai/META-DECISIONS.md` Goal and scope). It extends the same `fib-vpp` rich-route path and does not wait for the VRF umbrella:

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-12 | A route carrying `BestChangeEntry.Backup` (an OSPF LFA or TI-LFA backup) is delivered to `fib-vpp`; today `hasRichFields` and `changeToRichRoute` (`internal/plugins/fib/vpp/fibvpp.go`) and `vppRichRoute`, `addRichRouteInTable` (`internal/plugins/fib/vpp/backend.go`) ignore it with no warning | Per choice C-2, settled with Thomas at design: (a) VPP programs the backup path with its native mechanism (vendored GoVPP `fib_types` has no `FIB_API_PATH_FLAG_BACKUP`; read the VPP v26.06 source for `FibPath.Preference` first) so a primary failure swings in VPP with no steady-state load-sharing, or (b) `fib-vpp` installs the primary only and raises a warning matching the kernel's `doctor-fib-backup-not-programmed`. Tests: `TestFibVPPBackupHandling` (`internal/plugins/fib/vpp/fibvpp_test.go`), `test/vpp/vpp-fib-lfa-backup.ci` (OSPF `fast-reroute` on VPP: SPF, Loc-RIB, sysrib `Backup`, `fib-vpp`). The kernel takeover, the metric and C-1 and C-3 stay in the release spec |

## Related

| Spec | Relation |
|------|----------|
| `spec-fib-depth` | Parent; it keeps every other AC, including AC-14 |
| `plan/post-release/features/spec-vrf-2-route-tables.md` | Owns the table-addressed FIB contract (former AC-9 / AC-13) moved out on 2026-12-21 |

<!-- Skeleton: every section below is written at design time (plan/templates/TEMPLATE.md). -->

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/<doc>.md` - [chosen at design time]

### RFC Summaries
- [ ] N/A - VRF table installation moved to `spec-vrf-2-route-tables.md`

## Current Behavior (MANDATORY)

**Source files read (AC-4/AC-8 pending design phase):**
- [ ] `internal/plugins/fib/kernel/backend_linux.go` - [`buildRichRoute` per-route MultiPath; read at design time]
- [ ] `internal/plugins/fib/kernel/nexthop_linux.go` - [`routePriority(r.Distance, r.Metric)`; read at design time]
- [ ] `internal/plugins/fib/vpp/backend.go` and `internal/plugins/fib/vpp/fibvpp.go` - [explicit path weight and AC-12 backup handling; read at design time]

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| `buildRichRoute` | `internal/plugins/fib/kernel/nexthop_linux.go`, `richroute.go` | Emits per-route `MultiPath` and `routePriority(r.Distance, r.Metric)` | Extends: Linux nexthop groups (AC-4); preserves priority rule (AC-8) |
| `richRouteAddDel` | `internal/plugins/fib/vpp/backend.go`, `fibvpp.go` | Explicit ECMP weight; ignores `Backup` | Extends: parity (AC-10), blackhole drop (AC-11), backup handling per C-2 (AC-12) |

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

Design decision moved verbatim from `spec-fib-depth` (2026-10-09):

| Decision | Detail | Rationale |
|----------|--------|-----------|
| Kernel backend uses nexthop objects | Linux 5.3+ `ip nexthop` API for NH groups rather than per-route multipath expansion | Atomic failover, shared NH state across routes, matches FRR/iproute2 direction |

Security review row moved verbatim from `spec-fib-depth` (2026-10-09):

| Check | What to look for |
|-------|-----------------|
| Privilege | Nexthop object creation requires CAP_NET_ADMIN (already held by fib-kernel) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| ECMP change emitted to kernel backend | → | Linux nexthop group | `TestKernelNexhopGroup` (AC-4; confirmed at design time) |
| [rest written at design time] | → | | |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestKernelMetric` | `internal/plugins/fib/kernel/fibkernel_test.go` | AC-8: `routePriority(r.Distance, r.Metric)` preserved | |
| `TestKernelNexhopGroup` | `internal/plugins/fib/kernel/fibkernel_test.go` | AC-4: ECMP via nexthop objects | |
| `TestFibVPPBackupHandling` | `internal/plugins/fib/vpp/fibvpp_test.go` | AC-12: VPP LFA/TI-LFA backup per C-2 | |

### Boundary Tests
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Metric | 0-4294967295 | 4294967295 | N/A (0=best) | N/A (uint32) |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `fib-kernel-vpp-parity` | `test/plugin/fib-kernel-vpp-parity.ci` | AC-10: kernel and VPP program the same route set for the same RIB | |
| `vpp-blackhole-drop` | `test/vpp/vpp-blackhole-drop.ci` | AC-11: a honored BLACKHOLE route becomes a VPP drop | |
| `vpp-fib-lfa-backup` | `test/vpp/vpp-fib-lfa-backup.ci` | AC-12: OSPF `fast-reroute` backup handling on VPP | |

## Files to Modify
- `internal/plugins/fib/kernel/nexthop_linux.go` -- Linux nexthop object management (AC-4)
- `internal/plugins/fib/kernel/backend_linux.go` -- kernel nexthop objects via netlink (AC-4)
- `internal/plugins/fib/vpp/backend.go` -- AC-12: carry `Backup` on `vppRichRoute`, and program it under C-2 (a)
- `internal/plugins/fib/vpp/fibvpp.go` -- AC-12: inspect `c.Backup` in `hasRichFields` and `changeToRichRoute`, with the warning under C-2 (b)
- `internal/plugins/fib/kernel/fibkernel_test.go`, `internal/plugins/fib/vpp/fibvpp_test.go`
- `test/plugin/fib-kernel-vpp-parity.ci`, `test/vpp/vpp-blackhole-drop.ci`, `test/vpp/vpp-fib-lfa-backup.ci`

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
- [ ] Scoped unit and functional tests for every touched package pass in the main checkout (no `./le verify` per `AGENTS.md`)

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
