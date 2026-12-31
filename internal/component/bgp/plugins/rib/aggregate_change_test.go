// Design: docs/architecture/plugin/rib-storage-design.md -- what an aggregate does when routes, peers and the configuration change
// Related: aggregate.go -- parseAggregateConfig, recomputeAggregateRule, withdrawAggregateRoute, removeLeftAggregates
// Related: aggregate_marks.go -- beginAggregatePurge
// Related: aggregate_peers.go -- aggregateAnnounceCommandFor, aggregateOwedTo
// Related: aggregate_standing.go -- setAggregateStanding, learnedHeldBackLocked
//
// VALIDATES: a purge that leaves a contributor sends no withdrawal, peers hear a
// withdrawal while the discard still stands, the MED goes to internal peers
// alone, and the learned route of the aggregate's prefix is held back while the
// discard stands.
// PREVENTS: a contributing AS being offered the aggregate's prefix as a learned
// route, and traffic following a less specific route during a withdrawal.

package rib

import (
	"context"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/rib/store"
	"github.com/ze-software/ze/internal/test/sim"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Fails when parseAggregateConfig does not compare the masked prefixes: both
// entries then parse, and each recomputation replaces the other's aggregate.
func TestAggregateConfigWithOnePrefixTwiceIsRefused(t *testing.T) {
	bgp := aggTestConfig()
	bgp["aggregate"] = map[string]any{
		"10.0.0.0/8": map[string]any{"prefix": "10.0.0.0/8"},
		"10.1.0.0/8": map[string]any{"prefix": "10.1.0.0/8"},
	}
	_, err := parseAggregateConfig(bgp)
	require.ErrorContains(t, err, "bgp aggregate 10.0.0.0/8 and bgp aggregate 10.1.0.0/8 are both the prefix 10.0.0.0/8")
	require.ErrorContains(t, err, "delete bgp aggregate 10.1.0.0/8")
}

// A recomputation that waited while a reload removed the rule.
// Fails when recomputeAggregateRule goes on without a configured rule.
func TestAggregateRecomputationReadsTheConfigurationInForce(t *testing.T) {
	r, loc, _, log := newAggregatePeerTestRIB(t)
	configured := r.aggregateCfg.Swap(nil)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	log.reset()

	r.recomputeAggregateRule(aggTestPrefix)
	_, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.False(t, found, "a removed rule installed its aggregate")
	require.Empty(t, log.verbs())

	r.aggregateCfg.Store(configured)
	r.recomputeAggregateRule(aggTestPrefix)
	_, found = loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.True(t, found, "the rule in force formed nothing, so the case above proves nothing")
}

// The clear removes the routes of a session that stays up.
// Fails when clearPeerRouteMetadataLocked drops what the session stated: the
// peer then looks like one that takes routes from this RIB.
func TestAggregateIsNotSentAfterAClearToAPeerThatTakesNoRoutes(t *testing.T) {
	for name, up := range map[string]aggReceiverState{
		"rib from disable":         {ribFromDisable: true},
		"an attached observer":     {reason: rpc.ReasonAttached},
		"a peer that takes routes": {},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, _, log := newAggregatePeerTestRIB(t)
			peer := netip.MustParseAddr("192.0.2.20")
			up.owner, up.session, up.addr, up.state = 20, 1, peer, rpc.SessionStateUp
			up.structured(t, r)
			routes, err := storage.NewAddressPeerRIB(peer)
			require.NoError(t, err)
			r.peerMu.Lock()
			r.bgpPeers[20] = routes
			r.peerMu.Unlock()

			r.inboundEmpty(peer.String())
			log.reset()
			contribute(t, r, aggTestContributor, aggTestPeerAS)

			var want []string
			if name == "a peer that takes routes" {
				want = []string{"add"}
			}
			require.Equal(t, want, log.verbs()[peer.String()])
		})
	}
}

// aggLossWays are the ways one peer can lose every contributor it sent.
var aggLossWays = map[string]func(*testing.T, *RIBManager, []netip.Prefix){
	// Fails when settlePeerTransition opens no aggregate purge.
	"the peer goes down": func(_ *testing.T, r *RIBManager, _ []netip.Prefix) {
		aggState(r, 1, aggTestPeer, aggTestPeerAS, 1, rpc.SessionStateDown)
	},
	// Fails when retainPhysicalSourceCommand opens no aggregate purge.
	"graceful restart retains another family": func(t *testing.T, r *RIBManager, prefixes []netip.Prefix) {
		// The command removes the routes of one connection, which a received route names.
		reference := storage.NewSourceReference(1, 1, nil)
		defer reference.Release()
		for _, prefix := range prefixes {
			r.bgpPeers[1].ModifyFamilyEntry(family.IPv4Unicast, aggWireNLRIs([]netip.Prefix{prefix}), func(entry *storage.RouteEntry) {
				entry.SourceReceipt = 1
				entry.SetSourceReference(reference)
			})
		}
		grSourceCommandRun(t, r, "retain-routes", 1, 1, "on-down", "families", "ipv6/unicast")
	},
	// Fails when handleReceivedStructured hands its elections no pass.
	"one UPDATE withdraws them": func(t *testing.T, r *RIBManager, prefixes []netip.Prefix) {
		ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
		require.NoError(t, err)
		withdrawn := aggWireNLRIs(prefixes)
		body := append([]byte{0, byte(len(withdrawn))}, withdrawn...)
		body = append(body, 0, 0)
		wu := wireu.NewWireUpdate(body, ctxID)
		wu.SetSourceOwner(1)
		r.handleReceivedStructured(&rpc.StructuredEvent{
			EventType: rpc.EventKindUpdate, PeerAddress: aggTestPeer.String(), PeerOwner: 1, ConnectionID: 1,
			PeerAS: rpc.RemoteASOf(aggTestPeerAS), LocalAS: aggTestLocalAS,
			RawMessage: &types.RawMessage{Type: msgtype.TypeUPDATE, SourceOwner: 1, RawBytes: body, WireUpdate: wu},
		})
	},
	// Fails when reconcileReceived hands its elections no pass.
	"one JSON UPDATE withdraws them": func(_ *testing.T, r *RIBManager, prefixes []netip.Prefix) {
		withdrawn := aggWireNLRIs(prefixes)
		r.peerMu.RLock()
		routes := r.bgpPeers[1]
		r.peerMu.RUnlock()
		for _, prefix := range prefixes {
			routes.Remove(family.IPv4Unicast, aggWireNLRIs([]netip.Prefix{prefix}))
		}
		r.reconcileReceived(&Event{RawWithdrawnBytes: map[family.Family][]byte{family.IPv4Unicast: withdrawn}})
	},
}

func aggWireNLRIs(prefixes []netip.Prefix) []byte {
	var out []byte
	var buf [24]byte
	for _, prefix := range prefixes {
		out = append(out, store.PrefixToNLRIInto(prefix, buf[:])...)
	}
	return out
}

// A peer loses four contributors at once, and another peer still sends one of
// them. The elections run in an order the test does not choose, so each of the
// four is the surviving one in turn: whatever comes first, three of the four
// cases elect a prefix with no route left before the surviving one.
func TestAggregateSurvivesWhileAnotherPeerStillContributes(t *testing.T) {
	prefixes := []netip.Prefix{
		netip.MustParsePrefix("10.1.0.0/16"), netip.MustParsePrefix("10.2.0.0/16"),
		netip.MustParsePrefix("10.3.0.0/16"), netip.MustParsePrefix("10.4.0.0/16"),
	}
	for way, lose := range aggLossWays {
		for _, surviving := range prefixes {
			t.Run(way+"/"+surviving.Addr().String(), func(t *testing.T) {
				r, loc, _, log := newAggregatePeerTestRIB(t)
				for _, prefix := range prefixes {
					contribute(t, r, prefix, aggTestPeerAS)
				}
				// contribute replaces what the session stated, so the session comes after it.
				aggState(r, 1, aggTestPeer, aggTestPeerAS, 1, rpc.SessionStateUp)
				insertSelectedRoute(t, r, 2, netip.MustParseAddr("192.0.2.2"), 65011, family.IPv4Unicast, surviving,
					aggTestRoute([]uint32{65011, 65012}, 10))
				require.Contains(t, log.verbs()[aggObserverAddr.String()], "add")
				log.reset()

				lose(t, r, prefixes)

				for _, prefix := range prefixes {
					_, found := loc.Best(family.IPv4Unicast, prefix)
					require.Equal(t, prefix == surviving, found, "%s", prefix)
				}
				require.NotContains(t, log.verbs()[aggObserverAddr.String()], "del", "the aggregate was withdrawn although a contributor remained")
				aggregate, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
				require.True(t, found)
				require.True(t, aggregate.LocalAggregate)
			})
		}
	}
}

// Fails when publishAggregateRoute or withdrawAggregateRoute does not tell the
// dispatcher (setAggregateStanding).
func TestAggregateHoldsTheLearnedRouteBackOnlyWhileItStands(t *testing.T) {
	r, _, _, _ := newAggregatePeerTestRIB(t)
	ctx := selectedDispatchContext(t)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		return selectedDispatchAnswer(in, rpc.SelectedWritten), nil
	}, nil, nil)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	r.selectedDispatch = d
	heldBack := func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.learnedHeldBackLocked(originScope{peer: aggObserverAddr, owner: aggObserverOwner},
			advertiseKey{family: family.IPv4Unicast, prefix: aggTestPrefix})
	}
	insertSelectedRoute(t, r, 3, aggTestPeer, aggTestPeerAS, family.IPv4Unicast, aggTestContributor, aggTestRoute([]uint32{aggTestPeerAS}, 10))
	require.True(t, heldBack())
	withdrawSelectedRoute(t, r, 3, family.IPv4Unicast, aggTestContributor)
	require.False(t, heldBack())
}

// The peers are slow: each withdrawal takes longer than the whole budget.
// Fails when withdrawAggregateRoute ignores aggregateWithdrawBudget.
func TestSlowPeersCannotKeepTheDiscard(t *testing.T) {
	r, loc, _, log := newAggregatePeerTestRIB(t)
	clk := sim.NewFakeClock(time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC))
	r.deferClk = clk
	aggState(r, 20, netip.MustParseAddr("192.0.2.20"), 65050, 1, rpc.SessionStateUp)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	var standing []bool
	log.refuse = func(input rpc.UpdateRouteInput) error {
		if strings.Contains(input.Command, " del ") {
			_, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
			standing = append(standing, found)
			clk.Add(aggregateWithdrawBudget)
		}
		return nil
	}
	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)
	require.Equal(t, []bool{true, false}, standing, "whether the discard stood as each peer was told")
}

// Fails when withdrawAggregateRoute removes the discard before it tells the peers.
func TestAggregateIsWithdrawnFromPeersBeforeItsDiscardGoes(t *testing.T) {
	r, loc, _, log := newAggregatePeerTestRIB(t)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	log.reset()
	asked := false
	log.refuse = func(input rpc.UpdateRouteInput) error {
		if strings.Contains(input.Command, " del ") {
			asked = true
			_, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
			require.True(t, found, "the discard went while a peer still held the aggregate")
		}
		return nil
	}

	withdrawSelectedRoute(t, r, 1, family.IPv4Unicast, aggTestContributor)
	require.True(t, asked, "no peer was sent the withdrawal")
	_, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.False(t, found)
}

// Fails when SetLocRIB does not call removeLeftAggregates, and when that removes
// the learned route of the prefix as well.
func TestDiscardLeftByAnEarlierRIBIsRemovedAtStart(t *testing.T) {
	loc := locrib.NewRIB()
	loc.Insert(family.IPv4Unicast, aggTestPrefix, aggregateDiscardPath(aggTestPeer, 10))
	learned := locrib.Path{Source: bgpProtocolID, Instance: bgpLocRIBInstance, NextHop: aggTestPeer, IsBGP: true}
	loc.Insert(family.IPv4Unicast, aggTestPrefix, learned)

	r := newTestRIBManager(t)
	r.SetLocRIB(loc)
	t.Cleanup(func() { r.SetLocRIB(nil) })

	best, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.True(t, found, "the learned route went with the discard")
	require.False(t, best.LocalAggregate, "the discard of an earlier bgp-rib still stands")
}

// A planned restart puts the discard of the last run back as a stale route before
// bgp-rib starts, and the kernel still holds it.
// Fails when removeLeftAggregates does not look at Path.Stale.
func TestRetainedDiscardOutlivesTheStartOfTheRIB(t *testing.T) {
	loc := locrib.NewRIB()
	loc.InsertStale(family.IPv4Unicast, aggTestPrefix, aggregateDiscardPath(aggTestPeer, 10))

	r := newTestRIBManager(t)
	r.SetLocRIB(loc)
	t.Cleanup(func() { r.SetLocRIB(nil) })

	best, found := loc.Best(family.IPv4Unicast, aggTestPrefix)
	require.True(t, found, "the retained discard went when bgp-rib started")
	require.True(t, best.Stale)
	require.Equal(t, 1, loc.RemoveStaleFamily(family.IPv4Unicast, bgpProtocolID, bgpLocRIBInstanceAggregate),
		"the end of route selection must still find it")
}

// RFC 4271 Section 5.1.4: "The MULTI_EXIT_DISC attribute received from a
// neighboring AS MUST NOT be propagated to other neighboring ASes."
// Fails when aggregateAnnounceCommandFor does not drop the MED for an external
// peer, on the change (settleAggregatePeers) or on the replay to a new session.
func TestAggregateMEDIsSentToInternalPeersAlone(t *testing.T) {
	external, internal := netip.MustParseAddr("192.0.2.20"), netip.MustParseAddr("192.0.2.21")
	comeUp := func(r *RIBManager) {
		aggState(r, 20, external, 65050, 1, rpc.SessionStateUp)
		aggState(r, 21, internal, aggTestLocalAS, 1, rpc.SessionStateUp)
	}
	for name, play := range map[string]func(*testing.T, *RIBManager){
		"change": func(t *testing.T, r *RIBManager) {
			comeUp(r)
			contribute(t, r, aggTestContributor, aggTestPeerAS)
		},
		"replay": func(t *testing.T, r *RIBManager) {
			contribute(t, r, aggTestContributor, aggTestPeerAS)
			comeUp(r)
		},
	} {
		t.Run(name, func(t *testing.T) {
			r, _, _, log := newAggregatePeerTestRIB(t)
			play(t, r)
			commands := map[string]string{}
			for _, send := range log.sends {
				commands[send.PeerSelector] = send.Command
			}
			require.Contains(t, commands[internal.String()], " med 10 ")
			require.Contains(t, commands[external.String()], " nlri add "+aggTestPrefix.String())
			require.NotContains(t, commands[external.String()], " med ")
		})
	}
}

// Fails when aggregateOwedTo does not ask takesAggregates. The peer is in no
// contributing AS, so nothing else keeps the aggregate from it.
func TestAggregateIsNotOwedToAPeerThatTakesNoRoutes(t *testing.T) {
	r, _, _, _ := newAggregatePeerTestRIB(t)
	contribute(t, r, aggTestContributor, aggTestPeerAS)
	for owner, up := range map[uint64]aggReceiverState{
		20: {ribFromDisable: true},
		21: {reason: rpc.ReasonAttached},
	} {
		up.owner, up.session, up.state = owner, 1, rpc.SessionStateUp
		up.addr = netip.AddrFrom4([4]byte{192, 0, 2, byte(owner)})
		up.structured(t, r)
		owed, _, holds := r.aggregateOwedTo(aggTestPrefix, owner)
		require.Nil(t, owed, "peer %s", up.addr)
		require.False(t, holds, "peer %s", up.addr)
	}
}

// heldBackDispatch is a dispatcher whose learned route 198.18.<last>.0/24 is
// published. sent drains what each peer was told about it, in order.
func heldBackDispatch(t *testing.T, ctx context.Context, last byte, refuse uint64) (d *selectedDispatch, key advertiseKey, sent func() map[string][]rpc.SelectedRouteKind) {
	t.Helper()
	writes := make(chan rpc.SelectRoutesInput, 32)
	d, err := newSelectedDispatch(ctx, func(_ context.Context, in rpc.SelectRoutesInput) (*rpc.SelectRoutesOutput, error) {
		writes <- in
		output := selectedDispatchAnswer(in, rpc.SelectedWritten)
		for i := range in.Routes {
			if refuse != 0 && in.Routes[i].OriginReceipt == refuse {
				output.Results[i].Outcome, output.Results[i].Refusal = rpc.SelectedRefused, rpc.SelectedRefusalSize
			}
		}
		return output, nil
	}, nil, nil)
	require.NoError(t, err)
	d.ownAggregate = func(producer rpc.OriginProducer, _ advertiseKey) bool { return producer.Name == pluginName }
	t.Cleanup(func() { require.NoError(t, d.stop(ctx)) })
	learned := selectedDispatchRoute(last, 850)
	require.NoError(t, d.publish(&learned))
	return d, learned.key, func() map[string][]rpc.SelectedRouteKind {
		t.Helper()
		require.NoError(t, d.barrier(ctx))
		out := map[string][]rpc.SelectedRouteKind{}
		for {
			select {
			case in := <-writes:
				for i := range in.Routes {
					out[in.Destination] = append(out[in.Destination], in.Routes[i].Kind)
				}
			default:
				return out
			}
		}
	}
}

// Fails when learnedHeldBackLocked answers false, when setAggregateStanding does
// not offer the change to the peers, and when a new session is not asked.
func TestStandingAggregateHoldsBackTheLearnedRoute(t *testing.T) {
	ctx := selectedDispatchContext(t)
	d, key, sent := heldBackDispatch(t, ctx, 243, 0)
	early, late := netip.MustParseAddr("192.0.2.243"), netip.MustParseAddr("192.0.2.244")
	require.NoError(t, d.destinationOwnerUp(early, 353, 453))
	received, absent := []rpc.SelectedRouteKind{rpc.SelectedRouteReceived}, []rpc.SelectedRouteKind{rpc.SelectedRouteAbsent}
	require.Equal(t, received, sent()[early.String()])

	d.setAggregateStanding(key, true)
	require.Equal(t, absent, sent()[early.String()], "the peer keeps a route this router discards for")

	require.NoError(t, d.destinationOwnerUp(late, 354, 454))
	require.NotContains(t, sent()[late.String()], rpc.SelectedRouteReceived, "a new session was sent the learned route")

	d.setAggregateStanding(key, false)
	returned := sent()
	require.Equal(t, received, returned[early.String()], "the learned route did not come back")
	require.Equal(t, received, returned[late.String()], "the learned route did not come back")
}

// Fails when noteAggregateUnsentLocked is not called, or when the record does
// not outlive the refused admission: the peer then has neither route.
func TestPeerThatCannotTakeTheAggregateKeepsTheLearnedRoute(t *testing.T) {
	ctx := selectedDispatchContext(t)
	d, key, sent := heldBackDispatch(t, ctx, 245, 921)
	peer := netip.MustParseAddr("192.0.2.245")
	require.NoError(t, d.destinationOwnerUp(peer, 355, 455))
	sent()

	aggregate := originIntakeFixture(peer, 355, 921, 245)
	aggregate.Producer.Name = pluginName
	_, err := d.originIntake(ctx, aggregate)
	require.Error(t, err)
	d.setAggregateStanding(key, true)

	kinds := sent()[peer.String()]
	require.NotEmpty(t, kinds)
	require.Equal(t, rpc.SelectedRouteReceived, kinds[len(kinds)-1], "the peer was left with neither route")
}
