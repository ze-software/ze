# RSVP-TE Architecture

Ze implements RSVP-TE (RFC 2205, RFC 3209): explicitly routed MPLS LSPs with
bandwidth reservation.

| Concern | File |
|---------|------|
| Signaling engine | `engine.go` |
| Per-LSP state machine | `fsm.go` |
| Wire codec | `wire.go` |
| Full-message encoders | `build.go` |
| Bandwidth admission control | `admission.go` |
| Make-before-break reroute | `reroute.go` |
| RRO collection and display | `rro.go` |
| Dataplane write through Loc-RIB and the MPLS FIB bus | `fib.go` |
| Raw IP transport, protocol 46 | `transport.go`, `transport_linux.go`, `transport_other.go` |
| Component registration, config, reconcile | `register.go` |
| `show rsvp-te ...` proxies and data builders | `cmd_show.go`, `show_data.go` |
| Raw-socket readiness check | `doctor.go` |
| Dropped-message events and their doctor check | `dropped_messages.go` |

Fast Reroute (RFC 4090) is a separate layer: see
[`mpls-rsvp-te-fast-reroute.md`](mpls-rsvp-te-fast-reroute.md).

LSP state and role are selected locally, not decoded from signaling messages.
Their stringers and role dispatch treat unnamed values as internal BUGs.
The zero state is Down. The zero role is `RoleUnspecified`, shown as
`unspecified`: an LSP enters the table before its handler knows its role (a
received PATH is classified egress or transit afterwards), and the handler
writes the role only with the state it installed. Teardown withdraws nothing
for an unspecified LSP, and a RESV for one is answered as for an unknown
sender. A local teardown (`tearLSPLocal`) withdraws a head-end's push only
once its reservation is recorded.

<!-- source: internal/plugins/rsvpte/fsm.go -- lspState.String, lspRole.String, GetOrCreate -->
<!-- source: internal/plugins/rsvpte/engine.go -- handlePathTear, handleLinkDown, tearLSPLocal -->
<!-- source: internal/plugins/rsvpte/reservation.go -- acceptReservation -->
<!-- source: internal/plugins/rsvpte/engine.go -- handlePathEgress, handlePathTransit -->

## Decision: every node refreshes, not only the ingress

Egress and transit re-send RESV upstream on the refresh tick, alongside the
ingress PATH refresh. Transit relays received RESV unless it confirms the
request locally. PATH lifetime follows incoming refreshes. Sending a RESV
does not keep an abandoned PATH
alive. During facility repair, the PLR and merge point also refresh PATH
downstream, without extending the lifetime of their incoming branches.

An unchanged accepted egress label and path MTU do not cause another pop
installation. A changed path MTU requires forwarding acceptance before RESV.
Requests confirmed locally do not cause an immediate upstream RESV relay;
ordinary and periodic refreshes continue.

<!-- source: internal/plugins/rsvpte/engine.go -- sendResv, the refresh path -->
<!-- source: internal/plugins/rsvpte/reservation.go -- acceptReservation -->

## Decision: a path MTU under the labeled-route floor is refused, not clamped

A received PATH whose composed ADSPEC MTU, bounded by the outgoing link, is
below `mplsfib.PathMTUMinimum` draws a PathErr with Error Code 21 (Traffic
Control Error), sub-code 05 (Bad Adspec value), and leaves no path state. A
RESV whose accepted M would put a push or swap metric below it draws a ResvErr
with Error Code 21, sub-code 03 (Bad Flowspec value), and installs nothing.
An ingress whose outgoing link MTU is below the floor does not originate the
PATH: `sendPath` returns an error the caller logs, on setup and on each
refresh, rather than advertise a value every downstream node refuses.
RFC 2210 and RFC 2215 set no minimum and give no rule for one, and raising the
value would claim frames the path cannot carry. A metric under the floor can
livelock a stock kernel's IPv4 fragmentation on a push route
(`docs/architecture/mpls/mpls-kernel.md`).

<!-- source: internal/plugins/rsvpte/engine.go -- handlePath, sendPath -->
<!-- source: internal/plugins/rsvpte/reservation.go -- acceptReservation -->
<!-- source: internal/plugins/rsvpte/mtu.go -- pathMTUBelowFloor -->

## Decision: an unknown object class is classified, not skipped

The decode switch has a case per object class ze processes. Its default arm
applies RFC 2205 Section 3.10, which chooses by the two high-order bits of the
Class-Num: `0bbbbbbb` rejects the whole message, `10bbbbbb` is discarded, and
`11bbbbbb` is retained for unchanged forwarding. Ze copies retained objects
into PATH or RESV state and includes them in the resulting messages.

NULL, INTEGRITY, SCOPE and POLICY_DATA are recognized without decoding their
bodies. POLICY_DATA is retained for forwarding. ADSPEC has a separate
validation and retention path. RESV_CONFIRM is decoded as an IPv4 receiver
address. Recognizing an object does not, by itself, prove that its optional
feature is implemented.

RFC 4090 Section 4.2 is what the reject arm is for today. An LSR that does not
support the DETOUR object (Class-Num 63) MUST reject a Path carrying one and
PathErr the PLR; without that message the PLR believes its detour LSP is
established while this node holds no detour state. Adding a DETOUR case to the
decode switch removes the object from the default arm at the same time, so
one-to-one backup support turns the rejection off where it should.

A rejected PATH with SESSION and SENDER_TEMPLATE produces PathErr. A rejected
RESV with SESSION and STYLE produces ResvErr for each decoded flow descriptor,
or one without a descriptor when none was decoded. Other message types are
logged and dropped. The error code is 13 for an unknown class or 14 for an
unknown C-Type. Error Value carries Class-Num and C-Type.

A PathTear's SENDER_TSPEC and ADSPEC are skipped before the C-Type check, so
an unknown C-Type or a malformed body in either never rejects the tear. RFC
2205 Section 3.1.5 says these objects "must be ignored" in a PathTear, and an
ignored object is not examined; the Section 3.10 rejection is a "should" that
applies "generally".
<!-- source: internal/plugins/rsvpte/message_validation.go -- pathTearIgnored -->
<!-- source: internal/plugins/rsvpte/wire.go -- DecodeMessage -->

<!-- source: internal/plugins/rsvpte/wire.go -- classifyUnknownClass, classKnownUnprocessed -->
<!-- source: internal/plugins/rsvpte/engine.go -- rejectUnknownObject -->
<!-- source: internal/plugins/rsvpte/reservation.go -- receivedPathState, receivedReservation -->
<!-- source: internal/plugins/rsvpte/build.go -- buildPath, buildResv -->
<!-- source: internal/plugins/rsvpte/reservation_build.go -- rejectReservation, sendResvError -->

## Decision: a message that omits a mandatory object is dropped

RFC 2205 Section 3.1 writes each message type as a BNF where a square bracket
marks an optional object. Everything unbracketed is mandatory: SESSION, RSVP_HOP
and TIME_VALUES in a Path, those three plus STYLE in a Resv, SESSION and RSVP_HOP
in a PathTear, SESSION and ERROR_SPEC in a PathErr, and SESSION, ERROR_SPEC,
RESV_CONFIRM and STYLE in a ResvConf. `DecodeMessage` refuses a message that
omits one. The handlers require the sender or filter identity needed for their
LSP lookup. Inside a PATH sender descriptor, SENDER_TSPEC is
unbracketed, `<sender descriptor> ::= <SENDER_TEMPLATE> <SENDER_TSPEC>`, and
Section 2 says the same in prose: "A Path message is required to carry a Sender
Tspec". `handlePath` drops a PATH that names a sender and carries no
SENDER_TSPEC, with the same local log line and no PathErr, because admitting it
would reserve at a token rate of zero the sender never asked for.

No error message answers it. RFC 2205 Appendix B: "each node is required to
verify the correct construction of each RSVP message it receives", and a
malformed message "is not generally reported to end systems in an ERROR_SPEC
object; instead, the error is simply logged locally". Appendix B defines no error
code for an absent mandatory object, so there is nothing a PathErr could carry.
`handlePacket` logs the decode failure and drops the packet.

TIME_VALUES is what makes this load-bearing. It is the only object that states
the period the sender refreshes at, so a PATH accepted without one took the
30-second default while its sender refreshed every 300 seconds, and ze expired
the state between two of that sender's refreshes.

<!-- source: internal/plugins/rsvpte/mandatory.go -- checkMandatoryObjects -->
<!-- source: internal/plugins/rsvpte/engine.go -- handlePath -->

## Decision: link failure comes from the interface component

RSVP-TE loads the interface component and consumes its link-down notifications.
The native monitor emits the current carrier state even when the same update
first announces an interface. This lets the first down event for an interface
that predates monitor startup reach RSVP-TE. The engine matches an LSP's
downstream next hop to its configured interface prefix. A usable bypass triggers
local repair. Otherwise a transit sends PathErr upstream and an ingress emits a
local path-error event before withdrawing its forwarding state. An upstream
link failure alone does not tear down the merge point's downstream reservation.

<!-- source: internal/plugins/rsvpte/engine.go -- handleLinkDown -->
<!-- source: internal/plugins/rsvpte/register.go -- registerRSVPTE, runRSVPTEEngine -->
<!-- source: internal/plugins/iface/netlink/monitor_linux.go -- handleLinkUpdate -->

**Limit.** With several configured interfaces, a downstream next hop outside
their address prefixes cannot be matched to the failed link. With one interface,
the engine uses that interface without a prefix match. The match does not depend
on whether bandwidth admission recorded an interface for the LSP.

**Concurrency.** Link-failure handling runs on the interface event goroutine, and
the cleanup loop mutates the LSP table off the engine goroutine too. The LSP
table and the admission controller are concurrency-safe for that reason.

## Decision: reload reconciles through OnConfigApply

`OnConfigure` is startup-only. On a reload only `OnConfigVerify` (stash the
pending config) and `OnConfigApply` (commit) fire. Tunnel setup therefore runs
from `reconcileTunnels`, called from both `OnStarted` and `OnConfigApply`.

<!-- source: internal/plugins/rsvpte/register.go -- reconcileTunnels, the OnConfigApply hook -->

Without the `OnConfigApply` caller an added tunnel never signals, a changed
explicit route never reroutes, and a removed tunnel leaks its LSP and its FIB
state. The head-end teardown and reroute paths are unreachable in that state, so
they are also untested by construction.

A configured tunnel keeps its SESSION and sender address when make-before-break
changes its LSP ID. Reconciliation therefore follows that identity across all
live generations. Removing a tunnel tears down its current LSP and any pending
replacement, while other tunnels and retained bypasses keep their state.
An explicit-route update applies to the latest generation. If a replacement
is still pending, the new attempt retains the established predecessor until
its own reservation succeeds. Reconciliation, received signaling, link-failure
handling, refreshes and expiry share the engine control lock. Configuration
withdrawal cannot race replacement creation or a refresh send.

Each PathTear follows the path of the generation it removes. A locally repaired
generation uses its selected bypass. Once make-before-break has retired that
generation, a later configuration withdrawal tears the replacement along its
own path; it does not send another tear through the former repair bypass.

<!-- source: internal/plugins/rsvpte/register.go -- reconcileTunnels, setupTunnel, refreshPaths, cleanupTick -->
<!-- source: internal/plugins/rsvpte/reroute.go -- reroute, teardownLSP, pathTearLocked -->

The same hook reconciles the interface set. `reconcileInterfaces` calls
`setInterface` for every configured interface, then `removeInterface` for every
interface the previous set held and the new one does not. An interface the
operator removes therefore loses its bandwidth limits and its per-session
reservation records, and `show rsvp-te interface` stops listing it. The LSPs that
reserved against it are NOT torn down: RFC 2205 Section 2.4 initiates a teardown
"by an application in an end system (sender or receiver), or by a router as the
result of state timeout or service preemption", and a withdrawn bandwidth
declaration is none of those.

<!-- source: internal/plugins/rsvpte/register.go -- reconcileInterfaces -->
<!-- source: internal/plugins/rsvpte/admission.go -- removeInterface -->

## Decision: the refresh loops read the live config, they do not restart

`runRefreshLoop` and `runCleanupLoop` start once and never restart. Each tick body
reads the engine's current configuration through `liveConfig`, so a committed
`refresh-period` re-periods the running ticker and a committed
`refresh-multiplier` sets the deadline the next cleanup tick judges by.

A period is adopted only when it changed. `time.Ticker.Reset` restarts the
interval, so a reset on every tick would push each refresh one full period further
out, and a neighbor whose cleanup timeout is K times the period would delete the
reservation. The tick refreshes BEFORE it re-periods, so a commit that lengthens
the period still puts one message on the wire at the old cadence. That message
carries the new period, and the neighbor recomputes its lifetime from it.

<!-- source: internal/plugins/rsvpte/register.go -- refreshTick, cleanupTick, adoptedRefreshPeriod, liveConfig -->

## Decision: the lifetime of received state follows the sender's period

RFC 2205 Section 3.7: "Each Path or Resv message carries a TIME_VALUES object
containing the refresh time R used to generate refreshes. The recipient node uses
this R to determine the lifetime L of the stored state created or refreshed by the
message."

So an egress or transit PSB takes its `RefreshPeriod` from the PATH that created
it, never from this node's `refresh-period`. The sender refreshes on its own
schedule, and a local commit that shortened the lifetime of state a neighbor keeps
alive would delete a live reservation on the next cleanup tick. An ordinary
transit relay keeps the received period downstream. A PLR's backup PATH and a
merge point's periodically refreshed PATH advertise the local period instead;
their upstream expiry deadlines remain independent.

A PATH or a RESV without TIME_VALUES is malformed and ze drops it, so no message
reaching this point is missing the object (see "a message that omits a mandatory
object is dropped" above). An advertised period of zero falls back to the
30-second default RFC 2205 Section 3.7 suggests, and a period above 65535 seconds
is clamped to that ceiling, which is the `refresh-period` YANG range.

<!-- source: internal/plugins/rsvpte/engine.go -- receivedRefreshPeriod -->
<!-- source: internal/plugins/rsvpte/register.go -- maxRefreshPeriod -->

This node's own period governs what it generates: the PATH an ingress LSP refreshes
(`refreshPaths` stamps the live period on the PSB) and the RESV an egress or transit
node sends upstream (`buildResv` reads the engine's configuration).

<!-- source: internal/plugins/rsvpte/register.go -- refreshPaths -->
<!-- source: internal/plugins/rsvpte/engine.go -- sendResv -->
<!-- source: internal/plugins/rsvpte/engine.go -- sendPath -->

## Decision: received reservation state expires on its own deadline

RFC 2205 Section 2.3: "The state is deleted if no matching refresh messages arrive
before the expiration of a "cleanup timeout" interval." That holds for the RSB as
much as for the PSB. An ingress or transit keeps the RSB a downstream RESV
installed, and each RESV refresh restamps it. `cleanupTick` asks
`lspTable.expiredRSBs` for every ingress or transit RSB older than its received
period times the live `refresh-multiplier`, and withdraws each through
`removeReservation`: the forwarding entry, the label and the admitted bandwidth
are released, and the LSP falls back to PathSent at an ingress or PathReceived at
a transit. The path state stays, so the next RESV can reserve again.

RFC 2205 Section 3.1.6: "ResvTear messages are initiated explicitly by receivers
or by any node in which reservation state has timed out, and they travel upstream
towards all matching senders." So a transit whose RSB timed out sends a ResvTear
to each previous hop. An egress RSB is this node's own reservation, rebuilt by
every PATH, so it expires with the PSB and never through this path.

Every ResvTear Ze sends carries the FLOWSPEC of the reservation it tears down,
and every PathErr carries the ADSPEC of the path state it reports on: the ADSPEC
of the PATH in error when Ze refuses one, and the ADSPEC received from the
previous hop when Ze relays a PathErr or reports a failed link. RFC 2205 makes
both objects optional (Section 3.1.6: "FLOWSPEC objects in the flow descriptor
list of a ResvTear message will be ignored and may be omitted"; Section 3.1.3:
`<sender descriptor> ::= <SENDER_TEMPLATE> <SENDER_TSPEC> [ <ADSPEC> ]`), but
freeRouter's parser discards a ResvTear without a FLOWSPEC and a PathErr without
an ADSPEC. A PATH that carried no ADSPEC still draws a PathErr without one.

<!-- source: internal/plugins/rsvpte/build.go -- buildPathErr -->
<!-- source: internal/plugins/rsvpte/reservation_build.go -- buildReservationControl -->

<!-- source: internal/plugins/rsvpte/fsm.go -- expiredRSBs, receivedRSBExpired -->
<!-- source: internal/plugins/rsvpte/register.go -- cleanupTick -->
<!-- source: internal/plugins/rsvpte/reservation.go -- removeReservation -->

Two RFC 2205 Section 3.7 timing rules are still open. The cleanup timeout is K*R
where item 2 sets the floor at `L >= (K + 0.5)*1.5*R`
(`plan/journal/bound-too-small-for-its-own-burst.md`), and a committed period is
adopted in one step where item 5 limits each increase to a ratio of 1.30
(`plan/journal/setting-changed-faster-than-its-consumer-allows.md`). Each repair
changes live timing behavior, so each is an owner decision.

## Decision: the head-end holds the recorded path

The head-end requests route recording in PATH. Each transit stores the received
route with its own address prepended and relays it downstream. The egress starts
the reverse RRO in RESV, and each upstream node prepends itself. The head-end
keeps the resulting route for `show rsvp-te lsp`.

<!-- source: internal/plugins/rsvpte/register.go -- setupTunnel, setupBypass -->
<!-- source: internal/plugins/rsvpte/build.go -- buildPath -->
<!-- source: internal/plugins/rsvpte/engine.go -- handlePathTransit, handlePathEgress -->
<!-- source: internal/plugins/rsvpte/reservation.go -- acceptReservation, receivedReservation -->

RFC 3209 section 4.4.3 states: "A received Path message without an RRO indicates
that the sender node no longer needs route recording. Subsequent Resv messages
SHALL NOT contain an RRO." Transit and egress therefore follow the latest PATH
request, and a withdrawal removes the cached RESV route before the next refresh.
The transit also sends an immediate RESV update when it removes a cached route.

<!-- source: internal/plugins/rsvpte/engine.go -- handlePathTransit, handlePathEgress, sendResv -->

The local route limit is 32 subobjects, including recorded labels. A route that
exceeds this limit is dropped whole, and reservation processing continues.
`encodeRRO` also drops the whole object if the available output buffer is too
small. A transit remembers a local overflow on its reservation state
(`RRODropped`), so subsequent RESV refreshes retain that suppression until route
recording is withdrawn. This overflow policy is separate from the RFC's rule
about a PATH without an RRO.

<!-- source: internal/plugins/rsvpte/engine.go -- recordRoute, handleResvTransit -->
<!-- source: internal/plugins/rsvpte/rro.go -- prependRRO, formatERO, formatRRO -->

## Decision: a PATH without LABEL_REQUEST is refused

Ze reserves for LSP tunnels only. A PATH that carries no LABEL_REQUEST asks for
a reservation Ze cannot hold, so `handlePath` installs no state and sends no
RESV for it, logging the refusal. That keeps every LABEL Ze emits behind a
request, as RFC 3209 section 4.2.4 requires ("If a LABEL_REQUEST object was not
present in the Path message, a node MUST NOT include a LABEL object in a Resv
message for that Path message's session and PHOP").

<!-- source: internal/plugins/rsvpte/engine.go -- handlePath -->

## Decision: a transit relays SESSION_ATTRIBUTE byte for byte

RFC 3209 section 4.7.4: "All RSVP routers, whether they support the
SESSION_ATTRIBUTE object or not, SHALL forward the object unmodified." The
decoder keeps the first received object's bytes (`ParsedMessage.SessionAttrRaw`),
and the transit holds an owned copy in its path state block. Unchanged refreshes
reuse that copy. A C-Type 1 object keeps its affinity masks and flags even when
it requests no protection. Only a head-end builds a SESSION_ATTRIBUTE: a tunnel
head-end from its own protection request, and a bypass head-end from the bypass
name with every flag clear (`mpls-rsvp-te-fast-reroute.md`).

<!-- source: internal/plugins/rsvpte/build.go -- buildPath -->
<!-- source: internal/plugins/rsvpte/register.go -- bypassSessionAttr -->
<!-- source: internal/plugins/rsvpte/engine.go -- handlePathTransit -->

The one-octet Name Length bounds the padded name at 256 bytes. The decoder
refuses an object larger than the C-Type 1 layout can hold, and the message
buffer accommodates the maximum supported ERO, SESSION_ATTRIBUTE and RRO
together. A large received object cannot consume space needed by the sender
descriptor that follows it.

<!-- source: internal/plugins/rsvpte/frr.go -- maxSessionAttrLen, decodeSessionAttr -->
<!-- source: internal/plugins/rsvpte/build.go -- maxRSVPMessage -->

## Decision: an LSP lock is released by defer wherever a call can fail under it

Each LSP carries its own mutex, and the engine holds it while it builds a
message or applies received state. Expiry takes every LSP's lock while it
holds the engine control lock. A panic under an LSP lock that something then
recovers would leave that lock held: the next expiry pass would block on it,
holding the control lock, and every RSVP session on the node would stop.

So every engine hold that calls into code that can fail (a message builder, a
lookup, a received object) runs through `LSP.locked`, which takes the lock and
releases it by `defer`. A hold that only copies fields, or stamps the state,
stays inline. The lock order and what runs under the lock are unchanged.

<!-- source: internal/plugins/rsvpte/fsm.go -- LSP.locked -->
<!-- source: internal/plugins/rsvpte/lock_release_test.go -- TestLSPLockReleasedAfterContainedPanic -->

## Decision: a Ze defect a peer reaches ends one LSP or drops one datagram

Two goroutines read network input, and each runs under a task of the
`rsvp-te` panic guard. A contained panic is logged at ERROR with the unit it
hit, counted in `ze_task_panics_total{component="rsvp-te"}`, and written as a
`recovered` crash record (`ze show crashes`).

| Task | Goroutine | Unit | What happens |
|------|-----------|------|--------------|
| `receive` | `rawTransport.readLoop` | One datagram | Dropped; the next one is read on the same socket |
| `signaling` | `engine.run` | The LSPs the message names: its sender for a PATH-type message, each FILTER_SPEC's sender for a RESV-type one | Each is torn down locally through `tearLSPLocal`, the path the soft-state expiry takes, and the engine handles the next message at once |

The signaling end sends no teardown message, as on expiry (RFC 2205 Section
2.4 lets a router initiate teardown as the result of state timeout), and
relies on refresh to repair the loss (RFC 2205 Section 2.3). What restarts an
LSP depends on its role, and the logged `restart` field names each: a transit
or egress LSP is set up again by the upstream's next PATH refresh, while a
tunnel or bypass this router heads is signaled again only by
`reconcileTunnels`, which runs at startup and on each configuration commit.
`tearLSPLocal` withdraws only the forwarding entry the LSP's recorded role
installed: a panic that hits an LSP the handler created but gave no role yet
withdraws none, so it cannot remove another LSP's push to the same tunnel
endpoint. It also releases
every admission charge the LSP's key holds, because a handler that panicked
between `reserve` and recording the LSP's admission interface left a charge no
LSP field names. A label the handler allocated but had not yet recorded is
not returned to the free list: it is never reused, so it cannot collide.

The engine control lock is released by `handlePacket`'s deferred unlock while
the panic unwinds, and every LSP lock by `LSP.locked` (the decision above), so
both are free when the end runs. The refresh, expiry, link-down and config
paths read no network input and run unguarded.

<!-- source: internal/plugins/rsvpte/panic_guard.go -- rsvpPanics, endHandling, handlingKeys -->
<!-- source: internal/plugins/rsvpte/engine.go -- engine.serve -->
<!-- source: internal/plugins/rsvpte/transport_linux.go -- rawTransport.receive -->
<!-- source: internal/plugins/rsvpte/panic_guard_test.go -- TestRSVPSignalingPanicContained, TestRSVPSignalingPanicTearsOnlyInstalledState, TestTearLSPLocalWithdrawsOnlyInstalledPush -->
<!-- source: internal/plugins/rsvpte/panic_guard_linux_test.go -- TestRSVPReadPanicContained -->

## Trap: the delivered config shape

The same shape trap as LDP applies: root-wrapped config, numbers as strings, and
YANG lists delivered as **maps keyed by the list key**. Explicit-route hops
arrive as a map keyed by index, so they must be re-sorted by numeric index or the
path order is lost. A parser reading the wrong shape leaves the engine idle.

## Trap: a show proxy must forward, never re-dispatch

`Dispatcher.ForwardToPlugin`, never `Dispatch`. Re-dispatching re-matches the
builtin and recurses.

## Interop evidence

Cross-vendor RSVP-TE interop needs a named peer and a runnable lab configuration.

The local multi-node harness connects Ze engines through an in-memory fabric.
The fabric delivers to the engine's explicitly selected next hop; it does not
decode an ERO and silently correct the destination. It exercises signaling,
recorded routes, teardown, soft-state refresh, admission and make-before-break.
It does not prove raw-socket routing or MPLS forwarding.

Separate Linux namespace carriers observe actual IP options, next-hop delivery
and labeled packets. End-to-end evidence must also exercise the RSVP producer,
native FIB acceptance and kernel packet path together.

For VPP, `rsvpte-transit-swap` in
[interop.md](../testing/interop.md) registers a standalone VPP v26.06
proof (using `third_party/vpp-patches-v26.06/0113-linux-cp-redirect-host-tap-ip4-punt-to-phy.patch`
so outbound Router Alert IPv4 options from Linux LCP TAPs cross-connect to
`phy` rather than dropping in `ip4-punt`) that exercises real `rsvp-te`
protocol-46 `PATH`/`RESV`/`PathTear` signaling across LCP TAPs, `fib-vpp` MPLS
table 0 `eos`/`neos` `OpSwap` installation, `ze show mpls forwarding`, EOS=1
(`TTL 64 -> 63`) and EOS=0 two-label `0x8847` frame swap forwarding,
unprogrammed label drop, and `PathTear` withdrawal.

Verify a named interop peer exists before an acceptance criterion names it.

<!-- source: internal/le/test/deployment/vppifacersvpte.go -- standaloneLab.proveRSVPTESwap -->
<!-- source: third_party/vpp-patches-v26.06/0113-linux-cp-redirect-host-tap-ip4-punt-to-phy.patch -- lcp_itf_pair_add, lcp_itf_pair_del -->

## Dataplane

RSVP-TE splits dataplane programming along the IP-table vs. `AF_MPLS` ownership
boundary so `sysrib` stays the single IP-table arbiter for every data plane:

- **Table-0 ingress LSPs (`TableID == 0`) go through `locrib` and `sysrib`.**
  RSVP-TE registers protocol `rsvp-te` with administrative distance declared
  under `rib { distance { rsvp-te } }` (default `100`: beats `ospf` 110,
  `isis` 115, and `ibgp` 200; loses to `connected` 0, `static` 10, and `ebgp`
  20 unless overridden). On ingress RESV, ingress FRR local repair, and
  teardown, `fib.go` inserts or removes a `locrib.Path` carrying the imposed
  `Labels` and `PathMTU`, keyed by `Instance: uint32(key.TunnelID)` so a
  make-before-break generation (`LSPID` bump for the same tunnel) replaces the
  tunnel's path in place while distinct tunnels to the same endpoint keep
  separate instances. In-process it writes `locrib.Default()` directly; when
  forked it ships batches through `routeinstall.Sink` (`ze-plugin-engine:route-install`
  and `:route-remove`). Table-0 ingress LSPs follow the asynchronous
  `locrib`/`sysrib` model (same as BGP-LU, OSPF, and static; FIB programming
  failures report `fib-sync-failure`), because a head-end advertises no
  incoming label upstream.
- **Transit swaps/pops and private-table facility-backup bypasses (`TableID != 0`)
  stay on synchronous `(mpls-fib, entry)`.** RSVP-TE names no writer: its
  registration declares `NeedsDataPlane`, and the engine loads `fib-kernel`
  under `interface { backend kernel }` and `fib-vpp` under `backend vpp`. For
  transit swaps, transit/egress pops (where RSVP-TE advertises an incoming
  label upstream in RESV), and private-table bypasses (`TableID != 0`), an Up
  transition or outgoing label advertisement follows synchronous `mplsfib.Apply`
  acceptance, not merely event publication. `fib-kernel` programs the
  corresponding `AF_MPLS` and private-table routes, `fib-vpp` the routes in VPP
  MPLS table 0. Bypass control traffic uses private mark-selected contexts
  (`TableID != 0`), which only the kernel writer can install: `list bypass` in
  `ze-rsvp-te-conf.yang` carries `ze:backend "kernel"` so `rsvp-te bypass` is
  refused under `interface { backend vpp }` at validate, commit, reload, and
  `ze doctor` (`doctor-dataplane-mismatch`), hidden from VPP CLI completion,
  and excluded alone under `LoadConfigForStart` while `tunnel/fast-reroute`
  remains accepted on `vpp`. `fib-vpp` keeps its runtime refusal of
  nonzero-`TableID` `OpPush` entries as defense-in-depth, so a facility backup
  is not available on VPP. An egress pop
  carries the session's tunnel endpoint as its `FEC`, which tells a writer the
  payload family of the popped packet. RSVP-TE answers a writer's
  `(mpls-fib, replay-request)` by re-applying every `mpls-fib` entry it has
  installed and not withdrawn (swaps, pops, and `TableID != 0` bypasses; never
  table-0 ingress routes), so a writer that opens late or after a VPP restart
  gets them all; an entry a writer refused on apply is applied again when its
  reservation is next refreshed. Every `mpls-fib` entry a writer refused on
  apply, as well as an entry that replay asked for again and the writer did not
  install, is kept by `fib.go` with the writer's cause until a later apply of
  the same slot succeeds (or a later replay restores that exact entry), and the
  runtime doctor check `rsvp-te-label-entries` answers one
  `doctor-fib-mpls-no-writer` error per entry, at most 32 and a count of the
  rest. RSVP-TE declares the check in the Stage 1 registration its runner sends
  and answers it from its own `OnDoctorCheck`, because the record lives in its
  process, which may be a forked one. A label route a previous run left in the
  kernel or VPP is the writer's to reclaim or remove, not RSVP-TE's.
  See [`../mpls/mpls-kernel.md`](../mpls/mpls-kernel.md), including "Doctor
  checks" and "Label routes a previous run left in VPP".

A transit whose downstream RESV carries the Implicit NULL label (3) programs a pop
toward the downstream hop, not a swap. RFC 3032 Section 2.1: "When an LSR would
otherwise replace the label at the top of the stack with a new label, but the new
label is "Implicit NULL", the LSR will pop the stack instead of doing the
replacement." Every imposed stack goes through `imposedLabels`, which drops label
3: an ingress that receives Implicit NULL inserts its tunnel `locrib.Path` with
empty `Labels`, and `sysrib` / the FIB writer installs that as a plain IP route
via the next hop (never putting label 3 on the wire). At local repair a bypass
or inner label of 3 is left out of the stack, and a transit whose whole backup
stack empties pops toward the bypass next hop.

<!-- source: internal/plugins/rsvpte/reservation.go -- installReservation, imposedLabels -->
<!-- source: internal/plugins/rsvpte/fib.go -- busFIB programSwap, programPop, programPush, insertIngressRoute, removeIngressRoute -->
<!-- source: internal/plugins/rsvpte/doctor_label.go -- the rsvp-te-label-entries check -->
<!-- source: internal/plugins/rsvpte/yang/ze-rsvp-te-conf.yang -- list bypass -->
<!-- source: internal/core/mplsfib/events.go -- the MPLS forwarding-entry event -->

PATH, PathTear and ResvConf use IPv4 Router Alert and an explicitly selected
output interface. A PATH's IP source remains the sender, while RSVP_HOP names
the preceding node's outgoing interface. Ordinary replies use that interface
as their IP source too, so a received RESV supplies an adjacent MPLS next hop
rather than a potentially remote router ID. The transport's current assigned
IPv4 addresses identify the local node when consuming an ERO or terminating a
session; configured link prefixes remain admission metadata, not proof of address
ownership. Linux transit interception needs IPv4 forwarding, a usable route toward
the session endpoint, and reverse-path filtering that
accepts that preserved source. Creating the sockets needs `CAP_NET_RAW`;
setting a bypass packet mark also needs `CAP_NET_ADMIN` on kernels before 5.17.
The doctor check probes raw-socket capability, not these forwarding conditions.

When `openSockets` fails to bind `router-id` with `EADDRNOTAVAIL` at startup
(for example, before VPP `lcp-sync` copies `router-id` onto the Linux LCP TAP),
`activateRSVPTE` starts `retryTransportUntilAvailable` in a worker woken by
`ifaceevents.EventAddrAdded` and `ifaceevents.EventUp` (`subscribeTransportWake`)
and a 500 ms ticker. While no transport is attached (`eng == nil`),
`reconcileTunnels` still records ingress LSPs in `LSPStatePathSent` with
`pendingWirePath = true` (and purges removed ingress LSPs). Once
`openTransport` succeeds, `attachRSVPTEEngine` builds the `engine` and `busFIB`
and `rsvpteTxState.installAttachedEngine` attaches them under `tx.mu`, syncs
the latest active configuration (keeping the bound `router-id` restart-class),
and reconciles tunnels so pending ingress LSPs transmit their initial `PATH`
immediately without racing `tx.apply()`; `runRefreshLoop` and `runCleanupLoop`
read `tx.currentEngine` on each tick so they adopt the late-attached engine too.
Non-`EADDRNOTAVAIL` bind errors stop retry and leave signaling disabled.

<!-- source: internal/plugins/rsvpte/register.go -- activateRSVPTE, subscribeTransportWake, attachRSVPTEEngine, retryTransportUntilAvailable, rsvpteTxState.installAttachedEngine -->
<!-- source: internal/plugins/rsvpte/fsm.go -- pathStateBlock.pendingWirePath -->
<!-- test: internal/plugins/rsvpte/transport_retry_test.go TestRSVPTEEngineAttachesWhenRouterIDBecomesAvailable -->

Ze judges the IP TTL of an intercepted message itself. Linux `ip_forward` gives a
Router Alert datagram to the socket (`ip_call_ra_chain`) before it compares the TTL
with one, so an expired PATH, PathTear or ResvConf still reaches the plugin.
`handlePacket` drops a message addressed to another node whose IP TTL is zero or one,
before it decodes the message, and logs `rsvp-te: IP TTL exhausted in transit,
dropping`. RFC 792: "If the gateway processing
a datagram finds the time to live field is zero it must discard the datagram." A
message addressed to one of this node's own addresses is received whatever its TTL.
Its own addresses are those of the default network instance (`LocalAddresses`).
The check is on the IP header. The Send_TTL inside the RSVP header is a second bound,
which a PATH or ResvConf relay lowers by one.

The check applies although RFC 2205 Section 3.11.5 has such messages "diverted to the
RSVP program for processing, without being forwarded." RFC 792 places the discard on
the gateway "processing a datagram", not only on one that forwards it, and RFC 791
Section 3.1 has "every module that processes a datagram" lower the TTL. The relay also
sends the message on to the same IP destination, so it does the work of a forwarder,
and Linux has left the TTL to it. Section 3.11.5 itself requires that the "IP TTL with
which it arrived, must also be available to the RSVP process."

A message with TTL zero or one whose destination cannot be judged, because the node's
addresses cannot be read, is dropped too, one for this node included. The log line is
`rsvp-te: local address lookup failed, message dropped`, with the source, the
destination and the TTL. An address dump the kernel reports as interrupted is repeated
up to three times first, so a changing address table does not cause the drop by itself.
A PATH, RESV or ResvConf with a higher TTL also needs those addresses, and a failed read
drops it with the same line.

Each drop is logged under a doctor code and raised on the report bus as an error event
under the same code, through the plugin report queue:

| Code | Subject | Fix |
|------|---------|-----|
| `doctor-rsvpte-ttl-exhausted` | `messages in transit` | `ze show traceroute <destination of the last message>` |
| `doctor-rsvpte-address-lookup-failed` | `local address lookup` | `ze show interface` |
| `doctor-rsvpte-lsp-table-full` | `LSP table` | `ze show rsvp-te lsp` |

RSVP-TE does not authenticate a PATH, and the refresh period in it can keep its state
for two days. Ze therefore holds at most 10,000 LSPs that other routers set up through
it (`receivedLSPsMax`). Past that it refuses a PATH for a new LSP with a PathErr
carrying Traffic Control System error, and the LSPs it holds stay. The log keeps one
line for each event of this cause, not one for each message. `reservation-policy` with
`default-action deny` is what limits who can set up an LSP at all.

One read of the node's addresses serves the messages of the next 100 milliseconds
(`localAddressesFresh`), because a read lists every link and address of the router.
<!-- source: internal/plugins/rsvpte/fsm.go -- receivedLSPsMax, hasRoom -->
<!-- source: internal/plugins/rsvpte/peer_identity.go -- refreshLocalAddresses, localAddressesFresh -->

A sender chooses how many of these messages arrive and which addresses they carry, so
neither may reach the bus unbounded. The subject is a constant, the addresses are in the
message, and each code raises at most one event in ten minutes (`dropEventInterval`).
Ze keeps one fixed-size record for each code: the count since the engine started, and the
time, source, destination and cause of the last drop. The log keeps one line for each
dropped message.

The runtime doctor check `rsvp-te-dropped-messages` reads those records and answers one
warning for each code whose last drop is less than an hour old. `show doctor` also lists
the event, because an event is history that no check replaces.

**Limit.** Ze sends no ICMP Time Exceeded for a message it discards here, and it owes
one. RFC 1812 Section 5.2.7.3: "A router MUST generate a Time Exceeded message Code 0
(In Transit) when it discards a packet due to an expired TTL field." Section 5.3.1
repeats the MUST. Linux sends it for every other datagram whose TTL it finds exhausted.
`plan/post-release/features/spec-rsvpte-non-rsvp-neighbors.md` (AC-8) owns the missing message.

<!-- source: internal/plugins/rsvpte/engine.go -- handlePacket, handlePathTransit -->
<!-- source: internal/plugins/rsvpte/transport_linux.go -- completeDump, rawTransport.LocalAddresses -->
<!-- source: internal/plugins/rsvpte/confirmation.go -- handleResvConf -->
<!-- source: internal/plugins/rsvpte/dropped_messages.go -- droppedMessages, noteTTLExhausted, noteAddressLookupFailed -->
<!-- source: internal/plugins/rsvpte/register_doctor_codes.go -- droppedMessagesCheckDecl, doctorEventCodes -->
<!-- test: internal/plugins/rsvpte/dropped_messages_test.go TestTTLExhaustedFloodRaisesOneEventPerInterval -->
<!-- source: internal/plugins/rsvpte/rfc792_transit_ttl_test.go -- TestRFC792TransitDiscardsExpiredRSVPDatagram -->
<!-- source: internal/plugins/rsvpte/rfc2205_router_alert_ttl_integration_linux_test.go -- TestIntegrationRSVPRouterAlertExpiredTTL -->

The ERO resolver records both the native lookup destination and its adjacent next
hop. Ordinary PATH carriage uses that next hop for the Linux route query and
`IP_HDRINCL` socket destination. Reusing the endpoint lookup after installing a
data FEC would label the refresh and bypass intermediate RSVP processing.
The IP header still names the original sender and session endpoint.
RFC 3209 Section 4.3.4.1 selects the control next hop; RFC 2205 Section 3.1.3
requires each RSVP-capable node along the path to capture and process PATH.

Marked facility-backup sends retain the merge-point lookup in the selected
private table, including its MPLS stack. This carries the protected control
traffic through the bypass as RFC 4090 Section 6.4.3 requires.

<!-- source: internal/plugins/rsvpte/transport_linux.go -- openRawTransport, rawTransport.SendPath -->
