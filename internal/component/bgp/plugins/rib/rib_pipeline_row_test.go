// Design: docs/architecture/plugin/rib-storage-design.md -- every BGP row is one row
// Related: rib_pipeline_row.go -- showRow, routeRowWriter, streamRows
// Related: show_rib_row_test.go -- the core keys every BGP row writes

package rib

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// newRowWalkManager answers a RIB holding count /24 paths from showRIBRowPeer,
// each with ORIGIN, AS_PATH, a NEXT_HOP the election resolves, LOCAL_PREF and
// a MED of 100, so every path is BGP's best.
func newRowWalkManager(t *testing.T, count int) *RIBManager {
	t.Helper()

	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	attrs := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100, testWireMED100)
	peerRIB := storage.NewPeerRIB(showRIBRowPeer)
	for i := range count {
		peerRIB.Insert(family.IPv4Unicast, attrs, []byte{24, 10, byte(i >> 8), byte(i)}) // 10.x.y.0/24
	}
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr(showRIBRowPeer)}
	r.bgpPeers[1] = peerRIB
	r.reselectAIGPRoutes()
	return r
}

// TestBestWalkAndCollapseSameShape drains the walk a BGP route answer streams
// and the document the same answer collapses to, for `| best` and for the
// received rows, over a walk shorter than the buffering window and one
// longer, and requires one answer.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-5 and R-2: one row encoder
// (routeRowWriter, through showRow) feeds the streamed rows and the collapsed
// document, so they hold the same keys and rows.
// PREVENTS: a streamed row and a collapsed row that disagree on a key, which
// is what two row writers (bestRowWriter beside showRowJSON) allowed.
func TestBestWalkAndCollapseSameShape(t *testing.T) {
	for _, size := range []int{3, rpc.AnswerBufferThreshold + 44} {
		r := newRowWalkManager(t, size)
		for _, view := range []string{pipeOpBest, scopeReceived} {
			records, isWalk := r.showPipeline("*", ribPipe(view)).(sdk.Records)
			require.True(t, isWalk, "%s over %d paths answers a walk", view, size)
			require.Equal(t, showRowsEnvelopeKey, records.Key, "%s answers under the routes envelope", view)

			streamed := roundTrip(t, drainShowRecords(t, records))
			collapsed := roundTrip(t, records)
			rows, isList := streamed[showRowsEnvelopeKey].([]any)
			require.True(t, isList, "%s: the streamed rows are a list", view)
			require.Len(t, rows, size, "%s: one row per stored path", view)
			assert.Equal(t, streamed, collapsed, "%s over %d paths: the streamed and the collapsed answer differ", view, size)
		}
	}
}

// TestBGPBestRowValues reads the values of the core keys of a `| best` row
// over one path with a MED and no multipath sibling.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3, the row of P2: `protocol` bgp,
// `selected` true, `next-hop` the path's own, `metric` its MED, `table`
// default, `hidden` false, and `interface`, `distance`, `age`, `route-type`,
// `hidden-reason` and `ecmp-paths` null; under `attributes` the peer, `best`
// true and no next hop (it appears once, as the core key).
// PREVENTS: a core key written as a zero where BGP holds no value (E-1), or
// the next hop written twice.
func TestBGPBestRowValues(t *testing.T) {
	r := newRowWalkManager(t, 1)

	_, row := showRIBRowOf(t, r.showPipeline("*", ribPipe(pipeOpBest)))
	assert.Equal(t, protocolNameBGP, row[rowKeyProtocol])
	assert.Equal(t, true, row[rowKeySelected])
	assert.Equal(t, "10.0.0.1", row[rowKeyNextHop])
	assert.Equal(t, float64(100), row[rowKeyMetric], "metric is the path's MED")
	assert.Equal(t, rowTableDefault, row[rowKeyTable])
	assert.Equal(t, false, row[rowKeyHidden])
	for _, key := range []string{rowKeyInterface, rowKeyDistance, rowKeyAge, rowKeyRouteType, rowKeyHiddenReason, rowKeyECMPPaths} {
		value, present := row[key]
		assert.True(t, present, "the core key %q is written", key)
		assert.Nil(t, value, "BGP holds no value for %q, so it is null", key)
	}

	attributes, isRecord := row[rowKeyAttributes].(map[string]any)
	require.True(t, isRecord, "a BGP row carries its own fields under attributes, got %v", row[rowKeyAttributes])
	assert.Equal(t, showRIBRowPeer, attributes[rowKeyPeer])
	assert.Equal(t, true, attributes[rowKeyBest], "the winner is the path the decision process ranked first")
	assert.NotContains(t, attributes, rowKeyNextHop, "the next hop appears once, as the core key")
}
