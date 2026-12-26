# Managed Hub Server (`internal/component/managed/hub`)

Owns the hub-side managed configuration and fleet server: dedicated TLS
listener accepting remote managed clients, per-client configuration fetch and
diff/full replay negotiation, SHA-1 hash chain tracking, held-config storage,
device registry and snapshot persistence, inventory/health/sample report
receivers, fleet metric history, alarm engine and episode store, fleet audit
log, per-device visibility scope projection, and managed hub doctor health
codes. Does not own the edge-side managed client or fleet CLI commands
(`internal/component/managed`), the daemon command dispatcher
(`internal/component/plugin/server`), shared wire envelopes (`pkg/fleet/`), or
the fleet web UI (`internal/component/web/fleetui/`).

## Primary design document (read first)

- `docs/architecture/fleet-config.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide `pkg/fleet` contract, registration, and process-boundary rules |
| `docs/architecture/fleet-alarms.md` | Fleet alarm kinds, cause hierarchy, occurrence identity, and durable retention |
| `docs/architecture/fleet-interface.md` | Fleet management API and UI integration expectations |
| `docs/architecture/doctor-and-health-checks.md` | Managed hub readiness doctor checks, event codes, and diagnostic codes |
| `docs/architecture/core-design.md` | Component boundary hierarchy (Section 19) keeping `managed/hub` independent of `plugin/server` |
| `ai/digests/hub-engine.md` | How `cmd/ze/hub` wires `ManagedServer` into daemon startup, reload, and shutdown |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` (`hub`) | Hub-side managed TLS server, config service, device registry, held-config tracking, hash chain store, alarms, metric history, audit store, visibility scope, sample-source collector, and doctor health |
