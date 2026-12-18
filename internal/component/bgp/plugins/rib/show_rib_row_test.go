// Design: docs/architecture/rib/unified-locrib.md -- the show rib row every protocol provider answers
// Related: rib_pipeline.go -- showPipeline, the answer of request bgp rib query-routes
// Related: rib_pipeline_best.go -- bestPipeline, the | best answer

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// showRIBRowPeer is the one peer the show rib row tests store a path from.
const showRIBRowPeer = "192.0.2.1"

// newShowRIBRowManager answers a RIB holding one path, 10.0.0.0/24 from
// showRIBRowPeer with ORIGIN, AS_PATH, a NEXT_HOP the election resolves, and
// LOCAL_PREF, so the path is BGP's best.
func newShowRIBRowManager(t *testing.T) *RIBManager {
	t.Helper()

	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	attrs := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	peerRIB := storage.NewPeerRIB(showRIBRowPeer)
	peerRIB.Insert(family.IPv4Unicast, attrs, []byte{24, 10, 0, 0}) // 10.0.0.0/24
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr(showRIBRowPeer)}
	r.bgpPeers[1] = peerRIB
	r.reselectAIGPRoutes()
	return r
}

// showRIBRowOf answers the envelope the producer wrote and its one row.
func showRIBRowOf(t *testing.T, answer any) (map[string]any, map[string]any) {
	t.Helper()

	var envelope map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, answer), &envelope))
	rows, isRows := envelope["routes"].([]any)
	require.True(t, isRows, "the answer is the show rib routes envelope, got %v", envelope)
	require.Len(t, rows, 1, "one stored path answers one row")
	row, isRow := rows[0].(map[string]any)
	require.True(t, isRow, "a row is a record, got %T", rows[0])
	return envelope, row
}

// TestBGPBestEnvelope proves each column show rib declares, the core keys of
// its row (ribrows.CoreColumns), is a key of a BGP `| best` row as bgp-rib
// writes it, in the routes envelope and no best-path envelope.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-3 (its "BGP row (E-1 applied to
// BGP)"), driven through showPipeline, the answer of request bgp rib
// query-routes; it carries the best half of the deleted
// TestRibBestDeclaresItsOwnRows and TestDeclaredColumnsExistInPayload.
// PREVENTS: a show rib column a BGP `| best` row never writes, or `| best`
// answering an envelope of its own.
func TestBGPBestEnvelope(t *testing.T) {
	r := newShowRIBRowManager(t)

	envelope, row := showRIBRowOf(t, r.showPipeline("*", ribPipe("best")))
	assert.NotContains(t, envelope, "best-path", "| best answers the routes envelope, never a best-path envelope")
	for _, column := range ribrows.CoreColumns() {
		assert.Contains(t, row, column, "show rib declares the column %q; a BGP | best row must write it", column)
	}
}

// TestBGPRowCoreKeysAndAttributes proves each column show rib declares, the
// core keys of its row (ribrows.CoreColumns), is a key of a received BGP
// route row as bgp-rib writes it, and that the row carries BGP's own fields
// under `attributes`, the peer among them.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-4 (the BGP row of E-1), driven
// through showPipeline with `| received`; it carries the route half of the
// deleted TestDeclaredColumnsExistInPayload.
// PREVENTS: a show rib column a received BGP row never writes, or BGP's own
// fields written beside the core keys instead of under `attributes`.
func TestBGPRowCoreKeysAndAttributes(t *testing.T) {
	r := newShowRIBRowManager(t)

	_, row := showRIBRowOf(t, r.showPipeline("*", ribPipe("received")))
	for _, column := range ribrows.CoreColumns() {
		assert.Contains(t, row, column, "show rib declares the column %q; a received BGP row must write it", column)
	}
	attributes, isRecord := row["attributes"].(map[string]any)
	require.True(t, isRecord, "a BGP row carries its own fields under attributes, got %v", row["attributes"])
	assert.Equal(t, showRIBRowPeer, attributes["peer"], "the peer sits under attributes")
}
