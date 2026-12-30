// Design: docs/architecture/plugin/rib-storage-design.md -- an election may send a route of a session that ended
// Related: source_receipt_election.go -- the token and the notes under test
// Related: retained_cleanup.go -- the withdrawal at the end of the electing process
// Related: policy_reload_ended_source_test.go -- the fixture: real processes, leases and a client's wire

package reactor

import (
	"context"
	"encoding/hex"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/wireu"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
)

// electionPrefix is the prefix that every source of an electionFixture offers.
const electionPrefix = "198.18.2.0/24"

// electionFixture is one client whose election rounds the test runs itself.
// kept is the neighbor that restarts (A), live offers the same prefixes (B), and
// other is a third source. The endedReloadStore process answers elections, and
// endedReloadFirst stands for bgp-rr, which holds leases too and answers none.
type electionFixture struct {
	*endedReloadFixture
	worker *recoveryWorker
	// ranked is the RIB's order for every prefix: the answer names each source
	// that the request does not exclude.
	ranked []endedReloadSource
	level  uint8 // The stale level of kept's routes in the answer.
	asked  []ribevents.RecoveryRequest
	// onLookup runs in the RIB lookup, once.
	onLookup func()
}

func newElectionFixture(t *testing.T) *electionFixture {
	t.Helper()
	e := &electionFixture{endedReloadFixture: newEndedReloadFixture(t, "", endedReloadFirst)}
	attachRecoveryOwner(t, e.r, e.live.peer, e.kept.peer, e.other.peer)
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	done := make(chan struct{})
	close(done) // joinRecovery waits for no goroutine: the test runs the rounds.
	e.worker = &recoveryWorker{adapter: &reactorAPIAdapter{r: e.r}, peer: e.dst, session: e.session,
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), done: done}
	e.session.recovery.Store(e.worker)
	// The first write of a session binds the client's table to it, and Ze owes a
	// prefix only on a bound table. The tests owe the first one with no write
	// before it, and a round reads no prefix from a table of another session.
	_, bound := e.dst.adjOut.currentOutputCut(e.session)
	require.True(t, bound, "the client's table belongs to its session")
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		seen := request
		seen.Keys = slices.Clone(request.Keys)
		e.asked = append(e.asked, seen)
		if hook := e.onLookup; hook != nil {
			e.onLookup = nil
			hook()
		}
		return e.answer(request), nil
	})
	t.Cleanup(owner.Close)
	return e
}

func (e *electionFixture) answer(request ribevents.RecoveryRequest) []ribevents.RecoveryOutcome {
	outcomes := make([]ribevents.RecoveryOutcome, len(request.Keys))
	for i := range request.Keys {
		outcomes[i].NLRI = request.Keys[i].NLRI
		for _, source := range e.ranked {
			if slices.Contains(request.Keys[i].Excluded, source.peer.sourceOwner) {
				continue
			}
			if request.Limit != 0 && len(outcomes[i].Survivors) == int(request.Limit) {
				break // bgp-rib names at most the limit.
			}
			outcomes[i].Survivors = append(outcomes[i].Survivors, e.survivorOf(source, request.Keys[i].NLRI))
		}
		outcomes[i].Withdraw = len(outcomes[i].Survivors) == 0
	}
	return outcomes
}

func (e *electionFixture) survivorOf(source endedReloadSource, raw []byte) ribevents.RecoveryRoute {
	route := e.route(source, electionPrefix)
	attrs, err := hex.DecodeString(route.AttrHex)
	require.NoError(e.t, err)
	nextHop, err := hex.DecodeString(route.NextHopHex)
	require.NoError(e.t, err)
	survivor := ribevents.RecoveryRoute{Source: source.peer.settings.Address, SourceOwner: route.SourceOwner,
		SourceReceipt: route.SourceReceipt, SourcePolicyEpoch: route.SourcePolicyEpoch,
		MessageID: 100 + route.SourceReceipt, NLRI: slices.Clone(raw), Attributes: attrs, NextHop: nextHop}
	if source.peer == e.kept.peer {
		survivor.StaleLevel = e.level
	}
	return survivor
}

func electionNLRI(prefix string) []byte {
	parsed := netip.MustParsePrefix(prefix)
	octets := parsed.Addr().As4()
	return []byte{24, octets[0], octets[1], octets[2]}
}

// elect owes prefixes and runs rounds until the client is owed nothing. It
// returns what the client received.
func (e *electionFixture) elect(prefixes ...string) (announced, withdrawn []string) {
	e.t.Helper()
	for _, prefix := range prefixes {
		recoveryOweForTest(e.t, e.dst, e.session, electionNLRI(prefix))
	}
	return e.settle()
}

// settle runs the rounds that the owed prefixes need.
func (e *electionFixture) settle() (announced, withdrawn []string) {
	e.t.Helper()
	offset := len(e.conn.written())
	e.rounds()
	return e.sentSince(offset)
}

// rounds decides until the client is owed nothing.
func (e *electionFixture) rounds() {
	e.t.Helper()
	for rounds := 0; e.owedCount() != 0; rounds++ {
		require.Less(e.t, rounds, 8, "the prefixes never left the owed set")
		_, err := e.worker.round()
		require.NoError(e.t, err)
	}
}

// returned establishes a new session of source, which ended.
func (e *electionFixture) returned(source endedReloadSource) endedReloadSource {
	e.t.Helper()
	session := sourceSessionFixture(e.t, source.peer)
	require.NoError(e.t, session.captureSourceReceipt(source.peer, &sourceReceipts))
	e.t.Cleanup(session.closeSourceReceipt)
	return endedReloadSource{peer: source.peer, session: session}
}

func (e *electionFixture) owedCount() int {
	table := &e.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	return len(table.owed)
}

// hold gives the client source's route for each prefix.
func (e *electionFixture) hold(source endedReloadSource, prefixes ...string) {
	e.t.Helper()
	before := e.ranked
	e.ranked = []endedReloadSource{source}
	announced, withdrawn := e.elect(prefixes...)
	require.ElementsMatch(e.t, prefixes, announced)
	require.Empty(e.t, withdrawn)
	e.ranked, e.asked = before, nil
}

// down ends source's session. Its end is still being delivered.
func (e *electionFixture) down(source endedReloadSource) {
	source.peer.state.Store(int32(PeerStateStopped))
}

// delivered ends the delivery of source's end, as sessionDown does: the record
// of a complete delivery first, then the close of the receipt.
func (e *electionFixture) delivered(source endedReloadSource, complete bool) {
	if complete {
		source.session.sourceReceipt.Load().PeerDownHandled()
	}
	source.session.closeSourceReceipt()
}

// retained ends source under the electing process's retention.
func (e *electionFixture) retained(source endedReloadSource) plugin.SelectedOwner {
	e.t.Helper()
	owner := e.retain(source, endedReloadStore)
	e.down(source)
	e.delivered(source, true)
	return owner
}

// requireReleasable proves that no round holds a token of source's lease: its
// revocation ends without waiting.
func (e *electionFixture) requireReleasable(source endedReloadSource, owner plugin.SelectedOwner) {
	e.t.Helper()
	ended, cancel := context.WithCancel(e.t.Context())
	cancel() // A revocation that would wait for a write reports the context's end.
	require.NoError(e.t, sourceReceipts.releaseOwned(ended, source.session.sourceReceiptID(), owner))
}

func (e *electionFixture) notes(source endedReloadSource) int {
	sourceReceipts.mu.Lock()
	defer sourceReceipts.mu.Unlock()
	return len(source.session.sourceReceipt.Load().record.notes)
}

// TestElectionSendsRetainedWinnerUnderLease elects a route whose source session
// ended.
//
// VALIDATES: spec-bgp-graceful-restart-rfc-defects AC-27 (a), (f), (p) and (q):
// the route the electing process retains is written with the facts of the
// session that received it, also when the source has a new session.
// PREVENTS: the client left without a prefix that Ze still retains, and a
// retained route sent without a right to it.
// Method: the client holds B's route, B leaves, and the RIB's answer names A.
func TestElectionSendsRetainedWinnerUnderLease(t *testing.T) {
	leave := func(e *electionFixture, ranked ...endedReloadSource) (announced, withdrawn []string) {
		e.ranked = ranked
		return e.elect(electionPrefix)
	}

	t.Run("retained", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		owner := e.retained(e.kept)
		announced, withdrawn := leave(e, e.kept)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn, "the client never loses the prefix")
		require.Same(t, e.kept.peer, e.holder())
		e.requireReleasable(e.kept, owner)
	})
	t.Run("the source is back", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.retained(e.kept)
		old := e.kept.peer.forwardGeneration.Load()
		sourceSessionFixture(t, e.kept.peer) // Established again, with a session of its own.
		require.NotEqual(t, old, e.kept.peer.forwardGeneration.Load())
		announced, withdrawn := leave(e, e.kept)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		table := &e.dst.adjOut
		table.mu.Lock()
		defer table.mu.Unlock()
		for _, entry := range table.routes {
			require.Equal(t, old, entry.owner.generation, "the route belongs to the session that received it")
			require.Equal(t, e.kept.session.sourceReceiptID(), entry.owner.sourceReceipt)
		}
	})
	t.Run("the import policy was replaced", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.retained(e.kept)
		stale := e.survivorOf(e.kept, electionNLRI(electionPrefix))
		e.kept.peer.sourcePolicyEpoch.Add(1)
		owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
			return recoverySurvivorAnswer(request, request.Keys[0].NLRI, stale), nil
		})
		t.Cleanup(owner.Close)
		announced, withdrawn := e.elect(electionPrefix)
		require.Empty(t, announced)
		require.Equal(t, []string{electionPrefix}, withdrawn)
	})
	t.Run("nothing retained", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.down(e.kept)
		e.delivered(e.kept, true)
		announced, withdrawn := leave(e, e.kept)
		require.Empty(t, announced)
		require.Equal(t, []string{electionPrefix}, withdrawn)
		require.Len(t, e.asked, 1, "the answer's next route is tried without another lookup")
	})
	t.Run("another process retains it", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.retain(e.kept, endedReloadFirst)
		e.down(e.kept)
		e.delivered(e.kept, true)
		announced, withdrawn := leave(e, e.kept, e.other)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.other.peer, e.holder(), "a lease of bgp-rr gives an election no right")
	})
	t.Run("a live winner asks for no token", func(t *testing.T) {
		e := newElectionFixture(t)
		e.retained(e.kept)
		announced, _ := leave(e, e.live, e.kept)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Same(t, e.live.peer, e.holder())
		record := e.kept.session.sourceReceipt.Load().record
		sourceReceipts.mu.Lock()
		defer sourceReceipts.mu.Unlock()
		for _, lease := range record.leases {
			require.Zero(t, lease.next, "a token was taken for a route nobody writes")
		}
	})
}

// TestElectionTokenReturnedOnEveryExit ends one round in each way it can end.
//
// VALIDATES: R-32: the write token of a retained session is back after each
// one, and a round that waits for the client's writer holds none.
// PREVENTS: a purge of that source waiting for a round that is over.
// Method: after each exit the lease is released under a context that already
// ended, which fails when a token is still out.
func TestElectionTokenReturnedOnEveryExit(t *testing.T) {
	start := func(t *testing.T) (*electionFixture, plugin.SelectedOwner) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		owner := e.retained(e.kept)
		e.ranked = []endedReloadSource{e.kept}
		return e, owner
	}
	t.Run("written", func(t *testing.T) {
		e, owner := start(t)
		announced, _ := e.elect(electionPrefix)
		require.Equal(t, []string{electionPrefix}, announced)
		e.requireReleasable(e.kept, owner)
	})
	t.Run("refused by the export chain", func(t *testing.T) {
		e, owner := start(t)
		e.deny(electionPrefix)
		_, withdrawn := e.elect(electionPrefix)
		require.Equal(t, []string{electionPrefix}, withdrawn)
		e.requireReleasable(e.kept, owner)
	})
	t.Run("an equal copy", func(t *testing.T) {
		e, owner := start(t)
		e.elect(electionPrefix)
		announced, withdrawn := e.elect(electionPrefix)
		require.Empty(t, announced, "the client holds this route already")
		require.Empty(t, withdrawn)
		e.requireReleasable(e.kept, owner)
	})
	t.Run("canceled", func(t *testing.T) {
		e, owner := start(t)
		e.onLookup = e.worker.cancel
		recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		_, err := e.worker.round()
		require.ErrorIs(t, err, context.Canceled)
		require.NoError(t, e.r.fwdPool.barrierPeer(e.context(), e.dst.Settings().PeerKey()))
		e.requireReleasable(e.kept, owner)
	})
	t.Run("the client's session closed", func(t *testing.T) {
		e, owner := start(t)
		e.onLookup = func() { e.session.tearingDown.Store(true) }
		recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		_, err := e.worker.round()
		require.NoError(t, err)
		require.NoError(t, e.r.fwdPool.barrierPeer(e.context(), e.dst.Settings().PeerKey()))
		e.requireReleasable(e.kept, owner)
	})
	t.Run("queued behind the client's writer", func(t *testing.T) {
		e, owner := start(t)
		judged := make(chan struct{})
		e.whenJudged(electionPrefix, func() { close(judged) })
		recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		offset := len(e.conn.written())
		e.session.writeMu.Lock()
		// A failure below MUST free the writer too, or the cleanup waits for it.
		free := sync.OnceFunc(e.session.writeMu.Unlock)
		defer free()
		ended := make(chan error, 1)
		go func() {
			_, err := e.worker.round()
			ended <- err
		}()
		limit := e.context()
		select {
		case <-judged:
		case err := <-ended:
			t.Fatalf("the round ended before the export chain judged the route: %v", err)
		case <-limit.Done():
			t.Fatal("the export chain never judged the retained route")
		}
		e.requireReleasable(e.kept, owner) // The purge does not wait for the round.
		free()
		select {
		case err := <-ended:
			require.NoError(t, err)
		case <-limit.Done():
			t.Fatal("the round did not end once the client's writer was free")
		}
		e.settle()
		announced, withdrawn := e.sentSince(offset)
		require.Empty(t, announced, "the purge ended the right to send the route")
		require.Equal(t, []string{electionPrefix}, withdrawn)
	})
}

// TestElectedRetainedRouteWritesPolicyRemovals writes the source removals that an
// export policy added to an elected retained route.
//
// VALIDATES: AC-27 (a): the writer takes them as it takes those of a live route.
// PREVENTS: a write error, which resets the client's session.
// Method: the client holds A's route and A's session ends. The writer gets the
// removal that prepareFwdPolicyRemovals stages, marked as queueRecovery marks it.
// Another source can replace the route, so the removal is owed to an election.
func TestElectedRetainedRouteWritesPolicyRemovals(t *testing.T) {
	e := newElectionFixture(t)
	e.hold(e.kept, electionPrefix)
	e.retained(e.kept)
	record := e.kept.session.sourceReceipt.Load().record
	source := &record.facts.source
	nlri := electionNLRI(electionPrefix)
	announced := wireu.NewWireUpdate(ownershipRailBody(family.IPv4Unicast, false, nlri, 1), source.ctxID)
	received := &ReceivedUpdate{WireUpdate: announced, receivedPeer: e.kept.peer, receivedGeneration: source.generation,
		SourcePolicyEpoch: e.kept.peer.sourcePolicyEpoch.Load(), SourceReceipt: record.id, SourceOwner: record.facts.peerOwner}
	item := fwdItem{peer: e.dst, session: e.session, authority: adjOutRecovery,
		receivedPeer: received.receivedPeer, receivedGeneration: received.receivedGeneration,
		sourceReceipt: received.SourceReceipt, sourcePolicyEpoch: received.SourcePolicyEpoch}
	defer e.r.fwdPool.releaseItem(&item)
	removals := [][]byte{ownershipRailBody(family.IPv4Unicast, true, nlri, 0)}
	require.NoError(t, prepareFwdPolicyRemovals(&item, received, announced, removals, e.dst.forwardFacts()))
	require.Len(t, item.policyRemovals, 1)
	item.retainedSource = true
	e.session.writeMu.Lock()
	err := e.session.writePolicyRemovals(&item)
	e.session.writeMu.Unlock()
	require.NoError(t, err)
	require.Equal(t, 1, e.owedCount())
}

// TestElectionRacesPurge ends A's retention while an election that chose A is in
// progress.
//
// VALIDATES: AC-27 (l): the client ends on the next route, or on none.
// PREVENTS: a client that keeps a purged route.
// Method: the lease is released once the export chain judges A's route, which
// is after the lookup and before the write.
func TestElectionRacesPurge(t *testing.T) {
	race := func(t *testing.T, next bool) (e *electionFixture, announced, withdrawn []string) {
		e = newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		owner := e.retained(e.kept)
		e.ranked = []endedReloadSource{e.kept}
		if next {
			e.ranked = append(e.ranked, e.other)
		}
		e.whenJudged(electionPrefix, func() { e.purge(e.kept, owner) })
		announced, withdrawn = e.elect(electionPrefix)
		return e, announced, withdrawn
	}
	t.Run("another route", func(t *testing.T) {
		e, announced, withdrawn := race(t, true)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Same(t, e.other.peer, e.holder())
		require.Empty(t, withdrawn)
	})
	t.Run("no route", func(t *testing.T) {
		_, announced, withdrawn := race(t, false)
		require.Empty(t, announced)
		require.Equal(t, []string{electionPrefix}, withdrawn)
	})
}

// TestElectionMeetsNewRouteOfReturnedSource has A come back and announce the prefix
// while an election that chose its old route is in progress.
//
// VALIDATES: AC-27 (m): the client ends on A's new route.
// PREVENTS: the old route written last.
// Method: A returns once the export chain judges the old route.
func TestElectionMeetsNewRouteOfReturnedSource(t *testing.T) {
	e := newElectionFixture(t)
	e.hold(e.live, electionPrefix)
	e.retained(e.kept)
	e.ranked = []endedReloadSource{e.kept}
	var back endedReloadSource
	e.whenJudged(electionPrefix, func() {
		back = e.returned(e.kept)
		adjOutTestForward(t, e.dst, back.peer, electionNLRI(electionPrefix), 900)
		e.ranked = []endedReloadSource{back}
	})
	_, withdrawn := e.elect(electionPrefix)
	require.Empty(t, withdrawn)
	require.Len(t, e.asked, 2, "the new announcement asks for another election")
	table := &e.dst.adjOut
	table.mu.Lock()
	defer table.mu.Unlock()
	require.Len(t, table.routes, 1)
	for _, entry := range table.routes {
		require.Equal(t, back.session.sourceReceiptID(), entry.owner.sourceReceipt)
	}
}

// TestElectionDoesNotWaitForRetentionDecision runs an election after A's
// session ended and before anybody knows whether its routes are retained.
//
// VALIDATES: AC-27 (k) and R-34: the client gets the next route or the
// withdrawal at once. The prefix is noted, and the close of A's receipt owes it
// again exactly once.
// PREVENTS: an election that waits, and a client that stays without a route
// that Ze retains.
func TestElectionDoesNotWaitForRetentionDecision(t *testing.T) {
	t.Run("then it is retained", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.down(e.kept)
		e.ranked = []endedReloadSource{e.kept}
		announced, withdrawn := e.elect(electionPrefix)
		require.Empty(t, announced)
		require.Equal(t, []string{electionPrefix}, withdrawn)
		require.Equal(t, 1, e.notes(e.kept))

		e.retain(e.kept, endedReloadStore)
		require.Zero(t, e.owedCount(), "a lease retained while the receipt is open owes nothing")
		e.delivered(e.kept, true)
		require.Equal(t, 1, e.owedCount(), "the close owes the noted prefix")
		announced, withdrawn = e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.kept.peer, e.holder())
		e.delivered(e.kept, true)
		require.Zero(t, e.owedCount(), "a note is acted on once")
	})
	t.Run("then nothing is retained", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.down(e.kept)
		e.ranked = []endedReloadSource{e.kept, e.other}
		announced, withdrawn := e.elect(electionPrefix)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.other.peer, e.holder())

		e.delivered(e.kept, true)
		require.Equal(t, 1, e.owedCount())
		announced, withdrawn = e.settle()
		require.Empty(t, announced, "the client already holds the answer")
		require.Empty(t, withdrawn)
	})
	t.Run("the receipt closes before the round settles", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.retain(e.kept, endedReloadStore)
		// A's session ends once its route is judged, so admit finds it ended,
		// and the receipt has closed when settle tests it.
		e.whenJudged(electionPrefix, func() {
			e.down(e.kept)
			e.delivered(e.kept, true)
		})
		e.ranked = []endedReloadSource{e.kept}
		announced, withdrawn := e.elect(electionPrefix)
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Len(t, e.asked, 2, "the first round leaves the prefix owed, and the second sends the retained route")
		for _, request := range e.asked {
			require.Empty(t, request.Keys[0].Excluded, "a closed receipt excludes nobody")
		}
	})
	t.Run("a departure excluded it", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.down(e.kept)
		_, record := recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		generation := e.kept.session.sourceReceipt.Load().record.facts.source.generation
		table := &e.dst.adjOut
		table.mu.Lock()
		record.exclude(adjOutExclusion{source: e.kept.peer.sourceOwner, generation: generation, departed: generation})
		table.mu.Unlock()
		e.ranked = []endedReloadSource{e.kept, e.other}
		announced, withdrawn := e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.other.peer, e.holder())
		require.Zero(t, e.notes(e.kept), "a source that departed is not passed over")
		e.delivered(e.kept, true)
		require.Zero(t, e.owedCount())
	})
	t.Run("nobody answers elections", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.down(e.kept)
		e.ranked = []endedReloadSource{e.kept}
		e.elect(electionPrefix)
		require.Equal(t, 1, e.notes(e.kept))
		e.session.recovery.Store(nil)
		e.delivered(e.kept, true)
		require.Zero(t, e.owedCount(), "a prefix owed to nobody would reset the client's session")
	})
	t.Run("the daemon stops", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.live, electionPrefix)
		e.down(e.kept)
		e.ranked = []endedReloadSource{e.kept}
		e.elect(electionPrefix)
		e.r.mu.Lock()
		e.r.stopping = true
		e.r.mu.Unlock()
		e.delivered(e.kept, true)
		require.Zero(t, e.owedCount())
	})
}

// TestElectionExclusionLiftedAtClose proves which part of an exclusion the
// close of a receipt ends.
//
// VALIDATES: R-34: the election's exclusion of that session goes, and what a
// departure excluded stays.
// PREVENTS: a departed source elected again because its receipt closed.
func TestElectionExclusionLiftedAtClose(t *testing.T) {
	var record adjOutOwed
	record.exclude(adjOutExclusion{source: 7, generation: 12, receipt: 3})
	record.exclude(adjOutExclusion{source: 8, generation: 5, departed: 5})
	record.exclude(adjOutExclusion{source: 8, generation: 12, receipt: 4})
	record.liftElection(9)
	require.Len(t, record.excluded, 2, "another session's receipt lifts nothing")
	record.liftElection(3)
	_, excluded := record.exclusionOf(7)
	require.False(t, excluded)
	record.liftElection(4)
	departed, excluded := record.exclusionOf(8)
	require.True(t, excluded, "the departure still holds")
	require.Equal(t, adjOutExclusion{source: 8, generation: 5, departed: 5}, departed)
}

// TestElectionNotesHeldRouteOfEndingSource runs an election for a route that the
// client already holds from a session that is ending.
//
// VALIDATES: AC-27 (t) and (u): nothing is written and nobody is excluded, the
// prefix is noted, and the close owes it again.
// PREVENTS: the prefix forgotten as held, so that the route's later state never
// reaches the client.
func TestElectionNotesHeldRouteOfEndingSource(t *testing.T) {
	start := func(t *testing.T) *electionFixture {
		e := newElectionFixture(t)
		e.hold(e.kept, electionPrefix)
		e.retain(e.kept, endedReloadStore)
		e.down(e.kept)
		e.ranked = []endedReloadSource{e.kept, e.live}
		announced, withdrawn := e.elect(electionPrefix)
		require.Empty(t, announced)
		require.Empty(t, withdrawn)
		require.Len(t, e.asked, 1)
		require.Equal(t, 1, e.notes(e.kept))
		return e
	}
	t.Run("retained", func(t *testing.T) {
		e := start(t)
		e.delivered(e.kept, true)
		require.Equal(t, 1, e.owedCount())
		announced, withdrawn := e.settle()
		require.Empty(t, announced, "the client holds the same route")
		require.Empty(t, withdrawn)
		require.Same(t, e.kept.peer, e.holder())
	})
	t.Run("a fresh route ranks first after the marks", func(t *testing.T) {
		e := start(t)
		e.level = longLivedStaleLevel
		e.ranked = []endedReloadSource{e.live, e.kept}
		e.delivered(e.kept, true)
		announced, withdrawn := e.settle()
		require.Equal(t, []string{electionPrefix}, announced)
		require.Empty(t, withdrawn)
		require.Same(t, e.live.peer, e.holder())
	})
	t.Run("the close meets a decision that is not settled", func(t *testing.T) {
		e := newElectionFixture(t)
		e.hold(e.kept, electionPrefix)
		e.retained(e.kept)
		key, record := recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
		held := recoveryAdmitKey{key: key, record: record, epoch: record.epoch, outcome: recoveryKeyHeld}
		held.pass(e.kept.session.sourceReceiptID())
		admission := e.worker.adapter.newRecoveryAdmission(t.Context(), e.dst, e.session, []recoveryAdmitKey{held})
		admission.settle()
		require.Same(t, record, recoveryOwedRecord(e.dst, key), "no round settles a prefix as held on a closed receipt")
		require.Empty(t, record.excluded)
	})
}

// TestFailedDownDeliveryKeepsSourceOutOfElections closes A's receipt without the
// record that every process handled the end.
//
// VALIDATES: AC-27 (w): no election sends or keeps A's route, although its lease
// is retained. The client gets the next route or the withdrawal, and a route of
// A's next session.
// PREVENTS: a route sent without the marks that bgp-gr did not finish.
// Method: every case reads the client's wire.
func TestFailedDownDeliveryKeepsSourceOutOfElections(t *testing.T) {
	for _, tt := range []struct {
		name      string
		next      bool
		noted     bool
		holdsKept bool
	}{
		{name: "the client holds B, none left"},
		{name: "the client holds B, a third route", next: true},
		{name: "the client holds A, none left", noted: true, holdsKept: true},
		{name: "the client holds A, a third route", noted: true, holdsKept: true, next: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newElectionFixture(t)
			first := e.live
			if tt.holdsKept {
				first = e.kept
			}
			e.hold(first, electionPrefix)
			e.retain(e.kept, endedReloadStore)
			e.down(e.kept)
			e.ranked = []endedReloadSource{e.kept}
			if tt.next {
				e.ranked = append(e.ranked, e.other)
			}
			offset := len(e.conn.written())
			if tt.noted {
				e.elect(electionPrefix)
				e.delivered(e.kept, false)
				e.settle()
			} else {
				e.delivered(e.kept, false)
				e.elect(electionPrefix)
			}
			announced, withdrawn := e.sentSince(offset)
			if tt.next {
				require.Equal(t, []string{electionPrefix}, announced)
				require.Empty(t, withdrawn)
				require.Same(t, e.other.peer, e.holder())
			} else {
				require.Empty(t, announced)
				require.Equal(t, []string{electionPrefix}, withdrawn)
			}

			back := e.returned(e.kept)
			e.ranked = []endedReloadSource{e.kept, back} // The old route ranks first.
			announced, withdrawn = e.elect(electionPrefix)
			require.Equal(t, []string{electionPrefix}, announced, "a route of the next session can be elected")
			require.Empty(t, withdrawn)
			require.Same(t, e.kept.peer, e.holder())
		})
	}
}

// TestLimitedElectionExcludesEndedSessionOnce proves the step that a client with
// a PATHS-LIMIT needs: the RIB's answer holds at most the limit, so the round
// excludes the ended session and asks again.
//
// VALIDATES: AC-27 (w) at a client with a PATHS-LIMIT, and that the rounds end.
// PREVENTS: a round that excludes the same session for ever, or a slot left
// empty while another path is there.
func TestLimitedElectionExcludesEndedSessionOnce(t *testing.T) {
	e := newElectionFixture(t)
	generation := e.kept.peer.forwardGeneration.Load()
	e.down(e.kept)
	e.delivered(e.kept, false)
	survivor := e.survivorOf(e.kept, electionNLRI(electionPrefix))
	key, record := recoveryOweForTest(t, e.dst, e.session, electionNLRI(electionPrefix))
	admission := e.worker.adapter.newRecoveryAdmission(t.Context(), e.dst, e.session,
		[]recoveryAdmitKey{{key: key, record: record, epoch: record.epoch}})
	require.True(t, admission.excludeEnded(&admission.keys[0], &survivor))
	require.GreaterOrEqual(t, admission.keys[0].gone.generation, generation)
	admission.settle()
	require.Equal(t, []uint64{e.kept.peer.sourceOwner}, record.electableExcluded())
	require.Same(t, record, recoveryOwedRecord(e.dst, key), "the RIB is asked again")

	again := e.worker.adapter.newRecoveryAdmission(t.Context(), e.dst, e.session,
		[]recoveryAdmitKey{{key: key, record: record, epoch: record.epoch}})
	require.False(t, again.excludeEnded(&again.keys[0], &survivor), "a round excludes one session once")
}

// TestEndedRIBTakesBackRetainedRoutes ends the process that answers elections.
//
// VALIDATES: AC-27 (s): the client loses every retained route of that process,
// one that an election sent and one it held since the loss, and keeps a live
// source's route. The end of a process that only holds leases withdraws nothing.
// PREVENTS: a route of a neighbor that is gone, which nothing can remove.
func TestEndedRIBTakesBackRetainedRoutes(t *testing.T) {
	const heldSince, liveRoute = "198.18.7.0/24", "198.18.8.0/24"
	e := newElectionFixture(t)
	e.hold(e.kept, heldSince)
	e.hold(e.live, electionPrefix, liveRoute)
	e.retained(e.kept)
	e.ranked = []endedReloadSource{e.kept}
	announced, _ := e.elect(electionPrefix)
	require.Equal(t, []string{electionPrefix}, announced)
	// The ended process no longer answers elections, so its removals are not owed.
	for _, source := range []endedReloadSource{e.kept, e.live} {
		source.peer.settings.Bus = testBusNone()
	}
	publishTestBusGraph(t, e.r)

	receipts := map[uint64]struct{}{e.kept.session.sourceReceiptID(): {}}
	offset := len(e.conn.written())
	retireRetainedAtProcessEnd(e.r.api, e.r.api.ProcessManager().Get(endedReloadFirst), receipts)
	announced, withdrawn := e.sentSince(offset)
	require.Empty(t, announced)
	require.Empty(t, withdrawn, "bgp-rr answers no election, so its end takes nothing back")

	retireRetainedAtProcessEnd(e.r.api, e.r.api.ProcessManager().Get(endedReloadStore), receipts)
	announced, withdrawn = e.sentSince(offset)
	require.Empty(t, announced)
	require.ElementsMatch(t, []string{heldSince, electionPrefix}, withdrawn)
	require.Same(t, e.live.peer, e.holder(), "the live source's route stays")
	require.False(t, e.session.tearingDown.Load())
}

// TestProcessEndTakesBackRetainedRoutes stops the process that answers elections, as
// an operator or a crash does.
//
// VALIDATES: AC-27 (s): the cleanup of that process runs by itself, finds that it
// answered elections although its command is unregistered, and writes the withdrawal.
// PREVENTS: a prefix owed to nobody, which resets the client's session.
func TestProcessEndTakesBackRetainedRoutes(t *testing.T) {
	const liveRoute = "198.18.8.0/24"
	e := newElectionFixture(t)
	e.hold(e.live, liveRoute)
	e.hold(e.kept, electionPrefix)
	e.retained(e.kept)
	offset := len(e.conn.written())
	e.r.api.ProcessManager().Get(endedReloadStore).Stop()
	lowEventually(t, func() bool {
		_, withdrawn := e.sentSince(offset)
		return slices.Equal(withdrawn, []string{electionPrefix})
	}, "the end of the process withdraws the route it retained")
	require.Same(t, e.live.peer, e.holder(), "the live source's route stays")
	require.False(t, e.session.tearingDown.Load())
}

// TestSessionEndRacesEndOfRIB places the retain step before and after the
// revocation of the ending process.
//
// VALIDATES: AC-27 (x): a session retained first is in the set that the
// revocation returns, whether its receipt has closed or not. A session whose
// retain step comes after is refused.
// PREVENTS: a retained route that neither the cleanup nor an election removes.
func TestSessionEndRacesEndOfRIB(t *testing.T) {
	for name, closed := range map[string]bool{"receipt open": false, "receipt closed": true} {
		t.Run(name, func(t *testing.T) {
			e := newElectionFixture(t)
			owner := e.retain(e.kept, endedReloadStore)
			lease, err := sourceReceipts.acquire(e.other.session.sourceReceiptID(), owner)
			require.NoError(t, err)
			e.down(e.kept)
			e.down(e.other)
			if closed {
				e.delivered(e.kept, true)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			retained, err := sourceReceipts.revokeOwnerRetained(ctx, owner)
			require.NoError(t, err)
			require.Equal(t, map[uint64]struct{}{e.kept.session.sourceReceiptID(): {}}, retained)
			require.Error(t, lease.retain(), "a retain step after the revocation is refused")
		})
	}
}

// TestElectionLiveSourceIsNotRetained keeps a live session out of the cleanup.
//
// VALIDATES: AC-27 (s): only the routes of ended sessions are withdrawn.
// PREVENTS: the end of bgp-rib withdrawing a live neighbor's routes.
func TestElectionLiveSourceIsNotRetained(t *testing.T) {
	e := newElectionFixture(t)
	owner := e.retain(e.live, endedReloadStore)
	retained, err := sourceReceipts.revokeOwnerRetained(t.Context(), owner)
	require.NoError(t, err)
	require.Empty(t, retained)
}
