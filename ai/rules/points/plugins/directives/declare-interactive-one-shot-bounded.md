---
kind: directive
level: MUST
stage:
---
- **Any Stage 1 `CommandDecl` with `interactive: true` MUST declare `interactive-one-shot: "bounded"`, and a non-interactive command MUST leave `interactive-one-shot` empty.** Non-terminal surfaces (REST, MCP, web admin, web completion, shell, and piped CLI exec) derive their bounded one-shot run from that declaration, and Stage 1's `interactive-commands` check (`validateInteractiveDecls`, `internal/component/plugin/server/stage1_checks.go`) refuses an interactive command with an empty or unknown form or a non-interactive command carrying a stray `interactive-one-shot`. `registerPluginInteractiveCommands` (`internal/component/plugin/server/interactive_plugin.go`) registers accepted declarations onto `SessionManager`.
