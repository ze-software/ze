// Design: docs/architecture/bgp/structural-forwarding.md -- withheld routes are withdrawn, originated routes
// RFC: standards/rfc/short/rfc7606.md -- Section 7.2, a malformed AS_PATH
// Related: withheld_review_test.go -- the other tests of the same review
// Related: withheld_owner_test.go -- throughRail and recorded

package reactor

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// announceAsOperator announces the test's prefix as a participant would, with the same
// bytes, by an operator's command.
func (f *refusedParticipants) announceAsOperator(t *testing.T, nextHop string) error {
	t.Helper()
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	batch := participantBatch(withheldFirst, nextHop, f.ownerB)
	batch.OriginOwner = plugin.SelectedOwner{}
	return f.api.AnnounceNLRIBatch(t.Context(), selector.ParseDefault(f.peer.addrString), batch, plugin.OperatorSender())
}

// endB ends the participant script-b, and returns what its end wrote.
func (f *refusedParticipants) endB(t *testing.T) [][]byte {
	t.Helper()
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	f.stopB()
	require.NoError(t, f.api.EndOriginOwner(t.Context(), f.ownerB))
	return f.written(t)
}

// TestReview4ParticipantLeavesTheOperatorsSlot repeats an operator's route as a
// participant, which then ends.
//
// VALIDATES: the repetition writes nothing and the slot stays the operator's, so the peer
// keeps the route.
// PREVENTS: a program that exits withdrawing a route that the operator still announces.
// Break: Fails when adjOutWrite.allow does not ask repeatsOperator.
func TestReview4ParticipantLeavesTheOperatorsSlot(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announceAsOperator(t, "192.0.2.20"))
	require.Len(t, f.written(t), 1)
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	require.Empty(t, f.written(t), "setup: the participant repeats the route")
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.Equal(t, originSlotOperator, kind)

	require.Empty(t, f.endB(t))
	require.Equal(t, 1, refusedHeldRoutes(f.peer))
}

// TestReview4ParticipantTakesOverADeniedOperatorRoute denies an operator's new version
// while the peer holds its old one, whose bytes a participant's version has too.
//
// VALIDATES: the participant's version is offered in the operator's place and takes the
// slot without a write, so the end of the participant withdraws the route.
// PREVENTS: a route staying with the peer that nobody announces any more.
// Break: Fails when repeatsOperator does not read slotLimit.lost.
func TestReview4ParticipantTakesOverADeniedOperatorRoute(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announceAsOperator(t, "192.0.2.20"))
	require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
	denyNextHops(t, f.peer.session, 21)
	require.NoError(t, f.announceAsOperator(t, "192.0.2.21"))
	require.Empty(t, f.written(t), "the peer holds the participant's bytes already")
	kind, _ := f.peer.heldSlot(f.peer.session, family.IPv4Unicast, deniedRoute())
	require.Equal(t, originSlotParticipant, kind)

	bodies := f.endB(t)
	require.Len(t, bodies, 1)
	requireBareWithdrawal(t, deniedField, bodies[0])
}

// TestReview4VersionIsRecordedBeforeItsWrite reads the record while export policy judges
// a participant's first announcement.
//
// VALIDATES: the version is in the record before the peer can have the route.
// PREVENTS: a policy reload that takes the route back at once finding no version to mark,
// so that no later reload offers the route again.
// Break: Fails when announceBatchToPeers calls recordAnnounced after sendBatchUpdate.
func TestReview4VersionIsRecordedBeforeItsWrite(t *testing.T) {
	f := newRefusedParticipants(t)
	recorded := 0
	f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		if bodyIsReachable(body) {
			recorded = len(f.recorded(t, withheldFirst))
		}
		return false, nil, nil
	}
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	require.Len(t, f.written(t), 1)
	require.Equal(t, 1, recorded)
}

// TestReview4UnsentVersionGivesTheRecordBack replaces a participant's route on a session
// whose socket has failed.
//
// VALIDATES: the version that the peer was sent stays the recorded one.
// PREVENTS: a route in the record, and so on the next session, whose command answered an
// error.
// Break: Fails when announceBatchToPeers does not call restoreUnsent.
func TestReview4UnsentVersionGivesTheRecordBack(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	before := f.recorded(t, withheldFirst)
	require.Len(t, before, 1)
	held := before[0]

	f.peer.session.writeFailed = errors.New("the socket has failed")
	require.Error(t, f.announce(t, f.ownerA, "192.0.2.11", 0))
	after := f.recorded(t, withheldFirst)
	require.Len(t, after, 1)
	require.Same(t, held, after[0])
	require.False(t, after[0].withheld)
}

// TestReview4DrainClearsTheMark marks a version that waits in the queue, and drains it.
//
// VALIDATES: a version that the drain sent has no mark.
// PREVENTS: an older participant's version counting as the one the peer holds, and then
// replacing the newer one.
// Break: Fails when sendQueuedUnit does not call clearQueuedMarks.
func TestReview4DrainClearsTheMark(t *testing.T) {
	f := newRefusedParticipants(t)
	f.throughRail(t, true, func() {
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		f.api.r.directOrigins.markPeer(f.peer)
	})
	require.Len(t, f.written(t), 1)
	versions := f.recorded(t, withheldFirst)
	require.Len(t, versions, 1)
	require.False(t, versions[0].withheld)
}

// TestReview4TakenSlotIsSettledFromTheRecord offers a version under a limit that is older
// than the participant's route in the slot.
//
// VALIDATES: the newest version replaces an older participant's route, and an older
// version is marked and not sent.
// PREVENTS: a version that the peer does not hold staying without a mark, so that nothing
// offers it again.
// Break: Fails when noteTaken only leaves the version without a mark.
func TestReview4TakenSlotIsSettledFromTheRecord(t *testing.T) {
	offer := func(t *testing.T, f *refusedParticipants, owner plugin.SelectedOwner) *directOriginContribution {
		t.Helper()
		versions := f.recorded(t, withheldFirst)
		at := slices.IndexFunc(versions, func(c *directOriginContribution) bool { return c.owner.SameIncarnation(owner) })
		require.GreaterOrEqual(t, at, 0)
		version := versions[at]
		f.bodiesBefore = len(updateBodies(t, f.conn.written()))
		_, err := f.api.offerVersion(t.Context(), f.peer, version, slotLimit{bounded: true})
		require.NoError(t, err)
		return version
	}
	t.Run("an older route holds the slot", func(t *testing.T) {
		f := newRefusedParticipants(t)
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		denyNextHops(t, f.peer.session, 10)
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		require.Empty(t, f.written(t), "setup: the newest version is denied")
		f.peer.session.egressRouteFilter = nil
		version := offer(t, f, f.ownerA)
		require.Len(t, f.written(t), 1)
		requireAnnouncedNextHop(t, f.written(t)[0], 10)
		require.False(t, version.withheld)
	})
	t.Run("a newer route holds the slot", func(t *testing.T) {
		f := newRefusedParticipants(t)
		require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
		require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
		version := offer(t, f, f.ownerB)
		require.Empty(t, f.written(t))
		require.True(t, version.withheld)
	})
}

// TestReview4ExitWithAFullQueue ends a participant while its peer's queue is closed and
// takes nothing more, and then drains the queue.
//
// VALIDATES: the peer does not hold the route of the participant that ended, whether that
// route waits in the queue or was sent already. It keeps, or is sent, the route of the
// participant that is left.
// PREVENTS: a route that nobody announces any more reaching the peer, or staying with it,
// because the queue took no withdrawal.
// Break: Drop the retireQueuedVersions call from replacePastQueue for the "waits" cases.
// Do not read kept in endDirectOriginOwner for "waits, a configured route is held". Drop
// the endPastQueue call from endDirectOriginOwner for "sent". Answer false from
// pastQueueFrom for "sent, another is left".
func TestReview4ExitWithAFullQueue(t *testing.T) {
	for _, tc := range []struct {
		name       string
		left       bool   // Another participant announced the prefix first, with next hop 192.0.2.10.
		configured bool   // The peer holds the configured route of the prefix.
		waits      bool   // The route of the participant that ends is still in the queue.
		sent       []byte // The last octet of each next hop written after the end, 0 for a withdrawal.
	}{
		{name: "waits", waits: true},
		{name: "waits, another is left", left: true, waits: true},
		{name: "waits, a configured route is held", configured: true, waits: true},
		{name: "sent", sent: []byte{0}},
		{name: "sent, another is left", left: true, sent: []byte{10}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefusedParticipants(t)
			t.Cleanup(f.peer.clearOpQueueFull)
			session := f.peer.testInitialSync()
			held, recorded := 0, 0
			if tc.left {
				held, recorded = 1, 1
				require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
			}
			if tc.configured {
				held = 1
				f.sendConfigured(t)
			}
			if tc.waits {
				session.sendingInitialRoutes.Store(1)
			}
			require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0))
			session.sendingInitialRoutes.Store(1)
			f.peer.opQueueMax = len(f.peer.opQueue)

			f.endB(t)
			require.False(t, f.peer.drainAndCloseQueueGate(session, f.peer.addrString, message.MaxMsgLen))
			bodies := f.written(t)
			require.Len(t, bodies, len(tc.sent))
			for i, hop := range tc.sent {
				if hop == 0 {
					requireBareWithdrawal(t, deniedField, bodies[i])
					continue
				}
				requireAnnouncedNextHop(t, bodies[i], hop)
			}
			require.Equal(t, held, refusedHeldRoutes(f.peer))
			require.Len(t, f.recorded(t, withheldFirst), recorded)
		})
	}
}

// TestReview4DrainSettlesARouteTakenBack takes a participant's queued route back while the
// drain writes it, as an exit with a full queue does.
//
// VALIDATES: the drain withdraws the route that it wrote.
// PREVENTS: a route staying with the peer because the exit read the slot just before the
// drain wrote to it.
// Break: Drop the replaceRetired call from sendQueuedUnit.
func TestReview4DrainSettlesARouteTakenBack(t *testing.T) {
	f := newRefusedParticipants(t)
	identity, err := newOriginIdentity(family.IPv4Unicast, originNativeBytes(deniedRoute()), 0, false)
	require.NoError(t, err)
	f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		if bodyIsReachable(body) {
			f.api.r.directOrigins.endOwner(f.ownerB, false)
			f.peer.retireQueuedVersions(f.ownerB, identity)
		}
		return false, nil, nil
	}
	f.throughRail(t, true, func() { require.NoError(t, f.announce(t, f.ownerB, "192.0.2.20", 0)) })
	bodies := f.written(t)
	require.Len(t, bodies, 2)
	requireAnnouncedNextHop(t, bodies[0], 20)
	requireBareWithdrawal(t, deniedField, bodies[1])
	require.Zero(t, refusedHeldRoutes(f.peer))
}

// TestReview4LastRouteLeavesAfterTheCommand withdraws a participant's route, which no
// other participant announces, by a command that has ended already.
//
// VALIDATES: the peer is sent the withdrawal.
// PREVENTS: a route staying with the peer whose record is gone, so that nothing withdraws
// it later.
// Break: Fails when withdrawDirectWithOwnership passes the command's context to
// writeWithdrawNLRIBatch.
func TestReview4LastRouteLeavesAfterTheCommand(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	f.bodiesBefore = len(updateBodies(t, f.conn.written()))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	batch := participantBatch(withheldFirst, "192.0.2.10", f.ownerA)
	var output rpc.UpdateRouteOutput
	require.NoError(t, f.api.withdrawDirectWithOwnership(ctx, []*Peer{f.peer}, &batch, f.ownerA.Sender(), &output))
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, deniedField, f.written(t)[0])
}

// TestReview4PolicyASPathIsRefused makes export policy answer an AS_PATH that declares
// five AS numbers and carries fewer, for the new version of a route the peer holds.
//
// VALIDATES: RFC 7606 Section 7.2: "An UPDATE message with a malformed AS_PATH attribute
// SHALL be handled using the approach of "treat-as-withdraw"." The version is not sent,
// and the one that the peer holds is withdrawn.
// PREVENTS: Ze recording as held a route that the peer withdrew.
// Break: Fails when writePostPolicyUpdateBody does not ask payloadASPathMalformed.
func TestReview4PolicyASPathIsRefused(t *testing.T) {
	f := newRefusedParticipants(t)
	require.NoError(t, f.announce(t, f.ownerA, "192.0.2.10", 0))
	f.peer.session.egressRouteFilter = func(body []byte) (bool, []byte, [][]byte) {
		if !bodyIsReachable(body) {
			return false, nil, nil
		}
		sections, err := wire.ParseUpdateSections(body)
		require.NoError(t, err)
		attrs := sections.Attrs(body)
		start, _, value, found := attribute.AttrFind(attrs, attribute.AttrASPath)
		require.True(t, found, "setup: the route carries an AS_PATH")
		require.Zero(t, attrs[start]&byte(attribute.FlagExtLength), "setup: a one-octet length")
		malformed := []byte{0x40, 2, 6, 2, 5, 0, 0, 0xfd, 0xe9}
		changed := slices.Concat(attrs[:start], malformed, attrs[start+3+len(value):])
		return false, makeUpdateBody(nil, changed, slices.Clone(sections.NLRI(body))), nil
	}
	require.Error(t, f.announce(t, f.ownerA, "192.0.2.11", 0))
	require.Len(t, f.written(t), 1)
	requireBareWithdrawal(t, deniedField, f.written(t)[0])
	require.Empty(t, f.recorded(t, withheldFirst))
}

// TestASPathMalformed judges values of an AS_PATH.
//
// VALIDATES: RFC 7606 Section 7.2: an unrecognized segment type, an overrun, an underrun
// and a zero segment length make the path malformed, at each AS number width.
// PREVENTS: a path being judged at the wrong width.
// Break: Fails when asPathMalformed drops one of its four checks, or reads width 2 with
// asn4.
func TestASPathMalformed(t *testing.T) {
	for _, tc := range []struct {
		name      string
		value     []byte
		asn4      bool
		malformed bool
	}{
		{"empty", nil, true, false},
		{"four octets", []byte{2, 1, 0, 0, 0xfd, 0xe9}, true, false},
		{"two octets", []byte{2, 1, 0xfd, 0xe9}, false, false},
		{"two segments", []byte{2, 1, 0xfd, 0xe9, 1, 1, 0xfd, 0xea}, false, false},
		{"confederation", []byte{4, 1, 0xfd, 0xe9}, false, false},
		{"overrun", []byte{2, 2, 0, 0, 0xfd, 0xe9}, true, true},
		{"other width", []byte{2, 1, 0xfd, 0xe9}, true, true},
		{"underrun", []byte{2, 1, 0xfd, 0xe9, 2}, false, true},
		{"no AS number", []byte{2, 0}, true, true},
		{"type 0", []byte{0, 1, 0xfd, 0xe9}, false, true},
		{"type 5", []byte{5, 1, 0xfd, 0xe9}, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.malformed, asPathMalformed(tc.value, tc.asn4))
		})
	}
}
