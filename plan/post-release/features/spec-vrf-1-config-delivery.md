# Spec: vrf-1-config-delivery -- Network instance schema, nested delivery, and phased refusals

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P3 |
| Subsystem | config-cli |
| Release reason | Network instances are post-release (`spec-vrf-0-umbrella.md`); Phase 1 delivers schema, nested config delivery, and verdict walking while refusing unimplemented blocks so no config is silently accepted. |
| RFC gaps | - |
| Depends | - |
| Phase | 1 |
| Handoff | - |
| Updated | 2026-12-21 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Phase 1 child of `plan/post-release/features/spec-vrf-0-umbrella.md`. Delivers the configuration schema, registry, nested list delivery mechanism, `DataPlaneFeature` nested walk, and instance-first CLI grammar for `network { instance <name> { ... } }`:

- **Schema and registry:** `network { instance <name> { table <1000..1999>; interface [ ... ]; bgp { ... }; ospf { ... }; isis { ... }; static { ... }; import { ... }; route-distinguisher ...; route-target { ... }; } }`.
- **Instance validation:** instance names must be 1..15 bytes (Linux `IFNAMSIZ-1`), must not be the reserved names `default` or `all`, and must not collide with any configured interface name. Each non-default instance requires a unique manual `table` ID in `iprule.VRFTables` (`1000..1999`). No interface unit may appear in more than one instance.
- **Nested list config delivery:** extend the config loader so it walks inside `network { instance <name> }` list entries and delivers nested component subtrees once their owning phase activates.
- **`DataPlaneFeature` nested walk:** extend `dataplane_verdict.go` / `backend_gate.go` so kernel-only features inside a nested `network { instance }` are evaluated and refused under `vpp`.
- **Instance-first CLI grammar:** add grammar routes for `show network instance`, `show network instance <name> <command>`, `clear network instance <name> <command>`, and `request network instance <name> <command>`.
- **Phased silent-gap refusals (mandatory):** no committed configuration may appear accepted while doing nothing:
  - Phase 1 refuses **any named `network { instance <name> }` block** at verify until Phase 3 (`spec-vrf.md`) creates VRF devices and tables.
  - Refuses nested `bgp`, `ospf`, `isis`, and `static` blocks inside a non-default instance until Phase 4 (`spec-vrf-4-protocols-and-services.md`).
  - Refuses nested `import` blocks until Phase 6 (`spec-vrf-6-redistribution.md`).
  - Refuses `route-distinguisher` and `route-target` until Phase 8b (`spec-vrf-8b-l3vpn-pe.md`).
  - Each later phase lifts only its own verify refusal once its implementation lands.

## Required Reading

### Architecture Docs
- [ ] `plan/post-release/features/spec-vrf-0-umbrella.md` - shared architecture and Phase 1..9 order
- [ ] `docs/architecture/config/syntax.md` - YANG list grammar and validation conventions
- [ ] `docs/architecture/cli/command-namespacing.md` - `show`/`clear`/`request network instance` naming

### RFC Summaries
- [ ] N/A - configuration schema and loader infrastructure.

## Current Behavior

**Source files verified / to read at design time:**
- [ ] `internal/component/config/dataplane_verdict.go` and `backend_gate.go` - do not walk inside list entries for nested components or `DataPlaneFeature`.
- [x] `internal/core/iprule/iprule.go` (`VRFTables`) - reserves `1000..1999`.

## Existing Mechanisms

| Mechanism | Where | What it does today | This spec |
|-----------|-------|--------------------|-----------|
| Reserved VRF table range | `internal/core/iprule/iprule.go` | Reserves `1000..1999` | Reuses for `network { instance }` validation |
| Config loader & verdict gate | `internal/component/config/` (`dataplane_verdict.go`) | Walks top-level containers only | Extends to walk inside `network { instance <name> }` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-----------|
| AC-1 | Invalid instance name (`default`, `all`, > 15 bytes, interface clash), table outside `1000..1999`, duplicated table, or unit in two instances | Refused at config verify and `ze config validate` |
| AC-2 | Any named `network { instance <name> }` committed during Phase 1 | Refused at verify until Phase 3 lifts the refusal (no silent no-op acceptance) |
| AC-3 | Nested `bgp`/`ospf`/`isis`/`static`, `import`, or `route-distinguisher`/`route-target` inside a non-default instance | Refused at verify until Phases 4, 6, and 8b respectively |
| AC-4 | Kernel-only `DataPlaneFeature` inside a nested instance under `interface backend vpp` | Caught by the nested verdict walk and refused |
| AC-5 | `show`/`clear`/`request network instance <name> ...` grammar | Registered and parses cleanly; default keeps bare commands |

## TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestNetworkInstanceSchemaValidation` | `internal/component/config/network_instance_test.go` | AC-1 | |
| `TestNetworkInstancePhasedRefusals` | `internal/component/config/network_instance_test.go` | AC-2, AC-3 | |
| `TestDataPlaneVerdictNestedWalk` | `internal/component/config/dataplane_verdict_test.go` | AC-4 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `ni-config-refusals` | `test/parse/ni-config-refusals.ci` | AC-1, AC-2, AC-3, AC-4 | |

## Files to Modify
- `internal/component/config/` (`dataplane_verdict.go`, `backend_gate.go`, loader, `network { instance }` YANG and registry)
- CLI grammar registration for `show`/`clear`/`request network instance`

## Checklist
- [ ] Full `/ze-spec` DESIGN completed (including `## Design documents` verdicts) before promotion to `ready`
- [ ] Unit and `test/parse/ni-config-refusals.ci` tests pass
