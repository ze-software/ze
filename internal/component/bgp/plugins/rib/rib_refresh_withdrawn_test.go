// Design: docs/architecture/plugin/rib-storage-design.md -- a route that policy withdrew earlier, and a route that changes during its offer.
// Related: rfc7313_refresh_unsettled_test.go -- offerEngine, the engine these tests answer from
// Related: rfc9494_pending_desired_llgr_test.go -- pendingLLGREngine, which prepares and commits a restore
package rib

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// askOwnerExcluded runs `clear bgp rib out-excluding-owner` for the refresh of
// owner 703, with replay transactions or without.
func askOwnerExcluded(e *offerEngine) error {
	_, _, err := e.rib.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
	return err
}

// eachWithdrawnRefresh runs check for every refresh that offers the routes that
// policy withdrew earlier. ask requires that the refresh succeeds.
func eachWithdrawnRefresh(t *testing.T, check func(t *testing.T, e *offerEngine, ask func(t *testing.T))) {
	t.Helper()
	for _, asker := range refreshAskers() {
		t.Run(asker.name, func(t *testing.T) {
			e := unsettledRefreshRIB(t, true)
			check(t, e, func(t *testing.T) {
				t.Helper()
				result, reason := asker.ask(t, e)
				if asker.tells {
					require.Equal(t, "replayed", result, reason)
				}
			})
		})
	}
	t.Run("owner-excluded command", func(t *testing.T) {
		e := unsettledRefreshRIB(t, true)
		check(t, e, func(t *testing.T) {
			t.Helper()
			require.NoError(t, askOwnerExcluded(e))
		})
	})
}

// TestRefreshOffersRouteThatPolicyWithdrew asks for a refresh after policy
// withdrew one route, or every route of the peer, and now permits them again.
//
// VALIDATES: each refresh sends the withdrawn routes between its markers, also to
// a peer and in a family that hold no other route.
// PREVENTS: a route that stays away after `clear bgp rib out`, which the operator
// runs after a policy change.
// Break: in resendFamilyBracketed, drop offerWithdrawnRoutes; in outboundResend,
// drop the loop over replayPending ("every route").
func TestRefreshOffersRouteThatPolicyWithdrew(t *testing.T) {
	for name, withdrawn := range map[string][]string{
		"one route":   {unsettledThird},
		"every route": {unsettledFirst, unsettledSecond, unsettledThird},
	} {
		for rail, forked := range map[string]bool{"internal": false, "forked": true} {
			t.Run(name+", "+rail, func(t *testing.T) {
				eachWithdrawnRefresh(t, func(t *testing.T, e *offerEngine, ask func(t *testing.T)) {
					for _, prefix := range withdrawn {
						e.withdrawByPolicy(t, prefix, forked)
					}
					ask(t)
					requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
				})
			})
		}
	}
}

// TestClearRibOutCountsWithdrawnRoutes reads the counts of `clear bgp rib out`
// beside a route that policy withdrew earlier.
//
// VALIDATES: a route that comes back counts in resent, and its peer in peers. One
// that policy still denies, or that the engine refuses, counts in neither count.
// PREVENTS: an operator who reads a route that stayed away as sent.
// Break: in offerWithdrawnRoutes, count every offer without an error as resent.
func TestClearRibOutCountsWithdrawnRoutes(t *testing.T) {
	t.Run("comes back", func(t *testing.T) {
		r, pk := pendingLLGRRIB(t)
		offers := pendingLLGREngine(t, r)
		var markers []string
		r.updateAnswerHook = func(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			if input.PeerMarker != "" {
				markers = append(markers, input.PeerMarker)
			}
			return &rpc.UpdateRouteOutput{}, nil
		}
		_, data, err := r.handleCommand("clear bgp rib out", "*", []string{pendingLLGRAddress.String(), "family", "ipv4/unicast"})
		require.NoError(t, err)
		require.Equal(t, map[string]any{"resent": 1, "refused": 0, jsonKeyPeers: 1}, data)
		require.Len(t, *offers, 1)
		require.Equal(t, []string{peerMarkerBoRR, peerMarkerEoRR}, markers)
		_, sent := r.ribOut.Get(pendingLLGRDestination, family.IPv4Unicast, pk.entry.key)
		require.True(t, sent)
	})

	for name, verdict := range map[string]offerVerdict{"still denied": offerDenied, "refused": offerRefused} {
		t.Run(name, func(t *testing.T) {
			e := unsettledRefreshRIB(t, true)
			e.withdrawByPolicy(t, unsettledThird, false)
			e.verdict = verdictFor(unsettledThird, verdict)
			_, data, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
			require.NoError(t, err)
			require.Equal(t, map[string]any{"resent": 2, "refused": 0, jsonKeyPeers: 1}, data)
			require.Contains(t, e.taken(), peerMarkerEoRR)
		})
	}
}

// TestRefreshSettlesRouteThatPolicyWithdrew offers, in a refresh, two routes that
// policy withdrew earlier and that the engine does not send.
//
// VALIDATES: both are offered, the EoRR leaves and nothing is kept, whatever the
// refusal is. A refusal that is no wait is logged with its reason. The routes stay
// recorded, and the next refresh sends them. A filter that hangs is not asked for
// the second route.
// PREVENTS: a family that is kept for ever or fails for a route the peer does not
// hold: no BoRR marked it, so no EoRR can remove it.
// Break: in offerPending, answer every error.
func TestRefreshSettlesRouteThatPolicyWithdrew(t *testing.T) {
	for name, tc := range map[string]struct {
		verdict offerVerdict
		logged  string
	}{
		"owed":                      {verdict: offerOwed},
		"source ended":              {verdict: offerSourceEndedAtOffer},
		"refused":                   {verdict: offerRefused, logged: "transport failed"},
		"no answer from its filter": {verdict: offerUnanswered, logged: "acme:deny"},
		"its filter hangs":          {verdict: offerUnansweredLate, logged: "acme:deny"},
	} {
		t.Run(name, func(t *testing.T) {
			eachWithdrawnRefresh(t, func(t *testing.T, e *offerEngine, ask func(t *testing.T)) {
				log := captureRIBLog(t)
				e.withdrawByPolicy(t, unsettledSecond, false)
				e.withdrawByPolicy(t, unsettledThird, true)
				e.verdict = func(prefix string, _ int) offerVerdict {
					if prefix == unsettledFirst {
						return offerSent
					}
					return tc.verdict
				}
				ask(t)
				require.Equal(t, 1, e.counts[unsettledSecond], "the withdrawn route is offered")
				require.Equal(t, 1, e.counts[unsettledThird], "the withdrawn route is offered")
				requireRefresh(t, e.taken(), true, unsettledFirst)
				require.Empty(t, e.rib.postponed.kept)
				if tc.verdict == offerUnansweredLate {
					require.Len(t, e.offers, 3)
					require.NotContains(t, e.offers[1], unfiltered)
					require.Contains(t, e.offers[2], unfiltered)
				}
				if tc.logged == "" {
					require.NotContains(t, log.String(), codeDoctorBGPSelectedOutput)
				} else {
					require.Contains(t, log.String(), codeDoctorBGPSelectedOutput)
					require.Contains(t, log.String(), tc.logged)
				}
				if tc.verdict == offerSourceEndedAtOffer {
					return // The RIB drops a route whose source ended.
				}

				e.verdict = sendEveryOffer
				ask(t)
				requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
			})
		})
	}
}

// TestRefreshFailsWhenOfferOfWithdrawnRouteIsLost loses every answer about a route
// that policy withdrew earlier.
//
// VALIDATES: no EoRR leaves, and both commands name the lost answer.
// PREVENTS: a refresh that ends as done while the engine does not answer.
// Break: in offerPending, drop the isReplayAnswerLost case.
func TestRefreshFailsWhenOfferOfWithdrawnRouteIsLost(t *testing.T) {
	lose := func(t *testing.T) *offerEngine {
		t.Helper()
		e := unsettledRefreshRIB(t, true)
		e.withdrawByPolicy(t, unsettledThird, false)
		e.verdict = verdictFor(unsettledThird, offerLost)
		return e
	}
	for _, asker := range refreshAskers() {
		t.Run(asker.name, func(t *testing.T) {
			log := captureRIBLog(t)
			e := lose(t)
			result, reason := asker.ask(t, e)
			requireRefreshFailed(t, asker, result, reason, log.String(), errReplayAnswerLost.Error())
			requireRefresh(t, e.taken(), false, unsettledFirst, unsettledSecond)
		})
	}
	t.Run("owner-excluded command", func(t *testing.T) {
		e := lose(t)
		require.ErrorContains(t, askOwnerExcluded(e), errReplayAnswerLost.Error())
		requireRefresh(t, e.taken(), false, unsettledFirst, unsettledSecond)
	})
}

// TestOwnerExcludedResendReadsItsRoutesAfterTheBoRR sends a new prefix to the peer
// just before the BoRR of the command is accepted.
//
// VALIDATES: the prefix is sent again between the markers, on both rails.
// PREVENTS: an EoRR on which the peer removes a route that the BoRR marked and the
// command never knew.
// Break: in resendExcludedSent, call collectGroupedRibOutRoutesFiltered before
// openExcludedRefresh and pass its groups on.
func TestOwnerExcludedResendReadsItsRoutesAfterTheBoRR(t *testing.T) {
	for rail, transactions := range map[string]bool{"commands": false, "transactions": true} {
		t.Run(rail, func(t *testing.T) {
			e := unsettledRefreshRIB(t, transactions)
			e.onMarker(func(marker string) error {
				if marker == peerMarkerBoRR {
					e.setRow(family.IPv4Unicast, unsettledOther, 1850)
				}
				return nil
			})
			require.NoError(t, askOwnerExcluded(e))
			requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
		})
	}
}

// TestRefreshWaitsForRouteReplacedDuringItsOffer has the source of one route send
// it again after the engine prepared its offer, so the RIB cancels that offer.
//
// VALIDATES: the route is not settled: no EoRR leaves, and after a second the
// refresh offers the row of the new route and ends.
// PREVENTS: an EoRR that leaves before the new route, on which the peer removes a
// route that Ze records as sent.
// Break: in executeReplayTransition, answer nil when a held route was not
// committed.
func TestRefreshWaitsForRouteReplacedDuringItsOffer(t *testing.T) {
	const source = uint64(755)
	for rail, forked := range map[string]bool{"internal": false, "forked": true} {
		t.Run(rail, func(t *testing.T) {
			e := unsettledRefreshRIB(t, true)
			e.changeRow(t, unsettledSecond, func(entry *ribOutEntry) { entry.SourceOwner = source })
			e.verdict = verdictFor(unsettledSecond, offerOwed)
			replaced := 0
			send := e.rib.replaySendHook
			e.rib.replaySendHook = func(ctx context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
				if input.Meta[bgptypes.ReplayActionMeta] == replayControlActionCommit {
					e.rib.peerMu.Lock()
					replaced += len(e.rib.markRetiredStagesForSourceLocked(source))
					e.rib.peerMu.Unlock()
				}
				return send(ctx, input)
			}
			e.refresh(forked)
			require.Equal(t, 1, replaced, "the source sent the route again during its offer")
			require.Contains(t, e.actions, replayControlActionCancel)
			requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
			require.Len(t, e.rib.postponed.kept, 1)

			e.setRow(family.IPv4Unicast, unsettledSecond, 1999)
			e.verdict = sendEveryOffer
			e.after(time.Second)
			require.Equal(t, []string{unsettledSecond, peerMarkerEoRR}, e.taken())
			require.Equal(t, "1999", e.receipt[unsettledSecond], "the row of the new route")
		})
	}
}
