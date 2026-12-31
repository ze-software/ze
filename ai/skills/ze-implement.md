---
name: ze-implement
description: Implement the claimed spec, wiring first, then each phase in its own agent, with review loops until the diff is clean. Stops before closure; run /ze-close after.
---

# Implement Spec

Build the selected spec: wiring first, then feature phases, with review loops
until the diff is clean. **Closure is a separate skill** -- when this one ends,
run `/ze-close`.

See also: `/ze-close` (deliverables, security, docs, Review Gate, the two closure commits), `/ze-audit` (check what exists first), `/ze-review` (the adversarial pass), `/ze-verify` (run tests)

## Delegation

`ai/rules/planning.md`: the main thread supervises, it does not run this
phase itself.

- **If you are the main thread: spawn ONE AGENT PER IMPLEMENTATION PHASE, never
  one agent for the whole spec.** Read the spec's **Implementation Phases**
  section. Treat each phase as one work package. Hand each agent the spec path,
  its phase number, and the per-spec state file path (below), on
  `subagent_type: ze-work` (`ai/rules/context-economy.md`). Do not run the
  steps below inline. You do not need to ask permission first
  (`ai/META-DECISIONS.md`, "Delegate to subagents").
- **Read the documentation for every surface the spec touches BEFORE you spawn
  the first phase agent (`ai/rules/documentation.md`).**
  `./le spec design documents spec <path>` names the pages the spec's
  **Subsystems changed** owe. Put those page paths in each agent's prompt (why:
  `ai/rationale/ze-implement.md`, "Pages before the spawn"). A page that
  disagrees with the code is a defect this spec now owns.
- **Order the phase agents by their dependencies.** Phases that do not depend on
  each other go out in ONE message with parallel `Agent` calls. A phase that
  consumes what an earlier phase wrote waits for that phase's handoff.
- **A phase agent edits and runs nothing; you run what it hands back.** A
  subagent runs no test, build, lint, formatter, compile check,
  `./le job run`, `./le rfc record` or generator, and the Bash hook refuses
  them. When a phase agent returns:
  1. Read `./le job report` and decide when to start, by `/ze-verify` step 1.
  2. Run its `Owed commands` yourself, one CPU-intensive job at a time.
  3. Green: commit that piece with `./le commit create`. Those scoped runs
     are the commit's whole evidence; the committed-tree compile is CI's.
  4. Red: resume the same agent with the failure lines (`SendMessage`). When
     the agent waited more than five minutes its prompt cache is gone, so
     brief a fresh fix agent with the failure lines instead.
- **TDD holds, and the red and the green are your runs.** The phase agent
  writes the test first and says which run it expects red. You run it red, the
  agent or its continuation implements, and you run it green. An agent may
  also write the test and the implementation in one pass and list two
  expectations: the test fails without the implementation, and passes with it.
  Then you run the green, and where the red matters you prove it by the
  discrimination route: revert the change, run the test red, restore it
  (`ai/rules/interop-and-goal-validation.md`), or `./le rfc record` for an
  RFC-tagged unit.
- **A phase that owes several test judgments sends them to ONE `ze-test-judge`
  agent in ONE staged exchange** (Stage 1 blinded brief without diffs or
  reasons first, then Stage 2/3 diffs and author reasons after Stage 1
  returns), one verdict per unit, unless a judgment must not see another's
  context (`ai/skills/ze-test-judge.md`, "Several units in one run").
- **Resolve every symbol BEFORE you spawn, and put `file + symbol + line range`
  in the agent's prompt.** This is an optimisation, not a precondition: an agent
  can resolve symbols itself, by the LSP tool where its registry carries one and
  by `gopls` from Bash where it does not (`ai/rules/context-economy.md`). What
  it buys: `ai/rationale/ze-implement.md`, "Resolving symbols before the spawn".
- **A phase whose VERIFICATION needs `findReferences` or `goToImplementation` IS
  delegatable: the agent answers it by the LSP tool or by `gopls references` /
  `gopls implementation`, whichever route is live for it.** "Every call site
  updated" and "every implementation of this interface handles the new case" are
  questions `grep` answers wrongly -- it matches text, comments and string
  literals included -- and that is a reason to name the operation in the agent's
  prompt, not a reason to keep the phase inline. Sizing an agent is a cost
  decision, and tool availability does not constrain it.
- **Why one agent per phase, and why a phase is about 60 tool calls:**
  `ai/rationale/context-economy.md`, "Why an editing agent hands off at 100
  tool calls", measured with `./le ai tokens`. Cut each phase so one agent
  finishes it in about 60 calls, and cut a phase the spec wrote too large into
  two packages. Splitting cuts the turns each agent carries. It does not cut
  the work: every phase still runs the full steps below.
- **If you are a phase agent:** do the steps below for YOUR phase, and where a
  step runs a test, a lint, a compile check or `./le rfc record`, list the
  command under `Owed commands` in your report instead of running it. When an
  earlier phase already did steps 1-3, take what it FOUND from the state file
  rather than re-deriving it. To place a symbol your prompt did not resolve, map
  its file with `./le go symbols list path <file>`, then ask about the position
  with the LSP tool if your registry carries it and `gopls definition` /
  `references` from Bash if it does not, rather than reading whole files to hunt
  for it. You cannot ask the user. When you hit a
  STOP-and-ask condition, halt and put the question in your report for the main
  thread to carry.
- **Taking steps 1-3 from the state file never skips a BLOCKING step.** The
  digest says what an earlier phase DID; it is not evidence about the tree you
  are about to edit (`ai/rules/context-economy.md`, "A digest is not evidence").
  Step 2's status edit and step 3's audit and assumption validation JUDGE THE
  CURRENT TREE, and in a shared checkout that tree moved between phase 1 and
  yours. Re-run them, using the digest to make them cheap: it tells you where to
  look, never what you will find there.
- **Either way:** every claim in the report names the function that PRODUCES the
  behavior, as the file plus the symbol (`ai/rules/evidence.md`). The main
  thread verifies each one against source before acting; relaying a report
  unverified is fabrication with an extra hop. Report the conclusion and the
  evidence that would overturn it, never the search. Under 40 lines
  (`ai/rules/writing.md`).

### Phase handoff: the per-spec state file

Every phase agent ends by APPENDING its handoff to the per-spec state file that
`./le spec state current` reports. `./le spec state latest spec
<spec-stem>` recovers the newest state across sessions. That file already
exists and carries digests after compaction. Write into it. A new handoff file
family is layering
(`ai/rules/no-layering.md`).

The next phase's agent READS that file before it reads any source. It does not
re-derive the phase before it (why: `ai/rationale/ze-implement.md`, "Reading
the handoff instead of the source"). Read the source when the digest
lacks the detail you need. That is a judgement, never a default.

A handoff carries four things:

| Part | Content |
|------|---------|
| Files changed | one line per file, in the digest format `.claude/rules/post-compaction.md` already defines: `` - `path/to/file.go` (380L): what it holds. Key: `Run()`, `handleOpen()`. Uses `wire.SessionBuffer`. `` |
| Acceptance criteria covered | each AC-N this phase now satisfies, with the test name or command that is its evidence |
| Owed commands | each exact command line the phase owes and did not run, what it proves and the result expected: the scoped package test, the wiring test name, the phase's Verify line from the spec, the changed-code lint (`./le go lint run scope "<pkg>"`), the component group (`./le test unit <group>`) and the functional suite (`./le test functional <suite>`) for the behavior this phase touched. The main thread runs them and appends each result here (`ai/rules/commands.md`). No phase and no agent owes any `./le verify` run: GitHub CI verifies the pushed commit |
| Do not assume | what the next phase must NOT take for granted. A stub still standing, an A-N still `unvalidated`, a gate not yet run, a file left untouched |

### Work-package size (BLOCKING)

**A work package is sized so ONE agent finishes it, and the boundary is chosen
at DECOMPOSITION. It is never permission to stop mid-package.** Reaching the
edge of your context is not reaching the edge of your package.

| Situation | Do |
|-----------|-----|
| Your package is finished | Write the handoff, report, stop |
| You reach 100 tool calls and the package is not finished | Write the handoff for what IS finished, then REPORT to the main thread that the package needs a continuation. The main thread spawns it into a fresh context, carrying the same package (`ai/rules/context-economy.md`) |
| An acceptance criterion inside your package looks too expensive | It stays in the package. You do not trim it, and you do not narrow it |
| You are near the budget | Stop at a clean edge and hand off. "I was near a budget" is not a reason to leave a stub, a TODO, or an item parked in a row: the continuation finishes what you hand it |

`ai/rules/completion.md` is untouched by this decomposition. No partial work, no
parking, no stub, no weakened test. Every one of those bans applies
to a phase agent as it applies to one agent implementing a whole spec. The only
thing that changed is how many agents share the work.

## Scope: this skill stops before closure

This skill ends when the implementation is complete and green. It does NOT run
the deliverables review, the security review, the documentation review, the
Review Gate, or the two closure commits. Those are `/ze-close`, for two reasons:

- **Context:** `ai/rationale/ze-implement.md`, "Closure in its own skill".
- **Independence.** Review is INDEPENDENT of the author: end this skill and hand the review to a
  fresh session or to the `/ze-close` agent, never to this context. That agent
  runs every review lens ITSELF and spawns nothing (`ai/rules/planning.md`,
  owner directive 2026-08-15); the independence comes from the phase boundary
  you are crossing here, not from the number of agents behind it.

## Spec Sections Used by Each Stage

| Stage | Spec Section(s) Consumed |
|-------|--------------------------|
| 1. Read spec | Entire spec |
| 2. Update status | Spec metadata |
| 3. Audit | Subsystems changed, TDD Test Plan, **Risks & Assumptions** (validate assumptions before coding) |
| 4. Wiring phase | **Wiring Test** table (entry points, registration, skeleton) |
| 5. Implement | Implementation Phases, TDD Test Plan, Acceptance Criteria |
| 6. Verify | (native `./le` verification actions) |
| 7. Critical review | **Critical Review Checklist** (feature-specific checks) |

The spec carries only design-time sections while this skill runs. The closure
half lives in `plan/templates/TEMPLATE-CLOSURE.md` and `/ze-close` appends it when it is
first needed.

**Verification: scoped tests only, in the main checkout.** Steps 6
and 9 run only the tests that cover what changed. `./le repo changed scope
print both` names them: the changed packages, two levels of their importers,
and the feature tags the change reaches (`docs/contributing/running-commands.md`,
"The changed-set selector"). From that answer, take the rungs of
`docs/contributing/testing.md`, "The escalation ladder": the scoped package
test, the component group and the functional suite for the behavior touched.
Those runs are the evidence; no agent runs any `./le verify` command, `./le
verify changed` included, and GitHub CI verifies the pushed commit. Every run
happens in the main checkout, never in a worktree or a copy of the tree.
On Thomas's two development machines, a session on the Mac prefers to send
these runs to the Linux server, which tests what is committed to `main` in a
temporary checkout nobody edits (`ai/owner/machines.md`). The main thread runs every one of them. A phase agent runs none: it lists each
command as owed in its report and its handoff, and the main thread runs them
when the phase agent returns, by `/ze-verify`, and sends a red back to the
agent or to a fix agent (`ai/rules/commands.md`). The full verification is a release
check that GitHub CI runs and Thomas starts himself when he chooses
(`docs/contributing/running-commands.md`, "A full verification is Thomas's to
start").

## Steps

1. **Read the spec:** Run `./le spec current` to find this session's spec. If empty, use the spec named in the conversation and claim it with `./le spec claim <spec-name>`. Resolve its actual path through `./le spec status`, then read that path.
   - If `claim` exits 3, the WIP cap refused it: too many specs are already in-progress. The WIP cap is lowered as specs close and never raised (`ai/META-DECISIONS.md`). Show the user the list it printed and close an in-progress spec first (only a spec whose work is already committed may use `ZE_SPEC_WIP_CAP` solely to close it). Do NOT edit the spec's Status by hand to skip the check.
   - If `claim` exits 2 with `refusing to start`, the design as the spec now states it has not passed `./le spec design check` with an independent `ze-design-judge` `approve`. Nothing is implemented until it has: the refusal lists what is owed, and the main session takes the design back through `/ze-spec` Step 4. Thomas runs no approval command (`docs/contributing/spec-workflow.md`, "Design approval").
2. **Update spec status (BLOCKING -- do this FIRST, before any other work):**
   Edit the spec file NOW: set `Status` to `in-progress`, `Phase` to `1/N`, `Updated` to today.
   This is the FIRST action after reading. Not after audit, not after implementation, not at the end.
   Do not proceed to step 3 until the spec file on disk shows `in-progress`.
   **Why this is BLOCKING:** `ai/rationale/ze-implement.md`, "Status first".
3. **Audit first:** Run `/ze-audit` logic. Check Subsystems changed and the TDD Test Plan against the codebase. The spec names no files: find them in the declared directories, from the ACs and the current code. A file the work needs outside every declared directory widens the spec's Subsystems changed first, which can owe new design pages. Identify what's already implemented, partially done, or missing. Do not redo existing work.
   - **BGP Family Checklist (BLOCKING):** If the spec involves a new SAFI, capability, or attribute
     but has no "BGP Family Checklist" section, STOP. Read `ai/patterns/bgp-family.md`, add the
     checklist section to the spec, and present to the user before coding. Why this gate exists:
     `ai/rationale/ze-implement.md`, "The BGP Family Checklist".
   - **Validate assumptions (BLOCKING):** Read the spec's **Risks & Assumptions** Assumptions
     table. For every A-N row whose validation method is cheap (grep, read a file, run an
     existing test), run it NOW — before any feature code — and flip Status to `confirmed`
     or `broken`. A phase agent validates by reading, and lists a validation that needs a
     test run as an owed command, leaving that row `unvalidated` until the main thread
     ran it. A `broken` assumption gets a Mistake Log "Wrong Assumptions" row; if it
     invalidates the approved design, STOP and present to the user before coding.
   - **Documentation first (BLOCKING):** For every file the audit finds the work changes, read
     the pages `ai/CODE-TO-DOCS.md` lists for it, and the file's own `// Design:` header
     (`ai/rules/documentation.md`). Record the page paths in the state file: those are the pages
     step 5 keeps true. A page that already answers a question the spec asks saves the search.
     A page that disagrees with the code is a defect, and this spec repairs it.
   - If the spec has the section but with only placeholder rows, treat it as missing (see Rules).
4. **Wiring phase (MANDATORY FIRST — before any feature code):**
   Read the spec's **Wiring Test** table. For each row:
   - Identify the entry point (CLI command, web route, config leaf, plugin event, RPC handler).
   - If the entry point does not exist yet: implement the registration/skeleton now (handler that returns "not implemented" or equivalent). This is Phase 1 regardless of what the spec's Implementation Phases say.
   - If the entry point exists: verify it with `grep` or LSP and record file + symbol.
   - Write the wiring test (the `.ci` or `_test.go` that exercises entry-point-to-feature-code). It should fail because the feature logic is a stub. A phase agent lists the wiring test as an owed command, expected red, and the main thread runs it.
   Gate: every Wiring Test row has a registered entry point and a failing test before proceeding.
5. **Implement feature phases:** Follow the spec's **Implementation Phases** section in order, filling in the stubs created in step 4. For each phase:
   - Write the tests listed for that phase (TDD — test must fail before implementation; the main thread runs the red and the green, see Delegation)
   - A new behaviour gets a new test, never assertions appended to an existing one (`ai/rules/testing.md`, "one question per test")
   - Implement minimal code to pass
   - List the scoped package test as owed: `./le test unit pkg path <dir>/`
     over each package this phase changed
     (`docs/contributing/running-commands.md`, "Testing one package while you
     develop it"), with the tests you expect red before the implementation
     and green after it. The component group and the functional suite are
     owed the same way. The main thread runs them all (`ai/rules/commands.md`)
   - List the wiring test from step 4 as owed, with the result you expect after this phase: passes, or progresses to a named point
   - Update the **Risks & Assumptions** tables: flip A-N statuses as evidence arrives;
     when an assumption breaks mid-phase, add the Mistake Log row immediately and STOP
     if the approved design no longer holds. Add new A-N/R-N rows as they surface.
   - Before the phase ends, re-read the Go you wrote for it against `docs/contributing/ze-go-style.md`
     (why: `ai/rationale/ze-implement.md`, "Style in the phase that wrote the code").
   - **Update the documentation this phase made wrong, IN this phase, before the phase ends
     (BLOCKING, `ai/rules/documentation.md`).** The pages are the ones step 3 recorded, plus any
     page holding a `<!-- source: -->` anchor on a file you edited, plus the rows of the spec's
     `### Public Pages` table this phase owns. `./le doc pages list path <directory>`
     lists the public pages tied to the code you edited, the website's own pages included,
     which `ai/CODE-TO-DOCS.md` leaves out. A page the change makes wrong and the table lacks
     is added to it. The wiki row is left to the wiki sync.
     `ai/rules/repo-maintenance.md` says which page each change obliges you to update.
     Write the page edit next to the code edit, in the same phase and the same diff.
     `/ze-close` step 4 CHECKS these pages. It is not where they get written, and a phase that
     changed behavior and touched no page has to say why in its report.
   - **A `departs` row of the spec's `## Design documents` owes its page correction in the
     phase that implements the departure (BLOCKING).** Thomas approved the departure, so the
     page it departs from now states the new design: edit that section, and for a decision
     row, the row itself, which the approval admits. `./le commit create` refuses the closure
     while the spec's change set (for a child spec, its umbrella's commits too) leaves a departed
     page untouched. For a published standard or a draft, the page to edit is its summary,
     `standards/<publisher>/short/<stem>.md`. It also refuses a `departs` row
     his approval does not list. A departure the implementation finds that the table does not
     carry is not implemented: STOP and report it, because the design goes back to the judge
     and to Thomas if it needs an owner ruling (`./le spec design check` and a fresh `ze-design-judge` `approve` verdict admit the updated design; no manual `./le spec design approve` command is required).
   - **Prepare the RFC proof records this phase owes, IN this phase (BLOCKING,
     `ai/rules/planning.md`, "Work Phases and the Review Loop").** For every
     `RFC requirement:` tagged unit the phase added, or whose behavior or claim it
     changed, prepare what `./le rfc record` needs: the tagged unit, its claim
     and the break of the producing code that turns it red
     (`docs/contributing/rfc-conformance-gates.md`, "Producing a record: the two
     proof routes"). List the exact `./le rfc record ...` line for each unit,
     then `./le rfc check`, as owed commands. The main thread runs them. For
     every audit verdict the check reports stale for this change, the re-judging
     is an agent's: `./le rfc reseal stem <rfc>` when the unit only shifted,
     `/ze-rfc-audit` and `./le rfc audit-stamp ... mode rejudge` when its scope
     changed. The records and verdicts still go in the same commit as the code
     they prove, because the main thread makes that commit after the owed
     commands passed. `/ze-close` checks them and does not write them.
   - Move to next phase
6. **Run targeted verification:** run `./le repo changed scope print both`,
   then the component group for each package it names (`./le test unit <group>`),
   the functional suite for each behavior the work touched
   (`./le test functional <suite>`). This step is the main thread's, by
   `/ze-verify`. A phase agent runs none of it: every command is OWED, listed
   in its report and its handoff with the result it expects
   (`ai/rules/commands.md`). Never run any `./le verify` command, `./le test
   unit all` or `./le test functional gating`: GitHub CI verifies the pushed
   commit, and the full verification is Thomas's release check.
7. **Critical review:** Use the spec's **Critical Review Checklist** table. For each row:
   - Verify the "What to verify" column against the actual implementation
   - Document pass/fail for each check
   - Also apply generic checks from `ai/rules/quality.md` (Correctness, Simplicity, Consistency, Completeness, Quality, Tests, Style)
   - **Ze Style (BLOCKING):** Apply the Style row of `ai/rules/quality.md` to every Go file this spec touched, against `docs/contributing/ze-go-style.md`. Five questions, and the first is a BLOCKER on its own. Can a peer reach any `panic()` you added? Trace the input back to the socket: a malformed message is an operating error and returns an error. Can any operation you added or changed be called with data that is not yet initialized or validated? It must be a method of, or take as its parameter, the type that only a successful constructor or transition returns ("One type per lifecycle state"); a state field checked by an `if`, an exported invariant-bearing field, or a `BUG` panic guarding a state the type allows means the type is wrong. What bounds each new loop, queue, retry, and cache? Does each new name say what the value IS rather than its Go type? Does each new lifecycle or paired call state its obligation with MUST on BOTH sides?
   - **Documentation (BLOCKING):** Every page step 5 owed is already updated in this diff. Read
     each one against the code as it now stands. A page still describing the old behavior is a
     defect of the phase that changed it. Repair it here, and name that phase in the report.
     Deferring it to `/ze-close` is banned (`ai/rules/documentation.md`).
   - **CLI grammar (BLOCKING):** If any CLI command was added or changed, verify it follows action-before-identifier per `ai/rules/cli.md`. Run the mechanical check: `args[0]` must always be a keyword, never a user identifier.
   - **Invocation-form change (BLOCKING):** If the change REMOVES or ALTERS how a binary is invoked (a launch/dispatch form, a positional's meaning, a flag's meaning), enumerate EVERY invocation site by searching for the bare invocation token (`\bze <positional>`), not only the framework directive (`exec=ze`). Invocations hide in `.ci` `exec=` directives, embedded `tmpfs=` bodies, compiled fixture drivers under `internal/test/fixture`, test-runner launch code, and compatibility launchers under `internal/test`. Prove the complete affected suite, never a sample, because only it runs every embedded launch (learned 1248).
   - **Doctor checks (BLOCKING):** If the implementation adds any runtime dependency (file path, socket, kernel module, port, TLS cert, external binary), verify a `ze doctor` check exists per `ai/rules/repo-maintenance.md`. Register their diagnostic codes in the owning package via `diagnostic.Register` (`register_doctor_codes.go` or `register.go`).
   - **Operator errors and doctor codes (BLOCKING):** Every refusal, error answer, `Warn`/`Error` log line and report-bus raise you added meets `ai/rules/user-facing-errors.md` (an `opererr` error with the fix on its last line, `plugin.OperatorErrorResponse` for an error answer, a declared doctor code under `code`, `Info`/`Debug` for a line reporting nothing wrong), and every doctor check you added carries `Fix` and sits at the phase whose process holds what it reads (`docs/architecture/doctor-and-health-checks.md`).
   - **Prometheus counters:** If the feature has observable state (connections, errors, rates, gauges), verify counters are defined, registered in telemetry, and listed in the spec's Integration Checklist.
   - **YANG validation:** If YANG leaves were added, verify each has maximum native constraints (`range`, `length`, `pattern`, `enumeration`). If native is insufficient, verify a custom validator with `CompleteFn` exists per `ai/patterns/config-option.md`. A leaf with `type string` and no constraint is a red flag.
   - **Design documents (BLOCKING):** for each `## Design documents` row, read the page at what the row cites, then the diff. A diff that does what a decision row forbids, under an `agrees` verdict, is a BLOCKER. A `departs` row whose page and decision row the diff does not correct is a BLOCKER (for a published standard, the page is Ze's summary of it). A design page that `./le spec design documents` now derives for files the implementation added, and the table lacks, is an ISSUE that sends the spec back to the judge and to Thomas. A diff that contradicts a cited Facts row or contract requirement row is a BLOCKER. A fact found wrong during implementation is corrected on its page first (`docs/architecture/README.md`, "Page format"), and the spec row that cites it follows
   - Do NOT agree with the spec blindly -- challenge architectural assumptions
8. **Fix every issue found** in the review. For each fix apply `ai/rules/completion.md`: write the root cause traced to the producing function and choose the `[source]` fix over the `[workaround]` before editing. Never make a finding disappear by weakening a test, renaming a symbol, or special-casing the failing input — that fixes where the problem shows up, not where it is.
9. **Re-run verification:** rerun only the tests that failed, each alone, until
   every one passes (`ai/rules/pre-release.md`). Then run step 6's targeted set
   once over what the fixes touched, under the same split as step 6: the fix
   agent lists the reruns as owed, and the main thread runs them.
10. **Repeat steps 7-9** until no BLOCKER or ISSUE remains and the scoped tests
    pass. In the `ze-work` phase agent's inline steps 7-9 checklist loop, track
    local checklist findings and their fixes in the phase handoff. Whenever the
    main thread runs independent `ze-read` review passes across rounds, apply
    `ai/skills/ze-review.md`, "Follow findings across rounds", keeping stable
    finding IDs, fixes and independent review evidence in the phase handoff.
    Follow `ai/rules/planning.md`, "Work Phases and the Review Loop", for scope
    and round limits. Stop before round six for Thomas's decision (why scope
    narrows: `ai/rationale/ze-implement.md`, "Why a round has a scope").
11. **Stop here and hand off to `/ze-close`.** The implementation is done when
    steps 7-9 find nothing, every target is green, AND you have read the whole
    diff yourself, every phase agent's hunks included. Read it here, before the
    report: `/ze-close` runs the Review Gate (why: `ai/rationale/ze-implement.md`,
    "Why green means the diff was read"). Report what was built, what
    the tests prove, and any surviving risk from the spec's R-N rows. Then state
    plainly that closure (deliverables, security, docs, Review Gate, commits) is
    `/ze-close`, and that `ai/rules/planning.md` puts it on the review
    model. Do NOT append `plan/templates/TEMPLATE-CLOSURE.md`, do NOT run `/ze-review` as
    the gate, and do NOT prepare a closure commit here: the per-phase commits
    of Delegation are the main thread's, made as each piece went green. The one exception is the
    two-session handoff below, which the spec declares before implementation
    starts.
    - **Write the handoff first.** Before you report, append your phase handoff
      to the per-spec state file (see Delegation, "Phase handoff"). The report
      is for the main thread. The handoff is for the next phase's agent. Both
      are owed, and neither replaces the other.
    - Closure is reached when the LAST phase is green, not when your phase is.
      A phase agent that is not the last one reports its phase and stops. The
      main thread spawns the next phase.
    - **`| Handoff | verify |` in the spec metadata changes this step, and
      nothing else in this skill.** The mode is declared before implementation
      starts, so read the row rather than choosing here. When the row says
      `verify` and the LAST phase is green, the main thread commits the work
      before the session stops. A phase agent does step 1 and reports that the
      rest is the main thread's:
      1. Set `| Status | verification |` and `| Updated |` to today.
      2. The main thread prepares ONE commit with `./le commit create`, for
         whatever the per-phase commits have not yet landed: the code, the
         tests, the docs, the step 5 RFC proof records and the spec file. Carry NO `plan/learned/` file and no
         `remove` keyword for the spec: those two make it a closure commit, and
         a closure commit needs the Review Gate artifact this session MUST NOT
         produce. It runs the script path the command prints
         (`ai/rules/git-safety.md`). The phases' scoped runs are its
         evidence; the committed-tree compile is CI's.
      3. The main thread runs `./le spec release`.
      4. Report the commit SHA, and state that `/ze-close` is the next
         phase. It reviews that commit.
      When the row is absent or `-`, none of this applies: hand the uncommitted
      diff to `/ze-close` as above.

## Rules

- **Diagnosis before fix (BLOCKING).** When a test, gate, or review finding fails, write the five-part Diagnosis before editing (`ai/rules/completion.md`): symptom, root cause traced to the producing function, owning layer, two fixes labeled `[workaround]`/`[source]`, why not the workaround. Fix the root cause at the owning layer. Renaming, skipping, special-casing, or weakening a test to reach green is a workaround, not a fix. When a check rejects you, ask: is the check wrong, is the input wrong, or is the check's data/config incomplete?
- **No deferred documentation (BLOCKING).** The pages a phase made wrong are updated in that
  phase, never in a final pass and never in `/ze-close` (`ai/rules/documentation.md`). The
  spec's **Documentation Update Checklist** is the list `/ze-close` verifies, not a queue of
  work to start there. A diff that changes behavior and carries no page edit states why.
- **No deferred work.** Every item in the spec must be implemented fully before reporting completion. No TODOs, no stubs, no placeholder implementations, no "left as future work" notes, no comments like "// TODO: handle X later". If an item turns out to be blocked, ambiguous, or harder than expected, stop and raise it with the user to re-negotiate scope. Never silently skip or defer.
- **A small problem found on the way is fixed here.** Fix it in a commit of its own and widen this spec's scope to carry it: name the fix in `## Task` and add an acceptance criterion, so review and closure judge it. Small means its fix needs no design or open-ended investigation of its own. One too big for that gets a journal row owned by an existing spec whose scope can be amended to take it, and a new spec only when none fits (`ai/rules/completion.md`).
- **Keep the agreed capability boundary.** A design's future work does not become current scope merely because it belongs to the same problem. Complete the agreed acceptance criteria. Ask before adding absent features or changing those criteria.
- Do NOT skip the audit step -- re-implementing existing code wastes time
- If the same issue reappears after 3 fix attempts (3-Fix Rule, `ai/rules/completion.md`), STOP and ask for guidance. Otherwise keep reviewing, within the five rounds step 10 states.
- If the spec is missing a **Critical Review Checklist**, STOP and inform the user that the spec needs updating before implementation can proceed. (`/ze-close` makes the same check for the Deliverables, Security Review, and Documentation Update checklists it consumes.)
- If the spec has a **Risks & Assumptions** section containing only template placeholder rows, STOP and ask the user to complete it (or confirm there are genuinely none). Specs created before the section existed are exempt -- do not retrofit without user request.
- Before handing off, re-read the spec and confirm each item is actually implemented in the code
- **"Implemented" is not "done".** This skill produces a clean diff, not a closed spec. Do not say done, complete, or ready to commit at step 11 -- say the implementation is green and closure is next (`ai/rules/completion.md`).
- **"Green" is a claim about the DIFF, never about the gates.** Requirement 10 in `ai/rules/completion.md` binds this word: say it only after you have read the diff hunk by hunk, your own and every phase agent's. When you have run the gates and not read the change, say exactly that instead. It is one line, and it tells the reader which claim they are getting. Why: `ai/rationale/ze-implement.md`, "Why green means the diff was read".
- **The Review Gate is BLOCKING and lives in `/ze-close`.** The inline reviews in steps 7-10 do NOT satisfy it: they check the spec's own checklists, `/ze-review` checks what nobody planned for. This is the Review Gate from `ai/rules/planning.md`.

## Done when

Done when steps 7-9 find nothing, every target is green, you have read the whole diff, the phase handoff is in the per-spec state file, and the report hands off to `/ze-close`; with `Handoff` `verify`, the spec is at `verification` and the report gives the commit SHA.
