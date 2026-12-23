// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: peer_initial_sync.go -- the two opQueue drains that send through sendQueuedUnit
// Related: origin_refused.go -- the withdrawal of a refused route, and the command rail's own settlement
// Related: origin_direct.go -- the routes each participant announced, and their replay
// Related: reactor_api_batch.go -- the hand-back of a displaced RIB route

package reactor

import (
	"context"
	"slices"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

// sendQueuedUnit sends unit, the opQueue entries at start that leave as one
// UPDATE, on session. Routes the peer cannot be sent are withdrawn and what they
// displaced is given back (settleQueuedRefusal). The answer is the send's own.
// MUST be called without p.mu and without writeMu held.
func (p *Peer) sendQueuedUnit(session *Session, fam family.Family, start int, unit queuedAnnounceUnit, maxSize int, addPath bool, replay bgptypes.ReplayKind, owner *fwdItem) error {
	newest := currentMsgID()
	var withheld withheldRoutes
	owner.settlesOwnNextHop, owner.withheld = true, &withheld
	owner.ownNextHop, owner.denied = false, false
	resent := owner.slots.bounded // Only the offer of a recorded version names a limit (offerBehind).
	if owner.directOrigin {
		p.clearQueuedMarks(fam, p.queuedUnitRoutes(start, unit.entries))
	}
	err := session.sendUpdateOwnedWithSplit(context.Background(), unit.update, maxSize, addPath, replay, owner, (*Session).writeUpdate)
	if owner.directOrigin {
		p.replaceRetired(session, fam, start, unit.entries, newest)
	}
	if err == nil && len(withheld.keys) == 0 {
		return nil
	}
	if err != nil && !isRouteScopedSendError(err) {
		return err
	}
	entries := bgptypes.NLRIBatch{Family: fam, NLRIs: p.queuedUnitRoutes(start, unit.entries)}
	denied, unanswered := withheld.routes(p, &entries, withheldDenied), withheld.routes(p, &entries, withheldUnanswered)
	if resent {
		// The peer can hold the version that was withheld first, so the next one is owed.
		denied, unanswered = append(denied, unanswered...), nil
	}
	p.markQueued(fam, unanswered, owner)
	p.settleQueuedTaken(session, fam, withheld.routes(p, &entries, withheldTaken), owner)
	if len(denied) > 0 {
		p.settleQueuedRoutes(session, fam, denied, owner, newest, true)
	}
	routes := withheld.routes(p, &entries, withheldNextHop)
	if err != nil {
		routes = unit.refused
		if routes == nil {
			routes = withheld.refused(p, &entries)
		}
	}
	if len(routes) > 0 {
		p.settleQueuedRefusal(session, fam, routes, owner, newest)
	}
	return err
}

// retireQueuedVersions retires every queued announcement of identity that carries a route
// of owner, so that no drain writes it. opQueueMax bounds the scan, which runs only when
// the queue is too full to take what follows the announcement. An announcement that a
// drain is writing is beyond reach, and replaceRetired settles it. MUST be called without
// p.mu held.
func (p *Peer) retireQueuedVersions(owner plugin.SelectedOwner, identity *originIdentity) {
	key := directKeyFor(p, identity)
	p.mu.Lock()
	defer p.mu.Unlock()
	for i := range p.opQueue {
		op := &p.opQueue[i]
		if op.Type != PeerOpAnnounce {
			continue
		}
		if !op.Participant.SameIncarnation(owner) {
			continue
		}
		item := op.Route.NLRI()
		queued, err := newOriginIdentity(item.Family(), originNativeBytes(item), item.PathID(), nlri.HasPathID(item))
		if err != nil {
			continue // Such a route is never recorded.
		}
		if directKeyFor(p, queued) == key {
			op.Retired = true
		}
	}
}

// replaceRetired settles the opQueue entries at start that a participant took back while a
// drain wrote them (retireQueuedVersions). What the drain wrote after newest is replaced
// or withdrawn here, because the participant's end read the slot before that write. MUST
// be called after the write, without p.mu and without writeMu held.
func (p *Peer) replaceRetired(session *Session, fam family.Family, start, entries int, newest uint64) {
	type takenBack struct {
		item  nlri.NLRI
		owner plugin.SelectedOwner
	}
	var routes []takenBack
	p.mu.Lock()
	for i := start; i < start+entries && i < len(p.opQueue); i++ {
		op := &p.opQueue[i]
		if op.Retired && op.Participant.Done() != nil {
			routes = append(routes, takenBack{item: op.Route.NLRI(), owner: op.Participant})
		}
	}
	p.mu.Unlock()
	for _, route := range routes {
		held, revision := p.heldSlot(session, fam, route.item)
		if revision <= newest {
			continue // The drain did not write it.
		}
		if held.replacedParticipant() {
			continue
		}
		adapter := &reactorAPIAdapter{r: p.reactor}
		if err := adapter.endPastQueue(context.Background(), p, route.owner, fam, route.item); err != nil {
			routesLogger().Warn("a route that its program had taken back was not replaced after the queue drain wrote it",
				"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "nlri", route.item.String(), "error", err)
		}
	}
}

// markQueued marks the recorded versions of routes, which a drain did not send and
// for which nothing is owed: a filter did not answer, so the peer keeps what it holds,
// or another owner has taken the slot.
func (p *Peer) markQueued(fam family.Family, routes []nlri.NLRI, owner *fwdItem) {
	if !owner.directOrigin {
		return
	}
	if p.reactor == nil {
		return
	}
	for _, item := range routes {
		// refuse-by-default: guards sendQueuedUnit -- a route with no identity is never recorded, so it has no mark
		if identity, err := newOriginIdentity(fam, originNativeBytes(item), item.PathID(), nlri.HasPathID(item)); err == nil {
			p.reactor.directOrigins.passOver(p, identity, item, true)
		}
	}
}

// queuedUnitRoutes returns the routes of the opQueue entries at start that no
// withdrawal retired.
func (p *Peer) queuedUnitRoutes(start, entries int) []nlri.NLRI {
	p.mu.Lock()
	defer p.mu.Unlock()
	routes := make([]nlri.NLRI, 0, entries)
	for i := start; i < start+entries && i < len(p.opQueue); i++ {
		if !p.opQueue[i].Retired {
			routes = append(routes, p.opQueue[i].Route.NLRI())
		}
	}
	return routes
}

// settleQueuedRefusal settles routes, the ones of a queued command a drain could
// not send, as the direct rail settles a refused command. The refused version
// leaves the record of its participant. A route another participant still
// announces is queued again behind this one. The others go to
// settleWithheldRoutes. newest is the last message ID allocated before the send
// began.
func (p *Peer) settleQueuedRefusal(session *Session, fam family.Family, routes []nlri.NLRI, owner *fwdItem, newest uint64) {
	p.settleQueuedRoutes(session, fam, routes, owner, newest, false)
}

// settleQueuedRoutes is settleQueuedRefusal, and with denied it settles routes that
// export policy denied, whose version stays in the record of its participant and is
// marked. So does a refused version that was recorded before and offered again, as in
// a refresh. A slot that another kind of origin has taken since is left alone.
//
// The route of an operator is never recorded, and the participants' versions stand
// behind it as behind one another: the newest that the peer may have takes its place.
// Where that version is withheld in its turn, the slot can still hold the older route of
// the operator (slotLimit.lost), which is then settled as the operator's.
func (p *Peer) settleQueuedRoutes(session *Session, fam family.Family, routes []nlri.NLRI, owner *fwdItem, newest uint64, denied bool) {
	ctx := context.Background()
	own := queuedSlotKind(owner)
	if p.reactor != nil && !own.configured() { // A configured route stands behind every participant's.
		adapter := &reactorAPIAdapter{r: p.reactor}
		slots := owner.slots
		resent := slots.bounded
		if !resent {
			slots = slotLimit{bounded: true, newest: newest, lost: own}
		}
		owed := make([]nlri.NLRI, 0, len(routes))
		var older []nlri.NLRI // Those whose slot holds a route of the origin that was lost first.
		defer func() {
			if len(older) == 0 {
				return
			}
			lost := *owner
			lost.slotOrigin = slots.lost
			p.settleWithheldRoutes(ctx, session, fam, older, &lost, slots.newest)
		}()
		for _, item := range routes {
			identity, err := newOriginIdentity(fam, originNativeBytes(item), item.PathID(), nlri.HasPathID(item))
			if err != nil {
				owed = append(owed, item) // Such a route is never recorded.
				continue
			}
			seq, recorded := ^uint64(0), true // Of a version that was never recorded (directOriginTable.behind).
			if owner.directOrigin {
				seq, recorded = p.reactor.directOrigins.passOver(p, identity, item, denied || resent)
			}
			held, revision := p.heldSlot(session, fam, item)
			if revision > newest {
				continue // Another route was sent since, and stands.
			}
			if !owner.directOrigin && (revision == 0 || held != own) {
				owed = append(owed, item) // The peer holds none of this origin to replace.
				continue
			}
			lostFirst := resent && revision != 0 && revision <= slots.newest &&
				slots.lost != originSlotOther && slots.lost != own && held == slots.lost
			if !lostFirst && !held.givesWayTo(own, revision) {
				continue
			}
			if !recorded { // Its participant has replaced or withdrawn it since.
				if lostFirst {
					older = append(older, item)
				} else {
					owed = append(owed, item)
				}
				continue
			}
			// This ends: the next version is queued behind this route, and when it is
			// withheld too, the one after it is older again. It keeps the limit of this
			// route's slot, which another owner can have filled while the queue waited.
			settled, err := adapter.offerBehind(ctx, p, identity, seq, slots)
			if err != nil {
				routesLogger().Warn("the route of another participant was not sent again after a queued route was refused",
					"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "nlri", item.String(), "error", err)
			}
			if settled {
				continue
			}
			if lostFirst {
				older = append(older, item)
			} else {
				owed = append(owed, item)
			}
		}
		routes = owed
	}
	p.settleWithheldRoutes(ctx, session, fam, routes, owner, newest)
}

// queuedSlotKind returns the kind of origin under which a route of owner is recorded in
// its slot, whether owner announced it or withdraws it.
func queuedSlotKind(owner *fwdItem) originSlotKind {
	return itemOriginSlot(&fwdItem{
		originated: true, configStatic: owner.configStatic, slotOrigin: owner.slotOrigin,
		legacyOriginFallback: owner.legacyOriginFallback, directOrigin: owner.directOrigin,
	})
}

// settleWithheldRoutes withdraws routes of fam, which owner's origin could not
// send again outside the command rail: from a queue drain, or in a refresh or a
// session-up replay of its record. It leaves alone a slot that another kind of
// origin holds, and one recorded after newest. What the origin had displaced is
// given back first: the RIB's route, then the configured one.
//
// The RIB is asked with a bound, because a drain holds the peer's initial sync.
// Past it the route is withdrawn. MUST be called without p.mu, p.staticMu,
// writeMu or the adjOut lock held.
func (p *Peer) settleWithheldRoutes(ctx context.Context, session *Session, fam family.Family, routes []nlri.NLRI, owner *fwdItem, newest uint64) {
	kind := queuedSlotKind(owner)
	owed := make([]nlri.NLRI, 0, len(routes))
	var bare []nlri.NLRI // Those the RIB is not asked for, or did not send.
	for _, item := range routes {
		held, revision := p.heldSlot(session, fam, item)
		switch {
		case revision == 0:
			// The configured route can have been refused when the slot was emptied.
			bare = append(bare, item)
		case revision > newest:
		case held != kind:
		default:
			owed = append(owed, item)
		}
	}
	unchanged := slotLimit{bounded: true, newest: newest}
	if len(owed) > 0 {
		immediate, handBacks, _ := partitionDirectWithdrawals(p, session, fam, owed, unchanged)
		bare = append(bare, immediate...)
		if len(handBacks) > 0 {
			bare = append(bare, p.handBackWithheld(ctx, session, fam, handBacks)...)
		}
	}
	if len(bare) == 0 {
		return
	}
	// Each slot is read again, whatever restoreConfigured answers: it also leaves out
	// a route that a later send of the static set will replace, and until then the
	// peer would keep the withheld one. Policy can deny most of a full table that the
	// peer never held, so a route whose slot is empty costs no withdrawal.
	p.restoreConfiguredWhere(bare, unchanged)
	rest := slices.DeleteFunc(bare, func(item nlri.NLRI) bool {
		held, revision := p.heldSlot(session, fam, item)
		if revision == 0 {
			return true
		}
		return held != kind || revision > newest
	})
	if len(rest) == 0 {
		return
	}
	p.withdrawRefusedRoutes(ctx, session, fam, rest, owner)
}

// handBackWithheld is handBackDisplacedPrefixes within readvertiseBarrierBudget.
func (p *Peer) handBackWithheld(ctx context.Context, session *Session, fam family.Family, handBacks []directWithdrawHandBack) []nlri.NLRI {
	bounded, cancel := context.WithTimeout(ctx, readvertiseBarrierBudget)
	defer cancel()
	adapter := &reactorAPIAdapter{r: p.reactor}
	unreplaced := adapter.handBackDisplacedPrefixes(bounded, p, session, fam, handBacks)
	if len(unreplaced) > 0 && bounded.Err() != nil {
		routesLogger().Warn("the RIB did not send its routes in time after a refused route had displaced them, so they are withdrawn",
			"code", codeDoctorBGPRouteNotSent, "peer", p.addrString, "family", fam.String(), "routes", len(unreplaced), "error", bounded.Err())
	}
	return unreplaced
}
