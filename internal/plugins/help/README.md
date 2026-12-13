# Help Plugin (`internal/plugins/help`)

Owns the `help command` (command catalog) and `help ai` (agent reference) local-data commands and their daemon-served YANG paths (`show command catalog`, `show command reference`), built dynamically from the binary's command and YANG registries. Does not own the command registry itself (`internal/component/command/`) or the MCP server (`internal/component/mcp/`).

## Primary design document (read first)

- `docs/architecture/api/commands.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and local-data command contracts |
| `ai/doors/commands-cli.md` | Offline command registration, help rendering, and pipe rules |
| `docs/architecture/cli/output-and-pipes.md` | Structured data envelopes, text renderers, and pipe filters |
| `docs/architecture/cli/command-verbs.md` | Verb taxonomy reflected in the command catalog |
| `docs/architecture/mcp/overview.md` | How AI agents discover commands alongside `help ai` |
| `docs/features/ai-first.md` | Operator and AI introspection contract for `help command` and `help ai` |
| `ai/rules/cli.md` | Command grammar, help descriptions, and flag rules |

## Packages here

- `.` -- `help command` and `help ai` local-data handlers, text renderers, and dual offline/daemon command registration (`help_command.go`, `help_ai.go`, `register.go`; wired via `cmd/ze/ze_core_dispatch.go`).
- `yang` -- Embedded compiled YANG command schema (`ze-help-cmd.yang`) declaring `show command catalog` and `show command reference`.
