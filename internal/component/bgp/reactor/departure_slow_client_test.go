// Design: docs/architecture/plugin/rib-storage-design.md -- a departure and a client that cannot take it yet
// Related: relay_recovery.go -- recoverNLRIBatch, joinDeparture
// Related: recovery_owed.go -- recoveryWorker, which decides the keys after the answer
// Related: refresh_targets_test.go -- stalledConn
package reactor

import (
	"bufio"
	"context"
	"net/netip"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/bgp/route"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/nlri"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
)

// lowerDepartureFence takes the replay fence of client down and wakes what it held.
func lowerDepartureFence(client *Peer) {
	client.initialUpdateOwed.Store(false)
	client.wakeForwardOverflow()
}

// departureClient is a client that holds 192.0.2.0/24 and 192.0.3.0/24 from a source
// that ended, and whose recovery worker is told to withdraw whatever it asks about.
func departureClient(t *testing.T) (*Reactor, *Peer, *Peer, *recordingConn) {
	t.Helper()
	r, _, client, conn, _ := newSyncOrderRail(t)
	client.testInitialSync().sendingInitialRoutes.Store(0)
	source := recoveryAdvertiseFailed(t, r, client,
		ownershipRailBody(family.IPv4Unicast, false, []byte{24, 192, 0, 2}, 0),
		ownershipRailBody(family.IPv4Unicast, false, []byte{24, 192, 0, 3}, 0))
	recoveryOwnerStart(t, r, client)
	owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
		return recoveryWithdrawAnswer(request), nil
	})
	t.Cleanup(owner.Close)
	return r, source, client, conn
}

// TestDepartureDoesNotWaitForTheFence sends a departure of two commands toward a client
// behind its replay fence.
//
// VALIDATES: each command answers at once with route.ErrWithdrawStillOwed, which names the
// client, and counts its withdrawal. The keys stay owed, so `request quiesce` waits, and
// nothing is written while the fence is up. Both withdrawals are written when it falls.
// PREVENTS: a command that waits for the fence until its time is over. The plugin read that
// as an unknown outcome, and stopped every later departure toward all clients.
func TestDepartureDoesNotWaitForTheFence(t *testing.T) {
	r, source, client, conn := departureClient(t)
	raiseTestReplayFence(client, "bgp-rs")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()

	announced := []string{"+192.0.2.0/24", "+192.0.3.0/24"}
	for i, prefix := range []string{"192.0.2.0/24", "192.0.3.0/24"} {
		begin := time.Now()
		output, err := (&reactorAPIAdapter{r: r}).WithdrawNLRIBatchResult(ctx, selector.Addr(client.Settings().Address),
			recoveryDepartureBatch(source.Settings().Address, source.sourceOwner, prefix), plugin.OperatorSender())
		require.ErrorIs(t, err, route.ErrWithdrawStillOwed)
		require.ErrorContains(t, err, client.addrString)
		require.Less(t, time.Since(begin), departureJoinLimit/2, "the answer waited for the fence")
		require.Equal(t, uint32(1), output.Withdrawn)
		require.Equal(t, i+1, owedRecordCount(client))
	}
	require.True(t, client.routeDecisionOwed(client.currentSession()), "quiesce still waits")
	require.ElementsMatch(t, announced, wireRoutes(t, conn), "nothing passes the fence")

	lowerDepartureFence(client)
	lowEventually(t, func() bool { return owedRecordCount(client) == 0 }, "both keys are decided after the fence fell")
	require.ElementsMatch(t, append(announced, "-192.0.2.0/24", "-192.0.3.0/24"), wireRoutes(t, conn))
}

// TestDepartureDoesNotWaitForASlowClient sends a departure of two commands toward a client
// that does not read. The first withdrawal blocks in the socket.
//
// VALIDATES: each command answers with route.ErrWithdrawStillOwed before its own time is
// over, and the keys stay owed. Only the first command waits. Both withdrawals are written
// when the client reads again, and a later departure would wait for the client again.
// PREVENTS: a departure that ends with a deadline because one client reads slowly, and one
// of a hundred commands that waits for that client a hundred times before the next client.
func TestDepartureDoesNotWaitForASlowClient(t *testing.T) {
	r, source, client, _ := departureClient(t)
	conn := &stalledConn{entered: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(conn.letGo)
	session := client.currentSession()
	session.mu.Lock()
	session.conn = conn
	session.bufWriter = bufio.NewWriterSize(conn, message.MaxMsgLen)
	session.mu.Unlock()

	const limit = 4 * time.Second // so a wait takes two seconds
	for i, prefix := range []string{"192.0.2.0/24", "192.0.3.0/24"} {
		ctx, cancel := context.WithTimeout(t.Context(), limit)
		begin := time.Now()
		err := (&reactorAPIAdapter{r: r}).recoverNLRIBatch(ctx,
			new(recoveryDepartureBatch(source.Settings().Address, source.sourceOwner, prefix)), []*Peer{client}, plugin.SenderOf("bgp-rs"))
		require.NoError(t, ctx.Err(), "the answer came after the end of the request")
		cancel()
		require.ErrorIs(t, err, route.ErrWithdrawStillOwed)
		require.Equal(t, i+1, owedRecordCount(client))
		if i == 0 {
			require.GreaterOrEqual(t, time.Since(begin), limit/4, "the first command did not wait for the client")
		} else {
			require.Less(t, time.Since(begin), limit/4, "the second command waited for the client again")
		}
	}
	conn.letGo()
	lowEventually(t, func() bool { return owedRecordCount(client) == 0 }, "both keys are decided once the client reads")
	require.False(t, client.adjOut.departureLate.Load())
	require.ElementsMatch(t, []string{"-192.0.2.0/24", "-192.0.3.0/24"}, wireRoutes(t, &conn.recordingConn))
}

// VALIDATES: a departure waits for at most departureJoinLimit, and for at most half of the
// time that its request has left.
// PREVENTS: an answer that comes when the plugin has given the request up.
func TestDepartureJoinTime(t *testing.T) {
	require.Equal(t, departureJoinLimit, departureJoinTime(t.Context()))
	for _, tc := range []struct{ left, most time.Duration }{
		{left: 30 * time.Second, most: departureJoinLimit},
		{left: 4 * time.Second, most: 2 * time.Second},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), tc.left)
		join := departureJoinTime(ctx)
		cancel()
		require.LessOrEqual(t, join, tc.most)
		require.Greater(t, join, tc.most/2)
	}
}

// TestPurgeBeforeAFencedAddPathDeparture sends a departure of two commands toward an
// ADD-PATH client behind its replay fence. bgp-rib then removes the rows of the source,
// before the client's withdrawals are decided, or keeps them.
//
// METHOD: the RIB double names the identifiers that its rows hold, as bgp-rib does. The
// first command is looked up before the purge, and its withdrawals wait at the fence. The
// second one is looked up after it. The purge withdraws each row by its sent receipt, on
// the bound request that bgp-rib makes, and deletes the row.
//
// VALIDATES: with the purge, each identifier is withdrawn while the fence is up, and not
// again after it. Without it, each one is withdrawn after the fence. No key stays owed.
// PREVENTS: a client that keeps a path because the row that names its identifier was gone
// when the election asked for it.
func TestPurgeBeforeAFencedAddPathDeparture(t *testing.T) {
	type sentPath struct {
		prefix string
		id     uint32
		wire   []byte // RFC 7911 Section 3: the Path Identifier, then the prefix.
	}
	paths := []sentPath{
		{prefix: "192.0.2.0/24", id: 1, wire: []byte{0, 0, 0, 1, 24, 192, 0, 2}},
		{prefix: "192.0.2.0/24", id: 7, wire: []byte{0, 0, 0, 7, 24, 192, 0, 2}},
		{prefix: "192.0.3.0/24", id: 9, wire: []byte{0, 0, 0, 9, 24, 192, 0, 3}},
	}
	for _, tc := range []struct {
		name  string
		purge bool
	}{
		{name: "purged before the fence falls", purge: true},
		{name: "not purged"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, client, conn := recoveryAddPathRail(t)
			client.refreshForwardFacts()
			session := client.currentSession()
			if session.initialReplay.Load() == 0 {
				session.initialReplay.Store(72)
			}
			seed := make([][]byte, 0, len(paths))
			want := make([]string, 0, len(paths))
			rows := make(map[string][][]byte)
			for _, path := range paths {
				seed = append(seed, ownershipRailBody(family.IPv4Unicast, false, slices.Clone(path.wire), 0))
				want = append(want, string(path.wire))
				rows[string(path.wire[4:])] = append(rows[string(path.wire[4:])], path.wire)
			}
			source := recoveryAdvertiseFailed(t, r, client, seed...)
			setup := len(conn.written())
			withdrawn := func() []string {
				t.Helper()
				got := []string{}
				for _, update := range recoveryWrittenUpdates(t, conn.written()[setup:]) {
					require.Empty(t, update.NLRI)
					for path := range slices.Chunk(update.WithdrawnRoutes, 8) {
						got = append(got, string(path))
					}
				}
				return got
			}

			recoveryOwnerStart(t, r, client)
			var mu sync.Mutex
			lookups := 0
			owner := ribevents.PublishRecovery(func(request ribevents.RecoveryRequest) ([]ribevents.RecoveryOutcome, error) {
				mu.Lock()
				defer mu.Unlock()
				lookups++
				return recoveryAddPathAnswer(rows)(request)
			})
			t.Cleanup(owner.Close)
			raiseTestReplayFence(client, "bgp-rs")

			require.ErrorIs(t, recoveryDepart(t, r, client, source.Settings().Address, source.sourceOwner, "192.0.2.0/24"), route.ErrWithdrawStillOwed)
			lowEventually(t, func() bool {
				mu.Lock()
				defer mu.Unlock()
				return lookups == 1
			}, "the first command is looked up while the fence is up")
			require.ErrorIs(t, recoveryDepart(t, r, client, source.Settings().Address, source.sourceOwner, "192.0.3.0/24"), route.ErrWithdrawStillOwed)
			require.Equal(t, 2, owedRecordCount(client))
			require.Empty(t, withdrawn())

			if tc.purge {
				revisions := make(map[uint32]uint64)
				client.adjOut.mu.Lock()
				for key, entry := range client.adjOut.routes {
					revisions[key.path.received] = entry.revision
				}
				client.adjOut.mu.Unlock()
				sender, err := plugin.OperatorSender().WithDestination(client.sourceOwner, session.initialReplay.Load())
				require.NoError(t, err)
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				for _, path := range paths {
					require.NotZero(t, revisions[path.id])
					output, err := (&reactorAPIAdapter{r: r}).WithdrawNLRIBatchResult(ctx, selector.Addr(client.Settings().Address),
						bgptypes.NLRIBatch{Family: family.IPv4Unicast, SentOwnerMessage: revisions[path.id],
							NLRIs: []nlri.NLRI{nlri.NewINET(family.IPv4Unicast, netip.MustParsePrefix(path.prefix), path.id, true)}}, sender)
					require.NoError(t, err)
					require.Equal(t, uint32(1), output.Withdrawn)
				}
				mu.Lock()
				clear(rows)
				mu.Unlock()
				require.True(t, client.forwardOrderHold(false), "the fence is still up")
				require.ElementsMatch(t, want, withdrawn(), "the purge passes the fence")
			}

			lowerDepartureFence(client)
			lowEventually(t, func() bool { return owedRecordCount(client) == 0 }, "every key is decided after the fence fell")
			require.ElementsMatch(t, want, withdrawn(), "each identifier is withdrawn once")
		})
	}
}
