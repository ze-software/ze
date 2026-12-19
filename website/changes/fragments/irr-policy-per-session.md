---
spec: irr-policy-per-session
topic: BGP
feature: irr-bgp-import-filtering
---

## Before

Two BGP sessions with the same remote AS could use the same IRR prefix list
even when you configured different AS-SETs. Either session could accept the
other session's prefixes and reject its own.

## After

Use `filters [ bgp-filter-irr ]` on import. Each session uses its peer's
AS-SET, then its group's, then the set registered in PeeringDB. If there is
no set, Ze uses the prefixes registered to the remote AS. To choose one set
directly, use `bgp-filter-irr:AS-TEST`. Replace numeric and variable suffixes
before you reload. Ze refuses them.

`show bgp irr` lists which peers use each set and how Ze selected it.
An idle listen-range member keeps its place while Ze retains its routes
during Graceful Restart. If another AS takes the address, Ze withdraws the
old routes before the new session comes up.

## Corrects

none

## Exposure

The shared-list error affected BGP import filters on sessions with the same
remote AS and different sets. Sessions that intentionally shared a set
already used the same list.

## Upstream

none

## Asked by

none
