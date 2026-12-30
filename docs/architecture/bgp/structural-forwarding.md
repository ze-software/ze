# Structural Forwarding: what left the critical path

The route-server forwarding gap against BIRD on grouped input was closed by
changing structure, not by tuning constants. `docs/architecture/core-design.md`
Section 9 describes the mechanisms that resulted. This page records what they
replaced and the ordering constraint that keeps them correct.

<!-- source: internal/component/bgp/reactor/forward_body.go -- shared body building -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactor-native RS forwarding -->

## Four costs, and what replaced them

| Old cost | Replacement |
|----------|-------------|
| Forward context stored in a `sync.Map` that every structured and text dispatch path loaded from, one map hop per UPDATE | a value-carrying `workItem` passed through dispatch, holding the source peer, the message and the text payload |
| Peer-down withdrawal inventory built inline in the forward path, allocating strings and writing maps before any byte left the box | NLRI records extracted as `netip.Prefix` before forwarding, applied to the withdrawal map after forwarding |
| One `Retain(id)` per destination peer, so N destinations meant N entry points | one `retainN(id, peerCount)` per update id, fed by a pending dispatch buffer |
| Identical path attributes written as separate TCP writes | `fwdBucketMerge` at the batch-handler level merges NLRIs into fewer outbound bodies, inside the negotiated message size limit |

The cached forwarding builders issue one cache retain per UPDATE. Their final
writer retains one compact native ownership key per advertised recipient path;
it does not retain forwarded attributes or query the selecting RIB on each
cached UPDATE. The separate selected operation checks the selecting connection's
published desired revision through the independent current-selection callback.
<!-- source: internal/component/bgp/reactor/reactor_api_selected.go -- selectedCurrent -->

Both forwarding rails key body reuse on effective opaque-attribute treatment,
not on a plugin or peer role. Ordinary RFC 4271 Section 5 treatment
drops unknown non-transitive attributes and marks unknown transitive attributes
Partial. A filter in a destination's export chain selects preservation for
that destination by setting the forwarding treatment
`preserve-opaque-attributes` (`policyview.TreatmentPreserveOpaqueAttributes`,
registered with `policyview.MustRegisterTreatment` as one any filter may set);
without it, ordinary treatment applies. `bgp-rs` inserts its `bgp-rs:transparency` step on every
route-server client's export list (`session rs-client`), and the step sets the
treatment (RFC 7947 Section 2.2), on both transports.

Each rail reads the treatment from the export chain's result
(`egressStepResult.treatments`) for each destination, and keys body reuse and
edit-set deduplication by it. A treatment that attaches a community, such as
`attach-no-export` of `bgp-gr`, is no part of that key: it becomes an operation
in the destination's edit set (`applyTreatmentCommunities`), which deduplication
already compares.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyTreatmentCommunities -->

On a materialization miss, ordinary treatment compacts the destination-owned
payload in place before dedup publishes it; a dedup hit copies those effective
bytes into the next destination's own buffer. An unmodified shared input stays
immutable: when treatment changes it, one read-pool buffer is adopted by the
received-update cache entry and returned at eviction, after the workers finish.
Preserved and already-normalized inputs keep their original bytes.
The builder never decides a peer's policy. Body-cache hits need no attribute
scan or copy. There is no second client inventory or per-update plugin lookup.
The fast rail retains its four stack slots; the general rail's cache lasts one
forward call and is bounded by its destination count.

## The ordering constraint

**`extractWireNLRIRecords` MUST run before forwarding.** Cache eviction can free
the pool buffer backing `msg.WireUpdate` once `ForwardCached` has run, so
extraction after forwarding reads freed memory. Application to the withdrawal
map happens after forwarding, when the keys are already materialized. The pooled
`nlriRecord` slice is returned once the map update completes.

Correctness of the withdrawal map depends on this split: extract while the cache
buffer is alive, apply once the bytes are gone.

## Receive validation and cache changes

`forwardUpdateCore` queries the Adj-RIB-In validation gate for each prefix and
received Path Identifier. A pending or ineligible path becomes a withdrawal;
eligible sibling NLRIs retain their attributes. The final writer sends that
withdrawal only to a destination it advertised the path to (see "Withheld
routes are withdrawn"), so a path held ineligible from its first receipt
reaches no destination, however many receipts or ValidationChange relays
follow, and one advertised before it turned ineligible is withdrawn once. A generation that has already
been replaced cannot advertise over its replacement. The cached received bytes
remain unchanged, and derived forwarding buffers belong to the same cache entry.
The forwarding API succeeds when either the eligible section or its synthesized
withdrawal is dispatched. An ineligible announcement that becomes an accepted
withdrawal is not reported as suppressed by every destination.
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardUpdateValidated -->

A forward is judged and takes its place in the queue of each destination under
one hold of the dispatch lock. So the queues have the order of the verdicts: a
relay that reads a later verdict is written after every forward that read the
earlier one. This holds for a forward that names its destination owner too, which
is every relay and live forward of `bgp-rs` and `bgp-rr`. Such a call also waits
until its destinations are written, and that wait starts after the lock is
released. A client that reads slowly therefore holds up the call that writes to
it, with the other destinations of that call, and no other forward. Queueing never
waits.

A live change does not depend on that call. When the client is behind its ordering
hold, or its bounded queue has no room, the call leaves the change in the client's
ordinary queue and does not wait for that client. The same happens to a change that
waits when the caller's deadline ends, if its write has not begun
([A live change outlives its call](../forward-congestion-pool.md#a-live-change-outlives-its-call)).

One write is outside this order: `retireOriginalStoredRoute` removes the route
that a stored withdrawal names directly, past the queue and the lock. It serves
a withdrawal without a source receipt, one whose source session has ended, and,
outside FlowSpec, any stored withdrawal while receive validation is off. The
removal that a validation change relays for an ended source keeps the order: it
takes its place in the client's queue (`queueEndedRemoval`).
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardUpdateCore -->
<!-- source: internal/component/bgp/reactor/relay_bound.go -- boundForwardStage.admit, boundForwardStage.join -->
<!-- source: internal/component/bgp/reactor/relay_retire_original.go -- retireOriginalStoredRoute -->
<!-- test: internal/component/bgp/reactor/relay_bound_order_test.go TestBoundWithdrawalFollowsPageJudgedBefore, TestBoundAnnouncementFollowsLiveForwardJudgedBefore, TestBoundForwardWaitsForSlowClientWithoutTheDispatchLock, TestBoundAdmissionPanicReleasesTheLockAndJoins -->

A received withdrawal goes through the same engine. The live forward carries it
only once the gate no longer answers the path eligible; while Adj-RIB-In still
holds the path as eligible, the withdrawal leaves the live forward and is sent
by the ValidationChange relay that Adj-RIB-In's removal wakes (`removePending`
notes every withdrawn key, pending or installed). That relay asks for the
current path after any revalidation relay queued before it, so the withdrawal
is written after a queued announcement and never overtaken by one.

Adj-RIB-In keeps no record of a path that it removed, so its answer names no
source session, and the engine withdraws nothing without one. `bgp-rs` and
`bgp-rr` add it (`nameRemovedPath`): the receipt, the policy epoch and the
number of the last UPDATE of that session that they applied. Their own row of
the path is no help, because the same withdrawal took it out. While they still
hold a row, it can be newer than the answer, and the number is the one before
that row. The number bounds the withdrawal once the session has ended: the
client keeps a version that is newer, one of a later session, and the route of
another source. For a live session the engine asks the gate again, and leaves
the withdrawal out when the source offers the path once more. A removed FlowSpec
rule is named in the same way.

A removal can also reach the forwarder after it has finished the end of the session.
It then knows the session no more and sends nothing, and the departure of the source
did not name the path either. The engine covers this case itself. A live forward that
leaves a withdrawal to the relay marks the session (`noteRemovalLeft`). Such a session
is over for good once its end was delivered to every process and no process holds a
source lease on it. The engine then withdraws what each client still holds from it
(`withdrawForgotten`), through the client's queue, without waiting for the store. It
leaves out a route that the departure still owes to a client without ADD-PATH, because
the departure takes that one back (`departureTakes`). A session that Graceful Restart retains keeps its lease, so its routes stay. A forwarder
that retains routes of an ended session MUST therefore hold the lease, as `bgp-rs` and
`bgp-rr` do. The stop of a forwarder's own process is no such end: its leases go, and
the routes stay at the clients.

A removal names the import policy under which its session last sent an UPDATE. That
policy can be replaced before the engine takes the removal:

| Session of the source | What the engine does |
|-----------------------|----------------------|
| Up | It refuses the removal (`beginLive`). The policy change itself takes the routes of the earlier policy from the client. `bgp-rs` and `bgp-rr` take the refusal as the end of the removal (`SupersededPolicy`), so it fails no policy change |
| Ended | It does not compare the policy. The source withdrew the path, which no policy brings back. The message number and the session bound the removal |

The announcement of a validation change can meet the same refusal. It fails no policy
change in `bgp-rs` either (`settledOutsidePolicyChange`): an accepted change denies the
path, and an aborted one makes `bgp-adj-rib-in`, and `bgp-rib` for FlowSpec, publish again
the paths that they restore.
<!-- source: internal/component/bgp/plugins/rs/server_validation.go -- nameRemovedPath, relayValidationPath -->
<!-- source: internal/component/bgp/plugins/rr/validation.go -- nameRemovedPath, removesPath -->
<!-- source: internal/component/bgp/reactor/relay_retire_original.go -- queueEndedRemoval -->
<!-- source: internal/component/bgp/reactor/forgotten_session.go -- noteRemovalLeft, takeForgotten, withdrawForgotten, departureTakes -->
<!-- test: internal/component/bgp/reactor/forgotten_session_test.go TestForgottenSessionLeavesOwedRoutesToTheDeparture -->
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- rememberRelayResult, settledOutsidePolicyChange -->
<!-- source: internal/core/bgp/ribevents/replay.go -- SupersededPolicy -->
<!-- test: internal/component/bgp/reactor/removed_path_relay_test.go TestRemovedPathIsWithdrawnFromTheClient, TestEndedRemovalStopsAtItsMessage -->
<!-- test: internal/component/bgp/reactor/forgotten_session_test.go TestForgottenSessionLosesTheRouteItWithdrew, TestForgottenSessionWaitsForItsLastLease, TestRemovalAfterTheSessionEndedIsNotLeft -->
<!-- test: internal/component/bgp/plugins/rs/removed_path_policy_test.go TestRemovedPathDoesNotFailThePolicyChange -->
<!-- test: internal/component/bgp/plugins/rs/removed_path_test.go TestRemovedPathNamesItsSession, TestRemovedFlowSpecRuleNamesItsSession -->
<!-- test: internal/component/bgp/plugins/rr/removed_path_test.go TestRemovedPathNamesItsSession -->

A route withdrawn while still pending is cancelled at its pending record: a verdict
that arrives later for that generation installs nothing, and the relay answers
the explicit withdrawal. A destination never advertised the route is sent
nothing on either rail, by the writer rule in "Withheld routes are withdrawn".
<!-- source: internal/component/bgp/reactor/forward_validation.go -- validationSelection.section -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib_validation.go -- removePending, applyDecision -->
<!-- test: internal/component/bgp/reactor/forward_validation_pending_withdrawal_test.go TestPendingRouteWithdrawnBeforeVerdictSendsNothing, TestAnnouncedRouteWithdrawalFollowsQueuedRevalidation -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/rib_validation_pending_withdrawal_test.go TestPendingWithdrawalCancelsTheVerdict, TestAnnouncedWithdrawalWakesTheRelay -->

When receive validation is enabled, or an UPDATE carries FlowSpec or AIGP,
`reactorForwardRS` defers to cached forwarding. That choice remains set on the
source peer across reconnects and configuration changes. Later attribute-free
withdrawals and replacements therefore use the same source FIFO as the earlier
announcement. Peers that never require this deferral keep the direct-write path.
The choice is recorded at receipt even when the fast path is disabled, so
enabling it cannot overtake cached work already queued for that source.

The fast path forwards in place of the route server's cached forward, so it
reaches only the destinations that forward may reach. The cached forward is
checked against the compiled bus filter (`filterPermittedPeers`) for `bgp:update`
toward the destination. The fast path reads the same compiled bus filter: a
peer's forwarding snapshot records whether the compiled filter admits `bgp:update`
from an endpoint whose compiled registration identity declares
`RelaysOnRSFastPath`, and both passes of `reactorForwardRSSection` select no
peer without it. `bgp-rs` is the plugin that declares it (and limits itself to
`rs-client` peers per RFC 7947). The source side reads the same compiled bus
filter: the cached forward relays only what the route server receives, and the
delivery graph feeds it a source's UPDATEs only when the compiled filter admits
`bgp:update` (direction `received`) from that source to the route server. The
snapshot records that admission too, and the gate in `notifyMessageReceiver`
declines the fast path for a source without it, so neither rail relays that
source.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- rsRelaySendProcessName, rsRelayReceiveGranted -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->
<!-- source: internal/component/plugin/registry/registry.go -- RelaysOnRSFastPath -->
<!-- test: internal/component/bgp/reactor/forward_rs_permission_test.go TestReactorForwardRSHonorsRelaySendPermission, TestReactorForwardRSRetryRechecksRelaySend, TestRSFastPathGateHonorsSourceRelayReceive -->

The fast path stays inside the source's network instance. An address names a
peer only within one instance, so the destinations, the per-section redo and
the source's own reflection facts are all read from that instance's peers. A
forward worker belongs to one peer of one instance for the same reason: it
writes a whole batch to the peer of the batch's first item, so its key holds
the instance beside the address and port.
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSectionResult -->
<!-- source: internal/component/bgp/reactor/instance.go -- fwdKeyForSettings, peerMapLocked -->
<!-- test: internal/component/bgp/reactor/vrf_relay_test.go TestRSFastPathStaysInTheSourceInstance, TestRSFastPathDefaultSourceKeepsItsPeers, TestForwardWorkerBelongsToOneInstance -->

Both the cached and native forwarding paths prepare accepted source-removal
groups. If preparation fails, this release closes the captured destination
session with Cease/Out of Resources. The caller releases any forwarding and
validation locks before it closes the captured session. Closure cannot affect
a replacement session. This conservative choice includes keys that later
ownership checks can exclude.

Other destinations retain their useful output. A failed captured session
contributes no final delivery success across partitions.
<!-- source: internal/component/bgp/reactor/forward_result.go -- settle, outcome, deliveries -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardUpdateCore, forwardUpdateValidated -->
<!-- source: internal/component/bgp/reactor/aigp_readvertise.go -- replayAIGP -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS -->

A destination whose export chain is active stays on the fast path, which runs
the chain itself, through
`runEgressPolicyChainForPeer`, the implementation the general rail runs. Who placed a
member does not matter: an operator-named member and one a plugin's declared
insertion placed (`rpc.FilterInsertion`, such as the RFC 9234 OTC stamp
`bgp-role` inserts on a role peer) run alike. The fast path shares nothing a
member's verdict could carry from one destination to another: each destination
owns its edit set, a member's rewrite becomes that destination's base for
every later edit, and both the shared encode (`fwdDedupIdentity`) and the
withdrawal conversion (`fwdWithdrawal`) key on the base. A reject or withdraw
verdict sends the withdrawal. A received End-of-RIB reaches the chain like any
UPDATE and passes through it byte-identical: it names no route, so a reject
verdict sends the marker unchanged (RFC 4724 Section 2), where the plugin rail
would have replaced it with the route server's own marker. A chain that could
not run hands the destination back to the plugin rail, which judges it again
and fails closed, and so does a rejecting export final. So does a verdict that
must be withdrawn one NLRI-bearing field at a time (`withdrawalBySection`: a
next hop a gate withheld in an UPDATE that mixes fields, or an MP_REACH_NLRI
and an MP_UNREACH_NLRI of two families). The fast path's by-section redo
splits the received UPDATE and judges each section again, so it would ask the
chain about a section it never saw alone and apply a whole-UPDATE rewrite to
one section of it. The general rail partitions the judged output and invokes
no policy again (`forwardUpdateCore`). The plugin rail runs the chain a second
time for that destination.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- exportChainActive -->
<!-- source: internal/component/bgp/reactor/forward_rs_chain.go -- rsBaseOverride, runsExportChain -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->
<!-- test: internal/component/bgp/reactor/forward_rs_export_chain_test.go TestRSFastPathRunsTheExportChain -->
<!-- test: test/plugin/role-otc-rs-withdraw-eor.ci -->

The fast path writes into the destination's write buffer from the source
peer's read goroutine and does not flush. It takes the destination's write
path without waiting and hands the UPDATE to the destination's forward worker
when the path is held. When a batch overflows the buffer, the write reaches
the socket there, so it carries the session's write budget: a destination that
reads nothing fails that write once the budget has passed, is retired and
reported as a peer that stopped reading, and the source's read loop goes on.
The budget costs one deadline call per destination per batch, never one per
UPDATE: it is armed on the destination's first write of the batch, stands
until the batch's flush clears it, and is armed again only after another
writer held the destination's write path or after a sixteenth of it has
passed (`docs/architecture/core-design.md`, "Write Deadline").
<!-- source: internal/component/bgp/reactor/forward_rs_direct.go -- tryDirectWriteNoFlush -->
<!-- source: internal/component/bgp/reactor/session_write_mutex.go -- armFastPathBudget, releaseFastPathWrites -->
<!-- test: internal/component/bgp/reactor/forward_rs_direct_wedge_test.go TestFastPathStalledDestinationDoesNotStallSource -->

A destination whose replay fence is up (`Peer.initialUpdateOwed`, raised when
its session comes up) is handed back to the plugin rail on both passes of
`reactorForwardRSSection`, so the fast path neither writes to it nor parks
anything for it. bgp-rs owns that destination's initial update: its peer-up
replay carries every UPDATE at or below the cut it took when it saw the peer up
(`PeerState.ForwardFrom`), and `batchForwardUpdateSkipped` forwards the handed
back UPDATE only when it is above that cut, behind the same fence. The fast path
decides at receipt and cannot know the cut, possibly taken after the UPDATE
arrived, so an UPDATE it parked behind the fence was also in the replay: the
destination received the announcement twice, the second copy after a later
withdrawal was due. A destination whose fence went up between the passes
leaves the by-section redo at the first section that sees it, and is handed
back once. The fence goes up before the session is published Established
(`enterEstablished`), so no forward sees the destination Established with its
fence down: one that did parked under the initial-sync hold instead, and the
replay carried the same UPDATE again. The destination's forward facts are
published earlier, by the Established callback (`setEncodingContexts`), so a
forward can find a destination with facts while its fence is still down and
its receipt not yet taken. `Peer.replayOwns` therefore hands back every
destination whose session is not yet published Established: served there as
well, the UPDATE reached it twice, once from the fast path and once in the
replay, and the replay's copy re-announced the route after its withdrawal.

The fast path decides at receipt, so an UPDATE that reached it before the
destination's session was up served the destination nothing and handed it
nobody back. When bgp-rs then saw the peer up before it took delivery of that
UPDATE, the cut put the UPDATE on the live rail, which trusted the fast path:
the destination received its End-of-RIB and never the route. `enterEstablished`
therefore takes the session's `initial-replay` receipt again once the fence is
up, from the counter that numbers received UPDATEs, and the peer-up event
carries it (`PeerState.InitialReplay`). bgp-rs forwards an UPDATE the fast path
claimed to every up peer whose receipt is above the UPDATE's MessageID, under
the same cut, and the fast path hands back, rather than serves, a destination
for an UPDATE numbered below its receipt even after the fence is down
(`Peer.replayOwns`), so the two rails stay disjoint.
<!-- source: internal/component/bgp/reactor/peer.go -- takeInitialReplayReceipt, replayOwns -->
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- batchForwardUpdateSkipped, fastPathOwedTarget -->
<!-- test: internal/component/bgp/reactor/forward_replay_fence_test.go TestRSFastPathHandsBackAnUpdateOlderThanTheSession -->
<!-- test: internal/component/bgp/plugins/rs/fastpath_receipt_test.go TestFastPathServedUpdateReachesAPeerEstablishedAfterIt -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS, reactorForwardRSSection, withoutPeerKeys -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- enterEstablished -->
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- batchForwardUpdateSkipped -->
<!-- test: internal/component/bgp/reactor/forward_replay_fence_test.go TestRSFastPathHandsAFencedDestinationBack, TestRSFastPathRedoHandsAFencedDestinationBack, TestLiveForwardWaitsForPeerUpReplay, TestEstablishedIsPublishedBehindTheReplayFence, TestRSFastPathHandsBackADestinationNotYetEstablished -->

A replay sends routes and never a withdrawal, and the live rail sends a client
no UPDATE at or below its cut. So a client's replay reads its first page only
once the receive store has taken in the last UPDATE each source had sent when
the client came up (`waitReplaySources`). The store can be behind bgp-rs,
because each plugin takes the UPDATE stream on its own delivery. Read too
early, a page holds a route whose withdrawal the store has not seen, and the
client would keep that route until its session ends. The store answers for each
source on both transports
([how it answers](../plugin/rib-storage-design.md#original-source-catch-up-before-cold-membership)).

| Source | What the replay waits for |
|--------|---------------------------|
| Sent an UPDATE, and has not ended | The store's answer for that UPDATE. It counts an UPDATE that reached it before the state-up event too |
| Ended | Its bgp-rs worker, because the store keeps no progress for it. An internal store's position over the whole stream then has to reach the cut too |
| Sent nothing, or is not a route-server client | Nothing |

The replay asks again only about the sources the store is still behind for, after
20 milliseconds and then after twice the last pause, up to half a second. The
route reflector runs the same loop.

*One time budget.* A replay of `bgp-rs` or `bgp-rr` gives up after two minutes
without a written page (`ReplayTimeBudget`). The span runs from the peer-up to the
first written page, the wait for the sources included, then from each written page
to the next, and from the last page to the report. A written FlowSpec rule starts it
again too. A page of which the owner hands no route to the engine does not, because
the engine hears nothing of it. So a replay that makes progress has no limit on its
length. `bgp-adj-rib-in` declares the same budget as the timeout of the two commands
that the owners read with, so the engine does not end a slow page after 30 seconds.
Another caller of these commands waits as long as its own limit says.

*The limit of the fence.* The replay fence falls after 150 seconds without progress:
the budget above plus 30 seconds (`defaultReplayFenceTimeout`). So bgp-rs and bgp-rr
wrote a route, reported or gave up before it can fall. The time starts afresh when the
peer-up notification has returned, and each time a first route of the session was written
or decided against. The timer does not run while a startup hold keeps the session, and
starts afresh at the release (`suspendReplayFenceTimer`, `resumeReplayFenceTimer`). A
first route is one that a fence owner had when it was told of the session, and the owner
marks it as part of the initial update. Two things are no progress, because each could
keep the fence up for ever beside one route that always fails:

| No progress | How the reactor tells |
|-------------|-----------------------|
| A failed attempt | Only a settled answer to the owner's request is noted |
| A route this session already answered, in whatever version it comes again | The reactor keeps one hash for each answered route, without its version, while the fence is up |

A first route that changed before it was answered still counts, once: the client waits
for its first answer in any version. The first routes of an owner are finite, so a table
that changes all the time cannot keep the fence up. No route resets a timer: the rail
stores the time, and the timer looks at it when it fires (`expireReplayFence`). When the fence falls this way, Ze logs
`doctor-bgp-replay-fence-released` with the owners that did not report, and the
End-of-RIB and the held live forwards leave.
<!-- source: internal/component/bgp/reactor/replay_progress.go -- replayProgress, noteRelayed, noteSelected, noteAnnounced -->
<!-- source: internal/component/bgp/reactor/peer.go -- armReplayFenceTimerLocked, expireReplayFence -->
<!-- test: internal/component/bgp/reactor/replay_progress_test.go TestReplayFenceCountsFromTheLastProgress, TestReplayFenceCountsSelectedOutput, TestReplayFenceCountsTheAdjRIBOutReplay, TestReplayFenceStartsAfreshWhenTheOwnersAreTold, TestReplayFenceOutlivesTheHold -->

*A read that fails.* The question about the sources, a page or the eligibility of a
route can be refused, be unreadable or not arrive in time. The client keeps the pages
that were written and gets its FlowSpec rules, which need no store. The owner raises
its error, asks for no End-of-RIB and does not report the replay as ready, because the
client misses stored routes. The End-of-RIB and the live forwards leave when the
replay fence falls. The same holds when an internal store does not reach the cut
within five seconds of the first page.

When the wait for the sources runs out, bgp-rs reports `doctor-bgp-rs-lifecycle` for
the client and names the sources that are still owed: eight of them, and the number of
the others. The fix it gives is one command line that resets the first source and then
the client. A new session of a source starts the count of both plugins again, and one
of the client starts a whole replay at once.

*A repeat.* At the end of each settlement of its events, bgp-rs starts every failed
replay again (`retryCurrentReplays`). A timer does the same while a replay is owed, because
a quiet network brings no settlement
([its pauses](../plugin/rib-storage-design.md#route-server-optional-replay-read-failure)). The settlement does not wait for it: the repeat
runs as a lifecycle of its own client, like the first run. So a client that reads slowly,
or a store that keeps refusing, holds up no purge. The repeat goes on after the last page that was written, and
one that fails again sends no FlowSpec rule a second time (`replayWalk`). A route that
the client already has is no progress, and must not keep its replay fence up. The run
that succeeds sends the rules once more.

*No store.* When no running plugin serves the store's commands at the first call of the
replay, there is nothing stored to send, and the client gets its FlowSpec rules,
End-of-RIB and readiness. A store that answered once and is gone later is a failed read.
<!-- source: internal/component/bgp/plugins/rs/replay_sources.go -- noteSourceUpdate, replaySourcesLocked, owedReplaySources, waitReplaySources -->
<!-- source: internal/core/bgp/ribevents/replay_wait.go -- ReplaySourceWait.Run, ReplaySourcesBehindError -->
<!-- source: internal/core/bgp/ribevents/replay_budget.go -- ReplayTimeBudget, ReplayTimer -->
<!-- source: internal/component/bgp/plugins/adj_rib_in/rib.go -- commandDecls -->
<!-- source: internal/component/bgp/plugins/rs/replay_read.go -- replayWalk, endFailedReplay, finishReplay, reportFailedRead, replayFailureFix -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- replayForPeer, coversCut -->
<!-- test: internal/component/bgp/plugins/rs/replay_budget_test.go TestReplayOutOfTimeDoesNotReport, TestFailedReadDoesNotReport, TestAbsentStoreStillReports, TestRepeatedReplaySendsNoRouteTwice -->
<!-- test: internal/component/bgp/plugins/adj_rib_in/replay_timeout_test.go TestReplayReadsDeclareTheBudget -->
<!-- test: internal/component/bgp/plugins/rs/replay_sources_test.go TestPeerUpReplaySendsNoRouteItsSourceWithdrew, TestReplayWaitsOnlyForSourcesThatOweAnUpdate, TestReplaySourceWaitEnds -->

An UPDATE the live forward sends to no client is reported as discarded
(`doctor-bgp-rs-forward-discarded`, an error when it withdraws a route) unless
the peer-up replays account for it. An UPDATE that reached bgp-rs before a
client came up, and that its worker handled after, belongs to the replay of that
client. Every client that is up and negotiated a family of the UPDATE has to be
covered: one that is not is enough for the report, and so is having no such
client. A client is covered when it has a destination session receipt, was owed
a replay that has not failed, and took its cut at or above the UPDATE's
MessageID. Two UPDATEs at or below the cut are still reported:

| UPDATE | Why its loss is possible |
|--------|--------------------------|
| Any UPDATE outside FlowSpec, when no `bgp-adj-rib-in` runs | The replay then carries FlowSpec rules only |
| An UPDATE outside FlowSpec that bgp-rs took after the client came up, numbered below the cut | MessageIDs are allocated across all peers at once, so one can arrive late. The replay did not wait for it. The client may still have received an announcement reported this way. A withdrawal of a prefix family is not reported while receive validation is on, because the store then relays every removal |

A FlowSpec rule needs neither the store nor the wait: the RIB supplies its
replay, and the validation relay withdraws it. An End-of-RIB marker names no
route, so dropping one is never reported.

bgp-rs takes `bgp-adj-rib-in` as absent when its last command to it (the
ownership claim, the question about the sources or a replay page) was refused
because no running plugin serves it. Before the first answer it takes the store
as present.

bgp-rs reports the discards of one source peer at most once a minute, the log
line and the event together. The next report gives the number held back and how
many of them withdraw a route. The first withdrawal after a report of
announcements alone is reported at once, so its error is not held back. A new
session of the source starts with no bound.
<!-- source: internal/component/bgp/plugins/rs/doctor.go -- discardReports, admitDiscardReport, reportForwardDiscarded -->
<!-- test: internal/component/bgp/plugins/rs/doctor_bounds_test.go TestForwardDiscardReportsAreBoundedPerSource -->

Three losses stay silent:

- bgp-rs reports nothing for an UPDATE the fast path claimed or handed back,
  except for a handed-back target that names no client: one without an owner, a
  session receipt or a readable address. It forwards to the other targets and
  reports the refused one under `doctor-bgp-rs-lifecycle`, with one log line a
  minute that counts the refused targets. This holds for a bgp-rs inside the
  daemon. A forked one refuses the whole UPDATE, forwards it to nobody, and
  reports `doctor-internal-defect` (`ParseUpdateReceipt`);
- it reports nothing for a client below its cut while another client is a live
  target;
- a forked store reports no position over the whole stream, so a client can miss
  a route that graceful restart retains when its source ended just before the
  client came up.
<!-- source: internal/component/bgp/plugins/rs/server_forward.go -- replayCovers, replayCarries, forwardUpdate -->
<!-- source: internal/component/bgp/plugins/rs/server_withdrawal.go -- processForward, wireIsEndOfRIB -->
<!-- source: internal/component/bgp/plugins/rs/server_handlers.go -- claimReplayOwnership, noteReplayStore -->
<!-- source: internal/component/bgp/plugins/rs/lifecycle_diagnostic.go -- warnHandbackRefused -->
<!-- test: internal/component/bgp/plugins/rs/fastpath_target_address_test.go TestFastPathHandbackReportsAnUnreadableTarget -->
<!-- test: internal/component/bgp/plugins/rs/forward_replay_covered_test.go TestForwardWithNoLiveTargetReportsOnlyADiscard, TestEndOfRIBWithNoTargetIsNotADiscard, TestReplayStoreAbsenceFollowsTheLastAnswer -->

Live cache entries and reconstructed stored-route replays retain their dispatch
peer and session generation. Source removal or re-establishment invalidates
queued dispatch, and destination workers check that generation before writing.
A worker refuses the announcements of such an item. It still writes its withdrawals,
and at a client without ADD-PATH it leaves an earlier version of an announced route
to an election
([Shared ownership admission](../update-building.md#shared-ownership-admission)).
Stored replay resolves the **current** dispatch generation; it deliberately does
not reuse the session generation of GR-retained route bytes.

Source policy admission has a separate, globally monotonic `SourcePolicyEpoch`.
Each Peer starts with a nonzero epoch unique across Peer lifetimes. Ordinary
reconnects leave it unchanged. Receive admission captures it before running
ingress filters; delayed filtering, cache publication, forwarding workers and
reconstruction retain that original value. Stored routes, AIGP retained input,
initial sent replay and recovery candidates do not acquire the current policy
epoch merely because they are dispatched again.

The final ownership writer checks received announcements against that original
epoch under the destination's `writeMu`. Zero is unrecorded and grants no received
announcement authority. This check leaves local origins, exact-receipt removals
and current-session explicit withdrawals distinct: ordinary withdrawal ownership
still ignores policy epoch, message revision and the old advertisement's session
generation. Policy invalidation must close receive admission and settle affected
writers under the same write locks; changing an atomic epoch alone is not a
downstream completion receipt.

One predicate, `sourcePolicyCurrent`, answers the question everywhere: a local
origin (no source) is current, and received work is current only when its
nonzero original epoch equals its owner Peer's live epoch. There is no fallback
from zero to the live epoch. A plugin's sent-owner re-send carries an epoch in
the request, but the request never decides alone, since any plugin can learn
the live epoch: `sentOwnerCurrent` admits it only when the reactor's own record
of the exact receipt agrees (below), the request's epoch is the live one, and
the source Peer still exists. Where each writer applies it:

| Writer | Stale announcement | Still admitted |
|--------|--------------------|----------------|
| Forwarded (direct, cached, pool, stored replay) | Dropped before identifier binding, owing or election. In the forward queue, one that a change still open or since aborted overtook is kept for the outcome ([what waits](../forward-congestion-pool.md#a-change-of-the-import-policy-and-what-waits)) | Every withdrawal, stale or not |
| Exact owner (`adjOutExpected`: a plugin's sent-owner replay, resend or abort restore through `update-route`) | Dropped, judged after the revision check (`sentOwnerCurrent`): a live entry re-announces only while its own admission epoch is the live one and the request carries that epoch; a released receipt only as the abort restore of the invalidation that released it (below). An unrecorded or superseded request epoch, an entry admitted under a superseded policy, a record of a finalized or another invalidation, or a source Peer that a configuration change removed (stopping; its replacement is another Peer with its own epoch), is refused. An admitted write re-owns the entry under the request's epoch | The exact-owner removal; a local owner |
| Initial replay | `checkInitialWrite` and the writer refuse it with an error, never a policy no-op | A local replay |
| Recovery | Skipped at candidate selection like an export refusal: the next eligible survivor is written, else the owed withdrawal. A PATHS-LIMIT election runs without it and still stages its departure and demotion withdrawals. A stale survivor is never held as retained. A section that turns stale after staging is held back alone (`recoveryKeyPolicyStale`): it is never written or reported written, its key's other sections are written, and the key is re-owed with its epoch moved and the worker woken, never left owed with no round to decide it | Withdrawal decisions and sections; GR expiry |

An aborted invalidation restores a receipt the destination no longer holds.
At apply the owner's exact removal (or, where the RIB elects owner
withdrawals, the recovery decision that settles it) deletes the entry, so the
abort's re-announcement meets no entry. The coordinator opens a window on the
source Peer when apply issues E1 (`Peer.sourcePolicyWindow`), and records in it
the E2 its abort issues. A deletion by `adjOutExpected` or `adjOutRecovery`, of
a source-owned entry whose session is current, made while the source's live
epoch is the window's E1 and the entry's is older, keeps the receipt in the
table's `released` set with its owner, revision, slot (identifier reservation
and ingress binding) and the stamp E1. A sent-owner announcement that meets no
entry is admitted only against that record: the same revision, the owner's
session still current, the window recording that its abort issued the live
epoch for that stamp, and the request carrying that live epoch
(`sentOwnerCurrent`). A record of transaction T thus matches only T's abort
restore. It re-installs the entry under the request's epoch and revision.

Without ADD-PATH a recovery round can answer the owner's removal with a
survivor from another source, which takes the key while the receipt is
released. That write keeps the record of the receipt it replaced, under the
same conditions as a deletion, and an install by another owner of a key whose
receipt is released leaves the record too: neither holds the receipt's slot.
The abort restore then meets the survivor's entry. When the record matches it
(same revision, the same `sentOwnerCurrent` fence) the restore is owed to the
recovery worker rather than written (`oweReleasedRestore`), so the RIB
re-elects between the restored path and the survivor and the round writes the
winner (RFC 4271 Section 9.1). A restore the fence refuses owes nothing.

One reload can invalidate two sources that held the same key in turn: A's
receipt is removed and the round elects B, then B's receipt is removed too. The
`released` set therefore keeps one record per owner of a key, never one per
key, and a record is found by its revision, so B's record never overwrites A's.
Each abort restore matches its own record: the first one to arrive meets no
entry and is written, and the next meets that entry and is owed to the
election, which chooses among the restored paths. A key holds at most one
record for each source whose open invalidation removed its receipt there, and
each record lives only until that invalidation's release, the bound of the
window itself.

Under ADD-PATH a released record holds its slot: another source's announcement
whose identifier would take it gets a reserved identifier instead, as one
meeting a live entry does (`bindSourcePath`), so the restore and the other
path both reach the recipient (RFC 7911 Section 2).

The source's own withdrawal of the path, the owner's exact removal of it, an
install of the key by its own owner (or by any writer under ADD-PATH), and every
reset of the table drop the record. So does every moment no restore may name it any more
(`Reactor.dropReleasedSource`, under each destination table's `mu`): the
invalidation's release (finalize, the rejection receipt or the hold's expiry,
after the window closes), the source session's departure, a targeted down's
revocation, and the source Peer's stop. A deletion for any other reason keeps
none, so a replay in flight after a purge or a source withdrawal still meets no
entry and is refused.
<!-- source: internal/component/bgp/reactor/adj_rib_out_released.go -- keepReleased, releasedReceipt, oweReleasedRestore, takeReleased, dropReleasedOwner, dropReleasedAt, dropReleasedSource -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- bindSourcePath -->
<!-- source: internal/component/bgp/reactor/source_policy_window.go -- openSourcePolicyWindow, abortSourcePolicyWindow, decidesReceipt -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- release, dropReleasedSource -->
<!-- test: internal/component/bgp/reactor/rfc8212_abort_restore_test.go TestRFC8212AbortRestore -->
<!-- test: internal/component/bgp/reactor/rfc8212_abort_restore_test.go TestRFC8212AbortRestoreAfterSurvivor -->
<!-- test: internal/component/bgp/reactor/rfc8212_released_receipt_test.go TestRFC8212ReleasedReceiptAuthority -->
<!-- test: internal/component/bgp/reactor/rfc8212_released_receipt_test.go TestRFC8212ReleasedReceiptDropped -->
<!-- test: internal/component/bgp/reactor/rfc8212_released_receipt_test.go TestRFC8212ReleasedSlotAddPath -->
<!-- test: internal/component/bgp/reactor/rfc8212_released_two_source_test.go TestRFC8212AbortRestoresBothReleasedSources, TestRFC8212ReleasedReceiptDepartureDropped -->

A policy change keeps the source's session, so it never becomes a
session-generation exclusion or a receive-cut end. Departure ownership
(`departedOwner`), the ADD-PATH departure withdrawal guard in `allow`, and
PATHS-LIMIT retention read the session tests alone
(`adjOutOwnerSessionCurrent`): a stale path of a live session is neither
departed nor withdrawn for an old DOWN, and stays rankable rather than pinned,
so the election can demote it.

Sent events carry the actual advertised owner's epoch, including exact-owner
replays, rather than loading the source's epoch when the callback runs. JSON
writes `source-policy-epoch` beside `message` and `peer`; parsed text writes
`source-policy-epoch <uint64>` after the UPDATE message ID. It is dedicated
transport provenance, not a user route `meta/*` key.
<!-- source: internal/component/bgp/reactor/peer.go -- sourcePolicyEpoch, advanceSourcePolicyEpoch -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- allow, recordSection, checkInitialWrite -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- sourcePolicyCurrent, sentOwnerCurrent -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendBatchUpdate, queueBehindForwards -->
<!-- test: internal/component/bgp/reactor/rfc8212_sent_owner_epoch_test.go TestRFC8212SentOwnerEpochFence -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- queueRecoveryOutcome, recoverySurvivorPolicyStale, heldSurvivor, admit, writes, settle, adjOutHolds, departedOwner, adjOutOwnerSessionCurrent -->
<!-- source: internal/component/bgp/reactor/session_paths_limit_elect.go -- queuePathsLimitElection -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody -->
<!-- source: internal/component/bgp/format/text_update.go -- appendSourcePolicyEpochJSON, appendSourcePolicyEpochText -->

The common path serializes eligibility lookup and destination enqueue. Overflow
superseding removes an older equal body and appends the new item at the tail.
Recovery therefore stays after an intervening validation withdrawal, including
when the destination is congested. The removed item releases its cache reference
and pool handles once.

`validationChanged` enqueues route keys on the route server's existing source
workers. Each worker flushes its buffered live UPDATEs before asking Adj-RIB-In
for `replay path`, which answers the current retained path or an explicit
withdrawal for a removed path; the worker relays that answer itself, under the
route server's own send grant. This callback performs no RPC on the emitting
Adj-RIB-In command handler. Recovery therefore uses the stored bytes without
requiring another UPDATE, and an event overtaken by another change still queries
the current route. Every rebuilt update carries the `rebuilt` route-metadata key
(`docs/architecture/meta/README.md`), because no ingress step ran on it: the GR
egress filter recovers a received LLGR_STALE route's stale level from the source
session's OPEN and the stored COMMUNITIES rather than read the missing level as
fresh.

The flush orders a relay only after UPDATEs the worker already holds. The RIB
and the route server take the source's UPDATEs on independent deliveries, so a
FlowSpec ValidationChange can reach the source worker before the UPDATE the
judged rule arrived in, and before the unicast routes the source sent ahead of
it. The worker therefore parks a FlowSpec relay whose path MessageID is above
the highest MessageID it has handled, and releases it right after it handles
that UPDATE: flush, then relay. Per-source delivery is in order, so handling any
later MessageID also releases it. A source that sends nothing more releases its
parked rules at the worker's idle timeout, with a warning, because the UPDATE is
not coming (a route server started after it, or an UPDATE not delivered to it).
A source that goes down also releases them, with a warning. The relay leaves out
a path that the ended source does not retain, because its peer-down withdraws
it. It still announces a retained path, and it withdraws a rule that the RIB no
longer holds. One parked entry is kept per rule. A rule is parked even when it
has no target yet, because a target coming up meanwhile takes its cut before
the rule's UPDATE reaches the route server, and the release selects targets
again.

A target's peer-up replay and the live rail split FlowSpec at the target's cut
the way they split unicast: `replayFlowSpecs` carries the rules whose UPDATE is
at or below the cut, and leaves a later generation to the source worker's
validation relay. The replay passes the target's replay fence and a live
forward waits behind it, so a replayed post-cut rule reached the target ahead
of the live unicast UPDATEs its source sent first. The fence itself is raised
for every process whose registration declares `FencesLiveForwards`, resolved
through the process's `use` spelling, so a route server attached as
`internal rs { use bgp-rs }` holds live forwards until its replay reports.
<!-- source: internal/component/bgp/plugins/rs/server_validation.go -- validationChanged, processValidation, parkValidation, markProcessed, releaseParkedValidations, dropParkedValidations, relayFlowSpecValidation, replayFlowSpecs -->
<!-- source: internal/component/plugin/registry/registry.go -- FencesLiveForwards -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardUpdateCore, forwardValidationWire -->
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- buildRelayUpdate, buildRelayWithdrawal -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- dispatchOverflow, forwardSourceCurrent -->
<!-- source: internal/component/bgp/reactor/received_update.go -- receivedPeer, receivedGeneration -->
<!-- source: internal/component/bgp/reactor/peer.go -- forwardCached, forwardGeneration, setState, Stop -->

Both rails converge on the session writer's existing `adjOut`, now the single
ordinary-send authority as well as the local duplicate cache. Destination
identity uses the registered native splitter and semantic key, including VPN RD
and outgoing ADD-PATH presence/identifier, but excluding labels and Compatibility.
The owner retains stable source-peer identity and received ADD-PATH presence/ID.
Ordinary withdrawals do not compare the advertisement's message or session
generation, so a current session can withdraw a GR-retained path. Queued work
still checks its captured source generation and destination Session under
`writeMu`. An UPDATE of an ended source session is the exception. It applies to a
route of that session or an older one, and spares a newer one
(`endedWithdrawals`): what it withdraws is taken back. The earlier version of a route
that it announces goes to an election at a client without ADD-PATH, and stays at a
client with it
([Shared ownership admission](../update-building.md#shared-ownership-admission)).

Producers preserve path provenance before stripping or regenerating identifiers.
An ordinary unframed path reuses `fwdItem`'s source fields; transformations that
lose identity use bounded pooled source-section owner slices and output-body
spans. A synthesized withdrawal keeps its per-item mark (`fwdProvenance`
`synthesizedWithdrawal`, read by recovery staging) through splitting,
transcoding and overflow. Item release returns the manifest. Superseding cannot
collapse different source/session generations, policy epochs or manifested ingress paths.
Output NLRIs bind to source paths by position, so when a mixed-shape UPDATE
withdraws a route it also announces, the manifest drops that withdrawal exactly
as the splitters' RFC 4271 Section 4.3 dedup does (same family, prefix key, and
Path Identifier where the destination frames one), both identifier rewriters
resolve every announcement before any withdrawal so equal received identifiers
leave as equal ones, and a source section the output bodies do not wholly
consume is refused rather than bound off by the paths it lost.

Final outbound AS-zero admission can turn an already encoded announcement into
a withdrawal after those producer spans were bound. It copies the current
body's original `writePath` identities into temporary withdrawal spans before
synthesis, then binds each compliant output chunk to the corresponding paths.
This retains the source identity used to resolve the recipient's actual
ADD-PATH identifier; destination wire bytes never become an ingress identifier.
The existing ownership filter still decides whether that source can withdraw
the held route. The writer restores the original manifest and body index and
releases the temporary copy on every exit.
<!-- source: internal/component/bgp/reactor/forward_provenance_withdraw.go -- projectFwdWithdrawals, bindWithdrawalChunk -->
<!-- test: internal/component/bgp/reactor/rfc7607_egress_provenance_review_test.go TestRFC7607ExportASZeroWithdrawsHeldForwardedPath -->

Unknown ordinary withdrawals look up outgoing identifiers without minting new
mappings. A withdrawal whose ingress path has no source mapping leaves both
rewriters under the reserved identifier 0 (`fwdPathIDUnassigned`), which the
allocator never issues. It therefore never equals an announcement's identifier
in the same UPDATE, so the splitters' RFC 4271 Section 4.3 dedup, which compares
outgoing identifiers, and the provenance mirror, which compares received ones,
agree on what the output carries. Such a withdrawal is never dropped before the
splitter: the final writer resolves it through the recipient's index below, and
a forwarded withdrawal still carrying 0 after that lookup was never advertised
to this recipient, so the writer drops it before it can stage a mover or touch
a released receipt (`adjOutWrite.allow`, RFC 7911 Section 5). A local or API
route may still carry an explicit identifier 0; the reservation covers only
the identifiers ze generates for forwarded paths.
<!-- source: internal/component/bgp/reactor/forward_path_id.go -- fwdPathIDUnassigned, mintLocked, lookupPath -->
<!-- test: internal/component/bgp/reactor/forward_provenance_ownership_test.go TestRSWithdrawalOwnershipUnknownPairBesideAnnouncement -->
<!-- test: internal/component/bgp/reactor/forward_provenance_ownership_test.go TestRSWithdrawalOwnershipEvictedPairBesideAnnouncement -->

A retained replay can assign a path's first outgoing identifier after
a live withdrawal was materialized but before the replay fence releases it.
Final admission resolves that withdrawal through a derived ingress-identity
index of the recipient's actual advertisements, not through the cache allocator.
It patches only the session-private wire buffer and still checks the source and
received path that own the resolved slot. Reannouncements use that same index,
so cache eviction cannot give an already-advertised ingress path a second
outgoing identifier. A new source-owned announcement whose proposed ID collides
with another recipient owner gets a distinct reserved ID; direct local/API
writes keep their explicit identifiers and ownership semantics.

The index changes only with recorded slot installation, ownership replacement,
deletion and session clear. Resolving an unknown withdrawal in this index uses
bounded map lookups; it neither scans the route table nor creates an allocator
mapping. Every new-path proposal holds a temporary ID
reservation through both filtering passes, even if it does not collide with an
existing recipient slot. This prevents a later path in the same UPDATE from
allocating an earlier proposal's ID after source-cache eviction and allocator
wrap. The bindings are bounded scratch for one UPDATE; recording or refusing
the write releases their temporary reservations. This applies to peer-up
replay and export-final restoration; a retained path need not have been exported
before either replay. Ownership filtering precedes PATHS-LIMIT admission; only
the final normalized surviving body changes the recipient inventory.
The table is an ordered buffered frontier under `writeMu`, not a separately
published successfully-sent cache. Flush success commits it; any write/flush
failure clears it and seals that exact Session before another send can enter.
Sent callbacks preserve their existing timing after buffered acceptance, not
after successful flush or TCP delivery. They remain asynchronous projection
events, not committed ownership proof. Receipt-fenced cold replay and recovery
must not treat an old callback alone as authority on a replacement session.
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- adjRIBOut, adjOutPath, setOwner, releasePath, clearRoutes -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeRawUpdateBody, flushWrites -->

Raw UPDATE injection shares this final export admission: an absent EBGP export
policy cannot create an advertisement, even with a raw send grant. Rejection
projects only explicit withdrawals and EOR, never synthesizes withdrawals from
denied raw announcements. The existing raw ownership preflight refuses an
opaque projection before emission; it does not add a second parsing pass.
Complete non-UPDATE control packets remain independent of export policy, but
uncertain framing (including a trailing UPDATE) requires an accepting final.
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateBody, SendRawMessage, rawControlPacket -->
<!-- source: internal/component/bgp/reactor/forward_provenance.go -- prepareFwdProvenance, writePath -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- beginAdjOut, bindSourcePath, filter, record, release -->
<!-- source: internal/component/bgp/reactor/forward_path_id.go -- reserve, retain, release -->
<!-- test: internal/component/bgp/reactor/policy_reconcile_test.go TestPolicyFinalReplayCannotReviveWithdrawnAddPath, TestPolicyFinalReplayWithdrawalSurvivesGapEviction -->
<!-- test: internal/component/bgp/reactor/policy_replay_identity_test.go TestRecipientAddPathIdentitySurvivesCacheEviction, TestRecipientAddPathCollisionPreservesLocalOwner, TestRecipientAddPathCombinedCollisionReservesStagedIDs, TestRecipientAddPathLocalReplacementRemovesBinding, TestRecipientAddPathReservationsEndWithSession, TestRecipientAddPathCollisionReservationReleasedOnRefusal -->

Withdrawal and recovery fixtures MUST first advertise the affected paths through
the real Session writer with source identity and negotiated framing. A synthetic
RIB lookup response alone does not establish a recipient owner. The regression
fixtures retain that setup on the same Session, then check only the subsequent
wire output; they do not populate `adjOut` directly or relax its admission guards.
<!-- source: internal/component/bgp/reactor/session_ownership_writer_test.go -- ownershipWriterForward -->
<!-- source: internal/component/bgp/reactor/relay_recovery_test.go -- recoveryAdvertiseFailed -->

The unknown-ADD-PATH withdrawal regression also sends one 200-identifier UPDATE
through the real cached-forwarding writer. It retains that UPDATE until after
the writer fence and zero-mapping assertion, so allocation followed by cache
eviction cannot satisfy the bound. The same wire history rejects every unknown
withdrawal. This is an implementation bound, not a separate RFC uniqueness claim.
<!-- test: internal/component/bgp/reactor/forward_provenance_ownership_test.go TestRSWithdrawalOwnershipUnknownPathIDsDoNotAllocate -->

Delayed-worker fixtures bind their gate to the observed destination's worker
key. Native RS forwarding fans out to other workers too; pausing whichever one
runs first does not establish that the recipient's operation is still queued.
The source-generation regression checks the held operation's source, received
generation and message receipt before restarting its source. It then checks the
order on the wire: the old withdrawal comes before the fresh route, never after it.
<!-- test: internal/component/bgp/reactor/forward_withdrawal_ownership_test.go TestRSWithdrawalOwnershipSourceGeneration -->

The unknown-identifier regression isolates its allocator as well as its source
Peer: registered IDs can overlap literal IDs used by other fixtures, so a
dedicated address alone does not isolate state. Both the measured source's
framed and unframed mapping sets must start and finish empty, with no withdrawal
on the recipient wire. Another source supplies the writer-fence announcement.
Cleanup stops forwarding, clears recipient slots and cached history, releases
source mappings, and checks for leaked reservations before restoring the saved
allocator. Repeated package runs therefore preserve the zero-state assertion
without deleting another fixture's evidence.
<!-- test: internal/component/bgp/reactor/forward_provenance_ownership_test.go TestRSWithdrawalOwnershipUnknownPathIDsDoNotAllocate -->

A source-bound operation discarded without output still advances the existing
causal write sequence. Otherwise a recovery that selected source C could survive
C's filtered withdrawal merely because another source currently owned the
destination. Cold recovery must re-snapshot and drain received-event application
before selecting again; this counter is not a sent-message or delivery metric.

Source-DOWN recovery is a cold selecting-RIB operation, not a second steady-state
forwarding model. Its replacement uses the existing retained candidate and
ordinary egress rail. A departure owes each key the departed source owns
through its ended session to the destination's recovery worker. Before querying
the RIB, the worker snapshots the destination's owed keys, then captures each
source's accepted receive-message cut. It waits for publication into plugin queues before
requiring successful application from the RIB owner. Scalar accepted/completed
IDs bridge the fast-forward-before-delivery gap; cold waits broadcast to every
waiter and are tied to the exact delivery worker, without a hot dispatch lock.
Source identity, generation, worker, and accepted receive cut fence the lookup,
including external IPC.

All selected paths and post-policy sections share one final writer admission
and completion. The writer decides each owed key under `writeMu` against its
record, epoch and movers and those causal receipts; a key whose question
changed is left owed or owed again with the lost source excluded, never
dropped, and unrelated output cancels no decision. The destination's session owns that
work, not the departure command: the command answers with a warning when a client is
behind its replay fence or reads slowly, and the worker decides the keys later
([a departure and a client that cannot take it yet](../plugin/rib-storage-design.md#reflector-optional-replay-reads-and-current-replay-obligations)).
Hard ownership or writer failures retire the affected destination session
instead of leaving stale advertisements installed. Sent callbacks stay
asynchronous. See [sent recovery ordering](../plugin/rib-storage-design.md#source-down-replacement-and-sent-ordering).
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- recoverNLRIBatch, joinDeparture, oweDeparture, recoveryAdmission.admit -->

FlowSpec uses the same gate with a full native NLRI key rather than a CIDR
prefix. Its selecting RIB publishes per-path generation and authorization after
checking the associated unicast table; a missing provider is ineligible. The
partitioner splits SAFI 133/134 NLRIs, preserves permitted siblings and turns
infeasible paths into MP_UNREACH.

The live forward of a received UPDATE carries no FlowSpec rule, announced or
withdrawn: the partitioner keeps the rules only for a stored-route relay. The
RIB judges each received generation from its own copy of the UPDATE event, so
the live forward may already have asked before it judged, and it publishes a ValidationChange for every new
generation, every removal and every later verdict change. That event is what
exports the rule, once. Forwarding it live as well sent each rule twice, and
when the live forward asked before the RIB had judged the generation its copy
was a withdrawal, so a rule the RIB then accepted flapped on the wire. A
forwarder that relays FlowSpec therefore replays on ValidationChange, as the
route server and the reflector do. Unicast siblings in the same UPDATE still
leave on the live forward.
<!-- source: internal/component/bgp/reactor/forward_validation.go -- flowSpecSection -->

When optional receive validation is disabled,
non-FlowSpec sections pass through unchanged, including explicit unicast
withdrawals in a mixed UPDATE. Mandatory FlowSpec authorization supplies no
unicast eligibility verdict.

The key retains native framing with the shortest length encoding, so a rule
advertised with either RFC 8955 length form has one eligibility and withdrawal
identity. ADD-PATH remains a separate field and a VPN Route Distinguisher remains
part of the key.

Because the authorization lookup is synchronous, FlowSpec configuration requires
an internal `bgp-rib` process. An explicitly external RIB is rejected even when
it receives all UPDATE and state events; event delivery alone cannot provide
that lookup.

For FlowSpec changes, route-server workers fetch the current path attributes
directly from the selecting RIB instead of using the CIDR-only `replay path`
command. The reflector queues the same recovery work on the
[validation lane](../plugin/rib-storage-design.md#reflector-optional-replay-reads-and-current-replay-obligations)
of each client.
Both use `RelayStoredRoute`, including its normal reflection and egress policy
checks. The reconstruction retains FlowSpec's required empty next-hop field.
If the route server's optional receive-store replay is unavailable on peer-up,
it replays the authoritative RIB's feasible FlowSpec paths before sending EOR.
<!-- source: internal/component/bgp/plugins/rib/rib_flowspec_validation.go -- flowSpecEligible, flowSpecPath -->
<!-- source: internal/component/bgp/plugins/rr/validation.go -- startValidation, relayValidationRule -->

## A slow export filter

One reactor-wide lock (`aigpState.dispatch`) puts the cached forwards, elections,
selected routes and AIGP metric replays of all sources in one order. Its holder
runs the export filters of each destination, and a forked filter has 5 seconds to
answer each question.

| Work | While one export filter keeps its answer |
|------|------------------------------------------|
| Receiving from any other neighbor | Goes on. It does not take the lock |
| The end of any session | The session leaves Established at once. It does not take the lock |
| The reconnect of a client whose own election waits for the lock | Waits. The end of its session joins the recovery worker that runs the election (`joinRecovery`), so the client connects again only after that election got the lock |
| Each other cached forward, election, selected route and metric replay, whatever its source and destination | Waits for the lock |
| Receiving from a neighbor whose delivery channel is full (256 UPDATEs), because its forwards wait | Waits for room in the channel |
| Receiving from a source on the route-server fast path, when the filter is one of that source's destinations | Waits. The fast path runs export filters on the source's read goroutine and does not take the lock |

So the limit that remains is a delay of forwards: one slow filter holds back what Ze
sends to every client on these paths.

A received UPDATE or a session end can therefore remove an AIGP route while a replay
of that route is in its export filter. The replay is queued after the removal, and
the destination's worker drops it, because it asks again whether the route is still
retained before it writes. The UPDATE that removed the route is forwarded under the
lock, so it is queued behind the replay. A write that is flushed after the removal
records no recipient for a later metric change.

A source can also end, and its receipt go, while its route waits in the export filter
of an ADD-PATH client, or while a replay pass waits there for another route. Ze then
raises no event and counts no refusal, because the end of a session is no defect. A
receipt missing for a source or a route that is still current is reported as before
(`doctor-bgp-forward-path-origin`, `doctor-bgp-aigp-original-source`). Any other origin
failure is reported too, whether the source ended or not.

The route is not announced to the ADD-PATH client, and nothing retries it for ever:

| Forward that lost its source | What happens |
|------------------------------|--------------|
| A received UPDATE | It settles as a withdrawal (`errForwardWithdrawn`). The client's worker withdraws an earlier version that the client holds |
| An AIGP metric replay | It settles in the same way. The client's worker drops it and releases its claim on the record |
| An election for a client with a PATHS-LIMIT | It answers `errForwardNoSource`. The prefix stays owed and the RIB is asked again, because its answer can lack the next route. The source is left out once its end is judged, so the rounds end, and the client keeps its session (`queuePathsLimitElection`) |
| A refresh | It answers `errForwardNoSource`, so the client's route is left alone. `bgp-rib` offers it again only until the end of the source settles its row |

An export policy can also exclude some routes of the UPDATE. Their withdrawals then
have no origin either. The end of the source takes those routes back, so the client is
not reset. With a source that is still current, that failure resets the client.
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- test: internal/component/bgp/reactor/slow_filter_receive_test.go TestForwardOvertakenInTheFilterSparesTheClient, TestForwardOvertakenTellsAnEndFromADefect -->
<!-- source: internal/component/bgp/reactor/forward_path_origin.go -- forwardOvertaken -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- joinRecovery -->
<!-- test: internal/component/bgp/reactor/slow_filter_receive_test.go TestAIGPReplayPassAfterItsSourceEndsIsSilent, TestPathOriginLostInTheFilterIsSilent -->
<!-- source: internal/component/bgp/reactor/aigp_readvertise.go -- aigpState, invalidateAIGPReceived, forgetAIGPPeer, currentAIGPAdvertisement, commitAIGPWrites -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- forwardUpdateCore -->
<!-- source: internal/component/bgp/reactor/reactor_api_selected.go -- stageSelected -->
<!-- source: internal/component/bgp/reactor/delivery.go -- deliveryChannelCapacity -->
<!-- test: internal/component/bgp/reactor/slow_filter_receive_test.go TestSlowExportFilterHoldsNoOtherNeighbor, TestAIGPRemovalWhileReplayIsInPolicy, TestAIGPRemovalWhileForwardIsInPolicy, TestAIGPRemovalDuringFlushRecordsNoRecipient -->

## How long a Path Identifier lives

Both forwarding rails use one source-path allocator (`forward_path_id.go`).
The recipient's recorded source-path index is authoritative once an identifier
has reached that session, including after a source mapping was evicted.

The key mirrors the key the SOURCE uses to name a path. A source that negotiated
no ADD-PATH names a path by its prefix and frames no identifier, so ze holds one
identifier for that source's whole session and gives every prefix of it the same
one. A source that negotiated ADD-PATH names a path by (prefix, identifier), so
ze holds one entry per pair.

A locally assigned number may equal the received number: RFC 7911 Section 2
makes assignment a local matter, not a requirement for numerical inequality.
The allocator issues from 1 and skips 0 on every wrap: 0 is reserved as the
placeholder of an unknown withdrawal. A received identifier 0 stays an
ordinary value that names a path, and it is never the placeholder.
The split-forwarding ownership test sends identical received identifiers for
the same prefixes from two sources and checks that each corresponding pair
leaves under distinct identifiers. This catches relaying received identifiers
without depending on the allocator's counter or earlier tests.
<!-- test: internal/component/bgp/reactor/rfc7911_forward_body_test.go TestForwardSplitSameContextKeepsRawSplit -->

Native families are walked with their registered NLRI splitters on both raw and
cross-context forwarding paths. The framing is preserved while the leading
ADD-PATH identifier is replaced. Identity comes from each family's registered
route-key function, so changes to non-key label fields or FlowSpec length
encoding keep the identifier. Long native keys are retained in full.

Only the second kind of source mapping is freed before the peer is removed.
The recent-update cache releases it when evicting the UPDATE that withdrew the
path (`recent_cache.go` `evictLocked`), not at the end of either forwarding rail:
one UPDATE reaches both the reactor fast path and the plugin's cached fallback.

Source mappings, recorded recipient slots and temporary writer reservations
hold counted references in the allocator's existing used-ID table. Evicting a
source mapping does not free an ID still advertised by a recipient, even when
the safety valve evicts an entry with outstanding forwarding retains. Recipient
deletion and session clear release the advertisement's reference. This also
reserves explicit local/API identifiers against allocator wrap. Every staged
proposal's reservation is released after the write records its surviving slots,
or after refusal; only recorded slots keep an additional reference.

The free has two exceptions. A path retained by the validation provider keeps
its identifier while ineligible, so recovery can replace its earlier
advertisement. An UPDATE that withdraws and announces the same pair also keeps
the identifier because the destination still holds the path. RFC 7606 Section 5.1
forbids a conforming sender to write both fields,
so the announced section is empty for every ordinary withdraw and the exception
costs nothing. When it is not empty, the section is keyed once
(`fwdAnnouncedPaths`) rather than walked once per withdrawn NLRI: both counts
come from one peer's message, and the product of the two is what the peer would
otherwise choose.
<!-- source: internal/component/bgp/reactor/forward_path_id.go -- fwdReleaseSection, fwdAnnouncedPaths -->
<!-- source: internal/component/bgp/reactor/recent_cache.go -- evictLocked, Delete -->

The walk runs BEFORE the entry's buffer goes back to the pool, because it reads
slices into that buffer (`docs/architecture/memory/lifetime-contracts.md`).

With receive validation enabled, eviction also checks whether the path remains
pending or stored in Adj-RIB-In. A retained ineligible path keeps its identifier
for recovery, and an obsolete withdrawal cannot free its replacement's identity.
Source mappings are keyed by both the registry SourceID and the original stable
PeerOwner: two configured peers sharing an address can share a SourceID, but
cannot share mappings or remove each other's entries. The raw builder, context
converter and AIGP producer receive the original source facts separately from
policy-modified bytes. Direct local/API advertisements keep their existing
session identifier domain; they acquire no fabricated physical connection.

Each current mapping holds one latest original physical connection and ingress
message ID. Allocation and reuse update that stamp under the identifier lock;
an older retained replay may reuse the number but cannot regress the stamp.
A replay's new cache ID is never used as its received generation. Reconnect of
the same logical peer/path keeps its number. An old withdrawal cannot release
a mapping already reused by a newer connection or received generation. A newer
withdrawal may retire an obsolete mapping only after the mapping's original
connection no longer owns it in validation.

Presence can call a gate in another process. The identifier table installs one
transient compare-release claim, unlocks, asks about the mapping's captured
original connection, then locks and compares that exact claim before deletion.
Every allocation/reuse invalidates the claim, even for the same original
generation; removal and remint cannot inherit it. No global identifier lock is
held across a validation callback or RPC, and no completed claim/history remains.
Unknown original receipt provenance refuses identifier work with a bounded
`doctor-bgp-forward-path-origin` event and a recovery command. It never borrows
a current Session or reconstructs ownership from an address.

The receipt of a session goes soon after its end, and a withdrawal can stay in the
recent-update cache for longer. Its eviction then frees the identifiers all the same,
and raises no event (`releaseFwdPathOrigin`). The connection is no longer known, so
the message ID alone decides: the mapping goes when its latest message is not above
that of the withdrawal, and stays when a later session announced the path again.
Message 0 names no generation, so a mapping of an unversioned replay stays, and a
withdrawal without a message frees nothing. The validation question is the same as
above. A receipt that is missing while its session is up is still reported.
<!-- source: internal/component/bgp/reactor/forward_path_origin.go -- releaseFwdPathOrigin, releasedBy -->
<!-- test: internal/component/bgp/reactor/path_id_release_ended_source_test.go TestWithdrawalEvictedAfterItsSourceEnded, TestEndedWithdrawalComparesMessagesAlone -->
<!-- source: internal/component/bgp/reactor/forward_path_origin.go -- newFwdPathOrigin, withOrigin, releasedBy -->
<!-- source: internal/component/bgp/reactor/forward_path_origin_diagnostic.go -- reportForwardPathOriginFailure -->
<!-- test: internal/component/bgp/reactor/forward_path_mapping_connection_test.go TestForwardPathMappingRetainedCacheEvictionKeepsFreshConnection -->
<!-- test: internal/component/bgp/reactor/forward_path_mapping_connection_test.go TestForwardPathMappingPresenceQueryCannotReleaseConcurrentReuse -->
<!-- test: internal/component/bgp/reactor/forward_path_mapping_connection_test.go TestForwardPathMappingNewWithdrawalQueriesMappedOriginal -->
<!-- source: internal/component/bgp/reactor/forward_path_id.go -- releasePath -->
<!-- source: internal/component/bgp/reactor/forward_validation.go -- validationRetainsPath -->

## Request-owned batch writes

`AnnounceNLRIBatch` and `WithdrawNLRIBatch` carry their caller's context through
grouped, partial-deduplication, stale-route and split-message sends. Waiting for
the session writer is cancellable; a cancelled waiter cannot emit its UPDATE
after another writer releases the session.

After acquiring the writer, the request owns the socket deadline through the
write and flush. Cancellation interrupts a blocked flush. If it interrupts a
write, or leaves a frame staged, the socket is closed because a partially
emitted BGP frame cannot safely be resumed by a later request. An UPDATE refused
before any octet was staged leaves the connection open. Cancelling only a waiter
leaves the active writer's socket untouched. Cleanup joins the cancellation
callback before releasing write ownership, so an old request cannot expire a
later writer.

The end of a source's session is not a cancellation of the writes that carry its
routes. The stream being written belongs to the destination, and cutting it
would reset a healthy peer because another one departed. The announcements of an
UPDATE not yet begun are refused, and an UPDATE already begun finishes within the session's write budget
(30 seconds by default). Ze records the route as sent before it writes it, so
the source's departure then withdraws it. The writer checks the source once more
while it holds the lock of that record, so no route is recorded after the
departure has read it. Revoking the sending process's lease (process stop,
removal of the source peer, a withdrawn grant) still interrupts the write,
because that cleanup joins every write before it returns.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- beginAdjOut, forwardedSourceEnded -->
<!-- test: internal/component/bgp/reactor/relay_bound_source_end_test.go TestSourceEndBeforeTheRouteIsRecordedRefusesIt -->
<!-- source: internal/component/bgp/reactor/relay_bound.go -- flushContext, current -->
<!-- test: internal/component/bgp/reactor/relay_bound_source_end_test.go TestSourceEndKeepsTheClientBeingWritten -->
<!-- source: internal/component/bgp/reactor/session_write.go -- sendUpdateCounted, requestWriteDeadline -->
<!-- source: internal/component/bgp/reactor/session_write_mutex.go -- LockContext -->

## Configured native next-hop self

A native `PluginRoute` retains explicit `NextHopSelf` intent until initial sync.
Both grouped and ungrouped builders resolve it from the connected session's
actual local endpoint, independently of the peer's default forwarding next-hop
mode. An unavailable endpoint prevents that route from being sent; it does not
substitute a configured address or another next hop. Self intent is part of the
grouping key, so a self route cannot borrow an explicit route's attributes.
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- sendPluginRoutesVia, pluginRouteGroupKey -->
<!-- source: internal/component/bgp/reactor/peer_static_routes.go -- toPluginParams -->

## Forwarded routes and next-hop self

RFC 4271 Section 5.1.3: "A BGP speaker MUST be able to support the disabling
advertisement of third party NEXT_HOP attributes in order to handle imperfectly
bridged media." A peer's export-chain `next-hop:self` (or `policy { statement }`
`set { next-hop self; }`) is that disabling for the routes Ze forwards. Both
forward rails, the general one and the route-server fast path,
rewrite the next hop to the address the peer reaches Ze on: the local endpoint
of the established session's TCP connection. That is the address the announce
rail sends for a `next-hop self` route, so the rails agree. It is also the only
answer under `connection > local > ip auto`, which configures no local address.
The configured local address is read only when the session holds no endpoint,
and the socket is bound to it, so the two never differ.

When no address of Ze exists for the destination, the announcement is withheld
from it and a warning names the peer: "withholding route: next-hop self is
configured and the session has no local address". The received third-party
next hop is never sent in its place. The destination is sent a withdrawal
instead, as under every withhold gate (below).

On a session that runs over an IPv6 link-local address, the connected endpoint
is link-local, and `next-hop self` writes it alone: the 16-octet Link-Local-only
Next Hop of draft-ietf-idr-linklocal-capability Section 3. The forward rails
send that form only where the announce rail would: the session negotiated the
Link-Local Next Hop capability (code 77), and for IPv4 NLRI RFC 8950 Extended
Next Hop Encoding as well. Both rails ask the one predicate the announce rail
asks. On any other session the announcement is withheld, the destination is
sent a withdrawal instead, and a warning names the peer: "withholding route:
its next hop is link-local-only and this peer did not negotiate the Link-Local
Next Hop capability".

The speaker's own Link-Local address is appended behind a next-hop-self Global
address (RFC 2545 Section 3, draft-ietf-idr-linklocal-capability Section 4)
against the Global address the rewrite chose, so under `local ip auto` the
connected endpoint qualifies exactly as a configured local address does.

The second address of the 32-octet form is the Link-Local of the next hop
(RFC 2545 Section 3). A speaker-owned Global receives the configured speaker
Link-Local when the common-subnet condition holds. Another router's Global
receives that router's Link-Local from the captured neighbor table under the
same condition. If the table cannot identify a usable Link-Local, Ze sends
the Global alone and warns. The speaker's own Link-Local never substitutes
for another router's.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- egressLinkLocal -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- linkScope.linkLocalNextHop, linkScope.thirdPartyLinkLocal -->

The draft's Section 4 also names the internal peer's own address, but no rail
sends that route. RFC 4271 Section 5.1.3 withholds an originated route whose
NEXT_HOP is the peer's address, and the relayed rail withholds it too.
The draft's second condition is therefore a `{not-applicable}` row,
`DRAFT-IETF-IDR-LINKLOCAL-CAPABILITY-4-15`.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- egressNextHopIsPeerOwn, originatedNextHopIsPeerOwn -->

A relayed route's egress next-hop decision comes from the destination peer's
export filter chain rather than a separate session leaf (`session { next-hop }`
is removed). Operators write built-in `next-hop:self`, `next-hop:unchanged`, or
`next-hop:auto` directly in `filter { export { filters [ ... ]; } }`, or use
`policy { statement <name> { rule <name> { set { next-hop self | unchanged | auto | <ipv4/ipv6>; } action ...; } } }`
for conditional rules; when no unconditional built-in `next-hop:*` is present,
config loading appends `next-hop:auto` at the tail of the export chain without
marking the policy configured.

Under `next-hop:auto`, a relayed route uses the same self address as explicit
`next-hop:self` toward an ordinary eBGP peer, on single-hop and multihop
sessions. The connected local endpoint takes precedence over the configured
local address. If neither supplies a usable address, the announcement becomes
a withdrawal; existing withdrawals in the same UPDATE still pass. `next-hop:auto`
preserves the received next hop toward iBGP peers and route-server clients,
subject to the wire-form checks below. Explicit `next-hop:unchanged`,
`next-hop:self`, and explicit IPv4 or global IPv6 addresses in `policy { statement }`
retain their configured behavior, with last-write-wins folding for explicit
steps and fill-if-unset semantics for auto-appended trailing `next-hop:auto`.

`peerForwardFacts` (`precomputeNextHop`) still precomputes the destination's
zero-allocation self, RD-framed, and link-local wire buffers once per session
snapshot, and retains a static fast path on both relay rails when the export
chain resolves to a static peer-wide next-hop mode (`auto`, `self`, or
`unchanged`) with no conditional filters. When conditional or modifying filters
run, both relay paths materialize the export chain's folded
`policychain.NextHopIntent` using those precomputed self buffers (for `self` or
ordinary-eBGP `auto`) or the explicit IPv4/global-IPv6 address through
`attribute.MPNextHopProfile`, then run the post-policy RFC 2545/4271 scope and
withholding gates below.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- precomputeNextHop -->
<!-- source: internal/component/bgp/policychain/nexthop.go -- NextHopIntent, foldNextHopIntent -->

The `bgp-nexthop-auto-ebgp-frr` interop scenario omits any explicit next-hop
member on the ordinary eBGP recipient, exercising auto-appended `next-hop:auto`.
FRR must select the forwarded route with Ze's connected address as its
accessible next hop. Separate `next-hop:unchanged` eBGP and default iBGP
recipients must retain the source's next hop.
<!-- source: internal/le/interoplab/bgp/check_nexthop_auto_ebgp.go -- checkNextHopAutoEBGP, requireNextHopAutoFRR -->

A relayed route under `next-hop:unchanged`, or under a preserving `next-hop:auto`
destination, keeps its effective next hop only if its wire form is usable.
For a 32-octet pair (or a 48-octet VPN-IPv6 pair), the first address must be
IPv6 global unicast and the second must be
IPv6 link-local unicast, apart from the canonical VPN exception below.
Link-local, IPv4-mapped, loopback, unspecified and multicast first addresses
cannot supply the ordinary pair's global slot. A global, unspecified,
multicast or IPv4-mapped second address is also invalid. Either invalid slot
causes a native withdrawal. Capability 77 does not legalize such a pair.
The trimming boundary leaves an invalid pair intact for the shared withholding
gate; it cannot silently turn it into a valid single-address form.

For a valid plain pair, one locally connected prefix must contain both the
recipient and the effective global address (RFC 2545 Section 3). Separate
memberships in S's A and B prefixes do not establish a common subnet for all
three entities. If no such prefix exists, the link-local half is dropped and the
global goes alone, length 16. A VPN-IPv6 pair answers RFC 4659 Section
3.2.1.1's condition instead, which names only the peer: the pair is kept when
the speaker shares a connected subnet with the recipient, wherever the global
is, and is otherwise cut to its 24-octet RD+global half
(`linkLocalConditionFor`). Next-hop-self construction uses the same
per-family predicate. A filter-written field is judged after the rewrite,
including `auto` and `unchanged`: a valid speaker-owned global, 16 octets or
24 with the RD, receives the configured speaker Link-Local when its family's
predicate permits it. The new pair is
copied into the existing operation accumulator; trimming an existing pair
aliases its global half. Both forward rails preserve cached input and do not
rerun policy. The source peer's prefix cannot substitute for the effective
next-hop address.

The immutable session snapshot retains the recipient address and connected
prefixes. The per-UPDATE check scans that bounded slice without allocating or
reading the kernel. RFC 2545 Section 2 defines directly connected routes by a
common subnet prefix; this check adds no ND, probing or liveness requirement.
Real-topology fixtures independently establish who owns the advertised pair.
A 16-octet global naming another router on that prefix receives that
router's own Link-Local from the neighbor table the snapshot read
(`linkScope.thirdPartyLinkLocal`), never the speaker's; with no usable entry
the field stays 16 octets and a rate-limited warning names the next hop.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopScope -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- linkLocalConditionFor, linkScope.holdsCommonSubnet -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedPairSubnetConditions -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedPairSecondAddressValidated -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedPairFirstAddressValidated -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545EffectivePairPolicyAndMixedSibling -->
<!-- test: internal/component/bgp/reactor/rfc2545_joint_subnet_test.go TestRFC2545JointSubnetWriter -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_owned_policy_test.go TestRFC2545ForwardPolicyOwnGlobalJointSubnet -->
<!-- test: internal/component/bgp/reactor/rfc2545_third_party_link_local_test.go TestRFC2545ThirdPartyLinkLocalForward -->

These checks judge the effective pair after policy. A valid replacement of
obsolete malformed input is announced; a malformed replacement of valid input
is withdrawn. When legacy and MP announcements share the received UPDATE, a
refused MP pair does not withdraw an independently valid legacy sibling.

The global-unicast requirement also applies to a single IPv6 global next hop.
The effective next-hop encoding, not the NLRI AFI, decides its address family:
4/12-octet fields carry IPv4, while 16/24/32/48-octet fields carry IPv6.
Loopback, unspecified and multicast addresses in an IPv6 encoding cause a
native withdrawal even toward an on-link destination. A single sixteen-octet
IPv4-mapped field remains valid for IPv6 unicast, multicast and labeled NLRI
(RFC 8950 Section 1); a mapped-plus-link-local pair remains invalid. Native IPv4
next hops remain outside that IPv6 check, including an IPv4 next hop for
IPv6 SR Policy NLRI (RFC 9830 Section 2.1). Unmapping an address for identity
comparison does not change its recorded wire family; an effective MP policy
replacement updates both facts before admission.
An MP rewrite is effective only when the source carries MP_REACH: the writer
cannot create its NLRI from a next-hop operation alone. Configured IPv4 modes
record both legacy and MP operations, but the unused MP operation does not
impose IPv6 admission rules on a legacy-only route.

Every final next-hop gate merges replacements by field: a legacy rewrite
retains an untouched MP next hop, and an MP rewrite retains an untouched legacy
next hop. An MP operation without a source MP_REACH cannot identify an emitted
address; a legacy attribute without classic NLRI likewise governs no announced
route. Before scope normalization trims a selected pair, either slot naming
the recipient keeps the complete pair for the peer-own withdrawal gate;
transport zones do not change wire-address identity. A usable configured
replacement supersedes recipient-owned received bytes before this decision.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- effectiveNextHop, applyEgressNextHopScope -->
<!-- test: internal/component/bgp/reactor/next_hop_effective_fields_test.go TestEffectiveNextHopFields, TestEffectiveNextHopScopePeerOwn -->

FlowSpec family processing clears the outgoing next-hop field or keeps a
permitted single redirect target. The later common-subnet scope pass leaves
that decision intact. It does not read ignored or invalid input again or replace
an empty field with part of an invalid pair.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyNextHopFamily, applyEgressNextHopScope -->
<!-- test: internal/component/bgp/reactor/next_hop_scope_flowspec_test.go TestNextHopScopePreservesFlowSpecFamilyDecision -->

The classifier reads complete fields through the actual family's shared profile.
It records IPv6 wire identity before unmapping addresses for comparison.
For forwarding families, the last nonempty MP Set is selected before width
admission. If that Set has an unsupported width, the materializer and final
gate retain the received field, rather than an earlier decodable replacement.
An empty Set leaves the preceding selection intact. Scope normalization makes
the same selection before it applies the family's common-subnet condition.
It decodes the complete field through that profile and trims a pair by borrowing
its raw first address unit, preserving received RDs and generic fallback framing.
When a single gains a link-local address, the first unit stays byte-identical;
the profile writes only the added address and its RD. Ordinary session writes
share this decision through `normalizeOrdinaryNextHop`.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- nextHopAddr, modsNextHop, effectiveNextHop -->
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- mpReachNextHopHandler -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopScope -->
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- normalizeOrdinaryNextHop -->
<!-- source: internal/core/bgp/attribute/mpnexthop.go -- NextHopProfile.DecodeNextHopField, NextHopProfile.NextHopLen, NextHopProfile.WriteNextHops, NextHopProfile.AdmitsNextHopOctets -->
<!-- test: internal/component/bgp/reactor/next_hop_last_set_materializer_test.go TestEffectiveNextHopLastSetMatchesMaterializer -->

Classic NLRI presence is retained separately from the received NEXT_HOP
attribute. A raw export-policy result can carry classic NLRI without that
attribute, and a configured IPv4 rewrite can insert it. The final gate judges
that replacement even when the same result carries a zero-next-hop FlowSpec
sibling. An MP-only result still has no classic forwarding address when the
materializer inserts an unused NEXT_HOP attribute.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- payloadNextHop, effectiveNextHop -->
<!-- test: internal/component/bgp/reactor/next_hop_classic_presence_test.go TestEffectiveNextHopClassicPresence, TestNextHopClassicPolicyRepairRecovery, TestNextHopClassicPolicyUsefulRepair -->

For a configured IPv4 self or explicit rewrite, `applyEgressNextHopIntent` /
`applyNextHopWireForBase` obtains the
native candidate's width from the family's profile: four octets for a plain
field, twelve when each address has an RD. A known length table that excludes
that width requests the mapped IPv6 form; an empty table adds no width
restriction. The profile's default mapping rule also applies. Plain BGP-LS
therefore keeps native IPv4, LS-VPN and VPN-IPv4 use RD plus native IPv4, and
VPN-IPv6 uses RD plus mapped IPv4. Admission and the delta writer consume that
same selected operation, borrowed from the immutable facts snapshot.
IPv6 SR Policy permits native IPv4 independently of its NLRI AFI;
IPv6-unicast NLRI retains its IPv6 encoding. Received or policy-written mapped
fields keep their existing family admission checks.
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopIntent -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyNextHopWireForBase -->
<!-- source: internal/component/bgp/reactor/filter_delta_handlers.go -- familyAdmitsNextHopOctets -->
<!-- test: internal/component/bgp/reactor/next_hop_auto_bgpls_test.go TestNextHopAutoBGPLSNativeIPv4 -->

RD framing comes from `NextHopProfile.RDPerAddress`, independently of the
link-local scope condition. LS-VPN selects its cached 48-octet pair only when
the RFC 2545 joint-subnet decision selected the second address. VPN-IPv6 keeps
its separate RFC 4659 peer-only decision. Both reuse the shared profile writer
at snapshot construction; the forwarding path only selects an existing view.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- applyNextHopWireForBase, rdIPv6NextHop, precomputeVPNNextHop -->
<!-- test: internal/component/bgp/reactor/ls72_forward_framing_test.go TestNextHopAutoLSVPNFraming -->

The mixed AIGP socket regression uses a genuine IPv6 self address for MP and an
export rewrite to a local IPv4 interface for legacy NLRI. Both remain local
next-hop changes, so initial forwarding and metric replay retain their distinct
received-distance accumulation.
`attribute.ValidNextHopLens` returns shared read-only length tables, so this
per-destination family choice does not allocate or depend on compiler inlining.

RFC 4659 Section 3.2.1.1 explicitly permits one VPN-IPv6 exception: the exact
48-octet zero-RD plus unspecified
Global, followed by zero-RD plus a valid Link-Local, when both established
session endpoints use link-local IPv6 and the destination is on-link. Both
forward rails retain that complete pair rather than trimming or withdrawing it.
The session's captured local endpoint decides this, not a configured local
address that disagrees with the connection. A single unspecified address,
multicast, invalid second address or nonzero next-hop RD does not qualify.
Capability 77's Link-Local-only form is a separate case.
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedUnusableGlobalRefused -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestRFC2545ReceivedSingleGlobalAddressValidated -->
<!-- test: internal/component/bgp/reactor/rfc2545_forward_subnet_test.go TestSRPolicyNextHopWireFamily -->
<!-- test: internal/component/bgp/reactor/rfc4659_link_local_peering_test.go TestRFC4659LinkLocalPeeringPreservesUnspecifiedGlobalPair -->

When the received next hop is the plain 16-octet Link-Local-only form,
there is no Global to keep. Towards a destination more than one hop away the
route is withheld, under any next-hop mode that leaves the received next
hop in place, and a warning names the peer: "withholding route: its next hop is
link-local-only and this peer is more than one IP hop away". Section 4: "If,
after completing these procedures, there are no IPv6 next hop addresses included
in the next hop, the BGP route MUST not be advertised to its peer. Instead,
treat-as-withdraw (Section 2 of [RFC7606]) is used." A directly attached
destination that negotiated the Link-Local Next Hop Capability (capability 77)
receives the Link-Local-only next hop unchanged. One that did not is withheld
the route and sent its withdrawal, whether this speaker wrote the next hop or
relayed the received one: RFC 2545 Section 3 puts the Global address in the
field, and the draft's Section 3 calls a Link-Local-only Next Hop "received
without the Link-Local Next Hop Capability having been negotiated" "not
conformant with [RFC2545]". An export-chain next-hop rewrite
(`next-hop:self`, a `policy { statement }` rule, or `next-hop:auto` toward an
ordinary eBGP peer) replaces the address before the question is asked. The
resulting address must still pass the destination's next-hop checks.
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- precomputeNextHop -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- egressNextHopLinkLocalOnlyOffLink -->

Capability 77 does not permit a standalone Link-Local in a 24-octet
RD-framed field. That field has no usable Global address and is refused even
on a directly attached, capability-enabled session. The shared field
validator enforces this before a checked plugin builder or ordinary session
writer emits it; both forwarding rails classify the complete wire form before
granting the plain 16-octet exception. VPN128 retains its separately declared
native and mapped IPv4 forms and qualified unspecified-Global pair.
<!-- source: internal/component/bgp/message/update_build.go -- ValidateMPNextHop -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- nextHopValue.linkLocalOnly, egressNextHopWithheld -->
<!-- test: internal/component/bgp/plugins/nlri/ls/next_hop_standalone_admission_test.go TestLSStandaloneLinkLocalFieldAdmission, TestLSStandaloneLinkLocalPluginBuilder -->
<!-- test: internal/component/bgp/reactor/ls_standalone_ordinary_test.go TestLSStandaloneLinkLocalOrdinaryWriter -->
<!-- test: internal/component/bgp/reactor/vpn_standalone_ordinary_test.go TestVPNStandaloneLinkLocalOrdinaryWriter, TestVPNStandaloneLinkLocalFieldAdmission -->

## Withheld routes are withdrawn

Every egress gate that refuses a destination an announcement sends it the
withdrawal of every route the UPDATE names instead: RFC 1997 well-known
communities, RFC 7947 control communities, a genuine egress policy reject, and
the next-hop gates (next-hop self with no local address, a next hop that is the
peer's own address, a reflected Link-Local-only next hop off the advertiser's
segment, a Link-Local-only next hop towards a multihop peer, RFC 8950 without
Extended Next Hop, a Link-Local-only next hop without capability 77, or an
unusable unspecified or multicast IPv6 Global, excluding the RFC 4659
link-local-peering exception above). The
destination may hold the previous generation of the route. The final writer
therefore admits each synthesized withdrawal only while its route is still
owned by that received source path in the destination's `adjOut`. It refuses
it when another source or a local advertisement replaced that owner, and when
the destination holds no record of the route: RFC 4271 Section 3.1 withdraws "a
previously advertised route", so a route refused before it was ever advertised
to a destination sends that destination nothing, as FRR and BIRD do. FRR's
`bgp_adj_out_unset_subgroup` (`bgpd/bgp_updgrp_adv.c`, commit `cd39d029`) sends a
withdrawal only for an adj-out entry that carries an advertisement:
`adj = adj_lookup(dest, subgrp, addpath_tx_id); if (adj != NULL) { ... if (adj->attr && withdraw) {`.
BIRD's `rt_notify_basic` (`nest/rt-table.c`) drops an old route the channel never
exported before deciding: on the 2.x line (`v2.19.0-4-g02d082a7`)
`if (old && !bmap_test(&c->export_map, old->id)) old = NULL; if (!new && !old) return;`,
and on the BIRD 3 line (`v3.2`) an old route in `export_rejected_map` is
"Treat old rejected as never seen." `old = NULL;`, then `if (!np && !old)` returns
as an "idempotent withdraw (filtered on export)". Original withdrawn siblings remain
received withdrawals and require a matching owner.

On a live forward and on a replay, a filter step that could not run is a drop,
not a reject. For a route that an election offers it is the refusal of that
route: the election tries the next route and then withdraws
(`docs/architecture/update-building.md`, "Shared ownership admission").

After such a drop, export policy decides about the announced routes only, so the withdrawals that UPDATE carries are
still sent. The announced routes are neither sent nor withdrawn: the peer keeps
whatever version of them it holds, and the caller is told of the drop. The
failure counts the announced routes only. A live forward is not sent again when
the filter recovers. A stored-route replay is: `bgp-rr` and `bgp-rs` keep the
failed replay as owed and retry it.

The offer of a refresh gets the same drop under a name of its own, whichever rail
judged it: `failure-cause` 3, with the filter in the text. A plan of a transactional
refresh is then no denial, and nothing is prepared. When one command offers several
routes, one that no filter judged fails the whole UPDATE, also beside a route that the
policy rejects. The routes of the command's other UPDATEs are still offered. Ze waits for such a filter once in
the refresh of one family (`docs/architecture/update-building.md`, "Shared ownership
admission").
<!-- source: internal/component/bgp/reactor/origin_intake.go -- AnnounceNLRIBatchResult -->
<!-- source: internal/component/bgp/types/replay_filters.go -- ReplayFilters.Settle -->
<!-- test: internal/component/bgp/reactor/refresh_filter_unanswered_test.go TestForwardReplayPlanIsNotDeniedByMissingAnswer, TestRefreshAnnouncesLongLivedRoute -->
<!-- test: internal/component/bgp/reactor/group_unanswered_test.go TestUnansweredPrefixWithdrawsNothing, TestUnansweredGroupFailsTheUpdate -->

A refresh never leaves a denied route to an election, because the peer drops at the EoRR
what did not come again. The withdrawal is written at once, whichever command asked for
the refresh, and its sent event (`policy-withdrawn`) tells `bgp-rib` that the route is
gone. That holds for a stale route that a filter of the stale rail rejects or withdraws,
for one whose new form cannot be sent, and for the routes that policy takes out of an
UPDATE it accepts. Outside a refresh, a stale route that such a filter rejects is held
back and nothing is written.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- denyExpected, policyRemovalItem -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- withdrawDeniedStale, sendBatchUpdatePreFiltered -->
<!-- test: internal/component/bgp/reactor/refresh_stale_rails_test.go TestPlainResendWritesStaleRouteAtOnce, TestRemovalOfPartlyDeniedResendIsWrittenAtOnce -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- failedFilterUnits -->
<!-- source: internal/component/bgp/plugins/rr/replay_retry.go -- replayDebt -->
<!-- test: internal/component/bgp/reactor/forward_refused_election_test.go TestFailedExportFilterCountsAnnouncedOnly -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- fwdCarried.of -->
<!-- test: internal/component/bgp/reactor/forward_refused_outcome_test.go TestFailedExportPolicyStillSendsCarriedWithdrawals -->

An UPDATE that passed every gate and then cannot be built for the destination is
withdrawn the same way, on both rails. That covers an UPDATE too large for the
peer's maximum message size after splitting (RFC 8654 Section 4: "if the NLRI was
previously advertised to that peer, it must be withdrawn from service"), a policy
rebuild that fails, an AS_PATH that cannot be resolved, attributes that cannot be
normalized, a family that cannot be re-encoded and a source identity that cannot
be recorded. The refusal keeps its own reason in the counts: only a size error
counts as an UPDATE that does not fit. The log line's `outcome` says that any
earlier version the peer holds is withdrawn, because Ze does not know at that
point whether the peer holds one.
An AS_PATH that a filter's raw answer leaves malformed is refused on both rails, toward
an internal peer too (RFC 7606 Section 7.2).
RFC 8654 Section 4 also asks a speaker to try first to shorten the message, by
removing the attributes RFC 7606 lets it discard. Ze does not try: it withdraws
the route at once.
The withdrawal is converted from the UPDATE before the rebuild, so refused
destinations share it. If its MP_REACH_NLRI and MP_UNREACH_NLRI name two families,
the general rail withdraws each field in its own message; the route-server rail
judges each field again, or hands the destination to the general rail when an
export chain ran. The pass that judges the UPDATE again counts and logs the
refusal, so one refusal is reported once. A recovery election that ranks the same
route again refuses it again, and that second refusal is counted too.
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSectionResult -->
<!-- source: internal/component/bgp/reactor/filter_ordered.go -- egressStepResult -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateGated -->
<!-- test: internal/component/bgp/reactor/export_rewrite_unbuilt_test.go TestUnbuiltExportChangeRefusesTheCommand -->
<!-- test: internal/component/bgp/reactor/forward_policy_aspath_test.go TestForwardPolicyBadASPathWithdrawsTheHeldRoute -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- fwdBodyResult.reportedLater -->
<!-- test: internal/component/bgp/reactor/forward_refused_callers_test.go TestForwardUnrecordedPathWithdraws -->
<!-- test: internal/component/bgp/reactor/forward_held_split_test.go TestForwardRefusalKeepsHeldSplitBuffer -->
<!-- test: internal/component/bgp/reactor/forward_refused_election_test.go TestForwardTwoFamilyRefusalCountedOnce -->

The general rail reports such an UPDATE to its caller as `errForwardWithdrawn`:
the route was not announced, and any earlier version is withdrawn. It is no
policy suppression, and nothing is owed a retry, because the same UPDATE would
be refused again. If another destination of the same UPDATE was sent nothing at
all, the caller gets that drop instead, which is owed a retry. A destination that
received its message makes the forward a success.

| Caller | On `errForwardWithdrawn` |
|--------|--------------------------|
| Stored-route relay (`bgp-rr`, `bgp-rs`, `bgp-adj-rib-in`) | Counts the route as settled and answers success, so no replay is owed. The step that refused the route logged the warning |
| Batch forward | Leaves it out of the errors it returns |
| Single forward | Returns it |
| Selected route | Writes the staged withdrawal and answers suppressed |
| Recovery election | Releases the staged withdrawal and tries the next candidate |
| PATHS-LIMIT election | Releases the staged withdrawal and plans the election again without that candidate, so a held path it outranked keeps its slot |
| AIGP re-advertisement | Leaves the claim with the queued withdrawal |
| Replay plan | Captures the withdrawal and marks the plan denied. A plan that captured nothing answers a drop, or a suppression when policy refused every route, never a success |
<!-- source: internal/component/bgp/reactor/replay_transition.go -- replayForwardPlan.capture -->
<!-- test: internal/component/bgp/reactor/forward_refused_callers_test.go TestSelectedRefusedRouteWithdrawsHeldVersion, TestAIGPRefusedReadvertisementKeepsClaim, TestReplayPlanCapturesRefusal -->

When the stored-route relay cannot rebuild a route from its record, it sends
nothing for the routes of that run, any version the peer holds stays, and the
caller gets the error. No decision excluded the route from the peer: Ze could not
read its own record, and a withdrawal built from that record could name another
route. The live forward of the source's current UPDATE has already announced or
withdrawn the route.
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- relayRoutesToPeers, buildRelayUpdateWithScratch -->

The sections of a split UPDATE are all sent, whatever one of them reports, and
the caller gets the answer at the end. An UPDATE is a success when one of its
sections was announced, even if another one was refused. Where the UPDATE was
partitioned for AIGP, a section that only withdraws does not count as announced;
without that partition, a carried withdrawal that was sent makes the UPDATE a
success. A section that was dropped is still owed its retry. The route-server rail returns no error.
<!-- source: internal/component/bgp/reactor/forward_result.go -- forwardResult.tallied, finishSections -->
<!-- source: internal/component/bgp/reactor/session_paths_limit_elect.go -- queuePathsLimitElection -->
<!-- test: internal/component/bgp/reactor/forward_refused_election_test.go TestForwardRefusedSectionBesideAnnouncedSection, TestPathsLimitRefusedSurvivorKeepsHeldPaths, TestRecoveryRefusedSurvivorYieldsToNext -->
<!-- source: internal/component/bgp/reactor/forward_result.go -- errForwardWithdrawn, forwardTally.outcome, mergeSection -->
<!-- source: internal/component/bgp/reactor/reactor_api_relay.go -- relayRoutesToPeers -->
<!-- test: internal/component/bgp/reactor/forward_refused_outcome_test.go TestForwardTallyOutcome, TestForwardSectionErrorsKeepTheRetry, TestForwardRefusedBesideDroppedDestination, TestRelayCountsRefusedRouteAsSettled -->
<!-- source: internal/component/bgp/reactor/forward_body.go -- buildFwdBody, fwdBodyResult.refuse, fwdBodyResult.refuseSplit -->
<!-- test: internal/component/bgp/reactor/rfc8654_refused_update_withdrawn_test.go TestRFC8654RefusedUpdateWithdrawsTheRoute, TestRFC8654RefusedUpdateNeverSentStaysSilent, TestRebuildOverflowWithdrawsTheRoute -->
<!-- test: internal/component/bgp/reactor/forward_refused_paths_test.go TestForwardRefusedAcrossContexts, TestForwardRefusedTwoFamiliesWithdrawsBoth, TestForwardSplitRefusalNamesItsCause -->

An announcement that needs a Path Identifier needs the original source facts the
identifier is generated under. Only a family that carries identifiers on that
session needs them. When they are missing, a forwarded route is withdrawn the
same way: the final writer finds the identifier it sent from its own record of
the source path. A refresh, replay, recovery or selected-route write names the
route by the identifier in its body, so there a missing origin still sends
nothing.
<!-- source: internal/component/bgp/reactor/forward_path_origin.go -- fwdBodyPathOrigin, fwdNeedsPathOrigin -->
<!-- test: internal/component/bgp/reactor/forward_refused_paths_test.go TestForwardMissingPathOriginWithdraws -->

A stale (LLGR) re-advertisement that Ze cannot build, or that does not fit the
peer's maximum message size, is also a withdrawal of the version the peer holds,
which would otherwise stay without the LLGR_STALE community. It is fenced by the
batch's sent receipt, so a newer route stays, and a batch without a receipt sends
nothing. A failure of the session or a change of the export policy withdraws
nothing: it says nothing about the route.

A refused route does not stop its batch. The routes behind it are still
re-advertised, and the caller gets the first refusal and a count of the others.
Three failures do stop the batch, because the next route would meet them too: a
session that failed, an export policy that keeps changing until the retries run
out, and a filter that cannot answer. The caller gets that error too. A refresh goes on
past the last one, because it waits only once for a filter that hangs, and some of its
routes can need no plugin's filter.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- staleStopsBatch -->
<!-- test: internal/component/bgp/reactor/refresh_stale_rails_test.go TestStaleResendGoesOnPastUnansweredRoute -->

A transactional refresh treats a route Ze originates that it cannot build, or
that does not fit, as a route export policy denied. The offer answers a denied
plan with the withdrawal as its candidate, the commit writes it, and the refresh
goes on to the next route, so its EoRR is still sent (RFC 7313 Section 4). A
pending restore names a route the peer does not hold, so it is denied and writes
nothing. A stale replay whose next hop is the peer's own address is denied in the
same way. A filter that cannot answer, a lost session and a cancelled context stay
errors. The refusal is counted and logged once per offer.
<!-- source: internal/component/bgp/reactor/replay_transition.go -- handleReplayOffer, settleReplayRefusal, replayRouteRefused, finishRenewPrepare -->
<!-- test: internal/component/bgp/reactor/origin_refused_test.go TestRefusedTransactionalRefreshWithdrawsAndGoesOn, TestRefusedTransactionalRestoreWritesNothing, TestStaleBatchRefusalsStaySmall -->
<!-- source: internal/component/bgp/reactor/replay_transition.go -- evaluateOriginatedUpdatePlan -->
<!-- test: internal/component/bgp/reactor/origin_refused_rails_test.go TestStaleReplayToItsOwnNextHopIsDenied -->

A route Ze originates follows the same rule: a command, a queued command, a
configured route, a named commit and an item of the forward worker. When its new
version cannot be built, does not fit, or has no usable next hop, the version the
peer holds is withdrawn and the refusal is still the caller's answer. A next hop
that is the peer's own address is refused too (RFC 4271 Section 5.1.3). The
withdrawal names the route by its NLRI alone, and by its Path Identifier on an
ADD-PATH session, so attributes that do not fit cannot stop it. A reload that
meets a configured static route Ze can no longer send withdraws it too.

A command that names no next hop at all, for a family that needs one, is refused
before any peer is tried. It withdraws nothing: the peer keeps the version it
holds.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- writeDirectAnnounceNLRIBatchWithFallback, announceNextHopMissing -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- reconcileStaticRouteList -->

By default a command goes through the RIB, which selects the route and asks the
engine to send it. There the final writer retires the version the peer holds,
goes on with the rest of the batch, and answers outcome `refused` with its cause.
The RIB does not offer the refused route again on that session. It elects between
the origins that are left, removes the refused one, and gives the caller the
refusal. When no caller waits, as at a session start or a refresh, the RIB keeps
the refused origin, and does not elect it before the next session or a change of
export policy.

A command that goes to the peer directly withdraws only what its own origin sent:

| Case | What the peer is sent |
|------|-----------------------|
| The peer holds no version of the route | Nothing |
| A received route, one the RIB selected, a configured one, or one of another participant or the operator holds the prefix | Nothing: that route stays |
| The refused origin had displaced a route of another participant, the RIB or the configuration that still stands | That route again, or the withdrawal when it cannot be sent |
| One UPDATE split in several messages, some of them sent | A withdrawal of the routes that were not sent, or of all of them when Ze cannot tell. The final writer spares a route recorded after the refused announcement began |
| The operator repeats the refused command | Nothing: the route is gone. A version that fits is announced again |

The refused version ends the one Ze recorded for that participant, and is not
recorded itself. No later refresh, session or choice between participants sends
either one.

Export policy can also deny a new version of a route. The version that the same
origin sent before is then excluded from the peer's Adj-RIB-Out, and RFC 4271
Section 9.1.3 has it withdrawn. Ze settles it as it settles a refusal: the same
held routes are spared, what the denied origin had displaced is given back, and a
peer that holds no version is sent nothing. The same holds for a part of an
UPDATE that policy denies, and for a policy that answers "withdraw". Two things
differ from a refusal. The command succeeds, because policy answered it. The
denied version stays recorded for its participant, because a later policy can
accept it. A filter that fails to answer denies nothing: the route is not sent,
and the version the peer holds stays. A filter that answered, and whose change to an
originated route cannot be built, is not such a failure: the route is refused, the
version the peer holds is withdrawn, and a refresh goes on and sends its EoRR. A
replay command that names no sent receipt
does not say which version it repeats, so a denial of it withdraws nothing, also
when the policy answers "withdraw".

One rule says which participant's route may take the prefix after a version was
denied or refused. The record cannot tell which version the peer holds, because a
newer one can itself have been denied. So Ze offers the recorded routes in turn,
the newest first, each older than the one before. The writer writes nothing for a
route the peer already holds. When no participant's route can be sent, Ze gives the
RIB's or the configured route back, or withdraws the version the peer holds. Each
rail follows that rule: a command, the queue drain, the refresh, the session-up
replay, the policy reload, the withdrawal and the end of a participant, and the
readvertise worker for a slot it found empty. What becomes of the
offer of an older version decides what follows:

| Outcome of the offer | What follows |
|----------------------|--------------|
| Sent, or the peer holds it already | Nothing: the slot is settled |
| It waits in the peer's queue, or for the next session | Nothing now: the drain settles it, or the next session replays the record |
| Another kind of origin, or a newer participant's route, took the slot since | Nothing: that route stays, and the version offered is marked, as below |
| An older participant's route took the slot since | The version is offered once more, under a limit read then. Another turn follows only when yet another route was sent in between |
| Denied, refused, or its next hop is the peer | The next older version is offered |
| A filter did not answer for it | The next older version is offered, because the peer can hold the version that was withheld first |

Each recorded version carries a mark when the peer was not sent it at its last offer,
or has lost it since. The mark is cleared before an offer and set from its outcome. A
command that writes directly records its version just before the write, without a mark,
and settles it from what the write did. A denied version is marked, and a refused one
leaves the record. A version that was not written, because the session failed or the
command ran out of time, gives its place back to the one that its participant had
announced before. A queued version is recorded when it is queued, and the drain clears its
mark just before it sends it. A
route that is withdrawn because it was denied or refused under its receipt is marked
by the final writer, before any other rail can read the record. A newer version
without the mark holds the slot or is on its way to the peer, so nothing is owed for
an older one that is withheld. A version for which a filter did not answer is marked
when the peer holds no route for the prefix. When the final decision of the export
policy becomes a reject, the peer loses each participant's route, so each recorded
version is marked, and a later accept offers it again. The record of a kept route stays
through that reject: nobody withdrew the route.

One gap is known. A version that is recorded before its write counts as on its way. When
another participant's older version is denied during that write, nothing is owed for it,
and when the command then runs out of time, nothing settles the older one either. The peer
can keep the route that the denied version was to replace. The window is one write.

The settlement of a route that the peer cannot be sent does not end with the command
that announced or withdrew it. It has a time limit of its own, because no later write
takes back the older version that the peer can hold. The same holds when a participant
withdraws its route: its record is gone before the withdrawal is written.

Two origins can announce one route with the same bytes. The second announcement writes
nothing, and the slot is recorded as the second one's when a command sent it, with one
exception. A participant that repeats the route of an operator's command leaves the slot
the operator's, so that the end of the participant leaves the route with the peer. The
participant's version does take that slot when it is offered in the place of an operator's
new version that was denied or refused. A configured route and a named commit's leave the
slot of a direct route as it is.
<!-- source: internal/component/bgp/reactor/origin_announced.go -- recordAnnounced, passOverVersion, restoreUnsent, clearQueuedMarks, repeatsOperator -->
<!-- source: internal/component/bgp/reactor/origin_behind.go -- directOriginTable.markPeer, noteTaken, settleContext, withPolicyWithdrawal -->
<!-- source: internal/component/bgp/reactor/policy_reload.go -- reconcileExportFinalKinds -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- adjOutWrite.allow -->
<!-- test: internal/component/bgp/reactor/origin_announced_test.go TestReview4ParticipantLeavesTheOperatorsSlot, TestReview4ParticipantTakesOverADeniedOperatorRoute, TestReview4VersionIsRecordedBeforeItsWrite, TestReview4UnsentVersionGivesTheRecordBack, TestReview4DrainClearsTheMark, TestReview4TakenSlotIsSettledFromTheRecord, TestReview4LastRouteLeavesAfterTheCommand -->
<!-- test: internal/component/bgp/reactor/withheld_review_test.go TestReview4FinalRejectThenAccept, TestReview4UnansweredAtSessionUp, TestReview4SettlementOutlivesTheCommand, TestReview4IdenticalRouteTakesTheSlot -->

When a policy reload denies the route that a peer holds, the route is withdrawn
first, and the readvertise worker then gives back what it had displaced. The denied
route of a participant is marked, as above. The next change of export policy offers it to the
peer again, and an accepted one takes the slot from the route that was given back.
The reload also offers each configured route again. It writes nothing to a slot that
a route sent to the peer directly holds, because that route had replaced the
configured one. It does take the slot of a route the RIB selected: the RIB offers its
own route again afterwards, and where the new policy denies that one, the configured
route is the one that stays.
When one UPDATE carries a denied route and one that cannot be sent, each is settled
as what it is.
<!-- source: internal/component/bgp/reactor/denied_withdrawn.go -- settleDenied, withheldFrom, denialReplaces, denialGivesBack, withdrawDenied, withheldRoutes.refused -->
<!-- source: internal/component/bgp/reactor/origin_direct.go -- offerWithheldOrigins, directOriginContribution -->
<!-- source: internal/component/bgp/reactor/origin_behind.go -- offerBehind, offerVersion, directOriginTable.behind, directOriginTable.markHeld -->
<!-- test: internal/component/bgp/reactor/withheld_walk_test.go TestEachRailSendsTheNextRouteThatMayGo, TestLostRouteIsOfferedBeforeTheWorkerRuns, TestNewerQueuedVersionOwnsTheSlot, TestEndedOfferKeepsTheMarks -->
<!-- source: internal/component/bgp/reactor/refused_give_back.go -- giveBackParticipant -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- adjOutWrite.reconcilesConfigured -->
<!-- test: internal/component/bgp/reactor/denied_withdrawn_test.go TestDeniedCommandWithdrawsItsVersion, TestDeniedCommandGivesThePrefixBack, TestDeniedCommandSparesTheNewerParticipant, TestFailedFilterKeepsTheVersion, TestDeniedPartOfAStaticGroup, TestDeniedSendAnnounceWithdrawsItsVersion, TestDeniedQueuedRouteKeepsItsRecord -->
<!-- test: internal/component/bgp/reactor/withheld_owner_test.go TestPolicyReloadDenialGivesThePrefixBack, TestAcceptingPolicyRestoresTheDeniedRoute, TestDeniedNewestDoesNotShieldAnOldVersion, TestDenialPassesOverEachDeniedParticipant, TestUpdateWithDeniedAndRefusedRoute, TestWithdrawVerdictOnAReplayWithoutReceipt, TestDeniedPathLeavesTheOtherPath -->

When a participant ends, its route is withdrawn, or replaced by the route of another
participant that the peer may have. A participant's own withdrawal does the same, and
its answer counts the route as withdrawn when no other participant's could be sent.
Where an operator's or a configured route has taken the slot since the participant
announced, its end removes only the record and the peer keeps that route. The
withdrawal, the route of the other participant and the configured route that is given
back each carry the rule to the final writer, because the slot can change hands while
they wait. The rule reads the kind of origin in the slot and not when it was sent: a
route of the ended participant can itself be written late, and must still go. A slot
that does not name its origin is withdrawn: a participant's route that was sent in
place of the RIB's rail is recorded so.

A participant's own withdrawal reads the slot by time and not by kind, while the queue is
open. When another participant announces the prefix too, its route takes the slot from any
route that was sent before the withdrawal, also from one that the operator announced after
the participant. The end of the participant spares that route.

The end of a participant can find the peer's queue closed and full, so that no withdrawal
and no other route can wait behind what the participant had queued. Its queued
announcements of the prefix are then retired, and the drain drops them. When the peer
holds a route of the prefix already, the route of another participant is written at once,
past the queue, or the held one is withdrawn, under the same rule. A route that the drain
was writing at that moment is replaced or withdrawn by the drain. The queued announcements
are also retired when the configured route is given back, because no withdrawal is queued
then.
<!-- source: internal/component/bgp/reactor/origin_direct.go -- endDirectOriginOwner, endPastQueue, withdrawDirectOrigin, withdrawDirectWithOwnership, replacedOnWire, replacedParticipant, endedParticipantSlots -->
<!-- source: internal/component/bgp/reactor/origin_behind.go -- replaceDirectOrigin, replacePastQueue, withdrawReplaced -->
<!-- source: internal/component/bgp/reactor/queued_refused.go -- retireQueuedVersions, replaceRetired -->
<!-- test: internal/component/bgp/reactor/origin_announced_test.go TestReview4ExitWithAFullQueue, TestReview4DrainSettlesARouteTakenBack -->
<!-- test: internal/component/bgp/reactor/withheld_walk_test.go TestSurvivorSparesTheSlotsNewOwner, TestExitDoesNotGiveBackOverAnotherOwner, TestWithdrawalReportsWhatThePeerLost -->
<!-- source: internal/component/bgp/reactor/origin_refused.go -- sparesSlotOf -->
<!-- test: internal/component/bgp/reactor/withheld_rails_test.go TestParticipantExitSparesTheSlotsNewOwner, TestParticipantExitWithdrawsAFallbackRoute -->

A command that is queued while the session starts is refused later, in the drain.
The drain then settles it as the direct rail does: it asks the rule above, gives a
displaced route back, and removes the refused version from the participant's record.
A recorded version that was offered again and waited in the queue stays recorded when
it is refused there, and is marked. A slot that another kind of origin has taken since
is left alone.
An operator's queued route that is denied or refused gives way to the participants'
versions in the same order. Where the peer may have none of those, the operator's older
route is withdrawn.
A route of the same command that was already sent keeps its record and its slot.
<!-- test: internal/component/bgp/reactor/withheld_review_test.go TestReview4QueuedOperatorRouteGivesWay -->
<!-- source: internal/component/bgp/reactor/queued_refused.go -- sendQueuedUnit, settleQueuedRoutes -->
<!-- test: internal/component/bgp/reactor/withheld_owner_test.go TestPartlySentQueuedUnitKeepsWhatWasSent -->

A policy can deny most of a full table to a peer. The configured route of a denied
one is found through an index that is built once for each set of static routes, and
no withdrawal is built outside the command rail for a slot that holds nothing.
<!-- source: internal/component/bgp/reactor/static_route_index.go -- staticIndex, staticRouteIndex.find -->
<!-- test: internal/component/bgp/reactor/withheld_owner_test.go TestStaticIndexFollowsTheConfiguredSet, TestPolicyRewriteIsToldWithoutAllocation -->

A refresh or a new session that cannot send a recorded route, or whose export
policy denies it, keeps the record, because the next hop can become usable again
and the policy can change. It takes nothing from another kind of origin that holds
the prefix, except that a participant's route takes the slot of a configured one.
When one UPDATE of several routes is refused, the final writer names the routes that
did not leave. A refresh sends each of those alone, and settles the ones that fail
again. A group of configured routes does not send them again: it records the routes
that left, and goes on with the next message. The refresh sends the route of the newest
participant behind the refused one, then of the next, until one can be sent. When
none can, it gives the displaced route back as above, or withdraws the prefix.
Each refresh of a `rib from disable` peer sends the route that stands in for the
refused or denied one again, whether it is a participant's or a configured one: a peer
removes what is not sent between BoRR and EoRR (RFC 7313 Section 4).

An export filter that fails during such a refresh decides nothing about its route,
and the peer still holds that route. Ze then sends no EoRR, because the peer would
drop the route there. The refresh answers an error that names the filter to repair,
and the next refresh of the family that the filter answers sends both markers. A
filter that can never judge a held route holds the EoRR back at each refresh. That is
accepted, because the marker would make the peer drop a route that nothing denied.

Configured routes of one group share their attributes, so the length of its prefix
alone decides whether a route fits in a message. A route that does not fit is counted
and reported, and the other routes of the group are still sent.

A route that export policy gives an AS_PATH which an RFC forbids Ze to send, such as
one with AS zero (RFC 7607 Section 2), is settled as a denied one.
<!-- source: internal/component/bgp/reactor/reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- errRefreshUnanswered, sendStaticRoutesGroupedWithNextHops -->
<!-- source: internal/component/bgp/reactor/denied_withdrawn.go -- noteRefused, noteUnanswered, noteForbidden -->
<!-- test: internal/component/bgp/reactor/withheld_rails_test.go TestUnansweredRefreshStaysOpen, TestRefreshRepeatsOnlyWhatDidNotLeave, TestRefusedPartOfAStaticGroup, TestStaticGroupGoesOnPastARouteThatDoesNotFit, TestRefusedPartOfAUnitSparesAHeldRoute, TestASZeroFromPolicySparesAnotherOrigin, TestDefaultRouteSharesItsSlotWhateverItsIdentifier -->
<!-- source: internal/component/bgp/reactor/origin_direct.go -- sendDirectOriginEntries, settleWithheldEntries -->
<!-- source: internal/component/bgp/reactor/refused_give_back.go -- refreshGivenBack -->
<!-- test: internal/component/bgp/reactor/refused_review_test.go TestRefusedRecordSendsTheParticipantBehind, TestRefreshKeepsEachRefusedParticipant -->
<!-- test: internal/component/bgp/reactor/rib_slot_refresh_test.go TestRefreshSendsTheConfiguredRouteBehindARefusedOne -->
<!-- test: internal/component/bgp/reactor/denied_withdrawn_test.go TestDeniedRefreshKeepsAnotherOwner, TestDeniedRefreshSendsTheOwnerBehind, TestDeniedRefreshSendsTheConfiguredRouteBeforeEoRR, TestRefusedUnitSettlesItsFailedRouteAlone, TestRefreshAsksTheParticipantBehindAConfiguredRoute -->

A route that the operator announced stays the operator's when the RIB replays it on
a new session, so a later refused command still withdraws it. If the replay does
not finish in time, a route replayed after that can lose the mark, and a refused
command then leaves it with the peer.
<!-- source: internal/component/bgp/reactor/origin_refused.go -- recordOrigin -->
<!-- source: internal/component/bgp/reactor/adj_rib_out.go -- dropReplayedOperators -->
<!-- test: internal/component/bgp/reactor/refused_review_test.go TestReplayedOperatorRouteBelongsToTheOperator -->

The forward worker withdraws a refused route while it holds the write lock, so it
cannot ask the RIB for the displaced one there. It notes the slot and wakes the
peer's readvertise worker, which gives the displaced route back: the RIB's, then
that of another participant, then the configured one. The peer is without the
route between the withdrawal and that send. A slot that holds a route again by
then is left alone: the writer looks once more under its lock before it writes a
participant's or a configured route, and holds the RIB's back from a slot that a
direct route holds. The same path serves the withdrawal of a refused named commit,
of a static route that is refused or removed, and of a refused route that was
itself being given back. When the worker offers a participant's route and that is
refused too, the route stays recorded and is marked, and the next one is offered.

Every route that is given back carries a limit to the writer: it may take only a slot
whose route was sent before the hand-back was decided. For the end of a participant
the limit is the kind of origin, as above. A participant's route that is given back
while the peer's queue is closed keeps the
limit in the queue, so the drain does not write it over a route sent before it. When a
change of export policy lets a withheld participant's route be offered again, the offer
leaves alone each slot whose route was sent after the offer began. The peer keeps that
newer route, and the withheld one stays recorded.
<!-- source: internal/component/bgp/reactor/origin_direct.go -- slotLimit, directResend, offerWithheldOrigins, sendDirectOriginEntriesWithin -->
<!-- source: internal/component/bgp/reactor/peer_queued_announce.go -- queueAnnounceBatch -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- allow -->
<!-- test: internal/component/bgp/reactor/withheld_rails_test.go TestPolicyOfferLeavesARouteSentSince, TestQueuedHandBackLeavesAFilledSlotAlone -->
<!-- test: internal/component/bgp/reactor/withheld_owner_test.go TestSlotLimitStops, TestHandBackLimitIsTheItemsOwn -->

Two displaced routes are not known, so nothing sends them again: a route of the
RIB that a static route or a named commit replaced, and a named commit's route
that any other route replaced.
<!-- test: internal/component/bgp/reactor/refused_review_test.go TestStaticRouteGivesTheParticipantBack, TestRefusedSurvivorDoesNotTakeTheStaticLock -->
<!-- source: internal/component/bgp/reactor/refused_give_back.go -- noteGiveBack, giveBackDisplaced -->
<!-- source: internal/component/bgp/reactor/reactor_readvertise.go -- readvertiseWorker, waitReadvertiseCooldown -->
<!-- test: internal/component/bgp/reactor/refused_give_back_test.go TestForwardWorkerRefusalGivesTheRouteBack, TestForwardWorkerRefusalAsksTheRIB, TestQueuedRefusalGivesTheRouteBack, TestRefreshGivesBackForARecordedRoute, TestWithheldRouteTheRIBDoesNotTakeBackIsWithdrawn -->
<!-- test: internal/component/bgp/reactor/denied_withdrawn_test.go TestHandBackLeavesAFilledSlotAlone -->
<!-- source: internal/component/bgp/reactor/queued_refused.go -- settleQueuedRefusal, settleWithheldRoutes -->
<!-- source: internal/component/bgp/reactor/origin_refused.go -- withdrawRefusedUpdate, withdrawRefusedBatch, settleRefusedOrigins, refuseOwnNextHop, withdrawRefusedLocked, refusalWithdrawalOwner, writeSelectedItems, refusedSelection -->
<!-- source: internal/component/bgp/reactor/selected_origin.go -- selectOrigin -->
<!-- source: internal/component/bgp/plugins/rib/rib_origins.go -- originRefusal, originIntake -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- adjOutWrite.allow -->
<!-- source: internal/component/bgp/reactor/origin_behind.go -- offerBehind -->
<!-- test: internal/component/bgp/reactor/origin_refused_owner_test.go TestRefusedSelectedOriginWithdrawsAndGoesOn, TestRefusedParticipantSparesOtherOrigins, TestRefusedParticipantGivesTheRouteBack, TestRefusedPeerOwnNextHopAnswersTheCaller -->
<!-- test: internal/component/bgp/reactor/origin_refused_rails_test.go TestRefusedBuildRecordsItsOwnCauseForEachPeer, TestRefusedPeerOwnNextHopHandsPrefixBackToRIB -->
<!-- test: internal/component/bgp/plugins/rib/rib_origin_refused_test.go TestRIBOriginRefusedAnswersTheCaller, TestSelectedDispatchRefusedRouteIsSettled -->
<!-- source: internal/component/bgp/reactor/peer_static_wire.go -- withdrawReplacedStatic -->
<!-- test: internal/component/bgp/reactor/origin_refused_test.go TestRefusedCommandWithdrawsHeldVersion, TestRefusedCommandSparesOtherOwners, TestRefusedSplitUnitWithdrawsTheUnsentRoutes, TestRefusedQueuedRouteWithdrawsHeldVersion, TestRefusedWorkerItemWithdrawsHeldVersion, TestRefusedStaticReplacementWithdrawsHeldVersion, TestRefusedCommandEndsTheRecordedVersion -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- withdrawRefusedStale, applyStaleOutcome -->
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendStaleReadvertise, sendStaleForwardWithoutOptedRail, refuseStaleRoute -->
<!-- test: internal/component/bgp/reactor/stale_batch_refused_route_test.go TestStaleBatchContinuesPastRefusedRoute, TestStaleBatchWithoutFilterContinuesPastRefusedRoute, TestStaleBatchStopsOnSharedFailure -->
<!-- test: internal/component/bgp/reactor/stale_refused_withdrawn_test.go TestRefusedStaleReadvertiseWithdraws -->
<!-- test: internal/component/bgp/reactor/filter_atomic_stale_failure_test.go TestAtomicRetirementStaleFailureKeepsRemovals -->

The withdrawal is the RFC 9494 LLGR conversion (`buildWithdrawalPayload`). It
carries the source UPDATE's own Withdrawn Routes and MP_UNREACH_NLRI beside the
converted announcement, in one Withdrawn Routes field and one MP_UNREACH_NLRI,
and it is built once per UPDATE and shared by every refused destination
(`fwdWithdrawal`), so the body is built once too. The body builder sends each
NLRI-bearing field of it in its own message (RFC 7606 Section 5.1).

A mixed UPDATE is partitioned one field at a time for a refused destination in
two cases (`withdrawalBySection`). A next-hop gate judged one field's next hop,
so the other fields' routes are still owed: an
UPDATE carrying IPv4 routes with a NEXT_HOP and IPv6 routes with a
Link-Local-only next hop withdraws the IPv6 routes from a multihop peer and
announces it the IPv4 ones. And a source whose MP_UNREACH_NLRI and MP_REACH_NLRI
name different families cannot merge into one withdrawal (RFC 7606 Section
3(g) refuses a repeated MP_UNREACH_NLRI), so each family is withdrawn in its own
message. Each section meets the gates on its own. The two rails ask the
next-hop gates through one function, so they cannot answer differently.

On the general rail, that partition consumes the actual output judged for the
destination, including a raw export filter's replacement and preceding
in-process edits. The export chain runs once for the original decision, even
when it turns a single-field source into a mixed UPDATE. The bounded
continuation asks the next-hop gates of each output section; it never reruns
policy to recreate that output. Announcement-only AS-path resolution follows
those gates, so a malformed path cannot consume a sibling's withdrawal. Source
identity and the received AIGP baseline remain those of the original UPDATE.
AIGP on a policy-produced mixed output is computed per section, before dispatch.
Intermediate pooled bytes are returned after the split owns its section bytes.
If an edit leaves only one field, the unsplit buffer stays with its item until
rebuild or dispatch releases it. All sections use the same pending-item retain
and dispatch path as an unsplit output.

The route-server retry scans current peers once for source reflection facts and
policy skips, then visits selected destinations directly. Both passes skip an
absent EBGP export policy under RFC 8212 Section 3, using the policy and session
type in the same forwarding snapshot. These destinations return to the cached
path, which applies the same final. Selection accepts only current peer identities
with live facts and costs O(current peers + selected destinations), without a
membership map allocation.
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- egressNextHopWithheld -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- egressNextHopLinkLocalOnlyOffLink -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- buildWithdrawalPayload -->

`buildWithdrawalPayload` returns an explicit error when the payload has an
unreadable or empty layout, needs separate MP family messages, or cannot be
encoded within the supplied buffer and source framing. `fwdWithdrawal.of`
returns that error to its forwarding caller and returns its borrowed buffer.
Both forwarding rails warn with the concrete conversion cause. The failed
conversion dispatches no withdrawal; it remains a drop rather than a
policy suppression that a replay could count as completed. A successful
conversion still returns its actual byte count and adopts the buffer for the
cached update's lifetime.
<!-- source: internal/component/bgp/reactor/forward_build.go -- buildWithdrawalPayload, fwdWithdrawal.of -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- fwdWithdrawal -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- withdrawalBySection -->
<!-- source: internal/component/bgp/reactor/forward_build.go -- fwdWithdrawal -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- applyEgressNextHopScope -->
<!-- source: internal/component/bgp/reactor/peer_forward_facts.go -- precomputeNextHop -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- applyLinkLocalNextHop -->
<!-- source: internal/component/bgp/reactor/link_scope.go -- nextHopOwners.classify -->
<!-- source: internal/component/bgp/reactor/peer.go -- linkLocalOnlyNextHopRefused -->
<!-- source: internal/component/bgp/reactor/forward_next_hop.go -- egressNextHopLinkLocalOnlyRefused -->
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectedLocalAddress -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRS -->

## Marked policy subsets retain source withdrawals

An accepted ATOMIC_AGGREGATE policy subset can remove received keys and keep
other keys useful. The engine computes the original keys absent from
the final output, including original explicit withdrawals the raw answer
omitted. It encodes at most two withdrawal bodies, preserving their source
framing, for admission before the surviving output or EOR. Final judges recompute this
difference against the original input when they change the output.
<!-- source: internal/component/bgp/reactor/filter_atomic_subset.go -- atomicAggregatePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/filter_library.go -- runLibraryChain, runFinalJudges -->

The forwarding queue carries these sections under one destination item. Its
children contain encoded bytes and their individual provenance, with no queue,
cache-completion or recovery ownership of their own. The parent owns the queue
slot, cache retain, completion and write fence. Children add no destination
count, and the parent's release returns every child manifest.
Removal writes cannot create AIGP cost-withholding candidates. A group is
excluded from route superseding and NLRI bucketing because equal surviving
bytes can owe different source removals.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdItem, releaseItem, fwdBatchHandler -->
<!-- source: internal/component/bgp/reactor/forward_bucket.go -- fwdBucketMerge, recoveryPackShape -->

Admission order is not a global wire-completion barrier. For a non-ADD-PATH
destination whose RIB recovery owner receives the source, an admitted source
removal owes an asynchronous election. The kept sibling, an unrelated prefix
or EOR can reach the socket while that key remains owed. The election later
withdraws it or installs an export-permitted replacement. When no recovery
decision is owed, the writer emits the admitted withdrawal before the kept
output as before. It does so too for a held route that is offered again under its
sent receipt ("Withheld routes are withdrawn"). Both paths preserve source and exact-receipt ownership.
<!-- source: internal/component/bgp/reactor/session_ownership.go -- allow, owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor, run, decide -->

Both received forwarding rails stage the accepted retirement before they resolve
or encode the surviving output. The first successful output takes that
same pending slot and its children. If survivor construction fails, the slot
contains the real source withdrawals and the withdrawal of the survivor itself,
whose earlier version the peer can hold. The writer drops that one for a peer that
holds none. The slot retains the normal source, session
and replay fences. It adds no End-of-RIB, queue, completion or cache retain.
Cleanup alone does not count as successful forwarding of the failed survivor.
A native-rail handback relinquishes the staged group to the cached rail.
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->

Recovery does not publish a partially built decision after a hard construction
error. It releases the staged group and returns the error to its worker, which
retires the affected destination session with Cease / Out of Resources.
<!-- source: internal/component/bgp/reactor/relay_recovery.go -- admitRecovery, queueRecoveryOutcome -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- run, retire -->

Removal materialization first projects each legacy or MP section onto the
destination's actual negotiated families. An unnegotiated large native key
therefore cannot fail encoding and suppress a useful negotiated sibling.
Projection preserves an eligible legacy withdrawal sharing that body. A fully
omitted body produces no message. The final writer still checks source and
receipt ownership for every remaining key.
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareFwdPolicyRemovals, projectFwdPolicyRemoval -->
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->

The originated and stale paths carry the same preceding withdrawal bodies
explicitly. Suppressing the main body does not suppress its accepted source
retirements. A stale batch prepares their destination-sized bytes before queue
publication and transfers them only with its first effective chunk. A direct
write admits them under that chunk's existing write lock before it writes the
survivor.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendBatchUpdatePreFiltered, queueBatchBodyPreFiltered -->
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- writePolicyRemovals -->

Exact replay receipts retain their revision checks. An unowned stale batch
(`Stale > 0`, `SentOwnerMessage == 0`) fails closed and emits no withdrawal,
sparing received, selected local, and originated routes alike. A non-stale
unowned local policy removal spares both received routes and RIB-selected local
outputs, withdrawing only a non-selected direct local route. These bodies do not
run the policy chain again, but still receive final ordinary framing and size
admission.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendBatchUpdatePreFiltered, queueBatchBodyPreFiltered, sendStaleReadvertiseUnit -->
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- prepareOriginPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- exportFilterFromFacts -->

The originated writer flushes a nonempty retirement group before it admits
the surviving output. A later route-scoped refusal therefore cannot leave an
immediate withdrawal buffered. A delegated RIB decision remains owed.
On stale normalization or route-scoped split failure, the sender sends only
unconsumed retirements under the same owner and replay fences. It preserves
the original error and joins any cleanup error. Cleanup submits a real withdrawal,
never retries an attempted
transport group and adds no End-of-RIB marker.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- sendBatchUpdatePreFiltered, queueBatchBodyPreFiltered, sendStaleReadvertiseUnit, sendStalePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/forward_policy_removal.go -- writeOriginPolicyRemovals, prepareOriginPolicyRemovals, writePolicyRemovals -->
<!-- source: internal/component/bgp/reactor/egress_inject_filter.go -- exportFilterFromFacts -->
<!-- source: internal/component/bgp/reactor/session_write.go -- writeUpdateGated, SendAnnounce -->
<!-- source: internal/component/bgp/reactor/session_ownership.go -- owesWithdrawal -->
<!-- source: internal/component/bgp/reactor/recovery_owed.go -- recoveryOwedFor -->

## What bucketing excludes, and why

Bucket merge handles an item with exactly one `rawBodies` entry, no parsed
`updates`, and `peerBufIdx == 0`. Those three conditions exclude every
parsed-update path, and every copy-on-modify path whose copy differs per
destination: such bytes must not be merged.

One copy is not excluded, and must not be. The RFC 7911 Path Identifier rewrite
(`fwdRegenerateRawPathIDs`) writes into a pooled copy whose handle travels on
`fwdBodyResult.transcodeBuf` rather than on `peerBufIdx`, so the item still meets
all three conditions. It is correct to merge it, because ze's identifiers are
chosen per ingress path and not per destination: the copy carries the same bytes
for every destination that reads Path Identifiers.

Merging uses pooled scratch buffers and FNV-64a for attribute grouping. A hash
collision is caught by a `bytes.Equal` check against the actual attribute bytes
before any merge happens.

A recovery admission (a route-server or reflector election written by the
destination's recovery worker) stages one UPDATE per owed key. Bucket merge
never packs those sections: it takes only unowned forwards (writer authority
unspecified, no source message ID, no recovery), because the item it emits for
a run is a fresh item carrying only the run head's peer, metadata and source
fields, and an owned item's write depends on more than that (its authority, its
destination session, its AIGP send state). After `admit` decides which keys are
written, `recoveryBucketMerge` packs them by its own rule: adjacent
announcements of one candidate source's same received message, with
byte-identical attributes and the same authority, session and AIGP send state,
join into one raw body within the message size.

Recovery may pack what bucket merge must not, for three reasons. Each packed
section is a full copy of its first member, and a member joins only when every
field its write consults is equal, so nothing the write reads is lost. Each
key's ownership is settled per staged key by the admission after the flush,
never read from the written section. And the packed body is a fresh copy of the
staged pieces, so a re-encoded section (parsed `updates`, read through its wire
fields) or a section whose bytes sit in a pooled per-destination copy gives up
only its NLRI field: the admission's own items keep their buffers until they are
released. The admission belongs to one destination, so every section it packs
was already built for that destination's encoding context.

A withdrawal, an MP-framed body, an ADD-PATH source's section (it carries
provenance) and an AIGP replay stay alone. Each packed section names the staged
items it carries, so a source that ends between `admit` and the write re-owes
every key of that section. Without the pack, an election over the 900 prefixes
of one received UPDATE reached the client as 900 UPDATEs.
<!-- source: internal/component/bgp/reactor/forward_bucket.go -- recoveryBucketMerge -->
<!-- source: internal/component/bgp/reactor/forward_pool.go -- fwdBatchHandler -->

## Design decisions

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| Record the exact count, latest reason and time for each peer and route refusal class. Update these together when a route is refused. Accepted routes incur no work for this record. | Dropping concurrent refusals, reporting a reason with a different refusal's time, or updating refusal state on successful routes | plan/records/ruling-bgp-route-refusal-accounting.md | 2026-12-01 |
| When next-hop self resolves to an IPv6 address for an IPv4 nlri add route, the BGP reactor encodes the route in MP_REACH_NLRI (RFC 8950 form). | Dropping or keeping IPv4-only NLRI encoding when next-hop self resolves to an IPv6 address on an IPv4 unicast route | plan/records/ruling-2026-12-29-handover-decisions.md | 2026-12-29 |

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| When either the source receive context ID or the destination send context ID is zero, `fwdUpdateForDestination` returns the original UPDATE. It skips both AS_PATH width conversion and ADD-PATH reframing, even when the two peers negotiated different encodings. | internal/component/bgp/reactor/peer.go setEncodingContexts, internal/component/bgp/reactor/forward_body.go fwdUpdateForDestination | verified: traced the registration error and the early return before either conversion | 2026-12-01 |
| ForwardUpdate releases the reactor peer-list read lock after selecting permitted destination peers. Independent forwarding calls can then refuse routes for the same peer concurrently. | internal/component/bgp/reactor/reactor_api_forward.go reactorAPIAdapter.ForwardUpdate | verified: the source readiness refusal follows the peer-list unlock | 2026-12-01 |
| When an external plugin restarts, its server removes the family names added for that process. A compiled family already registered at startup is excluded from those additions. Peer decoder validation separately combines native, active plugin and statically registered decoders. | internal/component/plugin/server/restart.go releasePluginRegistrations, internal/component/plugin/server/startup.go removePluginFamilies, internal/core/family/registry.go RegisterFamilyBatch, internal/component/bgp/reactor/reactor.go peerFamilyDecoders | verified: the server unregisters the additions returned by RegisterFamilyBatch, and the reactor includes registry.FamilyMap when checking decoders | 2026-12-01 |

The context registry holds up to 65,535 distinct encodings for the life of the
Ze process. Re-establishing a peer reuses the same registry. Restarting Ze
creates an empty one. Under `ze.service`, run `sudo systemctl restart ze`.
For a manually started daemon, run `ze signal stop` and repeat the original
`ze start` command with the same configuration.
<!-- source: internal/core/bgp/context/registry.go -- ContextRegistry.Register, NewRegistry -->
<!-- source: internal/core/privilege/membership.go -- RestartRemedy -->
