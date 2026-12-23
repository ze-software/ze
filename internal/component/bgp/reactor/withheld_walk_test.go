// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc4271.md -- Section 9.1.3, a route excluded from an Adj-RIB-Out
// Related: withheld_owner_test.go -- newThreeParticipants, throughRail and replayHeld
// Related: withheld_rails_test.go -- the order of sends that race
// Related: denied_withdrawn_test.go -- the fixtures of a denied route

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
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// The last octet of the next hop that each version in the walk tests has.
const (
	walkOperator   = 1
	walkTop        = 10 // The newest participant's version, which the rail loses.
	walkTopChanged = 11 // Its next version, where the rail is an announcement.
	walkMiddle     = 20
	walkOldest     = 30
	walkConfigured = 252
)

// walkVerdict is what happens to a version when it is offered.
type walkVerdict uint8

const (
	walkSent walkVerdict = iota
	walkDenied
	walkRefused
	walkUnanswered
)

// walkTest is a peer to which three participants announce one route: script-c first,
// then script-a, then script-b, whose version is the one that the rail loses.
type walkTest struct {
	*refusedParticipants
	oldest   plugin.SelectedOwner
	verdicts map[byte]walkVerdict
}

// install makes export policy give each version the verdict of its next hop.
func (w *walkTest) install(t *testing.T) {
	t.Helper()
	session := w.peer.session
	session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		if !bodyIsReachable(body) {
			return false, nil, nil
		}
		hop, found := bodyPathAttr(t, body, 3)
		if !found {
			return false, nil, nil
		}
		switch w.verdicts[hop[3]] {
		case walkDenied:
			return true, nil, nil
		case walkUnanswered:
			session.gateFailed = true
			return true, nil, nil
		case walkRefused:
			sec, err := wire.ParseUpdateSections(body)
			require.NoError(t, err)
			return false, makeUpdateBody(nil, slices.Concat(sec.Attrs(body), communitiesAttr(1100)), slices.Clone(sec.NLRI(body))), nil
		case walkSent:
		}
		return false, nil, nil
	}
}

// holds returns the last octet of the next hop that a peer holds for the test's
// prefix after bodies, when it held held before them. Zero is no route.
func (w *walkTest) holds(t *testing.T, held byte, bodies [][]byte) byte {
	t.Helper()
	prefix := netip.MustParsePrefix(withheldFirst)
	for _, body := range bodies {
		if slices.Contains(updatePrefixes(t, body, true), prefix) {
			held = 0
			continue
		}
		require.Contains(t, updatePrefixes(t, body, false), prefix)
		hop, found := bodyPathAttr(t, body, 3)
		require.True(t, found)
		held = hop[3]
	}
	return held
}

// walkRail is one way for the newest version to be lost.
type walkRail struct {
	name string
	// holdsTop says that the peer holds the newest participant's version first.
	holdsTop bool
	// topRecorded says that the lost version stays in the record.
	topRecorded bool
	// newSession says that the peer holds nothing when the rail begins.
	newSession bool
	lose       func(*testing.T, *walkTest)
}

// sendOperator sends the operator's version. Its error is the refusal of a version
// that was offered in its place, which the caller judges by what the peer holds.
func (w *walkTest) sendOperator(t *testing.T) error {
	t.Helper()
	batch := refusedOriginBatch(0, deniedRoute())
	var output rpc.UpdateRouteOutput
	return w.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{w.peer}, &batch, plugin.OperatorSender(),
		[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output)
}

func walkRails() []walkRail {
	return []walkRail{
		{name: "participant command", holdsTop: true, topRecorded: true, lose: func(t *testing.T, w *walkTest) {
			if err := w.announce(t, w.ownerB, "192.0.2.11", 0); err != nil {
				require.Equal(t, walkRefused, w.verdicts[walkMiddle], "only a refusal is an error: %v", err)
			}
		}},
		{name: "operator command", lose: func(t *testing.T, w *walkTest) {
			if err := w.sendOperator(t); err != nil {
				require.Equal(t, walkRefused, w.verdicts[walkMiddle], "only a refusal is an error: %v", err)
			}
		}},
		{name: "queue drain", holdsTop: true, topRecorded: true, lose: func(t *testing.T, w *walkTest) {
			w.throughRail(t, true, func() { require.NoError(t, w.announce(t, w.ownerB, "192.0.2.11", 0)) })
		}},
		{name: "operator queue drain", lose: func(t *testing.T, w *walkTest) {
			w.bodiesBefore = len(updateBodies(t, w.conn.written()))
			w.throughRail(t, true, func() { require.NoError(t, w.sendOperator(t)) })
		}},
		{name: "refresh", holdsTop: true, topRecorded: true, lose: func(t *testing.T, w *walkTest) {
			refreshEntries(t, w.refusedParticipants)
		}},
		{name: "session up", holdsTop: true, topRecorded: true, newSession: true, lose: func(t *testing.T, w *walkTest) {
			w.peer.adjOut.reset()
			entries := w.api.r.directOrigins.snapshotPeer(w.peer, family.IPv4Unicast)
			_, _, err := w.peer.sendDirectOriginEntries(t.Context(), w.peer.session, w.peer.negotiated.Load(), entries, false, bgptypes.ReplayNone)
			require.NoError(t, err)
		}},
		{name: "policy reload", topRecorded: true, lose: func(t *testing.T, w *walkTest) {
			w.api.r.reconcilePeerExportPolicy(t.Context(), w.peer, w.peer.session)
		}},
		{name: "readvertise worker", holdsTop: true, topRecorded: true, lose: func(t *testing.T, w *walkTest) {
			bodies := updateBodies(t, w.conn.written())
			w.replayHeld(t, bodies[len(bodies)-1])
			require.Zero(t, refusedHeldRoutes(w.peer), "setup: the denied replay empties the slot")
			require.True(t, w.recordOf(t, w.ownerB).withheld, "the version is marked before the worker runs")
		}},
		{name: "withdrawal", holdsTop: true, lose: func(t *testing.T, w *walkTest) {
			batch := participantBatch(withheldFirst, "192.0.2.10", w.ownerB)
			var output rpc.UpdateRouteOutput
			err := w.api.withdrawDirectWithOwnership(t.Context(), []*Peer{w.peer}, &batch, w.ownerB.Sender(), &output)
			if err != nil {
				require.Equal(t, walkRefused, w.verdicts[walkMiddle], "only a refusal is an error: %v", err)
			}
		}},
		{name: "participant exit", holdsTop: true, lose: func(t *testing.T, w *walkTest) {
			w.stopB()
			if err := w.api.EndOriginOwner(t.Context(), w.ownerB); err != nil {
				require.Equal(t, walkRefused, w.verdicts[walkMiddle], "only a refusal is an error: %v", err)
			}
		}},
	}
}

// recordOf returns the version that owner keeps recorded, nil for none.
func (w *walkTest) recordOf(t *testing.T, owner plugin.SelectedOwner) *directOriginContribution {
	t.Helper()
	for _, version := range w.recorded(t, withheldFirst) {
		if version.owner.SameIncarnation(owner) {
			return version
		}
	}
	return nil
}

// TestEachRailSendsTheNextRouteThatMayGo loses the newest version of a route on each
// rail, and gives the versions behind it each verdict. It then accepts every version
// in one policy reload.
//
// VALIDATES: RFC 4271 Section 9.1.3: "If a route in Loc-RIB is excluded from a
// particular Adj-RIB-Out, the previously advertised route in that Adj-RIB-Out MUST
// be withdrawn from service by means of an UPDATE message (see 9.2)." The peer is left
// with the newest participant's version that it may have, else with the configured
// route, else with none. Each recorded version that it was not sent is marked, and no
// other is. The reload sends the newest marked one.
// PREVENTS: a rail that leaves a stale route with the peer, or that forgets a version
// which a later policy accepts.
// Break: answer true from offerBehind for a denied version. For the refresh, the
// session up and the reload, drop standsIn from settleWithheldEntries, which fails
// "unanswered". For the marks, drop the noteWithheld call that follows the send in
// offerVersion.
func TestEachRailSendsTheNextRouteThatMayGo(t *testing.T) {
	for _, row := range []struct {
		name       string
		middle     walkVerdict
		oldest     walkVerdict
		configured bool
		left       byte
	}{
		{name: "sent", middle: walkSent, left: walkMiddle},
		{name: "denied", middle: walkDenied, left: walkOldest},
		{name: "refused", middle: walkRefused, left: walkOldest},
		{name: "unanswered", middle: walkUnanswered, left: walkOldest},
		{name: "nobody", middle: walkDenied, oldest: walkDenied, left: 0},
		{name: "configured", middle: walkDenied, oldest: walkDenied, configured: true, left: walkConfigured},
	} {
		for _, rail := range walkRails() {
			t.Run(row.name+"/"+rail.name, func(t *testing.T) {
				participants, oldest := newThreeParticipants(t)
				w := &walkTest{refusedParticipants: participants, oldest: oldest, verdicts: map[byte]walkVerdict{}}
				if row.configured {
					w.sendConfigured(t)
				}
				require.NoError(t, w.announce(t, w.oldest, "192.0.2.30", 0))
				require.NoError(t, w.announce(t, w.ownerA, "192.0.2.20", 0))
				held := byte(walkMiddle)
				switch {
				case rail.holdsTop:
					require.NoError(t, w.announce(t, w.ownerB, "192.0.2.10", 0))
					held = walkTop
				case rail.topRecorded:
					w.verdicts[walkTop] = walkDenied
					w.install(t)
					require.NoError(t, w.announce(t, w.ownerB, "192.0.2.10", 0))
					require.True(t, w.recordOf(t, w.ownerB).withheld, "setup: the denied version is recorded")
				default:
					require.NoError(t, w.sendOperator(t))
					held = walkOperator
				}
				before := updateBodies(t, w.conn.written())
				require.Equal(t, held, w.holds(t, 0, before), "setup")
				if rail.newSession {
					held = 0
				}

				w.verdicts[walkOperator], w.verdicts[walkTop], w.verdicts[walkTopChanged] = walkDenied, walkDenied, walkDenied
				w.verdicts[walkMiddle], w.verdicts[walkOldest] = row.middle, row.oldest
				w.install(t)
				rail.lose(t, w)
				w.peer.giveBackDisplaced(t.Context())

				bodies := updateBodies(t, w.conn.written())
				require.Equal(t, row.left, w.holds(t, held, bodies[len(before):]))
				kind, revision := w.peer.heldSlot(w.peer.session, family.IPv4Unicast, deniedRoute())
				require.Equal(t, row.left != 0, revision != 0, "the slot says what the peer holds")
				if row.left == walkConfigured {
					require.Equal(t, originSlotStatic, kind)
				}
				if row.left == walkMiddle || row.left == walkOldest {
					require.Equal(t, originSlotParticipant, kind)
				}

				top := w.recordOf(t, w.ownerB)
				require.Equal(t, rail.topRecorded, top != nil, "the record of the version that was lost")
				if top != nil {
					require.True(t, top.withheld, "the lost version is marked")
				}
				require.Equal(t, row.middle != walkSent, w.recordOf(t, w.ownerA).withheld, "the mark of the version behind")
				require.Equal(t, row.oldest != walkSent, w.recordOf(t, w.oldest).withheld, "the mark of the oldest version")

				w.peer.session.egressRouteFilter = nil
				w.api.r.reconcilePeerExportPolicy(t.Context(), w.peer, w.peer.session)
				after := updateBodies(t, w.conn.written())
				last := w.holds(t, row.left, after[len(bodies):])
				if top == nil {
					require.Equal(t, byte(walkMiddle), last)
					return
				}
				require.Contains(t, []byte{walkTop, walkTopChanged}, last)
				require.False(t, top.withheld, "the version that was sent has no mark")
			})
		}
	}
}

// TestLostRouteIsOfferedBeforeTheWorkerRuns denies the route that a peer holds, and
// accepts it again in a policy reload that runs before the readvertise worker.
//
// VALIDATES: the reload sends the route, and the worker then writes nothing.
// PREVENTS: the reload finding no mark, and the worker then sending an older
// participant's route that nothing replaces.
// Break: drop the markGivenBack call from noteGiveBack.
func TestLostRouteIsOfferedBeforeTheWorkerRuns(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	held := f.written(t)[0]
	denyNextHops(t, f.peer.session, 10)
	f.replayHeld(t, held)
	require.Zero(t, refusedHeldRoutes(f.peer), "setup: the denied route left the peer")

	f.peer.session.egressRouteFilter = nil
	f.api.r.reconcilePeerExportPolicy(t.Context(), f.peer, f.peer.session)
	f.peer.giveBackDisplaced(t.Context())
	require.Len(t, f.written(t), 2)
	requireAnnouncedNextHop(t, f.written(t)[1], 10)
}

// TestNewerQueuedVersionOwnsTheSlot drains a denied version of one participant with a
// newer one of another behind it in the queue.
//
// VALIDATES: the newer version alone is written.
// PREVENTS: the prefix being withdrawn although a version that is on its way replaces
// the route.
// Break: drop the check of a newer version without a mark from directOriginTable.behind.
func TestNewerQueuedVersionOwnsTheSlot(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	denyNextHops(t, f.peer.session, 21)
	f.throughRail(t, true, func() {
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.21", 0))
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	})
	require.Len(t, f.written(t), 1)
	requireAnnouncedNextHop(t, f.written(t)[0], 10)
}

// endedAtContext ends when the function named at asks for its error the third time,
// so that a pass over two recorded routes stops between them. With inSend it ends
// after the second time, inside the send of the first route.
type endedAtContext struct {
	context.Context
	at     string
	inSend bool
	asked  int
}

func (c *endedAtContext) Err() error {
	if errCalledFrom(c.at) {
		c.asked++
		if c.asked <= 2 {
			return nil
		}
	}
	if c.asked > 2 || (c.inSend && c.asked == 2) {
		return context.DeadlineExceeded
	}
	return nil
}

// TestEndedOfferKeepsTheMarks ends a policy reload while it offers two withheld routes
// again: after the first was sent, or inside its send.
//
// VALIDATES: a route that was sent has no mark. One that was not keeps its mark, and
// the next reload sends it.
// PREVENTS: a reload that ran out of time forgetting a route that it did not send.
// Break: drop the abandon calls from sendDirectOriginEntriesWithin for "in the send".
// Call clearWithheld for every entry before the first send for "between".
func TestEndedOfferKeepsTheMarks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		inSend bool
		sent   int
	}{{"between", false, 1}, {"in the send", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			f.peer.settings.GroupUpdates = false
			denyNextHops(t, f.peer.session, 10)
			require.NoError(t, f.announceBoth(t, "192.0.2.10"))
			require.Empty(t, f.written(t))
			f.peer.session.egressRouteFilter = nil

			marked := func() int {
				count := 0
				for _, prefix := range []string{withheldFirst, withheldSecond} {
					for _, version := range f.recorded(t, prefix) {
						if version.withheld {
							count++
						}
					}
				}
				return count
			}
			require.Equal(t, 2, marked(), "setup: both routes are withheld")
			ended := &endedAtContext{Context: t.Context(), at: "sendDirectOriginEntriesWithin", inSend: tc.inSend}
			f.peer.offerWithheldOrigins(ended, f.peer.session)
			require.Len(t, f.written(t), tc.sent)
			require.Equal(t, 2-tc.sent, marked())
			f.peer.offerWithheldOrigins(t.Context(), f.peer.session)
			require.Len(t, f.written(t), 2)
			require.Zero(t, marked())
		})
	}
}

// TestWithdrawalReportsWhatThePeerLost withdraws a participant's route while another
// participant announces it, whose version is accepted or denied.
//
// VALIDATES: the report counts a withdrawal when the peer was sent one, and says that
// the route was kept otherwise.
// PREVENTS: a caller being told that the peer keeps a route which it lost.
// Break: count each survivor as kept in withdrawDirectWithOwnership.
func TestWithdrawalReportsWhatThePeerLost(t *testing.T) {
	for _, denied := range []bool{false, true} {
		f := newRefusedParticipants(t)
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		if denied {
			denyNextHops(t, f.peer.session, 20)
		}
		batch := participantBatch(withheldFirst, "192.0.2.10", f.ownerA)
		batch.Report = &bgptypes.PeerReport{}
		row := batch.Report.Offer(f.peer.addrString, "", "", 1)
		var output rpc.UpdateRouteOutput
		require.NoError(t, f.api.withdrawDirectWithOwnership(t.Context(), []*Peer{f.peer}, &batch, f.ownerA.Sender(), &output))
		if denied {
			require.Equal(t, 1, row.RoutesWithdrawn)
			require.NotContains(t, row.Reasons, bgptypes.CommitReasonRouteKept)
			continue
		}
		require.Zero(t, row.RoutesWithdrawn)
		require.Contains(t, row.Reasons, bgptypes.CommitReasonRouteKept)
	}
}

// TestSurvivorSparesTheSlotsNewOwner sends the route of the participant that is left,
// after an operator took the slot of the one that ended.
//
// VALIDATES: nothing is written and the operator's route stays, when the operator's
// command came after the exit had looked at the slot, and when it waits in the queue
// before the survivor's route.
// PREVENTS: a program that exits making another program's route replace the operator's.
// Break: pass slotLimit{} in place of endedParticipantSlots in endDirectOriginOwner
// for "queued". Answer false from stops for othersOnly for both.
func TestSurvivorSparesTheSlotsNewOwner(t *testing.T) {
	hold := func(t *testing.T) *refusedParticipants {
		t.Helper()
		f := newRefusedParticipants(t)
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		return f
	}
	t.Run("taken after the look", func(t *testing.T) {
		f := hold(t)
		actions := f.api.r.directOrigins.endOwner(f.ownerB, false)
		require.Len(t, actions, 1)
		operatorTakes(t, f)
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		withdrawn, err := f.api.replaceDirectOrigin(t.Context(), f.peer, f.ownerB, actions[0].survivor, endedParticipantSlots)
		require.NoError(t, err)
		require.False(t, withdrawn)
		require.Empty(t, f.written(t))
		kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
		require.Equal(t, originSlotOperator, kind)
	})
	t.Run("queued", func(t *testing.T) {
		f := hold(t)
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		f.peer.testInitialSync().sendingInitialRoutes.Store(1)
		batch := refusedOriginBatch(0, deniedRoute())
		var output rpc.UpdateRouteOutput
		require.NoError(t, f.api.writeDirectAnnounceNLRIBatch(t.Context(), []*Peer{f.peer}, &batch, plugin.OperatorSender(),
			[]attribute.Attribute{attribute.OriginIGP}, nil, PeerState(0), &output))
		f.stopB()
		require.NoError(t, f.api.EndOriginOwner(t.Context(), f.ownerB))
		require.Empty(t, f.written(t), "setup: both routes wait")
		require.False(t, f.peer.drainAndCloseQueueGate(f.peer.testInitialSync(), f.peer.addrString, message.MaxMsgLen))
		require.Len(t, f.written(t), 1)
		requireAnnouncedNextHop(t, f.written(t)[0], walkOperator)
		kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
		require.Equal(t, originSlotOperator, kind)
	})
}

// TestExitDoesNotGiveBackOverAnotherOwner withdraws the route of a participant that
// ended after an operator took its slot, while something stands behind the slot: the
// configured route, or the RIB's.
//
// VALIDATES: neither is given back, and the RIB's stays recorded as displaced by the
// operator's route, for the withdrawal of that one.
// PREVENTS: an exit putting a configured route in place of the operator's, or
// forgetting the RIB's route that the operator's holds back.
// Break: pass slotLimit{} in writeWithdrawNLRIBatch to restoreConfiguredWhere for
// "configured". Drop the stops check from partitionDirectWithdrawals for "RIB".
func TestExitDoesNotGiveBackOverAnotherOwner(t *testing.T) {
	t.Run("configured", func(t *testing.T) {
		f := newRefusedParticipants(t)
		f.sendConfigured(t)
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		f.api.r.directOrigins.endOwner(f.ownerB, false)
		operatorTakes(t, f)
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		_, err := f.api.withdrawDirectOrigin(withParticipantEnd(t.Context()), f.peer, family.IPv4Unicast, deniedRoute())
		require.NoError(t, err)
		require.Empty(t, f.written(t))
		kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
		require.Equal(t, originSlotOperator, kind)
	})
	t.Run("RIB", func(t *testing.T) {
		f := newDisplacedRIBRoute(t, false)
		key, ok := directWithdrawKeyFor(f.peer, family.IPv4Unicast, deniedRoute())
		require.True(t, ok)
		require.True(t, f.peer.adjOut.hasDisplacedRIB(key), "setup: the operator's route holds the RIB's back")
		items := []nlri.NLRI{deniedRoute()}
		_, handBacks, held := partitionDirectWithdrawals(f.peer, f.peer.session, family.IPv4Unicast, items, endedParticipantSlots)
		require.Empty(t, handBacks)
		require.Empty(t, held)
		require.True(t, f.peer.adjOut.hasDisplacedRIB(key))
		_, handBacks, _ = partitionDirectWithdrawals(f.peer, f.peer.session, family.IPv4Unicast, items, slotLimit{})
		require.Len(t, handBacks, 1, "the operator's own withdrawal gives the RIB's route back")
	})
}
