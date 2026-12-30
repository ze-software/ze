// Design: docs/architecture/core-design.md -- the retained routes a post-commit export pass judges
// Related: session_ownership.go -- offersRetained and leavesRetained, the rule under test
// Related: policy_reload_ended_source_test.go -- the fixture

package reactor

import (
	"encoding/hex"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// elect starts the destination's recovery worker beside the reload fixture.
// Every election answers survivor, or a withdrawal when it is nil. The answer
// holds every key's request, so a test can say that none was asked. The process
// that answers receives the routes of sources, and of no other peer: without a bus
// block a peer sends its routes to every process, so the others get one that sends
// to none.
func (f *endedReloadFixture) elect(survivor *rpc.StoredRoute, sources ...*Peer) *recoveryLookups {
	f.t.Helper()
	var unreceived []*Peer
	for _, source := range []*Peer{f.live.peer, f.kept.peer, f.other.peer} {
		if !slices.Contains(sources, source) {
			source.settings.Bus = testBusNone()
			unreceived = append(unreceived, source)
		}
	}
	attachRecoveryOwner(f.t, f.r, sources...)
	recoveryOwnerStart(f.t, f.r, f.dst)
	lookups := new(recoveryLookups)
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		lookups.add(request)
		if survivor == nil {
			return recoveryWithdrawAnswer(request), nil
		}
		return recoverySurvivorAnswer(request, request.Keys[0].NLRI, f.survivor(survivor)), nil
	})
	f.t.Cleanup(owner.Close)
	for _, source := range sources {
		require.True(f.t, f.session.recoveryOwedFor(source), "the fixture has no election owner, so nothing is ever owed")
	}
	for _, source := range unreceived {
		require.False(f.t, f.session.recoveryOwedFor(source), "the election owner receives a source that the test withholds from it")
	}
	return lookups
}

func (f *endedReloadFixture) survivor(route *rpc.StoredRoute) ribevents.RecoveryRoute {
	f.t.Helper()
	decode := func(text string) []byte {
		raw, err := hex.DecodeString(text)
		require.NoError(f.t, err)
		return raw
	}
	return ribevents.RecoveryRoute{Source: f.live.peer.settings.Address, SourceOwner: route.SourceOwner,
		SourceReceipt: route.SourceReceipt, SourcePolicyEpoch: route.SourcePolicyEpoch, MessageID: route.MsgID,
		NLRI: decode(route.NLRIHex), Attributes: decode(route.AttrHex), NextHop: decode(route.NextHopHex)}
}

// holder is the source of the only route the destination holds, nil for none.
func (f *endedReloadFixture) holder() *Peer {
	table := &f.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	for _, entry := range table.routes {
		return entry.owner.source
	}
	return nil
}

// TestPolicyReloadRestoresRetainedRouteWithoutElection verifies that a reload
// sends a retained route its own earlier withdrawal left a tombstone for.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
//
// VALIDATES: the route comes back in the pass that permits it, unchanged passes
// write nothing, and no election is asked.
// PREVENTS: the offer being owed to an election that has no route of its source.
// Method: the withdrawal that starts the long-lived period is written with no
// election (isPolicyDenialWithdrawal), so it leaves a tombstone. Here the
// election owner starts after the withdrawal, which leaves the same tombstone.
func TestPolicyReloadRestoresRetainedRouteWithoutElection(t *testing.T) {
	f := newEndedReloadFixture(t, "", endedReloadFirst)
	f.retain(f.kept, endedReloadFirst)
	f.serve([]rpc.StoredRoute{f.route(f.kept, endedReloadKept)})
	f.end(f.kept)

	announced, withdrawn, err := f.reload(f.context())
	require.NoError(t, err)
	require.Equal(t, []string{endedReloadKept}, announced)
	require.Empty(t, withdrawn)

	f.deny(endedReloadKept)
	announced, withdrawn, err = f.reload(f.context())
	require.NoError(t, err)
	require.Empty(t, announced)
	require.Equal(t, []string{endedReloadKept}, withdrawn)
	f.dst.adjOut.mu.Lock()
	tombstones := len(f.dst.adjOut.tombstones)
	f.dst.adjOut.mu.Unlock()
	require.Equal(t, 1, tombstones, "the withdrawal left no tombstone, so the case under test is not reached")
	lookups := f.elect(nil, f.live.peer, f.other.peer)

	f.deny()
	announced, withdrawn, err = f.reload(f.context())
	require.NoError(t, err)
	require.Equal(t, []string{endedReloadKept}, announced, "the permitted route comes back")
	require.Empty(t, withdrawn)

	announced, withdrawn, err = f.reload(f.context())
	require.NoError(t, err)
	require.Empty(t, announced, "an unchanged route writes nothing")
	require.Empty(t, withdrawn)
	require.Empty(t, lookups.all(), "a retained route is never owed to an election")
}

// TestPolicyReloadRetainedRouteYieldsToLiveSource verifies which source a
// destination holds when a live and a retained source offer one prefix.
//
// VALIDATES: the live source's route is held whichever offer comes first. A
// retained offer that comes second asks for an election, which keeps the live
// route, and one that comes first is replaced by the election the live offer asks
// for.
// PREVENTS: a retained route replacing a live one with no election.
func TestPolicyReloadRetainedRouteYieldsToLiveSource(t *testing.T) {
	for _, tc := range []struct {
		name          string
		retainedFirst bool
	}{{"the live offer is first", false}, {"the retained offer is first", true}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newEndedReloadFixture(t, "", endedReloadFirst)
			live, kept := f.route(f.live, endedReloadKept), f.route(f.kept, endedReloadKept)
			page := []rpc.StoredRoute{live, kept}
			if tc.retainedFirst {
				page = []rpc.StoredRoute{kept, live}
			}
			f.retain(f.kept, endedReloadFirst)
			f.serve(page)
			for i := range page {
				if page[i].SourceOwner == f.live.peer.sourceOwner {
					live = page[i] // With the message ID serve gave it.
				}
			}
			lookups := f.elect(&live, f.live.peer, f.kept.peer, f.other.peer)
			f.end(f.kept)

			_, withdrawn, err := f.reload(f.context())
			require.NoError(t, err)
			require.Empty(t, withdrawn)
			lowEventually(t, func() bool { return len(lookups.all()) != 0 }, "the retained offer asks for an election")
			lowEventually(t, func() bool {
				table := &f.dst.adjOut
				table.mu.Lock()
				defer table.mu.Unlock()
				return len(table.owed) == 0
			}, "the election is over")
			require.Same(t, f.live.peer, f.holder(), "the election keeps the live route")
		})
	}
}
