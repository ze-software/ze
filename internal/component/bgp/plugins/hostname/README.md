# BGP Hostname Capability Plugin (`internal/component/bgp/plugins/hostname`)

Owns the `bgp-hostname` plugin: BGP FQDN / Hostname capability (code 73, `draft-walton-bgp-hostname-capability`) configuration parsing, per-peer OPEN capability injection, and wire capability decoding. Does not own core OPEN capability parsing or `Negotiated.PeerFQDN` display storage (`internal/core/bgp/capability/`).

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
| `standards/rfc/short/draft-walton-bgp-hostname-capability.md` | BGP FQDN / Hostname capability (code 73) requirements |
| `standards/rfc/short/rfc5492.md` | BGP Capabilities Advertisement framing and negotiation rules |

## Packages here

- `.` — `bgp-hostname` plugin registration, FQDN capability encoding/decoding, and config extraction.
- `yang` — Embedded compiled YANG schema augmenting BGP session capability configuration with hostname/domain leaves.
