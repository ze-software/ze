// Design: docs/architecture/api/process-protocol.md -- exact replay destination narrowing.
// Related: session_ownership.go -- final write check; send_permission.go -- unchanged authority.
package reactor

import (
	"context"
	"slices"
	"time"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/selector"
)

// matchBoundDestination runs under reactor.mu. Every successful bounded request
// names an established original Session, never a current address replacement.
// Permission remains the ordinary filterPermittedPeers decision.
func (a *reactorAPIAdapter) matchBoundDestination(sel *selector.Selector, origin sendOrigin, routes ...permissionRoutes) ([]*Peer, error) {
	return a.matchBoundDestinationInInstance("", sel, origin, routes...)
}

// matchBoundDestinationInInstance runs under reactor.mu, scoped strictly to the
// named network instance.
func (a *reactorAPIAdapter) matchBoundDestinationInInstance(instance string, sel *selector.Selector, origin sendOrigin, routes ...permissionRoutes) ([]*Peer, error) {
	peer, _, err := a.matchCapturedDestinationInInstance(instance, sel, origin.sender)
	if err != nil {
		return nil, err
	}
	permitted, refused := filterPermittedPeers([]*Peer{peer}, origin, routes...)
	if refused != 0 {
		return nil, sendNotPermitted("original destination", origin)
	}
	return permitted, nil
}

// matchCapturedDestination runs under reactor.mu and grants no send authority.
// The caller MUST preserve the returned original Session and apply the actual
// operation's permission before writing to it.
func (a *reactorAPIAdapter) matchCapturedDestination(sel *selector.Selector, sender plugin.Sender) (*Peer, *Session, error) {
	return a.matchCapturedDestinationInInstance("", sel, sender)
}

// matchCapturedDestinationInInstance runs under reactor.mu, matching strictly
// within instance.
func (a *reactorAPIAdapter) matchCapturedDestinationInInstance(instance string, sel *selector.Selector, sender plugin.Sender) (*Peer, *Session, error) {
	inst := canonicalInstance(instance)
	owner, session := sender.Destination()
	for _, peer := range a.r.peerMapLocked(inst) {
		if peer.sourceOwner != owner {
			continue
		}
		var matches bool
		switch sel.SelectorKind() {
		case selector.KindName, selector.KindASN:
			matches = slices.Contains(a.matchPositiveInInstance(inst, sel), peer)
			if sel.IsExclude() {
				matches = !matches
			}
		case 0, selector.KindAll, selector.KindAddr, selector.KindAddrs, selector.KindGlob:
			matches = sel.Matches(peer.settings.Address)
		default:
			// The selector parser owns this open boundary; an unknown kind selects none.
			return nil, nil, errAdjOutSession
		}
		if !matches {
			return nil, nil, errAdjOutSession
		}
		if peer.State() != PeerStateEstablished {
			return nil, nil, errAdjOutSession
		}
		peer.mu.RLock()
		captured := peer.session
		peer.mu.RUnlock()
		if captured == nil {
			return nil, nil, errAdjOutSession
		}
		if captured.initialReplay.Load() != session {
			return nil, nil, errAdjOutSession
		}
		if captured.tearingDown.Load() {
			return nil, nil, errAdjOutSession
		}
		return peer, captured, nil
	}
	return nil, nil, errAdjOutSession
}

// destinationCurrent validates only the already captured write target. Caller
// MUST pass the Session it will use, never resolve a new one after this check.
// A zero tuple is the explicit legacy unbounded request.
func destinationCurrent(peer *Peer, session *Session, sender plugin.Sender) error {
	owner, replay := sender.Destination()
	if owner == 0 {
		return nil
	}
	if peer.sourceOwner != owner {
		return errAdjOutSession
	}
	if peer.establishedSession.Load() != session {
		return errAdjOutSession
	}
	if peer.State() != PeerStateEstablished {
		return errAdjOutSession
	}
	if session == nil {
		return errAdjOutSession
	}
	if session.initialReplay.Load() != replay {
		return errAdjOutSession
	}
	if session.tearingDown.Load() {
		return errAdjOutSession
	}
	return nil
}

// settlePriorDestinationWrites waits only for this original peer's earlier
// forwards, never another peer. It creates no forwarding authority. Bound
// maintenance then writes synchronously and returns its actual final failure.
//
// The withdrawals of a rejecting export policy do not wait here. Their caller joined
// the writer before (reconcileExportFinalKinds), and what a hold still keeps in the
// queue cannot bring back a route they take away.
func (target announceTarget) settlePriorDestinationWrites(ctx context.Context) error {
	if target.destinationOwner == 0 {
		return nil
	}
	if policyWithdrawalFrom(ctx) {
		return ctx.Err()
	}
	if pool := target.peer.reactor.fwdPool; pool != nil {
		if err := pool.barrierPeerForKey(ctx, target.peer.fwdKey()); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// receiptJoinLimit bounds how long a write that names a sent receipt waits for the
// earlier forwards of a slow peer. It is well below rpc.CancellableRequestTimeout, so
// that the write itself still has its time.
const receiptJoinLimit = 5 * time.Second

// settleBeforeBatch waits for the forwards that batch must follow, on a bound request.
//
// A batch that names a sent receipt needs no order with them: the final writer compares
// the receipt under writeMu, so the batch touches only the version that the peer holds,
// and a later version in the queue is written after it. It lets the writer finish what
// it can write now, which spares the peer a withdrawal that a replacement follows at
// once. It never waits for what a hold keeps: a peer can be behind its replay fence for
// minutes, and bgp-rib does not send again a withdrawal whose call ran out of time.
func (target announceTarget) settleBeforeBatch(ctx context.Context, batch *bgptypes.NLRIBatch) error {
	if batch.SentOwnerMessage == 0 {
		return target.settlePriorDestinationWrites(ctx)
	}
	if target.destinationOwner == 0 {
		return nil
	}
	if pool := target.peer.reactor.fwdPool; pool != nil {
		join, cancel := context.WithTimeout(ctx, receiptJoinLimit)
		defer cancel()
		err := pool.settlePeerForKey(join, target.peer.fwdKey())
		if err != nil && join.Err() == nil {
			return err
		}
	}
	return ctx.Err()
}
