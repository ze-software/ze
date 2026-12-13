# Control-Plane Policing (internal/plugins/copp)

Owns Ze's Control-Plane Policing (`copp`) plugin that reads `control-plane-protection` and configured BGP neighbor addresses, translates them into managed firewall input tables rate-limiting host-bound BGP TCP/179 connections, registers config-time firewall table builders and doctor checks, and embeds the `ze-copp-conf` YANG module (`yang`). Does not own the firewall dataplane backends (`internal/component/firewall`, `internal/plugins/firewall`) or BGP session management (`internal/component/bgp`).

## Primary design document (read first)

- `docs/architecture/traffic/cp-survival-2-copp-port179.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and compile-tag contracts |
| `ai/doors/system-plugins.md` | Edge-tier plugin placement, SDK config apply, and traps (nil parsed config) |
| `ai/doors/forwarding.md` | Firewall backend verification, data-plane selectors, and table ownership |
| `ai/digests/firewall.md` | End-to-end firewall table registration, lowering, and apply flow |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Rule 2b table reservation and config-time table builder contracts |
| `docs/architecture/doctor-and-health-checks.md` | Doctor check and diagnostic code registration conventions |
| `docs/guide/firewall.md` | Operator-facing firewall and control-plane policing behavior |
| `ai/rules/plugins.md` | Plugin self-containment and declaration obligations |

## Packages here

| Package | Responsibility |
|---------|----------------|
| `.` | CoPP policy parsing, `firewall.Table` translation, config-time table builder, firewall table reservation, doctor checks, and plugin registration |
| `yang` | Embeds and registers the control-plane policing (`ze-copp-conf`) configuration YANG schema module |
