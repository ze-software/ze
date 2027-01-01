# Buffer Lifetime Contracts

> **Context:** Ze holds route/attribute bytes past a call boundary through four
> separate contracts, each with different copy semantics. This doc gives them
> one shared vocabulary and one shared debug-only enforcement so a violation
> crashes loudly in debug instead of silently returning recycled bytes.
> See `docs/architecture/pool-architecture.md`, "Design decisions", for the design of
> the attribute tables and `ai/rules/performance.md` for the
> zero-copy discipline these contracts implement.

## TL;DR

- On the hot path Ze **borrows** bytes (zero-copy slices) rather than copying them.
- A borrow is valid only until a named **boundary** (a handler return, a dispatch
  completion, the end of a mark, a release). Reading past the boundary reads recycled memory.
- To use bytes past the boundary a consumer must **retain** them (take a
  reference) or **own** a copy — always *before* the boundary.
- The four contracts differ only in *when* they copy (eager / never / lazy /
  none). That difference is load-bearing and the types stay separate.
- What they share is the **enforcement**: at every recycle/release point, debug
  builds `memguard.Poison` the bytes (and the attribute tables do not use a freed
  position again) so a borrow that outlives its boundary reads an obviously-invalid
  pattern. Release builds keep the exact zero-copy borrow with zero added cost.

## Vocabulary

| Term | Meaning |
|------|---------|
| **Boundary** | The point past which borrowed bytes may be recycled: a callback/handler return, the completion of a synchronous dispatch, the end of a mark, or the release of a reference. A borrow is only valid *before* its boundary. |
| **Borrow** | A zero-copy slice into memory owned by another layer, valid only until a named boundary. Reading a borrow after its boundary is a use-after-free. |
| **Mark** | To say that a read of the attribute tables has begun (`Group.Mark`). Until the mark ends, no value that the reader can reach is freed. |
| **Retain** | To extend a borrow past its boundary by taking a counted reference (`AddRef`, `Retain`) so the owner keeps the bytes alive. Must happen before the boundary. |
| **Own** | To hold memory whose lifetime you control: a `Snapshot` copy, a lazily-materialized `AddRef` buffer, or a counted reference. Safe to read until you release or drop it. |

Poison is applied **at the boundary** (recycle / release), so any borrow that
survives it reads the poison pattern. `memguard` is the one primitive that
writes and detects that pattern.
<!-- source: internal/core/memguard/poison_debug.go -- Poison/IsPoisonedForTest/Enabled -->

## The four contracts

Each contract lends route bytes across a boundary and recycles them afterwards.
They are kept as separate types because their copy semantics are mutually
exclusive; unifying them would force one layer to pay another's cost.

| Contract | Copy semantics | Boundary | Retain / Own mechanism | Debug enforcement |
|----------|----------------|----------|------------------------|-------------------|
| **A. WireUpdate** | **Eager** copy on retain | fire-and-forget event delivery | `Snapshot()` deep-copies the payload (Own) | receive buffer poisoned at recycle |
| **B. Attribute tables** | **Never** copies (routes share each value) | the end of the mark, the release of the reference, or the unlock of the store | `Store`/`Retain` count a reference (Retain); `Value` returns a Borrow | freed position not used again + freed octets poisoned |
| **C. ribForwardHandle** | **Lazy** copy on first retain | producing handler return | first `AddRef` materializes an owned copy via `sync.Once` (Own) | owned copy poisoned on final `Release` |
| **D. redistevents batch** | **None** (borrow-only) | synchronous `Emit` return | none — the batch MUST NOT be retained past dispatch | entries poisoned (struct sentinel) at `ReleaseBatch` |

### A. WireUpdate — eager copy
An unchanged received UPDATE borrows the reactor's receive buffer. Before
fire-and-forget structured delivery the dispatcher calls `Snapshot()` to own
the bytes. Policy replacements with explicitly owned immutable storage can
share the accepted wrapper and attribute index. The original receive handle
still follows the cache lifecycle. In debug builds, a read after that buffer
returns to the pool sees poison.
<!-- source: internal/component/bgp/server/events.go -- structuredUpdateSnapshot -->

The per-peer outgoing pool follows the same rule. A forwarded body that Ze
edited borrows its pool slot until the message is written, and a debug build
poisons the slot when it goes back.
<!-- source: internal/component/bgp/reactor/forward_pool.go -- peerPool.Return -->
<!-- test: internal/component/bgp/reactor/forward_refused_callers_test.go TestForwardKeepsEditBufferUntilWritten -->

**An index of offsets shares the boundary of the bytes it indexes.** The
attribute span index (`attribute.SpanIndex`) holds offsets and lengths, never
bytes, so it carries no lifetime of its own: it is exactly as valid as the base
that owns it and must never be published apart from that base. Because the
offsets are relative to the attribute section rather than to the payload, they
survive a copy of identical bytes unchanged, which is why `Snapshot()` carries
the index across instead of rebuilding it. A caller that produces *different*
bytes gets a new index, never a rebased one.
<!-- source: internal/component/bgp/wireu/wire_update.go -- WireUpdate.Snapshot eager copy on retain -->
<!-- source: internal/core/bgp/attribute/wire.go -- AttributesWire.CarryOver -->
<!-- source: internal/component/bgp/types/rawmessage.go -- RawMessage.IsAsyncSafe borrow-vs-owned boundary -->
<!-- source: internal/component/bgp/reactor/session.go -- returnReadBuffer receive-buffer recycle/poison point -->

**Whatever reads the bytes runs before whatever frees them.** A release path
that both walks a payload and returns its buffer must walk first: the moment
`returnReadBuffer` runs, the slot is available to another goroutine's
`getReadBuf`, so a walk placed after it reads whichever UPDATE won the pool. The
recent-update cache shipped the wrong order until 2026-09-03, and its eviction
released RFC 7911 Path Identifiers by parsing a body it had already given back.
The order is asserted in source rather than at runtime, because the failure is
an interleaving no assertion can schedule
(`TestEvictionWalksTheBodyBeforeItFreesTheBuffer`).
<!-- source: internal/component/bgp/reactor/recent_cache.go -- evictLocked, Delete -->

**Received UPDATE publication ends the session's byte access.** `processMessage`
finishes family and prefix validation before calling `onMessageReceived`. The
callback may transfer the buffer to the cache, whose consumers can finish and
recycle it before the callback returns. The session then handles a pending policy
teardown or fires the normal UPDATE FSM event without reading the payload again.
The event still owns the HoldTimer restart. Control messages do not transfer
their buffers to this cache and retain their existing post-callback handlers.
`TestReceiveUpdateDoesNotReadTransferredStorage` makes reuse deterministic inside
the ownership-taking callback; a borrowed-buffer control preserves ordinary
delivery. The ingress steps' decisions ride on the received event as
`RawMessage.Meta`, a map the callback builds, so they borrow no payload byte and
add nothing to this contract.
<!-- source: internal/component/bgp/reactor/session_read.go -- processMessage -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyMessageReceiver -->

**An admission stop retains existing reader ownership.** The session's owned
receipt gates semantic processing, not socket reading. A partial `ReadFull`
retains its stack and buffer; a completed packet waits in that same pool handle.
The coalesced reader also retains its bounded batch until admission reopens.
Neither buffer is returned, copied to a reload queue, or published while waiting.
On release, ordinary callback ownership transfer/return runs once; on real
session loss, the reader and coalesce cleanup return their remaining handles.
<!-- source: internal/component/bgp/reactor/session_flow.go -- beginAdmission, endAdmission -->
<!-- source: internal/component/bgp/reactor/session_read.go -- readAndProcessMessage -->
<!-- source: internal/component/bgp/reactor/session_coalesce.go -- readAndProcessCoalesced, resetCoalesce -->

The peer metadata `notifyMessageReceiver` builds is copied by value and borrows nothing either; its AS is an `rpc.RemoteAS` value, two words with no pointer.

**A source receipt outlives bytes only through explicit references.** The exact
Session issues its receipt after negotiation and before UP, then its callback
places the scalar on each received UPDATE and the cache value. A byte-identical
`WireUpdate.Snapshot` preserves the scalar; it does not extend source authority.
The Session keeps the source facts available until its queued receive delivery
and synchronous DOWN finish. A selecting process must acquire its own authorized
lease before that delivery reference ends, and explicitly retain it for a
selected route that survives physical DOWN. Cache ownership alone grants none.
<!-- source: internal/component/bgp/reactor/source_session.go -- captureSourceReceipt, sourceMessageCallback, closeSourceReceipt -->
<!-- source: internal/component/bgp/reactor/source_receipt.go -- liveSourceReceipt, sourceReceiptLease -->
<!-- source: internal/component/bgp/wireu/wire_update.go -- SourceReceipt, Snapshot -->

The source lease RPC checks the exact original Peer's compiled bus filter
for the authenticated endpoint. Release revokes the lease before
joining its admitted final writes. Its terminal result is the absence of this
owner's authority, so a retry can complete after the last revoked write has
removed the lease. It allocates no tombstone and touches no foreign lease;
Acquire and Retain keep their stricter admission checks. The lease's context is
a child of the captured Process context, so Stop and internal engine exit cancel a blocked
typed flush before dispatch cleanup waits for it. The later generation cleanup
uses the same ended owner token and releases its source references. Permanent
peer removal joins revoked source writes after its Cease/stop and before its
terminal DOWN; reactor stop keeps its notification order and joins afterward.
<!-- source: internal/component/bgp/reactor/source_lease.go -- sourceLeaseApply, sourceLeaseWithGrant -->
<!-- source: internal/component/bgp/reactor/source_lease_revoke.go -- revokePeers, revokePeerOwner -->
<!-- source: internal/component/plugin/process/selected_owner.go -- SelectedOwner, endSelectedEngine -->

A source-grant removal adds no ownership reference. The reload that removes a
process's grant on a peer revokes that incarnation's leases there and joins
their writes; a revoked lease with an outstanding write keeps its source facts
owned until that write completes, like any revoked lease. A rollback of the
reload restores the grant and never the revoked leases, so no historical
receipt or transaction remains to authorize later work.
<!-- source: internal/component/bgp/reactor/dissemination_revoke.go -- revokeRemovedSourceGrants -->
<!-- source: internal/component/bgp/reactor/source_lease_revoke.go -- revokePeerOwner, revokeSources -->

**A forwarding dedup entry borrows an outgoing item, not a pool slot forever.**
Both rails MUST finish body construction before publishing a materialization
to the per-fan-out dedup table. A failed body MUST abandon its candidate before
returning the outgoing slot; otherwise later destinations can copy a different
UPDATE that has reused that slot. Successful items retain their buffers in the
pending fan-out until all lookups and copies finish, then dispatch normally.
No second buffer owner or retain count is needed.
`TestFailedBodyDoesNotPublishReleasedMaterialization` schedules slot reuse
between a failed destination and a healthy one, and checks the healthy peer's
exact NLRI on both rails, with dedup-disabled controls.
<!-- source: internal/component/bgp/reactor/reactor_api_forward.go -- forwardUpdateSection -->
<!-- source: internal/component/bgp/reactor/forward_rs.go -- reactorForwardRSSection -->

**Stopping a cache scan does not release cached ownership.** `RecentUpdateCache.Stop`
only stops its background scanner. A fixture that keeps a consumer outstanding
must unregister that consumer at cleanup; the cache then returns adopted buffers
after the last worker retain is released. The fan-out and initial-sync replay
fixtures stop their workers before unregistering their named fixture consumer.
The initial-sync cleanup also requires an empty cache, and
`TestSyncOrderFixtureReleasesAdoptedBuffers` checks that its adopted read-pool
buffer returns to the shared pool. Direct `buildFwdBody` callers must also return
the result's `transcodeBuf`, including same-context ADD-PATH rewrites whose split
output has already copied the bytes.
<!-- source: internal/component/bgp/reactor/recent_cache.go -- Stop, UnregisterConsumer -->
<!-- source: internal/component/bgp/reactor/forward_dedup_test.go -- newFanoutHarnessWith, newReflectorHarness -->
<!-- source: internal/component/bgp/reactor/forward_initial_sync_order_test.go -- newSyncOrderRailWith, TestSyncOrderFixtureReleasesAdoptedBuffers -->

**A failed received publication ends cache admission, not active ownership.**
The delivery worker aborts its failed batch and queued receipts after sealing
the source. A read-task failure before handoff aborts that adopted receipt;
earlier queued receipts still drain normally. An aborted entry rejects new
lookups and retains, while existing forward retains protect the original read
slot and every adopted wire variant until their final release. Both cached
forward APIs acquire the lookup and their retain in one cache transaction.
Neither a forced delete nor activation with zero consumers can safely replace
that ownership transfer after a receiver may have published part of a batch.

A callback panic carries its exact adopted-buffer receipt back to the standard
or coalesced read owner. The owner suppresses a duplicate return and re-panics
the original cause into the session's existing task boundary. The coalesced
flush also defers its buffer cleanup, including failure before adoption.
`TestReceivePublicationAbortReleasesReadOwnership` covers nil receivers,
panicking receivers, queued receipts and pre-handoff failures using real pool
slots. `TestReceivePublicationAbortProtectsRetainedReadOwnership` checks lookup
closure and retained receipt/variant survival until final release on both
standard and coalesced reads.

The outer receive callback also preserves ownership accumulated across policy
withdrawal continuations. If the primary publication succeeded and its later
heap-backed continuation panics, the reader still receives the primary's exact
ownership receipt and the original panic cause. That later failure does not
revoke the already-published primary. Its retains continue to protect both the
read slot and adopted variants until final release.
`TestReceivePublicationFollowPanicPreservesPrimaryOwnership` proves this
sequence on both selected read modes. `TestAbortedPublicationRetainSurvivesLateLifecycle`
also exercises late activation, explicit expiry and a pressured gap scan while
an aborted receipt and its variant remain retained.
<!-- source: internal/component/bgp/reactor/recent_cache.go -- abortPublication, getRetained -->
<!-- source: internal/component/bgp/reactor/peer_run.go -- abortDeliveryOwnership -->
<!-- source: internal/component/bgp/reactor/reactor_notify.go -- notifyOneMessage -->
<!-- source: internal/component/bgp/reactor/session_read.go -- finishReadBuffer -->
<!-- source: internal/component/bgp/reactor/session_coalesce.go -- flushCoalesce -->
<!-- source: internal/component/bgp/reactor/receive_publication_abort_test.go -- real pool ownership regressions -->
<!-- source: internal/component/bgp/reactor/receive_publication_follow_panic_test.go -- successful primary survives continuation failure -->
<!-- source: internal/component/bgp/reactor/recent_cache_abort_lifecycle_test.go -- late lifecycle preserves retained aborted bytes -->

### B. Attribute tables
The tables of `internal/component/bgp/attrtable` store each attribute value once, and
the routes share it. A reference is a number of 32 bits. It keeps nothing alive by
itself: its holder gives it back exactly once. `Values.Value` borrows the stored octets
in place, and takes no lock.

**A borrow is good while one of these three lasts:**

| What | Use it for | Its rule |
|------|------------|----------|
| A mark (`Group.Mark`) | One candidate, one row or one batch | It begins before the reference is read out of the route. It ends before anything that can wait: a write, a channel, an RPC, or the distance to a next hop |
| A reference of the reader's own (`Retain`) | A read that can wait, or a route kept for later | The reader gives it back after its last look |
| The lock of the store that the route is in | A walk inside the store | The route cannot leave the store while the lock is held |

A reference taken from a route under one mark says nothing under the next: the value can be freed
between the two. `Paths.Append` and `Lists.List` answer with a copy. The octets of
an AS path are then the caller's. The references in a copied list are borrowed, and are good
only as long as the list is.

**A released value is freed later, and never under a reader.** A value that loses its last
reference goes into a queue with the number of the current epoch. Each mark counts in an
epoch too. A value is freed only when the epoch has moved twice since its release, and the epoch
does not move while a mark of the one before is open. A value that gets a reference
again while it waits is not freed. Nothing moves a stored value, so a borrow never
outlives a move.

One mark that stays open therefore keeps every later release in the queue, and memory
grows. `bgp-rib` and `bgp-adj-rib-in` each run one worker that shortens the queues. After 30 seconds
it reports the kind of read that holds them. `bgp-rib` shows that as
`doctor-bgp-rib-long-read`.

`bgp-adj-rib-in` marks no read: each of its reads holds the lock of its store. A long read
that its worker reports is therefore a defect of Ze, and is logged as one.
<!-- source: internal/component/bgp/plugins/adj_rib_in/host.go -- startSharedWorkerLocked -->

**A wrong reference.** A release build cannot always tell that a reference is used after its
release, because its position can hold another value by then. A release of something that has no
reference changes nothing, answers `ErrNotHeld`, and is logged once for each table. A debug
build does not use a freed position again and overwrites what was there, so
a late reader meets the poison and never another value.
<!-- source: internal/component/bgp/attrtable/mark.go -- Group.Mark, Mark.End, epochsToWait -->
<!-- source: internal/component/bgp/attrtable/section.go -- drop, turns, reportWrong, ErrNotHeld -->
<!-- source: internal/component/bgp/attrtable/values.go -- Values.Value, Values.Retain, Values.Release, retire -->
<!-- source: internal/component/bgp/attrtable/lists.go -- Lists.List -->
<!-- source: internal/component/bgp/attrtable/paths.go -- Paths.Append -->
<!-- source: internal/component/bgp/attrtable/slab.go -- positionsReused -->
<!-- source: internal/component/bgp/attrtable/worker.go -- Worker, longReadAfter -->
<!-- test: internal/component/bgp/attrtable/delayed_test.go TestReleasedValueWaitsForEveryReader, TestReleasedValueIsTakenBack, TestWrongReleaseChangesNothing -->
<!-- test: internal/component/bgp/attrtable/debug_test.go TestFreedPositionIsScrambled -->
<!-- test: internal/component/bgp/plugins/rib/attribute_tables_test.go TestElectionAsksForNoDistanceUnderAMark, TestReadersUnderAttributeReuse -->

### C. ribForwardHandle — lazy copy
One UPDATE's wire bytes are offered to zero-or-more RIB `Change` subscribers.
Usually nobody retains, so nothing is copied. A subscriber that wants the bytes
past the handler calls `AddRef`, whose first call materializes an owned copy.
Enforcement: the owned copy is poisoned on final `Release`, so reading `Bytes()`
after release reads poison in debug.
<!-- source: internal/component/bgp/plugins/rib/forward_handle.go -- ribForwardHandle lazy copy + Release poison -->
<!-- source: internal/core/rib/locrib/forward_handle.go -- ForwardHandle/ForwardBytes AddRef/Release/Bytes contract -->

### D. redistevents batch — borrow-only
A pooled `RouteChangeBatch` is emitted synchronously; every subscriber has
returned by the time `Emit` returns, which is the boundary. The batch is a
pure Borrow — it MUST NOT be retained past dispatch, and there is no retain
mechanism. Enforcement: `ReleaseBatch` overwrites each entry's *scalar* fields
(`Action`/`Metric`/`Table`/`OriginAS`) with a recognizable sentinel in debug, so
a retained batch read after release sees an obviously-invalid value instead of a
plausible-looking zero. The `netip` `Prefix`/`NextHop` fields stay zero either
way: a zero `netip` is already `IsValid()==false` (not `0.0.0.0/0`), so it needs
no sentinel, and leaving it zero keeps its `z` pointer nil (GC-safe).

Note: `RouteChangeEntry` embeds `netip.Prefix`/`netip.Addr`, which carry an
internal `z` pointer. Raw byte-poisoning would fabricate a bogus pointer and
crash the GC, so contract D uses a struct sentinel (scalar fields set to a
`0xDEADBEEF`-style marker; the `netip` fields left zero so their pointers stay
nil and GC-safe) instead of `memguard.Poison`. It still gates on
`memguard.Enabled` and follows the same boundary discipline.
<!-- source: internal/core/redistevents/pool.go -- ReleaseBatch entry sentinel poison in debug -->

## Enforcement model

- **One primitive.** `memguard.Poison`/`IsPoisoned` is the single byte-poison
  implementation (contracts A, B, C). Contract D uses a struct sentinel because
  `netip` pointers preclude byte-poison, but under the same `memguard.Enabled`
  gate.
- **Debug-only, zero release cost.** `memguard.Enabled` is a compile-time
  constant: `true` under `//go:build debug`, `false` otherwise. Every poison
  call site is wrapped in `if memguard.Enabled { ... }`, so release builds
  dead-code-eliminate the guard, the poison, and any slice expression built as
  its argument. No allocation is added on any release path.
- **Silent → loud.** Each contract's previously-silent failure (recycled bytes,
  another route's bytes, freed bytes, zeroed-but-plausible entries) becomes a
  poison read in debug, caught by a debug-tagged test.
- **What debug does not do.** These are test/chaos-time detectors, not
  production guards. In a release build, the mark, the reference or the lock of the
  reader is the whole protection of a value in an attribute table.
- **Debug memory ceiling.** A debug build never uses a freed position of an attribute
  table again, so its tables only grow. A long debug soak that stores enough
  different values fills a section (8,388,608 values of one size class), and the
  table then refuses routes with `ErrFull` and does not recover. A release build
  uses freed positions again. Size high-churn debug
  soaks accordingly (or run them against a release build).

Run the enforcement with `CGO_ENABLED=0 go test -tags debug ./...`.
