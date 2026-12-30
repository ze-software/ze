// Design: docs/architecture/plugin/rib-storage-design.md -- a marker of a refresh that did not leave.
// Related: rfc7313_refresh_unsettled_test.go -- offerEngine, the engine this test answers from
package rib

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// TestRefreshFailsWhenMarkerDoesNotLeave refuses one marker for a reason that is
// neither an ended session nor a missing End-of-RIB.
//
// RFC 7313 Section 4: "Before the speaker starts a route refresh that is either
// initiated locally, or in response to a "normal route refresh request" from the
// peer, the speaker MUST send a BoRR message."
//
// VALIDATES: after a BoRR that did not leave, no route and no EoRR does; an EoRR
// that did not leave fails the refresh. Both are reported, and nothing is kept.
// PREVENTS: routes and an EoRR with no BoRR before them, and a refresh that counts
// as done while the peer still waits for its end.
// Break: in openRefresh, return the turn after such an error; in finishRefresh,
// drop the failure of the EoRR.
//
// RFC requirement: RFC7313-4-1 negative -- when the BoRR of the answer to a peer's normal route refresh request is refused, no route and no EoRR is sent, with and without replay transactions, and Ze logs the failure.
// RFC requirement: RFC7313-4-13 negative -- when the BoRR of `clear bgp rib out` or of the peer-group replay is refused, no route and no EoRR is sent, with and without replay transactions, and the command reports the failure.
func TestRefreshFailsWhenMarkerDoesNotLeave(t *testing.T) {
	for marker, sent := range map[string][]string{
		peerMarkerBoRR: nil,
		peerMarkerEoRR: {peerMarkerBoRR, unsettledFirst, unsettledSecond, unsettledThird},
	} {
		t.Run(marker, func(t *testing.T) {
			eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
				log := captureRIBLog(t)
				e.onMarker(func(offered string) error {
					if offered == marker {
						return errors.New("the marker write failed")
					}
					return nil
				})
				result, reason := asker.ask(t, e)
				requireRefreshFailed(t, asker, result, reason, log.String(), "the marker write failed")
				require.ElementsMatch(t, sent, e.taken())
				require.Empty(t, e.rib.postponed.kept)
			})
		})
	}
}

// TestOwnerExcludedResendSaysWhatFailedMarkerLeft fails one marker of
// `clear bgp rib out-excluding-owner`.
//
// VALIDATES: after a refused BoRR the error says that nothing of the family was
// sent and that the peer keeps its routes. After a BoRR with no answer it says that
// the BoRR can have left, and after a refused EoRR that the bracket is open. Each
// names the command that repairs it.
// PREVENTS: an operator who is told of an open bracket and stale routes at a peer
// that was sent nothing.
// Break: in openExcludedRefresh, return err in place of failure.
func TestOwnerExcludedResendSaysWhatFailedMarkerLeft(t *testing.T) {
	const (
		nothingSent = "nothing of this family was sent to this peer, which keeps the routes it has"
		canHaveLeft = "if the BoRR left, the peer may hold stale routes"
		open        = "the bracket was left open with no EoRR"
	)
	for name, tc := range map[string]struct {
		marker string
		answer error
		says   string
		sent   []string
	}{
		"BoRR refused":   {peerMarkerBoRR, errors.New("the marker write failed"), nothingSent, nil},
		"BoRR no answer": {peerMarkerBoRR, context.DeadlineExceeded, canHaveLeft, nil},
		"EoRR refused": {peerMarkerEoRR, errors.New("the marker write failed"), open,
			[]string{peerMarkerBoRR, unsettledFirst, unsettledSecond, unsettledThird}},
	} {
		for rail, transactions := range map[string]bool{"commands": false, "transactions": true} {
			t.Run(name+", "+rail, func(t *testing.T) {
				e := unsettledRefreshRIB(t, transactions)
				e.onMarker(func(offered string) error {
					if offered == tc.marker {
						return tc.answer
					}
					return nil
				})
				err := askOwnerExcluded(e)
				require.ErrorContains(t, err, tc.answer.Error())
				require.ErrorContains(t, err, "ze clear bgp rib out "+postponedTestPeer+" family ipv4/unicast")
				for _, text := range []string{nothingSent, canHaveLeft, open} {
					if text == tc.says {
						require.ErrorContains(t, err, text)
					} else {
						require.NotContains(t, err.Error(), text)
					}
				}
				require.ElementsMatch(t, tc.sent, e.taken())
			})
		}
	}
}

// TestOwnerExcludedResendFailsBeforeSentEvent runs `clear bgp rib out-excluding-owner`
// while the sent event of the End-of-RIB to a peer is not applied. That event never comes.
//
// VALIDATES: the command fails at once, sends that peer nothing and keeps nothing. The
// error says that the routes are not recorded yet and names `clear bgp rib out` for the
// peer and the family. That command ends the wait, and the first one then succeeds.
// PREVENTS: a BoRR and an EoRR around an incomplete table, on which the peer removes a
// route that Ze sent it, and a repair that never repairs.
// Break: in openExcludedRefresh, drop the awaitsSentEvent test.
func TestOwnerExcludedResendFailsBeforeSentEvent(t *testing.T) {
	e := postponedRefreshRIB(t)
	e.endOfRIB[postponedTestOwner] = true
	negotiateRefresh(e, routeRefreshEnhanced)
	resend := func() error {
		_, _, err := e.rib.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
		return err
	}
	err := resend()
	require.ErrorContains(t, err, errRefreshEventsPending.Error())
	require.ErrorContains(t, err, "nothing of this family was sent to this peer")
	require.ErrorContains(t, err, "ze clear bgp rib out "+postponedTestPeer+" family ipv4/unicast")
	require.NotContains(t, err.Error(), "the bracket was left open")
	require.Equal(t, 1, e.asked, "only the BoRR of the other peer was asked for")
	require.Empty(t, e.wire[postponedTestOwner])
	require.Empty(t, e.rib.postponed.kept)

	status, _, err := e.rib.handleCommand("clear bgp rib out", "*", []string{postponedTestPeer, "family", "ipv4/unicast"})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	e.after(postponedRefreshProbeDelay)
	e.after(postponedRefreshRetryDelay)
	repaired := []string{peerMarkerBoRR, peerMarkerBoRR, "route", peerMarkerEoRR}
	require.Equal(t, repaired, e.wire[postponedTestOwner])
	require.NoError(t, resend())
	require.Equal(t, append(repaired, peerMarkerBoRR, "route", peerMarkerEoRR), e.wire[postponedTestOwner])
}

// TestRefreshStartsAgainAfterBoRRWithoutAnswer keeps a refresh for a route that an
// election owes. Then `clear bgp rib out-excluding-owner` sends a BoRR, and the
// answer to it is lost.
//
// VALIDATES: the kept refresh starts again as a whole, with a BoRR of its own.
// PREVENTS: an EoRR on which the peer removes the routes that the kept refresh sent
// before that BoRR.
// Break: in openExcludedRefresh, drop restartPostponedRefresh after a lost answer.
func TestRefreshStartsAgainAfterBoRRWithoutAnswer(t *testing.T) {
	eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
		e.verdict = verdictFor(unsettledSecond, offerOwed)
		asker.ask(t, e)
		requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)

		lost := false
		e.onMarker(func(offered string) error {
			if lost {
				return nil
			}
			lost = true
			require.Equal(t, peerMarkerBoRR, offered)
			return context.DeadlineExceeded
		})
		require.Error(t, askOwnerExcluded(e))
		require.True(t, lost)
		require.Empty(t, e.taken())

		e.verdict = sendEveryOffer
		e.after(time.Second)
		requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
		require.Empty(t, e.rib.postponed.kept)
	})
}

// TestRefreshStartsAgainAfterOverlappingBoRRWithoutAnswer runs a second refresh of
// the family beside the first. The BoRR of the second one leaves, and the answer to
// it is lost.
//
// VALIDATES: the first refresh sends no EoRR and starts again as a whole, with a
// BoRR of its own, when it was offering its routes and when the worker was offering
// the prefix it still owed. A command says that the refresh is postponed, and why.
// PREVENTS: an EoRR on which the peer removes the routes that the first refresh sent
// before the second BoRR.
// Break: in openRefresh, drop bracket.generation++ after a lost answer.
func TestRefreshStartsAgainAfterOverlappingBoRRWithoutAnswer(t *testing.T) {
	// loseNextBoRR puts the next BoRR on the wire and loses the answer to it.
	loseNextBoRR := func(e *offerEngine) {
		lost := false
		e.onMarker(func(offered string) error {
			if lost {
				return nil
			}
			if offered != peerMarkerBoRR {
				return nil
			}
			lost = true
			e.wire[postponedTestOwner] = append(e.wire[postponedTestOwner], peerMarkerBoRR)
			return context.DeadlineExceeded
		})
	}
	requireStartsAgain := func(t *testing.T, e *offerEngine) {
		t.Helper()
		e.verdict = sendEveryOffer
		e.after(time.Second)
		requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird)
		require.Empty(t, e.rib.postponed.kept)
		e.after(time.Minute)
		require.Empty(t, e.taken(), "one answer")
	}

	t.Run("while it offers its routes", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			e.verdict = func(string, int) offerVerdict {
				if len(e.offers) == 2 {
					loseNextBoRR(e)
					e.refresh(false)
				}
				return offerSent
			}
			result, reason := asker.ask(t, e)
			if asker.tells {
				require.Equal(t, boundReplayResultPostponed, result)
				require.Contains(t, reason, "Another refresh of this family started")
			}
			wire := e.taken()
			require.ElementsMatch(t, []string{peerMarkerBoRR, peerMarkerBoRR, unsettledFirst, unsettledSecond, unsettledThird}, wire)
			require.Equal(t, peerMarkerBoRR, wire[0])
			require.Equal(t, peerMarkerBoRR, wire[2], "the second BoRR marks a route sent before it")
			requireStartsAgain(t, e)
		})
	})

	t.Run("while the worker offers what it owes", func(t *testing.T) {
		eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
			e.verdict = verdictFor(unsettledSecond, offerOwed)
			asker.ask(t, e)
			requireRefresh(t, e.taken(), false, unsettledFirst, unsettledThird)

			// A request that found no kept refresh sends its BoRR beside the worker.
			target := replayDestination{peer: netip.MustParseAddr(postponedTestPeer), owner: postponedTestOwner, session: postponedTestSession}
			opened := false
			e.verdict = func(string, int) offerVerdict {
				if !opened {
					opened = true
					loseNextBoRR(e)
					_, err := e.rib.openRefresh(target, family.IPv4Unicast)
					require.ErrorIs(t, err, errBoRRUnanswered)
				}
				return offerSent
			}
			e.after(time.Second)
			require.True(t, opened)
			require.Equal(t, []string{peerMarkerBoRR, unsettledSecond}, e.taken())
			requireStartsAgain(t, e)
		})
	})
}
