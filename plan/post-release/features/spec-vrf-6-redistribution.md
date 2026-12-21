# Spec: vrf-6-redistribution -- Cross-instance route leaking and static next-table

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P3 |
| Subsystem | forwarding |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 6 adds cross-instance leaking and static `next-table` routing after Phase 4 protocols run per instance. |
| RFC gaps | - |
| Depends | spec-vrf-4-protocols-and-services.md |
| Phase | 6 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 6 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Lifts Phase 1's verify refusal on nested `import` blocks inside `network { instance }`:

- **Cross-instance EventBus leaking:** per-family (IPv4/IPv6) import policy carrying explicit wire `TableID` and `NextHopTableID` (`254` = `default`, `0` = inherit owning `TableID`; `fib-vpp` maps `254 <-> VPP table 0`). Explicit table-tagged EventBus messages (never topic-prefix matching).
- **Static `next-table <instance>`:** native VPP table-lookup `FibPath` (`SwIfIndex = ~0`, zero next-hop, `FibPath.TableID = targetTable`) and Ze kernel `lwtunnel` patch (`deploy/kernel/runtime/patches/`, refused on stock distro kernels). Direct self-loops (`X -> X`) and exact-same-prefix cycles are refused at verify. **Overlapping two-way `next-table` routes** (e.g., `red` `0.0.0.0/0 -> default` and `default` `10.1.0.0/24 -> red`) are allowed, protected by the runtime recursion depth cap and mandatory non-deferrable bounce-drop tests.
- **LNS Surfprotect return-path routing half:** installs `next-table default` for subscriber pool prefixes inside `surfprotect` (`table 1001`). Full end-to-end stateful/NAT LNS return completes in Phase 7 (`spec-vrf-7-firewall-and-conntrack.md`) once the full VyOS conntrack-zone fix lands.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - leaking, `next-table`, and LNS return-path constraint
- [ ] `plan/post-release/features/spec-vrf-2-route-tables.md` - wire `TableID`/`NextHopTableID` contract

### RFC Summaries
- [ ] N/A - local cross-table route leaking.

## Current Behavior

- [x] `internal/component/sysrib/` and `internal/plugins/fib/vpp/` - table-addressed leaking and `next-table` land in Phase 2 (`spec-vrf-2-route-tables.md`); Phase 6 adds policy and static `next-table` control plane.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Wire `NextHopTableID` | Phase 2 (`spec-vrf-2-route-tables.md`) | `254` = `default`, `0` = inherit | Reused by cross-instance import leaking |
| Static `next-table` dataplane | Phase 2 / Phase 3 (`deploy/kernel/runtime/patches/`, `fib-vpp`) | Native table lookup + depth cap | Wired to static config and cycle validation |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Route leaked from `default` into `red` | Carries `NextHopTableID = 254` (`fib-vpp` maps `254 -> 0`), resolves next hop in `default`, and respects per-family import policy |
| AC-2 | Direct self-loop (`X -> X`) or exact-same-prefix `next-table` cycle | Refused at config verify |
| AC-3 | Overlapping two-way `next-table` (`red` `0.0.0.0/0 -> default`, `default` `10.1.0.0/24 -> red`) | Accepted at verify; unmatched bouncing packet drops cleanly at runtime depth cap on both Ze's patched kernel and VPP |
| AC-4 | `surfprotect` static `next-table default` for subscriber pool | Installs in table `1001` (stateful end-to-end return test completes in Phase 7) |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestNextTableCycleValidation` | `internal/plugins/static/validate_test.go` | AC-2, AC-3 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-leak-isolation` | `test/plugin/ni-leak-isolation.ci` | AC-1 (`option=needs-linux`) | |
| `vpp-ni-leak-next-table` | `test/vpp/vpp-ni-leak-next-table.ci` | AC-1, AC-3 on VPP | |
| `ni-next-table-bounce-drop` | `test/plugin/ni-next-table-bounce-drop.ci` | AC-3 mandatory non-deferrable (`option=needs-linux`) | |
| `vpp-next-table-bounce-drop` | `test/vpp/vpp-next-table-bounce-drop.ci` | AC-3 mandatory non-deferrable on VPP | |

## Files to Modify
- Cross-instance import policy wiring and `internal/plugins/static/` `next-table` validation/lowering

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Unit and functional tests pass, including both mandatory bounce-drop tests
