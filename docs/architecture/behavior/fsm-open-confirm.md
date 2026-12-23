# BGP FSM: OpenConfirm State

## TL;DR

The peer's OPEN has been validated and our KEEPALIVE has been sent. The
system is waiting for the peer's KEEPALIVE to confirm the session. Hold
timer is running with the negotiated value. Exits to Established on a
received KEEPALIVE, or back to Idle on hold-timer expiry, TCP failure,
NOTIFICATION, or stop request.

RFC 4271 Section 8.2.2 "OpenConfirm state".

<!-- source: internal/component/bgp/fsm/state.go — StateOpenConfirm -->
<!-- source: internal/component/bgp/fsm/fsm.go — handleOpenConfirm -->

## Entry

Entered from OpenSent on `EventBGPOpen`, fired in `handleOpen` after full
OPEN validation (version, hold time, optional role check, capability
negotiation, required families, required/refused capabilities).

<!-- source: internal/component/bgp/fsm/fsm.go — handleOpenSent case EventBGPOpen -->
<!-- source: internal/component/bgp/reactor/session_handlers.go — handleOpen fsm.Event(EventBGPOpen) -->

Immediately after the state change, still inside `handleOpen`, the
session layer:

1. Calls `sendKeepalive(conn)` to write our KEEPALIVE to the peer.
2. Calls `timers.StartKeepaliveTimer()`, so a KEEPALIVE follows every
   keepalive interval while the session waits here.
3. Calls `timers.ResetHoldTimer()` to restart the hold timer with the
   negotiated value instead of the pre-negotiation "large value".

A negotiated hold time of zero starts neither timer.

A BFD strict-mode session also enters from OpenSent when BFD comes Up. If the
peer's KEEPALIVE arrived before that and a `hold-down` is left to serve,
`handleBFDEvent` sends Ze's KEEPALIVE, calls `FSM.EnterBfdHoldDown`, and starts
the keepalive timer. The session then leaves for Established when the interval
ends, with no further KEEPALIVE from the peer.

The same call serves an import filter that must answer before Established
([the last question](peer-lifecycle.md#the-wait-for-a-filters-data)), and then also
after BFD is taken down administratively or disabled. The reported cause is the BFD
event that ended the wait.
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- handleBFDEvent, releaseBFDHoldDown -->
<!-- source: internal/component/bgp/fsm/fsm.go -- EnterBfdHoldDown -->

<!-- source: internal/component/bgp/reactor/session_bfd_strict.go — advanceAfterOpen sendKeepalive + StartKeepaliveTimer + ResetHoldTimer -->
<!-- source: internal/component/bgp/fsm/timer.go — ResetHoldTimer -->

`acceptWithOpen` + `processOpen` performs the same sequence for an OPEN that was
already read and parsed. Only tests reach it. A connection that arrives during a
collision gets its own Session, which reads and validates its OPEN
(`incomingCandidate.admitFrame`, `admitOpen`) before collision resolution, and
the winner keeps that Session.

<!-- source: internal/component/bgp/reactor/session_connection.go — processOpen fsm.Event(EventBGPOpen) + sendKeepalive + ResetHoldTimer -->

## Events handled in OpenConfirm

| Event | Produced by | FSM reaction | Wire side effect | Next state |
|-------|-------------|--------------|------------------|------------|
| `EventManualStart` / `EventAutomaticStart` / `EventAutomaticStartWithDampPeerOscillations` | administrative start if delivered after startup; normal startup uses a fresh Idle FSM | ignored; ConnectRetryCounter untouched | none | `OpenConfirm` |
| `EventManualStop` | `Session.Stop` / `Session.Teardown` | cleanup in caller; **sets ConnectRetryCounter to zero** | Cease NOTIFICATION from `Session.Teardown` when a conn exists; `Session.Stop` sends nothing | `Idle` |
| `EventAutomaticStop` / `EventOpenCollisionDump` | `Session.teardownAutomatic` / `Session.CloseWithNotification` | cleanup in caller; **increments ConnectRetryCounter** | Cease NOTIFICATION in caller | `Idle` |
| `EventKeepaliveMsg` | `handleKeepalive` on received KEEPALIVE | log transition | nothing additional from the FSM | `Established` |
| `EventHoldTimerExpires` | hold-timer callback in `Session.newSession` | cleanup in caller; **increments ConnectRetryCounter** | NOTIFICATION in caller | `Idle` |
| `EventNotifMsg` | `handleNotification`, for every received NOTIFICATION other than 2/1 | cleanup in caller; **increments ConnectRetryCounter** | none | `Idle` |
| `EventNotifMsgVerErr` | `handleNotification`, through `notificationEvent`, for a received NOTIFICATION 2/1 (OPEN Message Error, Unsupported Version Number) | cleanup in caller; ConnectRetryCounter untouched (RFC 4271 8.2.2 gives Event 24 no counter clause in this state) | none | `Idle` |
| `EventBGPHeaderErr` / `EventBGPOpenMsgErr` | `session_read.readAndProcessMessage` / `handleOpen` | log transition; **increments ConnectRetryCounter** | NOTIFICATION in caller | `Idle` |
| `EventTCPConnectionFails` | `handleConnectionClose` on EOF / reset | cleanup in caller; **increments ConnectRetryCounter** | none | `Idle` |
| `EventKeepaliveTimerExpires` | keepalive-timer callback in `Session.newSession` | stay (FSM no-op) | KEEPALIVE sent from callback | `OpenConfirm` |
| any other event (RFC 4271 lists 9, 12-13, 20, 27-28): an UPDATE, well formed or not (`EventUpdateMsg`) | `processMessage`, before the UPDATE is parsed or reaches a plugin, through `Session.fsmMessageEvent` | `ErrFSMError`; **increments ConnectRetryCounter** | `fsmMessageEvent` sends NOTIFICATION 5/2 (RFC 6608: unexpected message in OpenConfirm), with the received message type as one Data octet, and closes the connection | `Idle` |

One case delays that answer. When Ze holds the peer's KEEPALIVE for the BFD
strict-mode `hold-down` interval, the peer has Ze's KEEPALIVE already and can be
in Established, where it may send an UPDATE or a ROUTE-REFRESH. The read loop
looks at the type of the next message without reading it, and leaves either of
those two in place until the interval ends, the session is Established and its
state-change callback returned. Any other message at the front is read at once
and keeps the reaction in the table. A message behind a held one waits with it,
so Ze sees a NOTIFICATION or a close that follows an UPDATE only later.

The interval can last longer than its configured value. At its end Ze reads the
BFD state and Up time again, and waits on when BFD left Up in between and came
back, or is coming back. It does not wait on while BFD is AdminDown on either side
([BFD Hold-Down Timer](fsm.md#bfd-hold-down-timer)).
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- awaitBFDHoldDownRelease, releaseBFDHoldDown -->

A second OPEN on this same connection receives 5/2 with Data 1; it must not
renegotiate capabilities, and Ze refuses it before any plugin sees it
(`refuseUnexpectedOpen`). An unexpected ROUTE-REFRESH receives 5/2 with Data 5
before capability/family filtering, then AutomaticStop retires and counts the
failed session. An OPEN on another pending TCP connection still uses collision
resolution and its Cease 6/7 response.
<!-- source: internal/component/bgp/reactor/session_handlers.go -- handleOpen, screenRouteRefresh -->
<!-- source: internal/component/bgp/reactor/session_fsm_notification.go -- notifyFSMMessageError, fsmMessageErrorSubcode -->

<!-- source: internal/component/bgp/reactor/session_read.go — processMessage refuses an UPDATE in OpenSent or OpenConfirm -->
<!-- source: internal/component/bgp/reactor/session_handlers.go — fsmMessageEvent -->

<!-- source: internal/component/bgp/fsm/fsm.go — handleOpenConfirm -->
<!-- source: internal/component/bgp/reactor/session_handlers.go — handleKeepalive fires EventKeepaliveMsg -->
<!-- source: internal/component/bgp/reactor/session_handlers.go — handleNotification fires notificationEvent: EventNotifMsgVerErr for 2/1, EventNotifMsg otherwise -->
<!-- source: internal/component/bgp/reactor/session.go — OnKeepaliveTimerExpires callback fires EventKeepaliveTimerExpires -->

### Where the two sending timers start

The keepalive timer starts on entry to OpenConfirm, on every path into the
state: a normal OPEN (`advanceAfterOpen`), an OPEN received while DelayOpen runs
(`handleDelayOpen`), and a BFD strict-mode release. RFC 4271 §8.2.2 asks for this
("sets a KeepaliveTimer"). It matters most during a BFD `hold-down`: the peer can
already be Established, and these KEEPALIVEs keep its hold timer from expiring.

On every path the timer counts from the moment Ze's first KEEPALIVE was written,
because RFC 4271 §4.4 allows at most one KEEPALIVE per second and a hold time of
3 s makes the interval exactly one second. When DelayOpen runs, the FSM starts the
timer after its state callback, which publishes the negotiation to the plugins and
can take longer than that second. `advanceAfterOpen` then stops it for the write
and starts it again.

The RFC 9687 send-hold timer starts later, in `handleKeepalive`, when the peer's
KEEPALIVE has arrived and no `hold-down` interval is left:

1. If the FSM state is `StateOpenConfirm`, `handleKeepalive` calls
   `startSendHoldTimer`.
2. It fires `fsm.Event(EventKeepaliveMsg)`. The FSM handler
   (`handleOpenConfirm` case `EventKeepaliveMsg`) calls
   `timers.ResetHoldTimer()` per RFC 4271 §8.2.2 Event 26, then
   transitions the FSM to Established.

Both timers need a non-zero negotiated hold time. `StartKeepaliveTimer` returns
early at zero, and `startSendHoldTimer` stops its timer instead of arming it, per
RFC 9687 §4.3. The HoldTimer restart lives in the FSM handler, because §8.2.2
attaches it to the event rather than to a state transition.

<!-- source: internal/component/bgp/reactor/session_bfd_strict.go — advanceAfterOpen, handleBFDEvent -->
<!-- source: internal/component/bgp/fsm/delay_open.go — handleDelayOpen, releaseDelayOpenBfdPending -->
<!-- source: internal/component/bgp/reactor/session_handlers.go — handleKeepalive -->
<!-- source: internal/component/bgp/fsm/fsm.go — handleOpenConfirm case EventKeepaliveMsg calls f.timers.ResetHoldTimer -->

## Timers running in this state

| Timer | Status | Managed by |
|-------|--------|------------|
| HoldTimer | **running** (negotiated value, restart on `EventKeepaliveMsg` inside the FSM) | started/reset in OpenSent exit; restart driven by RFC §8.2.2 Event 26 in `handleOpenConfirm` |
| KeepaliveTimer | **running** from entry, unless the negotiated hold time is zero | `StartKeepaliveTimer` |
| SendHoldTimer (RFC 9687) | **starts during OpenConfirm** via `handleKeepalive` | `startSendHoldTimer` |
| ConnectRetryTimer | not running | not used in production |

<!-- source: internal/component/bgp/reactor/session_handlers.go — handleKeepalive startSendHoldTimer -->
<!-- source: internal/component/bgp/fsm/timer.go — StartKeepaliveTimer, ResetHoldTimer -->

## Wire side effects

- **On entry (from `handleOpen` or `processOpen`, both through
  `advanceAfterOpen`):** KEEPALIVE is sent via `sendKeepalive(conn)`. This is
  our response to the peer's OPEN. Under BFD strict mode that entry is deferred
  until BFD reports Up, and the KEEPALIVE goes out from
  `Session.handleBFDEvent` instead (draft-ietf-idr-bgp-bfd-strict-mode Section
  8.5.1; see the OpenSent runbook).
- **On `EventKeepaliveMsg` exit to Established:** no additional wire
  output from the FSM layer itself. Downstream, the outer peer run loop
  reacts to the state change (see Established runbook).
- **On `EventHoldTimerExpires`:** the hold-timer callback in
  `newSession` calls `logFSMEvent(EventHoldTimerExpires)` and signals
  `errChan`. The session Run loop observes the error and tears down;
  the teardown path sends a NOTIFICATION (HoldTimerExpired).
- **On `EventNotifMsg` and `EventNotifMsgVerErr`:** `handleNotification` calls
  `timers.StopAll()`, fires the FSM event `notificationEvent` names (Event 24
  for 2/1, Event 25 for any other NOTIFICATION), and closes the connection.
  No NOTIFICATION is sent in response to a received NOTIFICATION.
- **On `EventKeepaliveTimerExpires`:** the callback in `newSession`
  fires the FSM event first, then calls `sendKeepalive(conn)`.

<!-- source: internal/component/bgp/reactor/session_handlers.go — handleKeepalive, handleNotification -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go — advanceAfterOpen, handleBFDEvent -->
<!-- source: internal/component/bgp/reactor/session.go — OnHoldTimerExpires, OnKeepaliveTimerExpires callbacks -->

## Code map

| Concern | File | Symbol |
|---------|------|--------|
| State transitions | `internal/component/bgp/fsm/fsm.go` | `handleOpenConfirm` |
| Entry wiring (KEEPALIVE + keepalive timer + hold reset) | `internal/component/bgp/reactor/session_bfd_strict.go` | `advanceAfterOpen`, reached from the `handleOpen` tail |
| Already-parsed OPEN entry, reached only from tests (`acceptWithOpen`) | `internal/component/bgp/reactor/session_connection.go` | `processOpen` |
| KEEPALIVE reception + send-hold timer start + exit | `internal/component/bgp/reactor/session_handlers.go` | `handleKeepalive` |
| NOTIFICATION handling | `internal/component/bgp/reactor/session_handlers.go` | `handleNotification` |
| Hold/keepalive timer callbacks | `internal/component/bgp/reactor/session.go` | `newSession` |
| Timer primitives | `internal/component/bgp/fsm/timer.go` | `ResetHoldTimer`, `StartKeepaliveTimer` |

<!-- source: internal/component/bgp/fsm/fsm.go — handleOpenConfirm -->
<!-- source: internal/component/bgp/reactor/session_handlers.go — handleOpen, handleKeepalive, handleNotification -->
<!-- source: internal/component/bgp/reactor/session_connection.go — processOpen -->
<!-- source: internal/component/bgp/reactor/session.go — newSession timer callback wiring -->
<!-- source: internal/component/bgp/fsm/timer.go — ResetHoldTimer, StartKeepaliveTimer -->

## RFC deviations

- **`EventKeepaliveTimerExpires` is a no-op in the FSM.** RFC 4271 says
  to send a KEEPALIVE and stay in OpenConfirm. Ze fires the event from
  the callback, but the actual send happens in the callback body in
  `session.go`, not in the FSM handler. The handler simply observes that
  the event was received and stays in OpenConfirm.
  <!-- source: internal/component/bgp/reactor/session.go — OnKeepaliveTimerExpires callback body -->

## Architectural notes

- **Timer setup spans OpenConfirm even though the state is short.**
  The keepalive timer starts on entry and the RFC 9687 send-hold timer
  starts in `handleKeepalive`. By the time Established is reached, both are
  running, unless the negotiated hold time is zero, which stops both.
- **`handleNotification` always stops all timers before firing the FSM
  event.** This is consistent across OpenConfirm, Established, and any
  other state where a NOTIFICATION might arrive.
  <!-- source: internal/component/bgp/reactor/session_handlers.go — handleNotification -->

## Tests exercising this state

- `internal/component/bgp/reactor/openconfirm_keepalive_test.go` -- one
  KEEPALIVE per keepalive interval in OpenConfirm, with and without a BFD
  hold-down; none at hold time zero, and none after the session closes. The
  peer's KEEPALIVE does not delay Ze's next one.
  <!-- source: internal/component/bgp/reactor/openconfirm_keepalive_test.go -->
- `internal/component/bgp/reactor/rfc4271_keepalive_spacing_test.go` -- at a
  hold time of 3 s, Ze's KEEPALIVEs are exactly one second apart through
  OpenConfirm and Established, after an ordinary OPEN, a DelayOpen OPEN and each
  BFD release. KEEPALIVEs from the peer draw none.
  <!-- source: internal/component/bgp/reactor/rfc4271_keepalive_spacing_test.go -->

- `internal/component/bgp/reactor/rfc4271_version_error_peer_test.go` -- a
  NOTIFICATION 2/1 received in OpenConfirm releases the session with no
  NOTIFICATION back and the ConnectRetryCounter unchanged; NOTIFICATION 2/2
  releases it and counts the attempt.
  <!-- source: internal/component/bgp/reactor/rfc4271_version_error_peer_test.go -->
- `internal/component/bgp/reactor/rfc4271_collision_open_receipt_test.go` --
  an OPEN on a second connection, handed to the Reactor as its listener
  would, is resolved against the session in OpenConfirm by BGP Identifier
  (Cease 6/7 on the losing connection). Against an Established session the
  new connection loses, unless the peer advertised Graceful Restart for an
  address family there: then `Session.detectCollision` lets the new
  connection replace it (RFC 4724 Section 4.2).
  <!-- source: internal/component/bgp/reactor/session.go — detectCollision, peerAdvertisedGRFamilies -->
  <!-- source: internal/component/bgp/reactor/rfc4271_collision_open_receipt_test.go -->
- `internal/component/bgp/reactor/rfc4271_fsm_error_peer_test.go` -- an
  UPDATE received in OpenConfirm draws exactly one NOTIFICATION 5/2 and
  releases the session; a KEEPALIVE moves the same Peer to Established with
  no NOTIFICATION.
  <!-- source: internal/component/bgp/reactor/rfc4271_fsm_error_peer_test.go -->

- `internal/component/bgp/fsm/fsm_test.go` — direct state transition
  tests for OpenConfirm, including KEEPALIVE receive and error arms.
  <!-- source: internal/component/bgp/fsm/fsm_test.go -->
- `internal/component/bgp/reactor/session_handlers_test.go` — tests for
  `handleKeepalive` covering the OpenConfirm -> Established handoff.
  <!-- source: internal/component/bgp/reactor/session_handlers_test.go -->
- `internal/component/bgp/reactor/session_test.go` — full session
  handshake through OpenConfirm.
  <!-- source: internal/component/bgp/reactor/session_test.go -->
