---
name: ze-debrief
description: Summarize where this session stands, covering the claimed spec and its acceptance criteria, session state, git changes and what is left. Use when asked where things stand.
---

# Debrief

Report this session only. Stay read-only and give no recommendation. Use
`/ze-catch-up` for a short briefing with a next action, `/ze-progress` for
the first unmet step of a spec, or `/ze-status` for the whole project.

1. Run `./le spec current`. For a claim, find its path in `./le spec status report`.
   Read the task, status, phase, dependencies, acceptance criteria and evidence.
   Read the latest entry in the file from `./le spec state latest spec <stem>`.
2. Check `git status`, `git diff --stat`, `git log --oneline -10` and this
   session's task list if available. Separate this task from concurrent work.
   With neither a claim nor session state, say so and report only git state.
3. Check each **Work Not Done** destination on disk. Flag missing owners.
   Check the conversation for skipped cases, tests, postponed work and scope
   cuts that the table missed. Include any open review IDs.

Give the spec, branch and goal, then these headings. Use “none” for empty sections.

- **Done:** Relevant commits, completed phases and criteria with evidence out of the total.
- **In progress:** Active tasks and the size and key files of uncommitted work.
- **Remaining:** Unfinished criteria, phases and blockers.
- **Work not done:** Each item and the spec responsible for it.
- **Skipped this session:** Anything omitted from that table.
