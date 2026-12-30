// Design: docs/architecture/core-design.md -- the retained routes a post-commit export pass offers to an election
// Related: session_ownership.go -- electsRetained and newerSessionHolds, the rule under test
// Related: election_retained_test.go -- the fixture, whose rounds the test runs itself
// Related: policy_reload_retained_election_test.go -- the retained routes no election decides

package reactor

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// newReloadElectionFixture is an electionFixture whose client holds kept's route.
// kept is retained by the process that replays and by the one that elects.
func newReloadElectionFixture(t *testing.T) *electionFixture {
	t.Helper()
	require.Equal(t, electionPrefix, endedReloadKept, "the pass and the elections name one prefix")
	e := newElectionFixture(t)
	e.hold(e.kept, electionPrefix)
	e.retain(e.kept, endedReloadFirst)
	e.retain(e.kept, endedReloadStore)
	e.serve([]rpc.StoredRoute{e.route(e.kept, electionPrefix)})
	e.ranked = []endedReloadSource{e.kept}
	return e
}

// denied reloads a policy that denies the route, and then permits it again.
// Nobody answers elections meanwhile, so the pass writes the withdrawal itself
// and leaves its tombstone. With an election the denial is owed, and the
// election's own withdrawal removes the tombstone that the next offer has to meet.
func (e *electionFixture) denied() {
	e.t.Helper()
	e.session.recovery.Store(nil)
	defer e.session.recovery.Store(e.worker)
	e.deny(electionPrefix)
	announced, withdrawn, err := e.reload(e.context())
	require.NoError(e.t, err)
	require.Empty(e.t, announced)
	require.Equal(e.t, []string{electionPrefix}, withdrawn, "the denial is written at once")
	require.Zero(e.t, e.owedCount())
	e.deny()
}

// TestPolicyReloadSendsRetainedRouteThroughElection reloads the export policy of a
// client while Ze retains the route of a session that ended.
//
// RFC 4271 Section 9.1.3: "All routes in the Loc-RIB are processed into
// Adj-RIBs-Out according to configured policy."
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (o): a retained route goes
// to the election as a live one does, once the end of its session was delivered and
// when the process that elects receives its source. In the two other cases the pass
// decides it itself.
// PREVENTS: a retained route that a reload leaves out although it is the best one,
// one that is lost because nobody elects it, and an old route that replaces one of
// the source's new session.
func TestPolicyReloadSendsRetainedRouteThroughElection(t *testing.T) {
	t.Run("a permitted route comes back", func(t *testing.T) {
		e := newReloadElectionFixture(t)
		e.down(e.kept)
		e.delivered(e.kept, true)
		e.denied()

		announced, withdrawn, err := e.reload(e.context())
		require.NoError(t, err)
		require.Empty(t, announced, "the election decides the offer")
		require.Empty(t, withdrawn)
		require.Equal(t, 1, e.owedCount())
		announced, withdrawn = e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.kept.peer, e.holder())

		_, _, err = e.reload(e.context())
		require.NoError(t, err)
		announced, withdrawn = e.settle()
		require.Empty(t, announced, "an unchanged route writes nothing")
		require.Empty(t, withdrawn)
	})
	t.Run("it meets another source's route", func(t *testing.T) {
		e := newReloadElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.down(e.kept)
		e.delivered(e.kept, true)
		_, withdrawn, err := e.reload(e.context())
		require.NoError(t, err)
		require.Empty(t, withdrawn)
		require.Equal(t, 1, e.owedCount())
		announced, withdrawn := e.settle()
		require.Equal(t, []string{electionPrefix}, announced, "the retained route is the best one")
		require.Empty(t, withdrawn)
		require.Same(t, e.kept.peer, e.holder())
	})
	t.Run("it meets an election that is due", func(t *testing.T) {
		e := newReloadElectionFixture(t)
		e.down(e.kept)
		e.delivered(e.kept, true)
		key, record := recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		_, _, err := e.reload(e.context())
		require.NoError(t, err)
		require.Same(t, record, recoveryOwedRecord(e.dst, key))
		e.dst.adjOut.mu.Lock()
		announced := record.announced
		e.dst.adjOut.mu.Unlock()
		require.True(t, announced, "a round that judged the route under the old policy is followed by another")
	})
	t.Run("the end is still being delivered", func(t *testing.T) {
		e := newReloadElectionFixture(t)
		e.down(e.kept)
		e.denied()
		announced, withdrawn, err := e.reload(e.context())
		require.NoError(t, err)
		require.Equal(t, []string{electionPrefix}, announced, "an election would pass over the route")
		require.Empty(t, withdrawn)
		require.Zero(t, e.owedCount())
	})
	t.Run("nobody elects for its source", func(t *testing.T) {
		e := newReloadElectionFixture(t)
		e.kept.peer.settings.Bus = testBusNone()
		publishTestBusGraph(t, e.r)
		e.down(e.kept)
		e.delivered(e.kept, true)
		e.denied()
		announced, withdrawn, err := e.reload(e.context())
		require.NoError(t, err)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Zero(t, e.owedCount())
	})
	t.Run("nobody elects for its source, and another source's route is there", func(t *testing.T) {
		e := newReloadElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.kept.peer.settings.Bus = testBusNone()
		publishTestBusGraph(t, e.r)
		e.down(e.kept)
		e.delivered(e.kept, true)
		announced, withdrawn, err := e.reload(e.context())
		require.NoError(t, err)
		require.Empty(t, announced, "no election ranked the retained route above the live one")
		require.Empty(t, withdrawn)
		require.Zero(t, e.owedCount())
		require.Same(t, e.live.peer, e.holder())
	})
	t.Run("a new session's route is there", func(t *testing.T) {
		e := newReloadElectionFixture(t)
		e.down(e.kept)
		e.delivered(e.kept, true)
		back := e.returned(e.kept)
		e.ranked = []endedReloadSource{back}
		e.elect(electionPrefix)
		announced, withdrawn, err := e.reload(e.context())
		require.NoError(t, err)
		require.Empty(t, announced)
		require.Empty(t, withdrawn)
		require.Zero(t, e.owedCount(), "the old route is no candidate beside the new one")
		table := &e.dst.adjOut
		table.mu.Lock()
		defer table.mu.Unlock()
		require.Len(t, table.routes, 1)
		for _, entry := range table.routes {
			require.Equal(t, back.session.sourceReceiptID(), entry.owner.sourceReceipt)
		}
	})
}

// TestReadvertiseSendsRetainedRouteThroughElection re-advertises a family after an
// interface or neighbor change, while Ze retains the route of a session that ended.
//
// VALIDATES: the pass sends nothing itself for a retained route whose end of session
// was delivered and whose source the electing process receives. It owes the prefix to
// an election, and the election sends the route.
// PREVENTS: the pass writing the route without the election that ranks it, and a
// permitted route that neither the pass nor an election sends.
func TestReadvertiseSendsRetainedRouteThroughElection(t *testing.T) {
	e := newReloadElectionFixture(t)
	e.down(e.kept)
	e.delivered(e.kept, true)
	e.denied()

	// Red when adjOutWrite.offersRetained answers true for this offer: the pass then writes it.
	announced, withdrawn := e.sentSince(e.readvertise())
	require.Empty(t, announced, "the election decides the offer")
	require.Empty(t, withdrawn)
	require.Equal(t, 1, e.owedCount(), "the prefix is owed to an election")

	announced, withdrawn = e.settle()
	require.Equal(t, []string{electionPrefix}, announced, "the election sends the permitted route")
	require.Empty(t, withdrawn)
	require.Same(t, e.kept.peer, e.holder())
}

// TestRetainedOfferKeepsNewerAnnouncer notes an old session's offer on a prefix that
// a newer session of the same source announced.
//
// VALIDATES: the newer session still lifts the exclusion that the departure of an
// older one made.
// PREVENTS: a policy reload hiding a source's new route from the election.
func TestRetainedOfferKeepsNewerAnnouncer(t *testing.T) {
	source, _ := newAnnouncePeer(t, "192.0.2.1")
	var record adjOutOwed
	record.exclude(adjOutExclusion{source: source.sourceOwner, generation: 1, departed: 1})
	require.True(t, slices.Contains(record.electableExcluded(), source.sourceOwner))
	current := source.forwardGeneration.Load() + 10
	record.noteAnnouncer(adjOutPath{source: source, generation: current}, true)
	require.Empty(t, record.electableExcluded())
	record.noteAnnouncer(adjOutPath{source: source, generation: 1}, true)
	require.Empty(t, record.electableExcluded(), "an older offer takes nothing from the newer announcement")
}
