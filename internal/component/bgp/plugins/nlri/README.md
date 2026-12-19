# BGP NLRI Family Plugins (`internal/component/bgp/plugins/nlri`)

Owns the removable BGP multiprotocol NLRI address-family codec plugins (`evpn`, `flowspec`, `labeled`, `ls`, `mup`, `mvpn`, `rtc`, `srpolicy`, `vpls`, `vpn`): family registration, wire encoding and decoding, JSON/text rendering, RFC 7606 Section 5.4 typed-NLRI recognition, and config/CLI route parsing for each family. Does not own plain IPv4/IPv6 unicast/multicast `INET` codecs or generic NLRI framing/splitting leaf registries (`internal/core/bgp/nlri/`, `internal/core/family/`).

## Primary design document (read first)

`docs/architecture/wire/nlri.md`

## What to read before editing

| Document | Why |
|----------|-----|
| `ai/doors/system.md` | Platform-wide registration and boundary contracts |
| `docs/architecture/wire/nlri-evpn.md` | L2VPN EVPN (RFC 7432 / RFC 9136) route types and wire layout |
| `docs/architecture/wire/nlri-flowspec.md` | FlowSpec and FlowSpec-VPN (RFC 8955 / RFC 8956) component encoding and validation |
| `docs/architecture/wire/nlri-bgpls.md` | BGP-LS and BGP-LS-VPN (RFC 9552 / RFC 9514) NLRI, attributes, and RFC 9552 Section 8.2.2 receive validation |
| `docs/architecture/wire/bgpls-attribute-naming.md` | Canonical JSON naming for BGP-LS attribute code 29 TLVs |
| `docs/architecture/wire/qualifiers.md` | Shared RD, ESI, label stack, and qualifier wire/JSON representations |
| `docs/architecture/wire/mp-nlri-ordering.md` | Multiprotocol NLRI ordering and encoding context rules |
| `docs/architecture/plugin/plugin-system.md` | `InProcessNLRIDecoder`, `InProcessNLRIEncoder`, `InProcessConfigRouteParser`, and `AttributeJSONDecoders` hooks |
| `docs/architecture/bgp/README.md` | BGP engine architecture and plugin boundary overview |
| `ai/patterns/bgp-family.md` | Structural pattern for registering and wiring a BGP address family |
| `standards/rfc/short/rfc4760.md` | Multiprotocol Extensions for BGP-4 requirements |
| `standards/rfc/short/rfc7606.md` | Revised Error Handling for BGP UPDATE Messages (Section 5.4 typed NLRI discard) |
| `standards/rfc/short/rfc7911.md` | ADD-PATH four-octet Path Identifier framing requirements |

## Configured routes

A family with its own update grammar adds a case to the `nlri` payload
choice at each scope in `ze-bgp-conf.yang`. Its `register.go` calls
`nlriconfig.Register` for the same families as its route encoder. For example,
the FlowSpec plugin stores `port [ 80 443 ]` as two members of the `port`
leaf-list. The encoder receives the compact arguments when Ze builds a route.
See `../../nlriconfig/fields.go` for named fields and `srpolicy/payload.go` for
ordered lists of paths and segments.

## Packages here

- `evpn` — `bgp-nlri-evpn` plugin (`l2vpn/evpn`, RFC 7432, RFC 9136), EVPN route types 1-5, overlay index, and RFC 7606 recognition.
- `evpn/yang` — Embedded compiled YANG schema for EVPN configuration syntax.
- `flowspec` — `bgp-nlri-flowspec` plugin (`ipv4/flow`, `ipv6/flow`, `ipv4/flow-vpn`, `ipv6/flow-vpn`, RFC 8955, RFC 8956), FlowSpec wire/text codecs and config route builder.
- `flowspec/yang` — Embedded compiled YANG schema for FlowSpec configuration syntax.
- `labeled` — `bgp-nlri-labeled` plugin (`ipv4/mpls-label`, `ipv6/mpls-label`, RFC 8277) labeled-unicast NLRI codec and Compatibility withdrawal handling.
- `ls` — `bgp-nlri-ls` plugin (`bgp-ls/bgp-ls`, `bgp-ls/bgp-ls-vpn`, RFC 7752/9552, RFC 9085, RFC 9514) and BGP-LS attribute code 29 JSON decoders.
- `mup` — `bgp-nlri-mup` plugin (`ipv4/mup`, `ipv6/mup`, `draft-ietf-bess-mup-safi`), MUP route codecs, SRv6 locator checks, and RFC 7606 recognition.
- `mup/yang` — Embedded compiled YANG schema for MUP configuration syntax.
- `mvpn` — `bgp-nlri-mvpn` plugin (`ipv4/mvpn`, `ipv6/mvpn`, RFC 6514) multicast VPN NLRI codec and RFC 7606 recognition.
- `mvpn/yang` — Embedded compiled YANG schema for MVPN configuration syntax.
- `rtc` — `bgp-nlri-rtc` plugin (`ipv4/rtc`, RFC 4684) Route Target Constraint NLRI codec.
- `srpolicy` — `bgp-nlri-srpolicy` plugin (`ipv4/sr-policy`, `ipv6/sr-policy`, RFC 9830) SR-Policy NLRI codec, splitter, and Tunnel Encapsulation (code 23) JSON decoder.
- `srpolicy/yang` — Embedded compiled YANG schema for SR-Policy configuration syntax.
- `vpls` — `bgp-nlri-vpls` plugin (`l2vpn/vpls`, RFC 4761, RFC 4762) VPLS NLRI codec.
- `vpls/yang` — Embedded compiled YANG schema for VPLS configuration syntax.
- `vpn` — `bgp-nlri-vpn` plugin (`ipv4/mpls-vpn`, `ipv6/mpls-vpn`, RFC 4364, RFC 4659) IPVPN NLRI codec.
