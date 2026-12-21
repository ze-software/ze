# Spec: vrf-7-firewall-and-conntrack -- Single top-level firewall matching network-instance and conntrack zones

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 7 adds `from/to { network-instance }` matching, the full VyOS conntrack-zone fix, and completes the stateful LNS Surfprotect return path. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md, spec-vrf-6-redistribution.md |
| Phase | 7 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 7 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Keeps one top-level `firewall { ... }` block (owner choice, 2026-12-21) whose rules match on `network-instance`, and lifts Phase 3's verify refusal on firewall rules matching enslaved units (both exact interface names and wildcard patterns such as `eth0*`):

- **Top-level `firewall` matching:** support `from { network-instance <name>; }` and `to { network-instance <name>; }`.
- **Linux `iif` switch handling:** handle Linux reporting forwarded packets' `iif` as `<instance>` rather than `eth0.100` once enslaved, lifting Phase 3's refusal covering exact and wildcard interface matches on enslaved units.
- **Full VyOS conntrack-zone fix (Linux):** (1) original-direction-only `ct zone set <N>` in raw/prerouting so cross-instance replies match the original entry, (2) outgoing traffic zoning, and (3) a NAT chain preventing identical reply collisions from two instances. Helpers and `nf_conntrack_max` remain global under `system conntrack`.
- **Complete LNS Surfprotect return path:** combined with Phase 6's `next-table default` route, proves outbound subscriber traffic steered by `policy route` (`pref 100..999`) to `tun100` in `surfprotect` (`1001`) returns with stateful/NAT flows intact.
- **VPP backend:** resolve `from/to { network-instance <name> }` to the member VPP interfaces (`SwIfIndex` set) of that instance and attach top-level ACLs there (using `PERMIT_REFLECT` for stateful return traffic). Refuse `ct zone`, `ct timeout`, `system conntrack`, and non-default NAT44-ED at verify under `vpp` (NAT44-ED deferred to Phase 9, `spec-vrf-vpp-advanced.md`).

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - single top-level firewall and Exact-or-Reject Matrix
- [ ] `docs/architecture/firewall/fw-6-firewall-vpp.md` - VPP ACL lowering and NAT44-ED

### RFC Summaries
- [ ] N/A - firewall and conntrack dataplane policy.

## Current Behavior

- [x] `internal/plugins/firewall/vpp/backend_linux.go` (`nat44Enable`, `nat44AddDelOutputInterface`) - global NAT44-ED without per-instance isolation.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Top-level `firewall` | `internal/plugins/firewall/` | Single ruleset without `network-instance` match | Extends: `from/to { network-instance }`, Linux `iif` handling, VyOS conntrack-zone fix |
| VPP ACL lowering | `internal/plugins/firewall/vpp/` | Interface-attached ACLs | Extends: expands `network-instance` to member `SwIfIndex` set |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Top-level firewall rules matching `from/to { network-instance }` | Matches cleanly on Linux and VPP (expanded to member `SwIfIndex` set); Phase 3 exact/wildcard interface refusal lifted |
| AC-2 | Cross-instance stateful and NAT traffic on Linux (including identical reply addresses in two instances) | Original-direction `ct zone`, outgoing zoning, and reply-collision NAT chain preserve flows |
| AC-3 | End-to-end LNS Surfprotect return path (with Phase 6 `next-table default`) | Outbound subscriber traffic -> `tun100` in `surfprotect` (`1001`) and reply -> subscriber in `default` with conntrack/NAT intact |
| AC-4 | `ct zone`, `ct timeout`, `system conntrack`, or non-default NAT44-ED under `vpp` | Refused at config verify |

## TDD Test Plan

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-firewall-iif` | `test/firewall/ni-firewall-iif.ci` | AC-1, AC-2 (`option=needs-linux`) | |
| `ni-lns-return` | `test/plugin/ni-lns-return.ci` | AC-3 (`option=needs-linux`) | |

## Files to Modify
- `internal/plugins/firewall/` (nftables lowering, conntrack zones, YANG, verify)
- `internal/plugins/firewall/vpp/` (ACL expansion and verify refusals)

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Functional tests pass
