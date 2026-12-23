// Design: docs/architecture/core-design.md — initial route sending on BGP session establishment
// Overview: peer.go — Peer struct and FSM state machine
// RFC: standards/rfc/short/rfc4724.md — End-of-RIB marker: sent once the initial routing update completes

package reactor

import (
	"context"
	"net/netip"
	"runtime"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/diagnostic"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/report"
)

// spawnInitialSync starts session's initial sync, the one per-session lifecycle
// goroutine that runs sendInitialRoutes, through the session's start latch. It is
// the only place that goroutine is spawned. A second start of the same session,
// or a start after the session ended, spawns nothing (claimInitialSyncStart).
// The runOnce session-end defer joins the goroutine (Session.endInitialSync).
// Safe for concurrent use.
func (p *Peer) spawnInitialSync(session *Session) {
	// RFC 4724 Section 4
	if !session.claimInitialSyncStart() {
		peerLogger().Debug("initial sync not started: this session's sync already ran or the session ended",
			"peer", p.settings.Address)
		return
	}
	go p.runInitialSync(session) // goroutine-lifecycle: per-session lifecycle, not per-event
}

// runInitialSync is the body of session's initial-sync goroutine: the sync, then
// the completion signal the session-end join waits on. MUST only run on the
// goroutine spawnInitialSync started.
func (p *Peer) runInitialSync(session *Session) {
	// Registered first so it runs last, after sendInitialRoutes' own panic
	// recovery: the join MUST see the signal only once nothing of the sync is left.
	defer close(session.initialSyncDone)
	p.sendInitialRoutes(session)
}

// sendInitialRoutes runs session's initial routing update: the static routes
// configured for this peer (routes with identical attributes are grouped into a
// single UPDATE message), the default routes, the queued operations, the plugin
// routes and the End-of-RIB per family. Every write goes to session, the one it
// serves, never to whatever session the peer holds by then; and every fact it
// clears is session's own (Session.sendingInitialRoutes,
// Session.initialSyncEOROwed). In production it runs on the goroutine
// spawnInitialSync started, so at most once per session.
//
// A panic anywhere in the sync is recovered here and ends session
// (endSessionAfterSyncPanic): the initial update stopped at an unknown point,
// so the peer holds no table it can trust, and the operations still queued are
// owed to the next session, whose sync drains them.
func (p *Peer) sendInitialRoutes(session *Session) {
	// Registered first so it runs last: every phase below defers the release
	// of the lock it takes (staticMu, the session write hold, p.mu), and those
	// deferred releases run during the unwind, before this recovery.
	defer func() {
		if r := recover(); r != nil {
			buf := make([]byte, 4096)
			n := runtime.Stack(buf, false)
			reportEngineDefect("initial route delivery",
				"Initial BGP route delivery to a peer stopped because the sender panicked.")
			peerLogger().Error("sendInitialRoutes panic recovered",
				"code", diagnostic.CodeDoctorInternalDefect,
				"peer", p.settings.Address,
				"panic", r,
				"stack", string(buf[:n]),
			)
			p.endSessionAfterSyncPanic(session)
		}
	}()
	addr := p.settings.Address.String()
	peerLogger().Debug("sendInitialRoutes ENTER", "peer", addr)

	// enterEstablished closes the session's gate (1) before it publishes
	// PeerStateEstablished, so shouldQueue() is already true when the FSM
	// callback notifies plugins. Here it moves from 1 to 2 to say the goroutine
	// is running. A gate that is not 1 was opened by an abandoned sync of this
	// same session, which owes nothing more: don't run.
	if !session.sendingInitialRoutes.CompareAndSwap(1, 2) {
		peerLogger().Debug("sendInitialRoutes skipped", "peer", addr, "flag", session.sendingInitialRoutes.Load())
		return
	}
	// The gate is opened inside the mutex after the opQueue drain loop
	// completes, NOT via defer. This ensures shouldQueue() sees a consistent
	// state: either the gate is closed (routes will be queued and drained by
	// us), or it is open and the queue is empty (routes can be sent directly).

	// The FSM callback starts this goroutine before it notifies the plugins,
	// and the sync waits here for that notification to return, so a route a
	// plugin writes from its peer-up handler still precedes Ze's own table. It
	// goes ahead of the notification only when a writer the engine joins is
	// parked behind this session's gate: that handler cannot return before the
	// gate below opens (Session.awaitInitialSyncStart).
	//
	// A session that ends during the wait ends this sync here, as it ends the
	// one waiting on the peer-up barrier below.
	start := session.awaitInitialSyncStart()
	if start == initialSyncStartSessionEnded {
		peerLogger().Debug("initial sync abandoned: the session ended before the peer-up notification returned", "peer", addr)
		session.sendingInitialRoutes.Store(0)
		session.initialSyncEOROwed.Store(false)
		p.wakeForwardOverflow()
		return
	}

	peerLogger().Debug("sendInitialRoutes started", "peer", addr)

	// Get negotiated capabilities for family checks. p.negotiated is this
	// session's while the sync runs: the next session cannot store its own
	// before the session-end defer joined this goroutine, and that defer clears
	// it to nil first, which this read refuses.
	nc := p.negotiated.Load()
	if nc == nil {
		peerLogger().Debug("sendInitialRoutes aborted (no negotiated caps)", "peer", addr)
		session.sendingInitialRoutes.Store(0) // Open the gate so shouldQueue() returns false
		session.initialSyncEOROwed.Store(false)
		p.wakeForwardOverflow()
		return
	}

	// RFC 8669 Section 8: "The propagation to other ASes MUST be explicitly
	// configured." One answer for this whole send, because it is a property of
	// the session rather than of a route (Peer.prefixSIDAllowed,
	// forward_prefix_sid.go).
	prefixSIDAllowed := p.prefixSIDAllowed()

	// Calculate max message size for this peer
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))

	// The set, the frames it produces and the record of what reached the wire are
	// decided in ONE critical section under p.staticMu, because a config reload
	// delivers the DIFFERENCE between two sets on this same connection
	// (deliverStaticRouteDelta, peer_static_wire.go). Without the lock the two
	// writers interleave, and a withdrawal can precede the announcement it takes
	// back. The record names session, the connection these frames are written on.
	func() {
		p.staticMu.Lock()
		// The static phase MUST release its hold before default routes or the
		// peer-up barrier, including panic unwinding through a route writer.
		defer p.staticMu.Unlock()

		routes := p.staticRoutes()
		peerLogger().Debug("sendInitialRoutes sending static routes", "peer", addr, "count", len(routes))

		// Configured static routes carry send-scoped configStatic provenance so
		// the RIB retains them for refresh while skipping peer-up replay (config
		// re-sends them on every reconnection).
		sent, sentNH := p.sendStaticRoutesWithNextHops(session, routes, p.settings.GroupUpdates, maxMsgSize, prefixSIDAllowed)
		p.staticWire = staticWireSet{session: session, routes: sent, nextHops: sentNH}
		p.configuredRecipeEpoch.Add(1)
	}()

	// Send default routes for families with default-originate enabled.
	// RFC 4271: default route is 0.0.0.0/0 (IPv4) or ::/0 (IPv6).
	// Each default-originate send carries send-scoped configStatic provenance.
	if len(p.settings.DefaultOriginate) > 0 {
		p.sendDefaultOriginateRoutes(session, nc)
	}

	// Hold the End-of-RIB until every plugin that registers this peer on the
	// peer-up event has processed it, so "End-of-RIB sent" means "this peer is
	// a live forward target" -- what a peer waiting on the marker before it
	// sends reads it to mean. It is free in the common case (nothing expected,
	// or plugins that already acknowledged on the FSM callback goroutine before
	// this goroutine passed its start wait above). Bounded; on timeout it
	// releases and says so.
	//
	// A session that ends during the wait ends this sync here. Its connection
	// is gone, so nothing more of its initial update can reach the wire, and the
	// session-end defer is waiting to join this goroutine (Session.endInitialSync).
	// Its facts are cleared as the other abandon paths clear them; the queued
	// operations stay queued for the next session, which drains them itself.
	//
	// A sync that started while the peer-up notification was still running
	// reads the barrier later, before its End-of-RIB phase
	// (awaitPeerUpDeliveryForMarker). An acknowledgement is a delivery result,
	// and the delivery is behind a handler that waits on the gate this sync has
	// not opened yet, so the barrier could only time out here.
	if start == initialSyncStartDelivered {
		if p.waitPeerUpBarrier(session) == peerUpBarrierSessionEnded {
			peerLogger().Debug("initial sync abandoned: the session ended in the peer-up barrier wait", "peer", addr)
			session.sendingInitialRoutes.Store(0)
			session.initialSyncEOROwed.Store(false)
			p.wakeForwardOverflow()
			return
		}
	}

	// No wait for the processes that push routes is taken anywhere in this
	// sync: the End-of-RIB follows ze's own table (see the comment above the
	// End-of-RIB phase below). The marker is still owed after the queueing gate
	// opens, which is why Session.initialSyncEOROwed (session.go) is a separate
	// fact from the gate.

	// Process operation queue in order (maintains announce/withdraw/teardown ordering).
	// Stop at first teardown - remaining items stay for next session.
	//
	// CONCURRENCY NOTE: Uses index-based loop (not range) so that items appended
	// by concurrent QueueAnnounce, queueAnnounceBatch and queueWithdrawBatch calls during unlocked sends are
	// picked up by the next iteration's len(p.opQueue) check. This, combined with
	// shouldQueue() in the announce/withdraw paths, ensures strict insertion order:
	// routes arriving while this loop runs are queued (not sent directly) and
	// processed here in FIFO order.
	var teardown peerOp
	hasTeardown := false

	// Pre-compute max message size for size checking in PeerOpAnnounce
	opMaxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))

	p.mu.Lock()
	queueLocked := true
	// The drain MUST release only the lock it owns. Sends run unlocked, so an
	// unconditional deferred Unlock would panic again when a writer panics.
	defer func() {
		if queueLocked {
			p.mu.Unlock()
		}
	}()
	queueLen := len(p.opQueue)
	processed := 0
	connError := false
	for processed < len(p.opQueue) && !connError {
		op := p.opQueue[processed]
		switch op.Type {
		case PeerOpTeardown:
			processed++
			// A teardown that names a session ends that session only: a
			// restart decided for an earlier session is dropped here rather
			// than ending this one. A nil TeardownSession is peer-level.
			if op.TeardownSession != nil && op.TeardownSession != session {
				routesLogger().Debug("dropping a teardown of an earlier session", "peer", addr)
				continue
			}
			teardown = op
			hasTeardown = true

		case PeerOpAnnounce:
			// Whoever took the route back marked it under p.mu, which this drain still
			// holds (Peer.retireQueuedAcceptedLocked, Peer.retireQueuedVersions).
			if op.Retired {
				logRetiredDropped(addr, &op)
				processed++
				continue
			}
			// Send route, splitting if needed, on this sync's own session.
			fam := op.Route.NLRI().Family()
			nextHop := op.Route.NextHop()
			nextHopSelf := false
			if fam.NeedsNextHop() {
				var err error
				nextHop, nextHopSelf, err = p.resolveQueuedNextHop(session, op, fam)
				if err != nil {
					refused, entries := p.refusedQueuedRunLocked(processed, p.addPathFor(fam), addr)
					p.recordRefusal(routeNextHopFailed, len(refused), refusalDetail{fix: staticNextHopFix})
					routesLogger().Warn("queued next-hop resolution failed", "code", codeDoctorBGPRouteNotSent, "peer", addr, "routes", len(refused), "error", err)
					p.mu.Unlock()
					queueLocked = false
					owner := fwdItem{peer: p, session: session, originated: true, legacyOriginFallback: op.LegacyOriginFallback, directOrigin: op.DirectOrigin, slots: op.Slots}
					p.settleQueuedRefusal(session, fam, refused, &owner, currentMsgID())
					p.mu.Lock()
					queueLocked = true
					processed += entries
					continue
				}
			}
			addPath := p.addPathFor(fam)
			attrHandle := getBuildBuf()
			nlriHandle := getBuildBuf()
			// The build reads p.settings directly: this is inside a p.mu.Lock section, so it is
			// already synchronized with the resolveDynamicPeerSettings write. Using the
			// p.IsIBGP() accessor here would deadlock (RLock while holding Lock).
			// The unit is this route and the ones its command queued with it, framed
			// as the direct write would have framed them (queuedAnnounceRunLocked).
			unit := p.buildQueuedAnnounceLocked(attrHandle.Buf, nlriHandle.Buf, processed, nextHop, addPath, addr)
			p.mu.Unlock()
			queueLocked = false
			owner := fwdItem{peer: p, session: session, originated: true, nextHopSelf: nextHopSelf, allowASSet: op.AllowASSet, legacyOriginFallback: op.LegacyOriginFallback, directOrigin: op.DirectOrigin, slots: op.Slots}
			sendErr := p.sendQueuedUnit(session, fam, processed, unit, opMaxMsgSize, addPath, op.Replay, &owner)
			if sendErr != nil {
				// Charged and named: only the routes the failed send did not write.
				// The split is re-run with p.mu not held, while unit.update still
				// holds the build buffers; the queue is read under it.
				sentOctets, sentKnown := queuedSendSentOctets(unit.update, sendErr, opMaxMsgSize, addPath, fam, announceChunkNLRIBytes)
				putBuildBuf(attrHandle)
				putBuildBuf(nlriHandle)
				p.mu.Lock()
				queueLocked = true
				unsent, first := p.queuedUnitUnsentLocked(processed, unit, sentOctets, sentKnown, addPath)
				p.recordOriginRefusal(sendErr, unsent, routeWriteFailed)
				routesLogger().Debug("send error for queued route", "peer", addr, "nlri", first, "routes", unsent, "error", sendErr)
				processed += unit.entries
				// Split errors: skip the unit. Connection errors: stop processing.
				if !isRouteScopedSendError(sendErr) {
					connError = true
				}
				continue
			}
			putBuildBuf(attrHandle)
			putBuildBuf(nlriHandle)
			p.mu.Lock()
			queueLocked = true
			processed += unit.entries
			continue

		case PeerOpWithdraw:
			// The run is this withdrawal and the ones its command queued with
			// it, framed as the direct write would have framed them
			// (queuedWithdrawalRunLocked, sendQueuedWithdrawalRun).
			attrHandle := getBuildBuf()
			nlriHandle := getBuildBuf()
			runLen := p.queuedWithdrawalRunLocked(processed, p.addPathFor(op.Withdrawal.batch.Family), len(nlriHandle.Buf))
			p.mu.Unlock()
			queueLocked = false
			run := p.sendQueuedWithdrawalRun(session, &op, runLen, attrHandle.Buf, nlriHandle.Buf, opMaxMsgSize)
			putBuildBuf(attrHandle)
			putBuildBuf(nlriHandle)
			if run.err != nil {
				p.recordOriginRefusal(run.err, run.unsent, routeWriteFailed)
				routesLogger().Debug("send error for withdrawal", "peer", addr, "nlri", run.first, "routes", run.unsent, "error", run.err)
				p.mu.Lock()
				queueLocked = true
				processed += run.entries
				if !isRouteScopedSendError(run.err) {
					connError = true
				}
				continue
			}
			p.mu.Lock()
			queueLocked = true
			processed += run.entries
			continue

		case PeerOpRefreshMarker:
			// RFC 7313 Section 4: the BoRR or EoRR leaves in its place among
			// the refresh's routes (sendRefreshMarker, peer_send.go).
			processed++
			if op.MarkerSession != session {
				routesLogger().Debug("dropping a route refresh marker of an earlier session", "peer", addr)
				continue
			}
			p.mu.Unlock()
			queueLocked = false
			sendErr := p.sendQueuedRefreshMarker(op.Marker, session)
			p.mu.Lock()
			queueLocked = true
			// refuse-by-default: guards Peer.sendQueuedRefreshMarker -- connError stops the drain and session teardown reports the connection loss
			if sendErr != nil {
				routesLogger().Debug("send error for a queued route refresh marker", "peer", addr, "error", sendErr)
				connError = true
			}
			continue
		default:
			panic("BUG: invalid queued peer operation")
		}

		// If we get here, it was a teardown - break out of loop
		break
	}
	// Remove processed items but keep the session's gate closed: this
	// goroutine still owns the wire until it has written the family-specific
	// routes below, so a concurrent plugin command must still be queued rather
	// than overtake them.
	drainedBelowCap := false
	if processed > 0 {
		p.opQueue = p.opQueue[processed:]
		drainedBelowCap = len(p.opQueue) < p.opQueueMax
	}
	p.mu.Unlock()
	queueLocked = false
	if drainedBelowCap {
		p.clearOpQueueFullIfWarned()
	}

	if queueLen > 0 {
		routesLogger().Debug("processed queue ops", "peer", addr, "processed", processed, "remaining", len(p.opQueue), "teardown", hasTeardown)
	}

	// If teardown was in queue, send EOR first, then execute teardown.
	if hasTeardown {
		p.runQueuedTeardown(session, addr, teardown)
		return // Don't send family-specific routes after teardown
	}

	// Hold the session write lock across the family-specific routes, and again
	// across the EOR. The route-server plugin, when present, sends EOR via
	// AnnounceEOR -> peer.SendUpdate in a separate goroutine. Without holding
	// writeMu, the RS EOR can interleave between config routes and EOR markers.
	//
	// TWO holds rather than one, because the plugin barrier sits between them
	// and a plugin cannot push its routes through a lock this goroutine is
	// holding while it waits for that plugin. A replay's End-of-RIB is shut out
	// across both holds AND the gap by the session's initialSyncEOROwed rather
	// than by the lock; a requested one waits in the peer's forward queue,
	// which the queueing gate holds (reactor_api_forward.go, announceEOR).
	//
	// holdWrites takes s.writeMu (session_write.go) and arms no write budget:
	// sendUpdateHeld arms one for each message, so a hold that outlasts the
	// budget in total is not cut while the peer reads. While it is held both
	// egress rails are shut out, but by opposite mechanisms, and this comment
	// had them backwards: the RS FAST PATH is the TryLock and gives up
	// (forward_rs.go tryDirectWriteNoFlush, falling back to the pool), while the
	// per-peer FORWARD POOL worker takes a plain blocking Lock (forward_pool.go
	// fwdBatchHandler) and waits. The asymmetry is deliberate -- the fast path
	// runs on the SOURCE peer's read goroutine, where blocking would stall
	// forwarding to every other destination, so it must never wait.
	//
	// Keep the held window short for the same reason writeMu also gates
	// KEEPALIVE (session_write.go writeMessage): a long hold delays this peer's
	// keepalives and risks its hold timer.
	//
	// Route methods use sendHeld (passed as a callback) to write without
	// re-acquiring writeMu. Both holds are on this sync's own session.
	func() {
		session.holdWrites()
		// This phase MUST release its hold before the queue drain, including
		// panic unwinding to sendInitialRoutes' recovery boundary.
		defer session.releaseWrites()

		// Send family-specific routes (config-originated).
		session.heldOrigin = originSlotPlugin
		defer func() { session.heldOrigin = originSlotOther }()
		p.sendPluginRoutesVia(session, session.sendUpdateHeld)
	}()

	// Replay standing direct-origin routes after the main opQueue drain and
	// plugin routes, and before drainAndCloseQueueGate opens the queueing gate
	// and before End-of-RIB (Design item 4, A-8). Written directly through the
	// session writer with ReplayNone so bgp-rib records the row with the new
	// session (A-10).
	p.replayDirectOriginsForSession(session, nc)

	// Everything this goroutine owns is on the wire, so the queueing gate closes
	// here rather than after the marker. Drain under the lock until the queue is
	// empty and only then clear the flag: an op appended between the last drain
	// and the clear would otherwise sit in a queue nothing will drain, because
	// this goroutine is the only drainer.
	if p.drainAndCloseQueueGate(session, addr, opMaxMsgSize) {
		return // A queued teardown ended the session: no End-of-RIB phase.
	}

	// When the peer-up notification is still waiting behind the gate we just
	// opened, wake the forward overflow before waiting for that notification so
	// parked writers can complete; otherwise wake it after the End-of-RIB phase
	// below so forwarded UPDATEs do not race the initial-sync markers for writeMu.
	if start == initialSyncStartGateWaiter {
		p.wakeForwardOverflow()
	}

	// The marker follows ze's OWN table and waits for nobody, because a process
	// that creates routes stands where a peer stands (owner ruling,
	// 2026-09-18). Ze never holds its own End-of-RIB for a peer's, so it does
	// not hold it for a process's either, and the routes such a process pushes
	// are ordinary updates when they arrive, exactly as a peer's are.
	//
	// This SUPERSEDES the 2026-08-30 ruling for the marker's TIMING. That one
	// placed a plugin-injected route inside the initial update, and this
	// function waited up to two seconds for every binding MayPushRoutes
	// reported true for. The wait was a window rather than a barrier: the queue
	// gate closes and the forwarding rail reopens ABOVE it, while the marker is
	// still owed, so a route forwarded from another peer could already reach
	// the wire ahead of the marker that claims to end the initial table. Which
	// side of the marker a process's routes landed on then depended on whether
	// that process answered inside the timeout.
	//
	// RFC 4724 Section 4.1 owes the marker "once it completes the initial
	// routing update", and under this ruling that update is ze's own table.
	// Only the SENT marker moves: a peer's marker still purges stale routes on
	// receipt (plugins/gr/gr.go, handleEOREvent), which this does not touch.
	//
	// The session's initialSyncEOROwed still keeps a replay's marker from
	// standing in for this one, and still keeps `request quiesce` from
	// reporting the peer settled while the marker is owed (peer.go,
	// pendingSync). A marker a process or the operator asks for is written
	// whatever this flag says, after the operations this sync drained: when it
	// claimed the family first, it is the family's marker and this phase skips
	// the family (reactor_api_forward.go, announceEOR).

	// A sync that went ahead of the peer-up notification holds its marker until
	// that notification has returned: the replay its handler joined was parked
	// behind the gate this sync opened above, and it is on the wire when the
	// handler returns. RFC 4724 Section 2.
	if start == initialSyncStartGateWaiter {
		if !p.awaitPeerUpDeliveryForMarker(session) {
			peerLogger().Debug("initial sync abandoned: the session ended before the peer-up notification returned", "peer", addr)
			session.initialSyncEOROwed.Store(false)
			return
		}
	}

	func() {
		session.holdWrites()
		// This separate phase MUST release its own hold on return or panic;
		// it MUST NOT cover the queue drain or forwarding wake above.
		defer session.releaseWrites()
		sendFn := session.sendUpdateHeld

		// `behavior { manual-eor true }` withholds the AUTOMATIC marker, because
		// something else decides when this peer's RIB is complete: an API client
		// that originates every route wants the marker after its last announce, not
		// after a sync that carried none of them.
		//
		// It withholds the SEND and nothing else: this phase still releases its
		// write hold, and the caller clears the session's owed marker below. A
		// replay's marker is withheld from this peer too, and a marker a process
		// or the operator asks for is always written, during this sync included
		// (reactor_api_forward.go, announceEOR). api-manual-eor pins those
		// obligations.
		sendEOR := !p.settings.ManualEOR
		if !sendEOR {
			routesLogger().Debug("end-of-rib withheld: behavior manual-eor is set",
				"peer", addr, "phase", "initial-sync")
		}

		// Send EOR for ALL negotiated families per RFC 4724 Section 4.
		// RFC 4724: "including the case when there is no update to send"
		// Families() returns families in deterministic order (sorted by AFI, then SAFI).
		//
		// sendFn is session.sendUpdateHeld here (writeMu already held): it writes the
		// UPDATE AND flushes bufWriter before returning (session_write.go
		// sendUpdateHeld), so a nil error means the frame left for the socket, not
		// that it was queued behind the hold. A non-nil error means it did NOT --
		// sendUpdateHeld returns ErrInvalidState without writing anything once the FSM
		// has left Established, and the session can go down at any point before this
		// call. Counting such an attempt would publish an end-of-RIB
		// the peer never receives, exactly the barrier the compiled functional
		// observers wait on.
		for _, fam := range sendEORFamilies(sendEOR, nc.Families()) {
			// Claim BEFORE sending. A route server announcing EoR when its replay
			// finishes reaches the same wire through AnnounceReplayEOR, and Ze
			// sends one automatic End-of-RIB per family per session (the claim
			// protocol, Peer.claimInitialSyncEOR). A requested marker that claimed
			// the family first is that marker, queued or already written.
			if !p.claimInitialSyncEOR(fam) {
				routesLogger().Debug("end-of-rib already claimed for this session, skipping",
					"peer", addr, "family", fam, "phase", "initial-sync")
				continue
			}
			if err := sendFn(message.BuildEOR(fam)); err != nil {
				// Hand the claim back: nothing reached the wire, so the other
				// producer must still be allowed to deliver the marker.
				p.releaseInitialSyncEOR(fam)
				routesLogger().Warn("end-of-rib send failed",
					"code", codeDoctorBGPSessionDropped,
					"peer", addr, "family", fam, "phase", "initial-sync", "error", err)
				break
			}
			p.noteMarkerReadiness(session)
			p.incrEORSent()
			routesLogger().Debug("sent EOR", "peer", addr, "family", fam)
		}
	}()

	// The marker is on the wire, or its send failed and said so. Either way this
	// session owes no other one, so pendingSync settles and AnnounceEOR stops
	// deferring to this producer (peer.go, reactor_api_forward.go).
	session.initialSyncEOROwed.Store(false)
	if start != initialSyncStartGateWaiter {
		p.wakeForwardOverflow()
	}
}

// replayDirectOriginsForSession sends all standing direct-origin routes held
// for this peer on session during sendInitialRoutes (after main opQueue drain
// and plugin routes, before drainAndCloseQueueGate and End-of-RIB). Writes go
// directly through the session writer without consulting shouldQueue() and
// carry ReplayNone so bgp-rib records the row on the new session.
func (p *Peer) replayDirectOriginsForSession(session *Session, nc *NegotiatedCapabilities) {
	if p.reactor == nil {
		return
	}
	entries := p.reactor.directOrigins.snapshotPeer(p, family.Family{})
	if len(entries) == 0 {
		return
	}
	if _, _, err := p.sendDirectOriginEntries(context.Background(), session, nc, entries, false, bgptypes.ReplayNone); err != nil {
		routesLogger().Warn("direct origin session-up replay finished with error",
			"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "error", err)
	}
}

// logRetiredDropped records that a drain dropped a retired announcement: an
// accepted original that its own withdrawal retired, or a participant's route that
// was taken back while the queue was full. It is the designed outcome, not a
// failure: whoever retired it answers for the route, so the line is a debug trace
// and no operator report.
func logRetiredDropped(addr string, op *peerOp) {
	routesLogger().Debug("queued announcement dropped: its route was taken back before the drain wrote it",
		"peer", addr, "nlri", op.Route.NLRI(), "admission", op.Admission)
}

// drainAndCloseQueueGate writes every operation the opQueue still holds, then
// closes the queueing gate, both under one p.mu hold.
//
// The two MUST settle together, because sendInitialRoutes is the only drainer.
// Clearing the flag first would let QueueAnnounce append behind the last pass
// and park that route for the life of the session; draining first and clearing
// after an unlock would leave the same hole in a smaller window. The loop
// re-reads len(p.opQueue) each pass for the reason the main drain does: a send
// runs unlocked, so a concurrent QueueAnnounce can append while it runs.
//
// A teardown for the current session, or a peer-level one, stops the drain as
// it stops the main one: runQueuedTeardown sends the End-of-RIB, tears the
// session down and opens the gate, and drainAndCloseQueueGate reports true so
// the caller sends nothing more. A peer-level teardown that finds session gone
// (queuedTeardownEnds) is instead requeued for the next session, which it
// ends. A teardown queues here whenever it is asked for during one of this
// drain's unlocked sends.
//
// Every write goes to session, the sync's own, and the gate it opens is
// session's. Called with p.mu NOT held. addr and opMaxMsgSize are the caller's,
// so the peer address is formatted once per sync rather than once per operation.
func (p *Peer) drainAndCloseQueueGate(session *Session, addr string, opMaxMsgSize int) (tornDown bool) {
	p.mu.Lock()
	queueLocked := true
	// As in the first drain, unwind MUST unlock p.mu only while this drainer
	// owns it, never during the unlocked send intervals.
	defer func() {
		if queueLocked {
			p.mu.Unlock()
		}
	}()
	finalProcessed := 0
	for finalProcessed < len(p.opQueue) {
		op := p.opQueue[finalProcessed]
		switch op.Type {
		case PeerOpAnnounce:
			// Marked under the p.mu this drain holds, as in the main drain.
			if op.Retired {
				logRetiredDropped(addr, &op)
				finalProcessed++
				continue
			}
			fam := op.Route.NLRI().Family()
			nextHop := op.Route.NextHop()
			nextHopSelf := false
			if fam.NeedsNextHop() {
				var err error
				nextHop, nextHopSelf, err = p.resolveQueuedNextHop(session, op, fam)
				if err != nil {
					refused, entries := p.refusedQueuedRunLocked(finalProcessed, p.addPathFor(fam), addr)
					p.recordRefusal(routeNextHopFailed, len(refused), refusalDetail{fix: staticNextHopFix})
					routesLogger().Warn("queued next-hop resolution failed", "code", codeDoctorBGPRouteNotSent, "peer", addr, "routes", len(refused), "error", err)
					p.mu.Unlock()
					queueLocked = false
					owner := fwdItem{peer: p, session: session, originated: true, legacyOriginFallback: op.LegacyOriginFallback, directOrigin: op.DirectOrigin, slots: op.Slots}
					p.settleQueuedRefusal(session, fam, refused, &owner, currentMsgID())
					p.mu.Lock()
					queueLocked = true
					finalProcessed += entries
					continue
				}
			}
			addPath := p.addPathFor(fam)
			attrHandle := getBuildBuf()
			nlriHandle := getBuildBuf()
			// The build reads p.settings directly: this is inside a p.mu.Lock section, so it is
			// already synchronized with the resolveDynamicPeerSettings write. Using the
			// p.IsIBGP() accessor here would deadlock (RLock while holding Lock).
			// The unit is framed as in the main drain (queuedAnnounceRunLocked).
			unit := p.buildQueuedAnnounceLocked(attrHandle.Buf, nlriHandle.Buf, finalProcessed, nextHop, addPath, addr)
			p.mu.Unlock()
			queueLocked = false
			owner := fwdItem{peer: p, session: session, originated: true, nextHopSelf: nextHopSelf, allowASSet: op.AllowASSet, legacyOriginFallback: op.LegacyOriginFallback, directOrigin: op.DirectOrigin, slots: op.Slots}
			sendErr := p.sendQueuedUnit(session, fam, finalProcessed, unit, opMaxMsgSize, addPath, op.Replay, &owner)
			if sendErr != nil {
				// Charged and named: only the routes the failed send did not write.
				// The split is re-run with p.mu not held, while unit.update still
				// holds the build buffers; the queue is read under it.
				sentOctets, sentKnown := queuedSendSentOctets(unit.update, sendErr, opMaxMsgSize, addPath, fam, announceChunkNLRIBytes)
				putBuildBuf(attrHandle)
				putBuildBuf(nlriHandle)
				p.mu.Lock()
				queueLocked = true
				unsent, first := p.queuedUnitUnsentLocked(finalProcessed, unit, sentOctets, sentKnown, addPath)
				p.mu.Unlock()
				queueLocked = false
				p.recordOriginRefusal(sendErr, unsent, routeWriteFailed)
				if isRouteScopedSendError(sendErr) {
					// warnRouteNotSent raises a report, so p.mu is not held here.
					p.warnRouteNotSent(addr, first.String(), "queued route not sent", sendErr)
				} else {
					// The session teardown reports the connection loss; this line
					// names what of the unit it cost.
					routesLogger().Debug("send error for a queued route", "peer", addr, "nlri", first.String(), "routes", unsent, "error", sendErr)
				}
				p.mu.Lock()
				queueLocked = true
				finalProcessed += unit.entries
				// Every remaining operation is attempted, a connection error
				// included, so this is the one drain that does not sort the two
				// kinds of send error apart (isRouteScopedSendError,
				// peer_send.go). The gate below closes on an EMPTY queue and this
				// goroutine is the only drainer, so an operation left behind is
				// one nothing will ever drain. The main drain loop stops on a
				// connection error instead, because the session still owns the
				// wire there.
				continue
			}
			putBuildBuf(attrHandle)
			putBuildBuf(nlriHandle)
			p.mu.Lock()
			queueLocked = true
			finalProcessed += unit.entries

		case PeerOpWithdraw:
			// The run is framed as in the main drain (queuedWithdrawalRunLocked).
			attrHandle := getBuildBuf()
			nlriHandle := getBuildBuf()
			runLen := p.queuedWithdrawalRunLocked(finalProcessed, p.addPathFor(op.Withdrawal.batch.Family), len(nlriHandle.Buf))
			p.mu.Unlock()
			queueLocked = false
			run := p.sendQueuedWithdrawalRun(session, &op, runLen, attrHandle.Buf, nlriHandle.Buf, opMaxMsgSize)
			putBuildBuf(attrHandle)
			putBuildBuf(nlriHandle)
			if run.err != nil {
				p.recordOriginRefusal(run.err, run.unsent, routeWriteFailed)
				if isRouteScopedSendError(run.err) {
					p.warnRouteNotSent(addr, run.first.String(), "queued withdrawal not sent", run.err)
				} else {
					routesLogger().Debug("send error for a queued withdrawal", "peer", addr, "nlri", run.first.String(), "routes", run.unsent, "error", run.err)
				}
				p.mu.Lock()
				queueLocked = true
				finalProcessed += run.entries
				// Attempted to the end, for the reason the announce case above
				// states.
				continue
			}
			p.mu.Lock()
			queueLocked = true
			finalProcessed += run.entries

		case PeerOpRefreshMarker:
			// RFC 7313 Section 4: in its place among the refresh's routes, as in
			// the main drain.
			finalProcessed++
			if op.MarkerSession != session {
				routesLogger().Debug("dropping a route refresh marker of an earlier session", "peer", addr)
				continue
			}
			p.mu.Unlock()
			queueLocked = false
			sendErr := p.sendQueuedRefreshMarker(op.Marker, session)
			p.mu.Lock()
			queueLocked = true
			// refuse-by-default: guards Peer.sendQueuedRefreshMarker -- the gate must finish draining and close while session teardown reports the connection loss
			if sendErr != nil {
				// Attempted to the end, for the reason the announce case states.
				routesLogger().Debug("send error for a queued route refresh marker", "peer", addr, "error", sendErr)
			}

		case PeerOpTeardown:
			finalProcessed++
			// A teardown of an earlier session is dropped, as in the main drain.
			if op.TeardownSession != nil && op.TeardownSession != session {
				routesLogger().Debug("dropping a teardown of an earlier session", "peer", addr)
				continue
			}
			// Take what this pass consumed, the teardown included, off the
			// queue before handing it on: runQueuedTeardown can leave the rest
			// queued for the next session, and an operation already sent or
			// dropped here must not be drained again there.
			p.opQueue = p.opQueue[finalProcessed:]
			drainedBelowCap := len(p.opQueue) < p.opQueueMax
			p.mu.Unlock()
			queueLocked = false
			if drainedBelowCap {
				p.clearOpQueueFullIfWarned()
			}
			p.runQueuedTeardown(session, addr, op)
			return true
		default:
			panic("BUG: invalid queued peer operation")
		}
	}
	drainedBelowCap := false
	if finalProcessed > 0 {
		p.opQueue = p.opQueue[finalProcessed:]
		drainedBelowCap = len(p.opQueue) < p.opQueueMax
		routesLogger().Debug("drained queued ops before the end-of-rib", "peer", addr, "count", finalProcessed)
	}
	session.sendingInitialRoutes.Store(0)
	p.mu.Unlock()
	queueLocked = false
	if drainedBelowCap {
		p.clearOpQueueFullIfWarned()
	}
	return false
}

// runQueuedTeardown carries out a teardown an opQueue drain took off the queue:
// End-of-RIB for every negotiated family, then the Cease NOTIFICATION, then the
// queue is cleared and the queueing gate opened. Both drains call it, so a
// teardown queued during either one ends the session the same way.
//
// session is the sync's own, and the markers and the NOTIFICATION go to it and
// to nothing else. The drain checked op's target when it dequeued it, but
// session can end before the End-of-RIB sends and while they run. The teardown
// therefore checks session before the End-of-RIB (RFC 4724 Section 2) and again
// before the NOTIFICATION (queuedTeardownEnds). When session has gone nothing
// is sent or torn down.
//
// A peer-level teardown (nil target) that finds session gone ends the next
// session, as teardownOf promises: it goes back to the head of the queue, ahead
// of the routes queued behind it, and the queue is not cleared now. The next
// session's drain reaches the teardown first, so this function then ends that
// session and clears the whole queue: the routes behind it are dropped one
// session later, never sent.
//
// Called with p.mu NOT held.
func (p *Peer) runQueuedTeardown(session *Session, addr string, op peerOp) {
	// Checked before the End-of-RIB, so a session that has gone, or that op
	// does not name, is not sent markers.
	if !p.queuedTeardownEnds(session, addr, op, false) {
		return
	}
	// EOR must be sent BEFORE NOTIFICATION per RFC 4724 Section 4.
	//
	// eorSent counts frames that reached the socket, never attempts: a failed
	// send leaves the counter alone so `eor-sent` stays usable as the
	// "end-of-RIB is on the wire" barrier (peer_stats.go incrEORSent). One
	// error here is session-level (ErrNotConnected / ErrInvalidState / a write
	// error), so the remaining families would fail identically -- stop, the
	// same way the queue drain stops on a connection error.
	if nc := p.negotiated.Load(); nc != nil {
		for _, fam := range nc.Families() {
			if err := session.SendUpdate(message.BuildEOR(fam)); err != nil {
				routesLogger().Warn("end-of-rib send failed",
					"code", codeDoctorBGPSessionDropped,
					"peer", addr, "family", fam, "phase", "teardown", "error", err)
				break
			}
			p.noteMarkerReadiness(session)
			p.incrEORSent()
			routesLogger().Debug("sent EOR (before teardown)", "peer", addr, "family", fam)
		}
	}

	routesLogger().Debug("executing queued teardown", "peer", addr, "notify-code", op.Notice.code, "subcode", op.Notice.subcode)
	// Checked again: the session can end while the End-of-RIB sends run
	// unlocked.
	if !p.queuedTeardownEnds(session, addr, op, true) {
		return
	}
	// Set state to Connecting BEFORE Teardown to avoid race condition:
	// Teardown closes TCP, peer immediately reconnects, but if peer.State()
	// still shows Established, the new connection is rejected by collision check.
	// The FSM callback will also set this, but may fire too late.
	p.setState(PeerStateConnecting)
	// refuse-by-default: guards sessionTeardown -- queued teardown still clears sync state and wakes overflow even if the NOTIFICATION write fails on a closed socket
	if err := sessionTeardown(session, op.Notice, op.Automatic); err != nil {
		routesLogger().Debug("teardown error", "peer", addr, "error", err)
	}
	p.mu.Lock()
	// Clear both facts under mutex for teardown path too: the markers sent
	// above are the only ones this session gets.
	session.sendingInitialRoutes.Store(0)
	session.initialSyncEOROwed.Store(false)
	p.mu.Unlock()
	p.wakeForwardOverflow()
}

// endSessionAfterSyncPanic ends session after sendInitialRoutes recovered a
// panic, and leaves the opQueue as it is: those operations are still owed, and
// the next session's sync drains them (the opQueue drain in sendInitialRoutes,
// then drainAndCloseQueueGate). An operation the interrupted drain had already
// sent is sent again then, which is harmless for an announce or a withdraw.
//
// It is the direct teardown runQueuedTeardown makes, as an automatic stop, and
// never Peer.Teardown or teardownOf: while the sync is in flight those queue
// the teardown, into the very queue nothing is left to drain. Unlike
// runQueuedTeardown it sends no End-of-RIB before the NOTIFICATION, because
// the initial update did not complete, so no marker would be true. A session
// that has already ended, or is no longer the peer's, is not torn down again
// (syncSessionGoneLocked).
//
// The NOTIFICATION follows only what the socket took before the panic. A panic
// inside a socket write left that write's octets staged, and the unwind's
// release of the write path dropped them before any other writer could flush
// them (releaseWrites, discardInterruptedWrite), so the interrupted UPDATE or
// End-of-RIB never reaches the peer ahead of the Cease.
//
// The queueing gate and the owed marker are cleared last, once the peer has
// left Established: a route that arrives after the gate opens then joins the
// queue for the next session instead of going to the session being ended
// (queueGateClosedLocked). The forwarded UPDATEs parked behind the sync are
// woken, as when a sync completes.
//
// MUST be called with p.mu NOT held, from the recovery of sendInitialRoutes,
// once the unwind released every lock the sync took.
func (p *Peer) endSessionAfterSyncPanic(session *Session) {
	p.mu.RLock()
	gone := p.syncSessionGoneLocked(session)
	p.mu.RUnlock()
	if !gone {
		// Connecting before the close, for the reason runQueuedTeardown gives:
		// a reconnect that finds the peer still Established is refused as a
		// collision.
		p.setState(PeerStateConnecting)
		// A recovered panic is a Ze defect, so the session ends with a Cease,
		// as Session.ceaseAfterPanic ends it after a read-loop panic.
		// RFC 4486 Section 3 defines no Cease subcode for an internal failure, so:
		// RFC 4271 Section 4.5: "If no appropriate Error Subcode is defined, then a
		// zero (Unspecific) value is used for the Error Subcode field."
		//
		// The teardown runs inside the recovery of sendInitialRoutes, where a
		// second panic ends the daemon, and its NOTIFICATION goes through the
		// write path that may be the one that panicked. So it is the teardown
		// with a boundary around each socket step (Session.teardownAfterPanic),
		// which is otherwise the automatic stop sessionTeardown makes.
		session.teardownAfterPanic(ceaseNotice(message.NotifyCeaseUnspecific, ""))
	}
	p.mu.Lock()
	session.sendingInitialRoutes.Store(0)
	session.initialSyncEOROwed.Store(false)
	p.mu.Unlock()
	p.wakeForwardOverflow()
}

// keepTeardownForNextSessionLocked puts a peer-level teardown that found its
// sync's session gone back at the head of the opQueue, so the next session's
// initial sync carries it out before the routes queued behind it, which that
// teardown then clears unsent, and says so: the peer will be torn down once it
// next comes up. The queueing gate is left alone: it is the gone session's, and
// the next session closes its own.
//
// The teardown reclaims the slot it held when the drain took it, so it goes back
// even when concurrent queueing has since filled the queue: the queue then holds
// at most one operation past opQueueMax, and a teardown is never lost to it.
//
// MUST be called with p.mu held, from queuedTeardownEnds, once the sync's
// session has gone.
func (p *Peer) keepTeardownForNextSessionLocked(addr string, op peerOp) {
	p.opQueue = append(p.opQueue, peerOp{})
	copy(p.opQueue[1:], p.opQueue)
	p.opQueue[0] = op
	routesLogger().Info("queued teardown kept for the next session: the session it would end has gone",
		"peer", addr, "notify-code", op.Notice.code, "subcode", op.Notice.subcode, "queued", len(p.opQueue)-1)
}

// queuedTeardownEnds reports whether op ends session, the queue drain's own, now.
// A teardown that names another session is dropped. Session counts as gone when
// its Run has returned (Session.Done is closed), when the session-end defer has
// ended its sync (Session.initialSyncEnded), or when p.session no longer names
// it. The first two hold while p.session still names it: Run returns before
// the runOnce defers run, and the defer ends the sync before it clears
// p.session. A targeted teardown of a gone session is dropped, and a peer-level
// one (nil target) is kept for the next session by
// keepTeardownForNextSessionLocked rather than spent on a session that has
// ended. Target check and requeue are one p.mu hold, so a session ending between
// them cannot requeue a targeted teardown. On the final check, seal also seals
// that session and clears its old unsent operations under the same lock. New
// API arrivals then belong to the next session and MUST remain queued through
// NOTIFICATION publication and teardown completion. Called with p.mu NOT held.
func (p *Peer) queuedTeardownEnds(session *Session, addr string, op peerOp, seal bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if op.TeardownSession != nil && op.TeardownSession != session {
		routesLogger().Debug("dropping a teardown of an earlier session", "peer", addr)
		return false
	}
	if !p.syncSessionGoneLocked(session) {
		if seal {
			session.seal()
			if len(p.opQueue) > 0 {
				routesLogger().Debug("clearing unsent queue items before teardown", "peer", addr, "count", len(p.opQueue))
				p.opQueue = p.opQueue[:0]
			}
		}
		return true
	}
	if op.TeardownSession != nil {
		routesLogger().Debug("dropping a teardown of a session that has ended", "peer", addr)
		return false
	}
	p.keepTeardownForNextSessionLocked(addr, op)
	return false
}

// syncSessionGoneLocked reports whether session, the one an initial sync
// serves, has ended or is no longer the peer's: its Run has returned
// (Session.Done is closed), the session-end defer has ended its sync
// (Session.initialSyncEnded), or p.session no longer names it. A nil session
// is a drain that serves no session at all: gone. Both teardowns the sync
// itself carries out ask it before they end the session (queuedTeardownEnds,
// endSessionAfterSyncPanic). MUST be called with p.mu held (read or write).
func (p *Peer) syncSessionGoneLocked(session *Session) bool {
	return session == nil || sessionRunReturned(session) || session.initialSyncEnded() || p.session != session
}

// sessionRunReturned reports whether session's Run has returned, so the session
// has ended and no write of its own can reach a peer. Session.Done is closed
// only by Run, which runs once per session. A session whose Run never started
// (a test's literal, whose done channel is nil) reads as not returned. Safe for
// concurrent use.
func sessionRunReturned(session *Session) bool {
	select {
	case <-session.Done():
		return true
	default:
		return false
	}
}

// pluginRouteGroup accumulates the NLRIs of same-family same-attribute routes
// that share a single UPDATE (MVPN, RFC 6514).
type pluginRouteGroup struct {
	fam   family.Family
	rep   *PluginRoute
	nlris [][]byte
}

// pluginUpdateSize returns the on-wire size of a built plugin-route UPDATE.
// Plugin/MP_REACH families carry no inline NLRI, so the size is the 19-byte
// header plus the withdrawn-routes(2) + total-path-attribute-length(2) fields
// plus the path attributes.
func pluginUpdateSize(u *message.Update) int {
	return message.HeaderLen + 4 + len(u.PathAttributes)
}

type packedPluginRoutes struct {
	body  []byte
	count int
}

// packNLRIs greedily groups NLRIs into batches whose built UPDATE size (per the
// measure callback) stays within maxSize (RFC 8654 max message size). A single
// NLRI that alone exceeds maxSize is emitted in its own batch -- it cannot be
// split further. Each returned batch is the concatenation of its NLRIs.
func packNLRIs(nlris [][]byte, maxSize int, measure func(batch []byte) int) []packedPluginRoutes {
	var batches []packedPluginRoutes
	start := 0
	var cur []byte
	for i, nlri := range nlris {
		if len(cur) == 0 {
			cur = append([]byte(nil), nlri...)
			continue
		}
		trial := make([]byte, 0, len(cur)+len(nlri))
		trial = append(trial, cur...)
		trial = append(trial, nlri...)
		if measure(trial) > maxSize {
			batches = append(batches, packedPluginRoutes{body: cur, count: i - start})
			start = i
			cur = append([]byte(nil), nlri...)
			continue
		}
		cur = trial
	}
	if len(cur) > 0 {
		batches = append(batches, packedPluginRoutes{body: cur, count: len(nlris) - start})
	}
	return batches
}

// pluginRouteGroupKey returns a grouping key: routes with the same key share an
// UPDATE. Family encodes AFI/SAFI; PathID is the one Path Identifier every NLRI
// of the group carries under ADD-PATH; the remaining fields are the shared path
// attributes (next-hop, AS_PATH, LOCAL_PREF, AGGREGATOR, and the pre-built raw
// attrs, which carry every other attribute of the route).
func pluginRouteGroupKey(r *PluginRoute) string {
	var b keyBuilder
	b.Grow(96)
	b.WriteString(r.Family)
	b.Sep()
	b.Uint(uint64(r.PathID))
	b.Sep()
	b.Addr(r.NextHop)
	b.Sep()
	b.Bool(r.NextHopSelf)
	b.Sep()
	b.uint32Slice(r.ASPath)
	b.Sep()
	b.Bool(r.HasLocalPreference)
	b.Uint(uint64(r.LocalPreference))
	b.Sep()
	b.Bool(r.HasAggregator)
	b.Uint(uint64(r.AggregatorASN))
	b.Addr(netip.AddrFrom4(r.AggregatorIP))
	for _, raw := range r.RawAttrs {
		b.Sep()
		b.Hex(raw)
	}
	return b.String()
}

// sendPluginRoutesVia sends generic plugin-registered routes. Routes whose
// plugin sets Group=true (MVPN) are packed by shared attributes into a single
// UPDATE (one MP_REACH, multiple NLRIs); all others are sent one per UPDATE.
//
// A route that cannot be built is refused and nothing is written for it, which is
// right for the first send of a session: the peer holds no version of it.
func (p *Peer) sendPluginRoutesVia(session *Session, sendFn func(*message.Update) error) {
	p.sendPluginRoutes(session, sendFn, func(family.Family, ...[]byte) {})
}

// sendPluginRoutes is sendPluginRoutesVia. unbuilt is given the family and the
// NLRIs, in this peer's wire form, of every route that left no UPDATE for sendFn
// to send, so a caller whose peer can hold an older version withdraws it
// (reconcileConfiguredRoutes). sendFn settles the refusal of an UPDATE it gets.
func (p *Peer) sendPluginRoutes(session *Session, sendFn func(*message.Update) error, unbuilt func(fam family.Family, routes ...[]byte)) {
	nc := p.negotiated.Load()
	if nc == nil || len(p.settings.PluginRoutes) == 0 {
		return
	}
	var local netip.Addr
	if session != nil {
		if transport := session.transport.Load(); transport != nil {
			local = transport.local
		}
	}

	addr := p.settings.Address.String()
	// RFC 8654: respect the negotiated max message size (4096 or 65535).
	maxMsgSize := int(message.MaxMessageLength(msgtype.TypeUPDATE, nc.ExtendedMessage))

	// Pass 1: grouped routes packed by shared attributes, sent in deterministic
	// key order (family first, so IPv4 families precede IPv6, then by attributes).
	groups := map[string]*pluginRouteGroup{}
	var groupOrder []string
	for i := range p.settings.PluginRoutes {
		route := &p.settings.PluginRoutes[i]
		if !route.Group {
			continue
		}
		fam, ok := family.LookupFamily(route.Family)
		if !ok || !nc.Has(fam) {
			p.recordRefusal(routeFamilyMissing, 1, refusalDetail{fix: staticRouteFix})
			continue
		}
		key := pluginRouteGroupKey(route)
		g := groups[key]
		if g == nil {
			g = &pluginRouteGroup{fam: fam, rep: route}
			groups[key] = g
			groupOrder = append(groupOrder, key)
		}
		g.nlris = append(g.nlris, route.NLRI)
	}
	slices.Sort(groupOrder)
	for _, key := range groupOrder {
		p.sendPluginRouteGroup(groups[key], local, maxMsgSize, sendFn, addr, unbuilt)
	}

	// Pass 2: non-grouped routes, one per UPDATE, in config order.
	for i := range p.settings.PluginRoutes {
		route := &p.settings.PluginRoutes[i]
		if route.Group {
			continue
		}
		fam, ok := family.LookupFamily(route.Family)
		if !ok {
			p.recordRefusal(routeFamilyMissing, 1, refusalDetail{fix: staticRouteFix})
			routesLogger().Debug("skipping plugin route (unknown family)", "peer", addr, "family", route.Family)
			continue
		}
		if !nc.Has(fam) {
			p.recordRefusal(routeFamilyMissing, 1, refusalDetail{fix: staticRouteFix})
			routesLogger().Debug("skipping plugin route (not negotiated)", "peer", addr, "family", route.Family)
			continue
		}

		addPath := p.addPathFor(fam)
		// RFC 7911 Section 3: the Path Identifier precedes the NLRI on a session
		// with ADD-PATH send for the family.
		wireNLRI := message.PluginNLRI(route.NLRI, route.PathID, addPath)
		params, err := toPluginParamsForPeer(*route, fam, p.prefixSIDAllowed(), p.settings.FlowSpecRedirectNextHop, local)
		if err != nil {
			p.recordOriginFailure(err, 1)
			routesLogger().Warn("skipping plugin route", "code", codeDoctorBGPRouteNotSent, "peer", addr, "family", route.Family, "error", err)
			unbuilt(fam, wireNLRI)
			continue
		}
		params.NLRI = wireNLRI
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		// RFC 8669 Section 8, as for the static routes above: a plugin route's
		// pre-built attribute bytes can carry type code 40.
		update := ub.BuildPlugin(params)
		if update == nil {
			message.PutUpdateBuilder(ub)
			p.recordRefusal(routeNextHopFailed, 1, refusalDetail{fix: staticNextHopFix})
			routesLogger().Warn("skipping plugin route (unusable next hop)", "code", codeDoctorBGPRouteNotSent, "peer", addr, "family", route.Family)
			unbuilt(fam, wireNLRI)
			continue
		}
		// A single plugin route (e.g. an atomic FlowSpec rule) cannot be split;
		// skip it rather than emit an UPDATE the peer would reject.
		if pluginUpdateSize(update) > maxMsgSize {
			message.PutUpdateBuilder(ub)
			p.recordRefusal(routeSizeExceeded, 1, refusalDetail{fix: staticRouteFix})
			routesLogger().Debug("skipping plugin route (exceeds max message size)", "peer", addr, "family", route.Family)
			unbuilt(fam, wireNLRI)
			continue
		}
		if err := sendFn(update); err != nil {
			p.recordOriginRefusal(err, 1, routeWriteFailed)
			if isRouteScopedSendError(err) {
				p.warnRouteNotSent(addr, route.Family, "plugin route not sent", err)
			} else {
				routesLogger().Debug("plugin route send error", "peer", addr, "family", route.Family, "error", err)
			}
		}
		message.PutUpdateBuilder(ub)
	}
}

// concatNLRIs joins a group's per-route NLRIs into one contiguous buffer.
func concatNLRIs(nlris [][]byte) []byte {
	total := 0
	for _, n := range nlris {
		total += len(n)
	}
	out := make([]byte, 0, total)
	for _, n := range nlris {
		out = append(out, n...)
	}
	return out
}

// sendPluginRouteGroup emits a grouped route (MVPN). The common case -- the whole
// group fits one UPDATE -- builds exactly once. Only when the concatenated group
// exceeds maxMsgSize does it fall back to packNLRIs to split across UPDATEs (the
// rare path; that split does O(n^2) sizing builds, acceptable since oversized
// same-attribute groups are uncommon and this runs only at session establishment).
func (p *Peer) sendPluginRouteGroup(g *pluginRouteGroup, local netip.Addr, maxMsgSize int, sendFn func(*message.Update) error, addr string, unbuilt func(fam family.Family, routes ...[]byte)) {
	addPath := p.addPathFor(g.fam)
	// RFC 7911 Section 3: each NLRI of the group carries the Path Identifier on
	// a session with ADD-PATH send for the family. The group key holds PathID,
	// so the representative's is every member's.
	nlris := g.nlris
	if addPath {
		nlris = make([][]byte, len(g.nlris))
		for i, n := range g.nlris {
			nlris[i] = message.PluginNLRI(n, g.rep.PathID, addPath)
		}
	}
	// RFC 8669 Section 8, as in the non-grouped pass (sendPluginRoutes).
	base, err := toPluginParamsForPeer(*g.rep, g.fam, p.prefixSIDAllowed(), p.settings.FlowSpecRedirectNextHop, local)
	if err != nil {
		p.recordOriginFailure(err, len(g.nlris))
		routesLogger().Warn("skipping plugin route group", "code", codeDoctorBGPRouteNotSent, "peer", addr, "family", g.rep.Family, "error", err)
		unbuilt(g.fam, nlris...)
		return
	}
	emit := func(nlri []byte, count int) {
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		params := base
		params.NLRI = nlri
		update := ub.BuildPlugin(params)
		if update == nil {
			message.PutUpdateBuilder(ub)
			p.recordRefusal(routeNextHopFailed, count, refusalDetail{fix: staticNextHopFix})
			routesLogger().Warn("skipping plugin route group (unusable next hop)", "code", codeDoctorBGPRouteNotSent, "peer", addr, "family", g.rep.Family)
			unbuilt(g.fam, nlri)
			return
		}
		if err := sendFn(update); err != nil {
			p.recordOriginRefusal(err, count, routeWriteFailed)
			if isRouteScopedSendError(err) {
				p.warnRouteNotSent(addr, g.rep.Family, "plugin route group not sent", err)
			} else {
				routesLogger().Debug("plugin route group send error", "peer", addr, "family", g.rep.Family, "error", err)
			}
		}
		message.PutUpdateBuilder(ub)
	}

	// Common case: build the whole group once and send it if it fits.
	full := concatNLRIs(nlris)
	ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
	params := base
	params.NLRI = full
	update := ub.BuildPlugin(params)
	if update == nil {
		message.PutUpdateBuilder(ub)
		p.recordRefusal(routeNextHopFailed, len(g.nlris), refusalDetail{fix: staticNextHopFix})
		routesLogger().Warn("skipping plugin route group (unusable next hop)", "code", codeDoctorBGPRouteNotSent, "peer", addr, "family", g.rep.Family)
		unbuilt(g.fam, nlris...)
		return
	}
	fits := pluginUpdateSize(update) <= maxMsgSize
	if fits {
		if err := sendFn(update); err != nil {
			p.recordOriginRefusal(err, len(g.nlris), routeWriteFailed)
			if isRouteScopedSendError(err) {
				p.warnRouteNotSent(addr, g.rep.Family, "plugin route group not sent", err)
			} else {
				routesLogger().Debug("plugin route group send error", "peer", addr, "family", g.rep.Family, "error", err)
			}
		}
	}
	message.PutUpdateBuilder(ub)
	if fits {
		return
	}

	// Oversized group: split NLRIs across multiple size-bounded UPDATEs.
	sizingRefused := false
	batches := packNLRIs(nlris, maxMsgSize, func(batch []byte) int {
		mub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		mparams := base
		mparams.NLRI = batch
		measured := mub.BuildPlugin(mparams)
		if measured == nil {
			message.PutUpdateBuilder(mub)
			sizingRefused = true
			return 0 // The named refusal below prevents dispatch of these batches.
		}
		sz := pluginUpdateSize(measured)
		message.PutUpdateBuilder(mub)
		return sz
	})
	if sizingRefused {
		p.recordRefusal(routeNextHopFailed, len(g.nlris), refusalDetail{fix: staticNextHopFix})
		routesLogger().Warn("skipping plugin route group (unusable next hop)", "code", codeDoctorBGPRouteNotSent, "peer", addr, "family", g.rep.Family)
		unbuilt(g.fam, nlris...)
		return
	}
	for _, batch := range batches {
		emit(batch.body, batch.count)
	}
}

// defaultRouteForAFI returns the default prefix and next-hop hint for the AFI.
// Returns ok=false if the AFI is not IPv4 or IPv6. An absent hint, as with
// `local ip auto`, remains unset so the caller resolves next-hop self from the
// actual session.
//
// RFC 4271 Section 5.1.3: "By default (if none of the above conditions apply),
// the BGP speaker SHOULD use the IP address of the interface that the speaker
// uses to establish the BGP connection to peer X in the NEXT_HOP attribute."
func defaultRouteForAFI(afi family.AFI, hint netip.Addr) (prefix netip.Prefix, nextHop netip.Addr, ok bool) {
	if afi == family.AFIIPv4 {
		prefix = netip.MustParsePrefix("0.0.0.0/0")
		nextHop = hint
		return prefix, nextHop, true
	}
	if afi == family.AFIIPv6 {
		prefix = netip.MustParsePrefix("::/0")
		nextHop = hint
		return prefix, nextHop, true
	}
	return netip.Prefix{}, netip.Addr{}, false
}

// sendDefaultOriginateRoutes sends default routes (0.0.0.0/0 or ::/0) for families
// that have default-originate enabled in config.
// RFC 4271: default route originated as a normal UPDATE with ORIGIN IGP.
// When a per-family default-originate-filter is configured, the synthetic default
// route is run through that single named filter as a dry-run; if the filter
// rejects, the default route is not originated (AC-7/AC-8 of cmd-2).
//
// Every route is resolved for and written on session, the caller's, never on
// the session the peer holds by then.
func (p *Peer) sendDefaultOriginateRoutes(session *Session, nc *NegotiatedCapabilities) {
	p.sendDefaultOriginateRoutesWithMode(context.Background(), session, nc, false, family.Family{})
}

// sendDefaultOriginateRoutesForFamily sends default routes restricted to
// filterFamily (or all configured families when filterFamily is zero).
// Used by the condition-flip static pass so only the affected family re-emits.
func (p *Peer) sendDefaultOriginateRoutesForFamily(ctx context.Context, session *Session, nc *NegotiatedCapabilities, filterFamily family.Family) {
	p.sendDefaultOriginateRoutesWithMode(ctx, session, nc, false, filterFamily)
}

// refreshDefaultOriginateRoutesForFamily re-advertises default-originate routes
// for filterFamily on session during a reactor-answered refresh for a peer with
// `rib from disable` (C-14). Skips any default prefix currently held by a
// standing direct route in skipDirectEntries. Each route carries its slot's
// stored sent receipt with ReplayRefresh (keeping owner/revision and allowing
// export-policy denial to withdraw it), or writes fresh when the slot is empty.
func (p *Peer) refreshDefaultOriginateRoutesForFamily(ctx context.Context, session *Session, nc *NegotiatedCapabilities, filterFamily family.Family, skipDirectEntries []directOriginSnapshotEntry) (sentCount, refusedCount int, err error) {
	covered := coveredByDirect(skipDirectEntries)
	return p.refreshDefaultOriginateRoutesWhere(ctx, session, nc, filterFamily, func(r *StaticRoute) bool { return !covered(r) })
}

// refreshDefaultOriginateRoutesWhere is refreshDefaultOriginateRoutesForFamily
// for the default routes that wanted answers true for.
func (p *Peer) refreshDefaultOriginateRoutesWhere(ctx context.Context, session *Session, nc *NegotiatedCapabilities, filterFamily family.Family, wanted func(*StaticRoute) bool) (sentCount, refusedCount int, err error) {
	if p == nil {
		return 0, 0, nil
	}
	if session == nil {
		return 0, 0, nil
	}
	if nc == nil {
		return 0, 0, nil
	}
	if len(p.settings.DefaultOriginate) == 0 {
		return 0, 0, nil
	}
	addr := p.settings.Address.String()
	destOwner := p.sourceOwner
	destSession := session.initialReplay.Load()
	bindDest := destOwner != 0 && destSession != 0 && p.establishedSession.Load() == session

	var lastErr error
	for familyKey, enabled := range p.settings.DefaultOriginate {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return sentCount, refusedCount, ctxErr
		}
		if !enabled {
			continue
		}
		fam, ok := family.LookupFamily(familyKey)
		if !ok {
			continue
		}
		if fam != filterFamily {
			continue
		}
		if !nc.Has(fam) {
			continue
		}
		defaultPrefix, nextHop, ok := defaultRouteForAFI(fam.AFI, p.settings.LocalAddress)
		if !ok {
			continue
		}
		defaultStatic := StaticRoute{Prefix: defaultPrefix}
		if !wanted(&defaultStatic) {
			continue
		}
		nextHopPolicy := bgptypes.NewNextHopExplicit(nextHop)
		if !nextHop.IsValid() {
			nextHopPolicy = bgptypes.NewNextHopSelf()
		}
		// The peer can hold the default route of an earlier send, which a refusal
		// of any kind below leaves Ze no longer standing behind.
		newest := currentMsgID()
		resolvedNextHop, nextHopSelf, nhErr := p.resolveNextHopIntent(session, nextHopPolicy, fam)
		if nhErr != nil {
			refusedCount++
			nhErr = p.withdrawRefusedDefault(ctx, session, fam, defaultPrefix, nhErr, newest)
			p.warnDefaultOriginateRefused(familyKey, defaultPrefix, nextHop, nhErr)
			lastErr = nhErr
			continue
		}
		nextHop = resolvedNextHop

		addPath := p.addPathFor(fam)
		scopeGen := p.scopeGeneration.Load()
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		params := message.UnicastParams{
			Prefix:           defaultPrefix,
			NextHop:          nextHop,
			Origin:           attribute.OriginIGP,
			LinkLocalNextHop: p.linkLocalNextHopFor(session, nextHop, fam),
		}
		update, buildErr := ub.BuildUnicast(&params)
		if buildErr != nil {
			message.PutUpdateBuilder(ub)
			refusedCount++
			buildErr = p.withdrawRefusedDefault(ctx, session, fam, defaultPrefix, buildErr, newest)
			p.warnDefaultOriginateRefused(familyKey, defaultPrefix, nextHop, buildErr)
			lastErr = buildErr
			continue
		}
		rev, hasRev := p.configuredSlotRevision(session, update)
		if filterName := p.settings.DefaultOriginateFilter[familyKey]; filterName != "" {
			p.mu.RLock()
			sendCtxID := p.sendCtxID
			p.mu.RUnlock()
			accepted, reason := p.defaultOriginateFilterDecision(filterName, defaultRouteWire(update, sendCtxID))
			if !accepted {
				if hasRev && reason == "" {
					owner := fwdItem{
						peer:            p,
						session:         session,
						originated:      true,
						configStatic:    true,
						slotOrigin:      originSlotDefault,
						nextHopSelf:     nextHopSelf,
						scopeGeneration: scopeGen,
						authority:       adjOutExpected,
						expectedMessage: rev,
						givesBack:       true,
					}
					if bindDest {
						owner.destinationOwner = destOwner
						owner.destinationSession = destSession
					}
					if wdErr := session.sendUpdateCounted(ctx, update, nil, bgptypes.ReplayRefresh, &owner, (*Session).writeHeldReplayDenialWithdrawal); wdErr != nil {
						refusedCount++
						lastErr = wdErr
						routesLogger().Warn("default-originate: refresh denial withdrawal failed",
							"code", codeDoctorBGPRouteNotSent, "peer", addr, "family", familyKey, "error", wdErr)
					}
				}
				if hasRev && reason != "" {
					// The filter could not judge the route, so the peer keeps its version.
					// A family has one default route, so no later one replaces this error.
					lastErr = errRefreshUnanswered
				}
				message.PutUpdateBuilder(ub)
				continue
			}
		}
		owner := fwdItem{
			peer:            p,
			session:         session,
			originated:      true,
			configStatic:    true,
			slotOrigin:      originSlotDefault,
			nextHopSelf:     nextHopSelf,
			scopeGeneration: scopeGen,
		}
		replay := bgptypes.ReplayNone
		if hasRev {
			owner.authority = adjOutExpected
			owner.expectedMessage = rev
			if bindDest {
				owner.destinationOwner = destOwner
				owner.destinationSession = destSession
			}
			replay = bgptypes.ReplayRefresh
		}
		var sent updateSendCounts
		sendErr := session.sendUpdateCounted(ctx, update, &sent, replay, &owner, (*Session).writeUpdate)
		message.PutUpdateBuilder(ub)
		if sendErr != nil {
			refusedCount++
			if isRouteScopedSendError(sendErr) {
				sendErr = p.withdrawRefusedDefault(ctx, session, fam, defaultPrefix, sendErr, newest)
			}
			p.warnDefaultOriginateSendFailed(familyKey, defaultPrefix, nextHop, sendErr)
			lastErr = sendErr
			continue
		}
		if owner.ownNextHop {
			// The writer withheld the route, withdrew the held version and logged it.
			refusedCount++
			lastErr = errNextHopPeerOwn
			continue
		}
		if owner.denied {
			continue // The writer withdrew the held version.
		}
		if owner.unanswered {
			if hasRev {
				lastErr = errRefreshUnanswered
			}
			continue // The peer keeps what it holds.
		}
		sentCount++
	}
	return sentCount, refusedCount, lastErr
}

// sendDefaultOriginateRoutesWithMode is sendDefaultOriginateRoutesFor for a pass
// that may take a slot whatever it holds.
func (p *Peer) sendDefaultOriginateRoutesWithMode(ctx context.Context, session *Session, nc *NegotiatedCapabilities, reconcile bool, filterFamily family.Family) {
	p.sendDefaultOriginateRoutesFor(ctx, session, nc, reconcile, slotLimit{}, filterFamily)
}

// sendDefaultOriginateRoutesFor evaluates and advertises configured
// default-originate routes on session, carrying send-scoped configStatic
// provenance on every write. When filterFamily is non-zero, only that family is
// evaluated. When reconcile is true, each route is tagged for post-commit export
// reconciliation so genuine policy denial (or a clean default-originate filter
// rejection) withdraws a previously advertised local default route, unchanged
// advertisements are suppressed, and fail-closed filter errors preserve existing
// advertisements. A route is written only to a slot that slots allows at the write
// (fwdItem.slots).
func (p *Peer) sendDefaultOriginateRoutesFor(ctx context.Context, session *Session, nc *NegotiatedCapabilities, reconcile bool, slots slotLimit, filterFamily family.Family) {
	addr := p.settings.Address.String()
	refused := func(familyKey, cause string) {
		session.recordDefaultOriginate(familyKey, defaultOriginateRefusal(p.settings, familyKey, "", cause))
	}

	for familyKey, enabled := range p.settings.DefaultOriginate {
		if ctx.Err() != nil {
			return
		}
		if !enabled {
			continue
		}

		fam, ok := family.LookupFamily(familyKey)
		if !ok {
			if filterFamily != (family.Family{}) {
				continue
			}
			refused(familyKey, "the address family is unknown")
			routesLogger().Debug("default-originate: unknown family", "peer", addr, "family", familyKey)
			continue
		}
		if filterFamily != (family.Family{}) && fam != filterFamily {
			continue
		}

		if !nc.Has(fam) {
			refused(familyKey, "the session did not negotiate this family")
			routesLogger().Debug("default-originate: family not negotiated", "peer", addr, "family", familyKey)
			continue
		}

		// Resolve before acquiring the builder so refusals do not need a Put.
		defaultPrefix, nextHop, ok := defaultRouteForAFI(fam.AFI, p.settings.LocalAddress)
		if !ok {
			refused(familyKey, "the address family has no supported default route")
			routesLogger().Debug("default-originate: unsupported family AFI", "peer", addr, "family", familyKey)
			continue
		}
		nextHopPolicy := bgptypes.NewNextHopExplicit(nextHop)
		if !nextHop.IsValid() {
			nextHopPolicy = bgptypes.NewNextHopSelf()
		}
		// The peer can hold the default route of an earlier send, so each refusal
		// below withdraws it. A default route of the static configuration, which is
		// sent first, stays (originSlotDefault).
		newest := currentMsgID()
		// RFC 8950 Section 4 and draft-ietf-idr-linklocal-capability Section 2:
		// default routes use the same negotiated permission as static routes.
		resolvedNextHop, nextHopSelf, err := p.resolveNextHopIntent(session, nextHopPolicy, fam)
		if err != nil {
			err = p.withdrawRefusedDefault(ctx, session, fam, defaultPrefix, err, newest)
			refused(familyKey, err.Error())
			p.warnDefaultOriginateRefused(familyKey, defaultPrefix, nextHop, err)
			continue
		}
		nextHop = resolvedNextHop

		// Build a default route UPDATE: 0.0.0.0/0 for IPv4, ::/0 for IPv6.
		addPath := p.addPathFor(fam)
		scopeGen := p.scopeGeneration.Load()
		ub := message.GetUpdateBuilder(p.settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
		params := message.UnicastParams{
			Prefix:  defaultPrefix,
			NextHop: nextHop,
			Origin:  attribute.OriginIGP,
			// RFC 2545 Section 3 binds every advertisement of an IPv6 route, and a
			// default route is one: the link-local address is appended after the
			// global one when the speaker shares a subnet with both the next-hop
			// entity and this peer. linkLocalNextHopFor returns the zero Addr in
			// every other case, and buildMPReach then writes the 16-octet form.
			LinkLocalNextHop: p.linkLocalNextHopFor(session, nextHop, fam),
		}
		update, err := ub.BuildUnicast(&params)
		if err != nil {
			message.PutUpdateBuilder(ub)
			// RFC 4271 Section 5: "NEXT_HOP (type code 3) is a well-known
			// mandatory attribute", and BuildUnicast refuses a route it cannot
			// give one. The configured default route then never reaches this
			// peer, which the operator must see at the default log level.
			err = p.withdrawRefusedDefault(ctx, session, fam, defaultPrefix, err, newest)
			refused(familyKey, err.Error())
			p.warnDefaultOriginateRefused(familyKey, defaultPrefix, nextHop, err)
			continue
		}
		// Per-family conditional filter check (dry-run) over the UPDATE this
		// peer is about to be sent, so a filter that declared route fields
		// reads them from it as from any route (spec-filter-wire-0-umbrella
		// D-1). An empty filter name means unconditional origination.
		if filterName := p.settings.DefaultOriginateFilter[familyKey]; filterName != "" {
			p.mu.RLock()
			sendCtxID := p.sendCtxID
			p.mu.RUnlock()
			accepted, reason := p.defaultOriginateFilterDecision(filterName, defaultRouteWire(update, sendCtxID))
			if !accepted {
				if reconcile && reason == "" {
					owner := fwdItem{
						peer:                p,
						session:             session,
						originated:          true,
						configStatic:        true,
						slotOrigin:          originSlotDefault,
						nextHopSelf:         nextHopSelf,
						scopeGeneration:     scopeGen,
						ownRouteWithdrawal:  true,
						reconcileConfigured: true,
						givesBack:           true,
					}
					// refuse-by-default: guards Session.sendUpdateCounted -- a write or teardown failure is handled by session retirement; reconciliation stops if the session closed
					if wdErr := session.sendUpdateCounted(ctx, update, nil, bgptypes.ReplayNone, &owner, (*Session).writeConfiguredReconcileDenialWithdrawal); wdErr != nil {
						routesLogger().Debug("default-originate: reconcile withdrawal failed",
							"peer", addr, "family", familyKey, "error", wdErr)
					}
				}
				message.PutUpdateBuilder(ub)
				if reason == "" {
					session.recordDefaultOriginate(familyKey, ConfigFinding{})
				} else {
					session.recordDefaultOriginate(familyKey, defaultOriginateRefusal(p.settings, familyKey, filterName, reason))
				}
				routesLogger().Debug("default-originate: filter rejected",
					"peer", addr, "family", familyKey, "filter", filterName)
				continue
			}
		}
		var sent updateSendCounts
		owner := fwdItem{
			peer:                p,
			session:             session,
			originated:          true,
			configStatic:        true,
			slotOrigin:          originSlotDefault,
			nextHopSelf:         nextHopSelf,
			scopeGeneration:     scopeGen,
			ownRouteWithdrawal:  reconcile,
			reconcileConfigured: reconcile,
			slots:               slots,
		}
		err = session.sendUpdateCounted(ctx, update, &sent, bgptypes.ReplayNone, &owner, (*Session).writeUpdate)
		if isRouteScopedSendError(err) {
			err = p.withdrawRefusedDefault(ctx, session, fam, defaultPrefix, err, newest)
		}
		message.PutUpdateBuilder(ub)
		if err != nil {
			refused(familyKey, err.Error())
			p.warnDefaultOriginateSendFailed(familyKey, defaultPrefix, nextHop, err)
			continue
		}
		if owner.ownNextHop {
			// The writer withheld the route, withdrew the held version and logged it.
			refused(familyKey, errNextHopPeerOwn.Error())
			continue
		}
		if sent.announcedRoutes != 0 {
			session.recordDefaultOriginate(familyKey, ConfigFinding{})
			routesLogger().Debug("sent default route", "peer", addr, "family", familyKey)
		}
	}
}

// defaultOriginateRefusal names the cause and the corresponding remedy. Two
// phases report the same filter failure only for the same filter and reason.
func defaultOriginateRefusal(s *PeerSettings, fam, filter, reason string) ConfigFinding {
	addr := s.Address.String()
	finding := ConfigFinding{Code: CodeDoctorBGPDefaultOriginateNotSent, Subject: peerListenOwner(s), Family: fam, Fix: peerShowFix(addr)}
	if filter != "" {
		finding.evidence = filter + " " + reason
		reason = "filter " + finding.evidence
		finding.Fix = defaultOriginateFilterFix(s, fam)
	}
	finding.Message = "default route for " + fam + " was not sent to " + addr + ": " + reason
	return finding
}

// warnRouteNotSent reports a queued or plugin route skipped because of a
// route-scoped encode or admission failure while the session stays up.
// Rate-limited per peer so a bulk initial sync emits one coded warning per
// second.
func (p *Peer) warnRouteNotSent(addr, target, operation string, err error) {
	subject := addr
	if subject == "" {
		subject = p.peerAddrLabel()
	}
	if emit, suppressed := p.routeNotSentLog.allow(p.nowUnixNano()); emit {
		routesLogger().Warn(operation,
			"code", codeDoctorBGPRouteNotSent,
			"peer", subject,
			"target", target,
			"why", "the route was skipped because it could not be encoded or admitted on this session",
			"fix", fixRouteNotSent,
			"suppressed-since-last", suppressed,
			"error", err)
	}
	report.RaiseErrorFixOnce(reportSourceBGP, codeDoctorBGPRouteNotSent, subject,
		report.FitMessage("BGP "+operation+" ("+target+") on peer "+subject+": "+err.Error()),
		fixRouteNotSent, wellKnownScanLogInterval)
}

// warnDefaultOriginateSendFailed reports that sending a configured
// default-originate route failed on the session. Bounded by the peer's
// defaultOriginateRefusalLog window so flaps emit one coded warning per second.
func (p *Peer) warnDefaultOriginateSendFailed(familyKey string, prefix netip.Prefix, nextHop netip.Addr, err error) {
	peerAddr := p.peerAddrLabel()
	prefixStr := prefix.String()
	if emit, suppressed := p.defaultOriginateRefusalLog.allow(p.nowUnixNano()); emit {
		routesLogger().Warn("default-originate: route send failed",
			"code", CodeDoctorBGPDefaultOriginateNotSent,
			"peer", peerAddr,
			"prefix", prefixStr,
			"family", familyKey,
			"next-hop", nextHop,
			"why", "the peer will not receive the configured default route until the session or policy recovers",
			"fix", fixDefaultOriginateNotSent,
			"suppressed-since-last", suppressed,
			"error", err)
	}
	report.RaiseErrorFixOnce(reportSourceBGP, CodeDoctorBGPDefaultOriginateNotSent, peerAddr,
		report.FitMessage("BGP default-originate route "+prefixStr+" ("+familyKey+") was not sent to peer "+peerAddr+": "+err.Error()),
		fixDefaultOriginateNotSent, wellKnownScanLogInterval)
}

// warnDefaultOriginateRefused says, at Warn, that the default route configured
// for this peer was not built, naming the peer, the prefix, the family and the
// next hop the builder was given. One line per second per peer: the refusal
// repeats on every session establishment, and suppressed-since-last reports
// how many the window swallowed.
func (p *Peer) warnDefaultOriginateRefused(familyKey string, prefix netip.Prefix, nextHop netip.Addr, err error) {
	emit, suppressed := p.defaultOriginateRefusalLog.allow(p.clock.Now().UnixNano())
	if !emit {
		return
	}
	routesLogger().Warn("default-originate: route refused, not sent",
		"code", CodeDoctorBGPDefaultOriginateNotSent, "fix", peerShowFix(p.peerAddrLabel()),
		"peer", p.settings.Address, "prefix", prefix, "family", familyKey,
		"next-hop", nextHop, "error", err, "suppressed-since-last", suppressed)
}

// defaultOriginateFilterAccepts runs the named filter as the condition of the
// default route and returns true if the filter accepts it. The filter runs as
// a one-member library chain over the default route's UPDATE, the chain every
// export step runs (runLibraryChain), compiled here under the export policy's
// final, as the condition's operator contract requires. Fail-closed: missing
// reactor, missing API server, a malformed filter reference, a chain that does
// not compile, a member that fails under its on-error, or sets the chain cannot
// apply all return false. The condition's sets are realized but discarded:
// the emitted default still runs the full export policy separately.
//
// wire is the default route's UPDATE as this peer is sent it
// (defaultRouteWire), the route the filter's declared fields are read from.
func (p *Peer) defaultOriginateFilterAccepts(filterName string, wire *wireu.WireUpdate) bool {
	accepted, _ := p.defaultOriginateFilterDecision(filterName, wire)
	return accepted
}

// defaultOriginateFilterDecision reports the configured condition's decision.
// The reason is set only when an error kept the default from being sent.
func (p *Peer) defaultOriginateFilterDecision(filterName string, wire *wireu.WireUpdate) (accepted bool, reason string) {
	// Reject malformed filter ref -- expect "<plugin>:<filter>".
	// Checked first so operators learn about typos before any transport lookup.
	pluginName, memberName, ok := strings.Cut(filterName, ":")
	if !ok {
		routesLogger().Warn("default-originate: invalid filter ref (expected plugin:filter) -- fail-closed",
			"code", CodeDoctorBGPDefaultOriginateNotSent,
			"peer", p.settings.Address.String(), "filter", filterName)
		return false, defaultFilterInvalid
	}
	if p.reactor == nil || p.reactor.api == nil {
		routesLogger().Warn("default-originate: no reactor API -- fail-closed",
			"code", CodeDoctorBGPDefaultOriginateNotSent,
			"peer", p.settings.Address.String(), "filter", filterName)
		return false, "could not run because the reactor API was unavailable"
	}
	// Raw condition filters remain unsupported for a locally originated
	// default. The encoded body below realizes ordinary sets; it does not
	// turn the synthetic route into a received UPDATE for a raw condition.
	if defaultOriginateRejectsRawFilter(p.reactor.api, filterName, p.settings.Address.String()) {
		return false, defaultFilterRaw
	}
	// The named condition borrows the destination's final, not a fabricated
	// internal session. The emitted default still runs the full export policy.
	p.mu.RLock()
	policy := p.settings.ExportPolicy
	peerAS := p.settings.PeerAS
	localAS := p.settings.LocalAS
	external := p.settings.IsEBGP()
	// The destination's session facts, as the live export step answers
	// them (ExportSession): a condition filter reading peer-name or
	// peer-as judges this peer. The default route is originated here, so
	// no source peer is known and the source fields answer absent.
	destination := p.settings.SessionFacts(peerAS)
	destination.PeerOwner = p.sourceOwner
	destination.ConnectionID = connectionIDOf(p.session)
	p.mu.RUnlock()
	if peerAS == 0 {
		return false, "could not run before the peer's AS was known"
	}
	if policy.RequiresIngress() {
		return false, "requires an ingress route, which a locally originated default lacks"
	}
	if wire == nil {
		routesLogger().Warn("default-originate: no default route UPDATE to judge -- fail-closed",
			"code", CodeDoctorBGPDefaultOriginateNotSent,
			"peer", p.settings.Address.String(), "filter", filterName)
		return false, "had no default route UPDATE to judge"
	}
	// The condition borrows the destination's effective export final.
	chain, err := defaultOriginateChain(policy, policychain.Member{Name: memberName, Plugin: pluginName})
	if err != nil {
		routesLogger().Warn("default-originate: filter chain does not compile -- fail-closed",
			"code", CodeDoctorBGPDefaultOriginateNotSent,
			"peer", p.settings.Address.String(), "filter", filterName, "error", err)
		return false, defaultFilterCompileError + err.Error()
	}
	// The default route is encoded in this peer's send context (defaultRouteWire).
	sendCtx := bgpctx.Registry.Get(wire.SourceCtxID())
	intent := libraryIntentContext{asn4: sendCtx != nil && sendCtx.ASN4(), localAS: localAS, peerAS: peerAS, asPathEditable: external}
	// Ordinary attribute sets need the actual body even though the condition
	// discards their result. A nil body would make a valid modify fail closed.
	session := policyview.ExportSession(destination, filterapi.PeerFilterInfo{}, false, filterapi.ExportExplicit)
	res := p.reactor.runLibraryChain(chain, wire, wire.Payload(), &session,
		intent, directionExport, modifySiteExportChain, p.settings.Address.String(), nil)
	accepted = res.outcome.Action == policychain.OutcomeAccept && !res.failed
	if res.failed {
		return false, "failed while evaluating the default route"
	}
	if res.outcome.Failed {
		return false, "failed while evaluating the default route"
	}
	return accepted, ""
}

// defaultOriginateChain compiles the default route's condition as a chain of
// the one member under policy's end: its final when the operator configured
// the export policy, the session's end disposition when not (RFC 8212
// Section 3, policychain.CompileUnconfigured). The member is a plugin
// filter, so the chain names no policy instance and needs no registry; it
// is checked as the export attachment it gates.
func defaultOriginateChain(policy filterapi.Policy, member policychain.Member) (*policychain.Chain, error) {
	members := []policychain.Member{member}
	if !policy.Configured() {
		return policychain.CompileUnconfigured("bgp export", nil, members, policychain.Bases{})
	}
	return policychain.Compile("bgp export", nil, members, policy.Final(), policychain.Bases{})
}

// defaultRouteWire answers the default route's UPDATE body as a WireUpdate
// under the peer's send context, which a filter's declared fields are read
// through. The body is the route's own copy: it runs once per family at
// session establishment, and the builder's buffer returns to its pool.
func defaultRouteWire(update *message.Update, sendCtxID bgpctx.ContextID) *wireu.WireUpdate {
	msg := make([]byte, update.Len(nil))
	n := update.WriteTo(msg, 0, nil)
	return wireu.NewWireUpdate(msg[message.HeaderLen:n], sendCtxID)
}

// sendEORFamilies answers the families the initial sync sends an End-of-RIB
// for: every negotiated one, or none when `behavior { manual-eor true }` says
// something else decides when this peer's RIB is complete.
//
// It answers a slice rather than the caller skipping the loop, because
// everything AFTER that loop has to run either way: the write hold is released
// there and initialSyncEOROwed is cleared there. Returning early instead
// deadlocked the session's writeMu and suppressed the operator's own marker,
// which is the one thing the leaf exists to allow.
func sendEORFamilies(send bool, negotiated []family.Family) []family.Family {
	if !send {
		return nil
	}
	return negotiated
}

// queuedNextHopPolicy returns the next-hop policy a queued announcement was
// queued with, so the drain resolves it against the session that sends it. Self
// names that session's endpoint. An explicit address is checked against the
// capabilities that session negotiated, which did not exist when the route was
// queued (Peer.resolveNextHop, RFC 8950 Section 4).
func queuedNextHopPolicy(op peerOp) bgptypes.RouteNextHop {
	return bgptypes.RouteNextHop{Policy: op.NextHopPolicy, Addr: op.Route.NextHop()}
}

// resolveQueuedNextHop is called with p.mu held by either queue drain. Select
// default policy from that protected configuration before entering the common
// explicit/self resolver, so it never acquires p.mu again under the drain lock.
func (p *Peer) resolveQueuedNextHop(session *Session, op peerOp, fam family.Family) (netip.Addr, bool, error) {
	policy := queuedNextHopPolicy(op)
	if policy.Policy == bgptypes.NextHopDefault {
		// RFC 4271 Section 5.1.3: select the default origination next hop.
		chosen, err := defaultOriginationNextHop(p.settings, policy.Addr)
		if err != nil {
			return netip.Addr{}, false, err
		}
		policy = chosen
	}
	// RFC 4271 Section 5.1.3 and RFC 8950 Section 4: resolve the selected
	// address using this session's next-hop capabilities.
	return p.resolveNextHopIntent(session, policy, fam)
}

// configuredDefaultRecipeForKey verifies whether default-originate is still
// enabled and passing its conditional filter for (fam, keyNLRI, addPath) on a
// negotiated family, returning a fresh pre-gate UPDATE if so.
func (p *Peer) configuredDefaultRecipeForKey(session *Session, fam family.Family, keyNLRI []byte, addPath bool) configuredRecipe {
	if p == nil {
		return configuredRecipe{}
	}
	if session == nil {
		return configuredRecipe{}
	}
	// A configured IPv4 or IPv6 default is /0, with path ID zero on an
	// ADD-PATH session. Looking up any other key cannot refuse this default.
	if fam != family.IPv4Unicast && fam != family.IPv6Unicast {
		return configuredRecipe{}
	}
	defaultKey := []byte{0}
	if addPath {
		defaultKey = []byte{0, 0, 0, 0, 0}
	}
	if !slices.Equal(defaultKey, keyNLRI) {
		return configuredRecipe{}
	}
	familyKey := fam.String()
	settings := p.settingsSnapshot()
	if !settings.DefaultOriginate[familyKey] {
		return configuredRecipe{}
	}
	result := configuredRecipe{defaultFamily: familyKey}
	nc := p.negotiated.Load()
	if !nc.Has(fam) {
		result.refusal = defaultOriginateRefusal(settings, familyKey, "", "the session did not negotiate this family")
		return result
	}
	defaultPrefix, nextHop, ok := defaultRouteForAFI(fam.AFI, settings.LocalAddress)
	if !ok {
		result.refusal = defaultOriginateRefusal(settings, familyKey, "", "the address family has no supported default route")
		return result
	}
	nextHopPolicy := bgptypes.NewNextHopExplicit(nextHop)
	if !nextHop.IsValid() {
		nextHopPolicy = bgptypes.NewNextHopSelf()
	}
	resolvedNextHop, err := p.resolveNextHop(session, nextHopPolicy, fam)
	if err != nil {
		result.refusal = defaultOriginateRefusal(settings, familyKey, "", err.Error())
		return result
	}
	scopeGen := p.scopeGeneration.Load()
	ub := message.GetUpdateBuilder(settings.LocalAS, p.IsIBGP(), p.asn4(), addPath)
	params := message.UnicastParams{
		Prefix:           defaultPrefix,
		NextHop:          resolvedNextHop,
		Origin:           attribute.OriginIGP,
		LinkLocalNextHop: p.linkLocalNextHopFor(session, resolvedNextHop, fam),
	}
	update, err := ub.BuildUnicast(&params)
	if err != nil {
		message.PutUpdateBuilder(ub)
		result.refusal = defaultOriginateRefusal(settings, familyKey, "", err.Error())
		return result
	}
	if update == nil {
		message.PutUpdateBuilder(ub)
		return configuredRecipe{}
	}
	if !updateMatchesKeyNLRI(update, fam, keyNLRI) {
		message.PutUpdateBuilder(ub)
		return configuredRecipe{}
	}
	if filterName := settings.DefaultOriginateFilter[familyKey]; filterName != "" {
		p.mu.RLock()
		sendCtxID := p.sendCtxID
		p.mu.RUnlock()
		accepted, reason := p.defaultOriginateFilterDecision(filterName, defaultRouteWire(update, sendCtxID))
		if !accepted {
			message.PutUpdateBuilder(ub)
			if reason != "" {
				result.refusal = defaultOriginateRefusal(settings, familyKey, filterName, reason)
			}
			return result
		}
	}
	cloned := cloneMessageUpdate(update)
	message.PutUpdateBuilder(ub)
	result.update, result.epoch, result.scopeGeneration = cloned, p.configuredRecipeEpoch.Load(), scopeGen
	return result
}

// configuredRecipe is the pre-export route for this key. A configured default
// also carries its evaluation so a renewal can report a failed condition.
type configuredRecipe struct {
	update          *message.Update
	epoch           uint64
	scopeGeneration uint64
	defaultFamily   string
	refusal         ConfigFinding
}

// configuredRecipeForKey verifies whether a live configured static or
// default-originate recipe matches (fam, keyNLRI, addPath) on session.
func (p *Peer) configuredRecipeForKey(session *Session, fam family.Family, keyNLRI []byte, addPath bool) configuredRecipe {
	if update, epoch, scopeGen, ok := p.configuredStaticRecipeForKey(session, fam, keyNLRI, addPath); ok {
		return configuredRecipe{update: update, epoch: epoch, scopeGeneration: scopeGen}
	}
	return p.configuredDefaultRecipeForKey(session, fam, keyNLRI, addPath)
}
