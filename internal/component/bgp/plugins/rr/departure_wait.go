// Design: docs/guide/route-reflection.md -- departure recovery on peer down
// Related: rr.go -- enqueueDeparture counts each departure it queues, sendPeerDown sends it
// Related: source_policy.go -- prepare waits for the source's departures
// Related: forward_gate.go -- waitSource, the output that goes before a departure

package rr

import (
	"context"
	"errors"
	"maps"
	"slices"
)

// departureWait is one source's departures queued or running: count of them,
// and idle, closed when the count returns to zero. Guarded by departureMu.
type departureWait struct {
	count int
	idle  chan struct{}
}

// departureBatch is what one DOWN of a source withdraws, and the clients that it was
// reflected to then.
type departureBatch struct {
	entries map[withdrawalKey]withdrawalInfo
	targets []peerTarget
}

// departureWork keeps the destinations captured on original DOWN separate
// from comparable withdrawalInfo values used by source-policy pins.
type departureWork struct {
	entries map[withdrawalKey]withdrawalInfo
	batches []departureBatch
}

// departureRequest is one command of a departure. Every client of the batch gets the same.
type departureRequest struct {
	command           string
	owner, generation uint64
}

// requests builds the commands of the batch, at most withdrawalBatchSize routes in each.
func (batch departureBatch) requests() []departureRequest {
	byGroup := make(map[withdrawalGroup][]string)
	for _, info := range batch.entries {
		group := withdrawalGroup{family: info.Family, wireForm: info.WireForm, addPath: info.AddPath, owner: info.SourceOwner, generation: info.Generation}
		byGroup[group] = append(byGroup[group], info.Prefix)
	}
	requests := make([]departureRequest, 0, len(byGroup))
	for group, prefixes := range byGroup {
		slices.Sort(prefixes)
		for part := range slices.Chunk(prefixes, withdrawalBatchSize) {
			requests = append(requests, departureRequest{command: group.command(part), owner: group.owner, generation: group.generation})
		}
	}
	return requests
}

// fencedLast returns the batches with the clients whose readiness report is still owed
// (awaitingSessionReady) taken out, and put behind the last batch. The engine answers for
// such a client only when its replay fence falls, or when the time of the request is over.
// It reads the flags once, so a client of several batches is on the same side in all of
// them and gets them in their order. It does not change batches.
func (rr *routeReflector) fencedLast(batches []departureBatch) []departureBatch {
	rr.mu.RLock()
	defer rr.mu.RUnlock()
	ordered := make([]departureBatch, 0, len(batches))
	var last []departureBatch
	for _, batch := range batches {
		ready := departureBatch{entries: batch.entries}
		fenced := departureBatch{entries: batch.entries}
		for _, target := range batch.targets {
			state := rr.peers[target.identity]
			if state != nil && state.awaitingSessionReady {
				fenced.targets = append(fenced.targets, target)
			} else {
				ready.targets = append(ready.targets, target)
			}
		}
		if len(ready.targets) > 0 {
			ordered = append(ordered, ready)
		}
		if len(fenced.targets) > 0 {
			last = append(last, fenced)
		}
	}
	return append(ordered, last...)
}

// sendDeparture runs one departure on a departure worker (sendPeerDown), then
// counts it done, waking a source-policy prepare waiting for the source.
//
// It waits first for the output that can carry a route of this source. An UPDATE in the
// lane of the source can hold a withdrawal that the inventory has applied already, so the
// departure does not name that route. The output of another source needs no wait: the engine
// elects what replaces a departed route from bgp-rib. That output can wait for the replay
// fence of one client, and every other client would keep the departed routes as long.
func (rr *routeReflector) sendDeparture(source peerIdentity, work departureWork) {
	ctx := rr.replayParent()
	err := rr.forwards.waitSource(ctx, source.owner)
	blocked := false
	if err == nil {
		err = rr.unsettledWork()
		blocked = err != nil
	}
	if err == nil {
		err = rr.retainSource(ctx, source)
	}
	if err != nil {
		blocked = true
	}
	if err == nil {
		err = rr.sendPeerDown(ctx, source, work)
	}
	if blocked {
		rr.mu.RLock()
		state := rr.peers[source]
		rr.mu.RUnlock()
		if state != nil {
			state.departureCall.Lock()
			rr.mu.Lock()
			if state.departureOwed == nil {
				held := work
				state.departureOwed = &held
			} else {
				if state.departureOwed.entries == nil {
					state.departureOwed.entries = make(map[withdrawalKey]withdrawalInfo)
				}
				maps.Copy(state.departureOwed.entries, work.entries)
				state.departureOwed.batches = append(state.departureOwed.batches, work.batches...)
			}
			rr.mu.Unlock()
			state.departureCall.Unlock()
		}
	}
	if err != nil {
		rr.reportUpdateFailure(source.address.String(), "original source departure", err)
	}
	if err == nil {
		rr.withdrawalMu.Lock()
		entries := rr.withdrawals[source.address.String()]
		for key, closed := range work.entries {
			if current, present := entries[key]; present {
				if current == closed {
					delete(entries, key)
				}
			}
		}
		if len(entries) == 0 {
			delete(rr.withdrawals, source.address.String())
		}
		rr.withdrawalMu.Unlock()
		err = rr.releaseEndedSource(ctx, source)
		if err != nil {
			rr.reportUpdateFailure(source.address.String(), "normal DOWN lease release", err)
		}
	}
	rr.departureMu.Lock()
	defer rr.departureMu.Unlock()
	wait := rr.departing[source]
	if wait == nil {
		return
	}
	wait.count--
	if wait.count > 0 {
		return
	}
	close(wait.idle)
	delete(rr.departing, source)
}

// awaitDepartures returns once no departure of source is queued or running,
// so a source-policy prepare pins the source's routes behind every departure
// recovery the reflector already owed. It refuses when ctx ends first.
func (rr *routeReflector) awaitDepartures(ctx context.Context, owner uint64) error {
	rr.departureMu.Lock()
	pending := make(map[peerIdentity]<-chan struct{})
	for source, wait := range rr.departing {
		if source.owner == owner {
			pending[source] = wait.idle
		}
	}
	rr.departureMu.Unlock()
	for source, idle := range pending {
		select {
		case <-idle:
		case <-ctx.Done():
			return errors.New("bgp-rr: source " + source.address.String() + ": departure recovery in flight did not reach the engine before the source-policy deadline: " + ctx.Err().Error())
		}
	}
	return nil
}
