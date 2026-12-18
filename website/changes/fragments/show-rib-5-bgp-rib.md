---
spec: show-rib-5-bgp-rib
topic: BGP
feature: bgp-protocol
---

## Before

BGP route inspection answered through `show bgp rib` with two separate JSON layouts (`routes` with top-level `peer`, `direction`, `best`, `stale`, `stale-level`, and `best-path` with `best-peer` and `multipath-peers` for `| best`), no envelope counters (`routes-total`, `prefixes-total`, `routes-selected`), and a whole-table default scope of `sent-received` rather than `received`. `| sent` was accepted beside `| advertised`, `show bgp rib rpf` served Loc-RIB RPF lookups, `| totals` and `| histogram` emitted BGP-only shapes counting paths rather than prefixes, and injected protocol tables (`show rib bmp`) refused `| best`, `| totals`, and shared filters such as `| limit longer`, `| limit next-hop`, and `| limit table`. Only unresolved next hops and SRv6 Service SIDs were marked on received rows (via `next-hop-resolvable`, `srv6-sid-resolvable`, and `ineligible-reason`); other candidacy exclusions had no row mark. Non-CIDR rows (VPN, EVPN, FlowSpec) carried no selection status, ADD-PATH rows appended ` [pathID=N]` to `prefix`, `| best` dropped ADD-PATH path identifiers, and `| ndjson` switched between a single-line document and per-row streaming at 256 rows. Under BGP multipath, a peer that was only a multipath sibling left its next hop installed in the Loc-RIB after session teardown until another route changed, and ties exceeding `maximum-paths` could pick different siblings across elections.

## After

`show rib bgp` now serves BGP's routing table in the unified fourteen-key `show rib` row shape and envelope (`routes`, `routes-total`, `prefixes-total`, `routes-selected`) across every view including `| best`, with BGP-specific route facts (`peer`, `direction`, `path-id`, `add-path`, `raw-nlri`, `stale`, `stale-level`, `origin-*`, `best`) nested under `attributes` alongside path attributes, `age` set to `null` on `| best` and advertised rows, and `prefix` carrying the bare prefix without `[pathID=N]`. Bare `show rib bgp` defaults to received routes (use `| sent-received` for both directions), `| advertised` is the single outbound scope word, `show bgp rib rpf` is replaced by `show rib rpf`, and operators can narrow BGP routes with `| limit origin <igp|egp|incomplete>`, `| limit stale <gr|llgr>`, and `| limit rpki <valid|invalid|not-found>` (which refuses with a cause and fix when origin validation is disabled, on outbound scopes, or when the receive store cannot answer). Every candidacy exclusion is reported via `hidden: true` and `hidden-reason` (`validation-ineligible`, `import-policy-denied`, `srv6-sid-invalid`, `next-hop-self`, `next-hop-unresolvable`, `srv6-sid-unresolvable`). Selection status (`selected`, `attributes.best`, `ecmp-paths`) is answered across all families including VPN, EVPN, and FlowSpec, and `| best` reads the election's recorded winner and multipath siblings without re-running elections. Multipath selection orders tied siblings deterministically by the decision process and withdraws a departed sibling's next hop from the Loc-RIB immediately when its session goes down. `| totals` and `| histogram` answer the unified `show rib` prefix-counting shapes, injected protocol tables (`show rib bmp`) support all shared `show rib` filters and views, and `| ndjson` emits one JSON line per row followed by one trailing line of envelope counters at every answer size.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
