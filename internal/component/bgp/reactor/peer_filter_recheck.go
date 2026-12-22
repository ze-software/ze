// Design: docs/architecture/behavior/peer-lifecycle.md -- the wait for an import filter's data
// Related: peer_readiness.go -- askFilterData, which puts the question
// Related: session_filter_wait.go -- holdKeepaliveForFilterLocked, which wakes the worker, and resumeAfterRecheck and endUnfiltered, which act on the answer
// Related: reactor_filter_events.go -- wakeReadiness, which the plugin's notice calls
// Related: panic_guard.go -- the panic boundary of the worker

package reactor

import (
	"context"
	"slices"

	"github.com/ze-software/ze/internal/core/taskguard"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// filterRecheckWorker asks the import filters the last question about each
// connection that holds the neighbor's KEEPALIVE for them, just before it would
// be Established. The read loop and the BFD callback that hold it cannot wait
// for a plugin: the read loop still has the HoldTimer to serve. One worker
// serves the peer, and ctx ends it.
func (p *Peer) filterRecheckWorker(ctx context.Context) {
	defer p.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.recheckWake:
		}
		held := p.sessionsHoldingKeepalive()
		for i := range held {
			p.recheckSession(ctx, &held[i])
		}
		p.recheckDepartedMember(ctx)
	}
}

// wakeRecheck asks for one pass of filterRecheckWorker. It never blocks and
// takes no lock.
func (p *Peer) wakeRecheck() {
	select {
	case p.recheckWake <- struct{}{}:
	default: // a wake is already pending
	}
}

// sessionsHoldingKeepalive answers the connections of p that wait for the last
// answer of its filters.
func (p *Peer) sessionsHoldingKeepalive() []openSessionSnapshot {
	return slices.DeleteFunc(p.snapshotOpenSessions().sessions, func(open openSessionSnapshot) bool {
		return !open.session.filterKeepalive.Load()
	})
}

// recheckSession asks the filters about one connection until it has an answer
// about the present configuration, then lets the connection establish or ends
// it. It does nothing for a session that ended. For a peer held administratively
// down it ends a second connection, which Disable misses when the KEEPALIVE came
// after it looked. Disable itself ends the peer's own session. The caller MUST
// hold no lock.
//
// The move to Established and its callback run in here, so a panic ends the one
// session.
func (p *Peer) recheckSession(ctx context.Context, open *openSessionSnapshot) {
	session := open.session
	defer bgpPanics().filter.Contain(session.describeCancel, func(contained *taskguard.Panic) {
		// First, because ceaseAfterPanic records ErrTeardown, which owes no backoff.
		session.setCloseReason(contained)
		session.ceaseAfterPanic()
	})
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(session.sessionCtx, cancel)()
	for ctx.Err() == nil {
		if p.adminDown.Load() {
			p.shutDownHeldCandidate(session)
			return
		}
		// Read before the question, so it is never newer than the answer.
		config := p.currentReadinessConfig()
		stands := func() bool { return config.Err() == nil }
		verdict, answered := p.askFilterData(ctx, session.openedAS())
		if !answered {
			continue
		}
		if verdict.Answer == rpc.PeerReadyStart {
			if session.resumeAfterRecheck(stands) {
				return
			}
			continue
		}
		if !stands() {
			continue
		}
		p.restartUnfiltered(open)
		return
	}
}

// restartUnfiltered ends a connection whose import filters lack their data, so
// that the peer waits for it before it connects again.
func (p *Peer) restartUnfiltered(open *openSessionSnapshot) {
	if !open.session.endUnfiltered() {
		return
	}
	if open.candidate != nil {
		// It leaves the slot of a connection the run loop has not taken yet.
		p.discardStaleInbound(open.candidate)
	}
	p.setConnectingOf(open.session)
}

// recheckDepartedMember ends the wait show doctor reports about a member of a
// listen range that left while it waited, once its data is stored. No question
// of its own ends it: the run loop does not know the AS number the filters need,
// and only its next connection would give it. A connection that waits now asks by
// itself. The caller MUST hold no lock.
func (p *Peer) recheckDepartedMember(ctx context.Context) {
	defer bgpPanics().filter.Contain(func() taskguard.Context { return taskguard.Context{Unit: p.addrString} }, nil)
	p.mu.RLock()
	held, dynamic := p.filterHeld, p.settings.IsDynamic
	p.mu.RUnlock()
	if !dynamic {
		return
	}
	if held.remoteAS == 0 {
		return
	}
	if slices.ContainsFunc(p.snapshotOpenSessions().sessions, func(open openSessionSnapshot) bool {
		return open.session.sessionCtx.Err() == nil && open.session.holdsOpenForFilter()
	}) {
		return
	}
	verdict, answered := p.askFilterData(ctx, held.remoteAS)
	if !answered {
		return
	}
	if verdict.Answer != rpc.PeerReadyStart {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.filterHeld.remoteAS == held.remoteAS {
		p.filterHeld = filterHeld{}
	}
}
