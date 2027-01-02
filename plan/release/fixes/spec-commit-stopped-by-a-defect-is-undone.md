# Spec: commit-stopped-by-a-defect-is-undone

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | config |
| Priority | P1 |
| Subsystem | daemon |
| Release reason | A commit that a Ze defect stops part-way leaves a part of it in use. The owner ruled on 2027-01-01 that a commit that fails leaves everything as it was |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2027-01-02 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

Every statement about the code was read on 2027-01-02. Nothing was run, and no test shows any of the three defects yet.

## Task

Thomas was asked whether to write the spec for a proposal that checks the whole commit before anything is changed. He answered (typed, `plan/records/ruling-refused-commit-changes-nothing.md`):

> "Yes, we should always have things left as they were if the commits fail. So we should check things beforehand to ensure that it's fine. I believe the protocol we have allows us to do multiple passes of checks if required"

A defect in Ze (a Go panic) can stop a commit after it has changed something. Ze contains the panic and goes on. Three cases then break the ruling:

| # | Defect | Producing function | What an operator meets |
|---|--------|--------------------|------------------------|
| 1 | A `commit confirmed` whose apply is stopped keeps the part that applied | `Window.applyArmed` (`internal/component/config/confirm/confirm.go`) opens the window with its deadline, and `Window.Accept` admits an accept of it | The part stays in use until the deadline, for up to an hour, and `commit accept` makes it permanent |
| 2 | A panic inside the transaction coordinator leaves what the plugins applied, and no revert finds it | `reloadConfig` (`internal/component/plugin/server/reload.go`) records the compensation, and sets the running tree, only after `runTxCoordinatorWithDeferred` returned. A panic also leaves the bus configuration of the candidate in use | The running tree still equals the earlier configuration. The revert of a confirmed or a monitored commit compares two equal trees and answers "no changes", so the part stays until Ze restarts, and the answer says that Ze rolled the commit back. A `commit now` has the same part in use, with no revert at all |
| 3 | The candidate of some commits stays staged | The web editor settles its candidate only when the reload answered an error (`internal/component/web/editor.go`), and so does a push of the fleet hub (`applyManagedPush`, `cmd/ze/hub/managed.go`). Commits from an API and uploads are still to be read. A commit from `ze cli`, `ze config edit` and `ze ssh` removes its own (`Model.reloadStagedCommit`, `internal/component/cli/model_commands_commit.go`) | Each later commit is refused with "candidate config already staged" until Ze restarts |

Goal: a commit that a defect stops leaves the running configuration, the kernel, VPP and every plugin as they were before it, on every surface, and the answer is true.

`commit monitored` already does this for a defect outside the coordinator (`Window.tryMonitored`, `internal/component/config/confirm/monitored.go`). Case 1 is the same mechanism for `commit confirmed`.

Case 2 comes first when they are implemented: an undo at once, as in case 1, undoes nothing while the revert finds two equal trees.

This work left `spec-commit-monitored` at its closure, and the rows that had no owner in `plan/release/fixes/spec-refused-commit-changes-nothing.md`.

## Required Reading

- [ ] `ai/doors/system.md` - platform-wide contracts and boundaries
- [ ] `docs/architecture/config/transaction-protocol.md` - "Design decisions", and the rollback phase
  → Decision: a commit or a reload that fails leaves everything as it was, and a failure during the apply is undone to the same state (Thomas, 2027-01-01)
- [ ] `docs/guide/config-editor.md` - "Commit Confirmed" and "Commit Monitored"
  → Constraint: the record of the window is saved before the apply, so a daemon that stops reverts at its next start

## Current Behavior

**Source files read:**
- [ ] `internal/component/config/confirm/confirm.go` - `applyArmed` arms the window on the way out of a panic, with the deadline recorded before the apply
- [ ] `internal/component/config/confirm/monitored.go` - `tryMonitored`, `armUndo` and `restoreContained`, the undo at once of a monitored commit
- [ ] `internal/component/config/confirm/panic_guard.go` - `Window.write`, which answers the caller that the configuration may be partly applied
- [ ] `internal/component/config/confirm/store.go` - `StagedReloadRevert`, which reverts through the normal reload
- [ ] `internal/component/plugin/server/reload.go` - `reloadConfig`, what it changes before and after the coordinator

**Behavior to preserve:**
- A confirmed commit whose apply completed keeps its countdown, its messages and its record
- An apply that answers an error is undone by the transaction, as today
- A contained panic ends one write, and the daemon goes on

**Behavior to change:**
- The three cases of the table

## Existing Mechanisms

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Undo at once of a monitored commit | `internal/component/config/confirm/monitored.go` `Window.tryMonitored` | Reverts inside the request that a defect stopped, and refuses `commit accept` until the revert worked | Extends to `commit confirmed` |
| Compensation of a reload | `internal/component/plugin/server/reload_compensation.go` `recordReloadCompensationWithBus` | Undoes a transaction that committed, when a later step of the same reload is refused | To be settled in design: it is recorded too late for a panic |
| Rollback of the transaction | `docs/architecture/config/transaction-protocol.md`, "Phase 3: Rollback" | Undoes the plugins that applied when one of them fails | To be settled in design: a panic of the coordinator does not reach it |
| Clearing of a staged candidate | `internal/component/cli/model_commands_commit.go` `Model.reloadStagedCommit`, `internal/component/config/confirm/store.go` `StagedReloadRevert` | Each removes its own candidate when a defect stops its reload | Extends to the other writers, or moves to the one place that they share |

## Data Flow

### Entry Point
- A commit, from any surface

### Transformation Path
1. The commit stages a candidate and reloads
2. A defect stops the reload, or the coordinator inside it
3. What applied is undone, the candidate is removed, and the answer says so

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Coordinator ↔ plugins | The rollback messages of the transaction | No |

### Integration Points
- To be named in design

## Risks & Assumptions

| ID | Assumption / Risk | Basis / Early signal | Validation / Mitigation | Status |
|----|-------------------|----------------------|-------------------------|--------|
| A-1 | After a panic in the coordinator, the plugins still answer a rollback | `reload.go`, not tested | A test with a coordinator that panics after one plugin applied | unvalidated |
| R-1 | The undo meets the same defect | The crash records | Ze says that the undo failed and keeps the record, so that a restart reverts | open |

## Wiring Test

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `commit confirmed 300` whose apply a defect stops | → | `Window.applyArmed` | `TestConfirmedCommitStoppedByADefectIsUndoneAtOnce` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A defect stops the apply of a `commit confirmed` | Ze reverts in the same request. Inside an earlier window it goes back to before the first commit. The answer says that Ze rolled the commit back and names the command that shows the crash record. Until a revert works, `commit accept` and each new commit are refused |
| AC-2 | The coordinator panics after one plugin applied, for `commit now`, `commit confirmed` and `commit monitored` | That plugin, the kernel or VPP, and the bus configuration hold what they held before the commit. No answer says that Ze rolled back what it did not |
| AC-3 | A defect stops the reload of a commit from the web editor, an API, an upload or the fleet hub | The next commit is accepted with no restart |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestConfirmedCommitStoppedByADefectIsUndoneAtOnce` | AC-1 | |
| `TestCoordinatorPanicUndoesWhatApplied` | AC-2 | |
| `TestStoppedReloadLeavesNoCandidate` | AC-3, one case for each writer | |

### Functional Tests (when operator-facing)
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| To be settled in design | - | A defect needs a fault that only a test can inject | |

## Subsystems changed

Design names them. The code of the three cases is in the files of Current Behavior.

## Implementation Steps

1. **Phase: Fix and prove** -- one failing test for each case, then case 2, case 1 and case 3

## Checklist

- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] The targeted tests pass: `./le test unit pkg path internal/component/config/confirm/`, `./le test unit pkg path internal/component/plugin/server/` and `./le test functional reload`
- [ ] The limit "A rollback after a defect in Ze can be incomplete" leaves `docs/guide/config-editor.md`, and its sentence leaves `docs/architecture/config/transaction-protocol.md`
