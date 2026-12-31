// Design: docs/architecture/plugin/rib-storage-design.md -- bounded ordinary output.
// Related: rib_advertise_capture.go -- immutable elected received-route values.
package rib

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"iter"
	"maps"
	"math"
	"net/netip"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// scopedRevision orders published desired state, independently of received
// messages, source-policy epochs, capture revisions and socket generations.
// Zero denotes a fresh empty scope, never an advertised selection.
type scopedRevision uint64

type selectedScopedRoute struct {
	preference locrib.PreferenceSource
	order      uint64
	wire       rpc.SelectedRoute
	steady     selectedItemBudget
	initial    selectedItemBudget
	absence    selectedItemBudget
}

// selectedAcknowledgment contains no route payload. possible includes written
// or unchanged output, output held back behind a direct route (heldBack), and
// an admitted request whose final answer was lost. Such a key MUST retain its
// retirement obligation until an explicit final receipt.
type selectedAcknowledgment struct {
	revision  scopedRevision
	native    []byte
	source    uint64
	possible  bool
	heldBack  bool
	uncertain bool
	family    string
	absence   selectedItemBudget
	failure   *selectedWriteFailure
}

func (ack selectedAcknowledgment) settles(revision uint64) bool {
	return ack.revision == scopedRevision(revision) && !ack.uncertain && ack.failure == nil
}

// selectedWriteFailure is one completed failed attempt of a current output
// key. Only the worker's failed-call/validated-stale branches construct it.
// Nil means no failed attempt; successful receipts replace the acknowledgment
// and release it. It retains no route payload or historical revision list.
type selectedWriteFailure struct {
	revision scopedRevision
	kind     rpc.SelectedRouteKind
	cause    error
}

// selectedDestinationID includes the engine's captured Session token. Two
// separately configured TCP peers may have the same remote IP address.
type selectedDestinationID struct {
	peer    netip.Addr
	session uint64
}

type selectedDispatchItem struct {
	key     advertiseKey
	route   rpc.SelectedRoute
	source  uint64
	budget  selectedItemBudget
	absence selectedItemBudget
}

// selectedDestination is one explicitly admitted destination Session. Its zero
// is uninitialized. The dispatch mutex protects all fields except its channels
// and immutable lifetime/identity. One worker owns each RPC through settlement.
type selectedDestination struct {
	owner           uint64
	cancelBatch     context.CancelFunc
	batchContext    context.Context
	batchDone       chan struct{}
	peer            netip.Addr
	address         string
	session         uint64
	ctx             context.Context
	cancel          context.CancelFunc
	done            chan struct{}
	wake            chan struct{}
	acknowledged    map[advertiseKey]selectedAcknowledgment
	pending         map[advertiseKey]struct{}
	inFlight        []selectedDispatchItem
	ready           bool
	reofferLearned  bool
	reofferAll      bool
	reofferKeys     map[advertiseKey]struct{}
	failure         error
	envelope        selectedBatchEnvelope
	refreshEnvelope selectedBatchEnvelope
	refreshFamilies map[family.Family]struct{}
	refreshPending  map[family.Family]uint64
	refreshOrder    []family.Family
	refreshActive   *selectedRefreshRun
	// refreshUnnegotiated holds the families whose refresh the engine answered
	// with "not negotiated". A Session negotiates once, so an entry stays true.
	refreshUnnegotiated map[family.Family]struct{}
	// refreshUnrecorded holds the families whose last refresh ended with no EoRR,
	// because a route sent before its BoRR was not recorded in time
	// (endUnrecordedRefresh), for a command to read. The next refresh of the family
	// takes it out.
	refreshUnrecorded map[family.Family]struct{}
	// refreshPostponed holds the queued families whose refresh waits for the
	// End-of-RIB or for its sent event (postponeRefreshLocked). The readiness
	// report ends it, and after the report the next second does.
	refreshPostponed map[family.Family]struct{}
	// refreshWaits holds each postponed refresh until it captures its keys.
	refreshWaits map[family.Family]selectedRefreshWait
	// refreshRefusal is why a postponed refresh waits for the next second, and nil
	// at any other time. A batch that leaves meanwhile keeps it as the failure.
	refreshRefusal error
	// readyAt is when ready became true. attached is true for a Session that ran
	// before the RIB joined it (noteAttached). Both say whether the sent event of
	// the End-of-RIB can still come (startingLocked).
	readyAt  time.Time
	attached bool
	// first holds the keys that were current when the Session came up and that the
	// engine has not answered yet. They are written before any later key, and the
	// readiness report waits for them alone. Each is in pending too.
	first map[advertiseKey]struct{}
	// aggregatesOwed is true while the peer-up replay still sends this Session its
	// aggregates (launchPeerUpReplay). It holds back the report and no route. ahead
	// holds the aggregates that wait for a write meanwhile, in pending too: the
	// command behind one ends after 10 seconds, so it goes in front of first.
	aggregatesOwed bool
	ahead          map[advertiseKey]struct{}
	// besideFailure is why the first routes cannot leave, while a batch of later
	// ones leaves beside them (sendBesideFailing). It is nil at any other time.
	besideFailure error
	// retired is the engine's definite refusal of a request bound to this
	// Session (settleRetiredLocked), and nil before one. Once set, the worker
	// sends this Session nothing more and waits for DOWN. It does not always
	// prove that the Session is over: sessionEnded answers that.
	retired error
}

// selectedDispatch holds current admitted origins, desired selections and output
// identities each current destination may still own. It never stores global
// withdrawn history. Nil means ordinary dispatch has not been started.
//
// Capture/election locks may precede mu. No operation holding mu may acquire
// peer/election/storage locks, call the engine, or wait for a worker. Current
// selection callbacks read this mutex alone, independently of event delivery.
type selectedDispatch struct {
	mu              sync.Mutex
	networkInstance string
	ctx             context.Context
	cancel          context.CancelFunc
	send            rpc.SelectRoutesHandler
	refresh         selectedRefreshSender
	configured      selectedConfiguredReplay
	// endOfRIBApplied reports whether the RIB applied the sent event of the
	// End-of-RIB of one family. It is set before the first admission and never
	// changed, takes peerMu, and MUST NOT be called with mu held. Nil means that no
	// refresh waits for the event (sentEventOwed).
	endOfRIBApplied func(owner, session uint64, fam family.Family) bool
	// sentUpdateApplied reports whether the RIB applied the sent event of UPDATE id
	// and of each earlier one on that Session. It is set beside endOfRIBApplied and
	// has the same obligations.
	sentUpdateApplied func(owner, session, id uint64) bool
	// oweRefresh makes the RIB call requestRefresh for the family once the sent event of
	// UPDATE lastUpdate is applied (endUnrecordedRefresh). It is set beside
	// sentUpdateApplied, whose answer alone leads to a call, and has the same obligations.
	oweRefresh   func(target replayDestination, fam family.Family, lastUpdate uint64)
	ready        func(context.Context, string, uint64) error
	reporter     *selectedReporter
	current      map[advertiseKey]*selectedScopedRoute
	origins      map[advertiseKey]map[originIdentity]map[originScope]*originContribution
	scoped       map[originScope]map[advertiseKey]originScopedWinner
	distances    map[string]uint8
	admission    uint64
	destinations map[selectedDestinationID]*selectedDestination
	cut          scopedRevision
	changed      chan struct{}
	onSettled    func()
	// ownAggregate reports whether an origin is the aggregate this RIB makes for
	// key. It is set before the first admission and never changed, takes locks of
	// its own, and MUST NOT be called with mu held. Nil means no aggregates.
	ownAggregate func(producer rpc.OriginProducer, key advertiseKey) bool
	// aggregates holds the prefixes whose aggregate stands in the Loc-RIB as a
	// discard route, and aggregateUnsent the peers that are owed one and were not
	// sent it (learnedHeldBackLocked). The value says that the writer refused it.
	aggregates      map[advertiseKey]struct{}
	aggregateUnsent map[advertiseKey]map[originScope]bool
	// installs is the forked RIB whose routes the engine must hold before a peer
	// is sent one (holdForkedRoute). Nil when none was ever held back.
	installs atomic.Pointer[RIBManager]
	stopped  bool
	fatal    error
}

func newSelectedDispatch(parent context.Context, send rpc.SelectRoutesHandler, ready func(context.Context, string, uint64) error, report func(context.Context, error) error) (*selectedDispatch, error) {
	if parent == nil {
		return nil, errors.New("selected dispatcher needs its plugin lifetime; start it before admitting destinations")
	}
	if send == nil {
		return nil, errors.New("selected dispatcher has no final writer; install the selected SDK operation")
	}
	ctx, cancel := context.WithCancel(parent)
	d := &selectedDispatch{ctx: ctx, cancel: cancel, send: send, ready: ready,
		current: make(map[advertiseKey]*selectedScopedRoute),
		origins: make(map[advertiseKey]map[originIdentity]map[originScope]*originContribution),
		scoped:  make(map[originScope]map[advertiseKey]originScopedWinner), distances: originDefaultDistances(),
		destinations: make(map[selectedDestinationID]*selectedDestination), changed: make(chan struct{}),
		aggregates: make(map[advertiseKey]struct{}), aggregateUnsent: make(map[advertiseKey]map[originScope]bool)}
	if report != nil {
		d.reporter = newSelectedReporter(d, report)
	}
	return d, nil
}

// publish borrows a capture's owned immutable bytes. The hex wire projection
// is made once for the changed winner and shared by all destination batches.
// The caller MUST supply a nonnil capture and keep its fields unchanged until
// return. publish MUST NOT retain the pointer or change the capture; its shared
// immutable byte slices retain their existing lifetime contract.
func (d *selectedDispatch) publish(capture *advertiseRoute) error {
	if d == nil {
		return nil
	}
	level := rpc.SelectedFresh
	switch capture.staleLevel {
	case 0:
	case 1:
		level = rpc.SelectedStale
	case 2:
		level = rpc.SelectedLLGR
	default:
		return errors.New("selected capture has unknown stale treatment; restart the deciding process")
	}
	fam := capture.key.family.String()
	stored := &rpc.StoredRoute{SourcePeer: capture.route.Source.String(), Family: fam,
		AttrHex: hex.EncodeToString(capture.route.Attributes), NextHopHex: hex.EncodeToString(capture.route.NextHop),
		NLRIHex: hex.EncodeToString(capture.route.NLRI), MsgID: capture.route.MessageID,
		SourcePolicyEpoch: capture.route.SourcePolicyEpoch, PathID: capture.route.PathID,
		NLRIFraming: rpc.NLRIFramingSourceWire}
	route := rpc.SelectedRoute{Kind: rpc.SelectedRouteReceived, Family: fam,
		KeyNLRI: capture.keyNLRI, Route: stored, SourceReceipt: capture.route.SourceReceipt,
		SourceAddPath: capture.route.AddPath, Retained: capture.staleLevel > 0,
		StaleLevel: level, FlowSpecRedirectRefused: capture.redirectRefused}
	current, err := newSelectedScopedRoute(route)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := d.advanceLocked(); err != nil {
		return err
	}
	current.preference = locrib.PreferenceSource{Protocol: "ibgp", Metric: capture.metric}
	if capture.isEBGP {
		current.preference.Protocol = "ebgp"
	}
	if previous := d.current[capture.key]; previous != nil {
		current.order = previous.order
	} else {
		if d.admission == math.MaxUint64 {
			return errors.New("selected admission order exhausted; restart the deciding process")
		}
		d.admission++
		current.order = d.admission
	}
	current.wire.Revision = uint64(d.cut)
	d.current[capture.key] = current
	for scope := range d.originScopesLocked(capture.key) {
		if err := d.reelectOriginLocked(scope, capture.key, false); err != nil {
			return err
		}
	}
	for _, destination := range d.destinations {
		d.queueSelectedKeyLocked(destination, capture.key)
	}
	d.signalLocked()
	return nil
}

func (d *selectedDispatch) advanceLocked() error {
	if d.stopped {
		return errors.New("selected dispatcher has stopped; restart the deciding process before replay")
	}
	if d.cut == scopedRevision(math.MaxUint64) {
		d.failLocked(errors.New("selected scope revision exhausted; restart the deciding process before replay"))
		return d.fatal
	}
	d.cut++
	return nil
}

func (d *selectedDispatch) remove(key advertiseKey) error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, exists := d.current[key]; !exists {
		return nil
	}
	if err := d.advanceLocked(); err != nil {
		return err
	}
	delete(d.current, key)
	for scope := range d.originScopesLocked(key) {
		if err := d.reelectOriginLocked(scope, key, false); err != nil {
			return err
		}
	}
	for _, destination := range d.destinations {
		d.queueSelectedKeyLocked(destination, key)
	}
	d.signalLocked()
	return nil
}

// renewSource is the rollback publication after the engine restores fresh
// source leases. Even equal bytes MUST acquire a new scope revision: an old
// queued request has not necessarily acquired its now-revoked write guard.
func (d *selectedDispatch) renewSource(receipts []uint64) error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var matched int
	for _, current := range d.current {
		if selectedReceiptIn(current.wire.SourceReceipt, receipts) {
			matched++
		}
	}
	if uint64(matched) > math.MaxUint64-uint64(d.cut) {
		d.failLocked(errors.New("selected scope revision exhausted during source restore; restart the deciding process"))
		return d.fatal
	}
	for key, current := range d.current {
		if !selectedReceiptIn(current.wire.SourceReceipt, receipts) {
			continue
		}
		if err := d.advanceLocked(); err != nil {
			return err
		}
		next := *current
		next.wire.Revision = uint64(d.cut)
		d.current[key] = &next
		for scope := range d.originScopesLocked(key) {
			if err := d.reelectOriginLocked(scope, key, false); err != nil {
				return err
			}
		}
		for _, destination := range d.destinations {
			d.queueSelectedKeyLocked(destination, key)
		}
	}
	d.signalLocked()
	return nil
}

// fail publishes an unrecoverable capture failure before a final-writer query
// or settlement can authorize the previous snapshot. Nil is passive storage.
func (d *selectedDispatch) fail(err error) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.failLocked(err)
}

func (d *selectedDispatch) failLocked(err error) {
	if d.fatal != nil {
		return
	}
	d.fatal = err
	d.signalLocked()
}

func selectedReceiptIn(receipt uint64, receipts []uint64) bool {
	return slices.Contains(receipts, receipt)
}

func (d *selectedDispatch) signalLocked() {
	close(d.changed)
	d.changed = make(chan struct{})
	for _, destination := range d.destinations {
		select {
		case destination.wake <- struct{}{}:
		default:
		}
	}
}

// destinationUp is called only from the authenticated exact destination-owner
// projection. An UP received through source/state grants alone is insufficient.
func (d *selectedDispatch) destinationOwnerUp(peer netip.Addr, owner, session uint64) error {
	return d.admitDestination(peer, owner, session, false)
}

// admitDestination is destinationOwnerUp for a caller that also says whether the
// peer-up replay is about to send the Session its aggregates. The worker then holds
// its readiness report, and that caller MUST have aggregatesSettled called.
func (d *selectedDispatch) admitDestination(peer netip.Addr, owner, session uint64, aggregatesOwed bool) error {
	if owner == 0 {
		return errors.New("selected destination has no original Peer owner; preserve its authenticated state event")
	}
	if !peer.IsValid() {
		return errors.New("selected destination has no peer address; use its authenticated state event")
	}
	if session == 0 {
		return errors.New("selected destination has no Session token; use its authenticated UP receipt")
	}
	address := peer.String()
	refreshFamilies := selectedRefreshFamilies()
	input := rpc.SelectRoutesInput{NetworkInstance: d.networkInstance, Destination: address, DestinationSession: session}
	envelope, err := newSelectedBatchEnvelope(input)
	if err != nil {
		return err
	}
	input.Refresh = true
	refreshEnvelope, err := newSelectedBatchEnvelope(input)
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.stopped {
		return errors.New("selected dispatcher has stopped; start a new deciding process")
	}
	id := selectedDestinationID{peer: peer, session: session}
	if previous := d.destinations[id]; previous != nil {
		if previous.owner != owner {
			return errors.New("selected destination Session has another original Peer owner; preserve its authenticated owner")
		}
		return nil
	}
	scope := originScope{peer: peer, owner: owner}
	if err := d.reofferRefusedOriginsLocked(scope); err != nil {
		return err
	}
	// Every new session is sent the aggregates (replayAggregatesToPeer).
	for key := range d.aggregateUnsent {
		if err := d.dropAggregateUnsentLocked(scope, key); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithCancel(d.ctx)
	destination := &selectedDestination{owner: owner, peer: peer, address: address, session: session,
		envelope: envelope, refreshEnvelope: refreshEnvelope, refreshFamilies: refreshFamilies,
		ctx: ctx, cancel: cancel, done: make(chan struct{}), wake: make(chan struct{}, 1),
		acknowledged: make(map[advertiseKey]selectedAcknowledgment), pending: make(map[advertiseKey]struct{}, len(d.current)),
		aggregatesOwed: aggregatesOwed}
	for key := range d.current {
		destination.pending[key] = struct{}{}
	}
	for key := range d.scoped[originScope{peer: peer, owner: owner}] {
		destination.pending[key] = struct{}{}
	}
	destination.first = maps.Clone(destination.pending)
	d.destinations[id] = destination
	destination.wake <- struct{}{}
	// This is the destination Session's one long-lived component worker, not
	// a goroutine per route, message or retry. DOWN/stop cancel and join it.
	go d.run(destination)
	return nil
}

func (d *selectedDispatch) destinationDown(ctx context.Context, peer netip.Addr, session uint64) error {
	if d == nil {
		return nil
	}
	if session == 0 {
		return errors.New("selected destination DOWN has no captured Session; use the ended Session receipt")
	}
	id := selectedDestinationID{peer: peer, session: session}
	d.mu.Lock()
	destination := d.destinations[id]
	if destination == nil {
		d.mu.Unlock()
		return nil
	}
	destination.cancel()
	d.mu.Unlock()
	select {
	case <-destination.done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("selected output to %s Session %d did not retire: %w; inspect the destination and retry its removal", peer, session, ctx.Err())
	}
}

func (d *selectedDispatch) stop(ctx context.Context) error {
	if d == nil {
		return nil
	}
	d.mu.Lock()
	d.stopped = true
	d.cancel()
	active := make([]*selectedDestination, 0, len(d.destinations))
	for _, destination := range d.destinations {
		active = append(active, destination)
	}
	d.mu.Unlock()
	var refused error
	for _, destination := range active {
		refused = errors.Join(refused, d.destinationDown(ctx, destination.peer, destination.session))
	}
	if d.reporter != nil {
		select {
		case <-d.reporter.done:
		case <-ctx.Done():
			refused = errors.Join(refused, ctx.Err())
		}
	}
	return refused
}

func (d *selectedDispatch) run(destination *selectedDestination) {
	defer d.destinationFinished(destination)
	// reportFailed is true from a refused readiness report until the next batch or
	// the next retry pause, so a report that fails holds back no route.
	reportFailed := false
	// refreshRetry runs while a postponed refresh waits for its next try
	// (postponeRefreshLocked). askAgain is true once it fired.
	refreshRetry := time.NewTimer(time.Second)
	refreshRetry.Stop()
	defer refreshRetry.Stop()
	askAgain := false
	for {
		select {
		case <-destination.ctx.Done():
			return
		case <-destination.wake:
		case <-refreshRetry.C:
			askAgain = true
		}
		for destination.ctx.Err() == nil {
			select {
			case <-refreshRetry.C:
				askAgain = true
			default: // Ordinary work goes on until the second is over.
			}
			d.mu.Lock()
			if askAgain {
				askAgain = false
				destination.refreshPostponed = nil
				destination.refreshRefusal = nil
			}
			if destination.ctx.Err() != nil {
				d.mu.Unlock()
				return
			}
			if destination.retired != nil {
				// The engine retired this Session, so every request would be
				// refused the same way. Send nothing more; DOWN ends the worker.
				d.mu.Unlock()
				break
			}
			if destination.reofferAll {
				// Re-read the elected union only after the predecessor settles.
				// Scoped-only origins have no key in the common learned map.
				// Direct pending insertion forces the same revision through the
				// new policy without replacing its candidate or source receipt.
				// The new policy can give a refused origin a usable next hop.
				if err := d.reofferRefusedOriginsLocked(originScope{peer: destination.peer, owner: destination.owner}); err != nil {
					d.failLocked(err)
				}
				for key := range d.current {
					destination.pending[key] = struct{}{}
				}
				for key := range d.scoped[originScope{peer: destination.peer, owner: destination.owner}] {
					destination.pending[key] = struct{}{}
				}
				destination.reofferAll = false
				destination.reofferLearned = false
			}
			if destination.reofferLearned {
				// Consume only after any predecessor request completed. Its
				// suppressed receipt cannot erase this newer policy request.
				for key := range d.current {
					// A common learned key may elect a local origin only in
					// this scope. Policy reoffer MUST preserve that local output.
					current := d.currentForLocked(destination, key)
					if current == nil {
						continue // Held back behind the aggregate of the prefix.
					}
					if current.wire.Kind == rpc.SelectedRouteReceived {
						destination.pending[key] = struct{}{}
					}
				}
				destination.reofferLearned = false
			}
			if len(destination.reofferKeys) > 0 {
				// Prefix-restricted hand-back from direct withdrawal: consume
				// only after any predecessor request settled so an earlier
				// held-back receipt cannot erase this fresh write.
				for key := range destination.reofferKeys {
					if d.currentForLocked(destination, key) != nil {
						destination.pending[key] = struct{}{}
					}
				}
				clear(destination.reofferKeys)
			}
			if d.refreshQueuedLocked(destination) {
				refresh := d.startRefreshLocked(destination)
				begins := refresh.phase == selectedRefreshBegin
				d.mu.Unlock()
				err := d.refreshStep(destination, refresh)
				d.mu.Lock()
				waits := destination.refreshRefusal != nil
				postponed := d.postponeRefreshLocked(destination, refresh, err)
				if postponed {
					err = destination.refreshRefusal // nil before the report
					if err != nil && !waits {
						refreshRetry.Reset(time.Second)
					}
				}
				// A postponed refresh goes on to the ordinary batch below. A real
				// failure stands until then: a batch that leaves ends it, and so
				// does an empty one. It stands too when a refresh only began,
				// because no route was answered. The next step that succeeds ends it.
				sentNoRoute := postponed || (begins && err == nil)
				if !sentNoRoute || !failsOutput(destination.failure) {
					destination.failure = err
				}
				refresh.failure = err
				_, retired := errors.AsType[*sessionRetiredRefusal](err)
				if retired {
					d.settleRetiredLocked(destination, err)
				}
				d.signalChangeLocked()
				d.signalReportLocked()
				d.mu.Unlock()
				if destination.ctx.Err() != nil {
					return
				}
				if retired {
					continue // A definite refusal is not retried: the guard above parks the worker.
				}
				if postponed {
					continue // It has sent no route, so it holds back no ordinary batch.
				}
				if err == nil {
					continue
				}
				// A refresh that cannot finish holds back every ordinary batch.
				// A route that is gone cannot wait for it: the neighbor would
				// keep forwarding on it for as long as the refresh fails.
				d.withdrawBesideRefresh(destination) //nolint:errcheck // sendBatch recorded the failure on the destination, and the next failed step sends the key again
				if !selectedDispatchRetry(destination) {
					return
				}
				continue
			}
			if !reportFailed && d.reportDueLocked(destination) {
				// Keys published since the Session came up can still be pending.
				d.mu.Unlock()
				reportFailed = !d.completeReady(destination)
				continue
			}
			early := earlyKeys(destination)
			batch, items, buildError := d.batchLocked(destination, early)
			if len(items) == 0 {
				if early != nil && buildError == nil {
					// Nothing is owed for any key of the set any more, and the
					// pass above took each one out of it.
					d.mu.Unlock()
					continue
				}
				if !reportFailed || buildError != nil {
					destination.failure = buildError
					if buildError == nil {
						destination.failure = destination.refreshRefusal
					}
				}
				d.signalChangeLocked()
				d.signalReportLocked()
				d.mu.Unlock()
				if buildError == nil && !reportFailed {
					break
				}
				reportFailed = false
				if early != nil {
					d.sendBesideFailing(destination, early) //nolint:errcheck // sendBatch recorded the failure on the destination, and the keys stay pending
				}
				if !selectedDispatchRetry(destination) {
					return
				}
				continue
			}
			d.admitBatchLocked(destination, items)
			d.mu.Unlock()
			err := d.sendBatch(destination, batch, items)
			reportFailed = false
			if err == nil {
				continue
			}
			if _, retired := errors.AsType[*sessionRetiredRefusal](err); retired {
				continue // sendBatch settled it: the guard above parks the worker.
			}
			if early != nil {
				d.sendBesideFailing(destination, early) //nolint:errcheck // sendBatch recorded the failure on the destination, and the keys stay pending
			}
			// One bounded retry timer belongs to this worker. Publication can
			// wake it sooner; healthy recipients have independent workers.
			if !selectedDispatchRetry(destination) {
				return
			}
		}
	}
}

// destinationFinished releases only this worker's Session before waking any
// joiner. The worker still owns cleanup if the caller's DOWN deadline elapsed.
func (d *selectedDispatch) destinationFinished(destination *selectedDestination) {
	d.mu.Lock()
	defer d.mu.Unlock()
	id := selectedDestinationID{peer: destination.peer, session: destination.session}
	if d.destinations[id] == destination {
		delete(d.destinations, id)
		d.pruneDisconnectedOriginsLocked(originScope{peer: destination.peer, owner: destination.owner})
		d.signalChangeLocked()
		d.signalReportLocked()
	}
	close(destination.done)
}

func selectedDispatchRetry(destination *selectedDestination) bool {
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-destination.ctx.Done():
		return false
	case <-destination.wake:
		return true
	case <-timer.C:
		return true
	}
}

// setOnSettled registers a non-blocking wake callback invoked whenever a
// destination finishes work or exits. The callback MUST NOT acquire d.mu,
// wait on a worker, or perform I/O.
func (d *selectedDispatch) setOnSettled(fn func()) {
	if d == nil {
		return
	}
	d.mu.Lock()
	d.onSettled = fn
	d.mu.Unlock()
}

func (d *selectedDispatch) signalChangeLocked() {
	close(d.changed)
	d.changed = make(chan struct{})
	if d.onSettled != nil {
		d.onSettled()
	}
}

func (d *selectedDispatch) completeReady(destination *selectedDestination) bool {
	var err error
	if d.ready != nil {
		err = d.ready(destination.ctx, destination.address, destination.session)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if destination.ctx.Err() != nil {
		return false
	}
	if err != nil {
		destination.failure = err
		d.signalChangeLocked()
		d.signalReportLocked()
		return false
	}
	destination.ready, destination.readyAt = true, time.Now()
	destination.failure = nil
	destination.first = nil
	destination.refreshPostponed = nil // The End-of-RIB can leave now, so try each refresh again.
	d.signalChangeLocked()
	return true
}

func (d *selectedDispatch) completeLocked(destination *selectedDestination, items []selectedDispatchItem, output *rpc.SelectRoutesOutput) error {
	var refused error
	for i := range items {
		item := &items[i]
		result := output.Results[i]
		// These are open final wire outcomes; Validate has refused unknowns.
		switch result.Outcome {
		case rpc.SelectedWritten, rpc.SelectedUnchanged:
			destination.acknowledged[item.key] = selectedAcknowledgment{revision: scopedRevision(item.route.Revision),
				native: item.route.KeyNLRI, source: item.source, possible: true, family: item.route.Family, absence: item.absence}
		case rpc.SelectedHeldBack:
			// A direct route currently holds the slot on the peer. Keep
			// possible true so the key remains eligible to re-advertise on
			// hand-back or retire on withdrawal, while marking heldBack true
			// to record that it is not currently on the wire.
			destination.acknowledged[item.key] = selectedAcknowledgment{revision: scopedRevision(item.route.Revision),
				native: item.route.KeyNLRI, source: item.source, possible: true, heldBack: true, family: item.route.Family, absence: item.absence}
		case rpc.SelectedSuppressed, rpc.SelectedAbsent, rpc.SelectedRefused:
			// A refused route is settled at this revision, like a suppressed
			// one: the writer withdrew what the peer held, and the same route
			// would be refused again, so it is not retried.
			if d.currentForLocked(destination, item.key) != nil {
				destination.acknowledged[item.key] = selectedAcknowledgment{revision: scopedRevision(item.route.Revision),
					native: item.route.KeyNLRI, source: item.source, family: item.route.Family, absence: item.absence}
			} else {
				delete(destination.acknowledged, item.key)
			}
		case rpc.SelectedStaleRevision:
			cause := errors.New("selected writer reports a newer revision; reconcile the current destination selection")
			ack := destination.acknowledged[item.key]
			ack.failure = &selectedWriteFailure{revision: scopedRevision(item.route.Revision), kind: item.route.Kind, cause: cause}
			destination.acknowledged[item.key] = ack
			refused = errors.Join(refused, cause)
			// An earlier acknowledgement at this revision cannot settle a
			// new policy reoffer that the writer just refused.
			continue
		case rpc.SelectedOutcomeUnspecified:
			panic("BUG: validated selected outcome is unspecified")
		default:
			panic("BUG: validated selected outcome is unknown")
		}
		// Answered once is enough for the report: a version that was published
		// during the write is a later change.
		delete(destination.first, item.key)
		delete(destination.ahead, item.key)
		settled := d.keySettledLocked(destination, item.key)
		if settled {
			delete(destination.pending, item.key)
		}
		if refresh := destination.refreshActive; refresh != nil {
			delete(refresh.keys, item.key)
			if settled {
				delete(refresh.ordinary, item.key)
				continue
			}
			if refresh.ordinary == nil {
				refresh.ordinary = make(map[advertiseKey]struct{})
			}
			refresh.ordinary[item.key] = struct{}{}
		}
	}
	return refused
}

// batchLocked derives absence only from possible output. Suppressed current
// keys are retained only to avoid re-sending unchanged policy exclusions. It reads
// the keys of early, and every pending key when early is nil.
func (d *selectedDispatch) batchLocked(destination *selectedDestination, early map[advertiseKey]struct{}) (rpc.SelectRoutesInput, []selectedDispatchItem, error) {
	if d.fatal != nil {
		return destination.envelope.input, nil, d.fatal
	}
	if early != nil {
		return destination.envelope.pack(d.itemsForKeysLocked(destination, early))
	}
	return destination.envelope.pack(d.pendingItemsLocked(destination))
}

// pendingItemsLocked borrows current captures only during batch construction.
// The receiver MUST hold d.mu through iteration and MUST NOT retain the iterator.
func (d *selectedDispatch) pendingItemsLocked(destination *selectedDestination) iter.Seq[selectedDispatchItem] {
	return d.itemsForKeysLocked(destination, destination.pending)
}

func selectedDispatchKey(name string, raw []byte) (advertiseKey, error) {
	fam, found := family.LookupFamily(name)
	if !found {
		return advertiseKey{}, errors.New("current selection names an unknown family; use the registered selected family")
	}
	key := advertiseKey{family: fam}
	if storage.IsCIDRFamily(fam) {
		cidr := raw
		if nlrisplit.KeysByCIDR(fam) {
			// Labeled unicast carries its label stack in native advertisement
			// framing while CIDR storage keys by the stripped prefix alone
			// (RFC 8277 Section 2.5).
			var scratch [nlrisplit.PrefixKeyScratchSize]byte
			var err error
			cidr, err = nlrisplit.RouteCIDR(fam, raw, scratch[:], false)
			if err != nil {
				return key, errors.New("current selection has an invalid CIDR key; use native advertisement framing")
			}
		}
		_, prefix, valid := parsePrevKey(fam, cidr, false)
		if !valid {
			return key, errors.New("current selection has an invalid CIDR key; use native advertisement framing")
		}
		key.prefix = prefix
		return key, nil
	}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	native, valid := routeIdentity(fam, raw, false, false, scratch[:])
	if !valid {
		return key, errors.New("current selection has an invalid native key; use native advertisement framing")
	}
	key.native = string(native)
	return key, nil
}

func (d *selectedDispatch) currentSelection(ctx context.Context, input rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	peer, err := parsePeerAddr(input.Destination)
	if err != nil {
		return nil, err
	}
	keys := make([]advertiseKey, len(input.Keys))
	for i, key := range input.Keys {
		keys[i], err = selectedDispatchKey(key.Family, key.KeyNLRI)
		if err != nil {
			return nil, err
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.fatal != nil {
		return nil, d.fatal
	}
	destination := d.destinations[selectedDestinationID{peer: peer, session: input.DestinationSession}]
	if destination == nil {
		return nil, errors.New("current selection destination is not admitted; use its authenticated owner and Session")
	}
	if destination.session != input.DestinationSession {
		return nil, errors.New("current selection destination Session ended; use the current UP receipt")
	}
	if err := destination.ctx.Err(); err != nil {
		return nil, err
	}
	output := &rpc.CurrentSelectionOutput{NetworkInstance: input.NetworkInstance, Destination: input.Destination, DestinationSession: input.DestinationSession,
		Cut: uint64(d.cut), Results: make([]rpc.CurrentSelectionResult, len(keys))}
	for i, key := range keys {
		requested := input.Keys[i]
		result := rpc.CurrentSelectionResult{Family: requested.Family, KeyNLRI: append([]byte(nil), requested.KeyNLRI...),
			Revision: requested.Revision, Presence: rpc.CurrentSelectionAbsent}
		if current := d.currentForLocked(destination, key); current != nil {
			result.Presence, result.CurrentRevision = rpc.CurrentSelectionPresent, current.wire.Revision
		}
		output.Results[i] = result
	}
	return output, nil
}
