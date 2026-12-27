// Design: docs/architecture/config/transaction-protocol.md -- the transaction deadline
// Related: orchestrator.go -- the phases these deadlines bound
// Related: config_tx_bridge.go -- turns the deadline into each plugin RPC's context deadline

package transaction

import "time"

// RoutingStaggerAllowance returns the total inter-protocol stagger time owed
// for distinct (owner, distance) routing buckets in Phase 5b:
// max(0, distinctBuckets-1) * stagger. Zero or one routing bucket incurs zero
// stagger allowance, and multiple VRFs sharing one (owner, distance) bucket add
// zero extra stagger. Callers such as plugin/server and cmd/ze/hub add this
// allowance to the outer reload timeout so multi-protocol staggered commits do
// not hit a fixed timeout.
func RoutingStaggerAllowance(participants []Participant, stagger time.Duration) time.Duration {
	if stagger <= 0 {
		return 0
	}
	seen := make(map[RoutingBucket]struct{}, len(participants))
	for _, p := range participants {
		if !p.HasRoutingPriority() {
			continue
		}
		if p.Name == "" {
			continue
		}
		for _, bucket := range participantRoutingBuckets(p) {
			seen[RoutingBucket{Owner: p.Name, Distance: bucket.Distance}] = struct{}{}
		}
	}
	if len(seen) < 2 {
		return 0
	}
	return time.Duration(len(seen)-1) * stagger
}

func (o *TxCoordinator) computeVerifyDeadline() time.Duration {
	if o.verifyDeadlineOverride > 0 {
		return o.verifyDeadlineOverride
	}
	return o.computeSequentialDeadline(func(p Participant) int { return p.VerifyBudget })
}

// computeBaseApplyDeadline returns the unstaggered apply deadline: the override
// if set, otherwise the sequential sum of participant apply budgets (30s when
// none are declared). Rollback uses this base because rollback runs unstaggered.
func (o *TxCoordinator) computeBaseApplyDeadline() time.Duration {
	if o.applyDeadlineOverride > 0 {
		return o.applyDeadlineOverride
	}
	return o.computeSequentialDeadline(func(p Participant) int { return p.ApplyBudget })
}

func (o *TxCoordinator) computeApplyDeadline() time.Duration {
	if o.applyDeadlineOverride > 0 {
		return o.applyDeadlineOverride
	}
	return o.computeBaseApplyDeadline() + RoutingStaggerAllowance(o.participants, o.routingStagger)
}

// computeSequentialDeadline sums every participant's budget, because a phase
// reaches its participants one at a time and the deadline covers the whole
// phase.
//
// Every participant is in the sum, including one that joined the transaction
// with no diff. A plugin that declares a decomposition joins every reload
// (appendDecomposingPlugins, internal/component/plugin/server/reload.go), and
// it receives no verify and no section apply; what it does receive is one
// per-operation apply for each operation it emits, carrying the same absolute
// instant this duration produced. The binder the requirement is about is
// exactly that participant: its own config did not change and it still stops
// and starts a session. Dropping the diffless from the sum would therefore
// shorten the deadline for work the transaction really does.
//
// What the sum over-counts is a decomposing plugin that emits nothing this
// time, and no reading of the participants can tell that before the planner
// has run. The cost is one budget's worth of extra wait for a plugin that has
// hung, never a false abort of a reload that is applying correctly, which is
// the direction this function is written to err in.
//
// Nothing in a transaction phase runs concurrently, on either path. An engine
// handler fires inside the emitter's goroutine (Server.dispatchEngineEvent),
// and the bridge performs the plugin RPC inside that handler, so a publish
// returns only after the plugin has answered (configTxBridge, "Concurrency
// model"). The ordered path then applies one node at a time
// (OperationExecutor.Execute), and every node carries the ONE absolute
// instant runOperationPath derives from this duration, which the bridge turns
// into each RPC's context deadline (deadlineCtx). The last plugin in the
// sequence gets what the earlier ones left.
//
// So the phase can cost the sum of what its participants declared, and a
// deadline sized for one of them aborts a transaction that was applying
// correctly. Until 2026-09-11 this function took the max within a dependency
// tier and summed the tiers, on the premise that a tier ran concurrently. No
// tier ever did.
//
// The cost of the sum is the time a HUNG plugin takes to be noticed, which
// grows with the participant count. That is the trade: a late abort of a
// broken reload, against a false abort of a working one.
//
// A participant that declared no budget contributes nothing, and a set that
// declares nothing at all takes the 30-second default rather than a zero
// deadline, which would time out before the first plugin answered.
func (o *TxCoordinator) computeSequentialDeadline(budget func(Participant) int) time.Duration {
	totalSecs := 0
	for _, p := range o.participants {
		secs := capBudget(budget(p))
		if secs <= 0 {
			continue
		}
		totalSecs += secs
	}

	if totalSecs == 0 {
		return 30 * time.Second
	}
	return time.Duration(totalSecs) * time.Second
}

// capBudget clamps a budget to MaxBudgetSeconds.
func capBudget(secs int) int {
	if secs > MaxBudgetSeconds {
		return MaxBudgetSeconds
	}
	return secs
}

// updateParticipantApplyBudget updates a participant's apply budget.
// Caller MUST hold o.mu.
func (o *TxCoordinator) updateParticipantApplyBudget(name string, secs int) {
	secs = capBudget(secs)
	for i := range o.participants {
		if o.participants[i].Name == name {
			o.participants[i].ApplyBudget = secs
			return
		}
	}
}

// updateParticipantVerifyBudget updates a participant's verify budget.
// Caller MUST hold o.mu.
func (o *TxCoordinator) updateParticipantVerifyBudget(name string, secs int) {
	secs = capBudget(secs)
	for i := range o.participants {
		if o.participants[i].Name == name {
			o.participants[i].VerifyBudget = secs
			return
		}
	}
}

func (o *TxCoordinator) computeRollbackDeadline() time.Duration {
	o.mu.Lock()
	baseDL := o.applyBaseDeadline
	if baseDL == 0 {
		baseDL = o.applyDeadline
	}
	o.mu.Unlock()
	if baseDL == 0 {
		return 90 * time.Second
	}
	return 3 * baseDL
}
