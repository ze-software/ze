# Design: spec tooling for the citation and no-file-list rules

A strongest-tier read-only design, made 2026-11-29 against the working tree, answering Thomas's order "Update the tooling to make sure that we are consistent with the new rules". Not yet presented to Thomas; its last section holds his questions. Implementation follows his answers. Kept here so a fresh session has it.


Read-only design. I ran nothing and changed nothing. Every producer named below was read in the working tree, so it includes the uncommitted work.

Three things need Thomas before implementation starts; they are in the last section. The main one: the feature check, the daemon-proof gate and the template's test tables all still need a spec to name paths, so "a spec does not name files" needs a boundary.

## State of the tree that differs from the brief

- `internal/le/hookruntime/specmechanisms.go` and `docs/contributing/spec-workflow.md` carry no uncommitted diff now, so (c) and the page part of (b) appear to have landed (HEAD is 25 ahead).
- `internal/le/doc/consistency/decisions.go` and `decisionschange.go` are dirty (another session, +131/-76). Question 1 needs one method there.
- Every file of `internal/le/spec/design/` that this work edits is dirty from (a) or (b): `check.go`, `documents.go`, `specfile.go`, `judge.go`, `actions.go`, `answers.go`.
- None of (d)'s files (`derivednames.go`, `ownerrecord.go`, `afterline.go`, `postbash.go`) is touched by this design.

## 1. Identifying a decision row

**Today.** A row has four cells (`Decision`, `It forbids`, `Source`, `Date`) and no id. `docconsistency.DecisionRow.key()` is every cell joined. `coversDecision` (`check.go`) accepts a spec row when its Binding statement contains the Decision cell. `Departure.names` (`approve.go`) is a second copy of that rule, used by the decision-change commit gate.

**Choice: a derived citation token, `row <date> <8 hex>`.**
- The hex is the first 8 digits of SHA-256 over the blank-normalised Decision and It forbids cells. Those two cells are what binds; Source and Date are left out so a moved record path does not stale every citation and send approved designs back to the judge.
- The token is matched by its hex alone. The date is for the reader and for the report.
- It is written unquoted in the existing `Binding statement` cell. The six columns do not change, because `documentsTable` refuses any other header and 116 specs carry it.
- Inserting or reordering rows changes nothing. Editing either cell makes the token unresolvable.

**Mechanism changes.**
- `DecisionRow` gains an exported `Citation()` in `docconsistency`, the owner of row identity.
- `coversDecision` and `Departure.names` become one function: the statement cites the row when it contains the Decision cell (the existing quote, kept as is) or is that row's token.
- `judgeRow`/`statementProblems` gain a citation branch beside `quoteProblems`. `pageCache.page` already parses Facts; it parses decisions too.
- `derivation.Text` prints each owed row as page, line and token, so the token is copied from the tool and never typed.
- `renameProblem` (`carry.go`) accepts a re-citation by the rule it has for quotes: the approved token no longer resolves and the new one does.

**What the check reports.** A token that no row of the page carries gives: "cites a decision row that changed or no longer exists", followed by the page's current rows of that date with their tokens, and the fix (read the section, re-cite, re-judge the verdict). It cannot tell "changed" from "removed", which is how the rule words it.

**Forecloses.**
- An id column on the pages (more readable, for example `core-design.md#vpp-kernel-mismatch`). It would change all 109 rows on 29 pages, and `./le doc consistency` refuses a changed row without his `decision-change`.
- Refusing a quote in a new spec. The tooling cannot tell whether "the spec's argument needs its words", and a hook judges form, never wording.
- Converting an approved quote to a token through `carry`. It is not needed, since old specs are not rewritten.
- Facts rows keep whole-cell quoting (`factCellProblems`, another session's work). The same token fits `FactRow` once that lands; the rule names decision rows only.

## 2. Where owed pages and rows come from

**Today.** `derive` (`documents.go`) takes `speccitation.SpecSourceFiles`, which reads the bullets of `## Files to Modify` and `## Files to Create` (`isSpecFilesHeading`). For each file it adds the `// Design:` pages, the anchored architecture pages and the covering doors. It then adds the pages `modifiedPages` names, then every decision row of all of them.

**Choice: the spec declares the directories it changes, and the same derivation expands them.**
- A new section `## Subsystems changed` replaces the two file sections. It holds one bullet per package or subtree, with what changes there.
- `isSpecFilesHeading` accepts the new heading. A directory expands to the tracked source files under it, and `derive` runs unchanged on the result. `docindex.Build` and `DocumentsByPath` already hold the file-to-page edges, and `doorindex.Covering` already takes a directory path.
- There is one derivation path for both forms. An existing spec's file bullets are still used, so its table and check give the same answer as today.
- The door stays derived from the path, as `writeSpecDoorsRead` already does, so no list of subsystems is written anywhere.

**Why a directory and not a door.** A door-level declaration makes tables wide. Counted from `// Design:` headers: `internal/component/bgp` links 12 pages that carry decisions, `internal/plugins` 11, `internal/le` 7. `core-design.md` alone has 13 rows. A package path keeps the table near today's size without naming a file.

**Forecloses.**
- A door-id or `Subsystems` header field. The existing `| Subsystem |` row means the release component id (17 homepage ids), hence the section name `Subsystems changed`.
- A second derivation for old specs.
- `modifiedPages` has no source in the new form, so "cannot be silent on a page the spec modifies" applies to legacy specs only. A `departs` row and `### Documents departed from` carry the page change in the new form.

## 3. The spec-edit gate

Three gates fire on a spec edit.

| Gate | Requires today | New form |
|------|----------------|----------|
| `writeSpecDoorsRead` (`specdoors.go`) | `system.md`; every door covering any path token in the spec (`specRepoPaths`); the Design decisions section of each `.md` page named and of the header pages of each code file named (`specDesignPages`) | No logic change. A declared directory reaches its doors through `Covering`. The pages are those the Design documents table names, so a verdict row cannot be written before its section is read. Only `specDoorReason` changes |
| `writeDesignEvidence` / `designSubjects` (`designevidence.go`) | A current read of every producer named under Current Behavior, Files to Modify and Files to Create | No logic change. A new spec has only Current Behavior, which is evidence of what was read. Only the refusal text changes |
| `writeSpecMechanisms` / `daemonProofProblem` (`specproof.go`) | A functional test reference when the file sections name daemon code | Must change, see below |

The META rule holds: `system.md` and the door of every declared subsystem are owed before any spec edit, and the one-row Subsystem exemption (`ctx.relocated`) is untouched. A legacy spec is gated exactly as today.

**Defect to avoid in `daemonProofProblem`.** With no file sections its `changed` text is empty, `daemon` is empty, and it returns "" for every new spec. That is a silent pass. It must read the declared directories and treat one outside `daemonProofExempt` as daemon code; today `sourceKind` drops a directory because it has no extension.

**Forecloses.** Expanding a directory to header pages inside the hook. `specRepoPaths` scans the whole spec text, so every directory mentioned anywhere would owe reads.

## 4. Template and checks

| Surface | Change |
|---------|--------|
| `plan/templates/TEMPLATE.md`, `TEMPLATE-FIX.md` | `## Files to Modify` and `## Files to Create` go; `## Subsystems changed` replaces them, keeping the `### Integration Checklist` and `### Documentation Update Checklist` subsections. Design documents text: derived from the declared subsystems; a decision row carries the token, a quote only where the argument needs the words. `Files:` bullets leave Implementation Steps. The Unit Tests `File` column goes. The checklist line "Files to Modify names feature code" becomes one about subsystems |
| `TEMPLATE-CLOSURE.md` | Deliverables come from the change set, not from "Files to Create" |
| `validateSpecText` (`lifecycle.go`) | Stops refusing a spec that lacks `## Files to Modify`. It requires `## Subsystems changed` or, for a legacy spec, `## Files to Modify` |
| `specmechanisms.Problem` (`internal/le/spec/mechanisms`, new file) | From `design` on, refuses: a spec carrying both the new section and a file section; a subsystem bullet whose last path component has a file extension; an empty section. Pure text, so the hook and the commit gate agree |
| `missingRows`, `actions.go` Why text, `anchors_report.go`, `census.go`, hook fixture `design-gate-message-names-both-sections` | Wording only |
| `feature/check.go` `releaseFixSpecs` / `criterionDefects` (S5) | Reads the new section too, and matches a component path in either prefix direction. Otherwise a fix spec that declares `internal/component` never counts as a defect against `internal/component/mcp` |
| `./le spec citation anchors` (`AuditAnchors`) | Inherits the directory expansion. For a new spec its "blocks until named" list becomes advisory, since the pages a change makes wrong are known at implementation |
| Skills and rules | `ze-spec` steps 9 and WRITE; `ze-design-judge`; `ze-audit`; `ze-review-spec` step 5 becomes "every changed file lies under a declared subsystem and serves an AC"; `ze-implement`; `ze-disposition`; the `planning` rule points; `spec-workflow.md` "The two sections a design owes" |

## 5. The judge

**Today.** `judgedSections` already owes one read per page and section, so the Design decisions section is read once however many rows cite it. `uncoveredRows` refuses a verdict until it is read. `documentsReads` prints the ranges (uncommitted work (a)).

**Change.**
- Nothing in the read coverage changes.
- `documentsAnswer` gains, per cited decision row, the page line the token resolves to, or "does not resolve". The judge then finds each cited row inside the one read.
- A stale token is a check problem, and `judgeSpec` already refuses `approve` while the check fails.
- The skill says: the spec holds no copy of the row; read it on the page at the listed line; judge the spec's verdict and explanation against it. A departure quotes its row under `### Documents departed from`, which is the "argument needs its words" case.

## 6. Order, owed tests, parallel work

**Precondition.** (a) and (b) are committed first, or agent A's commits carry those whole files with the acknowledgement the commit rule allows. (d) stays out: no agent here touches its four files.

| Agent | Tier | Files | Order |
|-------|------|-------|-------|
| A | strongest for the citation shape, then development | `doc/consistency/decisions.go` (`Citation`), `spec/citation/anchors.go`, `spec/design/{check,documents,specfile,approve,carry,judge,actions}.go` and their tests | First: the `anchors.go` heading constant and path reader, which B imports. Then section 2, then section 1 |
| B | development | `hookruntime/{lifecycle,specproof,specdoors,designevidence}.go` (the last two text only), `spec/mechanisms/` new file, `feature/check.go`, `ai/hooks/fixture_catalog.go` and `fixtures.go` | In parallel with A once the constant's name and signature are fixed in both briefs |
| C | development | Templates, skills, rule points, `spec-workflow.md`, the page format note in `docs/architecture/README.md` | In parallel; committed last |

The commit order is A, B, C. The hooks run from the HEAD build, so a spec written from the new template is refused ("Missing required section: ## Files to Modify") until B has landed.

**Owed tests, by behaviour.**

A:
- A token row covers its decision, and a legacy quote row still covers it.
- Inserting a row above, or reordering, leaves the check green.
- Editing the Decision or It forbids cell, or removing the row, gives the "changed or no longer exists" problem naming the same-date rows; editing only Source does not.
- A token in a section other than Design decisions is refused.
- An approved departure cited by token satisfies `DepartureApproved` for the pre-change row.
- `carry` accepts a re-citation after a page change and refuses a token change while the old one still resolves.
- A declared directory owes exactly the union its files owed.
- A declared directory that does not exist owes its covering door only.
- A legacy spec fixture derives the same rows as before.
- `documents` JSON carries token and line.

B:
- A spec with only `## Subsystems changed` passes validation; one with neither section is refused; one with both is refused at `design` and passes as `skeleton`.
- A bullet naming a `.go` path is refused.
- A new-form spec declaring a daemon directory with no functional test is refused; one declaring `internal/le/...` is not.
- A legacy fixture keeps every current verdict.
- S5 fires for a fix spec declaring a parent or a child of a component path.

## For Thomas: where the rules do not fit the code as worded

1. **"A spec does not name the files"** meets sections the tooling requires to name paths.
   - Current Behavior "Source files read" is required by `validateSpecText` and gated by `designSubjects`.
   - The Changed-Wire Census names carriers, and Existing Mechanisms has a "Where" column.
   - Wiring Test and the daemon-proof gate need a `.ci` path under `test/`, and the interop rule in CORE requires a planned scenario to be named.
   - The Documentation Update Checklist names pages.
   - Reading I took: the rule removes the list of files to change, and keeps evidence of what was read and the names of tests. If he means no path at all, the evidence gate and the proof gate both need a redesign.
   - **Answered (Thomas, 2026-11-29): A.** Only the list of files to change goes; read-evidence paths and planned test and scenario names stay. Recorded in `ai/META-DECISIONS.md` beside the rule. The evidence gate and the proof gate keep their logic.
2. **"By its page and the row."** Rows have no name. The token `row <date> <hex>` is derived and stable but unreadable to a person; a named id per row is the readable alternative and costs a `decision-change` on all 109 rows.
   - **Answered (Thomas, 2026-11-29): no token, no tooling comparison.** Section 1 is replaced: the check keeps the per-page row requirement and drops the per-decision quote search (the `coversDecision` loop in `missingRows`); the judge checks per-row coverage and citation accuracy while reading the section. Dropped: `Citation()`, the merged cover function, the judge citation branch, the token in `derivation.Text`, the `carry` re-citation rule, the line per cited row in `documentsAnswer` (section 5), and the token tests of agent A. A departure still quotes its row, so `Departure.names` is unchanged. Rule reworded in `ai/META-DECISIONS.md`.
3. **"The subsystems it changes."** Stated as a directory, not a door, for the table-size reason in section 2. The older rule in the same file, "or writes a spec that touches it, it reads that section of each page the file's `// Design:` header links", presupposes the spec knows its files and wants rewording to "the files under the subsystems it declares".
   - **Answered (Thomas, 2026-11-29): A, a directory.** Section 2 stands as designed. The two META rules that presuppose files are reworded.
4. **"Subsystem" already names the release component row** in META and the commit gate, hence `## Subsystems changed`.
   - **Settled (Thomas left the wording to the agent, 2026-11-29): `## Subsystems changed`.** The two META rules now say a subsystem is the narrowest directory holding the change, and that the pages `./le spec design documents` lists are the whole reading a spec owes.

## Owed commands

None for this report. After implementation the main thread owes:

- `./le test unit pkg path ./internal/le/spec/design/`
- `./le test unit pkg path ./internal/le/spec/citation/`
- `./le test unit pkg path ./internal/le/doc/consistency/`
- `./le test unit pkg path ./internal/le/spec/mechanisms/`
- `./le test unit pkg path ./internal/le/hookruntime/`
- `./le test unit pkg path ./internal/le/feature/`
- `./le ai hooks unit`
- `./le doc check all`

Each is expected green, with the legacy fixtures unchanged.

Files are in `the checkout`:
- `internal/le/spec/design/{documents,check,specfile,judge,approve,carry}.go`
- `internal/le/spec/citation/anchors.go`
- `internal/le/doc/consistency/decisions.go`
- `internal/le/hookruntime/{specdoors,designevidence,specproof,lifecycle,sectionread}.go`
- `internal/le/feature/check.go`
- `plan/templates/TEMPLATE.md`
