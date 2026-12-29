// Design: docs/architecture/core-design.md -- the retained routes a post-commit export pass judges
// Related: policy_reload.go -- replayNonSelectedRoutes, which reads the pages relayed here
// Related: reactor_readvertise.go -- runExplicitReadvertisePass, the other pass that walks here
// Related: relay_bound.go -- the bound request a retained source needs
// Related: source_receipt.go -- the leases that say which ended sources a process retains
package reactor

import (
	"context"
	"errors"
	"fmt"
	"net/netip"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var (
	errPolicyReloadNoDeadline = errors.New("stored route pass: relaying a retained route needs a pass with a deadline")
	errPolicyReloadNoOwner    = errors.New("stored route pass: the replaying process does not run, so it retains no source")
)

// policyReloadSource says what admits the relay of a stored route. A source
// only moves down this list: a receipt names one session, which never becomes
// live again, and a lease that ended is never restored.
type policyReloadSource uint8

const (
	// policyReloadLive is a source with its session up. A route that names no
	// valid source counts as live, so the relay refuses it as a failure.
	policyReloadLive policyReloadSource = iota + 1
	// policyReloadRetained is an ended session the replaying process retains.
	policyReloadRetained
	// policyReloadEnded is an ended session no lease of that process admits.
	policyReloadEnded
)

// policyReloadWalk relays the routes one replaying process offers a destination
// after its export policy changed, or after an interface or neighbor change
// altered its next hop (runExplicitReadvertisePass). replay names which of the
// two, and so what the final writer does with a route the destination holds. It
// lives for one pass and one process. Not safe for concurrent use.
type policyReloadWalk struct {
	peer        *Peer
	session     *Session
	adapter     *reactorAPIAdapter
	instance    string
	destination netip.Addr
	sender      plugin.Sender
	replay      relayReplay
}

// relay offers routes in their order, as runs of one source state. A run of
// live sources takes the unbound relay. A run of retained ones is one bound
// request under ctx, which MUST have a deadline. A route whose source ended and
// is not retained is left out, and the walk goes on. relayed, when non-nil,
// receives each run that was relayed, never a route left out.
//
// A source can end, or its lease can, at any point of a relay. So after a
// refusal the states are asked again. When one moved, the run is cut again and
// relayed in its new state. What it already wrote is not written twice by a
// policy reload (fwdRelayPolicyReload); an interface re-advertisement can write
// it again unchanged (fwdRelayReadvertise). Any other refusal ends the walk, as
// do the end of the destination's session and the end of ctx.
func (w *policyReloadWalk) relay(ctx context.Context, routes []rpc.StoredRoute, relayed func([]rpc.StoredRoute)) error {
	// A source moves at most twice, which bounds the refusals a move explains.
	moves := 2 * len(routes)
	for start := 0; start < len(routes); {
		if err := w.current(ctx); err != nil {
			return err
		}
		state, count := w.run(routes[start:])
		run := routes[start : start+count]
		if state == policyReloadEnded {
			fwdLogger().Debug("stored route pass: source session ended and is not retained, route left out",
				"source", run[0].SourcePeer, "destination", w.destination, "routes", count)
			start += count
			continue
		}
		if err := w.relayRun(ctx, run, state); err != nil {
			if ended := w.current(ctx); ended != nil {
				return ended
			}
			if !w.moved(run, state) {
				return err
			}
			if moves == 0 {
				return err
			}
			moves--
			continue
		}
		if relayed != nil {
			relayed(run)
		}
		start += count
	}
	return nil
}

// current refuses a pass that is out of time or whose destination session ended.
func (w *policyReloadWalk) current(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("stored route pass: %w", err)
	}
	if w.peer.currentSession() != w.session {
		return errRecoveryDestinationClosed
	}
	if w.session.tearingDown.Load() {
		return errRecoveryDestinationClosed
	}
	return nil
}

// run reports the state of the first route and how many leading routes share
// it. Neighbors of one source are asked for once. routes MUST NOT be empty.
func (w *policyReloadWalk) run(routes []rpc.StoredRoute) (policyReloadSource, int) {
	state := w.sourceState(&routes[0])
	count := 1
	for count < len(routes) {
		route, previous := &routes[count], &routes[count-1]
		sameSource := route.SourceReceipt == previous.SourceReceipt && route.SourceOwner == previous.SourceOwner
		if !sameSource && w.sourceState(route) != state {
			break
		}
		count++
	}
	return state, count
}

// moved reports whether a source of run has left state since run was cut.
func (w *policyReloadWalk) moved(run []rpc.StoredRoute, state policyReloadSource) bool {
	for i := range run {
		if w.sourceState(&run[i]) != state {
			return true
		}
	}
	return false
}

func (w *policyReloadWalk) sourceState(route *rpc.StoredRoute) policyReloadSource {
	if !sourceReceipts.sessionEnded(route.SourceReceipt, route.SourceOwner) {
		return policyReloadLive
	}
	owner, err := w.leaseOwner()
	if err != nil {
		return policyReloadEnded
	}
	if !sourceReceipts.retains(route.SourceReceipt, route.SourceOwner, owner) {
		return policyReloadEnded
	}
	return policyReloadRetained
}

// leaseOwner answers the running process that replays, the holder of the leases
// that count here. An error means it can hold none.
func (w *policyReloadWalk) leaseOwner() (plugin.SelectedOwner, error) {
	name, named := w.sender.Issuer()
	if !named {
		return plugin.SelectedOwner{}, errPolicyReloadNoOwner
	}
	manager := w.adapter.r.api.ProcessManager()
	if manager == nil {
		return plugin.SelectedOwner{}, errPolicyReloadNoOwner
	}
	process := manager.Get(name)
	if process == nil {
		return plugin.SelectedOwner{}, errPolicyReloadNoOwner
	}
	return process.SelectedOwner()
}

func (w *policyReloadWalk) relayRun(ctx context.Context, run []rpc.StoredRoute, state policyReloadSource) error {
	if state == policyReloadLive {
		return w.adapter.relayLiveRun(w.instance, w.destination, run, w.sender, w.replay)
	}
	owner, err := w.leaseOwner()
	if err != nil {
		return err
	}
	sender, err := w.sender.WithDestination(w.peer.sourceOwner, w.session.initialReplay.Load())
	if err != nil {
		return err
	}
	return w.adapter.relayRetainedRun(ctx, w.instance, w.destination, run, sender, owner, w.replay)
}

// relayRetainedRun is relayLiveRun for routes whose source session ended:
// owner's retained lease admits each of them. sender MUST name the destination
// session, and ctx MUST have a deadline, because the call returns only after the
// destination's writer took the routes.
func (a *reactorAPIAdapter) relayRetainedRun(ctx context.Context, instance string, destination netip.Addr, routes []rpc.StoredRoute, sender plugin.Sender, owner plugin.SelectedOwner, replay relayReplay) error {
	if _, bounded := ctx.Deadline(); !bounded {
		return errPolicyReloadNoDeadline
	}
	request, err := newBoundForwardRequest(ctx, sender, owner)
	if err != nil {
		return err
	}
	request.batchManaged = true
	defer request.closeFlushContext()
	return a.relayStoredRoutesAsInInstance(ctx, instance, destination, routes, sender, request, replay)
}

// sessionEnded reports whether the session receipt id names, of the peer owner,
// has ended. A pair this store never issued answers false: its route is relayed
// as a live one, and the relay refuses it. Safe for concurrent use.
func (store *sourceReceiptStore) sessionEnded(id, owner uint64) bool {
	// refuse-by-default: guards policyReloadWalk.sourceState -- a route with no receipt is relayed as live, and the relay refuses it
	if id == 0 {
		return false
	}
	// refuse-by-default: guards policyReloadWalk.sourceState -- a route with no source owner is relayed as live, and the relay refuses it
	if owner == 0 {
		return false
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[id]
	if record == nil {
		// Released: its delivery ended and no lease holds it.
		return id <= store.next
	}
	// refuse-by-default: guards policyReloadWalk.sourceState -- a receipt of another peer is relayed as live, and the relay refuses it
	if record.facts.peerOwner != owner {
		return false
	}
	source := &record.facts.source
	return !forwardSourceCurrent(source.info.peer, source.generation)
}

// retains reports whether holder has a retained, current lease on the session
// receipt id names, of the peer owner. It grants nothing: the relay and the
// final write check the lease again. Safe for concurrent use.
func (store *sourceReceiptStore) retains(id, owner uint64, holder plugin.SelectedOwner) bool {
	store.mu.Lock()
	defer store.mu.Unlock()
	record := store.entries[id]
	// refuse-by-default: guards policyReloadWalk.sourceState -- a released session has no lease, so its route is left out
	if record == nil {
		return false
	}
	// refuse-by-default: guards policyReloadWalk.sourceState -- a lease on another peer's session admits no route of this one
	if record.facts.peerOwner != owner {
		return false
	}
	// refuse-by-default: guards policyReloadWalk.sourceState -- a removed or stopped peer's routes are no longer retained, whatever lease is left
	if record.facts.source.info.peer.stopping.Load() {
		return false
	}
	lease := record.leases[holder]
	// refuse-by-default: guards policyReloadWalk.sourceState -- the replaying process holds no lease, so the route is left out
	if lease == nil {
		return false
	}
	// refuse-by-default: guards policyReloadWalk.sourceState -- a revoked lease, or one of a stopped process, admits nothing
	if lease.current() != nil {
		return false
	}
	return lease.retained
}
