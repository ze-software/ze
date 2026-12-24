# Never Destroy Uncommitted Work

**When:** before deleting, reverting, or overwriting any file holding uncommitted or user-visible work
**Severity:** blocking

## Directives

**Uncommitted edits are work the user paid for, so a broken tree is better than lost work.** Never delete, revert, or overwrite them to clear lint, fix a refusal, or "start fresh"—even edits you wrote this turn. Generated build artifacts, caches, and your own unused session scratch/commit scripts (plus completed `plan/handover/` files via `./le commit create ... remove`) are disposable; for anything else, ask permission rather than leaving an unwanted file behind.

## Forbidden Without Explicit Permission

**These operations MUST NOT run without explicit permission:**
- `rm <path>` on any user-visible file (not untracked trash or your own unused temporary artifacts).
- `git restore`, `git reset --hard`, or `git clean -f` (forbidden outright by `ai/rules/git-safety.md`).
- Overwriting an existing file in a way that drops user edits, or truncating logs/state/artifacts another session might inspect.
