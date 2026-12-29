// Design: docs/architecture/cli/command-verbs.md -- bulk BGP resets.
package peer

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/ze-software/ze/internal/component/plugin"
)

// TestPeerGroupResetReportsPostponed reads the answers bgp-rib gives to one
// bound replay, and prints the row of each.
//
// VALIDATES: `postponed` reaches the row with its reason, as `replayed` does; a
// result the command does not define stays a failure.
// PREVENTS: a refresh kept until the End-of-RIB being printed as a failed one,
// which sends the operator to repair a session that needs nothing.
// Break: drop resetResultPostponed from the switch in replayAnswerResult.
func TestPeerGroupResetReportsPostponed(t *testing.T) {
	const reason = "ipv4/unicast: Ze has not sent its End-of-RIB for this family on this session yet."
	for _, tc := range []struct {
		answer         plugin.RawJSON
		result, reason string
	}{
		{`{"result":"postponed","reason":"` + reason + `"}`, resetResultPostponed, reason},
		{`{"result":"replayed"}`, resetResultApplied, ""},
		{`{"result":"parked","reason":"later"}`, resetResultFailed, "The RIB returned an unknown replay result."},
	} {
		row := replayAnswerResult(tc.answer).row(&plugin.PeerInfo{Name: "edge1"}, resetOut)
		assert.Equal(t, tc.result, row[resetFieldResult], tc.answer)
		assert.Equal(t, tc.reason, row[resetFieldReason], tc.answer)
	}
}
