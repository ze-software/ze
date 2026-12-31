---
spec: bgp-graceful-restart-rfc-defects-2-restart-marker
topic: Graceful Restart
feature: bgp-protocol
pages: docs/guide/graceful-restart.md, docs/guide/configuration.md, docs/guide/quickstart.md, docs/guide/plugins.md, docs/guide/route-reflection.md, docs/guide/bgp-resilience.md, docs/guide/tacacs.md, docs/plugin-development/protocol.md, docs/features/bgp-protocol.md
compare: website/compare/bgp.md
---

## Before

A BGP router sends an End-of-RIB marker to say that its neighbor now has the whole first table. Ze sent the marker after its static, default and configured routes, and did not wait for the routes that the RIB, the route server or the route reflector sends. A neighbor with graceful restart keeps the old routes of Ze while Ze restarts, and removes the ones it did not get again when the marker arrives. So after a restart of Ze it could drop routes that Ze sent a moment later, and lose traffic in between.

When the RIB plugin `bgp-rib` ran in its own process, one answer from Ze that came later than 5 seconds ended it. The BGP sessions stayed up, and the router had no BGP routes.

## After

In every session, the marker now follows the table: the routes of Ze itself, and those that the RIB, the route server or the route reflector had for the neighbor when the session came up. After a restart, Ze also selects its routes first. A neighbor in graceful restart no longer drops routes that Ze is about to send. You configure nothing for this.

No route waits for the marker, and the marker does not wait for a plugin or script that only announces routes of its own.

Ze does not wait for ever. When a plugin makes no progress with these first routes for 150 seconds, Ze sends the marker and the changes that waited, and logs `doctor-bgp-replay-fence-released` with the name of the plugin. A large table that keeps moving can take longer than that.

When Ze holds its first routes at a start, it now also waits until they are selected. When no plugin reports that in time, Ze sends them all the same, 30 seconds after the longest `max-delay` of all network instances. It logs `doctor-bgp-selection-not-reported`, and `show bgp update-delay` gives the new reason `selection-not-reported`. Check then that `bgp-rib` runs.

A `bgp-rib` in its own process now survives a late answer. It keeps its routes, reports one warning and asks again. After 60 seconds without an answer in time it stops, with an error that names the command to start it again.

**Who must act:** if you wrote an external plugin that sets `fences-live-forwards`, the marker now waits for its report too. Send the report when its first routes are out.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
