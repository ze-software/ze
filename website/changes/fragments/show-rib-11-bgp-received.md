---
spec: show-rib-11-bgp-received
topic: BGP
feature: bgp-protocol
---

## Before

Refusals, doctor remedies, and replay diagnostics for BGP Adj-RIB-In and pre-policy route inspection pointed operators at the retired `show bgp rib` command and placed `| limit` filters after the view (`ze show bgp rib | pre-policy | limit peer <peer> | limit family <afi/safi>`). Several pre-policy refusals returned bare errors without a cause or fix command, and bare pipe names (`peer`, `family`, `prefix`, `exact`, `covering`) printed a legacy "moved under `| limit`" hint. Both `| adj-rib-in` and `| pre-policy` rejected shared `show rib` `| limit` keys such as `table`, `longer`, and `next-hop` as well as BGP attribute and policy-list filters (`path`, `regexp`, `community`, `origin`, `community-list`, `as-path-list`, and `rpki` on `| adj-rib-in`), and emitted store-specific top-level fields without BGP selection state.

## After

Every BGP Adj-RIB-In and pre-policy refusal, doctor code remedy, replay diagnostic, and selected local-origin mismatch error now names `ze show rib bgp` with all `| limit` filters before the view, and every pre-policy refusal reports a problem, cause, and runnable fix command. Former bare filter pipe names receive the standard unknown-operation refusal. Both `show rib bgp | adj-rib-in` and `show rib bgp | pre-policy` now return the unified `show rib` envelope (`routes`, `routes-total`, `prefixes-total`, `routes-selected`) and fourteen top-level core fields with store metadata and decoded BGP path attributes under `attributes`. On `| adj-rib-in`, `selected` reports BGP's live best-path and multipath selection (refusing the query rather than defaulting to `false` if the BGP RIB cannot answer), and `hidden` / `hidden-reason` report `validation-ineligible` and `import-policy-denied`; on `| pre-policy`, `selected`, `hidden`, `hidden-reason`, and `routes-selected` are JSON `null` while `coverage` and `selection-totals` remain alongside `routes`. Both views now honor every shared `show rib` `| limit` key (`family`, `longest-match`, `covering`, `longer`, `exact`, `prefix`, `next-hop`, `table`) and BGP attribute and configured policy-list filters (`peer`, `asn`, `path`, `regexp`, `community`, `origin`, `community-list`, `as-path-list`, updated live on `policy` reloads), plus `| limit rpki` on `| adj-rib-in`. Filtering on facts a store does not keep (`| limit stale` on both views, and `| limit rpki` on `| pre-policy`) is refused with the corresponding `ze show rib bgp ... | received` fix.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
