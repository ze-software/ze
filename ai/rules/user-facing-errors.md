# User-Facing Errors

**When:** adding or changing a message anyone sees: error, refusal, warning, log line, web UI notice, `ze doctor` report, `./le` diagnostic, API or gNMI error
**Severity:** blocking
**Related:** cli, writing, repo-maintenance

## Directives

- **Every error a user or an operator can see MUST say what went wrong in their terms, why it matters, and the exact next step or command that fixes it.** This binds every user interface Ze has, not the CLI alone: the CLI, the web UI, `ze doctor`, the logs, the `./le` tooling, and the API and gNMI error answers. The message MUST name what the reader typed, configured or installed, and MUST NOT name only the library or the call that failed. A bare exit code, an errno, a Go error chain, or a string internal to a tool (`exited 127`, `exec: "go": executable file not found in $PATH`) MUST NOT be the whole message: it MAY follow the explanation as evidence, never replace it. `./le arch error-inventory report` lists every place a message reaches a user and whether it names a fix; its statuses, its pre-rank and the writer table are in `docs/contributing/error-inventory.md`.

**Check host prerequisites up front and write plain, scannable messages.** Refuse missing host programs, kernel features, or policies before starting work rather than failing halfway; diagnose daemon dependencies in `ze doctor`. Order messages problem -> why it matters -> fix command on its own line in Simplified Technical English (`ai/rules/writing.md`). Use color sparingly (`docs/architecture/cli/color-system.md`), never as the sole carrier of meaning, and respect `slogutil.UseColor` (`NO_COLOR`, `TERM=dumb`, non-TTY writers, and JSON output).

**Build operator refusals with `internal/core/opererr`** (`plugin.OperatorErrorResponse` for daemon commands): problem, why it matters, and the exact fix command alone on the last line (for built-in peer-guard startup refusals lacking a modeled `selector` leaf, end with `fix: Contact your Ze maintainer for a corrected build.`). Add wrapping context only on the first line without repeating existing prefixes. Checked by `./le arch operator-error check` and `./le arch error-wrap check` (`docs/architecture/cli/error-surface.md`, `docs/contributing/ze-go-style.md`).

**Tag every `Warn`/`Error` log and report-bus raise with a registered doctor `code`** (and raise transient problems on the report bus under that code). Reserve `code` strictly for doctor codes — put protocol/exit codes under another key — and log non-faults at `Info` or `Debug`. Checked by `./le arch doctor-coverage check` (`docs/architecture/doctor-and-health-checks.md`).
