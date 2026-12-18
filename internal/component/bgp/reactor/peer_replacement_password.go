// Design: docs/architecture/behavior/peer-lifecycle.md -- a connection accepted under another TCP-MD5 password
// RFC: standards/rfc/short/rfc2385.md -- Section 2.0, the key is known by both ends of the connection
// RFC: standards/rfc/short/rfc4486.md -- Section 4, Cease with Connection Rejected
// Related: peer_replacement.go -- the mark that names the peer being replaced
// Related: reactor_connection.go -- routeInbound and serveListenerConnection, which refuse the connection
// Related: reactor.go -- listenSettingsLocked, the passwords a listening socket is opened with
// Related: reactor_peers.go -- addPeerLocked, which records the change
// Related: peer_inbound_held.go -- handHeldInbound, the same check on a connection the old peer held

package reactor

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/network"
)

// listenPassword is the TCP-MD5 password a listening socket holds for one
// neighbor, and the socket: a password is on the sockets of the peer's own
// listen port alone. The zero value is no password: the kernel then accepts an
// unsigned connection from that neighbor. Two values of one neighbor that are
// equal name sockets that admit the same connections. It holds a secret and
// MUST NOT reach a log line or a message.
type listenPassword struct {
	password string
	// local is the address the peer listens on, or the zero Addr for a peer
	// that names none, and port is the port it listens on.
	local netip.Addr
	port  int
}

// passwordAddress returns the address of a neighbor as the kernel compares it
// when it looks a TCP-MD5 password up. A password is installed for the peer's
// own address (md5PeersForListener), and the kernel option carries no zone.
func passwordAddress(neighbor netip.Addr) netip.Addr {
	return neighbor.Unmap().WithZone("")
}

// passwordCoversSource reports whether the kernel checked a connection from
// source, on a socket that is opened for a peer with these settings, against
// that peer's TCP-MD5 password. It is true for a peer with no password: there
// is nothing to check.
//
// RFC 2385 Section 2.0, of the key: "it must be known by both ends of the connection."
// Linux drops an unsigned segment only from an address that the socket holds a
// key for. It accepts an unsigned connection from any other address, and the
// sender has then proved nothing.
func passwordCoversSource(settings *PeerSettings, source netip.Addr) bool {
	if settings.MD5Key == "" {
		return true
	}
	return passwordAddress(source) == passwordAddress(settings.Address)
}

// passwordOnAnotherPort reports whether a connection that a socket on port
// accepted reached a peer whose TCP-MD5 password is on the sockets of another
// port, so that the kernel never asked its sender for the password. A dynamic
// member is left out: tryCreateDynamicPeerAt already compared the port.
func (r *Reactor) passwordOnAnotherPort(settings *PeerSettings, port int) bool {
	if settings.IsDynamic {
		return false
	}
	if settings.MD5Key == "" {
		return false
	}
	return r.peerListenPort(settings) != port
}

// listenPasswordOf returns what a listening socket opened for a peer with
// these settings holds for it.
func (r *Reactor) listenPasswordOf(settings *PeerSettings) listenPassword {
	if settings.MD5Key == "" {
		return listenPassword{}
	}
	return listenPassword{
		password: settings.MD5Key,
		local:    settings.LocalAddress.Unmap(),
		port:     r.peerListenPort(settings),
	}
}

// leftPasswordLocked returns the password the listening sockets held for
// address until now: that of the peer being replaced there. It stays true when
// a socket is opened again during the replacement, because that socket gets the
// password of the peer that left (listenSettingsLocked). It is no password
// when no peer is being replaced: a socket can still hold one that an earlier
// commit left there, and listenerPasswordStaleLocked looks at the socket for
// that. A dynamic member counts as no password too: the password of a group is
// on no listening socket when its neighbor first connects, so nothing says that
// a connection was signed. The caller MUST hold r.mu.
func (r *Reactor) leftPasswordLocked(address netip.Addr) listenPassword {
	replacement := r.replacementForLocked(address)
	if replacement == nil {
		return listenPassword{}
	}
	if replacement.leaving == nil {
		return listenPassword{}
	}
	settings := replacement.leaving.Settings()
	if settings.IsDynamic {
		return listenPassword{}
	}
	return r.listenPasswordOf(settings)
}

// listenerPasswordStaleLocked reports whether listener, which is already open
// on the endpoint of these settings, can hold another password for their
// address than they name, so that it must be opened again. For a peer with a
// password the answer is always yes: the socket can have been opened before the
// peer was configured, and nothing here compares it. A peer with no password
// can be on a socket that still demands one: that of the peer it replaces, or
// that of a peer that left this endpoint in an earlier commit. The kernel would
// drop each connection of its neighbor. The password of another peer at the
// same address is no reason. The caller MUST hold r.mu, and MUST have added the
// peer to r.peers.
func (r *Reactor) listenerPasswordStaleLocked(settings *PeerSettings, listener *Listener) bool {
	if settings.MD5Key != "" {
		return true
	}
	if r.leftPasswordLocked(settings.Address) != (listenPassword{}) {
		return true
	}
	neighbor := passwordAddress(settings.Address)
	configured := r.md5PeersForListener(r.peerListenPort(settings))
	return passwordFor(neighbor, listener.md5Peers()) != passwordFor(neighbor, configured)
}

// onlyMovedTo reports whether next is the same password on the socket of
// another local address or port. The caller MUST compare values of one
// neighbor, and MUST have found that the two differ.
func (l listenPassword) onlyMovedTo(next listenPassword) bool {
	if l.password == "" {
		return false
	}
	return l.password == next.password
}

// recordPasswordChangeLocked records that peer joins the reactor under another
// password than the one its address had. lastAccepted is the number of the last
// connection accepted before the peer's own password was on its listening
// socket. Under the same password it records nothing. A rollback comes here
// too, because it adds the old peer back. The caller MUST hold r.mu for
// writing, and MUST NOT release it between adding the peer to r.peers and this
// call.
func (r *Reactor) recordPasswordChangeLocked(peer *Peer, lastAccepted uint64) {
	settings := peer.Settings()
	left := r.leftPasswordLocked(settings.Address)
	next := r.listenPasswordOf(settings)
	if left == next {
		return
	}
	if left.onlyMovedTo(next) {
		peer.passwordMoveFix = inboundMovedFix(next.local, next.port)
	}
	r.notePasswordChangeLocked(settings.Address, lastAccepted)
}

// notePasswordChangeLocked refuses, from now on, each connection from address
// that is numbered up to lastAccepted (acceptedUnderAnotherPassword). The
// caller MUST hold r.mu for writing.
func (r *Reactor) notePasswordChangeLocked(address netip.Addr, lastAccepted uint64) {
	// An address that left the configuration needs no entry: a connection from
	// it finds no peer.
	for changed := range r.passwordChanges {
		if _, held := r.findPeerByAddr(changed); held {
			continue
		}
		if r.replacementForLocked(changed) != nil {
			continue
		}
		delete(r.passwordChanges, changed)
	}
	if r.passwordChanges == nil {
		r.passwordChanges = make(map[netip.Addr]uint64)
	}
	r.passwordChanges[address] = lastAccepted
}

// settleListenersLocked opens again each listening socket whose password for
// the neighbor of replacement is not the one the configuration has, now that
// the replacement is over. A socket that was opened meanwhile holds the
// password of the peer that left (listenSettingsLocked).
//
// Three cases are left for it:
//   - No peer holds the address any more, because the rollback could not put
//     the old one back. The kernel would go on dropping a neighbor of a dynamic
//     group that covers the address.
//   - The peer names no local address, so it has no listener of its own and
//     takes connections on every socket of its port.
//   - The peer names its local address and left another port, whose socket
//     other peers keep open. addPeerLocked opened the socket of the new port
//     alone, and a neighbor that dropped the password too can still dial the
//     old one.
//
// The sockets of the port that such a peer listens on now are left alone.
// addPeerLocked dealt with the one it listens on, and another address of that
// port refuses the neighbor whatever password it holds (peerForListener).
//
// The caller MUST hold r.mu for writing, and MUST have taken replacement out of
// r.replacements, or a socket opened here gets the old password again.
func (r *Reactor) settleListenersLocked(replacement *peerReplacement) {
	if !r.listenersStarted {
		return
	}
	if r.stopping {
		return
	}
	neighbor := passwordAddress(replacement.address)
	peer, held := r.findPeerByAddr(replacement.address)
	ownListener := false
	ownPort := 0
	if held {
		settings := peer.Settings()
		ownListener = settings.LocalAddress.IsValid()
		ownPort = r.peerListenPort(settings)
	}
	for _, spec := range r.listenerSpecs() {
		if ownListener {
			if spec.port == ownPort {
				continue
			}
		}
		key, listener, open := r.listenerForAddressPort(spec.addr, spec.port)
		if !open {
			continue
		}
		if passwordFor(neighbor, listener.md5Peers()) == passwordFor(neighbor, r.md5PeersForListener(spec.port)) {
			continue
		}
		lastAccepted, err := r.reopenListenerLocked(key, listener, spec.addr, spec.port)
		if err != nil {
			// The address has no listener until a later bind, and every
			// claimant of it is named in the line.
			logListenRefusal(err)
		}
		if ownListener {
			// recordPasswordChangeLocked has the number of this peer. The one
			// here also covers connections that its own socket accepted since,
			// under the right password.
			continue
		}
		if held {
			r.notePasswordChangeLocked(peer.Settings().Address, lastAccepted)
		}
	}
}

// passwordFor returns the password that entries install for address, or the
// empty string when they install none. A configured password is never empty. The
// last entry of an address counts, because the kernel overwrites the earlier
// one.
func passwordFor(address netip.Addr, entries []network.MD5Peer) string {
	password := ""
	for _, entry := range entries {
		bound, valid := netip.AddrFromSlice(entry.Addr)
		if !valid {
			continue
		}
		if bound.Unmap() == address {
			password = entry.Key
		}
	}
	return password
}

// acceptedUnderAnotherPassword reports whether the connection numbered arrival
// was accepted before the password of peer's address became the one it is now.
//
// RFC 2385 Section 2.0, of the key: "it must be known by both ends of the connection."
// The kernel checks the key when it accepts the connection, against the socket
// that listened then, and nothing checks it later: a socket that was accepted
// with no key carries no signature for its whole life. So a connection that the
// old socket accepted never proved that its sender knows the password
// configured now, and it MUST NOT get a session.
//
// The order of acceptance decides, and not whether the connection waited for
// the replacement: a connection whose goroutine runs only after the replacement
// is over never sees the mark. The caller MUST NOT hold r.mu.
func (r *Reactor) acceptedUnderAnotherPassword(peer *Peer, arrival uint64) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	last, changed := r.passwordChanges[peer.Settings().Address]
	if !changed {
		return false
	}
	return arrival <= last
}

// heldUnderAnotherPassword reports whether a connection that the replaced peer
// held was accepted under another password than peer has. It reads the
// replacement in progress, so the caller MUST call it before
// endPeerReplacement, and MUST NOT hold r.mu.
func (r *Reactor) heldUnderAnotherPassword(peer *Peer) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	settings := peer.Settings()
	return r.leftPasswordLocked(settings.Address) != r.listenPasswordOf(settings)
}
