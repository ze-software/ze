// Design: docs/architecture/ospf/bfd-client.md -- what a BFD Down does to a neighbor.
// Related: bfd_client.go -- runBFDSubscriber
// Related: rfc5882_bfd_client_test.go -- the fake BFD service
// RFC: standards/rfc/short/rfc5882.md -- Sections 3.3 and 4.2.1
package ospf

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
)

// requireNeighborDownAfter gives a full neighbor's BFD client the changes in order
// and waits until OSPF declares that neighbor down. The down counter must be 1.
func requireNeighborDownAfter(t *testing.T, changes ...api.StateChange) {
	t.Helper()
	svc := newFakeBFDService()
	e, reg := bfdTestEngine(t, enabledBFD(), svc)
	id := ridMust(t, bfdTestPeerRID)
	seedNeighbor(t, e, id, netip.MustParseAddr(bfdTestPeerAddr))
	e.bfdNeighborFull(fullSnap(id))
	h := svc.handleFor(t, svc.firstRequest(t).Key())
	for _, change := range changes {
		change.Key, change.When = h.key, time.Now()
		select {
		case h.ch <- change:
		case <-time.After(time.Second):
			t.Fatal("timed out emitting StateChange")
		}
	}
	waitFor(t, func() bool {
		snap, ok := e.neighbors.Lookup(bfdTestIface, id)
		return ok && snap.State == "down"
	})
	if n := reg.get("ze_ospf_bfd_session_down_total"); n != 1 {
		t.Fatalf("session_down_total = %d, want 1", n)
	}
}

// TestOSPFBFDUpToDownDeclaresTheNeighborDown brings BFD up under a full neighbor
// and then lets the path fail.
//
// RFC 5882 Section 3.3 spares only the transitions "that occur in the process of
// bringing up a BFD session". Section 4.2.1: "Therefore, when a BFD session
// transitions from Up to Down, action SHOULD be taken in the control protocol to
// signal the lack of connectivity for the path over which BFD is running."
//
// RFC requirement: RFC5882-3.3-1 negative -- only the bring-up is spared: once BFD came Up, its move from Up to Down makes the OSPF BFD client declare the neighbor down, once. The BFD service is a fake, and the neighbor's Full event is injected.
//
// VALIDATES: the Up to Down declares the neighbor down, once.
// PREVENTS: an exception for the bring-up that also hides a real path failure.
// MUTATION: answer false from PathFailed for a Down that left Up.
func TestOSPFBFDUpToDownDeclaresTheNeighborDown(t *testing.T) {
	requireNeighborDownAfter(t,
		api.StateChange{State: api.StateInit, Previous: api.PreviousStateOf(api.StateDown)},
		api.StateChange{State: api.StateUp, Previous: api.PreviousStateOf(api.StateInit)},
		api.StateChange{State: api.StateDown, Previous: api.PreviousStateOf(api.StateUp)},
	)
}

// TestOSPFMissedBFDFailureDeclaresTheNeighborDown gives the client one change that
// is harmless by itself and stands for a path failure the engine discarded.
//
// VALIDATES: the neighbor goes down whatever the newest state is.
// PREVENTS: a client that was behind keeping an adjacency over a failed path: an
// AdminDown of either end is otherwise answered with no action.
// MUTATION: ask PathFailed after the two AdminDown branches of runBFDSubscriber.
func TestOSPFMissedBFDFailureDeclaresTheNeighborDown(t *testing.T) {
	for _, tc := range []struct {
		name   string
		newest api.StateChange
	}{
		{"up", api.StateChange{State: api.StateUp, Previous: api.PreviousStateOf(api.StateInit)}},
		{"own-admin-down", api.StateChange{State: api.StateAdminDown, Previous: api.PreviousStateOf(api.StateUp)}},
		{"neighbor-admin-down", api.StateChange{State: api.StateDown, RemoteAdminDown: true, Previous: api.PreviousStateOf(api.StateUp)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.newest.MissedPathFailure = true
			requireNeighborDownAfter(t, tc.newest)
		})
	}
}
