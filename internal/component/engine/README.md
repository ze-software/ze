# Engine Supervisor (internal/component/engine)

Owns the protocol-agnostic top-level `Engine` supervisor implementing `pkg/ze.Engine`: it composes `ze.EventBus`, `ze.ConfigProvider`, and `ze.PluginManager`, manages registered `ze.Subsystem` lifecycles in deterministic startup/rollback/reverse-shutdown order, coordinates config reload, and fires the `OnStarted` hook once all registered subsystems are up. Must hold zero knowledge of BGP or any concrete routing protocol or plugin.

## Primary design document (read first)

- `docs/architecture/plugin/component-boundaries.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Public `pkg/ze` interface contracts and protocol-agnostic core boundaries |
| `ai/digests/hub-engine.md` | Step-by-step boot, reload, and shutdown flow calling `engine.Engine` |
| `docs/architecture/plugin-manager-wiring.md` | Interaction between `PluginManager` startup tiers and `Engine.Start` |
| `docs/architecture/plugin/plugin-system.md` | Five-stage plugin lifecycle and post-startup readiness contract |
| `docs/architecture/hub-architecture.md` | Historical hub context and startup readiness invariants (read its status header first) |
| `ai/rules/architecture.md` | Component tier rules and dependency direction |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Protocol-agnostic `Engine` supervisor implementing `ze.Engine` (`RegisterSubsystem`, `RegisterOptionalSubsystem`, `OnStarted`, `Start`, `Reload`, `BeginReload`, `BeginTrialReload`, `Stop`) and the `ReloadAttempt` the hub applies and rolls back (`Apply`, `Rollback`) |
