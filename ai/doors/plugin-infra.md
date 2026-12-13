# The plugin infrastructure door

<!-- door-base: internal/component/plugin pkg/plugin pkg/ze examples/plugin -->

Read `ai/doors/system.md` first. It already states the process boundary and
the public `pkg/` API. This door does not repeat them. It covers
`internal/component/plugin` (`registry`, `server`, `process`, `manager`, `all`,
`cli`), `pkg/plugin/sdk`, `pkg/plugin/rpc`, `pkg/ze`, the process protocol, and
the guide in `docs/plugin-development/`.

## Where it sits

| Package | Role | Page |
|---------|------|------|
| `plugin/registry` | The `Registration` each internal plugin hands `registry.Register` from `init()`. A leaf with no plugin dependencies | `docs/architecture/plugin/plugin-system.md`, "Where each layer lives" |
| `plugin/all` | The generated composition root: blank imports only | `docs/architecture/plugin/plugin-system.md` |
| `plugin/process` | Starts a plugin internal (`startInternal`) or external (`startExternal`), and runs per-process event delivery | `docs/architecture/plugin/plugin-system.md`, "The process boundary" |
| `plugin/server` | The startup coordinator, the engine-op registry, event dispatch, config delivery and reload | `ai/digests/plugin-transport.md` |
| `plugin/manager` | Implements `ze.PluginManager` | `docs/architecture/plugin/component-boundaries.md` |
| `pkg/plugin/sdk`, `pkg/plugin/rpc`, `pkg/ze` | The public SDK, the wire types with `MuxConn` and `DirectBridge`, the engine interfaces | `docs/architecture/plugin/plugin-system.md`, `docs/architecture/plugin/component-boundaries.md` |

It is infrastructure and cannot be compiled out. Outside the generated `all/`
files, no package under `internal/component/plugin/` imports
`internal/component/bgp/` (`docs/architecture/plugin/component-boundaries.md`, "What this buys").

## Who depends on it from outside

| Outside party | Contract | Page |
|---------------|----------|------|
| A plugin in any language | The line format `#<id> <verb> [<json>]`, the method names in `internal/core/ipc/yang/ze-plugin-engine.yang` and `ze-plugin-callback.yang`, the five stages, and the JSON events | `docs/architecture/api/process-protocol.md`, `docs/plugin-development/protocol.md` |
| A forked plugin | TLS connect-back: `ZE_PLUGIN_HUB_HOST`, `ZE_PLUGIN_HUB_PORT`, `ZE_PLUGIN_HUB_TOKEN`, `ZE_PLUGIN_CA_PEM`, `ZE_PLUGIN_NAME`, then `#0 auth`. It never gets `DirectBridge` | `docs/architecture/api/process-protocol.md`, "Mode 2: Subprocess (TLS connect-back)" |
| A plugin binary ze does not carry | Query mode: started with `ZE_PLUGIN_MODE=declare`, it writes its Stage 1 line to stdout and exits 0 | `docs/architecture/api/process-protocol.md`, "Query Mode", and `ai/rules/plugins.md` |
| A Go plugin outside this repository | `sdk.NewFromEnv`, `sdk.NewFromTLSEnv`, `sdk.NewWithConn`, `sdk.Registration` (an alias of `rpc.DeclareRegistrationInput`), every `On*` callback, `sdk.RunOrDeclare`, and the `pkg/ze` interfaces | `docs/plugin-development/README.md`, `docs/architecture/plugin/component-boundaries.md` |
| An operator | `bus { endpoint <name> { external { run ...; } } }` (`internal/component/plugin/yang/ze-plugin-conf.yang`) | `docs/guide/plugins.md` |

A field or method name in `rpc` is wire, not Go: renaming a JSON tag breaks
every plugin written in another language.

An external plugin's own YANG is joined to the config schema at `ze start`: the
daemon runs each declared external plugin before the full parse, reads its
Stage 1 declaration and keeps the request unanswered until the plugin's startup
tier (`pluginserver.HoldDeclaredPlugins`, `Manager.StartDeclared`). The plugin
waits for its Stage 1 answer in the meantime, and the tier never forks it a
second time. With no daemon running, a command that parses a config
(`config.SchemaWithDeclaredPlugins` / `config.PublishDeclaredSchemas`) starts
each declared external program in query mode (`ze.plugin.mode=declare`, never
its run loop), joins and publishes its Stage 1 YANG modules and bus
declarations, and validates against them, failing closed when a program cannot
be asked (`PublishDeclaredSchemasForInspection` lets diagnostic commands inspect
configs naming missing binaries)
(`docs/plugin-development/schema.md`, "What works today";
`docs/architecture/config/yang-config-design.md`, "Who publishes").

The external plugins and their modules are fixed while the daemon runs: a
reload whose config declares other external plugins is refused whole
(`pluginserver.RefuseChangedDeclarations`), and a plugin started again that
declares another schema is refused at Stage 1 (`refuseChangedSchema`, the
`schema-unchanged` entry of the Stage 1 table). Both name the restart of `ze`
(`docs/architecture/hub-architecture.md`, "What the daemon does at start").

## Boundaries

- **A compiled-in and an external plugin differ only in how they reach the
  bus.** A rule for external plugins alone needs a transport reason or an
  arrival-order reason, and any other difference is a defect
  (`docs/architecture/plugin/plugin-system.md`, "One plugin, two ways to reach the bus").
- **The engine never enumerates plugins.** Families, messages (`Sends` and
  `Receives`), commands and claims all arrive by declaration (`plan/learned/DESIGN-HISTORY.md`, Plugin
  system, the row `Plugin declares what it handles; engine never enumerates`).
- **One engine-op entry per RPC.** The JSON path, the direct path and the typed
  bridge setter all derive from its `engineOps` entry
  (`plugin/server/dispatch_registry.go`, and `ai/digests/plugin-transport.md`). Never
  add a second path for one op.
- **The SDK stays generic.** A new callback is one `On*` method in
  `sdk_callbacks.go`. The event loops do not change (`docs/architecture/plugin/plugin-system.md`, "The SDK
  stays generic").
- **Every feature works over both transports.** `DirectBridge` is an in-process
  shortcut of the same protocol, and a forked plugin always takes the RPC path.
  A per-route callback gets a typed bridge slot, as `filter-update` does
  (`rpc.DirectBridge.SetFilterSlot`, installed by `sdk.OnFilter`): one
  evaluator, called through the slot internal and over the batched message
  forked (`docs/plugin-development/handlers.md`, "Route filters").
- **A filter a plugin places itself is a declared insertion.**
  `Registration.FilterInsertions` is judged at Stage 1 by
  `registry.CheckFilterInsertions` and `config.CheckFilterInsertionPaths`
  (the condition path is a compiled schema node; a compiled-in plugin's names
  config its own module adds), and config load applies it
  (`docs/architecture/api/process-protocol.md`, "Filter Insertion").
- **A role one plugin takes from another is a claim, not an import.** Declare
  `Claims`. The other plugin reads `ClaimActive` in `OnConfigure`
  (`docs/architecture/plugin/plugin-system.md`, "Exclusive role claims").
- **No plugin imports another plugin's implementation.** `./le arch tier check`
  enforces ownership (`docs/architecture/module-tiers.md`, "Plugin import ownership").

## Read before code

| Read | The question it answers |
|------|-------------------------|
| `docs/architecture/plugin/plugin-system.md` | Registration fields, startup phases and callbacks, claims, the process boundary, communication patterns |
| `docs/architecture/api/process-protocol.md` | Wire format, the five stages, query mode, tier-ordered startup, shutdown, runtime RPCs, event delivery |
| `docs/architecture/plugin/component-boundaries.md` | The `pkg/ze` interfaces and why they are public |
| `docs/architecture/api/ipc_protocol.md` | How answer lines are framed |
| `docs/plugin-development/README.md`, `docs/plugin-development/protocol.md`, `docs/plugin-development/handlers.md`, `docs/plugin-development/commands.md`, `docs/plugin-development/schema.md`, `docs/plugin-development/testing.md` | What an outside plugin author is told |
| `docs/architecture/plugin/feature-gates.md` | How a plugin is compiled out |
| `ai/digests/plugin-transport.md` | Event down, RPC up, the bridge wiring order |
| `ai/digests/api-ipc.md` | The IPC and `MuxConn` transport |
| `ai/patterns/plugin.md`, `ai/patterns/registration.md` | The structure of a new plugin and of a registry |
| `ai/rules/plugins.md` | Ownership, YANG for every RPC, declare-mode purity, value types |
| `ai/rules/goroutine-lifecycle.md` | Workers a plugin starts |

## Traps

- **An engine call during startup waits at the barrier.** A plugin that calls
  the engine, or waits for another plugin, from its config stage stalls or is
  refused. Source: `plan/journal/plugin-startup-barrier-deadlock.md`, 2026-08-10
  and 2026-09-06 rows. State RPCs are refused until the handshake ends
  (`docs/architecture/api/process-protocol.md`, "Persistent runtime state").
- **A cross-plugin command from `OnStarted` fails with "unknown command".** Use
  `OnAllPluginsReady`, but never resolve a role there (`docs/architecture/plugin/plugin-system.md`,
  "Startup phases and callbacks", "Exclusive role claims").
- **One plugin failure stops the startup tier, by owner ruling.** Do not propose
  making it survivable, and make every server error path call `PluginFailed`
  and `proc.Stop()`. Source: `plan/learned/DESIGN-HISTORY.md`, Plugin system, load-bearing
  invariants. The one exception is at boot, for a plugin only an optional
  dependency loads: it handshakes alone and ze starts without it, under
  `doctor-plugin-stopped` (`plan/records/ruling-optional-plugin-boot-failure.md`,
  `startup_optional.go`, `docs/architecture/api/process-protocol.md` "Tier-Ordered Startup"). Do not
  widen it to a plugin the config names. Its rollback drops its loaded mark,
  so a later boot phase is kept from starting it again only by the record of
  what boot left out (`leftOutRegistrations`); the rollback also clears its
  auto-load reason, which the drop records again, or the plugin that loaded
  it can never orphan-stop it. A loaded chain it refuses still fails the
  phase, and the "ze started without" line waits for `signalStartupComplete`.
  A reload that needs it starts it as a required plugin, and a reload refused
  then holds it down again as the running state held it, reason, respawn
  state and gauge series included (`holdDownOnReject`, `restoreHeldDown`,
  `ProcessManager.HeldDown`); a newer accepted reload ends an older scope's
  record as accepted (`finishWithLock`).
- **A command declared to one reader only.** `Registration.Commands` and the
  `sdk.Registration` a runner passes to `p.Run` must agree, or the catalog and
  the daemon differ (`docs/architecture/plugin/plugin-system.md`, "The process boundary").
- **SDK env keys read where the SDK is not linked end the process.** Source:
  `plan/journal/env-key-read-but-never-registered.md`, 2026-09-04 and 2026-09-22 rows.
- **A name off the wire is looked up, never registered.** Registering
  wire-supplied names would fill a process-global registry. A comment that said
  otherwise survived beside the code. Source:
  `plan/journal/comment-describes-superseded-behaviour.md`, 2026-09-08 row.
- **Know which mode a plugin runs in before you describe it.** A page said IKE
  ran as a subprocess when it runs in the daemon through `DirectBridge`. Source:
  `plan/journal/comment-describes-superseded-behaviour.md`, 2026-09-10 row.
- **A request line is framed by its newline,** so a payload must be compact
  `json.Marshal` output. Source: `plan/learned/DESIGN-HISTORY.md`, Plugin system, invariant 397.
- **A test that mutates the registry** takes `registry.Snapshot()` and restores
  it in `t.Cleanup`. Source: `plan/learned/RECURRING-PATTERNS.md`, "Package-level registry
  contamination across tests".
- **`plan/learned/DESIGN-HISTORY.md` "Plugin startup needs TWO socket pairs" is history.** The
  protocol runs over one bidirectional connection (`docs/architecture/api/process-protocol.md`,
  "Overview". `Registration.RunEngine` takes one `net.Conn`).

## Gates

| Command | What it judges |
|---------|----------------|
| `./le plugin boundary check` | Known in-process calls that break when the plugin runs forked (a heuristic) |
| `./le plugin declarations check` | Stage 1 commands match the registration |
| `./le plugin conformance check run "<run string>"` | A program started in declare mode writes the declaration line alone, exits 0, and passes the Stage 1 check table (`ze show plugin conformance run` is the shipped form; a `not-judged` row is unproven) |
| `./le plugin imports check` | The generated composition root is current |
| `./le arch tier check` | Placement and plugin import ownership |
| `./le doc yang-contract command-contract` | Every YANG command has a handler |
| `./le mock plugin-external <name>` | Runs a registered engine through real TLS connect-back (`docs/architecture/testing/ci-format.md`) |
| `./le test smoke check`, `./le test smoke run plugin <name>` | Every shipped plugin has a valid `testdata/smoke.ci` fixture and survives startup, hold, and clean shutdown under `-race` in both process modes (`./le test smoke run` selects every plugin when `internal/component/plugin/` changes) |
| `./le job run label plugin command go test -race ./internal/component/plugin/... ./pkg/plugin/...` | The scoped package tests |
| `sdk.CheckFilterConformance` in a filter's test, under `-race` | The fast-path contract of a filter evaluator, on both transports |
| `./le doc check all` | Source anchors in any page you edited |
