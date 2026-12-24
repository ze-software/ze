// Design: docs/architecture/ospf/bfd-client.md -- what a BFD Down does to a neighbor.
// Related: bfd_client.go -- runBFDSubscriber
// Related: rfc5882_bfd_client_test.go -- the fake BFD service and assertOSPFBFDNoAction
// RFC: standards/rfc/short/rfc5882.md -- Sections 3.3 and 4.2.1
package ospf

import (
	"net/netip"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/bfd/api"
)

// TestOSPFBFDBringUpFailureTakesNoAction switches BFD on again under a full
// neighbor, and lets the handshake fail.
//
// RFC 5882 Section 3.3: "The BFD state machine transitions that occur in the
// process of bringing up a BFD session in such situations SHOULD NOT cause a
// connectivity failure notification to the clients."
//
// RFC requirement: RFC5882-3.3-1 positive -- the OSPF BFD client does not declare its neighbor down and keeps the BFD session when that session goes from AdminDown to Down, or from Init to Down. The BFD service is a fake, and the neighbor's Full event is injected.
//
// VALIDATES: AdminDown to Down and Init to Down leave the neighbor, the BFD
// session and the down counter alone. The Up to Down that follows declares the
// neighbor down (Section 4.2.1).
// PREVENTS: a lifted BFD shutdown dropping the adjacency, and a client that then
// ignores every Down.
// MUTATION: act on change.State == api.StateDown instead of change.PathFailed.
func TestOSPFBFDBringUpFailureTakesNoAction(t *testing.T) {
	for _, tc := range []struct {
		name string
		from api.State
	}{
		{"own-shutdown-lifted", api.StateAdminDown},
		{"handshake-lost", api.StateInit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newFakeBFDService()
			e, reg := bfdTestEngine(t, enabledBFD(), svc)
			id := ridMust(t, bfdTestPeerRID)
			seedNeighbor(t, e, id, netip.MustParseAddr(bfdTestPeerAddr))
			e.bfdNeighborFull(fullSnap(id))
			h := svc.handleFor(t, svc.firstRequest(t).Key())
			move := func(from, to api.State) {
				t.Helper()
				select {
				case h.ch <- api.StateChange{Key: h.key, State: to, When: time.Now(), Previous: api.PreviousStateOf(from)}:
				case <-time.After(time.Second):
					t.Fatal("timed out emitting StateChange")
				}
			}

			move(tc.from, api.StateDown)
			assertOSPFBFDNoAction(t, e, reg, svc, h, id)

			move(api.StateUp, api.StateDown)
			waitFor(t, func() bool {
				snap, ok := e.neighbors.Lookup(bfdTestIface, id)
				return ok && snap.State == "down"
			})
		})
	}
}
