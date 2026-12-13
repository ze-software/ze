# Shell Completion (internal/plugins/completion)

Owns the `ze completion` subcommand generating bash, zsh, fish, and nushell completion scripts, offline YANG/flag/root-command word completion (`ze completion words`), dynamic BGP peer selector completion over SSH (`peers.go`), and shared shell completion installation helpers (`script`). Does not own interactive SSH, TUI, or web Tab completion (`internal/component/cli`, `internal/component/command`, `internal/component/plugin/server`).

## Primary design document (read first)

- `docs/architecture/cli/command-completion.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Single-schema, single-command-registry, and registration-over-enumeration contracts |
| `ai/doors/commands-cli.md` | Command registration, completion paths, and CLI grammar rules |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement and CLI root conventions |
| `docs/architecture/cli/plugin-modes.md` | Offline flag completion and plugin execution mode flags |
| `docs/architecture/api/commands.md` | Command verb taxonomy, root inventory, and pipe operations |
| `docs/contributing/running-commands.md` | Shared shell completion installation path used by `ze` and `le` |
| `docs/guide/command-reference.md` | Operator-facing `ze completion` subcommands and shell setup |
| `ai/rules/cli.md` | CLI command grammar, exit codes, and non-TTY output rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | `ze completion` root command, bash/zsh/fish/nushell script generators, registry-derived root and flag word completion, and dynamic SSH peer selector completion |
| `script` | Shared shell completion script installation helpers used across Ze programs |
