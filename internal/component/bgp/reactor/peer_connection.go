// Design: docs/architecture/core-design.md — BGP peer connection management and collision resolution
// Overview: peer.go — Peer struct and FSM state machine

package reactor

import (
	"errors"
	"fmt"
	"net"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
)

// errCollisionHandoff means the single selected inbound reservation is
// occupied. No independent Session or OPEN exists for a later arrival.
var errCollisionHandoff = errors.New("collision winner already waiting for the next session")

// acceptConnection accepts an incoming TCP connection for this peer.
// Used by the reactor to hand incoming connections to passive peers.
func (p *Peer) acceptConnection(conn net.Conn) error {
	p.mu.RLock()
	if p.collisionHandoff {
		p.mu.RUnlock()
		return errCollisionHandoff
	}
	session := p.session
	if session == nil {
		p.mu.RUnlock()
		return ErrNotConnected
	}
	// Raised before releasing p.mu so holdsConnection never observes a gap
	// between p.session lookup and Session.Accept installing the transport.
	p.inboundAccepts.Add(1)
	p.mu.RUnlock()
	defer p.inboundAccepts.Add(-1)

	return session.Accept(conn)
}

// consumeInbound empties the inbound slot into session, which runOnce has just
// published. It answers the receipt of a collision winner, which runOnce adopts
// once delivery runs, and nil for both when session took the connection itself
// or none waited. A connection session refused is closed and reported, and the
// error ends the cycle, unless session already runs on another one.
func (p *Peer) consumeInbound(session *Session) (openIncoming *candidateOpen, readyIncoming *candidateReady, err error) {
	// Raised before the slot is emptied, so holdsConnection finds the connection
	// in one place or the other.
	p.inboundAccepts.Add(1)
	defer p.inboundAccepts.Add(-1)

	inbound := p.takeInboundConnection()
	if inbound == nil {
		return nil, nil, nil
	}
	var refusal error
	switch arrival := inbound.(type) {
	case *incomingSocket:
		refusal = session.Accept(arrival.conn)
	case *bufferedIncoming:
		refusal = session.acceptWithOpen(arrival.conn, arrival.open, arrival.wire)
	case *candidateOpen:
		openIncoming = arrival
	case *candidateReady:
		readyIncoming = arrival
	}
	if inboundCandidate(inbound) == nil {
		p.mu.Lock()
		p.collisionHandoff = false
		p.mu.Unlock()
	}
	if refusal == nil {
		return openIncoming, readyIncoming, nil
	}
	refused := inboundConn(inbound)
	if !p.stopping.Load() {
		p.reportInboundRefused(refused, inboundRefusedAcceptFailed, refusal)
	}
	closeConnQuietly(refused)
	if errors.Is(refusal, ErrAlreadyConnected) {
		return nil, nil, nil
	}
	return nil, nil, fmt.Errorf("accepting buffered connection: %w", refusal)
}

// currentSession returns the peer's live session under p.mu, or nil when the peer
// has none: it has never connected, or its run loop is between sessions.
//
// The reload path uses it to take the swap-or-restart decision against what the
// running session actually negotiated (peer_settings_negotiation.go). A nil result
// is the honest answer that there is no negotiation to preserve, which restarts.
func (p *Peer) currentSession() *Session {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.session
}

// SessionState returns the current FSM state of the session.
// Returns StateIdle if no session exists.
func (p *Peer) SessionState() fsm.State {
	p.mu.RLock()
	session := p.session
	p.mu.RUnlock()

	if session == nil {
		return fsm.StateIdle
	}
	return session.State()
}

// setPendingConnection queues an incoming connection for collision resolution.
// RFC 4271 Sections 6.8 and 8.2.2: retain the second connection until OPEN.
// Returns error if there's already a pending connection.
func (p *Peer) setPendingConnection(conn net.Conn) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.incomingClosed {
		return ErrSessionTearingDown
	}
	if p.stopping.Load() {
		return ErrSessionTearingDown
	}
	if p.pending != nil {
		return errors.New("pending connection already exists")
	}
	if p.collisionHandoff {
		return errCollisionHandoff
	}
	p.pending = &pendingSocket{conn: conn}
	return nil
}

// clearPendingConnection clears any pending connection.
func (p *Peer) clearPendingConnection() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pending = nil
}

// setInboundConnection stores a connection that arrived between sessions.
// An already-selected collision winner takes precedence over a later arrival.
//
// It answers inboundKept when the slot owns conn. With any other answer conn is
// open and still the caller's.
//
// The caller MUST close a refused conn (refuseInbound). It is not refused here,
// because the neighbor is told why, and that write MUST NOT hold p.mu.
//
// A peer that is stopping stores nothing, because no run loop will take the
// connection and no cleanup will close it. It answers inboundPeerLeft then. That
// is the accept that looked the peer up just before it was removed or the daemon
// stopped (Peer.Stop, takeUnstartedInbound). The neighbor can still be
// configured, because a reconcile replaces a peer by removing it first, so the
// caller looks the peer up again (routeInbound).
func (p *Peer) setInboundConnection(conn net.Conn) inboundOutcome {
	p.mu.Lock()
	if p.stopping.Load() {
		p.mu.Unlock()
		return inboundPeerLeft
	}
	if p.collisionHandoff {
		p.mu.Unlock()
		return inboundRefusedHandoff
	}
	if p.cancel == nil {
		if p.openTooLarge.Load() != nil {
			p.mu.Unlock()
			return inboundRefusedOpenTooLarge
		}
	}
	old := p.storeInboundLocked(&incomingSocket{conn: conn})
	p.mu.Unlock()
	if old != nil {
		discardInbound(old)
	}
	return inboundKept
}

// reclaimInbound takes conn back out of the inbound slot when the peer
// published a session since the caller offered conn to tried, and reports
// whether it did. The caller MUST then offer conn again.
//
// runOnce empties the slot once, right after it publishes its session, and a
// passive session waits for a connection without reading the slot. A
// connection stored after that would stay open with no reader until the
// neighbor gave up. Safe for concurrent use.
func (p *Peer) reclaimInbound(conn net.Conn, tried *Session) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session == nil {
		return false // The next runOnce empties the slot after it publishes.
	}
	if p.session == tried {
		return false // This session ends first, and the next runOnce takes it.
	}
	if inboundConn(p.inbound) != conn {
		return false // runOnce took it, or a later arrival displaced it.
	}
	p.inbound = nil
	select {
	case <-p.inboundNotify:
	default: // The run loop already consumed the wakeup.
	}
	return true
}

// storeInboundLocked transfers ownership into the single inbound slot.
// Caller MUST hold p.mu and close the returned displaced socket after unlocking.
func (p *Peer) storeInboundLocked(inbound inboundConnection) inboundConnection {
	old := p.inbound
	p.inbound = inbound
	select {
	case p.inboundNotify <- struct{}{}:
	default: // A wakeup for this slot is already pending.
	}
	return old
}

// takeInboundConnection transfers and clears the slot atomically, but MUST NOT
// release the collision reservation. The caller MUST accept or close its socket
// and clear collisionHandoff under p.mu only after receipt installation finishes.
//
// The wakeup leaves with the connection it announced. Left behind, it would end
// the backoff after this connection failed, although nothing new had arrived.
func (p *Peer) takeInboundConnection() inboundConnection {
	p.mu.Lock()
	defer p.mu.Unlock()
	inbound := p.inbound
	p.inbound = nil
	select {
	case <-p.inboundNotify:
	default: // The run loop already consumed the wakeup.
	}
	return inbound
}

// hasPendingConnection reports an undecided incoming exchange. A decided
// loser retains the admission gate through its refusal and joined retirement.
func (p *Peer) hasPendingConnection() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	switch p.pending.(type) {
	case *pendingSocket, *incomingCandidate:
		return true
	case nil, *closingIncoming:
		return false
	}
	return false
}

// finishCollisionHandoff runs outside p.mu because closing can invoke a Peer
// callback. Publishing the winner MUST precede this call, so runOnce cannot
// miss it when retirement wakes the reconnect loop.
func (p *Peer) finishCollisionHandoff(session *Session, conn net.Conn, remoteID uint32) {
	if session.closeHeldForCollision() {
		return
	}
	// An OPEN or Event 12 may have won while the inbound was published.
	// Re-ask Section 6.8 rather than closing a now-preferred connection.
	accept, closeExisting := session.detectCollision(remoteID)
	if accept && closeExisting {
		if session.State() == fsm.StateEstablished && session.peerAdvertisedGRFamilies() {
			// RFC 4724 Section 4.2: "\"Acting accordingly\" in this context means that the previous TCP session MUST be closed, and the new one retained."
			// RFC 4724 Section 4.2: "Since the previous connection is considered to be terminated, no NOTIFICATION message should be sent -- the previous TCP session is simply closed."
			session.closeConn()
			return
		}
		// refuse-by-default: guards Session.CloseWithNotification -- the losing session is already being retired for collision resolution even if the peer dropped TCP first
		if err := session.CloseWithNotification(message.NotifyCease, message.NotifyCeaseConnectionCollision); err != nil {
			sessionLogger().Debug("collision close failed", "error", err)
		}
		return
	}
	p.mu.Lock()
	if inboundConn(p.inbound) != conn {
		// runOnce already owns it; only that owner may close it now.
		p.mu.Unlock()
		return
	}
	arrival := p.inbound
	p.inbound = nil
	p.collisionHandoff = false
	select {
	case <-p.inboundNotify:
	default: // The run loop may already have consumed the wakeup.
	}
	p.mu.Unlock()
	// Unlike the OPEN-less held loser, this connection already sent OPEN.
	// RFC 4271 Section 6.8 requires Cease; no Peer lock is held while writing.
	if candidate := inboundCandidate(arrival); candidate != nil {
		_ = candidate.session.CloseWithNotification(message.NotifyCease, message.NotifyCeaseConnectionCollision)
		candidate.retire()
	} else {
		rejectConnectionCollision(conn, p.clock)
	}
}
