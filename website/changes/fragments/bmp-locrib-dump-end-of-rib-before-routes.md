---
spec: bmp-locrib-dump-end-of-rib-before-routes
topic: BMP
feature: bmp-delivery
found-by: review
---

## Before

With `bgp bmp sender loc-rib true`, a BMP collector received the IPv4 and IPv6
End-of-RIB markers before the dumped Loc-RIB Route Monitoring messages arrived.
Because the dump scope closed as soon as the replay request was queued, the
routes that followed matched no scope and fanned out to every connected
collector rather than only the collector that requested the dump. When `bgp-rib`
ran as a separate process, split best-change chunks dropped their correlation
token on JSON encoding, and a concurrent withdrawal during a dump could overtake
the replayed route.

## After

A BMP collector with `loc-rib true` now receives its Loc-RIB dump in RFC 7854
Section 5 order: Loc-RIB Peer Up, then every dumped Route Monitoring message
bound strictly to the requesting collector connection, and only then the IPv4
and IPv6 End-of-RIB markers once `bgp-rib` signals `bgp-rib/replay-complete`
after the final batch (including when one or both families are empty). The
correlation token (`replay-id`) now survives JSON encoding alongside `replay`,
so forked `bgp-rib` chunks stay scoped to the requesting collector and precede
the markers. `bgp-rib` serializes replay emission against concurrent incremental
withdrawals so a withdrawn route is never revived on a collector, and withholds
completion if any batch fails to emit. If `bgp-rib` stops answering for 30
seconds without sending a batch or completion, Ze logs a warning and resets the
waiting collector session without sending End-of-RIB or Termination so its
reconnect requests a fresh dump.

<!-- source: internal/component/bgp/plugins/bmp/bmp_locrib.go -- BMPPlugin.emitReplayRequest, BMPPlugin.handleBestChange, BMPPlugin.handleReplayComplete, BMPPlugin.closeDumpFamilies, BMPPlugin.runDumpDeadlineWorker -->
<!-- source: internal/component/bgp/plugins/bmp/sender.go -- senderSession.resetSession, senderSession.writeRouteMonitoringOnConn -->
<!-- source: internal/component/bgp/plugins/rib/rib_bestchange.go -- RIBManager.replayBestPaths, bestChangeEmitMu -->
<!-- source: internal/core/bgp/ribevents/ribevents.go -- BestChangeBatch.MarshalJSON, BestChangeBatch.UnmarshalJSON, ReplayComplete -->

## Corrects

2026-07-27: the 27 July update said that BMP dumps closed every family they
owed and carried a token keeping concurrent collectors' dumps apart. Because
`bgp-rib` processes replay requests asynchronously from its subscription queue,
those markers actually arrived before the routes and the late routes fanned out
to every connected collector; both guarantees now hold against the live RIB,
both internal and forked, and on `pmacct`.

## Exposure

none

## Upstream

none

## Asked by

none
