// Design: docs/architecture/plugin/rib-storage-design.md -- selecting a pre-policy source by its selector and remote AS
// Related: pre_policy_view.go -- readPrePolicySelection, admitsSession, admitsWatched
// Related: rib_commands.go -- admitsPeer, readPeerLimit

package adj_rib_in

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/importobserve"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// asnPrePolicyStore watches four peers for IPv4 unicast and holds one route
// from each of three sessions: edge-a at 192.0.2.1 in AS 65001 (10.0.1.0/24),
// edge-b at 192.0.2.2, watched by its address, in AS 65002 (10.0.2.0/24), and
// edge-c at 192.0.2.3 whose session told no AS (10.0.3.0/24). The fourth,
// idle, has no observed session.
func asnPrePolicyStore(t *testing.T) *prePolicyStore {
	t.Helper()
	ipv4 := map[family.Family]bool{family.IPv4Unicast: true}
	store := &prePolicyStore{}
	store.installConfig(prePolicyConfig{
		peers:    map[string]map[family.Family]bool{"edge-a": ipv4, "192.0.2.2": ipv4, "edge-c": ipv4, "idle": ipv4},
		maxPaths: 16,
		maxBytes: 4096,
	})
	origin := []byte{0x40, 1, 1, 0}
	for i, source := range []importobserve.Session{
		{Address: netip.MustParseAddr("192.0.2.1"), Name: "edge-a", Owner: 1, Connection: 11, AS: rpc.RemoteASOf(65001)},
		{Address: netip.MustParseAddr("192.0.2.2"), Name: "edge-b", Owner: 2, Connection: 12, AS: rpc.RemoteASOf(65002)},
		{Address: netip.MustParseAddr("192.0.2.3"), Name: "edge-c", Owner: 3, Connection: 13},
	} {
		prefix := []byte{24, 10, 0, byte(i + 1)}
		store.observe(prePolicyUpdate(t, source, prePolicyIPv4Body(nil, prefix, origin)))
	}
	return store
}

// prePolicyQueried answers the prefixes of the rows and the coverage entries
// `show rib bgp | pre-policy` answers for the operations, or its refusal.
func prePolicyQueried(t *testing.T, store *prePolicyStore, limits ...sdk.PipeOperation) ([]string, []map[string]any, error) {
	t.Helper()
	pipes := append([]sdk.PipeOperation{{Name: pipeOpPrePolicy}}, limits...)
	result, err := store.show("*", pipes)
	if err != nil {
		return nil, nil, err
	}
	answer, isMap := result.(map[string]any)
	require.True(t, isMap, "the pre-policy answer is an object")
	rows, isRows := answer[routeKeyRoutes].([]map[string]any)
	require.True(t, isRows, "the pre-policy answer holds route rows")
	prefixes := make([]string, 0, len(rows))
	for _, row := range rows {
		prefix, isText := row[routeKeyPrefix].(string)
		require.True(t, isText, "a route row names its prefix as text")
		prefixes = append(prefixes, prefix)
	}
	coverage, isCoverage := answer["coverage"].(map[string]any)
	require.True(t, isCoverage, "the pre-policy answer holds its coverage")
	families, isFamilies := coverage["families"].([]map[string]any)
	require.True(t, isFamilies, "the coverage lists its families")
	return prefixes, families, nil
}

// prePolicyPrefixes answers the row prefixes of a line the view accepts.
func prePolicyPrefixes(t *testing.T, store *prePolicyStore, limits ...sdk.PipeOperation) []string {
	t.Helper()
	prefixes, _, err := prePolicyQueried(t, store, limits...)
	require.NoError(t, err)
	return prefixes
}

// TestPrePolicyLimitASNSelectsThePeersOfThatAS proves `show rib bgp |
// limit asn <N> | pre-policy` answers the original routes of the sessions
// whose negotiated remote AS is N, as the received-route view and the RIB do,
// and that `| limit peer as<N>` and `!as<N>` select by the same AS.
//
// VALIDATES: readPrePolicySelection reads `| limit asn` through readPeerLimit
// as `as<N>`, and admitsSession matches it through admitsPeer against the AS
// the import observation carries (importobserve.Session.AS).
// PREVENTS: the pre-policy view refusing the key the other views take, or
// matching an AS selector against a peer's name or address and answering
// nothing.
func TestPrePolicyLimitASNSelectsThePeersOfThatAS(t *testing.T) {
	store := asnPrePolicyStore(t)

	assert.ElementsMatch(t, []string{"10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"}, prePolicyPrefixes(t, store),
		"three sessions, one route each")
	assert.Equal(t, []string{"10.0.1.0/24"}, prePolicyPrefixes(t, store, asnLimit(limitKeyASN, "65001")))
	assert.Equal(t, []string{"10.0.2.0/24"}, prePolicyPrefixes(t, store, asnLimit(limitKeyASN, "65002")))
	assert.Equal(t, []string{"10.0.2.0/24"}, prePolicyPrefixes(t, store, asnLimit(routeKeyPeer, "as65002")),
		"| limit peer as<N> selects by the same AS")
	assert.ElementsMatch(t, []string{"10.0.2.0/24", "10.0.3.0/24"}, prePolicyPrefixes(t, store, asnLimit(routeKeyPeer, "!as65001")),
		"!as<N> selects every session not in it, the one of unknown AS included")
	assert.Equal(t, []string{"10.0.1.0/24"}, prePolicyPrefixes(t, store, asnLimit(limitKeyASN, "65001"), asnLimit(routeKeyFamily, "ipv4/unicast")),
		"| limit asn narrows beside the other keys")

	_, _, err := prePolicyQueried(t, store, asnLimit(limitKeyASN, "65003"))
	require.ErrorContains(t, err, "no watched peer and family match",
		"no session is in AS 65003, and a watched peer with no session has no known AS")
}

// TestPrePolicyLimitASNRefusals proves the pre-policy view refuses an asn
// value that is not an AS number and a line that selects peers twice, as the
// received-route view does, each refusal naming the pre-policy fix.
//
// VALIDATES: readPeerLimit's refusals reach the operator from
// readPrePolicySelection with the view's own fix.
// PREVENTS: `| limit asn foo` read as a peer name no session carries, and a
// second peer selection silently replacing the first.
func TestPrePolicyLimitASNRefusals(t *testing.T) {
	store := asnPrePolicyStore(t)
	for _, tc := range []struct {
		name   string
		limits []sdk.PipeOperation
		want   string
	}{
		{"not_a_number", []sdk.PipeOperation{asnLimit(limitKeyASN, "foo")}, "invalid AS number in | limit asn: foo"},
		{"asn_after_peer", []sdk.PipeOperation{asnLimit(routeKeyPeer, "edge-a"), asnLimit(limitKeyASN, "65001")}, "duplicate peer filter"},
		{"peer_after_asn", []sdk.PipeOperation{asnLimit(limitKeyASN, "65001"), asnLimit(routeKeyPeer, "edge-a")}, "duplicate peer filter"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := prePolicyQueried(t, store, tc.limits...)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Contains(t, err.Error(), "fix: ze show rib bgp | limit")
			assert.Contains(t, err.Error(), "| pre-policy")
		})
	}
}

// TestPrePolicyLimitPeerSelectorForms proves `show rib bgp | limit peer <sel>
// | pre-policy` takes every peer selector form the received-route view takes:
// a glob, a list, a `!` exclusion, a name compared exactly (another case is
// another peer's name, as in the RIB and the config), and the address of a
// peer watched by its name; and that a watched peer with no session keeps its
// coverage entry when the selector admits its watched key.
//
// VALIDATES: admitsSession and admitsWatched select through admitsPeer, the
// one peer match of the Adj-RIB-In views.
// PREVENTS: the pre-policy view matching a selector as one literal name or
// address, so a glob, a list or an exclusion selects nothing.
func TestPrePolicyLimitPeerSelectorForms(t *testing.T) {
	store := asnPrePolicyStore(t)
	for _, tc := range []struct {
		name     string
		selector string
		want     []string
	}{
		{"glob", "192.0.2.*", []string{"10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"}},
		{"list", "192.0.2.1,192.0.2.3", []string{"10.0.1.0/24", "10.0.3.0/24"}},
		{"exclusion", "!192.0.2.1", []string{"10.0.2.0/24", "10.0.3.0/24"}},
		{"name", "edge-a", []string{"10.0.1.0/24"}},
		{"exclusion_of_a_name_in_another_case", "!EDGE-A", []string{"10.0.1.0/24", "10.0.2.0/24", "10.0.3.0/24"}},
		{"name_exclusion", "!edge-a", []string{"10.0.2.0/24", "10.0.3.0/24"}},
		{"address_of_a_named_peer", "192.0.2.1", []string{"10.0.1.0/24"}},
		{"name_of_a_peer_watched_by_address", "edge-b", []string{"10.0.2.0/24"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.ElementsMatch(t, tc.want, prePolicyPrefixes(t, store, asnLimit(routeKeyPeer, tc.selector)))
		})
	}

	// EDGE-A is another peer's name, and no peer of that name is watched, so
	// the selection admits no session and no watched peer: the view refuses
	// it, as it refuses any name it does not watch. Compared without case,
	// EDGE-A would admit edge-a's session and answer its route.
	_, _, err := prePolicyQueried(t, store, asnLimit(routeKeyPeer, "EDGE-A"))
	require.ErrorContains(t, err, "no watched peer and family match",
		"a name in another case names another peer, and none is watched")

	prefixes, coverage, err := prePolicyQueried(t, store, asnLimit(routeKeyPeer, "idle"))
	require.NoError(t, err)
	assert.Empty(t, prefixes, "a watched peer with no session holds no route")
	require.Len(t, coverage, 1, "the selector admits the watched peer with no session")
	assert.Equal(t, "no-observed-session", coverage[0]["status"])
	assert.Equal(t, "idle", coverage[0][routeKeyPeer])
}
