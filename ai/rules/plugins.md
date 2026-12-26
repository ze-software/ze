# Plugins

**When:** creating or changing a plugin: its registration, placement, transport, command surface, process boundary, dispatch table, or a feature gate
**Severity:** blocking
**Related:** repo-maintenance, cli, evidence

## Directives

**Read the owning doc before changing plugin boundaries** (`docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/commands.md`, `docs/architecture/plugin/feature-gates.md`, `docs/architecture/command-ownership.md`, `docs/architecture/api/process-protocol.md`, `ai/patterns/plugin.md`, and `pkg/plugin/rpc/bridge.go` — use DirectBridge, not EventBus, for request/response).

**Plugins own their full surface:** removing a plugin removes all its features while core and siblings keep working. Every RPC carries a YANG registration (everything with RPCs lives under `plugins/<name>/`), and cross-boundary payloads are self-contained value types with no pointers into another component's state.

**Keep Stage 1 declarations pure, bounded, and self-describing.**
- **Zero side effects during declaration:** `ZE_PLUGIN_MODE=declare` emits `declare-registration` and exits 0 without initializing data, sockets, listeners, or timers. External plugins achieve this via `sdk.RunOrDeclare` (`pkg/plugin/sdk/sdk_query.go`, keeping `main` clear above it; `docs/plugin-development/protocol.md`, "Query Mode"); compiled-in plugins answer from static registrations (`internal/component/plugin/cli.Run`).
- **Sanitize declared text:** Stage 1 refuses control characters in one-line text (`ze:help`, pipe descriptions, failure `message`/`why`/`fix`) and non-newline control chars in `description` paragraphs (`internal/component/plugin/stage1/stage1_help.go`, `stage1_validators.go`).
- **Interactive commands:** `CommandDecl` with `interactive: true` sets `interactive-one-shot: "bounded"` (empty for non-interactive commands) so REST/MCP/web/piped callers derive bounded execution (`ValidateInteractiveDecls`, `internal/component/plugin/stage1/stage1_validators.go`).

**Live-state doctor checks belong to the plugin's `runtime` phase** — declared in `DoctorChecks` on `sdk.Registration` and answered by `OnDoctorCheck` (works internal and forked alike). `registry.DoctorCheckDef` runs in the caller's process, so keep it config-phase only (`docs/architecture/doctor-and-health-checks.md`).

## Registration-Based Dispatch

**MUST NOT use switch/case to dispatch subcommands.** All command dispatch MUST use the registration pattern: register handlers into a dispatcher (or sub-dispatcher), then call `Dispatch(args)`. This applies at every level of nesting.

## Feature-Gate Registration

**Declare cross-gate plugin couplings with edges, never allowlists:** `OptionalDependencies` + `ConfigNeeds` when a setting pulls in the provider (refusing that setting with the missing build tag), `StartAfter` when ordering without loading, and `Dependencies` when the plugin cannot function at all without it. Verified by `./le plugin coupling check` (`docs/architecture/plugin/feature-gates.md`).
