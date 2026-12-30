// Design: docs/guide/graceful-restart.md -- bounded original-physical GR mutation.
// Related: rib_source_commands.go -- parsed physical scope and registrations.
package rib

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
)

func (source ribPhysicalSource) matchesReceived(entry *storage.RouteEntry) bool {
	if entry.SourcePeerOwner() != source.owner {
		return false
	}
	return entry.SourceConnectionID() == source.connection
}

func (source ribPhysicalSource) matchesSent(entry *ribOutEntry) bool {
	if entry.SourceOwner != source.owner {
		return false
	}
	return entry.SourceConnectionID == source.connection
}

// matchesSentThrough is matchesSent for source and for every earlier connection of
// the same peer. A route that source received can have replaced one whose copy a
// destination still holds. An unrecorded connection matches nothing.
func (source ribPhysicalSource) matchesSentThrough(entry *ribOutEntry) bool {
	if entry.SourceOwner != source.owner {
		return false
	}
	if entry.SourceConnectionID == 0 {
		return false
	}
	return entry.SourceConnectionID <= source.connection
}

// sentBehindSourceLocked reports whether entry is a copy that an earlier connection
// of the peer received, of a path whose later version source holds. A destination
// keeps such a copy when the session of source ended before Ze had sent the later
// version. The copy has no other owner: it takes the stale marks of the route that
// source holds. A copy whose path an earlier connection still holds takes the marks
// of that connection, and a copy of a newer version is not behind source. Caller
// MUST hold peerMu.
func (r *RIBManager) sentBehindSourceLocked(source ribPhysicalSource, fam family.Family, key ribOutKey, entry *ribOutEntry) bool {
	if source.matchesSent(entry) {
		return false
	}
	if !source.matchesSentThrough(entry) {
		return false
	}
	if entry.SourceMessageID == 0 {
		return false // No recorded message has a place in the order of versions.
	}
	received := r.bgpPeers[source.owner]
	// refuse-by-default: guards markPhysicalSourceCommand -- a source with no received routes holds no later version, so no copy is behind it
	if received == nil {
		return false
	}
	var inline [4]storage.PrefixPath
	paths, addPath, _ := sentSourcePaths(received, fam, key, entry, inline[:0])
	behind := false
	for i := range paths {
		path := &paths[i]
		if addPath == entry.SourceAddPath && path.PathID == entry.SourcePath && source.matchesReceived(&path.Entry) {
			behind = entry.SourceMessageID <= path.Entry.MsgID
		}
		path.Release()
	}
	return behind
}

func (source ribPhysicalSource) ownsState(state *peerGRState) bool {
	if state == nil {
		return false
	}
	if state.source == nil {
		return false
	}
	return *state.source == source
}

// retainsEarlier answers whether source is an earlier connection whose routes
// this cycle still retains. A nil state retains none. Caller MUST hold peerMu.
func (state *peerGRState) retainsEarlier(source ribPhysicalSource) bool {
	if state == nil {
		return false
	}
	if state.source == nil {
		return false
	}
	if state.source.owner != source.owner {
		return false
	}
	return slices.Contains(state.earlier, source.connection)
}

// forgetEarlier ends an earlier connection's place in this cycle once the GR
// plugin has released it. A nil state holds none. Caller MUST hold peerMu.
func (state *peerGRState) forgetEarlier(source ribPhysicalSource) {
	if !state.retainsEarlier(source) {
		return
	}
	state.earlier = slices.DeleteFunc(slices.Clone(state.earlier), func(connection uint64) bool {
		return connection == source.connection
	})
}

// physicalSourceKnownLocked recognizes only live metadata, the existing active
// GR cycle and the earlier connections it still retains, or an actually held
// received reference. It stores no completed source identities. Caller MUST
// hold peerMu.
func (r *RIBManager) physicalSourceKnownLocked(source ribPhysicalSource) bool {
	state := r.grState[source.owner]
	if source.ownsState(state) {
		return true
	}
	// An earlier connection of a consecutive restart can be emptied one family
	// at a time; its later family purge then removes nothing, which is an
	// answer of zero and never an unknown source.
	if state.retainsEarlier(source) {
		return true
	}
	if metadata := r.peerMeta[source.owner]; metadata != nil {
		if metadata.ConnectionID == source.connection {
			return true
		}
	}
	return r.physicalSourceHasRoutesLocked(source)
}

func (r *RIBManager) physicalSourceHasRoutesLocked(source ribPhysicalSource) bool {
	routes := r.bgpPeers[source.owner]
	if routes == nil {
		return false
	}
	for _, fam := range routes.Families() {
		found := false
		routes.IterateFamily(fam, func(_ []byte, entry storage.RouteEntry) bool {
			found = source.matchesReceived(&entry)
			return !found
		})
		if found {
			return true
		}
	}
	return false
}

// earlierRetainedLocked returns the connections of the previous retained cycle
// that still own a route of this peer, oldest first: the routes a consecutive
// restart leaves retained beside the new connection's. A connection with no
// route left is dropped, so the result is bounded by the previous cycle's own
// list plus one. Caller MUST hold peerMu.
func (r *RIBManager) earlierRetainedLocked(previous *peerGRState) []uint64 {
	if previous == nil {
		return nil
	}
	if previous.source == nil {
		return nil // A peer-wide operator cycle names no connection.
	}
	var earlier []uint64
	for _, connection := range append(slices.Clone(previous.earlier), previous.source.connection) {
		if r.physicalSourceHasRoutesLocked(ribPhysicalSource{owner: previous.source.owner, connection: connection}) {
			earlier = append(earlier, connection)
		}
	}
	return earlier
}

// retainPhysicalStateLocked creates only a current retained cycle. An old
// connection cannot replace a successor's prepared state. A new current
// connection replaces the old cycle and keeps, as earlier connections, the
// ones that still own routes: the GR plugin purged what a consecutive restart
// ends before it sent this retention, so what remains is what it still
// retains. Unresolved output stays on its original existing lease rather than
// in GR history. Caller MUST hold peerMu.
//
// RFC 9494 Section 4.2: "However, in the case of consecutive
// restarts, the previously marked stale routes MUST NOT be deleted
// before the timer for the Long-Lived Stale Time expires."
// Refusing this retention would leave the peer unretained at its DOWN, which
// releases every route it owns, the earlier connection's stale ones included.
func (r *RIBManager) retainPhysicalStateLocked(source ribPhysicalSource, families []family.Family) (*peerGRState, error) {
	if r.stopping {
		return nil, sourceCommandRefused("The RIB is stopping")
	}
	previous := r.grState[source.owner]
	if source.ownsState(previous) {
		return previous, nil
	}
	metadata := r.peerMeta[source.owner]
	if metadata == nil {
		return nil, sourceCommandRefused("The original peer has no current received metadata")
	}
	if metadata.ConnectionID != source.connection {
		return nil, sourceCommandRefused("The retention command does not name the current original connection")
	}
	earlier := r.earlierRetainedLocked(previous)
	r.stopGRExpiryLocked(previous)
	current := &peerGRState{source: &source, earlier: earlier}
	r.grState[source.owner] = current
	// RFC 9494 Section 4.2: "If a Long-Lived Stale Time timer is running for
	// routes with a given AFI/SAFI received from a peer, it MUST NOT be updated
	// (other than by manual operator intervention) until the peer has
	// established and synchronized a new session." The helper can stop between
	// retain-routes and mark-stale, so restore the running timer here while
	// peerMu guards the change of ownership. A family already purged or
	// refreshed in full has no earlier stale route and carries no deadline into
	// a new cycle.
	if len(earlier) > 0 {
		routes := r.bgpPeers[source.owner]
		for _, fam := range families {
			deadline, armed := previous.familyExpiry[fam]
			if !armed {
				continue
			}
			held := false
			routes.IterateFamily(fam, func(_ []byte, entry storage.RouteEntry) bool {
				held = entry.StaleLevel >= storage.DepreferenceThreshold && slices.Contains(earlier, entry.SourceConnectionID())
				return !held
			})
			if !held {
				continue
			}
			if current.familyExpiry == nil {
				current.familyExpiry = make(map[family.Family]time.Time)
				current.StaleAt = previous.StaleAt
			}
			current.familyExpiry[fam] = deadline
			if deadline.After(current.ExpiresAt) {
				current.ExpiresAt = deadline
			}
		}
		if len(current.familyExpiry) > 0 {
			r.armPhysicalExpiryLocked(current)
		}
	}
	return current, nil
}

// physicalSourceFamilies returns the existing finite family inventory when
// no family was requested. A non-nil selection was validated at command input.
func physicalSourceFamilies(routes *storage.PeerRIB, selected *family.Family) []family.Family {
	if selected != nil {
		return []family.Family{*selected}
	}
	return routes.Families()
}

type physicalSourceRemoval struct {
	count   int
	removed removedReceivedOwners
	keys    []affectedPrefix
}

// removePhysicalEntriesLocked tests identity under the same storage lock as
// received replacement, never against a copied page. Each callback receives
// owned native keys from RemoveFamilyMatching. Caller MUST hold peerMu and MUST
// publish keys only after releasing it. Its work/memory are bounded by this
// source owner's current native route population, with no retained history.
func (r *RIBManager) removePhysicalEntriesLocked(source ribPhysicalSource, includeFamily func(family.Family) bool, includeEntry func(*storage.RouteEntry) bool) physicalSourceRemoval {
	var result physicalSourceRemoval
	routes := r.bgpPeers[source.owner]
	if routes == nil {
		return result
	}
	for _, fam := range routes.Families() {
		if !includeFamily(fam) {
			continue
		}
		result.count += routes.RemoveFamilyMatching(fam, func(entry storage.RouteEntry) bool {
			if !source.matchesReceived(&entry) {
				return false
			}
			return includeEntry(&entry)
		}, func(raw []byte, message uint64, addPath bool) {
			result.keys = append(result.keys, affectedPrefix{fam: fam, nlriBytes: raw, addPath: addPath})
			result.removed.add(fam, raw, addPath, message)
		})
	}
	return result
}

// physicalRemovalEffect names how a physical-source removal updates the active
// peerGRState timer and family deadlines after dropping matching routes.
type physicalRemovalEffect uint8

const (
	// removalKeepState leaves familyExpiry and the cycle timer unchanged
	// (community-filtered deletion removes only matching routes, and
	// expirePhysicalFamily updates familyExpiry after sweeping every connection).
	removalKeepState physicalRemovalEffect = iota
	// removalPruneFamily removes a purged family from familyExpiry, recomputes
	// ExpiresAt, and re-arms the cycle timer.
	removalPruneFamily
	// removalCompleteCycle stops the cycle timer and deletes grState and
	// retainedPeers.
	removalCompleteCycle
)

// maxFamilyExpiry returns the latest deadline recorded in expiries. Caller
// MUST pass a non-empty map.
func maxFamilyExpiry(expiries map[family.Family]time.Time) time.Time {
	var latest time.Time
	for _, expiry := range expiries {
		if expiry.After(latest) {
			latest = expiry
		}
	}
	return latest
}

// removePhysicalSource closes only original input and joins its selected
// output before its lease release. Every caller MUST propagate its refusal.
// RFC 4724 Section 4.2: "If the session does not get re-established within the
// "Restart Time" that the peer advertised previously, the Receiving Speaker MUST
// delete all the stale routes from the peer that it is retaining."
func (r *RIBManager) removePhysicalSource(source ribPhysicalSource, selected *family.Family, includeEntry func(*storage.RouteEntry) bool, effect physicalRemovalEffect) (int, error) {
	count, join, err := r.beginPhysicalRemoval(source, selected, includeEntry, nil, effect)
	if err != nil {
		return 0, err
	}
	return count, join()
}

// pruneFamilyExpiryLocked drops the deadline of fam, whose stale routes were
// purged, and re-arms the timer of the cycle. With no deadline left the cycle ends
// at its safety timer, unless its owner ends it first. A family without a deadline
// changes nothing. state MUST have a source, and the caller MUST hold peerMu.
func (r *RIBManager) pruneFamilyExpiryLocked(state *peerGRState, fam family.Family) {
	if _, tracked := state.familyExpiry[fam]; !tracked {
		return
	}
	delete(state.familyExpiry, fam)
	if len(state.familyExpiry) > 0 {
		state.ExpiresAt = maxFamilyExpiry(state.familyExpiry)
	} else {
		now := time.Now()
		if state.ExpiresAt.IsZero() || state.ExpiresAt.After(now) {
			state.ExpiresAt = now
		}
	}
	r.stopGRExpiryLocked(state)
	if !r.stopping {
		r.armPhysicalExpiryLocked(state)
	}
}

// beginPhysicalRemoval drops the matching input and holds the original leases
// until the caller joins the resulting output. A superseded timer returns no
// work. The caller MUST call each returned join exactly once, outside peerMu.
func (r *RIBManager) beginPhysicalRemoval(source ribPhysicalSource, selected *family.Family, includeEntry func(*storage.RouteEntry) bool, timer *peerGRState, effect physicalRemovalEffect) (int, func() error, error) {
	if timer != nil {
		r.peerMu.RLock()
		current := r.grState[source.owner] == timer
		r.peerMu.RUnlock()
		if !current {
			return 0, nil, nil
		}
	}
	receipts := r.sourceLeases.receiptsForPhysical(source)
	active, err := r.selectedDispatch.sourceDestinations(receipts)
	if err != nil {
		return 0, nil, err
	}
	release := r.sourceLeases.holdSourceOutput(receipts, active)
	r.peerMu.Lock()
	if timer != nil {
		if r.grState[source.owner] != timer {
			r.peerMu.Unlock()
			release()
			return 0, nil, nil
		}
	}
	if r.stopping {
		r.peerMu.Unlock()
		release()
		return 0, nil, sourceCommandRefused("The RIB is stopping")
	}
	known := r.physicalSourceKnownLocked(source)
	if !known {
		if len(receipts) == 0 {
			r.peerMu.Unlock()
			release()
			return 0, nil, errSourceNotHeld
		}
	}
	if err := r.physicalSentOutputReadyLocked(source, receipts); err != nil {
		r.peerMu.Unlock()
		release()
		return 0, nil, err
	}
	aggregates := r.beginAggregatePurge() // The returned join ends it.
	result := r.removePhysicalEntriesLocked(source, func(fam family.Family) bool {
		if selected == nil {
			return true
		}
		return fam == *selected
	}, includeEntry)
	writes := r.withdrawPhysicalRemovedSentLocked(source, result.removed)
	retiredStages := r.markRetiredStagesForPhysicalRemovedLocked(source, result.removed)
	state := r.grState[source.owner]
	switch effect {
	case removalCompleteCycle:
		if source.ownsState(state) {
			r.stopGRExpiryLocked(state)
			delete(r.grState, source.owner)
			delete(r.retainedPeers, source.owner)
		}
		// A released earlier connection is no longer part of the cycle.
		state.forgetEarlier(source)
	case removalPruneFamily:
		if selected != nil && source.ownsState(state) {
			r.pruneFamilyExpiryLocked(state, *selected)
		}
	case removalKeepState:
		// Community-filtered deletion and per-family timer expiry manage
		// familyExpiry outside this removal step.
	}
	if routes := r.bgpPeers[source.owner]; routes != nil {
		if routes.Len() == 0 {
			peerAddr := routes.PeerAddr()
			routes.Release()
			delete(r.bgpPeers, source.owner)
			r.purgeUnresolvedByOwner(bestPeer{owner: source.owner, address: peerAddr})
		}
	}
	r.peerMu.Unlock()
	return result.count, func() error {
		defer release()
		defer aggregates.end()
		if len(retiredStages) > 0 {
			cancelCtx, cancelDone := context.WithTimeout(context.Background(), 10*time.Second)
			r.cancelAndJoinRetiredStages(cancelCtx, retiredStages, nil)
			cancelDone()
		}
		output := r.sourceLeases.holdPhysicalSentOutput(source, receipts, writes)
		refused := r.joinPhysicalSourceOutput(output)
		// Election/publication happens while original output holds still exist.
		r.reconcileSourceKeys(result.keys)
		aggregates.end()
		receipts = append(receipts, r.sourceLeases.receiptsForPhysical(source)...)
		refused = errors.Join(refused, r.settlePurgedSource(active, receipts, release))
		if refused != nil {
			return opererr.Wrap(refused, "Original received cleanup has unfinished output", "The routes were removed but their captured output or source lease has not joined", "ze request reload")
		}
		return nil
	}, nil
}

// withdrawPhysicalRemovedSentLocked retains the original destination receipt
// and additionally requires original received physical provenance: the copy came
// from this connection or from an earlier one of the same peer. A copy of a revision
// older than the removed one goes too, as in withdrawRemovedSentLocked. No new sent
// inventory is added. Caller MUST hold peerMu and later dispatch unlocked.
func (r *RIBManager) withdrawPhysicalRemovedSentLocked(source ribPhysicalSource, removed removedReceivedOwners) []sentLifecycleWrite {
	r.fenceSentLifecycleLocked(source.owner)
	r.retirePendingPhysicalRemovedLocked(source, removed)
	var writes []sentLifecycleWrite
	r.ribOut.RangePeers(func(destination uint64) bool {
		for fam, owners := range removed {
			r.ribOut.UpdateFamily(destination, fam, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
				if !source.matchesSentThrough(entry) {
					return false, false
				}
				original, known := sentReceivedOwner(fam, key, entry)
				if !known {
					return false, false
				}
				if !owners.ended(original) {
					return false, false
				}
				if r.selectedWorkerOwnsSentLocked(destination, entry) {
					return false, false
				}
				writes = append(writes, r.sentRemoval(destination, fam, key, entry))
				entry.release()
				return false, true
			})
		}
		return true
	})
	return writes
}

// armPhysicalExpiryLocked runs one timer per peer. The next family expires at
// its own deadline. Only the final sweep waits for the GR plugin to finish
// releasing the cycle. Caller holds peerMu and has stopped the previous timer.
// RFC 9494 Section 4.2: "For each AFI/SAFI for which it has received a nonzero
// Long-Lived Stale Time, the helper router MUST start a timer for that Long-
// Lived Stale Time."
func (r *RIBManager) armPhysicalExpiryLocked(state *peerGRState) {
	var next family.Family
	cleanup := state.ExpiresAt.Add(grTimerMargin)
	earliest := cleanup
	for fam, deadline := range state.familyExpiry {
		if deadline.Before(earliest) {
			next, earliest = fam, deadline
		}
	}
	if earliest.Equal(cleanup) {
		r.startGRExpiryLocked(state, time.Until(cleanup), func() {
			r.autoExpireStale(state.source.owner, state)
		})
		return
	}
	r.startGRExpiryLocked(state, time.Until(earliest), func() {
		// RFC 9494 Section 4.2.
		r.expirePhysicalFamily(state, &next)
	})
}

// expirePhysicalSource sweeps the retained connections when the plugin never
// released the cycle.
func (r *RIBManager) expirePhysicalSource(state *peerGRState) {
	r.expirePhysicalFamily(state, nil)
}

// expirePhysicalFamily removes the retained routes of the selected family.
// RFC 9494 Section 4.2: "If the timer for the Long-Lived Stale Time for a given
// AFI/SAFI expires before the session is re-established, the helper MUST delete
// all stale routes of that AFI/SAFI from the neighbor that it is retaining."
// A consecutive restart leaves stale routes on more than one connection.
// Keep the cycle open for the plugin's own purge and release. Only the final
// sweep (nil family) closes it, after the earlier connections are clear.
func (r *RIBManager) expirePhysicalFamily(state *peerGRState, selected *family.Family) {
	r.peerMu.RLock()
	connections := slices.Clone(state.earlier)
	r.peerMu.RUnlock()
	var joins []func() error
	effect := removalKeepState
	if selected == nil {
		effect = removalCompleteCycle
	}
	for _, connection := range append(connections, state.source.connection) {
		source := ribPhysicalSource{owner: state.source.owner, connection: connection}
		_, join, err := r.beginPhysicalRemoval(source, selected, func(entry *storage.RouteEntry) bool {
			return entry.StaleLevel > storage.StaleLevelFresh
		}, state, effect)
		if err != nil {
			reportExpiryFailure(err)
		}
		if join != nil {
			joins = append(joins, join)
		}
	}
	// No blocked writer can extend another connection's retention or delay
	// the next family timer. A concurrent mark has already rearmed any
	// deadline that was still pending when it replaced this state.
	if selected != nil {
		r.peerMu.Lock()
		if !r.stopping && r.grState[state.source.owner] == state {
			delete(state.familyExpiry, *selected)
			r.armPhysicalExpiryLocked(state)
		}
		r.peerMu.Unlock()
	}
	for _, join := range joins {
		if err := join(); err != nil {
			reportExpiryFailure(err)
		}
	}
}

func reportExpiryFailure(err error) {
	logger().Warn("original physical GR safety expiry was not completed", "error", err,
		"code", diagnostic.CodeDoctorRecentEvents, "fix", "ze request reload")
}

// receiptsForPhysical snapshots current/pending rights for one exact original
// connection. No peer, election or storage lock may be held across this method.
func (s *ribSourceLeases) receiptsForPhysical(source ribPhysicalSource) []uint64 {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var receipts []uint64
	for receipt, lease := range s.leases {
		if lease.peerOwner != source.owner {
			continue
		}
		if lease.connectionID != source.connection {
			continue
		}
		receipts = append(receipts, receipt)
	}
	return receipts
}

// retainPhysical performs the same actual SDK retention operation as an
// explicit peer-wide operator command, with only the original connection's
// current leases. It creates no authority when that connection owns no lease.
func (s *ribSourceLeases) retainPhysical(ctx context.Context, source ribPhysicalSource) error {
	if s == nil {
		return nil
	}
	return s.retainReceipts(ctx, netip.Addr{}, source.owner, s.receiptsForPhysical(source))
}
