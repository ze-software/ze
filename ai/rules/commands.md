# Running Commands

**When:** running any test, build, lint, or verification command from Bash, or writing a shell loop that forks or waits
**Severity:** blocking

## Directives

- **Run tests, builds, lint, and verification through their registered `./le` actions** (`docs/contributing/running-commands.md`). Bare `go test` omits Ze's build tags and bare `golangci-lint` inherits host defaults, producing phantom reds.
- **Polling loops MUST NOT be written**: background commands notify on exit. Where a poll is genuinely the only signal, wrap it in `timeout <seconds>`, wait at least 30 seconds between wakes, and stop as soon as its condition clears so it does not compete with tests for CPU.

**Read the test log for the test's own name—never trust exit code 0 alone.** An empty or all-skipped test selection answers `examined nothing` and exits 3 (`-h`/`help`/`--list` stay 0), and mistyped non-runner commands exit 2. Rebuild `le test` (not just `ze`) whenever a functional fixture changed, because fixture lookup runs in the runner's own binary.

- **`go test`, lint, and `le test` runners MUST NOT start raw from Bash** (heavy `./le` actions take their own slot; raw commands use `./le job run label <label> [quiet] command <argv...>`). Use `quiet` instead of manual redirects and greps so full logs stay intact in session scratch. One-off bypasses require `ZE_ADMIT_RAW="<reason>"` (main thread only).

- **Subagents read, review, and edit; they MUST NOT run tests, builds, `go vet`, lint, formatters, `./le job run`, `./le rfc record`, or generators.** They end their report with an `Owed commands` list (exact command, what it proves, expected result).
- **The main thread runs owed commands one CPU-heavy job at a time after checking `./le job report`** (slots, waiters, load, memory, and disk—low load alone can still OOM), sending non-blocking work to agents while slots are busy. Commit once scoped owed commands pass (`ai/META-DECISIONS.md`, "Ze is pre-release").

**Keep every subagent command under five minutes.** A subagent's prompt cache expires at five minutes, so a longer call forces a full-context rewrite on return.

- **Files under `plan/` or `ai/rules/` MUST NOT be written from Bash**—use the Write/Edit tool so native write checks run. Answer a false refusal with `ZE_ADMIT_GOVERNED_WRITE="<reason>"` rather than rewording; deliberate renames use `ZE_ADMIT_GOVERNED_WRITE="rename <old> to <new>"`.

**Shared binaries belong to every running session.** Never hardcode `bin/ze` (ask the owning `./le test` action for the session-private path), never delete `bin/builds/*` or edit `bin/le` (use `./le rollback` if a build is bad), and never refresh `./le` by hand—it follows HEAD automatically. To probe uncommitted edits to `internal/le/` or report on them, run `./le --name session <command>`.

**The shared Go build cache MUST NOT be emptied** (`go clean -cache`, `./le scratch clean all` while sessions run): it breaks peers' builds and forces tree-wide recompilation. Relieve disk with `./le scratch trim` then `./le scratch clean` (90-minute retention), and pass `-count=1` to bypass cached test results. **`gopls check` MUST NOT run routinely after edits**—each call loads the whole module at heavy CPU/RAM cost; rely on `gofmt`, `./le go style check path <file>`, and the scoped test run.

**First-party Go builds run with `CGO_ENABLED=0`**, never relying on host defaults. Only test-only `-race` runs enable CGO, and race binaries never ship or serve as build evidence.

## Pipes

**Expensive commands (`./le`, `go test`, `go build`, `golangci-lint`, `bin/ze*`) MUST NOT be piped through lossy filters (`head`, `tail`, `grep`, `awk`, `sed`, `cat`).** Losing one failure line forces a full rerun; `| tee <file>` is allowed because it keeps the whole log.

## Scratch

**Ad-hoc scratch MUST live under `$(./le session scratch ensure)`, never at the shared `tmp/` root**, where fixed names collide across sessions and nothing cleans them up.
