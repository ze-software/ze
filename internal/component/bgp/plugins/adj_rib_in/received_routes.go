// Design: docs/architecture/plugin/rib-storage-design.md -- how a received route enters, waits for and leaves the store
// RFC: standards/rfc/short/rfc4271.md -- Section 9, a new route replaces the older one
// Overview: rib.go -- the ingest paths that call these
// Related: compact_store.go -- receivedStore, which holds the installed routes
// Related: rib_validation.go -- pendingRoute, and the decisions that end its wait
// Related: store_refusals.go -- how a refused route is counted and reported

package adj_rib_in

import (
	"bytes"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
)

// heldRoute is a pending or an installed route of one peer. It reads its octets
// in place, so it is valid for as long as the caller holds mu and changes no
// route of the store.
type heldRoute struct {
	routeFacts
	table   *receivedTable
	pending *pendingRoute // nil for an installed route
	stored  storedRoute   // unset for a pending route
}

// heldRouteLocked returns the pending route of key, or the installed one when
// none is pending. Caller MUST hold mu through every read of the result.
func (r *AdjRIBInManager) heldRouteLocked(peer receivedPeer, key compactRouteKey) (heldRoute, bool) {
	table := r.store.table(peer)
	if pending := r.pending[pendingKey(peer, key)]; pending != nil {
		return heldRoute{routeFacts: r.pendingFactsLocked(pending), table: table, pending: pending}, true
	}
	stored, ok := table.lookup(key)
	if !ok {
		return heldRoute{}, false
	}
	return heldRoute{routeFacts: stored.facts(), table: table, stored: stored}, true
}

// pendingFactsLocked returns what a pending route says without its bytes. Its
// sequence is zero, because it gets one when it is installed. Caller MUST hold
// mu, and pending MUST still hold its update.
func (r *AdjRIBInManager) pendingFactsLocked(pending *pendingRoute) routeFacts {
	return routeFacts{
		updateFacts:  r.store.table(pending.peerAddr).updateFacts(pending.update),
		routeVerdict: pending.verdict,
		family:       pending.routeKey.Fam,
		pathID:       pending.routeKey.PathID,
	}
}

// octets returns the base attributes and the next hop, borrowed as
// storedRoute.octets is.
func (h *heldRoute) octets() (attributes, nextHop []byte, err error) {
	if h.pending != nil {
		return h.table.updateOctets(h.pending.update)
	}
	return h.stored.octets()
}

// appendNLRI appends the route's own NLRI, without its Path Identifier.
func (h *heldRoute) appendNLRI(dst []byte) []byte {
	if h.pending != nil {
		return append(dst, h.pending.nlri...)
	}
	return h.stored.appendNLRI(dst)
}

// arrival is one family of one received UPDATE while its routes are stored. The
// routes share the one reference it holds.
type arrival struct {
	peer         receivedPeer
	table        *receivedTable
	family       family.Family
	messageID    uint64
	connectionID uint64
	filtered     bool
	update       receivedRef
	refusal      error // why the store took nothing of the UPDATE; update is then none
}

// beginArrivalLocked stores what the routes of update share. The caller MUST end
// the result with endArrivalLocked, and MUST NOT drop the peer before. Caller
// MUST hold mu and finish with unlockValidation.
func (r *AdjRIBInManager) beginArrivalLocked(peer receivedPeer, fam family.Family, update *receivedUpdate) arrival {
	begun := arrival{
		peer:         peer,
		table:        r.store.open(peer),
		family:       fam,
		messageID:    update.messageID,
		connectionID: update.connectionID,
		filtered:     update.importFiltered,
	}
	begun.update, begun.refusal = begun.table.receive(update)
	return begun
}

// endArrivalLocked gives back the reference of an arrival. Each route it stored
// has its own. Caller MUST hold mu.
func (r *AdjRIBInManager) endArrivalLocked(ended *arrival) {
	if ended.refusal != nil {
		return
	}
	ended.table.release(ended.update)
}

// storeArrivedLocked stores one route of an arrival: as pending when origin
// validation judges its family, and as installed otherwise. nlri is the route's
// own NLRI without its Path Identifier, and is copied. Caller MUST hold mu and
// finish with unlockValidation.
func (r *AdjRIBInManager) storeArrivedLocked(arrived *arrival, key compactRouteKey, nlri []byte) {
	if !r.receiveCurrentLocked(arrived.peer, key, arrived.connectionID, arrived.messageID) {
		return
	}
	if arrived.refusal != nil {
		r.refuseRouteLocked(arrived.peer, key, arrived.connectionID, arrived.messageID, arrived.refusal)
		return
	}
	validated := isSimplePrefixFamily(arrived.family)
	if validated {
		if arrived.filtered {
			r.removePending(arrived.peer, key)
		} else if r.validationEnabled {
			r.removeInstalled(arrived.peer, key)
			arrived.table.hold(arrived.update)
			r.awaitValidationLocked(&pendingRoute{
				peerAddr:   arrived.peer,
				routeKey:   key,
				update:     arrived.update,
				nlri:       bytes.Clone(nlri),
				receivedAt: r.now(),
			})
			return
		}
	}
	if err := r.installLocked(arrived.peer, key, nlri, arrived.update, routeVerdict{}); err != nil {
		r.refuseRouteLocked(arrived.peer, key, arrived.connectionID, arrived.messageID, err)
		return
	}
	if validated {
		// The registered lookup still fences received generations when
		// RPKI is disabled. Wake selection if it saw this UPDATE first.
		r.noteValidationChange(arrived.peer, key)
	}
}

// awaitValidationLocked applies the decision that arrived ahead of pending, or
// makes it wait for one. It takes over the reference pending holds. Caller MUST
// hold mu and finish with unlockValidation.
func (r *AdjRIBInManager) awaitValidationLocked(pending *pendingRoute) {
	if r.applyEarlyDecision(pending.peerAddr, pending.routeKey, pending) {
		return
	}
	r.pending[pendingKey(pending.peerAddr, pending.routeKey)] = pending
	// Pending membership is visible before it becomes eligible.
	r.noteValidationChange(pending.peerAddr, pending.routeKey)
}

// dropPendingLocked forgets a pending route and gives back what it held. Every
// pending route leaves the map here, or in a caller that installs it
// (promoteToInstalled). Caller MUST hold mu.
func (r *AdjRIBInManager) dropPendingLocked(key compactPendingKey) {
	pending := r.pending[key]
	if pending == nil {
		return
	}
	delete(r.pending, key)
	r.store.table(key.Peer).release(pending.update)
}

// installLocked inserts or replaces an installed route under a new sequence and
// keeps the import-filtered gauge. On an error the route key had is still
// stored, and the caller MUST give it to refuseRouteLocked. Caller MUST hold mu.
func (r *AdjRIBInManager) installLocked(peer receivedPeer, key compactRouteKey, nlri []byte, update receivedRef, verdict routeVerdict) error {
	table := r.store.open(peer)
	filtered := table.importFiltered()
	if err := table.put(key, nlri, update, verdict); err != nil {
		return err
	}
	table.named = true
	r.adjustFilteredCountLocked(peer.address, table.importFiltered()-filtered)
	return nil
}

// removeInstalled also invalidates a replaced path before its replacement has
// a validation result. The old path must not remain selectable or replayable.
//
// The change is noted before the delete, while the route still supplies the
// NLRI that names it (noteValidationChange).
func (r *AdjRIBInManager) removeInstalled(peer receivedPeer, key compactRouteKey) {
	r.noteValidationChange(peer, key)
	table := r.store.table(peer)
	if table == nil {
		return
	}
	filtered := table.importFiltered()
	table.remove(key)
	r.adjustFilteredCountLocked(peer.address, table.importFiltered()-filtered)
}

// refuseRouteLocked handles an announcement the store could not take. The
// neighbor has replaced the route key had, so that one leaves too, as by a
// withdrawal: the store never keeps what the neighbor no longer announces. A
// decision for a later UPDATE of the route stays. Caller MUST hold mu and finish
// with unlockValidation.
//
// RFC 4271 Section 9: "the new route SHALL replace the older route in the
// Adj-RIB-In, thus implicitly withdrawing the older route from service."
func (r *AdjRIBInManager) refuseRouteLocked(peer receivedPeer, key compactRouteKey, connection, message uint64, cause error) {
	_, replaced := r.heldRouteLocked(peer, key)
	pKey := pendingKey(peer, key)
	if r.pending[pKey] != nil {
		r.noteValidationChange(peer, key)
		r.dropPendingLocked(pKey)
	}
	if early := r.earlyDecisions[pKey]; early != nil {
		if !receivedBefore(connection, message, early.connectionID, early.msgID) {
			delete(r.earlyDecisions, pKey)
		}
	}
	r.removeInstalled(peer, key)
	r.recordStoreRefusalLocked(peer, key, replaced, cause)
}

// resequenceLocked moves a route that is eligible again past every replay cursor
// already given out. A store without room for it refuses the route. Caller MUST
// hold mu, finish with unlockValidation, and read the route again after.
func (r *AdjRIBInManager) resequenceLocked(peer receivedPeer, key compactRouteKey) {
	table := r.store.table(peer)
	_, err := table.resequence(key)
	if err == nil {
		return
	}
	route, stored := table.lookup(key)
	if !stored {
		return
	}
	facts := route.facts()
	r.refuseRouteLocked(peer, key, facts.connectionID, facts.messageID, err)
}

// setVerdictLocked changes what validation decided about an installed route.
// Only a state that no validator of Ze sends is refused, and the route then
// keeps the verdict it had. Caller MUST hold the write lock of mu.
func (r *AdjRIBInManager) setVerdictLocked(peer receivedPeer, route storedRoute, verdict routeVerdict) {
	if err := route.setVerdict(verdict); err != nil {
		logger().Error("validation decision ignored: its state is none that Ze knows; this is a defect of the validator, report it with this line",
			"code", diagnostic.CodeDoctorInternalDefect, "peer", peer.address, "peer-owner", peer.owner, "state", verdict.validationState, "error", err)
	}
}

// removePeerRoutesLocked forgets every installed and pending route of peer, with
// its early decisions, its recorded identities and its source policy. The store
// frees the peer's table whole, and that ends each reference a pending route
// holds, so the pending routes go first. Caller MUST hold mu and finish with
// unlockValidation.
func (r *AdjRIBInManager) removePeerRoutesLocked(peer receivedPeer) {
	table := r.store.table(peer)
	if r.validationNotedLocked() {
		table.walkAfter(0, func(route storedRoute) bool {
			r.noteValidationChange(peer, route.key())
			return true
		})
	}
	r.clearPeerPending(peer)
	filtered := table.importFiltered()
	r.store.drop(peer)
	r.adjustFilteredCountLocked(peer.address, -filtered)
	for key := range r.validationPeers {
		if key.source == peer {
			delete(r.validationPeers, key)
		}
	}
	if peer.owner != 0 {
		r.dropSourcePolicyLocked(peer.owner)
	}
}

// releaseStore gives back everything that the store of a stopped or removed
// instance still holds in the tables the instances share. It MUST run after the
// store became terminal, so that nothing is stored afterwards, and before the
// worker of those tables stops. It notes no change, because nobody asks the
// store any more.
func (r *AdjRIBInManager) releaseStore() {
	r.mutationMu.Lock()
	defer r.mutationMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	for key := range r.pending {
		r.dropPendingLocked(key)
	}
	for peer := range r.store.tables {
		r.store.drop(peer)
	}
}

// reportUnreadableLocked logs and reports octets that a table did not give back
// for a stored route. Only a defect of Ze makes one. Caller MUST hold mu.
func (r *AdjRIBInManager) reportUnreadableLocked(peer string, facts *routeFacts, consequence string, err error) {
	logger().Error("the attributes of a stored route cannot be read from the store; this is a bgp-adj-rib-in defect, report it with this line",
		"code", diagnostic.CodeDoctorInternalDefect, "consequence", consequence, "peer", peer, "peer-owner", facts.owner, "family", facts.family, "msg-id", facts.messageID, "error", err)
	r.reportInternalDefect("stored-octets/"+peer, "the attributes of a stored route cannot be read", err)
}
