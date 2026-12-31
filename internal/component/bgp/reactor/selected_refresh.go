// Design: docs/architecture/update-building.md -- exact selected refresh markers.
// Related: reactor_api_selected.go -- selecting process and destination authority.
// RFC 7313 Section 4 -- see standards/rfc/short/rfc7313.md.
package reactor

import (
	"context"
	"errors"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// SelectRefresh admits one marker on the same exact selected stream as routes.
// The selecting worker MUST await Begin, all replay receipts, then End. This
// operation MUST NOT itself enumerate candidates or complete queued replay work.
func (a *reactorAPIAdapter) SelectRefresh(ctx context.Context, request *plugin.SelectedRefresh, owner plugin.SelectedOwner) (*rpc.SelectRefreshOutput, error) {
	if request == nil {
		return nil, errors.New("select-refresh validated request is missing; construct the declared request")
	}
	input := request.Input()
	ctx, cancel := rpc.SelectRefreshCallContext(ctx, &input)
	defer cancel()
	if err := validateSelectedOwner(owner); err != nil {
		return nil, err
	}
	lifetime, bound := owner.ProcessContext()
	if !bound {
		return nil, errors.New("select-refresh selecting connection lifetime is missing; reconnect the selecting process")
	}
	work, stop := context.WithCancel(ctx)
	release := context.AfterFunc(lifetime, stop)
	defer func() { release(); stop() }()
	peer, session, err := a.selectedDestination(input.NetworkInstance, request.Destination(), input.DestinationSession, owner)
	if err != nil {
		return nil, err
	}
	if peer.sourceOwner != input.PeerOwner {
		return nil, errors.New("select-refresh peer owner changed; reconcile from the captured peer's current UP")
	}
	if err := session.selectedMu.LockContext(work); err != nil {
		return nil, err
	}
	defer session.selectedMu.Unlock()
	snapshot, _, err := selectedExportKind(peer, session, owner)
	if err != nil {
		return nil, err
	}
	negotiated := peer.negotiated.Load()
	if negotiated == nil {
		return nil, errAdjOutSession
	}
	output := &rpc.SelectRefreshOutput{NetworkInstance: input.NetworkInstance, Destination: input.Destination, PeerOwner: input.PeerOwner,
		DestinationSession: input.DestinationSession, Family: input.Family, Action: input.Action,
		Outcome: rpc.SelectedRefreshNotNegotiated}
	if !negotiated.Has(request.Family()) {
		// The caller does not retry this, so the answer must be about the connection
		// its token names, and not about a Session or a connection that replaced it.
		if peer.currentSession() != session {
			return nil, errAdjOutSession
		}
		if session.initialReplay.Load() != input.DestinationSession {
			return nil, errAdjOutSession
		}
		// Nothing is written, so this does not wait for the session's writer.
		output.Outcome = rpc.SelectedRefreshFamilyNotNegotiated
		return output, nil
	}
	if err := session.acquireWriteContext(work, session.controlWriteDeadline()); err != nil {
		return nil, err
	}
	defer session.releaseWrites()
	if peer.selectedOwnerSnapshot() != snapshot {
		return nil, errAdjOutSession
	}
	if snapshot.session != session {
		return nil, errAdjOutSession
	}
	if session.initialReplay.Load() != input.DestinationSession {
		return nil, errAdjOutSession
	}
	if peer.State() != PeerStateEstablished {
		return nil, errAdjOutSession
	}
	if session.fsm.State() != fsm.StateEstablished {
		return nil, ErrInvalidState
	}
	if err := owner.Current(); err != nil {
		return nil, err
	}
	if err := work.Err(); err != nil {
		return nil, err
	}
	if !negotiated.EnhancedRouteRefresh {
		return output, nil
	}
	if err := session.selectedRefreshOwner(request.Family(), owner); err != nil {
		return nil, err
	}
	// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
	if input.Action == rpc.SelectedRefreshBegin {
		if err := session.checkBoRRAllowedHeld(request.Family()); err != nil {
			return nil, err
		}
	}
	conn := session.conn
	if conn == nil {
		return nil, ErrNotConnected
	}
	cleanup, err := session.requestWriteDeadline(work, conn)
	if err != nil {
		return nil, err
	}
	defer cleanup()
	subtype := message.RouteRefreshBoRR
	if input.Action == rpc.SelectedRefreshEnd {
		subtype = message.RouteRefreshEoRR
	}
	marker := &message.RouteRefresh{AFI: request.Family().AFI,
		SAFI: request.Family().SAFI, Subtype: subtype}
	// RFC 7313 Section 4: "Before the speaker starts a route refresh that is either initiated locally, or in response to a \"normal route refresh request\" from the peer, the speaker MUST send a BoRR message."
	// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
	if err := session.writeMessageHeld(marker); err != nil {
		if canceled := work.Err(); canceled != nil {
			dropConn(conn)
			return nil, canceled
		}
		return nil, endedByWriter(session, err)
	}
	peer.incrRefreshSent()
	session.recordSelectedRefresh(conn, request.Family(), input.Action, owner)
	output.Outcome = rpc.SelectedRefreshWritten
	if input.Action == rpc.SelectedRefreshBegin {
		// writeMu is still held, so no UPDATE came between the BoRR and this read.
		output.LastUpdateID = session.lastUnselectedHeld()
	}
	return output, nil
}

// sendEngineRefreshMarker writes an engine-owned BoRR or EoRR marker for fam
// on s (used when the reactor itself answers ROUTE-REFRESH or `clear bgp rib
// out` for a peer with `rib from disable`, C-14). Takes selectedMu and writeMu
// in the same order as SelectRefresh, enforces RFC 7313 Section 4's EoR gate
// before BoRR, and records engineRefreshHolder so no plugin can close the
// engine's bracket. Returns (false, nil) when Enhanced Route Refresh was not
// negotiated on this session. A BoRR refused by the EoR gate keeps the refresh,
// which the peer's worker answers after the EoR (answerPostponedRefreshes), and
// the error is rpc.ErrEndOfRIBNotSent.
func (s *Session) sendEngineRefreshMarker(ctx context.Context, peer *Peer, fam family.Family, action rpc.SelectedRefreshAction) (bool, error) {
	if s == nil {
		return false, errAdjOutSession
	}
	if peer == nil {
		return false, errAdjOutSession
	}
	if err := s.selectedMu.LockContext(ctx); err != nil {
		return false, err
	}
	defer s.selectedMu.Unlock()
	if err := s.acquireWriteContext(ctx, s.controlWriteDeadline()); err != nil {
		return false, err
	}
	defer s.releaseWrites()
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if peer.currentSession() != s {
		return false, errAdjOutSession
	}
	if s.tearingDown.Load() {
		return false, errAdjOutSession
	}
	if s.fsm.State() != fsm.StateEstablished {
		return false, ErrInvalidState
	}
	negotiated := peer.negotiated.Load()
	if negotiated == nil && s.negotiated != nil {
		negotiated = NewNegotiatedCapabilities(s.negotiated)
	}
	if negotiated == nil {
		return false, errAdjOutSession
	}
	if !negotiated.Has(fam) {
		return false, ErrFamilyNotNegotiated
	}
	if !negotiated.EnhancedRouteRefresh {
		return false, nil
	}
	if err := s.selectedRefreshHolderAllowed(fam, engineRefreshHolder); err != nil {
		return false, err
	}
	// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
	if action == rpc.SelectedRefreshBegin {
		if err := s.checkBoRRAllowedHeld(fam); err != nil {
			return false, s.postponeEngineRefreshHeld(peer, fam)
		}
	}
	conn := s.conn
	if conn == nil {
		return false, ErrNotConnected
	}
	cleanup, err := s.requestWriteDeadline(ctx, conn)
	if err != nil {
		return false, err
	}
	defer cleanup()
	subtype := message.RouteRefreshBoRR
	if action == rpc.SelectedRefreshEnd {
		subtype = message.RouteRefreshEoRR
	}
	marker := &message.RouteRefresh{AFI: fam.AFI, SAFI: fam.SAFI, Subtype: subtype}
	// RFC 7313 Section 4: "Before the speaker starts a route refresh that is either initiated locally, or in response to a \"normal route refresh request\" from the peer, the speaker MUST send a BoRR message."
	// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
	if err := s.writeMessageHeld(marker); err != nil {
		if canceled := ctx.Err(); canceled != nil {
			dropConn(conn)
			return false, canceled
		}
		return false, err
	}
	peer.incrRefreshSent()
	s.recordSelectedRefreshHolder(conn, fam, action, engineRefreshHolder)
	if action == rpc.SelectedRefreshBegin && s.wireWriter != nil {
		// The answer that starts here is the one a kept refresh waits for.
		delete(s.wireWriter.postponedRefresh, fam)
	}
	return true, nil
}
