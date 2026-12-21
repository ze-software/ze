# AI-First Design

## Meta

| Field | Value |
|-------|-------|
| Name | AI-First Design |
| Page | docs/features/ai-first.md |
| Kind | daemon |
| Subsystem | api-web |
| Scope | partial |
| Scope gaps | RFC 9728 gaps (no jwks_uri, no resource response signing keys, no signed protected-resource metadata) |
| Level | experimental |
| Components | internal/component/mcp, internal/plugins/skills |
| Real-path tests | test/plugin/mcp-discover-daemon.ci, test/plugin/mcp-tools-list-stateless.ci, test/plugin/mcp-tools-call-stateless.ci, test/ui/help-ai.ci, test/ui/help-ai-json.ci, test/ui/agent-skill-create-show.ci, test/ui/agent-skill-delete.ci, test/ui/agent-context.ci |
| RFCs | rfc9728 |
| Docs | docs/features/ai-first.md |
| Doc review | 2026-12-17: Reclassified Scope from complete to partial to reflect the six RFC 9728 gaps (jwks_uri and signed metadata) recorded in standards/rfc/short/rfc9728.md; description matches producing code. Earlier, 2026-11-28: `buildToolDef` derives MCP tools from command groups. `harnesses`, `stubText`, hook setup and `guideCommand` match the guide’s four skill readers and two session-start hooks. |
| Defect review | 2026-11-26: closed: spec-mcp-protected-resource-metadata-path (RFC 9728 metadata path, superseded by d8e084c3eb) |

## Description

Self-describing CLI-as-API with MCP transport for AI assistants, plus the opt-in `ze_ai` SSH-forwarded assistant (`request ai prompt`, `request ai chat`). `ze create agent skill` installs the `ze` skill in Claude Code, Codex, OpenCode and Pi, and a session-start hook in Claude Code and Codex, so an agent reads the guide the installed binary serves. <!-- source: internal/plugins/skills/agent_skill.go -- harnesses, stubText --> <!-- source: internal/plugins/skills/agent_hook.go -- hookCommand --> <!-- source: internal/component/ai/yang/ze-ai-cmd.yang -- container ai, container chat -->
