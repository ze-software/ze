// Design: docs/architecture/plugin/rib-storage-design.md -- current replay obligations.
// Related: replay_retry.go -- startOwedReplays, under test
// Related: source_cleanup.go -- settleEvents, which joins output and never a replay
// Related: replay_budget_test.go -- replayRig, the scripted engine and receive store
package rr

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// retained adds a source whose session ended and whose route 10.0.9.0/24 a graceful
// restart retained.
func (rig *replayRig) retained(t *testing.T) (peerIdentity, rpc.StoredRoute) {
	t.Helper()
	source := rrOriginalFixture(t, "192.0.2.3", 703, 43)
	rrFixtureStart(t, rig.rr, source, 73, 7, 143)
	route := rig.row(t, source, 9, 79)
	state := rig.rr.peers[source]
	state.Up = false
	state.DownSeen = true
	rows := rig.rr.withdrawals[source.address.String()]
	for key, info := range rows {
		info.Retained = true
		rows[key] = info
	}
	return source, route
}

// purge seals the rows of source and settles, as bgp-gr does before bgp-rib removes
// the stale routes. The settlement has a second for all its work.
func (rig *replayRig) purge(t *testing.T, source peerIdentity) {
	t.Helper()
	payload, err := retention.EncodeCleanup(source.owner, source.connection, source.address.String(), nil, false)
	require.NoError(t, err)
	require.NoError(t, rig.rr.cleanupSource(rpc.EventEnvelope{Namespace: retention.Namespace, Event: retention.CleanupEventType, Payload: []byte(payload)}))
	require.NoError(t, rig.settle(t), "no replay holds the purge up")
	rig.rr.withdrawalMu.Lock()
	defer rig.rr.withdrawalMu.Unlock()
	require.Empty(t, rig.rr.withdrawals[source.address.String()])
}

// owe runs a replay that fails at the eligibility of its one route, so the client
// owes a repeat. The returned function makes the store answer.
func (rig *replayRig) owe(t *testing.T) (allow func()) {
	t.Helper()
	allow = rig.gateColdRoutes()
	rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
	rig.replay(t)
	require.NotNil(t, rig.rr.peers[rig.client].replayDebt, "the client owes a repeat")
	return allow
}

// startSilentRepeat starts the owed repeat of the client, whose page read the store
// never answers.
func (rig *replayRig) startSilentRepeat(t *testing.T) {
	t.Helper()
	rig.owe(t)
	rig.pages = []replayRigPage{{silent: true}}
	rig.rr.startOwedReplays()
	synctest.Wait()
	require.Empty(t, rig.pages, "the repeat reads its page")
}

// VALIDATES: the settlement before a purge waits for no replay and succeeds, whether
// a replay reads a page, waits for the eligibility of the second route of a page, or
// is owed again by a store that still refuses. A page that was read, or half judged,
// before the purge goes out later without the purged route. The refused repeat stays
// owed.
// PREVENTS: stale routes that stay at every client because one client replays slowly
// or its store refuses, and a purged route that is sent after its withdrawal.
func TestPurgeDoesNotWaitForARunningReplay(t *testing.T) {
	t.Run("a page is being read", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			source, stale := rig.retained(t)
			rig.pages = []replayRigPage{{at: 10 * time.Second, routes: []rpc.StoredRoute{stale, rig.member}}}
			rig.start = time.Now()
			rig.rr.startPeerReplay(rig.target(), 17)
			synctest.Wait()
			rig.purge(t, source)
			require.Empty(t, rig.sent(), "the page is still being read")
			require.NoError(t, rig.rr.settleReplays(t.Context()))
			require.Equal(t, []string{"180a0000"}, rig.relayed)
			require.Equal(t, []string{"page", "rule", "eor", "ready"}, rig.sent())
		})
	})

	t.Run("a page waits for its second route", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			source, stale := rig.retained(t)
			rig.rr.receiveGate = replayRigGate
			asked := 0
			rig.eligible = func(context.Context) (json.RawMessage, error) {
				asked++
				if asked == 2 {
					time.Sleep(10 * time.Second) // on the fake clock
				}
				return json.RawMessage(`{"answers":[true]}`), nil
			}
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{stale, rig.cold}}}
			rig.start = time.Now()
			rig.rr.startPeerReplay(rig.target(), 17)
			synctest.Wait()
			require.Equal(t, 2, asked, "the stale route was judged before the purge")
			rig.purge(t, source)
			require.NoError(t, rig.rr.settleReplays(t.Context()))
			require.Equal(t, []string{"180a0001"}, rig.relayed)
			require.Equal(t, []string{"page", "rule", "eor", "ready"}, rig.sent())
		})
	})

	t.Run("an owed repeat fails again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			source, _ := rig.retained(t)
			rig.owe(t)
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.cold}}}
			rig.purge(t, source)
			require.NoError(t, rig.rr.settleReplays(t.Context()))
			require.Empty(t, rig.pages, "the settlement started the repeat")
			debt := rig.rr.peers[rig.client].replayDebt
			require.NotNil(t, debt)
			require.ErrorContains(t, debt.cause, "the receive store refused")
			require.Empty(t, rig.relayed)
		})
	})
}

// VALIDATES: while the repeat toward one client waits for a page that the store never
// answers, a validation change reaches that client and another one, and the settlement
// of the validation lanes returns within a second.
// PREVENTS: RPKI and FlowSpec withdrawals to every client that wait for one slow store
// read.
func TestSlowRepeatDoesNotHoldValidationRelays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		other := rrOriginalFixture(t, "192.0.2.4", 704, 44)
		rrFixtureStart(t, rig.rr, other, 0, 7, 144)
		for _, client := range []peerIdentity{rig.client, other} {
			rig.rr.peers[client].Families = map[family.Family]bool{family.IPv4Unicast: true}
		}
		defer rig.rr.startValidation(t.Context())()
		defer rig.rr.replays.stop()
		rig.startSilentRepeat(t)

		require.NoError(t, rig.rr.dispatchText(validationEvent(t, ribevents.ValidationRoute{Peer: rig.source.address, PeerOwner: 701, ConnectionID: 41,
			Family: family.IPv4Unicast, Prefix: netip.MustParsePrefix("10.0.0.0/24")})))
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		require.NoError(t, rig.rr.settleValidation(ctx))
		require.ElementsMatch(t, []uint64{702, 704}, rig.changed)
		require.Len(t, rig.rr.replays.snapshot(), 1, "the repeat still waits")
	})
}

// VALIDATES: a client has one repeat at a time, however many UPDATEs and settlements
// ask for it while it runs.
// PREVENTS: two runs that go on from the same page and send the client its routes twice.
func TestClientHasOneRepeatAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		defer rig.rr.replays.stop()
		rig.startSilentRepeat(t)
		asked := len(rig.requests)
		rig.rr.startOwedReplays()
		require.NoError(t, rig.settle(t))
		synctest.Wait()
		require.Len(t, rig.rr.replays.snapshot(), 1)
		require.Len(t, rig.requests, asked)
	})
}

// VALIDATES: a client that goes down while its repeat reads a page is sent nothing of
// that page and owes nothing, and its actor goes when the repeat ends.
// PREVENTS: a repeat that outlives its client and sends to a session that ended.
func TestRepeatEndsWithItsClient(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		defer rig.rr.stopDepartures()
		allow := rig.owe(t)
		allow()
		before := rig.sent()
		rig.pages = []replayRigPage{{at: 10 * time.Second, routes: []rpc.StoredRoute{rig.cold}}}
		rig.rr.startOwedReplays()
		synctest.Wait()
		rig.rr.handleStateDown(rig.client, 7)
		require.NoError(t, rig.rr.settleReplays(t.Context()))
		require.NoError(t, rig.rr.awaitDepartures(t.Context(), rig.client.owner))
		require.Empty(t, rig.pages, "the repeat read its page")
		require.Equal(t, before, rig.sent())
		require.NotContains(t, rig.rr.peers, rig.client)
	})
}

// VALIDATES: the stop of the plugin ends a repeat that waits for the store, waits for
// its end, and reports no failed read.
// PREVENTS: a stop that hangs for the two minutes of a replay, and an error about a
// client at every stop.
func TestStopEndsARepeatWithoutAnError(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.startSilentRepeat(t)
		started := time.Now()
		rig.rr.replays.stop()
		require.Zero(t, time.Since(started))
		require.Empty(t, rig.rr.replays.snapshot())
		require.NoError(t, rig.rr.peers[rig.client].optionalReplayErr)
	})
}

// VALIDATES: a wait at the forward gate ends when everything that entered before it
// has left, while a later entry is still inside. The next wait includes that one.
// PREVENTS: a settlement that never ends because the pages of several clients overlap.
func TestForwardGateWaitsOnlyForWhatEnteredBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var gate forwardGate
		first := gate.enter(701)
		waited := make(chan error, 1)
		go func() { waited <- gate.wait(t.Context()) }()
		synctest.Wait()
		require.Empty(t, waited, "the first entry is still inside")
		second := gate.enter(701)
		gate.leave(first)
		require.NoError(t, <-waited)

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		require.Error(t, gate.wait(ctx), "the second entry is inside")
		gate.leave(second)
		require.NoError(t, gate.wait(t.Context()))
	})
}

// VALIDATES: a departure and a source-policy phase of source 701 go on while the output of
// another source is with the engine. They wait for the output of source 701, and for an
// output that can carry the routes of any source.
// PREVENTS: a client behind its replay fence that keeps the withdrawals of every neighbor
// that goes down from all other clients, and fails a commit about another neighbor. Also a
// departure that overtakes the last UPDATEs of its own source.
func TestDepartureWaitsForTheOutputOfItsSource(t *testing.T) {
	for _, test := range []struct {
		name  string
		enter func(gate *forwardGate) forwardEntry
		waits bool
	}{
		{name: "another source", enter: func(gate *forwardGate) forwardEntry { return gate.enter(702) }},
		{name: "its own source", enter: func(gate *forwardGate) forwardEntry { return gate.enter(701) }, waits: true},
		{name: "any source", enter: (*forwardGate).enterAll, waits: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rr := &routeReflector{}
				waits := []func(context.Context) error{
					func(ctx context.Context) error { return rr.forwards.waitSource(ctx, 701) },
					func(ctx context.Context) error { return rr.settleSource(ctx, 701) },
				}
				entered := test.enter(&rr.forwards)
				for _, wait := range waits {
					ctx, cancel := context.WithTimeout(t.Context(), time.Second)
					err := wait(ctx)
					cancel()
					if test.waits {
						require.ErrorContains(t, err, "still with the engine")
					} else {
						require.NoError(t, err)
					}
				}
				rr.forwards.leave(entered)
				for _, wait := range waits {
					require.NoError(t, wait(t.Context()))
				}
			})
		})
	}
}

// VALIDATES: a source goes down while its last UPDATE is still with the engine. The other
// client is asked to drop the routes only after that UPDATE has left.
// PREVENTS: a client that keeps a dead route. The UPDATE can hold a withdrawal that the
// inventory applied, so the departure does not name that route, or an announcement that
// the departure would overtake.
func TestDepartureFollowsTheLastOutputOfItsSource(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pluginEnd, engineEnd := net.Pipe()
		bridge := rpc.NewDirectBridge()
		plugin := sdk.NewWithConn("rr-departure-order", rpc.NewBridgedConn(pluginEnd, bridge))
		t.Cleanup(func() {
			require.NoError(t, plugin.Close())
			require.NoError(t, engineEnd.Close())
		})
		var asked []uint64
		rrFixtureFence(bridge, 0, nil, func(input rpc.UpdateRouteInput) { asked = append(asked, input.DestinationSession) })
		bridge.SetReady()
		rr := &routeReflector{plugin: plugin, peers: make(map[peerIdentity]*peerState)}
		source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
		client := rrOriginalFixture(t, "192.0.2.2", 702, 42)
		rrFixtureStart(t, rr, source, 70, 7, 141)
		rrFixtureStart(t, rr, client, 0, 7, 142)
		entries := map[withdrawalKey]withdrawalInfo{{owner: source.owner, connection: source.connection, route: "prefix 10.0.0.0/24"}: {
			Family: family.IPv4Unicast, Prefix: "prefix 10.0.0.0/24", SourceOwner: source.owner, Generation: 7}}
		work := departureWork{entries: entries, batches: []departureBatch{{entries: entries, targets: []peerTarget{{identity: client, session: 142}}}}}

		last := rr.forwards.enter(source.owner)
		done := make(chan struct{})
		go func() {
			defer close(done)
			rr.sendDeparture(source, work)
		}()
		synctest.Wait()
		require.Empty(t, asked, "the last UPDATE of the source is still with the engine")
		rr.forwards.leave(last)
		<-done
		require.Equal(t, []uint64{142}, asked)
	})
}
