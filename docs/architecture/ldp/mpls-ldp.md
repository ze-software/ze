# LDP Architecture

Ze implements LDP (RFC 5036): UDP hello discovery, a TCP session FSM, a Label
Information Base, and a dataplane write through the MPLS FIB event bus.

| Concern | File |
|---------|------|
| UDP hello discovery | `discovery.go` |
| Per-interface discovery lifecycle | `discovery_manager.go` |
| Session FSM | `session.go` |
| Wire codec | `wire.go` |
| Label Information Base | `lib.go` |
| Local FEC origination | `local.go` |
| Dataplane write | `fib.go` |
| Component registration and SDK lifecycle | `register.go` |
| Event bus types | `events.go` |
| `show ldp ...` proxies | `cmd_show.go` |
| Port 646 readiness check | `doctor.go` |
| Problems reported to the operator | `problems.go` |
| OSPF `ldp-sync` client schema | `client/ospf/yang/ze-ldp-ospf-conf.yang` |

<!-- source: internal/plugins/ldp/client/ospf/yang/ -- OSPF LDP-sync client augment -->

## Decision: local label exhaustion refuses the FEC

`LIB.EnsureLocal` gives each originated FEC one stable local label from 16 to
1048575, and local labels are never freed. When every label in that range is
bound, `allocateLabelLocked` returns `ErrLabelSpaceExhausted` and the FEC gets
no binding: the engine logs an error naming the FEC and does not originate it.
Handing out a label already bound would advertise one label for two FECs, which
RFC 3031 section 3.14 forbids.
<!-- source: internal/plugins/ldp/lib.go -- allocateLabelLocked, EnsureLocal -->

## Decision: reconcile discovery, do not restart the engine

A config reload diffs the desired interface set against the running per-interface
discovery goroutines. Added interfaces start, removed interfaces cancel. The
alternative, restarting the whole engine, was rejected because it disturbs
sessions on links that did not change.

Stopping discovery is enough to tear a session down. With no hellos the
neighbor's adjacency ages out through the existing hold timer and the session
follows. No per-interface session teardown exists, and none is needed.

<!-- source: internal/plugins/ldp/discovery_manager.go -- reconcile, startFn -->

The discovery start function is an injected field, so reconcile is unit-testable
with no multicast I/O.

## Decision: the KeepAlive Time is read when the session opens

RFC 5036 section 3.5.3 exchanges the KeepAlive Time one time, in the
Initialization message, so a running session cannot renegotiate it. Ze reads
`ldp/keepalive-time` at the moment it builds a session, from the config in force
then, and never afterwards. A reload therefore reaches the sessions that open
after it, and an established session keeps the value it negotiated. Tearing
sessions down to apply a new timer was rejected: it drops every LSP the peer
carries, which is a large price for a timer change.

The value is read from the active config rather than from the copy the discovery
goroutine started with. Discovery reconciles per interface, and an interface that
is already running keeps its goroutine, so a reload that changes only a timer
would otherwise reach nothing.

<!-- source: internal/plugins/ldp/register.go -- sessionConfigForAdj, startSessionForAdj -->
<!-- source: internal/plugins/ldp/session.go -- SessionConfig, NewSession -->

## Decision: the establishment KeepAlive answers the peer's Initialization

Ze dials every session, so it always plays the active role of RFC 5036 section
2.5.3. Nothing listens on TCP port 646, and a peer that plays the active role
finds no listener. `runSession` sends ze's Initialization first. It sends no
KeepAlive until the peer's Initialization has arrived and `processMessages` has
accepted it. The accepted callback then sends the KeepAlive that accepts the
peer's parameters, and the session moves to OPENREC. The periodic KeepAlive
sender waits for that reply before its first period starts.

The session is operational only when the peer's KeepAlive arrives after that
(RFC 5036 section 2.5.3 item 2.d, the OPENREC row of section 2.5.4). The
operational callback runs then, once: it publishes the `ldp` `session-up` event,
naming the discovering adjacency's interface and LDP Identifier, and only then
advertises the local Label Mappings. A peer that accepts the TCP connection, or
even the Initialization, and never sends its KeepAlive produces no `session-up`,
so an IGP running LDP-IGP synchronization (RFC 5443) keeps the link at maximum
cost. Publishing `session-up` on the TCP connect was rejected for that reason:
OSPF started its hold-down on a session that did not exist, and declared the link
synchronized when the hold-down expired.

In OPENSENT, every complete message other than Initialization draws a fatal
Shutdown Notification before the connection closes; in OPENREC, only KeepAlive
is accepted (RFC 5036 section 2.5.4). The check precedes message-body decoding
and dispatch: a Label Mapping or Address message cannot install state before
establishment, and an unknown message's U bit cannot authorize ignoring it.
This includes a peer Shutdown Notification: section
3.5.1.1 explicitly requires a Shutdown response during initialization. A failed
Notification write is logged and the connection still closes; the existing
write deadline bounds the attempt. Notification handling on an operational
session is unchanged.

A KeepAlive sent right after the Initialization was rejected. A KeepAlive tells
the peer that its parameters are acceptable, and ze has not read them yet. When
the peer's Initialization is unacceptable, a KeepAlive sent ahead of it
contradicts the Notification that follows.

<!-- source: internal/plugins/ldp/register.go -- runSession, startSessionForAdj, sessionUpEvent -->
<!-- source: internal/plugins/ldp/session.go -- handleInit, keepaliveReceived, ReadLoop -->

Session states are local FSM values, not decoded peer codes. State dispatch and
`SessionState.String` treat an unnamed value as an internal BUG; zero remains
the named NonExistent state. Peer-message rejection and named state behavior
are unchanged.

<!-- source: internal/plugins/ldp/session.go -- SessionState.String, processMessages, handleInit -->

## Decision: an unacceptable Initialization is NAK'd, never clamped

`processMessages` checks the Common Session Parameters before `handleInit` reads
them, and refuses three things: a PDU header whose LDP Identifier is not the
one of the Hello adjacency the session was opened for (Session Rejected/No
Hello, RFC 5036 section 3.5.3), a Protocol Version other than 1, and a
KeepAlive Time of 0. Each refusal sends the Notification RFC 5036 section 3.9
names for it, then returns the cause, which ends the read loop and closes the
connection.

Clamping the KeepAlive Time to a floor was rejected. RFC 5036 section 3.5.3 makes
the field a "Two octet unsigned non zero integer", and section 3.5.1.2.5 makes an
unacceptable session parameter a fatal error, so the RFC's answer is to reject the
session rather than to invent a value the peer never proposed. The defect that
clamping would have hidden is worth naming: the negotiation takes the smaller of
the two proposals, so a peer sending 0 won it, the hold time became 0, and the
next read deadline of now+0 timed out and was reported as a keepalive expiry.

`sendNotification` bounds its write with a deadline, so a peer that has stopped
reading cannot hold the read loop open by never draining its receive window. It
clears the deadline after an advisory write, because two of the statuses ze sends
are advisory and the session stays up behind them.

Two advisory Notifications leave the session up. An unknown TLV whose U bit is
clear draws Unknown TLV (0x06) and the message it arrived in is ignored, as RFC
5036 section 3.3 requires; a TLV type the RFC registers is never unknown, so an
optional parameter ze reads nothing from is skipped whatever its U bit says. A
Label Mapping whose Hop Count TLV exceeds `ldp/hop-count-max` draws Loop
Detected (0x0B) and the mapping is not applied (section 3.4.4.1).
The same check is not implemented for Label Request: `processMessages` leaves
that message type unhandled. RFC5036-3.4.4.1-1 and -2 therefore remain weak for
their whole-message scope; the Label Mapping proof does not cover that absent
receive path. `plan/post-release/features/spec-ldp-label-request-path.md` owns it.

A received Notification is read too: a Status Code with the E bit set ends the
read loop, which closes the connection and drops the peer's bindings (section
3.5.1.1). A malformed Generic Label TLV draws a Notification (next section).
A Label Mapping with no FEC TLV or no Generic Label TLV is ignored: ze answers
the advisory Missing Message Parameters Notification (0x00000016), and the
session stays up (section 3.5.1.2.1). An absent label is never read as 0, which
is Explicit NULL.
Every other decoding error outside the initialization type checks still closes
silently; `standards/rfc/short/rfc5036.md` records that remaining gap in RFC5036-2.5.3-2
and RFC5036-3.5.1-1.

<!-- source: internal/plugins/ldp/session.go -- processMessages, rejectInit, sendNotification, ignoreUnknownTLV -->
<!-- source: internal/plugins/ldp/wire.go -- encodeNotification, decodeNotification, skipTLV, statusSessionRejectedNoHello -->

## Decision: a label that is not 20 bits ends the session

`decodeGenericLabel` reads the label of every Label Mapping and Label Withdraw a
peer sends. It accepts 0 to 1048575 in a four-octet value. RFC 5036 section
3.4.2.1 defines the field as "a 20-bit label value", so a larger number, or a
value shorter than four octets, is a TLV value ze cannot decode. Section
3.5.1.2.2 makes that "a fatal error signaled by the Malformed TLV Value Status
Code": `refuseMalformedTLV` sends the Notification (Status Code 0x80000008, E
set) naming the message, then the read loop ends, and the session's end closes
the connection and withdraws the peer's bindings. Neither the label nor anything
later in that PDU is applied.

Storing the label and leaving the check to `sysrib` was rejected.
`validateLabelBindingBatch` refuses a whole `(mpls-fib, label-binding)` batch
for one label above 20 bits, and a replay puts every peer's bindings in one
batch, so one peer's bad label would cost the bindings of all of them. Masking
the number to 20 bits was rejected too: ze would forward on a label the peer
never meant.

<!-- source: internal/plugins/ldp/wire.go -- decodeGenericLabel, decodeLabelMapping, statusMalformedTLVValue -->
<!-- source: internal/plugins/ldp/session.go -- decodeLabelWithdraw, refuseMalformedTLV -->
<!-- source: internal/component/sysrib/ldp_binding.go -- validateLabelBindingBatch -->
<!-- test: internal/plugins/ldp/label_range_test.go TestSessionAcceptsLargestLabel, TestSessionRefusesMalformedLabel, TestSessionIgnoresMappingWithoutMandatoryParameter -->

## Decision: KeepAlive Timer expiry is reported before the close

When no PDU arrives before the read deadline `ReadLoop` arms from the KeepAlive
Timer, `keepaliveTimerExpired` sends one Notification carrying KeepAlive Timer
Expired (Status Code 0x80000014, E set, F clear, Message ID and Message Type 0),
then `ReadLoop` returns `errKeepaliveExpiry` and `runSession`'s deferred `Stop`
closes the connection. RFC 5036 section 2.5.4 answers a Timeout in OPERATIONAL
with "Transmit Shutdown msg and close transport connection", a Shutdown being
any fatal Notification, and section 3.5.1.2.3 names the code. A Timeout in
OPENSENT or OPENREC draws the same code: the state machine NAKs it there, and
the timer that expired is the same one. No liveness monitor or other config
gates the send. A failed or timed-out write is logged once at Warn and the
session closes anyway.

Every PDU ze writes on a session goes through `writePDU` or `sendNotification`,
serialized by one write lock. A fatal Notification, written or only attempted,
makes every later write fail with an error, so it is the last PDU on the wire
and the KeepAlive sender exits on its next attempt. A write that stops part way
through a PDU refuses later writes the same way, because the peer would read
the next PDU as the tail of the broken one. `sendNotification` arms its write
deadline before it takes the lock: a KeepAlive blocked on a peer that stopped
reading holds the lock, and the deadline fails that write too, so the wait for
the lock and the Notification write share one five-second budget. Cancelling
the KeepAlive sender first was rejected: it covers only that one sender, and a
cancel does not wait for a write already in flight.

<!-- source: internal/plugins/ldp/session.go -- keepaliveTimerExpired, writePDU, writeLocked, sendNotification -->
<!-- source: internal/plugins/ldp/wire.go -- statusKeepaliveTimerExpired -->

## Decision: a Ze defect a peer reaches ends one session or drops one Hello

Two LDP tasks read network input, and each defers the shared panic guard
(`internal/core/taskguard`, `docs/architecture/diagnostics/crash-capture.md`,
"Recovered panics") once, at its entry, never per message:

| Task | Entry | A contained panic |
|------|-------|-------------------|
| `session` | `runSession`, the goroutine `startSessionForAdj` starts for each dialed adjacency | Sends one Notification carrying Internal Error (Status Code 0x80000019, E set), then `runSession`'s deferred `Stop` closes the connection and `onDone` runs the usual session-end teardown: the session leaves the table and its bindings are withdrawn. SessionDown is published only when the session had reached OPERATIONAL, so it answers a SessionUp. The neighbor's next Hello sets the session up again, at once when the session had reached OPERATIONAL and after the setup backoff when it had not |
| `discovery` | `readDiscoveryLoop` around each `readDiscovery` pass | Drops the Hello being applied. `readDiscoveryLoop` starts the next pass at once on the same socket, so discovery never sends Hellos from a socket nobody reads |

RFC 5036 section 3.5.1.2.7 names the code: "When such a condition prevents an
implementation from interacting correctly with a peer, the implementation
should, when capable of doing so, use the Internal Error Status Code to signal
the peer." The guard's end sends it through `sendNotification`, so the write
deadline bounds the wait for the write lock as it does for KeepAlive Timer
expiry, and the frame that panicked cannot hold that lock: every hold is
released by `defer`. The log line names the peer and the type of the message
being applied, which `processMessages` records as it reads each message header.
Each panic counts in `ze_task_panics_total{component="ldp",task}` and writes a
crash record that `ze show crashes` lists.

<!-- source: internal/plugins/ldp/panic_guard.go -- ldpPanics, describeSession, notifyInternalError, describeDiscovery -->
<!-- source: internal/plugins/ldp/register.go -- runSession, readDiscoveryLoop, readDiscovery -->
<!-- source: internal/plugins/ldp/wire.go -- statusInternalError -->

## Decision: a failed session setup backs off on the Hello cadence

Discovery calls `startSessionForAdj` on every Hello from an adjacency, not on
the first one. The function returns at once while a session exists, and it is
where a retry starts once one does not. A setup attempt that ends before the
session is operational (an Initialization NAK'd by either side, a transport that
closed during the exchange, a refused TCP connect) records a backoff for the
adjacency: the next attempt waits 15 seconds, then double that on each further
failure up to 2 minutes, which is what RFC 5036 section 2.5.3 requires for a
NAK'd Initialization. Such an attempt publishes no SessionDown: it never
published a SessionUp, so a reader such as OSPF LDP-IGP synchronization, which
keys its state by interface, keeps the state it had, even on a link where
another neighbor's session is up.

A session that reached operational clears the backoff when it ends, whatever
ended it, and publishes exactly one SessionDown, carrying the neighbor's address,
its LDP Identifier and the adjacency's interface. The neighbor's next Hello then
dials at once. RFC 5036 section 2.5.3 releases the throttle once Initialization
messages stop being NAK'd: "After such a configuration action, there is no
further need to throttle subsequent session establishment attempts (until their
Initialization messages are NAK'd)."

`onDone` cannot read whether the session was operational from the session: Stop
resets the state to non-existent, and Stop runs before `onDone` and may already
have run from `expireAdjacencies` or a failed KeepAlive send. `runSession` keeps
the fact in a local that its on-operational callback sets, on the same
goroutine, and hands it to `onDone` from a deferred call that reads it when it
runs.

An adjacency that expires drops its backoff entry, so a neighbor rediscovered
later is dialed on its first Hello. `expireAdjacencies` marks the session as
ended by the expiry before it stops it, and `onDone` records no setup failure
for such a session, so the entry stays gone whatever state the session was in.
RFC 5036 section 2.5.3 does not say what becomes of the backoff when the
adjacency is lost, and FRR's ldpd forgets it too: `adj_del` calls `nbr_del` once
a neighbor has no adjacency left in its address family, `nbr_del` stops the
initialization delay timer and frees the neighbor with its delay count, and
`nbr_new` allocates the next one zeroed, so a neighbor rediscovered later is
dialed with no delay.

The TCP connect runs on a goroutine of its own (`openSession`), and never with
`sessionsMu` held. A Hello names the address, and any host on the link can send
one, so a connect on the discovery goroutine would let one Hello stop every other
neighbor for the length of the dial timeout. A neighbor has one connect at a time,
and at most 64 run at once (`setupDialsMax`). A Hello over that limit starts
nothing, and the neighbor's next Hello tries again.
<!-- source: internal/plugins/ldp/register.go -- startSessionForAdj, openSession, setupDialsMax -->

Nothing authenticates an LDP neighbor, so what one can make Ze keep is bounded. Ze
ignores what is past a limit, keeps the sessions and labels it has, and reports it as
`doctor-ldp-neighbor-limit`.

| Limit | Value | Constant |
|-------|-------|----------|
| Neighbors of one interface | 256 | `adjacenciesPerInterfaceMax` |
| Interface addresses of one neighbor | 1,024 | `peerAddressesMax` |
| Labels of all neighbors together | 500,000 | `remoteBindingsMax` |
| Life of an adjacency with no Hello | the lower of the two hold times proposed (RFC 5036 section 3.5.2), 45 seconds at most for a Targeted Hello, which Ze does not send | `negotiatedHoldTime` |

The labels of one neighbor share one list of candidate next hops
(`candidateNextHops`), built again when its addresses change.
<!-- source: internal/plugins/ldp/discovery.go -- adjacenciesPerInterfaceMax, negotiatedHoldTime, hasRoom -->
<!-- source: internal/plugins/ldp/session.go -- peerAddressesMax, candidateNextHops -->
<!-- source: internal/plugins/ldp/lib.go -- remoteBindingsMax -->

A Message Length that is too small, or that goes past the PDU, ends the session
with a Bad Message Length Notification (RFC 5036 section 3.5.1.2.1).
<!-- source: internal/plugins/ldp/session.go -- processMessages, badMessageLength -->

The interop scenario `ldp-backoff-clear-frr` checks the operational case against
FRR: after `clear mpls ldp neighbor` ends a session that was OPERATIONAL, ze
dials again on FRR's next Hello and logs no setup backoff for that end.

No timer goroutine exists for this: the Hello is the tick, and an adjacency that
stops sending Hellos retries nothing.

<!-- source: internal/plugins/ldp/register.go -- startSessionForAdj, runSession, setupRetry, recordSetupFailure, expireAdjacencies, processDiscoveryPacket -->
<!-- source: internal/plugins/ldp/session.go -- markAdjacencyExpired, endedByAdjacencyExpiry, ReadLoop -->
<!-- source: internal/plugins/ldp/session_end_test.go -- TestSessionEndAfterOperationalClearsBackoff, TestSessionEndBeforeOperationalPublishesNoSessionDown, TestRunSessionReportsOperationalToOnDone -->
<!-- source: internal/le/interoplab/bgp/check_ldp_backoff_clear.go -- checkLDPBackoffClear, requireLDPBackoffReleased -->

## Decision: LDP names no forwarding writer

LDP's forwarding entries reach the data plane `interface { backend }` selects,
so its registration declares `NeedsDataPlane` and its `Dependencies` hold only
`sysctl`. The engine loads `fib-kernel` on `kernel` and `fib-vpp` on `vpp`.
Naming `fib-kernel` instead loaded the kernel writer on a VPP deployment, where
no label LDP advertised was forwarded.

Forwarding splits by table ownership:

- **Remote FEC-to-label bindings (`(mpls-fib, label-binding)` -> `sysrib`):**
  LDP does not program table-0 `OpPush` entries directly on `(mpls-fib, entry)`.
  Instead, `fib.go` publishes each peer's remote bindings via
  `(mpls-fib, label-binding)` (`LabelBindingAdd` with masked `FEC`, `PeerID`,
  deduplicated `NextHops` covering the resolved directly connected next hop
  (connected means a subnet of the default network instance,
  `network.InterfaceAddrs`), all
  peer-advertised interface addresses, and the session peer address, and
  `Label`; `LabelBindingWithdraw` on Implicit NULL or Label Withdraw per RFC
  5036 Section 3.5.7 and RFC 3032 Section 2.1; `LabelBindingWithdrawPeer` on
  peer-down or LDP shutdown). `sysrib` decorates eligible unlabeled winning
  routes (`ospf`, `isis`, `static`) whose resolved next hop matches the
  advertising peer and programs the selected data-plane writer. LDP declares
  `mpls-fib:label-binding` in `Sends` and `mpls-fib:binding-replay-request` in
  `Receives`, and answers `(mpls-fib, binding-replay-request)` over the SDK
  event envelope (`OnEvent` / `EmitEvent`, internal and forked alike) by
  re-emitting every active remote non-Implicit-NULL binding held in `LIB`.
- **Local egress pops (`(mpls-fib, entry)`):** `fib.go` submits egress `OpPop`
  entries (and any transit `OpSwap` entries) with synchronous `mplsfib.Apply`,
  which waits for the writer to accept the batch and logs any refusal with the
  entry and its cause. It keeps the set of pops it wants installed and answers a
  writer's `(mpls-fib, replay-request)` by re-applying that set with
  `mplsfib.ApplyReplay`, so a writer that opens after LDP started, or after VPP
  lost its FIB, still gets the egress pops LDP programmed at start
  (`docs/architecture/mpls/mpls-kernel.md`). The replay subscription ends before
  the engine withdraws its entries at stop.

<!-- source: internal/plugins/ldp/register.go -- NeedsDataPlane, ldpSends, ldpReceives -->
<!-- source: internal/plugins/ldp/fib.go -- applyRemoteBinding, withdrawRemoteBinding, reconcilePeerDown, replayRemoteBindings, programPop, replay -->

## Decision: the doctor check is self-contained

The port 646 readiness check probes a UDP and a TCP bind through a test seam and
registers through the plugin's own `Registration.DoctorChecks`, not a central
check list. Its `DoctorCheckDef.Dependencies` names the LDP plugin itself, not a
forwarding writer. Removing the LDP plugin removes its check.

The runtime check `ldp-label-entries` reports what only LDP knows on
`(mpls-fib, entry)`: each egress pop (and transit swap) it wants that no writer
carried out, because no writer was running or the writer refused it. `fib.go`
keeps each such entry with the writer's cause until a later apply of the same
in-label succeeds, and the check answers one `doctor-fib-mpls-no-writer` error
per entry, at most 32 and a count of the rest. Remote FEC-to-label bindings
reach table-0 IP routes through `(mpls-fib, label-binding)` and `sysrib`, where
FIB programming failures report `fib-sync-failure` on the FIB writer rather than
`ldp-label-entries`. It is declared in the Stage 1 registration LDP's runner
sends and answered by LDP's own `OnDoctorCheck`, because the record lives in
LDP's process, which may be a forked one. The writer's own check
(`fib-vpp-label-entries`, including the label routes a previous run left in
VPP) is described in `docs/architecture/mpls/mpls-kernel.md`, "Doctor checks".

<!-- source: internal/plugins/ldp/doctor.go -- the port 646 readiness check -->
<!-- source: internal/plugins/ldp/doctor_label.go -- labelEntriesCheckDecl, labelDoctorFindings -->
<!-- source: internal/plugins/ldp/register.go -- OnDoctorCheck, DoctorChecks -->

## Decision: a discovery or session problem is logged once per condition

Five problems reach the operator at the default level, each as one WARN line
with what, why and the fix, under a doctor code LDP registers
(`registerLDPDiagnosticCodes`), and as a raise on the daemon's report bus
under the same code. The raise goes through the SDK (`RaiseIssue`,
`ClearIssue`), so it reaches the daemon when LDP runs forked; the process-local
`internal/core/report` would not. Every raise and clear goes through the plugin
report queue `runLDPEngine` starts (`docs/architecture/doctor-and-health-checks.md`,
"Recent events"), so no discovery or session goroutine waits for the daemon;
the WARN line says whether the queue took the raise (`report=queued`, or
`report-error`), and a raise the daemon refuses later is logged at WARN under
the same code.

| Problem | Code | Counted in | Logged and raised |
|---------|------|------------|-------------------|
| A Hello that fails to send on an interface | `doctor-ldp-hello-send-failed` | `ze_ldp_hello_send_errors_total{interface}`, every failure | The first failure after a success raises a warning; while the daemon has refused the run's latest raise, a failure at least `helloDiscardQuiet` (a minute) after it raises again, with no new WARN line; the next Hello that sends, or the end of discovery on the interface, clears it |
| A malformed datagram on the discovery port | `doctor-ldp-hello-discarded` | `ze_ldp_hello_discards_total{interface}`, every discard | The first discard after a quiet minute on the interface, as an error event |
| A session that ended without Ze stopping it | `doctor-ldp-session-ended` | none | Each such end, as an error event; a session Ze stopped (adjacency expiry, reload, a KeepAlive it could not send) is an INFO line |
| The addresses of this router cannot be listed when a session starts | `doctor-ldp-addresses-unread` | none | Each such session, as an error event with the cause. No subnet counts as connected for that session, so `pickNextHop` answers the transport address |
| A neighbor or an interface past a limit above | `doctor-ldp-neighbor-limit` | none | The first one of each session, or of an interface in a quiet minute, as an error event |
| A Label Mapping with no label or no FEC, which ze ignored | `doctor-ldp-message-ignored` | none | The first one of each session, as an error event: the neighbor chooses how many arrive |

A fatal Notification from the neighbor ends the session, so that end is the
one problem and it WARNs once, under `doctor-ldp-session-ended`. The read loop
records the Notification itself at INFO (`ldp: fatal notification received,
closing the session`, with `status` and `refers-to`), and the error it returns,
which is that WARN's cause, carries the status and the message type it refers
to, so the second WARN it once wrote is not needed to keep either.
<!-- source: internal/plugins/ldp/session.go -- processMessages -->

A Hello goes out every Hello interval and a malformed Hello arrives at the
rate its sender chooses, so a WARN per packet was rejected: it floods the log
and hides the next problem. RFC 5036 section 3.5.1.2.1 discards a malformed
discovery PDU "silently", which binds the wire: no Notification answers it,
and the count and the line stay local. Every malformed datagram is counted,
including the truncated ones that used to be dropped with no record. A
failed close of the discovery socket and a failed TTL set carry the
refuse-by-default annotation: discovery is stopping in the first case, and
224.0.0.2 is link-local with a kernel default TTL of 1 in the second.

<!-- source: internal/plugins/ldp/problems.go -- issueQueue, helloSendHealth, helloDiscardLog, noteHelloDiscard, reportSessionEnd, reportMessageIgnored, reportAddressesUnread, registerLDPDiagnosticCodes -->
<!-- test: internal/plugins/ldp/problems_test.go TestLDPHelloSendRetriesARefusedRaiseOncePerWindow, TestLDPUnreadAddressesAreReported -->
<!-- source: internal/plugins/ldp/register.go -- discoverOnInterface, processDiscoveryPacket, sendHello, runSession -->

## Decision: discovery rebinds its multicast socket when the control device moves

Basic Discovery opens its UDP multicast socket on the Linux control device
returned by `iface.ResolveLinuxControl` (`resolveDiscoveryInterface`), which on
VPP is the linux-cp TAP in Ze's network namespace. A VPP restart recreates
that TAP with a new kernel ifindex without changing the logical interface name,
and publishes `appeared` and `up` rather than `down`.

`discoverOnInterface` therefore keeps its `iface.Subscribe` channel
(`subscribeDiscovery`) open for its entire lifetime rather than canceling it
after `waitForInterfaceEvents` resolves the interface the first time. On every
`appeared` or `up` event (ignoring `down`) and on its `ldpInterfaceRetry`
periodic check, it re-resolves the control device and compares its kernel
ifindex against the current socket's ifindex:

- If the ifindex is unchanged, or if resolving or opening the replacement fails
  (for example, before the recreated TAP is ready), the existing socket stays
  open until the next event or periodic check.
- If the kernel ifindex changed, `discoverOnInterface` opens the replacement
  multicast socket (`openDiscoverySocket`) and starts its `readDiscoveryLoop`
  goroutine before closing the old socket (`closeDiscoveryConn`) and joining the
  old reader. The old reader exits cleanly on `net.ErrClosed` without ending
  discovery.

Swapping the socket leaves `AdjacencyTable` and established TCP sessions
untouched: a Hello adjacency survives a restart shorter than its hold time and
ages out normally otherwise.

<!-- source: internal/plugins/ldp/register.go -- discoverOnInterface, waitForInterface, waitForInterfaceEvents, resolveDiscoveryInterface, openDiscoverySocket, closeDiscoveryConn, subscribeDiscovery, readDiscoveryLoop -->
<!-- test: internal/plugins/ldp/register_test.go TestDiscoveryRebindsOnMovedDevice -->

## Trap: the delivered config shape

`Tree.ToMap` and `BuildPluginConfigSections` deliver plugin config
**root-wrapped** (`{"ldp": {...}}`), with **numbers as strings** (`"5"`),
leaf-lists as **a scalar or an array** depending on element count, and YANG lists
as **maps keyed by the list key**. A parser that expects unwrapped, numeric or
array data produces an empty config. The engine then logs that no LSR ID is
configured and idles, with no error anywhere.

A unit test that builds the engine config struct directly cannot see this. Pin
the delivered shape in a parser test instead.

## Trap: a show proxy must forward, never re-dispatch

A builtin show handler that re-dispatches its own command string re-matches
itself and recurses until the stack overflows. Register the command with
`RPCRegistration.PluginCommand` and forward with `Dispatcher.ForwardToPlugin`.

<!-- source: internal/plugins/ldp/cmd_show.go -- the show ldp proxy registration -->

## Trap: an LDP-only config loads no iface backend

The iface component loads its backend from an `interface { }` block, and an
LDP-only config has none. LDP reads its interfaces through `iface.Resolve`
(Basic Discovery) and `iface.Addresses` (connected FECs), and both failed
"iface: no backend loaded" until each read called `iface.EnsureBackend` first.
Discovery then retried forever and sent no Hello. `EnsureBackend` loads the
build-time default backend and does nothing when one is already loaded, so an
explicit `interface { backend ... }` still wins. OSPF and IS-IS read their
interfaces the same way.

When a read still fails, the warning carries a `fix` attribute. If no backend
could be loaded, it names `interface { backend kernel; }`. Otherwise it names
`ip link show <interface>`, to check that the device exists.

<!-- source: internal/plugins/ldp/local.go -- ensureIfaceBackend, interfacePrefixes, ifaceReadFix -->
<!-- source: internal/plugins/ldp/register.go -- resolveDiscoveryInterface, waitForInterface -->

## Trap: the config schema is top-level

LDP configuration is a top-level `ldp { ... interfaces <name> }` block. A
`protocol { ldp { interface X } }` form was written into two functional tests and
the YANG never defined it.
