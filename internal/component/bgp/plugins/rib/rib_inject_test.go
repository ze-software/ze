// Design: docs/architecture/plugin/rib-storage-design.md — BMP injection tests

package rib

import (
	"encoding/json"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/family"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// minimalAttrs is a valid attribute set with ORIGIN(IGP) + AS_PATH(empty) + NEXT_HOP(10.0.0.1).
// Satisfies RFC 7606 mandatory attribute requirements for UPDATE with NLRI.
var minimalAttrs = []byte{
	0x40, 0x01, 0x01, 0x00, // ORIGIN: flags=0x40, type=1, len=1, value=IGP(0)
	0x40, 0x02, 0x00, // AS_PATH: flags=0x40, type=2, len=0 (empty)
	0x40, 0x03, 0x04, 10, 0, 0, 1, // NEXT_HOP: flags=0x40, type=3, len=4, value=10.0.0.1
}

const minimalUpdatePrefixLen = 24

// ipv4UpdateBody builds a minimal BGP UPDATE body (no header) announcing
// the given /24 IPv4 prefix with mandatory attributes.
// Wire format: withdrawn_len(2) + attr_len(2) + attrs + NLRI(prefix_len_byte + prefix_bytes).
func ipv4UpdateBody(prefixBytes ...byte) []byte {
	attrLen := len(minimalAttrs)
	buf := []byte{
		0x00, 0x00, // withdrawn routes length = 0
		byte(attrLen >> 8), byte(attrLen), // total path attribute length
	}
	buf = append(buf, minimalAttrs...)
	buf = append(buf, minimalUpdatePrefixLen)
	return append(buf, prefixBytes...)
}

// ipv4WithdrawBody builds a BGP UPDATE body that withdraws the given prefix.
// Wire format: withdrawn_len(2) + withdrawn(prefix_len + bytes) + attr_len(2).
func ipv4WithdrawBody(prefixLen byte, prefixBytes ...byte) []byte {
	wdLen := 1 + len(prefixBytes)
	buf := []byte{
		byte(wdLen >> 8), byte(wdLen), // withdrawn routes length
		prefixLen, // withdrawn prefix length
	}
	buf = append(buf, prefixBytes...)
	buf = append(buf, 0x00, 0x00) // total path attribute length = 0
	return buf
}

// TestInjectWireRouteStoresBMPProtocol verifies handleInjectWireRoute stores
// routes under ribInPool[bmpProtocolID], not under bgpPeers.
//
// VALIDATES: AC-1 — Route stored in ribInPool[bmpProtocolID] under composite peer key.
// PREVENTS: BMP routes leaking into bgpPeers.
func TestInjectWireRouteStoresBMPProtocol(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}

	update := ipv4UpdateBody(10, 0, 0)
	err := r.handleInjectWireRoute("bmp", "router1:10.0.0.1", update)
	require.NoError(t, err)

	// Route must be in bmpProtocolID slot.
	bmpPeers := r.ribInPool[bmpProtocolID]
	require.NotNil(t, bmpPeers["router1:10.0.0.1"])
	assert.Equal(t, 1, bmpPeers["router1:10.0.0.1"].Len())

	// Route must NOT be in bgpPeers: composite monitor keys do not identify
	// configured BGP owners. Assert the received-peer map stayed untouched.
	assert.Empty(t, r.bgpPeers, "BMP injection must not create bgpPeers entries")

	// Verify the actual prefix is stored by looking it up.
	nlri := []byte{24, 10, 0, 0}
	_, ok := bmpPeers["router1:10.0.0.1"].Lookup(ipv4Uni, nlri)
	assert.True(t, ok, "prefix 10.0.0.0/24 should be stored")
}

// TestBMPRoutesExcludedFromBestPath verifies gatherCandidatesLocked does
// not consider routes stored under bmpProtocolID.
//
// VALIDATES: AC-3 — Best-path selects only real peer's route. BMP route not considered.
// PREVENTS: BMP-monitored routes entering FIB/loc-RIB.
func TestBMPRoutesExcludedFromBestPath(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}
	nlri := []byte{24, 10, 0, 0}
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00} // ORIGIN IGP

	// Insert same prefix via both BGP and BMP.
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("10.0.0.1")}
	r.bgpPeers[1] = storage.NewPeerRIB("10.0.0.1")
	r.bgpPeers[1].Insert(ipv4Uni, attrBytes, nlri)

	bmpPeers := r.ribInPool[bmpProtocolID]
	bmpPeers["router1:10.0.0.2"] = storage.NewPeerRIB("router1:10.0.0.2")
	bmpPeers["router1:10.0.0.2"].Insert(ipv4Uni, attrBytes, nlri)

	r.peerMu.RLock()
	candidates := r.gatherCandidatesLocked(ipv4Uni, nlri, false)
	r.peerMu.RUnlock()
	defer releaseCandidates(candidates)

	require.Len(t, candidates, 1, "only BGP peer should be a candidate")
	assert.Equal(t, "10.0.0.1", candidates[0].PeerAddr)
}

// TestInjectWireRouteWithdraw verifies withdrawal removes the route from
// the bmpProtocolID peer.
//
// VALIDATES: withdraw within InjectWireRoute removes the correct prefix.
// PREVENTS: stale routes persisting after withdrawal.
func TestInjectWireRouteWithdraw(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}
	nlri := []byte{24, 10, 0, 0}

	// Inject a route.
	update := ipv4UpdateBody(10, 0, 0)
	err := r.handleInjectWireRoute("bmp", "router1:peer1", update)
	require.NoError(t, err)

	bmpPeers := r.ribInPool[bmpProtocolID]
	require.Equal(t, 1, bmpPeers["router1:peer1"].Len())

	// Withdraw it.
	withdraw := ipv4WithdrawBody(24, 10, 0, 0)
	err = r.handleInjectWireRoute("bmp", "router1:peer1", withdraw)
	require.NoError(t, err)

	_, ok := bmpPeers["router1:peer1"].Lookup(ipv4Uni, nlri)
	assert.False(t, ok, "prefix should be withdrawn")
	assert.Equal(t, 0, bmpPeers["router1:peer1"].Len())
}

// TestWithdrawAllForPeer verifies withdrawAllForPeer removes all routes
// for a specific peer under a protocol.
//
// VALIDATES: AC-5 — BMP Peer Down withdraws all routes for that peer.
// PREVENTS: orphaned routes after peer down.
func TestWithdrawAllForPeer(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00}

	bmpPeers := r.ribInPool[bmpProtocolID]
	bmpPeers["router1:peer1"] = storage.NewPeerRIB("router1:peer1")
	bmpPeers["router1:peer1"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 0})
	bmpPeers["router1:peer1"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 1})
	bmpPeers["router1:peer2"] = storage.NewPeerRIB("router1:peer2")
	bmpPeers["router1:peer2"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 2})

	r.withdrawAllForPeer("bmp", "router1:peer1")

	assert.Nil(t, r.ribInPool[bmpProtocolID]["router1:peer1"], "peer1 should be removed")
	assert.NotNil(t, r.ribInPool[bmpProtocolID]["router1:peer2"], "peer2 should remain")
	assert.Equal(t, 1, r.ribInPool[bmpProtocolID]["router1:peer2"].Len())
}

// TestWithdrawAllForRouter verifies withdrawAllForRouter removes all peers
// matching the router prefix.
//
// VALIDATES: AC-6 — BMP session disconnect withdraws all peers of that router.
// PREVENTS: orphaned routes from disconnected routers.
func TestWithdrawAllForRouter(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00}

	bmpPeers := r.ribInPool[bmpProtocolID]
	bmpPeers["192.168.1.1:5678:peer1"] = storage.NewPeerRIB("192.168.1.1:5678:peer1")
	bmpPeers["192.168.1.1:5678:peer1"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 0})
	bmpPeers["192.168.1.1:5678:peer2"] = storage.NewPeerRIB("192.168.1.1:5678:peer2")
	bmpPeers["192.168.1.1:5678:peer2"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 1})
	bmpPeers["192.168.2.1:9999:peer3"] = storage.NewPeerRIB("192.168.2.1:9999:peer3")
	bmpPeers["192.168.2.1:9999:peer3"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 2})

	r.withdrawAllForRouter("bmp", "192.168.1.1:5678")

	assert.Nil(t, r.ribInPool[bmpProtocolID]["192.168.1.1:5678:peer1"], "router1 peer1 should be removed")
	assert.Nil(t, r.ribInPool[bmpProtocolID]["192.168.1.1:5678:peer2"], "router1 peer2 should be removed")
	assert.NotNil(t, r.ribInPool[bmpProtocolID]["192.168.2.1:9999:peer3"], "router2 peer should remain")
}

// TestShowProtocolPipelineBMP verifies showProtocolPipeline returns routes
// only from the requested protocol.
//
// VALIDATES: AC-10 — bmp rib show displays BMP routes only.
// PREVENTS: BGP routes appearing in BMP show output.
func TestShowProtocolPipelineBMP(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00}

	// Insert BGP route.
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("10.0.0.1")}
	r.bgpPeers[1] = storage.NewPeerRIB("10.0.0.1")
	r.bgpPeers[1].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 0})

	// Insert BMP route.
	bmpPeers := r.ribInPool[bmpProtocolID]
	bmpPeers["router1:peer1"] = storage.NewPeerRIB("router1:peer1")
	bmpPeers["router1:peer1"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 1})

	status, result, err := r.showProtocolPipeline("bmp", nil)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))

	ribIn := receivedRowsByPeer(t, parsed)
	require.NotEmpty(t, ribIn, "the answer carries received routes")

	assert.Contains(t, ribIn, "router1:peer1", "BMP peer should be present")
	assert.NotContains(t, ribIn, "10.0.0.1", "BGP peer should not be in BMP show")
}

// TestShowProtocolPipelineSelector verifies showProtocolPipeline filters
// by peer selector when provided.
//
// VALIDATES: LG routes endpoint filters by peer name. The selector arrives as
// the pipeline's own `peer <selector>` words, which is the only spelling the
// model states (ze-rib-cmd.yang): a bare token after the protocol is not one.
func TestShowProtocolPipelineSelector(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00}

	bmpPeers := r.ribInPool[bmpProtocolID]
	bmpPeers["router1:peer1"] = storage.NewPeerRIB("router1:peer1")
	bmpPeers["router1:peer1"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 0})
	bmpPeers["router1:peer2"] = storage.NewPeerRIB("router1:peer2")
	bmpPeers["router1:peer2"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 1})

	status, result, err := r.showProtocolPipeline("bmp", ribPipe("limit", "peer", "router1:peer1"))
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))

	ribIn := receivedRowsByPeer(t, parsed)
	require.NotEmpty(t, ribIn, "the answer carries received routes")
	assert.Contains(t, ribIn, "router1:peer1")
	assert.NotContains(t, ribIn, "router1:peer2")
}

// TestShowProtocolPipelineRefusesUnknownProtocol proves a protocol the
// registry does not hold is an error that names the registered ones, rather
// than an answer that reads as data.
func TestShowProtocolPipelineRefusesUnknownProtocol(t *testing.T) {
	r := newTestRIBManager(t)

	status, _, err := r.showProtocolPipeline("nosuch", nil)
	require.Error(t, err)
	assert.Equal(t, statusError, status)
	assert.Contains(t, err.Error(), `internal fault: the RIB process holds no protocol "nosuch"`)
	assert.Contains(t, err.Error(), "ze show plugin list")
}

// TestInjectWireRouteShortBody verifies that a too-short UPDATE body
// is rejected without panic.
//
// VALIDATES: boundary test — UPDATE body below minimum length.
func TestInjectWireRouteShortBody(t *testing.T) {
	r := newTestRIBManager(t)

	err := r.handleInjectWireRoute("bmp", "router1:peer1", []byte{0x00, 0x00})
	require.NoError(t, err, "short body should be silently dropped, not error")

	bmpPeers := r.ribInPool[bmpProtocolID]
	assert.Nil(t, bmpPeers["router1:peer1"], "no PeerRIB should be created for short body")
}

// TestInjectWireRouteUnknownProtocol verifies that an unregistered protocol
// is silently ignored.
func TestInjectWireRouteUnknownProtocol(t *testing.T) {
	r := newTestRIBManager(t)

	update := ipv4UpdateBody(10, 0, 0)
	err := r.handleInjectWireRoute("nonexistent", "peer1", update)
	require.NoError(t, err)

	// No crash, no new entries in ribInPool.
	for _, protoPeers := range r.ribInPool {
		assert.Empty(t, protoPeers)
	}
}

// TestBGPShowExcludesBMP verifies the inbound show pipeline (show rib bgp)
// does not include BMP protocol routes.
//
// VALIDATES: AC-10 — show rib bgp excludes BMP routes.
func TestBGPShowExcludesBMP(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00}

	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("10.0.0.1")}
	r.bgpPeers[1] = storage.NewPeerRIB("10.0.0.1")
	r.bgpPeers[1].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 0})

	bmpPeers := r.ribInPool[bmpProtocolID]
	bmpPeers["router1:peer1"] = storage.NewPeerRIB("router1:peer1")
	bmpPeers["router1:peer1"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 0, 1})

	result := r.showPipeline("*", nil)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))

	ribIn := receivedRowsByPeer(t, parsed)
	require.NotEmpty(t, ribIn, "the answer carries received routes")
	assert.Contains(t, ribIn, "10.0.0.1", "BGP peer should be present")
	assert.NotContains(t, ribIn, "router1:peer1", "BMP peer must not appear in show rib bgp")
}

// TestShowProtocolPipelineMultiplePeerSelectorsUnion proves that a protocol RIB
// query carrying multiple `| limit peer <key>` operations (as produced when
// `show rib bmp | limit asn <ASN>` resolves several peers and pre-/post-policy
// feeds sharing an AS) unions routes across all listed peer keys and excludes
// other peers across rows, `| count`, `| totals`, `| histogram`, and `| status`.
//
// VALIDATES: code-1 — multi-peer union on protocol RIB queries and empty
// sentinel behavior.
// PREVENTS: duplicate-peer refusal or dropped feeds when multiple BMP peer
// keys belong to the same remote AS.
func TestShowProtocolPipelineMultiplePeerSelectorsUnion(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.IPv4Unicast
	attrBytes := []byte{0x40, 0x01, 0x01, 0x00}

	bmpPeers := r.ribInPool[bmpProtocolID]
	// AS 65001 peer 1 pre-policy + post-policy feeds, plus AS 65001 peer 2.
	bmpPeers["192.0.2.1:11019:10.0.0.1"] = storage.NewPeerRIB("192.0.2.1:11019:10.0.0.1")
	bmpPeers["192.0.2.1:11019:10.0.0.1"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 1, 0})
	bmpPeers["192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy"] = storage.NewPeerRIB("192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy")
	bmpPeers["192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 2, 0})
	bmpPeers["192.0.2.1:11019:10.0.0.2"] = storage.NewPeerRIB("192.0.2.1:11019:10.0.0.2")
	bmpPeers["192.0.2.1:11019:10.0.0.2"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 3, 0})
	// AS 65002 peer (must be excluded).
	bmpPeers["192.0.2.1:11019:10.0.0.9"] = storage.NewPeerRIB("192.0.2.1:11019:10.0.0.9")
	bmpPeers["192.0.2.1:11019:10.0.0.9"].Insert(ipv4Uni, attrBytes, []byte{24, 10, 9, 0})

	multiPeerOps := []sdk.PipeOperation{
		{Name: filterLimit, Args: []string{rowKeyPeer, "192.0.2.1:11019:10.0.0.1"}},
		{Name: filterLimit, Args: []string{rowKeyPeer, "192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy"}},
		{Name: filterLimit, Args: []string{rowKeyPeer, "192.0.2.1:11019:10.0.0.2"}},
	}

	status, result, err := r.showProtocolPipeline("bmp", multiPeerOps)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	ribIn := receivedRowsByPeer(t, parsed)
	assert.Contains(t, ribIn, "192.0.2.1:11019:10.0.0.1")
	assert.Contains(t, ribIn, "192.0.2.1:11019:10.0.0.1:adj-rib-in-post-policy")
	assert.Contains(t, ribIn, "192.0.2.1:11019:10.0.0.2")
	assert.NotContains(t, ribIn, "192.0.2.1:11019:10.0.0.9")

	// Count terminal reflects the union of all 3 matching peer keys.
	countOps := append(append([]sdk.PipeOperation(nil), multiPeerOps...), sdk.PipeOperation{Name: terminalCount})
	status, countResult, err := r.showProtocolPipeline("bmp", countOps)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	countMap, ok := countResult.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, 3, countMap[jsonKeyCount])

	// Status view through showPipeline also respects multiple protocol peer keys.
	statusOps := append([]sdk.PipeOperation{{Name: filterLimit, Args: []string{limitKeyProtocol, "bmp"}}}, multiPeerOps...)
	statusOps = append(statusOps, sdk.PipeOperation{Name: pipeOpStatus})
	statusAns, ok := r.showPipeline("*", statusOps).(map[string]any)
	require.True(t, ok, "expected status map, got %T", statusAns)
	assert.Equal(t, 3, statusAns[jsonKeyRoutesIn])
	assert.Equal(t, 3, statusAns[jsonKeyPeers])

	// Unmatchable sentinel returns empty routes and 0 count cleanly.
	emptyOps := []sdk.PipeOperation{{Name: filterLimit, Args: []string{rowKeyPeer, "\x00bmp-no-matching-peer"}}}
	status, emptyResult, err := r.showProtocolPipeline("bmp", emptyOps)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	var emptyParsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, emptyResult), &emptyParsed))
	assert.Empty(t, emptyParsed["routes"])
	assert.Equal(t, float64(0), emptyParsed["routes-total"])
}

type failingPipelineIter struct {
	run *inspectionRun
	err error
}

func (f *failingPipelineIter) Next() (RouteItem, bool) {
	f.run.err = f.err
	return RouteItem{}, false
}

func (f *failingPipelineIter) Meta() PipelineMeta {
	return PipelineMeta{Refusal: f.run.err}
}

// TestShowProtocolPipelineSurfacesErrors proves that runProtocolPipelineStages
// (called by showProtocolPipeline) surfaces inspection.err and terminal/document
// refusals on every branch instead of silently returning statusDone with empty
// or partial JSON.
//
// VALIDATES: code-7 — showProtocolPipeline checks inspection.err and
// meta.Refusal on document, provenance, and terminal branches.
// PREVENTS: silent error dropping on protocol RIB queries.
func TestShowProtocolPipelineSurfacesErrors(t *testing.T) {
	r := newTestRIBManager(t)
	sentinel := errors.New("inspection filter failed mid-walk")

	t.Run("document branch surfaces inspection error", func(t *testing.T) {
		var run inspectionRun
		src := &failingPipelineIter{run: &run, err: sentinel}
		status, _, err := r.runProtocolPipelineStages(src, &run, wholeTableRead{}, nil, false)
		assert.Equal(t, statusError, status)
		require.ErrorIs(t, err, sentinel)
	})

	t.Run("provenance branch surfaces inspection error", func(t *testing.T) {
		var run inspectionRun
		src := &failingPipelineIter{run: &run, err: sentinel}
		walk := exactRead{prefix: netip.MustParsePrefix("10.0.0.0/24")}
		status, _, err := r.runProtocolPipelineStages(src, &run, walk, nil, true)
		assert.Equal(t, statusError, status)
		require.ErrorIs(t, err, sentinel)
	})

	t.Run("terminal branch surfaces inspection error", func(t *testing.T) {
		var run inspectionRun
		src := &failingPipelineIter{run: &run, err: sentinel}
		stages := []pipelineStage{{kind: terminalCount, terminal: true}}
		status, _, err := r.runProtocolPipelineStages(src, &run, wholeTableRead{}, stages, false)
		assert.Equal(t, statusError, status)
		require.ErrorIs(t, err, sentinel)
	})
}
