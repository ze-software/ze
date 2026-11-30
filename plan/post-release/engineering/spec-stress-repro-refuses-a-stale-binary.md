# Spec: stress-repro-refuses-a-stale-binary

| Field | Value |
|-------|-------|
| Status | skeleton |
| Priority | P3 |
| Subsystem | evidence |
| Release reason | Release-independent stress repro refuses a stale binary work; historical findings do not establish a current product defect. |
| Scope | tooling |
| Depends | - |
| Updated | 2026-08-15 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

`internal/le/stressrepro/run.go` decides whether a suspected flake is real. When it
runs a binary older than the tree, its answer is not merely wrong, it is
CONFIDENTLY wrong in both directions: a fix under test looks "still
reproducing" because the run never contained it, and an unrelated failure
already fixed in the tree looks like a fresh reproduction.

`_bin_from_env` already documents that exact incident: the tool once hardcoded
`bin/ze`, and the repair made it honour `ZE_BIN` and a harness-path variable since retired. The FALLBACK
was left at `bin/ze`, and in this repository that path is stale by
construction, because `internal/le/session/actions.go` builds every canonical binary into a
per-session directory and the functional make targets run against an isolated
pair under `tmp/`. So the trap the repair described is still reachable by the
one route people take: invoking the tool without exporting the variables.

`ensure_binaries` checks only that the files EXIST.

Measured on 2026-08-15: an invocation without `ZE_BIN` set reported `***
REPRODUCED on invocation 1 ***` for `forward-overflow-two-tier`. The capture
showed `unknown field in peer: attach`, a config grammar the working tree
parses and the day-old `bin/ze` did not. Nothing about the suspected flake was
exercised. The same run with the session binaries exported was needed to get
any answer at all.

## Acceptance Criteria

| ID | Criterion |
|----|-----------|
| AC-1 | `ensure_binaries` refuses a binary older than the newest source file it would exercise, or built with a tag set other than the one the run needs (`go version -m` names it), and names the build command instead of running |
| AC-2 | The refusal states WHICH binary is stale and by how much, so the reader is not left comparing timestamps by hand |
| AC-3 | A run whose binaries are current is unaffected: no new output, no new failure mode |
| AC-4 | The check is driven from the tool's entry point in a test, not from the helper alone (`ai/rules/evidence.md`) |
| AC-5 | The fallback path is reconsidered: either default to the session directory that `internal/le/session/actions.go` owns, or refuse to guess and require the variables |

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| stale-artifact-reused.md | 2026-10-08 | stress-repro over `bgp parse --draft`, inner `buildZe` (`internal/test/cli/cmd_bgp.go`) |
| stale-artifact-reused.md | 2026-09-08 | `bin/ze`, the canonical binary every functional suite and `./le stress-repro` reuse |

Both rows moved here from `spec-snapshot-builds-and-built-commits` on 2026-11-30. The 2026-10-08 row is this spec's subject: a stress-repro run passed a `.ci` the direct suite run failed, and the driven ze lacked the tree. The 2026-09-08 row's Fix cell already named this spec as the owner: a `bin/ze` another session built with `ze_core` alone failed a `.ci` with a config grammar BGP provides, which AC-1 now refuses by its tag set. The functional runs' own build of their binaries is `spec-snapshot-builds-and-built-commits` AC-1, and the root `ze` launcher's `bin/ze` its AC-12.

## Notes

Related in kind, not in code: `ai/rules/commands.md` documents the same
false-red class for a bare `go test` (drops feature tags) and for launching the
runner binary directly. This is that class in the one tool whose output is a
verdict about whether a defect exists.
