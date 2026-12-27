# Plugin Infrastructure (internal/component/plugin)

Owns Ze's plugin host infrastructure: compile-time plugin registration (`registry`), generated composition root (`all`), pure bus filter compilation and delivery graphs (`busgraph`), offline Stage-1 declaration validation and schema registry (`stage1`), command dispatcher, RPC/streaming/interactive/completion/provider registries (`dispatch`), internal/external process lifecycle and event delivery (`process`), hub server with 5-stage startup handshake, config reload, and engine-op registry (`server`), `ze.PluginManager` (`manager`), protocol `Coordinator`, Unix-socket IPC (`ipc`), shared plugin CLI (`cli`), Stage 1 declaration conformance checker (`conformance`), bounded async issue-reporting queue (`issuequeue`), binary-readiness doctor checks (`doctor`), and plugin YANG schema (`yang`). Does not own the public SDK/wire types (`pkg/plugin/sdk`, `pkg/plugin/rpc`, `pkg/ze`) or individual plugins (`internal/plugins/`, `internal/component/bgp/plugins/`).

## Primary design document (read first)

- `docs/architecture/plugin/plugin-system.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Process boundary, public `pkg/` API, compile tags, and registration contracts |
| `docs/architecture/plugin/README.md` | Plugin architecture directory index |
| `docs/architecture/api/process-protocol.md` | Wire framing, 5-stage startup handshake, query mode, runtime RPCs, and event delivery |
| `docs/architecture/plugin/component-boundaries.md` | `pkg/ze` interfaces (`Engine`, `ConfigProvider`, `PluginManager`, `Subsystem`, `EventBus`) |
| `docs/architecture/plugin-manager-wiring.md` | Two-phase process spawn and protocol handshake wiring |
| `docs/architecture/plugin/feature-gates.md` | `ze_<feature>` compile-out gates and generated composition root |
| `docs/architecture/plugin/plugin-relationships.md` | Ownership, dependency edges, and bus communication across plugins |
| `docs/architecture/plugin/show-enrichers.md` | Show enricher registry and cross-plugin rendering |
| `docs/architecture/command-ownership.md` | Command registration ownership and self-containment rules |
| `docs/architecture/api/ipc_protocol.md` | Width-framed answer wire grammar |
| `docs/architecture/doctor-and-health-checks.md` | Plugin lifecycle doctor checks and report-bus issue queueing |
| `docs/architecture/diagnostics/production-diagnostics.md` | Daemon-backed live support bundle modules (`event-ring`, `plugins`, `reload-history`) |
| `docs/plugin-development/README.md` | External plugin author contract |
| `docs/plugin-development/protocol.md` | External wire protocol and Stage 1 conformance rules |
| `docs/plugin-development/schema.md` | External YANG schema declaration and join rules |
| `ai/digests/plugin-transport.md` | Event-down, RPC-up, and `DirectBridge` wiring order |
| `ai/digests/api-ipc.md` | IPC transport and `MuxConn` flow |
| `ai/patterns/plugin.md` | Structural template for registering a new plugin |
| `ai/rules/plugins.md` | Ownership, YANG-per-RPC, declare-mode purity, and cross-boundary value rules |
| `ai/rules/goroutine-lifecycle.md` | Long-lived worker goroutine lifecycle rules |

## Packages here

- `.` (`internal/component/plugin`) -- Protocol `Coordinator`, external TLS acceptor, and serving leaf certificate lifecycle
- `all` -- Generated composition root blank-importing internal plugins and schema packages
- `busgraph` -- Pure bus filter compiler, tag interner, runtime tag matchers, immutable `CompiledBus`/`DeliveryGraph`, and peer dissemination ownership resolver/validator
- `cli` -- Shared plugin CLI framework (`PluginConfig`, `RunPlugin`) for dispatch and configuration
- `conformance` -- Stage 1 external-plugin conformance checker and `show plugin conformance run` command
- `dispatch` -- Command `Dispatcher`, `CommandContext`, `Runtime` interface, `RPCRegistration`/`RegisterRPCs`, streaming/interactive/monitor-provider/completion registries, ensure-exists chains, local-data bridge, provider forwarding/finishing, pending-request tracker, and subsystem absence/refusal types (zero import of `plugin/server` or `bgp/*`)
- `doctor` -- Doctor check verifying configured external plugin binaries are present and runnable
- `ipc` -- Unix socket pairs and typed IPC helpers for engine-plugin communication
- `issuequeue` -- Bounded asynchronous queue forwarding plugin `RaiseIssue` and `ClearIssue` calls to the daemon report bus
- `manager` -- `ze.PluginManager` implementation coordinating plugin startup, reload, and shutdown
- `process` -- Internal and external plugin process lifecycle, respawn policy, and per-process event delivery pipelines
- `registry` -- Compile-time `Registration` registry, sealing, deep-clone accessors, and cycle-avoiding interfaces
- `server` -- Hub server managing plugin connections, 5-stage handshake, engine-op dispatch, EventBus/DirectBridge delivery, thin delivery-graph/dissemination/command-dispatch wrappers, config reload, live support modules, and encapsulated lock-owning sub-controllers (`server_locks.go`: `reloadCoordinator`, `removalTracker`, `routeInstallTable`, `doctorWorkerPool`, `drainTracker`, `driftRegistry`, `inspectTracker`, `filterPushPool`)
- `stage1` -- Offline Stage-1 declaration validation (`stage1Checks`, `JudgeDeclaration`, pure declaration validators), early Stage-1 declaration reader (`HoldDeclaredPlugins`), YANG `SchemaRegistry`, external config root tracking (`ExternalConfigRoots`), and external schema reporting
- `yang` -- Embedded and registered YANG configuration schema (`ze-plugin-conf`) for plugin bus endpoints
