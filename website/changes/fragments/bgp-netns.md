---
spec: bgp-netns
topic: VPP
feature: interfaces
pages: docs/guide/vpp.md, docs/features/interfaces.md, docs/guide/health-checks.md, docs/guide/dataplane-features.md, docs/research/vpp-deployment-reference.md, docs/architecture/testing/interop.md, website/use-cases/site-to-site-vpn/index.md
compare: none: comparison pages name no VPP LCP namespace or WireGuard source-address behavior
checked: docs/guide/pppoe.md, website/compare/nos.md, website/use-cases/fttp-cpe/index.md
---

## Before

Running BGP over ports owned by VPP failed with the default configuration for four reasons. First, `vpp.lcp.netns` defaulted to `dataplane`, placing VPP's Linux Control Plane TAPs in a separate network namespace where Ze's BGP listeners could not bind. Second, Ze created LCP pairs only for dummy and bond interfaces, leaving Ethernet ports, VLANs, and tunnels with no Linux device. Third, BGP started before VPP finished applying interfaces, so opening a listener on an uncreated TAP address failed startup. Fourth, VPP's `linux-nl` plugin copied Linux routes at a higher preference than `ze-fib-vpp`, hiding BGP-learned routes. In addition, WireGuard interfaces on VPP lacked both a configured source address (causing VPP to send handshakes from `0.0.0.0`) and VPP routes to peer tunnel addresses.

## After

BGP works over VPP ports, VLANs, and tunnels (GRE, IPIP, VXLAN, and WireGuard) with the default configuration. `vpp.lcp.netns` now defaults to empty so a Ze-started VPP creates Linux devices in Ze's own network namespace. Ze creates TAP or TUN Linux devices under each interface's configured name for enabled Ethernet ports, VLANs, tunnels, WireGuard interfaces, dummies, and bonds while leaving existing Linux devices untouched and letting ports keep forwarding if a Linux device cannot be created. BGP listeners wait for addresses that the interface configuration owes or that are still in IPv6 duplicate address detection, opening automatically once the address appears. `ze-fib-vpp` registers at priority `0x10`, outranking routes Linux learns while staying behind VPP connected routes and SRv6 steering, and `ze doctor` reports hand-typed Linux routes (including host `blackhole`, `unreachable`, and `prohibit` routes) that still outrank Ze (`doctor-fib-vpp-linux-route`), stale post-upgrade route priorities (`doctor-fib-vpp-source-priority`), interfaces without a Linux side (`doctor-vpp-lcp-pair`), missing `fib kernel` for distant BGP peers (`doctor-vpp-host-routes`), and VPP running in another network namespace (`doctor-vpp-lcp-netns`). WireGuard on VPP now requires an explicit `source-address` and automatically maintains `ze-wireguard` peer routes for tunnel addresses inside the interface prefix.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
