# Open Source Network OS comparison

A source-backed comparison of Ze, VyOS, freeRtr, osvbng and Teraplane as router operating systems rather than only BGP implementations. osvbng is a broadband gateway for internet providers, so many general router features are outside its purpose. Teraplane is a packet engine with BGP inside. FRR or BIRD can run beside it for other routing protocols.

 [Network OS](https://ze-software.net/release/master/compare/nos/) [BGP daemons](https://ze-software.net/release/master/compare/bgp/) [OSPF and IS-IS](https://ze-software.net/release/master/compare/igp/) [Overview](https://ze-software.net/release/master/compare/nos/) [Routing](https://ze-software.net/release/master/compare/nos/routing/) [Interfaces](https://ze-software.net/release/master/compare/nos/interfaces/) [Security](https://ze-software.net/release/master/compare/nos/security/) [Services](https://ze-software.net/release/master/compare/nos/services/) [Management](https://ze-software.net/release/master/compare/nos/management/) [Platform](https://ze-software.net/release/master/compare/nos/platform/) [Observability](https://ze-software.net/release/master/compare/nos/observability/) [Architecture](https://ze-software.net/release/master/compare/nos/architecture/) [Products](https://ze-software.net/release/master/compare/nos/products/)

**AI wrote this comparison.** We apologise for any mistakes. [Report one](https://github.com/ze-software/ze/issues) and we will correct it. Ze is pre-release: a yes for Ze means the feature exists, not that production use has proven it.

**Last reviewed 31 December 2026.** [Download CSV](https://ze-software.net/data/comparisons/nos.csv) · [Download JSON](https://ze-software.net/data/comparisons/nos.json)

Hover over a finding or select its info button for the review date, the sources and any explanation. The CSV includes review dates where available. A blank date means no individual review was recorded. Project links give background.

The snapshots vary in age. A later release may add or change a feature. We reviewed sources and documentation without running the routers for this comparison.

**Source snapshots and scope of the comparison**

| Project | Source snapshot | What we checked |
| --- | --- | --- |
| Ze | [3451913435](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/) · 21 December 2026 | Configuration, protocol implementations and appliance tools. Some answers with a later date cite a newer commit in their source link |
| VyOS | [vyos-1x db29bdc8](https://github.com/vyos/vyos-1x/tree/db29bdc899e4b4c27569d3c5705839b924393fe6/) · 17 October 2026 and [vyos-build 92fd6f15](https://github.com/vyos/vyos-build/tree/92fd6f152629c8f0708c56c7de5529dbb8af80dd) | Commands, templates, services and image builds. Answers dated 2026-12-28 cite [vyos-1x ef64e150](https://github.com/vyos/vyos-1x/tree/ef64e150dd0f0e805ecc8e8894f9a47cc77af0c9/) and [vyos-build a25e1fed](https://github.com/vyos/vyos-build/tree/a25e1fed462e9cefa78d578c390c883a8e6b6a30/) of that day |
| freeRtr | [1b428214](https://codeberg.org/mc36/freeRtr/src/commit/1b42821451236764ac3653ba246771e962a6a69f/) · 28 December 2026, for answers of that date, and [ceb9f05b](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/) · 25 March 2026 for the others | Router classes, configuration, image recipes and test cases |
| osvbng | [v1.2.0, 4d972156](https://github.com/veesix-networks/osvbng/tree/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/) · 28 December 2026 | Manual, configuration models, control plane, user plane agent, packages and tests |
| Teraplane | [46ab7f6f](https://github.com/atoonk/teraplane/tree/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/) · 28 December 2026, and its [manual](https://teraplane.mintlify.app/) as published on 29 December 2026 | Manual, configuration model, packet engine, management API and tests |

**VyOS review.** Claude Opus 5.6, an AI model, reviewed the VyOS answers on 28 December 2026 against the VyOS commits of the same day. It checked every No, Partial and Unclear answer in the source and skimmed the others. It did not run VyOS. The answers it changed are dated 2026-12-28. The others keep their earlier review date and cite the October commits.

**freeRtr review.** Claude Opus 5.6, an AI model, reviewed the freeRtr answers on 28 December 2026 against commit [1b428214](https://codeberg.org/mc36/freeRtr/src/commit/1b42821451236764ac3653ba246771e962a6a69f/) of the same day. It checked every answer other than Yes in the source and skimmed the Yes answers. It did not run freeRtr. The answers it changed are dated 2026-12-28 and cite that commit. The others keep their earlier review date and cite commit ceb9f05b of 25 March 2026.

**osvbng review.** Claude Opus 5.6, an AI model, reviewed the osvbng answers on 29 December 2026 against release [1.2.0](https://github.com/veesix-networks/osvbng/tree/4d9721563f01cf0a9ea182192aa5ee96e69f2b8f/) of 28 December 2026. It read the manual and the source and did not run osvbng. Most answers cite the manual. A No that says "we searched" rests on a search of the manual and the source.

The evidence tables on the section pages cover Ze, VyOS and freeRtr only. For osvbng and Teraplane, each answer in the main tables has its own source.

**Teraplane review.** Claude Opus 5.6, an AI model, reviewed the Teraplane answers on 29 December 2026 against commit [46ab7f6f](https://github.com/atoonk/teraplane/tree/46ab7f6f7c3a43c37a889d334bb5019b96fd6932/) of 28 December 2026. It read the manual and the source and did not run Teraplane. The project has no release yet, and its manual has no version, so a manual page can change after this review. A No that says "we searched" rests on a search of the manual and the source.

Teraplane does not include FRR or BIRD. Where its manual or tests show a protocol running through one of them, the answer is **Partial** and names that software.

For VyOS, a configuration entry shows what operators can request. The [BGP schema](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/interface-definitions/protocols_bgp.xml.in) and [FRR template](https://github.com/vyos/vyos-1x/blob/db29bdc899e4b4c27569d3c5705839b924393fe6/data/templates/frr/bgpd.frr.j2) describe the settings. The [package recipe](https://github.com/vyos/vyos-build/blob/92fd6f152629c8f0708c56c7de5529dbb8af80dd/scripts/package-build/frr/package.toml#L12-L20) selects [FRR 9d7b378b80fe](https://github.com/FRRouting/frr/blob/9d7b378b80fed4e5f8cb9107a3c806e367379383/bgpd/bgp_open.c#L1759-L1799). The FRR findings here apply to that source revision. We did not examine the packages in a running image. The [BGP comparison](https://ze-software.net/release/master/compare/bgp/) examines FRR 10.7.1 separately. Links to the VyOS rolling manual describe the online documentation at review time.

## Status legend

**Yes** means the documentation or implementation shows the named operation. **Partial** identifies a limited implementation. **No** applies to the operation, version and scope shown in the cell. A missing manual entry alone is inconclusive. **Unclear** means the evidence is incomplete. **Not checked** means the review did not cover that combination. **N/A** means the operation does not apply to the product's role. In the evidence tables, “Present” means we found the named mechanism. “Not found” records an inconclusive search.

Ze is pre-release. A **Yes** for Ze means the feature is implemented. Unless the [feature status page](https://ze-software.net/release/master/reference/feature-status/) lists it as Supported, it is experimental, including where a cell does not say so. The first release supports two data planes, the Linux kernel and VPP. It excludes guest containers. A documented implementation alone does not establish production readiness.

## How the routers are managed

- **VyOS** is a configuration engine. It translates configuration into settings for Linux, FRR and other services, and does not implement the protocols itself. Its image builder packages the system as an appliance based on Debian and can run tests in a virtual machine.
- **freeRtr** implements routing and services itself, in Java. It exposes a CLI and NETCONF, generates YANG from command help and can export forwarding tables to other data planes.
- **osvbng** is a broadband gateway. Its own Go programs and VPP plugins run the subscriber sessions. FRR runs the routing protocols and VPP forwards the packets. One control plane can serve several user planes. Its configuration uses YANG, over gNMI, NETCONF and a command-line client.
- **Teraplane** forwards packets in its own program, outside the Linux network stack. BGP runs inside that program. FRR or BIRD can run beside it, and Teraplane copies the routes that they install in Linux. One text configuration has a candidate, commit and rollback, through a command-line client and a REST API on the same computer.
- **Ze** implements the protocols itself, in Go. It uses YANG for configuration and registered commands for the CLI, web and API clients. The Linux kernel is the forwarding target for the first release.

The matrices summarize each task. Open the evidence tables on each page for configuration names, source files and limitations.

## Scope FAQ

**Which limitations matter when choosing a router?**

In a VRF, which Ze calls a network instance, Ze supports connected routes, static routes (including BFD-tracked next hops and `next-table` lookup redirection), IS-IS, OSPF, unicast BGP (`ipv4/unicast` and `ipv6/unicast`), L3VPN PE `route-distinguisher` and `route-target` (`import`, `export`, `both`, `allow-ce`) distribution over `ipv4/mpls-vpn`, `ipv6/mpls-vpn`, and MPLS `[transport, vpn]` label stacking for CE BGP and non-BGP VRFs, cross-VRF route leaking (`import { from <instance> }` over EventBus and zero-copy BGP-to-BGP inside `bgp-rib`), management listeners (SSH, web, looking glass, gRPC, gNMI, MCP, and Prometheus), and outbound management clients (RADIUS, TACACS+, NTP, syslog, DNS, IRR, RPKI, and BMP sender), while non-unicast BGP families inside a VRF (EVPN, FlowSpec) and L3VPN inter-AS Option A/B/C ASBR are not available yet. VyOS and freeRtr both expose VRF configuration. For remote changes, Ze and VyOS support a timer that reverts an unconfirmed change. A freeRtr rollback session reverts its changes when the connection drops or the idle timeout closes it.

For a deployment decision, check the release, platform, protocol role and forwarding path you need. For example, Ze can exchange EVPN routes and configure a VXLAN tunnel separately. It cannot program the tunnel from those routes.
