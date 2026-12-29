# Research Notes

Parent: [Ze Documentation](../README.md)

This directory holds background analysis, external implementation notes, and design input. Many of these files were written before the current Network OS code existed.

For current Ze behavior, prefer `../features.md`, [../guide/](../guide/README.md), and [../architecture/](../architecture/README.md) documents with live source anchors. Treat research statements about Ze status as historical unless the page explicitly points to current source files.

## Documents

| Document | Summary |
|----------|---------|
| [attribute-bundle-dedup.md](attribute-bundle-dedup.md) | Measuring route attribute deduplication from RIPE RIS and RouteViews MRT dumps |
| [bfd-implementation-guide.md](bfd-implementation-guide.md) | BFD protocol and FRR `bfdd` notes for clean-room reimplementation |
| [bgp-implementations-analysis.md](bgp-implementations-analysis.md) | Competitive analysis of 12 open-source BGP implementations |
| [bird-bgp-reference.md](bird-bgp-reference.md) | BIRD BGP implementation reference complementing the comparative survey |
| [freertr/](freertr/README.md) | Source comparison of freeRtr and Ze in 25 reports, reviewed 28 December 2026 |
| [frr-source-comparison.md](frr-source-comparison.md) | Source comparison of FRR 10.7.1 and Ze, reviewed 28 December 2026 |
| [osvbng-source-comparison.md](osvbng-source-comparison.md) | Source comparison of osvbng 1.2.0 and Ze, reviewed 29 December 2026 |
| [teraplane-source-comparison.md](teraplane-source-comparison.md) | Source comparison of Teraplane (commit 46ab7f6f) and Ze, reviewed 29 December 2026 |
| [vyos-source-comparison.md](vyos-source-comparison.md) | Source comparison of VyOS and Ze, reviewed 28 December 2026 |
| [bird-source-comparison.md](bird-source-comparison.md) | Source comparison of BIRD 2.20.1 and 3.4.1 with Ze, reviewed 28 December 2026 |
| [isis-frr-reference.md](isis-frr-reference.md) | FRR IS-IS implementation reference complementing the bio-rd guide |
| [isis-implementation-guide.md](isis-implementation-guide.md) | IS-IS protocol and bio-rd design notes for clean-room reimplementation |
| [l2tpv2-implementation-guide.md](l2tpv2-implementation-guide.md) | Clean-room L2TPv2 LNS/LAC protocol specification from RFC 2661 and Linux docs |
| [l2tpv2-ze-integration.md](l2tpv2-ze-integration.md) | Mapping L2TPv2 onto Ze's subsystem, plugin, event, and buffer architecture |
| [mrt-attribute-caching.md](mrt-attribute-caching.md) | MRT attribute caching and BGP4MP temporal locality analysis |
| [mrt-implementation-comparison.md](mrt-implementation-comparison.md) | MRT (RFC 6396) feature comparison across open-source BGP implementations |
| [ncsc-bgp-technical-paper.md](ncsc-bgp-technical-paper.md) | Mapping NCSC BGP guidance and RIPE-378 recommendations onto Ze |
| [nlri-trie-vs-hashmap.md](nlri-trie-vs-hashmap.md) | NLRI storage analysis comparing tries and hash maps |
| [optimisation-findings.md](optimisation-findings.md) | RFC 7606 validation performance optimization review |
| [ospf-implementation-guide.md](ospf-implementation-guide.md) | OSPF protocol and FRR `ospfd` notes for clean-room reimplementation |
| [performance-analysis.md](performance-analysis.md) | Bottleneck analysis for `le perf send` convergence, throughput, and latency |
| [qos-map.md](qos-map.md) | Vendor configuration reference for 802.1p and PCP QoS maps |
| [rfc7606-validation-cache.md](rfc7606-validation-cache.md) | Research results rejecting an RFC 7606 validation cache |
| [ripe-best-common-practices.md](ripe-best-common-practices.md) | Assessment of all 20 RIPE Best Common Practices against Ze default behavior |
| [sdwan-design.md](sdwan-design.md) | SD-WAN branch configuration example, packet walkthrough, and explicit disposition design |
| [sdwan-mef-70.2-ledger.md](sdwan-mef-70.2-ledger.md) | Requirement-by-requirement MEF 70.2 router behavior ledger mapped to SD-WAN child specs |
| [sdwan-requirements.md](sdwan-requirements.md) | SD-WAN tender gap analysis against MEF 70.2, 88, 105, and 117 |
| [vpp-deployment-notes.md](vpp-deployment-notes.md) | VPP operational deployment notes from IPng Networks articles |
| [vpp-deployment-reference.md](vpp-deployment-reference.md) | VPP deployment reference across IPng Networks, VyOS, and GoVPP |
| [ze-vpp-analysis.md](ze-vpp-analysis.md) | Feasibility analysis for VPP dataplane integration in Ze |
