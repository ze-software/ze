---
spec: vrf-8b-l3vpn-pe
topic: BGP
feature: network-instance
pages: docs/features/bgp-protocol.md, docs/guide/command-reference.md, docs/architecture/testing/interop.md, docs/plugin-development/protocol.md, docs/plugin-development/metrics.md
compare: website/compare/bgp.md, website/compare/nos.md, website/compare/nos/routing.md
checked: docs/guide/network-instances.md, docs/guide/firewall.md, docs/guide/operations.md, docs/guide/redistribution.md, docs/guide/static-routes.md, docs/guide/policy-routing.md, docs/guide/route-policy.md, docs/guide/vpp.md, website/labs/bgp-interop/index.html, website/use-cases/transit-edge-rpki/index.md
---

## Before

Named network instances could carry unicast IGPs, BGP, and MPLS transport tables,
and the backbone BGP engine could parse and reflect `ipv4/mpls-vpn` and
`ipv6/mpls-vpn` routes, yet configuring `route-distinguisher` or `route-target`
on a named instance was refused at commit and start. A router could not originate
VPN routes for a customer VRF, allocate and bind per-VRF MPLS VPN pop labels in
Linux `l3mdev` or VPP DEAG tables, or import matching VPN routes across Route
Targets into customer routing tables and CE BGP peers.

## After

Named network instances now act as dual-stack RFC 4364 and RFC 4659 BGP/MPLS IP
VPN PE sites on both the Linux kernel and VPP `v26.06` data planes. Operators
set `route-distinguisher` and `route-target { import; export; both; allow-ce; }`
inside `network { instance <name> }`, where `both` normalizes deterministically
into canonical `import` and `export` lists while `show config` keeps the
authoring structure clean. The BGP RIB allocates one stable MPLS pop label per
`(VRF, address family)`, installs synchronous `OpPop` entries into Linux VRF
tables or VPP DEAG tables before originating VPN routes, imports matching remote
VPN routes keyed by `(RD, family, prefix)` with zero-copy path-attribute sharing
and `::ffff:` next-hop unmapping over stacked `[ldp, vpn]` tunnels, handles
same-PE RT matching directly between co-located VRFs, and surfaces VRF
distinguisher, target, and MPLS label state in `show network instance` and
`ze doctor`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
