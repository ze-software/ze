---
spec: vrf-2-route-tables
topic: Kernel
feature: route-installation
pages: docs/guide/command-reference.md, docs/guide/health-checks.md, docs/guide/mpls.md, docs/guide/plugins.md, docs/guide/production-diagnostics.md, docs/guide/redistribution.md, docs/guide/vpp.md, docs/features/interfaces.md, docs/features/srv6.md
compare: none: website/compare/nos.md compares VRFs, which routes kept per table do not add by themselves
---

## Before

Ze identified a route by its prefix alone. The same prefix in two kernel routing tables competed as one route, and installing it in a second table moved it out of the first.

`redistribute { destination bgp { import kernel; } }` announced a route of any kernel table as a route of the main table. When a prefix had two routes, removing one withdrew the prefix although the other still carried it. Routes stayed announced after the `kernel` block was removed, and after Linux dropped an IPv4 route because its link went down.

A home router that takes its IPv6 prefix from the provider could go on announcing itself as a default router after its last IPv6 default route was gone, when Linux sent no message about it.

With VPP as the data plane, a route that lost its MPLS label went on pushing the label, and a labelled route that became a discard route went on forwarding.

## After

Ze keeps, resolves and installs one route per prefix and routing table. `show rib` lists the main table, `show rib | limit table-id <number>` lists another one, and `other-tables-total` in the answer counts the other tables that hold a route. `show fib kernel`, `show fib vpp` and the push rows of `show mpls forwarding` give the table of each route. `show fib dummy` now gives the main table as 254, where it gave 0.

The kernel import takes routes of the main table only. For each prefix it announces the route with the lowest metric, moves to the next one when that route goes, and withdraws everything when the import is removed. It reads the table again after a link change. It leaves out an IPv6 route that is limited to a source prefix. `ze show doctor` reports a kernel table that Ze cannot follow or read, and `ze show errors` lists route events that Linux dropped.

The home router advertises a Router Lifetime of 0 once Ze finds that the last default route through the WAN is gone, whether or not Linux sent a message. While Ze cannot read the kernel's routes, `ze show doctor` warns under `doctor-iface-ra-default-routes`.

`fib vpp table-id` refuses 1000 to 1999, the tables of network instances. After that setting changes, `ze show doctor` names the SRv6 steering that VPP still holds in the former table, with the command that removes it.

On VPP, a route that loses its label is sent without one, and a labelled route that becomes a discard route drops its packets.

A plugin of your own that installs or removes routes must now send `table-id` with every entry, `254` for the main table. Ze refuses a batch that holds an entry without it.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
