// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// Related: withheld_walk_test.go -- the order in which each rail offers the recorded versions
// Related: withheld_owner_test.go -- throughRail and recorded

package reactor

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	routepolicy "github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestReview4FinalRejectThenAccept applies an export policy whose final is reject, and
// then one whose final is accept, to a peer that holds a participant's route.
//
// VALIDATES: the reject withdraws the route and marks its version, and the accept sends
// it again, also when the participant ended and its route was kept.
// PREVENTS: a participant's route that is lost until the program announces it again,
// because no RIB holds it.
// Break: Fails when reconcileExportFinalKinds does not call markPeer. "kept" also fails
// when policyWithdrawalFrom answers false.
func TestReview4FinalRejectThenAccept(t *testing.T) {
	for _, kept := range []bool{false, true} {
		name := "announced"
		if kept {
			name = "kept"
		}
		t.Run(name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			f.peer.settings.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.10", 0))
			require.Len(t, f.written(t), 1)
			if kept {
				require.Empty(t, f.api.r.directOrigins.endOwner(f.ownerB, true))
			}

			reject := f.peer.settingsSnapshot()
			reject.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalReject)
			mustApplyHotSwappableSettings(t, f.peer, reject, hotSwappableSettings)
			require.Zero(t, refusedHeldRoutes(f.peer), "setup: the reject withdraws the route")
			versions := f.recorded(t, withheldFirst)
			require.Len(t, versions, 1)
			require.True(t, versions[0].withheld)

			f.bodiesBefore = len(updateBodies(t, f.conn.written()))
			accept := f.peer.settingsSnapshot()
			accept.ExportPolicy = mustPolicy(t, nil, routepolicy.FinalAccept)
			mustApplyHotSwappableSettings(t, f.peer, accept, hotSwappableSettings)
			f.api.r.reconcilePeerExportPolicy(t.Context(), f.peer, f.peer.session)
			require.Len(t, f.written(t), 1)
			requireAnnouncedNextHop(t, f.written(t)[0], 10)
		})
	}
}

// TestReview4UnansweredAtSessionUp replays a recorded route on a new session while the
// export filter does not answer, and then reloads the policy.
//
// VALIDATES: the peer holds nothing, so the version is marked, and the reload sends it.
// PREVENTS: a route missing for the whole session because a filter failed once.
// Break: Fails when account marks an unanswered version only where it had a mark.
func TestReview4UnansweredAtSessionUp(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	session := f.peer.session
	f.peer.adjOut.reset()
	session.egressRouteFilter = func([]byte) (bool, []byte, [][]byte) {
		session.gateFailed = true
		return true, nil, nil
	}
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	entries := f.api.r.directOrigins.snapshotPeer(f.peer, family.IPv4Unicast)
	_, _, err := f.peer.sendDirectOriginEntries(t.Context(), session, f.peer.negotiated.Load(), entries, false, bgptypes.ReplayNone)
	require.NoError(t, err)
	require.Empty(t, f.written(t), "setup: nothing was sent")

	session.egressRouteFilter = nil
	f.api.r.reconcilePeerExportPolicy(t.Context(), f.peer, session)
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 10)
}

// TestReview4QueuedOperatorRouteGivesWay denies an operator's replacement in the drain
// of a peer that holds the operator's first route, while a participant announces the
// same prefix.
//
// VALIDATES: the participant's route takes the slot. Where that one is denied too, the
// operator's first route is withdrawn.
// PREVENTS: the peer keeping an operator's route that export policy denies, or losing
// a prefix that a participant still announces.
// Break: Fails when settleQueuedRoutes walks only for a participant's route
// ("accepted"), or treats no slot as lostFirst ("denied").
func TestReview4QueuedOperatorRouteGivesWay(t *testing.T) {
	for _, denied := range []bool{false, true} {
		name := "accepted"
		if denied {
			name = "denied"
		}
		t.Run(name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
			operatorTakes(t, f)
			if denied {
				denyNextHops(t, f.peer.session, walkOperator, 20)
			} else {
				denyNextHops(t, f.peer.session, walkOperator)
			}
			f.bodiesBefore = len(updateBodies(t, f.conn.written()))
			f.throughRail(t, true, func() {
				batch := refusedOriginBatch(0, deniedRoute())
				var output rpc.UpdateRouteOutput
				require.NoError(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
					[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output))
			})
			require.Len(t, f.written(t), 1)
			if denied {
				requireBareWithdrawal(t, []byte{24, 198, 18, 7}, f.written(t)[0])
				require.Zero(t, refusedHeldRoutes(f.peer))
				return
			}
			requireAnnouncedNextHop(t, f.written(t)[0], 20)
		})
	}
}

// TestReview4IdenticalRouteTakesTheSlot announces one route twice with the same bytes,
// once as the operator and once as a participant, and ends the participant.
//
// VALIDATES: the second announcement writes nothing, and the slot is the operator's in
// either order. The end of the participant writes nothing, and the peer keeps the route
// that the operator still announces.
// PREVENTS: an exit withdrawing a route that the operator announces.
// Break: "operator last" fails when allow records the origin of an identical route only
// where no direct route holds the slot. "participant last" fails when allow does not ask
// repeatsOperator.
func TestReview4IdenticalRouteTakesTheSlot(t *testing.T) {
	for _, operatorLast := range []bool{true, false} {
		name := "participant last"
		if operatorLast {
			name = "operator last"
		}
		t.Run(name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			operator := func() {
				batch := participantBatch(withheldFirst, "192.0.2.20", f.ownerB)
				batch.OriginOwner = plugin.SelectedOwner{}
				require.NoError(t, f.api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), batch, plugin.OperatorSender()))
			}
			if operatorLast {
				require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
				operator()
			} else {
				operator()
				require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
			}
			bodies := updateBodies(t, f.conn.written())
			require.Len(t, bodies, 1, "setup: the second announcement repeats the first")
			kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
			require.Equal(t, originSlotOperator, kind)

			require.Empty(t, f.endB(t))
			require.Equal(t, 1, refusedHeldRoutes(f.peer))
		})
	}
}

// TestReview4SettlementOutlivesTheCommand ends the context of a command while export
// policy judges its route, and that of a withdrawal before it begins.
//
// VALIDATES: the older participant's route still takes the slot of the version that the
// peer cannot have any more.
// PREVENTS: a command that runs out of time leaving a stale route with the peer, which
// no later write takes back.
// Break: Fails when settleContext returns ctx itself. "refused" also fails when
// announceBatchToPeers settles only an error that names the route.
func TestReview4SettlementOutlivesTheCommand(t *testing.T) {
	hold := func(t *testing.T) *refusedParticipants {
		t.Helper()
		f := newRefusedParticipants(t)
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		return f
	}
	for _, refused := range []bool{false, true} {
		name := "denied"
		if refused {
			name = "refused"
		}
		t.Run(name, func(t *testing.T) {
			f := hold(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
				if !bodyIsReachable(body) {
					return false, nil, nil
				}
				hop, found := bodyPathAttr(t, body, 3)
				require.True(t, found)
				if hop[3] != 21 {
					return false, nil, nil
				}
				cancel()
				if !refused {
					return true, nil, nil
				}
				sec, err := wire.ParseUpdateSections(body)
				require.NoError(t, err)
				return false, makeUpdateBody(nil, slices.Concat(sec.Attrs(body), communitiesAttr(refusedAtBuild)), slices.Clone(sec.NLRI(body))), nil
			}
			batch := participantBatch(withheldFirst, "192.0.2.21", f.ownerB)
			require.Error(t, f.api.AnnounceNLRIBatch(ctx, selector.ParseDefault(f.peer.addrString), batch, f.ownerB.Sender()))
			require.Len(t, f.written(t), 1)
			requireAnnouncedNextHop(t, f.written(t)[0], 10)
		})
	}
	t.Run("withdrawal", func(t *testing.T) {
		f := hold(t)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		batch := participantBatch(withheldFirst, "192.0.2.20", f.ownerB)
		var output rpc.UpdateRouteOutput
		require.NoError(t, f.api.withdrawDirectWithOwnership(ctx, []*Peer{f.peer}, &batch, f.ownerB.Sender(), &output))
		require.Len(t, f.written(t), 1)
		requireAnnouncedNextHop(t, f.written(t)[0], 10)
	})
}
