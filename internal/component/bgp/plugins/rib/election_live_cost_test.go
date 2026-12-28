// Design: docs/architecture/plugin/rib-storage-design.md -- source-DOWN replacement, the election a client's owed key asks for
// Related: rib_recovery.go -- recoveryRoutes and recoveryEligibleLocked, the cost under test
// Related: election_live_cost_norace_test.go -- the allocation bounds
// Related: election_live_cost_race_test.go -- the same subtest under -race, skipped
package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/bgp/wireu"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/msgtype"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// Upper bounds on the source-lease requests bgp-rib sends to the engine. Each
// is the difference in the number of requests the engine side of the fixture
// received before and after the step, which the requests subtest logs.
const (
	// electionWithdrawalLeaseRequestsMax bounds one received withdrawal of a
	// source's only route: the release of that source's lease.
	electionWithdrawalLeaseRequestsMax = 1
	// electionLeaseRequestsMax bounds one election: it reads the store only.
	electionLeaseRequestsMax = 0
)

// electionLeaseRequests is the number of source-lease requests of every
// action that the engine side of the fixture received.
func electionLeaseRequests(calls *sourceLeaseCalls) int {
	calls.mu.Lock()
	defer calls.mu.Unlock()
	return len(calls.values)
}

// electionLiveWithdraw applies one received withdrawal of the route that
// sourceLeaseReceive installs, through the same received-UPDATE handler.
func electionLiveWithdraw(t *testing.T, r *RIBManager, peer netip.Addr, owner, receipt uint64) {
	t.Helper()
	body := []byte{0, 2, 8, 10, 0, 0} // RFC 4271 Section 4.3: withdraws 10.0.0.0/8.
	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)
	wu := wireu.NewWireUpdate(body, ctxID)
	wu.SetSourceOwner(owner)
	wu.SetSourceReceipt(receipt)
	attrs, err := wu.Attrs()
	require.NoError(t, err)
	r.handleReceivedStructured(&rpc.StructuredEvent{ConnectionID: 41, EventType: rpc.EventKindUpdate,
		PeerOwner: owner, PeerAddress: peer.String(), PeerAS: rpc.RemoteASOf(65001), LocalAS: 65000, SourceReceipt: receipt,
		RawMessage: &bgptypes.RawMessage{Type: msgtype.TypeUPDATE, MessageID: 10, SourcePolicyEpoch: 5,
			SourceReceipt: receipt, SourceOwner: owner, RawBytes: body, WireUpdate: wu, AttrsWire: attrs}})
}

// TestElectionAmongLiveSourcesCostsNothingMore fixes what bgp-rib spends on a
// withdrawal and on the election after it while no source is retained.
//
// VALIDATES: one received withdrawal and one election send no more source-lease
// requests, and one election allocates no more, than before retained routes
// took part in elections.
// PREVENTS: the test for a retained source costing an election that has none.
// Method: two sources offer one prefix through the received-UPDATE handler and
// one of them withdraws it. The fixture's engine side counts the lease requests
// of the withdrawal, of the election that finds the other source, and of the
// election that finds none because that source is down with nothing retained.
// Every step runs on the test's goroutine, so no count depends on time.
func TestElectionAmongLiveSourcesCostsNothingMore(t *testing.T) {
	t.Run("requests", func(t *testing.T) {
		const (
			leavingOwner, leavingReceipt uint64 = 701, 31
			stayingOwner, stayingReceipt uint64 = 702, 41
		)
		r, calls := sourceLeaseTestRIB(t, true)
		leaving, staying := netip.MustParseAddr("192.0.2.101"), netip.MustParseAddr("192.0.2.102")
		r.peerMeta[leavingOwner] = &peerMetadata{Address: leaving, Session: 1}
		r.peerMeta[stayingOwner] = &peerMetadata{Address: staying, Session: 1}
		r.peerUp[leavingOwner], r.peerUp[stayingOwner] = true, true
		fam, raw := sourceLeaseReceive(t, r, leaving, leavingOwner, leavingReceipt, false, false)
		sourceLeaseReceive(t, r, staying, stayingOwner, stayingReceipt, false, false)
		require.Empty(t, r.retainedPeers, "the case under test has no retained source")
		request := ribevents.RecoveryRequest{Destination: netip.MustParseAddr("192.0.2.20"), DestinationOwner: 201,
			Family: fam, Keys: []ribevents.RecoveryKey{recoveryKey(raw)}}
		both, err := r.recoveryRoutes(request)
		require.NoError(t, err)
		require.Len(t, both, 1)
		require.Len(t, both[0].Survivors, 2, "both sources offer the prefix before the withdrawal")

		before := electionLeaseRequests(calls)
		electionLiveWithdraw(t, r, leaving, leavingOwner, leavingReceipt)
		require.NoError(t, r.sourceLeases.settle(t.Context()))
		withdrawal := electionLeaseRequests(calls) - before

		before = electionLeaseRequests(calls)
		outcomes, err := r.recoveryRoutes(request)
		require.NoError(t, err)
		survivor := electionLeaseRequests(calls) - before
		require.Len(t, outcomes, 1, "one answer per requested key")
		require.Equal(t, []netip.Addr{staying}, recoverySources(outcomes[0]))

		r.peerUp[stayingOwner] = false // Down, and retainedPeers does not name it.
		before = electionLeaseRequests(calls)
		outcomes, err = r.recoveryRoutes(request)
		require.NoError(t, err)
		none := electionLeaseRequests(calls) - before
		require.Len(t, outcomes, 1, "one answer per requested key")
		require.True(t, outcomes[0].Withdraw, "a source that is down with nothing retained takes no part")

		t.Logf("MEASURED lease requests: withdrawal %d, election with a survivor %d, election with none %d",
			withdrawal, survivor, none)
		require.LessOrEqual(t, withdrawal, electionWithdrawalLeaseRequestsMax)
		require.LessOrEqual(t, survivor, electionLeaseRequestsMax)
		require.LessOrEqual(t, none, electionLeaseRequestsMax)
	})

	t.Run("allocations", func(t *testing.T) {
		r, _ := sourceLeaseTestRIB(t, true)
		raw := []byte{24, 198, 51, 100}
		recoveryReceived(t, r, netip.MustParseAddr("192.0.2.10"), 101, 701, raw, 200, 80, false, nil)
		recoveryReceived(t, r, netip.MustParseAddr("192.0.2.11"), 102, 702, raw, 100, 81, false, nil)
		require.Empty(t, r.retainedPeers, "the case under test has no retained source")
		assertElectionLiveAllocs(t, r, ribevents.RecoveryRequest{Destination: netip.MustParseAddr("192.0.2.20"),
			DestinationOwner: 201, Family: family.IPv4Unicast, Keys: []ribevents.RecoveryKey{recoveryKey(raw)}})
	})
}
