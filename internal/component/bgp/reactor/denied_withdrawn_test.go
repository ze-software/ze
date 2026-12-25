package reactor

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

var deniedField = []byte{24, 198, 18, 7}

func deniedRoute() nlri.NLRI {
	return nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix("198.18.7.0/24"), 0, false)
}

// denyNextHops makes export policy deny each route whose NEXT_HOP is 192.0.2.last.
// An UPDATE that announces nothing passes, because export policy lets withdrawals
// through (exportFilterFromFactsGrouped).
func denyNextHops(t *testing.T, session *Session, last ...byte) {
	t.Helper()
	session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		if !bodyIsReachable(body) {
			return false, nil, nil
		}
		hop, found := bodyPathAttr(t, body, 3)
		return found && slices.Contains(last, hop[3]), nil, nil
	}
}

// operatorTakes announces the test's prefix by an operator's command.
func operatorTakes(t *testing.T, f *refusedParticipants) {
	t.Helper()
	batch := refusedOriginBatch(0, deniedRoute())
	var output rpc.UpdateRouteOutput
	require.NoError(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
		[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output))
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.Equal(t, originSlotOperator, kind, "setup: the operator's route holds the slot")
}

// refreshEntries sends the recorded routes of f's peer again, as a refresh does.
func refreshEntries(t *testing.T, f *refusedParticipants) (sent, refused int) {
	t.Helper()
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	entries := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	sent, refused, err := f.peer.sendDirectOriginEntries(t.Context(), f.peer.session, f.peer.negotiated.Load(), entries, true, bgptypes.ReplayRefresh)
	require.NoError(t, err)
	return sent, refused
}

// TestDeniedCommandWithdrawsItsVersion announces a route, then a version that
// export policy denies.
//
// VALIDATES: RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a
// particular Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST
// be withdrawn from service by means of an UPDATE message (see 9.2)." The held
// version is withdrawn once, the command succeeds, and a peer that holds no
// version is sent nothing.
// PREVENTS: the peer keeping a version that its origin replaced.
// Break: answer nil in place of settleDenied for a suppressed route in
// writeUpdateGated, or drop the denied branch of announceBatchToPeers.
func TestDeniedCommandWithdrawsItsVersion(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	denyNextHops(t, f.peer.session, 11)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.11", 0))
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, deniedField, f.written(t)[0])

	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.11", 0))
	require.Empty(t, f.written(t), "the peer holds no version")
	require.Len(t, f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast), 1, "a later policy can accept the version")
}

// TestFailedFilterKeepsTheVersion announces a version for which the export filter
// gave no answer.
//
// VALIDATES: nothing is written, and the held version stays.
// PREVENTS: a filter that is down taking routes away as if it had denied them.
// Break: drop the failed branch of writeUpdateGated.
func TestFailedFilterKeepsTheVersion(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	f.peer.session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) {
		f.peer.session.gateFailed = true
		return true, nil, nil
	}
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.11", 0))
	require.Empty(t, f.written(t))
	require.Equal(t, 1, refusedHeldRoutes(f.peer))
}

// TestDeniedCommandGivesThePrefixBack denies a new version of a participant's route
// that had displaced another owner's.
//
// VALIDATES: the route behind is sent with no withdrawal, and the prefix is
// withdrawn once when policy denies that one too.
// PREVENTS: a denial that behaves unlike a refusal, and a chain of denials that
// leaves the first version with the peer or does not end.
// Break: for the last case, answer nil from settleRefusedOrigins before owed where
// the recorded version is the one denied. For the others, skip settleRefusedOrigins for a denial.
func TestDeniedCommandGivesThePrefixBack(t *testing.T) {
	participant := func(t *testing.T, f *refusedParticipants) {
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	}
	for _, tc := range []struct {
		name   string
		hold   func(*testing.T, *refusedParticipants)
		deny   []byte
		behind byte
	}{
		{"participant", participant, []byte{11}, 20},
		{"configured", func(t *testing.T, f *refusedParticipants) { f.sendConfigured(t) }, []byte{11}, 252},
		{"both denied", participant, []byte{11, 20}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			tc.hold(t, f)
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			denyNextHops(t, f.peer.session, tc.deny...)
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.11", 0))
			require.Len(t, f.written(t), 1)
			if tc.behind == 0 {
				requireBareWithdrawal(t, deniedField, f.written(t)[0])
				return
			}
			requireAnnouncedNextHop(t, f.written(t)[0], tc.behind)
		})
	}
}

// TestDeniedCommandSparesTheNewerParticipant denies the version of a participant
// whose route another participant replaced on the wire.
//
// VALIDATES: nothing is written, and the newer participant's route stays.
// PREVENTS: a denial taking a route its own owner did not send.
// Break: skip the offerBehind call in settleRefusedOrigins, so that the slot is owed.
func TestDeniedCommandSparesTheNewerParticipant(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	denyNextHops(t, f.peer.session, 21)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.21", 0))
	require.Empty(t, f.written(t))
	require.Equal(t, 1, refusedHeldRoutes(f.peer))
}

// TestDeniedRefreshKeepsAnotherOwner refreshes a participant's recorded route,
// which export policy now denies, while an operator's route holds the prefix.
//
// VALIDATES: nothing is written, and the operator's route stays. An explicit
// withdrawal by command then takes the prefix.
// PREVENTS: a refresh withdrawing a route that its receipt names and that another
// owner sent.
// Break: drop owner.withheld from sendDirectOriginEntries together with the
// slotOrigin half of sparesSlotOf. Either one alone still keeps the route.
func TestDeniedRefreshKeepsAnotherOwner(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	operatorTakes(t, f)
	denyNextHops(t, f.peer.session, 10)
	sent, refused := refreshEntries(t, f)
	require.Zero(t, sent)
	require.Zero(t, refused, "a denial is not a refusal")
	require.Empty(t, f.written(t))
	require.Equal(t, 1, refusedHeldRoutes(f.peer))

	withdrawal := bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{deniedRoute()}}
	require.NoError(t, f.api.WithdrawNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), withdrawal, plugin.OperatorSender()))
	require.Zero(t, refusedHeldRoutes(f.peer), "an explicit withdrawal takes the prefix")
}

// TestWithdrawalUnderAReceiptSparesAnotherOwner asks which slots a withdrawal may
// take when its item names a participant's route and no refusal.
//
// VALIDATES: it takes a participant's slot alone, and an item that names no origin,
// as an explicit withdrawal does, takes any.
// PREVENTS: a receipt being read as the owner of the route it names.
// Break: drop the slotOrigin half of the rule in sparesSlotOf.
func TestWithdrawalUnderAReceiptSparesAnotherOwner(t *testing.T) {
	named := fwdItem{originated: true, directOrigin: true, authority: adjOutExpected, expectedMessage: 1, slotOrigin: originSlotParticipant}
	require.False(t, named.sparesSlotOf(originSlotParticipant))
	explicit := fwdItem{originated: true}
	for _, held := range []originSlotKind{originSlotOther, originSlotOperator, originSlotStatic, originSlotDefault, originSlotPlugin} {
		require.True(t, named.sparesSlotOf(held), "held %d", held)
		require.False(t, explicit.sparesSlotOf(held), "held %d", held)
	}
}

// TestDeniedRefreshSendsTheOwnerBehind refreshes the routes of two participants
// when export policy denies the newer one.
//
// VALIDATES: the older participant's route is sent in its place with no
// withdrawal, inside the pass, so before the marker that follows it, and again in
// the next refresh.
// PREVENTS: the prefix leaving the peer although a permitted route stands.
// Break: count a denied entry as sent in sendDirectOriginEntries.
func TestDeniedRefreshSendsTheOwnerBehind(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	denyNextHops(t, f.peer.session, 10)
	for range 2 {
		sent, refused := refreshEntries(t, f)
		require.Equal(t, 1, sent)
		require.Zero(t, refused)
		require.Len(t, f.written(t), 1)
		requireAnnouncedNextHop(t, f.written(t)[0], 20)
	}
}

// TestRefreshAsksTheParticipantBehindAConfiguredRoute refreshes a participant's
// route that cannot be sent, while the configured route holds the slot and an older
// participant still announces the prefix.
//
// VALIDATES: the older participant's route takes the slot.
// PREVENTS: a configured route staying in front of a participant's.
// Break: drop k.configured() from givesWayTo.
func TestRefreshAsksTheParticipantBehindAConfiguredRoute(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	f.sendConfigured(t)
	denyNextHops(t, f.peer.session, 10)
	sent, _ := refreshEntries(t, f)
	require.Equal(t, 1, sent)
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 20)
}

// TestDeniedRefreshSendsTheConfiguredRouteBeforeEoRR answers a route refresh when
// the configured route holds the slot of a recorded one that policy denies.
//
// VALIDATES: RFC 7313 Section 4: "After the speaker completes the re-advertisement
// of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message." The
// configured route is sent again before that marker.
// PREVENTS: the peer dropping, at the marker, a route it was not sent again.
// Break: call refreshGivenBack only when directRefused is above zero.
func TestDeniedRefreshSendsTheConfiguredRouteBeforeEoRR(t *testing.T) {
	peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.10", true, mustPolicy(t, nil, routepolicy.FinalAccept))
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("198.18.7.0/24", "192.0.2.252")}
	peer.settings.GroupUpdates = false
	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	r.peers[peer.settings.PeerKey()] = peer
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))

	installed := peer.sendStaticRoutes(peer.session, peer.settings.StaticRoutes, false, 4096)
	require.Len(t, installed, 1)
	peer.staticWire = staticWireSet{session: peer.session, routes: installed}

	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("script-x")), lifetime.Done(), nil)
	require.NoError(t, err)
	batch := bgptypes.NLRIBatch{Family: family.IPv4Unicast, NLRIs: []nlri.NLRI{deniedRoute()},
		NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.99"))}
	r.directOrigins.record(owner, peer, batch.NLRIs[0], captureDirectOriginBuilds(&batch)[0])
	denyNextHops(t, peer.session, 99)

	before := len(conn.written())
	require.NoError(t, peer.session.handleRouteRefresh([]byte{0, 1, 0, 1}))
	labels := refreshWireLabels(t, conn.written()[before:])
	require.Len(t, labels, 3)
	require.Equal(t, "borr", labels[0])
	require.Equal(t, "eorr", labels[2])
	bodies := updateBodies(t, conn.written()[before:])
	require.Len(t, bodies, 1)
	requireAnnouncedNextHop(t, bodies[0], 252)
}

// TestRefusedUnitSettlesItsFailedRouteAlone refreshes two routes that share one
// UPDATE, which export policy makes too large when it holds the first.
//
// VALIDATES: the other route is sent and stays, and the failed one is withdrawn.
// PREVENTS: a route that can be sent being withdrawn with the one that cannot.
// Break: settle every entry of the unit on a route-scoped error in
// sendDirectOriginEntries.
func TestRefusedUnitSettlesItsFailedRouteAlone(t *testing.T) {
	failed, good := netip.MustParsePrefix("198.18.7.0/24"), netip.MustParsePrefix("198.18.8.0/24")
	f := newRefusedParticipants(t)
	f.peer.settings.GroupUpdates = true
	batch := participantBatch(failed.String(), "192.0.2.10", f.ownerA)
	batch.NLRIs = append(batch.NLRIs, nlri.NewINET(family.IPv4Unicast, good, 0, false))
	require.NoError(t, f.api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), batch, f.ownerA.Sender()))
	require.Equal(t, 2, refusedHeldRoutes(f.peer))

	units := 0
	f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		prefixes := updatePrefixes(t, body, false)
		units = max(units, len(prefixes))
		if !slices.Contains(prefixes, failed) {
			return false, nil, nil
		}
		sec, err := wire.ParseUpdateSections(body)
		require.NoError(t, err)
		return false, makeUpdateBody(nil, slices.Concat(sec.Attrs(body), communitiesAttr(1100)), sec.NLRI(body)), nil
	}
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	entries := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	require.Len(t, entries, 2)
	sent, refused, err := f.peer.sendDirectOriginEntries(t.Context(), f.peer.session, f.peer.negotiated.Load(), entries, true, bgptypes.ReplayRefresh)
	require.Error(t, err)
	require.Equal(t, 2, units, "setup: the two routes share one UPDATE")
	require.Equal(t, 1, sent)
	require.Equal(t, 1, refused)
	var announced, withdrawn []netip.Prefix
	for _, body := range f.written(t) {
		announced = append(announced, updatePrefixes(t, body, false)...)
		withdrawn = append(withdrawn, updatePrefixes(t, body, true)...)
	}
	require.Equal(t, []netip.Prefix{good}, announced)
	require.Equal(t, []netip.Prefix{failed}, withdrawn)
}

// TestDeniedPartOfAStaticGroup sends two grouped static routes, then again when
// export policy keeps only the second.
//
// VALIDATES: the denied route is withdrawn and left out of the routes answered as
// sent, and the other one is answered.
// PREVENTS: a denied part of a group staying with the peer, and a route the peer
// holds dropping out of the static set.
// Break: drop the last settleDenied call of writeUpdateGated, or the withheld check
// of the group in sendStaticRoutesGroupedWithNextHops.
func TestDeniedPartOfAStaticGroup(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	routes := []StaticRoute{staticRouteAt("198.18.7.0/24", "192.0.2.252"), staticRouteAt("198.18.8.0/24", "192.0.2.252")}
	require.Len(t, peer.sendStaticRoutes(peer.session, routes, true, 4096), 2)
	conn.reset()
	peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		sec, err := wire.ParseUpdateSections(body)
		require.NoError(t, err)
		return false, makeUpdateBody(nil, slices.Clone(sec.Attrs(body)), []byte{24, 198, 18, 8}), nil
	}
	sent := peer.sendStaticRoutes(peer.session, routes, true, 4096)
	require.Len(t, sent, 1)
	require.Equal(t, routes[1].Prefix, sent[0].Prefix)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1, "the route that did not change is not repeated")
	requireBareWithdrawal(t, deniedField, bodies[0])
}

// TestDeniedSendAnnounceWithdrawsItsVersion sends two versions of a route through
// SendAnnounce, which writes without an item, and policy denies the second.
//
// VALIDATES: the held version is withdrawn and flushed.
// PREVENTS: the second writer that asks export policy leaving it with the peer.
// Break: answer nil for a suppressed route in sendAnnounceStamped.
func TestDeniedSendAnnounceWithdrawsItsVersion(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	announce := func(nextHop string) {
		route := bgptypes.RouteSpec{Prefix: netip.MustParsePrefix("198.18.7.0/24"), NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr(nextHop))}
		require.NoError(t, peer.session.SendAnnounce(route, netip.Addr{}, 65001, false, true, false))
	}
	announce("192.0.2.10")
	require.Equal(t, 1, refusedHeldRoutes(peer))
	conn.reset()
	denyNextHops(t, peer.session, 11)
	announce("192.0.2.11")
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, deniedField, bodies[0])
}

// TestDeniedQueuedRouteKeepsItsRecord settles a queued route of a participant that
// export policy denied.
//
// VALIDATES: the other participant's route is sent, and the denied version stays
// recorded.
// PREVENTS: a denial ending a record that a later policy can accept.
// Break: pass keep false to passOver in settleQueuedRoutes.
func TestDeniedQueuedRouteKeepsItsRecord(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	recorded := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	require.Len(t, recorded, 1)
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	owner := fwdItem{peer: f.peer, session: f.peer.session, originated: true, directOrigin: true}
	f.peer.settleQueuedRoutes(f.peer.session, family.IPv4Unicast, []nlri.NLRI{recorded[0].nlriItem}, &owner, currentMsgID(), true)
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 20)
	require.Equal(t, recorded[0].seq, f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)[0].seq)
}

// TestRefreshRecordsAStaticRouteItSentAgain refreshes a static route that the
// session's static set does not hold although its slot is filled, then removes it.
//
// VALIDATES: the removal withdraws the route.
// PREVENTS: a static route that stays with the peer after the operator deleted it.
// Break: record only routes that took an empty slot in refreshStaticRoutesWhere.
func TestRefreshRecordsAStaticRouteItSentAgain(t *testing.T) {
	peer, conn := staticReviewPeer(t, "198.18.7.0/24")
	peer.staticWire.routes = nil
	sent, _, err := peer.refreshStaticRoutesForFamily(t.Context(), peer.session, family.IPv4Unicast, nil)
	require.NoError(t, err)
	require.Equal(t, 1, sent)
	conn.reset()

	peer.settings.StaticRoutes = nil
	peer.deliverStaticRouteDelta(nil)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, deniedField, bodies[0])
}

// TestHandBackLeavesAFilledSlotAlone gives a prefix back after another owner filled
// the slot that the readvertise worker had found empty.
//
// VALIDATES: neither a participant's nor the configured route is written, and the
// operator's route stays.
// PREVENTS: a late hand-back replacing a route sent since.
// Break: drop the slots check in adjOutWrite.allow.
func TestHandBackLeavesAFilledSlotAlone(t *testing.T) {
	f := newRefusedParticipants(t)
	f.sendConfigured(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	operatorTakes(t, f)
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	key, ok := directWithdrawKeyFor(f.peer, family.IPv4Unicast, deniedRoute())
	require.True(t, ok)

	f.peer.giveBackParticipant(t.Context(), &refusedGiveBack{family: family.IPv4Unicast, item: deniedRoute(), key: key, kind: originSlotOperator})
	require.Empty(t, f.written(t), "the participant's route")
	f.peer.restoreConfiguredWhere([]nlri.NLRI{deniedRoute()}, slotLimit{bounded: true})
	require.Empty(t, f.written(t), "the configured route")
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.Equal(t, originSlotOperator, kind)
}
