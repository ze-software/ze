# Spec: finish-web-cli-ux

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | api-web |
| Release reason | Adds a capability absent from the supported release; existing supported behavior and its obligations remain required. |
| Depends | - |
| Phase | - |
| Updated | 2026-12-05 |

## Post-Compaction Recovery

**Re-read these after context compaction:**
1. This spec file (you're reading it now)
2. `.claude/rules/planning.md` - workflow rules
4. `plan/deferrals.md` - the rows that point here

## Task

`spec-followup-web-cli-ux` shipped and was closed (
retired in `49d1185ed`). Two of its deferrals were never done and were left pointing at the
deleted spec file, so `commit_helper.py` refuses commits with "live deferrals without a
destination spec". This spec is that destination. It exists to hold the residual items, not
to redo the umbrella.

### Work items (re-homed 2026-07-16 from `plan/deferrals.md`)

- **Nushell shell-generator glue (from AC-8/9, 2026-07-09)** - AC-8 scoped completion to
  bash/zsh/fish (all wired and tested). Nushell's single-completer model needs separate
  wiring, plus `ze config show` config-section completion. its closure record does not
  mention nushell at all, so this was never started. Not urgent: three shells work.
- **Control-hiding on purpose-built workbench pages (from AC-1 tail, 2026-07-09)** - the
  bgp peers/groups/policy, system, firewall and interfaces Add buttons built via
  `workbench_table.html` / `WorkbenchTableData`. Those page builders construct table data
  without the `*http.Request`, so `ReadOnly` cannot be threaded without a wider refactor.
  **UI polish only**: enforcement is already complete (route gate 403 + per-mutation authz),
  so a read-only operator cannot mutate anything today; the controls are merely visible.

### Work items (re-homed 2026-08-03 from the retired deferral shard "cli-root-namespace-grammar")

Same species as the two above, and homeless for the same reason: their source spec
closed and its file is gone, leaving them pointing at prose. Both are CLI UX, neither
is a grammar defect -- the grammar half of that shard went to
`plan/post-release/engineering/spec-cli-root-namespace-grammar-deferred-gate-reach.md`.

- **Two `format` vocabularies (from Known Limitations, 2026-07-17)** - `set cli format`
  accepts text/table/json/yaml/ndjson (`internal/component/cli/model_keys.go`,
  `validCLIFormats`) while the editor's `format` pipe accepts only tree/config
  (`internal/component/cli/model_load.go`). Both are legitimate uses of the word.
  Reconciling them is a **UX decision, and it is the owner's**: an implementer picking
  one vocabulary to make the row close is picking the answer. Ask before designing.
- **`ze pipe` multi-operator (from Known Limitations, 2026-07-17)** - `runPipe`
  (`cmd/ze/ze_core_pipe.go`) joins argv into one pipe expression, so chaining needs a
  shell-quoted pipe. Accepting repeated operators natively is a usability change.

### Work item (added 2026-12-05 from the config-printer review)

Found by the main thread during the config-printer review work
(`plan/handover/2026-12-04-config-printer-review-findings.md`) and recorded in
`plan/journal/identity-default-hides-a-mapping.md`, row of 2026-12-05 on
editor validation hints. It is too large for that work, because placing the
hints needs a design of its own.

- **Validation hints in a view under an `edit` path (AC-1)** - in the config
  editor, a view under a path, such as `show` inside `edit bgp peer edge`,
  places no validation hint on its rows. `Model.validationLineMapping`
  (`internal/component/cli/model_render.go`) maps the rows of a view to the
  lines of the text validation checked, which is numbered from the root. At
  HEAD of 2026-12-04 it answered nil for a path view whenever the root display
  and the validated text had equal line counts, and `highlightValidationIssues`
  reads nil as identity, so the view's row i took the hint of root line i,
  which belongs to another statement. The work landing on 2026-12-05 answers an
  empty map for every path view: no hint rather than a wrong one, pinned by
  `TestViewUnderAPathPlacesNoHintOnAnotherRow`. `docs/guide/config-editor.md`
  now says a `show` inside an `edit` context shows no hints and `top show`
  shows them. Placing the hints needs to know which validated line a path
  view's first row is. The printer keeps no record of which statement owns
  which line. Searching the root text for the subtree is unsafe: a subtree
  can repeat, identical lines can sit under two parents, and the path can run
  through a folded line. Two structural candidates came up: (1) the tree-diff
  walker records the row range of the node at the path; (2) the printer
  answers the line a subtree starts on. Not designed.

-> Constraint: none of the four items above is a correctness gap. The fifth
is a missing capability, not a wrong answer: since 2026-12-05 a path view
shows no hint, and the guide says so. The AC-1 tail is explicitly
cosmetic (enforcement lands elsewhere and is done); the nushell item leaves three
working shells; both 2026-08-03 items are vocabulary and ergonomics on surfaces that
work today. Do not let the spec's existence imply urgency it does not have.

## Required Reading

### Architecture Docs
- [ ] The `followup-web-cli-ux` closure record (retired with the learned corpus) - what the umbrella delivered and why these were cut
  → Constraint: (fill during research) confirm the AC-1 enforcement claim against the producing authz code before treating this as cosmetic.

**Key insights:** (fill during research)

## Current Behavior (MANDATORY)

**Source files read:** (fill during research)
- [ ] `internal/plugins/completion/nushell.go` - the nushell generator as it stands

**Behavior to preserve:** bash/zsh/fish completion, and the existing route-gate/authz enforcement.

**Behavior to change:** (fill during design)

## Data Flow (MANDATORY)

### Entry Point
(fill during research)

### Transformation Path
1. (fill during research)

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| (fill during research) | | [ ] |

### Integration Points
- (fill during research)

### Architectural Verification
- [ ] No bypassed layers (data flows through intended path)
- [ ] No unintended coupling (components remain isolated)
- [ ] No duplicated functionality (extends existing, doesn't recreate)
- [ ] Zero-copy preserved where applicable (uses refs, not copies)
- [ ] Registration over hardcoding

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The AC-1 tail is cosmetic only: a read-only operator is already blocked by the route gate + per-mutation authz, so visible controls cannot mutate | `plan/deferrals.md` row (2026-07-09) asserts "enforcement is already complete (route gate 403 + per-mutation authz)" | If enforcement is NOT complete, this is a security gap, not UI polish, and the priority changes entirely | Read the producing authz/route-gate code and drive a read-only operator against one mutation endpoint | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Threading `ReadOnly` into `WorkbenchTableData` is the "wider refactor" the original spec avoided; it may grow past the value of hiding a button | The change starts touching page builders unrelated to the ones listed | Stop and re-scope; the enforcement is already correct |

## Wiring Test (MANDATORY — NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| (fill during design) | → | (fill during design) | (fill during design) |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior |
|-------|-------------------|-------------------|
| AC-1 | A candidate with a validation error inside `bgp peer edge`, shown by `show` after `edit bgp peer edge`, including a peer that repeats a line another peer also holds and a path through a folded line | The hint sits on the row of the statement it names, the same statement `top show` marks, and no other row carries it; `docs/guide/config-editor.md` no longer says a view under a path shows no hints |
| (fill during design) | | |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| (fill during design) | | | |

### Functional Tests
<!-- Provisional -- confirmed at the DESIGN gate. -->
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cli-completion-nushell` | `test/ui/cli-completion-nushell.ci` | An operator using nushell gets the same completions bash/zsh/fish already give. | planned |

## Files to Modify
- (fill during design)

## Implementation Steps
- (fill during design)

## Mistake Log

### Wrong Assumptions
| What was assumed | What was true | How discovered | Impact |
|------------------|---------------|----------------|--------|

### Failed Approaches
| Approach | Why abandoned | Replacement |
|----------|---------------|-------------|

### Escalation Candidates
| Mistake | Frequency | Proposed rule | Action |
|---------|-----------|---------------|--------|

## Design Insights

- A closed spec's deferrals outlive it. `spec-followup-web-cli-ux` was retired correctly
  (work done, learned summary written, file `git rm`-ed) but its two open deferral rows kept
  naming the deleted file, so `commit_helper.py`'s destination check blocked unrelated
  commits repo-wide until someone re-homed them. Closure should re-point surviving deferrals.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `identity-default-hides-a-mapping.md` | 2026-12-05 | editor validation hints in a view under an `edit` path |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Re-home into a new `spec-finish-*` rather than recreate `spec-followup-web-cli-ux.md` | Recreate the retired filename | The umbrella genuinely closed; recreating it would misrepresent finished work as open and break `git log --follow` on the retired file. `spec-finish-<subsystem>` is the documented convention for "subsystem shipped, residual bits left" (`plan/deferrals.md` header, 2026-07-06 triage). |

## Known Limitations
- (fill during design)

## Review Gate

### Run 1 (initial)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Fixes applied

### Run 2+ (re-runs until clean)
| # | Severity | Finding | Location | Action |
|---|----------|---------|----------|--------|

### Final status
- [ ] `/ze-review` re-run shows 0 BLOCKER, 0 ISSUE
- [ ] All NOTEs recorded above (or explicitly "none")

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|

### AC Verified (grep/test)
| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|

## Checklist

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] End-to-End User Stories: every story has a working path and a passing test
- [ ] Wiring Test table complete — every row has a concrete test name, none deferred
- [ ] `/ze-review` gate clean (Review Gate section filled — 0 BLOCKER, 0 ISSUE)
- [ ] `./le verify worktree` passes (lint + all ze tests)
- [ ] Feature code integrated (`internal/*`, `cmd/*`)
- [ ] Integration completeness proven end-to-end
- [ ] Documentation Update Checklist answered Yes/No with source evidence
- [ ] Architecture docs and guides updated where changed behavior is documented
- [ ] Critical Review passes (all 6 checks in `ai/rules/quality.md` — no failures)
- [ ] Risks & Assumptions: every A-N confirmed or broken (none `unvalidated`)

### Quality Gates (SHOULD pass — defer with user approval)
- [ ] RFC constraint comments added
- [ ] Implementation Audit complete
- [ ] Mistake Log escalation reviewed

### Design
- [ ] Abstract when you can (2+ use cases?)
- [ ] No speculative features (needed NOW?)
- [ ] Single responsibility per component
- [ ] Explicit > implicit behavior
- [ ] Minimal coupling

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional tests for end-to-end behavior
- [ ] Interop tests for protocol features (or N/A with justification)
- [ ] Goal Validation table filled with concrete evidence

### Completion (BLOCKING — before ANY commit)
- [ ] Critical Review passes
- [ ] Partial/Skipped items have user approval
- [ ] Implementation Summary filled
- [ ] Implementation Audit filled
- [ ] Write learned summary to `plan/learned/NNN-<name>.md`
- [ ] **Commit A:** code + tests + docs + spec (with all edits) + learned summary + counter bump
- [ ] **Commit B:** `git rm plan/<spec>` only

## Work Inherited From a Deferral Row

<!-- The deferral directory was deleted on 2026-09-05. A row that named this spec as
     its destination is reproduced here, so the item and the reasoning behind it
     survive the directory. Each row is outstanding work this spec owns. -->

### From `cli-root-namespace-grammar.md`, 2026-07-17

Deferred by spec-cli-root-namespace-grammar (Known Limitations).

Reconcile the two `format` value vocabularies: `set cli format` accepts text/table/json/yaml/ndjson (`internal/component/cli/model_keys.go`) while the editor's `format tree/config` pipe accepts only tree/config (`internal/component/cli/model_load.go`)

### From `cli-root-namespace-grammar.md`, 2026-07-17

Deferred by spec-cli-root-namespace-grammar (Known Limitations).

Let `ze pipe` accept repeated operators natively instead of requiring a shell-quoted pipe (runPipe joins argv into one pipe expression, `cmd/ze/ze_core_pipe.go`)

### From `fixit-cli-view-registry.md`, 2026-07-19

Deferred by spec-fixit-cli-view-registry Design2.

full owner-package view self-containment (Design 2) + migrate the generic monitor + future traffic views onto the registry

### From `followup-web-cli-ux.md`, 2026-07-09

Deferred by spec-followup-web-cli-ux AC-1 tail.

Control-hiding on purpose-built workbench pages (bgp peers/groups/policy, system, firewall, interfaces Add buttons via `workbench_table.html`/`WorkbenchTableData`)
