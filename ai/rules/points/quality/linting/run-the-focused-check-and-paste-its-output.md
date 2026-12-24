---
kind: note
level:
stage:
---
**Back every done-claim with the focused check run once and pasted.** Never run `./le verify worktree` or any `./le verify` command (GitHub CI verifies pushed commits, and Thomas runs verify when he chooses; `ai/META-DECISIONS.md`). Name any remaining pre-existing red with its one-line reason (`ai/rules/pre-release.md`); reactor concurrency edits also owe `go test -race -count=20` via `./le job run` (`ai/rules/precommit-verify.md`).
