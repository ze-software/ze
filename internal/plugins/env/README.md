# Environment Inspection Plugin (`internal/plugins/env`)

Owns the offline `ze env` root command and the `show env list`, `show env get`, and `show env registered` local-data commands that inspect effective Ze environment variables and their registry metadata, together with the command YANG schema. Does not own environment variable registration or lookup (`internal/core/env/`, `internal/core/envcatalog/`).

## Primary design document (read first)

- `docs/architecture/config/environment.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and local-data command contracts |
| `ai/doors/commands-cli.md` | CLI command registration, pipe rendering, and offline command rules |
| `docs/architecture/config/environment-block.md` | Config-file `environment {}` block precedence and interaction with env vars |
| `docs/architecture/api/commands.md` | Local-data commands (`MustRegisterLocalData`) served by both CLI and daemon |
| `docs/architecture/command-ownership.md` | Keeping command schemas and handlers owned by the plugin |
| `ai/rules/config.md` | `env.MustRegister` and environment variable naming rules |
| `ai/rules/cli.md` | CLI command grammar, exit codes, and pipe output contracts |

## Packages here

- `.` -- Offline `ze env` root command (`list`, `get`, `registered`) and `show env` local-data handlers (`env.go`, `env_data.go`, `register.go`).
- `yang` -- Embedded compiled YANG command schema (`ze-env-cmd.yang`) for `show env` commands.
