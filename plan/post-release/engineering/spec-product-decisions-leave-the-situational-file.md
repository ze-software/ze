# Spec: product decisions leave the situational file for their design pages

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | docs |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Post-release: it moves rulings to the pages agents read before an edit, and no implemented feature fails to work as advertised without it |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

**This spec needs Thomas's authorisation before any edit to
`ai/META-DECISIONS-SITUATIONAL.md` or `ai/META-DECISIONS.md`.** Only he
authorises a change to either file (`ai/META-DECISIONS.md`, "Every session").
An agent may read both files and propose where each ruling goes. It changes
neither until he agrees.

`ai/META-DECISIONS-SITUATIONAL.md` was meant to hold how agents work in one kind
of situation. It also holds rulings about the product: what Ze's DNS resolver
serves, that BGP multi-session is not supported, the order in which an
environment variable and the configuration win. `ai/META-DECISIONS.md` holds a
few more, such as the order in which a configuration change is applied.

The home of a product ruling is the `## Design decisions` section of the page
that documents its subject (`ai/rules/rule-format.md`). An agent editing that
code reads the page first, a spec owes the row a verdict, and a commit that
changes the row is refused without Thomas. A ruling in the situational file has
none of that: it reaches only an agent that recognised its situation, and
nothing notices a design that breaks it.

The work, for each ruling in the two files:

1. Decide whether it is about the product or about how agents work. A ruling
   about agents stays where it is.
2. For a product ruling, find the page that documents its subject and write the
   proposed row: the decision as he stated it, what it forbids, its Source and
   its Date.
3. Show Thomas the row beside the text it replaces, and ask him to authorise
   both the row and the removal.
4. In one commit, add the row and remove the ruling, so that no ruling is ever
   in two places or in none.

## Constraints known today

- A row whose Source cites a section of either file is refused by
  `./le doc consistency` once that heading is gone. Find the rows that cite a
  section before removing or renaming its heading
  (`internal/le/doc/consistency/decisions.go`, `metaSectionProblem`).
- A moved row cannot cite the text the same commit removes. Its Source is a
  record under `plan/records/`, or the id of a commit that holds his words.
- A section left with no ruling goes with its heading, and its row in the table
  of `ai/INSTRUCTIONS.md` goes in the same commit. The start hook finds the
  sections by their heading level and refuses a file with none
  (`internal/le/ai/rules/ruleset/ruleset.go`, `SituationalDecisions`).
- The date of a ruling is the day he made it, which the two files leave out on
  purpose. Look for it in their git history. A date nobody can find is a
  question for him, never a guess.

## Related work

`plan/post-release/engineering/spec-design-decisions-walk-past-rulings.md` makes
the same kind of row from `plan/records/`,
`plan/learned/DESIGN-HISTORY.md` and the door lines. It reads neither of these
two files. A ruling found by both becomes one row.

## Required Reading

### Architecture Docs
- [ ] `docs/architecture/README.md`, "Page format" - the row format, and who may change a row
  → Constraint: a row is added by the main session, and changes or leaves its page only with Thomas
- [ ] `ai/META-DECISIONS.md` - which rulings stay, and the authorisation this spec needs

## Current Behavior (MANDATORY)

**Source files read:** (must read BEFORE you write this spec)
- [ ] `internal/le/doc/consistency/decisions.go` - `sourceProblem` and `metaSectionProblem`: what a row's Source may name
- [ ] `internal/le/ai/rules/ruleset/ruleset.go` - `SituationalDecisions`: how the sections of the situational file are found

**Behavior to preserve:**
- Every ruling, in his words. The work moves rulings and decides none

**Behavior to change:**
- A product ruling is a `## Design decisions` row on the page of its subject, and is no longer in either file

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| The Design decisions section | `docs/architecture/README.md`, "Page format" | Holds Thomas's decisions on the page of their subject | Extends: each moved ruling becomes a row in that format |
| The section check | `internal/le/doc/consistency/decisions.go`, `sourceProblem` | Refuses a row whose Source does not resolve | Does not change: every moved row passes it |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A bullet of `ai/META-DECISIONS-SITUATIONAL.md` or `ai/META-DECISIONS.md`

### Transformation Path
1. An agent sorts the bullet as product or agent work, and finds the page of its subject
2. Thomas authorises the row and the removal
3. One commit adds the row and removes the bullet

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Agent rules to design page | A row Thomas authorised | No |

### Integration Points
- The `## Design decisions` section of each page that documents a ruling's subject

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `./le doc consistency` over each page that gains a row | → | `sourceProblem` | to be named at design |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| to be named at design | the moved rows are documentation, judged by the existing `design-decisions` check | |

## Subsystems changed
- `docs/architecture/` - the pages that gain a row
- `ai/` - the two files that lose a ruling, and the section table of `ai/INSTRUCTIONS.md`

## Implementation Steps
1. **Phase: list** -- every ruling of the two files, sorted, with its page and its proposed row
2. **Phase: authorisation** -- Thomas agrees, changes or declines each row
3. **Phase: move** -- each agreed row is added and its ruling removed in one commit

## Checklist

### Goal Gates (MUST pass)
- [ ] Every ruling in the two files is listed as product or agent work, and Thomas has agreed the list
- [ ] Every product ruling he agreed to move is a row on its design page and is gone from the file it left
- [ ] `./le doc consistency` reports no `design-decisions` finding on a page that gained a row
- [ ] `./le ai rules report payload` still lists every section that stays
- [ ] `./le test unit pkg path ./internal/le/ai/rules/` and `./le test unit pkg path ./internal/le/doc/consistency/` green

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
