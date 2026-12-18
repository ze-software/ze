---
spec: show-rib-10-kernel-route-keys
topic: CLI
---

## Before

`show route` named a kernel route's prefix, gateway, and egress interface
`destination`, `nexthop`, and `device` in JSON output, table column order, and
`| resolve`/`| origin` address decoration, while `show route lookup` and
`show rib` already used `prefix`, `next-hop`, and `interface`. The offline
`ze interface routes` command printed `DESTINATION`, `NEXTHOP`, and `DEVICE`
column headings. The Looking Glass RFC 8522 `show/route` text endpoint read
gateways from `gateway` (a key no command emitted) and expected `interface` on
`show route` rows (which emitted `device`), so its text lines never showed a
route's gateway and omitted the egress interface on prefix queries.

## After

`show route` now names each kernel route's prefix, gateway, and egress
interface `prefix`, `next-hop`, and `interface`, matching `show route lookup`
and `show rib`, with no legacy aliases. Connected routes continue to omit
`next-hop`, and `show route lookup` keeps `destination` for the queried IP
address. `| table`, `| resolve`, `| origin`, `| select`, `| where`, and the
offline `ze interface routes` table all use the same `prefix`, `next-hop`, and
`interface` field names. The Looking Glass RFC 8522 `show/route` text endpoint
now reads `prefix`, `next-hop`, and `interface` directly and prints
`via <next-hop>` and `dev <interface>` for both prefix queries and address
lookups.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
