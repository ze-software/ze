// Design: docs/architecture/plugin/rib-storage-design.md -- an aggregate a peer was not sent is offered again
// Related: aggregate_peers.go -- decides which peers are owed an aggregate, and records them as holders
// Related: aggregate_standing.go -- the learned route such a peer keeps meanwhile
// Related: rib_source_shutdown.go -- startRIBWorkers runs the worker
// Related: rib_selected_policy.go -- a changed export policy calls offerRefusedAggregates

package rib

import (
	"context"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/family"
)

// aggregateRetryDelay is how long an announcement that failed waits before it is
// sent again. An attempt can itself take 10 seconds (updateRouteRequest), so a
// peer that answers nothing is not asked without a pause.
const aggregateRetryDelay = 30 * time.Second

// aggregateDeliveryState is how the last announcement to one holder ended.
type aggregateDeliveryState uint8

const (
	// aggregateDeliverySent: nothing is owed. The announcement was accepted, or
	// it is on its way.
	aggregateDeliverySent aggregateDeliveryState = iota
	// aggregateDeliveryFailed: it ended in an error and is owed again at retryAt.
	aggregateDeliveryFailed
	// aggregateDeliveryRefused: the peer's writer cannot send this route. A
	// changed route, a changed export policy or a new session can end that, and
	// time alone cannot.
	aggregateDeliveryRefused
)

// aggregateDelivery is what one holder of an aggregate is still owed.
type aggregateDelivery struct {
	state   aggregateDeliveryState
	retryAt time.Time
}

// aggregateFamily is the unicast family of an aggregate's prefix.
func aggregateFamily(prefix netip.Prefix) family.Family {
	if prefix.Addr().Is6() {
		return family.IPv6Unicast
	}
	return family.IPv4Unicast
}

// aggregateDestination names one peer and one aggregate to the dispatcher. It
// answers false for an address the dispatcher cannot hold.
func aggregateDestination(prefix netip.Prefix, target aggregateSend) (originScope, advertiseKey, bool) {
	peer, err := netip.ParseAddr(target.addr)
	return originScope{peer: peer, owner: target.owner}, advertiseKey{family: aggregateFamily(prefix), prefix: prefix}, err == nil
}

// announceAggregateToPeer sends one announcement and records how it ended. A
// peer that was not sent the aggregate gets the learned route of the prefix
// back, and the aggregate again later. When ctx ended, nothing is recorded: the
// session is over or the plugin stops, and the next session is sent every aggregate.
// Caller MUST NOT hold aggregateMu or peerMu.
func (r *RIBManager) announceAggregateToPeer(ctx context.Context, prefix netip.Prefix, target aggregateSend, cmd string) {
	delivery := aggregateDelivery{state: aggregateDeliverySent}
	if !r.sendAggregateCommand(ctx, target.addr, cmd) {
		if ctx.Err() != nil {
			return
		}
		delivery = aggregateDelivery{state: aggregateDeliveryFailed, retryAt: r.deferClock().Now().Add(aggregateRetryDelay)}
		if scope, key, ok := aggregateDestination(prefix, target); ok {
			if r.selectedDispatch.noteAggregateNotSent(scope, key) {
				delivery = aggregateDelivery{state: aggregateDeliveryRefused}
			}
		}
	}
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	if _, holds := r.aggregateHolders[prefix][target.owner]; !holds {
		return // It was withdrawn, or the peer removed, while the command ran.
	}
	r.aggregateHolders[prefix][target.owner] = delivery
	if delivery.state == aggregateDeliveryFailed {
		r.wakeAggregateRetriesLocked()
	}
}

// dropAggregateRetry notes that a peer about to be withdrawn from is owed no
// announcement. While the aggregate is active the peer is one it is withheld
// from, so it loses the learned route it kept. When the aggregate goes, the peer
// keeps that route: it is about to be offered to every peer.
// Caller MUST NOT hold aggregateMu.
func (r *RIBManager) dropAggregateRetry(prefix netip.Prefix, target aggregateSend) {
	r.aggregateMu.Lock()
	if _, holds := r.aggregateHolders[prefix][target.owner]; holds {
		r.aggregateHolders[prefix][target.owner] = aggregateDelivery{state: aggregateDeliverySent}
	}
	active := r.activeAggregates[prefix] != nil
	r.aggregateMu.Unlock()
	if !active {
		return
	}
	if scope, key, ok := aggregateDestination(prefix, target); ok {
		r.selectedDispatch.dropAggregateUnsent(scope, key)
	}
}

// offerRefusedAggregates makes every aggregate the writer of peer refused due
// now. The peer's export policy changed, and the new one can allow it.
// Caller MUST NOT hold aggregateMu or peerMu.
func (r *RIBManager) offerRefusedAggregates(peer netip.Addr) {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	due := false
	for _, owners := range r.aggregateHolders {
		for owner, delivery := range owners {
			if delivery.state != aggregateDeliveryRefused {
				continue
			}
			meta := r.peerMeta[owner]
			if meta == nil {
				continue
			}
			if meta.Address != peer {
				continue
			}
			owners[owner] = aggregateDelivery{state: aggregateDeliveryFailed}
			due = true
		}
	}
	if due {
		r.wakeAggregateRetriesLocked()
	}
}

// wakeAggregateRetriesLocked tells the worker that a delivery is owed. It never
// blocks: a wake already waiting covers this one too.
// Caller MUST hold aggregateMu.
func (r *RIBManager) wakeAggregateRetriesLocked() {
	select {
	case r.aggregateRetryWake <- struct{}{}:
	default:
	}
}

// aggregateRetry is one announcement that is due again.
type aggregateRetry struct {
	prefix netip.Prefix
	target aggregateSend
}

// dueAggregateRetries lists the announcements due at now and, when others wait,
// the time of the next one. A peer that is down is left out: its next session is
// sent every aggregate (replayAggregatesToPeer).
// Lock order: aggregateMu, then peerMu.
func (r *RIBManager) dueAggregateRetries(now time.Time) (due []aggregateRetry, next time.Time) {
	r.aggregateMu.Lock()
	defer r.aggregateMu.Unlock()
	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	for prefix, owners := range r.aggregateHolders {
		for owner, delivery := range owners {
			if delivery.state != aggregateDeliveryFailed {
				continue
			}
			meta := r.peerMeta[owner]
			if meta == nil {
				continue
			}
			if !r.peerUp[owner] {
				continue
			}
			if !delivery.retryAt.After(now) {
				due = append(due, aggregateRetry{prefix: prefix, target: aggregateSend{owner: owner, addr: meta.Address.String()}})
				continue
			}
			if next.IsZero() || delivery.retryAt.Before(next) {
				next = delivery.retryAt
			}
		}
	}
	return due, next
}

// retryAggregates sends what is due, and answers when the next announcement is,
// the zero time when none waits. Each one is decided again first, so a peer that
// is no longer owed the aggregate is withdrawn from instead.
// Caller MUST NOT hold aggregatePublishMu, aggregateMu or peerMu.
func (r *RIBManager) retryAggregates(ctx context.Context) time.Time {
	for {
		due, next := r.dueAggregateRetries(r.deferClock().Now())
		if len(due) == 0 {
			return next
		}
		for i := range due {
			if ctx.Err() != nil {
				return time.Time{} // The plugin is stopping.
			}
			r.replayAggregateToPeer(ctx, due[i].prefix, due[i].target)
		}
	}
}

// runAggregateRetries sends the announcements that failed again. It is a worker
// of its own because an attempt waits for the peer, and a recomputation that
// waited there would hold up every aggregate. It answers the postponed route
// refreshes too (rib_refresh_postponed.go), which wait for the engine the same way.
func (r *RIBManager) runAggregateRetries(ctx context.Context) {
	if r.plugin == nil {
		return
	}
	// The first pass below reads what was recorded before the channel existed.
	wake := make(chan struct{}, 1)
	r.aggregateMu.Lock()
	r.aggregateRetryWake = wake
	r.aggregateMu.Unlock()

	clk := r.deferClock()
	for {
		next := r.retryAggregates(ctx)
		next = earlierRetry(next, r.retryPostponedRefreshes(ctx))
		if ctx.Err() != nil {
			return
		}
		if next.IsZero() {
			select {
			case <-ctx.Done():
				return
			case <-wake:
			}
			continue
		}
		timer := clk.NewTimer(next.Sub(clk.Now()))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
		case <-timer.C():
		}
		timer.Stop()
	}
}
