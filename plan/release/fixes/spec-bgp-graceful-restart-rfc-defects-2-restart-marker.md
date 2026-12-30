# Spec: bgp-graceful-restart-rfc-defects-2-restart-marker

| Field | Value |
|-------|-------|
| Status | ready |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Ze's own End-of-RIB can leave before the routes it announces as complete. After a restart, a neighbor that kept Ze's old routes then drops them, and traffic is lost until the new ones arrive (RFC 4724 Sections 4, 4.1 and 4.2). |
| RFC gaps | - |
| Depends | `plan/release/fixes/spec-bgp-graceful-restart-rfc-defects-1-deferral-forwarding.md`: this spec changes the hold, the deferral-bound event and the reload rules that it writes. Its code is in the working tree since 2026-12-29 |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-29 |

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
one exception is FRR in restart mode started without `-K`
(`docs/architecture/testing/interop.md`, Facts, 2026-12-29).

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

### Words

- *Fence owner* of a session: a process that declares `FencesLiveForwards`, may send
  routes to the neighbor and receives its state. These are `bgp-rib`, `bgp-rs`, `bgp-rr`,
  and an external plugin that declares it.
- *First routes* of an owner: what it had to send to the neighbor when the session came
  up. The owner says that it is done with the session-ready report that exists today.
- *Release*: the end of a startup hold. For a session that no hold kept, it is the moment
  the session is Established.

### Who decided what

| Decision | By | Basis |
|----------|----|-------|
| Ze waits for no neighbor's marker, and for no process that creates routes. The marker has no bearing on what Ze forwards | Thomas, 2026-09-18, 2026-09-19 and 2026-11-14 | Commit 9c93f82bb4; `docs/architecture/behavior/peer-lifecycle.md`, "What the End-of-RIB marker orders, and what it does not" |
| The marker follows the first routes of the fence owners, in every session | The main session, 2026-12-29. It is presented to Thomas and is not his ruling | RFC 4724 Sections 4, 4.1 and 4.2; RFC 4271 Section 3 |
| An owner reports after what was owed when the session came up, and the only limit is 150 seconds without progress | The main session, 2026-12-29 | `RFC4724-4.1-7`: the marker follows the complete update |

### Design: what is always true

| # | Invariant |
|---|-----------|
| 1 | In every session, the automatic marker of each family leaves after Ze's own table and after every fence owner reported. A session with no owner waits for nothing more than today |
| 2 | After such a wait, the marker goes to the end of the neighbor's forward queue, so it also follows what an owner queued there before its report |
| 3 | Only the marker waits. No route waits for a marker. A forwarded change waits behind the replay fence, as today |
| 4 | An owner reports after the routes that were owed when the session came up. A route that changes or is created later never delays the report |
| 5 | The fence falls after 150 seconds in which no first route of the session was written or decided against. A failed attempt is no progress. There is no other limit. An owner that exits, or that a reload detaches, is dropped at once. The 150 seconds are the replay budget of `bgp-rs` and `bgp-rr` plus 30 seconds. That budget is ONE span of two minutes. It runs from the peer-up to the first written page, the wait for the sources included, then from each written page to the next, and from the last page to the report. A page of which the owner hands no route to the engine starts neither the budget nor the 150 seconds again: the engine hears nothing of it, so the two would drift apart. So each of the two has written, reported or given up 30 seconds before the fence can fall |
| 6 | The timer of the fence does not run while a hold keeps the session. It starts afresh at the release, and again when the peer-up notification has returned, because the owners start their replay there |
| 7 | `bgp-rib` reports a session after it offered that session its aggregates and got an answer for each, for both kinds of neighbor: the ones with a selected-output worker, and the ones whose Adj-RIB-Out it replays |
| 8 | A refresh that Ze may not start before the marker (`RFC7313-4-6`: its BoRR is refused with `ErrEndOfRIBNotSent`) never keeps back the report that the marker waits for. The report still includes the final End of every other refresh |
| 9 | A queued teardown sends the markers before its NOTIFICATION only when no owner still owes first routes. Otherwise the marker would say that the update is complete, and it is not |
| 10 | A startup hold that ends by its rule (every awaited End-of-RIB, nobody left to wait for, or `max-delay`) also needs `selection-complete` of that instance. The rule that was met first is the reason that Ze reports. `establish-wait`, which only a cold start has, ends the hold alone, as the operator asked |
| 11 | The hold waits for `selection-complete` for the longest bound of all instances plus 30 seconds (`SelectionReleaseMargin`) at most, counted from its start. It does not wait when no plugin process received the deferral-bound event, or when the instance is not configured at the moment its bound passes |
| 12 | `bgp-rib` announces `selection-complete` for each instance with a bound above zero in which it defers nothing, also when no other instance defers. Today it is silent there |
| 13 | A replay that failed is never reported, and its owner asks for no End-of-RIB. A replay of `bgp-rs` or `bgp-rr` fails when it needs an answer and does not get a usable one: to the question about the sources, for a page, for the eligibility of a route in a page, or for a write, that of a FlowSpec rule included. It makes no difference whether the answer was a refusal, could not be read, or did not come in time. One case is no failure: a receive store that is absent at the first call of the replay (point 7 below). A replay of the Adj-RIB-Out by `bgp-rib` fails when the engine did not answer one of its requests in time |

The event and the report exist on both transports, so an internal and a forked owner
behave alike. No event, field, command or configuration is new. Two commands between
plugins declare a longer timeout, in a field that exists (point 5). `show bgp update-delay`
gets one new `reason`, `selection-not-reported`, for a hold that ended at the limit of
invariant 11.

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
   End-of-RIB and does not report. What still goes out:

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

   A repair stays as today. `bgp-rs` runs a failed replay again when it settles its events
   (`retryCurrentReplays`). `bgp-rr` does so after a failed question, eligibility read or
   write (`retryPeerReplays`), and not after a page that it could not read, or an eligibility
   command that it was not told of. While `bgp-rr` owes such a
   repeat, it relays no validation change to any neighbor (`runValidation`), and one broken
   store would keep withdrawn FlowSpec rules at all of them. A repeat has a budget of its
   own. When it succeeds before the fence falls, its report lowers the fence. Later, its
   routes are ordinary updates.

   A failed replay must not make `bgp-rr` refuse later work. When a held route is renewed
   (`handleReplayRenew`), the engine asks the owner for its current route. `bgp-rr` answers
   "unresolved" from the peer-up until its report (`awaitingSessionReady`), so without a
   report it would refuse this for the rest of the session. It answers as `bgp-rs` does
   (`rsOfferDestLocked`): "unresolved" only while a replay runs. The flag itself stays,
   because it also keeps forwards that wait behind the fence off the worker of their source.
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
   session, or decided not to send one. It does not run during a hold. An owner starts its
   budget when it gets the peer-up, and the timer starts again after that (invariant 6).
10. **A refused BoRR.** When the engine refuses the BoRR because no End-of-RIB left yet
   (`rpc.ErrEndOfRIBNotSent`), the worker reports, if its first keys are answered, and then
   tries the refresh again.
11. **The end of the hold.** The hold remembers that its rule was met and why, and it
    remembers `selection-complete`. It ends when both are there. The reactor subscribes to
    the event beside its other bus subscriptions, and the subscriber takes the lock of the
    hold and no other one. Sending the deferral-bound event answers how many processes got
    it, so a hold with no receiver is known before the first peer starts.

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
| The limit of invariant 11 | `bgp-rib` did not say in time that it selected its routes, so Ze advertises without knowing, and a neighbor can drop routes of Ze that it kept. With the network instance, the time waited, and the fix `show bgp update-delay` |
| The limit of invariant 5 | Today's replay-fence warning, which also says that the End-of-RIB leaves. With the owners that did not report, and the time without progress |
| A replay of `bgp-rs` or `bgp-rr` that failed | Today's error of the owner, with its code and fix. The one for sources that never caught up says today that the neighbor gets no End-of-RIB and "receives nothing until its session restarts". It says instead that the neighbor was sent no stored route, and that the End-of-RIB and later changes leave when the replay fence falls. The one for a failed read calls the read "optional" today. It says instead that the neighbor misses stored routes, with the same sentence on the fence |
| A replay of the Adj-RIB-Out by `bgp-rib` that failed | The same, with the number of routes that got no answer. Its code is the one of the request that failed today |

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
- [ ] `docs/architecture/plugin/plugin-system.md` - "Session-ready reports"
  → Constraint: the declaration is voluntary, and only an owner that declares `FencesLiveForwards` holds the fence
- [ ] `docs/architecture/testing/interop.md` - Facts of 2026-12-29 about FRR and BIRD
  → Constraint: a helper acts on the marker whether or not a route came before it

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc4724.md` - Sections 4, 4.1 and 4.2, read in the full text
  → Constraint: the initial update, then the marker, in every session (`RFC4724-4-1`, `RFC4724-4.2-9`); after a restart the selection comes first (`RFC4724-4.1-7`)
  → Constraint: a timer bounds the deferral (`RFC4724-4.1-8`)
- [ ] `standards/rfc/short/rfc4271.md` - Section 3, read in the full text
  → Constraint: the initial data flow is the Adj-Ribs-Out, so the routes of `bgp-rib`, `bgp-rs` and `bgp-rr` are part of it
- [ ] `standards/rfc/short/rfc7313.md` - Section 4
  → Constraint: no BoRR before the End-of-RIB of the family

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
| Repeat of a failed replay | `internal/component/bgp/plugins/rs/source_lifetime.go` `retryCurrentReplays`; `internal/component/bgp/plugins/rr/replay_retry.go` `retryPeerReplays` | Runs a failed replay of a live session again when the plugin settles its events | Uses it unchanged, as the repair after a failed read |
| Startup convergence hold | `internal/component/bgp/reactor/update_delay.go` `updateDelayHold`; `docs/architecture/behavior/peer-lifecycle.md`, "The startup convergence hold" | Keeps the first routing update of an instance back until its neighbors are done or a bound passes | Extends: it needs a second fact, for a limited time |
| `selection-complete` | `internal/core/bgp/ribevents/ribevents.go` `SelectionComplete`; `internal/component/bgp/plugins/rib/selection_completion.go` | Says that an instance and its feeders selected. Read by `fib-kernel` and by the start hook of BGP | Extends: the reactor is a third reader |
| Margin after the bound | `internal/core/bgp/ribevents/ribevents.go` `SelectionReleaseMargin` | 30 seconds that `fib-kernel` and the start hook add to the longest bound | Uses it as the limit of the hold |
| Claim of a family's marker | `internal/component/bgp/reactor/peer.go` `claimInitialSyncEOR` | One automatic marker for each family and session | Uses it unchanged |
| Wait for the peer-up notification | `internal/component/bgp/reactor/peer_up_delivery.go` `awaitInitialSyncStart`, `awaitPeerUpDeliveryForMarker` | The marker waits until every plugin handled the peer-up, so it follows what a handler sent and saw written | Uses it unchanged. It orders the marker after the routes that `bgp-adj-rib-in` sends itself. The three fence owners send outside their handler, so it does not cover them |
| Peer-up barrier | `internal/component/bgp/reactor/peer.go` `waitPeerUpBarrier` | Orders the marker after a plugin registered the peer | Does not apply: it says that a plugin knows the peer, not that its routes left. It stays |
| Postponed refresh | `docs/architecture/plugin/rib-storage-design.md`, "Original source catch-up before cold membership"; `runAggregateRetries` | Answers a refresh that came before the marker, for the neighbors with no selected-output worker | Does not apply to the marker: no report waits for it. It stays |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `docs/architecture/behavior/peer-lifecycle.md` | What the End-of-RIB marker orders, and what it does not | page this spec changes; owner ruling of 2026-09-18 | "The marker waits for nobody else." | departs | It waits for the fence owners. The ruling's own words stay true. See `### Documents departed from` |
| `docs/architecture/behavior/peer-lifecycle.md` | The startup convergence hold | page this spec changes | "The hold releases on the first of three conditions" | departs | Two of the three also need `selection-complete`. See `### Documents departed from` |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | page this spec changes | "The engine does NOT hold the peer's End-of-RIB for that report" | departs | It does for a fence owner. See `### Documents departed from` |
| `docs/architecture/plugin/plugin-system.md` | Registration fields | page this spec changes; the row `SignalsSessionReady` | "the End-of-RIB waits for no report" | departs | It waits for the report of a fence owner. See `### Documents departed from` |
| `docs/architecture/plugin/plugin-system.md` | Session-ready reports | page this spec changes | "No timer lowers it." | departs | Wrong today: a 60-second timer does. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | page this spec changes; the session-ready declaration stands under this heading | "The End-of-RIB waits for no report" | departs | It waits for the report of a fence owner. See `### Documents departed from` |
| `docs/architecture/api/process-protocol.md` | Filter Insertion | page this spec changes; "Command Timeout Declaration" stands under this heading | "command's own bound, in whole seconds" | agrees | The two commands with which the owners read the store declare the replay budget, so the engine ends no read before the budget does |
| `docs/architecture/api/architecture.md` | API Sync Protocol | page this spec changes | "The peer does NOT wait for the" | departs | The same. See `### Documents departed from` |
| `docs/architecture/api/architecture.md` | API Sync Protocol | page this spec changes | "End-of-RIB, then the NOTIFICATION, then the gate opens" | departs | No End-of-RIB while an owner still owes first routes (invariant 9). See `### Documents departed from` |
| `docs/architecture/api/commands.md` | Quiesce Barrier (test synchronization) | page this spec changes | "The End-of-RIB waits for no route process" | departs | It waits for the fence owners. The section's "No timer lowers the fence." is wrong too. See `### Documents departed from` |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes | "The wait for the sources lasts as long as the replay may, two minutes." | departs | The wait and the first page share one budget of two minutes. The replay after it has no fixed length. See `### Documents departed from` |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes | "neither stored routes nor End-of-RIB, and its live forwards stay behind the" | departs | Wrong today, and with this design both leave when the fence falls. See `### Documents departed from` |
| `docs/architecture/bgp/structural-forwarding.md` | Receive validation and cache changes | page this spec changes | "because no running plugin serves it" | agrees | An absent store is seen the same way, and a configured one that is stopped counts as absent (point 7 of the design) |
| `docs/architecture/plugin/rib-storage-design.md` | When a family and an instance are complete | page this spec changes | "When no instance defers," | departs | An instance that comes back during its hold is announced also then (invariant 12). See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | page this spec changes | "Initial readiness and event/source settlement include" | departs | Not for a refresh whose BoRR is refused with `ErrEndOfRIBNotSent` (invariant 8). See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Route-server optional replay read failure | page this spec changes | "mandatory FlowSpec phase or the original destination's End-of-RIB/readiness" | departs | A failed read still lets the FlowSpec rules out, but the replay is not reported as ready (invariant 13). Only an absent store is. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | page this spec changes | "mandatory selecting-RIB FlowSpec replay, End-of-RIB and readiness continue." | departs | The same for the reflector. See `### Documents departed from` |
| `docs/architecture/plugin/rib-storage-design.md` | Original source catch-up before cold membership | page this spec changes | "whole replay ends it with no page, no End-of-RIB and a lifecycle error" | departs | The owner still asks for no End-of-RIB, but the FlowSpec rules go out, and Ze's own marker leaves when the fence falls. A refused question ends the same way. The reflector also waits for the store's position. See `### Documents departed from` |
| `standards/rfc/full/rfc4271.txt` | 3. Summary of Operation | definition the design rests on; the summary has it in "Initial data flow (§3)", with no requirement id because it has no level | "The initial data flow is the portion of the BGP routing table that is allowed by the export policy, called the Adj-Ribs-Out (see 3.2)." | agrees | So the routes of the fence owners are part of the initial update (invariant 1) |
| `standards/rfc/short/rfc7313.md` | Compliance Checklist | contract requirement | "[RFC7313-4-6] [MUST NOT] For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor. (§4)" | agrees | Invariant 8: the refresh waits for the marker, and the marker does not wait for the refresh |
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | page this spec changes | "Initial readiness follows final writer receipts" | agrees | The first keys and the aggregates are what the report covers |
| `docs/architecture/plugin/rib-storage-design.md` | When a family and an instance are complete | page this spec changes | "Neither the instance nor one that feeds it defers any family" | agrees | The reactor reads this event, and an instance that defers nothing meets the condition |
| `docs/architecture/testing/interop.md` | Facts | fact the design rests on | "As a helper, FRR 10.7.1 waits for the neighbor for the announced Restart Time. When the session is back in time, it keeps the stale routes until End-of-RIB or until 360 seconds after the loss of the session (`stalepath-time`). BIRD 3.4.1 also waits for the announced Restart Time, and no timer was found that ends the stale routes once the session is back." | agrees | It shows what a late marker still changes at a helper |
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
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "Preserve LLGR_STALE on every further advertisement of a route" | agrees | Changes no attribute |
| `docs/guide/graceful-restart.md` | Design decisions | decision of 2026-10-14 | "the Section 4.6 NO_EXPORT the GR egress filter adds is not dropped" | agrees | Changes no attribute |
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
`cmd.Timeout`): `bgp-adj-rib-in` fills that field for two commands.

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
| A-1 | `selection-complete` of an instance comes after everything that the instance selected was given to the workers of its neighbors | `settle` reports a family after its reselection returned, and `takeCompletion` waits for every running one. A worker takes the current selection when its peer comes up | The marker leaves before some selected routes | `TestRestartHoldEndsAfterSelectionComplete`, and `gr-restart-defers-by-default.ci` with 2,000 prefixes | unvalidated |
| A-2 | The Docker lab can restart Ze so that its OPEN has the Forwarding State bit set | Read: no scenario proves it today. The bit needs a written `fib { kernel { } }` block, which `ni-bgp-frr` lacks. Once AC-11 of the parent lands it also needs the recorded routes in the kernel, and `request restart` ends the Ze container, whose network namespace goes with it | The helper keeps nothing, and the scenario proves nothing | The scenario keeps the namespace alive across the restart, and reads R and F in Ze's OPEN before any other assertion | unvalidated |
| A-3 | The higher of the store's position at the first page and the last UPDATE that `bgp-rr` had processed at the peer-up is a safe cut for `bgp-rr`. An UPDATE above it was processed by `bgp-rr` after the peer-up, so it goes to the new session on the live path. One at or below it is in the store once the store's position reached the cut, but for the late UPDATE of an ended source that `## Known Limitations` names | The cut is never below what `bgp-rr` had processed, whatever the store lacks. The store's position alone is not safe: `captureReplaySources` and `liveReplaySources` leave out a source that ended, and the engine tells `bgp-rr` of that end before the store (`sortByReverseDependencyTier`). `coversCut` closes the same gap in `bgp-rs` | A route is on neither path, and the neighbor misses it | `TestReflectorReplayEndsAtItsCut`, with an UPDATE on each side of the cut, one that arrives late with a lower number, routes from before `bgp-rr` ran, and a source that ended with its route retained while the store is behind | unvalidated |
| A-4 | No functional test needs the marker before a route or before a time | Read: the five tests that commit 9c93f82bb4 loosened accept either order. The checker of `ze-peer` accepts a marker that comes early (`noteMisordered`). The other suites were not read | A test that has nothing to do with this work goes red | One run of the plugin and encode suites after phase 3 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | `bgp-rib` received the bound and never says that it selected. Every neighbor waits 30 seconds more than the longest bound | The new warning, and `reason` `selection-not-reported` | The limit of invariant 11 |
| R-2 | A plugin other than `bgp-rib` received the bound event, and no `bgp-rib` runs. The hold then waits for an event nobody sends | The same | The same limit |
| R-3 | An owner that never reports now delays the marker of every session by 150 seconds, and the live changes by 150 instead of 60. An external plugin with a wrong declaration does this | The replay-fence warning names the owner | The limit of invariant 5. The plugin guide says what the declaration costs |
| R-4 | One route that the engine refuses again and again keeps the report back, and then the marker is 150 seconds late | The same warning, and the report of the failed key that exists today | Today the same route keeps the live changes back for 60 seconds. The other routes do not wait |
| R-5 | The receive store does not catch up with a source within two minutes, or so late that the first page is not written by then. `bgp-rs` or `bgp-rr` gives up, and the neighbor gets no stored route of it. The marker leaves 30 seconds later, or 150 seconds after the last FlowSpec rule | The error that the owner reports, and then the replay-fence warning | No owner still works on stored routes behind the marker, because the wait and the first page share one budget (AC-12). The two minutes are the ones that the whole replay has today, so no neighbor gets fewer routes than today. The error names the repair, as today |
| R-6 | An ordinary replay to a slow neighbor takes long, so its live changes wait longer than the 60 seconds of today | The forward overflow of that neighbor grows | It is the order that the fence promises: today a live withdrawal overtakes the replayed announcement after 60 seconds. The forward pool keeps its own bounds |
| R-7 | A peer-up handler of an internal plugin never returns. No deadline ends that wait, today or after this change, so that neighbor gets no route and no marker | No line after "session established" for that neighbor | A forked plugin has 5 seconds (`ze.plugin.delivery.timeout`) and is then stopped. Unchanged here |
| R-8 | An aggregate that is slow keeps back the report of its session: each command may take 10 seconds | The replay-fence warning names `bgp-rib` | The limit of invariant 5. The commands end with the session |
| R-9 | A written `max-delay` of a fed instance no longer bounds its first advertisement | `show bgp update-delay` of the instance shows `holding` with every peer converged | The guide says it. The longest bound plus 30 seconds is the limit |
| R-10 | The marker is later than a limit the helper has. RFC 8538 Section 4.1 makes that timer mandatory for a helper that implements it, and suggests 180 seconds. FRR 10.7.1 has 360 seconds from the loss of the session. Ze as a helper has 360 by default, from the return of the session. With 180 seconds, the default bound of 120 leaves 60 for the restart and the table, and the 150 seconds of invariant 11 leave 30 | The helper logs that it removed stale routes | The routes of Ze that already arrived are not stale any more. One that has not arrived is lost until it does. The guide already says to keep `max-delay` below such a limit, and phase 4 adds the 180 seconds and the 30 that a hold can last longer |
| R-11 | One failed read now costs the client 150 seconds without the marker and without live changes, where today both leave at once. A store that refuses every read does this to every client that comes up. So does a `send` filter in the `bus` configuration that keeps the owner from learning the eligibility command, when the store holds routes from before the owner ran | The owner's error, and then the replay-fence warning | The limit of invariant 5. Today the marker tells such a client that it has the whole table, and it drops routes that Ze still has. Both messages name the fix |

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
| AC-11 | What an operator and a process see during the wait. (a) `request quiesce` runs out of time. (b) A neighbor with `manual-eor`. (c) A process asks for a marker of the family | (a) The answer says that a replay has not reported done and names the owner, as today. (b) No automatic marker, and nothing waits for one. (c) That marker is written when it is written today, and Ze adds no second one | In (c) the marker can come before the first routes: the process said so |
| AC-12 | A client of `bgp-rs`, then of `bgp-rr`. The receive store is behind one source when the client comes up. (a) It catches up after 110 seconds, and the first page is written before second 120. (b) It never catches up. (c) It catches up after 110 seconds, and the first page is slow: it is not read by second 120. (d) A later page is not read within two minutes of the page before it. (e) The source ended just before, graceful restart retains its route, and the store takes its last UPDATE one second after the first page | (a) The client reads the stored routes, then the marker, with no fence warning. (b) The owner raises its error at second 120, sends the FlowSpec rules, and does not report the replay as done. The marker leaves at second 150, or 150 seconds after the last rule, with the fence warning. (c) The owner gives up at second 120, sends the FlowSpec rules, and does not report the replay as done. The marker leaves at second 150, or 150 seconds after the last rule, with the fence warning. (d) As (c), with the times counted from the page before. (e) The client reads the retained route, then the marker | In (b) to (d) the client misses stored routes until a repair. The replay is over when the marker leaves, unless a repair has started one of its own. The client keeps the FlowSpec rules and the pages that it got |
| AC-13 | A client of `bgp-rs`, then of `bgp-rr`. The receive store runs and holds two pages for it, and there are FlowSpec rules. (a) The store refuses the question about the sources. (b) It refuses the second page. (c) It needs 40 seconds for the second page. (d) It refuses the eligibility read of a route, or the owner was never told of that command. (e) No store is configured, or the configured one was stopped before the client came up. (f) The store stops after it answered the first page. (g) The owner itself rejects every route of the second page, and the store does not answer the third | (a), (b), (d) and (f): the client reads the pages written before the failure, then the FlowSpec rules. The owner raises its error, asks for no End-of-RIB and does not report. The marker leaves 150 seconds after the last route or rule, with the fence warning. Once the replay is over, `bgp-rr` answers for its current routes toward this client again, as `bgp-rs` does. (c) The client reads both pages, the rules and then the marker, with no warning. (e) The client reads the rules and then the marker, with no wait. (g) The owner gives up two minutes after the first page was written, not after the second | In (d) `bgp-rr` still sends the routes that it can judge without that command. In (e) Ze holds no stored route. A failed replay is repeated as today |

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
| `TestReplayReadsDeclareTheBudget` (`internal/component/bgp/plugins/adj_rib_in`) | AC-13 (c): the two commands that the owners read with declare the replay budget as their timeout. Red before the fix | new |
| `TestUnansweredReplayGroupDoesNotReport` (`internal/component/bgp/plugins/rib`) | AC-4 (f), (g). Red before the fix | new |
| `TestDepartedOwnerReleasesTheMarker` (`internal/component/bgp/reactor`) | AC-4 (c), (d) | new |
| `TestReplayFenceOutlivesTheHold` (`internal/component/bgp/reactor`) | AC-4 (e). Red before the fix | new |
| `TestRestartHoldEndsAfterSelectionComplete`, `TestSelectionCompleteAloneDoesNotEndTheHold` (`internal/component/bgp/reactor`) | AC-5 (a), (b), AC-6 (c): neither fact alone ends the hold, in either order, and the reason is the rule that was met (tagged `RFC4724-4.1-7`) | new |
| `TestRestartHoldGivesUpOnSelection`, `TestHoldWithoutReceiverEndsAsToday`, `TestEstablishWaitEndsTheHoldAlone` (`internal/component/bgp/reactor`) | AC-6 (b), (a), (d) | new |
| `TestReadyFollowsAggregates` (`internal/component/bgp/plugins/rib`) | AC-7 (a), (b), through the real origin intake, so that a worker which waits for itself fails the test. Red before the fix | new |
| `TestAggregatesEndWithTheirSession` (`internal/component/bgp/plugins/rib`) | AC-7 (c) | new |
| `TestRefreshBeforeMarkerDoesNotHoldReady` (`internal/component/bgp/plugins/rib`) | AC-8 | new |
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

`TestSelectedRefreshQueuedDuringInitialOutputDefersReady` pins "refresh, then ready" for a
BoRR that is accepted, and is not edited.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| Time of the replay fence without progress | 150 seconds | 149: up | N-A | 150: down with the warning |
| Budget of a replay without a written page, the wait for the sources included | 120 seconds | 119: goes on | N-A | 120: failed, no report |
| Limit of the hold after the longest bound | 30 seconds | 149 seconds with a bound of 120: still held | N-A | 150: released with the warning |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `end-of-rib-follows-table` and its forked twin | `test/plugin/end-of-rib-follows-table.ci`, `test/plugin/end-of-rib-follows-table-forked.ci` | AC-1 (a), (b), AC-11 (a). One neighbor announces 2,000 prefixes. A second one connects after that and reads all of them before the one End-of-RIB, in its first session and in the next. An End-of-RIB before the last prefix fails the test | new |
| `gr-restart-defers-by-default` and its forked twin | `test/plugin/gr-restart-defers-by-default.ci`, `test/plugin/gr-restart-defers-by-default-forked.ci` | AC-5 (a). The tests of child 1 get one more check: after the restart, the same order with 2,000 prefixes. With one prefix the code of today can win the race | changed |

Of the five tests that commit 9c93f82bb4 loosened, `initial-sync-barrier-raw`,
`ipv4-announce-withdraw`, `ipv6-announce-withdraw` and `plugin-attributes` have a process
that creates routes, so either order stays correct and they are not edited.
`session-ready-contract` attaches `bgp-rib`, a fence owner. Its assertions stay true, and
its comment that nothing waits for the report is corrected.

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| The marker follows the routes | `bgp-gr-restart-marker-order-frr`, `bgp-gr-restart-marker-order-bird` | FRR 10.7.1; BIRD 3.4.1 | A speaker gives Ze a few thousand routes. First session: the helper holds all of them when Ze's End-of-RIB arrives. Then Ze restarts with `request restart`, and in this order: Ze's OPEN has R set and F set for the family; the helper held the routes as stale; a speaker behind the helper reads no withdrawal of a prefix that the source still announces; it reads the withdrawal of one that the source dropped meanwhile; Ze sent one End-of-RIB for the family, after its last route | new |

## Subsystems changed

- `internal/component/bgp/reactor` - the wait and the place of the marker, the timer of the replay fence, the end of the startup hold
- `internal/component/bgp/plugins/rib` - what the session-ready report covers, a refused BoRR in front of it, and the completion of an instance that defers nothing
- `internal/component/bgp/plugins/rs` - the time budget of the replay, and a failed read that is not reported as done
- `internal/component/bgp/plugins/rr` - the same, and the cut of the replay
- `internal/component/bgp/plugins/adj_rib_in` - the timeout that two of its commands declare
- `internal/core/bgp/ribevents` - the one value of the replay budget, which the reactor, `bgp-rs`, `bgp-rr` and `bgp-adj-rib-in` read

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
| Functional test for new RPC/API | Yes | No new RPC. The behavior is proven by the four tests of `### Functional Tests` |
| Pipe completeness | N-A | No command |
| Env var registration | N-A | No setting |
| Doctor check for runtime dependencies | N-A | No new file, socket, module or binary |
| Doctor code per problem class | Yes | The limit of the hold: `doctor-bgp-plugin-events-undelivered`, the code that the deferral-bound warning beside it has. The limit of the fence: `CodeDoctorBGPReplayFenceReleased`, as today. Both are transient log lines, and the hold is read with `show bgp update-delay` |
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
| 8 | Plugin SDK/protocol changed? | Yes | `docs/architecture/api/process-protocol.md`, the session-ready declaration: what the report also does. The command does not change |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `standards/rfc/short/rfc4724.md`: `RFC4724-4-1`, `RFC4724-4.1-7` and `RFC4724-4.2-9`, with new discrimination records |
| 10 | Test infrastructure changed? | No | The scenarios use the lab that exists. `docs/functional-tests.md` says "in either order, because the marker waits for no process" of a selected route, and is corrected |
| 11 | Adds, completes or removes something a comparison with other router software lists? | Yes | `website/compare/bgp.md`, in `### Public Pages` |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/bgp/structural-forwarding.md`, `docs/architecture/api/architecture.md` |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Derived at implementation with `./le spec citation anchors spec` on this file. The pages known to be wrong are listed below |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/configuration.md`, the startup convergence hold |

What each internal page says after this work:

| Page | Correction |
|------|------------|
| `docs/architecture/behavior/peer-lifecycle.md`, "What the End-of-RIB marker orders, and what it does not" and "The startup convergence hold" | What the initial update is, whom the marker waits for and whom not, the one limit, the second condition of the hold. A new `## Design decisions` section holds the two rows below |
| `docs/architecture/plugin/plugin-system.md`, "Session-ready reports" | What a fence owner's report holds, and the timer that the page denies |
| `docs/architecture/plugin/plugin-system.md`, "Registration fields", row `SignalsSessionReady` | The End-of-RIB waits for the report when the plugin also declares `FencesLiveForwards`. The row says that it waits for none |
| `docs/architecture/api/process-protocol.md`, the session-ready declaration; `docs/architecture/api/architecture.md`, "Data Flow: Config to Delivery" and "API Sync Protocol"; `docs/architecture/api/commands.md`, "Quiesce Barrier (test synchronization)" | The same, each time with a link to `peer-lifecycle.md` |
| `docs/architecture/plugin/rib-storage-design.md`, "Bounded selected output" and "When a family and an instance are complete" | The first keys, the aggregates, the refused BoRR, the third reader, the instance that defers nothing |
| `docs/architecture/plugin/rib-storage-design.md`, "Reflector optional replay reads and current replay obligations" and "Route-server optional replay read failure" | Any failed read of a store that is not absent: the FlowSpec rules go out, with no End-of-RIB request and no report. An absent store, and what counts as one: as today |
| `docs/architecture/plugin/rib-storage-design.md`, "Original source catch-up before cold membership" | One budget for the wait and the first page, the cut of the reflector and its wait for the store's position, and the End-of-RIB that leaves when the fence falls |
| `docs/architecture/bgp/structural-forwarding.md`, the replay of a client in "Receive validation and cache changes" | The one budget of the wait and the first page, and of each page after it. The page also says that a client whose sources never catch up gets no End-of-RIB, and that its live forwards stay parked. That is wrong today: the fence falls after 60 seconds |

The rows for `docs/architecture/behavior/peer-lifecycle.md`:

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| "we should treat process creating routes like peers when looking at the EOR marker. We will not wait for peers to have sent us EOR for sending ours." | Holding Ze's End-of-RIB for a neighbor's, or for a process that only creates routes | Thomas, commit 9c93f82bb4 | 2026-09-18 |
| In every session, the automatic End-of-RIB follows Ze's own table and the first routes of the replay fence's owners, and after a deferred start the route selection too | Sending the marker while an owner still sends what it owed at the session start; an owner that reports a replay in which a read failed; a fence limit that is not longer than the whole time in which an owner has to write its next route or report; a limit on a replay that makes progress; keeping back a route for a marker; waiting for a process that did not declare the fence | RFC 4724 Sections 4, 4.1 and 4.2, RFC 4271 Section 3; decided by the main session, not by Thomas | 2026-12-29 |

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
| `docs/architecture/plugin/rib-storage-design.md` | Bounded selected output | "Initial readiness and event/source settlement include the final End receipt." | The same, but for one case: a refresh whose BoRR is refused with `ErrEndOfRIBNotSent` follows the marker, so readiness does not include it. Settlement still does |
| `docs/architecture/plugin/rib-storage-design.md` | Route-server optional replay read failure | "A failed optional receive-store page read does not suppress the selecting RIB's mandatory FlowSpec phase or the original destination's End-of-RIB/readiness report." So a replay that misses stored routes is reported as done | A store that is absent at the first call: as before. Any other failed read, refused or not answered in time: the FlowSpec rules still go out, but `bgp-rs` asks for no End-of-RIB and does not report. The neighbor's marker leaves when the fence falls, with a warning |
| `docs/architecture/plugin/rib-storage-design.md` | Reflector optional replay reads and current replay obligations | "A page-read refusal is warned about and mandatory selecting-RIB FlowSpec replay, End-of-RIB and readiness continue." Today that holds for a read that ran out of time too | A store that is absent at the first call: as before. Any other failed read, or a store that does not reach the cut in five seconds: the FlowSpec rules still go out, with no End-of-RIB request and no report |
| `docs/architecture/plugin/rib-storage-design.md` | Original source catch-up before cold membership | A projection that stays pending "for the whole replay ends it with no page, no End-of-RIB and a lifecycle error". For the route server, "A refused projection is an optional read failure", which is reported as done. The reflector waits for its live sources only | A projection that stays pending, and one that is refused, end the replay in the same way: the FlowSpec rules, no page, no request for an End-of-RIB, no report and the error. Ze's own End-of-RIB leaves 150 seconds after the session came up, or after the last rule. The reflector also reads on until the store's position reached the last UPDATE that it had processed itself, which covers a source that ended |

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
3. **Phase: the marker** -- the wait, the place in the forward queue, the fence timer that counts from the last progress, the queued teardown, the order of the quiesce reasons, the judged change of `TestInitialSyncMarkerWaitsForNoProcess`
   - Tests: the marker, fence, teardown and quiesce tests of `reactor`; `end-of-rib-follows-table` and its twin turn green; one run of the plugin and encode suites (A-4)
   - Pages: `peer-lifecycle.md` (the marker and the decision rows), `plugin-system.md`, `process-protocol.md`, `api/architecture.md`, `api/commands.md`, `wire/capabilities.md`, `functional-tests.md`, `plugins.md`, `plugin-development/protocol.md`, `quickstart.md`, the YANG description of the declaration
4. **Phase: the hold** -- the second fact, its limit and the new reason; the fence timer stands still during a hold
   - Tests: the hold tests of `reactor`, `TestReplayFenceOutlivesTheHold`; the two `gr-restart-defers-by-default` tests turn green
   - Pages: `peer-lifecycle.md` (the hold), `configuration.md`, `graceful-restart.md`, `docs/features/bgp-protocol.md`, `command-reference.md`, `command-catalogue.md`, the two other YANG descriptions
5. **Phase: interop and records** -- the two scenarios, the records of `RFC4724-4-1`, `RFC4724-4.1-7` and `RFC4724-4.2-9`, `features/bgp-protocol.md`, `website/compare/bgp.md`
   - **Goal gate:** a neighbor reads all 2,000 prefixes before the one End-of-RIB, in an ordinary session and after a restart, with `bgp-rib` internal and forked. The restart test is red when the hold ignores `selection-complete`, and all four are red when the marker ignores the reports

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | AC-1 to AC-13 each proven |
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

## Known Limitations

- Routes that a process creates after the session came up, and the VPN routes of a late resync, can follow the marker. A helper drops its old copy for that moment. The ruling of 2026-09-18 stays for them.
- A marker that a process asks for during the wait takes the place of Ze's own, as today. It can then come before the table (AC-11 (c)).
- An End-of-RIB arrives later than today in a session with a large table, by the time the table takes. A neighbor that waits for it, or that asked for a refresh (RFC 7313 Section 4), waits that much longer. Routes arrive as fast as today.
- With `establish-wait` on a cold start, the routes that are still deferred follow the marker (AC-6 (d)).
- An owner that is stuck, or whose replay failed, gets its neighbor a marker without the rest of the table, 150 seconds after the last progress and with a warning (R-3 to R-5). Its live changes wait as long, where they wait 60 seconds today.
- A forked receive store reports no position, so `bgp-rr` then has no cut. Its replay ends as today, when a page adds nothing or after its ten rounds. A route that graceful restart retains can then be missed when its source ended just before the client came up, as in `bgp-rs` today.
- The store's position is the highest UPDATE it took. When a source ended, an UPDATE of it with a lower number can still be on its way to the store after a higher one of another source arrived. A replay that ends in that moment misses the route, in `bgp-rr` as in `bgp-rs` today.
- The engine gives `bgp-rs` and `bgp-rr` 30 seconds to have one page written, as today. A neighbor that reads one page more slowly than that fails the replay, and gets the marker 150 seconds after the last route.
- When the receive store is stopped as a client comes up, the client gets the marker without the stored routes, because Ze does not hold them then (point 7 of the design). The same happens after a reload attached a store, or after one was restarted: the store counts as level with a source before that source has answered the ROUTE-REFRESH, so a client can read an empty table and the End-of-RIB first, and the routes after it (`rib-storage-design.md`, "Original source catch-up before cold membership"). A plain ROUTE-REFRESH has no end that Ze could wait for (RFC 2918). A helper drops its old copy for that moment.
- A `bgp-rs` or `bgp-rr` in another process than `bgp-rib` takes FlowSpec rules that it could not read, or was never told how to read, for no rules, and reports. No neighbor misses a rule by it: Ze refuses a configuration in which such an owner serves a neighbor with a FlowSpec family (point 6 of the design), so the neighbors of this owner take no rules.
- `bgp-adj-rib-in` sends stored routes itself only to a neighbor that no `bgp-rib`, `bgp-rs` or `bgp-rr` serves. Ze loads `bgp-rib` with every `bgp` block, so an operator meets it only when the `bus` block of that neighbor leaves out `bgp-rib` and keeps the store, for example with `send { to [ /bus/endpoint/bgp-adj-rib-in ]; }`. The marker follows these routes (point 1 of the design). When their sending fails or takes longer than its 30 seconds (five for a store in another process, which is then stopped), the marker leaves without the rest, and the store raises `doctor-bgp-peer-up-replay-incomplete`, as today. This stays, because nobody runs a neighbor this way: it gets one copy of the table, and never a change or a withdrawal after it. The fence declaration would also do harm there. Ze takes a process that declares it for a forwarder, and refuses a change of the import policy when no `bgp-rib` is attached beside it (`requireSentOwner`).
- `bgp-rib` leaves out of the Adj-RIB-Out replay a route whose recorded export input it cannot read, and reports, as today. It can never send that route again, so to wait for it would change nothing. The log names its family and prefix (`stampReplayInput`).
- An aggregate that Ze could not send does not keep back the report (AC-7), so it can follow the marker.
- A replay that reads for two minutes and finds no route that its owner may send has failed, because no page was written. The whole replay has the same two minutes today.
- When `bgp-rib` alone is restarted during the hold, it reports nothing, and the hold ends 30 seconds after the longest bound (AC-6 (b)).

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
- [ ] AC-1..AC-13 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: `./le test unit pkg path` for `internal/component/bgp/reactor/`, `internal/component/bgp/plugins/rib/`, `internal/component/bgp/plugins/rs/`, `internal/component/bgp/plugins/rr/`, `internal/component/bgp/plugins/adj_rib_in/` and `internal/core/bgp/ribevents/`, `./le test functional plugin` and the encode suite once, because every session is reached, `./le test integration` for the two interop scenarios, and what `./le repo changed scope print both` adds. No agent runs any `./le verify` command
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
