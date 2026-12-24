---
kind: directive
level: MUST
stage:
---
**Never edit behind upstream: before a top-level session's first edit in each checkout, it MUST run `git fetch` and `git rev-list --count HEAD..@{u}`.** Zero proceeds even with a dirty tree; if behind, run `git pull --rebase --no-autostash` only on a clean tree, and stop and report if fetch fails, upstream is missing, or the tree is dirty/conflicted (never stash or switch branches). Subagents rely on their parent's check.
