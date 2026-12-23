# BGP Finite State Machine

A walk-through of Ze's BGP FSM implementation, based on RFC 4271 Section 8.
For per-state runbooks and detailed wiring, see
[architecture/behavior/fsm.md](architecture/behavior/fsm.md).

## States

Ze implements the six states defined in RFC 4271. Each peer runs its own FSM in a
dedicated goroutine.
<!-- source: internal/component/bgp/fsm/state.go -- State, StateIdle..StateEstablished -->

| State | Value | Description |
|-------|-------|-------------|
| IDLE | 0x01 | Initial state, no connection |
| ACTIVE | 0x02 | Listening for incoming connection |
| CONNECT | 0x04 | Attempting outgoing connection |
| OPENSENT | 0x08 | OPEN sent, waiting for peer OPEN |
| OPENCONFIRM | 0x10 | OPEN received, waiting for KEEPALIVE |
| ESTABLISHED | 0x20 | Session established, exchanging routes |

## State Transitions

```
                ┌──────────────────────────────────────────┐
                │                                          │
                v                                          │
         ┌───────────┐                                     │
┌───────>│   IDLE    │<─────────────────────────────┐      │
│        └─────┬─────┘                              │      │
│              │                                    │      │
│              │ ManualStart                        │      │
│              v                                    │      │
│   ┌─────────────────────┐                         │      │
│   │                     │                         │      │
│   │  ┌────────┐   ┌─────┴────┐                    │      │
│   │  │CONNECT │   │ ACTIVE   │                    │      │
│   │  └───┬────┘   └────┬─────┘                    │      │
│   │      │              │                         │      │
│   │      │ TCP ok       │ TCP ok                  │      │
│   │      └──────┬───────┘                         │      │
│   │             │                                 │      │
│   │             v                                 │      │
│   │      ┌───────────┐                            │      │
│   │      │ OPENSENT  │─────── Error ──────────────┘      │
│   │      └─────┬─────┘                                   │
│   │            │                                         │
│   │            │ Receive OPEN                            │
│   │            v                                         │
│   │     ┌────────────┐                                   │
│   │     │OPENCONFIRM │─────── Error ─────────────────────┘
│   │     └──────┬─────┘
│   │            │
│   │            │ Receive KEEPALIVE
│   │            v
│   │     ┌────────────┐
│   └────>│ESTABLISHED │
│         └──────┬─────┘
│                │ Error / Notification
└────────────────┘
```
<!-- source: internal/component/bgp/fsm/fsm.go -- handleIdle, handleConnect, handleActive, handleOpenSent, handleOpenConfirm, handleEstablished -->

## Valid Transitions

| To State | Valid From |
|----------|-----------|
| IDLE | Any state (error/shutdown) |
| ACTIVE | IDLE, ACTIVE, OPENSENT when the TCP connection fails, CONNECT when it fails while the DelayOpen timer runs |
| CONNECT | IDLE, CONNECT, ACTIVE |
| OPENSENT | CONNECT, ACTIVE |
| OPENCONFIRM | OPENSENT, OPENCONFIRM, and CONNECT or ACTIVE when the peer's OPEN arrives while the DelayOpen timer runs |
| ESTABLISHED | OPENCONFIRM, ESTABLISHED |
<!-- source: internal/component/bgp/fsm/fsm.go -- handleIdle, handleConnect, handleActive, handleOpenSent, handleOpenConfirm, handleEstablished -->
<!-- source: internal/component/bgp/fsm/delay_open.go -- handleDelayOpen -->

## Events

**ManualStart:** Peer configured and enabled. From IDLE, transitions to CONNECT
(active mode) or ACTIVE (passive mode).
<!-- source: internal/component/bgp/fsm/fsm.go -- handleIdle, EventManualStart -->

**TCP Connection Established:** TCP handshake completes. From CONNECT or ACTIVE,
sends OPEN message and transitions to OPENSENT. With `timer { delay-open; }` set,
Ze keeps the state, sends no OPEN and starts the DelayOpen timer. When that timer
expires, Ze sends the OPEN and transitions to OPENSENT.
Ze also sends no OPEN while an import filter still waits for its data, such as the
IRR list of the peer
([the wait for a filter's data](architecture/behavior/peer-lifecycle.md#the-wait-for-a-filters-data)).
<!-- source: internal/component/bgp/fsm/fsm.go -- handleConnect, handleActive, EventTCPConnectionConfirmed -->
<!-- source: internal/component/bgp/fsm/delay_open.go -- handleDelayOpen -->

**Receive OPEN:** Valid OPEN message received. From OPENSENT, validates
capabilities, sends KEEPALIVE, transitions to OPENCONFIRM. While the DelayOpen
timer runs in CONNECT or ACTIVE, Ze answers with its own OPEN and a KEEPALIVE and
transitions to OPENCONFIRM directly.
<!-- source: internal/component/bgp/fsm/fsm.go -- handleOpenSent, EventBGPOpen -->
<!-- source: internal/component/bgp/fsm/delay_open.go -- handleDelayOpen -->

**Receive KEEPALIVE:** From OPENCONFIRM, transitions to ESTABLISHED. The session
is now exchanging routes.
<!-- source: internal/component/bgp/fsm/fsm.go -- handleOpenConfirm, EventKeepaliveMsg -->

**Error Events:** NOTIFICATION received, TCP error, or hold timer expired. These
transition to IDLE, with two exceptions. A TCP failure in OPENSENT, or in CONNECT
while the DelayOpen timer runs, transitions to ACTIVE. IDLE ignores all of them.
<!-- source: internal/component/bgp/fsm/fsm.go -- handleIdle, handleConnect, handleOpenSent, EventTCPConnectionFails -->

## Timers

| Timer | Default | Purpose |
|-------|---------|---------|
| Reconnect wait | 5s, doubling to 60s | Delay between connection attempts of a configured peer. The `timer { connect-retry; }` leaf (default 120s) does not change it: Ze reads that leaf for dynamic peers alone, as the time a disconnected one is kept. |
| Hold | Negotiated (min of local and peer, 0 disables) | Detect dead peer. Reset on KEEPALIVE/UPDATE received. |
| Keepalive | Hold / 3 | Send periodic KEEPALIVE messages. Runs from the entry into OPENCONFIRM. |
| Open Wait | 120s (`ze.bgp.openwait`) | Timeout waiting for OPEN in OPENSENT |
| Send Hold | max(8min, 2x negotiated hold) | Detect inability to send (RFC 9687). Set per peer with `send-hold-time`, which RFC 9687 Section 4.4 requires to exceed the hold time. Stopped when the negotiated hold time is zero, because such a session sends nothing by design. |
<!-- source: internal/component/bgp/fsm/state.go -- EventHoldTimerExpires, EventKeepaliveTimerExpires, EventConnectRetryTimerExpires -->
<!-- source: internal/component/bgp/reactor/session_write.go -- sendHoldTimerExpired, Send Hold Timer (RFC 9687) -->

## Capability Negotiation

During the OPEN exchange, each side declares its capabilities. Ze negotiates:
ASN4, ADD-PATH (per-family send/receive/both), Extended Message, Extended Next
Hop (per-family NH mapping), Graceful Restart, Long-Lived GR, Route Refresh,
Enhanced Route Refresh, BGP Role, Hostname, Software Version, and Link-Local
Next Hop.

The negotiated capabilities are hashed into a `ContextID` (uint16). Peers with
the same ContextID share the same encoding rules, enabling zero-copy forwarding.
<!-- source: internal/core/bgp/capability/capability.go -- capability codes and parsing -->
<!-- source: internal/core/bgp/context/registry.go -- ContextID hashing -->

## Collision Detection

When both peers initiate a connection simultaneously (RFC 4271 Section 6.8):

1. Compare BGP Identifiers (router-id)
2. Higher ID keeps its outgoing connection
3. Lower ID's connection is dropped

Each admitted incoming connection has its own Session before OPEN. Its shared
frame reader bounds and validates OPEN before collision resolution. A winning
candidate retains that same Session, socket, reader and timer deadlines after
the losing Session is cleaned up. An existing Established session retains its
connection and the candidate retires independently, with one exception. If the
peer advertised Graceful Restart for an address family on the established
session, the new connection replaces it (RFC 4724 Section 4.2). Admission
remains bounded to one pending candidate.
<!-- source: internal/component/bgp/reactor/session.go -- detectCollision, peerAdvertisedGRFamilies -->
<!-- source: internal/component/bgp/reactor/reactor_connection.go -- acceptOrReject -->
<!-- source: internal/component/bgp/reactor/incoming_candidate.go -- handlePendingCollision, resolveIncoming, adoptIncoming -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- runOnce -->

The Session factory installs wire observers before TCP. Their `plugin.PeerInfo`
carries the peer's AS as `rpc.RemoteAS`. When a dynamic peer's AS has not yet
been learned, `rpc.RemoteASOf` represents that absence as `remote as unknown`
(text) or no `remote.as` (JSON), never AS 0. See
[peer lifecycle](architecture/behavior/peer-lifecycle.md).
<!-- source: internal/component/bgp/reactor/peer_session_factory.go -- newSessionWithEpoch -->

## Connection Modes

Each peer has a `connection` setting:

| Mode | Behavior |
|------|----------|
| `active` | Dial out only |
| `passive` | Accept inbound only (RFC 4271 S8.1.1 PassiveTcpEstablishment) |
| `both` (default) | Both dial and accept. Collision detection resolves races. |
<!-- source: internal/component/bgp/reactor/peer_settings.go -- ConnectionMode -->

## Ze Implementation

Each peer has a run-loop goroutine and creates a new Session and FSM per
connection cycle. Session publication checks the stopping flag under the peer
lock; socket publication separately rejects a sealed Session. The FSM callback
notifies the reactor on ESTABLISHED transitions (triggering initial route sends)
and on session close (triggering peer-down events to plugins). A session loss
alone advances nothing on the `Peer`: the next session moves its forward
generation when it reaches Established, and so does stopping the peer; a reload that unbinds processes from a live
session moves the separate revocation epoch instead.
<!-- source: internal/component/bgp/reactor/peer.go -- Peer, StartWithContext -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- run, runOnce, SetCallback closure -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyPeerEstablished, notifyPeerClosed -->

TCP sockets are tuned for BGP: `TCP_NODELAY` (messages are application-framed),
`DSCP CS6` (RFC 4271 Appendix E, DSCP bits 0-2 set to 110), and half-close on
shutdown to ensure the remote peer reads pending NOTIFICATIONs.
<!-- source: internal/component/bgp/reactor/session_connection.go -- connectionEstablished, closeConn -->

Socket setup also installs an observed buffered writer. The receive path and
collision-winner handoff preserve original complete wire messages for observers;
parsed or transformed message callbacks are not a substitute for that wire feed.
<!-- source: internal/component/bgp/reactor/session_connection.go -- acceptWithOpen -->
<!-- source: internal/component/bgp/reactor/session_read.go -- readAndProcessMessage -->

Hold timer expiry: Ze grants no reprieve. Every expiry runs the action list of
RFC 4271 Section 8.2.2, Event 10. Ze sends NOTIFICATION code 4 (Hold Timer
Expired) and stops the session. A CPU-congested Ze drops the session.
<!-- source: internal/component/bgp/reactor/session.go -- OnHoldTimerExpires callback -->

## Per-State Runbooks

For detailed per-state documentation (entry wiring, events handled, timers,
wire side effects, RFC deviations, tests):

| State | Runbook |
|-------|---------|
| Idle | [architecture/behavior/fsm-idle.md](architecture/behavior/fsm-idle.md) |
| Connect | [architecture/behavior/fsm-connect.md](architecture/behavior/fsm-connect.md) |
| Active | [architecture/behavior/fsm-active.md](architecture/behavior/fsm-active.md) |
| OpenSent | [architecture/behavior/fsm-open-sent.md](architecture/behavior/fsm-open-sent.md) |
| OpenConfirm | [architecture/behavior/fsm-open-confirm.md](architecture/behavior/fsm-open-confirm.md) |
| Established | [architecture/behavior/fsm-established.md](architecture/behavior/fsm-established.md) |
| Peer lifecycle | [architecture/behavior/peer-lifecycle.md](architecture/behavior/peer-lifecycle.md) |

## RFC References

- **RFC 4271** Section 8: BGP FSM specification. See [standards/rfc/short/rfc4271.md](../standards/rfc/short/rfc4271.md).
- **RFC 9687**: Send Hold Timer. Ze implements this as `max(8min, 2x the negotiated hold time)` unless `send-hold-time` names a value, and stops it when the negotiated hold time is zero.
- **RFC 5082**: TTL Security / GTSM for session protection.
- **RFC 2385**: TCP MD5 authentication.

## Further Reading

| Topic | Document |
|-------|----------|
| Architecture overview | [architecture.md](architecture.md) |
| Full design document | [DESIGN.md](DESIGN.md) |
| Wire format: messages | [architecture/wire/messages.md](architecture/wire/messages.md) |
| Wire format: capabilities | [architecture/wire/capabilities.md](architecture/wire/capabilities.md) |
