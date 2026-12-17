---
name: ze-catch-up
description: Use for “catch me up” or when returning to a task. Give a read-only briefing on why it matters, what changed, what remains and one next action. Accepts a spec name or path.
---

# Catch up on one task

Read only. Do not claim a spec, run tests, edit files, change branches, clean up
resources or start the next action. A handoff tells you where to look.

1. Use the spec named in `$ARGUMENTS` if given. Otherwise use `./le spec current`
   or, with no claim, the task in this conversation. For a spec, resolve its
   exact path with `./le spec status report`. Read its Task, acceptance criteria,
   blockers, review and unfinished work, then read the file named by
   `./le spec state latest spec <stem>` if present. Use the filename without `.md`.
   If the spec disappeared, check its history for a move or closure. Never
   substitute another claim. If several tasks fit, ask which one and stop.
   With no task or claim, say so, suggest `/ze-status` and stop.
2. Check the original request and later corrections against today's checkout.
   Compare the handoff with relevant commits, `git status --short` and
   `git diff HEAD` scoped to the task. Include relevant untracked files.
   Other sessions share this tree. Attribute only work you can tie to the task.
3. Check whether the problem still exists. Read the relevant page and the
   code that produces the behavior. If another change solved it or invalidated
   the approach, explain what changed. Distinguish recorded results from proof
   for the current revision. Flag missing evidence and unresolved review IDs.
4. Give one next action that addresses the first blocker or missing proof.
   If the task is complete, say so.

Reply in four short lines. Skip the history of the work.

- **Goal:** What the user wanted and why it still matters.
- **Now:** What you can confirm, with the decisive evidence.
- **Remaining:** The blocker, unfinished work or uncertainty, or “none”.
- **Next:** Who does what next, or “nothing remains”.
