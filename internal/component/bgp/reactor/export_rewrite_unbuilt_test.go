// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: withheld_rails_test.go -- TestUnansweredRefreshStaysOpen, the filter that gives no answer
// Related: origin_refused_test.go -- the routes that do not fit, and replayHeldRoute

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// unbuildableExport gives peer an export policy that accepts every route and asks for
// a LOCAL_PREF that r has no handler to write.
func unbuildableExport(t *testing.T, r *Reactor, peer *Peer) {
	t.Helper()
	r.filterTransportSeam = localPref200Transport()
	r.attrModHandlers = map[uint8]filterapi.AttrModHandler{}
	peer.settings.ExportPolicy = setLocalPrefPolicy(t)
	peer.refreshForwardFacts()
}

// TestUnbuiltExportChangeRefusesTheCommand announces a route, then a version of it to
// which export policy asks for a change that cannot be built.
//
// VALIDATES: the caller gets the refusal, the version the peer holds is withdrawn, and
// the refusal is counted once, as a filter change.
// PREVENTS: the change read as a filter that gave no answer, which leaves the old
// version with the peer and tells the caller that the route was sent.
// Break: Fails when writeUpdateGated does not read gateUnbuilt, or when
// runEgressPolicyChainASN4ForPeer does not set unbuilt. The count fails when
// recordOriginRefusal does not return for errExportRewriteUnbuilt.
func TestUnbuiltExportChangeRefusesTheCommand(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	require.Equal(t, 1, refusedHeldRoutes(f.peer), "setup: the peer holds the route")

	unbuildableExport(t, f.api.r, f.peer)
	f.peer.session.egressRouteFilter = f.peer.egressGate(f.peer.session)
	require.ErrorIs(t, f.announce(t, f.ownerA, "192.0.2.11", 0), errExportRewriteUnbuilt)

	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, deniedField, f.written(t)[0])
	require.Zero(t, refusedHeldRoutes(f.peer))
	require.Equal(t, uint64(1), refusedPathCount(f.peer, filterChangeFailed))
	require.Zero(t, refusedPathCount(f.peer, routeBuildFailed))
	require.Zero(t, refusedPathCount(f.peer, routeWriteFailed))
}

// TestUnbuiltExportChangeLetsTheRefreshEnd refreshes a route the peer holds, to which
// export policy now asks for a change that cannot be built.
//
// VALIDATES: RFC 7313 Section 4: "After the speaker completes the re-advertisement of
// the entire Adj-RIB-Out to the peer, it MUST send an EoRR message." On each rail of the
// refresh the route is withdrawn, and the EoRR follows.
// PREVENTS: one route whose change cannot be built holding back every EoRR.
// Break: Fails when writeUpdateGated does not read gateUnbuilt.
func TestUnbuiltExportChangeLetsTheRefreshEnd(t *testing.T) {
	for _, tc := range []struct {
		name string
		hold func(*testing.T, *Reactor, *Peer)
	}{
		{"static", func(t *testing.T, _ *Reactor, peer *Peer) {
			peer.settings.StaticRoutes = []StaticRoute{staticRouteAt(withheldFirst, "192.0.2.252")}
			installed := peer.sendStaticRoutes(peer.session, peer.settings.StaticRoutes, false, 4096)
			require.Len(t, installed, 1)
			peer.staticWire = staticWireSet{session: peer.session, routes: installed}
		}},
		{"default-originate", func(_ *testing.T, _ *Reactor, peer *Peer) {
			peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
			peer.sendDefaultOriginateRoutes(peer.session, peer.negotiated.Load())
		}},
		{"recorded", func(t *testing.T, r *Reactor, peer *Peer) { holdRecordedRoutes(t, r, peer, withheldFirst) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, peer, conn := newReactorRefreshPeer(t)
			tc.hold(t, r, peer)
			require.Equal(t, 1, refusedHeldRoutes(peer), "setup: the peer holds the route")

			unbuildableExport(t, r, peer)
			before := len(conn.written())
			_, _, err := r.ResendDirectAndConfiguredForPeer(t.Context(), peer, peer.session, family.IPv4Unicast)
			require.NotErrorIs(t, err, errRefreshUnanswered)
			require.Equal(t, []string{"borr", "route", "eorr"}, refreshWireLabels(t, conn.written()[before:]))
			bodies := updateBodies(t, conn.written()[before:])
			require.Len(t, bodies, 1)
			require.Empty(t, updatePrefixes(t, bodies[0], false), "nothing is announced")
			require.Len(t, updatePrefixes(t, bodies[0], true), 1, "the route is withdrawn")
			require.Zero(t, refusedHeldRoutes(peer))
		})
	}
}

// TestUnbuiltExportChangeDeniesTheReplayPlan replays a held route as a transaction,
// after export policy began to ask for a change that cannot be built.
//
// VALIDATES: the offer is a denied plan, not an error, and its commit withdraws the
// version the peer holds, so the refresh can go on.
// PREVENTS: the transactional refresh ending on that route with no EoRR.
// Break: Fails when evaluateOriginatedUpdatePlan answers its plain error for
// exportGateUnbuilt.
func TestUnbuiltExportChangeDeniesTheReplayPlan(t *testing.T) {
	peer, api := refusedReplayPeer(t, false)
	sent := captureReplaySentEvents(peer.currentSession())
	held := ipv4PrefixNLRI(t, "192.0.2.0/24", 0, false)
	require.NoError(t, api.AnnounceNLRIBatch(t.Context(), selector.All(), refusedOriginBatch(0, held), plugin.OperatorSender()))
	require.Len(t, *sent, 1, "setup: the route is sent")

	unbuildableExport(t, api.r, peer)
	batch := refusedOriginBatch(0, held)
	batch.SentOwnerMessage = (*sent)[0].msgID
	offered, _ := replayHeldRoute(t, api, boundOperatorSender(t, peer), 1, &batch)
	require.True(t, offered.Denied, "the plan is denied")
	require.Len(t, *sent, 2)
	requireBareWithdrawal(t, []byte{24, 192, 0, 2}, (*sent)[1].body)
	require.Zero(t, refusedHeldRoutes(peer))
}
