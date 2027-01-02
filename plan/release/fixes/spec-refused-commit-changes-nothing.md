# Spec: refused-commit-changes-nothing

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | plugin |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | Umbrella only: the release fixes are in its four children. It owns no criterion, row or work of its own. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Thomas ruled on 2027-01-01 (`plan/records/ruling-refused-commit-changes-nothing.md`, and the row of that date in `docs/architecture/config/transaction-protocol.md`, "Design decisions"):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

**Cause that the children share.** A reload starts plugins and puts parts of the new config in use before every plugin has checked it. So a refused commit acts on the router, and its undo has no order.

The design judge refused the one draft of this work on 2027-01-01 and asked for this split. The children are implemented in this order, because each one needs the one before it.

| Child | Owns |
|-------|------|
| `plan/release/fixes/spec-refused-commit-changes-nothing-1-apply-order.md` | Plugins that apply whole sections apply in the order of their dependencies. What the commit stops comes first, or last when a kept plugin was using it. They go back in the reverse order, one at a time. A broken plugin restarts before the next one goes back, with section 14 of `docs/architecture/config/transaction-protocol.md`. Finding 2 for sections 1, 2, 9 and 15 of that page |
| `plan/release/fixes/spec-refused-commit-changes-nothing-2-plugins-that-act-because-they-run.md` | BGP listeners and GTSM, `connected`, `kernel`, the FIB writers (`fib-kernel`, `fib-vpp`, `fib-p4` and `fib-dummy`) and the boot count of OSPF act after the checks. Findings 1, 3 and 4 of the judge |
| `plan/release/fixes/spec-refused-commit-changes-nothing-3-start-on-the-running-config.md` | Every other plugin starts on the running config: the firewall, IKE, the lockout warning, plugins that were down, and the plugins of third parties. `test/plugin/ni-vpp-refused.ci`. Finding 2 for the pages about Stage 2 and for sections 5 and 13 of `docs/architecture/config/transaction-protocol.md`, and the questions C-1 and C-2 |
| `plan/release/fixes/spec-refused-commit-changes-nothing-4-pki-and-bus-before-the-checks.md` | Certificates and bus configuration come into use after the checks. Findings 5 and 6 |
| `plan/release/fixes/spec-ldp-follows-a-commit.md` | No child, and split from the first one on 2027-01-01. LDP has no undo, and does not start from a commit |
| `plan/release/fixes/spec-static-route-lost-with-its-proof.md` | No child, and what the ruling still needs after the four: a static route that is lost when the route that proved its gateway goes. Two of its cases are commits that fail |
| Elsewhere | What a running IKE leaves after a refused apply: `plan/post-release/features/spec-ipsec-refused-commit-restores-the-spd.md` |
| `plan/release/fixes/spec-commit-stopped-by-a-defect-is-undone.md` | No child. `commit confirmed`, when a Ze defect stops its apply part-way: the part that applied stays until the deadline, and `commit accept` can keep it. The ruling asks for an undo at once. `commit monitored` does that (`Window.tryMonitored` in `internal/component/config/confirm/monitored.go`), with a mechanism that `commit confirmed` can use |
| `plan/release/fixes/spec-commit-stopped-by-a-defect-is-undone.md` | No child. A panic inside `runTxCoordinatorWithDeferred` (`reloadConfig` in `internal/component/plugin/server/reload.go`) after some plugins applied. It leaves before the compensation is recorded, before the bus config is put back and before the running tree is set. The revert of a monitored or a confirmed commit then compares two equal trees and answers "no changes", so what applied stays. Read in the code, and no test shows it yet |
| No owner yet | C-3: `commit verify` does not ask a plugin that does not run. It applies nothing, so the ruling does not cover it. It needs a spec of its own |

## Required Reading

- [ ] The children's own Required Reading

## Current Behavior

**Source files read:** each child names its own.
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig`, which the four children change

## Data Flow

### Entry Point
- See the children.

### Transformation Path
1. See the children.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| See the children | - | - |

### Integration Points
- See the children.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| See the children | → | - | - |

## Acceptance Criteria

None of its own: every criterion is in a child.

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates |
|------|------|-----------|
| See the children | - | - |

## Subsystems changed

None: this umbrella changes nothing itself.

## Implementation Steps

1. Child 1, then 2, 3 and 4. This file leaves with the last one.

## Checklist

- [ ] Tests written: in each child, none here
- [ ] Tests FAIL: in each child, none here
- [ ] Tests PASS: in each child, and `./le test functional reload` after the last one
- [ ] The four children are closed
- [ ] C-3 has a spec of its own
