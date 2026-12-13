# AI Help Reference (internal/component/aihelp)

Owns assembly of Ze's machine-readable AI reference derived directly from live command, plugin, family, environment, and YANG schema registries, plus the program-neutral reference data model and renderers shared across `ze help ai` and `le help ai`. Does not own command dispatch (`internal/component/command`), the `help` CLI plugin (`internal/plugins/help`), or the MCP transport (`internal/component/mcp`).

## Primary design document (read first)

- `docs/architecture/api/commands.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Single-schema, single-command-registry, and registration-over-enumeration contracts |
| `ai/doors/hub-engine.md` | Covering coarse door for daemon startup wiring and host support components |
| `docs/architecture/cli/command-verbs.md` | Top-level CLI verb promises and classification surfaced in the reference |
| `docs/architecture/config/yang-config-design.md` | YANG schema introspection used to extract config services, leaves, and descriptions |
| `docs/architecture/mcp/overview.md` | How MCP's `ze_reference` tool consumes `aihelp.Build` |
| `docs/features/ai-first.md` | Design goals for Ze's single-source-of-truth AI reference |
| `docs/contributing/running-commands.md` | Shared `le help ai` reference contract backed by `aihelp/reference` |
| `ai/rules/cli.md` | Output data contracts, JSON keys, and help-text rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Assembles Ze's deterministic `Reference` snapshot (CLI commands, daemon RPCs, notifications, plugins, families, and config services) from live registries and YANG schemas |
| `reference` | Program-neutral reference types and Markdown/JSON renderers shared by `ze help ai` and `le help ai` |
