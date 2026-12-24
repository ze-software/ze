---
kind: note
level:
stage:
rationale: ai/rationale/testing.md
---
**Make discrimination proofs real and keep applied cuts out of commits.**
- **Defeat stale caches on exec-reached producers:** `go test` caches based on files the test binary opened, so mutating a producer reached through `exec`, a compiler, or an interpreter produces a silent cached `ok` (no duration). Use `-count=1` for exec-reached producers (not blindly everywhere); `.ci`/`.et`/`.wb`/Docker have no Go result cache.
- **Verify the mutation applied** (non-empty diff or grep for the mutated text) before trusting a run — an unapplied patch looks identical to a passing proof (`plan/learned/012-fix-the-question-not-the-site.md`). Report new branch coverage from `-covermode=count`.
- **Keep markers distinct and restore safely:** mark temporary product-code cuts with `// MUTATION-APPLIED` (never committed; grep including `_test.go` after interrupting any agent mid-proof), and permanent test notes with `// MUTATION:`. Restore from a pristine saved copy — never destructive `git checkout --`, `git restore`, or `git stash`.
