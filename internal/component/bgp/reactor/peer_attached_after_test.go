// Design: docs/architecture/behavior/peer-lifecycle.md -- where a feed attached by a reload starts.
// Related: peer_derived_bindings.go -- bindProcesses.
// Related: receive_publication.go -- receiveHold.
package reactor

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
)

// VALIDATES: the one up that attaches a process to a running session names the
// last UPDATE the process is not fed. An UPDATE the delivery worker still owed is
// published first and counted, and the next UPDATE is accepted only once the
// process is fed. A plugin that waits for this source's receive cut while it
// takes the up is answered.
// PREVENTS: a receive store that waits for an UPDATE it was never sent, so that
// every later client's replay fails while the source stays quiet, and a reload
// that deadlocks with the plugin it attaches.
func TestAttachedUpNamesWhereTheFeedStarts(t *testing.T) {
	for _, test := range []struct {
		name      string
		published uint64 // before the reload
		owed      uint64 // accepted before the reload, published during it; 0 is none
		next      uint64 // arrives while the process takes its up; 0 is none
		want      uint64
	}{
		{name: "nothing received"},
		{name: "quiet source", published: 80, want: 80},
		{name: "UPDATE in the delivery queue", published: 80, owed: 81, want: 81},
		{name: "UPDATE before the edge", published: 80, next: 81, want: 80},
	} {
		t.Run(test.name, func(t *testing.T) {
			peer, conn := newInitialSyncPeer(t, true, family.IPv4Unicast)
			peer.settings.Bus = testBusNone()
			setSessionFacts(peer, true, true)
			srv, rec := newBindingReactor(t, peer, conn)
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if peer.ctx == nil {
				peer.ctx = ctx
			}
			if test.published != 0 {
				peer.acceptedReceive(test.published).complete(test.published)
			}

			upsBefore := make(chan int, 1)
			if test.owed != 0 {
				publication := peer.acceptedReceive(test.owed)
				go func() {
					for !publication.waiting.Load() && ctx.Err() == nil {
						runtime.Gosched()
					}
					upsBefore <- len(rec.recorded())
					publication.complete(test.owed)
				}()
			}
			accepted := make(chan []string, 1) // what the graph fed when the next UPDATE was accepted
			rec.onBind = func() {
				require.NoError(t, peer.receiveCut().wait(ctx), "the plugin waits for this source's cut")
				if test.next == 0 {
					return
				}
				go func() {
					peer.acceptedReceive(test.next)
					accepted <- fedUpdates(srv, peer)
				}()
				// Time for an UPDATE that nothing holds. One that is held stays
				// blocked however long this is.
				select {
				case fed := <-accepted:
					accepted <- fed
				case <-time.After(100 * time.Millisecond):
				}
			}

			next := withBusGrants(peer.settings, operatorGrant("monitor", "update-received state", ""))
			copier, reason := peerSettingsSwapPlan(peer.settings, next, peer.session)
			require.Empty(t, reason)
			mustApplyHotSwappableSettings(t, peer, next, copier)

			steps := rec.recorded()
			require.Len(t, steps, 1, "one up and nothing else")
			require.Equal(t, "up", steps[0].event)
			require.Equal(t, []string{"monitor"}, steps[0].processes)
			require.Equal(t, test.want, steps[0].after)
			if test.owed != 0 {
				require.Zero(t, <-upsBefore, "the up waits for the UPDATE that was still owed")
			}
			if test.next != 0 {
				require.Contains(t, <-accepted, "monitor", "the next UPDATE is accepted once the process is fed")
			}
		})
	}
}
