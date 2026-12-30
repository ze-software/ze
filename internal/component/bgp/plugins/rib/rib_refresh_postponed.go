// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh asked for before the End-of-RIB.
// Related: rib_selected_refresh.go -- answerRefresh, the whole answer to one refresh
// Related: aggregate_retry.go -- runAggregateRetries, the worker that answers later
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
	// End-of-RIB written by a raw packet publishes no sent event.
	postponedRefreshProbeDelay = 10 * time.Second
)

// errRefreshEventsPending says that the engine accepted the BoRR of a postponed
// refresh, and that bgp-rib has not applied the sent event of the End-of-RIB, so
// its copy of the Adj-RIB-Out can miss routes sent before it.
var errRefreshEventsPending = errors.New("the routes sent before the End-of-RIB are not all recorded yet")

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
	// answering is set while the worker answers. A request that comes then sets
	// again, because it can follow a change the answer in progress left out.
	answering, again bool
	// borrAccepted records that the engine accepted a BoRR, so the End-of-RIB is
	// sent, while its sent event was not applied. The next attempt is the answer.
	borrAccepted bool
}

// postponedRefreshes is guarded by RIBManager.peerMu. Every entry of either map
// goes with its session.
type postponedRefreshes struct {
	kept map[postponedRefreshKey]*postponedRefresh
	// endOfRIB holds the families whose sent End-of-RIB event is applied. Sent
	// events are applied in order, so every route sent before it is recorded.
	endOfRIB map[postponedRefreshKey]struct{}
	// brackets holds the BoRR and EoRR order of each family that was refreshed.
	brackets map[postponedRefreshKey]*refreshBracket
}

func postponedKey(target replayDestination, fam family.Family) postponedRefreshKey {
	return postponedRefreshKey{destination: replayDestSession{owner: target.owner, session: target.session}, family: fam}
}

// joinPostponedRefresh adds this request to a refresh the session is already
// owed for fam, and answers why that one is kept. It answers false when none is:
// the caller then asks for the BoRR itself. A refresh whose BoRR left already
// starts again with a new one, on the worker. Caller MUST NOT hold peerMu or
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
		entry.offers = nil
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
	if entry.offers != nil {
		entry.offers = nil
		entry.reason = ribevents.RefreshPostponedForOwnerExcluded
	}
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
	switch {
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
		earlier.offers = nil
		return false
	}
	entry.retryAt = r.deferClock().Now()
	switch entry.reason {
	case ribevents.RefreshPostponedForPrefixes, ribevents.RefreshPostponedForOwnerExcluded,
		ribevents.RefreshPostponedForUnansweredBoRR:
		entry.retryAt = entry.retryAt.Add(postponedRefreshRetryDelay)
	case ribevents.RefreshPostponedForEndOfRIB:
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

// dropPostponedRefreshesLocked forgets every kept refresh and End-of-RIB of the
// destinations ended accepts. Caller MUST hold peerMu.
func (r *RIBManager) dropPostponedRefreshesLocked(ended func(replayDestSession) bool) {
	for key := range r.postponed.kept {
		if ended(key.destination) {
			delete(r.postponed.kept, key)
		}
	}
	for key := range r.postponed.endOfRIB {
		if ended(key.destination) {
			delete(r.postponed.endOfRIB, key)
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
// A refresh whose BoRR and other routes left goes on between the same markers.
func (r *RIBManager) attemptPostponedRefresh(ctx context.Context, fam family.Family, entry *postponedRefresh) error {
	if entry.offers != nil {
		return r.resumeRefresh(ctx, entry.target, fam, entry.offers)
	}
	if entry.borrAccepted {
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
// answered, or answerRefresh reported why it stopped. A session that ended took
// the entry with it.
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
	entry.offers = nil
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
	if kept, owed := errors.AsType[*refreshKept](err); owed {
		entry.offers, entry.borrAccepted = kept.offers, true
		entry.reason = ribevents.RefreshPostponedForPrefixes
		entry.retryAt = now.Add(postponedRefreshRetryDelay)
		return
	}
	delete(r.postponed.kept, key)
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
