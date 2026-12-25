// RFC: standards/rfc/short/rfc4271.md — Section 6.8, connection collision detection
// RFC 4486 Section 4 -- see standards/rfc/short/rfc4486.md; admission refusal subcode.
// Design: docs/architecture/core-design.md — TCP accept and collision detection (RFC 4271 §6.8)
// Overview: reactor.go — BGP reactor event loop and peer management

package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"

	"github.com/ze-software/ze/internal/core/clock"

	"github.com/ze-software/ze/internal/component/bgp/fsm"
	"github.com/ze-software/ze/internal/component/bgp/message"
)

// handleConnection numbers conn now and serves it (serveConnection). It is for
// a caller that has one connection and no listener that numbered it.
func (r *Reactor) handleConnection(conn net.Conn) {
	r.serveConnection(conn, r.inboundArrivals.Add(1))
}

// serveConnection handles an incoming TCP connection. arrival is its number in
// the order of acceptance (Reactor.inboundArrivals).
// RFC 4271 §6.8: Connection collision detection.
//
// Architecture:
//
//	serveConnection()
//	├── OpenSent/OpenConfirm/Established → setPendingConnection() + go handlePendingCollision()
//	│                  └── independent Session/FSM reads OPEN → resolveIncoming()
//	│                       ├── Local wins → retain closing admission through refusal/retirement
//	│                       ├── Remote wins → transfer same Session/socket/OPEN receipt
//	│                       │                + retire incumbent before selected adoption
//	│                       └── OpenSent without known remote ID → continue both handshakes
//	└── Other states → normal acceptConnection()
func (r *Reactor) serveConnection(conn net.Conn, arrival uint64) {
	source := inboundSource(conn)
	r.routeInbound(conn, arrival, source, func() (*Peer, connectionCallback, inboundOutcome) {
		peer, cb := r.peerForConnection(conn, source)
		return peer, cb, inboundKept
	})
}

// handleConnectionWithContext handles an incoming TCP connection with listener context.
// listenerAddr is the local address the listener is bound to (peerForListener).
// It numbers conn now, as handleConnection does.
func (r *Reactor) handleConnectionWithContext(conn net.Conn, listenerAddr netip.Addr) {
	source := inboundSource(conn)
	r.routeInbound(conn, r.inboundArrivals.Add(1), source, func() (*Peer, connectionCallback, inboundOutcome) {
		return r.peerForListener(conn, source, listenerAddr)
	})
}

// inboundSource returns the address the neighbor connected from, or the zero
// Addr for a connection that is not TCP. No peer matches the zero Addr.
func inboundSource(conn net.Conn) netip.Addr {
	remote, ok := conn.RemoteAddr().(*net.TCPAddr)
	// refuse-by-default: guards peerForConnection -- no peer and no dynamic range holds the zero Addr, so a connection with no TCP address is refused
	if !ok {
		return netip.Addr{}
	}
	return remote.AddrPort().Addr().Unmap()
}

// inboundRouteAttempts bounds how often one connection is attributed. Each
// turn after the first needs a peer that was replaced or added while the
// connection was looked up, so a few turns cover a commit that follows
// another at once.
const inboundRouteAttempts = 8

// routeInbound gives an accepted connection to the peer that attribute names,
// or closes it and says why. attribute answers the peer with inboundKept, the
// peer with the refusal that applies to it, or no peer. arrival is the number
// the connection got when it was accepted (Reactor.inboundArrivals).
//
// RFC 4271 Section 8.2.1: "For each incoming connection, a state machine MUST be instantiated."
//
// RFC 4271 Section 8.2.2, of the Idle state: "In this state, BGP FSM refuses all incoming BGP connections for this peer."
// Idle is the one state that refuses, and a start ends it. Ze opens its
// listeners before it starts its peers, so it holds a connection that arrives
// in between (acceptOrReject), and the started peer answers it.
//
// A reconcile replaces a changed peer by removing it and then adding it. The
// neighbor is configured all that time, so a connection that finds no peer, or
// a peer on its way out, is attributed again once the replacement is in place.
// Closing it would reset a neighbor that did nothing wrong, and a neighbor
// that dials only once would never come back. One connection is refused after
// the wait: the one that was accepted before the TCP-MD5 settings the peer has
// now took effect (acceptedUnderAnotherPassword). The caller MUST NOT hold r.mu.
func (r *Reactor) routeInbound(conn net.Conn, arrival uint64, source netip.Addr, attribute func() (*Peer, connectionCallback, inboundOutcome)) {
	var left *Peer
	for range inboundRouteAttempts {
		if leaving, waited := r.awaitPeerReplacement(source, arrival); waited != inboundKept {
			r.refuseInbound(conn, leaving, waited, nil)
			return
		}
		generation := r.peerGeneration.Load()
		peer, cb, outcome := attribute()
		if peer != nil {
			if outcome != inboundKept {
				r.refuseInbound(conn, peer, outcome, nil)
				return
			}
			if peer == left {
				// Still in r.peers and still leaving: the daemon is stopping.
				r.refuseInbound(conn, peer, inboundPeerLeft, nil)
				return
			}
			if r.acceptedUnderAnotherPassword(peer, arrival) {
				r.refuseInbound(conn, peer, inboundRefusedPassword, nil)
				return
			}
			if r.acceptOrReject(conn, peer, cb) {
				return
			}
			left = peer
			continue
		}
		// The lookup and the replacement mark are two reads. A replacement
		// that began between them is still marked, and one that also ended
		// moved peerGeneration.
		if r.peerBeingReplaced(source) {
			continue
		}
		if r.peerGeneration.Load() != generation {
			continue
		}
		break
	}
	r.refuseInbound(conn, nil, inboundRefusedNoPeer, nil)
}

// peerForListener attributes a connection that arrived on the listener bound
// to listenerAddr. Static peers must match that declaration or a verified
// address of the same stored socket. Dynamic peers are already qualified by
// the accepted endpoint, which can differ from a wildcard declaration.
func (r *Reactor) peerForListener(conn net.Conn, source, listenerAddr netip.Addr) (*Peer, connectionCallback, inboundOutcome) {
	peer, cb := r.peerForConnection(conn, source)
	if peer == nil {
		return nil, nil, inboundRefusedNoPeer
	}

	settings := peer.Settings()

	// A dynamic template's endpoint is already checked. For a static peer,
	// generic TCP may have translated the original wildcard declaration; only
	// the existing socket can establish that its other declaration is eligible.
	if settings.IsDynamic {
		return peer, cb, inboundKept
	}
	if !settings.LocalAddress.IsValid() {
		return peer, cb, inboundKept
	}
	if r.sameTransportAddress(settings.LocalAddress, listenerAddr) == transportAddressSame {
		return peer, cb, inboundKept
	}
	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return peer, cb, inboundRefusedLocalAddress
	}
	if local == nil {
		return peer, cb, inboundRefusedLocalAddress
	}
	port := local.Port
	if r.peerListenPort(settings) != port {
		return peer, cb, inboundRefusedLocalAddress
	}
	r.mu.RLock()
	binding := r.listenerBindingForAddressPort(listenerAddr, port)
	match := binding.matches(r, settings.LocalAddress)
	r.mu.RUnlock()
	if match != transportAddressSame {
		return peer, cb, inboundRefusedLocalAddress
	}
	return peer, cb, inboundKept
}

// peerForConnection preserves configured static-peer attribution, then qualifies
// every dynamic admission and reuse by the accepted socket's actual local
// endpoint. It MUST supply that endpoint to tryCreateDynamicPeerAt before any
// member can be published. A caller receiving nil MUST close the connection.
// Thread-safe: peer lookup and creation acquire r.mu internally.
func (r *Reactor) peerForConnection(conn net.Conn, addr netip.Addr) (*Peer, connectionCallback) {
	r.mu.RLock()
	peer, exists := r.findPeerByAddr(addr)
	cb := r.connCallback
	r.mu.RUnlock()
	if exists {
		if !peer.Settings().IsDynamic {
			return peer, cb
		}
	}

	local, ok := conn.LocalAddr().(*net.TCPAddr)
	if !ok {
		return nil, nil
	}
	endpoint := local.AddrPort()
	endpoint = netip.AddrPortFrom(endpoint.Addr().Unmap(), endpoint.Port())
	peer = r.tryCreateDynamicPeerAt(addr, endpoint)
	if peer == nil {
		return nil, nil
	}
	// Read the callback again after creation or its existing-member race recheck.
	r.mu.RLock()
	cb = r.connCallback
	r.mu.RUnlock()
	return peer, cb
}

// handleListenerConnection numbers conn now and serves it as the listener bound
// to listenerAddr:port does (serveListenerConnection). It is for a caller that
// has one connection and no listener that numbered it.
func (r *Reactor) handleListenerConnection(conn net.Conn, listenerAddr netip.Addr, port int) {
	r.serveListenerConnection(conn, r.inboundArrivals.Add(1), listenerAddr, port)
}

// serveListenerConnection attributes an inbound connection that arrived on the
// listener bound to addr:port. arrival is its number in the order of acceptance
// (Reactor.inboundArrivals).
//
// The attribution is decided HERE, per connection, and not when the socket was
// created. A listener outlives the configuration it was born under. A reload can
// add a peer or a dynamic group that claims the same address and port. A socket
// carrying a peer key captured at birth would then serve every later connection
// under the departed configuration's peer.
//
// listenerPeerKey returns a key only while exactly one claimant owns the socket.
// The direct route below can therefore never take a connection from a claimant
// it was not opened for. Every other case attributes by remote IP, which is what
// the default-port listener has always done.
func (r *Reactor) serveListenerConnection(conn net.Conn, arrival uint64, listenerAddr netip.Addr, port int) {
	source := inboundSource(conn)
	r.routeInbound(conn, arrival, source, func() (*Peer, connectionCallback, inboundOutcome) {
		// listenerPeerKey answers the key of a peer that is the sole claimant
		// of the socket, so that peer takes the connection with no remote
		// address match. A peer with a TCP-MD5 password takes it that way only
		// from the address the password is bound to (passwordCoversSource). Any
		// other address is matched against the configured peers, like every
		// address on a shared socket.
		r.mu.RLock()
		sole := r.peers[r.listenerPeerKey(listenerAddr, port)]
		cb := r.connCallback
		r.mu.RUnlock()
		if sole != nil {
			if passwordCoversSource(sole.Settings(), source) {
				return sole, cb, inboundKept
			}
		}
		peer, cb, outcome := r.peerForListener(conn, source, listenerAddr)
		if outcome != inboundKept {
			return peer, cb, outcome
		}
		// RFC 2385 Section 2.0, of the key: "it must be known by both ends of the connection."
		// The password of this peer is on the sockets of its own port alone, so
		// this socket never asked the neighbor for it.
		if r.passwordOnAnotherPort(peer.Settings(), port) {
			return peer, cb, inboundRefusedLocalAddress
		}
		return peer, cb, inboundKept
	})
}

// listenerPeerKey returns the peer a listener on addr:port routes every inbound
// connection to, or the zero AddrPort when the listener MUST attribute by remote
// IP instead.
//
// A key is returned only when both hold:
//   - ownership is known and exactly one object in the configuration claims
//     that address and port, and it is a passive peer. listenerClaimants counts
//     a dynamic group too, because a group accepts on the same socket.
//   - the socket is not on the well-known BGP port. A peer that names no local
//     address gets no listener here at all: its inbound arrives on the daemon's
//     global socket, which attributes by remote IP (serveConnection). On port
//     179 that global socket and this one can both be bound, the specific
//     address wins, and a peer expecting the global one lands here.
//
// The test is the LISTEN port, not the peer's own Port. Port is the remote
// endpoint, the port Ze dials, and it says nothing about which socket an inbound
// connection arrived on. It was read here until 2026-09-06, when one field
// carried both endpoints (peer_settings.go).
//
// The direct route reads no remote address at all. A second claimant on
// the same socket would therefore be served under the first one's policy.
// Refusing the key is what stops that: the caller then attributes by remote IP
// and closes what it cannot match. For a peer with a TCP-MD5 password the
// caller MUST also check the remote address before it takes the direct route
// (serveListenerConnection).
// Must be called with r.mu held.
func (r *Reactor) listenerPeerKey(addr netip.Addr, port int) netip.AddrPort {
	count, only, known := r.listenerClaimants(addr, port)
	if !known {
		return netip.AddrPort{}
	}
	if count != 1 {
		return netip.AddrPort{}
	}
	if only == nil {
		return netip.AddrPort{}
	}
	if port == DefaultBGPPort {
		return netip.AddrPort{}
	}
	if r.hasWildcardDynamicGroupOnPort(port) {
		return netip.AddrPort{}
	}
	return only.PeerKey()
}

// hasWildcardDynamicGroupOnPort reports whether any passive dynamic group
// without a specific local address (auto-local or wildcard 0.0.0.0/::) accepts
// connections on port. Such a group relies on remote-IP attribution on every
// local address bound to that port, because a specific-address socket wins
// kernel delivery over a wildcard listener on the same port.
// Must be called with r.mu held.
func (r *Reactor) hasWildcardDynamicGroupOnPort(port int) bool {
	if port <= 0 {
		return false
	}
	if port > 65535 {
		return false
	}
	listenPort := uint16(port)
	for _, dg := range r.dynamicGroups {
		if dg.Settings == nil {
			continue
		}
		if !dg.Settings.Connection.IsPassive() {
			continue
		}
		localAddr := dg.Settings.LocalAddress.Unmap()
		if localAddr.IsValid() && !localAddr.IsUnspecified() {
			continue
		}
		if r.dynamicPeerAcceptsPort(dg.Settings, listenPort) {
			return true
		}
	}
	return false
}

// listenerClaimants reports how many configured objects need the binding at
// addr:port, and the settings of the single passive peer among them when there
// is exactly one claimant and no dynamic group. The final result says whether
// the count is known: an unreadable interface table leaves possible aliases
// unknown, so callers MUST NOT infer exclusive ownership or an unused socket.
//
// A claimant is a passive peer or dynamic group on this listen port whose local
// declaration identifies this stored socket or its actual endpoint. With no
// stored socket, only the supplied address is known. A dynamic group accepts
// connections nothing in the configuration names. That is why it opens a
// listener of its own (startMultiListeners), and why a listener it shares must
// attribute by remote IP.
// Must be called with r.mu held.
func (r *Reactor) listenerClaimants(addr netip.Addr, port int) (int, *PeerSettings, bool) {
	return r.listenerClaimantsForBinding(r.listenerBindingForAddressPort(addr, port))
}

// listenerClaimantsForBinding counts each configured claimant once across the
// declaration and observed endpoint of one stored socket. The caller MUST hold
// r.mu while constructing and counting the binding.
func (r *Reactor) listenerClaimantsForBinding(binding listenerBinding) (int, *PeerSettings, bool) {
	if binding.declarationErr != nil {
		return 0, nil, false
	}
	count := 0
	var only *PeerSettings
	for _, peer := range r.peers {
		s := peer.Settings()
		if !s.LocalAddress.IsValid() || !s.Connection.IsPassive() {
			continue
		}
		if r.peerListenPort(s) != binding.port {
			continue
		}
		match := binding.matches(r, s.LocalAddress)
		if match == transportAddressUnknown {
			return 0, nil, false
		}
		if match != transportAddressSame {
			continue
		}
		count++
		only = s
	}
	for _, dg := range r.dynamicGroups {
		if dg.Settings == nil || !dg.Settings.LocalAddress.IsValid() || !dg.Settings.Connection.IsPassive() {
			continue
		}
		if r.peerListenPort(dg.Settings) != binding.port {
			continue
		}
		match := binding.matches(r, dg.Settings.LocalAddress)
		if match == transportAddressUnknown {
			return 0, nil, false
		}
		if match != transportAddressSame {
			continue
		}
		count++
		only = nil
	}
	if count != 1 {
		return count, nil, true
	}
	return count, only, true
}

// acceptOrReject admits incoming connections and reserves their collision exchange.
// It reports whether conn has an owner: the peer, its session, or a refusal
// that closed it and said why. It answers false when the peer is leaving
// r.peers, and then conn is open and still the caller's (routeInbound).
//
// A peer that the start barrier still holds, or whose run loop is between two
// sessions, keeps conn in its inbound slot for its next session. The loop
// turns again only when the peer published a new session while conn was on its
// way to that slot, so it ends with the peer's session changes.
func (r *Reactor) acceptOrReject(conn net.Conn, peer *Peer, cb connectionCallback) bool {
	settings := peer.Settings()

	if cb != nil {
		cb(conn, settings)
		return true
	}

	// Reject inbound if passive bit is not set (active-only peer).
	if !settings.Connection.IsPassive() {
		r.refuseInbound(conn, peer, inboundRefusedNotAccepted, nil)
		return true
	}

	for {
		// RFC 4271 Section 8.2.2, including Established: "the second
		// connection SHALL be tracked until it sends an OPEN message".
		// Section 6.8 chooses the loser only after that OPEN arrives.
		state := peer.SessionState()
		held := false
		tried := peer.currentSession()
		if tried != nil {
			held = tried.holdsOpen()
		}
		if held {
			return r.trackSecondConnection(conn, peer, settings)
		}
		// Only the states that follow a sent OPEN track a second connection.
		//exhaustive:ignore
		switch state {
		case fsm.StateOpenSent, fsm.StateOpenConfirm, fsm.StateEstablished:
			return r.trackSecondConnection(conn, peer, settings)
		}

		// Accept connection on peer's session.
		err := peer.acceptConnection(conn)
		if err == nil {
			return true
		}
		if errors.Is(err, errCollisionHandoff) {
			r.refuseInbound(conn, peer, inboundRefusedHandoff, nil)
			return true
		}
		// If the session can't accept right now, buffer the connection for the
		// next runOnce() cycle instead of closing it. This handles the race
		// where the remote reconnects faster than our session teardown:
		// - ErrNotConnected: session is nil (not yet created or already cleaned up)
		// - ErrSessionTearingDown: session is shutting down
		// - ErrAlreadyConnected: session still has stale conn ref from previous connection
		if !sessionTakesNextConnection(err) {
			r.refuseInbound(conn, peer, inboundRefusedAcceptFailed, err)
			return true
		}
		outcome := peer.setInboundConnection(conn)
		if outcome == inboundPeerLeft {
			return false
		}
		if outcome != inboundKept {
			r.refuseInbound(conn, peer, outcome, nil)
			return true
		}
		if !peer.reclaimInbound(conn, tried) {
			return true
		}
	}
}

// sessionTakesNextConnection reports whether err, from acceptConnection, says
// only that the peer has no session free for a connection now.
func sessionTakesNextConnection(err error) bool {
	if errors.Is(err, ErrNotConnected) {
		return true
	}
	if errors.Is(err, ErrSessionTearingDown) {
		return true
	}
	return errors.Is(err, ErrAlreadyConnected)
}

// trackSecondConnection reserves the collision exchange of a connection that
// arrived while the peer already has one past the TCP handshake. Its answer is
// acceptOrReject's.
func (r *Reactor) trackSecondConnection(conn net.Conn, peer *Peer, settings *PeerSettings) bool {
	err := peer.setPendingConnection(conn)
	if err == nil {
		go r.handlePendingCollision(peer, conn)
		return true
	}
	if errors.Is(err, errCollisionHandoff) {
		r.refuseInbound(conn, peer, inboundRefusedHandoff, nil)
		return true
	}
	if errors.Is(err, ErrSessionTearingDown) {
		return false
	}
	// RFC 4271 Section 6.8 compares BGP Identifiers "Upon receipt of an OPEN
	// message", and one second connection at a time is in that exchange
	// (setPendingConnection). This one is refused before any OPEN, for want of
	// a place and not as a collision loser.
	peer.reportInboundRefused(conn, inboundRefusedComparing, nil)
	r.rejectConnectionAdmissionWithSettings(conn, settings)
	return true
}

// closeConnQuietly closes a connection, logging any error at debug level.
func closeConnQuietly(conn net.Conn) {
	// refuse-by-default: guards rejectPendingConnection -- best-effort close of a rejected or unaccepted socket where nothing remains to undo
	if err := conn.Close(); err != nil {
		reactorLogger().Debug("close connection", "error", err)
	}
}

// tuneRefusedConnection applies the transport settings of the peer to a
// connection that Ze refuses. It MUST run before the NOTIFICATION is written: a
// neighbor with GTSM drops a message that carries the default TTL. A setting
// that the kernel refuses is reported, and the message is still worth sending.
func tuneRefusedConnection(conn net.Conn, settings *PeerSettings) {
	tcp, ok := conn.(*net.TCPConn)
	if !ok {
		return
	}
	if err := tuneTCPConnectionForSettings(tcp, settings); err != nil {
		reportPendingRefusalFailure(conn, "tune TCP admission-refusal settings", err)
	}
}

// rejectConnectionAdmissionWithSettings tells the neighbor of a configured peer
// Cease, Connection Rejected, and closes conn. It reports a message that could
// not be sent (rejectPendingConnection).
func (r *Reactor) rejectConnectionAdmissionWithSettings(conn net.Conn, settings *PeerSettings) {
	tuneRefusedConnection(conn, settings)
	// RFC 4486 Section 4: "If a BGP speaker decides to disallow a BGP
	// connection (e.g., the peer is not configured locally) after the speaker
	// accepts a transport protocol connection, then the BGP speaker SHOULD send
	// a NOTIFICATION message with the Error Code Cease and the Error Subcode
	// "Connection Rejected"."
	rejectPendingConnection(conn, r.clock, message.NotifyCeaseConnectionRejected)
}

// rejectConnectionCollision sends NOTIFICATION Cease/Connection Collision (6/7)
// and closes the connection, bounded by the normal control-write maximum.
// RFC 4271 Section 6.8 requires Cease for this OPEN-bearing collision loser.
func rejectConnectionCollision(conn net.Conn, clk clock.Clock) {
	rejectPendingConnection(conn, clk, message.NotifyCeaseConnectionCollision)
}

// rejectPendingConnection bounds a refusal on a connection with no Session
// writer. OPEN decode errors retain their own code before collision resolution.
// It MUST close conn after every outcome; reportPendingRefusalFailure reports
// write failures but leaves that ownership here.
func rejectPendingConnection(conn net.Conn, clk clock.Clock, subcode uint8) {
	defer closeConnQuietly(conn)
	if err := conn.SetWriteDeadline(clk.Now().Add(fwdWriteDeadlineDefault)); err != nil {
		reportPendingRefusalFailure(conn, "set write deadline", err)
		return
	}
	notif := &message.Notification{
		ErrorCode:    message.NotifyCease,
		ErrorSubcode: subcode,
	}
	data := message.PackTo(notif, nil)
	if _, err := conn.Write(data); err != nil {
		reportPendingRefusalFailure(conn, "write NOTIFICATION", err)
	}
}

// PausePeer pauses reading from a specific peer's session.
// Returns ErrPeerNotFound if the peer address is unknown.
func (r *Reactor) PausePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error {
	return r.peerReadControl(ctx, addr, owner, connection, true)
}

// ResumePeer resumes reading from a specific peer's session.
// Returns ErrPeerNotFound if the peer address is unknown.
func (r *Reactor) ResumePeer(ctx context.Context, addr netip.Addr, owner, connection uint64) error {
	return r.peerReadControl(ctx, addr, owner, connection, false)
}

// peerReadControl resolves an original owner before touching any Session. The
// reactor and peer locks keep that original map entry and physical session
// current until Pause/Resume finishes. An address is only a constraint beside
// numeric identity. The explicit zero pair retains operator address selection.
func (r *Reactor) peerReadControl(ctx context.Context, addr netip.Addr, owner, connection uint64, pause bool) error {
	if owner == 0 {
		if connection != 0 {
			return errors.New("physical peer flow control requires its original peer-owner")
		}
	} else {
		if connection == 0 {
			return errors.New("physical peer flow control requires its original connection-id")
		}
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	var original *Peer
	if owner == 0 {
		_, peer, ok := r.findPeerKeyByAddr(addr)
		if !ok {
			return ErrPeerNotFound
		}
		original = peer
	} else {
		for key, peer := range r.peers {
			if peer.sourceOwner != owner {
				continue
			}
			if key.Addr() != addr {
				continue
			}
			original = peer
			break
		}
		if original == nil {
			return errors.New("physical peer flow control refused: the original peer owner is no longer present")
		}
	}
	original.mu.RLock()
	defer original.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	session := original.session
	if owner != 0 {
		if original.stopping.Load() {
			return errors.New("physical peer flow control refused: the original peer is stopping")
		}
		if session == nil {
			return errors.New("physical peer flow control refused: the original physical session has ended")
		}
		if session.connectionID != connection {
			return errors.New("physical peer flow control refused: the original physical connection was replaced")
		}
	}
	if session == nil {
		return nil
	} // Explicit unbound operator form keeps its historical no-active-session no-op.
	return session.peerReadControl(ctx, pause)
}

// pauseAllReads pauses reading from all peers' sessions.
func (r *Reactor) pauseAllReads() {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, peer := range r.peers {
		peer.pauseReading()
	}
}

// resumeAllReads resumes reading from all peers' sessions.
func (r *Reactor) resumeAllReads() {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, peer := range r.peers {
		peer.resumeReading()
	}
}
