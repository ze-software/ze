package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
)

// longestMatchRIB holds two peers, each announcing 10.0.0.0/8 and
// 10.1.0.0/16 with its own address as the next hop, and runs the election of
// both prefixes so every received row carries its `best` member.
func longestMatchRIB(t *testing.T) *RIBManager {
	t.Helper()
	r := newTestRIBManagerWithBus(newTestEventBus())
	electionFixtureLocRIB(t, r, netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2"))
	fam := family.Family{AFI: 1, SAFI: 1}
	wide := ipv4Prefix(8, 10)
	narrow := ipv4Prefix(16, 10, 1)
	for _, fixture := range []struct {
		owner uint64
		peer  string
	}{{1, "192.0.2.1"}, {2, "192.0.2.2"}} {
		addr := netip.MustParseAddr(fixture.peer)
		r.peerMeta[fixture.owner] = &peerMetadata{Address: addr, PeerASN: 65001, LocalASN: 65000}
		r.bgpPeers[fixture.owner] = storage.NewPeerRIB(fixture.peer)
		r.bgpPeers[fixture.owner].Insert(fam, makeAttrBytes(addr.As4()), wide)
		r.bgpPeers[fixture.owner].Insert(fam, makeAttrBytes(addr.As4()), narrow)
	}
	for _, prefix := range [][]byte{wide, narrow} {
		_, elected := r.checkBestPathChange(fam, prefix, false, nil)
		require.True(t, elected, "the election must record a winner")
	}
	return r
}

// longestMatchRows runs `show rib bgp` with args through the real handler and
// answers its route rows decoded.
func longestMatchRows(t *testing.T, r *RIBManager, args ...string) []map[string]any {
	t.Helper()
	status, payload, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(args...)...)
	require.NoError(t, err, "%v", args)
	require.Equal(t, statusDone, status, "%v", args)
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	var answer struct {
		Routes []map[string]any `json:"routes"`
	}
	require.NoError(t, json.Unmarshal(encoded, &answer), "%s", encoded)
	return answer.Routes
}

// TestLongestMatchAnswersOnlyTheMostSpecificPrefix proves `| limit
// longest-match <address>`, which `show rib bgp <address>` runs as, answers the
// paths of the most specific prefix containing the address and nothing else:
// both peers' paths of 10.1.0.0/16, none of 10.0.0.0/8, each row saying
// whether it is the best path, true on the elected path only.
//
// VALIDATES: the address form answers the longest match with every path of it
// and the best marked, as `show ip bgp <address>` does on other routers.
// PREVENTS: the address form listing every covering prefix (the /8 too), or
// answering paths with no best mark.
func TestLongestMatchAnswersOnlyTheMostSpecificPrefix(t *testing.T) {
	r := longestMatchRIB(t)
	rows := longestMatchRows(t, r, "limit", "longest-match", "10.1.1.1")
	require.Len(t, rows, 2, "one row per peer's path of the longest prefix: %v", rows)
	winners := 0
	for _, row := range rows {
		assert.Equal(t, "10.1.0.0/16", row["prefix"], "only the longest prefix answers: %v", row)
		best, marked := attrVal(row, "best").(bool)
		require.True(t, marked, "row of %v carries no best member: %v", attrVal(row, "peer"), row)
		if best {
			winners++
		}
	}
	assert.Equal(t, 1, winners, "exactly one path of the prefix is marked best")

	count := longestMatchCount(t, r, "limit", "longest-match", "10.1.1.1", "count")
	assert.Equal(t, 2, count, "a terminal counts the same selection the walk streams")
}

// longestMatchCount answers the `| count` of a `show rib bgp` line.
func longestMatchCount(t *testing.T, r *RIBManager, args ...string) int {
	t.Helper()
	status, payload, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(args...)...)
	require.NoError(t, err, "%v", args)
	require.Equal(t, statusDone, status, "%v", args)
	encoded, err := json.Marshal(payload)
	require.NoError(t, err)
	var answer struct {
		Count int `json:"count"`
	}
	require.NoError(t, json.Unmarshal(encoded, &answer), "%s", encoded)
	return answer.Count
}

// TestLongestMatchIsTakenOverTheWholeSelection proves the longest match is the
// most specific prefix any selected peer holds, never each peer's own: the
// second peer of seedCoveringPeers holds only 10.0.0.0/8 for 10.1.2.3, so it
// contributes no row, while `| limit covering` still lists every covering
// prefix of both peers.
//
// VALIDATES: the cross-peer resolution of the longest prefix.
// PREVENTS: a per-peer longest match that answers 10.1.0.0/16 from one peer
// beside 10.0.0.0/8 from another.
func TestLongestMatchIsTakenOverTheWholeSelection(t *testing.T) {
	r := newTestRIBManager(t)
	seedCoveringPeers(r)
	assert.Equal(t, []string{"192.0.2.1 10.1.0.0/16"},
		coveringRowKeys(t, r, "limit", "longest-match", "10.1.2.3"))
	assert.Equal(t, []string{
		"192.0.2.1 10.1.0.0/16", "192.0.2.1 10.0.0.0/8", "192.0.2.1 0.0.0.0/0",
		"192.0.2.2 10.0.0.0/8",
	}, coveringRowKeys(t, r, "limit", "covering", "10.1.2.3"), "covering keeps meaning every covering prefix")

	// A peer selection narrows the selection the longest match is taken over.
	assert.Equal(t, []string{"192.0.2.2 10.0.0.0/8"},
		coveringRowKeys(t, r, "limit", "peer", "192.0.2.2", "limit", "longest-match", "10.1.2.3"))
}

// TestLongestMatchWithNoCoveringRouteAnswersNoRow proves an address no route
// contains answers an empty list, not a refusal: the table holds no route for
// it, which is the true answer.
//
// VALIDATES: the empty answer of a longest match that finds no prefix.
// PREVENTS: the address form reaching a refusal, or answering an unrelated
// prefix when nothing contains the address.
func TestLongestMatchWithNoCoveringRouteAnswersNoRow(t *testing.T) {
	r := longestMatchRIB(t)
	assert.Empty(t, longestMatchRows(t, r, "limit", "longest-match", "172.16.0.1"))
	assert.Equal(t, 0, longestMatchCount(t, r, "limit", "longest-match", "172.16.0.1", "count"))
}

// TestExactAnswersThatPrefixWithBestMarked proves the prefix form, `| limit exact
// <prefix>`, answers the paths of that prefix alone with the best marked, and
// not its more specific 10.1.0.0/16.
//
// VALIDATES: `show rib bgp <prefix>` is an exact match on the received paths.
// PREVENTS: the prefix form answering a longest match or more specifics.
func TestExactAnswersThatPrefixWithBestMarked(t *testing.T) {
	r := longestMatchRIB(t)
	rows := longestMatchRows(t, r, "limit", "exact", "10.0.0.0/8")
	require.Len(t, rows, 2, "%v", rows)
	for _, row := range rows {
		assert.Equal(t, "10.0.0.0/8", row["prefix"], "%v", row)
		_, marked := attrVal(row, "best").(bool)
		assert.True(t, marked, "row of %v carries no best member: %v", attrVal(row, "peer"), row)
	}
}

// TestLongestMatchRefusals proves the lines a longest-match lookup cannot
// answer are refused with what to type instead: a sent scope (no prefix trie
// to walk), `| best` (the received rows already mark the best path), and a
// second lookup key on the same line.
//
// VALIDATES: refuseLongestMatchScope, longestMatchOnBestRefusal and
// longestMatchConflict reached through the handler.
// PREVENTS: a longest-match answered from the whole Adj-RIB-Out, or two lookup
// keys silently answering one of them.
func TestLongestMatchRefusals(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want []string
	}{
		{[]string{"advertised", "limit", "longest-match", "10.1.2.3"},
			[]string{"longest-match reads received routes only", "show rib bgp | limit longest-match 10.1.2.3 | received"}},
		{[]string{"sent-received", "limit", "longest-match", "10.1.2.3"},
			[]string{"longest-match reads received routes only"}},
		{[]string{"best", "limit", "longest-match", "10.1.2.3"},
			[]string{"longest-match is not available with | best"}},
		{[]string{"limit", "longest-match", "10.1.2.3", "limit", "longest-match", "10.1.2.4"},
			[]string{"duplicate longest-match filter"}},
		{[]string{"limit", "longest-match", "10.1.2.3", "limit", "covering", "10.1.2.3"},
			[]string{"longest-match and covering select different routes"}},
		{[]string{"limit", "covering", "10.1.2.3", "limit", "longest-match", "10.1.2.3"},
			[]string{"longest-match and covering select different routes"}},
		{[]string{"limit", "exact", "10.0.0.0/8", "limit", "longest-match", "10.1.2.3"},
			[]string{"longest-match and exact select different routes"}},
	} {
		r := newTestRIBManager(t)
		seedCoveringPeers(r)
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(tc.args...)...)
		assert.Equal(t, statusError, status, "%v", tc.args)
		require.Error(t, err, "%v", tc.args)
		for _, want := range tc.want {
			assert.Contains(t, err.Error(), want, "%v", tc.args)
		}
		assert.Equal(t, "", data, "%v: a refusal carries no rows", tc.args)
	}
}
