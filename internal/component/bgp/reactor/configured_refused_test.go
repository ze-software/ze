// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// Related: origin_refused_test.go -- the same on the command, queue and worker rails

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/rib"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// configuredRefusedPeer is an established IPv4 unicast peer whose session has a
// local address for next-hop self.
func configuredRefusedPeer(t *testing.T) (*Peer, *recordingConn) {
	t.Helper()
	return configuredRefusedPeerFor(t, family.IPv4Unicast, "10.0.0.1")
}

// configuredRefusedPeerFor is an established peer that negotiated fam alone,
// whose session runs on the address local.
func configuredRefusedPeerFor(t *testing.T, fam family.Family, local string) (*Peer, *recordingConn) {
	t.Helper()
	peer, conn := newInitialSyncPeer(t, true, fam)
	negotiateForwardTestFamilies(peer, fam)
	peer.session.transport.Store(&sessionTransport{local: netip.MustParseAddr(local)})
	return peer, conn
}

// TestRefusedCommitGroupWithdrawsHeldVersion commits three routes, then a second
// version of each, of which the middle group cannot be built or sent.
//
// VALIDATES: the peer receives the two versions that fit and one withdrawal of
// the third route, and the commit's row reports the refusal.
// PREVENTS: a refused group that ends the commit, or that leaves the version it
// replaces with the peer.
func TestRefusedCommitGroupWithdrawsHeldVersion(t *testing.T) {
	route := func(prefix string, nextHop netip.Addr, communities int) *rib.Route {
		return rib.NewRouteWithASPath(ipv4PrefixNLRI(t, prefix, 0, false), nextHop, []attribute.Attribute{bigCommunities(communities)}, nil)
	}
	first, middle, last := netip.MustParseAddr("1.1.1.1"), netip.MustParseAddr("5.5.5.5"), netip.MustParseAddr("10.9.9.9")
	for _, tc := range []struct {
		name    string
		refused *rib.Route
	}{
		{"build", route("10.61.0.0/24", netip.Addr{}, 2)},
		{"send", route("10.61.0.0/24", middle, refusedAtSend)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, api := refusedReplayPeer(t, false)
			sent := captureReplaySentEvents(peer.currentSession())
			commit := func(routes ...*rib.Route) bgptypes.PeerCommitResult {
				result, err := api.SendRoutes(selector.All(), routes, nil, false, plugin.OperatorSender())
				require.NoError(t, err)
				require.Len(t, result.Peers, 1)
				return result.Peers[0]
			}
			require.Empty(t, commit(route("10.60.0.0/24", first, 1), route("10.61.0.0/24", middle, 1), route("10.62.0.0/24", last, 1)).Reasons)
			require.Equal(t, 3, refusedHeldRoutes(peer))
			before := len(*sent)

			second := []*rib.Route{route("10.60.0.0/24", first, 2), tc.refused, route("10.62.0.0/24", last, 2)}
			require.Same(t, tc.refused, rib.GroupByAttributesTwoLevel(second)[1].ByASPath[0].Routes[0], "setup: the refused group is the middle one")
			row := commit(second...)

			require.Contains(t, row.Reasons, bgptypes.CommitReasonAnnounceRefused)
			require.Equal(t, 2, row.RoutesAnnounced)
			var announced, withdrawn []netip.Prefix
			for _, event := range (*sent)[before:] {
				announced = append(announced, updatePrefixes(t, event.body, false)...)
				withdrawn = append(withdrawn, updatePrefixes(t, event.body, true)...)
			}
			require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.60.0.0/24"), netip.MustParsePrefix("10.62.0.0/24")}, announced)
			require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.61.0.0/24")}, withdrawn)
			require.Equal(t, 2, refusedHeldRoutes(peer))
		})
	}
}

// TestRefusedDefaultRouteWithdrawsHeldVersion refuses the default route a peer
// holds, on each rail that sends it again.
//
// VALIDATES: one withdrawal of the default route on the condition-flip, reconcile
// and refresh rails, for a next hop that does not resolve, a route that does not
// build and a message that does not fit, and none for a repeat.
// PREVENTS: a peer that keeps sending traffic to a default Ze no longer offers.
func TestRefusedDefaultRouteWithdrawsHeldVersion(t *testing.T) {
	rails := map[string]func(*testing.T, *Peer, family.Family){
		"flip": func(t *testing.T, peer *Peer, fam family.Family) {
			peer.sendDefaultOriginateRoutesForFamily(t.Context(), peer.session, peer.negotiated.Load(), fam)
		},
		"reconcile": func(t *testing.T, peer *Peer, _ family.Family) {
			peer.reconcileConfiguredRoutes(t.Context(), peer.session)
		},
		"refresh": func(t *testing.T, peer *Peer, fam family.Family) {
			_, refused, err := peer.refreshDefaultOriginateRoutesForFamily(t.Context(), peer.session, peer.negotiated.Load(), fam, nil)
			require.Error(t, err, "the caller is told")
			require.Equal(t, 1, refused)
		},
	}
	const v4, v6 = "10.0.0.1", "2001:db8::1"
	stages := []struct {
		name  string
		fam   family.Family
		local string
		spoil func(*Peer)
	}{
		// An IPv6 next hop for IPv4 needs Extended Next Hop, so it does not
		// resolve. An IPv4 next hop for IPv6 resolves, and the builder refuses it.
		{"next hop", family.IPv4Unicast, v4, func(peer *Peer) { peer.settings.LocalAddress = netip.MustParseAddr(v6) }},
		{"build", family.IPv6Unicast, v6, func(peer *Peer) { peer.settings.LocalAddress = netip.MustParseAddr(v4) }},
		{"send", family.IPv4Unicast, v4, func(peer *Peer) {
			large := make([]byte, 0, 4*refusedAtBuild+64)
			large = append(large, forwardDeliveryTestAttrs...)
			large = append(large, communitiesAttr(refusedAtBuild)...)
			body := makeUpdateBody(nil, large, []byte{0})
			peer.session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) { return false, body, nil }
		}},
	}
	for rail, send := range rails {
		for _, stage := range stages {
			t.Run(rail+"/"+stage.name, func(t *testing.T) {
				peer, conn := configuredRefusedPeerFor(t, stage.fam, stage.local)
				peer.settings.LocalAddress = netip.MustParseAddr(stage.local)
				peer.settings.DefaultOriginate = map[string]bool{stage.fam.String(): true}
				peer.runInitialSyncNow()
				require.Equal(t, 1, refusedHeldRoutes(peer), "setup: the default route is sent")
				conn.reset()

				stage.spoil(peer)
				send(t, peer, stage.fam)
				bodies := updateBodies(t, conn.written())
				require.Len(t, bodies, 1)
				if stage.fam == family.IPv4Unicast {
					requireBareWithdrawal(t, []byte{0}, bodies[0])
				}
				require.Zero(t, refusedHeldRoutes(peer))

				send(t, peer, stage.fam)
				require.Len(t, updateBodies(t, conn.written()), 1, "a default the peer does not hold is not withdrawn")
			})
		}
	}
}

// TestDefaultRouteWithoutLocalAddressUsesTheConnection originates an IPv4 default
// for a peer whose configuration names no local address (`local ip auto`).
//
// VALIDATES: NEXT_HOP is the address the connection runs on, and a session with
// no such address is sent no default route.
// PREVENTS: a default route with NEXT_HOP 0.0.0.0, which is no host address
// (RFC 4271 Section 6.3).
func TestDefaultRouteWithoutLocalAddressUsesTheConnection(t *testing.T) {
	for _, connected := range []bool{true, false} {
		name := "connected"
		if !connected {
			name = "no address"
		}
		t.Run(name, func(t *testing.T) {
			peer, conn := configuredRefusedPeer(t)
			require.False(t, peer.settings.LocalAddress.IsValid(), "setup: no local address is configured")
			peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
			if !connected {
				peer.session.transport.Store(&sessionTransport{})
			}
			peer.runInitialSyncNow()
			if !connected {
				require.Equal(t, eorWire(family.IPv4Unicast), conn.written(), "the End-of-RIB is all this session carries")
				return
			}
			bodies := updateBodies(t, conn.written())
			require.Len(t, bodies, 2, "the default route, then the End-of-RIB")
			require.Equal(t, []netip.Prefix{netip.MustParsePrefix("0.0.0.0/0")}, updatePrefixes(t, bodies[0], false))
			require.Equal(t, netip.MustParseAddr("10.0.0.1"), payloadNextHop(bodies[0]).legacy)
		})
	}
}

// TestRefusedDefaultRouteSparesADirectRoute refuses the configured default while
// a direct command holds the slot.
//
// VALIDATES: nothing is written and the direct route stays.
// PREVENTS: a configuration error taking down a route an operator announced.
func TestRefusedDefaultRouteSparesADirectRoute(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.LocalAddress = netip.MustParseAddr("2001:db8::1")
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.runInitialSyncNow()
	sendDirectRoute(t, peer, []byte{0})
	require.True(t, peer.session.advertised.Load(), "setup: the session has advertised a route")
	conn.reset()

	peer.sendDefaultOriginateRoutesForFamily(t.Context(), peer.session, peer.negotiated.Load(), family.IPv4Unicast)
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, 1, refusedHeldRoutes(peer))
}

// sendDirectRoute writes prefix, in wire form, as an operator's direct command.
func sendDirectRoute(t *testing.T, peer *Peer, prefix []byte) {
	t.Helper()
	owner := fwdItem{peer: peer, session: peer.session, originated: true}
	require.NoError(t, peer.session.sendUpdateCounted(t.Context(),
		&message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: prefix}, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))
	peer.adjOut.mu.Lock()
	defer peer.adjOut.mu.Unlock()
	for _, entry := range peer.adjOut.routes {
		if entry.directHeld {
			return
		}
	}
	t.Fatal("setup: no direct route holds a slot")
}

// TestUnbuiltPluginRouteWithdrawsHeldVersionOnReconcile sends two plugin routes,
// then reconciles after the first stops building.
//
// VALIDATES: the reconcile withdraws that route alone, grouped or not.
// PREVENTS: a policy change that leaves a plugin route Ze can no longer build.
func TestUnbuiltPluginRouteWithdrawsHeldVersionOnReconcile(t *testing.T) {
	for _, tc := range []struct {
		name  string
		group bool
		spoil func(*Peer)
	}{
		{"next hop self", false, func(peer *Peer) { peer.session.transport.Store(&sessionTransport{}) }},
		{"next hop self/grouped", true, func(peer *Peer) { peer.session.transport.Store(&sessionTransport{}) }},
		{"next hop", false, func(peer *Peer) {
			peer.settings.PluginRoutes[0].NextHopSelf = false
			peer.settings.PluginRoutes[0].NextHop = netip.Addr{}
		}},
		{"next hop/grouped", true, func(peer *Peer) {
			peer.settings.PluginRoutes[0].NextHopSelf = false
			peer.settings.PluginRoutes[0].NextHop = netip.Addr{}
		}},
		{"size", false, func(peer *Peer) {
			peer.settings.PluginRoutes[0].RawAttrs = [][]byte{communitiesAttr(refusedAtBuild)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, conn := configuredRefusedPeer(t)
			peer.settings.PluginRoutes = []PluginRoute{
				{Family: "ipv4/unicast", NLRI: []byte{24, 10, 70, 0}, NextHopSelf: true, Group: tc.group},
				{Family: "ipv4/unicast", NLRI: []byte{24, 10, 71, 0}, NextHop: netip.MustParseAddr("10.0.0.9")},
			}
			peer.runInitialSyncNow()
			require.Equal(t, 2, refusedHeldRoutes(peer), "setup: both plugin routes are sent")
			conn.reset()

			tc.spoil(peer)
			peer.reconcileConfiguredRoutes(t.Context(), peer.session)
			require.Equal(t, []netip.Prefix{netip.MustParsePrefix("10.70.0.0/24")}, wirePrefixes(t, conn.written(), true))
			require.Equal(t, 1, refusedHeldRoutes(peer))
		})
	}
}

// TestUnbuiltPluginRouteWritesNothingOnTheFirstSend starts a session whose plugin
// route does not build.
//
// VALIDATES: the first send writes no route and no withdrawal for it.
// PREVENTS: a withdrawal of a route this connection never carried.
func TestUnbuiltPluginRouteWritesNothingOnTheFirstSend(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.PluginRoutes = []PluginRoute{{Family: "ipv4/unicast", NLRI: []byte{24, 10, 70, 0}}}
	peer.runInitialSyncNow()
	require.Equal(t, eorWire(family.IPv4Unicast), conn.written(), "the End-of-RIB is all this session carries")
}

// TestStaticReconcileWithdrawsAndRestoresAfterPolicyBreaksNextHop reconciles a
// configured route under a policy whose next hop does not resolve, or resolves
// and does not build, then under the first policy again.
//
// VALIDATES: the route is withdrawn once although its announcement can no longer
// be built, and announced again when the policy returns.
// PREVENTS: a withdrawal that needs the announcement it stands in for.
func TestStaticReconcileWithdrawsAndRestoresAfterPolicyBreaksNextHop(t *testing.T) {
	for _, tc := range []struct {
		name, local, prefix, gateway string
		fam                          family.Family
	}{
		{"unresolved", "10.0.0.1", "10.80.0.0/24", "2001:db8::9", family.IPv4Unicast},
		{"unbuildable", "2001:db8::1", "2001:db8:80::/48", "10.9.9.9", family.IPv6Unicast},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, conn := configuredRefusedPeerFor(t, tc.fam, tc.local)
			base := peer.settings.ExportPolicy
			peer.settings.ExportPolicy = setExportNextHopSelf(base)
			peer.settings.StaticRoutes = []StaticRoute{{
				Prefix:  netip.MustParsePrefix(tc.prefix),
				NextHop: bgptypes.NewNextHopDefault(netip.MustParseAddr(tc.gateway)),
			}}
			peer.runInitialSyncNow()
			require.Equal(t, 1, refusedHeldRoutes(peer), "setup: the route is sent with next-hop self")
			conn.reset()

			peer.settings.ExportPolicy = setExportNextHopUnchanged(base)
			peer.reconcileConfiguredRoutes(t.Context(), peer.session)
			bodies := updateBodies(t, conn.written())
			require.Len(t, bodies, 1)
			if tc.fam == family.IPv4Unicast {
				requireBareWithdrawal(t, []byte{24, 10, 80, 0}, bodies[0])
			}
			require.Zero(t, refusedHeldRoutes(peer))
			require.Empty(t, peer.staticWire.routes, "the route is not recorded as held")
			conn.reset()

			peer.settings.ExportPolicy = setExportNextHopSelf(base)
			peer.reconcileConfiguredRoutes(t.Context(), peer.session)
			require.Len(t, updateBodies(t, conn.written()), 1)
			require.Equal(t, 1, refusedHeldRoutes(peer))
			require.Len(t, peer.staticWire.routes, 1)
		})
	}
}

// TestStaticWithdrawalNamesTheAnnouncedRoute announces a configured route of each
// family form, then removes it after its next hop stopped resolving.
//
// VALIDATES: the NLRI built for the withdrawal names the route the announcement
// put in the Adj-RIB-Out, for a plain, a labeled and a VPN route, and for a plain
// one under its Path Identifier with ADD-PATH.
// PREVENTS: a withdrawal the peer reads as another route.
func TestStaticWithdrawalNamesTheAnnouncedRoute(t *testing.T) {
	plain := StaticRoute{Prefix: netip.MustParsePrefix("10.81.0.0/20"), NextHop: bgptypes.NewNextHopSelf()}
	labeled, vpn, path := plain, plain, plain
	labeled.Labels = []uint32{100, 200}
	vpn.Labels, vpn.RD, vpn.RDBytes = []uint32{100}, "65000:7", [8]byte{0, 0, 0xfd, 0xe8, 0, 0, 0, 7}
	path.PathID = 7
	for name, route := range map[string]StaticRoute{"plain": plain, "labeled": labeled, "vpn": vpn, "add-path": path} {
		t.Run(name, func(t *testing.T) {
			peer, conn := newInitialSyncPeer(t, true, route.Family())
			negotiateForwardTestFamilies(peer, route.Family())
			if route.PathID != 0 {
				caps := []capability.Capability{capIPv4(), &capability.ASN4{ASN: peer.settings.LocalAS}, capAddPathIPv4Both()}
				neg := capability.Negotiate(caps, caps, capability.PeerIdentity{LocalASN: peer.settings.LocalAS, PeerASN: peer.settings.PeerAS})
				peer.session.negotiated = neg
				peer.negotiated.Store(NewNegotiatedCapabilities(neg))
				peer.setEncodingContexts(neg)
				require.True(t, peer.addPathFor(route.Family()), "setup: ADD-PATH send is negotiated")
			}
			peer.session.transport.Store(&sessionTransport{local: netip.MustParseAddr("10.0.0.1")})
			peer.settings.StaticRoutes = []StaticRoute{route}
			peer.runInitialSyncNow()
			require.Equal(t, 1, refusedHeldRoutes(peer), "setup: the route is sent")
			conn.reset()

			peer.session.transport.Store(&sessionTransport{})
			peer.staticWire.nextHops = nil
			peer.deliverStaticRouteDelta(nil)
			bodies := updateBodies(t, conn.written())
			require.Len(t, bodies, 1)
			if route.PathID != 0 {
				requireBareWithdrawal(t, []byte{0, 0, 0, 7, 20, 10, 81, 0}, bodies[0])
			}
			require.Zero(t, refusedHeldRoutes(peer), "the withdrawal names the slot of the announcement")
		})
	}
}

// TestStaticReadvertiseSparesADirectRoute breaks the next hop of a configured
// route whose slot a direct command took, then runs the condition-flip pass.
//
// VALIDATES: nothing is written and the direct route stays.
// PREVENTS: the pass withdrawing a route it did not send.
func TestStaticReadvertiseSparesADirectRoute(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.StaticRoutes = []StaticRoute{{Prefix: netip.MustParsePrefix("10.82.0.0/24"), NextHop: bgptypes.NewNextHopSelf()}}
	peer.runInitialSyncNow()
	sendDirectRoute(t, peer, []byte{24, 10, 82, 0})
	conn.reset()

	peer.session.transport.Store(&sessionTransport{})
	peer.readvertiseStaticRoutesForFamily(t.Context(), peer.session, family.IPv4Unicast)
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, 1, refusedHeldRoutes(peer))
}

// TestQueuedCommandWithoutNextHopIsWithdrawnInOneMessage queues a command of
// three routes, the same command with a next hop this session cannot carry, and
// a route behind it.
//
// VALIDATES: both drains withdraw the three routes in one message and send the
// route behind them.
// PREVENTS: one message, count and log line for each route of a refused command.
func TestQueuedCommandWithoutNextHopIsWithdrawnInOneMessage(t *testing.T) {
	entry := func(prefix, nextHop string, batch uint64) peerOp {
		return peerOp{
			Type: PeerOpAnnounce, NextHopPolicy: bgptypes.NextHopExplicit, Batch: batch,
			Route: rib.NewRouteWithASPath(ipv4PrefixNLRI(t, prefix, 0, false), netip.MustParseAddr(nextHop), nil, nil),
		}
	}
	prefixes := []string{"10.90.0.0/24", "10.90.1.0/24", "10.90.2.0/24"}
	for _, drain := range []string{"main", "final"} {
		t.Run(drain, func(t *testing.T) {
			peer, conn := configuredRefusedPeer(t)
			peer.settings.GroupUpdates = true
			if drain == "final" {
				peer.runInitialSyncNow()
				conn.reset()
				peer.testInitialSync().sendingInitialRoutes.Store(1)
			}
			peer.mu.Lock()
			for i, nextHop := range []string{"192.0.2.1", "2001:db8::1"} {
				for _, prefix := range prefixes {
					peer.opQueue = append(peer.opQueue, entry(prefix, nextHop, uint64(i+1))) //nolint:gosec // two commands
				}
			}
			peer.opQueue = append(peer.opQueue, entry("10.91.0.0/24", "192.0.2.1", 3))
			peer.mu.Unlock()
			if drain == "final" {
				require.False(t, peer.drainAndCloseQueueGate(peer.testInitialSync(), peer.addrString, message.MaxMsgLen))
			} else {
				peer.runInitialSyncNow()
			}

			var withdrawals [][]netip.Prefix
			for _, body := range updateBodies(t, conn.written()) {
				if withdrawn := updatePrefixes(t, body, true); len(withdrawn) > 0 {
					withdrawals = append(withdrawals, withdrawn)
				}
			}
			require.Len(t, withdrawals, 1, "one message for the whole command")
			require.Len(t, withdrawals[0], len(prefixes))
			require.Contains(t, wirePrefixes(t, conn.written(), false), netip.MustParsePrefix("10.91.0.0/24"))
			require.Equal(t, 1, refusedHeldRoutes(peer))
		})
	}
}
