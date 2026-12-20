---
spec: container-5-shell
topic: CLI
feature: containers
---

## Before

Operators could inspect container state and logs, but had no built-in way to
open a shell or run a one-off command inside a running container over Ze's SSH,
CLI, gRPC, REST, MCP, or web surfaces. External plugins also had no interactive
session protocol for commands that carry live input, terminal resizing, signals,
and ordered output.

## After

Operators can open an interactive or piped session into a running container
over SSH exec, the interactive CLI (with terminal release and restore), or a
bidirectional gRPC stream, with idle and absolute session timeouts and close
notices when a session ends for a server-initiated reason such as a timeout,
container stop, daemon stop, or plugin exit. One-shot surfaces (REST, MCP, web
admin, web terminal, shell, and piped CLI commands) run a bounded command with
optional input, a 1 to 600 second timeout, a 1 MiB limit per output stream, and
a JSON result carrying `exit-status` or `signal`, `stdout`, `stderr`,
`truncated`, `timed-out`, and `duration`.

Container shell sessions emit five metrics for open sessions, started sessions,
ended sessions by reason, and input and output bytes. External plugins can
declare interactive commands with `interactive-one-shot: bounded` and serve
them over the seven interactive session RPCs, with automatic teardown if the
plugin exits mid-session.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
