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
  `TestViewUnderAPathPlacesNoHintOnAnotherRow` (deleted once the design below
  placed the hints; the empty map of a view that cannot be placed is pinned by
  `TestUnplaceableViewUnderAPathPlacesNoHint`). `docs/guide/config-editor.md`
  now says a `show` inside an `edit` context shows no hints and `top show`
  shows them. Placing the hints needs to know which validated line a path
  view's first row is. The printer keeps no record of which statement owns
  which line. Searching the root text for the subtree is unsafe: a subtree
  can repeat, identical lines can sit under two parents, and the path can run
  through a folded line.

  **Design (approved by Thomas on 2026-12-05; his answer, voice-transcribed,
  was "ok A").** Existing mechanisms it extends: the comment scope of the
  config parser, which already visits every statement of a block once; the
  printer's list order; the reader that matches full-block rows to the
  screen's short lines (`unfolding`); and the view printer of a path
  (`serializeView`).

  1. Parser record. The config parser gains an opt-in record, enabled the way
     `SkipUnknownRoots` is: for each block, its statements in order, each with
     its name, its first row (the line of its first leading comment, else of
     its first word), its own line, and the tree it stored (none for a leaf).
     The comment scope writes it in one place, where it ends a statement. A
     block no comment scope reads has no record: a freeform or flex body, an
     inline-list entry, a row of positional values, a container written on
     its statement's line.
     → Decision: opt-in, so every other parse pays nothing.
     The read-back for placement also keeps a value the parser would refuse
     for its type or its YANG restrictions as written, by a second opt-in
     mode (`KeepRefusedValues`), so a candidate an API client wrote with such
     a value (`receive-hold-time 1`) reads back whole and the validator's hint
     on that statement is placed. A list key and every structural error stay
     refused. The tree read back is discarded after placement.
     → Decision (main thread, 2026-12-05): a lenient read for placement only,
     never a record kept by a refusing parse; no other parse changes.
  2. Position walk. The editor follows the view's path in the candidate tree
     and in the tree read back from the validated text at once: a container
     by name, a list entry by its place in the printer's order.
     → Constraint: never by storage key. Of two entries written `peer edge`
     the candidate can hold the survivor as `edge#1` while the text read back
     holds it as `edge`. The two lists must agree, place by place, on the key
     as written and on being deactivated, or the walk answers nothing.
  3. Start line. A block starts on the first row of its first statement; a
     bare list on the first row of its first entry; a leaf on the first row
     of its statement in its parent's record; a container the screen folds
     onto its line (`next hop X`, `bgp router-id X`) on that statement's line.
  4. Baseline. The view at the translated path is printed from the read-back
     tree, masked, in the screen's form, and the validated text must hold
     exactly those rows at the start line, dedented by the first row's indent
     (folded: the line ends with the one row).
     → Constraint (found in implementation): the validated text holds each
     secret's value and the view holds its placeholder, so a row that holds a
     placeholder is compared with the same line of the masked print of the
     whole read-back tree, which must have the validated text's line count.
  5. Map. The view's rows are matched to the baseline by the `unfolding`
     reader and shifted by the start line. Any miss in steps 2 to 5 answers
     the empty map, never nil, because nil means identity.
  6. Change view. The full blocks the gutter diffs under a path get their own
     map, built from their own text, and the gutter's map is composed with
     the map of the text it diffed.
  7. Header hints (Thomas's option A). A hint whose line opens the context
     itself, such as `peer edge {` for a missing mandatory field or a
     duplicate remote address, is not shown in that context's view. The
     status line names `show | errors`, and `top show` draws it. Recorded as
     a row of the Design decisions section of
     `docs/architecture/config/syntax.md`.
  8. Defect found on the way, fixed in this work (AC-2): the peer field
     search of the validator matched only a line that starts with the field,
     so a value error under a container the screen folds onto one line
     (`timer receive-hold-time 2`) fell back to the peer header.
  9. The web terminal reaches the same placement through the editor's
     command transport, proven by a unit in the web component.

  State on 2026-12-05: implemented by an editing agent; the main thread ran
  the config, cli and web packages, and one new test,
  `TestChangeViewUnderAPathPlacesTheHint`, failed on a wrong expectation (it
  asserted the change view prints `timer` on no row, but the file form keeps
  a container's one leaf on its line). That test now asserts the folds the
  file form opens (static routes) and keeps the peer case's placement. The
  lenient read of step 1 and its tests were added the same day, and the
  re-run of the owed tests waits on the main thread. The test judge approved
  deleting `TestViewUnderAPathPlacesNoHintOnAnotherRow`; its guard (an empty
  map, never nil, for a view that cannot be placed) is pinned by
  `TestUnplaceableViewUnderAPathPlacesNoHint`.

-> Constraint: none of the four items above is a correctness gap. The fifth
was a missing capability, not a wrong answer: a path view showed no hint,
and the guide said so, until the design above placed them. The AC-1 tail is explicitly
cosmetic (enforcement lands elsewhere and is done); the nushell item leaves three
working shells; both 2026-08-03 items are vocabulary and ergonomics on surfaces that
work today. Do not let the spec's existence imply urgency it does not have.

### Work item (re-homed 2026-12-15 from `spec-cli-command-rationalization-families`)

- **Editor commit reload failure rendered as success style (`plan/journal/failure-shown-as-success.md`, 2026-12-12)** - Commit `1d3de166fe` (`reloadFailure` in `internal/component/cli/model_commands_commit.go`) moved multiline reload failures into the wrapping viewport, while `feedbackLine` (`internal/component/cli/model_render.go`) still renders `commit failed:` status messages in `successStyle` (only `commit blocked` uses `errorStyle`) and single-line reload failures still refresh the config viewport. Return reload failures as errors so they draw in `errorStyle` and remain visible in the viewport.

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
| AC-1 | A candidate with a validation error inside `bgp peer edge`, shown by `show` after `edit bgp peer edge`, including a peer that repeats a line another peer also holds, a path through a folded line, the change view under a path, and a value the config parser refuses that an API client wrote (`receive-hold-time 1`, the fixture of `test/editor/validation/error-display.et`) | The hint sits on the row of the statement it names, the same statement `top show` marks, and no other row carries it; a view the editor cannot place shows no hint (an empty map, never nil); `docs/guide/config-editor.md` no longer says a view under a path shows no hints |
| AC-2 | A value error on a leaf whose container the screen folds onto one line inside a peer (`timer receive-hold-time 2`) | The issue's line is that folded line, not the peer's header line (scope widened on 2026-12-05 for the defect found while implementing AC-1) |
| AC-3 | A validation issue whose line opens the context (`peer edge {`), shown by `show` after `edit bgp peer edge` | No row of that view carries the hint; `show bgp peer` and `top show` draw it on the header row (Thomas's option A, 2026-12-05) |
| AC-4 | A display command run from its `/admin` page (taken on 2026-12-30). Today `commandArguments` (`internal/component/web/handler_admin.go`) posts only the arguments the command declares, so the page cannot narrow an answer | The page offers the pipe operations the command accepts, such as `\| limit 10`, and the answer is the one the CLI gives for the same line; a refused operation shows the CLI's refusal |
| (fill during design) | | |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestParserRecordsStatementLines`, `TestParserRecordsARepeatedEntry`, `TestParserRecordsNoStatementOfAScopelessBlock` | `internal/component/config/parser_record_test.go` | AC-1: the record's lines for a head comment and a blank line, leading comments, a folded container line, a repeat, and a block with no scope | written, not run |
| `TestParserKeepsARefusedValueForPlacement` | `internal/component/config/parser_record_test.go` | AC-1: a parser without `KeepRefusedValues` refuses a value outside its type on its line; with it the value is stored as written and every statement is recorded; a broken structure is still refused | written, not run |
| `TestViewUnderAPathPlacesTheHintOnItsStatement`, `TestBareListAndLeafViewsPlaceTheHint`, `TestFoldedContextPlacesTheHint`, `TestChangeViewUnderAPathPlacesTheHint`, `TestTwinContextsShowTheHintInOneOnly`, `TestSurvivingTwinKeepsItsHint`, `TestHeadCommentInTheContextBlock`, `TestFreeformContextPlacesNoHint`, `TestSecretRowDoesNotLoseTheContextItsHints` | `internal/component/cli/validated_span_test.go` | AC-1 | written; `TestChangeViewUnderAPathPlacesTheHint` rewritten after a wrong expectation, not re-run |
| `TestRefusedValuePlacesTheParserHint` | `internal/component/cli/validated_span_test.go` | AC-1: a candidate holding `receive-hold-time 1` set through `Editor.SetValue`, the validator's issue placed on `timer receive-hold-time 1` in the views of the peer and of `timer` | written, not run |
| `TestUnplaceableViewUnderAPathPlacesNoHint` | `internal/component/cli/validated_span_test.go` | AC-1: a view under a path the editor cannot place (a two-statement flex block; a freeform view prints no row, so the first fixture never reached the guard) carries an empty map, not nil, and no hint, with the gutter off and on; red if `Model.validationLinePlacer` answers nil there | written; fixture changed after the first run, not re-run |
| `TestContextHeaderHintIsNotShownInItsOwnView` | `internal/component/cli/validated_span_test.go` | AC-3 | written, not run |
| `TestValueErrorUnderAFoldedContainer`, `TestFoldedValueErrorNamesItsOwnContainer`, `TestFindFoldedFieldInPeer` | `internal/component/cli/validator_fold_value_test.go` | AC-2 | written, not run |
| `TestWebTerminalShowsHintsUnderAPath` | `internal/component/web/editor_hint_in_context_test.go` | AC-1 through the web terminal's producer | written, not run |
| `TestViewUnderAPathPlacesNoHintOnAnotherRow` | `internal/component/cli/model_change_view_hint_test.go` | Superseded: it pinned the empty map of a path view. Its PREVENTS assertion lives on in `TestViewUnderAPathPlacesTheHintOnItsStatement`, and its empty-map guard in `TestUnplaceableViewUnderAPathPlacesNoHint` | deleted, the test judge approved |

### Functional Tests
<!-- Provisional -- confirmed at the DESIGN gate. -->
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `cli-completion-nushell` | `test/ui/cli-completion-nushell.ci` | An operator using nushell gets the same completions bash/zsh/fish already give. | planned |
| `hint-in-edit-context` | `test/editor/validation/hint-in-edit-context.et` (drafted at `test/draft/editor/validation/`) | An operator types `edit bgp peer edge`, then `show`, on a peer with no local AS, and sees the hint on the `session {` row. | drafted, not run |

## Files to Modify
- (fill during design)

## Implementation Steps
- (fill during design)

## Mistake Log

### Wrong Assumptions
| What was assumed | What was true | How discovered | Impact |
|------------------|---------------|----------------|--------|
| The change view under a path prints no `timer receive-hold-time 180` line, since it prints full blocks | The file form keeps a container's one leaf on its line (`Form.canInlineContainer`, the rule that keeps `bgp router-id X`); only the edge fold of a key-only entry and the one-row group fold are screen-only | `TestChangeViewUnderAPathPlacesTheHint` failed in the main thread's run, 2026-12-05 | The test now asserts the static-route folds the file form opens, and keeps the peer case's placement only |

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
| `failure-shown-as-success.md` | 2026-12-12 | A failed editor commit is drawn as a success, and the viewport shows the config instead of the error |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Re-home into a new `spec-finish-*` rather than recreate `spec-followup-web-cli-ux.md` | Recreate the retired filename | The umbrella genuinely closed; recreating it would misrepresent finished work as open and break `git log --follow` on the retired file. `spec-finish-<subsystem>` is the documented convention for "subsystem shipped, residual bits left" (`plan/deferrals.md` header, 2026-07-06 triage). |

## Known Limitations
- (fill during design)
- The value error of AC-2 is reached only by an issue the YANG tree walk
  reports and the parser accepts. `receive-hold-time 2` itself is refused by
  the parser (`range "0 | 3..65535"` in the BGP config model), whose error
  carries its own line, so the fix is proven on the line search, not through
  the validator's entry point.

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
