# IS-IS Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for Ze's native Layer-2 IS-IS engine from leaf domain types through SPF, dual-stack IPv6, and diagnostics.

| Document | Summary |
|----------|---------|
| [isis-1-types.md](isis-1-types.md) | Leaf IS-IS domain types for ISO/IEC 10589, RFC 5305, and RFC 5308 |
| [isis-3-l2-transport.md](isis-3-l2-transport.md) | Raw Layer-2 socket transport, ISO multicast groups, and circuit lifecycle |
| [isis-4-component-config.md](isis-4-component-config.md) | Plugin registration, YANG config resolution, defaults, and validation |
| [isis-5-adjacency.md](isis-5-adjacency.md) | Per-interface circuits, hello sender, and neighbor adjacency state machine |
| [isis-6-lsdb.md](isis-6-lsdb.md) | Per-level LSP store, own-LSP origination, freshness, aging, and refresh |
| [isis-7-flooding.md](isis-7-flooding.md) | SRM-driven reliable flooding, CSNP and PSNP exchange, and pending requests |
| [isis-8-dis-broadcast.md](isis-8-dis-broadcast.md) | Broadcast-LAN DIS election, pseudo-node LSPs, and LAN CSNP cadence |
| [isis-9-spf-rib.md](isis-9-spf-rib.md) | Per-level SPF computation and route install to the kernel FIB |
| [isis-10-auth.md](isis-10-auth.md) | Cleartext, HMAC-MD5, and HMAC-SHA PDU authentication and key chains |
| [isis-11-redistribution.md](isis-11-redistribution.md) | Bidirectional IS-IS route redistribution into and out of LSPs |
| [isis-12-ipv6.md](isis-12-ipv6.md) | Single-topology IPv6 (RFC 5308) TLVs, shared SPF extraction, and RIB install |
| [isis-13-cli-diag-interop.md](isis-13-cli-diag-interop.md) | IS-IS show and clear commands, web views, and diagnostics |
