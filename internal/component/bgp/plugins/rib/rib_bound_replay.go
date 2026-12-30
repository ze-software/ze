// Design: docs/architecture/plugin/rib-storage-design.md -- exact destination replay.
// Related: rib_replay_destination.go -- the immutable destination tuple.
// Related: rib_selected_refresh.go -- queueing on the ordinary refresh worker.
package rib

import (
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const boundReplayCommand = "request bgp rib replay-destination"

type boundReplayRequest struct {
	owner   uint64
	session uint64
	family  family.Family
}

type boundReplayResult struct {
	Result string `json:"result"`
	Reason string `json:"reason,omitempty"`
}

func (r *RIBManager) boundReplayCommand(_ string, args []string) (string, any, error) {
	request, err := parseBoundReplay(args)
	if err != nil {
		return statusError, nil, err
	}
	return statusDone, r.replayBound(request), nil
}

func parseBoundReplay(args []string) (boundReplayRequest, error) {
	refuse := func() (boundReplayRequest, error) {
		return boundReplayRequest{}, opererr.New("The BGP replay has no valid destination",
			"Replay requires a captured nonzero owner, its session, and a registered address family.",
			"ze request bgp reset peer-group soft out <group> <afi> <safi>")
	}
	if len(args) != 3 {
		return refuse()
	}
	owner, err := strconv.ParseUint(args[0], 10, 64)
	if err != nil {
		return refuse()
	}
	if owner == 0 {
		return refuse()
	}
	session, err := strconv.ParseUint(args[1], 10, 64)
	if err != nil {
		return refuse()
	}
	if session == 0 {
		return refuse()
	}
	fam, found := family.LookupFamily(args[2])
	if !found {
		return refuse()
	}
	return boundReplayRequest{owner: owner, session: session, family: fam}, nil
}

const (
	boundReplayResultSkipped = "skipped"
	// boundReplayResultPostponed: the refresh, or the end of it, follows later
	// (ribevents.RefreshPostponement). It is neither success nor failure.
	boundReplayResultPostponed = "postponed"
	// boundReplayResultFailed: a route was refused, or no filter judged it. It is
	// also the key of the failed families in the answer of `clear bgp rib out`.
	boundReplayResultFailed = "failed"
)

func (r *RIBManager) replayBound(request boundReplayRequest) boundReplayResult {
	r.peerMu.RLock()
	meta := r.peerMeta[request.owner]
	if meta == nil {
		r.peerMu.RUnlock()
		return boundReplayResult{Result: boundReplayResultSkipped, Reason: "The RIB has no live capture of this peer."}
	}
	if !r.peerUp[request.owner] {
		r.peerMu.RUnlock()
		return boundReplayResult{Result: boundReplayResultSkipped, Reason: "The RIB has no live capture of this peer."}
	}
	target, captured := r.replayDestinationLocked(request.owner, meta.Address)
	if !captured {
		r.peerMu.RUnlock()
		return boundReplayResult{Result: boundReplayResultSkipped, Reason: "The captured destination session no longer owns this replay."}
	}
	if target.session != request.session {
		r.peerMu.RUnlock()
		return boundReplayResult{Result: boundReplayResultSkipped, Reason: "The captured destination session no longer owns this replay."}
	}
	if meta.refreshOrdinary {
		queued := r.boundOrdinaryTargetLocked(target, request.family)
		r.peerMu.RUnlock()
		if r.selectedDispatch.requestLocalRefresh([]localOrdinaryRefreshTarget{queued}, request.family) == 0 {
			return boundReplayResult{Result: boundReplayResultSkipped, Reason: "The worker queued no refresh for this session and family."}
		}
		return boundReplayResult{Result: "queued", Reason: "The RIB queued a refresh on the captured session."}
	}
	families := r.refreshFamiliesLocked(target, request.family, 0)
	r.peerMu.RUnlock()
	if len(families) == 0 {
		return boundReplayResult{Result: boundReplayResultSkipped, Reason: "The captured session has no advertised paths for this family."}
	}
	resent, refused, postponed, failures := r.resendFamiliesBracketed(target, families)
	var reason textbuf.Buffer
	if len(postponed) != 0 {
		row := postponed[0] // The request names one family.
		return boundReplayResult{Result: boundReplayResultPostponed, Reason: reason.Str(row.Family).Str(": ").Str(row.Reason).Byte(' ').Str(row.AnsweredWhen).String()}
	}
	if len(failures) != 0 {
		return boundReplayResult{Result: boundReplayResultFailed, Reason: reason.Str("Replayed ").Int(int64(resent)).Str(" paths; ").Int(int64(refused)).Str(" were refused. ").Str(failures[0].Error()).String()}
	}
	if refused != 0 {
		return boundReplayResult{Result: boundReplayResultFailed, Reason: reason.Str("Replayed ").Int(int64(resent)).Str(" paths; ").Int(int64(refused)).Str(" were refused.").String()}
	}
	if resent == 0 {
		return boundReplayResult{Result: boundReplayResultSkipped, Reason: "The captured session replay produced no paths."}
	}
	return boundReplayResult{Result: "replayed"}
}

// boundOrdinaryTargetLocked collects the one family's configured output while
// holding peerMu. The selected worker rechecks the tuple under its own lock.
func (r *RIBManager) boundOrdinaryTargetLocked(target replayDestination, fam family.Family) localOrdinaryRefreshTarget {
	result := localOrdinaryRefreshTarget{peer: target.peer, owner: target.owner, session: target.session}
	found := false
	r.ribOut.RangeFamily(target.owner, fam, func(_ ribOutKey, route ribOutEntry) bool {
		if route.configuredForSession(target.session) {
			result.configuredFamilies = []family.Family{fam}
			found = true
			return false
		}
		return true
	})
	if found {
		return result
	}
	if slices.Contains(r.configuredPendingFamiliesLocked(target.owner, target.session), fam) {
		result.configuredFamilies = []family.Family{fam}
	}
	return result
}
