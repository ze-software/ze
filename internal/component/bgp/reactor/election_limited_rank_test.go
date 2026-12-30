// Design: docs/guide/add-path.md -- the best paths under the peer's PATHS-LIMIT
// Related: session_paths_limit_elect.go -- classify and judgeEndedPath, the rule under test
// Related: election_retained_test.go -- the fixture, here with a client that has ADD-PATH and a limit

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/capability"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/nlri/nlrisplit"
	"github.com/ze-software/ze/internal/core/family"
)

// limitedElectionFixture is an electionFixture whose client receives ADD-PATH and
// asked for at most limit paths.
type limitedElectionFixture struct {
	*electionFixture
}

func newLimitedElectionFixture(t *testing.T, limit uint16) *limitedElectionFixture {
	t.Helper()
	e := &limitedElectionFixture{electionFixture: newElectionFixture(t)}
	encoding := bgpctx.EncodingContextWithAddPath(true, map[family.Family]bool{family.IPv4Unicast: true})
	id, err := bgpctx.Registry.Register(encoding)
	require.NoError(t, err)
	e.dst.sendCtx.Store(encoding)
	e.dst.sendCtxID = id
	e.session.setSendCtxID(id)
	e.session.negotiated = forwardFixtureNegotiation(e.dst)
	e.session.writeMu.Lock()
	e.session.pathsLimit = newPathsLimitAdmission(
		map[family.Family]uint16{family.IPv4Unicast: limit},
		map[family.Family]capability.AddPathMode{family.IPv4Unicast: capability.AddPathSend},
		capability.AddPathSend)
	e.session.writeMu.Unlock()
	e.dst.refreshForwardFacts()
	return e
}

// owe owes the prefix as a contested route of an ADD-PATH client is owed.
func (e *limitedElectionFixture) owe() *adjOutOwed {
	e.t.Helper()
	raw := electionNLRI(electionPrefix)
	key := adjOutKey{addPath: true}
	var scratch [nlrisplit.PrefixKeyScratchSize]byte
	require.NoError(e.t, fwdPathKeyFor(&key.path, family.IPv4Unicast, 0, raw, false, scratch[:]))
	table := &e.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	return table.owe(key, e.session, family.IPv4Unicast, raw)
}

// decide runs the rounds that the owed prefix needs and reads the path changes
// that the client received, in wire order: "announce" or "withdraw".
func (e *limitedElectionFixture) decide() []string {
	e.t.Helper()
	offset := len(e.conn.written())
	e.rounds()
	var changes []string
	for _, update := range recoveryWrittenUpdates(e.t, e.conn.written()[offset:]) {
		// One path is four octets of identifier and four of prefix.
		for range len(update.WithdrawnRoutes) / 8 {
			changes = append(changes, "withdraw")
		}
		for range len(update.NLRI) / 8 {
			changes = append(changes, "announce")
		}
	}
	return changes
}

// give has the client hold one path of each source.
func (e *limitedElectionFixture) give(sources ...endedReloadSource) {
	e.t.Helper()
	before := e.ranked
	e.ranked = sources
	e.owe()
	require.Len(e.t, e.decide(), len(sources))
	e.requireHolds(sources...)
	e.ranked, e.asked = before, nil
}

// requireHolds proves which sessions' paths the client holds, and no other one.
func (e *limitedElectionFixture) requireHolds(sources ...endedReloadSource) {
	e.t.Helper()
	want := make([]uint64, 0, len(sources))
	for _, source := range sources {
		want = append(want, source.session.sourceReceiptID())
	}
	table := &e.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	got := make([]uint64, 0, len(table.routes))
	for _, entry := range table.routes {
		got = append(got, entry.owner.sourceReceipt)
	}
	require.ElementsMatch(e.t, want, got, "the sessions whose paths the client holds")
}

// TestPathsLimitElectionRanksRetainedPath elects for a client that holds a path of
// a session that ended.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (j), (v) and (w): a held
// path that the electing process retains is ranked with the others. It keeps its
// slot while it is among the best and loses it otherwise. It keeps its slot until
// the end of its session is delivered, and when the electing process has no
// retained lease. When a delivery of that end failed, the client loses it.
// PREVENTS: a long-lived stale path that holds a slot against a fresh one, and a
// client that never loses a path whose marks nobody finished.
// Method: every case reads the client's wire and its Adj-RIB-Out.
func TestPathsLimitElectionRanksRetainedPath(t *testing.T) {
	moved := []string{"withdraw", "announce"}

	t.Run("a fresh path takes the slot of a long-lived one", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retained(e.kept)
		e.level = longLivedStaleLevel
		e.ranked = []endedReloadSource{e.live, e.kept}
		e.owe()
		require.Equal(t, moved, e.decide(), "the client never holds two paths")
		e.requireHolds(e.live)
	})
	t.Run("the best path keeps its slot", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retained(e.kept)
		e.ranked = []endedReloadSource{e.kept, e.live}
		e.owe()
		require.Empty(t, e.decide())
		e.requireHolds(e.kept)
	})
	t.Run("a retained path takes the slot of a path the answer leaves out", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.live)
		owner := e.retained(e.kept)
		e.ranked = []endedReloadSource{e.kept}
		e.owe()
		require.Equal(t, moved, e.decide())
		e.requireHolds(e.kept)
		e.requireReleasable(e.kept, owner)
	})
	t.Run("only another process retains it", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retain(e.kept, endedReloadFirst)
		e.down(e.kept)
		e.delivered(e.kept, true)
		e.ranked = []endedReloadSource{e.live}
		e.owe()
		require.Empty(t, e.decide(), "nobody ranked the path, so nothing outranks it")
		e.requireHolds(e.kept)
	})
	t.Run("the round left its source out", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retained(e.kept)
		older := e.kept.session.sourceReceipt.Load().record.facts.source.generation - 1
		record := e.owe()
		table := &e.dst.adjOut
		table.mu.Lock()
		record.exclude(adjOutExclusion{source: e.kept.peer.sourceOwner, generation: older, departed: older})
		table.mu.Unlock()
		e.ranked = []endedReloadSource{e.kept, e.live}
		require.Empty(t, e.decide(), "a departure of an older session takes no newer path")
		require.Contains(t, e.asked[0].Keys[0].Excluded, e.kept.peer.sourceOwner, "control: the RIB was not asked about the path")
		e.requireHolds(e.kept)
	})
	t.Run("the end is still being delivered", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		e.level = longLivedStaleLevel
		e.ranked = []endedReloadSource{e.live, e.kept}
		e.owe()
		require.Empty(t, e.decide())
		e.requireHolds(e.kept)
		require.Equal(t, 1, e.notes(e.kept))

		e.delivered(e.kept, true)
		require.Equal(t, 1, e.owedCount(), "the close owes the prefix")
		require.Equal(t, moved, e.decide())
		e.requireHolds(e.live)
	})
	t.Run("a delivery failed, another path is left", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		e.delivered(e.kept, false)
		e.ranked = []endedReloadSource{e.kept, e.live}
		e.owe()
		require.Equal(t, moved, e.decide())
		e.requireHolds(e.live)
		require.Len(t, e.asked, 2, "the answer named the failed session alone, so the RIB is asked again")
		require.Contains(t, e.asked[1].Keys[0].Excluded, e.kept.peer.sourceOwner)
	})
	t.Run("a delivery failed, no path is left", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		e.delivered(e.kept, false)
		e.ranked = []endedReloadSource{e.kept}
		e.owe()
		require.Equal(t, []string{"withdraw"}, e.decide())
		e.requireHolds()
	})
	t.Run("a delivery failed, and the client may hold two paths", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 2)
		e.give(e.kept, e.live)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		e.delivered(e.kept, false)
		e.ranked = []endedReloadSource{e.kept, e.live, e.other}
		e.owe()
		require.Equal(t, moved, e.decide(), "the slot goes to the next path, and the live one is left alone")
		e.requireHolds(e.live, e.other)
	})
	t.Run("a delivery failed, and the source is back", func(t *testing.T) {
		e := newLimitedElectionFixture(t, 1)
		e.give(e.kept)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		e.delivered(e.kept, false)
		back := e.returned(e.kept)
		e.ranked = []endedReloadSource{back}
		e.owe()
		require.Equal(t, moved, e.decide(), "the new session's path replaces the old one")
		e.requireHolds(back)
	})
}
