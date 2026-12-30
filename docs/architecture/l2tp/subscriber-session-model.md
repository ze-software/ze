# The unified subscriber session model

One shared session type, one event namespace and transport-generic handler
registries, used by both L2TP and PPPoE. Before it, three session models existed
side by side, PPPoE emitted no bus events, and authentication, pools, shaping,
accounting and change-of-authorization were wired to L2TP alone. PPPoE sessions
were invisible to downstream plugins and to the show commands.

<!-- source: internal/component/l2tp/subscriber/session.go -- Session, AccessType -->
<!-- source: internal/component/l2tp/subscriber/registry.go -- Registry, Add, Remove, All, ByAccessType, LookupByAcctSessionID -->
<!-- source: internal/component/l2tp/subscriber/handler_registry.go -- AuthPriority, RegisterAuthHandler, UnregisterAuthHandler, GetAuthHandler, RegisterPoolHandler, CounterSource, CounterCapture, RegisterCounterSource, GetCounterSource, DisconnectHandler, RegisterDisconnectHandler, GetDisconnectHandler -->
<!-- source: internal/component/l2tp/subscriber/events/events.go -- the subscriber event namespace, SessionCoSChange -->
<!-- source: internal/component/l2tp/subscriber_bridge.go -- subscriberBridge, onSessionUp, onSessionDown, onSessionIPAssigned -->

## Decisions

**A bridge subscribes to L2TP events and re-emits them as subscriber events.**
Modifying the L2TP reactor directly was rejected: the reactor is heavily tested
and the bridge is a clean seam.

**The internal registry map holds `*Session`, the public API returns copies.**
The session struct is 408 bytes, so range copies were flagged. Callers still get
value copies, so no caller can mutate registry state.

**L2TP handler registration delegates to the subscriber registry, and auth
handlers are ordered by `AuthPriority`.** The L2TP register functions wrap and
forward so L2TP plugins do not import the subscriber package. Authentication
handlers register under a typed `AuthPriority` where lower non-zero values win:
`AuthPriorityRemote` (50, used by `l2tp-auth-radius` while configured) always
takes precedence over `AuthPriorityLocal` (200, registered by `l2tp-auth-local`
in `init()`), regardless of registration or reload timing. Unregistering
`AuthPriorityRemote` immediately exposes `AuthPriorityLocal` without
snapshotting or restoring a prior closure, and `GetAuthHandler()` returns `nil`
when no priority slot is populated. `AuthPriorityUnspecified` (0) is rejected
with a `BUG` panic on registration.

**A registry both transports fill is keyed by access type.** The pool slot
holds one handler, and the last registration wins. The shaper has no slot: it
reads every session's rates from the subscriber session-up publication. A
registry that L2TP and PPPoE each fill for their own sessions cannot work that
way: link order would decide which transport's handler answers for both. The
accounting counter source (`RegisterCounterSource`, `GetCounterSource`) and
the Disconnect-Request teardown (`RegisterDisconnectHandler`,
`GetDisconnectHandler`) are therefore maps keyed by `subscriber.AccessType`.
A lookup for an access type that registered nothing answers false: the
caller treats that session's counters as unreadable, never as zero, and a
Disconnect-Request for it keeps the caller's own teardown route. PPPoE
registers both while its subsystem runs. Its Disconnect handler records Admin
Reset on the admission, stops PPP, and answers once the admission is closed:
`onSessionDown` publishes the session-down with that cause and
`handleSessionDown` sends the PADT. L2TP registers no Disconnect handler, and
the CoA listener keeps its own route for an L2TP session. A counter
source binds a `CounterCapture` for one session's network lifetime, whose
`Counters` gives the live reading and whose `TerminalCounters` gives the
sample PPP took when that network ended. An empty access type at registration
is a Ze defect and panics with `BUG`.
<!-- source: internal/component/l2tp/pppoe/subscriber_end.go -- disconnectSubscriber, endAdmission, armRADIUSTimers -->

**PPPoE runs the L2TP reactor's Session-Timeout and Idle-Timeout timers.**
`onSessionUp` arms them once, at the session's first activation, through
`l2tp.StartSubscriberTimeouts`. It runs the same `expireSessionTimeout` the
L2TP reactor's `runSessionTimeout` runs, and the same `watchIdleTimeout` its
`runIdleTimeout` runs, reading receive bytes through the session's data-plane
handle (`SessionControl.Counters`) so both kernel units and VPP interfaces report
counters without sysfs name lookups. On expiry a timer ends the session by the
same route as a Disconnect-Request, with cause Session-Timeout or Idle-Timeout.
`withdrawSubscriber` stops both with the subscriber session and clears the
warning the idle timer raised for a counter it could not read. A timer stopped
before it fired ends nothing, and the next activation arms its own.
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- Subsystem.onSessionUp -->
<!-- source: internal/component/l2tp/subscriber_timeout.go -- StartSubscriberTimeouts, SubscriberTimeouts, expireSessionTimeout -->
<!-- source: internal/component/l2tp/session_timeout.go -- watchIdleTimeout -->

**The subscriber namespace carries CoS changes.** `subevents.SessionCoSChange`
names the session by its canonical subscriber ID, with the access interface
and the profile name, and carries no L2TP birth or numeric labels, so the CoS
owner can read a CoA's profile change for a session of either transport.

**Prefix handlers stay L2TP-scoped.** The prefix request and result types carry
a tunnel-id and session-id tuple that is specific to L2TP. Generalization waits
until PPPoE needs DHCPv6 prefix delegation: until then a PPPoE session carries
no prefix binding, and its DHCPv6 server answers every Solicit NoPrefixAvail.

**`DefaultRegistry` is a package-level singleton.** L2TP and PPPoE both write to
it and the show commands need one query point.

**A lifecycle consumer subscribes to the subscriber topic alone, never to both
topics.** The address pool was the first to move. It reads
`subevents.SessionDown` and no longer reads `l2tpevents.SessionDown`, because
the bridge re-emits every L2TP teardown onto the subscriber topic. Holding both
subscriptions would deliver each L2TP teardown twice. The two emitters cannot
disagree about whether the bridge exists: `Subsystem.Start` gives the reactor
and the bridge the same event bus, and builds neither when that bus is nil.

**`Session.PPPKey` names a transport-local PPP driver pair.** L2TP uses its
tunnel and session IDs; PPPoE uses its access interface and session IDs.
Those pairs can be equal across transports. They remain display fields.
Shared authorization and pool ownership use the existing canonical
`Session.ID`, carried unchanged through PPP requests and cleanup events.
The shared PPP driver admits by that opaque ID and binds an exact worker to
the transport's validated `SessionAttempt`; it never reconstructs the ID
from numeric coordinates.
<!-- source: internal/component/l2tp/subscriber/session.go -- PPPKey -->

An ID that arrives across a process boundary, such as the hidden CoS
transaction command's `subscriber-id`, is admitted by `subscriber.ParseID`
only in a form a transport issues: the text of an L2TP session's packed
Birth, or a PPPoE ID that `subscriber.SessionID` rebuilds octet for octet from
its access ifindex and session ID. It answers the access type the ID names. A
numeric `l2tp-<tunnel>-<session>` spelling, a zero Birth, a leading zero and
any other namespace are refused, because no transport issues them.
<!-- source: internal/component/l2tp/subscriber/id.go -- SessionID, ParseID -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle, onSessionDown -->
<!-- source: internal/component/l2tp/session_metadata.go -- StoreSessionMetadata -->

When a transport supplies an L2TP birth in `StartSession`, PPP caches it with
the original canonical subscriber ID. Its lifecycle emitters copy both cached
values with the exact admitted `Control`. Admission refusal preserves the
incoming birth, ID and `Attempt`. A zero birth remains absent, including for
PPPoE. PPP copies the caller's metadata without parsing the ID or rebuilding it
from numeric labels.
<!-- source: internal/component/l2tp/ppp/manager.go -- spawnSession, sendRejection -->
<!-- source: internal/component/l2tp/ppp/events.go -- bindEventControl -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- sendIPAssigned -->

Both NAS authentication drains require the ID before provider lookup, realm
selection or pending-authorization changes. A missing ID receives a refusal
without a subscriber result event. Valid opaque IDs pass unchanged to the
provider and its result event. Pool drains apply the same guard before
invoking the allocator. The L2TP pool drain also validates the ID before
resolving its current provider.
<!-- source: internal/component/l2tp/drain.go -- startAuthDrain, startPoolDrain -->
<!-- source: internal/component/l2tp/pppoe/drain.go -- startPPPoEAuthDrain, startPPPoEPoolDrain -->

The PPPoE drains and realm relay retain the complete original auth or address
request for every answer. Its private wait capability expires when that
decision ends, so a delayed answer cannot satisfy a replacement wait on the
same worker. The realm handoff also retains the exact attempt for transport
teardown after PPP releases the channel to its L2TP bridge.
<!-- source: internal/component/l2tp/pppoe/realm_relay.go -- realmHandoff, endRelayedSession -->

## Packed L2TP identity value

`subscriberid.L2TPBirth` is a comparable 128-bit value in the dependency-free
`internal/core/subscriberid` package. Its private words keep an accepted value
immutable. `NewL2TPBirth` draws sixteen cryptographic bytes and refuses an
all-zero draw; no tunnel number, listener index or shared registry contributes
to that value. Zero is absent, rather than an admitted subscriber.

The external representation is `l2tp-` followed by exactly 32 lowercase
hexadecimal digits. Parsing rejects a zero value or a noncanonical spelling.
Text decoding changes its receiver only after the entire input is accepted.
Internal equality and map keys use the packed value; text conversion belongs
at the wire or human boundary. Possessing the value grants no authority to
admit, mutate or clean up a session.

The optional `Session.L2TPBirth` field uses the JSON key `l2tp-birth`. An absent
value is omitted, so a PPPoE snapshot still serializes with its complete access
index and session ID. A populated value round-trips without changing the
packed identity or the snapshot's existing canonical ID and numeric labels.
<!-- source: internal/core/subscriberid/l2tp_birth.go -- L2TPBirth, NewL2TPBirth, ParseL2TPBirth, IsValid, IsZero, MarshalText, UnmarshalText -->

The three actual call admissions mint this value before inserting an
`L2TPSession` in its tunnel: incoming ICRQ, incoming OCRQ and local call
origination. An invalid entropy result refuses the call before publication
and raises an internal-defect doctor warning. A later successful mint clears
that transient warning. Wire SID allocation remains a separate operation.
<!-- source: internal/component/l2tp/session_birth.go -- newSessionBirth -->
<!-- source: internal/component/l2tp/session_fsm.go -- handleICRQ, handleOCRQ -->
<!-- source: internal/component/l2tp/session_initiator.go -- newInitiatorSession -->

Those constructors also cache the canonical subscriber ID before publication.
`Birth` and `SubscriberID` remain unchanged through PPP and network restarts.
The kernel handoff supplies both to the original PPP attempt. Its lifecycle
consumers check both facts beside the exact admitted Control or refused
Attempt; reusable wire labels cannot supply a missing identity.
A PPP event those checks refuse, such as a late event of an ended session
whose IDs a replacement drew again, changes nothing and publishes nothing. It
logs one debug line naming the event, its tunnel and session IDs and the check
it failed: this is expected churn, not an operator problem.
The session and idle timers end their session through the same captured
teardown, which requires the original row and the timer's own uncanceled
context, so a timer of an ended session cannot end its replacement.
<!-- source: internal/component/l2tp/session.go -- Birth, SubscriberID, matchesPPPIdentity -->
<!-- source: internal/component/l2tp/session_fsm.go -- handleICRQ, handleOCRQ -->
<!-- source: internal/component/l2tp/session_initiator.go -- newInitiatorSession -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleKernelSuccess, pppSessionLocked, handlePPPEvent, refusePPPEvent -->
<!-- source: internal/component/l2tp/teardown.go -- teardownCapturedSession -->

The actor captures framed-route metadata under its row lock using that cached
ID. Its ordered assignment notification carries an independent route slice;
the route observer copies it into a record keyed by the complete Birth.
Address changes, withdrawal and replay use that same record. The observer
does not rebuild a metadata key from the Birth or wire labels.
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleSessionIPAssigned -->
<!-- source: internal/component/l2tp/route_observer.go -- assign, withdraw, reemitAll -->

The subscriber bridge and profile readers preserve the supplied ID when
loading authorization metadata. Session and LCP teardown clear only that ID.
Prefix allocation and release also require the caller's original ID; tunnel
and session numbers remain diagnostic labels on the request. The L2TP reactor
binds the registered prefix handler and releaser to that ID when it hands the
session to PPP (`BindPrefixDelegation`, `ppp.StartSession.PrefixDelegation`),
because `ppp` is a leaf that imports no pool. A DHCPv6 Release returns the
prefix through that binding at once, and the pool's session-down release then
finds no record under the ID, so nothing is freed twice.
<!-- source: internal/component/l2tp/handler_registry.go -- BindPrefixDelegation -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- PrefixDelegation -->
<!-- source: internal/component/l2tp/ppp/start_session.go -- PrefixDelegation -->
<!-- source: internal/component/l2tp/subscriber_bridge.go -- onSessionUp, onSessionDown, onSessionIPAssigned -->
<!-- source: internal/component/l2tp/session.go -- removeSession -->
<!-- source: internal/component/l2tp/session_timeout.go -- startSessionTimeouts -->
<!-- source: internal/component/l2tp/handler.go -- PrefixRequest, PrefixReleaser -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handlePrefix, releasePrefixBySubscriberID -->

`CaptureSession` resolves a readable selector while all selected reactor row
locks are held in subsystem order. A second match is an ambiguity refusal.
The returned private capture retains the original reactor, tunnel, row, bound
listener and Birth. Its snapshot and history methods refuse once that exact
row is gone, including when a replacement has the same numeric IDs. A counter
read also retains and rechecks its original PPP attempt, control and network
lifetime around the native read.
<!-- source: internal/component/l2tp/session_capture.go -- CaptureSession, currentLocked, Snapshot, FSMHistory, Counters -->

The clear-session command parses an optional canonical `expected-id` once into
the typed Birth filter, then uses the captured original for audit and teardown.
The CLI list and detail renderer exposes that reference as `birth` only when
the original snapshot carries a valid Birth; a zero value omits the field.
Audit retains the observer and hidden native generation selected from that
original reactor and rechecks its row
under the reactor lock. A retry of an already removed original records no new
audit event and can still finish its retained cleanup. It never records against
a replacement by looking its SID up again.
<!-- source: internal/component/l2tp/session_capture_audit.go -- RecordDisconnect -->

A selection by subscriber attribute has one walk and one capture, shared by
the RADIUS CoA and Disconnect listener and the operator's `clear l2tp session
user` and `clear l2tp session address`. `MatchSessions` answers every snapshot
row a predicate accepts, and `CaptureMatchedSession` captures a matched row by
its session ID, tunnel, listener and Birth together, refusing a row with no
valid Birth rather than looking its SID up. Neither caller acts on several
matches: the listener answers Error-Cause 508, and the clear refuses and lists
one qualified clear by ID for each.
<!-- source: internal/component/l2tp/session_match.go -- MatchSessions, CaptureMatchedSession -->

Observer history uses the complete Birth. A captured history read checks its
original row and reads only that original observer; it does not look the SID
up again. Aggregate CQM queries remain on the subsystem, while single-session
history reads stay bound to the captured original. Closed observers preserve
their readonly snapshots while rejecting
copied callbacks. The bounded CQM disconnect entry is separate from command
audit and is not a durable action receipt.
<!-- source: internal/component/l2tp/session_capture.go -- CaptureSession, SessionEvents -->
<!-- source: internal/component/l2tp/observer.go -- SessionEvents, Stop -->
<!-- source: internal/component/l2tp/cmd/session_teardown.go -- parseSessionTeardownRequest, resolveSelector -->
<!-- source: internal/component/l2tp/cmd/l2tp.go -- sessionJSON -->

The capture's teardown contract requires the original physical owner to
confirm release before success. Logical removal, session-down publication and
a queued numeric kernel deletion do not establish that result. A pending
physical release remains an explicit refusal.

Session removal revokes queued native setup before releasing the row. Both
queued cleanup and the worker's resource object retain that original row;
reusable tunnel/session numbers locate resources but cannot authorize their
deletion. The worker reserves an occupied pair until its original delete and
descriptor outcomes are confirmed. Each distinct descriptor, including zero,
is consumed once before Close. A failed raw Close retains uncertainty and is
never retried by its recyclable number. An unconfirmed native delete retains
its original owner for an exact retry.
<!-- source: internal/component/l2tp/session.go -- removeSession -->
<!-- source: internal/component/l2tp/kernel_linux.go -- setupSession, teardownSession, teardownSessionFDsLocked, deleteTunnelLocked -->

The captured teardown removes the original row once, then checks that row's
native receipt and original PPP attempt. It attempts native cleanup before
queueing any still-needed copy of that original teardown. When its admitted
PPP worker is already closing the owner, it waits for that exact worker's
retirement within the command context, then requires confirmed physical release
and no recorded cleanup error. Cancellation returns promptly without certifying
release. A constructor or native operation whose completion remains unconfirmed
returns an explicit pending result. A failed cleanup retains its original row outside
the active SID map, allowing a Birth-qualified retry without selecting a
replacement. Stopped reactors with unresolved owners remain attached to the
subsystem; a new Start refuses until their exact cleanup is confirmed. Their
kernel backend stays owned until those retained consumers release it.
<!-- source: internal/component/l2tp/session_capture.go -- Teardown -->
<!-- source: internal/component/l2tp/session_retirement.go -- cleanupCapturedOriginal, retainStoppedReactorsLocked, cleanupRetiredReactorsLocked -->

A retained row keeps the admission slot it held while live, as the PPP cleanup
contract requires: the caller retains its slot until the cleanup is confirmed
as released with no error. Removal takes the slot on the tunnel's
`retainedCleanups` count, and the prune that drops a confirmed row gives it
back. Every admission (an ICRQ, an OCRQ, a local call) counts live sessions
plus that count against max-sessions, which reads as the 16-bit session ID
space when it is 0. At the limit it prunes first, so a slot whose cleanup was
just confirmed frees at once, and the admission walks no retained row
otherwise. A refusal for held slots answers CDN Result Code 4, like any
max-sessions refusal, and logs and raises a `doctor-ppp-cleanup` warning that
names the held slots and `show warnings`, where the cleanup failures holding
them are listed. A tunnel that is itself discarded keeps one max-tunnels slot
while its rows remain, so an SCCRQ or a dial is refused the same way. The
retained rows of a reactor therefore never exceed max-tunnels times
max-sessions, however fast a LAC churns sessions or tunnels.
<!-- source: internal/component/l2tp/session.go -- sessionSlotsFull, removeSession -->
<!-- source: internal/component/l2tp/session_retirement.go -- retainRemovedSessions, pruneRetiredSessionsLocked, markTunnelDiscardedLocked, tunnelSlotsFullLocked -->

Before channel/unit descriptors leave the kernel worker, the original row
retains its PPP construction receipt. Removal during construction therefore
remains pending even though no PPP attempt exists yet. A constructor refusal
distinguishes its primary error from an unconfirmed rollback Close; the latter
keeps the original cleanup root. An owner returned after removal remains with
that same receipt until its unused Close is confirmed. A failed raw Close is
retained as uncertainty rather than retried through a recycled descriptor.
<!-- source: internal/component/l2tp/ppp_construction.go -- pppConstruction -->
<!-- source: internal/component/l2tp/ppp/kernel/session.go -- newSession -->

When a constructed owner never reaches the PPP driver's input channel, the
transport records that exact unused owner's actual Close result on its
canceled attempt. A confirmed Close finishes the unused handoff; a failure
finishes its observation while preserving the error and original owner.
Recording this result cannot rewrite an attempt the driver already claimed.
Cleanup reads the row's immutable attempt under the reactor lock before
calling the owner outside that lock, then rechecks the original row's receipts.
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleKernelSuccess, closeUntransferredPPPAttempt -->
<!-- source: internal/component/l2tp/ppp/session_control.go -- RecordUntransferredClose -->

PPPoE session admission belongs to the prepared access. Its required
`AccessOwner.Open` supplies the original provider's session factory. Kernel
preparation owns one independent kernel backend shared by that access's
sessions. VPP admission borrows the exact original preparation and its captured
API connection generation. The caller MUST stop admission and join all dependent
sessions. It MUST then close the access.
<!-- source: internal/component/l2tp/pppoe/dataplane/access.go -- AccessOwner, preparedAccess.Open -->
<!-- source: internal/component/l2tp/pppoe/dataplane/kernel/prepare.go -- Prepare, kernelAccessOwner -->
<!-- source: internal/component/l2tp/pppoe/dataplane/vpp/prepare.go -- accessPreparationLease.Open, accessPreparation.borrow -->

## Session rate policy contract

The rate policy boundary distinguishes two sealed variants. A local policy
borrows the created session's rate controller; a remote policy carries only
its declared command owner. The remote variant does not pretend to provide a
local controller. Both declare an operational request command using the same
command grammar. A missing declaration is an error, never a request to choose
the kernel implementation.
<!-- source: internal/component/l2tp/subscriber/rate_policy.go -- RatePolicy, LocalRatePolicy, RemoteRatePolicy, NewRateOwnerCommand -->

The local controller receives a complete, immutable pair of positive rates.
The policy changes neither native units nor burst sizes. It preserves a
prepared transaction returned with an error, so the caller can compensate it.
That caller must finish installation before it acknowledges assignment and
allows forwarding. The session handle remains the sole cleanup owner: the
borrowed policy has no independent close operation.
<!-- source: internal/component/l2tp/subscriber/rate_policy.go -- Rates, LocalRatePolicy, RateController, RateTransaction -->

`subscriber.Session.RateOwner` carries the declared owner command string into
the shared registry (`request l2tp shaper rate` for kernel sessions,
`request pppoe rate` for VPP sessions). `l2tp-shaper` checks `RateOwner` in
`onSessionUp` and skips sessions whose declared owner differs from its own
command, preventing VPP PPPoE sessions from hitting the Linux TC path. During a
RADIUS CoA rate change, `authradius` `confirmCoA` reconstructs a
`RateOwnerCommand` from non-empty `Session.RateOwner` (defaulting empty to
`request l2tp shaper rate`) and runs `prepare`, `apply`, `commit`, and
`rollback` against that declared owner, with `request pppoe rate` authorized in
`authRadiusSends`.
<!-- source: internal/component/l2tp/subscriber/session.go -- Session.RateOwner -->
<!-- source: internal/component/l2tp/plugins/shaper/shaper.go -- shaperPlugin.onSessionUp -->
<!-- source: internal/component/l2tp/plugins/authradius/coa_transaction.go -- confirmCoA, rateOwnerCommand -->
<!-- source: internal/component/l2tp/plugins/authradius/register.go -- authRadiusSends -->

## Subscriber transmit limit

### Owner requirement, 2026-11-04

> The auth policy holds, but the MRU control doesn't do its job, so I wouldn't treat this spec as closed. With a 1492 limit, Ze can still transmit above it. All of this still needs a fix; I changed nothing and no rows are filed.

> Fix for 1 and 2: limit the transmit MTU to the session's mru

The second excerpt is the intact opening of the owner's final paragraph;
the remainder arrived with truncated words and is not reconstructed here.

### Design derived from the requirement

Each admitted L2TP or PPPoE session retains its transmit cap through normal
LCP, accepted proxy LCP and later renegotiation. The effective transmit limit
is the smaller of the peer's negotiated receive MRU and the session cap. An
omitted peer MRU means the PPP default of 1500; a larger valid proxy MRU
remains admissible without raising the installed interface MTU above the cap.
The peer's raw negotiated MRU remains distinct from this effective limit.
<!-- source: internal/component/l2tp/ppp/session_run.go -- transmitMRU, afterLCPOpen -->
<!-- source: internal/component/l2tp/ppp/auth.go -- acceptProxyPolicy -->

The same limit bounds userspace PPP replies. Complete configuration options
and mandatory authentication fields are preserved; a reply that cannot fit
fails the attempt before an unsent response can advance negotiation. The
receive buffer and kernel receive MRU retain the full 1500-octet capacity.
<!-- source: internal/component/l2tp/ppp/session_run.go -- writeFrame, sendConfigureAck, sendConfigureNakOrReject, afterLCPOpen -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- sendNCPConfigureAck, sendNCPConfigureNakOrReject -->
<!-- source: internal/component/l2tp/ppp/mschapv2.go -- fitMSCHAPv2FailureMessage -->

## Consequences worth knowing

- A new access type such as IPoE follows the same three steps: populate the
  default registry, emit subscriber events, register the authentication and pool
  handlers.
- Change-of-authorization can match a session by accounting session id across
  access types.
- Bare `show subscriber` is the single view over every session type. The
  access-type commands remain for transport-level detail.
- One word after `show subscriber` is the value of `| limit id`:
  `show subscriber l2tp-<hex>` runs as `show subscriber | limit id l2tp-<hex>`.
  An ID the registry does not hold is refused, and the refusal names the IDs it
  holds. The retired `show subscriber id <id> detail` is refused with its pipe
  form as the fix.
- `show subscriber | limit id <id> | extensive` prints the registry's per-family fields:
  `ipv4`, `dns-primary` and `dns-secondary` for IPCP, `ipv6-interface-id`
  (16 uppercase hex digits) for IPv6CP. Each family's fields leave the entry
  when its NCP closes while the session stays up (`subevents.ClearReleasedFamily`,
  called by both transports before they publish `subscriber/session-ip-released`)
  and return when the NCP opens again. `show l2tp session` does not read the
  registry: its `assigned-addr` is the L2TP session's own IPv4 address, which
  the reactor clears on an IPv4 release (`handleSessionIPReleased`).
- A family release is not a session-down. `ppp.EventSessionIPReleased`
  follows a successful per-family withdrawal (TLD, `publishNCPRelease`), and
  only for a family whose assignment this LCP lifetime published and has not
  released: an IPv6CP that opened with no negotiated peer interface identifier
  published nothing, so its close publishes no release either; the
  L2TP reactor carries it as `(l2tp, session-ip-released)`, the PPPoE
  subsystem as `(subscriber, session-ip-released)`. The route observer removes
  that family's routes and keeps the record, its instance and its network
  lifetime, so the reinstall re-adds them; RADIUS accounting stops reporting a
  released IPv4 address as Framed-IP-Address.

<!-- source: internal/component/l2tp/subscriber/cmd/subscriber.go -- subscriber CLI handlers, registerSubscriberSelector, heldIDsWhy -->
<!-- source: internal/component/l2tp/subscriber/metrics.go -- session telemetry -->
<!-- source: internal/component/l2tp/subscriber/service.go -- service locator -->

## The order of one L2TP session's notifications

`tunnelsMu` orders every change of an L2TP session's state. A path that changes
a session and has a notification to deliver takes the tunnel's next order
ticket while it still holds `tunnelsMu`. The notification is an L2TP
`session-ip-assigned`, `session-up` or `session-down` event. After the path
releases the lock, it waits for earlier tickets on that tunnel, delivers the
event synchronously, then finishes its own ticket. The bridge republishes
assignment and down events to subscriber readers within the same delivery.
Every reader, including the route observer, receives these notifications in
the order its state changed, whichever goroutines changed it: the reactor, an
operator command, a timeout or a CoA Disconnect. The sequence belongs to the
tunnel, because a tunnel reuses its session IDs. Notifications of different
tunnels do not wait for each other.

No lock is held while a reader runs. A slow reader delays only the later
notifications of its own tunnel, and the goroutine that carries them. When the
waiting goroutine is the reactor's own, packet processing waits with it, as it
does whenever the reactor publishes to a slow reader
(`plan/journal/slow-reader-stalls-a-shared-goroutine.md`), so no reader waits
for a remote server inside a delivery.

RADIUS accounting answers a session-down without waiting for its server or
for PPP. The callback records the session's elapsed time and the instant
service ended, and hands the Stop to the session's own accounting task. That
one task sends the session's Start, its Interim-Updates and then its Stop, so
the Stop leaves only after every earlier record was acknowledged or given up,
each record bounded at 10 seconds. Before the Stop, the task waits up to the
same 10 seconds for the network's terminal counters (see "Accounting counters
come from the original unit" below). A session keeps the accounting
server and NAS identity it started under: a reload moves new sessions to the
new configuration, and the replaced client closes once the last session that
started under it has sent its Stop. Shutdown and the removal of RADIUS
configuration hand every live session an Administrative Reboot Stop and wait,
within one shared 10-second bound, for every owed Stop; at the bound they close
the clients still waiting, and each abandoned Stop is logged with its
Acct-Session-Id.

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- onSessionDown, runAccounting, acctEndpoint, stopDetached -->

<!-- source: internal/component/l2tp/session.go -- sessionNoticeOrder, sessionNoticeTicket, issueNoticeTicket, awaitTurn, deliver -->

| Notification | Ticket taken by | Delivered by | What runs after the delivery returned |
|--------------|-----------------|--------------|----------------------------------------|
| Session-down of a removed session | `drainPendingTeardowns`, once for the batch it returns, stamped on each down | `deliverSessionDowns`, one batch per turn | Outbound CDN or StopCCN, kernel teardown |
| Session-down that ends a network lifetime (LCP down in the network phase of a session not yet established, or LCP leaving Opened for termination, the no-NCP close of a renegotiation included) | `handleLCPDown` | `notifyNetworkLifetimeDown` | `ClearSessionMetadata`, then PPP's acknowledgement |
| IP assigned | `handleSessionIPAssigned` | the same, through the subscriber bridge to the route observer | PPP's acknowledgement, which enables forwarding |
| IP released (one family's NCP left Opened) | `handleSessionIPReleased` | the same, through the subscriber bridge to the route observer and to RADIUS accounting | Nothing: PPP withdrew the family from pppN before it published the release |
| Session up | `handleSessionUp` | the same | The RADIUS session and idle timeouts |

An established session's LCP renegotiation adds no row. PPP sends it no
`EventLCPDown`, so `handleLCPDown`, `notifyNetworkLifetimeDown` and
`ClearSessionMetadata` do not run for it. Its renegotiated NCPs publish each
family's release and assignment through the two rows above, on the same
network lifetime and in ticket order, as an Opened NCP renegotiation does,
each assignment acknowledged before forwarding resumes, and PPP then sends
`EventSessionParamsChanged`
instead of a second session-up. That is a PPP driver event for the transport
alone: `handleSessionParamsChanged` records the renegotiated pppN MTU on the
session, takes no ticket and publishes nothing, and the RADIUS timers that
session-up armed keep running toward their first deadline, because
`startSessionTimeouts` arms each timer once per network lifetime. The PPPoE
subsystem's `onSessionParamsChanged` publishes nothing either: its session
record holds no LCP parameter.

<!-- source: internal/component/l2tp/session.go -- removeSession, drainPendingTeardowns -->
<!-- source: internal/component/l2tp/teardown.go -- deliverSessionDowns, notifySessionDowns -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleLCPDown, notifyNetworkLifetimeDown, handleSessionIPAssigned, handleSessionIPReleased, handleSessionUp, handleSessionParamsChanged -->
<!-- source: internal/component/l2tp/session_timeout.go -- startSessionTimeouts -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- handlePPPEvent, onSessionParamsChanged -->

Inside a batch's turn, `notifySessionDowns` publishes one event per removed
session. The route observer withdraws the record for that original Birth and
network lifetime if it received an assignment. A session removed before it
was established gets its session-down, and it has no route record to
withdraw. A session removed after an LCP-down ended its network lifetime,
with LCP not opened since, gets its `(l2tp, session-down)` too, marked
`network-withdrawn`; the bridge re-publishes that one to subscriber readers
only when its registry still holds the subscriber. This holds on
every removal path: operator, CoA, timeout, PPP, kernel error, a peer StopCCN
or CDN, a dead peer, retention reaping and a lost tie breaker.

<!-- source: internal/component/l2tp/session.go -- sessionDown, removeSession -->
<!-- source: internal/component/l2tp/teardown.go -- notifySessionDowns -->

Every ticket is finished on every exit of the path that took it, a contained
panic included. A path takes its ticket as its last step under `tunnelsMu` and
delivers it as its first step after the unlock, so nothing that can panic runs
between the two. `handle`, the control task's panic boundary, drains before
other locked work, so it defers the delivery before it takes `tunnelsMu`. The
deferred call runs after the deferred unlock and before
`clearTunnelAfterPanic` tears the tunnel down, so the teardown's own ticket
never waits behind one the panic left open. A reader that panics still
finishes its ticket, because `sessionNoticeTicket.deliver` defers the finish.

A path that also changes the tunnel's own state, a packet in `handle` or a
timeout in `handleTick`, delivers its session downs before it emits
`tunnel-up` or `tunnel-down`. A tunnel-event reader runs on the reactor
goroutine, and it may end a session through the reactor: that teardown takes
a ticket of its own, which would wait for ever behind one the path still held
undelivered. So when the reader runs, no ticket of the path is open, and the
reader's own session down is published after the downs the path owed.

<!-- source: internal/component/l2tp/reactor.go -- handle, handleTick -->
<!-- source: internal/component/l2tp/panic_guard.go -- clearTunnelAfterPanic -->

**The reader contract.** An in-process reader runs on the publishing
goroutine. It must not cause a publication for the same tunnel from inside its
handler, by publishing an L2TP session event or by calling the reactor:
that publication would wait behind the ticket its own caller holds, and the
tunnel's notifications would stop. The contract is written on the events
package.

<!-- source: internal/component/l2tp/events/events.go -- the reader contract in the package doc -->

## Traps this code exists to avoid

**Registry insertion must precede the event emit.** The PPPoE event consumer
first handled only session-down. Expanding it to session-up and IP-assigned
required that ordering, or a subscriber to the event does not see the session.

PPP reports each negotiated address before the final session-up event. The
registry keeps that state as `configuring`; session-up preserves the addresses
and marks the subscriber `active`.

**A session keeps its first activation time.** `ActivatedAt` is stamped once,
when a session first becomes `active`, and `show subscriber` counts its
duration from it. Both transports stamp it only for a session that was not
already active, and `Registry.Add` keeps an entry's stored non-zero
`ActivatedAt` whatever the copy it is given carries, so a repeated session-up,
a renegotiation or a copy read before activation cannot restart it. A session
that ended is removed, so a later session under the same ID starts its own.
<!-- source: internal/component/l2tp/subscriber/registry.go -- Add -->
<!-- source: internal/component/l2tp/subscriber_bridge.go -- onSessionUp -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- onSessionUp -->

Both transports MUST acknowledge each IP-assigned event after synchronous
address publication completes, including its lifecycle callbacks. PPP waits for
that acknowledgment before NCP succeeds and before it enables forwarding.
Rejected assignments and missing sessions are also acknowledged, so the producer
does not remain blocked after the consumer returns.

An initial L2TP authentication request offers one local accounting approval
claim before Accept. A claimant MUST reserve its existing finite accounting
capacity before accepting and retain that capability in the same task. Its
assignment callback MUST match both the prepared Birth and network lifetime,
queue the immutable original header, then approve that exact binding. It MUST
return without a RADIUS exchange. The capability never crosses the EventBus.
<!-- source: internal/component/l2tp/ppp/auth_admission.go -- ClaimAccountingAssignment, AuthAssignmentApproval.Approve -->

When a claim exists, PPP requires both its local approval and the transport
ACK before completing the original assignment or enabling forwarding. The
existing IP timeout bounds that transfer from before publication; ready
signals cannot override the final deadline or original cancellation. Without
a claim, the existing ACK path is unchanged. PPPoE and authentication within an
existing network do not acquire another initial L2TP accounting claim.
<!-- source: internal/component/l2tp/ppp/ncp.go -- sendIPAssigned -->
<!-- source: internal/component/l2tp/ppp/auth_admission.go -- beginAuthAdmission, authAdmissionBinding.finish -->

The readonly admission receipt survives retirement of the original answer
wait after Accept. It exposes a copied prepared binding before publication,
then resolves only the same original assignment or its abort. Its caller MUST
wait off the publication callback and retain unresolved custody after a caller
deadline; another wait on the same receipt remains useful. The receipt grants
no answer, native-operation or cleanup authority.
<!-- source: internal/component/l2tp/ppp/auth_admission.go -- AccountingAdmission, AuthAdmissionReceipt.PreparedAssignment, AuthAdmissionReceipt.Assignment -->

PPP records the request username only when the authentication handler accepts
the request. Each IP-assigned event carries that accepted username to the
transport, which publishes it in the subscriber registry and lifecycle events.
Both transports use it for subscriber routes. L2TP also uses it for
accounting. A rejected request
cannot replace the accepted username. A PPPoE session a realm relay takes
never reaches the handler: the drain hands it to the L2TP call, PPP records
no username, and the session is released to the LNS without an
authentication reply (`docs/guide/l2tp.md`, "Relay by realm").

While a decision is pending, PPP keeps serving the link: it answers LCP
Echo-Request, drops a retransmitted CHAP Response or PAP
Authenticate-Request (the decision answers it), and ends the wait on an LCP
Terminate-Request or a renegotiation. A realm relay's decision can take a
dial and an ICRQ, ICRP and ICCN round trip, so the keepalive matters there.

Explicit no-auth admission has an empty username. L2TP retains a proxy identity
supplied for the current transport until PPP supplies an accepted username.
LCP-down clears the accepted username and the transport's network-lifetime
identity, so replacement admission cannot reuse the previous subscriber. That
holds for a session not yet established and for a renegotiation that ends the
session. An established session's renegotiation sends no LCP-down: it keeps
the accepted username, the assigned admission binding and the network
lifetime, and runs no replacement authentication, because Ze's renegotiated
Configure-Request names no Authentication-Protocol; under `reauth-interval`
it names the admitted one and the round that follows is periodic, keeping the
admitted profile, and a round accepted for another User-Name ends the session
(`renegotiatedAuthMethod`, `acceptAuthDecision`).
<!-- source: internal/component/l2tp/ppp/auth.go -- renegotiatedAuthMethod, authPhaseOwed, acceptAuthDecision -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- renegotiateNCP -->

<!-- source: internal/component/l2tp/ppp/auth.go -- awaitAuthDecision, serveFrameAwaitingDecision -->
<!-- source: internal/component/l2tp/pppoe/realm_relay.go -- realmRelay.decide -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- onNCPOpened, resetNCP -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleSessionIPAssigned, handleLCPDown -->

LCP-down ends the network lifetime without ending the transport. Each
transport's route observer withdraws that lifetime's routes before the
transport acknowledges LCP-down. Both transports also release the old
allocation and authorization state before acknowledgment. PPP waits for it
before it can start replacement authentication. Session-down remains
responsible for the L2TP CDN or PPPoE PADT. Both transports publish one
subscriber session-down per ended network lifetime: a session that ends after
its LCP-down already published one, with LCP not opened since, publishes no
second, because PPP requests an address only with LCP Opened and the registry
no longer holds the subscriber. Once LCP opens again, the session's end
publishes its session-down, so the pool releases what the replacement
lifetime requested. PPPoE keeps the mark on its session row
(`onSessionDown`, `reopenNetwork`). The L2TP reactor keeps it on the session
(`handleLCPDown` sets it under `tunnelsMu` with the ticket it takes,
`handleLCPUp` clears it), and `removeSession` copies it onto the removal's
down: that removal still publishes its `(l2tp, session-down)`, which carries
`network-withdrawn`, for the transport's own readers, and the subscriber
bridge does not re-publish it when its registry holds no subscriber. An established session's LCP
renegotiation is not an LCP-down: it keeps its allocation, authorization,
Framed-Route profile, timers and active accounting session. Only its NCPs
restart: each family's address and routes leave pppN with its release and
return when the family reopens on the kept addresses through an acknowledged
assignment.
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- onSessionDown, handlePPPEvent -->
<!-- source: internal/component/l2tp/pppoe/admission_control.go -- recordNetworkWithdrawn, reopenNetwork, networkWithdrawnOf -->
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleLCPDown, handleLCPUp -->
<!-- source: internal/component/l2tp/session.go -- removeSession, sessionDown -->
<!-- source: internal/component/l2tp/events/events.go -- SessionDownPayload -->
<!-- source: internal/component/l2tp/subscriber_bridge.go -- onSessionDown -->

L2TP and PPPoE each subscribe to the shared assignment and down events before
admitting clients. Each observer accepts its own access type and keeps a
record by subscriber ID and network lifetime. It emits under its own source,
`l2tp` or `pppoe`, and uses the same contribution token for add, replay and
withdrawal. When the transport stops, its observer withdraws any contributions
still retained. PPPoE holds the session ID until its terminal subscribers
return, so a new worker cannot request an address from the old reservation.
PPPoE copies the framed routes from the exact accepted
authentication request into the assignment event. The L2TP actor captures
its framed routes before releasing its lock and publishes its assignment and
down notices in ticket order.

<!-- source: internal/component/l2tp/route_observer.go -- StartSubscriberRouteObserver, assign, withdraw, reemitAll -->
<!-- source: internal/component/l2tp/pppoe/admission_control.go -- publishPPPTerminal -->
<!-- source: internal/component/l2tp/subscriber_bridge.go -- L2TP subscriber event bridge -->
<!-- source: internal/component/l2tp/ppp/request.go -- StageFramedRoutes -->

Announcing a framed route does not forward its traffic, so the PPP session
also installs each IPv4 framed route through its own `SessionHandle`, the
per-session data plane that already carries the peer address and the
DHCPv6-PD route. Both transports stage the accepted profile on the original
authentication request (`StageFramedRoutes`), and the session installs it
once the interface is up: Linux refuses a route through an interface that
is not up (`fib_check_nh` answers `ENETDOWN`), and the interface comes up
only after the assignment. The order is: `onNCPOpened` installs the IPv4
address, refuses an over-limit profile, and publishes the assignment; then
`activateNetwork` sets the MTU, connects the channel, sets the receive MRU,
brings the interface up, installs the IPv4 framed routes
(`installNCPFramedRoutesIPv4Locked`), starts the IPv6 service, and only then
publishes session-up. An established session's LCP renegotiation withdraws
both families and runs the same order for its reopened NCPs, and its last step
publishes `EventSessionParamsChanged` to the transport instead of a second
session-up. An IPCP that opens on an already connected channel
(the interface is up) installs them in `reconcileNCPFamily`, before the
connect that re-enables forwarding. A gateway of `0.0.0.0` names the
subscriber's assigned address (RFC 2865 Section 5.22). The session records
each receipt before the call, refuses the session when the data plane
refuses a route, and withdraws the receipts newest first, before the
address, in the same gated IPv4 withdrawal that LCP-down, IPCP
renegotiation and final cleanup run. Routes go through the data plane's own
cleanup ownership. On the kernel backend they die with the PPP unit, and on
VPP with the session's retained paths. The kernel session keeps its own
receipt for every attempted add; a receipt whose add the kernel refused
(a terminal NACK) is released when the kernel answers its withdrawal with
`ESRCH`, which confirms that exact route is absent, while a receipt whose
add outcome is uncertain is released only by a successful withdrawal
(`sessionRouteReceipt`, `routeConfirmedAbsent`). A gateway equal to the peer's address stays a route via the peer;
any other gateway is installed as a device route through the session
interface, with no gateway, and its receipt records the device route so the
withdrawal has the same shape (`newFramedRouteReceipt`). The interface is
point-to-point, so a device route reaches the peer exactly as a route via
the peer does. On-link (`RTNH_F_ONLINK`) is not available: Ze's kernel owner
guard for session routes (`rtnl_owner_route_get`, kernel patch 0008)
refuses any route request with an `rtm_flags` bit set, and Linux refuses a
gateway no connected route covers. The kernel request then carries `RTA_OIF`
and no `RTA_GATEWAY` (`nativePPPRouteRequest`); VPP programs an attached
path through the session's `sw_if_index`.

Framed-IPv6-Route values go to the IPv6 service instead, which installs them
at its start, after the link-local pair and before the carrier opens, with a
`::` gateway replaced by the peer's link-local address (RFC 3162 Section 2.5).
The service keeps the receipts and withdraws them newest first before the
link-local pair. A refused Framed-IPv6-Route is the one IPv6 service failure
that fails the session; every other one leaves the session IPv4-only. Both
families count together against one limit, `l2tpevents.FramedRoutesMax`
(64), which the RADIUS extraction, the route observer and both installers
read.

PPP refuses an over-limit profile in `onNCPOpened`, for IPCP and for IPv6CP,
before it publishes an assignment, so the route observer never sees that
profile. The refusal therefore reaches the operator from the session's end.
`EventSessionDown.FramedRoutesRefused` carries the route count, and the
transport raises `doctor-l2tp-framed-route-limit` or
`doctor-pppoe-framed-route-limit` through `ReportFramedRouteRefusal` before it
publishes the session-down. L2TP carries the count on the removed session's
down and reports inside that down's ticket turn (`notifySessionDowns`), so no
work runs between the unlock and the delivery. PPPoE reports in
`onSessionDown`. The observer keeps its own check for an assignment that still
carries an oversized profile.
<!-- source: internal/component/l2tp/ppp/events.go -- EventSessionDown -->
<!-- source: internal/component/l2tp/route_source.go -- ReportFramedRouteRefusal -->
<!-- source: internal/component/l2tp/teardown.go -- notifySessionDowns -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- onSessionDown -->
<!-- source: test/l2tp/radius-framed-route-overflow.ci -->
<!-- source: internal/component/l2tp/ppp/framed_route.go -- newFramedRouteReceipt, installNCPFramedRoutesIPv4Locked, withdrawNCPFramedRoutesIPv4, checkFramedRoutesLimit, installFramedRoutes, removeFramedRoutes -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- activateNetwork, afterLCPOpenIPv6Service -->
<!-- source: internal/plugins/iface/netlink/native_ppp_request_linux.go -- nativePPPRouteRequest -->
<!-- source: internal/component/l2tp/ppp/ncp.go -- onNCPOpened, reconcileNCPFamily, withdrawNCPFamilyLocked -->
<!-- source: internal/component/l2tp/ppp/kernel/session.go -- sessionRouteReceipt, routeConfirmedAbsent, AddRoute, RemoveRoute -->
<!-- source: internal/component/l2tp/ppp/auth.go -- awaitAuthDecision, acceptAuthDecision -->
<!-- source: internal/component/l2tp/ppp/request.go -- StageFramedRoutes -->

Per-session cancellation still publishes the final session-down event. A stop
while address publication is pending cannot leave the subscriber registered.

<!-- source: internal/component/l2tp/pppoe/subsystem.go -- handlePPPEvent, onSessionUp, onSessionDown -->
<!-- source: internal/component/l2tp/pppoe/drain.go -- startPPPoEAuthDrain, startPPPoEPoolDrain -->

**A teardown is published even when the registry holds no session.** An address
can be allocated before its NCP completes. A publication gated on a registry
hit leaks that address. Both transports use the session identifiers when no
registry entry exists. The one teardown not published on a registry miss is
that of a session whose LCP-down already published its network lifetime's
session-down, with LCP not opened since: no address can have been requested
for it (see "LCP-down ends the network lifetime" above).

<!-- source: internal/component/l2tp/subscriber/session.go -- PPPKey, AccessIfIndex -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- setEventBus, onSessionDown -->

L2TP accounting starts once per network lifetime, not once per address family.
A later IPv4 assignment updates subsequent records without replacing the
accounting session. LCP-down stops that session before replacement authentication.
An established session's renegotiation sends no LCP-down, so its accounting
session carries on: one `Acct-Session-Id`, an `Acct-Session-Time` that keeps
counting, and no second Start, because its reassignments carry the same
network lifetime.

Accounting subtracts each network lifetime's initial raw counters of the
original PPP unit. Traffic from an earlier lifetime is not billed again when
the PPP unit remains. The original network lifetime is established at the first
valid address assignment, before its synchronous publication and
acknowledgement. The second address family and SessionUp retain that same
lifetime. Exact captured counter reads check its original PPP attempt, Control
and network pointer around the read; a pre-network capture has no baseline.
Accounting-Start runs asynchronously, so PPP does not wait for a RADIUS server
response.

**Accounting counters come from the original unit.** RADIUS accounting never
reads a counter by interface name, because a renamed pppN, or a name another
subscriber's unit now holds, would answer for the wrong session.

- Baseline: the `BaselineCounters` sample of the session-ip-assigned payload,
  which PPP read from the original unit before publishing it.
- Binding: the session's accounting task binds, through the counter source
  its transport registered for its access type, the capture of its
  `NetworkLifetime`, and retains that capture until the task ends. The L2TP
  source captures the session by SID, TID, Birth and `NetworkLifetime`
  (`CaptureSession`); the PPPoE source answers the admission's
  `SessionControl` with the `ppp.NetworkCounterReceipt` the subsystem
  captured at the network's first assignment, so its live `Counters` come
  from `SessionControl.Counters` and its `TerminalCounters` from the receipt,
  readable after the session is gone. It binds in the task, not in the
  assignment callback: `CaptureSession` takes the subsystem mutex, and
  `Subsystem.Stop` holds that mutex while it waits for the reactor goroutine
  that delivers the callback. No registered source omits the counters.
- Interim-Update: the capture's `Counters` minus the baseline.
- Stop after a session-down: the task awaits the capture's `TerminalCounters`
  for up to 10 seconds, then subtracts the baseline. On a peer CDN, a StopCCN
  or an administrative clear, L2TP publishes the Down before PPP has measured
  the network, so the Down's own `TerminalCounters` field is the zero
  (not captured) sample and accounting does not use it.
- Stop at retirement (shutdown, RADIUS configuration removed or replaced): the
  network continues, so no terminal measurement will come; the task reports the
  capture's live `Counters` read when retirement ended the session.

A missing baseline, an unbound capture, a failed read, a wait that reaches its
bound, an unavailable sample and a reading below the baseline each omit the
record's six traffic attributes and log a warning; none is reported as zero,
and none ends the session.

The L2TP event schema provides a typed `NetworkLifetime` to distinguish network
phases within the same logical Birth. Its sequence is nonzero and cannot wrap;
it grants no authority to change a session. `TrafficSample` carries all four raw
traffic totals or an explicit unavailability cause. Its JSON representation
preserves measured zero and rejects missing or null counter fields without
changing an existing sample.
<!-- source: internal/component/l2tp/events/network_lifetime.go -- NetworkLifetime -->
<!-- source: internal/component/l2tp/events/traffic_sample.go -- TrafficSample -->

PPP reads the original handle's baseline before publishing its first address
assignment. Both address families retain the same network lifetime and baseline.
At network end, the native-release gate joins IPv6 writers, including their final
advertisement, disconnects forwarding once, captures the terminal sample, then
withdraws resources and closes the original owner. Activation and address
installation use that same gate; lifecycle publication happens after it is
released. Scoped deferred unlocks preserve this ordering during panic unwinding
without adding general worker panic recovery.

An established session's LCP renegotiation disconnects forwarding without
ending the network: `resetRenegotiatedNetwork` leaves the receipt open and
marks the owner detached, the reassignment carries the original baseline, the
reopened NCPs connect the channel again, and the terminal sample taken at
session-down measures the whole network lifetime, both sides of the
renegotiation included. A session that ends while the renegotiation keeps the
owner detached is measured without a second Disconnect, because the
renegotiation's was that epoch's one.
<!-- source: internal/component/l2tp/ppp/network_counters.go -- prepareNetworkCounters, captureNetworkTerminal, resetRenegotiatedNetwork, setNetworkOwnerDetached -->
<!-- source: internal/component/l2tp/ppp/session_run.go -- prepareSessionDown, prepareLCPDown, closeFilesLocked, activateNetwork -->

An optional `SessionSelector.NetworkLifetime` qualifies a capture to one network
phase. Its snapshot and ordinary counter reads refuse once that phase changes.
Omitting the qualifier preserves logical-session captures across LCP restarts.
The qualified capture's `TerminalCounters` method retains its original readonly
receipt after row removal or physical Close. Callers MUST retain that receipt
and wait outside publication callbacks. A caller deadline leaves the measurement
pending; another wait on the same receipt can still complete. The sample becomes
ready before physical Close, so a completed read does not wait for that Close.
<!-- source: internal/component/l2tp/session_capture.go -- SessionSelector, CaptureSession, TerminalCounters -->
<!-- source: internal/component/l2tp/ppp/network_counters.go -- CaptureNetworkCounters, NetworkCounterReceipt.TerminalCounters -->

An ordinary counter-provider error produces an unavailable sample with cause
text. A contained baseline-provider panic instead ends the original before
assignment or forwarding. A terminal-provider panic produces an unavailable
terminal sample and permits physical cleanup to continue. Neither a failed read
nor a canceled wait invents a measured zero.

The L2TP assignment consumer cancels its exact original before acknowledging a
notice whose network counter receipt is absent or mismatched. It publishes no
address and keeps forwarding disabled. This violates the producer's preparation
contract, so the refusal carries `doctor-internal-defect` and remains on the
report bus with its original coordinates and cause. `ze show doctor` reports it; a
healthy later assignment does not erase it. An unavailable native measurement
is carried by its existing receipt and does not take this refusal path. The
PPPoE subsystem takes the same rule: when `CaptureNetworkCounters` answers an
error for a network's first assignment, `onSessionIPAssigned` cancels it
before publishing `subevents.SessionIPAssigned` and raises the refusal under
`doctor-internal-defect` with the access interface, the PPPoE session, the
subscriber ID and the cause.
<!-- source: internal/component/l2tp/reactor_kernel.go -- handleSessionIPAssigned -->
<!-- source: internal/component/l2tp/pppoe/subsystem.go -- onSessionIPAssigned, retainNetworkCounters -->

Clearing display counters does not change accounting. Unavailable counter values
are omitted and logged, not reported as zero.

Accounting reads the subscriber session events alone, for both transports.
The session-ip-assigned payload carries PPP's `BaselineCounters` and the
`CallingStationID` (the L2TP Calling Number; a PPPoE session's subscriber
MAC), and the session-down payload carries the RFC 2866 Section 5.10 `Cause`:
the reactor's for L2TP; for PPPoE, PPP's own, or the cause the subsystem
recorded on the admission before it stopped PPP for an end it started itself
(User Request for a received PADT), or User Request for an LCP-down before
the session was established.

<!-- source: internal/component/l2tp/plugins/authradius/acct.go -- subscribeEventBus, onSessionIPAssigned, bindCapture, liveDelta, terminalDelta, endLive, acctTerminalBound -->
<!-- source: internal/component/l2tp/pppoe/subscriber_accounting.go -- counterCapture, counterCaptureFor, recordEndCause, pppoeCounterCapture -->
<!-- source: internal/component/l2tp/session_capture.go -- captureCounters -->

**The bridge must not be built on a nil event bus.** L2TP subsystem tests start
with a nil bus, and the bridge panics on one. Guard before constructing it.

**Two structurally identical types are still two types.** The auth respond
function and the auth result exist in both the l2tp and the subscriber package
with the same shape and different names. The delegation layer converts field by
field; assignment does not compile and a type conversion would hide a future
divergence.

## Pool ownership across reload

The pool handlers and their configured allocator share the daemon's memory.
Automatic loading and explicit internal placement use that same allocator.
An external pool process is refused before configuration callbacks or SDK
declaration, because its separate allocator cannot serve the daemon's handlers.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- init, runPlugin -->

Verification distinguishes removal from malformed input before it constructs
pool descriptions. An absent `l2tp` root or `pool` block removes the configured
pools. Empty root and pool objects also remove the pools; empty named lists
have no entries. A present block or named-list entry must be an object.
Scalars, arrays and null values are refused, so a malformed
candidate cannot silently clear the running pools. The engine sends an empty
object section when it removes a root.
<!-- source: internal/component/l2tp/plugins/pool/config.go -- parsePoolDescription -->
<!-- source: internal/component/l2tp/plugins/pool/config_shape.go -- poolConfigObject, poolConfigList -->
<!-- source: internal/component/plugin/server/reload_compensation.go -- reloadConfigSections -->

Session allocation records are keyed only by canonical subscriber ID and are
the source of truth. A pool reload rebuilds its
bitmaps from those records while allocation and release are excluded by the
same locks. Each IPv4 record names the replacement pool that contains its
address. A prefix reserves every overlapping new IPv6 slot, including slots in
different replacement pools. A shared slot remains reserved until its last
live owner releases it.
<!-- source: internal/component/l2tp/plugins/pool/reload.go -- installPoolConfiguration -->
<!-- source: internal/component/l2tp/plugins/pool/pool.go -- carry, release -->
<!-- source: internal/component/l2tp/plugins/pool/pool_v6.go -- carry, releaseOverlap -->

An assignment outside all replacement ranges stays with its session. Teardown
removes that record without changing another pool. Rollback rebuilds the old
ranges from the records held then, so it also preserves sessions admitted
after apply.
<!-- source: internal/component/l2tp/plugins/pool/reload.go -- carryIPv4, carryIPv6 -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- onSessionDown, releasePrefixBySubscriberID -->

RADIUS admission checks the same live records before reserving an assignment.
An IPv4 address stays exclusive even outside every current range. The pool
that contains it owns its bitmap reservation; the `Framed-Pool` profile still
supplies the gateway and DNS. IPv6 admission checks actual prefix overlap,
then reserves every overlapping configured slot. Disjoint smaller prefixes
may therefore share a coarse slot without sharing subscriber address space.
Each family holds its allocation lock through the check, reservation and
record store, so a reload cannot pass between those steps.
<!-- source: internal/component/l2tp/plugins/pool/radius.go -- reserveRADIUSAddressLocked, reserveRADIUSPrefixLocked -->
<!-- source: internal/component/l2tp/plugins/pool/register.go -- handle, handlePrefix -->

Pool status takes both family read locks in installation order to snapshot the
default pools, named pools and IPv4 allocation records together. It releases
those locks before looking up usernames by canonical ID in the subscriber
registry. Existing
top-level default statistics remain unchanged; optional `named-pools` and
`named-ipv6-pools` maps expose the same statistics for named pools.
<!-- source: internal/component/l2tp/plugins/pool/register.go -- showPool, showPoolSnapshot, poolShowResult -->

## Undelivered pool answers

A pool answer owns its reservation before PPP receives it. If the session ends
while the request waits in a drain, its session-down can run before that
reservation exists. Both transport drains therefore return an accepted
answer's reservation when `Driver.IPResponse` cannot deliver it. The release
travels as `(subscriber, pool-answer-undelivered)`, carrying the canonical
subscriber ID and the pool's opaque `AllocationID`. Numeric PPP coordinates
are included only for diagnostics.

The pool releases only the record whose subscriber ID and allocation ID match
the answer.
A delayed failure therefore cannot release a successor's reservation, even
when the transport reuses its identifiers. This event concerns one address
answer; it does not publish another session-down or clear authentication,
shaping or accounting state. Refusals and answers without an owned allocation
produce no release. A missing bus or a failed publication raises
`doctor-internal-defect`, visible through `ze show errors`.

The caller stops the PPP driver and joins its drain before discarding the
subscriber bus. A small driver interface in each drain lets unit tests order
session removal before delivery without needing a kernel PPP session.

<!-- source: internal/component/l2tp/ppp/manager.go -- IPResponseArgs, IPResponse -->
<!-- source: internal/component/l2tp/drain.go -- startPoolDrain -->
<!-- source: internal/component/l2tp/pppoe/drain.go -- startPPPoEPoolDrain -->
<!-- source: internal/component/l2tp/subscriber/events/pool_answer.go -- PoolAnswerUndeliveredPayload, ReleaseUndeliveredPoolAnswer -->

PPPoE reload pauses discovery before draining removed accesses. Their old
servers remain reachable by the PPP event consumer while it completes the
captured admissions. Reload waits without holding subsystem/table/discovery
locks, checks the old server pointer before detaching it, then installs the new
map and resumes discovery. An observed refused-transfer cleanup failure returns
an error and retains the old server/admission for retry. Realm release is an
explicit no-Down handback after that exact protocol worker finishes; it never
hands the transferred data-plane lease back for a raw transport-side Close.
<!-- source: internal/component/l2tp/pppoe/subsystem_reload.go -- quiesceRemovedServers, closeInterface, detachDrainedServers -->
<!-- source: internal/component/l2tp/pppoe/admission_control.go -- finishRejectedAdmission, waitAdmission -->
<!-- source: internal/component/l2tp/pppoe/realm_relay.go -- releaseRelayedSession -->

If a joined PPP runtime retains a failed refused-transfer owner, the next Stop
or Reload first invokes the existing Driver retry sweep with that caller's
context, then re-observes the same Attempt. A successful retry can complete
the old closeDone before normal idle startup; an error keeps that same owner.

Before PPP transfer, failed or panicking local lease cleanup retains the exact
Opened borrower, unused lease, relay and table row. Only successful same-owner
cleanup completes closeDone and frees the SID. SessionTable.CleanupStatus
copies the current producer failure/progress under the table lock; nil error
alone is never a deletion receipt. A provider's cached or unknown Close failure
remains retained; no raw descriptor or carrier-only recovery API is used.

Concurrent unused-lease borrowers share the first Close outcome, including a
retained panic cause. Ordinary Close never retries that first unknown result.
A later table-claimed producer cleanup attempt explicitly calls the same
lease's private retryClose; confirmed successful cleanup stays idempotent.
<!-- source: internal/component/l2tp/pppoe/session.go -- sessionLease.Close, sessionLease.retryClose -->
<!-- source: internal/component/l2tp/pppoe/service_relay.go -- beginAdmissionClose -->

## Facts

What a real PPP peer does when LCP renegotiates on an established session,
read at the versions the interop labs pin (`test/interop-l2tp/Dockerfile.lac`
for pppd, `test/interop-pppoe/Dockerfile.accel` for accel-ppp).

| Fact | Source | Status | Date |
|------|--------|--------|------|
| pppd 2.5.5 answers an LCP Configure-Request received in Opened by signalling its upper layers down, sending a fresh Configure-Request and entering Req-Sent. | https://github.com/ppp-project/ppp v2.5.5 pppd/fsm.c fsm_rconfreq | verified: read the OPENED case of fsm_rconfreq at tag v2.5.5 | 2026-11-28 |
| When LCP leaves Opened, pppd 2.5.5 calls lowerdown and close on every network control protocol and returns to the Establish phase. | https://github.com/ppp-project/ppp v2.5.5 pppd/auth.c link_down, https://github.com/ppp-project/ppp v2.5.5 pppd/auth.c upper_layers_down | verified: read both functions at tag v2.5.5 | 2026-11-28 |
| When LCP reaches Opened, pppd 2.5.5 authenticates itself only when the peer's Configure-Request named an Authentication-Protocol, enters the network phase at once when neither side negotiated one, and otherwise opens its network control protocols only after every negotiated authentication succeeded. | https://github.com/ppp-project/ppp v2.5.5 pppd/auth.c link_established, https://github.com/ppp-project/ppp v2.5.5 pppd/auth.c network_phase, https://github.com/ppp-project/ppp v2.5.5 pppd/auth.c auth_withpeer_success | verified: read the three functions at tag v2.5.5 | 2026-11-28 |
| Until its phase passes Authenticate, pppd 2.5.5 discards every received packet other than LCP, LQR, PAP, CHAP and EAP. | https://github.com/ppp-project/ppp v2.5.5 pppd/main.c get_input | verified: read the phase check in get_input at tag v2.5.5 | 2026-11-28 |
| accel-ppp 1.14.0 signals its upper layers only on the first LCP opening of a session and does nothing when LCP leaves Opened, so an LCP renegotiation keeps its authentication and IPCP running unchanged. | https://github.com/accel-ppp/accel-ppp 1.14.0 accel-pppd/ppp/ppp_lcp.c lcp_layer_up, https://github.com/accel-ppp/accel-ppp 1.14.0 accel-pppd/ppp/ppp_lcp.c lcp_layer_down | verified: read both functions at tag 1.14.0 | 2026-11-28 |
| pppd 2.5.5 as an authenticator requests authentication again on every LCP renegotiation: the Configure-Request that restarts LCP is built from its wanted options, the Authentication-Protocol it is configured to require included, keeping each protocol it holds a secret for. | https://github.com/ppp-project/ppp v2.5.5 pppd/fsm.c fsm_sconfreq, https://github.com/ppp-project/ppp v2.5.5 pppd/lcp.c lcp_resetci, https://github.com/ppp-project/ppp v2.5.5 pppd/auth.c auth_reset | verified: fsm_sconfreq calls resetci when the state is not Req-Sent, Ack-Rcvd or Ack-Sent, which holds in the Opened case of fsm_rconfreq; lcp_resetci copies the wanted options into the options to request (`*go = *wo`) and calls auth_reset, which clears a wanted PAP, CHAP or EAP option only when no secret for it exists; read at tag v2.5.5 | 2026-11-28 |
| Ze's PPPoE client runs authentication after an LCP opening only when the access concentrator's Configure-Request named an Authentication-Protocol. | internal/component/l2tp/pppoeclient/phases.go | verified: read the authentication-protocol guard before runClientAuth | 2026-11-28 |
| RFC 9915 Section 18.3.9 requires a DHCPv6 server that cannot assign any prefixes to an IA_PD in a Solicit message to send an Advertise message (msg-type 2) containing the IA_PD option with no IA_Prefix options and an encapsulated Status Code option carrying NoPrefixAvail (6). | standards/rfc/full/rfc9915.txt | verified: read Sections 18.3.1 and 18.3.9 in standards/rfc/full/rfc9915.txt | 2026-12-06 |
| RFC 9915 Section 18.3.5 requires a DHCPv6 server receiving a Rebind message (msg-type 6, with no Server Identifier) to return a Reply message (msg-type 7) refreshing the client's IA_PD lifetimes when a matching binding exists, or returning the IA_PD option containing a Status Code option with NoBinding (3) when no binding exists and new bindings on Rebind are disabled. | standards/rfc/full/rfc9915.txt | verified: read Section 18.3.5 in standards/rfc/full/rfc9915.txt | 2026-12-06 |
| pppd 2.5.5 run with noipv6 clears ipv6cp_protent.enabled_flag, so main.c get_input matches no enabled protent for an incoming IPv6CP packet (0x8057) and transmits an LCP Protocol-Reject carrying the packet while leaving IPCP and LCP running. | https://github.com/ppp-project/ppp v2.5.5 pppd/ipv6cp.c, https://github.com/ppp-project/ppp v2.5.5 pppd/main.c get_input, internal/le/interoplab/l2tp/ncp_lifetime.go checkNoIPRejectsIPCP | verified: read noipv6 option binding to ipv6cp_protent.enabled_flag and the matching get_input Protocol-Reject fallback recorded in checkNoIPRejectsIPCP | 2026-12-06 |
| In pppd 2.5.5, fsm.c fsm_rtermack (shared by IPCP and IPv6CP) answers an unsolicited Terminate-Ack received in Opened by calling the protocol's down callback, transmitting a fresh Configure-Request via fsm_sconfreq, and entering Req-Sent to renegotiate the NCP. | https://github.com/ppp-project/ppp v2.5.5 pppd/fsm.c fsm_rtermack, internal/le/interoplab/l2tp/ncp_lifetime.go checkIPCPTerminateRedistribute | verified: read the OPENED arm of fsm_rtermack at tag v2.5.5 recorded in checkIPCPTerminateRedistribute | 2026-12-06 |
| On Linux, net/ipv6/ndisc.c ndisc_router_discovery deletes a router's installed default IPv6 route (ip6_del_rt / ip6_del_rt_reason) when it receives an ICMPv6 Router Advertisement with Router Lifetime 0, whereas tearing down a PPP link deletes the pppN device and flushes all routes on it regardless of whether a cease RA was transmitted. | https://github.com/torvalds/linux master net/ipv6/ndisc.c ndisc_router_discovery, internal/le/interoplab/topology/check_pppoe_dhcpv6_pd_lan.go checkSessionEndWithdrawsRouter | verified: read ndisc_router_discovery lifetime==0 route deletion branch and checkSessionEndWithdrawsRouter vacuity rationale | 2026-12-06 |
