---
change: policy-shaper-subscriber-rates
topic: BNG
---

## Before

Subscriber rate limiting was configured as a single `l2tp shaper` block (`qdisc-type`, `default-rate`, `upload-rate`) with no named policies, no PPPoE transport or per-interface shaper selection, no `mode policer` option, no RADIUS policy selection via `Filter-Id`, and no WISPr bandwidth attributes.

## After

Operators define named shaper policies under `policy shaper <name>` (`mode tbf | htb | policer`, mandatory `download-rate`, optional `upload-rate` defaulting to `download-rate`) and reference them from `l2tp { shaper <name>; }` and `pppoe { shaper <name>; interface <if> { shaper <name> | none; } }`. Commits validate mode compatibility per consumer backend (kernel accepts `tbf`, `htb`, and `policer`; VPP PPPoE accepts `policer` and rejects `tbf` and `htb` while preserving co-configured kernel L2TP). RADIUS Access-Accept and CoA accept `Filter-Id = "shaper:<name>"` (alongside `cos:<profile>`) and `WISPr-Bandwidth-Max-Up` / `WISPr-Bandwidth-Max-Down` (Vendor 14122, Types 7 and 8), supporting single-direction rates when one direction is omitted and refusing unknown, incompatible, or conflicting rate attributes.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
