# Log Command Plugin (internal/plugins/log)

Provides the YANG command schema and daemon command handlers for inspecting and adjusting runtime log levels (`show log`, `show log recent`, `set log level`), including per-plugin log ring inspection and command-owned `| limit` / `| first` pipe filtering. Does not own the core structured logging implementation or ring buffer (`internal/core/slogutil/`).

## Primary design document (read first)

`docs/architecture/diagnostics/production-diagnostics.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide command registry, multi-interface dispatch (CLI/SSH/Web/REST/gRPC/MCP), and process boundaries |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership rules, and gates |
| `docs/architecture/api/commands.md` | Command registration, YANG dispatch keys, and response shapes |
| `docs/architecture/command-ownership.md` | Plugin command ownership and removal-test invariants |
| `docs/architecture/cli/output-and-pipes.md` | Command-owned pipe operations (`| limit`, `| first`) |
| `docs/guide/logging.md` | Operator-facing logging and `show log recent` usage |
| `ai/rules/cli.md` | CLI command grammar, pipe rules, and error formats |
| `ai/rules/plugins.md` | Plugin registration and self-containment rules |

## Packages here

- `cmd` -- Command handlers and registrations for listing, setting, and querying runtime log levels and recent log rings.
- `yang` -- Embedded compiled YANG command schema (`ze-log-cmd.yang`) for log commands.
