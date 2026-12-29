---
spec: bgp-graceful-restart-rfc-defects-2-llgr-egress
topic: Graceful Restart
feature: bgp-protocol
pages: docs/guide/graceful-restart.md, docs/features/bgp-protocol.md, docs/guide/bgp-policy.md, docs/guide/config-reload.md, docs/guide/bgp-resilience.md, docs/guide/route-reflection.md, docs/guide/network-instances.md, docs/guide/plugins.md
compare: none: the comparison rows for long-lived graceful restart stay Partial because of the forwarding bit, which this work does not change
checked: website/compare/bgp/core.md, website/compare/bgp/policy.md, website/compare/nos.md, website/quality/functional-ci.md, website/use-cases/as112/index.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md
---

## Before

When a BGP neighbour's session ended and its routes entered the long-lived graceful restart (LLGR) period of RFC 9494, Ze sent those stale routes to every internal neighbour, including one that had not announced LLGR. Such a neighbour received them with NO_EXPORT and LOCAL_PREF 0. External neighbours without LLGR already received a withdrawal.

Inside a named network instance (VRF), a route server or route reflector relayed no routes between the neighbours of that instance.

## After

Ze now withdraws long-lived stale routes from every neighbour that did not announce LLGR, internal neighbours included. An internal neighbour can opt in, on the peer or on its group:

```
session { advertise-llgr-stale enable; }
```

It then receives the stale routes with LLGR_STALE, NO_EXPORT and LOCAL_PREF 0. The peer's own value replaces the value of its group. A commit applies the setting without restarting the session.

**Who must act:** if you use LLGR on any peer, look for internal neighbours that do not announce it. If one of them relied on stale routes, enable LLGR on that neighbour or set `advertise-llgr-stale enable` for it in Ze. Otherwise it loses those routes when the long-lived period starts, unless it has another path.

Ze refuses `enable` on a peer that the configuration shows to be external, and prints the command that corrects it. A group with a listen range can use it, because the AS of a member is known only when it connects. An external member that did not announce LLGR still gets no stale routes, and Ze logs why once per session.

This work also fixed faults in how Ze handles stale routes:

- LLGR_STALE stays on a route through every import and export filter, whatever a filter or the neighbour's `community send` setting removes.
- NO_EXPORT stays on a stale route sent to an internal neighbour without LLGR, even when `community send` leaves out standard communities.
- A route chosen to replace a withdrawn one keeps its stale marking. Before, a neighbour without LLGR could receive it as a fresh route.
- A neighbour that connects, reconnects or asks for a route refresh during the long-lived period no longer receives stale routes as fresh ones.
- A route that an export policy held back is still marked stale if it is sent after its source entered the long-lived period.
- A route reflector client that connects while another neighbour is in graceful restart now receives the reflected routes. Before, it could receive none.
- A committed export policy change now also applies to the routes that a route server or route reflector keeps for a neighbour whose session has ended.
- `request bgp rib attach-community` makes stale routes least preferred only when the community is LLGR_STALE. Before, any community did.
- When a session enters ordinary graceful restart, Ze no longer sends its unchanged routes to every neighbour again.
- A commit that removes `long-lived` while routes are held now ends their long-lived period and withdraws them. Before, neighbours without LLGR received them as ordinary routes. Routes still in the ordinary restart time stay until it ends.

A route server or route reflector now relays routes between the neighbours of a named network instance, and `advertise-llgr-stale` works there too. BGP in a named network instance is still experimental, and support for it is planned for after the first release.

Three more faults in named network instances are fixed:

- When an RPKI cache change touches routes of several instances, each instance now gets its own result. Before, a route in a named instance could stay valid after the cache said otherwise.
- An external plugin that the configuration pins to one instance can no longer name another instance in a command.
- `send bgp blackhole` now checks the blackhole agreement of the neighbour in its own instance. Before, it read the agreement from the default instance.

## Corrects

The 13 July and 20 July updates said that internal neighbours without LLGR receive stale routes with NO_EXPORT and LOCAL_PREF 0. That was the default until this change. It now needs `advertise-llgr-stale enable`.

The release note `vrf-4e-2-bgp-vrf-engine` said that BGP in named network instances ran with no route leakage, and that the route server and route reflector worked there. Neither relayed routes inside a named instance until this change, and the first two faults under Exposure could carry routes between instances.

## Exposure

Only configurations with BGP in a named network instance were exposed. With `rs-fast-path true` on a neighbour in a named instance, its routes could reach route server clients of the default instance. Two neighbours with the same address in different instances could also receive each other's updates. An external plugin pinned to one instance could read another by naming it. `send bgp blackhole` could send the BLACKHOLE community to a neighbour that had not agreed to it. Tests showed these faults. We know of no case outside the tests.

## Upstream

none

## Asked by

none
