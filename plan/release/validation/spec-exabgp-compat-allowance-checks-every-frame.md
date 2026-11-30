# Spec: exabgp-compat-allowance-checks-every-frame

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | tooling |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | ExaBGP compatibility evidence: an allowed `exabgp-compat` case reports SKIP after checking only the frames up to its first divergence, so a regression in any later frame of the same case reads as the allowed difference |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Goal: an allowed `exabgp-compat` case still checks every frame after the
allowed divergence.

Found while closing `spec-config-validate-every-repo-config` AC-12: the judge
of `test/exabgp-compat/old-4.2/conf-flow.ci` and `old-5.0/conf-flow.ci`
(88e7a340ab) observed that both cases are allowed on frame 1 of 11, and that a
mutation of any of frames 2..11 still reads SKIP. The mock returns at the
first frame it cannot match, the run fails with that frame's text, the
`option=allowed-error:` text matches it, and the case is recorded SKIP with
the ten later frames never compared.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md`, `ai/doors/le-tooling.md` - the harness and the mock live under `internal/le` and `internal/test`
  -> Constraint: a `.ci` that names a case the harness cannot judge fails loudly; it never vanishes (`docs/architecture/testing/ci-format.md`, "An unparseable test file fails")
- [ ] `docs/architecture/testing/interop.md` - the `exabgp-compat` mock and its case format
- [ ] `docs/architecture/config/exabgp-syntax.md` - the documented differences an allowance names (redirect and copy, traffic class above 63, flow label width)

**Key insights:**
- The mock already has a mode that keeps matching after a mismatch: the recorder (`-s` save) continues past a divergent frame and counts it.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/interoplab/bgp/exabgp_server.go` - `serveExaBGPConnection`: in the frame loop, `found < 0` returns "unexpected message = <hex>; N expected frames remain (first: <hex>)" inside `matchExaBGPFrames` unless `recorder.capturing()`, in which case it calls `recorder.mismatch()` and continues
- [ ] `internal/le/interoplab/bgp/exabgp_case.go` - `readExaBGPOption` recognizes the two allowance options and leaves them to the runner
- [ ] `internal/le/interoplab/bgp/exabgp_frame_equal.go` - `bgpFrameEqual`, the frame comparison
- [ ] `internal/test/cli/cmd_exabgp_old.go` - a failed allowed case is SKIP when `exabgpFailureCarries` finds the allowed-error text in the verdict or either process's output; a passing allowed case fails, asking for the allowance to be deleted

**Behavior to preserve:**
- An allowed case whose only differences are the allowed ones is SKIP, with the allowance text as its reason
- An allowed case that passes fails, naming the allowance line to delete
- An allowed case that fails with any other text fails

**Behavior to change:**
- After an allowed divergence the mock keeps comparing the frames that follow, and a later frame that matches no expected frame fails the case even though the first divergence was allowed

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Allowance options | `internal/test/cli/cmd_exabgp.go` `exabgpAllowedOption`, `exabgpAllowedErrorOption`; `exabgp_case.go` `readExaBGPCase` | Declare why a case differs from the ExaBGP release and the failure text that difference produces | Extends: the allowance names the divergent frames it excuses, so the rest stay checked |
| Allowed-failure judgement | `internal/test/cli/cmd_exabgp_old.go` `exabgpFailureCarries` | Matches the allowed text anywhere in the verdict or process output | Extends: the verdict must also carry no unexcused frame |
| Frame comparison | `internal/le/interoplab/bgp/exabgp_frame_equal.go` `bgpFrameEqual` | Compares an actual frame with an expected one | Does not change: the same comparison judges the later frames |
| Save mode | `serveExaBGPConnection` `recorder.capturing()` / `recorder.mismatch()` (`-s`) | Keeps reading after a mismatch and counts the mismatches | Extends: the allowed path continues the same way instead of returning |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | Ze is a platform, and other people's code runs against it | System door | "A script written against ExaBGP's process API" | agrees | The test still exercises the migrated script through the bridge and observes its wire output. |
| `ai/doors/le-tooling.md` | Boundaries | Test launcher and mock | "Never import `internal/le` from product code" | agrees | The fixture reader, comparison and result handling stay in the development tools. |
| `docs/architecture/testing/interop.md` | ExaBGP Wire Compatibility (`test/exabgp-compat/`) | Mock and case reader | "every `raw` frame written before it must match before the reload happens" | agrees | Each group must account for all its ordinary expectations and the exact declared differences before a signal releases the next group. |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The local socket fixture gains no Docker or kernel capability requirement. |
| `docs/architecture/testing/ci-format.md` | Syntax Overview | CLI case reader | silent (this section specifies standard functional cases) | silent | ExaBGP reads its own existing record dialect through its native reader. |
| `docs/architecture/testing/runner-architecture.md` | Layers | CLI runner | "Every functional suite moves through the same five stages" | agrees | Discovery and execution stay in the native runner and the final per-case verdict reaches its reporting stage. |
| `docs/functional-tests.md` | ExaBGP Verify Output | CLI runner and fixture authors | "The runner holds such a case to fail with that text" | departs | Text matching currently excuses a whole wire run. The new wire allowance declares each difference and requires successful completion of the entire script. An expected migration refusal retains its own diagnostic. |
| `docs/architecture/testing/interop.md` | Facts | Current compatibility harness | "Outside save mode the ExaBGP frame matcher returns at the first unexpected frame in a group." | agrees | The design extends the comparison through the remainder of the fixture and binds the final verdict to the producer. |
| `docs/architecture/testing/interop.md` | Facts | Current compatibility harness | "In save mode the ExaBGP frame matcher counts an unexpected frame and continues reading the group." | agrees | The design extends the comparison through the remainder of the fixture and binds the final verdict to the producer. |
| `docs/functional-tests.md` | Facts | Current compatibility harness | "The historical ExaBGP runner accepts the allowed diagnostic as a substring of the failed verdict or either process’s output." | agrees | The design extends the comparison through the remainder of the fixture and binds the final verdict to the producer. |

### Changed fixture and process records

The historical fixtures write release `raw`, `announce` and `withdraw` steps and
the two allowance options. The runner's case discovery reads options in
`cmd_exabgp.go`; `readExaBGPCase` and `readExaBGPOption` read the script and
`orderExaBGPCase` groups it. Release proof consumes the original steps.
The Ze runner passes its comparison mode when it starts the mock. The
frame, inspected OPEN and decoded-route comparators consume the selected
expectations. `runExaBGPServer` owns the final result across connections;
the runner collects that process's exit and output, and `judgeExaBGPAllowed`
owns the per-case verdict. The mock's existing port, reload signal and
ordinary completion records keep their meanings.

## Allowance contract

The release recording remains the source for every ordinary expectation and for
proof mode. A fixture with a wire allowance retains its reason and attaches a
Ze expectation to each differing release step. Each declaration identifies
the session, sequence group and exact original frame or decoded route, including
its occurrence when duplicated. It states the complete replacement or an
explicit omission. An extra item names its group and exact value. Ambiguous,
unused, duplicate or unbound declarations fail with the fixture location.
The mock uses the existing predicates for ordinary frames and documents. An
inspected OPEN comparison stays byte-exact. A replacement carries its own
document expectation where the original step checks a document.

Within a group frames can arrive in any order. A replacement discharges
one named occurrence and holds Ze to its exact alternate value. A missing
ordinary frame, a different substitute, or an undeclared extra while the
group is being read fails. A withheld item needs evidence of its absence:
after the positive expectations of that group have arrived the mock observes
through the case's existing message deadline, or an expected session close.
It judges a later group's frame at that group's boundary and retains it for
comparison there. It rejects a partial frame, unrelated socket error, early
client failure or outer run timeout as evidence of silence. A reappearing
omitted item or an original in place of its substitute names the obsolete
allowance. Reloads, subsequent sessions, replay and document comparisons
remain owed. Proof mode checks the unmodified release script with its original
matcher. Save mode can still collect evidence beyond a divergence and cannot
turn that evidence into a passing verdict.

A script specifies a finite exchange. In a final group that owes positive
items only, observation ends as soon as the last owed item matches, as it does
for an ordinary fixture. A duplicate arriving while another item is still
owed fails unless the fixture declares another occurrence. Traffic sent after
that last item lies outside the completed script. A final group declaring an
omission instead owes its silence observation through the deadline or
expected close described above, even after its final positive item has
matched. An unexpected frame in this interval fails. Test both boundaries
over a controlled connection, including a duplicate before the last item and
the return of an omitted item after the last positive match.

Only after the last step of the last session does the mock report that the
declared differences were observed and every other expectation matched. The
runner reads this distinct final result from the successful mock process in
Ze mode. A stale declaration, another error, incomplete result or timeout
fails even if diagnostic output contains the old allowed words. A fully
matching original requires deletion of its allowance. A pre-session migration
refusal keeps its existing text allowance, matched against that migration's
own error. It cannot excuse a later mock or daemon failure. Every wire
allowance in both historical suites, including OPENs, withheld frames and
4.2 decoded routes, is converted and independently judged. The two conf-flow
fixtures name the deliberate differences in their reasons. A new difference
seen during conversion needs its own supporting evidence.

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `./le test exabgp` over `test/exabgp-compat/old-*/` cases carrying `option=allowed:`

### Transformation Path
1. `readExaBGPCase` reads the expected frames and the allowance
2. `serveExaBGPConnection` matches each frame the speaker sends
3. An excused divergence consumes its declared expectation and matching continues; an unexcused one fails the case
4. The mock emits its terminal result after all sessions, and the runner records SKIP only for that completed result or the explicit migration refusal

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| mock to harness | the mock's final stdout record and process exit, read by the native runner | No |

### Integration Points
- `serveExaBGPConnection` - the `found < 0` arm
- `exabgpFailureCarries` - the allowed verdict

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | N-A, test tooling |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The group and session identities in the fixtures are sufficient to name every intended difference | The native case reader keeps each step in its session and sequence group | An unrepresentable difference would need its own contract before the fixture can be converted | Run every allowed historical case, with a late change and missing-frame controls in both conf-flow cases | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Other allowed cases carry later differences nobody saw | cases that were SKIP go red | Each is a real difference: document it and name it in its allowance, judged by `ze-test-judge` |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | `exabgp-compat` verdicts only |
| How is it reverted? | Per-commit revert |
| Who else touches this path? | Specs that add allowances to `test/exabgp-compat/old-*` |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le test exabgp` on an allowed case | → | `serveExaBGPConnection` continuing past an excused frame | a unit test in `internal/le/interoplab/bgp` driving a case with an excused frame 1 and a mutated frame 5 |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | `test/exabgp-compat/old-4.2/conf-flow.ci` and `old-5.0/conf-flow.ci` as committed | SKIP with their allowance, after checking every raw step of each current fixture, including its final group |
| AC-2 | The same cases with an unexcused later step changed in the speaker or fixture, including the last ordinary frame | FAIL, naming the mutated frame |
| AC-3 | An allowed case whose allowed divergence is gone | FAIL, asking for the allowance to be deleted (unchanged) |
| AC-4 | Every other allowed `exabgp-compat` case | Still SKIP, or a newly visible difference is documented and named in its allowance under `ze-test-judge` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| a test driving an excused first frame and a mutated later frame | `internal/le/interoplab/bgp/exabgp_server_test.go` | AC-2 | |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `conf-flow` | `test/exabgp-compat/old-4.2/`, `old-5.0/` | AC-1, AC-2 | |

## Files to Modify
- `internal/le/interoplab/bgp/exabgp_server.go` - apply allowances to the inspected OPEN and raw groups and report whole-script completion
- `internal/le/interoplab/bgp/exabgp_old.go` - apply allowances to decoded route expectations
- `internal/le/interoplab/bgp/exabgp_case.go` - the allowance names the frames it excuses
- `internal/test/cli/cmd_exabgp_old.go` - SKIP only when every divergence was excused
- `internal/test/cli/cmd_exabgp.go` - parse the case, select DUT-specific expectations, and receive the final result
- `test/exabgp-compat/old-4.2/` and `test/exabgp-compat/old-5.0/` - declare justified Ze differences next to preserved release expectations
- `docs/architecture/testing/interop.md` and `docs/functional-tests.md` - the allowance grammar and verdict with an example

## Files to Create
- none

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | test tooling |
| CLI commands/flags | No | none |
| Functional test for new RPC/API | N-A | no RPC |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` |

## Design presentation

### What changes

An allowance describes exactly what Ze sends differently from a release recording.
The compatibility runner can report SKIP only once the mock has checked the
whole script. An editor converting a fixture keeps the release baseline and
adds the documented Ze differences beside it.

### Before and after

1. In either old conf-flow case the first unexpected UPDATE can produce SKIP
   immediately. With the change, the same SKIP means the mock checked the
   remaining ordinary routes and end markers too.
2. Change an ordinary later UPDATE in the fixture and the runner currently
   still prints the allowed reason. The new result is FAIL with the session,
   sequence group and unmatched expectation.
3. An allowance that has outlived the difference produces FAIL and names the
   declaration to remove. A documented configuration refusal produces SKIP
   only if migration itself returns its expected diagnostic.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Continue reading and count differences | A regression can replace a deliberate difference and keep the same count. |
| Rerecord each entire case against Ze | It discards the independent release expectation and makes the difference disappearing invisible. |

### Documents departed from

`docs/functional-tests.md`, “ExaBGP Verify Output”, accepts failure with the
allowed text as SKIP. For wire cases the page will require explicit Ze
expectations and the mock's completed comparison. The existing text option
will document expected migration refusals.

### Choices for Thomas

Approve replacing the documented text allowance for wire cases with explicit
Ze expectations, while retaining diagnostic matching for migration refusals.

## Implementation Steps

1. Unit test red: an excused frame 1 and a mutated frame 5 read SKIP today
2. The allowance names its frames; the mock continues past an excused one
3. conf-flow red with a late mutation, then green as committed
4. Run every allowed `exabgp-compat` case

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Correctness | A divergence the allowance does not name fails the case |
| Rule: testing | Every allowance change carries a `ze-test-judge` verdict |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Late-frame mutation fails | conf-flow run with a mutated frame |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | N-A, test tooling |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Test fails on behavior mismatch | Re-read the source in Current Behavior |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The save mode already proves the mock can read past a mismatch; the allowed path returns where the save mode continues.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `green-that-could-not-have-been-red.md` | 2026-11-01 | exabgp-compat allowed case stops comparing at its first divergent frame |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The allowance names the frames it excuses | Allow any text match, as today | A text match excuses the whole rest of the case |

## Known Limitations
- none

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions

### Goal Gates (MUST pass)
- [ ] AC-1..AC-4 all demonstrated
- [ ] The targeted tests pass: the scoped package tests of `internal/le/interoplab/bgp` and `internal/test/cli`, and `./le test exabgp`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean
- [ ] **Commit A:** code + tests + docs + edited spec + journal rows
- [ ] **Commit B:** `remove plan/release/validation/spec-exabgp-compat-allowance-checks-every-frame.md` only
