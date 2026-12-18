# Wire Format Architecture

Parent: [Architecture Documentation](../README.md)

Primary design document for the core BGP wire and leaf-vocabulary subsystem (`internal/core/bgp`), plus byte-level wire specifications and encoding strategies for BGP, IS-IS, L2TPv2, OSPFv2, and OSPFv3.

## Core BGP Leaf Layer (`internal/core/bgp`)

`internal/core/bgp` holds pure BGP wire codecs, capability/attribute/NLRI registries, encoding contexts, and shared vocabularies with no configuration lifecycle and no imports from `internal/component/` (enforced by `./le arch tier check`). Keeping these packages in `internal/core/` allows always-on consumers (MRT, `sysrib`, FIB backends, CLI/config tooling) to classify BGP message types, FSM states, route actions, and ASNs even when `internal/component/bgp` compiles out without `ze_bgp`.

### Buffer-First Wire Writer (`wire`)

All hot-path wire encoders implement `BufWriter` / `CheckedBufWriter` (`WriteTo(buf, off) int`) and write directly into caller-owned pooled buffers (`SessionBuffer`) instead of returning freshly allocated `[]byte` slices. See [buffer-writer.md](buffer-writer.md) and [../buffer-architecture.md](../buffer-architecture.md).

<!-- source: internal/core/bgp/wire/writer.go -- BufWriter, CheckedBufWriter, SessionBuffer, NewSessionBuffer -->

### Encoding Contexts and Capabilities (`context`, `capability`)

Each BGP session maintains two directional `EncodingContext` values (`DirectionRecv`, `DirectionSend`) capturing capability-dependent wire framing: 4-byte ASN width, extended message size (RFC 8654), per-family ADD-PATH, and negotiated address families. `ContextRegistry` interns each unique context into a compact `ContextID` so the forwarding path checks wire compatibility in O(1). `capability` parses, encodes, and reconciles RFC 5492 OPEN capabilities. See [../encoding-context.md](../encoding-context.md) and [capabilities.md](capabilities.md).

<!-- source: internal/core/bgp/context/context.go -- EncodingContext, NewEncodingContext, DirectionRecv, DirectionSend -->
<!-- source: internal/core/bgp/context/registry.go -- ContextID, ContextRegistry, NewRegistry, Registry -->
<!-- source: internal/core/bgp/capability/capability.go -- Code, CodeMultiprotocol, CodeASN4, CodeAddPath -->

### Path Attributes and Registries (`attribute`)

`attribute` defines RFC 4271 and extension path attribute codes, header flags, wire encoders/parsers, AS_PATH/AS4_PATH reconciliation (`AS4PathFor`, `ReconcileASPathFamily`), communities, and MP_REACH next-hop profiles (`RegisterMPNextHopProfile`). Every recognized attribute registers its code, display name, and required Optional/Transitive `FlagsSpec` together through `RegisterName` so RFC 7606 Section 3.c flag validation derives from one declaration. See [attributes.md](attributes.md).

<!-- source: internal/core/bgp/attribute/attribute.go -- AttributeCode, RegisterName, RegisterNameOnly -->
<!-- source: internal/core/bgp/attribute/as4.go -- AS4PathFor, ReconcileASPathFamily, AS4AggregatorFor -->

### NLRI Encoding, Splitting, and Validation Registries (`nlri` and sub-packages)

`nlri` defines the `NLRI` wire interface, ADD-PATH path-ID helpers, Route Distinguisher framing, and iterators. Its sub-packages isolate per-family wire rules behind registries:

- `nlri/nlrisplit`: per-family NLRI framing splitters and canonical route-identity keys (`PrefixKeyFunc`, `GetPrefixKey`, `keyEVPN`, `keyMUP`, `keyVPLS`) shared by the engine and RIB plugins.
- `nlri/nlrisyntax` and `nlri/nlritype`: per-family RFC 7606 Section 5.3 syntax and Section 5.4 route-type recognition registries.
- `nlri/bgpls` and `nlri/flowspec`: BGP-LS TLV constants and RFC 8955 FlowSpec precedence comparison.

See [nlri.md](nlri.md), [nlri-evpn.md](nlri-evpn.md), [nlri-flowspec.md](nlri-flowspec.md), [nlri-bgpls.md](nlri-bgpls.md), [qualifiers.md](qualifiers.md), and [../rib/unified-locrib.md](../rib/unified-locrib.md).

<!-- source: internal/core/bgp/nlri/nlri.go -- NLRI, HasPathID, SplitPathID, WriteNLRI -->
<!-- source: internal/core/bgp/nlri/nlrisplit/nlrisplit.go -- Splitter -->
<!-- source: internal/core/bgp/nlri/nlrisplit/prefix_key.go -- PrefixKeyFunc, GetPrefixKey -->
<!-- source: internal/core/bgp/nlri/nlrisplit/evpn_key.go -- keyEVPN -->
<!-- source: internal/core/bgp/nlri/nlrisplit/mup_key.go -- keyMUP -->
<!-- source: internal/core/bgp/nlri/nlrisplit/vpls_key.go -- keyVPLS -->

### Shared Always-On Vocabularies and Event Contracts

The remaining leaf packages under `internal/core/bgp/` define pure types shared across the BGP engine, BGP plugins, and non-BGP consumers without creating component dependencies: `asn` (RFC 5396 AS notation), `aspathmatch` (`show rib bgp` AS-path pattern and regexp matcher grammar and evaluation), `attrmatch` (COMMUNITIES membership and ORIGIN matching predicates), `busparticipant` (YANG participant paths), `configop` (BGP config operation labels), `doctorcode` (BGP doctor codes one BGP package registers and another reports), `events` (BGP event namespace/types), `fsmstate` (RFC 4271/4273 state codes), `msgtype` (RFC 4271 message type codes), `ribevents` (RIB replay/recovery/FlowSpec event contracts), `routeaction` (typed route verbs), and `sourcepolicy` (source-policy transaction ledger).

## Wire Format Documents

| Document | Summary |
|----------|---------|
| [attributes.md](attributes.md) | BGP path attribute wire layouts and 4-byte ASN encoding |
| [bgpls-attribute-naming.md](bgpls-attribute-naming.md) | Draft naming convention for BGP-LS attribute TLVs |
| [buffer-writer.md](buffer-writer.md) | Buffer-writing architecture avoiding temporary slice allocations |
| [capabilities.md](capabilities.md) | BGP OPEN capability wire layouts and mode enforcement |
| [isis.md](isis.md) | IS-IS PDU and TLV wire codec per ISO/IEC 10589 and extensions |
| [l2tp.md](l2tp.md) | L2TPv2 header, AVP, challenge-response, and hidden-AVP wire format |
| [messages.md](messages.md) | BGP message header, OPEN, UPDATE, KEEPALIVE, and NOTIFICATION wire layouts |
| [mp-nlri-ordering.md](mp-nlri-ordering.md) | Wire ordering rules for `MP_REACH_NLRI` and `MP_UNREACH_NLRI` |
| [nlri.md](nlri.md) | BGP NLRI wire parsing, encoding, and ADD-PATH path identifiers |
| [nlri-bgpls.md](nlri-bgpls.md) | BGP-LS (AFI 16388, SAFI 71 and 72) NLRI wire format per RFC 9552 |
| [nlri-evpn.md](nlri-evpn.md) | EVPN (AFI 25, SAFI 70) NLRI wire format per RFC 7432 |
| [nlri-flowspec.md](nlri-flowspec.md) | FlowSpec (SAFI 133 and 134) NLRI wire format per RFC 8955 |
| [ospf.md](ospf.md) | OSPFv2 packet and LSA wire codec byte layouts |
| [ospfv3.md](ospfv3.md) | OSPFv3 (RFC 5340) IPv6 wire codec and raw transport layout |
| [qualifiers.md](qualifiers.md) | NLRI qualifier wire formats (Route Distinguisher, labels, ESI) |
| [rfc7606-relay-shape.md](rfc7606-relay-shape.md) | Enforcing RFC 7606 Section 5.1 one NLRI-bearing field per relayed UPDATE |
| [update-packing.md](update-packing.md) | BGP UPDATE message packing strategy |
