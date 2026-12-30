// Design: docs/guide/graceful-restart.md -- a removal that bgp-rib refused is asked for again.
// Related: owed_removals.go -- repeatRemoval, which keeps the removal until bgp-rib did it.
// Related: owed_removals_test.go -- refusedCleanup, the engine that can refuse, and the refused cleanups.
package gr

import (
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const repeatedNoLLGRRemoval = "request bgp rib source delete-with-community owner 701 connection 41 family ipv4/unicast community ffff0007"

// refuseRemovals answers each removal with cause, and every other command with "done".
func refuseRemovals(cause string) func(string) error {
	return func(command string) error {
		if _, removes, _ := cleanupScopeOf(grSource{}, command, nil); removes {
			return errors.New(cause)
		}
		return nil
	}
}

// notDrained is how the engine refuses a removal when bgp-rib did not handle its queued
// events in time. bgp-rib does not see that command.
const notDrained = "Cannot run the command on plugin bgp-rib: the plugin did not handle its queued events within 30s"

// enterLongLived takes connection 41 down with a Restart Time of zero, so its long-lived
// period starts at once and the NO_LLGR routes are removed.
func (r *refusedCleanup) enterLongLived(t *testing.T) grSource {
	t.Helper()
	source := grFixtureSource(t, testPeer, 701, 41)
	r.gp.peerCaps[701] = testCap(0, famIPv4)
	r.gp.peerLLGRCaps[701] = &llgrPeerCap{connectionID: 41,
		Families: []llgrCapFamily{{Family: family.IPv4Unicast, ForwardState: true, LLST: 600}}}
	declareLocalLLGR(r.gp, source, family.IPv4Unicast)
	r.gp.handleStructuredState(source, rpc.SessionStateDown, rpc.ReasonTCPFailure)
	require.True(t, r.gp.state.llgrFamilyActive(source, family.IPv4Unicast))
	require.Contains(t, r.sent(), repeatedNoLLGRRemoval)
	return source
}

// VALIDATES: every plugin applied its cleanup and bgp-rib refused the command, at the
// start of the long-lived period and at the End-of-RIB. The removal stays owed through a
// refused repeat, is sent again until bgp-rib does it, and then no more. RFC 9494 Section
// 4.2 lets no NO_LLGR route stay for the long-lived period. The operator is told once.
// PREVENTS: NO_LLGR routes that neighbors keep as long-lived stale, and stale routes that
// wait for the safety timer, because the queue of bgp-rib was long at that moment.
func TestRemovalRefusedByTheRIBIsAskedAgain(t *testing.T) {
	for _, test := range []struct {
		name    string
		lose    func(t *testing.T, r *refusedCleanup)
		owed    int
		refused []string // the round that bgp-rib refuses again
		done    []string // the round in which it does not
	}{
		{name: "NO_LLGR routes", owed: 1, refused: []string{repeatedNoLLGRRemoval}, done: []string{repeatedNoLLGRRemoval},
			lose: func(t *testing.T, r *refusedCleanup) { r.enterLongLived(t) }},
		{name: "End-of-RIB", owed: 2, refused: []string{repeatedFamilyPurge, repeatedPurge}, done: []string{repeatedFamilyPurge, repeatedPurge},
			lose: func(t *testing.T, r *refusedCleanup) {
				r.gp.handleStructuredState(r.open(t, 41), rpc.SessionStateDown, rpc.ReasonTCPFailure)
				next := r.open(t, 42)
				r.gp.handleStructuredState(next, rpc.SessionStateUp, "")
				r.gp.handleEOREvent(next, map[string]any{"eor": map[string]any{"family": "ipv4/unicast"}})
				r.sent()
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := newRefusedCleanup(t)
			r.set(func() { r.refuse, r.refusal = false, refuseRemovals(notDrained) })
			test.lose(t, r)
			require.Equal(t, test.owed, r.owed(), "a removal that bgp-rib refused is owed")
			r.issues.Flush()
			reported := len(snapshotGRIssues(r.pub))
			require.Equal(t, test.owed, reported, "the first refusal of each removal is reported")

			require.True(t, r.gp.repeatOwedRemovals(t.Context()))
			require.Equal(t, test.refused, r.sent())
			require.Equal(t, test.owed, r.owed(), "a refused repeat is neither lost nor doubled")

			r.set(func() { r.refusal = nil })
			require.False(t, r.gp.repeatOwedRemovals(t.Context()), "nothing is owed any more")
			require.Equal(t, test.done, r.sent())
			require.False(t, r.gp.repeatOwedRemovals(t.Context()))
			require.Empty(t, r.sent(), "a removal that bgp-rib did is not asked for again")
			r.issues.Flush()
			require.Len(t, snapshotGRIssues(r.pub), reported, "a repeat raises no report")
		})
	}
}

// VALIDATES: the answer that bgp-rib holds nothing of the connection ends a removal, at
// the first try and at a repeat, and so does the removal of the peer.
// PREVENTS: a removal that is asked for every 30 seconds for a connection that is gone.
func TestRemovalEndsWhenTheRIBHoldsNothing(t *testing.T) {
	notHeld := refuseRemovals(ribSourceNotHeld + "\n\nNo other peer may complete this operation")
	t.Run("first try", func(t *testing.T) {
		r := newRefusedCleanup(t)
		r.set(func() { r.refuse, r.refusal = false, notHeld })
		r.enterLongLived(t)
		require.Zero(t, r.owed())
	})
	t.Run("repeat", func(t *testing.T) {
		r := newRefusedCleanup(t)
		r.set(func() { r.refuse, r.refusal = false, refuseRemovals(notDrained) })
		r.enterLongLived(t)
		require.Equal(t, 1, r.owed())
		r.set(func() { r.refusal = notHeld })
		require.False(t, r.gp.repeatOwedRemovals(t.Context()))
		require.Zero(t, r.owed())
	})
	t.Run("peer removed", func(t *testing.T) {
		r := newRefusedCleanup(t)
		r.set(func() { r.refuse, r.refusal = false, refuseRemovals(notDrained) })
		source := r.enterLongLived(t)
		require.Equal(t, 1, r.owed())
		r.gp.onPeerRemoved(source.grPeer)
		require.False(t, r.gp.repeatOwedRemovals(t.Context()))
		require.Empty(t, r.sent())
	})
}

// VALIDATES: an owed purge takes the place of the owed removal of NO_LLGR routes that it
// covers, and is sent although bgp-rib still refuses that removal.
// PREVENTS: a removal that bgp-rib refuses for good keeping back the purge at the end of
// the long-lived period.
func TestOwedPurgeReplacesTheNoLLGRRemoval(t *testing.T) {
	r := newRefusedCleanup(t)
	r.set(func() { r.refuse, r.refusal = false, refuseRemovals(notDrained) })
	source := r.enterLongLived(t)
	r.gp.dispatchRetained(source, cmdRIBSourcePurgeStale, "family", "ipv4/unicast")
	r.sent()
	require.Equal(t, 1, r.owed())
	r.set(func() {
		r.refusal = func(command string) error {
			if command == cmdRIBSourceDeleteWithCommunity {
				return errors.New("An original community attribute could not be read")
			}
			return nil
		}
	})
	require.False(t, r.gp.repeatOwedRemovals(t.Context()))
	require.Equal(t, []string{repeatedFamilyPurge}, r.sent())
}

// VALIDATES: a round goes on after a removal that is still refused: the purge of another
// family of the same neighbor is sent in that round and is owed no more. The refused one
// stays owed, and the next round asks for it again.
// PREVENTS: stale routes that wait for the timer of bgp-rib because the NO_LLGR routes of
// another family cannot be removed.
// METHOD: bgp-rib refuses the older of two removals for good.
func TestLastingRefusalHoldsBackNoOtherRemoval(t *testing.T) {
	r := newRefusedCleanup(t)
	r.set(func() { r.refuse, r.refusal = false, refuseRemovals(notDrained) })
	source := r.enterLongLived(t)
	r.gp.dispatchRetained(source, cmdRIBSourcePurgeStale, "family", "ipv6/unicast")
	r.sent()
	require.Equal(t, 2, r.owed(), "the NO_LLGR routes of one family and the purge of the other")
	r.set(func() {
		r.refusal = func(command string) error {
			if command == cmdRIBSourceDeleteWithCommunity {
				return errors.New("An original community attribute could not be read")
			}
			return nil
		}
	})
	require.True(t, r.gp.repeatOwedRemovals(t.Context()), "the refused removal is still owed")
	require.Equal(t, []string{repeatedNoLLGRRemoval,
		"request bgp rib source purge-stale owner 701 connection 41 family ipv6/unicast if-held"}, r.sent())
	require.Equal(t, 1, r.owed())
	require.True(t, r.gp.repeatOwedRemovals(t.Context()))
	require.Equal(t, []string{repeatedNoLLGRRemoval}, r.sent())
}

// VALIDATES: the running bgp-rib refuses the removal of a connection it does not hold with
// the words that removalUndone looks for, and refuses a wrong command with others.
// PREVENTS: a change of those words in bgp-rib that makes bgp-gr repeat for ever.
func TestRIBSaysThatItHoldsNothing(t *testing.T) {
	_, rib := newGRWithRealRIB(t)
	args := []string{"owner", "701", "connection", "99", "family", "ipv4/unicast", "community", noLLGRCommunityHex}
	_, err := rib.engine.ExecutePeer(rib.ctx, cmdRIBSourceDeleteWithCommunity, args, "*")
	require.Error(t, err)
	require.False(t, removalUndone(err), "%v", err)
	_, err = rib.engine.ExecutePeer(rib.ctx, cmdRIBSourceDeleteWithCommunity, slices.Clone(args[:4]), "*")
	require.Error(t, err)
	require.True(t, removalUndone(err), "%v", err)
}
