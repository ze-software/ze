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
| Updated | 2026-12-25 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 8b child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Lifts Phase 1's verify refusal on `route-distinguisher` and `route-target` inside `network { instance }`:

- **Shared RD/RT model:** one per-instance Route Distinguisher and Route-Target import/export/`both` model (storing separate import and export lists, shared with EVPN `spec-bgp-evpn-instance-route-targets.md`).
- **Single VRF-aware `bgp-rib` RT import/export (Option B2, `plan/records/ruling-vrf-single-process-protocols.md`):** the single VRF-aware `bgp-rib` process holds `default` (VPNv4/VPNv6) alongside per-VRF tables, performing direct in-memory Route-Target import and export. Reuse the existing VPN NLRI codec (`internal/component/bgp/plugins/nlri/vpn/register.go`) for PE route origination, RT-matched import into target instances, and label allocation wired to Phase 8a (`spec-vrf-8a-l3vpn-dataplane.md`).
- **Zero-copy `attrpool.Handle` attribute preservation:** VPNv4/VPNv6 <-> CE BGP import and export reuse `attrpool.Handle` references in place inside `bgp-rib`, preserving RFC 4364 Section 4.3.6 BGP path attributes across the backbone and CE BGP boundary without copying or dropping attributes.
- **Non-BGP customer VRFs:** customer VRFs configured with `route-distinguisher` and `route-target` plus static, connected, or OSPF routes — with no `bgp { }` block inside the instance — are served through the exact same `bgp-rib` RT table wired to `locrib`'s `TableSet.Table(tableID)` (`internal/core/rib/locrib/table_set.go`), so imported VPN routes install into that VRF's Loc-RIB table and local VRF routes export to `default` VPNv4/VPNv6 without requiring customer BGP.
- **Interop:** FRR remote PE interop on both Linux kernel and VPP (proven red with RT import reverted).

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - L3VPN umbrella scope
- [ ] `plan/records/ruling-vrf-single-process-protocols.md` - Option B2 single VRF-aware `bgp-rib` ruling
- [ ] `docs/architecture/plugin/rib-storage-design.md` - `bgp-rib` storage and `attrpool.Handle` model
- [ ] `plan/post-release/features/spec-bgp-evpn-instance-route-targets.md` - shared RT model

### RFC Summaries
- [ ] `standards/rfc/short/rfc4364.md` - BGP/MPLS IP VPNs

## Current Behavior

- [x] `internal/component/bgp/plugins/nlri/vpn/register.go` - VPN NLRI codec already exists; RD/RT instance import/export does not.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| VPN NLRI codec | `internal/component/bgp/plugins/nlri/vpn/` | Encodes/decodes VPNv4/VPNv6 NLRIs | Reused for PE import/export |
| Single VRF-aware `bgp-rib` and `attrpool.Handle` | `internal/component/bgp/plugins/rib/`, `internal/component/bgp/attrpool/handle.go` (Option B2, `plan/records/ruling-vrf-single-process-protocols.md`) | Phase 4 runs one VRF-aware `bgp-rib` holding `default` alongside per-VRF tables backed by shared `attrpool` handles | Extends: direct in-memory RT import/export between `default` VPNv4/VPNv6 and per-VRF tables, reusing `attrpool.Handle`s zero-copy to preserve RFC 4364 Section 4.3.6 BGP attributes across VPNv4 <-> CE BGP |
| Per-table Loc-RIB (`TableSet.Table(tableID)`) | `internal/core/rib/locrib/table_set.go` (`TableSet.Table`), `default.go` (`DefaultTables`) | Holds one `*locrib.RIB` per route table (`254` and `1000..1999`) | Reused: wires non-BGP customer VRFs (RD/RT + static/connected/OSPF, no `bgp { }` block) through the exact same `bgp-rib` RT import/export table |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Non-default instance with RD and RT `import`/`export`/`both` | Single VRF-aware `bgp-rib` originates VPNv4/VPNv6 in `default` with export RTs and VPN label, and performs direct in-memory import of matching RTs only into the target VRF table |
| AC-2 | Customer VRF with CE BGP peer exchanging routes across VPNv4/VPNv6 | Direct in-memory import/export inside `bgp-rib` reuses `attrpool.Handle`s zero-copy and preserves RFC 4364 Section 4.3.6 BGP path attributes across VPNv4 <-> CE BGP |
| AC-3 | Non-BGP customer VRF (RD/RT + static, connected, or OSPF routes, with no `bgp { }` block) | Served through the exact same `bgp-rib` RT table wired to `locrib`'s `TableSet.Table(tableID)`: local VRF routes export as VPNv4/VPNv6 in `default`, and RT-matched VPN routes install into the VRF's Loc-RIB table |
| AC-4 | FRR remote PE interop on Linux kernel and VPP | End-to-end L3VPN forwarding across two instances; proven red with import reverted |

## TDD Test Plan

### Interop Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `l3vpn-pe-frr` | `test/interop/` (kernel & VPP) | AC-4 | |

## Files to Modify
- BGP PE RD/RT instance model, VPNv4/VPNv6 import/export, label allocation

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] FRR interop tests pass on both kernel and VPP
