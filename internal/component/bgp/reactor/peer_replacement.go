// Design: docs/architecture/behavior/peer-lifecycle.md -- a connection that arrives while its peer is being replaced
// RFC: standards/rfc/short/rfc4271.md -- Section 8.2.1, a state machine for each incoming connection
// Related: reactor_connection.go -- routeInbound, which waits here before it attributes a connection
// Related: reactor_dynamic.go -- tryCreateDynamicPeerEligible, which creates no member at an address being replaced
// Related: reactor_api.go -- reconcilePeersJournaled, which removes every changed peer before it adds one
// Related: operation.go -- the modify-peer operation, which removes one peer and adds it again
// Related: peer_replacement_password.go -- a connection accepted under another TCP-MD5 password than the new peer's

package reactor

import (
	"net/netip"
)

// peerReplacement is one configured peer between the removal of its old Peer
// and the addition of the new one. The neighbor is configured all that time,
// and no entry of r.peers says so. Its fields are guarded by r.mu.
type peerReplacement struct {
	address netip.Addr
	// leaving is the Peer that held the address when the replacement began, or
	// nil when none did. It reports a connection refused during the wait, and
	// its password is the one the listening sockets have until the new Peer is
	// added (leftPasswordLocked, listenSettingsLocked).
	leaving *Peer
	// done is closed by endPeerReplacement, once a Peer holds the address again.
	done chan struct{}
	// newest is the arrival number of the one connection that waits, and
	// superseded is closed when a later arrival takes its place. They are zero
	// and nil until a connection waits.
	newest     uint64
	superseded chan struct{}
}

// inboundWait is what one waiting connection waits for.
type inboundWait struct {
	leaving *Peer
	// done is closed when the replacement ends.
	done <-chan struct{}
	// superseded is closed when a connection that arrived later waits instead.
	superseded <-chan struct{}
	// stopped is closed when the reactor stops. It is nil for a reactor that
	// never started.
	stopped <-chan struct{}
}

// beginPeerReplacement records that the peer at key's address is about to be
// removed and that a peer is then added under key. The caller MUST call it
// before the removal, MUST call endPeerReplacement with the same key once a
// peer holds the address again, after a rollback too, and MUST NOT hold r.mu.
// It reports false when key's replacement was already in progress: whoever
// began that one ends it.
func (r *Reactor) beginPeerReplacement(key netip.AddrPort) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.replacements[key]; exists {
		return false
	}
	if r.replacements == nil {
		r.replacements = make(map[netip.AddrPort]*peerReplacement)
	}
	replacement := &peerReplacement{address: key.Addr(), done: make(chan struct{})}
	if leaving, held := r.findPeerByAddr(key.Addr()); held {
		replacement.leaving = leaving
	}
	r.replacements[key] = replacement
	return true
}

// endPeerReplacement lets the connection that waited for key's peer go on. A
// key with no replacement in progress is nothing to end. It settles the
// passwords of the listening sockets (settleListenersLocked). The caller MUST
// NOT hold r.mu.
func (r *Reactor) endPeerReplacement(key netip.AddrPort) {
	r.mu.Lock()
	defer r.mu.Unlock()
	replacement, exists := r.replacements[key]
	if !exists {
		return
	}
	delete(r.replacements, key)
	r.settleListenersLocked(replacement)
	close(replacement.done)
}

// replacementForLocked returns the replacement in progress for the peer at
// source, or nil. The key holds the address as it is written, so the interface of
// a link-local peer that names it in the local address alone is read from the
// peer that leaves. The caller MUST hold r.mu.
func (r *Reactor) replacementForLocked(source netip.Addr) *peerReplacement {
	for _, replacement := range r.replacements {
		if sameTransportAddress(replacement.address, source) {
			return replacement
		}
		if replacement.leaving == nil {
			continue
		}
		if peerIsAt(replacement.leaving.Settings(), source) {
			return replacement
		}
	}
	return nil
}

// peerBeingReplaced reports whether the peer at source is being replaced. The
// caller MUST NOT hold r.mu.
func (r *Reactor) peerBeingReplaced(source netip.Addr) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.replacementForLocked(source) != nil
}

// joinPeerReplacement makes the connection numbered arrival the one that waits
// for the peer at source, in place of an earlier one. It reports false when no
// peer at source is being replaced. The caller MUST NOT hold r.mu.
//
// One connection waits for each peer, so a neighbor cannot hold any number of
// sockets open for as long as a commit takes. The later one stays, as in the
// inbound slot (setInboundConnection): a neighbor opens another connection when
// it gave up on the one before, so the earlier one can be dead.
//
// RFC 4271 Section 8.2.1: "A BGP implementation will have, at most, one FSM for each configured peering, plus one FSM for each incoming TCP connection for which the peer has not yet been identified."
// The address identifies the peer here, so its one state machine, which the
// new Peer starts, answers the one connection that waits.
//
// RFC 4271 Section 6.8: "Note that a connection collision cannot be detected with connections that are in Idle, Connect, or Active states."
// No OPEN was exchanged on a waiting connection, so closing the earlier one is
// no collision resolution. The connection that stays meets Section 6.8 when
// the new Peer takes it (acceptOrReject).
func (r *Reactor) joinPeerReplacement(source netip.Addr, arrival uint64) (inboundWait, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	replacement := r.replacementForLocked(source)
	if replacement == nil {
		return inboundWait{}, false
	}
	superseded := make(chan struct{})
	if arrival < replacement.newest {
		close(superseded)
	} else {
		if replacement.superseded != nil {
			close(replacement.superseded)
		}
		replacement.newest = arrival
		replacement.superseded = superseded
	}
	wait := inboundWait{leaving: replacement.leaving, done: replacement.done, superseded: superseded}
	if r.ctx != nil {
		wait.stopped = r.ctx.Done()
	}
	return wait, true
}

// awaitPeerReplacement holds an accepted connection while the peer at source
// is being replaced. It answers inboundKept when the caller may go on and
// attribute the connection. It answers inboundRefusedSuperseded, with the Peer
// that reports it or nil, when a later connection took its place. arrival
// orders the connections (Reactor.inboundArrivals).
//
// It runs on the goroutine the listener gave this one connection, so it holds
// up no other connection. It ends with the replacement, with a later
// connection, or with the reactor. The caller MUST NOT hold r.mu.
func (r *Reactor) awaitPeerReplacement(source netip.Addr, arrival uint64) (*Peer, inboundOutcome) {
	if !r.peerBeingReplaced(source) {
		return nil, inboundKept
	}
	wait, waits := r.joinPeerReplacement(source, arrival)
	if !waits {
		return nil, inboundKept
	}
	select {
	case <-wait.superseded:
	case <-wait.done:
	case <-wait.stopped:
	}
	// The replacement can end before this goroutine runs again. A connection
	// that was superseded first stays refused, or it would reach the new peer
	// beside the later one, in no order.
	select {
	case <-wait.superseded:
		return wait.leaving, inboundRefusedSuperseded
	default:
		return nil, inboundKept
	}
}
