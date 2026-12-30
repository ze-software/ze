// Design: docs/architecture/update-building.md -- the bytes of a resent long-lived stale route
// RFC: standards/rfc/short/rfc9494.md -- Section 4.2, the mark is sent on
// Related: replay_transition.go -- handleReplayOffer, which picks the chain by the stale level
// Related: non_transitive_replay_test.go -- the fixture of a held received route

package reactor

import (
	"encoding/json"
	"net/netip"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// markedCopyExport is an export attachment whose filters may set what the two filters
// of this test set, as bgp export allows: the MED and the communities. A set that the
// attachment does not allow fails the filter, and its on-error setting drops the route.
const markedCopyExport = "reactor-marked-copy-test export"

func init() {
	fields := []routepolicy.Field{routepolicy.FieldMED, routepolicy.FieldCommunity}
	routepolicy.MustRegisterAttachment("bgp", markedCopyExport, fields, fields)
}

// offerAtLevel offers batch at a stale level under transaction tx, takes the offer
// back, and answers the UPDATE body that a commit would write.
func offerAtLevel(t *testing.T, api *reactorAPIAdapter, batch *bgptypes.NLRIBatch, sender plugin.Sender, tx uint64, level uint8) []byte {
	t.Helper()
	offer := *batch
	offer.Replay = bgptypes.ReplayNone
	offer.Stale = level
	offer.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: tx, StaleLevel: level}
	offered, err := api.AnnounceNLRIBatchResult(t.Context(), selector.All(), offer, sender)
	require.NoError(t, err)
	require.NotNil(t, offered.ReplayResult)
	require.Equal(t, rpc.ReplayPhasePrepared, offered.ReplayResult.Phase)
	require.False(t, offered.ReplayResult.Denied)
	for _, action := range []bgptypes.ReplayAction{bgptypes.ReplayActionCancel, bgptypes.ReplayActionAck} {
		_, err = api.AnnounceNLRIBatchResult(t.Context(), selector.All(), bgptypes.NLRIBatch{
			ReplayControl: bgptypes.ReplayControl{Action: action, TxID: tx}}, sender)
		require.NoError(t, err)
	}
	return offered.ReplayResult.Candidate
}

// TestMarkedCopySameBytesAtBothLevels offers a received route that carries LLGR_STALE
// already, once as a fresh route and once as a long-lived stale one. The first offer
// runs the whole export list over the received route. The second runs the stale filter
// alone over the copy that was sent, or the whole list when the export policy changed.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects A-22 (D23): both offers have the
// bytes that the client was sent first, toward an internal and an external client, with
// and without an export filter that changes the route.
// PREVENTS: a resend at the start of the long-lived period that gives a client other
// attributes than it holds, such as a second local AS in the AS_PATH or a lost MED.
// Method: "stale" stands for llgr-egress. It adds LLGR_STALE to a route that lacks it.
func TestMarkedCopySameBytesAtBothLevels(t *testing.T) {
	const externalAS = 65003
	for _, tt := range []struct {
		name     string
		external bool
		edits    bool // An export filter sets MED 77.
		reloaded bool // The export policy changed after the route was sent.
	}{
		{name: "internal"},
		{name: "internal, with an export filter", edits: true},
		{name: "external", external: true},
		{name: "external, with an export filter", external: true, edits: true},
		{name: "internal, after a policy change", edits: true, reloaded: true},
		{name: "external, after a policy change", external: true, edits: true, reloaded: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			raw := []byte{24, 198, 51, 45}
			received := prePolicyRailBody(raw, prePolicyRailOrigin, prePolicyRailPath, prePolicyRailNextHop,
				makeAttr(0xC0, byte(attribute.AttrCommunity), []byte{0xFF, 0xFF, 0x00, 0x06}))
			transport := &answerTransport{reads: []string{rpc.FilterFieldRaw}, sets: []string{"med", "community"},
				answer: func(input rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
					switch {
					case input.Filter == "stale" && !carriesLLGRStale(input.Raw):
						return rpc.FilterUpdateOutput{Action: rpc.FilterModify, Sets: []rpc.FilterSet{{
							Field: "community", Action: rpc.FilterSetActionAdd, Value: json.RawMessage(strconv.Quote("65535:6"))}}}
					case input.Filter == "policy" && tt.edits:
						return answerSet("med", "77")
					}
					return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
				}}
			f := newPrePolicyRailFixture(t, transport)
			f.r.filterTransportSeam = &ntStaleTransport{answerTransport: transport}
			peer, session := f.destination, f.destination.session
			if tt.external {
				peer.settings.PeerAS = externalAS
			}
			peer.settings.ExportPolicy = answerPolicyAt(t, markedCopyExport, routepolicy.FinalAccept, "policy", "stale")
			session.negotiated = forwardFixtureNegotiation(peer)
			peer.refreshForwardFacts()

			records := recordSentPrePolicy(session)
			forwardPrePolicyRail(t, f, "general", received, nil)
			first := awaitSentPrePolicy(t, records)
			f.flush(t)
			_, _, med, hasMED := attribute.AttrFind(first.sentAttrs, attribute.AttrMED)
			require.Equal(t, tt.edits, hasMED, "control: the export filter changed the route that was sent")
			if hasMED {
				require.Equal(t, []byte{0, 0, 0, 77}, med)
			}

			batch := forwardReplayBatch(t, f, family.IPv4Unicast, raw, first)
			batch.DestinationOwner = peer.sourceOwner
			// The row of bgp-rib holds the next hop that was sent.
			_, _, value, found := attribute.AttrFind(first.sentAttrs, attribute.AttrNextHop)
			require.True(t, found)
			nextHop, valid := netip.AddrFromSlice(value)
			require.True(t, valid)
			batch.NextHop = bgptypes.NewNextHopExplicit(nextHop)

			if tt.reloaded {
				peer.mu.Lock()
				peer.noteExportPolicyChangeLocked()
				peer.mu.Unlock()
				peer.refreshForwardFacts()
			}
			chain := staleChainFor(peer, batch.SentOwnerMessage)
			require.Equal(t, tt.reloaded, chain.judgeAll, "control: which filters judge the stale offer")
			require.True(t, f.r.readvertises(chain), "control: a filter opted into the stale rail")
			if session.initialReplay.Load() == 0 {
				session.initialReplay.Store(71)
			}
			peer.establishedSession.Store(session)
			sender, err := plugin.OperatorSender().WithDestination(peer.sourceOwner, session.initialReplay.Load())
			require.NoError(t, err)

			api := &reactorAPIAdapter{r: f.r}
			fresh := offerAtLevel(t, api, &batch, sender, 1, 0)
			stale := offerAtLevel(t, api, &batch, sender, 2, longLivedStaleLevel)
			require.True(t, holdsLLGRStale(t, fresh))
			require.Equal(t, first.sentAttrs, receivedAttributes(t, fresh), "the fresh offer restates what was sent")
			require.Equal(t, fresh, stale, "the stale offer has the same bytes")
		})
	}
}
