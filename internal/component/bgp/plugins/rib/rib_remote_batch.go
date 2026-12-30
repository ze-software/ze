// Design: docs/architecture/forked-route-install.md -- one event sends its routes together
// Related: rib_remote.go -- the installs, removes and next-hop questions a batch orders
// Related: rib_bestchange.go -- electRoute and publishBestChanges
// Related: rib_selected_refresh.go -- sendBatch waits for the installs of what it sends

package rib

import (
	"net/netip"
	"slices"
	"sync"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/routeinstall"
)

// forkedBatchRoutesMax bounds what one instance holds back during a batch: the
// routes the engine does not have yet, and the best changes that wait for them.
const forkedBatchRoutesMax = 1024

// forkedBatches holds back the engine requests of a forked bgp-rib while one
// event or one reselection elects its routes. Outside a batch each route leaves
// at once. All instances of a plugin share one value, because an election in one
// can import the route into another. Safe for concurrent use.
//
// Work of another goroutine that runs meanwhile is held back too, until it
// publishes or a batch ends. mu is a leaf lock.
type forkedBatches struct {
	mu      sync.Mutex
	open    int
	waiting map[forkedSender]struct{}
}

// forkedSender sends what it held back, and returns when the engine has it.
// Implementations MUST be comparable: they key forkedBatches.waiting.
type forkedSender interface {
	sendForked()
}

// forkedSinkSender is the sink of an instance that runs no BGP.
type forkedSinkSender struct {
	sink *routeinstall.Sink
}

func (s forkedSinkSender) sendForked() { s.sink.Flush() }

// hold answers true while a batch runs, whose end then sends for s. The caller
// MUST send at once when the answer is false.
func (b *forkedBatches) hold(s forkedSender) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.open == 0 {
		return false
	}
	if b.waiting == nil {
		b.waiting = make(map[forkedSender]struct{})
	}
	b.waiting[s] = struct{}{}
	return true
}

// forkedBatch is one running batch. One goroutine owns it.
type forkedBatch struct {
	batches *forkedBatches
	ended   bool
}

// beginForkedBatch returns nil when this RIB writes its Loc-RIB directly, and end
// accepts nil. The caller MUST call end on every path after it, and before it
// reports the event as processed.
func (r *RIBManager) beginForkedBatch() *forkedBatch {
	if r.forkRIB == nil {
		return nil
	}
	if r.forkBatches == nil {
		return nil
	}
	r.forkBatches.mu.Lock()
	r.forkBatches.open++
	r.forkBatches.mu.Unlock()
	return &forkedBatch{batches: r.forkBatches}
}

// end sends what the batch held back in every instance, and returns when the
// engine has it. A second call does nothing.
// Caller MUST NOT hold peerMu or a shard lock.
func (b *forkedBatch) end() {
	if b == nil {
		return
	}
	if b.ended {
		return
	}
	b.ended = true
	b.batches.mu.Lock()
	b.batches.open--
	senders := make([]forkedSender, 0, len(b.batches.waiting))
	for sender := range b.batches.waiting {
		senders = append(senders, sender)
	}
	if b.batches.open == 0 {
		// Another batch that still runs sends for its own routes, and sending
		// twice costs nothing.
		clear(b.batches.waiting)
	}
	b.batches.mu.Unlock()
	for _, sender := range senders {
		sender.sendForked()
	}
}

// forkedChanges is a run of best changes of one family that wait for their
// installs.
type forkedChanges struct {
	fam     family.Family
	changes []bestChangeEntry
}

// publishElected is publishBestChanges for a loop that elects many routes: in a
// batch the change waits, and leaves together with the others in election order.
// Caller MUST release the RIB locks first.
func (r *RIBManager) publishElected(changes []bestChangeEntry, fam family.Family) {
	remote := r.forkRIB
	if remote == nil {
		r.publishBestChanges(changes, fam)
		return
	}
	waiting := remote.queueChanges(changes, fam)
	if waiting < forkedBatchRoutesMax && r.forkBatches.hold(r) {
		return
	}
	r.sendForked()
}

// queueChanges adds changes behind the ones that wait, and answers how many wait.
func (remote *remoteRIB) queueChanges(changes []bestChangeEntry, fam family.Family) int {
	remote.mu.Lock()
	defer remote.mu.Unlock()
	if last := len(remote.changes) - 1; last >= 0 && remote.changes[last].fam == fam {
		remote.changes[last].changes = append(remote.changes[last].changes, changes...)
	} else {
		remote.changes = append(remote.changes, forkedChanges{fam: fam, changes: slices.Clone(changes)})
	}
	waiting := 0
	for i := range remote.changes {
		waiting += len(remote.changes[i].changes)
	}
	return waiting
}

// sendForked sends the routes this RIB holds back and then the best changes that
// wait for them. publishMu keeps the changes of concurrent callers in the order
// they were queued.
//
// The changes are taken before the routes are sent: one that is queued meanwhile
// may name a route this flush does not carry.
func (r *RIBManager) sendForked() {
	remote := r.forkRIB
	if remote == nil {
		return
	}
	remote.publishMu.Lock()
	defer remote.publishMu.Unlock()
	remote.mu.Lock()
	changes := remote.changes
	remote.changes = nil
	remote.mu.Unlock()
	remote.sendRoutes()
	for i := range changes {
		r.emitBestChanges(changes[i].changes, changes[i].fam)
	}
}

// sendForkedRoutes makes the engine hold every route this RIB selected before the
// call. It does nothing for a RIB that writes its Loc-RIB directly.
func (r *RIBManager) sendForkedRoutes() {
	if remote := r.forkRIB; remote != nil {
		remote.sendRoutes()
	}
}

// sendFullForkedRoutes keeps a long batch within forkedBatchRoutesMax. Caller
// MUST NOT hold a shard lock, so that no reader of the shard waits for it.
func (r *RIBManager) sendFullForkedRoutes() {
	remote := r.forkRIB
	if remote == nil {
		return
	}
	remote.mu.Lock()
	full := len(remote.unsent) >= forkedBatchRoutesMax
	remote.mu.Unlock()
	if full {
		remote.sendRoutes()
	}
}

// holdForkedRoute sends the route change just buffered, or leaves it to the
// running batch. The selected output is told first: the caller commits the route
// to it next, and its worker can send that before the batch ends.
//
// RFC 4271 Section 9.1.3: the route is in the Routing Table before a peer is
// sent it.
func (r *RIBManager) holdForkedRoute() {
	if !r.forkBatches.hold(r) {
		r.sendForkedRoutes()
		return
	}
	if d := r.selectedDispatch; d != nil {
		d.installs.Store(r)
	}
}

// sendRoutes returns when the engine has every route buffered before the call,
// also when another goroutine is sending it. Caller MUST NOT hold remote.mu.
func (remote *remoteRIB) sendRoutes() {
	remote.sendMu.Lock()
	defer remote.sendMu.Unlock()
	remote.mu.Lock()
	sent := len(remote.unsent)
	remote.mu.Unlock()
	if sent == 0 {
		return
	}
	// A failed flush closes the client and the engine withdraws every route this
	// plugin owns, so counting the routes as sent cannot hide one it lacks.
	remote.sink.Flush()
	remote.mu.Lock()
	defer remote.mu.Unlock()
	remote.unsent = slices.Delete(remote.unsent, 0, sent)
}

// noteUnsentLocked records that the route for prefix changed and the engine was
// not told yet, and forgets the next-hop answers the change can alter.
// Caller MUST hold remote.mu.
func (remote *remoteRIB) noteUnsentLocked(prefix netip.Prefix) {
	remote.unsent = append(remote.unsent, prefix)
	if remote.costHosts == nil {
		return
	}
	for _, host := range slices.Collect(remote.costHosts.Subnets(prefix)) {
		addr := host.Addr()
		delete(remote.costs, addr)
		delete(remote.prospective, sharedMetricKey(addr))
		if addr.Is4() {
			mapped := netip.AddrFrom16(addr.As16())
			delete(remote.costs, mapped)
			delete(remote.prospective, sharedMetricKey(mapped))
		}
		remote.costHosts.Delete(host)
	}
}
