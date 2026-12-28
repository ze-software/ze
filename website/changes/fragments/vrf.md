---
spec: vrf
topic: VPP
feature: network-instance
pages: docs/guide/network-instances.md, docs/guide/vpp.md, docs/guide/configuration.md, docs/guide/dataplane-features.md, docs/guide/command-reference.md, docs/features/interfaces.md, website/guides/index.md
compare: none: VRF comparison tables in docs/comparison.md, website/compare/bgp.md, and website/compare/nos.md make no claim that VPP lacks VRF support
checked: docs/guide/policy-routing.md, website/compare/nos/interfaces.md, website/use-cases/fttp-cpe/index.md, website/use-cases/site-to-site-vpn/index.md, website/labs/vpp-dataplane/index.html
---

## Before

Configuring a named `network { instance }` with `interface backend vpp` was refused across data-plane admission, interface placement, VPP FIB readbacks, and `cross-connect`. Moving an already-addressed VPP interface between routing tables without stripping addresses triggered `VNET_API_ERROR_ADDRESS_FOUND_FOR_INTERFACE` (`-114`), WireGuard control packets and tunnels in a named instance defaulted to table `0` instead of separating overlay tables from `fib.vpp.table-id`, WireGuard `fwmark` and `interface bridge ... stp true` were not gated cleanly for VPP, `BridgeSetSTP` failed on VPP bridges when STP was unreported, and `fib-vpp` swept tracked routes after 30 seconds even when `fib.vpp.table-id` named a table absent from VPP.

## After

Named `network { instance <name> { table <1000..1999>; interface [ ... ]; } }` configurations run under `interface backend vpp` (`ze_vpp`, post-release):

- Ze creates and deletes per-instance IPv4 and IPv6 VPP FIB tables (`1000..1999`) without modifying table `0` or `fib.vpp.table-id`, binds newly created interfaces and VLAN subinterfaces before addresses are added, strips and restores addresses cleanly across live interface rebinds, reconciles tables and bindings on reconnect, tears down routes and member interfaces before deleting tables, and serves live VPP instance and route queries through `show network instance` and `show network instance <name> route`.
- Tunnel and WireGuard interfaces (`GRE`, `GRETAP`, `IPIP`, `VXLAN`, and `WireGuard`) bind their overlay interfaces to their instance table while keeping outer encapsulation and peer lookups in `fib.vpp.table-id`, and non-zero WireGuard `fwmark` is refused under `backend vpp`.
- When `vpp.lcp.enabled` is true, `vpp.lcp.netns` is empty, `fib kernel` is enabled, and an instance has an LCP-shadowed interface, Ze mirrors that instance onto a Linux `netlink.Vrf` device and enslaves its LCP TAP/TUN shadows before address sync, admitting named-instance management listeners and host multicast routing sockets (`OSPF`); otherwise VPP runs without host Linux VRF mutations and refuses named-instance management listeners with the exact fix command.
- `interface cross-connect` runs on VPP using untagged `pipe` pairs while refusing `vlan-id` units, bridges over `cross-connect` ports, and BGP or host listeners on `cross-connect` ports; VPP bridge apply skips `BridgeSetSTP` when STP is unreported and refuses explicit `stp true`.
- `fib-vpp` verifies that VPP holds a non-zero `fib.vpp.table-id` before running its stale-route sweep, preserving tracked routes and surfacing `doctor-fib-vpp-table-missing` until the table exists.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
