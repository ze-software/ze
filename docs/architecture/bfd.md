# BFD — Bidirectional Forwarding Detection

**Status:** implemented and wired. The internal plugin includes UDP transport,
GTSM, RFC 5880 FSM, detection timers, keyed MD5 and SHA1 authentication,
echo mode, and multi-hop support. Static routes and BGP peers can use the BFD
service for next-hop and session tracking.

`bfd { enabled false; }` is the master switch, and it refuses every session
rather than only declining to start the pinned ones. A BGP peer that asks for
a session on a disabled service is told no. It used to be told nothing: the
flag gated startup alone, `EnsureSession` never read it, and a peer kept
creating sessions on a service the operator had turned off
(plan/journal/unwired-feature.md).
<!-- source: internal/component/bfd/bfd.go -- runBFDPlugin, (*pluginService).EnsureSession -->
<!-- test: internal/component/bfd/enabled_test.go TestDisabledBFDRefusesTheSessionABGPPeerAsksFor -->
<!-- source: internal/component/bfd/transport/udp_linux.go -- applySocketOptions, applySocketOptionsV6 -->
<!-- source: internal/component/bfd/session/auth.go -- SetAuth, Sign, Verify -->
<!-- source: internal/component/bfd/engine/echo.go -- echoTickLocked, handleEchoInbound -->

## Source

| Area | Path |
|------|------|
| Plugin entry | `internal/component/bfd/bfd.go`, `internal/component/bfd/register.go` |
| Public API types | `internal/component/bfd/api/` |
| Wire codec | `internal/component/bfd/packet/` |
| Session FSM + timers | `internal/component/bfd/session/` |
| UDP and loopback transports | `internal/component/bfd/transport/` |
| Express-loop runtime | `internal/component/bfd/engine/` |
| YANG schema | `internal/component/bfd/yang/ze-bfd-conf.yang`, `internal/component/bfd/client/{bgp,ospf,static}/yang/` |
| Reference RFCs | `standards/rfc/short/rfc5880.md`, `rfc5881.md`, `rfc5882.md`, `rfc5883.md` |
| Client integration pattern | `docs/architecture/ospf/bfd-client.md` |
| Deep-dive research | `docs/research/bfd-implementation-guide.md` |

<!-- source: internal/component/bfd/ -- plugin layout -->
<!-- source: internal/component/bfd/client/bgp/yang/ -- BGP BFD client augment -->
<!-- source: internal/component/bfd/client/ospf/yang/ -- OSPF BFD client augment -->
<!-- source: internal/component/bfd/client/static/yang/ -- static BFD client augment -->

### In-process client lookup (`api.GetService`)

Protocol clients (BGP, OSPF, static routes) reach the live BFD engine through
`internal/component/bfd/api.GetService` instead of importing
`internal/component/bfd/engine`. The `bfd` plugin publishes its service via
`SetService` in `OnStarted` and clears it with `SetService(nil)` on shutdown.
This lookup is **in-process only**: `GetService` returns `nil` in a forked
plugin subprocess (external client support is out of scope) as well as before
BFD starts or after it stops. Every caller MUST check for `nil` and skip BFD
wiring cleanly so its own session lifecycle continues without BFD.
<!-- source: internal/component/bfd/api/registry.go -- GetService, SetService -->

## Design

### Encapsulation onion

BFD follows the same buffer-first / lazy-over-eager principles as the BGP
subsystem. Wire bytes flow into a pre-allocated pool slot, are parsed by
value into a `packet.Control` struct without allocation, drive the
`session.Machine` state mutations, and the response is written back into a
pool buffer via `Control.WriteTo(buf, off) int`. No `make([]byte, ...)` runs
on the per-packet hot path.

<!-- source: internal/component/bfd/packet/control.go -- ParseControl, WriteTo -->
<!-- source: internal/component/bfd/packet/pool.go -- Acquire, Release -->

### Express-loop runtime

The engine borrows BIRD 3.x's "express loop" pattern: every BFD-related
mutation runs on one dedicated goroutine per `Loop` instance (typically one
per VRF). The loop owns the session map exclusively, so individual sessions
need no locks. The trade-off is that the loop has to do its own timer
scheduling rather than rely on Go's runtime; a 5 ms `PollInterval` ticker
gives sub-50 ms detection-time resolution at modest CPU cost.

The reason for choosing this model over a goroutine-per-session is GC
sensitivity: at 50 ms BFD intervals with `DetectMult=3`, a 150 ms STW pause
looks indistinguishable from a real failure. Keeping the hot path
allocation-free and pinned to one goroutine minimises GC pressure on the
session-driving thread.

<!-- source: internal/component/bfd/engine/loop.go -- run, tick, handleInbound -->
<!-- source: internal/component/bfd/engine/engine.go -- Loop type -->

### A loop follows the VRF device of its instance

This section is about each loop whose sockets are bound to a device: the VRF device of
a named network instance, or an interface in the default one.

Linux binds a socket to the index of a device. A VRF device that is deleted and
made again keeps its name and gets a new index, so the sockets of a loop of a
named network instance would send and receive nothing from then on. The same is true
for the single-hop loop of the default instance when `resolveLoopDevices` bound it to
an interface. BFD registers the device of each such loop (`boundLoopKeys`), by its
name, with a `vrffollow.Follower`, whose one worker replaces the sockets. The loop and
its sessions stay. A loop that is bound to no device is not registered: its sockets
still receive. Any service with a socket that is bound to a device can use the same
follower:

1. The worker looks once when it starts, and when a loop is registered. After
   that, the interface monitor publishes `created` for each new link and `down`
   for a link that is deleted or goes down. The worker looks when the link has the
   name of a registration. A process with no event bus, such as BFD in a process
   of its own, gets no such event: there the worker looks on its clock, after
   1 second at first, then after twice as long each time, up to 1 minute.
2. A look reads the links of the host once, and gives each registered loop the
   index of its device, 0 when there is none. Under `runtimeStateGuard`,
   `openOnDevice` compares it with the index that the sockets are on. The same
   index changes nothing, so a link that goes down and still exists keeps its sockets.
3. With no device, BFD closes the sockets and warns. With another index, it closes
   the sockets and opens new ones on the same loop. The Control and the Echo socket
   change together.
4. Sockets that cannot be opened are tried again after 1 second, then after twice
   as long each time, up to 1 minute.

A session keeps its discriminator, its counters, its timers, its authentication
sequence number and its clients. A client is told that the session went Down and Up
on the subscription it has, and does not ask again. The session goes Down when it
hears nothing for its Detection Time, so it stays Up when the device is back before
that.

The engine holds a transport that never changes, `transport.Replaceable`, with one
receive channel. `Loop.CloseSockets` detaches the sockets under `Loop.mu`, so no send
is between its question for a socket and the write, and closes them after it released
the lock, because a close waits for the reader of the socket. A loop with no socket
signs, sends, counts and reports no packet. The first packet after the gap thus has
the sequence number that follows the last one, and the peer accepts it.

A loop can start before the VRF device exists, for a session of the configuration and
for one of a protocol client. It has no socket then, and its sessions are in state
Down. When the device exists and the first sockets cannot be opened on it, the commit
or the client is refused.

When the last session of a loop of a named instance is removed, the engine asks for a
look (`SetWhenEmpty`), and that look stops the loop and ends its registration. A
session that its last client released stays for its Detection Time first (RFC 5880
Section 6.8.1), and the loop with it.

A loop of the default instance is different in three ways:

- It keeps the device it was made with until BFD stops. A later commit that names
  another interface does not move it (`loopFor` warns), so it follows the first one.
- It does not wait for an interface that is absent when the loop starts: the kernel
  refuses the socket, and the commit is refused. The commit is also refused when BFD
  cannot read the links of the host for a loop that names an interface.
- It stays after its last session, and so does its registration. While no client
  holds a session, an absent interface gives no warning.
<!-- source: internal/component/bfd/bfd.go -- loopFor, resolveLoopDevices -->
<!-- test: internal/component/bfd/default_loop_device_test.go TestDefaultLoopFollowsItsInterface, TestInterfaceThatGoesDownKeepsTheSockets, TestUnboundDefaultLoopKeepsItsSockets, TestDefaultLoopFollowsTheInterfaceItWasMadeWith, TestDefaultLoopWithNoInterfaceAtTheCommit, TestEmptyDefaultLoopStays -->

Each problem of these loops is a WARN line and a report through the plugin
report queue, under the same code:

| Problem | Report | Cleared |
|---------|--------|---------|
| The device does not exist | warning, the subject is the instance and the hop mode, and the message names the VRF device or the interface | when the device exists, when no client holds a session of that instance and mode, or when BFD stops |
| The sockets cannot be opened on the device | warning, the subject is `network instances`; one line and one raise for each cause, not for each try | at the next look that succeeds, when no client holds a session of a loop that is bound to a device, or when BFD stops |
| BFD cannot close the old sockets | error event | never: it is an event |
| An interface event cannot be read | error event under `doctor-internal-defect` | never: it is an event |

The raises only enter a queue, so they do not wait for the daemon while
`runtimeStateGuard` is held.
For dynamic network-instance removal or `table-id` rebinds, `bfd` declares
`ConfigReads: []string{ni.ConfigRoot}` in its registry registration and
`rpc.OperationSectionRetire` (`Decompose: false`) on `configRoot` in Stage 1.
Ahead of Zone 2 VRF teardown, `OnConfigOperationApply` calls
`retireInstancesForTx`, which synchronously transmits RFC 5880 Section 6.8.16
`AdminDown` Control packets (`Loop.FlushAdminDown`), cancels the VRF loop's
`vrffollow` device watch and stops the loop (`retireInstanceLoop`), drops
matching handles from `r.pinned`, and clears waiting/failed-look reports when no
bound client remains. `OnConfigOperationRollback` runs `rollbackRetired` to
re-establish pinned sessions on the restored Zone 2 VRF when `OnConfigApply`
did not run (or already self-undid), and `OnConfigCommitted` clears any
retained retire snapshot.

<!-- source: internal/component/bfd/problems.go -- settleWaitingLoops, waitsForDevice, reportWaitingLoop, reportFailedLook, clearFailedLook, raiseLoopEvent, raiseUnreadLinkEvent -->
<!-- source: internal/component/bfd/reopen.go -- reportUnclosed, retireInstanceLoop -->
<!-- source: internal/component/bfd/engine/engine.go -- (*Loop).FlushAdminDown -->
<!-- source: internal/component/bfd/bfd.go -- retireInstancesForTx, rollbackRetired, clearRetired -->
<!-- source: internal/component/bfd/register.go -- ConfigReads -->
<!-- test: internal/component/bfd/problems_test.go TestWaitingInstanceWarningEndsWithItsState, TestFailedLookIsReportedOnce, TestFailedLookWarningEndsWithItsInstance, TestLostDeviceGivesTheWaitingWarning, TestUnreadLinkEventIsRaised -->
<!-- test: internal/component/bfd/rfc5880_instance_sockets_test.go TestDeletedDeviceWarnsWithTheEvent, TestUnclosedSocketIsRaised -->
<!-- test: internal/component/bfd/engine/flush_admin_down_test.go TestLoopFlushAdminDown -->
<!-- test: internal/component/bfd/dynamic_instance_test.go TestBFDRegistryConfigReadsIncludesNetwork, TestBFDPreTeardownRetireFlushesAdminDownAndRollback, TestBFDSectionRetireStage1AndCallbacks -->

A loop of the default instance is bound to no device in most configs, and the
kernel refuses a second socket on the port while such a socket is open. The
transport then sets `SO_REUSEADDR` on the sockets of this process for the time
of the bind, and clears it. A packet of an instance reaches only the socket
bound to its device, because `udp_l3mdev_accept` is 0. A second BFD daemon on
the host is still refused, except during that bind: a program that sets
`SO_REUSEADDR` itself can take the port at that moment. That option admits every
program, not only the sockets of this process, so the window stays. When the
kernel refuses to clear the option, the port stays open to other programs, and
the transport raises the error event `doctor-bfd-port-shared`.

<!-- source: internal/core/vrffollow/follower.go -- Follower, Register, Start, Look, onLinkEvent, FollowRetryMax -->
<!-- source: internal/component/bfd/reopen.go -- startReopener, followDevices, boundLoopKeys, openOnDevice, dropInstanceLoop, askLook -->
<!-- source: internal/component/bfd/engine/sockets.go -- NewReplaceableLoop, OpenSockets, CloseSockets -->
<!-- source: internal/component/bfd/transport/replaceable.go -- Replaceable -->
<!-- test: internal/core/vrffollow/follower_test.go TestFollowerOpensOnReturnedDevice, TestFollowerTriesAgainAfterAnError, TestRegistrationStartsALook, TestFollowerLearnsOfADeletedDevice, TestOnlyARegisteredLinkStartsALook -->
<!-- test: internal/component/bfd/rfc5880_instance_sockets_test.go TestInstanceLoopKeepsItsClients, TestClientGetsSessionWithoutDevice, TestFailedReplacementIsTriedAgain, TestLastSessionEndsInstanceLoop -->
<!-- test: internal/component/bfd/engine/rfc5880_sockets_test.go TestAuthenticatedSessionOutlivesItsDevice, TestLoopWithoutSocketIsQuiet, TestSocketReplacementWhileSending -->
<!-- test: internal/component/bfd/instance_device_missing_test.go TestMissingInstanceDeviceKeepsTheOtherSessions, TestMissingInstanceDeviceWaitsWithNoEventBus, TestOwnProcessFollowsTheDevice -->
<!-- test: internal/component/bfd/problems_test.go TestInstanceWithNoEventBusRaisesOnlyTheWait -->
<!-- source: internal/component/bfd/transport/udp_port_share.go -- portTable, warnPortShared -->
<!-- test: internal/component/bfd/transport/udp_port_share_test.go TestPortSharedIsRaised -->

### A listener follows the VRF device of its instance

`vrffollow.Listener` is a second user of the follower, for a TCP server that listens in a
named network instance. SSH is the one server that uses it. To the server it is one
`net.Listener` that stays: `Accept` waits while the VRF device is absent, and the socket is
replaced under it when the device has another index. A replaced socket leaves the connections
it accepted alone.

| Way to open | The device does not exist | Another error |
|---|---|---|
| `ListenNow`, for a commit | refused, and nothing stays open or registered | refused |
| `ListenNowOrLater`, for a start and for a return to the old configuration | the listener waits | refused |

A server does not know which of the two it is asked for, because a commit and a return both
call its `Reconfigure`. The caller says it in the context: `Listen` waits for the device when
the context comes from `WithWait`, and refuses an absent device when it does not. SSH marks
the context of its start. The hub marks that of a return to the old configuration and that of
an undo after a failed move (`listenContext`). The hub has one follower for all its listeners.
<!-- source: internal/core/vrffollow/listener.go -- WithWait, Listen -->
<!-- source: internal/component/ssh/listener_open.go -- openListener, refuseAbsentDevice, noteWaiting -->
<!-- source: cmd/ze/hub/listener_follow.go -- startListenerFollower, listenContext -->

- `ListenNow` and `ListenNowOrLater` read the index of the device before they open the
  socket. The first look finds the same index and opens nothing. When the device was made
  again in between, that look finds another index and replaces the socket.
- It opens sockets on its device only. An endpoint of the default instance is refused. So is
  a host name, because the lookup would leave from the default instance and hold the worker.
- With port 0 the system chooses the port at the first open. Each later socket asks for the
  same port.
- `ListenerInputs.Waiting` gets the reason why there is no socket: once for each cause, not at
  each look. It gets nil when the socket is open, or when the listener is closed. The package
  logs nothing itself. A failed open is also the error of the look, so the follower tries
  again after 1 second, then after twice as long each time, up to 1 minute.
- `Close` waits for an open that runs. When it returned, the address is free, each `Accept` has
  its error, and no look opens a socket again.
<!-- source: internal/core/vrffollow/listener.go -- Listener, ListenNow, ListenNowOrLater, ListenerInputs, ErrNoDevice, settle, tell -->
<!-- test: internal/core/vrffollow/listener_test.go TestListenerSurvivesDevice, TestListenerOpenNowRefusesAbsentDevice, TestListenerNeedsANamedInstance, TestListenerCloseEndsAccept, TestListenerKeepsItsPort, TestListenerOpensOneSocketNow, TestListenerTellsEachCauseOnce, TestClosedListenerIsForgotten, TestListenerCloseRacesWithReopen -->

### Forwarding plane reset on VPP restart

When VPP restarts in form (2) (`vpp/reconnected`), a new VPP process starts
with empty forwarding state, so peers can no longer rely on local forwarding
state. `runtimeState.startVPPWatcher` subscribes strictly to
`vpp/reconnected` (never `vpp/adopted`) through one long-lived worker reading a
depth-1 trigger channel and calls `runtimeState.handleVPPReconnected`. Under
`runtimeStateGuard`, it invokes `Loop.ForwardingPlaneReset(r.isVPPBacked)` on
every live loop.

`Loop.ForwardingPlaneReset` iterates the loop's sessions under `Loop.mu`, skips
sessions that do not match `defaultIsVPPBacked` (`iface.ActiveBackendName() ==
"vpp"`, excluding sessions whose resolved interface binding is a Linux kernel
device), and calls `Machine.ForwardingPlaneReset()` on every matched session
still in `Up` or `Init`. Per RFC 5880 Section 6.8.15, `ForwardingPlaneReset`
sets `bfd.LocalDiag` to `4` (`packet.DiagForwardingPlaneReset`) and moves
`bfd.SessionState` to `Down` (never `AdminDown`), raises
`bfd.DesiredMinTxInterval` to the 1 s slow-start floor, transmits a Control
packet carrying diagnostic 4 when a control socket is open, and notifies
subscribed clients. Sessions already in `AdminDown` or `Down` are untouched so
administrative shutdowns and prior diagnostics survive.

On form (1) adoption (`vpp/adopted`), the same pidfd-proven VPP process kept
forwarding, so BFD does not subscribe to `vpp/adopted` and leaves live sessions
intact. For recreated VPP TAP devices on a bound loop, `startReopener` and
`vrffollow.Follower` already close the stale sockets and open new ones while
keeping the loop, sessions, discriminators, and client subscriptions intact.

<!-- source: internal/component/bfd/session/fsm.go -- Machine.ForwardingPlaneReset -->
<!-- source: internal/component/bfd/engine/engine.go -- Loop.ForwardingPlaneReset -->
<!-- source: internal/component/bfd/bfd.go -- runtimeState.startVPPWatcher, runtimeState.handleVPPReconnected, defaultIsVPPBacked -->
<!-- test: internal/component/bfd/session/rfc5880_session_clauses_test.go TestForwardingPlaneResetSetsDiagFourAndDown, TestForwardingPlaneResetPreservesAdminDownAndDown -->
<!-- test: internal/component/bfd/engine/forwarding_plane_reset_test.go TestLoopForwardingPlaneReset -->
<!-- test: internal/component/bfd/bfd_test.go TestBFDForwardingPlaneResetOnFormTwoRestart, TestBFDAdoptedDoesNotResetForwardingPlane -->
<!-- test: internal/component/bfd/reopen_test.go TestBoundLoopReopensOnRecreatedDevice -->

### Panic containment

BFD reads packets a peer controls on two goroutines, and each one runs its
work as a task under a `taskguard` boundary. A panic there is a Ze defect: it
is logged at ERROR with the unit it hit, counted in
`ze_task_panics_total{component="bfd"}`, crash-recorded, and the goroutine
enters its task again. The process and every other session keep running.

| Task | Goroutine | Unit named in the log | What the panic costs |
|------|-----------|-----------------------|----------------------|
| `receive` | `UDP.readLoop`, one per socket | The socket: mode, local address, VRF | The packet being read. Its pool slot goes back to the free list, so a repeated defect cannot drain the pool |
| `express` | `Loop.run`, the express loop | The session being served, and the work (`control`, `echo`, `timers`) | That session goes Down with diagnostic 0 and comes back through the three-way handshake |

The express loop records which session it is serving (`Loop.serving`) before
it touches it, so the boundary knows whose state a defect left half changed.
`Machine.DefectDown` takes that session Down with diagnostic 0, No Diagnostic:
RFC 5880 defines no code for a local defect, and Forwarding Plane Reset (4)
would send the peer's operator looking at a forwarding plane that never
reset. A panic while no session is selected ends no session. The loop's own
locks are released by deferred unlocks, so they are free when the task is
entered again.

A client learns of a path failure even when the panic interrupts the move to Down.
`makeNotify` publishes a change before it records it in `sessionEntry.lastState`,
and it calls the metrics hook last. After a panic, `endServedSession` compares the
machine's state with `lastState`, the state the clients were last told, and
publishes the difference.

`trySendStateChange` keeps its own `recover`: `Loop.Stop` closes the subscriber
channels without holding `mu`, so a `Shutdown` or `Enable` that runs at that
moment can send on a closed one. That race is benign. `Unsubscribe` closes no
channel, and the release of a session closes its channels under `mu`.

<!-- source: internal/component/bfd/transport/panic_guard.go -- receiveGuard -->
<!-- source: internal/component/bfd/transport/udp.go -- UDP.receive -->
<!-- source: internal/component/bfd/engine/panic_guard.go -- expressGuard, endServedSession -->
<!-- source: internal/component/bfd/engine/loop.go -- serve -->
<!-- source: internal/component/bfd/session/fsm.go -- Machine.DefectDown -->

### Session lookup

Two indexes:

| Index | Key | Used when |
|-------|-----|-----------|
| `byDiscr` | local discriminator (uint32) | `Your Discriminator != 0` — fast path |
| `byKey` | `(peer, network instance, mode, interface)` | First-packet (`Your Discriminator == 0`) |

The first-packet index is essential because RFC 5880 §6.8.6 leaves the
demultiplexing tuple to the application. Falling back to a linear scan over
the session map (a tempting shortcut) is non-deterministic across Go's
randomised map iteration order — two sessions sharing the same `(peer, mode)`
but differing by interface or network instance would race for the first incoming packet.

Two rules decide when two keys are one session, and both live beside the
index. A key field the session left UNSET does not participate in the match,
which is the walk over `keyRelaxations`. And a link named twice is held in the
key ONCE, in the interface field, which is `reconcileZone`.

The second rule exists because the two sides state the link differently. The
kernel reports an IPv6 zone on every link-local source, so a received packet
says `fe80::1%eth0` with the Linux name of the link, while the session's peer comes from a config leaf an
operator writes without one and says `fe80::1`. `netip.Addr` compares the zone,
so a link-local session could never be selected by a packet carrying no
discriminator. RFC 4007 §6 says the zone names the link, and RFC 5881 §2 puts a
single-hop session on "a single IP hop that is associated with an incoming
interface", so the interface field already holds that fact: the zone is reduced
into it and dropped from the address. Two sessions to `fe80::1` on two links
stay apart there, which is what the zone is for. A multi-hop key names no link
at all, so a zone there is dropped rather than moved.

`(*UDP).destination` holds the same reconciliation on the way out: a link-local
peer is written to a `net.UDPAddr` carrying the session's interface as its
zone, because an address alone does not say which link to send it on.

The config holds the link in `interface` alone, so a pinned single-hop session
gives the engine no second spelling to reconcile. `parseSingleHopSession`
refuses a `peer` or `local` written with a zone (`fe80::b%office`), saying to
write the link in `interface`, and refuses an IPv6 link-local peer (fe80::/10)
whose entry names no `interface`, in every VRF: RFC 5881 §3 binds the session to
its interface, and a VRF device can enslave several links. An IPv4 link-local
peer carries no zone and is not refused. The refusal runs in the plugin's
verify, so a commit, a reload and `ze config validate` all stop on it.

<!-- source: internal/component/bfd/engine/engine.go -- firstPacketKey, firstPacketIndex, firstPacketObserved, reconcileZone -->
<!-- source: internal/component/bfd/config.go -- parseSingleHopSession, refuseZone, isIPv6LinkLocal -->
<!-- source: internal/component/bfd/transport/udp.go -- destination, sendZone -->

### One session per neighbor, whatever asks for it

RFC 5882 §4.4: "If multiple control protocols wish to establish BFD sessions
with the same remote system for the same data protocol, all MUST share a single
BFD session."

The engine shares a session per `api.Key`, so the requirement binds the key as
much as the registry. The clients do not build a key the same way. OSPF always
names the interface it runs on and the address it runs from. BGP names an
interface only when the operator wrote the optional `bfd interface` leaf, and a
local address only when the peer has one. A pinned `single-hop-session` entry
can leave both out.

`api.SessionRequest.Canonical` reduces those shapes to one key before the
engine sees them. Every client passes through it, `pluginService.EnsureSession`
for the protocol clients and `applyPinned` for the configured ones, so BGP and
OSPF to one neighbor land on one session and one packet stream. It defaults the
VRF, and then completes what the client left out, differently for the two hop
modes:

| Mode | Interface | Local address |
|------|-----------|---------------|
| Single-hop | the link holding the request's local address, or the one link whose connected prefix contains the peer | that link's address in the prefix that contains the peer |
| Multi-hop | cleared: a routed session is on no link, and `SessionRequest.Interface` is documented single-hop only. The transport holds the other half of that invariant, stamping no ingress interface on a multi-hop packet: the first-packet index is an exact match, so one stamped there would make every RFC 5880 §6.8.6 lookup miss | never derived. A multi-hop key carries a local address only where a client pinned one, because RFC 5883 §4.1 makes a pinned address part of the session's identity |

A link belongs to a routing instance, and a request is only ever given a link
from the VRF it names. `connectedLinks` resolves each link's VRF by walking
`MasterIndex` up to a device of type `vrf`, so a member under a bridge under a
VRF reads as that VRF. The same prefix in two VRFs reaches two different
systems, so crossing them would merge two sessions that are not one.

The single-hop derivation refuses to guess, and a refusal leaves the request
as the client wrote it: no link matches, or more than one does. An IPv6
link-local peer is the standing example, because every link carries
`fe80::/64`. With no interface backend loaded the link table is empty. Both
OSPF families name their own interface and address, so they never reach the
derivation at all.

A derived local address is Canonical's choice, never the client's statement,
because a link can hold several addresses. `Canonical` marks it
(`SessionRequest.LocalDerived`), and the engine compares requests by
`SessionRequest.NamedKey`, which leaves it out. A client that names no local
address therefore shares the session of a client that pinned another address
of the link, in either arrival order, as RFC 5881 §3 expects: "there will be
only a single BFD session between two systems over a given interface". Until
2026-12-18 the derived address was read as a pin: the second client got a
session of its own, and one whose authentication differed was not refused.

The engine finishes the key. `Loop.EnsureSession` joins a request that left a
field unset to the one live session it cannot be told apart from
(`sharedEntryLocked`): the same peer, VRF and mode, and no field that both name
with different values (`sharesSession`). The join works in either arrival
order, because the session records the most specific identity its current
clients reached it with, so a later client naming a different local address or
link is told apart from it. That identity belongs to the clients, not to the
session's history: each handle carries its client's hold, and every join,
release and edit recomputes it from the clients still attached
(`settleClientsLocked`, `joinedKey`). A pinned client that releases takes its
address with it, the one that created the session included, so the next client
pinned elsewhere shares the session instead of opening a second one to the same
remote system (RFC 5882 §4.4). A BGP multi-hop peer with no local address
therefore shares the pinned `multi-hop-session` to the same peer in the same
network instance, and a BGP peer with no
interface leaf shares the OSPF session to a global neighbor that `Canonical`
could not place on one link.

The same recompute gives a session shared over several local addresses the
rest of what it owes its current clients:

| What | Rule |
|------|------|
| First packets it takes | One index per address a client pinned, and one with no local address while any client named none, whoever created the session: the neighbor of such a client can send to any address of the link (`firstPacketIndexes`, RFC 5881 §3) |
| Address it sends from | The best of: the address a client pinned; the newest one derived for a client that named none; none, where a client named none, and the kernel chooses (`sourceChoices`). Never an address only a departed client brought. `show bfd` prints the one the last packet left from |
| A refused address | `transmitLocked` sends the same bytes from the next choice, and warns under the packet kind `control-source` until the best one is accepted. Each packet tries the best one first. A session whose every client pinned has no other choice, so the send fails: from another address the neighbor could take the packet for another session's (RFC 5883 §4.1) |

The source can change while the session is Up. RFC 5880 §6.3 says "the source
address field can change" once the discriminators are known, and FRR 10.5.3
(`ptm_bfd_sess_find`) and BIRD (`bfd_rx_hook`) look such a packet up by Your
Discriminator alone.

A neighbor that runs one session per address of ours, as FRR and BIRD do, then
has two sessions to the one Ze shares. Only one of them can come Up. The other
keeps sending Down with Your Discriminator zero, which must not take the session
Down: while Up, a first packet whose My Discriminator is not the known one, and
which was sent to another local address than the known session sends to, is
dropped (`fromAnotherRemoteSession`) and counted in
`ze_bfd_first_packets_ignored_total`. This departs from RFC 5881 §3, which
associates every such packet with the session: `standards/rfc/short/rfc5881.md`,
"First-Packet Rule", gives the reason and the cost. The same packet sent to
the same address is a neighbor that restarted, and is taken. One that restarted
and also moved to another address of ours is heard after a Detection Time, which
the dropped packets do not extend. FRR
drops every first packet of a session that is not Down, and BIRD every one with
another My Discriminator while Up, so Ze drops less than either.

The rule acts only while Up. Before that Ze takes the packets of both of the
neighbor's sessions, so both can learn Ze's discriminator and come Up. Ze then
answers the one it heard last, because RFC 5880 §6.8.6 selects a session by a
nonzero Your Discriminator whatever its sender, until one of the two times out.
If that one was also the last one heard, its Down packet takes the shared session
Down once and the handshake starts again. The interop scenario
`bfd-shared-two-addresses-frr` counts those transitions over several starts.

A session is keyed by what its creator named (`NamedKey`). `Loop.entries` holds
them all, and `Loop.sessions` finds one by that key. Where several live sessions
match a request, the one already holding a client that named exactly the same
is chosen, so two clients naming no address are never split over two sessions.
An edit that pins the derived address of a `single-hop-session`, or unpins it,
keeps its full key and can name another session: `UpdateSession` then answers
`ErrSessionMoves`, and `applyPinned` releases the session and asks again.

Two cases are not joined, and each gives the under-specified client its own
session. A link-local peer with no link matches only a session that names no
link either, because RFC 4007 §6 lets `fe80::1` be in use on two links. A
request that could mean two live sessions, such as two pinned local addresses to
one multi-hop peer, is not merged onto one of them by a guess. Both are listed
in `standards/rfc/short/rfc5882.md`, under "Multiple Control Protocols (Section 4.4)",
where the conformance ledger reads them.

One session carries one authentication configuration and one set of timers.
The timers are those of the client whose request gives the shortest Detection
Time: the smallest Detect Mult times Required Min RX, then the smallest Detect
Mult times Desired Min TX, then the profile name, then an active client before
a passive one, echo before none and the shorter echo interval, and last the
client's local address and interface (`fasterTie`), so the order clients joined
in never decides. They are recomputed whenever a client joins, leaves or edits
its request (`retimeLocked`, owner decision of 2026-10-12 after RFC 5882 §4.1:
"It is generally useful to choose the parameters resulting in the shortest
Detection Time"). An Up session takes a timer change through a Poll Sequence
(`Machine.ApplyTimers`, RFC 5880 §6.8.3): an increase of Desired Min TX keeps
the old transmit interval, and a reduction of Required Min RX keeps the old
Detection Time, until the Final; a change made while a Poll is in flight waits
for it to settle. The same recompute gives the session the fastest client's
role and echo interval (`Machine.ApplyRole`, RFC 5880 §6.1 and §6.8.7: only a
session that knows no remote discriminator changes what it sends;
`Machine.ApplyEcho`, RFC 5880 §6.8.13: the advertised Required Min Echo RX
Interval and the echo cadence change at once). At each apply the bfd plugin
re-resolves, against the new
profiles, the request of every client of every loop that named a profile
(`runtimeState.reprofileClients`, `Loop.Reprofile`): a BGP peer, an OSPF interface, a static route
next-hop or a pinned session asks once, naming only its profile, so this is how
a profile edit reaches it, in place, keeping the session's discriminator. The
clients of one session are edited together, all or none
(`reprofileEntryLocked`): when their edited requests no longer agree on one
authentication, the session keeps every request and its authentication, and the
apply fails with `ErrAuthMismatch` naming the two profiles. A pinned session
also takes its whole new request through `Loop.UpdateSession`, which refuses a
change of authentication while another client of the session, naming another
profile or none, runs the current one. A commit is all or nothing, and the
engine sends no rollback to a plugin whose own apply failed, so a failed apply
undoes itself (`runtimeState.commitConfig`): it applies the config the plugin
ran before, which unpublishes the refused profiles and returns every client to
the request it held. An accepted apply keeps that config for
`runtimeState.rollbackConfig`, the plugin's `OnConfigRollback` handler, which
runs when another participant's apply fails. A commit that sets `bfd { enabled
false; }` is published at once, so no client gets a new session, but the loops
keep running until the transaction commits (`OnConfigCommitted`,
`runtimeState.committedConfig`). Stopping a loop closes the subscription of every
protocol client holding a session on it, and a BGP peer or static route asks
again only at its next Established or route change, so a disable rolled back
after its loops stopped would have left those clients without BFD. A client
whose subscription closes forgets that session itself, so its next start asks
the service again: a BGP peer reports no live session and its FSM takes
BfdAdminDown (`Peer.endVanishedBFDSession`; draft-ietf-idr-bgp-bfd-strict-mode
Section 4, Event 35), a static next-hop is active again and untracked
(`routeManager.endVanishedBFDSession`), and an OSPF client detaches
(`detachBFDClient`). None of them treats it as a path failure. Such a
disable no longer commits while a protocol client opts in: each client's
verify asks `api.CheckOptIns` with the candidate bfd section, and the bfd
plugin's `checkClientsEnabled` refuses a candidate with no bfd section or with
`enabled false`, naming every BGP peer, static next-hop and OSPF interface
still opting in. The deferral still covers pinned sessions and a disable rolled
back for another participant's failure. A stop still
deferred when the next apply arrives belongs to a transaction that committed,
and runs before that apply. A client whose authentication differs from a live session's (Auth Type, Key
ID, Meticulous flag or secret, or authentication on one side only) is refused
with `ErrAuthMismatch` at both join arms (`joinAuthCheck`), so it gets no
session rather than a second one, and it never runs on an authentication it did
not ask for (RFC 5880 §6.7, RFC 5882 §10.2). A released session holds no client,
so a request that revives it, by its exact key or by a shared join, gives it the
request's authentication. Each client logs the refusal; `docs/guide/bfd.md`,
"Session sharing", says what each one then does. `joinAuthCheck` wraps
`ErrAuthMismatch` with the case it met and the fix for that case
(`authMismatchCase`). The engine does not know which protocol a client is, and
any client may opt into BFD with no profile (bare `bfd { }`), so each case an
unprofiled client can reach names a fix that works for that client. The entry
records which profile its authentication came from (`sessionEntry.authFrom`,
set at creation and by every `replaceAuth`), so a client that names that same
profile with different authentication is told the profile was edited since the
session was built, and that only a release by every client applies the edit:
the profile was edited or removed after every client naming it had released
the session, since an edit a client of the session refuses is not applied. The
engine also asks the bfd plugin whether that profile still resolves to the
session's authentication, through the `engine.ProfileAuth` lookup each loop
gets from `loopFor` (`runtimeState.profileAuthFor`, built for the loop's hop
mode and read under the lock every `EnsureSession` caller holds), so it never
imports the config. Only while it does, and while the loop's hop mode may still
use it (`permitsMode`), may a refusal name it; once it is edited, removed, or
made one the mode refuses, every refusal names the release. No fix a refusal names edits a profile, because an edit reaches
every client naming that profile, on any neighbor.

<!-- source: internal/component/bfd/api/session_identity.go -- Canonical, canonicalMultiHop, NamedKey -->
<!-- source: internal/component/bfd/transport/udp.go -- ingressInterface -->
<!-- source: internal/component/bfd/session_identity.go -- connectedLinks, vrfMembership -->
<!-- source: internal/component/bfd/engine/shared_session.go -- sharedEntryLocked, sharesSession, joinedKey, settleClientsLocked, editMovesLocked -->
<!-- source: internal/component/bfd/engine/local_address.go -- sourceChoices, transmitLocked, firstPacketIndexes, reindexLocked, fromAnotherRemoteSession -->
<!-- test: internal/component/bfd/engine/derived_local_test.go TestDerivedLocalSharesThePinnedSession, TestDerivedLocalTakesAFirstPacketToThePinnedAddress -->
<!-- test: internal/component/bfd/engine/local_address_test.go TestFirstPacketToTheDerivedAddressOfAJoiningClient, TestRefusedPinFallsBackToTheAddressOfAnotherClient, TestUpSessionIgnoresTheFirstPacketOfAnotherSessionOfThePeer, TestNextPinSharesTheSessionItsCreatorLeft -->
<!-- test: internal/component/bfd/engine/local_address_limits_test.go TestNeighborThatMovedIsHeardAfterADetectionTime, TestRefusedAddressIsPutInWordsOnlyForTheLoggedRefusal, TestSessionsRemovedInOneTickLeaveTheFirstPacketIndex, TestContainedPanicNamesTheSessionByItsFixedKey -->
<!-- source: internal/le/interoplab/bgp/check_bfd_shared_addresses.go -- checkBFDSharedAddresses -->
<!-- test: internal/component/bfd/pinned_local_edit_test.go TestPinningTheDerivedLocalLeavesASharedSession -->
<!-- test: internal/component/bfd/derived_local_auth_test.go TestAuthJoinRefusedWhenAnotherLocalIsDerived -->
<!-- source: internal/component/bfd/engine/shared_session.go -- retimeLocked, fastestRequest, fasterTie, UpdateSession, Reprofile, reprofileEntryLocked -->
<!-- source: internal/component/bfd/bfd.go -- reprofileClients -->
<!-- source: internal/component/bfd/config_tx.go -- commitConfig, rollbackConfig, committedConfig, settleDeferredStop -->
<!-- test: internal/component/bfd/commit_rollback_test.go TestDisableRolledBackKeepsProtocolClientSession -->
<!-- source: internal/component/bfd/session/timers.go -- ApplyTimers, ApplyRole, ApplyEcho, applyPendingTimersLocked -->
<!-- source: internal/component/bfd/engine/auth_join.go -- joinAuthCheck, authMismatchCase, sourceCurrent, SetProfileAuth, sharedAuthLocked, replaceAuth -->
<!-- source: internal/component/bfd/bfd.go -- loopFor, runtimeState.profileAuthFor -->

### Discriminator allocation

Discriminators are 32-bit unsigned, must be unique among all BFD sessions on the
system (RFC 5880 §6.3), and zero is reserved. All loops of the plugin share one
`engine.Discriminators`, so two network instances never use one number. It walks
a counter, skipping zero on wrap and each number in use. After 2³² attempts it
returns `ErrDiscriminatorSpaceExhausted`. The walk is O(N) in live session
count, which only matters at session creation time and is bounded by config. A
number is in use until its session is removed or its loop stops, so a released
session keeps it for its Detection Time.

<!-- source: internal/component/bfd/engine/discriminators.go -- Discriminators, take, giveBack -->
<!-- source: internal/component/bfd/engine/engine.go -- SetDiscriminators, allocateDiscriminatorLocked -->
<!-- test: internal/component/bfd/engine/rfc5880_sockets_test.go TestDiscriminatorsAreUniqueOverLoops -->
<!-- test: internal/component/bfd/rfc5880_instance_sockets_test.go TestEveryLoopSharesOneAllocator -->

### Lock order

The `Loop` has two mutexes: `mu` for the session registry and `subsMu` for
the subscriber registry. Lock order is `mu → subsMu`; the reverse is
forbidden. The lock of `Discriminators`, which all loops share, is a leaf below `mu`. The express loop holds `mu` while calling into the session FSM,
which calls `notify` which briefly takes `subsMu` to read the subscriber
list. Subscriber delivery happens outside `subsMu` via a non-blocking
capacity check (`trySendStateChange`) so a slow consumer cannot stall the
loop.

Several goroutines write to a subscriber channel: the express loop, the callers
of `Shutdown`, `Enable`, `ReleaseSession` and `EnsureSession`, and
`Loop.subscribe`. Each holds `mu`.
`Loop.subscribe` takes both locks in the same `mu → subsMu` order and, inside
them, enqueues the session's current state and appends the channel to the
registry. Both halves are needed: the snapshot is what lets a client that joins
an already-Up session learn the state at all, since `EnsureSession` on an
existing key only bumps a refcount, and doing them together is what stops a
transition landing in the gap and being written to a subscriber list the new
channel is not yet in.

`mu` is what makes the `len/cap` precheck race-free: only one writer runs at a
time, and a reader can only make room.

<!-- source: internal/component/bfd/engine/engine.go -- Loop, subscribe, makeNotify, trySendStateChange -->

### Releasing a session

When the last client calls `ReleaseSession`, its subscriber channels are
closed at once. A session that never received a Control packet is then removed
from the session map, the discriminator index and the first-packet index. A
session that did receive one is kept: RFC 5880 §6.8.1 says its state "MUST be
preserved for at least one Detection Time (see section 6.8.4) subsequent to
the receipt of the last BFD Control packet, regardless of the session state".
The entry is marked released and moved to `AdminDown`, stays in every index so
the peer's packets still match it, and sends AdminDown Control packets for its
AdminDown window (below). Each `tick` compares the time against
`LastReceived() + DetectionInterval()` and against `AdminDownTransmitEnd()`,
and removes the entry once both are reached (`retireReleasedLocked`). The
deadline is read at each tick, so a packet that still arrives from the peer
restarts it. While it is kept, a released session appears in the engine
snapshot (`snapshot.go`) in `AdminDown`.

### Transmitting in AdminDown

RFC 5880 §6.8.16: "BFD Control packets SHOULD be transmitted for at least a
Detection Time after transitioning to AdminDown state in order to ensure that
the remote system is aware of the state change." Every entry into `AdminDown`,
through `Shutdown` or through the last `ReleaseSession`, sends a packet at once
and sets `Machine.AdminDownTransmitEnd` to the transition time plus three
Detection Times (`adminDownTransmitDetectionTimes`). The Detection Time is the
longer of two: the local one (§6.8.4), and the one the remote system derives
from our packets, `bfd.DetectMult` times the transmission interval, read after
the one-second floor for a session that is not Up. Until then `tick` sends
Control packets with State `AdminDown` and the diagnostic set, at the normal
jittered cadence. After it the session is silent. Echo packets stop at the
transition, because echo is sent only in `Up` (§6.8.9).

Why three: the SHOULD sets one Detection Time as the floor, and the next
sentence of §6.8.16, "BFD Control packets MAY be transmitted indefinitely after
transitioning to AdminDown state in order to maintain session state in each
system", leaves anything longer to the implementer. One Detection Time is
exactly the span in which the peer would declare the session down on its own,
so losing the few packets it holds lets the peer read an administrative
shutdown as a path failure. Three Detection Times carry the state change
through a run of lost packets, and stopping afterwards keeps a session nobody
wants from transmitting for ever (owner decision, 2026-09-30).

<!-- source: internal/component/bfd/session/fsm.go -- AdminDown, AdminDownTransmitEnd -->

A client that asks again for a released session's exact key before it is
removed revives it (`reviveReleasedLocked`): the same session leaves
`AdminDown` for `Down`, keeps its discriminator, `bfd.RemoteDiscr`, the remote
timing parameters and its last receive time ("This preserves timing parameters
in case the session flaps", §6.8.1), and takes the new request's role, Detect
Mult, configured intervals and authentication (`Machine.Reconfigure`). A
changed Required Min RX Interval starts a Poll Sequence (§6.8.3). A client that
joins it through RFC 5882 §4.4 sharing revives it with the timers it had and
the joining client's authentication (`sharedAuthLocked`).
Sharing counts live sessions first (`sharedEntryLocked`): a released session is
joined only when no live session matches the request, so a session kept for
its Detection Time never makes a request that matches one live session
ambiguous.

<!-- source: internal/component/bfd/engine/engine.go -- ReleaseSession, retireReleasedLocked, reviveReleasedLocked -->
<!-- source: internal/component/bfd/engine/shared_session.go -- reviveLocked, detachClientLocked, sharedEntryLocked -->
<!-- source: internal/component/bfd/engine/loop.go -- tick -->

### What a state change tells a client

`api.StateChange` carries the session key, the new state, the local
diagnostic, the moment the engine stamped it, and three fields that answer
questions the state itself cannot.

| Field | The question it answers |
|-------|-------------------------|
| `Initial` | is this the state the session already held when I subscribed, or a transition into it? |
| `RemoteAdminDown` | was the NEIGHBOR's own session state AdminDown at this change? |
| `Previous` | which state did the session leave? The zero value means unknown |

`RemoteAdminDown` exists because `StateDown` otherwise answers two opposite
questions with one value. RFC 5880 §6.8.6 records a neighbor's AdminDown as a
local Down with diagnostic "neighbor signaled session down", and a neighbor
signaling plain Down to an Up session sets that same diagnostic, so state and
diagnostic together separate nothing. RFC 5882 §4.2 then asks for opposite
reactions: a client takes no control protocol action when the session goes Up
to Down because the remote system indicates AdminDown, and §4.2.1 asks it to
signal the lack of connectivity on every other Up to Down transition.

The engine reads the answer from `bfd.RemoteSessionState`, which
`session.Machine` maintains to run its own state machine. False is the safe
default: a client that does not read the field acts on the path failure.

One event is no transition. RFC 5880 §6.8.6 leaves a Down session in Down when
the neighbor signals AdminDown, but RFC 5882 §4.1 says the adjacency then "MUST
be allowed", and a strict BGP session can be waiting for BFD at that moment. So
on the first AdminDown packet the engine sends the Down again, with
`RemoteAdminDown` set and the time of the entry into Down. The transition
history and the metrics do not count it. The opposite change is never sent this
way: no client waits to learn that a neighbor left AdminDown.
<!-- source: internal/component/bfd/engine/engine.go -- publishRemoteAdminDownLocked -->
<!-- source: internal/component/bfd/engine/loop.go -- handleInbound -->

A subscriber that is eight changes behind loses the oldest queued change. The
engine logs a warning at most once a minute per session, and the rest at Debug,
because the neighbor's packets drive the changes. Three things hold for a client, also when it reads while
the engine publishes:

- It reads the changes in order. The engine takes one change out of a full channel
  and never puts one back.
- It gets the newest change.
- It learns that the path failed. When the discarded change was a path failure, the
  newest change carries `MissedPathFailure`, and `PathFailed` answers true for it
  whatever its state is. If that change is discarded too, the fact moves on again.
  Several failures can arrive as one, and later than they happened.

The snapshot is discarded like any other change, so the first value a slow client
reads can be a transition. A client never works out the previous state from the
last change it read. It asks `PathFailed` before it looks at the state.
<!-- source: internal/component/bfd/engine/engine.go -- publishLocked, warnClientBehindLocked, discardOldest -->
<!-- source: internal/component/bfd/api/events.go -- MissedPathFailure -->
<!-- source: internal/component/bgp/reactor/peer_bfd.go -- runBFDClient, runBFDSubscriber -->

### When a Down closes an adjacency

BGP in Established and OSPF with a full neighbor act on a Down only when the BFD
session was Up before it. Both ask `api.StateChange.PathFailed`. The static-route
tracker does not: it uses a next hop only while its BFD session is Up.

| The session goes from | To | BGP in Established | OSPF, neighbor Full |
|-----------------------|----|--------------------|---------------------|
| Up | Down | closes with Cease / BFD Down | neighbor down |
| Up | Down, caused by the neighbor's AdminDown | nothing | nothing |
| Init | Down | nothing | nothing |
| AdminDown | Down | nothing | nothing |
| unknown | Down | as from Up | as from Up |

AdminDown to Down is what an operator causes by removing `shutdown true`. Init to
Down is a handshake that did not complete. Neither says that a working path was
lost.

A strict BGP session that is not Established yet does act on Init to Down and
AdminDown to Down: Sections 8.5.2 and 8.6.2 of draft-ietf-idr-bgp-bfd-strict-mode
close it. In OpenSent it waits for that handshake. In OpenConfirm it waits no
longer, also when an AdminDown released it, and it closes all the same.

In Established Ze follows RFC 5882 and not the draft. Section 8.7.2 of the draft
closes the session on every BfdDown event, and its Section 4 defines that event
as any move to Down. RFC 5882 §3.3 says that the transitions of a BFD session
that is coming up "SHOULD NOT cause a connectivity failure notification to the
clients", and §4.2.1 asks for an action "when a BFD session transitions from Up
to Down". An Established BGP session has already exchanged messages over the
path, so a BFD session that never came up is no evidence against it. If the path
does fail, the BGP hold timer closes the session. With a negotiated hold time of
zero there is no hold timer, and BFD protects the session only once it is Up.
<!-- source: internal/component/bfd/api/events.go -- PathFailed, PreviousState -->
<!-- source: internal/component/bgp/reactor/session_bfd_strict.go -- handleBFDBringUpFailure -->
<!-- source: internal/plugins/ospf/bfd_client.go -- runBFDSubscriber -->

<!-- source: internal/component/bfd/api/events.go -- StateChange -->
<!-- source: internal/component/bfd/session/session.go -- RemoteState -->

### Timer arithmetic

Per RFC 5880 §6.8.4, detection time is computed using the **remote**
multiplier and the negotiated RX rate:

```
detect_time = remote_DetectMult × max(local_RequiredMinRx, remote_DesiredMinTx)
```

A common bug is using the local multiplier; `DetectionInterval` in
`session/timers.go` carefully uses `RemoteDetectMult` and falls back to the
local value only before the first packet has been received. All time math
runs in microseconds because RFC 5880 expresses every interval in
microseconds; converting to milliseconds anywhere on the hot path produces
sessions that run 1000× off-rate.

<!-- source: internal/component/bfd/session/timers.go -- DetectionInterval, TransmitInterval -->

### Slow start and Poll/Final

Sessions Init at the slow-start floor (1 second TX) regardless of the
configured operating interval, per RFC 5880 §6.8.3. Once the FSM reaches
`Up`, `onStateChange` initiates a Poll Sequence to switch to the configured
fast intervals. The Poll bit stays set on outgoing packets until the peer
replies with `F=1`, at which point `Receive` clears `PollOutstanding`.
Every entry into a state other than `Up`, `AdminDown` included, restores
the 1 second floor, and clears the echo slow-down flag so the engine's
`ClearEchoSchedule` cannot put the configured sub-second value back.
When restoring the floor changes `bfd.DesiredMinTxInterval` (a session that
ran below 1 second in `Up`), `onStateChange` starts a Poll Sequence for that
change as well: RFC 5880 §6.8.3 says a change to either interval MUST
initiate a Poll, with no exception for leaving `Up`. A Poll left outstanding
from `Up` is discarded on entry to `Down` before the new one is raised.

The detection deadline is cleared after a detection-time fire so subsequent
ticks do not see a stale past time. RFC 5880 §6.8.1 clears `bfd.RemoteDiscr`
when a Detection Time passes without a valid packet, in every state. From
`Init` or `Up` that is the detection-driven Down. A peer-signaled Down keeps
the discriminator, because the peer is still reachable, and `CheckDetection`
clears it only if the peer then stays silent for a Detection Time.

`ForgetSilentPeer` clears `bfd.AuthSeqKnown` when no packet was accepted for
twice the Detection Time (RFC 5880 §6.8.1), so the next packet may carry any
Sequence Number. `tick` calls it for every session, in every state. Three rules
hold:

- The silence is counted from the last packet that `Receive` accepted, or from
  the creation of the session when there is none. A packet that fails
  authentication or lies outside the window does not count. If it did, a peer
  that counted on over a cut path would hold its own window shut.
- Only `tick` clears the number. `Verify` keeps the number that a first packet
  sets, also when the digest of that packet is wrong (RFC 5880 §6.7.3).
- `tick` clears it again at every pass while the silence lasts. A forged packet
  after the silence therefore holds a window for one `PollInterval` at most.

<!-- source: internal/component/bfd/session/timers.go -- Machine.ForgetSilentPeer -->
<!-- source: internal/component/bfd/auth/meticulous.go -- SeqState.Forget -->
<!-- source: internal/component/bfd/engine/loop.go -- Loop.tick -->
<!-- source: internal/component/bfd/engine/rfc5880_silent_peer_test.go -- TestAuthSeqKnownEndsAfterSilence, TestDroppedPacketsDoNotHoldTheWindow -->

A Passive session transmits only while `bfd.RemoteDiscr` is nonzero (RFC 5880
§6.8.7). `transmitPermitted` gates every place that arms the TX deadline, so
a Passive session whose discriminator was cleared falls silent until the peer
speaks again.

When a received packet changes `bfd.RemoteMinRxInterval`, `Receive`
recalculates the transmit interval and moves the pending TX deadline
(`rescheduleTxLocked`, RFC 5880 §6.8.3 and §6.8.7). The deadline becomes the
previous transmission plus the new interval, with the jitter drawn for that
packet scaled to it. A reduction that has already elapsed fires on the next
tick, and an increase delays the next packet. An immediate send that a state
change asked for is left alone. Reverting the echo slow-down lowers
`bfd.DesiredMinTxInterval` and moves the pending deadline the same way
(`revertEchoSlowdownLocked`). An increase made while Up waits for its Poll
Sequence, as RFC 5880 §6.8.3 requires: before the echo slow-down or the Up
transition raises `bfd.DesiredMinTxInterval`, `holdDesiredMinTxLocked` keeps
the value in force, and the transmit interval is computed from that held value
(`desiredMinTxInForceUs`) until the Final arrives. `Receive` then releases the
hold and moves the pending deadline to the raised interval
(`releaseDesiredMinTxLocked`), and leaving Up drops the hold too. A decrease is
never held. `AdvanceTxWithJitter` records the interval each wait was drawn
from, and `rescheduleTxLocked` rescales against that record.
<!-- source: internal/component/bfd/session/timers.go -- desiredMinTxInForceUs, holdDesiredMinTxLocked, releaseDesiredMinTxLocked -->

Only one Poll Sequence runs at a time. The echo slow-down and its revert
each need a Poll, and the engine asks for the slow-down on the first echo
tick after `Up`, while the Up Poll is usually still outstanding. RFC 5880
§6.8.3 gives three ways to order two such changes, and ze takes the third:
after the Final that ends a Poll, a Control packet with F clear must arrive
before another Poll starts. `Receive` tracks that wait (`pollSettling`), and
`ApplyEchoSlowdown` and `revertEchoSlowdownLocked` return without changing
anything while a Poll is outstanding or settling (`pollSequenceIdle`). The
engine calls both on every echo tick, so the deferred change lands on the
first tick after the peer's next periodic packet. Its two interval changes
then ride one Poll packet.

When a received packet changes Required Min Echo RX Interval, `Receive` moves
the pending echo deadline to the previous echo plus the new `EchoInterval`
(`rescheduleEchoLocked`, RFC 5880 §6.8.9). A raised floor delays the next
echo, and a lowered one brings it forward.

A packet with `Your Discriminator` zero is discarded when its own State field
is `Init` or `Up` (RFC 5880 §6.8.6). The local state does not enter into it:
a restarted peer sends `Your Discriminator` zero with State `Down`, and that
packet takes a live session Down.

<!-- source: internal/component/bfd/session/fsm.go -- onStateChange -->
<!-- source: internal/component/bfd/session/timers.go -- CheckDetection -->
<!-- source: internal/component/bfd/session/timers.go -- rescheduleTxLocked -->
<!-- source: internal/component/bfd/session/timers.go -- revertEchoSlowdownLocked -->
<!-- source: internal/component/bfd/session/timers.go -- pollSequenceIdle, ApplyEchoSlowdown, rescheduleEchoLocked -->
<!-- source: internal/component/bfd/session/timers.go -- transmitPermitted -->
<!-- source: internal/component/bfd/session/fsm.go -- Receive -->

### Memory lifecycle

| Stage | Pool | Notes |
|-------|------|-------|
| RX (UDP transport) | Per-`UDP` instance: 16-slot ring of 128-byte buffers, allocated once at goroutine start. Slot release closures are pre-built and indexed by slot — zero per-packet alloc. |
| RX (loopback transport) | `packet.Acquire()` per send; the receiver's `Inbound.Release` calls `packet.Release`. |
| TX | `packet.Acquire()` per outgoing packet; `defer packet.Release(pb)` returns it. |
| Parsing | `ParseControl` returns a `Control` value; no escape, no alloc. |
| Session FSM | All state lives on `Machine` which is heap-allocated once at session creation. Mutations are in place. |

The `packet.Buf` type wraps `*[]byte` so the same pointer round-trips through
`sync.Pool`'s `Get`/`Put` without escaping a fresh slice header per release.
The benchmark `BenchmarkRoundTrip` measures **0 B/op, 0 allocs/op** at ~60
ns/op for the full Acquire → WriteTo → ParseControl → Release cycle.

<!-- source: internal/component/bfd/packet/pool.go -- Buf, Acquire, Release -->
<!-- source: internal/component/bfd/transport/udp.go -- readLoop -->
<!-- source: internal/component/bfd/packet/bench_test.go -- BenchmarkRoundTrip -->

## Wire format

A BFD Control packet is 24 bytes mandatory plus an optional authentication
section. The fields are documented in `standards/rfc/short/rfc5880.md` Section 4.1.
The codec emits and accepts the literal RFC layout in network byte order.

The reception procedure (Section 6.8.6) is implemented as a straight-line
ladder of structural checks (`packet.ParseControl`), followed by the FSM
transition table (`session.applyTransitionLocked`). Every reject path returns
a typed error so a fuzz harness can assert that no malformed input slips
through; `FuzzParseControl` and `FuzzParseAuth` cover this.

<!-- source: internal/component/bfd/packet/control.go -- ParseControl reception checks -->
<!-- source: internal/component/bfd/session/fsm.go -- applyTransitionLocked -->
<!-- source: internal/component/bfd/packet/fuzz_test.go -- fuzz harnesses -->

## Remaining gaps

The remaining implementation and verification gaps are:

| Gap | Required for | Notes |
|-----|--------------|-------|
| Demand mode | RFC 5880 §6.6 (rarely deployed) | Skipped intentionally |

## Stage 2 complete (production transport hardening)

Stage 0 (skeleton, commit `e5a4add9`), Stage 1 (lifecycle wiring), and
Stage 2 (transport hardening) are all merged. The production path is now:

| Layer | File | Responsibility |
|-------|------|----------------|
| Transport open | `internal/component/bfd/transport/udp.go` | `net.ListenConfig.ListenPacket` with a Control callback that invokes `applySocketOptions`. |
| Socket options | `internal/component/bfd/transport/udp_linux.go` | `IP_RECVTTL`, `IP_TTL=255`, `SO_BINDTODEVICE` (Linux only). |
| Packet recv | `internal/component/bfd/transport/udp.go` -- `readLoop` | `ReadMsgUDPAddrPort` + `parseReceivedTTL` populate `Inbound.TTL`. |
| TTL gate | `internal/component/bfd/engine/loop.go` -- `passesTTLGate` | RFC 5881 §5 single-hop TTL=255 and RFC 5883 §5 multi-hop min-TTL. |
| Jitter | `internal/component/bfd/engine/engine.go` -- `applyJitter` | RFC 5880 §6.8.7 [0, 25%) reduction, clamped [10%, 25%) when `detect-multiplier=1`. |
| Device choice | `internal/component/bfd/bfd.go` -- `resolveLoopDevices` | Per-loop `SO_BINDTODEVICE` target derived from pinned sessions. |
| Subnet check | `internal/component/bfd/transport/udp.go` -- `Send`, `egressLink.reaches`, `egressLinkOf` | RFC 5881 §6 addressing. Every single-hop packet whose session names an interface, on any socket, is checked against the subnets of that interface's addresses: a peer on none of them fails the send with `errUDPOffSubnet` and nothing is written. A point-to-point interface (`IFF_POINTOPOINT`) and an IPv6 link-local peer (fe80::/10) pass, the first because the rule is stated for a multiaccess network, the second because it is on the link by its scope. An IPv4 link-local peer (169.254.0.0/16) gets no exemption: it carries no zone, the interface need not hold a 169.254 address, and a gateway route can take it off the link, so it must sit in one of the interface's subnets like any IPv4 peer. The subnets are cached per interface name and re-read after `ifNameTTL` (30 s), so an address that is removed is seen within that window. A packet that a cached answer refuses makes `Send` read the interface again and judge the packet once more, so an address that is added is seen by the next packet. An index that the kernel refuses is read again for the packet after it. `forgetEgress` allows one such read for each interface in 500 ms (`egressRereadMin`), because a session can be refused on every packet, and a peer can cause sends. The config is not checked at verify: the peer is refused at send time only. |
| Send failure report | `internal/component/bfd/engine/problems.go` -- `warnSendFailedLocked`, `clearSendWarning`, `clearSendWarnings`, `sendFailedFix` | A packet the transport refuses (off-subnet peer, unresolvable interface, a source address the host does not hold) is counted in `ze_bfd_send_failures_total{mode,packet}` and recorded per packet kind (`sendKind`: `control` from `sendLocked`, `echo` from `sendEchoLocked`, `echo-reflect` from `reflectEchoLocked`, an echo of the peer's the echo transport could not send back, and `control-source` from `transmitLocked`, a Control packet refused from the session's best local address and then sent from another). The first refusal of each kind, and the first after each `sendWarnInterval` (1 min), is logged at Warn under `doctor-bfd-send-failed` with the kind's problem (the peer's Detection Time passes; Echo Function Failed here; the peer's echo function fails), the peer, interface, VRF, mode, local discriminator, reason and fix, and raised as a warning on the report bus under a subject naming the session and the kind; the rest go to Debug. The fix is `ze show interface | limit name <interface> | extensive` for a session bound to an interface, else `ze show bfd \| limit address <peer>`. A send of the same kind that lands clears that kind's raise and keeps its window (`sendRecord`: `warnAt`, `failedAt`, `raisedAt`), and the entry's removal and its loop's stop clear every kind. |
| Quiet expiry | `internal/component/bfd/engine/problems.go` -- `expireQuietWarnings`; `internal/component/bfd/engine/loop.go` -- `tick`, `warningQuiet` | A raised warning whose failures stopped has nothing left to clear it: a peer that failed authentication and fell silent sends nothing that verifies, an echo that stopped when the session left Up never lands, a peer that stopped echoing leaves no reflection. The existing periodic `tick` therefore calls `expireQuietWarnings` for every session, which withdraws the authentication raise once `authFailedAt`, and a send kind's raise once its `failedAt`, is `warningQuiet` (two windows, 2 min) old. A failure that goes on refreshes that time on every packet, so it stays raised. No timer or goroutine is added. |
| Auth failure log | `internal/component/bfd/engine/problems.go` -- `warnAuthFailedLocked`, `clearAuthWarning`, `resetAuthWarning` | A received Control packet that fails authentication is dropped (RFC 5880 §6.8.6) and counted in `ze_bfd_auth_failures_total`. Anyone who knows the discriminator can send one, so the first failure of a session, and the first after each `sendWarnInterval`, is logged at Warn under `doctor-bfd-auth-failed` (peer, interface, VRF, mode, local discriminator, the check that failed, and the profile whose auth must match the peer's) and raised as a warning on the report bus; the rest go to Debug. The secret is never logged. A packet that verifies clears the raise and keeps the window (`authWarnAt`; the raise is tracked apart, in `authRaisedAt`), so bad packets interleaved with the peer's good ones give one Warn, one raise and one clear per window, never one per packet. `replaceAuth` changing the session's authentication, the entry's removal and its loop's stop clear the raise and restart the window, and the quiet expiry below withdraws a raise whose failures stopped. |
| Unsaved auth sequence | `internal/component/bfd/auth/persist.go` -- `SeqPersister.flushIfChanged`, `Close`; `internal/component/bfd/engine/problems.go` -- `closeAuth`, `reportSeqUnsaved` | A Meticulous session that persists its TX sequence (RFC 5880 §6.7.3) writes it to the state store from the persister's writer goroutine. The first failed write of each run of failed writes is logged at Warn under `doctor-bfd-auth-seq-unsaved` (peer, VRF, mode, the store's error, the effect on a restart, fix `ze doctor`) and raised as an error event; the failure stays latched until a write lands. `Close` answers the latched failure, and `closeAuth`, the one close path of `Loop.Stop`, `removeEntryLocked` and `replaceAuth`, logs and raises it the same way. |
| Report bus | `internal/component/bfd/engine/engine.go` -- `IssueReporter`, `SetIssueReporter`; `internal/component/plugin/issuequeue/queue.go` -- `Queue` | The engine raises and clears through the loop's `IssueReporter`, never `internal/core/report`, because the plugin may run forked and a forked process's bus is a copy the daemon never reads. `runBFDPlugin` starts one plugin report queue (`issuequeue.Start`) over the SDK plugin (`RaiseIssue`, `ClearIssue`) and `loopFor` installs it on every loop, so the plugin in the daemon and the forked plugin report alike; the queue's method set is `IssueReporter`'s, so no adapter sits between them. The express loop never waits for the daemon: each report enters a queue of 256 that one worker drains, a full or stopped queue refuses the report, and the Warn line carries `report=queued` or the `report-error`. A report the daemon refuses is logged at Warn under its code by the engine's callback. The queue stops after every loop, sending what was queued within one three-second deadline (`docs/architecture/doctor-and-health-checks.md`, "Recent events"). |
| Failed opening of sockets | `internal/component/bfd/engine/sockets.go` -- `Loop.OpenSockets`; `internal/component/bfd/bfd.go` -- `loopFor` | When the echo socket fails to bind, `Loop.OpenSockets` stops the control socket it opened and returns both failures joined, so its caller sees a control socket that failed to close. The loop then has no socket. `loopFor` stops that loop and keeps none, so the commit is refused. |
| Egress link | `internal/component/bfd/transport/udp.go` -- `Send`, `pinsToLink`, `egressLinkOf` | RFC 5881 §6 one-hop path. A single-hop socket bound to no device (the loop's default-VRF sessions name several interfaces, or one names none) sends each packet with an `IP_PKTINFO` / `IPV6_PKTINFO` control message carrying the session interface's ifindex (`pktinfoPin`, `udp_linux.go`), so a more specific route to the peer over another link is not taken. A device-bound socket, a multi-hop socket, a zoned link-local destination and a session naming no interface carry no ifindex. An interface that does not resolve fails the send rather than routing it. Off Linux no control message is built. |
| Source address | `internal/component/bfd/engine/loop.go` -- `sendLocked`; `internal/component/bfd/transport/udp.go` -- `Send`, `sendControl` | RFC 5883 §4.1: two sessions to one peer are told apart by a local address, so a Control packet leaves with its session's local address as its source. `transmitLocked` (`internal/component/bfd/engine/local_address.go`) tries the session's choices in order, as "One session per neighbor" above lists them, through `Outbound.Local`. On a single-hop socket `Send` first checks it against the subnets of the session's interface (`egressLink.sources`, RFC 5881 §6): an address in no subnet that also holds the peer fails with `errUDPSourceOffSubnet`, with the exemptions of the destination check and one more: on a loopback interface, which is no multiaccess network and often holds a /32 or /128 per address, any subnet of the interface will do. `Send` then puts it in the same `IP_PKTINFO` / `IPV6_PKTINFO` control message as the ifindex (`ipi_spec_dst` for IPv4, `ipi6_addr` for IPv6), on the single-hop and the multi-hop socket alike. The kernel refuses the send when the address is not one of the host's own, and an address of the other family than the socket fails with `errUDPSourceFamily`; either reaches `warnSendFailedLocked`. A session with neither, and every Echo packet, sends with no source, so the kernel chooses it as it routes. The messages are cached per (ifindex, source) pair, at most `sendPinsMax` (1024) entries. Off Linux no control message is built, so a pinned session leaves from the kernel's choice and the transport logs that once (`warnSourceUnpinned`). |

Both pinned configuration and runtime clients bind a supplied single-hop
interface through `iface.ResolveDevice` before canonicalizing the session key.
An `os-name` or `mac/match` selector therefore selects the same kernel device for
session sharing, ingress matching, socket binding and per-packet egress.
Topology-derived interfaces already name kernel devices. An unresolved selector
refuses the request; a pinned apply resolves all requested interfaces before
publishing candidate profiles or loop settings and before releasing any existing
session. Names without selectors retain the existing raw-device behavior, and
multi-hop requests remain routed without an interface.
The transport's kernel lookup reads the resolved device's flags, subnets and
ifindex, retaining its existing TTL cache and subnet exemptions.

<!-- source: internal/component/bfd/session_identity.go -- canonicalRequest, connectedLinks -->
<!-- source: internal/component/bfd/bfd.go -- applyPinned, pluginService.EnsureSession, resolveLoopDevices -->
<!-- source: internal/component/bfd/register.go -- StartAfter -->

BFD declares `StartAfter: ["interface"]`, an order-only edge. When both plugins
are selected, startup configures the shared resolver before BFD binds pinned
sessions. The edge never activates `interface`, preserving BFD-only startup on
platforms without a default interface backend.

## Stage 4 complete (operator UX)

Stage 4 adds the operator-facing surface on top of the engine Snapshot:
two `show bfd` commands (`show bfd` and `show bfd profile`) and the `ze_bfd_*` Prometheus metrics.
<!-- source: internal/component/bfd/engine/snapshot.go — Loop.Snapshot, Loop.SessionDetail -->
<!-- source: internal/component/bfd/cmd/bfd.go — handleShowBFD, handleShowProfile -->
<!-- source: internal/component/bfd/metrics.go — bfdMetrics, metricsHook, sessionCounts -->

| Layer | File | Responsibility |
|-------|------|----------------|
| Snapshot types | `internal/component/bfd/api/snapshot.go` | `SessionState`, `TransitionRecord`, `ProfileState` |
| Engine Snapshot | `internal/component/bfd/engine/snapshot.go` | `Loop.Snapshot`, `Loop.SessionDetail`, `sessionEntry.snapshot` |
| Transition ring | `internal/component/bfd/engine/engine.go` | `sessionEntry.recordTransition` (`api.TransitionHistoryDepth=8`) |
| Metrics hook | `internal/component/bfd/engine/engine.go` | `Loop.SetMetricsHook`, `MetricsHook` interface. `OnSessionAdded` and `OnSessionRemoved` bound the life of a session, `OnStateChange` the states between |
| Prometheus wiring | `internal/component/bfd/metrics.go` | `bindMetricsRegistry`, `metricsHook`, `sessionCounts` |
| Service surface | `internal/component/bfd/api/service.go` | `Snapshot`, `SessionDetail`, `Profiles` |
| CLI handlers | `internal/component/bfd/cmd/bfd.go` | `handleShowBFD`, `handleShowProfile` |
| YANG API | `internal/component/bfd/yang/ze-bfd-api.yang` | `show-bfd`, `show-profile` RPCs |
| YANG cmd tree | `internal/component/bfd/yang/ze-bfd-cmd.yang` | augments `clishowcmd:show` with `bfd { profile }`: bare `bfd` lists the sessions |

**The operator reads and writes `network-instance`.** That is the leaf of a
session, the JSON key, the column and the key of the log lines of the plugin. The
Prometheus label is `network_instance`, because Prometheus accepts no hyphen in
a label. The Go names keep `VRF`, as in `api.Key`.
<!-- source: internal/component/bfd/config.go -- keyNetworkInstance -->
<!-- source: internal/component/bfd/metrics.go -- labelInstance -->

**`SessionDetail` answers a list.** One peer address can have a session in each
of several network instances, and on each of several links.
`pluginService.SessionDetail` keeps the rows of `Snapshot` with that address, so
`show bfd | limit address` lists them in the order of `show bfd`: mode, network
instance, peer, interface, local address.
<!-- source: internal/component/bfd/bfd.go -- pluginService.Snapshot, pluginService.SessionDetail -->
<!-- test: internal/component/bfd/network_instance_word_test.go TestSnapshotSortsByInstance, TestLimitAddressListsEachSession -->

**The gauge `ze_bfd_sessions` is pushed.** The engine calls the hook under
`Loop.mu` when it makes a session, when a session changes its state, and when it
removes one or stops the loop. `sessionCounts` moves the count and sets the series
at once, so a scrape needs no `show bfd` before it. It keeps the counts beside the
gauge, because a session can be made before the registry is bound:
`bindMetricsRegistry` then publishes all of them. `Loop.Stop` ends the count of each
session it still holds and drops the hook, so a client that releases its handle
later changes nothing.
<!-- source: internal/component/bfd/metrics.go -- sessionCounts, bindMetricsRegistry -->
<!-- source: internal/component/bfd/engine/engine.go -- createSessionLocked, sessionRemovedLocked, Loop.Stop -->
<!-- test: internal/component/bfd/sessions_gauge_test.go TestSessionsGaugeFollowsEachChange -->

### Things that are intentionally done the way they are

A future session may be tempted to "clean up" any of these. They are
deliberate:

| Looks like | Actual reason |
|-----------|---------------|
| `type Machine struct` instead of `type Session struct` in `session/` | `Machine` names the BFD state machine directly and avoids a second `Session` identity beside `internal/component/bgp/reactor.Session`. |
| `type Loop struct` instead of `type Engine struct` in `engine/` | `Loop` names the scheduled express loop and distinguishes it from `internal/component/engine.Engine`. |
| `trySendStateChange` uses a `len/cap` precheck instead of `select { case ch <- ...: default: }` | The precheck is race-free because every writer holds `Loop.mu`. A writer that does not hold it needs an explicit non-blocking send. `publishLocked` takes the oldest change out of a full channel before it sends. |
| `packet.Buf` wraps `*[]byte` in a struct instead of using raw `[]byte` | `sync.Pool.Put(&buf)` escapes a fresh 24-byte slice header per call if you pass `[]byte`. Wrapping in a struct carried as a value lets the same `*[]byte` round-trip through the pool. The benchmark `BenchmarkRoundTrip` measures 0 B/op; any refactor that returns to raw `[]byte` will regress it. |
| `firstPacketKey` includes `Local` and `Interface` | Per RFC 5880 §6.8.6 the session is selected on "some combination of other fields", and the fields have to be ones the receiver can observe. It cannot observe the peer's chosen SOURCE address, but the destination address and the ingress interface are its own, and the kernel reports both in `IP_PKTINFO`. Two sessions to one peer address on two links, which is what an IPv6 link-local peer looks like, are distinguishable only by those two fields. The socket binds the wildcard, so `readLoop` takes them from the control message and never from `Bind`. |
| `allocateDiscriminatorLocked` walks the counter instead of using a random value | Deterministic for tests and trivially debuggable. Swap to CSPRNG seeding only if a deployment asks for it. |

## Testing

```
CGO_ENABLED=0 go test ./internal/component/bfd/...
CGO_ENABLED=0 go test -fuzz=FuzzParseControl -fuzztime=10s ./internal/component/bfd/packet/
CGO_ENABLED=0 go test -fuzz=FuzzParseAuth    -fuzztime=10s ./internal/component/bfd/packet/
CGO_ENABLED=0 go test -run=^$ -bench=BenchmarkRoundTrip -benchmem ./internal/component/bfd/packet/
```

The engine test (`TestLoopbackHandshake`) creates two paired `Loop`
instances over an in-memory `transport.Loopback` pair and asserts both reach
`Up` through the full three-way handshake. `TestLoopbackPollFinalTerminates`
asserts the Poll Sequence terminates and the configured fast TX interval
takes over from the slow-start floor. `TestUDPLoopback` exercises the real
kernel UDP path on `127.0.0.1`.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| FRR 10.7.1 names the VRF of a BFD session that the operator writes with the word `vrf` of its `peer` command. | https://github.com/FRRouting/frr frr-10.7.1 bfdd/bfdd_cli.c bfd_peer_enter | verified: read at the frr-10.7.1 tag, not run | 2026-12-24 |
| FRR 10.7.1 has one list of BFD profiles for all VRFs, and finds a profile by its name. | https://github.com/FRRouting/frr frr-10.7.1 bfdd/bfd.c bfd_profile_lookup | verified: read at the frr-10.7.1 tag, not run | 2026-12-24 |
| The BFD session that a BGP peer asks for gets the VRF of its BGP: FRR 10.7.1 takes it from the BGP instance of the peer, and BIRD 3.4.1 from the BGP protocol. | https://github.com/FRRouting/frr frr-10.7.1 bgpd/bgp_bfd.c bgp_peer_configure_bfd, https://gitlab.nic.cz/labs/bird v3.4.1 proto/bgp/bgp.c bgp_update_bfd | verified: read both functions at the frr-10.7.1 and v3.4.1 tags, not run | 2026-12-24 |

## Reference

- RFC 5880 — base protocol (`standards/rfc/short/rfc5880.md`)
- RFC 5881 — single-hop, UDP 3784, GTSM (`standards/rfc/short/rfc5881.md`)
- RFC 5882 — generic application: client contract (`standards/rfc/short/rfc5882.md`)
- RFC 5883 — multi-hop, UDP 4784 (`standards/rfc/short/rfc5883.md`)
- Implementation guide: `docs/research/bfd-implementation-guide.md`
- Operator guide (planned UX): `docs/guide/bfd.md`
