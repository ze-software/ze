// Design: docs/architecture/core-design.md — peer run loop and session lifecycle
// Overview: peer.go — Peer struct, accessors, lifecycle API
// Related: peer_run.go — the run loop parks in holdAdminDown
// RFC: standards/rfc/short/rfc4486.md -- Section 4, Administrative Shutdown and Connection Rejected
// RFC: standards/rfc/short/rfc9003.md -- Section 2, Shutdown Communication

package reactor

import (
	"net"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/clock"
)

// AdminShutdown is the peer `shutdown` container (ze-bgp-conf.yang). Its zero
// value is a peer with no container, which is a legitimate state: the peer
// connects as usual.
type AdminShutdown struct {
	// Held is true when the container is present: the peer starts
	// administratively down and opens no session until `request peer
	// <selector> enable`.
	Held bool
	// Message is the RFC 9003 Shutdown Communication sent in the Cease when a
	// reload adds the container to a peer whose session is up. Empty sends the
	// Cease with no communication.
	Message string
}

// Disable holds the peer administratively down: it closes a running session
// with Cease, Administrative Shutdown and the given Shutdown Communication,
// and opens no session, outbound or inbound, until Enable. A peer that has no
// session is held all the same, so it does not connect until Enable.
//
// The flag and the session are read in one p.mu hold, and runOnce publishes a
// new session in a p.mu hold that reads the flag, so either this call sees the
// session and closes it, or runOnce sees the flag and abandons the attempt.
// Safe for concurrent use.
func (p *Peer) Disable(shutdownMsg string) error {
	p.mu.Lock()
	p.shutdownMessage = shutdownMsg
	p.adminDown.Store(true)
	p.interruptReadinessLocked()
	p.filterHeld = filterHeld{}
	p.endAddressWaitLocked()
	session := p.session
	second, _ := p.pending.(*incomingCandidate)
	p.mu.Unlock()
	p.wakeAdmin()

	if second != nil {
		p.shutDownHeldCandidate(second.session)
	}

	if session == nil {
		return nil
	}
	// RFC 4486 Section 4: "If a BGP speaker decides to administratively shut
	// down its peering with a neighbor, then the speaker SHOULD send a
	// NOTIFICATION message with the Error Code Cease and the Error Subcode
	// "Administrative Shutdown"."
	// RFC 9003 Section 2 (the communication is carried by sessionTeardown).
	return p.Teardown(message.NotifyCeaseAdminShutdown, shutdownMsg)
}

// shutDownHeldCandidate ends a second connection that waits for a filter's data
// beside the peer's session, as Disable ends that session: it would keep its
// slot for the whole wait, and the peer opens no session. Any other connection,
// the peer's own session included, is left to its owner. The caller MUST hold no
// lock.
func (p *Peer) shutDownHeldCandidate(session *Session) {
	p.mu.RLock()
	selected, shutdownMsg := p.session == session, p.shutdownMessage
	p.mu.RUnlock()
	if selected {
		return
	}
	session.shutDownHeld(shutdownMsg)
}

// Enable releases an administrative hold, so the peer connects straight away.
// Enabling a peer that is not held changes nothing. Safe for concurrent use.
func (p *Peer) Enable() {
	p.mu.Lock()
	p.shutdownMessage = ""
	p.dialFailure = peerDialFailure{}
	p.adminDown.Store(false)
	p.mu.Unlock()
	p.wakeAdmin()
}

// AdminDown reports whether the peer is held administratively down.
func (p *Peer) AdminDown() bool { return p.adminDown.Load() }

// wakeAdmin tells the run loop the hold changed. The channel holds one token,
// and a token already waiting carries the same news, so a full channel is not
// an error.
func (p *Peer) wakeAdmin() {
	select {
	case p.adminWake <- struct{}{}:
	default: // a wake is already pending
	}
}

// holdAdminDown parks the run loop while the peer is held administratively
// down, and returns when Enable released it or the peer stopped. The caller
// re-reads p.ctx.
//
// The wait is a blocking select, never a timer loop: a held peer costs nothing.
// An inbound connection is answered with Cease, Connection Rejected, because a
// peer that gets back in through its own retry is not held down at all.
func (p *Peer) holdAdminDown() {
	p.setState(PeerStateIdleHold)
	peerLogger().Info("peer held administratively down",
		"peer", p.settings.Address,
		"action", "request peer <selector> enable, or delete the peer shutdown container and commit",
	)
	for p.adminDown.Load() {
		select {
		case <-p.ctx.Done():
			return
		case <-p.adminWake:
		case <-p.inboundNotify:
			if inbound := p.takeInboundConnection(); inbound != nil {
				// RFC 4486 Section 4
				p.refuseHeldInbound(inbound, inboundRefusedShutdown)
			}
		}
	}
	p.setState(PeerStateConnecting)
	peerLogger().Info("peer administrative hold released", "peer", p.settings.Address)
}

// refuseHeldInbound refuses a connection that reached a held peer, and closes
// it. The administrative hold and the one that follows a prefix-limit teardown
// call it. The wait for a filter's data does not: it keeps the connection. The
// caller took inbound from the slot (takeInboundConnection) and MUST NOT hold
// p.mu: closing a candidate runs callbacks that take it.
//
// A candidate's Session owns its socket and can write a KEEPALIVE from a timer,
// so the Cease goes through that Session, whose write path admits one writer.
// The Session ends with the collision event, which is private to the candidate:
// the peer reads Connection Rejected. Any other connection has no writer yet,
// so the Cease is written to it directly. Both writes are bounded.
func (p *Peer) refuseHeldInbound(inbound inboundConnection, outcome inboundOutcome) {
	conn := inboundConn(inbound)
	p.reportInboundRefused(conn, outcome, nil)
	if candidate := inboundCandidate(inbound); candidate != nil {
		// RFC 4486 Section 4: "If a BGP speaker decides to disallow a BGP
		// connection (e.g., the peer is not configured locally) after the speaker
		// accepts a transport protocol connection, then the BGP speaker SHOULD send
		// a NOTIFICATION message with the Error Code Cease and the Error Subcode
		// "Connection Rejected"."
		// CloseWithNotification always answers nil: it logs a failed write itself.
		_ = candidate.session.CloseWithNotification(message.NotifyCease, message.NotifyCeaseConnectionRejected)
		candidate.retire()
	} else {
		// RFC 4486 Section 4
		tuneRefusedConnection(conn, p.Settings())
		rejectInboundConnection(conn, p.clock)
	}
	p.mu.Lock()
	p.collisionHandoff = false
	p.mu.Unlock()
}

// rejectInboundConnection answers a connection that reached a held peer
// (refuseHeldInbound), or one that Ze refuses before a Session takes it
// (refuseInbound). The neighbor can have gone already, so a NOTIFICATION that
// cannot be written is no fault to report. No Session may own conn: a Session's
// timers write to it too. The caller MUST NOT hold a lock.
//
// RFC 4486 Section 4: "If a BGP speaker decides to disallow a BGP connection
// (e.g., the peer is not configured locally) after the speaker accepts a
// transport protocol connection, then the BGP speaker SHOULD send a
// NOTIFICATION message with the Error Code Cease and the Error Subcode
// "Connection Rejected"."
//
// The write is bounded by the normal control-write maximum, as the collision
// refusal is (rejectConnectionCollision): a peer that connects and reads
// nothing cannot hold the calling goroutine for longer. The connection is closed
// whether or not the NOTIFICATION left.
func rejectInboundConnection(conn net.Conn, clk clock.Clock) {
	defer closeConnQuietly(conn)
	if err := conn.SetWriteDeadline(clk.Now().Add(fwdWriteDeadlineDefault)); err != nil {
		// A socket that refuses a deadline is already closed: there is no
		// peer left to tell, and an unbounded write must not be attempted.
		return
	}
	notif := &message.Notification{
		ErrorCode:    message.NotifyCease,
		ErrorSubcode: message.NotifyCeaseConnectionRejected,
	}
	// refuse-by-default: guards closeConnQuietly -- the rejected connection is closed immediately whether or not the Cease NOTIFICATION write succeeds
	if _, err := conn.Write(message.PackTo(notif, nil)); err != nil {
		peerLogger().Debug("connection rejected write failed", "error", err)
	}
}
