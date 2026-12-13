# Signal and Status CLI Plugin (`internal/plugins/signal`)

Owns the `ze signal` and `ze status` root CLI commands: sending daemon control signals over SSH (`reload`, `full-reload`, `restart`, `shutdown`) and checking daemon reachability by dialing the resolved SSH listener address. Does not own daemon-side signal handling (`internal/component/bgp/reactor/signal.go`, `cmd/ze/hub/`) or SSH client configuration (`internal/component/cli/sshclient`).

## Primary design document (read first)

- `docs/architecture/behavior/signals.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, CLI surface, and user-facing error contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries and root command registration |
| `docs/architecture/api/commands.md` | Root CLI command registration and dispatch conventions |
| `docs/architecture/cli/command-verbs.md` | Top-level CLI verb classification and exit-code expectations |
| `docs/guide/operations.md` | Operator workflow for signaling and checking daemon status |
| `ai/rules/cli.md` | CLI flags, exit codes, help text, and error-message contracts |
| `ai/patterns/cli-command.md` | Root command registration and layout pattern |

## Packages here

- `.` -- `ze signal` and `ze status` CLI implementations, SSH dial/dispatch logic, exit codes, and root command registry registration.
