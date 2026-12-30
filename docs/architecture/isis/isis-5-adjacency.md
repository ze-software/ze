# IS-IS Circuits and Adjacency

A circuit is the per-interface runtime created for each interface IS-IS is
enabled on. It consumes the Layer-2 byte pipe and the hello codec, runs a
periodic hello sender, and drives one adjacency state machine per neighbor
(ISO/IEC 10589 clause 8.2).

| Concern | File |
|---------|------|
| Adjacency record and state | `adjacency/adjacency.go` |
| The state machine | `adjacency/fsm.go` |
| Per-circuit neighbor table | `adjacency/table.go` |
| Circuit struct and interfaces | `circuit/circuit.go` |
| Hello origination and padding | `circuit/hello.go` |
| Receive dispatch, send, sweep | `circuit/runtime.go` |
| Engine glue | `circuits.go` |

## Decision: the state machine is pure

`ReceiveHello` takes a parsed hello input, the immutable local identity, and the
current time; it mutates an adjacency in place and returns a transition. It does
no I/O and never parses raw bytes. The circuit decodes with the codec, fills the
input, and is the single writer of the table.

Every transition is therefore unit-testable with a fake clock and no socket,
which is what let this layer be completed and proven on a host with no
`AF_PACKET`.

<!-- source: internal/plugins/isis/adjacency/fsm.go -- ReceiveHello, Expire, Down, classify -->

## Decision: bidirectionality is one medium-specific switch

The condition for reaching Up differs by medium and lives in one place:

| Medium | Up condition |
|--------|--------------|
| LAN | the neighbor's TLV 6 SNPA list contains our own SNPA |
| Point-to-point, TLV 240 ever seen | the RFC 5303 section 3.2 state table below |
| Point-to-point, no TLV 240 ever seen | implicit two-way fallback (RFC 5303 section 3.2) |

Whether TLV 240 was ever seen is **sticky** per adjacency, so a three-way-capable
peer is never silently downgraded to the legacy path.

On a point-to-point circuit the adjacency state is the three-way state. A new
adjacency starts in Down, and each Hello from a three-way peer applies one cell
of the RFC 5303 table, with the row our current state and the column the state
the neighbor reported in its TLV 240:

| Our state | Received Down | Received Initializing | Received Up |
|-----------|---------------|-----------------------|-------------|
| Down | Initializing | Up | Down, record deleted |
| Initializing | Initializing | Up | Up |
| Up | Initializing | Up (Accept) | Up (Accept) |

A new adjacency that receives Up is a neighbor still holding the adjacency from
before one of the two systems restarted. It is not brought Up: the record is
marked for deletion at the next sweep, and the neighbor sees Down in our next
Hello and restarts the handshake. The RFC's "Neighbor restarted" event is not
raised (RFC5303-3.2-12).

A TLV 240 whose state is none of the three columns is discarded before
anything changes: no adjacency is created or updated and the hold timer is not
rearmed, as RFC 5303 section 3.2 requires. The engine's IIH handler counts
every rejected Hello in `ze_isis_frames_dropped_total{interface,reason}` under
the transition's reason, here `invalid-three-way-state`.
<!-- source: internal/plugins/isis/adjacency/fsm.go -- ReceiveHello -->
<!-- source: internal/plugins/isis/server.go -- handleIIH -->
<!-- source: internal/plugins/isis/transport/transport.go -- CountDrop -->


On the Up row, a received Down moves the adjacency to Initializing. The RFC
generates no adjacency event there, but Ze still raises its internal session-down
notice, because an adjacency that leaves Up must be withdrawn from the LSP and
from SPF. An invalid TLV 240 state is discarded before neighbor creation or
adjacency mutation, including hold-timer refresh (RFC5303-3.2-7). A TLV 240
whose Neighbor System ID is not ours still sets Initializing instead of
being discarded (RFC5303-3.2-9).

<!-- source: internal/plugins/isis/adjacency/fsm.go -- threeWayTableAction, applyThreeWayAction -->
<!-- source: internal/plugins/isis/adjacency/fsm.go -- ReceiveHello -->
<!-- source: internal/plugins/isis/circuit/runtime.go -- handleP2PHello -->

The TLV 240 Ze sends always carries its own Extended Local Circuit ID. Once the
neighbor's TLV 240 has carried the neighbor's Extended Local Circuit ID, Ze also
echoes the neighbor's System ID and that circuit ID, each P2P circuit from its
own adjacency (RFC5303-3.2-5, RFC5303-3.2-6). A neighbor that sends no TLV 240,
or only the 1-octet form, gets Ze's state with no echo, because RFC 5303
section 3.2 reports the neighbor fields only when both are known. FRR discards
an IIH whose echoed circuit ID is not its own circuit index
(`process_p2p_hello`), so an echo of a constant would form no adjacency on any
FRR circuit whose index is not 0.

<!-- source: internal/plugins/isis/adjacency/fsm.go -- updateThreeWay -->
<!-- source: internal/plugins/isis/circuit/runtime.go -- p2pThreeWayState -->
<!-- source: internal/plugins/isis/circuit/hello.go -- threeWayTLV -->


## Decision: padding is owned by the engine

`circuit/hello.go` builds the full hello (origination TLV 1, 129, 132, plus TLV 6
on a LAN or TLV 240 on a point-to-point link), then `padHello` appends TLV 8 to
the interface MTU **before** authentication, so the digest covers the padding
(RFC 5304). The transport adds only 802.3 and LLC framing.

<!-- source: internal/plugins/isis/circuit/hello.go -- the hello build, padHello, HoldTime -->

The advertised hold time is the hello interval times the hold multiplier, clamped
to the 16-bit range, so a zero multiplier can never advertise an
instantly-expiring adjacency.

On a point-to-point circuit, `sendP2PHello` builds, pads and signs the hello first.
Only then does it send the ISO 9542 ISH, and the hello after it. The ISH still goes out
first, as RFC 1195 section 4.4 requires. A circuit whose key chain cannot sign the hello
sends neither, so it does not invite a neighbor to an adjacency it cannot form. The
send returns `ErrHelloNotSigned` (see [`isis-10-auth.md`](isis-10-auth.md)).

<!-- source: internal/plugins/isis/circuit/runtime.go -- sendP2PHello, ErrHelloNotSigned -->

## Decision: one hello timer per level, not per circuit

The Level-1 and the Level-2 LAN IIH are separate PDUs sent to separate multicast
groups, so a broadcast circuit runs one hello timer for each level it forms. The
circuit publishes them as `HelloSchedules`, and the engine starts one ticker per
schedule. `SendHello` takes the level that fired, and refuses a level the circuit
does not form rather than sending an IIH the operator did not configure.

A point-to-point circuit publishes exactly one schedule. Its single IIH is
level-agnostic on the wire, so two periods would have nothing to apply to. RFC
1195 section 5.3 names the LAN IIH once per level (5.3.1, 5.3.2) and the
point-to-point IIH once, with no level in its name (5.3.3). The schedule takes the circuit's preferred point-to-point
level, which is Level-1 whenever the circuit forms Level-1, and the holding time
that IIH advertises comes from the same level, so it matches the period the IIH
really goes out at.

Each level's period and multiplier are resolved once, by `levelHelloTimers`: the
per-level `hello-interval` and `hold-multiplier` when the operator set one, else
the circuit-wide leaf, else the YANG default. The circuit stores a
`LevelTimers` pair per level and never sees the configuration again.

<!-- source: internal/plugins/isis/circuit/runtime.go -- HelloSchedules, helloPeriod, SendHello -->
<!-- source: internal/plugins/isis/circuits.go -- levelHelloTimers, the per-schedule tickers -->

## Decision: a failed Hello send warns once per failure run

A Hello that does not go out (the link is down, the kernel refuses the frame,
the Hello is larger than the MTU, or the key chain has no key that can sign it)
costs every neighbor on the interface its
adjacency once the hold time expires, so the operator must see it at the
default log level. A Hello goes out every `hello-interval` at each level, so a
line per failure would fill the log while the link stays broken. The circuit's
`helloSendWarn` therefore logs the first failure of a run at WARN, per level,
under `doctor-isis-hello-send-failed`, naming the interface, the level and the
error, with `ze show isis interface` as the fix, and raises the same code as a
warning whose subject is the interface and the level. The raise goes through
the SDK (`sdk.Plugin.RaiseIssue`), behind the plugin report queue
`runISISPlugin` starts (`docs/architecture/doctor-and-health-checks.md`,
"Recent events"), never `internal/core/report`, so it reaches the daemon's
report bus when IS-IS runs forked too, and the Hello goroutine never waits for
the daemon. Later failures at that level are counted for the line that ends
the run. While the daemon has refused the run's latest raise (a busy daemon, a
rate limit, a timeout), a failure at least `authFailWarnInterval` (10 seconds)
after that raise raises again, with no new WARN line, so a link broken for
hours still reaches `show warnings`; each refused raise is logged at WARN under
the same code. The first Hello that goes out again ends the run with an Info line
giving the count, clears the warning and arms the WARN again. Removing the
circuit clears the warning of every level still failing, so a removed
interface leaves no warning behind.

`ze_isis_frames_dropped_total{reason="send-error"}` counts only the frames the
kernel refused. A Hello larger than the MTU is refused by the transport before
the send (`ErrPDUExceedsMTU`), and a Hello that cannot be signed never reaches the
transport (`ErrHelloNotSigned`), so both reach the WARN line and the warning but
not that counter.

A send that answers `ErrCircuitNotOpen` reports nothing: the transport closes a
circuit before `onCircuitDown` stops its Hello goroutine, and a send in that
gap meets a circuit that is being removed.

<!-- source: internal/plugins/isis/circuits.go -- helloSendWarn, observe, raiseWarning, recovered, stop -->
<!-- source: internal/plugins/isis/issues.go -- issueQueue -->
<!-- source: internal/component/plugin/issuequeue/raises.go -- RunRaises -->
<!-- test: internal/plugins/isis/hello_send_warn_test.go TestISISHelloSendRetriesARefusedRaiseOncePerWindow -->
<!-- source: internal/plugins/isis/transport/transport.go -- sendTo -->
<!-- source: internal/plugins/isis/codes.go -- codeHelloSendFailed -->

## Decision: keying and the reap grace period

The table keys per `(system ID, level)`: one adjacency per point-to-point
circuit, one per `(circuit, system ID)` on a LAN. A dropped adjacency is held for
a grace period before it is reaped, to absorb transient flaps.

<!-- source: internal/plugins/isis/adjacency/table.go -- Update, Snapshot, UpCount, the reap grace -->

## Trap: an RWMutex is not reentrant

Rendering the event snapshot through the table's read lock while inside a
write-locked iteration deadlocks. The fix adds a lock-free per-adjacency snapshot
captured under the existing write lock, and fires events **after** the lock is
released.

This bug class recurred across the circuit and table work. Prefer a value
snapshot captured under the writer. Never re-enter a held RWMutex.

<!-- source: internal/plugins/isis/circuit/runtime.go -- fireEvents, called outside the table lock -->

## Trap: TLV 8 padding and the PDU length field

The hello encoder backfills the PDU length to the **unpadded** length. Appending
TLV 8 after that makes a receiver's decoder skip the padding. `padHello` rewrites
the PDU length field to the full padded length.

## Partial: the level-1 area mismatch reject is not logged

A level-1 area mismatch is **rejected**, so no adjacency forms. That is the
load-bearing security property and it is complete. The reason is returned as a
structured reject token, but the dispatch call site discards the returned
transition without emitting a log line. Emitting it is a small follow-up.

## Transport additions this layer required

The LAN three-way echo needs the frame source MAC threaded through to the state
machine, so the raw frame gained a source MAC field and the transport gained
circuit-info and ifindex-to-name accessors. For recreated control devices (such
as VPP LCP TAPs), the transport also gained `OnCircuitMoved`: `onCircuitMoved`
re-keys the engine's ifindex binding and updates `Circuit.SetIfIndex` under
`circuitLifecycleMu` and `circuitsMu` without firing `Teardown` or touching the
adjacency table, `localCircuitID`, SNPA, or Hello schedules, so the adjacency
FSM sees no event across a live socket rebind.

<!-- source: internal/plugins/isis/circuits.go -- onCircuitMoved -->
<!-- source: internal/plugins/isis/circuit/circuit.go -- Circuit.SetIfIndex, Circuit.LocalCircuitID, Circuit.SNPA -->

## Owned metrics

`ze_isis_adjacencies_up{level,interface,network_instance}` and
`ze_isis_adjacencies_total{level,network_instance}`. Both carry
`network_instance` (`default` or the VRF name), track published `(level, interface)`
keys so dropping to zero updates the gauge immediately, and delete their label
cells when a named instance is removed.
