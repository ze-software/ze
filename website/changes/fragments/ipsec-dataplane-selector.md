---
spec: ipsec-dataplane-selector
topic: IPsec
feature: ikev2-engine
pages: docs/guide/ipsec.md, docs/guide/vpp.md, docs/guide/dataplane-features.md, features/ikev2-engine.md
compare: none: no comparison page covers IPsec backend selection
checked: website/use-cases/site-to-site-vpn/index.md, website/compare/nos/security.md
---

## Before

`vpn ipsec` had no `backend` selector leaf and treated IPsec as a fixed Linux
kernel XFRM feature. Under `interface backend vpp`, Ze refused every `vpn ipsec`
configuration. In `ze_vpp` builds, only the private `ze.test.ike.dataplane` test
override reached the VPP IPsec backend. Linux XFRM `kernelcap` probes and the
`ipsec-no-pmtu-disc` doctor check also ran regardless of the active IPsec
backend.

## After

Operators can now select the IPsec dataplane with `vpn ipsec backend`, matching
`interface backend`, `firewall backend`, and `traffic control backend`. The
default `kernel` programs Linux XFRM via netlink. Post-release `vpp` (in
`ze_vpp` builds) programs VPP's IPsec SPD and SAD via GoVPP. The `ike` plugin
enforces cross-plane consistency with `interface backend` and refuses unknown,
retired (`xfrm`), or test-only (`noop`) backend names. It also refuses `vpp` in
builds without `ze_vpp`.

Validate, commit, and reload enforce VPP's static capability limits:
`vpn ipsec interface`, `unmatched bypass`, `icmp-error-check false`, no
`df-bit set`, and no volume lifetimes. Config reloads switch IPsec backends live with rollback on failure. Linux XFRM
`kernelcap` and `ipsec-no-pmtu-disc` checks skip when a non-`kernel` backend is
active. First release continues to ship the Linux kernel dataplane only. VPP
remains post-release.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
