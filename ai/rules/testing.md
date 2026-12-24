# Testing

**When:** writing, changing, or deleting any test, before writing implementation code for new behavior, or changing plugin supervision, config reload or daemon stop
**Severity:** blocking
**Related:** completion, platform-linux, rfc-compliance

## Directives

- **A test MUST exist and fail before the code that satisfies it is written.** A test that passes immediately proves nothing until strengthened.
- **Acceptance criteria MUST name positive observable behavior and any permitted survivors with their reason** (checked by `ze-spec` design judgment; absence-only assertions pass when every input is dropped).
- **A red test means the code is wrong.** You MUST NOT weaken, skip, retarget, or delete `*_test.go`, `.ci`, or `.et` content without prior approval from an independent `ze-test-judge` agent.
- **Unit tests alone MUST NOT claim a user-facing change done:** pair them with a `.ci` or `.et` exercising the operator entry point (`docs/functional-tests.md`).
- **Platform-limited tests MUST use `//go:build linux` or `t.Skip` with a reason, never a widened assertion accepting both outcomes.**

**Keep tests isolated, small, single-sourced, and replayable.**
- **Draft `.ci` tests in `test/draft/<suite>/`, never edit live `test/<suite>/` in place.** Other sessions run the live tree constantly and cannot separate half-written tests from real regressions. Always finish by promoting or deleting the draft, since `test/draft/` is gitignored and proves nothing (`docs/functional-tests.md`, "Writing a Test: Draft First").
- **One question per test, via the cheapest route that decides it** (unit test, then `.ci`, then lab). Keep a sequence (reload, lifecycle, CLI-to-wire) as one test; give new behavior a new test instead of appending to an existing one. Move every assertion when splitting, sending any flagged split to `ze-test-judge` (`./le test cost report` ranks heavy tests for triage, never as a verdict).
- **Read the single declaration of runner, harness, or lab rules** — never copy placeholder expansion, lab-wide settings, or fixture classifications into a second test file where they drift silently.
- **Replay interop checker changes over committed `testdata/` recordings (`interoplab.ReplayScenario`)** instead of relying only on Docker lab reruns (`docs/architecture/testing/interop.md`). Review recordings like fixtures: environment variable names only, zero secrets.

## Fix Code, Not Tests

- **On a failing test, show the observed failure, trace it to the producing code, fix the code, and rerun that test.** Golden files, fixtures, expected outputs, and `.ci` expectations are test data and MUST NOT be edited to turn red green without `ze-test-judge` approval.
- **When a test itself is wrong, state its exact defect before editing** (that explanation feeds `ze-test-judge` rather than replacing it), and report test maintenance separately from product fixes.

**Catch semantic weakenings the structural hook misses.** `writeWeakening` checks function and assertion counts, so in-place expected-value edits (`Equal(t, 1, x)` to `Equal(t, 2, x)`) and repurposing an existing test for new behavior slip straight through. New behavior gets a new test case so the old behavior stays proven.

Every approved weakening goes through an independent `ze-test-judge` agent — never the author, never escalated to Thomas — recorded before the edit with `./le test weakened approve unit <package>.<TestName> reason "<verdict>"` (one row per test in `tmp/commit-weakening-approved-<session>.md`, carried as a `Weakening-approved:` commit trailer and consumed on land; an `RFC-approved:` row for the unit also suffices). Details: `docs/contributing/testing.md`, `docs/architecture/testing/test-health.md`.

## The Affected Population Is Not the Edited Population

**The affected population is not the edited population.** New tests match the new contract and pass by construction; the tests written against the old contract live outside `git diff --name-status` and are what catch regressions. Derive and run them before claiming done:
- **Search both old and new payload keys** — searching only removed keys misses branches that already read the newly added key for a different producer.
- **For wire changes, census real producer/consumer sites** (including unchanged and non-Go carriers), citing search scope, terms, and a known control; source-read digests prove freshness, not coverage.
- **Re-validate every repository user** of a changed default, refusal, enforcement, or output format: run `TestRepositoryConfigsValidate` (`internal/component/config/cli/validate_corpus_test.go`) when config validation tightens, and search/run affected `.ci` tests, fixtures, benchmarks, `needs-linux` suites, interop checkers, pinned digests, and docs.

## Lifecycle Regressions

**Lifecycle changes cover every reachable row below.** Changes to plugin start-up, supervision, failure handling, config reload, or daemon stop verify each reachable scenario by asserting the outcome its linked page declares (plugin state, operator warning/refusal, whether the daemon stays up — not merely "still running"). Prove each through a `.ci` test (or a named Go seam when a `.ci` cannot reliably reproduce the interleaving), in both internal and external modes where a plugin supports both, and list unreachable rows in the spec with reasons so nothing reads as forgotten.

Each row names where the expected outcome is declared, never the outcome itself, so the page stays its only statement.

| Scenario | Where the expected outcome is declared |
|----------|----------------------------------------|
| A plugin's process ends after it declared, once for each `failure-policy` value (`restart`, `ignore`, `fatal`) | `docs/architecture/api/process-protocol.md`, "Failure-Policy Declaration" |
| A plugin fails a startup stage after it declared | `docs/architecture/api/process-protocol.md`, "Failure-Policy Declaration" |
| A restarting plugin passes its restart bound, within the window and over the daemon's life | `docs/architecture/api/process-protocol.md`, "A restart is bounded" |
| The operator's `respawn` leaf disagrees with the declaration (`false` on a `restart` plugin, `true` on one that declared it must not restart) | `docs/architecture/api/process-protocol.md`, "The `respawn` leaf" |
| A plugin exits during the stop drain or during teardown | `docs/architecture/api/process-protocol.md`, "A stop ends every restart" |
| A signal arrives during the stop: in the config fence, in the drain, and after teardown began | `docs/architecture/hub-architecture.md`, "A signal during the stop follows one table" |
| A reload or commit arrives after shutdown began | `docs/architecture/hub-architecture.md`, "A commit that reaches the gate after shutdown began" |
| A plugin crashes during verify, crashes during apply, misses its deadline, or reports `broken` | `docs/architecture/config/transaction-protocol.md`, "Failure Modes" |
| A reload's context ends during a plugin's startup handshake, or a sibling fails while the plugin waits at the tier barrier | `docs/architecture/api/process-protocol.md`, "A failure during a reload means the plugin failed" |
| A plugin dispatches another plugin's command at startup | `docs/architecture/plugin/plugin-system.md`, "Startup phases and callbacks" |

## Proving a Test Discriminates

**Make discrimination proofs real and keep applied cuts out of commits.**
- **Defeat stale caches on exec-reached producers:** `go test` caches based on files the test binary opened, so mutating a producer reached through `exec`, a compiler, or an interpreter produces a silent cached `ok` (no duration). Use `-count=1` for exec-reached producers (not blindly everywhere); `.ci`/`.et`/`.wb`/Docker have no Go result cache.
- **Verify the mutation applied** (non-empty diff or grep for the mutated text) before trusting a run — an unapplied patch looks identical to a passing proof (`plan/learned/012-fix-the-question-not-the-site.md`). Report new branch coverage from `-covermode=count`.
- **Keep markers distinct and restore safely:** mark temporary product-code cuts with `// MUTATION-APPLIED` (never committed; grep including `_test.go` after interrupting any agent mid-proof), and permanent test notes with `// MUTATION:`. Restore from a pristine saved copy — never destructive `git checkout --`, `git restore`, or `git stash`.

## RFC-Tagged Tests

- **A test carrying an `RFC requirement: <id> <polarity>` tag MUST NOT be edited to match the code.** It backs a public claim in `docs/features/rfc-status.md` (`./le rfc check`). Fix the code instead.
- **Changes to an RFC-tagged test MUST get prior approval from an independent `ze-test-judge` agent** (checking only against the cited RFC text, never escalated to Thomas) recorded via `./le rfc approve unit <package>.<TestName> reason "<verdict>"` in `tmp/commit-rfc-approved-<session>.md` (carried as an `RFC-approved:` trailer and consumed on land).

**RFC-tagged test layout and accounting:**
- **Pair positive and negative exact-outcome tests** on every gated requirement (floors like `GreaterOrEqual(TreatAsWithdraw)` pass when code over-reacts with `SessionReset`).
- **Derived RFC artifacts stay untracked** (`ai/RFC-REQUIREMENTS.md`, `standards/rfc/requirements/`, `standards/rfc/enrolled.txt`, `standards/rfc/not-enrolled.txt`, `docs/features/rfc-status.md`); never regenerate or commit them after moving or editing tags. Carriers, evidence kinds, and derived tiers live in `docs/contributing/rfc-implementation-guide.md`.
- **`functional/verify` means "runs when the change set reaches that suite",** not "runs on every gating pass"; run the owning suite directly when you need that `.ci`'s evidence.
- **Name single-RFC test files `rfcNNNN_<topic>_test.go`** (or mark `// RFC naming: untagged -- <reason>` on its own line; multi-RFC files take any name claiming no absent RFC). Move misnamed files with `./le rfc move from <old> to <new>` so discrimination records and audit verdicts stay linked (`docs/contributing/rfc-conformance-gates.md`, "Test file names").

## CI Sleep Justification

- **Prefer deterministic waits over sleeps** (`fixture.Poll` around `fixture.Dispatch`, SDK readiness callbacks, contexts, `wait_until` / `dispatch_until`; observer peer-wait guards enforce this in `internal/test/fixture`).
- **Any remaining sleep MUST carry `// sleep(<kind>): <reason>` naming a checkable mechanism** (enforced by `./le doc wiring` and edit hooks; closed kinds and ratchet in `docs/architecture/testing/ci-format.md`).

## Temporary Files

- **A scratch file MUST go under this session's own directory, and the system `/tmp` MUST NOT be used.** `dir=$(./le session scratch ensure)` prints the `scratch/` subdirectory of `tmp/session/<YYYY-MM-DD>-<session-id>/`. A fixed name at the `tmp/` root names the same file for every session in the checkout. `bashScratch` and the Write/Edit scratch check in `internal/le/hookruntime` refuse that path.

## Native Test Actions

**Run focused tests through native actions and keep failure signals unambiguous.**
- **Run focused checks, not bare `go test`:** use `./le test unit pkg path <dir>/ [run <regex>] [vet]` or a component group (`./le test unit bgp`), which supply the repo cache, feature tags, and `-race`. For flags the short form omits (`-v`, `-count`, benchmarks), use `./le job run label unit-pkg quiet command go test -race -tags "$tags" <package>` with `$tags` from `docs/contributing/running-commands.md` (never `PKG=`, which belongs to `./le test fuzz`).
- **Use stable scenario or Go test names, never numeric ordinals** (renaming an earlier fixture silently renumbers positions; `docs/architecture/testing/runner-architecture.md`).
- **Name real `slog` subsystems in `ze.log.<subsystem>`** (dots, hyphens, and underscores normalize together; unknown keys silently leave WARN).
- **Reproduction and observers:** pass `any-failure` to `./le test stress-repro run` for non-crash assertion flakes, and rebuild the isolated daemon/runner via `./le test functional <suite>` before trusting a no-build repro after code edits (never loop `functional gating` or `./le verify worktree`). Compiled observers return an error (emitting `ZE-OBSERVER-FAIL`) rather than printing and returning `nil`; prefer asserting production log lines (`expect=stderr:pattern=...` + `reject=stderr:pattern=...`).

**The action or page in the row MUST be used; the obligation is derivable but the
name is not, and a hand-written second copy of it drifts.**

| Situation | Action or page |
|-----------|----------------|
| Which suite runs which format, and what each `test/<subdir>/` asserts | `docs/functional-tests.md` |
| `.ci` directives, sleep kinds, the sleep ratchet, the accept-only baseline | `docs/architecture/testing/ci-format.md` |
| Any change to `//go:build linux` code | `./le test qemu all` |
| Changes to nftables, FIB, or OSPF kernel programming | `./le test qemu netns suites firewall,policy,ospf,ospfv3` |
| Build tags, virtual substitutes, and native action wiring for Linux-only code | `ai/rules/platform-linux.md`, read in full first |
| A change to reactor lock or shared state (`session*.go`, `forward_pool*.go`, `peer.go`, a new goroutine there) | `./le job run label unit-pkg quiet command go test -race -count=20 -tags "$tags" ./internal/component/bgp/reactor/...` (with `$tags` from `docs/contributing/running-commands.md`), and paste the output as the evidence |
| A VPP backend's Apply pipeline | the `vppOps` seam and scripted `fakeOps` tests, never a running VPP daemon (`internal/plugins/traffic/vpp/apply_test.go`) |
| A suite or gate went red | the failing job's log from `./le test` or GitHub CI, then that group's focused rerun command and nothing wider |
| Whether the suite is healthy enough to claim it | `docs/features/test-health.md`, generated by `./le test health update` |
| Reproducing a load-dependent failure | `./le test stress-repro` against the suspected suite |
