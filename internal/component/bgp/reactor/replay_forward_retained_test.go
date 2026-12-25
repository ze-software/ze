// Design: docs/architecture/api/process-protocol.md -- Update-route command and admission results: a refresh of a retained source's route is bound
// Related: replay_forward.go -- replayForwardInput, the bound request
// Related: relay_cold_source.go -- retainedColdRelaySource
// Related: replay_forward_test.go -- forwardReplayBatch, requireSameSend

package reactor

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRefreshOfRetainedDownSourceRelays forwards a received route from S to
// D, has the relaying process acquire and retain its lease on S's receipt,
// ends S's session, then refreshes the route through the update-route entry.
//
// VALIDATES: RFC 2918 Section 4 -- "the BGP speaker shall re-advertise to
// that peer the Adj-RIB-Out": a refresh request bound to D's Session relays a
// route whose source is down but retained, under the process's retained
// lease, writing one UPDATE equal to the first send and counting it
// announced. The same request unbound is refused for want of a live source
// and writes nothing.
// PREVENTS: a route the RIB retains for a graceful-restart source, or after
// `request bgp rib retain-routes`, being withheld from a destination that
// asks for its Adj-RIB-Out again.
func TestRefreshOfRetainedDownSourceRelays(t *testing.T) {
	raw := []byte{24, 198, 51, 41}
	f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
	body := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyOpaque)
	records := recordSentPrePolicy(f.destination.session)
	forwardPrePolicyRail(t, f, "general", body, nil)
	first := awaitSentPrePolicy(t, records)
	f.flush(t)
	batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)

	// The relaying process holds a retained lease on S's original receipt,
	// as bgp-rib does once retain-routes ran for S.
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(rsFixtureRelay)), done, nil)
	require.NoError(t, err)
	original := f.source.currentSession()
	receipt := original.sourceReceiptID()
	require.NotZero(t, receipt, "the source session holds no receipt")
	lease, err := sourceReceipts.acquire(receipt, owner)
	require.NoError(t, err)
	require.NoError(t, lease.retain())
	t.Cleanup(func() {
		require.NoError(t, sourceReceipts.releaseOwned(context.Background(), receipt, owner))
	})

	// S's session ends: its delivery closes and the peer leaves Established.
	original.closeSourceReceipt()
	f.source.state.Store(int32(PeerStatePassive))

	// D grants the process its UPDATEs, and the bound request names D's
	// established Session.
	addTestPeerBusGrant(f.destination.settings, testPeerEndpointGrant{Name: rsFixtureRelay, Send: []string{"update"}})
	publishTestBusGraph(t, f.r)
	f.destination.refreshForwardFacts()
	session := f.destination.session
	if session.initialReplay.Load() == 0 {
		session.initialReplay.Store(71)
	}
	f.destination.establishedSession.Store(session)
	sender, err := plugin.SenderOf(keytest.Default(rsFixtureRelay)).WithDestination(f.destination.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)

	api := &reactorAPIAdapter{r: f.r}
	destination := selector.Addr(f.destination.Settings().Address)
	written := len(f.conn.written())

	var unbound rpc.UpdateRouteOutput
	require.ErrorIs(t, api.announceNLRIBatch(t.Context(), destination, batch, plugin.OperatorSender(), &unbound), errRelayNoSource,
		"an unbound refresh reached a source that is down")
	f.flush(t)
	require.Len(t, f.conn.written(), written, "the refused unbound refresh reached the wire")

	var output rpc.UpdateRouteOutput
	bound := plugin.WithOriginProducerContext(t.Context(), owner, nil)
	require.NoError(t, api.announceNLRIBatch(bound, destination, batch, sender, &output))
	require.Equal(t, uint32(1), output.Announced)
	requireSameSend(t, first, awaitSentPrePolicy(t, records))
	f.flush(t)
	require.Len(t, updateBodies(t, f.conn.written()[written:]), 1, "the bound refresh wrote other than one UPDATE")
}
