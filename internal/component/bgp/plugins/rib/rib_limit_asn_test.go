// Design: docs/architecture/plugin/rib-storage-design.md -- selecting a session by its remote AS
// Related: rib_peer_name.go -- selectsPeer, peerASLocked, peerSelectorOfASN

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/selector"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// asnTestRIB answers a RIB holding one received route from each of three
// peers: 192.0.2.1 in AS 65001 (10.0.1.0/24), 192.0.2.2 in AS 65002
// (10.0.2.0/24), and 192.0.2.3 whose AS is not yet observed (10.0.3.0/24).
func asnTestRIB(t *testing.T) *RIBManager {
	t.Helper()
	r := newTestRIBManager(t)
	for _, fixture := range []struct {
		owner  uint64
		peer   string
		asn    uint32
		prefix []byte
	}{
		{1, "192.0.2.1", 65001, []byte{24, 10, 0, 1}},
		{2, "192.0.2.2", 65002, []byte{24, 10, 0, 2}},
		{3, "192.0.2.3", 0, []byte{24, 10, 0, 3}},
	} {
		peerRIB := storage.NewPeerRIB(fixture.peer)
		peerRIB.Insert(family.IPv4Unicast, concatBytes(testWireOriginIGP, testWireNextHop), fixture.prefix)
		r.peerMeta[fixture.owner] = &peerMetadata{Address: netip.MustParseAddr(fixture.peer), PeerASN: fixture.asn}
		r.bgpPeers[fixture.owner] = peerRIB
	}
	return r
}

// pipelineCount runs the show pipeline over ops and answers its `count`.
func pipelineCount(t *testing.T, r *RIBManager, ops []sdk.PipeOperation) float64 {
	t.Helper()
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, r.showPipeline("*", ops)), &parsed))
	count, found := parsed["count"].(float64)
	require.True(t, found, "the answer carries a count: %v", parsed)
	return count
}

// TestRIBLimitASNSelectsThePeersOfThatAS proves `show bgp rib | limit asn <N>`
// keeps the routes learned from the peers whose remote AS is N and no other,
// on the received scope, the default scope and `| best`, with `| count`.
//
// VALIDATES: the asn key reads the observed remote AS of each peer
// (peerMetadata.PeerASN), and `| limit peer as<N>`, which it stands for,
// selects the same peers.
// PREVENTS: `| limit asn` answering every route, or no route, and `| limit
// peer as<N>` answering no rows because selector.Matches cannot see an AS.
func TestRIBLimitASNSelectsThePeersOfThatAS(t *testing.T) {
	r := asnTestRIB(t)

	assert.Equal(t, float64(3), pipelineCount(t, r, ribPipe("received", "count")), "three peers, one route each")
	assert.Equal(t, float64(1), pipelineCount(t, r, ribPipe("received", "limit", "asn", "65001", "count")))
	assert.Equal(t, float64(1), pipelineCount(t, r, ribPipe("received", "limit", "asn", "65002", "count")))
	assert.Equal(t, float64(0), pipelineCount(t, r, ribPipe("received", "limit", "asn", "65003", "count")),
		"no peer is in AS 65003")
	assert.Equal(t, float64(1), pipelineCount(t, r, ribPipe("limit", "asn", "65001", "count")),
		"the default scope reads the received side too")
	assert.Equal(t, float64(1), pipelineCount(t, r, ribPipe("received", "limit", "peer", "as65002", "count")),
		"| limit peer as<N> selects by the same AS")

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, r.showPipeline("*", ribPipe("received", "limit", "asn", "65002"))), &parsed))
	encoded, err := json.Marshal(parsed)
	require.NoError(t, err)
	assert.Contains(t, string(encoded), "10.0.2.0/24", "the route of the peer in AS 65002")
	assert.NotContains(t, string(encoded), "10.0.1.0/24", "not the route of the peer in AS 65001")
	assert.NotContains(t, string(encoded), "10.0.3.0/24", "not the route of the peer whose AS is unknown")
}

// TestRIBLimitASNExcludesAndAdvertisedSelection proves the AS match selectsPeer
// gives every source, the Adj-RIB-Out destinations (selectsDestination)
// included: an owner is in the AS its observed remote AS names, an owner with
// no observed AS is in none, and `!as<N>` selects every owner not in it.
//
// VALIDATES: selectsPeer and selectsDestination over KindASN.
// PREVENTS: `| advertised | limit asn` selecting by address and answering none.
func TestRIBLimitASNExcludesAndAdvertisedSelection(t *testing.T) {
	r := asnTestRIB(t)
	in65001, err := selector.Parse("as65001")
	require.NoError(t, err)
	notIn65001, err := selector.Parse("!as65001")
	require.NoError(t, err)

	r.peerMu.RLock()
	defer r.peerMu.RUnlock()
	assert.True(t, r.selectsDestination(in65001, 1))
	assert.False(t, r.selectsDestination(in65001, 2))
	assert.False(t, r.selectsDestination(in65001, 3), "an owner whose AS is not observed is in no AS")
	assert.False(t, r.selectsDestination(in65001, 9), "an owner with no observation is in no AS")
	assert.False(t, r.selectsPeer(notIn65001, 1))
	assert.True(t, r.selectsPeer(notIn65001, 2))
}

// TestRIBLimitASNRefusals proves the RIB refuses an asn value that is not an
// AS number and a line that selects peers twice, on both pipelines.
//
// VALIDATES: peerSelectorOfASN refusals reach parsePipelineOperations and
// parseBestPipelineOperations.
// PREVENTS: `| limit asn foo` read as a peer name no peer carries.
func TestRIBLimitASNRefusals(t *testing.T) {
	for _, tc := range []struct {
		name string
		ops  []sdk.PipeOperation
		want string
	}{
		{"not_a_number", ribPipe("limit", "asn", "foo"), "invalid AS number in | limit asn: foo"},
		{"asn_after_peer", ribPipe("limit", "peer", "192.0.2.1", "limit", "asn", "65001"), "duplicate peer filter"},
		{"peer_after_asn", ribPipe("limit", "asn", "65001", "limit", "peer", "192.0.2.1"), "duplicate peer filter"},
	} {
		t.Run("show/"+tc.name, func(t *testing.T) {
			_, _, _, _, problem := parsePipelineOperations(tc.ops)
			assert.Contains(t, problem, tc.want)
		})
		t.Run("best/"+tc.name, func(t *testing.T) {
			_, _, problem := parseBestPipelineOperations(tc.ops)
			assert.Contains(t, problem, tc.want)
		})
	}
}
