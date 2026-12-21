# Spec: vrf-5-dynamic -- Dynamic network-instance lifecycle and live MPLS rule reprioritization

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 5 adds live add/delete, drain, hot reload, and safe rule restoration when the last non-default instance is removed. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md, spec-vrf-management-listeners.md |
| Phase | 5 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 5 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Owns runtime creation, hot reload, graceful drain, and deletion of non-default `network { instance }` entries without disturbing `default`:

- **Non-disruptive add/delete:** adding or deleting a non-default instance on a running router must leave `default`'s routes, `iface` backend, and top-level `firewall` rules intact.
- **Live-router MPLS rule reprioritization (`internal/plugins/fib/kernel/mplscontext_linux.go`):**
  - On `0 -> 1` non-default instance: install `pref 1000 l3mdev` and `pref 1001 lookup local`, reprioritize MPLS rules (`1`/`2` -> `1010`/`1011`) inside `mplsContextState.mu` by deleting each old selector before adding the replacement (because `ensureMPLSSelector` refuses a second rule for the same table, while keeping a guard active fail-closed), then remove `pref 0 lookup local`.
  - On `1 -> 0` non-default instances: restore `pref 0 lookup local` marked with **`Protocol: unix.RTPROT_KERNEL`** (otherwise `ensureMPLSSelector`'s kernel-local exemption refuses it) **before** deleting `pref 1001` and `pref 1000` (make-before-break so local delivery never drops), then reprioritize MPLS rules back from `1010`/`1011` to `1`/`2` under `mplsContextState.mu` (deleting each old selector before adding its replacement).
- **VPP teardown ordering:** withdraw routes and detach/delete interfaces (including `pipe` `cross-connect` pairs and LCP shadows) before calling `ip_table_add_del(IsAdd: false)`.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - dynamic lifecycle and AC-20
- [ ] `docs/architecture/mpls/mpls-kernel.md` - MPLS context/guard rules

### RFC Summaries
- [ ] N/A - lifecycle and kernel rule transitions.

## Current Behavior

**Source files verified:**
- [x] `internal/plugins/fib/kernel/mplscontext_linux.go` (`ensureMPLSSelector`) - refuses a second selector rule for the same `key.tableID` (`unix.EEXIST`) and exempts only `Priority == 0 && Table == unix.RT_TABLE_LOCAL && Protocol == unix.RTPROT_KERNEL`.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| `mplsContextState.mu` & `ensureMPLSSelector` | `internal/plugins/fib/kernel/mplscontext_linux.go` | Fixed priorities `1`/`2`; rejects duplicate table selector | Extends: live swap helper deleting old selector before adding new, and restoring `pref 0` with `RTPROT_KERNEL` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Adding or deleting a non-default `network { instance }` on a running router | Zero deleted `default` routes, closed `iface` backend, or replaced top-level `firewall` rules |
| AC-2 | `0 -> 1` and `1 -> 0` non-default instance transitions with active MPLS contexts | Live reprioritization succeeds without tripping duplicate-table errors; restored `pref 0 lookup local` carries `Protocol: unix.RTPROT_KERNEL`; zero local-delivery drop window |
| AC-3 | Deleting a non-default VPP instance | Routes withdrawn and interfaces detached/deleted before `ip_table_add_del(IsAdd: false)` |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestMPLSContextLiveReprioritizeAndKernelLocalRestore` | `internal/plugins/fib/kernel/mplscontext_test.go` | AC-2 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-dynamic` | `test/plugin/ni-dynamic.ci` | AC-1, AC-2 (`option=needs-linux`) | |

## Files to Modify
- `internal/plugins/fib/kernel/mplscontext_linux.go`
- `internal/plugins/iface/netlink/` and `internal/plugins/iface/vpp/` lifecycle teardown

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Unit and `test/plugin/ni-dynamic.ci` tests pass
