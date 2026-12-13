# gNMI Server (`internal/component/gnmi`)

Owns Ze's gNMI gRPC server exposing YANG-modeled configuration and operational state (`Capabilities`, `Get`, `Set`, `Subscribe`), path translation, authentication (`secret`/`user` modes and `"gnmi"` login service registration), TLS setup, Prometheus metrics, `show gnmi` operational state, and gNMI doctor checks. Does not own the hub listener lifecycle or reload refusal checks (`cmd/ze/hub/`) or the underlying YANG schema compiler and tree store (`internal/component/config/`).

## Primary design document (read first)

- `docs/architecture/api/architecture.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/api-surfaces.md` | External API contracts, auth/TLS rules, and `ze_gnmi` feature-gate boundaries |
| `docs/guide/gnmi.md` | Operator-facing gNMI configuration, paths, auth modes, and TLS behavior |
| `docs/architecture/config/yang-config-design.md` | YANG schema model and config tree read/write semantics served by gNMI |
| `docs/architecture/pki/tls-listeners.md` | TLS certificate resolution and listener security rules |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration for gNMI |
| `docs/architecture/plugin/feature-gates.md` | `ze_gnmi` compile-out boundaries |
| `ai/digests/api-ipc.md` | End-to-end API surface and command dispatch flow |
| `ai/patterns/registration.md` | Login service, doctor check, and command registration patterns |
| `ai/rules/user-facing-errors.md` | Operator error contract for gNMI status and config errors |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | gNMI gRPC server (`Capabilities`, `Get`, `Set`, `Subscribe`), path mapping, auth/TLS, panic guard, metrics, `show gnmi`, login service registration, and doctor checks |
| `yang` | Embeds and registers the gNMI configuration and command YANG schema module |
