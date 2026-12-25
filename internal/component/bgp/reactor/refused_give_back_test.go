// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// Related: configured_origin_test.go -- sendConfiguredDefault, heldDefaultKind
// Related: configured_refused_test.go -- configuredRefusedPeer, sendDirectRoute
// Related: origin_refused_owner_test.go -- newRefusedParticipants
// Related: origin_refused_rails_test.go -- the hand-back to the RIB on the command rail

package reactor

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// defaultOriginatePeer is an established peer that holds the default route of
// `default-originate`, whose next hop is 10.0.0.1.
func defaultOriginatePeer(t *testing.T) (*Peer, *recordingConn) {
	t.Helper()
	peer, conn := configuredRefusedPeer(t)
	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.runInitialSyncNow()
	require.Equal(t, originSlotDefault, heldDefaultKind(t, peer), "setup: default-originate is sent")
	return peer, conn
}

func requireNextHop(t *testing.T, body []byte, want string) {
	t.Helper()
	require.Empty(t, updatePrefixes(t, body, true), "no withdrawal")
	hop, found := bodyPathAttr(t, body, 3)
	require.True(t, found)
	require.Equal(t, netip.MustParseAddr(want).AsSlice(), hop)
}

// refuseUnderReceipt hands the forward worker a version of route that does not
// fit, which names the receipt of the route the slot of item holds.
func refuseUnderReceipt(t *testing.T, peer *Peer, item nlri.NLRI, route []byte) {
	t.Helper()
	_, receipt := peer.heldSlot(peer.session, family.IPv4Unicast, item)
	require.NotZero(t, receipt, "setup: the peer holds the route")
	large := append(append([]byte{}, forwardDeliveryTestAttrs...), communitiesAttr(refusedAtBuild)...)
	fwdBatchHandler(fwdKey{peerAddr: peer.Settings().PeerKey()}, []fwdItem{{
		peer: peer, session: peer.session, originated: true, authority: adjOutExpected, expectedMessage: receipt,
		updates: []*message.Update{{PathAttributes: large, NLRI: route}},
	}})
}

// TestStaticDefaultGivesDefaultOriginateBack configures a static default route
// over the one of `default-originate` on a running session, then takes it back.
//
// VALIDATES: when the static default is removed or cannot be sent in a new
// version, the default route of `default-originate` is sent in its place, and the
// peer is without one only when Ze cannot send that one either, or when the writer
// had to withdraw the static one first.
// PREVENTS: a peer with `default-originate` left without a default route.
// Break: drop the two giveDefaultBackFor calls in deliverStaticRouteDelta.
func TestStaticDefaultGivesDefaultOriginateBack(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wanted    []StaticRoute
		withdrawn bool // The writer withdraws the static route before the delta sees the refusal.
	}{
		{name: "removed"},
		{name: "refused", wanted: []StaticRoute{staticRouteAt("0.0.0.0/0", "2001:db8::9")}},
		{name: "next hop is the peer", wanted: []StaticRoute{staticRouteAt("0.0.0.0/0", "10.0.0.2")}, withdrawn: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, conn := defaultOriginatePeer(t)
			peer.deliverStaticRouteDelta([]StaticRoute{staticRouteAt("0.0.0.0/0", staticDefaultGateway)})
			require.Equal(t, originSlotStatic, heldDefaultKind(t, peer), "setup: the static default displaces it")
			conn.reset()

			peer.deliverStaticRouteDelta(tc.wanted)
			bodies := updateBodies(t, conn.written())
			if tc.withdrawn {
				require.Len(t, bodies, 2)
				requireBareWithdrawal(t, []byte{0}, bodies[0])
				bodies = bodies[1:]
			}
			require.Len(t, bodies, 1)
			requireNextHop(t, bodies[0], "10.0.0.1")
			require.Equal(t, originSlotDefault, heldDefaultKind(t, peer))
		})
	}
	t.Run("default-originate cannot be sent", func(t *testing.T) {
		peer, conn := defaultOriginatePeer(t)
		peer.deliverStaticRouteDelta([]StaticRoute{staticRouteAt("0.0.0.0/0", staticDefaultGateway)})
		conn.reset()
		peer.settings.LocalAddress = netip.MustParseAddr("2001:db8::1") // No next hop for IPv4.
		peer.deliverStaticRouteDelta(nil)
		bodies := updateBodies(t, conn.written())
		require.Len(t, bodies, 1)
		requireBareWithdrawal(t, []byte{0}, bodies[0])
		require.Zero(t, refusedHeldRoutes(peer))
	})
}

// TestRemovedStaticDefaultSparesACommand removes a static default route whose
// slot a command took.
//
// VALIDATES: nothing is written, and the route of the command stays.
// PREVENTS: a reload withdrawing a route that the operator still announces.
// Break: answer held.configured() at the end of fwdItem.sparesSlotOf.
func TestRemovedStaticDefaultSparesACommand(t *testing.T) {
	peer, conn := defaultOriginatePeer(t)
	peer.deliverStaticRouteDelta([]StaticRoute{staticRouteAt("0.0.0.0/0", staticDefaultGateway)})
	sendDirectRoute(t, peer, []byte{0})
	require.Equal(t, originSlotOperator, heldDefaultKind(t, peer), "setup: the command takes the slot")
	conn.reset()

	peer.deliverStaticRouteDelta(nil)
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, originSlotOperator, heldDefaultKind(t, peer))
}

// TestIdenticalDefaultRoutesShareASlot configures a static default route that is
// byte for byte the one of `default-originate`, then removes it.
//
// VALIDATES: the second one writes nothing and stands behind the slot, so the
// removal of the first writes nothing either.
// PREVENTS: the removal of one origin taking down a route the other announces.
// Break: drop the recordOrigin call for a duplicate in adjOutWrite.allow.
func TestIdenticalDefaultRoutesShareASlot(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("0.0.0.0/0", "10.0.0.1")}
	peer.runInitialSyncNow()
	require.Len(t, wirePrefixes(t, conn.written(), false), 1, "setup: the two routes are one on the wire")
	require.Equal(t, originSlotDefault, heldDefaultKind(t, peer))
	conn.reset()

	peer.deliverStaticRouteDelta(nil)
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, originSlotDefault, heldDefaultKind(t, peer))
}

// TestRestoreConfiguredNeedsTheRouteOnTheWire asks for the configured route of a
// prefix that a command holds.
//
// VALIDATES: `default-originate` gives its route back. When the configured route
// cannot be sent, the prefix stays in the withdrawal.
// PREVENTS: the peer keeping the route that the withdrawal names, because the
// configuration has one that never left.
// Break: leave the asked routes out of the answer of restoreConfigured, or drop
// originatesDefault from it.
func TestRestoreConfiguredNeedsTheRouteOnTheWire(t *testing.T) {
	t.Run("default-originate", func(t *testing.T) {
		peer, conn := defaultOriginatePeer(t)
		sendDirectRoute(t, peer, []byte{0})
		conn.reset()
		require.Empty(t, peer.restoreConfigured([]nlri.NLRI{ipv4PrefixNLRI(t, "0.0.0.0/0", 0, false)}))
		bodies := updateBodies(t, conn.written())
		require.Len(t, bodies, 1)
		requireNextHop(t, bodies[0], "10.0.0.1")
	})
	t.Run("default-originate withheld by its filter", func(t *testing.T) {
		peer, conn := defaultOriginatePeer(t)
		sendDirectRoute(t, peer, []byte{0})
		conn.reset()
		peer.settings.DefaultOriginateFilter = map[string]string{"ipv4/unicast": "invalid"}
		require.Len(t, peer.restoreConfigured([]nlri.NLRI{ipv4PrefixNLRI(t, "0.0.0.0/0", 0, false)}), 1)
		require.Empty(t, updateBodies(t, conn.written()))
	})
	t.Run("static route without a usable next hop", func(t *testing.T) {
		peer, conn := configuredRefusedPeer(t)
		peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.83.0.0/24", "2001:db8::9")}
		peer.runInitialSyncNow()
		sendDirectRoute(t, peer, []byte{24, 10, 83, 0})
		conn.reset()
		require.Len(t, peer.restoreConfigured([]nlri.NLRI{ipv4PrefixNLRI(t, "10.83.0.0/24", 0, false)}), 1)
		require.Empty(t, updateBodies(t, conn.written()))
	})
}

// TestRefusedNamedCommitGivesTheConfiguredRouteBack commits a route over a
// configured one, then a version of it that does not fit, while the readvertise
// worker runs.
//
// VALIDATES: the version the peer holds is withdrawn at once, and the worker then
// sends the configured route again.
// PREVENTS: a refused commit leaving a configured prefix unannounced.
// Break: drop the giveBackWake arm of readvertiseWorker, or givesBack from the
// commit's withdrawal in refusalWithdrawalOwner.
func TestRefusedNamedCommitGivesTheConfiguredRouteBack(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.84.0.0/24", staticDefaultGateway)}
	peer.runInitialSyncNow()
	route, item := []byte{24, 10, 84, 0}, ipv4PrefixNLRI(t, "10.84.0.0/24", 0, false)
	commit := &commitUpdateSender{peer: peer}
	require.NoError(t, commit.SendUpdate(&message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: route}))
	kind, _ := peer.heldSlot(peer.session, family.IPv4Unicast, item)
	require.Equal(t, originSlotOther, kind, "setup: the commit displaces the configured route")
	conn.reset()

	large := append(append([]byte{}, forwardDeliveryTestAttrs...), communitiesAttr(refusedAtBuild)...)
	require.Error(t, commit.SendUpdate(&message.Update{PathAttributes: large, NLRI: route}))
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, route, bodies[0])

	ctx, stop := context.WithCancel(t.Context())
	peer.wg.Add(1)
	go peer.readvertiseWorker(ctx)
	require.Eventually(t, func() bool {
		kind, _ := peer.heldSlot(peer.session, family.IPv4Unicast, item)
		return kind == originSlotStatic
	}, 5*time.Second, time.Millisecond)
	stop()
	peer.wg.Wait()
	bodies = updateBodies(t, conn.written())
	require.Len(t, bodies, 2)
	requireNextHop(t, bodies[1], staticDefaultGateway)
}

// TestForwardWorkerRefusalGivesTheRouteBack refuses, on the forward worker, a
// version of a participant's route that had displaced another origin's.
//
// VALIDATES: the version the peer holds is withdrawn, and what it had displaced is
// sent again: another participant's route, or else the configured one. A slot that
// was taken again in between is left alone.
// PREVENTS: a prefix with a standing route staying withdrawn after a replay.
// Break: drop givesBack from the adjOutExpected case of refusalWithdrawalOwner, or
// skip the giveBackParticipant call in giveBackDisplaced, for "participant".
func TestForwardWorkerRefusalGivesTheRouteBack(t *testing.T) {
	route := []byte{24, 198, 18, 7}
	for _, tc := range []struct {
		name    string
		hold    func(*testing.T, *refusedParticipants)
		nextHop byte
	}{
		{"participant", func(t *testing.T, f *refusedParticipants) {
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		}, 20},
		{"configured", func(t *testing.T, f *refusedParticipants) { f.sendConfigured(t) }, 252},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			tc.hold(t, f)
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			f.bodiesBefore = len(updateBodies(t, f.conn.written()))

			refuseUnderReceipt(t, f.peer, ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false), route)
			require.Len(t, f.written(t), 1)
			requireBareWithdrawal(t, route, f.written(t)[0])
			require.Len(t, f.peer.adjOut.giveBackWake, 1, "the worker is told")

			f.peer.giveBackDisplaced(t.Context())
			require.Len(t, f.written(t), 2)
			requireAnnouncedNextHop(t, f.written(t)[1], tc.nextHop)

			f.peer.giveBackDisplaced(t.Context())
			require.Len(t, f.written(t), 2, "a slot is given back once")
		})
	}
	t.Run("taken again", func(t *testing.T) {
		f := newRefusedParticipants(t)
		f.sendConfigured(t)
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		refuseUnderReceipt(t, f.peer, ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false), route)
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		require.Len(t, f.written(t), 1)
		f.peer.giveBackDisplaced(t.Context())
		require.Len(t, f.written(t), 1, "the newer route stays")
	})
}

// TestQueuedRefusalGivesTheRouteBack queues the withdrawal of a refused version
// behind the forwards of its peer, and lets the forward worker write it.
//
// VALIDATES: the worker withdraws the version the peer holds, and the configured
// route it had displaced is then sent again.
// PREVENTS: a refusal that had to wait its turn giving nothing back.
// Break: drop givesBack in queueRefusedBatch, or in queueBehindForwards.
func TestQueuedRefusalGivesTheRouteBack(t *testing.T) {
	f := newRefusedParticipants(t)
	f.sendConfigured(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	item := ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false)
	_, receipt := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, item)
	pool := newFwdPool(fwdBatchHandler, fwdPoolConfig{chanSize: 8, idleTimeout: time.Second})
	t.Cleanup(pool.Stop)
	f.api.r.fwdPool = pool

	batch := bgptypes.NLRIBatch{Family: family.IPv4Unicast, SentOwnerMessage: receipt}
	target := announceTarget{peer: f.peer, session: f.peer.session}
	require.NoError(t, f.api.queueRefusedBatch(t.Context(), target, &batch, []nlri.NLRI{item}))
	require.Eventually(t, func() bool { return len(f.written(t)) == 1 }, 5*time.Second, time.Millisecond)
	requireBareWithdrawal(t, []byte{24, 198, 18, 7}, f.written(t)[0])

	f.peer.giveBackDisplaced(t.Context())
	require.Len(t, f.written(t), 2)
	requireAnnouncedNextHop(t, f.written(t)[1], 252)
}

// TestGiveBackNamesTheRoute reads withdrawn NLRIs in the peer's wire form.
//
// VALIDATES: RFC 7911 Section 3 puts the Path Identifier before the prefix. A
// nonzero one stays part of the name, and 0 is left off, because a route that was
// given none leaves under it. RFC 8277 Section 2.4 puts a Compatibility field where
// the label was, which then reads as one whole label.
// PREVENTS: a displaced route that is not found under the name it was given.
// Break: keep Path Identifier 0, or drop oweAnnouncementFraming.
func TestGiveBackNamesTheRoute(t *testing.T) {
	labeled := family.Family{AFI: family.AFIIPv4, SAFI: 4}
	plain := giveBackNLRI(family.IPv4Unicast, []byte{0, 0, 0, 0, 24, 198, 18, 7}, true)
	require.False(t, nlri.HasPathID(plain))
	require.Equal(t, []byte{24, 198, 18, 7}, originNativeBytes(plain))
	path := giveBackNLRI(family.IPv4Unicast, []byte{0, 0, 0, 7, 24, 198, 18, 7}, true)
	require.True(t, nlri.HasPathID(path))
	require.Equal(t, uint32(7), path.PathID())
	stack := giveBackNLRI(labeled, []byte{48, 0x80, 0, 0, 198, 18, 7}, false)
	require.Equal(t, []byte{48, 0x80, 0, 1, 198, 18, 7}, originNativeBytes(stack))
	require.Nil(t, giveBackNLRI(family.IPv4Unicast, []byte{0, 0}, true))
}

// TestRefreshGivesBackForARecordedRoute refreshes a participant's recorded route
// whose next hop became the peer's own address, over a configured one.
//
// VALIDATES: the configured route is sent in its place with no withdrawal, and the
// record stays for a later session.
// PREVENTS: a route refresh taking down a prefix the configuration announces.
// Break: call withdrawRefusedRoutes in place of settleWithheldRoutes in
// sendDirectOriginEntries.
func TestRefreshGivesBackForARecordedRoute(t *testing.T) {
	f := newRefusedParticipants(t)
	f.sendConfigured(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))

	entries := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	require.Len(t, entries, 1)
	build := *entries[0].build
	build.nextHop = bgptypes.NewNextHopExplicit(f.peer.settings.Address)
	entries[0].build = &build
	sent, refused, err := f.peer.sendDirectOriginEntries(t.Context(), f.peer.session, f.peer.negotiated.Load(), entries, true, bgptypes.ReplayRefresh)
	require.ErrorIs(t, err, errNextHopPeerOwn)
	require.Zero(t, sent)
	require.Equal(t, 1, refused)
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 252)
	require.Len(t, f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast), 1)
}

// TestRefreshNamesTheParticipantInTheSlot refreshes a participant's recorded
// route while the configured one holds its slot, then removes the configured one.
//
// VALIDATES: the refresh writes under the receipt of the configured route, and the
// slot then names the participant, so the removal writes nothing.
// PREVENTS: a reload withdrawing the route a participant still announces, because
// the slot named the origin it had before the refresh.
// Break: let recordOrigin keep the slot's origin for each write that names a
// receipt and is not configured, or drop slotOrigin in sendDirectOriginEntries.
func TestRefreshNamesTheParticipantInTheSlot(t *testing.T) {
	f := newRefusedParticipants(t)
	item := ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	f.sendConfigured(t)
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, item)
	require.Equal(t, originSlotStatic, kind, "setup: the configured route takes the slot")
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))

	entries := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	_, _, err := f.peer.sendDirectOriginEntries(t.Context(), f.peer.session, f.peer.negotiated.Load(), entries, true, bgptypes.ReplayRefresh)
	require.NoError(t, err)
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 10)
	kind, _ = f.peer.heldSlot(f.peer.session, family.IPv4Unicast, item)
	require.Equal(t, originSlotParticipant, kind)

	f.peer.deliverStaticRouteDelta(nil)
	require.Len(t, f.written(t), 1, "the participant's route stays")
}

// TestWithheldDefaultIsNotCountedAsSent sends the default route of
// `default-originate` with the peer's own address as next hop.
//
// VALIDATES: RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL
// NOT be advertised to a peer using an address of that peer as NEXT_HOP." The held
// route is withdrawn, a refresh reports the refusal, and `ze doctor` names it.
// PREVENTS: a refresh that reports a route the peer never got.
// Break: drop either ownNextHop check in peer_initial_sync.go.
func TestWithheldDefaultIsNotCountedAsSent(t *testing.T) {
	peer, conn := defaultOriginatePeer(t)
	conn.reset()
	peer.settings.LocalAddress = peer.settings.Address
	sent, refused, err := peer.refreshDefaultOriginateRoutesForFamily(t.Context(), peer.session, peer.negotiated.Load(), family.IPv4Unicast, nil)
	require.ErrorIs(t, err, errNextHopPeerOwn)
	require.Zero(t, sent)
	require.Equal(t, 1, refused)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, []byte{0}, bodies[0])

	peer.sendDefaultOriginateRoutes(peer.session, peer.negotiated.Load())
	rows := bgpRuntimeFindings(&doctorSnapshot{peers: []peerDoctorSnapshot{peer.doctorSnapshot()}})
	require.True(t, slices.ContainsFunc(rows, func(row diagnostic.Diagnostic) bool {
		return strings.Contains(row.Message, errNextHopPeerOwn.Error())
	}), "the finding names the refusal: %v", rows)
}

// TestDefaultOriginateFilterRefusesDuringAReconcile runs a reconcile after the
// `default-originate` filter began to refuse the route, through the filter call.
//
// VALIDATES: the default route that `default-originate` sent is withdrawn, and a
// static default route in the slot stays.
// PREVENTS: a condition that no longer holds leaving its default route with the
// peer, or taking down the operator's own.
// Break: drop the denial withdrawal of sendDefaultOriginateRoutesWithMode, or
// slotOrigin from its owner.
func TestDefaultOriginateFilterRefusesDuringAReconcile(t *testing.T) {
	for _, static := range []bool{false, true} {
		peer, conn := configuredRefusedPeer(t)
		peer.runInitialSyncNow()
		peer.sendCtxID = defaultRouteTestWire(t).SourceCtxID()
		peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
		peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
		peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
		peer.settings.DefaultOriginateFilter = map[string]string{"ipv4/unicast": "test:guard"}
		transport := &guardTransport{action: rpc.FilterAccept}
		transport.reads = map[string][]string{"guard": {"prefix"}}
		peer.reactor = &Reactor{api: liveFilterServer(t), filterTransportSeam: transport}
		peer.sendDefaultOriginateRoutes(peer.session, peer.negotiated.Load())
		require.Equal(t, originSlotDefault, heldDefaultKind(t, peer), "setup: the filter lets the route go")
		if static {
			sendConfiguredDefault(t, peer, originSlotStatic)
		}
		conn.reset()
		calls := transport.calls

		transport.action = rpc.FilterReject
		peer.reconcileConfiguredRoutes(t.Context(), peer.session)
		require.Greater(t, transport.calls, calls, "the filter is asked")
		bodies := updateBodies(t, conn.written())
		if static {
			require.Empty(t, bodies, "the static route stays")
			require.Equal(t, originSlotStatic, heldDefaultKind(t, peer))
			continue
		}
		require.Len(t, bodies, 1)
		requireBareWithdrawal(t, []byte{0}, bodies[0])
	}
}

// TestWithheldStaticRouteIsWithdrawnOnEachRail changes the next hop of a held
// static route to the peer's own address.
//
// VALIDATES: a reconcile, a condition flip and a refresh each withdraw the version
// the peer holds, once.
// PREVENTS: a configured route that Ze must not send keeping its older version
// with the peer.
// Break: withdraw nothing in refuseOwnNextHop.
func TestWithheldStaticRouteIsWithdrawnOnEachRail(t *testing.T) {
	for name, run := range map[string]func(*testing.T, *Peer){
		"reconcile": func(t *testing.T, peer *Peer) { peer.reconcileConfiguredRoutes(t.Context(), peer.session) },
		"flip": func(t *testing.T, peer *Peer) {
			peer.readvertiseStaticRoutesForFamily(t.Context(), peer.session, family.IPv4Unicast)
		},
		"refresh": func(t *testing.T, peer *Peer) {
			sent, refused, err := peer.refreshStaticRoutesForFamily(t.Context(), peer.session, family.IPv4Unicast, nil)
			require.ErrorIs(t, err, errNextHopPeerOwn)
			require.Zero(t, sent)
			require.Equal(t, 1, refused)
		},
	} {
		t.Run(name, func(t *testing.T) {
			peer, conn := configuredRefusedPeer(t)
			peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.85.0.0/24", staticDefaultGateway)}
			peer.runInitialSyncNow()
			require.Equal(t, 1, refusedHeldRoutes(peer), "setup: the route is sent")
			conn.reset()

			peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.85.0.0/24", peer.settings.Address.String())}
			run(t, peer)
			bodies := updateBodies(t, conn.written())
			require.Len(t, bodies, 1)
			requireBareWithdrawal(t, []byte{24, 10, 85, 0}, bodies[0])
			require.Zero(t, refusedHeldRoutes(peer))
		})
	}
}

// displacedRIBRoute is what newDisplacedRIBRoute builds. asked counts the requests
// for a prefix that the RIB was sent.
type displacedRIBRoute struct {
	*selectedOriginFixture
	asked *atomic.Int32
}

// newDisplacedRIBRoute is a peer to which an operator's command sent a route over
// the one the RIB selected. The RIB answers a request for the prefix with its
// route when replaces is true, and with nothing otherwise.
func newDisplacedRIBRoute(t *testing.T, replaces bool) displacedRIBRoute {
	t.Helper()
	asked := new(atomic.Int32)
	f := newSelectedOriginFixture(t, false)
	const ribProcess = "test-give-back-rib"
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	declarations := testOrdinaryRIBDecls()
	require.NoError(t, registry.Register(registry.Registration{
		Name:          ribProcess,
		Sends:         testAllBGPSendDecls(),
		Receives:      testAllBGPReceiveDecls(),
		Dissemination: declarations,
		RunEngine: func(conn net.Conn) int {
			p := sdk.NewWithConn(ribProcess, conn)
			p.OnExecuteCommand(func(_, _ string, _ []string, _ string, _ []sdk.PipeOperation) (string, any, error) {
				asked.Add(1)
				if replaces {
					route, _ := f.issue(t, selectedOriginBuildInput(), 10)
					answer, err := f.send(t, context.Background(), route)
					if err != nil {
						return rpc.StatusError, nil, err
					}
					if answer.Results[0].Outcome != rpc.SelectedWritten {
						return rpc.StatusError, nil, errors.New("the RIB's route was not written")
					}
				}
				return rpc.StatusDone, map[string]any{"settled": true}, nil
			})
			if err := p.Run(context.Background(), &sdk.Registration{
				Sends:         testAllBGPSendDecls(),
				Receives:      testAllBGPReceiveDecls(),
				Dissemination: declarations,
				Commands:      []sdk.CommandDecl{{Name: ribevents.RefreshSelectedCommand}},
			}); err != nil {
				return 1
			}
			return 0
		},
		CLIHandler: func([]string) int { return 0 },
	}))

	f.peer.settings.Bus = testBusSelectedDest(ribProcess)
	server := policyFinalPluginServer(t, f.api.r, ribProcess)
	f.api.r.api = server
	server.UpdateDeliveryGraph("bgp", []pluginserver.DeliveryPeer{
		testDeliveryPeer("192.0.2.79", "", testBusSourceLease(ribProcess)),
		testDeliveryPeer(f.peer.addrString, "", f.peer.settings.Bus),
	})
	life, stop := context.WithCancel(t.Context())
	t.Cleanup(stop)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default(ribProcess)), life.Done(), nil)
	require.NoError(t, err)
	owner, err = owner.WithConnection(f.owner.CurrentSelection, life)
	require.NoError(t, err)
	f.owner = owner
	f.producer, err = newProcessOriginProducer(owner)
	require.NoError(t, err)
	f.peer.refreshForwardFacts()

	route, _ := f.issue(t, selectedOriginBuildInput(), 1)
	answer, err := f.send(t, t.Context(), route)
	require.NoError(t, err)
	require.Equal(t, rpc.SelectedWritten, answer.Results[0].Outcome)
	batch := bgptypes.NLRIBatch{
		Family:  family.IPv4Unicast,
		NLRIs:   []nlri.NLRI{ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false)},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.200")),
	}
	var output rpc.UpdateRouteOutput
	require.NoError(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
		[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output))
	require.Zero(t, asked.Load(), "setup: nothing has asked the RIB")
	return displacedRIBRoute{selectedOriginFixture: f, asked: asked}
}

// TestForwardWorkerRefusalAsksTheRIB refuses, on the forward worker, a version of
// a command's route that had displaced the RIB's.
//
// VALIDATES: the version the peer holds is withdrawn, and the RIB is then asked for
// its route, off the write lock. When it has none, nothing more is written.
// PREVENTS: the peer losing a route the RIB still selects.
// Break: leave displaced out of the note in noteGiveBack.
func TestForwardWorkerRefusalAsksTheRIB(t *testing.T) {
	route := []byte{24, 198, 18, 7}
	// The fixture registers its plugins, and restores the registry when its test
	// ends, so each case is a test of its own.
	for _, tt := range []struct {
		name     string
		replaces bool
	}{
		{name: "the RIB has a route", replaces: true},
		{name: "the RIB has none", replaces: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newDisplacedRIBRoute(t, tt.replaces)
			before := len(updateBodies(t, f.conn.written()))
			refuseUnderReceipt(t, f.peer, ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false), route)
			require.Zero(t, f.asked.Load(), "the RIB is not asked under the write lock")
			f.peer.giveBackDisplaced(t.Context())
			require.Equal(t, int32(1), f.asked.Load(), "the RIB is asked for its route once")

			bodies := updateBodies(t, f.conn.written())[before:]
			require.NotEmpty(t, bodies)
			requireBareWithdrawal(t, route, bodies[0])
			if !tt.replaces {
				require.Len(t, bodies, 1)
				require.Zero(t, refusedHeldRoutes(f.peer))
				return
			}
			require.Len(t, bodies, 2)
			requireAnnouncedNextHop(t, bodies[1], 254)
		})
	}
}

// TestWithheldRouteTheRIBDoesNotTakeBackIsWithdrawn settles, as a drain does, a
// refused route that had displaced one the RIB no longer has.
//
// VALIDATES: RFC 4271 Section 9.1.3: "the previously advertised route in that
// Adj-RIB-Out MUST be withdrawn from service by means of an UPDATE message".
// PREVENTS: a prefix that the RIB was asked for and did not take keeping the
// refused origin's older version with the peer.
// Break: drop the append of handBackWithheld's answer in settleWithheldRoutes.
func TestWithheldRouteTheRIBDoesNotTakeBackIsWithdrawn(t *testing.T) {
	f := newDisplacedRIBRoute(t, false)
	before := len(updateBodies(t, f.conn.written()))
	owner := fwdItem{peer: f.peer, session: f.peer.session, originated: true}
	f.peer.settleWithheldRoutes(t.Context(), f.peer.session, family.IPv4Unicast,
		[]nlri.NLRI{ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false)}, &owner, currentMsgID())
	bodies := updateBodies(t, f.conn.written())[before:]
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, []byte{24, 198, 18, 7}, bodies[0])
	require.Zero(t, refusedHeldRoutes(f.peer))
}
