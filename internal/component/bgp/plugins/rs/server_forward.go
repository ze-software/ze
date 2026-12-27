// Design: docs/architecture/plugin/rib-storage-design.md -- original RS output snapshots.
// Related: worker.go -- one source lane owns each batch through final flush.
package rs

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

type forwardBatch struct {
	ids       []uint64
	targetBuf []rpc.ForwardTarget
	targets   []rpc.ForwardTarget
	processed uint64
	parked    []parkedValidation
}

// Selection captures the complete original target tuple while mu is held.
// A named sibling sharing the source address remains a separate recipient.
func (rs *routeServer) selectForwardTargets(buf []rpc.ForwardTarget, source workerKey, msgID uint64, families map[family.Family]bool) []rpc.ForwardTarget {
	buf = buf[:0]
	if rs.peers[source].nonRSClient() {
		return buf
	}
	for key, peer := range rs.peers {
		if key.owner == source.owner {
			continue
		}
		if !peer.updateTarget() {
			continue
		}
		if msgID != 0 {
			if msgID <= peer.ForwardFrom {
				continue
			}
		}
		if peer.Families != nil {
			any := false
			for fam := range families {
				if peer.SupportsFamily(fam) {
					any = true
					break
				}
			}
			if !any {
				continue
			}
		}
		target, err := targetOf(key, peer)
		if err != nil {
			rs.warnLifecycle("cached forward target refused", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err, "peer-owner", key.owner)
			continue
		}
		buf = append(buf, target)
	}
	slices.SortFunc(buf, compareForwardTarget)
	return buf
}

func compareForwardTarget(a, b rpc.ForwardTarget) int {
	if order := strings.Compare(a.Destination, b.Destination); order != 0 {
		return order
	}
	if a.DestinationOwner < b.DestinationOwner {
		return -1
	}
	if a.DestinationOwner > b.DestinationOwner {
		return 1
	}
	if a.DestinationSession < b.DestinationSession {
		return -1
	}
	if a.DestinationSession > b.DestinationSession {
		return 1
	}
	return 0
}

// explainNoTarget lists every recorded peer actor and its state: the evidence
// for why a forward found no target.
func (rs *routeServer) explainNoTarget() string {
	var message textbuf.Buffer
	for key, peer := range rs.peers {
		message.Str(key.address.String()).Str(" owner=").Uint(key.owner).Str(" session=").Uint(peer.DestinationSession).Str(" up=")
		if peer.Up {
			message.Str("true")
		} else {
			message.Str("false")
		}
		message.Byte(' ')
	}
	if message.Len() == 0 {
		return "no original peer actors recorded"
	}
	return message.String()
}

func (rs *routeServer) batchForwardUpdate(key workerKey, sourcePeer string, msgID uint64, families map[family.Family]bool) {
	rs.forwardUpdate(key, sourcePeer, updateFacts{msgID: msgID, families: families})
}

// updateFacts is what the live forward and its discard report read of one
// UPDATE, taken from it before it is forwarded.
type updateFacts struct {
	msgID    uint64
	taken    uint64 // workItem.taken
	families map[family.Family]bool
	// withdraws says that the UPDATE removes a route: its loss is an error.
	withdraws bool
	// endOfRIB says that the UPDATE is an End-of-RIB marker, which names no route.
	endOfRIB bool
}

// replayCovers reports whether the peer-up replays account for an UPDATE from
// source that no live target takes, so that nothing is lost. Every client that
// is up and negotiated a family of the UPDATE has to be covered
// (replayCarries): one that is not makes the answer false, whatever the replays
// of the others carry. With no such client the answer is false too.
//
// The caller MUST hold rs.mu.
func (rs *routeServer) replayCovers(source workerKey, update updateFacts) bool {
	covered := false
	for key, peer := range rs.peers {
		if key.owner == source.owner {
			continue
		}
		if !peer.updateTarget() {
			continue
		}
		for fam := range update.families {
			if !peer.SupportsFamily(fam) {
				continue
			}
			if !rs.replayCarries(key, peer, fam, update) {
				return false
			}
			covered = true
		}
	}
	return covered
}

// replayCarries reports whether the replay of client peer leaves it right about
// fam after update. The client needs an output receipt (targetOf), a replay it
// was owed (no InitialReplay for an attached client) that has not failed, and a
// cut at or above the UPDATE (PeerState.ForwardFrom).
//
// A FlowSpec rule does not depend on the receive store: the RIB supplies the
// replay (replayFlowSpecs), and a removed rule is withdrawn by the validation
// relay (relayFlowSpecValidation). Any other family needs bgp-adj-rib-in, and an
// UPDATE the replay waited for (waitReplaySources): the store holds its routes
// and has dropped the ones it withdraws before the first page is read.
//
// The replay did not wait for an UPDATE numbered at or below the cut that this
// plugin took after the client came up. Its withdrawal still reaches the client
// with receive validation on, because the store then relays every removal
// (replayValidation, which no cut holds back).
//
// The caller MUST hold rs.mu.
func (rs *routeServer) replayCarries(key workerKey, peer *PeerState, fam family.Family, update updateFacts) bool {
	// refuse-by-default: guards replayCovers -- handleStateUp refused this client's replay, so nothing carries the UPDATE to it and the loss is reported
	if _, err := targetOf(key, peer); err != nil {
		return false
	}
	if peer.InitialReplay == 0 {
		return false
	}
	if peer.replayFailure != nil {
		return false
	}
	if update.msgID > peer.ForwardFrom {
		return false
	}
	if ribevents.IsFlowSpec(fam) {
		return true
	}
	if rs.replayStoreAbsent {
		return false
	}
	if update.taken <= peer.forwardFromTaken {
		return true
	}
	if !update.withdraws {
		return false
	}
	if !ribevents.ValidationEnabled() {
		return false
	}
	return isRSSimplePrefixFamily(fam)
}

// forwardUpdate queues one UPDATE for every live target. An UPDATE with no live
// target is reported as discarded, unless the peer-up replays account for it
// (replayCovers) or it is an End-of-RIB marker.
func (rs *routeServer) forwardUpdate(key workerKey, sourcePeer string, update updateFacts) {
	batch := rs.workerBatch(key)
	rs.mu.RLock()
	batch.targetBuf = rs.selectForwardTargets(batch.targetBuf, key, update.msgID, update.families)
	discarded := false
	if len(batch.targetBuf) == 0 {
		// RFC 4724 Section 2: "An UPDATE message with no reachable Network Layer
		// Reachability Information (NLRI) and empty withdrawn NLRI is specified as
		// the End-of-RIB marker": dropping it loses no route.
		if !update.endOfRIB {
			discarded = !rs.replayCovers(key, update)
		}
	}
	rs.mu.RUnlock()
	if discarded {
		if held, reason, due := rs.admitDiscardReport(key, update.withdraws); due {
			rs.reportForwardDiscarded(sourcePeer, key.owner, update.msgID, reason, update.withdraws, held)
		}
	}
	rs.accumulateForward(batch, update.msgID, batch.targetBuf)
}

// A skip receipt already names the exact original UP. Its endpoint is display
// data; only owner plus destination session selects the actor under mu.
// This engine handback still needs its definitive response even if the
// operator did not grant this process ordinary UPDATE output to that peer.
// An error says that the target names no client (rpc.ForwardTarget.Address), so
// nobody can tell whether one is owed the UPDATE. False with no error says that
// the target is owed nothing. The caller MUST hold rs.mu.
func (rs *routeServer) fastPathOwedTarget(target rpc.ForwardTarget, source workerKey, msgID uint64, families map[family.Family]bool) (bool, error) {
	if target.DestinationOwner == source.owner {
		return false, nil
	}
	address, err := target.Address()
	if err != nil {
		return false, err
	}
	for key, peer := range rs.peers {
		if key.owner != target.DestinationOwner {
			continue
		}
		if peer.DestinationSession != target.DestinationSession {
			continue
		}
		if key.address != address {
			return false, nil
		}
		if !peer.Up {
			return false, nil
		}
		if !peer.RSClient {
			return false, nil
		}
		if msgID != 0 {
			if msgID <= peer.ForwardFrom {
				return false, nil
			}
		}
		if peer.Families == nil {
			return true, nil
		}
		for fam := range families {
			if peer.SupportsFamily(fam) {
				return true, nil
			}
		}
		return false, nil
	}
	return false, nil
}

func (rs *routeServer) batchForwardUpdateSkipped(key workerKey, msgID uint64, families map[family.Family]bool, skipped []rpc.ForwardTarget) {
	batch := rs.workerBatch(key)
	rs.mu.RLock()
	if rs.peers[key].nonRSClient() {
		batch.targetBuf = batch.targetBuf[:0]
		rs.mu.RUnlock()
		rs.accumulateForward(batch, msgID, nil)
		return
	}
	targets := batch.targetBuf[:0]
	var refused uint64
	var refusal error
	for _, target := range skipped {
		owed, err := rs.fastPathOwedTarget(target, key, msgID, families)
		if err != nil {
			refused++
			refusal = err
			continue
		}
		if owed {
			if !slices.Contains(targets, target) {
				targets = append(targets, target)
			}
		}
	}
	for targetKey, peer := range rs.peers {
		if !peer.updateTarget() {
			continue
		}
		if msgID >= peer.InitialReplay {
			continue
		}
		target, err := targetOf(targetKey, peer)
		if err != nil {
			continue
		}
		if slices.Contains(targets, target) {
			continue
		}
		owed, err := rs.fastPathOwedTarget(target, key, msgID, families)
		if err != nil {
			refused++
			refusal = err
			continue
		}
		if owed {
			targets = append(targets, target)
		}
	}
	batch.targetBuf = targets
	rs.mu.RUnlock()
	if refused != 0 {
		rs.warnHandbackRefused(key, msgID, refused, refusal)
	}
	slices.SortFunc(targets, compareForwardTarget)
	rs.accumulateForward(batch, msgID, targets)
}

func (rs *routeServer) accumulateForward(batch *forwardBatch, msgID uint64, targets []rpc.ForwardTarget) {
	if len(targets) == 0 {
		rs.releaseCache(msgID)
		return
	}
	if !slices.Equal(batch.targets, targets) {
		rs.flushBatch(batch)
		batch.ids = batch.ids[:0]
		batch.targets = append(batch.targets[:0], targets...)
	}
	batch.ids = append(batch.ids, msgID)
	if len(batch.ids) >= maxBatchSize {
		rs.flushBatch(batch)
		batch.ids = batch.ids[:0]
		batch.targets = batch.targets[:0]
	}
}

// ONE request carries all captured recipients. The engine performs one cache
// acknowledgement after their work joins; repeating IDs per target is invalid.
func (rs *routeServer) flushBatch(batch *forwardBatch) {
	if len(batch.ids) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(rs.replayParent(), forwardCachedTimeout)
	defer cancel()
	done := make(chan struct{})
	work, admitted := rs.outputs.begin(ctx, done)
	if !admitted {
		rs.rememberUnknownOutput(batch.targets, errors.New("actual cached output was not admitted before process stop"))
		return
	}
	rs.outputMu.Lock()
	if rs.outputTargets == nil {
		rs.outputTargets = make(map[chan struct{}][]rpc.ForwardTarget)
	}
	rs.outputTargets[done] = slices.Clone(batch.targets)
	rs.outputMu.Unlock()
	defer func() {
		rs.outputMu.Lock()
		delete(rs.outputTargets, done)
		rs.outputMu.Unlock()
		rs.outputs.finish(done)
	}()
	if rs.forwardCachedHook != nil {
		addresses := make([]string, 0, len(batch.targets))
		for _, target := range batch.targets {
			addresses = append(addresses, target.Destination)
		}
		rs.forwardCachedHook(batch.ids, addresses)
		return
	}
	if err := rs.plugin.ForwardCached(work, rpc.ForwardCachedInput{NetworkInstance: rs.networkInstance, IDs: batch.ids, Targets: batch.targets}); err != nil {
		rs.rememberUnknownOutput(batch.targets, err)
		rs.logEngineCallFailure("captured cached forward failed", err, "ids", len(batch.ids))
	}
}

func (rs *routeServer) flushWorkerBatch(key workerKey) {
	value, present := rs.batches.Load(key)
	if !present {
		return
	}
	batch, ok := value.(*forwardBatch)
	if !ok {
		return
	}
	rs.flushBatch(batch)
	batch.ids = batch.ids[:0]
	batch.targets = batch.targets[:0]
	if err := rs.releaseEmptySource(rs.replayParent(), key); err != nil {
		rs.warnLifecycle("empty original source release remains owed", "code", lifecycleDoctorCode, "fix", lifecycleDoctorFix, "error", err)
	}
}
