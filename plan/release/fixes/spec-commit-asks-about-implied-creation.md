# Spec: commit-asks-about-implied-creation

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | cli, config |
| Priority | P2 |
| Subsystem | config-cli |
| Release reason | A commit that answers success can publish an entry that a colleague had only pending: empty, or without the colleague's settings. Nobody is asked. The editor promises that question, and it is a shipped feature |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**Provenance.** Found while closing the spec of the shared draft
(`config-draft-replay-marker`, commit 45f1300f07), by reading the code. Not run: the
first step of this spec is a failing test for each case below. When a test passes on
today's code, that case is not a defect and leaves this spec.

**The problem.** You work in an entry that only a colleague's pending change makes. When
your commit would publish that entry, Ze promises to ask first
(`docs/architecture/config/change-file-structural-ops.md`, "A commit that did not
finish"). In two cases it does not ask.

**Case 1: a copy after a delete.** The entry `x` is not committed.

1. Marie types `set interface dummy x description test`, `set interface dummy x mtu 1400`
   and `save`.
2. You open the editor and see `x` in the shared draft. You type
   `delete interface dummy x mtu`, then `copy interface dummy x to y`.
3. Marie types `discard all`.
4. You type `commit now`.

Today the commit publishes `interface dummy x` and `interface dummy y`, both empty,
without a question. Without the `delete` in step 2, the commit is refused, because the
source of the copy is missing.

**Case 2: a list member inserted and deleted again.** The group `fresh` is not committed.

1. Marie types `set bgp group fresh session asn remote 65010` and `save`.
2. You open the editor. You type
   `insert bgp group fresh session community send standard first`, then
   `delete bgp group fresh session community send standard`.
3. You type `commit now`. Marie has neither committed nor discarded.

Today the commit publishes `bgp group fresh` without her setting, although you have
nothing left in it. It happens when the insert had to make the container of the list,
here `community`.

**What should happen.** The commit does not publish the entry in silence. Either it asks,
as it does for a setting in a colleague's pending entry, or Ze drops the creation that
nothing needs any more. Which of the two fits each case is for the design.

**The cause, as read.** Ze records a creation by itself before a copy, and before an insert
whose container does not exist (a `create-source` line, `Implied` in the code).
`typedChanges` in `internal/component/cli/editor_commit_stale.go` collects the changes
that a commit asks about. It leaves out these creations, because another change of yours
is taken to stand beside each one and to bring the question. It also leaves out deletions.
In case 1 only a deletion stands beside the creation, and in case 2 a deletion of the
member. So nothing brings the question, and the commit still runs the creation.

**Goal.** No commit publishes an entry of a colleague's pending change because of a
creation that Ze recorded by itself, unless the operator confirmed it.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/config/change-file-structural-ops.md` - "The shape" for the
  `create-source` line, "A commit that did not finish" for the questions of a commit
- [ ] `docs/architecture/config/yang-config-design.md` - `## Design decisions`, the rows of
  2026-12-27 on the shared draft and on ambiguous changes
  → Constraint: when Ze cannot tell what the operator meant, it asks at commit or discard,
  never at `save`, and it never drops a change silently

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/cli/editor_commit_stale.go` - `typedChanges` skips a line with
  no value and an operation marked `Implied`
- [ ] `internal/component/cli/editor_implicit_create.go` - `sessionChangesUnder` counts a
  deleted setting as a change of the session, so a copy gets a creation record.
  `dropIdleSources` drops a creation that serves nothing
- [ ] `internal/component/cli/editor_take_out.go` - `takeOut` is the only caller of
  `dropIdleSources`. A `delete` does not call it
- [ ] `internal/component/cli/editor_leaflist.go` - `writeThroughMemberOp` records the
  creation of a missing container. `writeThroughDeleteMember` drops the insert and keeps
  that creation

**Behavior to preserve:**
- An entry that you made yourself with `set` asks nothing when you rename or copy it
- The questions and texts of a commit that exist today

**Behavior to change:**
- The two cases above

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- `commit now` in a session of the config editor

### Transformation Path
1. The edits of the session record operations in its change file, a creation that Ze adds
   by itself among them.
2. The commit collects its questions from those operations and the settings
   (`commitQuestions`).
3. With nothing to ask, it runs the operations on the committed configuration and
   publishes the result.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Change file to editor | The `create-source` line, which exists | No |

### Integration Points
- `typedChanges` and `askMissingEntries` in `internal/component/cli/editor_commit_stale.go`
- `dropIdleSources` in `internal/component/cli/editor_implicit_create.go`

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `commit now` after case 1 | → | the questions of a commit | `test/editor/session/implied-creation-copy.et`, to be written first and seen red |
| `commit now` after case 2 | → | the questions of a commit | `test/editor/session/implied-creation-member.et`, to be written first and seen red |

## Acceptance Criteria

The design completes the expected behavior, for each case that a failing test proves.

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | Case 1 | The committed configuration holds neither `x` nor `y` unless you confirmed it | For the design |
| AC-2 | Case 2 | The committed configuration does not hold `bgp group fresh` unless you confirmed it, and Marie's setting is still pending for her | For the design |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestImpliedCreationOfCopySource` | Case 1, committed directly and staged, saved and not saved | to be written first |
| `TestImpliedCreationOfDeletedMember` | Case 2, the same forms | to be written first |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `implied-creation-copy` | `test/editor/session/*.et` | Case 1 | to be written first |
| `implied-creation-member` | `test/editor/session/*.et` | Case 2 | to be written first |

## Subsystems changed
- `internal/component/cli` - the questions of a commit, or the creations that Ze records
- `test/editor` - the two session tests

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- write the tests of both cases and run them on
   the unchanged code. A case whose test passes leaves this spec.
2. **Phase: design** -- choose, for each case, between the question and the drop of the
   creation. Then complete the acceptance criteria.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `guard-added-to-one-half-of-a-pair.md` | 2026-12-30 | a commit publishes a colleague's pending entry without asking |

## Known Limitations
- None recorded yet. The design has not started

## Checklist

### Goal Gates (MUST pass)
- [ ] Every AC row demonstrated
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/cli/` and `./le test functional editor`

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
