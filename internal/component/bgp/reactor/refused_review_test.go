// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// Related: refused_give_back_test.go -- the hand-back on the other rails
// Related: configured_refused_test.go -- configuredRefusedPeer, sendDirectRoute
// Related: origin_refused_owner_test.go -- newRefusedParticipants

package reactor

import (
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// staticReviewPeer is an established peer that was sent one static route.
func staticReviewPeer(t *testing.T, prefix string) (*Peer, *recordingConn) {
	t.Helper()
	peer, conn := configuredRefusedPeer(t)
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt(prefix, staticDefaultGateway)}
	peer.runInitialSyncNow()
	require.Equal(t, 1, refusedHeldRoutes(peer), "setup: the static route is sent")
	return peer, conn
}

// TestIdenticalConfiguredRouteIsGivenBack withdraws a command's route that is byte
// for byte the static one it replaced.
//
// VALIDATES: the peer keeps the route, nothing is written, the slot names the
// configuration as its origin, and the removal of the static route withdraws it.
// PREVENTS: a prefix that the configuration still announces being withdrawn,
// because a repeat of the route left the slot to the command.
// Break: drop the releaseDirectSlots call in restoreConfigured.
func TestIdenticalConfiguredRouteIsGivenBack(t *testing.T) {
	peer, conn := staticReviewPeer(t, "10.86.0.0/24")
	item := ipv4PrefixNLRI(t, "10.86.0.0/24", 0, false)
	body := updateBodies(t, conn.written())[0]
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	owner := fwdItem{peer: peer, session: peer.session, originated: true}
	require.NoError(t, peer.session.sendUpdateCounted(t.Context(),
		&message.Update{PathAttributes: sec.Attrs(body), NLRI: sec.NLRI(body)}, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))
	kind, _ := peer.heldSlot(peer.session, family.IPv4Unicast, item)
	require.Equal(t, originSlotOperator, kind, "setup: the command takes the slot")
	conn.reset()

	require.Empty(t, peer.restoreConfigured([]nlri.NLRI{item}), "nothing is left to withdraw")
	require.Empty(t, updateBodies(t, conn.written()), "the peer holds that very route")
	kind, _ = peer.heldSlot(peer.session, family.IPv4Unicast, item)
	require.Equal(t, originSlotStatic, kind)

	peer.settings.StaticRoutes = nil
	peer.deliverStaticRouteDelta(nil)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, []byte{24, 10, 86, 0}, bodies[0])
}

// TestRefusedSurvivorDoesNotTakeTheStaticLock withdraws the newest participant's
// route as `clear bgp rib advertised` does, with the peer's static lock held,
// while the older participant's version cannot be built.
//
// VALIDATES: the withdrawal ends, the peer is sent the withdrawal, and the
// readvertise worker then sends the configured route.
// PREVENTS: a deadlock of the peer: the hand-back of the configured route taking
// the lock its caller holds.
// Break: call restoreConfigured in replaceDirectOrigin. The time limit
// then fails the test.
func TestRefusedSurvivorDoesNotTakeTheStaticLock(t *testing.T) {
	f := newRefusedParticipants(t)
	f.sendConfigured(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	batch := participantBatch("198.18.7.0/24", "192.0.2.10", f.ownerA)
	record := func(owner plugin.SelectedOwner, communities int) {
		input := selectedOriginBuildInput()
		if communities > 0 {
			input.attributes = append(input.attributes, communitiesAttr(communities)...)
		}
		build, err := newOriginBuildValue(input)
		require.NoError(t, err)
		f.api.r.directOrigins.record(owner, f.peer, batch.NLRIs[0], build)
	}
	record(f.ownerB, refusedAtBuild)
	record(f.ownerA, 0)
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))

	done := make(chan error, 1)
	f.peer.staticMu.Lock()
	go func() {
		var output rpc.UpdateRouteOutput
		done <- f.api.withdrawDirectWithOwnership(t.Context(), []*Peer{f.peer}, &batch, f.ownerA.Sender(), &output)
	}()
	limit := time.NewTimer(10 * time.Second)
	defer limit.Stop()
	select {
	case err := <-done:
		f.peer.staticMu.Unlock()
		require.Error(t, err, "the refusal of the older version is reported")
	case <-limit.C:
		f.peer.staticMu.Unlock()
		t.Fatalf("the withdrawal waited for the static lock that its caller holds, and then answered %v", <-done)
	}
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, []byte{24, 198, 18, 7}, f.written(t)[0])

	f.peer.giveBackDisplaced(t.Context())
	require.Len(t, f.written(t), 2)
	requireAnnouncedNextHop(t, f.written(t)[1], 252)
}

// TestStaticRouteGivesTheParticipantBack takes back a static route that had
// displaced a participant's: a reload removes it, or changes it to a version that
// cannot be sent.
//
// VALIDATES: the static route is withdrawn, and the participant's is sent again.
// PREVENTS: a prefix a participant still announces staying withdrawn until the
// next session.
// Break: drop givesBack from the owner in withdrawStaticUpTo.
func TestStaticRouteGivesTheParticipantBack(t *testing.T) {
	for _, tc := range []struct {
		name   string
		wanted []StaticRoute
	}{
		{name: "removed"},
		{name: "refused", wanted: []StaticRoute{staticRouteAt("198.18.7.0/24", "2001:db8::9")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			f.sendConfigured(t)
			f.bodiesBefore = len(updateBodies(t, f.conn.written()))

			f.peer.settings.StaticRoutes = tc.wanted
			f.peer.deliverStaticRouteDelta(tc.wanted)
			require.Len(t, f.written(t), 1)
			requireBareWithdrawal(t, []byte{24, 198, 18, 7}, f.written(t)[0])

			f.peer.giveBackDisplaced(t.Context())
			require.Len(t, f.written(t), 2)
			requireAnnouncedNextHop(t, f.written(t)[1], 10)
		})
	}
}

// TestRemovedStaticRouteSparesANamedCommit removes a static route whose slot a
// named commit took.
//
// VALIDATES: nothing is written, and the committed route stays.
// PREVENTS: a reload withdrawing a route that the configuration did not send.
// Break: answer false for originSlotOther in fwdItem.sparesSlotOf.
func TestRemovedStaticRouteSparesANamedCommit(t *testing.T) {
	peer, conn := staticReviewPeer(t, "10.87.0.0/24")
	item := ipv4PrefixNLRI(t, "10.87.0.0/24", 0, false)
	commit := &commitUpdateSender{peer: peer}
	require.NoError(t, commit.SendUpdate(&message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: []byte{24, 10, 87, 0}}))
	kind, _ := peer.heldSlot(peer.session, family.IPv4Unicast, item)
	require.Equal(t, originSlotOther, kind, "setup: the commit takes the slot")
	conn.reset()

	peer.settings.StaticRoutes = nil
	peer.deliverStaticRouteDelta(nil)
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, 1, refusedHeldRoutes(peer))
}

// TestQueuedCommandRecordsWhatWasQueued announces two routes of a participant to a
// peer in its initial sync, whose queue takes one.
//
// VALIDATES: the caller is told that the queue is full, and the record holds the
// queued route alone, under the NLRI value of the queue entry.
// PREVENTS: a queued route that no exit withdraws, and a recorded one that never
// left.
// Break: record in writeDirectAnnounceNLRIBatchWithFallback after a queueing
// that answered no error, or record every route of the command.
func TestQueuedCommandRecordsWhatWasQueued(t *testing.T) {
	f := newRefusedParticipants(t)
	f.peer.setTestInitialSync(1, true)
	f.peer.opQueueMax = 1
	batch := participantBatch("198.18.7.0/24", "192.0.2.10", f.ownerA)
	batch.NLRIs = append(batch.NLRIs, ipv4PrefixNLRI(t, "198.18.8.0/24", 0, false))

	err := f.api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), batch, f.ownerA.Sender())
	require.ErrorIs(t, err, ErrOpQueueFull)
	require.Len(t, f.peer.opQueue, 1, "setup: the queue took the first route")
	recorded := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	require.Len(t, recorded, 1)
	require.Same(t, f.peer.opQueue[0].Route.NLRI(), recorded[0].nlriItem)
}

// TestReplayedOperatorRouteBelongsToTheOperator replays, as the RIB does on a new
// session, a route the operator sent and one a named commit sent, then refuses a
// new version of each by command.
//
// VALIDATES: the operator's route is withdrawn, and the commit's stays. The message
// IDs of a session are dropped once the session after it was replayed.
// PREVENTS: a refused command leaving its own older version with the peer after a
// session restart, and one that takes down a named commit's route.
// Break: drop the operatorSent lookup in recordOrigin, or name every local replay
// the operator's.
func TestReplayedOperatorRouteBelongsToTheOperator(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.runInitialSyncNow()
	typed, committed := []byte{24, 10, 88, 0}, []byte{24, 10, 89, 0}
	typedItem, committedItem := ipv4PrefixNLRI(t, "10.88.0.0/24", 0, false), ipv4PrefixNLRI(t, "10.89.0.0/24", 0, false)
	sendDirectRoute(t, peer, typed)
	commit := &commitUpdateSender{peer: peer}
	require.NoError(t, commit.SendUpdate(&message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: committed}))
	_, typedID := peer.heldSlot(peer.session, family.IPv4Unicast, typedItem)
	_, committedID := peer.heldSlot(peer.session, family.IPv4Unicast, committedItem)
	require.NotEqual(t, typedID, committedID)

	peer.adjOut.reset()
	peer.adjOut.reset() // A session cut before the RIB replayed anything.
	peer.setTestInitialSync(1, true)
	const replay = 9
	peer.session.initialReplay.Store(replay)
	for id, route := range map[uint64][]byte{typedID: typed, committedID: committed} {
		owner := fwdItem{peer: peer, session: peer.session, originated: true, authority: adjOutInitial,
			initialUpdate: true, initialReplay: replay, initialLocal: true, expectedMessage: id}
		require.NoError(t, peer.session.sendUpdateCounted(t.Context(),
			&message.Update{PathAttributes: forwardDeliveryTestAttrs, NLRI: route}, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))
	}
	kind, _ := peer.heldSlot(peer.session, family.IPv4Unicast, typedItem)
	require.Equal(t, originSlotOperator, kind)
	kind, _ = peer.heldSlot(peer.session, family.IPv4Unicast, committedItem)
	require.Equal(t, originSlotOther, kind)
	conn.reset()

	refused := fwdItem{peer: peer, session: peer.session, originated: true}
	peer.withdrawRefusedRoutes(t.Context(), peer.session, family.IPv4Unicast, []nlri.NLRI{typedItem, committedItem}, &refused)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, typed, bodies[0])

	peer.adjOut.dropReplayedOperators()
	peer.adjOut.reset()
	require.Empty(t, peer.adjOut.operatorSent, "the operator's route is gone, and so is its message ID")
}

// TestRefusedRecordSendsTheParticipantBehind sends the recorded route of a prefix
// two participants announce, when the newest version has the peer's own address as
// next hop.
//
// VALIDATES: a refresh and a new session each send the older participant's route,
// with no withdrawal, a refresh after either sends it again, and the refused
// version stays recorded.
// PREVENTS: a prefix that a participant still announces with a usable next hop
// being withdrawn, never sent, or dropped by the peer after a second refresh.
// Break: call settleWithheldRoutes in place of settleWithheldEntries in
// sendDirectOriginEntriesWithin, or drop carryReceipt from the send in
// settleWithheldEntries, which fails the second refresh alone.
func TestRefusedRecordSendsTheParticipantBehind(t *testing.T) {
	for _, refresh := range []bool{true, false} {
		f := newRefusedParticipants(t)
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		if !refresh {
			f.peer.adjOut.reset()
		}
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		entries := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
		require.Len(t, entries, 1)
		newest := entries[0].seq
		build := *entries[0].build
		build.nextHop = bgptypes.NewNextHopExplicit(f.peer.settings.Address)
		entries[0].build = &build

		sent, refused, err := f.peer.sendDirectOriginEntries(t.Context(), f.peer.session, f.peer.negotiated.Load(), entries, refresh, bgptypes.ReplayRefresh)
		require.ErrorIs(t, err, errNextHopPeerOwn)
		require.Equal(t, 1, sent, "refresh %v", refresh)
		require.Equal(t, 1, refused, "refresh %v", refresh)
		require.Len(t, f.written(t), 1, "refresh %v", refresh)
		requireAnnouncedNextHop(t, f.written(t)[0], 20)
		require.Equal(t, newest, f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)[0].seq, "the refused version stays recorded")

		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		sent, refused, err = f.peer.sendDirectOriginEntries(t.Context(), f.peer.session, f.peer.negotiated.Load(), entries, true, bgptypes.ReplayRefresh)
		require.ErrorIs(t, err, errNextHopPeerOwn)
		require.Equal(t, 1, sent, "second refresh, after refresh %v", refresh)
		require.Equal(t, 1, refused, "second refresh, after refresh %v", refresh)
		require.Len(t, f.written(t), 1, "the route the peer holds is sent again, after refresh %v", refresh)
		requireAnnouncedNextHop(t, f.written(t)[0], 20)
		kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, entries[0].nlriItem)
		require.Equal(t, originSlotParticipant, kind)
		require.Equal(t, newest, f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)[0].seq, "the refused version stays recorded")
	}
}

// TestRefreshKeepsEachRefusedParticipant refreshes a prefix that two participants
// announce, when each version has the peer's own address as next hop.
//
// VALIDATES: the route is withdrawn once, the readvertise worker sends nothing
// more, and both participants' routes stay recorded.
// PREVENTS: the peer keeping a route that no participant may send any more, or a
// refused version leaving the record, so that it is not sent once its next hop is
// usable.
// Break: drop the settleWithheldRoutes call from settleWithheldEntries. The test does
// not see participantsAsked: without it the worker offers both versions once more, and
// each is refused again, stays recorded and writes nothing.
func TestRefreshKeepsEachRefusedParticipant(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	item := ipv4PrefixNLRI(t, "198.18.7.0/24", 0, false)
	input := selectedOriginBuildInput()
	input.nextHop = bgptypes.NewNextHopExplicit(f.peer.settings.Address)
	build, err := newOriginBuildValue(input)
	require.NoError(t, err)
	f.api.r.directOrigins.record(f.ownerB, f.peer, item, build)
	f.api.r.directOrigins.record(f.ownerA, f.peer, item, build)
	require.Len(t, f.api.r.directOrigins.entries[directKeyFor(f.peer, build.originIdentity)], 2, "setup: two participants are recorded")
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))

	entries := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	sent, refused, err := f.peer.sendDirectOriginEntries(t.Context(), f.peer.session, f.peer.negotiated.Load(), entries, true, bgptypes.ReplayRefresh)
	require.ErrorIs(t, err, errNextHopPeerOwn)
	require.Zero(t, sent)
	require.Equal(t, 1, refused)
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, []byte{24, 198, 18, 7}, f.written(t)[0])

	f.peer.giveBackDisplaced(t.Context())
	require.Len(t, f.written(t), 1, "the worker has nothing to send")
	require.Len(t, f.api.r.directOrigins.entries[directKeyFor(f.peer, build.originIdentity)], 2, "both routes stay recorded")
}

// TestRefreshedStaticRouteCanBeRemoved sends a static route for the first time in
// a refresh, because its next hop was the peer's own address when the session came
// up, then removes it by reload.
//
// VALIDATES: the removal withdraws the route.
// PREVENTS: a static route that stays with the peer after the operator deleted it.
// Break: drop the recordStaticWireSent call in refreshStaticRoutesWhere.
func TestRefreshedStaticRouteCanBeRemoved(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.93.0.0/24", peer.settings.Address.String())}
	peer.runInitialSyncNow()
	require.Zero(t, refusedHeldRoutes(peer), "setup: the route is refused")
	require.Empty(t, peer.staticWire.routes)

	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt("10.93.0.0/24", staticDefaultGateway)}
	sent, refused, err := peer.refreshStaticRoutesForFamily(t.Context(), peer.session, family.IPv4Unicast, nil)
	require.NoError(t, err)
	require.Equal(t, 1, sent)
	require.Zero(t, refused)
	conn.reset()

	peer.settings.StaticRoutes = nil
	peer.deliverStaticRouteDelta(nil)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, []byte{24, 10, 93, 0}, bodies[0])
}

// TestGivenBackStaticRouteCanBeRemoved gives back a static route that an earlier
// refusal took out of the session's static set, then removes it by reload.
//
// VALIDATES: the removal withdraws the route.
// PREVENTS: a static route that stays with the peer after the operator deleted it.
// Break: call recordStaticWireNextHops in place of recordStaticWireSent in
// restoreConfigured.
func TestGivenBackStaticRouteCanBeRemoved(t *testing.T) {
	peer, conn := staticReviewPeer(t, "10.92.0.0/24")
	peer.staticWire.routes = nil // As a reload leaves it when a new version is refused.
	sendDirectRoute(t, peer, []byte{24, 10, 92, 0})
	require.Empty(t, peer.restoreConfigured([]nlri.NLRI{ipv4PrefixNLRI(t, "10.92.0.0/24", 0, false)}))
	require.Len(t, peer.staticWire.routes, 1)
	require.Equal(t, netip.MustParsePrefix("10.92.0.0/24"), peer.staticWire.routes[0].Prefix)
	conn.reset()

	peer.settings.StaticRoutes = nil
	peer.deliverStaticRouteDelta(nil)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, []byte{24, 10, 92, 0}, bodies[0])
}
