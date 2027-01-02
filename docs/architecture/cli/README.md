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

## Heartbeat of `commit monitored`

What the operator sees is in the
[config editor guide](../../guide/config-editor.md#commit-monitored). The two requests and their payloads are in
[SSH Architecture](../ssh/README.md#heartbeat-requests-of-commit-monitored).

Each connection of `sshclient` has one `HeartbeatResponder`. It answers from its own
goroutine, so a long command or an open question never delays an answer.

| Subject | Rule |
|---------|------|
| New login | The first heartbeat with a new apply number starts one, over a connection of its own. It uses the login the client already holds, asks nothing, opens no session, and closes as soon as it has worked. The next answers say so |
| Address | The new login dials the address that the open session reached, and never looks the name up again. It checks the host key under the name the operator typed, because the trust file holds the key under that name |
| Retries | The next heartbeat starts a login again after one that failed. There is no retry timer, so the retries stop with the heartbeats |
| Refused logins | After 3 refused logins for one apply the client makes no more, because the router refuses an address after 10 in a minute |
| Silence | A running login is stopped when no heartbeat came for one loss time |
| Another apply | A new number stops the running login and forgets its result |
| Lifetime | One login worker, started by the first heartbeat. It ends with the connection, and the responder waits for it |

`CLIChannel.Heartbeat().State()` answers what the client knows: no heartbeat yet,
answering, or losing with the count. The client counts the losses itself from the
time since the last heartbeat, so the count is right while it is cut off. The state
does not say that a window ended. That comes from the `confirm` stream.

### The state and the quit question

One producer, `Model.monitoredView`, answers the open monitored commit for the message
area and for the question at quit. It is read at each redraw.

| Session | Where the state comes from | Redrawn by |
|---------|----------------------------|------------|
| `ze ssh`, which the router draws | `confirm.Window.Status`, which never waits | The draft poll, each second while such a window is open |
| `ze cli` that made the commit | Its own count of the losses, and the `confirm` stream for the window and the seconds | The local countdown, which needs no router |
| Another `ze cli` of the same user | The line of the daemon in the `confirm` stream | The same countdown |

- **Who counts.** Heartbeats carry the apply number of the monitored commit they watch,
  and the `confirm` stream carries the same `apply` number for the open window. A
  `ze cli` session counts losses locally only when its last heartbeat carries that
  exact `apply` number; every other session of the same user draws the line of the
  daemon.
- **Who is asked at quit.** Both `ze cli` and `ze ssh` compare the apply number of the
  open monitored commit against the one on their own session (`HeartbeatReading.Apply`
  vs `confirm` stream `apply` in `ze cli`, `WindowWatch.started` vs
  `HeartbeatStatus.Apply` in `ze ssh`).
- **The end.** How a monitored or a confirmed window ended is held apart from the
  answers of commands (`windowOutcome`), because nobody typed a command for it. It takes
  the first message line over an error, and the error, also a newer one, takes the second.
  Enter, Ctrl-C or the session's own `commit accept` and `commit abort` take it off. A
  `confirm` stream that never saw the window open writes nothing over it: after a
  change that cut the session off, the `editor` stream brings the outcome.
- **A keep that failed.** The window stays open, and no heartbeat decides it any more. Its
  line is drawn as an outcome, in the words of the daemon, and quitting asks nothing.
<!-- source: internal/component/cli/model_commit_window.go -- showWindowOutcome, outcomeCompanion, pollDaemonWindow -->
<!-- test: internal/component/cli/model_window_outcome_test.go TestWindowOutcomeOverAnEarlierError, TestKeepThatFailedInLocalClient -->
<!-- source: internal/component/cli/model_monitored.go -- monitoredView, quitSession, acceptThenQuit -->
<!-- source: internal/component/cli/remote_views_streams.go -- remoteConfirmState, handleRemoteConfirmCountdown -->
<!-- source: internal/component/cli/localclient/local_session.go -- heartbeatReading -->

The operator's own interval and loss limit come from the option, then the
environment, then their `ze.conf`
([environment variables](../config/environment.md#config-path-overrides-zeconfig-path)).
A refused option ends before the client connects. A refused variable or an unusable
`ze.conf` gives a warning: `ze cli` and `ze config edit` add it to the login
warnings, and `ze ssh` writes it to stderr before the router draws the screen.

The warning holds the cause, and its fix depends on what failed: a file or the store that
does not parse, a store of this account that is damaged, a file without its read bit, a
folder in place of the file, or a place of another account. There is no warning when this
account has no right to read the default place and the operator named none with
`ze.config.file` or `ze.config.dir`. On a router that place is the router's own
configuration, and the operator has nothing to repair.
<!-- source: internal/component/cli/sshclient/heartbeat_settings.go -- unusableConfigWarning, unreadableConfigWarning, unreadableConfigFix -->
<!-- test: internal/component/cli/sshclient/heartbeat_warning_test.go TestUnreadableConfigWarning, TestUnusableStoredConfigWarning -->
<!-- source: internal/component/cli/sshclient/heartbeat_client.go -- HeartbeatResponder, HeartbeatState, refusedLoginsMax -->
<!-- source: internal/component/cli/sshclient/answer.go -- dialDaemonHeartbeat, connectDaemon, loginAgain -->
<!-- source: internal/component/cli/sshclient/heartbeat_settings.go -- operatorHeartbeatSettings, writeHeartbeatWarnings -->
<!-- source: internal/component/cli/warnings.go -- AddLoginWarnings -->
