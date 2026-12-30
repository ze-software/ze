// Design: docs/architecture/rib/unified-locrib.md -- what the answer to a replay request promises.
// RFC: standards/rfc/short/rfc4724.md -- Section 4.1, stale routes go after route selection
// Related: route_view_worker.go -- replay, drainSelected.
// Related: route_view_replay_frontier_test.go -- frontierWorker, and the bound of the drain.

package sysrib

import (
	"context"
	"net/netip"
	"slices"
	"testing"
	"time"

	sysribevents "github.com/ze-software/ze/internal/component/sysrib/events"
	"github.com/ze-software/ze/internal/core/replay"
)

// Goal: the answer to a replay request says that every route selected before the
// request was passed on, in either placement.
// Method: change the Loc-RIB while the consumer reads nothing, ask for a replay,
// and take the replay step alone.
//
// VALIDATES: AC-29.
// PREVENTS: a forked system RIB that answers while a change is still in the
// selected feed, so that fib-kernel sweeps a route BGP selected again.
//
// RFC requirement: RFC4724-4.1-6 negative -- the system RIB, internal or forked, does not answer a replay request before it passed on a route that the Loc-RIB selected before the request; that answer is what fib-kernel waits for before it removes stale routes.
func TestReplayAnswerFollowsEveryEarlierChange(t *testing.T) {
	for _, placement := range []struct {
		name   string
		forked bool
	}{{name: "internal"}, {name: "forked", forked: true}} {
		t.Run(placement.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			w := newFrontierWorker(t, ctx, placement.forked)
			prefix := netip.MustParsePrefix("198.51.100.0/24")
			token := sysribevents.NewReplayToken()
			delivered, answered := false, false
			sysribevents.BestChange.Subscribe(w.bus, func(batch *sysribevents.BestChangeBatch) {
				if slices.ContainsFunc(batch.Changes, func(entry sysribevents.BestChangeEntry) bool { return entry.Prefix == prefix }) {
					delivered = true
				}
			})
			sysribevents.ReplayComplete.Subscribe(w.bus, func(answer *replay.Request) {
				if answer.ReplayID != token {
					return
				}
				answered = true
				if !delivered {
					t.Errorf("the replay was answered before %s, which the Loc-RIB selected before the request, was passed on", prefix)
				}
			})

			w.insert(prefix, 1)
			w.request(t, token)
			if err := w.replay(ctx); err != nil {
				t.Fatal(err)
			}
			if !answered {
				t.Fatal("the replay request was not answered")
			}
		})
	}
}
