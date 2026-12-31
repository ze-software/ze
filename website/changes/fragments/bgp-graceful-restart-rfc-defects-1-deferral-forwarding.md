---
spec: bgp-graceful-restart-rfc-defects-1-deferral-forwarding
topic: Graceful Restart
feature: bgp-protocol
pages: docs/features/bgp-protocol.md, docs/guide/configuration.md
compare: website/compare/bgp.md, website/compare/nos.md
checked: docs/guide/graceful-restart.md
found-by: review
---

## Before

After a planned restart (`request restart`) with graceful restart, the kernel kept the BGP routes of Ze, but an OSPF, IS-IS or static route for the same prefix took their place as soon as it arrived. Traffic left the BGP path until BGP had selected its routes again.

Ze waited for the End-of-RIB of its neighbors only when you had set `bgp update-delay max-delay`. In a VRF, that setting was accepted and did nothing. When BGP was done in one VRF, Ze removed the kept routes of all the others too.

After a crash, a kill or `systemctl stop`, Ze did not tell its neighbors that it had restarted. After a planned restart, it did not tell a neighbor that has `long-lived` alone.

With VPP, Ze removed each old route that it had not learned again 30 seconds after its start, even while BGP still waited.

## After

After a planned restart, the kernel keeps each BGP route that it held until BGP has selected its routes again. A route that BGP learns again is refreshed. One that it does not learn again gives way to the waiting route, or is removed. A route that you rank ahead of BGP is still installed at once. This holds in each VRF, and each VRF waits for its own neighbors.

You no longer have to set `max-delay`. When a neighbor has graceful restart, a restarted Ze waits for 120 seconds at most before it selects and advertises routes. The wait ends early when every neighbor has sent its End-of-RIB. A first start does not wait. `max-delay 0` turns the wait off.

Ze now sets the Restart State bit after every restart of a router that ran BGP with graceful restart before, a crash and `systemctl stop` included.

A VPP that kept running keeps its old routes until BGP has selected again.

After a crash or a kill, and with VPP, another protocol can still replace a kept BGP route during the wait.

**Who must act:** after `systemctl stop` and a start, your neighbors get no route from Ze until the wait ends. When a configured neighbor stays down, that takes 120 seconds. Set a lower `max-delay`, shut that neighbor down, or remove it.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
