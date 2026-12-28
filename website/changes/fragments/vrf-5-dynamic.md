---
spec: vrf-5-dynamic
topic: Interfaces
feature: network-instance
pages: docs/guide/network-instances.md, docs/guide/operations.md
compare: none: vrf-5-dynamic implements live VRF pre-teardown drain, protocol lifecycle, and differential firewall apply without changing protocol or forwarding feature matrix rows in website/compare/
checked: docs/guide/firewall.md, docs/guide/redistribution.md, docs/guide/static-routes.md, docs/guide/policy-routing.md, docs/guide/route-policy.md, docs/guide/vpp.md, docs/guide/configuration.md, docs/guide/plugins.md, website/compare/nos.md, website/compare/nos/routing.md, website/compare/bgp/operations.md, website/compare/bgp.md, website/compare/bgp/security.md, website/compare/bgp/selection.md, website/compare/igp/isis.md, website/compare/igp/ospf.md, website/developers/index.md, website/faq/faq.md, website/use-cases/igp-edge/index.md, website/use-cases/transit-edge-rpki/index.md
---

## Before

Adding BGP inside a new named `network { instance }` during a live configuration reload failed because the BGP engine had not yet created the live instance. Deleting an active instance tore down the Linux VRF device or VPP table while management listeners were still open and before protocol sessions and FIB routes finished withdrawing, leaving stale VPP table failures, pending kernel retries, stale routing-table resolvers, and leaked BGP instance state and metrics that blocked recreating the same instance name or routing table. The graceful shutdown worker also accepted only one drain call per daemon lifetime, preventing repeated live instance deletions from draining peers cleanly, and unrelated network-instance reloads recreated unchanged top-level nftables firewall tables, resetting their handles and packet counters.

## After

Adding, modifying, renumbering (`table`), or deleting a named `network { instance }` on a running router via `commit` or `ze signal reload` now completes live while keeping `default`, every surviving instance, their active sessions and routes, and unchanged top-level nftables firewall tables (including handles and packet counters) intact. When a commit deletes a named instance or changes its routing `table`, Ze first validates the entire candidate configuration, then runs repeatable instance-scoped `drain-on-shutdown` drains for the removed instances alone (advertising BGP `GRACEFUL_SHUTDOWN` `65535:0` and iBGP `LOCAL_PREF 0` before Cease `Administrative Shutdown`, OSPF `MaxLinkMetric`, IS-IS Overload, and BFD `AdminDown`, while still letting a whole-daemon stop preempt immediately), closes management and service listeners bound to the removed instance, and withdraws its BGP, IGP, static, connected, redistribution, system-RIB, and kernel/VPP FIB routes before deleting the VRF device or VPP table so recreating the same instance name or `table` succeeds cleanly.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
