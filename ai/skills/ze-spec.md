---
name: ze-spec
description: Create or resume a spec through gated phases (research, design, approval), challenging the design at each gate. Runs in the main thread. Use before any non-trivial feature or fix.
---

# Spec Workflow

Interactive spec creation and resumption with hard gates between phases.
Every gate includes a mandatory challenge -- surface concerns, not just summaries.

See also: `/ze-design` (stress-test a design), `/ze-explore` (research a topic), `/ze-audit` (pre-impl check)

## Delegation

`ai/rules/planning.md` exempts this skill: it runs in the MAIN THREAD.
Its gates require `AskUserQuestion`, and a subagent can neither hold a dialogue
with the user nor use LSP.

Delegate the work around the gates, not the gates themselves: send the research
and the file reading out to agents (`/ze-explore`, `/ze-audit`), then carry every
decision point here yourself. Verify what those agents report against source
before putting it in front of the user (`ai/rules/evidence.md`).

## Instructions

### Step 0: Detect Mode

1. Run `./le spec current`
2. If set AND spec file exists in `plan/`: **RESUME mode** -- go to Step R
3. If empty or spec doesn't exist: **NEW mode** -- go to Step 1

---

### Step R: Resume Existing Spec

1. Read the spec file from `plan/`
2. Read per-session state (most recent `tmp/session/*/state/session-state-<spec-stem>-*.md`) for digests
3. Determine current phase by checking spec completeness:
   - No `→ Decision:` / `→ Constraint:` annotations → still in RESEARCH
   - Data Flow section empty → still in RESEARCH
   - No AC table entries → still in DESIGN
   - Spec complete, audit empty → ready for IMPLEMENT
4. Present status to user:
   - Current phase detected
   - Summary of what's been captured so far (annotations, data flow, AC)
   - What's missing
5. **GATE:** ASK user: "Resuming at [PHASE]. Is this right, or should we back up?"
6. Continue from the detected phase gate

---

### Step 1: SCOPE (Hard Gate)

**Goal:** Agree on what we're building.

1. ASK the user what feature/task they want to spec (if not provided as argument)
2. Run `./le spec status` and search the work-item folders declared in `plan/README.md` for related specs, including proposals.
3. Search `plan/journal/*.md` for problems already recorded in this area
4. Check `ai/INDEX.md` for relevant architecture docs
5. Present:
   - Related specs found (if any)
   - Whether an existing spec's scope can be amended to take this work. When
     one changes the same mechanism, amending it is the default: add the work
     to its `## Task` section and acceptance criteria and resume that spec
     (Step R). A new spec is written only when no existing spec fits
     (`ai/META-DECISIONS.md`; `docs/contributing/spec-workflow.md`, "Choosing
     the destination")
   - Suggested spec filename, only when no existing spec fits
6. **Mandatory challenge:** Before presenting the gate, raise at least one concern:
   - Does this overlap with something that already exists?
   - Is the scope too broad for one spec? Too narrow to be useful?
   - Is there a simpler framing of the same goal?
7. **GATE:** ASK user to confirm scope and direction. Present your concern alongside the recommendation. Do not proceed until confirmed.
8. Create spec file with `Status: skeleton`, unless step 5 found a spec to amend: then amend it and create nothing
9. Claim it for this session: `./le spec claim <spec-file>`

---

### Step 2: RESEARCH (Hard Gate)

**Goal:** Understand existing code and architecture before designing anything.

**The spec edit is gated:** the write hook refuses any Write or Edit of `plan/**/spec-*.md` until this context has read `ai/doors/system.md`, the `README.md` and primary design document of every subsystem the spec names, and every derived `## Design decisions` section, each in full (`writeSpecDoorsRead` and `writeDocsRead`, `ai/doors/README.md`). Read them before the first spec edit, the status change included.

**Status transition:** When starting research, edit the spec: set `Status` to `design`, `Updated` to today. Do this before reading any source files.

#### Feature Surface Gate (BLOCKING)

A feature is not "specced" until every surface it must touch is enumerated in the
spec. Features that skip this ship in 2-3 commits instead of 1 (lint failures,
unwired symbols, missing doctor checks, stale docs found after the fact). This gate
moves the enumeration into the spec so the work happens in one pass. It applies to
ALL features, not just BGP protocol work.

**1. Identify the feature type(s)** and read the matching pattern doc in full before
other research. A feature can be more than one type -- read every row that applies.

| Feature type | Read (BLOCKING) | Applies when |
|---|---|---|
| BGP family (SAFI / capability / attribute) | `ai/patterns/bgp-family.md` | see BGP Family Gate below |
| System or BGP plugin | `ai/patterns/plugin.md`, `ai/patterns/registration.md` | new `internal/plugins/<name>/` or `bgp/plugins/<name>/` with `register.go` |
| Component | `ai/patterns/registration.md`, `ai/rules/architecture.md` | new `internal/component/<name>/` |
| CLI command | `ai/patterns/cli-command.md` | new verb/subcommand or `ze:command` YANG node |
| Config option / YANG leaf / env var | `ai/patterns/config-option.md`, `ai/rules/config.md` | new YANG leaf, container, or `ze.*` env var |
| Runtime dependency | `ai/rules/repo-maintenance.md` | new file path, socket, listen port, kernel module, external binary, cert, procfs/sysctl, or netlink socket use |

`ai/INDEX.md` (the "Build / extend" table) is the authoritative feature-type to
pattern map; consult it if the type is unclear.

**2. Answer every row of both checklists in `plan/templates/TEMPLATE.md`** with `Yes` (naming
the file), `No`, or `N-A` (with a reason). Never leave the cell blank: an
unanswered row is indistinguishable from a forgotten one, which is why 286
Documentation rows and 138 Integration rows across the existing specs still carry
an unanswered marker. These are the cross-cutting surfaces forgotten regardless of
feature type:
- **Integration Checklist** -- YANG schema + validation, CLI grammar, completion,
  functional test, env var, **doctor check + diagnostic code**, Prometheus counters,
  and the BGP family surface (answered in `ai/patterns/bgp-family.md`, not inline).
  The doctor row names, for each problem class the feature can produce (a runtime
  dependency, a refusal, a `Warn`/`Error` log line, a transient report-bus event),
  the doctor check and the code that reports it, and the phase it runs at.
- **Documentation Update Checklist** (17 rows) -- `features/<id>.md` (its level read from `./le feature report`), command/API/plugin
  docs, source anchors. The rows name the pages each implementation PHASE updates as it
  codes, never a queue of writing for closure (`ai/rules/documentation.md`). `/ze-close`
  verifies those edits and finds the gaps.
- **Public Pages** (the table under that checklist) -- every page an operator reads that
  the change makes wrong or incomplete: the feature declaration, the user pages, the
  website-only pages, the comparisons and the wiki. While you design, run
  `./le doc pages list path <directory>` for each existing directory of
  `## Subsystems changed`, then the search `ai/rules/documentation.md` names for the pages
  that list cannot know. Choose from both the pages the change makes wrong, so each one has
  a phase before implementation starts. An older spec without the table gains it at its next edit.

`plan/templates/TEMPLATE.md` is design-time only. Narrow single-phase `plan/release/fixes/` bug fixes that add no new config, CLI, API, or wire surface may use `plan/templates/TEMPLATE-FIX.md` instead; it keeps every gated section (`## Existing Mechanisms`, `## Design documents`, `## Design presentation`, `## Wiring Test`, `## Acceptance Criteria`, `## Review Gate`) without the feature-only checklists. The closure sections live in
`plan/templates/TEMPLATE-CLOSURE.md` and are appended by `/ze-close` at step 1. Do not
copy them into a new spec.

**3. Discovery (BLOCKING):** answer the `ai/rules/repo-maintenance.md` Mechanical
Checklist in the spec -- where an agent looks first (`ai/INDEX.md` row), what rule
prevents regression, what registry/inventory prevents drift, what verification proves
it. A feature that cannot be found from `ai/INDEX.md` or a discovery surface is not done.

Real incidents this catches: composition-root regen (geodns), server-side RPC
forwarder for plugin CLI commands (firewall-irr), doctor check registration, and
stale interop fixtures after a config restructure (PATHS-LIMIT) were each a forgotten
surface that became a follow-up commit.

#### BGP Family Gate (BLOCKING)

If the spec involves a new SAFI, capability, or attribute:
1. Read `ai/patterns/bgp-family.md` in full before any other research
2. Copy the 12-section checklist into the spec's Integration Checklist
3. Every section must be answered (Yes with file, or N/A with reason)

Detection: if the task mentions any of these, the gate applies:
- New address family, NLRI type, SAFI
- New BGP capability or capability code
- New BGP attribute or attribute code
- ExaBGP bridge family support

Skipping this gate is how SR-Policy shipped in 3 commits instead of 1.

#### Checkpoint Rules

- **Never change `[ ]` to `[x]` in spec files** -- checkboxes are template markers
- Capture every insight as `→ Decision:` or `→ Constraint:` under the reading entry
- Track what you've read in per-spec session state with digests
- The annotations ARE the knowledge -- they survive compaction, file contents don't

#### Annotation Quality Standard

Annotations must be **actionable constraints** -- specific enough to change a design decision.

| Bad (too vague) | Good (actionable) |
|---|---|
| `→ Constraint: uses buffer-first encoding` | `→ Constraint: WriteTo(buf, off) int required -- no Pack() or returning []byte` |
| `→ Decision: pools are used` | `→ Decision: buildBufPool is 4096 bytes -- attribute encoding must fit in one pool buffer` |
| `→ Constraint: follows plugin pattern` | `→ Constraint: register via init() in register.go -- RunEngine(connA, connB) int signature` |

If an annotation wouldn't help someone make a design choice, it's too vague. Rewrite it.

#### Process

1. Read `ai/INDEX.md` -- identify relevant architecture docs
2. For each relevant doc:
   - Read it
   - Write `→ Decision:` or `→ Constraint:` annotation in spec under reading entry
   - Write one-line digest to per-spec session state file
3. Read ACTUAL source files -- document current behavior:
   - What each file does, key functions, patterns used
   - Behavior that must be preserved (unless user says otherwise)
   - Write `→ Constraint:` noting preservation requirements
4. Trace data flow per `ai/rules/architecture.md`
5. **Standards / RFC Gate (BLOCKING for protocol and external-contract work):**
   - Identify every governing standard for the touched subsystem(s) from
     `standards/rfc/requirements/`, `standards/rfc/short/`, `standards/<publisher>/short/`,
     and every `updates` or `obsoletes` edge in `standards/rfc/graph.tsv`.
   - Read the relevant sections of the authoritative standard text under
     `standards/rfc/full/`, `standards/rfc/drafts/`, or
     `standards/<publisher>/full/` directly (not only the short summary), and
     record the governing requirements as `→ Constraint:` annotations. Where the
     standard is silent or unclear, read FRR and BIRD source and record the
     observed interoperability fact in the subject design page's `## Facts`
     section.
   - Verify `standards/rfc/short/rfcNNNN.md` summaries exist for referenced RFCs,
     and note any `## Meta` `Support` row the spec will add or change, since
     `docs/features/rfc-status.md` is generated from those rows (per
     `ai/rules/repo-maintenance.md`). For a contract Ze obeys that is not an RFC
     (ONIE's NOS interface, the UEFI boot variables, a file system's on-disk
     format), write or extend its `standards/<publisher>/short/<stem>.md` (or
     `standards/rfc/short/<stem>.md` where the RFC tooling tracks it) summary
     through `/ze-rfc`. Write every observed fact (what a unit, a board or an
     upstream program does) as a row of the `## Facts` section of its subject's
     design page when you find it, before the gate (`docs/architecture/README.md`,
     "Page format").
6. **Fill `## Existing Mechanisms` (BLOCKING, before the DESIGN gate):** one table
   row per mechanism Ze already has that does part of this job, found in
   `ai/doors/system.md`, each affected `<subsystem>/README.md`, the architecture
   pages and `plan/learned/DESIGN-HISTORY.md`:
   the mechanism, where it lives (file plus symbol, or page plus section), what
   it does today, and whether this spec extends it, replaces it, or does not
   apply it, with the reason (`plan/templates/TEMPLATE.md`). The edit hook and
   `./le commit create` refuse a spec from `design` onward without a row.
7. Fill the spec's **Key Insights** summary (minimal context to resume after compaction)
8. Present research findings to user:
   - Current behavior (what the code does now)
   - The Existing Mechanisms table, and what this design extends or replaces
   - Architectural constraints discovered
   - Data flow through the system
   - Related specs/work that affects this
9. **Mandatory challenge:** Before presenting the gate, raise at least one concern:
   - What is still unclear or ambiguous in the existing code?
   - What assumption are we making that could be wrong?
   - What existing behavior might this feature accidentally break?
10. **Record assumptions (BLOCKING):** Every assumption surfaced — in the challenge above
   or anywhere during research — goes into the spec's **Risks & Assumptions** Assumptions
   table (A-N rows) with Basis, "If wrong" impact, and a validation method. Gate
   conversation does not survive the session; the table does.
11. **GATE:** ASK user: "Is my understanding correct? Here's what concerns me: [concern]."
   Present the Existing Mechanisms table at this gate.
   Do not proceed to DESIGN until user confirms research is complete.

---

### Step 3: DESIGN (Hard Gate)

**Goal:** Agree on changes, acceptance criteria, and test plan before writing.

#### Alternatives (MANDATORY -- present at least 2 approaches)

1. Identify at least 2 distinct approaches to the problem
2. For each approach, present:
   - How it works (1-2 sentences)
   - Trade-offs (what it gains, what it costs)
3. Recommend one and explain why it wins

An alternative that ignores a mechanism in the spec's Existing Mechanisms table,
building beside it instead of extending or replacing it, is not a valid
alternative: it does not count toward the two, and it is never the
recommendation.

#### Design

4. Present proposed changes for the recommended approach:
   - Current behavior → proposed behavior (what changes)
   - What stays the same (preservation list)
5. Discuss data flow impact:
   - Entry point, transformation path, boundaries crossed
   - Integration points with existing code
6. Draft acceptance criteria (AC-1, AC-2, ...) -- each states a positive observable outcome and identifies the permitted survivors with the reason they remain permitted. An absence-only assertion that also passes when every input is dropped does not cover a Task that promises useful output. If no survivor is permitted, state why.
7. Draft wiring test table -- how is feature reachable from entry point?
8. Draft TDD test plan -- unit tests, boundary tests, functional tests
9. Name the subsystems the change lands in, never the files
   - One `## Subsystems changed` bullet per directory: the narrowest package or
     subtree that holds the change, with what changes there. Files move between
     the spec and its implementation, so the implementation finds them
   - Run `./le spec design documents spec <path>`: it derives the pages and doors
     those directories owe, and that list is the whole reading the spec owes.
     Read the `## Design decisions` section of each listed page once, and no
     other page. A design that does what a decision row forbids departs from
     it. A departure is never designed around in silence: it becomes a
     `departs` row and is presented to Thomas with before and after examples
     (Step 4)
   - A decision Thomas states at any gate is written, in that turn, as a row of the
     `## Design decisions` section of the page that documents its subject
     (`docs/architecture/README.md`, "Page format")
   - Cite each fact and each contract requirement the design rests on as a
     `## Design documents` row: a Facts row quotes its Fact cell, a contract row
     quotes its checklist line from the id on. An `unverified` fact is listed
     under `### Choices for Thomas` with what settles it.
   - **No RFC-settled choices for Thomas:** before populating
     `### Choices for Thomas`, check every candidate choice against the
     governing standard texts (including `updates`/`obsoletes` edges in
     `standards/rfc/graph.tsv`) and FRR/BIRD source where the standard is
     silent. Any choice settled there goes into the design with its citation
     (and a `## Design documents` row), never into `### Choices for Thomas`
     (`ai/rules/rfc-compliance.md`, `ai/META-DECISIONS.md`).

#### Design admission judgment

Before accepting the design, the harness model MUST compare its ACs and
changed-wire census with the Task, preservation list, Data Flow and current
producer/consumer source evidence:

- **Positive behavior:** require the useful outcome the user can still reach,
  not only the absence of the defect or the implementation mechanism.
- **Permitted survivors:** each affected AC explicitly identifies what remains
  permitted and why under the requested change. A positive example alone does
  not supply this rationale. If none remain permitted, require the reason.
- **Changed-wire census:** derive every writer and reader site from source
  searches for the format, old and new fields, encoding/writing and
  decoding/reading entry points, then follow the actual carriers. Search Go and
  non-Go sources, including shell, Python and embedded scripts. Record the
  search scope and a known producer/consumer control. The declared subsystems,
  files opened first and source-read markers do not define this population.
- **Independent coverage:** compare the derived sites with the census one by
  one. A missing known Go writer, shell reader or Python reader independently
  requires REWORK, even when other languages or roles are covered. Unchanged
  speakers still need a preservation or migration disposition. If no changed
  wire applies, judge the source-supported reason instead.

Return REWORK naming the missing outcome, survivor rationale or source site.
Accept only after the corrected record accounts for each finding. Unsupported
or unavailable producer/consumer evidence requires UNJUDGEABLE and refusal,
never invented completeness. This is a harness-model judgment, not native CLI
automation: the source-read hook proves freshness, not understanding or census
completeness, and `le spec review` records/checks artifacts rather than running
this judgment. An unavailable model or unusable model answer is UNJUDGEABLE,
never acceptance. No wording heuristic, fixed corpus count or source-text test
substitutes for this comparison.

#### Failure Mode Analysis (MANDATORY)

10. Enumerate what could go wrong:
    - What inputs or states break this?
    - What existing behavior could this accidentally change?
    - What happens if a dependency (pool, channel, config) is missing or full?
    - What happens under concurrent access?

    **Record each failure mode (BLOCKING):** every item enumerated above becomes an
    R-N row in the spec's **Risks & Assumptions** Risks table (with early signal and
    mitigation), or an A-N Assumptions row if it hinges on an unverified belief.
    Failure modes presented only at the gate are lost when the session ends.

#### Triple Challenge (MANDATORY)

Answer all three before presenting the gate. If any answer is "no", redesign.

| Challenge | Question |
|---|---|
| **Simplicity** | Is this the minimum change that achieves the goal? If not, what's simpler and why was it rejected? |
| **Uniformity** | Does this follow the same pattern as similar features in the codebase? If it introduces a new pattern, why? |
| **Performance** | Does this respect ze's performance constraints (zero-copy, pool buffers, no per-event allocations)? Where are the allocations? |

#### Gate

11. **Mandatory challenge:** Present your strongest concern about the design -- the thing most likely to cause rework.
12. **GATE:** ASK user to review:
    - Recommended approach vs alternatives
    - Failure modes identified
    - Triple challenge answers
    - AC criteria and test plan

    Do not proceed until user approves design direction.

---

### Step 4: WRITE (Hard Gate)

**Goal:** Produce the spec file using `plan/templates/TEMPLATE.md`.

1. Choose the work-item folder FIRST using `plan/README.md`. Separate release fixes, validation, delivery and the new capabilities the owner put in the first release (`release/features/`) from post-release features and engineering; unapproved work belongs in proposals. Record `Priority`, `Release reason`, `Depends` and `Subsystem` (one component `id` of `website/data/release-components.json`: a release component for a spec under `plan/release/`, any component, `vpp` included, for one under `plan/post-release/`; `./le commit create` refuses a spec in either tree without it, and the homepage countdown counts only the release specs), and `Design tier` and `Implementation tier` only when Thomas chose a tier for the phase (an absent row means the development tier: `ai/META-DECISIONS.md`, "Delegate to subagents"). Split mixed fix-and-feature obligations into separate specs rather than making the whole RFC a release prerequisite.
2. Write (or update) the spec at `plan/<bucket>/spec-<name>.md` using template format
3. Fill all sections from research and design phases:
   - Required Reading with `→ Decision:` / `→ Constraint:` annotations
   - Current Behavior (from research)
   - Data Flow (from research)
   - Risks & Assumptions (assumptions from research, risks from Failure Mode Analysis)
   - Wiring Test table (from design)
   - AC table (from design)
   - TDD Test Plan (from design)
   - `## Subsystems changed` (from design): one bullet per directory, never a file
   - Integration Checklist + Documentation Update Checklist (from the Feature Surface Gate -- every applicable row named with a file; N/A rows justified)
   - `## Design documents` (after Existing Mechanisms): run `./le spec design documents spec <path>` and give every decision row it prints a verdict, `agrees` or `departs`, and a row to each section the design relies on or departs from; a page with nothing to say about the change gets no row, so a `silent` row is never needed. An `agrees` row cites its decision row by its page and a few words of the row, never a copy of it; a `departs` row on a decision row quotes the row's Decision cell whole in its Binding statement, because Thomas's approval of the departure is matched to that row by it and the check refuses a departure cited by a few words, and the departure is presented under `### Documents departed from`. A `silent` row says why; a page the spec changes and a decision row are never `silent`. Add a row for each fact and each contract requirement the design rests on (`plan/templates/TEMPLATE.md`, "Design documents"), and list each `unverified` fact under `### Choices for Thomas`
   - `## Design presentation` (before Implementation Steps): `### What changes`, `### Before and after` (what a user sees, as examples), `### Alternatives set aside`, `### Documents departed from` (each `departs` page with its before and after, or `none`), `### Choices for Thomas`
   - Implementation Steps
   - Review Gate section: keep the template's empty Run tables. `/ze-close`'s Review Gate step fills them by running `/ze-review` (the BLOCKING Review Gate) before closure. Never delete this section from the produced spec.
4. Run Pre-Spec Verification:
   - All checkboxes `[ ]` (never `[x]`)
   - No code snippets
   - Tables not prose for structured data
   - AC-N rows with testable assertions
   - Every assumption row has Basis + validation method; every risk row has early signal + mitigation
   - All reading entries have `→ Decision:` or `→ Constraint:`
   - Wiring test rows all have concrete test names
   - Each TDD Test Plan row validates one behaviour, through the cheapest route that decides it (`ai/rules/testing.md`, "one question per test")
   - Integration Checklist and Documentation Update Checklist present, every row answered Yes (file) or N/A (reason) -- never left as empty template placeholders. The doctor-check row is answered if the feature adds any runtime dependency.
   - Review Gate section present (from the template), Run tables left empty -- it is filled at implementation time by `/ze-review`, not now

#### Spec Independence Test (MANDATORY)

5. Before presenting the gate, answer honestly:
   - **Could a different Claude session implement this spec without additional context?**
   - For each AC: can a test be written from the AC text alone, without guessing?
   - For each implementation step: are the inputs, outputs, and constraints stated?
   - Is there anything "we discussed" that isn't captured in the spec?
   - Are all concerns raised at the SCOPE/RESEARCH/DESIGN gates captured as A-N or R-N rows?
   If any answer is "no", fix the spec before presenting it.

#### Check and judge (BLOCKING)

6. Run `./le spec design check spec <path>`. Repair every line it prints until
   the only one left is that no judge has judged the design. It exits 0 with
   `ready to present` once the judge has approved.
7. **The judge:** spawn ONE agent that did not write any part of the spec, on
   the `ze-design-judge` skill (`ai/skills/ze-design-judge.md`), with the spec
   path. It reads the section behind every `agrees` or `departs` row and the
   Design decisions section of each derived page that carries a decision row,
   and records its verdict itself
   with `./le spec design judge`. A REFUSE stands: fix the design it names and
   judge again. Any later edit of the Task, the Acceptance Criteria, the Design
   documents or the Design presentation (outside `### Choices for Thomas`)
   owes a new judgment, because the record is bound to their digest.

#### Gate

8. **Mandatory challenge:** Name the weakest part of this spec -- the section most likely to cause confusion or rework during implementation.
9. **Present the design to Thomas yourself, whole:** the `## Design presentation`
   as written (what changes, concrete configuration or API examples, a
   high-level integration diagram, the before and after examples, the
   alternatives set aside, every document departed from with its before and
   after), every owner ruling and decision row it was checked against, and any
   choices left to him. A subagent never presents a design.
10. **GATE (only when open choices remain):** If `### Choices for Thomas` has
    unanswered choices (or a design departs from documented design/rulings that
    no RFC, owner ruling, or design fit already settles), ask Thomas those open
    questions and name the weakest part of the spec ("The weakest part is [X]").
    Record his answers in `### Choices for Thomas`; that subsection is outside
    the digest, so recording them owes no new judgment. When Thomas is marked
    away from keyboard (or when no open choice remains), carry on without
    blocking and give him the high-level presentation when he returns.
11. **No manual terminal-approval command is required.** Once open questions
    are answered, `./le spec design check` passes, and the independent
    `ze-design-judge` recorded `approve` for the current design digest, the
    spec is admitted directly (`specdesign.Admit` / `ApprovedOrJudged`). Do NOT
    ask Thomas to run `./le spec design approve`. (Historical owner approvals
    and `./le spec design carry` remain supported only for specs carrying an
    older manual approval record.)
12. **Status transition:** once `./le spec design check` passes and
    `ze-design-judge` recorded `approve` for this digest (and any open choices
    are resolved), edit the spec directly: set `Status` to `ready`, `Updated`
    to today. The write hook `writeSpecReady` accepts the judge-approved design
    from the main session (never from a subagent).
13. Save the spec at its bucket path. Do not stage it: `git add` is banned as a direct call (`ai/rules/git-safety.md`), and `./le commit create` names the file instead; the commit that carries the spec writes its `Design-approved:` trailer from the judge verdict.

---

## Rules

- **Never tick `[ ]` to `[x]` in spec files** -- track progress in per-spec session state
- **`→ Decision:` / `→ Constraint:` annotations are the knowledge** -- they survive compaction
- Each GATE must use `AskUserQuestion` -- never auto-proceed past a gate
- Style: tables and prose, never code snippets in specs (`ai/rules/spec-no-code.md`)
- All research findings go into spec exhaustively (`ai/rules/planning.md`)
- Append-only editing for existing specs (`ai/rules/planning.md`)
- One spec at a time -- this session's marker (`./le spec current`) tracks which

## Done when

Done when `./le spec design check` reports `ready to present`, any open choices are resolved (or deferred for return-from-away presentation), the independent `ze-design-judge` recorded `approve` for the current design digest, and the spec is saved at its bucket path with `Status` `ready` and `Updated` set to today. No manual `./le spec design approve` terminal command is required.
