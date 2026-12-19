# Spec: a BGP writer parked on a plugin keeps its peer from reconnecting

| Field | Value |
|-------|-------|
| Status | skeleton |
| Scope | protocol |
| Priority | P2 |
| Subsystem | bgp |
| Release reason | Shipped lifecycle defect: a plugin that stops taking the events Ze delivers to it holds a BGP session's write path, and the peer of that session does not reconnect until the plugin drains or stops |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Design tier | development tier |
| Implementation tier | development tier |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Task

Created at the closure of `spec-bgp-session-write-wedge` (2026-11-14), which
found this defect as its broken assumption A-3, did not cause it, and did not
fix it. That spec bounded every socket write and made every close interrupt a
writer blocked on the socket. A writer blocked on something else than the
socket is what remains.

The defect, as that spec's main thread read it at the producers on 2026-11-14.
It was not run, and the design of this spec reads each producer again:

- A session writer delivers the "sent" event to plugins while it holds the
  session's write path (`writeMu`): `writeUpdateBody` and `writeMessageHeld`
  (`internal/component/bgp/reactor/session_write.go`) call `onMessageReceived`,
  which reaches `Reactor.notifyMessageReceiver`
  (`internal/component/bgp/reactor/reactor_notify.go`, "Sent messages:
  synchronous delivery, no async channel") and from there the plugin's
  `Process.Deliver` (`internal/component/plugin/process/delivery.go`).
- `Process.Deliver` is a channel send whose only escape is the process's own
  context. A plugin that does not drain its event queue parks the writer
  there, and a socket close does not wake it.
- The parked writer also holds the adj-RIB-Out table mutex. That table is the
  Peer's, not the session's (`peer_run.go` `runOnce`: `session.adjOut =
  &p.adjOut`), so every session of the peer shares it.
- The close routine does not depend on the writer: the socket closes and
  `Session.Run` returns (`TestSessionEndsWhileWriterParkedOnPlugin`). But the
  session-end defer of `runOnce` joins the recovery worker (`joinRecovery`) and
  the initial-sync goroutine (`endInitialSync`), which wait on the locks the
  parked writer holds. So the peer does not reconnect until the plugin drains
  or stops, and the parked goroutine and the old session's locks stay until
  then.

What an operator sees today: one ERROR line and one event under
`doctor-bgp-write-path-held`, whose text names a plugin that does not take
events as the second cause, and a peer that stays down.

Goal: a plugin that stops taking events cannot keep a BGP peer from
reconnecting. The delivery wait either leaves the write path or gets a bound
the reactor owns, and the session-end path of the Peer never waits on a writer
parked on a plugin. A bound inside the plugin delivery seam is not available
(Constraints below).

Second item, same surface (the held-path report): the record that a close
reported a held write path, `Session.writePathHeldReported`
(`internal/component/bgp/reactor/session.go`), is kept on the Session and never
cleared, while the fact belongs to one connection. `reportUnsentNotification`
(`session_connection.go`) and `leaveCause` (`peer_close.go`) read it. On a
Session used for a second connection an earlier report would silence a later
missed-NOTIFICATION line and one `session-dropped`. It was reviewed as
unreachable past Established today, because a Peer runs one Session per run
cycle. The record belongs on the connection's claim (`socketClaim`).

Third item, a plugin kept busy by its own command (added 2026-12-18, read at the
producers, not run). The SDK runs a plugin's commands one at a time on its
callback loop (`bridgeEventLoop` and `eventLoop`,
`pkg/plugin/sdk/sdk_dispatch.go`), and bgp-rib does the work of each command
there. A source command such as `retain-routes` can wait up to 30 seconds
(`rpc.CancellableRequestTimeout`). Until it ends, every read command waits
behind it, and so does `show bgp peer`, which asks bgp-rib for its counts. In a
forked plugin the same loop also reads the events, so such a command is one way
a plugin stops taking them. The design decides where bgp-rib answers its read
commands. It can be a worker of the plugin, which changes nothing in
`pkg/plugin/rpc`.

Fourth item, the same shape in a failed start (added 2026-12-18, read, not run).
`Reactor.abortStartup` (`internal/component/bgp/reactor/reactor.go`) holds `r.mu`
while it stops the plugin server the reactor owns: it calls `Server.Stop`, which
waits for the plugins by itself (`pluginStopGrace`, three seconds), then waits up
to two seconds more, then up to two for the signal handler. A plugin or a signal
handler that calls the reactor meanwhile takes `r.mu`, so it ends only after the
wait gave up. Only a standalone reactor (`le chaos run`, tests) owns either.
`Reactor.cleanup` waits with the lock free. The same change in `abortStartup`
also has to refuse a second `StartWithContext`. `r.running` is false during the
whole standalone start, not only during an abort: the start lets go of `r.mu`
for its plugin waits and checks nothing else, so a second start can enter there
today. The design needs one "starting" state that covers the start and its
abort. It reaches no shipped path, so it does not hold the release: if it is all
that is left, it moves to a post-release spec.

Constraints already known:

- The delivery seam itself, `Process.Deliver` and its 64-slot event queue, is
  the subject of `plan/post-release/engineering/spec-review-bus-async-fanout.md`:
  its problem 1 is this same blocking send. Thomas postponed that spec on
  2026-11-14, with no design chosen, so the send stays as it is for the first
  release. The bound this spec needs is therefore its own to design, on the
  reactor's side: what is held across the delivery, and the session-end joins.
- The design treats that send as one that can block without limit. It adds no
  timeout, drop, second queue or worker to
  `internal/component/plugin/process/delivery.go`, and it changes nothing in
  `pkg/plugin/rpc`. The seam question is not put to Thomas again, and this
  spec takes no dependency on the postponed one.
- An event to a plugin is never dropped or reordered to free the writer. Route
  updates to a forwarding plugin rely on delivery in order and on cumulative
  acknowledgements (`ai/doors/bgp-engine.md`, Traps).
- `TestSessionDownFollowsBufferedDeliveries` pins that a peer's down follows
  its buffered deliveries, a contract with plugins.
- If the design finds that no reactor-only change closes the defect while the
  send can block without limit, it stops and reports that with the evidence.
  That finding puts this release fix in conflict with the postponement of the
  bus spec, and the choice between them is Thomas's.
- The current behavior of the delivery path, with diagrams of both directions,
  is in the postponed spec's Current Behavior section, read at the producers
  on 2026-11-14.

## Required Reading

- `ai/doors/system.md`, `ai/doors/bgp-engine.md`, `ai/doors/plugin-infra.md`
- `docs/architecture/core-design.md`, "Write Deadline" and the close sequence
- `docs/architecture/api/process-protocol.md`, event delivery
- `ai/digests/bgp-reactor.md`, `ai/digests/plugin-transport.md`
- `plan/learned/DESIGN-HISTORY.md`, BGP engine invariants (the session lock order)

## Current Behavior (MANDATORY)

- [ ] `internal/component/bgp/reactor/session_write.go` -> `writeUpdateBody`, `writeMessageHeld`: the sent event is delivered under `writeMu`
- [ ] `internal/component/bgp/reactor/reactor_notify.go` -> `notifyMessageReceiver`: a sent message is delivered synchronously
- [ ] `internal/component/plugin/process/delivery.go` -> `Process.Deliver`: a channel send with no timeout
- [ ] `internal/component/bgp/reactor/peer_run.go` -> `runOnce`: the session-end defer joins `joinRecovery` and `endInitialSync`
- [ ] `internal/component/bgp/reactor/session_connection.go` -> `reportWritePathHeld`, `reportUnsentNotification`

## Existing Mechanisms (MANDATORY)

To be completed at design. Known today:

| Mechanism | Where | This spec |
|-----------|-------|-----------|
| Bounded close routine | `session_connection.go` `closeConnWithin` | Does not apply to a writer parked on a plugin: it closes the socket and returns, and the writer stays parked |
| Held-path report | `session_connection.go` `reportWritePathHeld`, code `doctor-bgp-write-path-held` | Extends: the record of the report moves to the connection's claim |
| Plugin event delivery | `plugin/process/delivery.go` `Process.Deliver` | Does not apply: the send stays unchanged for the first release (`spec-review-bus-async-fanout` is postponed), so this spec bounds what the reactor holds across it |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
A session write whose sent event goes to a plugin that takes no events, followed by the end of that session.

### Transformation Path
To be written at design.

### Boundaries Crossed
To be written at design.

### Integration Points
To be written at design.

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| To be designed | → | To be designed | To be designed |

## Acceptance Criteria

- AC-1: with a plugin that takes no events and a peer whose session ends, the peer reconnects within a stated bound, without the plugin draining or stopping.
- AC-2: a held-path report on one connection of a Session does not silence the missed-NOTIFICATION line or the `session-dropped` event of a later connection of that Session.
- AC-3: while a bgp-rib source command waits, `show bgp peer` and a bgp-rib read command answer within a stated bound. A read that follows an event still sees what that event changed.
- AC-4: a start that fails ends while a plugin it waits for calls the reactor, without running out its two-second wait, and a second start during a start or its abort is refused.

## Risks & Assumptions

To be written at design.

## 🧪 TDD Test Plan

### Unit Tests

| Test | Asserts |
|------|---------|
| To be designed | To be designed |

## Files to Modify

To be decided at design.

## Implementation Steps

To be decided at design.

## Owned journal rows

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `lock-held-across-a-join.md` | 2026-11-14 | sent-event delivery to plugins under `writeMu` and the adj-RIB-Out mutex |
| `lock-held-across-a-join.md` | 2026-12-18 | AC-4: `Reactor.abortStartup` waits for the owned plugin server and the signal handler under `r.mu` |
| `per-request-state-on-a-shared-object.md` | 2026-11-14 | `Session.writePathHeldReported` kept per Session, never cleared |
| `slow-reader-stalls-a-shared-goroutine.md` | 2026-12-18 | AC-3: a bgp-rib read command waits behind a long one on the plugin's callback loop |

## Checklist

- [ ] Tests written
- [ ] Tests FAIL before the change
- [ ] Tests PASS after the change
- [ ] The targeted tests pass, run in the main checkout by the main thread: `./le test unit pkg path ./internal/component/bgp/reactor/` and the functional test the design names under `./le test bgp plugin`
