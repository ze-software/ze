# Open Source Network OS comparison

A source-backed comparison of Ze, VyOS, and freeRtr as router operating systems rather than only BGP implementations.

 [Network OS](https://ze-software.net/release/master/compare/nos/) [BGP daemons](https://ze-software.net/release/master/compare/bgp/) [OSPF and IS-IS](https://ze-software.net/release/master/compare/igp/) [Overview](https://ze-software.net/release/master/compare/nos/) [Routing](https://ze-software.net/release/master/compare/nos/routing/) [Interfaces](https://ze-software.net/release/master/compare/nos/interfaces/) [Security](https://ze-software.net/release/master/compare/nos/security/) [Services](https://ze-software.net/release/master/compare/nos/services/) [Management](https://ze-software.net/release/master/compare/nos/management/) [Platform](https://ze-software.net/release/master/compare/nos/platform/) [Observability](https://ze-software.net/release/master/compare/nos/observability/) [Architecture](https://ze-software.net/release/master/compare/nos/architecture/) [Products](https://ze-software.net/release/master/compare/nos/products/)

**AI wrote this comparison.** We apologise for any mistakes. [Report one](https://github.com/ze-software/ze/issues) and we will correct it. Ze is pre-release: a yes for Ze means the feature exists, not that production use has proven it.

**Last reviewed 27 December 2026.** [Download CSV](https://ze-software.net/data/comparisons/nos.csv) · [Download JSON](https://ze-software.net/data/comparisons/nos.json)

Hover over a finding or select its info button for the review date, the sources and any explanation. The CSV includes review dates where available. A blank date means no individual review was recorded. Project links give background.

The snapshots vary in age. A later release may add or change a feature. We reviewed sources and documentation without running the routers for this comparison.

**Source snapshots and scope of the comparison**

| Project | Source snapshot | What we checked |
| --- | --- | --- |
| Ze | [3451913435](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/) · 21 December 2026 | Configuration, protocol implementations and appliance tools |
| VyOS | [vyos-1x db29bdc8](https://github.com/vyos/vyos-1x/tree/db29bdc899e4b4c27569d3c5705839b924393fe6/) · 17 October 2026 and [vyos-build 92fd6f15](https://github.com/vyos/vyos-build/tree/92fd6f152629c8f0708c56c7de5529dbb8af80dd) | Commands, templates, services and image builds |
| freeRtr | [ceb9f05b](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/) · 25 March 2026 | Router classes, configuration, image recipes and test cases |

For VyOS, a configuration entry shows what operators can request. The [BGP schema](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/protocols_bgp.xml.in) and [FRR template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/bgpd.frr.j2) describe the settings. The [package recipe](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/frr/package.toml#L12-L20) selects [FRR 9d7b378b80fe](https://github.com/FRRouting/frr/blob/9d7b378b80fed4e5f8cb9107a3c806e367379383/bgpd/bgp_open.c#L1759-L1799). The FRR findings here apply to that source revision. We did not examine the packages in a running image. The [BGP comparison](https://ze-software.net/release/master/compare/bgp/) examines FRR 10.7.1 separately. Links to the VyOS rolling manual describe the online documentation at review time.

## Status legend

**Yes** means the documentation or implementation shows the named operation. **Partial** identifies a limited implementation. **No** applies to the operation, version and scope shown in the cell. A missing manual entry alone is inconclusive. **Unclear** means the evidence is incomplete. **Not checked** means the review did not cover that combination. **N/A** means the operation does not apply to the product's role. In the evidence tables, “Present” means we found the named mechanism. “Not found” records an inconclusive search.

Ze is pre-release. A **Yes** for Ze means the feature is implemented. Unless the [feature status page](https://ze-software.net/release/master/reference/feature-status/) lists it as Supported, it is experimental, including where a cell does not say so. The first release excludes the VPP data plane and guest containers. A documented implementation alone does not establish production readiness.

## How the routers are managed

- **VyOS** is a configuration engine. It translates configuration into settings for Linux, FRR and other services, and does not implement the protocols itself. Its image builder packages the system as an appliance based on Debian and can run tests in a virtual machine.
- **freeRtr** implements routing and services itself, in Java. It exposes a CLI and NETCONF, generates YANG from command help and can export forwarding tables to other data planes.
- **Ze** implements the protocols itself, in Go. It uses YANG for configuration and registered commands for the CLI, web and API clients. The Linux kernel is the forwarding target for the first release.

The matrices summarize each task. Open the evidence tables on each page for configuration names, source files and limitations.

## Scope FAQ

**Which limitations matter when choosing a router?**

In a VRF, which Ze calls a network instance, Ze supports connected routes, static routes (including BFD-tracked next hops), IS-IS, OSPF, unicast BGP (`ipv4/unicast` and `ipv6/unicast`), and management listeners (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus), while cross-VRF route leaking, outbound management clients, and non-unicast BGP families in a VRF (EVPN, L3VPN, FlowSpec) are not available yet. VyOS and freeRtr both expose VRF configuration. For remote changes, Ze and VyOS support a timer that reverts an unconfirmed change. The freeRtr session-drop safeguard uses a different trigger.

For a deployment decision, check the release, platform, protocol role and forwarding path you need. For example, Ze can exchange EVPN routes and configure a VXLAN tunnel separately. It cannot program the tunnel from those routes.
