---
spec: ipsec-hold-before-delivery
topic: IPsec
feature: ikev2-engine
pages: none: docs/guide/ipsec.md was updated by commits 67e2b236cf, b1776cb55b and 0b07f66b3c
compare: none: docs/comparison.md and website/compare/ compare BGP and NOS architecture rather than XFRM hold-before-delivery policy ordering
checked: website/use-cases/site-to-site-vpn/index.md
found-by: interop
---

## Before

On the Linux kernel, a hub with two policy-based IPsec tunnels placed each peer's outbound delivery policy (`OUT`) one priority behind that peer's tunnel rather than behind all tunnels. When spoke A was down—or had a higher `policy-priority` than spoke B—packets decrypted from spoke B and addressed to spoke A matched spoke B's delivery entry and left the hub in the clear, even under the default `unmatched discard`. Under `unmatched bypass`, the hub's own traffic and LAN traffic to a down tunnel leaked the same way. In addition, when two tunnels shared reversed selectors (such as one selector pair per spoke pair), the policy ledger refused the second peer's tunnel or delivery entry instead of letting the delivery entry wait behind the tunnel entry.

## After

- **Permanent holds before delivery:** Each policy-based peer with a `traffic-selector` or `virtual-ip-pool` now carries permanent drop policies (*holds*) at a fixed rank (`4294967291`) behind all configured tunnels and operator `vpn ipsec policy` entries, while every tunnel's delivery entry sits behind the holds (`4294967292`). A packet named by a configured tunnel goes through an active tunnel (including a backup tunnel with another `policy-priority` or a route-based `vti bind` tunnel whose if_id 0 exemption at `4294967290` precedes the holds under both `discard` and `bypass`), matches an explicit earlier `bypass` of yours, or is dropped while that tunnel is down.
- **Multiple entries on one selector:** The Linux policy ledger tracks an ordered list of owners per selector and swaps the active kernel policy in one replace request without refusing reversed-selector peer pairs.
- **Commit checks, session lockout protection, and diagnostics:** Commits refuse an operator `discard` after a peer that would drop delivered tunnel traffic (naming the narrower `local prefix` or earlier `order` fix) and refuse plain commits that newly cover your SSH/web session unless you use `commit confirmed` or an explicit `bypass`. Commits warn (`info`) when a head-office peer's remote side overlaps another peer's local network, and both commits and `ze doctor` (`doctor-ipsec-tunnel-unnamed`) warn when a tunnel has no `traffic-selector` and no `virtual-ip-pool` (or identical prefixes on both sides). `show vpn ipsec dataplane policy` lists the Linux hold role as `tunnel-hold`.

## Corrects

none

## Exposure

Exposed: policy-based IPsec hubs on Linux (even under default `unmatched discard`) when one active tunnel brings traffic addressed to another configured peer whose tunnel is down or ranks behind it, or when reversed selector pairs between peers blocked one tunnel; under `unmatched bypass`, host and LAN traffic toward any down policy-based peer, and traffic toward an unnamed peer beside another tunnel. Not exposed: route-based (`vti bind`) peers whose XFRM interface drops unmatched packets when down, traffic to networks behind the router that no configured tunnel names, and deployments using the VPP dataplane backend.

## Upstream

none

## Asked by

none
