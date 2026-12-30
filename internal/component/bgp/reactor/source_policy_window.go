// Design: docs/architecture/forward-congestion-pool.md -- a change of the import policy and the changes that wait
// Design: docs/architecture/behavior/peer-lifecycle.md -- in-place import invalidation
// RFC: standards/rfc/short/rfc8212.md -- Section 3, a route needs an import policy that accepts it
// Related: source_policy_reload.go -- the coordinator that opens, aborts and closes the window
// Related: forward_pool.go -- the worker that judges what waited, and the queue that keeps it
// Related: adj_rib_out_released.go -- the receipts an invalidation removed
package reactor

// sourcePolicyWindow is one source's open in-place import invalidation, as
// the final writer reads it. Immutable once published (Peer.sourcePolicyWindow).
type sourcePolicyWindow struct {
	// from is the oldest epoch of the announcements that the policy before the
	// invalidation admitted. They are the ones whose fate the outcome decides.
	from uint64
	// applied is the epoch the invalidation's apply issued, the stamp of the
	// receipts destinations released for it.
	applied uint64
	// settled is set once the destination writers were joined and the owners are
	// asked to exclude the source's paths. No write under from may follow it.
	settled bool
	// aborted is set once the abort issued restore, the epoch under which
	// its owners re-send the released receipts.
	aborted bool
	restore uint64
	// answered is set once each owner answered the abort, with an error or
	// without. Until then bgp-rib can still deny the source, so an election for a
	// client would take another route than the one that waits for that client.
	answered bool
}

// sourcePolicyVerdict is what the import policy of a source says about an
// announcement that it admitted earlier (Peer.judgeSourcePolicy).
type sourcePolicyVerdict uint8

const (
	sourcePolicyVerdictUnspecified sourcePolicyVerdict = iota
	// sourcePolicyAdmits: the policy in force admitted the announcement.
	sourcePolicyAdmits
	// sourcePolicyRefuses: a policy that was replaced for good admitted it.
	sourcePolicyRefuses
	// sourcePolicyUndecided: an open invalidation excludes it, and an abort
	// would admit it again.
	sourcePolicyUndecided
	// sourcePolicyUnsettled is sourcePolicyUndecided while no owner was asked to
	// exclude the paths. A write that had begun before the invalidation may end.
	sourcePolicyUnsettled
)

// openSourcePolicyWindow advances the source's epoch for an invalidation's
// apply and opens its window. Only the coordinator calls it, with input
// paused.
//
// RFC 8212 Section 3: "Routes contained in an Adj-RIB-In associated with an
// EBGP peer SHALL NOT be considered eligible in the Decision Process if no
// explicit Import Policy has been applied."
func (p *Peer) openSourcePolicyWindow() uint64 {
	p.sourcePolicyMu.Lock()
	defer p.sourcePolicyMu.Unlock()
	from := p.sourcePolicyRestored
	if from == 0 {
		from = p.sourcePolicyEpoch.Load()
	}
	p.sourcePolicyRestored = 0
	next := p.advanceSourcePolicyEpochLocked()
	p.sourcePolicyWindow.Store(&sourcePolicyWindow{from: from, applied: next})
	return next
}

// settleSourcePolicyWindow records that the owners are asked from here on. The
// coordinator MUST have joined the destination writers, or have given up on one.
func (p *Peer) settleSourcePolicyWindow(window uint64) {
	p.sourcePolicyMu.Lock()
	defer p.sourcePolicyMu.Unlock()
	open := p.sourcePolicyWindow.Load()
	if open == nil {
		return
	}
	if open.applied != window {
		return
	}
	settled := *open
	settled.settled = true
	p.sourcePolicyWindow.Store(&settled)
}

// abortSourcePolicyWindow advances the source's epoch for the abort of an
// invalidation whose apply advanced it (an abort before that sends its owners
// target zero and calls nothing here). When the invalidation applied (window is its apply epoch and still
// open), the window records that this abort issued the new epoch, so its
// owners' re-sends of the receipts released under window are admitted
// (sentOwnerCurrent). The new epoch then also stands for the ones before the
// invalidation. An announcement that waited for a client is admitted again once the
// owners answered (answerSourcePolicyWindow), or once the window closes.
//
// RFC 8212 Section 3: "Routes contained in an Adj-RIB-In associated with an
// EBGP peer SHALL NOT be considered eligible in the Decision Process if no
// explicit Import Policy has been applied."
func (p *Peer) abortSourcePolicyWindow(window uint64) uint64 {
	p.sourcePolicyMu.Lock()
	defer p.sourcePolicyMu.Unlock()
	p.sourcePolicyRestored = 0
	next := p.advanceSourcePolicyEpochLocked()
	open := p.sourcePolicyWindow.Load()
	if open == nil {
		return next
	}
	if open.applied != window {
		return next
	}
	p.sourcePolicyRestored = open.from
	undone := *open
	undone.aborted, undone.restore = true, next
	p.sourcePolicyWindow.Store(&undone)
	return next
}

// answerSourcePolicyWindow records that each owner answered the abort of the
// invalidation whose apply issued window. An owner that failed has answered too:
// nothing else would end the wait before the transaction's receipt. The caller MUST
// wake the destinations after it (wakeSourceDestinations).
func (p *Peer) answerSourcePolicyWindow(window uint64) {
	p.sourcePolicyMu.Lock()
	defer p.sourcePolicyMu.Unlock()
	open := p.sourcePolicyWindow.Load()
	if open == nil {
		return
	}
	if open.applied != window {
		return
	}
	answered := *open
	answered.answered = true
	p.sourcePolicyWindow.Store(&answered)
}

// closeSourcePolicyWindow closes the window apply opened under window, and
// no later one.
func (p *Peer) closeSourcePolicyWindow(window uint64) {
	p.sourcePolicyMu.Lock()
	defer p.sourcePolicyMu.Unlock()
	open := p.sourcePolicyWindow.Load()
	if open == nil {
		return
	}
	if open.applied != window {
		return
	}
	p.sourcePolicyWindow.Store(nil)
}

// judgeSourcePolicy answers for an announcement that was admitted under epoch and
// has waited since. sourcePolicyCurrent only tells whether the epoch is still the
// live one. This also tells an announcement that an aborted invalidation left valid
// from one that a new policy rejects. That verdict comes after the owners answered the
// abort, not when it began.
//
// stamp is the epoch that a write of the announcement records: the live one, but its
// own while an open invalidation is not aborted, because the owners then withdraw it.
//
// Safe for concurrent use. It takes sourcePolicyMu alone, which is a leaf, so a
// caller may hold a writer's lock or the overflow lock.
func (p *Peer) judgeSourcePolicy(epoch uint64) (verdict sourcePolicyVerdict, stamp uint64) {
	live := p.sourcePolicyEpoch.Load()
	if epoch == 0 {
		return sourcePolicyRefuses, live // Unrecorded, as in sourcePolicyCurrent.
	}
	if epoch == live {
		return sourcePolicyAdmits, live
	}
	p.sourcePolicyMu.Lock()
	defer p.sourcePolicyMu.Unlock()
	live = p.sourcePolicyEpoch.Load()
	if epoch == live {
		return sourcePolicyAdmits, live
	}
	from := p.sourcePolicyRestored
	before := sourcePolicyAdmits
	stamp = live
	if open := p.sourcePolicyWindow.Load(); open != nil && !open.answered {
		from = open.from
		before = sourcePolicyUnsettled
		if open.settled {
			before = sourcePolicyUndecided
		}
		if !open.aborted {
			stamp = epoch
		}
	}
	if from == 0 {
		return sourcePolicyRefuses, live
	}
	if epoch < from {
		return sourcePolicyRefuses, live
	}
	if epoch > live {
		return sourcePolicyRefuses, live
	}
	return before, stamp
}

// followsSourcePolicy answers whether the worker judges item by the import policy of
// its source (judgeWaited): a forwarded announcement or withdrawal of a source, of a
// live change and of the initial update alike. It leaves out an item that names no
// source, as a carrier does, a write under another authority, which the final writer
// judges itself, and the restore of a route that an export policy took away
// (replayRestore).
func (item *fwdItem) followsSourcePolicy() bool {
	if item.receivedPeer == nil {
		return false
	}
	if item.authority != adjOutForwarded {
		return false
	}
	return !item.replayRestore
}

// awaitsSourcePolicy answers whether item must wait for the outcome of an open
// invalidation of its source: written now, it would be dropped, and nobody sends it
// again when the transaction is aborted. A withdrawal is right under both policies.
// An item whose source session ended is refused whatever the outcome.
//
// It takes no lock but the source's policy lock, so a caller may hold the overflow
// lock or a writer's lock.
func (item *fwdItem) awaitsSourcePolicy() bool {
	if item.initialUpdate {
		return false
	}
	if !item.followsSourcePolicy() {
		return false
	}
	if sourcePolicyCurrent(item.receivedPeer, item.sourcePolicyEpoch) {
		return false
	}
	verdict, _ := item.receivedPeer.judgeSourcePolicy(item.sourcePolicyEpoch)
	if verdict != sourcePolicyUndecided && verdict != sourcePolicyUnsettled {
		return false
	}
	if !forwardSourceCurrent(item.receivedPeer, item.receivedGeneration) {
		return false
	}
	return item.announces()
}

// judgeWaited judges the items of a batch by the import policies in force now, and
// answers whether one of them must wait (awaitsSourcePolicy). An item that an aborted
// invalidation left valid takes the live epoch, as the paths of the owners do
// (sourcepolicy abort), so the client's table and bgp-rib record it as current.
//
// The caller MUST be the client's worker and hold its writeMu: the join of an
// invalidation takes that lock, so an item admitted here is written before the join
// ends (judgedEpoch).
func judgeWaited(items []fwdItem) (waits bool) {
	for i := range items {
		item := &items[i]
		item.policyJudged = false
		if !item.followsSourcePolicy() {
			continue
		}
		if verdict, stamp := item.receivedPeer.judgeSourcePolicy(item.sourcePolicyEpoch); verdict == sourcePolicyAdmits {
			item.policyJudged = true
			item.sourcePolicyEpoch = stamp
			continue
		}
		if item.awaitsSourcePolicy() {
			waits = true
		}
	}
	return waits
}

// judgedEpoch answers the epoch under which the final writer records an announcement
// whose epoch is no longer the live one, or false when it must refuse it. It admits
// one case: the worker judged the item under this hold of writeMu, and the
// invalidation opened after that. Its join still waits for this hold, so the write
// comes before the owners are asked, and they withdraw it. Without that the item
// would be lost when the transaction is aborted. When the join gave up on this hold,
// the abort began with no owner asked, and the write stands.
//
// RFC 8212 Section 3: once the owners are asked (settled), the item is refused.
func (item *fwdItem) judgedEpoch(source *Peer, epoch uint64) (uint64, bool) {
	if !item.policyJudged {
		return 0, false
	}
	if source == nil {
		return 0, false
	}
	verdict, stamp := source.judgeSourcePolicy(epoch)
	switch verdict {
	case sourcePolicyAdmits, sourcePolicyUnsettled:
		return stamp, true
	case sourcePolicyVerdictUnspecified, sourcePolicyRefuses, sourcePolicyUndecided:
		return 0, false
	}
	panic("BUG: unknown source policy verdict")
}

// decidesReceipt answers whether a sent-owner write belongs to an invalidation that
// is open now: the withdrawal of a copy that a client was sent, or its restore, which
// carries the epoch that the abort issued. Such a write goes to the client at once,
// also when live changes wait for it. The receipt it names is known only while the
// window is open, so a restore that waited past it would be refused, and the client
// would be left without the route.
//
// The queue ahead of it loses nothing by that. An exact receipt names one version: a
// later version in the queue is written after it, and an earlier write of the same
// receipt finds it gone.
func (c *sourcePolicyCoordinator) decidesReceipt(receipt, epoch uint64, withdraw bool) bool {
	if receipt == 0 {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for source := range c.active {
		open := source.sourcePolicyWindow.Load()
		if open == nil {
			continue
		}
		if withdraw {
			return true
		}
		if !open.aborted {
			continue
		}
		if open.restore == epoch {
			return true
		}
	}
	return false
}

// wakeSourceDestinations has the worker of every destination of source look again at
// the announcements that waited for the outcome of its invalidation. It waits for no
// write. The caller MUST NOT hold r.mu.
func (r *Reactor) wakeSourceDestinations(source *Peer) {
	for _, destination := range r.destinationsOf(source) {
		destination.wakeForwardOverflow()
	}
}
