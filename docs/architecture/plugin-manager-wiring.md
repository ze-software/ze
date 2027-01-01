# Plugin Startup and Subsystem Readiness

The plugin manager owns process lifetime; the plugin server owns discovery and
the protocol handshake. The hub connects them before starting the engine, so
the engine joins complete plugin initialization before starting its subsystems.

## Problem

Preparing process management alone does not make plugin resources usable. A
subsystem may need interfaces or another resource that a plugin creates. Its
Start must follow that plugin's configuration and declared initialization.

## Solution: Two-Phase Startup

The server is constructed in the hub before Engine.Start. The hub binds
Manager.SetStartupRunner to start that server and join WaitForStartupComplete.
StartAll first prepares the shared manager context, then invokes this runner
without holding the manager lock, allowing the server to call SpawnMore.

```mermaid
sequenceDiagram
    participant ENG as Engine
    participant PM as PluginManager
    participant SUB as BGPSubsystem
    participant S as Server

    ENG->>PM: StartAll(ctx, bus, config)
    Note over PM: Prepare process lifetime
    PM->>S: Bound startup runner
    S->>PM: SpawnMore(selected plugins)
    PM-->>S: Shared process owner
    Note over S: Phase 2: Handshake<br/>5-stage protocol per tier<br/>Auto-load → PM.SpawnMore()<br/>Wire subs, commands, bridge
    S-->>PM: Handshakes and initialization complete
    PM-->>ENG: plugins initialized
    ENG->>SUB: Start(ctx, bus, config)
    ENG->>S: started callback: release the held post-startup fan-out
    Note over S: Every plugin's OnAllPluginsReady runs
```

The server does not tell the plugins that everything is ready when its own
startup completes. The hub holds that fan-out (`Server.HoldPostStartup`) and
binds its release to `Engine.OnStarted`, so the callback reaches the plugins
after the last subsystem started. A subsystem's commands are registered before
it starts, and a plugin that dispatched one from `OnAllPluginsReady` before
then was refused.
<!-- source: cmd/ze/hub/ready_announcement.go -- announceReadyAfterSubsystems -->
<!-- source: internal/component/engine/engine.go -- Start, OnStarted -->
<!-- source: internal/component/plugin/server/poststartup.go -- HoldPostStartup, releasePostStartup -->

### Process Lifetime (PluginManager owns)

PluginManager.StartAll prepares the context and shared references, then joins
its bound startup runner. SpawnMore creates the single ProcessManager on its
first call and reuses it thereafter, supplies the TLS acceptor, and starts the
selected processes. The hub MUST bind its runner before Engine.Start.

Outside terminal server teardown, StopAll cancels an in-flight runner and joins
its actual return. A failed start
stops its process resources before permitting a retry. A runner receives the
manager's context and MUST honor cancellation; it must never wait for StopAll
from inside its own startup call.

For whole-daemon stop, the internal `ProcessSpawner` interface requires
`SealProcessAdmission() func()`. The spawner MUST be bound before server startup.
The server seals admission, then reads the stable owner through the existing
`GetProcessManager` method, including when a first phase is still preparing to
publish its owner. Both methods use the short admission lock, so connect-back
cannot delay the seal or owner capture. The server selects the reverse
selected startup graph; the process manager still owns process cleanup and its
single deadline. The outer manager cancels its parent only after that cleanup.
A failed startup cannot cancel providers behind the terminal owner's back.

A subsystem that holds the boot and refuses to start is a whole-daemon stop too.
L2TP and PPPoE do not hold it: the engine leaves either one down and keeps the
plugins running (`docs/architecture/plugin/component-boundaries.md`). For a
start that does fail, the engine calls `StopAll` itself, before the hub stops
the server. The hub therefore gives the engine `serverStopsPlugins`, whose
`StopAll` stops the server first. The plugins stop in order, and each one reads
`registry.DaemonStopping` as true.
<!-- source: cmd/ze/hub/plugin_stop_order.go -- serverStopsPlugins -->
<!-- source: internal/component/engine/engine.go -- rollbackStart -->
<!-- test: cmd/ze/hub/plugin_stop_order_test.go TestRefusedSubsystemStartIsADaemonStopToThePlugins -->
<!-- source: internal/component/plugin/types.go -- ProcessSpawner -->
<!-- source: internal/component/plugin/manager/shutdown.go -- SealProcessAdmission, prepareProcessManager -->
<!-- source: internal/component/plugin/manager/manager.go -- GetProcessManager -->
<!-- source: internal/component/plugin/server/shutdown.go -- sealProcessAdmission -->
<!-- source: internal/component/plugin/manager/startup_runner.go -- SetStartupRunner, startAll -->
<!-- source: internal/component/plugin/manager/manager.go -- SpawnMore, StopAll -->

PluginManager does NOT:
- Run the 5-stage protocol (needs Server)
- Discover auto-load plugins (needs Stage 1 registration results)
- Wire subscriptions, commands, or DirectBridge

### What ends the startup

The hub holds no time limit of its own over the startup. Each wait on a plugin
has a limit in the plugin server, which knows what the plugin declared:

| Wait | Limit |
|------|-------|
| A handshake stage | The stage timeout without progress in the tier, or the largest `apply-budget` the tier declared for the configure stage ([Process protocol](../architecture/api/process-protocol.md), "Timeout") |
| A declared initializer | The stage timeout or the plugin's own `apply-budget`, the larger one |
| A routing activation at boot | 600 seconds, the longest budget a plugin may declare |

A limit in the hub beside them would end a start that the server still allows.
For example, `vpp` declares an `apply-budget` of 210 seconds. An operator who sets
`ze.plugin.stage.timeout` to zero or less turns the first two limits off.

The startup runner waits for the answer of the startup, so the startup is over when
`Engine.Start` returns. The later `WaitForStartupComplete` call in
`runYANGConfig` reads the published answer and waits for nothing.

SSH serves after the interfaces are up, before the last plugin has started, so a
commit, a `request reload` or a live restore can arrive during the startup. Each one
waits for the answer of the startup, and applies its change after it. The wait ends
earlier when the request itself ends. When the startup fails, the change is refused
with the cause.

No stop ends the startup. A signal and `request shutdown` wait until the startup has
finished, and then stop Ze in order. A plugin cannot be canceled while it starts: an
early stop would leave behind what it had begun, such as a running VPP.
<!-- source: cmd/ze/hub/startup_wait.go -- waitStartedForChange -->
<!-- source: cmd/ze/hub/main.go -- runYANGConfig -->
<!-- source: internal/component/plugin/server/startup_wire.go -- engineStartupSink.runStartupWire -->
<!-- source: internal/component/plugin/server/routing_activate.go -- sendBootRoutingActivate -->
<!-- test: cmd/ze/hub/startup_wait_test.go TestConfigChangeWaitsAsLongAsTheStartup, TestConfigChangeNamesTheStartupThatFailed, TestFailedStartRefusesAWaitingWrite -->
<!-- test: internal/component/plugin/server/routing_activate_test.go TestBootRoutingActivateThatNeverAnswersEndsTheStartup -->

### Phase 2: Protocol Handshake (Server owns)

Server receives spawned processes from PluginManager and runs the handshake:
- Computes dependency tiers
- Runs 5-stage protocol per tier (registration → config → capabilities → registry → ready)
- Resolves configured and explicit plugin selections, then discovers later auto-load sets
- Calls PluginManager.SpawnMore() for auto-loaded plugins
- Runs 5-stage for auto-loaded plugins
- Starts async RPC handlers after all tiers
- Signals reactor ready

**Routing protocols start after the reactor signal.** `signalStartupComplete`
signals the reactor through `Coordinator.SignalPluginStartupComplete`, then calls
`activateBootRoutingPlugins`. Each routing plugin starts its sessions from its
own `OnRoutingActivate` callback, so one protocol cannot replace the deferred
start of another. [Plugin system](plugin/plugin-system.md), "Boot stage
partitioning and routing activation", gives the order.
<!-- source: internal/component/plugin/coordinator.go -- Coordinator.SignalPluginStartupComplete -->
<!-- source: internal/component/plugin/server/startup.go -- signalStartupComplete -->
<!-- source: internal/component/plugin/server/routing_activate.go -- activateBootRoutingPlugins -->

For a plugin declaring started-handler, Stage 5 also joins the ordinary
runtime-ready callback after ready is acknowledged. The callback cannot run
until OnStarted succeeds. Existing dependency tiers therefore order initialized
resources: an interface plugin ordered after a data-plane owner configures its
interfaces only after that owner's initialization receipt.
<!-- source: internal/component/plugin/server/startup_driver.go -- runStartupHandshake -->

Server does NOT:
- Create ProcessManager (PluginManager owns it)
- Fork processes (PluginManager does it)
- Join processes itself (the process manager owns cleanup and the deadline)

## Component Ownership

```mermaid
flowchart TB
    subgraph PM["PluginManager (process lifecycle)"]
        PCM[ProcessManager]
        TLS[TLS Acceptor]
        SP[SpawnMore for auto-load]
    end

    subgraph Server["Server (API + protocol wiring)"]
        SC[StartupCoordinator per tier]
        PR[PluginRegistry]
        CI[CapabilityInjector]
        SM[SubscriptionManager]
        DP[Dispatcher]
        AL[Auto-load discovery]
    end

    PM -->|GetProcesses| Server
    Server -->|SpawnMore| PM
    Server --> SC
    Server --> PR
    Server --> CI
```

## Interface Changes

PluginManager gains process-management methods:

| Method | Purpose |
|--------|---------|
| `SetStartupRunner(fn)` | Bind complete protocol startup before StartAll |
| `StartAll(ctx, bus, config)` | Prepare process management and join the bound runner |
| `SpawnMore(configs) error` | Spawn additional plugins (auto-load) |
| `GetProcessManager()` | Server reads the shared process owner |
| `StopAll(ctx)` | Cancel startup, stop process resources and join the runner |

Server gains a handshake entry point:

| Method | Purpose |
|--------|---------|
| `StartWithContext(ctx)` | Begin discovery and the tiered protocol |
| `WaitForStartupComplete(ctx)` | Join the actual handshake and initialization outcome |

## Auto-Load Flow

Auto-load happens during Phase 2 because it depends on Stage 1 registration results:

```mermaid
sequenceDiagram
    participant S as Server
    participant PM as PluginManager
    participant REG as PluginRegistry

    Note over S: Explicit plugins complete Stage 1-5
    S->>REG: Which families are claimed?
    REG-->>S: claimed families
    S->>S: Compare with ConfiguredFamilies
    S->>S: Discover unclaimed → auto-load list

    S->>PM: SpawnMore(autoLoadConfigs)
    PM->>PM: Reuse shared ProcessManager
    PM-->>S: new processes

    Note over S: Auto-loaded plugins run Stage 1-5
```

## What Moves vs What Stays

| Component | Before | After |
|-----------|--------|-------|
| ProcessManager creation | Server.runPluginPhase | PluginManager.SpawnMore, first call |
| TLS acceptor setup | Server.runPluginPhase | PluginManager.SpawnMore |
| Process fork/goroutine | Server.runPluginPhase | PluginManager.SpawnMore |
| Tier computation | Server.runPluginPhase | Server.runPluginPhase |
| 5-stage protocol | Server.handleProcessStartupRPC | shared runStartupHandshake |
| Auto-load discovery | Server.runPluginStartup | Server.runPluginStartup |
| Auto-load spawning | Server.runPluginPhase | PluginManager.SpawnMore |
| Subscription wiring | Server | Server (unchanged) |
| Command registration | Server | Server (unchanged) |
| DirectBridge wiring | Server | Server (unchanged) |
| Process stop/cleanup | Server.cleanup | ProcessManager, with graph order selected by Server.cleanup |

## Stage 1 Registration: Config Transaction Fields

<!-- source: pkg/plugin/rpc/types.go -- DeclareRegistrationInput -->

Stage 1 (`declare-registration`) includes fields for the config transaction protocol:

| Field | Type | Purpose |
|-------|------|---------|
| `wants-config` | `[]string` | Config roots the plugin owns or watches (existing) |
| `verify-budget` | `int` | Estimated verify time in seconds (0 = trivial) |
| `apply-budget` | `int` | Estimated apply time in seconds (0 = trivial) |

Budgets are capped at 600 seconds. The engine uses the maximum across all participants
as the phase deadline. Plugins update their budgets in verify/apply ack events; the
engine stores updated values for the next transaction.

See `docs/architecture/config/transaction-protocol.md` for the full protocol.
