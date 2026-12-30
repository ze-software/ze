// Design: docs/architecture/plugin/rib-storage-design.md -- original output obligations.
// Related: source_cleanup.go -- exact lease Release joins source-owned writers.
package rr

import (
	"context"
	"errors"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// logOutputDebt names a new debt of unsettledWork in the log. Until it ends, the
// plugin refuses the removal of stale routes and starts no repeat of a replay and no
// validation relay, and nothing else says so before an operator asks the doctor.
// fix is the command that ends the debt.
func (rr *routeReflector) logOutputDebt(debt error, fix string) {
	if rr.stopping.Load() {
		return // The stop cancels the calls that run, and nothing waits for them.
	}
	logger().Warn("bgp-rr: the outcome of a write is unknown. Until it is settled, stale routes are not removed, and failed replays and validation changes are not repeated",
		"code", replayDoctorCode, "error", debt, "fix", fix)
}

// outputDebtFix is the command that ends a debt held on peer: only the end of its
// session does.
func (rr *routeReflector) outputDebtFix(peer peerIdentity) string {
	return resetPeerFix(rr.networkInstance, peer.address.String())
}

// noteSourceOutputFailure records an output of source whose outcome is unknown: the
// engine gave no receipt that its writers ended. A call whose time ran out has that
// receipt on both transports (noteForwardFailure), so a slow client is no debt. While
// source is up, nothing ends the debt: the lease release that joins its writers needs
// the DOWN of the source and the removal of its retained routes (reconcileEndedOutput).
func (rr *routeReflector) noteSourceOutputFailure(source peerIdentity, work string, err error) {
	if err == nil {
		return
	}
	rr.mu.Lock()
	defer rr.mu.Unlock()
	state := rr.peers[source]
	if state == nil {
		return
	}
	if state.sourceOutputDebt == nil {
		state.sourceOutputDebt = errors.New("bgp-rr: original source " + source.address.String() + " " + work + " remains owed: " + err.Error())
		rr.logOutputDebt(state.sourceOutputDebt, rr.outputDebtFix(source))
	}
}

// noteTargetOutputFailure records an output toward target whose outcome is unknown,
// and reports whether target owes it. A session that is over owes nothing: no writer
// can deliver to it, and a later session of the peer is another target. For the same
// reason handleStateDown and endOwner drop the debt.
func (rr *routeReflector) noteTargetOutputFailure(target peerTarget, work string, err error) bool {
	if err == nil {
		return false
	}
	rr.mu.Lock()
	defer rr.mu.Unlock()
	state := rr.peers[target.identity]
	if state == nil {
		return false
	}
	if !state.Up {
		return false
	}
	if state.DestinationSession != target.session {
		return false
	}
	if state.targetOutputDebt == nil {
		state.targetOutputDebt = errors.New("bgp-rr: original destination " + target.identity.address.String() + " " + work + " remains owed: " + err.Error())
		rr.logOutputDebt(state.targetOutputDebt, rr.outputDebtFix(target.identity))
	}
	return true
}

// reconcileEndedOutput may retire only a non-retained, ended original source.
// The local forwards gate is joined by its caller. Ended physical delivery
// refuses a delayed unadmitted beginLive; Release invalidates this process's
// exact receipt lease and waits all enrolled carriers. A live source's Release,
// a generic cancel ACK, or another receipt's success proves none of this.
func (rr *routeReflector) reconcileEndedOutput(ctx context.Context) error {
	rr.mu.RLock()
	pending := make([]peerIdentity, 0)
	for source, state := range rr.peers {
		if state.Up {
			continue
		}
		if !state.DownSeen {
			continue
		}
		if state.sourceOutputDebt == nil {
			continue
		}
		pending = append(pending, source)
	}
	rr.mu.RUnlock()
	for _, source := range pending {
		rr.mu.RLock()
		state := rr.peers[source]
		rr.mu.RUnlock()
		if state == nil {
			continue
		}
		state.leaseCall.Lock()
		rr.withdrawalMu.Lock()
		retained := false
		for key, info := range rr.withdrawals[source.address.String()] {
			if key.owner != source.owner {
				continue
			}
			if key.connection != source.connection {
				continue
			}
			if !info.Closing {
				retained = true
				break
			}
		}
		rr.withdrawalMu.Unlock()
		if retained {
			state.leaseCall.Unlock()
			continue
		}
		rr.mu.RLock()
		receipt := state.SourceReceipt
		live := state.Up
		rr.mu.RUnlock()
		if live {
			state.leaseCall.Unlock()
			continue
		}
		if receipt == 0 {
			state.leaseCall.Unlock()
			return errors.New("bgp-rr: ended original output has no source receipt to settle")
		}
		_, err := rr.plugin.SourceLease(ctx, rpc.SourceLeaseInput{Action: rpc.SourceLeaseRelease, PeerOwner: source.owner, SourceReceipt: receipt})
		if err == nil {
			rr.mu.Lock()
			state.sourceOutputDebt = nil
			state.Leased = false
			rr.mu.Unlock()
		}
		state.leaseCall.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// reconcileOriginalDepartures reissues only work never dispatched because a
// previous original source writer was unknown. Its original destinations stay
// captured. An attempted recovery failure is not classified as a safe retry.
func (rr *routeReflector) reconcileOriginalDepartures(ctx context.Context) error {
	rr.mu.RLock()
	pending := make(map[peerIdentity]*peerState)
	for source, state := range rr.peers {
		if state.departureOwed != nil {
			pending[source] = state
		}
	}
	rr.mu.RUnlock()
	for source, state := range pending {
		state.departureCall.Lock()
		rr.mu.RLock()
		work := state.departureOwed
		rr.mu.RUnlock()
		if work == nil {
			state.departureCall.Unlock()
			continue
		}
		if err := rr.unsettledWork(); err != nil {
			state.departureCall.Unlock()
			return err
		}
		if err := rr.retainSource(ctx, source); err != nil {
			state.departureCall.Unlock()
			return err
		}
		err := rr.sendPeerDown(ctx, source, *work)
		if err != nil {
			state.departureCall.Unlock()
			return err
		}
		rr.mu.Lock()
		state.departureOwed = nil
		rr.mu.Unlock()
		state.departureCall.Unlock()
	}
	return nil
}
