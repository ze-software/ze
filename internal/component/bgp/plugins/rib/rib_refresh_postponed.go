// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh asked for before the End-of-RIB.
// Related: rib_selected_refresh.go -- queueSelectedRefresh, and answerRefresh, the whole answer to one refresh
// Related: aggregate_retry.go -- runAggregateRetries, the worker that answers later
// Related: rib_refresh_sent_order.go -- the wait between a BoRR and the read of the routes
// Related: rib_replay_tx.go -- the retire functions that end a session's state
package rib

import (
	"context"
	"errors"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	// postponedRefreshRetryDelay is the wait before the next BoRR when the last
	// attempt says that the answer is near.
	postponedRefreshRetryDelay = time.Second
	// postponedRefreshProbeDelay is how long the worker waits for the sent
	// End-of-RIB event before it asks the engine for a BoRR without one. An
	// End-of-RIB written by a raw packet publishes no sent event. The worker of an
	// ordinary destination waits as long after its BoRR (sentEventOwed).
	postponedRefreshProbeDelay = 10 * time.Second
)

// errRefreshEventsPending says that bgp-rib has not applied the sent event of the
// End-of-RIB, or in refreshStep that of the last UPDATE before the BoRR, so its copy of
// the Adj-RIB-Out can miss routes sent before it. The retry
// worker below and the worker of an ordinary destination (refreshStep) answer it after
// an accepted BoRR. errBoRRHeldForSentRoutes wraps it, and there no BoRR was asked for.
var errRefreshEventsPending = errors.New("the routes already sent on this session are not all recorded yet")

// postponedRefreshKey is one family of one destination session.
type postponedRefreshKey struct {
	destination replayDestSession
	family      family.Family
}

// postponedRefresh is one refresh a session is still owed. A family has one
// entry however often it was asked for. Only the retry worker answers it.
type postponedRefresh struct {
	target  replayDestination
	reason  ribevents.RefreshPostponement
	retryAt time.Time
	// offers is the refresh whose BoRR and other routes left, with the prefixes it
	// still owes. Nil when the whole answer is owed.
	offers *refreshOffers
	// opened is the BoRR of a refresh that left while a route sent before it was not
	// recorded (refreshUnread). The routes are read when their sent events are
	// applied, or at retryAt without an EoRR. Nil in every other refresh.
	opened *refreshTurn
	// ordinary says that the destination has a worker of its own, which answers. The
	// retry worker only asks it to (requestRefresh). Only an owed refresh sets it.
	ordinary bool
	// answering is set while the worker answers. A request that comes then sets
	// again, because it can follow a change the answer in progress left out.
	answering, again bool
	// borrAccepted records that the engine accepted a BoRR, so the End-of-RIB is
	// sent, while its sent event was not applied. The next attempt is the answer.
	borrAccepted bool
}

// restart makes the whole answer owed again, with a BoRR of its own. Caller MUST hold
// peerMu, and MUST NOT call it for an entry that the worker answers.
func (entry *postponedRefresh) restart() {
	entry.offers = nil
	entry.opened = nil
}

// restartSoon is restart for an entry that waits. The time of an opened one was that of
// its wait for a sent event, which no longer wakes it, so it gets the short one. Every
// other entry keeps its time. The obligations are those of restart.
func (entry *postponedRefresh) restartSoon(now time.Time) {
	if entry.opened != nil {
		entry.retryAt = now.Add(postponedRefreshRetryDelay)
	}
	entry.restart()
}

// routeRefreshEnhanced is the word of a negotiated event for RFC 7313
// (format.DecodedNegotiated.RouteRefresh).
const routeRefreshEnhanced = "enhanced"

// postponedRefreshes is guarded by RIBManager.peerMu. Every entry of each map
// goes with its session, except those of enhanced.
type postponedRefreshes struct {
	// early holds the families a session asked for before its UP event came
	// (keepEarlyRefresh). The UP event takes them (answerEarlyRefreshes).
	early map[postponedRefreshKey]struct{}
	kept  map[postponedRefreshKey]*postponedRefresh
	// owed holds the refreshes that ended without an EoRR because a sent event was
	// late (oweRefreshLocked). That event moves them to kept.
	owed map[postponedRefreshKey]owedRefresh
	// endOfRIB holds the families whose sent End-of-RIB event is applied. Sent
	// events are applied in order, so every route sent before it is recorded. A
	// family whose wait for that event ran out is here too (endSentEventWait).
	endOfRIB map[postponedRefreshKey]struct{}
	// applied holds the message ID of the last sent UPDATE whose event is applied
	// (noteSentApplied).
	applied map[replayDestSession]uint64
	// enhanced holds the owners whose last negotiated session has enhanced route
	// refresh (noteRouteRefresh). An entry outlives its session, and goes with the
	// next negotiation or with the owner.
	enhanced map[uint64]struct{}
	// brackets holds the BoRR and EoRR order of each family that was refreshed.
	brackets map[postponedRefreshKey]*refreshBracket
}

func postponedKey(target replayDestination, fam family.Family) postponedRefreshKey {
	return postponedRefreshKey{destination: replayDestSession{owner: target.owner, session: target.session}, family: fam}
}

// keepEarlyRefresh keeps a request that came before the UP event of its session,
// and answers whether it did. The engine delivers a ROUTE-REFRESH when it arrives,
// and the UP event only when the startup convergence hold lets the session send its
// first routes. A family is kept once however often it is asked for, and the engine
// passes on only the families the session negotiated. An owner has one session at a
// time, so a request drops what an earlier session of the owner asked for: a bus filter
// can keep every UP and DOWN from bgp-rib. So a peer cannot grow this beyond the
// families of one session.
// It answers false for an owner that is up: the session is that one, or it ended.
// Caller MUST NOT hold peerMu.
//
// RFC 2918 Section 4: "Otherwise, the BGP speaker shall re-advertise to that peer the Adj-RIB-Out of the <AFI, SAFI> carried in the message, based on its outbound route filtering policy."
func (r *RIBManager) keepEarlyRefresh(target replayDestination, fam family.Family) bool {
	if target.owner == 0 {
		return false
	}
	if target.session == 0 {
		return false
	}
	key := postponedKey(target, fam)
	r.peerMu.Lock()
	if r.peerUp[target.owner] {
		r.peerMu.Unlock()
		return false
	}
	_, asked := r.postponed.early[key]
	if !asked {
		for other := range r.postponed.early {
			if other.destination.owner != target.owner {
				continue
			}
			if other.destination.session != target.session {
				delete(r.postponed.early, other)
			}
		}
		if r.postponed.early == nil {
			r.postponed.early = make(map[postponedRefreshKey]struct{})
		}
		r.postponed.early[key] = struct{}{}
	}
	r.peerMu.Unlock()
	if !asked {
		logPostponedRefresh(target, fam, ribevents.RefreshPostponedForEndOfRIB)
	}
	return true
}

// takeEarlyRefreshes removes the families kept for session before its UP event,
// and answers them. Caller MUST NOT hold peerMu.
func (r *RIBManager) takeEarlyRefreshes(session replayDestSession) []family.Family {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	var asked []family.Family
	for key := range r.postponed.early {
		if key.destination != session {
			continue
		}
		asked = append(asked, key.family)
		delete(r.postponed.early, key)
	}
	return asked
}

// answerEarlyRefreshes queues the refreshes that the session of t asked for before
// this UP event, and sends nothing itself: the initial sync can wait for the handler
// of this event to return. The UP event decides who answers. The worker of an ordinary
// destination sends the first routes, then the refresh. For any other destination
// the refresh waits like one that came before the End-of-RIB. With `rib from disable`
// the reactor answers, and it had the request itself.
// Caller MUST NOT hold peerMu or aggregateMu.
func (r *RIBManager) answerEarlyRefreshes(t peerTransition) {
	target := replayDestination{peer: t.addr, owner: t.owner, session: t.destinationSession}
	for _, fam := range r.takeEarlyRefreshes(replayDestSession{owner: target.owner, session: target.session}) {
		if t.ribFromDisable {
			continue
		}
		if t.ordinaryDestination {
			r.queueSelectedRefresh(target.peer.String(), target.owner, target.session, true, fam)
			continue
		}
		entry := &postponedRefresh{target: target, reason: ribevents.RefreshPostponedForEndOfRIB}
		if r.keepPostponedRefresh(postponedKey(target, fam), entry) {
			r.wakePostponedRefreshes()
		}
	}
}

// joinPostponedRefresh adds this request to a refresh the session is already
// owed for fam, and answers why that one is kept. It answers false when none is:
// the caller then asks for the BoRR itself. A refresh that offered routes already
// starts again with a new BoRR, on the worker. One whose BoRR left and whose routes
// are not read yet answers this request too. Caller MUST NOT hold peerMu or
// aggregateMu.
func (r *RIBManager) joinPostponedRefresh(target replayDestination, fam family.Family) (ribevents.RefreshPostponement, bool) {
	r.peerMu.Lock()
	entry := r.postponed.kept[postponedKey(target, fam)]
	if entry == nil {
		r.peerMu.Unlock()
		return ribevents.RefreshPostponementUnspecified, false
	}
	why := entry.reason
	restarted := !entry.answering && entry.offers != nil
	if restarted {
		entry.restart()
		entry.retryAt = r.deferClock().Now()
	}
	if entry.answering {
		entry.again = true
	}
	r.peerMu.Unlock()
	if restarted {
		r.wakePostponedRefreshes()
	}
	return why, true
}

// restartPostponedRefresh makes a refresh kept under key start again as a whole:
// another BoRR of the family left. Caller MUST NOT hold peerMu.
func (r *RIBManager) restartPostponedRefresh(key postponedRefreshKey) {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	entry := r.postponed.kept[key]
	if entry == nil {
		return
	}
	if entry.answering {
		entry.again = true
		return
	}
	if entry.opened == nil && entry.offers == nil {
		return // Nothing of it left, so it sends the whole answer already.
	}
	entry.restartSoon(r.deferClock().Now())
	entry.reason = ribevents.RefreshPostponedForOwnerExcluded
}

// postponeUnfinished keeps the refresh of fam that ended with err for target's
// session when err says that it can be answered later, and answers why. It
// answers false for every other err, nil included. A session that ended meanwhile
// is owed nothing. Caller MUST NOT hold peerMu or aggregateMu.
//
// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
func (r *RIBManager) postponeUnfinished(target replayDestination, fam family.Family, err error) (ribevents.RefreshPostponement, bool) {
	entry := &postponedRefresh{target: target}
	kept, sent := errors.AsType[*refreshKept](err)
	unread, opened := errors.AsType[*refreshUnread](err)
	switch {
	case opened:
		entry.reason, entry.opened, entry.borrAccepted = ribevents.RefreshPostponedForSentRoutes, &unread.turn, true
	case sent:
		entry.reason, entry.offers, entry.borrAccepted = ribevents.RefreshPostponedForPrefixes, kept.offers, true
	case errors.Is(err, rpc.ErrEndOfRIBNotSent):
		entry.reason = ribevents.RefreshPostponedForEndOfRIB
	case errors.Is(err, errRefreshBracketTaken):
		entry.reason = ribevents.RefreshPostponedForOwnerExcluded
	case errors.Is(err, errRefreshMarkedAgain):
		entry.reason = ribevents.RefreshPostponedForUnansweredBoRR
	default:
		return ribevents.RefreshPostponementUnspecified, false
	}
	why := entry.reason
	if !r.keepPostponedRefresh(postponedKey(target, fam), entry) {
		return why, true
	}
	logPostponedRefresh(target, fam, why)
	r.wakePostponedRefreshes()
	return why, true
}

// wakePostponedRefreshes makes the worker look at the kept refreshes again.
// Caller MUST NOT hold peerMu or aggregateMu: aggregateMu comes before peerMu.
func (r *RIBManager) wakePostponedRefreshes() {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	r.wakeAggregateRetriesLocked()
}

// keepPostponedRefresh stores entry under key and sets when it is due. It answers
// false when the family is kept already, or when the session ended and is owed
// nothing. The End-of-RIB event can be applied between the engine's refusal and
// this call, and then the entry is due at once: no later event wakes it.
func (r *RIBManager) keepPostponedRefresh(key postponedRefreshKey, entry *postponedRefresh) bool {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	if !r.peerUp[key.destination.owner] {
		return false
	}
	meta := r.peerMeta[key.destination.owner]
	if meta == nil {
		return false
	}
	if meta.refreshSession != key.destination.session {
		return false
	}
	if earlier := r.postponed.kept[key]; earlier != nil {
		// Two refreshes of the family ran side by side. The earlier entry's BoRR
		// can be the older one, so the family starts again as a whole.
		// The worker reads the offers of an entry it answers without peerMu.
		if earlier.answering {
			earlier.again = true
			return false
		}
		earlier.restartSoon(r.deferClock().Now())
		return false
	}
	entry.retryAt = r.deferClock().Now()
	switch entry.reason {
	case ribevents.RefreshPostponedForPrefixes, ribevents.RefreshPostponedForOwnerExcluded,
		ribevents.RefreshPostponedForUnansweredBoRR:
		entry.retryAt = entry.retryAt.Add(postponedRefreshRetryDelay)
	case ribevents.RefreshPostponedForEndOfRIB, ribevents.RefreshPostponedForSentRoutes:
		if entry.opened != nil {
			entry.retryAt = r.unreadDueLocked(key.destination, *entry.opened, entry.retryAt)
			break
		}
		if _, applied := r.postponed.endOfRIB[key]; !applied {
			entry.retryAt = entry.retryAt.Add(postponedRefreshProbeDelay)
		}
	case ribevents.RefreshPostponementUnspecified:
		panic("BUG: a refresh is kept for no recorded reason")
	default:
		panic("BUG: a refresh is kept for an unknown reason")
	}
	if r.postponed.kept == nil {
		r.postponed.kept = make(map[postponedRefreshKey]*postponedRefresh)
	}
	r.postponed.kept[key] = entry
	return true
}

// noteEndOfRIBApplied records that the sent End-of-RIB of update, written on
// session, reached the event loop, and wakes the refresh kept for its family. Any
// other UPDATE is ignored. Caller MUST NOT hold peerMu or aggregateMu.
func (r *RIBManager) noteEndOfRIBApplied(owner, session uint64, update *wireu.WireUpdate) {
	if update == nil {
		return
	}
	fam, marker := update.IsEOR()
	if !marker {
		return
	}
	key := postponedRefreshKey{destination: replayDestSession{owner: owner, session: session}, family: fam}
	if r.markEndOfRIBApplied(key) {
		r.wakePostponedRefreshes()
	}
}

// markEndOfRIBApplied records key and answers whether a kept refresh became due.
// The event names the session it was written on. One of a session that is not the
// current one is ignored: its state is gone, and it says nothing of a successor.
func (r *RIBManager) markEndOfRIBApplied(key postponedRefreshKey) (due bool) {
	if key.destination.session == 0 {
		return false
	}
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	meta := r.peerMeta[key.destination.owner]
	if meta == nil {
		return false
	}
	if meta.refreshSession != key.destination.session {
		return false
	}
	if r.postponed.endOfRIB == nil {
		r.postponed.endOfRIB = make(map[postponedRefreshKey]struct{})
	}
	r.postponed.endOfRIB[key] = struct{}{}
	entry := r.postponed.kept[key]
	if entry == nil {
		return false
	}
	entry.retryAt = r.deferClock().Now()
	return true
}

// noteEndOfRIBBody is noteEndOfRIBApplied for the UPDATE body a JSON event
// carries. An End-of-RIB body has 4, 10 or 11 octets, so no other is parsed.
func (r *RIBManager) noteEndOfRIBBody(owner, session uint64, body []byte) {
	switch len(body) {
	case 4, 10, 11:
		r.noteEndOfRIBApplied(owner, session, wireu.NewWireUpdate(body, 0))
	}
}

// endOfRIBApplied reports whether every route sent to target before the
// End-of-RIB of fam is recorded. Caller MUST NOT hold peerMu.
func (r *RIBManager) endOfRIBApplied(target replayDestination, fam family.Family) bool {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	_, applied := r.postponed.endOfRIB[postponedKey(target, fam)]
	return applied
}

// noteRouteRefresh records what a negotiated event says of route refresh. The engine
// delivers it before the UP event of the session. Caller MUST NOT hold peerMu.
func (r *RIBManager) noteRouteRefresh(owner uint64, negotiated string) {
	if owner == 0 {
		return
	}
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	if negotiated != routeRefreshEnhanced {
		delete(r.postponed.enhanced, owner)
		return
	}
	if r.postponed.enhanced == nil {
		r.postponed.enhanced = make(map[uint64]struct{})
	}
	r.postponed.enhanced[owner] = struct{}{}
}

// awaitsSentEvent answers whether a refresh of fam on target's session has to wait for
// the sent event of the End-of-RIB. Until that event is applied, the Adj-RIB-Out can
// miss routes that the reactor sent before it, and the peer would remove them at the
// EoRR.
//
// It is false where the answer loses nothing or the event cannot come: a peer
// without enhanced route refresh gets no EoRR, and a session that ran before the RIB
// joined it can have had its End-of-RIB before. A peer whose negotiated event a bus
// filter kept from bgp-rib counts as one without. A session that ended waits for nothing:
// the request for its BoRR then says that it ended. Caller MUST NOT hold peerMu.
func (r *RIBManager) awaitsSentEvent(target replayDestination, fam family.Family) bool {
	if target.session == 0 {
		return false
	}
	r.peerMu.RLock()
	_, enhanced := r.postponed.enhanced[target.owner]
	meta := r.peerMeta[target.owner]
	attached := meta != nil && meta.attachedObserver
	held := r.replayDestinationHeldLocked(target)
	r.peerMu.RUnlock()
	if !held {
		return false
	}
	if !enhanced {
		return false
	}
	if attached {
		return false
	}
	return !r.endOfRIBApplied(target, fam)
}

// postponeForSentEvent keeps a refresh of fam that target's session asked for while
// awaitsSentEvent holds, and answers whether it does. The reason of a kept one is
// ribevents.RefreshPostponedForSentRoutes. Caller MUST NOT hold peerMu or aggregateMu.
func (r *RIBManager) postponeForSentEvent(target replayDestination, fam family.Family) bool {
	if !r.awaitsSentEvent(target, fam) {
		return false
	}
	entry := &postponedRefresh{target: target, reason: ribevents.RefreshPostponedForSentRoutes}
	if r.keepPostponedRefresh(postponedKey(target, fam), entry) {
		logPostponedRefresh(target, fam, ribevents.RefreshPostponedForSentRoutes)
		r.wakePostponedRefreshes()
	}
	return true
}

// endSentEventWait counts the End-of-RIB of fam as applied once the wait for its sent
// event ran out. No later refresh of the session waits for that event again.
// Caller MUST NOT hold peerMu.
func (r *RIBManager) endSentEventWait(target replayDestination, fam family.Family) {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	if !r.replayDestinationHeldLocked(target) {
		return // The session ended, and its marks with it.
	}
	if r.postponed.endOfRIB == nil {
		r.postponed.endOfRIB = make(map[postponedRefreshKey]struct{})
	}
	r.postponed.endOfRIB[postponedKey(target, fam)] = struct{}{}
}

// dropPostponedRefreshesLocked forgets every kept and owed refresh and End-of-RIB of the
// destinations ended accepts. Caller MUST hold peerMu.
func (r *RIBManager) dropPostponedRefreshesLocked(ended func(replayDestSession) bool) {
	for key := range r.postponed.early {
		if ended(key.destination) {
			delete(r.postponed.early, key)
		}
	}
	for key := range r.postponed.kept {
		if ended(key.destination) {
			delete(r.postponed.kept, key)
		}
	}
	for key := range r.postponed.owed {
		if ended(key.destination) {
			delete(r.postponed.owed, key)
		}
	}
	for key := range r.postponed.endOfRIB {
		if ended(key.destination) {
			delete(r.postponed.endOfRIB, key)
		}
	}
	for destination := range r.postponed.applied {
		if ended(destination) {
			delete(r.postponed.applied, destination)
		}
	}
	for key := range r.postponed.brackets {
		if ended(key.destination) {
			delete(r.postponed.brackets, key)
		}
	}
}

// duePostponedRefreshes takes the kept refreshes due at now, and answers when
// the next one is, the zero time when none waits. Each one taken MUST be given
// to settlePostponedRefresh.
func (r *RIBManager) duePostponedRefreshes(now time.Time) (due map[postponedRefreshKey]*postponedRefresh, next time.Time) {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	for key, entry := range r.postponed.kept {
		if entry.retryAt.After(now) {
			next = earlierRetry(next, entry.retryAt)
			continue
		}
		if due == nil {
			due = make(map[postponedRefreshKey]*postponedRefresh)
		}
		entry.answering = true
		due[key] = entry
	}
	return due, next
}

// earlierRetry is the earlier of two retry times. The zero time is no retry.
func earlierRetry(a, b time.Time) time.Time {
	if a.IsZero() {
		return b
	}
	if b.IsZero() {
		return a
	}
	if b.Before(a) {
		return b
	}
	return a
}

// retryPostponedRefreshes answers the refreshes that are due, and answers when
// the next one is, the zero time when none waits. It runs on the worker of
// runAggregateRetries. Caller MUST NOT hold peerMu or aggregateMu.
func (r *RIBManager) retryPostponedRefreshes(ctx context.Context) time.Time {
	for {
		due, next := r.duePostponedRefreshes(r.deferClock().Now())
		if len(due) == 0 {
			return next
		}
		for key, entry := range due {
			if ctx.Err() != nil {
				return time.Time{} // The plugin is stopping, and its kept refreshes with it.
			}
			r.settlePostponedRefresh(key, entry, r.attemptPostponedRefresh(ctx, key.family, entry))
		}
	}
}

// attemptPostponedRefresh sends the whole answer once the sent event of the
// End-of-RIB is applied. The worker runs beside the event loop, so before that
// the RIB can still miss a route sent ahead of the End-of-RIB, and the peer would
// remove that route at the EoRR.
//
// Without the event it only asks for a BoRR. A refusal means that the End-of-RIB
// is not sent. An acceptance is errRefreshEventsPending: no route follows this
// BoRR, and the next attempt starts again with a new one, event or not.
//
// RFC 7313 Section 4: "A BGP speaker can receive a BoRR message from a peer at any time, either as a result of a peer responding to a ROUTE-REFRESH message, or as a result of a peer unilaterally initiating a route refresh."
//
// A refresh whose BoRR and other routes left goes on between the same markers. So does
// one whose BoRR left and whose routes were not read, and answerOpened decides whether
// an EoRR can follow them. One of an ordinary destination goes to the worker of that
// destination. That request fails only when the session or the dispatcher ended, and
// nothing is owed then.
func (r *RIBManager) attemptPostponedRefresh(ctx context.Context, fam family.Family, entry *postponedRefresh) error {
	if entry.ordinary {
		return r.selectedDispatch.requestRefresh(entry.target.peer, entry.target.owner, entry.target.session, fam)
	}
	if entry.offers != nil {
		return r.resumeRefresh(ctx, entry.target, fam, entry.offers)
	}
	if entry.opened != nil {
		return r.answerOpened(ctx, entry.target, fam, *entry.opened)
	}
	if entry.borrAccepted {
		r.endSentEventWait(entry.target, fam)
		return r.answerRefresh(ctx, entry.target, fam)
	}
	if r.endOfRIBApplied(entry.target, fam) {
		return r.answerRefresh(ctx, entry.target, fam)
	}
	if _, err := r.beginRefresh(entry.target, fam); err != nil {
		return err
	}
	return errRefreshEventsPending
}

// settlePostponedRefresh sets when entry is due next when err says that the
// refresh could not start or still owes prefixes, and drops it otherwise: it was
// answered, or answerRefresh reported why it stopped. One that stopped because a sent
// event is missing stays owed (oweRefreshLocked). A session that ended took the entry
// with it.
//
// A new reason is logged, because the line of the first one names another wait.
func (r *RIBManager) settlePostponedRefresh(key postponedRefreshKey, entry *postponedRefresh, err error) {
	r.peerMu.Lock()
	before := entry.reason
	r.settlePostponedRefreshLocked(key, entry, err)
	why := entry.reason
	r.peerMu.Unlock()
	if why != before {
		logPostponedRefresh(entry.target, key.family, why)
	}
}

func logPostponedRefresh(target replayDestination, fam family.Family, why ribevents.RefreshPostponement) {
	reason, answeredWhen := why.Texts()
	logger().Info("route refresh postponed", "peer", target.peer, "session", target.session,
		"family", fam, "reason", reason, "answered-when", answeredWhen)
}

// settlePostponedRefreshLocked is settlePostponedRefresh without the log. It leaves
// the reason of an entry that it drops. Caller MUST hold peerMu.
func (r *RIBManager) settlePostponedRefreshLocked(key postponedRefreshKey, entry *postponedRefresh, err error) {
	now := r.deferClock().Now()
	if r.postponed.kept[key] != entry {
		return
	}
	entry.answering = false
	again := entry.again
	entry.again = false
	if errors.Is(err, rpc.ErrEndOfRIBNotSent) {
		entry.reason = ribevents.RefreshPostponedForEndOfRIB
		entry.retryAt = now.Add(postponedRefreshProbeDelay)
		// The event is published before the engine counts the End-of-RIB as
		// written, so a refusal beside an applied event lasts a moment.
		if _, applied := r.postponed.endOfRIB[key]; applied {
			entry.retryAt = now.Add(postponedRefreshRetryDelay)
		}
		return
	}
	if errors.Is(err, errRefreshEventsPending) {
		entry.borrAccepted = true
		entry.retryAt = now.Add(postponedRefreshRetryDelay)
		return
	}
	attempted := entry.opened
	entry.restart()
	// Before again: the family stays held until the other command ends, so an
	// entry due at once would be tried without a pause.
	if errors.Is(err, errRefreshBracketTaken) {
		entry.reason = ribevents.RefreshPostponedForOwnerExcluded
		entry.retryAt = now.Add(postponedRefreshRetryDelay)
		return
	}
	if errors.Is(err, errRefreshMarkedAgain) {
		entry.reason = ribevents.RefreshPostponedForUnansweredBoRR
		entry.retryAt = now.Add(postponedRefreshRetryDelay)
		return
	}
	if again {
		entry.retryAt = now
		return
	}
	if unread, opened := errors.AsType[*refreshUnread](err); opened {
		entry.opened, entry.borrAccepted = &unread.turn, true
		entry.reason = ribevents.RefreshPostponedForSentRoutes
		entry.retryAt = r.unreadDueLocked(key.destination, unread.turn, now)
		return
	}
	if kept, owed := errors.AsType[*refreshKept](err); owed {
		entry.offers, entry.borrAccepted = kept.offers, true
		entry.reason = ribevents.RefreshPostponedForPrefixes
		entry.retryAt = now.Add(postponedRefreshRetryDelay)
		return
	}
	delete(r.postponed.kept, key)
	if attempted == nil {
		return
	}
	if !errors.Is(err, errSentRoutesUnrecorded) {
		return
	}
	meta := r.peerMeta[key.destination.owner]
	if meta == nil {
		return
	}
	if meta.attachedObserver {
		return // The RIB joined the session while it ran.
	}
	// The worker looks for due refreshes again after this one, so it needs no wake.
	r.oweRefreshLocked(key.family, owedRefresh{target: entry.target, lastUpdate: attempted.lastUpdate})
}

// reportsForwardRefusal reports whether err, the engine's answer to input, is a
// failure to raise. A BoRR refused before the End-of-RIB is not: its caller
// keeps the refresh and answers it later, or reports the refusal itself.
func reportsForwardRefusal(input rpc.UpdateRouteInput, err error) bool {
	if input.PeerMarker == "" {
		return true
	}
	return !errors.Is(err, rpc.ErrEndOfRIBNotSent)
}
