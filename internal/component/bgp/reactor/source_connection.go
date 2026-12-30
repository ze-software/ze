// Design: docs/architecture/api/process-protocol.md -- original received connection provenance.
package reactor

import "errors"

// originalConnectionID reads the immutable facts of a held source receipt.
// This leaf lock performs no I/O and never resolves a current Peer or Session.
// An unknown receipt/owner pair is explicitly unrecorded and grants nothing.
func (store *sourceReceiptStore) originalConnectionID(receipt, peerOwner uint64) uint64 {
	if receipt == 0 {
		return 0
	}
	if peerOwner == 0 {
		return 0
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[receipt]
	if record == nil {
		return 0
	}
	if record.facts.peerOwner != peerOwner {
		return 0
	}
	return record.facts.connectionID
}

// errSourceReceiptAmbiguous reports two held source sessions under one owner
// and connection. The factory issues a connection identity once, so this is a
// Ze defect, and the caller refuses rather than pick one.
var errSourceReceiptAmbiguous = errors.New("source receipt: two held source sessions share one owner and connection; restart Ze with ze request restart")

// originalReceipt answers the receipt of the held source session that peerOwner
// received on connectionID, never zero. It answers errRelayOriginalSource when
// the pair is unrecorded, and errRelaySourceReleased when the store holds no such
// session: its delivery ended and no lease retains it. It is the inverse of
// originalConnectionID over the same immutable facts.
//
// The answer names a session and grants nothing: a caller still passes it
// through originalRelayFacts, the source generation or a process-owned lease,
// and the final write's own fences. It never resolves a current Peer or
// Session by address, so a successor session of the same peer, which has
// another connection identity, is never answered.
//
// The scan is bounded by the held sessions (open deliveries, leases, admitted
// writes). This leaf lock performs no I/O. Safe for concurrent use.
func (store *sourceReceiptStore) originalReceipt(peerOwner, connectionID uint64) (uint64, error) {
	if peerOwner == 0 {
		return 0, errRelayOriginalSource
	}
	if connectionID == 0 {
		return 0, errRelayOriginalSource
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	var receipt uint64
	for id, record := range store.entries {
		if record.facts.peerOwner != peerOwner {
			continue
		}
		if record.facts.connectionID != connectionID {
			continue
		}
		if receipt != 0 {
			return 0, errSourceReceiptAmbiguous
		}
		receipt = id
	}
	if receipt == 0 {
		return 0, errRelaySourceReleased
	}
	return receipt, nil
}
