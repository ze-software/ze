// Design: docs/architecture/api/process-protocol.md -- live enrollment and the receive-grant removal barrier.
package reactor

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func boundSourceGrant(t *testing.T, peer *Peer, name string) {
	t.Helper()
	setTestPeerBus(t, peer, testBusSourceLease(name))
}
func TestBoundLiveSourceGrantCutRefusesNewEnrollment(t *testing.T) {
	peer, facts := sourceReceiptFixture(t)
	var store sourceReceiptStore
	live, err := store.issue(facts)
	require.NoError(t, err)
	defer live.close()
	owner, done := sourceReceiptOwner(t)
	defer close(done)
	boundSourceGrant(t, peer, "foreign")
	_, err = store.beginLive(live.ID(), owner, peer.sourcePolicyEpoch.Load())
	require.Error(t, err)
	boundSourceGrant(t, peer, "rib")
	write, err := store.beginLive(live.ID(), owner, peer.sourcePolicyEpoch.Load())
	require.NoError(t, err)
	require.NoError(t, write.current())
	boundSourceGrant(t, peer, "foreign")
	_, err = store.beginLive(live.ID(), owner, peer.sourcePolicyEpoch.Load())
	require.Error(t, err, "an existing transient guard cannot grant another live write after the receive cut")
	// The live receive-grant removal barrier (revokeRemovedSourceGrants)
	// cancels the held guard and cannot acknowledge until it completes.
	canceled, stop := context.WithCancel(t.Context())
	stop()
	require.ErrorIs(t, store.revokePeerOwner(canceled, peer, owner), context.Canceled)
	require.Error(t, write.current(), "the cut's revocation must cancel the held transient guard")
	write.complete()
	require.Empty(t, live.record.leases)
}
