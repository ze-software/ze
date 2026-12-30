# Forward Congestion Pool Design

How ze handles slow destination peers without dropping routes or consuming
unbounded memory. This document records the design decisions for the overflow
pool, buffer ownership, weighted access, and backpressure.

<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdPool, peerPool, fwdItem -->
<!-- source: internal/component/bgp/reactor/bufmux.go -- MixedBufMux, BufMux, combinedBudget -->
<!-- source: internal/component/bgp/reactor/forward_pool_weight.go -- overflowPoolBudget, overflowFanOut -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- peerPool, fwdPool -->
<!-- source: internal/component/bgp/reactor/session.go -- getReadBuffer -->

## Invariant

**Congestion does not silently discard a current route.** If the system cannot
deliver a current route to a peer, it buffers the route or tears down the
session. An announcement from an ended source session is different: it is no longer a
current route and is discarded before writing. So is one that a new import policy
rejects ([below](#a-change-of-the-import-policy-and-what-waits)). The withdrawals of such an item are
still written, because nothing else names those routes
([Shared ownership admission](update-building.md#shared-ownership-admission)).
<!-- source: internal/component/bgp/reactor/ended_source_withdrawal.go -- writeEndedWithdrawals -->
<!-- test: internal/component/bgp/reactor/ended_source_rails_test.go TestQueuedWithdrawalOutlivesTheSessionOfItsSource, TestSourceEndsWhileItsWithdrawalIsWritten -->

Each live `fwdItem` retains the source peer and its receive-time forwarding
generation. The worker checks that the source is still Established, is not
stopping, and still has that generation. Publishing Established advances the
generation, so queued traffic from the previous connection cannot become live
traffic from its replacement. Items without a live source peer, such as local
origination, do not use this source-session check.
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdItem, forwardSourceCurrent, fwdBatchHandler -->
<!-- source: internal/component/bgp/reactor/peer.go -- setState -->

## Two-Tier Pool Model

Forward dispatch uses separate pools for read buffers, per-peer modified output,
and shared overflow accounting:

| Pool | Scope | Size | Buffer size | Lifecycle |
|------|-------|------|-------------|-----------|
| Read/build BufMux | All sessions | Auto-sized combined byte budget | 4K before Extended Message, 64K after negotiation | Process lifetime |
| Outgoing Peer Pool | One destination peer | 64 buffers | Negotiated (4K or 64K) | Peer add to peer remove |
| Forward overflow MixedBufMux | All destination peers | Auto-sized byte budget | Mixed: 64K blocks, subdivisible to 4K | Reactor lifetime |

Session reads take buffers from shared `BufMux` instances. Destination peers get
an `Outgoing Peer Pool` for copy-on-modify output. When a destination worker's
channel is full, `dispatchOverflow` may take a handle from the forward overflow
`MixedBufMux`; if that pool is denied or exhausted, the item is still queued and
congestion thresholds escalate (denial at 80%, teardown at 95%).

<!-- source: internal/component/bgp/reactor/session.go -- getReadBuffer -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- peerPool, dispatchOverflow, overflowMux -->

### The second reason an item takes the overflow path: order

A full channel is not the only route into overflow. A destination peer that is
still inside its initial route sync has UPDATEs of its own that must reach the
wire first. Both forwarding rails ask `Peer.forwardOrderHold()` before they
dispatch, and send the item to `dispatchOverflow` when the answer is yes.
`drainOverflow` keeps the item there while the same predicate stays true
(`takeOverflowReleased`), so a forwarded withdraw cannot overtake a queued announce of
the same prefix and leave the peer holding a route that was withdrawn. Gate and
hold are ONE predicate on purpose: a gate wider than its hold parks items
nothing will release, and a hold wider than its gate releases items the gate
never parked.

A batch is written in the order it was queued. Nothing sorts it by kind: an
announce and a withdraw of one prefix are order-sensitive, and the whole batch
leaves in a single flush, so a partition by kind would invert that pair and buy
no time.

Overflow superseding preserves this order as well. When a new item has the same
body as an older queued item, the older item is removed and the new item goes at
the tail. Replacing the older slot in place would put a recovery announcement
before an intervening withdrawal and leave the destination withdrawn. The queue
depth stays unchanged, and the removed item's cache reference and buffer handles
are released once. This holds for ordinary forwards only. A change that left the call of
its plugin ([below](#a-live-change-outlives-its-call)) replaces no older item, and no newer
item replaces it.
<!-- source: internal/component/bgp/reactor/forward_pool.go -- dispatchOverflow, fwdSupersedeKey -->
<!-- source: internal/component/bgp/reactor/relay_bound_handover.go -- takeItem -->
<!-- test: internal/component/bgp/reactor/forward_pool_supersede_test.go TestFwdPool_RouteSuperseding -->

The route-server fast path writes into the destination's `bufWriter` without
going through the pool, so it also refuses while that destination has items
pending in overflow. The pool's own `TryDispatch` refuses its channel for the
same reason.

The fast path does not flush what it writes. The source's read loop flushes
every destination it wrote to once its read buffer drains
(`Session.flushFwdDirty`), and takes each destination's `writeMu` with
`TryLock`, so the flush never waits behind another writer. A write the fast
path makes can still reach the socket, when the batch overflows the
destination's `bufWriter`, and it does so on the source's read goroutine. That
write carries the session's write budget, armed once per destination per batch
and cleared by this flush, so a destination that reads nothing holds the
source for no longer than the budget before it is retired
(`docs/architecture/core-design.md`, "Write Deadline"). A destination whose
`writeMu` is held at that moment is handed to its forward worker as an item
that carries no bytes (`Peer.handOffForwardFlush`). The worker's batch takes
`writeMu` with a blocking `Lock`, then flushes. Waiting for the source's next
read instead would leave the UPDATE in the buffer for as long as the source
stays quiet, because a writer that holds `writeMu` does not always flush when
it releases it: one whose own UPDATE is refused returns before its flush.
<!-- source: internal/component/bgp/reactor/session_write.go -- flushFwdDirty -->
<!-- source: internal/component/bgp/reactor/peer.go -- handOffForwardFlush -->
<!-- source: internal/component/bgp/reactor/forward_rs_direct.go -- tryDirectWriteNoFlush -->
<!-- source: internal/component/bgp/reactor/session_write_mutex.go -- armFastPathBudget, releaseFastPathWrites -->

"Pending in overflow" counts the bytes the worker still OWES that destination,
not the items still sitting in `w.overflow`. An item the worker has moved onto
its channel, and the batch it is writing right now, are both pending: the fast
path takes the same `writeMu` the worker has not taken yet, so a count that
stopped at the buffer would let a later UPDATE reach the wire first. The count
falls back to the queue depth when a batch completes with an empty channel,
which is the first moment every released item is provably written.

The fast path reads that count through the destination peer, which it already
holds: two atomic loads, with no pool lock and no key lookup. The worker keeps
the count, and the peer keeps a handle to it, published when the first item is
parked for that peer.

The overflow count does not see an item that `TryDispatch` put straight on the
channel. The fast path falls back to `TryDispatch` when its `TryLock` on
`writeMu` fails, so the item waits on the channel with the overflow count at
zero. Without a second count, the next UPDATE for that destination takes
`writeMu` before the worker does and reaches the wire first. So the peer also
counts its channel items (`fwdChannelPending`). `TryDispatch` adds one before
the send, and `safeBatchHandle` takes it back after the batch handler returns,
when the bytes are in the write buffer. While that count is nonzero, the fast
path skips its direct write and goes through `TryDispatch`, behind the items on
the channel. `TryDispatch` itself does not read this count: a send behind
channel items keeps FIFO on its own.

The hold reads the initial-sync gate of the destination's established
session (`Session.sendingInitialRoutes`), through the peer's lock-free copy of
that session (`Peer.establishedSession`), because the worker evaluates it under
its overflow lock and takes no peer lock there. The hold ends when
`sendInitialRoutes` opens that session's gate, or when the session ends and its
defer clears the copy. Both wake the destination's worker, because a worker
whose channel is empty re-reads the hold only when something arrives on that
channel.

One consequence is visible to operators: `request peer <sel> flush` blocks until
every targeted peer has finished its initial sync, because the barrier sentinel
queues behind the held items.

<!-- source: internal/component/bgp/reactor/forward_pool.go -- takeOverflowReleased, wakeOverflow, safeBatchHandle, dispatchOverflow -->
<!-- source: internal/component/bgp/reactor/peer.go -- forwardOrderHold, forwardOverflowPending, forwardChannelPending, wakeForwardOverflow -->

### The replay fence

The ordering hold has a second cause. A process that reports a peer's initial
routing update ("plugin session ready") can still be sending it after the
reactor's own sync has ended. A route server's peer-up replay is the case that
matters: it reaches the peer on the relay rail, while the same server's live
forwards reach it on the forwarding rails, and nothing orders the two. A live
withdraw that overtakes the replayed announce of the same prefix leaves the peer
holding a withdrawn route.

So the peer carries a fence, `initialUpdateOwed`. It goes up at `resetAPISync`,
when the session establishes and before the initial sync can end, if any
process is named to report. It comes down in `SignalAPIReady`, when the last of
them reports, and that call wakes the worker. `forwardOrderHold` takes one
argument for it: an item that is part of the initial update
(`rpc.StoredRoute.InitialUpdate`, set by every peer-up replay) passes the fence,
and every live item waits behind it. The route-server fast path carries live
UPDATEs only, so it always asks as live.

The hold is therefore per item, not per queue. `takeOverflowReleased` takes the
items the hold does not cover out of the worker's overflow and leaves the held
ones in their order. A released item overtakes a held one on purpose: the
initial update goes out first, and the live changes follow in the order they
arrived. The hold can end while the worker is taking items out. An item that can
wait then still stays behind a held one that must be written before it, and the wake
that follows the end of the hold releases both in order. A sentinel queued behind a held item stays behind it, so `request peer
<sel> flush` still answers only once everything before it is written.

A withdrawal on the announce rail joins the same queue. A route server's
peer-down withdrawal leaves by selector on that rail, and a direct write would
reach the peer before a replayed or held announce of the same prefix. So while
the fence is up, or while the peer is owed forwarded items through overflow or
through the worker's channel, `withdrawBatchFromPeers` queues the withdrawal as a live overflow item
(`queueBehindForwards`) instead of writing it. The worker writes it through the
export chain, as the direct write would have. The "previously advertised" check
treats such a peer as armed, because the items queued ahead of the withdrawal
can advertise the route before it is written. A withdrawal of an accepted
redistribution original is the exception: its original is never forwarded, so
the withdrawal takes the original's rail. While the peer's queueing gate is
closed it joins the peer's own operation queue behind the original
(`destinationBatchQueues`); while the gate is open it is written directly, even
with the fence up (`withdrawBatchFromPeers`). See
`docs/architecture/api/process-protocol.md`, "Accepted redistribution at BGP
input". A request that names its destination session and the sent receipt, as `bgp-rib`
makes for a copy that it recorded as sent, does not join the queue either
([what a bound write waits for](../architecture/api/process-protocol.md#what-a-bound-write-waits-for)).
<!-- source: internal/component/bgp/reactor/peer.go -- withdrawBehindForwards -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- queueBehindForwards, splitOnAdvertised -->

The End-of-RIB marker a process sends when its replay ends joins the same
queue. RFC 4724 Section 2 makes the marker signal "the completion of the
initial routing update", and a receiver acts on it: a graceful-restart helper
purges the stale routes it still holds. A direct write could reach the peer
before replay items still in the worker's overflow or channel. So a marker
that is written joins the tail of the peer's forward queue (`queueEndOfRIB`),
so it follows every item the worker holds without a read of either count.

Two forms reach that queue. A marker a process or the operator asks for
(`AnnounceEOR`) is always queued, and it claims the family when the family is
unclaimed. While the session's queueing gate is closed the worker holds it in
overflow like every other item (`Peer.forwardOrderHold`), so a marker asked for
during the initial sync is written after the operations that sync drains. The
marker that closes a replay (`AnnounceReplayEOR`) is automatic, and it stands
down, answered as handled with nothing queued, on a peer with `behavior {
manual-eor true }`, while the session's initial sync still owes its own marker,
and once the family is claimed. A bound replay also stands down when its
captured session's negotiation is known and excludes the family. Otherwise
it claims the family and queues the marker.

Replay markers (`AnnounceReplayEOR`) and requested markers whose issuer holds
no active origin contribution for that peer and family are marked as part of
the initial update (`initialUpdate: true`): they pass the fence behind the
replay, and the live changes the fence holds follow them. A requested marker
(`AnnounceEOR`) whose issuer holds an active origin contribution for that peer
and family (`originReceiptStore.hasCurrentForProducerPeerFamily`) is queued
with `initialUpdate: false`, so it waits behind the peer's replay fence until
the selected-output owner flushes its initial retained origins and lowers the
fence (`SignalAPIReady`). The worker counts the marker as sent after the flush
that writes it. The item records whether it took the family's claim
(`fwdEndOfRIB.ownsClaim`). When the write fails, the worker hands back a claim
the item owns, and only that one (`settleEndOfRIB`): a requested marker queued
while the sync or a replay holds the claim must not release it, or a second
automatic marker would go out for the family.
<!-- source: internal/component/bgp/reactor/forward_eor.go -- fwdEndOfRIB, queueEndOfRIB, settleEndOfRIB -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- AnnounceEOR, AnnounceReplayEOR, announceEOR -->
<!-- source: internal/component/bgp/reactor/origin_receipt.go -- originReceiptStore.hasCurrentForProducerPeerFamily -->

The fence belongs to one peer. Other destinations read their own fence, so a
replay on one peer never delays forwarding to another. Held overflow buffers
still count toward pool denial at 80% and worst-destination teardown at 95%
after the grace period. A process that never reports readiness keeps its peer's fence up until 150 seconds have
passed without progress of the first routes
([the limit of the fence](bgp/structural-forwarding.md#receive-validation-and-cache-changes)).
<!-- source: internal/component/bgp/reactor/peer.go -- initialUpdateOwed, forwardOrderHold, SignalAPIReady, resetAPISync -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- takeOverflowReleased -->
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- RelayStoredRoute -->

### A live change outlives its call

`bgp-rs` and `bgp-rr` name the session of each client that they forward to, and
their call waits for the writes. It has a deadline, 30 seconds at most, and neither
plugin sends a live change again: the change is above the cut of the client's replay.
A carrier stands for the call in the client's queue. The worker's overflow takes a
channel's worth of live carriers and one initial replay carrier at most.

A live change that cannot be written now leaves the call for the client's ordinary
overflow. It keeps its place, copies its bodies, and holds the cached UPDATE and its
buffers itself. The call then answers without an error for that client. Success thus
means written, or queued in order. It happens at three moments:

| When | Condition |
|------|-----------|
| The call queues the change (`handOver`) | The client is behind its ordering hold, or its bounded queue has no room |
| The change waits in overflow (`handOverKept`) | A hold rose after it was queued |
| The worker reaches it (`handOverCarrier`) | A hold is up, or the deadline of the call has passed, and its write has not begun |

A call whose deadline ends is answered when the worker reaches its carrier, so a write
to that client that is already running can delay the answer by its own budget.

These stay with the call, and end with an error at its deadline:

- An item of the initial update. Its owner sends it again.
- A write that has begun, because a part of it can be on the stream.
- An announcement of a source whose session had ended before the call. Only the source
  lease of the calling process allows it, and the purge of that source joins the call.
  A withdrawal of such a source does leave the call.
- A change whose process ended, whose client has a new session, or whose source the
  process may no longer receive.

The ordinary worker asks again for the client's session, the source's session and the
import policy when it writes. A source that ended while its change waited has its
announcements refused and its withdrawals written. Where no election answers for the
client, the client keeps the version it had, or none, until the source announces the
route again or the client gets a new session. The worker does not ask for the process
or for its grant: both were settled when the change left the call.

With no caller that waits, nothing slows a source down for a client that stays behind.
Its overflow grows, and the congestion thresholds below decide.

The cost of one more change does not grow with that queue. The change is added without a
search for an older one with the same body, so a repeated UPDATE waits twice. Each change
wakes the worker. While the hold is up, the worker passes over the live changes at the
front that it kept before, and looks only at what came after them (`livePrefix`).
<!-- source: internal/component/bgp/reactor/forward_pool.go -- livePrefix, heldPrefix, takeOverflowReleased -->
<!-- test: internal/component/bgp/reactor/relay_bound_parked_test.go TestParkedChangeReadsNoQueue, TestDrainPassesOverWhatTheFenceKeeps -->
<!-- source: internal/component/bgp/reactor/relay_bound_handover.go -- mayHandOver, workerSettles, handOver, handOverKept, handOverCarrier -->
<!-- source: internal/component/bgp/reactor/relay_bound.go -- boundForwardStage.admit, boundForwardStage.join, boundForwardTargetWrite.run -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- tryDispatchBound, reserveBoundOverflow -->
<!-- test: internal/component/bgp/reactor/relay_bound_handover_test.go TestLiveChangesOutliveTheirCallersBehindTheFence, TestFencedClientHoldsNoOtherClient, TestParkedChangesOfAnEndedSource, TestRetainedSourceBehindTheFence, TestAdmittedChangeOutlivesItsCaller, TestFullChannelLosesNoLiveChange -->

### A change of the import policy and what waits

A commit that takes the accepting import policy away from an Established source joins
the writer of each client before it asks the owners to withdraw
([in-place import invalidation](behavior/peer-lifecycle.md#in-place-import-invalidation-rfc-8212-d-2)).
The join waits for the write in hand and for what the worker can write now
(`settlePeerForKey`). It does not wait for what a hold keeps in overflow: a client that
comes up can be behind its fence for minutes, and the commit has 30 seconds. `Barrier`,
which `request peer <sel> flush` uses, still waits for all of it.

The worker judges what waited when it writes it (`judgeWaited`):

| The announcement was admitted under | The worker |
|-------------------------------------|------------|
| The policy in force | Writes it |
| The policy before a change that is still open | Keeps it in overflow, in its place, with the live changes behind it, until the change is accepted, or until each owner answered its abort. The coordinator then wakes the worker of each client |
| The policy before a change that was aborted | Writes it under the live epoch, because that policy is in force again |
| A policy that an accepted change replaced | Drops it |

The change holds back no withdrawal by itself, but a withdrawal keeps its place behind an
announcement that waits. An announcement that the worker judged just before
the change opened is still written: the join waits for that write, and the owners
withdraw it afterwards. Once the owners are asked, no such write is admitted
(`settleSourcePolicyWindow`), also when the join gave up on a client.

The clients of a source are the other peers of its network instance (`destinationsOf`).
The join, the wake and the end of the kept receipts reach those peers and no others.

The owner's withdrawal of a copy that the client was sent, and its restore after an
abort, do not join the queue while the change is open (`decidesReceipt`). They name one
exact receipt, which Ze forgets when the change closes. A restore that waited longer
would find nothing to restore.

An abort ends a hold of this kind once each owner answered it (`answerSourcePolicyWindow`),
while the input of the source still waits for the receipt of the transaction. It does not
end the hold earlier. A client without ADD-PATH that lost a route at apply, or was given
the route of another source, leaves the next announcement to an election, and `bgp-rib`
denies the source until it answered. The election would then pass over the route that
waited, and nobody would send it again. An owner that fails has answered too. An accepted change ends it after its receipt, once the
owners were asked to make the change final. No timer ends it for a change that was
applied and gets no receipt. There is one such timer: when a commit that relaxed the
policy is undone, and an owner fails while the rejecting policy comes back, the hold ends
at the completion deadline at the latest.
<!-- source: internal/component/bgp/reactor/source_policy_window.go -- judgeSourcePolicy, awaitsSourcePolicy, judgeWaited, judgedEpoch, decidesReceipt, answerSourcePolicyWindow, wakeSourceDestinations -->
<!-- source: internal/component/bgp/reactor/forward_pool_barrier.go -- settlePeerForKey, barrier -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- destinationsOf, joinSourceWriters, abort, fail, holdUntilCompletion, expire, releaseWith -->
<!-- test: internal/component/bgp/reactor/source_policy_window_test.go TestImportPolicyJoinPassesParkedChanges, TestImportPolicyJoinWaitsForRunningWrite, TestParkedAnnouncementFollowsTheOutcome, TestAnnouncementJudgedBeforeTheChange, TestWriteInHandOutlivesAFailedJoin, TestParkedAnnouncementWaitsForTheOwnersOfAnAbort, TestImportPolicyChangeReachesTheClientsOfItsInstance, TestHeldClientKeepsItsRouteAcrossAnAbort -->

### A change of the export policy and what waits

A commit that makes the export policy of an Established client reject every route takes
the routes back at once. It joins the client's writer as a change of the import policy
does: it waits for the write in hand and for what the worker can write now
(`settlePeerForKey`), not for what a hold keeps in overflow. Then it withdraws what the
client was sent. These withdrawals do not join the queue (`withPolicyWithdrawal`). Behind
the changes that wait, they would also follow the routes of a policy that accepts again,
and take them back.

What waited stays in the queue. What becomes of it depends on the policy in force when the
worker reaches it:

| The export policy then | A forwarded change that waited |
|------------------------|--------------------------------|
| Still rejects | The final writer strips the announcements (`policyWithdrawals`). The withdrawals are written |
| Accepts again | When a policy from before the reject judged the change, the final writer drops its announcements (`exportOvertaken`): the client lost every route at the reject, and the commit that accepts sends it the current routes. It drops a withdrawal too when the client was sent the route again since, from the UPDATE of that withdrawal or a later one (`exportOvertakes`). Every other withdrawal is written |

An End-of-RIB that waited is written in both cases.

A commit can also replace one policy that accepts by another, or change the definition of a
filter that the policy names and leave the policy as it is. No reject lies between the two
then. After the commit, Ze offers the client the stored routes again under what is now in
force. This pass goes through the fence, and it first waits until each UPDATE that Ze has
accepted is in the store. When it is complete, it has answered for every received route,
and what an earlier policy or definition judged and still waits follows the second row of
the table. When the pass fails, or `bgp-adj-rib-in` is not loaded, the queue is written as
the earlier policy judged it.

Ze knows an earlier judgment by its number: each forward carries the generation of the
forwarding facts that it read. A changed definition raises the generation of the peer at
apply and does not rebuild the facts, so the pass rebuilds them before it does anything
else, and settles the generation of those facts (`forwardedExportGeneration`). A
settlement above the facts would drop every later route to the client.

A source whose UPDATEs do not reach the store has nothing there to offer. What waits from
it is dropped, because the new policy can deny it, and the client keeps what it has until
the source sends the route again. Ze logs a warning that names the source and the setting
that sends its UPDATEs to the store (`warnSourcesOutsideStore`).

The commit that accepts again reads the store inside its transaction. The same transaction
can take the import policy away from a source, and the store leaves that source out until
the transaction ends. The commit does not wait for it. It sends the routes of the other
sources, and the client gets one more pass when the transaction ends, accepted or not
(`oweExportReconcile`): after an abort that pass sends the routes that were left out.
<!-- source: internal/component/bgp/reactor/policy_reload.go -- forwardedExportGeneration, warnSourcesOutsideStore, awaitReceivedPublished -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- oweExportReconcile, CompleteExportReconcileTx -->
<!-- source: internal/core/bgp/ribevents/replay.go -- RelayReplay, RelayReplayInTransaction -->
<!-- test: internal/component/bgp/reactor/export_policy_fence_test.go TestExportRejectBehindTheFence, TestParkedForwardsFollowADirectPolicyChange, TestForwardsFollowADefinitionChange, TestRestoredExportDoesNotWaitForItsTransaction, TestPolicyPassNamesASourceOutsideTheStore, TestPolicyPassWaitsForAcceptedUpdates -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds, replayNonSelectedRoutes -->
<!-- source: internal/component/bgp/reactor/origin_behind.go -- withPolicyWithdrawal -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- withdrawBatchFromPeers, queueExpectedWrite -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBodyWithOptions -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- policyWithdrawals -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- exportOvertaken, exportOvertakes, settleExportFrom -->

## Buffer Ownership: Zero-Copy with Copy-on-Modify

The forwarding path is zero-copy by default. When a source peer's UPDATE
is forwarded to N destination peers, all destinations share the same
source read buffer. The source buffer is released via `done()` when the last
destination has written to TCP.

Ordinary asynchronous forwarding copies UPDATE bodies that move into overflow,
including unmodified bodies. A channel item drains in microseconds and can
alias the source entry safely. An overflow item sits in `w.overflow` for as long as
the destination stays behind, and the recent-update cache's safety valve
force-evicts a passed-over entry after 5 minutes, or 30 seconds while the read
pool is under pressure. Eviction returns exactly the memory those bodies point
into. So `dispatchOverflow` copies the item's bodies into the overflow
`MixedBufMux` handle it already holds, and re-points the item at the copy. When
there is no handle, or the bodies do not fit one, the copy goes on the heap.
The item's export input, the received attribute section its export chain
judged, borrows the same buffer, so the same step detaches it. That copy goes
on the heap once per update, and every overflow item of that update shares it;
an input already owned is not copied again. A policy-replay hold that moves
channel items into overflow (`requeueForwardHold`) takes the same step.
Captured forwarding carriers borrow a stage whose source remains owned until
the request joins its destination workers. The carrier owns no route buffer. A
change that leaves its call ([above](#a-live-change-outlives-its-call)) takes its
buffers, a hold on the cached UPDATE and a copy of its bodies along.

<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdItem.rawBodies, dispatchOverflow -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- ownOverflowBodies -->
<!-- source: internal/component/bgp/reactor/forward_prepolicy.go -- forwardPrePolicy.own -->

When a destination peer requires modification (AS-PATH prepend, attribute
rewrite), the egress filter path copies the payload into a buffer from
the destination peer's Outgoing Peer Pool and modifies it in place. This is
copy-on-modify: only peers that need changes pay for a copy; unmodified
peers use the shared source buffer.

<!-- source: internal/component/bgp/reactor/forward_build.go -- buildModifiedPayload -->
<!-- source: internal/component/bgp/reactor/loopdetect/loop.go -- LoopIngress -->

| Path | Buffer source | Copy? | When |
|------|--------------|-------|------|
| No modification, channel | Source read buffer | No | Most forwards |
| Egress filter modifies | Destination peer's Outgoing Peer Pool | Yes | AS-PATH prepend, attribute rewrite |
| Outgoing Peer Pool exhausted | `modBufPool` or fresh allocation | Yes | Modified output buffer fallback |
| Asynchronous overflow | The item's forward overflow `MixedBufMux` handle | Yes | Channel full, or the destination is held for its initial sync |
| Asynchronous overflow, no handle or too large | Fresh allocation | Yes | Mux absent, congestion denial, pool exhausted |
| Captured forwarding carrier | Stage held by the original request through completion | No additional copy | A replay hold or existing ordered overflow keeps the carrier pending |

Each Outgoing Peer Pool pre-allocates 64 buffers at the peer's negotiated
message size (4K or 64K) in one contiguous allocation. The buffer is returned
to the pool after the modified payload is written to TCP.

<!-- source: internal/component/bgp/reactor/forward_build.go -- acquireModBuf fallback order -->

## Four-Layer Congestion Response

| Layer | Mechanism | Trigger |
|-------|-----------|---------|
| 1 | Per-destination worker channel | Absorbs steady-state traffic |
| 2 | Forward overflow MixedBufMux (auto-sized byte budget) | Destination channel full |
| 3 | Overflow pool denial for the worst destination peer | Forward overflow pool usage above 80% |
| 4 | Session teardown (GR-aware, last resort) | Forward overflow pool above 95%, worst peer over 2x weight share for grace period |

<!-- source: internal/component/bgp/reactor/forward_pool_congestion.go -- shouldDeny and CheckTeardown -->

## Overflow Sizing Formula

The forward overflow pool byte budget is auto-sized from peer prefix maximums
using a restart-burst formula (`overflowPoolBudget()` in `forward_pool_weight.go`):

1. `largest` = max peer's `peerBufferDemand(prefixMax, preEOR=true)`
2. `fanOut` = min(N-1, 2*sqrt(N)), floor 1
3. `restartBurst` = largest * fanOut
4. `steadyContrib` = sum of other peers' `peerBufferDemand(prefixMax, false)` * 0.1
5. `totalSlots` = restartBurst + steadyContrib, floor 64
6. Convert to bytes using per-peer negotiated sizes (4K or 64K per slot)

The formula is recalculated when peers are added, removed, or complete EOR.
`ze.fwd.pool.size` overrides auto-sizing when set (operator escape hatch).

## Pool Capacity Tracks Peer Set

Each configured peer contributes a weight to the pool's maximum capacity.
The weight is derived from expected prefix count (in priority order):

1. Configured `prefix maximum` per peer
2. Previous run observation (zefs)
3. Local RIB count (after session established)
4. Compiled-in PeeringDB/routing table data
5. PeeringDB API refresh (on-demand, for unknown ASNs)

<!-- source: internal/component/bgp/reactor/forward_pool.go -- peerPool and overflowMux -->

Adding a peer increases the pool's maximum potential size. Removing a peer
decreases it. The pool's maximum is the sum of all peer weights scaled by
a burst fraction that varies with peer size.

## Burst Fraction: Inverse to Peer Size

Operators over-provision `prefix maximum` by a factor that depends on
peer size. Small peers over-state by 4x or more (changing the value
requires coordination). Large peers set it close to actual because the
DFZ grows predictably.

The burst fraction accounts for this asymmetry. It estimates the
realistic burst (convergence event) as a percentage of `prefix maximum`,
not a uniform fraction.

### DFZ Reference (March 2026)

| Table | Prefixes | Growth |
|-------|----------|--------|
| IPv4 full | ~1,100,000 | ~5-10% per year |
| IPv6 full | ~260,000 | ~5-10% per year |
| Combined dual-stack | ~1,360,000 | |

Sources: CIDR Report (cidr-report.org), Geoff Huston (bgp.potaroo.net),
RIPE RIS (stat.ripe.net), RouteViews (routeviews.org).

### Scaling Curve

| Prefix maximum | Typical real/max ratio | Burst fraction | Reasoning |
|---------------|----------------------|---------------|-----------|
| 1 - 499 | ~25% (4x overstatement) | 100% of max | Peer could genuinely double overnight (new customer). Small absolute numbers. |
| 500 - 9,999 | ~40% | 50% | Medium operators, moderate growth room |
| 10,000 - 99,999 | ~60-70% | 30% | Transit/content, more predictable |
| 100,000 - 499,999 | ~80% | 15% | Large transit, table is mostly stable |
| 500,000+ (full table) | ~90% | 10% | DFZ grows slowly, convergence events are the main burst source |

**Example:** A peer with `prefix maximum 200` has weight 200 (100%
burst fraction). A peer with `prefix maximum 1,000,000` has weight
100,000 (10% burst fraction). Weight reflects the realistic burst, not
the raw limit. Weight is used for both pool share fairness and
usage-to-weight ratio tracking.

<!-- source: internal/component/bgp/reactor/forward_pool_weight.go -- burstFraction, burstWeight -->

### Channel Size (Layer 1)

The per-peer channel absorbs micro-bursts (milliseconds of updates).
Fixed at 64 items for all peers, based on RIPE RIS analysis of burst
patterns across the DFZ. The channel is the fast path (no weighted
access check, no fairness tracking). Configurable via `ze.fwd.chan.size`.

## Two-Tier Pool Sizing

The buffer pool has two tiers: a guaranteed tier that is pre-allocated
and always available, and an overflow tier that grows dynamically during
congestion. When both are exhausted, backpressure engages automatically.

<!-- source: internal/component/bgp/reactor/bufmux.go -- BufMux, combinedBudget -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- peerPool -->

### From NLRIs to Buffers

Each BGP UPDATE message read from TCP consumes one bufmux handle
(one 4K or 64K buffer). A single UPDATE carries multiple NLRIs.
The packing ratio determines how many buffers are needed for a
given number of NLRIs.

| Constant | Value | Purpose |
|----------|-------|---------|
| `nlriPerMessage` | 20 | Conservative NLRIs per UPDATE (actual: 50-200 for shared-attribute batches) |
| `bufSize` | 4096 | Standard BGP message buffer |

Buffers needed for a peer = `ceil(expected_nlris / nlriPerMessage)`.

These constants are intentionally conservative. Real packing is 3-10x
denser, so actual memory usage is well below the calculated maximums.
The values are designed to be easy to change for future configuration.

<!-- source: internal/component/bgp/reactor/forward_pool_weight.go -- nlriPerMessage, buffersNeeded, peerBufferDemand -->

### Pre-EOR vs Post-EOR Demand

A peer's buffer demand depends on its session phase. During initial
table dump (pre-EOR), the peer sends its entire routing table. During
steady state (post-EOR), only incremental updates flow.

| Phase | NLRIs expected | Buffers needed | When |
|-------|---------------|----------------|------|
| Pre-EOR | `prefixMax` (full table) | `prefixMax / 20` | Session start until End-of-RIB |
| Post-EOR | `burstWeight(prefixMax)` | `burstWeight(prefixMax) / 20` | After all family EORs received |

Pre-EOR peers get full-table allocation so initial convergence is never
throttled. When the last EOR arrives (all families done), the peer's
demand drops to burst-only, freeing capacity for other peers.

**Peer Pool demand examples (4K buffers):**

| Prefix Max | Pre-EOR buffers | Pre-EOR memory | Burst % | Post-EOR buffers | Post-EOR memory |
|-----------|----------------|----------------|---------|-----------------|-----------------|
| 200 | 10 | 40 KB | 100% | 10 | 40 KB |
| 1,000 | 50 | 200 KB | 50% | 25 | 100 KB |
| 10,000 | 500 | 2 MB | 30% | 150 | 600 KB |
| 50,000 | 2,500 | 10 MB | 30% | 750 | 3 MB |
| 100,000 | 5,000 | 20 MB | 15% | 750 | 3 MB |
| 300,000 | 15,000 | 60 MB | 15% | 2,250 | 9 MB |
| 500,000 | 25,000 | 100 MB | 10% | 2,500 | 10 MB |
| 1,000,000 | 50,000 | 200 MB | 10% | 5,000 | 20 MB |

### Guaranteed Tier (Pre-Allocated)

The guaranteed tier is the sum of all peers' buffer demands. These
bufmux blocks are pre-allocated at startup (or when peers are added)
so the buffers are always available without runtime allocation.

```
guaranteed = sum(buffers_needed) across all peers
```

Each peer contributes its current-phase demand (pre-EOR or post-EOR).

### Overflow Tier (Dynamic)

The overflow tier absorbs the case where destination peers are slow and
source read buffers stay pinned longer than expected. It grows
dynamically on demand and collapses when traffic subsides.

The overflow size is the sum of the K largest peers' buffer demands,
where K scales with the square root of the total peer count:

```
K = max(1, sqrt(total_peers))
overflow = sum of K largest peer buffer demands
```

This says: "the forward overflow pool can handle sqrt(N) of the largest peers
being stuck simultaneously." The scaling adapts without configuration:

| Total peers | K (simultaneous slow) | Reasoning |
|------------|----------------------|-----------|
| 4 | 2 | Small deployment, 2 slow peers is realistic |
| 25 | 5 | Medium, multiple slow peers possible |
| 100 | 10 | Large, but unlikely more than 10 stuck at once |
| 500 | 22 | IXP scale |
| 1,000 | 31 | Large IXP |

### Total Pool Budget

```
total_buffers = guaranteed + overflow
maxBlocks = ceil(total_buffers / blockSize)
```

The combined byte budget (`ze.fwd.pool.maxbytes`) is set to
`total_buffers * bufSize`. When explicitly configured, the operator's
value overrides auto-sizing.

For the shared read/build pools, auto-sizing has a floor that covers one
128-slot block of each size: `128 * (4096 + 65535) = 8912768` bytes. Each
standard or extended multiplexer keeps its final block even when all its slots
are free. Those idle allocated bytes remain charged to the combined budget;
returning the last extended slot does not make that entire block available
for standard-pool growth. In-use bytes, rather than allocated bytes alone,
show whether receipts or forwards still own slots. The pools are process-wide,
so reactor shutdown does not reset their allocation or borrowed ownership.
<!-- source: internal/component/bgp/reactor/reactor.go -- minPoolBudget -->
<!-- source: internal/component/bgp/reactor/bufmux.go -- collapseLocked -->

### Dynamic Recalculation

<!-- source: internal/component/bgp/reactor/forward_pool_weight_tracker.go -- weightTracker, AddPeer, PeerEORReceived, RemovePeer -->

The pool budget recalculates on three events:

| Event | Action |
|-------|--------|
| AddPeer | Add peer's pre-EOR demand, recalculate guaranteed + overflow, grow budget |
| EOR received (all families) | Switch peer to post-EOR demand, recalculate, collapse excess blocks |
| RemovePeer | Remove peer demand, recalculate, collapse excess blocks |

On a route server restart, all peers connect simultaneously. The pool
starts at peak (all pre-EOR). As EORs arrive over the next minutes,
each peer's allocation shrinks and the pool collapses to steady state.

### IXP Memory Profiles

Real-world memory consumption for route server deployments. All
calculations use 4K buffers and 20 NLRIs per message (conservative).

**Small IXP (50 peers)**
Peer distribution: 30 @ 500, 15 @ 10K, 4 @ 100K, 1 @ 500K prefixes.

| Phase | Guaranteed | Overflow (K=7) | Total |
|-------|-----------|----------------|-------|
| Pre-EOR (all starting) | 213 MB | 180 MB | **393 MB** |
| Post-EOR (steady state) | 34 MB | 23 MB | **57 MB** |

**Medium IXP (200 peers)**
Peer distribution: 100 @ 1K, 60 @ 20K, 30 @ 100K, 8 @ 300K, 2 @ 1M prefixes.

| Phase | Guaranteed | Overflow (K=14) | Total |
|-------|-----------|-----------------|-------|
| Pre-EOR (all starting) | 1.74 GB | 1.07 GB | **2.81 GB** |
| Post-EOR (steady state) | 284 MB | 124 MB | **408 MB** |

**Large IXP (1000 peers)**
Peer distribution: 500 @ 500, 300 @ 20K, 150 @ 100K, 40 @ 500K, 10 @ 1M prefixes.

| Phase | Guaranteed | Overflow (K=31) | Total |
|-------|-----------|-----------------|-------|
| Pre-EOR (all starting) | 10.3 GB | 6.4 GB | **16.7 GB** |
| Post-EOR (steady state) | 1.46 GB | 410 MB | **1.87 GB** |

**Key observations:**

- Steady state is modest: under 2 GB even for a 1000-peer IXP
- Pre-EOR peaks at 8-9x the steady-state allocation but is transient
- Route server machines typically have 128+ GB RAM; even peak fits easily
- The 20 NLRIs/message ratio is 3-10x more conservative than real packing,
  so actual memory usage is well below these calculated maximums
- As each peer completes initial sync (sends EOR), its allocation drops
  and pool blocks are collapsed via the lazy probe mechanism

## Block-Backed Allocation

Each block is a single contiguous `make([]byte, N*bufSize)`. Individual
buffers are slices into this backing array -- no per-buffer allocation.

| Property | Value |
|----------|-------|
| Block backing | One `[]byte` allocation per block |
| Buffer | Slice into backing array: `block[i*bufSize : (i+1)*bufSize]` |
| Slice header cost | 24 bytes (pointer + length + capacity) |
| GC objects | One per block, not millions of individual buffers |

### GC-Based Release: All-or-Nothing Per Block

The Go GC treats each backing array as one object. It is freed only when
every slice pointing into it becomes unreachable.

| Scenario | Block freed by GC? |
|----------|--------------------|
| All buffers from block returned, references nil'd | Yes |
| 99/100 returned, 1 still in overflow | No -- entire block retained |

This is the accepted tradeoff for the performance gain. In practice,
congestion bursts arrive and drain together -- buffers from the same
block tend to be freed in a similar time window. The "one straggler pins
the whole block" scenario requires one buffer from an old block stuck at
a still-slow destination while all siblings have drained, which is
uncommon because a destination draining 99/100 items will drain the last
one too.

### Allocation: Lowest Block First

`Get()` allocates from the lowest-numbered block with free buffers.
This keeps steady-state traffic consolidated in low blocks, letting
higher blocks drain and become candidates for collapse.

During a burst, blocks are grown sequentially (0, 1, 2, ...). After
the burst subsides, FIFO returns arrive for all blocks. The lowest
block (0) receives returns first (its buffers were allocated earliest,
sit at the front of overflow queues) and also receives new steady-state
allocations. Higher blocks only receive returns and never get refilled
-- they converge to fully-free in natural top-down order and are
collapsed by the periodic check.

### Growth: On Exhaustion

The pool starts with zero blocks. A block is allocated when `Get()`
finds no free buffer in any existing block.

| Pool state | Action |
|-----------|--------|
| No blocks exist | Allocate block 0 |
| All blocks full, below maximum | Allocate next sequential block |
| All blocks full, at maximum | Return zero handle (pool exhausted -- backpressure) |

No speculative growth. No 90% threshold. A block is allocated exactly
when needed.

### Shrink: Lazy Collapse via Traffic-Driven Probe

Blocks are not freed on Return(). Instead, the `probedPool` wrapper
fires a probe on every `Get()`. The probe target owns the counter and
triggers a collapse check every N calls (default 100):

| Condition | Action |
|-----------|--------|
| Highest block fully returned AND block below has >=50% free | Delete highest block, repeat check on new highest |
| Highest block has outstanding buffers | No collapse |
| Highest block fully returned but block below <50% free | No collapse (would need to regrow immediately) |
| Only one block exists | No collapse (nothing to collapse into) |

The collapse cascades: if blocks 2, 1, 0 are all fully returned, one
check pass deletes blocks 2 and 1. The final block remains allocated even
with no active slots.

**Why traffic-driven, not Return()-driven or timer-driven:** After a
burst subsides, the overflow path stops receiving `Get()` calls --
traffic is normal. But the normal read path calls `Get()` on the same
multiplexer for every BGP message received from the network. The
`probedPool` wrapper fires a probe callback on every `Get()`. The probe
target pool owns the counter and decides when to act --
currently every 100th tick triggers a collapse check. No timer needed
-- network traffic is the heartbeat. The wrapper is a pure trigger; the
counter and interval belong to the target, not the wrapper.

**The final block remains allocated.** Collapse removes only higher blocks;
each multiplexer keeps one block even when every slot has returned. The next
`Get()` reuses that block, and its allocated bytes remain charged to the shared
budget. Returning all borrowed slots therefore restores in-use bytes to zero
without restoring allocated bytes to zero.

### Example

Pool block size is 100 buffers each.

| Event | Blocks | In use | Free | Action |
|-------|--------|--------|------|--------|
| First Get() | 0 | 1 | 99 | Block 0 allocated, buffer from 0 |
| Burst fills block 0 | 0 | 100 | 0 | -- |
| Next Get(), block 0 full | 0, 1 | 101 | 99 | Block 1 allocated, buffer from 1 |
| Block 1 fills | 0, 1, 2 | 201 | 99 | Block 2 allocated on next Get() |
| Burst peaks at 250 | 0, 1, 2 | 250 | 50 | Within capacity |
| Burst subsides, returns arrive | 0, 1, 2 | 180 | 120 | FIFO: block 0 buffers return first |
| Steady state resumes | 0, 1, 2 | 80 | 220 | New allocations go to block 0 (lowest). Blocks 1, 2 only receive returns. |
| Block 2 fully returned | 0, 1, 2 | 60 | 240 | Block 2 has all buffers home |
| 100th Get() collapse check | 0, 1 | 60 | 40 | Block 2 (highest) fully returned, block 1 has >=50% free: delete block 2 |
| Block 1 fully returned | 0, 1 | 30 | 70 | Block 1 has all buffers home |
| 100th Get() collapse check | 0 | 30 | 70 | Block 1 (highest) fully returned, block 0 has >=50% free: delete block 1 |
| Settled | 0 | 30 | 70 | Only block 0 remains |

After the spike, only block 0 remains -- the one serving steady-state
traffic. Higher blocks drained because lowest-first allocation directed
all new gets to block 0, while higher blocks only received returns.

## Zero-Copy Buffer Ownership

The key design decision: the received UPDATE buffer is shared read-only on the
zero-copy path. During destination congestion, the forward overflow pool tracks
ownership for queued work; it does not copy the route payload.

### Normal Path (no congestion)

| Step | Buffer |
|------|--------|
| Read loop requests handle from multiplexer | `Get()` returns `{ID, Buf}` from preferred block |
| TCP read fills `handle.Buf` with UPDATE | Handle held by read loop |
| UPDATE processed, forwarded via channel | Handle passed through |
| Processing complete | `Return(handle)` routes to `blocks[ID]` free list |

<!-- source: internal/component/bgp/reactor/session.go -- getReadBuffer, returnReadBuffer -->

### Congestion Path (channel full)

| Step | Buffer |
|------|--------|
| Forward dispatch finds destination channel full | -- |
| Dispatch checks congestion controller | `shouldDeny()` denies overflow-pool handles to the worst destination peer above 80% pool usage |
| Dispatch requests an overflow handle when not denied | `MixedBufMux.get4K()` or `get64K()` returns `{ID, Buf}` if budget permits |
| Item queued in overflow backlog | Handle is stored on the `fwdItem` when one was acquired; routes still queue if no handle is available |
| Destination worker drains item, forwards to peer | Handle passed through |
| Processing complete | `Return(handle)` routes to `blocks[ID]` free list |

Overflow handles are accounting and ownership tokens for data held while a
destination peer is slow. The route is not dropped if the overflow pool denies
or cannot allocate a handle; the congestion controller then relies on threshold
events and teardown to recover capacity.

<!-- source: internal/component/bgp/reactor/forward_pool.go -- dispatchOverflow and releaseItem -->
<!-- source: internal/component/bgp/reactor/forward_pool_congestion.go -- shouldDeny -->

### Read Pool Exhaustion

Session reads use the shared 4K/64K `BufMux` pools. If `getReadBuffer()` cannot
obtain a buffer because the combined budget is exhausted, nothing is read from
the connection and the session stays up: `Session.Run` waits for a buffer
(`awaitReadBuffer`) and reads the same message once it has one. That is
backpressure. The peer's TCP window fills while the session waits, so the peer
slows down. The wait has no bound of its own and sends the peer nothing.

| Event | What ends the wait |
|-------|--------------------|
| A buffer is returned to the session's pool | `BufMux.Return` closes the pool's `bufWake` channel, and the read retries at once |
| Auto-sizing raises the budget, or the other pool collapses a block | No Return happens on this pool, so the wait retries `Get` every 100 ms (`readBufferRecheck`) |
| The hold timer expires | The `OnHoldTimerExpires` callback sends Hold Timer Expired (RFC 4271 Section 8.2.2, Event 10), the cancel goroutine closes `readStop`, and `Run` returns the close reason |
| The session closes (teardown, shutdown) | The cancel goroutine closes `readStop`, and `Run` returns the close reason |

With a hold time of zero no hold timer runs, so the session waits as long as it
stays open.

An independently admitted incoming connection uses the same buffer wait before
OPEN and during its private handshake. Exhaustion keeps that TCP connection
and its reader; returning a buffer resumes the unread frame without another
OPEN exchange. Its cancellation bridge ends the wait on peer or session
failure. Before the first OPEN, the original absolute `ReceiveHoldTime` read
deadline (90 seconds when configured as zero) also ends the wait, even though
no socket I/O is running. Acquiring a buffer never renews that deadline. Once
OPEN is admitted, its scoped deadline is cleared and the original protocol
timers continue to bound the handshake.
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision, readOpen, readFrame, watchFailure -->

The buffers come back as forward workers write what holds them (queued
forwards, the keys a route-server recovery round staged) and as plugins
release cached UPDATEs. The first wait of an episode logs a WARN that names
the pool's bytes, says the session waits while TCP holds the peer back and
that a hold timer running out first ends it with Hold Timer Expired, and gives
the fix; the next successful read logs the resume. The fix names the leaf that
sizes the pool: with `environment reactor forward-pool-max-bytes` set, that
leaf is the budget; without it the budget is auto-sized from the peers' prefix
maximums, and `environment reactor forward-pool-headroom` adds to it. The
leaves feed `ze.fwd.pool.maxbytes` and `ze.fwd.pool.headroom`, which the
reactor reads.

Neither FRR nor BIRD ends a session for its own full input queue. FRR's
`bgp_process_reads` (`bgpd/bgp_io.c`) logs "Peer Input-Queue is full" and
re-arms the read, and RFC 4486 Section 4 makes Cease / Out of Resources
something a speaker that decides to reset "MAY" send. Both also defer the hold
timer while input waits unprocessed: FRR's `bgp_holdtime_timer`
(`bgpd/bgp_fsm.c`) re-arms for a full hold time while the peer's input queue
is not empty, and BIRD's `bgp_hold_timeout` (`proto/bgp/bgp.c`) restarts the
timer for 10 seconds when `sk_rx_ready` finds the socket readable. Ze does not
defer: its hold timer expiry always stops the session, by the decision
recorded in [congestion-industry.md](congestion-industry.md). A ze whose pool
stays exhausted for a full hold time therefore sends Hold Timer Expired to a
peer whose messages wait unread.

The forward overflow pool is separate: denial there does not directly pause
source reads. Manual `PausePeer` / `ResumePeer` APIs exist for read-loop pause,
while automatic forward congestion currently emits congestion/resume events and
uses pool denial plus GR-aware teardown.

<!-- source: internal/component/bgp/reactor/session_read.go -- readAndProcessMessage getReadBuffer failure, awaitReadBuffer, readBufferRecheck, readBufferPoolFix -->
<!-- source: internal/component/bgp/reactor/reactor.go -- minPoolBudget, headroom, explicitMaxBytes -->
<!-- source: internal/component/bgp/reactor/session.go -- Run readStop and the errReadBufferExhaustedPoolAtMaximum wait, OnHoldTimerExpires callback -->
<!-- source: internal/component/bgp/reactor/bufmux.go -- bufWake, BufMux.Return -->
<!-- source: internal/component/bgp/reactor/session_flow.go -- Pause and Resume -->

## Weighted Access

Not all peers have equal claim to the pool. A peer announcing 500K prefixes
can generate larger convergence bursts than one announcing 200 prefixes.
Access rights are proportional to weight but diminish with usage.

### Weight Assignment

Weight = burst-adjusted prefix count. It is the peer's `prefix maximum`
(or observed/estimated count) scaled by the burst fraction for that peer's
size tier. Weight determines the denominator in the destination peer's
usage-to-weight ratio for overflow denial and teardown targeting.

### Diminishing Access

A destination peer's overflow pressure increases as it consumes more pool
handles relative to its configured weight. The controller considers the ratio
of overflow depth to weight:

| Peer | Weight (prefix count) | Pool buffers used | Usage/weight ratio | Effective priority |
|------|----------------------|-------------------|-------------------|-------------------|
| A | 500K (50%) | 0 | 0.0 | Highest |
| B | 300K (30%) | 0 | 0.0 | High |
| A | 500K (50%) | 400 | 0.8 | Low |
| C | 200K (20%) | 0 | 0.0 | Full weight |

When the pool is under pressure, the destination peer with the highest
usage-to-weight ratio is the first to be denied overflow handles and the first
candidate for session teardown (Layer 4).

### Rebalancing Under Pressure

When the overflow pool is full and the worker keeps draining:

1. Slow peer's destination worker continues draining overflow items
2. As items drain, that peer's usage drops, effective priority rises
3. New overflow handles are denied first to the worst destination peer
4. Over time, usage ratios converge toward weight ratios if the peer drains
5. If the peer does not drain, Threshold 2 tears down that destination session

The system naturally rebalances toward proportional usage without any
explicit rebalancing algorithm.

### Forced Teardown: Preventing Pool Monopolisation

Buffer denial slows inflow but cannot reclaim buffers already held by a
stuck destination. One frozen peer can pin every buffer in the pool,
freezing all source peers' read loops. Unlike RustBGPd (per-peer tokio
tasks where a stuck peer blocks only itself), ze's shared pool requires
active enforcement.

Two thresholds:

| Threshold | Trigger | Action |
|-----------|---------|--------|
| 1 (soft) | `PoolUsedRatio > 0.8` | Deny overflow handles to the worst destination peer |
| 2 (hard) | `PoolUsedRatio > 0.95` AND worst peer > 2x weight share for grace period | Tear down worst destination peer (GR-aware) |

The grace period (default 5s, `ze.fwd.teardown.grace`) prevents teardown
on transient spikes. The worker checks teardown conditions after each processed
batch. If Threshold 2 persists for the grace period, the congestion controller
tears down the worst destination session.

After teardown, all overflow handles return to the pool. The system
recovers immediately. If another peer becomes the new worst offender,
the cycle repeats.

<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler, fwdWorker -->

## Deny The Worst Destination

Overflow-pool denial targets the destination peer with the highest
usage-to-weight ratio. The system cannot accelerate sending to a slow
destination, so it limits additional overflow-pool ownership by the peer that
is consuming a disproportionate share.

The culprit is identified from per-destination overflow depths. When the
forward overflow pool runs low, `shouldDeny()` returns true only for the worst
destination peer. Routes still queue; denial controls pool ownership and feeds
the later teardown decision.

<!-- source: internal/component/bgp/reactor/forward_pool_weight_tracker.go -- WorstPeerRatio -->
<!-- source: internal/component/bgp/reactor/forward_pool_congestion.go -- shouldDeny -->

## Pool Multiplexer

<!-- source: internal/component/bgp/reactor/bufmux.go -- BufMux, probedPool, withCollapseProbe -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- peerPool -->

### Pool Multiplexer with Block-Backed Slices

The pool hands out a handle, not a raw `[]byte`. The handle carries the
block ID so returns are always routed to the correct block.

**Handle type:**

| Field | Type | Purpose |
|-------|------|---------|
| ID | uint32 | Block this buffer belongs to. Assigned at allocation, never changes. |
| Buf | []byte | The buffer (slice into backing array). Used for reads/writes. |

**Multiplexer operations:**

| Operation | What happens |
|-----------|-------------|
| `Get()` | Allocate from lowest block with free buffers. If none free, grow. Collapse triggered externally by `probedPool` probe. |
| `Return(handle)` | Route to `blocks[handle.ID]` free list. Increment block's free count. O(1). |
| `grow()` | Allocate new block (one backing array), assign next sequential ID, register with multiplexer. |
| `tryCollapse()` | If highest block fully returned AND block below has >=50% free: delete highest, repeat. |

**Allocation preference:** `Get()` takes from the lowest-numbered
block with free buffers. This consolidates steady-state traffic in
low blocks, letting higher blocks drain and become collapse candidates.

**Lazy collapse:** The `probedPool` wrapper fires a probe on every
`Get()`. The probe target's counter triggers `tryCollapse()` every N
calls (default 100). The check cascades downward, collapsing multiple
fully-returned blocks in one pass. This replaces timers and
shrink-on-return logic. The 50% free threshold on the block below
prevents oscillation (collapsing when the survivor is nearly full
would force an immediate regrow).

**Deterministic block freeing:** Each block tracks its total count and
free count. When `freeCount == totalCount`, every buffer is home. The
multiplexer can drop the block with certainty -- no guessing, no
stale-reference risk.

**Per-block free list:** Each block has its own free list (simple slice
of available buffer indices). No global free list. The block ID in the
handle routes returns to the correct list in O(1).

**Concurrency:** One mutex per multiplexer (not per block). The
multiplexer is used for all buffer allocation (normal and overflow
paths). A single mutex is acceptable -- `Get()` and `Return()` are
fast O(1) operations.

**Runtime Pools:**

| Pool | Buffer size | Purpose |
|------|------------|---------|
| Read/build BufMux | 4K or 64K | Shared session read buffers and build buffers |
| Outgoing Peer Pool | Negotiated (4K or 64K) | 64 pre-allocated buffers per destination peer for outbound modification |
| Forward overflow MixedBufMux | Mixed: 64K blocks subdivisible to 4K | Byte-budgeted ownership for destination overflow backlog |

The default forwarding path is zero-copy (no buffer taken from the Outgoing Peer Pool).
Outgoing Peer Pool buffers are only acquired when egress filters need to modify
the payload for a specific destination peer (copy-on-modify).

BufMux users pass the full handle, not only the raw `[]byte`, so returns can be
routed to the original block.

### Combined Capacity Tracking

Buffer sizes are incompatible (can't hand a 4K buffer to a 64K reader),
so the two multiplexers maintain separate inventories. But memory
pressure is a shared resource -- growth, shrink, and backpressure
decisions use the combined usage across both multiplexers.

<!-- source: internal/component/bgp/reactor/bufmux.go -- combinedBudget -->
<!-- source: internal/component/bgp/reactor/session.go -- initBufMuxBudget, combinedBufMuxStats -->

**Shared byte budget:** Both multiplexers share a `combinedBudget`
(atomic counter). Each mux increments the counter on block growth
and decrements on collapse. The budget check is lock-free -- no
cross-mux deadlock risk.

| Decision | Mechanism |
|----------|-----------|
| Grow (new block) | `combinedBudget.tryReserve(blockBytes)` denies if total allocated across both muxes would exceed the active byte budget |
| Shrink (collapse) | Per-mux collapse. Budget counter decremented on collapse via `releaseBytes`. |
| Metrics/pressure signal | `combinedBufMuxUsedRatio()` reports in-use bytes across both muxes. |

**Configuration:** `ze.fwd.pool.maxbytes` sets the combined byte limit
(default 0 = auto-sized by the reactor from peer weights unless an explicit
operator override is set).

This prevents a scenario where the 64K multiplexer is 95% full (real
memory pressure) but the 4K multiplexer has headroom, and the system
fails to trigger backpressure because each looks at itself in isolation.

## Configuration

| Config key | Purpose | Default |
|-----------|---------|---------|
| `ze.fwd.pool.maxbytes` | Combined byte budget for 4K+64K pools | Auto-sized from peer weights |
| `ze.fwd.pool.headroom` | Extra memory beyond auto-sized baseline (e.g. "512MB", "2GB") | 0 (no extra) |
| `ze.fwd.pool.size` | Forward overflow MixedBufMux byte budget override (0 = auto-sized) | 0 (auto-sized) |
| `ze.fwd.chan.size` | Per-peer dispatch channel capacity | 64 |
| `ze.fwd.teardown.grace` | Seconds at >95% + >2x weight before forced teardown | 5s |
| Per-peer `prefix maximum` | Max expected prefixes (drives weight) | Required (PeeringDB fallback) |

When `ze.fwd.pool.maxbytes` is explicitly set, the operator's value
overrides auto-sizing entirely. When unset (0), the pool budget is
calculated dynamically from the peer set as described in Two-Tier
Pool Sizing.

`ze.fwd.pool.headroom` adds memory on top of the auto-sized baseline.
The auto-sized budget (guaranteed + overflow tiers) is the minimum
the system needs. Headroom gives extra room for congestion before
backpressure and teardown engage. Operators on machines with plenty
of RAM can set headroom to delay teardown decisions -- trading memory
for session stability. The total budget becomes
`auto_sized_baseline + headroom`. This does not affect `ze.fwd.pool.maxbytes`
when it is explicitly set (explicit overrides everything).

## Related Documents

- `docs/architecture/congestion-industry.md` -- industry survey of slow-peer handling
- `docs/architecture/buffer-architecture.md` -- buffer-first encoding architecture
- `docs/architecture/message-buffer-design.md` -- zero-copy message buffer design
- `plan/spec-forward-congestion.md` -- implementation spec with acceptance criteria
