# Quality Standards

**When:** before presenting any work as complete
**Severity:** blocking

## Before You Present Work As Complete

**MUST fix lint issues your change introduces and re-run the linter on the fixed packages before claiming work complete; pre-existing or unrelated lint reds do not block a pre-release commit (`ai/rules/pre-release.md`), and linters MUST NOT be disabled.** Only exclusions: `fieldalignment` (govet), test-file exclusions for `dupl`, `goconst`, `prealloc` and `gosec`.

**Back every done-claim with the focused check run once and pasted.** Never run `./le verify worktree` or any `./le verify` command (GitHub CI verifies pushed commits, and Thomas runs verify when he chooses; `ai/META-DECISIONS.md`). Name any remaining pre-existing red with its one-line reason (`ai/rules/pre-release.md`); reactor concurrency edits also owe `go test -race -count=20` via `./le job run` (`ai/rules/precommit-verify.md`).
