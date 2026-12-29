// Design: docs/architecture/core-design.md -- the session facts of a route rebuilt from storage
// Related: relay_original_source.go -- originalRelayFactsInInstance, the source identity under test
// Related: replay_forward.go -- replayForwardInput, the refresh rail
// Related: replay_transition.go -- planForwardReplay, the rail of an owner-excluded resend

package reactor

import (
	"context"
	"encoding/hex"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/policyview"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRelayOfEndedSourceHandsItsIdentity ends a source session, brings up its
// successor, and sends the route the ended session delivered on each rail that
// rebuilds it from storage. It reads what the destination's export filter is
// sent: the identity of the ended session, never the successor's.
//
// The peer-up relay and the validation relay of bgp-adj-rib-in are one engine
// request (relay-stored-route bound to the destination session). A resend of
// `clear bgp rib out-excluding-owner` for a row recorded as fresh carries no
// stale level, so the engine plans it over the received input as a forward
// (planForwardReplay), and without replay transactions as a refresh. A reload
// of the export policy relays the stored route again (relayRetainedRun).
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects-2-llgr-egress A-14.
// PREVENTS: a long-lived stale route leaving as fresh because a rail names no
// source, and a route of the ended session judged as the successor's.
func TestRelayOfEndedSourceHandsItsIdentity(t *testing.T) {
	for _, tc := range []struct{ name, instance string }{{"default instance", ""}, {"named instance", renewStaleInstance}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newBoundRelayWireFixture(t, false)
			destination, api := f.target.peer, f.target.api
			filters := &answerTransport{
				reads: []string{
					policyview.FieldSourcePeerOwner.String(), policyview.FieldSourceConnectionID.String(),
					policyview.FieldSourceLLGRAdvertised.String(),
				},
				answer: func(rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
					return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
				},
			}
			api.r.filterTransportSeam = filters
			api.r.orderedEgressSteps = buildOrderedEgressSteps()
			destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
			destination.refreshForwardFacts()
			if tc.instance != "" {
				moveToRenewInstance(t, api.r, destination, f.source)
			}

			// The relaying process retains the source, whose session then ends
			// and is replaced by a later connection of the same owner.
			lease, err := sourceReceipts.acquire(f.route.SourceReceipt, f.target.owner)
			require.NoError(t, err)
			require.NoError(t, lease.retain())
			t.Cleanup(func() {
				require.NoError(t, sourceReceipts.releaseOwned(context.Background(), f.route.SourceReceipt, f.target.owner))
			})
			f.session.closeSourceReceipt()
			successor := sourceSessionFixture(t, f.source)
			require.NoError(t, successor.captureSourceReceipt(f.source, &sourceReceipts))
			t.Cleanup(successor.closeSourceReceipt)
			require.Greater(t, successor.connectionID, f.session.connectionID, "the connection ids of one owner only grow")

			want := `{"source-peer-owner":` + strconv.FormatUint(f.source.sourceOwner, 10) +
				`,"source-connection-id":` + strconv.FormatUint(f.session.connectionID, 10) + `,"source-llgr-advertised":true}`
			requireAsked := func(rail string) {
				t.Helper()
				filters.mu.Lock()
				defer filters.mu.Unlock()
				require.Len(t, filters.sent, 1, "%s: the export filter was asked once", rail)
				require.JSONEq(t, want, string(filters.sent[0].Fields), rail)
				require.Equal(t, tc.instance, canonicalInstance(filters.sent[0].NetworkInstance), rail)
				filters.sent = nil
			}

			ctx := command.ContextWithInstance(t.Context(), tc.instance)
			require.NoError(t, api.RelayStoredRouteBoundInInstance(ctx, tc.instance, destination.settings.Address,
				[]rpc.StoredRoute{f.route}, f.sender, f.target.owner))
			requireAsked("peer-up and validation relay")

			// held is the request bgp-rib builds for the row the relay recorded.
			attributes, err := hex.DecodeString(f.route.AttrHex)
			require.NoError(t, err)
			prefix, err := hex.DecodeString(f.route.NLRIHex)
			require.NoError(t, err)
			held := func() bgptypes.NLRIBatch {
				route, err := nlri.NewWireNLRI(family.IPv4Unicast, prefix, false)
				require.NoError(t, err)
				session := destination.currentSession()
				session.writeMu.Lock()
				receipt := session.sentReceipt.MessageID()
				session.writeMu.Unlock()
				require.NotZero(t, receipt, "the last send produced no ownership receipt")
				return bgptypes.NLRIBatch{
					Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{route},
					NextHop: bgptypes.NewNextHopExplicit(f.source.settings.Address),
					Wire:    attribute.NewAttributesWire(attributes, bgpctx.APIContextID),
					PrePolicy: wireu.PrePolicyInput{Rail: wireu.PrePolicyRailForward, ASN4: true,
						AttributesDistinct: true, Attributes: attributes},
					Replay: bgptypes.ReplayRefresh, SentOwnerMessage: receipt, SourcePolicyEpoch: f.route.SourcePolicyEpoch,
					ReplaySource: bgptypes.ReplaySource{Peer: f.route.SourcePeer, Owner: f.route.SourceOwner,
						ConnectionID: f.route.SourceConnectionID, Message: f.route.MsgID},
				}
			}
			to := selector.Addr(destination.settings.Address)

			batch := held()
			var output rpc.UpdateRouteOutput
			require.NoError(t, api.announceNLRIBatch(plugin.WithOriginProducerContext(ctx, f.target.owner, nil), to, batch, f.sender, &output))
			requireAsked("refresh replay")

			batch = held()
			plan, err := api.planForwardReplay(ctx, to, destination, destination.currentSession(), &batch, f.sender, f.target.owner,
				0, 0, 0, 0, 0, 0, false)
			require.NoError(t, err)
			require.False(t, plan.denied)
			requireAsked("owner-excluded resend of a fresh row")

			pass, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			require.NoError(t, api.relayRetainedRun(pass, tc.instance, destination.settings.Address,
				[]rpc.StoredRoute{f.route}, f.sender, f.target.owner, relayReplay{policyReload: true}))
			requireAsked("export policy reload")
		})
	}
}
