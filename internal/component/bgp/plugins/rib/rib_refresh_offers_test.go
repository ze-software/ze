// Design: docs/architecture/plugin/rib-storage-design.md -- a route that a refresh cannot send.
// Related: rfc7313_refresh_unsettled_test.go -- offerEngine, the engine these tests answer from
package rib

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// collectRibOutRoutes is collectRefreshRoutesLocked for a test that reads only the
// routes, not how many were left out.
func (r *RIBManager) collectRibOutRoutes(destinationOwner uint64, fam family.Family) []*Route {
	routes, _ := r.collectRefreshRoutesLocked(destinationOwner, fam)
	return routes
}

func sendEveryOffer(string, int) offerVerdict { return offerSent }

// verdictFor gives verdict to every offer of prefix, and sends the others.
func verdictFor(prefix string, verdict offerVerdict) func(string, int) offerVerdict {
	return func(offered string, _ int) offerVerdict {
		if offered == prefix {
			return verdict
		}
		return offerSent
	}
}

// onMarker runs seen before the engine judges each marker. An error of seen is the
// engine's answer.
func (e *offerEngine) onMarker(seen func(marker string) error) {
	judge := e.rib.updateRefuseHook
	e.rib.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
		if input.PeerMarker != "" && input.DestinationOwner == postponedTestOwner {
			if err := seen(input.PeerMarker); err != nil {
				return err
			}
		}
		return judge(input)
	}
}

// changeRow edits the stored row of prefix.
func (e *offerEngine) changeRow(t *testing.T, prefix string, change func(*ribOutEntry)) {
	t.Helper()
	found := false
	e.rib.peerMu.Lock()
	defer e.rib.peerMu.Unlock()
	e.rib.ribOut.UpdateFamily(postponedTestOwner, family.IPv4Unicast, func(key ribOutKey, entry *ribOutEntry) (bool, bool) {
		if key.Prefix.String() != prefix {
			return false, false
		}
		change(entry)
		found = true
		return true, false
	})
	require.True(t, found)
}

// withdrawByPolicy makes prefix a configured route, which policy can permit again,
// and delivers the sent event of the withdrawal that the engine wrote for it.
func (e *offerEngine) withdrawByPolicy(t *testing.T, prefix string, forked bool) {
	t.Helper()
	var receipt uint64
	e.changeRow(t, prefix, func(entry *ribOutEntry) {
		entry.ConfigStatic = true
		receipt = entry.MsgID
	})
	t.Cleanup(func() {
		e.rib.peerMu.Lock()
		defer e.rib.peerMu.Unlock()
		e.rib.retirePendingAllLocked()
	})
	if forked {
		e.rib.handleSent(&Event{
			PeerOwner: postponedTestOwner, DestinationSession: postponedTestSession, MsgID: 1900,
			Peer:             mustMarshal(t, map[string]any{"remote": map[string]any{"address": postponedTestPeer, "as": uint32(65001)}}),
			ReplayTransition: bgptypes.ReplayTransitionPolicyWithdrawn, ReplayPriorReceipt: receipt,
			FamilyOps: map[family.Family][]FamilyOperation{family.IPv4Unicast: {{Action: routeaction.Del, NLRIs: []any{prefix}}}},
		})
		return
	}
	address := netip.MustParsePrefix(prefix).Addr().As4()
	withdrawn := []byte{24, address[0], address[1], address[2]}
	e.rib.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: postponedTestPeer, PeerOwner: postponedTestOwner, DestinationSession: postponedTestSession, MessageID: 1900,
		Meta: map[string]any{metaKeyReplay: true},
		RawMessage: &bgptypes.RawMessage{
			Type: msgtype.TypeUPDATE, MessageID: 1900, WireUpdate: wireu.NewWireUpdate(buildTestIPv4UpdateBody(withdrawn, nil, nil), 0),
			ReplayTransition: bgptypes.ReplayTransitionPolicyWithdrawn, ReplayPriorReceipt: receipt,
		},
	})
}

// requireRefreshFailed requires that the refresh was reported as failed, to the
// caller or in the log, with each of texts.
func requireRefreshFailed(t *testing.T, asker refreshAsker, result, reason, log string, texts ...string) {
	t.Helper()
	if asker.tells {
		require.Equal(t, boundReplayResultFailed, result)
	} else {
		require.Contains(t, log, codeDoctorBGPSelectedOutput)
		reason = log
	}
	require.Contains(t, reason, postponedTestPeer)
	require.Contains(t, reason, "ipv4/unicast")
	for _, text := range texts {
		require.Contains(t, reason, text)
	}
}

// TestRefreshKeepsRouteTheEngineHoldsBack asks for a refresh while the engine
// answers for one route that it can be offered again.
//
// VALIDATES: each typed cause, on the offer and on the commit, lets the other
// routes leave and keeps the family; the route is offered once each second, and a
// withheld commit ends its transaction with status and ack; the EoRR follows once
// the route is sent.
// PREVENTS: a refresh that fails, or that runs the export chain eight times each
// second, for a route that an election owes.
// Break: in isReplayUnsettled, drop either cause (failed); in
// executeReplayTransition, drop the return after a held-back commit (eight tries).
func TestRefreshKeepsRouteTheEngineHoldsBack(t *testing.T) {
	for name, verdict := range map[string]offerVerdict{
		"owed at the commit":         offerOwed,
		"owed at the offer":          offerOwedAtOffer,
		"source ended at the commit": offerSourceEnded,
		"source ended at the offer":  offerSourceEndedAtOffer,
	} {
		t.Run(name, func(t *testing.T) {
			eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
				e.verdict = verdictFor(unsettledSecond, verdict)
				result, _ := asker.ask(t, e)
				if asker.tells {
					require.Equal(t, boundReplayResultPostponed, result)
				}
				requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
				require.Equal(t, 1, e.counts[unsettledSecond], "offered once")
				require.Len(t, e.rib.postponed.kept, 1)

				e.actions = nil
				e.after(time.Second)
				require.Equal(t, 2, e.counts[unsettledSecond], "offered once more after a second")
				if *e.rib.replayTxSupportOverride {
					want := []string{replayControlActionOffer}
					if verdict == offerOwed || verdict == offerSourceEnded {
						want = append(want, replayControlActionCommit, replayControlActionStatus, replayControlActionAck)
					}
					require.Equal(t, want, e.actions)
				}

				e.verdict = sendEveryOffer
				e.after(time.Second)
				require.Equal(t, []string{unsettledSecond, peerMarkerEoRR}, e.taken())
			})
		})
	}
}

// TestReplayOutsideRefreshKeepsItsTries runs a transition that belongs to no
// refresh while an election owes the route.
//
// VALIDATES: such a caller has nobody that offers the route again, so it keeps
// its eight tries.
// PREVENTS: a configured or owner-excluded replay that gives up at the first one.
// Break: in executeReplayTransition, return a held-back answer when req.offers is
// nil too.
func TestReplayOutsideRefreshKeepsItsTries(t *testing.T) {
	for name, verdict := range map[string]offerVerdict{"at the commit": offerOwed, "at the offer": offerOwedAtOffer} {
		t.Run(name, func(t *testing.T) {
			e := unsettledRefreshRIB(t, true)
			e.verdict = verdictFor(unsettledSecond, verdict)
			key := ribOutKey{Prefix: netip.MustParsePrefix(unsettledSecond)}
			e.rib.peerMu.RLock()
			route, _, held, exists, err := e.rib.rebuildExcludedRowLocked(postponedTestOwner, family.IPv4Unicast, key)
			e.rib.peerMu.RUnlock()
			require.NoError(t, err)
			require.True(t, exists)
			defer held.release()
			err = e.rib.executeReplayTransition(context.Background(), &replayTransitionRequest{
				target: replayDestination{peer: netip.MustParseAddr(postponedTestPeer), owner: postponedTestOwner, session: postponedTestSession},
				family: family.IPv4Unicast, key: key, route: route, held: &held,
			}, e.rib.defaultReplaySend())
			require.ErrorIs(t, err, errReplayAdmissionChurn)
			require.Equal(t, replayMaxAdmissionAttempts, e.counts[unsettledSecond])
		})
	}
}

// TestRefreshReadsItsRoutesAfterTheBoRR sends a new prefix to the peer just before
// the BoRR of a refresh is accepted, and its sent event is applied before the
// answer. TestRefreshWaitsForRoutesSentBeforeTheBoRR applies the event later.
//
// VALIDATES: the prefix is sent again between the markers and counted; a family
// with no row gets no markers and counts no peer.
// PREVENTS: an EoRR on which the peer removes a route that its BoRR marked and the
// refresh never knew.
// Break: in resendFamilyBracketed, read the groups before openRefresh.
func TestRefreshReadsItsRoutesAfterTheBoRR(t *testing.T) {
	sendOneMore := func(e *offerEngine) {
		e.onMarker(func(marker string) error {
			if marker == peerMarkerBoRR {
				e.setRow(family.IPv4Unicast, unsettledOther, 1850)
			}
			return nil
		})
	}
	eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
		sendOneMore(e)
		asker.ask(t, e)
		requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
	})

	t.Run("counts", func(t *testing.T) {
		e := unsettledRefreshRIB(t, false)
		sendOneMore(e)
		_, data, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
		require.NoError(t, err)
		require.Equal(t, map[string]any{"resent": 4, "refused": 0, jsonKeyPeers: 1}, data)
	})

	t.Run("family with no row", func(t *testing.T) {
		e := unsettledRefreshRIB(t, false)
		_, data, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv6/unicast"})
		require.NoError(t, err)
		require.Equal(t, map[string]any{"resent": 0, "refused": 0, jsonKeyPeers: 0}, data)
		require.Empty(t, e.taken())
	})
}

// TestRouteDeniedInCommandRefreshComesBack denies a long-lived stale route in
// `clear bgp rib out`, whose offers have no replay transaction, and permits it
// again later.
//
// VALIDATES: after the sent event of the withdrawal the route is no longer
// recorded as sent, and the next ROUTE-REFRESH sends it.
// PREVENTS: a route that stays away for the rest of the session, because its
// record holds no denial receipt and was never offered.
// Break: in eachWithdrawnRouteLocked, skip an entry with no denial receipt.
func TestRouteDeniedInCommandRefreshComesBack(t *testing.T) {
	for rail, forked := range map[string]bool{"internal": false, "forked": true} {
		t.Run(rail, func(t *testing.T) {
			e := unsettledRefreshRIB(t, true)
			e.changeRow(t, unsettledSecond, func(entry *ribOutEntry) { entry.StaleLevel = 2 })
			e.verdict = verdictFor(unsettledSecond, offerDenied)
			_, _, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
			require.NoError(t, err)
			requireRefresh(t, e.taken(), true, unsettledFirst, "withdraw "+unsettledSecond, unsettledThird)
			e.withdrawByPolicy(t, unsettledSecond, forked)
			_, sent := e.rib.ribOut.Get(postponedTestOwner, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix(unsettledSecond)})
			require.False(t, sent, "a withdrawn route is not recorded as sent")

			e.verdict, e.actions = sendEveryOffer, nil
			e.refresh(forked)
			requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
			require.Contains(t, e.actions, replayControlActionRenew, "with no denial receipt, only a fresh offer is possible")
		})
	}
}

// TestRefreshFailsForRowItCannotRead asks for a refresh while the export input of
// one sent route is not recorded.
//
// VALIDATES: the other routes leave, no EoRR does, and the failure names the
// reason, for every refresh and for the owner-excluded command.
// PREVENTS: an EoRR on which the peer removes a route that Ze left out and records
// as sent.
// Break: in noteLeftOut, return at once.
func TestRefreshFailsForRowItCannotRead(t *testing.T) {
	unreadable := func(entry *ribOutEntry) { entry.InputKind = ribOutInputUnrecorded }
	eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
		log := captureRIBLog(t)
		e.changeRow(t, unsettledSecond, unreadable)
		result, reason := asker.ask(t, e)
		requireRefreshFailed(t, asker, result, reason, log.String(), errReplayInputUnreadable.Error())
		requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
		require.Empty(t, e.rib.postponed.kept)
	})

	for rail, transactions := range map[string]bool{"commands": false, "transactions": true} {
		t.Run("owner-excluded command, "+rail, func(t *testing.T) {
			e := unsettledRefreshRIB(t, transactions)
			e.changeRow(t, unsettledSecond, unreadable)
			_, _, err := e.rib.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
			require.ErrorContains(t, err, postponedTestPeer)
			require.ErrorContains(t, err, errReplayInputUnreadable.Error())
			requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
		})
	}
}

// TestRefreshStopsOrGoesOnAfterRefusal refuses one route for a reason that neither
// waiting nor a filter explains.
//
// VALIDATES: the family fails with the engine's reason and nothing is kept. Both
// commands, and a ROUTE-REFRESH without replay transactions, send the other
// routes. A ROUTE-REFRESH with them offers nothing after the refused route.
// PREVENTS: an EoRR after a refused route.
// Break: in finishRefresh, drop the refused case.
func TestRefreshStopsOrGoesOnAfterRefusal(t *testing.T) {
	eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
		log := captureRIBLog(t)
		e.verdict = verdictFor(unsettledSecond, offerRefused)
		result, reason := asker.ask(t, e)
		requireRefreshFailed(t, asker, result, reason, log.String(), "transport failed")
		require.Empty(t, e.rib.postponed.kept)
		require.Equal(t, 1, e.counts[unsettledSecond])
		wire := e.taken()
		require.NotContains(t, wire, peerMarkerEoRR)
		if !asker.tells && *e.rib.replayTxSupportOverride {
			require.Equal(t, unsettledSecond, e.offers[len(e.offers)-1], "nothing is offered after the refused route")
			return
		}
		requireRefresh(t, wire, false, unsettledFirst, unsettledThird)
	})
}

// TestRefreshOvertakenByLaterRefreshSendsNoEoRR starts a second refresh of the
// family while the first one offers its routes.
//
// VALIDATES: only the refresh that sent the last BoRR sends an EoRR, and the first
// one reports no failure and keeps nothing.
// PREVENTS: an EoRR that removes the routes sent between the two BoRRs.
// Break: in refreshTurn.close, run send whatever the generation is.
func TestRefreshOvertakenByLaterRefreshSendsNoEoRR(t *testing.T) {
	for _, asker := range refreshAskers() {
		t.Run(asker.name, func(t *testing.T) {
			// With replay transactions the second refresh waits for the offer in
			// progress, so one goroutine can start it only on plain commands.
			e := unsettledRefreshRIB(t, false)
			started := false
			e.verdict = func(string, int) offerVerdict {
				if !started {
					started = true
					e.refresh(false)
				}
				return offerSent
			}
			result, reason := asker.ask(t, e)
			if asker.tells {
				require.Equal(t, "replayed", result, reason)
			}
			// The whole second refresh leaves inside the first offer of the first one.
			wire := e.taken()
			require.Len(t, wire, 9)
			require.Equal(t, peerMarkerBoRR, wire[0])
			requireRefresh(t, wire[1:6], true, unsettledFirst, unsettledSecond, unsettledThird)
			require.ElementsMatch(t, []string{unsettledFirst, unsettledSecond, unsettledThird}, wire[6:])
			require.Empty(t, e.rib.postponed.kept)
		})
	}
}

// TestRefreshOffersAgainAfterEachLostAnswer loses the first answer of every route.
//
// VALIDATES: each route is offered once more, also when an earlier answer was lost
// already, and the refresh is whole. When the cancel of a lost offer is lost too,
// the failure says that the engine gave no answer.
// PREVENTS: one lost answer that fails the family once no filter is asked.
// Break: in offerReplay, offer again only while skipFilters is not set.
func TestRefreshOffersAgainAfterEachLostAnswer(t *testing.T) {
	eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
		e.verdict = func(_ string, n int) offerVerdict {
			if n == 1 {
				return offerLost
			}
			return offerSent
		}
		asker.ask(t, e)
		requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
		for _, prefix := range []string{unsettledFirst, unsettledSecond, unsettledThird} {
			require.Equal(t, 2, e.counts[prefix])
		}
	})

	t.Run("the cancel is lost too", func(t *testing.T) {
		log := captureRIBLog(t)
		e := unsettledRefreshRIB(t, true)
		e.verdict = verdictFor(unsettledSecond, offerLost)
		send := e.rib.replaySendHook
		e.rib.replaySendHook = func(ctx context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			if input.Meta[bgptypes.ReplayActionMeta] == replayControlActionCancel {
				return nil, context.DeadlineExceeded
			}
			return send(ctx, input)
		}
		e.refresh(false)
		require.NotContains(t, e.taken(), peerMarkerEoRR)
		require.Contains(t, log.String(), errReplayAnswerLost.Error())
	})
}

// TestClearRibOutNamesReasonOnce fails the refresh of one family.
//
// VALIDATES: the error of the command holds the reason once, and the counts stay.
// PREVENTS: an operator who reads each failure twice.
// Break: in clearOutResult, wrap the joined failures in the error.
func TestClearRibOutNamesReasonOnce(t *testing.T) {
	e := unsettledRefreshRIB(t, false)
	e.verdict = verdictFor(unsettledSecond, offerUnanswered)
	status, data, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
	require.Error(t, err)
	require.Equal(t, statusError, status)
	require.Equal(t, 1, strings.Count(err.Error(), "acme:deny"), err.Error())
	require.Contains(t, err.Error(), "ze clear bgp rib out "+postponedTestPeer+" family ipv4/unicast")
	answer, isObject := data.(map[string]any)
	require.True(t, isObject)
	require.Equal(t, 2, answer["resent"])
	require.Equal(t, 1, answer["refused"])
}

// TestKeptRefreshLogsEachReason keeps a family for the End-of-RIB first, and then
// for a prefix that an election owes.
//
// VALIDATES: one Info line for each reason, and none while the reason stays.
// PREVENTS: a wait for an election that no line names.
// Break: in settlePostponedRefresh, drop the line.
func TestKeptRefreshLogsEachReason(t *testing.T) {
	e := unsettledRefreshRIB(t, false)
	e.endOfRIB[postponedTestOwner] = false
	delete(e.rib.postponed.endOfRIB, postponedRefreshKey{
		destination: replayDestSession{owner: postponedTestOwner, session: postponedTestSession}, family: family.IPv4Unicast,
	})
	e.verdict = verdictFor(unsettledSecond, offerOwed)
	log := captureRIBLog(t)
	e.refresh(false)
	first, _ := ribevents.RefreshPostponedForEndOfRIB.Texts()
	second, _ := ribevents.RefreshPostponedForPrefixes.Texts()
	require.Equal(t, 1, strings.Count(log.String(), first))
	require.NotContains(t, log.String(), second)

	e.sendEndOfRIB(false)
	e.after(0)
	e.after(time.Second)
	e.after(time.Second)
	requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)
	require.Equal(t, 1, strings.Count(log.String(), first))
	require.Equal(t, 1, strings.Count(log.String(), second))
}
