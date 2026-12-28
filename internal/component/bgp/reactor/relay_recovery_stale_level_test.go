// Design: docs/architecture/plugin/rib-storage-design.md -- the stale level in a recovery snapshot
// RFC: standards/rfc/short/rfc9494.md -- Section 4.3, a long-lived stale route
// Related: relay_recovery.go -- queueRecovery

package reactor

import (
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/require"

	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRecoveryJudgesSurvivorAtItsStaleLevel verifies that the export policy
// judges the route an election chose at the stale level bgp-rib keeps for it.
//
// VALIDATES: a policy that refuses long-lived stale routes sees level 2 and the
// destination gets a withdrawal; a fresh survivor names no level and is sent.
// PREVENTS: a route the operator marked stale, whose source is connected, being
// withdrawn, elected as its own replacement and kept by a neighbor without LLGR.
// Method: the filter refuses what bgp-gr's llgr-egress withdraws by default, a
// route at level 2, and the election answers one survivor at each level.
func TestRecoveryJudgesSurvivorAtItsStaleLevel(t *testing.T) {
	for name, tc := range map[string]struct {
		level uint8
		field string
	}{"fresh": {0, "{}"}, "long-lived stale": {2, `{"stale":2}`}} {
		t.Run(name, func(t *testing.T) {
			r, source, destination, conn, ctxID := newSyncOrderRail(t)
			r.clock = clock.RealClock{}
			source.recvCtxID = ctxID
			origin := captureRecoveryFixtureOrigin(t, source, source.currentSession(), ctxID)
			destination.testInitialSync().sendingInitialRoutes.Store(0)
			destination.session.setSendCtxID(ctxID)
			destination.session.onMessageReceived = r.capturedMessageReceiver
			destination.session.negotiated = forwardFixtureNegotiation(destination)
			failed := recoveryAdvertiseFailed(t, r, destination, syncOrderAnnounceBody)
			setup := len(conn.written())
			recoveryOwnerStart(t, r, destination)

			filter := &answerTransport{reads: []string{metaStaleKey}, answer: func(in rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
				if answerFieldsContain(in, `"stale":2`) {
					return rpc.FilterUpdateOutput{Action: rpc.FilterReject}
				}
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
			}}
			r.filterTransportSeam = filter
			r.orderedEgressSteps = buildOrderedEgressSteps()
			destination.settings.ExportPolicy = answerPolicy(t, routepolicy.FinalAccept, exportLibraryFilter)
			destination.refreshForwardFacts()

			stored := storedIPv4Route(source.Settings().Address.String())
			attrs, err := hex.DecodeString(stored.AttrHex)
			require.NoError(t, err)
			epoch := source.sourcePolicyEpoch.Load()
			owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
				return recoverySurvivorAnswer(request, syncOrderPrefixWire, ribevents.RecoveryRoute{Source: origin.address,
					SourceOwner: origin.owner, SourceReceipt: origin.receipt, SourcePolicyEpoch: epoch,
					NLRI: syncOrderPrefixWire, Attributes: attrs, NextHop: []byte{1, 1, 1, 1}, MessageID: 81, StaleLevel: tc.level}), nil
			})
			t.Cleanup(owner.Close)
			require.NoError(t, recoveryDepart(t, r, destination, failed.Settings().Address, failed.sourceOwner, "192.0.2.0/24"))

			filter.mu.Lock()
			require.Len(t, filter.sent, 1)
			require.JSONEq(t, tc.field, string(filter.sent[0].Fields))
			filter.mu.Unlock()
			written := recoveryWrittenUpdates(t, conn.written()[setup:])
			require.Len(t, written, 1)
			if tc.level == 0 {
				require.Equal(t, syncOrderPrefixWire, written[0].NLRI)
				require.Empty(t, written[0].WithdrawnRoutes)
			} else {
				require.Empty(t, written[0].NLRI)
				require.Equal(t, syncOrderPrefixWire, written[0].WithdrawnRoutes)
			}
			r.fwdPool.Stop()
		})
	}
}
