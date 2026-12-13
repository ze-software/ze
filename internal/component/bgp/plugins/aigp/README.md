# BGP AIGP Plugin (`internal/component/bgp/plugins/aigp`)

Owns the `bgp-aigp` plugin registration and RFC 7311 Accumulated IGP Metric (AIGP) attribute presentation. Does not own session policy, metric accumulation, or metric-triggered forwarding (`internal/component/bgp/reactor/`), or best-path comparison (`internal/component/bgp/plugins/rib/`).

## Primary design document (read first)

`docs/architecture/route-selection.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, process-split rules, and verification gates |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin coordination |
| `docs/architecture/plugin/plugin-system.md` | Plugin registration fields, logger configuration, and lifecycle |
| `docs/architecture/wire/attributes.md` | Path attribute wire format and encoding rules |
| `ai/rules/plugins.md` | Pure declarations and registration-based discovery rules |
| `standards/rfc/short/rfc7311.md` | Accumulated IGP Metric attribute specification and rules |

## Packages here

- `.` — `bgp-aigp` plugin registration, logger wiring, and SDK lifecycle entry point.
