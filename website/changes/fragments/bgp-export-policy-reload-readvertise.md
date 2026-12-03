---
spec: bgp-export-policy-reload-readvertise
topic: BGP
feature: bgp-protocol
found-by: review
---

## Before

Editing a BGP export filter chain, a built-in next-hop step, an export prefix-list, a `modify` rule, a `remove-private-as` rule, a `family-filter`, a `community` or `blackhole` rule, or a `role` export rule and reloading updated only routes advertised after the reload. Routes already advertised to established peers kept their old attributes or remained advertised until the source sent a new UPDATE, a ROUTE-REFRESH ran, or the BGP session restarted.

## After

Committing or reloading a BGP export policy or egress filter-definition change now reconciles previously advertised routes on every affected established peer without restarting its BGP session. Modified attributes are re-advertised, newly permitted routes are announced, newly rejected routes are withdrawn, unchanged local routes are suppressed, unaffected peers stay silent, fail-closed filter errors preserve held advertisements, and rolled-back reloads send nothing. On explicit route-server or route-reflector peers without `bgp-adj-rib-in`, configured local and FlowSpec routes still reconcile and Ze logs a warning naming the `bgp-adj-rib-in` configuration needed for received routes.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
