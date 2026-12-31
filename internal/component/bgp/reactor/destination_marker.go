// Design: docs/architecture/api/process-protocol.md -- constrained legacy replay markers.
// Related: destination_constraint.go -- exact Peer and final writer narrowing.
package reactor

import (
	"context"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// SendBoundRefresh completes one original-session marker before returning. It
// shares the existing refresh grant and negotiated capability rules, and waits
// only for this destination's previously admitted forwards. It never queues a
// marker into a successor's initial replay. For a BoRR that left it answers
// rpc.UpdateRouteOutput.LastUpdateID, which counts every UPDATE, selected or not: a
// process that did not write the selected routes learns them from their sent events. It
// answers zero for every other marker. The selecting owner of an ordinary destination
// reads its own value from SelectRefresh, which brackets its refreshes. Safe for
// concurrent use.
func (a *reactorAPIAdapter) SendBoundRefresh(ctx context.Context, sel *selector.Selector, afi uint16, safi uint8, action rpc.SelectedRefreshAction, sender plugin.Sender) (lastUpdate uint64, err error) {
	return a.SendBoundRefreshInInstance(ctx, "", sel, afi, safi, action, sender)
}

// SendBoundRefreshInInstance is SendBoundRefresh scoped strictly to
// networkInstance.
func (a *reactorAPIAdapter) SendBoundRefreshInInstance(ctx context.Context, networkInstance string, sel *selector.Selector, afi uint16, safi uint8, action rpc.SelectedRefreshAction, sender plugin.Sender) (lastUpdate uint64, err error) {
	inst := canonicalInstance(networkInstance)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	owner, replay := sender.Destination()
	if owner == 0 {
		return 0, errAdjOutSession
	}
	lifetime, err := plugin.OriginProducerFromContext(ctx)
	if err != nil {
		return 0, err
	}
	if !lifetime.Sender().SameIssuer(sender) {
		return 0, errAdjOutProvenance
	}
	if err := lifetime.Current(); err != nil {
		return 0, err
	}
	process, ok := lifetime.ProcessContext()
	if !ok {
		return 0, errAdjOutProvenance
	}
	work, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(process, cancel)
	defer func() { stop(); cancel() }()
	ctx = work
	subtype := message.RouteRefreshBoRR
	switch action {
	case rpc.SelectedRefreshBegin:
	case rpc.SelectedRefreshEnd:
		subtype = message.RouteRefreshEoRR
	case rpc.SelectedRefreshUnspecified:
		return 0, errAdjOutSession
	default:
		return 0, errAdjOutSession // Open external action input.
	}
	a.r.mu.RLock()
	peer, session, err := a.matchCapturedDestinationInInstance(inst, sel, sender)
	a.r.mu.RUnlock()
	if err != nil {
		return 0, err
	}
	if err := destinationCurrent(peer, session, sender); err != nil {
		return 0, err
	}
	target := announceTarget{peer: peer, session: session, destinationOwner: owner, destinationSession: replay}
	if err := target.settlePriorDestinationWrites(ctx); err != nil {
		return 0, err
	}
	ordinary, err := a.boundOrdinaryMarkerOwner(peer, session, lifetime)
	if err != nil {
		return 0, err
	}
	if ordinary {
		deadline, ok := ctx.Deadline()
		if !ok {
			clk := a.r.clock
			if clk == nil {
				clk = clock.RealClock{}
			}
			deadline = clk.Now().Add(rpc.CancellableRequestTimeout)
		}
		return 0, a.sendOrdinaryMarker(ctx, rpc.SelectRefreshInput{NetworkInstance: inst, Destination: peer.addrString,
			PeerOwner: owner, DestinationSession: replay, Family: family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}.String(),
			Action: action, DeadlineMS: deadline.UnixMilli()}, lifetime)
	}
	negotiated := session.Negotiated()
	if negotiated == nil {
		return 0, errAdjOutSession
	}
	fam := family.Family{AFI: family.AFI(afi), SAFI: family.SAFI(safi)}
	if !slices.Contains(negotiated.Families(), fam) {
		return 0, ErrFamilyNotNegotiated
	}
	// A neighbor without the capability is sent no marker, so the process needs no
	// permission for one: a refusal here would stop the refresh of its routes.
	if !negotiated.EnhancedRouteRefresh {
		return 0, nil
	}
	a.r.mu.RLock()
	_, refused := filterPermittedPeers([]*Peer{peer}, refreshOrigin(sender))
	a.r.mu.RUnlock()
	if refused != 0 {
		return 0, sendNotPermitted("original destination", refreshOrigin(sender))
	}
	marker := &message.RouteRefresh{AFI: message.AFI(afi), SAFI: message.SAFI(safi), Subtype: subtype}
	lastUpdate, err = session.sendBoundMarker(ctx, marker, replay, lifetime, peer)
	if err != nil {
		return 0, err
	}
	peer.incrRefreshSent()
	return lastUpdate, nil
}

// sendBoundMarker MUST keep the original token through writeMu acquisition.
// It consumes only a locally built ROUTE-REFRESH packet and returns actual
// socket/flush completion, so cancellation never acknowledges queued work. A BoRR
// answers lastUpdateHeld, read under the same writeMu as the write of the BoRR.
func (s *Session) sendBoundMarker(ctx context.Context, marker *message.RouteRefresh, replay uint64, owner plugin.SelectedOwner, peer *Peer) (lastUpdate uint64, err error) {
	if err := s.selectedMu.LockContext(ctx); err != nil {
		return 0, err
	}
	defer s.selectedMu.Unlock()
	if err := s.acquireWriteContext(ctx, s.controlWriteDeadline()); err != nil {
		return 0, err
	}
	defer s.releaseWrites()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	if err := s.checkDestinationMarker(replay, peer); err != nil {
		return 0, err
	}
	if err := owner.Current(); err != nil {
		return 0, err
	}
	fam := family.Family{AFI: marker.AFI, SAFI: marker.SAFI}
	if err := s.selectedRefreshOwner(fam, owner); err != nil {
		return 0, err
	}
	// RFC 7313 Section 4. The actual writer, not a configured GR flag or
	// staged UPDATE, records the EOR accepted by this original connection.
	if marker.Subtype == message.RouteRefreshBoRR {
		if err := s.checkBoRRAllowedHeld(fam); err != nil {
			return 0, err
		}
	}
	conn := s.conn
	if conn == nil {
		return 0, ErrNotConnected
	}
	cleanup, err := s.requestWriteDeadline(ctx, conn)
	if err != nil {
		return 0, err
	}
	defer cleanup()
	if err := s.writeMessageHeld(marker); err != nil {
		if canceled := ctx.Err(); canceled != nil {
			dropConn(conn)
			return 0, canceled
		}
		return 0, err
	}
	action := rpc.SelectedRefreshBegin
	if marker.Subtype == message.RouteRefreshEoRR {
		action = rpc.SelectedRefreshEnd
	}
	s.recordSelectedRefresh(conn, fam, action, owner)
	if marker.Subtype == message.RouteRefreshBoRR {
		return s.lastUpdateHeld(), nil
	}
	return 0, nil
}

// checkDestinationMarker runs only with writeMu held. The immutable captured
// Session and its token jointly prevent old markers reaching a successor. They
// do not change when the Session takes the neighbor's next connection, which is
// still exchanging OPENs. The FSM state does: the Session has left Established
// before it is offered that connection (sendRouteRefresh).
func (s *Session) checkDestinationMarker(replay uint64, peer *Peer) error {
	if peer.establishedSession.Load() != s {
		return errAdjOutSession
	}
	if s.fsm.State() != fsm.StateEstablished {
		return errAdjOutSession
	}
	if replay == 0 {
		return errAdjOutSession
	}
	if s.tearingDown.Load() {
		return errAdjOutSession
	}
	if s.initialReplay.Load() != replay {
		return errAdjOutSession
	}
	return nil
}

// sendOrdinaryMarker sends one marker for the ordinary selecting owner. It
// refuses a family that the session did not negotiate, as the other rail does:
// SelectRefresh states that in its outcome and not as an error.
func (a *reactorAPIAdapter) sendOrdinaryMarker(ctx context.Context, input rpc.SelectRefreshInput, owner plugin.SelectedOwner) error {
	request, err := plugin.NewSelectedRefresh(input)
	if err != nil {
		return err
	}
	output, err := a.SelectRefresh(ctx, request, owner)
	if err != nil {
		return err
	}
	if output.Outcome == rpc.SelectedRefreshFamilyNotNegotiated {
		return ErrFamilyNotNegotiated
	}
	return nil
}

// boundOrdinaryMarkerOwner answers only from this original destination's
// published ordinary owner and the actual current Process incarnation. Failure
// after identifying that owner MUST refuse, never fall through to a weaker rail.
func (a *reactorAPIAdapter) boundOrdinaryMarkerOwner(peer *Peer, session *Session, owner plugin.SelectedOwner) (bool, error) {
	snapshot := peer.selectedOwnerSnapshot()
	if snapshot == nil {
		return false, nil
	}
	if snapshot.err != nil {
		return false, snapshot.err
	}
	if snapshot.peer != peer {
		return false, errAdjOutSession
	}
	if snapshot.session != session {
		return false, errAdjOutSession
	}
	if !snapshot.owner.IsSet() {
		return false, nil
	}
	if snapshot.owner.Explicit() {
		return false, nil
	}
	name, named := owner.Sender().Issuer()
	if !named {
		return false, errAdjOutProvenance
	}
	if name != snapshot.owner.Name() {
		return false, nil
	}
	if a.r.api == nil {
		return false, errAdjOutSession
	}
	manager := a.r.api.ProcessManager()
	if manager == nil {
		return false, errAdjOutSession
	}
	current := manager.Get(name)
	if current == nil {
		return false, errAdjOutSession
	}
	if !current.Running() {
		return false, errAdjOutSession
	}
	if current.Stage() < plugin.StageRunning {
		return false, errAdjOutSession
	}
	captured, err := current.SelectedOwner()
	if err != nil {
		return false, err
	}
	if !captured.SameIncarnation(owner) {
		return false, errAdjOutProvenance
	}
	if peer.selectedOwnerSnapshot() != snapshot {
		return false, errAdjOutSession
	}
	if peer.currentSession() != session {
		return false, errAdjOutSession
	}
	return true, nil
}
