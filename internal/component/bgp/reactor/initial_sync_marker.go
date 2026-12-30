// Design: docs/architecture/behavior/peer-lifecycle.md — what the End-of-RIB marker orders, and what it does not
// Overview: peer_initial_sync.go — sendInitialRoutes, the sync whose marker phase this is
// Related: peer.go — raiseReplayFence, dropReplayFenceLocked, the fence the marker waits for
// Related: forward_eor.go — queueEndOfRIB, the marker behind the forwards
// RFC: standards/rfc/short/rfc4724.md — End-of-RIB marker: sent once the initial routing update completes

package reactor

import (
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/family"
)

// markerPlace is where the automatic End-of-RIB markers of a session go, once
// their wait is over (Peer.awaitFirstRoutes). The values start at one, so the
// zero value is no outcome and the wait never answers it.
type markerPlace uint8

const (
	// markerAfterOwnTable: no process owes the session first routes, so the
	// marker is written right after Ze's own table.
	markerAfterOwnTable markerPlace = iota + 1
	// markerAfterFirstRoutes: the replay-fence owners are done, so the marker
	// goes behind what they left in the peer's forward queue.
	markerAfterFirstRoutes
	// markerSessionEnded: the session ended, so it gets no marker.
	markerSessionEnded
)

// firstRoutesOwned reports whether this session has replay-fence owners: the
// processes that send the part of the table Ze's own sync does not hold. It
// stays true after they reported. Caller MUST NOT hold p.mu.
func (p *Peer) firstRoutesOwned() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.replayFence) > 0
}

// firstRoutesOwed reports whether a replay-fence owner still owes this session
// first routes: it has not reported, or it has and the peer's forward queue is
// not written yet. Caller MUST NOT hold p.mu.
func (p *Peer) firstRoutesOwed() bool {
	if !p.firstRoutesOwned() {
		return false
	}
	if p.initialUpdateOwed.Load() {
		return true
	}
	return p.forwardQueuePending()
}

// awaitFirstRoutes holds session's automatic End-of-RIB until every replay-fence
// owner (bgp-rib, bgp-rs, bgp-rr, or an external plugin that declares the fence)
// sent the first routes of the session, and answers where the marker goes.
//
// RFC 4724 Section 4.1: "Once the initial update is complete for an address
// family (including the case that there is no routing update to send), the
// End-of-RIB marker MUST be sent."
//
// RFC 4271 Section 3: "The initial data flow is the portion of the BGP routing
// table that is allowed by the export policy, called the Adj-Ribs-Out (see 3.2)."
// So what the owners send is part of that update. A process that only creates routes
// declares no fence, and nothing here waits for it (owner ruling, 2026-09-18).
//
// The wait ends when the fence falls, whatever lowers it: the last report, the
// exit or the detachment of the last owner that had not reported, or the fence's
// own timer. It also ends when the session does (Session.Done), which every
// teardown and the stop of the peer lead to. It holds no lock.
//
// An owner can report while its last routes are still queued for the peer, and it
// can do so before this is called. So a session with owners always gets its
// marker through the forward queue, whether or not the fence was still up here.
//
// MUST be called on the session's sync goroutine, after the queueing gate opened
// and the parked forwards were woken: an owner's replay can be among them, and
// an owner that joins its replay reports only once it left.
func (p *Peer) awaitFirstRoutes(session *Session) markerPlace {
	p.mu.Lock()
	if len(p.replayFence) == 0 {
		p.mu.Unlock()
		return markerAfterOwnTable
	}
	owed := p.initialUpdateOwed.Load()
	if owed && p.replayFenceDown == nil {
		p.replayFenceDown = make(chan struct{})
	}
	down := p.replayFenceDown
	p.mu.Unlock()

	if owed {
		select {
		case <-down:
		case <-session.Done():
			return markerSessionEnded
		}
	}
	// Both can be ready at once: the fence of a session that ended says nothing.
	if sessionRunReturned(session) {
		return markerSessionEnded
	}
	return markerAfterFirstRoutes
}

// sendInitialMarkers sends session's automatic End-of-RIB for each of families,
// at the place awaitFirstRoutes answered. A reactor without a forward pool, which
// only a test builds, has no queue for the marker to follow, so it writes there.
func (p *Peer) sendInitialMarkers(session *Session, addr string, families []family.Family, place markerPlace) {
	if place == markerAfterFirstRoutes && p.reactor != nil && p.reactor.fwdPool != nil {
		p.queueInitialMarkers(session, addr, families)
		return
	}
	p.writeInitialMarkers(session, addr, families)
}

// queueInitialMarkers puts the markers at the tail of the peer's forward queue,
// behind the first routes an owner queued there before its report. The worker
// counts each one when it is written, and hands its claim back when it is not
// (settleEndOfRIB).
//
// RFC 4724 Section 4: "The End-of-RIB marker MUST be sent by a BGP speaker to its
// peer once it completes the initial routing update (including the case when there
// is no update to send) for an address family after the BGP session is
// established."
func (p *Peer) queueInitialMarkers(session *Session, addr string, families []family.Family) {
	api := &reactorAPIAdapter{r: p.reactor}
	target := announceTarget{peer: p, session: session}
	for _, fam := range families {
		claimed, err := target.claimEndOfRIB(fam)
		if err != nil {
			routesLogger().Warn("end-of-rib not queued: the session is no longer the peer's",
				"code", codeDoctorBGPSessionDropped,
				"peer", addr, "family", fam, "phase", "initial-sync", "error", err)
			return
		}
		if !claimed {
			routesLogger().Debug("end-of-rib already claimed for this session, skipping",
				"peer", addr, "family", fam, "phase", "initial-sync")
			continue
		}
		if !api.queueEndOfRIB(target, fam, message.BuildEOR(fam), true, true) {
			target.releaseEndOfRIBClaim(fam)
			routesLogger().Warn("end-of-rib send failed",
				"code", codeDoctorBGPSessionDropped,
				"peer", addr, "family", fam, "phase", "initial-sync", "error", errForwardPoolStopped)
			return
		}
		routesLogger().Debug("queued EOR behind the first routes", "peer", addr, "family", fam)
	}
}

// writeInitialMarkers writes the markers straight to session, under one hold of
// its write path. The hold MUST NOT cover the queue drain or the forwarding wake
// of the sync, and is released on a panic too.
func (p *Peer) writeInitialMarkers(session *Session, addr string, families []family.Family) {
	session.holdWrites()
	defer session.releaseWrites()

	// session.sendUpdateHeld (writeMu already held) writes the UPDATE AND flushes
	// bufWriter before returning (session_write.go), so a nil error means the
	// frame left for the socket, not that it was queued behind the hold. A non-nil
	// error means it did NOT: it returns ErrInvalidState without writing anything
	// once the FSM has left Established, and the session can go down at any point
	// before this call. Counting such an attempt would publish an End-of-RIB the
	// peer never receives, exactly the barrier the compiled functional observers
	// wait on.
	for _, fam := range families {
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
		if err := session.sendUpdateHeld(message.BuildEOR(fam)); err != nil {
			// Hand the claim back: nothing reached the wire, so the other
			// producer must still be allowed to deliver the marker.
			p.releaseInitialSyncEOR(fam)
			routesLogger().Warn("end-of-rib send failed",
				"code", codeDoctorBGPSessionDropped,
				"peer", addr, "family", fam, "phase", "initial-sync", "error", err)
			return
		}
		p.noteMarkerReadiness(session)
		p.incrEORSent()
		routesLogger().Debug("sent EOR", "peer", addr, "family", fam)
	}
}
