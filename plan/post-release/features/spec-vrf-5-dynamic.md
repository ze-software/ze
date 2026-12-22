# Spec: vrf-5-dynamic -- Dynamic network-instance hot reload and graceful drain

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 5 adds live hot reload of running protocols/listeners and graceful drain on instance deletion. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md, spec-vrf-management-listeners.md |
| Phase | 5 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 5 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Owns runtime hot reload, graceful drain, and non-disruptive deletion of active non-default `network { instance }` entries without disturbing `default`. Phase 3 owns both live transitions of the Linux local rule (`0 -> 1` and `1 -> 0`, including restoring `pref 0 lookup local` with `Protocol: unix.RTPROT_KERNEL`; `spec-vrf-3-linux-instances.md`) and VPP teardown ordering (`withdraw routes -> detach/delete interfaces -> ip_table_add_del(IsAdd: false)`; `spec-vrf.md`):

- **Non-disruptive add/delete:** adding or deleting a non-default instance on a running router must leave `default`'s routes, `iface` backend, and top-level `firewall` rules intact.
- **Graceful drain and hot reload:** drain per-instance BGP/IGP sessions and stop instance-scoped listeners before invoking Phase 3's teardown (which detaches devices and deletes VPP/Linux tables); hot-reload updated instance parameters without restarting `default`.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - dynamic lifecycle and AC-20
- [ ] `plan/post-release/features/spec-vrf-3-linux-instances.md` - owns the live move of the Linux local rule with the first and the last instance
- [ ] `plan/post-release/features/spec-vrf.md` - owns the VPP teardown ordering

### RFC Summaries
- [ ] N/A - lifecycle and teardown orchestration.

## Current Behavior

**Source files to read at design time:**
- [ ] `internal/plugins/iface/netlink/` and `internal/plugins/iface/vpp/` - runtime teardown and hot-reload paths.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Live `0 -> 1` / `1 -> 0` rule transitions & VPP teardown ordering | Phase 3 (`spec-vrf-3-linux-instances.md` for Linux, `spec-vrf.md` for VPP) | Linux: moves the local rule alone, between `0` and `1001`, and restores the one at `0` with `RTPROT_KERNEL`; the MPLS, policy and operator rules stay in place. VPP: ordered table teardown | Reused: Phase 5 triggers drain/listener stop before Phase 3's teardown and rule restoration |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Adding or deleting a non-default `network { instance }` on a running router | Zero deleted `default` routes, closed `iface` backend, or replaced top-level `firewall` rules |
| AC-2 | Deleting an active non-default instance with BGP/IGP sessions and listeners | Graceful drain and listener stop complete before invoking Phase 3's device/table teardown and rule restoration |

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
