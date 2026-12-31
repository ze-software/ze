// Design: docs/architecture/plugin/rib-storage-design.md -- selected refresh settlement.
// Related: rib_selected_dispatch.go -- the same long-lived destination worker.
package rib

import (
	"context"
	"errors"
	"iter"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// errNoSelectedDestination refuses a refresh of a Session whose UP event was not
// applied, or whose worker is gone.
var errNoSelectedDestination = errors.New("selected refresh names no admitted destination Session; use its current ordinary UP receipt")

type selectedRefreshSender func(context.Context, rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error)

type selectedRefreshPhase uint8

const (
	selectedRefreshUnspecified selectedRefreshPhase = iota
	selectedRefreshBegin
	selectedRefreshRoutes
	selectedRefreshConfigured
	selectedRefreshEnd
)

// selectedRefreshRun owns one family cut, never route payload or withdrawal
// history. The initial cut bounds keys and sources; current captures are read
// again when a batch is built. Only the destination's existing worker advances it.
type selectedRefreshRun struct {
	input  rpc.SelectRefreshInput
	family family.Family
	phase  selectedRefreshPhase
	keys   map[advertiseKey]struct{}
	// A replayed key that changed during its write still owes reconciliation
	// before End. That newer selection is ordinary work.
	ordinary   map[advertiseKey]struct{}
	sources    map[uint64]struct{}
	configured selectedConfiguredRefresh
	// lastUpdate is rpc.SelectRefreshOutput.LastUpdateID of the BoRR. unrecorded says
	// that its sent event was not applied when the configured routes were read, so no
	// EoRR may leave. Only the worker reads or changes either.
	lastUpdate uint64
	unrecorded bool
	// sourceUncertain is one bounded conservative obligation, not a history
	// of every replacement source. It lasts until this replay's final End.
	sourceUncertain bool
	// failure is why the last step of this refresh failed, nil after a step
	// that did not. Under selectedDispatch.mu. A withdrawal that leaves beside
	// the refresh keeps this cause on the destination (sendBatch).
	failure error
}

// selectedRefreshFamilies seals the registered universe at this destination's
// UP. Runtime registration after this OPEN cannot grow its request inventory.
// It is not what the Session negotiated: the engine alone knows that, and its
// answer to Begin drops a refresh of another family (dropUnnegotiatedRefresh).
func selectedRefreshFamilies() map[family.Family]struct{} {
	names := family.RegisteredFamilyNames()
	allowed := make(map[family.Family]struct{}, len(names))
	for _, name := range names {
		if fam, registered := family.LookupFamily(name); registered {
			allowed[fam] = struct{}{}
		}
	}
	return allowed
}

// setRefreshSender MUST precede destination admission. Its caller MUST bind
// the SDK's final-receipt operation, not an enqueue-only or bare-IP command.
func (d *selectedDispatch) setRefreshSender(send selectedRefreshSender) error {
	return d.setRefreshWriters(send, nil)
}

// setRefreshWriters binds the marker and configured replay operations before
// any destination can start a refresh.
func (d *selectedDispatch) setRefreshWriters(send selectedRefreshSender, configured selectedConfiguredReplay) error {
	if send == nil {
		return errors.New("selected refresh has no final marker writer; bind the SDK refresh operation")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped || len(d.destinations) != 0 {
		return errors.New("selected refresh writer was bound after destination admission; restart the deciding process")
	}
	d.refresh = send
	d.configured = configured
	return nil
}

// requestRefresh consumes authenticated engine facts. It MUST NOT derive
// authority from peer address. Callers MUST preserve the original receiving
// owner and Session together. Each already admitted Session holds at most one
// pending request per registered family plus its one active family cut.
func (d *selectedDispatch) requestRefresh(peer netip.Addr, owner, session uint64, fam family.Family) error {
	_, err := d.requestRefreshTarget(peer, owner, session, fam)
	return err
}

func (d *selectedDispatch) requestRefreshTarget(peer netip.Addr, owner, session uint64, fam family.Family) (*selectedDestination, error) {
	if owner == 0 || session == 0 {
		return nil, errors.New("selected refresh has no captured owner or Session; preserve the receiving connection's event facts")
	}
	known, registered := family.LookupFamily(fam.String())
	if !registered || known != fam {
		return nil, errors.New("selected refresh family is not registered; preserve the receiving connection's negotiated family")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return nil, errors.New("selected refresh dispatcher has stopped; reconnect the deciding process")
	}
	destination := d.destinations[selectedDestinationID{peer: peer, session: session}]
	if destination == nil {
		return nil, errNoSelectedDestination
	}
	if destination.owner != owner {
		return nil, errors.New("selected refresh owner differs from its captured destination; preserve the original Peer owner")
	}
	if destination.retired != nil {
		return nil, selectedRetiredError(selectedDestinationID{peer: peer, session: session}, destination.retired)
	}
	if _, admitted := destination.refreshFamilies[fam]; !admitted {
		return nil, errors.New("selected refresh family was not registered for this captured Session; use a family from its OPEN")
	}
	if d.refresh == nil {
		return nil, errors.New("selected refresh marker writer is unavailable; bind the SDK refresh operation before admitting destinations")
	}
	if active := destination.refreshActive; active != nil && active.input.PeerOwner != owner {
		return nil, errors.New("selected refresh owner differs from the active captured Session; preserve the original peer owner")
	}
	if previous, queued := destination.refreshPending[fam]; queued {
		if previous != owner {
			return nil, errors.New("selected refresh owner differs from the queued captured Session; preserve the original peer owner")
		}
		return destination, nil
	}
	if destination.refreshPending == nil {
		destination.refreshPending = make(map[family.Family]uint64)
	}
	destination.refreshPending[fam] = owner
	destination.refreshOrder = append(destination.refreshOrder, fam)
	d.signalLocked()
	return destination, nil
}

// requestPrefixRefreshTarget queues only the named keys of fam for a fresh
// selected write on the captured destination without BoRR or EoRR markers
// (spec C-15 hand-back from direct withdrawal). Keys with no current RIB winner
// are left unwritten so the reactor can write its held-back withdrawal.
func (d *selectedDispatch) requestPrefixRefreshTarget(peer netip.Addr, owner, session uint64, fam family.Family, keys []advertiseKey) (*selectedDestination, error) {
	if owner == 0 {
		return nil, errors.New("selected refresh has no captured owner or Session; preserve the receiving connection's event facts")
	}
	if session == 0 {
		return nil, errors.New("selected refresh has no captured owner or Session; preserve the receiving connection's event facts")
	}
	known, registered := family.LookupFamily(fam.String())
	if !registered {
		return nil, errors.New("selected refresh family is not registered; preserve the receiving connection's negotiated family")
	}
	if known != fam {
		return nil, errors.New("selected refresh family is not registered; preserve the receiving connection's negotiated family")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fatal != nil {
		return nil, d.fatal
	}
	if d.stopped {
		return nil, errors.New("selected refresh dispatcher has stopped; reconnect the deciding process")
	}
	destination := d.destinations[selectedDestinationID{peer: peer, session: session}]
	if destination == nil {
		return nil, errNoSelectedDestination
	}
	if destination.owner != owner {
		return nil, errors.New("selected refresh owner differs from its captured destination; preserve the original Peer owner")
	}
	if destination.retired != nil {
		return nil, selectedRetiredError(selectedDestinationID{peer: peer, session: session}, destination.retired)
	}
	if _, admitted := destination.refreshFamilies[fam]; !admitted {
		return nil, errors.New("selected refresh family was not registered for this captured Session; use a family from its OPEN")
	}
	queued := false
	for _, key := range keys {
		if d.currentForLocked(destination, key) == nil {
			continue
		}
		if destination.reofferKeys == nil {
			destination.reofferKeys = make(map[advertiseKey]struct{}, len(keys))
		}
		destination.reofferKeys[key] = struct{}{}
		queued = true
	}
	if queued {
		d.signalLocked()
	}
	return destination, nil
}

// localOrdinaryRefreshTarget snapshots one matching ordinary destination and
// its config-static SENT families under RIBManager.peerMu before entering
// selectedDispatch.mu, preserving the strict lock order (never d.mu -> peerMu).
type localOrdinaryRefreshTarget struct {
	peer               netip.Addr
	owner              uint64
	session            uint64
	configuredFamilies []family.Family
}

// requestLocalRefresh queues a locally initiated RFC 7313 Section 4 route
// refresh (BoRR -> Adj-RIB-Out -> EoRR) for each snapshotted admitted ordinary
// destination, either for famFilter or for every family with routes in
// current/acknowledged/configured output for that destination.
func (d *selectedDispatch) requestLocalRefresh(targets []localOrdinaryRefreshTarget, famFilter family.Family) int {
	if d == nil {
		return 0
	}
	if len(targets) == 0 {
		return 0
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return 0
	}
	if d.refresh == nil {
		return 0
	}
	queuedPeers := 0
	for _, target := range targets {
		destination := d.destinations[selectedDestinationID{peer: target.peer, session: target.session}]
		if destination == nil {
			continue
		}
		if destination.owner != target.owner {
			continue
		}
		if destination.retired != nil {
			continue // The engine retired this Session; its successor syncs from scratch.
		}
		haveFamilies := make(map[family.Family]struct{})
		for _, fam := range target.configuredFamilies {
			haveFamilies[fam] = struct{}{}
		}
		for key := range d.current {
			haveFamilies[key.family] = struct{}{}
		}
		for key := range d.scoped[originScope{peer: destination.peer, owner: destination.owner}] {
			haveFamilies[key.family] = struct{}{}
		}
		for _, ack := range destination.acknowledged {
			if !ack.possible {
				continue
			}
			if fam, ok := family.LookupFamily(ack.family); ok {
				haveFamilies[fam] = struct{}{}
			}
		}
		var families []family.Family
		if famFilter == (family.Family{}) {
			for fam := range haveFamilies {
				if _, ok := destination.refreshFamilies[fam]; ok {
					families = append(families, fam)
				}
			}
		} else {
			if _, hasRoutes := haveFamilies[famFilter]; hasRoutes {
				if _, ok := destination.refreshFamilies[famFilter]; ok {
					families = []family.Family{famFilter}
				}
			}
		}
		if len(families) == 0 {
			continue
		}
		if destination.refreshPending == nil {
			destination.refreshPending = make(map[family.Family]uint64)
		}
		added := false
		for _, fam := range families {
			if _, exists := destination.refreshPending[fam]; exists {
				continue
			}
			destination.refreshPending[fam] = destination.owner
			destination.refreshOrder = append(destination.refreshOrder, fam)
			added = true
		}
		if added {
			queuedPeers++
		}
	}
	if queuedPeers > 0 {
		d.signalLocked()
	}
	return queuedPeers
}

func (d *selectedDispatch) refreshQueuedLocked(destination *selectedDestination) bool {
	if d.fatal != nil {
		return false
	}
	if destination.refreshActive != nil {
		return true
	}
	if len(destination.first) != 0 {
		return false // The routes of the Session start go first.
	}
	return nextRefresh(destination) >= 0
}

func (d *selectedDispatch) startRefreshLocked(destination *selectedDestination) *selectedRefreshRun {
	if destination.refreshActive != nil {
		return destination.refreshActive
	}
	next := nextRefresh(destination)
	if next < 0 {
		panic("BUG: selected refresh started with none queued")
	}
	fam := destination.refreshOrder[next]
	owner := destination.refreshPending[fam]
	delete(destination.refreshPending, fam)
	destination.refreshOrder = slices.Delete(destination.refreshOrder, next, next+1)
	refresh := &selectedRefreshRun{phase: selectedRefreshBegin, family: fam, input: rpc.SelectRefreshInput{
		NetworkInstance: d.networkInstance, Destination: destination.address, PeerOwner: owner,
		DestinationSession: destination.session, Family: fam.String(),
	}}
	destination.refreshActive = refresh
	return refresh
}

// captureRefreshLocked takes the family cut only after Begin's final receipt.
// The source set is frozen and bounded by that cut, so later source churn
// cannot turn a held marker into an unbounded history of source identities.
// A refresh that was postponed waits for nothing more.
func (d *selectedDispatch) captureRefreshLocked(destination *selectedDestination, refresh *selectedRefreshRun) {
	refresh.lastUpdate = destination.refreshWaits[refresh.family].lastUpdate
	delete(destination.refreshWaits, refresh.family)
	delete(destination.refreshUnrecorded, refresh.family)
	refresh.keys = make(map[advertiseKey]struct{})
	refresh.sources = make(map[uint64]struct{})
	keys := make(map[advertiseKey]struct{}, len(d.current))
	for key := range d.current {
		keys[key] = struct{}{}
	}
	for key := range d.scoped[originScope{peer: destination.peer, owner: destination.owner}] {
		keys[key] = struct{}{}
	}
	for key := range keys {
		current := d.currentForLocked(destination, key)
		if current == nil {
			continue // Held back behind the aggregate of the prefix.
		}
		if current.wire.Family != refresh.input.Family {
			continue
		}
		refresh.keys[key] = struct{}{}
		refresh.sources[current.wire.SourceReceipt] = struct{}{}
	}
	for key, ack := range destination.acknowledged {
		if ack.family != refresh.input.Family || !ack.possible {
			continue
		}
		refresh.keys[key] = struct{}{}
		refresh.sources[ack.source] = struct{}{}
	}
	refresh.phase = selectedRefreshRoutes
}

// refreshStep runs on the destination's existing worker. No event handler
// waits here and no new goroutine or per-request timer is created. The worker
// MUST await Begin and every replay receipt before End; End MUST NOT settle
// route work that has not received its own final receipt. The worker MUST also
// await the sent event of the last UPDATE before the BoRR, and at the start of a
// Session that of the End-of-RIB, before it reads the configured routes
// (sentEventOwed). It sends no End when the first one did not come.
func (d *selectedDispatch) refreshStep(destination *selectedDestination, refresh *selectedRefreshRun) error {
	switch refresh.phase {
	case selectedRefreshUnspecified:
		panic("BUG: selected refresh has an unspecified worker phase")
	case selectedRefreshBegin:
		if !d.refreshBegun(destination, refresh.family) {
			begun, err := d.refreshMarker(destination, refresh, rpc.SelectedRefreshBegin)
			if err != nil {
				return err
			}
			if begun.Outcome == rpc.SelectedRefreshFamilyNotNegotiated {
				d.dropUnnegotiatedRefresh(destination, refresh)
				return destination.ctx.Err()
			}
			d.noteBegin(destination, refresh.family, begun)
		}
		if d.sentEventOwed(destination, refresh.family) {
			return errRefreshEventsPending
		}
		d.mu.Lock()
		if destination.ctx.Err() == nil {
			d.captureRefreshLocked(destination, refresh)
			d.signalChangeLocked()
		}
		d.mu.Unlock()
		return destination.ctx.Err()
	case selectedRefreshRoutes:
		d.mu.Lock()
		keys, envelope := refresh.keys, destination.refreshEnvelope
		if len(keys) == 0 {
			keys, envelope = refresh.ordinary, destination.envelope
		}
		batch, items, err := envelope.pack(d.itemsForKeysLocked(destination, keys))
		if len(items) == 0 {
			if err == nil && len(refresh.ordinary) == 0 {
				refresh.phase = selectedRefreshConfigured
				d.signalChangeLocked()
			}
			d.mu.Unlock()
			return err
		}
		d.admitBatchLocked(destination, items)
		d.mu.Unlock()
		return d.sendBatch(destination, batch, items)
	case selectedRefreshConfigured:
		if d.configured != nil {
			if refresh.configured.pending == nil {
				// The call below reads the rows, so ask before it.
				refresh.unrecorded = !d.configuredRecorded(destination, refresh.lastUpdate)
			}
			if err := d.configured(destination.ctx, refresh.input, &refresh.configured); err != nil {
				return err
			}
		}
		d.mu.Lock()
		if destination.ctx.Err() == nil {
			refresh.phase = selectedRefreshEnd
			d.signalChangeLocked()
		}
		d.mu.Unlock()
		return destination.ctx.Err()
	case selectedRefreshEnd:
		if refresh.unrecorded {
			d.endUnrecordedRefresh(destination, refresh)
			return destination.ctx.Err()
		}
		if _, err := d.refreshMarker(destination, refresh, rpc.SelectedRefreshEnd); err != nil {
			return err
		}
		d.mu.Lock()
		if destination.ctx.Err() == nil {
			destination.refreshActive = nil
			destination.failure = nil
			d.signalChangeLocked()
			d.signalReportLocked()
		}
		d.mu.Unlock()
		return destination.ctx.Err()
	default:
		panic("BUG: selected refresh has an unknown worker phase")
	}
}

// refreshMarker answers the receipt of one marker that the engine settled. It is
// nil beside an error, which is every refusal that can pass.
func (d *selectedDispatch) refreshMarker(destination *selectedDestination, refresh *selectedRefreshRun, action rpc.SelectedRefreshAction) (*rpc.SelectRefreshOutput, error) {
	input := refresh.input
	input.Action = action
	output, err := d.refresh(destination.ctx, input)
	if err == nil {
		err = output.Validate(input)
	}
	if err == nil {
		err = output.Err()
	}
	if output != nil {
		err = classifyEndedSession(output.FailureCause, err)
	}
	if err != nil {
		return nil, err
	}
	return output, nil
}

// dropUnnegotiatedRefresh ends a refresh of a family that this Session did not
// negotiate. The answer holds for the whole Session, so trying again would hold
// back every route behind the refresh until DOWN. Nothing of the family can be
// on this Session's wire, so no route and no End is owed.
func (d *selectedDispatch) dropUnnegotiatedRefresh(destination *selectedDestination, refresh *selectedRefreshRun) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if destination.ctx.Err() != nil {
		return
	}
	if destination.refreshUnnegotiated == nil {
		destination.refreshUnnegotiated = make(map[family.Family]struct{})
	}
	destination.refreshUnnegotiated[refresh.family] = struct{}{}
	destination.refreshActive = nil
	destination.failure = nil
	d.signalChangeLocked()
	d.signalReportLocked()
}

// negotiatedNone answers whether the engine said of every one of families that
// this Session did not negotiate it, so a refresh of them sent nothing. It is
// false for no families: nothing was asked, so nothing was dropped.
func (d *selectedDispatch) negotiatedNone(destination *selectedDestination, families []family.Family) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, fam := range families {
		if _, dropped := destination.refreshUnnegotiated[fam]; !dropped {
			return false
		}
	}
	return len(families) != 0
}

func (d *selectedDispatch) keySettledLocked(destination *selectedDestination, key advertiseKey) bool {
	if current := d.currentForLocked(destination, key); current != nil {
		return destination.acknowledged[key].settles(current.wire.Revision)
	}
	_, remains := destination.acknowledged[key]
	return !remains
}

// itemsForKeysLocked borrows only current immutable captures and final receipt
// identities. It MUST run under d.mu and MUST NOT escape its iterator.
func (d *selectedDispatch) itemsForKeysLocked(destination *selectedDestination, keys map[advertiseKey]struct{}) iter.Seq[selectedDispatchItem] {
	return func(yield func(selectedDispatchItem) bool) {
		for key := range keys {
			if current := d.currentForLocked(destination, key); current != nil {
				route := current.wire
				stored := *route.Route
				stored.InitialUpdate = owedAtStart(destination, key)
				route.Route = &stored
				budget := current.steady
				if stored.InitialUpdate {
					budget = current.initial
				}
				if !yield(selectedDispatchItem{key: key, route: route, source: route.SourceReceipt,
					budget: budget, absence: current.absence}) {
					return
				}
				continue
			}
			ack := destination.acknowledged[key]
			if !ack.possible {
				delete(destination.acknowledged, key)
				delete(keys, key)
				continue
			}
			if !yield(selectedDispatchItem{key: key, source: ack.source, budget: ack.absence, absence: ack.absence,
				route: rpc.SelectedRoute{Kind: rpc.SelectedRouteAbsent, Family: ack.family,
					KeyNLRI: ack.native, Revision: uint64(d.cut)}}) {
				return
			}
		}
	}
}

// admitBatchLocked creates the batch cancellation and completion state.
// The caller MUST hold d.mu and then call sendBatch exactly once with the same
// destination and items after releasing d.mu.
func (d *selectedDispatch) admitBatchLocked(destination *selectedDestination, items []selectedDispatchItem) {
	destination.inFlight = items
	destination.batchContext, destination.cancelBatch = context.WithCancel(destination.ctx)
	// Only local-origin batches need the separate receipt-removal join.
	// Learned-only throughput retains the existing worker completion path.
	for i := range items {
		if items[i].route.Kind == rpc.SelectedRouteOrigin {
			destination.batchDone = make(chan struct{})
			break
		}
	}
	for i := range items {
		item := &items[i]
		if item.route.Kind == rpc.SelectedRouteAbsent {
			continue
		}
		previous := destination.acknowledged[item.key]
		if !previous.possible {
			previous.native, previous.source, previous.possible = item.route.KeyNLRI, item.source, true
			previous.family, previous.absence = item.route.Family, item.absence
		}
		destination.acknowledged[item.key] = previous
	}
}

// sendBatch MUST follow admitBatchLocked with the same destination and items,
// with d.mu released. It cancels the admitted context and completes its join.
// When the engine answers that the Session has ended, it retires the
// destination under the same lock, before any joiner can read the failure.
func (d *selectedDispatch) sendBatch(destination *selectedDestination, batch rpc.SelectRoutesInput, items []selectedDispatchItem) error {
	// RFC 4271 Section 9.1.3: the routes are in the Routing Table first.
	if forked := d.installs.Load(); forked != nil {
		forked.sendForkedRoutes()
	}
	output, err := d.send(destination.batchContext, batch)
	if err == nil {
		err = output.Validate(batch)
	}
	if err == nil {
		err = output.Err()
	}
	if output != nil {
		err = classifyEndedSession(output.FailureCause, err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	// Before any cancellation below: the count an announcement answers reads
	// this receipt after the destination, and its acknowledgments, are gone.
	d.noteOriginDeliveriesLocked(destination, items, output, err)
	if err == nil {
		err = destination.batchContext.Err()
	}
	destination.cancelBatch()
	destination.inFlight = nil
	destination.cancelBatch = nil
	destination.batchContext = nil
	completed := destination.batchDone
	destination.batchDone = nil
	if completed != nil {
		defer close(completed)
	}
	if destination.ctx.Err() != nil {
		d.recordSelectedBatch(destination.ctx.Err())
		return destination.ctx.Err()
	}
	if active := destination.refreshActive; active != nil {
		for i := range items {
			item := &items[i]
			if _, captured := active.sources[item.source]; captured {
				continue
			}
			// A failed answer can hide a completed prefix of the batch.
			// A successful answer names actual writes. Either can add a
			// source outside the frozen cut; retain one uncertainty bit
			// instead of accumulating replacement-source history.
			if err != nil {
				active.sourceUncertain = true
				continue
			}
			if output.Results[i].Outcome == rpc.SelectedWritten {
				active.sourceUncertain = true
			}
		}
	}
	if err == nil {
		err = d.completeLocked(destination, items, output)
	} else {
		for i := range items {
			ack := destination.acknowledged[items[i].key]
			ack.uncertain = true
			ack.failure = &selectedWriteFailure{revision: scopedRevision(items[i].route.Revision), kind: items[i].route.Kind, cause: err}
			destination.acknowledged[items[i].key] = ack
		}
	}
	d.recordSelectedBatch(err)
	destination.failure = err
	if err == nil && destination.refreshActive != nil {
		// A withdrawal that left beside a refresh does not finish the refresh.
		destination.failure = destination.refreshActive.failure
	}
	if err == nil && destination.refreshRefusal != nil {
		destination.failure = destination.refreshRefusal // A queued refresh still cannot start.
	}
	if err == nil && destination.besideFailure != nil {
		destination.failure = destination.besideFailure // The first routes still cannot leave.
	}
	if _, retired := errors.AsType[*sessionRetiredRefusal](err); retired {
		d.settleRetiredLocked(destination, err)
	}
	d.signalChangeLocked()
	d.signalReportLocked()
	return err
}

// withdrawBesideRefresh sends one ordinary batch of the pending keys that have
// no route any more, and nothing else. The worker calls it after a step of the
// active refresh failed. A replacement route waits for the refresh.
//
// RFC 7313 Section 4: "When a route entry in the "Adj-RIB-Out" changes, only
// the modified route entry needs to be advertised."
// The refresh cannot announce a withdrawn key again: each of its batches reads
// the current selection, and completeLocked drops the settled key from its cut.
//
// MUST be called by the destination's own worker, with d.mu released.
func (d *selectedDispatch) withdrawBesideRefresh(destination *selectedDestination) error {
	d.mu.Lock()
	if d.fatal != nil {
		d.mu.Unlock()
		return d.fatal
	}
	withdrawn := make(map[advertiseKey]struct{})
	for key := range destination.pending {
		if d.currentForLocked(destination, key) == nil {
			withdrawn[key] = struct{}{}
		}
	}
	batch, items, err := destination.envelope.pack(d.itemsForKeysLocked(destination, withdrawn))
	if len(items) == 0 {
		if err != nil {
			destination.failure = errors.Join(destination.failure, err)
		}
		d.mu.Unlock()
		return err
	}
	d.admitBatchLocked(destination, items)
	d.mu.Unlock()
	return d.sendBatch(destination, batch, items)
}

// queueSelectedRefresh chooses the existing replay authority. Ordinary
// destinations use only the selected worker. Other recipients retain their
// SENT replay under the existing grants; observing a selected owner's state
// does not give that observer the selected owner's route or marker authority.
// The caller preserves the original receiving owner and Session.
// A request that comes before the UP event of its Session is kept for that event
// (keepEarlyRefresh), whoever answers it then.
func (r *RIBManager) queueSelectedRefresh(peer string, owner, session uint64, eligible bool, fam family.Family) {
	address, err := parsePeerAddr(peer)
	target := replayDestination{peer: address, owner: owner, session: session}
	if err == nil && !eligible && !r.currentRefreshSession(address, owner, session, eligible) {
		if r.keepEarlyRefresh(target, fam) {
			return
		}
		logger().Debug("refresh observation belongs to an ended or unowned Session", "peer", peer, "session", session)
		return
	}
	if err == nil && !eligible {
		r.replayLegacyRefresh(address, owner, session, fam)
		return
	}
	if err == nil {
		if r.selectedDispatch == nil {
			err = errors.New("ordinary refresh has no deciding dispatcher; restart the configured RIB process")
		} else {
			err = r.selectedDispatch.requestRefresh(address, owner, session, fam)
		}
	}
	if errors.Is(err, errNoSelectedDestination) {
		if r.keepEarlyRefresh(target, fam) {
			return
		}
	}
	if err != nil {
		logger().Warn("ordinary refresh was refused", "peer", peer, "session", session, "error", err,
			"code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
	}
}

// replayLegacyRefresh preserves the existing non-selected refresh path. It
// reads only the destination's existing SENT inventory, never the selected RIB or a
// losing candidate. The engine's existing command admission still decides
// whether this process may write the markers and replayed routes.
// RFC 7313 Section 4: "After the speaker completes the re-advertisement
// of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
//
// The routes and BoRR/EoRR markers are bound to the destination Session the
// refresh arrived on, as the RIB captured it under the same lock that read the
// inventory (replayDestination): a refresh observed for another Session than
// the captured one replays nothing, and a Session that retires mid-refresh
// receives no further routes and no EoRR.
func (r *RIBManager) replayLegacyRefresh(peer netip.Addr, owner, session uint64, fam family.Family) {
	r.peerMu.RLock()
	if !r.peerUp[owner] {
		r.peerMu.RUnlock()
		return
	}
	target, captured := r.replayDestinationLocked(owner, peer)
	if !captured {
		r.peerMu.RUnlock()
		logger().Debug("refresh observation belongs to an unowned destination", "peer", peer, "session", session)
		return
	}
	if target.session != session {
		r.peerMu.RUnlock()
		logger().Debug("refresh observation belongs to an ended Session", "peer", peer, "session", session)
		return
	}
	r.peerMu.RUnlock()

	if _, kept := r.joinPostponedRefresh(target, fam); kept {
		return
	}
	if r.postponeForSentEvent(target, fam) {
		return
	}
	// Every answer but a postponed one is reported where it ended.
	r.postponeUnfinished(target, fam, r.answerRefresh(context.Background(), target, fam))
}

// beginRefresh is openRefresh for a refresh that has nobody to tell: it logs a
// Session that ended and a BoRR that did not leave. Caller MUST NOT hold peerMu.
func (r *RIBManager) beginRefresh(target replayDestination, fam family.Family) (refreshTurn, error) {
	turn, err := r.openRefresh(target, fam)
	if !isReplaySessionEnded(err) {
		logRefreshFailure(r.networkInstance, target, fam, err)
		return turn, err
	}
	if errors.Is(err, rpc.ErrTargetSessionRetired) {
		r.settleReplaySessionRetired(target.owner, target.session, err)
	}
	logger().Warn("refresh replay stopped before BoRR: its destination session ended", "peer", target.peer,
		"session", target.session, "family", fam, "code", codeDoctorBGPSelectedOutput, "fix", fixShowRIBStatus)
	return turn, err
}

// answerRefresh sends the whole answer to one refresh of fam: the BoRR, the
// routes target's Session was sent, then the EoRR. The inventory is read once
// the BoRR is accepted and the sent events of the UPDATEs before it are applied
// (refreshReadable). It never waits for those events, because the goroutine that
// applies them calls it. A Session that ended by then is sent nothing more.
//
// The caller gives an error to postponeUnfinished, which keeps the refresh that
// can be answered or ended later: no BoRR was allowed yet, the routes cannot be read
// yet, or a prefix cannot be sent yet. Every other error is already logged. Caller MUST NOT hold peerMu.
func (r *RIBManager) answerRefresh(ctx context.Context, target replayDestination, fam family.Family) error {
	turn, err := r.beginRefresh(target, fam)
	if err != nil {
		return err
	}
	if err := r.refreshReadable(target, turn); err != nil {
		return err
	}
	return r.answerOpened(ctx, target, fam, turn)
}

// answerOpened sends what follows the BoRR of turn: the recorded routes, then the
// EoRR. When a route sent before the BoRR is still not recorded, the wait for its sent
// event ran out: the recorded routes leave, no EoRR follows them, and the failure
// (errSentRoutesUnrecorded) is logged with its repair. Its errors are those of
// answerRefresh. Caller MUST NOT hold peerMu.
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
func (r *RIBManager) answerOpened(ctx context.Context, target replayDestination, fam family.Family, turn refreshTurn) error {
	r.peerMu.RLock()
	if !r.replayDestinationHeldLocked(target) {
		r.peerMu.RUnlock()
		return errReplayDestinationEnded
	}
	recorded := r.sentUpdateAppliedLocked(replayDestSession{owner: target.owner, session: target.session}, turn.lastUpdate)
	routes, leftOut := r.collectRefreshRoutesLocked(target.owner, fam)
	withdrawn := r.collectWithdrawnRoutesLocked(target, fam, 0)
	r.peerMu.RUnlock()
	defer releasePendingDesired(withdrawn)

	var offers *refreshOffers
	if send := r.refreshTransactions(target); send != nil {
		offers = r.sendRoutesTransactional(ctx, target, fam, routes, withdrawn, send)
	} else {
		offers = r.sendRoutes(target, routes)
		offers.noteStillWithdrawn(len(withdrawn), errReplayTransactionsUnsupported)
	}
	offers.noteLeftOut(leftOut)
	offers.unrecorded = !recorded
	offers.turn = turn
	return r.finishAnswer(ctx, target, fam, offers)
}

// sendRoutesTransactional replays held routes and eligible policy-withdrawn
// pending desired routes on target through the transactional replay worker, and
// answers what became of them. It stops at an ended session and at a refusal
// that neither an election nor a filter explains.
func (r *RIBManager) sendRoutesTransactional(ctx context.Context, target replayDestination, fam family.Family, routes []*Route, pending []*pendingDesiredEntry, send replaySendFunc) *refreshOffers {
	offers := &refreshOffers{}
	keyless := false
	for _, route := range routes {
		key, ok := ribOutKeyForFamilyRoute(route)
		if !ok {
			keyless = true
			continue
		}
		r.peerMu.RLock()
		entry, exists := r.ribOut.Get(target.owner, fam, key)
		if !exists {
			r.peerMu.RUnlock()
			continue
		}
		heldCopy := entry
		heldCopy.addRefs()
		r.peerMu.RUnlock()

		r.offerHeld(ctx, target, fam, key, route, &heldCopy, offers, send)
		heldCopy.release()
		if offers.stopped() {
			return offers
		}
	}
	for _, p := range pending {
		offers.note(r.offerPending(ctx, target, fam, p, offers, send))
		if offers.stopped() {
			return offers
		}
	}
	if keyless {
		// The peer holds a route that was not offered. Noted last, because a refusal
		// stops the offers.
		offers.note(errReplayRouteKey)
	}
	return offers
}

// rememberRefreshSession stores only the latest live state observation in the
// existing peer metadata. It grants nothing and keeps no ended-Session ledger.
// A Session that ends takes the refreshes it was owed with it.
// Callers MUST invoke it before taking peerMu, on both ordinary state rails.
func (r *RIBManager) rememberRefreshSession(peer netip.Addr, owner, session uint64, up, ordinary, ribFromDisable bool) {
	if session == 0 {
		return
	}
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	metadata := r.peerMeta[owner]
	if up {
		if metadata == nil {
			metadata = &peerMetadata{Address: peer}
			r.peerMeta[owner] = metadata
		}
		metadata.refreshOwner, metadata.refreshSession, metadata.refreshOrdinary = owner, session, ordinary
		metadata.ribFromDisable = ribFromDisable
		return
	}
	// A Session that ended before its UP event has no other state here.
	ended := replayDestSession{owner: owner, session: session}
	r.dropPostponedRefreshesLocked(func(destination replayDestSession) bool { return destination == ended })
	if metadata != nil && metadata.refreshSession == session {
		metadata.refreshOwner, metadata.refreshSession, metadata.refreshOrdinary = 0, 0, false
		metadata.ribFromDisable = false
	}
}

// setPeerRIBFromDisableLocked updates the current session's `rib from disable`
// fact under peerMu so even synthetic state events without a captured session
// token record and clear it consistently.
func (r *RIBManager) setPeerRIBFromDisableLocked(owner uint64, addr netip.Addr, disabled bool) {
	metadata := r.peerMeta[owner]
	if metadata == nil {
		if !disabled {
			return
		}
		metadata = &peerMetadata{Address: addr}
		r.peerMeta[owner] = metadata
	}
	metadata.ribFromDisable = disabled
}

// peerRIBFromDisabled reports whether owner's current session carries `rib from disable`.
func (r *RIBManager) peerRIBFromDisabled(owner uint64) bool {
	if owner == 0 {
		return false
	}
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	metadata := r.peerMeta[owner]
	return metadata != nil && metadata.ribFromDisable
}

// copyRefreshSessionLocked MUST run under peerMu when UPDATE metadata replaces
// a peer value. Metadata changes MUST NOT erase the current control tuple.
func (r *RIBManager) copyRefreshSessionLocked(peer uint64, metadata *peerMetadata) {
	if previous := r.peerMeta[peer]; previous != nil {
		metadata.refreshOwner = previous.refreshOwner
		metadata.refreshSession = previous.refreshSession
		metadata.refreshOrdinary = previous.refreshOrdinary
		metadata.ribFromDisable = previous.ribFromDisable
		metadata.attachedObserver = previous.attachedObserver
		metadata.sessionASN = previous.sessionASN
		metadata.sessionInternal = previous.sessionInternal
	}
}

// currentRefreshSession refuses a captured stale observation before any legacy
// bare-address command. A current ordinary observation without eligibility
// never borrows legacy replay. The unrecorded legacy fixture/event form remains
// only when this peer has no captured current control Session.
func (r *RIBManager) currentRefreshSession(peer netip.Addr, owner, session uint64, eligible bool) bool {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	metadata := r.peerMeta[owner]
	if session == 0 {
		return !eligible && (metadata == nil || metadata.refreshSession == 0)
	}
	if owner == 0 || !r.peerUp[owner] || metadata == nil {
		return false
	}
	if metadata.Address != peer {
		return false
	}
	if metadata.refreshSession != session || metadata.refreshOwner != owner {
		return false
	}
	return !metadata.refreshOrdinary || eligible
}
