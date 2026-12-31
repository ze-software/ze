# BGP Peer Lifecycle (outer loop)

## TL;DR

The FSM runbooks cover what happens *inside* a session. This page covers
what happens *around* it: the outer per-peer run loop that creates
sessions, retries with exponential backoff, resolves inbound connection
races, recovers from panics, and schedules connection retries. A held
DelayOpen connection in Connect, or any Active connection, preserves the
restarted FSM timer's deadline on transport failure; ordinary failures use
peer-level exponential backoff.

If you are trying to answer "why does ze reconnect when a session
drops?", "where does backoff come from?", "where does the FSM state
callback fire?", or "where are inbound connection collisions resolved?",
this is the page.

A Session keeps an immutable `connectionID` from the existing message-ID
issuance at its construction. Its initial replay starts with that value and
can rotate independently on establishment. Events carry `connection-id` from
the exact captured Session through OPEN, UP, UPDATE/EOR and DOWN; a delayed
callback never borrows a replacement connection's identity. Peer removal
captures the original Session before publishing its departure. The ID is
read-only provenance and grants no source or destination permission.
<!-- source: internal/component/bgp/reactor/session.go -- Session, NewSession -->
<!-- source: internal/component/bgp/reactor/connection_events.go -- connectionIDOf -->

A hot reload can capture a session before it waits for an old process binding.
Its targeted UP and negotiated event retain that captured session's physical
ID, destination replay token, admitted OPEN identifiers and socket endpoints.
They never combine old capabilities with a replacement connection's identity.
An ordinary selected owner is reported only when its published snapshot names
that same captured session. A targeted attach still carries no initial-replay
receipt; it does not repeat the session's initial routing update.
<!-- source: internal/component/bgp/reactor/peer_bound_info.go -- boundPeerInfo -->
<!-- source: internal/component/bgp/reactor/peer_selected_state.go -- selectedDestinationForSession -->

A peer outlives its sessions, so the `Peer` also carries the two counters
that fence its forwarded routes across them. `forwardGeneration` advances
when a new session reaches Established and when the peer is stopped, and it
takes each new value from one process-wide clock (`advanceForwardGeneration`),
so the first session of a `Peer` built again for an address that was removed
and re-added is above every generation the old one used (the new `Peer` holds
zero until that session reaches Established). `forwardRevocation` advances when a
reload unbinds processes from a session that stays up (`unbindProcesses`),
because that targeted down moves no generation. An Adj-RIB-Out path is still
owned by its source only while both counters match the values it recorded.

<!-- source: internal/component/bgp/reactor/peer.go — Peer, NewPeer, Start, Stop -->
<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go — unbindProcesses -->
<!-- source: internal/component/bgp/reactor/relay_recovery.go — adjOutOwnerSessionCurrent -->
<!-- source: internal/component/bgp/reactor/peer_run.go — run, safeRunOnce, runOnce -->
<!-- source: internal/component/bgp/reactor/peer_connection.go — Accept/Pending/Inbound connection helpers -->

## Peer states (distinct from FSM states)

Native peer commands report the lowercase session FSM under `state` and the
outer lifecycle under `peer-state`. A peer backing off between sessions can
report `state: idle` and `peer-state: connecting` at the same time.

| Peer state | `peer-state` | Meaning |
|------------|--------------|---------|
| `PeerStateStopped` | `stopped` | The peer goroutine has exited or has yet to start. |
| `PeerStateConnecting` | `connecting` | The peer is attempting an outbound session or waiting to retry. |
| `PeerStatePassive` | `passive` | The peer waits for an inbound connection. The session FSM reports `active` while listening. |
| `PeerStateEstablished` | `established` | The session is Established and Ze has published its encoding and forwarding information. |
| `PeerStateIdleHold` | `idle-hold` | The operator has held the peer down, a prefix limit stopped the session with no reconnect configured, no interface has the peer's local address, or an import filter waits for its data. |

<!-- source: internal/component/bgp/reactor/peer.go — PeerState enum (PeerStateStopped, PeerStateConnecting, PeerStatePassive, PeerStateEstablished, PeerStateIdleHold) -->

The peer state transitions are driven from `peer_run.go`:

- Set to `PeerStateConnecting` or `PeerStatePassive` at the top of each
  `runOnce`, based on `settings.Connection.IsActive()`.
- Set to `PeerStateEstablished` inside the `fsm.SetCallback` closure when
  the FSM moves into `StateEstablished`.
- Set back to `PeerStateConnecting` in the same callback when the FSM
  leaves `StateEstablished` for any reason.
- Set to `PeerStateConnecting` before entering the backoff window after
  a session error.
- Set to `PeerStateIdleHold` in `holdDownAfterPrefixTeardown` when a prefix
  limit stopped the session and the offending family asks for no reconnect, in
  `holdAdminDown`, in `awaitLocalAddress` while no interface has the peer's local
  address, and in `awaitFilterData` and `awaitRetry` while an import filter waits
  for its data.
- Set to `PeerStateStopped` in `cleanup()` on context cancellation.

<!-- source: internal/component/bgp/reactor/peer_run.go — setState calls -->
<!-- source: internal/component/bgp/reactor/peer_run.go — fsm.SetCallback closure -->
<!-- source: internal/component/bgp/reactor/peer_run.go — cleanup -->

### Current state reason

The peer command snapshot chooses `state-reason` in this order. A session
that connects over TCP, reaches Established, or is enabled clears its previous
dial error; an Established session reports `none`.

| Reason | When it appears | `reason-detail` |
|--------|-----------------|-----------------|
| `operator-shutdown` | An administrative hold is active. | The exact message supplied with the hold, if one was supplied. |
| `prefix-limit` | A family has exceeded its maximum and the peer is held or waiting on that family's reconnect timer. | The family, such as `ipv4/unicast`. |
| `address-wait` | No interface has the peer's local address, so the peer does not start ([the wait for the local address](#the-wait-for-the-local-address)). | `no interface has the local address <address>; the peer starts when it is there`. |
| `filter-data-wait` | An import filter holds the peer back until its plugin has the data to judge the peer's routes ([the wait for a filter's data](#the-wait-for-a-filters-data)). | The plugin's reason, then `; fix: ` and the command to run. |
| `bfd-wait` | A session in Connect, Active or OpenSent is waiting on a BFD sub-state, or a session in OpenConfirm serves the BFD `hold-down` interval ([BFD Hold-Down Timer](fsm.md#bfd-hold-down-timer)). | The BFD sub-state name, or `hold-down`. |
| `notification-received` or `notification-sent` | The peer has a NOTIFICATION record at least as recent as its last dial failure. | The recorded code and subcode names, with ` (not sent)` if the write failed. |
| `connect-refused`, `connect-timeout`, `connect-unreachable` or `connect-failed` | The outbound TCP dial failed. | The OS error, limited to 256 bytes. |
| `passive-wait` | The passive session is Active and waiting for the remote peer to connect. | |
| `none` | No current reason applies. | |

<!-- source: internal/component/bgp/reactor/peer_reason.go -- stateReasonLocked, recordDialFailure, clearDialFailure, classifyDialError -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce -->

`next-retry` appears while an ordinary backoff or a prefix-limit reconnect
timer is pending. It is cleared when the wait ends. An administrative hold
or an indefinite prefix-limit hold has no retry deadline. The summary
`last-error` still describes the latest NOTIFICATION or fixed local close.
It can report a local close while `reason-detail` describes the selected
NOTIFICATION.
<!-- source: internal/component/bgp/reactor/peer_reason.go -- stateReasonLocked, startRetryWait, clearRetryWait -->
<!-- source: internal/component/bgp/plugins/cmd/peer/summary.go -- lastErrorString -->

## Entry points

| API | Purpose |
|-----|---------|
| `Peer.Start()` | Begin the peer goroutine with a background context. |
| `Peer.StartWithContext(ctx)` | Begin the peer goroutine with a caller-supplied context. Once-only; calling again while running is a no-op. |
| `Peer.Stop()` | Cancel the peer context. The run loop notices at the next select and unwinds cleanly via `cleanup()`. |
| `Peer.Teardown(subcode, msg)` | Send Cease NOTIFICATION to the current session. If `sendInitialRoutes` is in flight, queues the teardown via `opQueue` so routes and EoR are flushed first. Returns `ErrOpQueueFull` if the queue is saturated. This is a peer-level teardown. A reload's binding restart uses `teardownOf` with the session it decided on instead: it does nothing once the peer has left that session, and the drain drops it if still queued when a later session holds the peer. |
| `Peer.acceptConnection(conn)` | Hand an incoming TCP connection to the current session via `session.Accept`. Used by the reactor's inbound dispatch for passive peers that already have a live session. |
| `Peer.setInboundConnection(conn)` | Store an inbound connection while the peer has no session. Wakes the run loop via a buffered `inboundNotify` channel so backoff can be cut short. |
| `Peer.setPendingConnection(conn)` / `Reactor.handlePendingCollision` / `Peer.resolveIncoming` | Reserve one independent incoming Session, examine its actual OPEN per RFC 4271 §6.8, and transfer the same winning Session through the inbound slot. A decided loser retains admission through joined retirement. See below. |

<!-- source: internal/component/bgp/reactor/peer.go — Start, StartWithContext, Stop, Teardown -->
<!-- source: internal/component/bgp/reactor/peer_connection.go — acceptConnection, setInboundConnection, takeInboundConnection, setPendingConnection, hasPendingConnection -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision, resolveIncoming, beginIncomingRetirement -->

## The run loop

`Peer.run()` is the peer goroutine. It holds the reconnect delay in a local,
`delay`, which starts at `reconnectMin`. Each pass of the loop takes these
steps in order:

| # | Step | What happens |
|---|------|--------------|
| 1 | Stop checks | Return when the peer is stopping or its context ended. A peer held administratively down parks in `holdAdminDown`, then `delay` is reset to `reconnectMin`. A peer whose local address is on no interface then parks in `awaitLocalAddress` ([below](#the-wait-for-the-local-address)), before any plugin is asked. A peer whose import filters lack their data then parks in `awaitFilterData` ([below](#the-wait-for-a-filters-data)) |
| 2 | One cycle | `err := safeRunOnce()`, one session lifecycle. The context is checked again after it |
| 3 | Stable session | When `err` is not nil and `cycleStayedEstablished` holds (the cycle reached Established and stayed there at least `reconnectMax`), `delay` is reset to `reconnectMin` and `prefixTeardownCount` to 0 |
| 4 | Local teardown | `ErrTeardown`: `delay` is reset to `reconnectMin` and the loop redials at once, with no wait |
| 5 | Prefix teardown | The mode of the family that overflowed decides. `never` (the default) holds the peer down until it stops. `timer` increments `prefixTeardownCount` and waits `idle-timeout * 2^(count-1)`, capped at one hour; an administrative hold ends the wait early and parks in `holdAdminDown`, while a no-op `Enable` leaves the wait running. `backoff` goes on to step 6 |
| 6 | Any other error | A transport failure in Active, or in Connect while DelayOpen holds its socket, waits only the remainder of its actual restarted FSM retry deadline. Other errors wait `fsm.Jitter(delay)` and double `delay` after a full wait, capped at `reconnectMax`. Administrative wake or inbound connection ends either wait early and resets `delay` to `reconnectMin`. So does the data of an import filter, for a peer that filter holds back ([below](#the-wait-for-a-filters-data)). The loss of the local address ends either wait too, and the peer parks at step 1 ([below](#the-wait-for-the-local-address)) |
| 7 | No error | `runOnce` returns nil only when the peer is stopping or held administratively down when it would publish the session. `delay` is reset to `reconnectMin` and `prefixTeardownCount` to 0, and step 1 ends or parks the loop |

<!-- source: internal/component/bgp/reactor/peer_run.go — run, cycleStayedEstablished -->

### The wait for the local address

Before each start, a retry included, the loop asks whether an interface in the
peer's network instance has the peer's local address. While the answer is no,
the peer dials nothing, opens no BFD session and asks no plugin. It enters
`PeerStateIdleHold` with the reason `address-wait`. `askLocalAddress` asks the
kernel, by binding a socket to the address (passing `SO_BINDTODEVICE` for a
named instance's VRF device, or `""` in the default instance:
`network.ProbeLocalAddress`).

A peer that waits asks again on `Peer.wakeAddress`, when a neighbor connects, and
after 10 seconds. A teardown wakes it, and so does each read of the kernel address
table ([the watch](../bgp/interface-event-reactions.md)). The first yes starts it
at once, with `delay` back at `reconnectMin`. A question that fails lets the peer
start, because the dial then gives the kernel's own answer. The failure is logged
once under `doctor-bgp-address-read-failed` until a question is answered again.

A peer can also lose its address after it started. The same wake reaches a peer
with no Established session, and what it does depends on where the peer is:

| The peer is | On a wake |
|-------------|-----------|
| In the wait of step 6 (`awaitRetry`) | It asks. When the address is gone the wait ends and the loop parks it as above. When it is there the same wait goes on |
| Passive, with a session that has no connection yet | The session asks. When the address is gone it ends with FSM Event 8 and no NOTIFICATION (`Session.endUnconnected`), and the loop parks the peer |
| In the wait for a filter's data | It asks when that wait ends, before it dials |
| Dialing, or in a prefix-limit wait | It asks at the next of these points, or before the next start |
| On a connection, Established or not | Nothing. The peer asks once that session ended, at the latest before the next start |

A connection can arrive while a passive session ends. `endUnconnected` decides
under the lock in which a session takes its connection. When the connection was
first, the session keeps it and goes on. Otherwise the session refuses it and leaves
it open in the inbound slot, and the waiting peer answers it as the next table says.

Two kinds of peer are not asked about. One has the local address `auto` or an
unspecified one, which names no address. The other is a member of a listen range,
which exists because its neighbor connected.

| Event during the wait | What happens |
|-----------------------|--------------|
| A connection arrives | The peer asks. It starts on the connection when the address is there, and answers Cease, Connection Rejected when it is not |
| `Peer.Teardown` | The command succeeds and queues nothing, because a queued teardown would end the session the peer starts later. The peer asks again |
| A disable, a stop or a removal | The wait ends. An enabled peer asks again |

`Peer.addressWait` holds the address and the time the wait began, and the gauge
`ze_peer_address_wait` (labelled by `peer` and `network_instance`) follows it.
After one minute `ze show doctor` reports the peer as
`doctor-bgp-peer-awaits-address`, naming `in network instance <name>` and the
`set network instance <name> bgp ...` fix when the peer belongs to a named VRF.

<!-- source: internal/component/bgp/reactor/peer_local_address.go -- awaitLocalAddress, localAddressAllowsStart, askLocalAddress, setAddressWaitLocked, addressWaitFinding -->
<!-- source: internal/component/bgp/reactor/peer.go -- teardownOfResult -->
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- awaitRetry -->
<!-- source: internal/component/bgp/reactor/session_connection.go -- endUnconnected -->
<!-- test: internal/component/bgp/reactor/peer_address_lost_test.go TestIdlePeerLosesAddress, TestPeerAsksTheKernel, TestConnectionMeetsLostAddress, TestConnectionRacesLostAddress -->
<!-- test: internal/component/bgp/reactor/peer_address_wait_test.go TestPeerAddressWaitBeforeStart, TestPeerAddressWaitWakes, TestDormantPeerAsksWithoutWatch, TestDormantPeerAdmin, TestDormantPeerReported, TestDynamicGroupHasNoDormantPeer, TestDormantPeerTakesConnectionOnItsAddress, TestAddressUnansweredLoggedOnce -->

### The wait for a filter's data

Before each start, a retry included, the loop asks the plugins of the peer's
import chain whether the peer may start (`process-protocol.md`, "Peer
readiness"). A chain with no external filter asks nothing and changes nothing.

On `ready` the peer starts. On `wait` it dials nothing: it enters
`PeerStateIdleHold` with the reason `filter-data-wait`, and asks again when a
plugin sends `bgp:peer-readiness-changed` for it, when a commit changes a
setting it takes live, and every 10 seconds. The first `ready` starts it at
once, with `delay` back at `reconnectMin`. A stop, a removal, a disable and a
commit also end a question no plugin has answered yet.

A connection that arrives during the wait starts the peer on that connection
alone, with no dial. On `needs-as` the peer starts too, because only its OPEN
gives the AS number. In both cases the connection holds Ze's OPEN instead.

A neighbor can close a held connection before its OPEN. The wait of step 6 then
runs as for any other peer, and the RFC 4271 ConnectRetryTimer keeps its
deadline. `awaitRetry` shows `filter-data-wait` meanwhile and asks on the same
notice and the same 10 seconds. The first `ready` ends the wait. A peer that no
plugin holds back reads no notice there.
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- awaitRetry, filterDataArrived, resumeFilterWait -->
<!-- test: internal/component/bgp/reactor/peer_wait_end_test.go TestPeerRetryWaitAsksOn, TestPeerRetryWaitUnheldReadsNoNotice -->

The filter names of a listen range can contain the AS number, so before the OPEN
Ze can judge only their plugins, from what each declared. The peer needs its AS
number when one of them declared a `peers-wait` filter. It waits when one of them
declared no filter at all, because Ze then cannot tell. The fix is
`ze request plugin restart <name>`.

`Peer.filterWait` holds the reason during both waits, and the gauge
`ze_peer_filter_data_wait` follows it. `Peer.filterHeld` holds the time a plugin
first held the peer back. Entering Established clears both. `Peer.filterHeld`
outlives a connection, and `ze show doctor` reports the peer as `doctor-bgp-peer-awaits-filter-data` when that time is more than one
minute ago. A start, a stop, a disable and a commit that changes the import
chain clear it. Any other commit leaves the minute running. A peer that only owes
its OPEN is not reported.

A listen-range member can leave while it waits. `Peer.filterHeld` keeps the AS
number of its last OPEN, so the next notice leads to one question with that
number, and `ready` ends the report.
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- setFilterWaitLocked, reportFilterWait, filterWaitFinding -->
<!-- source: internal/component/bgp/reactor/peer_filter_recheck.go -- recheckDepartedMember -->
<!-- test: internal/component/bgp/reactor/peer_filter_recheck_test.go TestPeerWaitReportSpansCommits, TestPeerWaitReportEndsForDepartedMember -->
<!-- source: internal/component/bgp/server/peer_ready.go -- PluginPeersWait, HoldForUndeclaredPlugin -->
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- awaitFilterData, askFilterData, readinessQuestionLocked, filterVerdict, parkForFilterData -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce -->

#### A connection that holds its OPEN

Every connection the neighbor opens holds Ze's OPEN while a filter that declares
`peers-wait` is on the import chain, and Ze asks the plugins at once. A
connection Ze dialed holds it unless the plugins answered `ready` just before
the dial and no commit changed the configuration since. A peer with no such
filter holds nothing.

A held session stays in Connect or Active with the DelayOpen timer running, as
with `timer delay-open` ([DelayOpen Timer](fsm.md#delayopen-timer)), and shows
`filter-data-wait`.

| What happens | What Ze does |
|--------------|--------------|
| The data arrives before the peer's OPEN | Sends its OPEN at once, or when the configured `delay-open` has passed since the connection was made |
| The peer's OPEN arrives | Checks it first: a bad OPEN gets its NOTIFICATION at once (RFC 4271 Section 6.2). Then asks the plugins again, now with the AS number, and answers with OPEN and KEEPALIVE when they are `ready` |
| No OPEN from the peer within the open-wait time (`ze.bgp.openwait`, 120 seconds) | Closes the connection with no NOTIFICATION, as FSM Event 8 |
| The data is missing for half the hold time of the peer's OPEN, at most 30 seconds (30 when that hold time is 0) | The same |
| A plugin changed the capabilities it offers | The same, and the next connection carries the new offer |
| A newer connection of the peer delivers its OPEN | Closes the held one with no NOTIFICATION and keeps the newer one |
| The daemon stops, or the peer is disabled | Ends the wait at once, sends Cease / Administrative Shutdown and closes. A stop for a restart sends nothing. `Session.Run` returns only after that close, so it never cuts the NOTIFICATION off |
| A commit changes the peer | Asks again about the new chain. An answer that came just before the commit can still let Ze's OPEN out, but never lets the session establish |

A disable also ends a second connection that waits beside the peer's session,
with the same Cease, whether it holds Ze's OPEN or the neighbor's KEEPALIVE (the
last question, below).

**The last question before Established.** A `ready` answer lets Ze's OPEN out, and no more. A commit can make the filter need
data it does not have after that answer. So when the KEEPALIVE that would bring the
session to Established arrives, Ze holds it and asks the plugins once more, with
the AS number of the peer's OPEN. It always asks, for each connection of a peer
whose import chain has a filter that declares `peers-wait`. Any other peer holds no
KEEPALIVE.

| Answer | What Ze does |
|--------|--------------|
| `ready` | Moves the session to Established |
| Any other | Ends the session with Cease / Other Configuration Change (Event 8, `AutomaticStop`), and the peer waits as above |
| A commit changed the peer since the question | Asks again |

During the hold the session stays in OpenConfirm and has restarted its HoldTimer.
Ze still reads each KEEPALIVE that follows, and leaves an UPDATE unread.
`Peer.filterRecheckWorker` asks, one goroutine per peer, so the read loop does not
wait for a plugin. A commit and a `bgp:peer-readiness-changed` notice put no
question about a connection that has sent its OPEN: the last question covers it.

When BFD left Up during the hold and came back, the BFD hold-down interval runs
first, counted from the new Up. Its end leads to another question.

Each plugin has 5 seconds to answer, and Ze asks them in turn. A hold time of 3 to 4
seconds, a slow plugin and an UPDATE behind the held KEEPALIVE end in Hold Timer
Expired: that UPDATE keeps Ze from reading the KEEPALIVEs behind it. The peer then
connects again.

An Established session stays up, and Ze asks nothing about it. When a filter loses
its data between its answer and Established, the session counts as one that was
already up.
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- holdsForFilterData, currentReadinessConfig -->
<!-- source: internal/component/bgp/reactor/peer_filter_recheck.go -- filterRecheckWorker, recheckSession, restartUnfiltered -->
<!-- source: internal/component/bgp/reactor/session_filter_wait.go -- awaitEnd, holdKeepaliveForFilterLocked, resumeAfterRecheck, endUnfiltered, shutDownHeld -->
<!-- test: internal/component/bgp/reactor/peer_wait_end_test.go TestPeerWaitStopSendsCease, TestPeerWaitCommitAddsFilter -->
<!-- test: internal/component/bgp/reactor/peer_filter_last_question_test.go TestPeerLastQuestion, TestPeerLastQuestionAfterCommit, TestPeerLastQuestionOnlyForWaitingFilters, TestPeerLastQuestionWaitsForOpen, TestSessionLastQuestionAskedOnce, TestSessionLastQuestionRestartsHoldTimer, TestSessionLastQuestionAfterTeardownBegan -->
<!-- test: internal/component/bgp/reactor/peer_filter_recheck_test.go TestPeerCommitWaitsForNoPlugin, TestPeerRecheckLeavesEstablished, TestPeerRecheckCountsHoldDownFromNewUp, TestPeerDisableEndsHeldCandidate, TestPeerDisableEndsCandidateHoldingKeepalive -->

The two bounds of the wait for Ze's OPEN have a timer of their own. The DelayOpen timer is armed ten
minutes longer than each of them, because Event 12 would send the OPEN.

The OPEN of an adopted connection, and one read before the session took the
connection, is answered inside `Session.Run`, so the run loop released the
collision reservation before the wait. During that part of the wait Ze does not
read, so a neighbor that leaves after its OPEN is noticed at the end of the
bound.
<!-- source: internal/component/bgp/reactor/session_filter_wait.go -- beginFilterHoldLocked, watchFilterHold, filterHoldBound, filterHoldExpired, advanceOrHand -->
<!-- source: internal/component/bgp/reactor/peer_readiness.go -- holdsForFilterData, awaitSessionFilterData -->
<!-- source: internal/component/bgp/reactor/session_open_admission.go -- advance -->
<!-- test: internal/component/bgp/reactor/peer_wait_test.go TestPeerWaitEveryOpenPath, TestPeerWaitExpiryIsAutomaticStop, TestPeerWaitSecondConnectionReplaces -->

**Backoff defaults:**

| Constant | Default | Source |
|----------|---------|--------|
| `DefaultReconnectMin` | 5 seconds | `peer.go` |
| `DefaultReconnectMax` | 60 seconds | `peer.go` |
| `reconnectMin` override | None. `NewPeer` sets `DefaultReconnectMin` and no config leaf changes it. `settings.ConnectRetry` is the connect TIMEOUT, not the backoff floor: wiring it in made floor(120s) exceed ceiling(60s) and stranded peers `connecting` for two minutes (spec-fixit-redistribute-establishment-stall). | `peer.go` `NewPeer` |
| `reconnectMax` override | `DefaultReconnectMax` (no setting yet). `reconnectMax` is also the stable time: a session that stays in Established that long restarts the delay and the prefix teardown count | `peer.go` `NewPeer`; `peer_run.go` `cycleStayedEstablished` |

<!-- source: internal/component/bgp/reactor/peer.go — DefaultReconnectMin, DefaultReconnectMax, NewPeer, setReconnectDelay -->

**Per-attempt accounting:**

The run loop records timing metrics per attempt:

- `peerConnectAttempts` counter incremented at the start of each attempt.
- `peerConnectAttemptSeconds` histogram observing the wall time of
  `safeRunOnce`.
- `peerDialSeconds{ok|fail}` histogram observing dial time inside
  `runOnce`.
- `peerBackoffSeconds` histogram observing how long the backoff window
  held.

The `timing: backoff starting` debug message records the ordinary backoff
base in `delay` and the jittered duration passed to the timer in `wait`.
When the FSM has already restarted ConnectRetry, both fields show the time
remaining on that deadline. An inbound connection, an administrative wake, the
data of an import filter that holds the peer or the loss of the local address can
end the wait early.

<!-- source: internal/component/bgp/reactor/peer_run.go — run, runOnce metric calls -->

## `safeRunOnce` and panic recovery

Two nested boundaries contain a panic in one peer's session, and a third covers the
worker that asks its import filters, all through the BGP subsystem's `taskguard` (`bgpPanics` in `panic_guard.go`). Each contained
panic is counted in `ze_task_panics_total{component="bgp",task}`, written as a
crash record that `ze show crashes` lists with kind `recovered`, and logged at
ERROR with the peer, the message type being processed and the stack.

| Boundary | Task | What the panic ends | How |
|----------|------|---------------------|-----|
| `Session.Run`, around the read loop | `read` | The session | `ceaseAfterPanic`: Cease / Unspecific to the peer within the hold-expiry notify deadline, then Event 8 (AutomaticStop). `Run` returns the contained panic as its error |
| `safeRunOnce`, around `runOnce` | `connect` | The connection cycle | What runs outside `Run` (dial, OPEN setup, teardown) returns the contained panic as the cycle's error |
| `recheckSession`, around the last question about one connection | `filter` | That session | `ceaseAfterPanic`, as for `read`. The panic is the session's close reason, and the worker goes on |
<!-- source: internal/component/bgp/reactor/peer_filter_recheck.go -- recheckSession, recheckDepartedMember -->
<!-- test: internal/component/bgp/reactor/peer_filter_last_question_test.go TestPeerLastQuestionPanicEndsOneSession, TestPeerDepartedMemberPanicIsContained -->

A panic while the same worker asks about a listen-range member that left ends
nothing.

Each of these errors feeds the run loop's normal backoff: the peer reconnects after
the usual delay and the rest of the daemon keeps running. The read boundary
names the message type it was processing (`UPDATE` when an UPDATE panicked,
including one flushed from the coalescing buffer).

RFC 4486 Section 4 defines no Cease subcode for an internal failure, so the
Cease carries Unspecific (RFC 4271 Section 4.5). When another writer holds the
session's write path past the deadline, `tryNotificationWithin` gives up and no
NOTIFICATION is sent. The close routine (`closeConnWithin`) then does not wait
for the path again: it logs at ERROR that the peer was not told, fails the
stuck writer's socket write and closes the socket, so that writer releases the
path. Every close of a session connection runs that routine: see
[core design](../core-design.md#graceful-tcp-close-half-close).

A panicking incoming reader must release its locks before retirement and
containment can finish. A reactor-wide lock left held by the panicking frame
would stall every other peer (`plan/learned/044-panic-boundaries.md`, "What outlives
the spec"). Incoming collision arbitration holds `Peer.mu` only for its
decision and atomic receipt publication, releasing it even if a decision
panics. Discarding an older inbound receipt, joining candidate retirement and
starting the incumbent handoff happen outside that hold, so the incoming
reader's cleanup can reclaim the same peer owner before containment returns.

<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- resolveIncoming, handlePendingCollision -->
<!-- source: internal/component/bgp/reactor/panic_guard.go — bgpPanicTasks, bgpPanics -->
<!-- source: internal/component/bgp/reactor/session.go — Session.Run, describeRead -->
<!-- source: internal/component/bgp/reactor/session_connection.go — ceaseAfterPanic, beginTeardown, endTeardown, closeConnWithin, dropConn -->
<!-- source: internal/component/bgp/reactor/session_write.go — tryNotificationWithin -->
<!-- source: internal/component/bgp/reactor/peer_run.go — safeRunOnce -->

## `runOnce`: one session lifecycle

`runOnce` publishes, drives and retires one selected `Session`. Step-by-step:

1. **Get the Session.** A selected candidate joins its private reader, handoff
   and cancellation bridge, then retains its original Session. Otherwise,
   `Peer.newSession` constructs one with immutable callbacks,
   capability inputs and capture input before TCP starts.
2. **Start before publishing the Session.** A strict peer first opens its
   Peer-owned BFD client outside `Peer.mu`; the retained initial state is available
   to the first OPEN. Under `Peer.mu`, recheck stop and administrative admission,
   choose the ordinary start event and move a fresh Session out of Idle, then
   install its publication callback before exposing the Session to direct TCP
   acceptance. Installing the callback invokes no owner code. The first operator
   cycle takes Event 1, a cycle after
   Established takes Event 3, and other retries take Event 6. A retained candidate
   keeps its existing state. No owner callback runs in this hold. A selected
   receipt publishes its validated remote Identifier after incumbent cleanup.
   Failed initialization or refused publication retires its timers and capture
   input without dialing or consuming a refused cycle's start selection.
3. **Install cleanup and negotiated-session finalizers.** Every published Session
   owns connection closure, timer retirement, capture join and its identifier
   claim. Selection permits its existing capture input to open a file.
4. **Publish the Peer connection state.** The ordinary Session is already ready
   for TCP when the Active or Connecting callback runs. An incoming socket
   accepted earlier stays in the inbound slot until this cycle consumes it;
   direct acceptance can no longer lose TCP-confirmed in a published Idle
   Session. Strict BFD survives retries until Peer cleanup.
5. **Retain the selected publication observer.** The ordinary callback is already
   installed, so direct acceptance during the public connection-state callback
   publishes its TCP transition exactly once. A private candidate keeps its own
   callback until adoption. The callback publishes negotiated state, Established
   and leave events for the selected Session.
6. **Consume the inbound slot before dialing.** Ordinary sockets use `Accept`.
   Compatibility buffered input uses `acceptWithOpen`. A candidate receipt retains
   its Session, socket, reader, validated OPEN and timer deadlines.
7. **Dial when needed.** An active peer dials only when no selected candidate or
   accepted connection already owns the Session.
8. **Start delivery and install its down finalizer.** The delivery worker exists
   before a retained candidate can publish negotiation or Established.
9. **Adopt a retained candidate.** `adoptIncoming` installs selected publication
   under the Session OPEN lock. It first reads the interface table again, because
   address events refreshed only the incumbent until now, and a failed read ends
   the connection. An unadvanced OPEN receipt then advances once.
   Adoption preserves the original OPEN and KEEPALIVE writes.
10. **Run and retire the Session.** `Session.Run` drives the selected connection.
    Exits after delivery starts drain it, announce down and join Session resources
    before the next cycle. A transport retry budget reaches `Peer.run` only after
    its failure owner and timers retire.

<!-- source: internal/component/bgp/reactor/peer_run.go — runOnce -->

### One immutable proposal for each OPEN

`Peer.newSession` installs the settings and plugin snapshot getters before either
TCP rail starts, including for a pending incoming candidate. The settings getter
copies the shared settings under the Peer lock. The plugin getter reads the
injector once and derives both the declaration index and the capabilities encoded
in OPEN from that read. It records raw declarations before applying the runtime
GR restart bits, so the end of the restart window, or of the Restart State bit
at the peer's first Established session, does not look like a configuration
change.
<!-- source: internal/component/bgp/reactor/peer_session_factory.go -- newSession -->
<!-- source: internal/component/bgp/reactor/peer.go -- settingsSnapshot, pluginCapabilitySnapshot -->

`prepareOpen` constructs one immutable `preparedOpen`: the exact message, its
settings input and the plugin declaration index. Repeated preparation reuses it.
OPEN admission, AS and identifier checks, collision comparison, negotiation and
the reload baseline all use this same proposal. An incumbent publishing a dynamic
peer's learned AS cannot change a candidate that already prepared its OPEN; a
candidate prepared afterwards captures the published AS. That holds only while the
incumbent is Established (`openingSettings`): see "The AS a dynamic member
learned" below. The Session retains the
shared settings pointer separately so policy reloads still reach live traffic.
<!-- source: internal/component/bgp/reactor/session_open_proposal.go -- preparedOpen, openProposal -->
<!-- source: internal/component/bgp/reactor/session_negotiate.go -- prepareOpen, openSettingsSnapshot, buildOpenFromSnapshot -->

Proposal construction has its own mutex, `proposalMu`, separate from the OPEN
action owner. `prepareOpen` holds it from before either input getter through
publication. A reload probing an unprepared session only tries this lock: a busy
capture forces a restart because it may already hold the old injector snapshot.
On success the probe rereads publication under `Session.mu`, then releases
`proposalMu` before reading any injector or returning its decision. This unlock
runs no protocol callback or owed work. Dynamic reconciliation holds the reactor
lock, so releasing the OPEN action owner there could deliver an owed TCP failure
whose peer callback reacquires that same reactor lock.
<!-- source: internal/component/bgp/reactor/session.go -- Session -->
<!-- source: internal/component/bgp/reactor/peer_settings_negotiation.go -- pluginCapabilitiesKept -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- reconcileDynamicGroupsJournaled, planDynamicGroupsLocked -->
<!-- source: internal/component/bgp/reactor/peer_derived_bindings.go -- markSessionUp -->

The reload probe captures one candidate plugin snapshot for both its declaration
comparison and candidate OPEN construction. Publication and rollback between
independent store reads therefore cannot pair declarations from one generation
with wire capabilities from another. Each published snapshot remains immutable.
<!-- source: internal/component/bgp/reactor/peer_settings_negotiation.go -- negotiationOutcomeUnchanged, pluginCapabilitiesKept -->
<!-- source: internal/component/bgp/reactor/session_plugin_capabilities.go -- pluginCapabilitySnapshot -->

Reload captures the current Session, the pending incoming Session and either
typed incoming handoff under one peer lock, deduplicating exact Session
identities. It then checks their plugin offers with that lock released. This
includes configured peers, dynamic members and runtime-created peers that the
configuration keeps. A stale offer captured through an incoming receipt receives
Connection Rejected (6/5);
a stale current-only connection takes the ordinary configuration-change
teardown. A connection that waits for a filter's data closes with no NOTIFICATION
in both cases. Retirement seals that exact connection, even if its receipt moved,
and leaves the selected Run owner responsible for its resources.
<!-- source: internal/component/bgp/reactor/incoming_plugin_capabilities.go -- snapshotOpenSessions, reconcilePluginOffers, discardStaleInbound -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- reconcilePeersJournaled -->

Successful semantic admission retains the immutable remote OPEN under the
Session lock before negotiation advances. Reload therefore judges a pending
connection against its own accepted capabilities, including the rule that a
changed declaration may remain when the peer did not advertise that code.
A constructor still hidden behind the raw admission slot checks the current
store before collision takeover. Selection checks again after its policy RPC
and before selected resources or peer-up. No check rebuilds an OPEN already
sent on the wire. A takeover completed against the previous store may retire
its incumbent before a later reload closes that now-stale selected offer.
<!-- source: internal/component/bgp/reactor/session_handlers.go -- validateOpenLocked -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- resolve, finishIncomingHandoff -->
<!-- source: internal/component/bgp/reactor/session_open_admission.go -- selectNegotiationEpoch -->

### The AS a dynamic member learned

No configuration states the AS of a dynamic member. It comes from the OPEN of one
session, and `Peer.peerASConnection` records which. The member object outlives
that session, until `removeIdleDynamicPeer` removes it or its address
connects again. The AS then has two readers with different questions:

| Who asks | Answer |
|----------|--------|
| A connection that has yet to send its OPEN (`openingSettings`) | The learned AS only while its session is Established. After that the group's template decides, as for the member's first connection, so an OPEN of any AS is accepted. A migration group (RFC 7705) accepts its two AS numbers at all times |
| An event of one session: a message, an FSM change, a close (`peerASOn`) | The AS that session learned or negotiated, never the AS of the session before it |
| The peer between two sessions: `show bgp peer`, an AS selector, the source facts of a retained path, a reload that swaps the group's filter chains | The last AS learned. The paths Graceful Restart retains are still that peer's, and their iBGP or eBGP verdict and their chains are read from the member |

When a session of another AS enters Established, `dropDepartedAS` runs first,
before the encoding contexts, the forwarding facts or the state are published:

1. It ends the retention of the departed peer's paths (`runRetainedPurge`). It
   emits `bgp-gr/retention-ended` and waits until each subscriber has applied it:
   `bgp-gr` drops its cycle and has the other plugins drop their copies
   (`docs/guide/graceful-restart.md`, "When the engine ends a retention"). It then
   has `bgp-rib` purge the stale paths of the address and waits for the answer. In
   the other order `bgp-gr` would later purge a connection that `bgp-rib` no longer
   knows. The engine names no plugin for the first part: a plugin that retains
   paths subscribes, and with none the purge runs alone. A refused first part does
   not stop the purge: `bgp-gr` can have dropped its cycle and its timers before the
   refusal, and then nothing else ends the time the paths are kept, which RFC 9494
   Section 4.2 limits. Both waits are inside the FSM callback, with
   `Session.openMu` held and neither `r.mu` nor `p.mu`. The first is bounded by
   `rpc.CancellableRequestTimeout` and the second by the timeout of the purge
   command (`DefaultCommandTimeout`), 30 seconds each, so 60 seconds at most.
   RFC 4724 Section 4.2 lets a speaker
   delete the stale routes once it determines that its peer no longer forwards, and
   another router now answers at the address. The same AS purges nothing: its
   routing updates replace the stale paths.
2. It puts the member back in the state `createDynamicPeer` leaves: no AS, the
   group's unresolved chains, and a raised export watermark, so a route sent to
   the departed AS is judged again before it is replayed. It publishes the delivery
   graph again only when the member's published node holds facts of the departed AS
   (`republishDepartedNode`). That needs another publication while that session was
   up, because learning an AS publishes none. The graph is not compiled again for
   an unchanged node set (`docs/architecture/api/architecture.md`, "Design
   decisions").

A refusal of either part closes the new session and raises
`doctor-bgp-departed-paths-kept` with the cause and fix, because the paths of one AS, or the
copies another plugin holds, would otherwise be read as routes of the other. No
lifecycle observer heard that session up, so none hears it down. The state
subscribers heard its negotiated event, so they do hear a down: the session ends as
one that only negotiated (`endNegotiatedSession`), and that down says
`negotiated-only`, for which `bgp-gr` retains nothing. Its idle time starts. The
member keeps the departed
AS, and the neighbor's next connection tries the purge again. The two AS numbers of a
migration group are one peer, so a change between them purges nothing.

One window stays. A connection accepted while the old session is Established
captures the old AS. When that session then ends before the connection's OPEN
arrives, an OPEN of another AS is refused with Bad Peer AS, and the neighbor's
next connection is accepted.
<!-- source: internal/component/bgp/reactor/dynamic_peer_as.go -- openingSettings, peerASOn, dropDepartedAS, republishDepartedNode, reportDepartedPathsKept -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- runRetainedPurge, announceRetentionEnded -->
<!-- test: internal/component/bgp/reactor/retained_purge_announce_test.go TestRetainedPurgeAnnouncesTheEndFirst, TestRetainedPurgeRunsAfterARefusedEnd, TestRetainedPurgeNeedsAnAnnouncement, TestRetainedPurgeAfterARefusedEndLeavesNoLLGRPath -->
<!-- test: internal/component/bgp/reactor/dynamic_peer_as_test.go TestDynamicMemberReturnsWithAnotherAS, TestSecondASRefusedWhileFirstSessionIsUp, TestReloadBetweenTwoASesOfAMember, TestDepartedPathsPurgedBeforeAnotherASEstablishes, TestRefusedPurgeClosesTheSessionOfAnotherAS, TestRefusedPurgeRaisesOneEvent, TestDepartedASPublishesTheGraphOnlyWhenItHeldIt -->

### How long an idle dynamic member stays

A member's idle time is the group's `connect-retry`. It starts when
`createDynamicPeer` builds the member, so one whose session never reaches
Established leaves too and frees its place under `max-peers`. A session that
enters Established stops it (`stopIdleTime`), so an Established session has no idle
timer, and none can fire while the plugins are told of that session's end and
retain its paths. The last step of `runOnce` starts it again (`restartIdleTime`),
after the down and on every way out: a down that panicked, or a session refused
before its peer-up. A member has one idle timer, so the time counts from the end of
the last session. When it ends, `removeIdleDynamicPeer` looks at the member:

| The member | What happens |
|------------|--------------|
| Has a connection: in its OPEN exchange, waiting for the next session, undecided in a collision, or on its way into a session (`Peer.inboundAccepts`) | It stays, and the idle time starts again, because an exchange that fails starts none |
| Has no connection, and `bgp-rib` still retains paths for its address | It stays, and the idle time starts again |
| Has no connection, and `bgp-rib` gives no usable answer (including a configured `bgp-rib` that is stopped or restarting) | It stays, and the idle time starts again. Ze logs a warning and raises `doctor-bgp-retention-unanswered` with the fix, at most once in ten minutes for one member |
| Has no connection, and `bgp-rib` retains nothing or is not configured | It is removed |

A removal drops the paths Graceful Restart and LLGR retain for the member. RFC 9494
Section 4.2 says that the stale routes MUST be retained until the session is
re-established or their timers end them, so no idle time ends a retention. The
member goes at the first idle time that ends after its retention did. A retained
member keeps its place under `max-peers` until then, which can be the Restart Time
plus the Long-Lived Stale Time of its neighbor.

`bgp-rib` alone knows what is retained, so `retainsPaths` asks it at the end of each
idle time, with the hidden command `request bgp rib query-retained <peer>`. The answer
holds `stale-routes`, the number of stale routes at that address. A stale path
keeps the member. A restart cycle with no stale path does not. An answer that
lacks the count is unusable, and a configured `bgp-rib` that is stopped or
restarting (`ErrConfiguredPluginNotRunning`) is unusable too, so the member stays;
only a daemon with no `bgp-rib` configured (`ErrUnknownCommand` alone) removes the
member without a reply. `bgp-rib` counts the routes and builds no row, because the question comes
back after each idle time for as long as an LLGR period lasts. The reactor has no copy,
no second timer and no limit of its own. The question goes out on the timer's goroutine, with
neither `r.mu` nor `p.mu` held, its request context derived from `r.ctx` so reactor
stop cancels it promptly, and waits no longer than the timeout of that
command. `removeIdleDynamicPeer` then looks at the member again: a session that came
up meanwhile stopped the idle time, so the member stays with it.

The check runs under the reactor lock and takes no session lock: it reads the
session's `transport`, which is stored and cleared with its connection.

The timer is guarded by the reactor lock. A callback that fired just before it was
stopped or replaced finds another timer on the member, or none, and does nothing.
Every removal stops the timer (`removalLocked`), `signalStop` stops every peer's
idle timer under `r.mu`, `abortStartup` does the same for a start that failed
after its listeners built a member, `startIdleTimerLocked` arms no timer once `r.stopping`
is set, and the end of a removed member's session starts none. A stopping reactor
asks nothing and removes no idle member.

When an inbound connection matches an existing dynamic member under `r.mu`
(`tryCreateDynamicPeerEligible`), any active idle timer is re-armed before `r.mu`
is released, so a previously armed timer that already fired sees
`peer.idleTimer != fired` and does nothing while `acceptOrReject` hands the socket
to `acceptConnection`. `acceptConnection` raises `Peer.inboundAccepts` before
releasing `p.mu.RUnlock()`, so `holdsConnection` sees no gap between the session
lookup and transport installation. A connection accepted by the listener before
`tryCreateDynamicPeerEligible` runs may find an already-removed member, in which
case `tryCreateDynamicPeerEligible` creates a fresh member of the group for it.

A member of a group with GTSM has kernel state of its own. It is published after
`r.mu` is released, when the member is created and when it is removed
([gtsm.md](../gtsm.md), "Entry point and data-plane registration").
<!-- source: internal/component/bgp/reactor/dynamic_peer_idle.go -- scheduleDynamicPeerCleanup, restartIdleTime, stopIdleTime, startIdleTimerLocked, removeIdleDynamicPeer, idleTimeEndedLocked, holdsConnection -->
<!-- source: internal/component/bgp/reactor/dynamic_peer_retained.go -- retainsPaths, reportRetentionUnanswered -->
<!-- source: internal/core/bgp/ribevents/replay.go -- QueryRetainedCommand, RetainedAnswer -->
<!-- test: internal/component/bgp/reactor/dynamic_peer_retained_test.go TestRetainedMemberOutlivesItsIdleTime, TestRetentionThatRanOutLetsTheMemberGo, TestIdleTimeAsksTheRIBAboutTheMember, TestUnansweredRetentionKeepsTheMember, TestStoppedConfiguredRIBKeepsTheMember, TestReactorStopCancelsInFlightRetentionQuery, TestSessionDuringTheRetentionQuestionKeepsTheMember, TestIdleMemberLeavesWithNoRIB, TestStoppingReactorRemovesNoIdleMember -->
<!-- source: internal/component/bgp/reactor/peer_connection.go -- acceptConnection, consumeInbound -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- tryCreateDynamicPeerEligible -->
<!-- source: internal/component/bgp/reactor/reactor.go -- signalStop, abortStartup -->
<!-- source: internal/component/bgp/reactor/peer_removal.go -- removalLocked -->
<!-- test: internal/component/bgp/reactor/peer_removal_test.go TestDynamicIdleTimeCountsFromTheLastSession, TestDynamicIdleTimerThatLostTheRaceRemovesNothing, TestDynamicIdleTimeoutSparesAConnection, TestMemberThatNeverEstablishedIsRemoved -->
<!-- test: internal/component/bgp/reactor/dynamic_peer_idle_test.go TestEstablishedMemberHasNoIdleTime, TestIdleTimeDoesNotEndDuringTheDown, TestRefusedSessionIsNotAnnouncedDown, TestConnectionOnItsWayIntoASessionKeepsTheMember, TestUndecidedConnectionKeepsTheMember, TestReactorStopStopsDynamicIdleTimers, TestFailedStartStopsDynamicIdleTimers, TestInboundHandoffInvalidatesFiringIdleTimer -->

## FSM state callback

Ordinary Sessions install their publication callback in `runOnce` before TCP.
A private candidate keeps its own callback until `adoptIncoming` installs publication.
The publication callback applies the peer-level reactions below. It is called
from `fsm.change()` with the mutex *temporarily released*, so it may
take additional locks safely.

<!-- source: internal/component/bgp/fsm/fsm.go — change -->
<!-- source: internal/component/bgp/reactor/peer_run.go — SetCallback closure -->

**On transition into `StateEstablished`:** a dynamic member whose new session
carries another AS first drops what it holds of the departed one
(`dropDepartedAS`, "The AS a dynamic member learned" above); a refusal closes the
session there. A dynamic member's idle time then stops (`stopIdleTime`). Then:

1. Clear any recorded dial failure (`clearDialFailure`), capture the
   negotiated capabilities via `session.Negotiated()` and store them as
   `NewNegotiatedCapabilities` on the peer.
2. Set per-peer encoding contexts via `setEncodingContexts(neg)`, which
   ends in `refreshForwardFacts`: the session's forwarding facts are rebuilt,
   their dissemination snapshot included (`buildDisseminationSnapshot`). Its
   owner resolution (`ResolveDisseminationOwnerWithRIB`) reads the role graph
   the plugin server compiled once over the published node set, so it is a
   lookup for a peer whose settings are the published ones; a destination
   that is not one published node compiles a graph of its own.
3. `session.startRecovery(p)`, so the first owed key has a worker before
   Established is published, then mark the cycle as having reached
   Established. A dynamic peer then re-resolves its settings from the OPEN
   (`resolveDynamicPeerSettings`): step 5 reads iBGP or eBGP off its AS.
4. Open the session's peer-up delivery latch (`openPeerUpDelivery`), so an
   origin offer racing the publication waits for the deciding process's UP
   acknowledgement.
5. `enterEstablished(session)`. It resets the session-ready expectation
   set to the plugin bindings that push routes and declare
   `SignalsSessionReady` (`Peer.resetAPISync`), raises the replay fence
   over those that also declare `FencesLiveForwards`
   (`Peer.raiseReplayFence`; it falls after 150 seconds without progress, see
   [the limit of the fence](../bgp/structural-forwarding.md#receive-validation-and-cache-changes)),
   takes the initial-replay receipt, closes the session's initial-sync gate
   (`Session.sendingInitialRoutes` to 1), marks its End-of-RIB owed
   (`Session.initialSyncEOROwed`), publishes the session as
   `p.establishedSession`, and only then calls
   `setState(PeerStateEstablished)`. The order matters: an observer
   that sees Established already sees the gate closed, so `shouldQueue()`
   is true during event delivery and routes do not bypass the queue.
   `setState` itself no longer touches the gate.
6. `setEstablishedNow()` records the establishment timestamp, and the
   End-of-RIB timer starts when graceful restart was negotiated.
7. The session captures its source receipt; a refused receipt closes the
   session, which ends as after a refusal of `dropDepartedAS`: no down for the
   lifecycle observers, a `negotiated-only` one for the state subscribers.
8. Emit `session established` info log with local AS, peer AS, and the
   RFC 8212 absent-policy warning.
9. `startEstablishedSession(session)`: reset the peer-up barrier for this
   session, start the BFD client, then the initial routing update
   (`holdOrStartInitialRoutes`). Unless the startup convergence hold owns
   this peer's initial routing update, it calls `spawnInitialSync(session)`,
   which starts the session's one sync goroutine (`runInitialSync`,
   per-session lifecycle, not per-event) through the session's start latch.
   A second start of the same session, or a start after it ended, spawns
   nothing. The runOnce session-end defer joins that goroutine before it
   clears `p.session`. Last, the reactor is notified (`announceEstablished`).
   When the startup convergence hold owns the initial update,
   `holdOrStartInitialRoutes` takes over the session's peer-up delivery and
   `startEstablishedSession` returns there: the notification comes later,
   when the hold releases the peer.

Before its queue drain the sync waits for the peer-up barrier
(`waitPeerUpBarrier`), which reports what ended the wait. Every barrier plugin
took delivery: the sync goes on. `peerUpBarrierTimeout` (2 seconds) passed on a
live session: the sync goes on and logs a warning that the End-of-RIB no longer
implies every plugin registered the peer. The session ended (`Session.Done`):
the sync clears its own session's gate and owed marker and returns, with no
warning, so the join in the session-end defer never waits out the timeout.
Operations still queued stay queued for the next session.

Once teardown seals the session, new API announcements enter the peer's queue
for the next session, even while the peer still reports Established. The seal
precedes NOTIFICATION publication, so a command that answers that event cannot
select the sealed session as its writer. A queued teardown clears its old,
unsent operations at the seal under the peer lock, before publishing that
notification; commands admitted afterward remain for the next session.
<!-- source: internal/component/bgp/reactor/peer.go -- queueGateClosedLocked -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go -- runQueuedTeardown -->

If the session seals after the API checked the gate, the ordinary announcement
rail puts the identifiable unsent suffix into that same queue. Completed UPDATE
chunks remain sent history, which the RIB restores on reconnect. If export
policy has already sent part of a transformed chunk, the request returns a
partial failure: the original unsent suffix is unknown and is not queued.
A sent-owner receipt or an initial replay retains its original session
authority and never becomes a new local announcement for a later session.
A queue refusal is reported as that refusal, rather than as a warning about
a family that is negotiated. A refusal while retaining the unsent suffix
keeps its original error identity and explains that some routes can already
be queued. It tells the operator to inspect `show bgp peer` before
repeating the original announcement after reconnect.
<!-- source: internal/component/bgp/reactor/reactor_api_batch.go -- announceBatchToPeers, AnnounceNLRIBatch -->
<!-- source: internal/component/bgp/reactor/reactor_api_retired.go -- queueRetiredAnnounce -->

In production the wait nearly always returns at once. Step 8 delivers the
peer-up event to each barrier plugin and waits for its answer on the FSM
callback goroutine (`deliverPeerState`): an acknowledgement opens the barrier,
and a refusal lowers the expected count to what was acknowledged, which opens it
too. The sync, started in step 9, finds the barrier shut only when the
dispatcher could not find the peer to record a signal or the lowered count.

A peer-level teardown the sync takes from the queue once its session's Run has
returned, before the session-end defer clears `p.session`, is kept at the head
of the queue for the next session rather than sent to the session that ended
(`queuedTeardownEnds`, `sessionRunReturned`).
<!-- source: internal/component/bgp/reactor/peer.go — waitPeerUpBarrier, peerUpBarrierOutcome -->
<!-- source: internal/component/bgp/server/events.go — deliverPeerState -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go — sendInitialRoutes, queuedTeardownEnds, sessionRunReturned -->

### What the End-of-RIB marker orders, and what it does not

The End-of-RIB marker lets the receiver put off recomputing its routes until
the first table has arrived, so that a starting router does not recalculate on
every UPDATE. It has no bearing on what Ze forwards (owner decision,
2026-11-14).

The marker says that the first table is complete, so it follows two things:

1. Ze's own table for the session: the static routes, the default routes, the
   operations queued for the peer and the config-originated family routes.
2. The first routes of the replay-fence owners: `bgp-rib`, `bgp-rs`, `bgp-rr`, and
   an external plugin that declares `FencesLiveForwards`. An owner reports with
   `plugin session ready` when its routes of the session start are out.

RFC 4724 Section 4 requires the marker "once it completes the initial routing
update". RFC 4271 Section 3 says what that update is: "The initial data flow is
the portion of the BGP routing table that is allowed by the export policy, called
the Adj-Ribs-Out (see 3.2)." The owners hold the part of it that the sync does not.
A graceful-restart helper removes the routes it kept for Ze when the marker
arrives, so a marker ahead of the owners' routes costs it those routes.

**What does not wait, and what is not waited for.** Only the marker waits. The sync
opens the session's queueing gate and, when it has an owner to wait for, wakes the
forwards parked behind it first. So a replay that was parked there goes out, and no
route waits for an owner's report. With no owner the marker is written at once, and the
parked forwards follow it. A process
that only creates routes stands where a peer stands (owner ruling, 2026-09-18). Ze
does not hold its marker for a peer's, outside the startup hold
([The startup convergence hold](#the-startup-convergence-hold)), so it does not hold it
for that process either: it declares no fence, and its routes reach the peer before or after the
marker as timing decides. The same is true of a route forwarded from another peer.
An owner answers for what was owed when the session came up, not for routes that are
created later.

**When the wait ends** (`awaitFirstRoutes`):

| What happens | The marker |
|--------------|------------|
| The last owner reports | Leaves |
| The process of an owner that has not reported exits, or a reload detaches it from the peer | Leaves, when no other owner is left to wait for |
| The timer of the replay fence ends | Leaves, with the warning `doctor-bgp-replay-fence-released` that names the owner |
| The session ends, or Ze stops | Is not sent |

A session with no owner waits for nothing here, and its marker is written right
after Ze's own table. A session with an owner always gets its marker through the
peer's forward queue (`queueEndOfRIB`), because an owner can report while its last
routes are still queued there. With `manual-eor` there is no automatic marker, so
nothing waits for the owners.

A teardown that was queued before the gate opened ends the session from the sync
(`runQueuedTeardown`). It sends the markers before its NOTIFICATION when nothing is
owed. While an owner has not reported, or a session with owners has forwards that
are not written yet, it sends the NOTIFICATION alone, because a marker would call an
incomplete table complete.
<!-- source: internal/component/bgp/reactor/initial_sync_marker.go -- awaitFirstRoutes, sendInitialMarkers, firstRoutesOwed -->
<!-- source: internal/component/bgp/reactor/peer.go -- dropReplayFenceLocked -->
<!-- test: internal/component/bgp/reactor/rfc4724_marker_first_routes_test.go TestMarkerFollowsReplayReport, TestMarkerFollowsQueuedReplayRoutes, TestMarkerWaitWakesParkedReplay, TestDepartedOwnerReleasesTheMarker, TestQueuedTeardownWithRoutesOwedSendsNoMarker -->

The order of the routes themselves does not depend on the marker. While
the session's queueing gate is closed, a forwarded UPDATE is parked behind the
peer's own queued operations (`forwardOrderHold`), and while a replay is owed,
a live change is parked behind the replayed routes (the replay fence), so a
withdrawal never overtakes the announcement it takes back.

The sync and a plugin's replay share one marker per family per session: the
first to claim the family sends it and the other stands down
(`claimInitialSyncEOR`). An End-of-RIB a process asks for explicitly is that
process's own marker and is written each time it asks, as ExaBGP does, during
the sync too: it waits in the peer's forward queue until the sync has drained
the operations queued for the peer. When it claims the family first, the sync
sends no marker of its own for that family. `behavior { manual-eor true }`
withholds both automatic markers, the sync's and a replay's, and never a
requested one (`announceEOR`).
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go — sendInitialRoutes -->
<!-- source: internal/component/bgp/reactor/peer.go — forwardOrderHold, raiseReplayFence -->

Established peer events and API snapshots report the TCP connection's local
address and both socket ports, including an automatically chosen local address
or ephemeral source port. Sent message events read an immutable endpoint
snapshot captured before OPEN, because those callbacks run under the write
lock and cannot safely acquire the session connection lock. Missing socket
ports remain zero; listener and dial-target configuration are never substituted.
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectedTransport, connectionEstablished -->
<!-- source: internal/component/bgp/reactor/reactor_api.go -- establishedPeerInfo -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver -->

Every `plugin.PeerInfo` the reactor builds (`runOnce`'s wire observer,
`establishedPeerInfo`, `notifyMessageReceiver`, the close, removal, congestion
and negotiated events) carries the peer's AS as `rpc.RemoteAS`, through
`rpc.RemoteASOf`. A dynamic peer's settings hold 0 until Established, or the AS
of the session before, which `peerASOn` answers as 0 for this one, and 0
becomes the not-yet-known state, which text writes as `remote as unknown` and
JSON as an absent `remote.as`. `notifyMessageReceiver` closes one window: the
KEEPALIVEs exchanged in OpenConfirm, after negotiation resolved the AS from the
peer's OPEN but before the settings learn it, name the negotiated AS. The
ingress policy chain and the raw-message AS are fed the plain number, which a
received UPDATE, arriving in Established, always has resolved.
<!-- source: pkg/plugin/rpc/remote_as.go -- RemoteAS, RemoteASOf -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce -->

### The startup convergence hold

`bgp update-delay max-delay <seconds>` arms a hold when the daemon starts
its peers. While the hold is armed, `startInitialRoutes` registers the
peer and its session with the hold and spawns nothing. When it releases,
the hold calls `spawnInitialSync` with the session it recorded for every
peer it registered; the latch starts nothing for a session that has
ended.

The rule of the hold is met when every EXPECTED peer has finished its initial
routing update, or when `max-delay` expires. The rule alone does not end the hold.
RFC 4724 Section 4.1 puts the route selection before the advertisement, so the hold
also needs `bgp-rib/selection-complete` of its network instance:

| What happened | The hold |
|---------------|----------|
| The rule was met, and the selection was reported, in either order | Ends. The reason is the rule that was met first: `converged` or `max-delay` |
| The rule was met, and the selection was not reported | Goes on. `show bgp update-delay` answers `holding true` and `reason not-released`, also when every expected peer has converged |
| The rule was met, and no process got `bgp:deferral-bound` | Ends. Nobody could report the selection |
| The bound passed, and a reload had removed the instance | Ends. Nothing is selected there |
| `establish-wait` expired with at least one peer held | Ends alone, with the reason `establish-wait` |
| The longest bound of all instances passed, and 30 seconds more (`SelectionReleaseMargin`), with no report | Ends with the reason `selection-not-reported`, and the warning `doctor-bgp-selection-not-reported` |

The last limit counts from the start of the hold. It is the longest bound of all
instances, because an instance that imports the routes of another one is selected
after it. A rule that was met stays met: a peer that drops while the hold waits for
the selection does not start the wait for its End-of-RIB again.

`selection-complete` of an instance that a reload removed does not count. `bgp-rib`
sends it at once then, and the instance can come back during its hold
(`instanceRemoved`). The hold then needs the report of the new wait. A report from
before the removal still counts.

The subscriber takes the lock of the one hold and no other (`onSelectionComplete`),
because an internal `bgp-rib` runs it inside its own emit. The reactor logs the
reason, and `show bgp update-delay` reports it.
<!-- source: internal/component/bgp/reactor/update_delay.go -- meetRuleLocked, awaitSelection, selectionComplete, boundPassed, instanceRemoved, instanceReturned -->
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- subscribeSelectionComplete, onSelectionComplete, publishDeferralBound -->
<!-- source: internal/component/bgp/reactor/register_doctor_selection.go -- warnSelectionNotReported -->
<!-- test: internal/component/bgp/reactor/rfc4724_selection_hold_test.go TestRestartHoldEndsAfterSelectionComplete, TestSelectionCompleteAloneDoesNotEndTheHold, TestReportForARemovedInstanceDoesNotCount, TestRestartHoldGivesUpOnSelection, TestHoldWithoutReceiverEndsAsToday, TestEstablishWaitEndsTheHoldAlone -->

The timer of the replay fence does not run while a hold keeps the session, because
the owners are told of the session at the release. It starts afresh there, and again
when the peer-up notification has returned.
<!-- source: internal/component/bgp/reactor/peer.go -- suspendReplayFenceTimer, resumeReplayFenceTimer -->
<!-- test: internal/component/bgp/reactor/replay_progress_test.go TestReplayFenceOutlivesTheHold -->

The hold records the neighbors of the start by address and port when it is
armed: the configured peers `StartPeers` had in hand. One that a `shutdown`
container keeps down, its own or that of its group, is left out, because it can
send nothing. When only such neighbors are configured, and no dynamic group that
can have members, nothing is armed. A dynamic-group member reaches this same FSM
callback through `createDynamicPeer`, so it is HELD like any other peer
and is never COUNTED, because a count taken over the configured peers
would otherwise be satisfied by an inbound dynamic session. If an undecodable
family held peer startup, the first accepted repair arms the hold for every
configured static neighbor, including those still waiting.
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- awaitedPeers, instanceDeferrals -->

The hold waits for the neighbors of the start that are still configured. The
deadlines of the start never move.

| A reload | The hold |
|----------|----------|
| Replaces a peer, because its settings changed | Waits for the new peer object, from the moment it is added (`adopt`) |
| Removes a neighbor, or adds `shutdown` to it | Stops waiting for it when the reload is accepted (`settleExpected`). The rule is met as converged when nobody else is left to wait for |
| Adds the neighbor again, or removes its `shutdown` | Waits for it again |
| Adds a neighbor that the start did not have | Does not wait for it |
| Is refused | Changes nothing |

`CompleteExportReconcileTx` is the one end that every reload reaches, so it calls
`settleStartupHolds`. A removal alone settles nothing: the peer that replaces a
removed one is added after it. `delete bgp peer` is no reload, so the next
accepted reload or a deadline ends that wait.
<!-- source: internal/component/bgp/reactor/update_delay.go -- adopt, settleExpected -->
<!-- source: internal/component/bgp/reactor/policy_reload_reconcile.go -- CompleteExportReconcileTx -->
<!-- test: internal/component/bgp/reactor/startup_hold_reload_test.go TestRemovedPeerLeavesTheHold, TestReplacedPeerIsStillAwaited, TestRefusedReloadKeepsTheHold, TestNeighborKeptDownIsNotAwaited, TestNeighborShutDownByAReloadLeavesTheHold -->
<!-- test: internal/component/bgp/reactor/doctor_runtime_test.go TestAcceptedCorrectionStartsOnlyRepairedPeers -->

"Finishes its initial routing update" means the peer's End-of-RIB marker
has arrived, counted per negotiated family where the reactor decodes the
inbound marker (`reactor_notify.go`). RFC 4724 Section 4.1 excludes two
kinds of peer from that wait by name, and `trackLocked` excludes the same
two: a peer that advertised no graceful-restart capability, and a peer
whose capability carries the Restart State bit. Each is settled at
Established.

A peer that leaves Established is dropped from both sets by
`updateDelayPeerDown`, so the condition reads "is Established and has
finished" rather than "has been Established".

The plugins get the UPDATEs of a held session when they arrive, and its peer-up only at
the release. When the session ends first, its end delivers the kept peer-up and then the
down, so `bgp-rib` removes or retains the routes of that session. When the release is
delivering the peer-up at that moment, the down waits for it
([the order at the end of a session](fsm.md#reactor-notification)). When the neighbor is
removed, the kept peer-up is dropped. The down of the removal alone removes
the routes.
<!-- source: internal/component/bgp/reactor/peer_up_delivery.go -- settlePeerUp, deliverPeerUp -->
<!-- test: internal/component/bgp/reactor/peer_up_before_down_test.go TestHeldSessionThatEndsHearsItsUpBeforeItsDown, TestSessionEndWaitsForTheUpBeingDelivered, TestKeptUpOfARemovedPeerIsNeverDelivered -->

The hold itself defers the initial routing update and the End-of-RIB
marker that closes it. Best-path selection is deferred beside it: when
the reactor tells it a bound above zero, `bgp-rib` holds selection for each
address family until every peer it waits for has sent its End-of-RIB for that
family, or until that bound expires (RFC 4724 Section 4.1). Each has its own
timer, and the hold also waits for the end of the selection, as above.
<!-- source: internal/component/bgp/plugins/rib/selection_deferral.go -- deferSelection, selectionDeferral, evaluateReleasesLocked, reselectDeferredFamily -->

Nothing else on the outbound path changes, and that is the design. Step
8 above already closed the initial-sync gate, so a held peer keeps the
three behaviors establishment gave it: `shouldQueue()` queues a route
operation, `forwardOrderHold()` parks a forwarded UPDATE in the
destination worker's overflow buffer, and no End-of-RIB is sent, because
the initial routing update has not completed. RFC 4724 Section 4.1
requires the marker once that update completes, so a marker sent from
under the hold would claim a completion that had not happened.

A held neighbor can send a ROUTE-REFRESH. The plugins get it when it arrives, before
the peer-up event that the hold keeps back. `bgp-rib` keeps the request until that
event and answers it after the first routes, and after the End-of-RIB when it owes
BoRR and EoRR and Ze advertised graceful restart. A session that ends during the hold
takes its request with it.

A peer with `rib from disable` is answered by the reactor and not by `bgp-rib`
(`ResendDirectAndConfiguredForPeer`). With graceful restart advertised and enhanced
route refresh negotiated, `sendEngineRefreshMarker` refuses the BoRR before the
End-of-RIB, and the peer's worker answers after it. Without one of the two, no BoRR is
owed or none is refused, so the reactor answers at once. The configured routes of that
peer then leave during the hold, although the first routes and the End-of-RIB still
wait. `clear bgp rib out` takes the same path.
<!-- source: internal/component/bgp/reactor/reactor_rib_refresh.go -- ResendDirectAndConfiguredForPeer, ResendRIBFromDisabledPeers -->
<!-- source: internal/component/bgp/reactor/selected_refresh.go -- sendEngineRefreshMarker -->
<!-- source: internal/component/bgp/reactor/selected_refresh_eor.go -- checkBoRRAllowedHeld -->
<!-- source: internal/component/bgp/plugins/rib/rib_refresh_postponed.go -- keepEarlyRefresh, answerEarlyRefreshes -->
<!-- test: internal/component/bgp/plugins/rib/rfc7313_refresh_before_peer_up_test.go TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB -->

Each network instance has a hold of its own, with its own peers and its own
`max-delay` (`updateDelayOf`). A marker, or a lost session, of a peer in one
instance says nothing about another one. `show network instance <name> bgp
update-delay` reports the hold of one instance.

The reactor decides the bound of every instance once for each start of BGP, after
every plugin declared its capabilities and before the first peer starts
(`deferAtStart`):

| `max-delay` of the instance | First start | Restarting start |
|-----------------------------|-------------|------------------|
| Not written | No hold | 120 seconds, when a peer or a dynamic group of the instance has graceful restart and no `shutdown`. No hold otherwise |
| `0` | No hold | No hold |
| A value above zero | That value | That value |

A start is a restarting one when BGP ran with graceful restart on this database
before (`RestartingStart`). With no hold, this sequence is exactly as it reads
above.

On a restarting start, `establish-wait` does not run in an instance with graceful
restart. RFC 4724 Section 4.1 lets only the End-of-RIB markers or the timer end
the wait of a Restarting Speaker, and `bgp-rib` selects at those two alone. An
End-of-RIB sent earlier would make the helpers drop routes Ze has not selected
yet.
<!-- test: internal/component/bgp/reactor/startup_hold_reload_test.go TestRestartingStartHasNoEstablishWait -->

The reactor then sends the bounds of all instances in one
`bgp:deferral-bound` event, and `bgp-rib` arms its own deferral on that event. The
emit answers how many processes got it, so a hold that nobody can report to is known
before the first peer starts. A
reload decides nothing, so it arms nothing, and an instance that the start did
not know has no hold. The hold of an instance stays under its name when a reload
removes the instance or gives it another table. An instance that comes back goes
on with what is left of that hold, for the neighbors of the start that came back
with it.
<!-- test: internal/component/bgp/reactor/startup_hold_reload_test.go TestInstanceAddedAgainKeepsTheRestOfItsHold, TestNewInstanceDefersNothing -->

<!-- source: internal/component/bgp/reactor/update_delay.go — updateDelayHold, Peer.startInitialRoutes -->
<!-- source: internal/component/bgp/reactor/deferral_bound.go -- DeferralBound, deferAtStart, updateDelayOf -->
<!-- source: internal/component/bgp/retainedroutes/start.go -- DefaultMaxDelay -->
<!-- test: internal/component/bgp/reactor/deferral_bound_test.go TestReactorPublishesDeferralBoundBeforePeersStart, TestInstanceHoldUsesItsOwnMaxDelay, TestUpdateDelayHoldArmsOnDefaultBound -->

**On transition *out of* `StateEstablished`:** the FSM callback runs the
leave arm (`leaveSession`, `peer_session_end.go`) on whichever goroutine drains
the FSM, and `runOnce`'s down (`sessionDown`) announces the down later, on the
`runOnce` goroutine. The leave arm:

1. Record what the close is derived from, in the leave record: the FSM event
   that made the transition, `notificationExchanged` (and the closing
   NOTIFICATION when it is set), the close reason the session recorded
   (`closeCause`) and the forward generation. The down derives the close
   from them (step 4 of the down).
2. Release a non-strict peer's BFD session without waiting for its
   subscriber goroutine, which may be the goroutine running the arm.
3. `p.announceClosed(reactor, session)`: mark the session closing
   under the reactor lock, so a reload attaching a process at the same moment
   tells that process down itself (`docs/architecture/core-design.md`, section
   18a), and forget the peer in the reactor (`forgetClosedPeer`: AIGP, update
   groups).
4. Clear negotiated capabilities and encoding contexts.
5. `setState(PeerStateConnecting)`, build the history row (the down sets its reason), and close the
   leave signal.

The down, on every exit from `runOnce`:

1. When the FSM still reads Established, fire the leave event so the leave arm
   runs: Event 18, or the stop event of a teardown that began
   (`Session.endEvent`).
2. Close the delivery channel and wait for the delivery worker, so earlier
   buffered UPDATEs publish before the down. If the receiver itself failed,
   its failed batch and remaining queued receipts instead abort cache
   admission; existing forward retains keep their bytes until final release.
   A read-task failure before handoff aborts only that receipt and still lets
   the worker publish the earlier accepted queue.
3. When the FSM ever entered Established, wait on the leave signal, then on
   the BFD subscriber goroutine.
4. Derive the close once with `sessionCloseFor` (`peer_close.go`), from the
   leave record and from whether the session's receive publication failed
   (`receivePublication.failed`), which is final only now that the delivery
   worker exited. The reason is `rpc.ReasonNotification` when a NOTIFICATION
   was sent or received, `rpc.ReasonAdjRIBInInvalid` when none was but some
   received UPDATE could not be published (the Cease the delivery worker's
   teardown built was not written, or the session had already ended),
   `rpc.ReasonTCPFailure` for Event 18 without either, and
   `rpc.ReasonLocalClose` for any other event without either. The GR-aware
   congestion teardown (`forward_pool_congestion.go`) fires Event 18 after
   recording `ErrCongestionTeardown`: ze closed that transport itself, so its
   close is `rpc.ReasonLocalClose` carrying Event 18. The RFC 4271 Section 8.1
   number of the event travels beside it, to the plugins, as
   `StructuredEvent.FSMEvent`. Graceful Restart retains routes for every
   reason `rpc.ReasonForbidsRetention` allows, so neither after
   `rpc.ReasonNotification` (RFC 4724 Section 4) nor after
   `rpc.ReasonAdjRIBInInvalid`, and BMP writes Peer Down reason 4 for
   `rpc.ReasonTCPFailure` and reason 2 with the event code for
   `rpc.ReasonLocalClose` and `rpc.ReasonAdjRIBInInvalid` (RFC 7854 Section
   4.9).
5. If nothing else reported the close (`sessionDroppedOwed`), raise
   `doctor-bgp-session-dropped` on the report bus via `raiseSessionDropped`. A
   session refused before its peer-up (`sessionLeave.unannounced`) owes neither
   this event nor step 6. Two closes owe no event, because the operator already sees their event: one
   where a NOTIFICATION was exchanged (`notificationExchanged == true`),
   and one whose recorded close reason is a write budget expiry
   (`ErrWriteBudgetExpired`), which the session raised as
   `doctor-bgp-peer-not-reading` when the write failed.
6. Notify the reactor via `reactor.notifyPeerClosed(p, closed)`, which tells
   the observers. A dynamic peer's idle time starts later, when `runOnce` has
   ended the session ("How long an idle dynamic member stays" above).
7. Log `session closed` with the reason and append the history row, which
   carries the same reason.

A delivery worker that cannot publish a batch tears its session down
(`failReceivePublication`), so the session does not stay Established while its
UPDATEs never reach the plugins. A recovered receiver panic (task `delivery`)
sends Cease / Unspecific, because a Ze defect has no defined subcode; no
receiver sends Cease / Out of Resources.

<!-- source: internal/component/bgp/reactor/peer_session_end.go — leaveSession, sessionDown, sessionLeave.close, failReceivePublication -->
<!-- source: internal/component/bgp/reactor/peer_close.go — sessionCloseFor -->
<!-- source: internal/component/bgp/reactor/peer_run.go — SetCallback Established and leave-Established branches -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go — spawnInitialSync, runInitialSync -->

## Reconnect backoff

| Scenario | Delay |
|----------|-------|
| Normal session error | Exponential base, starting at `reconnectMin` (default 5s), doubling each attempt, capped at `reconnectMax` (default 60s). Each wait samples uniform jitter from 0.75 to 1.0 of that base. |
| TCP fails in Active, or in Connect while DelayOpen holds its socket | The actual restarted FSM ConnectRetryTimer supplies an immutable budget holding its sampled deadline and owning clock. This includes Active strict BFD pending after DelayOpen was cleared. `runOnce` carries it in `connectionRetryFailure`; the Peer reads its remaining duration at the wait, so cleanup time is deducted and an already due retry waits zero. The Peer clock supplies the wait channel. This wait does not grow the ordinary backoff. |
| Session error after a stable session | The cycle reached Established and stayed there at least `reconnectMax`, measured from `EstablishedAt()` on the peer clock: `delay` restarts at `reconnectMin` and `prefixTeardownCount` at 0, then the error takes its own row. A cycle that never reached Established restarts nothing, however long it lasted, and a session shorter than `reconnectMax` keeps the doubling. |
| `ErrTeardown` (API-initiated stop) | Reset `delay` to `reconnectMin`, continue loop immediately. No wait. `prefixTeardownCount` is kept, unless the torn-down session was stable (row above). |
| Cycle returns nil (err == nil) | Reset `delay` to `reconnectMin` and `prefixTeardownCount` to 0. This arm runs only when `runOnce` published no session (the peer is stopping or administratively down). |
| Administrative hold or wake | Reset `delay` to `reconnectMin`: `Disable` parks the loop and `Enable` retries at once. |
| Prefix teardown, family mode `never` (the default) | No delay, because there is no next attempt. The peer enters `PeerStateIdleHold`, raises a `doctor-bgp-prefix-hold` warning, refuses each inbound connection with Cease / Connection Rejected (RFC 4486 Section 4, `refuseHeldInbound`, which the administrative hold shares) and waits for the peer context to end. Only an operator recreating the peer brings it back. |
| Prefix teardown, family mode `timer` (`idle-timeout > 0`) | Separate backoff: `PrefixIdleTimeout * 2^(teardownCount-1)`, capped at 1 hour. `prefixTeardownCount` capped at 60 to prevent `time.Duration` overflow. Per RFC 4486. |
| Prefix teardown, family mode `backoff` | The normal exponential backoff of the first row. This is the explicit opt-in, and it was the accidental behavior of every zero `idle-timeout` until 2026-08-03. |
| Inbound connection arrives during backoff | Reset `delay` to `reconnectMin` and continue immediately. `inboundNotify` is a buffered channel (size 1) signaled by `setInboundConnection`. The signal leaves with its connection (`takeInboundConnection`), so a connection that failed ends no later backoff. |

<!-- source: internal/component/bgp/reactor/peer_run.go — run backoff arms, cycleStayedEstablished -->
<!-- source: internal/component/bgp/reactor/peer_stats.go — setEstablishedNow, EstablishedAt -->
<!-- source: internal/component/bgp/reactor/peer_connection.go — setInboundConnection signals inboundNotify -->

The stable-session rule follows BIRD's intent and not its measure. BIRD's
`bgp_update_startup_delay` (`proto/bgp/bgp.c`) forgets the delay when the
previous error is at least `error forget time` old, and doubles it otherwise.
Ze measures the time the ended session spent in Established instead. Ze grows
the delay on a failed dial, so at the cap two errors are already about one
maximum apart, and BIRD's measure would restart the delay of a peer that never
came up. FRR resets its start timer on every entry to Established
(`bgp_establish`, `bgpd/bgp_fsm.c`); Ze does not, so a peer that flaps every
few seconds stays damped. RFC 4271 Section 8.2.2 leaves the method to the
implementation.

**Difference from BIRD: which session ends grow the delay.** Ze doubles the
delay after every error that waits, a received Cease and a TCP failure
included. BIRD does not grow it on either: `bgp_rx_notification`
(`proto/bgp/packets.c`) skips `bgp_update_startup_delay` for error code 6
(Cease), and `bgp_sock_err` (`proto/bgp/bgp.c`) never calls it. An operator
moving from BIRD sees Ze wait longer to redial after the far end resets the
session with a Cease or the TCP session drops. An inbound connection from the
peer is still accepted at once and resets the delay.

<!-- source: internal/component/bgp/reactor/peer_run.go — run, cycleStayedEstablished -->

## Inbound connection handling for passive peers

Passive peers do not dial. They wait for inbound connections dispatched
by the reactor's accept loop. A known static peer is attributed by remote
address on a shared socket. Dynamic members also qualify the actual receiving
local address and listen port before longest-prefix group selection, creation
or reuse. This check runs again under the creation lock, so a concurrent
creation cannot admit a different local socket through the same remote key.
An ineligible connection closes without publishing or counting a member.
An auto-local dynamic template whose local port is default uses the existing
global listener's actual bound port. This also applies to the supported
`Config.ListenAddr` form when `:0` lets the operating system assign the port.
An explicit custom port or configured local address retains its own listener
identity. The member keeps its configured fields; the live socket supplies the
actual connected transport facts.

A static peer that is the only one on a listener with its own port takes each
connection on it, from any address (`listenerPeerKey`). A peer with a TCP-MD5
password is stricter, because the kernel asks for the password in one place
alone: on the sockets of the peer's own listen port, from the peer's own
address. Ze therefore looks at both before such a peer gets a connection:

- On its own listener, the peer takes a connection with no further match only
  from that address (`passwordCoversSource`). Any other address is matched
  against the configured peers, and a stranger finds none.
- A connection from its neighbor on another port of Ze is refused as one for the
  wrong local address or port (`passwordOnAnotherPort`). RFC 2385 Section 2.0
  says of the key that "it must be known by both ends of the connection", and
  nothing asked this neighbor for it.

Two cases stay in which Ze serves a connection that the kernel asked nothing of.
A peer that names no local address can be added while other peers hold the
listeners open, as the next sections say. And the password of a dynamic group is
on no listening socket when its neighbor first connects
(`plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md`).

The password of a configured peer is always bound to the peer's own address,
`remote ip`, on the sockets Ze listens on (`md5PeersForListener`) and on the one
it dials with (`NewSession`). RFC 2385 Section 2.0 puts the address of each end
in the digest, and the kernel looks the password up by the address of the other
end. A neighbor that connects from another address is therefore configured with
that address as `remote ip` (`docs/architecture/config/syntax.md`, "Design
decisions").
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- peerForConnection, serveListenerConnection, listenerPeerKey -->
<!-- source: internal/component/bgp/reactor/peer_replacement_password.go -- passwordCoversSource, passwordOnAnotherPort -->
<!-- source: internal/component/bgp/reactor/reactor.go -- md5PeersForListener -->
<!-- source: internal/component/bgp/reactor/session.go -- NewSession, mergedRealDialer -->
<!-- test: internal/component/bgp/reactor/listener_password_test.go TestPeerWithAPasswordTakesNoConnectionOfAnotherPort, TestSolePeerWithAPasswordTakesOnlyItsNeighbor -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- tryCreateDynamicPeerAt, dynamicPeerAcceptsPort, tryCreateDynamicPeerEligible -->

Two race conditions need handling:

1. **Remote reconnects faster than our backoff.** The peer is in the
   `delay` select after a session failure. The reactor's accept loop
   calls `setInboundConnection(conn)`, which stores the connection and
   signals `inboundNotify`. The run loop's select wakes early, resets
   `delay`, and starts a fresh attempt. The new `runOnce` calls
   `takeInboundConnection()` before any outgoing dial and passes the stored
   connection to `session.Accept`.
2. **Stale buffered connection.** If `Accept` fails (for example, the
   peer has already torn down the half-open connection while it sat in
   the buffer), `runOnce` reports the refusal (`reportInboundRefused`),
   closes the stale connection and returns an error. The normal backoff
   path applies.

<!-- source: internal/component/bgp/reactor/peer_connection.go — setInboundConnection, takeInboundConnection -->
<!-- source: internal/component/bgp/reactor/peer_run.go — runOnce takeInboundConnection path -->

### When a passive peer gets its listener

The start opens one listener per configured pair in `startMultiListeners`,
then records that the listeners have started (`Reactor.listenersStarted`).
`stopAllListeners` clears that record, and both the stop (`cleanup`) and an
aborted start (`abortStartup`) call it. `AddPeer` opens a listener for a
passive peer with a local address only while the record holds and the reactor
is not stopping:

| When `AddPeer` runs | Listener |
|---------------------|----------|
| During the config load, before the start | None from `AddPeer`: `startMultiListeners` opens it |
| After the listener pass, before the peer start barrier opens (the standalone start's plugin waits and announce delay, or borrow mode before `StartPeers`) | Opened now |
| While running | Opened now |
| After a stop or an aborted start | None |

When the pair has no listener, one is started. When the pair already has one
and the new peer carries an MD5 key, or replaces a peer that carried one, or
finds a password for its own address on the socket that no peer has any more, the
listener is rebuilt (`listenerPasswordStaleLocked`), because the key set is read
only when the socket is created (`newListenerFactory`). When the
listener cannot start, the peer is removed again and `AddPeer` returns the
listen refusal described below. A listener that waits for its address is no
failure: the peer stays, and the listener opens later. The peer itself starts only once the
reactor is running and the barrier has opened (`peersStarted`). Until then a
connection the listener accepts waits in the peer's inbound slot: the peer
has no session, so `acceptOrReject` stores it with `setInboundConnection`, and
only the peer's own run loop takes it.

A peer can leave before the barrier opens, and then it has no run loop to
take the connection and no cleanup to close it. Its owner takes the connection
with `takeUnstartedInbound`, so a held connection always has one of these
ends:

| What happens to the held peer | The connection it holds |
|-------------------------------|-------------------------|
| The barrier opens | The peer's run loop accepts it and sends OPEN |
| A reconcile replaces the peer under the same key, because a setting that costs a restart changed (the rebuild before `StartPeers` does this when a plugin's Stage 1 declaration changes the peer) | Moves to the replacement's inbound slot (`handHeldInbound`), which accepts it when the barrier opens. The neighbor sees nothing. If the replacement already holds a later connection, if its TCP-MD5 password is another one, or if the add fails, the held one is refused as in the next row |
| The peer leaves the configuration (a reload, `RemovePeer`, a dynamic member's removal) | Refused with Cease, Connection Rejected (RFC 4486 Section 4), then closed (`stopWithCease`, `rejectHeldInbound`) |
| The reactor stops, or its start is aborted | Closed with no NOTIFICATION (`Peer.Stop`, `abortStartup`). `StopForRestart` owes silence and shares that path, and no OPEN was exchanged, so the neighbor reads a failed TCP connection and retries |

A peer that is stopping and has no run loop stores no later arrival:
`setInboundConnection` answers `inboundPeerLeft` and leaves the connection
open. That covers the accept that looked the peer up just before it was
removed, and `routeInbound` then looks the peer up again.

### A connection that arrives while its peer is being replaced

A commit that changes a peer in a way its session cannot take removes the peer
and then adds it again. A reconcile removes every such peer before it adds one,
and each removal can wait on a Cease or on a plugin. The rebuild before
`StartPeers` does the same when a plugin's declaration changed the peer. A
replaced peer is in no map for that time, although its neighbor is configured
throughout.

The reconcile and the modify-peer operation therefore mark the address: the
removal begins the mark (`beginPeerReplacement`) and the addition ends it
(`endPeerReplacement`). The neighbor's address decides, so a peer that gets
another remote port is marked too. Two things read the mark:

- A connection from the neighbor's address waits for the end of the mark
  (`awaitPeerReplacement`) and is then attributed as if it had just arrived. It
  waits on the goroutine the listener gave it, and a stop of the reactor ends
  the wait.
- A dynamic group whose range covers the address creates no member there
  (`tryCreateDynamicPeerEligible`). A member would take the address, and the
  addition would then be refused. `create bgp peer` is refused for such an address
  too, as it is for any configured peer (`AddDynamicPeerWithGrant`).

The undo steps mark the same gap in the other direction. When the addition
fails, or when a later step of the commit does, the address stays marked until
the rollback has put the old peer back, and that peer takes the connection.

A commit can also replace a dynamic member with a configured peer at its address.
The removal gives back the member's place under `max-peers`, and the rollback does
not build the member again: its settings hold the AS and the chains that one
session learned, which a new peer would read as configured. The rollback ends the
mark, and the neighbor's next connection creates a member from the group, as for a
member the dynamic step removed.

A member that connected while the failed commit's groups were installed holds their
template, filter chains included. The rollback restores the previous groups last
and then removes each such member (`removeRefusedMembersLocked`), so a refused
configuration judges no more routes. The neighbor sees Cease, Other Configuration
Change (RFC 4486 Section 4), and its next connection is accepted under the restored
group, when that group covers its address. A connection that waited for a replaced
member is let go before the groups are restored, so it can end this way too. A
member from before the commit keeps its session, also one that an earlier accepted
commit built.
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- removeDynamicPeer, reconcileDynamicGroupsJournaled, removeRefusedMembersLocked -->
<!-- test: internal/component/bgp/reactor/dynamic_refused_groups_test.go TestRolledBackLoadRemovesTheMembersItBuilt, TestRolledBackLoadKeepsTheMembersOfAcceptedLoads -->
<!-- test: internal/component/bgp/reactor/dynamic_peer_idle_test.go TestRolledBackReplacementLeavesTheMemberToItsGroup -->

One connection waits for each peer, the one that arrived last
(`joinPeerReplacement`). A neighbor opens another connection when it gave up on
the one before, so the earlier one is closed as soon as a later one waits. This
is not collision resolution. RFC 4271 Section 6.8 says that "a connection
collision cannot be detected with connections that are in Idle, Connect, or
Active states", and no OPEN was exchanged on a connection that waits. The one
that stays meets Section 6.8 when the new peer takes it (`acceptOrReject`). The
earlier one is told Cease, Connection Rejected (RFC 4486 Section 4) before it is
closed.

A listening socket that Ze opens during the replacement still asks the neighbor
for its password. One commit can replace several peers, and the addition of each
peer with a password opens the listener again. Such a socket is opened for every
peer of its port, and for every peer that left it and is being replaced
(`listenSettingsLocked`). Their TTL stays on it too, so a GTSM neighbor does not
drop the SYN-ACK. A peer that the commit removes for good is not among them. The
end of the replacement takes the old password away again
(`settleListenersLocked`): when no peer holds the address any more, because the
rollback could not put the old one back, and when the new peer names no local
address, each listener whose password for that neighbor is wrong is opened again.
A peer that names its local address had its own listener opened by the addition,
so the end of the replacement opens only those of other ports: the port it left
can still have the old password. The other listeners of its own port refuse the
neighbor (`peerForListener`), and they can keep the old password. A later commit
that moves the peer to one of them opens it again
(`listenerPasswordStaleLocked`).

A connection does not reach the new peer when the commit changed the peer's
TCP-MD5 password, the port the peer listens on, whose sockets alone hold its
password, or its local address. The kernel checks the password when it accepts
the connection, against the socket that listens then, and nothing checks it
later. The old socket accepted this connection, so its sender never proved that
it knows the new password. RFC 2385 Section 2.0 says of the key that "it must be
known by both ends of the connection". Ze sends Cease, Connection Rejected,
closes the connection and reports it. The neighbor's next connection meets a
socket that has the new password.

The order of acceptance decides, and not whether the connection waited. The
accept loop gives each connection a number before it hands it on
(`Listener.SetHandlerSource`). An addition under another password records the
last number accepted before the peer's own password was on its socket
(`recordPasswordChangeLocked`), and a connection numbered up to there is refused
(`acceptedUnderAnotherPassword`). The rollback adds the old peer the same way,
so it compares the passwords in the other direction. A connection that the old
peer held before it started is compared too (`heldUnderAnotherPassword`).

A peer with no local address has no listener of its own, so its password is on
the listeners of other peers. When such a peer is replaced, the end of the
replacement records the number again for each listener it opens. When such a peer
is added and replaces nothing, no listener is opened: its password reaches them
only when something else opens them again, and until then an unsigned connection
from its neighbor is accepted and served.
`plan/release/fixes/spec-bgp-add-peer-listener-defects.md` (AC-6) owns that
defect.

The other settings of a listening socket need no such check. Ze has no TCP-AO.
The socket's TTL is the one it sends with (`listenTTLForListener`), so it admits
nobody. Ze chooses it when it opens the socket: 255 when a peer of the port
sends with TTL 255 (GTSM), and the system default otherwise. A socket that
another peer keeps open does not get 255 when a GTSM peer is added later, so its
SYN-ACK to that peer has the default TTL.
`plan/release/fixes/spec-bgp-add-peer-listener-defects.md` (AC-6) owns that
defect too. A lower TTL, such as `ttl { set 2; }` of a multihop
peer, is on that peer's own connection only. On the shared socket it would stop
the SYN-ACK to every neighbor further away. The lowest TTL a peer accepts is not on the listening socket: the session
sets it on the connection it takes (`tuneTCPConnectionForSettings`).

A peer whose run loop publishes a session while a connection is on its way to
the inbound slot would leave that connection unread, because `runOnce` empties
the slot only once. `reclaimInbound` takes it back, and `acceptOrReject` offers
it to the new session.

These windows stay. In each, the neighbor has to connect again:

| Window | What happens to the connection |
|--------|--------------------------------|
| A commit stops a peer and starts it again through separate remove-peer and add-peer operations (`decomposeBGPOperations`). It does so when the peer's local address changes, when the commit moves or removes the address the peer is bound to, when a peer moves to the remote address another peer had, when a peer is renamed, because peers are known by their name, and when router IDs move between peers | It finds no peer: the neighbor is told Cease, Connection Rejected, and the connection is closed. A dynamic group that covers the address can create a member, and the addition is then refused. A connection that meets the instant of the addition of a peer with a password is refused, although the password is the same |
| A commit closes the last listener of an address | The kernel resets what it had queued on that listener, and refuses each new connection until a peer opens the listener again |
| A listener is opened again for a password | The kernel resets what it had queued on it, for every peer of that listener |
| A commit removes a peer with a password for good, and other peers keep its listener | The socket keeps the password until it is opened again, and the kernel drops an unsigned connection from that address, also when a dynamic group covers it (AC-6 of the spec above) |
| The replaced peer had started, and held a connection in its inbound slot for its next session | `cleanup` closes it with no NOTIFICATION |
| A peer with no password is the only one on a listener with its own port, and the connection comes from another address than the configured one (`listenerPeerKey`) | It finds no peer: the neighbor is told Cease, Connection Rejected, and the connection is closed |

### What a refused connection tells the neighbor

A neighbor whose connection Ze accepts and then refuses reads one NOTIFICATION,
Cease, Connection Rejected (6/5), before the close. RFC 4486 Section 4 asks for
it, and gives a peer that is not configured locally as its example.
`refuseInbound` sends it:

| The connection | What the neighbor reads |
|----------------|-------------------------|
| From an address that no configured peer or dynamic group accepts | Cease, Connection Rejected |
| On another local address or port than the one the peer names | Cease, Connection Rejected |
| On a port whose socket does not hold the peer's TCP-MD5 password (`passwordOnAnotherPort`) | Cease, Connection Rejected |
| To a peer configured with `accept false` | Cease, Connection Rejected |
| To a peer that did not start, because its OPEN is too large | Cease, Connection Rejected |
| Accepted before the peer's TCP-MD5 settings took effect, or replaced by a later one | Cease, Connection Rejected |
| To a peer whose next session already has the winner of a collision | Cease, Connection Rejected |
| To a peer that is held down, or that waits for its local address (`refuseHeldInbound`) | Cease, Connection Rejected |
| That a session refused | The close alone: the session can have written to it already |
| While Ze stops | The close alone |

For a configured peer, Ze applies the peer's transport settings before it writes
(`tuneRefusedConnection`), so a neighbor with GTSM accepts the message. An
unknown sender has no settings. The write is one message with a deadline of 30
seconds. It runs on the goroutine that the listener gave this one connection, and
it holds no lock, so a neighbor that reads nothing holds up nothing else.

A message that cannot be written is not reported, because the neighbor can have
closed its end first. A refusal for the TCP-MD5 password is the exception: Ze
reports it under `doctor-bgp-pending-refusal-undelivered`.
<!-- source: internal/component/bgp/reactor/inbound_refusal_diagnostic.go — refuseInbound, inboundOutcome.tellsNeighbor -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go — tuneRefusedConnection, rejectConnectionAdmissionWithSettings -->
<!-- source: internal/component/bgp/reactor/peer_admin.go — rejectInboundConnection -->
<!-- test: internal/component/bgp/reactor/rfc4486_refused_connection_test.go TestOtherLocalAddressIsRejected, TestPasswordOnAnotherPortIsRejected, TestUnknownSenderIsRejected, TestAcceptFalseIsRejected, TestPeerWithATooLargeOpenRejectsConnection, TestRefusalsThatStaySilent, TestRefusalOfANeighborThatLeftIsNoFault, TestRefusalCarriesTheTTLOfThePeer -->

### What a refused connection tells the operator

`refuseInbound` and `reportInboundRefused` write one warning under
`doctor-bgp-inbound-refused`, with the remote address, the reason and the
command to run next. They cover a connection that no peer answers, and one that
a configured peer refuses before a session takes it.

| The connection | Warning | `show errors` event |
|----------------|---------|---------------------|
| Refused by a configured peer | At most one a minute for each peer | One with each warning |
| Refused by a peer configured with `accept false` | At most one a minute for each peer | None: the configuration asks for it |
| Refused by a peer the operator shut down (`shutdown`, `request peer <selector> disable`) | At most one a minute for each peer | None: the operator asks for it |
| Refused by a peer that waits for its local address | At most one a minute for each peer. The reason names the absent address as the cause | None: the peer shows `address-wait`, and `ze show doctor` reports it after one minute |
| Accepted before the peer's TCP-MD5 settings took effect | One for each such connection. The kernel drops the next attempts of a neighbor with a wrong password and tells Ze nothing, so this line is the one sign. The fix names the change the neighbor needs, and no password is printed. When the replaced peer had the same password and only the local address or port moved, the fix is where to connect now (`inboundMovedFix`). When the peer has `accept false` now, the fix is to look at the peer | One with each warning |
| Closed because the neighbor opened a later one while its peer was replaced | At most one a minute for each peer | None: the neighbor replaced it |
| From an address that no configured peer or dynamic group accepts | At most one a minute for all such addresses, so a scan of the BGP port cannot fill the log | None |

Each line counts the refusals its window swallowed. A stopping reactor reports
none of them. These closes write no such line:

- a connection that a later arrival displaced from the inbound slot
  (`setInboundConnection`)
- a held connection whose peer left the configuration (`rejectHeldInbound`)
- what `cleanup` closes when a peer stops
- an incoming connection that loses the collision decision or fails its own OPEN
  exchange (`handlePendingCollision`)
<!-- source: internal/component/bgp/reactor/peer_replacement.go — beginPeerReplacement, endPeerReplacement, joinPeerReplacement, awaitPeerReplacement -->
<!-- source: internal/component/bgp/reactor/reactor_api.go — reconcilePeersJournaled -->
<!-- source: internal/component/bgp/reactor/operation.go — replacePeerForOperation -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go — tryCreateDynamicPeerEligible -->
<!-- source: internal/component/bgp/reactor/peer_replacement_password.go — recordPasswordChangeInInstanceLocked, acceptedUnderAnotherPassword, heldUnderAnotherPassword -->
<!-- source: internal/component/bgp/reactor/peer_replacement_password.go — settleListenersInInstanceLocked -->
<!-- source: internal/component/bgp/reactor/reactor.go — listenSettingsLocked, reopenListenerInInstanceLocked -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go — AddDynamicPeerWithGrant -->
<!-- test: internal/component/bgp/reactor/listener_password_test.go TestListenerKeepsThePasswordsOfThePeersBeingReplaced, TestEndedReplacementLeavesNoStalePassword, TestPeerThatMovedPortLeavesNoPasswordBehind, TestUnsignedConnectionIsDroppedWhileTwoPeersAreReplaced, TestCreatedPeerLeavesAReplacedAddressAlone -->
<!-- source: internal/component/bgp/reactor/listener.go — SetHandlerSource -->
<!-- source: internal/component/bgp/plugin/operation.go — decomposeBGPOperations -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go — routeInbound, acceptOrReject, listenerPeerKey -->
<!-- source: internal/component/bgp/reactor/peer_connection.go — setInboundConnection, reclaimInbound -->
<!-- source: internal/component/bgp/reactor/inbound_refusal_diagnostic.go — reportInboundRefused, reportUnknownInbound, refuseInbound -->
<!-- test: internal/component/bgp/reactor/peer_replacement_test.go TestInboundDuringPeerReplacementReachesTheNewPeer, TestReplacedPeerKeepsItsAddress, TestFailedReplacementKeepsTheAddressUntilTheRollback, TestLaterInboundTakesThePlaceOfAnEarlierOne -->
<!-- test: internal/component/bgp/reactor/peer_replacement_password_test.go TestReplacedPeerPasswordDecidesTheWaitingConnection, TestLateConnectionUnderTheOldPasswordIsRefused, TestRollbackRefusesAConnectionAcceptedUnderTheNewPassword, TestHeldInboundIsRejectedWhenThePasswordChanged -->
<!-- test: internal/component/bgp/reactor/inbound_refusal_diagnostic_test.go TestInboundRefusalReportsOncePerWindow, TestInboundRefusalThatIsNoFaultRaisesNoEvent -->

### What a refused listener tells the operator

Every BGP listening socket is born in `startListenerForAddressPortInInstance`,
so every route that opens one reports the same refusal when the kernel refuses
the bind: the start, `AddPeer` (a reload, a config operation, an API call), a
dynamic group a reload added, and an address the kernel reported added. The
refusal is an operator error built by `network.ListenError`. Its first line
names the configured address and port and what configured them
(`listenOwnerInInstance`: the peer by its name, else its address; a dynamic
group or its member by the group; prefixed with `network instance <name> ` for
a named VRF; the first in sort order and a count of the rest when several share
the listener). Named-instance listeners wrap `vrffollow.Listener` so a missing
or recreated VRF device waits cleanly, re-applying TCP-MD5 keys and GTSM listen
TTL on every open, and reports `doctor-bgp-listener-down` naming
`network instance <name>` and the VRF device while waiting. Its why and its fix
follow the kernel's answer:

| The kernel's answer | Why | Fix |
|---------------------|-----|-----|
| Permission (`EACCES`, `EPERM`) on a port below `net.ipv4.ip_unprivileged_port_start` (1024 by default) | Only a process that holds `CAP_NET_BIND_SERVICE` can listen there | `privilege.CapabilityRemedy("CAP_NET_BIND_SERVICE")`: the systemd repair only when Ze established that it runs under the ze service, else the capability for the ze process |
| Permission on a port at or above that start | The capability is not the cause: a security policy (SELinux, AppArmor, a cgroup BPF program) refused the bind | `sudo journalctl -k -g denied` |
| Permission, and the start cannot be read | The port may need `CAP_NET_BIND_SERVICE`; the refusal says it could not read the start rather than asserting it | The capability remedy |
| Address in use (`EADDRINUSE`) | Another socket holds the address and port | `sudo ss -ltnp 'sport = :<port>'` |
| Address not available (`EADDRNOTAVAIL`), not on its way, and exactly one address of the router is in the network of the peer's `connection remote ip` | No interface holds the address, the addresses the router has with their interfaces, and which one faces the peer | `set bgp peer <name> connection local ip <that address>` |
| Address not available, not on its way, and no address or several are in that network | The same list, and `show interface` as the command to check with | `set bgp peer <name> connection local ip <address>`, with the value left open |
| Address not available, not on its way, and several peers share the listener | The same list and check | Add the address to an interface, or configure an address that an interface has |
| Anything else | The kernel refused the socket | `ze doctor` |

An address that an interface has and the kernel refuses is a fourth case: an IPv6
address that another host on the link has too. The refusal names the interface and
that cause, and proposes no other address of the router, which would hide it. An
address that came between the bind and the read is said to be there now.
A listener that waits proposes none either, and does not read the address table.

Ze never proposes an address it guessed: only an address in the peer's own
network is certain. The addresses are those of the network instance the socket
opens in, without loopback and link-local ones unless the configured address is
one, and at most eight are named with a count of the rest. `internal/core/network`
knows no BGP path. The reactor passes the path of the setting and the peer's remote
address in the `ListenSite`, and a group's path when the peer is in one. A dynamic
group has no single remote address, so its value stays open.

The start and `AddPeer` return the refusal, so it reaches the operator as the
start failure or the reload refusal: `bgp: start reactor: cannot listen on
192.0.2.1:179 for bgp peer upstream1`, then the why with the kernel's answer,
then the fix on its own line. A dynamic group added by a reload and an address
added by the kernel report a bind refusal in the reactor log. A failed MD5
listener rebuild also logs the refusal because the remaining peers still
need the shared listener. These entries use `doctor-bgp-listener-down`.

One refusal is not returned. When no device holds the address, and the interfaces
still owe it or IPv6 duplicate address detection still runs on it, the listener
waits. The start and the reload succeed, and the peer stays. Ze logs one warning
under `doctor-bgp-listener-down`, and `ze doctor` reports the listener under that
code, with what it waits for, until it opens
(`docs/architecture/bgp/interface-event-reactions.md`, "A listener waits for an
address that is on its way").

`ze doctor` reports the same refusal before a start
(`docs/architecture/doctor-and-health-checks.md`, the `listeners` check).

<!-- source: internal/core/network/listen_error.go — ListenError, ListenSite, UnprivilegedPortStart, permissionRefusal -->
<!-- source: internal/core/network/listen_address.go — addressRefusal, heldRefusal, addressFacing, bindableAddresses -->
<!-- test: internal/core/network/listen_address_test.go TestAddressRefusalSetsTheOneAddressFacingThePeer, TestAddressRefusalNeverGuessesAnAddress, TestAddressRefusalReadsTheInstanceOfTheListener -->
<!-- test: internal/component/bgp/reactor/listen_refusal_address_test.go TestListenRefusalNamesTheSettingOfThePeer -->
<!-- source: internal/component/bgp/reactor/listen_refusal.go — listenRefusalInInstance, listenWaitRefusalInInstance, listenClaimsInInstance, listenOwnerInInstance, peerListenOwner, logListenRefusal -->
<!-- source: internal/component/bgp/reactor/instance.go — vrfListenerFactory, vrfListenerWaitFindings -->
<!-- test: internal/component/bgp/reactor/vrf_reactor_test.go TestClientSessionFollowsInstance, TestSingleReactorIsolatesOverlappingVRFs, TestPeerOfInstanceIsDormantWithoutItsAddress -->
<!-- source: internal/component/bgp/reactor/listen_wait.go — listenerWaitForInInstance, awaitAddressInInstanceLocked -->
<!-- test: internal/component/bgp/reactor/reactor_listener_owed_test.go TestListenerWaitsForOwedAddress, TestListenerRefusesUnownedAddress -->
<!-- source: internal/component/bgp/reactor/reactor.go — startListenerForAddressPort -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go -- Reactor.addPeerLocked -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go — installDynamicGroupsLocked -->
<!-- source: internal/component/bgp/reactor/reactor_iface.go — handleAddressAdded -->
<!-- test: internal/core/network/listen_error_test.go TestListenErrorPermissionBelowUnprivilegedStartNamesTheCapability -->
<!-- test: internal/component/bgp/reactor/listen_refusal_test.go TestStartListenerRefusalNamesAddressPortOwnerAndCapability -->
<!-- test: internal/component/bgp/reactor/listen_refusal_test.go TestAddPeerListenerRefusalNamesAddressPortOwnerAndCapability -->
<!-- test: internal/component/bgp/reactor/listen_refusal_test.go TestAddPeerMD5RebindRefusalLogsRetainedListenerFailure -->

<!-- source: internal/component/bgp/reactor/peer_inbound_held.go — takeUnstartedInbound, adoptHeldInbound, handHeldInbound, rejectHeldInbound -->
<!-- source: internal/component/bgp/reactor/reactor_api.go — reconcilePeersJournaled, heldInbound -->
<!-- source: internal/component/bgp/reactor/peer.go — Peer.Stop, stopWithCease -->
<!-- source: internal/component/bgp/reactor/reactor.go — startMultiListeners, stopAllListeners, abortStartup, cleanup, newListenerFactory, Reactor.listenersStarted -->
<!-- source: internal/component/bgp/reactor/reactor_peers.go — addPeerLocked listener block -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go — acceptOrReject -->

## Collision resolution (RFC 4271 §6.8)

An admitted incoming connection has its own Session and FSM, even while the peer already
has an outgoing connection. `setPendingConnection` reserves one pending slot;
`handlePendingCollision` constructs that connection through `Peer.newIncomingSession`
and starts its local OPEN lifecycle. With DelayOpen zero it sends its own OPEN
before waiting for the remote OPEN. With DelayOpen enabled it owns an independent
timer and proposal. A remote OPEN or that timer's expiry releases its local OPEN.
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision -->
<!-- source: internal/component/bgp/reactor/peer_session_factory.go -- newIncomingSession -->

Admission is bounded to one pending incoming exchange per peer. Additional
arrivals during that exchange, its joined refusal or a reserved handoff are
refused before a Session is constructed. This is a capacity policy. RFC 4271
Section 8 makes the FSM conceptual and requires the same externally visible
behavior; a refused socket's lack of a Session is not itself a conformance gap.
The admitted-connection controls check its OPEN exchange and failure isolation.
An excess arrival while the pending exchange or its joined retirement owns
capacity receives Cease / Connection Rejected (6/5), then closes, before OPEN.
This admission refusal is distinct from the OPEN-based collision loser below.
An arrival during a reserved handoff receives the same Cease. A shutdown closes
in silence.
<!-- source: internal/component/bgp/reactor/peer_connection.go -- setPendingConnection -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- acceptOrReject -->

The incoming candidate does not publish a second peer-up event. If the existing
session is OpenConfirm, collision resolution compares identifiers under Section
6.8. If it is Established, the completed incoming OPEN causes rejection with
Cease / Connection Collision, and the established session remains in place,
with one exception. If the peer advertised Graceful Restart for an address
family on the established session, the new connection is accepted and the
established one is closed (RFC 4724 Section 4.2).
An incomplete or failed incoming OPEN cannot retire that established session.
<!-- source: internal/component/bgp/reactor/session.go -- detectCollision, peerAdvertisedGRFamilies -->

Plugin OPEN validation is provisional until that incoming connection is
selected. Validators check policy without publishing peer-scoped learned state,
so a refused connection cannot replace the incumbent's learned BGP role or
change its export policy. Selection replays the exact retained OPEN pair once
after old-epoch cleanup and before peer-up or route delivery. A refusal from
that replay, an expired original HoldTimer budget, or a closed socket prevents
adoption; waiting for a plugin cannot renew the connection's deadline.

Decoded sent and received OPEN events follow the same selection boundary.
A private connection retains at most its first actual OPEN in each direction,
so its rejected or losing exchange cannot replace the incumbent's learned
families, capabilities or restart state. Selection publishes those observed
bodies once, in their original callback order, before peer-up. A prepared OPEN
that has not yet been sent is not an observation: a remote-first DelayOpen
handoff publishes only the received OPEN, then its ordinary advance sends and
publishes the local OPEN. Wire capture and physical OPEN counters continue at
the actual read and write sites, including rejected exchanges. Decoded replay
adds no wire counter and performs no wire write.
<!-- source: internal/component/bgp/reactor/session_open_publication.go -- privateNegotiationEpoch.messageCallback, observedOpen.publish -->
<!-- source: internal/component/bgp/reactor/session_open_admission.go -- selectNegotiationEpoch -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- adoptIncoming -->
<!-- source: internal/component/bgp/plugins/role/role.go -- applyValidateOpen -->

An OpenSent incumbent whose remote identifier is unknown outside the protocol
is retained while the independent incoming handshake progresses. The incoming
connection can reach Established without receiving an OPEN on the outgoing
connection. Its selection then retires an incumbent still in OpenSent with
Cease / Connection Collision. If the incumbent progressed meanwhile, the
handoff rechecks the OpenConfirm or Established rule. This follows BIRD's
`bgp_rx_open` handling of another OpenSent connection; it does not add FRR's
earlier identifier comparison to that state.

A pending OPEN whose outer parameter framing cannot be decoded receives OPEN
Message Error (2/0), and only that pending connection closes. A correctly
decoded OPEN that loses collision resolution retains Cease / Connection
Collision (6/7).
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision, resolveIncoming -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- rejectPendingConnection -->

If TCP socket preparation, the rejection's write deadline or the rejection
write fails, Ze still closes only the pending connection. A preparation failure
does not prevent the subsequent rejection attempt. One warning and a
`doctor-bgp-pending-refusal-undelivered` event name the endpoint, failed
operation and cause. The daemon's `show doctor` and `show errors` retain the
event; `ze show bgp peer` is the next inspection step. A rejection whose
preparation and write both succeed raises no delivery-failure event.
<!-- source: internal/component/bgp/reactor/pending_refusal_diagnostic.go -- reportPendingRefusalFailure -->
<!-- source: internal/component/bgp/reactor/register_diagnostic.go -- init -->

Connect and Active use the same bounded slot while DelayOpen holds an OPEN-less
incumbent. An incoming OPEN that wins there closes the held loser immediately,
with Event 23 and no NOTIFICATION. The incoming candidate retains its own local
OPEN state; it is not installed in a second fresh Session. The first-OPEN reader
has a ReceiveHoldTime deadline (90 seconds if configured hold is zero). Expiry
closes only that candidate, including while it waits for a shared read buffer.
Shared-pool exhaustion is backpressure on both incoming read rails: the same
connection resumes its unread frame when a buffer returns. The wait never
renews the first-OPEN deadline or repeats the OPEN exchange. Its read deadline
is cleared after a complete OPEN; the candidate's original protocol timers
continue to bound the handshake.

An UPDATE received before Established never enters the received-UPDATE callback
or consumer queue, on either selected reader or either private candidate reader.
Connect and Active reject it through their existing silent connection teardown;
Idle ignores the event without publishing its body. A private handshake therefore
cannot withdraw a useful incumbent's route by borrowing the Peer address. A
legal UPDATE on the Established incumbent remains deliverable.

Selection stores a typed inbound receipt and signals `inboundNotify` before
closing the incumbent. The Peer loop first completes incumbent cleanup, then
joins the candidate's previous reader and cancellation bridge and adopts that
same Session. Its buffered reader, original proposal, FSM and timer ownership
survive the transfer. A buffered OPEN is processed once; an already processed
handshake publishes its negotiated and established effects once. Adoption sends
no duplicate OPEN or KEEPALIVE. Wire observers retain the actual original bytes.

After incumbent cleanup, publishing the selected Session also publishes its
validated remote Identifier from either candidate receipt. This includes a
candidate whose OPEN still needs advancement: it keeps the original validated
receipt rather than validating again.
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- candidateOpen, candidateReady -->

The shared Session factory installs all writer and timer callbacks and route
inputs. Each connection owner installs its optional capture input before TCP.
These inputs stay
unchanged through adoption, so periodic KEEPALIVE and SendHold actions cannot
race a replacement callback. Selection-sensitive notification hooks preserve the incumbent's facts, and
timer-display hooks publish for the selected connection; OPEN wire counters
include admitted candidates too. Adoption changes only the FSM publication callback,
under a short, scoped `openMu` hold after delivery and its down finalizer exist.
It replays publication effects without replaying FSM events or resetting timers.
An incoming FSM that expired before adoption is retired instead of restarted;
its private establishment does not announce a peer-up or await an unpublished
down. Its failed attempt still updates the peer-owned ConnectRetryCounter.

Protocol capture records a candidate's original input before selection, using
the existing bounded queue and configuration-event registration. Its worker
waits without owning a file. After incumbent cleanup has joined the old capture,
selection permits the same worker to open the next file and drain that input,
retaining the original header and timestamps. Closing a selected input drains
it even if its worker has not yet processed the selection; closing an
unpublished input discards it without touching the incumbent's file. The
capture sink is never replaced, and the single-file and one-backup disk budget
is unchanged. The initial candidate OPEN crosses the normal Session tee once.

Capture admission is also scoped to this exact Peer's reactor membership.
The shared removal operation deletes the Peer and joins its registered
capture workers under the same lock that admits factory registration. A
factory that started earlier cannot register after that cut. API removal,
reload, dynamic removal and rollback therefore release the capture namespace
before any replacement Peer at the address can publish its own input.
<!-- source: internal/component/bgp/reactor/peer_removal.go -- removalLocked -->
<!-- source: internal/component/bgp/reactor/capture_pending.go -- protocolCapture, pendingSessionCapture, captureSelection, prepareSessionCapture -->
<!-- source: internal/component/bgp/reactor/capture_replay.go -- sessionCapture -->

The inbound variants distinguish an ordinary socket, an externally buffered
OPEN, a candidate with an unprocessed OPEN and a candidate whose handshake has
progressed. Their common socket accessor never reconstructs a connection. The
single pending slot and single inbound slot each own at most one socket and an
OPEN buffer of at most 4096 octets. A rejected candidate changes to a closing
receipt before its NOTIFICATION is written. It no longer reports an active
pending exchange, but the same admission remains occupied until its socket,
bridge, timers, identifier claim and capture have been retired. A blocked
refusal cannot admit further candidate Sessions. Only then is the gate released
for the next arrival. `collisionHandoff`, guarded by the Peer
mutex, reserves the selected Session from selection through installation.
Taking the slot does not release that reservation. A third arrival is told
Cease / Connection Rejected before any OPEN and cannot occupy it, including
while the selected candidate is already OpenSent. A handoff whose recheck rejects the candidate
takes back only its own still-owned receipt. Shutdown seals incoming admission, closes owned
sockets and joins the incoming reader, cancellation bridge and handoff workers
before clearing peer statistics or releasing remaining identifier claims.

<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- inboundConnection, incomingCandidate, handlePendingCollision, resolveIncoming, finishIncomingHandoff -->
<!-- source: internal/component/bgp/reactor/peer_session_factory.go -- newSession -->
<!-- source: internal/component/bgp/reactor/peer_connection.go — setPendingConnection, storeInboundLocked, takeInboundConnection -->
<!-- source: internal/component/bgp/reactor/peer_run.go — runOnce, cleanup -->
<!-- source: internal/component/bgp/reactor/session_delay_open.go -- closeHeldForCollision -->
<!-- source: internal/component/bgp/reactor/peer_connection.go -- finishCollisionHandoff -->

## Delivery channel (per-peer async message delivery)

`runOnce` creates a buffered `p.deliverChan` and a long-lived worker
goroutine that drains batches of `deliveryItem` and calls
`reactor.messageReceiver.OnMessageBatchReceived`. The batching
amortizes subscription lookup and format-mode computation across
multiple UPDATEs.

The peer mutex guards publication and clearing of the channel pointer.
Message observers capture it with the selected Session pointer under the same
read lock; delivery and shutdown use their captured channel.

Key properties:

- **Channel + worker, not per-event goroutine.** One goroutine per
  peer, not one per UPDATE.
- **Batch drain via `drainDeliveryBatch`.** The worker reads one item,
  then grabs everything else that is currently queued without blocking,
  and processes them as one batch.
- **Panic recovery** around the worker loop. On panic, the goroutine
  logs the stack, closes `deliveryDone`, and exits. `runOnce` waits
  on `<-deliveryDone` before returning, so shutdown is deterministic.
- **Drain on session exit.** After `session.Run` returns, `runOnce`
  closes `p.deliverChan` and waits on `deliveryDone`. The worker
  processes any remaining buffered items and exits.

<!-- source: internal/component/bgp/reactor/peer_run.go — runOnce delivery channel setup, drain, and worker goroutine -->

A received NOTIFICATION waits for the earlier accepted UPDATEs to reach the
observer queues before its synchronous callback runs. This terminal-only wait
uses the session's receive-publication frontier and the peer context. KEEPALIVE
stays synchronous without this wait, so UPDATE delivery does not delay its
HoldTimer restart. One wait does: while a plugin is told of a running session,
the read loop stops at the next UPDATE, and a KEEPALIVE behind that UPDATE is not
read ([process protocol](../api/process-protocol.md)). If publication fails or the
wait is canceled, Ze skips only the NOTIFICATION observer event. The session still processes the NOTIFICATION,
logs its decoded reason, stops its timers, closes the socket, and reaches Idle.
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyOneMessage -->
<!-- source: internal/component/bgp/reactor/receive_publication.go -- holdReceive, acceptedReceive -->
<!-- source: internal/component/bgp/reactor/session_read.go -- processMessage -->
<!-- source: internal/component/bgp/reactor/session_handlers.go -- handleNotification -->

`doctor-bgp-received-notification-skipped` records that historical observer gap
in the bounded report bus and at WARN. It does not claim that UPDATE delivery
failed: cancellation can race a completed frontier. Run `ze show errors` to
inspect the cause retained with the event.
<!-- source: internal/component/bgp/reactor/received_notification_diagnostic.go -- reportReceivedNotificationSkipped -->

### Captured-session admission stops

`Session.PauseAdmission(ctx, reserve)` returns an owned receipt only after no
semantic admission is active. Its claim closes the gate before policy evaluation
and publication in both readers, including coalesced flushes and standalone
`ReadAndProcess`. The admission mutex is released before invoking callbacks;
already-admitted asynchronous delivery and forwarding can drain independently.
The receipt does **not** prove that those downstream consumers have applied their
work: their coordinator still needs publication, application and writer receipts.

An idle or partial socket read does not delay acknowledgement. Admission does not
interrupt `ReadFull` or install a read deadline: partial header/body bytes remain
in the existing reader and pool buffer. A complete packet waits before semantic
processing, alongside at most the existing bounded coalesced batch. Release
continues that same processing once, without copying to a new queue, discarding
messages, closing TCP, or changing negotiated capabilities.

The caller MUST supply a transaction deadline and a positive abort/resume
reserve. `Deadline()` is the work deadline: the earlier of that deadline and the
actual armed HoldTimer expiry, minus the reserve. `CompletionDeadline()` exposes
the captured hard bound **before** that subtraction, for bounded compensation,
finalization and resumption. Neither bound moves when ordinary traffic restarts
the HoldTimer. `Check()` judges the work deadline and remaining reserve;
`CheckCompletion()` permits cleanup to use the reserve, but still refuses
session loss, a released receipt, an expired/unarmed timer, or the hard deadline.
A disabled HoldTimer uses the transaction deadline, not an unlimited budget.

Acquisition cancellation releases only its own claim. A successful receipt MUST
be checked before mutation and explicitly released after compensation or
finalization, including failed cleanup. Expiry reports failure; it never
automatically resumes tentative policy. The HoldTimer still expires normally
and outgoing KEEPALIVEs continue.

`Pause`/`Resume` retain their idempotent public backpressure claim, without
acknowledging in-flight processing. `Resume` cannot release an admission receipt;
each receipt releases only its own claim on the captured `Session`, never a
replacement found through a peer lookup. Real session loss wakes the gates and
refuses subsequent receipt checks without manufacturing a DOWN/UP transition.
Terminal completion wakes both running and standalone readers. `closeConn` wakes
the gates after socket retirement, as its last step, with no session lock held; the
writer-retirement path does the same after closing the failed transport. The
HoldTimer path wakes them after its NOTIFICATION attempt and terminal FSM event.
Close-reason publication is not terminal completion: even if all pause owners
release while a NOTIFICATION is pending, both reader gates wait for completion
before returning the stored cause. Otherwise a reader could close the socket
before the teardown producer sends its notification. Receipt checks may report
the impending loss to the coordinator, but cannot turn that report into a
premature reader exit.

### Configuration restore admission

Live restore selects peers from both the running and candidate import policies.
The selection follows a configured peer's identity across reconnection and
covers members of an affected dynamic group before they establish, including
groups added by the candidate. An existing session's receipt carries its
HoldTimer budget. The earliest receipt bounds the restore and retains time for
compensation. Before the firewall can switch, the reactor drains the affected
receive frontiers, subscriber application and the resulting destination writes. It does
not drain a change that waits behind the replay fence of a client: the running policy
admitted that change, and it leaves when the fence falls.

A replacement can continue its handshake. Its UPDATE waits at admission until
the coordinator confirms the selected policy. If the outcome stays uncertain
through the completion deadline, the coordinator stops the affected sessions
and keeps their import gate closed while recovery establishes the selected
policy. Unaffected peers continue processing UPDATEs during both paths.
<!-- source: internal/component/bgp/reactor/restore_admission.go -- HoldRestoreImports -->
<!-- source: internal/component/bgp/reactor/session_flow.go -- beginFrameAdmission -->

### In-place import invalidation (RFC 8212 D-2)

A reload that removes an Established session's last accepting import policy
keeps the session. `Peer.importDecisionFalls` compares the effective
import decision before and after the swap (`filterapi.Policy.AcceptsAtEnd`
on what the swap publishes), whatever the session type, so a change that keeps
the same decision triggers nothing. A candidate the operation could only build
from its config leaves (no config file to resolve it from) carries no filter
chain, so its decision is unknown: a swap that would deliver it over an
accepting policy is refused, never guessed.

Establishment joins the swap's boundary. `swapImportFalling` takes the peer's
`establishGate` and reads its state: a peer that is not Established admits
nothing, so the rejecting policy is published under the gate, with no epoch
change and no owner call, and `enterEstablished` (the FSM's Established
transition) waits for the gate before the first UPDATE is read. Such a peer can
still have paths its previous session admitted: Graceful Restart and LLGR keep
them in bgp-rib, stale and eligible. Once the policy is published,
`purgeRetained` announces the end of their retention and waits for its
subscribers, as for a departed AS ("The AS a dynamic member learned"), then runs
bgp-rib's hidden `request bgp rib purge-retained <peer>`, which
deletes them, ends their restart cycle, withdraws every copy sent and re-elects, as
the restart timer's expiry would; with no RIB command registered nothing is
retained. A refusal names the operator's `purge-stale` as the repair. The purge
is not undone by a rollback: the peer's next session sends those routes again.

A swap also ends the retention that the new settings no longer permit. A plugin
that retains paths under a per-family setting registers its configuration path and
the lowest stale level such a path has (`retention.MustRegisterSetting`), so the
engine names neither. `PeerSettings.RetentionScopes` holds the families the
configuration lists there. `swapPeerJournaledWithGraphDiff`, which every swap goes
through, compares them, publishes the settings, and calls `endWithdrawnRetention`
for the families that left. It takes the steps of `purgeRetained` for those families
alone: the event names the setting and the families, and
`request bgp rib purge-retained <peer> <family> <level>` leaves the paths below that
level, which are in their ordinary Restart Time. This happens whether or not another
peer keeps the setting, and before the commit's acceptance releases the export
reconcile (`CompleteExportReconcileTx`), which would offer the paths to every
neighbor through chains the plugin's filter can have left. A failed purge refuses
the commit (`withdrawnRetentionRefusal`), and a rollback does not bring the paths
back. The purge and the question whether paths are still retained both run in the
network instance of the peer, because bgp-rib keeps one store for each. In a named
instance a section reload replaces a changed peer instead of swapping it, and
`SetDynamicGroupsInInstance` closes a member whose group no longer permits what it
did, so there the removal ends the retention.
<!-- source: internal/component/bgp/reactor/retention_withdrawn.go -- withdrawnRetention, endWithdrawnRetention, withdrawnRetentionRefusal, keepsRetention -->
<!-- source: internal/component/bgp/reactor/retained_purge.go -- retainedPurge, wholePurge -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- swapPeerJournaledWithGraphDiff, hotSwappableSettings -->
<!-- source: internal/component/bgp/retention/scope.go -- MustRegisterSetting, ScopesIn, Withdrawn -->
<!-- test: internal/component/bgp/reactor/retention_withdrawn_test.go TestLongLivedRemovalWithdrawsTheRetainedRoutes, TestLongLivedRemovalLeavesTheRestartTime, TestLongLivedRemovalInANetworkInstance -->

An Established
peer takes the coordinator (`source_policy_reload.go`), which runs inside the
BGP operation journal:

| Step | When | What happens |
|------|------|--------------|
| Prepare | before the journal apply, nothing published | the source-policy owners are captured from the delivery graph (the processes granted the peer's received UPDATEs), in their registered dependency order with ties broken by name; a capture with a forwarder (an owner declaring `FencesLiveForwards`) but without the process holding the sent inventory (the RIB recovery owner) is refused, because nobody would withdraw the copies the forwarder sent; `PauseAdmission` with a one-second abort/resume reserve; the receive-publication cut is awaited; a session replaced meanwhile refuses the change (it holds no pause); each owner gets `prepare` with the captured peer address, peer owner, session generation, policy epoch, receive frontier and template generation |
| Apply | journal apply | the settings are published, the epoch advances (E1) and the source's invalidation window opens under it, the writer of every Established peer of the source's network instance is joined (what its forward worker can write now, then `writeMu`; the join does not wait for what a hold keeps in the client's queue, which the worker [judges later](../forward-congestion-pool.md#a-change-of-the-import-policy-and-what-waits)), each owner in turn gets `apply` with E1, with the validation-change subscribers drained after each, then the downstream settles (below) |
| Commit check | operation commit | `Reactor.CheckSourcePolicyTx` refuses a commit whose receipt work deadline has passed, so the transaction rolls back |
| Abort before apply | a failed owner prepare, or apply refused before it advanced the epoch (budget exhausted, publish failed) | the previous settings are restored if any were published; the epoch does not move and no window opens, so an owner's re-send stamped with the unchanged epoch stays current; each prepared owner, and the owner whose prepare failed (its call may have timed out after it pinned), gets `abort` with target zero and only releases its pins; an owner that never prepared answers it as done; nothing downstream to settle |
| Abort | journal undo after apply advanced the epoch: a later apply failure, a rolled-back commit, or outer compensation | the previous settings are restored, the epoch advances again (E2) and the window records that this abort issued it, writers are joined, each prepared owner in turn gets `abort` with E2, with the validation-change subscribers drained after each, the announcements that waited for the outcome are released under E2 once each owner answered, with an error or without ([why not earlier](../forward-congestion-pool.md#a-change-of-the-import-policy-and-what-waits)), then the downstream settles (below); input stays paused and the receipt is kept, because the rest of the rollback (section-owned filter definitions included) has not run yet |
| Resume after abort | `config-complete` rejected for the transaction, sent after the whole rollback | the receipt is released, so the first resumed UPDATE is evaluated under the restored config. A rollback inside the transaction gets this receipt from `runTxCoordinator` once `Execute` returns; an outer rejection gets it from `restoreReload` after the section restore. If none arrives by the receipt's completion deadline, a timer releases the pause, logs the expiry, and the late receipt reports it |
| Undo on rejection | `config-complete` rejected while an operation journal of the transaction is still recorded | the BGP plugin rolls those journals back first, last operation first (`completeBGPTransaction`), so each invalidation is aborted with its settings restore before the receipt below resumes input; no journal outlives the receipt |
| Rejection without undo | `config-complete` rejected for an invalidation no journal undid | the published import policy decides (`rejectNotUndone`): while it still rejects, the owners get `finalize` and the receipt reports that the rejected transaction's policy stays in effect, because restoring eligibility would admit the routes under a rejecting policy; only an accepting published policy lets the abort restore them |
| Finalize | `config-complete` accepted | each owner gets `finalize`, bounded by the receipt's own deadline and the session's live HoldTimer expiry, never by the operation's apply deadline, which a slow accepted reload has passed; then the receipt is released, which closes the window, drops its released receipts and has the forward workers drop the announcements that waited |

**Downstream settle.** An owner recomputes best paths before it answers
`apply` or `abort`, and publishes each change as a RIB best-change and a
redistribution route change; `bgp-adj-rib-in` publishes an eligibility change
as a validation change, which `bgp-rib` answers with best changes. A subscriber
running as a plugin process receives those events queued and may write to
destinations in answer, so after the owners the coordinator drains every
process subscribed to the three events, validation changes first
(`DrainEventSubscribers`, `process-protocol.md`), then joins the destination
writers again. It does not wait for a recovery round a destination owes: the
round writes later, and the epoch fences refuse any write it admits under a
superseded import policy. Nor does it wait for a relay that a client's replay fence
holds, which is queued in order behind what the client is owed. The withdrawal of a copy
that `bgp-rib` recorded as sent does not wait behind that fence
([what a bound write waits for](../api/process-protocol.md#what-a-bound-write-waits-for)).
A drain or join that misses the deadline fails the apply, which
then aborts, or reports the abort as incomplete compensation. Engine-side
subscribers write inside the emit, before the owner answers, so the join alone
settles them.

**A route of a peer-up replay does not fail the change.** A replay toward another client
can have read a route of the source before the apply. The engine refuses that route,
because it names the epoch before the change. `bgp-rs` and `bgp-rr` keep the replay owed,
and its repeat reads what the change left. `bgp-rs` passes over a refused withdrawal, and
a refused announcement of a validation change, in the same way. It still fails the phase
for the refused announcement of any other offer.
<!-- source: internal/component/bgp/plugins/rs/source_lifetime.go -- settledOutsidePolicyChange, failReplay -->
<!-- source: internal/component/bgp/plugins/rr/replay_run.go -- replayRun.failed -->
<!-- source: internal/component/bgp/reactor/relay_original_source.go -- originalRelayFactsInInstance -->
<!-- test: internal/component/bgp/plugins/rs/replay_policy_change_test.go TestReplayDoesNotFailThePolicyChange -->
<!-- test: internal/component/bgp/plugins/rs/removed_path_policy_test.go TestRemovedPathDoesNotFailThePolicyChange -->

The receipt is released exactly once, on every path, failure included. A
failed owner call during apply aborts at once; a failed abort is reported as
"compensation incomplete" naming the owner, never as a rollback, and the
advanced epoch stays. Owners own the destination writes for invalidation and
restore, and among them `bgp-rib` alone writes: its sent inventory holds the
copies the forwarders sent, which only settle their own pending work. The only adj-out work of the coordinator is bookkeeping: a release
closes the window, then drops the receipts destinations kept for the abort
restore (`docs/architecture/bgp/structural-forwarding.md`, "Receive validation and cache changes"), and writes
nothing to the wire. A second
transaction that touches a peer whose invalidation is still open is refused.
The BGP decomposer collects the import layers of each named peer from the
BGP root, its group and its own `filter import`. A change in those layers
emits a modify-peer for that peer, including when only its group changed.
If the commit also moves its bound address, the peer takes the new policy
when its replacement starts. The rest of
the same commit (another group's hold-time, the `router-id`, a dynamic group) reaches the reactor as one
`reconcile-peers` operation ordered after those modify-peers, under its own
journal, so a mixed commit applies whole and rolls back whole
(`transaction-protocol.md`, "Decomposition ownership"). The
section-path journal (`ReconcilePeersWithJournal`, internal
Reload/ApplyConfigDiff) carries no transaction, so a change that still reaches
it is refused there before anything is published, with an error saying to
commit the import change on its own and to report a repeat as a defect.

A dynamic group's template edit takes the same transitions through
`swapPeerJournaled`. The dynamic step judges each swap's refusals while it
plans under the reactor lock (`refuseImportSwapEarly`), before it removes or
restarts any dynamic peer, so a refused step tears nothing down; the apply
judges again.

The D-1 relaxation's undo (`undoImportRelaxation`) is this invalidation run
from the accepting candidate back to the rejecting policy, marked
`relaxationUndo`. Its apply publishes the rejecting policy, so the receipt
finalizes it whether the transaction was accepted or rejected, and the hold
bounds its pause like an abort's. An expired hold finalizes the owners too,
before it releases the pause and under its own one-second bound, since the
completion deadline it fires at has passed; the receipt and the expiry each
claim the end before calling an owner, so only one of them finalizes and
reports. A failure after the rejecting policy was published keeps that policy
and the denial instead of aborting, because an abort would make the paths the
candidate admitted eligible again under a policy that rejects them
(`completeExclusion`): every owner from the one that failed on gets `apply`
again under the same epoch (an owner whose first apply landed answers with its
recorded outcome), and one that still refuses never excluded the paths, so it
cannot be finalized (its ledger admits `finalize` only after `apply`): it gets
`abort` with target zero, which releases its pins, and the error names it,
says its routes stay eligible, and gives `request peer <address> disable`,
then `enable`. An owner whose ledger refuses that abort recorded its apply
with an error, as `bgp-rr` and `bgp-rs` record a downstream settle that
failed (its ledger refuses a zero-target abort once apply is recorded), or
applied late: it is kept for finalize, and the error says it withdrew the
routes but a copy may stay advertised downstream, with the same sequence.
When every owner applied and downstream settled, the undo
reports nothing and only logs the first failure. A failure to publish the
rejecting policy aborts, leaves the accepting candidate in effect and says so
with the same sequence, and its expiry says the same and finalizes nothing. A
peer whose session ended while the relaxation's ROUTE-REFRESH failed, or while
the undo prepared, has nothing to pause, so the undo judges the state again
under `establishGate`, restores the rejecting policy there, so a session that
establishes meanwhile waits for it, and purges what Graceful Restart
retained, as for a peer that is not Established.

<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- importDecisionFalls, enterEstablished, swapImportFalling, sourceInvalidation.finalizeDeadline, prepareImportInvalidation, sourceInvalidation.apply, sourceInvalidation.undo, sourceInvalidation.abort, sourceInvalidation.holdUntilCompletion, sourceInvalidation.expire, sourceInvalidation.finalize, CheckSourcePolicyTx, CompleteSourcePolicyTx -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- sourceInvalidation.fail, sourceInvalidation.completeExclusion, sourceInvalidation.claimEnd, sourceInvalidation.finalizeOwners -->
<!-- source: internal/component/bgp/reactor/source_policy_relax.go -- undoImportRelaxation, relaxationUndoFailed, refuseImportSwapEarly -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic.go -- planDynamicGroupsLocked -->
<!-- source: internal/component/bgp/reactor/source_policy_reload.go -- sourceInvalidation.settleDownstream, joinSourceWriters -->
<!-- source: internal/component/bgp/reactor/source_policy_window.go -- openSourcePolicyWindow, settleSourcePolicyWindow, abortSourcePolicyWindow, answerSourcePolicyWindow, closeSourcePolicyWindow -->
<!-- source: internal/component/plugin/server/source_policy.go -- DrainEventSubscribers -->
<!-- source: internal/component/bgp/plugin/operation.go -- decomposeBGPOperations, bgpImportLayersChanged, collectBGPImportLayers, bgpResidualOperation, completeBGPTransaction -->
<!-- source: internal/component/plugin/server/reload_tx.go -- completeRolledBack, sendTransactionReceipt -->
<!-- source: internal/component/bgp/reactor/peer_settings_apply.go -- swapImportInvalidating -->

<!-- source: internal/component/bgp/reactor/session_flow.go -- PauseAdmission, AdmissionReceipt.Check, AdmissionReceipt.CheckCompletion, AdmissionReceipt.CompletionDeadline, AdmissionReceipt.Release, beginAdmission, endAdmission, stopAdmission -->
<!-- source: internal/component/bgp/reactor/session_read.go -- readAndProcessMessage -->
<!-- source: internal/component/bgp/reactor/session_coalesce.go -- readAndProcessCoalesced -->
<!-- source: internal/component/bgp/reactor/session.go -- NewSession, Run -->
<!-- source: internal/component/bgp/reactor/session_connection.go -- closeConn -->
<!-- source: internal/component/bgp/reactor/session_write.go -- retireWrite -->

## `cleanup()`

Runs when the peer goroutine exits (context cancelled or run loop
returned). Invoked via `defer p.cleanup()` in `run()`.
The selected session's run loop and `runOnce` cleanup have already joined;
`p.session` is nil here.

Steps:

1. Clear negotiated capabilities, the doctor-bgp-prefix-hold warning and encoding contexts,
   then stop the BFD client.
2. Under `p.mu`, seal incoming admission with `incomingClosed`, take and clear
   pending and inbound ownership, and clear the collision reservation and `cancel`.
3. Close the pending socket and discard the inbound receipt, releasing its
   retained connection and OPEN resources.
4. Join incoming work with `incomingWG.Wait()`.
5. Release all router-ID claims owned by the peer, then clear stats via `ClearStats()`.
6. `setState(PeerStateStopped)`.

<!-- source: internal/component/bgp/reactor/peer_run.go — cleanup -->

The fatal-length regression drives the real peer run loop and registered RIB,
Adj-RIB-In, and route-server consumers, not a test-authored DOWN event. It
requires actual storage deletion and recipient TCP withdrawals as well as
session, timer, and context release. Its valid-length control waits for changed
MED in storage and on recipient TCP before checking that resources survive.
These are final-state and wire observables, not proof of deletion/withdrawal
temporal ordering.
<!-- source: internal/component/bgp/reactor/rfc8654_fatal_length_cleanup_test.go -- TestRFC8654FatalLengthReleasesInstalledRoutes, TestRFC8654ValidLengthRetainsInstalledRoutes -->

### Standalone session fixtures

A test that drives `Session.ReadAndProcess` without `Session.Run` owns the
timers as well as the socket. Closing the raw pipe does not run the session's
teardown: the periodic keepalive and RFC 9687 send-hold callbacks can otherwise
survive into later tests. `acceptWithReader` registers cleanup before accepting;
cleanup stops the FSM timers and send-hold timer, closes both pipe ends to
unblock pending I/O, and clears the session connection. Collision fixtures use
the same acceptance helper.
Direct-accept migration fixtures stop both timer owners too; a stopped FSM
HoldTimer does not stop the session-owned SendHoldTimer.

A fixture that starts `Run` MUST cancel and join that invocation before
releasing test-owned observers. The RFC 9687 fixtures wait for their run
goroutine before restoring the package logger, without consuming the result
channel used by the protocol assertions. Their fake clock runs timer callbacks
synchronously; no timer advance remains in flight at cleanup.

A fixture that builds a dynamic member on a reactor the test never starts, or
never stops, owns the member's idle timer too. No `signalStop` ends it, and on
the real clock it fires one connect-retry later, during another test of the
package, where `removeIdleDynamicPeer` logs through the package logger that
test may have swapped. Such a fixture registers `endIdleTimesAtCleanup`, which
stops every idle timer of the reactor when the test ends and leaves its stop
state alone, so a stop the test registered later still runs.

<!-- source: internal/component/bgp/reactor/session_test.go -- acceptWithReader, TestEstablishedSessionFixtureStopsTimers -->
<!-- source: internal/component/bgp/reactor/collision_test.go -- collisionAcceptWithReader -->
<!-- source: internal/component/bgp/reactor/rfc7705_session_as_migration_test.go -- migrationSession -->
<!-- source: internal/component/bgp/reactor/rfc8050_migration_epoch_test.go -- TestMRTMigrationEpochUsesActualLocalOPEN -->
<!-- source: internal/component/bgp/reactor/rfc9687_test.go -- rfc9687Run -->
<!-- source: internal/component/bgp/reactor/reactor_dynamic_test.go -- endIdleTimesAtCleanup, newTestReactor -->
<!-- source: internal/component/bgp/reactor/reactor_api_dynamic_reload_test.go -- newDynamicReloadReactor -->

## RFC 4271 ConnectRetryTimer replacement

RFC 4271 specifies a `ConnectRetryTimer` (mandatory FSM attribute,
Section 8.1.3, Event 9) with a suggested default of 120 seconds. The
RFC expects the FSM to sit in `Connect` or `Active` state waiting for
both TCP completion and the retry timer to fire, retrying the dial on
timer expiry.

Ze schedules reconnects at the Peer level, with two policies:

- Outgoing dials use a blocking `DialContext`, so the FSM never sits in
  `Connect` waiting for asynchronous TCP events. After TCP success a configured
  DelayOpen holds the socket in Connect; without it the Session enters OpenSent.
- Reconnect delay lives at the **peer level** in `Peer.run()` with
  **exponential backoff** (min 5s, max 60s) for ordinary failures.
- A transport failure in Active, or while DelayOpen holds a socket in Connect,
  restarts the FSM's ConnectRetryTimer with its initial value. Active's restart
  is unconditional, including its strict BFD pending sub-state after Event 20
  cleared DelayOpen. Before cleanup,
  `handleConnectionCloseLocked` snapshots the sampled deadline and its owning
  clock through `Timers.ConnectRetryBudget`. Every timer retirement drains an
  owed transport failure before clearing DelayOpen. `runOnce` joins all old
  timer work, retires that set, and returns the original error with a
  `connectionRetryFailure` budget. `Peer.run` reads the remaining duration from
  the original timer clock at its wait, then uses its own clock's wait channel,
  without another jitter sample or another full interval after cleanup. No
  destination-clock sample can add time to the original deadline. A canceled
  timer has no transferable budget; an expired but uncanceled arm transfers a
  due retry. Inbound connections, administrative wake, the data of an import
  filter that holds the peer and the loss of the local address end the Peer's
  wait early.
- The `EventConnectRetryTimerExpires` FSM handlers in `handleConnect` and
  `handleActive` are tested, but the timer's expiry callback is not wired to
  that event in a production Session. Its arm can expire during cleanup; the
  saved budget then reports a due retry. The Peer owns the next connection
  cycle after the old Session and its timer callbacks have been retired.

The separation of session timer ownership from live Peer scheduling is recorded
in the `fsm.go` file header under "ARCHITECTURAL NOTES".

<!-- source: internal/component/bgp/fsm/fsm.go — ARCHITECTURAL NOTES -->
<!-- source: internal/component/bgp/reactor/peer_run.go — run function doc comment -->

## Panic recovery summary

The recover boundaries in the peer lifecycle. The first five go through the
BGP `taskguard` (count, crash record, ERROR log), named by their task:

| Boundary | Scope | Recovery behavior |
|----------|-------|-------------------|
| `Session.Run` (task `read`) | The read loop: message decoding, FSM, plugin callbacks that run synchronously from the session goroutine | Cease / Unspecific to the peer, Event 8, return the panic as `Run`'s error |
| `Session.Run` cancel goroutine (task `cancel`) | Closing the connection when the session's context ends | Close the connection |
| `safeRunOnce` (task `connect`) | The connection cycle outside `Run`: dial, OPEN setup, teardown | Return the panic as the cycle's error to `run()` for normal backoff |
| Delivery worker goroutine (task `delivery`) | Async message delivery to the reactor's message receiver | Fail the receive publication: Cease / Unspecific, session down; close `deliveryDone`, exit worker (remaining buffered items are dropped intentionally) |
| `Listener.safeHandle` (task `accept`) | The handler of one accepted connection | Close that connection; the accept loop keeps running |
| Initial-sync goroutine | Static routes, queued operations, plugin routes and automatic End-of-RIB | Log panic with stack, then end the session (`endSessionAfterSyncPanic`): the peer moves to Connecting, Cease / Unspecific to the peer with no End-of-RIB before it, Event 8 (AutomaticStop); then clear its session's queueing gate and marker-owed flag, wake forwarded overflow, and return. The operation queue is kept for the next session |
| Forward worker (`fwdPool.safeBatchHandle`) | One batch of forwarded UPDATEs written to one destination peer | Log panic with stack, then end that destination's session (`teardownPeerAfterForwardPanic`): the peer moves to Connecting, Cease / Unspecific to the peer, Event 8 (AutomaticStop). Every item of the batch is settled and released, and the worker goes on |

Recovery does not itself kill the peer goroutine. A session failure still follows
the normal reconnect path unless the peer is stopped.

The teardown a recovery makes runs inside that recovery, on the goroutine that
panicked, and nothing stands behind it: a second panic there would end the
daemon for every peer. A second panic is likely when the first came from the
write path, because the recovery's NOTIFICATION and the close's final flush go
through the socket boundary that has just panicked. The read loop's, the
forward worker's and the initial sync's recoveries therefore put a boundary of
their own around each of the two steps that touch the socket. A panic in the
NOTIFICATION step is logged and the close still runs. A panic in the close step
is logged and the socket is closed whatever the close had reached. Each line is
an ERROR under `doctor-internal-defect` with the stack and the step, written
beside the first panic's line, never in its place, and the same defect is
raised on the report bus. The stop event is then delivered once, as for a
teardown that did not panic, so the peer reconnects under its backoff. The
peer may not have received the NOTIFICATION, and the log says so.

<!-- source: internal/component/bgp/reactor/session_panic_teardown.go — teardownAfterPanic, notifyAfterPanic, closeAfterPanic, containNotifyPanic, containClosePanic, reportTeardownPanic -->
<!-- source: internal/component/bgp/reactor/session_connection.go — ceaseAfterPanic, ceaseNotifyAfterPanic -->
<!-- source: internal/component/bgp/reactor/forward_pool.go — safeBatchHandle, teardownPeerAfterForwardPanic -->
<!-- source: internal/component/bgp/reactor/session_panic_teardown_test.go — TestCeaseAfterPanicContainsTeardownWritePanic, TestSafeBatchHandlePanicSurvivesPanickingTeardownWrite, TestInitialSyncPanicContainsTeardownWritePanic -->

The initial sync's recovery ends its session because the initial update
stopped at an unknown point: the peer holds no table it can trust, and an
Established peer whose queue nothing drains would queue every later route and
suppress every later End-of-RIB. The recovery makes the direct teardown a queued
teardown makes (`runQueuedTeardown`, through `sessionTeardown`), as an automatic
stop and with the boundaries above (`Session.teardownAfterPanic`), never
`Peer.Teardown` or `teardownOf`, which queue the teardown while the sync is in
flight, into the queue nothing would drain. The peer moves to Connecting first,
so the reconnect is not refused as a collision. The queued operations stay: the
next session's sync drains them (the queue drain in `sendInitialRoutes`, then
`drainAndCloseQueueGate`), and one the interrupted drain had already sent is
sent again, which is harmless for an announce or a withdraw. The gate opens
only after the peer has left Established, so a route that arrives then joins
the queue for the next session. A session that has already ended is not torn
down again. A panic that repeats for one peer's table repeats as a reconnect
loop under the connect-retry backoff, each time with its stack in the log.

<!-- source: internal/component/bgp/reactor/peer_run.go — safeRunOnce, runOnce delivery goroutine recover -->
<!-- source: internal/component/bgp/reactor/listener.go — safeHandle -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go — sendInitialRoutes -->

Initial sync takes two separate session write holds: one for plugin routes and
one for automatic End-of-RIB. Each held phase MUST defer its own release before
calling an encoder or writer, so panic unwinding releases `writeMu` before the
outer recovery runs. The queue drain and forwarding wake between the phases MUST
remain outside either hold; merging the holds would block writers the drain
needs. The recovery's own teardown can therefore acquire the session writer
for its NOTIFICATION.

That NOTIFICATION follows only what the socket took before the panic.
`bufio.Writer.Flush` forgets the octets it offered only when the socket write
returns, so a panic inside that write (the socket, or an observer called after
the socket accepted them) leaves them staged, and the next flush would send
them again ahead of its own message: the interrupted UPDATE or End-of-RIB in
front of the Cease. `observedBGPWriter`, the session's socket boundary, marks a
write that has not returned, and `releaseWrites`, which every write-path holder
defers, drops what is staged when it finds the mark still set
(`discardInterruptedWrite`), before any other writer can take the path. Whether
the socket took those octets cannot be known after the panic, so their AIGP
writes are recorded as not delivered. The same release serves the read loop's
and the forward worker's recoveries, which end the session the same way
(`ceaseAfterPanic`).
<!-- source: internal/component/bgp/reactor/session_write_interrupted.go — discardInterruptedWrite -->
<!-- source: internal/component/bgp/reactor/session_wire.go — observedBGPWriter -->
<!-- source: internal/component/bgp/reactor/session_write.go — releaseWrites -->

The static-route phase likewise defers `staticMu` release at its existing
boundary. Both queued RIB drains track their `p.mu` ownership: a codec panic
unwinds a held mutex, while a socket-write panic must not unlock a mutex already
released for the send. Every send retains its unlocked interval, allowing new
operations to enter the queue. These releases happen before initial-sync recovery
ends the session, clears its flags and wakes forwarding: the recovery is the
first deferred call `sendInitialRoutes` registers, so it runs last.

`TestInitialSyncPanicReleasesWriteHolds` injects a one-shot connection panic at
each phase's first write, then uses `TryLock` to assert release without allowing
cleanup to hang a failing test. Existing exact-wire tests retain the protocol
ordering assertions.
<!-- source: internal/component/bgp/reactor/peer_initial_sync_unwind_test.go — TestInitialSyncPanicReleasesWriteHolds -->
`TestInitialSyncPanicReleasesPeerLocks` covers a static write fault and an NLRI
codec fault in each real queue drain. `TestInitialSyncQueuedWritePanicRunsUnlocked`
checks the opposite ownership state by faulting each drain's socket write and
asserting `p.mu` is free at that boundary. Each socket fault is followed by one
more socket write, and the wire then holds what the socket took before the
fault followed by exactly the Cease / Unspecific NOTIFICATION, nothing of the
interrupted message. `TestInitialSyncPanicEndsTheSession`
faults a queued route's codec and asserts the session ended: the peer left
Established, the wire carries only the Cease / Unspecific NOTIFICATION, and the
route is still queued.
<!-- source: internal/component/bgp/reactor/peer_initial_sync_unwind_test.go — TestInitialSyncPanicReleasesPeerLocks, TestInitialSyncQueuedWritePanicRunsUnlocked, TestInitialSyncPanicEndsTheSession -->
<!-- source: internal/component/bgp/reactor/peer_initial_sync.go — endSessionAfterSyncPanic -->

## Design decisions

The replay-fence owners (`bgp-rib`, `bgp-rs`, `bgp-rr`) are not processes that only
create routes: they send the part of Ze's own table that the initial sync does not hold. That the marker waits
for them follows from RFC 4724 Section 4 and is no ruling of Thomas
(["What the End-of-RIB marker orders, and what it does not"](#what-the-end-of-rib-marker-orders-and-what-it-does-not)).
<!-- source: internal/component/bgp/reactor/initial_sync_marker.go -- awaitFirstRoutes -->

| Decision | It forbids | Source | Date |
|----------|------------|--------|------|
| "we should treat process creating routes like peers when looking at the EOR marker. We will not wait for peers to have sent us EOR for sending ours." | Holding Ze's End-of-RIB for the End-of-RIB of a neighbor, or for a process that only creates routes. It leaves alone the wait of route selection after Ze's own restart, which RFC 4724 Section 4.1 asks for, and the startup hold of an operator who wrote `bgp update-delay max-delay` | 9c93f82bb4 | 2026-09-18 |

## Facts

What was observed about how a session ze closes itself leaves Established, the
facts `plan/release/fixes/spec-bmp-sflow-export-rfc-defects.md` rests on when
it chooses the RFC 4271 Section 8.1 event each such close reports; and what was
observed about the TCP-MD5 keys a BGP listen socket carries: the facts
`plan/release/fixes/spec-bgp-add-peer-listener-defects.md` rests on when it
adopts a held connection, rebinds a listener and names a refused key set (the
rows on which SYNs reach accept, on the key an accepted socket gets, and on
option memory), and the facts
`plan/release/fixes/spec-bgp-dynamic-group-md5-listener.md` rests on when it
binds a dynamic group's key and listen TTL on the listeners its neighbors
reach (every TCP-MD5 row, and the rows on which listen socket gets a
connection, on the address family of a key, on a key with no length, on the
TTL of a SYN-ACK, and on what FRR does with a listen range and a dialed
socket). The two rows on a neighbor whose OPEN gets no answer are why Ze closes a
connection that waited too long for filter data with no NOTIFICATION.

| Fact | Source | Status | Date |
|------|--------|--------|------|
| When the other side closes TCP before it answers FRR's OPEN, FRR moves from OpenSent to Active and dials again when its connect timer expires, with no jitter. With `neighbor <x> timers connect 1` that is 1 second after each close. Without the command the timer is 30 seconds in the traditional profile, and each expiry doubles the next one up to 120 seconds, until the session establishes. A hold timer expiry in OpenSent moves FRR to Idle instead | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c FSM, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_timer_set, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_connect_timer, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_fsm.c bgp_fsm_change_status, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_io.c bgp_read, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c bgp_process_conn_error, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_timers_connect_set, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.h BGP_DEFAULT_CONNECT_RETRY, https://github.com/FRRouting/frr frr-10.7.1 lib/event.c _event_add_timer | verified: read the OpenSent rows of the table, the functions and the constant at the frr-10.7.1 tag, the version the labs run. A clean close and a socket error both lead from OpenSent to Active. The doubling is skipped when the neighbor has a configured connect time | 2026-12-22 |
| When the other side closes TCP before it answers BIRD's OPEN, BIRD dials again after its connect delay time, 5 seconds by default, less a random part of up to a quarter of it, and does not apply the longer delay it keeps for protocol errors. With `connect delay time 1` that is 0.75 to 1 second after each close, and it does not grow | https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_sock_err, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_conn_enter_idle_state, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_decision, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_active, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_start_timer, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/config.Y connect_delay_time | verified: read the five functions and the default at the v3.4.1 commit the lab pins (55eefb619e), and compared both files with v3.4.0: one comment in bgp_sock_err changed, and no code of the five functions or the default did | 2026-12-22 |
| The FSM event a session leaves Established on is read in two places only: the FSM's ConnectRetryCounter action, and `sessionCloseFor`, which turns it into the close reason and the event number the plugins receive | internal/component/bgp/fsm/fsm.go handleEstablished, internal/component/bgp/reactor/peer_session_end.go leaveSession, internal/component/bgp/reactor/peer_close.go sessionCloseFor | verified: read the three functions and searched the non-test files of `internal/component/bgp/reactor` for every function taking the leave event, which found the leave arm and `sessionCloseFor` alone | 2026-12-07 |
| A session whose teardown recorded a stop event leaves Established on that event, whichever goroutine reaches the FSM first; a session with none recorded leaves on Event 18 | internal/component/bgp/reactor/session_connection.go endEvent, internal/component/bgp/reactor/session_connection.go beginTeardown, internal/component/bgp/reactor/peer_session_end.go sessionDown | verified: read the three functions | 2026-12-07 |
| The context a session runs under is its peer's, which is cancelled only when the reactor stops (`Stop`, `StopForRestart`) and by `Peer.Stop`, called when a peer is removed from the configuration or a failed peer addition is undone: each is the operator stopping the peer, never a transport event | internal/component/bgp/reactor/peer_run.go, internal/component/bgp/reactor/peer.go Stop, internal/component/bgp/reactor/reactor.go stop | verified: read `Peer.Stop` and `Reactor.stop`, and searched the non-test files of `internal/component/bgp/reactor` for every call of the peer's cancel function and of `Peer.Stop` | 2026-12-07 |
| A write-budget expiry is ze giving up a TCP write the peer took no data for within the budget and closing the socket itself; the session's recorded close reason is `ErrWriteBudgetExpired` | internal/component/bgp/reactor/session_write_budget.go recordWriteFailure, internal/component/bgp/reactor/session_write.go retireWrite | verified: read both functions | 2026-12-07 |
| The retirement after raw diagnostic bytes (`errRawOwnership`) and the congestion teardown of a graceful-restart peer (`ErrCongestionTeardown`) are closes ze decides by itself on a transport that has not failed | internal/component/bgp/reactor/session_write.go finishRawWrite, internal/component/bgp/reactor/forward_pool_congestion.go congestionTeardownPeer | verified: read both functions | 2026-12-07 |
| A BGP listen socket carries TCP-MD5 keys only for single addresses: `md5PeersForListener` builds the key set from the peers in `r.peers` and from the configured peers a commit is replacing, and `setTCPMD5Sig` installs each with `TCP_MD5SIG`, which takes no prefix length, so no dynamic group's password is on any listen socket before a member exists | internal/component/bgp/reactor/reactor.go listenSettingsLocked, internal/component/bgp/reactor/reactor.go md5PeersForListener, internal/core/network/md5_linux.go setTCPMD5Sig | verified: read the three functions | 2026-12-18 |
| Linux binds a TCP-MD5 key to an address prefix when it is set with `TCP_MD5SIG_EXT` (32) and the flag `TCP_MD5SIG_FLAG_PREFIX` (0x1) in `tcpm_flags`, the prefix length in `tcpm_prefixlen` (at most 32 for IPv4, 128 for IPv6); a key set with plain `TCP_MD5SIG` always covers one address (/32 or /128) | https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c tcp_v4_parse_md5_keys, https://github.com/torvalds/linux v6.12 net/ipv6/tcp_ipv6.c tcp_v6_parse_md5_keys, https://github.com/torvalds/linux v6.12 include/uapi/linux/tcp.h | verified: read both parse functions and the constants at the v6.12 tag | 2026-12-08 |
| For a remote address, Linux uses the matching key with the longest prefix (`better_md5_match`), and setting a key for an address and prefix length the socket already holds overwrites that key rather than adding a second one | https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c __tcp_md5_do_lookup, https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c __tcp_md5_do_add | verified: read both functions at the v6.12 tag | 2026-12-08 |
| Linux drops an unsigned segment from an address its socket holds a TCP-MD5 key for (`TCPMD5NOTFOUND`), and a signed segment from an address it holds no key for (`TCPMD5UNEXPECTED`), so a listen socket's key set decides which SYNs reach accept | https://github.com/torvalds/linux v6.12 net/ipv4/tcp.c tcp_inbound_hash, https://github.com/torvalds/linux v6.12 net/ipv4/tcp.c tcp_inbound_md5_hash | verified: read both functions at the v6.12 tag | 2026-12-08 |
| When a listen socket completes a handshake, Linux looks up the TCP-MD5 key the listen socket holds for the remote address (`tcp_md5_do_lookup` for IPv4, `tcp_v6_md5_do_lookup` for IPv6) and, when there is one, copies it to the accepted socket as a host key (/32 or /128) with `tcp_md5_key_copy` | https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c tcp_v4_syn_recv_sock, https://github.com/torvalds/linux v6.12 net/ipv6/tcp_ipv6.c tcp_v6_syn_recv_sock | verified: read both functions at the v6.12 tag | 2026-12-08 |
| Linux allocates each TCP-MD5 key a socket holds with `sock_kmalloc`, which charges `sizeof(struct tcp_md5sig_key)` to the socket's option memory and fails once the charge would reach `net.core.optmem_max`, so the setsockopt answers `ENOMEM`; IPv4 and IPv6 keys both go through `tcp_md5_do_add`. The sysctl is per network namespace and defaults to 128 KiB (131072 bytes). The key structure holds a two-pointer list node, a two-pointer RCU head, a 16-byte address, the 80-byte key buffer and eight bytes of small fields, under 256 bytes on a 64-bit kernel | https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c __tcp_md5_do_add, https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c tcp_v4_parse_md5_keys, https://github.com/torvalds/linux v6.12 net/ipv6/tcp_ipv6.c tcp_v6_parse_md5_keys, https://github.com/torvalds/linux v6.12 net/core/sock.c sock_kmalloc, https://github.com/torvalds/linux v6.12 net/core/net_namespace.c preinit_net_sysctl, https://github.com/torvalds/linux v6.12 include/net/tcp.h struct tcp_md5sig_key | verified: read each function and the structure at the v6.12 tag | 2026-12-08 |
| FRR binds the password of a peer group with a `bgp listen range` on its listen socket as a prefix key: `bgp_md5_set_prefix` passes the range's prefix length to `bgp_md5_set_socket`, and `sockopt_tcp_signature_ext` sets it with `TCP_MD5SIG_EXT` and `TCP_MD5SIG_FLAG_PREFIX` when the length is above zero | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_md5_set_prefix, https://github.com/FRRouting/frr frr-10.7.1 lib/sockopt.c sockopt_tcp_signature_ext, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_group_listen_range_add | verified: read the three functions at the frr-10.7.1 tag | 2026-12-08 |
| With no BPF socket-lookup program attached, Linux gives an incoming TCP connection to a listen socket bound on the connection's destination address and port when there is one, and to a socket bound on the wildcard address only when there is none: the listener lookup searches the sockets hashed on the destination address first and returns a match before it searches the wildcard address, for IPv4 (`INADDR_ANY`) and for IPv6 (`in6addr_any`) | https://github.com/torvalds/linux v6.12 net/ipv4/inet_hashtables.c __inet_lookup_listener, https://github.com/torvalds/linux v6.12 net/ipv6/inet6_hashtables.c inet6_lookup_listener | verified: read both functions and the `compute_score` each uses at the v6.12 tag | 2026-12-08 |
| Linux sets a TCP-MD5 key on an IPv4 socket only from an `AF_INET` address and on an IPv6 socket only from an `AF_INET6` address, and answers `EINVAL` for the other family; an IPv6 socket takes the key of an IPv4 neighbor as an IPv4-mapped address, with a prefix length of at most 32, and stores it as an IPv4 key | https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c tcp_v4_parse_md5_keys, https://github.com/torvalds/linux v6.12 net/ipv6/tcp_ipv6.c tcp_v6_parse_md5_keys | verified: read both functions at the v6.12 tag | 2026-12-08 |
| `setTCPMD5Sig` writes an IPv4 address as an `AF_INET` socket address whatever the family of the socket it sets the key on, and `md5PeersForListener` gives every listener on a port the key of every peer on that port, whatever the address family of the listener and of the peer | internal/core/network/md5_linux.go ipToSockaddrStorage, internal/core/network/md5_linux.go setTCPMD5Sig, internal/component/bgp/reactor/reactor.go md5PeersForListener | verified: read the three functions | 2026-12-08 |
| A TCP-MD5 key set with a key length of zero deletes the key the socket holds for that address and prefix length, so a socket holds no entry that means "no key": an address inside a keyed prefix is free of a key only when no entry of the socket covers it | https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c tcp_v4_parse_md5_keys, https://github.com/torvalds/linux v6.12 net/ipv6/tcp_ipv6.c tcp_v6_parse_md5_keys | verified: read both functions at the v6.12 tag | 2026-12-08 |
| The SYN-ACK a listen socket answers a SYN with carries the TTL or hop limit of the listen socket: for IPv4 `tcp_v4_send_synack` hands the listen socket to `ip_build_and_send_pkt`, which takes the TTL with `ip_select_ttl` on that socket, and for IPv6 `tcp_v6_send_synack` hands it to `ip6_xmit`, which takes that socket's `hop_limit` when it is set | https://github.com/torvalds/linux v6.12 net/ipv4/tcp_ipv4.c tcp_v4_send_synack, https://github.com/torvalds/linux v6.12 net/ipv4/ip_output.c ip_build_and_send_pkt, https://github.com/torvalds/linux v6.12 net/ipv6/tcp_ipv6.c tcp_v6_send_synack, https://github.com/torvalds/linux v6.12 net/ipv6/ip6_output.c ip6_xmit | verified: read the four functions at the v6.12 tag | 2026-12-08 |
| `listenTTLForListener` gives a listener TTL 255 when a peer in `r.peers` on its port, or a configured peer on it that a commit is replacing, has `OutTTL` 255, and no TTL otherwise. It reads no dynamic group, so the `ttl` of a dynamic group is on no listen socket before one of its members exists | internal/component/bgp/reactor/reactor.go listenSettingsLocked, internal/component/bgp/reactor/reactor.go listenTTLForListener, internal/component/bgp/reactor/reactor.go newListenerFactory | verified: read the three functions | 2026-12-22 |
| FRR sets the password of a listen range on the first listen socket of the range's address family that serves the group's BGP instance, whatever address that socket is bound on, as one key for the whole range, and sets no key for a part of a range | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_md5_set_prefix, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_group_listen_range_add, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_password_set | verified: read `bgp_md5_set_prefix` and searched `bgpd` at the frr-10.7.1 tag for its callers, which are the listen-range add and delete and the password set and unset | 2026-12-08 |
| FRR prepares the socket it dials a neighbor with before it connects: `bgp_connect` calls `bgp_set_socket_ttl`, which for a neighbor with `ttl-security hops` sets the outgoing TTL to 255 and the minimum TTL the socket accepts to 256 less the hop count (`sockopt_minttl`), and calls `bgp_md5_set_connect` to set the neighbor's password on that socket. `peer_password_unset` notifies the neighbor of the configuration change, or resets the session, and removes the key | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_connect, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_set_socket_ttl, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgpd.c peer_password_unset | verified: read `bgp_set_socket_ttl`, the two calls in `bgp_connect` and the regular-peer arm of `peer_password_unset` at the frr-10.7.1 tag | 2026-12-08 |
| FRR 10.7.1 opens the BGP listen socket of a VRF bound to the VRF device, and sets the password of a peer on the listen socket of the BGP instance that has the peer | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_socket, https://github.com/FRRouting/frr frr-10.7.1 lib/vrf.c vrf_bind, https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_network.c bgp_md5_set_password | verified: read the three functions at the frr-10.7.1 tag, not run | 2026-12-24 |

## Code map

| Concern | File | Symbol |
|---------|------|--------|
| Peer struct, constructor, state enum, forwarding fences | `internal/component/bgp/reactor/peer.go` | `Peer`, `NewPeer`, `PeerState`, `setState`, `forwardGeneration`, `forwardRevocation` |
| Start / Stop / Teardown API | `internal/component/bgp/reactor/peer.go` | `Start`, `StartWithContext`, `Stop`, `Teardown` |
| Reconnect defaults and overrides | `internal/component/bgp/reactor/peer.go` | `DefaultReconnectMin`, `DefaultReconnectMax`, `setReconnectDelay` |
| Outer run loop and backoff | `internal/component/bgp/reactor/peer_run.go` | `run`, `safeRunOnce` |
| Per-attempt session lifecycle | `internal/component/bgp/reactor/peer_run.go` | `runOnce` |
| FSM state-change callback | `internal/component/bgp/reactor/peer_run.go` | `SetCallback` closure inside `runOnce` |
| Initial route synchronization and panic unwind | `internal/component/bgp/reactor/peer_initial_sync.go` | `spawnInitialSync`, `runInitialSync`, `sendInitialRoutes`, `drainAndCloseQueueGate`, `endSessionAfterSyncPanic` |
| Cleanup on peer stop | `internal/component/bgp/reactor/peer_run.go` | `cleanup` |
| Current state reasons and retry waits | `internal/component/bgp/reactor/peer_reason.go` | `stateReasonLocked`, `recordDialFailure`, `clearDialFailure`, `classifyDialError`, `startRetryWait`, `clearRetryWait` |
| Inbound connection buffering | `internal/component/bgp/reactor/peer_connection.go` | `setInboundConnection`, `takeInboundConnection` |
| RFC 6.8 collision resolution | `internal/component/bgp/reactor/incoming_candidate.go` | `handlePendingCollision`, `resolveIncoming`, `finishIncomingHandoff` |

<!-- source: internal/component/bgp/reactor/peer.go — Peer, NewPeer, PeerState, Start, Stop, Teardown, setReconnectDelay, DefaultReconnectMin, DefaultReconnectMax -->
<!-- source: internal/component/bgp/reactor/peer_run.go — run, safeRunOnce, runOnce, cleanup -->
<!-- source: internal/component/bgp/reactor/peer_reason.go — stateReasonLocked, recordDialFailure, clearDialFailure, classifyDialError, startRetryWait, clearRetryWait -->
<!-- source: internal/component/bgp/reactor/peer_connection.go — setInboundConnection, takeInboundConnection, setPendingConnection, storeInboundLocked -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision, resolveIncoming, finishIncomingHandoff -->

## Tests exercising this layer

- `internal/component/bgp/reactor/peer_test.go` — peer lifecycle tests
  covering start, stop, teardown, reconnect backoff, and the FSM
  state-change callback.
  <!-- source: internal/component/bgp/reactor/peer_test.go -->
- `internal/component/bgp/reactor/peer_connection_test.go` —
  collision resolution and inbound connection tests.
  <!-- source: internal/component/bgp/reactor/peer_connection_test.go -->
- `internal/component/bgp/reactor/session_test.go` — end-to-end session
  tests that exercise peer + session + FSM together.
  <!-- source: internal/component/bgp/reactor/session_test.go -->
- `internal/component/bgp/reactor/rfc8050_collision_epoch_test.go` — two real TCP
  connections drive the live Peer collision lifecycle; the winning socket
  establishes and its unchanged directional OPENs decode mixed-family MRT
  UPDATEs with exact prefixes and Path Identifiers.
  <!-- source: internal/component/bgp/reactor/rfc8050_collision_epoch_test.go — TestMRTWinningCollisionPreservesOPEN -->
- `TestMRTCollisionWinnerReservation` in the same file pauses the actual
  replacement epoch at publication and after taking the winner. A third TCP
  connection must be refused before OPEN; releasing the barrier then completes
  the original winning connection and all exact MRT byte/prefix/ID assertions.

Incoming candidates use the ordinary Session frame reader, including header
errors, NOTIFICATION events and the original-wire capture tee. A first OPEN
passes the same version, Hold Time, AS, Identifier, plugin and capability checks
before it can retire an incumbent. Its validated receipt owns the original
wire and the negotiated result; promotion advances it without validating or
negotiating twice. A collision loser sends no KEEPALIVE.

A private candidate negotiates its own wire capabilities and timers. It begins
no Peer-held route generation until selection, after the old Session cleanup
and capture have joined. Negotiation callbacks run outside the Session mutex.
A terminal refusal seals the candidate and retires its timers before acquiring
the NOTIFICATION writer, so a queued DelayOpen callback cannot send OPEN after
refusal.

An OPEN validator that finishes after the candidate's original HoldTimer
deadline cannot win collision arbitration. Admission, the actual Peer-lock
publication commit, OPEN advancement and adoption all retain that deadline;
the Session OPEN owner delivers the ordinary Hold Timer Expired action even
when the scheduled callback has not acquired that owner yet. Plugin-coded
OPEN refusal delivers Event22 and closes its own socket before retirement,
so it increments retry history once and receives no TCP-failure retry budget.
<!-- source: internal/component/bgp/reactor/session_hold_expiry.go -- rejectExpiredHold, holdTimerExpiredLocked -->
