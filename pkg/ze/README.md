# Public Engine Interfaces (pkg/ze)

Owns the public Go interfaces that define the boundary between the Ze core engine and subsystems or plugins: `Engine`, `ConfigProvider`, `PluginManager`, `Subsystem`, and `EventBus`. Does not own concrete engine, hub, or plugin-manager implementations (`internal/component/engine/`, `internal/component/plugin/`, `cmd/ze/hub/`).

## Primary design document (read first)

- `docs/architecture/plugin/component-boundaries.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Public `pkg/` contract rules, subsystem vs plugin distinction, and dependency direction |
| `docs/architecture/plugin/plugin-system.md` | Plugin lifecycle, communication patterns, and cross-boundary value types |
| `docs/architecture/hub-architecture.md` | How the hub wires concrete implementations behind `pkg/ze` interfaces |
| `docs/architecture/module-tiers.md` | Module tier boundaries and allowed imports |
| `ai/rules/architecture.md` | Package placement and dependency direction rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Public core interfaces (`Engine`, `ConfigProvider`, `PluginManager`, `Subsystem`, `EventBus`) imported by components, plugins, and external extensions |
