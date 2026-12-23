// Design: docs/architecture/plugin/rib-storage-design.md -- which routes contribute to an aggregate, and the forked install
// Related: aggregate.go -- contributorsBesideDiscard, aggregateDiscardPath, publishAggregateRoute, withdrawAggregateRoute
// Related: rib_remote.go -- insertLocRIBInstance, removeLocRIBInstance
//
// VALIDATES: a more specific route contributes only while its next hop resolves
// with the aggregate's discard in the routing table, in process and forked, and
// a forked bgp-rib installs and removes the discard in the engine.
// PREVENTS: an aggregate whose discard takes the next hop of its own contributor
// and is withdrawn and made again for ever; a forked bgp-rib that announces an
// aggregate and does not discard for it (RFC 9774 Section 6.3).

package rib

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/igpcost"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/routetype"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var (
	aggTestDefault = netip.MustParsePrefix("0.0.0.0/0")
	// aggTestInside is a next hop inside the aggregate that no contributor covers.
	aggTestInside       = netip.MustParseAddr("10.9.9.9")
	aggTestInsidePrefix = netip.MustParsePrefix("10.9.9.0/24")
	aggTestIGP          = redistevents.RegisterProtocol("aggregate-next-hop-test")
)

func insertIGPRoute(loc *locrib.RIB, prefix netip.Prefix) {
	loc.Insert(family.IPv4Unicast, prefix, locrib.Path{
		Source: aggTestIGP, Metric: 10, HasDistanceOverride: true, DistanceOverride: 110,
	})
}

// contributeVia makes aggTestPeer hold a route whose NEXT_HOP is nextHop.
func contributeVia(t *testing.T, r *RIBManager, prefix netip.Prefix, nextHop netip.Addr) {
	t.Helper()
	insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, prefix, aggContributorSpec{
		origin: attribute.OriginIGP, asPath: []uint32{aggTestPeerAS}, nextHop: nextHop, hasMED: true, med: 10,
	})
}

func requireSelected(t *testing.T, loc *locrib.RIB, prefix netip.Prefix, want bool, why string) {
	t.Helper()
	_, found := loc.Best(family.IPv4Unicast, prefix)
	require.Equal(t, want, found, "%s: %s", prefix, why)
}

// Fails when recomputeAggregateRule uses every gathered route: the aggregate is
// then made, its discard covers 10.9.9.9, and the next reselection withdraws the
// contributor and the aggregate with it.
func TestAggregateLeavesOutAContributorItsDiscardWouldStrand(t *testing.T) {
	r, loc, sent := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())
	insertIGPRoute(loc, aggTestDefault)
	contributeVia(t, r, aggTestContributor, aggTestInside)

	for range 3 {
		r.reselectAIGPRoutes()
		requireSelected(t, loc, aggTestContributor, true, "the route lost its next hop to the discard")
		requireSelected(t, loc, aggTestPrefix, false, "the discard strands its only contributor")
	}
	_, changed := sent.lastChangeFor(aggTestPrefix)
	require.False(t, changed, "the aggregate was published")

	// A route for the next hop itself makes the contributor count. Its best path
	// does not change, so only the reselection can bring the aggregate back.
	insertIGPRoute(loc, aggTestInsidePrefix)
	r.reselectAIGPRoutes()
	requireSelected(t, loc, aggTestPrefix, true, "the contributor counts again")
	requireSelected(t, loc, aggTestContributor, true, "its next hop has its own route")

	// Without that route the aggregate goes, and the contributor returns.
	loc.Remove(family.IPv4Unicast, aggTestInsidePrefix, aggTestIGP, 0)
	r.reselectAIGPRoutes()
	for range 3 {
		r.reselectAIGPRoutes()
		requireSelected(t, loc, aggTestPrefix, false, "the discard strands its only contributor")
		requireSelected(t, loc, aggTestContributor, true, "the route did not come back")
	}
}

// Fails when a contributor is judged by its own next hop's covering route alone:
// 10.2.0.1 is covered by the second contributor, whose next hop the discard takes.
func TestAggregateLeavesOutAChainThatEndsInItsDiscard(t *testing.T) {
	r, loc, _ := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())
	insertIGPRoute(loc, aggTestDefault)
	contributeVia(t, r, aggTestSecond, aggTestInside)
	contributeVia(t, r, aggTestContributor, netip.MustParseAddr("10.2.0.1"))

	for range 3 {
		r.reselectAIGPRoutes()
		requireSelected(t, loc, aggTestPrefix, false, "both contributors resolve through the default")
		requireSelected(t, loc, aggTestSecond, true, "the end of the chain was lost")
		requireSelected(t, loc, aggTestContributor, true, "the start of the chain was lost")
	}
}

// Fails when the stranded route contributes: the aggregate's NEXT_HOP would then
// be a local address, because its contributors' next hops differ, and with no
// local address here there would be no aggregate.
func TestAggregateStandsOnAnIndependentContributor(t *testing.T) {
	r, loc, _ := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())
	insertIGPRoute(loc, aggTestDefault)
	contributeVia(t, r, aggTestContributor, aggTestInside)
	contributeVia(t, r, aggTestSecond, aggTestPeer)

	for range 3 {
		r.reselectAIGPRoutes()
		agg, active := r.ActiveAggregate(aggTestPrefix)
		require.True(t, active, "the independent contributor keeps the aggregate")
		require.Equal(t, aggTestPeer, agg.NextHop)
		requireSelected(t, loc, aggTestSecond, true, "the independent contributor was lost")
		// Documented: the discard takes the route for 10.9.9.9 away.
		requireSelected(t, loc, aggTestContributor, false, "its next hop resolves through the discard")
	}
}

// aggForkedEngine answers the RPCs a forked bgp-rib sends from a real Loc-RIB.
func aggForkedEngine(ctx context.Context, engine *rpc.MuxConn, loc *locrib.RIB) {
	pathOf := func(entry *rpc.RouteInstallEntry) (family.Family, netip.Prefix, locrib.Path) {
		return family.Family{AFI: family.AFI(entry.AFI), SAFI: family.SAFI(entry.SAFI)},
			netip.MustParsePrefix(entry.Prefix), locrib.Path{
				Source: bgpProtocolID, Instance: entry.Instance, NextHop: netip.MustParseAddr(entry.NextHop),
				IsBGP: entry.IsBGP, IsEBGP: entry.IsEBGP, Metric: entry.Metric, RouteType: routetype.Type(entry.RouteType),
				LocalAggregate: entry.LocalAggregate,
			}
	}
	for req := range engine.Requests() {
		var result any
		var err error
		switch req.Method {
		case rpc.MethodRouteMetrics:
			var input rpc.RouteMetricsInput
			err = json.Unmarshal(req.Params, &input)
			out := &rpc.RouteMetricsOutput{Revision: loc.Revision()}
			for i, text := range input.Addresses {
				distance := igpcost.Resolve(loc, netip.MustParseAddr(text))
				if len(input.ProspectiveRoutes) > 0 {
					fam, prefix, path := pathOf(&input.ProspectiveRoutes[i])
					distance = igpcost.ResolveProspective(loc, netip.MustParseAddr(text), fam, prefix, path)
				}
				out.Distances = append(out.Distances, rpc.RouteMetric{Cost: distance.Cost, Resolved: distance.Resolved})
			}
			result = out
		case rpc.MethodRouteInstall:
			var input rpc.RouteInstallInput
			err = json.Unmarshal(req.Params, &input)
			for i := range input.Routes {
				fam, prefix, path := pathOf(&input.Routes[i])
				loc.Insert(fam, prefix, path)
			}
			result = &rpc.RouteInstallOutput{Installed: uint32(len(input.Routes))}
		case rpc.MethodRouteRemove:
			var input rpc.RouteRemoveInput
			err = json.Unmarshal(req.Params, &input)
			for _, route := range input.Routes {
				loc.Remove(family.Family{AFI: family.AFI(route.AFI), SAFI: family.SAFI(route.SAFI)},
					netip.MustParsePrefix(route.Prefix), bgpProtocolID, route.Instance)
			}
			result = &rpc.RouteRemoveOutput{Removed: uint32(len(input.Routes))}
		default:
			err = fmt.Errorf("unexpected engine call %s", req.Method)
		}
		if err != nil {
			_ = engine.SendError(ctx, req.ID, err.Error())
			continue
		}
		if engine.SendResult(ctx, req.ID, result) != nil {
			return
		}
	}
}

// Fails when publishAggregateRoute or withdrawAggregateRoute writes to the
// Loc-RIB of this process alone, which a forked bgp-rib does not have, and when
// contributorsBesideDiscard does not ask the engine.
func TestForkedAggregateInstallsItsDiscardInTheEngine(t *testing.T) {
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	loc := locrib.NewRIB()
	insertIGPRoute(loc, aggTestDefault)
	served := make(chan struct{})
	go func() { defer close(served); aggForkedEngine(ctx, engine, loc) }()
	t.Cleanup(func() { cancel(); _ = client.Close(); _ = engine.Close(); <-served })

	r := newRIBManager(client)
	r.setupRemoteRIB(ctx)
	r.localAddrsFn = func() []netip.Addr { return nil }
	r.updateHook = func(string, map[string]any) {}
	installAggregateTestConfig(t, r, aggTestConfig())
	// The poll of the engine's revision clears the cached answers in production.
	routingChanged := func() {
		r.forkRIB.mu.Lock()
		clear(r.forkRIB.costs)
		clear(r.forkRIB.prospective)
		r.forkRIB.mu.Unlock()
		r.reselectAIGPRoutes()
	}

	contributeVia(t, r, aggTestContributor, aggTestInside)
	routingChanged()
	requireSelected(t, loc, aggTestContributor, true, "the engine holds the contributor")
	requireSelected(t, loc, aggTestPrefix, false, "the discard strands its only contributor")

	insertIGPRoute(loc, aggTestInsidePrefix)
	routingChanged()
	path, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.True(t, found, "the engine was not sent the aggregate")
	require.Equal(t, routetype.Blackhole, path.RouteType, "the engine forwards for the aggregate")
	require.Equal(t, bgpLocRIBInstanceAggregate, path.Instance, "the aggregate took the learned route's place")

	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)
	requireSelected(t, loc, aggTestPrefix, false, "the engine still discards for an aggregate that is gone")
}
