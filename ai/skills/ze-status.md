---
name: ze-status
description: Catch up on the current task or show what needs attention across Ze. Use full for a session debrief, progress for the first unmet spec step, or project for the whole project. Read-only.
---

# Status

Report only. Never claim a spec, change files or branches, run tests, clean up
resources or start the action you recommend.

## Choose one view

For help, show this usage table and say all views are read-only. Stop before
checking the claim or the checkout.

| Command | What it shows |
|---------|---------------|
| `/ze-status help`, `--help`, `-h`, or `?` | This guide, without inspecting the checkout |
| `/ze-status` | A four-line task briefing, or the project overview when no task is active |
| `/ze-status full` | A session debrief, including skipped work, without a recommendation |
| `/ze-status progress [spec]` | The first unmet step of the named or claimed spec and one next action |
| `/ze-status project` | Project priorities and blockers, even during a task |
| `/ze-status` followed by a spec name or path | A briefing on that spec without claiming it |

For a status request, read `./le spec current`. An explicit view or spec in
`$ARGUMENTS` wins. `/ze-status progress <spec>` checks the named spec without
claiming it. `/ze-status full` reports only the current session; if given with
a spec name, say `full` covers only the current session and suggest
`/ze-status <spec>` or `/ze-status progress <spec>`. Otherwise, "catch me up"
and the bare command use the claim, then the current conversation's task, then
Project. A request for what needs attention across Ze selects Project. Never
substitute another claim for a named spec. If several tasks match, ask which
one and stop. A dirty checkout alone does not identify a task.

## Gather evidence once

- For a spec, resolve its exact path with
  `./le spec status report '|' where name == <stem> '|' select path` (or
  `'|' json`), where `<stem>` strips `spec-` and `.md`. Read the task, status,
  phase, dependencies, acceptance criteria, review, blockers and
  **Work Not Done**. If the spec is absent, check its history for a move or closure.
- For a task view, read the latest handoff if available. For a spec, run
  `./le spec state latest spec <stem>` using the spec stem or filename
  (without its directory).
  Compare the original request and later corrections with the current tree.
  A handoff tells you where to look. Distinguish earlier results from evidence
  for today's revision. Account for unresolved review IDs.
- Check the branch, `git status --short` and relevant history. For task views,
  scope `git diff HEAD` to related files and inspect relevant untracked files.
  Other sessions share this tree. Never attribute their changes to this task.

## Briefing

Check whether the problem still exists against the relevant page and the
code that produces the behavior. If another change solved it or invalidated
the approach, explain what changed. Reply in four short lines:

- **Goal:** What the user wanted and why it matters.
- **Now:** What you can confirm and the decisive evidence.
- **Remaining:** Blockers, unfinished work or missing proof, or "none".
- **Next:** Who takes which single action, or "nothing remains".

## Full session debrief

Check the session's task list, `git diff --stat` and `git log --oneline -10`.
With neither a claim nor session context, say so and report only git state. Otherwise
give the spec, branch and goal, then these sections. Say "none" for empty
sections. Do not recommend a next action.

- **Done:** Relevant commits, finished phases and criteria with evidence out of the total.
- **In progress:** Active tasks, size and key files of uncommitted work.
- **Remaining:** Unfinished criteria, phases, review findings and blockers.
- **Work not done:** Each item and its owning spec. Check each destination on disk.
- **Skipped this session:** Cases, tests, postponed work or scope cuts the table missed.

## Progress

Use the named spec if given, otherwise the session claim. With neither, say so,
recommend `/ze-spec` and stop. Otherwise check the last 20 commits and the
history of the spec and affected files. Stop at the first unmet stage. Report
the recorded status, latest relevant commit, stage, counts and exceptions with
evidence. End with one action and its reason.

1. **Implementation.** For each acceptance criterion, name the producing file
   and symbol. Check each planned test by name, each declared subsystem against
   the change history (file lists in older specs), and each wiring test through
   its actual entry point. Mark each done, partial or missing from evidence.
   A renamed test does not satisfy the listed name. Recommend `/ze-implement`
   for gaps. A checkbox or status field proves nothing.
2. **Work not done.** Check both directions of the **Work Not Done** tables:
   this spec's destinations and every other live spec that sends work here.
   A blank, prose, missing or self-referential destination leaves work unowned.
   Check the code before recommending a correction. For work already delivered,
   identify the obsolete row. Otherwise recommend assigning unowned work to a
   live spec or completing what this spec owes. Never drop scope.
3. **Review.** Compare the latest review with the last related edit, including
   uncommitted changes. Check coverage, current file contents and outstanding
   findings by ID. For a recorded closure review use
   `./le spec review check spec <stem> file <path>` with each whole reviewable
   file; this checks only the current session's recorded artifact (hunk-pinned
   files are verified by `./le commit create`). If another session recorded the
   closure review, check the spec's Review Gate section or latest handoff
   instead of treating an absent local artifact as a missing review. A mention
   in a commit message cannot prove a clean review. Recommend fixing an open
   finding first, otherwise `/ze-review` or `/ze-review-spec` as needed.
4. **Implementation commit.** Check the recorded results of the scoped package
   and functional tests against the current change. Recommend `/ze-verify` if
   proof is missing. Confirm the commit includes the code, tests, documentation
   and completed spec. If closure still needs that commit, recommend `/ze-close`.
5. **Closure commit.** Confirm the separate removal of the completed spec in
   history. A move or an untracked deletion is insufficient. Recommend finishing
   the removal through `/ze-close` if outstanding. If both commits landed,
   report completion and suggest `/ze-spec` for the next task.

## Project

Use `./le spec status report` for the inventory and category counts. Show the
claim or "none", branch, uncommitted file count and key files, and the last
five commits. Report `./le spec wip report` against the cap and name the three
stalest specs in flight. Check `tmp/ze-verify.log` if present. Give its age and
recorded outcome or failure count. Missing, incomplete or old results do not
establish current failures or success. Never start a verification to refresh it.

Summarize open specs by bucket, priority, status and update date. Separate
dependencies from priority. Show release fixes first, then validation and
delivery with their prerequisites. Use counts and list the exceptions.

List only applicable attention items in this order, with a suggested action:

1. Specs marked done or listed by `./le spec status closure list`: `/ze-close`.
2. Over the work-in-progress cap: finish the oldest eligible work before starting more.
3. Recorded failures still relevant to this revision: `/ze-debug`.
4. Uncommitted work on an active spec: `/ze-verify` before `/ze-commit`.
5. Skeleton or design specs: `/ze-spec` for design and approval.
6. Blocked specs: name the dependency to check.
7. A selected spec's unfinished work has no owner in the inventory: identify the missing destination.
8. No claim but work available: `/ze-spec` to resume a spec.

If nothing needs attention, say "Nothing pending."
