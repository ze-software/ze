# Spec: vrf-8b-l3vpn-pe -- RFC 4364 BGP/MPLS IP VPN PE control plane

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | MPLS L3VPN PE control plane is post-release (`spec-vrf-0-umbrella.md`); Phase 8b builds on Phase 6 leaking and Phase 8a dataplane. |
| RFC gaps | - |
| Depends | spec-vrf-6-redistribution.md, spec-vrf-8a-l3vpn-dataplane.md |
| Phase | 8b |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 8b child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Lifts Phase 1's verify refusal on `route-distinguisher` and `route-target` inside `network { instance }`:

- **Shared RD/RT model:** one per-instance Route Distinguisher and Route-Target import/export/`both` model (storing separate import and export lists, shared with EVPN `spec-bgp-evpn-instance-route-targets.md`).
- **VPNv4/VPNv6 import/export:** reuse the existing VPN NLRI codec (`internal/component/bgp/plugins/nlri/vpn/register.go`) for PE route origination, RT-matched import into target instances, and label allocation wired to Phase 8a (`spec-vrf-8a-l3vpn-dataplane.md`).
- **Interop:** FRR remote PE interop on both Linux kernel and VPP (proven red with RT import reverted).

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - L3VPN umbrella scope
- [ ] `plan/post-release/features/spec-bgp-evpn-instance-route-targets.md` - shared RT model

### RFC Summaries
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPNs

## Current Behavior

- [x] `internal/component/bgp/plugins/nlri/vpn/register.go` - VPN NLRI codec already exists; RD/RT instance import/export does not.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| VPN NLRI codec | `internal/component/bgp/plugins/nlri/vpn/` | Encodes/decodes VPNv4/VPNv6 NLRIs | Reused for PE import/export |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Non-default instance with RD and RT `import`/`export`/`both` | Originates VPNv4/VPNv6 with export RTs and VPN label; imports matching RTs only |
| AC-2 | FRR remote PE interop on Linux kernel and VPP | End-to-end L3VPN forwarding across two instances; proven red with import reverted |

## TDD Test Plan

### Interop Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `l3vpn-pe-frr` | `test/interop/` (kernel & VPP) | AC-2 | |

## Files to Modify
- BGP PE RD/RT instance model, VPNv4/VPNv6 import/export, label allocation

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] FRR interop tests pass on both kernel and VPP
