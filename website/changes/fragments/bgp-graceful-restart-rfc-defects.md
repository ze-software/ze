---
spec: bgp-graceful-restart-rfc-defects
topic: BGP
---
## Before

After its own restart, Ze ran route selection as routes arrived, without waiting for its peers to finish re-sending their tables.

## After

After its own restart, Ze defers route selection per family until every peer that advertised Graceful Restart without the Restart State bit has sent End-of-RIB, or until a time limit (RFC 4724 Section 4.1). The limit is `bgp update-delay max-delay`. When you do not set it, Ze waits for at most 120 seconds, and only when a peer has graceful restart configured. `max-delay 0` turns the wait off. Peers that are themselves restarting, and peers without Graceful Restart, are not waited for. The kernel keeps the routes it preserved until selection finishes, and so does a VPP that kept running in its systemd unit. Before, Ze removed each route in VPP that it had not learned again 30 seconds after its start, even while it still waited for its peers.

## Corrects

The 9 November update said that after a restart, route selection waits for End-of-RIB "from restarting peers". It waits for the peers that are not restarting. The 23 November update added that Ze waits only when `bgp update-delay max-delay` is set. It now also waits without that setting, for at most 120 seconds, when a peer has graceful restart configured.

## Exposure

none

## Upstream

none

## Asked by

none
