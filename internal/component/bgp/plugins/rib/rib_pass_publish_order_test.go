// Design: docs/architecture/plugin/rib-storage-design.md -- a pass publishes each route as soon as it is elected
// Related: selection_deferral.go -- reselectDeferredFamily, under test
// Related: source_policy.go -- reelectSourcePolicy, under test
// Related: rib_purge_withdraw_test.go -- the same rule for a purge

package rib

import (
	"encoding/hex"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// withdrawIPv4RouteFrom delivers an UPDATE in which remote withdraws prefix.
func withdrawIPv4RouteFrom(t *testing.T, r *RIBManager, remote netip.Addr, peerOwner, id uint64, prefix netip.Prefix) {
	t.Helper()
	r.handleReceived(&Event{
		Message:      &MessageInfo{Type: rpc.EventKindUpdate, ID: id},
		PeerOwner:    peerOwner,
		Peer:         mustMarshal(t, PeerInfoJSON{Remote: PeerRemoteInfo{Address: remote.String(), AS: 65001}}),
		RawWithdrawn: map[family.Family]string{family.IPv4Unicast: hex.EncodeToString(encodeForkedIPv4Prefix(prefix))},
		FamilyOps: map[family.Family][]FamilyOperation{
			family.IPv4Unicast: {{Action: routeaction.Del, NLRIs: []any{prefix.String()}}},
		},
	})
}

// withdrawalInPass is what withdrawDuringPass saw.
type withdrawalInPass struct {
	first     netip.Prefix // the prefix that the pass elected first
	delivered bool
}

// withdrawDuringPass calls withdraw with the prefix that the next pass elects
// first, while that pass elects its second prefix.
//
// It acts from onLeakChange, which electRoute calls for each changed best after
// it released its locks and before it returns. So the withdrawal runs inside the
// pass, at a fixed point, on the goroutine of the pass: no sleep and no race.
func withdrawDuringPass(r *RIBManager, withdraw func(netip.Prefix)) *withdrawalInPass {
	seen := &withdrawalInPass{}
	r.hasImporters.Store(true)
	r.onLeakChange = func(snap leakSnapshot) {
		defer snap.release()
		if !seen.first.IsValid() {
			seen.first = snap.pfx
			return
		}
		if seen.delivered {
			return
		}
		seen.delivered = true // Set first: the withdrawal elects too, and comes back here.
		withdraw(seen.first)
	}
	return seen
}

// publishedActions returns the actions the bus was sent for each prefix, in order.
func publishedActions(bus *testEventBus) map[netip.Prefix][]routeaction.Action {
	actions := make(map[netip.Prefix][]routeaction.Action)
	for _, batch := range purgedBatches(bus) {
		for i := range batch.Changes {
			prefix := batch.Changes[i].Prefix
			actions[prefix] = append(actions[prefix], batch.Changes[i].Action)
		}
	}
	return actions
}

// TestReleasedFamilyPublishesEachRouteAsItIsElected releases a deferred family of
// two routes, and the neighbor withdraws the first elected one during the pass.
//
// VALIDATES: reselectDeferredFamily publishes the Add of a route before it elects
// the next route, so the Withdraw of an UPDATE that arrives during the pass is the
// last event about that route. The family is announced after its last change.
// PREVENTS: the Add held back until the last election, which then follows the
// Withdraw. Redistribution, BMP and flow export would keep a route BGP lost.
//
// Method: withdrawDuringPass delivers the withdrawal of the first route while the
// pass elects the second one.
//
// MUTATION: reselectDeferredFamily collects its changes, and publishes them after
// the loop.
func TestReleasedFamilyPublishesEachRouteAsItIsElected(t *testing.T) {
	restoreEventBus(t)
	bus := newTestEventBus()
	r := newTestRIBManagerWithBus(bus)
	neighbor := netip.MustParseAddr("192.0.2.1")
	electionFixtureLocRIB(t, r, neighbor)
	clk := sim.NewFakeClock(time.Unix(1_700_000_000, 0))
	require.True(t, r.selectionDefer.arm(clk, time.Minute, []netip.Addr{neighbor}, r.reselectDeferredFamily, func() {}))
	t.Cleanup(r.selectionDefer.stop)
	receiveIPv4Route(t, r, neighbor.String(), 1, 100, "10.1.0.0/24", "180a0100")
	receiveIPv4Route(t, r, neighbor.String(), 1, 101, "10.2.0.0/24", "180a0200")
	require.Empty(t, publishedActions(bus), "control: a deferred family selects nothing")

	seen := withdrawDuringPass(r, func(prefix netip.Prefix) {
		withdrawIPv4RouteFrom(t, r, neighbor, 1, 102, prefix)
	})
	r.selectionDefer.releaseAll()

	require.True(t, seen.delivered, "control: the withdrawal arrived during the pass")
	actions := publishedActions(bus)
	require.Len(t, actions, 2, "both routes are published")
	for prefix, got := range actions {
		want := []routeaction.Action{ribevents.BestChangeAdd}
		if prefix == seen.first {
			want = append(want, ribevents.BestChangeWithdraw)
		}
		assert.Equal(t, want, got, "events about %s", prefix)
	}

	lastChange, announced := -1, -1
	bus.mu.Lock()
	defer bus.mu.Unlock()
	for i := range bus.events {
		switch bus.events[i].EventType {
		case ribevents.EventBestChange:
			lastChange = i
		case ribevents.EventFamilySelectionComplete:
			announced = i
		}
	}
	assert.Greater(t, announced, lastChange, "the family is announced after its last change")
}

// TestSourcePolicyPublishesEachRouteAsItIsElected denies a source of two routes
// that another neighbor announces too. That neighbor withdraws the first elected
// one during the pass.
//
// VALIDATES: reelectSourcePolicy publishes the Update to the other neighbor's
// route before it elects the next route, so the Withdraw of an UPDATE that arrives
// during the pass is the last event about that route.
// PREVENTS: an import policy change after which redistribution, BMP and flow
// export keep a route that BGP lost while the change was applied.
//
// Method: withdrawDuringPass delivers the withdrawal of the first route while the
// pass elects the second one. The pass has no fixed order, so the test asks which
// route came first.
//
// MUTATION: reelectSourcePolicy collects the changes of a family, and publishes
// them after the loop over its routes.
func TestSourcePolicyPublishesEachRouteAsItIsElected(t *testing.T) {
	restoreEventBus(t)
	f := newSourcePolicyFixture(t)
	r := f.r
	receiveIPv4Route(t, r, f.alternative.String(), sourcePolicyAlternativePeerOwner, 103, "10.2.0.0/24", "180a0200")
	require.NoError(t, runSourcePolicy(t, r, rpc.SourcePolicyPrepare, "tx1", f.source, 5, 0))
	f.bus.mu.Lock()
	f.bus.events = nil
	f.bus.mu.Unlock()

	seen := withdrawDuringPass(r, func(prefix netip.Prefix) {
		withdrawIPv4RouteFrom(t, r, f.alternative, sourcePolicyAlternativePeerOwner, 104, prefix)
	})
	require.NoError(t, runSourcePolicy(t, r, rpc.SourcePolicyApply, "tx1", f.source, 5, 6))

	require.True(t, seen.delivered, "control: the withdrawal arrived during the pass")
	actions := publishedActions(f.bus)
	require.Len(t, actions, 2, "both routes are published")
	for prefix, got := range actions {
		want := []routeaction.Action{ribevents.BestChangeUpdate}
		if prefix == seen.first {
			want = append(want, ribevents.BestChangeWithdraw)
		}
		assert.Equal(t, want, got, "events about %s", prefix)
	}
}
