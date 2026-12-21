// Design: docs/architecture/api/commands.md — a pipe operation works on the answer of the command before it
// Related: rib_pipeline_status.go — statusPipeline, the narrowed status counts

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
)

// newNarrowingRIB answers a RIB holding two peers: edge1 (owner 1,
// 192.0.2.1) sent 10.0.0.0/24, 10.0.1.0/24 and 2001:db8::/32, and was sent
// 10.0.0.0/24; owner 2 (192.0.2.2) sent 10.0.0.0/24 and 172.16.0.0/16. Both
// peers are in graceful restart.
func newNarrowingRIB(t *testing.T) *RIBManager {
	t.Helper()
	r := newTestRIBManager(t)
	attrs := concatBytes(testWireOriginIGP, testWireNextHop)

	edge1 := storage.NewPeerRIB("192.0.2.1")
	edge1.Insert(family.IPv4Unicast, attrs, []byte{24, 10, 0, 0})
	edge1.Insert(family.IPv4Unicast, attrs, []byte{24, 10, 0, 1})
	edge1.Insert(family.IPv6Unicast, attrs, []byte{32, 0x20, 0x01, 0x0d, 0xb8})
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.peerNames[1] = "edge1"
	r.bgpPeers[1] = edge1

	edge2 := storage.NewPeerRIB("192.0.2.2")
	edge2.Insert(family.IPv4Unicast, attrs, []byte{24, 10, 0, 0})
	edge2.Insert(family.IPv4Unicast, attrs, []byte{16, 172, 16})
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	r.bgpPeers[2] = edge2

	setTestRibOutFamilyMap(&r.ribOut, 1, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.0.0.0/24": {Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", NextHop: "10.0.0.1", Origin: new(OriginIGP)},
		},
	})
	r.grState[1] = &peerGRState{StaleAt: time.Now()}
	r.grState[2] = &peerGRState{StaleAt: time.Now()}
	return r
}

// statusDocument answers the JSON object showPipeline answered for operations,
// failing the test on a refusal.
func statusDocument(t *testing.T, r *RIBManager, operations ...string) map[string]any {
	t.Helper()
	answer := r.showPipeline("*", ribPipe(operations...))
	refusal, refused := answer.(pipelineRefusal)
	require.False(t, refused, "%v refused: %v", operations, refusal.reason)
	var document map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, answer), &document), "%v", operations)
	return document
}

// statusRow answers the row of rows whose key holds value.
func statusRow(t *testing.T, document map[string]any, list, key, value string) map[string]any {
	t.Helper()
	rows, isList := document[list].([]any)
	require.True(t, isList, "%s is no list: %v", list, document[list])
	for _, row := range rows {
		fields, isObject := row.(map[string]any)
		require.True(t, isObject)
		if fields[key] == value {
			return fields
		}
	}
	require.Failf(t, "row missing", "no %s row with %s %s: %v", list, key, value, rows)
	return nil
}

// TestRIBStatusCountsTheNarrowedRoutes drives showPipeline with the
// operations the engine declares for `show rib bgp ... | status` and
// `| summary`, with and without `| best`.
//
// VALIDATES: a `| limit` key other than family, a scope, or a peer typed
// before the view narrows what it counts: routes-in, routes-out, the per-peer
// rows (prefixes counted once per peer) and gr-state hold only the selected
// routes and their peers, and the table facts the selection does not narrow
// are left out. `| best | status` scoped to a family counts that family alone,
// and a narrowing under `| best` counts the selected received routes.
// PREVENTS: `show rib bgp 10.0.0.0/8 | status` (the default selector staged
// as `| limit prefix`) answering the whole table's counts as the prefix's, a
// declared pipe refused instead of applied, and `| best | status` dropping
// its family.
func TestRIBStatusCountsTheNarrowedRoutes(t *testing.T) {
	r := newNarrowingRIB(t)

	whole := statusDocument(t, r, "status")
	assert.EqualValues(t, 5, whole["routes-in"], "the whole table, for contrast")

	prefix := statusDocument(t, r, "limit", "prefix", "10.0.0.", "status")
	assert.EqualValues(t, 2, prefix["routes-in"], "10.0.0.0/24 from both peers")
	assert.EqualValues(t, 1, prefix["routes-out"], "10.0.0.0/24 sent to edge1")
	assert.EqualValues(t, 2, prefix["peers"])
	assert.NotContains(t, prefix, "rib-entries", "a table fact the prefix does not narrow")
	edge1 := statusRow(t, prefix, "route-counts", rowKeyAddress, "192.0.2.1")
	assert.EqualValues(t, 1, edge1["in"])
	assert.EqualValues(t, 1, edge1["out"])
	assert.EqualValues(t, 1, edge1["accepted-prefixes"])
	assert.EqualValues(t, 1, edge1["sent-prefixes"])
	assert.Equal(t, "edge1", edge1[rowKeyPeer])
	edge2 := statusRow(t, prefix, "route-counts-by-owner", kwBoundOwner, "2")
	assert.EqualValues(t, 1, edge2["in"])
	assert.EqualValues(t, 0, edge2["out"])

	summary := statusDocument(t, r, "limit", "prefix", "10.0.0.", "summary")
	assert.EqualValues(t, 2, summary["routes-in"])
	assert.EqualValues(t, 1, summary["routes-out"])
	assert.EqualValues(t, 2, summary["peers"])

	// A view before the count narrows it too.
	received := statusDocument(t, r, "received", "status")
	assert.EqualValues(t, 5, received["routes-in"])
	assert.EqualValues(t, 0, received["routes-out"])

	// A peer narrows the rows and the graceful-restart state to that peer.
	peer := statusDocument(t, r, "limit", "peer", "192.0.2.2", "status")
	assert.EqualValues(t, 2, peer["routes-in"])
	assert.EqualValues(t, 0, peer["routes-out"])
	assert.EqualValues(t, 1, peer["peers"])
	gr, isList := peer["gr-state"].([]any)
	require.True(t, isList, "gr-state of the selected peer: %v", peer)
	require.Len(t, gr, 1)
	grRow, isRow := gr[0].(map[string]any)
	require.True(t, isRow, "gr-state row: %v", gr[0])
	assert.Equal(t, "2", grRow[kwBoundOwner])

	// The peer list asks for its selected peers' figures with this line, so a
	// peer that was sent a route reads it there, with no scope named.
	selected := statusDocument(t, r, "limit", "peer", "192.0.2.1", "status")
	assert.EqualValues(t, 3, selected["routes-in"])
	assert.EqualValues(t, 1, selected["routes-out"], "10.0.0.0/24 sent to edge1")
	sentTo := statusRow(t, selected, "route-counts-by-owner", kwBoundOwner, "1")
	assert.EqualValues(t, 3, sentTo["accepted-prefixes"])
	assert.EqualValues(t, 1, sentTo["sent-prefixes"])

	// `| best | status` keeps its family, and counts a narrowing's routes.
	best := statusDocument(t, r, "best", "status")
	assert.EqualValues(t, 5, best["total-routes"])
	v6 := statusDocument(t, r, "best", "limit", "family", "ipv6/unicast", "status")
	assert.EqualValues(t, 1, v6["total-routes"])
	v4 := statusDocument(t, r, "limit", "family", "ipv4/unicast", "best", "summary")
	assert.EqualValues(t, 4, v4["total-routes"])
	narrowed := statusDocument(t, r, "best", "limit", "prefix", "172.16.", "status")
	assert.EqualValues(t, 1, narrowed["total-routes"])
	assert.EqualValues(t, 1, narrowed["peers-with-rib"])
}

// TestRIBStatusRefusesOperationsHandedAfterTheView drives showPipeline with
// operations the dispatcher's partition never hands the RIB: one after
// `| status` or `| summary`, or a terminal before it. The partition refuses
// such a line, or runs what follows the view as its generic, before the RIB
// is asked (TestRIBViewEndsTheCommandData in cmd/rib).
//
// VALIDATES: the RIB answers an internal fault for operations the partition
// cannot hand it, naming the operation and the view.
// PREVENTS: a `| limit` handed after the view folded into the narrowing as if
// typed before it, which the row on `| limit` as pre-processing forbids, or
// any operation after the view dropped from the answer with no refusal.
func TestRIBStatusRefusesOperationsHandedAfterTheView(t *testing.T) {
	r := newNarrowingRIB(t)

	for _, tc := range []struct {
		operations []string
		problem    string
	}{
		{[]string{"status", "limit", "prefix", "10.0.0."}, "show rib bgp was handed | limit after | status"},
		{[]string{"limit", "prefix", "10.0.0.", "status", "received"}, "show rib bgp was handed | received after | status"},
		{[]string{"summary", "status"}, "show rib bgp was handed | status after | summary"},
		{[]string{"totals", "status"}, "show rib bgp was handed | status after the terminal | totals"},
	} {
		answer := r.showPipeline("*", ribPipe(tc.operations...))
		refusal, refused := answer.(pipelineRefusal)
		require.True(t, refused, "%v must be refused: %v", tc.operations, answer)
		assert.Contains(t, refusal.reason.Error(), "internal fault: "+tc.problem, "%v", tc.operations)
	}
}
