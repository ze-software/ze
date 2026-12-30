// Design: docs/architecture/api/process-protocol.md -- selected-output settlement.
// Related: rib_selected_dispatch.go -- one final writer request per destination.
// Related: rib_selected_retired.go -- a destination whose Session the engine ended.
package rib

import (
	"context"
	"errors"
)

// admittedDestinations captures the worker incarnation of every admitted
// destination.
func (d *selectedDispatch) admittedDestinations() []*selectedDestination {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	active := make([]*selectedDestination, 0, len(d.destinations))
	for _, destination := range d.destinations {
		active = append(active, destination)
	}
	return active
}

// serves reports whether the worker of the Session id still sends, withdraws and
// replaces the selected routes of the Peer owner. A worker that the engine's
// refusal retired sends nothing more. Safe for concurrent use, peerMu included.
func (d *selectedDispatch) serves(owner uint64, id selectedDestinationID) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return false
	}
	if d.fatal != nil {
		return false
	}
	destination := d.destinations[id]
	if destination == nil {
		return false
	}
	if destination.owner != owner {
		return false
	}
	return destination.retired == nil
}

// sourceDestinations MUST be captured before mutating a source as well as read
// afterwards. An unsent old winner can disappear without leaving an output
// receipt; its replacement still owes the destinations captured here. Callers
// MUST join these exact worker incarnations after publishing the replacement.
// It includes output from a source that has already been replaced in current
// desired state: its actual/uncertain acknowledged or in-flight source identity
// still names the affected destination until retirement ends.
func (d *selectedDispatch) sourceDestinations(receipts []uint64) ([]*selectedDestination, error) {
	if d == nil {
		return nil, nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fatal != nil {
		return nil, d.fatal
	}
	if len(receipts) == 0 {
		return nil, nil
	}
	active := make([]*selectedDestination, 0, len(d.destinations))
	for _, destination := range d.destinations {
		if d.sourcePendingLocked(destination, receipts) {
			active = append(active, destination)
		}
	}
	return active, nil
}

func (d *selectedDispatch) sourcePendingLocked(destination *selectedDestination, receipts []uint64) bool {
	if destination.sessionEnded() {
		return false // Its Session ended with its Adj-RIB-Out, the source's routes included.
	}
	for key := range d.current {
		current := d.currentForLocked(destination, key)
		if current == nil {
			continue // Held back behind the aggregate of the prefix.
		}
		if selectedReceiptIn(current.wire.SourceReceipt, receipts) {
			return true
		}
	}
	for _, ack := range destination.acknowledged {
		if ack.uncertain {
			// The lost multi-key answer cannot prove which source is
			// currently on the wire at this affected destination.
			return true
		}
		if selectedReceiptIn(ack.source, receipts) {
			return true
		}
	}
	if active := destination.refreshActive; active != nil {
		// Replacement writes outside the frozen cut cannot leave an
		// unbounded source history. As with a lost multi-key answer above,
		// conservatively join this destination's End for a nonempty source
		// request. Other destinations keep their independent workers.
		if active.sourceUncertain {
			if len(receipts) != 0 {
				return true
			}
		}
		for _, receipt := range receipts {
			if _, included := active.sources[receipt]; included {
				return true
			}
		}
	}
	for i := range destination.inFlight {
		if selectedReceiptIn(destination.inFlight[i].source, receipts) {
			return true
		}
	}
	return false
}

// selectedRefusal names one destination whose worker the engine's refusal
// retired. owed answers whether what the caller asks for can still be on that
// Session's wire: not when the Session ended, and not when its DOWN already
// joined the worker.
type selectedRefusal struct {
	err  error
	owed bool
}

// barrierDestinations joins destinations whose output the caller asked for, as a
// refresh does. A retired destination did not get that output, so the caller
// reads it as refused, also when its DOWN arrived before the caller woke.
func (d *selectedDispatch) barrierDestinations(ctx context.Context, active []*selectedDestination) error {
	refused, err := d.awaitDestinations(ctx, active, d.settledLocked)
	for _, refusal := range refused {
		err = errors.Join(err, refusal.err)
	}
	return err
}

// settleSourceDestinations joins what destinations still owe a changed source:
// its withdrawal or its replacement.
func (d *selectedDispatch) settleSourceDestinations(ctx context.Context, active []*selectedDestination) error {
	return d.settleOwed(ctx, active, d.outputSettledLocked)
}

// settleOwed joins destinations for a caller that asks only what is still owed.
// A destination whose Session the engine ended owes nothing, because its
// Adj-RIB-Out ended with the Session. One retired by a refusal that does not
// prove this still owes its output, and nothing can settle it before DOWN: it is
// an error at once, never a wait.
func (d *selectedDispatch) settleOwed(ctx context.Context, active []*selectedDestination, settled func(*selectedDestination) bool) error {
	refused, err := d.awaitDestinations(ctx, active, settled)
	for _, refusal := range refused {
		if refusal.owed {
			err = errors.Join(err, refusal.err)
		}
	}
	return err
}

// awaitDestinations waits until settled holds for every destination that is
// still admitted and whose worker is not retired. It never waits for a retired
// one: it names each in the first result, and the caller decides what that
// refusal means to it. The settled predicate runs with d.mu held.
func (d *selectedDispatch) awaitDestinations(ctx context.Context, active []*selectedDestination, settled func(*selectedDestination) bool) ([]selectedRefusal, error) {
	if d == nil {
		return nil, nil
	}
	for {
		d.mu.Lock()
		if d.fatal != nil {
			err := d.fatal
			d.mu.Unlock()
			return nil, err
		}
		var unresolved []selectedUnsettled
		var refused []selectedRefusal
		for _, destination := range active {
			id := selectedDestinationID{peer: destination.peer, session: destination.session}
			admitted := d.destinations[id] == destination
			if destination.retired != nil {
				// A retired worker sends nothing more, so nothing asked of it can
				// settle: name it instead of waiting. This test precedes the
				// admission one, because DOWN does not turn a refusal into success.
				refused = append(refused, selectedRefusal{err: selectedRetiredError(id, destination.retired),
					owed: admitted && !destination.sessionEnded()})
				continue
			}
			if !admitted {
				continue // Its old Session's DOWN already joined the worker.
			}
			if settled(destination) {
				continue
			}
			cause := destination.failure
			if cause == nil {
				cause = errors.New("selected output is queued or in flight")
			}
			unresolved = append(unresolved, selectedUnsettled{id: id, cause: cause})
		}
		changed := d.changed
		d.mu.Unlock()
		if len(unresolved) == 0 {
			return refused, nil
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return refused, selectedBarrierError(ctx.Err(), unresolved)
		}
	}
}

// settledLocked answers whether the destination has finished everything: its
// route output, each refresh, and the report that its initial sync is out.
func (d *selectedDispatch) settledLocked(destination *selectedDestination) bool {
	if destination.failure != nil {
		return false
	}
	if len(destination.refreshOrder) != 0 {
		return false
	}
	return d.eventsSettledLocked(destination)
}

// eventsSettledLocked is settledLocked for a caller that asked for no refresh. A
// refresh that waits for the End-of-RIB or its sent event (postponeRefreshLocked) does
// not count: with manual-eor it can wait for ever, and its refusal is then the failure
// of the destination. A write that failed beside it keeps its key pending.
func (d *selectedDispatch) eventsSettledLocked(destination *selectedDestination) bool {
	if destination.failure != nil {
		if destination.refreshRefusal == nil {
			return false
		}
	}
	if !destination.ready {
		return false
	}
	if destination.refreshActive != nil {
		return false
	}
	if nextRefresh(destination) >= 0 {
		return false
	}
	return d.outputSettledLocked(destination)
}

// outputSettledLocked answers whether no route output is owed, queued or in
// flight. A failed write keeps its key pending and a failed marker keeps its
// refresh active, so neither reads as settled. What it leaves out is the
// readiness report, which carries no route: the engine refuses that report for
// a Session that is tearing down, and no source cleanup may wait for it.
//
// It leaves out a refresh that captured no route yet too. At most its BoRR has left. It
// reads the selection when it goes on, so it holds no route of a source that was
// removed before. With manual-eor that can take for ever.
func (d *selectedDispatch) outputSettledLocked(destination *selectedDestination) bool {
	if refresh := destination.refreshActive; refresh != nil {
		if refresh.phase != selectedRefreshBegin {
			return false
		}
	}
	if destination.reofferAll {
		return false
	}
	if destination.reofferLearned {
		return false
	}
	if len(destination.reofferKeys) > 0 {
		return false
	}
	if len(destination.inFlight) > 0 {
		return false
	}
	return len(destination.pending) == 0
}

// errSelectedOutputConverging reports that every unsettled destination is
// still healthy and actively flushing its queued or in-flight selected output. One
// whose refresh waits (postponeRefreshLocked) is healthy too.
// Callers MUST still keep source leases alive, while avoiding spurious fault
// reports during normal convergence.
var errSelectedOutputConverging = errors.New("selected output has not settled")

// sourceReleaseReady is the last-reference release guard, including retries
// from the running lease worker. It never waits: one blocked recipient cannot
// stop unrelated source releases. Existing retry admission repeats the guard.
// Operation holds cover mutation/publication; the captured workers then cover
// final removal or replacement, including a winner that was never written.
func (d *selectedDispatch) sourceReleaseReady(active []*selectedDestination) error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fatal != nil {
		return d.fatal
	}
	var pending []selectedUnsettled
	allConverging := true
	seen := make(map[*selectedDestination]struct{})
	inspect := func(destination *selectedDestination) {
		if _, duplicate := seen[destination]; duplicate {
			return
		}
		seen[destination] = struct{}{}
		id := selectedDestinationID{peer: destination.peer, session: destination.session}
		select {
		case <-destination.done:
			return
		default:
		}
		if destination.sessionEnded() {
			return // Its Session ended with its Adj-RIB-Out, before its DOWN.
		}
		if destination.retired != nil {
			// The refusal does not prove the Session ended, so the source's route
			// can still be on its wire, and the worker sends nothing more. The
			// source stays held until DOWN joins the worker.
			allConverging = false
			pending = append(pending, selectedUnsettled{id: id, cause: destination.retired})
			return
		}
		if destination.ctx.Err() != nil {
			allConverging = false
			cause := destination.failure
			if cause == nil {
				cause = errors.New("selected output is queued or in flight")
			}
			pending = append(pending, selectedUnsettled{id: id, cause: cause})
			return
		}
		if d.destinations[id] != destination {
			allConverging = false
			cause := destination.failure
			if cause == nil {
				cause = errors.New("selected output is queued or in flight")
			}
			pending = append(pending, selectedUnsettled{id: id, cause: cause})
			return
		}
		if !d.outputSettledLocked(destination) {
			cause := destination.failure
			if failsOutput(cause) {
				allConverging = false
			} else { // A refresh that waits holds back none of this output.
				cause = errors.New("selected output is queued or in flight")
			}
			pending = append(pending, selectedUnsettled{id: id, cause: cause})
		}
	}
	for _, destination := range active {
		inspect(destination)
	}
	if len(pending) != 0 {
		if allConverging {
			return selectedBarrierError(errSelectedOutputConverging, pending)
		}
		return selectedBarrierError(errors.New("selected output has not settled"), pending)
	}
	return nil
}
