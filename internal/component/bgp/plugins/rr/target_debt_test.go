// Design: docs/architecture/plugin/rib-storage-design.md -- what a client can owe, and what ends it
// Related: output_obligation.go -- noteTargetOutputFailure, under test
// Related: rr.go -- the final steps of replayForPeer and sendDepartureBatch, under test
// Related: replay_budget_test.go -- replayRig, the scripted engine and receive store
package rr

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// VALIDATES: a replay whose End-of-RIB request or report was refused, or had no answer
// within its limit, stays owed while its client is up, and holds up no purge. The
// settlement starts its repeat, which asks for the marker and reports again, and sends no
// route a second time.
// PREVENTS: one failed final step that stops every settlement, every validation relay and
// every repeat of the reflector until it is restarted.
func TestFailedFinalStepIsRepeated(t *testing.T) {
	refuse := func(context.Context) error { return errors.New("the engine refused") }
	silent := func(ctx context.Context) error {
		<-ctx.Done()
		return ctx.Err()
	}
	afterMarker := []string{"page", "rule", "eor", "eor", "ready"}
	afterReport := []string{"page", "rule", "eor", "ready", "eor", "ready"}
	for _, test := range []struct {
		name string
		step string
		fail func(context.Context) error
		want []string
	}{
		{name: "marker refused", step: "eor", fail: refuse, want: afterMarker},
		{name: "marker not answered", step: "eor", fail: silent, want: afterMarker},
		{name: "report refused", step: "ready", fail: refuse, want: afterReport},
		{name: "report not answered", step: "ready", fail: silent, want: afterReport},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				source, _ := rig.retained(t)
				rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}}}
				rig.final = func(ctx context.Context, step string) (json.RawMessage, error) {
					if step != test.step {
						return nil, nil
					}
					return nil, test.fail(ctx)
				}
				rig.replay(t)
				require.NotNil(t, rig.rr.peers[rig.client].replayDebt, "the replay stays owed")
				require.NoError(t, rig.rr.unsettledWork())

				rig.final = nil
				rig.purge(t, source)
				require.NoError(t, rig.rr.settleReplays(t.Context()))
				require.Equal(t, test.want, rig.sent())
				require.Equal(t, []string{"180a0000"}, rig.relayed)
				require.Nil(t, rig.rr.peers[rig.client].replayDebt)
				require.Empty(t, rig.rr.sessionReadyOwed)
			})
		})
	}
}

// VALIDATES: a client whose session the engine already ended when its replay asks for the
// marker or reports owes nothing once its DOWN arrives: a settlement succeeds and the
// actor is gone. After the typed refusal it owes nothing even before the DOWN.
// PREVENTS: a client that flaps while its replay ends and leaves a debt that nothing ends.
func TestFlapAtTheEndOfAReplayLeavesNoDebt(t *testing.T) {
	retired, err := json.Marshal(rpc.UpdateRouteOutput{Failure: rpc.ErrTargetSessionRetired.Error(), FailureCause: rpc.UpdateRouteFailureTargetRetired})
	require.NoError(t, err)
	for _, test := range []struct {
		name   string
		step   string
		answer json.RawMessage
		err    error
		owed   bool // before the DOWN
	}{
		{name: "marker with the typed refusal", step: "eor", answer: retired},
		{name: "report", step: "ready", err: errors.New("plugin session ready names a retired session"), owed: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				defer rig.rr.stopDepartures()
				rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}}}
				rig.final = func(_ context.Context, step string) (json.RawMessage, error) {
					if step != test.step {
						return nil, nil
					}
					return test.answer, test.err
				}
				rig.replay(t)
				require.Equal(t, test.owed, rig.rr.peers[rig.client].replayDebt != nil)

				rig.rr.handleStateDown(rig.client, 7)
				require.NoError(t, rig.settle(t))
				require.NotContains(t, rig.rr.peers, rig.client)
				require.NoError(t, rig.rr.unsettledWork())
			})
		})
	}
}

// VALIDATES: a departure whose outcome toward one client is unknown refuses the settlement
// while that client is up. When the client's session ends, the settlement succeeds and the
// source is gone. A failure that arrives after the end is owed by nobody.
// PREVENTS: a debt that outlives the session it was owed to and stops the reflector.
func TestTargetDebtEndsWithItsSession(t *testing.T) {
	refusal, err := json.Marshal(rpc.UpdateRouteOutput{Failure: "no writer receipt"})
	require.NoError(t, err)
	source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
	failing := rrOriginalFixture(t, "192.0.2.2", 702, 42)
	rr, _ := retiredTargetReflector(t, source, failing, refusal)
	rrOriginalWire(t, rr, source, 70, 80, rrAddPathUpdate(t, nil, []byte{0x40, 1, 1, 0}, []byte{0, 0, 0, 11, 8, 10}))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	rr.handleStateDown(source, 7)
	require.NoError(t, rr.awaitDepartures(ctx, source.owner))
	require.ErrorContains(t, rr.settleEvents(ctx), "original source departure remains owed")

	rr.handleStateDown(failing, 7)
	require.NoError(t, rr.settleEvents(ctx))
	rr.mu.RLock()
	require.NotContains(t, rr.peers, source)
	require.NotContains(t, rr.peers, failing)
	rr.mu.RUnlock()
}

// VALIDATES: a failure toward a session that is over is owed by nobody, whether its DOWN
// was seen or the peer has a later session.
// PREVENTS: a late answer that puts a debt on an actor after the DOWN that would end it.
func TestEndedSessionTakesNoDebt(t *testing.T) {
	client := rrOriginalFixture(t, "192.0.2.2", 702, 42)
	rr := &routeReflector{peers: map[peerIdentity]*peerState{client: {Identity: client, Up: true, DestinationSession: 142}}}
	late := errors.New("late answer")
	require.False(t, rr.noteTargetOutputFailure(peerTarget{identity: client, session: 141}, "original source departure", late))
	require.NoError(t, rr.unsettledWork())
	rr.peers[client].Up = false
	require.False(t, rr.noteTargetOutputFailure(peerTarget{identity: client, session: 142}, "original source departure", late))
	require.NoError(t, rr.unsettledWork())
}

// VALIDATES: a departure that fails toward the first client still goes to the next one,
// and the failing client is sent no further part of it.
// PREVENTS: a client that keeps the routes of a lost source because another client failed:
// once the debt of that other client ends, nothing sends the departure again.
func TestFailedDepartureReachesTheOtherClients(t *testing.T) {
	refusal, err := json.Marshal(rpc.UpdateRouteOutput{Failure: "no writer receipt"})
	require.NoError(t, err)
	source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
	failing := rrOriginalFixture(t, "192.0.2.2", 702, 42)
	rr, reached := retiredTargetReflector(t, source, failing, refusal)
	work := departureBatch{
		entries: map[withdrawalKey]withdrawalInfo{
			{owner: source.owner, connection: source.connection, route: "a"}: {Family: family.IPv4Unicast, Prefix: "prefix 10.0.0.0/24", SourceOwner: source.owner, Generation: 7},
			{owner: source.owner, connection: source.connection, route: "b"}: {Family: family.IPv6Unicast, Prefix: "prefix 2001:db8::/32", SourceOwner: source.owner, Generation: 7},
		},
		targets: []peerTarget{
			{identity: failing, session: retiredTargetSession},
			{identity: rrOriginalFixture(t, "192.0.2.3", 703, 43), session: liveTargetSession},
		},
	}
	require.ErrorContains(t, rr.sendDepartureBatch(t.Context(), source, work), "no writer receipt")
	require.Equal(t, []uint64{retiredTargetSession, liveTargetSession, liveTargetSession}, reached())
}

// VALIDATES: a settlement sends a departure that was held back, and the first client that it
// asks uses all of its time. Only that client owes an output of unknown outcome. The
// departure stays owed, and the settlement after the end of that client's session sends it
// to the other client.
// PREVENTS: healthy clients that must reset their sessions, because a request that was never
// sent to them counts as one of unknown outcome.
func TestSettlementOutOfTimeChargesOnlyTheClientItAsked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pluginEnd, engineEnd := net.Pipe()
		bridge := rpc.NewDirectBridge()
		plugin := sdk.NewWithConn("rr-settlement-out-of-time", rpc.NewBridgedConn(pluginEnd, bridge))
		t.Cleanup(func() {
			require.NoError(t, plugin.Close())
			require.NoError(t, engineEnd.Close())
		})
		var asked []uint64 // the sessions of the clients, in the order of the requests
		bridge.SetDispatchRPC(func(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
			if result, handled, err := rrFixtureLeaseRPC(method, params); handled {
				return result, err
			}
			if method != rpc.MethodUpdateRoute {
				return nil, errors.New("unexpected fixture engine RPC " + method)
			}
			var input rpc.UpdateRouteInput
			if err := json.Unmarshal(params, &input); err != nil {
				return nil, err
			}
			asked = append(asked, input.DestinationSession)
			if len(asked) == 1 {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			return json.Marshal(rpc.UpdateRouteOutput{Withdrawn: 1})
		})
		bridge.SetReady()
		rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState), withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo)}
		defer rr.stopDepartures()
		source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
		clients := map[uint64]peerIdentity{
			142: rrOriginalFixture(t, "192.0.2.2", 702, 42),
			143: rrOriginalFixture(t, "192.0.2.3", 703, 43),
		}
		rrFixtureStart(t, rr, source, 70, 7, 141)
		for session, client := range clients {
			rrFixtureStart(t, rr, client, 0, 7, session)
		}
		rrFixtureInventory(t, rr, source, rpc.StoredRoute{Family: "ipv4/unicast", NLRI: []byte{0x18, 0x0a, 0x00, 0x00}, SourceReceipt: 70, MsgID: 80})
		// An unknown writer of the source holds the departure back until a settlement.
		rr.noteSourceOutputFailure(source, "cached reflection", errors.New("no receipt of the writer"))
		rr.handleStateDown(source, 7)
		settle := func() error {
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			require.NoError(t, rr.awaitDepartures(ctx, source.owner))
			return rr.settleEvents(ctx)
		}

		require.ErrorIs(t, settle(), context.DeadlineExceeded)
		require.Len(t, asked, 1, "nobody is asked after the end of the time")
		slow := asked[0]
		for session, client := range clients {
			if session == slow {
				require.Error(t, rr.peers[client].targetOutputDebt)
			} else {
				require.NoError(t, rr.peers[client].targetOutputDebt, "this client was never asked")
			}
		}
		require.NotNil(t, rr.peers[source].departureOwed, "the next settlement repeats the departure")

		rr.handleStateDown(clients[slow], 7)
		require.NoError(t, settle())
		for session := range clients {
			if session != slow {
				require.Contains(t, asked[1:], session)
			}
		}
		require.NotContains(t, rr.peers, source)
	})
}
