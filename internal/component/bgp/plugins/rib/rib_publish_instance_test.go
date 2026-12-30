// Design: docs/architecture/plugin/rib-storage-design.md -- a best-path change names the instance it was elected in.
// Related: rib_bestchange.go -- publishBestChanges, the one producer of these events
package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgpredist "github.com/ze-software/ze/internal/component/bgp/redistribute"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	publishInstanceName         = "blue"
	publishInstanceTable uint32 = 1021
)

// publishedChanges records what the two readers of a best-path change are told:
// the best-change batches, and the entries handed to redistribution.
type publishedChanges struct {
	batches []*ribevents.BestChangeBatch
	routes  []redistevents.RouteChangeEntry
}

// publishFromNamedInstance makes r the manager of a named instance beside a
// default one that is the active manager, as in the running plugin. It answers
// the plugin, which finds r by its instance name, and a record of what is
// published from here on. The event bus of the test MUST be set first.
func publishFromNamedInstance(t *testing.T, r *RIBManager) (*ribPlugin, *publishedChanges) {
	t.Helper()
	r.networkInstance = publishInstanceName
	r.tableID = publishInstanceTable
	defaultManager := newRIBManager(nil)
	previous := activeManager.Load()
	activeManager.Store(defaultManager)
	t.Cleanup(func() { activeManager.Store(previous) })

	rp := newRIBPlugin(t.Context(), nil, false)
	rp.ribs[""] = defaultManager
	rp.ribs[publishInstanceName] = r

	published := &publishedChanges{}
	bus := getEventBus()
	ribevents.BestChange.Subscribe(bus, func(batch *ribevents.BestChangeBatch) {
		published.batches = append(published.batches, batch)
	})
	// The redistribution batch is pooled, so its entries are copied out here.
	bgpredist.RouteChange.Subscribe(bus, func(batch *redistevents.RouteChangeBatch) {
		published.routes = append(published.routes, batch.Entries...)
	})
	return rp, published
}

// requireNamed asserts that prefix was published with action to both readers,
// and that everything published names the instance and its table.
func (p *publishedChanges) requireNamed(t *testing.T, prefix netip.Prefix, action routeaction.Action) {
	t.Helper()
	found := false
	for _, batch := range p.batches {
		require.Equal(t, publishInstanceName, batch.NetworkInstance, "best-change instance")
		require.Equal(t, publishInstanceTable, batch.Table, "best-change table")
		for i := range batch.Changes {
			if batch.Changes[i].Prefix != prefix {
				continue
			}
			if batch.Changes[i].Action == action {
				found = true
			}
		}
	}
	require.True(t, found, "%s is published as %s", prefix, action)

	redistributed := false
	for i := range p.routes {
		require.Equal(t, publishInstanceTable, p.routes[i].Table, "redistribution table")
		if p.routes[i].Prefix == prefix {
			redistributed = true
		}
	}
	require.True(t, redistributed, "%s reaches redistribution", prefix)
}

func (p *publishedChanges) reset() {
	p.batches, p.routes = nil, nil
}

// TestSourcePolicyChangeNamesItsInstance denies a source of a named instance and
// then takes the denial back.
//
// VALIDATES: the withdrawal of the apply and the announcement of the abort name
// the instance of the source and its table.
// PREVENTS: an import policy reload in a VRF that redistribution reads as the
// withdrawal of a prefix of the default instance.
// MUTATION: reelectSourcePolicy publishes through activeManager.Load().
func TestSourcePolicyChangeNamesItsInstance(t *testing.T) {
	restoreEventBus(t)
	f := newSourcePolicyFixture(t)
	rp, published := publishFromNamedInstance(t, f.r)
	only := netip.MustParsePrefix("10.2.0.0/24") // The alternative does not announce it.
	run := func(operation rpc.SourcePolicyOperation, next uint64) {
		t.Helper()
		input := sourcePolicyRequest(t, operation, "tx1", f.source, 5, next)
		input.Source.NetworkInstance = publishInstanceName
		require.NoError(t, rp.handleSourcePolicy(t.Context(), input))
	}

	run(rpc.SourcePolicyPrepare, 0)
	run(rpc.SourcePolicyApply, 6)
	published.requireNamed(t, only, ribevents.BestChangeWithdraw)

	published.reset()
	run(rpc.SourcePolicyAbort, 7)
	published.requireNamed(t, only, ribevents.BestChangeAdd)
}

// TestRefreshSweepNamesItsInstance ends an enhanced route refresh in a named
// instance without the route that its neighbor announced before.
//
// VALIDATES: the withdrawal that the EoRR causes names the instance and its table.
// PREVENTS: a refresh in a VRF that withdraws a prefix of the default instance.
// MUTATION: handleEoRRForPeer publishes through activeManager.Load().
func TestRefreshSweepNamesItsInstance(t *testing.T) {
	restoreEventBus(t)
	r := newTestRIBManagerWithBus(newTestEventBus())
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.0.2.1"))
	address := netip.MustParseAddr("192.0.2.244")
	purgeTestPeer(r, 1, 11, address, 65001)
	t.Cleanup(r.bgpPeers[1].Release)
	wire := ipv4Prefix(24, 10, 0, 0)
	r.bgpPeers[1].Insert(family.IPv4Unicast, makeAttrBytes([4]byte{192, 0, 2, 1}), wire)
	_, changed := r.checkBestPathChange(family.IPv4Unicast, wire, false, nil)
	require.True(t, changed, "control: the route is selected")
	rp, published := publishFromNamedInstance(t, r)

	for _, subtype := range []byte{1, 2} { // BoRR, then EoRR.
		rp.dispatchStructured(&rpc.StructuredEvent{
			EventType: rpc.EventKindRefresh, NetworkInstance: publishInstanceName,
			PeerAddress: address.String(), PeerOwner: 1,
			RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeROUTEREFRESH, RawBytes: []byte{0, 1, subtype, 1}},
		})
	}

	published.requireNamed(t, netip.MustParsePrefix("10.0.0.0/24"), ribevents.BestChangeWithdraw)
}

// TestAggregateNamesItsInstance forms an aggregate in a named instance and takes
// its only contributor away.
//
// VALIDATES: the announcement and the withdrawal of an aggregate name the
// instance that formed it and its table.
// PREVENTS: the aggregate of a VRF redistributed from the default table.
// MUTATION: publishAggregateRoute, or removeDiscard in withdrawAggregateRoute,
// publishes through activeManager.Load().
func TestAggregateNamesItsInstance(t *testing.T) {
	neighbor := netip.MustParseAddr("192.0.2.1")
	r, _, _ := newAggregateTestRIB(t, nil, neighbor)
	aggregate := netip.MustParsePrefix("203.0.113.0/24")
	contributor := netip.MustParsePrefix("203.0.113.0/25")
	installAggregateTestConfig(t, r, map[string]any{
		"router-id": "198.51.100.1",
		"session":   map[string]any{"asn": map[string]any{"local": "65000"}},
		"aggregate": map[string]any{aggregate.String(): map[string]any{"prefix": aggregate.String()}},
	})
	_, published := publishFromNamedInstance(t, r)

	insertSelectedRoute(t, r, 1, neighbor, 65010, family.IPv4Unicast, contributor, aggContributorSpec{
		origin: attribute.OriginIGP, asPath: []uint32{65010}, nextHop: neighbor,
	})
	published.requireNamed(t, aggregate, ribevents.BestChangeAdd)

	published.reset()
	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, contributor)
	published.requireNamed(t, aggregate, ribevents.BestChangeWithdraw)
}

// TestStaleCommandsNameTheirInstance makes the best path of a named instance the
// least preferred one, so another neighbor's path replaces it.
//
// VALIDATES: the replacement that mark-stale or attach-community causes names the
// instance of the command and its table.
// PREVENTS: a long-lived graceful restart in a VRF that replaces a route of the
// default instance.
// MUTATION: reelectAdvertiseStale, or attachCommunityCommand, publishes through
// activeManager.Load().
func TestStaleCommandsNameTheirInstance(t *testing.T) {
	const ipv4 = "ipv4/unicast"
	lost := netip.MustParseAddr("192.0.2.1")
	for _, tc := range []struct {
		name, command string
		args          []string
		marked        bool // The routes are in their Restart Time already.
	}{
		{name: "mark-stale", command: "request bgp rib mark-stale", args: []string{lost.String(), "0", "2", ipv4}},
		{name: "attach-community", command: "request bgp rib attach-community", args: []string{lost.String(), ipv4, "ffff0006"}, marked: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			restoreEventBus(t)
			r := newTestRIBManagerWithBus(newTestEventBus())
			electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
			wire := ipv4Prefix(24, 10, 0, 0)
			purgeTestPeer(r, 1, 11, lost, 65001)
			purgeTestPeer(r, 2, 12, netip.MustParseAddr("192.0.2.2"), 65001)
			r.bgpPeers[1].Insert(family.IPv4Unicast,
				concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref200), wire)
			r.bgpPeers[2].Insert(family.IPv4Unicast,
				concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100), wire)
			t.Cleanup(r.bgpPeers[1].Release)
			t.Cleanup(r.bgpPeers[2].Release)
			_, changed := r.checkBestPathChange(family.IPv4Unicast, wire, false, nil)
			require.True(t, changed, "control: a route is selected")
			rp, published := publishFromNamedInstance(t, r)
			run := func(command string, args []string) {
				t.Helper()
				status, _, err := rp.handleExecuteCommand(sdk.CommandInstance{Name: publishInstanceName}, "", command, args, "*", nil)
				require.NoError(t, err)
				require.Equal(t, statusDone, status)
			}
			if tc.marked {
				run("request bgp rib mark-stale", []string{lost.String(), "0"})
				published.reset()
			}

			run(tc.command, tc.args)

			published.requireNamed(t, netip.MustParsePrefix("10.0.0.0/24"), ribevents.BestChangeUpdate)
		})
	}
}
