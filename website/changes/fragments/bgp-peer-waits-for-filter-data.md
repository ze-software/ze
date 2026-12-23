---
spec: bgp-peer-waits-for-filter-data
topic: BGP
feature: irr-bgp-import-filtering
pages: docs/guide/irr-filtering.md, docs/guide/bgp-peering.md, docs/guide/monitoring.md, docs/guide/plugins.md, docs/guide/configuration.md, website/use-cases/route-server/index.md
compare: none: the comparison pages list IRR filtering and external filter plugins, not when a filtered peer starts
---

## Before

A BGP peer filtered by IRR came up before Ze had its prefix list. Ze rejected
every route the peer announced, then asked for the routes again with
ROUTE-REFRESH once the list arrived. A peer without Route Refresh never got
those routes back. A router that used an IRR list for BGP alone got no warning
when the IRR server started to answer nothing for it, and no metric counted a
PeeringDB question that failed.

## After

A peer filtered by IRR comes up once its list is stored, and that list judges
its first routes. Until then Ze does not dial the peer. If the peer connects
first, Ze reads its OPEN and sends its own when the list is there. If the list
takes longer than half the peer's hold time, or 30 seconds, Ze closes the
connection with no NOTIFICATION and keeps fetching, so the peer's next attempt
finds the list. Tests with FRR 10.7.1 and BIRD 3.4.1 show both connecting again
and coming up.

A list stored before a restart is used at once, whatever its age. If nothing is
stored and the IRR server does not answer, the peer stays down.
`show bgp peer` gives the reason `filter-data-wait`, names the AS-SET, and gives
the command that asks again. `session irr enabled false` starts the peer with no
IRR filtering. After one minute `ze doctor` reports the waiting peer, and the
gauge `ze_peer_filter_data_wait` reads 1 for as long as it waits. A session that
is already up is not touched when its list changes.

A refresh that fails or returns nothing keeps the stored list. `ze doctor` now
reports a stale list that only BGP uses, as `doctor-irr-list-stale`, and
`ze_irr_refresh_outcomes_total` counts a failed PeeringDB question as
`discovery-failed`.

A filter plugin of your own can ask for the same wait: it declares `peers-wait`
on its filter and answers `peer-ready`.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
