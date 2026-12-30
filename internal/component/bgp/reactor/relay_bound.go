// Design: docs/architecture/api/process-protocol.md -- joined original destination replay.
// Related: selected_flush.go -- shared synchronous forwarding item consumer.
// Detail: relay_bound_handover.go -- the live changes that the stage gives to the ordinary worker
package reactor

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// emptyBoundUpdate is a read-only sentinel passed to Session.sendUpdateCounted
// when the callback ignores its *message.Update parameter and writes staged
// items directly.
var emptyBoundUpdate message.Update //nolint:gochecknoglobals // immutable zero sentinel avoids per-flush heap allocation

// boundFlushInlineTargets is the number of distinct destination peers handled
// without heap allocation for visited tracking and pending target writes.
const boundFlushInlineTargets = 8

// boundForwardRequest holds one validated original destination and authenticated
// process lifetime. Its nil value denotes the existing unbound operation.
// It retains no routes or completion history after its synchronous call ends.
type boundForwardRequest struct {
	ctx             context.Context
	sender          plugin.Sender
	owner           plugin.SelectedOwner
	targets         []rpc.ForwardTarget
	resolved        map[*Peer]plugin.Sender // This call's captured target set; no persistent registry.
	targetError     error
	expectedSkipped atomic.Bool
	sourceEnded     atomic.Bool

	// Batch-scoped cancellation contexts cached across UPDATEs in one
	// ForwardUpdatesBound / RelayStoredRouteBound call. Released by
	// closeFlushContext before the request returns.
	batchManaged bool
	flushLease   *sourceReceiptLease
	flushCtx     context.Context
	flushCancel  context.CancelFunc
	flushStop    func() bool
}

// closeFlushContext stops and releases every batch-scoped cancellation context
// cached on this request. MUST be called before the request returns when
// batchManaged is true; flushContext also calls it when the lease changes.
func (request *boundForwardRequest) closeFlushContext() {
	if request.flushStop != nil {
		request.flushStop()
		request.flushStop = nil
	}
	if request.flushCancel != nil {
		request.flushCancel()
		request.flushCancel = nil
	}
	request.flushLease = nil
	request.flushCtx = nil
}

func requireBoundForwardContext(sender plugin.Sender, bound *boundForwardRequest) error {
	owner, _ := sender.Destination()
	if owner == 0 {
		return nil
	}
	if bound == nil {
		return errors.New("bound cached replay requires its context and authenticated process; use forward-cached or relay-stored-route with the original destination tuple")
	}
	return nil
}

func newBoundForwardRequest(ctx context.Context, sender plugin.Sender, owner plugin.SelectedOwner) (*boundForwardRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	destination, session := sender.Destination()
	if destination == 0 {
		return nil, errAdjOutSession
	}
	if session == 0 {
		return nil, errAdjOutSession
	}
	if !sender.SameIssuer(owner.Sender()) {
		return nil, errAdjOutProvenance
	}
	if err := owner.Current(); err != nil {
		return nil, err
	}
	return &boundForwardRequest{ctx: ctx, sender: sender, owner: owner}, nil
}
func (a *reactorAPIAdapter) RelayStoredRouteBound(ctx context.Context, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender, owner plugin.SelectedOwner) error {
	return a.RelayStoredRouteBoundInInstance(ctx, "", destination, routes, sender, owner)
}

// RelayStoredRouteBoundInInstance is RelayStoredRouteBound scoped strictly to
// networkInstance.
func (a *reactorAPIAdapter) RelayStoredRouteBoundInInstance(ctx context.Context, networkInstance string, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender, owner plugin.SelectedOwner) error {
	request, err := newBoundForwardRequest(ctx, sender, owner)
	if err != nil {
		return err
	}
	request.batchManaged = true
	defer request.closeFlushContext()
	return a.relayStoredRoutesInInstance(ctx, networkInstance, destination, routes, sender, request)
}

func (a *reactorAPIAdapter) ForwardUpdatesBound(ctx context.Context, ids []uint64, targets []rpc.ForwardTarget, name string, sender plugin.Sender, owner plugin.SelectedOwner) error {
	return a.ForwardUpdatesBoundInInstance(ctx, "", ids, targets, name, sender, owner)
}

// ForwardUpdatesBoundInInstance is ForwardUpdatesBound scoped strictly to
// networkInstance.
func (a *reactorAPIAdapter) ForwardUpdatesBoundInInstance(ctx context.Context, networkInstance string, ids []uint64, targets []rpc.ForwardTarget, name string, sender plugin.Sender, owner plugin.SelectedOwner) error {
	if !sender.SameIssuer(owner.Sender()) {
		return errAdjOutProvenance
	}
	if name != "" {
		actual, named := sender.Issuer()
		if !named {
			return errAdjOutProvenance
		}
		if actual != name {
			return errAdjOutProvenance
		}
	}
	defer a.ackBatch(ids, name)
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := owner.Current(); err != nil {
		return err
	}
	if len(targets) == 0 {
		return errNoDestinations
	}
	if len(targets) > maxForwardDestinations {
		return errNoDestinations
	}
	if err := rpc.ValidateForwardTargets(targets); err != nil {
		return err
	}
	request := &boundForwardRequest{
		ctx:          ctx,
		sender:       sender,
		owner:        owner,
		targets:      targets,
		resolved:     make(map[*Peer]plugin.Sender, len(targets)),
		batchManaged: true,
	}
	defer request.closeFlushContext()
	// Addresses constrain matching below. Their duplication is not deduplication
	// of owners: two captured peers at one display address stay distinct.
	destinations := make([]netip.AddrPort, 0, len(targets))
	for _, target := range targets {
		address, err := target.Address()
		if err != nil {
			return err
		}
		destinations = append(destinations, netip.AddrPortFrom(address, 0))
	}
	return a.forwardUpdatesInInstance(networkInstance, ids, destinations, name, sender, request)
}

func (a *reactorAPIAdapter) relayDestinationPeersInInstance(instance string, address netip.Addr, sender plugin.Sender, bound *boundForwardRequest, routes permissionRoutes) ([]*Peer, error) {
	if bound == nil {
		return a.resolveDestinationPeersInInstance(instance, []netip.AddrPort{netip.AddrPortFrom(address, 0)})
	}
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()
	return a.matchBoundDestinationInInstance(instance, selector.Addr(address), announceOrigin(sender), routes)
}

func (a *reactorAPIAdapter) cachedDestinationPeersInInstance(instance string, destinations []netip.AddrPort, sender plugin.Sender, bound *boundForwardRequest, routes permissionRoutes) ([]*Peer, error) {
	if bound == nil {
		return a.resolveDestinationPeersInInstance(instance, destinations)
	}
	a.r.mu.RLock()
	defer a.r.mu.RUnlock()
	peers := make([]*Peer, 0, len(bound.targets))
	for _, target := range bound.targets {
		address, err := target.Address()
		if err != nil {
			bound.targetError = errors.Join(bound.targetError, err)
			continue
		}
		narrowed, err := sender.WithDestination(target.DestinationOwner, target.DestinationSession)
		if err != nil {
			bound.targetError = errors.Join(bound.targetError, err)
			continue
		}
		matching, err := a.matchBoundDestinationInInstance(instance, selector.Addr(address), announceOrigin(narrowed), routes)
		if err != nil {
			bound.targetError = errors.Join(bound.targetError, err)
			continue
		}
		if len(matching) != 1 {
			bound.targetError = errors.Join(bound.targetError, errAdjOutSession)
			continue
		}
		peer := matching[0]
		bound.resolved[peer] = narrowed
		peers = append(peers, peer)
	}
	if len(peers) == 0 {
		return nil, errors.Join(errNoPeersMatch, bound.targetError)
	}
	return peers, nil
}

// senderFor returns only a captured target constraint. A missing target gives
// an unset sender so the final destination guard refuses it, never a fallback.
func (request *boundForwardRequest) senderFor(peer *Peer) plugin.Sender {
	if request.resolved != nil {
		return request.resolved[peer]
	}
	return request.sender
}

func relayOtherPeers(peers []*Peer, source *Peer) []*Peer {
	if !slices.Contains(peers, source) {
		return peers
	}
	selected := make([]*Peer, 0, len(peers)-1)
	for _, peer := range peers {
		if peer != source {
			selected = append(selected, peer)
		}
	}
	return selected
}
func (a *reactorAPIAdapter) relaySourceForRequest(ctx context.Context, address netip.Addr, route *rpc.StoredRoute, sender plugin.Sender, bound *boundForwardRequest) (relaySource, error) {
	return a.relaySourceForRequestInInstance(ctx, "", address, route, sender, bound)
}

func (a *reactorAPIAdapter) relaySourceForRequestInInstance(ctx context.Context, instance string, address netip.Addr, route *rpc.StoredRoute, sender plugin.Sender, bound *boundForwardRequest) (relaySource, error) {
	if bound == nil {
		return a.originalRelaySourceInInstance(instance, address, route, sender)
	}
	return a.coldBoundRelaySourceInInstance(ctx, instance, address, route, sender, bound)
}

// boundForwardStage borrows the existing exact process-owned source write until
// join completes. It owns only items materialized for this one UPDATE, bounded by its
// sections. An item that its client cannot take now leaves the stage for the client's
// own queue (relay_bound_handover.go), and join does not wait for it.
// pending, refused and cleanup carry the admitted writes from admit to join.
// updates and updateID name the cached UPDATE that the items read. The producer MUST
// set them before admit, while it holds a retain on that UPDATE.
type boundForwardStage struct {
	request     *boundForwardRequest
	source      sourceReceiptWrite
	updates     *RecentUpdateCache
	updateID    uint64
	items       []fwdItem
	inlineItems [4]fwdItem
	pendingBuf  [boundFlushInlineTargets]*boundForwardTargetWrite
	pending     []*boundForwardTargetWrite // Admitted writes, backed by pendingBuf up to its size.
	refused     error                      // What admit could not queue, reported by join.
	cleanup     func()                     // Ends a context private to this stage, nil when the request owns it.
	pooled      bool
}

// boundForwardStagePool recycles boundForwardStage values allocated by
// boundForwardRequest.stage. Stages are returned only from release() after
// join() has waited for every admitted target and all pointer fields are cleared.
var boundForwardStagePool sync.Pool //nolint:gochecknoglobals // hot-path pool avoids per-UPDATE stage allocation

func getBoundForwardStage(request *boundForwardRequest, write sourceReceiptWrite) *boundForwardStage {
	var stage *boundForwardStage
	if pooled, ok := boundForwardStagePool.Get().(*boundForwardStage); ok {
		stage = pooled
	}
	if stage == nil {
		stage = new(boundForwardStage)
	}
	stage.request = request
	stage.source = write
	stage.items = stage.inlineItems[:0]
	stage.pooled = true
	return stage
}

// stage acquires one original-source write guard. On success the caller MUST
// call release exactly once on every exit, including materialization or write
// failure. join MUST return before the caller releases the stage.
func (request *boundForwardRequest) stage(receipt, epoch uint64) (*boundForwardStage, error) {
	peer, err := sourceReceipts.originalPeer(receipt)
	if err != nil {
		return nil, err
	}
	source := sourceReceipts.recoverySource(receipt, peer.sourceOwner)
	if !source.ok {
		return nil, errRelayOriginalSource
	}
	if forwardSourceCurrent(peer, source.generation) {
		write, err := sourceReceipts.beginLive(receipt, request.owner, epoch)
		if err != nil {
			return nil, err
		}
		return getBoundForwardStage(request, write), nil
	}
	lease, err := sourceReceipts.ownedLease(receipt, request.owner)
	if err != nil {
		return nil, err
	}
	write, err := lease.begin(epoch)
	if err != nil {
		return nil, err
	}
	return getBoundForwardStage(request, write), nil
}
func cachedSourceForRequest(update *ReceivedUpdate, bound *boundForwardRequest) (forwardSourceInfo, *boundForwardStage, error) {
	if bound == nil {
		source, err := originalCachedSource(update)
		return source, nil, err
	}
	source, err := originalCachedFacts(update)
	if err != nil {
		return forwardSourceInfo{}, nil, err
	}
	stage, err := bound.stage(source.receipt, update.SourcePolicyEpoch)
	if err != nil {
		return forwardSourceInfo{}, nil, err
	}
	return source.info, stage, nil
}

// forwardOriginalCurrent reports whether update may be staged with source's
// facts. The session that received it is up, or a bound stage holds a write of
// its lease, or an election chose it and the electing process retains it
// (retainedElection). The last case permits staging alone: the destination's
// writer still needs a write token of the round (recoveryAdmission.admit,
// takeToken and covers), and leaves the route unsent without one.
// RFC 4724 Section 4.2: "The router MUST NOT differentiate between stale and
// other routing information during forwarding."
func forwardOriginalCurrent(update *ReceivedUpdate, source forwardSourceInfo) bool {
	if update.receivedPeer != source.peer {
		return false
	}
	if source.retainedElection {
		return true
	}
	if source.bound != nil {
		return source.bound.source.current() == nil
	}
	return forwardSourceCurrent(update.receivedPeer, update.receivedGeneration)
}
func (stage *boundForwardStage) current(peer *Peer, session *Session) error {
	if err := stage.request.owner.Current(); err != nil {
		return err
	}
	sender := stage.request.senderFor(peer)
	destination, publication := sender.Destination()
	if destination == 0 {
		return errAdjOutSession
	}
	if publication == 0 {
		return errAdjOutSession
	}
	if err := destinationCurrent(peer, session, sender); err != nil {
		return err
	}
	return stage.source.current()
}

// release MUST follow a successful stage exactly once, after join returned. The
// caller MUST release on failure as well as success.
func (stage *boundForwardStage) release() {
	for i := range stage.items {
		item := &stage.items[i]
		item.peer.reactor.fwdPool.releaseItem(item)
		if item.done != nil {
			item.done()
			item.done = nil
		}
	}
	clear(stage.items)
	clear(stage.inlineItems[:])
	clear(stage.pendingBuf[:])
	stage.items = nil
	source := stage.source
	stage.source = sourceReceiptWrite{}
	stage.request = nil
	stage.updates, stage.updateID = nil, 0
	pooled := stage.pooled
	stage.pooled = false
	source.complete()
	if pooled {
		boundForwardStagePool.Put(stage)
	}
}

// flushContext returns a cancellation context honoring request.ctx and
// lease.lifetime. The end of the source's session is deliberately not one of
// them: a write already begun is the destination's stream, and cutting it
// resets a healthy peer because another one departed. Such a write finishes
// inside the session's write budget, and the departure then withdraws what it
// sent; a write not yet recorded is refused (beginAdjOut). When the request is
// batch-managed by ForwardUpdatesBound or RelayStoredRouteBound, the derived
// contexts are cached across UPDATEs sharing the same source record/lease and
// released when the request returns. Standalone callers receive a cleanup
// function for this one stage.
func (stage *boundForwardStage) flushContext() (context.Context, func()) {
	lease := stage.source.lease
	if lease == nil {
		return stage.request.ctx, nil
	}
	req := stage.request
	if !req.batchManaged {
		ctx, cancel := context.WithCancel(req.ctx)
		stop := context.AfterFunc(lease.lifetime, cancel)
		return ctx, func() {
			stop()
			cancel()
		}
	}
	if req.flushLease == lease && req.flushCtx != nil {
		return req.flushCtx, nil
	}
	req.closeFlushContext()
	ctx, cancel := context.WithCancel(req.ctx)
	req.flushLease = lease
	req.flushCtx = ctx
	req.flushCancel = cancel
	req.flushStop = context.AfterFunc(lease.lifetime, cancel)
	return ctx, nil
}

// admit queues one carrier for each target of the staged items. The caller MUST
// hold the dispatch lock the items were judged under, so that a target's queue has
// the order of the verdicts, and MUST call join after it released that lock.
//
// admit never waits for a worker, a socket or a full queue. It takes the pool's
// locks alone, as the unbound rail does under the same lock (fwdPool.TryDispatch).
// A live change for a target behind its ordering hold, or whose bounded queue is
// full, goes to that target's ordinary queue and needs no join (handOver). A target
// it could not queue at all is reported by join.
func (stage *boundForwardStage) admit() {
	if len(stage.items) == 0 {
		return
	}
	var ctx context.Context
	ctx, stage.cleanup = stage.flushContext()
	// One carrier per actual target, bounded by the complete admitted target set.
	// All carriers MUST be dispatched before joining any blocked target.
	// Up to boundFlushInlineTargets distinct peers avoid heap allocations via
	// stack visitedInline and the pooled stage.pendingBuf backing array.
	var visitedInline [boundFlushInlineTargets]*Peer
	visitedCount := 0
	var visitedMap map[*Peer]struct{}
	stage.pending = stage.pendingBuf[:0]
	for i := range stage.items {
		item := &stage.items[i]
		if visitedMap != nil {
			if _, done := visitedMap[item.peer]; done {
				continue
			}
			visitedMap[item.peer] = struct{}{}
		} else {
			if slices.Contains(visitedInline[:visitedCount], item.peer) {
				continue
			}
			if visitedCount < len(visitedInline) {
				visitedInline[visitedCount] = item.peer
				visitedCount++
			} else {
				visitedMap = make(map[*Peer]struct{}, len(stage.items))
				for _, seen := range visitedInline {
					visitedMap[seen] = struct{}{}
				}
				visitedMap[item.peer] = struct{}{}
			}
		}
		pool := item.peer.reactor.fwdPool
		if pool == nil {
			stage.refused = errors.Join(stage.refused, errBoundForwardUnsettled)
			continue
		}
		key := fwdKeyForSettings(item.peer.settings)
		if item.peer.forwardOrderHold(false) {
			if stage.handOver(i, key, pool) {
				continue
			}
		}
		write := getBoundForwardTargetWrite(stage, ctx, item.peer, item.session, item, pool)
		carrier := fwdItem{peer: item.peer, session: item.session, initialUpdate: item.initialUpdate,
			boundWrite: write, done: write.signalDone}
		if !pool.tryDispatchBound(key, &carrier) {
			putBoundForwardTargetWrite(write)
			if stage.handOver(i, key, pool) {
				continue
			}
			stage.refused = errors.Join(stage.refused, errBoundForwardUnsettled)
			continue
		}
		stage.pending = append(stage.pending, write)
		if source := item.receivedPeer; source != nil {
			pool.recordForwarded(source.settings.Address)
		}
	}
}

// join waits for every write admit queued, and answers what was refused or failed.
// The caller MUST call it after admit, during panic unwinding too, and before
// release. It MUST NOT hold the dispatch lock: a write waits for its client, up to
// the end of the request's context. Without an admitted write it returns at once. A
// write answers nil when its items went to the target's ordinary queue.
func (stage *boundForwardStage) join() error {
	result := stage.refused
	stage.refused = nil
	// Cancellation interrupts sockets but MUST NOT bypass admitted ownership.
	// Each write is returned to boundForwardTargetWritePool ONLY after
	// <-write.done establishes happens-before with the worker's signalDone.
	for i, write := range stage.pending {
		<-write.done
		result = errors.Join(result, write.err)
		putBoundForwardTargetWrite(write)
		stage.pending[i] = nil
	}
	stage.pending = nil
	clear(stage.pendingBuf[:])
	if stage.cleanup != nil {
		stage.cleanup()
		stage.cleanup = nil
	}
	return result
}

// flushPeer writes the items of target. It sets begun before the first of them: from
// there an error leaves the write with the call, because a part can be on the stream.
func (stage *boundForwardStage) flushPeer(ctx context.Context, target *Peer, session *Session, owner *fwdItem, pool *fwdPool, begun *bool) error {
	if err := stage.current(target, session); err != nil {
		return err
	}
	err := session.sendUpdateCounted(ctx, &emptyBoundUpdate, nil, bgptypes.ReplayNone, owner, func(s *Session, _ *message.Update) error {
		defer func() {
			s.sentMeta = nil
			s.sentSourcePeerStr = ""
			s.sentSourceMessageID = 0
			s.sentAIGPOrigin = sendOrigin{}
			s.sentAIGPRevision = 0
			s.sentAIGPCostWithheld = false
		}()
		select {
		case <-pool.stopCh:
			return errBoundForwardUnsettled
		default:
		}
		if err := stage.current(target, s); err != nil {
			return err
		}
		if target.forwardOrderHold(owner.initialUpdate) {
			if owner.initialUpdate {
				return errBoundForwardUnsettled
			}
			return errBoundForwardHeld
		}
		for i := range stage.items {
			item := &stage.items[i]
			if item.peer != target {
				continue
			}
			if item.bound == nil {
				continue // The ordinary worker has it (takeItem).
			}
			if item.session != s {
				return errAdjOutSession
			}
			*begun = true
			pendingBefore := len(s.aigpPending)
			if err := s.writeSelectedItem(item); err != nil {
				// Earlier items are whole frames already recorded as sent.
				flushAcceptedBatchBeforeError(s, target, pendingBefore)
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return stage.current(target, session)
}

var errBoundForwardUnsettled = errors.New("captured forward target did not settle on its bounded worker; reconcile its original stored routes before reporting readiness")

// Internal scheduling outcome. No body was written, so the existing worker can hand
// the live items over to the target's ordinary queue (fwdPool.handOverCarrier).
var errBoundForwardHeld = errors.New("captured live forward is held behind the destination's replay")

// boundForwardTargetWrite is one current request obligation on an existing
// per-peer worker. The worker MUST call run before the carrier's done callback.
// The request MUST join done before releasing stage.items or its source guard,
// and MUST NOT return a write to boundForwardTargetWritePool until either
// tryDispatchBound refused admission or <-done has completed.
// Its initial error makes stop cleanup and panic unwinding fail closed.
type boundForwardTargetWrite struct {
	stage      *boundForwardStage
	ctx        context.Context
	peer       *Peer
	session    *Session
	owner      fwdItem
	pool       *fwdPool
	done       chan struct{}
	signalDone func()
	err        error
	begun      bool // The worker reached the first item, so the write stays with the call.
}

// boundForwardTargetWritePool recycles boundForwardTargetWrite structs along
// with their buffered done channel and pre-bound signalDone method value.
var boundForwardTargetWritePool sync.Pool //nolint:gochecknoglobals // hot-path pool avoids per-target chan and closure allocation

func getBoundForwardTargetWrite(stage *boundForwardStage, ctx context.Context, peer *Peer, session *Session, owner *fwdItem, pool *fwdPool) *boundForwardTargetWrite {
	var w *boundForwardTargetWrite
	if pooled, ok := boundForwardTargetWritePool.Get().(*boundForwardTargetWrite); ok {
		w = pooled
	}
	if w == nil {
		w = &boundForwardTargetWrite{
			done: make(chan struct{}, 1),
		}
		w.signalDone = w.markDone
	}
	w.stage = stage
	w.ctx = ctx
	w.peer = peer
	w.session = session
	w.owner = *owner
	w.pool = pool
	w.err = errBoundForwardUnsettled
	w.begun = false
	return w
}

func putBoundForwardTargetWrite(w *boundForwardTargetWrite) {
	// Drain defensively before pooling; callers MUST only return w after
	// <-w.done has completed (or after tryDispatchBound rejected admission).
	select {
	case <-w.done:
	default:
	}
	w.stage = nil
	w.ctx = nil
	w.peer = nil
	w.session = nil
	w.owner = fwdItem{}
	w.pool = nil
	w.err = nil
	boundForwardTargetWritePool.Put(w)
}

func (write *boundForwardTargetWrite) markDone() {
	write.done <- struct{}{}
}

// run reports whether nothing was written and the items may outlive the call: the
// target is behind its ordering hold, or the deadline of the caller ended before the
// write began. The caller MUST then call handOverCarrier.
func (write *boundForwardTargetWrite) run() bool {
	err := write.ctx.Err()
	if err == nil {
		err = write.stage.flushPeer(write.ctx, write.peer, write.session, &write.owner, write.pool, &write.begun)
		if errors.Is(err, errBoundForwardHeld) {
			return true
		}
	}
	write.err = err
	if err == nil {
		return false
	}
	if write.begun {
		return false
	}
	if write.ctx.Err() == nil {
		return false
	}
	return write.canHandOver()
}
