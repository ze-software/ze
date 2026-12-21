# Spec: vrf-5-dynamic -- Dynamic network-instance hot reload, graceful drain, and VPP teardown

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 5 adds live hot reload of running protocols/listeners, graceful drain on instance deletion, and VPP teardown ordering. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md, spec-vrf-management-listeners.md |
| Phase | 5 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 5 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Owns runtime hot reload, graceful drain, and deletion of active non-default `network { instance }` entries without disturbing `default`. Live Linux FIB/MPLS rule transitions (`0 -> 1` and `1 -> 0`, including restoring `pref 0 lookup local` with `Protocol: unix.RTPROT_KERNEL`) are owned wholly by Phase 3 (`spec-vrf.md`):

- **Non-disruptive add/delete:** adding or deleting a non-default instance on a running router must leave `default`'s routes, `iface` backend, and top-level `firewall` rules intact.
- **Graceful drain and hot reload:** drain per-instance BGP/IGP sessions and stop instance-scoped listeners before detaching devices on delete; hot-reload updated instance parameters without restarting `default`.
- **VPP teardown ordering:** withdraw routes and detach/delete interfaces (including `pipe` `cross-connect` pairs and LCP shadows) before calling `ip_table_add_del(IsAdd: false)`.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - dynamic lifecycle and AC-20
- [ ] `plan/post-release/features/spec-vrf.md` - Phase 3 owns live `0 -> 1` and `1 -> 0` Linux FIB/MPLS rule transitions

### RFC Summaries
- [ ] N/A - lifecycle and teardown orchestration.

## Current Behavior

**Source files to read at design time:**
- [ ] `internal/plugins/iface/netlink/` and `internal/plugins/iface/vpp/` - runtime teardown and hot-reload paths.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Live `0 -> 1` and `1 -> 0` rule transitions | Phase 3 (`spec-vrf.md`) | Handles MPLS swap and `RTPROT_KERNEL` restore | Reused: Phase 5 triggers teardown/drain before Phase 3 restores rules |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Adding or deleting a non-default `network { instance }` on a running router | Zero deleted `default` routes, closed `iface` backend, or replaced top-level `firewall` rules |
| AC-2 | Deleting an active non-default instance with BGP/IGP sessions and listeners | Graceful drain and listener stop complete before device detach and Phase 3 rule restoration |
| AC-3 | Deleting a non-default VPP instance | Routes withdrawn and interfaces detached/deleted before `ip_table_add_del(IsAdd: false)` |

## TDD Test Plan

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-dynamic` | `test/plugin/ni-dynamic.ci` | AC-1, AC-2 (`option=needs-linux`) | |

## Files to Modify
- `internal/plugins/iface/netlink/` and `internal/plugins/iface/vpp/` lifecycle teardown and hot-reload orchestration

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] `test/plugin/ni-dynamic.ci` passes
