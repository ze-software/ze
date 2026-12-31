---
spec: bgp-graceful-restart-rfc-defects
topic: BGP
---
## Before

After its own restart, Ze ran route selection as routes arrived, without waiting for its peers to finish re-sending their tables.

With the Forwarding State bit, Ze tells a neighbor that it kept its routes while it was down. After a planned restart Ze set that bit from the configuration alone: with `fib { kernel { } }` and no `flush-on-stop true`, it was set for every address family of the session, also for FlowSpec, EVPN and VPN. Ze did not check that the kernel still had the routes, so a neighbor could send traffic to routes that were gone. In the long-lived graceful restart capability the bit was always set, also at a first start.

## After

After its own restart, Ze defers route selection per family until every peer that advertised Graceful Restart without the Restart State bit has sent End-of-RIB, or until a time limit (RFC 4724 Section 4.1). The limit is `bgp update-delay max-delay`. When you do not set it, Ze waits for at most 120 seconds, and only when a peer has graceful restart configured. `max-delay 0` turns the wait off. Peers that are themselves restarting, and peers without Graceful Restart, are not waited for. The kernel keeps the routes it preserved until selection finishes, and so does a VPP that kept running in its systemd unit. Before, Ze removed each route in VPP that it had not learned again 30 seconds after its start, even while it still waited for its peers.

Ze now sets the Forwarding State bit for an address family only after a planned restart, when it found in the kernel every route of that family that it had recorded at the stop. It can do so for IPv4 and IPv6 unicast, plain and labeled. Plain and labeled unicast use one table, so a lost route clears the bit of both. Both graceful restart capabilities carry the same answer. The bit is clear after a reboot, for FlowSpec, EVPN and VPN, with `max-delay 0`, and wherever Ze runs the VPP FIB, because Ze does not check which routes VPP kept. A neighbor then drops the old routes of Ze when the session is back, until Ze sends them again. Ze logs the reason once for each family, at level `info`.

**Who must act:** if a router forwards no traffic, such as a dedicated route reflector, name its address families under `graceful-restart forwarding-state-always`. Otherwise its neighbors drop its routes after a restart, until it sends them again.

## Corrects

The 9 November update said that after a restart, route selection waits for End-of-RIB "from restarting peers". It waits for the peers that are not restarting. The 23 November update added that Ze waits only when `bgp update-delay max-delay` is set. It now also waits without that setting, for at most 120 seconds, when a peer has graceful restart configured.

## Exposure

none

## Upstream

none

## Asked by

none
