# Spec: bmp-sflow-export-rfc-defects

| Field | Value |
|-------|-------|
| Status | design |
| Scope | protocol |
| Priority | P1 |
| Subsystem | bmp |
| Release reason | Four BMP Peer Down and Route Monitoring residuals still misreport BGP sessions to a monitoring collector (missing PDU without `notification` grant, local Event 18 closes including write-budget expiry reported as remote TCP failure, Route Monitoring sent for unannounced peers, and missing `pmacct` Peer Down reason interop). |
| RFC gaps | RFC7854-x-10, RFC7854-4.9-1 |
| Depends | - (sFlow D2 split to `spec-sflow-export-rfc-defects` (closed in 2d509d3946); RFC 7854 Section 3.3 landed in `dce906c381`; `spec-bgp-rs-replacement-on-withdrawal` closed in `f1d0477b3d`; D1 core landed in `4ef90497c6`, `ecba2d9147`, `b3dc0806e5`) |
| Phase | - |
| Handoff | - |
| Updated | 2026-11-26 |

Scope is protocol: this spec keeps its original filename so existing citations in `plan/release/fixes/spec-bmp-late-attach-and-forked.md`, `plan/release/fixes/spec-bmp-locrib-dump-end-of-rib-before-routes.md`, `plan/journal/`, and `plan/records/` stay valid. Its sFlow v5 half (D2, `SFLOW-V5-x-11`, and the two multi-homed agent-address `.ci` tests) was split into `spec-sflow-export-rfc-defects` (closed in 2d509d3946) so the flow-export/system-plugins door and the BGP/BMP doors are owned separately (`ai/META-DECISIONS.md`).

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Owner decisions

| ID | Topic | Date | Decision |
|----|-------|------|----------|
| OD-0 | Landed BMP D1 architecture vs older pre-`4ef90497c6` draft | 2026-11-14 | Thomas: "we now support BMP this is historical and out of date." The landed architecture (`sessionCloseFor` in `peer_close.go`, `PeerInfo.CloseFSMEvent`, `StructuredEvent.FSMEvent`, `PeerInfo.CloseNotification`, `peerDownFor` reason 4 for `rpc.ReasonTCPFailure`, `enforced` verdicts `RFC7854-x-10` and `RFC7854-4.9-1`) is the baseline; the pre-`4ef90497c6` Q-1/Q-3/Q-9 draft (no FSM event, reason 1 on unsent NOTIFICATION) is retired history. Live work is strictly residuals R-1..R-4 below. |
| OD-3 | Write-budget expiry and write-path close reason (R-2) | 2026-11-14 | Asked whether a write-budget expiry (`ErrWriteBudgetExpired`) should reach plugins as a local close rather than `tcp-failure`, Thomas answered "Yes" and then "Move it to the BMP" when shown the same derivation misreports to BMP collectors as RFC 7854 Section 4.9 reason 4 (remote close) instead of reason 2 (local close). Owned here as release work under R-2, superseding `spec-bgp-session-write-wedge-plugin-close-reason`. |

## Task

The original D1 defect (every close without a NOTIFICATION reported as BMP Peer Down reason 2 with event 0, reason 4 never sent) landed in `4ef90497c6`, `ecba2d9147`, and `b3dc0806e5`: `sessionCloseFor` derives one close per down, `peerDownFor` sends reason 4 for `rpc.ReasonTCPFailure` and reason 2 carrying the observed RFC 4271 event code for `rpc.ReasonLocalClose`, and `RFC7854-x-10` and `RFC7854-4.9-1` are `enforced`.

Four live BMP residuals remain at HEAD (verified at every producer on 2026-11-26):

| ID | Defect at HEAD | Producer | RFC / Rule text |
|----|----------------|----------|-----------------|
| R-1 | A closing NOTIFICATION PDU reaches BMP only via `BMPPlugin.notifyCache`, populated from `rpc.EventKindNotification` events (`cacheNotificationPDU`). On a bus binding that grants `state` without `notification`, `notifyCache` is empty and `peerDownFor` falls through to reason 2 ("No notification message was sent."), which contradicts the delivered NOTIFICATION. | `internal/component/bgp/plugins/bmp/bmp_events.go::peerDownFor`, `cacheNotificationPDU`; `internal/component/bgp/server/events.go::getStructuredStateEvent`; `internal/component/bgp/reactor/peer_stats.go::closingNotification` | RFC 7854 Section 4.9: "Reason 1: The local system closed the session.  Following the Reason is a BGP PDU containing a BGP NOTIFICATION message that would have been sent to the peer." / "Reason 2: The local system closed the session.  No notification message was sent." / "Reason 3: The remote system closed the session with a notification message.  Following the Reason is a BGP PDU containing the BGP NOTIFICATION message as received from the peer." |
| R-2 | `sessionCloseFor` exempts only `ErrCongestionTeardown` on Event 18 (`EventTCPConnectionFails`). Other local closes Ze initiates with no NOTIFICATION that leave on Event 18 — `ErrWriteBudgetExpired` (OD-3), `errRawOwnership` (`finishRawWrite`), and `context.Canceled` (`StopForRestart` / `Peer.Stop`) — return `rpc.ReasonTCPFailure` to every `state` plugin and BMP Peer Down reason 4 ("The remote system closed the session without a notification message.") to collectors. Meanwhile `ErrWritePathHeld` marks how a socket dropped rather than who closed it, and has no `sessionCloseFor` / BMP coverage. | `internal/component/bgp/reactor/peer_close.go::sessionCloseFor`; `internal/component/bgp/reactor/session_write_budget.go::recordWriteFailure`; `internal/component/bgp/reactor/session_connection.go::reportWritePathHeld` | RFC 7854 Section 4.9 reason 2 (local system closed, no notification) vs reason 4 (remote system closed without notification). |
| R-3 | `handleSenderUpdate` and `handleSenderPrePolicyOut` stream Route Monitoring for any peer with no check that a Peer Up was sent (`bp.peerUps[se.PeerAddress] != nil`), even though `cacheAdjUpdate` and `handleSenderState` (Peer Down) both gate on `peerUps`. On a binding without `open`, the collector receives Route Monitoring for a peer it was never told is up. (Owned journal row `message-for-a-peer-never-announced.md`, 2026-10-13.) | `internal/component/bgp/plugins/bmp/bmp_events.go::handleSenderUpdate`, `handleSenderPrePolicyOut` | RFC 7854 Section 3.3: "It subsequently sends a Peer Up message over the BMP session for each of its monitored BGP peers that is in the Established state.  It follows by sending the contents of its Adj-RIBs-In ... encapsulated in Route Monitoring messages." and "If any BGP peers for which Peer Up messages were sent transition out of the Established state, corresponding Peer Down messages are sent." |
| R-4 | No independent collector interop scenario verifies Peer Down reasons 1, 3, and 4 against `pmacct` `pmbmpd` (`ai/rules/interop-and-goal-validation.md`). | `test/interop/scenarios/bmp-peerdown-reason-pmacct/`, `internal/le/interoplab/bgp/checkers.go`, `names.go` | RFC 7854 Section 4.9 reasons 1, 3, and 4 (and absence of reason 2 on transport loss). |

Goal:
1. Carry the closing NOTIFICATION body bytes and direction from `Session` through `sessionClose` -> `PeerInfo` -> `rpc.StructuredEvent` (and optional hex `data` on JSON/text down state events), remove `BMPPlugin.notifyCache` (`ai/rules/no-layering.md`), and drive `peerDownFor` from the down event alone so bindings without `notification` still produce exact reason 1 / reason 3 PDUs (R-1).
2. Classify all local Event 18 closes (`ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`) as `rpc.ReasonLocalClose` (BMP reason 2 with Event 18) in `sessionCloseFor`, keep remote transport drops (including those meeting a held write path) as `rpc.ReasonTCPFailure` (BMP reason 4, no Data), and verify version-error NOTIFICATION (Event 24) and `read body` error exit (Event 18) in unit tests (R-2).
3. Gate `handleSenderUpdate` and `handleSenderPrePolicyOut` on `peerUps` (leaving `handleSenderMirror` ungated so pre-Established OPEN mirroring continues), closing `message-for-a-peer-never-announced.md` (R-3).
4. Add and prove the `bmp-peerdown-reason-pmacct` interop scenario (reasons 1, 3, and 4 decoded by `pmacct`, with red-then-green discrimination) and the `bmp-sender-peer-down-without-notification-grant.ci` functional test (R-4).

## Required Reading

### Architecture Docs
- [ ] `ai/doors/system.md` - platform contracts (`pkg/plugin/rpc` is public API; cross-boundary values must be self-contained)
  → Constraint: `CloseNotificationBody` crossing into `PeerInfo` and `rpc.StructuredEvent` must be an immutable copy owned by the session record, never aliasing a pooled read buffer, and cleared in `PutStructuredEvent`.
- [ ] `ai/doors/bgp-engine.md` - BGP engine door covering `reactor/`, `server/`, `format/`
  → Constraint: check the ExaBGP bridge (`internal/exabgp/bridge/bridge_event_state.go`) in the same change whenever close reasons or state-event fields change; document additive fields on their architecture pages.
- [ ] `ai/doors/bgp-plugins.md` - BGP plugins door covering `internal/component/bgp/plugins/bmp/`
  → Constraint: BMP reads only `rpc.StructuredEvent` fields and never imports `reactor/` or `fsm/`; keep `bmp` compatible with `ze_bgp,ze_bmp` build tags and forked transport evolution (`plan/release/fixes/spec-bmp-late-attach-and-forked.md`).
- [ ] `ai/doors/plugin-infra.md` - plugin infrastructure door covering `internal/component/plugin/` and `pkg/plugin/rpc/`
  → Constraint: Ze is pre-release so `pkg/plugin/rpc` needs no version negotiation or compatibility fallback (`ai/META-DECISIONS.md`), but every change is deliberate and documented on its page.
- [ ] `ai/doors/le-tooling.md` - tooling and test harness door covering `internal/le/interoplab/bgp/` and `test/`
  → Constraint: scenario directories are named (never numbered), registered in `internal/le/interoplab/bgp/checkers.go` and `names.go`; `.ci` files assert state, never sleep.
- [ ] `docs/architecture/api/architecture.md` ("Close Reasons") - public close-reason contract
  → Decision: update the `tcp-failure` and `local-close` rows to describe Event 18 local closes (`ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`); Graceful Restart retention (`rpc.ReasonForbidsRetention`) is unchanged because neither `tcp-failure` nor `local-close` forbids retention.
- [ ] `docs/architecture/behavior/peer-lifecycle.md` ("On transition out of StateEstablished") - `sessionCloseFor` and `sessionDown` flow
  → Constraint: update step 4 to reflect the Event 18 local close causes and per-session closing NOTIFICATION body capture.
- [ ] `docs/architecture/api/process-protocol.md`, `docs/architecture/api/json-format.md`, `docs/architecture/api/text-format.md` - state event fields
  → Constraint: document `StructuredEvent.CloseNotificationDirection` and `CloseNotificationBody`, that `state` subscribers receive the closing NOTIFICATION without the `notification` grant, and the optional `data` hex member on JSON/text down state events.
- [ ] `docs/guide/bmp.md` - BMP sender behavior and Peer Down documentation
  → Constraint: add the Peer Down reason-by-cause table, document that reason 1/3 work without `notification` grant and that Route Monitoring requires Peer Up, and note `bmp-peerdown-reason-pmacct`.
- [ ] `docs/architecture/testing/interop.md` - `pmacct` `pmbmpd` interop lab infrastructure
  → Decision: follow `bmp-locrib-pmacct`'s `"reason_type": N` assertion pattern (`pmacctPeerDownReasonSix` in `internal/le/interoplab/bgp/names.go`).
- [ ] `docs/architecture/exabgp-bridge.md` and `internal/exabgp/bridge/bridge_event_state.go` - ExaBGP down reason mapping
  → Decision: `exabgpDownReasons` maps both `rpc.ReasonTCPFailure` and `rpc.ReasonLocalClose` to `"closing connection"`, and `closingNotificationWords` reads `direction`, `code`, `subcode` (ignoring optional `data`), so migrated ExaBGP scripts see zero behavior change.

### RFC Summaries (Scope: protocol)
- [ ] `standards/rfc/short/rfc7854.md` - BMP v3 Peer Down (Section 4.9), session lifecycle (Section 3.3), Route Monitoring (Sections 4.6, 5), Route Mirroring (Section 4.7)
  → Constraint: `RFC7854-x-10` and `RFC7854-4.9-1` are already `enforced`; any edited tagged unit owes `ze-test-judge` approval (`./le rfc approve`), fresh `./le rfc record`, and `./le rfc check`.
- [ ] `standards/rfc/short/rfc4271.md` - Section 8.1 FSM event numbers (`ManualStop` 2, `AutomaticStop` 8, `HoldTimer_Expires` 10, `TcpConnectionFails` 18, `NotifMsgVerErr` 24, `NotifMsg` 25)
  → Constraint: `fsm.Event.Number()` already supplies the registered RFC 4271 event number (0 when unregistered).
- [ ] `standards/rfc/short/rfc4724.md` - Graceful Restart Section 4
  → Constraint: `rpc.ReasonForbidsRetention` stays `true` only for `ReasonNotification` and `ReasonAdjRIBInInvalid`; moving Event 18 local closes from `ReasonTCPFailure` to `ReasonLocalClose` preserves GR retention unchanged.
- [ ] `standards/rfc/short/rfc9069.md` - Loc-RIB Peer Down reason 6
  → Constraint: untouched; `bmp_locrib.go` does not route through `peerDownFor`.

### RFC text read (verbatim, `standards/rfc/full/rfc7854.txt` and `standards/rfc/full/rfc4271.txt`)

| Source | Section | Verbatim quote |
|--------|---------|----------------|
| RFC 7854 | 3.3 | "It subsequently sends a Peer Up message over the BMP session for each of its monitored BGP peers that is in the Established state.  It follows by sending the contents of its Adj-RIBs-In (pre-policy, post-policy, or both, see Section 5) encapsulated in Route Monitoring messages." |
| RFC 7854 | 3.3 | "If any BGP peers for which Peer Up messages were sent transition out of the Established state, corresponding Peer Down messages are sent." |
| RFC 7854 | 4.9 | "Reason 1: The local system closed the session.  Following the Reason is a BGP PDU containing a BGP NOTIFICATION message that would have been sent to the peer." |
| RFC 7854 | 4.9 | "Reason 2: The local system closed the session.  No notification message was sent.  Following the reason code is a 2-byte field containing the code corresponding to the Finite State Machine (FSM) Event that caused the system to close the session (see Section 8.1 of [RFC4271]).  Two bytes both set to 0 are used to indicate that no relevant Event code is defined." |
| RFC 7854 | 4.9 | "Reason 3: The remote system closed the session with a notification message.  Following the Reason is a BGP PDU containing the BGP NOTIFICATION message as received from the peer." |
| RFC 7854 | 4.9 | "Reason 4: The remote system closed the session without a notification message.  This includes any unexpected termination of the transport session, so in some cases both the local and remote systems might consider this to apply." |
| RFC 7854 | 4.9 | "Reason 5: Information for this peer will no longer be sent to the monitoring station for configuration reasons." |
| RFC 7854 | 4.9 (figure) | "Data (present if Reason = 1, 2 or 3)" |
| RFC 4271 | 8.1.4 | "Event 18: TcpConnectionFails - Event indicating that the local system has received a TCP connection failure notice." |

**Key insights:**
- `4ef90497c6` and `b3dc0806e5` already carry `CloseFSMEvent` and `CloseNotification` (direction, code, subcode) on `sessionClose` -> `PeerInfo`, and `FSMEvent` onto `rpc.StructuredEvent`. R-1 simply extends that exact same pipeline with the immutable NOTIFICATION body bytes (`CloseNotificationBody`) and direction (`CloseNotificationDirection`) on `StructuredEvent` and deletes `BMPPlugin.notifyCache`.
- Storing the closing NOTIFICATION body on `Session` (`closingNotifBody atomic.Pointer[[]byte]`, immutable clone) rather than on `Peer` guarantees by construction that a NOTIFICATION PDU never outlives its `Session`, matching the guarantee `TestPeerDownDropsTheNotificationWithTheSession` pinned for `notifyCache`.
- `ErrWritePathHeld` describes a socket-close obstacle (another writer held `writeMu`), not who closed the session: a teardown or hold expiry leaves on its own non-18 stop event (`ReasonLocalClose`), a local Event 18 close (`ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`, `ErrCongestionTeardown`) already sets a local `closeReason` (`ReasonLocalClose`), and a peer TCP drop meeting a held write path really was closed by the remote peer (`ReasonTCPFailure` -> BMP reason 4). So `sessionCloseFor` keeps receiving `leave.cause` (not `leaveCause`), and `ErrWritePathHeld` stays an operator diagnostic (`doctor-bgp-write-path-held`) and `sessionDroppedOwed` suppressor.
- `TestSessionCloseForCoversEveryCause` (`peer_close_test.go:153`) explicitly asserts that an unrelated error (`ErrHoldTimerExpired`) on Event 18 still yields `ReasonTCPFailure`; therefore `sessionCloseFor` uses an explicit predicate `isLocalEvent18Cause(cause)` matching only the four intentional Event 18 local causes (`ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`), keeping all existing tests green without weakening.
- Several existing unit tests in `internal/component/bgp/plugins/bmp/` call `handleStructuredEvent`/`handleSenderUpdate`/`handleSenderPrePolicyOut` with UPDATE events without calling `recordPeerUpFor` first; gating Route Monitoring on `peerUps` (R-3) requires seeding `peerUps` in those unit fixtures (matching production, where Peer Up precedes UPDATEs). `handleSenderMirror` (Route Mirroring) stays ungated because Section 4.7 mirrors OPENs before Established.

## Current Behavior (MANDATORY)

**Source files read (verified at HEAD on 2026-11-26):**
- [ ] `internal/component/bgp/reactor/peer_close.go` - `sessionCloseFor` returns `ReasonNotification` when `notified`, `ReasonAdjRIBInInvalid` when `publicationFailed`, `ReasonLocalClose` for any event != 18, `ReasonLocalClose` for Event 18 only when `errors.Is(cause, ErrCongestionTeardown)`, and `ReasonTCPFailure` otherwise. `leaveCause` joins `ErrWritePathHeld` only for `sessionDroppedOwed`.
- [ ] `internal/component/bgp/reactor/peer_session_end.go` - `leaveSession` captures `event`, `notified`, `cause = closeCause(session)`, `generation`, and `notification = p.closingNotification()`; `sessionDown` fires `session.endEvent()` if the FSM is still Established (covering `read body` error exits), waits for delivery, derives `closed := leave.close(publication.failed.Load())`, and calls `announceDown`.
- [ ] `internal/component/bgp/reactor/peer_stats.go` - `Peer.closingNotification()` returns `plugin.CloseNotification{Direction, Code, Subcode}` (no Data/body bytes); `recordWriteBudgetClose` sets `lastCloseCause = plugin.CloseCauseWriteBudget`.
- [ ] `internal/component/bgp/reactor/session_write.go` - `sendNotificationWithin` and `tryNotificationWithin` build `&message.Notification{ErrorCode, ErrorSubcode, Data}` and call `notificationWritten`, which fires `s.onNotifSent(code, subcode, delivered)` without passing the NOTIFICATION body bytes; `retireWrite` calls `recordWriteFailure(err)` (which sets `ErrWriteBudgetExpired` when `writeBudgetPassed`), seals/closes socket, and signals `errChan`; `finishRawWrite` calls `s.retireWrite(errRawOwnership)`.
- [ ] `internal/component/bgp/reactor/session_handlers.go` - `handleNotification` unpacks `body`, calls `s.onNotifRecv(code, subcode)` without saving a copy of `body`, and fires `notificationEvent(notif)` (`EventNotifMsgVerErr` 24 or `EventNotifMsg` 25).
- [ ] `internal/component/bgp/reactor/session.go` - `Session.Run` cancel goroutine sets `s.setCloseReason(ctx.Err())` on `<-ctx.Done()` (`context.Canceled` for `StopForRestart` / `Peer.Stop`) and closes socket, leaving Established on Event 18.
- [ ] `internal/component/bgp/reactor/session_connection.go` - `reportWritePathHeld` sets `writePathHeldReported` and raises `doctor-bgp-write-path-held`.
- [ ] `internal/component/bgp/reactor/reactor_api.go` - `apiStateObserver.OnPeerClosed` copies `CloseFSMEvent` and `CloseNotification` onto `plugin.PeerInfo`.
- [ ] `internal/component/bgp/server/events.go` - `getStructuredStateEvent` copies `Reason` and `FSMEvent` onto `rpc.StructuredEvent`, but copies neither `CloseNotification` direction nor NOTIFICATION body bytes.
- [ ] `pkg/plugin/rpc/bridge.go` - `StructuredEvent` holds `Reason` and `FSMEvent`, zeroed in `PutStructuredEvent`, with no closing NOTIFICATION fields.
- [ ] `internal/component/bgp/format/session_events.go`, `text_json.go`, `text_human.go` - `appendCloseNotificationJSON` and `appendCloseNotificationText` write `direction`, `code`, `subcode` without `data`.
- [ ] `internal/component/bgp/plugins/bmp/bmp.go`, `bmp_events.go`, `bmp_replay.go` - `BMPPlugin` holds `notifyCache map[string]*notifyPDU` filled by `cacheNotificationPDU` on `EventKindNotification`; `clearPeerState` reads and deletes `notifyCache` and calls `peerDownFor(notify, se.Reason, se.FSMEvent)`. Without a cached NOTIFICATION, `ReasonNotification` falls through to reason 2. `cacheAdjUpdate` and `handleSenderState` (down arm) both check `bp.peerUps[se.PeerAddress]`, while `handleSenderUpdate` and `handleSenderPrePolicyOut` stream Route Monitoring without checking `peerUps`.
- [ ] `internal/exabgp/bridge/bridge_event_state.go` - `exabgpDownReasons` maps `ReasonTCPFailure`, `ReasonLocalClose`, and `ReasonAdjRIBInInvalid` all to `"closing connection"`; `closingNotificationWords` reads `direction`, `code`, `subcode`.
- [ ] `internal/le/interoplab/bgp/checkers.go`, `names.go` - `bmp-locrib-pmacct` asserts `"reason_type": 6` (`pmacctPeerDownReasonSix`); no `bmp-peerdown-reason-pmacct` scenario exists.

**Behavior to preserve:**
- `peerDownFor` continues to emit reason 5 with no Data for `rpc.ReasonPeerRemoved`, reason 4 with no Data for `rpc.ReasonTCPFailure`, reason 2 with 2-octet `FSMEvent` Data for `rpc.ReasonLocalClose` / `rpc.ReasonAdjRIBInInvalid`, and reason 1 / 3 carrying the complete 19-byte-header + body BGP NOTIFICATION PDU when a NOTIFICATION closed the session.
- A peer never reported up (`peerUps[addr] == nil`) still gets no Peer Down (RFC 7854 Section 3.3, `TestPeerDownIsNotSentForAPeerNeverReportedUp`).
- Loc-RIB Peer Down reason 6 (`bmp_locrib.go`, `bmp-locrib-pmacct`) is untouched.
- Route Mirroring (`handleSenderMirror`) continues to mirror all BGP message types including OPENs and NOTIFICATIONs before or during Established regardless of `peerUps`.
- Graceful Restart retention (`rpc.ReasonForbidsRetention`) is unchanged: both `ReasonTCPFailure` and `ReasonLocalClose` retain routes; `ReasonNotification` and `ReasonAdjRIBInInvalid` forbid retention.
- ExaBGP bridge output (`exabgpDownReason`) is unchanged: both `ReasonTCPFailure` and `ReasonLocalClose` map to `"closing connection"`, and a NOTIFICATION with empty Data writes byte-identical JSON/text on Ze state events.
- `TestSessionCloseForCoversEveryCause` existing rows remain green unchanged.

**Behavior to change:**
- R-1: `Session` captures the delivered/received closing NOTIFICATION body bytes; `sessionClose` -> `PeerInfo` -> `rpc.StructuredEvent` carries `CloseNotificationDirection` and `CloseNotificationBody` (and JSON/text down state events include optional `data` hex when non-empty); `BMPPlugin.notifyCache`, `notifyPDU`, and `cacheNotificationPDU` are deleted; `peerDownFor` reads the closing NOTIFICATION from the down `StructuredEvent` alone (logging a WARN if `ReasonNotification` ever arrives with missing direction/body).
- R-2: `sessionCloseFor` treats Event 18 closes whose recorded cause matches `isLocalEvent18Cause` (`ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`) as `rpc.ReasonLocalClose` with Event 18 (BMP reason 2 with `00 12`), while remote drops and held-write-path remote drops remain `rpc.ReasonTCPFailure` (BMP reason 4, no Data).
- R-3: `handleSenderUpdate` and `handleSenderPrePolicyOut` return early without sending Route Monitoring (or populating dedup state) when `bp.peerUps[se.PeerAddress] == nil`.
- R-4: Add `test/interop/scenarios/bmp-peerdown-reason-pmacct/` + checker proving `pmacct` decodes `"reason_type": 1`, `"reason_type": 3`, and `"reason_type": 4` (with `"reason_type": 2` absent), and add `test/plugin/bmp-sender-peer-down-without-notification-grant.ci`.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Reactor close derivation | `internal/component/bgp/reactor/peer_close.go`, `sessionCloseFor`, `closeCause`; `Session.setCloseReason` (`session_connection.go`) | Derives one close per down (`ReasonNotification`, `ReasonAdjRIBInInvalid`, `ReasonLocalClose`, `ReasonTCPFailure`) plus RFC 4271 `FSMEvent`; on Event 18 exempts only `ErrCongestionTeardown` | Extends (R-2, OD-3): widens the Event 18 local-cause check to `isLocalEvent18Cause` covering `ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, and `context.Canceled`; keeps `ErrWritePathHeld` outside `sessionCloseFor` so remote drops meeting a held write path stay `ReasonTCPFailure` |
| Write-path close causes | `internal/component/bgp/reactor/session_write_budget.go`, `ErrWriteBudgetExpired`, `recordWriteFailure`; `peer_close.go`, `ErrWritePathHeld`, `leaveCause`, `sessionDroppedOwed` | Records `ErrWriteBudgetExpired` via first-writer-wins `setCloseReason` and reports `doctor-bgp-peer-not-reading`; `leaveCause` joins `ErrWritePathHeld` for `sessionDroppedOwed` | Extends (R-2, OD-3): `sessionCloseFor` reads the existing `ErrWriteBudgetExpired` close reason; no second close-cause store is added |
| Closing NOTIFICATION on down event | `internal/component/bgp/reactor/peer_stats.go`, `Peer.closingNotification`; `plugin.CloseNotification` (`types_bgp.go`); `format/session_events.go`, `appendCloseNotificationJSON`, `appendCloseNotificationText` | Carries `Direction`, `Code`, `Subcode` of the delivered/received closing NOTIFICATION to JSON/text `state` subscribers, but carries neither body/Data bytes nor anything onto `rpc.StructuredEvent` | Extends (R-1): captures immutable body bytes on `Session` (`closingNotifBody`), forwards via `sessionClose` -> `PeerInfo.CloseNotificationBody` -> `rpc.StructuredEvent` (`CloseNotificationDirection`, `CloseNotificationBody`, zeroed in `PutStructuredEvent`) and optional `data` hex in JSON/text |
| BMP Peer Down reason selection and NOTIFICATION cache | `internal/component/bgp/plugins/bmp/bmp_events.go`, `peerDownFor`, `clearPeerState`, `cacheNotificationPDU`; `bmp.go`, `notifyCache`, `notifyPDU` | Reads `notifyCache` (populated only by `notification` events) for reason 1/3, falls through to reason 2 when absent, emits reason 5 for `removed` and reason 4 for `tcp-failure` | Replaces cache (R-1): deletes `notifyCache`, `notifyPDU`, `cacheNotificationPDU` (`ai/rules/no-layering.md`) and drives `peerDownFor` from `se.CloseNotificationDirection` and `se.CloseNotificationBody` on the down event alone |
| BMP Peer Up tracking | `internal/component/bgp/plugins/bmp/bmp_events.go`, `recordPeerUp`, `BMPPlugin.peerUps`; `bmp_replay.go`, `cacheAdjUpdate` | Tracks peers reported up to collectors; gates Peer Down (`cause.reported`) and `cacheAdjUpdate`, but not `handleSenderUpdate` or `handleSenderPrePolicyOut` | Extends (R-3): gates `handleSenderUpdate` and `handleSenderPrePolicyOut` on the same `peerUps` map (leaving `handleSenderMirror` ungated) |
| Plugin close reasons and GR retention | `pkg/plugin/rpc/enums.go`, `ReasonLocalClose`, `ReasonTCPFailure`, `ReasonForbidsRetention`; `docs/architecture/api/architecture.md`, "Close Reasons" | Public reason constants read by every `state` subscriber; GR retains alike for `ReasonLocalClose` and `ReasonTCPFailure` | Extends (R-2): reuses existing `ReasonLocalClose` with no new reason name; updates `enums.go` comments and `architecture.md` "Close Reasons" table |
| ExaBGP bridge down words | `internal/exabgp/bridge/bridge_event_state.go`, `exabgpDownReasons`, `closingNotificationWords` | Maps `tcp-failure`, `local-close`, `adj-rib-in-invalid` all to `"closing connection"` and formats `notification <dir> (<code>,<subcode>)` | Does not apply (checked unchanged): both `ReasonTCPFailure` and `ReasonLocalClose` produce `"closing connection"` and `closingNotificationWords` ignores optional `data` |
| `pmacct` BMP interop lab | `test/interop/scenarios/bmp-locrib-pmacct/`; `internal/le/interoplab/bgp/checkers.go`, `names.go` (`pmacctPeerDownReasonSix`) | Runs FRR + Ze + `pmacct` `pmbmpd` and asserts decoded JSON `"reason_type": 6` | Extends (R-4): adds sibling `bmp-peerdown-reason-pmacct` asserting `"reason_type": 1`, `"reason_type": 3`, and `"reason_type": 4` (with `"reason_type": 2` absent) |
| Landed D1 core (`4ef90497c6`, `ecba2d9147`, `b3dc0806e5`, `dce906c381`) | `peer_close.go`, `bmp_events.go`, `rfc7854_peerdown_data_test.go`, `standards/rfc/audit/rfc7854/` | Already implements reason 4 on `ReasonTCPFailure`, reason 2 with `FSMEvent`, Section 3.3 `reported` guard, and `enforced` verdicts for `RFC7854-x-10` and `RFC7854-4.9-1` | Preserves (OD-0): baseline preserved and extended only for R-1..R-4 |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/doors/system.md` | A plugin can run in another process | the door every change reads | "What crosses a boundary is a self-contained value." | agrees | `CloseNotificationBody` is cloned out of pooled read/write buffers on `Session` before crossing into `PeerInfo` and `rpc.StructuredEvent`, and cleared in `PutStructuredEvent` |
| `docs/architecture/core-design.md` | Write Deadline | the `// Design:` page of `session.go`, `session_write.go`, `session_handlers.go`, `reactor_api.go`, `server/events.go`, `bmp.go`, `bmp_events.go`; anchored to `peer_close.go`, `peer_session_end.go`, `bridge.go` | "An expiry records `ErrWriteBudgetExpired` as the session's close reason, with the budget and the write's own error." | agrees | R-2 reads that existing `ErrWriteBudgetExpired` close reason in `sessionCloseFor` without changing how `recordWriteFailure` records or reports write-budget expiry |
| `docs/architecture/buffer-architecture.md` | When a copy is deliberate | the `// Design:` page of `session.go`; anchored to `session.go`, `session_write.go`; modified by this spec | "A copy on the wire path MUST match one of the triggers below. A copy that fits none of them is a defect until this table names the new trigger." | agrees | R-1's closing NOTIFICATION body copies on `Session` (`handleNotification` cloning out of the read buffer and `notificationWritten` copying the delivered body) are deliberate cold-teardown copies and are added as a named trigger row in this table in the same change |
| `docs/architecture/api/architecture.md` | Close Reasons | anchored to `session.go`, `session_write.go`, `peer_close.go`, `peer_session_end.go`, `reactor_api.go`, `types_bgp.go`, `bridge.go`, `enums.go`, `events.go`, `text_json.go`, `text_human.go`; modified by this spec | "No NOTIFICATION reached the peer, and ze closed the session on any other event" | departs | Per Thomas's OD-3 decision (2026-11-14), Event 18 closes Ze initiates locally without a NOTIFICATION (`ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`, beside existing `ErrCongestionTeardown`) report `local-close` (BMP reason 2) rather than `tcp-failure` (BMP reason 4). The `Close Reasons` rows on this page are updated in the same change |
| `docs/architecture/behavior/fsm-active.md` | TL;DR | anchored to `internal/component/bgp/reactor/session.go` | | silent | Covers Active-state FSM transitions; silent on Established close-reason derivation and BMP |
| `docs/architecture/behavior/fsm-connect.md` | TL;DR | anchored to `internal/component/bgp/reactor/session.go` | | silent | Covers Connect-state FSM transitions; silent on Established close-reason derivation and BMP |
| `docs/architecture/behavior/fsm-established.md` | TL;DR | anchored to `session.go`, `session_write.go`, `session_handlers.go` | | silent | Covers Established-state FSM event handling; silent on `sessionCloseFor` Event 18 local causes and BMP Peer Down/Route Monitoring |
| `docs/architecture/behavior/fsm-idle.md` | TL;DR | anchored to `internal/component/bgp/reactor/session.go` | | silent | Covers Idle-state FSM transitions; silent on Established close-reason derivation and BMP |
| `docs/architecture/behavior/fsm-open-confirm.md` | TL;DR | anchored to `session.go`, `session_handlers.go` | | silent | Covers OpenConfirm-state FSM transitions; silent on Established close-reason derivation and BMP |
| `docs/architecture/behavior/fsm-open-sent.md` | TL;DR | anchored to `session.go`, `session_handlers.go` | | silent | Covers OpenSent-state FSM transitions; silent on Established close-reason derivation and BMP |
| `docs/architecture/behavior/fsm.md` | Reactor Notification | the `// Design:` page of `peer_session_end.go`; anchored to `session.go`, `session_write.go`, `session_handlers.go`, `peer_close.go`, `peer_session_end.go`, `reactor_api.go` | "Derive the close once (`sessionCloseFor`, `peer_close.go`) from the leave record and from whether the receive publication failed, which is final only now" | agrees | R-1 and R-2 preserve the single `sessionDown` -> `sessionCloseFor` derivation, extending the leave record only with the session's immutable closing NOTIFICATION body and Event 18 local-cause classification |
| `docs/architecture/behavior/peer-lifecycle.md` | FSM state callback | the `// Design:` page of `peer_close.go`, `peer_close_test.go`; anchored to `session.go`, `session_write.go`, `session_handlers.go`, `peer_close.go`, `peer_session_end.go`, `reactor_api.go`, `server/events.go`; modified by this spec | "`rpc.ReasonTCPFailure` for Event 18 without either, and `rpc.ReasonLocalClose` for any other event without either." | departs | Per Thomas's OD-3 decision (2026-11-14), R-2 reclassifies Event 18 closes Ze initiates locally without a NOTIFICATION (`ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`, alongside `ErrCongestionTeardown`) to `rpc.ReasonLocalClose` (BMP reason 2) instead of `rpc.ReasonTCPFailure` (BMP reason 4), matching the departure recorded on `docs/architecture/api/architecture.md`; step 4 of this page is updated in the same change |
| `docs/architecture/congestion-industry.md` | Sources | anchored to `session.go`, `session_write.go` | | silent | Industry congestion-handling reference; silent on close-reason derivation and BMP |
| `docs/architecture/edge-cases/extended-message.md` | TL;DR | anchored to `session.go`, `session_write.go` | | silent | Covers RFC 8654 65535-octet messages; silent on close-reason derivation and BMP Peer Down/Route Monitoring |
| `docs/architecture/encoding-context.md` | TL;DR (Read This First) | anchored to `internal/component/bgp/reactor/session.go` | | silent | Covers per-peer `EncodingContext` and `ContextID`; silent on close-reason derivation and BMP |
| `docs/architecture/forward-congestion-pool.md` | Invariant | anchored to `session.go`, `session_write.go` | | silent | Covers outbound forwarding congestion pool; silent on write-budget/raw-ownership close reasons and BMP Peer Down/Route Monitoring |
| `docs/architecture/memory/lifetime-contracts.md` | TL;DR | anchored to `internal/component/bgp/reactor/session.go` | "To use bytes past the boundary a consumer must **retain** them (take a reference) or **own** a copy — always *before* the boundary." | agrees | `Session.handleNotification` clones the borrowed NOTIFICATION body via `bytes.Clone(body)` into `s.closingNotifBody` before returning and before the read buffer recycles at the handler boundary, so `PeerInfo` and `StructuredEvent` own an independent copy |
| `docs/architecture/message-buffer-design.md` | Overview | anchored to `internal/component/bgp/reactor/session.go` | | silent | Covers message framing buffer design; silent on close-reason derivation and BMP |
| `docs/architecture/rib-transition.md` | Executive Summary | anchored to `internal/component/bgp/reactor/session.go` | | silent | Covers RIB plugin transition; silent on close-reason derivation and BMP |
| `docs/architecture/update-building.md` | TL;DR (Read This First) | anchored to `session.go`, `session_write.go` | | silent | Covers UPDATE wire construction; silent on close-reason derivation and BMP |
| `ai/doors/bgp-engine.md` | Who depends on it from outside | the door covering `internal/component/bgp/{reactor,server,format}/*` | "A change to an event field, a keyword of `update text`, a command word or an RPC field breaks code that is not in this repository. Change it on purpose, with its page, and check the ExaBGP bridge in the same change." | agrees | Optional `data` on closing `notification` and `StructuredEvent` fields are additive, documented on their pages, and verified unchanged against `internal/exabgp/bridge/bridge_event_state.go` |
| `docs/architecture/api/update-syntax.md` | Status | anchored to `session_write.go`, `text_human.go` | | silent | Covers `update text` route syntax; silent on state-down closing NOTIFICATIONs and BMP |
| `docs/architecture/bgp/structural-forwarding.md` | Four costs, and what replaced them | anchored to `internal/component/bgp/reactor/session_write.go` | | silent | Covers zero-copy forwarding path; silent on close-reason derivation and BMP |
| `docs/architecture/plugin/rib-storage-design.md` | Overview | anchored to `session_write.go`, `pkg/plugin/rpc/enums.go` | | silent | Covers RIB storage and source-down replacement; silent on Event 18 local close causes and BMP Peer Down/Route Monitoring |
| `docs/architecture/route-selection.md` | Overview | anchored to `internal/component/bgp/reactor/session_write.go` | | silent | Covers BGP best-path selection; silent on close-reason derivation and BMP |
| `docs/architecture/testing/interop.md` | The suites, one per protocol area | the `// Design:` page of `interoplab/bgp/checkers.go`, `names.go`; anchored to `session_write.go`, `checkers.go`, `names.go`; modified by this spec | "A scenario directory is NAMED and carries no numeric prefix." | agrees | New `bmp-peerdown-reason-pmacct` lives under `test/interop/scenarios/bmp-peerdown-reason-pmacct/`, registers in `checkers.go` and `names.go`, and is added to this page |
| `docs/architecture/wire/messages.md` | TL;DR (Read This First) | anchored to `session_write.go`, `session_handlers.go` | | silent | Covers BGP wire message byte formats; silent on close-reason derivation and BMP |
| `docs/architecture/wire/mp-nlri-ordering.md` | Key Insight | anchored to `internal/component/bgp/reactor/session_write.go` | | silent | Covers MP_REACH/MP_UNREACH attribute ordering; silent on close-reason derivation and BMP |
| `docs/architecture/wire/nlri-bgpls.md` | MP_REACH next hop | anchored to `session_write.go`, `reactor_api.go` | | silent | Covers BGP-LS NLRI wire layout; silent on close-reason derivation and BMP |
| `docs/architecture/api/commands.md` | Transport Request Metadata | anchored to `peer_close.go`, `reactor_api.go`, `pkg/plugin/rpc/bridge.go` | "Request bodies and plugin RPC payloads do not carry identity fields. Caller identity is injected only by trusted transport wiring." | agrees | Extending `rpc.StructuredEvent` in `pkg/plugin/rpc/bridge.go` with `CloseNotificationDirection` and `CloseNotificationBody` carries only BGP wire close facts and adds no caller-identity fields to plugin RPC payloads |
| `docs/architecture/api/text-format.md` | Current Format | anchored to `peer_close.go`, `reactor_api.go`, `session_events.go`, `text_human.go`; modified by this spec | "All parsed text events start with `peer <address> remote as <asn>`." | agrees | Optional `data <hex>` after `notification <dir> <code> <subcode>` preserves the uniform text header and whitespace token invariants and updates this page |
| `docs/architecture/api/process-protocol.md` | Structured Event Delivery | the `// Design:` page of `types_bgp.go`, `pkg/plugin/rpc/bridge.go`; anchored to `peer_session_end.go`, `reactor_api.go`, `types_bgp.go`, `bridge.go`, `enums.go`, `events.go`; modified by this spec | "`StructuredEvent` instances are pooled via `GetStructuredEvent`/`PutStructuredEvent` to eliminate per-event heap allocations on the hot path." | agrees | New `CloseNotificationDirection` and `CloseNotificationBody` fields on `StructuredEvent` are cleared in `PutStructuredEvent` and documented in this section |
| `docs/architecture/config/transaction-protocol.md` | 1. Design Principles | anchored to `internal/component/bgp/reactor/reactor_api.go` | | silent | Covers config verify/apply/rollback transactions; silent on close-reason derivation and BMP |
| `ai/doors/plugin-infra.md` | Who depends on it from outside | the door covering `types_bgp.go`, `pkg/plugin/rpc/{bridge,enums,bridge_test}.go` | "A field or method name in `rpc` is wire, not Go: renaming a JSON tag breaks every plugin written in another language." | agrees | No existing RPC method or JSON tag is renamed; `CloseNotificationDirection` and `CloseNotificationBody` are additive `StructuredEvent` fields documented in `process-protocol.md` |
| `docs/architecture/api/ipc_protocol.md` | Event Format (Engine → Plugin) | the `// Design:` page of `pkg/plugin/rpc/enums.go`; anchored to `bridge.go`, `enums.go`, `text_json.go`, `text_human.go` | "JSON with `type` field indicating which key contains the payload." | agrees | State-down JSON remains inside the existing `{"type":"bgp","bgp":{...}}` envelope with optional `data` inside `notification`, and no `rpc` enum wire spelling changes |
| `docs/architecture/api/json-format.md` | State Events | the `// Design:` page of `session_events.go`, `text_json.go`, `text_human.go`; anchored to `bridge.go`, `events.go`, `session_events.go`, `text_json.go`, `text_human.go`; modified by this spec | "When the reason is `notification`, the down also names the NOTIFICATION that closed the session: which way it went (`sent` or `received`) and its code and subcode." | agrees | Preserves `direction`, `code`, `subcode` and exclusion of unsent NOTIFICATIONs, adds optional `"data":"<hex>"` only when the NOTIFICATION carries Data, and updates this section |
| `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md` | Redistribution source identity | anchored to `pkg/plugin/rpc/bridge.go` | | silent | Covers IPsec/IKEv2 XFRM child SA installation; silent on BGP close reasons and BMP |
| `docs/architecture/plugin/show-enrichers.md` | The decisions | anchored to `pkg/plugin/rpc/bridge.go` | | silent | Covers CLI show enrichers; silent on BGP close reasons and BMP |
| `docs/architecture/exabgp-bridge.md` | The text encoder is ExaBGP's own, ported | anchored to `internal/component/bgp/server/events.go` | "ze's `tcp-failure`, `local-close` and `adj-rib-in-invalid` are `closing connection`" | agrees | Moving Event 18 local closes from `tcp-failure` to `local-close` keeps `"closing connection"` unchanged for migrated ExaBGP scripts, and `closingNotificationWords` ignores optional `data` |
| `docs/architecture/meta/role.md` | Keys Set | anchored to `internal/component/bgp/server/events.go` | | silent | Covers RFC 9234 OTC route metadata keys; silent on close reasons and BMP |
| `docs/architecture/plugin/plugin-system.md` | Where each layer lives | anchored to `internal/component/bgp/server/events.go` | | silent | Covers plugin registration, startup tiers, and claims; silent on BGP close reasons and BMP Peer Down/Route Monitoring |
| `docs/architecture/api/text-coverage.md` | Message Type Coverage | anchored to `text_json.go`, `text_human.go` | | silent | Tracks text-format message type coverage; silent on closing NOTIFICATION Data and BMP |
| `docs/architecture/wire/nlri.md` | TL;DR (Read This First) | anchored to `internal/component/bgp/format/text_json.go` | | silent | Covers NLRI wire codecs; silent on close-reason derivation and BMP |
| `docs/architecture/api/text-parser.md` | Current Parser | anchored to `internal/component/bgp/format/text_human.go` | | silent | Covers text UPDATE parser; silent on state-down closing NOTIFICATION Data and BMP |
| `docs/architecture/api/birdwatcher-compat.md` | Status of this document | anchored to `internal/component/bgp/plugins/bmp/bmp.go` | | silent | Covers Looking Glass birdwatcher API; silent on BMP sender Peer Down and Route Monitoring |
| `ai/doors/bgp-plugins.md` | Boundaries | the door covering `internal/component/bgp/plugins/bmp/*` | "A plugin never imports another plugin's implementation (`./le arch tier check`)." | agrees | `bgp-bmp` reads only `pkg/plugin/rpc.StructuredEvent` fields and imports nothing from `reactor`, `fsm`, or other plugins |
| `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md` | Decisions | anchored to `internal/le/interoplab/bgp/checkers.go` | | silent | Covers OSPF IPsec auth interop; silent on BMP Peer Down reasons |
| `ai/doors/le-tooling.md` | Where it sits | the door covering `internal/le/interoplab/bgp/{checkers,names}.go`, `test/plugin/bmp-sender-peer-down-without-notification-grant.ci` | "Interop scenarios live under `test/interop*/` and run through `internal/le/interoplab` (`docs/architecture/testing/interop.md`)." | agrees | `bmp-peerdown-reason-pmacct` lives under `test/interop/scenarios/` and registers in `internal/le/interoplab/bgp/checkers.go` and `names.go`; the `.ci` test lives under `test/plugin/` |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "A commit fails when it configures a feature that programs only the Linux kernel, or that reads only what the Linux kernel sees of the traffic, while the interfaces run on VPP. Two host-side uses stay accepted, so that mixed setups remain possible once VRFs are added: a `fib kernel` block beside a `fib vpp` block, which programs the Linux route table for the router's own traffic, and `sysctl`, which sets the Linux kernel's own tunables. A `fib kernel` block with no `fib vpp` block beside it is refused, for now." | agrees | Touches only BGP session close derivation and BMP monitoring, adding no kernel-only data-plane feature under VPP |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "A configuration that holds such a mismatch is refused at daemon start as well as at commit, reload and `ze config validate`, by one verdict that is the same at each." | agrees | Adds no config validation path or bypass for kernel/VPP mismatches (and agrees with the 2026-11-26 supersession at start below) |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "The VPP firewall verifier, not a YANG annotation, decides whether `connection-state` and `mark-set` are accepted on VPP. The `ze:backend` annotation of `flow-offload` is deleted with theirs; `flow-offload` stays refused on VPP because VPP has no flowtable and the `flowtable` list keeps its `ze:backend "kernel"` annotation." | agrees | Does not touch VPP firewall verification or YANG `ze:backend` annotations |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "Every data-plane selector names the plane it programs, `kernel` or `vpp`: `interface backend`, `firewall backend` and `traffic control backend` take `kernel` where they took `netlink`, `nft` and `tc`, and each defaults to `kernel`; the `fib` blocks already name `kernel` and `vpp`. The plane a registration declares and the value a `ze:backend` annotation names are the same word. A second implementation on the same plane, such as eBPF, takes a value of its own when it exists. In Thomas's words (voice-transcribed): "should tc and netfilter be renamed to kernel? so we have vpp and kernel?", then "please do it"." | agrees | Adds or renames no data-plane selector or backend registration |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "BGP egress next-hop rewriting belongs exclusively in the export filter chain, not under session configuration (`session { next-hop }`). Ze automatically appends `next-hop auto` at the end of the export chain when no earlier export filter has already set a next-hop outcome (`self`, `unchanged`, or an explicit address), so ordinary eBGP rewrites to self while iBGP and route-server clients preserve the received next hop. In Thomas's words (voice-transcribed): "I would think that all the rewrite should be in the prefix export and not under configuration. I believe we should automatically add to the export prefix list the auto at the end of the list if not defined with something else. So if no one, for example, used a self or unchanged, we should automatically change it on eBGP. Because otherwise we have two ways to modify packets on the way out to the peer.", then "Unify into the export chain it is the way I want it."" | agrees | Does not touch BGP egress next-hop rewriting or export filter chains |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "Egress export chains configure next-hop rewriting through one underlying `policychain.Sets` next-hop intent exposed in two authoring forms: `policy { modify <name> { set { next-hop self \| unchanged \| auto \| <ip>; } } }` for matched/conditional rules, and built-in chain references `next-hop:self`, `next-hop:unchanged`, and `next-hop:auto` for peer-wide policy without a wrapper `modify` block. Selected by Thomas on 2026-11-23 ("Option A: Extend policy modify (self\|unchanged\|auto\|<ip>) AND provide built-in next-hop:self / next-hop:unchanged / next-hop:auto chain refs")." | agrees | Does not modify `policy { modify }`, `policychain.Sets`, or `next-hop:*` chain references |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "Built-in `next-hop:auto`, `next-hop:self`, and `next-hop:unchanged` are BGP engine steps compiled into `policychain.Chain` (parallel to `loop-detection`), never external plugin RPCs or a `pkg/plugin/rpc.FilterInsertion` tail extension. Config loading appends `next-hop:auto` at the tail of every export chain unless an unconditional `next-hop:self`, `next-hop:unchanged`, or `next-hop:auto` is already present, leaving `Policy.Configured()` false for unconfigured chains; operators override via `next-hop:unchanged`, and `inactive:next-hop:auto` is refused. Selected by Thomas on 2026-11-23 ("Option A: Built-in BGP engine step appended at config compile time (like loop-detection; zero RPC; override via next-hop:unchanged, no inactive:next-hop:auto)")." | agrees | Adds no filter insertion or policy-chain step |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "Within an export chain, explicit next-hop sets (`self`, `unchanged`, `auto`, or an IP address) use standard last-write-wins folding while the auto-appended trailing `next-hop:auto` acts only when next-hop is still unset. For a whole-UPDATE raw override (`wireOverride`), Ze compares each emitted next-hop field against the received UPDATE (matching `forward_med.go` provenance): trailing `auto` is skipped only when the raw override changed the next-hop bytes or an earlier chain member already selected `unchanged`/`self`/explicit. Selected by Thomas on 2026-11-23 ("Option A: Provenance check on raw overrides (like MED): skip trailing auto only when the raw override changed the next-hop bytes or an earlier member set unchanged/self")." | agrees | Does not alter export-chain folding or `wireOverride` next-hop provenance |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "Explicit next-hop addresses in `policy { modify <name> { set { next-hop <ip>; } } }` and `policychain.Sets.NextHop` support both IPv4 (attr 3) and IPv6/MP_REACH (through `NextHopProfile` and `ValidatePeerGlobalNextHop`) on both export and import chains. Egress-only next-hop modes (`self`, `unchanged`, `auto`), whether written as built-in `next-hop:*` refs or inside `policy { modify }`, are refused on import chains at config load. Selected by Thomas on 2026-11-23 ("Option A: Support IPv4 + IPv6/MP_REACH for explicit next-hop on both export and import; refuse self/unchanged/auto on import at config load")." | agrees | Does not alter import or export next-hop policy evaluation |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "Auto-appended trailing `next-hop:auto` applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes (static config routes, ExaBGP `announce`, API announcements). Explicit export-chain next-hop actions (`next-hop:self`, `modify { set { next-hop ... } }`) apply uniformly to both forwarded and locally originated routes. Selected by Thomas on 2026-11-23 ("Option A: Trailing next-hop:auto applies to forwarded routes only (preserves static/ExaBGP/API explicit next-hop); explicit next-hop:self / modify next-hop applies to both forwarded and originated routes")." | agrees | Does not alter next-hop handling for forwarded or originated routes |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-23 | "Every automatic filter-chain member Ze inserts — both built-in BGP engine steps (`next-hop:auto` at the export tail, `loop-detection` at the import head) and plugin-declared `FilterInsertions` — is published through one queryable implied-filter seam carrying direction, position, reference and `implied-by` reason so `\| implied` displays every extra chain member alongside the operator's written filter list. In Thomas's words (2026-11-23): "Can you make sure that \| implied show the extra chain members when it displays the filter ?"." | agrees | Introduces no automatic filter-chain member |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-26 | "Ze always starts. The configuration of one service never makes `ze start` exit or refuse to start: a service whose configuration cannot be served is not started, ze runs with its other services, and the service is reported with its fix by an error line in the log under a doctor code and by `ze doctor` under the same code. Examples are a web certificate name that does not resolve, a looking-glass `server` entry with no certificate to present, and a looking-glass address list that does not parse. Where a service has several endpoints, only the endpoint that cannot be served stays down and the others serve. A reload whose config cannot be served stays refused as a whole, and the running services keep what they serve. In Thomas's words (voice-transcribed): "we should never not start ze as if we can not bring networking we can not fix things like web cert and the like so the only good answer is to disable the service badly configured and not start it"; asked about a reload, "reload stay refused"; asked "Should only that endpoint stay down while the others serve", "yes". The reason is that a daemon that does not start brings up no networking, so the operator cannot reach the box to correct it." | agrees | Adds no startup exit or refusal; BMP continues running and logs a WARN if a closing PDU is unexpectedly absent |
| `docs/architecture/core-design.md` | Design decisions | `docs/architecture/core-design.md`, decision of 2026-11-26 | "The rule of 2026-11-23 above, that a configuration which holds a feature that programs only the Linux kernel while the interfaces run on VPP "is refused at daemon start", is superseded for the start: ze starts, that feature stays off, and `ze doctor` reports the mismatch with its fix. A commit, a reload and `ze config validate` still refuse such a configuration, by the same verdict as before. Thomas was asked whether the rule that ze always starts replaces the refusal at start, "(a) yes, ze starts, that feature stays off and ze doctor reports the mismatch, while commit and reload still refuse it; (b) no", and answered "2a" (voice-transcribed). The reason is the one of the row above: a daemon that does not start brings up no networking, so the operator cannot reach the box to correct the mismatch." | agrees | Does not touch kernel/VPP mismatch handling at start, commit, reload, or validate |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "When `\| implied` modifies an existing config line (such as inserting automatic members into a `filters [ ... ];` list), it keeps the line intact and places an inline `# implied: ...` comment on the same line after the statement naming what was added and why, rather than placing a comment only above the line or splitting the list across multiple lines. In Thomas's words (2026-11-23): "No, it should be on the same line and say what was added"." | agrees | Does not touch `\| implied` display rendering |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "Everything on the bus is a participant named by its configuration path. A participant registers the messages it sends and receives, events and commands alike, and with nothing written that registration is what runs" | agrees | Preserves bus participant model and registrations; `state` events carry closing NOTIFICATION facts without altering bus routing |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "A `send > to` list written on a participant replaces the destinations its messages have by registration; it never adds to them. Present and empty means nobody" | agrees | Does not alter `send > to` semantics |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "A `receive > from` list limits who may address a participant. Absent means everybody; present and empty means nobody" | agrees | Does not alter `receive > from` semantics |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "A send and a receive allow-list of message names (`send > allow`, `receive > allow`) exist on every participant: absent means everything declared, empty means nothing. The bus enforces them when it receives the message" | agrees | Respects `receive > allow`: a `bgp-bmp` endpoint allowing `state`, `open`, `update` without `notification` receives no separate `notification` events while still getting the closing NOTIFICATION on its `state` down event (R-1), and allowing `state`, `update` without `open` receives no `open` events and emits no Route Monitoring (R-3) |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "What is written on the participant and what is written in the `bus` section compile into one filter per participant. A disagreement between the two places, or between an allow-list and a destination on one participant, is refused at commit naming both lines" | agrees | Does not alter bus filter compilation or commit conflict refusal |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "The bus does not arbitrate between participants: no exclusive-role rule, no commit refusal and no silent winner. A plugin that must not duplicate another limits itself" | agrees | Adds no bus arbitration or commit refusal for BMP bindings |
| `docs/architecture/api/architecture.md` | Design decisions | `docs/architecture/api/architecture.md`, decision of 2026-11-23 | "One display shows every registered default beside what the operator wrote, the defaults a written list replaced, and the line that produced each effective entry" | agrees | Does not touch bus display commands |
| `docs/architecture/update-building.md` | Design decisions | `docs/architecture/update-building.md`, decision of 2026-11-23 | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in (`session { flowspec-redirect-next-hop true; }`, default `false`), written automatically by `ze exabgp migrate` when a migrated neighbor uses Simpson actions or serves an API process on a FlowSpec family" | agrees | Does not touch FlowSpec MP_REACH encoding or `ze exabgp migrate` |
| `docs/architecture/testing/interop.md` | Design decisions | `docs/architecture/testing/interop.md`, decision of 2026-11-23 | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires (`Suite.KernelCapabilities` unioned with selected `ScenarioPlan.KernelCapabilities`); suites whose selected scenarios require none run without unrelated kernel features (such as SRv6 or IPsec)" | agrees | `bmp-peerdown-reason-pmacct` runs in the pure-BGP interop suite and requires no unrelated kernel capabilities |
| `docs/architecture/api/commands.md` | Design decisions | `docs/architecture/api/commands.md`, decision of 2026-08-21 | "The pipe wins: a command path names the subject and stops; scope, presentation and format are pipe operations after it, selector words included" | agrees | Adds or changes no CLI command path or pipe operator |
| `docs/architecture/api/commands.md` | Design decisions | `docs/architecture/api/commands.md`, decision of 2026-11-20 | "A command may override any generic pipe operation that acts on its data, as long as the answer keeps the generic's data format: every data operator of the catalog is overridable, each held to its generic's answer shape; a format, paging, `save` and `log` are the data format or its display, and stay the generic's. In Thomas's words: "I believe it should be possible to overwrite more command as long as their data format is not changed."" | agrees | Adds or changes no CLI pipe override |
| `docs/architecture/api/commands.md` | Design decisions | `docs/architecture/api/commands.md`, decision of 2026-11-23 | "A pipe operation works on the answer of the command before it. It may narrow the answer, extend it, transform it, or deliver it somewhere, such as saving it to a file. It never changes what the command does" | agrees | Adds or changes no pipe operator |
| `docs/architecture/api/process-protocol.md` | Design decisions | `docs/architecture/api/process-protocol.md`, decision of 2026-11-23 | "Every engine operation names the message it carries or `none` with a reason, and a plugin identity is authorized by a profile compiled from its filter" | agrees | Adds no new engine operation or authorization bypass |
| `docs/architecture/api/process-protocol.md` | Design decisions | `docs/architecture/api/process-protocol.md`, decision of 2026-11-25 | "Engine-to-plugin event delivery never drops events on queue overflow; endpoints expect every subscribed network event losslessly" | agrees | Does not add any drop-on-full policy to engine-to-plugin event delivery |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `docs/architecture/exabgp-bridge.md`, decision of 2026-11-23 | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper; the bridge config section and the internal bridge mode do not exist" | agrees | Preserves ExaBGP wrapper endpoints and their `closing connection` down mapping unchanged |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `docs/architecture/exabgp-bridge.md`, decision of 2026-11-26 | "ExaBGP wrapper endpoints request `base64` (`plugin.FormatBase64`) UPDATE delivery at Stage 5 `ready` using Ze's positional counted wire grammar (`upd <flags> <local-as> <remote-as> <conn-id> <n>:<peer> <n>:<local> <n>:<router-id> <n>:<extra-addpath> <n>:<b64-body>`, zero key names, `0:` when absent) over pooled `WriteBatchFrame` `MuxConn` batching while keeping low-frequency control/session events as JSON; `ze exabgp plugin` renders hot IPv4/IPv6 unicast UPDATEs directly into a `[]byte` buffer from wire bytes and falls back to the wire-backed `Event` renderer for non-unicast families and error cases" | agrees | Does not touch `FormatBase64` UPDATE transport; low-frequency JSON state events stay compatible with `exabgpDownReason` |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `docs/architecture/plugin/plugin-system.md`, decision of 2026-11-23 | "With no daemon running, a command that parses a config starts each declared external program in query mode, never its run loop, and validates against its declaration" | agrees | Does not touch config parsing or external plugin query mode |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- R-1 / R-2: a BGP `Session` leaving Established (sent or received NOTIFICATION, local Event 18 close such as write-budget expiry / congestion / raw-ownership / context cancel, remote TCP drop, or `read body` exit).
- R-3: a received or sent BGP UPDATE delivered to `BMPPlugin.handleStructuredEvent` (`EventKindUpdate` or `EventKindUpdatePrePolicyOut`).
- R-4: FRR + Ze + `pmacct` `pmbmpd` interop scenario `bmp-peerdown-reason-pmacct`, and functional test `bmp-sender-peer-down-without-notification-grant.ci`.

### Transformation Path
1. **Closing NOTIFICATION capture (R-1):**
   - Sent NOTIFICATION: `Session.sendNotificationWithin` / `tryNotificationWithin` (`session_write.go`) builds the NOTIFICATION (`code`, `subcode`, `data`); when `notificationWritten` observes `delivered == true`, it stores an immutable copy of the body (`2 + len(data)` octets: `code`, `subcode`, `data...`) in `s.closingNotifBody` (first-writer-wins atomic pointer on `Session`) before firing `s.onNotifSent`. When `delivered == false`, `s.closingNotifBody` stays nil (matching `notificationExchanged == false` in `4ef90497c6`).
   - Received NOTIFICATION: `Session.handleNotification` (`session_handlers.go`) stores `bytes.Clone(body)` in `s.closingNotifBody` before `s.onNotifRecv` and `s.fsmMessageEvent`, so the slice is independent of the pooled read buffer.
2. **Close derivation (R-2):**
   - `Peer.leaveSession` (`peer_session_end.go`) captures `leave.event`, `leave.notified`, `leave.cause = closeCause(session)`, `leave.notification = p.closingNotification()`, and `leave.notificationBody = session.closingNotificationBody()`.
   - `Peer.sessionDown` runs `closed := leave.close(publication.failed.Load())` -> `sessionCloseFor`.
   - `sessionCloseFor` (`peer_close.go`) checks in order: `notified` -> `ReasonNotification`; `publicationFailed` -> `ReasonAdjRIBInInvalid`; `event != EventTCPConnectionFails` -> `ReasonLocalClose`; `isLocalEvent18Cause(cause)` (`ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`) -> `ReasonLocalClose`; otherwise -> `ReasonTCPFailure`. Every return carries `event.Number()` (or `0` when unregistered).
3. **Propagation to plugins (R-1):**
   - `apiStateObserver.OnPeerClosed` (`reactor_api.go`) sets `PeerInfo.CloseFSMEvent`, `PeerInfo.CloseNotification`, and `PeerInfo.CloseNotificationBody`.
   - `getStructuredStateEvent` (`server/events.go`) copies `se.Reason`, `se.FSMEvent`, `se.CloseNotificationDirection` (mapped from `PeerInfo.CloseNotification.Direction`), and `se.CloseNotificationBody` onto `rpc.StructuredEvent`. `PutStructuredEvent` (`pkg/plugin/rpc/bridge.go`) resets `CloseNotificationDirection = DirectionUnspecified` and `CloseNotificationBody = nil`.
   - `format.appendCloseNotificationJSON` and `appendCloseNotificationText` (`format/session_events.go`) keep `"notification":{"direction":...,"code":...,"subcode":...}` / `notification <dir> <code> <subcode>` unchanged when `len(body) <= 2`, and append `,"data":"<hex>"` / ` data <hex>` when `len(body) > 2`.
4. **BMP Peer Down selection (R-1, R-2):**
   - `BMPPlugin.handleStructuredEvent` no longer caches NOTIFICATIONs (`notifyCache`, `notifyPDU`, `cacheNotificationPDU` deleted); the `EventKindNotification` mirror arm (`handleSenderMirror`) stays intact.
   - `clearPeerState` reads `bp.peerUps[se.PeerAddress]` (`cause.reported`), drops peer state, and calls `peerDownFor(se.Reason, se.FSMEvent, se.CloseNotificationDirection, se.CloseNotificationBody)`:
     - `ReasonPeerRemoved` -> reason 5 (`PeerDownDeconfigured`), no Data.
     - `len(body) >= 2` and `dir == DirectionSent` -> reason 1 (`PeerDownLocalNotify`), Data = `bgpPDU(TypeNOTIFICATION, body)`.
     - `len(body) >= 2` and `dir == DirectionReceived` -> reason 3 (`PeerDownRemoteNotify`), Data = `bgpPDU(TypeNOTIFICATION, body)`.
     - `ReasonTCPFailure` -> reason 4 (`PeerDownRemoteNoData`), no Data.
     - Otherwise -> if `reason == ReasonNotification`, log WARN `bmp: peer down reason notification without closing PDU` naming the peer; emit reason 2 (`PeerDownLocalNoNotify`), Data = `fsmEventData(fsmEvent)`.
5. **BMP Route Monitoring Peer Up gate (R-3):**
   - `handleSenderUpdate` and `handleSenderPrePolicyOut` check `bp.peerReportedUp(se.PeerAddress)` (`bp.peerUps[se.PeerAddress] != nil` under `bp.mu.RLock()`). If false, return early before updating `dedupState`, `dedupCount`, or calling `writeRouteMonitoring`. `handleSenderMirror` is NOT gated on `peerUps`.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| `Session` to `Peer` (reactor) | `session.closingNotificationBody()` read by `leaveSession` / `endNegotiatedSession`; `closeCause(session)` read by `leaveSession` | Yes: `peer_session_end.go` |
| Reactor to BGP server event dispatch | `plugin.PeerInfo` (`CloseFSMEvent`, `CloseNotification`, `CloseNotificationBody`) set in `apiStateObserver.OnPeerClosed` | Yes: `reactor_api.go` |
| Engine to in-process BMP plugin | `rpc.StructuredEvent` (`Reason`, `FSMEvent`, `CloseNotificationDirection`, `CloseNotificationBody`) over `DirectBridge` | Yes: `server/events.go`, `pkg/plugin/rpc/bridge.go` |
| Engine to JSON/text `state` subscribers (including future forked `bgp-bmp`) | `format.AppendStateChange` (`appendCloseNotificationJSON`, `appendCloseNotificationText`) with optional `data` hex | Yes: `format/session_events.go`, `text_json.go`, `text_human.go` |
| BMP sender to external collector (`pmacct`) | BMP v3 TCP stream: Peer Up, Route Monitoring, Peer Down (RFC 7854 Sections 3.3, 4.6, 4.9) | Yes: `bmp_events.go`, `sender.go` |

### Changed-Wire Census

**Search evidence:** scope `internal/component/bgp`, `internal/component/plugin`, `internal/exabgp`, `pkg/plugin/rpc`, `internal/le/interoplab/bgp`, `test`. Terms: `CloseNotification`, `CloseFSMEvent`, `notifyCache`, `cacheNotificationPDU`, `peerDownFor`, `ReasonLocalClose`, `ReasonTCPFailure`, `handleSenderUpdate`, `handleSenderPrePolicyOut`, `appendCloseNotification`. Positive controls: `format/session_events.go::appendCloseNotificationJSON`/`Text` and `server/events.go::getStructuredStateEvent` are found as the state-event writers; `bmp/bmp_events.go::clearPeerState`/`peerDownFor`, `gr/gr.go::handleStructuredState`/`handleStateEvent`, and `exabgp/bridge/bridge_event_state.go::exabgpDownReason` are found as the state-event readers; `bmp/bmp_events.go::handleSenderState`/`handleSenderUpdate`/`handleSenderPrePolicyOut` are found as the BMP writers; `bmp/msg.go::DecodePeerDown`/`DecodeRouteMonitoring` and `pmacct` (`interoplab/bgp/checkers.go`) are found as BMP readers. No Python or shell script in the repository parses `StructuredEvent` or BMP wire frames directly.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| `BGP state-down event (StructuredEvent / JSON / text)` | writer | `internal/component/bgp/server/events.go::getStructuredStateEvent`, `internal/component/bgp/format/session_events.go::appendCloseNotificationJSON`, `appendCloseNotificationText` (fed by `reactor_api.go::apiStateObserver.OnPeerClosed`) | `getStructuredStateEvent` copies `Reason` and `FSMEvent`; `appendCloseNotificationJSON`/`Text` emit `notification` with `direction`, `code`, `subcode` | Change (additive): add `CloseNotificationDirection` and `CloseNotificationBody` on `StructuredEvent` (cleared in `PutStructuredEvent`), and optional `data` hex on JSON/text down state events when `len(body) > 2`; Event 18 local closes now emit `ReasonLocalClose` instead of `ReasonTCPFailure` |
| `BGP state-down event (StructuredEvent / JSON / text)` | reader | `internal/component/bgp/plugins/bmp/bmp_events.go::clearPeerState`, `peerDownFor`; `internal/component/bgp/plugins/gr/gr.go::handleStructuredState`, `handleStateEvent`; `internal/exabgp/bridge/bridge_event_state.go::exabgpDownReason`, `closingNotificationWords`; external JSON/text `state` plugins | BMP reads `se.Reason`, `se.FSMEvent`; GR asks `rpc.ReasonForbidsRetention(reason)`; ExaBGP bridge reads `reason` and `notification.{direction,code,subcode}` | Change in BMP to read `se.CloseNotificationDirection` and `se.CloseNotificationBody` directly (deleting `notifyCache`); preserve GR (neither `ReasonTCPFailure` nor `ReasonLocalClose` forbids retention) and ExaBGP bridge (both map to `"closing connection"` and `data` is optional/additive) |
| `BMP v3 Peer Down and Route Monitoring (RFC 7854 Sections 3.3, 4.6, 4.9)` | writer | `internal/component/bgp/plugins/bmp/bmp_events.go::peerDownFor`, `handleSenderState`, `handleSenderUpdate`, `handleSenderPrePolicyOut` -> `sender.go::writePeerDown`, `writeRouteMonitoring` | `peerDownFor` writes reason 1/2/3/4/5 + Data; `handleSenderUpdate` and `handleSenderPrePolicyOut` call `writeRouteMonitoring` unconditionally | Change value selection and gating (wire layout unchanged): reason 1/3 now work without `notification` grant; Event 18 local closes emit reason 2 with `00 12` instead of reason 4; Route Monitoring is suppressed when `peerUps[addr] == nil` |
| `BMP v3 Peer Down and Route Monitoring (RFC 7854 Sections 3.3, 4.6, 4.9)` | reader | External BMP v3 collectors including `pmacct` `pmbmpd` (`test/interop/scenarios/bmp-peerdown-reason-pmacct/`); Ze BMP receiver (`internal/component/bgp/plugins/bmp/msg.go::DecodePeerDown`, `DecodeRouteMonitoring`); in-tree pipe tests (`event_test.go`, `rfc7854_peerdown_data_test.go`) | `pmbmpd` logs JSON `reason_type`; Ze receiver and tests decode `PeerDown` and `RouteMonitoring` | Preserve wire decoding; update in-tree BMP tests to pass closing NOTIFICATION on down event and seed `peerUps` for UPDATE tests; add `bmp-peerdown-reason-pmacct` asserting `pmacct` `reason_type` 1, 3, and 4 |

### Integration Points
- `Session.closingNotifBody` (`session.go`, `session_write.go`, `session_handlers.go`) - per-session immutable NOTIFICATION body capture.
- `sessionCloseFor` (`peer_close.go`) - adds `isLocalEvent18Cause(cause)` for Event 18 local closes.
- `PeerInfo.CloseNotificationBody` (`types_bgp.go`, `reactor_api.go`), `StructuredEvent.CloseNotificationDirection` / `CloseNotificationBody` (`pkg/plugin/rpc/bridge.go`, `server/events.go`), `format/session_events.go` - end-to-end delivery across DirectBridge, JSON, and text.
- `BMPPlugin` (`bmp.go`, `bmp_events.go`) - deletes `notifyCache`/`cacheNotificationPDU`, updates `peerDownFor`, gates `handleSenderUpdate` and `handleSenderPrePolicyOut` on `peerUps`.
- `internal/le/interoplab/bgp/checkers.go`, `names.go` - adds `bmp-peerdown-reason-pmacct`.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | Yes | Closing NOTIFICATION body and close reason travel through the existing `Session` -> `sessionLeave` -> `sessionClose` -> `PeerInfo` -> `StructuredEvent`/JSON/text path |
| No unintended coupling (components stay isolated) | Yes | BMP reads only `pkg/plugin/rpc.StructuredEvent` fields and imports nothing from `reactor` or `fsm`; `plugin/types_bgp.go` stays a leaf |
| No duplicated functionality (extends existing, does not recreate) | Yes | Deletes `BMPPlugin.notifyCache` so the reactor's per-session capture is the sole source of closing NOTIFICATION PDUs (`ai/rules/no-layering.md`), and gates Route Monitoring on the existing `peerUps` map |
| Zero-copy preserved where applicable (refs, not copies) | Yes | Cold teardown path (at most one NOTIFICATION body copy per closed session, bounded by BGP message max length, freed with the `Session`); hot UPDATE path adds only an `RLock` map lookup on `peerUps` already performed by `cacheAdjUpdate` |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | Yes | No new command, family, or handler; `bmp-peerdown-reason-pmacct` registers in `scenarioOperations` via the existing `Discover` mechanism |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | Yes | Searched `ReasonLocalClose`, `ReasonTCPFailure`, `CloseNotification`, and `scenarioLocRIBPMACCT` across `internal/` and `pkg/`: no new reason enum value or switch case is added anywhere |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|------------|---------------------------------|----------|--------------|--------|
| A-1 | `pmacct` `pmbmpd` prints `"reason_type": 1`, `"reason_type": 3`, and `"reason_type": 4` in the same JSON log format as `"reason_type": 6` (`pmacctPeerDownReasonSix`) | `internal/le/interoplab/bgp/names.go:332` (`"reason_type": 6`) and `docs/architecture/testing/interop.md` (`pmacct` decodes Peer Down reasons) | Adjust exact needle spelling from real `pmacct` output without weakening what is proven | First run of `bmp-peerdown-reason-pmacct` | unvalidated |
| A-2 | In `bmp-peerdown-reason-pmacct`, FRR's `bgpd` can be killed inside the lab container (`opExec`) to drop TCP without a NOTIFICATION, and restarted or re-established between phases | `internal/le/interoplab/bgp/checkers.go` already uses `opExec` and `vtysh` on FRR containers | Use `iptables` DROP + hold expiry or run the kill phase last after reasons 1 and 3 | First run of `bmp-peerdown-reason-pmacct` | unvalidated |
| A-3 | Existing BMP unit tests that drive UPDATE events without `recordPeerUpFor` are testing Route Monitoring/dedup/statistics for a monitored peer rather than testing unannounced peers | `git grep EventKindUpdate internal/component/bgp/plugins/bmp/` shows `event_test.go`, `rfc7854_test.go`, `rfc8671_test.go`, `rfc8671_pre_policy_out_test.go`, `statistics_test.go`, `rfc7854_sender_queue_test.go` | Any test intentionally testing unannounced peers is kept unannounced | Inspect each unit test during Phase 3 implementation | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|-----------------------|
| R-1 | Pooled `rpc.StructuredEvent` leaks `CloseNotificationDirection` or `CloseNotificationBody` onto a subsequent unrelated event | A later up or local-close event carries a stale NOTIFICATION PDU | `PutStructuredEvent` zeroes both fields; pinned by `TestPutStructuredEventClearsClosingNotification` |
| R-2 | Deleting `BMPPlugin.notifyCache` breaks existing RFC-tagged tests (`TestHandleSenderStatePeerDown`, `TestRFC7854PeerDownCarriesTheDataItsReasonRequires`) or hits the RFC-tag edit hook | Hook refusal or compilation failure in `event_test.go` / `rfc7854_peerdown_data_test.go` | Update those tests to carry the closing NOTIFICATION on the down `StructuredEvent` with independent `ze-test-judge` approval via `./le rfc approve`, followed by `./le rfc record` and `./le rfc check` |
| R-3 | Gating `handleSenderUpdate` on `peerUps` accidentally suppresses Route Mirroring (`handleSenderMirror`) of pre-Established OPENs | `TestBMPRouteMirroringSend` or `bmp-sender-route-mirroring.ci` fails | Gate ONLY `handleSenderUpdate` and `handleSenderPrePolicyOut`, never `handleSenderMirror` |
| R-4 | A `ReasonNotification` down event arrives at BMP with missing `CloseNotificationBody` or `CloseNotificationDirection` (producer bug or synthetic test) | Silent downgrade to reason 2 | Log WARN `bmp: peer down reason notification without closing PDU` naming the peer before falling back to reason 2 (`fsmEventData`) so producer defects are never silent |
| R-5 | Adding `data` to `appendCloseNotificationJSON` / `appendCloseNotificationText` breaks existing tests or ExaBGP bridge parsing | `format/session_events_test.go` or `exabgp` tests fail | Emit `data` ONLY when `len(body) > 2` (non-empty Data field); Data-less NOTIFICATIONs stay byte-for-byte identical, and `exabgp/bridge/bridge_event_state.go` ignores unknown JSON members |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | A BMP collector misattributes why a BGP session closed (local vs remote, or reason 2 instead of 1/3 when `notification` grant is absent) or receives Route Monitoring for an unannounced peer. BGP routing and Graceful Restart retention are unaffected. |
| How is it reverted? | Single commit revert per phase (reactor close classification, BMP cache removal + Peer Up gate, interop scenario). |
| Who else touches this path? | `plan/release/fixes/spec-bmp-late-attach-and-forked.md` shares `bmp_events.go` (`recordPeerUp`) and forked `bgp-bmp` delivery; keeping the closing NOTIFICATION on both `StructuredEvent` and JSON/text state events ensures forked `bgp-bmp` works cleanly when that spec lands. `plan/release/fixes/spec-bmp-locrib-dump-end-of-rib-before-routes.md` edits `bmp_locrib.go`, disjoint from `peerDownFor` and `handleSenderUpdate`. `spec-sflow-export-rfc-defects` (closed in 2d509d3946) owns the split sFlow D2 work. |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| Running `Peer` closes with sent/received NOTIFICATION, write-budget expiry, raw-ownership retirement, or context cancel | → | `Session.closingNotifBody` / `sessionCloseFor` -> `apiStateObserver.OnPeerClosed` -> `getStructuredStateEvent` | `TestPeerCloseNamesWriteBudgetExpiryLocal`, `TestPeerCloseNamesEvent18LocalCauses`, `TestStructuredStateEventCarriesClosingNotificationBody` |
| Daemon with `bgp-bmp` bound `receive { allow [ state open update ]; }` (no `notification` grant) and operator peer teardown | → | `Session.sendNotificationWithin` -> `StructuredEvent` closing PDU -> `BMPPlugin.clearPeerState` -> `peerDownFor` reason 1 carrying BGP NOTIFICATION PDU | `test/plugin/bmp-sender-peer-down-without-notification-grant.ci` and `TestStateDownCarriesClosingNotificationWithoutNotificationGrant` |
| UPDATE event arrives at `BMPPlugin` for a peer whose Peer Up was never recorded vs a peer in `peerUps` | → | `handleSenderUpdate` / `handleSenderPrePolicyOut` `peerReportedUp` gate -> `writeRouteMonitoring` | `TestBMPRouteMonitoringSuppressedForUnannouncedPeer` and `test/plugin/bmp-sender-peer-down-without-notification-grant.ci` |
| FRR + Ze + `pmacct` `pmbmpd` teardown sequence (Ze teardown, FRR `neighbor shutdown`, FRR `bgpd` kill) | → | Reactor close derivation -> BMP `peerDownFor` -> wire Peer Down reasons 1, 3, 4 -> `pmacct` JSON decode | Interop scenario `bmp-peerdown-reason-pmacct` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 (R-1) | Established peer closes via delivered local NOTIFICATION (e.g., Cease 6/2 with shutdown data) or received remote NOTIFICATION (including Unsupported Version Number 2/1 Event 24) on a bus binding granting `state` and `open` WITHOUT `notification` | `rpc.StructuredEvent` carries `ReasonNotification`, `CloseNotificationDirection` (`DirectionSent` / `DirectionReceived`), and exact `CloseNotificationBody`; JSON/text down state events include `notification` with `direction`, `code`, `subcode` (and `data` hex when non-empty); BMP emits Peer Down reason 1 (sent) or reason 3 (received) carrying the full 19-byte-header + body BGP NOTIFICATION PDU | None: a delivered or received closing NOTIFICATION must never degrade to reason 2 on a binding lacking `notification` |
| AC-2 (R-1) | `BMPPlugin` source and runtime state after R-1 | `notifyCache`, `notifyPDU`, and `cacheNotificationPDU` are removed from `bmp.go` and `bmp_events.go`; an isolated `EventKindNotification` event does not alter Peer Down reason selection (while Route Mirroring still mirrors it when `route-mirroring true`); a down event with a PDU followed on the next session by a down event with none emits reason 2 carrying no stale PDU; `PutStructuredEvent` zeroes both new fields | If a synthetic or malformed `ReasonNotification` down event ever arrives without direction/body, BMP logs WARN naming the peer and emits reason 2 (`fsmEventData`) rather than panicking or writing a truncated reason 1/3 PDU |
| AC-3 (R-2, OD-3) | Established peer closes on Event 18 (`TcpConnectionFails`) with no NOTIFICATION because of a local cause: `ErrWriteBudgetExpired` (write blocked past budget), `ErrCongestionTeardown`, `errRawOwnership` (`finishRawWrite`), or `context.Canceled` (`StopForRestart` / `Peer.Stop`) | `sessionCloseFor` returns `rpc.ReasonLocalClose` with RFC 4271 Event 18 (`18`); BMP emits Peer Down reason 2 with Data `00 12`, never reason 4; Graceful Restart retention (`rpc.ReasonForbidsRetention`) stays `false` and ExaBGP bridge still writes `"closing connection"` | None: a close Ze initiated with no NOTIFICATION must never report `tcp-failure` or BMP reason 4 |
| AC-4 (R-2) | Established peer closes on Event 18 due to remote TCP drop (EOF, reset, socket write error, or `read body` exit) with no local close cause — both normally and when a close meets a held write path (`ErrWritePathHeld`) — vs a teardown or hold expiry meeting a held write path | Remote TCP drop (including `read body` exit and remote drop meeting `ErrWritePathHeld`) returns `rpc.ReasonTCPFailure` and BMP Peer Down reason 4 with empty Data; teardown or hold expiry meeting `ErrWritePathHeld` returns `rpc.ReasonLocalClose` with the closer's stop event number (`2`, `8`, `10`, `23`, `31`) and BMP Peer Down reason 2 with that two-octet event code | `ErrWritePathHeld` remains reported to the operator via `doctor-bgp-write-path-held` and suppresses duplicate `session-dropped` (`sessionDroppedOwed`); it never turns a remote transport loss into `ReasonLocalClose` |
| AC-5 (R-3) | `EventKindUpdate` (received or sent) or `EventKindUpdatePrePolicyOut` arrives at `BMPPlugin` for a peer whose Peer Up was never recorded (`peerUps[addr] == nil`, e.g., binding without `open`), compared with a peer in `peerUps` | Zero Route Monitoring messages are emitted and no `dedupState`/`dedupCount` entry is created for the unannounced peer; Route Monitoring continues normally for peers present in `peerUps`, and Route Mirroring (`handleSenderMirror`) continues mirroring OPEN/UPDATE/NOTIFICATION/KEEPALIVE/REFRESH regardless of `peerUps` | Route Mirroring (RFC 7854 Section 4.7) intentionally mirrors pre-Established OPENs and stays ungated by `peerUps` |
| AC-6 (R-4) | Interop scenario `bmp-peerdown-reason-pmacct` running FRR + Ze + `pmacct` `pmbmpd` through three sequential session teardowns (Ze operator teardown, FRR `neighbor shutdown`, FRR `bgpd` kill) | `pmacct` decodes and logs `"reason_type": 1`, `"reason_type": 3`, and `"reason_type": 4`, with `"reason_type": 2` absent; reverting `peerDownFor`'s `ReasonTCPFailure` arm turns the scenario red (`"reason_type": 2` logged instead of `4`) and restoring it turns it green | None: all three reasons must be independently decoded by `pmacct` |
| AC-7 | RFC-tagged BMP tests updated for R-1/R-3 (`TestHandleSenderStatePeerDown`, `TestRFC7854PeerDownCarriesTheDataItsReasonRequires`, and any RFC-tagged UPDATE test gaining `recordPeerUpFor` setup) | Every edited RFC-tagged test carries independent `ze-test-judge` approval (`./le rfc approve`), fresh `./le rfc record` discrimination records, and `./le rfc check` passes with `RFC7854-x-10` and `RFC7854-4.9-1` remaining `enforced` | None: no stale discrimination record or unapproved RFC-tagged test edit may survive |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Monitors a BGP peer via `bgp-bmp` attached with `receive { allow [ state open update ]; }` (no `notification` grant) and tears down or receives a Cease NOTIFICATION | `Session` closing NOTIFICATION capture -> `PeerInfo` -> `StructuredEvent` -> `BMPPlugin.peerDownFor` -> Peer Down reason 1 / 3 with full NOTIFICATION PDU | `test/plugin/bmp-sender-peer-down-without-notification-grant.ci`, `TestStateDownCarriesClosingNotificationWithoutNotificationGrant` |
| 2 | Operates a router whose slow peer triggers a write-budget expiry (`ErrWriteBudgetExpired`) and checks the BMP collector and GR state | `retireWrite` -> `recordWriteFailure` (`ErrWriteBudgetExpired`) -> `sessionCloseFor` (`ReasonLocalClose`, Event 18) -> `peerDownFor` reason 2 (`00 12`) | `TestPeerCloseNamesWriteBudgetExpiryLocal`, `TestBMPPeerDownReasonsForLocalEvent18Closes` |
| 3 | Attaches `bgp-bmp` without `open` grant (so no Peer Up can be sent) and peer exchanges UPDATEs | `handleSenderUpdate` / `handleSenderPrePolicyOut` `peerReportedUp` gate suppresses Route Monitoring | `TestBMPRouteMonitoringSuppressedForUnannouncedPeer`, `test/plugin/bmp-sender-peer-down-without-notification-grant.ci` |
| 4 | Watches `pmacct` `pmbmpd` across a Ze teardown, a peer shutdown, and a peer process crash | Reactor close derivation -> BMP Peer Down reasons 1, 3, and 4 -> `pmacct` JSON log | `bmp-peerdown-reason-pmacct` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | File | Validates | Status |
|------|------|-----------|--------|
| `TestPutStructuredEventClearsClosingNotification` (NEW) | `pkg/plugin/rpc/bridge_test.go` | AC-2: `PutStructuredEvent` zeroes `CloseNotificationDirection` and `CloseNotificationBody` | |
| `TestStructuredStateEventCarriesClosingNotificationBody` (NEW, wiring) | `internal/component/bgp/server/events_test.go` | AC-1: `getStructuredStateEvent` copies `CloseNotificationDirection` and `CloseNotificationBody` from `PeerInfo` | |
| `TestStateDownCarriesClosingNotificationWithoutNotificationGrant` (NEW, wiring) | `internal/component/bgp/server/events_test.go` | AC-1: a subscriber bound with `state` only (no `notification` grant) receives the closing NOTIFICATION body on its down state event | |
| `TestStateChangeNotificationDataHex` (NEW) | `internal/component/bgp/format/session_events_test.go` | AC-1: JSON/text down events include `data` hex when `len(CloseNotificationBody) > 2` and omit `data` when Data is empty | |
| `TestPeerCloseNamesWriteBudgetExpiryLocal` (NEW, wiring) | `internal/component/bgp/reactor/peer_close_test.go` | AC-3 (OD-3): a real write-budget expiry on a running `Peer` derives `rpc.ReasonLocalClose` with Event 18, never `rpc.ReasonTCPFailure` | |
| `TestPeerCloseNamesEvent18LocalCauses` (NEW, table) | `internal/component/bgp/reactor/peer_close_test.go` | AC-3, AC-4: `sessionCloseFor` returns `ReasonLocalClose` (Event 18) for `ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, and `context.Canceled`; keeps `ReasonTCPFailure` for `nil`, socket errors, and `ErrWritePathHeld` on Event 18; keeps `ReasonLocalClose` with stop event for teardown/hold expiry behind `ErrWritePathHeld` | |
| `TestPeerCloseNamesVersionErrorNotificationAndReadBodyExit` (NEW) | `internal/component/bgp/reactor/peer_close_test.go` | AC-1, AC-4: received version-error NOTIFICATION (code 2, subcode 1, Event 24) carries `ReasonNotification` + `CloseNotificationBody` (`[2, 1, 0, 4]`); `read body` error exit leaves Established via `sessionDown` as `ReasonTCPFailure` (Event 18); a fresh `Session` starts with nil `closingNotifBody` | |
| `TestBMPPeerDownReasonsForLocalEvent18Closes` (NEW) | `internal/component/bgp/plugins/bmp/rfc7854_peerdown_data_test.go` | AC-2, AC-3, AC-4: `ReasonLocalClose` + Event 18 writes reason 2 with `00 12`; `ReasonNotification` without body/direction logs WARN and writes reason 2; isolated `EventKindNotification` does not populate any cache | |
| `TestBMPRouteMonitoringSuppressedForUnannouncedPeer` (NEW) | `internal/component/bgp/plugins/bmp/event_test.go` | AC-5 (R-3): `handleSenderUpdate` and `handleSenderPrePolicyOut` emit no Route Monitoring and record no dedup entry when `peerUps[addr] == nil`, while emitting normally once `recordPeerUpFor` ran and leaving `handleSenderMirror` ungated | |
| `TestPeerDownReasonMapping`, `TestHandleSenderStatePeerDownCarriesTheNotificationZeSent`, `TestPeerDownDropsTheNotificationWithTheSession` (CHANGED, untagged) | `internal/component/bgp/plugins/bmp/event_test.go`, `rfc7854_peerdown_data_test.go` | AC-1, AC-2: drive `peerDownFor` / `handleStructuredEvent` with `CloseNotificationDirection` + `CloseNotificationBody` on the down event instead of deleted `cacheNotificationPDU` | |
| `TestHandleSenderStatePeerDown` (`RFC7854-x-10`), `TestRFC7854PeerDownCarriesTheDataItsReasonRequires` (`RFC7854-4.9-1`), plus any RFC-tagged BMP UPDATE test needing `recordPeerUpFor` setup (CHANGED, RFC-tagged) | `internal/component/bgp/plugins/bmp/event_test.go`, `rfc7854_peerdown_data_test.go`, `rfc7854_test.go`, `rfc8671_test.go`, `rfc8671_pre_policy_out_test.go`, `statistics_test.go` | AC-1, AC-5, AC-7: pass closing NOTIFICATION on the down `StructuredEvent` (no `cacheNotificationPDU`) and seed `peerUps` in UPDATE tests; every RFC-tagged edit approved by independent `ze-test-judge` (`./le rfc approve`) and re-recorded with `./le rfc record` | |

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `CloseNotificationBody` length (octets) | `2..4077` (standard BGP `4096 - 19`), `2..65516` (RFC 8654 Extended Message `65535 - 19`) | `4077` / `65516` | `0` or `1` (treated as absent PDU; `peerDownFor` warns if `ReasonNotification` and falls back to reason 2) | Rejected by BGP header length validation before `handleNotification` |
| `FSMEvent` (`uint16`) | `0` or registered RFC 4271 Section 8.1 event (`1..28`) / BFD strict (`31`) | `31` (`00 1f`) | `0` (`00 00`, "no relevant Event code is defined") | Unregistered `fsm.Event` returns `0` via `event.Number()` |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `bmp-sender-peer-down-without-notification-grant.ci` (NEW) | `test/plugin/bmp-sender-peer-down-without-notification-grant.ci` | AC-1, AC-5: (1) `bgp-bmp` bound with `receive { allow [ state open update ]; }` (no `notification` grant) receives Peer Down reason 1 carrying the full BGP NOTIFICATION PDU on Ze peer teardown; (2) a peer bound without `open` produces neither Peer Up, Route Monitoring, nor Peer Down | |

### Interop Tests (Scope: protocol)
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bmp-peerdown-reason-pmacct` (NEW) | `test/interop/scenarios/bmp-peerdown-reason-pmacct/` (`frr.conf`, `pmbmpd.conf`, `ze.conf`) + checks in `internal/le/interoplab/bgp/checkers.go`, `names.go` | FRR (`bgpd`) + `pmacct` (`pmbmpd`) | AC-6: three sequential teardowns after Established: Ze teardown -> `"reason_type": 1`, FRR `neighbor shutdown` -> `"reason_type": 3`, FRR `bgpd` kill -> `"reason_type": 4`, with `"reason_type": 2` absent; reverting `peerDownFor`'s `ReasonTCPFailure` arm turns the scenario red | |

## Files to Modify
- `internal/component/bgp/reactor/session.go` - add per-session `closingNotifBody atomic.Pointer[[]byte]` and `closingNotificationBody() []byte` accessor
- `internal/component/bgp/reactor/session_write.go` - record immutable NOTIFICATION body bytes on `Session` in `notificationWritten` when `delivered == true`
- `internal/component/bgp/reactor/session_handlers.go` - record `bytes.Clone(body)` on `Session` in `handleNotification` before `onNotifRecv` / `fsmMessageEvent`
- `internal/component/bgp/reactor/peer_close.go` - add `notificationBody []byte` to `sessionClose`; add `isLocalEvent18Cause(cause)` to `sessionCloseFor` covering `ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, and `context.Canceled`
- `internal/component/bgp/reactor/peer_session_end.go` - carry `notificationBody` through `sessionLeave` and `sessionClose` (and `endNegotiatedSession`)
- `internal/component/bgp/reactor/reactor_api.go` - populate `PeerInfo.CloseNotificationBody` in `apiStateObserver.OnPeerClosed`
- `internal/component/plugin/types_bgp.go` - add `CloseNotificationBody []byte` to `PeerInfo`
- `pkg/plugin/rpc/bridge.go` - add `CloseNotificationDirection MessageDirection` and `CloseNotificationBody []byte` to `StructuredEvent` and clear both in `PutStructuredEvent`
- `pkg/plugin/rpc/enums.go` - update `ReasonLocalClose` and `ReasonTCPFailure` doc comments for Event 18 local closes
- `internal/component/bgp/server/events.go` - copy `CloseNotificationDirection` and `CloseNotificationBody` in `getStructuredStateEvent`
- `internal/component/bgp/format/session_events.go` - emit optional `data` hex in `appendCloseNotificationJSON` and `appendCloseNotificationText` when `len(body) > 2`
- `internal/component/bgp/format/text_json.go` - pass `peer.CloseNotificationBody` to `appendCloseNotificationJSON`
- `internal/component/bgp/format/text_human.go` - pass `peer.CloseNotificationBody` to `appendCloseNotificationText`
- `internal/component/bgp/plugins/bmp/bmp.go` - delete `notifyCache` field and `notifyPDU` type
- `internal/component/bgp/plugins/bmp/bmp_events.go` - delete `cacheNotificationPDU` and `EventKindNotification` cache arm; drive `peerDownFor` from `se.CloseNotificationDirection` / `se.CloseNotificationBody` with WARN on missing PDU; gate `handleSenderUpdate` and `handleSenderPrePolicyOut` on `peerUps`
- `internal/component/bgp/reactor/peer_close_test.go` - add unit tests for Event 18 local causes (`ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`), `ErrWritePathHeld`, version-error NOTIFICATION (Event 24), `read body` error exit, and `Session.closingNotifBody` lifecycle
- `internal/component/bgp/server/events_test.go` - add `TestStructuredStateEventCarriesClosingNotificationBody` and `TestStateDownCarriesClosingNotificationWithoutNotificationGrant`
- `pkg/plugin/rpc/bridge_test.go` - add `TestPutStructuredEventClearsClosingNotification`
- `internal/component/bgp/format/session_events_test.go` - add `TestStateChangeNotificationDataHex`
- `internal/component/bgp/plugins/bmp/event_test.go` - update Peer Down tests off `cacheNotificationPDU`, seed `peerUps` in UPDATE tests, add `TestBMPRouteMonitoringSuppressedForUnannouncedPeer`
- `internal/component/bgp/plugins/bmp/rfc7854_peerdown_data_test.go` - update `TestRFC7854PeerDownCarriesTheDataItsReasonRequires` and `TestPeerDownDropsTheNotificationWithTheSession` off `notifyCache`, add `TestBMPPeerDownReasonsForLocalEvent18Closes`
- `internal/component/bgp/plugins/bmp/rfc7854_test.go`, `internal/component/bgp/plugins/bmp/rfc8671_test.go`, `internal/component/bgp/plugins/bmp/rfc8671_pre_policy_out_test.go`, `internal/component/bgp/plugins/bmp/statistics_test.go`, `internal/component/bgp/plugins/bmp/rfc7854_sender_queue_test.go` - seed `peerUps` via `recordPeerUpFor` in existing UPDATE tests where needed for R-3
- `internal/le/interoplab/bgp/checkers.go` - register `bmp-peerdown-reason-pmacct` checker sequence
- `internal/le/interoplab/bgp/names.go` - add `scenarioPeerDownReasonPMACCT` and `pmacct` `reason_type` 1, 2, 3, 4 needle constants
- `docs/architecture/api/architecture.md` - update `Close Reasons` table for Event 18 local closes
- `docs/architecture/behavior/peer-lifecycle.md` - update `sessionCloseFor` and `closingNotificationBody` prose
- `docs/architecture/buffer-architecture.md` - add R-1's closing NOTIFICATION body copies on `Session` (`handleNotification`, `notificationWritten`) to the "When a copy is deliberate" table
- `docs/architecture/api/process-protocol.md` - document `CloseNotificationDirection`, `CloseNotificationBody`, and `state`-only closing NOTIFICATION delivery
- `docs/architecture/api/json-format.md` - document optional `data` hex on down state `notification`
- `docs/architecture/api/text-format.md` - document optional `data <hex>` on down state `notification`
- `docs/guide/bmp.md` - add Peer Down reason-by-cause table, `notification`-grant independence, Peer Up gate on Route Monitoring, and `bmp-peerdown-reason-pmacct`
- `docs/architecture/testing/interop.md` - document `bmp-peerdown-reason-pmacct`
- `standards/rfc/discrimination/rfc7854/RFC7854-x-10.json`, `standards/rfc/discrimination/rfc7854/RFC7854-4.9-1.json` - updated by `./le rfc record` only (never by hand)

## Files to Create
- `test/interop/scenarios/bmp-peerdown-reason-pmacct/frr.conf` - FRR BGP peer configuration for `bmp-peerdown-reason-pmacct`
- `test/interop/scenarios/bmp-peerdown-reason-pmacct/pmbmpd.conf` - `pmacct` `pmbmpd` collector configuration for `bmp-peerdown-reason-pmacct`
- `test/interop/scenarios/bmp-peerdown-reason-pmacct/ze.conf` - Ze BMP sender configuration for `bmp-peerdown-reason-pmacct`
- `test/plugin/bmp-sender-peer-down-without-notification-grant.ci` - functional test proving Peer Down reason 1 without `notification` grant (R-1) and Route Monitoring suppression without `open` grant (R-3)

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | No | No config or RPC syntax changes |
| YANG validation constraints | No | None added |
| YANG custom validators | No | No binding refusal needed once down event carries the PDU (R-1) |
| CLI commands/flags | No | None added or changed |
| CLI grammar (keyword before value) | N-A | No CLI command |
| Editor autocomplete | N-A | No YANG leaf |
| Functional test for new RPC/API | N-A | No new RPC; `.ci` test added for BMP behavior without `notification`/`open` grants |
| Pipe completeness | N-A | No CLI output changed |
| Env var registration | No | None added |
| Doctor check for runtime dependencies | No | No new runtime dependency |
| Doctor code per problem class | No | Existing `doctor-bgp-peer-not-reading` and `doctor-bgp-write-path-held` unchanged |
| Prometheus counters/metrics | No | None added or changed |
| BGP family surface (new SAFI / capability / attribute) | N-A | No address family added |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|----------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | No | Correctness repairs on existing BMP sender and BGP close-reason derivation |
| 2 | Config syntax changed? | No | No syntax change; `docs/guide/bmp.md` and `docs/architecture/api/process-protocol.md` note that `state` delivers closing NOTIFICATION without `notification` grant |
| 3 | CLI command added/changed? | No | None |
| 4 | API/RPC added/changed? | No | None |
| 5 | Plugin added/changed? | No | Existing `bgp-bmp` behavior repair |
| 6 | Has a user guide page? | Yes | `docs/guide/bmp.md` (Peer Down reason-by-cause table, `notification`-grant independence, Route Monitoring Peer Up gate, `bmp-peerdown-reason-pmacct`) |
| 7 | Wire format changed? | No | BMP v3 wire format unchanged; reason selection and Route Monitoring gating repaired |
| 8 | Plugin SDK/protocol changed? | Yes, additive | `docs/architecture/api/architecture.md` (`Close Reasons`), `docs/architecture/api/process-protocol.md` (`StructuredEvent.CloseNotificationDirection`, `CloseNotificationBody`), `docs/architecture/api/json-format.md` and `docs/architecture/api/text-format.md` (optional `data` hex) |
| 9 | RFC behavior implemented, changed, or newly proven? | Yes | `./le rfc record` refreshes discrimination records for any edited RFC-tagged BMP units; `./le rfc check` confirms `RFC7854-x-10` and `RFC7854-4.9-1` remain `enforced` |
| 10 | Test infrastructure changed? | Yes | `docs/architecture/testing/interop.md` (adds `bmp-peerdown-reason-pmacct`) |
| 11 | Affects daemon comparison? | No | None |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md` (`sessionCloseFor` Event 18 local causes and `closingNotificationBody`), `docs/architecture/buffer-architecture.md` ("When a copy is deliberate" row for closing NOTIFICATION body copies on `Session`) |
| 13 | Route metadata keys added/changed? | No | None |
| 14 | Prometheus counters added/changed? | No | None |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | None |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | Updated: `docs/architecture/api/architecture.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/buffer-architecture.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/api/json-format.md`, `docs/architecture/api/text-format.md`, `docs/guide/bmp.md`, `docs/architecture/testing/interop.md`. Checked via `./le spec citation anchors spec plan/release/fixes/spec-bmp-sflow-export-rfc-defects.md` and unaffected — DECLARED `// Design:` pages: `docs/architecture/api/ipc_protocol.md` (wire enum spellings unchanged), `docs/architecture/behavior/fsm.md` (single `sessionDown` -> `sessionCloseFor` flow unchanged), `docs/architecture/core-design.md` (`recordWriteFailure` write-budget recording unchanged); advisory anchor pages (all anchor unrelated symbols in `session.go`, `session_write.go`, `session_handlers.go`, `peer_close.go`, `peer_session_end.go`, `reactor_api.go`, `types_bgp.go`, `bridge.go`, `enums.go`, `events.go`, `text_json.go`, `text_human.go`, `bmp.go`, or `interoplab/bgp/checkers.go`): `docs/DESIGN.md`, `docs/architecture.md`, `docs/architecture/api/birdwatcher-compat.md`, `docs/architecture/api/commands.md`, `docs/architecture/api/text-coverage.md`, `docs/architecture/api/text-parser.md`, `docs/architecture/api/update-syntax.md`, `docs/architecture/behavior/fsm-active.md`, `docs/architecture/behavior/fsm-connect.md`, `docs/architecture/behavior/fsm-established.md`, `docs/architecture/behavior/fsm-idle.md`, `docs/architecture/behavior/fsm-open-confirm.md`, `docs/architecture/behavior/fsm-open-sent.md`, `docs/architecture/bgp/structural-forwarding.md`, `docs/architecture/config/transaction-protocol.md`, `docs/architecture/congestion-industry.md`, `docs/architecture/edge-cases/extended-message.md`, `docs/architecture/encoding-context.md`, `docs/architecture/forward-congestion-pool.md`, `docs/architecture/ike/ipsec-8-ikev2-child-xfrm.md`, `docs/architecture/memory/lifetime-contracts.md`, `docs/architecture/message-buffer-design.md`, `docs/architecture/meta/role.md`, `docs/architecture/ospf/ospf-ext-16-ipsec-auth.md`, `docs/architecture/plugin/plugin-system.md`, `docs/architecture/plugin/rib-storage-design.md`, `docs/architecture/plugin/show-enrichers.md`, `docs/architecture/rib-transition.md`, `docs/architecture/route-selection.md`, `docs/architecture/update-building.md`, `docs/architecture/wire/messages.md`, `docs/architecture/wire/mp-nlri-ordering.md`, `docs/architecture/wire/nlri-bgpls.md`, `docs/architecture/wire/nlri.md`, `docs/bgp-fsm.md`, `docs/features/configuration.md`, `docs/features/plugins.md`, `docs/features/srv6.md`, `docs/functional-tests.md`, `docs/guide/add-path.md`, `docs/guide/bgp-policy.md`, `docs/guide/command-reference.md`, `docs/guide/config-reload.md`, `docs/guide/configuration.md`, `docs/guide/ddos-mitigation.md`, `docs/guide/debugging-tools.md`, `docs/guide/graceful-restart.md`, `docs/guide/monitoring.md`, `docs/guide/operational-reports.md`, `docs/guide/operations.md`, `docs/guide/plugins.md`, `docs/guide/route-injection.md`, `docs/guide/route-reflection.md`, `docs/guide/vrrp.md`, `docs/plugin-development/protocol.md`, `docs/plugin-overview.md`, `docs/why-ze.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/guide/bmp.md` "Checking the Live Feed" updated beside `bmp-statistics-pmacct` |

## Design presentation

### What changes

This spec finishes the four remaining BMP RFC 7854 defects on top of the landed close-reason architecture (`4ef90497c6`, `b3dc0806e5`):
1. The closing NOTIFICATION body bytes and direction now travel from `Session` through `PeerInfo` onto `rpc.StructuredEvent` (and as optional `data` hex on JSON/text down state events), allowing `BMPPlugin` to delete its separate `notifyCache` and emit accurate Peer Down reason 1 / reason 3 PDUs even when a peer binding grants `state` without `notification` (R-1).
2. `sessionCloseFor` classifies all Event 18 local closes Ze initiates without a NOTIFICATION (`ErrCongestionTeardown`, `ErrWriteBudgetExpired` per OD-3, `errRawOwnership`, `context.Canceled`) as `rpc.ReasonLocalClose` (BMP Peer Down reason 2 carrying `00 12`) while keeping remote transport drops — including remote drops that meet a held write path — as `rpc.ReasonTCPFailure` (BMP Peer Down reason 4, no Data), leaving Graceful Restart retention and ExaBGP bridge output unchanged (R-2).
3. `handleSenderUpdate` and `handleSenderPrePolicyOut` gate Route Monitoring on `bp.peerUps[se.PeerAddress]` (matching `cacheAdjUpdate` and Peer Down's `reported` guard), so collectors never receive Route Monitoring for a peer whose Peer Up was never sent, while Route Mirroring stays ungated (R-3).
4. A new `pmacct` interop scenario `bmp-peerdown-reason-pmacct` proves reasons 1, 3, and 4 end to end against FRR and `pmbmpd`, paired with functional test `bmp-sender-peer-down-without-notification-grant.ci` (R-4).

### Before and after

1. **BMP bound with `receive { allow [ state open update ]; }` (no `notification` grant) when Ze tears down a peer with Cease 6/2:**
   - Before: `notifyCache` is empty, so `peerDownFor` writes Peer Down reason 2 ("No notification message was sent.") carrying `00 02` instead of reason 1 carrying the Cease PDU.
   - After: `StructuredEvent` carries `CloseNotificationDirection = DirectionSent` and `CloseNotificationBody = [6, 2, ...]`, `notifyCache` is gone, and `peerDownFor` writes Peer Down reason 1 carrying the exact BGP NOTIFICATION PDU.
2. **Slow peer stops reading until Ze's write budget expires (`ErrWriteBudgetExpired`):**
   - Before: `retireWrite` records `ErrWriteBudgetExpired` and leaves on Event 18; `sessionCloseFor` returns `rpc.ReasonTCPFailure`; BMP writes Peer Down reason 4 ("The remote system closed the session without a notification message.").
   - After: `sessionCloseFor` returns `rpc.ReasonLocalClose` with Event 18; BMP writes Peer Down reason 2 with Data `00 12`; Graceful Restart still retains routes and ExaBGP bridge still writes `"closing connection"`.
3. **BMP bound without `open` (so `recordPeerUp` recorded nothing and no Peer Up was sent) while the peer exchanges UPDATEs:**
   - Before: `handleSenderUpdate` streams Route Monitoring for a peer the collector has never seen a Peer Up for.
   - After: `handleSenderUpdate` and `handleSenderPrePolicyOut` check `peerUps`, suppress Route Monitoring for unannounced peers, and continue streaming normally for every peer in `peerUps`.
4. **Independent collector proof of Peer Down reasons:**
   - Before: Only `bmp-locrib-pmacct` (reason 6) existed in `test/interop/scenarios/`.
   - After: `bmp-peerdown-reason-pmacct` verifies `pmacct` `pmbmpd` decodes `"reason_type": 1` (Ze teardown), `"reason_type": 3` (FRR shutdown), and `"reason_type": 4` (FRR `bgpd` kill), with `"reason_type": 2` absent.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| Keep `BMPPlugin.notifyCache` as a fallback beside `StructuredEvent.CloseNotificationBody` | Violates `ai/rules/no-layering.md` (two sources of truth for the same closing NOTIFICATION PDU) and keeps stale cache risk alive |
| Refuse at commit any `bgp-bmp` binding that lacks `notification` | Requires a BMP-specific validator in config/bus and forces operators who do not want Route Mirroring or separate `notification` events to enable them; carrying the closing PDU on the down event fixes every `state` consumer cleanly |
| Treat `ErrWritePathHeld` itself as `rpc.ReasonLocalClose` inside `sessionCloseFor` | `ErrWritePathHeld` records that `writeMu` was busy when a close arrived, not who initiated the close: when the peer drops TCP while Ze's writer is busy, the peer closed the session and `ReasonTCPFailure` (BMP reason 4) is the true RFC 7854 Section 4.9 answer; local closes already carry either a non-18 stop event or a local `closeReason` |
| Add a new `rpc.ReasonWriteBudget` close reason | Unnecessary public API expansion: `rpc.ReasonLocalClose` already exists, carries the exact semantics BMP (reason 2), GR (retain), and ExaBGP (`closing connection`) need, and operators already see the specific cause via `doctor-bgp-peer-not-reading` and `Plugin.CloseCauseWriteBudget` |
| Gate `handleSenderMirror` (Route Mirroring) on `peerUps` too | RFC 7854 Section 4.7 Route Mirroring mirrors verbatim BGP messages including pre-Established OPENs, which arrive before `recordPeerUp` runs |

### Documents departed from

- `docs/architecture/api/architecture.md`, section `Close Reasons`:
  - Current statement: "No NOTIFICATION reached the peer, and ze closed the session on any other event" (and `tcp-failure` row: "No NOTIFICATION, and the transport ended (RFC 4271 Section 8.1 Event 18)").
  - Why: per Thomas's OD-3 decision (2026-11-14: "Yes", "Move it to the BMP"), Event 18 closes that Ze initiates itself without a NOTIFICATION — `ErrWriteBudgetExpired`, `errRawOwnership`, and `context.Canceled`, alongside the already-landed `ErrCongestionTeardown` — must report `local-close` (BMP Peer Down reason 2) rather than `tcp-failure` (BMP Peer Down reason 4, which means the remote system closed the session).
  - After this work: `docs/architecture/api/architecture.md` `Close Reasons` states that `local-close` covers both non-Event-18 local closes and Ze-initiated Event 18 closes (`ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`), while `tcp-failure` covers remote or unexpected transport terminations on Event 18.
- `docs/architecture/behavior/peer-lifecycle.md`, section `FSM state callback`:
  - Current statement: ``"`rpc.ReasonTCPFailure` for Event 18 without either, and `rpc.ReasonLocalClose` for any other event without either."`` (naming only `ErrCongestionTeardown` as an Event 18 `rpc.ReasonLocalClose` exception).
  - Why: per Thomas's OD-3 decision (2026-11-14), R-2 reclassifies the sibling Ze-initiated Event 18 closes (`ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`) from `rpc.ReasonTCPFailure` to `rpc.ReasonLocalClose` carrying Event 18 (BMP Peer Down reason 2 with Data `00 12`), matching the departure on `docs/architecture/api/architecture.md`.
  - After this work: step 4 of `FSM state callback` states that `sessionCloseFor` returns `rpc.ReasonLocalClose` carrying Event 18 for all Ze-initiated Event 18 closes (`isLocalEvent18Cause`: `ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`) and `rpc.ReasonTCPFailure` for remote or unexpected Event 18 transport drops.

### Choices for Thomas

none

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- closing NOTIFICATION body and direction on `Session` -> `PeerInfo` -> `StructuredEvent` and JSON/text
   - Tests: `TestPutStructuredEventClearsClosingNotification`, `TestStructuredStateEventCarriesClosingNotificationBody`, `TestStateDownCarriesClosingNotificationWithoutNotificationGrant`, `TestStateChangeNotificationDataHex`
   - Files: `session.go`, `session_write.go`, `session_handlers.go`, `peer_close.go`, `peer_session_end.go`, `reactor_api.go`, `types_bgp.go`, `pkg/plugin/rpc/bridge.go`, `server/events.go`, `format/session_events.go`, `format/text_json.go`, `format/text_human.go`
   - Verify: failing tests first, implement, scoped package tests pass under `-race`
2. **Phase: Event 18 local closes (R-2)** -- `isLocalEvent18Cause` in `sessionCloseFor`
   - Tests: `TestPeerCloseNamesWriteBudgetExpiryLocal`, `TestPeerCloseNamesEvent18LocalCauses`, `TestPeerCloseNamesVersionErrorNotificationAndReadBodyExit`
   - Files: `peer_close.go`, `pkg/plugin/rpc/enums.go`, `peer_close_test.go`
   - Verify: failing tests first, implement, `./le test unit pkg path ./internal/component/bgp/reactor/` passes under `-race`
3. **Phase: BMP cache removal and Peer Up Route Monitoring gate (R-1, R-3)** -- delete `notifyCache` and gate `handleSenderUpdate`/`handleSenderPrePolicyOut`
   - Tests: `TestBMPPeerDownReasonsForLocalEvent18Closes`, `TestBMPRouteMonitoringSuppressedForUnannouncedPeer`, updated `event_test.go`, `rfc7854_peerdown_data_test.go`, and UPDATE test fixtures (obtain `ze-test-judge` `./le rfc approve` before editing any RFC-tagged unit)
   - Files: `bmp.go`, `bmp_events.go`, BMP tests
   - Verify: failing tests first, implement, `./le job run label bmp-unit command go test -race -tags 'ze_bgp ze_bmp' ./internal/component/bgp/plugins/bmp/` passes
4. **Phase: Functional and interop proof (R-4)** -- `bmp-sender-peer-down-without-notification-grant.ci` and `bmp-peerdown-reason-pmacct`
   - Tests: `test/plugin/bmp-sender-peer-down-without-notification-grant.ci`, `bmp-peerdown-reason-pmacct`
   - Files: `.ci` file, `test/interop/scenarios/bmp-peerdown-reason-pmacct/{frr.conf,pmbmpd.conf,ze.conf}`, `internal/le/interoplab/bgp/checkers.go`, `names.go`
   - Verify: run `.ci` test and `bmp-peerdown-reason-pmacct` (with red-then-green discrimination by reverting `peerDownFor`'s `ReasonTCPFailure` arm)
5. **Phase: RFC records and docs** -- refresh discrimination records and update architecture/guide pages
   - Files: `standards/rfc/discrimination/rfc7854/*.json` (via `./le rfc record`), `docs/architecture/api/architecture.md`, `docs/architecture/behavior/peer-lifecycle.md`, `docs/architecture/buffer-architecture.md`, `docs/architecture/api/process-protocol.md`, `docs/architecture/api/json-format.md`, `docs/architecture/api/text-format.md`, `docs/guide/bmp.md`, `docs/architecture/testing/interop.md`
   - Verify: `./le rfc check` and `./le doc check all` pass

### Critical Review Checklist
| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-1..AC-7 has an implementation and test at file:line |
| Correctness | No Event 18 local close (`ErrCongestionTeardown`, `ErrWriteBudgetExpired`, `errRawOwnership`, `context.Canceled`) yields `ReasonTCPFailure` or BMP reason 4; no remote transport drop yields `ReasonLocalClose` or BMP reason 2 |
| Rule: `ai/rules/no-layering.md` | `BMPPlugin.notifyCache`, `notifyPDU`, and `cacheNotificationPDU` are completely deleted, never kept as a fallback |
| Rule: `ai/rules/plugins.md` | `CloseNotificationBody` is cloned out of pooled buffers before crossing boundaries and cleared in `PutStructuredEvent` |
| Rule: `ai/rules/principles.md` | Missing PDU on `ReasonNotification` logs WARN naming the peer rather than silently falling back |
| Rule: `ai/rules/rfc-compliance.md` | Each `peerDownFor` arm, `isLocalEvent18Cause`, and `handleSenderUpdate` Peer Up gate carries its verbatim RFC 7854 quote; all edited RFC-tagged units have `ze-test-judge` approval and fresh `./le rfc record` entries |

### Deliverables Checklist
| Deliverable | Verification method |
|-------------|---------------------|
| Reactor + server + format + rpc unit tests | `./le job run label bgp-close-unit command go test -race -tags 'ze_bgp ze_bmp' ./internal/component/bgp/reactor/ ./internal/component/bgp/server/ ./internal/component/bgp/format/ ./pkg/plugin/rpc/ ./internal/exabgp/bridge/` |
| BMP unit tests | `./le job run label bmp-unit command go test -race -tags 'ze_bgp ze_bmp' ./internal/component/bgp/plugins/bmp/` |
| Functional `.ci` proof | `./le test bgp plugin bmp-sender-peer-down-without-notification-grant` |
| Interop `pmacct` proof | `INTEROP_SCENARIO=bmp-peerdown-reason-pmacct ./le test integration interop` |
| RFC & doc checks | `./le rfc check` and `./le doc check all` |

### Security Review Checklist
| Check | What to look for |
|-------|------------------|
| Input validation | Received NOTIFICATION body length is already validated by `hdr.ValidateLengthWithMax` (`2..65516`) before `handleNotification` clones it; `peerDownFor` guards `len(body) >= 2` before synthesizing the BGP PDU |
| Resource exhaustion | At most one `closingNotifBody` per `Session`, freed with the `Session`; `PutStructuredEvent` clears references to prevent pool retention |

### Failure Routing
| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read producer source in Current Behavior; if misunderstood -> RESEARCH |
| `pmacct` output differs from assumption A-1 | Inspect `pmbmpd` JSON log in container diagnostics and fix needle without weakening proof |
| Audit finds a missing AC | Back to the relevant phase and implement |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights
- Separating the sFlow D2 work into `spec-sflow-export-rfc-defects` (closed in 2d509d3946) keeps each spec scoped to one subsystem family while keeping the existing BMP spec filename intact for all incoming citations.
- Carrying `CloseNotificationBody` on `Session` -> `PeerInfo` -> `StructuredEvent` (and optional `data` hex on JSON/text) builds directly on `4ef90497c6` and `b3dc0806e5`, eliminates `BMPPlugin.notifyCache`, and makes forked `bgp-bmp` (`spec-bmp-late-attach-and-forked.md`) receive the same closing PDU over JSON without a second mechanism.

## Owned journal rows
| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `message-for-a-peer-never-announced.md` | 2026-10-13 | bmp `handleSenderUpdate` (`bmp_events.go`): Route Monitoring streamed for a peer with no Peer Up (fixed by R-3) |
| `declared-format-contradicts-payload.md` | 2026-08-31 | BMP sender Peer Down for a BGP peer (`bmp_events.go`): already fixed at HEAD (`peerDownFor` writes Data per reason; status cell still opens with `open:` before `FIXED 2026-09-20` and is retired to `fixed:` at closure) |

## Key Design Decisions
| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| Build R-1..R-4 on the landed `4ef90497c6` + `b3dc0806e5` close pipeline (OD-0, 2026-11-14) | Re-introduce pre-`4ef90497c6` Q-1/Q-3/Q-9 design (drop `FSMEvent`, reason 1 on unsent NOTIFICATION) | Landed code already passed `RFC7854-x-10` and `RFC7854-4.9-1` re-judges and Thomas declared the old D1 draft historical |
| Capture immutable closing NOTIFICATION body on `Session` and delete `BMPPlugin.notifyCache` (R-1) | Keep `notifyCache` as fallback; refuse bindings without `notification` | Single source of truth (`ai/rules/no-layering.md`); PDU lifetime tied to `Session` by construction; works without `notification` grant |
| Explicit `isLocalEvent18Cause` predicate in `sessionCloseFor` covering `ErrCongestionTeardown`, `ErrWriteBudgetExpired` (OD-3), `errRawOwnership`, and `context.Canceled` (R-2) | Treat any non-nil `closeReason` or `ErrWritePathHeld` as local close; add new `ReasonWriteBudget` constant | Distinguishes Ze-initiated Event 18 closes from remote drops (`EPIPE`, `ECONNRESET`, held write path on remote close) while preserving `TestSessionCloseForCoversEveryCause`, GR retention, and ExaBGP bridge output |
| Gate `handleSenderUpdate` and `handleSenderPrePolicyOut` on `bp.peerUps`, leaving `handleSenderMirror` ungated (R-3) | Gate all BMP message types including Route Mirroring | Matches RFC 7854 Sections 3.3 and 4.7, `cacheAdjUpdate`, and `handleSenderState` |

## Known Limitations
- Late-attached `bgp-bmp` (a peer Established before `bgp-bmp` saw its OPEN exchange) and forked `bgp-bmp` (`OnEvent` JSON rail) are owned by `plan/release/fixes/spec-bmp-late-attach-and-forked.md`.
- Loc-RIB End-of-RIB ordering is owned by `plan/release/fixes/spec-bmp-locrib-dump-end-of-rib-before-routes.md`.
- sFlow v5 `sample_pool` wrap (D2) and the two multi-homed sFlow agent-address `.ci` tests are owned by `spec-sflow-export-rfc-defects` (closed in 2d509d3946).

## RFC Documentation (Scope: protocol)

Add `// RFC 7854 Section 4.9: "<quoted sentence>"` above `isLocalEvent18Cause` in `peer_close.go` and each `peerDownFor` arm in `bmp_events.go`, and `// RFC 7854 Section 3.3: "<quoted sentence>"` above the `peerReportedUp` gate in `handleSenderUpdate` and `handleSenderPrePolicyOut`.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 7854 Section 4.9 | `peerDownFor` emits reason 1/3 carrying the full closing BGP NOTIFICATION PDU even without a `notification` grant, reason 2 with two-octet `FSMEvent` for all local closes without NOTIFICATION (including Event 18 local closes such as `ErrWriteBudgetExpired`), reason 4 with no Data for remote transport loss, and reason 5 with no Data for deconfigured peers | `route-mirroring true` continues to mirror NOTIFICATIONs independently; `loc-rib true` keeps RFC 9069 reason 6 | `TestRFC7854PeerDownCarriesTheDataItsReasonRequires`, `TestRFC7854PeerDownOmitsDataWhereTheReasonHasNone`, `TestBMPPeerDownReasonsForLocalEvent18Closes`, `bmp-sender-peer-down-without-notification-grant.ci`, `bmp-peerdown-reason-pmacct` | `TestBMPRouteMirroringSend`, `bmp-locrib-pmacct` |
| RFC 7854 Section 3.3 | Route Monitoring (`handleSenderUpdate`, `handleSenderPrePolicyOut`) is emitted only for peers whose Peer Up was recorded (`peerUps`) | Route Mirroring (`handleSenderMirror`) continues mirroring pre-Established OPENs | `TestBMPRouteMonitoringSuppressedForUnannouncedPeer`, `bmp-sender-peer-down-without-notification-grant.ci` | `TestBMPRouteMirroringSend` |
| RFC 4724 Section 4 | `rpc.ReasonForbidsRetention` remains `true` only for `ReasonNotification` and `ReasonAdjRIBInInvalid`; Event 18 local closes (`ReasonLocalClose`) retain routes just like `ReasonTCPFailure` | Existing GR retention rules unchanged | `TestPeerCloseNamesWriteBudgetExpiryLocal`, `TestPeerCloseNamesEvent18LocalCauses` | Existing GR tests in `internal/component/bgp/plugins/gr/` |

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Files to Modify names feature code, not only tests
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions with positive outcomes and permitted survivors
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist answered Yes / No / N-A with reasons

### Goal Gates (MUST pass)
- [ ] AC-1..AC-7 all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: scoped `reactor`, `server`, `format`, `rpc`, `exabgp/bridge`, and `bmp` package tests under `-race -tags 'ze_bgp ze_bmp'`, `bmp-sender-peer-down-without-notification-grant.ci`, and `bmp-peerdown-reason-pmacct`. GitHub CI verifies the pushed commit
- [ ] Feature code integrated (`internal/component/bgp/...`, `pkg/plugin/rpc/...`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Reciprocal split item (sFlow D2) named in `spec-sflow-export-rfc-defects` (closed in 2d509d3946)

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
- [ ] **Commit A:** code + tests + docs + edited spec + journal row updates
- [ ] **Commit B:** `remove plan/release/fixes/spec-bmp-sflow-export-rfc-defects.md` only, in the same `./le commit create` script
