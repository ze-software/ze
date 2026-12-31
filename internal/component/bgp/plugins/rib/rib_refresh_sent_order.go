// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh reads its routes once the sent events before its BoRR are applied.
// Related: rib_refresh_postponed.go -- the kept refresh that waits here, and the worker that ends the wait
// Related: rib_refresh_offers.go -- openRefresh, whose answer names the last UPDATE before the BoRR
package rib

import (
	"errors"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// errSentRoutesUnrecorded ends a refresh whose wait for a sent event ran out. The
// recorded routes left, and no EoRR follows: the BoRR marked a route that Ze knows it
// did not offer. The family stays owed (owedRefresh).
var errSentRoutesUnrecorded = errors.New("bgp-rib did not record in time every route that Ze sent before the start marker (BoRR), so it cannot say that the refresh is complete")

// owedRefresh is a refresh that ended with errSentRoutesUnrecorded. Once the sent event
// of UPDATE lastUpdate, or a later one of the session, is applied, one whole refresh of
// the family follows, with a BoRR of its own. Until then nothing waits for it, and a new
// request does not join it.
type owedRefresh struct {
	target     replayDestination
	lastUpdate uint64
	// ordinary says that the worker of the destination answers (requestRefresh).
	ordinary bool
}

// oweRefreshLocked keeps owed for its family, and answers whether it is due already: the
// event can be applied between the read of the routes and this call. It MUST NOT be
// called for a session that the RIB joined while it ran. The RIB does not know the routes
// sent before, so the EoRR of a refresh that nobody asked for would remove them at the
// peer. Caller MUST hold peerMu, and MUST make the retry worker look again when it
// answers true.
func (r *RIBManager) oweRefreshLocked(fam family.Family, owed owedRefresh) (due bool) {
	if r.postponed.owed == nil {
		r.postponed.owed = make(map[postponedRefreshKey]owedRefresh)
	}
	key := postponedKey(owed.target, fam)
	r.postponed.owed[key] = owed
	return r.startOwedRefreshesLocked(key.destination)
}

// startOwedRefreshesLocked gives the retry worker each refresh owed to destination whose
// sent event is applied, and answers whether there was one. A family that is kept already
// is answered whole by that entry. Caller MUST hold peerMu.
func (r *RIBManager) startOwedRefreshesLocked(destination replayDestSession) (due bool) {
	for key, owed := range r.postponed.owed {
		if key.destination != destination {
			continue
		}
		if !r.sentUpdateAppliedLocked(destination, owed.lastUpdate) {
			continue
		}
		delete(r.postponed.owed, key)
		if r.postponed.kept[key] != nil {
			continue
		}
		if r.postponed.kept == nil {
			r.postponed.kept = make(map[postponedRefreshKey]*postponedRefresh)
		}
		r.postponed.kept[key] = &postponedRefresh{target: owed.target, ordinary: owed.ordinary, borrAccepted: true,
			reason: ribevents.RefreshPostponedForSentRoutes, retryAt: r.deferClock().Now()}
		due = true
	}
	return due
}

// oweSelectedRefresh is oweRefreshLocked for the worker of an ordinary destination
// (endUnrecordedRefresh). A session that ended is owed nothing. Caller MUST NOT hold
// peerMu, aggregateMu or the dispatch mutex.
func (r *RIBManager) oweSelectedRefresh(target replayDestination, fam family.Family, lastUpdate uint64) {
	r.peerMu.Lock()
	due := false
	if r.replayDestinationHeldLocked(target) {
		due = r.oweRefreshLocked(fam, owedRefresh{target: target, lastUpdate: lastUpdate, ordinary: true})
	}
	r.peerMu.Unlock()
	if due {
		r.wakePostponedRefreshes()
	}
}

// refreshUnread says that the BoRR of turn left, and that the routes of the refresh
// cannot be read yet: the sent event of an UPDATE ahead of that BoRR is not applied.
// Whoever gets it keeps the refresh with its bracket open (postponeUnfinished,
// excludedFamily), and sends no second BoRR.
type refreshUnread struct{ turn refreshTurn }

func (*refreshUnread) Error() string {
	return "the routes sent before the BoRR are not all recorded yet"
}

// noteSentApplied records that the sent event of UPDATE id, written on session, is
// applied, and wakes the refresh that waits for it or is owed for it. The engine
// publishes the sent events of a session in the order of its writes, and their IDs grow,
// so each earlier event had its turn too. It runs for every sent UPDATE, stored or not:
// an event that was refused, or lost on its way, counts too, and its routes are missing.
// Caller MUST NOT hold peerMu or aggregateMu, and MUST have stored the routes of the event.
func (r *RIBManager) noteSentApplied(owner, session, id uint64) {
	if session == 0 {
		return
	}
	if r.recordSentApplied(replayDestSession{owner: owner, session: session}, id) {
		r.wakePostponedRefreshes()
	}
}

// recordSentApplied is noteSentApplied without the wake. It answers whether a kept
// or owed refresh became due. An event of a session that is not the current one is ignored.
func (r *RIBManager) recordSentApplied(destination replayDestSession, id uint64) (due bool) {
	r.peerMu.Lock()
	defer r.peerMu.Unlock()
	meta := r.peerMeta[destination.owner]
	if meta == nil {
		return false
	}
	if meta.refreshSession != destination.session {
		return false
	}
	if id <= r.postponed.applied[destination] {
		return false
	}
	if r.postponed.applied == nil {
		r.postponed.applied = make(map[replayDestSession]uint64)
	}
	r.postponed.applied[destination] = id
	for key, entry := range r.postponed.kept {
		if key.destination != destination {
			continue
		}
		if entry.opened == nil {
			continue
		}
		if entry.opened.lastUpdate > id {
			continue
		}
		entry.retryAt = r.deferClock().Now()
		due = true
	}
	if r.startOwedRefreshesLocked(destination) {
		due = true
	}
	return due
}

// sentUpdateAppliedLocked answers whether the RIB handled the sent event of each UPDATE
// that left on destination up to UPDATE id (noteSentApplied). Zero names no UPDATE: none
// left, or the peer gets no markers and removes nothing. It is false for a session that the RIB heard no event of: when the
// RIB joined that session while it ran, the UPDATE left before, and the RIB does not have
// its routes. Caller MUST hold peerMu.
func (r *RIBManager) sentUpdateAppliedLocked(destination replayDestSession, id uint64) bool {
	return id <= r.postponed.applied[destination]
}

// refreshReadable answers nil when the routes of the refresh that turn opened can be
// read. It answers a refreshUnread when a sent event is missing, and
// errReplayDestinationEnded when the session ended. Caller MUST NOT hold peerMu.
func (r *RIBManager) refreshReadable(target replayDestination, turn refreshTurn) error {
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	if !r.replayDestinationHeldLocked(target) {
		return errReplayDestinationEnded
	}
	if r.sentUpdateAppliedLocked(replayDestSession{owner: target.owner, session: target.session}, turn.lastUpdate) {
		return nil
	}
	return &refreshUnread{turn: turn}
}

// unreadDueLocked answers when the worker reads the routes of the refresh that turn
// opened: now when their sent events are applied, and at the latest once
// postponedRefreshProbeDelay passed. noteSentApplied brings that forward. Caller MUST
// hold peerMu.
func (r *RIBManager) unreadDueLocked(destination replayDestSession, turn refreshTurn, now time.Time) time.Time {
	if r.sentUpdateAppliedLocked(destination, turn.lastUpdate) {
		return now
	}
	return now.Add(postponedRefreshProbeDelay)
}
