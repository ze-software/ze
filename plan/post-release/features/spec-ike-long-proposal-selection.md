# Spec: ike-long-proposal-selection

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | IPsec ships Experimental in the first release under the owner's scope rule, so this is post-release work. |
| Scope | protocol |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

As responder, Ze can refuse an IKE offer that holds its configured suite.
`appendIKECombinations` (`internal/component/ike/engine/initiator.go`) turns one
wire proposal into the list of its transform combinations and stops at 64
(`maxIKECombinations`), with ENCR turning slowest. An offer of ENCR AES-128 and
AES-256 with 4 PRF, 4 INTEG and 4 D-H transforms spends all 64 on AES-128. A
policy of AES-256 then answers NO_PROPOSAL_CHOSEN, and nothing is logged about
the combinations left out. The defect was read in the code and not run. The
audit of RFC7296-3.3.6-5 found it, and that verdict is `weak` until it is fixed.

RFC 7296 Section 3.3.6, on a transform the responder does not understand: "other
transforms with the same Transform Type are processed as usual."

The goal: an offer of any length is accepted when it holds a configured suite,
and the work an unauthenticated peer can cause stays bounded.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/ike/ipsec-6-ikev2-crypto.md` - proposal negotiation
- [ ] `docs/architecture/ike/ipsec-14-responder.md` - the unauthenticated IKE_SA_INIT path

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc7296.md` - RFC7296-3.3.6-5, RFC7296-2.7-1

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/ike/engine/initiator.go` - `wireProposalsToIKE`, `appendIKECombinations`
- [ ] `internal/component/ike/crypto/proposal.go` - `NegotiateIKE`, `negotiateIKE`

**Behavior to preserve:** the peer's order of preference decides between two suites Ze accepts, and the reason reported for a refusal.

**Behavior to change:** a combination past the 64th is never compared with the policy.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The expansion | `initiator.go`, `appendIKECombinations` | Lists up to 64 combinations of one proposal | replaces: matching each transform type against the local policy needs no product and no cap |
| The selection loop | `crypto/proposal.go`, `negotiateIKE` | Compares each listed combination with each local proposal | extends: to be decided at design |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- An IKE_SA_INIT request, or a CREATE_CHILD_SA request that rekeys the IKE SA

### Transformation Path
1. The SA payload is parsed into wire proposals
2. `wireProposalsToIKE` expands them, and `crypto.NegotiateIKE` picks one

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| IKE peer to Ze | The SA payload of an unauthenticated request | No |

### Integration Points
- `crypto.NegotiateIKE`, `crypto.VerifyAcceptedIKE`

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No duplicated functionality (extends existing, does not recreate) | No | design |

## Risks & Assumptions

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | An unbounded product lets an unauthenticated peer buy CPU time | a benchmark of the largest SA payload | match per transform type, which grows with the sum and not the product |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | IKE SA negotiation, both roles |
| How is it reverted? | single commit revert |
| Who else touches this path? | `spec-ike-missing-transforms`, `spec-ike-post-quantum` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| An IKE_SA_INIT request with a long proposal | → | the selection | to be named at design |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | ENCR AES-128 and AES-256, 4 PRF, 4 INTEG and 4 D-H in one proposal, policy AES-256 | Ze answers with AES-256 | none |
| AC-2 | ENCR with an unknown id first, then an understood one, and 4 PRF, 4 INTEG and 4 D-H | Ze answers with the understood ENCR; the test carries the RFC7296-3.3.6-5 positive tag, and the verdict is judged again | none |
| AC-3 | The largest SA payload Ze accepts | The work grows with the number of transforms, not with their product | none |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| to be named at design | `internal/component/ike/engine/rfc7296_unknown_transform_test.go` | AC-1, AC-2, red before the fix | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| to be named at design | `test/interop-ipsec/scenarios/` | strongSwan | a long offer from another implementation is accepted | |

## Files to Modify
- `internal/component/ike/engine/initiator.go` - `appendIKECombinations`
- `internal/component/ike/crypto/proposal.go` - `negotiateIKE`

## Files to Create
- none expected

## Implementation Steps

1. **Phase: Wiring** -- the AC-1 and AC-2 tests, red
2. **Phase: Selection** -- match per transform type, then remove the cap

## Checklist

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] `./le test unit pkg path ./internal/component/ike/engine run 'TestRFC7296'`, and `./le test integration interop-ipsec` for the named scenario

### Closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `silent-fall-through.md` | 2026-12-30 | `appendIKECombinations`, `maxIKECombinations` (`ike/engine/initiator.go`) |
