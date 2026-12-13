# BGP Route Server Plugin (`internal/component/bgp/plugins/rs`)

Owns the `bgp-rs` plugin: RFC 7947 IXP route-server dissemination role ownership, `bgp-rs:transparency` opaque-attribute preservation export filter, RFC 7947 control-community selective forwarding, per-source worker queues, peer-up replay and withdrawal inventory, FlowSpec/RPKI validation-change relays, source-policy lifecycle coordination, `show bgp rs` commands, and doctor checks. Does not own the reactor-native RS fast-path writer (`internal/component/bgp/reactor/forward_rs.go`) or Adj-RIB-In/Loc-RIB storage (`internal/component/bgp/plugins/adj_rib_in/`, `internal/component/bgp/plugins/rib/`).

## Primary design document (read first)

`docs/architecture/bgp/structural-forwarding.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/plugin/rib-storage-design.md` | Retained membership, source lifetimes, source-policy ownership, and compact withdrawal storage |
| `docs/architecture/rib-transition.md` | Dissemination-role ownership model and cached msg-id forwarding |
| `docs/architecture/plugin/plugin-system.md` | `RelaysOnRSFastPath`, `FencesLiveForwards`, `SignalsSessionReady`, and `FilterInsertions` |
| `docs/architecture/plugin/plugin-relationships.md` | `bgp-gr/retention` bus ordering, config transaction participation, and startup tiers |
| `docs/architecture/api/capability-contract.md` | Cache control and opaque-attribute preservation treatment contract |
| `docs/architecture/api/process-protocol.md` | Source-policy lifecycle, event settlement, and plugin RPC protocol |
| `docs/architecture/api/commands.md` | `show bgp rs` proxy command declarations |
| `docs/architecture/doctor-and-health-checks.md` | Replay-store config check and RS lifecycle runtime diagnostics |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |
| `standards/rfc/short/rfc7947.md` | Internet Exchange BGP Route Server requirements |
| `standards/rfc/short/rfc7948.md` | Internet Exchange BGP Route Server Operations |

## Packages here

- `.` — `bgp-rs` plugin runtime, transparency filter, control-community filtering, per-source workers, peer-up replay and withdrawal store, validation relays, source-policy ownership, show command, and doctor checks.
- `yang` — Embedded compiled YANG schema for `bgp route-server` configuration and show commands.
