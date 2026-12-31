// Design: docs/architecture/api/process-protocol.md -- Update-route command and admission results: a replay bound to the destination Session it read
// Related: rib_selected_refresh.go -- replayLegacyRefresh and currentRefreshSession
// Related: rib_replay.go -- resendGroupsWithCursor, the clear bgp rib out replay
// Related: rib_resend_excluding_owner.go -- resendExcludedSent, the auxiliary replay
package rib

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	peerMarkerBoRR = "borr"
	peerMarkerEoRR = "eorr"
)

// errReplayDestinationEnded refuses a replay request whose captured
// destination Session is no longer the one the RIB holds for that peer.
var errReplayDestinationEnded = errors.New("the captured replay destination session has ended")

// replayDestination is the destination of one SENT replay as the RIB captured
// it under peerMu: the peer's address, its configured owner and the Session
// the RIB last observed UP. Every request of the replay takes its selector and
// its bound tuple from this one capture, so the engine judges the request
// against the Session whose Adj-RIB-Out the RIB read, never against whatever
// the peer's address names at the moment of the write.
//
// A bound request is also what lets the engine relay a received route whose
// source session is down but retained: only a request bound to a destination
// reaches the retained source lease of the process that sent it
// (reactor relay_cold_source.go, retainedColdRelaySource). RFC 2918 Section 4:
// "the BGP speaker shall re-advertise to that peer the Adj-RIB-Out of the
// <AFI, SAFI> carried in the message", and a retained route is in it.
//
// A zero session is the uncaptured form that currentRefreshSession admits only
// while the peer has no captured Session: there is no tuple to bind, so its
// requests stay unbound. A received ROUTE-REFRESH of the engine always carries
// the Session (reactor reactor_notify.go, selectedDestinationForSession), so
// only an event without one reaches that form.
type replayDestination struct {
	peer           netip.Addr
	owner, session uint64
}

// replayDestinationLocked captures owner's destination at address. The caller
// MUST hold peerMu. It answers false when the RIB's capture of owner names
// another owner or another address than the caller resolved.
func (r *RIBManager) replayDestinationLocked(owner uint64, address netip.Addr) (replayDestination, bool) {
	meta := r.peerMeta[owner]
	// refuse-by-default: guards sendReplay -- no capture is the uncaptured form, whose zero session keeps the request unbound and which currentRefreshSession rechecks.
	if meta == nil {
		return replayDestination{peer: address, owner: owner}, true
	}
	if meta.refreshSession == 0 {
		return replayDestination{peer: address, owner: owner}, true
	}
	if meta.refreshOwner != owner {
		return replayDestination{}, false
	}
	if meta.Address != address {
		return replayDestination{}, false
	}
	return replayDestination{peer: meta.Address, owner: owner, session: meta.refreshSession}, true
}

// replayDestinationHeldLocked reports whether target is still the RIB's current
// capture of its owner. The caller MUST hold peerMu.
func (r *RIBManager) replayDestinationHeldLocked(target replayDestination) bool {
	current, captured := r.replayDestinationLocked(target.owner, target.peer)
	return captured && current == target
}

// sendReplay sends one replay request to target. The caller MUST NOT hold
// peerMu. Each request rechecks that target is still the RIB's current
// capture, so a destination Session that ended mid-replay receives nothing
// more, and a same-address successor is never written through the old tuple.
//
// A failure of the engine is reported here. A caller that offers a refused route
// again uses sendReplayResult and reports only the failures that stay.
func (r *RIBManager) sendReplay(ctx context.Context, target replayDestination, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	output, err := r.sendReplayResult(ctx, target, input)
	if err == nil {
		return output, nil
	}
	if errors.Is(err, errReplayDestinationEnded) {
		return output, err
	}
	if reportsForwardRefusal(input, err) {
		r.reportForwardRefused(forwardOpUpdateRoute, target.peer.String(), "", err)
	}
	return output, err
}

// sendReplayResult is sendReplay with the engine's whole answer, and it reports
// nothing. An answer that did not come in time is errReplayAnswerLost.
func (r *RIBManager) sendReplayResult(ctx context.Context, target replayDestination, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if !r.currentRefreshSession(target.peer, target.owner, target.session, false) {
		return nil, errReplayDestinationEnded
	}
	input.PeerSelector = target.peer.String()
	work, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if target.session != 0 {
		deadline, _ := work.Deadline()
		input.DestinationOwner = target.owner
		input.DestinationSession = target.session
		input.DeadlineMS = deadline.UnixMilli()
	}
	output, err := r.updateRouteRequestResult(work, input)
	if isReplayAnswerLost(work, output, err) {
		return nil, fmt.Errorf("%w: %w", errReplayAnswerLost, err)
	}
	return output, err
}

// isReplaySessionEnded reports whether err proves the captured replay
// destination Session has ended, either locally before dispatch or at the
// engine's bound admission check.
func isReplaySessionEnded(err error) bool {
	if errors.Is(err, errReplayDestinationEnded) {
		return true
	}
	return errors.Is(err, rpc.ErrTargetSessionRetired)
}

// sendRefreshMarker sends a BoRR or EoRR marker for fam to target. When target
// carries a captured destination Session, the marker travels as a bound
// update-route PeerMarker request so the engine judges it against that exact
// Session (reactor/destination_marker.go, SendBoundRefresh) and never leaks a
// marker onto a replacement Session or same-address sibling. Only the
// uncaptured form (session == 0) falls back to the unbound dispatchPeerAction.
func (r *RIBManager) sendRefreshMarker(target replayDestination, marker string, fam family.Family) error {
	_, err := r.sendRefreshMarkerAnswer(target, marker, fam)
	return err
}

// sendRefreshMarkerAnswer is sendRefreshMarker with rpc.UpdateRouteOutput.LastUpdateID,
// which only a BoRR has. It is zero for the unbound form: nothing answers that one.
func (r *RIBManager) sendRefreshMarkerAnswer(target replayDestination, marker string, fam family.Family) (lastUpdate uint64, err error) {
	if target.session == 0 {
		var tb textbuf.Buffer
		r.dispatchPeerAction(target.peer.String(), tb.Str(marker).Byte(' ').Str(fam.String()).String())
		return 0, nil
	}
	output, err := r.sendReplay(context.Background(), target, rpc.UpdateRouteInput{
		PeerMarker:   marker,
		MarkerFamily: fam.String(),
	})
	if err != nil {
		return 0, err
	}
	if output == nil {
		return 0, nil
	}
	return output.LastUpdateID, nil
}
