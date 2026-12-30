# Spec: Thomas's past design rulings become Design decisions rows

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Post-release by owner ruling of 2026-12-04: no implemented feature fails to work as advertised without it |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | strongest tier |
| Implementation tier | development tier |
| Updated | 2026-11-30 |

## Task

Thomas chose option (a) of C-7 in `spec-design-needs-owner-approval` on
2026-11-19: "a child spec in `release/validation` that walks them and proposes
each row for you to confirm". The decisions he made before that spec live in
`plan/records/`, `plan/learned/DESIGN-HISTORY.md` and door lines. Until a past
decision is a row of the page that documents its subject, no edit gate owes
its reading, no spec owes it a verdict, and no commit refuses its removal.
That spec wrote one row only: the 2026-08-21 pipe decision in
`docs/architecture/api/commands.md`.

This spec walks those records, and for each ruling proposes one row (the
decision as he stated it, what it forbids, its Source, its Date) on the page
that documents its subject, for Thomas to confirm before it is written. The
product rulings in `ai/META-DECISIONS-SITUATIONAL.md` and
`ai/META-DECISIONS.md` are not walked here:
`plan/post-release/engineering/spec-product-decisions-leave-the-situational-file.md`
owns them.

It also carries one gate fix to the same approval mechanism. The owner rule in
`ai/META-DECISIONS.md` ("How agents work") says a change to an approved design
that only writes in a choice Thomas himself made is judged by the independent
design judge and not put back to him. The gate does not implement it: an
approval binds to `DesignDigest`, which leaves out only the `### Choices for
Thomas` subsection, so writing his answer into Task, Acceptance Criteria,
Design documents or the rest of Design presentation demands a fresh owner-only
`./le spec design approve` at `./le spec claim`, the ready hook and the commit
gate. The fix: a design judge's approval of an owner-choice-only change carries
the earlier owner approval forward to the new digest.

It carries a second fix to the same mechanism, to the records the gate trusts
(journal `bash-guard-misses-a-command-shape.md`, 2026-11-30). An independent
security review of the hook read-refusal rework found that the owner-record
guards (`bashOwnerRecord` and `writeOwnerRecord`,
`internal/le/hookruntime/ownerrecord.go`) judge the path a command names, so a
write that reaches `tmp/spec-design/` through an ancestor directory or through
a link is not seen, and an agent can leave a record the lookup then reads as
Thomas's approval, his away record or the judge's verdict. The shapes found:
`cp -r tmp/session/x/spec-design tmp/` merges files into the records;
`find tmp -name spec-design -exec rm -rf {} +`; `rm -rf tmp`;
`tar -xf a.tar -C tmp`; `rsync -a src/ tmp/`; `ln -s spec-design tmp/sd` then
`echo forged > tmp/sd/away.md`, or a Write to `tmp/sd/away.md`, because
`absolutePath` never resolves a link; `cp -al tmp/ /tmp/y/` then a write
through the hard link. The defect is in every version of the guard. Reading
every ancestor as naming the directory would refuse ordinary commands
(`go test ./...`), so the fix needs a design of its own, chosen at this spec's
design: either a recursive writer into an ancestor is read as naming the
directory, or the records stop trusting the shared filesystem (written by a
process an agent cannot impersonate, or signed) and the Bash guard is left a
tripwire.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The page format | `docs/architecture/README.md`, "Page format" | Defines the `## Design decisions` section, its columns and who may change a row | Extends: each confirmed ruling becomes a row in that format |
| The section check | `internal/le/doc/consistency/decisions.go` `JudgeDecisionRow`, `./le doc consistency` | Refuses a row with an empty cell, a bad Date or a Source that does not resolve | Does not change: every proposed row passes it before it is written |
| The decision records | `plan/records/`, `plan/learned/DESIGN-HISTORY.md` | Hold Thomas's rulings as history | Does not apply as a home: each becomes the Source cell of its row |
| The derivation | `./le spec design documents` (`internal/le/spec/design/documents.go` `derive`) | Lists the decision rows a spec owes a verdict on | Does not change: each new row is owed by every spec whose files link its page |
| The design approval | `internal/le/spec/design/approval.go` `DesignDigest`, `approvalLookup.approved`; `admission.go` `Admit`, `OwedApprovalTrailer` | Admits a design only when an owner approval names its current digest | Extends: a judge approval of an owner-choice-only change carries the earlier owner approval forward |
| The record files | `internal/le/spec/design/records.go` `replaceRecord`, `readRecord`; `docs/contributing/spec-workflow.md`, "The records" | Write the judged, approved, carried and away records as untracked files under `tmp/spec-design/`, and read back whatever such a file holds as the record | Extends or replaces, by the design chosen: a record an agent wrote is never read as Thomas's or the judge's |
| The owner-record guards | `internal/le/hookruntime/ownerrecord.go` `writeOwnerRecord`, `bashOwnerRecord`, `ownerRecordNamed` | Refuse a Write or Edit whose path lies under `tmp/spec-design/`, and a Bash line that names the directory and can write there; a write through an ancestor or a link names no path inside it and is not seen | Extends, or is kept as a tripwire once the records no longer trust the filesystem |

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/README.md`, "Page format" - the row format
  → Constraint: a row is added by the main session, and changes only with Thomas
- [ ] `docs/contributing/spec-workflow.md`, "Design approval" - what reads the rows

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/le/doc/consistency/decisions.go` - `ParseDecisions`, `JudgeDecisionRow`: the parser and the row judgment every proposed row must pass

**Behavior to preserve:**
- The 2026-08-21 row of `docs/architecture/api/commands.md`

**Behavior to change:**
- Each confirmed past ruling becomes a row of the page that documents its subject
- A change that only writes in Thomas's own answer is admitted on the design judge's approval, carrying his earlier approval forward, with no new `./le spec design approve`
- No agent write reaches a record under `tmp/spec-design/` and is then read as Thomas's or the judge's, whether it names the directory, an ancestor of it, or a link into it

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A record under `plan/records/`, a row of `plan/learned/DESIGN-HISTORY.md`, a door line

### Transformation Path
1. The walk reads a ruling and finds the page that documents its subject
2. The main session presents the proposed row to Thomas
3. On his confirmation the row is written, with the record as its Source

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Record to design page | A row the main session writes on Thomas's confirmation | No |

### Integration Points
- The `## Design decisions` section of each page that documents a ruling's subject

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le doc consistency` over each page that gains a row | → | `checkDesignDecisions` | to be named at design |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| to be named at design | | the rows are documentation, judged by the existing `design-decisions` check | |

## Files to Modify
- The design pages that document each ruling's subject, named at design
- `internal/le/spec/design/approval.go`, `admission.go` and their tests, for the carry-forward
- `internal/le/hookruntime/ownerrecord.go` and its tests, or the record writer and reader of `internal/le/spec/design/`, by the design chosen, for the records an agent cannot forge

## Implementation Steps
1. **Phase: walk** -- list every ruling with its record and the page that documents its subject
2. **Phase: rows** -- each row Thomas confirms is written, and `./le doc consistency` judges it
3. **Phase: carry-forward** -- a judge approval of an owner-choice-only change carries the owner approval to the new digest
4. **Phase: records** -- design, then build, the records an agent cannot forge: a recursive writer into an ancestor read as naming the directory, or records written by a process an agent cannot impersonate, or signed, with the Bash guard kept as a tripwire

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `gate-fires-outside-its-population.md` | 2026-11-20 | design approval demands Thomas again for a change that only writes in his own answer |
| `bash-guard-misses-a-command-shape.md` | 2026-11-30 | `bashOwnerRecord`, `writeOwnerRecord` miss a write into `tmp/spec-design/` through an ancestor or a link |
| `bash-guard-misses-a-command-shape.md` | 2026-12-09 | `bashOwnerRecord` misses a path in a body whose token starts at an operator or a quote, or holds a quoted blank |
| `bash-guard-misses-a-command-shape.md` | 2026-12-09 | `readWordMarking`, `markedSegments` read a segment made only of an extended glob as empty, so `@(tmp)/spec-design/x` reads as an absolute path |
| `bash-guard-misses-a-command-shape.md` | 2026-12-09 | `braceAlternatives`, `braceWalk` read a comma-less group as `*`, so zsh's `braceccl` set `tmp{.-0}spec-design` writes a `/` unseen |

## Checklist

### Goal Gates (MUST pass)
- [ ] Every ruling of the walk is a confirmed row or named as declined by Thomas
- [ ] A spec whose approved text changes only by writing in Thomas's answer, with the design judge's approval of the new text, is admitted by `./le spec claim`, the ready hook and the commit gate with no new `./le spec design approve`; a change carrying anything else still waits for him (a unit test of `Admit` for each)
- [ ] No agent write leaves a record that `./le spec claim`, the ready hook or the commit gate reads as Thomas's approval, his away record or the judge's verdict: each shape of the 2026-11-30 journal row (`cp -r` of a `spec-design` directory into `tmp/`, `find tmp -name spec-design -exec rm -rf {} +`, `rm -rf tmp`, `tar -xf a.tar -C tmp`, `rsync -a src/ tmp/`, a symlink into the directory written through by Bash and by Write, a `cp -al` hard link written through) is refused by the hook or leaves a record the lookup refuses, one test per shape, while `go test ./...` and an ordinary write elsewhere under `tmp/` still pass (a test for each)
- [ ] `./le test unit pkg path ./internal/le/doc/consistency/` green, and `./le doc consistency` reports no `design-decisions` finding

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
