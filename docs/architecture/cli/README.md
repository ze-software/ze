# CLI Architecture

Parent: [Architecture Documentation](../README.md)

Design rules for CLI command namespacing, verbs, completion, output pipes, colors, TUI modes, and the transport-agnostic `ze-cli` subsystem protocol.

| Document | Summary |
|----------|---------|
| [color-system.md](color-system.md) | Terminal color design across the TUI editor, help, completion, SSH, and monitors |
| [command-completion.md](command-completion.md) | Including plugin `CommandRegistry` commands in interactive Tab completion |
| [command-namespacing.md](command-namespacing.md) | Rooting operational and config commands and using YANG keyword grammar |
| [command-verbs.md](command-verbs.md) | Operational verb contracts and what each verb promises |
| [error-surface.md](error-surface.md) | Single error surface contract: a command states only its own subject |
| [output-and-pipes.md](output-and-pipes.md) | Operational command data trees and the pipe pipeline model |
| [plugin-modes.md](plugin-modes.md) | The four operating modes for plugin CLI input and output formats |
| [root-namespace-grammar.md](root-namespace-grammar.md) | Grammar enforcement for handlers registered directly in the root namespace |
| [tui-launcher.md](tui-launcher.md) | No-argument interactive TUI launcher for `ze` and `le` |
| [IPC Protocol (`ze-cli` v1)](../api/ipc_protocol.md#local-render-cli-subsystem-ze-cli-v1) | `internal/component/cli/protocol`: bounded `#<id>`/`!<sid>` wire framing, schema/candidate `tree-delta` diffing, and coalescing push streams |

The `protocol` package (`internal/component/cli/protocol`) implements the transport-agnostic `ze-cli` v1 framing, delta engine, and `Backend` / `EditorController` / `StreamOpener` interfaces without importing `ssh`, `web`, or Bubble Tea.
<!-- source: internal/component/cli/protocol/session.go -- Backend, EditorController, StreamOpener -->
<!-- source: internal/component/cli/protocol/server.go -- ServerSession, NewServerSession -->
<!-- source: internal/component/cli/protocol/client.go -- ClientSession, NewClientSession -->
