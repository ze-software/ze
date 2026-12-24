---
spec: tunnel-outer-ttl-on-the-vpp-backend
topic: VPP
feature: none: these are defects of the VPP interface backend, which is post-release and has no feature declaration of its own
pages: none: docs/guide/vpp.md and docs/features/interfaces.md were updated by 05d86274e0
compare: none: website/compare/nos.md says only that Ze has a VPP backend, and makes no claim about restarts or the number of tunnels
---

## Before

With `interface backend vpp`, Ze did not recognize its own interfaces when it restarted beside a VPP that kept running. It made each dummy interface a second time, and VPP refused the tunnels because they already existed, so Ze could not apply its interface configuration.

A configuration with two GRE tunnels, or two IPIP tunnels, failed to apply. A commit that removed a GRE tunnel, an IPIP tunnel or a WireGuard interface could leave it in VPP. A changed WireGuard private key had no effect. A commit made while another request to VPP was in progress could fail with `missing binary API reply`, and the other request, such as `show interface`, could wait without end.

## After

Ze writes the name of each interface it makes in VPP's interface tag, and finds its interfaces by that tag after a restart. A tunnel with the same endpoints stays in place. A tunnel whose endpoints changed, or a WireGuard interface whose key or port changed, is deleted and made again. Ze does not replace an interface that it did not make.

A configuration can hold several GRE and several IPIP tunnels. Removed tunnels and WireGuard interfaces leave VPP, also when an earlier Ze made them. Requests to VPP no longer take each other's replies.

Two limits remain. An interface removed from the configuration while Ze is stopped stays in VPP. A tunnel renamed while Ze is stopped, with the same endpoints, is refused by VPP. The VPP guide gives the steps for both.

VPP is not supported in the first release.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
