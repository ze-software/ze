// Design: docs/architecture/plugin/rib-storage-design.md -- one validation lane for each client
// Related: validation_lane.go, validation.go -- under test
// Related: replay_budget_test.go -- replayRig, the scripted engine and receive store
package rr

import (
	"context"
	"errors"
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// change delivers one validation change for each of count prefixes of the source, from
// 10.0.0.0/24 on, as the plugin's event callback gets it. The store answers each of them
// with rig.member.
func (rig *replayRig) change(t *testing.T, count int) {
	t.Helper()
	routes := make([]ribevents.ValidationRoute, 0, count)
	for i := range count {
		routes = append(routes, ribevents.ValidationRoute{Peer: rig.source.address, PeerOwner: 701, ConnectionID: 41,
			Family: family.IPv4Unicast, Prefix: netip.PrefixFrom(netip.AddrFrom4([4]byte{10, 0, byte(i), 0}), 24)})
	}
	host := &rrHost{instances: map[string]*routeReflector{"": rig.rr}}
	require.NoError(t, host.handleTextEvent(validationEvent(t, routes...)))
}

// changesTo returns how many validation changes the client was sent.
func (rig *replayRig) changesTo(client peerIdentity) int {
	rig.changeMu.Lock()
	defer rig.changeMu.Unlock()
	count := 0
	for _, owner := range rig.changed {
		if owner == client.owner {
			count++
		}
	}
	return count
}

// second adds the client 192.0.2.4, and lets both clients take unicast routes.
func (rig *replayRig) second(t *testing.T) peerIdentity {
	t.Helper()
	other := rrOriginalFixture(t, "192.0.2.4", 704, 44)
	rrFixtureStart(t, rig.rr, other, 0, 7, 144)
	for _, client := range []peerIdentity{rig.client, other} {
		rig.rr.peers[client].Families = map[family.Family]bool{family.IPv4Unicast: true}
	}
	return other
}

// VALIDATES: a route that was relayed to a client and is then rejected by RPKI goes to
// the engine again, marked as a validation change and with its attributes, although the
// store answers that it is not eligible. The engine makes the withdrawal of it. A
// peer-up replay leaves the same route out.
// PREVENTS: a client that keeps a route that became invalid, and one that is sent an
// invalid route at its session start.
func TestRejectedRouteIsRelayedForItsWithdrawal(t *testing.T) {
	t.Run("the change after the relay", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			rig.rr.receiveGate = replayRigGate
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}}}
			rig.replay(t)
			require.Equal(t, []string{"180a0000"}, rig.relayed, "the client was sent the valid route")
			rig.rr.peers[rig.client].Families[family.IPv4Unicast] = true
			defer rig.rr.startValidation(t.Context())()

			rig.rejected = true
			rig.change(t, 1)
			require.NoError(t, rig.rr.settleValidation(t.Context()))
			require.Equal(t, []uint64{702}, rig.changed)
			require.Equal(t, []byte{0x18, 0x0a, 0x00, 0x00}, rig.changes[0].NLRI)
			require.Equal(t, uint64(80), rig.changes[0].MsgID)
			require.False(t, rig.changes[0].Withdraw, "the engine reads the verdict and decides")
		})
	})

	t.Run("a replay page", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			rig := newReplayRig(t)
			rig.rr.receiveGate = replayRigGate
			rig.rejected = true
			rig.pages = []replayRigPage{{routes: []rpc.StoredRoute{rig.member}}}
			rig.replay(t)
			require.Empty(t, rig.relayed)
			require.Equal(t, []string{"rule", "eor", "ready"}, rig.sent())
		})
	})
}

// VALIDATES: while the relays to one client wait, each until its limit or nine seconds
// for each of twenty routes, another client is sent all its changes at once. The purge
// of a lost neighbor succeeds within the 29 seconds of a settlement, and the slow client
// gets its changes once it takes them, without a new change.
// PREVENTS: one client behind its replay fence that keeps invalid routes at every other
// client, or stale routes at all of them because the purge is refused.
func TestSlowClientHoldsNoOtherAndNoPurge(t *testing.T) {
	for _, test := range []struct {
		name string
		wait time.Duration
	}{
		{name: "no relay is answered", wait: time.Hour},
		{name: "each relay takes nine seconds", wait: 9 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				const changes = 20
				rig := newReplayRig(t)
				other := rig.second(t)
				source, _ := rig.retained(t)
				rig.slow = map[uint64]time.Duration{rig.client.owner: test.wait}
				defer rig.rr.startValidation(t.Context())()

				rig.change(t, changes)
				synctest.Wait() // The fake clock stands still meanwhile.
				require.Equal(t, changes, rig.changesTo(other))
				require.Zero(t, rig.changesTo(rig.client))

				payload, err := retention.EncodeCleanup(source.owner, source.connection, source.address.String(), nil, false)
				require.NoError(t, err)
				require.NoError(t, rig.rr.cleanupSource(rpc.EventEnvelope{Namespace: retention.Namespace, Event: retention.CleanupEventType, Payload: []byte(payload)}))
				ctx, cancel := context.WithTimeout(t.Context(), 29*time.Second)
				defer cancel()
				require.NoError(t, rig.rr.settleEvents(ctx))
				rig.rr.withdrawalMu.Lock()
				purged := len(rig.rr.withdrawals[source.address.String()]) == 0
				rig.rr.withdrawalMu.Unlock()
				require.True(t, purged)

				time.Sleep(changes * validationRelayTimeout)
				synctest.Wait()
				delete(rig.slow, rig.client.owner)
				require.NoError(t, rig.settle(t))
				synctest.Wait()
				require.Equal(t, changes, rig.changesTo(rig.client))
				require.Equal(t, changes, rig.changesTo(other), "no client is sent a change twice")
				rig.rr.validation.mu.Lock()
				defer rig.rr.validation.mu.Unlock()
				require.Empty(t, rig.rr.validation.changes, "every lane has passed every change")
			})
		})
	}
}

// VALIDATES: a lane whose relay was refused tries again by itself after 1, 2, 4, 8, 16 and
// then every 30 seconds, with no new change and no settlement. It stops once the change is
// relayed, and the pause of a later failure starts at one second again.
// PREVENTS: a client in a quiet network that keeps a route which RPKI rejected, for ever.
func TestLaneTriesAgainByItself(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		rig.rr.peers[rig.client].Families[family.IPv4Unicast] = true
		defer rig.rr.startValidation(t.Context())()
		// refuse sets what the engine answers from now on and returns when it refused.
		refuse := func(refusing bool) []time.Duration {
			rig.changeMu.Lock()
			defer rig.changeMu.Unlock()
			rig.refusing = refusing
			refused := rig.refused
			rig.refused = nil
			return refused
		}

		rig.start = time.Now()
		refuse(true)
		rig.change(t, 1)
		time.Sleep(100 * time.Second)
		synctest.Wait()
		want := []time.Duration{0, time.Second, 3 * time.Second, 7 * time.Second, 15 * time.Second, 31 * time.Second, 61 * time.Second, 91 * time.Second}
		require.Equal(t, want, refuse(false))
		time.Sleep(validationPauseMax)
		synctest.Wait()
		require.Equal(t, 1, rig.changesTo(rig.client))

		refuse(true)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		require.Empty(t, refuse(true), "nothing is tried while nothing is owed")
		rig.start = time.Now()
		rig.change(t, 1)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		require.Equal(t, []time.Duration{0, time.Second}, refuse(false))
	})
}

// VALIDATES: a client whose relays ran out of time gets every change once it takes them,
// with no new change and no settlement. Another client is sent nothing twice.
// PREVENTS: a slow client that keeps invalid routes until something else happens.
func TestSlowClientGetsItsChangesWithNoEvent(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const changes = 3
		rig := newReplayRig(t)
		other := rig.second(t)
		rig.slow = map[uint64]time.Duration{rig.client.owner: time.Hour}
		defer rig.rr.startValidation(t.Context())()
		rig.change(t, changes)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Zero(t, rig.changesTo(rig.client))

		rig.changeMu.Lock()
		delete(rig.slow, rig.client.owner)
		rig.changeMu.Unlock()
		time.Sleep(validationRelayTimeout + validationPauseMax)
		synctest.Wait()
		require.Equal(t, changes, rig.changesTo(rig.client))
		require.Equal(t, changes, rig.changesTo(other))
	})
}

// VALIDATES: while the outcome of a departure toward one client is unknown, no lane relays
// anything. The end of that client's session ends the debt, and the lane of the other
// client then relays its change by itself.
// PREVENTS: a write beside one whose outcome is unknown, and a lane that forgets what it
// held back.
func TestLaneWaitsForAnUnknownWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		defer rig.rr.stopDepartures()
		other := rig.second(t)
		defer rig.rr.startValidation(t.Context())()
		require.True(t, rig.rr.noteTargetOutputFailure(peerTarget{identity: other, session: 144}, "original source departure", errors.New("no answer")))
		rig.change(t, 1)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Zero(t, rig.changesTo(rig.client))

		rig.rr.handleStateDown(other, 7)
		time.Sleep(validationPauseMax)
		synctest.Wait()
		require.Equal(t, 1, rig.changesTo(rig.client))
	})
}

// VALIDATES: a lane that pauses before its next try ends at once with its session, and at
// once with the plugin, and tries nothing afterwards.
// PREVENTS: a timer or a worker that outlives the session.
func TestPausedLaneEndsAtOnce(t *testing.T) {
	for _, test := range []struct {
		name string
		end  func(rig *replayRig, stop func())
	}{
		{name: "the session ends", end: func(rig *replayRig, _ func()) { rig.rr.handleStateDown(rig.client, 7) }},
		{name: "the plugin stops", end: func(_ *replayRig, stop func()) { stop() }},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rig := newReplayRig(t)
				defer rig.rr.stopDepartures()
				rig.rr.peers[rig.client].Families[family.IPv4Unicast] = true
				stop := rig.rr.startValidation(t.Context())
				defer stop()
				rig.refusing = true
				rig.change(t, 1)
				synctest.Wait()
				q := rig.rr.validation
				q.mu.Lock()
				lane := q.lanes[rig.client]
				q.mu.Unlock()
				paused := time.Now()
				test.end(rig, stop)
				<-lane.ended
				require.Zero(t, time.Since(paused))
				time.Sleep(time.Minute)
				rig.changeMu.Lock()
				defer rig.changeMu.Unlock()
				require.Len(t, rig.refused, 1)
			})
		})
	}
}

// VALIDATES: the lane of a client ends with its session, also while a relay to that
// client waits, and drops what the client was owed. Another client keeps its lane.
// PREVENTS: a worker, and changes, that stay for each session that ever was.
func TestValidationLaneEndsWithItsSession(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rig := newReplayRig(t)
		defer rig.rr.stopDepartures()
		other := rig.second(t)
		rig.slow = map[uint64]time.Duration{rig.client.owner: time.Hour}
		defer rig.rr.startValidation(t.Context())()
		rig.change(t, 2)
		synctest.Wait()
		q := rig.rr.validation
		q.mu.Lock()
		lane := q.lanes[rig.client]
		queued := len(q.changes)
		q.mu.Unlock()
		require.Equal(t, 2, queued, "the slow client has not passed them")

		rig.rr.handleStateDown(rig.client, 7)
		<-lane.ended
		q.mu.Lock()
		defer q.mu.Unlock()
		require.NotContains(t, q.lanes, rig.client)
		require.Contains(t, q.lanes, other)
		require.Empty(t, q.changes)
	})
}
