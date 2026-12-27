// Design: docs/guide/graceful-restart.md -- the engine ends a peer's retention.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.2, Procedures for the Receiving Speaker
// Overview: gr.go -- handleEvent delivers the event, runGRPlugin registers the settlement
// Related: validation_cleanup.go -- emitCleanup, the event each connection's stores apply
// Related: gr_state.go -- endCycle, expiryRunning and awaitExpiry
//
// The engine can decide that the paths a peer left retained go before any
// End-of-RIB or timer removes them: another AS answers at the address, or the
// import policy rejects them now. It emits bgp-gr/retention-ended, waits until
// this plugin applied it, and then has bgp-rib purge the stale paths itself, also
// when this plugin refused.
//
// So this plugin sends no RIB command for it. It drops its cycle, and it sends
// the validation-cleanup event of every connection that cycle retained, which
// bgp-rib does not send and without which bgp-adj-rib-in, bgp-rs, bgp-rr and
// bgp-rpki keep the rows.
//
// The event handler only records. A handler error would stay with the process
// for its lifetime (process.DrainEventsApplied) and refuse every later applied
// event, so a cleanup that a subscriber refuses is reported by the settlement,
// which the engine can ask for again.

package gr

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// endedPeersNamedMax bounds the peers one settlement's refusal names, so that the
// refusal fits its receipt (rpc.EventSettlementErrorBytesMax).
const endedPeersNamedMax = 16

// grEndedRetention is what the end of one peer's retention still owes: the
// connections whose cleanup is not applied, in the order they ended.
type grEndedRetention struct {
	peer        grPeer
	connections []grSource
}

// onRetentionEnded drops the retained cycle of the peer the event names and
// records the connections whose cleanup settleRetentionEnded owes. A peer with
// no cycle is recorded too, with no connection: a timer that claimed the cycle
// can still be sending its commands, and the settlement waits for it.
//
// It drops only what the ended connection stored. The new connection's OPEN
// arrived before this event, under the same owner.
// RFC 4724 Section 4.2.
// instanceForOwnerLocked locates the network instance that currently owns
// owner (by active GR cycle, expiry, caps, or earlier-retained state). Defaults
// to "" when no named instance holds owner. Caller MUST hold gp.mu.
func (gp *grPlugin) instanceForOwnerLocked(owner uint64) string {
	for inst, st := range gp.instances {
		if st == nil {
			continue
		}
		if st.state.hasOwner(owner) {
			return inst
		}
		if _, ok := st.peerCaps[owner]; ok {
			return inst
		}
		if _, ok := st.sentLLGRFamilies[owner]; ok {
			return inst
		}
		if _, ok := st.earlierRetained[owner]; ok {
			return inst
		}
	}
	return ""
}

func (gp *grPlugin) onRetentionEnded(envelope rpc.EventEnvelope) error {
	ended, err := retention.DecodeEnded(envelope)
	if err != nil {
		return err
	}
	gp.mu.Lock()
	inst := gp.instanceForOwnerLocked(ended.Owner())
	st := gp.ensureStateForInstanceLocked(inst)
	mgr := st.state
	gp.mu.Unlock()

	peer, err := newGRPeerInInstance(inst, ended.Address().String(), ended.Owner())
	if err != nil {
		return err
	}
	var retained []grSource
	if current, held := mgr.endCycle(peer); held {
		retained = gp.retainedConnections(current)
		gp.forgetEarlierRetained(current)
		gp.forgetConnectionCapabilities(current)
	}
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st = gp.ensureStateForInstanceLocked(inst)
	if st.endedRetention == nil {
		st.endedRetention = make(map[uint64]grEndedRetention)
	}
	owed := st.endedRetention[peer.owner]
	owed.peer = peer
	owed.connections = append(owed.connections, retained...)
	st.endedRetention[peer.owner] = owed
	return nil
}

func (gp *grPlugin) settleRetentionEnded(ctx context.Context) error {
	gp.mu.Lock()
	var ended []grPeer
	collect := func(st *grState) {
		for _, owner := range slices.Sorted(maps.Keys(st.endedRetention)) {
			ended = append(ended, st.endedRetention[owner].peer)
		}
	}
	collect(&gp.grState)
	if len(gp.instances) > 0 {
		for _, inst := range slices.Sorted(maps.Keys(gp.instances)) {
			if st := gp.instances[inst]; st != nil {
				collect(st)
			}
		}
	}
	gp.mu.Unlock()
	var first error
	var unsettled, expiring []grPeer
	settle := func(peer grPeer) {
		if err := gp.settleEndedPeer(ctx, peer); err != nil {
			unsettled = append(unsettled, peer)
			if first == nil {
				first = err
			}
		}
	}
	for _, peer := range ended {
		if gp.stateManagerFor(peer.networkInstance).expiryRunning(peer.owner) {
			expiring = append(expiring, peer)
			continue
		}
		settle(peer)
	}
	for _, peer := range expiring {
		settle(peer)
	}
	if len(unsettled) == 0 {
		return nil
	}
	// The receipt is bounded, so one cause stands for the rest.
	cause := errors.New(fitReportText(first.Error(), rpc.EventSettlementErrorBytesMax/2))
	return opererr.Wrap(cause, "The end of the Graceful Restart retention was not completed for "+namePeers(unsettled),
		"Routes can still be replayed to other peers, because a plugin that stores them did not drop them", "ze request quiesce")
}

// namePeers lists the addresses of peers, at most endedPeersNamedMax of them, and
// says how many it left out.
func namePeers(peers []grPeer) string {
	var names textbuf.Buffer
	for i, peer := range peers[:min(len(peers), endedPeersNamedMax)] {
		if i > 0 {
			names.Str(", ")
		}
		names.Str(peer.peer())
	}
	if len(peers) > endedPeersNamedMax {
		names.Str(" and ").Int(int64(len(peers) - endedPeersNamedMax)).Str(" more")
	}
	return names.String()
}

// settleEndedPeer waits for the timers of peer that are still sending their
// commands, then sends the cleanups recorded for it, in the order its
// connections ended. Each applied cleanup leaves the record.
func (gp *grPlugin) settleEndedPeer(ctx context.Context, peer grPeer) error {
	if err := gp.stateManagerFor(peer.networkInstance).awaitExpiry(ctx, peer.owner); err != nil {
		return err
	}
	gp.mu.Lock()
	var owed []grSource
	if st := gp.stateForInstanceLocked(peer.networkInstance); st != nil {
		owed = slices.Clone(st.endedRetention[peer.owner].connections)
	}
	gp.mu.Unlock()
	for _, source := range owed {
		var subject textbuf.Buffer
		subject.Str(retention.Namespace).Byte('/').Str(retention.EndedEventType).
			Str(" owner ").Uint(source.owner).Str(" connection ").Uint(source.connectionID)
		if err := gp.emitCleanup(ctx, source, nil, false, subject.String()); err != nil {
			return err
		}
		gp.forgetEndedConnection(source)
	}
	gp.mu.Lock()
	defer gp.mu.Unlock()
	if st := gp.stateForInstanceLocked(peer.networkInstance); st != nil {
		if len(st.endedRetention[peer.owner].connections) == 0 {
			delete(st.endedRetention, peer.owner)
		}
	}
	return nil
}

// forgetEndedConnection drops source, whose cleanup was applied, from the record
// of its peer. The peer can have been removed meanwhile, and its record with it
// (onPeerRemoved). Safe for concurrent use.
func (gp *grPlugin) forgetEndedConnection(source grSource) {
	gp.mu.Lock()
	defer gp.mu.Unlock()
	st := gp.stateForInstanceLocked(source.networkInstance)
	if st == nil {
		return
	}
	record, held := st.endedRetention[source.owner]
	if !held {
		return
	}
	record.connections = slices.DeleteFunc(record.connections, func(recorded grSource) bool { return recorded == source })
	st.endedRetention[source.owner] = record
}
