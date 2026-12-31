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

The local-render client (`internal/component/cli/localclient` and `internal/component/cli`) runs `cli.Model` locally over `ze-cli` for interactive `ze cli` and live stored `ze config edit`, while keeping `ze ssh` on server-hosted PTYs:

| Component | File | Responsibility |
|-----------|------|----------------|
| Local session runner | `localclient/local_session.go` | Shared `RunLocalInteractiveSession` opening `sshclient.OpenCLISubsystem`, optional `RegisterAIRelay`, `/dev/tty`, and Bubble Tea with `ExecInteractiveCommandOnClient` |
| Remote model session | `remote_session.go` | `RemoteModelSession` and `NewRemoteModelSession`: `hello` negotiation, login warnings, history hydration, `cmd.exec`, and `ModeOperational` / `ModeConfig` selection |
| Editor backend seam | `editor_backend.go` | `EditorBackend` (`*Editor` satisfies), `RemoteEditorHooks`, `ConfigCompletionProvider`, and `Model` backend setters |
| Schema hash cache | `schema_cache.go` | `LocalSchemaBundle`, `ComputeSchemaBundleHash`, and atomic `$XDG_CACHE_HOME/ze/schemas/<hash>.json.gz` `SchemaCache` with hash verification |
| Offline-first completer | `remote_completer.go`, `remote_completer_config.go` | `RemoteCompleter` zero-RTT static command/pipe/YANG/shadow completion with bounded TTL `cmd.complete` fallback for dynamic runtime values |
| Shadow editor backend | `remote_editor.go` | `RemoteEditorBackend` applying `tree-delta` patches, generation-mismatch `config.tree` resync, masked secrets, gutter state, and confirm prompts |
| Remote delta views | `remote_views.go`, `remote_views_streams.go` | Delta-driven local view factories for `dashboard`, `ping`, `traceroute`, `monitor`, `confirm`, and `ai` streams |

<!-- source: internal/component/cli/localclient/local_session.go -- LocalSessionOptions, RunLocalInteractiveSession -->
<!-- source: internal/component/cli/sshclient/subsystem.go -- OpenCLISubsystem, ErrCLISubsystemUnsupported -->
<!-- source: internal/component/cli/sshclient/client.go -- ExecInteractiveCommandOnClient -->
<!-- source: internal/component/cli/remote_session.go -- RemoteSessionOptions, RemoteModelSession, NewRemoteModelSession -->
<!-- source: internal/component/cli/editor_backend.go -- EditorBackend, RemoteEditorHooks, ConfigCompletionProvider -->
<!-- source: internal/component/cli/schema_cache.go -- ComputeSchemaBundleHash, LocalSchemaBundle, SchemaCache -->
<!-- source: internal/component/cli/remote_completer.go -- NewRemoteCompleter, RemoteCompleter -->
<!-- source: internal/component/cli/remote_editor.go -- NewRemoteEditorBackend, RemoteEditorBackend -->
<!-- source: internal/component/cli/remote_views.go -- newTrackedDashboardFactory, newTrackedPingFactory, newTrackedTracerouteFactory, newTrackedMonitorFactory -->
<!-- source: internal/component/cli/remote_views_streams.go -- newTrackedAIFactory, newTrackedAIChatFactory, newRemoteConfirmTracker -->
