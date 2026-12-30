# test/health

Committed artifacts behind `docs/features/test-health.md`, the generated page that
reports whether a regression would actually be caught.

The three data files are produced by `internal/le/test/health/actions.go` (this README
is hand-written). Do not hand-edit the data; edit the collectors instead.

| File | What it is | Written by |
|------|-----------|-----------|
| `latest.json` | Every metric, with each ratio's numerator and denominator | `./le test health update` |
| `history.ndjson` | Append-only KPI series, one row per recorded sample | `./le test health record` |
| `sensitivity-baseline.json` | Ratchet floors for the assert-nothing, loop-only, tag-orphan and unexplained-sleep counts (lower is better; ratchets DOWN) | `./le test health update` (tightens only) |
| `quality-baseline.json` | Locked-in best for the higher-is-better ratios (proof density, mutation kill, negative-test share); a metric warns only when it drops below its best, so the attention table shows regressions, not a permanent gap to an arbitrary target. Ratchets UP | `./le test health update` |

## What is gated, and what is only published

`./le test health check` compares the STRUCTURAL facts recorded in
`latest.json` against the tree: which test files no `go test` target can build,
which enrolled RFCs have no test pair, and every metric's status. Each of those
changing is an event worth stopping a commit for. A status flipping to `unknown`
in particular means a collector stopped measuring, and sensor rot is the failure
this whole report exists to make visible.

The volume counters are published, not gated. Byte-comparing the whole report
charged a regenerate-and-commit to roughly 60% of commits, because every added
test moves a denominator, and a check that fires that often for cosmetic reasons
gets routed around instead of read. The counters are refreshed by
`./le repo update` and may lag the tree by a few tests; the page says so.

**The ratchets do not depend on any of this.** `./le test sensitivity check`
enforces them from the tree itself, reading only `sensitivity-baseline.json`, at
stage 10 of `./le verify current`. Report staleness cannot weaken them.

## Why the report is reproducible

Which files are counted comes from git's index, and the Markdown embeds no
wall-clock value and no host path, so an untracked scratch test does not move the
published numbers and regenerating at the same commit with a clean tree
reproduces the page byte for byte.

Two limits worth stating plainly, because the earlier wording overclaimed: file
CONTENTS are read from the working tree, so an uncommitted edit to a tracked test
does move the counts; and `git ls-files` reads the INDEX, so `git add` of a new
test moves them before any commit. Regenerate after staging.

The ratchet deliberately differs: `./le test sensitivity check` scans the WORKING
TREE, so an inert test is caught by the verify run before its commit rather than
by the next, unrelated one. The two populations therefore differ by whatever is
currently uncommitted, which is intended. That is what
lets `./le test health check` gate the committed page for staleness.

Staleness gating is not how every generated file in this repository is handled,
and the difference is whether the file is TRACKED. The four data files here and
`docs/features/test-health.md` are committed records, so a gate compares them
against the tree.

The other family is DERIVED, and `internal/le/derived` holds the list: each
member registers itself there, `ai/RFC-REQUIREMENTS.md` from
`internal/le/rfc/register.go` among them. None of them is tracked, a write to
one of their inputs removes them, and a shell command naming one rebuilds it
before that command runs. A file nobody commits cannot be stale, so a derived
artifact carries no freshness gate at all. It also removes the
sensor-rot failure, where a collector broke weeks ago and the page still shows
its last green.

The consequence: a metric that needs a live test run cannot go straight onto the
page. `--record` appends it to `history.ndjson` (committed), and the page renders
trends from there. `internal/le/test/mutation/actions.go` established the same pattern
for mutation scores.

## The ratchets

`sensitivity-baseline.json` holds floors, not facts. `./le test sensitivity check`
(stage 10 of `./le verify current`, both modes) fails when a count rises above its floor
and names every offending file.

`./le test health update` only ever *lowers* a floor. Writing a higher one would let a
regression be laundered into the baseline by running the generator, so the floor
falls when the debt is paid and never rises. This follows `test/.ci-sleep-baseline`.

To resolve a failure, fix the test. To record that a test genuinely has no runtime
assertion (a must-not-panic smoke test, where the oracle is the absence of a
panic), annotate it:

```go
// test-asserts-nothing: the oracle is the absence of a panic
func TestCloseWithNoBundle(t *testing.T) { ... }
```

A loop-only test needs a check that the answer is not empty before its loop. An
unexplained sleep needs a wait for its condition, a synctest bubble, or the
reason:

```go
// sleep(timer): the retry interval under test, set by retryEvery
time.Sleep(retryEvery)
```

## Commands

| Command | Does |
|---------|------|
| `./le test health update` | Regenerate the page, `latest.json`, and the baseline |
| `./le test health check` | Fail if the committed page is stale (runs inside `./le repo check generated`) |
| `./le test health record` | Append one KPI sample, then regenerate the page |
| `./le test sensitivity check` | Enforce the ratchets (runs inside `./le verify current`) |
| `./le test sensitivity report` | Human-readable list of every finding |

The native site builder under `internal/le/site` publishes the same data
at `quality/health/` and computes nothing of its own.
