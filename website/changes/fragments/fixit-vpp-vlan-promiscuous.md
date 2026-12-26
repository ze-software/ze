---
spec: fixit-vpp-vlan-promiscuous
topic: VPP
feature: interfaces
pages: docs/research/vpp-deployment-reference.md, docs/architecture/testing/interop.md
compare: none: website/compare/nos.md and docs/comparison.md do not make claims about VPP VLAN QoS map encoding, hotplugged native VPP interface discovery, or VPP VLAN LCP teardown ordering
checked: docs/features/interfaces.md, docs/guide/pppoe.md
found-by: interop
---

## Before

With `interface backend vpp`, three defects broke VLAN and reload behavior on live VPP v26.06:

- Configuring `egress-qos-map` on a VPP VLAN sub-interface wrote 3-bit priority and PCP values directly into VPP's QoS egress map row instead of VPP's 4-bit `(PCP << 1) | DEI` slots, so routed 802.1Q frames left with `PCP=0` on the wire instead of the mapped priority.
- A native VPP interface that appeared after Ze started (such as a hotplugged or newly created host interface) was not learned into Ze's interface name map during `ListInterfaces`, so a subsequent reload referencing it failed to resolve the interface.
- Deleting an administratively up VPP VLAN sub-interface with `lcp-auto-subint` and `linux_nl_plugin.so` enabled could race with VPP's batched netlink loop (`RTM_NEWLINK` down processed after `DeleteSubif`), causing VPP to recreate a down zombie VLAN sub-interface and a new Linux VLAN LCP pair.

## After

With `interface backend vpp` on VPP v26.06:

- VPP VLAN QoS egress maps encode both DEI slots (`prio<<1 -> pcp<<1` and `prio<<1|1 -> pcp<<1|1`), preserving incoming DEI and rewriting 802.1Q PCP on the wire identically whether maps are configured at create time or added later by reload, and returning `PCP=0` with empty VPP QoS tables once removed.
- `ListInterfaces` learns newly appeared non-Ze-tagged native VPP interfaces so reloads can address and configure them without restarting Ze.
- Deleting a paired VLAN sub-interface under `lcp-auto-subint` brings the Linux VLAN device administratively down and waits for VPP's `linux-nl` loop to clear `ADMIN_UP` before removing the LCP pair and sub-interface, preventing VLAN resurrection while preserving the parent interface, its IPv4 address, and sibling VLANs.
- Live VPP v26.06 wire and reload tests also confirm that 802.1Q/802.1ad VLANs forward without setting promiscuous mode on the parent interface and that MPLS `0x8847` forwarding survives across reloads on LCP host TAPs and on newly created interfaces reusing a deleted TAP's index.

VPP remains post-release and is not supported in the first release.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
