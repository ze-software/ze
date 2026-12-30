// Design: docs/architecture/update-building.md -- a resend that an election may decide
// Related: replay_election.go -- the judgment under test
// Related: election_retained_test.go -- electionFixture

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// heldEntry is the client's one route.
func (e *electionFixture) heldEntry() *adjRIBOutRoute {
	e.t.Helper()
	table := &e.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	require.Len(e.t, table.routes, 1)
	for _, entry := range table.routes {
		return entry
	}
	return nil
}

// judge asks what an election does with the resend of the client's route.
func (e *electionFixture) judge(level uint8, permitted, owed, addPath bool) resendElection {
	e.t.Helper()
	entry := e.heldEntry()
	batch := bgptypes.NLRIBatch{Family: family.IPv4Unicast,
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, StaleLevel: level, LeaveToElection: permitted}}
	e.session.writeMu.Lock()
	defer e.session.writeMu.Unlock()
	return e.session.resendElectionFor(&batch, adjOutKey{addPath: addPath}, entry.owner.source, entry.owner.sourceReceipt, owed)
}

// bound is the sender of a request bound to the client's session.
func (e *electionFixture) bound() plugin.Sender {
	e.t.Helper()
	if e.session.initialReplay.Load() == 0 {
		e.session.initialReplay.Store(77)
	}
	sender, err := plugin.OperatorSender().WithDestination(e.dst.sourceOwner, e.session.initialReplay.Load())
	require.NoError(e.t, err)
	return sender
}

// readvertiseSource offers the client's route as `request bgp rib source readvertise` does.
func (e *electionFixture) readvertiseSource() *rpc.ReplayResult {
	e.t.Helper()
	batch := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(e.t, electionPrefix, 0, false), "10.0.0.1")
	return e.offerResend(&batch)
}

// readvertiseHeld is readvertiseSource with the attributes that the client was sent,
// so that the resend and an election write the same bytes.
func (e *electionFixture) readvertiseHeld(attributes []byte) *rpc.ReplayResult {
	e.t.Helper()
	batch := singleRouteBatch(family.IPv4Unicast, ipv4PrefixNLRI(e.t, electionPrefix, 0, false), e.kept.peer.settings.Address.String())
	batch.Attrs = nil
	batch.Wire = attribute.NewAttributesWire(attributes, bgpctx.APIContextID)
	return e.offerResend(&batch)
}

// offerResend offers batch, the client's one route, at the long-lived stale level.
func (e *electionFixture) offerResend(batch *bgptypes.NLRIBatch) *rpc.ReplayResult {
	e.t.Helper()
	batch.SentOwnerMessage = e.heldEntry().revision
	batch.ReplayControl = bgptypes.ReplayControl{Action: bgptypes.ReplayActionOffer, TxID: 1,
		StaleLevel: longLivedStaleLevel, LeaveToElection: true}
	output, err := e.worker.adapter.AnnounceNLRIBatchResult(e.t.Context(), selector.All(), *batch, e.bound())
	require.NoError(e.t, err)
	require.NotNil(e.t, output.ReplayResult)
	return output.ReplayResult
}

// TestLongLivedResendIsLeftToElection resends a client's route when the long-lived
// period of its source begins.
//
// RFC 9494 Section 4.4: "A least preferred route MUST be treated as less preferred
// than any other route that is not also least preferred."
// RFC requirement: RFC9494-4.4-1 positive -- a client whose route became long-lived stale is moved to the route of another source.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (h) and (w): the resend
// writes nothing and answers left-to-election, also for a prefix that is owed
// already, and the election moves the client with no withdrawal between. After a
// delivery that failed the election passes over the source.
// PREVENTS: a client left on a long-lived stale route while Ze holds a fresh one.
func TestLongLivedResendIsLeftToElection(t *testing.T) {
	// heldLevel is the level that the client's copy was sent at.
	startAt := func(t *testing.T, complete bool, heldLevel uint8) *electionFixture {
		e := newElectionFixture(t)
		e.level = heldLevel
		e.hold(e.kept, electionPrefix)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		e.delivered(e.kept, complete)
		e.level = longLivedStaleLevel
		return e
	}
	start := func(t *testing.T, complete bool) *electionFixture { return startAt(t, complete, 0) }
	left := func(t *testing.T, e *electionFixture) {
		t.Helper()
		before := len(e.conn.written())
		result := e.readvertiseSource()
		require.True(t, result.LeftToElection)
		require.Equal(t, rpc.ReplayPhaseCancelled, result.Phase)
		require.Len(t, e.conn.written(), before, "the resend itself writes nothing")
		require.Equal(t, 1, e.owedCount())
	}
	t.Run("another source has the prefix", func(t *testing.T) {
		e := start(t, true)
		left(t, e)
		e.ranked = []endedReloadSource{e.live, e.kept}
		announced, withdrawn := e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn, "the client is moved with no gap")
		require.Same(t, e.live.peer, e.holder())
	})
	t.Run("the prefix is owed already", func(t *testing.T) {
		e := start(t, true)
		recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		left(t, e)
	})
	t.Run("the client may not hold it", func(t *testing.T) {
		e := start(t, true)
		left(t, e)
		e.deny(electionPrefix)
		e.ranked = []endedReloadSource{e.kept}
		announced, withdrawn := e.settle()
		require.Empty(t, announced)
		require.Equal(t, []string{electionPrefix}, withdrawn)
	})
	t.Run("no other source has the prefix", func(t *testing.T) {
		for name, tt := range map[string]struct {
			recorded  bool
			heldLevel uint8
			want      []string
		}{
			"the client holds the bytes that the election sends": {recorded: true, heldLevel: longLivedStaleLevel},
			"the client holds the route from before the period":  {recorded: true, want: []string{electionPrefix}},
			"nothing says which bytes the client holds":          {heldLevel: longLivedStaleLevel, want: []string{electionPrefix}},
		} {
			t.Run(name, func(t *testing.T) {
				e := startAt(t, true, tt.heldLevel)
				entry := e.heldEntry()
				require.NotNil(t, entry.signature, "control: the fixture records the bytes")
				if !tt.recorded {
					e.dst.adjOut.mu.Lock()
					entry.signature = nil // As after a peer-up replay that named no receipt.
					e.dst.adjOut.mu.Unlock()
				}
				left(t, e)
				e.ranked = []endedReloadSource{e.kept}
				announced, withdrawn := e.settle()
				require.Equal(t, tt.want, announced, "a mark that the client may lack is sent")
				require.Empty(t, withdrawn)
				require.Same(t, e.kept.peer, e.holder())
			})
		}
	})
	t.Run("a delivery of the end failed, and the period starts later", func(t *testing.T) {
		e := start(t, false)
		left(t, e)
		e.ranked = []endedReloadSource{e.kept, e.other}
		announced, withdrawn := e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.other.peer, e.holder(), "no client stays on a route whose marks may be missing")
	})
	t.Run("what decides", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.kept, electionPrefix)
		require.Equal(t, resendElectionOwed, e.judge(longLivedStaleLevel, true, false, false), "the end is not delivered yet")
		e.retained(e.kept)
		require.Equal(t, resendElectionLeft, e.judge(longLivedStaleLevel, true, false, false))
		require.Equal(t, resendElectionNone, e.judge(longLivedStaleLevel, false, false, false), "a refresh is never left")
		require.Equal(t, resendElectionNone, e.judge(1, true, false, false), "a route in its Restart Time")
		require.Equal(t, resendElectionLeft, e.judge(1, true, true, false), "an election owes it already")
		require.Equal(t, resendElectionNone, e.judge(longLivedStaleLevel, true, false, true), "an ADD-PATH client with no limit")
		e.session.recovery.Store(nil)
		require.Equal(t, resendElectionNone, e.judge(longLivedStaleLevel, true, false, false), "no process answers elections")
	})
}

// TestResendWhileTheEndIsDeliveredIsWrittenAndOwed resends the client's route from
// inside the handling of the end of its source's session.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (t) and (u): the marked copy
// is written, and the prefix is owed, so the election after the close can still move
// the client. When that election chooses the same route, it writes nothing.
// PREVENTS: a mark that is lost because the election passes over the source, and a
// marked route that the client is sent twice.
func TestResendWhileTheEndIsDeliveredIsWrittenAndOwed(t *testing.T) {
	e := newElectionFixture(t)
	e.hold(e.kept, electionPrefix)
	held := recoveryWrittenUpdates(t, e.conn.written())
	attributes := held[len(held)-1].PathAttributes
	e.retain(e.kept, endedReloadStore)
	e.down(e.kept)
	offset := len(e.conn.written())
	prepared := e.readvertiseHeld(attributes)
	require.Zero(t, e.owedCount(), "nothing is owed before the write")
	e.commit(prepared)
	announced, withdrawn := e.sentSince(offset)
	require.Equal(t, []string{electionPrefix}, announced)
	require.Empty(t, withdrawn)
	require.Equal(t, 1, e.owedCount())
	marked := recoveryWrittenUpdates(t, e.conn.written()[offset:])
	require.Equal(t, attributes, marked[0].PathAttributes, "control: the resend and the election send the same bytes")

	e.delivered(e.kept, true)
	e.level = longLivedStaleLevel
	e.ranked = []endedReloadSource{e.kept}
	announced, withdrawn = e.settle()
	require.Empty(t, announced, "the client holds the marked route already")
	require.Empty(t, withdrawn)
	require.Same(t, e.kept.peer, e.holder())
}

// TestResendDuringARoundAsksAgain resends the client's route while an election asks the
// RIB. The RIB answers with the order from before the long-lived period: the client's
// own source first.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (h) and (j): that round
// settles nothing, and the next one moves the client to the fresh route.
// PREVENTS: a client that keeps a long-lived stale route, because a round that was
// judged before the period settled the prefix.
func TestResendDuringARoundAsksAgain(t *testing.T) {
	t.Run("left to the election", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.kept, electionPrefix)
		e.retained(e.kept)
		e.ranked = []endedReloadSource{e.kept, e.live}
		recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		left := false
		e.onLookup = func() { left = e.readvertiseSource().LeftToElection }
		_, err := e.worker.round()
		require.NoError(t, err)
		require.True(t, left, "control: the resend ran inside the round")
		require.Equal(t, 1, e.owedCount(), "the round was judged before the period began")

		e.level = longLivedStaleLevel
		e.ranked = []endedReloadSource{e.live, e.kept}
		announced, withdrawn := e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.live.peer, e.holder())
	})
	t.Run("written and owed", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retained(e.kept)
		e.ranked = []endedReloadSource{e.kept, e.live}
		e.owe()
		resent := false
		e.onLookup = func() {
			e.commit(e.readvertisePath())
			resent = true
		}
		_, err := e.worker.round()
		require.NoError(t, err)
		require.True(t, resent, "control: the resend ran inside the round")
		require.Equal(t, 1, e.owedCount(), "the round was judged before the period began")

		e.level = longLivedStaleLevel
		e.ranked = []endedReloadSource{e.live, e.kept}
		require.Equal(t, []string{"withdraw", "announce"}, e.decide(), "never two paths")
		e.requireHolds(e.live)
	})
}

// commit writes a resend that the engine prepared.
func (e *electionFixture) commit(prepared *rpc.ReplayResult) {
	e.t.Helper()
	require.Equal(e.t, rpc.ReplayPhasePrepared, prepared.Phase)
	require.False(e.t, prepared.LeftToElection)
	output, err := e.worker.adapter.AnnounceNLRIBatchResult(e.t.Context(), selector.All(), bgptypes.NLRIBatch{
		ReplayControl: bgptypes.ReplayControl{Action: bgptypes.ReplayActionCommit, TxID: 1, Cut: prepared.Cut,
			HasCut: true, Digest: prepared.Digest, Candidate: prepared.Candidate}}, e.bound())
	require.NoError(e.t, err)
	require.Equal(e.t, rpc.ReplayPhaseCommitted, output.ReplayResult.Phase)
}

// readvertisePath is readvertiseSource for the one path that an ADD-PATH client holds.
func (e *limitedElectionFixture) readvertisePath() *rpc.ReplayResult {
	e.t.Helper()
	var held adjOutKey
	e.dst.adjOut.mu.Lock()
	for key := range e.dst.adjOut.routes {
		held = key
	}
	e.dst.adjOut.mu.Unlock()
	batch := singleRouteBatch(family.IPv4Unicast,
		ipv4PrefixNLRI(e.t, electionPrefix, held.path.received, true), "10.0.0.1")
	return e.offerResend(&batch)
}

// TestResendToAPathsLimitClientIsWrittenAndOwed resends the one path of a client with
// a PATHS-LIMIT of 1.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (j) as (h): the path is
// written with its mark and the prefix is owed. The election then gives the slot to
// the fresh route, and the client never holds two paths.
// PREVENTS: a slot that a long-lived stale path keeps against a fresh one.
func TestResendToAPathsLimitClientIsWrittenAndOwed(t *testing.T) {
	e := newLimitedElectionFixture(t, 1)
	e.give(e.kept)
	e.retained(e.kept)
	e.level = longLivedStaleLevel
	prepared := e.readvertisePath()
	before := len(e.conn.written())
	e.commit(prepared)
	require.Greater(t, len(e.conn.written()), before, "the marked path is written")
	require.Equal(t, 1, e.owedCount())

	e.ranked = []endedReloadSource{e.live, e.kept}
	require.Equal(t, []string{"withdraw", "announce"}, e.decide(), "never two paths")
	e.requireHolds(e.live)
}

// TestResendLeavesARunningReplayAlone resends a route to a client that is behind its
// replay fence: its initial replay is in progress.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-28 (c): the resend is written, or
// left to an election, while the fence stays up, so the replay goes on. The client
// ends on the marked route, or on the one that the election chose.
// PREVENTS: a mark that waits behind a replay until the command runs out of time, and
// a replay that the resend cuts short.
func TestResendLeavesARunningReplayAlone(t *testing.T) {
	start := func(t *testing.T) *electionFixture {
		e := newElectionFixture(t)
		e.hold(e.kept, electionPrefix)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		return e
	}
	t.Run("written", func(t *testing.T) {
		e := start(t)
		e.dst.initialUpdateOwed.Store(true)
		require.True(t, e.dst.forwardOrderHold(false), "control: the fence is up")
		offset := len(e.conn.written())
		e.commit(e.readvertiseSource())
		announced, withdrawn := e.sentSince(offset)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.True(t, e.dst.forwardOrderHold(false), "the replay is still in progress")
	})
	t.Run("left to an election", func(t *testing.T) {
		e := start(t)
		e.delivered(e.kept, true)
		e.dst.initialUpdateOwed.Store(true)
		require.True(t, e.readvertiseSource().LeftToElection)
		require.True(t, e.dst.forwardOrderHold(false), "the replay is still in progress")
		e.dst.initialUpdateOwed.Store(false)
		e.ranked = []endedReloadSource{e.live, e.kept}
		announced, withdrawn := e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.live.peer, e.holder())
	})
}
