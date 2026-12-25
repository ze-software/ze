// Related: withheld_owner_test.go -- announceBoth and throughRail
// Related: denied_withdrawn_test.go -- the fixtures of a denied route
// Related: rib_slot_refresh_test.go -- the peer that the reactor answers a refresh for

package reactor

import (
	"context"
	"net/netip"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// takenAtContext runs take at the first Err that the function named at asks for, so
// that a test changes the peer between two steps of that function.
type takenAtContext struct {
	context.Context
	at   string
	take func()
}

func (c *takenAtContext) Err() error {
	if c.take != nil && errCalledFrom(c.at) {
		take := c.take
		c.take = nil
		take()
	}
	return nil
}

// TestPolicyOfferLeavesARouteSentSince accepts a denied route again, and an operator
// announces the prefix after the offer had read the record and before it writes.
//
// VALIDATES: the participant's route is not written, and the operator's stays.
// PREVENTS: a policy reload replacing a route that was sent while it ran.
// Break: pass slotLimit{} to sendDirectOriginEntriesWithin in offerWithheldOrigins.
func TestPolicyOfferLeavesARouteSentSince(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	held := f.written(t)[0]
	denyNextHops(t, f.peer.session, 10)
	f.replayHeld(t, held)
	f.peer.giveBackDisplaced(t.Context())
	require.Zero(t, refusedHeldRoutes(f.peer), "setup: the denied route left the peer")
	f.peer.session.egressRouteFilter = nil

	ctx := &takenAtContext{Context: t.Context(), at: "sendDirectOriginEntriesWithin", take: func() {
		operatorTakes(t, f)
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	}}
	f.peer.offerWithheldOrigins(ctx, f.peer.session)
	require.Nil(t, ctx.take, "setup: the operator's route was sent during the offer")
	require.Empty(t, f.written(t))
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.Equal(t, originSlotOperator, kind)
}

// TestQueuedHandBackLeavesAFilledSlotAlone gives a participant's route back while the
// peer's queue is closed, behind an operator's route that waits for the same slot.
//
// VALIDATES: the drain writes the operator's route alone, and it stays.
// PREVENTS: a hand-back that waited in the queue replacing a route sent before it.
// Break: drop Slots from the peerOp that queueAnnounceBatch builds, or slots from the
// fwdItem that drainAndCloseQueueGate sends.
func TestQueuedHandBackLeavesAFilledSlotAlone(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	held := f.written(t)[0]
	denyNextHops(t, f.peer.session, 10)
	f.replayHeld(t, held)
	require.Zero(t, refusedHeldRoutes(f.peer), "setup: the slot is empty, and its hand-back is owed")
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))

	f.peer.testInitialSync().sendingInitialRoutes.Store(1)
	batch := refusedOriginBatch(0, deniedRoute())
	var output rpc.UpdateRouteOutput
	require.NoError(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
		[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output))
	f.peer.giveBackDisplaced(t.Context())
	f.peer.mu.RLock()
	queued := len(f.peer.opQueue)
	f.peer.mu.RUnlock()
	require.Equal(t, 2, queued, "setup: the hand-back waits behind the operator's route")
	require.Empty(t, f.written(t), "setup: nothing is written before the drain")

	require.False(t, f.peer.drainAndCloseQueueGate(f.peer.testInitialSync(), f.peer.addrString, message.MaxMsgLen))
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 1)
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.Equal(t, originSlotOperator, kind)
}

// newReactorRefreshPeer returns a peer with `rib from disable`, whose refresh the
// reactor answers between BoRR and EoRR.
func newReactorRefreshPeer(t *testing.T) (*Reactor, *Peer, *recordingConn) {
	t.Helper()
	peer, conn := setupRIBFromDisableRefreshPeer(t, "192.0.2.10", true, mustPolicy(t, nil, routepolicy.FinalAccept))
	r := New(&Config{LocalAS: 65000})
	peer.reactor = r
	r.peers[peer.settings.PeerKey()] = peer
	r.SetDeliveryGraph(buildTestRIBFromDisableGraph(t, []*Peer{peer}, map[string]bool{peer.addrString: true}))
	return r, peer, conn
}

// holdRecordedRoutes records prefixes as one participant's routes and sends them.
func holdRecordedRoutes(t *testing.T, r *Reactor, peer *Peer, prefixes ...string) {
	t.Helper()
	lifetime, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	owner, err := plugin.NewSelectedOwner(plugin.SenderOf(keytest.Default("script-x")), lifetime.Done(), nil)
	require.NoError(t, err)
	batch := bgptypes.NLRIBatch{Family: family.IPv4Unicast, NextHop: bgptypes.NewNextHopExplicit(netip.MustParseAddr("192.0.2.99"))}
	for _, prefix := range prefixes {
		batch.NLRIs = append(batch.NLRIs, ipv4PrefixNLRI(t, prefix, 0, false))
	}
	for i, build := range captureDirectOriginBuilds(&batch) {
		require.NotNil(t, build)
		r.directOrigins.record(owner, peer, batch.NLRIs[i], build)
	}
	sent, _, err := peer.sendDirectOriginEntries(t.Context(), peer.session, peer.negotiated.Load(),
		r.directOrigins.snapshotPeer(peer, family.IPv4Unicast), false, bgptypes.ReplayNone)
	require.NoError(t, err)
	require.Equal(t, len(prefixes), sent, "setup: the recorded routes are sent")
}

// refuseSecondOfTwo makes export policy split an UPDATE of the two test routes in
// two messages, of which the second is too large to send. It answers how often it did.
func refuseSecondOfTwo(t *testing.T, session *Session) *int {
	t.Helper()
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
	return &split
}

// TestUnansweredRefreshStaysOpen answers a route refresh while the export filter of
// a held route fails, and then one while it answers.
//
// VALIDATES: RFC 7313 Section 4: "After the speaker completes the re-advertisement
// of the entire Adj-RIB-Out to the peer, it MUST send an EoRR message." The first
// refresh is not complete, so it sends BoRR alone and names the failure. The second
// sends the route between its markers.
// PREVENTS: the peer dropping, at the EoRR, a route that nothing denied.
// Break: send the EoRR whatever errRefreshUnanswered says. For one case alone, drop
// the unanswered check from refreshStaticRoutesWhere,
// refreshDefaultOriginateRoutesWhere or sendDirectOriginEntries.
func TestUnansweredRefreshStaysOpen(t *testing.T) {
	for _, tc := range []struct {
		name string
		hold func(*testing.T, *Reactor, *Peer)
	}{
		{"static", func(t *testing.T, _ *Reactor, peer *Peer) {
			peer.settings.StaticRoutes = []StaticRoute{staticRouteAt(withheldFirst, "192.0.2.252")}
			installed := peer.sendStaticRoutes(peer.session, peer.settings.StaticRoutes, false, 4096)
			require.Len(t, installed, 1)
			peer.staticWire = staticWireSet{session: peer.session, routes: installed}
		}},
		{"default-originate", func(_ *testing.T, _ *Reactor, peer *Peer) {
			peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
			peer.sendDefaultOriginateRoutes(peer.session, peer.negotiated.Load())
		}},
		{"recorded", func(t *testing.T, r *Reactor, peer *Peer) { holdRecordedRoutes(t, r, peer, withheldFirst) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, peer, conn := newReactorRefreshPeer(t)
			tc.hold(t, r, peer)
			require.Equal(t, 1, refusedHeldRoutes(peer), "setup: the peer holds the route")

			session := peer.session
			answers := session.egressRouteFilter
			session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) {
				session.gateFailed = true
				return true, nil, nil
			}
			before := len(conn.written())
			_, _, err := r.ResendDirectAndConfiguredForPeer(t.Context(), peer, session, family.IPv4Unicast)
			require.ErrorIs(t, err, errRefreshUnanswered)
			require.Equal(t, []string{"borr"}, refreshWireLabels(t, conn.written()[before:]))
			require.Equal(t, 1, refusedHeldRoutes(peer), "the peer keeps the route")

			session.egressRouteFilter = answers
			before = len(conn.written())
			_, _, err = r.ResendDirectAndConfiguredForPeer(t.Context(), peer, session, family.IPv4Unicast)
			require.NoError(t, err)
			require.Equal(t, []string{"borr", "route", "eorr"}, refreshWireLabels(t, conn.written()[before:]))
		})
	}
}

// TestRefreshRepeatsOnlyWhatDidNotLeave refreshes two recorded routes that share one
// UPDATE, of which export policy makes the second too large to send beside the first.
//
// VALIDATES: the first route is sent once, and the second alone is sent again.
// PREVENTS: a route that left with a refused one being sent twice in one refresh.
// Break: send each route of the UPDATE alone in sendDirectOriginEntries, without
// asking which of them the writer named.
func TestRefreshRepeatsOnlyWhatDidNotLeave(t *testing.T) {
	r, peer, conn := newReactorRefreshPeer(t)
	peer.settings.GroupUpdates = true
	holdRecordedRoutes(t, r, peer, withheldFirst, withheldSecond)
	split := refuseSecondOfTwo(t, peer.session)
	before := len(conn.written())
	_, _, err := r.ResendDirectAndConfiguredForPeer(t.Context(), peer, peer.session, family.IPv4Unicast)
	require.NoError(t, err)
	require.Equal(t, 1, *split, "setup: the two routes share one UPDATE")
	require.Equal(t, []string{"borr", "route", "route", "eorr"}, refreshWireLabels(t, conn.written()[before:]))
	bodies := updateBodies(t, conn.written()[before:])
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix(withheldFirst)}, updatePrefixes(t, bodies[0], false))
	require.Equal(t, []netip.Prefix{netip.MustParsePrefix(withheldSecond)}, updatePrefixes(t, bodies[1], false))
}

// TestRefusedPartOfAStaticGroup sends two configured routes in one UPDATE, of which
// the second cannot be sent.
//
// VALIDATES: the first is recorded as sent and the second is not.
// PREVENTS: a reload withdrawing a configured route the peer never held, or leaving
// one that it does hold.
// Break: drop withheldRefused from sendStaticRoutesGroupedWithNextHops.
func TestRefusedPartOfAStaticGroup(t *testing.T) {
	peer, conn := configuredRefusedPeer(t)
	split := refuseSecondOfTwo(t, peer.session)
	routes := []StaticRoute{staticRouteAt(withheldFirst, "192.0.2.252"), staticRouteAt(withheldSecond, "192.0.2.252")}
	sent := peer.sendStaticRoutes(peer.session, routes, true, 4096)
	require.Equal(t, 1, *split, "setup: the two routes share one UPDATE")
	require.Len(t, sent, 1)
	require.Equal(t, routes[0].Prefix, sent[0].Prefix)
	bodies := updateBodies(t, conn.written())
	require.Len(t, bodies, 1)
	requireAnnouncedNextHop(t, bodies[0], 252)
}

// TestStaticGroupGoesOnPastARouteThatDoesNotFit sends a group of configured routes
// whose attributes leave three octets for NLRI in each message, so that a /16 fits
// and a longer prefix does not.
//
// VALIDATES: each /16 is sent and recorded, whether it stands before, between or
// behind the routes that do not fit, and those are neither sent nor recorded.
// PREVENTS: one prefix that does not fit keeping the rest of its group from the peer,
// and a route that fits being refused in place of the one the builder stopped at.
// Break: end the loop of sendStaticRoutesGroupedWithNextHops at the first error. Or
// refuse the first route of the failed chunk in refuseUnfitStatics.
func TestStaticGroupGoesOnPastARouteThatDoesNotFit(t *testing.T) {
	probe, probeConn := configuredRefusedPeer(t)
	require.Len(t, probe.sendStaticRoutes(probe.session, []StaticRoute{staticRouteAt("10.1.0.0/16", "192.0.2.252")}, false, 4096), 1)
	frame := bgpFrames(t, probeConn.written())
	require.Len(t, frame, 1, "setup: one UPDATE, whose NLRI has three octets")
	maxSize := len(frame[0])

	peer, conn := configuredRefusedPeer(t)
	var routes []StaticRoute
	for _, prefix := range []string{"10.1.0.0/16", withheldFirst, "10.2.0.0/16", "192.0.2.77/32", "10.3.0.0/16"} {
		routes = append(routes, staticRouteAt(prefix, "192.0.2.252"))
	}
	fit := []netip.Prefix{routes[0].Prefix, routes[2].Prefix, routes[4].Prefix}
	var recorded, announced []netip.Prefix
	for _, route := range peer.sendStaticRoutes(peer.session, routes, true, maxSize) {
		recorded = append(recorded, route.Prefix)
	}
	for _, body := range updateBodies(t, conn.written()) {
		announced = append(announced, updatePrefixes(t, body, false)...)
	}
	require.ElementsMatch(t, fit, recorded)
	require.ElementsMatch(t, fit, announced, "each route that fits is sent once")
}

// TestRefusedPartOfAUnitSparesAHeldRoute announces two routes that the peer holds
// already. Export policy leaves the first as it is, and makes the second too large.
//
// VALIDATES: the held version of the second alone is withdrawn, by a command, which
// answers the error, and by the queue drain.
// PREVENTS: a rail withdrawing a route because it shared an UPDATE with a refused
// one: the writer writes nothing for a held route, so its slot is not newer.
// Break: settle every route of the unit that was not denied, in announceBatchToPeers
// for the command and in sendQueuedUnit for the drain.
func TestRefusedPartOfAUnitSparesAHeldRoute(t *testing.T) {
	for _, drain := range []bool{false, true} {
		name := "command"
		if drain {
			name = "drain"
		}
		t.Run(name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			f.peer.settings.GroupUpdates = true
			f.throughRail(t, drain, func() { require.NoError(t, f.announceBoth(t, "192.0.2.10")) })
			require.Equal(t, 2, refusedHeldRoutes(f.peer), "setup: the peer holds both routes")
			split := refuseSecondOfTwo(t, f.peer.session)
			f.throughRail(t, drain, func() {
				err := f.announceBoth(t, "192.0.2.10")
				if drain {
					require.NoError(t, err)
					return
				}
				require.Error(t, err, "one route could not be sent")
			})
			require.Equal(t, 1, *split, "setup: the two routes share one UPDATE")
			require.Len(t, f.written(t), 1)
			requireBareWithdrawal(t, []byte{24, 198, 18, 8}, f.written(t)[0])
			require.Equal(t, 1, refusedHeldRoutes(f.peer))
		})
	}
}

// TestParticipantExitSparesTheSlotsNewOwner ends a participant whose route another
// origin has replaced on the peer since.
//
// VALIDATES: the operator's route and the configured one stay, whether the exit is
// written directly or waits in the queue, and whether or not another participant
// still announces the prefix. The record of the participant that ended goes.
// PREVENTS: a program that exits taking an operator's route from the peer.
// Break: drop endsParticipant from sendQueuedWithdrawalRun for "queued", and from
// initBatchOwner for "taken after the look". Two checks spare the slot in "operator" and
// "survivor", so those fail when both go: the replacedOnWire check of
// endDirectOriginOwner, with endsParticipant in initBatchOwner for "operator", and with
// othersOnly in slotLimit.stops for "survivor".
func TestParticipantExitSparesTheSlotsNewOwner(t *testing.T) {
	exit := func(t *testing.T, f *refusedParticipants) {
		f.stopB()
		require.NoError(t, f.api.EndOriginOwner(t.Context(), f.ownerB))
	}
	for _, tc := range []struct {
		name     string
		survivor bool
		take     func(*testing.T, *refusedParticipants)
		end      func(*testing.T, *refusedParticipants)
		kind     originSlotKind
		left     int
	}{
		{"operator", false, operatorTakes, exit, originSlotOperator, 0},
		{"configured", false, func(t *testing.T, f *refusedParticipants) { f.sendConfigured(t) }, exit, originSlotStatic, 0},
		{"survivor", true, operatorTakes, exit, originSlotOperator, 1},
		{"queued", false, operatorTakes, func(t *testing.T, f *refusedParticipants) {
			f.throughRail(t, true, func() { exit(t, f) })
		}, originSlotOperator, 0},
		{"taken after the look", false, operatorTakes, func(t *testing.T, f *refusedParticipants) {
			f.api.r.directOrigins.endOwner(f.ownerB, false)
			_, err := f.api.withdrawDirectOrigin(withParticipantEnd(t.Context()), f.peer, family.IPv4Unicast, deniedRoute())
			require.NoError(t, err)
		}, originSlotOperator, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			if tc.survivor {
				require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			}
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
			tc.take(t, f)
			f.bodiesBefore = len(updateBodies(t, f.conn.written()))
			tc.end(t, f)
			require.Empty(t, f.written(t))
			kind, revision := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
			require.NotZero(t, revision, "the peer keeps the route")
			require.Equal(t, tc.kind, kind)
			require.Len(t, f.recorded(t, withheldFirst), tc.left)
		})
	}
}

// TestParticipantExitWithdrawsAFallbackRoute ends a participant whose route went to a
// peer in place of the RIB's rail, so that its slot does not name a participant.
//
// VALIDATES: the route is withdrawn.
// PREVENTS: the peer keeping the route of a program that is gone.
// Break: answer true for originSlotOther in replacedParticipant.
func TestParticipantExitWithdrawsAFallbackRoute(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	key, ok := directWithdrawKeyFor(f.peer, family.IPv4Unicast, deniedRoute())
	require.True(t, ok)
	f.peer.adjOut.mu.Lock()
	f.peer.adjOut.routes[key].origin = originSlotOther // As recordOrigin does for legacyOriginFallback.
	f.peer.adjOut.mu.Unlock()
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	f.stopB()
	require.NoError(t, f.api.EndOriginOwner(t.Context(), f.ownerB))
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, deniedField, f.written(t)[0])
	require.Zero(t, refusedHeldRoutes(f.peer))
}

// TestASZeroFromPolicySparesAnotherOrigin announces a participant's route over a
// configured one, and export policy puts AS zero in its AS_PATH.
//
// VALIDATES: RFC 7607 Section 2 forbids sending the route, and the configured route
// that holds the slot stays.
// PREVENTS: the writer withdrawing a route of another origin that still stands.
// Break: drop the noteForbidden call from writeASZeroAsWithdrawal.
func TestASZeroFromPolicySparesAnotherOrigin(t *testing.T) {
	f := newRefusedParticipants(t)
	f.sendConfigured(t)
	zeroed := 0
	f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		if !bodyIsReachable(body) {
			return false, nil, nil
		}
		hop, found := bodyPathAttr(t, body, 3)
		if !found || hop[3] != 10 {
			return false, nil, nil
		}
		changed := slices.Clone(body)
		path, found := bodyPathAttr(t, changed, 2)
		require.True(t, found)
		require.Greater(t, len(path), 2, "setup: the AS_PATH names an AS")
		clear(path[2:]) // The segment type and its count stay.
		zeroed++
		return false, changed, nil
	}
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	require.Equal(t, 1, zeroed, "setup: policy rewrote the AS_PATH")
	require.Empty(t, f.written(t))
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.Equal(t, originSlotStatic, kind)
}

// TestDefaultRouteSharesItsSlotWhateverItsIdentifier retires a default route that
// carries Path Identifier 7 on a session without ADD-PATH.
//
// VALIDATES: such a route takes the slot of the default-originate route, because its
// identifier is not sent (RFC 7911 Section 3). So that route is given back.
// PREVENTS: the peer losing the default route that the configuration announces.
// Break: compare the identifier with 0 in originatesDefault, giveDefaultBackFor or
// restoreConfiguredOrigin.
func TestDefaultRouteSharesItsSlotWhateverItsIdentifier(t *testing.T) {
	requireGivenBack := func(t *testing.T, conn *recordingConn) {
		t.Helper()
		bodies := updateBodies(t, conn.written())
		require.Len(t, bodies, 1)
		requireNextHop(t, bodies[0], "10.0.0.1")
	}
	t.Run("withdrawn", func(t *testing.T) {
		peer, conn := defaultOriginatePeer(t)
		sendDirectRoute(t, peer, []byte{0})
		conn.reset()
		require.Empty(t, peer.restoreConfigured([]nlri.NLRI{ipv4PrefixNLRI(t, "0.0.0.0/0", 7, true)}))
		requireGivenBack(t, conn)
	})
	t.Run("retired by the RIB", func(t *testing.T) {
		peer, conn := defaultOriginatePeer(t)
		sendDirectRoute(t, peer, []byte{0})
		conn.reset()
		identity, err := newOriginIdentity(family.IPv4Unicast, []byte{0}, 7, true)
		require.NoError(t, err)
		peer.restoreConfiguredOrigin(&originBuildValue{originIdentity: identity})
		requireGivenBack(t, conn)
	})
	t.Run("configured", func(t *testing.T) {
		peer, conn := configuredRefusedPeer(t)
		peer.settings.LocalAddress = netip.MustParseAddr("10.0.0.1")
		peer.runInitialSyncNow()
		peer.settings.DefaultOriginate = map[string]bool{"ipv4/unicast": true}
		conn.reset()
		route := staticRouteAt("0.0.0.0/0", "192.0.2.252")
		route.PathID = 7
		peer.staticMu.Lock()
		peer.giveDefaultBackFor(peer.session, peer.negotiated.Load(), []StaticRoute{route})
		peer.staticMu.Unlock()
		requireGivenBack(t, conn)
	})
}
