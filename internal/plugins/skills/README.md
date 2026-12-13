# Agent Skills CLI Plugin (`internal/plugins/skills`)

Owns the `show skills`, `show skill`, `create agent skill`, `show agent skill`, `delete agent skill`, and `show agent context` commands, their embedded Markdown skill bundles (`data/`), local harness installation/context helpers, and YANG command schema (`ze-skills-cmd`). Does not own the live-registry AI reference (`internal/component/aihelp`) or the MCP server (`internal/component/mcp`).

## Primary design document (read first)

- `docs/architecture/api/commands.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Single command registry, local-data vs plain local + builtin RPC rules, and error contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, command ownership, and command-contract gates |
| `docs/features/ai-first.md` | Design goals for bundled agent skills, harness integration, and AI-first workflows |
| `docs/architecture/cli/command-verbs.md` | Command verb hierarchy and pipe-operation (`\| limit name`, `\| recursive`) semantics |
| `docs/architecture/command-ownership.md` | Command self-containment and removal-test requirements |
| `docs/architecture/mcp/overview.md` | How agent harnesses combine bundled skills with Ze's MCP surface |
| `docs/guide/ai-agent.md` | Operator workflow for installing skills and inspecting agent context |
| `ai/patterns/cli-command.md` | Registration pattern for local-data commands and builtin RPCs |
| `ai/rules/cli.md` | Output data contracts, JSON keys, and operator-facing refusals |

## Packages here

- `.` -- Embedded skill bundle loader (`data/`), `show skills` / `show skill` local-data handlers, agent skill/context commands, harness hook helpers, and command/RPC registration.
- `yang` -- Embeds and registers the compiled `ze-skills-cmd` YANG command schema module.
