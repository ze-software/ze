// Design: docs/architecture/plugin/rib-storage-design.md -- an election may send a route of a session that ended
// RFC: standards/rfc/short/rfc4724.md -- retained routes are forwarded as other routes are (Section 4.2)
// Related: source_receipt.go -- the lease, the final-write token and the receipt's lifetime
// Related: relay_recovery.go -- the round that takes the token and makes the notes
// Related: retained_cleanup.go -- the withdrawal once the retaining process ended
package reactor

import (
	"bytes"
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
)

var (
	errElectionReceiptOpen = errors.New("source receipt: the end of the source session is still being delivered")
	errElectionDownFailed  = errors.New("source receipt: a process did not complete the end of the source session")
	errElectionNotRetained = errors.New("source receipt: the electing process does not retain the source session")
	errElectionReleased    = errors.New("source receipt: source session is unknown or released")
)

// electionSourceState says what an election may do with a route whose source
// session ended.
type electionSourceState uint8

const (
	electionSourceUnspecified electionSourceState = iota
	// electionSourceOpen: the session's end is still being delivered, so
	// nobody knows yet whether its routes are retained. The round leaves the
	// source out and notes the prefix (sourceReceiptStore.note).
	electionSourceOpen
	// electionSourceRetained: the route can be sent under a write token.
	electionSourceRetained
	// electionSourcePassed: the end was delivered and the route cannot be
	// sent. The round tries the next route of the same answer.
	electionSourcePassed
)

// electionSource judges one route of an ended session for the electing
// process. It makes every test the token makes (beginElection), so a route
// refused a token is not chosen again.
// RFC 4724 Section 4.2: "The router MUST NOT differentiate between stale and
// other routing information during forwarding."
func (store *sourceReceiptStore) electionSource(id, owner uint64, elector plugin.SelectedOwner, epoch uint64) electionSourceState {
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[id]
	if record == nil {
		return electionSourcePassed
	}
	if record.facts.peerOwner != owner {
		return electionSourcePassed
	}
	if record.deliveryOpen {
		return electionSourceOpen
	}
	lease, err := record.electionLease(elector)
	if err != nil {
		return electionSourcePassed
	}
	if err := lease.acceptsWrite(epoch); err != nil {
		return electionSourcePassed
	}
	return electionSourceRetained
}

// beginElection takes the write token of one ended session's lease for one
// round. The caller MUST hold the destination's writeMu, and MUST complete the
// token when the round ends (fwdPool.releaseRecoveryItems).
func (store *sourceReceiptStore) beginElection(id uint64, elector plugin.SelectedOwner, epoch uint64) (sourceReceiptWrite, error) {
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[id]
	if record == nil {
		return sourceReceiptWrite{}, errElectionReleased
	}
	lease, err := record.electionLease(elector)
	if err != nil {
		return sourceReceiptWrite{}, err
	}
	return lease.beginLocked(epoch)
}

// electionLease returns the electing process's own retained lease. Three facts
// allow an election to use an ended session: the receipt closed, every process
// handled the session's end, and that process retains the session. A lease is
// retained before bgp-gr has marked the routes, so the lease alone would let a
// route leave unmarked. A lease of another process, such as bgp-rr, grants
// nothing here. The caller MUST hold store.mu.
func (record *sourceReceiptRecord) electionLease(elector plugin.SelectedOwner) (*sourceReceiptLease, error) {
	if record.deliveryOpen {
		return nil, errElectionReceiptOpen
	}
	if !record.downHandled {
		return nil, errElectionDownFailed
	}
	lease := record.leases[elector]
	if lease == nil {
		return nil, errElectionNotRetained
	}
	if !lease.retained {
		return nil, errElectionNotRetained
	}
	return lease, nil
}

// PeerDownHandled records that every process the session's end was sent to
// handled it without an error (plugin.PeerInfo.PeerDownReceipt). It precedes
// close, because one goroutine announces the end and then closes the receipt.
func (live *liveSourceReceipt) PeerDownHandled() {
	live.store.mu.Lock()
	defer live.store.mu.Unlock()
	live.record.downHandled = true
}

// receiptOpen reports whether receipt id still takes notes: its session has not
// ended, or the session's end is still being delivered.
func (store *sourceReceiptStore) receiptOpen(id uint64) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[id]
	if record == nil {
		return false
	}
	return record.deliveryOpen
}

// heldSessionState says what an election may do with a path that a client under
// a PATHS-LIMIT holds from an ended session.
type heldSessionState uint8

const (
	heldSessionUnspecified heldSessionState = iota
	// heldSessionEnding: the session's end is still being delivered.
	heldSessionEnding
	// heldSessionFailed: a process did not complete the end, so the marks on
	// the routes may be missing and no client may stay on them.
	heldSessionFailed
	// heldSessionRetained: the electing process retains the session, so the RIB
	// ranks its routes.
	heldSessionRetained
	// heldSessionUnretained: the electing process does not retain it.
	heldSessionUnretained
)

// heldSession judges the ended session receipt id for the electing process. It
// asks about the session alone: a replaced import policy refuses the route a
// token (electionSource), and the path then loses its slot by rank.
func (store *sourceReceiptStore) heldSession(id, owner uint64, elector plugin.SelectedOwner) heldSessionState {
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[id]
	if record == nil {
		return heldSessionUnretained
	}
	if record.facts.peerOwner != owner {
		return heldSessionUnretained
	}
	if record.deliveryOpen {
		return heldSessionEnding
	}
	if !record.downHandled {
		return heldSessionFailed
	}
	lease, err := record.electionLease(elector)
	if err != nil {
		return heldSessionUnretained
	}
	if err := lease.current(); err != nil {
		return heldSessionUnretained
	}
	return heldSessionRetained
}

// recoveryNoteKey names one prefix of one client session.
type recoveryNoteKey struct {
	session *Session
	key     adjOutKey
}

// recoveryNote is a prefix whose election passed over a source because that
// source's end was still being delivered. The close of the receipt owes it
// again.
type recoveryNote struct {
	peer   *Peer
	family family.Family
	nlri   []byte
}

// note records the prefix on receipt id and reports whether it could: false
// says that the receipt has closed, and the caller MUST then leave the prefix
// owed, because nobody will act on a note any more. One client session holds
// at most one note for each prefix. The caller holds the destination's table
// mutex, which comes before store.mu.
func (store *sourceReceiptStore) note(id uint64, peer *Peer, key adjOutKey, record *adjOutOwed) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	receipt := store.entries[id]
	if receipt == nil {
		return false
	}
	if !receipt.deliveryOpen {
		return false
	}
	noted := recoveryNoteKey{session: record.session, key: key}
	if _, exists := receipt.notes[noted]; exists {
		return true
	}
	if receipt.notes == nil {
		receipt.notes = make(map[recoveryNoteKey]recoveryNote)
	}
	// The record can leave the owed set before the receipt closes.
	receipt.notes[noted] = recoveryNote{peer: peer, family: record.family, nlri: bytes.Clone(record.nlri)}
	return true
}

// oweNoted owes every prefix noted on receipt id again and wakes the clients'
// workers. The caller MUST hold no lock. The notes are dropped when no process
// answers elections, because a prefix owed then resets the client's session,
// and when the whole daemon stops.
func oweNoted(id uint64, notes map[recoveryNoteKey]recoveryNote) {
	if len(notes) == 0 {
		return
	}
	elects := make(map[*Session]bool)
	for noted, route := range notes {
		answered, asked := elects[noted.session]
		if !asked {
			answered = !route.peer.reactorStopping() && noted.session.recoveryOwed()
			elects[noted.session] = answered
		}
		if answered {
			route.peer.adjOut.oweNoted(id, noted, route)
		}
	}
	for session, answered := range elects {
		if answered {
			session.wakeRecovery()
		}
	}
}

// reactorStopping reports whether the daemon is stopping the peer's reactor.
func (p *Peer) reactorStopping() bool {
	p.mu.RLock()
	reactor := p.reactor
	p.mu.RUnlock()
	if reactor == nil {
		return false
	}
	reactor.mu.RLock()
	defer reactor.mu.RUnlock()
	return reactor.stopping
}

// oweNoted owes one noted prefix again. A record that still exists changes its
// question, so its epoch moves and a round in progress cannot remove it.
func (a *adjRIBOut) oweNoted(id uint64, noted recoveryNoteKey, route recoveryNote) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.session != noted.session {
		return // The client's session ended, and its owed set with it.
	}
	record := a.owe(noted.key, noted.session, route.family, route.nlri)
	record.liftElection(id)
	record.epoch++
}

// liftElection ends the exclusion an election made because receipt id was
// still open. What a departure excluded stays. MUST be called with
// adjRIBOut.mu held.
func (o *adjOutOwed) liftElection(id uint64) {
	for i := range o.excluded {
		exclusion := &o.excluded[i]
		if exclusion.receipt != id {
			continue
		}
		if exclusion.departed == 0 {
			o.excluded = slices.Delete(o.excluded, i, i+1)
			return
		}
		exclusion.generation, exclusion.receipt = exclusion.departed, 0
		return
	}
}
