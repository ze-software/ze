---
kind: note
level:
stage:
---
**Keep Stage 1 declarations pure, bounded, and self-describing.**
- **Zero side effects during declaration:** `ZE_PLUGIN_MODE=declare` emits `declare-registration` and exits 0 without initializing data, sockets, listeners, or timers. External plugins achieve this via `sdk.RunOrDeclare` (`pkg/plugin/sdk/sdk_query.go`, keeping `main` clear above it; `docs/plugin-development/protocol.md`, "Query Mode"); compiled-in plugins answer from static registrations (`internal/component/plugin/cli.Run`).
- **Sanitize declared text:** Stage 1 refuses control characters in one-line text (`ze:help`, pipe descriptions, failure `message`/`why`/`fix`) and non-newline control chars in `description` paragraphs (`internal/component/plugin/stage1/stage1_help.go`, `stage1_validators.go`).
- **Interactive commands:** `CommandDecl` with `interactive: true` sets `interactive-one-shot: "bounded"` (empty for non-interactive commands) so REST/MCP/web/piped callers derive bounded execution (`ValidateInteractiveDecls`, `internal/component/plugin/stage1/stage1_validators.go`).
