# BGP Capabilities Plugin (`internal/component/bgp/plugins/capa`)

Owns the `bgp-capa` plugin: CLI and decoder registration for core BGP OPEN capabilities (multiprotocol, extended-nexthop, extended-message, asn4, add-path, and paths-limit). Does not own core wire capability parsing and OPEN packing (`internal/core/bgp/capability/`) or session negotiation (`internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/wire/capabilities.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/bgp-plugins.md` | Subsystem boundaries, capability decoder registration, and traps |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin codec dispatch |
| `docs/architecture/plugin/plugin-system.md` | `CapabilityCodes`, `SupportsCapa`, and `InProcessDecoder` registration fields |
| `docs/architecture/api/capability-contract.md` | External and in-tree capability plugin contract |
| `ai/rules/plugins.md` | Pure declarations and registration-based discovery rules |
| `standards/rfc/short/rfc5492.md` | BGP Capabilities Advertisement framing |
| `standards/rfc/short/rfc4760.md` | Multiprotocol Extensions capability (code 1) |
| `standards/rfc/short/rfc6793.md` | Four-Octet AS Number capability (code 65) |
| `standards/rfc/short/rfc7911.md` | ADD-PATH capability (code 69) |
| `standards/rfc/short/rfc8654.md` | Extended Message Support capability (code 6) |
| `standards/rfc/short/rfc8950.md` | Extended Next Hop Encoding capability (code 5) |

## Packages here

- `.` — `bgp-capa` plugin registration and core BGP capability JSON decode handlers.
