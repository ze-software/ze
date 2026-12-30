// Design: docs/architecture/bgp/structural-forwarding.md -- the end of a session that left a withdrawal to the store
// RFC: standards/rfc/short/rfc4271.md -- a route with no replacement is withdrawn (Section 9.2)
// Related: forward_validation.go -- the live forward that leaves a withdrawal to the store
// Related: ended_source_withdrawal.go -- endedWithdrawals, the worker's side of what this queues
// Related: source_receipt.go -- the leases that say who still retains the session
package reactor

// noteRemovalLeft records that a live forward left a withdrawal of session id to the
// relay that the receive store or the RIB wakes. That relay can come after the
// forwarder has forgotten the session, and the forwarder then sends nothing. The
// departure of the source does not name the route either, because the same UPDATE took
// it out of the forwarder's inventory. withdrawForgotten covers that case.
//
// It reports false when the end of the session was delivered already: nothing reads the
// record after that, and the caller MUST withdraw the route itself. One flag serves the
// whole session, so a source that withdraws many routes costs no memory.
func (store *sourceReceiptStore) noteRemovalLeft(id uint64) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[id]
	if record == nil {
		return false
	}
	if !record.deliveryOpen {
		return false
	}
	record.removalLeft = true
	return true
}

// takeForgotten reports, once, that the session left a withdrawal to a relay and that
// nobody can offer a route of it any more: it ended, its end was delivered to every
// process, and no process holds a lease on it. A process keeps the lease for as long as
// it retains a route (Graceful Restart) or owes the departure of one. A transient lease
// serves one live write and retains nothing, and a revoked one grants nothing.
//
// The caller MUST hold store.mu, and MUST call withdrawForgotten after it released it.
func (record *sourceReceiptRecord) takeForgotten() bool {
	if !record.removalLeft {
		return false
	}
	if record.deliveryOpen {
		return false
	}
	source := &record.facts.source
	if forwardSourceCurrent(source.info.peer, source.generation) {
		return false // A removed peer whose session still closes. The close asks again.
	}
	for _, lease := range record.leases {
		if lease.retains() {
			return false
		}
	}
	record.removalLeft = false
	return true
}

// retains reports whether the process of lease can still offer routes of a session that
// ended. The caller MUST hold store.mu.
func (lease *sourceReceiptLease) retains() bool {
	if lease.transient {
		return false
	}
	select {
	case <-lease.revoked:
		return false
	default:
		return true
	}
}

// withdrawForgotten takes from every client the routes that it still holds from the
// ended session of record: those whose withdrawal the session left to a relay. A client
// that is behind its replay fence, or that reads slowly, can also hold routes that the
// departure of the source still owes to it, because the forwarder releases its lease
// without waiting for such a client (joinDeparture). The departure takes those back, so
// they are left out where its record names the route (departureTakes). A route that a
// process selected is that process's to take back.
//
// The withdrawals take their place in the queue of each client, and the worker reads
// the client's table again (endedWithdrawals). So a version of a later session stays,
// and an election can replace the route. The call waits for no client.
//
// The caller MUST hold no reactor, peer, table or receipt lock.
func withdrawForgotten(record *sourceReceiptRecord) {
	source := &record.facts.source
	source.info.peer.mu.RLock()
	reactor := source.info.peer.reactor
	source.info.peer.mu.RUnlock()
	if reactor == nil {
		return // The peer never joined a reactor, so no client was sent its routes.
	}
	var peers []*Peer
	reactor.mu.RLock()
	reactor.forEachPeerLocked(func(_ peerKey, peer *Peer) { peers = append(peers, peer) })
	reactor.mu.RUnlock()
	for _, peer := range peers {
		if peer == source.info.peer {
			continue
		}
		session := peer.currentSession()
		if session == nil {
			continue // Its routes ended with its session.
		}
		paths, last := peer.adjOut.pathsOfReceipt(session, record.id)
		if len(paths) == 0 {
			continue
		}
		item := fwdItem{peer: peer, session: session, authority: adjOutForwarded,
			receivedPeer: source.info.peer, receivedGeneration: source.generation,
			sourceMessageID: last, endedPaths: paths}
		// A pool that refuses the item has stopped, and the client's session ends with it.
		reactor.fwdPool.enqueueForward(fwdKeyForSettings(peer.Settings()), &item)
	}
}

// departureTakes reports whether the owed record of key takes back the path of owner,
// which the client holds: a departure owes the key and covers the session of owner. Every
// election of the record then leaves that session out, so the client gets another route or
// the withdrawal, also when the source withdrew the route itself before it ended. A record
// that another cause owes proves nothing about that session. Neither does one toward an
// ADD-PATH client: it names the prefix, and the RIB that names its paths can have dropped
// this one.
//
// The caller MUST hold a.mu, and owner MUST have a source.
func (a *adjRIBOut) departureTakes(key adjOutKey, owner adjOutPath) bool {
	if key.addPath {
		return false
	}
	record := a.owed[key]
	if record == nil {
		return false
	}
	exclusion, excluded := record.exclusionOf(owner.source.sourceOwner)
	if !excluded {
		return false
	}
	return exclusion.departed >= owner.generation
}

// pathsOfReceipt answers the routes that the client of session holds from the source
// session receipt, as that source named them, and the last UPDATE that sent one of them.
// It leaves out those that a departure takes back (departureTakes).
func (a *adjRIBOut) pathsOfReceipt(session *Session, receipt uint64) (paths []endedPath, last uint64) {
	receipts := map[uint64]struct{}{receipt: {}}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != session {
		return nil, 0
	}
	for key, entry := range a.routes {
		if !entry.retainedBy(receipts) {
			continue
		}
		if a.departureTakes(key, entry.owner) {
			continue
		}
		path := endedPath{path: key.path, addPath: entry.owner.addPath}
		path.path.received = entry.owner.received
		paths = append(paths, path)
		last = max(last, entry.owner.message)
	}
	return paths, last
}
