---
kind: directive
level: MUST NOT
stage:
excepted-by: git-safety/directives/pull-before-the-first-edit
---
**A branch MUST NOT be changed, created, deleted, renamed or integrated from a tool call, except for the same-branch `git pull --rebase` that "Never edit behind the upstream" requires of a branch behind its upstream, and for the new branch of the worktree an agent opens for work also tested on Thomas's other development machine (`ai/owner/machines.md`): stay on the branch you started on and ask the user to move it.** When the user integrates a worktree branch, history stays linear: the branch is rebased onto main in its worktree, then main is fast-forwarded to it with `git merge --ff-only <branch>` in the main checkout, which refuses while a file the branch changes has an uncommitted edit there. A few commits that apply cleanly MAY instead be cherry-picked onto main. A merge commit MUST NOT be made.
