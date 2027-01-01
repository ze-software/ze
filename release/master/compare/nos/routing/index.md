# Routing and control plane

48 entries across 5 products, each with a source or an explanation.

 [Network OS](https://ze-software.net/release/master/compare/nos/) [BGP daemons](https://ze-software.net/release/master/compare/bgp/) [OSPF and IS-IS](https://ze-software.net/release/master/compare/igp/) [Overview](https://ze-software.net/release/master/compare/nos/) [Routing](https://ze-software.net/release/master/compare/nos/routing/) [Interfaces](https://ze-software.net/release/master/compare/nos/interfaces/) [Security](https://ze-software.net/release/master/compare/nos/security/) [Services](https://ze-software.net/release/master/compare/nos/services/) [Management](https://ze-software.net/release/master/compare/nos/management/) [Platform](https://ze-software.net/release/master/compare/nos/platform/) [Observability](https://ze-software.net/release/master/compare/nos/observability/) [Architecture](https://ze-software.net/release/master/compare/nos/architecture/) [Products](https://ze-software.net/release/master/compare/nos/products/)

**AI wrote this comparison.** We apologise for any mistakes. [Report one](https://github.com/ze-software/ze/issues) and we will correct it. Ze is pre-release: a yes for Ze means the feature exists, not that production use has proven it.

- **Ze** Implements the routing protocols itself, in Go. In the first release, the Linux kernel forwards the packets.
- **VyOS** Configures existing Unix services, such as FRR for routing, and ships them as an immutable appliance based on Debian. It does not implement the protocols itself. Its Yes means that VyOS can configure the feature.
- **freeRtr** Implements the routing protocols and services itself, in Java.
- **osvbng** A broadband gateway for internet providers. Its own Go programs and VPP plugins run the subscriber sessions, FRR runs the routing protocols, and VPP forwards the packets.
- **Teraplane** A software router for Linux. One Go program holds its own packet engine, BGP and the management API. FRR or BIRD can run beside it for other routing protocols.

 Find in this page

## Routing and control plane matrix
