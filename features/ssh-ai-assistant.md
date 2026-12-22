# SSH AI Assistant

## Meta

| Field | Value |
|-------|-------|
| Name | SSH AI Assistant |
| Kind | daemon |
| Subsystem | api-web |
| Scope | complete |
| Level | experimental |
| Components | internal/component/ai |
| Real-path tests | test/plugin/ssh-ai-absent-build.ci, test/plugin/ssh-ai-interactive-required.ci, test/plugin/ssh-ai-rbac-deny.ci, cmd/ze/hub/ai_e2e_test.go::TestSSHAIEndToEndStagesCandidateWithoutCommit |
| Docs | docs/guide/ssh-ai-assistant.md |
| Doc review | 2026-12-21: Split from ai-first-design. The guide's two commands match internal/component/ai/yang/ze-ai-cmd.yang, its three profile types match the provider names in internal/component/ai/seam.go, and its build note matches the `ze_ai` line of feature-gates.txt. |
| Defect review | 2026-12-21: no plan/journal row names internal/component/ai. |
| Extra criteria | supported: a prompt answered through `ze cli` against a running daemon = none yet |

## Description

An AI assistant for a router with no internet access. In an interactive `ze cli` session, `request ai prompt` asks one question and `request ai chat` opens a conversation. The model connection runs back through the operator's SSH session to the laptop, which holds the API key. The assistant can stage configuration edits, and the operator commits them. Default builds include the assistant. A build without `ze_ai` keeps the commands and refuses them, naming the missing tag.
<!-- source: feature-gates.txt -- ze_ai -->
<!-- source: internal/component/ai/yang/ze-ai-cmd.yang -- container ai, container chat -->
<!-- source: internal/component/ai/runner/tools.go -- buildTools -->
<!-- source: internal/component/ssh/ai_forward.go -- newReverseAIChannelDialer -->
