// Related: denied_withdrawn_test.go -- the fixtures of a denied route
// Related: origin_refused_owner_test.go -- refusedParticipants

package reactor

import (
	"bytes"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

const (
	withheldFirst  = "198.18.7.0/24"
	withheldSecond = "198.18.8.0/24"
)

// newThreeParticipants is newRefusedParticipants with a third participant.
func newThreeParticipants(t *testing.T) (*refusedParticipants, plugin.SelectedOwner) {
	t.Helper()
	api, peer, conn := newDirectOriginPeerFixture(t, "script-a", "script-b", "script-c")
	peer.session.adjOut = &peer.adjOut
	ownerA, _ := originOwnerFixture(t, "script-a")
	ownerB, stopB := originOwnerFixture(t, "script-b")
	ownerC, _ := originOwnerFixture(t, "script-c")
	return &refusedParticipants{api: api, peer: peer, conn: conn, ownerA: ownerA, ownerB: ownerB, stopB: stopB}, ownerC
}

// withdrawNextHops makes export policy answer "withdraw" for each route whose
// NEXT_HOP is 192.0.2.last: it turns the announcement into its withdrawal.
func withdrawNextHops(t *testing.T, session *Session, last ...byte) {
	t.Helper()
	session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		hop, found := bodyPathAttr(t, body, 3)
		if !found || !slices.Contains(last, hop[3]) {
			return false, nil, nil
		}
		sec, err := wire.ParseUpdateSections(body)
		require.NoError(t, err)
		return false, makeUpdateBody(slices.Clone(sec.NLRI(body)), nil, nil), nil
	}
}

// throughRail runs send as a command, or with drain as a command that waits in the
// queue of a peer in its initial sync and leaves in the closing drain.
func (f *refusedParticipants) throughRail(t *testing.T, drain bool, send func()) {
	t.Helper()
	if !drain {
		send()
		return
	}
	f.peer.testInitialSync().sendingInitialRoutes.Store(1)
	send()
	require.Empty(t, f.written(t), "setup: the command waits in the queue")
	require.False(t, f.peer.drainAndCloseQueueGate(f.peer.testInitialSync(), f.peer.addrString, message.MaxMsgLen))
}

// announceBoth announces the two test routes in one command of ownerA.
func (f *refusedParticipants) announceBoth(t *testing.T, nextHop string) error {
	t.Helper()
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	batch := participantBatch(withheldFirst, nextHop, f.ownerA)
	batch.NLRIs = append(batch.NLRIs, nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(withheldSecond), 0, false))
	return f.api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), batch, f.ownerA.Sender())
}

// recorded returns the versions that participants keep recorded for prefix.
func (f *refusedParticipants) recorded(t *testing.T, prefix string) []*directOriginContribution {
	t.Helper()
	item := ipv4PrefixNLRI(t, prefix, 0, false)
	identity, err := newOriginIdentity(family.IPv4Unicast, originNativeBytes(item), 0, false)
	require.NoError(t, err)
	return f.api.r.directOrigins.entries[directKeyFor(f.peer, identity)]
}

// replayHeld sends the route that the peer holds again under its receipt, as the
// RIB's replay of a local route does at a policy reload.
func (f *refusedParticipants) replayHeld(t *testing.T, body []byte) {
	t.Helper()
	_, receipt := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.NotZero(t, receipt, "setup: the peer holds the route")
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	owner := fwdItem{peer: f.peer, session: f.peer.session, originated: true, authority: adjOutExpected, expectedMessage: receipt}
	require.NoError(t, f.peer.session.sendUpdateCounted(t.Context(),
		&message.Update{PathAttributes: sec.Attrs(body), NLRI: sec.NLRI(body)}, nil, bgptypes.ReplayRefresh, &owner, (*Session).writeUpdate))
}

// withheldVerdicts are the two answers by which export policy denies a route.
var withheldVerdicts = []struct {
	name string
	deny func(*testing.T, *Session, ...byte)
}{{"reject", denyNextHops}, {"withdraw", withdrawNextHops}}

// TestPolicyReloadDenialGivesThePrefixBack denies, at a policy reload, the route
// that holds a prefix which another origin still announces.
//
// VALIDATES: the denied route is withdrawn, and the readvertise worker sends the
// route behind it: a participant's behind a configured one, and the configured one
// behind a participant's, whichever verdict denied it.
// PREVENTS: a prefix that a standing, permitted route announces staying withdrawn
// after a commit.
// Break: drop the denialGivesBack call from withdrawDenied for "reject", and the
// one of writeUpdateGated for "withdraw".
func TestPolicyReloadDenialGivesThePrefixBack(t *testing.T) {
	for _, verdict := range withheldVerdicts {
		t.Run("configured/"+verdict.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
			f.sendConfigured(t)
			f.bodiesBefore = len(updateBodies(t, f.conn.written()))
			verdict.deny(t, f.peer.session, 252)
			f.api.r.reconcilePeerExportPolicy(t.Context(), f.peer, f.peer.session)
			require.Len(t, f.written(t), 1)
			requireBareWithdrawal(t, deniedField, f.written(t)[0])
			f.peer.giveBackDisplaced(t.Context())
			require.Len(t, f.written(t), 2)
			requireAnnouncedNextHop(t, f.written(t)[1], 20)
		})
		t.Run("participant/"+verdict.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			f.sendConfigured(t)
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			held := f.written(t)[0]
			verdict.deny(t, f.peer.session, 10)
			f.replayHeld(t, held)
			require.Len(t, f.written(t), 1)
			requireBareWithdrawal(t, deniedField, f.written(t)[0])
			f.peer.giveBackDisplaced(t.Context())
			require.Len(t, f.written(t), 2)
			requireAnnouncedNextHop(t, f.written(t)[1], 252)
		})
	}
}

// TestAcceptingPolicyRestoresTheDeniedRoute denies a participant's route at one
// policy reload, lets the worker give the prefix to the route behind it, and
// accepts the denied one at the next reload.
//
// VALIDATES: the participant's route takes the slot again, once.
// PREVENTS: the route given back keeping the slot for good. Its sent event ends the
// restore that the RIB holds for the denied route, so the RIB does not offer it.
// Break: drop the offerWithheldOrigins call from reconcilePeerExportPolicy, or the
// markGivenBack call from noteGiveBack.
func TestAcceptingPolicyRestoresTheDeniedRoute(t *testing.T) {
	for _, tc := range []struct {
		name   string
		hold   func(*testing.T, *refusedParticipants)
		behind byte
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
			held := f.written(t)[0]
			denyNextHops(t, f.peer.session, 10)
			f.replayHeld(t, held)
			f.peer.giveBackDisplaced(t.Context())
			require.Len(t, f.written(t), 2)
			requireAnnouncedNextHop(t, f.written(t)[1], tc.behind)

			f.peer.session.egressRouteFilter = nil
			for range 2 {
				f.api.r.reconcilePeerExportPolicy(t.Context(), f.peer, f.peer.session)
				require.Len(t, f.written(t), 3)
				requireAnnouncedNextHop(t, f.written(t)[2], 10)
			}
		})
	}
}

// TestDeniedNewestDoesNotShieldAnOldVersion withholds a new version of one
// participant's route while the newest recorded route is another participant's,
// which export policy had denied. The peer holds the first one's old version.
//
// VALIDATES: RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a
// particular Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST
// be withdrawn from service by means of an UPDATE message (see 9.2)." The old
// version is withdrawn once, for a denied and for a refused new one, by a command
// and by the queue drain.
// PREVENTS: a replaced version staying with the peer, because the newest record was
// read as the one the peer holds.
// Break: answer owned from directOriginTable.behind for a newer version whether or not
// it is marked, for the drain. For the command, leave a route out of owed in
// settleRefusedOrigins when offerBehind settled nothing.
func TestDeniedNewestDoesNotShieldAnOldVersion(t *testing.T) {
	for _, tc := range []struct {
		name        string
		drain       bool
		communities int
	}{
		{"denied/command", false, 0},
		{"denied/drain", true, 0},
		{"refused/command", false, refusedAtBuild},
		{"refused/drain", true, refusedAtBuild},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			denyNextHops(t, f.peer.session, 11, 21)
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.21", 0))
			require.Empty(t, f.written(t), "setup: the peer keeps the first participant's route")

			f.throughRail(t, tc.drain, func() {
				err := f.announce(t, f.ownerA, "192.0.2.11", tc.communities)
				if tc.communities > 0 && !tc.drain {
					require.Error(t, err)
					return
				}
				require.NoError(t, err)
			})
			require.Len(t, f.written(t), 1)
			requireBareWithdrawal(t, deniedField, f.written(t)[0])
			require.Zero(t, refusedHeldRoutes(f.peer))
		})
	}
}

// TestDenialPassesOverEachDeniedParticipant denies the versions of the two newest
// of three participants.
//
// VALIDATES: the oldest participant's route is sent, by a command, by the queue
// drain, and by the readvertise worker after a denied replay.
// PREVENTS: a permitted route behind two denied ones being lost, because only one
// participant was asked.
// Break: for the drain, pass math.MaxUint64 for seq to offerBehind in
// settleQueuedRoutes, which offers the newest version again. For the command and the
// worker, end offerBehind after one version.
func TestDenialPassesOverEachDeniedParticipant(t *testing.T) {
	hold := func(t *testing.T) *refusedParticipants {
		t.Helper()
		f, ownerC := newThreeParticipants(t)
		require.NoError(t, f.announce(t, ownerC, "192.0.2.30", 0))
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		return f
	}
	for _, drain := range []bool{false, true} {
		name := "command"
		if drain {
			name = "drain"
		}
		t.Run(name, func(t *testing.T) {
			f := hold(t)
			denyNextHops(t, f.peer.session, 11, 20)
			f.throughRail(t, drain, func() { require.NoError(t, f.announce(t, f.ownerA, "192.0.2.11", 0)) })
			require.Len(t, f.written(t), 1)
			requireAnnouncedNextHop(t, f.written(t)[0], 30)
			require.Len(t, f.recorded(t, withheldFirst), 3, "a later policy can accept each version")
		})
	}
	t.Run("worker", func(t *testing.T) {
		f := hold(t)
		held := f.written(t)[0]
		denyNextHops(t, f.peer.session, 10, 20)
		f.replayHeld(t, held)
		require.Len(t, f.written(t), 1)
		requireBareWithdrawal(t, deniedField, f.written(t)[0])
		f.peer.giveBackDisplaced(t.Context())
		require.Len(t, f.written(t), 2)
		requireAnnouncedNextHop(t, f.written(t)[1], 30)
	})
}

// TestPartlySentQueuedUnitKeepsWhatWasSent drains a queued command of two routes
// that export policy splits into two messages. The first is sent, and the second
// is too large. Another participant announces the first route too.
//
// VALIDATES: the version that was sent stays with the peer and in the record.
// PREVENTS: the drain ending a version that the peer holds, and sending an older
// participant's route over it.
// Break: answer every route of the batch from withheldRoutes.refused.
func TestPartlySentQueuedUnitKeepsWhatWasSent(t *testing.T) {
	f := newRefusedParticipants(t)
	f.peer.settings.GroupUpdates = true
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	session := f.peer.session
	split := 0
	session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		if len(updatePrefixes(t, body, false)) != 2 {
			return false, nil, nil
		}
		split++
		sec, err := wire.ParseUpdateSections(body)
		require.NoError(t, err)
		attrs := slices.Clone(sec.Attrs(body))
		session.gateExtraBodies = [][]byte{makeUpdateBody(nil, slices.Concat(attrs, communitiesAttr(1100)), []byte{24, 198, 18, 8})}
		return false, makeUpdateBody(nil, attrs, deniedField), nil
	}
	f.throughRail(t, true, func() { require.NoError(t, f.announceBoth(t, "192.0.2.10")) })
	require.Equal(t, 1, split, "setup: the two routes share one UPDATE, which policy splits")
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 10)
	require.Len(t, f.recorded(t, withheldFirst), 2, "both participants' routes stay recorded")
	require.Empty(t, f.recorded(t, withheldSecond), "the refused version ends")
}

// TestQueuedSettlementSparesANewerRoute settles a participant's version as one that a
// drain could not send, after the slot took a route that was sent since the drain began.
// An older participant announces the prefix too.
//
// VALIDATES: nothing is written, and the peer keeps the route.
// PREVENTS: a drain sending an older participant's route over a newer one.
// Break: drop the check of the slot's revision from settleQueuedRoutes.
func TestQueuedSettlementSparesANewerRoute(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	newest := currentMsgID()
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	versions := f.recorded(t, withheldFirst)
	require.Len(t, versions, 2)
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))

	owner := fwdItem{peer: f.peer, session: f.peer.session, originated: true, directOrigin: true}
	f.peer.settleQueuedRoutes(f.peer.session, family.IPv4Unicast, []nlri.NLRI{versions[1].nlriItem}, &owner, newest, false)
	require.Empty(t, f.written(t))
	require.Equal(t, 1, refusedHeldRoutes(f.peer))
}

// TestUpdateWithDeniedAndRefusedRoute replaces two routes by one UPDATE, of which
// export policy denies the first route and makes the second too large to send.
//
// VALIDATES: both held versions are withdrawn. The denied version is recorded,
// because a later policy can accept it, and the refused one is not.
// PREVENTS: a denied route being settled as a refused one, which ends its record.
// Break: return the denied routes from withheldRoutes.refused too. Or return from
// writeUpdateGated at a route-scoped error before settleDenied.
func TestUpdateWithDeniedAndRefusedRoute(t *testing.T) {
	first, second := netip.MustParsePrefix(withheldFirst), netip.MustParsePrefix(withheldSecond)
	for _, drain := range []bool{false, true} {
		name := "command"
		if drain {
			name = "drain"
		}
		t.Run(name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			f.peer.settings.GroupUpdates = true
			require.NoError(t, f.announceBoth(t, "192.0.2.10"))
			require.Equal(t, 2, refusedHeldRoutes(f.peer))
			mixed := 0
			f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
				if len(updatePrefixes(t, body, false)) != 2 {
					return false, nil, nil
				}
				mixed++
				sec, err := wire.ParseUpdateSections(body)
				require.NoError(t, err)
				return false, makeUpdateBody(nil, slices.Concat(sec.Attrs(body), communitiesAttr(1100)), []byte{24, 198, 18, 8}), nil
			}
			f.throughRail(t, drain, func() {
				err := f.announceBoth(t, "192.0.2.11")
				if drain {
					require.NoError(t, err)
					return
				}
				require.Error(t, err, "one route could not be sent")
			})
			require.Equal(t, 1, mixed, "setup: one UPDATE carries the two routes")
			var withdrawn []netip.Prefix
			for _, body := range f.written(t) {
				require.Empty(t, updatePrefixes(t, body, false))
				withdrawn = append(withdrawn, updatePrefixes(t, body, true)...)
			}
			require.ElementsMatch(t, []netip.Prefix{first, second}, withdrawn)
			kept := f.recorded(t, withheldFirst)
			require.Len(t, kept, 1)
			require.True(t, kept[0].withheld, "a policy reload offers it again")
			require.Empty(t, f.recorded(t, withheldSecond))
		})
	}
}

// TestWithdrawVerdictOnAReplayWithoutReceipt repeats a stored route in a write that
// names no receipt, when export policy answers "withdraw".
//
// VALIDATES: nothing is written, and the peer keeps the route it holds, which can be
// another origin's or a newer version.
// PREVENTS: the policy's own withdrawal taking a slot that the write does not name.
// Break: answer false from denialReplaces for a replay without a receipt.
func TestWithdrawVerdictOnAReplayWithoutReceipt(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	body := f.written(t)[0]
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	withdrawNextHops(t, f.peer.session, 10)
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	owner := fwdItem{peer: f.peer, session: f.peer.session, originated: true}
	require.NoError(t, f.peer.session.sendUpdateCounted(t.Context(),
		&message.Update{PathAttributes: sec.Attrs(body), NLRI: sec.NLRI(body)}, nil, bgptypes.ReplayRefresh, &owner, (*Session).writeUpdate))
	require.True(t, owner.denied, "setup: the denial is seen")
	require.Empty(t, f.written(t))
	require.Equal(t, 1, refusedHeldRoutes(f.peer))
}

// TestDeniedPathLeavesTheOtherPath denies a new version of one of two paths of a
// prefix, on a peer that negotiated ADD-PATH.
//
// VALIDATES: RFC 7911 Section 3: the withdrawal names the Path Identifier of the
// denied path, and the peer keeps the other one.
// PREVENTS: a denial of one path taking the prefix, or naming no path.
// Break: drop the Path Identifier from the key in directWithdrawKeyFor.
func TestDeniedPathLeavesTheOtherPath(t *testing.T) {
	f := newRefusedParticipants(t)
	fam := family.IPv4Unicast
	ctx := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{fam: true})
	ctxID, err := bgpctx.Registry.Register(ctx)
	require.NoError(t, err)
	refusedUpdateNegotiate(f.peer, ctx, ctxID, fam, false)
	announce := func(nextHop string, paths ...uint32) {
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		batch := participantBatch(withheldFirst, nextHop, f.ownerA)
		batch.NLRIs = nil
		for _, path := range paths {
			batch.NLRIs = append(batch.NLRIs, ipv4PrefixNLRI(t, withheldFirst, path, true))
		}
		require.NoError(t, f.api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), batch, f.ownerA.Sender()))
	}
	announce("192.0.2.10", 1, 2)
	require.Equal(t, 2, refusedHeldRoutes(f.peer), "setup: the peer holds two paths")
	denyNextHops(t, f.peer.session, 11)
	announce("192.0.2.11", 1)
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, []byte{0, 0, 0, 1, 24, 198, 18, 7}, f.written(t)[0])
	require.Equal(t, 1, refusedHeldRoutes(f.peer))
}

// operatorTakesDefault sends an operator's route into the slot of the default route
// that peer holds.
func operatorTakesDefault(t *testing.T, peer *Peer, conn *recordingConn) {
	t.Helper()
	body := updateBodies(t, conn.written())[0]
	sec, err := wire.ParseUpdateSections(body)
	require.NoError(t, err)
	attrs := slices.Concat(sec.Attrs(body), communitiesAttr(1))
	owner := fwdItem{peer: peer, session: peer.session, originated: true}
	require.NoError(t, peer.session.sendUpdateCounted(t.Context(),
		&message.Update{PathAttributes: attrs, NLRI: []byte{0}}, nil, bgptypes.ReplayNone, &owner, (*Session).writeUpdate))
	require.Equal(t, originSlotOperator, heldDefaultKind(t, peer), "setup: the operator's route holds the slot")
	conn.reset()
}

// TestHandBackLimitIsTheItemsOwn sends the default route to a filled slot, as a
// hand-back does and as a pass over the whole configuration does.
//
// VALIDATES: the item of the hand-back alone is limited to an empty slot.
// PREVENTS: a hand-back that is under way suppressing the default route of a
// refresh, which the peer then drops at the End-of-RR marker.
// Break: judge slotLimit{bounded: true} for any configured item in adjOutWrite.allow.
func TestHandBackLimitIsTheItemsOwn(t *testing.T) {
	peer, conn := defaultOriginatePeer(t)
	operatorTakesDefault(t, peer, conn)
	send := func(slots slotLimit) {
		peer.sendDefaultOriginateRoutesFor(t.Context(), peer.session, peer.negotiated.Load(), false, slots, family.IPv4Unicast)
	}
	send(slotLimit{bounded: true})
	require.Empty(t, updateBodies(t, conn.written()), "the hand-back")
	require.Equal(t, originSlotOperator, heldDefaultKind(t, peer))
	send(slotLimit{})
	require.Len(t, updateBodies(t, conn.written()), 1, "the pass over the configuration")
	require.Equal(t, originSlotDefault, heldDefaultKind(t, peer))
}

// TestSlotLimitStops judges a route recorded under message ID 7.
//
// VALIDATES: the limit stops at a route recorded later than it names, and with
// othersOnly at none that can be a participant's.
// PREVENTS: a limit that stops at an empty slot, or that keeps the route of a
// participant that ended.
// Break: drop othersOnly from slotLimit.stops, or compare with >= there.
func TestSlotLimitStops(t *testing.T) {
	for _, tc := range []struct {
		name  string
		limit slotLimit
		held  originSlotKind
		stops bool
	}{
		{"none", slotLimit{}, originSlotOperator, false},
		{"none names a message", slotLimit{newest: 1}, originSlotOperator, false},
		{"only an empty slot", slotLimit{bounded: true}, originSlotParticipant, true},
		{"recorded later", slotLimit{bounded: true, newest: 6}, originSlotParticipant, true},
		{"recorded then", slotLimit{bounded: true, newest: 7}, originSlotOperator, false},
		{"ended, participant", endedParticipantSlots, originSlotParticipant, false},
		{"ended, no name", endedParticipantSlots, originSlotOther, false},
		{"ended, operator", endedParticipantSlots, originSlotOperator, true},
		{"ended, configured", endedParticipantSlots, originSlotStatic, true},
		{"withdrawn, operator before", slotLimit{bounded: true, newest: 7, othersOnly: true}, originSlotOperator, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.stops, tc.limit.stops(&adjRIBOutRoute{revision: 7, origin: tc.held}))
			require.False(t, tc.limit.stops(nil), "an empty slot")
		})
	}
}

// TestDefaultHandBackLeavesAFilledSlotAlone gives back the default route after an
// operator's route filled the slot that the worker had found empty.
//
// VALIDATES: nothing is written, and the operator's route stays.
// PREVENTS: the limit reaching the static sender and not the default one.
// Break: pass slotLimit{} to sendDefaultOriginateRoutesFor in giveDefaultBack.
func TestDefaultHandBackLeavesAFilledSlotAlone(t *testing.T) {
	peer, conn := defaultOriginatePeer(t)
	operatorTakesDefault(t, peer, conn)
	peer.restoreConfiguredWhere([]nlri.NLRI{ipv4PrefixNLRI(t, "0.0.0.0/0", 0, false)}, slotLimit{bounded: true})
	require.Empty(t, updateBodies(t, conn.written()))
	require.Equal(t, originSlotOperator, heldDefaultKind(t, peer))
}

// TestPolicyRewriteIsToldWithoutAllocation compares an UPDATE with the answer of a
// policy that changed an attribute and withheld no route.
//
// VALIDATES: the routes are the same, in the legacy field and in MP_REACH_NLRI, and
// the comparison allocates nothing. An answer without the route is told apart.
// PREVENTS: an allocation for each UPDATE that export policy rewrites.
// Break: collect the announced sections in a slice in announcesSame.
func TestPolicyRewriteIsToldWithoutAllocation(t *testing.T) {
	for _, tc := range []struct {
		fam        family.Family
		raw, other []byte
	}{
		{family.IPv4Unicast, syncOrderPrefixWire, []byte{24, 203, 0, 113}},
		{family.IPv6Unicast, []byte{32, 0x20, 1, 0xd, 0xb8}, []byte{32, 0x20, 1, 0xd, 0xb9}},
	} {
		t.Run(tc.fam.String(), func(t *testing.T) {
			body := ownershipRailBody(tc.fam, false, tc.raw, 1)
			sec, err := wire.ParseUpdateSections(body)
			require.NoError(t, err)
			update := &message.Update{PathAttributes: sec.Attrs(body), NLRI: sec.NLRI(body)}
			rewritten := ownershipRailBody(tc.fam, false, tc.raw, 2)
			require.True(t, announcesSame(update, rewritten))
			require.False(t, announcesSame(update, ownershipRailBody(tc.fam, false, tc.other, 2)))
			require.Zero(t, testing.AllocsPerRun(100, func() { announcesSame(update, rewritten) }))
		})
	}
}

// TestStaticIndexFollowsTheConfiguredSet looks configured routes up by name.
//
// VALIDATES: a route is found by family, Path Identifier and prefix, the index is
// built once for a set, and a reload that replaces the set replaces the index.
// PREVENTS: a hand-back of a route that the configuration no longer names, and an
// index built for each denied route.
// Break: drop the sameStaticRouteSet comparison from staticIndex.
func TestStaticIndexFollowsTheConfiguredSet(t *testing.T) {
	peer, _ := configuredRefusedPeer(t)
	first, second := ipv4PrefixNLRI(t, withheldFirst, 0, false), ipv4PrefixNLRI(t, withheldSecond, 0, false)
	require.Nil(t, peer.staticIndex().forNLRI(first))
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt(withheldFirst, "192.0.2.252")}
	index := peer.staticIndex()
	require.NotNil(t, index.forNLRI(first))
	require.Nil(t, index.forNLRI(second))
	require.Nil(t, index.forNLRI(ipv4PrefixNLRI(t, withheldFirst, 7, true)), "another path")
	require.Same(t, index, peer.staticIndex())
	peer.settings.StaticRoutes = []StaticRoute{staticRouteAt(withheldSecond, "192.0.2.252")}
	require.Nil(t, peer.staticIndex().forNLRI(first))
	require.NotNil(t, peer.staticIndex().forNLRI(second))
}

// TestForwardBadASPathWithdrawsTheHeldRoute relays a route to an EBGP peer, then a
// version whose AS_PATH declares five ASNs and carries one.
//
// VALIDATES: RFC 4271 Section 9.1.3: the version that the peer holds is withdrawn on
// the wire, on both rails, and one refusal is counted.
// PREVENTS: a replaced route staying with the peer because the new path cannot be
// rewritten for it.
// Break: return without the withdrawal where aspathEdit.Record fails, in
// forwardUpdateCore for "cached" and in reactorForwardRS for "direct".
func TestForwardBadASPathWithdrawsTheHeldRoute(t *testing.T) {
	good := []byte{0x40, 2, 6, 2, 1, 0, 0, 0xfd, 0xe9}
	bad := []byte{0x40, 2, 6, 1, 5, 0, 0, 0xfd, 0xe9}
	for _, rail := range refusedUpdateRails {
		t.Run(rail, func(t *testing.T) {
			f := ownershipRailNew(t, nil)
			fam := family.IPv4Unicast
			// A route server client keeps the MED that names each version here. The
			// peer reads 2-octet AS numbers and the source sends 4-octet ones, so
			// the rail has to parse the path to rewrite it: between two peers of one
			// width it passes a path it need not change (recordComposed).
			f.destination.settings.PeerAS = 65002
			f.destination.settings.RSClient = true
			f.destination.settings.ASOverride = true
			f.destination.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
			ctx := bgpctx.EncodingContextForASN4(false)
			ctxID, err := bgpctx.Registry.Register(ctx)
			require.NoError(t, err)
			refusedUpdateNegotiate(f.destination, ctx, ctxID, fam, false)
			require.False(t, f.destination.forwardFacts().sendASN4, "setup: the peer reads 2-octet AS numbers")

			f.send(t, rail, f.source, f.ctxID, ownershipRailBody(fam, false, syncOrderPrefixWire, 1))
			body := ownershipRailBody(fam, false, syncOrderPrefixWire, 2)
			require.Equal(t, 1, bytes.Count(body, good), "setup: the body carries the path")
			f.send(t, rail, f.source, f.ctxID, bytes.Replace(body, good, bad, 1))
			f.markerWithContext(t, rail, f.ctxID, 90)

			got := refusedUpdateEvents(t, f.conn.written(), ctx, fam, message.MaxMsgLen)
			require.Len(t, got, 2, "the announcement, then its withdrawal: %+v", got)
			require.False(t, got[0].withdraw)
			require.Equal(t, byte(1), got[0].origin)
			require.True(t, got[1].withdraw)
			require.Equal(t, got[0].key, got[1].key)
			require.Equal(t, uint64(1), refusedPathCount(f.destination, forwardASPathFailed))
		})
	}
}
