// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh asked for before the UP event of its session.
// Related: rib_refresh_postponed.go -- keepEarlyRefresh, answerEarlyRefreshes
// Related: rfc7313_refresh_before_end_of_rib_test.go -- endOfRIBEngine, the engine the last two tests answer from
package rib

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// earlyRefreshState delivers a state event of one session on one delivery rail: the
// structured event of a compiled-in bgp-rib, or the JSON event of a forked one.
func earlyRefreshState(t *testing.T, r *RIBManager, native, selected bool, peer netip.Addr, owner, session uint64, up bool) {
	t.Helper()
	if native {
		state := rpc.SessionStateDown
		if up {
			state = rpc.SessionStateUp
		}
		r.dispatchStructured(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerAddress: peer.String(),
			PeerOwner: owner, State: state, SelectedDestination: selected, DestinationSession: session})
		return
	}
	state := "down"
	if up {
		state = "up"
	}
	payload, err := json.Marshal(Event{Type: "state", PeerOwner: owner, State: state, SelectedDestination: selected,
		DestinationSession: session, Peer: fmt.Appendf(nil, `{"remote":{"address":%q}}`, peer.String())})
	require.NoError(t, err)
	r.dispatchText(string(payload))
}

// TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB delivers the ROUTE-REFRESH of a
// neighbor before the UP event of its session, as the engine does while the startup
// convergence hold keeps that event back. bgp-rib is the selecting owner. The engine
// refuses a BoRR until the readiness report, which the End-of-RIB waits for.
//
// VALIDATES: AC-14 (a) and (e) during the hold: the first route leaves, then the
// report, and then one BoRR, the route and one EoRR, for two requests. It holds on both
// delivery rails.
// PREVENTS: "ordinary refresh was refused", with the request of the neighbor lost.
// Break: in settlePeerTransition, queue the early refreshes when the peer is not up.
//
// RFC requirement: RFC7313-4-6 positive -- the BoRR for a request that came before the UP event is accepted after the End-of-RIB can leave, and the refresh follows it.
// RFC requirement: RFC2918-4-3 positive -- a ROUTE-REFRESH that came before the UP event of its session is answered with the current route.
func TestRFC7313RefreshBeforePeerUpIsAnsweredAfterEndOfRIB(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("native=%t", native), func(t *testing.T) {
			family.RegisterTestFamilies()
			ctx := selectedDispatchContext(t)
			r := newTestRIBManager(t)
			t.Cleanup(r.shutdownReceivedSources)
			peer := netip.MustParseAddr("192.0.2.181")
			const owner uint64 = 1181
			const session uint64 = 2181
			order := make(chan string, 16)
			reported := false // worker only
			d, err := newSelectedDispatch(ctx, func(_ context.Context, input rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
				if input.Refresh {
					order <- "replay"
				} else {
					order <- "route"
				}
				return selectedDispatchAnswer(input, rpc.SelectedWritten), nil
			}, func(context.Context, string, uint64) error {
				reported = true
				order <- "ready"
				return nil
			}, nil)
			require.NoError(t, err)
			r.selectedDispatch = d
			require.NoError(t, d.setRefreshSender(func(_ context.Context, input rpc.SelectRefreshInput) (*rpc.SelectRefreshOutput, error) {
				output := selectedRefreshReceipt(input)
				if !reported {
					order <- "borr refused"
					output.Outcome, output.FailureCause = rpc.SelectedRefreshOutcomeUnspecified, rpc.SelectedFailureEndOfRIBNotSent
					refusal := output.Err()
					return output, refusal
				}
				if input.Action == rpc.SelectedRefreshEnd {
					order <- "eorr"
				} else {
					order <- "borr"
				}
				return output, nil
			}))
			route := selectedDispatchRoute(18, 0x1181)
			require.NoError(t, d.publish(&route))

			ordinaryRefresh(t, r, native, peer, owner, session, true, family.IPv4Unicast)
			ordinaryRefresh(t, r, native, peer, owner, session, true, family.IPv4Unicast)
			require.Empty(t, order, "nothing leaves before the UP event")
			earlyRefreshState(t, r, native, true, peer, owner, session, true)

			for _, want := range []string{"route", "borr refused", "ready", "borr", "replay", "eorr"} {
				require.Equal(t, want, selectedDispatchAwait(t, ctx, order))
			}
			require.NoError(t, d.barrier(ctx, peer))
			require.Empty(t, order, "two requests are one answer")
			require.Empty(t, r.postponed.early, "the UP event took what was kept")
		})
	}
}

// earlyRefreshRIB is postponedRefreshRIB before the first UP event of the session of
// owner 703. The route the fixture recorded stands for what that session is sent.
func earlyRefreshRIB(t *testing.T) *endOfRIBEngine {
	t.Helper()
	e := postponedRefreshRIB(t)
	e.rib.dispatchHook = func(string) {}
	delete(e.rib.peerUp, postponedTestOwner)
	delete(e.rib.peerMeta, postponedTestOwner)
	return e
}

// TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner is the same request where bgp-rib
// is not the selecting owner, so that it answers from the Adj-RIB-Out.
//
// VALIDATES: AC-14 (a) and (e) during the hold: nothing leaves before the End-of-RIB,
// and one BoRR, the route and one EoRR after it, on both delivery rails.
// PREVENTS: the request dropped with a debug line, because the session was not up.
// Break: in settlePeerTransition, queue the early refreshes when the peer is not up.
//
// RFC requirement: RFC7313-4-6 positive -- the BoRR for a request that came before the UP event is sent once the End-of-RIB is.
// RFC requirement: RFC2918-4-3 positive -- a ROUTE-REFRESH that came before the UP event of its session is answered from the Adj-RIB-Out.
func TestRFC7313RefreshBeforePeerUpWithoutSelectingOwner(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("native=%t", native), func(t *testing.T) {
			e := earlyRefreshRIB(t)
			peer := netip.MustParseAddr(postponedTestPeer)
			ordinaryRefresh(t, e.rib, native, peer, postponedTestOwner, postponedTestSession, false, family.IPv4Unicast)
			ordinaryRefresh(t, e.rib, native, peer, postponedTestOwner, postponedTestSession, false, family.IPv4Unicast)
			earlyRefreshState(t, e.rib, native, false, peer, postponedTestOwner, postponedTestSession, true)
			e.after(time.Second)
			require.Empty(t, e.wire[postponedTestOwner])

			e.sendEndOfRIB(!native)
			e.after(0)
			whole := []string{peerMarkerBoRR, "route", peerMarkerEoRR}
			require.Equal(t, whole, e.wire[postponedTestOwner])
			e.after(time.Minute)
			require.Equal(t, whole, e.wire[postponedTestOwner], "two requests are one answer")
		})
	}
}

// TestRefreshWithoutPeerStateKeepsOneSession asks on two sessions of one neighbor when
// bgp-rib gets no state event of it: its bus filter passes `bgp:refresh` alone.
//
// VALIDATES: a request keeps both families of the new session and drops what the earlier
// session asked for. What another neighbor asked for stays.
// PREVENTS: a neighbor that adds an entry with each session, without end.
// Break: in keepEarlyRefresh, drop the loop that deletes the entries of other sessions.
func TestRefreshWithoutPeerStateKeepsOneSession(t *testing.T) {
	const otherOwner uint64 = 704
	peer, other := netip.MustParseAddr(postponedTestPeer), netip.MustParseAddr("192.0.2.74")
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("native=%t", native), func(t *testing.T) {
			family.RegisterTestFamilies()
			e := earlyRefreshRIB(t)
			ordinaryRefresh(t, e.rib, native, other, otherOwner, postponedTestSession, false, family.IPv4Unicast)
			ordinaryRefresh(t, e.rib, native, peer, postponedTestOwner, postponedTestSession, false, family.IPv4Unicast)
			ordinaryRefresh(t, e.rib, native, peer, postponedTestOwner, postponedTestSession+1, false, family.IPv4Unicast)
			ordinaryRefresh(t, e.rib, native, peer, postponedTestOwner, postponedTestSession+1, false, family.IPv6Unicast)

			next := replayDestSession{owner: postponedTestOwner, session: postponedTestSession + 1}
			require.Equal(t, map[postponedRefreshKey]struct{}{
				{destination: replayDestSession{owner: otherOwner, session: postponedTestSession}, family: family.IPv4Unicast}: {},
				{destination: next, family: family.IPv4Unicast}:                                                                {},
				{destination: next, family: family.IPv6Unicast}:                                                                {},
			}, e.rib.postponed.early)
		})
	}
}

// TestRefreshBeforePeerUpEndsWithItsSession ends the session before its UP event came,
// and brings up the next one.
//
// VALIDATES: AC-14 (f) during the hold: the next session is sent nothing for the request
// of the one that ended, and nothing is kept for the ended one. A peer with `rib from
// disable` gets no answer of bgp-rib either, because the reactor has the request.
// PREVENTS: a refresh sent on a session that did not ask, an entry left behind by each
// session that ends during the hold, and two answers to one request.
// Break: in rememberRefreshSession, drop the call of dropPostponedRefreshesLocked for
// "nothing is kept"; in answerEarlyRefreshes, drop the ribFromDisable test for the last case.
func TestRefreshBeforePeerUpEndsWithItsSession(t *testing.T) {
	peer := netip.MustParseAddr(postponedTestPeer)
	for _, native := range []bool{false, true} {
		t.Run(fmt.Sprintf("session ends first, native=%t", native), func(t *testing.T) {
			e := earlyRefreshRIB(t)
			ordinaryRefresh(t, e.rib, native, peer, postponedTestOwner, postponedTestSession, false, family.IPv4Unicast)
			require.Len(t, e.rib.postponed.early, 1)
			earlyRefreshState(t, e.rib, native, false, peer, postponedTestOwner, postponedTestSession, false)
			require.Empty(t, e.rib.postponed.early, "nothing is kept for a session that ended")

			earlyRefreshState(t, e.rib, native, false, peer, postponedTestOwner, postponedTestSession+1, true)
			e.endOfRIB[postponedTestOwner] = true
			e.deliverEndOfRIB(!native, postponedTestSession+1)
			e.after(time.Minute)
			require.Zero(t, e.asked)
			require.Empty(t, e.wire[postponedTestOwner])
		})
	}

	t.Run("rib from disable at the UP event", func(t *testing.T) {
		e := earlyRefreshRIB(t)
		ordinaryRefresh(t, e.rib, true, peer, postponedTestOwner, postponedTestSession, false, family.IPv4Unicast)
		e.rib.dispatchStructured(&rpc.StructuredEvent{EventType: rpc.EventKindState, PeerAddress: postponedTestPeer,
			PeerOwner: postponedTestOwner, State: rpc.SessionStateUp, DestinationSession: postponedTestSession, RIBFromDisable: true})
		e.sendEndOfRIB(false)
		e.after(time.Minute)
		require.Zero(t, e.asked)
		require.Empty(t, e.wire[postponedTestOwner])
	})
}
