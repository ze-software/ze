---
spec: bgp-graceful-restart-rfc-defects
topic: BGP
feature: bgp-protocol
pages: docs/guide/graceful-restart.md, docs/guide/configuration.md, docs/guide/command-reference.md, docs/guide/add-path.md, docs/guide/plugins.md, docs/features/bgp-protocol.md
compare: website/compare/bgp.md, website/compare/nos.md
checked: website/compare/igp.md, website/developers/index.md, website/faq/faq.md, website/project/index.md, website/quality/functional-ci.md, website/use-cases/as112/index.md, website/use-cases/fleet-management/index.md, website/use-cases/flowspec-injection/index.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md
found-by: review
---
## Before

After its own restart, Ze ran route selection as routes arrived, without waiting for its peers to finish re-sending their tables.

With the Forwarding State bit, Ze tells a neighbor that it kept its routes while it was down. After a planned restart Ze set that bit from the configuration alone: with `fib { kernel { } }` and no `flush-on-stop true`, it was set for every address family of the session, also for FlowSpec, EVPN and VPN. Ze did not check that the kernel still had the routes, so a neighbor could send traffic to routes that were gone. In the long-lived graceful restart capability the bit was always set, also at a first start.

## After

After its own restart, Ze defers route selection per family until every peer that advertised Graceful Restart without the Restart State bit has sent End-of-RIB, or until a time limit (RFC 4724 Section 4.1). The limit is `bgp update-delay max-delay`. When you do not set it, Ze waits for at most 120 seconds, and only when a peer has graceful restart configured. `max-delay 0` turns the wait off. Peers that are themselves restarting, and peers without Graceful Restart, are not waited for. The kernel keeps the routes it preserved until selection finishes, and so does a VPP that kept running in its systemd unit. Before, Ze removed each route in VPP that it had not learned again 30 seconds after its start, even while it still waited for its peers.

Ze now sets the Forwarding State bit for an address family only after a planned restart, when it found in the kernel every route of that family that it had recorded at the stop. It can do so for IPv4 and IPv6 unicast, plain and labeled. Plain and labeled unicast use one table, so a lost route clears the bit of both. Both graceful restart capabilities carry the same answer. The bit is clear after a reboot, for FlowSpec, EVPN and VPN, with `max-delay 0`, and wherever Ze runs the VPP FIB, because Ze does not check which routes VPP kept. A neighbor then drops the old routes of Ze when the session is back, until Ze sends them again. Ze logs the reason once for each family, at level `info`.

When a neighbor restarts, two new settings bound how long Ze keeps its old routes. `end-of-rib-wait`, under `graceful-restart`, counts from the moment the neighbor is back: 360 seconds unless you set it. Before, Ze removed the old routes 5 seconds after the Restart Time, counted from the loss, even when the neighbor was back and still sending. `max-stale-time`, for each family under `long-lived`, limits the long-lived stale time that a neighbor asks for: one day unless you set it. Before, Ze kept the routes for as long as the neighbor asked, up to 194 days.

A client of a route server or route reflector now gets the kept route of a restarting neighbor when the other source of the prefix goes away. Before, it got a withdrawal. When a long-lived stale period starts, each neighbor gets the stale routes once, and no longer the whole address family again.

A neighbor that asks for a route refresh before Ze has sent its End-of-RIB now gets the answer after it, between the two markers of enhanced route refresh. `clear bgp rib out` says that it postponed the family. For a neighbor whose routes `bgp-rib` selects, the command only queues the refresh, which waits in the same way.

A neighbor with enhanced route refresh no longer loses a route that Ze sent it just before a refresh. This could happen to a client of a route server or route reflector, and to any neighbor when a commit added a configured route just before the refresh: Ze told the client that the refresh was complete without the newest route, and the client then removed it. Ze now waits until it has recorded every route that it sent before the refresh. If that takes more than 10 seconds, Ze sends the routes it has, does not say that the refresh is complete, and logs the command that repeats it. Ze also sends the whole refresh again itself when the record arrives. One case is still open: after a restart of the `bgp-rib` process alone, a refresh can make such a neighbor drop routes that Ze itself announced, until Ze sends them again or the session restarts.

A session that ended while Ze held its first routes no longer leaves its routes in Ze. `clear bgp rib out` in a network instance no longer reaches the peers of the default instance, and the command that Ze gives to repeat a refresh names the network instance.

When Ze runs `bgp-rib` as a separate process, the last End-of-RIB after a restart no longer makes that process miss its time limit on a router with a large table. Before, `bgp-rib` selected the routes of the whole address family before it answered Ze.

**Who must act:** if a router forwards no traffic, such as a dedicated route reflector, name its address families under `graceful-restart forwarding-state-always`. Otherwise its neighbors drop its routes after a restart, until it sends them again. If you rely on long-lived stale routes for more than one day, raise `max-stale-time` for that family.

## Corrects

The 9 November update said that after a restart, route selection waits for End-of-RIB "from restarting peers". It waits for the peers that are not restarting. The 23 November update added that Ze waits only when `bgp update-delay max-delay` is set. It now also waits without that setting, for at most 120 seconds, when a peer has graceful restart configured.

## Exposure

none

## Upstream

none

## Asked by

none
