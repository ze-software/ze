# Spec: rfcgate-1b-rfc7296-pilot-deferred-child-rekey-refusal-proof

<!-- DESIGN-TIME template: everything that must exist BEFORE code is written.
     The closure half (Implementation Summary, Audit, Goal Validation, Review
     Gate, Pre-Commit Verification, Mistake Log) lives in
     plan/templates/TEMPLATE-CLOSURE.md and is APPENDED by /ze-close at step 1.
     Do not copy it in advance: sections copied 300 lines ahead of their use
     reach closure untouched, the ones created when needed get filled. -->

| Field | Value |
|-------|-------|
| Status | blocked |
| Priority | P3 |
| Subsystem | ipsec |
| Release reason | IKEv2 ships Experimental in the first release under the owner's scope rule, so this is post-release work. |
| Scope | protocol |
| Depends | - (live-SA versus test-seam design decision remains blocked below) |
| Phase | - |
| Updated | 2026-08-05 |

<!-- Scope drives which optional blocks below apply. Say which one this is, so
     an absent section reads as "inapplicable" rather than "skipped".
     The file's DIRECTORY carries the release bucket: plan/immediate/ for a defect
     an operator meets, plan/pre-release/ for work the release cannot go out
     without, plan/ for everything else (plan/README.md). -->

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Provenance.** Deferred out of the rfcgate-1b RFC 7296 pilot spec (work package
WP-3), rows dated 2026-07-31 in the retired deferral shard "rfcgate-1b-rfc7296-pilot". That spec is
closed and its shard is deleted, so this file is the tracker now. WP-3's design named both
carriers. The WP-3 residuals handover that held the detail (added in `beb3db8ccb`, deleted
2026-10-10) is replaced by this file: its blocker is stated below, and its one owner question,
RFC 7296 Section 2.21.2, is answered: keep the IKE SA up.

**The problem.** A refused Child SA rekey must draw NO_PROPOSAL_CHOSEN and leave the IKE SA
established. The handler is proven by `TestErrRefusedChildRekeyIsAnswered`, which drives the
real handler and reads the real datagram off a real UDP socket. Neither end-to-end carrier
exists.

**Two carriers, one blocker.**

1. `test/ipsec/ipsec-child-rekey-no-proposal.ci` -- the ze-to-ze proof.
2. A native `error-notifications` scenario in `internal/le/interoplab/ipsec/`,
   with fixtures under `test/interop-ipsec/scenarios/`, proving the same exchange
   against strongSwan. The original `check.py` carrier is retired.

**The blocker is measured, not chosen.** A static configuration cannot make IKE_AUTH succeed
and the later rekey fail. A disjoint `esp-group` fails `selectResponderESP` at IKE_AUTH, so
the SA never establishes at all. And `respondChildRekey` matches against
`ESPGroup.Proposals[0]`, which `selectResponderESP` has already narrowed to the negotiated
suite. The work needs one of two things: a way to change `esp-group` on a live SA, or a seam
that narrows `ESPGroup` after establishment.

The IPsec automated caller is present in `.github/workflows/evidence-nightly.yml`
as `ipsec-interop`, and `interopCarriers` in `internal/le/rfc/carriers.go`
derives its nightly tier from that scheduled action. The missing-caller
prerequisite is discharged. Execution and discrimination evidence remain owed
for this spec's own native scenario; the carrier tier proves neither.

## Re-verified 2026-08-05, and blocked on a design choice

The blocker above holds. Checked at source rather than carried from the text:
`peer.ESPGroup` is a NAMED reference resolved from config
(`internal/component/ike/ipsec/config.go`), and the refusal path matches against
the group the responder already narrowed at IKE_AUTH. So no static configuration
reaches the state the proof needs, exactly as recorded.

**What blocks it is a choice, not more measurement.** The spec names the two
routes and they are not equivalent:

| Route | What it is |
|-------|-----------|
| Change `esp-group` on a live SA | A PRODUCT capability. An operator could then renegotiate a running tunnel onto a different suite, which is useful and is a real feature with its own config, reload and interop surface |
| A seam that narrows `ESPGroup` after establishment | A TEST affordance. Smaller, but it puts a hook in the IKE responder path whose only caller is a test, which `ai/rules/testing.md` treats as a cost to justify rather than a free move |

Picking between them is a design decision about the IKE surface, not something a
measurement settles, so this stays blocked rather than being guessed at.

The missing-caller observation made on 2026-08-05 is superseded by the scheduled
native IPsec runner above. `plan/post-release/features/spec-rfcgate-2-deferred-unrun-interop-trees.md`
retains the suite-level execution review; this pilot remains blocked on its
independent live-SA/test-seam choice.

The 2026-08-05 record cites `TestErrRefusedChildRekeyIsAnswered`, which drives
the handler and reads its UDP response. That narrower handler evidence remains
distinct from the two end-to-end proofs owed here. Neither a unit proof nor an
available nightly carrier completes this pilot.

Status moved from `skeleton` to `blocked` so `/ze-status` stops offering it
as startable.

**The goal.** Land both carriers, tagged, with the mutation that reddens each one recorded.

## Required Reading

<!-- NEVER tick [ ] to [x] -- these checkboxes are template markers, not progress.
     Capture what you learned as -> Decision: / -> Constraint: annotations, which
     survive compaction; track reading progress in the session state file. -->

### Architecture Docs
- [ ] `docs/architecture/<doc>.md` - [why relevant]
  → Decision: [specific architectural decision that constrains this spec]
  → Constraint: [specific rule from the doc that applies here]

### RFC Summaries (Scope: protocol)
- [ ] `rfc/short/rfcNNNN.md` - [why relevant]
  → Constraint: [specific RFC rule that applies here]

**Key insights:** (minimal context to resume after compaction)
- [insight from docs]

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `path/to/file.go` - [what it currently does]

**Behavior to preserve:** (unless the user explicitly said to change it)
- [output format, function signature, or `.ci` expectation callers depend on]

**Behavior to change:** (only what the user asked for)
- [list, or "None - preserve all existing behavior"]

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Wire bytes. A peer-initiated CREATE_CHILD_SA request carrying a REKEY_SA
  notify, decrypted and dispatched in `internal/component/ike/engine/inbound.go`
  at the `hasRekeySANotify(inner)` arm.
- Format at entry: the decrypted inner payload list, `[]wire.PayloadEntry`,
  from which the handler takes `*wire.PayloadSA` (the offer), `*wire.PayloadKE`,
  `*wire.PayloadNonce` and the two `*wire.PayloadTS`.
- Operator config is the second entry, and it is where the blocker lives:
  `peer.ESPGroup` is a NAMED reference resolved from the `esp-group` config
  (`internal/component/ike/ipsec/config.go`). It is the only operator-reachable
  input to the match this spec needs to fail.
- The test carriers enter one level out: `test/ipsec/ipsec-child-rekey-no-proposal.ci`
  drives the ze-to-ze proof, and the strongSwan scenario drives the same
  exchange from another implementation.

### Transformation Path
1. At IKE_AUTH, `selectResponderESP` (`internal/component/ike/engine/responder.go`)
   walks `sa.ESPGroup.Proposals`, matches the peer's SAi2 with
   `espDHMatch{Unbound: true}`, and on a match assigns
   `sa.ESPGroup.Proposals = []ipsec.ESPProposal{our}`. The group is NARROWED to
   the one negotiated suite here, and this assignment is why no static config
   reaches the state the proof needs.
2. A disjoint `esp-group` therefore returns `crypto.ErrNoProposalChosen` from
   this function instead, and the IKE SA never establishes, so the later rekey
   is never reached. That is the first half of the measured blocker.
3. Later, the rekey request reaches the `hasRekeySANotify` arm of
   `inbound.go`, which resolves the simultaneous-rekey collision, takes
   `old := ps.getChildSA()`, and calls `respondChildRekey(sa, inner, old, ...)`.
4. `respondChildRekey` (`internal/component/ike/engine/rekey.go`) resolves the
   DH group with `childRekeyDHGroup`, refuses a missing Ni, SPI, TSi or TSr with
   `errMalformedRequest` (INVALID_SYNTAX, a DIFFERENT notify from the one this
   spec proves), then calls
   `matchOfferedESPProposal(offer, old.ESPGroup.Proposals[0], espDHMatch{Want: group})`.
5. `Proposals[0]` is the element step 1 narrowed to, so the match is against the
   already-negotiated suite. This is the second half of the blocker: the refusal
   branch is unreachable from configuration alone.
6. On no match the function returns `crypto.ErrNoProposalChosen`. `inbound.go`
   logs it and calls `ps.respondError(sa, msg.Header.MessageID,
   wire.ExchangeCreateChildSA, notifyForRefusal(err), nil, tr, log)`, then
   returns an empty `ownedOutcome{}`, which leaves the IKE SA established. That
   pair, the NO_PROPOSAL_CHOSEN datagram and the surviving IKE SA, is what the
   two carriers have to observe end to end.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Engine ↔ Plugin | [JSON format, command syntax] | No |

### Integration Points
- [Existing function/type this connects to] - [how it integrates]

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |

## Risks & Assumptions

<!-- LIVE: written during RESEARCH/DESIGN, statuses updated during implementation.
     Gate answers from /ze-spec (assumption challenge, Failure Mode Analysis)
     land HERE, not only in conversation. -->

### Assumptions
<!-- Every row needs a validation method. `unvalidated` is not a valid final
     status: closure re-checks each one. A broken assumption also gets a
     Mistake Log row and a Deviations entry. -->
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | [what this design assumes] | [where the assumption comes from] | [impact on design] | [test/grep/user confirmation] | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | [what goes wrong] | [how we notice it] | [what we do about it] |

## Blast Radius

<!-- What a wrong landing costs, and how to get out. A reviewer reads this first. -->
| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | [live sessions dropped / routes mis-encoded / config rejected / nothing user-visible] |
| How is it reverted? | [single commit revert / needs config migration / not revertible once peers see it] |
| Who else touches this path? | [other plugins, components, or specs working the same files] |

## Wiring Test (MANDATORY -- NOT deferrable)

<!-- BLOCKING: proves the feature is reachable from its intended entry point.
     Without it the feature exists in isolation: unit tests pass, nothing calls it.
     Every row needs a concrete test name. "Deferred"/"TODO"/empty is rejected
     by `internal/le/hookruntime/lifecycle.go`, which is the point: an unedited row fails. -->
| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| [config/CLI/event that triggers it] | → | [function that actually runs] | [test name proving the chain] |

## Acceptance Criteria

<!-- Define BEFORE implementation. Each row is a testable assertion, stated as
     observable behavior, never as the mechanism used to reach it. -->
| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | [what triggers the behavior] | [observable outcome] |

## End-to-End User Stories

<!-- One row per user-facing operation the feature enables. ACs verify that
     components work; stories verify the chain is connected. A broken link in a
     path is a spec gap: add the missing component to ACs, Files, and Test Plan
     before proceeding. Delete this section when Scope is tooling or docs. -->
| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | [for example "receives SR-Policy UPDATE from peer"] | [wire -> mpnlri -> splitter -> Parse -> RIB] | [test name] |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestXxx` | `internal/.../xxx_test.go` | [description] | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| [field] | [min-max] | [value] | [value or N/A] | [value or N/A] |

### Functional Tests
<!-- REQUIRED: a unit test proves the algorithm, a .ci proves the user can reach
     the feature. New RPCs/APIs are never covered by unit tests alone.
     Structure: ai/patterns/functional-test.md -->
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `test-xxx` | `test/.../*.ci` | [what the user expects to happen] | |

### Interop Tests (Scope: protocol)
<!-- REQUIRED when wire-visible behavior changes. See
     ai/rules/interop-and-goal-validation.md, including the vacuity traps: prove
     the test FAILS when the behavior under test is reverted. -->
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `NN-feature-peer` | `test/interop/scenarios/` | [FRR/BIRD/GoBGP/strongSwan] | [protocol behavior validated] | |

## Files to Modify
<!-- MUST include feature code (internal/*, cmd/*), not only test files.
     Check each file's // Design: annotation: if the change alters behavior the
     referenced architecture doc describes, list that doc here too. -->
- `internal/...` - [feature changes]

## Files to Create
- `internal/...` - [new feature file]
- `test/.../*.ci` - [functional test for end-user behavior]

### Integration Checklist
<!-- Answer every row Yes / No / N-A. Never leave a bare marker: an unanswered
     row is indistinguishable from a forgotten one. N-A needs a reason. -->
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | | `internal/component/<name>/yang/` or the owning plugin's `yang/`. Read `ai/rules/config.md` (YANG vs env var) and `ai/rules/config.md` (naming) |
| YANG validation constraints | | Every leaf takes maximum native validation: `range`, `length`, `pattern`, `enumeration`, `type` from `ze-types.yang`. See `ai/patterns/config-option.md` |
| YANG custom validators | | Where native constraints are insufficient: `ze:validate` + `ValidateFn` + `CompleteFn` for completion |
| CLI commands/flags | | `cmd/ze/*/main.go` or subcommand files |
| CLI grammar (keyword before value) | | `ai/rules/cli.md` |
| Editor autocomplete | | Automatic for YANG enum/type leaves. Dynamic values need `CompleteFn` |
| Functional test for new RPC/API | | `test/plugin/*.ci` or `test/decode/*.ci` |
| Pipe completeness | | Route output through `ApplyPipes`/`ProcessPipes` per `ai/rules/cli.md` |
| Env var registration | | YANG leaves under `environment/` need a matching `ze.<name>.<leaf>` via `env.MustRegister()` |
| Doctor check for runtime dependencies | | Any new file path, socket, service, kernel module, listen port, procfs/sysctl, netlink socket, binary, or certificate: owning-package check + `internal/core/diagnostic/codes.go` + unit and functional test (`ai/rules/repo-maintenance.md`) |
| Prometheus counters/metrics | | Observable state: define, register, and list the metric names and labels here |
| BGP family surface (new SAFI / capability / attribute) | | The 12-section checklist in `ai/patterns/bgp-family.md` -- read it and record the answers there, not inline |

### Documentation Update Checklist (BLOCKING)
<!-- Answer every row Yes / No / N-A. A No must be backed by a source-aware
     check, not a guess: at minimum grep docs/ for source anchors pointing at the
     files you changed. Any factual doc change carries a source anchor. -->
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | | `docs/features.md` |
| 2 | Config syntax changed? | | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` |
| 3 | CLI command added/changed? | | `docs/guide/command-reference.md` |
| 4 | API/RPC added/changed? | | `docs/architecture/api/commands.md` |
| 5 | Plugin added/changed? | | `docs/guide/plugins.md` |
| 6 | Has a user guide page? | | `docs/guide/<topic>.md` |
| 7 | Wire format changed? | | `docs/architecture/wire/*.md` |
| 8 | Plugin SDK/protocol changed? | | `ai/rules/plugins.md`, `docs/architecture/api/process-protocol.md` |
| 9 | RFC behavior implemented, changed, or newly proven? | | `rfc/short/rfcNNNN.md` and the `docs/features/rfc-status.md` row, with source anchors |
| 10 | Test infrastructure changed? | | `docs/functional-tests.md` |
| 11 | Affects daemon comparison? | | `docs/comparison.md` |
| 12 | Internal architecture changed? | | `docs/architecture/core-design.md` or subsystem doc |
| 13 | Route metadata keys added/changed? | | `docs/architecture/meta/README.md`, `docs/architecture/meta/<plugin>.md` |
| 14 | Prometheus counters added/changed? | | `docs/plugin-development/metrics.md` or subsystem telemetry doc |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | | `docs/plugin-overview.md`, `docs/features/plugins.md`, `docs/guide/status.md` |
| 16 | Any changed source file referenced by existing doc source anchors? | | Grep `docs/` for `source: <changed-file>` and update each stale claim |
| 17 | Existing docs show config/CLI/API examples for this area? | | Verify examples against YANG/parser/handler and update stale syntax |

## Implementation Steps

<!-- Concrete phases of work, not a restatement of the /ze-implement stages
     (those live in the skill). Phase 1 is ALWAYS wiring. Order by dependency:
     schema before resolution, resolution before CLI. Each phase follows TDD
     (write test -> fail -> implement -> pass) and ends with a self-critical
     review; fix what it finds before starting the next phase. -->

1. **Phase: Wiring (MANDATORY FIRST)** -- register entry points, write failing wiring tests
   - Tests: [wiring test names from the Wiring Test table]
   - Files: [register.go, handler skeleton, route registration]
   - Verify: the entry point exists and is reachable. The wiring test fails because the feature is a stub
2. **Phase: [name]** -- [what to implement]
   - Tests: [test names from the TDD Plan]
   - Files: [files from Files to Modify]
   - Verify: tests fail → implement → tests pass → wiring test progresses

### Critical Review Checklist

<!-- Feature-SPECIFIC checks. The generic ones in ai/rules/quality.md always
     apply and are not repeated here. A row that would read the same on any spec
     is not worth a row. -->
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | [feature-specific, for example "merge order correct", "error messages name the offending value"] |
| Naming | [feature-specific, for example "JSON keys kebab-case", "YANG leaf matches env var leaf"] |
| Data flow | [feature-specific, for example "resolution in X only, reactor unaware of Y"] |
| Rule: [relevant rule] | [what to check] |

### Deliverables Checklist

<!-- Every deliverable with a command that proves it. "Looks done" is not a
     verification method. -->
| Deliverable | Verification method |
|-------------|---------------------|
| [concrete thing that must exist] | [grep/ls/test command] |

### Security Review Checklist

<!-- Feature-specific: untrusted input, injection, resource exhaustion, error
     leakage, authorization that could fail open. -->
| Check | What to look for |
|-------|-----------------|
| Input validation | [what inputs need validation and how] |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
<!-- LIVE: write immediately when you learn something. At closure these route to
     a subsystem arch doc, a rule, or the learned summary. -->

## Key Design Decisions
<!-- "Chose X over Y because Z." The rejected alternative is the valuable half. -->
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|

## Known Limitations
<!-- Deliberate scope boundaries. Anything here that is actually outstanding work
     needs a row in the deferral shard named in the metadata table. -->
- [What was deliberately not done and why]

## RFC Documentation (Scope: protocol)

Add `// RFC NNNN Section X.Y: "<quoted requirement>"` above enforcing code.
MUST document: validation rules, error conditions, state transitions, timer
constraints, message ordering, and every MUST/MUST NOT.

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] `./le verify worktree` passes. It is the pre-commit gate (`ai/rules/git-safety.md`)
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes (all 6 checks in `ai/rules/quality.md`)
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N-A with a reason)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/session/review.go`
- [ ] Learned summary written to `plan/learned/NNN-<name>.md`
- [ ] **Commit A:** code + tests + docs + spec + learned summary
- [ ] **Commit B:** `git rm plan/<spec>` only (commit A preserves the spec in history)
