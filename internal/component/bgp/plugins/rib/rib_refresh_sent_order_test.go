// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh reads its routes once the sent events before its BoRR are applied.
// Related: rib_refresh_sent_order.go -- under test
// Related: rfc7313_refresh_unsettled_test.go -- offerEngine, the engine these tests answer from
package rib

import (
	"context"
	"encoding/hex"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// lateUpdate is the message ID of the UPDATE that carries unsettledOther.
const lateUpdate uint64 = 1850

// sentLate makes the engine send unsettledOther to owner 703 just before the BoRR of
// each refresh, and name that UPDATE in its answer to the BoRR. bgp-rib learns of the
// route only when the test calls applyLate: its sent event is queued behind the event
// that asked for the refresh.
func (e *offerEngine) sentLate() {
	name := func(input rpc.UpdateRouteInput, output *rpc.UpdateRouteOutput, err error) (*rpc.UpdateRouteOutput, error) {
		if err != nil {
			return output, err
		}
		if input.PeerMarker == peerMarkerBoRR && input.DestinationOwner == postponedTestOwner {
			output.LastUpdateID = lateUpdate
		}
		return output, nil
	}
	answer := e.rib.updateAnswerHook
	e.rib.updateAnswerHook = func(input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
		output, err := answer(input)
		return name(input, output, err)
	}
	if send := e.rib.replaySendHook; send != nil {
		e.rib.replaySendHook = func(ctx context.Context, input rpc.UpdateRouteInput) (*rpc.UpdateRouteOutput, error) {
			output, err := send(ctx, input)
			return name(input, output, err)
		}
	}
}

// applyLate delivers the sent event of unsettledOther, as the JSON event of a forked
// bgp-rib or as a structured event.
func (e *offerEngine) applyLate(t *testing.T, forked bool) {
	t.Helper()
	attrs := []byte{0x40, 1, 1, 0, 0x40, 2, 0, 0x40, 3, 4, 192, 0, 2, 1}
	nlri := []byte{24, 198, 51, 105}
	input := wireu.PrePolicyInput{Rail: wireu.PrePolicyRailAnnounce, ASN4: true}
	if forked {
		e.rib.handleSent(&Event{
			PeerOwner: postponedTestOwner, DestinationSession: postponedTestSession,
			Message:       &MessageInfo{Type: rpc.EventKindSent, ID: lateUpdate},
			Peer:          mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: postponedTestPeer, AS: 65001}}),
			RawAttributes: hex.EncodeToString(attrs),
			RawNLRI:       map[family.Family]string{family.IPv4Unicast: hex.EncodeToString(nlri)},
			RouteMeta:     map[string]any{bgptypes.SourceLocalMeta: true},
			PrePolicy:     input,
		})
		return
	}
	encoding, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	update := wireu.NewWireUpdate(buildTestIPv4UpdateBody(nil, attrs, nlri), encoding)
	parsed, err := update.Attrs()
	require.NoError(t, err)
	e.rib.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: postponedTestPeer, PeerOwner: postponedTestOwner, DestinationSession: postponedTestSession, MessageID: lateUpdate,
		RawMessage: &bgptypes.RawMessage{WireUpdate: update, AttrsWire: parsed, SourceLocal: true, PrePolicy: input},
	})
}

// TestRefreshWaitsForRoutesSentBeforeTheBoRR sends a new prefix to the peer just before
// the BoRR of a refresh in the middle of a session. The sent event of that prefix is
// applied after the caller of the refresh returned, as in production, where the refresh
// is answered on the goroutine that applies the events.
//
// VALIDATES: every caller returns with the BoRR alone on the wire, and a command says
// postponed and why. A second ROUTE-REFRESH meanwhile sends no second BoRR. Once the
// event is applied the four routes leave, and the EoRR after them.
// PREVENTS: an EoRR on which the peer removes a route that Ze records as sent, and that
// nothing sends again.
// MUTATION: in answerRefresh (ROUTE-REFRESH) and in resendFamilyBracketed (both
// commands), drop the refreshReadable call; in handleSent or handleSentStructured, drop
// the noteSentApplied call (nothing follows the BoRR).
func TestRefreshWaitsForRoutesSentBeforeTheBoRR(t *testing.T) {
	for rail, forked := range map[string]bool{"internal event": false, "forked event": true} {
		t.Run(rail, func(t *testing.T) {
			eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
				e.sentLate()
				result, reason := asker.ask(t, e)
				if asker.tells {
					require.Equal(t, boundReplayResultPostponed, result)
					require.Contains(t, reason, "has not recorded all the routes")
				}
				e.refresh(forked)
				e.after(time.Second)
				require.Equal(t, []string{peerMarkerBoRR}, e.taken(), "one BoRR, and nothing after it yet")

				e.applyLate(t, forked)
				e.after(0)
				requireRefresh(t, append([]string{peerMarkerBoRR}, e.taken()...), true,
					unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
				require.Empty(t, e.rib.postponed.kept)

				e.refresh(forked)
				requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
			})
		})
	}
}

// TestKeptRefreshWaitsForRoutesSentBeforeItsBoRR has the retry worker send the BoRR,
// after an owner-excluded command held the family.
//
// VALIDATES: the worker sends the BoRR alone, and reads the routes once the event of the
// prefix sent before it is applied.
// PREVENTS: the same lost route when the refresh was kept for another reason first.
// MUTATION: in answerRefresh, drop the refreshReadable call; in
// settlePostponedRefreshLocked, drop the refreshUnread case (nothing follows the BoRR).
func TestKeptRefreshWaitsForRoutesSentBeforeItsBoRR(t *testing.T) {
	for rail, transactions := range map[string]bool{"commands": false, "transactions": true} {
		t.Run(rail, func(t *testing.T) {
			e := unsettledRefreshRIB(t, transactions)
			e.sentLate()
			target := replayDestination{peer: netip.MustParseAddr(postponedTestPeer), owner: postponedTestOwner, session: postponedTestSession}
			held := e.rib.refreshBracketOf(target, family.IPv4Unicast)
			held.excluding++
			e.refresh(false)
			require.Empty(t, e.taken())
			held.excluding--

			e.after(time.Second)
			require.Equal(t, []string{peerMarkerBoRR}, e.taken())
			e.applyLate(t, false)
			e.after(0)
			requireRefresh(t, append([]string{peerMarkerBoRR}, e.taken()...), true,
				unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
		})
	}
}

// TestRefreshWhoseSentEventNeverComesEndsWithoutEoRR never delivers the sent event of
// the last UPDATE before the BoRR.
//
// VALIDATES: 10 seconds after the BoRR the recorded routes leave, no EoRR does, nothing
// is kept, and the log names the reason and the repair. No time brings an EoRR. Once a
// later event is applied, a refresh is answered whole, the owed one and the next one.
// PREVENTS: an EoRR that tells the peer "that is everything" when Ze knows that it is
// not, and a refresh that waits for the rest of the session.
// MUTATION: in answerOpened, leave offers.unrecorded false (an EoRR leaves).
func TestRefreshWhoseSentEventNeverComesEndsWithoutEoRR(t *testing.T) {
	eachRefresh(t, func(t *testing.T, e *offerEngine, asker refreshAsker) {
		log := captureRIBLog(t)
		e.sentLate()
		asker.ask(t, e)
		e.after(9 * time.Second)
		require.Equal(t, []string{peerMarkerBoRR}, e.taken())
		e.after(time.Second)
		requireRefresh(t, append([]string{peerMarkerBoRR}, e.taken()...), false, unsettledFirst, unsettledSecond, unsettledThird)
		require.Empty(t, e.rib.postponed.kept)
		require.Contains(t, log.String(), errSentRoutesUnrecorded.Error())
		require.Contains(t, log.String(), "ze clear bgp rib out "+postponedTestPeer+" family ipv4/unicast")
		e.after(time.Hour)
		require.Empty(t, e.taken(), "nothing repeats without the event")

		e.applyLate(t, false)
		e.after(0)
		requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
		e.refresh(false)
		requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
	})
}

// TestRefreshIsSentAgainAfterLateEvent applies the sent event of the last UPDATE before
// the BoRR a minute after the wait for it ran out.
//
// VALIDATES: nobody asks again, and one whole refresh leaves with a BoRR of its own: the
// four routes, then the EoRR. It leaves once. A request in between is answered at once with
// a BoRR of its own. The end of the session drops what is owed.
// PREVENTS: a peer that removes stale routes at its own upper bound (RFC 7313 Section 4)
// and then misses the route that Ze did not send again, and a refresh on the next session.
// MUTATION: in settlePostponedRefreshLocked, drop the oweRefreshLocked call (nothing
// follows the event); in dropPostponedRefreshesLocked, drop the loop over owed.
func TestRefreshIsSentAgainAfterLateEvent(t *testing.T) {
	endWithoutEvent := func(t *testing.T, e *offerEngine) {
		t.Helper()
		e.sentLate()
		e.refresh(false)
		e.after(10 * time.Second)
		requireRefresh(t, e.taken(), false, unsettledFirst, unsettledSecond, unsettledThird)
		require.Len(t, e.rib.postponed.owed, 1)
	}
	for rail, transactions := range map[string]bool{"commands": false, "transactions": true} {
		for event, forked := range map[string]bool{"internal event": false, "forked event": true} {
			t.Run("late, "+rail+", "+event, func(t *testing.T) {
				e := unsettledRefreshRIB(t, transactions)
				endWithoutEvent(t, e)
				e.after(time.Minute)
				require.Empty(t, e.taken())

				e.applyLate(t, forked)
				e.after(0)
				requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
				e.after(time.Hour)
				require.Empty(t, e.taken(), "one refresh")
				require.Empty(t, e.rib.postponed.owed)
				require.Empty(t, e.rib.postponed.kept)
			})
		}
	}
	t.Run("asked again before the event", func(t *testing.T) {
		e := unsettledRefreshRIB(t, true)
		endWithoutEvent(t, e)
		e.refresh(false)
		require.Equal(t, []string{peerMarkerBoRR}, e.taken())
		e.applyLate(t, false)
		e.after(0)
		requireRefresh(t, append([]string{peerMarkerBoRR}, e.taken()...), true,
			unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
		e.after(time.Hour)
		require.Empty(t, e.taken(), "one refresh answers the request and the owed one")
		require.Empty(t, e.rib.postponed.owed)
	})
	t.Run("the session ends", func(t *testing.T) {
		e := unsettledRefreshRIB(t, true)
		endWithoutEvent(t, e)
		e.rib.peerMu.Lock()
		e.rib.retireReplaySessionLocked(postponedTestOwner, postponedTestSession)
		e.rib.peerMu.Unlock()
		require.Empty(t, e.rib.postponed.owed)
		e.after(time.Hour)
		require.Empty(t, e.taken())
	})
}

// TestSecondRefreshBesideOneThatWaitsIsAnsweredSoon has two callers pass the look for a
// kept refresh before either is kept, as a ROUTE-REFRESH and a command on two goroutines
// can. Each of them sends a BoRR, and the event of the UPDATE before it is missing.
//
// VALIDATES: the event comes, and the whole refresh leaves a second after the second BoRR.
// PREVENTS: an answer that waits the 10 seconds of the first BoRR, because the event no
// longer finds what it has to wake.
// MUTATION: in keepPostponedRefresh, call earlier.restart in place of restartSoon.
func TestSecondRefreshBesideOneThatWaitsIsAnsweredSoon(t *testing.T) {
	e := unsettledRefreshRIB(t, true)
	e.sentLate()
	target := replayDestination{peer: netip.MustParseAddr(postponedTestPeer), owner: postponedTestOwner, session: postponedTestSession}
	for range 2 {
		_, kept := e.rib.postponeUnfinished(target, family.IPv4Unicast, e.rib.answerRefresh(t.Context(), target, family.IPv4Unicast))
		require.True(t, kept)
	}
	require.Equal(t, []string{peerMarkerBoRR, peerMarkerBoRR}, e.taken())

	e.applyLate(t, false)
	e.after(time.Second)
	requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
	e.after(time.Hour)
	require.Empty(t, e.taken(), "one answer")
}

// TestOwnerExcludedResendWaitsForRoutesSentBeforeTheBoRR sends a new prefix to the peer
// just before the BoRR of `clear bgp rib out-excluding-owner`. The command runs beside
// the goroutine that applies the events. Without replay transactions this fixture gives
// the command no answer to read, so only the other rail is tested.
//
// VALIDATES: the command waits for the sent event, sends the four routes and the EoRR
// after one BoRR, and succeeds. When the event never comes it fails with the reason once
// its own time ended, and no EoRR leaves.
// PREVENTS: an EoRR on which the peer removes the prefix.
// MUTATION: in resendExcludedFamily, drop the refreshReadable call.
func TestOwnerExcludedResendWaitsForRoutesSentBeforeTheBoRR(t *testing.T) {
	t.Run("the event comes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := unsettledRefreshRIB(t, true)
			e.rib.deferClk = nil // The clock of the bubble.
			e.sentLate()
			applied := make(chan struct{})
			go func() {
				defer close(applied)
				time.Sleep(1500 * time.Millisecond) // On the clock of the bubble.
				e.applyLate(t, false)
			}()
			require.NoError(t, askOwnerExcluded(e))
			<-applied
			requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
		})
	})
	t.Run("the event never comes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := unsettledRefreshRIB(t, true)
			e.rib.deferClk = nil
			e.sentLate()
			require.ErrorContains(t, askOwnerExcluded(e), errSentRoutesUnrecorded.Error())
			require.Equal(t, []string{peerMarkerBoRR}, e.taken())
		})
	})
}

// TestOwnerExcludedResendRestartsRefreshThatWaits runs the owner-excluded command while
// a refresh of the same family waits between its BoRR and its routes.
//
// VALIDATES: the command sends its own pair of markers. A second later the refresh starts
// again with a new BoRR and sends everything.
// PREVENTS: routes and an EoRR of the refresh that belong to no BoRR of it.
// MUTATION: in restartPostponedRefresh, return when only opened is set.
func TestOwnerExcludedResendRestartsRefreshThatWaits(t *testing.T) {
	e := unsettledRefreshRIB(t, true)
	e.sentLate()
	e.refresh(false)
	require.Equal(t, []string{peerMarkerBoRR}, e.taken())
	e.applyLate(t, false)
	require.NoError(t, askOwnerExcluded(e))
	requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)

	asked := e.asked
	e.after(time.Second)
	require.Equal(t, asked+1, e.asked, "a BoRR of its own")
	requireRefresh(t, e.taken(), true, unsettledFirst, unsettledSecond, unsettledThird, unsettledOther)
}

// TestRefreshOfSessionJoinedLateSendsNoEoRR asks on a session that ran before bgp-rib
// joined it. The last UPDATE left before, so its sent event never comes.
//
// VALIDATES: the recorded routes leave and no EoRR does. Nothing stays owed, and a later
// event of the session starts no refresh.
// PREVENTS: an EoRR on which the peer removes the routes that it was sent before bgp-rib
// joined the session.
// MUTATION: in sentUpdateAppliedLocked, answer true for a session with no applied event;
// in settlePostponedRefreshLocked, drop the test of attachedObserver.
func TestRefreshOfSessionJoinedLateSendsNoEoRR(t *testing.T) {
	e := unsettledRefreshRIB(t, true)
	e.rib.peerMeta[postponedTestOwner].attachedObserver = true
	e.sentLate()
	e.refresh(false)
	require.Equal(t, []string{peerMarkerBoRR}, e.taken())
	e.after(10 * time.Second)
	requireRefresh(t, append([]string{peerMarkerBoRR}, e.taken()...), false, unsettledFirst, unsettledSecond, unsettledThird)

	require.Empty(t, e.rib.postponed.owed)
	e.applyLate(t, false)
	e.after(time.Hour)
	require.Empty(t, e.taken())
}

// reloadedRoute binds an engine that names UPDATE last in its answer to each BoRR of an
// ordinary neighbor, once the start of the session is long over. applyConfigured delivers
// the sent event of UPDATE 3191, the configured route.
func reloadedRoute(t *testing.T, native bool, last *uint64) *sentEventEngine {
	t.Helper()
	e := newSentEventEngine(t, native, func(*sentEventEngine) {})
	d := e.rib.selectedDispatch
	require.NoError(t, d.setRefreshWriters(func(work context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
		output, err := e.marker(work, input)
		if err != nil {
			return output, err
		}
		if input.Action == rpc.SelectedRefreshBegin {
			output.LastUpdateID = *last
		}
		return output, nil
	}, d.configured))
	e.up()
	e.applyEndOfRIB()
	time.Sleep(time.Minute) // sleep(test-clock): advance synctest bubble clock past initial ready settlement
	require.Equal(t, []string{wireReady}, e.sent())
	return e
}

// TestOrdinaryRefreshWaitsForConfiguredRouteOfReload has a reload write a configured
// route to an ordinary neighbor just before the BoRR of a refresh, long after the start
// of the session. bgp-rib is the selecting owner, which is the default.
//
// VALIDATES: the BoRR leaves alone, on both delivery rails. The wait holds back no other
// route, and is no fault. Within a second after the sent event is applied, the configured
// route and the EoRR leave, with no second BoRR.
// PREVENTS: an EoRR on which the neighbor removes a route that the operator just
// configured, and that nothing sends again.
// MUTATION: in sentEventOwed, drop the configuredRecorded test. The configured route is
// missing from the answer.
func TestOrdinaryRefreshWaitsForConfiguredRouteOfReload(t *testing.T) {
	for rail, native := range map[string]bool{"internal": true, "forked": false} {
		t.Run(rail, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				last := uint64(3191)
				e := reloadedRoute(t, native, &last)
				e.ask()
				time.Sleep(2500 * time.Millisecond)
				e.requireWaitingRefresh()
				require.Equal(t, []string{wireReady, wireBoRR}, e.sent())

				route := selectedDispatchRoute(25, 0x1197)
				require.NoError(t, e.rib.selectedDispatch.publish(&route))
				require.Equal(t, []string{wireReady, wireBoRR, "route"}, e.sent(), "the refresh holds back no route")

				e.applyConfigured()
				time.Sleep(time.Second)
				whole := []string{wireReady, wireBoRR, "route", "replay", wireConfigured, wireEoRR}
				require.Equal(t, whole, e.sent())

				e.ask()
				require.Equal(t, append(whole, wireBoRR, "replay", wireConfigured, wireEoRR), e.sent(), "a later refresh is answered at once")
			})
		})
	}
}

// TestOrdinaryRefreshWithoutSentEventSendsNoEoRR never delivers the sent event of the
// last UPDATE before the BoRR of an ordinary neighbor.
//
// VALIDATES: 10 seconds after the BoRR the recorded configured route leaves and no EoRR
// does. The log names the reason and the repair, and `request bgp rib refresh-selected`
// fails with it. The worker waits for nothing more, and the next refresh is whole once a
// later event is applied.
// PREVENTS: an EoRR that tells the neighbor "that is everything" when Ze knows that it is
// not, a command that calls such a refresh settled, and a worker that waits for ever.
// MUTATION: in refreshStep, drop the test of refresh.unrecorded (an EoRR leaves).
func TestOrdinaryRefreshWithoutSentEventSendsNoEoRR(t *testing.T) {
	log := captureRIBLogs(t)
	synctest.Test(t, func(t *testing.T) {
		last := uint64(3200)
		e := reloadedRoute(t, true, &last)
		e.applyConfigured()
		command, cancel := context.WithTimeout(t.Context(), rpc.CancellableRequestTimeout)
		defer cancel()
		_, err := e.rib.refreshSelected(command, boundFamilyRequest{peer: sentEventPeer, owner: sentEventOwner,
			session: sentEventSession, family: family.IPv4Unicast})
		require.ErrorIs(t, err, errSentRoutesUnrecorded)
		require.Equal(t, []string{wireReady, wireBoRR, wireConfigured}, e.sent())
		require.Empty(t, e.rib.selectedDispatch.unsettledStatus())
		require.Contains(t, log.String(), errSentRoutesUnrecorded.Error())
		require.Contains(t, log.String(), "ze clear bgp rib out "+sentEventPeer.String()+" family ipv4/unicast")

		e.rib.noteSentApplied(sentEventOwner, sentEventSession, last)
		e.ask()
		require.Equal(t, []string{wireReady, wireBoRR, wireConfigured, wireBoRR, wireConfigured, wireEoRR}, e.sent())
	})
}

// repeatOwed runs the retry worker once when something woke it, and answers whether it did.
func (e *sentEventEngine) repeatOwed() bool {
	synctest.Wait()
	select {
	case <-e.rib.aggregateRetryWake:
		e.rib.retryPostponedRefreshes(e.t.Context())
		return true
	default:
		return false
	}
}

// TestOrdinaryRefreshIsSentAgainAfterLateEvent applies the sent event of a configured
// route a minute after the refresh of an ordinary neighbor ended without it.
//
// VALIDATES: the event starts one whole refresh with a BoRR of its own, the configured
// route in it and an EoRR. No request of the neighbor and no command is needed. Nothing
// is owed after it, after the end of the session, or on a session that bgp-rib joined
// while it ran.
// PREVENTS: a neighbor that removes stale routes at its own upper bound (RFC 7313
// Section 4) and then misses the configured route.
// MUTATION: in endUnrecordedRefresh, drop the oweRefresh call (nothing follows the event)
// or the test of attached.
func TestOrdinaryRefreshIsSentAgainAfterLateEvent(t *testing.T) {
	ended := []string{wireReady, wireBoRR}
	endWithoutEvent := func(t *testing.T, native bool, before func(*sentEventEngine)) *sentEventEngine {
		t.Helper()
		last := uint64(3191)
		e := reloadedRoute(t, native, &last)
		e.rib.aggregateRetryWake = make(chan struct{}, 1)
		before(e)
		e.ask()
		time.Sleep(time.Minute) // sleep(test-clock): advance synctest bubble clock past refresh wait bound
		require.Equal(t, ended, e.sent())
		return e
	}
	for rail, native := range map[string]bool{"internal": true, "forked": false} {
		t.Run(rail, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				e := endWithoutEvent(t, native, func(*sentEventEngine) {})
				require.False(t, e.repeatOwed())

				e.applyConfigured()
				require.True(t, e.repeatOwed())
				whole := append(slices.Clone(ended), wireBoRR, wireConfigured, wireEoRR)
				require.Equal(t, whole, e.sent())
				time.Sleep(time.Hour)
				require.False(t, e.repeatOwed())
				require.Equal(t, whole, e.sent(), "one refresh")
				require.Empty(t, e.rib.postponed.owed)
				require.Empty(t, e.rib.postponed.kept)
			})
		})
	}
	t.Run("the session ends", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := endWithoutEvent(t, true, func(*sentEventEngine) {})
			require.Len(t, e.rib.postponed.owed, 1)
			earlyRefreshState(t, e.rib, true, true, sentEventPeer, sentEventOwner, sentEventSession, false)
			require.Equal(t, ended, e.sent())
			require.Empty(t, e.rib.postponed.owed)
		})
	})
	t.Run("joined while it ran", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			e := endWithoutEvent(t, true, func(e *sentEventEngine) {
				e.rib.selectedDispatch.noteAttached(sentEventPeer, sentEventSession)
			})
			require.Empty(t, e.rib.postponed.owed)
			e.applyConfigured()
			require.False(t, e.repeatOwed())
			require.Equal(t, ended, e.sent())
		})
	})
}

// TestOrdinaryRefreshNeedsNoEventOfSelectedRoutes asks for a refresh behind selected
// routes whose sent events bgp-rib has not applied. The engine leaves the UPDATEs of the
// selection out of its answer, so it names the configured route (the reactor half is
// TestSelectedBoRRLeavesOutSelectedOutput).
//
// VALIDATES: the whole refresh, with its EoRR, leaves at once.
// PREVENTS: a refresh that waits for the events of a large selected push, and then ends
// without an EoRR although nothing is missing.
// MUTATION: in sentUpdateAppliedLocked, compare with < in place of <=.
func TestOrdinaryRefreshNeedsNoEventOfSelectedRoutes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		last := uint64(3191)
		e := reloadedRoute(t, true, &last)
		e.applyConfigured()
		route := selectedDispatchRoute(26, 0x1198)
		require.NoError(t, e.rib.selectedDispatch.publish(&route))
		require.Equal(t, []string{wireReady, "route"}, e.sent())

		before := time.Now()
		e.ask()
		require.Equal(t, []string{wireReady, "route", wireBoRR, "replay", wireConfigured, wireEoRR}, e.sent())
		require.Equal(t, before, time.Now())
	})
}
