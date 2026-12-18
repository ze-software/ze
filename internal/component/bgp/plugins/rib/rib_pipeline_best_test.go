// Design: docs/architecture/plugin/rib-storage-design.md -- tests for the
// cmd-9 best-path reason terminal driven through bestPipeline.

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

// testWireLocalPref200 carries a LOCAL_PREF = 200 value.
var testWireLocalPref200 = []byte{0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0xC8}

// TestBestPipelineReason_LocalPrefWinner drives the full bestPipeline path
// for `show rib bgp | best | reason` with two candidates for the same prefix
// on different peers. The higher-LOCAL_PREF peer must win and the JSON
// must name the deciding step.
//
// VALIDATES: cmd-9 reason terminal wiring -- parser accepts "reason",
// bestPipeline invokes bestReasonTerminal, and the output JSON has the
// expected "best-path-reason" shape with the deciding step named.
// PREVENTS: Regression where the "reason" keyword is rejected as unknown
// or silently falls back to the default JSON terminal.
func TestBestPipelineReason_LocalPrefWinner(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))

	fam := family.IPv4Unicast
	nlriBytes := []byte{24, 10, 0, 0} // 10.0.0.0/24

	// Peer A: LOCAL_PREF=100 (loser)
	attrA := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	peerA := storage.NewPeerRIB("192.0.2.1")
	peerA.Insert(fam, attrA, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerA

	// Peer B: LOCAL_PREF=200 (winner)
	attrB := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref200)
	peerB := storage.NewPeerRIB("192.0.2.2")
	peerB.Insert(fam, attrB, nlriBytes)
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	r.bgpPeers[2] = peerB
	r.reselectAIGPRoutes()

	result := r.bestPipeline("*", ribPipe("reason"))

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	entries, ok := parsed["best-path-reason"].([]any)
	require.True(t, ok, "expected best-path-reason array, got %v", parsed)
	require.Len(t, entries, 1)

	entry, ok := entries[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "ipv4/unicast", entry["family"])
	assert.Equal(t, "10.0.0.0/24", entry["prefix"])
	assert.Equal(t, "192.0.2.2", entry["winner-peer"],
		"higher LOCAL_PREF peer must win")

	// The candidates slice lists every peer in the reduction order.
	cands, ok := entry["candidates"].([]any)
	require.True(t, ok)
	assert.Len(t, cands, 2)

	// Exactly one step, and it must be local-preference.
	steps, ok := entry["steps"].([]any)
	require.True(t, ok)
	require.Len(t, steps, 1)
	step, ok := steps[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "local-preference", step["step"])
	assert.Equal(t, "192.0.2.2", step["winner"])
	reason, ok := step["reason"].(string)
	require.True(t, ok, "reason field must be a string")
	assert.Contains(t, reason, "200")
	assert.Contains(t, reason, "100")
}

// TestBestPipelineReason_SingleCandidate verifies a prefix with only one
// candidate still emits a valid explanation entry with an empty step list.
//
// VALIDATES: cmd-9 reason terminal for degenerate single-peer prefixes.
// PREVENTS: Empty JSON or missing entries when no comparisons were needed.
func TestBestPipelineReason_SingleCandidate(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))

	fam := family.IPv4Unicast
	nlriBytes := []byte{24, 10, 0, 0}
	attrA := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	peerA := storage.NewPeerRIB("192.0.2.1")
	peerA.Insert(fam, attrA, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerA
	r.reselectAIGPRoutes()

	result := r.bestPipeline("*", ribPipe("reason"))

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	entries, ok := parsed["best-path-reason"].([]any)
	require.True(t, ok)
	require.Len(t, entries, 1)

	entry, ok := entries[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "192.0.2.1", entry["winner-peer"])
	steps, ok := entry["steps"].([]any)
	require.True(t, ok)
	assert.Empty(t, steps, "no comparisons needed for a single candidate")
}

// TestBestPipelineReason_WithPrefixFilter verifies that filter stages
// between the bestSource and the reason terminal still apply -- only
// matching prefixes get an explanation.
//
// VALIDATES: cmd-9 reason terminal composes with existing filters.
// PREVENTS: Filter stages being silently ignored in the reason path.
func TestBestPipelineReason_WithPrefixFilter(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	fam := family.IPv4Unicast

	// Insert two prefixes; we'll filter for only one.
	nlri1 := []byte{24, 10, 0, 0} // 10.0.0.0/24
	nlri2 := []byte{24, 10, 0, 1} // 10.0.1.0/24
	attr := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)

	peer := storage.NewPeerRIB("192.0.2.1")
	peer.Insert(fam, attr, nlri1)
	peer.Insert(fam, attr, nlri2)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peer
	r.reselectAIGPRoutes()

	result := r.bestPipeline("*", ribPipe("limit", "prefix", "10.0.0.0/24", "reason"))

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	entries, ok := parsed["best-path-reason"].([]any)
	require.True(t, ok)
	require.Len(t, entries, 1, "prefix filter should leave exactly one prefix")

	entry, ok := entries[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "10.0.0.0/24", entry["prefix"])
}

// TestBestPipelineReason_UnknownKeyword verifies that the parser rejects
// a typo like "reasons" instead of silently falling through.
//
// VALIDATES: cmd-9 reason terminal CLI hygiene -- typos surface as errors.
// PREVENTS: Misspelled "reasons" being treated as the default json terminal.
func TestBestPipelineReason_UnknownKeyword(t *testing.T) {
	r := newTestRIBManager(t)
	result := r.bestPipeline("*", ribPipe("reasons"))

	status, data, err := commandAnswer(result)
	assert.Equal(t, statusError, status)
	assert.Empty(t, data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown keyword")
	assert.Contains(t, err.Error(), "reasons")
}

// TestBestPipeline_MultipathPeersInOutput verifies that `| best` answers one
// row per member path, the winner and its multipath sibling, when two peers
// advertise the same prefix with byte-identical AS_PATH and
// bgp/multipath/maximum-paths is > 1.
//
// VALIDATES: cmd-3 phase 3 wiring -- SelectMultipath is invoked by the
// bestSource, and the sibling is a row of its own: selected, `attributes.best`
// false, its peer under `attributes` and the group's size in `ecmp-paths`
// (AC-3 of spec-show-rib-5-bgp-rib).
// PREVENTS: The ECMP set being silently dropped on the CLI query path even
// when the algorithm is correct.
func TestBestPipeline_MultipathPeersInOutput(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	r.maximumPaths.Store(4)

	// Same prefix advertised by two peers with identical attribute bytes.
	// Because the attribute pool deduplicates, both peers' AS_PATH handles
	// will compare equal and the strict-content multipath path fires.
	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	nlriBytes := []byte{24, 10, 0, 0} // 10.0.0.0/24

	peerA := storage.NewPeerRIB("192.0.2.1")
	peerA.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerA

	peerB := storage.NewPeerRIB("192.0.2.2")
	peerB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	r.bgpPeers[2] = peerB
	r.reselectAIGPRoutes()

	result := r.bestPipeline("*", nil)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	rows, ok := parsed["routes"].([]any)
	require.True(t, ok, "expected a routes array")
	require.Len(t, rows, 2, "one row per member path: the winner and its sibling")

	for i, member := range []struct {
		peer string
		best bool
	}{
		{"192.0.2.1", true}, // the lower peer address is primary
		{"192.0.2.2", false},
	} {
		row, isRow := rows[i].(map[string]any)
		require.True(t, isRow)
		assert.Equal(t, "10.0.0.0/24", row["prefix"])
		attributes, isRecord := row["attributes"].(map[string]any)
		require.True(t, isRecord, "row %d carries its attributes, got %v", i, row)
		assert.Equal(t, member.peer, attributes["peer"], "row %d", i)
		assert.Equal(t, member.best, attributes["best"], "row of %s", member.peer)
		assert.Equal(t, true, row["selected"], "row of %s", member.peer)
		assert.Equal(t, float64(2), row["ecmp-paths"], "row of %s", member.peer)
		assert.Equal(t, "10.0.0.1", row["next-hop"], "row of %s", member.peer)
		for _, fields := range []map[string]any{row, attributes} {
			assert.NotContains(t, fields, "best-peer", "row of %s", member.peer)
			assert.NotContains(t, fields, "multipath-peers", "row of %s", member.peer)
		}
	}
}

// TestBestPipeline_MultipathDisabledDefaults verifies that with the default
// maximumPaths=1 a prefix several candidates would tie on answers its winner
// alone, with ecmp-paths null.
//
// VALIDATES: cmd-3 phase 3 default behavior -- zero ECMP when multipath is
// off (AC-3 and C-7 of spec-show-rib-5-bgp-rib). Guards against accidental
// ECMP activation on existing deployments.
// PREVENTS: a sibling row or an equal-cost count leaking into the output when
// the config has no bgp/multipath block.
func TestBestPipeline_MultipathDisabledDefaults(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	// maximumPaths defaults to 1 via the RIBManager constructor, but set
	// explicitly here to document the assumption.
	r.maximumPaths.Store(1)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	nlriBytes := []byte{24, 10, 0, 0}

	peerA := storage.NewPeerRIB("192.0.2.1")
	peerA.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerA
	peerB := storage.NewPeerRIB("192.0.2.2")
	peerB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	r.bgpPeers[2] = peerB
	r.reselectAIGPRoutes()

	result := r.bestPipeline("*", nil)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	rows, _ := parsed["routes"].([]any)
	require.Len(t, rows, 1, "the winner alone answers when maximumPaths=1")
	row, _ := rows[0].(map[string]any)
	attributes, _ := row["attributes"].(map[string]any)
	assert.Equal(t, "192.0.2.1", attributes["peer"], "lower peer address is the winner")
	ecmpPaths, has := row["ecmp-paths"]
	require.True(t, has, "the row carries the ecmp-paths key")
	assert.Nil(t, ecmpPaths, "ecmp-paths must be null when maximumPaths=1")
	assert.NotContains(t, row, "multipath-peers")
	assert.NotContains(t, attributes, "multipath-peers")
}

// TestBestPipelineLockReduced verifies that bestPipeline produces unchanged
// results after lock-scope reduction (peerMu held only for newBestSource,
// released before terminal drain).
//
// VALIDATES: AC-7 bestPipeline lock-scope reduction preserves output.
// PREVENTS: Lock-scope change altering best-path selection or JSON output.
func TestBestPipelineLockReduced(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))

	fam := family.IPv4Unicast

	// Two peers, different LOCAL_PREF for same prefix
	nlri := []byte{24, 10, 0, 0} // 10.0.0.0/24
	attrA := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	peerA := storage.NewPeerRIB("192.0.2.1")
	peerA.Insert(fam, attrA, nlri)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerA

	attrB := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref200)
	peerB := storage.NewPeerRIB("192.0.2.2")
	peerB.Insert(fam, attrB, nlri)
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	r.bgpPeers[2] = peerB

	// Second prefix on peer A only
	nlri2 := []byte{24, 172, 16, 0} // 172.16.0.0/24
	peerA.Insert(fam, attrA, nlri2)
	r.reselectAIGPRoutes()

	// Default JSON terminal
	result := r.bestPipeline("*", nil)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	entries, ok := parsed["routes"].([]any)
	require.True(t, ok, "expected a routes array")
	require.Len(t, entries, 2, "expected 2 best rows (one per prefix)")

	// Count terminal
	result = r.bestPipeline("*", ribPipe("count"))
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	assert.Equal(t, float64(2), parsed["count"])

	// Path filter + count
	result = r.bestPipeline("*", ribPipe("limit", "path", "65001", "count"))
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	assert.Equal(t, float64(2), parsed["count"])

	// Reason terminal still works
	result = r.bestPipeline("*", ribPipe("reason"))
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	reasons, ok := parsed["best-path-reason"].([]any)
	require.True(t, ok, "expected best-path-reason array")
	assert.Len(t, reasons, 2)
}

// TestBestPipelineLimitPeerExcludesOtherWinners proves that `| limit peer <P> | best`
// and `| limit asn <N> | best` emit only winning or multipath-sibling rows
// owned by the selected peer(s), never routes won by another peer merely
// because the selected peer also advertised the same prefix.
//
// VALIDATES: newBestSource Phase 3 filters every recorded winner and multipath
// sibling against sel for both `| limit peer` and `| limit asn`.
// PREVENTS: `show rib bgp | limit peer <loser> | best` or `| limit asn <N> | best`
// returning winners or ECMP siblings belonging to other peers.
func TestBestPipelineLimitPeerExcludesOtherWinners(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	r.maximumPaths.Store(4)

	fam := family.IPv4Unicast
	// Prefix 1: 10.1.0.0/24 — Peer B (AS 65002, LP 200) beats Peer A (AS 65001, LP 100).
	nlri1 := []byte{24, 10, 1, 0}
	// Prefix 2: 10.2.0.0/24 — Peer A (AS 65001) and Peer C (AS 65003) tie as ECMP siblings (LP 100);
	// Peer B (AS 65002, LP 50) loses.
	nlri2 := []byte{24, 10, 2, 0}
	// Prefix 3: 10.3.0.0/24 — Peer A (AS 65001) alone wins.
	nlri3 := []byte{24, 10, 3, 0}

	attrLP50 := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, []byte{0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0x32})
	attrLP100 := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	attrLP200 := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref200)

	peerA := storage.NewPeerRIB("192.0.2.1")
	peerA.Insert(fam, attrLP100, nlri1)
	peerA.Insert(fam, attrLP100, nlri2)
	peerA.Insert(fam, attrLP100, nlri3)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1"), PeerASN: 65001}
	r.bgpPeers[1] = peerA

	peerB := storage.NewPeerRIB("192.0.2.2")
	peerB.Insert(fam, attrLP200, nlri1)
	peerB.Insert(fam, attrLP50, nlri2)
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2"), PeerASN: 65002}
	r.bgpPeers[2] = peerB

	peerC := storage.NewPeerRIB("192.0.2.3")
	peerC.Insert(fam, attrLP100, nlri2)
	r.peerMeta[3] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.3"), PeerASN: 65003}
	r.bgpPeers[3] = peerC

	r.reselectAIGPRoutes()

	decodeRows := func(t *testing.T, result any) []map[string]any {
		t.Helper()
		var parsed map[string]any
		require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
		raw, ok := parsed["routes"].([]any)
		require.True(t, ok, "expected routes array, got %v", parsed)
		rows := make([]map[string]any, 0, len(raw))
		for _, item := range raw {
			row, isMap := item.(map[string]any)
			require.True(t, isMap)
			rows = append(rows, row)
		}
		return rows
	}

	rowPeer := func(t *testing.T, row map[string]any) string {
		t.Helper()
		attrs, ok := row["attributes"].(map[string]any)
		require.True(t, ok)
		peer, _ := attrs["peer"].(string)
		return peer
	}

	t.Run("limit peer excludes prefix won by another peer and excludes other ECMP sibling", func(t *testing.T) {
		rowsA := decodeRows(t, r.bestPipeline("*", ribPipe("limit", "peer", "192.0.2.1")))
		require.Len(t, rowsA, 2, "Peer A must see only 10.2.0.0/24 (ECMP member) and 10.3.0.0/24 (sole winner), never 10.1.0.0/24 won by Peer B")
		prefixes := make([]string, 0, len(rowsA))
		for _, row := range rowsA {
			assert.Equal(t, "192.0.2.1", rowPeer(t, row), "every emitted row must belong to Peer A")
			pfx, ok := row["prefix"].(string)
			require.True(t, ok, "row prefix must be a string")
			prefixes = append(prefixes, pfx)
		}
		assert.Equal(t, []string{"10.2.0.0/24", "10.3.0.0/24"}, prefixes)
	})

	t.Run("limit peer on ECMP sibling emits only sibling row and excludes winner", func(t *testing.T) {
		rowsC := decodeRows(t, r.bestPipeline("*", ribPipe("limit", "peer", "192.0.2.3")))
		require.Len(t, rowsC, 1, "Peer C must see only its own ECMP member row for 10.2.0.0/24")
		assert.Equal(t, "10.2.0.0/24", rowsC[0]["prefix"])
		assert.Equal(t, "192.0.2.3", rowPeer(t, rowsC[0]))
		assert.Equal(t, float64(2), rowsC[0]["ecmp-paths"])
	})

	t.Run("limit peer on loser of ECMP prefix excludes both ECMP members", func(t *testing.T) {
		rowsB := decodeRows(t, r.bestPipeline("*", ribPipe("limit", "peer", "192.0.2.2")))
		require.Len(t, rowsB, 1, "Peer B must see only 10.1.0.0/24, never 10.2.0.0/24 won by Peer A/C")
		assert.Equal(t, "10.1.0.0/24", rowsB[0]["prefix"])
		assert.Equal(t, "192.0.2.2", rowPeer(t, rowsB[0]))
	})

	t.Run("limit asn excludes winners and siblings from other ASes", func(t *testing.T) {
		rowsAS65001 := decodeRows(t, r.bestPipeline("*", ribPipe("limit", "asn", "65001")))
		require.Len(t, rowsAS65001, 2)
		for _, row := range rowsAS65001 {
			assert.Equal(t, "192.0.2.1", rowPeer(t, row))
		}
		assert.Equal(t, "10.2.0.0/24", rowsAS65001[0]["prefix"])
		assert.Equal(t, "10.3.0.0/24", rowsAS65001[1]["prefix"])

		rowsAS65002 := decodeRows(t, r.bestPipeline("*", ribPipe("limit", "asn", "65002")))
		require.Len(t, rowsAS65002, 1)
		assert.Equal(t, "10.1.0.0/24", rowsAS65002[0]["prefix"])
		assert.Equal(t, "192.0.2.2", rowPeer(t, rowsAS65002[0]))

		rowsAS65003 := decodeRows(t, r.bestPipeline("*", ribPipe("limit", "asn", "65003")))
		require.Len(t, rowsAS65003, 1)
		assert.Equal(t, "10.2.0.0/24", rowsAS65003[0]["prefix"])
		assert.Equal(t, "192.0.2.3", rowPeer(t, rowsAS65003[0]))
	})
}
