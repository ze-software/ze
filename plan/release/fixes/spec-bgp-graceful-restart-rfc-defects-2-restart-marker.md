# Spec: bgp-graceful-restart-rfc-defects-2-restart-marker

| Field | Value |
|-------|-------|
| Status | blocked |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Ze's own End-of-RIB can leave before the routes it announces as complete. After a restart, a neighbor that kept Ze's old routes then drops them, and traffic is lost until the new ones arrive (RFC 4724 Sections 4, 4.1 and 4.2). |
| RFC gaps | - |
| Depends | `spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding`, closed: this spec changes the hold, the deferral-bound event and the reload rules that it writes. That code landed in a8a273f431 |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-31 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

A child of `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects.md` that owns its
decision D31. "Child 1" is
`plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`. It
keeps D27 (the default bound of 120 seconds) and AC-25 to AC-27 (what a reload and
`shutdown` do to a running hold).

**The rule.** RFC 4724 Section 4 orders the End-of-RIB "once it completes the initial
routing update" (`RFC4724-4-1`), in every session. Section 4.2 orders the same of the
neighbor of a restarted router (`RFC4724-4.2-9`). RFC 4271 Section 3 says what that
update is: "The initial data flow is the portion of the BGP routing table that is
allowed by the export policy, called the Adj-Ribs-Out". After a restart, Section 4.1
puts the route selection before it (`RFC4724-4.1-7`).

**The defect.** Ze's marker follows only what the reactor itself owns: static, default
and configured routes. `bgp-rib`, `bgp-rs` and `bgp-rr` send the rest of the table on
their own, and the marker does not wait for them. After a restart, Ze can even send it
before it selected its routes. A helper removes the routes it kept for Ze when the
marker arrives (`RFC4724-4.2-11`), so it loses routes that Ze sends a moment later. FRR
10.7.1 and BIRD 3.4.1 act on the marker this way, and send their own after the table. The
one possible exception is FRR in restart mode started without `-K`: its marker may leave
before the routes. That is unverified (`docs/architecture/testing/interop.md`, Facts,
2026-12-29). A capture of an FRR start without `-K` settles it.

**The fix.** In every session, Ze's End-of-RIB follows the first routes of `bgp-rib`,
`bgp-rs` and `bgp-rr`. After a deferred start it also follows the route selection. No
route ever waits for a marker.

**More defects on the same path**, fixed here because the fix rests on them:

- The replay fence has a timer of 60 seconds that also runs while a startup hold keeps
  the session. On a longer hold the fence falls with a false warning, and a live
  withdrawal can then overtake the replayed announcement. It is also shorter than the two
  minutes that `bgp-rs` and `bgp-rr` may wait for their sources before the first route.
- `bgp-rib` reports a session as ready before the aggregates of that session left, and
  only when no key is pending at all. While routes change, that moment has no latest time.
- `bgp-rs` and `bgp-rr` stop reading stored routes two minutes after the session came
  up, and then report a replay that is not complete as done. They do the same when one read
  of the store was refused, and when the engine ended one after 30 seconds, its limit for a
  command that declares none.
- `bgp-rib` reports an Adj-RIB-Out replay as done also when the engine gave no answer for
  some of its routes.
- A live change of `bgp-rs` or `bgp-rr` for a client behind its replay fence keeps its caller
  waiting, up to the limit of that caller. Then it is dropped, and nothing sends it again, so
  the client never learns of it. With the longer fence of this spec, more changes would meet
  this. The caller also keeps back the next change of the same source, for every client, and a
  purge of expired routes is refused meanwhile.
- A `bgp-rib` in its own process ends when the engine answers one of its polls later than
  5 seconds. The router then keeps its sessions with no RIB.
- A commit that changes the import policy of a source, or makes the export policy of a client
  reject every route, waits until the forward queue of each client concerned is empty. One
  client behind its fence is enough to make that commit fail. A change that waits in the queue
  was judged by the policy before the commit, and nothing judges it again.

### Words

- *Fence owner* of a session: a process that declares `FencesLiveForwards`, may send
  routes to the neighbor and receives its state. These are `bgp-rib`, `bgp-rs`, `bgp-rr`,
  and an external plugin that declares it.
- *First routes* of an owner: what it had to send to the neighbor when the session came
  up. The owner says that it is done with the session-ready report that exists today.
- *Release*: the end of a startup hold. For a session that no hold kept, it is the moment
  the session is Established.
- *Live change*: a forwarded UPDATE, or the relay of a validation change. A first route is
  not one.
- *Held client*: a client whose queueing gate is closed or whose replay fence is up. The
  forward queue asks this question today (`Peer.forwardOrderHold`). A client that still gets
  the replay of a changed export policy counts as held too.
- *Settlement*: what a process does when the engine asks it to finish all earlier events. A
  purge of retained routes needs the settlement of `bgp-rs` and `bgp-rr` first.

### Who decided what

| Decision | By | Basis |
|----------|----|-------|
| Ze waits for no neighbor's marker, and for no process that creates routes. The marker has no bearing on what Ze forwards | Thomas, 2026-09-18, 2026-09-19 and 2026-11-14 | Commit 9c93f82bb4; `docs/architecture/behavior/peer-lifecycle.md`, "What the End-of-RIB marker orders, and what it does not" |
| The marker follows the first routes of the fence owners, in every session | The main session, 2026-12-29. It is presented to Thomas and is not his ruling | RFC 4724 Sections 4, 4.1 and 4.2; RFC 4271 Section 3 |
| An owner reports after what was owed when the session came up, and the only limit is 150 seconds without progress | The main session, 2026-12-29 | `RFC4724-4.1-7`: the marker follows the complete update |
| A live change for a held client goes into the queue of that client at once, and its caller does not wait for that client | The main session, 2026-12-30. It is not a ruling of Thomas | `docs/architecture/forward-congestion-pool.md`, "Invariant": "Congestion does not silently discard a current route." |
| A commit that changes a policy does not wait for a held client. What waits in the queue is judged by the policy that is in force when the commit has ended | The main session, 2026-12-30. It is not a ruling of Thomas | RFC 8212 Section 3 for the import side: a route that no import policy accepts is not eligible |

### Design: what is always true

| # | Invariant |
|---|-----------|
| 1 | In every session, the automatic marker of each family leaves after Ze's own table and after every fence owner reported. A session with no owner waits for nothing more than today |
| 2 | After such a wait, the marker goes to the end of the neighbor's forward queue, so it also follows what an owner queued there before its report |
| 3 | Only the marker waits. No route waits for a marker. A forwarded change waits behind the replay fence, as today |
| 4 | An owner reports after the routes that were owed when the session came up. A route that changes or is created later never delays the report |
| 5 | The fence falls after 150 seconds in which no first route of the session was written or decided against. A failed attempt is no progress, and neither is a route that this session already answered. There is no other limit. An owner that exits, or that a reload detaches, is dropped at once. The 150 seconds are the replay budget of `bgp-rs` and `bgp-rr` plus 30 seconds. That budget is ONE span of two minutes. It runs from the peer-up to the first written page, the wait for the sources included, then from each written page to the next, and from the last page to the report. A page of which the owner hands no route to the engine starts neither the budget nor the 150 seconds again: the engine hears nothing of it, so the two would drift apart. So each of the two has written, reported or given up 30 seconds before the fence can fall |
| 6 | The timer of the fence does not run while a hold keeps the session. It starts afresh at the release, and again when the peer-up notification has returned, because the owners start their replay there |
| 7 | `bgp-rib` reports a session after it offered that session its aggregates and got an answer for each, for both kinds of neighbor: the ones with a selected-output worker, and the ones whose Adj-RIB-Out it replays |
| 8 | A refresh that Ze may not start before the marker (`RFC7313-4-6`: its BoRR is refused with `ErrEndOfRIBNotSent`) never keeps back the report that the marker waits for. The report still includes the final End of every other refresh. While such a refresh waits, it holds back no route, no purge and no event settlement |
| 9 | A queued teardown sends the markers before its NOTIFICATION only when no owner still owes first routes and, in a session with owners, nothing waits in the forward queue. Otherwise the marker could say that the update is complete when it is not |
| 10 | A startup hold that ends by its rule (every awaited End-of-RIB, nobody left to wait for, or `max-delay`) also needs `selection-complete` of that instance. The rule that was met first is the reason that Ze reports. `establish-wait`, which only a cold start has, ends the hold alone, as the operator asked |
| 11 | The hold waits for `selection-complete` for the longest bound of all instances plus 30 seconds (`SelectionReleaseMargin`) at most, counted from its start. It does not wait when no plugin process received the deferral-bound event, or when the instance is not configured at the moment its bound passes |
| 12 | `bgp-rib` announces `selection-complete` for each instance with a bound above zero in which it defers nothing, also when no other instance defers. Today it is silent there |
| 13 | A replay that failed is never reported, and its owner asks for no End-of-RIB. A replay of `bgp-rs` or `bgp-rr` fails when it needs an answer and does not get a usable one: to the question about the sources, for a page, for the eligibility of a route in a page, or for a write, that of a FlowSpec rule included. It makes no difference whether the answer was a refusal, could not be read, or did not come in time. A page that leaves out a source, because the import policy of that source is being changed, is no usable answer either: the owner reads it again, and fails when its budget ends first. One case is no failure: a receive store that is absent at the first call of the replay (point 7 below). A replay of the Adj-RIB-Out by `bgp-rib` fails when the engine did not answer one of its requests in time |
| 14 | A live change for a held client is in the queue of that client at once, in order, and no limit of its caller drops it. The caller waits only for the clients that are not held. The change is judged when it leaves the queue: an announcement of a source whose session ended is not written, and a withdrawal is. One case still waits for the held client, up to the limit of the caller: an announcement of a retained source, which is a relay of a route that graceful restart keeps |
| 15 | A purge that a process refused, `bgp-rib` included, stays owed. `bgp-gr` asks again after 1 second, then after twice the last pause, up to 30 seconds. It stops when the purge succeeds, `bgp-rib` holds nothing of that connection, the peer is removed or the engine ends the retention itself. One that is refused again does not hold back the others. So a refusal is a delay, and never a lost purge |
| 16 | A commit that takes the accepting import policy away from a source waits for no held client. While the change is open, an announcement of that source that waits for a client keeps its place in the queue. It is written when the change is undone, and dropped when it is accepted. So no route that only the old policy admitted is written after the change is accepted |
| 17 | A commit that changes the export policy of a held client does not wait for its fence either. When the new policy rejects every route, the client loses what it was sent at once. After any other change, Ze offers the client the stored routes again. When that pass is complete, no announcement that only an earlier policy judged leaves the queue. When the pass fails, or no receive store is loaded, the queue is written as the earlier policy judged it |

The event and the report exist on both transports, so an internal and a forked owner
behave alike. No event, command or configuration is new. Three things on the interface
between Ze and its plugins are:

| New | What needs it |
|-----|---------------|
| `failure-cause` 2 in the answer to a `select-refresh` that asks for a BoRR. It says that the End-of-RIB of the family was not sent yet, that nothing left, and that the same request succeeds later | `bgp-rib` has to tell this refusal from every other one, also in another process (point 10) |
| `undecided` in a page of the receive store. It names a source that the page leaves out, because the import policy of that source is being changed | The reader must not take such a page for the whole table (point 13) |
| `OnStopping` of the public Go SDK. Its function runs once, when the event loop of a plugin has ended and before `Run` waits for the event handler that is still running | `bgp-rr` ends the engine calls of that handler there. One of them can wait for a replay fence, and the stop would wait with it (point 12) |

The receipt of a bound write now also reaches a caller whose time ran out, in process and in
another process. It says whether the engine ended its writers, so a slow write is a failure
that is known, and holds up no later purge. Two commands between plugins declare a longer
timeout, in a field that exists (point 5). `show bgp update-delay` gets one new `reason`,
`selection-not-reported`, for a hold that ended at the limit of invariant 11.

### Design: how it works

1. **The marker.** `sendInitialRoutes` writes Ze's own table, opens the queueing gate and
   wakes the forwards that were parked behind it, because a replay can be among them. When
   the replay fence is up, it waits until the fence is down or the session ends. Then it
   queues the marker of each family with the mechanism that a replay's marker uses today
   (`queueEndOfRIB`). With `manual-eor` there is no marker, so nothing waits.

   The wait that exists stays in front of this one: the marker also waits until the peer-up
   notification has returned (`awaitInitialSyncStart`, `awaitPeerUpDeliveryForMarker`).
   `bgp-adj-rib-in` relies on it. When no other plugin serves a neighbor, that store sends
   its routes itself, from its peer-up handler, and the handler returns when they are written
   (`runPeerUpReplay`). So the marker follows them already, and the store declares no fence.
   `## Known Limitations` says who meets this, and what a failure there does.
2. **The report of the selected-output worker.** When the session comes up, the worker
   already puts every current key in its pending set. It remembers that first set, writes
   it before any later key, and reports when each of those keys was answered. A refresh
   does the same today with its own set (`selectedRefreshRun`).
3. **The report of the Adj-RIB-Out replay.** It already has a certain end: its list is
   taken when the session comes up. A group of routes that the engine refuses is decided
   against, as today. A group for which the engine gave no answer within the ten seconds of
   the request is not. The other groups still go out, and `bgp-rib` then reports nothing.
   Today it reports in both cases (`replayRoutesWithCursorContext`).
4. **The cut of `bgp-rs` and `bgp-rr`.** `bgp-rs` already stops at a cut, the last UPDATE
   it took before the session came up, and reads on until the store reached it
   (`coversCut`). `bgp-rr` gets both. Its cut is the higher of two numbers: the position
   that the store had reached at the first page, which that page says today, and the last
   UPDATE that `bgp-rr` had processed when the session came up. The first alone is too low
   when a source ended. `bgp-rr` waits for live sources only (`liveReplaySources`), so the
   store can lack an UPDATE of the ended one, whose route graceful restart retains. The
   second alone is too low when the store holds routes from before `bgp-rr` ran. `bgp-rr`
   reads on until the store reached the cut, for five seconds at most, as `bgp-rs` does.
   Later changes reach the neighbor on the live path.
5. **The time of `bgp-rs` and `bgp-rr`.** Everything up to the report runs in the budget of
   invariant 5: the wait for the sources, reading and writing a page, reads that find
   nothing new, the five seconds above, the FlowSpec rules and the report itself. A written
   page starts the budget again, and so does a written FlowSpec rule. The shorter limits
   that a step has today stay, inside the budget. The two minutes become one shared value,
   and the limit of the fence is that value plus 30 seconds, so the two cannot drift apart.

   The engine must not end a read of the store earlier. It ends a call to a command that
   declares no timeout after 30 seconds (`DefaultCommandTimeout`). So the two commands with
   which the owners read the store declare the budget as their timeout, from the same shared
   value: the one for the pages and the question about the sources, and the one for the
   eligibility of a route. A repeat of the read was set aside. The owner gets the end of a
   call and a refusal as text alike, so it would have to guess which one to repeat, and a
   page that needs 40 seconds would start again each time and never arrive. The longer
   timeout holds nobody else up: the other callers in Ze bring a shorter limit of their own.
6. **A replay that failed** (invariant 13). The owner raises its error, asks for no
   End-of-RIB and does not report. A repeat that fails again raises no second error. What
   still goes out:

   | What failed | What the neighbor still gets |
   |-------------|------------------------------|
   | A read: the question about the sources, a page, the eligibility of a route, or the store did not reach the cut in five seconds | The FlowSpec rules, within the 60 seconds that this step has of its own. They come from `bgp-rib` and need neither the store nor the wait for the sources |
   | A write, also of a page that was read and not written in time | What was written before |

   Today the rules follow only some of these reads. When `bgp-rr` was not told of the
   eligibility command, it still sends the other routes of the page and the later pages, as
   today. It no longer counts the page as replayed.

   The rules make no marker false. Without the report, the marker leaves only when the
   fence falls, with its warning, and each written rule starts the 150 seconds again. A rule
   that is written after that is an ordinary update.

   The read of the rules cannot fail for a neighbor that takes FlowSpec. Its owner then runs
   in the daemon beside `bgp-rib`, and reads the list and the path of each rule from memory.
   Ze refuses, at commit and at start, a configuration with a FlowSpec neighbor in which
   `bgp-rib`, or the `bgp-rs` or `bgp-rr` that serves this neighbor, runs in another process
   (`checkFlowSpecRequirements`).

   Which failure is repeated:

   | Owner | It repeats | It does not repeat |
   |-------|------------|--------------------|
   | `bgp-rs` | Every other failed replay (`retryCurrentReplays`) | A store that is gone after a page was written |
   | `bgp-rr` | A failed question about the sources, eligibility read of a route, write, request for the End-of-RIB or report, and a page that left out a source for the whole budget (`startOwedReplays`) | A page that it could not read, an eligibility command that it was not told of, a store that does not reach the cut in five seconds, a store that is gone after a page was written |

   A repeat has a budget of its own. It goes on after the last page that was written, and it
   sends no FlowSpec rule twice while it fails. The run that succeeds sends the rules once
   more. A repeat stops when the store is gone after a written page. One more run would find no
   store, take the replay for complete and report a part of the table as the whole. When a
   repeat succeeds before the fence falls, its report lowers the fence. Later, its routes are
   ordinary updates.

   A repeat runs for its own client alone, like the first run at the peer-up. A settlement of
   events starts it, and so does an UPDATE at `bgp-rr`. A quiet network brings neither, so both
   owners also have one timer (`ReplayRepeat`). It starts the owed replays after 1 second, then
   after twice the last pause, up to 30 seconds, for as long as one is owed. Nobody waits for a
   repeat. The budget has no
   total, so whoever waited could wait for minutes, and the settlement would be refused, with
   the purge that needs it. The settlement waits for the output that was already admitted, and
   no longer for a replay that still runs. The settlement of `bgp-rr` for a change of the import
   policy (`settleSource`) joins no replay either. The engine refuses a stored route that names
   the older policy. A departure and a change of the import policy join only the forwards, pages
   and relays that can carry a route of their own source. A route that was read before the
   purge does not leave after it: both owners check that a route is still stored in the step
   that admits it. `bgp-rr` relays a validation
   change to the other neighbors also while it owes a repeat. The engine keeps a relay behind
   the routes that go to the same neighbor.

   A live change for a held client is no such output: it waits in the queue of that client, and
   the settlement does not wait for it (point 12). What the settlement still waits for is a
   write to a client that is not held, a page that was admitted, and a relayed announcement of
   a retained source. When these take longer than the 30 seconds that a settlement has, the
   purge is refused and `bgp-gr` asks again (invariant 15).

   A failed replay must not make `bgp-rr` refuse later work. When a held route is renewed
   (`handleReplayRenew`), the engine asks the owner for its current route. `bgp-rr` answers
   "unresolved" from the peer-up until its report (`awaitingSessionReady`), so without a
   report it would refuse this for the rest of the session. It answers as `bgp-rs` does
   (`rsOfferDestLocked`): "unresolved" only while a replay is due or runs. The flag stays up
   until the first run of the replay ends, however it ends (`oweReplay`). It opens the lanes
   of the sources (point 12).
7. **An absent store.** `bgp-adj-rib-in` is optional. When the first call of a replay is
   refused because no running plugin serves the command, the owner sends the FlowSpec rules
   and reports, as today. `bgp-rr` learns to see that at a page too: with no live source, the
   page is its first call.

   This includes a store that is configured and stopped, and that is intended. Its table
   ended with its process, so Ze holds no stored route that it could send, and a new store
   starts empty. The sources then send their routes again, and these reach the client as live
   changes. A replay that counts as failed would keep them back for up to 150 seconds.

   A store that answered once in this replay and is gone at a later call is a failure: the
   client has a part of a table that existed. So is a store whose process stopped while its
   commands are still registered. The engine refuses that call in other words
   (`stoppedPluginRefusal`), and the case ends when Ze releases the commands.
8. **Aggregates.** The goroutine that sends them (`launchPeerUpReplay`) goes on sending
   them. The worker holds its report until that goroutine is done, and goes on writing
   routes meanwhile. It never sends an aggregate itself: the command comes back to
   `bgp-rib` as an admitted origin and waits for that same worker (`originBarrier`). For
   the other neighbors, the goroutine reports after the aggregates. The commands run under
   the context of the session, so they end with it.
9. **The fence timer.** It starts again each time the reactor wrote a first route of the
   session, or decided not to send one. A route that this session already answered does not
   count again, in whatever version it comes. A repeat that sends the same routes each time
   would otherwise keep the fence up for ever. The timer does not run during a hold. An owner starts its
   budget when it gets the peer-up, and the timer starts again after that (invariant 6).
10. **A refused BoRR.** When the engine refuses the BoRR because no End-of-RIB left yet
   (`rpc.ErrEndOfRIBNotSent`), the worker puts the refresh back in its queue and goes on. It
   reports when its first keys are answered, and then asks for the BoRR again, each second
   while it is refused. With `manual-eor` that can last until somebody asks for the marker. Such
   a refresh has sent nothing and read no route, so the ordinary routes and withdrawals go on
   beside it. No purge, release of a source or event settlement waits for it.
11. **The end of the hold.** The hold remembers that its rule was met and why, and it
    remembers `selection-complete`. It ends when both are there. The reactor subscribes to
    the event beside its other bus subscriptions, and the subscriber takes the lock of the
    hold and no other one. Sending the deferral-bound event answers how many processes got
    it, so a hold with no receiver is known before the first peer starts.
12. **A live change for a held client.** `bgp-rs` and `bgp-rr` send their live changes in calls
    that wait until each client was written. Before this work such a call waits for a held
    client too, until the caller's own limit:

    | Caller | Its limit |
    |--------|-----------|
    | `bgp-rs`, a forwarded UPDATE or a validation relay | 10 seconds |
    | `bgp-rr`, a forwarded UPDATE | 30 seconds, the most that the engine gives such a call (`BoundCachedWriteContext`) |
    | `bgp-rr`, a validation relay | 10 seconds |

    Then the change is dropped for that client. Nothing sends a forwarded UPDATE again, and
    this breaks the invariant of the forward pool: "Congestion does not silently discard a
    current route."

    The engine now treats the two kinds of client apart. For a held client, it puts the change
    into the forward queue of that client, behind the fence and in the order of the verdicts,
    and the call goes on. The item owns what it needs, a copy of the bytes included, as each
    item in the overflow of that queue does today. So the end of the call does not touch it.
    For a client that is not held, the call waits until it was written, as today. When the
    limit of the caller passes before that write began, or the small queue of parked calls is
    full, the change goes into the queue of the client in the same way. This needs a call that
    still has its authority: the process runs, the client has the session that the call names,
    and the process may still receive the source. Otherwise the change stays with the call and
    ends with it.

    The limit on parked calls (`reserveBoundOverflow`, one channel of them for each client)
    does not count such a change. The forward pool bounds it instead: it denies a buffer to the
    worst client, and at last it ends the session of that client.

    The writer judges the item when it leaves, as it judges every queued forward today:

    | The source of the change, when the item leaves | An announcement | A withdrawal |
    |-----------------------------------------------|-----------------|--------------|
    | The same session is still up | Written | Written |
    | That session ended | Not written | Written |

    So a purge need not wait for the item: it cannot bring back a route of the ended session.
    The purge itself reaches a held client at once. `bgp-rib` withdraws a copy that it recorded
    as sent by naming the receipt of that copy. Such a request waits for the writes that can go
    out now, 5 seconds at most, and not for what the fence keeps. The final writer compares the
    receipt, so a newer version in the queue is written after it and stays.

    One case stays on the call that waits: a relayed announcement of a retained source. Its
    session has ended, so the writer would drop it from the queue. It leaves under the lease
    that the owner has on the retained routes, and the call has to hold that lease until the
    write is done. It waits up to the limit of its caller. In `bgp-rs`, the worker of a source
    makes these calls, so it holds only the relays of that one source. `bgp-rr` has a lane for
    each client (`validationLane`), so it holds only the relays to that one client. `bgp-rs`
    needs no such lane: a live source no longer waits for a held client, and an ended source
    sends no UPDATE that could wait behind the relay.

    `bgp-rr` meets the same case with a forwarded UPDATE. It forwards on the goroutine that takes
    its events, and the source of the UPDATE in its hand can just have ended. That call can wait
    for the fence for 30 seconds. So while the first run of a client's replay goes on, each
    source has a lane of its own (`rrForwardDispatcher`), and the events of the other sources go
    on. A lane has no limit of its own, and the goroutine that fills it never waits: it cannot
    see why a lane is slow, because the end of the source comes after the UPDATE in its hand. For
    a source that ended, what was received before its end bounds the lane, and the fence falls
    by its own limit. For a source that is up, the shared budget of the read buffers pauses the
    sources.
13. **A change of the import policy and what waits.** A commit that takes the accepting import
    policy away from a source first joins the writer of each client of that source, which are the
    other peers of its network instance. The join waits for the write in hand and for what the
    writer can write now, and not for what a fence keeps (`settlePeerForKey`). Then the owners
    withdraw the routes of the source. `bgp-rib` also withdraws an older version that a client
    still holds, because the newer one can still wait in its queue. The writer judges an
    announcement that waited when it reaches it:

    | The announcement was admitted under | The writer |
    |-------------------------------------|------------|
    | The policy in force | Writes it |
    | The policy before a change that is still open | Keeps it in its place, with the live changes behind it |
    | The policy before a change that was undone | Writes it |
    | A policy that an accepted change replaced | Drops it |

    When a change is undone, the wait ends only after each owner answered. `bgp-rib` denies the
    source until then, so an election would pass over the route, and nobody would send it again.
    A withdrawal is never judged this way, but it keeps its place in the queue.

    A replay that reads the store during such a change gets a page without that source. The page
    names the source, and the owner reads it again until the change has ended. A route that was
    read before the change, and that the engine refuses after it, does not fail the commit: the
    replay stays owed and is repeated.
14. **A change of the export policy and what waits.** When the new policy rejects every route,
    the commit joins the writer of the client in the same way, and then withdraws what the client
    was sent. These withdrawals do not join the queue. What waits there stays, and the policy in
    force when the writer reaches it decides:

    | The policy then | An announcement that waited | A withdrawal that waited |
    |-----------------|-----------------------------|--------------------------|
    | Still rejects | Not written | Written |
    | Accepts again | Not written. The commit that accepts sent the current routes | Written, unless the client was since sent the route again from that UPDATE or a later one |

    A commit can also replace one accepting policy by another, or change the definition of a
    filter that the policy names. Then Ze waits until every UPDATE that it accepted is in the
    receive store, and offers the client the stored routes again. When this pass is complete,
    the second row of the table holds for what an earlier policy or definition judged. Each
    forward carries the generation of the policy facts that it read. The pass rebuilds these
    facts first and settles their generation (`forwardedExportGeneration`), so a later route is
    never taken for an old one.

    This pass is for a client that `bgp-rs` or `bgp-rr` serves. One that `bgp-rib` serves is
    offered the selected routes again, as before, and these never wait in the queue.

    A source whose UPDATEs do not reach the store has nothing there to offer. What waits from it
    is dropped, and Ze warns with the name of the source and the setting that is missing. When
    the commit that accepts again also changes the import policy of a source, it does not wait
    for its own end. It sends the routes of the other sources, and the client gets one more pass
    when the transaction has ended, accepted or not (`oweExportReconcile`).
15. **The withdrawal of a validated route.** While the receive store still holds a route as
    accepted, the live forward leaves its withdrawal to the store. The removal in the store
    then wakes a relay of `bgp-rs` or `bgp-rr`. The store keeps no record of the route, so the
    owner adds the session of the source to the relay (`nameRemovedPath`, in
    `plugins/rs/server_validation.go` and `plugins/rr/validation.go`). The relay can come
    after the owner forgot that session, and the owner then sends nothing. So the engine sends
    the withdrawal itself (`reactor/forgotten_session.go`). The live forward notes on the session
    that it left a withdrawal to a relay (`noteRemovalLeft`). Once the end of the session was
    delivered to every process and no process holds a source lease on it, the engine withdraws
    (`withdrawForgotten`). The withdrawal goes through the queue of each client that still holds
    the route. A route that the departure of the source still owes to a client without ADD-PATH
    is left out, because the departure takes it back (`departureTakes`). A session that graceful
    restart retains keeps its lease, so its routes stay.
16. **An engine that answers late.** A `bgp-rib` in its own process asks the engine once per
    second for the revision of the routing table (`runRemoteMetrics`), and gives each poll
    5 seconds. Today one late answer closes the connection. The plugin ends with status 0, its
    failure policy is `ignore`, and the router keeps its sessions with no RIB. After this work,
    what happened decides:

    | What happened | What follows |
    |---------------|--------------|
    | A poll was sent whole and not answered in 5 seconds | One warning for the outage. The connection, the routes and the cached distances stay, and the next poll asks again |
    | No poll was answered in time for 60 seconds | An error report, and the connection closes, so the engine withdraws the routes of the plugin. The exit status is 1, and the log has the cause |
    | A poll was refused, or not written whole | The same end, at once |
    | One `route-install` or `route-remove` got no answer for 60 seconds | The end of the second row. The batch is not sent again |
    | One such request was refused | The sink sends it again, three tries in all. When it gives up, the end of the second row, with the refusal as the cause |
    | One such request could not be sent whole | The end of the second row, with a cause and a text of its own. It can come at once, because a TLS connection refuses every write after one that timed out |
    | The engine closed the connection, as a daemon stop does | A normal stop. The log has one line at level info, and nothing asks for a restart |
    | A reload removed a network instance while its warning was up | The plugin clears the warning, because the next RIB of that instance does not know of it |

    The rows on route requests hold for each sink of `bgp-rib` (`routeClient`), the one of a VRF
    that runs no BGP included. When more than one thing fails, the first cause stands. After a
    poll or a request that was not written whole, the error report cannot reach the engine, and
    only the log has the cause. A text that says that the plugin stops names the command that
    starts it again, with the name that the operator configured (`restartCommand`).

    The 60 seconds of the polls count from the last answered poll, or from the start when none
    was answered. The selection that such a poll starts does not count. An engine that answers
    each poll too late ends the feed too. The limit is checked at a late poll, so the connection
    closes up to about 75 seconds after the last answer.

    An answer with the same revision keeps the cached distances. One with a changed revision
    clears them, and the paths are selected again. They are also selected again when a next-hop
    lookup failed since the last answered poll, and only that lookup is asked again.

    So a cached distance can be out of date for up to about 75 seconds. RFC 4271 Section 9.1.2
    orders Phase 2 again when the cost to the next hop changes, and sets no time for it. While
    the engine answers nothing, an earlier election could not reach the forwarding plane,
    because the same engine installs its result. When the engine only answers late, the election
    comes later than it could, and that is the price. The alternative is no RIB: the engine
    then withdraws every route that `bgp-rib` installed.

    The outage has one more effect. An UPDATE waits in its handler for each next-hop lookup, up
    to 5 seconds, and for a route request, up to 60. The engine gives a delivery 5 seconds, and
    one that failed counts as failed until the plugin is started again. So after a long outage
    `ze show doctor` can report that `bgp-rib` failed to apply an event (`doctor-plugin-panic`),
    although it runs and its warning is cleared. Until the restart, the engine also refuses
    work that needs every event applied, such as a change of an import policy.

`selection-complete` of a fed instance follows its feeder (the completion rule of child
1). So with `max-delay 10` in `blue` and 120 seconds in the default instance that feeds
it, `blue` advertises after up to 120 seconds. Otherwise its marker would leave before
the imported routes are selected.

**The two problems of the wait that was removed on 2026-09-18:**

| Problem of the old wait | Why the new one does not have it |
|-------------------------|----------------------------------|
| It waited for every process that may push routes. A binding with no `receive [ state ]` cost each session the full 2 seconds | Only a fence owner that receives the peer-up event is waited for (`initialUpdateReporters`, `replayFenceOwners`), so such a binding costs nothing |
| Its only failure mode was a timer of 2 seconds that said nothing useful | It ends when the owners are done. An owner that exits or is detached is dropped at once. The last limit counts from the last progress, and its warning has the owner, a code and a fix |

**How long the marker can wait.** When the owners report, nothing is added to the time that
the first routes take. A neighbor that stops reading ends its session after 30 seconds
(`ze.fwd.write.deadline`), so it does not need the limit of invariant 5.

**Why the marker still leaves after 150 seconds without progress.** A replay of `bgp-rs` or
`bgp-rr` gives up after two minutes without a written page, whatever it was doing
(invariant 5), or as soon as a read fails (invariant 13). One request of `bgp-rib` to the engine ends after 30 seconds at most, and a
repeat that fails again is no progress (R-4). So after 150 seconds the owner is stuck or
its replay has failed, and what Ze could send of the update is out. A later repair sends
ordinary updates. Without a limit, a helper that has no timer of its own (BIRD 3.4.1) would
keep old routes for as long as the session lives.

**Messages.** Each names its `code` and its `fix`:

| Moment | What the operator reads |
|--------|-------------------------|
| The limit of invariant 11 | No plugin said in time that it selected the routes, so Ze advertises without knowing, and a neighbor can drop routes of Ze that it kept. With the code `doctor-bgp-selection-not-reported`, the network instance, the time waited, and as fix the command that shows the hold of that instance |
| The limit of invariant 5 | Today's replay-fence warning, which also says that the End-of-RIB leaves. With the owners that did not report, and the time without progress |
| A replay of `bgp-rs` or `bgp-rr` that failed | Today's error of the owner, with its code and fix. The one for sources that never caught up says today that the neighbor gets no End-of-RIB and "receives nothing until its session restarts". It says instead that the neighbor was sent no stored route, and that the End-of-RIB and later changes leave when the replay fence falls. The one for a failed read calls the read "optional" today. It says instead that the neighbor misses stored routes, with the same sentence on the fence |
| A replay of the Adj-RIB-Out by `bgp-rib` that failed | The same, with the number of routes that got no answer. Its code is the one of the request that failed today |
| The export policy of a client changed, and a source does not reach the receive store | The routes of that source cannot be judged again: one that waited was dropped, and one that the client has stays as the earlier policy judged it. With the client, the source and, as fix, the setting that sends the UPDATEs of the source to the store |
| An engine that answers a `bgp-rib` in its own process late, or not at all (point 16) | While the plugin goes on, today's warning `doctor-bgp-next-hop-metrics` with its fix. When it ends, an error with the same code. Its text says which of four things happened: no usable answer about routing changes, no answer to route changes, route changes that the engine refused, or route changes that could not be sent. Its fix is the command that starts the plugin again. The cause is in the log |

**Why there is no deadlock:**

| Possible circle | Why it does not close |
|-----------------|-----------------------|
| The hold waits for `bgp-rib`, and `bgp-rib` for the neighbors | Received UPDATEs, negotiated capabilities and End-of-RIB markers reach `bgp-rib` during the hold. Only the peer-up notification waits for the release |
| Two Ze routers wait for each other's marker | An owner sends first routes from what it has, and waits for no neighbor's marker. After a restart of both, each leaves the other out of its hold by the Restart State bit |
| `bgp-rs` or `bgp-rr` asks for a marker before it reports | That request stands down at once while the session owes its own marker (`initialSyncMarkerOwed`) |
| Marker, report, refresh, marker | Invariant 8 |
| Report, aggregate, the worker that reports | The worker sends no aggregate, and goes on writing while it holds its report |
| A replay is parked behind the session's gate while the marker waits | The gate opens, and the parked replay leaves, before the wait starts |
| The session ends, or Ze stops, during the wait | Both end the wait at once |
| A purge waits for a live change, the change for the fence, and the fence for an owner that is slow | The purge does not wait for a change in the queue of a held client. A relayed announcement of a retained source ends at the limit of its caller, and a refused purge is asked for again |
| A commit waits for a client, the client for its fence, and what waits in its queue for the end of the commit | The commit joins only what can be written now. What waits for its end is woken when the change is accepted, or when the owners answered its undoing |
| A commit reads the store, and the store waits for the end of the same commit | The read inside a transaction does not wait. The client gets one more pass afterwards |
| A plugin stops, and its event handler waits for a fence | `OnStopping` ends the calls of `bgp-rr` before the stop waits for the handler |

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - the platform contracts
  → Constraint: an owner can be forked, so the reactor learns of the selection from the bus event and of the first routes from the session-ready command, never from a Go call
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - the marker, the startup convergence hold, the order of Established
  → Decision: Ze waits for no neighbor's marker and for no process that creates routes (owner ruling of 2026-09-18)
  → Constraint: `Session.sendingInitialRoutes`, `Session.initialSyncEOROwed` and the replay fence are three separate facts. The wait is on the third, after the first is cleared
- [ ] `docs/architecture/bgp/README.md` - the primary page of the BGP engine
  → Constraint: no selection in the engine. The reactor asks `bgp-rib` nothing and only hears that it is done
- [ ] `docs/architecture/plugin/rib-storage-design.md` - deferral, completion, bounded selected output, aggregates, the reflector's replay
  → Constraint: each destination session has one long-lived worker, and its report follows the receipts of the final writer
  → Constraint: an aggregate goes out as an admitted origin, and its command waits for the worker of the destination
- [ ] `docs/architecture/bgp/structural-forwarding.md` - the primary page of `bgp-rs`: the cut, the wait for the sources, the replay fence
  → Constraint: the live path sends no UPDATE at or below the cut, so the replay has to cover it
- [ ] `docs/architecture/forward-congestion-pool.md` - the forward queue of a client, its order, the replay fence
  → Constraint: congestion does not silently discard a current route. A route is queued, or the session ends
  → Constraint: when the session of a source has ended, its queued announcements are not written and its queued withdrawals are
  → Constraint: a change of the import or export policy waits for what the writer can write now, not for what a hold keeps. The worker judges the rest when it writes it
- [ ] `docs/architecture/behavior/peer-lifecycle.md` - "In-place import invalidation (RFC 8212 D-2)" and "Configuration restore admission"
  → Constraint: the coordinator asks one owner after the other, and `bgp-rib` denies the source until it answered the abort
- [ ] `docs/architecture/core-design.md` - "18a. BGP Peer Reload: Swap or Restart", the pass after a change of the export policy
  → Constraint: a pass runs after the commit was accepted, and a commit that is rolled back sends nothing but what it owes
- [ ] `docs/architecture/bgp/replay-cursor.md` - "Family-scoped Adj-RIB-In replay paging"
  → Constraint: a page that names a source in `undecided` is not the whole table
- [ ] `docs/architecture/api/process-protocol.md` - "Captured cached forwarding targets", "Cached-write errors and joined output", "What a bound write waits for" and "Shutdown"
  → Constraint: a completed call leaves no write that belongs to it. A queued change therefore belongs to the queue, with its own copy
- [ ] `docs/architecture/api/capability-contract.md` - the primary page of `bgp-gr`
  → Constraint: it says nothing of a purge. The repeat of a refused one is in `docs/architecture/plugin/rib-storage-design.md`
- [ ] `docs/architecture/wire/README.md` - the primary page of `internal/core/bgp`
  → Constraint: no wire form changes here. The package gets one shared duration
- [ ] `docs/architecture/plugin/plugin-system.md` - "Session-ready reports" and "The SDK stays generic", the primary page of `pkg/plugin` and `internal/component/plugin`
  → Constraint: the declaration is voluntary, and only an owner that declares `FencesLiveForwards` holds the fence
  → Constraint: the SDK carries no code of one plugin, so `OnStopping` says when it runs and names no user
- [ ] `docs/architecture/route-selection.md` and `docs/architecture/forked-route-install.md` - the metric feed and the route sink of a `bgp-rib` in its own process
  → Constraint: the engine withdraws the routes of a plugin when its connection ends, so to close the connection is to lose every route of `bgp-rib`
- [ ] `docs/architecture/testing/interop.md` - Facts of 2026-12-29 about FRR and BIRD
  → Constraint: a helper acts on the marker whether or not a route came before it

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4724.md` - Sections 4, 4.1 and 4.2, read in the full text
  → Constraint: the initial update, then the marker, in every session (`RFC4724-4-1`, `RFC4724-4.2-9`); after a restart the selection comes first (`RFC4724-4.1-7`)
  → Constraint: a timer bounds the deferral (`RFC4724-4.1-8`)
- [ ] `standards/rfc/short/rfc4271.md` - Sections 3 and 9.1.2, read in the full text
  → Constraint: Phase 2 runs again when the cost to the next hop changes (`RFC4271-9.1.2-4`), with no time set for it
  → Constraint: the initial data flow is the Adj-Ribs-Out, so the routes of `bgp-rib`, `bgp-rs` and `bgp-rr` are part of it
- [ ] `standards/rfc/short/rfc7313.md` - Section 4
  → Constraint: no BoRR before the End-of-RIB of the family
- [ ] `standards/rfc/short/rfc8212.md` - Section 3
  → Constraint: a route is not eligible without an import policy that accepts it, so none that waited is written after such a commit is accepted

**Key insights:**
- Only the selected-output worker and `bgp-rr` have no certain end today. The refresh of that worker and the cut of `bgp-rs` already show the shape that gives them one.
- A process that creates routes sends them through `bgp-rib`. With invariant 4, a route it creates after the session came up is no first route, so the ruling of 2026-09-18 holds inside `bgp-rib` too.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/reactor/peer_initial_sync.go`, `internal/component/bgp/reactor/peer_up_delivery.go` - `sendInitialRoutes` waits for the peer-up notification and its 2-second barrier, writes Ze's own table, opens the gate, and writes the markers of all families straight to the session; `runQueuedTeardown` sends them before the NOTIFICATION, whatever was still owed
- [ ] `internal/component/bgp/reactor/peer.go`, `internal/component/bgp/reactor/peer_run.go` - `raiseReplayFence` starts the 60-second timer at Established, also when a hold keeps the session; the owners are the reporters that declare the fence
- [ ] `internal/component/bgp/reactor/forward_eor.go`, `internal/component/bgp/reactor/peer_sync_owed.go` - a replay's marker goes to the end of the forward queue, because one written at once overtook replay items; `syncOwed` names the owed marker before the owed replay
- [ ] `internal/component/bgp/reactor/deferral_bound.go`, `internal/component/bgp/reactor/update_delay.go` - `deferAtStart` arms each hold, then publishes the bound; the hold ends on convergence, `establish-wait`, `max-delay`, or when an accepted reload leaves nobody to wait for, and never asks whether routes were selected
- [ ] `internal/component/bgp/plugins/rib/rib_selected_dispatch.go`, `internal/component/bgp/plugins/rib/rib_selected_refresh.go` - the worker reports when no key is pending (`completeReady`), and each publication adds a key to every session; a refresh runs in front of the report, and one that the engine refuses is tried again each second in front of it
- [ ] `internal/component/bgp/plugins/rib/rib_replay.go`, `internal/component/bgp/plugins/rib/rib_source_shutdown.go`, `internal/component/bgp/plugins/rib/aggregate_peers.go` - the Adj-RIB-Out replay sends a list taken at peer-up, reports, and then sends the aggregates; an aggregate command does not end with the session
- [ ] `internal/component/bgp/plugins/rs/server_handlers.go`, `internal/component/bgp/plugins/rs/replay_read.go` - `replayForPeer` sends what is at or below its cut, in two minutes at most. A page read, a source question or an eligibility read that failed, for whatever reason, still ends in an End-of-RIB request and a report (`finishOptionalReplayRead`); only sources that never caught up, and a failed output, report nothing
- [ ] `internal/component/bgp/plugins/rr/rr.go`, `internal/component/bgp/plugins/rr/replay_sources.go` - the same two minutes and the same report after a failed page read, with no cut; the `relay` function of `replayForPeer` drops the error of an eligibility command that was not announced, and counts the page as replayed; the wait asks about live sources only, and drops one that ends meanwhile
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go`, `internal/component/plugin/dispatch/command_registry.go`, `internal/core/bgp/ribevents/replay_sources.go`, `internal/core/bgp/ribevents/flowspec_remote.go` - `commandDecls` declares no timeout for the commands that the owners read with, so the registry applies 30 seconds; `askReplaySourceBatch` takes every "is not available" refusal for an absent store, a configured one that is stopped included; `remoteFlowSpec` answers an empty list of rules, and no path for a rule, when `bgp-rib` did not answer
- [ ] `internal/component/bgp/config/bus_requirements.go` - `checkFlowSpecRequirements` refuses every configuration in which an owner of a FlowSpec neighbor would read the rules from another process
- [ ] `internal/component/bgp/plugins/adj_rib_in/rib.go`, `internal/component/bgp/reactor/peer_up_delivery.go`, `internal/component/bgp/server/selected_state.go` - `runPeerUpReplay` sends the stored routes from the peer-up handler, in 30 seconds at most, when the neighbor has no ordinary output owner (`OrdinaryReplayOwned`) and no plugin that serves it holds the replay role; the marker waits until that handler returned (`TestEstablishedPeerUpReplayJoinsBeforeEndOfRIB`). The store reports ready also when the sending failed
- [ ] `internal/component/bgp/plugins/rib/selection_completion.go` - `planLocked` skips an instance with no hold when no hold runs, so an instance that `resumeHold` leaves without a hold is never announced
- [ ] `internal/component/bgp/reactor/relay_bound.go`, `internal/component/bgp/reactor/forward_pool.go`, `internal/component/bgp/reactor/ended_source_withdrawal.go` - `boundForwardStage` queues one carrier for each client and joins all of them, held ones included; `reserveBoundOverflow` parks at most one channel of live carriers for a client and refuses the next; a carrier borrows the bytes of its call, so the end of the call ends it unwritten; the worker writes no announcement of an ended source, and still writes the withdrawals of such an item (`writeEndedWithdrawals`)
- [ ] `internal/component/bgp/plugins/rs/server_forward.go`, `internal/component/bgp/plugins/rs/server_validation.go`, `internal/component/bgp/plugins/rs/retained_settlement.go` - one worker for each source forwards its UPDATEs and relays its validation changes, one call after the other, so one held client keeps back the next change for every client; `settleAll` waits for these workers
- [ ] `internal/component/bgp/plugins/rr/validation_lane.go`, `internal/component/bgp/plugins/rr/forward_queue.go`, `internal/component/bgp/plugins/rr/source_cleanup.go` - since bd2ee6c66c, one lane for each client relays the validation changes; live forwards for a client in its replay go in a lane for each source; `settleEvents` waits five seconds at most for the lanes of the clients, and then for all output that was already admitted
- [ ] `internal/component/bgp/plugins/gr/owed_removals.go`, `internal/component/bgp/plugins/gr/validation_cleanup.go` - since bd2ee6c66c, a removal that another plugin or `bgp-rib` refused is recorded once for each connection, family and kind, and one worker asks again until it succeeds
- [ ] `internal/component/bgp/reactor/source_policy_reload.go`, `internal/component/bgp/reactor/policy_reload.go` - before this work, `joinSourceWriters` waited until the whole queue of every peer was empty, what a fence keeps included, and so did the reject of an export policy; an announcement that waited under the old import policy was refused at the write, also after the change was undone; the pass after a change of the export policy judged the stored routes and nothing that waited in the queue
- [ ] `internal/component/bgp/plugins/rib/rib_remote.go`, `internal/core/rib/routeinstall/sink.go`, `internal/component/plugin/server/failure_policy.go` - before this work, `runRemoteMetrics` closed the connection at the first poll that failed for any reason, a late answer included, and the plugin ended with status 0; `Sink.Flush` waits for an answer as long as the plugin runs, and closes the connection after three refusals; a plugin that declares no failure policy has `ignore`, so nothing starts it again

**Behavior to preserve:**
- The ruling of 2026-09-18 for a neighbor's marker and for every process that only creates routes.
- One automatic marker for each family and session, `manual-eor`, and a marker that a process asks for.
- The replay fence for forwarded changes, the session-ready command and its token, the form of `selection-complete`, the fields of `show bgp update-delay`.
- The Restart State bit (child 1, AC-13), and what a reload does to a running hold (child 1, AC-25 to AC-27).

**Behavior to change:** what `### Design: what is always true` and `### Design: how it works` say.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Session-ready report and replay fence | `internal/component/bgp/reactor/peer.go` `SignalAPIReady`, `raiseReplayFence`, `expireReplayFence`; `docs/architecture/plugin/plugin-system.md`, "Session-ready reports" | Tells the engine that a process sent its first routes, and holds live forwards until then, 60 seconds at most | Extends: the marker waits for it too, and its timer counts from the last progress |
| A replay's marker in the forward queue | `internal/component/bgp/reactor/forward_eor.go` `queueEndOfRIB`, `settleEndOfRIB` | Puts a marker behind the routes that were queued before it | Extends: the automatic marker of the session uses it after a wait |
| The key set of one refresh | `internal/component/bgp/plugins/rib/rib_selected_refresh.go` `selectedRefreshRun` | Sends a fixed set of keys first and newer ones after | Extends the idea to the first keys of a session |
| The cut of a replay | `internal/component/bgp/plugins/rs/server_handlers.go` `replayForPeer`; `internal/component/bgp/plugins/adj_rib_in/replay_cut.go` | Ends the replay of `bgp-rs` at the last UPDATE before the session came up, once the store reached it (`coversCut`) | Extends: `bgp-rr` gives a cut and waits for the store too |
| Declared timeout of a plugin command | `pkg/plugin/rpc/types.go` `CommandDecl.Timeout`; `docs/architecture/api/process-protocol.md`, "Command Timeout Declaration" | The time the engine gives one call, 30 seconds when the plugin declares none | Uses it unchanged: the two commands that read the receive store for a replay declare the replay budget |
| Repeat of a failed replay | `internal/component/bgp/plugins/rs/source_lifetime.go` `retryCurrentReplays`; `internal/component/bgp/plugins/rr/replay_retry.go` `startOwedReplays` | Runs a failed replay of a live session again when the plugin settles its events | Extends it: the same replay is repeated, on a goroutine of its client that nobody waits for, and a timer starts it in a quiet network (`internal/core/bgp/ribevents/replay_repeat.go` `ReplayRepeat`, point 6 of the design) |
| The forward queue of a client | `internal/component/bgp/reactor/forward_pool.go` `dispatchOverflow`, `takeOverflowReleased`; `docs/architecture/forward-congestion-pool.md`, "The replay fence" | Keeps live items in order behind the fence, with bytes of their own, and lets the first routes pass | Extends: a live change that `bgp-rs` or `bgp-rr` sends for a held client goes there too (point 12 of the design) |
| The call that waits for its writes | `internal/component/bgp/reactor/relay_bound.go` `boundForwardStage`; `docs/architecture/api/process-protocol.md`, "Captured cached forwarding targets" | Queues one carrier for each client and waits for all of them, up to the limit of the caller | Extends: it waits for the clients that are not held. It waits for a held one only with a first route, or with an announcement of a retained source |
| The judgement of a queued item | `internal/component/bgp/reactor/forward_pool.go` `forwardSourceCurrent`; `internal/component/bgp/reactor/ended_source_withdrawal.go` `writeEndedWithdrawals` | The writer drops the announcements of a source whose session ended, and writes the withdrawals | Uses it unchanged. It is why a purge need not wait for a queued change |
| A validation lane for each client | `internal/component/bgp/plugins/rr/validation_lane.go` `validationLane`; `docs/architecture/plugin/rib-storage-design.md`, "Reflector optional replay reads and current replay obligations" | Relays the validation changes to one client one after the other, so a slow client keeps back no other | Uses it in `bgp-rr`. Does not apply to `bgp-rs` (`### Alternatives set aside`) |
| Repeat of a refused cleanup | `internal/component/bgp/plugins/gr/owed_removals.go` `oweRemoval`, `repeatOwedRemovals`; `docs/guide/graceful-restart.md`, "A plugin does not finish a removal" | Asks for the removal again after 1 to 30 seconds, until it succeeds | Uses it: it is the bound that always holds for a purge (invariant 15) |
| A lane for each source | `internal/component/bgp/plugins/rr/forward_queue.go` `rrForwardDispatcher`; `docs/architecture/plugin/rib-storage-design.md`, "Reflector optional replay reads and current replay obligations" | Keeps the forwards of a source off the event goroutine of `bgp-rr` while a client is in its replay | Uses it for the one UPDATE that can still wait for a fence (point 12). It opens no lane after the first run of a replay |
| Import policy invalidation | `internal/component/bgp/reactor/source_policy_reload.go` `sourceInvalidation`; `docs/architecture/behavior/peer-lifecycle.md`, "In-place import invalidation (RFC 8212 D-2)" | Joins the writers, asks the owners to withdraw or to restore, and keeps the window of the change open meanwhile | Extends: its join passes what a hold keeps, and its window also decides what waits in a queue (point 13) |
| Pass after a change of the export policy | `internal/component/bgp/reactor/policy_reload.go` `replayNonSelectedRoutes`; `docs/architecture/core-design.md`, "18a. BGP Peer Reload: Swap or Restart" | Offers a client the stored routes again under the new policy | Extends: a complete pass also answers for what waits in the queue of the client (point 14) |
| Join of a bound withdrawal | `internal/component/bgp/reactor/destination_constraint.go` `settleBeforeBatch`; `docs/architecture/api/process-protocol.md`, "What a bound write waits for" | Has a request of `bgp-rib` written after what was queued for that client | Extends: one that names a sent receipt does not wait for what a hold keeps |
| Startup convergence hold | `internal/component/bgp/reactor/update_delay.go` `updateDelayHold`; `docs/architecture/behavior/peer-lifecycle.md`, "The startup convergence hold" | Keeps the first routing update of an instance back until its neighbors are done or a bound passes | Extends: it needs a second fact, for a limited time |
| `selection-complete` | `internal/core/bgp/ribevents/ribevents.go` `SelectionComplete`; `internal/component/bgp/plugins/rib/selection_completion.go` | Says that an instance and its feeders selected. Read by `fib-kernel` and by the start hook of BGP | Extends: the reactor is a third reader |
| Margin after the bound | `internal/core/bgp/ribevents/ribevents.go` `SelectionReleaseMargin` | 30 seconds that `fib-kernel` and the start hook add to the longest bound | Uses it as the limit of the hold |
| Claim of a family's marker | `internal/component/bgp/reactor/peer.go` `claimInitialSyncEOR` | One automatic marker for each family and session | Uses it unchanged |
| Wait for the peer-up notification | `internal/component/bgp/reactor/peer_up_delivery.go` `awaitInitialSyncStart`, `awaitPeerUpDeliveryForMarker` | The marker waits until every plugin handled the peer-up, so it follows what a handler sent and saw written | Uses it unchanged. It orders the marker after the routes that `bgp-adj-rib-in` sends itself. The three fence owners send outside their handler, so it does not cover them |
| Peer-up barrier | `internal/component/bgp/reactor/peer.go` `waitPeerUpBarrier` | Orders the marker after a plugin registered the peer | Does not apply: it says that a plugin knows the peer, not that its routes left. It stays |
| Postponed refresh | `docs/architecture/plugin/rib-storage-design.md`, "Original source catch-up before cold membership"; `runAggregateRetries` | Answers a refresh that came before the marker, for the neighbors with no selected-output worker | Does not apply to the marker: no report waits for it. It stays |
| Metric feed of a forked RIB | `internal/component/bgp/plugins/rib/rib_remote.go` `runRemoteMetrics`; `docs/architecture/route-selection.md`, "Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2)" | Polls the revision of the routing table each second, and ends the plugin at the first poll that fails | Extends: a late answer no longer ends it, and an engine that is silent for 60 seconds does (point 16) |
| Route sink of a forked producer | `internal/core/rib/routeinstall/sink.go` `Sink`; `docs/architecture/forked-route-install.md`, "A sink per installer, not a remote Loc-RIB" | Sends installs and removes, repeats a refused request twice, then closes the connection. Waits for an answer without a limit | Uses it unchanged. The client that `bgp-rib` gives its sinks sets the limit, and reports a refusal when the sink gives up (`internal/component/bgp/plugins/rib/rib_remote_client.go` `routeClient`) |

## Design documents

Many of the page corrections of this spec landed in bd2ee6c66c. A `departs` row
therefore quotes the page as it stands now, and says what the page said at commit
`df396f30ed`. The departure is from that older text. It is quoted in
`### Documents departed from`.

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/behavior/peer-lifecycle.md` | What the End-of-RIB marker orders, and what it does not | page this spec changes; owner ruling of 2026-09-18 | "The marker says that the first table is complete, so it follows two things:" | departs | The page said "The marker waits for nobody else." The corrected text is this design: the marker follows Ze's own table and the fence owners. The ruling's own words stay true. See `### Documents departed from` |
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | page this spec changes | "The rule alone does not end the hold." | departs | The page said "The hold releases on the first of three conditions". Two of the three now also need `selection-complete` (invariants 10 and 11). See `### Documents departed from` |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | page this spec changes | "The peer's automatic End-of-RIB waits for the fence owners, and for no other process." | departs | The page said "The engine does NOT hold the peer's End-of-RIB for that report". It does for a fence owner. See `### Documents departed from` |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | page this spec changes; the row `SignalsSessionReady` | "it then lowers the replay fence, which holds live forwards and the automatic End-of-RIB" | departs | The row said "the End-of-RIB waits for no report". It waits for the report of a fence owner. See `### Documents departed from` |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | page this spec changes | "fence falls after 150 seconds in which no first route was written or decided against" | departs | The page said "No timer lowers it.", which was wrong: a 60-second timer did. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | page this spec changes; the session-ready declaration stands under this heading | "peer's replay fence, which holds the peer's live forwarded changes and Ze's automatic End-of-RIB behind a plugin's peer-up replay" | departs | The page said "The End-of-RIB waits for no report". It waits for the report of a fence owner. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | page this spec changes; "Command Timeout Declaration" stands under this heading | "command's own bound, in whole seconds" | agrees | The two commands with which the owners read the store declare the replay budget, so the engine ends no read before the budget does |
| `docs/architecture/api/architecture.md` | API Sync Protocol | page this spec changes | "The live forwards and Ze's automatic End-of-RIB wait behind it." | departs | The page said "The peer does NOT wait for the" processes that report. It waits for the fence owners among them. See `### Documents departed from` |
| `docs/architecture/api/architecture.md` | API Sync Protocol | page this spec changes | "End-of-RIB when no fence owner still owes first routes, then the NOTIFICATION" | departs | The page sent the End-of-RIB before every queued teardown. It sends none while an owner still owes first routes (invariant 9). See `### Documents departed from` |
| `docs/architecture/api/commands.md` | Quiesce Barrier (test synchronization) | page this spec changes | "owes that replay and its End-of-RIB, which follows it" | departs | The page said "The End-of-RIB waits for no route process". It waits for the fence owners. The section also said "No timer lowers the fence.", which was wrong. See `### Documents departed from` |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes | "gives up after two minutes without a written page" | departs | The page said "The wait for the sources lasts as long as the replay may, two minutes." The wait and the first page share one budget of two minutes. The replay after it has no fixed length. See `### Documents departed from` |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes | "The End-of-RIB and the live forwards leave when the replay fence falls." | departs | The page said that such a client gets "neither stored routes nor End-of-RIB", which was wrong. With this design both leave when the fence falls. See `### Documents departed from` |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes; the decision on held clients (point 12) | "A live change does not depend on that call." | agrees | It is point 12. At commit `df396f30ed` this section said nothing of the call or of a held client |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes; point 15 of the design | "The engine covers this case itself." | agrees | It is point 15. At commit `df396f30ed` this section already left the withdrawal to the relay. It said nothing of a relay that names the session, or of a session that the owner forgot |
| `docs/architecture/forward-congestion-pool.md` | Invariant | rule that the held changes rest on | "Congestion does not silently discard a current route." | agrees | Before this work a live change for a client behind its fence broke this rule (point 12). Now it is queued, or the session of the client ends |
| `docs/architecture/forward-congestion-pool.md` | The replay fence | page this spec changes | "every live item waits behind it" | agrees | A live change that a call hands over is such an item. It keeps its place behind the fence, and the first routes pass it |
| `docs/architecture/forward-congestion-pool.md` | The replay fence | page this spec changes | "A process that never reports readiness keeps its peer's fence up until 150 seconds have passed without progress of the first routes" | departs | The page kept the fence up "for the life of that session", which was wrong. The limit is invariant 5. See `### Documents departed from` |
| `docs/architecture/forward-congestion-pool.md` | A live change outlives its call | page this spec changes; the decision on held clients (point 12) | "A live change that cannot be written now leaves the call for the client's ordinary overflow." | departs | The page said "A captured forwarding request keeps ownership of its source until all admitted destinations finish." The request now keeps only what stays with the call. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Captured cached forwarding targets | page this spec changes | "consumer is acknowledged once for each unique ID, after all target writes" | departs | The page made the call join every target, held ones included. It joins those that stay with the call. A change that went into the queue of a client is no longer part of it. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Cached-write errors and joined output | contract that the settlement rests on | "this proves no request-owned target writer remains" | agrees | A change that is handed over belongs to the queue of its client, and no longer to the request. So a joined call still leaves nothing of its own behind |
| `docs/architecture/update-building.md` | Bound cache and stored replay completion | page this spec changes | "enrolled until each target is answered: its final flush or cancellation joined, or its change moved into the forward queue of that client" | departs | The page kept the guard until each target had joined, held ones included. A change in the queue of a held client now holds the cached UPDATE itself. See `### Documents departed from` |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes | "because no running plugin serves it" | agrees | An absent store is seen the same way, and a configured one that is stopped counts as absent (point 7 of the design) |
| `docs/architecture/plugin/rib-storage-design.md` | When a family and an instance are complete | page this spec changes | "When no instance defers," | departs | An instance that comes back during its hold is announced also then (invariant 12). See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | page this spec changes | "receipt, except for a refresh postponed for the End-of-RIB" | departs | The page made readiness and every settlement include the End of every refresh. A refresh whose BoRR is refused with `ErrEndOfRIBNotSent` now holds back neither (invariant 8). See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | page this spec changes; point 6 of the design | "a failure of one is no such obligation and holds up no settlement" | departs | The page kept the outcome of a final marker as an obligation until exact proof of its completion. A failed End-of-RIB request or report now leaves the replay owed, and its repeat does both again. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | page this spec changes; point 6 of the design | "the existing departure worker prunes the ended actor, whatever the result was" | departs | The page kept the obligation of an ended actor after an unknown final result. A session that ended owes no marker and no report. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | page this spec changes; point 12 of the design | "A lane that still owes a change wakes itself, so a quiet network leaves no client with a route that was rejected." | departs | The page said that the worker does not wake itself after a failure. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | page this spec changes; point 12 of the design | "A lane takes every UPDATE of its source at once until it is empty" | agrees | It is the lane of point 12 for an UPDATE of a source that just ended |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes; point 6 of the design | "A timer does the same while a replay is owed" | departs | The page said that only a new session of the client starts another replay. Settlements and a timer do too. See `### Documents departed from` |
| `docs/architecture/bgp/replay-cursor.md` | Family-scoped Adj-RIB-In replay paging | page this spec changes; point 13 of the design | "A page of either form can name a source in `undecided`." | agrees | The owner reads such a page again, and the pass inside a transaction does not |
| `docs/architecture/forward-congestion-pool.md` | A change of the import policy and what waits | page this spec changes; invariant 16 | "It does not wait for what a hold keeps in overflow" | agrees | It is point 13 |
| `docs/architecture/forward-congestion-pool.md` | A change of the export policy and what waits | page this spec changes; invariant 17 | "What becomes of it depends on the policy in force when the worker reaches it" | agrees | It is point 14 |
| `docs/architecture/behavior/peer-lifecycle.md` | In-place import invalidation (RFC 8212 D-2) | page this spec changes; invariant 16 | "the join does not wait for what a hold keeps in the client's queue" | departs | The page joined every Established destination's writer behind its whole queue. See `### Documents departed from` |
| `docs/architecture/behavior/peer-lifecycle.md` | Configuration restore admission | page this spec changes; invariant 16 | "not drain a change that waits behind the replay fence of a client" | departs | The page drained all resulting destination writes. What a fence keeps was admitted by the policy that runs. See `### Documents departed from` |
| `docs/architecture/core-design.md` | Policy address-group resolution and `ConfigReads: ["policy"]` | page this spec changes; invariant 17 | "It does not wait for the forwards that a hold keeps in the client's queue" | departs | The page drained every queued forward before the withdrawals of a reject. See `### Documents departed from` |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | page this spec changes; point 14 of the design | "Rolled-back reloads discard staged peers and send no UPDATEs, except to a peer that is owed the routes of a source left out during the transaction" | departs | The page had no exception. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | page this spec changes; point 14 of the design | "The end of the transaction queues that pass, accepted or not" | departs | The page said that rolled-back reloads send nothing, without an exception. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | What a bound write waits for | page this spec changes; point 12 of the design | "The earlier writes that can go out now, for 5 seconds at most. It is then written" | departs | The page put such a request behind everything that was queued for the client. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Shutdown | page this spec changes; point 12 of the design | "The SDK calls it once, when the event loop has ended for whatever reason and before it joins that handler." | agrees | `bgp-rr` ends the calls of its event handler in that function |
| `docs/architecture/route-selection.md` | AIGP session policy | page this spec changes; point 16 of the design | "The metric feed is mandatory: a refused or half-written poll, or an engine that answered" | departs | The page said "Failure of the mandatory metric feed terminates the subprocess connection." One late answer no longer does. See `### Documents departed from` |
| `docs/architecture/route-selection.md` | Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2) | page this spec changes; point 16 of the design | "The plugin keeps running and polls again." | departs | The page said "A revision-feed failure raises a bounded error report before closing the plugin, retaining the feed's mandatory-dependency behavior." Point 16 ends that for a late answer. See `### Documents departed from` |
| `docs/architecture/forked-route-install.md` | Scope | page this spec changes; point 16 of the design | "such a failure: the plugin keeps its connection, its routes and its cached distances" | departs | The page said that "a failed live poll closes the plugin connection", a late one included. See `### Documents departed from` |
| `docs/architecture/forked-route-install.md` | A sink per installer, not a remote Loc-RIB | page this spec changes; point 16 of the design | "the wait on its own side (`routeClient`), also for the VRFs that run no BGP." | agrees | It is point 16. The sink stays as it is for every other plugin |
| `docs/architecture/forked-route-install.md` | One BGP event sends its routes together | fact the design rests on | "delivery that fails once stays failed until the plugin restarts." | agrees | It is why a long outage can leave the plugin reported as failed although it runs (point 16) |
| `standards/rfc/short/rfc4271.md` | Compliance Checklist | contract requirement | "[RFC4271-9.1.2-4] [MUST] If either the immediate next-hop or the IGP cost to the NEXT_HOP (where the NEXT_HOP is resolved through an IGP route) changes, Phase 2 Route Selection MUST be performed again. (§9.1.2)" | agrees | The first answered poll with a changed revision selects again. The RFC sets no time, and an outage can delay it by up to about 75 seconds (point 16) |
| `docs/guide/graceful-restart.md` | A plugin does not finish a removal | page this spec changes; invariant 15 | "`bgp-gr` asks again after 1 second." | agrees | It is invariant 15 |
| `docs/architecture/plugin/rib-storage-design.md` | Route-server optional replay read failure | page this spec changes | "It does suppress the End-of-RIB request and the readiness report of the original destination" | departs | The page said that a failed read suppresses neither. The FlowSpec rules still go out, but the replay is not reported as ready (invariant 13). Only a replay with an absent store is. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | page this spec changes | "any other failed read, the FlowSpec rules still go out, with no End-of-RIB request and no report" | departs | The page said "End-of-RIB and readiness continue." The same change for the reflector. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Original source catch-up before cold membership | page this spec changes | "end the replay with no page, no End-of-RIB request and an error" | departs | The page called a refused question of the route server an optional read failure, which it reported as done. A refused question and one that stays pending now end the same way. The FlowSpec rules go out, and Ze's own marker leaves when the fence falls. The reflector also waits for the store's position. See `### Documents departed from` |
| `docs/architecture/plugin/plugin-system.md` | RS cleanup admission and settlement | page this spec changes; point 6 of the design | "Its combined settlement function uses the applied request's work deadline to join departures, UPDATE/validation workers" | departs | At commit `df396f30ed` the list went on with "superseded replay lifetimes". The settlement of `bgp-rs` now joins no replay: a replay has no total limit, so the purge could be refused for minutes. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector original sessions and retained membership | page this spec changes; point 6 of the design | "after already admitted cached, native and deferred output has joined. The registered event-settlement callback joins" | departs | At commit `df396f30ed` the callback joined "admitted and superseded peer-UP replays" first. The settlement of `bgp-rr` now joins no replay, for the same reason. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Route-server optional replay read failure | page this spec changes; point 6 of the design | "seals exact current admission; the off-loop callback joins workers," | departs | At commit `df396f30ed` the callback went on to join "superseded replays". It joins none now, for the same reason. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | page this spec changes; the decision on held clients (point 12) | "The exception is an announcement of a source whose session has ended." | agrees | A validation relay for a held client costs its lane nothing. Only the announcement of a retained source waits, in the lane of that client alone |
| `standards/rfc/full/rfc4271.txt` | 3. Summary of Operation | definition the design rests on; the summary has it in "Initial data flow (§3)", with no requirement id because it has no level | "The initial data flow is the portion of the BGP routing table that is allowed by the export policy, called the Adj-Ribs-Out (see 3.2)." | agrees | So the routes of the fence owners are part of the initial update (invariant 1) |
| `standards/rfc/short/rfc7313.md` | Compliance Checklist | contract requirement | "[RFC7313-4-6] [MUST NOT] For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor. (§4)" | agrees | Invariant 8: the refresh waits for the marker, and the marker does not wait for the refresh |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | page this spec changes | "Initial readiness follows the final writer receipts of the keys that were current when the Session came up" | agrees | The first keys and the aggregates are what the report covers |
| `docs/architecture/plugin/rib-storage-design.md` | When a family and an instance are complete | page this spec changes | "Neither the instance nor one that feeds it defers any family" | agrees | The reactor reads this event, and an instance that defers nothing meets the condition |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on | "As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time. For plain graceful restart, no timer was found in BIRD that ends the stale routes once the session is back. Its long-lived stale timer does go on after the return (the row of 2026-12-30 on that timer)." | agrees | It shows what a late marker still changes at a helper |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on | "A neighbor that comes up after the route selection deferral of a restarted router ended gets the selected table and then the End-of-RIB, from FRR 10.7.1 and from BIRD 3.4.1." | agrees | Ze does the same in every session |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on | "No time limit was found in FRR 10.7.1 or BIRD 3.4.1 after which the End-of-RIB leaves before the queued routes. The limit is on the session, which ends when no message could be written for twice the hold time. A slow neighbor that goes on reading gets the marker late." | agrees | A slow neighbor gets the marker late from Ze too. Ze's one limit is for an owner that stopped |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on | "As helpers, FRR 10.7.1 and BIRD 3.4.1 act on an End-of-RIB whether or not a route came before it: the stale routes that are left go. Later routes are ordinary updates, so a prefix with no other path can be lost in between." | agrees | It is the outage that this spec ends |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | contract requirement | "[RFC4724-4-1] [MUST] The End-of-RIB marker MUST be sent by a BGP speaker to its peer once it completes the initial routing update (including the case when there is no update to send) for an address family after the BGP session is established. (Section 4)" | agrees | Invariants 1 and 13, in every session: an owner reports a complete replay only. After a failed one the marker leaves 150 seconds later, when what Ze could send is out |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | contract requirement | "[RFC4724-4.2-9] [MUST] The Receiving Speaker MUST send the End-of-RIB marker once it completes the initial update for an address family (including the case that it has no routes to send) to the peer. (Section 4.2)" | agrees | Invariant 1. Who restarted makes no difference |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | contract requirement | "[RFC4724-4.1-7] [MUST] Once the initial update is complete for an address family (including the case that there is no routing update to send), the End-of-RIB marker MUST be sent. (Section 4.1)" | agrees | Invariants 1, 4, 5, 10 and 13. The fence cuts no replay that still works: `bgp-rs` and `bgp-rr` give up 30 seconds before it can fall. A replay with a failed read is not reported, so the marker does not follow it at once. The exception is invariant 11: the hold ends 30 seconds after the longest bound also when `bgp-rib` still selects, and routes selected later then follow the marker, with a warning. `RFC4724-4.1-8` asks for such an upper bound. An `establish-wait` that the operator wrote for a cold start does the same (AC-6 (d)) |
| `standards/rfc/short/rfc4724.md` | Compliance Checklist | contract requirement | "[RFC4724-4.2-11] [MUST] Once the End-of-RIB marker for an address family is received from the peer, it MUST immediately remove any routes from the peer that are still marked as stale for that address family. (Section 4.2)" | agrees | Why an early marker costs the helper its routes |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | decision of 2026-12-04 | "The RIB owes no order between different prefixes it sends together" | agrees | The first keys leave before later ones, in no order among themselves. No test here asserts an order between two prefixes |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission" | agrees | Changes no next hop |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-11-30 | "A condition-flip rebuild of a direct row" | agrees | Changes no replay write and no receipt |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | A held change leaves later, with the attributes that the export chain gave it. No step here adds or removes a community |
| `docs/architecture/update-building.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped" | agrees | The GR egress filter runs before a change is queued, as for each forward. The queue keeps its output as it is |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start interfaces first, then configured SSH independently of BGP" | agrees | The hold keeps back the first routes of BGP sessions, which are up by then. SSH waits for no session and for no marker |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start eligible routing protocols in ascending order" | agrees | The hold begins inside BGP once BGP starts, and reads no distance. It moves the start of no protocol |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Start configured SSH without waiting for VPP firewall programming" | agrees | Touches neither SSH nor the firewall |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-13 | "Stagger eligible routing protocol starts by one second" | agrees | BGP waits for `selection-complete` of its own `bgp-rib` alone, and only with its first routes. No other protocol is awaited, and none waits for the hold |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Measure one second between the beginnings of successive protocol applies" | agrees | The hold runs on its own timers after BGP applied its configuration, so it does not lengthen that step. What a reload does to a running hold is child 1's rule |
| `docs/architecture/hub-architecture.md` | Design decisions | decision of 2026-12-14 | "Order BGP in the routing configuration apply sequence" | agrees | Reads no RIB distance, and makes no difference between internal and external neighbors |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Reads and writes no backup and no saved filter record |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Adds no step to a restore. To the hold and the fence, a restored configuration is a reload like any other |
| `docs/architecture/storage-backends.md` | Design decisions | decision of 2026-12-01 | "Keep the BGP graceful-restart marker beside the database" | agrees | That marker is the record of a planned restart on disk. The marker of this spec is the End-of-RIB on the wire. The spec stores nothing, and acts on a restarting start only as child 1 found it |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-01 | "Record the exact count, latest reason and time" | agrees | Adds no refusal class |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | decision of 2026-12-29 | "When next-hop self resolves to an IPv6 address for an IPv4 nlri add route" | agrees | Changes no encoding |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux" | agrees | Programs no data plane |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is refused at daemon start as well as at commit" | agrees | Adds no refusal of a configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation" | agrees | Touches no firewall |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "Every data-plane selector names the plane it programs" | agrees | Adds no selector |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter" | agrees | Changes no export chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "next-hop intent exposed in two authoring" | agrees | Changes no export chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "are BGP engine steps compiled into `policychain.Chain`" | agrees | Changes no export chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "use standard last-write-wins folding" | agrees | Changes no export chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "support both IPv4 (attr 3) and IPv6/MP_REACH" | agrees | Changes no export chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "applies only to forwarded routes and preserves the originator-chosen next" | agrees | Changes no export chain |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-23 | "is published through one queryable implied-filter seam" | agrees | Inserts no filter |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes" | agrees | The hold has a limit, and the marker keeps no route back, so no start hangs |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-26 | "is superseded for the start" | agrees | Adds no refusal at start |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-29 | "The essential services, which are the interfaces, the firewall, the FIB" | agrees | Changes no boot verdict |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "Each plugin registers its own implied entry in" | agrees | Changes no registration of a plugin |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "ze keeps only the management plane running" | agrees | Changes no boot failure path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-14 | "Keep existing plugin failure handling." | agrees | The exit of a fence owner is handled as today. A `bgp-rib` that does not answer is bounded and reported, and is not restarted |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-30 | "reaches the peers without the reactor lock" | agrees | The new subscriber keeps to the same rule: it takes the lock of one hold and never `r.mu` |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-18 | "The two reactor commands that write to a peer's session under the reactor" | agrees | The marker waits with no lock held |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "An incomplete BGP peer definition" | agrees | A peer that does not start is not awaited, as child 1 says |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-01 | "retries every BGP neighbour whose effective definition requires" | agrees | A replaced neighbor gets a new session, and every session has the same order |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-04 | "are leaf-lists, so the config editor adds, removes and places one member" | agrees | Changes no configuration |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-11-28 | "Table-0 MPLS ingress pushes flow through `locrib` and `sysrib`" | agrees | Changes no Loc-RIB path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-09 | "authorization profiles that `docs/guide/authorization.md` promises" | agrees | Changes no authorization |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-11 | "A BGP prefix-list entry may name an address group" | agrees | Changes no policy |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-22 | "Ze accepts by default a second BGP session whose neighbor presents" | agrees | The wait belongs to one session and reads no router-id |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-23 | "Ze never starts with a policy route" | agrees | Touches no policy route |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-24 | "When startup refuses the configuration text itself" | agrees | Changes no start path |
| `docs/architecture/core-design.md` | Design decisions | decision of 2026-12-27 | "By default a long-lived stale route is to be withheld from every BGP" | agrees | Changes when the marker leaves, not which routes go |
| `docs/architecture/route-selection.md` | Design decisions | decision of 2026-11-28 | "resolves next hops against directly connected networks" | agrees | Changes no election |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "keeps the line intact and places an inline" | agrees | Changes no display of a configuration |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path" | agrees | BGP already registers that it receives `selection-complete` |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "replaces the destinations its messages have by registration" | agrees | A `bus` block that keeps the deferral-bound event from `bgp-rib` is AC-6 (a) |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "limits who may address a participant" | agrees | Adds no destination |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "A send and a receive allow-list of message names" | agrees | Adds no message name |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "compile into one filter per participant" | agrees | Adds no filter |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "The bus does not arbitrate between participants" | agrees | The reactor counts the processes that got the event and picks none |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-23 | "One display shows every registered default beside what the operator" | agrees | Adds no implied relation |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-11-24 | "Keep allowing plaintext gNMI on loopback" | agrees | Touches no listener |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-22 | "REST, gRPC and gNMI give no access to a caller that did not log in" | agrees | Touches no login |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-04 | "Route distribution that is not normal BGP distribution is controlled on" | agrees | A neighbor with `rib from disable` gets the same routes. `bgp-rib` still reports for it, with nothing to send |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "An origin NLRI that carries an explicit `path-information`" | agrees | Changes no rail of a route |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-08 | "The dissemination role graph is compiled once per input generation" | agrees | Compiles no graph |
| `docs/architecture/api/architecture.md` | Design decisions | decision of 2026-12-14 | "commits its recorded changes (delta against its starting configuration)" | agrees | Changes no commit |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-23 | "Every engine operation names the message it carries" | agrees | Adds no operation |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-25 | "never drops events on queue overflow" | agrees | The design relies on it: the peer-up event, the End-of-RIB and the bound that were sent to an owner arrive |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-11-28 | "a plugin that only an optional dependency edge loads" | agrees | An owner that is not loaded is not waited for. With no `bgp-rib` the hold behaves as today, or ends at its limit (R-2) |
| `docs/architecture/api/process-protocol.md` | Design decisions | decision of 2026-12-06 | "mints one internal, non-wire boolean grant" | agrees | Adds no grant |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-08-21 | "a command path names the subject and stops" | agrees | Adds no command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-30 | "It may narrow that answer, extend it, transform it, or deliver it somewhere" | agrees | Adds no pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-01 | "reserve storage for its restart marker before it is needed" | agrees | That marker is the record on disk, which child 1 owns. It is not touched |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "renders its scalar key-value block above" | agrees | Changes no layout |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "`show bgp peer` and `show bgp family` are retired into `show bgp`" | agrees | Adds no peer view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-06 | "no `request interface` command" | agrees | Adds no `request` command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | Touches no interface command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "Each operational subject owns one rich, logically nested data tree" | agrees | `show bgp update-delay` keeps its fields. One value of `reason` is new |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "are standard pipe commands across subjects" | agrees | Adds no pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-07 | "fits the terminal horizontally" | agrees | Changes no rendering |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-08 | "Identity-keyed maps no longer exist in" | agrees | Adds no answer |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-11-24 | "holds the configured peer name (for example" | agrees | Changes no peer row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "Uniform route payload shape and pipe lookup" | agrees | Changes no route row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "declares one default selector: one of its" | agrees | Adds no selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "names a view that command registers" | agrees | Adds no view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-09 | "A word left over after a command's declared grammar" | agrees | Changes no grammar |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the type of the key's value, and has its default key" | agrees | Adds no key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "the value is a registered BGP address-family name only" | agrees | Adds no key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-13 | "Ze owes no backward compatibility to its own earlier command spellings" | agrees | Changes no spelling |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-10 | "A command may not register a view" | agrees | Adds no view |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-11 | "A configured object whose name is the word of a child command" | agrees | Adds no child command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is an IP form and only an IP form" | agrees | Changes no selector |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-12 | "is pre-processing: it narrows the command's own data" | agrees | Adds no pipe operation |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "The BGP peers are their own subject" | agrees | Changes no peer command |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the peer rows themselves, a list, not the overview record" | agrees | Changes no peer row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "answers the BGP summary as the summary command of the other NOSes does" | agrees | Changes no summary |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-14 | "the state cell of each peer of" | agrees | Changes no summary |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-15 | "A transition row of" | agrees | Changes no history row |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-17 | "every displayed CLI table heading is plain English" | agrees | The new word is lower case, joined by hyphens, with no abbreviation |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "the default key is `name`" | agrees | Adds no key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "we also want to be able to filter per the destination ip (ip)" | agrees | Adds no key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects peers in remote AS 65001" | agrees | Adds no key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-19 | "selects a configured name only" | agrees | Adds no key |
| `docs/architecture/api/commands.md` | Design decisions | decision of 2026-12-21 | "A named commit holds announcements through its own action" | agrees | `request commit eor` asks for a marker, which is written as today |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "The short form at the edge of the tree is a screen display only" | agrees | Changes no configuration |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-04 | "A list the printer groups into one multi-entry block" | agrees | Changes no configuration |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A validation hint whose line is the line that opens a context" | agrees | Changes no editor |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-05 | "A deactivated list entry never shares its key" | agrees | Changes no configuration |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-08 | "refuses a config name the folder's store holds as a stored config" | agrees | Changes no editor |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-18 | "of a BGP peer, a group and a dynamic group holds `password` alone" | agrees | Changes no configuration |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-23 | "an address belongs to the peer or to the group, never to both" | agrees | Changes no configuration |
| `docs/architecture/config/syntax.md` | Design decisions | decision of 2026-12-25 | "A duplicate watchdog route, or a watchdog route of an address family Ze" | agrees | Changes no start of a peer. `bgp-watchdog` is no fence owner, so the marker does not wait for it |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "use/store the hash of the yang we pre-compiled" | agrees | Three YANG descriptions change, and their generated files are made again |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-01 | "A fresh download generates the built-in YANG cache" | agrees | Commits no generated file |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-02 | "follow shell key conventions" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-10-12 | "The settings a client gives feature X (the BFD timers or the BFD profile" | agrees | Adds no setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Move them together with BGP BFD into BFD's compound-gated augment" | agrees | Adds no setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-11-24 | "Standardize all BFD clients on the BGP form" | agrees | Adds no setting |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "A session editor (SSH, attached console) offers adoption when it opens" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "The adoption offer is by identity (account and origin)." | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Adopting requires the `config set` permission" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-08 | "Only the sessions of the same user and the same origin are offered" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-09 | "The config editor's session verbs are verb first" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "The allow and deny source lists of a service are checked by the service" | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "WireGuard, whose socket the kernel holds, offers the same allow and deny" | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is Ze's one named list of addresses and prefixes" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "that names an empty address group is refused at commit" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "One keyword, `none`, may stand alone in any address list and means nobody" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "whose own address list is the literal `[ none ]` is accepted" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-11 | "is superseded where it refuses a blocking rule naming a group" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Every named definition a config references by `@name` lives under `policy`" | agrees | Touches no named definition |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group names each source of its members by the form" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A list may name a defined empty group alongside other members." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Keep `address-group` with `cidr`, `port-group` with `port`" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "is refused even beside usable literals or groups" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "The longest matching prefix wins across service" | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Equal-length matches on both service lists deny access." | agrees | Touches no source list |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "A management access change that would lock out the committing session" | agrees | Touches no management access |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Protect the entire `policy` root against data-plane pruning at startup." | agrees | Prunes nothing |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Investigate chained set lookups and XFRM marks" | agrees | Touches no IPsec policy |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "An address group has at most one membership source among" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "accepts HTTP and HTTPS without a scheme warning" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Use the group-level `invert yes` modifier for the complement" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-12 | "Refuse inversion on an empty placeholder or explicit `none`." | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-14 | "The 2026-12-12 row above is narrowed under the Linux `nf_tables`" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "beside `address-group`, `port-group`, `interface-group`, `mark-group`" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-18 | "as a 6th mutually exclusive firewall-augmented membership source" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-20 | "The two 2026-12-18 rows above are superseded where they add" | agrees | Touches no address group |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "When the same YANG structure or type is needed in two places" | agrees | Adds no YANG node |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-21 | "for IS-IS and OSPF key references" | agrees | Adds no YANG node |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Every service that contacts a configured server states the source address" | agrees | Contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "is set on each server, not once for the service" | agrees | Contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "It contacts no outside service, a DNS or whois server for example" | agrees | Contacts no server |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "An IPsec peer that Ze connects to follows the source address rule" | agrees | Touches no IPsec peer |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-22 | "Completion lists the well-known public DNS servers" | agrees | Changes no completion |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "On a service that binds its own listeners" | agrees | Touches no listener |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-24 | "root protection row above stands with the earlier-configuration start" | agrees | Changes no start path |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "The shared draft of the session editor keeps the full text of every" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Pending changes carry no numbers" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When Ze cannot tell what the operator meant" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "An entry renamed, saved, and renamed again shows as two pending changes." | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "When you delete an entry in which a colleague had saved an edit" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "clears a shared draft that Ze cannot read" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "confirms a discard that Ze stopped" | agrees | Changes no editor |
| `docs/architecture/config/yang-config-design.md` | Design decisions | decision of 2026-12-27 | "Resuming a session that clashes with the current one" | agrees | Changes no editor |
| `docs/architecture/meta/role.md` | Design decisions | decision of 2026-12-07 | "an OTC Attribute a route already carries is never rewritten or stripped" | agrees | Changes no attribute |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-04 | "answers a route refresh the way ExaBGP does" | agrees | Such a neighbor is answered by the reactor, as today |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-03 | "Use the 5.0 format for API 4 neighbor inspection." | agrees | Changes no format |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | A script creates routes and declares no fence, so the marker does not wait for it |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-12-05 | "The routes of a migrated ExaBGP script skip the RIB" | agrees | The marker waits for no script |
| `docs/architecture/exabgp-bridge.md` | Design decisions | decision of 2026-11-27 | "ExaBGP wrapper endpoints request `base64`" | agrees | Changes no format |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-01 | "starts each declared external program in query mode" | agrees | Starts no program |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | decision of 2026-12-25 | "runs as one VRF-aware process serving all network instances" | agrees | One `bgp-rib` answers for every instance, and each hold reads the event of its own |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "A peer filtered by IRR does not start until its list is downloaded." | agrees | Such a peer can come up after the hold, and its session has the same order |
| `docs/architecture/bgp/filter-irr.md` | Design decisions | decision of 2026-12-22 | "Lists refresh at the configured interval." | agrees | Touches no list |
| `docs/architecture/aaa-tacacs.md` | Design decisions | decision of 2026-12-22 | "A RADIUS or TACACS+ server that stops answering" | agrees | Touches no login |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-02 | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | Suppresses no route: only the marker waits |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-22 | "runs the first flip immediately, then coalesces bursts behind a per-peer" | agrees | Changes no re-advertisement |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "is the candidate family toward the peer whose answer changed" | agrees | Changes no re-advertisement |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-11-30 | "A peer's link scope is published by the watch fan-out" | agrees | Touches no link scope |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "A commit that removes an address BGP uses is refused." | agrees | Changes no commit |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | decision of 2026-12-24 | "The loss of its local address does not stop an established session." | agrees | A dormant peer that comes back has a new session with the same order |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-11-22 | "use symmetric `short-lived` and `long-lived` containers inside" | agrees | Changes no configuration |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Whenever a setting has an environment variable, precedence is strictly" | agrees | Adds no variable |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Configuration settings remain in their own configuration blocks" | agrees | Adds no setting |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "When two overlapping environment keys are set for the same setting" | agrees | Adds no variable |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "An environment-only bootstrap variable" | agrees | Adds no variable |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Syslog accepts hostnames as well as addresses" | agrees | Changes no log output |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "Logging configuration lives under" | agrees | Adds no log subsystem |
| `docs/architecture/config/environment.md` | Design decisions | decision of 2026-12-24 | "supports multiple syslog hosts" | agrees | Changes no log output |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-23 | "checks only the kernel capabilities it actually requires" | agrees | The new scenarios name the ones of `fib kernel` alone |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "End the historical 4.2 api-flow comparison" | agrees | Its routes come from a script, and the marker does not wait for the script |
| `docs/architecture/testing/interop.md` | Design decisions | decision of 2026-11-30 | "Repair the scoped VPN helper startup race in spec #4" | agrees | Touches no such fixture |
| `docs/architecture/rib/unified-locrib.md` | Design decisions | decision of 2026-12-16 | "The RIB code the reactor code are based on the same commit compile" | agrees | Both halves change in one commit |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-23 | "installs it on the running listener at that reload" | agrees | Touches no certificate |
| `docs/architecture/fleet-config.md` | Design decisions | decision of 2026-11-25 | "Allow first provisioning and later edits from the device" | agrees | Touches no fleet surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "No default: refuse to start Looking Glass unless auth-mode" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Login form + session cookie" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Gate the JSON API under the same per-user authentication" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-24 | "Enforce each authenticated user's RBAC profile" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "is sent to the login page and returned to the page it asked for after" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The shared-secret authentication mode, and the leaf that holds its value" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The looking glass is a public service that needs neither TLS" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-11-30 | "The RFC 8522 API follows the same rule as the rest of the looking glass" | agrees | Touches no web surface |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "The daemon's own web editor passes on the audit text of a discard" | agrees | Changes no editor |
| `docs/architecture/web-interface.md` | Design decisions | decision of 2026-12-29 | "writes an audit row, forced or not" | agrees | Changes no editor |
| `docs/architecture/cli/command-completion.md` | Design decisions | decision of 2026-12-10 | "completes its value from that declaration" | agrees | Adds no key |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-11 | "a list fed by DNS names becomes a member source of" | agrees | Touches no address group |
| `docs/architecture/address-group-owner.md` | Design decisions | decision of 2026-12-14 | "Move the bounded change log for sourced address groups" | agrees | Stores nothing |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-08 | "The token-position rule for operational commands stays unchanged." | agrees | Adds no command |
| `docs/architecture/cli/command-namespacing.md` | Design decisions | decision of 2026-12-01 | "The BGP Egress Peer Engineering and link-state exporter configuration paths" | agrees | Changes no configuration |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "rule must declare an explicit disposition" | agrees | Touches no policy route |
| `docs/architecture/policyroute/policy-routing.md` | Design decisions | decision of 2026-12-27 | "run in the order they are written, as firewall terms do" | agrees | Touches no policy route |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-14 | "Ze itself never reads or uses `resolv.conf` at runtime on any platform" | agrees | Resolves no name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Ze CLI commands obtain their DNS servers from the local Ze configuration" | agrees | Resolves no name |
| `docs/architecture/resolve.md` | Design decisions | decision of 2026-12-24 | "Local CLI DNS configuration lives in the standard `ze.conf`" | agrees | Resolves no name |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-12 | "Static policy groups hold values without per-entry expiry." | agrees | Touches no firewall |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "All firewall tables referencing a dynamic policy group share its learned addresses." | agrees | Touches no firewall |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-13 | "Refresh the shared expiry of a learned address on each successful insertion." | agrees | Touches no firewall |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "Chains sharing a dynamic group sit in one" | agrees | Touches no firewall |
| `docs/architecture/firewall/table-ownership-and-shutdown-flush.md` | Design decisions | decision of 2026-12-14 | "group entries and remaining timeouts across unrelated firewall reloads" | agrees | Touches no firewall |
| `docs/architecture/ike/ipsec-7-ikev2-engine.md` | Design decisions | decision of 2026-12-18 | "runs inside the daemon only, for now" | agrees | Touches no IPsec. The BGP plugins of this spec run in either form |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-19 | "is a dependent gate of `ze_bgp`" | agrees | Adds no gate |
| `docs/architecture/plugin/feature-gates.md` | Design decisions | decision of 2026-12-21 | "Every shipped optional feature is default-on and compile-out-able" | agrees | Adds no feature. The changes to the SDK and to the plugin server name no BGP plugin, so a build without `ze_bgp` still links |
| `docs/architecture/provisioning/image-server.md` | Design decisions | decision of 2026-12-22 | "An enabled image server names the interfaces it listens on" | agrees | Touches no listener |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "An install of Ze that is not a package lives under /usr/local" | agrees | Changes no install |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The launcher runs the latest installed version" | agrees | Changes no install |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The systemd unit that ze install systemd writes runs the launcher." | agrees | Changes no install |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Old versions are kept: installing a version removes no other." | agrees | Changes no install |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "The version commands take the spelling the CLI grammar requires" | agrees | Adds no command |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "There is no install.sh." | agrees | Changes no install |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "Ze does not require root to run." | agrees | Changes no privilege |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-11-28 | "A first-release version directory holds ze alone" | agrees | Changes no install |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-06 | "On vendor Linux kernels, the generated ze.service unit" | agrees | Loads no kernel module |
| `docs/architecture/cli/plugin-modes.md` | Design decisions | decision of 2026-12-30 | "VPP is supported in the first release alongside the Linux kernel dataplane" | agrees | The marker and its order do not depend on the data plane, so a router that forwards through VPP gets both |
| `docs/architecture/behavior/peer-lifecycle.md` | Design decisions | decision of 2026-09-18 | "We will not wait for peers to have sent us EOR for sending ours." | agrees | Ze's End-of-RIB waits for the routes of Ze's own table (RFC 4724 Section 4), and never for a process that only creates routes. It waits for no End-of-RIB of a neighbor, except through a startup hold: after a deferred start it also follows the route selection (invariants 10 and 11), and that selection waits for the neighbors, a wait that child 1 owns. The row's "It forbids" cell leaves alone that wait after a restart of Ze, and the hold of an operator who wrote `max-delay` |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Proactive dataplane drift sweep interval is configured by YANG leaf" | agrees | Adds no drift sweep and no YANG node |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "drift checks compare `missing`, `extra`, and `mismatch`" | agrees | Changes no drift check |
| `docs/architecture/diagnostics/production-diagnostics.md` | Design decisions | decision of 2026-12-31 | "Dataplane drift checks use one subsystem name per dataplane owner" | agrees | Registers no drift subsystem |
| `docs/architecture/plugin/component-boundaries.md` | Design decisions | decision of 2026-10-21 | "a package imports a component or a plugin only to use its service, never to read that component's config" | agrees | The reports and the selection events cross the plugin protocol, and the replay budget that the reactor and the owners share is a value of `internal/core/bgp/ribevents`. This design needs no import of a component or a plugin to read its configuration |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- A BGP session becomes Established: the peer-up event reaches each fence owner with the token of the session
- After a deferred start: the End-of-RIB of each awaited neighbor, as wire bytes, or the timer of the bound

### Transformation Path
1. After a deferred start only: the last awaited marker is decoded in the reactor and the rule of the hold is met. The same marker reaches `bgp-rib`, which selects, publishes and sends `selection-complete`. Both facts are there, so the hold ends.
2. `sendInitialRoutes` writes Ze's own table and opens the queueing gate.
3. Each fence owner sends its first routes, `bgp-rib` its aggregates too, and then the session-ready report.
4. The last report lowers the replay fence. Parked live changes go out, and the markers of all families join the forward queue behind the first routes.
5. The neighbor reads the table, then one End-of-RIB for each family. A helper drops what Ze did not send again.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `bgp-rib` → reactor, the selection | `bgp-rib/selection-complete` on the event bus, internal or forked | No |
| Fence owner → reactor, the first routes | `request peer <addr> plugin session ready session <token>` | No |
| Ze → neighbor | UPDATE messages, then the End-of-RIB of RFC 4724 Section 2 | No |

### Changed-Wire Census

**Search evidence:** `internal`, `cmd`, `pkg`, `test` and `scripts` were searched for
`ribevents.SelectionComplete.`, `EventSelectionComplete`, `selection-complete`,
`plugin session ready`, `peers-converged`, `UpdateDelayReasonNotReleased` and
`initialSyncEOROwed`, in every kind of file, Go, `.ci`, YANG, shell and Python
included. Positive control: the known reader
`internal/plugins/fib/kernel/fibkernel.go` and the known sender
`internal/component/bgp/plugins/watchdog/server.go` were both found. The bytes of no
BGP message change: the moment of the End-of-RIB changes, one value of `reason` is new, and
`bgp-rr` fills an argument of a request that `bgp-rs` fills today. `internal` and `pkg` were
also searched for the readers of a declared command timeout (`CommandTimeoutCeilingSeconds`,
`cmd.Timeout`): `bgp-adj-rib-in` fills that field for two commands. The two new values
between Ze and a plugin were searched for in the same trees by `undecided`,
`ReplayPage.Undecided`, `SelectedFailureEndOfRIBNotSent` and `ErrEndOfRIBNotSent`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `selection-complete`, by instance | writer | `internal/component/bgp/plugins/rib/selection_completion.go` `emitSelectionComplete` | The one producer | Form preserved. Sent also for the instances of invariant 12 |
| `selection-complete`, by instance | reader | The reactor, for the hold of that instance | New reader. `internal/component/bgp/plugin/register.go` already registers that BGP receives the message | Change: a third reader |
| `selection-complete`, by instance | reader | `internal/plugins/fib/kernel/fibkernel.go` `selectionComplete`; `internal/component/bgp/retainedroutes/wait.go` `instanceComplete` | Both subscribe today | Preserve. The instance of invariant 12 is swept earlier than at the timer |
| `plugin session ready` report | writer | `bgp-rib` `signalSelectedReady` and `signalReplayReadyContext`; `internal/component/bgp/plugins/rs/server_handlers.go`; `internal/component/bgp/plugins/rr/rr.go`; `internal/component/bgp/plugins/adj_rib_in/rib.go`; `internal/component/bgp/plugins/watchdog/server.go`; external plugins, and `test/plugin/session-ready-contract.ci`, `test/plugin/initial-sync-barrier-raw.ci` | Each dispatches the command | Preserve the command and its token. The moment changes in `bgp-rib`, `bgp-rs` and `bgp-rr` |
| `plugin session ready` report | reader | `internal/component/bgp/reactor/peer.go` `SignalAPIReady` | It lowers the replay fence | Preserve. The marker waits for the same fact |
| End-of-RIB sent by Ze | writer | `internal/component/bgp/reactor/peer_initial_sync.go` `sendInitialRoutes`, `runQueuedTeardown`; `internal/component/bgp/reactor/forward_eor.go` `queueEndOfRIB` | The automatic marker, the marker before a queued teardown, and the ones a replay or a process asks for | Bytes preserved. The first changes its moment, the second is left out while an owner owes first routes, the third is preserved |
| End-of-RIB sent by Ze | reader | A neighbor: FRR, BIRD, another Ze (`internal/component/bgp/plugins/gr`) | Outside this router | Preserve. It arrives after the routes |
| `ingested-msg-id` of a replay page, and the `max-msg-id` cut of its request | page writer, request reader | `internal/component/bgp/plugins/adj_rib_in/replay_page.go` `replaySequencePage`, `replayFamilyPage`; `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` | Both exist today. A search for `ingested-msg-id` and `IngestedMsgID` in the same trees found no other writer | Preserve |
| `ingested-msg-id` of a replay page, and the `max-msg-id` cut of its request | page reader, request writer | `internal/core/bgp/ribevents/replay.go` `RelayReplay`; `internal/component/bgp/plugins/rs/server_handlers.go` `coversCut`; `internal/component/bgp/plugins/rr/rr.go` `replayForPeer`; `internal/test/fixture/plugin_fixture_rfc2545_condition_flip_linux.go` | `bgp-rs` uses both today. `bgp-rr` sends no cut and reads no position | Change: `bgp-rr` uses both. The others are preserved |
| `reason` of `show bgp update-delay` | writer | `internal/component/bgp/reactor/update_delay.go` `updateDelayReleaseReason` | A closed set of words | Change: one new word, `selection-not-reported` |
| `reason` of `show bgp update-delay` | reader | `internal/component/bgp/plugins/cmd/peer/update_delay.go`; `internal/component/plugin/coordinator.go`; `internal/test/fixture/ui_fixture_update_delay.go`; `internal/test/fixture/plugin_fixture_gr_restart_defers.go`; API clients | They pass the word on or compare it with one of the old ones | Preserve the old words. A client that knows only those sees a new one on the failure path alone |
| `commands[].timeout` of the plugin registration | writer | `internal/component/bgp/plugins/adj_rib_in/rib.go` `commandDecls` | It declares none today for the two commands that the owners read with | Change: both declare the replay budget, in whole seconds. The other commands declare none, as today |
| `commands[].timeout` of the plugin registration | reader | `internal/component/plugin/server/startup.go`, which turns it into a duration; `internal/component/plugin/stage1/stage1_validators.go`, which refuses more than an hour; `internal/component/plugin/dispatch/command_registry.go` `Register` | A command with no timeout gets 30 seconds | Preserve |
| `undecided` of a replay page | writer | `internal/component/bgp/plugins/adj_rib_in/replay_page.go` | New field, left out when no source is undecided | Change: new |
| `undecided` of a replay page | reader | `internal/core/bgp/ribevents/replay.go` `RelayReplay`, `RelayReplayFloor`, `RelayReplayFamily`, `RelayReplayInTransaction`, for `bgp-rs`, `bgp-rr` and `internal/component/bgp/reactor/policy_reload.go` | These four walks relay the pages of the store | Change: the first three read the page again, the last one names the source to its caller |
| `failure-cause` 2 of a `select-refresh` answer | writer | `internal/component/plugin/server/dispatch_selected_refresh.go` | The `update-route` answer already has the same refusal under a cause of its own | Change: new value, for a begin alone |
| `failure-cause` 2 of a `select-refresh` answer | reader | `pkg/plugin/rpc/selected_failure.go`, which turns it into `ErrEndOfRIBNotSent`; `internal/component/bgp/plugins/rib/rib_selected_first.go` `postponeRefreshLocked` | A reader that does not know a cause refuses the answer as an unknown outcome | Change: `bgp-rib` puts the refresh back in its queue |

### Integration Points
- The marker phase of `sendInitialRoutes` waits for the replay fence of its session.
- The reactor reads `selection-complete`, beside its subscription to `bus:participant-exit`.
- `request quiesce` names the owed replay and its owner before the owed marker (`syncOwed`), so its answer still says which process it waits for.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | The two signals are the bus event and the command that exist |
| No unintended coupling (components stay isolated) | Yes | The reactor names no plugin: it waits for an event and for whoever declared the fence |
| No duplicated functionality (extends existing, does not recreate) | Yes | The hold, the fence, the marker queue and the cut are extended. Nothing stands beside them |
| Zero-copy preserved where applicable (refs, not copies) | Yes | No UPDATE path changes. The first keys are a set of keys, with no route payload |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | The fence owners come from their declarations |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | The one new name is `selection-not-reported`. It joins the closed set of the reactor (`updateDelayReleaseReason`). The texts that list the reasons for a reader are named under `## Subsystems changed` |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | `selection-complete` of an instance comes after everything that the instance selected was given to the workers of its neighbors | `settle` reports a family after its reselection returned, and `takeCompletion` waits for every running one. A worker takes the current selection when its peer comes up | The marker leaves before some selected routes | `TestSelectionCompleteFollowsEveryKeyToTheWorkers` (`plugins/rib`). It was red with each of two breaks on 2026-12-30 on Linux: the family reported while a reselection runs, and a selected key not given to the worker | confirmed |
| A-2 | The Docker lab can restart Ze so that its OPEN has the Forwarding State bit set | Read: `preservesForwardingState` sets the bit from the configuration, a written `fib { kernel { } }` block, inside the window of a planned restart. It does not look at the kernel. `request restart` ends the process of the Ze container, whose network namespace would take the kernel routes with it | The helper keeps nothing, and the scenario proves nothing | A supervisor in the container starts Ze again, so the namespace stays. The scenario reads the kernel routes while Ze is down, and R and F in Ze's OPEN. Both scenarios passed on 2026-12-30 on Linux (amd64) | confirmed |
| A-3 | The higher of the store's position at the first page and the last UPDATE that `bgp-rr` had processed at the peer-up is a safe cut for `bgp-rr`. An UPDATE above it was processed by `bgp-rr` after the peer-up, so it goes to the new session on the live path. One at or below it is in the store once the store's position reached the cut, but for the late UPDATE of an ended source that `## Known Limitations` names | The cut is never below what `bgp-rr` had processed, whatever the store lacks. The store's position alone is not safe: `captureReplaySources` and `liveReplaySources` leave out a source that ended, and the engine tells `bgp-rr` of that end before the store (`sortByReverseDependencyTier`). `coversCut` closes the same gap in `bgp-rs` | A route is on neither path, and the neighbor misses it | `TestEveryUpdateReachesTheClientOnOneSideOfTheCut` (`plugins/rr`). It was red with each of three breaks: a cut one too low, a floor one too low, and a live path that skips the first UPDATE after it. `TestReflectorReplayEndsAtItsCut` covers the end of the replay | confirmed |
| A-4 | No functional test needs the marker before a route or before a time | Read: the five tests that commit 9c93f82bb4 loosened accept either order. The checker of `ze-peer` accepts a marker that comes early (`noteMisordered`). The other suites were not read | A test that has nothing to do with this work goes red | The plugin and encode suites ran in full on this work on 2026-12-30 on Linux. Each red test then ran again alone on this work, on a8a273f431~1 (before the hold) and on bd2ee6c66c~1 (before the marker). All but two are red on both older commits too. `rib-pipe-received-count-accounted` was green on both and is red on this work. It turned TACACS+ authorization on, with a server that refused the command by which `bgp-rib` reports `session ready`, so the End-of-RIB and the live changes left only when the replay fence fell, after 150 seconds. `lg-simulated-network` is red now and then on this work and on both older commits: at start Ze replaces each peer once, and refuses a connection that arrives in that moment from an address other than the configured one. That has nothing to do with the marker | broken 2026-12-30: for one test, `rib-pipe-received-count-accounted`. It is corrected: the test now gives its server the policy it needs |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | `bgp-rib` received the bound and never says that it selected. Every neighbor waits 30 seconds more than the longest bound | The new warning, and `reason` `selection-not-reported` | The limit of invariant 11 |
| R-2 | A plugin other than `bgp-rib` received the bound event, and no `bgp-rib` runs. The hold then waits for an event nobody sends | The same | The same limit |
| R-3 | An owner that never reports now delays the marker of every session by 150 seconds, and the live changes by 150 instead of 60. An external plugin with a wrong declaration does this. So does a TACACS+ server with no policy for the names of Ze's own plugins: it refuses the report of `bgp-rib`, and each neighbor waits 150 seconds | The replay-fence warning names the owner. For a refused report, `doctor-plugin-request-refused` names the plugin and the command | The limit of invariant 5. The plugin guide says what the declaration costs. `docs/guide/tacacs.md`, "Commands of Ze's own plugins", tells the operator what to permit |
| R-4 | One route that the engine refuses again and again keeps the report back, and then the marker is 150 seconds late | The same warning, and the report of the failed key that exists today | Today the same route keeps the live changes back for 60 seconds. The other routes do not wait |
| R-5 | The receive store does not catch up with a source within two minutes, or so late that the first page is not written by then. `bgp-rs` or `bgp-rr` gives up, and the neighbor gets no stored route of it. The marker leaves 30 seconds later, or 150 seconds after the last FlowSpec rule | The error that the owner reports, and then the replay-fence warning | No owner still works on stored routes behind the marker, because the wait and the first page share one budget (AC-12). The two minutes are the ones that the whole replay has today, so no neighbor gets fewer routes than today. The error names the repair, as today |
| R-6 | An ordinary replay to a slow neighbor takes long, so its live changes wait longer than the 60 seconds of today | The forward overflow of that neighbor grows | It is the order that the fence promises: today a live withdrawal overtakes the replayed announcement after 60 seconds. The forward pool keeps its own bounds |
| R-7 | A peer-up handler of an internal plugin never returns. No deadline ends that wait, today or after this change, so that neighbor gets no route and no marker | No line after "session established" for that neighbor | A forked plugin has 5 seconds (`ze.plugin.delivery.timeout`) and is then stopped. Unchanged here |
| R-8 | An aggregate that is slow keeps back the report of its session: each command may take 10 seconds | The replay-fence warning names `bgp-rib` | The limit of invariant 5. The commands end with the session |
| R-9 | A written `max-delay` of a fed instance no longer bounds its first advertisement | `show bgp update-delay` of the instance shows `holding` with every peer converged | The guide says it. The longest bound plus 30 seconds is the limit |
| R-10 | The marker is later than a limit the helper has. RFC 8538 Section 4.1 makes that timer mandatory for a helper that implements it, and suggests 180 seconds (`RFC8538-4.1-2`). FRR 10.7.1 has 360 seconds from the loss of the session. Ze as a helper has 360 by default, from the return of the session. With 180 seconds, the default bound of 120 leaves 60 for the restart and the table, and the 150 seconds of invariant 11 leave 30 | The helper logs that it removed stale routes | The routes of Ze that already arrived are not stale any more. One that has not arrived is lost until it does. The guide already says to keep `max-delay` below such a limit, and phase 4 adds the 180 seconds and the 30 that a hold can last longer |
| R-11 | One failed read now costs the client 150 seconds without the marker and without live changes, where today both leave at once. A store that refuses every read does this to every client that comes up. So does a `send` filter in the `bus` configuration that keeps the owner from learning the eligibility command, when the store holds routes from before the owner ran | The owner's error, and then the replay-fence warning | The limit of invariant 5. Today the marker tells such a client that it has the whole table, and it drops routes that Ze still has. Both messages name the fix |
| R-12 | The live changes of a client whose fence is up for minutes pile up in its forward queue, where today they are dropped. A client that reads slowly while many routes change can pass the bound of the pool, and Ze then ends its session | The forward overflow of that client grows, and the congestion warnings name it | It is the invariant of the pool: a current route is queued, or the session ends. The next session starts with a whole replay. A dropped change left the client with a wrong route and no word of it |
| R-13 | A change of the import policy joins the writer of each client. The live changes of a held client stay in its queue until its fence falls, so a join that waits for the whole queue runs out of its 30 seconds, and an ordinary commit is refused because one client is coming up | The refusal says that the destination writers did not settle, and names the client | Corrected by point 13: the join waits for what the writer can write now (`settlePeerForKey`), and the writer judges a waiting announcement by the outcome of the change. A client that does not read can still hold the join through the write in hand, up to its write budget of 30 seconds (AC-16) |
| R-14 | The outcome of a change of the import policy never comes, and what waits for it stays in the queue, with every later change behind it | The queue of the client grows after its fence fell | The wait ends when the change is accepted, or when each owner answered its undoing, a failed one included. A commit that gets no receipt after it was applied is a defect of the transaction, and no timer hides it |
| R-15 | After a change of the export policy, a complete pass drops an announcement that waited and whose route the store does not have. The client then misses the route until the source sends it again | The warning that names a source outside the store | Before it reads the store, the pass waits until every UPDATE that Ze accepted has reached it. A pass that fails drops nothing (AC-17) |
| R-16 | While the engine answers late, a `bgp-rib` in its own process selects with distances that can be out of date, and a route can stay on a next hop that is gone. After a long outage a delivery that failed keeps the plugin reported as failed, and a change of an import policy is refused, until the plugin is started again | The warning `doctor-bgp-next-hop-metrics`, and `doctor-plugin-panic` in `ze show doctor` | The first answered poll with a changed revision clears the distances and selects again. After 60 seconds the plugin ends, and the engine withdraws its routes (AC-18). For the failed delivery, the row in `ze show doctor` names the restart command |


## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A marker that leaves too early causes the outage of today. A wait that does not end keeps the marker back in every session: helpers keep old routes until their own timer, and neighbors that wait for Ze's marker start late. No session drops, and no route changes in encoding |
| How is it reverted? | A single commit revert. Nothing is stored |
| Who else touches this path? | Child 1 (the hold, the bound event, the completion rule). The parent's D11, D12 and D16 (code 64, early refreshes, the restart window) |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| A neighbor opens a BGP session to a Ze that holds 2,000 routes | → | The owners send and report → the replay fence falls → the marker leaves | `test/plugin/end-of-rib-follows-table.ci`, `test/plugin/end-of-rib-follows-table-forked.ci` |
| `request restart`, then the End-of-RIB of the last neighbor over its BGP session | → | `selection-complete` ends the hold → the same path | `test/plugin/gr-restart-defers-by-default.ci`, `test/plugin/gr-restart-defers-by-default-forked.ci` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | No restart and no hold. Ze has 2,000 routes for A, with `bgp-rib` internal and forked. (a) The first session of A. (b) A loses its session and comes back. (c) A is a client of `bgp-rs`, then of `bgp-rr`. (d) Ze has no route for A. (e) A session with no fence owner | (a) to (c): A reads all 2,000 prefixes, then exactly one End-of-RIB for the family. (d) and (e): A reads the End-of-RIB with no wait of a fixed length | A change that is forwarded during the wait can come before or after the marker |
| AC-2 | A process that only creates routes is attached to A and never reports. (a) It announces nothing. (b) It announces a new route every 10 milliseconds from the peer-up on | The marker leaves when the first routes of the owners are out. In (b) the routes that were created later delay neither the report of `bgp-rib` nor the marker | The routes of such a process come before or after the marker (ruling of 2026-09-18) |
| AC-3 | While 2,000 first routes are sent to A, routes keep changing without a pause: (a) for `bgp-rib`, (b) for `bgp-rs`, (c) for `bgp-rr`. (d) The first routes take 5 minutes, because A reads slowly, with each of the three. In (d) `bgp-rs` and `bgp-rr` send several pages, each written within the 30 seconds that the engine gives one page today | (a) to (c): the report comes once the routes of the session start are answered, and the marker follows. (d) The marker follows the last first route, with no warning and no early report | A change of a first route during the wait can reach A in its new form only |
| AC-4 | The limits. (a) An owner never reports and nothing is written. (b) It stops after the first half of its routes. (c) Its process exits. (d) A reload detaches it. (e) A hold of 120 seconds keeps a route server client that is up from second 5, and a source withdraws a route right after the release. (f) `bgp-rib` replays the Adj-RIB-Out of A in three groups, and the engine gives no answer for the second within ten seconds. (g) The same, but the engine refuses the second | (a) The marker leaves 150 seconds after the release, with the warning that names the owner. (b) The same, 150 seconds after its last route. (c) and (d): at once. (e) No warning during the hold, and the client reads the announcement first and the withdrawal after it, or neither. (f) A reads the first and the third group. `bgp-rib` does not report, and the marker leaves 150 seconds after the last route, with the warning. (g) A reads the first and the third group, then the marker at once | The other neighbors do not wait for the slow one. In (g) the route that the engine refused is not sent, as today |
| AC-5 | A restarting start with graceful restart. (a) A and B sent their End-of-RIB, and Ze has 2,000 routes for A. (b) B never comes up. (c) `blue` has `max-delay 10` and imports from the default instance, whose bound is 120. (d) The first session of A ends before Ze's marker, and A comes back | (a) A reads all 2,000 prefixes, then the marker. Between B's marker and the end of the selection, `show bgp update-delay` answers `holding true`, `reason not-released`, `expected-peers 2`, `peers-converged 2`; then `converged`. (b) The same order after the bound, with `max-delay`. (c) The peers of `blue` read the imported routes, then the marker, after the default instance selected. (d) The same order in the second session | `manual-eor` sends no automatic marker |
| AC-6 | The second fact of a hold, bound 120 seconds. (a) No process receives the deferral-bound event. (b) `bgp-rib` receives it and never says that it selected. (c) A cold start with `max-delay 30`, whose neighbors all sent their End-of-RIB. (d) The same with `establish-wait 10`, and one neighbor is not done | (a) The hold ends as today. (b) It ends 150 seconds after it started, with one warning and `reason selection-not-reported`. (c) As AC-5 (a). (d) It ends at 10 seconds with `establish-wait`, as today | In (d) the routes that are still deferred follow the marker: the operator asked for the early start |
| AC-7 | An aggregate is active, and a neighbor comes up. (a) A neighbor with a selected-output worker. (b) One whose Adj-RIB-Out is replayed. (c) The session ends while the aggregates are sent | (a) and (b): the neighbor reads the aggregate before the marker, and in (a) the aggregate is not delayed by the report it holds back. (c) The aggregate commands end with the session, and the next session starts at once | An aggregate that Ze could not send is tried again later, as today, and does not keep back the report |
| AC-8 | A neighbor with Enhanced Route Refresh asks for a refresh while its first routes are sent, in a session with graceful restart | It reads the first routes, the End-of-RIB, then BoRR, the routes and EoRR. The marker does not wait for the limit of the fence | A refresh that Ze may start at once goes in front of the report, as today |
| AC-9 | A teardown is queued (`request peer <selector> teardown`) before the queueing gate opened. (a) An owner still owes first routes. (b) No owner owes any | (a) The neighbor reads the NOTIFICATION and no End-of-RIB. (b) As today: the markers, then the NOTIFICATION | A teardown during the wait ends the session at once, with no marker |
| AC-10 | During the hold of `blue`, no other instance defers. (a) A reload adds `blue` again with other neighbors only. (b) `blue` comes back after its bound passed | `bgp-rib` announces `selection-complete` for `blue`, and its peers get their routes at once, not after the limit of AC-6 (b). This keeps AC-25 (c) and (e) of child 1 true | An instance that comes back with neighbors of the start goes on with its hold, AC-25 (a) of child 1 |
| AC-11 | What an operator and a process see during the wait. (a) `request quiesce` runs out of time after the release. (b) A neighbor with `manual-eor`. (c) A process asks for a marker of the family | (a) The answer says that a replay has not reported done and names the owner, as today. (b) No automatic marker, and nothing waits for one. (c) That marker is written when it is written today, and Ze adds no second one | In (c) the marker can come before the first routes: the process said so |
| AC-12 | A client of `bgp-rs`, then of `bgp-rr`. The receive store is behind one source when the client comes up. (a) It catches up after 110 seconds, and the first page is written before second 120. (b) It never catches up. (c) It catches up after 110 seconds, and the first page is slow: it is not read by second 120. (d) A later page is not read within two minutes of the page before it. (e) The source ended just before, graceful restart retains its route, and the store takes its last UPDATE one second after the first page | (a) The client reads the stored routes, then the marker, with no fence warning. (b) The owner raises its error at second 120, sends the FlowSpec rules, and does not report the replay as done. The marker leaves at second 150, or 150 seconds after the last rule, with the fence warning. (c) The owner gives up at second 120, sends the FlowSpec rules, and does not report the replay as done. The marker leaves at second 150, or 150 seconds after the last rule, with the fence warning. (d) As (c), with the times counted from the page before. (e) The client reads the retained route, then the marker | In (b) to (d) the client misses stored routes until a repair. The replay is over when the marker leaves, unless a repair has started one of its own. The client keeps the FlowSpec rules and the pages that it got |
| AC-13 | A client of `bgp-rs`, then of `bgp-rr`. The receive store runs and holds two pages for it, and there are FlowSpec rules. (a) The store refuses the question about the sources. (b) It refuses the second page. (c) It needs 40 seconds for the second page. (d) It refuses the eligibility read of a route, or the owner was never told of that command. (e) No store is configured, or the configured one was stopped before the client came up. (f) The store stops after it answered the first page. (g) The owner itself rejects every route of the second page, and the store does not answer the third | (a), (b), (d) and (f): the client reads the pages written before the failure, then the FlowSpec rules. The owner raises its error, asks for no End-of-RIB and does not report. The marker leaves 150 seconds after the last route or rule, with the fence warning. Once the replay is over, `bgp-rr` answers for its current routes toward this client again, as `bgp-rs` does. (c) The client reads both pages, the rules and then the marker, with no warning. (e) The client reads the rules and then the marker, with no wait. (g) The owner gives up two minutes after the first page was written, not after the second | In (d) `bgp-rr` still sends the routes that it can judge without that command. In (e) Ze holds no stored route. A failed replay is repeated in the cases of point 6, also when the network is quiet |
| AC-14 | A and B are clients of `bgp-rs`, then of `bgp-rr`. The replay to A runs for minutes, (a) because A reads slowly, or (b) because the store refuses each repeat. For `bgp-rr`, (b) is a refused question about the sources or a refused eligibility read of a route, because it repeats no page that it could not read. Meanwhile (c) the retention of a lost neighbor ends, and (d) a validation change withdraws a route that B has. (e) Also without such a replay: receive validation is on, and a source withdraws an accepted route that B has. The source stays up, or its session ends before the receive store removed the route | (c) The replay does not keep the purge back. The purge waits for the output that was already admitted, succeeds within its limit, and B reads the withdrawal of the retained routes. When one admitted page to A takes longer than that limit, the purge is refused, `bgp-gr` asks again, and it succeeds once the page is written. A page for A that was read before the purge brings none of the routes after it. (d) B reads the withdrawal, whatever A does. (e) B reads the withdrawal in both cases | A gets its own stored routes when its replay goes on. In (e) B keeps the routes of an ended session that graceful restart retains |
| AC-15 | A is a client of `bgp-rs`, then of `bgp-rr`, and its fence stays up for five minutes, because its first routes take that long. B is a client with no fence. Meanwhile (a) a source announces a new route each second. (b) It withdraws some of its routes, those of the first table included, and changes others. (c) A validation change makes one route ineligible and another one eligible. (d) The session of a second source ends, after changes of it were queued for A. (e) The retention of a lost neighbor ends | (a) to (c): B reads each change at once, and no caller waits for A. A reads its first routes, and after them every announcement and every withdrawal of that time, with the changes of one prefix in their order. (d) A reads no announcement of the second source that was still queued, and reads its withdrawals. (e) The purge does not wait for the changes that are queued for A, and brings none of the purged routes back | A relayed announcement of a retained source waits for A up to the limit of its caller. When that passes, the owner reports it. A client whose queue passes the bound of the forward pool loses its session |
| AC-16 | A is a client of `bgp-rs`, then of `bgp-rr`, behind its fence. An announcement of source S waits in its queue, and A may hold an older version of that route. (a) A commit takes the accepting import policy away from S and is accepted. (b) The same commit is undone after it was applied. (c) As (a) and (b), with S in a named network instance. (d) A comes up while such a change of another source is open | (a) The commit does not wait for the fence. A is withdrawn what it holds of S, and never reads the announcement that waited. (b) A holds the route of S again, and after its fence it reads the announcement that waited, not before each owner answered. (c) The same, and the commit does not wait for a peer of another instance. (d) A reads the routes of that source once the change is undone, and none of them when it is accepted | While the change is open, the other live changes that wait behind the announcement wait too |
| AC-17 | A is a client of `bgp-rs`, then of `bgp-rr`, behind its fence, with changes in its queue. (a) A commit makes the export policy of A reject every route. (b) After (a), a commit accepts again. (c) A commit replaces an accepting policy by another one, or changes the definition of a filter that the policy names. (d) As (b), and the same commit changes the import policy of a source. (e) As (c), with a source whose UPDATEs do not reach the receive store | (a) The commit does not wait for the fence. A is withdrawn at once what it was sent, and reads no announcement that waited. (b) A reads the current routes, and a withdrawal that waited takes back no version that was sent after it. (c) After the pass, A reads no announcement that only the earlier policy judged, and it reads every later one. (d) The commit does not wait for its own end. A reads the routes of the other sources, and those of that source after the transaction if its change was undone. (e) One warning names the source and the setting | An End-of-RIB and a withdrawal that waited are written. When the pass of (c) fails, the queue is written as the earlier policy judged it. In (e) A keeps what it has of that source |
| AC-18 | `bgp-rib` runs in its own process and has selected routes. (a) The engine does not answer one poll within 5 seconds, and answers a later one, with the same revision or with a changed one. (b) No poll is answered in time for 60 seconds: the engine is silent, or answers each one too late. (c) The engine refuses a poll, or a poll is not written whole. The engine closes the connection. (d) One `route-install` or `route-remove` of `bgp-rib` gets no answer for 60 seconds. (e) The engine refuses such a request until the sink gives up. (f) Such a request cannot be sent whole. (g) A reload removes a network instance while its warning is up | (a) One warning, which the answered poll clears. The plugin goes on, on the same connection and with its routes. With the same revision the cached distances stay. With a changed one they are cleared, and the paths are selected again. (b) An error report, then the connection closes, up to about 75 seconds after the last answered poll. The engine withdraws the routes of the plugin. The exit status is 1, and the log names the feed and how long the engine was silent. The report and the log name the command that starts the plugin again, with its configured name. (c) A refused or half-written poll: the end of (b), at once. A closed connection: a normal stop, with status 0, and no text asks for a restart. (d) The end of (b), and the log names the route table and the request. The batch is sent once. (e) The end of (b), with one report, which says that the engine refused the routes. The log has the refusal. The batch is sent three times. (f) The end of (b), at once when an earlier write timed out. The text says that the routes could not be sent, and the cause gives the time that really passed. (g) The plugin clears the warning of that instance. It sends nothing when no warning was up | In (a) a cached distance can be out of date until a poll is answered, and a next hop that is not in the cache stays unresolved. A lookup that is answered during the outage ends the warning, and the next late poll begins it again. After a long outage the engine can report the plugin as failed until it is started again, although it runs (point 16). After a half-written poll, and in (f), the error report cannot reach the engine, and the log has the cause |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Connects a router that starts forwarding when Ze's End-of-RIB arrives | session → first routes → reports → End-of-RIB | `end-of-rib-follows-table.ci` |
| 2 | Restarts Ze beside a router that keeps Ze's old routes | hold → `selection-complete` → first routes → reports → End-of-RIB → the helper drops only what Ze no longer has | `gr-restart-defers-by-default.ci`, `bgp-gr-restart-marker-order-frr` |
| 3 | Asks why Ze advertises nothing after a start, or began without an answer of `bgp-rib` | `show bgp update-delay` → the hold of the instance → its reason | `TestRestartHoldGivesUpOnSelection` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestMarkerFollowsReplayReport` (`internal/component/bgp/reactor`) | AC-1 (a), (b), (e): no marker before the last report, one after it, none when the session ends first (tagged `RFC4724-4-1`, `RFC4724-4.2-9`, `RFC4724-4.1-7`). Red before the fix | new |
| `TestMarkerFollowsQueuedReplayRoutes` (`internal/component/bgp/reactor`) | AC-1 (c): the marker leaves behind first routes that are still in the forward queue at the report | new |
| `TestMarkerWaitWakesParkedReplay` (`internal/component/bgp/reactor`) | AC-1: a replay parked behind the gate leaves while the marker waits | new |
| `TestInitialSyncMarkerWaitsForNoProcess` (`internal/component/bgp/reactor`) | AC-2 (a). Its fixture changes, see below | changed |
| `TestReadyIgnoresKeysAfterTheSessionStart` (`internal/component/bgp/plugins/rib`) | AC-2 (b), AC-3 (a), with a publication after each batch. Red before the fix | new |
| `TestReflectorReplayEndsAtItsCut` (`internal/component/bgp/plugins/rr`) | AC-3 (c), AC-12 (e), A-3. A source that ended, whose route is retained while the store is behind, is one of its cases | new |
| `TestSlowReplayIsNotCutShort` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`) | AC-3 (b), (d): no report before the last page, on a fake clock. Red before the fix | new |
| `TestReplayFenceCountsFromTheLastProgress` (`internal/component/bgp/reactor`) | AC-3 (d), AC-4 (a), (b): a route that was written or decided against starts the 150 seconds again, a failed attempt does not | new |
| `TestMarkerWaitsForAnOwnerThatWaitsForItsSources` (`internal/component/bgp/reactor`) | AC-12 (a), (b), on a fake clock: an owner that writes its first route at 110 seconds is before the marker (tagged `RFC4724-4.1-7`). Red with the 60 seconds of today | new |
| `TestReplayOutOfTimeDoesNotReport` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`) | AC-12 (b), (c), (d), on a fake clock: a wait of 110 seconds and a first page at second 119 reports, the same page at second 121 does not, and the FlowSpec rules go out in (b), (c) and (d). Red before the fix | new |
| `TestFailedReadDoesNotReport` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`) | AC-13 (a), (b), (d), (f), one case for each read, refused and not answered: the rules go out, with no End-of-RIB request and no report. Red before the fix | new |
| `TestFailedReplayStillAnswersOffers` (`internal/component/bgp/plugins/rr`) | AC-13 (b): `handleCurrentExportOffer` answers "unresolved" while the replay runs, and offers the current route after it failed | new |
| `TestAbsentStoreStillReports` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`) | AC-13 (e), with the refusals that the engine gives for a store that is not configured and for one that is stopped, at the source question and at the first page | new |
| `TestRejectedPageDoesNotStartTheBudgetAgain` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`) | AC-13 (g), on a fake clock | new |
| `TestPurgeDoesNotWaitForARunningReplay` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`) | AC-14 (a), (b), (c). Red before the fix | new |
| `TestSlowRepeatDoesNotHoldValidationRelays` (`internal/component/bgp/plugins/rr`) | AC-14 (d). Red before the fix | new |
| `TestSlowClientHoldsNoOtherAndNoPurge` (`internal/component/bgp/plugins/rr`) | AC-14 (c), (d), with a relay that waits for a slow client | new |
| `TestRefusedCleanupIsAskedAgain`, `TestOwedRemovalPauses` (`internal/component/bgp/plugins/gr`) | AC-14 (c), invariant 15: a refused cleanup is asked for again until it succeeds, after 1 to 30 seconds | new |
| `TestRemovalRefusedByTheRIBIsAskedAgain`, `TestRemovalEndsWhenTheRIBHoldsNothing`, `TestRIBSaysThatItHoldsNothing`, `TestOwedPurgeReplacesTheNoLLGRRemoval`, `TestLastingRefusalHoldsBackNoOtherRemoval` (`internal/component/bgp/plugins/gr`) | Invariant 15: a removal that `bgp-rib` itself refused is asked for again, what ends an owed one, and one that is still refused holds back no other | new |
| `TestOwedReplayIsStartedAgain` (`internal/core/bgp/ribevents`), `TestOwedReplayRepeatsItselfInAQuietNetwork` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`) | AC-13: an owed replay is repeated with no UPDATE and no settlement | new |
| `TestRepeatedFailureIsReportedOnce`, `TestFailedReplayLeavesNoLane` (`internal/component/bgp/plugins/rr`) | AC-13: one error for a replay that keeps failing, and no lane after a first run that failed | new |
| `TestLaneTriesAgainByItself` (`internal/component/bgp/plugins/rr`) | AC-14 (d): a validation change that a lane still owes is tried again in a quiet network | new |
| `TestRemovedPathIsWithdrawnFromTheClient`, `TestEndedRemovalStopsAtItsMessage` (`internal/component/bgp/reactor`) | AC-14 (e), point 15: the client loses the route once the store removed it, with the source up and with its session ended. A late removal takes no newer version and no route of another source | new |
| `TestRemovedPathNamesItsSession` (`internal/component/bgp/plugins/rs`, and `internal/component/bgp/plugins/rr`), `TestRemovedFlowSpecRuleNamesItsSession` (`internal/component/bgp/plugins/rs`) | Point 15: the relay of a removed path or rule names the session of its source | new |
| `TestForgottenSessionLosesTheRouteItWithdrew`, `TestForgottenSessionWaitsForItsLastLease`, `TestRemovalAfterTheSessionEndedIsNotLeft` (`internal/component/bgp/reactor`) | AC-14 (e), point 15: the engine sends the withdrawal when the owner forgot the session, and not while a process retains it. A withdrawal that is judged after the end of the session is not left to the store | new |
| `TestDepartureWaitsForTheOutputOfItsSource` (`internal/component/bgp/plugins/rr`) | Point 6: a departure joins only the output that can carry a route of its own source | new |
| `TestEndedSourceHoldsUpNoOtherEvent`, `TestForwardLaneNeverHoldsItsCaller`, `TestStoppedLaneTakesNoForward`, `TestStopEndsTheForwardOfAnEvent` (`internal/component/bgp/plugins/rr`) | AC-15 (d), point 12: UPDATEs of a source that just ended hold up no event of another source, and a stop does not wait for them | new |
| `TestRunCallsOnStoppingBeforeItJoins` (`internal/test/pluginengine`) | Point 12: when the function of `OnStopping` runs | new |
| `TestLateCachedWriteKeepsItsOutcome` (`internal/component/plugin/server`), `TestCachedWriteReceiptOutlivesItsCaller` (`pkg/plugin/sdk`) | Point 12: a call whose time ran out gets the receipt of its writers, and a change that was written or queued is no failure | new |
| `TestReceiptWithdrawalPassesTheFence` (`internal/component/bgp/reactor`) | AC-15 (e): the withdrawal of a purge reaches a held client while its fence is up, and the change that waits is written after it | new |
| `TestImportPolicyJoinPassesParkedChanges`, `TestImportPolicyJoinWaitsForRunningWrite` (`internal/component/bgp/reactor`) | AC-16 (a): the join ends while the fence is up, and waits for the write in hand | new |
| `TestParkedAnnouncementFollowsTheOutcome`, `TestAnnouncementJudgedBeforeTheChange`, `TestWriteInHandOutlivesAFailedJoin`, `TestParkedAnnouncementWaitsForTheOwnersOfAnAbort`, `TestHeldClientKeepsItsRouteAcrossAnAbort` (`internal/component/bgp/reactor`) | AC-16 (a), (b): what waits is dropped, kept or written by the outcome, after each owner answered, and the copy that the client was sent comes back | new |
| `TestImportPolicyChangeReachesTheClientsOfItsInstance` (`internal/component/bgp/reactor`) | AC-16 (c) | new |
| `TestSourcePolicyRIBApplyWithdrawsOlderCopy` (`internal/component/bgp/plugins/rib`) | AC-16 (a): the older version that the client still holds is withdrawn | new |
| `TestReplayDuringAPolicyChange` (`internal/component/bgp/plugins/rr`), `TestReplayDoesNotFailThePolicyChange`, `TestRemovedPathDoesNotFailThePolicyChange` (`internal/component/bgp/plugins/rs`) | AC-16 (d): a replay during the change waits for its outcome, and a stored route that the engine refuses fails no commit | new |
| `TestExportRejectBehindTheFence`, `TestPolicyWithdrawalPassesTheQueueOfABoundDestination` (`internal/component/bgp/reactor`) | AC-17 (a), (b) | new |
| `TestParkedForwardsFollowADirectPolicyChange`, `TestForwardsFollowADefinitionChange`, `TestPolicyPassWaitsForAcceptedUpdates` (`internal/component/bgp/reactor`) | AC-17 (c), with a pass that failed | new |
| `TestRestoredExportDoesNotWaitForItsTransaction` (`internal/component/bgp/reactor`), `TestReplayInTransactionDoesNotWait` (`internal/core/bgp/ribevents`) | AC-17 (d) | new |
| `TestPolicyPassNamesASourceOutsideTheStore` (`internal/component/bgp/reactor`) | AC-17 (e) | new |
| `TestSelectionCompleteFollowsEveryKeyToTheWorkers` (`internal/component/bgp/plugins/rib`) | A-1: at `selection-complete`, each worker owes or has written every key that the instance selected | new |
| `TestEveryUpdateReachesTheClientOnOneSideOfTheCut` (`internal/component/bgp/plugins/rr`) | A-3: a client that comes up between two UPDATEs gets each route by the replay or by the live path | new |
| `TestRemoteMetricLateAnswerKeepsTheFeed`, `TestRemoteMetricFailedLookupIsRetried`, `TestRemoteMetricOutageEndsWithAChangedRevision` (`internal/component/bgp/plugins/rib`) | AC-18 (a): a late answer keeps the connection and the cached distances, a failed lookup is asked again, and a changed revision after an outage clears the distances and selects again | new |
| `TestRemoteMetricRevisionFeedUnansweredRequestIsBounded` (`internal/component/bgp/plugins/rib`) | AC-18 (a): an unanswered poll is given up in time, raises a warning, and the next poll uses the same connection. It pins the end of the feed today, see below | changed |
| `TestRemoteMetricSilentEngineEndsTheFeed` (`internal/component/bgp/plugins/rib`) | AC-18 (b), on a fake clock | new |
| `TestRemoteMetricHalfWrittenPollIsFatal`, `TestMetricFeedKeepsNoCauseForAnEndedConnection`, `TestRIBPluginExitNamesTheFailedMetricFeed`, `TestFirstFailedMetricFeedNamesTheCause` (`internal/component/bgp/plugins/rib`) | AC-18 (c), (e): the end at once, the exit status for a refused poll and a refused route, the first cause in the log, and the restart command with the configured name | new |
| `TestEndedConnectionAsksForNoRestart` (`internal/component/bgp/plugins/rib`) | AC-18 (c): a connection that the engine closes leaves no cause, no error in the log and no request for a restart | new |
| `TestUnansweredRouteInstallEndsThePlugin`, subtests `install`, `remove` and `VRF_with_no_BGP` (`internal/component/bgp/plugins/rib`) | AC-18 (d), on a fake clock: one request, then the error report and the end at 60 seconds, also for the sink of a VRF that runs no BGP | new |
| `TestRefusedRouteRequestEndsThePlugin` (`internal/component/bgp/plugins/rib`) | AC-18 (e): three tries, one report and the refusal as the cause. A refusal and then a silence are one failure. A stop of the plugin and an ended connection are none | new |
| `TestUnsentRouteRequestNamesTheConnection` (`internal/component/bgp/plugins/rib`) | AC-18 (f): the end at once, with the time that really passed, and a log that names the connection and not the engine | new |
| `TestRemovedInstanceClearsItsMetricWarning` (`internal/component/bgp/plugins/rib`) | AC-18 (g), with a warning and without one | new |
| `TestLiveChangesOutliveTheirCallersBehindTheFence`, `TestFencedClientHoldsNoOtherClient` (`internal/component/bgp/reactor`) | AC-15 (a) to (c): the calls end while the fence is up, and end with no change lost. After the first routes, the client reads every announcement and every withdrawal in order. The other client reads each change at once. Red before the fix | new |
| `TestFullChannelLosesNoLiveChange`, `TestAdmittedChangeOutlivesItsCaller` (`internal/component/bgp/reactor`) | AC-15 (a), with more changes than one channel holds, and a call whose limit passes before its write began. Red before the fix | new |
| `TestParkedChangesOfAnEndedSource` (`internal/component/bgp/reactor`) | AC-15 (d): the queued announcement is not written, and the queued withdrawal is | new |
| `TestRetainedSourceBehindTheFence` (`internal/component/bgp/reactor`) | AC-15 (e): only the announcement of a retained source stays with its call, up to the limit of that call | new |
| `TestReplayReadsDeclareTheBudget` (`internal/component/bgp/plugins/adj_rib_in`) | AC-13 (c): the two commands that the owners read with declare the replay budget as their timeout. Red before the fix | new |
| `TestUnansweredReplayGroupDoesNotReport` (`internal/component/bgp/plugins/rib`) | AC-4 (f), (g). Red before the fix | new |
| `TestDepartedOwnerReleasesTheMarker` (`internal/component/bgp/reactor`) | AC-4 (c), (d) | new |
| `TestReplayFenceOutlivesTheHold` (`internal/component/bgp/reactor`) | AC-4 (e). Red before the fix | new |
| `TestRestartHoldEndsAfterSelectionComplete`, `TestSelectionCompleteAloneDoesNotEndTheHold` (`internal/component/bgp/reactor`) | AC-5 (a), (b), AC-6 (c): neither fact alone ends the hold, in either order, and the reason is the rule that was met (tagged `RFC4724-4.1-7`) | new |
| `TestRestartHoldGivesUpOnSelection`, `TestHoldWithoutReceiverEndsAsToday`, `TestEstablishWaitEndsTheHoldAlone` (`internal/component/bgp/reactor`) | AC-6 (b), (a), (d) | new |
| `TestReadyFollowsAggregates` (`internal/component/bgp/plugins/rib`) | AC-7 (a), (b), through the real origin intake, so that a worker which waits for itself fails the test. Red before the fix | new |
| `TestAggregatesEndWithTheirSession` (`internal/component/bgp/plugins/rib`) | AC-7 (c) | new |
| `TestRefreshBeforeMarkerDoesNotHoldReady`, `TestRefusedRefreshHoldsNoRoute`, `TestPostponedRefreshHoldsNoSettlement` (`internal/component/bgp/plugins/rib`) | AC-8, invariant 8: a refresh that waits for the marker holds back neither the report, nor a route, nor a settlement | new |
| `TestQueuedTeardownWithRoutesOwedSendsNoMarker` (`internal/component/bgp/reactor`) | AC-9 | new |
| `TestInstanceBackWithoutItsHoldIsComplete` (`internal/component/bgp/plugins/rib`) | AC-10. Red before the fix | new |
| `TestQuiesceNamesTheOwedReplayFirst` (`internal/component/bgp/reactor`) | AC-11 (a) | new |

**The test of the ruling.** `TestInitialSyncMarkerWaitsForNoProcess` names two processes
that push routes and never report, and it also raises the replay fence over both. So its
fixture is not "a process that only creates routes": it is two silent fence owners, which
the marker now waits for. The change is to raise no fence and to drop the assertion that
the fence is still up. The test then says what the ruling says. It carries `RFC4724-4-1`,
so an independent `ze-test-judge` decides on the change before it lands, and its record is
made again. The case it loses is `TestReplayFenceCountsFromTheLastProgress`.

**The tests of a failed read.** Four tests pin the report that this spec takes away, and
their expectation changes from "End-of-RIB and ready" to neither, with the rules still sent:
`TestRSOptionalReadRefusalCompletesMandatoryReplayAndReconciles`,
`TestRSUnannouncedReceiveGateDoesNotWedgeReplayFence` and the case "question refused" of
`TestReplaySourceWaitEnds` in `plugins/rs`, and
`TestRRUnannouncedReceiveGateDoesNotWedgeReplayFence` in `plugins/rr`. Their reason was a
fence that stayed up for ever. The limit of invariant 5 ends it, which
`TestReplayFenceCountsFromTheLastProgress` proves. What they say about the repair stays. An
independent `ze-test-judge` decides on each change before it lands.
`TestPeerUpReplayGoesOnWithoutAReceiveStore` in `plugins/rr` pins the absent store and is
not edited.

**The test of an unanswered poll.** `TestRemoteMetricRevisionFeedUnansweredRequestIsBounded`
pins that one unanswered poll raises an error report and ends the feed. AC-18 (a) takes that
away. The test keeps its own limit on the wait, and then expects a warning and a new poll on
the same connection. `TestRemoteMetricSilentEngineEndsTheFeed` proves the end of the feed and
its error report. An independent `ze-test-judge` decides on the change before it lands.

`TestSelectedRefreshQueuedDuringInitialOutputDefersReady` pins "refresh, then ready" for a
BoRR that is accepted, and is not edited.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Time of the replay fence without progress | 150 seconds | 149: up | N-A | 150: down with the warning |
| Budget of a replay without a written page, the wait for the sources included | 120 seconds | 119: goes on | N-A | 120: failed, no report |
| Limit of the hold after the longest bound | 30 seconds | 149 seconds with a bound of 120: still held | N-A | 150: released with the warning |
| Time without a poll that was answered in time | 60 seconds | A late poll before 60: the feed goes on | N-A | The first late poll at 60 or after: the feed ends |
| Time without an answer to one `route-install` or `route-remove` of `bgp-rib` | 60 seconds | 59: waits | N-A | 60: the plugin ends |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `end-of-rib-follows-table` and its forked twin | `test/plugin/end-of-rib-follows-table.ci`, `test/plugin/end-of-rib-follows-table-forked.ci` | AC-1 (a), (b), AC-11 (a). One neighbor announces 2,000 prefixes. A second one connects after that and reads all of them before the one End-of-RIB, in its first session and in the next. An End-of-RIB before the last prefix fails the test | new |
| `gr-restart-defers-by-default` and its forked twin | `test/plugin/gr-restart-defers-by-default.ci`, `test/plugin/gr-restart-defers-by-default-forked.ci` | AC-5 (a). The tests of child 1 get one more check: after the restart, the same order with 2,000 prefixes. With one prefix the code of today can win the race | changed |
| `bgp-rs-rpki-withdraw-relay` and `bgp-rr-rpki-withdraw-relay` | `test/plugin/bgp-rs-rpki-withdraw-relay.ci`, `test/plugin/bgp-rr-rpki-withdraw-relay.ci` | AC-14 (e), with the source up. RPKI accepted a route, and a client of `bgp-rs` or `bgp-rr` has it. The source withdraws the route and stays connected. The test fails when the client does not read the withdrawal | new |
| `end-of-rib-follows-table-rs` and `end-of-rib-follows-table-rr` | `test/plugin/end-of-rib-follows-table-rs.ci`, `test/plugin/end-of-rib-follows-table-rr.ci` | AC-1 (c): a client of `bgp-rs`, then of `bgp-rr`, reads the relayed table and then one End-of-RIB | new |
| `end-of-rib-session-ends-first` | `test/plugin/end-of-rib-session-ends-first.ci` | AC-5 (d): in a deferred start the first session ends before its marker left. The next one gets the table and then the marker | new |
| `end-of-rib-imported-table` | `test/plugin/end-of-rib-imported-table.ci` | AC-5 (c), Linux, in QEMU: a peer of `blue` reads the routes imported from the default instance and then the marker | new |

The first six files stand in `test/plugin`, each after 80 clean runs under load. The two
`gr-restart-defers-by-default` files moved last, in c01b8ea7a0. The forked one was red under
load for two reasons. First, a `bgp-rib` in its own process ended when the engine answered its
metric poll late. This spec corrects that (point 16, AC-18). Then an SSH login of the fixture
took more than 10 seconds on a busy machine, so the two tests give it 40.

Of the five tests that commit 9c93f82bb4 loosened, `initial-sync-barrier-raw`,
`ipv4-announce-withdraw`, `ipv6-announce-withdraw` and `plugin-attributes` have a process
that creates routes, so either order stays correct and they are not edited.
`session-ready-contract` attaches `bgp-rib`, a fence owner. Its assertions stay true, and
its comment that nothing waits for the report is corrected.

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| The marker follows the routes | `bgp-gr-restart-marker-order-frr`, `bgp-gr-restart-marker-order-bird` | FRR 10.7.1; BIRD 3.4.1 | A speaker gives Ze 3,000 routes. First session: the helper holds all of them when Ze's End-of-RIB arrives. Then Ze restarts with `request restart`, and in this order: Ze's OPEN has R set and F set for the family; the helper held the routes as stale; a speaker behind the helper reads no withdrawal of a prefix that the source still announces; it reads the withdrawal of one that the source dropped meanwhile; Ze sent one End-of-RIB for the family, after its last route | new. Both passed on 2026-12-30 on Linux (amd64). With the wait for the first routes taken out of `peer_initial_sync.go`, three of three runs were red against each helper, at the first session |

## Subsystems changed

- `internal/component/bgp/reactor` - the wait and the place of the marker, the timer of the replay fence, the end of the startup hold, the live changes for a held client, what a change of the import or export policy does with them, and the withdrawal of a validated route whose source session the owner forgot
- `internal/component/bgp/plugins/rib` - what the session-ready report covers, a refused BoRR in front of it, the completion of an instance that defers nothing, the older version of a route that a change of the import policy withdraws, and what a plugin in its own process does when the engine answers late or not at all
- `internal/component/bgp/plugins/rs` - the time budget of the replay, a failed read that is not reported as done, its repeat in a quiet network, a change of the import policy during a replay, and the source session that the relay of a removed path names
- `internal/component/bgp/plugins/rr` - the same, the cut of the replay, a lane for each client for the validation relays, and a lane for each source while a client is in its first replay
- `internal/component/bgp/plugins/gr` - the repeat of a purge that another process or `bgp-rib` refused
- `internal/component/bgp/plugins/adj_rib_in` - the timeout that two of its commands declare, and the source that a page leaves out
- `internal/core/bgp/ribevents` - the one value of the replay budget, which the reactor, `bgp-rs`, `bgp-rr` and `bgp-adj-rib-in` read, the timer of an owed replay, and the page that names an undecided source
- `internal/component/plugin/server` - the receipt of a bound write that ran out of time, and the answer to a BoRR that comes before the End-of-RIB
- `pkg/plugin/rpc` - the same two answers on the wire
- `pkg/plugin/sdk` - the receipt for a caller whose time ran out, and `OnStopping`

Texts that name the reasons, the length of the hold or the marker follow, with no change
of behavior: the comment on `UpdateDelayStatus.Reason` in `internal/component/plugin`, the
description of `show bgp update-delay` in `internal/component/bgp/plugins/cmd/peer/yang`,
the description of `max-delay` in `internal/component/bgp/yang`, and the one of the
session-ready declaration in `internal/core/ipc/yang`.

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No node. Three descriptions change (above), and the generated YANG files are made again |
| YANG validation constraints | N-A | No leaf |
| YANG custom validators | N-A | No leaf |
| CLI commands/flags | No | `show bgp update-delay` keeps its fields |
| CLI grammar (keyword before value) | N-A | No command |
| Editor autocomplete | N-A | No leaf |
| Functional test for new RPC/API | Yes | No new RPC. The behavior is proven by the tests of `### Functional Tests` |
| Pipe completeness | N-A | No command |
| Env var registration | N-A | No setting |
| Doctor check for runtime dependencies | N-A | No new file, socket, module or binary |
| Doctor code per problem class | Yes | The limit of the hold: `doctor-bgp-selection-not-reported`, a new code. The limit of the fence: `CodeDoctorBGPReplayFenceReleased`, as today. Both are transient log lines, and the hold is read with `show bgp update-delay` |
| Prometheus counters/metrics | No | No new state to count |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | `features/bgp-protocol.md`: the two interop scenarios join its evidence |
| 2 | Config syntax changed? | No | The syntax stays. The meaning of the hold and of `manual-eor` in `docs/guide/configuration.md` is a public page below |
| 3 | CLI command added/changed? | Yes | One new `reason`: `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` |
| 4 | API/RPC added/changed? | Yes | `docs/architecture/api/commands.md`, "Quiesce Barrier (test synchronization)" |
| 5 | Plugin added/changed? | Yes | `docs/guide/plugins.md` and `docs/plugin-development/protocol.md`: a report behind the fence declaration also holds the End-of-RIB |
| 6 | Has a user guide page? | Yes | `docs/guide/graceful-restart.md`, not its Design decisions section |
| 7 | Wire format changed? | No | No bytes change. `docs/architecture/wire/capabilities.md` says that the marker waits for no attached process, and is corrected |
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`: the session-ready declaration (what the report also does, the command does not change), `failure-cause` 2 of `select-refresh`, the receipt of a bound write, what a bound write waits for, and "Shutdown". `docs/plugin-development/handlers.md` and `docs/plugin-development/README.md`: `OnStopping` |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4724.md`: `RFC4724-4-1`, `RFC4724-4.1-7` and `RFC4724-4.2-9`, with new discrimination records |
| 10 | Test infrastructure changed? | No | The scenarios use the lab that exists. `docs/functional-tests.md` says "in either order, because the marker waits for no process" of a selected route, and is corrected |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/compare/bgp.md`, in `### Public Pages` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/bgp/structural-forwarding.md`, `docs/architecture/api/architecture.md`, `docs/architecture/forward-congestion-pool.md`, `docs/architecture/update-building.md`, `docs/architecture/core-design.md`, `docs/architecture/bgp/replay-cursor.md`, `docs/architecture/doctor-and-health-checks.md`, `docs/architecture/route-selection.md`, `docs/architecture/forked-route-install.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec` on this file. The pages known to be wrong are listed below |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/configuration.md`, the startup convergence hold |

What each internal page says after this work:

| Page | Correction |
|------|------------|
| `docs/architecture/behavior/peer-lifecycle.md`, "What the End-of-RIB marker orders, and what it does not" and "The startup convergence hold" | What the initial update is, whom the marker waits for and whom not, the one limit, the second condition of the hold. A new `## Design decisions` section holds the two decisions below, the first as a row and the second as prose |
| `docs/architecture/plugin/plugin-system.md`, "Session-ready reports" | What a fence owner's report holds, and the timer that the page denies |
| `docs/architecture/plugin/plugin-system.md`, "Registration fields", row `SignalsSessionReady` | The End-of-RIB waits for the report when the plugin also declares `FencesLiveForwards`. The row says that it waits for none |
| `docs/architecture/api/process-protocol.md`, the session-ready declaration; `docs/architecture/api/architecture.md`, "Data Flow: Config to Delivery" and "API Sync Protocol"; `docs/architecture/api/commands.md`, "Quiesce Barrier (test synchronization)" | The same, each time with a link to `peer-lifecycle.md` |
| `docs/architecture/plugin/rib-storage-design.md`, "Bounded selected output" and "When a family and an instance are complete" | The first keys, the aggregates, the refused BoRR, the third reader, the instance that defers nothing |
| `docs/architecture/plugin/rib-storage-design.md`, "Reflector optional replay reads and current replay obligations" and "Route-server optional replay read failure" | Any failed read of a store that is not absent: the FlowSpec rules go out, with no End-of-RIB request and no report. An absent store, and what counts as one: as today |
| `docs/architecture/plugin/rib-storage-design.md`, "Original source catch-up before cold membership" | One budget for the wait and the first page, the cut of the reflector and its wait for the store's position, and the End-of-RIB that leaves when the fence falls |
| `docs/architecture/bgp/structural-forwarding.md`, the replay of a client in "Receive validation and cache changes" | The one budget of the wait and the first page, and of each page after it. The page also says that a client whose sources never catch up gets no End-of-RIB, and that its live forwards stay parked. That is wrong today: the fence falls after 60 seconds |
| `docs/architecture/plugin/plugin-system.md`, "RS cleanup admission and settlement"; `docs/architecture/plugin/rib-storage-design.md`, "Reflector original sessions and retained membership" and "Route-server optional replay read failure" | The settlement joins no replay |
| `docs/architecture/forward-congestion-pool.md`, "The replay fence" and "A live change outlives its call"; `docs/architecture/api/process-protocol.md`, "Captured cached forwarding targets"; `docs/architecture/bgp/structural-forwarding.md`, "Receive validation and cache changes"; `docs/architecture/update-building.md`, "Bound cache and stored replay completion" | A live change for a held client leaves its call for the queue of that client. What stays with the call. The limit of the fence |
| `docs/architecture/plugin/rib-storage-design.md`, "Reflector optional replay reads and current replay obligations" | The lane of each client, and the one relay that can still wait there. The lane of each source during a first replay, and what bounds it. The timer of an owed replay |
| `docs/architecture/forward-congestion-pool.md`, "A change of the import policy and what waits"; `docs/architecture/behavior/peer-lifecycle.md`, "In-place import invalidation (RFC 8212 D-2)" and "Configuration restore admission"; `docs/architecture/plugin/rib-storage-design.md`, "Source-policy lifecycle owners"; `docs/architecture/bgp/replay-cursor.md` | A change of the import policy passes what a fence keeps, and its outcome decides what waited. A page that leaves out a source names it |
| `docs/architecture/forward-congestion-pool.md`, "A change of the export policy and what waits"; `docs/architecture/core-design.md`, the reject of an export policy and "18a. BGP Peer Reload: Swap or Restart"; `docs/architecture/api/process-protocol.md`, "Filter Insertion"; `docs/guide/bgp-policy.md` | What a reject and a pass do with what waits, and the pass that a client is owed after a transaction |
| `docs/architecture/api/process-protocol.md`, "What a bound write waits for", "Cached-write errors and joined output" and "Shutdown" | A withdrawal that names a sent receipt does not wait for a fence. The receipt of a call whose time ran out. `OnStopping` |
| `docs/architecture/bgp/structural-forwarding.md`, "Receive validation and cache changes" | The relay of a removed path names the session of its source. The engine withdraws the route itself when the owner forgot that session |
| `docs/architecture/route-selection.md`, "Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2)" and "AIGP session policy"; `docs/architecture/forked-route-install.md`, "A sink per installer, not a remote Loc-RIB" and "Scope" | What a late answer, a silent engine, a refused poll, and a route request that is unanswered, refused or not sent whole each do to a `bgp-rib` in its own process. What a long outage leaves behind |

The rows for `docs/architecture/behavior/peer-lifecycle.md`:

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| "we should treat process creating routes like peers when looking at the EOR marker. We will not wait for peers to have sent us EOR for sending ours." | Holding Ze's End-of-RIB for a neighbor's, or for a process that only creates routes | Thomas, commit 9c93f82bb4 | 2026-09-18 |
| In every session, the automatic End-of-RIB follows Ze's own table and the first routes of the replay fence's owners, and after a deferred start the route selection too | Sending the marker while an owner still sends what it owed at the session start; an owner that reports a replay in which a read failed; a fence limit that is not longer than the whole time in which an owner has to write its next route or report; a limit on a replay that makes progress; keeping back a route for a marker; waiting for a process that did not declare the fence | RFC 4724 Sections 4, 4.1 and 4.2, RFC 4271 Section 3; decided by the main session, not by Thomas | 2026-12-29 |

The page has the first as a row of its table. The second is prose above the table, because it
follows from RFC 4724 and is no ruling of Thomas.

### Public Pages (BLOCKING when an operator sees the change)
| Surface | Page, or `none: <search run>` | What the change makes wrong or missing | Phase |
|---------|-------------------------------|----------------------------------------|-------|
| Feature declaration (`features/`) | `features/bgp-protocol.md` | The interop evidence of the marker | 5 |
| User documentation (`docs/guide/`, `docs/features/`) | `docs/guide/graceful-restart.md`, `docs/guide/configuration.md`, `docs/guide/plugins.md`, `docs/guide/quickstart.md`, `docs/features/bgp-protocol.md`, `docs/guide/command-reference.md`, `docs/guide/command-catalogue.md` | The marker follows the table in every session. A hold can last 30 seconds more than the longest `max-delay`. A fed instance waits for its feeder. What a fence declaration holds. The new `reason`. In `configuration.md`, the 180 seconds that RFC 8538 suggests for a neighbor's limit | 3 and 4 |
| Website-only (`website/use-cases/`, `faq/`, `labs/`, `guides/`) | none: `website/` was searched for `end-of-rib` and `update-delay` outside changes and blog, and only the comparison pages match | Nothing | - |
| Comparison (`docs/comparison.md` with `website/compare/bgp.md`; `website/compare/nos.md`) | `website/compare/bgp.md` | "After its own restart Ze can lose routes unless `bgp update-delay` is set" is wrong once child 1 and this spec landed | 5 |
| Wiki (`grep -il "<subject>" ../wiki/*.md`) | `graceful-restart.md`, `upgrade-and-restart.md`, `bgp-gr.md`, `bgp-rib.md`, `show-commands.md`, `command-reference.md` | They follow the pages above | wiki sync |

## Design presentation

### What changes

Ze's End-of-RIB says "you now have my whole table". Today Ze can say it while `bgp-rib` or
the route server is still sending that table. After this work it is true: in every session,
a neighbor reads the table first and the End-of-RIB after it, as the RFC orders. A
router that kept Ze's old routes over a restart then drops only what Ze no longer has.

Ze already has the signal. Each of its own route senders reports when a neighbor has what
was owed at the session start, and today that report only orders forwarded changes. Now the
End-of-RIB waits for it too. No route waits, and a script that announces routes is still
not waited for. The operator configures nothing.

How the pieces fit:

1. A session comes up → peer-up event → `bgp-rib`, `bgp-rs`, `bgp-rr`
2. each of them → its first routes → neighbor, then → session ready → reactor
3. reactor, when all have reported → End-of-RIB → neighbor
4. After a restart, one step comes before: the neighbors' End-of-RIB → `bgp-rib` selects → `selection-complete` → the reactor starts the sessions' first routes

### Before and after

The configuration is the same in each case: `graceful-restart` on the peers, and nothing about the marker.

1. **Router A connects to a Ze that holds 2,000 routes.**
   - Before: A can read the End-of-RIB first and 2,000 routes after it. A router that waits for the End-of-RIB before it forwards starts with an empty table.
   - After: A reads 2,000 routes, then the End-of-RIB.
2. **`request restart`, with 2,000 routes from B toward A. B's End-of-RIB arrives 10 seconds after the start.**
   - Before: A reads Ze's End-of-RIB at second 10 and drops every old route of Ze that it has not read again. The routes arrive a moment later, after an outage.
   - After: Ze selects, sends the 2,000 routes and then the End-of-RIB. A drops only what Ze no longer has.
3. **A script announces a route every second to A.**
   - Before and after: the End-of-RIB does not wait for the script.
4. **`show bgp update-delay` when `bgp-rib` does not answer after a restart, bound 120 seconds, and one neighbor stays down.**
   - Before: `holding false`, `reason max-delay` at 120 seconds. Nothing says that the routes were not selected.
   - After: `holding true` until 150 seconds, then `reason selection-not-reported`, and a warning in the log with the fix.
5. **A route server client connects, and the store of the received routes (`bgp-adj-rib-in`) runs but refuses to answer.**
   - Before: the client reads the End-of-RIB at once, with no stored route. It takes that for the whole table.
   - After: the End-of-RIB and later changes reach the client after 150 seconds, and Ze reports the error with its fix. Nothing changes when the store is not configured or not running.
6. **A slow route server client needs five minutes for its first table. Meanwhile another member withdraws a route that is in it.**
   - Before: Ze drops the withdrawal after 10 seconds, or after 30 on a route reflector. The client keeps the dead route for as long as its session lives.
   - After: the client reads its table, and then the withdrawal. The other clients read it at once, as they should.
7. **While that client reads its first table, the operator commits a change of the import or export policy.**
   - Before: the commit can fail after 30 seconds, because one client is coming up. A route that waited for the client can still be sent as the old policy judged it.
   - After: the commit does not wait for the client. What waited for it follows the policy that is in force after the commit.
8. **`bgp-rib` runs in its own process, and a busy router answers one of its polls after 7 seconds.**
   - Before: `bgp-rib` ends as if it had been stopped. The sessions stay up, the routes of BGP are withdrawn, and Ze does not start `bgp-rib` again by itself.
   - After: one warning, and the routes stay. Only an engine that answers no poll in time for 60 seconds ends `bgp-rib`, with an error, status 1 and the cause in the log.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| The order only after a restart, for the neighbors that can hold old routes | RFC 4724 Sections 4 and 4.2 order it in every session. It also needs a record of which neighbor got a marker, which this design does not |
| A fixed limit on the whole wait, 60 seconds or 5 minutes | A healthy replay to a slow neighbor gets its marker early, and `RFC4724-4.1-7` is broken |
| Keep the 60 seconds without progress, and shorten the waits of `bgp-rs` and `bgp-rr` below them | A client whose store needs 60 to 120 seconds to catch up gets its routes today. It would get none until its session restarts |
| Two minutes for the wait and two more for the first page, with a fence limit above their sum | The limit has to outlast every sum of the steps of an owner: a dead owner would then keep the marker and the live changes back for more than four minutes. One budget over all the steps needs no such sum |
| A new message with which an owner says that it still waits | A new command on the plugin protocol, for what one longer limit does |
| A read that failed is reported as done, as today, because the FlowSpec rules are out | The marker then says that the client has the whole table, and a helper drops the routes that Ze could not read (`RFC4724-4-1`, `RFC4724-4.2-9`) |
| Repeat a read that the engine ended after 30 seconds | The owner would have to tell the end of a call from a refusal by its text, and a page that needs longer than 30 seconds would never arrive |
| No limit at all, as FRR and BIRD | In Ze the senders of the table are separate processes. One can stop while the session lives, and the marker would never leave |
| The report when nothing is pending, as today | While routes change, that moment may never come |
| The marker goes straight to the session, as today | Routes that an owner queued can still be in the forward queue when it reports |
| The worker of a session sends the aggregates itself, before its report | The command of an aggregate waits until that worker wrote it, so the worker would wait for itself |
| The hold waits for `selection-complete` only | Another worker writes the selected routes, and the marker does not wait for it |
| The marker waits for the reports only | The hold ends first, `bgp-rib` learns of the peer with nothing selected, and reports an empty table as done |
| The second fact of the hold only on a restarting start | A cold start with a written `max-delay` defers the selection too, so it has the same race |
| A lane for each client in both plugins, for every live change | Each plugin would keep a second queue for each client, beside the one that the engine has and outside the bounds of the forward pool. A call in a lane would still wait for the fence and run out of time, so the change would still be lost or need a repeat of its own. `bgp-rr` keeps its lanes for the validation relays, where one relay can still wait |
| A longer limit for the callers | The fence has no total limit, so no number is long enough. The worker of the source, the next change for every other client and the purge would all wait that much longer |
| Read the store again when the fence falls | A route that was withdrawn meanwhile is no longer in the store, so nothing would tell the client to remove it. Nothing tells the owner that the fence fell either, and every client would be sent its table twice |
| A commit that changes a policy waits for the fence, with a longer limit | The fence has no total limit, so one client that comes up could still make an ordinary commit fail |
| Drop what waits when a change of the import policy is applied | When the change is undone, nobody sends those routes again: `bgp-rib` restores only copies that it recorded as sent |
| Release what waits as soon as a change is undone | `bgp-rib` denies the source until it answered, so an election would pass over the route, and nobody would send it again |
| A limit on the lane of a source in `bgp-rr`, with a caller that waits for room | The caller is the goroutine that takes every event. At the limit, one source that ended would hold up the events of all sources, which is what the lane is there to prevent |
| One call for all UPDATEs of a lane | They would share one deadline. When the fence outlives it, the engine refuses what is left of the call, also for clients with no fence, and nobody sends it again |
| `restart` as the failure policy of `bgp-rib`, for a late answer | A slow engine would lose the whole table and learn it again each time |
| No end of the feed at all | An engine that never answers would go unseen, and the routes would stay on distances that nobody checks |
| One longer deadline for a poll | It hides the outage for its whole length, and still ends the RIB |
| Send an unanswered batch of routes again | The engine can apply the first copy after a later change of the same route. A removed route then comes back, or a live one goes |
| The limit of 60 seconds in the shared sink, for all its users | A boot that takes longer than the limit would end them |

### Documents departed from

Thomas's words of 2026-09-18 are: "we should treat process creating routes like peers when
looking at the EOR marker. We will not wait for peers to have sent us EOR for sending
ours." They stay true. Ze waits for no neighbor's marker, and a process that creates routes
is not waited for. They do not speak of Ze's own RIB, route server and reflector sending
the table. The commit applied them to those too, and the pages followed.

The pages also say that RFC 4724 "does not define that update". RFC 4271 Section 3 does.
Each departure below was decided by the main session on the RFC, and is presented to Thomas.

| Document | Section | Before | After |
|----------|---------|--------|-------|
| `docs/architecture/behavior/peer-lifecycle.md` | What the End-of-RIB marker orders, and what it does not | "The marker waits for nobody else." It names "a plugin's replay of existing routes" among those it does not wait for, which goes beyond the ruling | It waits for the first routes of the fence owners. It waits for no neighbor and for no process that creates routes |
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | "The hold releases on the first of three conditions" | Two of the three also need `selection-complete`, until 30 seconds after the longest bound at most. `establish-wait` ends the hold alone |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | "The engine does NOT hold the peer's End-of-RIB for that report" | It does for a process that declares the fence, and not for the others |
| `docs/architecture/plugin/plugin-system.md` | Registration fields, row `SignalsSessionReady` | "the End-of-RIB waits for no report" | It waits for the report when the plugin also declares `FencesLiveForwards` |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | "No timer lowers it." This is wrong today | A timer lowers the fence after 150 seconds without progress, and stands still during a hold |
| `docs/architecture/api/process-protocol.md` | Filter Insertion, the session-ready declaration | "The End-of-RIB waits for no report" | It waits for the report of a fence owner |
| `docs/architecture/api/architecture.md` | API Sync Protocol | "The peer does NOT wait for the" processes that report | The same |
| `docs/architecture/api/architecture.md` | API Sync Protocol, step 8 | A queued teardown always sends "End-of-RIB, then the NOTIFICATION, then the gate opens" | While an owner still owes first routes, it sends the NOTIFICATION with no End-of-RIB. Otherwise as before |
| `docs/architecture/api/commands.md` | Quiesce Barrier (test synchronization) | "The End-of-RIB waits for no route process", and "No timer lowers the fence. A fence owner that never reports keeps the peer pending" (wrong today) | It waits for the fence owners. The fence falls after 150 seconds without progress, and the peer is pending until then and until its marker is written |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | "The wait for the sources lasts as long as the replay may, two minutes." | The wait for the sources and the first page share one budget of two minutes. The budget starts again at each written page. The replay ends with its report, or fails when the budget runs out |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | A client whose sources never catch up gets "neither stored routes nor End-of-RIB, and its live forwards stay behind the replay fence". Wrong today: the marker leaves at once, and the fence falls after 60 seconds | It gets the FlowSpec rules and no stored route. The End-of-RIB and its live forwards leave 150 seconds after the session came up, or after the last rule |
| `docs/architecture/plugin/rib-storage-design.md` | When a family and an instance are complete | "When no instance defers, nothing is announced." | At a start where every bound is zero, nothing is announced, as before. An instance with a bound above zero that comes back and defers nothing is announced, also when no other one defers |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | "Initial readiness and event/source settlement include the final End receipt." | The same, but for one case: a refresh whose BoRR is refused with `ErrEndOfRIBNotSent` follows the marker, so readiness does not include it. An event settlement passes over it too, and a source settlement includes a refresh only once it has begun: with `manual-eor` the wait could last for ever, and such a refresh has read no route. The page also let that refresh hold back the ordinary routes of the neighbor. It holds back none |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | "Final destination markers have their own target-actor obligation; without positive exact completion evidence that obligation remains named." | A failed End-of-RIB request or report is no such obligation. Neither carries a route. The replay stays owed while the session is up, and its repeat does both steps again. The engine sends the marker of a family once and counts one report, so a step that did arrive changes nothing |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | "On healthy completion, the existing departure worker prunes the ended actor; an unknown final result keeps only that captured actor's target obligation named." | The worker prunes the ended actor whatever the result was. A session that ended owes neither a marker nor a report |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | "The next input or finite settlement retries the current path; the worker does not wake itself repeatedly after a failure." | The lane of a client that still owes a validation change also wakes itself, after 1 second and then after twice the last pause, up to 30 seconds. A quiet network would otherwise leave a client with a route that was rejected |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | "only a new session of the client starts another replay" | A failed replay is repeated without a new session, by a settlement or by a timer, in the cases of point 6 |
| `docs/architecture/plugin/rib-storage-design.md` | Route-server optional replay read failure | "A failed optional receive-store page read does not suppress the selecting RIB's mandatory FlowSpec phase or the original destination's End-of-RIB/readiness report." So a replay that misses stored routes is reported as done | A store that is absent at the first call: as before. Any other failed read, refused or not answered in time: the FlowSpec rules still go out, but `bgp-rs` asks for no End-of-RIB and does not report. The neighbor's marker leaves when the fence falls, with a warning |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | "A page-read refusal is warned about and mandatory selecting-RIB FlowSpec replay, End-of-RIB and readiness continue." Today that holds for a read that ran out of time too | A store that is absent at the first call: as before. Any other failed read, or a store that does not reach the cut in five seconds: the FlowSpec rules still go out, with no End-of-RIB request and no report |
| `docs/architecture/plugin/rib-storage-design.md` | Original source catch-up before cold membership | A projection that stays pending "for the whole replay ends it with no page, no End-of-RIB and a lifecycle error". For the route server, "A refused projection is an optional read failure", which is reported as done. The reflector waits for its live sources only | A projection that stays pending, and one that is refused, end the replay in the same way: the FlowSpec rules, no page, no request for an End-of-RIB, no report and the error. Ze's own End-of-RIB leaves 150 seconds after the session came up, or after the last rule. The reflector also reads on until the store's position reached the last UPDATE that it had processed itself, which covers a source that ended |
| `docs/architecture/plugin/plugin-system.md` | RS cleanup admission and settlement | "Its combined settlement function uses the applied request's work deadline to join departures, UPDATE/validation workers, superseded replay lifetimes and actual captured output. It changes removed membership and releases empty source leases only after those joins succeed." | The settlement joins no running replay, and the rest as before. A replay has no total limit since a page starts its budget again. Whoever joined it could wait for minutes, so the settlement was refused, and `bgp-gr` then dropped the purge of the expired routes. A page read before the cleanup still brings none of them back, because each route is judged in the step that admits it. A replay that is still owed starts after the cleanup |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector original sessions and retained membership | "The registered event-settlement callback joins admitted and superseded peer-UP replays, validation batches, live forwards and departures under its finite application deadline, then releases leases whose last retained route was removed. Failed settlement keeps its obligations pending. Final source and SENT purge follows successful applied cleanup; a replay-only join cannot confirm that cleanup." | The callback joins live forwards, admitted stored pages, admitted validation relays and departures, and no replay, for the same reason. A page that was admitted before the cleanup is output, and is still joined |
| `docs/architecture/plugin/rib-storage-design.md` | Route-server optional replay read failure | "The ordinary event loop only decodes and seals exact current admission; the off-loop callback joins workers, superseded replays, native departures and enrolled outputs before purging membership or releasing a lease." | The callback joins workers, native departures and enrolled outputs, and no replay, for the same reason. It starts the owed repeats only after the purge |
| `docs/architecture/forward-congestion-pool.md` | The replay fence | "A captured forwarding request keeps ownership of its source until all admitted destinations finish. Its worker reserves at most a channel's worth of additional live carriers and one initial replay carrier in overflow. A refusal or cancellation returns to the request as an error." So a live change for a client behind its fence was dropped at the end of the request, or when 64 of them waited | A live change for a held client leaves the request for the queue of that client, with bytes of its own. The request keeps the writes to the other clients, the first routes, and the announcements of a retained source. The page has a section for this, "A live change outlives its call" |
| `docs/architecture/forward-congestion-pool.md` | The replay fence | "A process that never reports readiness keeps its peer's fence up for the life of that session." Wrong: the fence fell after 60 seconds | The fence falls after 150 seconds without progress |
| `docs/architecture/api/process-protocol.md` | Captured cached forwarding targets | "The existing cache consumer is acknowledged once for each unique ID, after all target writes have joined, also on partial refusal or cancellation." And "A runnable carrier is refused when the channel is full and no ordered overflow is pending." | The acknowledgement follows the writes that stayed with the call. A live change for a held client, one that a full channel cannot take, and one that nobody began to write at the deadline are queued for their client. Success means written, or queued in order |
| `docs/architecture/update-building.md` | Bound cache and stored replay completion | "Its source guard remains enrolled until each target's final flush or cancellation joins; only then does the caller's existing cumulative cache acknowledgment advance." | The same for the targets that stay with the call. A change that is queued for a held client holds the cached UPDATE itself, so the guard and the acknowledgement do not wait for it |
| `docs/architecture/behavior/peer-lifecycle.md` | In-place import invalidation (RFC 8212 D-2), row "Apply" | "every Established destination's writer is joined (pool barrier then `writeMu`)" | The writer of each Established peer of the network instance of the source is joined, for what it can write now. What a hold keeps is judged later by the outcome. The rows "Abort" and "Finalize" say when it is released or dropped |
| `docs/architecture/behavior/peer-lifecycle.md` | Configuration restore admission | "Before the firewall can switch, the reactor drains the affected receive frontiers, subscriber application and the resulting destination writes." | The same, but for a change that waits behind the fence of a client. The running policy admitted it, and it leaves when the fence falls |
| `docs/architecture/core-design.md` | Policy address-group resolution and `ConfigReads: ["policy"]`, the change of the local disposition | "rejection drains queued forwards and joins the writer before withdrawing recorded advertisements" | The reject waits for the write in hand and for what the writer can write now, then withdraws at once. The policy in force later decides about the rest |
| `docs/architecture/core-design.md` | 18a. BGP Peer Reload: Swap or Restart | "Rolled-back reloads discard staged peers and send no UPDATEs." | One exception: a client that was sent a table without a source, because the same transaction changed the import policy of that source, gets one more pass when the transaction has ended |
| `docs/architecture/api/process-protocol.md` | Filter Insertion, the rolled-back reload | "Import-policy edits remain next-update-only, and rolled-back reloads send no UPDATEs or withdrawals." | The same exception. After an abort, that pass sends the routes of the source that was left out. `docs/guide/bgp-policy.md` had the same sentence and says the same now |
| `docs/architecture/api/process-protocol.md` | Cached-write errors and joined output | "its bound maintenance path joins synchronously after that destination's FIFO" | A request that names a sent receipt waits for the earlier writes that can go out now, 5 seconds at most, and is then written. The rule has a section of its own, "What a bound write waits for" |
| `docs/architecture/route-selection.md` | AIGP session policy | "Failure of the mandatory metric feed terminates the subprocess connection." So one late answer ended the RIB | A refused or half-written poll ends it at once, and an engine that answers no poll in time for 60 seconds ends it then. One late answer does not. The plugin then ends with status 1, and no longer as if it had been stopped |
| `docs/architecture/route-selection.md` | Phase 2: Best-Path Selection (RFC 4271 Section 9.1.2) | "A revision-feed failure raises a bounded error report before closing the plugin, retaining the feed's mandatory-dependency behavior." | A poll that is refused or not written whole ends the plugin at once, and so does an engine that answers no poll in time for 60 seconds. One late answer raises a warning, and the plugin goes on |
| `docs/architecture/forked-route-install.md` | Scope | "a failed live poll closes the plugin connection so engine-side disconnect cleanup removes its routes" | The same |

### Choices for Thomas

None. He is told of one thing: the RFC orders the table before the marker in every session.
His ruling stays in force for neighbors and for processes that create routes.

## Implementation Steps

1. **Phase: Wiring** -- `end-of-rib-follows-table` and its forked twin, and the changed check of the two `gr-restart-defers-by-default` tests
   - Tests: these four
   - Verify: they are reachable through a session and through `request restart`, and red because the marker comes before the last prefix
2. **Phase: what the owners say** -- the first keys and the aggregates in `bgp-rib`; the report beside a refused BoRR; the completion of an instance that defers nothing; the time budget in `bgp-rs` and `bgp-rr`; the cut in `bgp-rr` and its wait for the store; the failed replay in all three owners, the absent store, the declared timeout of the two commands of `bgp-adj-rib-in`, and the judged changes of the four tests that pin a report after a failed read
   - Tests: the tests of `plugins/rib`, `plugins/rs`, `plugins/rr` and `plugins/adj_rib_in` in `### Unit Tests`
   - Pages: `rib-storage-design.md`, `structural-forwarding.md`
3. **Phase: the marker** -- the wait, the place in the forward queue, the fence timer that counts from the last progress, the queued teardown, the order of the quiesce reasons, the judged change of `TestInitialSyncMarkerWaitsForNoProcess`, the live changes for a held client (point 12), the lanes of `bgp-rr`, the repeat of a refused purge in `bgp-gr`, and what a change of the import or export policy does with a held client (points 13 and 14)
   - Tests: the marker, fence, teardown and quiesce tests of `reactor`, its tests of AC-15 to AC-17, those of `plugins/rib`, `plugins/rs`, `plugins/rr` and `ribevents` for AC-16 and AC-17, those of `plugins/rr` and `plugins/gr` for AC-14, and those of `internal/component/plugin/server`, `pkg/plugin/sdk` and `internal/test/pluginengine` for point 12; for AC-14 (e), in `reactor`, `TestRemovedPathIsWithdrawnFromTheClient`, `TestEndedRemovalStopsAtItsMessage`, `TestForgottenSessionLosesTheRouteItWithdrew`, `TestForgottenSessionWaitsForItsLastLease` and `TestRemovalAfterTheSessionEndedIsNotLeft`, in `plugins/rs` and `plugins/rr` `TestRemovedPathNamesItsSession`, in `plugins/rs` `TestRemovedFlowSpecRuleNamesItsSession`, and the functional tests `bgp-rs-rpki-withdraw-relay` and `bgp-rr-rpki-withdraw-relay`; `end-of-rib-follows-table` and its twin turn green; one run of the plugin and encode suites (A-4)
   - Pages: `peer-lifecycle.md` (the marker and the decision rows), `plugin-system.md`, `process-protocol.md`, `api/architecture.md`, `api/commands.md`, `wire/capabilities.md`, `functional-tests.md`, `plugins.md`, `plugin-development/protocol.md`, `quickstart.md`, the YANG description of the declaration; for the held clients `forward-congestion-pool.md`, `process-protocol.md`, `structural-forwarding.md`, `rib-storage-design.md`, `update-building.md`, and `graceful-restart.md` for the repeat of a purge; for the policy changes `forward-congestion-pool.md`, `peer-lifecycle.md`, `core-design.md`, `rib-storage-design.md` and `replay-cursor.md`; for `OnStopping` `handlers.md` and `README.md` of `docs/plugin-development`
4. **Phase: the hold** -- the second fact, its limit and the new reason; the fence timer stands still during a hold; the engine that answers a `bgp-rib` in its own process late (point 16), which the forked twin of `gr-restart-defers-by-default` needs, with the judged change of `TestRemoteMetricRevisionFeedUnansweredRequestIsBounded`
   - Tests: the hold tests of `reactor`, `TestReplayFenceOutlivesTheHold`; the tests of AC-18 in `plugins/rib`; the two `gr-restart-defers-by-default` tests turn green
   - Pages: `peer-lifecycle.md` (the hold), `route-selection.md`, `forked-route-install.md`, `configuration.md`, `graceful-restart.md`, `docs/features/bgp-protocol.md`, `command-reference.md`, `command-catalogue.md`, the two other YANG descriptions
5. **Phase: interop and records** -- the two scenarios, the records of `RFC4724-4-1`, `RFC4724-4.1-7` and `RFC4724-4.2-9`, `features/bgp-protocol.md`, `website/compare/bgp.md`
   - **Goal gate:** a neighbor reads all 2,000 prefixes before the one End-of-RIB, in an ordinary session and after a restart, with `bgp-rib` internal and forked. The restart test is red when the hold ignores `selection-complete`, and all four are red when the marker ignores the reports

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 to AC-18 each proven |
| Policy changes | Every way in which a change of the import policy ends wakes the clients whose queue waited for it, a failed owner and an expired receipt included. No pass settles a generation above the one that forwards carry |
| Held clients | Every way in which a call of `bgp-rs` or `bgp-rr` ends for a live change leaves it written, or queued with bytes of its own, or reports why not. What stays with the call is only what point 12 names. An item in the queue holds nothing that the end of its call frees |
| Failed reads | In each of the three owners, every error between the peer-up and the report ends with no report and no End-of-RIB request, but for a store that is absent at the first call and a route that the engine or the owner decided against. Every place that drops an error, or answers it with an empty value, is read, and is either changed or named in `## Known Limitations` |
| Limits | In `bgp-rs` and `bgp-rr`, no step of a replay that has not failed runs outside the shared budget between the peer-up and the report: not the 60 seconds of the FlowSpec rules, nor a call to the engine, nor the report. No single call of `bgp-rib` to the engine is longer than the budget |
| Feature completeness | Each user story has a working path |
| Correctness | The first keys leave before later ones, and every way in which one of them is settled takes it out of the set, a key that was withdrawn meanwhile included |
| Correctness | Every way in which a hold ends by its rule asks for the second fact, the reload of child 1's AC-26 (a) included |
| Data flow | The reactor names no plugin. It counts the receivers of the event and reads the declared fence owners |
| Locks | The subscriber takes the lock of one hold alone. The sync waits with no lock. No worker of `bgp-rib` sends an aggregate |
| Limits | Each wait ends when the session ends, when Ze stops, and at its limit |
| Rule: stale comments | `peer_initial_sync.go`, `peer.go`, `peer_run.go`, `source_policy_reload.go`, `registry.go`, the comments of the tagged tests in `peer_initial_sync_test.go` and `api_sync_test.go`, and `session-ready-contract.ci` say that the marker waits for no report. `rs/replay_read.go`, `rr/rr.go` and `rr/replay_retry.go` say that a failed read is still reported as ready. `rib/rib_replay.go` says the same of a group with no answer |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The marker follows the table in an ordinary session | `end-of-rib-follows-table.ci` and its forked twin |
| The marker follows the routes after a restart | `gr-restart-defers-by-default.ci` and its forked twin |
| The ruling of 2026-09-18 stays | `TestInitialSyncMarkerWaitsForNoProcess`; `TestReadyIgnoresKeysAfterTheSessionStart` |
| Helpers of two other implementations lose no route | The two interop scenarios |
| No page still says that the marker waits for no report | A search of `docs/` for "waits for no" and "2026-09-18" |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Resource exhaustion | The first keys are a second set of keys for each session, gone at the report. A neighbor that reads slowly keeps its own live changes parked, inside the bounds of the forward pool |
| A neighbor that keeps the marker back | It can delay only its own marker, never another neighbor's or the hold beyond its limit |
| A process that sends `selection-complete` | Only the registered sender of the message can. A false one ends the second wait early, and the rule of the hold still holds |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- A report says only what its sender knew when it was asked. `bgp-rib` learns of a held peer at the release, so the hold has to end after the selection, or the report is true and worthless.
- "Nothing is pending" and "what was owed at the start is done" are two facts. Only the second one has a certain end, and only the second one is the initial update.

## Owned journal rows

None. No open journal row describes this defect.

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The marker follows the reports of the fence owners in every session, each about what was owed at the session start, with one limit of 150 seconds without progress | `### Alternatives set aside` | The RFC orders it in every session. The fence owners are the ones that send Ze's table, and their report then has a certain end |
| `selection-complete` is a second condition of every hold that ends by its rule | `### Alternatives set aside` | The signal exists, on both transports, and a cold hold has the same race |
| The engine queues a live change for a held client, and the caller goes on. Only an announcement of a retained source waits | `### Alternatives set aside` | The queue, its order, its bounds and its judgement of an ended source exist. A purge then waits for nothing that a slow client can keep back for minutes, but for that one case, and its repeat bounds that |

## Known Limitations

- Routes that a process creates after the session came up, and the VPN routes of a late resync, can follow the marker. A helper drops its old copy for that moment. The ruling of 2026-09-18 stays for them.
- A marker that a process asks for during the wait takes the place of Ze's own, as today. It can then come before the table (AC-11 (c)).
- An End-of-RIB arrives later than today in a session with a large table, by the time the table takes. A neighbor that waits for it, or that asked for a refresh (RFC 7313 Section 4), waits that much longer. Routes arrive as fast as today.
- With `establish-wait` on a cold start, the routes that are still deferred follow the marker (AC-6 (d)).
- An owner that is stuck, or whose replay failed, gets its neighbor a marker without the rest of the table, 150 seconds after the last progress and with a warning (R-3 to R-5). Its live changes wait as long, where they wait 60 seconds today.
- A forked receive store reports no position, so `bgp-rr` then has no cut. Its replay ends as today, when a page adds nothing or after its ten rounds. A route that graceful restart retains can then be missed when its source ended just before the client came up, as in `bgp-rs` today.
- The store's position is the highest UPDATE it took. When a source ended, an UPDATE of it with a lower number can still be on its way to the store after a higher one of another source arrived. A replay that ends in that moment misses the route, in `bgp-rr` as in `bgp-rs` today.
- The engine gives `bgp-rs` and `bgp-rr` 30 seconds to have one page written, as today. A neighbor that reads one page more slowly than that fails the run. The repeat goes on after the last page that was written (point 6). The marker leaves when a repeat succeeds, or 150 seconds after the last route.
- When the receive store is stopped as a client comes up, the client gets the marker without the stored routes, because Ze does not hold them then (point 7 of the design). The same happens after a reload attached a store, or after one was restarted: the store counts as level with a source before that source has answered the ROUTE-REFRESH, so a client can read an empty table and the End-of-RIB first, and the routes after it (`rib-storage-design.md`, "Original source catch-up before cold membership"). A plain ROUTE-REFRESH has no end that Ze could wait for (RFC 2918). A helper drops its old copy for that moment.
- A `bgp-rs` or `bgp-rr` in another process than `bgp-rib` takes FlowSpec rules that it could not read, or was never told how to read, for no rules, and reports. No neighbor misses a rule by it: Ze refuses a configuration in which such an owner serves a neighbor with a FlowSpec family (point 6 of the design), so the neighbors of this owner take no rules.
- `bgp-adj-rib-in` sends stored routes itself only to a neighbor that no `bgp-rib`, `bgp-rs` or `bgp-rr` serves. Ze loads `bgp-rib` with every `bgp` block, so an operator meets it only when the `bus` block of that neighbor leaves out `bgp-rib` and keeps the store, for example with `send { to [ /bus/endpoint/bgp-adj-rib-in ]; }`. The marker follows these routes (point 1 of the design). When their sending fails or takes longer than its 30 seconds (five for a store in another process, which is then stopped), the marker leaves without the rest, and the store raises `doctor-bgp-peer-up-replay-incomplete`, as today. This stays, because nobody runs a neighbor this way: it gets one copy of the table, and never a change or a withdrawal after it. The fence declaration would also do harm there. Ze takes a process that declares it for a forwarder, and refuses a change of the import policy when no `bgp-rib` is attached beside it (`requireSentOwner`).
- `bgp-rib` leaves out of the Adj-RIB-Out replay a route whose recorded export input it cannot read, and reports, as today. It can never send that route again, so to wait for it would change nothing. The log names its family and prefix (`stampReplayInput`).
- An aggregate that Ze could not send does not keep back the report (AC-7), so it can follow the marker.
- A replay that reads for two minutes and finds no route that its owner may send has failed, because no page was written. The whole replay has the same two minutes today.
- When `bgp-rib` alone is restarted during the hold, it reports nothing, and the hold ends 30 seconds after the longest bound (AC-6 (b)).
- An announcement that was queued for a held client is not written when the session of its source ends first, also when graceful restart retains the route. The route came after the client's cut, so no replay sends it either. Where `bgp-rib` elects a route for the client, it can send it. Elsewhere the client keeps the version it had, or none, until the source announces the route again or the client gets a new session. Today the change is lost in the same case, and also when the source stays up.
- A relayed announcement of a retained source that runs out of time behind a fence is reported. The lane of `bgp-rr` keeps it as owed and tries it again. `bgp-rs` does not try it again, so the client can miss that change until the source is back.
- Nothing slows a source down for a client that stays behind its fence. The bound is the forward pool, which ends the session of the client at last (R-12).
- When the receive store crashes during a replay and a new one runs before the repeat asks, nothing tells the owner that it reads another store. The repeat goes on from its position in the old one, passes over the routes that the new one numbered below it, and can report the replay as done. The client then misses these routes until their sources announce them again or it gets a new session. To see the change, each page would have to name the run of its store.
- A queued teardown sends no marker either when the owners have reported and a live forward still waits in the queue of the neighbor. This is accepted: the NOTIFICATION ends the session.
- When the first run of a replay of `bgp-rr` failed, no source gets a new lane, while the fence of that client can still be up. When a source ends in that time, each of its UPDATEs that waits can then hold up all events of `bgp-rr` for up to 30 seconds. It lasts until the fence falls, 150 seconds after the last progress. To keep the lanes open for the life of a session would cost more: beside one slow client, a lane of a live source would grow until the read buffers of all sessions are used up.
- While a change of the import policy of a source is open, a client whose queue holds an announcement of that source gets none of the live changes behind it either. This ends when the change is accepted, or when each owner answered its undoing.
- A commit that lets the export policy of a client accept again reads the receive store inside its own transaction, and does not wait for an UPDATE that Ze accepted just before and that has not reached the store. Read, not tested. A client that was sent the table without that route gets it when the source announces it again.
- `ospf`, `isis`, `static`, `connected`, `rsvp-te` and `redistribute` use the same route sink in their own process. They still wait without a limit for the answer to a route request, as today. When the engine refuses a request three times, their sink closes the connection and the plugin ends with status 0, as today. Only `bgp-rib` reports it and ends with status 1.
- When `bgp-rib` ends by the limits of point 16, Ze does not start it again by itself, because its failure policy stays `ignore`. The router then has no BGP RIB until the operator restarts the plugin or reloads the configuration. The error, its fix and the exit status say so, where today the end looks like a stop.
- A long outage with many network instances can end `bgp-rib` with status 0. When the engine answers at last, more than 100 late answers in a row, with no other line between them, close the connection (`maxConsecutiveBadLines`), and the plugin can take that for a stop. Read, not tested.
- An UPDATE that waits longer than 5 seconds for the engine is a failed delivery, and stays one until `bgp-rib` is started again (point 16). Read, not tested.
- The error report about a route request of a VRF that runs no BGP names no network instance. The log names its route table.
- The 60 seconds of the metric feed are checked between two selections. When the engine goes silent while a selection runs, each next hop that is not in the cache waits its own 5 seconds first, so the end comes later. Read, not tested.
- A metric poll that was never sent, because other messages held the connection past its deadline, counts as one that was not answered in time (`requestNotSent`, `internal/component/bgp/plugins/rib/rib_remote.go`, since faa213a353). So it ends the plugin after 60 seconds and not at once. `TestRemoteMetricPollThatWasNotSentKeepsTheFeed` covers it.
- During a commit that takes the import policy away from a source, the marker can pass a first route that changed and is parked for that decision.

## RFC Documentation (Scope: protocol)

`// RFC 4724 Section 4` with the quoted sentence of `RFC4724-4-1`, and `// RFC 4271 Section
3` with the sentence on the initial data flow, stand above the wait of the marker. `// RFC
4724 Section 4.1` with the sentence of `RFC4724-4.1-7` stands above the second condition of
the hold.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Sections 4 and 4.2 (`RFC4724-4-1`, `RFC4724-4.2-9`) | Any peer. The marker follows the first routes in every session | `manual-eor`; a marker that a process asks for | `end-of-rib-follows-table.ci`, `TestMarkerFollowsReplayReport` | `TestInitialSyncMarkerWaitsForNoProcess`, `api-manual-eor` |
| RFC 4724 Section 4.1 (`RFC4724-4.1-7`) | `graceful-restart` on a peer and no `update-delay`. After a restart, the marker follows the selected routes | `max-delay 0`; `establish-wait` on a cold start | `gr-restart-defers-by-default.ci`, `TestRestartHoldEndsAfterSelectionComplete` | `TestEstablishWaitEndsTheHoldAlone` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-18 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path` for `internal/component/bgp/reactor/`, `internal/component/bgp/plugins/rib/`, `internal/component/bgp/plugins/rs/`, `internal/component/bgp/plugins/rr/`, `internal/component/bgp/plugins/gr/`, `internal/component/bgp/plugins/adj_rib_in/`, `internal/core/bgp/ribevents/`, `internal/component/plugin/server/`, `internal/test/pluginengine/`, `pkg/plugin/rpc/` and `pkg/plugin/sdk/`, `./le test functional plugin` and the encode suite once, because every session is reached, `./le test integration` for the two interop scenarios, and what `./le repo changed scope print both` adds. No agent runs any `./le verify` command
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

### TDD
- [ ] Tests written
- [ ] Tests FAIL (paste output)
- [ ] Tests PASS (paste output)
- [ ] Boundary tests for all numeric inputs
- [ ] Functional `.ci` tests for end-to-end behavior
- [ ] Interop tests for protocol features

### Closure
- [ ] Append `plan/templates/TEMPLATE-CLOSURE.md` and complete every section in it
- [ ] `/ze-review` gate clean, recorded via `internal/le/spec/review.go`
- [ ] Any lesson routed to its governing surface under `ai/rules/planning.md`; no lesson artifact created merely for closure
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)

---

Three closing agents wrote these sections, one on 2026-12-30 and two on 2026-12-31. None ran a
test. A test result below comes from a lane log that the second or the third one read, or from the
source that the row names. The lanes u27, g33, j29, p32, d35, s38, f40, g43, h62, k64, r70, u73, 75,
77, 81 and 84 are runs on Linux, and none of them ran on the commits of 2026-12-31. The lanes 91,
96, 99 and 105 ran on Linux on 2026-12-31.

## Implementation Summary

### What Was Implemented
- bd2ee6c66c: the marker behind the first routes of the fence owners (`awaitFirstRoutes`, `sendInitialMarkers` in `internal/component/bgp/reactor/initial_sync_marker.go`), the second fact of the startup hold (`meetRuleLocked`, `selectionComplete` in `internal/component/bgp/reactor/update_delay.go`), the fence that counts from the last progress, the first keys and the aggregates in `bgp-rib`, the budget, the cut and the repeat in `bgp-rs` and `bgp-rr`, the live changes of a held client (`handOver` in `internal/component/bgp/reactor/relay_bound_handover.go`), the policy changes of points 13 and 14, the repeat of a refused purge in `bgp-gr`, and `OnStopping`
- 207ce9fc83: the two interop scenarios, and four functional tests moved to `test/plugin`
- fcc2f80911: a defect found beside this work. A departure no longer waits for a slow client
- c2288af4e2: the tests of A-1 and A-3
- dfa0b474e6: the engine that answers late (point 16)
- c01b8ea7a0: the two `gr-restart-defers-by-default` tests moved to `test/plugin`
- faa213a353: a metric poll that was never sent counts as one that was not answered in time
- 3378358b2b: the functional tests of AC-1 (c) and AC-5 (c) and (d), and the unit test of the second arm of AC-18 (b)
- 74d081b883, a608e6ceb3 and 01ca4cd49f: the pages and comments of the review findings, and the news fragment

### Bugs Found/Fixed
- A departure that waited more than 30 seconds for one client held back every later withdrawal. Covered by `TestDepartureDoesNotWaitForTheFence` and `TestPurgeBeforeAFencedAddPathDeparture` (package `reactor`)
- A forked `bgp-rib` ended with status 0 at one late answer. Covered by the tests of AC-18
- `rib-pipe-received-count-accounted` gave its TACACS+ server no policy for the report of `bgp-rib` (A-4). Corrected in 3e62af177f, with `docs/guide/tacacs.md`, "Commands of Ze's own plugins"

### Documentation Updates
- The pages of `### Documentation Update Checklist` were changed in bd2ee6c66c, 207ce9fc83, fcc2f80911 and dfa0b474e6, but for the ones in the next three points
- Finding c2-1 of the review: texts that said that the marker waits for no report, in `ze-plugin-engine.yang` (with the generated `compiled.go`), `docs/guide/configuration.md`, `docs/guide/quickstart.md`, `docs/architecture/wire/capabilities.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/api/architecture.md` and `docs/plugin-development/protocol.md`. Corrected in 74d081b883 and a608e6ceb3
- Corrected at the first closure, for the same claim: `docs/architecture/api/commands.md`, "Session Commands". Anchor: `initial_sync_marker.go` `awaitFirstRoutes`
- Written at the second closure, committed in 01ca4cd49f and 816a3c21ba: the `## Design decisions` section of `docs/architecture/behavior/peer-lifecycle.md` with the ruling of 2026-09-18, which this spec promised and no commit had; the section `show bgp update-delay` of `docs/guide/command-catalogue.md`, which lacked the new reason; the link to `peer-lifecycle.md` in the session-ready declaration of `docs/architecture/api/process-protocol.md`
- `./le doc check all` on 2026-12-31, after the three edits above: red. The failures that the second closing agent saw name the published website and wiki, which follow at the next publication, and a missing README of `internal/iter`. None names the three pages
- `./le doc check all` again at the third closure, on 2026-12-31: red for two reasons. The catalog of the wiki lacks the new text of `clear bgp rib out`, which follows at the wiki sync. `internal/iter` has no README and no design page, which is not of this work
- Checked at the third closure with `git log` on the line `Spec-work: bgp-graceful-restart-rfc-defects`: each of the twelve pages of the 35 `departs` rows, the news fragment, and each page that it names has at least one such commit
- Corrected at the third closure: the news fragment said that no comparison page is concerned. It names `website/compare/bgp.md` now, which 207ce9fc83 changed, and two more pages that this work changed (`docs/guide/tacacs.md`, `docs/plugin-development/protocol.md`)
- Public pages: `features/bgp-protocol.md` and `website/compare/bgp.md` in 207ce9fc83; `docs/guide/graceful-restart.md`, `docs/guide/configuration.md`, `docs/guide/plugins.md`, `docs/guide/bgp-resilience.md`, `docs/guide/route-reflection.md` and `docs/features/bgp-protocol.md` in bd2ee6c66c; `docs/guide/tacacs.md` in 3e62af177f; `docs/guide/quickstart.md` with c2-1. `docs/guide/command-reference.md` has the new reason
- Wiki pages left behind until the next wiki sync: `graceful-restart.md`, `upgrade-and-restart.md`, `bgp-gr.md`, `bgp-rib.md`, `show-commands.md`, `command-reference.md`, `quick-start.md`

### Security review
| Check | What the code does |
|-------|--------------------|
| Resource exhaustion | The first keys of a session are a set of keys without payload, dropped at the report (`completeReady`, `internal/component/bgp/plugins/rib/rib_selected_dispatch.go`). A live change of a held client goes to the overflow of the forward pool (`handOver`), whose bounds apply (R-12) |
| A neighbor that keeps the marker back | The wait is on the sync goroutine of that one session, with no lock held (`awaitFirstRoutes`). It ends with the session or with the fence |
| A process that sends `selection-complete` | `bgp-rib` declares the message among its sends (`ribBusSends`, `internal/component/bgp/plugins/rib/register.go`). The event alone does not end the hold (`meetRuleLocked`). The gate of the engine calls has a refusal for a message that the registration of the sender does not declare (`formatBusUndeclaredRefusal`, `internal/component/plugin/server/bus_op_gate.go`) |

### Deviations from Plan
- A-4 was broken for one functional test. The test was corrected and the code was not (`## Mistake Log`)
- Point 16 and AC-18 joined the spec during the work, because the forked functional test could not be proven without them
- The commits carry `Spec-work: bgp-graceful-restart-rfc-defects`, the stem of the parent, and not the stem of this spec. Thomas agreed on 2026-12-31 that such commits count when the child closes (`plan/records/ruling-closure-counts-umbrella-corrections.md`)
- `peer-lifecycle.md` has one decision row and not the two that `### Documentation Update Checklist` announces. `docs/architecture/README.md`, "Page format", keeps that table for decisions as Thomas stated them, and the second one is not his. The text above the table says so, and the section on the marker states the rule

## Mistake Log

| Kind | What happened | What was true instead | How discovered | Action |
|------|---------------|----------------------|----------------|--------|
| assumption | A-4: no functional test needs the marker before a time | `rib-pipe-received-count-accounted` did. Its TACACS+ server refused the report of `bgp-rib`, so the marker left after 150 seconds | Each red test of the suites ran again on a8a273f431~1 and bd2ee6c66c~1 | The test gives its server the policy, and the guide says what to permit (3e62af177f) |
| approach | One late answer of the engine ended a forked `bgp-rib` | A busy machine is enough for that, and the router then has no RIB | The forked `gr-restart-defers-by-default` was red under load | Point 16, dfa0b474e6 |
| approach | Row 7 of the Documentation Update Checklist said that `wire/capabilities.md` is corrected, and no commit did it. Other published texts were missed too, or corrected in one section and not in another (c2-1). Two code comments on a failed replay stayed (c2-2), and there was no news fragment (c2-3) | These texts still denied the wait for the fence owners | The independent review, and a search at closure for the old claim | c2-1 to c2-3 are corrected (`### Run 2`). The rest is in `### Documentation Updates` |
| approach | The work ran under the claim of the parent spec | The closure gates counted only commits with the stem of the spec that closes, so they saw none of the corrected pages. A dry run refused all 35 `departs` rows | Reading `departureRefusal` and `newsPagesProblems` at closure, and the dry run of 2026-12-31 | The gates count the commits of the umbrella too (`umbrellaChangeSet`, `internal/le/commit/designapproval.go`), as Thomas agreed on 2026-12-31 |
| approach | The news fragment said that no comparison page is concerned | 207ce9fc83 had corrected `website/compare/bgp.md` for this work | Comparing the fragment with the commits at the third closure | The fragment names the page |
| approach | The first closure text cited lane j29 for the interop reds and no lane for the green runs | The two runs without a break in j29 were red too, at assertion 16. Both scenarios passed in g33 after the checker was corrected | Reading the logs at the second closure | The rows below name g33, r70 and u73 for the green runs |

## Implementation Audit

### Requirements from Task
| Requirement | Status | Location | Notes |
|-------------|--------|----------|-------|
| The marker follows the first routes of the fence owners, in every session | Done | `internal/component/bgp/reactor/initial_sync_marker.go` `awaitFirstRoutes`, `queueInitialMarkers` | |
| After a deferred start it also follows the route selection | Done | `internal/component/bgp/reactor/update_delay.go` `meetRuleLocked`, `selectionComplete`; `internal/component/bgp/reactor/deferral_bound.go` `onSelectionComplete` | |
| No route waits for a marker | Done | `internal/component/bgp/reactor/peer_initial_sync.go` `sendInitialRoutes` | The gate opens before the wait |
| The fence timer | Done | `internal/component/bgp/reactor/peer.go` `lowerReplayFence`, `expireReplayFence`, `suspendReplayFenceTimer` | |
| The report of `bgp-rib` after the aggregates, about the first keys alone | Done | `internal/component/bgp/plugins/rib/rib_selected_first.go` `reportDueLocked` | |
| No report of a replay that is not complete, in `bgp-rs`, `bgp-rr` and `bgp-rib` | Done | `internal/core/bgp/ribevents/replay_budget.go` `ReplayTimeBudget`; the replays of the three owners | |
| A live change for a held client is not dropped | Done | `internal/component/bgp/reactor/relay_bound_handover.go` `handOver` | |
| A late answer does not end a forked `bgp-rib` | Done | `internal/component/bgp/plugins/rib/rib_remote.go` `runRemoteMetrics`; `internal/component/bgp/plugins/rib/rib_remote_client.go` `routeClient` | |
| A policy change does not wait for a held client | Done | `internal/component/bgp/reactor/forward_pool_barrier.go` `settlePeerForKey` | |

### Acceptance Criteria
| AC ID | Status | Demonstrated By | Notes |
|-------|--------|-----------------|-------|
| AC-1 | Implemented and proven | `end-of-rib-follows-table.ci` and its forked twin; `TestMarkerFollowsReplayReport`, `TestMarkerFollowsQueuedReplayRoutes`; (c) `end-of-rib-follows-table-rs.ci` and `end-of-rib-follows-table-rr.ci` | (c): green in lane 96 and clean in 80 runs under load there, red there without the fence and when the marker leaves twice |
| AC-2 | Done | `TestInitialSyncMarkerWaitsForNoProcess`, `TestReadyIgnoresKeysAfterTheSessionStart` | |
| AC-3 | Done | `TestReadyIgnoresKeysAfterTheSessionStart`, `TestSlowReplayIsNotCutShort`, `TestReflectorReplayEndsAtItsCut`, `TestReplayFenceCountsFromTheLastProgress` | |
| AC-4 | Done | `TestReplayFenceCountsFromTheLastProgress`, `TestDepartedOwnerReleasesTheMarker`, `TestReplayFenceOutlivesTheHold`, `TestUnansweredReplayGroupDoesNotReport` | |
| AC-5 | Implemented and proven | `gr-restart-defers-by-default.ci` and its forked twin; `TestRestartHoldEndsAfterSelectionComplete`; (c) `end-of-rib-imported-table.ci` and `TestFedInstanceCompletesAfterItsFeeders` of child 1; (d) `end-of-rib-session-ends-first.ci` | (c): green in QEMU in lanes 91 and 96, red without the feeder in lane 91. (d): green in lane 96 and clean in 80 runs there, red in lane 91 without the fence and when the session is not forgotten |
| AC-6 | Done | `TestHoldWithoutReceiverEndsAsToday`, `TestRestartHoldGivesUpOnSelection`, `TestSelectionCompleteAloneDoesNotEndTheHold`, `TestEstablishWaitEndsTheHoldAlone` | |
| AC-7 | Done | `TestReadyFollowsAggregates`, `TestAggregatesEndWithTheirSession` | |
| AC-8 | Done | `TestRefreshBeforeMarkerDoesNotHoldReady`, `TestRefusedRefreshHoldsNoRoute`, `TestPostponedRefreshHoldsNoSettlement` | |
| AC-9 | Done | `TestQueuedTeardownWithRoutesOwedSendsNoMarker` | |
| AC-10 | Done | `TestInstanceBackWithoutItsHoldIsComplete`, `TestReportForARemovedInstanceDoesNotCount` | |
| AC-11 | Done | `TestQuiesceNamesTheOwedReplayFirst`; `TestMarkerFollowsReplayReport`, subtest `manual-eor`; for (c) `TestManualEORPeerReceivesOnlyTheRequestedMarker` and `api-eor-during-initial-sync.ci`, older than this spec | |
| AC-12 | Done | `TestReplayOutOfTimeDoesNotReport`, `TestMarkerWaitsForAnOwnerThatWaitsForItsSources`, `TestReflectorReplayEndsAtItsCut` | |
| AC-13 | Done | `TestFailedReadDoesNotReport`, `TestAbsentStoreStillReports`, `TestRejectedPageDoesNotStartTheBudgetAgain`, `TestFailedReplayStillAnswersOffers`, `TestReplayReadsDeclareTheBudget`, `TestOwedReplayRepeatsItselfInAQuietNetwork` | |
| AC-14 | Done | `TestPurgeDoesNotWaitForARunningReplay`, `TestSlowRepeatDoesNotHoldValidationRelays`, `TestSlowClientHoldsNoOtherAndNoPurge`, `TestRefusedCleanupIsAskedAgain`, `TestRemovedPathIsWithdrawnFromTheClient`, `TestForgottenSessionLosesTheRouteItWithdrew`, the two relay tests in `test/plugin` | |
| AC-15 | Done | `TestLiveChangesOutliveTheirCallersBehindTheFence`, `TestFencedClientHoldsNoOtherClient`, `TestFullChannelLosesNoLiveChange`, `TestParkedChangesOfAnEndedSource`, `TestRetainedSourceBehindTheFence`, `TestReceiptWithdrawalPassesTheFence` | |
| AC-16 | Done | `TestImportPolicyJoinPassesParkedChanges`, `TestParkedAnnouncementFollowsTheOutcome`, `TestParkedAnnouncementWaitsForTheOwnersOfAnAbort`, `TestImportPolicyChangeReachesTheClientsOfItsInstance`, `TestReplayDuringAPolicyChange` | |
| AC-17 | Done | `TestExportRejectBehindTheFence`, `TestParkedForwardsFollowADirectPolicyChange`, `TestForwardsFollowADefinitionChange`, `TestRestoredExportDoesNotWaitForItsTransaction`, `TestPolicyPassNamesASourceOutsideTheStore` | |
| AC-18 | Implemented and proven | The tests of AC-18 in `### Unit Tests`; the second arm of (b), an engine that answers each poll too late, `TestRemoteMetricLateEngineEndsTheFeed` | |

### Tests from TDD Plan
| Test | Status | Location | Notes |
|------|--------|----------|-------|
| The 104 test names of `### Unit Tests` | Done | Each was found as a function in the package that its row names | The closing agent read the claim of each, and the bodies of `TestMarkerFollowsReplayReport`, `TestRestartHoldEndsAfterSelectionComplete`, `TestSelectionCompleteAloneDoesNotEndTheHold`, `TestInitialSyncMarkerWaitsForNoProcess` and, in `bgp-rs`, `TestSlowReplayIsNotCutShort` and `TestReplayOutOfTimeDoesNotReport` |
| The ten functional tests | Done | `test/plugin` | None is left in `test/draft/plugin` |
| The two interop scenarios | Done | `test/interop/scenarios/` | |

### Files from Plan
| File | Status | Notes |
|------|--------|-------|
| The directories of `## Subsystems changed` | Done | Changed in the commits of `### What Was Implemented` |
| The description of the session-ready declaration in `internal/core/ipc/yang` | Done | Corrected in 74d081b883 (c2-1) |

### Audit Summary
- **Total items:** 9 requirements, 18 criteria, 3 groups of tests, 2 groups of files
- **Done:** all of them. AC-1 (c), AC-5 (c) and (d) and the second arm of AC-18 (b) got their tests on 2026-12-31
- **Partial:** 0
- **Skipped:** none
- **Changed:** the items of `### Deviations from Plan`

## Goal Validation (BLOCKING)

| Goal (from Task) | Evidence Type | Concrete Evidence |
|------------------|---------------|-------------------|
| A helper loses no route at Ze's End-of-RIB, in an ordinary session and after a restart | interop | `bgp-gr-restart-marker-order-frr` (FRR 10.7.1, 6m32s) and `bgp-gr-restart-marker-order-bird` (BIRD 3.4.1, 3m10s), both green on Linux amd64 on 2026-12-30 (lane g33). Green again the same day on later trees: FRR in r70 and u73, BIRD in r70. With the wait taken out, red in three of three runs each, at assertion 6 (lane j29). The handoff of that session gives the cause: the End-of-RIB left with 3,000 of 3,000 prefixes missing. The runs of j29 without a break were red too, at assertion 16, before the checker was corrected. Both ran again on Linux at the closure, because 74d081b883 changed when Ze sets the Forwarding State bit, which both scenarios read, and 816a3c21ba changed the peer-up of a held session. Result: both green (BIRD in lane 106, FRR in lane 107). In lane 106 the lab for FRR did not start, because Docker did not answer in time |
| The marker follows the table in every session, with `bgp-rib` internal and forked | functional | `end-of-rib-follows-table.ci` and its forked twin, 80 clean runs under load each (lane p32). The neighbor stops reading in the middle of the table, so an early marker fails the test |
| After a deferred start the marker also follows the selection | functional, unit | `gr-restart-defers-by-default.ci` and its forked twin, 80 clean runs under load each (lane h62). Both had failed under load before, in p32 and f40, for the reasons that `### Functional Tests` gives. One run of the test passed again in each of the lanes 81 and 84, on 2026-12-31. `TestRestartHoldEndsAfterSelectionComplete` reads the wire: nothing before the report of the selection, one marker after it |
| No route waits for a marker | unit | `TestMarkerWaitWakesParkedReplay`; `TestMarkerFollowsReplayReport` requires an open gate during the wait |
| A slow client loses no live change and holds back nobody | unit | `TestLiveChangesOutliveTheirCallersBehindTheFence`, `TestFencedClientHoldsNoOtherClient`, with recorded reds |
| A policy change does not fail or lose a route beside a held client | unit | The tests of AC-16 and AC-17. All 19 breaks of lane u27 were red, many of them in these tests |
| A forked `bgp-rib` outlives a late answer | unit | The tests of AC-18. 47 of 47 breaks red in lane f40 |
| Nothing else breaks | race detector, suites | Lane u27, all green with the race detector: `rs`, `rr`, `adj_rib_in`, `ribevents`, `rpc`, `gr`, `server` (selected), `sim`, `rib` and the whole reactor. With the departure correction, lane d35: `rr`, `rs` and the whole reactor again. After point 16, in g43, `rr` was green, and `rib` but for the one test that dfa0b474e6 then changed. Both were green after that change, in k64. On later trees, `rib` and the reactor were green in 75, 77 and 81. On the tree that became 816a3c21ba, lane 99 was green for `rib`, `gr`, `rr`, `rs` and the reactor, and for `end-of-rib-follows-table` and both `gr-restart-defers-by-default` tests. One run of selected reactor tests under the race detector ended red there, and its log is lost, so the test is not known. The message of that commit says that later repeats of the same combination passed. Lane 105 ran `rib`, `gr` and the reactor on the uncommitted repair texts of 2026-12-31, green. At the closure, on Linux, `end-of-rib-follows-table-forked`, `end-of-rib-follows-table-rs`, `end-of-rib-follows-table-rr` and `end-of-rib-session-ends-first` ran again, and `end-of-rib-imported-table` in QEMU. Result: all green (lane 106). `sdk` and `pluginengine` ran on macOS without the race detector. The plugin and encode suites (lane s38) both ended red. The handoffs of that day compare each red test with a8a273f431~1 and bd2ee6c66c~1, and one was ours (A-4). The second closing agent read that comparison and not the logs under it |

## Work Not Done

| What was not done | Why | The spec that now owns it |
|-------------------|-----|---------------------------|
| With TACACS+ authorization on and three or more sources, the replay question of `bgp-rs` and `bgp-rr` does not fit one TACACS+ argument of 255 bytes, so the replay fails and the client waits 150 seconds (`askReplaySourceBatch`). Found by reading, not run | It waits for an answer of Thomas: does the server judge the commands of Ze's own plugins? The journal row is in `plan/journal/bound-too-small-for-its-own-burst.md` | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-client-copies-out-of-step.md` (G-6) |

## Review Gate

| Field | Value |
|-------|-------|
| Artifact | the main session records it with `./le spec review record`, over this spec and its news fragment. All other files of the work landed under the stem of the parent |
| `./le spec review check` | `./le commit create` runs it on the closing commit |
| Rounds | 3, the last one clean |
| Reviewer lenses used | Run 1: in its report, which the main session holds. Run 2: the open findings, the spec against the code, the logs behind the evidence, the closure gates. Run 3: what changed since Run 2, in code, tests and pages, and the closure record |

### Run 1

An independent reviewer, 2026-12-30: 0 BLOCKER, 3 ISSUE, 5 NOTE, none in the behavior. The
main session passed the findings below to the closing agent, which did not see the report. Four
of the five notes were passed on.

| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| c2-1 | ISSUE | Published texts still say that the marker waits for no report | The seven files that `### Documentation Updates` names | open: another agent corrects it, Run 2 confirms |
| c2-2 | ISSUE | Two comments on a failed replay are stale | `internal/component/bgp/reactor/reactor_api_relay.go`, `internal/component/bgp/plugins/adj_rib_in/rib_commands.go` | open: the same |
| c2-3 | ISSUE | No news fragment | `website/changes/fragments/` | open: the same |
| c2-4 | NOTE | A metric poll that waits for the write lock past its deadline ends the plugin | `pkg/plugin/rpc/conn.go` `writeFrame` | not corrected, in `## Known Limitations` |
| c2-5 | NOTE | AC-1 (c) rests on two halves | `### Acceptance Criteria` of the audit | fixed: the two relay tests |
| c2-6 | NOTE | "answers each one too late" in AC-18 (b) is confirmed by reading only | the same | fixed: `TestRemoteMetricLateEngineEndsTheFeed` |
| c2-7 | NOTE | The marker can pass a first route that is parked for the decision on an import policy | `## Known Limitations` | recorded there |

### Run 2

The second closing agent, 2026-12-31. It wrote none of the code. It read the marker, the hold, the
fence timer, the handover of live changes, the report of `bgp-rib` and the metric feed in full, and
not the rest of the 254 files of bd2ee6c66c, which Run 1 covered. 0 BLOCKER, 2 ISSUE, both in pages.

| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| c2-1 | ISSUE | As in Run 1 | The seven files | resolved: each one read or searched again, and none denies the wait for the fence owners |
| c2-2 | ISSUE | As in Run 1 | The two comments | resolved in 74d081b883: both now say what a failed replay does |
| c2-3 | ISSUE | As in Run 1 | `website/changes/fragments/bgp-graceful-restart-rfc-defects-2-restart-marker.md` | resolved in a608e6ceb3 |
| c2-8 | ISSUE | The decision rows that the spec promises were never written | `docs/architecture/behavior/peer-lifecycle.md` | corrected, confirmed by a fresh reader on 2026-12-31 |
| c2-9 | ISSUE | The long text of `show bgp update-delay` lacked the new reason and `max-delay-default` | `docs/guide/command-catalogue.md` | corrected from `ze-peer-cmd.yang` by hand, confirmed by a fresh reader on 2026-12-31 |
| c2-10 | NOTE | Comments of three test fixtures still say that the marker waits for no process, or for no plugin output. `bgpBestRouteRefreshInitial` also accepts the marker before a selected route. The two `end-of-rib-follows-table` tests refuse that order | `internal/test/fixture/`: `bgp_best_route_refresh.go`, `bgp_best_route_retained_validation.go` (`bgpRetainedEOR`), `register_initial_sync_marker_beside_process_route.go` | open, reported to the main session |

### Run 3

The third closing agent, 2026-12-31. It wrote none of the code and none of the pages. It read what
816a3c21ba and 3378358b2b changed on the path of the marker: the peer-up of a held session, the
hold, the release of the deferral, the worker of `bgp-rib` up to its report, and the new functional
tests. It also read the uncommitted corrections of the pages and of the repair texts of the `rib`
commands. It ran no test. 0 BLOCKER, 0 ISSUE, 1 NOTE.

| # | Severity | Finding | Location | Status |
|---|----------|---------|----------|--------|
| c2-4 | NOTE | As in Run 1 | `requestNotSent`, `internal/component/bgp/plugins/rib/rib_remote.go` | resolved in faa213a353: such a poll ends the plugin after 60 seconds, not at once |
| c2-8 | ISSUE | As in Run 2 | `docs/architecture/behavior/peer-lifecycle.md` | resolved in 01ca4cd49f |
| c2-9 | ISSUE | As in Run 2 | `docs/guide/command-catalogue.md` | resolved in 01ca4cd49f |
| c2-10 | NOTE | As in Run 2 | The three fixtures | resolved in 3378358b2b: `bgpBestRouteRefreshInitial` refuses the marker before the selected route, and the comments name the fence owners |
| c2-11 | NOTE | The news fragment said that no comparison page is concerned, although 207ce9fc83 corrected one for this work | `website/changes/fragments/bgp-graceful-restart-rfc-defects-2-restart-marker.md` | corrected: `compare` names `website/compare/bgp.md` |

### Findings fixed
| # | Severity | Finding | Location | Fixed by |
|---|----------|---------|----------|----------|
| c2-1 | ISSUE | Published texts denied the wait | The seven files | 74d081b883, a608e6ceb3 |
| c2-2 | ISSUE | Two stale comments | `reactor_api_relay.go`, `rib_commands.go` | 74d081b883 |
| c2-3 | ISSUE | No news fragment | `website/changes/fragments/` | a608e6ceb3 |
| c2-8 | ISSUE | No decision row in `peer-lifecycle.md` | `docs/architecture/behavior/peer-lifecycle.md` | 01ca4cd49f |
| c2-9 | ISSUE | The text of `show bgp update-delay` lacked the new reason | `docs/guide/command-catalogue.md` | 01ca4cd49f |

## Pre-Commit Verification

### Files Exist (ls)
| File | Exists | Evidence |
|------|--------|----------|
| `test/plugin/end-of-rib-follows-table.ci`, `test/plugin/end-of-rib-follows-table-forked.ci` | Yes | `ls`: 1.5K and 1.2K |
| `test/plugin/gr-restart-defers-by-default.ci`, `test/plugin/gr-restart-defers-by-default-forked.ci` | Yes | `ls`: 1.9K and 1.7K |
| `test/plugin/bgp-rs-rpki-withdraw-relay.ci`, `test/plugin/bgp-rr-rpki-withdraw-relay.ci` | Yes | `ls`: 5.1K and 5.0K |
| `test/plugin/end-of-rib-follows-table-rs.ci`, `test/plugin/end-of-rib-follows-table-rr.ci` | Yes | `ls`: 1.9K each |
| `test/plugin/end-of-rib-session-ends-first.ci`, `test/plugin/end-of-rib-imported-table.ci` | Yes | `ls`: 1.7K and 3.1K |
| `test/interop/scenarios/bgp-gr-restart-marker-order-frr/`, `test/interop/scenarios/bgp-gr-restart-marker-order-bird/` | Yes | `ls -d`; both are in the `Interop` row of `features/bgp-protocol.md` |
| `standards/rfc/discrimination/rfc4724/RFC4724-4-1.json`, `RFC4724-4.1-7.json`, `RFC4724-4.2-9.json` | Yes | Each holds a record of `TestMarkerFollowsReplayReport`, on the route `mutant`. `./le rfc check` at the closure, on Linux (lane 106): no line for rfc4724. Its two findings, on rfc8907 and rfc9568, are of other work |

### AC Verified (grep/test)
A search of the test files found each function that the audit names, and the closing agent read
its claim there. The results are the ones of `## Goal Validation`.

| AC ID | Claim | Fresh Evidence |
|-------|-------|----------------|
| AC-1 | The marker follows the table | Both `.ci` files read; `rfc4724_marker_first_routes_test.go`; for (c) `end-of-rib-follows-table-rs.ci` and its scene `eorTableRelayConfig` read |
| AC-2 | A process that creates routes is not awaited | `TestInitialSyncMarkerWaitsForNoProcess` read; `rib_selected_first_test.go` |
| AC-3 | Changing routes and a slow neighbor do not cut or delay the report | `replay_budget_test.go` of `rs` and `rr`; `replay_progress_test.go` |
| AC-4 | The limits of the fence | `replay_progress_test.go`; `rfc4724_marker_first_routes_test.go`; `rib_replay_unanswered_test.go` |
| AC-5 | The selection comes before the marker | Both `.ci` files read; `rfc4724_selection_hold_test.go`; `selection_completion_test.go`; for (c) and (d) `end-of-rib-imported-table.ci` and `end-of-rib-session-ends-first.ci` read |
| AC-6 | The second fact and its limit | `rfc4724_selection_hold_test.go` |
| AC-7 | Aggregates before the report | `rib_peer_up_aggregates_test.go` |
| AC-8 | A refused BoRR holds nothing back | `rib_selected_first_test.go`; `rib_postponed_refresh_settlement_test.go` |
| AC-9 | A queued teardown with routes owed sends no marker | `rfc4724_marker_first_routes_test.go` |
| AC-10 | An instance that comes back is announced | `selection_reload_test.go`; `rfc4724_selection_hold_test.go` |
| AC-11 | What the operator sees during the wait | `replay_progress_test.go`; `reactor_api_forward_test.go` |
| AC-12 | One budget for the wait and each page | `replay_budget_test.go` of `rs` and `rr`; `rfc4724_slow_owner_marker_test.go` |
| AC-13 | A failed read is not reported, an absent store is | `replay_budget_test.go` of `rs` and `rr`; `replay_timeout_test.go` |
| AC-14 | A replay holds back no purge and no relay | `replay_purge_test.go`; `replay_owed_test.go`; `owed_removals_test.go`; `forgotten_session_test.go` |
| AC-15 | A live change of a held client is queued | `relay_bound_handover_test.go`; `export_policy_fence_test.go` |
| AC-16 | An import change passes the fence | `source_policy_window_test.go`; `replay_quiet_test.go` |
| AC-17 | An export change passes the fence | `export_policy_fence_test.go` |
| AC-18 | A late engine | `rib_remote_issue_test.go`, `TestRemoteMetricLateEngineEndsTheFeed` read; `runRemoteMetrics` and `routeClient` read |

### Wiring Verified (end-to-end)
| Entry Point | .ci File | Verified |
|-------------|----------|----------|
| A neighbor opens a session to a Ze that holds 2,000 routes | `test/plugin/end-of-rib-follows-table.ci` and its forked twin | Read, with the errors of the fixture `plugin_fixture_end_of_rib_table.go`: two sessions, and a failure for a marker before the last prefix or a second marker |
| `request restart`, then the last End-of-RIB | `test/plugin/gr-restart-defers-by-default.ci` and its forked twin | Read: `endOfRIBAfterRestart` sends both markers, judges the order of the table and requires the reason `converged` |

### Assumptions Resolved
| ID | Final Status | Evidence |
|----|--------------|----------|
| A-1 | confirmed | `TestSelectionCompleteFollowsEveryKeyToTheWorkers`, red with each of two breaks |
| A-2 | confirmed | Both interop scenarios read R and F in Ze's OPEN and the kernel routes while Ze is down |
| A-3 | confirmed | `TestEveryUpdateReachesTheClientOnOneSideOfTheCut`, red with each of three breaks |
| A-4 | broken | One test, `rib-pipe-received-count-accounted`, corrected in 3e62af177f. See `## Mistake Log` |

### Documentation Verified
| Documentation claim or category | Source evidence | Verified |
|---------------------------------|-----------------|----------|
| The marker waits for the fence owners (`peer-lifecycle.md`, `process-protocol.md`) | `awaitFirstRoutes` | Yes |
| The same in `api/commands.md`, "Session Commands" | `awaitFirstRoutes` | Corrected at closure |
| The same in the texts of c2-1 | `awaitFirstRoutes` | Yes, in Run 2 |
| The new reason `selection-not-reported` (`peer-lifecycle.md`, `configuration.md`, `graceful-restart.md`, `command-reference.md`, `doctor-and-health-checks.md`) | `updateDelayReleaseReason` | Yes |
| The same in `command-catalogue.md` | `ze-peer-cmd.yang`; the columns in `internal/component/bgp/plugins/cmd/peer/peer.go` | Corrected at the second closure (c2-9) |
| `website/compare/bgp.md` no longer says that Ze loses routes without `update-delay` | A search for `update-delay` finds nothing on the page | Yes |
| No page says that the marker waits for no report | A search of `docs/`, `features/` and `website/compare/` for eleven wordings of the claim. No line that it found denies the wait for the fence owners | Yes |
| The departed pages state the new design | 33 of the 35 quotes of the `departs` rows stand on their pages word for word. Later work reworded the other two (`rib-storage-design.md`, "Bounded selected output"; `forked-route-install.md`, "Scope"), and both still state the design | Yes |
