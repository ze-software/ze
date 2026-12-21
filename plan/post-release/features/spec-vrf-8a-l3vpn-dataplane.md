# Spec: vrf-8a-l3vpn-dataplane -- MPLS L3VPN dataplane on Linux kernel and VPP

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | mpls |
| Release reason | MPLS L3VPN is post-release (`spec-vrf-0-umbrella.md`); Phase 8a delivers label-pop-into-VRF and `[transport, vpn]` label stacking ahead of the Phase 8b PE control plane. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md |
| Phase | 8a |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 8a child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Owns the MPLS L3VPN dataplane on both backends:

- **Linux kernel:** MPLS label-pop-into-VRF delivery and `[transport, vpn]` two-label stacking for L3VPN packets.
- **VPP (`internal/plugins/fib/vpp/mpls.go`):** replace fixed `labelRoute.ipTableID = f.ipTableID` with a per-instance pop table ID so VPN labels terminate directly in their owning VRF table.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/mpls/mpls-kernel.md` - Linux MPLS forwarding and context rules
- [ ] `docs/architecture/fib/fib-vpp-route-ownership.md` - VPP route and label ownership

### RFC Summaries
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPNs

## Current Behavior

- [x] `internal/plugins/fib/vpp/mpls.go` - `labelRoute.ipTableID` is fixed to `f.ipTableID` instead of a per-VRF pop table.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| `govppMPLSBackend` | `internal/plugins/fib/vpp/mpls.go` | Fixed `f.ipTableID` | Extends: per-instance `labelRoute.ipTableID` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Ingress labelled packet on Linux kernel | Pops VPN label and delivers/looks up in the target `network { instance }` table; egress stacks `[transport, vpn]` labels |
| AC-2 | Ingress labelled packet on VPP | Terminates VPN label into the per-instance `labelRoute.ipTableID` |

## TDD Test Plan

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-l3vpn-dataplane` | `test/plugin/ni-l3vpn-dataplane.ci` | AC-1 (`option=needs-linux`) | |
| `vpp-ni-l3vpn-dataplane` | `test/vpp/vpp-ni-l3vpn-dataplane.ci` | AC-2 | |

## Files to Modify
- `internal/plugins/fib/kernel/` (MPLS pop-into-VRF and label stacking)
- `internal/plugins/fib/vpp/mpls.go` (per-instance `labelRoute.ipTableID`)

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Kernel and VPP dataplane tests pass
