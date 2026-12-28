---
spec: vrf-vpp-advanced
topic: VPP
feature: network-instance
pages: docs/features/interfaces.md, docs/guide/configuration.md, docs/guide/dataplane-features.md, docs/guide/firewall.md, docs/guide/network-instances.md, docs/guide/vpp.md, docs/research/vpp-deployment-reference.md
compare: website/compare/nos/interfaces.md
checked: docs/architecture/testing/interop.md, docs/guide/anomaly.md, docs/guide/bgp-policy.md, docs/guide/command-reference.md, docs/guide/ddos-mitigation.md, docs/guide/ipsec.md, docs/guide/looking-glass.md, docs/guide/mrt-analysis.md, docs/guide/operations.md, docs/guide/policy-routing.md, docs/guide/pppoe.md, docs/guide/redistribution.md, docs/guide/route-policy.md, docs/guide/rsvp-te.md, docs/guide/static-routes.md, docs/plugin-development/schema.md, website/compare/nos/security.md, website/labs/vpp-dataplane/index.html, website/use-cases/fttp-cpe/index.md, website/use-cases/site-to-site-vpn/index.md
---

## Before

With `interface backend vpp`, network instances could only connect through untagged `pipe` cross-connects: adding `vlan-id` units on a `cross-connect` port, using `interface bridge` under `backend vpp`, running BGP or host management listeners over a VPP `cross-connect`, and configuring `firewall` NAT44-ED (`snat`, `masquerade`, or `dnat`) inside any non-default `network instance` were all refused at validation.

## After

Under `interface backend vpp`, operators can now:

- **Multiplex VLAN units on `interface cross-connect`:** Each configured `vlan-id` unit lowers to a dedicated internal VPP `pipe` pair isolated per instance (`qos-map` on VPP `cross-connect` VLAN units stays refused).
- **Interconnect three or more instances via `interface bridge`:** `list bridge` is accepted under `backend vpp` with MAC learning and optional BVI routing (putting both ends of the same `cross-connect` in one bridge and `bridge stp true` stay refused).
- **Run BGP and management listeners over unbridged VPP `cross-connect` ports and VLAN units:** When `vpp lcp enabled true`, `vpp lcp netns` is empty, and `fib kernel` is enabled, Ze promotes each endpoint via a bridge-domain BVI + Linux Control Plane TAP shadow in the instance's Linux VRF so eBGP/iBGP (including TTL=1 and GTSM TTL=255) and management listeners work directly across instances.
- **Run VPP NAT44-ED independently per `network-instance`:** Multiple named instances (tables `1000..1999`) and `default` (table `0`) each run their own `snat`, reactive `masquerade`, and `dnat` mappings with isolated VRF tables and overlapping private IPv4 subnets (at most one source NAT per instance).

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
