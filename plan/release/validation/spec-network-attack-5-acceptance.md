# Spec: network-attack-5-acceptance

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P2 |
| Subsystem | evidence |
| Release reason | The final check Thomas set for the attack work before the first release. |
| RFC gaps | - |
| Depends | `plan/release/validation/spec-network-attack-3-seeded-scheduler.md`, `plan/release/validation/spec-network-attack-4-campaigns.md` |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Prove that the attack tools find real hangs without help, then attack Ze for a
full week.** Child of `plan/release/validation/spec-network-attack-0-umbrella.md`.

### Part 1: old hangs, put back

A fair test needs two separate agents and a clean target.

| Role | Does | Must not |
|------|------|----------|
| Selector | Finds past hangs in the history, puts each back in its own copy, and keeps the list sealed | Tell the finder a protocol, a file or a count |
| Finder | Runs the tools of children 2 and 3 on each copy, with only their documented commands | Read the history, the journal, the sealed list, or the main checkout |
| Judge | Compares the findings with the sealed list | Change the tools or the list |

Rules for the set:

1. Include every past hang that network input can reach and that today's code
   can still express. State each one left out, and why.
2. Many fixes are part of a larger commit. Undo the fix by hand in the current
   code. Do not revert the commit.
3. Remove the regression test of that fix, and every comment that explains it.
   Otherwise the test finds the hang, not the tools.
4. Show first that each hang is real: a direct reproduction by the selector
   stops Ze.
5. Keep a second set that the tools have never seen. A tool improved after a
   miss is judged on the second set.
6. Include copies with nothing put back. A finding there is a new defect or a
   false alarm, and the judge says which.

**The copies are not development.** The repository forbids development in a copy
of the tree. These copies hold deliberate faults, are never edited to make a
product change, never commit, and are deleted after the run. Choice C-1 asks
Thomas to approve this exception.

### Part 2: the week

168 hours of continuous attack on one build, with every entry point of child 1
in rotation, in the lab and in process. The record shows the time spent on each
entry point, the number of seeds, coverage, and each oracle's result. The effect
of a finding on the 168 hours is choice C-2 of the umbrella.

A clean week does not prove that no fault remains. The report says what was
attacked and what was not.

## Required Reading

### Architecture Docs
- [ ] `AGENTS.md`, "Worktrees" - the rule that C-1 asks to relax for this test only
- [ ] `plan/journal/README.md` and `plan/known-failures/` - sources of past hangs, for the selector only
- [ ] `ai/owner/machines.md` - the limits on a long run on the server

## Current Behavior (MANDATORY)

**Source files read:** (2026-12-31)
- [ ] the git history - a message search for deadlock, hang, wedge, livelock and stuck returned 64 commits. Many are not hangs, or not reachable from the network. The selector must read each one.

**Behavior to preserve:** the main checkout never contains a fault that was put back.

**Behavior to change:** none.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Mutation testing | `internal/le/test/mutation` | Changes code and checks that a test fails | Does not replace this test: its changes are mechanical, not old hangs |
| Discrimination records | `standards/rfc/short/`, `./le rfc` | Prove that an RFC test fails when the behavior is broken | Same principle, applied to hangs |
| Job slots | `./le coord host` | Shares the server between agents | Extends: the week holds one slot |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The history holds enough network-reachable hangs for two sets | 64 commits match the search | One set, plus new faults of the same classes written by the selector and marked as such | The selector's count | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | The finder learns the answer from the tree | It names a commit or a removed test | Give it a tree with no `.git`, `plan/` or journal; log the files it reads |
| R-2 | The week stops for a reason that is not Ze, such as a reboot | A gap in the record | Continue from saved state, and count only the time that ran |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Each copy with a hang put back | The finder reports it and gives a replay that the judge runs with the same result | None: Thomas's check requires all of them |
| AC-2 | Each copy with nothing put back | The report is clean, or names a real defect that the judge confirms | None: a false alarm fails this check |
| AC-3 | 168 hours of attack on one build | Every oracle reports healthy, and every entry point has recorded time | None |
| AC-4 | The final report | It lists each entry point, its attack time, its coverage, and what was not reached | None |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| the command that starts the week | → | rotation over every entry point of child 1 | a short run with the same rotation visits each entry point |

## Subsystems changed
- `internal/le/test` - rotation, saved state and the report
- `docs/architecture/testing` - how to repeat this check before a later release

## Design presentation

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Temporary copies of the tree that hold the old hangs | (a) allow them for this test only, deleted after it (recommended); (b) test one hang at a time in the main checkout, which exposes other sessions to a broken tree | |

## Implementation Steps

1. **Phase: Selection** - the selector builds and seals both sets. It can start before the tools are complete.
2. **Phase: Rehearsal** - one day of rotation, to measure load on the server.
3. **Phase: Blind test** - part 1.
4. **Phase: The week** - part 2, on the build that is proposed for release.
