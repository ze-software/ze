---
spec: dataplane-seams-2-backend-typed-index
topic: Interfaces
feature: interfaces
pages: docs/features/interfaces.md, docs/guide/vpp.md, docs/guide/dataplane-features.md
compare: none: website/compare/nos.md checked against the change and remains accurate (internal index typing and VPP runtime safety do not alter comparison matrix support claims)
checked: docs/guide/pppoe.md, website/use-cases/site-to-site-vpn/index.md, website/compare/nos.md
---

## Before

When Ze ran with the VPP interface backend, control-plane protocols that open Linux sockets (OSPFv2, OSPFv3, IS-IS, LDP, and IPv6 Router Advertisement) read VPP's internal interface index or VPP device name directly instead of the Linux Control Plane (LCP) TAP device, causing them to bind whichever unrelated Linux interface happened to share that index or fail with a generic OS lookup error. Enabling `traffic usage` alongside `interface backend vpp` was not refused at configuration time even though its eBPF TCX programs attach only to Linux kernel interfaces. In addition, an out-of-band VPP interface deletion whose `sw_if_index` was reused by another interface could let subsequent edits, deletes, or delayed monitor events touch the wrong live interface or leave residual MPLS input and IPv4 uRPF state on the new occupant, and rolling back a failed commit that removed a VPP dummy interface could leave its LCP TAP pair missing.

## After

OSPFv2, OSPFv3, IS-IS, LDP, and IPv6 Router Advertisement now resolve their Linux control-plane device atomically to the settled LCP TAP in Ze's network namespace when running on VPP, and refuse cleanly with a fix naming `set vpp lcp enabled true` and `ze show doctor` when no LCP pair exists. Kernel-only features (including `traffic usage`, VRRP, flow-export sampling, kernel PPPoE client, and IPsec XFRM) refuse non-kernel backends fail-closed, and `traffic usage enabled true` on `interface backend vpp` is refused at commit, reload, and `ze config validate`. Every VPP interface mutation and deletion now verifies the VPP interface tag or native name before touching `sw_if_index`, stale-index collisions surface instead of being hidden as already-gone removals, delayed VPP delete notifications preserve live occupants of reused indices, newly created VPP interfaces scrub residual MPLS input and IPv4 uRPF state when present, and rolling back a removed VPP dummy interface restores its LCP TAP pair and addresses.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
