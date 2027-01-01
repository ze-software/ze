// Design: docs/architecture/bgp/structural-forwarding.md -- receive validation and cache changes
// Related: server_validation.go -- nameRemovedPath, relayFlowSpecValidation

package rs

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestRemovedPathNamesItsSession names the withdrawal of a path that the receive store
// answered as gone.
//
// VALIDATES: the withdrawal names the session of the last UPDATE applied, and covers
// the versions up to it. A row that the route server still holds can be newer than the
// answer, so the withdrawal covers only the versions before it.
// PREVENTS: a removed path that names no session, which the engine refused, and a late
// answer that withdraws the newer version of the path.
func TestRemovedPathNamesItsSession(t *testing.T) {
	const receipt, epoch, last = 301, 5, 90
	key := rsFixtureKey("192.0.2.1", 1, 101)
	for _, tc := range []struct {
		name         string
		row, message uint64
	}{
		{name: "the source withdrew the path", message: last},
		{name: "a row is held", row: 80, message: 79},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rs := newTestRouteServer(t)
			rs.peers[key] = &PeerState{Address: "192.0.2.1", Up: true, RSClient: true,
				processedMsgID: last, processedReceipt: receipt, processedPolicyEpoch: epoch}
			route := rpc.StoredRoute{SourcePeer: "192.0.2.1", SourceOwner: 1, SourceConnectionID: 101, Family: "ipv4/unicast",
				NLRI: []byte{0x18, 0xcb, 0x00, 0x71}, NLRIFraming: rpc.NLRIFramingPrefixOnly, Withdraw: true, ValidationChange: true}
			if tc.row != 0 {
				native, err := storedKey(route, false)
				require.NoError(t, err)
				rs.withdrawalMu.Lock()
				rs.setWithdrawalLocked("192.0.2.1", native, withdrawalEntry{owner: 1, connectionID: 101,
					sourceReceipt: receipt, sourcePolicyEpoch: epoch, msgID: tc.row})
				rs.withdrawalMu.Unlock()
			}
			rs.nameRemovedPath(key, &route)
			require.Equal(t, tc.message, route.MsgID)
			require.Equal(t, uint64(receipt), route.SourceReceipt)
			require.Equal(t, uint64(epoch), route.SourcePolicyEpoch)
		})
	}
}

// TestRemovedFlowSpecRuleNamesItsSession relays a rule that the selecting RIB holds no
// more, after the UPDATE that withdrew it left the inventory.
//
// VALIDATES: the removal of a FlowSpec rule names its source session too.
// PREVENTS: a client that keeps filtering on a rule its source withdrew.
func TestRemovedFlowSpecRuleNamesItsSession(t *testing.T) {
	rs := newTestRouteServer(t)
	key := rsFixtureKey("192.0.2.1", 1, 101)
	rs.peers[key] = &PeerState{Address: "192.0.2.1", Up: true, RSClient: true,
		processedMsgID: 90, processedReceipt: 301, processedPolicyEpoch: 5}
	ribevents.RegisterFlowSpecLookup(
		func(ribevents.ValidationRoute, uint64) bool { return false },
		func(ribevents.ValidationRoute) bool { return false },
		func(ribevents.ValidationRoute) (ribevents.FlowSpecPath, bool) { return ribevents.FlowSpecPath{}, false },
		func() []ribevents.ValidationRoute { return nil })
	t.Cleanup(func() { ribevents.RegisterFlowSpecLookup(nil, nil, nil, nil) })
	var relayed []rpc.StoredRoute
	rs.relayStoredRouteHook = func(_ string, routes []rpc.StoredRoute) error {
		relayed = append(relayed, routes...)
		return nil
	}
	rule := ribevents.ValidationRoute{Peer: netip.MustParseAddr("192.0.2.1"), PeerOwner: 1, ConnectionID: 101,
		Family: family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}, NLRI: string([]byte{5, 1, 24, 10, 0, 0})}
	rs.relayFlowSpecValidation(key, rule, []rpc.ForwardTarget{rsFixtureTarget("192.0.2.2", 2, 202)}, true)
	require.Len(t, relayed, 1)
	require.True(t, relayed[0].Withdraw)
	require.Equal(t, uint64(301), relayed[0].SourceReceipt)
	require.Equal(t, uint64(90), relayed[0].MsgID)
	require.Equal(t, uint64(5), relayed[0].SourcePolicyEpoch)
}
