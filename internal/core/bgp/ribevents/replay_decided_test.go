// Design: docs/architecture/plugin/rib-storage-design.md -- replay of a client during a change of an import policy
// Related: replay.go -- readDecidedPage, under test
// Related: replay_repeat.go -- ReplayRepeat, under test
package ribevents

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// decidedStore leaves out the route of 192.0.2.1 until its policy change is decided.
type decidedStore struct {
	decided time.Time
	asked   [][]string
	relayed []string
}

func (s *decidedStore) dispatch(_ context.Context, _ string, args ...string) (string, json.RawMessage, error) {
	s.asked = append(s.asked, args)
	fam := family.IPv4Unicast.String()
	page := ReplayPage{Routes: []rpc.StoredRoute{{SourcePeer: "192.0.2.2", Family: fam}}, LastIndex: 2}
	if time.Now().Before(s.decided) {
		page.Undecided = "192.0.2.1"
	} else {
		page.Routes = append(page.Routes, rpc.StoredRoute{SourcePeer: "192.0.2.1", Family: fam})
	}
	if args[len(args)-1] == fam {
		page.Family, page.LastCursor, page.LastIndex = fam, "9:2", 0
	}
	data, err := json.Marshal(page)
	return "done", data, err
}

func (s *decidedStore) relay(_ context.Context, _ string, routes []rpc.StoredRoute) error {
	for i := range routes {
		s.relayed = append(s.relayed, routes[i].SourcePeer)
	}
	return nil
}

// VALIDATES: each walk of the store waits for the decision about a source that the page
// leaves out, relays nothing before it, and then relays the routes of that source too. A
// walk whose time ends first relays nothing and names the source.
// PREVENTS: a client that comes up during a change of an import policy, which is then
// aborted, and is told that a table without that source is the whole one.
func TestReplayWaitsForTheDecisionAboutASource(t *testing.T) {
	walks := map[string]func(context.Context, *decidedStore) error{
		"sequence": func(ctx context.Context, s *decidedStore) error {
			_, err := RelayReplay(ctx, s.dispatch, s.relay, "192.0.2.9", 0, "")
			return err
		},
		"floor": func(ctx context.Context, s *decidedStore) error {
			_, _, err := RelayReplayFloor(ctx, s.dispatch, s.relay, "192.0.2.9", 0, 0)
			return err
		},
		"family": func(ctx context.Context, s *decidedStore) error {
			_, err := RelayReplayFamily(ctx, s.dispatch, s.relay, "192.0.2.9", family.IPv4Unicast, "")
			return err
		},
	}
	for name, walk := range walks {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				store := &decidedStore{decided: time.Now().Add(3 * time.Second)}
				require.NoError(t, walk(ctx, store))
				require.Equal(t, []string{"192.0.2.2", "192.0.2.1"}, store.relayed)
				require.Greater(t, len(store.asked), 1)
				require.Equal(t, store.asked[0], store.asked[len(store.asked)-1], "the same page is read again")
			})
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				store := &decidedStore{decided: time.Now().Add(time.Hour)}
				err := walk(ctx, store)
				var undecided *ReplayUndecidedError
				require.ErrorAs(t, err, &undecided)
				require.Equal(t, "192.0.2.1", undecided.Source)
				require.ErrorIs(t, err, context.DeadlineExceeded)
				require.Empty(t, store.relayed)
			})
		})
	}
}

// VALIDATES: the walk of a caller inside the transaction relays a page that leaves a
// source out, at once, and names that source. It names none when every source is decided.
// PREVENTS: a commit that waits for a decision that only its own end brings, and a caller
// that does not learn that it owes the client the routes of that source.
func TestReplayInTransactionDoesNotWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began := time.Now()
		store := &decidedStore{decided: began.Add(time.Hour)}
		progress, err := RelayReplayInTransaction(t.Context(), store.dispatch, store.relay, "192.0.2.9", 0, "")
		require.NoError(t, err)
		require.Zero(t, time.Since(began))
		require.Equal(t, "192.0.2.1", progress.Undecided)
		require.Equal(t, []string{"192.0.2.2"}, store.relayed)

		store = &decidedStore{decided: began}
		progress, err = RelayReplayInTransaction(t.Context(), store.dispatch, store.relay, "192.0.2.9", 0, "")
		require.NoError(t, err)
		require.Empty(t, progress.Undecided)
		require.Equal(t, []string{"192.0.2.2", "192.0.2.1"}, store.relayed)
	})
}

// VALIDATES: while a replay is owed its owner is called again after 1, 2 and 4 seconds,
// however often the debt is noted. The calls end when nothing is owed, the next debt
// starts at one second again, and no call follows the end of the plugin.
// PREVENTS: an owed replay that waits for ever for an event of a quiet network.
func TestOwedReplayIsStartedAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		var repeat ReplayRepeat
		began := time.Now()
		var calls []time.Duration
		start := func() bool {
			calls = append(calls, time.Since(began))
			return len(calls) < 3
		}
		repeat.Owe(ctx, start)
		repeat.Owe(ctx, start)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Equal(t, []time.Duration{time.Second, 3 * time.Second, 7 * time.Second}, calls)

		repeat.Owe(ctx, start)
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Len(t, calls, 4)
		require.Equal(t, 61*time.Second, calls[3])

		repeat.Owe(ctx, start)
		stop()
		time.Sleep(time.Minute)
		synctest.Wait()
		require.Len(t, calls, 4)
	})
}
