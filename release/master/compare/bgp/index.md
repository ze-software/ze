# BGP implementation comparison

A feature comparison of open source BGP daemon implementations. This page keeps the BGP-specific matrix separate from the full Network OS comparison.

 [Network OS](https://ze-software.net/release/master/compare/nos/) [BGP daemons](https://ze-software.net/release/master/compare/bgp/) [OSPF and IS-IS](https://ze-software.net/release/master/compare/igp/) [Overview](https://ze-software.net/release/master/compare/bgp/) [Address families](https://ze-software.net/release/master/compare/bgp/address-families/) [Core protocol](https://ze-software.net/release/master/compare/bgp/core/) [Policy](https://ze-software.net/release/master/compare/bgp/policy/) [Best path](https://ze-software.net/release/master/compare/bgp/selection/) [Security](https://ze-software.net/release/master/compare/bgp/security/) [Monitoring](https://ze-software.net/release/master/compare/bgp/monitoring/) [API](https://ze-software.net/release/master/compare/bgp/api/) [Operations](https://ze-software.net/release/master/compare/bgp/operations/) [Management](https://ze-software.net/release/master/compare/bgp/management/) [Projects](https://ze-software.net/release/master/compare/bgp/projects/)

**AI wrote this comparison.** We apologise for any mistakes. [Report one](https://github.com/ze-software/ze/issues) and we will correct it. Ze is pre-release: a yes for Ze means the feature exists, not that production use has proven it.

**Last reviewed 31 December 2026.** [Download CSV](https://ze-software.net/data/comparisons/bgp.csv) · [Download JSON](https://ze-software.net/data/comparisons/bgp.json)

Hover over a finding or select its info button for the review date, the sources and any explanation. The CSV includes review dates where available. A blank date means no individual review was recorded. Project links give background.

The tables use the versions below. A project may have changed since its snapshot. We reviewed documentation and source without running the daemons.

**Versions, sources and status legend**

For an unclear finding, the explanation identifies what the sources leave unresolved. A scenario describes the operation its authors intended to exercise. We name a result only where the project reports one. The original comparison drew in part on [rustbgpd’s comparison](https://github.com/lance0/rustbgpd/blob/cda640153c42f68668d7ff35bf0006892a0b44e7/docs/COMPARISON.md).

| Project | Evidence used for this review |
| --- | --- |
| Ze | [3451913435](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/features/bgp-protocol.md) (2026-12-21), pre-release. Most features are experimental. Check the [feature status](https://ze-software.net/release/master/reference/feature-status/) before deployment. |
| BIRD | [3.4.1](https://bird.nic.cz/doc/bird-3.4.1.html) and [2.20.1](https://bird.nic.cz/doc/bird-2.20.1.html) (both released 2026-11-30). The [release history](https://bird.nic.cz/news/) dates 2.0.0 to December 2017 and 3.0.0 to December 2024. |
| FRR | Release 10.7.1 (2026-08-31): [BGP](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst), [route maps](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/routemap.rst) and [BFD](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bfd.rst) |
| OpenBGPD | OpenBSD 7.8 (2025-10-22): [daemon](https://man.openbsd.org/OpenBSD-7.8/bgpd.8), [configuration](https://man.openbsd.org/OpenBSD-7.8/bgpd.conf.5) and [control commands](https://man.openbsd.org/OpenBSD-7.8/bgpctl.8) |
| GoBGP | Development commit [e7967171](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/README.md) (2026-10-22), after release 4.10.0. [CLI](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/cli-command-syntax.md) and [policy](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/policy.md) |
| bio-rd | Development commit 14a8de96 (2026-03-19), after release 0.1.10: [RFC list](https://github.com/bio-routing/bio-rd/blob/14a8de966e8b3f488a207aa0d02454a447ed5c99/RFCs.md), [BGP settings](https://github.com/bio-routing/bio-rd/blob/14a8de966e8b3f488a207aa0d02454a447ed5c99/Documentation/user/config/bgp.md) and [policy](https://github.com/bio-routing/bio-rd/blob/14a8de966e8b3f488a207aa0d02454a447ed5c99/Documentation/user/config/policy.md) |
| ExaBGP | Development commit [c0ed0b13](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/README.md) (2026-12-20), after release 5.0.15. We consulted the [command reference](https://github.com/Exa-Networks/exabgp/wiki/Command-Reference) on the review date. |
| RustyBGP | Development commit 34925722 (2026-11-29), after release 0.2.0: [features and Linux integration](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/README.md) and [configuration](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/docs/configuration.md) |
| rustbgpd | Development commit f1264993 (2026-12-21), after release 0.88.0: [feature tour](https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/explanation/feature-tour.md), [RFC notes](https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/reference/rfc-notes.md) and [limits](https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/reference/limitations.md) |
| freeRtr | Commits [1b428214](https://codeberg.org/mc36/freeRtr/src/commit/1b42821451236764ac3653ba246771e962a6a69f/) (2026-12-28), for answers dated 2026-12-28, and ceb9f05b (2026-03-25) for the others: [project overview](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/readme.md) and [recorded feature tests](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.ftr) |

Newer versions existed on the review date: GoBGP 4.12.0, and OpenBSD 8.0 with portable OpenBGPD 9.3. The tables do not cover them.

**BIRD review.** Claude Opus 5.6, an AI model, reviewed the BIRD answers on 28 December 2026 against releases 2.20.1 and 3.4.1. It checked every answer of No, Partial, N/A or Not checked in the source and skimmed the others. It did not run BIRD. The answers it changed are dated 2026-12-28.

**FRR review.** Claude Opus 5.6, an AI model, reviewed the FRR answers on 28 December 2026 against release 10.7.1. It checked every answer of No, Partial, Unclear or Not checked in the source and skimmed the others. It did not run FRR. The answers it changed are dated 2026-12-28.

**freeRtr review.** Claude Opus 5.6, an AI model, reviewed the freeRtr answers on 28 December 2026 against commit [1b428214](https://codeberg.org/mc36/freeRtr/src/commit/1b42821451236764ac3653ba246771e962a6a69f/) of the same day. It checked every answer other than Yes in the source and skimmed the Yes answers. It did not run freeRtr. The answers it changed are dated 2026-12-28 and cite that commit. The others keep their earlier review date and cite commit ceb9f05b of 25 March 2026.

Words in brackets after an answer name its limit or its condition. A cell with only a description records a design choice, not an answer.

**Yes** means the documentation or implementation shows the named operation. **Partial** identifies a limited implementation. **No** applies to the operation, version and scope shown in the cell. A missing manual entry alone is inconclusive. **Unclear** means the evidence is incomplete. **Not checked** means the review did not cover that combination, or the sources did not settle it. The cell says which. **N/A** means the operation does not apply to the product's role. The same rules apply to every product. Where the evidence for Ze left a doubt, Ze has the lower answer.

Treat a Ze feature as Experimental unless the [feature status page](https://ze-software.net/release/master/reference/feature-status/) says Supported.

The comparison covers BGP behavior. [Network OS](https://ze-software.net/release/master/compare/nos/) covers router services, management access, DNS, flow export and system diagnostics. [IGP](https://ze-software.net/release/master/compare/igp/) covers OSPF and IS-IS.

## Where Ze is behind today

- **Confederations** are missing. [BIRD](https://bird.nic.cz/doc/bird-3.4.1.html), [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst), [GoBGP](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/bgp-confederation.md), [RustyBGP](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/README.md), [ExaBGP](https://github.com/Exa-Networks/exabgp/blob/c0ed0b135e07c03cb855da7b3b3516b3b7ef0726/doc/RFC_COMPLIANCE.md#L1794-L1825) and [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/rtr.ftr#L3186) support them.
- **Notification GR** is missing in Ze. [GoBGP](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/graceful-restart.md), [RustyBGP](https://github.com/osrg/rustybgp/blob/34925722b46ebc0a052fde81a356849410cc7ed8/daemon/src/event/mod.rs#L7965-L7995) and [rustbgpd](https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/explanation/feature-tour.md) support it. [OpenBGPD](https://man.openbsd.org/OpenBSD-7.8/bgpd.conf.5#announce) supports it with a setting that is off by default. [FRR 10.7.1](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst#L1084-L1098) enables the N-bit by default. Retaining routes across an administrative reset requires the N-bit and disabling `bgp hard-administrative-reset`.
- **The minimum route advertisement interval** is missing. RFC 4271 requires a minimum time between two updates for the same destination. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst#L2366-L2376) and [freeRtr](https://codeberg.org/mc36/freeRtr/src/commit/ceb9f05b35775dcb6e147fe2e05380e874031e2a/src/org/freertr/rtr/rtrBgpNeigh.java#L825-L829) can set one. Both leave it off by default.
- **TCP-AO (RFC 5925)** is missing. BIRD, GoBGP, ExaBGP, rustbgpd and freeRtr support it, within the limits that the [security table](https://ze-software.net/release/master/compare/bgp/security/) gives.
- **AIGP** is [partial](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/features/aigp.md). Ze does not automatically originate the metric. Propagation after replacing a next hop still needs end-to-end evidence.
- **MVPN and RTC** stop at the routes. Ze provides no multicast VPN service and does not filter VPN routes by RTC membership.
- **Privilege separation** in [OpenBGPD](https://man.openbsd.org/OpenBSD-7.8/bgpd.8) separates session handling and route decisions. With `ze.user` set, [Ze drops privileges](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/cmd/ze/ze_core_start.go#L224-L235) before it forks plugins. The [Linux launcher](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/plugin/sysproc_linux.go#L47-L52) does not assign them separate users.
- **BFD** can track BGP peers. [Ze's BFD record](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/features/bfd-liveness-detection.md) lists outstanding requirements, including Demand mode.
- **Embedding and policy** differ. [GoBGP](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/lib.md) documents an embedding interface. Ze exposes [Go interfaces for extensions](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/pkg/ze/README.md#L1-L4). The [BGP reactor constructor](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/internal/component/bgp/reactor/reactor.go#L649-L664) is internal. [BIRD](https://bird.nic.cz/doc/bird-3.4.1.html) and [rustbgpd](https://github.com/lance0/rustbgpd/blob/f1264993a7b76b71b5ef4237f9b3955c984ae27d/docs/explanation/feature-tour.md) offer policy languages.
- **VRFs**: Named network instances run independent unicast BGP (`ipv4/unicast`, `ipv6/unicast`) sessions, GTSM, CoPP, TCP-MD5, BFD, redistribution, planned graceful restart, cross-VRF route leaking (`import { from <instance> }` preserving BGP attributes zero-copy via `bgp-rib`), and L3VPN PE `route-distinguisher` / `route-target` (`import`, `export`, `both`, `allow-ce`) distribution over `ipv4/mpls-vpn` and `ipv6/mpls-vpn` with per-`(VRF, AF)` MPLS `OpPop` labels and `[transport, vpn]` stacking. Inter-AS Option A/B/C ASBR paths and OSPF PE-CE DN-bit handling are not implemented yet. [BIRD](https://bird.nic.cz/doc/bird-3.4.1.html), [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst) and [GoBGP](https://github.com/osrg/gobgp/blob/e7967171a7ee22fe22ba8be1d6777a5b3edd9f05/docs/sources/cli-command-syntax.md) support both local VRF leaking and L3VPN route targets.
- **EVPN and VPLS** stop at the routes. Ze exchanges them and builds no L2VPN service from them.
- **Labeled unicast** can carry the wrong label when Ze becomes the next hop.
- **Restart behavior** has a gap. Stale routes may remain after an enhanced route refresh.
- **Graceful shutdown (RFC 8326)** covers a stop of the whole daemon. Ze cannot mark the routes of one neighbor, and it takes no action on a community that it receives. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst) can mark the routes of the whole router, one BGP instance or one neighbor. rustbgpd can mark the routes it sends while it keeps running.
- **Peers by interface, flap damping, conditional advertisement, weighted multipath and advertising after FIB install** are missing in Ze. [FRR](https://github.com/FRRouting/frr/blob/frr-10.7.1/doc/user/bgp.rst) has all five. freeRtr has flap damping, and a tracker in a route map can make an advertisement conditional.
- **Firewall and gateway links** are missing. [OpenBGPD](https://man.openbsd.org/OpenBSD-7.8/bgpd.conf.5) can fill a packet filter table from BGP and lower a gateway's priority while a session is down.
- **TCP MD5** is not enforced for peer ranges.
- **gNMI and REST** are limited. gNMI covers configuration only, and REST listens on loopback only.
- **Operational experience** is limited. Ze is pre-release. The [published propagation run](https://github.com/ze-software/ze/blob/34519134359a71a8b4d85c478826937d778cc93b/docs/performance.md) covers two peers on one host.

## FAQ

**Ze is pre-release. Why trust it yet?**

Start in a lab with the peer roles, policies and route counts you expect to use. [Ze's interoperability scenarios](https://github.com/ze-software/ze/tree/34519134359a71a8b4d85c478826937d778cc93b/test/interop) describe specific exchanges. Project-wide test counts include other subsystems and cannot establish BGP coverage or operational experience.

**Does Ze support BGP confederations?**

Ze does not implement confederations. If your network requires them, see the implementations that document them.

**Why no custom filter language?**

Ze doesn't have a filter language of its own like BIRD and OpenBGPD do. Most policy is written in the configuration, as named `policy { statement }` rules that match on prefixes, AS paths, communities and RPKI state, change the route, and accept or deny it. Where the rules are not enough, an external plugin can filter routes too. Ze sends it batches of routes and it answers accept, reject or modify, so you write it in Go, Python, or whatever you already know.

**What did the performance comparison measure?**

On 22 November 2026, three retained runs sent 100,000 IPv4 prefixes between two peers in a four-vCPU VM. The live pass lost no routes. Median propagation was 103 ms for Ze and 101 ms for BIRD, each with a standard deviation of 3 ms. Ze used its route-server fast path. BIRD and FRR used ordinary eBGP. The bottleneck was not identified. The difference is inconclusive. A separate Ze RIB propagation pass delivered zero of 100,000 routes. See the [configurations and results](https://ze-software.net/release/master/performance/bgp/#results) before comparing workloads.

**Does Ze implement every feature listed here?**

No. See the gaps and the separate [network OS](https://ze-software.net/release/master/compare/nos/) and [IGP](https://ze-software.net/release/master/compare/igp/) comparisons.
