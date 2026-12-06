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
its subsystem name and is nil only when every reload succeeds. The hub rejects
a failed reload and calls the Engine again with the restored provider, so that
rollback also reaches every registered subsystem.
<!-- source: internal/component/engine/engine.go -- Reload -->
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
