// Design: docs/architecture/api/process-protocol.md -- replay-leave-to-election
// Related: replay_control.go -- replayControlFromMeta

package update

import (
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
)

// TestLeaveToElectionIsReadOnAnOfferAlone reads the permission of a resend.
//
// VALIDATES: the boolean true on the offer of a held route is the permission.
// PREVENTS: a permission that Ze reads from a request that offers no held route, or
// ignores because its value has another type.
func TestLeaveToElectionIsReadOnAnOfferAlone(t *testing.T) {
	groups := []bgptypes.NLRIGroup{{Announce: make([]nlri.NLRI, 1)}}
	meta := func(action string, value any) map[string]any {
		return map[string]any{bgptypes.ReplayActionMeta: action, bgptypes.ReplayTxMeta: "7", bgptypes.ReplayLeaveToElectionMeta: value}
	}
	ctrl, err := replayControlFromMeta(meta("offer", true), 9, groups)
	require.NoError(t, err)
	require.True(t, ctrl.LeaveToElection)

	for _, value := range []any{false, "true", 1} {
		_, err = replayControlFromMeta(meta("offer", value), 9, groups)
		require.ErrorContains(t, err, "replay-leave-to-election must be the boolean true")
	}
	_, err = replayControlFromMeta(meta("offer", true), 0, groups)
	require.ErrorContains(t, err, "replay-leave-to-election requires sent-owner-message")
	_, err = replayControlFromMeta(meta("status", true), 0, nil)
	require.ErrorContains(t, err, "accepted only on replay-action offer")
	_, err = replayControlFromMeta(map[string]any{bgptypes.ReplayLeaveToElectionMeta: true}, 9, groups)
	require.ErrorContains(t, err, "requires replay-action")
}
