// Design: docs/architecture/plugin/rib-storage-design.md -- a refresh asked for before the End-of-RIB.
package rib

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	postponedTestOwner   uint64 = 703
	postponedTestSession uint64 = 43
	postponedTestPeer           = "192.0.2.71"
)

// endOfRIBEngine stands for the engine's marker admission. It refuses a BoRR of
// IPv4 unicast on one session until that session's End-of-RIB is sent, and
// records what every other request would put on the wire, by destination owner.
type endOfRIBEngine struct {
	rib      *RIBManager
	clock    *sim.FakeClock
	endOfRIB map[uint64]bool
	wire     map[uint64][]string
	asked    int
	// plain is an engine whose peers did not negotiate enhanced route refresh:
	// it accepts each marker and writes none.
	plain bool
	// onRefusal runs between a refusal and its answer.
	onRefusal func()
}

// postponedRefreshRIB holds one advertised IPv4 unicast route for each of three
// peers. The engine it answers to has sent the End-of-RIB to all but owner 703.
func postponedRefreshRIB(t *testing.T) *endOfRIBEngine {
	t.Helper()
	engine := &endOfRIBEngine{
		rib:      ownerExcludedResendFixture(t),
		clock:    sim.NewFakeClock(time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)),
		endOfRIB: map[uint64]bool{701: true, 702: true},
		wire:     map[uint64][]string{},
	}
	engine.rib.deferClk = engine.clock
	engine.rib.aggregateRetryWake = make(chan struct{}, 1)
	engine.rib.updateHook = func(string, map[string]any) {}
	engine.rib.updateRefuseHook = func(input rpc.UpdateRouteInput) error {
		sent := "route"
		if input.PeerMarker != "" {
			if engine.plain {
				return nil
			}
			sent = input.PeerMarker
		}
		if sent == peerMarkerBoRR {
			engine.asked++
			if !engine.endOfRIB[input.DestinationOwner] {
				if engine.onRefusal != nil {
					engine.onRefusal()
				}
				return rpc.ErrEndOfRIBNotSent
			}
		}
		engine.wire[input.DestinationOwner] = append(engine.wire[input.DestinationOwner], sent)
		return nil
	}
	return engine
}

// refresh delivers the peer's ROUTE-REFRESH for IPv4 unicast on one delivery
// rail: the structured event of a compiled-in bgp-rib, or the JSON event of a
// forked one.
func (e *endOfRIBEngine) refresh(forked bool) {
	if forked {
		e.rib.queueSelectedRefresh(postponedTestPeer, postponedTestOwner, postponedTestSession, false, family.IPv4Unicast)
		return
	}
	e.rib.handleRefreshStructured(&rpc.StructuredEvent{
		PeerAddress: postponedTestPeer, PeerOwner: postponedTestOwner, DestinationSession: postponedTestSession,
		RawMessage: &bgptypes.RawMessage{RawBytes: []byte{0, 1, 0, 1}},
	})
}

// sendEndOfRIB lets the engine send the End-of-RIB, then delivers its sent event
// on the same rail.
func (e *endOfRIBEngine) sendEndOfRIB(forked bool) {
	e.endOfRIB[postponedTestOwner] = true
	e.deliverEndOfRIB(forked, postponedTestSession)
}

// deliverEndOfRIB delivers the sent event of an End-of-RIB written on session.
func (e *endOfRIBEngine) deliverEndOfRIB(forked bool, session uint64) {
	marker := []byte{0, 0, 0, 0}
	if forked {
		e.rib.handleSent(&Event{PeerOwner: postponedTestOwner, DestinationSession: session, RawUpdateBytes: marker})
		return
	}
	e.rib.handleSentStructured(&rpc.StructuredEvent{
		PeerAddress: postponedTestPeer, PeerOwner: postponedTestOwner, DestinationSession: session,
		RawMessage: &bgptypes.RawMessage{WireUpdate: wireu.NewWireUpdate(marker, 0)},
	})
}

// after runs the retry worker's step once wait has passed.
func (e *endOfRIBEngine) after(wait time.Duration) {
	e.clock.Add(wait)
	e.rib.retryPostponedRefreshes(context.Background())
}

// TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt asks bgp-rib for a refresh
// before the engine sent the End-of-RIB, on each path that answers one.
//
// VALIDATES: nothing leaves for the family before the End-of-RIB; after it the
// peer gets one BoRR, the route and one EoRR, however often it was asked; a
// session that ends first leaves nothing for the next; `clear bgp rib out` and
// the peer-group replay report the family as postponed; the owner-excluded
// resend fails and keeps nothing; a session with no enhanced route refresh gets
// its route at once.
// PREVENTS: a refresh answered by routes and an EoRR with no BoRR, which is what
// the peer got when the refusal was read as "no BoRR is owed here".
// Break: in beginRefresh, drop the ErrEndOfRIBNotSent return for "peer asks",
// and in resendFamiliesBracketed drop it for "clear" and "peer-group".
//
// RFC requirement: RFC7313-4-6 positive -- the BoRR is sent once the End-of-RIB is.
// RFC requirement: RFC7313-4-6 negative -- no BoRR, route or EoRR leaves before it.
// RFC requirement: RFC7313-4-1 positive -- the postponed answer to the peer's request starts with a BoRR.
// RFC requirement: RFC7313-4-13 positive -- the postponed locally initiated refresh starts with a BoRR.
func TestRFC7313RefreshBeforeEndOfRIBIsAnsweredAfterIt(t *testing.T) {
	whole := []string{peerMarkerBoRR, "route", peerMarkerEoRR}
	clearOut := func(t *testing.T, e *endOfRIBEngine, selector string) map[string]any {
		t.Helper()
		status, data, err := e.rib.handleCommand("clear bgp rib out", "*", []string{selector, "family", "ipv4/unicast"})
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		answer, ok := data.(map[string]any)
		require.True(t, ok)
		return answer
	}

	for name, forked := range map[string]bool{"peer asks, structured events": false, "peer asks, JSON sent event": true} {
		t.Run(name, func(t *testing.T) {
			e := postponedRefreshRIB(t)
			e.refresh(forked)
			e.refresh(forked)
			e.refresh(forked)
			e.after(time.Second)
			require.Equal(t, 1, e.asked, "a kept family waits for the End-of-RIB")
			require.Empty(t, e.wire[postponedTestOwner])

			<-e.rib.aggregateRetryWake
			e.sendEndOfRIB(forked)
			require.Len(t, e.rib.aggregateRetryWake, 1, "the sent event wakes the worker")
			e.after(0)
			require.Equal(t, whole, e.wire[postponedTestOwner])
			e.after(time.Minute)
			require.Equal(t, whole, e.wire[postponedTestOwner], "three requests are one answer")
		})
	}

	t.Run("clear", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		answer := clearOut(t, e, postponedTestPeer)
		require.Equal(t, 0, answer["resent"])
		require.Equal(t, 0, answer["refused"], "a postponed route is not a refused one")
		rows, ok := answer[ribevents.PostponedRefreshesKey].([]ribevents.PostponedRefresh)
		require.True(t, ok)
		require.Len(t, rows, 1)
		require.Equal(t, postponedTestPeer, rows[0].Address)
		require.Equal(t, "ipv4/unicast", rows[0].Family)
		require.Contains(t, rows[0].Reason, "has not sent its End-of-RIB")
		require.Contains(t, rows[0].AnsweredWhen, "End-of-RIB")
		require.Empty(t, e.wire[postponedTestOwner])

		e.sendEndOfRIB(false)
		e.after(0)
		require.Equal(t, whole, e.wire[postponedTestOwner])
		require.NotContains(t, clearOut(t, e, postponedTestPeer), ribevents.PostponedRefreshesKey)
	})

	t.Run("session ends first", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		e.refresh(false)
		e.rib.peerMu.Lock()
		e.rib.retireReplaySessionLocked(postponedTestOwner, postponedTestSession)
		e.rib.peerMeta[postponedTestOwner].refreshSession = postponedTestSession + 1
		e.rib.peerMu.Unlock()
		e.endOfRIB[postponedTestOwner] = true
		e.deliverEndOfRIB(false, postponedTestSession+1)
		e.after(time.Minute)
		require.Equal(t, 1, e.asked)
		require.Empty(t, e.wire[postponedTestOwner])
	})

	t.Run("no End-of-RIB owed", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		e.endOfRIB[postponedTestOwner] = true
		e.refresh(false)
		require.Equal(t, whole, e.wire[postponedTestOwner], "the answer leaves with the request")
	})

	t.Run("no enhanced route refresh", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		e.plain = true
		e.refresh(false)
		require.Equal(t, []string{"route"}, e.wire[postponedTestOwner], "the route leaves with the request, before the End-of-RIB")
		e.sendEndOfRIB(false)
		e.after(time.Minute)
		require.Equal(t, []string{"route"}, e.wire[postponedTestOwner], "nothing was kept")
	})

	t.Run("peer-group", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		held := e.rib.replayBound(boundReplayRequest{owner: postponedTestOwner, session: postponedTestSession, family: family.IPv4Unicast})
		require.Equal(t, boundReplayResultPostponed, held.Result)
		require.Contains(t, held.Reason, "ipv4/unicast")
		require.Contains(t, held.Reason, "has not sent its End-of-RIB")
		other := e.rib.replayBound(boundReplayRequest{owner: 702, session: 42, family: family.IPv4Unicast})
		require.Equal(t, "replayed", other.Result)

		e.sendEndOfRIB(false)
		e.after(0)
		require.Equal(t, whole, e.wire[postponedTestOwner])
	})

	t.Run("owner-excluded resend", func(t *testing.T) {
		e := postponedRefreshRIB(t)
		_, _, err := e.rib.handleCommand(ownerExcludedResendCommand, "*", []string{"owner", "701", "family", "ipv4/unicast"})
		require.Error(t, err)
		require.ErrorContains(t, err, postponedTestPeer)
		require.ErrorContains(t, err, "ipv4/unicast")
		require.ErrorContains(t, err, "EOR has not reached")
		require.ErrorContains(t, err, "ze clear bgp rib out "+postponedTestPeer)
		e.sendEndOfRIB(false)
		e.after(time.Minute)
		require.Empty(t, e.wire[postponedTestOwner], "the failed command keeps nothing")
	})
}

// TestPostponedRefreshWithoutTheSentEvent sends the End-of-RIB as a raw packet
// does: the engine then accepts a BoRR, and no sent event comes.
//
// VALIDATES: the worker asks for a BoRR every 10 seconds and goes on waiting
// while it is refused. No route follows the first BoRR the engine accepts. One
// second later the answer starts again with a new BoRR and is whole, and an event
// that arrives in that second ends it at once.
// PREVENTS: a peer that is never answered after a raw End-of-RIB, and an EoRR
// after an incomplete re-advertisement, on which the peer removes every route
// bgp-rib had not recorded yet.
// Break: return nil instead of errRefreshEventsPending in attemptPostponedRefresh
// (never answered), or drop its beginRefresh step and answer (no second BoRR).
func TestPostponedRefreshWithoutTheSentEvent(t *testing.T) {
	restarted := []string{peerMarkerBoRR, peerMarkerBoRR, "route", peerMarkerEoRR}

	raw := postponedRefreshRIB(t)
	raw.refresh(false)
	raw.after(9 * time.Second)
	require.Equal(t, 1, raw.asked)
	raw.after(time.Second)
	require.Equal(t, 2, raw.asked, "asked again after 10 seconds")
	raw.after(9 * time.Second)
	require.Equal(t, 2, raw.asked, "a refusal starts another 10 seconds")
	require.Empty(t, raw.wire[postponedTestOwner])
	raw.endOfRIB[postponedTestOwner] = true
	raw.after(time.Second)
	require.Equal(t, []string{peerMarkerBoRR}, raw.wire[postponedTestOwner])
	raw.after(time.Second)
	require.Equal(t, restarted, raw.wire[postponedTestOwner])
	raw.after(time.Minute)
	require.Equal(t, restarted, raw.wire[postponedTestOwner], "one answer")

	late := postponedRefreshRIB(t)
	late.refresh(false)
	late.endOfRIB[postponedTestOwner] = true
	late.after(10 * time.Second)
	require.Equal(t, []string{peerMarkerBoRR}, late.wire[postponedTestOwner])
	late.deliverEndOfRIB(false, postponedTestSession)
	late.after(0)
	require.Equal(t, restarted, late.wire[postponedTestOwner])
}

// TestPostponedRefreshIgnoresTheEventOfAnotherSession delivers the sent event of
// an End-of-RIB that an earlier session wrote.
//
// VALIDATES: that event starts no answer and leaves no mark, on both delivery
// rails; the event of the session that is owed the refresh does.
// PREVENTS: an early BoRR probe on the new session, and an EoRR on a session
// whose own routes are not recorded yet.
// Break: take the session the RIB holds for the owner in markEndOfRIBApplied.
func TestPostponedRefreshIgnoresTheEventOfAnotherSession(t *testing.T) {
	for name, forked := range map[string]bool{"structured": false, "JSON": true} {
		t.Run(name, func(t *testing.T) {
			e := postponedRefreshRIB(t)
			e.refresh(forked)
			e.deliverEndOfRIB(forked, postponedTestSession-1)
			e.deliverEndOfRIB(forked, 0)
			e.after(0)
			require.Equal(t, 1, e.asked)
			require.Empty(t, e.rib.postponed.endOfRIB)

			e.sendEndOfRIB(forked)
			e.after(0)
			require.Equal(t, []string{peerMarkerBoRR, "route", peerMarkerEoRR}, e.wire[postponedTestOwner])
		})
	}
}

// TestPostponedRefreshSeesTheEventBeforeItIsKept applies the End-of-RIB event
// after the engine refused the BoRR and before the refresh is kept.
//
// VALIDATES: the kept refresh is due at once.
// PREVENTS: a wait of 10 seconds, and a second BoRR, because the one event that
// wakes the refresh came before it.
// Break: drop the endOfRIB lookup in keepPostponedRefresh.
func TestPostponedRefreshSeesTheEventBeforeItIsKept(t *testing.T) {
	e := postponedRefreshRIB(t)
	e.onRefusal = func() { e.sendEndOfRIB(false) }
	e.refresh(false)
	require.Empty(t, e.wire[postponedTestOwner])
	e.after(0)
	require.Equal(t, []string{peerMarkerBoRR, "route", peerMarkerEoRR}, e.wire[postponedTestOwner])
}

// TestPostponedRefreshIsNotAForwardFailure asks again many times.
//
// VALIDATES: the engine's named refusal of a BoRR reaches the caller by name and
// is not reported as a refused forward, while another marker error still is.
// PREVENTS: a warning and a doctor issue each time a waiting refresh is refused.
// Break: make reportsForwardRefusal answer true for every error.
func TestPostponedRefreshIsNotAForwardFailure(t *testing.T) {
	borr := rpc.UpdateRouteInput{PeerMarker: peerMarkerBoRR}
	require.False(t, reportsForwardRefusal(borr, rpc.ErrEndOfRIBNotSent))
	require.True(t, reportsForwardRefusal(borr, errors.New("transport failed")))
	require.True(t, reportsForwardRefusal(rpc.UpdateRouteInput{}, rpc.ErrEndOfRIBNotSent))
}
