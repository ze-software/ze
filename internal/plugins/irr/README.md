# IRR Owner Plugin (internal/plugins/irr)

Owns all Internet Routing Registry (IRR) dataset fetching, refresh scheduling, persistent storage, and `irr/dataset-stored` notifications for Ze. Consumers (`bgp-filter-irr`, `firewall-irr`) read stored prefix lists and declare interest rather than fetching directly; does not own the underlying WHOIS/RADB client library (`internal/component/resolve/irr/`).

## Primary design document (read first)

`docs/architecture/irr-owner.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration, process-boundary, and persistent state-store contracts |
| `ai/doors/system-plugins.md` | System-plugin tier boundaries, declarations, traps, and gates |
| `docs/architecture/resolve.md` | Shared resolver and IRR/PeeringDB query client used by this plugin |
| `docs/architecture/bgp/filter-irr.md` | BGP IRR import-filter consumer that subscribes to stored datasets |
| `docs/architecture/firewall/firewall-irr.md` | Firewall IRR set consumer that subscribes to stored datasets |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration, startup stages, SDK state RPCs, and config apply |
| `docs/architecture/api/commands.md` | Command registration and YANG RPC dispatch |
| `docs/architecture/doctor-and-health-checks.md` | Readiness checks and doctor diagnostic codes |
| `docs/guide/irr-filtering.md` | Operator configuration and CLI reference for IRR filtering |
| `ai/rules/plugins.md` | Plugin ownership, pure declarations, and process-boundary rules |

## Packages here

- `.` -- IRR owner plugin lifecycle, `system irr` configuration, refresh scheduler, persistent dataset store, interest tracking, CLI command handlers, completion, metrics, and doctor checks.
- `yang` -- Embedded compiled YANG command (`ze-irr-cmd.yang`) and configuration (`ze-irr-conf.yang`) schemas for IRR.
