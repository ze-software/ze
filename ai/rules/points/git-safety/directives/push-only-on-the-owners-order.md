---
kind: directive
level: MUST NOT
stage:
rationale: ai/rationale/git-safety.md
---
**A push MUST be ordered by the owner and run through `./le commit push "<owner authorisation>"`.** Bare `git push`, `--force`, and `-f` MUST NOT be run; worktree agents never push.
