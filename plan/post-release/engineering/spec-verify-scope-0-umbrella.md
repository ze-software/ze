# Spec: verify-scope-0-umbrella

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Release-independent verify scope 0 umbrella work; historical findings do not establish a current product defect. |
| Scope | tooling |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-08-19 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

This umbrella retains the 2026-08-19 verification-cost investigation and the
acceptance criteria for the resulting spec set. Children 1, 2, 3, 4 and 6 are
recorded closed below. Child 5 now has an implemented reached-package selector,
with full-path recording evidence still to establish.

### Historical baseline (2026-08-19)

`./le verify current mode full` took 74 minutes and produced an unusable
freshness record. The investigation identified two faults.

**Fault 1: the gate judges a tree no session owns.** `computeTreeHash`
(`internal/le/verify/engine/run.go`) hashes `HEAD`, the whole `git diff HEAD`, and
every untracked file. Six sessions share this checkout and it carries 248
uncommitted files. `writeVerifyStatus` writes `treeMovedSentinel` when the tree
moved during the run, and no tree can hash to that value, so the record reports
STALE for ever. The live `tmp/ze-verify.status` holds
`tree_hash=tree-moved-during-run` after a 79 minute run.

The consequence is a ratchet. `commit_helper.py create` refuses a commit
without a FRESH green record, each override writes a row into
`plan/verification-debt/`, and `open_debt_rows` refuses `--push` while one row
is open. The ledger holds 232 open rows and 22 cleared rows, and no script in
the repository writes `cleared`. Every open row states the same reason: the red
belongs to another session.

`plan/journal/concurrent-rfc-gate-stale.md` records nine occurrences of this
class since 2026-07-30.

**Fault 2: the gate repeats work the change cannot affect.** SSH compiles out
of the binary, so an SSH change cannot alter BGP behavior, yet every stage runs
over the whole tree. The taxonomy that describes the blast radius already
exists and no stage reads it: `feature-gates.txt` holds 142 package rows over
36 build tags, one of which is `ze_ssh internal/component/ssh`.

Measured stage costs, derived from stage-log timestamps under `tmp/verify/`:

| Stage | Full run | Changed run |
|-------|----------|-------------|
| `./le test functional` | 1472s | 1998s |
| `./le go staticcheck check` | 874s | 1138s |
| `ze-unit-test-race-changed` | 638s | - |
| `ze-unit-test-cached` | 439s | - |
| `ze-unit-test-changed` | - | 1163s |
| 24 other stages | 995s | 461s |
| **Total** | **4418s** | **4760s** |

`./le verify current mode changed` is slower than the full run, because
`internal/le/` expands the changed set by the transitive `.Deps`
closure and builds that closure with no build tags. 38 of 646 packages carry
200 or more transitive importers, so one edit under `internal/core/` selects a
third of the tree. In the same graph `internal/component/ssh` carries zero
importers, because its importers sit behind `//go:build ze_ssh`. The selector
over-selects and under-selects at once.

**Goal.** A session that edits one feature gets a verdict about that feature,
in minutes, and that verdict survives another session's concurrent edit.

## Current local verification blocker

The VPN reconciliation on 2026-10-28 found that row-count scoping does not
provide package isolation. `Judge` and `warmArguments` in
`internal/le/go/staticcheck/judge.go` still name every package, even when the
verifier has published a narrow package answer. `selectSuites` in
`internal/le/test/functional/suitemap.go` selects every suite when its map cannot
be read. `publishChangeScope` in `internal/le/verify/engine/scope.go` continues
without a scope after selection or publication fails.

These producers prevent an agent from using changed verification under the
owner's no-whole-tree Linux rule. The earlier VPN run's 3600-second timeout is
not authorization to retry it. Repair must preserve feature-omission coverage,
honor the selected package and suite populations, and refuse a changed run
before any unanswerable scope becomes whole-tree execution. Explicit human
release verification retains its full population. No new verification run or
implementation result is claimed by this investigation.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `gate-fires-outside-its-population.md` | 2026-10-28 | Staticcheck package targets and functional-suite widening in changed verification |

## Sub-Specs

| # | Spec | Fixes | Depends |
|---|------|-------|---------|
| 1 | spec-verify-scope-1-shared-checkout-freshness (CLOSED 2026-09-05) | Fault 1: scoped freshness, per-path move detection, debt that clears | - |
| 2 | spec-verify-scope-2-change-set-selector (CLOSED 2026-09-05) | Fault 2 foundation: one tag-aware change-set selector | - |
| 3 | spec-verify-scope-3-selector-consumers (CLOSED 2026-09-05) | Fault 2 consumers: staticcheck rows, functional suites | 2 |
| 4 | spec-verify-scope-4-suite-budget-and-ci (CLOSED 2026-09-05) | The `plugin` suite wall-clock cap, and CI sharding | - |
| 5 | `plan/post-release/engineering/spec-verify-scope-5-suite-coverage-map.md` | Recorded reached-package suite selection; five implementation phases recorded complete, full recording proof outstanding | 2 |
| 6 | spec-verify-scope-6-wiring-docs-attribution (CLOSED 2026-09-05) | Per-failure groups for `./le doc wiring`, so attribution reaches the ledger's largest class | 1 |

Child 5 owns recording, the derived map and the local/gating selection provider.
`plan/post-release/engineering/spec-changed-source-to-functional-suite-map.md` owns the remaining
source-input and CI-consumption assessment, using that same provider and suite
inventory. This umbrella owns the aggregate cost and freshness evidence in
AC-U1 through AC-U5; it schedules no second selector.

The September 7 reached-package experiment superseded the stop below: it
discounted registration-only execution and reduced the three-suite intersection
from 443 packages to 126. The child records all five implementation phases as
committed. No full recording result or new umbrella timing result is established
by this reconciliation.

### Historical phase-1 stop (2026-08-19)

**Sub-spec 5 initially stopped.** Phase 1 was a gate:
measure whether a suite's EXECUTED package set is small enough to select on, and
stop if it is not. Over a full instrumented functional run the intersection
across the 20 suites that record anything is **423 packages of 646**, union 534.
A change in any of those 423 selects every suite, so the map can never exclude
more than 112.

The cause is Ze's own architecture rather than the method. `init()` in each
`register.go` runs on every process start -- 332 of 342 `register.go` files
carry one, and the generated composition root holds 302 blank imports whose only
purpose is to run them -- so a package counts as executed whatever the command
does. `ze show version` alone records 425 packages, 242 of them covered only
inside `register.go`. Three unrelated commands recorded 426, 426 and 424, union
428.

The initial conclusion was that raw execution coverage could not attribute
suites usefully. The later reached-package experiment discounted registration
and superseded that conclusion.
Two further findings, either of which would have blocked it alone. Four suites
record NOTHING: `editor` runs inside the `le test` harness, `web` writes a meta
file and no counters, `runner` tests the harness, and `policy` skips
unprivileged. And the instrumented binary is not behaviourally equivalent under
load: back to back on one tree, `plugin` gave 628/628 clean against 626/628
instrumented, and `ui` 184/184 against 181/184 and 177/184, every failure
`daemon did not become ready`. Instrumentation costs +45% suite time, +52% wall.

At that point `./le test functional` remained unscoped, and the investigation had
found no route to AC-U1's under-15-minute target. That was the August conclusion;
the later implementation still owes a measured result against AC-U1.

**Sub-spec 5 exists because every static route to a suite map was measured and
failed** (owner approval, 2026-08-19). `go list -deps ./cmd/ze` links 562 of 646
packages, so by imports every suite exercises 87% of the module; the
`exec=go test` idiom reaches 4.1% of the `.ci` corpus and none of the four
expensive suites; filename prefixes answer only run-`plugin`-or-not, since all
665 of them sit in one suite; and one of the nine suite-name matches is false.
Sub-spec 3's functional half is therefore closed as not statically derivable,
and its staticcheck half stands on its own.

## Owner Decisions

| Date | Decision |
|------|----------|
| 2026-08-19 | A worktree per session is REFUSED. Sessions edit the same files too often and the merges cost more than the isolation saves. Every fix here must work in one shared checkout |
| 2026-08-19 | A central checking daemon is REFUSED. The owner proposed it previously and withdrew it |
| 2026-08-19 | Running the 38 staticcheck matrix rows as parallel processes is REFUSED. The box is partitioned deliberately (`GO_TEST_PROCS` = cores/4, `ZE_RUN_SLOTS` = cores/`GO_TEST_PROCS`) so concurrent sessions coexist, and a 38-way fan-out starves the other five. Sub-spec 3 scopes the ROW COUNT instead |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/testing/tracked-build-gate.md` - the one gate that reads the committed population rather than the working tree
  → Constraint: a stage that reads the working tree cannot answer for what git holds
- [ ] `docs/functional-tests.md` - the functional runner and its suites
  → Constraint: the stage list lives in `stagesForMode` and nowhere else

**Key insights:**
- The stage list is single-sourced in `stagesForMode` (`internal/le/verify/engine/run.go`), pinned by `TestStagesForModeMatchesGolden`. A gate absent from that function runs nowhere, in CI or locally.
- The recorded-map child owns the requirement that selection must not lower a tagged RFC requirement's tier. Its contract retains `Gating` as the gating population and `functionalSuitesFromGo` as the RFC reader; the retired `all_suites` shell line is historical.
- Scoped freshness is owned by closed child 1. Its August observation that no production caller used the scoped answer is historical; the current contract is documented in `docs/architecture/testing/verify-freshness-scope.md`.

## Current Behavior (MANDATORY)

**Current suite-selection producers:**
- `internal/le/functional/suitemap.go`: `selectSuites` reads the recorded map and `changed.Packages`; `planRun` supplies both the local selection report and the gating run.
- `internal/le/functional/suites.go`: `Gating` remains the gating population.
- `docs/architecture/testing/verify-freshness-scope.md`: the current scoped-freshness and stage-consumption contract for the closed children.

The original whole-tree hash, untagged reverse-dependency expansion, shell
suite loop and commit-helper observations belong to the historical baseline
above. They are not a fresh inventory of work still to implement.

**Behavior to preserve:**
- The stage list stays single-sourced in `stagesForMode`.
- A gate that a change CAN affect still runs. Scoping removes repetition, never coverage.
- Preserve usable verification evidence and the commit gate's refusal contract. The original shell-script consumers are historical; the current contract is documented in `docs/architecture/testing/verify-freshness-scope.md`.

**Behavior to change:** named per sub-spec.

## Data Flow (MANDATORY)

### Entry Point
- A session edits files, then runs `./le verify current mode full` or `./le verify current mode changed`.

### Historical transformation path (August 2026)
1. `verify-lock.sh` (an alias for `ze-run.sh`) admits the job into a slot.
2. `verify_run.go` reads `stagesForMode`, runs each stage in order, and writes `tmp/ze-verify.status`.
3. `verify-status.sh check` compares the recorded tree hash against the live one.
4. `commit_helper.py create` reads that verdict and the failure index, then allows or refuses the commit.

### Historical boundaries (August 2026)
| Boundary | How | Verified |
|----------|-----|----------|
| Verify runner ↔ commit helper | `tmp/ze-verify.status`, `tmp/ze-verify-failures.json` | No |
| Verify runner ↔ make stages | sub-make invocation per stage | No |
| Selector ↔ stages | none today; sub-spec 2 creates it | No |

### Current suite-selection integration
- `selectSuites` reads `changed.Packages` and the derived map.
- `planRun` computes the decision used by the local report and gating execution.
- `Gating` supplies the inventory; child 5 owns that provider, and the dependent source-input/CI spec consumes it.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | Scoping which gates run cannot hide a defect, because a gate a change cannot affect returns the same verdict either way | `feature-gates.txt` plus the import graph decide reachability | A scoped-out gate hides a real red | Sub-spec 2 ships a selector self-test that proves the excluded set is unreachable | unvalidated |
| A-2 | The owner accepts a per-change verdict as the merge gate, with the whole-tree sweep moved to CI and cadence | Owner instruction 2026-08-19 | The local gate must stay whole-tree and only Fault 1 is fixable | Owner confirmation | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | A scoped selector drops a suite that the change could reach, and a defect lands | A red in CI that the local gate reported green | The selector fails OPEN: an unclassified path selects everything, and the selector logs what it dropped |
| R-2 | Per-change suite skipping lowers a tagged RFC requirement's derived tier | `./le rfc check` reports a tier change | Sub-spec 3 makes the tier derivation read the selector, not the static suite list |
| R-3 | The debt ledger is cleared by a script that hides a real unrun gate | A cleared row for a gate that never ran | Clearing re-runs the owed gate over the committed code and records its exit |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | The merge gate reports green on an unverified change. No runtime behavior changes: every file here is build and test tooling |
| How is it reverted? | Single commit revert per sub-spec. The stage list is one function |
| Who else touches this path? | Every session in this checkout. `commit_helper.py` and `verify-status.sh` are read by all of them |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le verify current mode full-list` | → | `stagesForMode` | `TestStagesForModeMatchesGolden` |
| `internal/le/commit/prepare.go create` | → | `verify_status` with the commit's file list | `test_verify_status_scopes_to_commit_paths` |
| `./le repo changed scope` | → | the sub-spec 2 selector | `TestSelectorFailsOpenOnUnknownPath` |
| `./le commit debt-clear` | → | the sub-spec 1 clearing target | `test_debt_clear_reruns_the_owed_gate` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-U1 | Sub-specs 1 to 4 are closed | `./le verify current mode changed` over a single-feature change completes in under 15 minutes on the dev box |
| AC-U2 | Another session edits an unrelated file while a verify run is in flight | The run still produces a usable verdict for the paths it judged |
| AC-U3 | A gate is red because of a file outside the committing session's change set | `./le commit create` does not charge that session a debt row for it |
| AC-U4 | The debt ledger holds open rows for gates that now pass | The native debt-clear action clears them, and it re-runs each owed gate to do so |
| AC-U5 | A change touches only `internal/component/ssh` | No functional suite runs that the selector cannot reach from that package, and the staticcheck matrix judges at most 4 rows |

### Evidence still owed by the umbrella

Child closure or implementation does not by itself demonstrate an umbrella AC.
AC-U1 needs a timed current single-feature verification run; AC-U5 needs the
current SSH selection and Staticcheck-row result, including child 5's real
recorded map. AC-U2, AC-U3 and AC-U4 need the closed children's evidence tied to
their concurrent-edit, attribution and debt-clear scenarios. No new run or
independent assessment of those results is claimed here.

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestStagesForModeMatchesGolden` | `internal/le/verify/engine/verifyengine_test.go` | The stage list stays single-sourced across every sub-spec edit | |
| per sub-spec | per sub-spec | per sub-spec | |

### Functional Tests
<!-- test/runner/ is where the test tooling proves itself end to end
     (stop-background.ci is its existing member). A `.ci` there runs the real
     scripts through `exec=` and asserts their output, which a Go unit test on
     the same functions cannot do: the selector's product is what the shell
     pipeline prints to a make recipe, not what a function returns. -->
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `verify-scope-selector` | `test/runner/verify-scope-selector.ci` | A developer edits one SSH file and asks which suites and matrix rows apply; the selector names them and names nothing else | |
| `verify-scope-freshness-scoped` | `test/runner/verify-scope-freshness-scoped.ci` | A developer's verify record stays FRESH for their own paths while a second writer edits an unrelated file | |
| `verify-scope-debt-clear` | `test/runner/verify-scope-debt-clear.ci` | A developer clears a debt row, and the clearing re-runs the owed gate rather than trusting the edit | |

## Historical Implementation Surfaces
- `internal/le/verify/engine/run.go` - freshness record, stage durations, stage selection
- `internal/le/verify/status/answer.go` - scoped freshness callers
- `internal/le/` - reduced to a dispatcher: it reads the answer the run published, or runs the selector. The transitive untagged expansion is deleted rather than wrapped, and the tag-aware logic lives in `runSelector` (`internal/le/changed/selector.go`)
- `internal/le/commit/prepare.go` - refusal attribution, debt clearing
- `internal/le/staticcheckfeaturematrix/staticcheckfeaturematrix.go` - row scoping
- `internal/le/functional/suites.go` - suite selection and the suite wall-clock cap
- `.github/workflows/verify.yml` - sharding

## Files to Create
- per sub-spec

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | N-A | Build and test tooling only, no runtime config |
| YANG validation constraints | N-A | as above |
| YANG custom validators | N-A | as above |
| CLI commands/flags | N-A | No `ze` subcommand changes; make targets only |
| CLI grammar (keyword before value) | N-A | as above |
| Editor autocomplete | N-A | as above |
| Functional test for new RPC/API | N-A | No RPC or API added |
| Pipe completeness | N-A | No CLI output added |
| Env var registration | N-A | No `ze.*` leaf added. Make-level variables are not `env.MustRegister()` names |
| Doctor check for runtime dependencies | N-A | No new runtime path, socket, port, module, or binary |
| Prometheus counters/metrics | N-A | No daemon-observable state |
| BGP family surface (new SAFI / capability / attribute) | N-A | No protocol surface |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature? | No | Developer tooling, not a product feature |
| 2 | Config syntax changed? | No | |
| 3 | CLI command added/changed? | No | |
| 4 | API/RPC added/changed? | No | |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | No | |
| 7 | Wire format changed? | No | |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `ai/rules/testing.md` tier derivation, if sub-spec 3 changes how a suite earns `functional/verify` |
| 10 | Test infrastructure changed? | Yes | `docs/functional-tests.md` |
| 11 | Affects daemon comparison? | No | |
| 12 | Internal architecture changed? | Yes | `docs/architecture/testing/` gains the selector's contract |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Grep `docs/` for anchors naming the seven files above |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `ai/rules/git-safety.md` and `ai/rules/precommit-verify.md` describe the commit path this changes |

## Implementation Steps

1. Recover the closed children's evidence for AC-U2, AC-U3 and AC-U4, against the current native consumers. Reopen an implementation question only where a concrete unmet obligation is found.
2. Finish child 5's full-path recording and acceptance evidence through its existing provider.
3. Let `plan/post-release/engineering/spec-changed-source-to-functional-suite-map.md` assess residual input/CI consumption using that provider; do not schedule a second map.
4. Measure the umbrella's single-feature cost and SSH selection obligations, AC-U1 and AC-U5. A child being closed or implemented is not the measurement.

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-U row maps to a sub-spec AC |
| Feature completeness | No sub-spec leaves a stage both unscoped and unmeasured |
| Correctness | The selector fails open, and its self-test proves the excluded set unreachable |
| Naming | One name for the change set, used by every consumer |
| Data flow | The selector is computed once per run and read by stages, never recomputed per stage |
| Rule: `ai/rules/testing.md` | A derived `functional/verify` tier still means the suite runs when its subject changes |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Four closed sub-specs | `ls plan/spec-verify-scope-*` returns only this umbrella |
| A measured run under 15 minutes | `tail tmp/.ze-verify-duration.txt` |

### Security Review Checklist
| Check | What to look for |
|-------|-----------------|
| Input validation | The selector reads git output and `feature-gates.txt`. A path it cannot classify must select everything, never nothing |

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

- The blast-radius map is already generated and maintained. `feature-gates.txt` carries 142 package rows over 36 tags, `plugin_imports.go` turns it into 37 `all_ze_*.go` files, and `dep_audit.py` builds a first-party reverse import graph on every run and discards it. Three components parse the same facts in three languages and none of them answers "what can this change affect".
- The scoping knobs also exist at both layers: `ZE_SKIP_SUITES` in make, and `runner.Selection` with `--pattern` in the test runner. The missing piece is the map, not the mechanism.
- The scoped freshness manifest was written for exactly this problem, with a comment naming it, and then never wired to a caller. Sub-spec 1 is mostly the missing call.

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Fix the shared checkout's gate rather than isolate sessions | A git worktree per session | Owner decision 2026-08-19: sessions edit the same files too often, and the merges cost more than the isolation saves |
| Scope the staticcheck matrix by row count | Run the 38 rows as parallel processes | Owner decision 2026-08-19: the box is partitioned so concurrent sessions coexist, and a 38-way fan-out starves them |
| One selector, computed once, read by every stage | Per-stage change detection | A second copy drifts. `stagesForMode` already proved that: two duplicate the retired Makefile (current producers: `internal/le/` native action tables) stage lists drifted for an unknown period before `spec-fixit-verify-stage-ssot.md` deleted them |

## Known Limitations
- The whole-tree sweep still has to happen somewhere. This umbrella moves it to CI and to the cadence targets, and does not delete it.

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
