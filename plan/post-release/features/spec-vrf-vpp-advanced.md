# Spec: vrf-vpp-advanced -- Deferred VPP v26.06 network-instance features

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Option A (owner choice, 2026-12-21) keeps unproven VPP v26.06 behaviors refused at verify in Phase 2/Phase 7; this spec tracks the spike, design, and implementation to support them properly. |
| RFC gaps | - |
| Depends | spec-vrf-0-umbrella.md, spec-vrf.md |
| Phase | 9 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 9 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. During the 2026-12-21 audit of VRF specs, five Opus reviewers inspected VPP's current development source and flagged four behaviors that either do not work with VPP `pipe` or are unverified on Ze's pinned VPP `v26.06` (`ze-vpp-deployment`). Under **Option A** (owner choice, 2026-12-21), Phases 2 and 7 refuse these four behaviors at config verify under `vpp` rather than shipping silent bugs or floods.

This spec owns **spiking on pinned VPP `v26.06`**, choosing the exact VPP primitive for each item, implementing it, and removing each corresponding verify-time refusal only after its `v26.06` functional test passes:

1. **VLAN multiplexing (`vlan-id` units) on `interface cross-connect` under `vpp`.** Confirmed on pinned VPP `v26.06`: `pipe` creates `pipeN.0` and `pipeN.1` directly as sub-interfaces and explicitly states `"we do not support the tagged traffic"`. Therefore VLAN multiplexing on `cross-connect` under `vpp` **cannot** use `pipe` — design an alternative VPP primitive (e.g., loopback/BVI, `memif` pair, or explicit multi-`pipe` lowering) or record a permanent backend limitation with owner approval.
2. **3+ `network { instance }` bridging over `interface bridge` + `interface cross-connect` under `vpp`.** Reviewers warned that attaching `pipe` ports to a VPP bridge domain may flood every packet instead of unicast-switching by learned MAC. Verify MAC learning vs flooding on pinned `v26.06` (`ze-vpp-deployment`); widen `list bridge` to `ze:backend "kernel vpp"` and lift the Phase 2 verify refusal only when unicast forwarding works without flooding.
3. **BGP / dynamic routing and LCP TAP mirroring across `interface cross-connect` under `vpp`.** Verify whether `lcp_itf_pair_add_del` accepts `pipe` sub-interfaces on pinned `v26.06` and delivers BGP TCP/179 packets (preserving TTL/GTSM) across the `cross-connect`. If unsupported, select an alternative primitive (e.g., host-side `veth` or `memif`/TAP pair) for dynamic peering across a VPP `cross-connect`.
4. **Per-`network-instance` VPP NAT44-ED.** `internal/plugins/firewall/vpp/backend_linux.go` enables NAT44-ED globally with output-interface binding and does not isolate translations per VRF. Verify pinned `v26.06` `nat44_ed` multi-VRF APIs (`nat44_ed_add_del_vrf_table`, `nat44_ed_add_del_vrf_route`, `nat44_ed_plugin_enable_disable`, `nat44_add_del_address_range` `VrfID`), design full per-instance NAT isolation (including overlapping private subnets across two instances), and lift the Phase 7 verify-time refusal.

## Required Reading

### Architecture Docs
- [ ] `docs/research/vpp-deployment-reference.md` - pinned VPP `v26.06` commit and LCP facts
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP NAT44-ED and ACL lowering
- [ ] `docs/features/interfaces.md` - `cross-connect` and `bridge` interface contracts
- [ ] `plan/post-release/features/spec-vrf.md` - Phase 2 Option A refusals this spec lifts

### RFC Summaries
- [ ] N/A - VPP dataplane mechanisms, not wire protocols.

## Current Behavior (MANDATORY)

**Source files read:**
- [x] `internal/plugins/iface/vpp/ifacevpp.go` - implements `CreateBridge` (`BridgeDomainAddDelV2`) and `BridgeAddPort` / `BridgeDelPort` (`SwInterfaceSetL2Bridge`); `CreateVeth` returns `errNotSupported`.
- [x] `internal/plugins/firewall/vpp/backend_linux.go` (lines 499-560) - `nat44Enable`, `nat44AddDelAddressRange`, `nat44AddDelStaticMapping`, and `nat44AddDelOutputInterface` do not isolate per-instance NAT tables or configure VRF-specific NAT routes.
- [ ] Pinned VPP `v26.06` source (`src/vnet/devices/pipe/` — `"we do not support the tagged traffic"` confirmed on `v26.06`; read `src/plugins/linux-cp/` and `src/plugins/nat/nat44-ed/` directly at design time before choosing primitives for items 2-4).

**Behavior to preserve:**
- Phase 2 untagged 2-instance VPP `pipe` `cross-connect` and Phase 2/7 verify-time refusals stay in place until each item's `v26.06` test passes.

**Behavior to change:**
- Replace each Option A verify-time refusal with a verified pinned-`v26.06` implementation, one item at a time.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| VPP `pipe` `cross-connect` | `internal/plugins/iface/vpp/` (Phase 2) | Supports untagged 2-instance point-to-point L3 links; refuses VLANs, bridging, and BGP/LCP | Extends or supplements with verified `v26.06` primitive for items 1-3 |
| VPP bridge domains | `internal/plugins/iface/vpp/ifacevpp.go` `CreateBridge` / `BridgeAddPort` | Implements `BridgeDomainAddDelV2` and `SwInterfaceSetL2Bridge`; `list bridge` stays `kernel`-only pending item 2 | Extends: widens `list bridge` to `kernel vpp` once MAC learning on `v26.06` is proven |
| VPP NAT44-ED backend | `internal/plugins/firewall/vpp/backend_linux.go` | Global NAT44-ED with output interface; non-default instances refused in Phase 7 | Extends: multi-instance NAT44-ED isolation (item 4) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | Pinned VPP `v26.06` spike recorded in `docs/research/vpp-deployment-reference.md` `## Facts` | All four items verified against Ze's pinned `v26.06` source and `ze-vpp-deployment` container, not development HEAD |
| AC-2 | `vlan-id` units on `interface cross-connect` under `vpp` | Either carries tagged traffic cleanly per VLAN unit across two instances on `v26.06`, or records an owner-approved permanent refusal with reason |
| AC-3 | 3+ `network { instance }` linked via `interface bridge` + `cross-connect` under `vpp` | Unicast traffic switches by learned MAC (not flooded to third instance, proven with packet counters) and `list bridge` widens to `kernel vpp` |
| AC-4 | BGP session across an `interface cross-connect` under `vpp` | Session establishes (`Established`) with TTL/GTSM intact and routes install into each instance's VPP table |
| AC-5 | NAT44-ED in two non-default instances with overlapping private subnets under `vpp` | Translations stay isolated per instance with return traffic returning to the right instance; Phase 7 verify refusal removed |

## TDD Test Plan

### Functional Tests (against pinned VPP `v26.06` in `ze-vpp-deployment`)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `vpp-cc-vlan` | `test/vpp/vpp-cc-vlan.ci` | AC-2: VLAN-multiplexed `cross-connect` between two pairs of instances | |
| `vpp-cc-bridge-3ni` | `test/vpp/vpp-cc-bridge-3ni.ci` | AC-3: 3-instance `bridge` + `cross-connect` proving learned unicast (no flood to third port) | |
| `vpp-cc-bgp` | `test/vpp/vpp-cc-bgp.ci` | AC-4: BGP peering across VPP `cross-connect` between two instances | |
| `vpp-nat44-multi-ni` | `test/vpp/vpp-nat44-multi-ni.ci` | AC-5: overlapping private subnets NAT44-ED in two non-default instances | |

## Files to Modify
- `internal/plugins/iface/vpp/` and `internal/component/iface/yang/ze-iface-conf.yang` - items 1-3, widen `list bridge` to `kernel vpp`, lift Phase 2 refusals
- `internal/plugins/firewall/vpp/` - item 4, lift Phase 7 NAT44-ED refusal
- `docs/research/vpp-deployment-reference.md` - pinned `v26.06` spike facts

## Checklist
- [ ] Pinned VPP `v26.06` spike completed for all 4 items before choosing primitives
- [ ] Each verify-time refusal lifted only after its `test/vpp/*.ci` test passes
