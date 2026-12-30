// Design: docs/architecture/plugin/rib-storage-design.md -- one validation lane for each client
// Related: validation.go -- the relay of one change to one client, and the settlement
// Related: forward_queue.go -- the lanes of live forwards, one for each source
package rr

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

const (
	// The pause of a lane that still owes a change, before it wakes itself. It doubles
	// from pass to pass. A relay to a slow client takes up to validationRelayTimeout.
	validationPauseMin = time.Second
	validationPauseMax = 30 * time.Second
)

// validationQueue holds the validation changes that some client is still owed. They
// are held once for all clients: each lane has only its place in them, so a slow
// client of a large table costs no second copy of it. Safe for concurrent use.
type validationQueue struct {
	// ctx ends every relay when the plugin stops.
	ctx context.Context
	mu  sync.Mutex // Guards the fields below and the marked fields of each lane.
	// stopped refuses new lanes, so that workers can be waited for.
	stopped bool
	// changes is in the order of arrival. An entry is dead once latest names a later
	// one of the same route. A relay reads the current state, so one relay for the
	// last change answers the earlier ones too.
	changes []validationChange
	latest  map[ribevents.ValidationRoute]uint64
	last    uint64 // The number of the newest change.
	lanes   map[peerIdentity]*validationLane
	workers sync.WaitGroup
}

// validationChange is one changed route. Numbers start at 1. Number zero is a route
// that a lane owes from an earlier pass.
type validationChange struct {
	route  ribevents.ValidationRoute
	number uint64
}

// validationLane relays the changes of one client session, one after the other. Its
// worker starts with the first change after the session came up and ends with the
// session (endValidationLane) or the plugin.
type validationLane struct {
	target peerTarget
	wake   chan struct{} // Holds at most one signal.
	quit   chan struct{} // Closed when the session is over.
	ended  chan struct{} // Closed when the worker returned.

	// The mu of the queue guards the fields below.
	passed uint64 // Every change up to this number was relayed or is in owed.
	owed   map[ribevents.ValidationRoute]struct{}
	failed error // The first failure of the last pass, nil after a pass without one.
	retry  bool  // Asks for a pass although the last one failed.
	// settles are closed after the pass that follows them.
	settles []chan struct{}
}

func (lane *validationLane) signal() {
	select {
	case lane.wake <- struct{}{}:
	default:
		// The signal that waits already covers this work.
	}
}

// over reports whether the session of the lane has ended.
func (lane *validationLane) over() bool {
	select {
	case <-lane.quit:
		return true
	default:
		return false
	}
}

// startLanesLocked gives each client that is up a lane. The caller MUST hold q.mu
// across the read of the clients: a session that ends sets its state first and removes
// its lane after, so no lane can start for a session that is over.
func (rr *routeReflector) startLanesLocked(q *validationQueue) {
	if q.stopped {
		return
	}
	for _, target := range rr.targets(peerIdentity{}, family.Family{}) {
		if q.lanes[target.identity] == nil {
			rr.startLaneLocked(q, target)
		}
	}
}

func (rr *routeReflector) startLaneLocked(q *validationQueue, target peerTarget) {
	lane := &validationLane{target: target, wake: make(chan struct{}, 1), quit: make(chan struct{}), ended: make(chan struct{}),
		passed: q.last, owed: make(map[ribevents.ValidationRoute]struct{})}
	q.lanes[target.identity] = lane
	q.workers.Add(1)
	go rr.runValidationLane(q, lane)
}

// endValidationLane ends the lane of a client whose session is over. The caller MUST
// have marked the session as down before. It does not wait: a relay that is with the
// engine ends there with the session, and the forward gate still counts it.
func (rr *routeReflector) endValidationLane(client peerIdentity) {
	q := rr.validation
	if q == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	lane := q.lanes[client]
	if lane == nil {
		return
	}
	delete(q.lanes, client)
	close(lane.quit)
	q.trimLocked()
}

// runValidationLane is the worker of one lane. While the lane owes a change it wakes
// itself after a pause, because a quiet network brings nothing else that asks again. A
// new change, a settlement or the end of the client's replay asks at once.
func (rr *routeReflector) runValidationLane(q *validationQueue, lane *validationLane) {
	defer q.workers.Done()
	defer close(lane.ended)
	pause := validationPauseMin
	again := time.NewTimer(pause)
	defer again.Stop()
	again.Stop() // Nothing is owed yet.
	// The loop ends with the session or the plugin.
	for {
		wokeItself := false
		select {
		case <-q.ctx.Done():
			return
		case <-lane.quit:
			return
		case <-lane.wake:
		case <-again.C:
			wokeItself = true
		}
		q.mu.Lock()
		settles := lane.settles
		lane.settles = nil
		due := lane.failed == nil || lane.retry || wokeItself
		lane.retry = false
		q.mu.Unlock()
		if due {
			if rr.passLane(q, lane, wokeItself) {
				pause = validationPauseMin
				again.Stop()
			} else {
				again.Reset(pause)
				pause = min(pause*2, validationPauseMax)
			}
		}
		for _, settle := range settles {
			close(settle)
		}
	}
}

// passLane relays what the lane owes and then every change that was queued when it
// started. A change that fails stays owed, and the next ones still go out. A relay that
// ran out of time ends the pass, because each of the others would wait as long.
//
// It relays nothing while the outcome of a write is unknown (unsettledWork).
//
// It reports whether nothing is left to repeat. wokeItself says that nothing asked for
// this pass: its failure was raised before, so it is only logged.
func (rr *routeReflector) passLane(q *validationQueue, lane *validationLane, wokeItself bool) bool {
	if rr.unsettledWork() != nil {
		return !q.owes(lane)
	}
	q.mu.Lock()
	again := slices.Collect(maps.Keys(lane.owed))
	end := q.last
	q.mu.Unlock()
	var failed error
	failures := 0
	for {
		change, found := q.take(lane, &again, end)
		if !found {
			break
		}
		err := rr.relayValidationChange(q.ctx, lane.target, change.route)
		if q.ctx.Err() != nil {
			return false // The worker ends.
		}
		if lane.over() {
			return false // The worker ends.
		}
		if err != nil {
			failures++
			if failed == nil {
				failed = err
			}
			if isValidationTimeout(err) {
				break
			}
		}
		q.note(lane, change, err)
	}
	q.mu.Lock()
	lane.failed = failed
	q.trimLocked()
	q.mu.Unlock()
	if failed != nil {
		client := lane.target.identity.address.String()
		if wokeItself {
			logger().Warn("bgp-rr: validation changes for this peer are still not relayed and are tried again",
				"code", codeDoctorBGPValidationRelayFailed, "target", client, "count", failures, "error", failed, "fix", peerDetailFix(client))
		} else {
			rr.reportValidationRelayFailed(client, failures, failed)
		}
		return false
	}
	return true
}

// owes reports whether the lane holds a change that it has not relayed.
func (q *validationQueue) owes(lane *validationLane) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(lane.owed) > 0 {
		return true
	}
	return lane.passed < q.last
}

// take returns the next change of a pass: first those of again, then the queued ones
// up to end. With none left it moves the lane to end.
func (q *validationQueue) take(lane *validationLane, again *[]ribevents.ValidationRoute, end uint64) (validationChange, bool) {
	if len(*again) > 0 {
		route := (*again)[0]
		*again = (*again)[1:]
		return validationChange{route: route}, true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, change := range q.changes[q.indexLocked(lane.passed+1):] {
		if change.number > end {
			break
		}
		if q.latest[change.route] == change.number {
			return change, true
		}
	}
	lane.passed = end
	return validationChange{}, false
}

// note records the answer to one relay of the lane.
func (q *validationQueue) note(lane *validationLane, change validationChange, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if change.number != 0 {
		lane.passed = change.number
	}
	if err == nil {
		delete(lane.owed, change.route)
		return
	}
	lane.owed[change.route] = struct{}{}
}

// failures returns the failure of the last pass of each client that had one.
func (q *validationQueue) failures() map[peerIdentity]error {
	q.mu.Lock()
	defer q.mu.Unlock()
	failures := make(map[peerIdentity]error)
	for client, lane := range q.lanes {
		if lane.failed != nil {
			failures[client] = lane.failed
		}
	}
	return failures
}

// addLocked queues routes for every lane. It drops the dead entries once they are the
// larger part, so the queue is bounded by the routes that changed. MUST hold mu.
func (q *validationQueue) addLocked(routes []ribevents.ValidationRoute) {
	for _, route := range routes {
		q.last++
		q.latest[route] = q.last
		q.changes = append(q.changes, validationChange{route: route, number: q.last})
	}
	if len(q.changes) > 2*len(q.latest) {
		q.changes = slices.DeleteFunc(q.changes, func(change validationChange) bool {
			return q.latest[change.route] != change.number
		})
	}
	q.trimLocked()
}

// trimLocked drops the changes that every lane has passed. MUST hold mu.
func (q *validationQueue) trimLocked() {
	passed := q.last
	for _, lane := range q.lanes {
		passed = min(passed, lane.passed)
	}
	count := q.indexLocked(passed + 1)
	for _, change := range q.changes[:count] {
		if q.latest[change.route] == change.number {
			delete(q.latest, change.route)
		}
	}
	q.changes = slices.Delete(q.changes, 0, count)
}

// indexLocked returns the place of the first change with number or a later one. MUST
// hold mu.
func (q *validationQueue) indexLocked(number uint64) int {
	index, _ := slices.BinarySearchFunc(q.changes, number, func(change validationChange, number uint64) int {
		return cmp.Compare(change.number, number)
	})
	return index
}
