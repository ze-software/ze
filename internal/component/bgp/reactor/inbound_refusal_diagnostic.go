// Design: docs/architecture/behavior/peer-lifecycle.md -- what a refused inbound connection tells the operator
// Related: reactor_connection.go -- routeInbound and acceptOrReject, which refuse a connection
// Related: peer_connection.go -- setInboundConnection, the outcomes of the inbound slot
// Related: log_window.go -- the window that bounds these lines
// Related: register_inbound_refusal.go -- metadata and recent-event registration for this code
// Related: peer_replacement_password.go -- the connections refused for their TCP-MD5 password

package reactor

import (
	"net"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const codeInboundRefused = "doctor-bgp-inbound-refused"
const inboundRefusalShowFix = "ze show bgp peer"

// The next step after a refusal for the password is on the neighbor, whose
// commands Ze does not know. Neither text carries a password.
const inboundPasswordSetFix = "on the neighbor, set the TCP-MD5 password that this peer has under connection md5"
const inboundPasswordRemovedFix = "on the neighbor, remove the TCP-MD5 password for this session"

// inboundRefusalInterval is the shortest time between two lines about one
// peer, and between two lines about connections no peer answers. The
// remote side decides how often it connects, so it must not decide how often
// Ze logs. Each line carries the number of refusals the window swallowed.
const inboundRefusalInterval = time.Minute

// inboundOutcome is what became of one accepted connection.
type inboundOutcome uint8

const (
	inboundUnspecified inboundOutcome = iota
	// inboundKept: the peer or its session owns the connection now.
	inboundKept
	// inboundPeerLeft: the peer is leaving r.peers and took nothing. The
	// connection stays open and the caller still owns it.
	inboundPeerLeft
	// The rest are refusals.
	inboundRefusedNoPeer
	inboundRefusedLocalAddress
	inboundRefusedNotAccepted
	inboundRefusedHandoff
	inboundRefusedComparing
	inboundRefusedOpenTooLarge
	inboundRefusedSuperseded
	// inboundRefusedHeldDown: a prefix limit holds the peer.
	inboundRefusedHeldDown
	// inboundRefusedShutdown: the operator holds the peer.
	inboundRefusedShutdown
	// inboundRefusedPassword: the connection was accepted before the TCP-MD5
	// settings the peer has now were on the listening socket
	// (recordPasswordChangeLocked). The password itself can be the same: the
	// peer moved to another port, or was removed and added by two operations.
	inboundRefusedPassword
	// inboundRefusedAddressAbsent: the peer waits for its local address
	// (awaitLocalAddress).
	inboundRefusedAddressAbsent
	inboundRefusedAcceptFailed
)

// why says, for the operator, why a connection ended with this outcome.
func (o inboundOutcome) why() string {
	switch o {
	case inboundRefusedNoPeer:
		return "no configured peer or dynamic group accepts a connection from this address here"
	case inboundRefusedLocalAddress:
		return "the connection arrived on another local address or port than the one configured for this peer"
	case inboundRefusedNotAccepted:
		return "this peer is configured to connect only, with connection local accept false"
	case inboundRefusedHandoff:
		return "another connection from this peer was already selected for the next session"
	case inboundRefusedComparing:
		return "Ze has not finished with another connection that this peer opened beside its session"
	case inboundRefusedOpenTooLarge:
		return "this peer is held because its OPEN message is too large"
	case inboundRefusedSuperseded:
		return "this peer opened a later connection while its new configuration was applied, and Ze kept that one"
	case inboundRefusedHeldDown, inboundRefusedShutdown:
		return "this peer is held down"
	case inboundRefusedPassword:
		return "Ze accepted the connection before the TCP-MD5 settings of this peer took effect"
	case inboundRefusedAddressAbsent:
		return "no interface of this router has the local address configured for this peer"
	case inboundRefusedAcceptFailed:
		return "the session could not take the connection"
	case inboundPeerLeft:
		return "this peer is being removed"
	case inboundUnspecified, inboundKept:
	}
	panic("BUG: inbound outcome is not a refusal")
}

// isFault reports whether a refusal by a configured peer is a fault, which
// `show errors` then names. Four are not: the operator asked for a peer that
// only connects and for a peer that is shut down, the neighbor itself replaced
// the superseded connection, and a peer without its local address already shows
// address-wait and gets its own doctor finding (addressWaitFinding).
func (o inboundOutcome) isFault() bool {
	// Only the refusals that are no fault are named.
	//exhaustive:ignore
	switch o {
	case inboundRefusedNotAccepted, inboundRefusedShutdown, inboundRefusedSuperseded, inboundRefusedAddressAbsent:
		return false
	}
	return true
}

// tellsNeighbor reports whether the neighbor is told Cease, Connection Rejected
// before a connection with this outcome closes. Two outcomes close it with no
// message:
//   - inboundRefusedAcceptFailed: a Session had the connection and can have
//     written to it, so a message could follow half of another one.
//   - inboundPeerLeft: the peer is still on its way out after every new lookup,
//     so the daemon is stopping, and a stop can owe silence (StopForRestart).
func (o inboundOutcome) tellsNeighbor() bool {
	// Only the refusals that stay silent are named.
	//exhaustive:ignore
	switch o {
	case inboundRefusedAcceptFailed, inboundPeerLeft:
		return false
	}
	return true
}

// inboundRefusalFix returns the operator's next step after a refusal.
func (p *Peer) inboundRefusalFix(outcome inboundOutcome) string {
	if outcome != inboundRefusedPassword {
		return peerShowFix(p.peerAddrLabel())
	}
	if !p.Settings().Connection.IsPassive() {
		// Nothing the neighbor does gets it a connection here.
		return peerShowFix(p.peerAddrLabel())
	}
	if p.Settings().MD5Key == "" {
		return inboundPasswordRemovedFix
	}
	if p.passwordMoveFix != "" {
		return p.passwordMoveFix
	}
	return inboundPasswordSetFix
}

// inboundMovedFix is the next step for a neighbor that has the right TCP-MD5
// password and connected to the endpoint the peer had before. local is the zero
// Addr for a peer that names no local address. That one and a wildcard name no
// address to dial, so the text gives the port alone. An interface zone means
// nothing on the neighbor, so it is left out.
func inboundMovedFix(local netip.Addr, port int) string {
	named := local.IsValid()
	if local.IsUnspecified() {
		named = false
	}
	var fix textbuf.Buffer
	fix.Str("on the neighbor, connect to ")
	if named {
		fix.Addr(local.WithZone("")).Byte(' ')
	}
	return fix.Str("port ").Int(int64(port)).Str(", as this peer is configured now").String()
}

// reportInboundRefused tells the operator that Ze closed, or is about to
// close, a connection from this configured peer before a session took it. One
// line per peer in each inboundRefusalInterval, with one event when the refusal
// is a fault (isFault). cause is nil when the outcome says it all. It closes
// nothing and takes no lock.
//
// A refusal for the password is outside that interval, because it is the one
// sign the operator gets: the kernel drops the neighbor's next attempts and
// tells Ze nothing. The neighbor cannot repeat it at will: each change of the
// password refuses only connections that were accepted before it.
func (p *Peer) reportInboundRefused(conn net.Conn, outcome inboundOutcome, cause error) {
	var suppressed uint64
	if outcome != inboundRefusedPassword {
		var emit bool
		emit, suppressed = p.inboundRefusals.allow(p.clock.Now().UnixNano(), inboundRefusalInterval)
		if !emit {
			return
		}
	}
	remote := conn.RemoteAddr().String()
	fix := p.inboundRefusalFix(outcome)
	why := outcome.why()
	if cause != nil {
		why += ": " + cause.Error()
	}
	reactorLogger().Warn("a connection from a configured BGP peer was closed before its session started",
		"peer", p.peerAddrLabel(), "remote", remote, "reason", why,
		"suppressed", suppressed, "code", codeInboundRefused, "fix", fix)
	if !outcome.isFault() {
		return
	}
	report.RaiseErrorFix(reportSourceBGP, codeInboundRefused, p.peerAddrLabel(),
		report.FitMessage("BGP connection from "+remote+" closed before its session started: "+why), fix)
}

// reportUnknownInbound tells the operator that Ze closed a connection no
// configured peer answers. One window serves every such address, so a scan of
// the BGP port costs one line in each inboundRefusalInterval and no event.
func (r *Reactor) reportUnknownInbound(conn net.Conn, outcome inboundOutcome) {
	emit, suppressed := r.unknownInbound.allow(r.clock.Now().UnixNano(), inboundRefusalInterval)
	if !emit {
		return
	}
	reactorLogger().Warn("a BGP connection was closed: no session can answer it",
		"remote", conn.RemoteAddr().String(), "local", conn.LocalAddr().String(),
		"reason", outcome.why(), "suppressed", suppressed,
		"code", codeInboundRefused, "fix", inboundRefusalShowFix)
}

// refuseInbound closes conn, which the caller owns, and says why: to the
// operator, and to the neighbor (tellsNeighbor). peer is nil when no configured
// peer answers the address. A reactor that is stopping says nothing: its stop is
// already logged, and every connection it still holds ends the same way. The
// caller MUST NOT hold r.mu, nor the lock of a peer.
//
// The neighbor is told Cease, Connection Rejected. Writing there is safe: no OPEN
// was sent on the connection, so its send buffer is empty and it has no other
// writer. It also has this goroutine to itself, so a neighbor that reads nothing
// holds up no commit and no other connection.
//
// The neighbor can have gone already, so a message that cannot be written is no
// fault. A refusal for the password is the exception and is reported: the kernel
// drops the neighbor's next attempts, so this message was its one chance to read
// the reason.
func (r *Reactor) refuseInbound(conn net.Conn, peer *Peer, outcome inboundOutcome, cause error) {
	r.mu.RLock()
	stopping := r.stopping
	r.mu.RUnlock()
	if stopping {
		closeConnQuietly(conn)
		return
	}
	// RFC 4486 Section 4: "If a BGP speaker decides to disallow a BGP
	// connection (e.g., the peer is not configured locally) after the speaker
	// accepts a transport protocol connection, then the BGP speaker SHOULD send
	// a NOTIFICATION message with the Error Code Cease and the Error Subcode
	// "Connection Rejected"."
	if peer == nil {
		// No peer, so no transport settings to apply.
		r.reportUnknownInbound(conn, outcome)
		rejectInboundConnection(conn, r.clock)
		return
	}
	peer.reportInboundRefused(conn, outcome, cause)
	if !outcome.tellsNeighbor() {
		closeConnQuietly(conn)
		return
	}
	if outcome == inboundRefusedPassword {
		r.rejectConnectionAdmissionWithSettings(conn, peer.Settings())
		return
	}
	tuneRefusedConnection(conn, peer.Settings())
	rejectInboundConnection(conn, r.clock)
}
