---
kind: directive
level: MUST NOT
stage:
excepted-by: git-safety/directives/pull-before-the-first-edit
---
**Branches MUST NOT be switched, created, deleted, renamed, or merged from a tool call** (except same-branch `git pull --rebase` when behind upstream). Keep history linear: ask the user to move branches or integrate worktree branches by rebase plus `--ff-only` (or cherry-pick), never a merge commit.
