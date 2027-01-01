// Design: docs/architecture/plugin/rib-storage-design.md -- current stored-route admission.
// Related: validation.go -- nameRemovedPath, removesPath

package rr

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRemovedPathNamesItsSession names the withdrawal of a path that the receive store
// answered as gone.
//
// VALIDATES: the withdrawal names the session of the last UPDATE applied, and covers
// the versions up to it. A row that the reflector still holds can be newer than the
// answer, so the withdrawal covers only the versions before it.
// PREVENTS: a removed path that names no session, which was dropped, and a late answer
// that withdraws the newer version of the path. A row of an ended source is left to its
// departure.
func TestRemovedPathNamesItsSession(t *testing.T) {
	const receipt, epoch, last = 70, 5, 90
	for _, tc := range []struct {
		name    string
		row     uint64
		ended   bool
		message uint64 // 0: the withdrawal names no session and is not sent.
	}{
		{name: "the source withdrew the path", message: last},
		{name: "the source withdrew the path and ended", ended: true, message: last},
		{name: "a row is held", row: 80, message: 79},
		{name: "a row of an ended source is held", row: 80, ended: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := rrOriginalFixture(t, "192.0.2.1", 701, 41)
			rr := &routeReflector{withdrawals: make(map[string]map[withdrawalKey]withdrawalInfo),
				peers: map[peerIdentity]*peerState{source: {Address: "192.0.2.1", Identity: source, Up: !tc.ended,
					processedMsgID: last, processedReceipt: receipt, processedPolicyEpoch: epoch}}}
			route := rpc.StoredRoute{SourcePeer: "192.0.2.1", SourceOwner: 701, SourceConnectionID: 41, Family: "ipv4/unicast",
				NLRI: []byte{0x18, 0xcb, 0x00, 0x71}, NLRIFraming: rpc.NLRIFramingPrefixOnly, Withdraw: true, ValidationChange: true}
			if tc.row != 0 {
				held := route
				held.SourceReceipt, held.MsgID = receipt, tc.row
				rrFixtureInventory(t, rr, source, held)
			}
			rr.nameRemovedPath(&route)
			require.Equal(t, tc.message, route.MsgID)
			require.Equal(t, tc.message != 0, removesPath(&route))
			if tc.message != 0 {
				require.Equal(t, uint64(receipt), route.SourceReceipt)
				require.Equal(t, uint64(epoch), route.SourcePolicyEpoch)
			}
		})
	}
}
