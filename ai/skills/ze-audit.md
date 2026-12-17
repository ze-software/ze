---
name: ze-audit
description: Before implementing a spec, check what of it already exists in the code, marking each requirement done, partial or missing with its location. Reports only, builds nothing.
---

# Spec Audit

Audit the current codebase against the selected spec BEFORE implementation begins. Answers: **"What already exists? What's left to build?"**

See also: `/ze-implement` (implement the spec), `/ze-review-spec` (post-impl verification)

## Delegation

The main thread gives the scope and phase to `ze-read`, sends independent
briefs together and verifies the returned evidence. It does not run the steps
inline (`ai/rules/planning.md`). The reader follows `ai/rules/context-economy.md`
for symbol lookup and returns any blocking question to the main thread.
Report conclusions and what would disprove them in under 40 lines. Cite the
producing file and symbol for each claim (`ai/rules/evidence.md`).

## Steps

1. **Read the spec:** Run `./le spec current`, resolve its exact path with `./le spec status report '|' where name == <stem> '|' select path` (or `'|' json`), where `<stem>` strips `spec-` and `.md`, and read it.
2. **Extract all requirements:** List every item from:
   - Task section (features/requirements)
   - TDD Test Plan (unit + functional tests)
   - Subsystems changed: each directory and what changes there (an older spec lists files under Files to Modify and Files to Create instead)
3. **Read the pages before the search (BLOCKING, `ai/rules/documentation.md`):** `./le spec design documents spec <path>` lists the pages the spec's subsystems owe. Read those pages. The spec names no files, so find them in the declared directories, and read the `// Design:` header of each file the audit lands on. A page states what the surface promises, which is half of this audit.
4. **Audit each requirement against the codebase** using Grep, Glob, and Read:
   - Does the code already exist? (file + symbol)
   - Is it partially implemented? What's missing?
   - Is it completely absent?
   - Does a page from step 3 disagree with what the code does? Report it as a finding with the page, the sentence, and the producing function.
5. **Check git history:** Run `git log --oneline -30` to find recent commits that may have implemented spec items
6. **Report findings** as a table:

| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| [item] | Done / Partial / Missing | file + symbol | what's missing or done |

7. **Summarize:** Count done/partial/missing. Recommend which items to implement first based on dependencies. List every page-versus-code disagreement separately: those are defects the implementation repairs, not spec items.

Do NOT implement anything. Report the audit only. Wait for user to decide what to build.

## Done when

Done when the audit table gives every spec requirement as Done, Partial or Missing with its location, the counts and the page-versus-code disagreements follow it, and nothing was implemented.
