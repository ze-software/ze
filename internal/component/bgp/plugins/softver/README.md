# BGP Software Version Capability Plugin (`internal/component/bgp/plugins/softver`)

Owns the `bgp-softver` plugin: BGP Software Version capability (code 75, `draft-abraitis-bgp-version-capability`) configuration parsing, per-peer OPEN capability injection in both `draft` (bare UTF-8 string) and `legacy` (length-prefixed) encodings, and CLI capability decoding. Does not own generic OPEN capability packing or core capability parsing (`internal/core/bgp/capability/`).

## Primary design document (read first)

`docs/architecture/wire/capabilities.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/plugin/plugin-system.md` | Capability plugin registration fields (`CapabilityCodes`, `InProcessDecoder`, `ConfigRoots`) |
| `docs/architecture/plugin/plugin-relationships.md` | Capability plugin config-transaction participation and `DeclareCapabilitiesFrom` reload refusal |
| `docs/architecture/api/process-protocol.md` | Stage 3 capability injection and process boundary protocol |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |
| `standards/rfc/short/draft-abraitis-bgp-version-capability.md` | BGP Software Version capability (code 75) requirements and legacy encoding deviation note |
| `standards/rfc/short/rfc5492.md` | BGP Capabilities Advertisement framing and negotiation rules |

## Packages here

- `.` — `bgp-softver` plugin registration, draft/legacy software-version encoding, capability decoding, and config extraction.
- `yang` — Embedded compiled YANG schema augmenting BGP session capability configuration with `software-version` leaves.
