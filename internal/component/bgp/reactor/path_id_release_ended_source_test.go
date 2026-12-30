// Design: docs/architecture/bgp/structural-forwarding.md -- how long a Path Identifier lives.
// Related: forward_path_id.go -- fwdReleaseWithdrawnPathIDs, the code under test.
// Related: slow_filter_receive_test.go -- the same silence on the forwarding path.
// Related: forward_path_mapping_connection_test.go -- the fixture of the original receipts.
package reactor

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/report"
)

// TestEndedWithdrawalComparesMessagesAlone asks which mappings the withdrawal of an
// ended session frees, when its connection is no longer known.
//
// VALIDATES: a mapping of the same or an older message goes. One that a later message
// uses stays, and so does one of an unversioned replay (message 0), because nothing
// says that it is older. A withdrawal without a message frees nothing.
// PREVENTS: an identifier freed under a path that a newer session announces.
// MUTATION: releasedBy drops the test of mapping.origin.messageID; the unversioned
// mapping is then freed.
func TestEndedWithdrawalComparesMessagesAlone(t *testing.T) {
	for _, tc := range []struct {
		name               string
		mapped, withdrawal uint64
		released           bool
	}{
		{"older message", 40, 50, true},
		{"same message", 50, 50, true},
		{"later message", 60, 50, false},
		{"unversioned mapping", 0, 50, false},
		{"unversioned withdrawal", 40, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mapping := fwdPathMapping{id: 1, origin: fwdPathOrigin{connectionID: 7, messageID: tc.mapped}}
			assert.Equal(t, tc.released, mapping.releasedBy(fwdPathOrigin{messageID: tc.withdrawal}))
		})
	}
}

// TestWithdrawalEvictedAfterItsSourceEnded evicts an ADD-PATH withdrawal from the
// recent-update cache when no receipt of its source is left.
//
// VALIDATES: the end of the source is no defect to report, and the identifier of
// the withdrawn path is free again. An identifier that the next session of the
// source uses stays. A receipt missing for a source still current is reported.
// PREVENTS: an event telling the operator to restart Ze because a neighbor left,
// and an identifier kept until that neighbor is removed from the configuration.
func TestWithdrawalEvictedAfterItsSourceEnded(t *testing.T) {
	for _, run := range []struct {
		name      string
		ended     bool // The session of the source ended before the eviction.
		announced bool // The next session announced the path again before the eviction.
	}{
		{name: "ended source", ended: true},
		{name: "source back with the same path", ended: true, announced: true},
		{name: "current source"},
	} {
		t.Run(run.name, func(t *testing.T) {
			report.ResetForTest()
			t.Cleanup(report.ResetForTest)
			saved := fwdPathIDs
			fwdPathIDs = newFwdPathIDTable()
			t.Cleanup(func() { fwdPathIDs = saved })

			source, facts := sourceReceiptFixture(t)
			_, facts.source.ctxID = registerForwardBodyTestContext(t, true, true)
			receipt := mappingConnectionReceipt(t, &facts.source, facts.connectionID)
			destinationCtx, destinationCtxID := registerForwardBodyTestContext(t, true, true)
			destination := forwardBodyTestPeer(destinationCtx, destinationCtxID)
			body := pathIDTestBody(t, 65001, 7)
			id := mappingConnectionEmit(t, mappingConnectionUpdate(t, receipt, body), destination, destinationCtxID)
			withdrawal := mappingConnectionUpdate(t, receipt, fwdShapeBody(fwdPathIDNLRI(7), nil, nil))
			withdrawal.receivedPeer, withdrawal.receivedGeneration = source, facts.source.generation
			cache := newRecentUpdateCache(8)
			t.Cleanup(cache.Stop)
			cache.Add(withdrawal)
			cache.Activate(withdrawal.WireUpdate.MessageID(), 1)

			if run.ended {
				source.state.Store(int32(PeerStateStopped))
			}
			receipt.close()
			if run.announced {
				source.advanceForwardGeneration()
				session := source.newSession()
				t.Cleanup(session.timers.StopAll)
				source.state.Store(int32(PeerStateEstablished))
				next := facts.source
				next.generation = source.forwardGeneration.Load()
				again := mappingConnectionUpdate(t, mappingConnectionReceipt(t, &next, session.connectionID), body)
				require.Equal(t, id, mappingConnectionEmit(t, again, destination, destinationCtxID), "control: the path keeps its identifier")
			}
			require.True(t, cache.Delete(withdrawal.WireUpdate.MessageID()), "control: the withdrawal was cached")

			fwdPathIDs.mu.RLock()
			_, used := fwdPathIDs.used[id]
			fwdPathIDs.mu.RUnlock()
			if !run.ended {
				require.Equal(t, []string{facts.source.strAdr}, raisedSubjects(codeForwardPathOrigin))
				return
			}
			assert.Empty(t, raisedSubjects(codeForwardPathOrigin), "the end of the source was reported as a defect")
			assert.Equal(t, run.announced, used, "the identifier of the withdrawn path")
		})
	}
}
