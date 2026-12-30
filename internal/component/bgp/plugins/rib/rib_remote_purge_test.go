// Design: docs/architecture/forked-route-install.md -- one event sends its routes together
// Related: rib_remote_batch_test.go -- countingEngine and the table these tests remove

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/locrib"
)

// VALIDATES: an operation that removes the stale routes of a neighbor withdraws
// them in a few requests and a few events.
// PREVENTS: a request per prefix from the restart timer or from a command that
// bgp-gr sends inside its own event handler.
func TestForkedStaleRemovalLeavesTogether(t *testing.T) {
	const peer = "192.0.2.1"
	command := func(name string, args ...string) func(*testing.T, *RIBManager) {
		return func(t *testing.T, r *RIBManager) {
			t.Helper()
			status, _, err := r.handleCommand(name, "*", args)
			require.NoError(t, err)
			require.Equal(t, statusDone, status)
		}
	}
	attach := command("request bgp rib attach-community", peer, "ipv4/unicast", "fde80064")
	for _, tc := range []struct {
		name    string
		prepare func(*testing.T, *RIBManager)
		remove  func(*testing.T, *RIBManager)
	}{
		{name: "restart timer", remove: func(_ *testing.T, r *RIBManager) {
			r.peerMu.RLock()
			state := r.grState[1]
			r.peerMu.RUnlock()
			r.autoExpireStale(1, state)
		}},
		{name: "purge-stale", remove: command("request bgp rib purge-stale", peer)},
		{name: "delete-with-community", prepare: attach,
			remove: command("request bgp rib delete-with-community", peer, "ipv4/unicast", "fde80064")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, engine := newCountedForkedRIB(t)
			receiveForkedTable(t, r)
			routes, _, _ := engine.counts()
			require.Equal(t, forkedTableRoutes, routes)
			command("request bgp rib mark-stale", peer, "120")(t, r)
			t.Cleanup(func() {
				r.peerMu.Lock()
				defer r.peerMu.Unlock()
				for _, state := range r.grState {
					r.stopGRExpiryLocked(state)
				}
			})
			if tc.prepare != nil {
				tc.prepare(t, r)
			}
			events := 0
			captureForkedBus(t, func(eventType string, _ any) {
				if eventType == ribevents.EventBestChange {
					events++
				}
			})

			tc.remove(t, r)

			routes, _, _ = engine.counts()
			require.Zero(t, routes, "every stale route must have left the engine")
			require.LessOrEqual(t, engine.removeCount(), forkedBatchFewRequests, "route-remove requests")
			require.Positive(t, events, "the removal must be announced on the bus")
			require.LessOrEqual(t, events, forkedBatchFewRequests, "best-change events")
		})
	}
}

// VALIDATES: a route that is held back makes bgp-rib ask again about the next hops
// it covers, and about no other next hop.
// PREVENTS: an answer kept for a next hop whose route changed, and a table of next
// hops asked for again after each change of a route.
func TestForkedRouteChangeForgetsTheNextHopsItCovers(t *testing.T) {
	r, engine := newCountedForkedRIB(t)
	ask := func(prefix, nextHop string) int {
		_, _, before := engine.counts()
		r.forkRIB.prospectiveDistance(family.IPv4Unicast, netip.MustParsePrefix(prefix), locrib.Path{
			Source: bgpProtocolID, Instance: bgpLocRIBInstance, NextHop: netip.MustParseAddr(nextHop), IsBGP: true,
		})
		_, _, after := engine.counts()
		return after - before
	}
	const covered, other = "198.51.100.1", "203.0.113.1"
	require.Equal(t, 1, ask("10.1.0.0/24", covered))
	require.Equal(t, 1, ask("10.1.0.0/24", other))
	require.Zero(t, ask("10.2.0.0/24", covered), "the answer must be shared before the change")

	batch := r.beginForkedBatch()
	defer batch.end()
	r.insertLocRIB(family.IPv4Unicast, netip.MustParsePrefix("198.51.100.0/24"), locrib.Path{
		Source: bgpProtocolID, NextHop: netip.MustParseAddr(other), IsBGP: true,
	}, nil)

	require.Zero(t, ask("10.3.0.0/24", other), "the change does not reach this next hop")
	require.Positive(t, ask("10.3.0.0/24", covered), "the change can alter this answer")
}
