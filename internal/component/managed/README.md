# Managed Configuration Client (`internal/component/managed`)

Owns the edge-side managed configuration and fleet client: outbound TLS connection to the central hub, configuration fetch and local persistent cache for partition resilience, config-changed notification handling, reconnect backoff, heartbeat and metric sample reporting, alarm resync, audit receipts, divergence detection, fleet CLI/RPC commands (`show fleet`, alarms, devices, divergence, history, reports), and doctor checks. The hub-side serving listener, device registry, alarms, history, and audit store live in the sibling `hub/` package (`internal/component/managed/hub/`, wired by `cmd/ze/hub/managed_server.go`). Does not own shared wire envelopes (`pkg/fleet/`) or the fleet web UI (`internal/component/web/fleetui/`).

## Primary design document (read first)

- `docs/architecture/fleet-config.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide `pkg/fleet` contract, registration, and process-boundary rules |
| `docs/architecture/fleet-alarms.md` | Fleet alarm lifecycle, resync semantics, and alarm commands |
| `docs/architecture/fleet-interface.md` | Fleet management API and UI integration expectations |
| `docs/architecture/api/commands.md` | Command registry, YANG RPC contracts, and answer shapes for fleet commands |
| `docs/architecture/doctor-and-health-checks.md` | Managed-client readiness doctor checks and diagnostic codes |
| `docs/guide/fleet-config.md` | Operator configuration and provisioning workflow for managed edges |
| `ai/digests/hub-engine.md` | How managed config fetch and push integrate with daemon boot and reload |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Managed client connection, TLS, reconnect backoff, config fetch/cache, the wait of a device whose hub has no configuration for it, heartbeat, sample/report producers, alarm resync, audit receipts, divergence/fleet RPC handlers, the limit on what a hub may run on the device, the slots and the answers of the commands a hub sends, the hub alarm of a device that lets its hub run nothing, and doctor checks |
| `hub` | Hub-side managed TLS listener, config service, device registry, held-config tracking, hash chain store, alarms, metric history, audit store, visibility scope, sample-source collector, and doctor health |
| `yang` | Embeds and registers the managed/fleet command YANG schema module |
