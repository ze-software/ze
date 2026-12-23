// Design: docs/architecture/plugin/rib-storage-design.md -- aggregates across an attach, a peer removal, a refused configuration and a process boundary
// Related: aggregate.go -- refuseUnformableAggregate, noteAggregateReason, recomputeAllAggregates
// Related: aggregate_peers.go -- replayAggregatesToPeer, forgetAggregateHolder
// Related: rib.go -- settlePeerTransition, attachedDestination
//
// VALIDATES: a peer that was up before the RIB attached is sent the aggregates;
// a removed peer holds none; a configuration that can never form its aggregate
// is refused; a reason is logged once; a forked aggregate is selected over the
// route BGP learned for the same prefix.
// PREVENTS: a peer left without the aggregate until its session restarts, a
// holder list that grows with every removed peer, an aggregate suppressed for
// ever with one log line per election, and an engine that forwards for a prefix
// this router discards for.

package rib

import (
	"context"
	"encoding/json"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// Both event rails hand their transition to settlePeerTransition.
// Fails when settlePeerTransition launches no replay for an attached peer: the
// first case is then sent nothing.
func TestAggregateIsSentToAPeerThatWasUpBeforeTheRIBAttached(t *testing.T) {
	peer := netip.MustParseAddr("192.0.2.20")
	for name, tc := range map[string]struct {
		asn        uint32
		transition peerTransition
		want       []string
	}{
		"an ordinary destination": {65050, peerTransition{isUp: true, ordinaryDestination: true}, []string{"add"}},
		"a contributing AS":       {65020, peerTransition{isUp: true, ordinaryDestination: true}, nil},
		"an attached observer":    {65050, peerTransition{isUp: true}, nil},
		"rib from disable":        {65050, peerTransition{isUp: true, ordinaryDestination: true, ribFromDisable: true}, nil},
		"a peer already known up": {65050, peerTransition{isUp: true, wasUp: true, ordinaryDestination: true}, nil},
		"a peer that is down":     {65050, peerTransition{ordinaryDestination: true}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, _, log := newAggregatePeerTestRIB(t)
			contribute(t, r, aggTestContributor, aggTestPeerAS, 65020)
			r.peerMu.Lock()
			r.peerUp[20] = tc.transition.isUp
			r.peerMeta[20] = &peerMetadata{Address: peer, PeerASN: tc.asn, LocalASN: aggTestLocalAS}
			r.peerMu.Unlock()
			log.reset()

			tc.transition.owner, tc.transition.addr, tc.transition.reason = 20, peer, rpc.ReasonAttached
			r.settlePeerTransition(tc.transition, peerTransitionEffects{})
			require.Equal(t, tc.want, log.verbs()[peer.String()])
		})
	}
}

// Fails when settlePeerTransition does not forget the holder: no contributor
// changes after the removal, so nothing else drops it.
func TestAggregateForgetsARemovedPeer(t *testing.T) {
	r, _, _, log := newAggregatePeerTestRIB(t)
	peer := netip.MustParseAddr("192.0.2.20")
	aggState(r, 20, peer, 65050, 1, rpc.SessionStateUp)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	require.Contains(t, r.aggregateHolders[aggTestPrefix], uint64(20))
	log.reset()

	r.handleStructuredState(&rpc.StructuredEvent{
		EventType: rpc.EventKindState, State: rpc.SessionStateDown, PeerAddress: peer.String(), PeerOwner: 20,
		ConnectionID: 1, DestinationSession: 1, Reason: rpc.ReasonPeerRemoved,
	})
	require.NotContains(t, r.aggregateHolders[aggTestPrefix], uint64(20))
	require.Contains(t, r.aggregateHolders[aggTestPrefix], aggObserverOwner, "a peer that stays lost its record")
	require.Empty(t, log.verbs(), "a removed peer was sent a command")
}

// Fails when parseAggregateConfig does not call refuseUnformableAggregate: the
// first three configurations then parse.
func TestAggregateConfigThatCanNeverFormIsRefused(t *testing.T) {
	localAS := map[string]any{"asn": map[string]any{"local": "65000"}}
	for name, tc := range map[string]struct {
		bgp   map[string]any
		entry map[string]any
		want  []string
	}{
		"no origin AS": {
			map[string]any{"router-id": "198.51.100.1"}, map[string]any{"aggregator": "false"},
			[]string{aggTestPrefix.String(), "session asn local", "brief-origin-as"},
		},
		"an AGGREGATOR with no local AS": {
			map[string]any{"router-id": "198.51.100.1"}, map[string]any{"brief-origin-as": "65010"},
			[]string{aggTestPrefix.String(), "session asn local", "aggregator false"},
		},
		"an AGGREGATOR with no router-id": {
			map[string]any{"session": localAS}, map[string]any{},
			[]string{aggTestPrefix.String(), "router-id", "aggregator false"},
		},
		"no AGGREGATOR and no router-id": {
			map[string]any{"session": localAS}, map[string]any{"aggregator": "false"}, nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.entry["prefix"] = aggTestPrefix.String()
			tc.bgp["aggregate"] = map[string]any{aggTestPrefix.String(): tc.entry}
			raw, err := json.Marshal(map[string]any{"bgp": tc.bgp})
			require.NoError(t, err)
			_, _, err = parseRIBConfig([]sdk.ConfigSection{{Root: "bgp", Data: string(raw)}})
			if tc.want == nil {
				require.NoError(t, err)
				return
			}
			for _, text := range tc.want {
				require.ErrorContains(t, err, text)
			}
		})
	}
}

// Fails when recomputeAggregateRule logs on every recomputation, when a reason
// that is gone stays recorded, or when a removed rule leaves its reason behind.
func TestAggregateLogsAReasonOnce(t *testing.T) {
	logs := captureRIBLogs(t)
	r, _, _ := newAggregateTestRIB(t, nil, aggTestPeer)
	installAggregateTestConfig(t, r, aggTestConfig())
	withMED := func(prefix netip.Prefix, med uint32) {
		insertSelectedRoute(t, r, 1, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, prefix,
			aggTestRoute([]uint32{aggTestPeerAS}, med))
	}
	warned := func() int { return logs.count(t, "WARN", codeDoctorBGPAggregateSuppressed) }

	withMED(aggTestContributor, 10)
	require.Zero(t, warned())
	withMED(aggTestSecond, 20)
	withMED(aggTestSecond, 30)
	withMED(aggTestSecond, 40)
	require.Equal(t, 1, warned(), "one reason was logged for each election")

	withMED(aggTestSecond, 10)
	require.Empty(t, r.aggregateReasons, "the aggregate stands and keeps a reason")
	withMED(aggTestSecond, 20)
	require.Equal(t, 2, warned(), "the reason came back and was not logged")

	without := aggTestConfig()
	delete(without, "aggregate")
	installAggregateTestConfig(t, r, without)
	require.Empty(t, r.aggregateReasons, "a removed aggregate keeps its reason")
}

// newForkedAggregateRIB runs a forked bgp-rib against an engine that holds loc,
// where a default route covers every next hop. routingChanged does what the poll
// of the engine's revision does in production.
func newForkedAggregateRIB(t *testing.T) (r *RIBManager, loc *locrib.RIB, routingChanged func()) {
	t.Helper()
	clientSide, engineSide := net.Pipe()
	client := sdk.NewWithConn("bgp-rib", clientSide)
	engine := rpc.NewMuxConn(rpc.NewConn(engineSide, engineSide))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	loc = locrib.NewRIB()
	insertIGPRoute(loc, aggTestDefault)
	served := make(chan struct{})
	go func() { defer close(served); aggForkedEngine(ctx, engine, loc) }()
	t.Cleanup(func() { cancel(); _ = client.Close(); _ = engine.Close(); <-served })

	r = newRIBManager(client)
	r.setupRemoteRIB(ctx)
	r.localAddrsFn = func() []netip.Addr { return nil }
	r.updateHook = func(string, map[string]any) {}
	installAggregateTestConfig(t, r, aggTestConfig())
	return r, loc, func() {
		r.forkRIB.mu.Lock()
		clear(r.forkRIB.costs)
		clear(r.forkRIB.prospective)
		r.forkRIB.mu.Unlock()
		r.reselectAIGPRoutes()
	}
}

// Fails when Sink.InsertForward leaves LocalAggregate out of the route-install
// entry: the engine then ranks the learned external route first and forwards.
func TestForkedAggregateIsSelectedOverTheLearnedRoute(t *testing.T) {
	r, loc, routingChanged := newForkedAggregateRIB(t)
	contributeVia(t, r, aggTestPrefix, aggTestPeer)
	contributeVia(t, r, aggTestContributor, aggTestPeer)
	routingChanged()

	group, found := loc.Lookup(family.IPv4Unicast, aggTestPrefix)
	require.True(t, found)
	require.Len(t, group.Paths, 2, "the learned route and the aggregate do not compete")
	best, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.True(t, found)
	require.Equal(t, bgpLocRIBInstanceAggregate, best.Instance, "the engine forwards for the aggregate's prefix")
}

// Fails when prospectiveDistance leaves LocalAggregate out of its question: the
// engine then answers that the learned route keeps the next hop reachable, and
// the discard that is installed on that answer takes it away.
func TestForkedAggregateAsksWhatItsDiscardReplaces(t *testing.T) {
	r, loc, routingChanged := newForkedAggregateRIB(t)
	contributeVia(t, r, aggTestPrefix, aggTestPeer)
	contributeVia(t, r, aggTestContributor, aggTestInside)

	for range 3 {
		routingChanged()
		requireSelected(t, loc, aggTestContributor, true, "the route lost its next hop to the discard")
		best, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
		require.True(t, found)
		require.Equal(t, bgpLocRIBInstance, best.Instance, "the discard strands its only contributor")
	}
}
