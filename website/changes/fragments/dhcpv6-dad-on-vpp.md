---
spec: dhcpv6-dad-on-vpp
topic: VPP
feature: interfaces
pages: docs/features/interfaces.md, docs/guide/vpp.md, docs/guide/dataplane-features.md, docs/research/vpp-deployment-reference.md
compare: none: website/compare/nos/interfaces.md and website/compare/nos/services.md describe Ze's interface backend abstraction and DHCPv6 client presence without claiming VPP DHCPv6 or IPv6 DAD behavior
checked: docs/guide/pppoe.md, website/compare/nos/interfaces.md, website/compare/nos/services.md, website/use-cases/fttp-cpe/index.md, website/use-cases/site-to-site-vpn/index.md
---
## Before
Configuring `ipv6 { dhcpv6 { enabled true; } }` under `interface backend vpp` was refused by `ze:backend "kernel"`. At the VPP backend layer, `GetInterface` and `ListInterfaces` always returned `DADReported: false`, so the DHCPv6 client could not confirm leased IPv6 addresses (RFC 9915 Section 18.2.10.1) and dropped them from DAD polling undeclined; renewing a leased address on VPP failed with `DUPLICATE_IF_ADDRESS`; and owned-address registry events arriving while a VPP apply was owed targeted uncreated devices with per-address warnings.

## After
When the VPP interface monitor starts, Ze enables VPP v26.06 core IPv6 DAD (`ip6_dad` v1.0.0) with RFC 4862 defaults (1 transmit, 1.0 s retransmit delay) and subscribes to `ip6_dad_event` notifications. Newly installed unicast IPv6 addresses are reported tentative until VPP reports `PREFERRED` or `DUPLICATE`; duplicate addresses are marked `DADFailed`, logged, and removed from VPP per RFC 4862 Section 5.4.5, and the DHCPv6 client binds its socket on the interface's settled LCP TAP via `ResolveLinuxControl`, sends an RFC 9915 Decline for duplicates, renews leases idempotently on VPP, and preserves zero-lifetime registered leases across commits (including Ze-created VPP interfaces). `ipv6 { dhcpv6 { ... } }` is accepted on VPP-capable interface kinds while kernel-only interface kinds and IPv4 DHCP remain refused under `backend vpp`, and owned-address registry events defer cleanly while a VPP apply is owed.

## Corrects
none

## Exposure
none

## Upstream
none

## Asked by
none
