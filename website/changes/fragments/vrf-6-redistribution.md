---
spec: vrf-6-redistribution
topic: Redistribution
feature: network-instance
pages: docs/guide/redistribution.md, docs/guide/static-routes.md, docs/guide/policy-routing.md, docs/guide/route-policy.md
compare: website/compare/nos.md, website/compare/nos/routing.md, website/compare/bgp.md, website/compare/bgp/policy.md
checked: docs/guide/network-instances.md, docs/guide/vpp.md, website/faq/faq.md, website/labs/vpp-dataplane/index.html, website/use-cases/site-to-site-vpn/index.md, website/use-cases/transit-edge-rpki/index.md
---

## Before

Network instances kept separate routing tables with no way to import routes across instance boundaries, redistribute externally installed routes from a named instance's kernel table, redirect a static prefix lookup into another instance (`next-table`), or steer ingress traffic into an instance from a `policy route` rule. In `bgp-rib`, best paths lived strictly inside each VRF's table, and `kernel` route redistribution watched the main table (`254`) only.

## After

Operators can leak routes between `default` and named network instances and redirect lookups across instances:

- **Cross-instance leaking (`import`):** `network { import { from <instance> ... } }` and `network { instance <name> { import { from <instance> ... } } }` import IPv4 and IPv6 routes across instances with per-family route policies (`filters` and `final`), rejecting self-imports (`X -> X`). Connected, static, OSPF, IS-IS, and kernel routes flow over table-tagged EventBus updates carrying explicit `NextHopTableID` (`254` for `default`, `1000..1999` for named instances), while BGP-to-BGP VRF leaking projects best paths directly inside the single VRF-aware `bgp-rib`, sharing `attrpool.Handle` references zero-copy with full BGP path attributes preserved and transitive re-leaking blocked.
- **External kernel table import:** The `kernel` importer watches each configured instance table (`1000..1999`) alongside `main` (`254`), ignoring unowned kernel tables so `redistribute { destination ... { import kernel; } }` works inside named instances without cross-table leakage.
- **Static `next-table <instance>`:** Static routes in `default` and named instances accept `next-table <instance>` (refused in named routing tables), rejecting self-loops and exact-same-prefix cycles at verify while programming native VPP `FibPath` entries (`SwIfIndex = ~0`) and Linux `LWTUNNEL_ENCAP_NEXT_TABLE` routes via Ze's `0016-lwtunnel-next-table` kernel patch (`CONFIG_LWTUNNEL_NEXT_TABLE=y`, depth cap `16`, gated by `kernelcap` on stock kernels), including static subscriber return routes in `surfprotect`.
- **Policy routing into an instance:** On the Linux kernel dataplane, `policy route ... rule ... then { network-instance <name>; accept|continue; }` steers matching ingress traffic via `fwmark` and `ip rule` directly into the target instance's kernel routing table (`254` or `1000..1999`) without allocating `2000..2999` tables.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
