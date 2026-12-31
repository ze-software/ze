---
name: ze-close
description: Close an implemented spec with deliverables, security and docs checks, the Review Gate, then the two commits that land the work and delete the spec. Run after /ze-implement, one spec at a time.
---

# Close Spec

Take an implemented spec through deliverables, security, documentation, the
Review Gate, and the two closure commits.

See also: `/ze-implement` (produces the diff this closes), `/ze-review` (the BLOCKING Review Gate this runs), `/ze-review-spec` (verification against the spec), `/ze-commit` (commit mechanics)

## Delegation

`ai/rules/planning.md`: the main thread supervises, it does not run this
phase itself.

- **If you are the main thread:** spawn ONE agent to run this skill, on
  `subagent_type: ze-work` (closure edits the spec, writes news fragments, and
  fixes stale docs, so never spawn `ze-read`), hand it the spec path, then stop.
  Do not run the steps below inline. You do not need to ask permission first
  (`ai/META-DECISIONS.md`, "Delegate to subagents").
- **AT MOST THREE CLOSURES AT ONCE** (why: `ai/rationale/ze-close.md`, "At most
  three closures"). Up to three may run together, each
  on a different spec in its own agent with its own claim (`ai/META-DECISIONS.md`);
  a fourth waits for one to land.
- **This skill MUST NOT spawn a subagent, and the agent running it MUST NOT
  either (owner directive, 2026-08-15).** Every step below, the Review Gate at
  step 5 included, runs INLINE in the one agent that owns the closure. Neither
  `ze-read` nor `ze-work` carries the Agent tool
  (`ai/rules/context-economy.md`), so the constraint is enforced by the agent
  type as well as stated here: pick one of those two and the tool is simply
  absent. Why: `ai/rationale/ze-close.md`, "No subagent in a closure".
- **If you are that agent:** run the steps below yourself. Resolve symbols with
  the LSP tool if your registry carries it and with `gopls` from Bash if it does
  not (`ai/rules/context-economy.md`). You cannot ask the user, so when you hit a
  STOP-and-ask condition, hand the spec back ("How a closure ends") and put the
  question in your report for the main thread to carry.
- **The closing agent runs no heavy command, and the main thread makes the two
  closure commits.** A subagent runs no test, build, lint, formatter, compile
  check, `./le job run`, `./le rfc check`, `./le rfc record` or generator, and
  the Bash hook refuses them. The light actions stay the agent's:
  `./le spec review record`, `./le spec review check`, `./le rfc update`,
  `./le rfc tree`, `./le doc check all`, `./le repo check`,
  `./le test weakened check` and the spec bookkeeping. The agent ends its
  report with an `Owed commands` list: each exact command line, what it
  proves, the result it expects, and last the two `./le commit create` lines
  of step 6d. The main thread reads `./le job report`, runs the owed commands
  one CPU-intensive job at a time, and on green runs the two commit lines and
  the script. On a red it resumes the closing agent with the failure lines
  (`SendMessage`), or briefs a fresh fix agent when the closing agent waited
  more than five minutes and lost its prompt cache. The blocked hand-back
  commit of "How a closure ends" stays the closing agent's, because it owes
  no execution.
- **Either way:** every claim in the report names the function that PRODUCES the
  behavior, as the file plus the symbol (`ai/rules/evidence.md`). The main
  thread verifies each one against source before acting; relaying a report
  unverified is fabrication with an extra hop. Report the conclusion and the
  evidence that would overturn it, never the search. Under 40 lines
  (`ai/rules/writing.md`).

## Why this is not part of /ze-implement

Two reasons, both load-bearing.

**Context:** `ai/rationale/ze-implement.md`, "Closure in its own skill".

**Independence.** This skill judges work, so it must run in a context that did
not produce it. No specific model is required (`ai/rules/planning.md`).

## Precondition

The implementation is complete and the targeted tests for what it changed are
green (`/ze-implement` steps 1-10). Those scoped runs are the evidence: no
agent runs any `./le verify` command, and GitHub CI verifies the pushed commit
(step 6f). If feature code is
still missing, go back: this skill does not implement.

Two entry statuses are valid, `in-progress` and `verification`, and they differ
in one thing: where the diff is.

| Entry status | Where the diff is | What changes below |
|--------------|-------------------|--------------------|
| `in-progress` | the working tree, uncommitted | nothing |
| `verification` | already committed by the implementation session (`ai/rules/planning.md`, "Two-Session Handoff") | the reviewers read `git diff <handoff-sha>~1..<handoff-sha>` instead of the working tree, and `./le spec review record` records over those same files |

At `verification` the code is committed, so closure adds commit A (the edited
spec and any fixes, documentation, or warranted lesson records) and commit B
(spec removal). The handoff commit is neither of them. Get the handoff SHA from
`git log -1 --format=%H -- <spec-path>`, using its actual work-folder path.

## How a closure ends (BLOCKING)

A closure ends closed (commits A and B landed) or handed back, never anywhere
between (`ai/rules/planning.md`, "Spec Lifecycle"). When
you cannot finish, whatever the cause (a long run you may not start, a full
disk, a foreign hunk, a stale RFC proof record, a STOP-and-ask question), hand
the spec back before you stop:

1. Set `| Status | blocked |` and `| Updated |` to today.
2. Add a `## Blocker` section to the spec: what blocks, the file and symbol that
   produce it, and what clears it.
3. Commit with `./le commit create`: the spec, and, at entry status
   `in-progress`, the uncommitted code, tests and docs with it, as the
   `Handoff: verify` commit carries them (`/ze-implement` step 11). Carry no
   `plan/learned/` file and no `remove` keyword. Run the script path it prints.
4. Run `./le spec release`, and report the blocker and the commit SHA.

The main thread sets the spec back to `in-progress` when the blocker clears.

## Spec Sections Used by Each Step

| Step | Spec Section(s) Consumed |
|------|--------------------------|
| 1. Deliverables review | **Deliverables Checklist**, then APPEND `plan/templates/TEMPLATE-CLOSURE.md` and fill **Goal Validation** + **Implementation Summary** |
| 2. Security review | **Security Review Checklist** (feature-specific concerns) |
| 4. Documentation review | **Documentation Update Checklist** (verify the per-category doc updates the implementation already made) |
| 5. Review Gate | **Review Gate**: record via `./le spec review record`, loop to 0 BLOCKER/0 ISSUE |
| 6. Close + commit | **Implementation Audit**, **Pre-Commit Verification**, **Work Not Done** |

## Steps

1. **Deliverables review:** Use the spec's **Deliverables Checklist** table. For each row:
   - **Append the closure sections FIRST (BLOCKING):** copy everything below the
     horizontal rule in `plan/templates/TEMPLATE-CLOSURE.md` to the end of the spec. Those
     sections (Implementation Summary, Mistake Log, Implementation Audit, Goal
     Validation, Work Not Done, Review Gate, Pre-Commit Verification) are
     what the steps below fill. They are deliberately absent until now.
   - Run the verification method specified in the table. A method that runs a test, a build or another heavy command is listed as an owed command, and the main thread runs it
   - Paste evidence (grep output, test output, ls output)
   - If anything is missing or incomplete, return to `/ze-implement` and implement it
   - Also re-read Acceptance Criteria -- verify each AC-N against the producing function
   - **Goal Validation (BLOCKING):** Fill the spec's **Goal Validation** table. For each goal stated in the Task section, provide concrete evidence (test name, interop scenario, benchmark result) that the goal is achieved. Per `ai/rules/interop-and-goal-validation.md`: "tests pass" alone is not sufficient; map goals to evidence.
   - **Assumptions Resolved (BLOCKING):** Every A-N row in **Risks & Assumptions** must be `confirmed` or `broken` with evidence -- none left `unvalidated`. Fill the spec's Pre-Commit Verification "Assumptions Resolved" table. Broken assumptions need Mistake Log + Deviations entries. Copy surviving R-N risks into the Executive Summary "Risks & observations".
   - **Interop (BLOCKING for protocol features):** If the spec adds/changes protocol behavior, verify an interop test scenario exists and passes. If none exists, create one before proceeding.
2. **Security review:** Use the spec's **Security Review Checklist** table as the starting point. For each row:
   - Check the specific concern described
   - Also apply generic security checks:
     - Injection flaws (command injection, SQL injection, format string)
     - Buffer overflows, out-of-bounds access, integer overflow/underflow
     - Untrusted input handling (missing validation, missing bounds checks, missing sanitization)
     - Path traversal and symlink attacks
     - Race conditions and TOCTOU vulnerabilities
     - Cryptographic misuse (weak algorithms, hardcoded secrets, predictable randomness)
     - Denial of service vectors (unbounded allocations, infinite loops, resource exhaustion)
     - Privilege escalation and missing authorization checks
     - Information leakage (error messages exposing internals, sensitive data in logs)
     - Any OWASP Top 10 relevant to the code's context
   - Fix every issue found. If a fix requires design changes, present to user before proceeding.
3. **List as owed the reruns of what the step 2 fixes touched:** the scoped
   package test for each package a fix changed
   (`./le test unit pkg path <dir>/`), its changed-code lint
   (`./le go lint run scope "<pkg>"`), and the functional test of the
   behavior it changed. The main thread runs them. Skip this step when step 2
   changed nothing. Nobody runs any `./le verify` command: GitHub CI verifies
   the pushed commit, and these scoped runs, in the main checkout, are the
   evidence.
4. **Documentation review (BLOCKING):** This step VERIFIES the pages `/ze-implement` already updated, and finds the gaps it left. It is not where documentation starts (`ai/rules/documentation.md`). A page this step finds stale is a defect of the phase that changed the behavior. Repair it here. Record a Mistake Log row, so the next spec does not repeat it. Use the spec's **Documentation Update Checklist** table. For each row:
   - Answer Yes or No. Every Yes MUST name the file and the update, and MUST point at the commit or diff hunk that already made it.
   - Every No MUST be backed by source-aware evidence. At minimum, grep `docs/` for source anchors pointing at changed files and check the category does not apply.
   - Do NOT say "update the docs." Name the specific file, the specific section, and what to add.
   - Categories: feature list (the `features/<id>.md` declaration, its level read from `./le feature report`, never a hand edit of `docs/features.md`), user guide, config syntax, CLI reference, API/RPC docs, plugin SDK, wire format, RFC compliance, comparison table, test infrastructure, architecture design.
   - If the spec has no Documentation Update Checklist, or no `### Public Pages` table, copy it from `plan/templates/TEMPLATE.md` and fill it for the spec.
   - **Public pages (BLOCKING):** run `./le doc pages list spec <stem>` for the landed commits, and `path <directory>` for work not yet committed, then the search `ai/rules/documentation.md` names, from the diff and not from the spec's table. Compare. A page the change makes wrong and the table lacks is owed here, and gets the Mistake Log row. Read against the code each page of the table, and each page the list puts under Owed for this spec's feature or by a source link: step 6 answers for every one of those. A `none` holds only when its search, run again, finds nothing the change made wrong. The wiki row is not edited: carry its pages into the closure report.
   - If config syntax changed, verify examples against the actual YANG/parser before writing docs.
   - If CLI/API/RPC changed, verify docs against the actual handler or RPC type, not the spec.
   - If plugins, commands, event types, send types, or capabilities changed, refresh runtime inventory docs from the registry or binary output, not memory.
   - If any existing doc has a `<!-- source: changed/file.go -- ... -->` anchor, re-read that doc claim and update it if stale.
   - **Departed pages (BLOCKING):** every `departs` row of the spec's `## Design documents` owes an edit of its page in the spec's change set, or in a commit under its umbrella when the spec is a child, so the section it names, and the decision row when it names one, states the new design. For a row that departs from a published standard or a draft (`standards/<publisher>/full/<name>.txt`, `standards/rfc/drafts/<name>.txt`), the page to edit is `standards/<publisher>/short/<name>.md`. `./le commit create` refuses the closure otherwise (`departureRefusal`, `internal/le/commit/designapproval.go`), and refuses a `departs` row Thomas's approval does not list. A missing correction is a defect of the phase that implemented the departure: write it here, under that spec's `Spec-work:`.
   - Every factual doc update MUST include or update a `<!-- source: path -- symbol -->` anchor immediately after the claim.
   - **Doctor checks (BLOCKING):** If the implementation adds any runtime dependency (file path, external socket, kernel module, listen port, external binary, TLS cert), verify a corresponding `ze doctor` check exists per `ai/rules/repo-maintenance.md`. Add missing checks and register their diagnostic codes in the owning package via `diagnostic.Register` (`register_doctor_codes.go` or `register.go`).
   - **RFC status (BLOCKING):** If the change implements, changes, or newly proves any RFC-level protocol behavior, bring that RFC's requirement rows in `standards/rfc/short/<stem>.md` up to date, then run `./le rfc update`. The public row is derived: its Proof, Evidence and Unmet cells come from the requirement rows and the verified discrimination records. `./le rfc tree` prints the coverage figures before you regenerate, and the rendered page names the unmet ids. **Do NOT edit `docs/features/rfc-status.md`.** It is generated, so a hand edit to it is destroyed at the next run with nothing saying so. A newly proven requirement gets its test tag and a discrimination record (`./le rfc record`, an owed command the main thread runs). An obligation the change leaves unmet is disclosed only as an annotated requirement row (`{gap}`, `{partial}`, `{linux-limit}`); no summary authors a status or a remainder. Whether a capability is available is the Scope of its `features/<id>.md` declaration: update it, and reconcile `docs/comparison.md`, when the change moves that scope. Per `ai/rules/repo-maintenance.md`.
   - Repair whatever this check found stale, run `./le doc check all` yourself (it is a light action, as `./le rfc update` is), and record the result in the spec's Documentation Updates or Pre-Commit Verification section. Include docs in Commit A.
5. **/ze-review gate (BLOCKING -- the final review before closure):** `/ze-implement`'s inline reviews check the diff against the spec's own checklists. This gate runs the generic adversarial `/ze-review` over the COMPLETE diff -- including every fix those reviews produced -- and loops until it is clean. It satisfies the Review Gate defined in `ai/rules/planning.md`; the inline reviews do not substitute for it (they check the spec's own checklists; `/ze-review` checks what nobody planned for).
   - Run `/ze-review`'s steps YOURSELF over the uncommitted changes. Its own Delegation section tells a main thread to spawn a reviewer; you are not a main thread, so that paragraph does not apply to you and you MUST NOT spawn one (see Delegation above). Read the skill, then work its steps in this context. It runs its own automated pre-checks (`./le repo check`, `./le test weakened check`) as its step 0.
   - **The design-documents lens is part of that gate.** `/ze-review` step 4 carries it: for each `## Design documents` row, read the page at what the row cites and the diff. A diff that breaks what a decision row forbids, under an `agrees` verdict, is a BLOCKER; a `departs` row whose page and decision row the diff does not correct is a BLOCKER (for a published standard, the page is Ze's summary of it); a design page the derivation now yields for files the implementation added is an ISSUE that sends the spec back to Thomas.
   - **The style pass is part of that gate, and it is the part a reviewer under time pressure drops.** `/ze-review` step 18 checks every changed Go file against `docs/contributing/ze-go-style.md`. It asks seven questions there. The first one is a BLOCKER whenever its trace reaches a socket: can a peer reach this `panic()`? A run that reports no style finding on a diff carrying new Go states that it ran the pass.
   - **Spec completeness:** run `/ze-review-spec`'s verification checklist alongside `/ze-review` so every AC, file, and test the spec declared is checked against the producing code.
   - **Independence holds across review and fix passes.** `ai/rules/planning.md` requires that the context reviewing code did not author it. On Run 1, this closing agent reviews work `/ze-implement` authored. If Run 1 finds code BLOCKERs or ISSUEs and this agent fixes them, those fixes are implementation (`ai/rules/planning.md`, "Work Phases and the Review Loop"): hand the fixed diff back to the main thread so a fresh `ze-read` reviewer verifies the fixes on `Run 2+` rather than self-reviewing your own edits. Record the fresh reviewer's CLEAN verdict in the Review Gate section.
   - **Record the machine artifact, not just prose:** `./le spec review record spec <spec> verdict CLEAN rounds <N> file <path> ...`, then `./le spec review check spec <spec> file <path> ...`. `./le commit create` runs that same check on the closure commit and refuses without a fresh, hash-pinned, CLEAN artifact, so a hand-written table alone does not satisfy the gate. A file the commit carries through `hunks <path> <patch-file>` is recorded with the same pair, `hunks <path> <patch-file>` in place of `file <path>`, so the pin covers the content the commit lands (`docs/contributing/committing.md`, "Committing some hunks of a shared file"). Put the artifact path, the check result and the round count in the Review Gate table.
   - `rounds` is required and more than five is refused without `rounds-reason <reason>`. The reason must name the PRODUCT defect a later round found. A false statement in the spec's own closure prose is not one: those are NOTEs, they are fixed in ONE edit, and they never earn another round (`ai/rules/planning.md`, "Work Phases and the Review Loop"). A round whose findings are all record defects is the last round.
   - **More than five passes is THOMAS'S decision.** A sixth round is also refused without `owner-authorised <reason>` (owner ruling 2026-08-17). Both tolls are owed past the cap, and neither substitutes for the other. You MUST NOT set that keyword on your own initiative. At the cap you stop, report what the loop keeps finding, and ask him whether it runs another pass.
   - Use `ai/skills/ze-review.md`, "Follow findings across rounds", for both
     reviews. Carry the IDs and evidence into each `### Run 2+` block. Keep
     open findings there until independently resolved. Use the same `#` in
     `### Findings fixed` for each resolved BLOCKER or ISSUE. Include the
     last report in any handoff, even if the round stopped early.
   - Fix every BLOCKER and ISSUE (anything above NOTE) per `ai/rules/completion.md`. Write the root cause traced to the producing function. Take the `[source]` fix and record it under `### Fixes applied`. NOTE-only findings do not block -- record them and proceed.
   - List as owed the reruns of only what the fixes touched: the scoped package
     test of each package a fix changed, its changed-code lint, and the
     functional test of each behavior it changed. The main thread runs them,
     and a red comes back to you as a finding of the next round.
   - After fixing every BLOCKER and ISSUE and getting the main thread's scoped
     reruns, hand the fixed diff back to the main thread so a fresh `ze-read`
     reviewer runs `Run 2+` (following `/ze-review`, `/ze-review-spec` as
     needed, and `ai/skills/ze-review.md`, "Follow findings across rounds") and
     independently resolves open finding IDs. Record that fresh reviewer's
     `### Run 2+` block in the Review Gate section, and loop until an
     independent run reports 0 BLOCKER and 0 ISSUE with every prior BLOCKER and
     ISSUE resolved, within the five rounds that the `rounds` bullet and the
     "More than five passes" bullet of this step bound. If the same finding
     survives 3 fix attempts (3-Fix Rule, `ai/rules/completion.md`), STOP and
     ask the user.
   - Paste the final clean run and its resolutions into the Review Gate section.
6. **Close spec and commit (BLOCKING -- do ALL of this BEFORE the commit lines are handed back and run):**
   Precondition: the spec's **Review Gate** section (step 5) shows a final `/ze-review` run with
   0 BLOCKER and 0 ISSUE. Do not write the commit lines until it does.

   **RFC proof records are fresh.** List `./le rfc check` as an owed command:
   it is heavy, so the main thread runs it before the commit lines and reads its
   discrimination and audit lines for every RFC stem this spec touched. Every
   tagged unit the diff adds or changes carries a verified record, and no audit
   verdict is stale. You check them and do not write them
   (`ai/rules/planning.md`, "Work Phases and the Review Loop"). A record a
   closure fix staled is re-recorded by that fix, under `/ze-implement` step 5,
   because a fix is implementation. A record stale or missing for any other
   reason is an implementation-phase defect: the main thread makes no closure
   commit and resumes the closing agent with the check's lines, which adds a
   Mistake Log row and hands the spec back ("How a closure ends") naming the
   units, so `/ze-implement` writes them.

   Two more closure sections gate the script, both checked by `./le commit create`:
   - **Pre-Commit Verification:** EVERY sub-table needs at least one evidence row.
     Native commit validation names each empty table independently, so a row in
     `Files Exist` is not evidence for `AC Verified`.
   - **Work Not Done:** one row for every in-scope item this spec did not do,
     and each row names by path the spec that OWNS that item now. Search
     first for an existing spec whose scope can be amended to take the item,
     and amend it (`docs/contributing/spec-workflow.md`, "Choosing the
     destination"). Only when none fits, write a new spec in the bucket the
     item belongs to (`plan/README.md`). Either way the amended or new spec
     rides in this same commit: add `file <that path>` to commit A.
     A destination cell holding prose is a deletion with a polite name: a row
     nobody can count is a row nobody schedules, which is why the row mechanism
     was deleted (`ai/rationale/unfinished-scope-becomes-a-spec.md`). Nothing
     is parked in a row, so closure removes no shard.
     **Dropping the item instead of homing it is the owner's decision, never
     yours** (`ai/rules/completion.md`).

   **A news fragment, or `no-news`.** `./le commit create` refuses commit B
   unless the closure says whether operators see a change. Pick exactly one:
   - **Operators see a change:** write `website/changes/fragments/<stem>.md`,
     where `<stem>` is the spec's file name without `spec-` and `.md`, and carry it in
     commit A. Its front matter names the spec, a `topic` (a tag family from
     `website/data/topics.json`), and, where it applies, `found-by`. It also
     answers three questions, each with a value or `none: <reason>`: `feature`
     (the `features/<id>.md` declaration, added when the feature is new),
     `pages` (the published `docs/` and `website/` pages this spec updated for
     the user; a new guide is published by its row in
     `internal/le/site/docsmanifest.go`)
     and `compare` (the pages this spec updated that compare Ze with other
     router software). A `none` rests on the list and the search of step 4: a
     table that says Ze lacks what this spec built is a page this spec owes.
     Its body has the six fixed headings, in order. Write `none`
     under a heading whose fact is truly absent, never under Before or After.
     The format, and the one declaration the gate reads, are in
     `website/changes/fragments/README.md`.

     The gate also refuses a fragment that leaves an owed page unanswered: the
     `Page` and `Docs` pages of the feature it names, and each website-only or
     comparison page whose source link names a changed file. Answer each one
     with what is true:
     - this spec changed the page: nothing more to write. An edited `Docs` page
       owes the declaration a renewed `Doc review`
     - you read the page against the change and it is still right: name it under
       the optional key `checked`, with no reason. Never name a page you did
       not read: the reviewer reads each one
     - this spec is a child, and a commit under its umbrella changed the page: name
       it under `pages` or `compare`
     - other work already updated it: `none: <page> was updated by <commit or
       spec>` under `pages` or `compare`, or `checked` when that key already
       names pages
   - **Operators see nothing:** add `no-news "<reason>"` to commit B. The
     reason names, whole, each YANG module and Go package whose settings or
     commands the work changed, and says why operators need no news of it. The
     refusal prints the names and the line to write. The commit carries the
     reason as a `No-news:` trailer. Never write that line by hand.

   A fragment and `no-news` together are refused, because the closure would
   say both. Write the fragment for an operator who reads the weekly update:
   what they hit before, what they see now, which configurations were exposed,
   what earlier ze-news text it corrects, what was reported upstream, and who
   outside the project asked for it. It carries no agent lessons: those go to
   their governing surface (step a). The gate accepts only a fragment written
   by this spec's work, by this script or, for a child spec, by a commit under its
   umbrella, so a same-named file from an earlier
   spec does not satisfy it.

   Running the commit script finishes the closure. There is no step 7. Every
   change below MUST be in that single script; the only things after it are
   releasing the claim (6e) and the report of the evidence (6f).

   a. **Route any lesson to its governing surface.** Follow the lesson-routing
      rule in `ai/rules/planning.md`. Update an existing rule, architecture page,
      protocol record, or learned index when it governs the lesson.
      Write a journal row only when the rule calls for one, never as a closure
      artifact. Search `plan/journal/` for the problem class before adding a row.
      A warranted row has five cells:
      `| Date | Spec | Surface | Symptom | Fix |`.
      The Spec cell records provenance, not a closure request. The commit command
      validates journal row shape; removal of a spec identifies closure.
      <!-- source: internal/le/commit/review.go -- closureStem, closedSpecStem -->
      If there is no lesson, create no lesson record.
   b. **Keep the claim until the script has run** (why:
      `ai/rationale/ze-close.md`, "Keeping the claim until the script has
      run"). The main thread runs
      `./le commit create`, so it holds a claim on this spec when it does.
      Step e releases it.
   c. List all changes made (files modified/created, tests added, docs updated, issues found and fixed).
   d. Write the two `./le commit create` lines that make ONE commit script producing TWO commits. The closing agent writes them out in full as the last owed commands and does not run them; the main thread runs them after the other owed commands passed:
      - **Clear the citers first (BLOCKING).** Commit B removes the spec, and
        every sibling that cites it keeps a citation of a file that is gone.

        Search for the spec's actual work-folder path over the WHOLE tracked tree
        and name every hit. The declared work folders are the citation population,
        but that is not the population that goes red: `./le doc check links` reads
        every tracked file, and `DesignReferences`
        (`internal/le/doc/wiring/designrefs.go`) resolves the `// Design:` header
        of every tracked Go file (`ai/rationale/ze-close.md`, "Go headers are
        the citer most often missed"). Each hit gets one of three moves. Repoint it at
        the durable document that replaced the spec. Restate the fact inline. Add
        the stem to `plan/.citation-baseline` when the citation is a historical
        record.

        A `// Design:` header takes the repoint, never the bare stem: the header
        is a contract that the named document explains the file, so it must name
        a page that survives. When no page carries the fact, write the fact onto
        the page in this same commit and cite it.

        A restatement writes the stem bare: `spec-<stem>`, with no `plan/`
        prefix and no `.md` suffix (why: `ai/rationale/ze-close.md`, "Why a
        restatement writes the bare stem"). Use it when the citation is prose about a
        spec the committed tree does not hold. A closed spec is one such case.
        An UNTRACKED sibling is the other: the working tree reads green while
        the tree your commit produces is red. Reaching for the bare stem to silence the
        gate over a citation a repoint could fix hides the rot where nothing
        can see it.

        These edits ride on commit A, because commit B removes a spec and adds
        nothing. The gate reads the work-item folders declared by `specpath`,
        so `plan/learned/` and `plan/journal/` are outside this step. Do not edit
        `plan/.citation-baseline` as part of closure: a bulk baseline refresh
        hides a citation that a repoint must fix.

        After the script has run, `./le spec citation` is green. A closure that
        leaves it red is not closed.
      - **Commit A (implementation + spec):** run `./le commit create replace` with `file <path>` for every implementation file (code, tests, docs, schema), `file plan/journal/<class>.md` when step 6a wrote a journal row, `file website/changes/fragments/<stem>.md` when the closure writes a fragment, and `file <spec-path>` using its actual work-folder path to preserve all implementation edits in git history.
      - **Sweep EVERY journal row this session wrote, not only step 6a's.** Run `git status --porcelain plan/journal/` and add `file <path>` for each row whose text this session added: a defect met while implementing is written the moment it is found, and it then waits, uncommitted, for a commit that names it. Rows belonging to another session stay out (`ai/rules/completion.md`, "Recording"; why: `ai/rationale/ze-close.md`, "Sweeping every journal row").
      - **Commit B (spec closure):** run `./le commit create append remove <spec-path>` using the same actual path with the spec closure commit message, plus `no-news "<reason>"` when commit A carries no fragment. Leave the spec file on disk: once commit B succeeds, the script deletes it, because commit A's `file <spec-path>` committed exactly that content. A copy edited after `create` ran is kept and named on stderr (`NOTE: kept <path>`); decide about that copy, never delete it blind.
      - The native command owns the session ID, message files, executable script, ignored-path rejection, the commit itself, and journal-row checks.
   e. The main thread runs the generated script, with `bash` and the path from its `script=` line; the scoped runs of steps 3 and 5 are commit A's evidence, and the committed-tree compile is CI's. Then the spec claim is released, `./le spec release`, which also frees a slot against the WIP cap (`./le spec wip`). The main thread reports the resulting commit SHA(s), the script path, message files, commit subjects, and included files, and repeats to Thomas what the `site=` line of `./le commit create` says waits for the next publication of the website, and names the wiki pages that its `wiki=` line and the search of step 4 find behind until the next wiki sync.
   f. **No verify run over the closing commits.** No agent runs any `./le
      verify` command, `./le verify changed` included: GitHub CI verifies the
      pushed commit. The scoped runs owed at steps 3 and 5, which the main
      thread ran, are the closure's evidence, and the report names them. A red CI later reports gets a fix
      commit of its own. It does not reopen the spec and does not hold the
      closing commits (`ai/rules/pre-release.md`).

   **Why one script, two commits, no follow-up:** `ai/rationale/ze-close.md`,
   "One script, two commits". Include all required changes in the script.

## Rules

- **Diagnosis before fix (BLOCKING).** When a review finding or a red gate appears, write the five-part Diagnosis before editing (`ai/rules/completion.md`). It gives the symptom, the root cause as a producing function, the owning layer, two fixes labeled `[workaround]`/`[source]`, and why not the workaround. Renaming, skipping, special-casing, or weakening a test to reach green is a workaround, not a fix.
- **No deferred work.** Closure is not a place to discover that something was skipped. If a deliverable is missing, the spec is not ready to close: return to `/ze-implement` and finish it, or raise the scope question with the user (`ai/rules/completion.md`).
- **The Review Gate (step 5) is BLOCKING and is not optional.** Step 6 may not write the commit lines until the spec's **Review Gate** section shows a final `/ze-review` run with 0 BLOCKER and 0 ISSUE.
- If the spec is missing a **Deliverables Checklist**, **Security Review Checklist**, or **Documentation Update Checklist**, STOP and inform the user that the spec needs updating before it can be closed.
- Before reporting done, re-read the spec and confirm each item is actually implemented in the code.

## Done when

The closing agent is done when its report hands back the owed commands and the two commit lines. The closure is done when the main thread ran them, commits A and B have landed, `./le spec release` has run, and the report names both SHAs and the scoped test runs that are the evidence; or, when blocked, the spec has `Status` `blocked`, a `## Blocker` section, and its handback commit SHA is reported.
