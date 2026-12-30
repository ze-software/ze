// Design: docs/architecture/update-building.md -- an UPDATE outlives the session that sent it
// Related: ended_source_withdrawal.go -- the code under test
// Related: ended_source_rails_test.go -- the withdrawals of such an UPDATE, and the rails used here
// Related: refused_forward_retained_test.go -- the same loss with the real plugins

package reactor

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
)

// ranks has the RIB answer every election with source's route as message received it,
// when the request does not exclude source.
func (e *electionFixture) ranks(source endedReloadSource, message uint64) {
	e.t.Helper()
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		e.ranked = []endedReloadSource{source}
		outcomes := e.answer(request)
		for i := range outcomes {
			for j := range outcomes[i].Survivors {
				outcomes[i].Survivors[j].MessageID = message
			}
		}
		return outcomes, nil
	})
	e.t.Cleanup(owner.Close)
}

// heldMessage is the received message of the one route that the client holds.
func (e *electionFixture) heldMessage() uint64 {
	e.t.Helper()
	table := &e.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	require.Len(e.t, table.routes, 1)
	for _, entry := range table.routes {
		return entry.owner.message
	}
	return 0
}

// TestReplacedRouteOfAnEndedSessionIsElected has a source change a route that the
// client holds, and ends its session before the client was sent the change.
//
// RFC 4271 Section 9.2: "All newly installed routes and all newly unfeasible
// routes for which there is no replacement route SHALL be advertised to its
// peers by means of an UPDATE message."
//
// VALIDATES: the client is sent the version that Ze retains, once the end of the
// session was delivered and under the retained lease. It is sent the route of another
// source, or the withdrawal, when the election finds that. Both rails do it.
// PREVENTS: a client left on the version that the source replaced.
// MUTATION: endedPathsOf and namedPaths leave the announced routes out; no prefix is
// then owed.
func TestReplacedRouteOfAnEndedSessionIsElected(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run("retained, while the end is being delivered/"+endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.live, electionPrefix)
			e.ranks(e.live, endedWithdrawalNewer)
			owner := e.retain(e.live, endedReloadStore)
			offset := len(e.conn.written())
			e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
			e.endLate(queued, e.dst)
			require.Equal(t, 1, e.owedCount(), "the prefix is owed to an election")
			e.rounds()
			announced, withdrawn := e.sentSince(offset)
			require.Empty(t, announced, "nobody knows yet whether Ze retains the route")
			require.Empty(t, withdrawn)
			require.Equal(t, 1, e.notes(e.live), "the end of the delivery asks again")

			e.delivered(e.live, true)
			require.Equal(t, 1, e.owedCount())
			e.rounds()
			announced, withdrawn = e.sentSince(offset)
			require.Equal(t, []string{electionPrefix}, announced)
			require.Empty(t, withdrawn, "the client never loses the prefix")
			require.Equal(t, endedWithdrawalNewer, e.heldMessage(), "the client holds the changed version")
			e.requireReleasable(e.live, owner)
		})
		t.Run("another source/"+endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.live, electionPrefix)
			e.ranked = []endedReloadSource{e.other}
			offset := len(e.conn.written())
			e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
			e.endLate(queued, e.dst)
			e.rounds()
			announced, withdrawn := e.sentSince(offset)
			require.Equal(t, []string{electionPrefix}, announced)
			require.Empty(t, withdrawn)
			require.Same(t, e.other.peer, e.holder())
		})
		t.Run("no route is left/"+endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.live, electionPrefix)
			offset := len(e.conn.written())
			e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
			e.endLate(queued, e.dst)
			e.rounds()
			announced, withdrawn := e.sentSince(offset)
			require.Empty(t, announced)
			require.Equal(t, []string{electionPrefix}, withdrawn)
			require.Nil(t, e.holder())
		})
		t.Run("export policy denies the prefix/"+endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.live, electionPrefix)
			e.ranked = []endedReloadSource{e.other}
			e.deny(electionPrefix)
			offset := len(e.conn.written())
			e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
			e.endLate(queued, e.dst)
			e.rounds()
			announced, withdrawn := e.sentSince(offset)
			require.Empty(t, announced)
			require.Equal(t, []string{electionPrefix}, withdrawn)
			require.Nil(t, e.holder())
		})
	}
	t.Run("retained, after the end was delivered", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.ranks(e.live, endedWithdrawalNewer)
		offset := len(e.conn.written())
		e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
		owner := e.retained(e.live)
		e.forward(endedWithdrawalNewer, e.dst)
		e.drain()
		e.rounds()
		announced, withdrawn := e.sentSince(offset)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Equal(t, endedWithdrawalNewer, e.heldMessage())
		e.requireReleasable(e.live, owner)
	})
}

// TestReplacedRouteStaysAtAnAddPathClient is the same change at a client with
// ADD-PATH, for which no election runs. The source sends the route again on the session
// that the client was sent it from, or on its next one.
//
// VALIDATES: the client is sent nothing, and keeps the path that it was sent from each
// source. The purge of bgp-rib that ends the retention takes that path back.
// PREVENTS: a client that loses a path which Ze retains, because the source came back,
// sent its table again and was lost once more.
// MUTATION: endedWithdrawals judges an announced path only for a key without ADD-PATH
// (`if paths[i].announced && !key.addPath`); the client is then sent the withdrawal.
func TestReplacedRouteStaysAtAnAddPathClient(t *testing.T) {
	for _, queued := range []bool{false, true} {
		for _, returned := range []bool{false, true} {
			session := "the same session"
			if returned {
				session = "the next session"
			}
			t.Run(session+"/"+endedRailName(queued), func(t *testing.T) {
				e := newElectionFixture(t)
				client, conn := e.client(true)
				held := make(map[*Peer]uint64)
				for i, source := range []endedReloadSource{e.live, e.other} {
					id := uint64(10 + i)
					e.receive(source, id, e.announcement(source, electionPrefix))
					e.forward(id, client)
					held[source.peer] = id
				}
				e.drain()
				if returned {
					e.returnLive()
				}

				offset := len(conn.written())
				e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
				e.endLate(queued, client)
				require.Empty(t, updateBodies(t, conn.written()[offset:]))
				sent := make(map[*Peer]uint64)
				client.adjOut.mu.Lock()
				defer client.adjOut.mu.Unlock()
				for _, entry := range client.adjOut.routes {
					sent[entry.owner.source] = entry.owner.message
				}
				require.Equal(t, held, sent, "the client holds the path it was sent from each source")
			})
		}
	}
}

// returnLive ends the session of the live source, and brings the source back on its
// next one.
func (e *electionFixture) returnLive() {
	e.t.Helper()
	e.down(e.live)
	e.delivered(e.live, true)
	e.live = e.returned(e.live)
}

// TestRouteSentAgainBeforeTheNextLossStays has a source return, send the client's route
// again unchanged, and be lost before the client was sent it. This is each route of a
// table when a peer is lost twice in a short time.
//
// VALIDATES: a client without ADD-PATH is never sent a withdrawal. It is sent the
// retained route once more, when the end of the session was delivered.
// PREVENTS: a route that flaps at the client for each loss of its source.
// MUTATION: endedPathsOf and namedPaths leave the announced routes out; the prefix is
// then not owed, and the client keeps the version of the first session.
func TestRouteSentAgainBeforeTheNextLossStays(t *testing.T) {
	for _, queued := range []bool{false, true} {
		t.Run(endedRailName(queued), func(t *testing.T) {
			e := newElectionFixture(t)
			e.hold(e.live, electionPrefix)
			e.returnLive()
			e.ranks(e.live, endedWithdrawalNewer)
			owner := e.retain(e.live, endedReloadStore)
			offset := len(e.conn.written())
			e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
			e.endLate(queued, e.dst)
			require.Equal(t, 1, e.owedCount(), "the prefix is owed to an election")
			e.rounds()
			announced, withdrawn := e.sentSince(offset)
			require.Empty(t, announced, "nobody knows yet whether Ze retains the route")
			require.Empty(t, withdrawn)

			e.delivered(e.live, true)
			e.rounds()
			announced, withdrawn = e.sentSince(offset)
			require.Equal(t, []string{electionPrefix}, announced, "one repeat of the route")
			require.Empty(t, withdrawn, "the client never loses the prefix")
			require.Equal(t, endedWithdrawalNewer, e.heldMessage())
			e.requireReleasable(e.live, owner)
		})
	}
}

// TestReplacedRouteLeavesWhatTheClientWasSentSince forwards the change of an ended
// session to a client that does not hold an earlier version of it.
//
// VALIDATES: the version that the UPDATE itself announced stays, and so does the route
// of the source's next session. An UPDATE that waited for an earlier session of the
// client says nothing about the present one.
// PREVENTS: a late change that takes a route which stands from the client.
// MUTATION: endedWithdrawals drops the comparison with the same message; the first
// case then owes the prefix.
func TestReplacedRouteLeavesWhatTheClientWasSentSince(t *testing.T) {
	unchanged := func(t *testing.T, e *electionFixture, offset int) {
		t.Helper()
		announced, withdrawn := e.sentSince(offset)
		require.Empty(t, announced)
		require.Empty(t, withdrawn)
		require.Zero(t, e.owedCount())
		require.Same(t, e.live.peer, e.holder())
	}
	t.Run("the client was sent the change", func(t *testing.T) {
		e := newElectionFixture(t)
		e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
		e.forward(endedWithdrawalNewer, e.dst)
		e.drain()
		require.Equal(t, endedWithdrawalNewer, e.heldMessage(), "control: the client holds the change")
		offset := len(e.conn.written())
		e.down(e.live)
		e.forward(endedWithdrawalNewer, e.dst)
		e.drain()
		unchanged(t, e, offset)
	})
	t.Run("the source is back and sent the route again", func(t *testing.T) {
		e := newElectionFixture(t)
		e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
		e.hold(e.returned(e.live), electionPrefix)
		offset := len(e.conn.written())
		e.forward(endedWithdrawalNewer, e.dst)
		e.drain()
		unchanged(t, e, offset)
	})
	t.Run("the client has a new session", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		update := e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
		e.down(e.live)
		paths, announces, err := endedPathsOf(update)
		require.NoError(t, err)
		require.True(t, announces)
		require.Len(t, paths, 1)
		offset := len(e.conn.written())
		item := fwdItem{peer: e.dst, session: new(Session), authority: adjOutForwarded,
			receivedPeer: update.receivedPeer, receivedGeneration: update.receivedGeneration,
			sourceMessageID: endedWithdrawalNewer, endedPaths: paths}
		e.session.writeMu.Lock()
		err = e.session.writeEndedWithdrawals(&item)
		e.session.writeMu.Unlock()
		require.NoError(t, err)
		unchanged(t, e, offset)
	})
}

// TestReplacedRouteMovesTheQuestionOfAnOwedPrefix ends the session of a source while
// the client already owes the prefix to an election.
//
// VALIDATES: a round that asked the RIB before it applied the change cannot settle the
// prefix, so the next round asks again.
// PREVENTS: the replaced version confirmed by an answer that is older than the change.
// MUTATION: endedWithdrawals leaves the epoch of the record; the round then settles
// the prefix with its old answer, and the client is not sent the change.
func TestReplacedRouteMovesTheQuestionOfAnOwedPrefix(t *testing.T) {
	e := newElectionFixture(t)
	e.hold(e.live, electionPrefix)
	held := e.heldMessage()
	e.receive(e.live, endedWithdrawalNewer, e.announcement(e.live, electionPrefix))
	asked := 0
	ranking := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		asked++
		e.ranked = []endedReloadSource{e.live}
		outcomes := e.answer(request)
		message := endedWithdrawalNewer
		if asked == 1 {
			// The change, the end of the session and its delivery pass this lookup.
			message = held
			e.retained(e.live)
			e.forward(endedWithdrawalNewer, e.dst)
			e.drain()
		}
		for i := range outcomes {
			for j := range outcomes[i].Survivors {
				outcomes[i].Survivors[j].MessageID = message
			}
		}
		return outcomes, nil
	})
	t.Cleanup(ranking.Close)
	offset := len(e.conn.written())
	recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
	e.rounds()
	require.Greater(t, asked, 1, "the first answer was older than the change")
	announced, withdrawn := e.sentSince(offset)
	require.Equal(t, []string{electionPrefix}, announced)
	require.Empty(t, withdrawn)
	require.Equal(t, endedWithdrawalNewer, e.heldMessage())
}
