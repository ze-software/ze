---
spec: show-rib-9-static-connected
topic: CLI
feature: static-routes
---

## Before

Configured static routes were listed by `show static`, a list of routes each carrying its next hops in a nested `next-hops` list, the routing table as a kernel table number, and a skipped route marked by a `skipped` flag. Bare `show rib` did not list a route in a named routing table or a route Ze skipped, because neither enters the Loc-RIB, so `show static` was the only place they appeared. Connected interface prefixes had no command at all.

## After

Static and connected routes are part of the one route command. `show rib static`, the short form of `show rib | limit protocol static`, answers every configured static route, in the main table, in named tables and skipped, in the same row form as bare `show rib`: one row per next hop and one for a blackhole or reject route, `protocol` `static`, `selected` on each next hop static installed, `ecmp-paths` on the installed members of an equal-cost route, `distance` the route's own `distance` leaf or null, and `table` `default` for the main table or the routing-table name. The static fields (`forwarding-action`, `weight`, `bfd-profile`, `active`, `tag`, `description`, a named table's `table-id`, a skipped route's `skip-reason`) sit under `attributes`. `show rib static | skipped` keeps only the routes Ze could not program, and the `show rib` keys narrow the rows, so `show rib static | limit table lns` lists the routes of table `lns`. `show rib connected` answers each connected prefix, one row per interface address that covers it, with a null `next-hop`. Both answer the same when the plugin runs as a separate process. `show static` is gone and is refused as an unknown command.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
