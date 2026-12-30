# Event History and FSM Transition Rings

An operator asks "what happened in the last N minutes?" and gets an answer with
no debug logging and no external tooling. Three rings supply it.

| Ring | Records | Command |
|------|---------|---------|
| global event ring | every event that reaches `deliverEvent()` | `show event recent [\| limit namespace <name>] [\| limit operation <id>] [\| first <N>]`, `show event namespaces` |
| per-peer BGP FSM | session FSM transitions | `show bgp peer \| history` for all peers or `show bgp peer \| limit name Ze2 \| history` for Ze2 |
| per-tunnel and per-session L2TP FSM | tunnel and session state transitions | `show l2tp tunnel history \| limit id <tid>`, `show l2tp session history \| limit id <sid>` |

<!-- source: internal/component/plugin/server/event_ring.go -- EventRing, Append, EventRecord, AppendWithMeta, appendWithOp, SnapshotWithOp -->
<!-- source: internal/component/plugin/server/dispatch.go -- deliverEvent, deliverEventWithContext, deliverEventCapturedInInstance -->
<!-- source: internal/component/plugin/server/engine_event.go -- EmitEngineEventContext -->
<!-- source: internal/component/plugin/server/engine_event_gateway.go -- newConfigEventGatewayWithContext, ConfigEventGateway.EmitConfigEvent -->
<!-- source: internal/component/bgp/reactor/peer_history.go -- fsmHistory, FSMTransition -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- registerBgpPeerPipes -->
<!-- source: internal/component/l2tp/fsm_history.go -- L2TP tunnel and session history -->

## The decisions

**The global ring taps `deliverEvent()`, the single dispatch point for every
event.** One append there captures everything, with no per-namespace
subscription to keep in sync. `deliverEventCaptured` records `EventRecord` via
`appendWithOp`, filling `Source` (`stampedSender`, emitter name, or `"engine"`),
`Subject` (`peerAddress`), `Direction`, and optional `OpID` (`opid.From(ctx)`)
from values already in scope.

**Config reloads propagate their `operation-id` through `ConfigEventGateway`.**
`Server.EmitEngineEventContext` routes through `deliverEventWithContext` without
changing `pkg/ze.EventBus`. During a reload transaction, `reload_tx.go` binds
the reload context into `newConfigEventGatewayWithContext(s, ctx)` so every
`config` namespace event (`verify`, `apply`, `rollback`, `complete`) carries the
reload's `operation-id` on `EventRecord.OpID`. Operators and AI agents filter
the ring by operation via `show event recent | limit operation <id>` (over MCP:
`pipe: [{"name": "limit", "args": ["operation", "<id>"]}]`), backed by
`EventRing.SnapshotWithOp`.

**Fixed-size circular buffer, overwrite-oldest, non-blocking append.** The emit
path allocates nothing. Capacity is fixed at compile time per ring type, and the
oldest entries are overwritten in silence.

**BGP history records session FSM transitions.** The command returns uppercase
`fsm.State` names in `from` and `to`, with the recorded `reason`. When a session
leaves `ESTABLISHED`, Ze appends the row after draining the receive delivery worker.
<!-- source: internal/component/bgp/reactor/peer_run.go -- Peer.runOnce -->
<!-- source: internal/component/bgp/reactor/peer_session_end.go -- Peer.leaveSession, Peer.sessionDown -->
<!-- source: internal/component/bgp/plugins/cmd/peer/peer.go -- buildPeerHistoryResponse -->

**L2TP reuses the same ring.** The tunnel and the session each own one, and a
transition is recorded where the state actually changes.

Nobody querying costs nothing. The ring rotates.

## Constraints

**The global ring appends BEFORE subscriber dispatch**, so an entry is visible
even when every subscriber rejected the event.

**BGP peer history belongs to the `Peer` struct instance.** Remove a peer and
add it back and the history starts fresh, because the old struct is collected.

**BGP peer history is read by the peer's full identity, its address and port.**
The reactor keys its peers by address and port, so two sessions configured on
one address with different ports are two peers with two rings, and the history
lookup takes the same key (`netip.AddrPortFrom(PeerInfo.Address,
PeerInfo.ConfiguredPort)`) in one map read. A lookup by the address alone would
answer one of the two peers for both.
<!-- source: internal/component/bgp/reactor/reactor.go -- Reactor.PeerFSMHistory -->
<!-- source: internal/component/plugin/types_bgp.go -- FSMHistoryProvider -->

**L2TP rings hold 16 entries per tunnel and per session.** A tunnel handshake
produces 3 to 5 transitions, so a ring covers several lifecycle iterations.

## Facts

| Fact | Source | Status | Date |
|------|--------|--------|------|
| `show bgp peer \| history` returns uppercase session FSM names in `from` and `to`, together with `name` (the configured peer name, when set), `address`, and the recorded `reason`, and no `peer` field. | internal/component/bgp/reactor/peer_run.go Peer.runOnce, internal/component/bgp/reactor/peer_session_end.go Peer.leaveSession, internal/component/bgp/reactor/peer_session_end.go Peer.sessionDown, internal/component/bgp/plugins/cmd/peer/peer.go buildPeerHistoryResponse, internal/component/bgp/plugins/cmd/peer/peer.go buildTransitionRow | verified: traced the transition producers and command serializer; the `name` field read in buildTransitionRow | 2026-12-15 |
