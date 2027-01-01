# Spec: ipsec-holds-before-the-interfaces

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P1 |
| Subsystem | ipsec |
| Release reason | A commit can send the traffic of a tunnel in the clear for the moment between the apply of the interfaces and that of IPsec |
| RFC gaps | - |
| Depends | `spec-ipsec-tunnel-traffic-never-in-clear` (it puts the holds into VPP) |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-01 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Written for `spec-ipsec-tunnel-traffic-never-in-clear`, which leaves this moment open. Everything here was read in the code on 1 January 2027. Nothing was run.

**The defect.** In a commit the interfaces apply before IPsec. A *hold* is the entry that drops the traffic of a tunnel while that is down (`docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, "The holds"). So for a moment there is a way out and no hold:

| The commit | What leaves in the clear |
|------------|--------------------------|
| Changes `vpn ipsec backend`, and with it `interface backend`, because Ze refuses two different dataplanes | The traffic of every tunnel, from the moment when the new dataplane forwards until IPsec has applied there. When the commit is refused, the same on the way back |
| Adds a tunnel together with the interface, the address or the route that its traffic takes out | The traffic of that tunnel, until IPsec has applied |

**Goal:** the new holds are in force before the first interface of the commit changes, on the dataplane that will forward. A refused commit has the earlier holds in force before the first interface goes back.

**What is known already:**
- The planner of a commit puts the interfaces first (`placeZone3Nodes`). `ApplyStage` orders a boot and not a commit.
- Ze has one IPsec backend loaded at a time (`applyReloadWithBackendSwitch`). It removes the rules of the old one before it loads the new one.
- VPP binds its rules to an interface, which has to exist first. So on VPP the goal needs a link that waits for its rules, as at a boot (`spec-ipsec-links-wait-for-the-spd`).
- `spec-refused-commit-changes-nothing-1-apply-order` orders the plugins that apply after the interfaces, and not this step.
- On Linux a change of the file while Ze is stopped has no such moment, once a boot puts the holds in first.
- Nothing outside IPsec may name IPsec. What runs before the interfaces is a registration.

## Required Reading

- [ ] `ai/doors/system.md`, `internal/component/ike/README.md`, `docs/architecture/ike/README.md`
- [ ] `docs/architecture/ike/ipsec-7-ikev2-engine.md` - "Tunnel traffic goes through the tunnel or is dropped", the table of moments
- [ ] `docs/architecture/config/apply-ordering.md` - the order of a commit

## Current Behavior

**Source files read:** (on 1 January 2027)
- [ ] `internal/component/ike/engine/apply.go` - `applyReloadWithBackendSwitch` takes the old rules out, loads the new backend, and applies

## Data Flow

### Entry Point
- A commit that changes the interfaces together with `vpn ipsec`.

### Transformation Path
1. The design fills it.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Transaction ↔ IPsec | A step before the interfaces, which IPsec registers | No |

### Integration Points
- `tunnelHolds` of the engine - gives the holds from the configuration alone.

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A commit that changes both backends | → | The step before the interfaces | `test/reload/ipsec-holds-before-the-interfaces.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A commit changes `vpn ipsec backend` and `interface backend`, with a host behind Ze sending. Accepted, and refused by another plugin | The traffic is dropped until a tunnel carries it, and is carried again at the end | None: no moment between the two dataplanes is in the clear |
| AC-2 | A commit adds a tunnel and the interface that its traffic leaves by, under `unmatched bypass` | The traffic of the tunnel is dropped until the tunnel is up, and then carried | Traffic that no tunnel names passes, as the configuration says |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestHoldsGoInBeforeTheInterfaces` | The order of a commit and of its way back | |

## Subsystems changed
- `internal/component/ike` - the holds before the interfaces. The design adds the directory of the step that a commit gains

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** - the lab counts clear packets in both commits of the Task. The design writes the other phases

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] AC-1 and AC-2 demonstrated
- [ ] The targeted tests pass: `./le test unit pkg path ./internal/component/ike/engine/` and `./le test functional reload`
