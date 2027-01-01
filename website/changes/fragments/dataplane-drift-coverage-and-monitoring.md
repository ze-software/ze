---
spec: dataplane-drift-coverage-and-monitoring
topic: Diagnostics
feature: route-installation
pages: docs/guide/production-diagnostics.md, docs/guide/configuration.md, docs/guide/monitoring.md, docs/guide/health-checks.md, docs/guide/vpp.md, docs/guide/mpls.md, docs/guide/ipsec.md, docs/guide/firewall.md
compare: none: no comparison page has a row about checking the dataplane against the routing tables
checked: website/compare/bgp.md, website/compare/bgp/operations.md, website/compare/nos.md, website/compare/nos/architecture.md, website/developers/index.md, website/faq/faq.md, website/labs/vpp-dataplane/index.html, website/quality/qemu-interop-release.md, website/use-cases/appliance-lifecycle/index.md
found-by: review
---

## Before

Ze compared the dataplane with what it had programmed only when somebody ran
`show system drift` or `show doctor`. A route that the kernel lost between two such
checks raised no warning. VPP routes, MPLS labels and IPsec SAs were not compared at
all, and a labeled route with the wrong label in the kernel was reported as clean. A
healthy kernel route with several next hops was reported as a mismatch.

With `firewall backend vpp`, the check of the firewall was always clean, also when VPP
had lost a rule, because Ze never asked VPP.

On VPP, a route with two label stacks through one gateway sent part of its traffic
without labels. After a restart of Ze beside a running VPP, a route of the previous run
could stay hidden under a connected network, and VPP forwarded by it once that network
went.

When a plugin hung, `ze doctor` could stop waiting for the daemon and show its local
checks only.

## After

Ze checks by itself, every 300 seconds, and raises the warning `doctor-dataplane-drift`
for each dataplane that differs. `system diagnostics drift-interval` changes the time,
and 0 turns the background checks off. `show system drift` still checks on demand.

For each dataplane, `ze_dataplane_state` says whether it is clean, drifted or could not be
read, `ze_dataplane_differences` gives the number of differences, and
`ze_dataplane_checks_total` counts the checks by result. All three are there before the
first check. When a plugin stopped for good, the state is `unreadable` until the plugin runs
again or you remove it from the configuration.

`show system drift` now also covers `fib-vpp` (IP routes and MPLS labels), `ipsec`
(missing Child SAs), and the MPLS labels of `fib-kernel`. For a firewall on VPP it
answers `unavailable`, and names the `vppctl` commands that show what VPP holds.

VPP stops forwarding while it lists its routes, about 4.5 seconds for 1,000,000 routes.
This holds for every check, the background ones included, and BFD can take the stop for a
failure of the router. On a VPP router with a large table, run
`set system diagnostics drift-interval 0` and check by hand. A commit that removes a
network instance with routes waits for a check that is listing them.

On VPP, a labeled route now sends one label stack for each gateway, so no traffic leaves
without its labels. Ze also removes a route of a previous run that another route hides.

When a plugin does not answer, `show doctor` has one warning for each of its checks. It
says `not checked`, gives the reason, and names the command to run next.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
