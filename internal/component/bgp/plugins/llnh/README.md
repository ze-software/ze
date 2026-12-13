# BGP Link-Local Next-Hop Capability Plugin (`internal/component/bgp/plugins/llnh`)

Owns the `bgp-llnh` plugin: Link-Local Next-Hop capability (code 77, `draft-ietf-idr-linklocal-capability`) configuration validation, per-peer OPEN capability injection, and capability decoding, including refusing peers that enable the capability without a configured link-local address. Does not own MP_REACH_NLRI next-hop encoding or RFC 7606 receive validation (`internal/core/bgp/attribute/`, `internal/component/bgp/message/`, `internal/component/bgp/reactor/`).

## Primary design document (read first)

`docs/architecture/wire/capabilities.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `docs/architecture/plugin/plugin-system.md` | Capability plugin registration fields (`CapabilityCodes`, `FatalOnConfigError`, `InProcessConfigVerifier`) |
| `docs/architecture/plugin/plugin-relationships.md` | Capability plugin config-transaction participation and reload refusal |
| `docs/architecture/api/process-protocol.md` | Stage 3 capability injection and process boundary protocol |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/doors/bgp-plugins.md` | BGP plugin boundaries, process-split rules, traps, and verification gates |
| `standards/rfc/short/draft-ietf-idr-linklocal-capability.md` | Link-Local Next-Hop capability (code 77) procedures and validation rules |
| `standards/rfc/short/rfc2545.md` | BGP-4 Multiprotocol Extensions for IPv6 next-hop encoding rules |
| `standards/rfc/short/rfc5492.md` | BGP Capabilities Advertisement framing and negotiation rules |

## Packages here

- `.` — `bgp-llnh` plugin registration, link-local capability declaration, config verification, and decoding.
- `yang` — Embedded compiled YANG schema augmenting BGP session capability configuration with `link-local-nexthop`.
