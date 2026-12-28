// Design: docs/architecture/bgp/structural-forwarding.md -- a policy change withdraws from the peer it names
// Related: policy_reload.go -- reconcileExportFinalKinds
// Related: reactor_api_advertised.go -- withdrawPeerAdvertised
// Related: vrf_barrier_test.go -- the same step joins the worker of its own instance

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: when the export final of a VRF peer becomes reject, that peer's
// session carries the withdrawal of its advertised route, and the default peer
// at the same address is sent nothing and keeps its Adj-RIB-Out record.
// PREVENTS: the withdrawal selecting the default peer by address, which takes a
// permitted route from that peer and leaves the refused one at the VRF peer.
// Break: remove the command.ContextWithInstance line of withdrawPeerAdvertised.
func TestFinalRejectWithdrawsFromThePeerOfItsInstance(t *testing.T) {
	r, _, red, redConn, ctxID := newSyncOrderRail(t)
	twin, twinConn := newSyncOrderDest(t, red.sendCtx.Load(), ctxID)
	moveToRenewInstance(t, r, red)
	twin.SetReactor(r)
	r.mu.Lock()
	r.peers[twin.Settings().PeerKey()] = twin
	r.mu.Unlock()
	twin.refreshForwardFacts()
	require.Equal(t, red.Settings().PeerKey(), twin.Settings().PeerKey(), "the fixture needs one address twice")

	advertised := func(peer *Peer) int {
		t.Helper()
		batches, err := peer.adjOut.withdrawalBatches(peer.currentSession(), family.Family{})
		require.NoError(t, err)
		routes := 0
		for i := range batches {
			routes += len(batches[i].NLRIs)
		}
		return routes
	}
	for _, peer := range []*Peer{red, twin} {
		peer.testInitialSync().sendingInitialRoutes.Store(0)
		update, err := message.UnpackUpdate(syncOrderAnnounceBody)
		require.NoError(t, err)
		session := peer.currentSession()
		session.writeMu.Lock()
		err = session.writeUpdatePreFiltered(update)
		if err == nil {
			err = session.flushWrites()
		}
		session.writeMu.Unlock()
		require.NoError(t, err)
		require.Equal(t, 1, advertised(peer), "the fixture needs one advertised route on each session")
	}
	redConn.reset()
	twinConn.reset()

	red.mu.Lock()
	red.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
	red.mu.Unlock()
	red.refreshForwardFacts()
	reconcileErr := red.reconcileExportFinal()
	// A withdrawal can go through a forward worker, so both are joined first.
	require.NoError(t, r.fwdPool.barrierPeerForKey(t.Context(), red.fwdKey()))
	require.NoError(t, r.fwdPool.barrierPeerForKey(t.Context(), twin.fwdKey()))

	require.Empty(t, twinConn.written(), "the default peer was sent the VRF peer's withdrawal")
	require.Equal(t, 1, advertised(twin), "the default peer lost its Adj-RIB-Out record")
	require.NoError(t, reconcileErr)
	require.Equal(t, []wireUpdate{{withdraws: true}}, parseWireUpdates(t, redConn.written()),
		"the VRF peer is sent the withdrawal and nothing else")
	require.Zero(t, advertised(red), "the VRF peer still holds the withdrawn route")
}
