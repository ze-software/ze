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
	return r.leftPasswordInInstanceLocked("", address)
}

func (r *Reactor) leftPasswordInInstanceLocked(instance string, address netip.Addr) listenPassword {
	replacement := r.replacementForInInstanceLocked(instance, address)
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

func (r *Reactor) listenerPasswordStaleInInstanceLocked(instance string, settings *PeerSettings, listener *Listener) bool {
	inst := canonicalInstance(instance)
	if settings.MD5Key != "" {
		return true
	}
	if r.leftPasswordInInstanceLocked(inst, settings.Address) != (listenPassword{}) {
		return true
	}
	neighbor := passwordAddress(settings.Address)
	configured := r.md5PeersForListenerInInstance(inst, r.peerListenPort(settings))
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

func (r *Reactor) recordPasswordChangeInInstanceLocked(instance string, peer *Peer, lastAccepted uint64) {
	inst := canonicalInstance(instance)
	settings := peer.Settings()
	left := r.leftPasswordInInstanceLocked(inst, settings.Address)
	next := r.listenPasswordOf(settings)
	if left == next {
		return
	}
	if left.onlyMovedTo(next) {
		peer.passwordMoveFix = inboundMovedFix(next.local, next.port)
	}
	r.notePasswordChangeInInstanceLocked(inst, settings.Address, lastAccepted)
}

func (r *Reactor) notePasswordChangeInInstanceLocked(instance string, address netip.Addr, lastAccepted uint64) {
	inst := canonicalInstance(instance)
	changes := r.passwordChangesLocked(inst)
	// An address that left the configuration needs no entry: a connection from
	// it finds no peer.
	for changed := range changes {
		if _, held := r.findPeerByAddrInInstance(inst, changed); held {
			continue
		}
		if r.replacementForInInstanceLocked(inst, changed) != nil {
			continue
		}
		delete(changes, changed)
	}
	if changes == nil {
		changes = make(map[netip.Addr]uint64)
		r.setPasswordChangesLocked(inst, changes)
	}
	changes[address] = lastAccepted
}

func (r *Reactor) settleListenersInInstanceLocked(instance string, replacement *peerReplacement) {
	if !r.listenersStarted {
		return
	}
	if r.stopping {
		return
	}
	inst := canonicalInstance(instance)
	neighbor := passwordAddress(replacement.address)
	peer, held := r.findPeerByAddrInInstance(inst, replacement.address)
	ownListener := false
	ownPort := 0
	if held {
		settings := peer.Settings()
		ownListener = settings.LocalAddress.IsValid()
		ownPort = r.peerListenPort(settings)
	}
	for _, spec := range r.listenerSpecsInInstance(inst) {
		if ownListener {
			if spec.port == ownPort {
				continue
			}
		}
		key, listener, open := r.listenerForAddressPortInInstance(inst, spec.addr, spec.port)
		if !open {
			continue
		}
		if passwordFor(neighbor, listener.md5Peers()) == passwordFor(neighbor, r.md5PeersForListenerInInstance(inst, spec.port)) {
			continue
		}
		lastAccepted, err := r.reopenListenerInInstanceLocked(inst, key, listener, spec.addr, spec.port)
		if err != nil {
			// The address has no listener until a later bind, and every
			// claimant of it is named in the line.
			logListenRefusal(err)
		}
		if ownListener {
			// recordPasswordChangeInInstanceLocked has the number of this peer.
			continue
		}
		if held {
			r.notePasswordChangeInInstanceLocked(inst, peer.Settings().Address, lastAccepted)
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
	settings := peer.Settings()
	inst := canonicalInstance(settings.NetworkInstance)
	r.mu.RLock()
	defer r.mu.RUnlock()
	last, changed := r.passwordChangesLocked(inst)[settings.Address]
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
	settings := peer.Settings()
	inst := canonicalInstance(settings.NetworkInstance)
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.leftPasswordInInstanceLocked(inst, settings.Address) != r.listenPasswordOf(settings)
}
