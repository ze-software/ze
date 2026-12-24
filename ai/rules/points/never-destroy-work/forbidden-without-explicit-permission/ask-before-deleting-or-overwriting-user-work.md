---
kind: directive
level: MUST NOT
stage:
---
**These operations MUST NOT run without explicit permission:**
- `rm <path>` on any user-visible file (not untracked trash or your own unused temporary artifacts).
- `git restore`, `git reset --hard`, or `git clean -f` (forbidden outright by `ai/rules/git-safety.md`).
- Overwriting an existing file in a way that drops user edits, or truncating logs/state/artifacts another session might inspect.
