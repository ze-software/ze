// Design: docs/architecture/plugin/rib-storage-design.md -- source-policy original owners.
// Related: source_policy.go -- owner-scoped ledgers and denial bounds.
// Related: rib.go -- captured typed and JSON state producers.
package adj_rib_in

import (
	"net/netip"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// peerBusFacts holds the peer-level bus facts carried on an UP state event.
type peerBusFacts struct {
	ribFromDisable bool
	ribToDisable   bool
	// attachedAfter is the last UPDATE the session had carried when a reload
	// attached this plugin to it. None at or below it will be delivered, so the
	// count of the session starts there. Zero on every other up.
	attachedAfter uint64
}

// sourceLive is the captured current physical connection for one original
// owner. Its zero value is unrecorded and is never installed by a state event.
// AdjRIBInManager.mu protects every read and write.
type sourceLive struct {
	address        netip.Addr
	connectionID   uint64
	processedMsgID uint64 // Whole original UPDATE effects committed, never a global ingest maximum.
	ribFromDisable bool
	ribToDisable   bool
}

// earlyProgress is the last UPDATE processed on a physical connection whose
// state-up event has not been applied. AdjRIBInManager.mu protects it.
type earlyProgress struct {
	address      netip.Addr
	connectionID uint64
	msgID        uint64
}

// recordSourceStateWithFactsLocked applies captured physical state and records
// the session's bus rib-direction facts. Address-only legacy DOWN clears only
// unowned observations; it cannot clear an authenticated source, authorize
// policy, or identify a physical connection. A newer UP preserves received
// bytes with their original connection facts unless ribToDisable is set, in
// which case any pre-UP routes for that source are purged. Delayed DOWN from
// the previous connection cannot retire the current owner.
// Caller MUST hold mu and finish with unlockValidation.
func (r *AdjRIBInManager) recordSourceStateWithFactsLocked(address netip.Addr, up bool, owner, connectionID uint64, facts peerBusFacts) bool {
	if owner == 0 {
		if up {
			r.clearPeerUpDoctorStateLocked(receivedPeer{address: address})
			if facts.ribToDisable {
				r.removeObservedRoutesLocked(address)
			}
			r.peerUp[address] = true
			r.setAddressBusFactsLocked(address, facts)
			return true
		}
		r.removeObservedRoutesLocked(address)
		r.pruneNLRIKeyWarnedPeerLocked(receivedPeer{address: address})
		r.clearPeerDoctorStateLocked(receivedPeer{address: address})
		r.peerUp[address] = false
		for _, live := range r.sourceLive {
			if live.address == address {
				r.peerUp[address] = true
				break
			}
		}
		r.recomputeAddressBusFactsLocked(address)
		return true
	}
	if connectionID == 0 {
		return true
	}
	if r.sourceLive == nil {
		r.sourceLive = make(map[uint64]sourceLive)
	}
	current, exists := r.sourceLive[owner]
	if up {
		if exists {
			if connectionID < current.connectionID {
				return false
			}
			if connectionID == current.connectionID {
				if current.address != address {
					return false
				}
				current.ribFromDisable = facts.ribFromDisable
				current.ribToDisable = facts.ribToDisable
				current.processedMsgID = max(current.processedMsgID, facts.attachedAfter)
				r.sourceLive[owner] = current
				if facts.ribToDisable {
					r.purgeSourceRoutesLocked(receivedPeer{address: address, owner: owner})
				}
				r.recomputeAddressBusFactsLocked(address)
				return true
			}
			r.clearPeerDoctorStateLocked(receivedPeer{address: current.address, owner: owner})
		}
		if err := r.retentionVerdicts.Begin(owner, connectionID); err != nil {
			return false
		}
		r.clearPeerUpDoctorStateLocked(receivedPeer{address: address, owner: owner})
		r.sourceLive[owner] = sourceLive{
			address:        address,
			connectionID:   connectionID,
			processedMsgID: max(facts.attachedAfter, r.takeEarlyProgressLocked(address, owner, connectionID)),
			ribFromDisable: facts.ribFromDisable,
			ribToDisable:   facts.ribToDisable,
		}
		if facts.ribToDisable {
			r.purgeSourceRoutesLocked(receivedPeer{address: address, owner: owner})
		}
		r.peerUp[address] = true
		r.recomputeAddressBusFactsLocked(address)
		if exists && current.address != address {
			r.recomputeAddressBusFactsLocked(current.address)
		}
		return true
	}
	if !exists {
		return false
	}
	if current.address != address {
		return false
	}
	if current.connectionID != connectionID {
		return false
	}
	retained, err := r.retentionVerdicts.Take(owner, connectionID)
	if err != nil {
		return false
	}
	r.retireValidationConnectionLocked(receivedPeer{address: address, owner: owner}, connectionID, retained)
	delete(r.sourceLive, owner)
	r.pruneValidationMetadataLocked(receivedPeer{address: address, owner: owner})
	r.pruneNLRIKeyWarnedPeerLocked(receivedPeer{address: address, owner: owner})
	r.clearPeerDoctorStateLocked(receivedPeer{address: address, owner: owner})
	r.peerUp[address] = false
	for _, live := range r.sourceLive {
		if live.address == address {
			r.peerUp[address] = true
			break
		}
	}
	r.recomputeAddressBusFactsLocked(address)
	return true
}

// purgeSourceRoutesLocked drops any installed, pending, or early-decision
// entries for source when its session declares `rib to disable`. Caller MUST
// hold mu and finish with unlockValidation.
func (r *AdjRIBInManager) purgeSourceRoutesLocked(source receivedPeer) {
	r.removePeerRoutesLocked(source)
}

func (r *AdjRIBInManager) setAddressBusFactsLocked(address netip.Addr, facts peerBusFacts) {
	if facts.ribFromDisable {
		if r.peerRIBFromDisable == nil {
			r.peerRIBFromDisable = make(map[netip.Addr]bool)
		}
		r.peerRIBFromDisable[address] = true
	} else {
		delete(r.peerRIBFromDisable, address)
	}
	if facts.ribToDisable {
		if r.peerRIBToDisable == nil {
			r.peerRIBToDisable = make(map[netip.Addr]bool)
		}
		r.peerRIBToDisable[address] = true
	} else {
		delete(r.peerRIBToDisable, address)
	}
}

func (r *AdjRIBInManager) recomputeAddressBusFactsLocked(address netip.Addr) {
	var facts peerBusFacts
	for _, live := range r.sourceLive {
		if live.address != address {
			continue
		}
		if live.ribFromDisable {
			facts.ribFromDisable = true
		}
		if live.ribToDisable {
			facts.ribToDisable = true
		}
	}
	r.setAddressBusFactsLocked(address, facts)
}

// sourceRIBToDisabledLocked reports whether source's live session carries
// `rib to disable`, so routes and validation decisions for it are ignored.
// Caller MUST hold mu.
func (r *AdjRIBInManager) sourceRIBToDisabledLocked(source receivedPeer, connectionID uint64) bool {
	if source.owner != 0 {
		if live, known := r.sourceLive[source.owner]; known {
			if live.address == source.address && (connectionID == 0 || live.connectionID == connectionID) {
				return live.ribToDisable
			}
		}
		return false
	}
	return r.peerRIBToDisable[source.address]
}

// peerRIBFromDisabled reports whether any active session for address carries
// `rib from disable`.
func (r *AdjRIBInManager) peerRIBFromDisabled(address netip.Addr) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.peerRIBFromDisable[address]
}

// removeObservedRoutesLocked clears the separate observation store. Missing
// provenance cannot name an authenticated sibling. Caller MUST hold mu and
// finish with unlockValidation.
func (r *AdjRIBInManager) removeObservedRoutesLocked(address netip.Addr) {
	r.removePeerRoutesLocked(receivedPeer{address: address})
}

// noteSourceProcessed publishes only after this whole UPDATE committed. Both
// actual received callbacks run synchronously in ordered SDK delivery and hold
// mutationMu until this returns. It never creates an owner or advances another
// physical connection. Empty and withdrawal-only UPDATEs count as processed.
//
// An UPDATE can reach this plugin before the state-up event of its connection:
// the reactor delivers a held up beside the read loop (update-delay). Its
// number is kept in earlyProgress until that up, because no later event repeats
// it.
func (r *AdjRIBInManager) noteSourceProcessed(address netip.Addr, owner, connection, msgID uint64) {
	if owner == 0 {
		return
	}
	if connection == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current, present := r.sourceLive[owner]
	if !present {
		r.noteEarlyProgressLocked(address, owner, connection, msgID)
		return
	}
	if current.connectionID < connection {
		r.noteEarlyProgressLocked(address, owner, connection, msgID)
		return
	}
	if current.connectionID != connection {
		return
	}
	if current.address != address {
		return
	}
	if msgID <= current.processedMsgID {
		return
	}
	current.processedMsgID = msgID
	r.sourceLive[owner] = current
}

// noteEarlyProgressLocked keeps the newest connection of owner alone, and the
// highest UPDATE of it. Caller MUST hold mu.
func (r *AdjRIBInManager) noteEarlyProgressLocked(address netip.Addr, owner, connection, msgID uint64) {
	early := r.earlyProgress[owner]
	if early.connectionID > connection {
		return
	}
	if early.connectionID == connection {
		if early.address == address {
			msgID = max(msgID, early.msgID)
		}
	}
	if r.earlyProgress == nil {
		r.earlyProgress = make(map[uint64]earlyProgress)
	}
	r.earlyProgress[owner] = earlyProgress{address: address, connectionID: connection, msgID: msgID}
}

// takeEarlyProgressLocked removes and returns what was processed on this
// connection before its up, and drops the entry of an older one. Zero means
// that nothing was: the count of a new connection starts there. Caller MUST
// hold mu.
func (r *AdjRIBInManager) takeEarlyProgressLocked(address netip.Addr, owner, connection uint64) uint64 {
	early := r.earlyProgress[owner]
	if early.connectionID > connection {
		return 0
	}
	delete(r.earlyProgress, owner)
	if early.connectionID != connection {
		return 0
	}
	if early.address != address {
		return 0
	}
	return early.msgID
}

// earlyCoversLocked reports whether source's UPDATE was processed ahead of the
// state-up event of its connection. Caller MUST hold mu.
func (r *AdjRIBInManager) earlyCoversLocked(source ribevents.ReplaySource) bool {
	early := r.earlyProgress[source.PeerOwner]
	if early.connectionID != source.ConnectionID {
		return false
	}
	if early.address != source.Address {
		return false
	}
	return early.msgID >= source.MessageID
}

// endSourceOwner handles only ReasonPeerRemoved's original nonzero owner.
// It joins escaped self replay, then releases every current or retained physical
// value belonging to that owner. Zero is refused, never an address wildcard.
// No completed-owner record remains; a duplicate terminal event is harmless.
func (r *AdjRIBInManager) endSourceOwner(owner uint64) {
	if owner == 0 {
		return
	}
	r.replayGuard.Lock()
	defer r.replayGuard.Unlock()
	if err := r.admitMutation(false); err != nil {
		return
	}
	defer r.mutationMu.Unlock()
	r.mu.Lock()
	defer r.unlockValidation()
	if err := r.retentionVerdicts.End(owner); err != nil {
		panic("BUG: nonzero source owner refused terminal cleanup")
	}
	// A pending route holds its UPDATE in the table of its peer, so the tables
	// name every source that has a route of either kind.
	for source := range r.store.tables {
		if source.owner != owner {
			continue
		}
		r.removePeerRoutesLocked(source)
	}
	for key := range r.earlyDecisions {
		if key.Peer.owner != owner {
			continue
		}
		delete(r.earlyDecisions, key)
	}
	for key := range r.validationPeers {
		if key.source.owner != owner {
			continue
		}
		delete(r.validationPeers, key)
	}
	for source := range r.metricNames {
		if source.owner == owner {
			delete(r.metricNames, source)
		}
	}
	r.dropSourcePolicyLocked(owner)
	r.pruneNLRIKeyWarnedOwnerLocked(owner)
	delete(r.earlyProgress, owner)
	r.clearOwnerDoctorStateLocked(owner)
	current, live := r.sourceLive[owner]
	if !live {
		return
	}
	delete(r.sourceLive, owner)
	r.peerUp[current.address] = false
	for _, sibling := range r.sourceLive {
		if sibling.address == current.address {
			r.peerUp[current.address] = true
			break
		}
	}
	r.recomputeAddressBusFactsLocked(current.address)
}

// sourceDecisionAdmittedLocked permits a live source's pre-UPDATE decision or
// an exact generation of bytes this store actually still holds, including GR
// retention. Missing source state cannot recreate early debt after cleanup.
// A source whose current session carries `rib to disable` stores no routes and
// ignores validation decisions immediately without buffering or dropping.
// Observational owner zero remains separate from authenticated owners.
// Caller MUST hold mu; this predicate creates no state and grants no sending.
func (r *AdjRIBInManager) sourceDecisionAdmittedLocked(source receivedPeer, key compactRouteKey, decision *rpc.ValidationDecision) bool {
	if r.sourceRIBToDisabledLocked(source, decision.ConnectionID) {
		return false
	}
	if source.owner == 0 {
		return true
	}
	if live, known := r.sourceLive[source.owner]; known {
		if live.address == source.address {
			if live.connectionID == decision.ConnectionID {
				return true
			}
		}
	}
	route, held := r.heldRouteLocked(source, key)
	if !held {
		return false
	}
	if route.connectionID != decision.ConnectionID {
		return false
	}
	if decision.MsgID != 0 {
		if route.messageID != decision.MsgID {
			return false
		}
	}
	return true
}
