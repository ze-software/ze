# Spec: peer-leaves-the-peer-parser-never-reads

| Field | Value |
|-------|-------|
| Status | design |
| Scope | config |
| Priority | P1 |
| Subsystem | bgp |
| Release reason | Accepted peer settings must reach behavior rather than disappear in the parser. |
| RFC gaps | - |
| Depends | - |
| Phase | - |
| Handoff | - |
| Updated | 2026-12-18 |

Recovery after compaction: `.claude/rules/post-compaction.md`.

## Disposition (2026-12-07): REWORK, scope narrowed by the owner

| Field | Value |
|-------|-------|
| Checked at | `5c34d4231b` |
| Verdict | REWORK: the defect still exists for five of the ten leaves the spec first named |
| Already done | `behavior auto-flush` deleted on 2026-10-23. `connection link-local` and `attach process content attribute` deleted (YANG revision 2026-09-20), proven by `TestRemovedPeerLeavesAreRefusedRatherThanAccepted`. `attach process processes` and `processes-match` left with `attach`, and the owner dropped them from this spec |
| Still open | `rib adj in`, `rib adj out`, `rib out group-updates`, `rib out auto-commit-delay`, `rib out max-batch-size`: declared in `grouping peer-fields`, read by nothing |
| Would overturn it | A reader of the peer `rib` container added after `5c34d4231b` |

## Owner decisions (2026-11-24)

| Scope / leaves | Decision |
|----------------|----------|
| `attach/process/{processes, processes-match, content/attribute}` | Drop from this spec; `spec-explicit-plugin-and-attach-config` (closed) removed `attach`. |
| `connection/link-local`, `rib/out/group-updates` | Delete both duplicate leaves (`session/link-local` and `behavior/group-updates` are the live surfaces). |
| `rib/adj/in`, `rib/adj/out` | Delete both leaves; plugin loading and bus scope control Adj-RIB storage. |
| `rib/out/auto-commit-delay`, `rib/out/max-batch-size` | Keep and wire per-peer outbound batching (`auto-commit-delay` and `max-batch-size`) so configured values actually control flush delay and batch size (updated 2026-11-24). |

## Correctness fix (2026-12-08): the initial sync's drains frame a queued command as the direct write does

Decided by the main session, not by the owner, because the rules already
answer it: a logic bug is fixed, never put to Thomas as a question.

| Field | Value |
|-------|-------|
| Defect | One update command carrying several NLRIs reached the wire as one UPDATE when it arrived after the initial sync, and as one UPDATE per NLRI when it arrived before the queueing gate opened: `queueAnnounceForPeerWithFallback` queued one `peerOp` per NLRI, and both drains built one UPDATE per `peerOp`. The framing depended on timing, so the ExaBGP-compatibility functional test `api-attributes-path`, whose helper announces two NLRIs at start, failed on GitHub CI on a loaded host: its recording, which is what ExaBGP sends, holds one UPDATE |
| Fix | Each command call stamps the NLRIs it queues with one batch number (`Peer.nextQueuedBatch`, `peerOp.Batch`). Both drains send a run of consecutive entries of one batch as one UPDATE (`queuedAnnounceRunLocked`, `buildQueuedAnnounceLocked`, `buildQueuedRoutesUpdate`), bounded at 1024 NLRI octets (`queuedRunNLRIOctetsMax`), so a larger command leaves in several UPDATEs. A run ends at any entry another caller queued in between, so the queue's order holds. `behavior group-updates false` and a route queued on its own (`QueueAnnounce`, batch 0) still leave one route per UPDATE. Queued withdrawals are unchanged, one UPDATE per queued withdrawal. The page is `docs/architecture/update-building.md`, the paragraph after `nlriUnitLen` |
| Why | Framing that depends on when a command arrives is a defect: this spec's own "Alternatives set aside" refuses a design under which "one route would reach the wire in two shapes by timing". ExaBGP compatibility is an agreed design, and its recording expects one UPDATE for the command |
| What it replaces | The statements below that the sync's drains write "one UPDATE per queued operation" and that packing there "changes the UPDATE count of a path the owner did not ask to change". Both were this spec's author's reasoning, never an owner ruling, and they are amended in place |
| What stays | This spec's own packing scope. The drains frame one command's NLRIs together and pack nothing across separate commands; packing several commands' operations that share attributes stays the timed flush's alone |

## Owned journal rows

Moved here on 2026-11-14 from `plan/release/fixes/spec-yang-single-source-of-truth.md`, whose leaf gate (piece E) will refuse any of these leaves still unread; this spec owns wiring or deleting them.

| Class file | Date | Surface (short) |
|------------|------|-----------------|
| `unwired-feature.md` | 2026-08-29 | `rib/out/auto-commit-delay`, `max-batch-size` have no reader |
| `unwired-feature.md` | 2026-09-06 | `behavior/manual-eor` now read; `behavior/auto-flush` still has no reader |

The 2026-09-06 row is already true in the code: `behavior manual-eor` is read
and tested, and `behavior auto-flush` is deleted. The work that closes this
spec marks it resolved with the 2026-08-29 row.

## Task

**What the operator is promised.** Five leaves of `grouping peer-fields`
(`internal/component/bgp/yang/ze-bgp-conf.yang`) promise per-peer behavior
under `rib`. `rib adj in` says "Store received routes in Adj-RIB-In, before
policy" and `rib adj out` says "Store advertised routes in Adj-RIB-Out, after
policy". `rib out group-updates` says "Pack routes with identical attributes
into one UPDATE". `rib out auto-commit-delay` says "Milliseconds to wait before
Ze flushes pending route changes to the peer", and `rib out max-batch-size`
says "Maximum number of route changes in one flush cycle". Each reads as a
switch, a delay or a limit the operator sets on one peer.

**What Ze does instead.** Nothing reads them. `parsePeerSettings`
(`internal/component/bgp/reactor/config.go`) never takes `rib` off the peer
map, and no Go file outside the generated schema holds `auto-commit-delay`,
`max-batch-size` or their Go spellings. The configuration commits, and every
route change still leaves at once, one UPDATE for each. `max-batch-size` is an
`int32`, so `-1` commits too.

**What closing it means.** The owner decided each leaf on 2026-11-24. Three are
deleted, because another surface already owns the fact: `behavior
group-updates` is the packing switch the reactor reads, and Adj-RIB storage is
decided by which RIB plugins run and by bus scope, never by a peer leaf. Two
are wired: `rib out auto-commit-delay` becomes a per-peer delay that holds the
route changes of the update command and writes them together, packed, and `rib
out max-batch-size` caps how many leave in one timed flush. The spec stays open
until all five are answered, because a leaf left unanswered is still accepted
at commit and still does nothing.

**History.** The spec first named ten leaves. The other five were deleted or
dropped as the disposition table says. A stopped implementation run of
2026-09-06 landed adjacent work inside another spec's commit: `behavior
manual-eor` reached the wire, `Reactor.AddDynamicPeer` reads the tree it is
given, and `ze.test.bgp.port` has one declaration. The debt that run recorded,
no reactor unit test for `PeerSettings.ManualEOR`, is paid:
`TestManualEORPeerReceivesOnlyTheRequestedMarker`
(`internal/component/bgp/reactor/reactor_api_forward_test.go`) proves a
`manual-eor` peer receives no automatic End-of-RIB.

## Required Reading

### Architecture Docs
- [ ] `ai/doors/bgp-engine.md` - the engine's outside contracts and traps
  → Constraint: two UPDATE split paths exist, one for built routes and one for forwarded bytes, and they do not serve each other's traffic. A packed UPDATE this spec builds is a built route and goes through the built-route split.
  → Constraint: the recent-UPDATE cache is acknowledged cumulatively by a forwarder, so anything that holds forwarded UPDATEs for one destination holds cache entries for all of them.
- [ ] `ai/doors/config-yang.md` - schema, validation and delivery
  → Constraint: config values arrive as strings, so the two leaves are read through the string-coercing map readers the peer parser already uses, never by a direct numeric assertion.
  → Constraint: a rule that lives only in a live verify callback passes `ze config validate` and fails at start, so the cap-without-delay refusal lives in the peer parser, which both paths run.
- [ ] `ai/doors/system.md` - goroutines and shared machinery
  → Constraint: a goroutine is a long-lived worker on a channel, never one per event (`ai/rules/goroutine-lifecycle.md`).
- [ ] `ai/rules/performance.md` - hot-path encoding
  → Constraint: the flush builds into the pooled build buffers the queue drains already take, and finding a run of operations that pack together allocates nothing per operation.

### RFC Summaries
- [ ] `standards/rfc/short/rfc4271.md` - the UPDATE message
  → Constraint: one UPDATE carries one set of path attributes for every NLRI in it (Section 4.3), so only operations with equal attributes share an UPDATE.
- [ ] `standards/rfc/short/rfc4724.md` - End-of-RIB
  → Constraint: the marker says the initial update is complete, so no held route operation may follow a marker that was asked for after it.

**Key insights:**
- The peer operation queue (`opQueue`) is the one place a peer's route operations are still routes, in order, and not yet UPDATE bytes. A delay can only batch there.
- Today a non-empty queue with the session's gate open is a state nothing drains, and three readers rely on it. The delayed flush makes that state reachable, so each reader is decided below.
- A full queue refuses the operation. A delay that fills the queue must slow the producer, never drop its routes.

## Current Behavior (MANDATORY)

**Source files read:**
- [ ] `internal/component/bgp/yang/ze-bgp-conf.yang` - `container rib` holds `container adj { leaf in; leaf out }` (booleans, no default) and `container out` with `group-updates` (boolean, default true), `auto-commit-delay` (`uint32`, default 0, no range, no units) and `max-batch-size` (`int32`, default 0, so a negative value is accepted). `behavior op-queue-size` is `uint32` with range `1..2000000`
- [ ] `internal/component/bgp/reactor/config.go` - `parsePeerSettings` reads `behavior` (`op-queue-size`, `group-updates`, `rs-fast-path`, `manual-eor`) and refuses a bad `op-queue-size` by name; it never reads `rib`
- [ ] `internal/component/bgp/reactor/peer.go` - each peer owns `opQueue`, a FIFO of `peerOp` (announce, withdraw, teardown, route-refresh marker) bounded by `opQueueMax`. `shouldQueue` and `queueGateClosedLocked` answer "queue" when the peer is not Established, while the session's initial sync holds its gate (`Session.sendingInitialRoutes`), while the session is tearing down, and whenever the queue is not empty. `queueAnnounce` and `QueueWithdraw` return `ErrOpQueueFull` at the limit, drop the operation and raise the op-queue-full doctor warning. A queued withdrawal of an accepted redistribution original retires the queued announce it cancels (`retireQueuedAcceptedLocked`); any other announce and its withdrawal are both written, in order. `teardownOfResult` writes a teardown at once on an Established session whose sync has ended, and queues it only during the sync or with no session. `forwardOrderHold` parks a forwarded UPDATE only during the initial sync or a replay fence, and its comment states that a non-empty queue with an open gate is one "nothing will drain"
- [ ] `internal/component/bgp/reactor/peer_initial_sync.go` - the initial sync is the only drainer. Its main drain and `drainAndCloseQueueGate` each walk the queue by index under the peer lock, release the lock around every send. Since 2026-12-08 (correctness fix above) they write a run of consecutive announces one command queued (one `peerOp.Batch`) as ONE UPDATE, bounded at 1024 NLRI octets (`buildQueuedAnnounceLocked`, then `sendUpdateOwnedWithSplit`); a route queued on its own, or any route of a `group-updates false` peer, leaves alone, and a queued withdrawal leaves one UPDATE each (`sendQueuedWithdrawal`). Neither drain packs across separate commands. `drainAndCloseQueueGate` empties the queue and opens the gate under one hold of the lock. Two drains running at once would each slice the queue by their own count
- [ ] `internal/component/bgp/reactor/reactor_api_batch.go` - the update command reaches a peer through `announceNLRIBatch` and `withdrawNLRIBatch`, the only two callers of the queue for routes. An Established peer past its sync is written at once, and one command's NLRIs share an UPDATE when `behavior group-updates` is true. `queueAnnounceForPeerWithFallback` queues one operation per NLRI, each stamped with the call's batch number (`Peer.nextQueuedBatch`), so the drains frame a queued command as the direct write frames it (since 2026-12-08; before, a queued command lost its grouping). A destination-owned write and a maintenance receipt never join the queue. `destinationBatchQueues` sends an ordinary withdrawal to the forward queue, not the peer queue, while forwarded UPDATEs are owed to the peer (`withdrawBehindForwards`). `queuedWithdrawal.update` frames one withdrawal from the command it came from, through a batch that already takes several NLRIs. `commitToPeer` (named commit) builds and sends inside its call through `rib.CommitService`
- [ ] `internal/component/bgp/reactor/reactor_api_forward.go` - an End-of-RIB request for a peer that `shouldQueue` reports as queueing stands an automatic (replay) marker down, because the sync writes its own, and sends an explicit marker to the forward queue, where the worker holds it only while `forwardOrderHold` holds
- [ ] `internal/component/bgp/reactor/peer_send.go` - `sendRefreshMarker` queues a BoRR or EoRR behind a non-empty queue, so the drain writes it in its place
- [ ] `internal/component/bgp/reactor/peer_sync_owed.go` and `reactor_api.go` - `syncOwed` reports a non-empty queue as owed work with the reason "routes queued before its session came up are not written yet", and `DrainPeerSync` waits on it
- [ ] `internal/component/bgp/reactor/peer_settings_apply.go` - `hotSwappableSettings` carries `OpQueueSize` to a running peer without a restart, and `applyHotSwappableSettingsTracked` recomputes `opQueueMax` under the peer lock
- [ ] `internal/component/bgp/reactor/peer_rib_routes.go` - `buildQueuedRoutesUpdate` builds a queued route and the run of same-command routes that follows it into one pooled 4096-byte slot, attributes from the front and every NLRI at the tail, and refuses a build that does not fit; `buildQueuedAnnounceLocked` (`peer_queued_announce.go`) then builds the first route alone, which is what every queued route was before 2026-12-08
- [ ] `internal/component/bgp/rib/commit.go` - `CommitService` groups routes by attributes for the named commit, allocates its buffers and encodes attributes with the destination context, which the queue's builder deliberately does not
- [ ] `internal/component/bgp/reactor/reactor_readvertise.go` and `update_delay.go` - a peer starts long-lived workers with its run loop (`readvertiseWorker`), and timed holds use the injected clock
- [ ] `internal/component/bgp/reactor/peer_run.go` - the session-end path clears the session and leaves the queue for the next one
- [ ] `internal/component/bgp/config/removed_peer_leaves_test.go` - `TestRemovedPeerLeavesAreRefusedRatherThanAccepted` loads a config naming a deleted leaf and requires a refusal that names it, with a control case
- [ ] `internal/exabgp/migration/migrate_serialize.go` - a branch writes an `adj { }` block when a tree holds an `adj` container; no migration code builds one, so the branch is dead
- [ ] `test/ui/cli-completion-rib-out.ci`, `test/editor/completion/bgp-rib.et` - expect `group-updates`, `auto-commit-delay` and `max-batch-size` under `rib out`
- [ ] `test/ui/cli-completion-value-bool.ci` - completes a boolean under `bgp/peer/peer1/rib/adj`

**Behavior to preserve:**
- `behavior group-updates`, `behavior op-queue-size` and `behavior manual-eor` keep their meaning.
- With `auto-commit-delay 0`, the default, every route change is written as it is today: same bytes, same order, same moment.
- For one peer, the route operations of the update command leave in the order they were accepted. A withdrawal never overtakes the announce it follows.
- The initial sync, its two drains, its End-of-RIB and the replay fence write what they write today: one UPDATE per queued command batch, framed as the direct write frames it (one route each under `group-updates false`, several UPDATEs past 1024 NLRI octets), and one per other queued operation (correctness fix of 2026-12-08). The drains pack nothing across separate commands.
- Forwarded UPDATEs, a peer's configured routes and a named commit are written as today, whatever the delay.
- A teardown is never delayed.
- A queue the peer cannot drain (not Established) still refuses at its limit and raises the doctor warning.

**Behavior to change:**
- `rib adj in`, `rib adj out` and `rib out group-updates` are refused as unknown leaves, and the `adj` container leaves the schema.
- `rib out auto-commit-delay N`, N above 0: an announce or a withdrawal of the update command for an Established peer waits in the peer's queue and is written when N milliseconds have passed since the first waiting operation was accepted.
- A timed flush packs consecutive operations that can share an UPDATE into one, when `behavior group-updates` is true.
- `rib out max-batch-size M`, M above 0: a timed flush writes at most M route operations, and the rest wait for the next one, N milliseconds later.
- `max-batch-size` above 0 with no delay is refused. Both leaves gain a range, and `max-batch-size` stops accepting a negative value.

## Existing Mechanisms (MANDATORY)

| Mechanism | Where (file + symbol, or page + section) | What it does today | This spec (extends, replaces, or does not apply, with the reason) |
|-----------|------------------------------------------|--------------------|-------------------------------------------------------------------|
| Peer operation queue and its gate | `internal/component/bgp/reactor/peer.go` `opQueue`, `shouldQueue`, `queueGateClosedLocked`, `queueAnnounce`, `QueueWithdraw` | Holds a peer's route operations in order while the peer cannot send them, and queues every later operation behind a non-empty queue | Extends: a configured delay is one more reason the update rail queues, and the queue is where delayed operations wait. No second buffer is built |
| Queue drain | `internal/component/bgp/reactor/peer_initial_sync.go`, the main drain of `sendInitialRoutes` and `drainAndCloseQueueGate` | Writes queued operations in order, releasing the peer lock around each send. Since 2026-12-08 a run of consecutive announces one command queued leaves as one UPDATE (`queuedAnnounceRunLocked`, bounded at 1024 NLRI octets), and every other operation leaves one UPDATE each | Extends: the delayed flush is the same walk, given a bound and the packing of consecutive operations of separate commands that share an UPDATE. The three drains exclude one another |
| Queue bound | `behavior op-queue-size`, `opQueueMax`, `ErrOpQueueFull`, the op-queue-full doctor code | Refuses a new operation at the limit and tells the operator | Extends: when the delay is what filled the queue, the producer flushes it and then queues, so the limit slows the producer instead of dropping its route. The refusal stays for a peer that cannot send |
| Packing switch | `behavior group-updates`, `PeerSettings.GroupUpdates`, read by the direct update rail and the static-route sender | Packs NLRI sharing attributes into one UPDATE | Extends: the flush reads the same switch. `rib out group-updates` duplicated it and is deleted |
| Queued withdrawal framing | `internal/component/bgp/reactor/reactor_api_batch.go` `queuedWithdrawal.update` | Frames a queued withdrawal as its command would have been written directly, through a batch of one NLRI | Extends: the flush hands it the whole run of withdrawals that one framing serves |
| In-place settings swap | `internal/component/bgp/reactor/peer_settings_apply.go` `hotSwappableSettings`, `applyHotSwappableSettingsTracked` | Carries `op-queue-size` and other local settings to a running peer without a session restart | Extends: the two leaves join the set |
| Per-peer long-lived worker | `internal/component/bgp/reactor/reactor_readvertise.go` `readvertiseWorker`, started beside the peer's run loop | Coalesces re-advertisement wakes on a channel for the life of the peer | Extends by pattern: the flush gets its own worker of the same shape. The re-advertisement worker is not reused, because its cooldown loop would sit on a flush wake |
| Sync quiescer | `internal/component/bgp/reactor/peer_sync_owed.go` `syncOwed`, `DrainPeerSync` | Waits while a peer's queue holds operations | Extends by use: a delay-held queue is already counted as owed. Its reason text is reworded to cover both causes |
| Removed-leaf refusal | `config.LoadConfig`, `TestRemovedPeerLeavesAreRefusedRatherThanAccepted` | Refuses an undeclared leaf by name | Extends by use for the three deleted leaves |
| Named commit | `internal/component/bgp/reactor/reactor_api_batch.go` `commitToPeer`, `internal/component/bgp/rib/commit.go` `CommitService` | Sends an operator-named set of routes inside one call, grouped by attributes | Does not apply: it is operator-driven and encodes through another builder, whose bytes differ from the queue's for a forwarded AGGREGATOR. The names share the word "commit" and nothing else |
| Forward-order hold | `internal/component/bgp/reactor/peer.go` `forwardOrderHold`, the destination's forward queue | Parks forwarded UPDATEs behind the initial sync and the replay fence | Does not apply: forwarded UPDATEs are not delayed (Key Design Decisions). Its comment about the only drainer is corrected in the same change |

## Design documents

| Document | Section | Derived from | Binding statement | Verdict | How this design stands against it |
|----------|---------|--------------|-------------------|---------|-----------------------------------|
| `ai/rules/goroutine-lifecycle.md` | Directives | rule the work is under | "Every goroutine MUST be a long-lived worker reading a channel" | agrees | The flush runs on one worker per peer, started with the peer and woken through a channel by one timer. No goroutine is started per held operation or per flush |
| `ai/rules/performance.md` | Common Mistakes | rule the work is under | "A per-UPDATE, per-route or per-NLRI function MUST NOT allocate" | agrees | The flush builds into the pooled build buffers the drains already take, hands the queue's own builder, which since 2026-12-08 takes a run of one command's NLRI in the same slot, a run that spans commands, and finds a run by comparing an operation with the one before it. The named commit's grouper, which allocates per UPDATE, is not used |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Route distribution that is not normal BGP distribution is controlled on the bus only, never on a BGP peer" | agrees | The row is about whether a route goes to the RIB or comes from it. The two leaves that stay decide neither: they schedule when the update command's routes are written to the peer. The spec deletes the two peer leaves that read as RIB storage switches (`rib adj in`, `rib adj out`). Whether a container named `rib` should remain on a peer at all is C-1 |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "it keeps the line intact and places an inline" | agrees | The spec adds no implied line and does not touch the implied display |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Everything on the bus is a participant named by its configuration path" | agrees | No participant, message or registration is added |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "list written on a participant replaces the destinations its messages have by registration" | agrees | Bus destinations are not read or changed |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "list limits who may address a participant" | agrees | Bus receive lists are not read or changed |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "A send and a receive allow-list of message names" | agrees | The update command keeps its permission check; the delay acts after it |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "compile into one filter per participant" | agrees | No bus filter is added or compiled differently |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "The bus does not arbitrate between participants" | agrees | The queue orders operations by acceptance, whoever sent them, and picks no winner |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "One display shows every registered default beside what the operator wrote" | agrees | Both leaves have a schema default of 0, shown by the display that already shows defaults; nothing is implied |
| `docs/architecture/api/architecture.md` | Design decisions | `internal/component/bgp/reactor` | "Keep allowing plaintext gNMI on loopback" | agrees | No listener is touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "The pipe wins: a command path names the subject and stops" | agrees | No command or pipe is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "A pipe operation works on the answer of the command before it" | agrees | No pipe operation is added, and the update command's answer is unchanged |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "reserve storage for its restart marker before it is needed" | agrees | The restart marker and the teardown paths that read it are not changed; a teardown is never delayed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "a record holding scalar keys beside a nested list renders its scalar key-value block above" | agrees | No command output is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "views are declared command-owned pipe operations" | agrees | No peer view or subcommand is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "are declarative through configuration editing and" | agrees | The two settings are configuration leaves applied by `commit`; no request command is added |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "The shell commands `ze interface up`, `down`, `mtu` and `mac` stay" | agrees | No interface command, shell or CLI, is touched |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "Each operational subject owns one rich, logically nested data tree" | agrees | No operational subject or its tree is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "are standard pipe commands across subjects" | agrees | No pipe command is added or changed |
| `docs/architecture/api/commands.md` | Design decisions | `internal/component/bgp/reactor` | "Human rendering (`\| text` and `\| table`) fits the terminal horizontally" | agrees | No rendering is touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/reactor` | "Every engine operation names the message it carries or" | agrees | No engine operation is added |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/reactor` | "Engine-to-plugin event delivery never drops events on queue overflow" | agrees | Event delivery is not touched. In the same spirit the delay never drops a route operation at the peer queue's limit: the producer flushes and then queues |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/reactor` | "a plugin that only an optional dependency edge loads" | agrees | Plugin loading is not touched |
| `docs/architecture/api/process-protocol.md` | Design decisions | `internal/component/bgp/reactor` | "Narrow exception to the 2026-11-23 bus-filter profile rule" | agrees | A queued announce carries the AS_SET grant it was accepted with, and a packed run joins only operations whose grant is equal, so no route gains or loses it by being packed |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Ze excludes BGP route-flap dampening (RFC 2439), including opt-in support" | agrees | The delay holds every operation of the update command for the same time whatever its history, and suppresses none |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "Interface and neighbor change re-advertisement runs the first flip immediately" | agrees | The re-advertisement worker gains no delay. The delay is off by default and is the operator's own setting on one peer, not an unconditional settle delay |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "The unit of an interface or neighbor change re-advertisement is the candidate family" | agrees | The unit of a re-advertisement is not changed |
| `docs/architecture/bgp/interface-event-reactions.md` | Design decisions | `internal/component/bgp/reactor` | "A peer's link scope is published by the watch fan-out" | agrees | Link scope publication is not touched |
| `docs/architecture/bgp/structural-forwarding.md` | Design decisions | `internal/component/bgp/reactor` | "Record the exact count, latest reason and time for each peer and route refusal class" | agrees | The flush records a refused route through the calls the drains already make, and a refused packed UPDATE counts every route it carried |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/yang` | "The short form at the edge of the tree is a screen display only" | agrees | The two leaves are ordinary leaves in a container; the printer is not changed |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/yang` | "A list the printer groups into one multi-entry block prints its entry on the list's own line" | agrees | No list is added |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/yang` | "A validation hint whose line is the line that opens a context" | agrees | The cap-without-delay refusal names the peer and both leaves through the existing peer refusal; hint placement is not changed |
| `docs/architecture/config/syntax.md` | Design decisions | `internal/component/bgp/yang` | "A deactivated list entry never shares its key with another entry of the same list" | agrees | No list or key rule is touched |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/yang` | "we should use/store the hash of the yang we pre-compiled" | agrees | The schema changes in the `.yang` source and is regenerated; no compiled declaration is edited by hand |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/yang` | "A fresh download generates the built-in YANG cache on its first build" | agrees | No generated YANG Go file or cache manifest is committed |
| `docs/architecture/config/yang-config-design.md` | Design decisions | `internal/component/bgp/yang` | "The interactive CLI and config editor follow shell key conventions" | agrees | The editor's keys are not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A commit fails when it configures a feature that programs only the Linux kernel" | agrees | The two settings program no data plane |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "A configuration that holds such a mismatch is refused at daemon start as well as at commit" | agrees | No data-plane mismatch is involved. The spec's own refusal, a cap without a delay, is likewise one verdict from the peer parser at validate, commit and load |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The VPP firewall verifier, not a YANG annotation, decides whether" | agrees | The firewall is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Every data-plane selector names the plane it programs" | agrees | No selector is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "BGP egress next-hop rewriting belongs exclusively in the export filter chain" | agrees | The flush resolves a queued route's next hop exactly as the sync's drain does and adds no rewrite surface |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Egress export chains configure next-hop rewriting through one underlying" | agrees | The export chain is not changed |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "are BGP engine steps compiled into" | agrees | No chain step is added |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "use standard last-write-wins folding while the auto-appended trailing" | agrees | A packed UPDATE passes the export chain the way a single-route UPDATE of the queue does |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Explicit next-hop addresses in" | agrees | Policy next-hop sets are not changed |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "applies only to forwarded routes and preserves the originator-chosen next hop on locally originated routes" | agrees | The flush writes held routes as originated routes, with the owner facts each operation was queued with, so the trailing `next-hop:auto` still leaves their next hop alone. A run joins only operations whose next hop and owner facts are equal |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Every automatic filter-chain member Ze inserts" | agrees | No chain member is inserted |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Ze always starts. The configuration of one service never makes" | agrees | The cap-without-delay refusal takes the path the `op-queue-size` refusal takes, so a bad peer is reported and ze starts |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "is superseded for the start: ze starts, that feature stays off" | agrees | No data-plane mismatch is involved |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "The two rows of 2026-11-26 above hold for the additional services only" | agrees | Which service holds the boot is not changed |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "fails at boot, ze keeps only the management plane running" | agrees | Plugin boot failure handling is not touched |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "reaches the peers without the reactor lock" | agrees | The subscriber's path is not touched. The flush takes the peer's own lock and never asks for `r.mu`, and no caller runs it while holding `r.mu` (A-2, the row of 2026-12-18 on the same page) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An incomplete BGP peer definition, an undecodable peer family or a dynamic group" | agrees | A peer refused for a cap without a delay is reported for that peer by the existing peer refusal, and ze stays in service |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "An accepted configuration commit retries every BGP neighbour whose effective definition requires re-establishment" | agrees | The two settings are applied live through the in-place settings swap, so a neighbour whose delay or cap changes keeps its session (AC-9) |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "are leaf-lists, so the config editor adds, removes and places one member at a time" | agrees | The firewall schema is not touched; both leaves here are single values |
| `docs/architecture/core-design.md` | Design decisions | `internal/component/bgp/reactor` | "Table-0 MPLS ingress pushes flow through" | agrees | MPLS is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "answers a route refresh the way ExaBGP does" | agrees | The refresh answer is not changed. Its routes and its EoRR keep their order through a delay-held queue (AC-17) |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "Use the 5.0 format for API 4 neighbor inspection" | agrees | Neighbor inspection is not touched |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "An ExaBGP script is an ordinary bus endpoint that runs the wrapper" | agrees | No runner or config root is added; the migration loses only a dead serializer branch |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "The routes of a migrated ExaBGP script skip the RIB, and the switch is on the bus, never on the BGP peer" | agrees | Migration writes neither leaf, and with the default delay of 0 a script's commands go to the peer exactly as written, grouping kept. The two leaves are no RIB or distribution switch. An operator who sets a delay on such a peer asks for its commands to be packed |
| `docs/architecture/exabgp-bridge.md` | Design decisions | `internal/exabgp/migration` | "ExaBGP wrapper endpoints request" | agrees | Event transport to the wrapper is not touched |
| `docs/architecture/plugin/plugin-system.md` | Design decisions | `internal/component/bgp/config` | "a command that parses a config starts each declared external program in query mode" | agrees | Offline validation is not changed; the new refusal is in the peer parser, which it already runs |
| `docs/architecture/meta/role.md` | Design decisions | `internal/component/bgp/reactor` | "Follow the RFC, BIRD and FRR for a private-ASN OTC at the Internet edge" | agrees | A held route leaves with the attributes it was queued with; the flush neither adds, rewrites nor strips an OTC Attribute, and it writes through the same final writer as the drains, so whatever withholds such a route today still applies |
| `docs/architecture/plugin/rib-storage-design.md` | Design decisions | `internal/component/bgp/reactor` | "The RIB owes no order between different prefixes it sends together" | agrees | The spec keeps the half of the row that is owed: the order of one prefix. The flush writes in acceptance order, packs only consecutive operations, and every other exit of the update rail flushes first (AC-4, AC-13) |
| `docs/architecture/route-selection.md` | Design decisions | `internal/component/bgp/reactor` | "The BGP RIB resolves next hops against directly connected networks" | agrees | Next-hop resolution in the RIB is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp/reactor` | "Configuration restore uses the active saved filter records in an existing backup" | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp/reactor` | "During a live configuration restore, stage the selected configuration with its filter inputs" | agrees | Restore is not touched |
| `docs/architecture/storage-backends.md` | Design decisions | `internal/component/bgp/reactor` | "Keep the BGP graceful-restart marker beside the database" | agrees | The marker is not touched |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "Each Docker interop suite and scenario checks only the kernel capabilities it actually requires" | agrees | The planned scenario `bgp-rib-out-batching-frr` is pure BGP and declares no kernel capability |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "End the historical 4.2 api-flow comparison when the first route has been added back after its withdrawal" | agrees | The historical comparison sets no delay, so its wire is unchanged |
| `docs/architecture/testing/interop.md` | Design decisions | `internal/component/bgp/reactor` | "Repair the scoped VPN helper startup race in spec #4" | agrees | That helper is not touched |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "Gate draft-simpson 0x0800 FlowSpec MP_REACH next-hop emission behind an explicit per-session opt-in" | agrees | The run builder the drains use since 2026-12-08 takes the opt-in argument as a single-route build does, and a run of the flush joins only routes that answer it alike |
| `docs/architecture/update-building.md` | Design decisions | `internal/component/bgp/reactor` | "A condition-flip rebuild of a direct row" | agrees | The flush writes through the final writer the drains use, with the replay kind each operation was queued with, so receipts and revisions are set as they are for a queued operation today. A run joins only operations of one replay kind |
| `docs/guide/graceful-restart.md` | Design decisions | `internal/component/bgp/yang` | "Graceful Restart and Long-Lived Graceful Restart use symmetric" | agrees | The graceful-restart schema is not touched |

## Data Flow (MANDATORY - see `ai/rules/architecture.md`)

### Entry Point
- Configuration: `set bgp peer <name> rib out auto-commit-delay <ms>` and `rib out max-batch-size <n>`, as a YANG-modeled tree, at load and at commit.
- Route changes: the update command (`send bgp <selector> update ...`) from the operator, a process or a plugin.

### Transformation Path
1. The peer parser reads `rib > out` into two peer settings, refuses a cap with no delay, and the schema refuses a value out of range.
2. The update rail asks whether the peer queues. An Established peer whose sync has ended and whose delay is above 0 now answers yes for an announce or a withdrawal, and the operation joins the peer queue. The first operation to wait sets the flush deadline, one delay ahead; later operations do not move it.
3. Later operations queue behind it, by the rule the queue already has.
4. At the deadline the timer wakes the peer's flush worker. The worker drains up to `max-batch-size` route operations in order, packing consecutive operations that share an UPDATE, and sets a new deadline when operations remain.
5. Five events flush early and whole: the queue reaching its limit, a commit that sets the delay to 0, an End-of-RIB request, and any write of the update rail that takes a path other than the queue (a withdrawal ordered behind forwarded UPDATEs, a destination-owned write). Each runs the flush on the caller's goroutine before the caller goes on.
6. A session that ends leaves the queue as it is. The next session's initial sync drains it, as it drains operations accepted while the peer was down.

### Invariants
- One order: nothing of the update rail is written to a peer while an older operation of that rail waits in its queue.
- One drainer: at most one of the sync's two drains and the flush walks a peer's queue at any moment.
- The flush writes only on the peer's current session, and only while that session's sync gate is open. Otherwise it writes nothing and the queue waits for the sync.
- The delay never refuses an operation: a producer that finds the delay-held queue full flushes it and is slowed to the speed of the wire, as it is with no delay.
- `max-batch-size` counts announces and withdrawals written. A retired announce and a route-refresh marker do not count, and an early flush ignores the cap.

### Boundaries Crossed
| Boundary | How | Verified |
|----------|-----|----------|
| Operator config ↔ peer parser | Config tree, values as strings, read by the string-coercing readers | No |
| Update rail ↔ peer queue | `queueAnnounce`, `QueueWithdraw` | No |
| Peer ↔ neighbour | UPDATE messages from the existing builders | No |

### Changed-Wire Census

**Search evidence:** searched `test/`, `docs/`, `etc/` and `internal/` (all file types) for `auto-commit-delay`, `max-batch-size`, `rib/adj` and `adj {`; nine files hold one of them, each a row below or the schema itself. Searched `internal/component/bgp/reactor` for `shouldQueue`, `opQueue` and `sendingInitialRoutes` to find every writer and reader of the queue. Positive control: `behavior group-updates`, the live twin of a deleted leaf, is found at `mapBool(behaviorMap, "group-updates")` in `parsePeerSettings`.

| Wire | Role (writer / reader) | Carrier (file + producer/consumer symbol or script entry) | Source evidence | Migration or preservation disposition |
|------|------------------------|-----------------------------------------------------------|-----------------|----------------------------------------|
| Peer `rib` config grammar | writer | An operator's config file (outside the repository) | The schema accepts the five leaves today | Change: a config naming a deleted leaf is refused by name, and the fix is to delete the line. Ze is pre-release, so no converter is written |
| Peer `rib` config grammar | writer | `internal/exabgp/migration/migrate_serialize.go`, the `adj` branch | No migration code builds an `adj` container | Change: the dead branch is removed |
| Peer `rib` config grammar | writer | `test/ui/cli-completion-rib-out.ci`, `test/editor/completion/bgp-rib.et`, `test/ui/cli-completion-value-bool.ci` | Each names a deleted leaf or the `adj` container | Change: converted in the same work (TDD Test Plan) |
| Peer `rib` config grammar | writer | `docs/architecture/config/syntax.md`, `internal/le/site/testdata` published snapshots | Both print `rib { adj { ... } out { ... } }` | Change: the page is edited and the snapshots regenerated |
| Peer `rib` config grammar | reader | `internal/component/bgp/yang/ze-bgp-conf.yang`, `container rib` | The declaration | Change: three leaves and `adj` leave, two leaves gain type, range and units |
| Peer `rib` config grammar | reader | `internal/component/bgp/reactor/config.go` `parsePeerSettings` | Reads no `rib` key today | Change: reads `rib > out` |
| UPDATE stream to a peer | writer | `internal/component/bgp/reactor/peer_initial_sync.go`, the queue drains | One UPDATE per queued command batch, framed as the direct write frames it, and one per other queued operation (since 2026-12-08) | Preserve for the sync: it packs nothing across commands. Change for the timed flush: later, and the NLRI of several commands under one attribute set |
| UPDATE stream to a peer | writer | `internal/component/bgp/reactor/reactor_api_batch.go` `announceNLRIBatch`, `withdrawNLRIBatch`, the direct write | Written at once when the peer does not queue | Preserve with delay 0. With a delay the same operations take the queue |
| UPDATE stream to a peer | reader | The neighbour, any BGP speaker | RFC 4271 Section 4.3 lets several NLRI share one UPDATE's attributes | Preserve: each UPDATE comes from the existing builders. Proven against FRR (Interop Tests) |
| UPDATE stream to a peer | reader | `.ci` tests that count UPDATEs from the test peer | None sets a delay today | Preserve: delay 0 keeps every existing expectation |

### Integration Points
- `parsePeerSettings` - reads the two leaves beside `op-queue-size`.
- `shouldQueue`'s callers on the update rail - gain the delay as a reason to queue.
- The queue drains - share one walk with the flush.
- `hotSwappableSettings` - carries the two settings to a running peer.
- The End-of-RIB rail - flushes first, and judges an automatic marker by the sync's facts alone.

### Architectural Verification
| Check | Holds? | Evidence |
|-------|--------|----------|
| No bypassed layers (data flows through the intended path) | No | |
| No unintended coupling (components stay isolated) | No | |
| No duplicated functionality (extends existing, does not recreate) | No | |
| Zero-copy preserved where applicable (refs, not copies) | No | |
| Registration over hardcoding, outbound: new commands, views, families, and handlers register, and the core discovers them. No per-feature field, switch case, or factory is added to a core/shared package (`ai/rules/plugins.md`) | No | |
| Registration over hardcoding, inbound: no existing switch, seed map, validator, parser, runner, help string, or completion table has to learn this feature's name. Evidence names every list that was searched for the names this feature introduces, and the registry each one now derives from (`ai/rules/principles.md`) | No | |

## Risks & Assumptions

### Assumptions
| ID | Assumption | Basis (file/doc/user statement) | If wrong | Validated by | Status |
|----|-----------|--------------------------------|----------|--------------|--------|
| A-1 | The update command reaches a peer only through `announceNLRIBatch` and `withdrawNLRIBatch`, so gating those two covers every route change the leaf promises to delay | `shouldQueue` has three callers: those two rails and the End-of-RIB rail (search of the reactor) | A third entry writes at once and overtakes held operations | List the callers of the two functions and of the session's UPDATE writers with gopls; each writer is the queue, a flush-first exit, or a rail the leaf's description names as not delayed | unvalidated |
| A-2 | A producer on the update rail, and the End-of-RIB rail, does not hold the peer's own lock when it queues, so it can run the flush itself. The flush MUST NOT run under the reactor lock either: a peer that does not read would hold up every writer of it (`docs/architecture/core-design.md`, the row of 2026-12-18) | `announceNLRIBatch` and `withdrawNLRIBatch` release the reactor lock before their peer loops, and `queueAnnounceBatch` and `queueWithdrawBatch` take the peer lock themselves. The End-of-RIB rail (`announceEOR`) holds the reactor lock for reading through its whole peer loop today, so it has to release that lock before it flushes | The caller-run flush deadlocks, or one peer that does not read stalls a config reload and, behind it, every peer | Read the lock scopes of both rails, of the End-of-RIB rail and of the commit that sets the delay to 0, for the peer's own lock and for the reactor lock; a race-detector test fills the queue from two goroutines | unvalidated |
| A-3 | The refusal of a cap without a delay, written in the peer parser, is reached by `ze config validate` as well as by boot | `TestRemovedPeerLeavesAreRefusedRatherThanAccepted` reaches schema refusals through `config.LoadConfig`; the parser's reach from there is not read | Validate accepts what start refuses | `test/parse/peer-rib-out-batching.ci` runs the offline validation | unvalidated |
| A-4 | A run of queued announces from several commands fits the builder the drains already use for a run of one command's NLRI, in the same pooled slot | Since 2026-12-08 `buildQueuedRoutesUpdate` parks a run's NLRIs at the tail of the slot under the first route's attributes, and `queuedRunNLRIOctetsMax` bounds a run at 1024 NLRI octets; a cross-command run is judged equal by attribute comparison, not by batch number | Packing needs its own buffer plan | Unit test packs until the slot is full and asserts the run ends there | unvalidated |
| A-5 | The leaf's description lists every rail that is not delayed: forwarded UPDATEs, the peer's configured routes, a named commit | `forwardOrderHold`, `commitToPeer` and the static-route sender write without asking the queue | The description under-states what bypasses the delay | Same enumeration as A-1 | unvalidated |

### Risks
| ID | Risk | Early signal | Mitigation / fallback |
|----|------|--------------|----------------------|
| R-1 | Two drains walk one queue: each slices it by its own count and operations are lost or written twice | Race detector, or a route missing after a session flap inside a delay | The three drains exclude one another, and the flush checks session and gate before each write. `TestFlushAndInitialSyncNeverDrainTogether` |
| R-2 | An automatic End-of-RIB is stood down because the delay, not the sync, makes the peer queue, and nobody writes it | A neighbour that never leaves its restart wait | The End-of-RIB rail flushes first and reads the sync's facts for the stand-down. AC-12 |
| R-3 | A withdrawal routed to the forward queue overtakes a held announce of the same prefix, which is then installed for good | A withdrawn route still present on the neighbour | Flush-first on every exit of the update rail that is not the queue. AC-13 |
| R-4 | The delay turns a burst into dropped routes at the queue limit | The op-queue-full doctor warning on an Established peer | The producer flushes and then queues. AC-8 |
| R-5 | A held withdrawal keeps a bad route installed for up to the delay | Inherent in any advertisement delay | The description says so in one sentence, and the default stays 0 |
| R-6 | A held operation and a forwarded UPDATE for the same prefix reach the wire in the other order than with no delay | Only where a route server client also receives the prefix from the update rail | Each write updates the Adj-RIB-Out record as it reaches the wire, so Ze's record and the neighbour agree on the last one. The description says forwarded UPDATEs are not delayed |
| R-7 | A session ends inside the delay | Held operations at session end | The queue is left for the next session's sync, as for operations accepted while down. AC-10 |
| R-8 | A caller-run flush and the timer's wake race | Two flushes requested at once | The second finds the queue empty or the drain taken and returns. Race-detector test |
| R-9 | A quiesce wait in a functional test now lasts up to the delay | A `.ci` with a delay slower by that much | Only the new tests set a delay; they use one large enough to separate commands from the flush and assert on what arrived, never on time |

## Blast Radius

| Question | Answer |
|----------|--------|
| What breaks if this is wrong? | With delay 0, nothing new runs. With a delay: routes late, lost or duplicated toward that peer, or an End-of-RIB withheld. A config naming a deleted leaf no longer loads |
| How is it reverted? | A single commit revert restores the leaves and the direct write. An operator sets the delay to 0 to leave the new path at once |
| Who else touches this path? | The initial sync, the replay fence, the End-of-RIB rail and the forward pool read the same queue and gate. `spec-yang-single-source-of-truth` (its leaf gate) depends on these leaves having a reader or being gone |

## Wiring Test (MANDATORY -- NOT deferrable)

| Entry Point | → | Feature Code | Test |
|-------------|---|--------------|------|
| `rib out auto-commit-delay` and `max-batch-size` in a config | → | `parsePeerSettings` writes the two peer settings | `TestPeerParserReadsRIBOutBatching` |
| `send bgp <selector> update ...` to a peer with a delay | → | the update rail queues, the flush worker drains and packs | `test/plugin/rib-out-auto-commit-delay.ci` |
| A commit that changes the delay on a running peer | → | the in-place settings swap, then an early flush | `TestDelayChangeToZeroFlushesAtOnce` |
| A config naming `rib adj in` | → | the schema refuses it | `TestRemovedPeerLeavesAreRefusedRatherThanAccepted` |

## Acceptance Criteria

| AC ID | Input / Condition | Expected Behavior | Permitted Survivors and Why |
|-------|-------------------|-------------------|-----------------------------|
| AC-1 | A config naming `rib adj in`, `rib adj out` or `rib out group-updates` on a peer or a group | The load is refused and the message names the leaf | `behavior group-updates` loads and packs as before: it is the live surface. `rib out auto-commit-delay` and `max-batch-size` load |
| AC-2 | A peer with no `rib out` leaf, or `auto-commit-delay 0`; three update commands announce one route each | Three UPDATEs leave at once, one for each command, in order, as today | Everything survives: 0 means no delay |
| AC-3 | `auto-commit-delay 300`, `group-updates true`; three update commands announce one route each with the same attributes, inside the delay | Nothing is written before 300 ms have passed since the first was accepted; then the neighbour receives ONE UPDATE carrying the three NLRI | An announce with other attributes in the same window leaves in its own UPDATE in the same flush, in its place: one UPDATE has one attribute set |
| AC-4 | Same peer; an announce of a prefix, then its withdrawal, inside one delay | The flush writes the announce and then the withdrawal, in that order. For an accepted redistribution original the queued announce is retired and only the withdrawal is written, by the rule the queue already has | Operations on other prefixes in the window leave normally |
| AC-5 | `auto-commit-delay 200`, `max-batch-size 2`; five announces with the same attributes accepted at once | Three flushes, 200 ms apart, carry 2, 2 and 1 routes in acceptance order | A route-refresh marker or a retired announce among them does not count toward the cap: the cap bounds routes written |
| AC-6 | `max-batch-size 2` with `auto-commit-delay 0` or absent | The load is refused; the message names both leaves, says the cap needs a delay above 0, and gives the line that sets one | `max-batch-size 0` loads with any delay: 0 means no cap |
| AC-7 | `auto-commit-delay 600001`; `max-batch-size -1`; `max-batch-size 2000001` | Each is refused by the schema, which names the range | 0, 600000 and 2000000 load: they are the bounds |
| AC-8 | The delay holds operations and the queue reaches `op-queue-size`; one more announce arrives | The held operations are written first, the new announce is accepted, and every operation reaches the wire in acceptance order with no op-queue-full warning | A peer that is not Established still refuses at the limit and raises the warning: nothing can drain its queue |
| AC-9 | A running peer's `auto-commit-delay` is changed from 500 to 0 by a commit while operations wait | The waiting operations leave at once, the session stays Established with the same uptime, and later operations are written directly | None: once the delay is 0 no operation may stay held |
| AC-10 | The session ends while operations wait, and the peer establishes again | The next session's initial sync writes each waiting operation once, in acceptance order, before its End-of-RIB | An operation its owner also replays to the new session may arrive twice: an announce is idempotent, and that is the existing rule for operations accepted while the peer is down |
| AC-11 | A route server forwards a received UPDATE to a peer that has a delay and holds an operation | The forwarded UPDATE is written without waiting, and the held operation leaves at its deadline | The held operation stays held: the leaf's description says forwarded UPDATEs are not delayed and do not end the hold |
| AC-12 | Operations wait; an End-of-RIB is requested for the peer, once as an explicit request and once as a replay's automatic marker | The waiting operations are written first and the marker follows them, in both forms | A `manual-eor` peer still receives no automatic marker: that rule is the operator's |
| AC-13 | Forwarded UPDATEs are owed to the peer, an announce of a prefix waits, and its withdrawal arrives and takes the forward queue | The announce is written before the withdrawal, and the neighbour ends without the route | None: the order of one prefix has no exception |
| AC-14 | `auto-commit-delay 300`; three update commands withdraw one route each of one family with the same attributes | The neighbour receives ONE UPDATE withdrawing the three routes, after the delay | A withdrawal framed by other attributes leaves in its own UPDATE: the command decides the framing |
| AC-15 | `auto-commit-delay 300`, `group-updates false`; three announces with the same attributes | Three UPDATEs leave together after the delay, one NLRI each | The delay still holds them: the switch asks for one prefix per UPDATE, not for an immediate write |
| AC-16 | Operations wait; the operator tears the session down | The NOTIFICATION leaves at once, and the waiting operations stay queued for the next session (AC-10) | The waiting operations survive the teardown in the queue: a teardown is never delayed and does not discard what a later session still owes |
| AC-17 | Operations wait; a route refresh's EoRR is queued behind them | The flush writes the operations and then the EoRR, in order | The marker waits with the operations ahead of it: it closes a refresh whose routes are in that queue |
| AC-18 | A quiesce wait (`DrainPeerSync`) runs while operations wait under the delay and times out | The error says the peer's routes are waiting for their flush, which covers the delay | A peer whose routes wait for establishment is reported by the same reason: both are a queue not yet written |

## End-to-End User Stories

| # | User does | Path through system | Test proving it works |
|---|-----------|--------------------|-----------------------|
| 1 | Sets a delay on a peer and a process announces three routes in three commands | config → peer parser → update rail → peer queue → flush worker → one UPDATE | `test/plugin/rib-out-auto-commit-delay.ci` |
| 2 | Adds a cap and announces five routes | same path, three flushes | `test/plugin/rib-out-max-batch-size.ci` |
| 3 | Writes a deleted leaf, a cap with no delay or a value out of range | config → schema or peer parser → refusal naming the leaf | `test/parse/peer-rib-out-batching.ci` |

## 🧪 TDD Test Plan

### Unit Tests
| Test | Validates | Status |
|------|-----------|--------|
| `TestPeerParserReadsRIBOutBatching` | Both leaves reach the peer settings from a string-valued tree (AC-2 baseline, wiring) | |
| `TestPeerParserRefusesBatchCapWithoutDelay` | AC-6, message names both leaves | |
| `TestRemovedPeerLeavesAreRefusedRatherThanAccepted` (extended) | AC-1, three more cases | |
| `TestDelayedFlushHoldsUntilTheDeadline` | AC-3: nothing on the wire before the injected clock passes the delay; the deadline is not moved by later operations | |
| `TestDelayedFlushPacksAnnouncesSharingAttributes` | AC-3, and a differing attribute set ends the run | |
| `TestDelayedFlushWritesAnnounceThenWithdrawal` | AC-4, both forms | |
| `TestDelayedFlushHonorsMaxBatchSize` | AC-5 | |
| `TestDelayedQueueAtItsLimitFlushesAndAccepts` | AC-8, from two producers under the race detector | |
| `TestDelayChangeToZeroFlushesAtOnce` | AC-9 | |
| `TestSessionEndInsideTheDelayLeavesOperationsForTheNextSync` | AC-10 | |
| `TestFlushAndInitialSyncNeverDrainTogether` | R-1 | |
| `TestForwardedUpdatePassesADelayHeldQueue` | AC-11 | |
| `TestEndOfRIBFlushesHeldOperationsFirst` | AC-12, both marker forms | |
| `TestWithdrawalBehindForwardsFlushesHeldAnnounceFirst` | AC-13 | |
| `TestDelayedFlushPacksWithdrawals` | AC-14 | |
| `TestDelayedFlushWithoutGroupingWritesOneRouteEach` | AC-15 | |
| `TestTeardownIsNotDelayed` | AC-16 | |
| `TestRefreshMarkerFollowsHeldOperations` | AC-17 | |
| `TestQuiesceErrorNamesRoutesWaitingForTheirFlush` | AC-18 | |
| `TestPackedRunEndsWhenTheBuildSlotIsFull` | A-4 | |

Every reactor test drives time with the reactor's injected clock and asserts on what reached the test connection.

### Boundary Tests (numeric inputs)
| Field | Range | Last Valid | Invalid Below | Invalid Above |
|-------|-------|------------|---------------|---------------|
| `rib out auto-commit-delay` | 0-600000 | 600000 | N/A (unsigned) | 600001 |
| `rib out max-batch-size` | 0-2000000 | 2000000 | -1 | 2000001 |

### Functional Tests
| Test | Location | End-User Scenario | Status |
|------|----------|-------------------|--------|
| `rib-out-auto-commit-delay` | `test/plugin/rib-out-auto-commit-delay.ci` | A process sends three update commands; the test peer expects one UPDATE with three NLRI | |
| `rib-out-max-batch-size` | `test/plugin/rib-out-max-batch-size.ci` | Five announces with the same attributes and a cap of 2; the test peer expects UPDATEs of 2, 2 and 1 NLRI | |
| `peer-rib-out-batching` | `test/parse/peer-rib-out-batching.ci` | AC-1, AC-6 and AC-7 through offline validation | |
| `cli-completion-rib-out` (converted) | `test/ui/cli-completion-rib-out.ci` | Completion under `rib out` lists the two leaves that remain | |
| `bgp-rib` (converted) | `test/editor/completion/bgp-rib.et` | Same, in the editor | |
| `cli-completion-value-bool` (converted) | `test/ui/cli-completion-value-bool.ci` | Boolean completion, on `behavior group-updates` in place of `rib adj in` | |

The three conversions remove an expectation of a deleted leaf. Each goes to the `ze-test-judge` agent, with the owner decision above as the source that makes the old expectation wrong.

### Interop Tests
| Scenario | Directory | Peer Daemon | What It Proves | Status |
|----------|-----------|-------------|----------------|--------|
| `bgp-rib-out-batching-frr` | `test/interop/scenarios/` | FRR | Ze, with a delay and a cap, announces and then withdraws a set of prefixes through the update command; FRR holds every prefix after the announce flushes and none after the withdrawals. Red when the flush loses or reorders an operation | |

## Subsystems changed
- `internal/component/bgp/yang` - three leaves and the `adj` container leave; `auto-commit-delay` and `max-batch-size` gain type, range and units, and descriptions that say what is delayed and what is not; a revision statement
- `internal/component/bgp/reactor` - the peer parser reads `rib out`; the update rail queues under a delay; the flush worker, its deadline, the bounded and packing drain and the exclusion of the three drains; flush-first on the End-of-RIB rail and on the update rail's other exits; in-place apply of the two settings; the quiesce reason text
- `internal/component/bgp/config` - the removed-leaf refusal test gains three cases
- `internal/exabgp/migration` - the dead `adj` serializer branch leaves
- `internal/le/site/testdata` - the published schema snapshots are regenerated

### Integration Checklist
| Integration Point | Applies? | File / reason |
|-------------------|----------|---------------|
| YANG schema (new RPCs/config) | Yes | `internal/component/bgp/yang`: no new leaf; three deleted, two retyped |
| YANG validation constraints | Yes | `auto-commit-delay`: `uint32`, range 0..600000, units milliseconds. `max-batch-size`: `uint32`, range 0..2000000, units operations |
| YANG custom validators | No | The one cross-leaf rule (a cap needs a delay) is a peer-parser refusal, beside the `op-queue-size` refusals, so validation and boot both run it |
| CLI commands/flags | N-A | No command is added |
| CLI grammar (keyword before value) | N-A | No command is added |
| Editor autocomplete | Yes | Automatic from the schema; the three completion tests are converted |
| Functional test for new RPC/API | N-A | No RPC is added; the config path has the three functional tests above |
| Pipe completeness | N-A | No command output is added |
| Env var registration | N-A | No leaf under `environment` |
| Doctor check for runtime dependencies | N-A | No file, socket, port or kernel dependency is added |
| Doctor code per problem class | Yes | One refusal (cap without delay), at config load, as an operator error with its fix. The existing op-queue-full code still reports a peer that cannot send; the delay raises none |
| Prometheus counters/metrics | No | None added: the existing per-peer UPDATE counters count what the flush writes |
| BGP family surface (new SAFI / capability / attribute) | N-A | None |

### Documentation Update Checklist (BLOCKING)
| # | Question | Applies? | File to update |
|---|----------|----------|---------------|
| 1 | New user-facing feature, or a feature's scope, evidence or level changed? | Yes | The BGP feature page under `features/` that lists peer settings, if `./le feature report` shows one naming outbound batching; otherwise N-A recorded at implementation |
| 2 | Config syntax changed? | Yes | `docs/guide/configuration.md`, `docs/architecture/config/syntax.md` (the two `rib { adj { ... } out { ... } }` lines) |
| 3 | CLI command added/changed? | No | No command changes |
| 4 | API/RPC added/changed? | No | The update command's grammar and answer are unchanged |
| 5 | Plugin added/changed? | No | |
| 6 | Has a user guide page? | Yes | `docs/guide/configuration.md`: what the delay covers, what it does not, and the cost of a held withdrawal |
| 7 | Wire format changed? | No | Each UPDATE comes from the existing builders |
| 8 | Plugin SDK/protocol changed? | No | |
| 9 | RFC behavior implemented, changed, or newly proven? | No | No requirement row changes; the End-of-RIB order is kept, not added |
| 10 | Test infrastructure changed? | No | |
| 11 | Affects daemon comparison? | Yes | `docs/comparison.md`, if it has a row for advertisement batching; checked at implementation |
| 12 | Internal architecture changed? | Yes | `docs/architecture/behavior/peer-lifecycle.md` (the queue has a second drainer and a timed hold), `docs/architecture/update-building.md` (the timed flush's packed UPDATE across commands, beside the paragraph after `nlriUnitLen` that already describes how the drains frame one queued command) |
| 13 | Route metadata keys added/changed? | No | |
| 14 | Prometheus counters added/changed? | No | |
| 15 | Registered plugin, event type, send type, command, capability, or inventory changed? | No | |
| 16 | Any changed source file referenced by existing doc source anchors? | Yes | DERIVED at implementation: `./le spec citation anchors spec plan/release/fixes/spec-peer-leaves-the-peer-parser-never-reads.md` |
| 17 | Existing docs show config/CLI/API examples for this area? | Yes | `docs/architecture/config/syntax.md` shows `rib { adj { in <bool>; out <bool>; } out { ... } }` |

## Design presentation

### What changes

Three peer settings that did nothing are removed: `rib adj in`, `rib adj out`
and `rib out group-updates`. Two that did nothing start working. `rib out
auto-commit-delay` holds the route changes of the update command (`send bgp
<selector> update ...`, from the operator, a process or a plugin) for that
many milliseconds after the first one and then writes them together, packing
the ones that share attributes into one UPDATE. `rib out max-batch-size` caps
how many routes one timed flush writes. The delay does not hold UPDATEs
forwarded from another peer, the peer's configured routes or a named commit,
and the leaf's description says so. A teardown and an End-of-RIB are never
held back: the End-of-RIB writes the waiting routes first.

### Before and after

1. Delay. Before: `set bgp peer edge1 rib out auto-commit-delay 300` commits, and three routes a process announces in three commands leave at once in three UPDATEs. After: they leave 300 ms after the first, in one UPDATE carrying three NLRI.
2. Cap. Before: `set bgp peer edge1 rib out max-batch-size 2` commits and changes nothing. After, with the delay above: five routes leave as 2, 2 and 1, 300 ms apart. With no delay the commit is refused: "peer edge1: rib out max-batch-size 2 needs rib out auto-commit-delay above 0, because with no delay nothing waits for the cap to limit", followed by the line `set bgp peer edge1 rib out auto-commit-delay 300`.
3. Negative cap. Before: `set bgp peer edge1 rib out max-batch-size -1` commits. After: the schema refuses it and names the range 0..2000000.
4. Deleted leaves. Before: `set bgp peer edge1 rib adj in true` commits and changes nothing. After: it is refused as an unknown leaf. `set bgp peer edge1 behavior group-updates false` works as before.
5. Route server. Before and after: a route another client announces is forwarded to `edge1` at once, whatever `edge1`'s delay.

### Alternatives set aside

| Alternative | Why set aside |
|-------------|---------------|
| A second per-peer buffer in front of the queue | Two orders to keep consistent, beside a queue that already orders every operation of the update rail |
| Hold forwarded UPDATEs under the delay too | They are wire bytes already built, so a hold cannot pack them and buys only latency. They would wait in the destination's forward overflow, whose exhaustion ends the session (`teardownAutomatic`), and a forwarder acknowledges the UPDATE cache cumulatively, so one peer's delay would pin cache entries for every destination |
| Restart the timer on every new operation | The leaf promises a bound ("milliseconds to wait before Ze flushes"); a restarting timer has none under a steady stream |
| Refuse at the queue limit while the delay holds, as when the peer is down | With no delay the producer is slowed by the wire and loses nothing; the delay would turn a burst into dropped routes |
| Pack through `rib.CommitService`, the named commit's grouper | It allocates per UPDATE and encodes a forwarded AGGREGATOR with the destination context, which the queue's builder deliberately does not: one route would reach the wire in two shapes by timing |
| Pack across separate commands in the initial sync's drains as well | The drains frame each queued command as the direct write does (correctness fix of 2026-12-08), because a command's framing must not depend on when it arrived. Packing several commands together there is a new UPDATE count at establishment that nothing asks for: the sync has no delay, and the cross-command packing is what the operator's delay buys |
| Accept a cap with no delay and ignore it | It recreates the defect this spec repairs: a setting that commits and does nothing |
| Collapse an announce and its withdrawal inside one window | The queue's rule retires only an accepted redistribution original; a second rule would make the wire depend on the delay |

### Documents departed from

none

### Choices for Thomas

| # | Choice | Options | Decision |
|---|--------|---------|----------|
| C-1 | Where the two leaves live. The owner decision of 2026-11-24 names them `rib/out/auto-commit-delay` and `rib/out/max-batch-size`. The decision of 2026-12-04 on `docs/architecture/api/architecture.md` forbids "a RIB or distribution setting" on a BGP peer, and it is about whether routes go to the RIB or come from it. The two leaves decide neither; they schedule writes. Once `adj` and `group-updates` are gone the peer's `rib` container holds only `out` with these two leaves | (a) recommended: keep `set bgp peer edge1 rib out auto-commit-delay 300`, the names the 2026-11-24 decision wrote, and reword the container's description so it no longer speaks of RIB tables; (b) move them beside `op-queue-size`, as `set bgp peer edge1 behavior auto-commit-delay 300`, and delete the peer's `rib` container, so nothing named `rib` is left on a peer. The design is the same either way; only the path, the three completion tests and the two doc lines differ | |

The draft's other open choice, whether the delay also holds forwarded UPDATEs,
is decided by how the forward path works ("Alternatives set aside", second
row) and is stated in "What changes".

## Implementation Steps

1. **Phase: Wiring (MANDATORY FIRST)** -- schema and parser
   - Tests: `TestPeerParserReadsRIBOutBatching`, `TestPeerParserRefusesBatchCapWithoutDelay`, `TestRemovedPeerLeavesAreRefusedRatherThanAccepted`, `test/parse/peer-rib-out-batching.ci`
   - Work: delete the three leaves and `adj`, retype the two, add the revision; the parser reads `rib out`; remove the dead `adj` serializer branch; convert the three completion tests; regenerate the published snapshots; edit `docs/architecture/config/syntax.md`
   - Verify: the settings hold the values and nothing reads them yet, so `TestDelayedFlushHoldsUntilTheDeadline` fails
2. **Phase: One drain, three callers** -- no behavior change
   - Tests: the existing initial-sync tests stay green; `TestFlushAndInitialSyncNeverDrainTogether` written and failing for want of a flush
   - Work: the sync's two drains share one walk and exclude any other drainer
   - Verify: A-1, A-2 and A-5 are read and their rows updated
3. **Phase: Hold and timed flush**
   - Tests: `TestDelayedFlushHoldsUntilTheDeadline`, `TestDelayedFlushWritesAnnounceThenWithdrawal`, `TestDelayedFlushHonorsMaxBatchSize`, `TestSessionEndInsideTheDelayLeavesOperationsForTheNextSync`, `TestTeardownIsNotDelayed`, `TestRefreshMarkerFollowsHeldOperations`, `TestForwardedUpdatePassesADelayHeldQueue`
   - Work: the update rail queues under a delay; the per-peer worker and its one timer; the bounded flush; the `forwardOrderHold` comment
4. **Phase: Early flushes**
   - Tests: `TestDelayedQueueAtItsLimitFlushesAndAccepts`, `TestEndOfRIBFlushesHeldOperationsFirst`, `TestWithdrawalBehindForwardsFlushesHeldAnnounceFirst`, `TestDelayChangeToZeroFlushesAtOnce`, `TestQuiesceErrorNamesRoutesWaitingForTheirFlush`
   - Work: flush-first at each exit, the caller-run flush at the limit, in-place apply
5. **Phase: Packing**
   - Tests: `TestDelayedFlushPacksAnnouncesSharingAttributes`, `TestDelayedFlushPacksWithdrawals`, `TestDelayedFlushWithoutGroupingWritesOneRouteEach`, `TestPackedRunEndsWhenTheBuildSlotIsFull`
   - Work: runs of consecutive operations across commands, judged by equal attributes, through the run builder the drains already use for one command's NLRIs; the withdrawal framing given a run
6. **Phase: End to end**
   - Tests: `test/plugin/rib-out-auto-commit-delay.ci`, `test/plugin/rib-out-max-batch-size.ci`, `bgp-rib-out-batching-frr`
   - Work: the guide and architecture pages, the two journal rows

### Critical Review Checklist

| Check | What to verify for this spec |
|-------|------------------------------|
| Completeness | Every AC-N has an implementation at file:line |
| Feature completeness | Every user story has a working path, no broken links |
| Correctness | With delay 0 no new branch writes anything: the wire of every existing test is byte-identical |
| Order | Every writer of the update rail is the queue or flushes first; list them against A-1 |
| One drainer | No path walks the queue outside the exclusion; the flush re-checks session and gate after each unlocked send |
| Naming | Settings and log keys follow the leaf names; the refusal names both leaves |
| Operator errors and doctor codes | The cap-without-delay refusal is an operator error with its fix on the last line; no new `Warn` line lacks a code |
| Rule: `ai/rules/performance.md` | Run detection compares neighbours and allocates nothing per operation; the flush takes pooled build buffers |
| Rule: `ai/rules/goroutine-lifecycle.md` | One worker per peer, joined at peer stop; one timer per peer, stopped at peer stop; no goroutine per flush |
| Rule: `ai/rules/stale-comments.md` | The comments that say the initial sync is the only drainer (`forwardOrderHold`, `errQueueGateOpen`, `drainAndCloseQueueGate`, the `Peer` type) are corrected |

### Deliverables Checklist

| Deliverable | Verification method |
|-------------|---------------------|
| The three leaves and `adj` are gone | `grep -n "container adj" internal/component/bgp/yang/ze-bgp-conf.yang` prints nothing |
| The two leaves have a reader | `grep -rn "auto-commit-delay" internal/component/bgp/reactor --include=*.go` names the parser |
| The functional tests exist and pass | `./le test bgp plugin rib-out-auto-commit-delay`, the same for `rib-out-max-batch-size`, and the parse test |
| The journal rows are resolved | `grep -n "auto-commit-delay" plan/journal/unwired-feature.md` shows the row resolved |

### Security Review Checklist

| Check | What to look for |
|-------|-----------------|
| Input validation | Both leaves are bounded by the schema; a negative or huge value never reaches a duration or a slice bound |
| Resource exhaustion | The held queue is bounded by `op-queue-size`; a process cannot grow it past the limit, and the flush at the limit runs on the producer's goroutine |
| Withheld withdrawal | A delay keeps a withdrawn route installed for at most the delay; the description states it and the bound is ten minutes |

### Failure Routing

| Failure | Route To |
|---------|----------|
| Compilation error | Fix in the phase that introduced it |
| Test fails for the wrong reason | Fix the test assertion or setup |
| Test fails on behavior mismatch | Re-read the source in Current Behavior. If misunderstood → RESEARCH |
| Lint failure | Fix inline. If architectural → DESIGN |
| Functional test fails | Check the AC: wrong AC → DESIGN, correct AC → IMPLEMENT |
| Audit finds a missing AC | Back to the relevant phase and implement |
| An assumption A-1, A-2 or A-5 breaks | DESIGN: the list of flush-first exits changes, and the judge reads it again |
| 3 fix attempts failed | STOP. Report all 3 approaches. Ask the user |

## Design Insights

- The four points the first design pass left unverified were read at the code on 2026-12-07. A full queue refuses and drops (`queueAnnounce`), so the delay needs the producer to flush. No sender packs queued operations across commands: the direct rail groups one command's NLRIs, the drains frame a queued command the same way since 2026-12-08 (one batch number per command call), and the named commit's grouper is another builder. A second drainer breaks three readers that assume the sync is the only one: the End-of-RIB stand-down, the withdrawal routed to the forward queue, and the drains' own index walk. A teardown past the sync is written at once and never queued, so the flush never meets one it must carry out, and a session that ends leaves the queue to the next sync.

## Key Design Decisions

| Decision | Alternatives Considered | Rationale |
|----------|------------------------|-----------|
| The delay holds operations in the existing peer queue | A second pending buffer | One ordering mechanism exists and the update rail already asks it |
| The delay covers the update command's announces and withdrawals only | Hold forwarded UPDATEs too | Forwarded UPDATEs cannot be packed, and holding them loads the forward overflow and the shared UPDATE cache on behalf of one peer's setting |
| The deadline is set by the first waiting operation and not moved | Restart on each operation | The leaf promises a bounded wait |
| Everything of the update rail that does not join the queue flushes first | Decide each exit separately | One invariant, "nothing passes an older held operation", covers End-of-RIB, the forward-queue withdrawal and destination-owned writes, and a flush only ever sends held routes earlier |
| A full delay-held queue is flushed by the producer that found it full | Refuse; signal the worker and refuse meanwhile | Keeps the back-pressure the direct write has, and adds no waiting state |
| The three drains share one walk and exclude one another | A third copy of the drain | Two index walks over one slice lose operations; one walk also keeps the three from framing differently |
| Packing joins consecutive operations only | Group the whole flush by attributes | Reordering across a withdrawal would break the order of one prefix |
| The flush packs across commands; the sync's drains frame each queued command as the direct write does and pack no further | Pack everywhere; one UPDATE per queued operation in the drains | A command's framing must not depend on when it arrived (correctness fix of 2026-12-08). The owner asked for the delay's batching, not a new UPDATE count at establishment |
| `max-batch-size` above 0 needs a delay above 0 | Accept and ignore | With no delay nothing waits, so the cap would bound nothing (`ai/rules/protocol.md`, refuse rather than approximate) |
| `auto-commit-delay` is `uint32` 0..600000 ms; `max-batch-size` is `uint32` 0..2000000 | Leave unbounded; keep `int32` | A bound stops a value typed in the wrong unit from parking routes for hours: ten minutes is twenty times the 30 seconds RFC 4271 Section 10 suggests for its own advertisement timer. 2000000 is the upper bound of `op-queue-size`, past which a cap cannot bind. `int32` accepted a negative cap |
| Both settings apply to a running peer without a restart, and a delay set to 0 flushes | Restart the session | They are local scheduling the neighbour cannot see, like `op-queue-size`, which already swaps in place |
| A flush worker of its own per peer, woken by one timer | Reuse the re-advertisement worker; a timer callback that drains | The re-advertisement worker's cooldown would delay a flush; a drain blocks on the socket, which a timer callback must not |
| A session that ends leaves held operations queued | Drop them; flush before the teardown | It is the rule for operations accepted while the peer is down, and a teardown is never delayed |

## Known Limitations

- The delay does not batch forwarded UPDATEs, a peer's configured routes or a named commit. The description of the leaf says so. Batching forwarded UPDATEs is a different mechanism (`environment reactor forward-batch-limit` already bounds one forward drain) and no spec asks for more.

## RFC Documentation

No RFC requirement is added or changed. The order of End-of-RIB after the
routes it closes (RFC 4724 Section 2) is preserved by the flush-first rule, and
the code that enforces it carries the quote.

| RFC / section | Default configuration and required behavior | Explicit options / extensions to preserve | Tests of default behavior | Tests preserving options / extensions |
|---------------|---------------------------------------------|-------------------------------------------|---------------------------|---------------------------------------|
| RFC 4724 Section 2 | No delay: the End-of-RIB follows the initial update, as today | `rib out auto-commit-delay` above 0: a requested marker still follows every route accepted before it | The existing End-of-RIB reactor tests | `TestEndOfRIBFlushesHeldOperationsFirst` |
| RFC 4271 Section 4.3 | `behavior group-updates true`: NLRI sharing attributes share an UPDATE | `group-updates false`: one prefix per UPDATE, also in a timed flush | `TestDelayedFlushPacksAnnouncesSharingAttributes` | `TestDelayedFlushWithoutGroupingWritesOneRouteEach` |

## Review Gate

<!-- Filled by /ze-close's Review Gate step, which runs /ze-review. Left empty at design time. -->

| Run | Date | Reviewer | Findings | Outcome |
|-----|------|----------|----------|---------|

## Checklist

### Pre-Spec Verification (before the design is presented)
- [ ] Metadata table present, with a valid Status, Depends, Phase and Updated
- [ ] `ai/INDEX.md` keyword table checked
- [ ] An `standards/rfc/short/` summary exists for every RFC referenced
- [ ] Template format followed: the 🧪 emoji, tables rather than prose, `[ ]` never `[x]`
- [ ] No code snippets
- [ ] Subsystems changed names the directories of the feature code, not only test trees, and no file
- [ ] Current Behavior and Data Flow sections completed
- [ ] AC-N rows carry testable assertions
- [ ] Every assumption has a Basis and a validation method; every failure mode is a risk row
- [ ] Required Reading carries `→ Decision:` / `→ Constraint:` checkpoints
- [ ] Integration Checklist marks "CLI grammar" when a command is added, "Doctor check" when a runtime dependency is

### Goal Gates (MUST pass)
- [ ] AC-1..AC-N all demonstrated
- [ ] Every user story has a working path and a passing test
- [ ] Wiring Test table complete: every row a concrete test name, none deferred
- [ ] The targeted tests for what changed pass, run in the main checkout by the main thread: the scoped package tests, the component groups and functional suites `./le repo changed scope print both` reaches. No agent runs any `./le verify` command: GitHub CI verifies the pushed commit, and the full verification is Thomas's release check. A red CI reports gets a fix commit
- [ ] Feature code integrated (`internal/*`, `cmd/*`), not library-only
- [ ] Integration and Documentation checklists answered Yes/No/N-A with evidence
- [ ] Architectural Verification table filled, including registration over hardcoding
- [ ] Critical Review passes, and `ai/rules/quality.md` is satisfied: lint fixed rather than disabled, the focused check for the changed behavior run once with its OUTPUT PASTED, and any red named with the one-line reason it is scaffolding
- [ ] Every A-N confirmed or broken, none `unvalidated`
- [ ] Every item this spec did not do is a spec of its own, named here, in its own bucket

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
- [ ] **Commit A:** code + tests + docs + edited spec + any journal rows owed by the work
- [ ] **Commit B:** `remove <the spec's path in its bucket>` only, in the same `./le commit create` script (commit A preserves the spec in history)
