# AI-First Design

## Meta

| Field | Value |
|-------|-------|
| Name | AI-First Design |
| Page | docs/features/ai-first.md |
| Kind | daemon |
| Subsystem | api-web |
| Scope | complete |
| Level | experimental |
| Components | internal/plugins/skills, internal/plugins/help |
| Real-path tests | test/ui/help-ai.ci, test/ui/help-ai-json.ci, test/ui/agent-skill-create-show.ci, test/ui/agent-skill-delete.ci, test/ui/agent-context.ci |
| Docs | docs/features/ai-first.md |
| Doc review | 2026-12-31: the harness table, the hook entries and the sections `ze help ai` draws match the description; the changes since the last review only add the MCP credential to the examples. Earlier, 2026-12-21: Moved the partial Scope, the RFC 9728 gaps and the three MCP tests to mcp-integration, whose component publishes the resource metadata, and the assistant to ssh-ai-assistant. This declaration keeps the reference the binary prints (`ze help ai`) and the agent skill. Earlier, 2026-11-28: `harnesses`, `stubText`, hook setup and `guideCommand` match the guide’s four skill readers and two session-start hooks. |
| Defect review | 2026-12-21: no plan/journal row names internal/plugins/skills or internal/plugins/help. The RFC 9728 metadata path defect recorded here before is now in mcp-integration. |

## Description

The installed binary describes itself to an AI agent. `ze help ai` prints the commands, plugins, address families and schemas it holds, as a page or as JSON.
<!-- source: internal/plugins/help/help_ai.go -- aiHelpAnswer, referenceAnswer -->

`ze create agent skill` installs the `ze` skill in Claude Code, Codex, OpenCode and Pi, and a session-start hook in Claude Code and Codex, so an agent reads the guide the installed binary serves.
<!-- source: internal/plugins/skills/agent_skill.go -- harnesses, stubText -->
<!-- source: internal/plugins/skills/agent_hook.go -- hookCommand -->
