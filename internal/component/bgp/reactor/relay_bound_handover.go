// Design: docs/architecture/forward-congestion-pool.md -- a live change outlives the call that forwards it
// Design: docs/architecture/api/process-protocol.md -- captured cached forwarding targets
// Related: relay_bound.go -- boundForwardStage, whose items move to the worker of a client
// Related: forward_pool.go -- the queue the items move to, and the worker that writes them
// RFC: standards/rfc/short/rfc4271.md -- a changed route is advertised to the peers (Section 9.2)
package reactor

import (
	"errors"
	"slices"

	"github.com/ze-software/ze/internal/core/family"
)

// A bound forward waits for the write of each client. Its caller gives up at a
// deadline, and nobody sends the change again: it is above the cut of every replay.
// So a live change that cannot be written now does not depend on that call. The
// stage hands its items over to the client's ordinary queue, where they own their
// memory, keep their order, and wait as long as the client needs:
//   - at admission, when the client is behind its ordering hold or its bounded
//     queue takes no more (admit);
//   - in the queue of the client, when the hold rose after admission
//     (handOverKept);
//   - at the worker, when it finds the hold raised, or the deadline of the caller
//     past, before it wrote anything (handOverCarrier).
//
// Three kinds stay with the call. An item of the initial update is sent again by its
// owner. A write that has begun ends with the call. The announcement of a source
// whose session had ended before the stage was made is written under the source lease
// of the calling process, which only the stage holds.
//
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."

// errItemAnnounces ends the walk of announces at the first reachable route.
var errItemAnnounces = errors.New("the item announces a route")

// mayHandOver answers whether the request still has the authority that the ordinary
// worker does not ask for again: the process that sent it runs, session is still the
// one it named, and no removal of a grant revoked its source. When it writes, the
// worker asks for the session, the source's session and its import policy.
//
// It takes no peer lock and no pool lock, so a caller may hold the overflow lock.
func (stage *boundForwardStage) mayHandOver(client *Peer, session *Session) bool {
	request := stage.request
	if request.owner.Current() != nil {
		return false
	}
	sender := request.senderFor(client)
	if owner, _ := sender.Destination(); owner == 0 {
		return false
	}
	if destinationCurrent(client, session, sender) != nil {
		return false
	}
	if stage.source.lease == nil {
		return false
	}
	select {
	case <-stage.source.done():
		return false
	default:
		return true
	}
}

// workerSettles answers whether the ordinary worker does right by item, whatever
// becomes of the source. It writes both kinds while the source's session is up. Once
// that ended it refuses the announcements and writes the withdrawals.
func (stage *boundForwardStage) workerSettles(item *fwdItem) bool {
	if stage.source.live {
		return true
	}
	return !item.announces()
}

// announces answers whether item carries a reachable route. An item that cannot be
// read counts as one that does.
func (item *fwdItem) announces() bool {
	visit := func(section []byte, _ family.Family, withdraw, _ bool) error {
		if withdraw {
			return nil
		}
		if len(section) == 0 {
			return nil
		}
		return errItemAnnounces
	}
	for _, body := range item.rawBodies {
		if fwdBodySections(body, visit) != nil {
			return true
		}
	}
	for _, update := range item.updates {
		if fwdUpdateSections(update, visit) != nil {
			return true
		}
	}
	return false
}

// takeItem moves item out of the stage. The answer owns the buffers of item and a
// hold of its own on the cached UPDATE, so it outlives the stage. Its bodies still
// read the memory of that UPDATE. takeItem answers false, and moves nothing, when the
// cache no longer has the UPDATE.
//
// The slot of item keeps its peer: the workers of other clients read that field of
// every slot at the same time. A slot without a stage is one that was moved.
func (stage *boundForwardStage) takeItem(item *fwdItem) (fwdItem, bool) {
	updates, id := stage.updates, stage.updateID
	if updates == nil {
		return fwdItem{}, false
	}
	if !updates.retainN(id, 1) {
		return fwdItem{}, false
	}
	taken := *item
	taken.bound = nil
	// A parked change replaces no older one with the same body. To look for one, each
	// change would read the whole queue of the client under the dispatch lock.
	taken.supersedeKey = 0
	taken.done = func() { updates.Release(id) }
	item.bound = nil
	item.provenance = nil
	item.policyRemovals = nil
	item.peerBufIdx, item.peerPoolRef = 0, nil
	item.overflowBuf = BufHandle{}
	return taken, true
}

// handOver gives the items of the client of items[first] to that client's queue, and
// answers whether the stage has none left for it. It never waits, so the caller holds
// the dispatch lock, which gives the items the place of their verdict. A pool that
// has stopped refuses them, and join reports it.
func (stage *boundForwardStage) handOver(first int, key fwdKey, pool *fwdPool) (complete bool) {
	head := &stage.items[first]
	if head.initialUpdate {
		return false
	}
	client := head.peer
	if !stage.mayHandOver(client, head.session) {
		return false
	}
	complete = true
	for i := first; i < len(stage.items); i++ {
		item := &stage.items[i]
		if item.peer != client {
			continue
		}
		if item.bound == nil {
			continue // An earlier attempt of this admission moved it.
		}
		if !stage.workerSettles(item) {
			complete = false
			continue
		}
		taken, moved := stage.takeItem(item)
		if !moved {
			complete = false
			continue
		}
		source := taken.receivedPeer
		if !pool.dispatchOverflow(key, &taken) {
			stage.refused = errors.Join(stage.refused, errBoundForwardUnsettled)
			continue
		}
		if source != nil {
			pool.recordOverflowed(source.settings.Address)
		}
	}
	return complete
}

// canHandOver answers whether the ordinary worker can take an item of write.
func (write *boundForwardTargetWrite) canHandOver() bool {
	if write.owner.initialUpdate {
		return false
	}
	if !write.stage.mayHandOver(write.peer, write.session) {
		return false
	}
	for i := range write.stage.items {
		item := &write.stage.items[i]
		if item.peer != write.peer {
			continue
		}
		if item.bound == nil {
			continue
		}
		if write.stage.workerSettles(item) {
			return true
		}
	}
	return false
}

// take moves out of the stage each item of write that the ordinary worker can take,
// with bodies of its own, and answers whether write has none left. Only the worker of
// the client calls it, before it wrote any of them.
func (write *boundForwardTargetWrite) take() (taken []fwdItem, complete bool) {
	if !write.canHandOver() {
		return nil, false
	}
	stage := write.stage
	complete = true
	for i := range stage.items {
		item := &stage.items[i]
		if item.peer != write.peer {
			continue
		}
		if item.bound == nil {
			continue
		}
		if !stage.workerSettles(item) {
			complete = false
			continue
		}
		moved, ok := stage.takeItem(item)
		if !ok {
			complete = false
			continue
		}
		ownOverflowBodies(&moved)
		taken = append(taken, moved)
	}
	return taken, complete
}

// handOverKept replaces each live carrier that an ordering hold keeps in the overflow
// by its items, in its place, and answers its caller. The hold rose after the carrier
// was admitted, and it can outlast every deadline.
//
// Only the client's worker calls it, right after takeOverflowReleased and under the
// same hold of overflowMu, so what is left in w.overflow is what the hold keeps.
func (w *fwdWorker) handOverKept() {
	defer func() { w.extendLivePrefix(w.livePrefix) }()
	for i := w.livePrefix; i < len(w.overflow); i++ {
		write := w.overflow[i].boundWrite
		if write == nil {
			continue
		}
		taken, complete := write.take()
		if len(taken) == 0 {
			continue
		}
		parked := i < w.policyParkedEnd()
		grown := len(taken)
		var settled func()
		if complete {
			settled = w.overflow[i].done
			w.overflow = slices.Replace(w.overflow, i, i+1, taken...)
			grown--
		} else {
			w.overflow = slices.Insert(w.overflow, i, taken...)
		}
		w.overflowPending.Add(int64(grown))
		if parked {
			w.policyParked += grown
		}
		i += grown
		if complete {
			write.err = nil
			settled() // write belongs to its caller from here.
		}
	}
}

// handOverCarrier settles a carrier that its worker reached and could not write: the
// client is behind its ordering hold, or the deadline of the caller has passed. The
// items go back to the front of the queue while the client is held, and are written
// in the place of the carrier when it is not. What only the stage may write waits for
// the end of the hold, or ends with the caller's deadline.
//
// The caller MUST be the worker of the client, inside safeBatchHandle, which gives
// back the channel count of the carrier after the batch. items holds the carrier
// alone, so that a hold that takes it back empties its slot in the batch.
func (fp *fwdPool) handOverCarrier(key fwdKey, items []fwdItem) {
	carrier := &items[0]
	write := carrier.boundWrite
	held := write.peer.forwardOrderHold(false) || fp.liveParked(key)
	taken, complete := write.take()
	if held {
		if len(taken) != 0 {
			fp.requeueForwardHold(key, taken)
		}
		for i := range taken {
			if taken[i].peer != nil {
				// The pool has stopped, and the hold never ends.
				fp.refuseOverflow(&taken[i])
			}
		}
		taken = nil
	}
	if complete {
		settled := carrier.done
		carrier.done, carrier.boundWrite = nil, nil
		write.err = nil
		settled() // write belongs to its caller from here.
		fp.writeTaken(key, taken)
		return
	}
	fp.writeTaken(key, taken)
	if err := write.ctx.Err(); err != nil {
		write.err = err
		return
	}
	if carrier.channelCounted {
		fp.wakeBoundOnCancel(key, carrier)
	}
	fp.requeueForwardHold(key, items)
}

// writeTaken writes items that no hold keeps, and gives up what they own. The handler
// parks them when a policy replay began meanwhile, and leaves their slots empty.
func (fp *fwdPool) writeTaken(key fwdKey, taken []fwdItem) {
	if len(taken) == 0 {
		return
	}
	defer func() {
		for i := range taken {
			if taken[i].done != nil {
				taken[i].done()
			}
			fp.releaseItem(&taken[i])
		}
	}()
	fp.handler(key, taken)
}

// liveParked answers whether live changes of the client wait at the front of its
// queue because a hold met them at the worker. A later one goes behind them.
func (fp *fwdPool) liveParked(key fwdKey) bool {
	fp.mu.RLock()
	w := fp.workers[key]
	fp.mu.RUnlock()
	// refuse-by-default: guards handOverCarrier -- a client without a worker has no queue, so nothing waits in it
	if w == nil {
		return false
	}
	w.overflowMu.Lock()
	defer w.overflowMu.Unlock()
	return w.policyParked != 0
}
