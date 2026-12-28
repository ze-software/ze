# Command Dispatcher and RPC Registry (`internal/component/plugin/dispatch`)

Owns Ze's command dispatcher (`Dispatcher`), command execution context (`CommandContext`), narrow daemon runtime seam (`Runtime`), `init()`-based RPC registration table (`RegisterRPCs`, `AllBuiltinRPCs`, `RPCRegistration`, `OwnerPrefix`), streaming and interactive command registries (`RegisterStreamingHandler`, `RegisterInteractiveHandler`, `SessionManager`, derived bounded runs), plugin command registry and pending request tracking (`CommandRegistry`, `PendingRequests`), argument completion wiring, ensure-exists rollback chains, local-data bridge (`AnswerLocalData`), protocol provider forwarding and answer finishers, subsystem absence helpers, and bus send-refusal accounting. Has zero dependency on `internal/component/plugin/server` or any protocol engine (`internal/component/bgp/*`); live daemon host lifecycle stays in `internal/component/plugin/server/` behind `dispatch.Runtime` and `dispatch.SubsystemRouter`.

## Primary design documents (read first)

- `docs/architecture/api/commands.md`
- `docs/architecture/api/process-protocol.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and package-tier contracts |
| `internal/component/plugin/README.md` | Enclosing plugin infrastructure overview and sibling packages |
| `docs/architecture/command-ownership.md` | Command registration ownership, `OwnerPrefix`, and self-containment rules |
| `docs/architecture/cli/command-completion.md` | Builtin and plugin argument completion wiring |
| `docs/architecture/cli/command-verbs.md` | Canonical read/write verb roles and selector guards |
| `docs/architecture/diagnostics/production-diagnostics.md` | Bounded command handler execution and hung-handler tracking |
| `docs/architecture/diagnostics/crash-capture.md` | "Recovered panics": what the command handler boundary contains and what it leaves behind |
| `docs/architecture/core-design.md` | Section 19 component import boundaries |
| `ai/rules/cli.md` | CLI command grammar, keyword-before-value, and refusal contracts |

## Key files

- `runtime.go` — `Runtime`, `SubsystemRouter`, `SubsystemTarget`, and `ErrServerStopped`
- `command.go` — `Dispatcher`, `CommandContext`, `Command`, `RegisterOptions`, `LoadBuiltins`, `LoadBuiltinsWithAliases`, `ResolveSinglePeer`, `PeersMatching`, `SenderCLIToAll`, `PermitSenderPeer`, `Dispatch`, `ForwardToPlugin`, `RouteToProcess`
- `command_registry.go` — `CommandRegistry`, `RegisteredCommand`, `CommandDef`, `Completion`, `RegisterResult`
- `command_answer.go` — Bounded plugin document answer reading and truncated-answer reporting
- `command_events.go` — `ensure-exists` rollback failure reporting
- `command_timeout.go` — `HungHandlerRecord`, `HungHandlerTracker`, and handler invocation, bounded or not
- `invocation_watch.go`, `plugin_call_watch.go` — `InvocationWatch`, which tells a caller when a handler or a forwarded plugin command really ended, and the forwarded calls it counts
- `panic_guard.go` — The panic boundary of a command handler call (`command`/`handler`) and of a refusal observer (`command`/`refusal-observer`), and `SetPanicMetrics`
- `refusal_observer.go`, `refusal_reporter.go` — `RefusalObserver`, `RefusedCommand`, `RefusalKind`, `ReportRefusedLine`, and the worker that calls the observers away from the refused caller
- `handler.go` — `StreamingHandler`, `OneShot`, `MonitorProvider`, `RPCRegistration`, `GetStreamingHandlerRendered`, `SetVersion`/`GetVersion`
- `rpc_register.go` — `RegisterRPCs`, `OwnerPrefix`, `RegisterPluginCleanup`, `PeerSubcommandKeywords`
- `interactive.go`, `interactive_bounded.go`, `interactive_plugin.go` — Interactive session registry, `SessionManager`, `InteractiveSession`, derived bounded runs, and plugin-hosted interactive sessions
- `arg_completion.go`, `arg_faults.go`, `incomplete.go`, `selector_keyword.go`, `unknown_command.go` — Argument completion wiring, fault restatement, selector placement, and unknown/incomplete command refusals
- `ensure.go`, `instance_command.go`, `local_bridge.go`, `pending.go` — Ensure-exists chains, network-instance command forms, local-data bridge, and pending plugin request tracker
- `plugin_command_absence.go`, `plugin_command_failure.go`, `provider_finish.go`, `provider_forward.go`, `require_bgp.go`, `streaming_only.go` — Plugin command refusal/failure handling, protocol provider forwarding/finishing, BGP guard, and streaming-only refusals
- `subsystem_absence.go`, `subsystem_refusal.go`, `bus_refusal.go`, `register_value_kind_plugin_name.go` — Subsystem absence/start-refusal helpers, bus send-refusal accounting, and `plugin-name` value kind
- `doctor_codes.go`, `register.go` — Dispatch doctor/event codes (`doctor-plugin-answer-undelivered`, `doctor-command-ensure-rollback-failed`, `doctor-command-handler-hung`) and `init()` registration
