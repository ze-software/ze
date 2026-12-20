// Design: docs/architecture/behavior/peer-lifecycle.md -- a dynamic member built under a configuration that is rolled back
// Related: reactor_dynamic.go -- reconcileDynamicGroupsJournaled, removeRefusedMembersLocked
// Related: reactor_peers.go -- releasePeerForwardingLocked
// Related: peer_removal_test.go -- recordRemovals, memberPresent

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	routepolicy "github.com/ze-software/ze/internal/component/policy"
)

// branchGroup is a dynamic group with one place, whose import chain is filter.
func branchGroup(t *testing.T, filter string) *DynamicGroupConfig {
	t.Helper()
	group := newTestDynamicGroup("branch", []string{"198.51.100.0/24"}, 1)
	group.Settings.Connection = ConnectionPassive
	group.Settings.ImportPolicy = mustPolicy(t, []routepolicy.Ref{{Name: filter}}, routepolicy.FinalAccept)
	group.Settings.Bus = testBusNone()
	return group
}

// loadGroups reconciles a configuration that holds groups and no peer, and
// returns the journal that rolls it back.
func loadGroups(t *testing.T, r *Reactor, groups ...*DynamicGroupConfig) *testJournal {
	t.Helper()
	journal := &testJournal{}
	require.NoError(t, (&reactorAPIAdapter{r: r}).reconcilePeersJournaled(
		nil, Globals{}, dynamicGroupsReadAs(groups), "test", journal))
	return journal
}

// TestRolledBackLoadRemovesTheMembersItBuilt rolls back two loads in a row that
// change the import chain of a group, each after a neighbor connected under it.
//
// VALIDATES: the member built from the refused group is removed with one down,
// its place under max-peers is free, and the neighbor's next connection gets the
// chain of the restored group. A member from before the loads keeps its session.
// PREVENTS: a refused configuration that goes on judging the routes of a neighbor
// that connected while it was in force.
// MUTATION: the restore of the dynamic step removes no member.
func TestRolledBackLoadRemovesTheMembersItBuilt(t *testing.T) {
	ix, branch := dynamicReloadGroup(t), branchGroup(t, "policy:in-$remote_as")
	r, kept := newDynamicReloadReactor(t, ix, netip.MustParseAddr("185.1.69.71"), nil)
	r.SetDynamicGroups([]*DynamicGroupConfig{ix, branch})
	session := NewSession(kept.Settings())
	kept.mu.Lock()
	kept.session = session
	kept.mu.Unlock()
	rec := recordRemovals(r)
	addr := netip.MustParseAddr("198.51.100.71")

	for round := 1; round <= 2; round++ {
		refused := branchGroup(t, "policy:strict-$remote_as")
		journal := loadGroups(t, r, dynamicReloadGroup(t), refused)
		built := r.tryCreateDynamicPeer(addr)
		require.NotNil(t, built)
		require.Equal(t, []string{"policy:strict-$remote_as"}, importRefs(built))
		require.Equal(t, int32(1), refused.ActivePeers.Load())

		require.Empty(t, journal.Rollback())
		require.False(t, memberPresent(r, built), "the refused template still has a member")
		require.Len(t, rec.seen(), round, "one down for each removed member")
		require.Zero(t, branch.ActivePeers.Load(), "the removed member still has its place")
		require.True(t, memberPresent(r, kept))
		require.Same(t, session, kept.currentSession())
		require.Equal(t, int32(1), ix.ActivePeers.Load())
	}

	next := r.tryCreateDynamicPeer(addr)
	require.NotNil(t, next, "the restored group admits no member")
	assert.Equal(t, []string{"policy:in-$remote_as"}, importRefs(next))
	assert.Equal(t, int32(1), branch.ActivePeers.Load())
}

// TestRolledBackLoadKeepsTheMembersOfAcceptedLoads rolls a load back over a
// member built under an earlier load that was accepted.
//
// VALIDATES: the member stays when a later accepted load replaced its group by an
// equal one, and when the refused set holds the very group it was built from.
// PREVENTS: a refused commit resetting neighbors it never touched.
// MUTATION: removeRefusedMembersLocked does not compare the refused set, or does
// not look at the restored one.
func TestRolledBackLoadKeepsTheMembersOfAcceptedLoads(t *testing.T) {
	for _, tc := range []struct {
		name  string
		loads func(t *testing.T, r *Reactor, accepted *DynamicGroupConfig) *testJournal
	}{
		{"its group was replaced by an accepted load", func(t *testing.T, r *Reactor, _ *DynamicGroupConfig) *testJournal {
			t.Helper()
			loadGroups(t, r, branchGroup(t, "policy:in-$remote_as"))
			return loadGroups(t, r, branchGroup(t, "policy:in-$remote_as"))
		}},
		{"the refused set holds its group", func(t *testing.T, r *Reactor, accepted *DynamicGroupConfig) *testJournal {
			t.Helper()
			return loadGroups(t, r, accepted)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{ListenAddr: "127.0.0.1:0", Standalone: true})
			endIdleTimesAtCleanup(t, r)
			accepted := branchGroup(t, "policy:in-$remote_as")
			loadGroups(t, r, accepted)
			member := r.tryCreateDynamicPeer(netip.MustParseAddr("198.51.100.72"))
			require.NotNil(t, member)
			rec := recordRemovals(r)

			require.Empty(t, tc.loads(t, r, accepted).Rollback())
			require.True(t, memberPresent(r, member), "the rollback removed a member of an accepted load")
			assert.Empty(t, rec.seen())
			assert.Equal(t, int32(1), r.dynamicGroups[0].ActivePeers.Load())
		})
	}
}

// TestReloadReleasesTheForwardingOfADroppedPeer drops a peer through the undo of
// its addition, and through a reload that no longer names it.
//
// VALIDATES: the peer's prefix demand and its outgoing pool are gone with it.
// PREVENTS: the demand of peers that no longer exist sizing the forward buffers,
// and one outgoing pool kept for each of them.
// MUTATION: the undo of the addition, or the removal of the reload, does not call
// releasePeerForwardingLocked.
func TestReloadReleasesTheForwardingOfADroppedPeer(t *testing.T) {
	for _, tc := range []struct {
		name string
		drop func(t *testing.T, r *Reactor, added *testJournal)
	}{
		{"undo of its addition", func(t *testing.T, _ *Reactor, added *testJournal) {
			t.Helper()
			require.Empty(t, added.Rollback())
		}},
		{"reload without it", func(t *testing.T, r *Reactor, _ *testJournal) {
			t.Helper()
			require.NoError(t, (&reactorAPIAdapter{r: r}).reconcilePeersJournaled(
				nil, Globals{}, dynamicGroupsNotRead, "test", &testJournal{}))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := New(&Config{})
			settings := NewPeerSettings(netip.MustParseAddr("192.0.2.73"), 65000, 65003, 0x01010101)
			settings.Name = "edge"
			key := fwdKey{peerAddr: settings.PeerKey()}
			demand := func() bool {
				r.fwdWeights.mu.Lock()
				defer r.fwdWeights.mu.Unlock()
				_, tracked := r.fwdWeights.peers[settings.Address]
				return tracked
			}
			added := &testJournal{}
			require.NoError(t, (&reactorAPIAdapter{r: r}).reconcilePeersJournaled(
				[]*PeerSettings{settings}, Globals{}, dynamicGroupsNotRead, "test", added))
			require.True(t, demand(), "precondition: the added peer counts in the buffer budget")
			require.NotNil(t, r.fwdPool.outgoingPool(key), "precondition: the added peer has an outgoing pool")

			tc.drop(t, r, added)
			require.Empty(t, r.peers)
			assert.False(t, demand(), "the dropped peer still counts in the buffer budget")
			assert.Nil(t, r.fwdPool.outgoingPool(key), "the dropped peer still has an outgoing pool")
		})
	}
}
