# Spec: profile-guided-release-build

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | tooling |
| Priority | P3 |
| Subsystem | bgp |
| Release reason | An optimization with no measured gain yet. Thomas parked it for later on 2026-12-30. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-30 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Find out whether a profile-guided build makes Ze faster under BGP load, and ship
one if it does.

The Go compiler reads a CPU profile and uses it to inline and devirtualize the
calls that are hot in practice. It reads a file named `default.pgo` in the main
package with no build flag, so for Ze the file goes in `cmd/ze`. On 2026-12-30
the tree held no such file and no build passed a profile.

The idea came from a review of the Blood language repository, whose macOS
release job trains its compiler on a real workload and rebuilds it with the
profile.

Constraints known today:

- The figures come from Thomas's Mac, on a quiet machine, with the two builds
  measured in alternation (`docs/guide/benchmarking.md`, "Before you report a
  number"). `./le perf run` needs a baseline first: on 2026-12-30
  `test/perf/history/ze.ndjson` held one run.
- The profile has to come from a workload an operator would recognize. A profile
  of one benchmark can slow every other path.
- Release builds are byte-identical across hosts
  (`docs/architecture/appliance/release-build.md`). A committed profile is one
  more build input, so that proof has to be repeated with it.
- `internal/le/go/staticcheck/judge.go` loads packages with `-pgo=off`. Check
  whether any other build or check in `internal/le` has to say which it wants.
- A profile goes stale as the code moves. The design says who refreshes it, and
  what tells them to.

Drop the idea if the gain is not larger than the spread between runs of one
build.
