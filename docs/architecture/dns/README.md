# DNS Services Architecture

Parent: [Architecture Documentation](../README.md)

Design notes for the shared DNS server harness, authoritative plugins, recursive LAN resolver, and secure transports.

| Document | Summary |
|----------|---------|
| [as112.md](as112.md) | AS112 DNS sink answering RFC 7534 reverse zones and RFC 7535 DNAME |
| [geodns.md](geodns.md) | Source-address-aware authoritative DNS plugin |
| [lan-resolver.md](lan-resolver.md) | Caching recursive forwarder for LAN hosts behind Ze |
| [secure-transports.md](secure-transports.md) | DNS-over-TLS (RFC 7858), DNS-over-HTTPS (RFC 8484), and DNSSEC stub validation |
| [server-harness.md](server-harness.md) | Shared DNS listener, client-IP selection, and CIDR matching harness |
| [../resolve.md](../resolve.md) | Client-side DNS resolver, router server selection, and `resolv.conf` design decisions |
