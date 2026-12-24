---
kind: note
level:
stage:
---
**Catch semantic weakenings the structural hook misses.** `writeWeakening` checks function and assertion counts, so in-place expected-value edits (`Equal(t, 1, x)` to `Equal(t, 2, x)`) and repurposing an existing test for new behavior slip straight through. New behavior gets a new test case so the old behavior stays proven.

Every approved weakening goes through an independent `ze-test-judge` agent — never the author, never escalated to Thomas — recorded before the edit with `./le test weakened approve unit <package>.<TestName> reason "<verdict>"` (one row per test in `tmp/commit-weakening-approved-<session>.md`, carried as a `Weakening-approved:` commit trailer and consumed on land; an `RFC-approved:` row for the unit also suffices). Details: `docs/contributing/testing.md`, `docs/architecture/testing/test-health.md`.
