---
name: ze-review-spec
description: After implementation, check the code matches the spec, covering every requirement and test it lists and every changed file against its declared subsystems. Use in the Review Gate beside /ze-review.
---

# Review Against Spec

Post-implementation verification: does the implementation match the spec? Every requirement, every test, every file.

This review answers: **"Did we build what we said we would?"**

See also: `/ze-audit` (pre-impl: what already exists?), `/ze-review` (code quality and edge cases), `/ze-review-deep` (exhaustive multi-agent review)

## Delegation

`ai/rules/planning.md`: the main thread supervises, it does not run this
phase itself.

- **If you are the main thread:** spawn an agent to run this skill, hand it the
  spec path and the phase, then stop. Use `subagent_type: ze-read`, which costs
  about 6k fewer startup tokens per agent than the default
  (`ai/rules/context-economy.md`). Do not run the steps below inline. You do
  not need to ask permission first (`ai/META-DECISIONS.md`, "Delegate to subagents").
  Independent work goes out in ONE message with parallel `Agent` calls.
- **If you are that agent:** run the steps below. Resolve symbols with the LSP
  tool if your registry carries it and with `gopls` from Bash if it does not
  (`ai/rules/context-economy.md`). You cannot ask the user, so when you hit a
  STOP-and-ask condition, halt and put the question in your report for the main
  thread to carry.
- **Either way:** every claim in the report names the function that PRODUCES the
  behavior, as the file plus the symbol (`ai/rules/evidence.md`). The main
  thread verifies each one against source before acting; relaying a report
  unverified is fabrication with an extra hop. Report the conclusion and the
  evidence that would overturn it, never the search. Under 40 lines
  (`ai/rules/writing.md`).

## Steps

1. **Read the spec:** Run `./le spec current`, resolve its actual path through `./le spec status`, then read that path.
2. **Check git history:** Run `git log --oneline -20` -- avoid proposing work that's already done
3. **Validate requirements:** For every AC in the spec, find the implementation (file + symbol). Is it correct? Complete? Apply `ai/skills/ze-spec.md`, "Design admission judgment", as well: require positive observable behavior, an explicit permitted-survivor rationale, and a changed-wire census derived from actual producer/consumer source searches across languages. Compare each known writer and reader independently, including unchanged shell/Python carriers; the declared subsystems are not the population. Missing behavior, rationale or a known site is a BLOCKER requiring REWORK. Unsupported source evidence or an unavailable model judgment is UNJUDGEABLE and refuses acceptance; recording a review artifact does not perform this semantic judgment.
4. **Check test existence:** For every test in the TDD Plan, verify it exists with the exact name listed. If renamed, note the actual name.
5. **Check the changed files:** Every file the change set touches lies under a directory of `## Subsystems changed`, or is a test, scenario or page the spec plans, and serves an AC. A file outside them, or one no AC needs, is an ISSUE. The spec names no files, so the change set is the list. An older spec with Files to Modify and Files to Create is checked against those lists.
6. **Check wiring tests:** For every row in the Wiring Test table, verify the .ci file exists and tests the claimed path.
7. **Check documentation:** Were architecture docs, example configs, and syntax docs updated as spec requires?
8. **Design documents lens:** For each row of the spec's `## Design documents`, read the page at what the row cites, then the diff. A diff that breaks what a decision row forbids, under an `agrees` verdict, is a BLOCKER. A `departs` row whose page and decision row the diff does not correct is a BLOCKER. A design page that `./le spec design documents spec <path>` now derives for files the implementation added, and the table lacks, is an ISSUE that sends the spec back to Thomas. A spec written before the section existed has no rows to judge: report that as a NOTE.
9. **Check conventions:** kebab-case JSON keys, YANG `-conf`/`-api` suffixes, Go naming patterns, CLI command tab-completion (every user-facing command must appear in the YANG command tree with no `ze:hidden true` on the command or its ancestors; see `ai/rules/cli.md` "Command Completion").
10. **Task-vs-ACs cross-check (BLOCKING):** Re-read the spec's **Task** description and **Data Flow** section. For every operation the Task promises (e.g., "allows ExaBGP plugins to announce SR-Policy routes," "enables Ze to decode X"), verify there is at least one AC that covers that operation end-to-end. ACs tend to drift toward unit-level checks ("Parse returns correct fields") while the Task describes user-level capabilities ("announce routes"). If the Task promises an operation and no AC covers it, that is a BLOCKER: "spec gap -- Task promises [operation] but no AC covers the end-to-end path."
11. **Reference comparison (for new features):** If the spec adds a new feature type (NLRI family, plugin, protocol, command category), find the most similar existing feature. Compare registrations, handlers, wiring tests, and functional tests. If the reference has a component that the spec does not mention in ACs, Wiring Tests, or Subsystems changed, that is an ISSUE: "reference [feature] has [component] at [file] -- spec does not require it."
12. **End-to-end user stories check:** If the spec has an "End-to-End User Stories" section, verify every story has a corresponding functional or wiring test. If the spec lacks this section (older specs), construct the stories from the Task description and check them anyway.
13. **Report findings** as a numbered list with severity:
   - **BLOCKER:** Spec requirement not implemented, test missing, or file not created
   - **ISSUE:** Test name mismatch, documentation gap, or convention violation
   - **NOTE:** Minor observation

## Rules

- Do NOT fix anything. Report findings only.
- Do NOT review code quality, edge cases, or security -- that is `/ze-review`.
- After the user reviews your list, they will tell you which to fix.
- No cap on the NUMBER of passes, a hard bound on each one's SCOPE. Fixes can break spec alignment, so every change earns a fresh pass, over the fixes that changed it: round 1 the whole spec, round N+1 only round N's fixes. Stop when a pass finds no BLOCKER and no ISSUE within its own scope (`ai/rules/planning.md`, "Work Phases and the Review Loop").

## Done when

Done when the findings are reported as a numbered list with BLOCKER, ISSUE or NOTE on each, and nothing was fixed.
