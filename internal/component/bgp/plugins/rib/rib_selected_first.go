// Design: docs/architecture/plugin/rib-storage-design.md -- when the selected output of a session is reported as ready.
// Related: rib_selected_dispatch.go -- the worker that writes the first routes and reports.
// Related: rib_source_shutdown.go -- launchPeerUpReplay, which sends the aggregates of a session.
// RFC: standards/rfc/short/rfc4724.md -- Section 4, the End-of-RIB follows the initial routing update
package rib

import (
	"errors"
	"net/netip"
	"slices"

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

// postponeRefreshLocked puts a refresh back in its queue, and answers whether it did. It
// does so for a BoRR that the engine refused because the End-of-RIB has not left. Such a
// refresh has sent nothing and captured no key, so it holds back no route: the worker
// goes on with the ordinary batches.
//
// Before the readiness report the refresh waits for it. The End-of-RIB waits for the
// report too, so a report that waited for this refresh would never come. Every other
// refresh stays in front of the report. After the report the End-of-RIB can still be
// missing for long, when an operator or a process sends it (manual-eor) or another fence
// owner still replays. The worker then asks for the BoRR again each second, and
// refreshRefusal says meanwhile why the refresh waits.
//
// RFC 7313 Section 4: "For a BGP speaker that supports the BGP Graceful Restart, it MUST NOT send a BoRR for an <AFI, SAFI> to a neighbor before it sends the EoR for the <AFI, SAFI> to the neighbor."
// Caller MUST hold d.mu.
func (d *selectedDispatch) postponeRefreshLocked(destination *selectedDestination, refresh *selectedRefreshRun, refusal error) bool {
	if refresh.phase != selectedRefreshBegin {
		return false
	}
	if !errors.Is(refusal, rpc.ErrEndOfRIBNotSent) {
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
