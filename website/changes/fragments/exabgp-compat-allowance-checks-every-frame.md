---
spec: exabgp-compat-allowance-checks-every-frame
topic: BGP
feature: exabgp-compatibility
found-by: interop
---

## Before

When a script announced the same local route twice, Ze could send the second announcement to a neighbor that already held it. An ExaBGP helper could also lose its first announcement if it started before it learned which neighbor it was allowed to update.

## After

Ze keeps the latest local selection without sending the neighbor a second copy of an identical advertisement. A route refresh still sends the route again. A scoped helper starts with its current neighbor permissions, so its first announcement reaches the configured neighbor.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
