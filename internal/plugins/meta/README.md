# Command Meta Plugin (internal/plugins/meta)

Provides daemon command introspection, help discovery, event-stream monitoring, and plugin-configuration query handlers along with the command-meta and command-monitor YANG schemas. Does not own the central command registry or dispatcher (`internal/component/command/`).

## Primary design document (read first)

`docs/architecture/api/commands.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | One command registry across CLI, SSH, Web, REST, gRPC, and MCP |
| `ai/doors/system-plugins.md` | Command-only plugin shape, ownership rules, and gates |
| `docs/architecture/command-ownership.md` | Command YANG and handler ownership boundaries |
| `docs/architecture/cli/output-and-pipes.md` | Pipe alias publication and output formatting contracts |
| `docs/architecture/plugin/plugin-system.md` | Plugin configuration and runtime inspection contracts |
| `ai/rules/cli.md` | CLI command contract, JSON envelopes, and agent-facing output |
| `ai/rules/plugins.md` | Registration and self-containment rules |

## Packages here

- `cmd` -- Command discovery, help introspection, event-monitor, and plugin-configuration command handlers and registration.
- `yang` -- Embedded compiled YANG schemas (`ze-command-meta-cmd.yang`, `ze-command-monitor-cmd.yang`) for command metadata and monitoring.
