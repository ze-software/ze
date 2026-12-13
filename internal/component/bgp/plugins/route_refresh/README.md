# BGP Route Refresh Plugin (`internal/component/bgp/plugins/route_refresh`)

Owns the `bgp-route-refresh` plugin: Route Refresh (RFC 2918, capability code 2) and Enhanced Route Refresh (RFC 7313, capability code 70) capability decoding plus the daemon-side RPC handlers that send `ROUTE-REFRESH`, BoRR, EoRR, and soft-clear commands to BGP peers. Does not own RIB route storage or replay execution (`internal/component/bgp/plugins/rib/`) or wire message framing (`internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/api/capability-contract.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/wire/capabilities.md` | Wire format and negotiation rules for capability codes 2 (Route Refresh) and 70 (Enhanced Route Refresh) |
| `docs/architecture/api/commands.md` | RPC command registration and answer shapes for `refresh`, `borr`, `eorr`, and `clear soft` |
| `docs/architecture/api/process-protocol.md` | Refresh event delivery and plugin RPC wire protocol |
| `docs/architecture/plugin/plugin-relationships.md` | Capability plugin config-transaction participation (`DeclareAppliesNothing`) |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |
| `standards/rfc/short/rfc2918.md` | Route Refresh Capability for BGP-4 requirements |
| `standards/rfc/short/rfc7313.md` | Enhanced Route Refresh Capability (BoRR/EoRR) requirements |

## Packages here

- `.` — `bgp-route-refresh` plugin registration and capability decoding.
- `handler` — Built-in daemon RPC handlers for peer `refresh`, `borr`, `eorr`, and `clear-soft` commands.
- `yang` — Embedded compiled YANG schema for Route Refresh capability configuration and command RPCs.
