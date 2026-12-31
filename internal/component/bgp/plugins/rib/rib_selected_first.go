// Design: docs/architecture/plugin/rib-storage-design.md -- when the selected output of a session is reported as ready.
// Related: rib_selected_dispatch.go -- the worker that writes the first routes and reports.
// Related: rib_source_shutdown.go -- launchPeerUpReplay, which sends the aggregates of a session.
// RFC: standards/rfc/short/rfc4724.md -- Section 4, the End-of-RIB follows the initial routing update
package rib

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// earlyKeys answers the keys that go in front of every other pending key, and nil
// when there are none: the aggregates that the peer-up replay waits for, then the
// keys that were current when the Session came up.
// Caller MUST hold the dispatch mutex.
func earlyKeys(destination *selectedDestination) map[advertiseKey]struct{} {
	if len(destination.ahead) != 0 {
		return destination.ahead
	}
	if len(destination.first) != 0 {
		return destination.first
	}
	return nil
}

// owedAtStart answers whether a route of key belongs to the initial update of the
// Session: a first key, in the version it has now, or an aggregate that the peer-up
// replay sends. The replay fence of the reactor counts the answers to the routes
// marked this way as progress, so a key that is published later MUST NOT be marked:
// new keys have no end, and the fence would stay up beside one that always fails.
// Caller MUST hold the dispatch mutex.
func owedAtStart(destination *selectedDestination, key advertiseKey) bool {
	if destination.ready {
		return false
	}
	if _, first := destination.first[key]; first {
		return true
	}
	_, aggregate := destination.ahead[key]
	return aggregate
}

// reportDueLocked answers whether the worker reports the Session as ready now: each
// first key was answered, and the replay of the aggregates is done. The caller has
// sent the refreshes that go in front of the report. A key that was published later
// does not delay it.
//
// RFC 4724 Section 4: "once it completes the initial routing update"
// Caller MUST hold d.mu.
func (d *selectedDispatch) reportDueLocked(destination *selectedDestination) bool {
	if d.fatal != nil {
		return false
	}
	if destination.ready {
		return false
	}
	if destination.aggregatesOwed {
		return false
	}
	return len(destination.first) == 0
}

// aggregatesSettled ends the hold that the aggregates of one Session put on its
// readiness report. An aggregate that could not be sent does not extend the hold:
// runAggregateRetries sends it later. Safe for concurrent use, and it does nothing
// for a Session that is over. Caller MUST NOT hold d.mu.
func (d *selectedDispatch) aggregatesSettled(peer netip.Addr, session uint64) {
	if d == nil {
		return // No ordinary destination, so no worker holds a report.
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	destination := d.destinations[selectedDestinationID{peer: peer, session: session}]
	if destination == nil {
		return
	}
	if !destination.aggregatesOwed {
		return
	}
	destination.aggregatesOwed = false
	d.signalLocked()
}

// queueAggregateAheadLocked puts an aggregate that was just admitted in front of the
// first routes of the Sessions of scope whose peer-up replay waits for it. A key
// that is not pending is settled, so nothing is written for it.
// Caller MUST hold d.mu.
func (d *selectedDispatch) queueAggregateAheadLocked(scope originScope, key advertiseKey) {
	for _, destination := range d.destinations {
		if destination.owner != scope.owner {
			continue
		}
		if destination.peer != scope.peer {
			continue
		}
		if !destination.aggregatesOwed {
			continue
		}
		if _, pending := destination.pending[key]; !pending {
			continue
		}
		if destination.ahead == nil {
			destination.ahead = make(map[advertiseKey]struct{})
		}
		destination.ahead[key] = struct{}{}
	}
}

// sendBesideFailing sends one batch of the pending keys outside failing, after a
// batch of failing did not leave. A first key can fail for as long as an export
// filter does not answer, and the later changes and withdrawals do not wait for it.
// A batch that failed because the Session ended has none beside it.
//
// MUST be called by the destination's own worker, with d.mu released.
func (d *selectedDispatch) sendBesideFailing(destination *selectedDestination, failing map[advertiseKey]struct{}) error {
	if err := destination.ctx.Err(); err != nil {
		return err
	}
	d.mu.Lock()
	if d.fatal != nil {
		d.mu.Unlock()
		return d.fatal
	}
	others := func(yield func(selectedDispatchItem) bool) {
		for item := range d.itemsForKeysLocked(destination, destination.pending) {
			if _, failed := failing[item.key]; failed {
				continue
			}
			if !yield(item) {
				return
			}
		}
	}
	batch, items, err := destination.envelope.pack(others)
	if len(items) == 0 {
		d.mu.Unlock()
		return err
	}
	destination.besideFailure = destination.failure
	d.admitBatchLocked(destination, items)
	d.mu.Unlock()
	err = d.sendBatch(destination, batch, items)
	d.mu.Lock()
	destination.besideFailure = nil
	d.mu.Unlock()
	return err
}

// nextRefresh answers the index in refreshOrder of the refresh that the worker starts
// next, and -1 when none can start: the postponed ones wait for the report, or for the
// next time that the worker asks for their BoRR.
// Caller MUST hold the dispatch mutex.
func nextRefresh(destination *selectedDestination) int {
	return slices.IndexFunc(destination.refreshOrder, func(fam family.Family) bool {
		_, postponed := destination.refreshPostponed[fam]
		return !postponed
	})
}

// selectedRefreshWait is what the worker knows of a refresh that it postponed. It goes
// when that refresh captures its keys.
type selectedRefreshWait struct {
	// begun is true once the neighbor was sent the BoRR. It is sent no second one.
	begun bool
	// until ends the wait of a begun refresh for its sent events.
	until time.Time
	// endOfRIB says that the refresh waits for the sent event of the End-of-RIB.
	endOfRIB bool
	// lastUpdate is rpc.SelectRefreshOutput.LastUpdateID of the BoRR. The refresh
	// waits for its sent event, and gets no EoRR without it (configuredRecorded).
	lastUpdate uint64
}

// noteAttached records that the RIB joined the Session of peer while it ran, so the
// sent event of its End-of-RIB can have passed before. Caller MUST NOT hold d.mu.
func (d *selectedDispatch) noteAttached(peer netip.Addr, session uint64) {
	if d == nil {
		return // No ordinary destination, so no refresh of this worker.
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if destination := d.destinations[selectedDestinationID{peer: peer, session: session}]; destination != nil {
		destination.attached = true
	}
}

// startingLocked answers whether the End-of-RIB can have left so lately that its sent
// event is still on its way: before the readiness report, which the End-of-RIB follows,
// and for a time after it. Caller MUST hold the dispatch mutex.
func startingLocked(destination *selectedDestination, now time.Time) bool {
	if destination.attached {
		return false
	}
	if !destination.ready {
		return true
	}
	return now.Before(destination.readyAt.Add(postponedRefreshProbeDelay))
}

// noteBegin follows begun, the answer to an accepted Begin of fam. It makes the refresh
// wait for the sent event of the last UPDATE that left before the BoRR (sentEventOwed):
// a reload can write a configured route just before a refresh, at any time. It waits for
// the sent event of the End-of-RIB too at the start of a Session, and after a BoRR that
// was refused, because the End-of-RIB has then just left. At any other time an
// End-of-RIB event that did not come yet never comes. A neighbor that gets no markers
// removes nothing at the end, so its refresh goes on at once.
// Caller MUST NOT hold d.mu.
func (d *selectedDispatch) noteBegin(destination *selectedDestination, fam family.Family, begun *rpc.SelectRefreshOutput) {
	if begun.Outcome != rpc.SelectedRefreshWritten {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.endOfRIBApplied == nil {
		return
	}
	now := time.Now()
	wait := selectedRefreshWait{begun: true, until: now.Add(postponedRefreshProbeDelay), lastUpdate: begun.LastUpdateID}
	_, wait.endOfRIB = destination.refreshWaits[fam] // The BoRR was refused before.
	if !wait.endOfRIB {
		wait.endOfRIB = startingLocked(destination, now)
	}
	if destination.refreshWaits == nil {
		destination.refreshWaits = make(map[family.Family]selectedRefreshWait)
	}
	destination.refreshWaits[fam] = wait
}

// refreshBegun answers whether the neighbor has the BoRR of a postponed refresh of fam.
// Caller MUST NOT hold d.mu.
func (d *selectedDispatch) refreshBegun(destination *selectedDestination, fam family.Family) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return destination.refreshWaits[fam].begun
}

// sentEventOwed answers whether a refresh of fam that has begun still waits for the sent
// event of the last UPDATE before its BoRR, or of the End-of-RIB. The reactor writes the
// configured and direct routes, and the RIB learns of each from its sent event. Those
// events are applied in the order of the writes, beside this worker. So before them the
// RIB can miss a route that left ahead of the BoRR, and the neighbor would remove it at
// the EoRR. The routes of the selection need no event: this worker wrote each of them
// itself, between its refreshes, and has the receipt.
//
// The wait has an end. An End-of-RIB can publish no event (a raw packet) or never leave
// (manual-eor without graceful restart), and the refresh then goes on. Without the event
// of the UPDATE it goes on too, and gets no EoRR (configuredRecorded).
// Caller MUST NOT hold d.mu, because endOfRIBApplied and sentUpdateApplied take peerMu.
func (d *selectedDispatch) sentEventOwed(destination *selectedDestination, fam family.Family) bool {
	d.mu.Lock()
	wait := destination.refreshWaits[fam]
	d.mu.Unlock()
	if !wait.begun {
		return false
	}
	if !time.Now().Before(wait.until) {
		return false
	}
	if !d.configuredRecorded(destination, wait.lastUpdate) {
		return true
	}
	if !wait.endOfRIB {
		return false
	}
	return !d.endOfRIBApplied(destination.owner, destination.session, fam)
}

// configuredRecorded answers whether the RIB recorded every route that left on the
// Session of destination up to UPDATE lastUpdate. A dispatcher that nothing told how to
// ask records no sent route, so it has none to miss. Caller MUST NOT hold d.mu.
func (d *selectedDispatch) configuredRecorded(destination *selectedDestination, lastUpdate uint64) bool {
	if d.sentUpdateApplied == nil {
		return true
	}
	return d.sentUpdateApplied(destination.owner, destination.session, lastUpdate)
}

// endUnrecordedRefresh ends a refresh with no EoRR, because the wait for the sent event of
// a route ahead of its BoRR ran out. The neighbor keeps what it was not sent again. The
// log names the repair, and a command that asked reads the failure (unrecordedRefresh).
// The RIB owes the family a whole refresh once that event is applied (oweRefresh), except
// on a Session that it joined while it ran (oweRefreshLocked). This worker waits for
// nothing meanwhile. MUST be called by the destination's own worker, with d.mu released.
//
// RFC 7313 Section 4: "After the speaker completes the re-advertisement of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message."
func (d *selectedDispatch) endUnrecordedRefresh(destination *selectedDestination, refresh *selectedRefreshRun) {
	d.mu.Lock()
	if destination.ctx.Err() != nil {
		d.mu.Unlock()
		return
	}
	if destination.refreshUnrecorded == nil {
		destination.refreshUnrecorded = make(map[family.Family]struct{})
	}
	destination.refreshUnrecorded[refresh.family] = struct{}{}
	destination.refreshActive = nil
	destination.failure = nil
	attached := destination.attached
	d.signalChangeLocked()
	d.signalReportLocked()
	d.mu.Unlock()
	target := replayDestination{peer: destination.peer, owner: destination.owner, session: destination.session}
	logRefreshFailure(d.networkInstance, target, refresh.family, newRefreshFailure(destination.peer, refresh.family, errSentRoutesUnrecorded))
	if attached {
		return
	}
	d.oweRefresh(target, refresh.family, refresh.lastUpdate)
}

// unrecordedRefresh answers the first of families whose last refresh ended with no EoRR
// (endUnrecordedRefresh). It answers false when none did. Caller MUST NOT hold d.mu.
func (d *selectedDispatch) unrecordedRefresh(destination *selectedDestination, families []family.Family) (family.Family, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, fam := range families {
		if _, unrecorded := destination.refreshUnrecorded[fam]; unrecorded {
			return fam, true
		}
	}
	return family.Family{}, false
}

// barrierKeys joins destination for a caller that asked for a write of some keys
// (requestPrefixRefreshTarget). It does not wait for a postponed refresh, which that
// caller did not ask for: the reactor holds direct withdrawals until this returns. A
// retired destination is an error, as in barrierDestinations.
func (d *selectedDispatch) barrierKeys(ctx context.Context, destination *selectedDestination) error {
	refused, err := d.awaitDestinations(ctx, []*selectedDestination{destination}, d.eventsSettledLocked)
	for _, refusal := range refused {
		err = errors.Join(err, refusal.err)
	}
	return err
}

// failsOutput answers whether failure, the failure of a destination, says that output
// cannot leave. It is false for nil and for the reason why a postponed refresh waits
// (postponeRefreshLocked), because that refresh holds back no route. What an operator is
// told is another question: faultLocked reports an End-of-RIB that has not left.
func failsOutput(failure error) bool {
	if failure == nil {
		return false
	}
	if errors.Is(failure, errRefreshEventsPending) {
		return false
	}
	return !errors.Is(failure, rpc.ErrEndOfRIBNotSent)
}

// postponeRefreshLocked puts a refresh back in its queue, and answers whether it did. It
// does so for a BoRR that the engine refused because the End-of-RIB has not left, and for
// a refresh whose BoRR left and that waits for a sent event (sentEventOwed). Neither has sent a route or captured a key, so it holds back no route:
// the worker goes on with the ordinary batches.
//
// Before the readiness report the refresh waits for it. The End-of-RIB waits for the
// report too, so a report that waited for this refresh would come late or never. Every
// other refresh stays in front of the report. After the report the End-of-RIB can still
// be missing for long, when an operator or a process sends it (manual-eor) or another
// fence owner still replays. The worker then tries again each second, and refreshRefusal
// says meanwhile why the refresh waits. The sent event does not wake the worker: the
// answer follows it within that second.
//
// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
// Caller MUST hold d.mu.
func (d *selectedDispatch) postponeRefreshLocked(destination *selectedDestination, refresh *selectedRefreshRun, refusal error) bool {
	if refresh.phase != selectedRefreshBegin {
		return false
	}
	switch {
	case errors.Is(refusal, errRefreshEventsPending):
	case errors.Is(refusal, rpc.ErrEndOfRIBNotSent):
		if destination.refreshWaits == nil {
			destination.refreshWaits = make(map[family.Family]selectedRefreshWait)
		}
		destination.refreshWaits[refresh.family] = selectedRefreshWait{}
	default: // Any other failure keeps the refresh active, and the worker tries its step again.
		return false
	}
	if destination.ready {
		destination.refreshRefusal = refusal
	}
	destination.refreshActive = nil
	if !slices.Contains(destination.refreshOrder, refresh.family) {
		destination.refreshPending[refresh.family] = refresh.input.PeerOwner
		destination.refreshOrder = append(destination.refreshOrder, refresh.family)
	}
	if destination.refreshPostponed == nil {
		destination.refreshPostponed = make(map[family.Family]struct{})
	}
	destination.refreshPostponed[refresh.family] = struct{}{}
	return true
}
