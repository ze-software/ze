---
spec: tproxy-intercept-2-mark-routing-rules-and-local-routes
topic: Kernel
feature: static-routes
---

## Before

Named routing tables had to be split across two separate blocks (`routing-table { table <name> { id <n>; } }` and `static { table <name> { route ...; } }`), static routes did not support Linux `RTN_LOCAL` local delivery routes for transparent proxy traffic, and kernel `ip rule` entries could only be created indirectly through `policy route` (which required `firewall` and raw numeric table IDs).

## After

Named routing tables and standalone routing rules are now configured under a single top-level `routing` container (`routing { table <name> { id <n>; description "..."; static { route ... } } rule <name> { ... } }`, while `static { table default { route ... } }` stays for the main table), and writing a nested `static` block inside a `routing { table ... }` entry automatically loads the `static` plugin without requiring a top-level `static { }` block. Inside named routing tables on the Linux `kernel` data plane, routes can declare `local { interface <name>; }` to install `RTN_LOCAL` routes (`proto 251`, `SCOPE_HOST` on IPv4) that bypass Loc-RIB and redistribution and appear in `show rib static`. Operators can also declare standalone `routing { rule <name> { ... } }` entries matching IPv4 or IPv6 packet fwmarks (with optional `mark-mask` and `input-interface`, refusing priority `30000` and `policyroute`'s reserved `0x50000..0x5FFFF` mark range) targeting a named routing table without configuring `policy route` or `firewall`, inspect active rules with `show routing rule` (narrowed via `| limit name`, `| limit family`, or `| limit table`), and rely on unified VPP data-plane refusal for both `local` routes and `routing { rule ... }` entries while keeping `routing { table ... }`-only VPP configurations accepted.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
