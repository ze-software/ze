# Specs and Phases

**When:** before implementing any non-trivial feature, and whenever a spec phase starts, resumes, or closes
**Severity:** blocking
**Related:** completion, quality

## Directives

**The main thread supervises; subagents execute the phases.** Launch independent phases in parallel (announcing agent count, role, and rough cost), verify every report against source, run owed commands, and gate transitions through the matching `ze-*` skill (`/ze-spec`, `/ze-design`, `/ze-review-deep`, `/ze-debug`, and `/ze-verify` stay in the main thread; past 400k context, write the per-spec state file and go on in the same session, which compacts by itself). Work one claimed spec at a time (agents can run child/dependent specs under their own claims within the WIP cap). If a work package grows too large, re-cut it—never trim acceptance criteria or weaken tests; home every deferred in-scope item in an existing spec (new spec only if none fits) listed in `Work Not Done`.

**Every subagent brief MUST name the spec path, owned phase, governing `ai/rules/` files, parent session ID, exact scratch path, and expected report** (plus `docs/contributing/ze-go-style.md` up front when writing Go, and never ask for a HEAD export per `ai/rules/precommit-verify.md`). Non-reader Bash commands in a subagent MUST carry `export ZE_AGENT_ID=<agent>; export CLAUDE_CODE_SESSION_ID=<parent>; ` so it shares the parent's scratch directory while keeping its own claim and commit namespace (`docs/contributing/running-commands.md`).

**Match the agent to the artifact it produces, and reuse live context where clean-room and review rules allow.** `ze-read` produces reports; `ze-work` writes files. Continue a spawned agent via `SendMessage` so research flows into implementation or a review finding flows into its fix without rediscovering context—except never continue an agent that read external implementation source (FRR/BIRD/freeRtr) into writing Ze code/tests/YANG, and never continue an author into reviewing its own work.

## Work Phases and the Review Loop

**Name the model tier on every spawn so agents never inherit the wrong one.** Development tier handles everything needing judgment (design included); research tier handles finding, reading, and fixed mechanical edits; the strongest tier is unused unless Thomas names it (`ai/META-DECISIONS.md`, "Delegate to subagents").

**Work has three phases—planning/design, implementation, and review/audit—and review is always a context independent of the author.** A fresh session, post-implementation agent, or reviewer subagent satisfies independence (so `/ze-close` runs its own two+ producer-reading lenses without spawning readers). Round 1 reviews the whole diff; round N+1 reviews round N's fixes and touched siblings (scoped in the spec first); stop when no BLOCKER/ISSUE remains inside scope or always-in-scope (NOTEs and implausible cases never reopen a round). Treat unwired symbols, vacuous tests, missing entry-point/Linux proof, removed/fail-open guards, and RFC/interop defects as at least ISSUE, applying owner release timing. Closure owes a clean hash-pinned `./le spec review record` artifact covering the spec's `Spec-work:` change set (`review-override <reason>` records push debt). For `| Handoff | verify |` specs, implementation sets `| Status | verification |`, releases the claim, and stops without adding `plan/learned/` or removing the spec.

**Five review rounds belong to the session; the sixth is Thomas's decision.** A script cannot verify who typed `--owner-authorised`, so never set it unasked—stop at round five, explain what keeps failing, and ask whether to continue (and pass `--rounds-reason` naming the defect found). Three rounds that each find the same class of defect say that the approach produces it, and one more patch only moves it. Stop patching after the third: make the design simpler, replace it, or hand the job to the mechanism that already owns it, then review the new shape.

## Spec Lifecycle

**Every spec MUST carry its metadata table right under `# Spec:`, and update `Status` at the start of each phase** so the file never lies about its state (`docs/contributing/spec-workflow.md`). Hooks validate the table and refuse source edits unless the claimed spec is `in-progress`.

**A spec MUST reach `ready` only from the main session, after `./le spec design check` passes and an independent `ze-design-judge` approves it.** During design, ask Thomas all open questions and show a high-level summary on screen of what you are going to do (concrete configuration or API examples and a high-level integration diagram); once answered and judged clean, move straight to `ready` and implement with no manual terminal-approval command. If Thomas is marked away from keyboard, carry on and give him that high-level presentation when he returns (`docs/contributing/spec-workflow.md`).

**Every spec in `design`, `ready`, `in-progress`, or `verification` MUST carry a `## Existing Mechanisms` table** (between `## Current Behavior` and `## Data Flow`) naming each existing Ze mechanism that does part of the job and whether the spec extends, replaces, or declines it with reason (`plan/templates/TEMPLATE.md`). Designs proposed beside an existing mechanism instead of extending it are refused at review.

**Close a spec in two commits from one script, and never leave a stopped spec `in-progress`.** Commit A lands code, tests, docs, journal rows, RFC discrimination records (authored during implementation, only verified at closure via `./le rfc check`), repointed citations (including live `Work Not Done` rows), and the edited spec so its notes enter git history; commit B removes the spec (`docs/contributing/spec-workflow.md`). A closure that cannot finish sets `| Status | blocked |` with the blocker and producing symbol, commits, and runs `./le spec release`.

**Update the governing surface instead of saving lessons; write a journal row only when nothing governs it yet.** Route recurring traps to `ai/rules/`, design decisions to `docs/architecture/`, protocol rules to `standards/rfc/short/`, abandoned approaches to `plan/learned/DESIGN-HISTORY.md`, and hook friction to `plan/learned/HOOK-FRICTION.md`. When nothing fits, append one five-column row (`| Date | Spec | Surface | Symptom | Fix |`) in `plan/journal/<PROBLEM-class>.md`—never as a routine closure artifact, and every open row stays owned by a spec.
