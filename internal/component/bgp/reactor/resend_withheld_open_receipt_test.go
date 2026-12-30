// Design: docs/architecture/update-building.md -- a resend that an election may decide
// Related: replay_transition.go -- handleReplayOffer, which leaves a denied resend to an election
// Related: replay_election.go -- resendElectionFor

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestWithheldResendWhileTheEndIsDeliveredIsLeftToElection resends the client's route
// at the start of the long-lived period, while the end of its source's session is still
// being delivered. The client did not send the LLGR Capability.
//
// RFC 9494 Section 4.3: "The route SHOULD NOT be advertised to any neighbor from
// which the Long-Lived Graceful Restart Capability has not been received."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (t): the withdrawal is not
// written, and the prefix is owed. After the close the election moves the client to
// another source with no withdrawal between, or sends the withdrawal when there is none.
// PREVENTS: a client without LLGR that loses a prefix which another source still offers.
// Method: the filter stands for llgr-egress. It withdraws a route at stale level 2.
func TestWithheldResendWhileTheEndIsDeliveredIsLeftToElection(t *testing.T) {
	for _, tt := range []struct {
		name                 string
		another              bool
		announced, withdrawn []string
	}{
		{name: "another source has the prefix", another: true, announced: []string{electionPrefix}},
		{name: "no other source has the prefix", withdrawn: []string{electionPrefix}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.kept, electionPrefix)
			filter := &answerTransport{reads: []string{metaStaleKey}, answer: func(in rpc.FilterUpdateInput) rpc.FilterUpdateOutput {
				if answerFieldsContain(in, `"stale":2`) {
					return rpc.FilterUpdateOutput{Action: rpc.FilterWithdraw}
				}
				return rpc.FilterUpdateOutput{Action: rpc.FilterAccept}
			}}
			e.r.filterTransportSeam = &readvertiseAnswerTransport{optIn: true, answerTransport: filter}
			e.retain(e.kept, endedReloadStore)
			e.down(e.kept)
			require.Equal(t, resendElectionOwed, e.judge(longLivedStaleLevel, true, false, false), "control: the receipt is open")

			offset := len(e.conn.written())
			result := e.readvertiseSource()
			require.Equal(t, 1, filter.calls(), "control: export policy judged the resend")
			require.True(t, result.LeftToElection)
			require.Equal(t, rpc.ReplayPhaseCancelled, result.Phase)
			require.Len(t, e.conn.written(), offset, "no withdrawal is written")
			require.Equal(t, 1, e.owedCount())

			e.delivered(e.kept, true)
			e.level = longLivedStaleLevel
			e.ranked = []endedReloadSource{e.kept}
			if tt.another {
				e.ranked = []endedReloadSource{e.live, e.kept}
			}
			announced, withdrawn := e.settle()
			require.Equal(t, tt.announced, announced)
			require.Equal(t, tt.withdrawn, withdrawn)
			if tt.another {
				require.Same(t, e.live.peer, e.holder())
			}
		})
	}
}
