// Design: docs/architecture/plugin/rib-storage-design.md -- a renewed restore is judged at the stale level bgp-rib gave the route
// Related: replay_transition.go -- handleReplayRenew and planForwardReplay, the producers under test
// Related: replay_transition_regression_test.go -- setupReplayPeerWithRotatedToken, setupReplaySourcePeer

package reactor

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// renewStaleInstance is the named network instance of the two instance tests.
const renewStaleInstance = "red"

// moveToRenewInstance moves peers from the default network instance of r to
// renewStaleInstance, and publishes the bus graph that names them there.
func moveToRenewInstance(t *testing.T, r *Reactor, peers ...*Peer) {
	t.Helper()
	require.NoError(t, r.ConfigureInstance(renewStaleInstance, 1001, renewStaleInstance, nil,
		&Config{LocalAS: 65000, RouterID: 0x01020301}))
	for _, peer := range peers {
		peer.mu.Lock()
		peer.settings.NetworkInstance = renewStaleInstance
		peer.mu.Unlock()
	}
	// publishTestBusGraph reads the default instance's peers, so it runs before
	// the move.
	publishTestBusGraph(t, r)
	r.mu.Lock()
	for _, peer := range peers {
		key := peer.settings.PeerKey()
		delete(r.peers, key)
		r.peerMapLocked(renewStaleInstance)[key] = peer
	}
	r.mu.Unlock()
	for _, peer := range peers {
		peer.refreshForwardFacts()
	}
}

// renewStaleRun is one renewal of a received route: the engine's answer, the
// requests the exporting process was asked, and the calls of the export filter.
type renewStaleRun struct {
	out     *rpc.UpdateRouteOutput
	err     error
	peer    *Peer
	asked   []rpc.CurrentExportOfferInput
	filters *answerTransport
}

// renewStale renews one received route at level toward an external neighbor,
// in the named instance when named is true. The neighbor's export filter stands
// in for llgr-egress toward a neighbor without LLGR: it withdraws a route at
// stale level 2.
//
// Each change runs on the reactor and the request just before the renewal.
func renewStale(t *testing.T, named bool, level uint8, changes ...func(*Reactor, *bgptypes.NLRIBatch)) *renewStaleRun {
	t.Helper()
	peer, api, sender := setupReplayPeerWithRotatedToken(t, family.IPv4Unicast)
	source, session, receipt := setupReplaySourcePeer(t, api, "10.0.0.19", 65019, 0x0a000013)
	run := &renewStaleRun{peer: peer}
	run.filters = &answerTransport{reads: []string{metaStaleKey}, answer: func(in rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
		if answerFieldsContain(in, `"stale":2`) {
			return rpc.FilterUpdateOutput{Action: rpc.FilterWithdraw}
		}
		return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
	}}
	api.r.filterTransportSeam = run.filters
	api.r.orderedEgressSteps = buildOrderedEgressSteps()
	peer.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
	peer.refreshForwardFacts()

	builder := attribute.NewBuilder()
	builder.SetOrigin(uint8(attribute.OriginIGP))
	builder.SetASPath([]uint32{65019})
	builder.SetNextHopAddr(netip.MustParseAddr("10.0.0.19"))
	attrs := builder.Build()
	key, _ := replayKeyNLRIBytes(ipv4PrefixNLRI(t, "203.0.113.0/24", 0, false), false)

	ended, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf("rs-exporter"), ended.Done(), ended.Done())
	require.NoError(t, err)
	owner, err = owner.WithConnection(func(context.Context, rpc.CurrentSelectionInput) (*rpc.CurrentSelectionOutput, error) {
		return nil, errors.New("unused")
	}, ended)
	require.NoError(t, err)
	owner, err = owner.WithCurrentExportOffer(func(_ context.Context, in rpc.CurrentExportOfferInput) (*rpc.CurrentExportOfferOutput, error) {
		run.asked = append(run.asked, in)
		return &rpc.CurrentExportOfferOutput{
			NetworkInstance: in.NetworkInstance, Destination: in.Destination,
			DestinationOwner: in.DestinationOwner, DestinationSession: in.DestinationSession,
			TxID: in.TxID, Cut: in.Cut, Family: in.Family, KeyNLRI: bytes.Clone(in.KeyNLRI),
			Status: rpc.CurrentExportOfferOffered, Revision: 17,
			Offer: &rpc.CurrentExportOfferPayload{
				SourceReceipt: receipt.ID(),
				Route: rpc.StoredRoute{
					SourcePeer: source.addrString, SourceOwner: source.sourceOwner, SourceReceipt: receipt.ID(),
					SourceConnectionID: session.connectionID, SourcePolicyEpoch: 1, Family: family.IPv4Unicast.String(),
					NLRIHex: hex.EncodeToString(key), AttrHex: hex.EncodeToString(attrs), NextHopHex: "0a000013", MsgID: 88,
				},
			},
		}, nil
	})
	require.NoError(t, err)
	api.r.exportOfferOwnerSeam = func(*Peer, string) (plugin.SelectedOwner, error) { return owner, nil }

	ctx := t.Context()
	if named {
		moveToRenewInstance(t, api.r, peer, source)
		ctx = command.ContextWithInstance(ctx, renewStaleInstance)
	}
	batch := bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{
			Action: bgptypes.ReplayActionRenew, TxID: 1, Family: family.IPv4Unicast, HasFamily: true, KeyNLRI: key, StaleLevel: level,
		},
	}
	for _, change := range changes {
		change(api.r, &batch)
	}
	run.out, run.err = api.AnnounceNLRIBatchResult(ctx, selector.All(), batch, sender)
	return run
}

// TestReplayRenewCarriesStaleLevel renews a received route at each stale level,
// toward an external neighbor whose export filter withholds level 2.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress AC-9: the
// export chain reads the level of the request, so a long-lived stale route is
// withheld and a route renewed with no level is judged as a fresh one.
// PREVENTS: a restore of a route the exporting process holds without a level
// passing llgr-egress as fresh.
func TestReplayRenewCarriesStaleLevel(t *testing.T) {
	for _, tc := range []struct {
		name     string
		level    uint8
		withheld bool
	}{
		{"no level", 0, false},
		{"conventional GR", 1, false},
		{"long-lived stale", 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := renewStale(t, false, tc.level)
			require.NoError(t, run.err)
			require.Equal(t, 1, run.filters.calls(), "export policy judges the renewed route once")
			require.Equal(t, tc.level > 0, answerFieldsContain(run.filters.sent[0], `"stale"`), "the filter is sent a level when there is one")
			require.Len(t, run.asked, 1)
			require.Equal(t, tc.level, run.asked[0].StaleLevel)
			if tc.withheld {
				result := requireValidReplayResult(t, run.peer, run.out, rpc.ReplayPhaseCommitted)
				require.True(t, result.Denied)
				require.NotEmpty(t, result.DenialReceipt, "the route stays owed under a new proof")
				return
			}
			result := requireValidReplayResult(t, run.peer, run.out, rpc.ReplayPhasePrepared)
			require.True(t, result.Restored)
			require.False(t, result.Denied)
		})
	}
}

// TestReplayRenewStaysInDestinationInstance renews a route between two peers of
// a named network instance.
//
// VALIDATES: the exporting process is asked for the route in the destination's
// instance, and the source is resolved there.
// PREVENTS: a renewal in a VRF asking the default instance's route server, or
// failing because its source is not a peer of the default instance.
func TestReplayRenewStaysInDestinationInstance(t *testing.T) {
	run := renewStale(t, true, 0)
	require.NoError(t, run.err)
	require.Len(t, run.asked, 1)
	require.Equal(t, renewStaleInstance, run.asked[0].NetworkInstance)
	result := requireValidReplayResult(t, run.peer, run.out, rpc.ReplayPhasePrepared)
	require.True(t, result.Restored)
	require.NotEmpty(t, result.Candidate)
}

// TestReplayOfferOfReceivedRouteStaysInDestinationInstance offers and commits a
// held received route between two peers of a named network instance.
//
// VALIDATES: planForwardReplay resolves the route's source in the destination's
// instance.
// PREVENTS: a refresh in a VRF refusing every received route because the source
// is not a peer of the default instance.
func TestReplayOfferOfReceivedRouteStaysInDestinationInstance(t *testing.T) {
	raw := []byte{24, 198, 51, 44}
	received := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop, prePolicyRailMED(44))
	f := newPrePolicyRailFixture(t, prePolicyRailAccepting())
	peer, session := f.destination, f.destination.session
	records := recordSentPrePolicy(session)
	forwardPrePolicyRail(t, f, "general", received, nil)
	first := awaitSentPrePolicy(t, records)
	f.flush(t)
	batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
	batch.DestinationOwner = peer.sourceOwner

	if session.initialReplay.Load() == 0 {
		session.initialReplay.Store(71)
	}
	peer.establishedSession.Store(session)
	moveToRenewInstance(t, f.r, peer, f.source)
	sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, session.initialReplay.Load())
	require.NoError(t, err)
	candidate := ntOfferAndCommit(command.ContextWithInstance(t.Context(), renewStaleInstance), t, &reactorAPIAdapter{r: f.r},
		selector.Addr(peer.Settings().Address), &batch, sender)
	require.Equal(t, first.sentAttrs, receivedAttributes(t, candidate), "the offer restates what was first sent")
}
