---
name: ze-progress
description: Find where the claimed spec stands in its lifecycle (implementation, review, closure) and name the single next action. Use when asked what to do next on a spec.
---

# Progress

Check the claimed spec in order. Stop at the first unmet stage and recommend
one action. Stay read-only, even when the action is to correct the spec.
Use `/ze-catch-up` for a short briefing or `/ze-debrief` for a session inventory.

Run `./le spec current`. With no claim, say so, recommend `/ze-spec` and stop.
Find the actual path in `./le spec status report`. Read the spec and latest
handoff from `./le spec state latest spec <stem>`. Check `git status`,
`git log --oneline -20` and the history of the spec and its affected files.
Identify the latest related commit and any later edits in the shared checkout.

## Find the first unmet stage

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
   `./le spec review check spec <stem> file <path>` with each reviewable file.
   A mention in a commit message cannot prove a clean review. Recommend fixing
   an open finding first, otherwise `/ze-review` or `/ze-review-spec` as needed.
4. **Implementation commit.** Check the recorded results of the scoped package
   and functional tests against the current change. Recommend `/ze-verify` if
   proof is missing. Confirm the commit includes the code, tests, documentation
   and completed spec. If closure still needs that commit, recommend `/ze-close`.
5. **Closure commit.** Confirm the separate removal of the completed spec in
   history. A move or an untracked deletion is insufficient. Recommend finishing
   the removal through `/ze-close` if outstanding. Only then report completion.

## Report

Give the spec and its recorded status, the last relevant commit, the stage
reached and the evidence. Summarize counts and list exceptions, including
missing proof, open findings or a status that disagrees with the tree. Do not
report later stages as checked. End with one next action and its reason. When
both commits landed, suggest `/ze-spec` for the next task.
