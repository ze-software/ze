---
spec: compact-adj-rib-in-storage
topic: BGP
feature: bgp-protocol
pages: docs/features/bgp-protocol.md, docs/guide/command-reference.md, docs/guide/monitoring.md, docs/guide/health-checks.md, docs/guide/network-instances.md, docs/guide/plugins.md, docs/guide/route-reflection.md
compare: website/compare/bgp.md, website/compare/bgp/selection.md
checked: website/compare/nos.md, website/compare/nos/routing.md, website/developers/index.md, website/use-cases/flowspec-injection/index.md, website/use-cases/route-server/index.md, website/use-cases/transit-edge-rpki/index.md
found-by: review
---

## Before

Ze keeps each route that it receives once, to choose the best path. Where the
`bgp-adj-rib-in` plugin runs, for example on a route server, it keeps a second copy, to
send the route again. That copy was text and took about 440 bytes for each route. One
full table from one neighbor (1,048,248 IPv4 and IPv6 routes) took 461 MB there. When
all routes were withdrawn, 15 MB of their attributes stayed in memory.

With `maximum-paths` above 1, two routes with the same AS path could stop being used
together after many route changes, because Ze no longer saw that the paths were equal.

`request mrt dump-rib` could write a route that was withdrawn during the dump with
the attributes of another route.

## After

The second copy is binary and takes about 49 bytes for each route: 51 MB for the same
table. The first copy takes 104.4 MB, where it took 116.7 MB. When all routes are
withdrawn, 3.4 MB stays in `bgp-rib` and 1.9 MB in `bgp-adj-rib-in` (the last released
values kept in each section's queue). Ze stores each set of attributes once, also when
thousands of routes use it, and frees it once no command or route change still reads it.
There is nothing to configure.

These figures are from one recorded RouteViews table, measured in the two stores
outside a running router. With ten neighbors and 10,236,321 routes, the two stores took
1,022 MB and 563 MB.

One thing is slower. To write the attributes of a route out again, for a command or a
replay, takes 314 ns of processor time where it took 215 ns. To withdraw and announce a
route takes 1,172 ns where it took 1,668 ns. The choice of the best path does not write
attributes out.

What you can see:

- `show metrics pool` has new columns. `waiting-slots` and `waiting-bytes` are released
  and not freed yet, and some always wait. `free-slots` and `free-bytes` are ready for
  the next route. They replace `dead-slots` and `dead-bytes`.
- The same command and the `ze_attr_pool_*` metrics have no row for `origin`, `med`,
  `local-pref`, `originator-id` and `atomic-aggregate` any more, because Ze keeps them
  as numbers. `labels` and `attribute-list` are new.
- In `show rib bgp | adj-rib-in`, `attr-hex` no longer has MP_REACH_NLRI and
  MP_UNREACH_NLRI, which listed the other routes of the same UPDATE.
- `ze doctor` has three new reports. Two say that a route store is full, and that the
  older route went when its replacement was refused. One says that a read has kept Ze
  from freeing attributes for more than 30 seconds. A new metric,
  `ze_bgp_peer_routes_total`, counts refused routes for each configured neighbor, from 0.
- A plugin that sends stored routes writes `attr`, `next-hop` and `nlri` as base64,
  where it wrote `attr-hex`, `next-hop-hex` and `nlri-hex`.

Equal AS paths stay equal for as long as a route uses them, so equal paths stay in use
together. The MRT dump writes each route with its own attributes.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
