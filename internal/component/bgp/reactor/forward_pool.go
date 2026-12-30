// Design: docs/architecture/core-design.md — per-peer forward worker pool
// Design: docs/architecture/buffer-architecture.md -- zero-copy, copy-on-modify (Incoming/Outgoing Peer Pools, Global Shared Pool)
// Overview: reactor.go — BGP reactor event loop and peer management
// Detail: forward_pool_weight.go — burst fraction, buffer demand calculation
// Detail: forward_pool_weight_tracker.go — per-peer weight tracking and pool budget
// Detail: forward_pool_congestion.go — two-threshold congestion enforcement
// Related: reactor_api_forward.go — UPDATE forwarding dispatches to forward pool
// Related: reactor_metrics.go — metrics loop polls overflow depth, pool ratio, source stats
// Related: bufmux.go — block-backed buffer multiplexer (shared buffer pools)
//
// Algorithm overview:
//
// Each destination peer gets a worker goroutine + bounded channel. Incoming
// UPDATEs are dispatched to the destination's channel (TryDispatch). If the
// channel is full, items spill into a shared overflow pool. Workers drain
// their channel in batches, writing wire bytes directly to the peer's TCP
// bufio.Writer, then flushing once per batch.
//
// A channel item aliases the source cache entry's bytes zero-copy. An overflow
// item does not: it can outlive the entry, so dispatchOverflow copies its bodies
// into the overflow handle it already holds (ownOverflowBodies, forward_body.go).
//
// Weight tracking sizes per-peer channel capacity proportional to the peer's
// NLRI volume. Congestion control uses two thresholds (warn/critical) on the
// shared buffer pool usage ratio to pause slow peers before memory exhaustion.

package reactor

import (
	"bytes"
	"context"
	"net/netip"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/memguard"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// fwdLogger returns the lazy logger for forward pool warnings.
var fwdLogger = slogutil.LazyLoggerWithDesc("bgp.forward", "BGP per-peer forward worker pool")

// fwdKey identifies a per-destination-peer forward worker.
// Uses (instance, netip.AddrPort) to distinguish peers across network instances
// and across ports sharing the same IP.
type fwdKey struct {
	instance string
	peerAddr netip.AddrPort
}

// fwdItem is a unit of work dispatched to a forward worker.
// Pre-computed send operations for one destination peer from one ForwardUpdate call.
// The worker executes rawBodies then updates under writeMu (fwdBatchHandler).
type fwdItem struct {
	// Optional original destination restriction from an admitted request. These
	// are not source ownership; final adjOut admission rechecks the tuple.
	destinationOwner   uint64
	destinationSession uint64
	boundWrite         *boundForwardTargetWrite // Existing worker carries one captured synchronous writer obligation.
	bound              *boundForwardStage       // Borrowed until the bound request final flush joins.
	rawBodies          [][]byte                 // Zero-copy or split pieces: writeOriginatedBodyPreFiltered when originated, else writeRawUpdateBody
	updates            []*message.Update        // Re-encode path: writeUpdateGated, gated when originated
	peer               *Peer                    // Target peer for all operations
	session            *Session                 // Destination incarnation captured before materialization
	authority          adjOutAuthority

	// exportGeneration is the Peer.exportGeneration read together with the chain
	// that judged this item, zero when no chain ran ahead of the writer: the
	// writer's own gate judges it, or nothing stamped it and it reads as old.
	exportGeneration uint64
	// scopeGeneration is the Peer.scopeGeneration loaded BEFORE reading the
	// peer's linkScope or next-hop forwarding facts to build this item. Zero
	// means unstamped (took no next hop from scope), never read as old.
	scopeGeneration uint64
	// expectedSkipped counts keys on a bound adjOutExpected announcement that
	// the final writer left off the wire because the receipt was absent,
	// overtaken, zero, or owed to recovery (applied in adjOutWrite.applyStaged).
	expectedSkipped int
	// sourceEnded counts the keys of a held route's re-send or restore that the
	// final writer left off the wire because their source can no longer send them.
	sourceEnded int

	// pathsLimitDemotion marks an election's withdrawal of a path the RIB
	// ranked outside the peer's PATHS-LIMIT: its owner is current, and the
	// recovery writer withdraws it anyway (session_paths_limit_elect.go).
	pathsLimitDemotion bool
	// retainedSource marks an elected route whose source session had ended when
	// the round judged it. Only a write token of the round lets the worker write
	// it (recoveryAdmission.covers).
	retainedSource bool
	// recoveryWithdrawFam and recoveryWithdrawNLRI hold a staged recovery
	// withdrawal's address family and destination-framed wire NLRI bytes
	// (including any four-octet ADD-PATH Path Identifier), staged without a
	// read buffer or recentUpdates entry. recoveryBucketMerge packs adjacent
	// matching withdrawals into wire UPDATE bodies before fwdBatchHandler
	// writes them. Zero/nil on every other item.
	recoveryWithdrawFam  family.Family
	recoveryWithdrawNLRI []byte
	// registryRetirement is a restriction from a genuine accepted-entry registry
	// context, never caller metadata or selection authority. Its old direct
	// cleanup MUST spare output subsequently owned by a selecting process.
	registryRetirement bool
	// legacyOriginFallback marks a direct-rail announcement routed around an
	// ordinary selecting owner solely because that owner did not support
	// OriginIntake at announcement time (not because of `rib to disable` or
	// absent ordinary owner). Such a fallback does NOT mark directHeld, so a
	// later OriginIntake-capable restart can supersede the slot cleanly.
	legacyOriginFallback bool
	// ownRouteWithdrawal limits a non-stale unowned policy removal to a
	// non-selected local route (adjOutWrite.allow), sparing both received
	// routes and RIB-selected local outputs.
	ownRouteWithdrawal bool
	// givesBack marks a withdrawal that stands in for a refused announcement and
	// whose rail cannot give a displaced route back itself. The writer notes each
	// slot it empties for the readvertise worker (adjOutWrite.noteGiveBack).
	givesBack bool
	// participantsAsked says that the rail of this refused announcement has already
	// offered the peer the route of each participant behind the refused one. The
	// readvertise worker then offers none of them again: its refusal would end a
	// record that a refresh and a session-up replay keep (settleWithheldEntries).
	participantsAsked bool
	// refusedAfter bounds an ownRouteWithdrawal that stands in for a refused
	// announcement: it is the last message ID allocated before that announcement,
	// so a route recorded under a later one is spared. That is a part of the same
	// announcement that was sent, or a newer route. Zero sets no bound.
	refusedAfter uint64
	// slotOrigin names the kind of origin of a route that the other fields do not
	// tell: the default route, a plugin's configured route, a participant's recorded
	// route, and the route that a withdrawal stands in for. Zero derives it
	// (itemOriginSlot). A withdrawal under an item that sets it spares the slot of
	// every other kind (sparesSlotOf).
	slotOrigin originSlotKind
	// ownNextHop is set by the writer when it withheld this item because its next
	// hop is the peer's own address (RFC 4271 Section 5.1.3): the write answers
	// nil, so this is how the rail that sent the item learns of the refusal.
	ownNextHop bool
	// denied is set by the writer when export policy denied this item, or some of
	// its routes: the write answers nil, as for ownNextHop.
	denied bool
	// unanswered is set by the writer when a filter did not answer for this item.
	// The write answers nil, and the version the peer holds stays.
	unanswered bool
	// refresh is the allowance of the refresh offer this item writes, which the
	// originate gate reads (Peer.egressGate). Nil for every other item.
	refresh *filterAllowance
	// withheld, where the rail set it, collects the routes of this item that the
	// peer was not sent, each with its cause. A route it does not name was sent, or
	// the peer held it already.
	withheld *withheldRoutes
	// settlesOwnNextHop says that the rail reads ownNextHop and withdraws the
	// version the peer holds itself. The writer then withdraws nothing. A rail that
	// also set withheld settles the routes that export policy denied in the same way.
	settlesOwnNextHop bool
	// slots limits which slots an announcement may take, by the message ID and the
	// origin of the route they hold (adjOutWrite.allow). The limit is the item's own,
	// so another writer of the same route is not bound by it.
	slots slotLimit
	// endsParticipant marks the withdrawal of the route of a participant that ended.
	// It leaves alone a slot that a named origin of another kind has taken since
	// (sparesSlotOf).
	endsParticipant bool
	// reconcile marks a post-commit export-policy reconciliation write for a
	// non-selected local route replayed from bgp-rib's ribOut. It stamps
	// bgptypes.ReconcileMeta on sentMeta so adjOutWrite.allow suppresses
	// unchanged local advertisements by signature equality.
	reconcile bool
	// reconcileConfigured marks a post-commit export-policy reconciliation write
	// for a peer-configured local route (static, default-originate, or plugin
	// route). Genuine policy denial synthesizes an ownRouteWithdrawal while a
	// fail-closed filter error sets reconcileFailed and leaves the held route intact.
	reconcileConfigured bool
	reconcileDenied     bool
	reconcileFailed     bool
	// forbidWithdrawals blocks every withdrawal in adjOutWrite.allow for an
	// unowned stale batch (Stale > 0, authority == adjOutUnspecified), sparing
	// received, selected, fresher local, and empty keys alike.
	forbidWithdrawals bool
	provenance        *fwdProvenance
	// policyRemovals are at most two source-owned children written before this
	// item's effective output. They never nest or own a queue/cache completion.
	policyRemovals []fwdPolicyRemoval
	// endedPaths are the routes that an UPDATE withdrew or announced, for an item that
	// carries no body because the UPDATE's source session had ended
	// (withdrawAfterSourceEnd). The items of all clients share the slice, so nothing
	// may change it.
	endedPaths           []endedPath
	writeBody            int    // Original body ordinal, before final ownership filtering
	expectedMessage      uint64 // Exact sent receipt for replay/cleanup, never ordinary withdrawal
	initialReplay        uint64 // Exact peer-up Session receipt
	initialLocal         bool   // Captured explicit local origin, never inferred from absence
	initialSourcePath    uint32
	initialSourceAddPath bool
	initialSourceState   PeerState
	done                 func()         // Called after all ops complete (Release cache entry)
	peerBufIdx           int            // 1-based index into per-peer pool; 0 = not from per-peer pool
	peerPoolRef          *peerPool      // Pool to return buffer to (avoids map lookup + lock)
	overflowBuf          BufHandle      // Overflow MixedBufMux handle holding this item's copied bodies (ownOverflowBodies); nil Buf = not from overflow
	meta                 map[string]any // Route metadata from ReceivedUpdate; set on sent events
	sourcePeerStr        string         // Source peer address string for ribOut stale-scoping
	sourceMessageID      uint64         // Original received generation for ownership and AIGP, not a replay cache ID
	receivedPeer         *Peer
	receivedGeneration   uint64
	sourcePolicyEpoch    uint64
	// policyJudged is set by the worker, for one hold of writeMu, on an item that the
	// import policy of its source admitted at the start of that hold (judgeWaited).
	policyJudged bool
	// passesHeld marks a sentinel that does not wait behind the items that a hold
	// keeps in overflow (fwdPool.settlePeerForKey).
	passesHeld    bool
	sourceReceipt uint64 // Original source-session receipt, never a current-peer lookup.
	selected      *selectedWrite
	recovery      *recoveryAdmission
	aigpOrigin    sendOrigin
	aigpRevision  uint64
	aigpReplay    *aigpReplayTicket
	// The writer MUST retain a recomputation candidate only for this refusal.
	aigpCostWithheld bool
	// prePolicy is the export input of a forwarded announcement: the received
	// section the destination's export chain judged (newForwardPrePolicy).
	// writeUpdateBody names it on this item's sent events; ownOverflowBodies
	// detaches it from the read buffer with the bodies. Zero on every other item.
	prePolicy forwardPrePolicy
	// judgedInput is the export input recorded at the first send of a route this
	// item sends again on the announce rail: a stale re-advertisement or a
	// peer-up replay. The writer compares the output with it to tell what export
	// policy added (communityBoundary), before any input the originate gate
	// captured for this write. No sent event names it.
	judgedInput prePolicyWrite
	// boundaryJudged marks a transactional replay, from which the writer removes
	// no non-transitive community. A received route's candidate passed the AS
	// boundary when it was built (Session.settleReplayBoundary). A route Ze
	// originates keeps every community.
	boundaryJudged bool
	supersedeKey   uint64 // FNV-1a hash of raw body for route superseding (AC-23); 0 = no superseding
	// initialUpdate marks an item that belongs to the destination's initial
	// routing update (a peer-up replay), so it passes the destination's replay
	// fence where a live change waits (Peer.forwardOrderHold).
	initialUpdate bool
	// relay says which stored-route relay built this item, if any. The final
	// writer reads it to decide whether a route the peer holds is sent again
	// (adjOutWrite.comparesReceived). The engine sets it. A plugin's request
	// chooses only between fwdRelayStored and fwdRelayValidation
	// (rpc.StoredRoute.ValidationChange).
	relay fwdRelayKind
	// originated marks an announce-rail UPDATE queued behind this destination's
	// forwards (reactor_api_batch.go, queueBehindForwards). It has not been
	// through the peer's export chain, so the worker writes it through
	// writeUpdate, which runs that chain, and not writeUpdatePreFiltered.
	originated bool
	// allowASSet exempts an originated route built under a verified
	// `ze exabgp plugin` bridge grant from the RFC 9774 Section 3 AS_SET send
	// guard in Session.writeUpdateBodyWithOptions. Ignored unless originated is
	// also true.
	allowASSet bool
	// configStatic, nextHopSelf, and directOrigin carry send-scoped attribution
	// into Session.sentConfigStatic, Session.sentNextHopSelf, and
	// Session.sentDirectOrigin under writeMu.
	configStatic bool
	nextHopSelf  bool
	directOrigin bool
	// endOfRIB marks an End-of-RIB marker queued behind this destination's
	// forwards (reactor_api_forward.go, AnnounceEOR). Its one update is the
	// marker, and the worker meters or hands back its claim once the batch
	// settles (settleEndOfRIB). Nil for every other item.
	endOfRIB *fwdEndOfRIB

	// channelCounted marks an item TryDispatch counted in its destination's
	// Peer.fwdChannelPending. safeBatchHandle takes the count back once the
	// item is written, and only for an item carrying this mark.
	channelCounted bool
	// replayTransition and replayPriorReceipt are writer-owned sent-event
	// transition markers ("policy-withdrawn" or "policy-restored") and the prior
	// receipt S they settle; never populated from caller RouteMeta.
	replayTransition   string
	replayPriorReceipt uint64
	// replayRestore authorizes a transactional policy-restored write of a
	// source-owned path whose cut and authority were verified under writeMu.
	replayRestore bool
}

// countOnChannel counts the item in its destination's Peer.fwdChannelPending
// before TryDispatch sends it, so no reader sees the item on the channel with
// the count still at zero. A sentinel names no peer and carries no bytes, so it
// is not counted.
func (item *fwdItem) countOnChannel() {
	if item.peer == nil {
		return
	}
	item.channelCounted = true
	item.peer.fwdChannelPending.Add(1)
}

// uncountOnChannel takes back countOnChannel for a send that did not happen.
func (item *fwdItem) uncountOnChannel() {
	if !item.channelCounted {
		return
	}
	item.channelCounted = false
	item.peer.fwdChannelPending.Add(-1)
}

// forwardSourceCurrent is lock-free because workers call it under the
// destination write lock. Stop and re-establishment invalidate old generations.
func forwardSourceCurrent(peer *Peer, generation uint64) bool {
	return peer == nil || (!peer.stopping.Load() &&
		peer.State() == PeerStateEstablished && peer.forwardGeneration.Load() == generation)
}

// initialSourceCurrent is the source-incarnation fence for exact retained
// history admitted behind the destination's initial replay gate. The RIB has
// already validated its received path/revision; the captured state prevents a
// retained-down snapshot from following re-establishment on the same generation.
func initialSourceCurrent(peer *Peer, generation uint64, state PeerState) bool {
	return peer != nil && !peer.stopping.Load() && peer.State() == state &&
		peer.forwardGeneration.Load() == generation
}

// sourcePolicyCurrent is the import-policy fence for received work, separate
// from the session fences above: a policy change keeps the session, its
// generation and its retained-down state, so neither of those may stand in for
// it. epoch is the work's ORIGINAL admission (Peer.sourcePolicyEpoch captured
// at receive), never the epoch at dispatch or replay. A nil peer is a local
// origin, which no import policy admits, and is current. Zero is unrecorded
// and never current for received work: there is no fallback to the live epoch.
// Lock-free; writers call it under the destination's writeMu, where
// advanceSourcePolicyEpoch's coordinator settles them.
// RFC 8212 Section 3: "Routes contained in an Adj-RIB-In associated with an
// EBGP peer SHALL NOT be considered eligible in the Decision Process if no
// explicit Import Policy has been applied."
func sourcePolicyCurrent(peer *Peer, epoch uint64) bool {
	return peer == nil || (epoch != 0 && peer.sourcePolicyEpoch.Load() == epoch)
}

// sentOwnerCurrent is the import-policy fence for a plugin's re-send of an
// exact sent advertisement (an adjOutExpected write: bgp-rib's replay, resend
// or abort restore). The reactor decides it; the request's epoch alone never
// does, since any plugin can learn the live one. owner is the exact receipt's
// owner, from the destination's entry or, for a receipt an invalidation
// removed, its released record, whose stamp is window (zero for an entry);
// epoch is the request's SourcePolicyEpoch, under which an admitted write
// re-owns the entry. A nil source is a local origin and is current. Otherwise
// the source Peer must still exist (a Peer a configuration change removed is
// stopping and never restarts; its replacement is another Peer with its own
// epoch), epoch must be the live one, and either:
//   - a live entry's own admission is that live epoch, or
//   - the released record is stamped with the invalidation whose abort issued
//     the live epoch (sourcePolicyWindow), so the write is its abort restore.
//
// Everything else is refused: an entry admitted under a superseded policy, a
// record of a finalized or another invalidation. Lock-free; the writer calls
// it under the destination's writeMu.
// RFC 8212 Section 3: "Routes contained in an Adj-RIB-In associated with an
// EBGP peer SHALL NOT be considered eligible in the Decision Process if no
// explicit Import Policy has been applied."
func sentOwnerCurrent(owner adjOutPath, window, epoch uint64) bool {
	source := owner.source
	// refuse-by-default: guards adjOutPath.source -- a nil source is the local-origin owner, which no source policy admits, so no epoch can supersede it
	if source == nil {
		return true
	}
	if source.stopping.Load() {
		return false
	}
	if !sourcePolicyCurrent(source, epoch) {
		return false
	}
	if window == 0 {
		return owner.policyEpoch == epoch
	}
	open := source.sourcePolicyWindow.Load()
	return open != nil && open.aborted && open.restore == epoch && open.applied == window
}

// fwdWriteDeadlineDefault is the default write budget of a BGP session (30
// seconds): how long one write to a peer's socket may take before it fails and
// the session is retired. Every UPDATE writer is bound by it through the write
// path acquisition (session_write_mutex.go), the forward pool's batches
// included, and it caps the control-message budget (controlWriteDeadline).
// Overridable via env var ze.fwd.write.deadline, whose name dates from when
// only the forward pool carried it.
const fwdWriteDeadlineDefault = 30 * time.Second

// fwdWriteDeadlineNs holds the resolved write budget in nanoseconds,
// cached at package init to avoid per-write env.GetDuration overhead on
// the hot path. Overridden by initFwdWriteDeadline() at reactor startup.
// Stored via atomic.Int64 for safe concurrent access.
var fwdWriteDeadlineNs atomic.Int64 //nolint:gochecknoglobals // hot-path cache

func init() {
	fwdWriteDeadlineNs.Store(int64(fwdWriteDeadlineDefault))
}

// initFwdWriteDeadline reads ze.fwd.write.deadline from env and caches it.
// Called once from reactor startup, before any forward pool dispatch.
func initFwdWriteDeadline() {
	d := env.GetDuration("ze.fwd.write.deadline", fwdWriteDeadlineDefault)
	if d <= 0 {
		d = fwdWriteDeadlineDefault
	}
	fwdWriteDeadlineNs.Store(int64(d))
}

// fwdWriteDeadline returns the cached write budget every UPDATE writer of a
// session arms when it takes the write path.
func fwdWriteDeadline() time.Duration {
	return time.Duration(fwdWriteDeadlineNs.Load())
}

// fwdBatchHandler executes pre-computed send operations for a batch of fwdItems.
// Acquires the session write lock once, writes all messages to bufWriter, flushes once.
// On first write error, remaining items in the batch are skipped.
// Errors are logged; recovery admissions also receive the hard failure so their
// owner can fail closed. A batch whose destination is no longer writable
// records its undelivered forwards and settles recovery admissions with
// errRecoveryDestinationClosed.
//
// Takes the write path through the session's acquisition, which arms the write
// budget so a stuck peer cannot block the worker goroutine indefinitely. The
// release clears it after the batch write+flush completes (or fails).
func fwdBatchHandler(key fwdKey, items []fwdItem) {
	if len(items) == 0 {
		return
	}
	// Deferred first, so it runs last: after the flush has committed the
	// batch's AIGP write receipts, on every exit.
	defer releaseAIGPReplays(items)

	// Select the destination from the first REAL item: sentinel items (barrier
	// done-callbacks, overflow wake-ups) carry a nil peer and no data, and a
	// batch may interleave them with real items. Returning on items[0] alone
	// would skip the writes of every real item batched behind a sentinel
	// (their done() would still fire in safeBatchHandle -- silent route loss).
	var peer *Peer
	for i := range items {
		if items[i].peer != nil {
			peer = items[i].peer
			break
		}
	}
	if peer == nil {
		// Sentinel-only batch — nothing to write. done() is called by
		// safeBatchHandle regardless.
		return
	}

	peer.mu.RLock()
	session := peer.session
	peer.mu.RUnlock()

	if session == nil {
		refuseClosedForwardDestination(items)
		return
	}

	// An End-of-RIB item's claim settles on every exit below, once writeMu is
	// released (Peer.claimInitialSyncEOR takes p.mu). written turns true only
	// after the flush that puts the batch on the socket.
	written := false
	defer func() { settleEndOfRIB(peer, session, items, written) }()

	session.mu.RLock()
	state := session.fsm.State()
	conn := session.conn
	session.mu.RUnlock()

	if state != fsm.StateEstablished {
		refuseClosedForwardDestination(items)
		return
	}
	if conn == nil {
		refuseClosedForwardDestination(items)
		return
	}

	// The held form of the write path acquisition: the policy-replay requeue
	// below needs the path before any budget is armed, and a refused budget
	// here fails the batch's recovery admissions without retiring the session,
	// which the recovery owner ends with a Cease of its own.
	session.holdWrites()
	defer session.releaseWrites()
	waits := judgeWaited(items)
	if waits || peer.policyReplayHolds.Load() != 0 {
		peer.reactor.fwdPool.requeueForwardHold(key, items)
	}

	// Arm the write budget AFTER acquiring the write path so the full budget
	// is available for TCP writes (not consumed by mutex contention).
	// releaseWrites clears it after write+flush completes or fails. The budget
	// is cached at startup to avoid per-batch env.GetDuration overhead (hot
	// path: called thousands of times/sec).
	if err := session.armWriteBudget(fwdWriteDeadline()); err != nil {
		session.forwardCondition.writeFailed.Store(true)
		reportForwardWriteRefusal(peer, "arm the write deadline", err)
		failRecoveryWrites(items, session, err)
		return
	}

	defer func() {
		session.clearItemFacts()
		session.commitAIGPWrites(false)
	}()

	// Bucket merge: group items with identical post-egress attrs into fewer
	// outbound UPDATEs with packed NLRIs. Reduces per-message header overhead
	// and TCP write syscall count.
	nc := peer.negotiated.Load()
	extMsg := nc != nil && nc.ExtendedMessage
	maxBodySize := fwdBucketMaxBodySize(extMsg)
	items = fwdBucketMerge(items, maxBodySize)

	for i := range items {
		sections := items[i : i+1]
		var staged [][]int
		if recovery := items[i].recovery; recovery != nil {
			if recovery.ctx != nil {
				if err := recovery.ctx.Err(); err != nil {
					recovery.err = err
					continue
				}
			}
			// Per key: a stale record, epoch or candidate leaves its key
			// owed, and a generation change re-owes that key with its
			// source excluded, never relabeling selected bytes.
			if !recovery.admit(session) {
				continue
			}
			// Only the admitted keys' sections, packed as ordinary
			// forwards are; staged maps each back to its keys.
			sections, staged = recoveryBucketMerge(recovery, maxBodySize)
		}
		for j := range sections {
			item := &sections[j]
			sourceCurrent := forwardSourceCurrent(item.receivedPeer, item.receivedGeneration)
			if item.authority == adjOutInitial && !item.initialLocal {
				sourceCurrent = initialSourceCurrent(item.receivedPeer, item.receivedGeneration, item.initialSourceState)
			}
			if recovery := items[i].recovery; recovery != nil && !sourceCurrent {
				sourceCurrent = recovery.covers(item)
			}
			if item.authority != adjOutExpected && !sourceCurrent {
				if recovery := items[i].recovery; recovery != nil {
					for _, k := range staged[j] {
						recovery.reowe(k)
					}
					continue
				}
				// The announcements of this item are refused. Nothing else names the
				// routes that it withdraws or replaces at this client, so the end of
				// its source does not drop those.
				if err := session.writeEndedWithdrawals(item); err != nil {
					reportForwardWorkerWriteFailure(session, peer, item.originated, err)
					failRecoveryWrites(items, session, err)
					return
				}
				continue
			}
			if item.session != nil {
				if item.session != session {
					item.recordUndeliveredForward()
					continue
				}
			}
			// A marker claimed for an earlier session is not this session's to send.
			if mark := item.endOfRIB; mark != nil && mark.session != session {
				continue
			}
			if replay := item.aigpReplay; replay != nil &&
				(replay.record.session != session || session.aigpReactor == nil || !session.aigpReactor.currentAIGPAdvertisement(replay.record)) {
				continue
			}
			session.sentAIGPOrigin = item.aigpOrigin
			session.sentAIGPRevision = item.aigpRevision
			session.sentAIGPCostWithheld = item.aigpCostWithheld
			session.sentMeta = item.meta // Route metadata for sent event callbacks.
			session.sentSourcePeerStr = item.sourcePeerStr
			session.sentSourceMessageID = item.sourceMessageID
			session.sentForward = item
			session.sentConfigStatic = item.configStatic
			session.sentNextHopSelf = item.nextHopSelf
			session.sentDirectOrigin = item.directOrigin
			session.sentScopeGeneration = item.scopeGeneration
			item.writeBody = 0
			// RFC 4271 Section 9.1.3: admit source removals before output or
			// EOR. An active RIB owner may settle the wire decision later.
			pendingBeforeRemoval := len(session.aigpPending)
			// The source can end while its item is written. The writer then refuses
			// the rest of the item, and the later items of the batch still go out.
			ended := false
			if err := session.writePolicyRemovals(item); err != nil {
				if ended = item.endedInWrite(err); ended {
					discardPendingAIGPSince(session, pendingBeforeRemoval)
					err = session.writeEndedWithdrawals(item)
				}
				if err != nil {
					flushAcceptedBatchBeforeError(session, peer, pendingBeforeRemoval)
					failRecoveryWrites(items, session, err)
					return
				}
			}
			if ended {
				continue
			}
			// A refused announcement is withdrawn up to here (fwdItem.refusedAfter).
			newest := currentMsgID()
			for index, body := range item.rawBodies {
				pendingBefore := len(session.aigpPending)
				var err error
				if item.originated {
					// writeOriginatedBodyPreFiltered MUST keep this installed
					// owner through final non-policy origination admission.
					err = session.writeOriginatedBodyPreFiltered(body)
				} else {
					err = session.writeRawUpdateBody(body)
				}
				if err != nil && item.endedInWrite(err) {
					ended = true
					discardPendingAIGPSince(session, pendingBefore)
					if err = session.writeEndedWithdrawals(item); err == nil {
						break
					}
				}
				if err != nil {
					reportForwardWorkerWriteFailure(session, peer, item.originated, err)
					if item.originated && isRouteScopedSendError(err) {
						discardPendingAIGPSince(session, pendingBefore)
						var lost int
						for _, unsent := range item.rawBodies[index:] {
							lost += refusalUnits(unsent, session.sendCtxID)
						}
						peer.recordOriginRefusal(err, lost, routeWriteFailed)
						if withdrawErr := session.withdrawRefusedBodies(item, item.rawBodies[index:], newest); withdrawErr != nil {
							reportForwardWorkerWriteFailure(session, peer, item.originated, withdrawErr)
							if !isRouteScopedSendError(withdrawErr) {
								flushAcceptedBatchBeforeError(session, peer, pendingBefore)
								failRecoveryWrites(items, session, withdrawErr)
								return
							}
						}
						break
					}
					flushAcceptedBatchBeforeError(session, peer, pendingBefore)
					failRecoveryWrites(items, session, err)
					return
				}
				item.writeBody++
			}
			if ended {
				continue
			}
			for index, update := range item.updates {
				pendingBefore := len(session.aigpPending)
				// Forward sections already passed policy; originated items
				// retain the ordinary writer's export gate.
				if err := session.writeUpdateGated(update, item.originated); err != nil {
					if item.endedInWrite(err) {
						discardPendingAIGPSince(session, pendingBefore)
						if err = session.writeEndedWithdrawals(item); err == nil {
							break
						}
					}
					reportForwardWorkerWriteFailure(session, peer, item.originated, err)
					if item.originated && isRouteScopedSendError(err) {
						discardPendingAIGPSince(session, pendingBefore)
						var lost int
						left := make([][]byte, 0, len(item.updates)-index)
						for _, unsent := range item.updates[index:] {
							unsentBody := fwdPackUpdateBody(unsent)
							lost += refusalUnits(unsentBody, session.sendCtxID)
							left = append(left, unsentBody)
						}
						peer.recordOriginRefusal(err, lost, routeWriteFailed)
						if withdrawErr := session.withdrawRefusedBodies(item, left, newest); withdrawErr != nil {
							reportForwardWorkerWriteFailure(session, peer, item.originated, withdrawErr)
							if !isRouteScopedSendError(withdrawErr) {
								flushAcceptedBatchBeforeError(session, peer, pendingBefore)
								failRecoveryWrites(items, session, withdrawErr)
								return
							}
						}
						// Refuse this offered item, not later independent items
						// or the flush of bytes already accepted in the batch.
						break
					}
					flushAcceptedBatchBeforeError(session, peer, pendingBefore)
					failRecoveryWrites(items, session, err)
					return
				}
				item.writeBody++
			}
		}
	}
	if err := session.flushWrites(); err != nil {
		session.forwardCondition.writeFailed.Store(true)
		fwdLogger().Warn("forward batch flush failed",
			"code", codeDoctorBGPPeerCongested,
			"peer", peer.Settings().Address,
			"err", err,
		)
		failRecoveryWrites(items, session, err)
		return
	}
	written = true
	for i := range items {
		if recovery := items[i].recovery; recovery != nil && !recovery.settled && recovery.err == nil {
			recovery.settle()
		}
	}
}

// clearItemFacts drops what the worker told the writer about the item it wrote, so
// that no later write is attributed to that item. Caller MUST hold session.writeMu.
func (s *Session) clearItemFacts() {
	s.sentMeta = nil
	s.sentSourcePeerStr = ""
	s.sentSourceMessageID = 0
	s.sentAIGPOrigin = sendOrigin{}
	s.sentAIGPRevision = 0
	s.sentAIGPCostWithheld = false
	s.sentForward = nil
	s.sentConfigStatic = false
	s.sentNextHopSelf = false
	s.sentDirectOrigin = false
	s.sentScopeGeneration = 0
}

// discardPendingAIGPSince drops uncommitted AIGP write receipts appended since
// pendingBefore so a failed item's receipt is discarded while earlier items'
// accepted receipts stay eligible for commit on flush (RFC 7311 Section 3.4.3).
// Caller MUST hold session.writeMu.
func discardPendingAIGPSince(session *Session, pendingBefore int) {
	if pendingBefore < len(session.aigpPending) {
		clear(session.aigpPending[pendingBefore:])
		session.aigpPending = session.aigpPending[:pendingBefore]
	}
}

// flushAcceptedBatchBeforeError flushes bytes and commits AIGP write receipts
// for earlier items in the batch when a later item fails without retiring the
// session (for example, a filter or framing error). Pending AIGP entries added
// by the failed item itself (from pendingBefore onward) are discarded first.
// Without this flush, the deferred commitAIGPWrites(false) would discard the
// receipts of earlier items whose buffered bytes still reach the wire on the
// next flush, preventing RFC 7311 Section 3.4.3 AIGP re-advertisement on a
// later distance change. Caller MUST hold session.writeMu.
func flushAcceptedBatchBeforeError(session *Session, peer *Peer, pendingBefore int) {
	discardPendingAIGPSince(session, pendingBefore)
	if session.writeFailed != nil {
		return
	}
	if !session.writePending && len(session.aigpPending) == 0 {
		return
	}
	if err := session.flushWrites(); err != nil {
		session.forwardCondition.writeFailed.Store(true)
		fwdLogger().Warn("forward batch flush failed",
			"code", codeDoctorBGPPeerCongested,
			"peer", peer.Settings().Address,
			"err", err,
		)
	}
}

// A route admission refusal leaves the stream usable. A writer error that
// retired the stream is also retained by this session's congestion state.
func reportForwardWorkerWriteFailure(session *Session, peer *Peer, originated bool, err error) {
	if originated && isRouteScopedSendError(err) {
		fwdLogger().Warn("originated route refused by the forward worker", "code", codeDoctorBGPRouteNotSent, "peer", peer.Settings().Address, "err", err)
		return
	}
	if session.writeFailed != nil {
		session.forwardCondition.writeFailed.Store(true)
		fwdLogger().Warn("forward batch write failed", "code", codeDoctorBGPPeerCongested, "peer", peer.Settings().Address, "err", err)
		return
	}
	reportForwardWriteRefusal(peer, "write", err)
}

// fwdPool manages per-destination-peer worker goroutines for async UPDATE forwarding.
// Workers are created lazily on first Dispatch and exit after idle timeout.
// Each key has exactly one worker goroutine — FIFO ordering is preserved per key.
//
// Unlike bgp-rs/workerPool (single-goroutine caller), fwdPool supports concurrent
// Dispatch and Stop from different goroutines (RPC workers vs reactor shutdown).
type fwdPool struct {
	mu      sync.RWMutex
	workers map[fwdKey]*fwdWorker
	handler func(key fwdKey, items []fwdItem)
	cfg     fwdPoolConfig
	clock   clock.Clock
	stopped bool

	// stopCh is closed by Stop() to unblock any Dispatch goroutine
	// that is blocked on a full channel send.
	stopCh chan struct{}

	// dispatchWG tracks in-flight Dispatch calls. Stop waits for all
	// Dispatches to exit the select before closing worker channels.
	// This prevents the race between w.ch<-item and close(w.ch).
	dispatchWG sync.WaitGroup

	// count tracks active workers for WorkerCount() without holding mu.
	count atomic.Int32

	// Congestion callbacks — fire on transitions only (not every item).
	// Called from the TryDispatch caller goroutine (onCongested) or the
	// worker goroutine (onResumed). Must not block.
	onCongested func(peerAddr netip.AddrPort) // Called on false->true transition
	onResumed   func(peerAddr netip.AddrPort) // Called on true->false transition

	// overflowMux is the shared mixed-size overflow pool (fwd-auto-sizing).
	// 64K blocks subdivisible to 16 x 4K slices, byte-budgeted.
	overflowMux *MixedBufMux

	// outgoingPools tracks Outgoing Peer Pools for egress modification.
	// Used by buildModifiedPayload when egress filters need to modify the
	// payload for a destination peer (copy-on-modify). 64 pre-allocated
	// buffers at the peer's negotiated message size. Created at peer
	// registration, destroyed on session teardown. Protected by mu.
	outgoingPools map[fwdKey]*peerPool

	// congestion is the two-threshold enforcement controller (Phase 5).
	// Nil when congestion control is not configured.
	congestion *congestionController

	// Per-source-peer dispatch counters for AC-16 overflow ratio.
	// Key: source peer address. Updated atomically in ForwardUpdate path.
	srcStatsMu sync.Mutex
	srcStats   map[netip.Addr]*fwdSourceStats
}

// requeueForwardHold returns pre-admitted live work to the existing overflow.
// Ordinary writes MUST hold writeMu, which also guards policy hold admission.
// A bound writer can call this after its final writer observed the hold under
// that lock and wrote nothing. The next attempt rechecks the original target.
// Moved items transfer ownership, so safeBatchHandle MUST see empty originals.
func (fp *fwdPool) requeueForwardHold(key fwdKey, items []fwdItem) {
	first := -1
	for i := range items {
		if items[i].peer != nil && !items[i].initialUpdate {
			first = i
			break
		}
	}
	if first < 0 {
		return
	}
	// Exclude direct channel admission and Stop from the transfer.
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if fp.stopped {
		return
	}
	worker := fp.workers[key]
	if worker == nil {
		return
	}

	held := make([]fwdItem, 0, len(items)-first)
	var fromChannel int64
	for i := first; i < len(items); i++ {
		if items[i].peer != nil && items[i].initialUpdate {
			continue
		}
		if items[i].channelCounted {
			ownOverflowBodies(&items[i])
			fromChannel++
		}
		held = append(held, items[i])
		held[len(held)-1].channelCounted = false
	}

	worker.overflowMu.Lock()
	defer worker.overflowMu.Unlock()
	// Earlier pre-admitted batches stay ahead across overlapping holds.
	// Initial replay can pass the parked live prefix independently.
	at := worker.policyParkedEnd()
	worker.overflow = slices.Insert(worker.overflow, at, held...)
	worker.livePrefix = min(worker.livePrefix, at)
	worker.policyParked += len(held)
	pending := worker.overflowPending.Load() + fromChannel
	worker.overflowPending.Store(max(pending, int64(len(worker.overflow))))
	for i := range held {
		if peer := held[i].peer; peer != nil {
			peer.fwdOverflowPending.Store(worker.overflowPending)
		}
	}
	// Publish overflow debt and its reader's handle before clearing channel
	// debt. Writers sample channel before overflow, the reverse direction.
	for i := first; i < len(items); i++ {
		if items[i].peer != nil && items[i].initialUpdate {
			continue
		}
		items[i].uncountOnChannel()
		items[i] = fwdItem{}
	}
}

// refuseClosedForwardDestination accounts for discarded forwards before
// safeBatchHandle releases their bytes. Recovery owns its own failure and
// the ending session drops the admission's owed set (adjRIBOut.dropOwed).
func refuseClosedForwardDestination(items []fwdItem) {
	for i := range items {
		if recovery := items[i].recovery; recovery != nil {
			recovery.err = errRecoveryDestinationClosed
			continue
		}
		items[i].recordUndeliveredForward()
	}
}

// failRecoveryWrites propagates a batch's hard failure even after partial
// output. The failed write retires the session, whose table reset drops every
// owed key. Admissions for another session are not this writer's output.
func failRecoveryWrites(items []fwdItem, session *Session, err error) {
	for i := range items {
		if recovery := items[i].recovery; recovery != nil && recovery.session == session {
			recovery.err = err
		}
	}
}

// peerPoolSize is the number of buffers in each per-peer pool.
// Matches the proven per-worker channel capacity for micro-burst absorption.
const peerPoolSize = 64

// peerPool is a pre-allocated buffer pool used as an Outgoing Peer Pool.
// Created at session establishment with the negotiated message size
// (4K standard, 64K for RFC 8654 Extended Message).
//
// Buffers are acquired by buildModifiedPayload when egress filters need
// to modify the payload for this destination peer (copy-on-modify).
// When exhausted, modification falls back to sync.Pool.
//
// Pre-allocates one contiguous backing array at init, sliced into
// peerPoolSize buffers. Mutex-protected index stack for O(1) Get/Return.
// GC scans one pointer (backing slice) instead of 64 (one per buffer).
// Same type for all peers -- buffer size is set at initialization.
//
// Indices are stored as idx+1 (1-based) so that the zero value of
// fwdItem.peerBufIdx means "no buffer" without requiring explicit -1
// initialization.
type peerPool struct {
	mu      sync.Mutex
	backing []byte              // single contiguous allocation
	free    [peerPoolSize]uint8 // stack of free buffer indices (1-based); free[:top] are available
	top     int                 // number of free buffers (0 = exhausted)
	lent    [peerPoolSize]bool  // true = buffer is out on loan (double-return guard)
	bufSize int                 // negotiated buffer size (message.MaxMsgLen or message.ExtMsgLen)
}

// newPeerPool creates a per-peer pool with the given buffer size.
// Pre-allocates peerPoolSize buffers of bufSize bytes in one allocation.
// RFC 8654: Extended Message peers use 64K buffers, standard peers use 4K.
func newPeerPool(bufSize int) *peerPool {
	pp := &peerPool{
		backing: make([]byte, peerPoolSize*bufSize),
		top:     peerPoolSize,
		bufSize: bufSize,
	}
	for i := range peerPoolSize {
		pp.free[i] = uint8(i + 1) // 1-based
	}
	return pp
}

// Get returns a buffer and its 1-based index from the pool (non-blocking).
// Returns (nil, 0) if the pool is exhausted.
// Caller MUST call Return(idx) exactly once after processing.
func (pp *peerPool) Get() ([]byte, int) {
	pp.mu.Lock()
	if pp.top == 0 {
		pp.mu.Unlock()
		return nil, 0
	}
	pp.top--
	idx := int(pp.free[pp.top]) // 1-based
	pp.lent[idx-1] = true       // mark as out on loan
	off := (idx - 1) * pp.bufSize
	pp.mu.Unlock()
	return pp.backing[off : off+pp.bufSize], idx
}

// Return puts a buffer back into the pool by its 1-based index.
// Caller MUST NOT use the buffer after returning it.
func (pp *peerPool) Return(idx int) {
	pp.mu.Lock()
	if idx < 1 || idx > peerPoolSize {
		pp.mu.Unlock()
		reportEngineDefect("peer buffer index",
			"Ze could not return an outgoing peer buffer because its index is outside the pool.")
		fwdLogger().Error("peer pool return: index out of range", "code", diagnostic.CodeDoctorInternalDefect, "idx", idx)
		return
	}
	if !pp.lent[idx-1] {
		pp.mu.Unlock()
		reportEngineDefect("peer buffer double return",
			"Ze tried to release the same outgoing peer buffer twice. The pool ignored the second return.")
		fwdLogger().Error("peer pool double return", "code", diagnostic.CodeDoctorInternalDefect, "idx", idx)
		return
	}
	if memguard.Enabled {
		// A forwarded body that still borrows the slot reads poison in debug, not
		// the next edit's bytes. Contract A; docs/architecture/memory/lifetime-contracts.md.
		off := (idx - 1) * pp.bufSize
		memguard.Poison(pp.backing[off : off+pp.bufSize])
	}
	pp.lent[idx-1] = false
	pp.free[pp.top] = uint8(idx)
	pp.top++
	pp.mu.Unlock()
}

// available returns the number of free buffers.
func (pp *peerPool) available() int {
	pp.mu.Lock()
	n := pp.top
	pp.mu.Unlock()
	return n
}

// size returns the pool capacity.
func (pp *peerPool) size() int {
	return peerPoolSize
}

// fwdPoolConfig holds configuration for a fwdPool.
type fwdPoolConfig struct {
	chanSize    int
	idleTimeout time.Duration
	batchLimit  int // 0 = unlimited; >0 = max items per drain-batch (AC-24)
}

// fwdWorker is a single long-lived goroutine processing items for one destination peer.
type fwdWorker struct {
	ch        chan fwdItem
	done      chan struct{} // closed when goroutine exits
	pending   atomic.Int32  // items about to be sent (between mu.Unlock and channel send)
	batchBuf  []fwdItem     // reusable drain buffer — owned by runWorker goroutine
	addrLabel string        // cached key.peerAddr.Addr().String(), computed once at creation

	// Overflow buffer for non-blocking dispatch (TryDispatch fallback).
	// Protected by overflowMu. Items are moved to the channel by the worker
	// goroutine after processing each batch.
	overflowMu sync.Mutex
	overflow   []fwdItem
	// Counts writer-parked live items at the front, ignoring replay items.
	// Protected by overflowMu, retained until those items leave the queue.
	policyParked int

	// overflowPending counts items dispatched to overflow whose bytes have NOT
	// yet been written to the destination. That is wider than len(w.overflow)
	// on purpose: it also covers the items a drain has snapshotted out of the
	// slice, the items sitting in w.ch, and the batch fwdBatchHandler is
	// writing right now. While nonzero, TryDispatch refuses new items and the
	// route-server rail refuses its direct write, so both route the newer item
	// through dispatchOverflow behind the pending ones.
	//
	// Every narrower count leaves an inversion window. len(w.overflow) alone
	// misses the drain snapshot. Decrementing as each item enters w.ch misses
	// the gap between that enqueue and the worker taking session.writeMu, and
	// a direct write that wins that race overtakes the very items an ordering
	// hold has just released.
	//
	// Mutated only under overflowMu: dispatchOverflow adds one per appended
	// item, and the worker re-derives the count from len(w.overflow) once a
	// batch completes with an empty channel (runWorker), which is the first
	// moment every item that left the slice is provably written.
	//
	// It is a POINTER because the destination peer holds the same counter
	// (Peer.fwdOverflowPending): the route-server rail reads it there with two
	// atomic loads instead of taking fp.mu.RLock and hashing a fwdKey per
	// destination per UPDATE. A handle into this struct would work equally well
	// for the read and would pin the whole worker after its goroutine exits,
	// batchBuf included -- up to batchLimit fwdItems per peer that ever
	// overflowed. Eight bytes on their own pin eight bytes. newWorker is the
	// only place a fwdWorker is built, and it allocates this.
	overflowPending *atomic.Int64

	// Live bound overflow has the same budget as the bounded channel. It counts the
	// carriers whose callers wait behind older overflow, and those of the
	// announcements that only their stage may write (relay_bound_handover.go).
	// Initial replay has a separate slot so held live work cannot block it.
	boundOverflowLive    atomic.Int64
	boundOverflowInitial atomic.Bool

	// congested tracks whether this worker's channel is full.
	// Set on TryDispatch failure, cleared when channel drains below low-water.
	// Transitions fire pool-level onCongested/onResumed callbacks.
	congested bool

	// instance is the canonical network instance of the destination peer.
	instance string

	// livePrefix counts the plain live changes at the front of overflow (plainLive).
	// While the client is behind its hold, a drain keeps them without a look at each.
	// Every parked change wakes the worker, so a look would cost the whole queue for
	// each of them. It can be too low, never too high. Protected by overflowMu.
	livePrefix int
}

// plainLive reports whether item is a live change of client that owns its memory. The
// ordering hold covers every such item of one client, or none.
func (item *fwdItem) plainLive(client *Peer) bool {
	if item.peer == nil {
		return false
	}
	if item.peer != client {
		return false
	}
	if item.boundWrite != nil {
		return false
	}
	return !item.initialUpdate
}

// extendLivePrefix counts the plain live changes at the front. The caller MUST hold
// overflowMu, and MUST know that the first known items are such changes.
func (w *fwdWorker) extendLivePrefix(known int) {
	for known < len(w.overflow) && w.overflow[known].plainLive(w.overflow[0].peer) {
		known++
	}
	w.livePrefix = known
}

// heldPrefix returns how many items at the front the ordering hold keeps for certain.
// Caller MUST hold overflowMu.
func (w *fwdWorker) heldPrefix() int {
	if w.livePrefix == 0 {
		return 0
	}
	if !w.overflow[0].peer.forwardOrderHold(false) {
		return 0
	}
	return w.livePrefix
}

// policyParkedEnd locates the end of the already parked live prefix. Replay
// items can be prepended by a partial drain and do not contribute to its count.
// Caller MUST hold overflowMu.
func (w *fwdWorker) policyParkedEnd() int {
	left := w.policyParked
	if left == 0 {
		return 0
	}
	for i := range w.overflow {
		if w.overflow[i].peer == nil || !w.overflow[i].initialUpdate {
			left--
			if left == 0 {
				return i + 1
			}
		}
	}
	return len(w.overflow)
}

// fwdSourceStats tracks forwarded vs overflowed counts for one source peer.
// Used to compute the overflow ratio (AC-16).
type fwdSourceStats struct {
	forwarded  atomic.Int64 // successfully dispatched via TryDispatch
	overflowed atomic.Int64 // fell through to dispatchOverflow
	addrLabel  string       // cached addr.String(), computed once at creation
}

// newFwdPool creates a new forward pool with the given handler and configuration.
// Caller MUST call Stop when done to drain workers and release resources.
func newFwdPool(handler func(fwdKey, []fwdItem), cfg fwdPoolConfig) *fwdPool {
	if cfg.chanSize <= 0 {
		cfg.chanSize = 64
	}
	if cfg.idleTimeout <= 0 {
		cfg.idleTimeout = 5 * time.Second
	}
	fp := &fwdPool{
		workers:       make(map[fwdKey]*fwdWorker),
		handler:       handler,
		cfg:           cfg,
		clock:         clock.RealClock{},
		stopCh:        make(chan struct{}),
		srcStats:      make(map[netip.Addr]*fwdSourceStats),
		outgoingPools: make(map[fwdKey]*peerPool),
	}
	return fp
}

// SetClock sets the clock used for worker idle timers.
// Must be called before any Dispatch.
func (fp *fwdPool) SetClock(c clock.Clock) {
	fp.clock = c
}

// setOverflowMux sets the shared overflow MixedBufMux for the pool.
// When set, overflow dispatch acquires buffer handles from this mux.
// Must be called before concurrent use.
func (fp *fwdPool) setOverflowMux(m *MixedBufMux) {
	fp.overflowMux = m
}

// registerOutgoingPool creates an Outgoing Peer Pool for the given destination peer.
// bufSize is the negotiated message size (4K standard, 64K ExtMsg).
// Called at session establishment. Safe for concurrent use.
func (fp *fwdPool) registerOutgoingPool(key fwdKey, bufSize int) {
	fp.mu.Lock()
	fp.outgoingPools[key] = newPeerPool(bufSize)
	fp.mu.Unlock()
}

// unregisterOutgoingPool removes the Outgoing Peer Pool for the given destination peer.
// Called at session teardown. Safe for concurrent use.
func (fp *fwdPool) unregisterOutgoingPool(key fwdKey) {
	fp.mu.Lock()
	delete(fp.outgoingPools, key)
	fp.mu.Unlock()
}

// outgoingPool returns the Outgoing Peer Pool for the given key, or nil.
// Used by ForwardUpdate to pass to buildModifiedPayload for copy-on-modify.
func (fp *fwdPool) outgoingPool(key fwdKey) *peerPool {
	fp.mu.RLock()
	pp := fp.outgoingPools[key]
	fp.mu.RUnlock()
	return pp
}

// releaseItem returns all pool resources held by an fwdItem.
// Handles Outgoing Peer Pool buffers and Global Shared Pool handles.
// Called from safeBatchHandle and Stop cleanup.
func (fp *fwdPool) releaseItem(item *fwdItem) {
	// Groups have one parent and at most two non-nesting children; only the
	// parent has done/channel/recovery ownership. Release all private manifests.
	for i := range item.policyRemovals {
		if p := item.policyRemovals[i].provenance; p != nil {
			p.release()
		}
	}
	clear(item.policyRemovals)
	item.policyRemovals = nil
	if item.provenance != nil {
		item.provenance.release()
		item.provenance = nil
	}
	if recovery := item.recovery; recovery != nil {
		fp.releaseRecoveryItems(recovery)
		if !recovery.settled && recovery.err == nil {
			recovery.err = errRecoveryNotWritten
		}
		close(recovery.done)
		item.recovery = nil
	}
	if item.peerBufIdx > 0 && item.peerPoolRef != nil {
		item.peerPoolRef.Return(item.peerBufIdx)
		item.peerBufIdx = 0
		item.peerPoolRef = nil
	}
	if item.overflowBuf.Buf != nil && fp.overflowMux != nil {
		fp.overflowMux.Return(item.overflowBuf)
		item.overflowBuf = BufHandle{}
	}
}

// releaseRecoveryItems releases a cold operation's staged cache and pool handles
// and gives back its write tokens. Every round ends here: written, refused,
// canceled or stopped.
// The staging producer MUST call this on failure; releaseItem owns it after
// dispatch. Children have no recovery pointer, so completion belongs to the
// enclosing item alone, including cancellation and stopped-pool cleanup.
func (fp *fwdPool) releaseRecoveryItems(recovery *recoveryAdmission) {
	for i := range recovery.items {
		if done := recovery.items[i].done; done != nil {
			done()
		}
		fp.releaseItem(&recovery.items[i])
	}
	recovery.items = nil
	for i := range recovery.tokens {
		recovery.tokens[i].complete()
	}
	recovery.tokens = nil
}

// Dispatch sends a work item to the worker for the given key.
// Creates the worker lazily if it doesn't exist.
// Blocks if the channel is full (backpressure on the caller).
// Returns true if the item was enqueued, false if the pool is stopped.
// Callers must clean up associated state (e.g., cache Release) on false.
// The pool copies *item and keeps no pointer to it: item is a pointer only to
// spare the copy of a 328-byte struct. After true the caller MUST NOT release
// or reuse what *item references, because the queued copy owns it.
func (fp *fwdPool) Dispatch(key fwdKey, item *fwdItem) bool {
	// Fast path: RLock when the worker already exists.
	// pending.Add(1) must happen under RLock so the idle handler (which takes
	// Lock) always sees pending > 0 while a Dispatch is in flight.
	fp.mu.RLock()
	if fp.stopped {
		fp.mu.RUnlock()
		return false
	}

	fp.dispatchWG.Add(1)
	w, ok := fp.workers[key]
	if ok {
		w.pending.Add(1)
	}
	fp.mu.RUnlock()

	if !ok {
		// Slow path: exclusive lock to create worker.
		fp.dispatchWG.Done()
		fp.mu.Lock()
		if fp.stopped {
			fp.mu.Unlock()
			return false
		}
		fp.dispatchWG.Add(1)
		w, ok = fp.workers[key]
		if !ok {
			w = fp.newWorker(key)
		}
		w.pending.Add(1)
		fp.mu.Unlock()
	}

	defer fp.dispatchWG.Done()

	// Blocking send: every cached UPDATE must be forwarded or released
	// (CacheConsumer protocol). Dropping is not acceptable. If the channel
	// is full, this blocks until the worker drains one item. The stopCh
	// escape prevents deadlock during shutdown.
	select {
	case w.ch <- *item:
		w.pending.Add(-1)
	case <-fp.stopCh:
		w.pending.Add(-1)
		return false
	}

	return true
}

// TryDispatch attempts a non-blocking send to the worker for the given key.
// Creates the worker lazily if it doesn't exist.
// Returns true if the item was enqueued, false if the channel is full or pool is stopped.
// On false, the caller should use dispatchOverflow as a fallback, and *item is
// as the caller passed it. The pointer contract is Dispatch's.
//
// If the send fails because the channel is full:
//   - Sets the worker's congested flag (if not already set)
//   - Fires onCongested callback on false->true transition
func (fp *fwdPool) TryDispatch(key fwdKey, item *fwdItem) bool {
	// Fast path: RLock for the common case where the worker already exists.
	// The non-blocking send is performed under RLock to prevent the idle
	// handler (which takes Lock) from deleting the worker between lookup
	// and send. This is safe because the send never blocks.
	fp.mu.RLock()
	if fp.stopped {
		fp.mu.RUnlock()
		return false
	}

	fp.dispatchWG.Add(1)
	w, ok := fp.workers[key]

	if !ok {
		fp.mu.RUnlock()
		// Slow path: worker doesn't exist, need exclusive lock to create.
		fp.dispatchWG.Done()
		fp.mu.Lock()
		if fp.stopped {
			fp.mu.Unlock()
			return false
		}
		fp.dispatchWG.Add(1)
		w, ok = fp.workers[key]
		if !ok {
			w = fp.newWorker(key)
		}
		w.pending.Add(1)
		fp.mu.Unlock()

		// The re-check may have found an existing worker with pending
		// overflow items; refuse so FIFO is preserved (see below).
		if w.overflowPending.Load() > 0 {
			w.pending.Add(-1)
			fp.dispatchWG.Done()
			return false
		}

		item.countOnChannel()
		select {
		case w.ch <- *item:
			w.pending.Add(-1)
			fp.dispatchWG.Done()
			return true
		default:
			item.uncountOnChannel()
			w.pending.Add(-1)
			fp.dispatchWG.Done()
			return false
		}
	}

	// FIFO gate: while overflow items are pending (queued, snapshotted by an
	// in-flight drain, on the channel, or in the batch being written), a direct
	// channel send would let this newer item overtake them. Refuse so the
	// caller routes it through dispatchOverflow behind the pending items. A
	// send behind items already ON the channel would keep FIFO on its own, so
	// this refusal is wider than this rail strictly needs; the count is one
	// condition serving both rails, and the route-server rail's direct write
	// needs every one of those states (Peer.forwardOverflowPending, which reads
	// this same counter through the destination). The congested flag
	// is not touched here: it was already set when the overflow episode began,
	// and clearing is the worker's job once overflow fully drains.
	if w.overflowPending.Load() > 0 {
		fp.mu.RUnlock()
		fp.dispatchWG.Done()
		return false
	}

	// Fast path: non-blocking send under RLock.
	item.countOnChannel()
	select {
	case w.ch <- *item:
		fp.mu.RUnlock()
		fp.dispatchWG.Done()
		return true
	default: // channel full
		item.uncountOnChannel()
		fp.mu.RUnlock()
		fp.dispatchWG.Done()

		w.overflowMu.Lock()
		wasCongested := w.congested
		w.congested = true
		w.overflowMu.Unlock()

		if !wasCongested && fp.onCongested != nil {
			fp.onCongested(key.peerAddr)
		}
		return false
	}
}

// enqueueForward queues item for its destination and never waits. It keeps the
// order of the destination's forwards: behind the overflow and behind the replay
// fence. It answers false only once the pool has stopped. The pointer contract is
// Dispatch's.
func (fp *fwdPool) enqueueForward(key fwdKey, item *fwdItem) bool {
	if !item.peer.forwardOrderHold(item.initialUpdate) {
		if fp.TryDispatch(key, item) {
			return true
		}
	}
	return fp.dispatchOverflow(key, item)
}

// tryDispatchBound keeps a standalone full channel bounded. When ordered
// overflow or a hold already exists, admit live work up to the channel's
// capacity and keep one separate initial replay slot. So the capacity bounds the
// callers that wait for one client, not its changes: what is refused here goes to
// the ordinary overflow (boundForwardStage.handOver).
//
// A parked carrier is one its caller joins, and the caller can be a plugin's
// peer-up handler, which the FSM Established callback waits for. The session
// is told that a writer waits on its gate, so its initial sync, the only thing
// that opens the gate, starts without waiting for that handler to return
// (Session.noteInitialGateWaiter).
func (fp *fwdPool) tryDispatchBound(key fwdKey, item *fwdItem) bool {
	if !item.peer.forwardOrderHold(item.initialUpdate) {
		if fp.TryDispatch(key, item) {
			return true
		}
	}
	if fp.reserveBoundOverflow(key, item) {
		if session := item.boundWrite.session; session != nil {
			session.noteInitialGateWaiter()
		}
		fp.wakeOverflow(key)
		return true
	}

	// The predecessor may have settled or the hold lifted while admission
	// changed lanes. Retry the bounded channel only if the gate now allows it.
	if item.peer.forwardOrderHold(item.initialUpdate) {
		return false
	}
	return fp.TryDispatch(key, item)
}

// reserveBoundOverflow adds one carrier to the existing drain. The carrier
// borrows the stage through its join and holds no queue-owned route buffers.
func (fp *fwdPool) reserveBoundOverflow(key fwdKey, item *fwdItem) bool {
	fp.mu.Lock()
	defer fp.mu.Unlock()
	if fp.stopped {
		return false
	}
	worker := fp.workers[key]
	if worker == nil {
		if !item.peer.forwardOrderHold(item.initialUpdate) {
			return false
		}
		worker = fp.newWorker(key)
	}

	worker.overflowMu.Lock()
	defer worker.overflowMu.Unlock()
	if worker.overflowPending.Load() == 0 {
		if !item.peer.forwardOrderHold(item.initialUpdate) {
			return false
		}
	}
	done := item.done
	if item.initialUpdate {
		if !worker.boundOverflowInitial.CompareAndSwap(false, true) {
			return false
		}
		item.done = func() {
			worker.boundOverflowInitial.Store(false)
			done()
		}
	} else {
		if worker.boundOverflowLive.Load() >= int64(cap(worker.ch)) {
			return false
		}
		worker.boundOverflowLive.Add(1)
		item.done = func() {
			worker.boundOverflowLive.Add(-1)
			done()
		}
	}
	fp.wakeBoundOnCancel(key, item)
	item.peer.fwdOverflowPending.Store(worker.overflowPending)
	worker.overflow = append(worker.overflow, *item)
	worker.overflowPending.Add(1)
	return true
}

// wakeBoundOnCancel keeps a forwarded cancellation joinable while a fence
// remains raised. Its callback borrows neither the carrier nor the stage.
func (fp *fwdPool) wakeBoundOnCancel(key fwdKey, item *fwdItem) {
	stopWake := context.AfterFunc(item.boundWrite.ctx, func() { fp.wakeOverflow(key) })
	done := item.done
	item.done = func() {
		stopWake()
		done()
	}
}

// dispatchOverflow adds an item to the per-worker overflow buffer.
// Creates the worker lazily if it doesn't exist. The worker goroutine
// drains overflow items after each batch from the channel.
//
// The overflow buffer is unbounded. Routes are critical data and must
// never be dropped. Memory growth from a slow peer is preferable to
// silent routing inconsistency.
//
// Returns true if the item was buffered. A stopped pool accounts for the
// refusal, releases the buffers and calls done before returning false.
func (fp *fwdPool) dispatchOverflow(key fwdKey, item *fwdItem) bool {
	// Fast path: RLock when the worker already exists.
	// pending.Add(1) under RLock prevents the idle handler from deleting
	// the worker between lookup and the overflow append below. RLock is
	// released before buffer acquisition (which takes its own RLock).
	fp.mu.RLock()
	if fp.stopped {
		fp.mu.RUnlock()
		fp.refuseOverflow(item)
		return false
	}

	fp.dispatchWG.Add(1)
	w, ok := fp.workers[key]
	if ok {
		w.pending.Add(1)
	}
	fp.mu.RUnlock()

	if !ok {
		// Slow path: exclusive lock to create worker.
		fp.dispatchWG.Done()
		fp.mu.Lock()
		if fp.stopped {
			fp.mu.Unlock()
			fp.refuseOverflow(item)
			return false
		}
		fp.dispatchWG.Add(1)
		w, ok = fp.workers[key]
		if !ok {
			w = fp.newWorker(key)
		}
		w.pending.Add(1)
		fp.mu.Unlock()
	}

	defer fp.dispatchWG.Done()
	defer w.pending.Add(-1)

	// Check buffer denial (AC-2): if the congestion controller says this
	// destination peer is the worst offender, skip pool acquisition. The item
	// still goes to unbounded overflow (routes never dropped), but the denial
	// signal feeds into teardown decisions.
	denied := fp.congestion.shouldDeny(w.addrLabel)

	// Acquire overflow MixedBufMux handle if available and not denied.
	// Skip for sentinel items (peer == nil) — they carry no route data
	// and should not consume pool capacity meant for real updates. The same holds
	// for an item that only names the routes of an ended session (endedPaths).
	if fp.overflowMux != nil && item.peer != nil && item.endedPaths == nil && !denied {
		// Determine buffer size from the destination peer's Outgoing Peer Pool.
		// Default to 4K (standard) if no pool is registered.
		bufSize := message.MaxMsgLen
		fp.mu.RLock()
		if pp := fp.outgoingPools[key]; pp != nil {
			bufSize = pp.bufSize
		}
		fp.mu.RUnlock()

		var h BufHandle
		if bufSize >= message.ExtMsgLen {
			h = fp.overflowMux.get64K()
		} else {
			h = fp.overflowMux.get4K()
		}
		if h.Buf != nil {
			item.overflowBuf = h
		}
		// If h.Buf == nil, pool exhausted. Proceed without — routes never dropped.
		// Layer 3 (read throttling) and Layer 4 (teardown) handle escalation.
	}

	// The item is about to sit in an unbounded queue for as long as this
	// destination stays behind, so it must stop aliasing the source entry's
	// buffers before it gets there (ownOverflowBodies).
	ownOverflowBodies(item)

	w.overflowMu.Lock()

	// Publish the count to the destination BEFORE the count can move. The
	// route-server rail reads it there (Peer.forwardOverflowPending), so a
	// reader that finds no handle is ordered before this store and therefore
	// before the Add below: its answer describes a moment when the item had not
	// arrived, which is the answer a pool lookup gives in the same window.
	// Sentinels carry no peer and no bytes, so they publish nothing.
	if item.peer != nil {
		item.peer.fwdOverflowPending.Store(w.overflowPending)
	}

	// Superseding removes an older equal body and appends the new item at its
	// arrival position. Replacing in place would move a recovery announcement
	// ahead of an intervening withdrawal and leave the destination withdrawn.
	if item.supersedeKey != 0 {
		for i := range w.overflow {
			if w.overflow[i].supersedeKey != item.supersedeKey {
				continue
			}
			if w.overflow[i].authority != item.authority {
				continue
			}
			if w.overflow[i].session != item.session {
				continue
			}
			if w.overflow[i].receivedPeer != item.receivedPeer {
				continue
			}
			if w.overflow[i].receivedGeneration != item.receivedGeneration {
				continue
			}
			if w.overflow[i].sourcePolicyEpoch != item.sourcePolicyEpoch {
				continue
			}
			// Equal collapsed bytes can name different ingress paths.
			if item.provenance != nil {
				continue
			}
			if w.overflow[i].provenance != nil {
				continue
			}
			// Never across the replay fence: an initial-update item passes a
			// held live one, so replacing the live item with it would put the
			// live change ahead of the changes queued after it.
			if w.overflow[i].initialUpdate != item.initialUpdate {
				continue
			}
			// Never across relay kinds: a route that must be sent again would
			// be replaced by one the writer may leave off the wire.
			if w.overflow[i].relay != item.relay {
				continue
			}
			// Verify content match (guard against FNV hash collision).
			if !fwdBodiesEqual(w.overflow[i].rawBodies, item.rawBodies) {
				continue
			}
			old := w.overflow[i]
			if i < w.policyParkedEnd() && !old.initialUpdate {
				w.policyParked--
			}
			copy(w.overflow[i:], w.overflow[i+1:])
			w.overflow[len(w.overflow)-1] = *item
			w.livePrefix = min(w.livePrefix, i)
			fp.releaseItem(&old)
			if old.done != nil {
				old.done()
			}
			w.overflowMu.Unlock()
			return true
		}
	}

	w.overflow = append(w.overflow, *item)
	w.overflowPending.Add(1)

	// Log when overflow grows large (potential slow peer), but never drop.
	// Routes are critical data — dropping causes silent routing inconsistency
	// with no automatic recovery. Memory pressure from a slow peer is
	// preferable to missing routes.
	if n := len(w.overflow); n == 1000 || n == 10000 || n == 100000 {
		fwdLogger().Warn("overflow buffer growing",
			"code", codeDoctorBGPPeerCongested,
			"peer", key.peerAddr,
			"queued", n,
		)
	}
	w.overflowMu.Unlock()

	// Wake an idle worker. The worker only drains overflow after receiving a
	// channel item, and the TryDispatch FIFO gate routes items here even when
	// the channel has room -- so an item appended just after the worker's
	// final drain would otherwise sit in overflow with the worker blocked on
	// an empty channel. A non-blocking nil-peer sentinel closes that wedge:
	// it carries no data (fwdBatchHandler skips nil-peer items) and only
	// triggers the next drain cycle. Safe against Stop: we are inside the
	// dispatchWG window, so the channel cannot close under the send.
	if len(w.ch) == 0 {
		select {
		case w.ch <- fwdItem{}:
		default: // channel gained an item meanwhile -- that item wakes the worker
		}
	}
	return true
}

// refuseOverflow accounts for work refused by the stopped pool while the
// caller's buffers and cache retain still own the materialized routes.
func (fp *fwdPool) refuseOverflow(item *fwdItem) {
	item.recordUndeliveredForward()
	fp.releaseItem(item)
	if item.done != nil {
		item.done()
	}
}

// newWorker creates a new fwdWorker, registers it in the pool, and starts its goroutine.
// Caller must hold fp.mu.
func (fp *fwdPool) newWorker(key fwdKey) *fwdWorker {
	w := &fwdWorker{
		ch:              make(chan fwdItem, fp.cfg.chanSize),
		done:            make(chan struct{}),
		addrLabel:       key.peerAddr.Addr().String(),
		instance:        key.instance,
		overflowPending: new(atomic.Int64),
	}
	fp.workers[key] = w
	fp.count.Add(1)
	go fp.runWorker(key, w)
	return w
}

// Stop closes all workers and waits for them to drain.
// Closes stopCh first to unblock any Dispatch blocked on a full channel,
// then waits for all in-flight Dispatches to exit before closing channels.
// Fires done callbacks for all remaining overflow items to prevent cache leaks.
func (fp *fwdPool) Stop() {
	fp.mu.Lock()
	fp.stopped = true

	// Unblock any Dispatch waiting on a full channel send.
	select {
	case <-fp.stopCh: // Already closed — Stop called twice (idempotent).
	default: // First Stop call — close to unblock pending sends.
		close(fp.stopCh)
	}
	fp.mu.Unlock()

	// Wait for all in-flight Dispatches to exit the select.
	// After this returns, no Dispatch goroutine is touching any w.ch,
	// so it's safe to close channels without racing on send-to-closed.
	fp.dispatchWG.Wait()

	fp.mu.Lock()
	type keyWorker struct {
		key fwdKey
		w   *fwdWorker
	}
	all := make([]keyWorker, 0, len(fp.workers))
	for key, w := range fp.workers {
		all = append(all, keyWorker{key: key, w: w})
		delete(fp.workers, key)
	}
	fp.mu.Unlock()

	// Fire done callbacks and release pool tokens for all overflow items
	// before closing channels. Workers won't process these since we're
	// about to close their channels.
	for _, kw := range all {
		kw.w.overflowMu.Lock()
		for i := range kw.w.overflow {
			if kw.w.overflow[i].done != nil {
				kw.w.overflow[i].done()
			}
			fp.releaseItem(&kw.w.overflow[i])
		}
		kw.w.overflow = nil
		kw.w.policyParked = 0
		kw.w.overflowPending.Store(0)
		kw.w.overflowMu.Unlock()
	}

	for _, kw := range all {
		close(kw.w.ch)
	}
	for _, kw := range all {
		<-kw.w.done
	}
}

// WorkerCount returns the number of active workers.
func (fp *fwdPool) WorkerCount() int {
	return int(fp.count.Load())
}

// outboundSnapshotForKey samples waiting work and allocated per-peer buffer
// bytes for the composite forward-pool key.
func (fp *fwdPool) outboundSnapshotForKey(key fwdKey) (depth int, bufferBytes uint64, queueMeasured bool) {
	fp.mu.RLock()
	worker := fp.workers[key]
	buffers := fp.outgoingPools[key]
	stopped := fp.stopped
	fp.mu.RUnlock()
	if buffers != nil {
		bufferBytes = uint64(len(buffers.backing))
	}
	if stopped {
		return 0, bufferBytes, false
	}
	// refuse-by-default: guards reactorAPIAdapter.Peers -- a live pool without a worker holds zero queued outbound work
	if worker == nil {
		return 0, bufferBytes, true
	}
	worker.overflowMu.Lock()
	depth = len(worker.ch) + len(worker.overflow)
	worker.overflowMu.Unlock()
	return depth, bufferBytes, true
}

// instanceOverflowKey pairs a canonical network instance with a peer IP label
// for per-instance Prometheus overflow depth metrics.
type instanceOverflowKey struct {
	instance string
	peer     string
}

// overflowDepthsByInstance returns a snapshot of per-destination-peer overflow
// depth scoped by network instance.
func (fp *fwdPool) overflowDepthsByInstance() map[instanceOverflowKey]int {
	fp.mu.RLock()
	result := make(map[instanceOverflowKey]int, len(fp.workers))
	for _, w := range fp.workers {
		w.overflowMu.Lock()
		result[instanceOverflowKey{instance: w.instance, peer: w.addrLabel}] += len(w.overflow)
		w.overflowMu.Unlock()
	}
	fp.mu.RUnlock()
	return result
}

// overflowDepths returns a snapshot of per-destination-peer overflow depth.
// Each entry maps peer address string (IP-only, no port) to the number of
// items currently in its overflow buffer. IP-only format matches the key
// format used by weightTracker (peerAddrLabel) and Prometheus labels.
// Called by the metrics update loop; must not block.
func (fp *fwdPool) overflowDepths() map[string]int {
	fp.mu.RLock()
	result := make(map[string]int, len(fp.workers))
	for _, w := range fp.workers {
		w.overflowMu.Lock()
		result[w.addrLabel] += len(w.overflow)
		w.overflowMu.Unlock()
	}
	fp.mu.RUnlock()
	return result
}

// poolUsedRatio returns the fraction of overflow pool capacity in use (0.0 to 1.0).
// Reads from MixedBufMux stats (usedBytes/budgetBytes).
// Returns 0.0 if no overflow mux is configured. Called by the metrics update loop.
func (fp *fwdPool) poolUsedRatio() float64 {
	if fp.overflowMux != nil {
		return fp.overflowMux.usedRatio()
	}
	return 0.0
}

// recordForwarded increments the forwarded counter for a source peer.
// Called from ForwardUpdate when TryDispatch succeeds.
func (fp *fwdPool) recordForwarded(sourcePeer netip.Addr) {
	fp.getSourceStats(sourcePeer).forwarded.Add(1)
}

// recordOverflowed increments the overflowed counter for a source peer.
// Called from ForwardUpdate when dispatchOverflow is used.
func (fp *fwdPool) recordOverflowed(sourcePeer netip.Addr) {
	fp.getSourceStats(sourcePeer).overflowed.Add(1)
}

// getSourceStats returns the stats for a source peer, creating if needed.
func (fp *fwdPool) getSourceStats(sourcePeer netip.Addr) *fwdSourceStats {
	fp.srcStatsMu.Lock()
	s, ok := fp.srcStats[sourcePeer]
	if !ok {
		s = &fwdSourceStats{addrLabel: sourcePeer.String()}
		fp.srcStats[sourcePeer] = s
	}
	fp.srcStatsMu.Unlock()
	return s
}

// sourceOverflowRatios returns per-source-peer overflow ratio: overflowed/(forwarded+overflowed).
// Returns 0.0 for peers with no overflow. Called by the metrics update loop.
// Keys are string-form addresses for display/metrics consumption.
func (fp *fwdPool) sourceOverflowRatios() map[string]float64 {
	fp.srcStatsMu.Lock()
	result := make(map[string]float64, len(fp.srcStats))
	for _, s := range fp.srcStats {
		fwd := s.forwarded.Load()
		ovf := s.overflowed.Load()
		total := fwd + ovf
		if total == 0 {
			result[s.addrLabel] = 0.0
		} else {
			result[s.addrLabel] = float64(ovf) / float64(total)
		}
	}
	fp.srcStatsMu.Unlock()
	return result
}

// removeSourceStats deletes the source stats entry for a peer.
// Called on peer disconnect to prevent unbounded srcStats growth.
func (fp *fwdPool) removeSourceStats(sourcePeer netip.Addr) {
	fp.srcStatsMu.Lock()
	delete(fp.srcStats, sourcePeer)
	fp.srcStatsMu.Unlock()
}

// safeBatchHandle calls the handler with panic recovery, then calls done() for
// every item in the batch. The done callbacks (Release) are guaranteed to run
// even if the handler panics. Without this guarantee, a panicking handler would
// leak cache entries.
//
// The batch is handed to the handler in the order it was queued. It used to be
// partitioned withdrawals-first for convergence, copied from RustBGPd, where
// that is safe because its PendingTx deduplicates by PREFIX so one prefix never
// appears in both groups (docs/architecture/congestion-industry.md). Ze
// deduplicates by BYTES instead -- fwdSupersedeKey hashes the whole body and
// fwdBodiesEqual compares it -- and an announce and a withdraw of one prefix are
// never byte-identical, so the partition inverted exactly that pair and left the
// peer holding a prefix that had been withdrawn. It also bought nothing here:
// fwdBatchHandler writes the whole batch under one writeMu and flushes once, so
// the partition moved bytes inside a single write rather than sending a
// withdrawal any sooner.
func (fp *fwdPool) safeBatchHandle(key fwdKey, items []fwdItem) {
	defer func() {
		for i := range items {
			// The handler has returned, so a channel item's bytes are in the
			// session's write buffer, or the item was discarded. Either way
			// the destination is no longer owed it (Peer.fwdChannelPending).
			items[i].uncountOnChannel()
			if items[i].done != nil {
				items[i].done()
			}
			fp.releaseItem(&items[i])
		}
	}()
	defer func() {
		if r := recover(); r != nil {
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			reportEngineDefect("forward worker",
				"A BGP forwarding worker panicked and stopped processing its work.")
			fwdLogger().Error("forward worker panic",
				"code", diagnostic.CodeDoctorInternalDefect,
				"peer", key.peerAddr,
				"panic", r,
				"stack", string(buf[:n]),
			)
			// Tear down the affected peer session cleanly: the rest of the
			// batch and any interrupted write bytes dropped by
			// discardInterruptedWrite never reached the peer, so leaving the
			// session Established would leave a silent hole in its RIB.
			teardownPeerAfterForwardPanic(items)
		}
	}()
	start := 0
	for i := range items {
		write := items[i].boundWrite
		if write == nil {
			continue
		}
		if start < i {
			fp.handler(key, items[start:i])
		}
		if write.run() {
			fp.handOverCarrier(key, items[i:i+1])
		}
		start = i + 1
	}
	if start < len(items) {
		fp.handler(key, items[start:])
	}
}

// teardownPeerAfterForwardPanic ends the destination peer's current session
// after a recovered panic in safeBatchHandle, sending NOTIFICATION Cease /
// Unspecific and closing the connection as Session.ceaseAfterPanic and
// Peer.endSessionAfterSyncPanic do. No-op when the batch names no live session
// or the panicked session has already been replaced.
//
// It runs inside the recovery of safeBatchHandle, on the worker's goroutine,
// so it MUST NOT panic: a panic here ends the daemon for every peer. The
// panic it follows is often the destination's own socket write, and the
// NOTIFICATION goes to that socket again; ceaseAfterPanic contains that second
// panic, closes the socket and logs it beside the first.
func teardownPeerAfterForwardPanic(items []fwdItem) {
	var (
		peer        *Peer
		itemSession *Session
	)
	for i := range items {
		if items[i].peer != nil {
			peer = items[i].peer
			itemSession = items[i].session
			break
		}
	}
	if peer == nil {
		return
	}
	peer.mu.RLock()
	session := peer.session
	peer.mu.RUnlock()
	if session == nil {
		return
	}
	if itemSession != nil && itemSession != session {
		return
	}
	// Connecting before teardown, matching endSessionAfterSyncPanic: a
	// reconnect racing the close must not collide against Established. The run
	// loop never waits for this worker, so the peer may have left session since
	// it was read above. session has then closed its connection, and nothing is
	// left to end.
	if !peer.setConnectingOf(session) {
		return
	}
	session.ceaseAfterPanic()
}

// drainBatch collects available items from the channel without blocking.
// Returns a batch starting with firstItem, followed by any immediately available items.
// buf is a reusable slice from the caller — reset to [:0] and returned for reuse.
// limit caps the total batch size (0 = unlimited). Remaining items stay in the
// channel for the next drain cycle (AC-24: TX budget).
func drainBatch(buf []fwdItem, firstItem *fwdItem, ch <-chan fwdItem, limit int) []fwdItem {
	buf = append(buf[:0], *firstItem)
	for {
		if limit > 0 && len(buf) >= limit {
			return buf
		}
		select {
		case extra, ok := <-ch:
			if !ok {
				return buf
			}
			buf = append(buf, extra)
		default: // non-blocking: no more items ready
			return buf
		}
	}
}

// fwdSupersedeKey computes an FNV-1a hash of the raw body bytes for route
// superseding (AC-23). Two fwdItems with the same key carry identical wire
// content and can safely supersede each other in the overflow queue.
// Returns 0 if no raw bodies (re-encode path items are not superseded).
func fwdSupersedeKey(rawBodies [][]byte) uint64 {
	if len(rawBodies) == 0 {
		return 0
	}
	h := uint64(fnvOffset64)
	for _, body := range rawBodies {
		for _, b := range body {
			h ^= uint64(b)
			h *= fnvPrime64
		}
	}
	return h
}

// fwdBodiesEqual compares two rawBodies slices for byte-level equality.
// Used as a guard against FNV hash collisions during superseding (finding 6).
// Only called on the rare hash-match path -- negligible performance impact.
func fwdBodiesEqual(a, b [][]byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !bytes.Equal(a[i], b[i]) {
			return false
		}
	}
	return true
}

// runWorker is the long-lived goroutine for one destination peer.
// It reads items from the channel using drain-batch (one blocking receive +
// non-blocking drain of available items), calls the batch handler, and exits
// on idle timeout or channel close (Stop).
//
// After processing each batch from the channel, the worker drains overflow
// items (added by dispatchOverflow) into the channel or processes them directly.
// Checks congestion state: clears congested flag when channel occupancy drops
// below low-water mark (25% of channel capacity).
func (fp *fwdPool) runWorker(key fwdKey, w *fwdWorker) {
	defer func() {
		fp.count.Add(-1)
		close(w.done)
	}()

	idle := fp.clock.NewTimer(fp.cfg.idleTimeout)
	defer idle.Stop()

	lowWater := fp.cfg.chanSize / 4 // 25% of channel capacity

	for {
		select {
		case item, ok := <-w.ch:
			if !ok {
				// Channel closed (Stop) — exit.
				return
			}
			if !idle.Stop() {
				fwdDrainTimer(idle)
			}
			w.batchBuf = drainBatch(w.batchBuf, &item, w.ch, fp.cfg.batchLimit)
			fp.safeBatchHandle(key, w.batchBuf)

			// Check congestion teardown after each batch (AC-4).
			// This is cheap (atomic reads + map lookup) and only fires when
			// the pool is critically full and this peer is the worst offender.
			fp.congestion.checkTeardown(key.peerAddr)

			// Drain overflow items into the channel after processing.
			fp.drainOverflow(key, w)

			// Check congestion: clear if channel dropped below low-water mark.
			// Single lock acquisition to atomically decide whether to fire onResumed.
			// overflowPending must also be zero: a nonzero count means older
			// items are still queued behind overflow (possibly in a drain
			// snapshot) and the episode is not over.
			if len(w.ch) <= lowWater {
				var fireResumed bool
				w.overflowMu.Lock()
				// An empty channel here is the first moment every item that
				// ever left w.overflow is provably WRITTEN: the batch above is
				// done, and this goroutine is the only one that takes from
				// w.ch. So what the destination is still owed is exactly what
				// is still queued. Re-deriving the count here, rather than
				// decrementing it as each item entered the channel, is what
				// closes the enqueue-to-writeMu window against the route-server
				// rail's direct write (Peer.forwardOverflowPending).
				if len(w.ch) == 0 {
					w.overflowPending.Store(int64(len(w.overflow)))
				}
				if w.congested && len(w.overflow) == 0 && w.overflowPending.Load() == 0 {
					w.congested = false
					fireResumed = true
				}
				w.overflowMu.Unlock()

				if fireResumed && fp.onResumed != nil {
					fp.onResumed(key.peerAddr)
				}
			}

			idle.Reset(fp.cfg.idleTimeout)

		case <-idle.C():
			// Idle timeout — remove self from pool and exit.
			// Check channel AND pending counter under lock: Dispatch increments
			// pending under RLock before sending, so Lock here blocks until any
			// in-flight RLock releases. If pending > 0, a send is in flight.
			fp.mu.Lock()
			if len(w.ch) > 0 || w.pending.Load() > 0 {
				fp.mu.Unlock()
				idle.Reset(fp.cfg.idleTimeout)
				continue
			}
			// Also check overflow — don't idle-exit with pending overflow items.
			w.overflowMu.Lock()
			hasOverflow := len(w.overflow) > 0 || w.overflowPending.Load() > 0
			w.overflowMu.Unlock()
			if hasOverflow {
				fp.mu.Unlock()
				idle.Reset(fp.cfg.idleTimeout)
				continue
			}
			// Only delete if this worker is still the registered one.
			if fp.workers[key] == w {
				delete(fp.workers, key)
			}
			fp.mu.Unlock()
			return
		}
	}
}

// drainOverflow moves items from the overflow buffer into the channel.
// Called by the worker goroutine after each batch.
//
// FIFO invariant: items that cannot fit in the channel are pushed back to
// the FRONT of w.overflow so the next drainOverflow cycle (after the worker
// has drained a batch from the channel) picks them up in their original
// order. Running leftover items directly via safeBatchHandle would violate
// FIFO, because items already in the channel -- sitting behind the
// Barrier sentinel, for example -- would still be unread when the "direct"
// batch completes. That broke TestFwdPool_Barrier_WithOverflow: Barrier's
// sentinel fell through to the direct path, its done() fired, and Barrier
// returned while real items were still in the channel.
//
// Only the pool-stopped path still runs the remaining items directly:
// Stop() is about to close w.ch, so no further worker iterations will run.
// Preserving FIFO there is moot because the items are about to be drained
// as part of shutdown anyway.
//
// Track with dispatchWG so Stop() waits for us before closing w.ch.
// Must check stopped under mu before Add(1) -- if Stop() already called
// Wait(), adding to a zero-counter WaitGroup is a race.
func (fp *fwdPool) drainOverflow(key fwdKey, w *fwdWorker) {
	w.overflowMu.Lock()
	if len(w.overflow) == 0 {
		w.overflowMu.Unlock()
		return
	}

	// Ordering hold: the destination is inside its initial route sync, or its
	// replay fence is up, so the dispatch gates parked these items here to sit
	// BEHIND its initial routing update (reactor_api_forward.go, forward_rs.go).
	// Draining a held item now would put a forwarded withdraw on the wire ahead
	// of the announce of the same prefix that update still carries, and leave
	// the peer holding a route that was withdrawn. The item stays until the
	// hold lifts and the peer wakes this worker (Peer.wakeForwardOverflow).
	// Items the hold does not cover go out now, ahead of the held ones.
	items := takeOverflowReleased(w)
	w.handOverKept()
	w.overflowMu.Unlock()
	if len(items) == 0 {
		return
	}

	fp.mu.RLock()
	if fp.stopped {
		fp.mu.RUnlock()
		fp.safeBatchHandle(key, items)
		// Written, so the destination is owed only what arrived in w.overflow
		// while the batch ran. Same re-derivation runWorker makes, for the same
		// reason: the count may not drop before the bytes are out.
		w.overflowMu.Lock()
		w.overflowPending.Store(int64(len(w.overflow)))
		w.overflowMu.Unlock()
		return
	}
	fp.dispatchWG.Add(1)
	fp.mu.RUnlock()
	defer fp.dispatchWG.Done()

	for i := range items {
		// Honor a pending Stop without enqueueing further items. Remaining
		// items are pushed back to the overflow queue so Stop() picks them
		// up in its final drain loop.
		select {
		case <-fp.stopCh:
			fp.requeueOverflow(w, items[i:])
			return
		default: // not stopping -- fall through to the enqueue attempt below
		}
		select {
		case w.ch <- items[i]:
			// Enqueued successfully -- the worker loop will process it in FIFO
			// order. The item stays counted in overflowPending until it has
			// been WRITTEN: it is on the channel, not on the wire, and the
			// route-server rail would overtake it here with a direct write.
			// runWorker re-derives the count once a batch completes with an
			// empty channel.
		default: // channel full -- push remaining back to overflow to preserve FIFO
			// Running them directly here would break FIFO relative to the
			// items already in the channel. The next drainOverflow cycle
			// (after the worker drains a batch) picks them up in order.
			fp.requeueOverflow(w, items[i:])
			return
		}
	}
}

// takeOverflowReleased removes from w.overflow, and returns, the items its
// destination's ordering hold does not cover, and leaves the held ones there in
// their order. Caller MUST hold w.overflowMu.
//
// The predicate is Peer.forwardOrderHold, the same one the two dispatch gates
// park on (peer.go). Gate and hold must be one condition: a gate wider than its
// hold parks items nothing will release, and a hold wider than its gate releases
// items the gate never parked. fwdKey IS the destination, so every real item in
// one worker's overflow names the same peer.
//
// The hold is per item because the replay fence holds live changes and passes
// the initial update. A released item overtakes a held one, and that is the
// point: the initial update goes out first, and the live changes follow it in
// the order they arrived. Within one kind, order is kept, also when the hold ends
// during the scan: every item that can wait stays behind a held one that MUST be
// written before it. The wake that follows the end of the hold releases both.
//
// A sentinel (barrier done-callback, wake-up) carries a nil peer. Once an item
// is held, every later sentinel is held too, so a flush barrier still answers
// only after everything queued before it is written. The one exception is the
// sentinel of settlePeerForKey, which asks only for what can be written now. A worker holding nothing
// but sentinels holds nothing back.
//
// forwardOrderHold reads atomics and takes no peer lock. Keep it that way: a
// predicate that took p.mu here would put p.mu under w.overflowMu, and the
// peer's own goroutine takes them the other way round.
func takeOverflowReleased(w *fwdWorker) []fwdItem {
	items := w.overflow
	parkedEnd := w.policyParkedEnd()
	// The hold keeps the live changes at the front, and an earlier drain looked at
	// them. This one looks only at what came after.
	prefix := w.heldPrefix()
	first := prefix
	var released []fwdItem
	if prefix == 0 {
		first = firstOverflowHeld(items)
		if first < 0 {
			// The common case, with no hold: the whole queue, no copy.
			w.overflow = nil
			w.policyParked, w.livePrefix = 0, 0
			return items
		}
		released = append(released, items[:first]...)
	}
	kept := items[:prefix]
	keptParked := min(prefix, parkedEnd)
	keptInitial := false
	for i := first; i < len(items); i++ {
		keep := overflowItemHeld(&items[i])
		if !keep && len(kept) > 0 {
			keep = overflowItemFollows(&items[i], keptInitial)
		}
		if keep {
			keptInitial = keptInitial || items[i].peer != nil && items[i].initialUpdate
			if i < parkedEnd && (items[i].peer == nil || !items[i].initialUpdate) {
				keptParked++
			}
			kept = append(kept, items[i])
			continue
		}
		released = append(released, items[i])
	}
	clear(items[len(kept):])
	w.overflow = kept
	w.policyParked = keptParked
	w.extendLivePrefix(prefix)
	return released
}

// firstOverflowHeld returns the index of the first item the ordering hold
// covers, or -1 when it covers none.
func firstOverflowHeld(items []fwdItem) int {
	for i := range items {
		if overflowItemHeld(&items[i]) {
			return i
		}
	}
	return -1
}

// overflowItemFollows reports whether item MUST stay behind an earlier one that the
// scan kept, whatever the hold reads now. The initial update passes live changes;
// nothing passes a kept item of the initial update, and a sentinel passes nothing but
// for one that waits only for what the worker can write (settlePeerForKey).
func overflowItemFollows(item *fwdItem, keptInitial bool) bool {
	if item.peer == nil {
		return !item.passesHeld
	}
	if !overflowItemCanWait(item) {
		return false
	}
	return keptInitial || !item.initialUpdate
}

// overflowItemHeld reports whether the ordering hold covers one parked item now, or
// the item waits for the outcome of a change of its source's import policy.
func overflowItemHeld(item *fwdItem) bool {
	if !overflowItemCanWait(item) {
		return false
	}
	if item.peer.forwardOrderHold(item.initialUpdate) {
		return true
	}
	return item.awaitsSourcePolicy()
}

// overflowItemCanWait reports whether a raised ordering hold covers one parked
// item. A sentinel names no peer, so no hold covers it on its own account.
func overflowItemCanWait(item *fwdItem) bool {
	if item.peer == nil {
		return false
	}
	if write := item.boundWrite; write != nil {
		if write.ctx.Err() != nil {
			// The caller must be answered while the hold remains raised. A change
			// that outlives the call keeps its place (handOverKept).
			return write.canHandOver()
		}
		if write.session == nil {
			return false
		}
		if item.peer.establishedSession.Load() != write.session {
			return false // The predecessor cannot wait on its successor's gate.
		}
		if write.session.initialReplay.Load() != write.owner.destinationSession {
			return false
		}
	}
	return true
}

// wakeOverflow nudges the worker for key so it re-evaluates the ordering hold in
// drainOverflow. Called when a destination's initial route sync ends
// (Peer.wakeForwardOverflow): the worker drains overflow only after a channel
// item, and a held worker has an empty channel by construction, so without this
// the parked items wait for the next forward to that peer.
//
// Same non-blocking nil-peer sentinel dispatchOverflow uses for the same reason.
// A full channel needs no wake: the worker has items to process and reaches
// drainOverflow on its own.
func (fp *fwdPool) wakeOverflow(key fwdKey) {
	fp.mu.RLock()
	if fp.stopped {
		fp.mu.RUnlock()
		return
	}
	// Inside the dispatchWG window the channel cannot close under the send:
	// Stop() sets stopped under the write lock, then waits.
	fp.dispatchWG.Add(1)
	w, ok := fp.workers[key]
	fp.mu.RUnlock()
	defer fp.dispatchWG.Done()

	if !ok || len(w.ch) > 0 {
		return
	}
	select {
	case w.ch <- fwdItem{}:
	default: // channel gained an item meanwhile -- that item wakes the worker
	}
}

// requeueOverflow prepends items to the front of w.overflow so they are
// picked up in their original FIFO order on the next drainOverflow cycle.
// Any items concurrently appended to w.overflow by dispatchOverflow (after
// this drain cycle took its snapshot) are kept in their relative order
// after the re-queued items.
func (fp *fwdPool) requeueOverflow(w *fwdWorker, leftover []fwdItem) {
	w.overflowMu.Lock()
	w.livePrefix = 0
	if len(w.overflow) == 0 {
		w.overflow = leftover
	} else {
		merged := make([]fwdItem, 0, len(leftover)+len(w.overflow))
		merged = append(merged, leftover...)
		merged = append(merged, w.overflow...)
		w.overflow = merged
	}
	w.overflowMu.Unlock()
}

// fwdDrainTimer drains a stopped timer's channel to prevent stale fires.
func fwdDrainTimer(t clock.Timer) {
	select {
	case <-t.C():
	default: // Timer already drained or hadn't fired — safe to skip.
	}
}
