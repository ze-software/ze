---
spec: bgp-local-address-lifecycle
topic: BGP
feature: bgp-protocol
pages: docs/guide/bgp-peering.md, docs/guide/vrrp.md, docs/guide/monitoring.md, docs/architecture/api/commands.md
compare: none: searched docs/comparison.md, website/compare/bgp.md and website/compare/nos.md for local address and Connection Rejected; no row covers either
checked: docs/features/bgp-protocol.md, docs/guide/config-reload.md, docs/features/interfaces.md, website/compare/bgp.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md
---

## Before

A commit could remove an interface address that a BGP peer used as its local address, and the session then failed. A peer whose local address was on no interface tried to connect again and again, after 5 to 60 seconds each time, and `show bgp peer` gave only the reason `connect-failed` with the socket error. Ze closed most of the BGP connections that it refused without a message, so the neighbor could not tell a refusal from a network fault.

## After

Ze refuses a commit that removes an address BGP still uses. The refusal names the peer, the address, the interface or VRRP group that had it, and the fix.

A peer whose local address is on no interface now waits. `show bgp peer` shows it as `idle` with the reason `address-wait` and names the address, and `ze show doctor` reports it after one minute. The peer starts by itself: Ze looks again at once when an address appears, and every 10 seconds otherwise. This lets a BGP peer use a VRRP `virtual-address`: the peer waits on the backup router and starts when that router becomes master. Set `connection local accept false` on such a peer, because Ze still refuses to start BGP, or to commit the peer, when it must listen on an address the router does not have. A VRRP group that does not own the address also needs `accept-mode true`.

An established session does not end because its address goes away without a commit. It ends when TCP fails or the hold time ends, and the peer then waits.

Ze now answers a BGP connection that it refuses with the NOTIFICATION Cease / Connection Rejected before it closes the connection.

Peers with `connection local ip auto` and members of a dynamic peer group do not wait for an address. A commit that moves a VRRP `virtual-address` from one group to another does not stop the sessions on it.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
