// Design: docs/architecture/plugin/rib-storage-design.md — RPKI validation gate
// RFC: standards/rfc/short/rfc6811.md -- BGP prefix origin validation states
// Overview: rib.go — core types and event handlers
// Related: rib_commands.go — command handlers including validation commands
// Related: received_routes.go — how a pending route is installed or dropped
package adj_rib_in

import (
	"fmt"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Validation state constants (RFC 6811 + internal states).
const (
	ValidationNotValidated uint8 = 0 // Default or timeout (fail-open)
	ValidationValid        uint8 = 1 // Origin AS matches a covering VRP
	ValidationNotFound     uint8 = 2 // No covering VRP exists
	ValidationInvalid      uint8 = 3 // Covering VRP exists but no match
	ValidationPending      uint8 = 4 // Awaiting validation (internal only)
)

// defaultValidationTimeout is the fail-open timeout for pending routes.
const defaultValidationTimeout = 30 * time.Second

// decisionOutcome classifies the result of applying one validation decision.
type decisionOutcome uint8

const (
	decisionOutcomeUnspecified decisionOutcome = iota
	decisionApplied                            // Applied to a pending or installed route.
	decisionIgnored                            // Ignored: stale generation, validation disabled, non-prefix family, or unadmitted source.
	decisionEarly                              // Buffered ahead of its UPDATE (versioned, non-zero MsgID).
	decisionDropped                            // Dropped: unversioned (MsgID == 0) with no pending or installed route stored.
)

// pendingRoute stores a route awaiting validation. Its attributes, next hop and
// provenance stand in the peer's table, under the one reference it holds.
type pendingRoute struct {
	peerAddr   receivedPeer
	routeKey   compactRouteKey // The key it is installed under.
	update     receivedRef     // Held until the route is installed or dropped.
	nlri       []byte          // The route's own NLRI, without its Path Identifier.
	verdict    routeVerdict    // What it is installed with.
	receivedAt time.Time
}

// pendingKey builds a lookup key for the pending routes map.
func pendingKey(peerAddr receivedPeer, routeKey compactRouteKey) compactPendingKey {
	return compactPendingKey{Peer: peerAddr, Route: routeKey}
}

// promoteToInstalled installs a pending route and gives back the reference it
// held. The caller MUST have taken pr out of r.pending, or never put it there,
// and MUST NOT use it afterwards. Caller must hold r.mu write lock.
func (r *AdjRIBInManager) promoteToInstalled(pr *pendingRoute, validationState uint8) {
	pr.verdict.validationState = validationState
	table := r.store.table(pr.peerAddr)
	facts := table.updateFacts(pr.update)
	err := r.installLocked(pr.peerAddr, pr.routeKey, pr.nlri, pr.update, pr.verdict)
	table.release(pr.update)
	if err != nil {
		r.refuseRouteLocked(pr.peerAddr, pr.routeKey, facts.connectionID, facts.messageID, err)
		return
	}
	r.noteValidationChange(pr.peerAddr, pr.routeKey)
}

// applyToInstalled applies a decision only to the matching UPDATE generation.
// A newer versioned decision waits for its route and makes the previous path
// ineligible immediately so a failed replacement cannot leave it active. An
// unversioned decision (MsgID == 0) applies only to the currently installed
// route of the matching connection and never marks another connection's route
// ineligible.
// Caller MUST hold mu and finish with unlockValidation.
func (r *AdjRIBInManager) applyToInstalled(peerAddr receivedPeer, routeKey compactRouteKey, d *rpc.ValidationDecision) bool {
	route, ok := r.store.table(peerAddr).lookup(routeKey)
	if !ok {
		return false
	}
	facts := route.facts()
	verdict := facts.routeVerdict
	if d.ConnectionID != facts.connectionID {
		if d.ConnectionID < facts.connectionID {
			return true
		}
		if d.MsgID == 0 {
			return false
		}
		verdict.ineligible = true
		r.setVerdictLocked(peerAddr, route, verdict)
		r.noteValidationChange(peerAddr, routeKey)
		return false
	}
	if d.MsgID != 0 {
		if d.MsgID != facts.messageID {
			if d.MsgID < facts.messageID {
				return true
			}
			verdict.ineligible = true
			r.setVerdictLocked(peerAddr, route, verdict)
			r.noteValidationChange(peerAddr, routeKey)
			return false
		}
	}
	verdict.validationState = d.ValState
	verdict.ineligible = d.Ineligible
	if facts.importFiltered {
		// RFC 7947 Section 2.1: an import-filtered route stays retained in the
		// Adj-RIB-In and cannot be deleted or promoted to eligible by a
		// subsequent origin-validation decision.
		r.setVerdictLocked(peerAddr, route, verdict)
		r.noteValidationChange(peerAddr, routeKey)
		return true
	}
	if !d.Accept && !d.Ineligible {
		r.removeInstalled(peerAddr, routeKey)
		return true
	}
	// draft-ietf-sidrops-aspa-verification-28 Section 5.7: an Invalid
	// route "MUST be kept in the Adj-RIB-In for potential future re-evaluation".
	r.setVerdictLocked(peerAddr, route, verdict)
	if facts.ineligible && d.Accept {
		// Recovery must appear after an existing replay cursor.
		r.resequenceLocked(peerAddr, routeKey)
	}
	r.noteValidationChange(peerAddr, routeKey)
	return true
}

// applyDecision is shared by typed, batch-text and individual text commands.
// Versioned decisions (MsgID != 0) buffer ahead of their UPDATE and return
// decisionEarly. Unversioned decisions (MsgID == 0) apply only to a pending
// or installed route currently stored and otherwise return decisionDropped
// without buffering.
// Caller MUST hold mu and finish with unlockValidation.
func (r *AdjRIBInManager) applyDecision(peer receivedPeer, key compactRouteKey, d *rpc.ValidationDecision) decisionOutcome {
	if !r.sourceDecisionAdmittedLocked(peer, key, d) {
		return decisionIgnored
	}
	if !r.validationEnabled {
		return decisionIgnored
	}
	if !isSimplePrefixFamily(key.Fam) {
		return decisionIgnored
	}
	pKey := pendingKey(peer, key)
	if newer := r.earlyDecisions[pKey]; newer != nil {
		if receivedBefore(d.ConnectionID, d.MsgID, newer.connectionID, newer.msgID) {
			return decisionIgnored
		}
	}
	if pr, ok := r.pending[pKey]; ok {
		facts := r.pendingFactsLocked(pr)
		if d.ConnectionID != facts.connectionID {
			if d.ConnectionID < facts.connectionID {
				return decisionIgnored
			}
			return r.bufferOrDropEarlyLocked(peer, key, d)
		}
		if d.MsgID != 0 {
			if d.MsgID != facts.messageID {
				if d.MsgID < facts.messageID {
					return decisionIgnored
				}
				return r.bufferOrDropEarlyLocked(peer, key, d)
			}
		}
		if d.Accept || d.Ineligible {
			delete(r.pending, pKey)
			pr.verdict.ineligible = d.Ineligible
			r.promoteToInstalled(pr, d.ValState)
		} else {
			r.dropPendingLocked(pKey)
			r.removeInstalled(peer, key)
		}
		return decisionApplied
	}
	if r.applyToInstalled(peer, key, d) {
		return decisionApplied
	}
	return r.bufferOrDropEarlyLocked(peer, key, d)
}

// bufferOrDropEarlyLocked buffers a versioned decision through storeEarlyDecision
// or drops an unversioned decision (MsgID == 0) and increments the status counter.
// Caller MUST hold r.mu write lock.
func (r *AdjRIBInManager) bufferOrDropEarlyLocked(peer receivedPeer, key compactRouteKey, d *rpc.ValidationDecision) decisionOutcome {
	if r.storeEarlyDecision(peer, key, d) {
		return decisionEarly
	}
	if d.MsgID == 0 {
		r.droppedValidationDecisions++
		return decisionDropped
	}
	return decisionIgnored
}

// sweepExpiredPending promotes pending routes that have exceeded the validation timeout,
// and drops the timeout records that are too old to report.
// Caller must hold r.mu write lock.
func (r *AdjRIBInManager) sweepExpiredPending() {
	now := r.now()
	r.pruneValidationTimeoutsLocked(now)
	timeout := r.validationTimeout
	if timeout == 0 {
		timeout = defaultValidationTimeout
	}

	for key, pr := range r.pending {
		if now.Sub(pr.receivedAt) <= timeout {
			continue
		}
		if ed := r.earlyDecisions[key]; ed != nil {
			facts := r.pendingFactsLocked(pr)
			if receivedBefore(facts.connectionID, facts.messageID, ed.connectionID, ed.msgID) {
				continue
			}
		}
		logger().Warn("validation timeout, promoting route (fail-open)",
			"code", codeDoctorBGPValidationTimeout, "fix", fixShowRPKI,
			"peer", pr.peerAddr.address, "peer-owner", pr.peerAddr.owner, "family", key.Route.Fam, "prefix", key.Route.routeName())
		r.recordValidationTimeoutLocked(pr.peerAddr, now)
		delete(r.pending, key)
		r.promoteToInstalled(pr, ValidationNotValidated)
	}
}

// clearPeerPending removes all pending routes and early decisions for a peer.
// Caller must hold r.mu write lock.
func (r *AdjRIBInManager) clearPeerPending(peerAddr receivedPeer) {
	for key := range r.pending {
		if key.Peer == peerAddr {
			r.noteValidationChange(peerAddr, key.Route)
			r.dropPendingLocked(key)
		}
	}
	for key := range r.earlyDecisions {
		if key.Peer == peerAddr {
			delete(r.earlyDecisions, key)
		}
	}
}

// removePending removes a specific pending route by routeKey.
// Caller must hold r.mu write lock. The change is noted before the delete,
// while the route still supplies the NLRI that names it (noteValidationChange).
func (r *AdjRIBInManager) removePending(peerAddr receivedPeer, routeKey compactRouteKey) {
	r.noteValidationChange(peerAddr, routeKey)
	key := pendingKey(peerAddr, routeKey)
	r.dropPendingLocked(key)
	delete(r.earlyDecisions, key)
}

// parseValidationState converts a string state argument to an RFC 6811 state.
//
// RFC requirement: RFC6811-2-1 -- RFC 6811 Section 2 requires the route's
// validation state to reflect the lookup result. Valid, NotFound, and Invalid
// are all lookup results, so an operator policy that accepts Invalid must be
// able to retain state 3 on the route.
func parseValidationState(s string) (uint8, error) {
	switch s {
	case "1":
		return ValidationValid, nil
	case "2":
		return ValidationNotFound, nil
	case "3":
		return ValidationInvalid, nil
	default:
		return 0, fmt.Errorf("invalid validation state: %s (expected 1=Valid, 2=NotFound, or 3=Invalid)", s)
	}
}

// earlyDecision stores a validation decision that arrived before the route.
type earlyDecision struct {
	action       earlyAction
	state        uint8
	msgID        uint64
	connectionID uint64
	receivedAt   time.Time
}

type earlyAction uint8

const (
	earlyAccept     earlyAction = 1
	earlyReject     earlyAction = 2
	earlyIneligible earlyAction = 3
)

// earlyDecisionTimeout is how long an early decision stays buffered.
// Expiry means the route never arrived, which indicates a bug.
const earlyDecisionTimeout = 1 * time.Minute

// applyEarlyDecision checks for a buffered versioned decision matching pr's
// exact connection and MsgID, and applies it to a newly-pending route.
// storeEarlyDecision admits only non-zero MsgIDs, so matching compares MsgID
// strictly by equality. Returns true if a decision was found and applied: pr is
// then installed or dropped, and what it held is given back.
// Caller must hold r.mu write lock.
func (r *AdjRIBInManager) applyEarlyDecision(peerAddr receivedPeer, routeKey compactRouteKey, pr *pendingRoute) bool {
	key := pendingKey(peerAddr, routeKey)
	// This arrival supersedes any older pending route even when its decision
	// is already buffered and it bypasses the pending timeout queue entirely.
	r.dropPendingLocked(key)
	ed, ok := r.earlyDecisions[key]
	if !ok {
		return false
	}
	facts := r.pendingFactsLocked(pr)
	if ed.connectionID != facts.connectionID {
		if ed.connectionID < facts.connectionID {
			delete(r.earlyDecisions, key)
		}
		return false
	}
	if ed.msgID != facts.messageID {
		if ed.msgID < facts.messageID {
			delete(r.earlyDecisions, key)
		}
		return false
	}
	delete(r.earlyDecisions, key)
	switch ed.action {
	case earlyAccept:
		r.promoteToInstalled(pr, ed.state)
	case earlyIneligible:
		pr.verdict.ineligible = true
		r.promoteToInstalled(pr, ed.state)
	case earlyReject:
		logger().Debug("applied early reject", "peer", peerAddr.address, "peer-owner", peerAddr.owner)
		r.store.table(peerAddr).release(pr.update)
		r.removeInstalled(peerAddr, routeKey)
	default:
		panic("BUG: invalid early validation action")
	}
	return true
}

// storeEarlyDecision buffers a versioned validation decision (non-zero MsgID)
// for a route not yet pending. Unversioned decisions (MsgID == 0) are never
// buffered and return false so the early-decision buffer never holds a zero
// MsgID entry.
// Caller must hold r.mu write lock.
func (r *AdjRIBInManager) storeEarlyDecision(peerAddr receivedPeer, routeKey compactRouteKey, d *rpc.ValidationDecision) bool {
	if d.MsgID == 0 {
		return false
	}
	key := pendingKey(peerAddr, routeKey)
	if old := r.earlyDecisions[key]; old != nil {
		if receivedBefore(d.ConnectionID, d.MsgID, old.connectionID, old.msgID) {
			return false
		}
	}
	action := earlyReject
	if d.Accept {
		action = earlyAccept
	}
	if d.Ineligible {
		action = earlyIneligible
	}
	r.earlyDecisions[key] = &earlyDecision{
		action: action, state: d.ValState, msgID: d.MsgID, connectionID: d.ConnectionID, receivedAt: time.Now(),
	}
	return true
}

// installedBeforeLocked reports whether the installed route of key arrived
// before the UPDATE that decision names. Caller MUST hold mu.
func (r *AdjRIBInManager) installedBeforeLocked(key compactPendingKey, decision *earlyDecision) bool {
	route, ok := r.store.table(key.Peer).lookup(key.Route)
	if !ok {
		return false
	}
	facts := route.facts()
	return receivedBefore(facts.connectionID, facts.messageID, decision.connectionID, decision.msgID)
}

// sweepExpiredEarlyDecisions removes stale decisions without a predecessor.
// A known replacement must keep blocking its predecessor until receive,
// withdrawal, or session removal resolves it; expiration cannot revive it.
// Every buffered entry carries a non-zero MsgID (storeEarlyDecision); the zero
// guard in receivedBefore remains only for stored routes with MsgID 0 (R-4,
// unreachable in a daemon because reactor.nextMsgID starts at 1).
// Caller must hold r.mu write lock.
func (r *AdjRIBInManager) sweepExpiredEarlyDecisions() {
	now := time.Now()
	for key, ed := range r.earlyDecisions {
		if now.Sub(ed.receivedAt) > earlyDecisionTimeout {
			if pending := r.pending[key]; pending != nil {
				facts := r.pendingFactsLocked(pending)
				if receivedBefore(facts.connectionID, facts.messageID, ed.connectionID, ed.msgID) {
					continue
				}
			}
			if r.installedBeforeLocked(key, ed) {
				continue
			}
			logger().Info("early validation decision expired without matching route",
				"key", key, "action", ed.action, "age", now.Sub(ed.receivedAt))
			delete(r.earlyDecisions, key)
		}
	}
}

// sweepInterval is the period between timeout scans.
const sweepInterval = 5 * time.Second

// startTimeoutScanner launches a long-lived goroutine that periodically
// promotes expired pending routes (fail-open). Closing stopCh requests stop;
// the returned channel closes after the worker's final publication settles.
// Its owner MUST await that completion before reading failure or releasing state.
func (r *AdjRIBInManager) startTimeoutScanner(stopCh <-chan struct{}) <-chan struct{} {
	done := make(chan struct{})
	go r.runTimeoutScanner(stopCh, done)
	return done
}

// runTimeoutScanner owns the timer and MUST acknowledge completion on every exit
// after its final publication settles.
func (r *AdjRIBInManager) runTimeoutScanner(stopCh <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	ticker := time.NewTicker(sweepInterval)
	defer ticker.Stop()
	for {
		select {
		case <-stopCh:
			return
		case <-ticker.C:
			if err := r.admitMutation(false); err != nil {
				return
			}
			r.mu.Lock()
			r.sweepExpiredPending()
			r.sweepExpiredEarlyDecisions()
			r.unlockValidation()
			r.mutationMu.Unlock()
		}
	}
}
