---
spec: vpp-srv6-service-policy
topic: VPP
feature: route-installation
pages: docs/guide/configuration.md, docs/guide/vpp.md, docs/features/srv6.md, docs/architecture/testing/interop.md
compare: none: grep -in -e srv6 -e vpp docs/comparison.md website/compare/bgp.md website/compare/nos.md found no VPP SRv6 BSID allocation claim (VPP remains post-release and excluded from the first release)
---

## Before

No `segment-routing` configuration block existed for local SRv6 locator prefixes. When a VPP router received a BGP route carrying an RFC 9252 SRv6 L3 Service SID, `fib-vpp` generated an arbitrary random `fd00::/8` ULA binding SID with no operator control and no diagnostic when unconfigured. On the Linux kernel FIB backend, a route carrying an invalid non-empty SRv6 Service SID could silently fall through without rejecting the route.

## After

Operators configure one or more local SRv6 locator prefixes under the top-level `segment-routing { srv6 { locator <name> { prefix <ipv6-prefix>; } } }` block (canonical IPv6 `/16`..`/126`, disjoint, and outside `::/96`, `::ffff:0:0/96`, `fe80::/10`, and `ff00::/8`), and optionally pick which locator `fib-vpp` uses with `fib { vpp { srv6 { locator <name>; } } }` when multiple locators are defined. Configuring `segment-routing` on a Linux kernel router never auto-loads `fib-vpp`.

On VPP, `fib-vpp` allocates local binding SIDs deterministically inside the active configured locator prefix starting at host offset `1` (reserving host offset `0` and skipping the remote Service SID, owned policies, and live VPP policies). When zero locators are configured, when multiple locators exist without `fib vpp srv6 locator`, or when the active locator prefix is exhausted, `fib-vpp` fails closed before writing durable state or calling VPP and reports the exact `set segment-routing srv6 locator` or `set fib vpp srv6 locator` command under `doctor-fib-vpp-srv6-refused`. Changing the locator live applies without restarting VPP or blocking commits, keeps existing confirmed policies forwarding (including across restarts), warns under `doctor-fib-vpp-srv6-former-locator`, and migrates routes make-before-break on their next announcement while withdrawals and SRv6-to-IP replacements always succeed without a locator.

On Linux, `fib-kernel` explicitly rejects invalid non-empty SRv6 Service SIDs instead of silently degrading to plain IP or MPLS forwarding. VPP remains post-release and is not supported in the first release.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
