// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// Related: configured_refused_test.go -- configuredRefusedPeer, and the refusals of one origin alone
// Related: origin_refused_owner_test.go -- newRefusedParticipants

package reactor

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/family"
)

const staticDefaultGateway = "10.0.0.9"

// sendConfiguredDefault writes a default route as an origin of the given kind.
func sendConfiguredDefault(t *testing.T, peer *Peer, kind originSlotKind) {
	t.Helper()
	owner := fwdItem{peer: peer, session: peer.session, originated: true, configStatic: kind != originSlotPlugin, slotOrigin: kind}
	require.NoError(t, peer.session.sendUpdateCounted(t.Context(),
		&message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: []byte{0}}, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))
	require.Equal(t, kind, heldDefaultKind(t, peer), "setup: the slot names its origin")
}

func heldDefaultKind(t *testing.T, peer *Peer) originSlotKind {
	t.Helper()
	kind, _ := peer.heldSlot(peer.session, family.IPv4Unicast, ipv4PrefixNLRI(t, "0.0.0.0/0", 0, false))
	return kind
}

// TestRefusedDefaultOriginateSparesTheStaticDefault configures a static default
// route beside a `default-originate` whose next hop does not resolve.
//
// VALIDATES: on the first send, a condition flip, a reconcile and a refresh, the
// static default stays with the peer.
// PREVENTS: a refused `default-originate` withdrawing the operator's own default.
// Break: drop slotOrigin from the owner in withdrawRefusedDefault.
func TestRefusedDefaultOriginateSparesTheStaticDefault(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.LocalAddress = netip.MustParseAddr("2001:db8::1") // No next hop for IPv4.
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("0.0.0.0/0", staticDefaultGateway)}
	peer.runInitialSyncNow()
	requireStaticDefault := func(rail string) {
		require.Empty(t, wirePrefixes(t, conn.written(), true), rail)
		require.Equal(t, originSlotStatic, heldDefaultKind(t, peer), rail)
	}
	requireStaticDefault("first send")

	peer.sendDefaultOriginateRoutesForFamily(t.Context(), peer.session, peer.negotiated.Load(), family.IPv4Unicast)
	requireStaticDefault("flip")
	peer.reconcileConfiguredRoutes(t.Context(), peer.session)
	requireStaticDefault("reconcile")
	_, refused, err := peer.refreshDefaultOriginateRoutesForFamily(t.Context(), peer.session, peer.negotiated.Load(), family.IPv4Unicast, nil)
	require.Error(t, err)
	require.Equal(t, 1, refused)
	requireStaticDefault("refresh")
}

// TestRefusedStaticDefaultSparesDefaultOriginate sends a static default route,
// lets `default-originate` take its slot, then breaks the static next hop.
//
// VALIDATES: the route of `default-originate` stays.
// PREVENTS: the reverse of the test above.
// Break: answer false for an item with refusedAfter in fwdItem.sparesSlotOf.
// Dropping slotOrigin from the owner in withdrawStaticUpTo leaves this green: the
// kind is then originSlotOther, which differs from the held one too. It turns
// TestRefusedStaticReplacementWithdrawsHeldVersion red.
func TestRefusedStaticDefaultSparesDefaultOriginate(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
	peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("0.0.0.0/0", staticDefaultGateway)}
	peer.runInitialSyncNow()
	require.Equal(t, originSlotDefault, heldDefaultKind(t, peer), "setup: default-originate is sent last")
	conn.reset()

	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("0.0.0.0/0", "2001:db8::9")}
	peer.readvertiseStaticRoutesForFamily(t.Context(), peer.session, family.IPv4Unicast)
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, originSlotDefault, heldDefaultKind(t, peer))
}

// TestConfiguredRefusalWithdrawsItsOwnKindOnly refuses the default route of each
// configured origin, while a static route holds the slot and while it does itself.
//
// VALIDATES: the static route stays, and the origin's own route is withdrawn. The
// "clean filter denial" case is the write a reconcile makes when the
// `default-originate` filter refuses the route without an error.
// PREVENTS: one configured origin taking down the route of another.
// Break: answer false from fwdItem.sparesSlotOf.
func TestConfiguredRefusalWithdrawsItsOwnKindOnly(t *testing.T) {
	update := func() *message.Update {
		return &message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: []byte{0}}
	}
	for _, tc := range []struct {
		name   string
		kind   originSlotKind
		refuse func(*testing.T, *Peer)
	}{
		{"default-originate", originSlotDefault, func(t *testing.T, peer *Peer) {
			require.ErrorIs(t, peer.withdrawRefusedDefault(t.Context(), peer.session, family.IPv4Unicast,
				netip.MustParsePrefix("0.0.0.0/0"), errBuildRejected, currentMsgID()), errBuildRejected)
		}},
		{"clean filter denial", originSlotDefault, func(t *testing.T, peer *Peer) {
			owner := fwdItem{peer: peer, session: peer.session, originated: true, configStatic: true, slotOrigin: originSlotDefault,
				ownRouteWithdrawal: true, reconcileConfigured: true}
			require.NoError(t, peer.session.sendUpdateCounted(t.Context(), update(), nil, bgptypes.ReplayNone, &owner,
				(*Session).writeConfiguredReconcileDenialWithdrawal))
		}},
		{"plugin", originSlotPlugin, func(t *testing.T, peer *Peer) {
			require.ErrorIs(t, peer.withdrawRefusedPlugin(peer.session, update(), errBuildRejected, currentMsgID()), errBuildRejected)
		}},
		{"unbuilt plugin route", originSlotPlugin, func(t *testing.T, peer *Peer) {
			peer.withdrawUnbuiltPluginRoutes(t.Context(), peer.session, family.IPv4Unicast, [][]byte{{0}}, message.MaxMsgLen)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, conn := configuredRefusedPeer(t)
			peer.runInitialSyncNow()
			sendConfiguredDefault(t, peer, originSlotStatic)
			conn.reset()
			tc.refuse(t, peer)
			require.Empty(t, updateBodies(t, conn.written()), "the static route stays")
			require.Equal(t, 1, refusedHeldRoutes(peer))
		})
		t.Run(tc.name+"/own route", func(t *testing.T) {
			peer, conn := configuredRefusedPeer(t)
			peer.runInitialSyncNow()
			sendConfiguredDefault(t, peer, tc.kind)
			conn.reset()
			tc.refuse(t, peer)
			bodies := updateBodies(t, conn.written())
			require.Len(t, bodies, 1)
			requireBareWithdrawal(t, []byte{0}, bodies[0])
			require.Zero(t, refusedHeldRoutes(peer))
		})
	}
}

// TestRefusedNamedCommitSparesTheStaticRoute refuses a route of a named commit
// while a static route holds its slot.
//
// VALIDATES: nothing is written and the static route stays.
// PREVENTS: a refused commit taking down a configured route.
// Break: answer false from fwdItem.sparesSlotOf.
func TestRefusedNamedCommitSparesTheStaticRoute(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.runInitialSyncNow()
	sendConfiguredDefault(t, peer, originSlotStatic)
	conn.reset()
	require.ErrorIs(t, peer.withdrawRefusedCommit(peer.session,
		&message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: []byte{0}}, errBuildRejected, currentMsgID()), errBuildRejected)
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, originSlotStatic, heldDefaultKind(t, peer))
}

// TestWithheldStaticRouteIsNotRecordedAsHeld sends static routes whose next hop
// is the address of the peer itself.
//
// VALIDATES: RFC 4271 Section 5.1.3: "A route originated by a BGP speaker SHALL
// NOT be advertised to a peer using an address of that peer as NEXT_HOP." The
// send answers no route, grouped or not.
// PREVENTS: the static set naming a route the peer never got.
// Break: remove the withheldByWriter check, of one route or of the group.
func TestWithheldStaticRouteIsNotRecordedAsHeld(t *testing.T) {
	for _, grouped := range []bool{false, true} {
		peer, conn := configuredRefusedPeer(t)
		own := peer.settings.Address.String()
		routes := []StaticRoute{staticRouteAt("10.80.0.0/24", own), staticRouteAt("10.81.0.0/24", own)}
		require.Empty(t, peer.sendStaticRoutes(peer.session, routes, grouped, message.MaxMsgLen), "grouped %v", grouped)
		require.Empty(t, wirePrefixes(t, conn.written(), false), "grouped %v", grouped)
	}
}

// TestRefusedQueuedRouteGivesTheRouteBack settles, as a queue drain does, the
// refusal of a participant's route that had displaced another one.
//
// VALIDATES: the displaced route of a participant or of the configuration is sent
// again with no withdrawal, and the refused version leaves the record.
// PREVENTS: a prefix that still has a route being withdrawn, and a later session
// sending the refused version.
// Break: call withdrawRefusedRoutes in place of settleQueuedRefusal.
func TestRefusedQueuedRouteGivesTheRouteBack(t *testing.T) {
	for _, tc := range []struct {
		name    string
		hold    func(*testing.T, *refusedParticipants)
		nextHop byte
		left    int
	}{
		{"participant", func(t *testing.T, f *refusedParticipants) {
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		}, 20, 1},
		{"configured", func(t *testing.T, f *refusedParticipants) { f.sendConfigured(t) }, 252, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			tc.hold(t, f)
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			recorded := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
			require.Len(t, recorded, 1)
			f.bodiesBefore = len(updateBodies(t, f.conn.written()))

			owner := fwdItem{peer: f.peer, session: f.peer.session, originated: true, directOrigin: true}
			f.peer.settleQueuedRefusal(f.peer.session, family.IPv4Unicast, []nlri.NLRI{recorded[0].nlriItem}, &owner, currentMsgID())
			require.Len(t, f.written(t), 1)
			requireAnnouncedNextHop(t, f.written(t)[0], tc.nextHop)
			require.Len(t, f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast), tc.left, "the refused version is forgotten")
		})
	}
}
