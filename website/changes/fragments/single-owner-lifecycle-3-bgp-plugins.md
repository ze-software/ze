---
spec: single-owner-lifecycle-3-bgp-plugins
topic: BGP
feature: bgp-protocol
found-by: interop
---

## Before

An unversioned `bgp-adj-rib-in` validation verdict (`msgID` 0, including `accept-routes` and `reject-routes` without a message ID) that arrived after a route was withdrawn stayed buffered for up to a minute and was applied to the next announcement of the same prefix without validating it.

Forked route-installing plugins (`bgp-rib`, `ospf`, `isis`, `static`, and `connected`) created their route-install sink on a background context, and forked `bgp-rib` next-hop metric lookups derived their timeout from a background context, so stopping a forked plugin could hang waiting on unanswered engine RPCs.

When a peer-state delivery to a plugin timed out or failed, the BGP server logged a warning and continued to downstream plugins while leaving the failed plugin alive with stale state; a cyclic ordering declaration from an external plugin could also fall back to alphabetical process-name order and invert `bgp-gr` and `bgp-rib` on peer-down. After a peer reconnected and finished End-of-RIB (or reconnected without preserving any retained family), `bgp-gr` purged stale routes without releasing the retained cycle, leaving `gr-state` in `show rib bgp | status` until the safety timer expired.

## After

Unversioned validation decisions (`msgID` 0) now apply only to a pending or installed route currently stored. When no route is present they are dropped without buffering, reported under `dropped` in batch and individual command answers, and counted under `validation-decisions-dropped` in `show bgp adj-rib-in status`. `accept-routes` and `reject-routes` accept optional trailing `[<msgID> [<peerOwner> <connectionID>]]` arguments matching `batch-validate` so validators answering an UPDATE event ahead of route ingestion can still buffer with exact source provenance.

All five forked route-installing plugins bind their route-install sink to their plugin run context, and forked `bgp-rib` next-hop metric lookups derive their timeout from that same context. Cancelling the run context unblocks in-flight engine RPCs immediately and exits quietly without triggering persistent-failure retries or connection-close warnings.

When peer-state delivery to a plugin fails or times out while the daemon is running, Ze warns naming the plugin, peer, event, and `ze.plugin.delivery.timeout`, stops the failed plugin generation so the supervisor raises the crash report and applies its declared failure policy, and then continues to the remaining recipients. Stage 1 startup refuses any external plugin ordering declaration that closes a dependency cycle with the selected plugins, and peer-state sorting no longer falls back to process name order. When Graceful Restart completes via End-of-RIB or a reconnect that purges every retained family, `bgp-gr` immediately releases the retained cycle so `gr-state` clears from `show rib bgp | status` right away.

## Corrects

none

## Exposure

none

## Upstream

none

## Asked by

none
