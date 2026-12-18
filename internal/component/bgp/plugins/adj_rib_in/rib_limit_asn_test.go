// Design: docs/architecture/plugin/rib-storage-design.md -- selecting a received source by its remote AS
// Related: rib_commands.go -- parseAdjRIBInQueryPipes, admitsPeer, routeSourceLocked, peerASLocked

package adj_rib_in

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bgp "github.com/ze-software/ze/internal/component/bgp"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// asnPeerUpdate is one IPv4 unicast route received from the peer at peerIP
// whose remote AS is peerAS, or whose AS the event does not state when peerAS
// is 0, so the Adj-RIB-In records it as unknown.
func asnPeerUpdate(t *testing.T, peerIP string, peerAS uint32, prefix, nlriHex string) *bgp.Event {
	t.Helper()
	remote := map[string]any{"address": peerIP}
	if peerAS != 0 {
		remote["as"] = peerAS
	}
	peerObj := map[string]any{
		"remote": remote,
		"local":  map[string]any{"address": "10.0.0.2", "as": uint32(65100)},
	}
	return &bgp.Event{
		Message:       &bgp.MessageInfo{Type: rpc.EventKindUpdate, ID: 100},
		Peer:          mustMarshal(t, peerObj),
		RawAttributes: "40010100",
		RawNLRI:       map[family.Family]string{family.IPv4Unicast: nlriHex},
		FamilyOps: map[family.Family][]bgp.FamilyOperation{
			family.IPv4Unicast: {
				{NextHop: peerIP, Action: routeaction.Add, NLRIs: []any{prefix}},
			},
		},
	}
}

// asnTestAdjRIBIn holds three received sources, one route each: 192.0.2.1 in
// AS 65001 (10.0.1.0/24), 192.0.2.2 in AS 65002 (10.0.2.0/24), and 192.0.2.3
// whose AS no event stated (10.0.3.0/24).
func asnTestAdjRIBIn(t *testing.T) *AdjRIBInManager {
	t.Helper()
	r := newTestManager(t)
	r.handleReceived(asnPeerUpdate(t, "192.0.2.1", 65001, "10.0.1.0/24", "180a0100"))
	r.handleReceived(asnPeerUpdate(t, "192.0.2.2", 65002, "10.0.2.0/24", "180a0200"))
	r.handleReceived(asnPeerUpdate(t, "192.0.2.3", 0, "10.0.3.0/24", "180a0300"))
	return r
}

// asnLimit is the `| limit <key> <value>` operation the dispatcher stages.
func asnLimit(key, value string) sdk.PipeOperation {
	return sdk.PipeOperation{Name: pipeOpLimit, Args: []string{key, value}}
}

// queriedPrefixes answers the prefixes `request bgp adj-rib-in query-routes`
// returns for the view and the operations after it.
func queriedPrefixes(t *testing.T, r *AdjRIBInManager, limits ...sdk.PipeOperation) []string {
	t.Helper()
	pipes := append([]sdk.PipeOperation{{Name: pipeOpAdjRIBIn}}, limits...)
	status, data, err := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", pipes...)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	var answer struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal(encoded, &answer))
	prefixes := make([]string, 0, len(answer.Routes))
	for _, row := range answer.Routes {
		prefix, isText := row[routeKeyPrefix].(string)
		require.True(t, isText, "a route row names its prefix as text")
		prefixes = append(prefixes, prefix)
	}
	return prefixes
}

// TestAdjRIBInLimitASNSelectsThePeersOfThatAS proves `show rib bgp |
// limit asn <N> | adj-rib-in` answers the routes received from the peers whose
// remote AS is N, the set `show rib bgp | limit asn <N>` answers in the RIB,
// and that the status view counts the same set.
//
// VALIDATES: parseAdjRIBInQueryPipes reads `| limit asn` as `as<N>`
// (selector.OfLimitASN) and admitsPeer matches it against each source's
// observed remote AS (selector.MatchesPeerAS); `| limit peer as<N>` and
// `!as<N>` select by the same AS.
// PREVENTS: bgp-adj-rib-in refusing the key the RIB takes, or matching an AS
// selector against the peer's address and answering no rows.
func TestAdjRIBInLimitASNSelectsThePeersOfThatAS(t *testing.T) {
	r := asnTestAdjRIBIn(t)

	assert.ElementsMatch(t, []string{"10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"}, queriedPrefixes(t, r),
		"three sources, one route each")
	assert.Equal(t, []string{"10.0.1.0/24"}, queriedPrefixes(t, r, asnLimit(limitKeyASN, "65001")))
	assert.Equal(t, []string{"10.0.2.0/24"}, queriedPrefixes(t, r, asnLimit(limitKeyASN, "65002")))
	assert.Empty(t, queriedPrefixes(t, r, asnLimit(limitKeyASN, "65003")), "no source is in AS 65003")
	assert.Equal(t, []string{"10.0.2.0/24"}, queriedPrefixes(t, r, asnLimit(routeKeyPeer, "as65002")),
		"| limit peer as<N> selects by the same AS")
	assert.ElementsMatch(t, []string{"10.0.2.0/24", "10.0.3.0/24"}, queriedPrefixes(t, r, asnLimit(routeKeyPeer, "!as65001")),
		"!as<N> selects every source not in it, the one of unknown AS included")
	assert.Equal(t, []string{"10.0.1.0/24"}, queriedPrefixes(t, r, asnLimit(limitKeyASN, "65001"), asnLimit(routeKeyFamily, "ipv4/unicast")),
		"| limit asn narrows beside the other keys")

	status, data, err := r.handleCommand(cmdAdjRIBInQueryStatus, nil, "*",
		sdk.PipeOperation{Name: pipeOpAdjRIBIn}, asnLimit(limitKeyASN, "65002"), sdk.PipeOperation{Name: pipeOpStatus})
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	encoded, err := json.Marshal(data)
	require.NoError(t, err)
	var doc struct {
		TotalRoutes int              `json:"total-routes"`
		Peers       []map[string]any `json:"peers"`
	}
	require.NoError(t, json.Unmarshal(encoded, &doc))
	assert.Equal(t, 1, doc.TotalRoutes, "the status counts the routes of AS 65002 alone")
	require.Len(t, doc.Peers, 1, "the status keeps a row for the source in AS 65002 alone")
	assert.Equal(t, "192.0.2.2", doc.Peers[0][routeKeyAddress])
}

// TestAdjRIBInLimitASNRefusals proves the Adj-RIB-In refuses an asn value that
// is not an AS number and a line that selects peers twice, as the RIB does,
// each refusal with its fix.
//
// VALIDATES: the selector.OfLimitASN refusals and the second-peer-selection
// refusal reach the operator from parseAdjRIBInQueryPipes.
// PREVENTS: `| limit asn foo` read as a peer name no source carries, and a
// second peer selection silently replacing the first.
func TestAdjRIBInLimitASNRefusals(t *testing.T) {
	r := asnTestAdjRIBIn(t)
	for _, tc := range []struct {
		name   string
		limits []sdk.PipeOperation
		want   string
	}{
		{"not_a_number", []sdk.PipeOperation{asnLimit(limitKeyASN, "foo")}, "invalid AS number in | limit asn: foo"},
		{"asn_after_peer", []sdk.PipeOperation{asnLimit(routeKeyPeer, "192.0.2.1"), asnLimit(limitKeyASN, "65001")}, "duplicate peer filter"},
		{"peer_after_asn", []sdk.PipeOperation{asnLimit(limitKeyASN, "65001"), asnLimit(routeKeyPeer, "192.0.2.1")}, "duplicate peer filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pipes := append([]sdk.PipeOperation{{Name: pipeOpAdjRIBIn}}, tc.limits...)
			_, _, err := r.handleCommand(cmdAdjRIBInQueryRoutes, nil, "*", pipes...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Contains(t, err.Error(), "fix: ze show rib bgp | limit")
			assert.Contains(t, err.Error(), "| adj-rib-in")
		})
	}
}
