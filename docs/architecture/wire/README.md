# Wire Format Architecture

Parent: [Architecture Documentation](../README.md)

Byte-level wire specifications and encoding strategies for BGP, IS-IS, L2TPv2, OSPFv2, and OSPFv3.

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
