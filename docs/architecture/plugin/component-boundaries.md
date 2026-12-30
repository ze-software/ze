# Component Boundaries: the four interfaces

`plugin.Server` was one object spanning six concerns: plugin lifecycle, event
subscription, event dispatch, RPC routing, BGP hooks and startup coordination.
Three unrelated things were called "Hub". The bus was not content-agnostic: it
carried `BGPHooks` callbacks and typed event constants. This page holds the
model that replaced it.

`docs/architecture/core-design.md` Section 19 carries the resulting import
hierarchy, one row per component. This page carries the decisions behind it.

## The four components

| Interface | Implementation |
|-----------|----------------|
| `ze.Engine` | `internal/component/engine/engine.go` (supervisor, startup and shutdown ordering) |
| `ze.ConfigProvider` | `internal/component/config/provider.go` |
| `ze.PluginManager` | `internal/component/plugin/manager/manager.go` |
| `ze.Subsystem` | implemented by each subsystem |

<!-- source: pkg/ze/engine.go -- Engine -->
<!-- source: pkg/ze/config.go -- ConfigProvider -->
<!-- source: pkg/ze/plugin.go -- PluginManager -->
<!-- source: pkg/ze/subsystem.go -- Subsystem -->

**The interfaces are public, in `pkg/ze/`, not in `internal/`.** External
plugins depend on them.

**A subsystem is not a plugin, and neither is a subtype of the other.** The BGP
daemon is a subsystem: it owns TCP and the FSM. `bgp-rib`, `bgp-rs` and `bgp-gr`
are plugins.

`Engine.Start` starts the plugin manager, then every subsystem in registration
order, then runs the one callback bound with `Engine.OnStarted`. The callback
is last so that nothing is told the daemon started while a subsystem is still
to start: the hub binds to it the release of the plugins' post-startup
callback (`docs/architecture/hub-architecture.md`, "Startup Sequence"). A Start
that fails stops what it started and never runs the callback. `OnStarted`
refuses a nil callback, a second binding and a binding after Start.
<!-- source: internal/component/engine/engine.go -- Start, OnStarted, rollbackStart -->
<!-- test: internal/component/engine/started_callback_test.go TestStartRunsStartedCallbackAfterEverySubsystem -->
<!-- test: internal/component/engine/started_callback_test.go TestStartFailureNeverRunsStartedCallback -->

`Engine.Stop` visits every subsystem in reverse registration order, then the
plugin manager. A failure never skips the next owner. Its returned error keeps
every cleanup cause, so the hub can report an unclean stop with the complete
diagnosis. A repeated Stop performs no cleanup and returns nil.
<!-- source: internal/component/engine/engine.go -- Stop -->

`Engine.Reload` calls every registered subsystem once, in registration order,
with the same context and config provider. A subsystem failure does not prevent
later subsystems from reloading. The returned error retains each failure with
its subsystem name and is nil only when every reload succeeds. A stopped Engine
refuses a reload.

The hub reloads through `Engine.BeginReload`, which returns one `ReloadAttempt`:
`Apply` reloads the subsystems and `Rollback` undoes that attempt alone. The hub
rejects a failed reload and calls `Rollback` once the provider holds the prior
configuration, so the rollback also reaches every subsystem that runs. A
`Rollback` does nothing when its attempt was never applied, and is refused when
a later attempt was applied, so it never undoes the work of another reload.

The registration says whether the boot depends on a subsystem, and the Engine
knows no name. `RegisterSubsystem` is for one that holds the boot: its refusal
fails `Start`. `RegisterOptionalSubsystem` is for one that can stay down, as
L2TP and PPPoE can. When it refuses, `Start` goes on, the started callback
still runs, and the Engine hands the refusal to the callback given at
registration, which the hub uses to report the service. A canceled start is
rolled back in either case. While such a subsystem is down:

| Call | Result |
|------|--------|
| `Reload` answers nil | It is up, and the callback gets nil |
| `Reload` answers `ze.ErrSubsystemNotConfigured` | It stays down, the reload is not refused, and the callback gets nil: nothing asks for it |
| `Reload` answers `ze.ErrSubsystemAwaitsRestart` | It stays down, and the reload is not refused. The callback gets the refusal again if it last got nil |
| `Reload` answers another error | It stays down, and the reload is refused |
| `ReloadAttempt.Rollback` | It is left alone, and the report returns to what it was before the attempt. One that this attempt brought up is stopped and reported down again. One that this attempt stopped is brought up again, and when it refuses it stays down and is reported with that refusal. One that an earlier reload brought up keeps running |
| `Stop` | It is stopped too, because it can hold a cleanup its start could not finish |

A `Stop` that fails still leaves the subsystem down. `Rollback` answers its
error once, and the Engine's own `Stop` calls the subsystem again.

The revert of a `commit confirmed` is the one reload that a refusal of such a
subsystem does not always refuse. The configuration from before the trial can
be the one the subsystem could not start on, and the operator can need the
revert to reach the router again. The hub says so with
`Engine.BeginTrialReload`, which takes the number of the trial and whether this
reload takes it back:

| The subsystem before the trial | A revert it refuses |
|--------------------------------|---------------------|
| Down, and the trial brought it up | It is stopped and reported down with the new refusal, and the revert goes on |
| Down, and it still is | It stays down and is reported with the new refusal, and the revert goes on |
| Running | The revert is refused, it keeps running, and the window tries again |

The last row holds because stopping a subsystem that ran before the trial would
end its sessions and would not restore the state from before the trial either.

When a revert, or the undo of one, leaves such a subsystem down, the report
gives the refusal of the configuration then in force, because its fix is a
command on that configuration. The callback can therefore get a second refusal
with no nil between, and the hub replaces the finding of `ze doctor` instead of
adding one. A subsystem that waits for a restart, as L2TP does, is not tried
again before it: its report keeps the refusal from the start, whatever
configuration is in force.

When the window has used its retries, a restart of Ze reverts the commit before
it reads the configuration, and the boot leaves down only what cannot start.

Every other way back to an older configuration is an ordinary reload, and a
refusal refuses it: the commit of a revision that `rollback <N>` or `load` put
into the editor, a restore from a backup and a managed push. The undo of a failed reload is
`ReloadAttempt.Rollback`, in the table above.

A `Start` that answers an error has tried to release everything it opened. A
release that failed is in the error or in the log. L2TP keeps the tunnels and
sessions whose kernel cleanup is not finished, and `Stop` retries them. PPPoE
releases each access once and does not retry it.
<!-- source: internal/component/engine/engine.go -- BeginTrialReload, registration.staysDown, registration.putDown -->
<!-- source: cmd/ze/hub/main_reload.go -- runReloadContext -->
<!-- source: internal/component/l2tp/session_retirement.go -- retainStoppedReactorsLocked -->
<!-- test: internal/component/engine/optional_subsystem_test.go TestTrialRevertPutsRaisedSubsystemBackDown, TestTrialRevertKeepsSubsystemThatRanBefore, TestFailedStopLeavesSubsystemDownAndIsTold -->
<!-- test: internal/component/engine/optional_subsystem_test.go TestTrialRevertGoesOnWhileSubsystemIsDown, TestRollbackThatCannotStartReportsConfigInForce, TestRollbackPutsBackReplacedRefusal -->
<!-- source: cmd/ze/hub/bng_start_refused.go -- subsystemAvailability, replaceServiceNotStarted -->
<!-- test: cmd/ze/hub/bng_start_refused_test.go TestSubsystemAvailabilityReplacesEarlierRefusal -->
<!-- test: cmd/ze/hub/bng_trial_revert_test.go TestConfirmedCommitThatRaisedPPPoEIsReverted, TestEarlyReloadFailureKeepsRaisedPPPoE -->
<!-- source: internal/component/engine/engine.go -- RegisterOptionalSubsystem, Start, Reload, BeginReload, ReloadAttempt -->
<!-- source: pkg/ze/subsystem.go -- Subsystem, ErrSubsystemAwaitsRestart, ErrSubsystemNotConfigured -->
<!-- test: internal/component/engine/optional_subsystem_test.go TestRollbackKeepsSubsystemOfEarlierReload -->
<!-- test: internal/component/engine/optional_subsystem_test.go TestReloadReportsDownSubsystemOnlyWhileConfigured -->
<!-- test: internal/component/engine/optional_subsystem_test.go TestOptionalRefusalKeepsTheStart -->
<!-- test: internal/component/engine/optional_subsystem_test.go TestReloadOfSubsystemThatIsDown -->
<!-- source: cmd/ze/hub/main_reload.go -- doReload, rollbackReload -->

## The Bus was deleted, not kept beside the stream system

The model started at five components. The fifth, a content-agnostic Bus with
byte payloads and hierarchical `/` topics, duplicated the stream event system in
`plugin/server/dispatch.go`. Both gave in-process pub/sub with fan-out. The
stream system already had schema-validated event types, DirectBridge zero-copy
for internal plugins, and TLS delivery to external plugins. The Bus had none of
those and was never fully wired: about 14 production call sites used it, and
most were unfinished.

The Bus was absorbed into the stream system behind a public `ze.EventBus`
interface backed by `Server.Emit` and `Server.Subscribe`. The API shapes mapped
one to one, so the migration was mechanical: `Publish` to `Emit`, `Subscribe` to
`Subscribe`, and a topic string to a `(namespace, event-type)` pair.

Calling the `unsubscribe` function returned by `Subscribe` marks the
subscription retired and removes the handler without blocking. Dispatch checks
that retired mark immediately before calling each handler in its snapshot, so a
subscription retired before its turn in an in-progress dispatch is skipped. An
invocation already running when `unsubscribe` returned finishes, and a call
whose check passed just before `unsubscribe` returned also runs, because
blocking in `unsubscribe` would deadlock self-unsubscribing handlers and callers
holding a lock the handler takes; subscribers that replace or close state their
handler reads guard that state under their own lock.
<!-- source: pkg/ze/eventbus.go -- EventBus -->
<!-- source: internal/component/plugin/server/engine_event.go -- Emit, Subscribe, engineEventSubscribers.dispatch -->
<!-- source: internal/core/events/events.go -- namespace and event type registry -->

## What this buys

- A new subsystem is added by implementing `ze.Subsystem` and registering with
  the Engine. No plumbing.
- Plugins talk through `ze.EventBus`. No plugin package imports another.
- `internal/component/plugin/` imports nothing from `internal/component/bgp/`
  or from any subsystem.
- `ConfigProvider` is the single authority for config. The editor, the web UI,
  subsystems and plugins all use it.
- DirectBridge is invisible through the interface. An in-process plugin
  dispatches through the bridge hot path and an external one takes the stream
  RPC path.
- One pub/sub backbone instead of two, and one import for an external plugin
  author.

## What cost the most

Eliminating `BGPHooks` touched the most code: every event-publishing path moved
from callback injection to a direct publish. The Engine phase was the highest
risk, because the new startup sequence changed component initialization order.
Wiring the extracted components into the production startup path was
substantially more work than extracting the implementations.

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| "the code should only import subsystem/plugin which are used": a package imports a component or a plugin only to use its service, never to read that component's config | Importing a component to learn what its config says. The component registers a function that answers the question, and the reader calls the registry | ca2ccb3a2b | 2026-10-21 |

No check enforces this decision yet. The check is owed by
`plan/post-release/engineering/spec-subsystem-declared-fact.md`.
