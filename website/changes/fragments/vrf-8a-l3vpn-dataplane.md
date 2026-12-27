---
spec: vrf-8a-l3vpn-dataplane
topic: MPLS
feature: mpls-ldp-rsvp-te
pages: docs/guide/mpls.md
compare: none: Phase 8a delivers internal MPLS L3VPN dataplane forwarding primitives ahead of Phase 8b BGP L3VPN control plane, so router comparison claims remain unchanged
checked: docs/guide/rsvp-te.md, website/compare/bgp/operations.md, website/compare/bgp/selection.md, website/compare/nos.md
---

## Before

`show mpls forwarding` omitted `table-id` on MPLS egress pop entries, and Ze terminated unaddressed MPLS egress pops only into the default routing table (`lo` on Linux, `fib.vpp.table-id` on VPP) rather than into per-VRF routing tables. In addition, cross-table VRF routes resolving through a main-table MPLS transport path (such as LDP or a labeled transport route) did not prepend the underlay transport label ahead of the VPN label.

## After

On both the Linux kernel (`fib-kernel`) and VPP (`fib-vpp`), unaddressed MPLS egress `pop` entries carrying a network-instance table ID (`1000..1999`) terminate inner IPv4 and IPv6 packets directly into that VRF's routing table (`*netlink.Vrf` master device on Linux; mapped VPP IP table on VPP), and `show mpls forwarding` reports the target `table-id` on VRF `pop` rows (`docs/guide/mpls.md`). Cross-table VRF routes resolving through the main table prepend table-254 transport labels (labeled routes or LDP FEC bindings) outermost-first to emit `[transport, vpn]` label stacks and re-evaluate automatically when LDP bindings change.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
