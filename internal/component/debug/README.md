# Granular Debug Schema Registry (internal/component/debug)

Owns the shared YANG schema registry for granular runtime debug flags and scopes (`internal/component/debug/yang`), allowing subsystems to register their valid debug flag names and scope kinds via `init()` without central enumeration. Does not own the `debug` CLI toggle plugin (`internal/plugins/debug`) or the structured log filter handler (`internal/core/slogutil`).

## Primary design document (read first)

- `docs/architecture/diagnostics/debug-filtering.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration-over-enumeration and compile-tag contracts |
| `ai/doors/hub-engine.md` | Covering coarse door for daemon diagnostics and support components |
| `ai/patterns/debug-registration.md` | Step-by-step pattern for registering a subsystem's debug YANG module, flags, and scopes |
| `ai/patterns/registration.md` | Self-registration via `init()` without central switch tables |
| `ai/rules/config.md` | YANG schema conventions for subsystem modules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `yang` | Registry of debug YANG modules (`RegisterModule`) and prefix-based validation (`HasModule`, `ValidateFlag`, `ValidateScope`, `FlagsFor`) |
