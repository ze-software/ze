# BGP Graceful Restart Plugin (`internal/component/bgp/plugins/gr`)

Owns the `bgp-gr` plugin: RFC 4724 Graceful Restart (capability code 64) and RFC 9494 Long-Lived Graceful Restart (capability code 71) capability injection, restart-state tracking, stale-route retention and purge coordination with `bgp-rib`, and LLGR ingress/egress filter procedures. Does not own BGP session transport or End-of-RIB wire framing (`internal/component/bgp/reactor/`) or route storage (`internal/component/bgp/plugins/rib/`).

## Primary design document (read first)

`docs/architecture/api/capability-contract.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/guide/graceful-restart.md` | Operator behavior, restart-time and LLGR configuration, and filter semantics |
| `docs/architecture/wire/capabilities.md` | Wire format and negotiation rules for capability code 64 (GR) and code 71 (LLGR) |
| `docs/architecture/route-selection.md` | Stale-route depreference rules (`LLGR_STALE`) during best-path selection |
| `docs/architecture/plugin/plugin-relationships.md` | `bgp-gr/retention` bus ordering and reverse-dependency peer-state delivery |
| `docs/architecture/plugin/rib-storage-design.md` | Retained-source commands and validation cleanup between `bgp-gr`, `bgp-rib`, and `bgp-adj-rib-in` |
| `docs/architecture/doctor-and-health-checks.md` | Config and runtime doctor checks (`bgp-gr-capability`, `bgp-gr-forwarding-state-always`, `bgp-gr-runtime`) |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `standards/rfc/short/rfc4724.md` | Graceful Restart Mechanism for BGP requirements |
| `standards/rfc/short/rfc9494.md` | Long-Lived Graceful Restart (LLGR) requirements |

## Packages here

- `.` — `bgp-gr` plugin runtime, GR/LLGR capability declaration and decoding, restart/retention state machine, LLGR ingress/egress filters, and doctor checks.
- `yang` — Embedded compiled YANG schema augmenting BGP peer and group configuration with Graceful Restart and LLGR leaves.
