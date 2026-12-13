# CLI Architecture

Parent: [Architecture Documentation](../README.md)

Design rules for CLI command namespacing, verbs, completion, output pipes, colors, and TUI modes.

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
