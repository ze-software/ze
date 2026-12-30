// Design: docs/architecture/plugin/rib-storage-design.md -- admitted scoped origins.
// Related: rib_selected_dispatch.go -- one common learned winner and bounded output.
// Related: internal/core/rib/locrib/preference.go -- shared distance/metric order.
package rib

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// originScope is the original configured Peer, independent of physical Session.
// It names no send authority; the issuer receipt and final writer supply that.
type originScope struct {
	peer  netip.Addr
	owner uint64
}

// originIdentity is a contribution, not a preference or a writer revision.
// Legal path zero is distinguished from an absent path identifier.
type originIdentity struct {
	producer rpc.OriginProducer
	kind     rpc.OriginSourceKind
	protocol redistevents.ProtocolID
	instance uint64
	path     uint32
	addPath  bool
}

// originContribution owns one current engine-issued scope membership. Its
// input is immutable and retains opaque original build/context facts. The
// central key/identity table shares the candidate population across scopes;
// destinations never hold a copied candidate RIB or a losing-candidate ladder.
// Zero/nil is not an admitted contribution; newOriginContribution validates it.
//
// delivery, with the refusal it can name, is all that changes after admission.
// It belongs to the contribution because the answer to the producer outlives the destination: a
// session that ends takes its acknowledgments with it (destinationFinished).
type originContribution struct {
	input    rpc.OriginIntakeInput
	wire     *selectedScopedRoute
	order    uint64
	delivery originDelivery
	// localAggregate marks the aggregate this RIB makes. It is set at admission
	// and never changed. scopeOffersAggregateLocked reads it.
	localAggregate bool
	// refusal is why the writer refused the route, set with originDeliveryRefused.
	refusal rpc.SelectedRefusal
}

// originDelivery is what the final writer last answered for one contribution,
// whichever session of its scope carried the write. Protected by the dispatch
// mutex.
type originDelivery uint8

const (
	// originDeliveryNone: no session was sent the route. Either no write was
	// attempted, or the writer answered that it sent nothing.
	originDeliveryNone originDelivery = iota
	// originDeliveryWritten: the writer confirmed the route on a session.
	originDeliveryWritten
	// originDeliveryUnknown: a write ended with no usable answer, so the route
	// may or may not have left.
	originDeliveryUnknown
	// originDeliveryRefused: the writer cannot send this route to the peer, and
	// withdrew the version the peer held.
	originDeliveryRefused
)

// noteOriginDeliveriesLocked records what one sender call answered for each
// origin it carried. refusal is the call's own error, read before any
// cancellation of the batch: a session can end while the call returns, and a
// receipt the writer gave stays true of the route it names. The caller MUST
// hold d.mu, and output MUST be validated when refusal is nil.
func (d *selectedDispatch) noteOriginDeliveriesLocked(destination *selectedDestination, items []selectedDispatchItem, output *rpc.SelectRoutesOutput, refusal error) {
	if _, ended := errors.AsType[*sessionRetiredRefusal](refusal); ended {
		return // Nothing of the request reached the Session, so nothing changed.
	}
	scope := originScope{peer: destination.peer, owner: destination.owner}
	for i := range items {
		item := &items[i]
		if item.route.Kind != rpc.SelectedRouteOrigin {
			continue
		}
		origin := d.originByReceiptLocked(scope, item.key, item.route.OriginReceipt)
		if origin == nil {
			continue // Withdrawn or replaced while the call ran: nobody asks about it.
		}
		if refusal != nil {
			if origin.delivery != originDeliveryWritten {
				origin.delivery = originDeliveryUnknown
			}
			continue
		}
		// Output.Validate refused every outcome outside this set.
		switch output.Results[i].Outcome {
		case rpc.SelectedWritten, rpc.SelectedUnchanged:
			origin.delivery = originDeliveryWritten
			if origin.localAggregate {
				d.forgetAggregateUnsentLocked(scope, item.key)
			}
		case rpc.SelectedSuppressed, rpc.SelectedAbsent, rpc.SelectedHeldBack:
			origin.delivery = originDeliveryNone
		case rpc.SelectedRefused:
			origin.delivery, origin.refusal = originDeliveryRefused, output.Results[i].Refusal
			if origin.localAggregate {
				d.noteAggregateUnsentLocked(scope, item.key, true)
			}
			// The refused route leaves the election, so the peer is sent the next
			// best one, whether or not a caller waits for this answer.
			if d.stopped {
				continue
			}
			if err := d.reelectOriginLocked(scope, item.key, false); err != nil {
				d.failLocked(err)
			}
		case rpc.SelectedStaleRevision:
			// The writer left the session as it was.
		case rpc.SelectedOutcomeUnspecified:
			panic("BUG: validated selected outcome is unspecified")
		default:
			panic("BUG: validated selected outcome is unknown")
		}
	}
}

// reofferRefusedOriginsLocked makes the origins of scope that the writer refused
// eligible again. A refusal is about one session: the next one can have another
// message size, or an address for next-hop self.
func (d *selectedDispatch) reofferRefusedOriginsLocked(scope originScope) error {
	for key, identities := range d.origins {
		refused := false
		for _, members := range identities {
			origin := members[scope]
			if origin == nil {
				continue
			}
			if origin.delivery == originDeliveryRefused {
				origin.delivery, refused = originDeliveryNone, true
			}
		}
		if !refused {
			continue
		}
		if err := d.reelectOriginLocked(scope, key, false); err != nil {
			return err
		}
	}
	return nil
}

// originByReceiptLocked finds the admission an issued receipt names. The loop is
// bounded by the producers that announce this one key.
func (d *selectedDispatch) originByReceiptLocked(scope originScope, key advertiseKey, receipt uint64) *originContribution {
	for _, members := range d.origins[key] {
		origin := members[scope]
		if origin == nil {
			continue
		}
		if origin.input.OriginReceipt == receipt {
			return origin
		}
	}
	return nil
}

type originScopedWinner struct{ candidate, current *selectedScopedRoute }

func newOriginContribution(input rpc.OriginIntakeInput) (*originContribution, advertiseKey, originIdentity, error) {
	if err := input.Validate(time.Now()); err != nil {
		return nil, advertiseKey{}, originIdentity{}, err
	}
	key, err := selectedDispatchKey(input.Route.Family, input.Route.KeyNLRI)
	if err != nil {
		return nil, key, originIdentity{}, err
	}
	id := originIdentity{producer: input.Producer, kind: input.Source.Kind,
		instance: input.Source.Instance, path: input.Route.SourcePathID, addPath: input.Route.SourceAddPath}
	switch input.Source.Kind {
	case rpc.OriginSourceLocalBGP, rpc.OriginSourceConfiguredBGP:
		// Explicit BGP origins use the existing static preference class only.
	case rpc.OriginSourceRedistributed:
		var known bool
		id.protocol, known = redistevents.ProtocolIDOf(input.Source.Protocol)
		if !known {
			return nil, key, id, fmt.Errorf("origin source protocol %q is not registered; retain its accepted producer provenance", input.Source.Protocol)
		}
		if redistevents.WouldLoop(input.Source.Protocol, redistevents.ProtocolName(bgpProtocolID)) {
			return nil, key, id, errors.New("origin source would redistribute BGP back into BGP; remove that redistribution rule")
		}
	case rpc.OriginSourceUnspecified:
		return nil, key, id, errors.New("origin source is unspecified; preserve engine provenance")
	default:
		return nil, key, id, errors.New("origin source kind is unknown; use a supported engine origin kind")
	}
	owned := rpc.CloneOriginIntake(input)
	wire, err := newSelectedScopedRoute(rpc.SelectedRoute{Kind: rpc.SelectedRouteOrigin,
		Family: owned.Route.Family, KeyNLRI: owned.Route.KeyNLRI, OriginReceipt: owned.OriginReceipt,
		StaleLevel: rpc.SelectedFresh, Route: &rpc.StoredRoute{Family: owned.Route.Family,
			NLRIHex: hex.EncodeToString(owned.Route.KeyNLRI), NLRIFraming: rpc.NLRIFramingPrefixOnly}})
	if err != nil {
		return nil, key, id, err
	}
	wire.preference = locrib.PreferenceSource{Protocol: owned.Source.Protocol, Metric: owned.Source.Metric,
		DistanceOverride: owned.Source.Distance, HasDistanceOverride: owned.Source.HasDistance}
	if id.kind != rpc.OriginSourceRedistributed {
		wire.preference.Protocol = "static"
	}
	return &originContribution{input: owned, wire: wire}, key, id, nil
}

// currentForLocked answers the route a destination is owed for key, nil when it
// is owed none. Nil is possible for a key of d.current (learnedHeldBackLocked).
func (d *selectedDispatch) currentForLocked(destination *selectedDestination, key advertiseKey) *selectedScopedRoute {
	return d.currentScopeLocked(originScope{peer: destination.peer, owner: destination.owner}, key)
}

func (d *selectedDispatch) currentScopeLocked(scope originScope, key advertiseKey) *selectedScopedRoute {
	if scoped := d.scoped[scope]; scoped != nil {
		if value, found := scoped[key]; found {
			return value.current
		}
	}
	if d.learnedHeldBackLocked(scope, key) {
		return nil
	}
	return d.current[key]
}

func (d *selectedDispatch) originLocked(key advertiseKey, id originIdentity, scope originScope) *originContribution {
	return d.origins[key][id][scope]
}

func (d *selectedDispatch) originPreferenceLocked(route *selectedScopedRoute) locrib.Preference {
	return locrib.PreferenceFor(route.preference, func(protocol string) (uint8, bool) {
		value, found := d.distances[protocol]
		return value, found
	})
}

// scopeOffersAggregateLocked reports whether the peer of scope can be sent the
// aggregate this RIB makes for key. An aggregate the writer refused is not
// offered, so the peer keeps the learned route behind it.
func (d *selectedDispatch) scopeOffersAggregateLocked(scope originScope, key advertiseKey) bool {
	for _, members := range d.origins[key] {
		origin := members[scope]
		if origin == nil {
			continue
		}
		if !origin.localAggregate {
			continue
		}
		if origin.delivery != originDeliveryRefused {
			return true
		}
	}
	return false
}

// electOriginLocked sees exactly one learned BGP winner. It never reads received
// candidates and never evaluates export. Equal rank preserves admission order.
//
// The learned route leaves the election while the aggregate of this RIB stands
// for the same prefix, as it leaves the Loc-RIB (locrib selectBest), so the peer
// is told what this router forwards by, whatever `rib distance static` says.
//
// RFC 4632 Section 5.1: "A router that generates an aggregate route for multiple, more-specific routes must discard packets that match the aggregate route, but not any of the more-specific routes."
func (d *selectedDispatch) electOriginLocked(scope originScope, key advertiseKey) *selectedScopedRoute {
	best := d.current[key]
	if d.learnedHeldBackLocked(scope, key) || d.scopeOffersAggregateLocked(scope, key) {
		best = nil
	}
	for _, members := range d.origins[key] {
		origin := members[scope]
		if origin == nil {
			continue
		}
		if origin.delivery == originDeliveryRefused {
			continue // The peer cannot be sent it (reofferRefusedOriginsLocked).
		}
		candidate := origin.wire
		if best == nil {
			best = candidate
			continue
		}
		rank := d.originPreferenceLocked(candidate)
		previous := d.originPreferenceLocked(best)
		if rank.Before(previous) {
			best = candidate
			continue
		}
		if previous.Before(rank) {
			continue
		}
		if candidate.order < best.order {
			best = candidate
		}
	}
	return best
}

// reelectOriginLocked publishes a winner or preference-generation renewal. Its immutable
// scoped revision is read by dispatch, refresh and CurrentSelection together.
func (d *selectedDispatch) reelectOriginLocked(scope originScope, key advertiseKey, renew bool) error {
	previous, scoped := d.scoped[scope][key]
	if scoped && !d.scopeHasOriginLocked(scope, key) && !d.scopeHasDestinationLocked(scope) {
		d.clearOriginSelectionLocked(scope, key)
		return nil
	}
	winner := d.electOriginLocked(scope, key)
	if !renew {
		if scoped {
			if previous.candidate == winner {
				return nil
			}
		} else if winner == d.current[key] {
			return nil
		}
	}
	if err := d.advanceLocked(); err != nil {
		return err
	}
	if winner == nil {
		d.clearOriginSelectionLocked(scope, key)
	} else {
		next := *winner
		next.wire.Revision = uint64(d.cut)
		if d.scoped[scope] == nil {
			d.scoped[scope] = make(map[advertiseKey]originScopedWinner)
		}
		d.scoped[scope][key] = originScopedWinner{candidate: winner, current: &next}
	}
	d.queueOriginKeyLocked(scope, key)
	return nil
}

func (d *selectedDispatch) clearOriginSelectionLocked(scope originScope, key advertiseKey) {
	delete(d.scoped[scope], key)
	if len(d.scoped[scope]) == 0 {
		delete(d.scoped, scope)
	}
}

func (d *selectedDispatch) scopeHasOriginLocked(scope originScope, key advertiseKey) bool {
	for _, members := range d.origins[key] {
		if members[scope] != nil {
			return true
		}
	}
	return false
}

func (d *selectedDispatch) scopeHasDestinationLocked(scope originScope) bool {
	for id, destination := range d.destinations {
		if id.peer == scope.peer && destination.owner == scope.owner {
			return true
		}
	}
	return false
}

// An active Session may still need a scoped fallback's newer revision. After
// the last writer joins, later Sessions can use the common learned revision.
func (d *selectedDispatch) pruneDisconnectedOriginsLocked(scope originScope) {
	if len(d.scoped[scope]) == 0 || d.scopeHasDestinationLocked(scope) {
		return
	}
	for key := range d.scoped[scope] {
		if !d.scopeHasOriginLocked(scope, key) {
			d.clearOriginSelectionLocked(scope, key)
		}
	}
}

func (d *selectedDispatch) queueOriginKeyLocked(scope originScope, key advertiseKey) {
	for _, destination := range d.destinations {
		if destination.owner != scope.owner {
			continue
		}
		if destination.peer != scope.peer {
			continue
		}
		d.queueSelectedKeyLocked(destination, key)
	}
}

func (d *selectedDispatch) queueSelectedKeyLocked(destination *selectedDestination, key advertiseKey) {
	if current := d.currentForLocked(destination, key); current != nil {
		if destination.acknowledged[key].settles(current.wire.Revision) {
			delete(destination.pending, key)
			return
		}
		destination.pending[key] = struct{}{}
		return
	}
	if destination.acknowledged[key].possible {
		destination.pending[key] = struct{}{}
		return
	}
	delete(destination.acknowledged, key)
	delete(destination.pending, key)
}

func (d *selectedDispatch) originScopesLocked(key advertiseKey) map[originScope]struct{} {
	var scopes map[originScope]struct{}
	for scope, keys := range d.scoped {
		if _, found := keys[key]; found {
			if scopes == nil {
				scopes = make(map[originScope]struct{})
			}
			scopes[scope] = struct{}{}
		}
	}
	for _, members := range d.origins[key] {
		for scope := range members {
			if scopes == nil {
				scopes = make(map[originScope]struct{})
			}
			scopes[scope] = struct{}{}
		}
	}
	return scopes
}

// originIntake is registered by the real RIB startup on the independent SDK
// mutation worker. It holds d.mu only for publication, never engine I/O or joins.
// A cancellation removes only its own issued generation and cancels its accepted
// sender calls. Completion requires their join and current output confirmation;
// a bounded failure reports unresolved obligations without clearing the frontier.
func (d *selectedDispatch) originIntake(ctx context.Context, input rpc.OriginIntakeInput) (*rpc.UpdateRouteOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	value, key, id, err := newOriginContribution(input)
	if err != nil {
		return nil, err
	}
	peer, err := netip.ParseAddr(input.Destination)
	if err != nil {
		return nil, err
	}
	scope := originScope{peer: peer, owner: input.PeerOwner}
	if d.ownAggregate != nil {
		value.localAggregate = d.ownAggregate(input.Producer, key)
	}
	d.mu.Lock()
	if d.fatal != nil {
		err := d.fatal
		d.mu.Unlock()
		return nil, err
	}
	if d.stopped {
		d.mu.Unlock()
		return nil, errors.New("origin provider has stopped; reconnect its deciding process")
	}
	if err := ctx.Err(); err != nil {
		d.mu.Unlock()
		return nil, err
	}
	old := d.originLocked(key, id, scope)
	if input.Operation == rpc.OriginIntakeWithdraw {
		writes, joinError := d.cancelOriginWritesLocked(scope, input.OriginReceipt)
		if old != nil {
			if old.input.OriginReceipt == input.OriginReceipt {
				err = d.removeOriginLocked(key, id, scope, input.OriginReceipt)
			}
		}
		d.signalLocked()
		d.mu.Unlock()
		if joinError != nil {
			return nil, errors.Join(err, joinError)
		}
		if err != nil {
			return nil, err
		}
		if err := d.joinOriginWrites(ctx, writes); err != nil {
			return nil, err
		}
		if err := d.originBarrier(ctx, scope, key); err != nil {
			return nil, err
		}
		return &rpc.UpdateRouteOutput{Withdrawn: 1}, nil
	}
	if old != nil {
		if old.input.OriginReceipt > input.OriginReceipt {
			d.mu.Unlock()
			return nil, errors.New("origin generation was superseded; use the current issued contribution")
		}
		if old.input.OriginReceipt == input.OriginReceipt {
			// This receipt names the same admission. Join its current work
			// without counting the original announcement again.
			d.mu.Unlock()
			if err := d.originBarrier(ctx, scope, key); err != nil {
				return nil, err
			}
			if err := d.originRefusal(scope, key, input.OriginReceipt, input.Destination); err != nil {
				return nil, err
			}
			return d.originResult(scope, key, id, input, false)
		}
		value.order = old.order
	} else {
		if d.admission == math.MaxUint64 {
			d.mu.Unlock()
			return nil, errors.New("origin admission order exhausted; restart the deciding process")
		}
		d.admission++
		value.order = d.admission
	}
	value.wire.order = value.order
	if d.origins[key] == nil {
		d.origins[key] = make(map[originIdentity]map[originScope]*originContribution)
	}
	if d.origins[key][id] == nil {
		d.origins[key][id] = make(map[originScope]*originContribution)
	}
	d.origins[key][id][scope] = value
	if err = d.reelectOriginLocked(scope, key, false); err != nil {
		d.mu.Unlock()
		return nil, err
	}
	if value.localAggregate {
		d.queueAggregateAheadLocked(scope, key)
	}
	d.signalLocked()
	d.mu.Unlock()
	err = d.originBarrier(ctx, scope, key)
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = d.originRefusal(scope, key, input.OriginReceipt, input.Destination)
	}
	if err != nil {
		d.mu.Lock()
		writes, joinError := d.cancelOriginWritesLocked(scope, input.OriginReceipt)
		cleanup := d.removeOriginLocked(key, id, scope, input.OriginReceipt)
		d.signalLocked()
		d.mu.Unlock()
		settlement, cancel := d.originCompensationContext(ctx)
		defer cancel()
		if joinError == nil {
			joinError = d.joinOriginWrites(settlement, writes)
		}
		if joinError != nil {
			return nil, errors.Join(err, cleanup, joinError)
		}
		joined := d.originBarrier(settlement, scope, key)
		return nil, errors.Join(err, cleanup, joined)
	}
	return d.originResult(scope, key, id, input, true)
}

// originRefusal answers the refusal of the admission receipt names, nil when the
// writer did not refuse it. Its caller then removes the admission, so the refused
// route wins no later election over a route the peer can be sent.
func (d *selectedDispatch) originRefusal(scope originScope, key advertiseKey, receipt uint64, peer string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	origin := d.originByReceiptLocked(scope, key, receipt)
	if origin == nil {
		return nil
	}
	if origin.delivery != originDeliveryRefused {
		return nil
	}
	var problem, why, fix textbuf.Buffer
	return opererr.New(
		problem.Str("The route was not sent to ").Str(peer).Str(", and any earlier version of it was withdrawn.").String(),
		why.Str("Ze cannot send it: ").Str(origin.refusal.String()).Byte('.').String(),
		fix.Str(fixShowBGPPeerPrefix).Str(peer).String())
}

// originDeliveryUnknownWarning tells the producer why its announcement counts no
// route although the peer may have received it.
func originDeliveryUnknownWarning(peer string) string {
	var tb textbuf.Buffer
	return tb.Str("the session to ").Str(peer).
		Str(" ended before the write of this route was confirmed, so the peer may or may not have received it; ").
		Str("Ze keeps the route and sends it when the session is established again; see the session with: ").
		Str(fixShowBGPPeerPrefix).Str(peer).String()
}

// originResult answers one settled admission: what became of the route, and how
// many routes this command announced. The count states what the writer did, so a
// session that ends after the write does not turn it back into zero.
func (d *selectedDispatch) originResult(scope originScope, key advertiseKey, id originIdentity, input rpc.OriginIntakeInput, newAdmission bool) (*rpc.UpdateRouteOutput, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	retained := d.originLocked(key, id, scope)
	if retained == nil {
		return nil, errors.New("origin was removed before completion; retry from its current producer state")
	}
	if retained.input.OriginReceipt != input.OriginReceipt {
		return nil, errors.New("origin was replaced before completion; use the current issued generation")
	}
	disposition := rpc.RouteAdmissionSuppressedSelection
	var count uint32
	var warnings []string
	selected := d.currentScopeLocked(scope, key)
	if selected != nil {
		if selected.wire.OriginReceipt == input.OriginReceipt {
			disposition = rpc.RouteAdmissionSelected
			settled, installed, suppressed := false, false, false
			for _, destination := range d.destinations {
				if destination.owner != scope.owner {
					continue
				}
				if destination.peer != scope.peer {
					continue
				}
				ack := destination.acknowledged[key]
				if !ack.settles(selected.wire.Revision) {
					continue
				}
				settled = true
				if ack.possible && !ack.heldBack {
					installed = true
				} else if !ack.possible {
					suppressed = true
				}
			}
			if !settled {
				// No live session answers for the route: the peer has none, or
				// its session ended after the write. What the writer answered
				// for this admission is still true of the command.
				switch retained.delivery {
				case originDeliveryWritten:
					installed = true
				case originDeliveryUnknown:
					warnings = []string{originDeliveryUnknownWarning(input.Destination)}
				case originDeliveryNone, originDeliveryRefused:
				}
			}
			if installed {
				if newAdmission {
					count = 1
				}
			} else if suppressed {
				disposition = rpc.RouteAdmissionSuppressedExport
			}
		}
	}
	return &rpc.UpdateRouteOutput{Announced: count, Warnings: warnings, Admissions: []rpc.RouteAdmission{{Family: input.Route.Family,
		KeyNLRI: slices.Clone(retained.input.Route.KeyNLRI), Destination: input.Destination, PeerOwner: input.PeerOwner,
		Generation: input.OriginReceipt, Outcome: rpc.RouteAdmissionRetained, Disposition: disposition}}}, nil
}

func (d *selectedDispatch) removeOriginLocked(key advertiseKey, id originIdentity, scope originScope, receipt uint64) error {
	current := d.originLocked(key, id, scope)
	if current == nil {
		return nil
	}
	if current.input.OriginReceipt != receipt {
		return nil
	}
	delete(d.origins[key][id], scope)
	if len(d.origins[key][id]) == 0 {
		delete(d.origins[key], id)
	}
	if len(d.origins[key]) == 0 {
		delete(d.origins, key)
	}
	return d.reelectOriginLocked(scope, key, false)
}

func (d *selectedDispatch) originBarrier(ctx context.Context, scope originScope, key advertiseKey) error {
	for {
		d.mu.Lock()
		if d.fatal != nil {
			err := d.fatal
			d.mu.Unlock()
			return err
		}
		if err := ctx.Err(); err != nil {
			d.mu.Unlock()
			return err
		}
		var unresolved []selectedUnsettled
		refused := false
		for id, destination := range d.destinations {
			if destination.owner != scope.owner {
				continue
			}
			if destination.peer != scope.peer {
				continue
			}
			if destination.sessionEnded() {
				continue // Its Session ended with its Adj-RIB-Out: nothing settles there any more.
			}
			waiting := false
			for i := range destination.inFlight {
				if destination.inFlight[i].key == key {
					waiting = true
					break
				}
			}
			inFlight := waiting
			current := d.currentForLocked(destination, key)
			if !waiting {
				if current != nil {
					waiting = !destination.acknowledged[key].settles(current.wire.Revision)
				} else {
					waiting = destination.acknowledged[key].possible
				}
			}
			if !waiting {
				continue
			}
			cause := destination.failure
			ack := destination.acknowledged[key]
			if !inFlight {
				if ack.failure != nil {
					failedCurrent := false
					if current != nil {
						failedCurrent = ack.failure.revision == scopedRevision(current.wire.Revision)
					}
					if current == nil {
						failedCurrent = ack.failure.kind == rpc.SelectedRouteAbsent
					}
					if failedCurrent {
						refused = true
						cause = ack.failure.cause
					}
				}
			}
			if cause == nil {
				cause = errors.New("origin selection is queued or in flight")
			}
			unresolved = append(unresolved, selectedUnsettled{id: id, cause: cause})
		}
		changed := d.changed
		d.mu.Unlock()
		if len(unresolved) == 0 {
			return nil
		}
		if refused {
			return selectedBarrierError(errors.New("origin current output was refused; reconciliation remains owed"), unresolved)
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return selectedBarrierError(ctx.Err(), unresolved)
		}
	}
}

// retireOriginOwner runs after the exact Session worker joined permanent DOWN.
// It owns no I/O and is safe under peerMu. Physical DOWN MUST NOT call it.
// No historical owner/key remains after its last current membership is removed.
func (d *selectedDispatch) retireOriginOwner(owner uint64) {
	if d == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for key, origins := range d.origins {
		for id, members := range origins {
			for scope := range members {
				if scope.owner != owner {
					continue
				}
				delete(members, scope)
			}
			if len(members) == 0 {
				delete(origins, id)
			}
		}
		if len(origins) == 0 {
			delete(d.origins, key)
		}
	}
	for scope := range d.scoped {
		if scope.owner == owner {
			delete(d.scoped, scope)
		}
	}
	d.retireAggregateUnsentLocked(owner)
	d.signalLocked()
}

// originWriteJoin holds one exact admitted sender call, never a replacement or
// route history. The existing destination worker owns and closes done only after
// its send/receipt call returns. Physical engine writes remain issuer-owned;
// an unsettled transport result keeps the acknowledgment uncertain until C2's
// final-write revocation join or a later current writer receipt resolves it.
type originWriteJoin struct {
	id   selectedDestinationID
	done <-chan struct{}
}

func (d *selectedDispatch) cancelOriginWritesLocked(scope originScope, receipt uint64) ([]originWriteJoin, error) {
	var writes []originWriteJoin
	for id, destination := range d.destinations {
		if destination.owner != scope.owner {
			continue
		}
		if destination.peer != scope.peer {
			continue
		}
		for i := range destination.inFlight {
			if destination.inFlight[i].route.OriginReceipt != receipt {
				continue
			}
			if destination.batchDone == nil {
				return writes, errors.New("origin accepted call has no completion receipt; restart its selecting process")
			}
			writes = append(writes, originWriteJoin{id: id, done: destination.batchDone})
			destination.cancelBatch()
			break
		}
	}
	return writes, nil
}

func (d *selectedDispatch) joinOriginWrites(ctx context.Context, writes []originWriteJoin) error {
	for i, write := range writes {
		select {
		case <-write.done:
		case <-ctx.Done():
			unresolved := make([]selectedUnsettled, 0, len(writes)-i)
			for _, pending := range writes[i:] {
				select {
				case <-pending.done:
					continue
				default:
				}
				unresolved = append(unresolved, selectedUnsettled{id: pending.id, cause: errors.New("accepted origin sender call did not join")})
			}
			if len(unresolved) == 0 {
				return nil
			}
			return selectedBarrierError(ctx.Err(), unresolved)
		}
	}
	return nil
}

// originCompensationContext is only for failed/canceled ANNOUNCE rollback.
// A still-live caller retains its deadline and cancellation. An already canceled
// announce gets a bounded cancellation-join budget under the component lifetime.
// WITHDRAW never uses this helper: B/C2's fresh cleanup context stays authoritative.
func (d *selectedDispatch) originCompensationContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Err() == nil {
		return context.WithTimeout(ctx, rpc.RequestCancelTimeout)
	}
	return context.WithTimeout(d.ctx, rpc.RequestCancelTimeout)
}
