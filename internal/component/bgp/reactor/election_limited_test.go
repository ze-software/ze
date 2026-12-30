// Design: docs/guide/add-path.md -- the best paths under the peer's PATHS-LIMIT
// Related: session_paths_limit_elect.go -- queuePathsLimitElection
// Related: election_retained_test.go -- the same rules at a client without ADD-PATH

package reactor

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// TestPathsLimitElectionNotesPassedSource contests a route at a client that
// holds its limit of two paths. The best path's session has ended, and that end
// is still being delivered.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (v) and (w): the
// election decides without that path and notes the prefix. The close of the
// receipt asks for the election again. Nothing is retained here, so that
// election excludes the ended session, asks once more, and ends.
// PREVENTS: a prefix forgotten while a better retained path could take a slot,
// and rounds that never end.
func TestPathsLimitElectionNotesPassedSource(t *testing.T) {
	r, destination, _, conn := recoveryLimitedRail(t)
	destination.refreshForwardFacts()
	source, _ := newAnnouncePeer(t, "192.0.2.10")
	source.recvCtxID = destination.sendContextID()
	r.peers[source.Settings().PeerKey()] = source
	held := [][]byte{{0, 0, 0, 0, 24, 192, 0, 2}, {0, 0, 0, 7, 24, 192, 0, 2}}
	for _, raw := range held {
		require.NoError(t, ownershipWriterForward(t, destination, source, ownershipRailBody(family.IPv4Unicast, false, raw, 0), false))
	}
	recoveryOwnerStart(t, r, destination)
	better, _ := newAnnouncePeer(t, "192.0.2.11")
	better.recvCtxID = destination.sendContextID()
	r.peers[better.Settings().PeerKey()] = better
	attachRecoveryOwner(t, r, source, better)
	original := captureRecoveryFixtureOrigin(t, better, better.currentSession(), destination.sendContextID())
	ending := rfc8212RecoverySurvivor(original, better.advanceSourcePolicyEpoch(), []byte{0, 0, 0, 1, 24, 192, 0, 2}, 41)
	ending.PathID, ending.AddPath = 1, true
	better.state.Store(int32(PeerStateStopped))
	kept := ribevents.RecoveryRoute{Source: source.Settings().Address, SourceOwner: source.sourceOwner,
		NLRI: held[0], AddPath: true, Attributes: rfc8212RecoveryAttributes, NextHop: []byte{192, 0, 2, 1}}
	var lookups recoveryLookups
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		seen := request
		seen.Keys = slices.Clone(request.Keys) // The worker reuses its key buffer.
		lookups.add(seen)
		outcomes := make([]ribevents.RecoveryOutcome, len(request.Keys))
		for i := range request.Keys {
			outcomes[i] = ribevents.RecoveryOutcome{NLRI: request.Keys[i].NLRI, Survivors: []ribevents.RecoveryRoute{ending, kept}}
			if slices.Contains(request.Keys[i].Excluded, better.sourceOwner) {
				outcomes[i].Survivors = []ribevents.RecoveryRoute{kept}
			}
		}
		return outcomes, nil
	})
	t.Cleanup(owner.Close)
	decided := func() bool {
		destination.adjOut.mu.Lock()
		defer destination.adjOut.mu.Unlock()
		return len(destination.adjOut.owed) == 0
	}
	noted := func() int {
		sourceReceipts.mu.Lock()
		defer sourceReceipts.mu.Unlock()
		return len(better.currentSession().sourceReceipt.Load().record.notes)
	}
	setup := len(conn.written())

	require.NoError(t, ownershipWriterForward(t, destination, source,
		ownershipRailBody(family.IPv4Unicast, false, []byte{0, 0, 0, 9, 24, 192, 0, 2}, 0), false))
	lowEventually(t, func() bool { return noted() == 1 }, "the election notes the prefix on the ending session")
	lowEventually(t, decided, "the election does not wait for that end")
	before := lookups.all()
	for _, request := range before {
		require.NotContains(t, request.Keys[0].Excluded, better.sourceOwner, "a limited election excludes nobody meanwhile")
	}

	better.currentSession().closeSourceReceipt()
	lowEventually(t, func() bool { return len(lookups.all()) >= len(before)+2 && decided() }, "the close asks for the election again")
	after := lookups.all()[len(before):]
	require.NotContains(t, after[0].Keys[0].Excluded, better.sourceOwner)
	require.Contains(t, after[1].Keys[0].Excluded, better.sourceOwner, "the next best path can be missing from the first answer")
	require.Empty(t, recoveryWrittenUpdates(t, conn.written()[setup:]), "the peer keeps both paths it holds")
}
