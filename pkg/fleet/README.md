# Fleet Shared Types (pkg/fleet)

Owns the public, shared wire and domain types for Ze fleet management: device name key validation, raw config version hashing, SHA-1 config sync hash chains, deterministic line diffs and patches, managed config RPC envelopes, inventory and health report payloads, and metric sample vocabulary. Does not own the fleet hub or agent runtime (`internal/component/managed/`) or the fleet web UI (`internal/component/web/fleetui/`).

## Primary design document (read first)

- `docs/architecture/fleet-config.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Public `pkg/` contract rules (types, fields, and wire bytes are consumed outside this repository) |
| `docs/architecture/fleet-interface.md` | Fleet management interface and device communication architecture |
| `docs/architecture/fleet-alarms.md` | Fleet alarm and health reporting semantics |
| `docs/architecture/fleet-interface-history.md` | Fleet metric and interface history design |
| `ai/rules/go-standards.md` | Go naming, invariants, and constructor rules |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | Public fleet management types: config version hashing, SHA-1 hash chain, line diff/patch, RPC envelopes, the messages and bounds of the command relay, inventory/health reports, device names, and metric sample types |
