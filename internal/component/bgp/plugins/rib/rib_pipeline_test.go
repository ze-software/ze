package rib

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/redistevents"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// --- Phase 1: Path matching ---

// TestPathMatchContiguous verifies contiguous AS path subsequence matching.
//
// VALIDATES: path filter with "64501,64502" matches contiguous subsequence in AS_PATH.
// PREVENTS: Non-contiguous matches being accepted.
func TestPathMatchContiguous(t *testing.T) {
	tests := []struct {
		name    string
		asPath  []uint32
		pattern string
		want    bool
	}{
		{"exact match single", []uint32{64501}, "64501", true},
		{"contiguous pair", []uint32{64500, 64501, 64502, 64503}, "64501,64502", true},
		{"non-contiguous fails", []uint32{64501, 64999, 64502}, "64501,64502", false},
		{"full path match", []uint32{64501, 64502}, "64501,64502", true},
		{"single not present", []uint32{64501, 64502}, "64503", false},
		{"empty path", []uint32{}, "64501", false},
		{"empty pattern", []uint32{64501}, "", true},
		{"anchored start match", []uint32{64501, 64502}, "^64501", true},
		{"anchored start no match", []uint32{64502, 64501}, "^64501", false},
		{"anchored with multiple", []uint32{64501, 64502, 64503}, "^64501,64502", true},
		{"anchored mismatch", []uint32{64500, 64501, 64502}, "^64501,64502", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchASPath(tt.asPath, tt.pattern)
			assert.Equal(t, tt.want, got, "matchASPath(%v, %q)", tt.asPath, tt.pattern)
		})
	}
}

// TestRouteItemFromInbound verifies RouteItem construction from Adj-RIB-In entries.
//
// VALIDATES: RouteItem correctly carries peer, family, prefix, direction from pool entries.
// PREVENTS: Missing fields in pipeline items from inbound RIB.
func TestRouteItemFromInbound(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity)
	nlriBytes := []byte{24, 10, 0, 0}

	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Use the source iterator
	src := newInboundSource(r, "*", wholeTableRead{})
	item, ok := src.Next()
	require.True(t, ok, "expected at least one item")
	assert.Equal(t, "192.0.2.1", item.Peer)
	assert.Equal(t, family.IPv4Unicast, item.Family)
	assert.Equal(t, "10.0.0.0/24", item.Prefix)
	assert.Equal(t, rpc.DirectionReceived, item.Direction)
	assert.NotNil(t, item.InEntry)
}

// --- Phase 2: Filter stages ---

// TestFilterPath verifies the path filter stage.
//
// VALIDATES: path filter passes routes with matching AS path and rejects non-matching.
// PREVENTS: Path filter accepting routes without the specified AS in the path.
func TestFilterPath(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501, 64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
	}

	src := &sliceSource{items: items}
	f := newPathFilter(src, mustPathPattern("64501"))

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	require.Len(t, results, 2, "expected 2 routes matching path 64501")
	assert.Equal(t, "10.0.0.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.2.0/24", results[1].Prefix)
}

// TestFilterFamily verifies the family filter stage.
//
// VALIDATES: family filter only passes routes matching the specified address family.
// PREVENTS: Routes from non-matching families leaking through.
func TestFilterFamily(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24"},
		{Peer: "p1", Family: family.IPv6Unicast, Prefix: "2001:db8::/32"},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24"},
	}

	src := &sliceSource{items: items}
	f := newFamilyFilter(src, family.IPv4Unicast)

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	require.Len(t, results, 2)
	assert.Equal(t, "10.0.0.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.1.0/24", results[1].Prefix)
}

// TestFilterPrefix verifies the prefix filter stage.
//
// VALIDATES: prefix filter matches routes whose prefix starts with the given string.
// PREVENTS: Prefix filter matching unrelated prefixes.
func TestFilterPrefix(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24"},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "172.16.0.0/24"},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24"},
	}

	src := &sliceSource{items: items}
	f := newPrefixFilter(src, "10.0")

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	require.Len(t, results, 2)
	assert.Equal(t, "10.0.0.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.1.0/24", results[1].Prefix)
}

// TestFilterCommunity verifies the community filter stage.
//
// VALIDATES: community filter passes routes with matching community.
// PREVENTS: Routes without the specified community passing through.
func TestFilterCommunity(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{Communities: []attribute.Community{attribute.Community(65000<<16 | 100), attribute.Community(65000<<16 | 200)}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{Communities: []attribute.Community{attribute.Community(65001<<16 | 100)}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{Communities: []attribute.Community{attribute.Community(65000<<16 | 100)}}},
	}

	src := &sliceSource{items: items}
	value, err := attribute.ParseCommunity("65000:100")
	require.NoError(t, err)
	f := newCommunityFilter(src, attribute.Community(value))

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	require.Len(t, results, 2)
	assert.Equal(t, "10.0.0.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.2.0/24", results[1].Prefix)
}

// TestFilterMatch verifies the match filter stage (server-side text search).
//
// VALIDATES: match filter checks route field values (prefix, peer, family, next-hop).
// PREVENTS: match only working on serialized JSON text.
func TestFilterMatch(t *testing.T) {
	items := []RouteItem{
		{Peer: "192.0.2.1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24"},
		{Peer: "192.0.2.2", Family: family.IPv6Unicast, Prefix: "2001:db8::/32"},
		{Peer: "192.0.2.3", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24"},
	}

	src := &sliceSource{items: items}
	f := newMatchFilter(src, "10.0", showRowJSON)

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	// Should match prefixes containing "10.0" and peer "192.0.2.1" etc.
	// All items have "10.0" in peer or prefix
	require.Len(t, results, 2, "match '10.0' should find 2 routes with 10.0 in prefix")
	assert.Equal(t, "10.0.0.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.1.0/24", results[1].Prefix)
}

// --- Phase 3: Terminal stages and pipeline builder ---

// TestTerminalCount verifies the count terminal.
//
// VALIDATES: count terminal drains iterator and returns count in metadata.
// PREVENTS: count terminal serializing routes instead of just counting.
func TestTerminalCount(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24"},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24"},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24"},
	}

	src := &sliceSource{items: items}
	ct := newCountTerminal(src)

	// Count terminal produces no items
	_, ok := ct.Next()
	assert.False(t, ok, "count terminal should produce no items")

	meta := ct.Meta()
	assert.Equal(t, 3, meta.Count)
}

// TestTerminalJSON verifies the json terminal serializes routes.
//
// VALIDATES: json terminal serializes all route items to JSON.
// PREVENTS: Routes being dropped during JSON serialization.
func TestTerminalJSON(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", Direction: rpc.DirectionReceived},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", Direction: rpc.DirectionReceived},
	}

	src := &sliceSource{items: items}
	jt := newRoutesDocument(src)

	meta := jt.Meta()
	assert.Equal(t, 2, meta.Count)
	assert.NotEmpty(t, meta.JSON)

	// Verify JSON is valid
	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(meta.JSON), &result))
}

// TestBuildPipeline verifies pipeline construction from args.
//
// VALIDATES: buildPipeline correctly parses scope and filter stages from args.
// PREVENTS: Misparse of scope keywords vs filter keywords.
func TestBuildPipeline(t *testing.T) {
	r := newTestRIBManager(t)

	// Insert a test route
	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	tests := []struct {
		name     string
		args     []string
		wantJSON bool // false = count terminal
	}{
		{"count terminal", []string{"count"}, false},
		{"path then count", []string{"limit", "path", "64501", "count"}, false},
		{"family filter", []string{"limit", "family", family.IPv4Unicast.String()}, true},
		{"no args = json default", nil, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := r.showPipeline("*", ribPipe(tt.args...))
			assert.NotEmpty(t, result)

			var parsed map[string]any
			require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
			if !tt.wantJSON {
				_, hasCount := parsed["count"]
				assert.True(t, hasCount, "expected count in result")
			}
		})
	}
}

// TestBuildPipelineUnknownKeyword verifies unknown keywords return error.
//
// VALIDATES: Unknown pipeline keywords produce an error response.
// PREVENTS: Silent ignore of typos in pipeline args.
func TestBuildPipelineUnknownKeyword(t *testing.T) {
	r := newTestRIBManager(t)

	result := r.showPipeline("*", ribPipe("bogus"))
	status, data, err := commandAnswer(result)
	assert.Equal(t, statusError, status)
	assert.Empty(t, data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "unknown keyword: bogus")
}

// TestBuildPipelineFilterKeywordNoValue verifies filter keywords without values return error.
//
// VALIDATES: Filter keywords without values produce an error response.
// PREVENTS: Silent empty filter when user forgets the value.
func TestBuildPipelineFilterKeywordNoValue(t *testing.T) {
	r := newTestRIBManager(t)

	tests := []struct {
		name string
		ops  []sdk.PipeOperation
		want string
	}{
		{"limit path no value", ribPipe("limit", "path"), "limit requires <key> <value>"},
		{"limit community no value", ribPipe("limit", "community"), "limit requires <key> <value>"},
		{"limit family no value", ribPipe("limit", "family"), "limit requires <key> <value>"},
		{"limit prefix no value", ribPipe("limit", "prefix"), "limit requires <key> <value>"},
		{"limit path empty value", []sdk.PipeOperation{{Name: filterLimit, Args: []string{filterPath, ""}}}, "limit path requires a value"},
		{"match no value", ribPipe("match"), "match requires a value"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := r.showPipeline("*", tt.ops)
			status, data, err := commandAnswer(result)
			assert.Equal(t, statusError, status)
			assert.Empty(t, data)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}

// --- Phase 4: Unified show rib bgp / show rib bgp | best ---

// TestShowPipelineBothDirections verifies `| sent-received` counts the rows of
// both directions, and a line that names no scope the received rows alone.
//
// VALIDATES: sent-received reads both adj-rib-in and adj-rib-out routes; a bare
// show rib bgp reads the received ones (C-9 of spec-show-rib-5-bgp-rib), seen
// in the rows themselves, where TestDefaultScopeReceived reads the scope word
// parsePipelineOperations resolves.
// PREVENTS: sent-received returning one direction, or the default returning the
// advertised rows too.
func TestShowPipelineBothDirections(t *testing.T) {
	r := newTestRIBManager(t)

	// Add inbound route
	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Add outbound route
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"172.16.0.0/24": {
				Family: family.IPv4Unicast, Prefix: "172.16.0.0/24", NextHop: "10.0.0.1",
			},
		},
	})

	result := r.showPipeline("*", ribPipe(scopeSentReceived, "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	count, ok := parsed["count"]
	require.True(t, ok, "expected count key")
	assert.Equal(t, float64(2), count, "expected 2 routes (1 in + 1 out)")

	// The same tables with no scope typed: the received route alone.
	records, streaming := r.showPipeline("*", nil).(sdk.Records)
	require.True(t, streaming, "a line with no operation must answer its rows")
	rows, ok := drainShowRecords(t, records)[showRowsEnvelopeKey].([]any)
	require.True(t, ok, "expected a routes array")
	require.Len(t, rows, 1, "the default scope must keep only the received route")
	row, ok := rows[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "10.0.0.0/24", row[rowKeyPrefix])
	attributes, ok := row[rowKeyAttributes].(map[string]any)
	require.True(t, ok, "a received row must nest attributes")
	assert.Equal(t, "received", attributes[rowKeyDirection])
}

// TestShowPipelineReceivedScope verifies received scope returns only inbound.
//
// VALIDATES: show rib bgp | received returns only adj-rib-in routes.
// PREVENTS: Outbound routes leaking into received scope.
func TestShowPipelineReceivedScope(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}

	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"172.16.0.0/24": {
				Family: family.IPv4Unicast, Prefix: "172.16.0.0/24", NextHop: "10.0.0.1",
			},
		},
	})

	result := r.showPipeline("*", ribPipe("received", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	count := parsed["count"]
	assert.Equal(t, float64(1), count, "expected 1 received route")
}

// VALIDATES: A path ID does not split a destination, and filters apply before
// either total is counted.
func TestShowRIBTotalsCountsPrefixesAndPaths(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.IPv4Unicast
	addr := netip.MustParseAddr("192.0.2.1")
	peerRIB := storage.NewPeerRIB(addr.String())
	peerRIB.SetAddPath(fam, true)
	attrs := concatBytes(testWireOriginIGP, testWireNextHop)
	peerRIB.Insert(fam, attrs, []byte{0, 0, 0, 0, 24, 10, 0, 0})
	peerRIB.Insert(fam, attrs, []byte{0, 0, 0, 1, 24, 10, 0, 0})
	peerRIB.Insert(fam, attrs, []byte{0, 0, 0, 0, 24, 10, 0, 1})
	r.peerMeta[1] = &peerMetadata{Address: addr}
	r.bgpPeers[1] = peerRIB
	sentPrefix := netip.MustParsePrefix("10.0.0.0/24")
	r.ribOut.Set(1, fam, ribOutKey{Prefix: sentPrefix, PathID: 8}, ribOutEntry{AddPath: true})
	r.ribOut.Set(1, fam, ribOutKey{Prefix: sentPrefix, PathID: 9}, ribOutEntry{AddPath: true})

	for _, tc := range []struct {
		scope, prefix   string
		prefixes, paths int
	}{
		{"received", "10.0.", 2, 3},
		{"received", "10.0.0.", 1, 2},
		{"received", "10.0.2.", 0, 0},
		{"advertised", "10.0.", 1, 2},
		{"sent-received", "10.0.", 2, 5},
	} {
		t.Run(tc.scope+"/"+tc.prefix, func(t *testing.T) {
			result := r.showPipeline("*", ribPipe(tc.scope, "limit", "prefix", tc.prefix, "totals"))
			_, _, err := commandAnswer(result)
			require.NoError(t, err)
			var totals ribrows.Totals
			require.NoError(t, json.Unmarshal(mustMarshal(t, result), &totals))
			if tc.paths == 0 {
				require.Empty(t, totals.Totals)
				return
			}
			require.Len(t, totals.Totals, 1)
			assert.Equal(t, family.IPv4Unicast, totals.Totals[0].Family)
			assert.Equal(t, protocolNameBGP, totals.Totals[0].Protocol)
			assert.Equal(t, tc.prefixes, totals.Totals[0].PrefixesTotal)
			assert.Equal(t, tc.paths, totals.Totals[0].RoutesTotal)
		})
	}
}

// VALIDATES: Received and advertised FlowSpec paths share a destination when
// their wire lengths use different encodings.
func TestShowRIBTotalsCountOneFlowSpecRuleAcrossDirections(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIFlowSpec}
	addr := netip.MustParseAddr("192.0.2.1")
	peerRIB := storage.NewPeerRIB(addr.String())
	peerRIB.Insert(fam, testWireOriginIGP, []byte{5, 1, 24, 203, 0, 113})
	r.peerMeta[1] = &peerMetadata{Address: addr}
	r.bgpPeers[1] = peerRIB
	wire := []byte{240, 5, 1, 24, 203, 0, 113}
	sent, ok := ribOutRouteKey(fam, wire, false)
	require.True(t, ok)
	r.ribOut.Set(1, fam, sent, ribOutEntry{NativeNLRI: string(wire)})
	result := r.showPipeline("*", ribPipe("sent-received", "limit", "family", fam.String(), "totals"))
	_, _, err := commandAnswer(result)
	require.NoError(t, err)
	var totals ribrows.Totals
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &totals))
	require.Len(t, totals.Totals, 1)
	assert.Equal(t, fam, totals.Totals[0].Family)
	assert.Equal(t, protocolNameBGP, totals.Totals[0].Protocol)
	assert.Equal(t, 1, totals.Totals[0].PrefixesTotal)
	assert.Equal(t, 2, totals.Totals[0].RoutesTotal)
}

// TestShowPipelineSentScope verifies sent scope returns only outbound.
//
// VALIDATES: show rib bgp | advertised returns only adj-rib-out routes.
// PREVENTS: Inbound routes leaking into sent scope.
func TestShowPipelineSentScope(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}

	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"172.16.0.0/24": {
				Family: family.IPv4Unicast, Prefix: "172.16.0.0/24", NextHop: "10.0.0.1",
			},
		},
	})

	result := r.showPipeline("*", ribPipe("advertised", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	count := parsed["count"]
	assert.Equal(t, float64(1), count, "expected 1 sent route")
}

// TestShowPipelineAdvertisedScope verifies advertised is the user-facing Adj-RIB-Out scope.
//
// VALIDATES: show rib bgp | advertised selects adj-rib-out routes.
// PREVENTS: operators needing the internal "sent" name for advertised routes.
func TestShowPipelineAdvertisedScope(t *testing.T) {
	r := newTestRIBManager(t)

	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(family.IPv4Unicast, concatBytes(testWireOriginIGP, testWireNextHop), []byte{24, 10, 0, 0})
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}

	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"172.16.0.0/24": {Family: family.IPv4Unicast, Prefix: "172.16.0.0/24", NextHop: "10.0.0.1"},
		},
	})

	result := r.showPipeline("*", ribPipe("advertised", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	assert.Equal(t, float64(1), parsed["count"], "expected 1 advertised route")
}

// TestShowPipelineRejectsConflictingDirection verifies received and advertised are exclusive.
//
// VALIDATES: route direction filters reject conflicting combinations.
// PREVENTS: last-one-wins behavior hiding operator mistakes.
func TestShowPipelineRejectsConflictingDirection(t *testing.T) {
	r := newTestRIBManager(t)

	result := r.showPipeline("*", ribPipe("received", "advertised", "count"))
	status, data, err := commandAnswer(result)
	assert.Equal(t, statusError, status)
	assert.Empty(t, data)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple route direction filters")
}

// TestShowPipelinePeerFilter verifies peer pipe filter constrains generation.
//
// VALIDATES: show rib bgp | received | limit peer <selector> filters at source selection.
// PREVENTS: limit peer pipe filter being treated as a generic text pipe.
func TestShowPipelinePeerFilter(t *testing.T) {
	r := newTestRIBManager(t)

	for _, fixture := range []struct {
		owner  uint64
		peer   string
		prefix []byte
	}{{1, "192.0.2.1", []byte{24, 10, 0, 0}}, {2, "192.0.2.2", []byte{24, 10, 0, 1}}} {
		peer, prefix := fixture.peer, fixture.prefix
		peerRIB := storage.NewPeerRIB(peer)
		peerRIB.Insert(family.IPv4Unicast, concatBytes(testWireOriginIGP, testWireNextHop), prefix)
		r.peerMeta[fixture.owner] = &peerMetadata{Address: netip.MustParseAddr(peer)}
		r.bgpPeers[fixture.owner] = peerRIB
	}

	result := r.showPipeline("*", ribPipe("received", "limit", "peer", "192.0.2.2", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	assert.Equal(t, float64(1), parsed["count"], "expected routes from one peer")
}

// TestRIBLimitPeerNarrowsRoutes verifies `| limit peer <sel>` narrows routes in
// both `show rib bgp` and `show rib bgp | best`, refuses unknown limit keys and
// wrong arity, and refuses the retired bare `| peer <sel>` form.
//
// VALIDATES: `limit peer <sel>` replaces `peer <sel>` in RIB pipeline parsing.
// PREVENTS: retired `| peer` staying accepted or unknown `| limit <key>` silently ignored.
func TestRIBLimitPeerNarrowsRoutes(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	attrs := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001)

	for _, fixture := range []struct {
		owner   uint64
		session uint64
		peer    string
		name    string
		prefix  []byte
	}{
		{1, 11, "192.0.2.1", "edge-1", []byte{24, 10, 0, 1}},
		{2, 12, "192.0.2.2", "edge-2", []byte{24, 10, 0, 2}},
	} {
		peerRIB := storage.NewPeerRIB(fixture.peer)
		peerRIB.Insert(family.IPv4Unicast, attrs, fixture.prefix)
		r.peerMeta[fixture.owner] = &peerMetadata{Address: netip.MustParseAddr(fixture.peer)}
		r.bgpPeers[fixture.owner] = peerRIB
		r.handleStructuredState(&rpc.StructuredEvent{
			PeerOwner:          fixture.owner,
			DestinationSession: fixture.session,
			PeerAddress:        fixture.peer,
			PeerName:           fixture.name,
			State:              rpc.SessionStateUp,
			Reason:             rpc.ReasonAttached,
		})
	}
	r.reselectAIGPRoutes()

	gotShow := r.showPipeline("*", ribPipe("received", "limit", "peer", "192.0.2.1", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, gotShow), &parsed))
	assert.Equal(t, float64(1), parsed["count"])

	gotBest := r.bestPipeline("*", ribPipe("limit", "peer", "edge-2", "count"))
	parsed = nil
	require.NoError(t, json.Unmarshal(mustMarshal(t, gotBest), &parsed))
	assert.Equal(t, float64(1), parsed["count"])

	refusals := []struct {
		name string
		ops  []sdk.PipeOperation
		want string
	}{
		{"unknown_key", []sdk.PipeOperation{{Name: filterLimit, Args: []string{"name", "edge-1"}}}, `limit does not accept key "name"`},
		{"missing_value", []sdk.PipeOperation{{Name: filterLimit, Args: []string{"peer"}}}, "limit requires <key> <value>"},
		{"too_many_args", []sdk.PipeOperation{{Name: filterLimit, Args: []string{"peer", "edge-1", "extra"}}}, "limit takes <key> <value>"},
		{"retired_bare_peer", []sdk.PipeOperation{{Name: rowKeyPeer, Args: []string{"192.0.2.1"}}}, "unknown keyword: peer"},
	}

	for _, tc := range refusals {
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

// TestShowPipelineComposed verifies composing multiple filters.
//
// VALIDATES: Multiple filters compose via pipeline (path + community + count).
// PREVENTS: Filters not chaining correctly.
func TestShowPipelineComposed(t *testing.T) {
	r := newTestRIBManager(t)

	med100 := uint32(100)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	setTestRibOutFamilyMap(&r.ribOut, 1, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.0.0.0/24": {
				Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", NextHop: "10.0.0.1",
				ASPath: []uint32{64501, 64502}, Communities: []attribute.Community{attribute.Community(65000<<16 | 100)}, MED: &med100,
			},
			"10.0.1.0/24": {
				Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", NextHop: "10.0.0.1",
				ASPath: []uint32{64501}, Communities: []attribute.Community{attribute.Community(65001<<16 | 200)}, MED: &med100,
			},
			"10.0.2.0/24": {
				Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", NextHop: "10.0.0.1",
				ASPath: []uint32{64503}, Communities: []attribute.Community{attribute.Community(65000<<16 | 100)}, MED: &med100,
			},
		},
	})

	// limit path 64501 limit community 65000:100 count -> should match only first route
	result := r.showPipeline("*", ribPipe("advertised", "limit", "path", "64501", "limit", "community", "65000:100", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	count := parsed["count"]
	assert.Equal(t, float64(1), count, "expected 1 route matching path 64501 AND community 65000:100")
}

// TestHandleCommandRibShow verifies unified show rib bgp via handleCommand.
//
// VALIDATES: "request bgp rib query-routes" is dispatched through handleCommand.
// PREVENTS: show rib bgp not being wired into the command handler.
func TestHandleCommandRibShow(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	status, data, err := r.handleCommand("request bgp rib query-routes", "*", nil)
	assert.Equal(t, statusDone, status)
	assert.NoError(t, err)
	assert.NotEmpty(t, data)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, data), &parsed))
}

// TestHandleCommandRibShowCount verifies show rib bgp with count terminal.
//
// VALIDATES: "request bgp rib query-routes" with count arg returns count without serializing routes.
// PREVENTS: count terminal still building full JSON output.
func TestHandleCommandRibShowCount(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	status, data, err := r.handleCommand("request bgp rib query-routes", "*", nil, ribPipe("count")...)
	assert.Equal(t, statusDone, status)
	assert.NoError(t, err)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, data), &parsed))
	count, ok := parsed["count"]
	require.True(t, ok, "expected count key")
	assert.Equal(t, float64(1), count)
}

// TestHandleCommandOldCommandsError verifies old commands return errors.
//
// VALIDATES: Old commands (bgp rib show in, bgp rib show out) return errors;
// `show rib best` runs as `| best` through the dispatcher, `show rib bgp best`
// is refused there with `show rib bgp | best` as its fix, and an argument word
// handed straight to the plugin is refused naming `show rib bgp`; truly unknown
// commands return Go errors.
// PREVENTS: Old commands silently working after migration, or a word on the
// command path answering an unselected route list.
func TestHandleCommandOldCommandsError(t *testing.T) {
	r := newTestRIBManager(t)

	// Pipeline-parsed old keywords: routed through "request bgp rib query-routes" with args,
	// parsePipelineOperations returns an "unknown keyword" refusal.
	for _, keyword := range []string{"in", "out"} {
		status, data, err := r.handleCommand("request bgp rib query-routes", "*", nil, ribPipe(keyword)...)
		require.Error(t, err, "pipeline error for %q", keyword)
		assert.Equal(t, statusError, status, "pipeline error status for %q", keyword)
		assert.Empty(t, data)
		assert.Contains(t, err.Error(), "unknown keyword: "+keyword)
	}

	// The operator's `show rib best` runs as its view: the dispatcher's line
	// reader rewrites the lone view word into `| best` (AC-9). After the one
	// word that selects BGP a second word is never run: it is refused with the
	// pipe form as the fix. So the word never reaches this plugin.
	assert.Equal(t, "show rib | best", dispatcherCanonical(t, "show rib best"))
	assert.Equal(t, "show rib bgp | best", dispatcherRefusal(t, "show rib bgp best").Fix())

	// A caller that skipped the line reader and hands the word as an argument
	// is still refused, never answered with an unselected route list. The
	// refusal names the line an operator types, never the hidden command.
	status, data, err := r.handleCommand(cmdShowRIB, "*", []string{"best"})
	require.Error(t, err, "an argument word on the route read must be refused")
	assert.Equal(t, statusError, status)
	assert.Empty(t, data)
	assert.Contains(t, err.Error(), "show rib bgp takes its selection after a pipe, and was given the argument best")
	assert.NotContains(t, err.Error(), cmdShowRIB, "the hidden command is no line to type")

	// Truly unknown or retired commands: fall through to default case in handleCommand.
	for _, cmd := range []string{"bgp rib adjacent inbound show", "bgp rib adjacent outbound show", "show bgp rib best"} {
		_, _, err := r.handleCommand(cmd, "*", nil)
		assert.Error(t, err, "expected error for old command %q", cmd)
	}
}

// --- Phase 4a: Match filter cross-field ---

// TestFilterMatchCrossField verifies match filter checks AS-path and community values.
//
// VALIDATES: match filter searches across origin, AS-path, standard, large and
// extended communities, MED, local-pref fields.
// PREVENTS: match filter only checking prefix/peer/family/next-hop.
func TestFilterMatchCrossField(t *testing.T) {
	med100 := uint32(100)
	localPref200 := uint32(200)

	tests := []struct {
		name    string
		pattern string
		items   []RouteItem
		want    int
	}{
		{
			name:    "match AS path value",
			pattern: "64501",
			items: []RouteItem{
				{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501, 64502}}},
				{Peer: "p2", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
			},
			want: 1,
		},
		{
			name:    "match community value",
			pattern: "65000:100",
			items: []RouteItem{
				{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{Communities: []attribute.Community{attribute.Community(65000<<16 | 100)}}},
				{Peer: "p2", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{Communities: []attribute.Community{attribute.Community(65001<<16 | 200)}}},
			},
			want: 1,
		},
		{
			name:    "match large community value",
			pattern: "65000:3:4",
			items: []RouteItem{
				{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{LargeCommunities: []attribute.LargeCommunity{{GlobalAdmin: 65000, LocalData1: 3, LocalData2: 4}}}},
				{Peer: "p2", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{LargeCommunities: []attribute.LargeCommunity{{GlobalAdmin: 65000, LocalData1: 3, LocalData2: 5}}}},
			},
			want: 1,
		},
		{
			name:    "match extended community hex",
			pattern: "0002fde8",
			items: []RouteItem{
				{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ExtendedCommunities: []attribute.ExtendedCommunity{{0x00, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01}}}},
				{Peer: "p2", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ExtendedCommunities: []attribute.ExtendedCommunity{{0x00, 0x03, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x01}}}},
			},
			want: 1,
		},
		{
			name:    "match origin value",
			pattern: "igp",
			items: []RouteItem{
				{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{Origin: new(OriginIGP)}},
				{Peer: "p2", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{Origin: new(OriginEGP)}},
			},
			want: 1,
		},
		{
			name:    "match MED value",
			pattern: "100",
			items: []RouteItem{
				{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{MED: &med100}},
				{Peer: "p2", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{}},
			},
			want: 1,
		},
		{
			name:    "match local-pref value",
			pattern: "200",
			items: []RouteItem{
				{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{LocalPreference: &localPref200}},
				{Peer: "p2", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{}},
			},
			want: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &sliceSource{items: tt.items}
			f := newMatchFilter(src, tt.pattern, showRowJSON)

			var results []RouteItem
			for {
				item, ok := f.Next()
				if !ok {
					break
				}
				results = append(results, item)
			}

			assert.Len(t, results, tt.want, "expected %d results for pattern %q", tt.want, tt.pattern)
		})
	}
}

// TestMatchPoolCommunities verifies the received-side match reads the large and
// extended communities a stored route holds.
//
// The match stage searches the row a received route answers
// (command.RowHoldsText over showRowJSON), so the route's large and extended
// communities are found because the row shows them: largeCommunityByteList
// and extCommunityByteList write the pool bytes into it.
//
// VALIDATES: a stored received route is kept by `match` on its large and its
// extended community, in the text the route row shows, and not on a
// neighboring value; the two byte lists write each whole value of the pool
// bytes and leave a trailing partial value out.
// PREVENTS: `show rib bgp | received | match <a:b:c>` counting zero for a route
// that carries the large community, as before the row showed it.
func TestMatchPoolCommunities(t *testing.T) {
	r := newTestRIBManager(t)
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(family.IPv4Unicast,
		concatBytes(testWireOriginIGP, testWireNextHop, testWireLargeCommunity, testWireExtCommunity),
		[]byte{24, 10, 0, 0})
	t.Cleanup(peerRIB.Release)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	matched := func(pattern string) float64 {
		t.Helper()
		var parsed map[string]any
		answer := r.showPipeline("*", ribPipe("received", "match", pattern, "count"))
		require.NoError(t, json.Unmarshal(mustMarshal(t, answer), &parsed))
		count, isNumber := parsed["count"].(float64)
		require.True(t, isNumber, "the count answer carries a number: %v", parsed)
		return count
	}
	assert.Equal(t, float64(1), matched("65010:7:8"), "the stored large community")
	assert.Equal(t, float64(0), matched("65010:7:9"), "a neighboring large community")
	assert.Equal(t, float64(1), matched("0002fdf300000009"), "the stored extended community")
	assert.Equal(t, float64(0), matched("0003fdf3"), "a neighboring extended community")

	large := []byte{
		0x00, 0x00, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x03, 0x00, 0x00, 0x00, 0x04, // 65000:3:4
		0x00, 0x00, 0xfd, 0xe9, 0x00, 0x00, 0x00, 0x01, // trailing partial value
	}
	largeText := string(mustMarshal(t, largeCommunityByteList(large)))
	assert.JSONEq(t, `["65000:3:4"]`, largeText)
	assert.Contains(t, largeText, "65000:3:4")
	assert.NotContains(t, largeText, "65000:3:5")
	assert.NotContains(t, largeText, "65001:", "a partial trailing value is not a community")

	extended := []byte{0x00, 0x02, 0xfd, 0xe8, 0x00, 0x00, 0x00, 0x01, 0x00, 0x02}
	extendedText := string(mustMarshal(t, extCommunityByteList(extended)))
	assert.JSONEq(t, `["0002fde800000001"]`, extendedText)
	assert.Contains(t, extendedText, "0002fde800000001")
	assert.NotContains(t, extendedText, "0003fde8")
	assert.NotContains(t, extendedText, "00010002", "a value spanning into the partial tail is not read")
}

// TestParsePipelineInvalidASN verifies invalid ASN in path filter is rejected at parse time.
//
// VALIDATES: path filter with non-numeric ASN returns error from parsePipelineOperations.
// PREVENTS: invalid ASN silently passing through to matchASPath where it returns false.
func TestParsePipelineInvalidASN(t *testing.T) {
	_, _, _, _, errMsg := parsePipelineOperations(ribPipe("limit", "path", "abc"))
	assert.NotEmpty(t, errMsg, "expected error for invalid ASN")
	assert.Contains(t, errMsg, `internal fault: the RIB was handed | limit path "abc"`, "the rib-path-pattern kind judges the grammar; the RIB only converts")

	// Also verify via bestPipelineArgs
	_, _, errMsg = parseBestPipelineOperations(ribPipe("limit", "path", "abc"))
	assert.NotEmpty(t, errMsg, "expected error for invalid ASN in best pipeline")
	assert.Contains(t, errMsg, `internal fault: the RIB was handed | limit path "abc"`, "the rib-path-pattern kind judges the grammar; the RIB only converts")
}

// TestFilterMatchCrossFieldInEntry verifies match filter checks InEntry pool attributes.
//
// VALIDATES: match filter searches InEntry attributes (origin, AS-path, communities, MED, local-pref).
// PREVENTS: match filter only working for OutRoute but not InEntry.
func TestFilterMatchCrossFieldInEntry(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity, testWireMED100, testWireLocalPref100)
	nlriBytes := []byte{24, 10, 0, 0}

	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Match on AS-path value "65001"
	result := r.showPipeline("*", ribPipe("received", "match", "65001", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	assert.Equal(t, float64(1), parsed["count"], "expected match on AS-path 65001")

	// Match on community "65000:100"
	result = r.showPipeline("*", ribPipe("received", "match", "65000:100", "count"))
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	assert.Equal(t, float64(1), parsed["count"], "expected match on community 65000:100")

	// Match on origin "igp"
	result = r.showPipeline("*", ribPipe("received", "match", "igp", "count"))
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	assert.Equal(t, float64(1), parsed["count"], "expected match on origin igp")
}

// --- Phase 4b: Terminal ordering validation ---

// TestParsePipelineTerminalBeforeFilter verifies a filter handed after a
// terminal is refused as an internal fault. The dispatcher's partition hands
// the RIB nothing typed after a terminal, a view that replaces the routes
// (TestRIBViewEndsTheCommandData in bgp/plugins/cmd/rib), so only a fault
// between the two hands it one.
//
// VALIDATES: AC-10 — terminal before filter is invalid.
// PREVENTS: Silently ignoring filters placed after a terminal stage.
func TestParsePipelineTerminalBeforeFilter(t *testing.T) {
	_, _, _, _, errMsg := parsePipelineOperations(ribPipe("count", "limit", "path", "64501"))
	assert.Contains(t, errMsg, "internal fault: the RIB was handed | limit after the terminal | count")
}

// TestParsePipelineTwoTerminals verifies a second terminal is refused as an
// internal fault, the dispatcher handing the RIB nothing after the first.
//
// VALIDATES: AC-10 — multiple terminals not allowed.
// PREVENTS: Ambiguous pipeline with two terminal stages.
func TestParsePipelineTwoTerminals(t *testing.T) {
	_, _, _, _, errMsg := parsePipelineOperations(ribPipe("count", "histogram"))
	assert.Contains(t, errMsg, "internal fault: the RIB was handed | histogram after the terminal | count")
}

// --- Phase 4c: Zero-count and explicit scope ---

// TestTerminalCountZero verifies count terminal returns 0 when no routes match.
//
// VALIDATES: count terminal returns {"count":0} format for empty result.
// PREVENTS: count terminal returning empty string or omitting count key on zero.
func TestTerminalCountZero(t *testing.T) {
	src := &sliceSource{items: nil} // no items
	ct := newCountTerminal(src)

	_, ok := ct.Next()
	assert.False(t, ok, "count terminal should produce no items")

	meta := ct.Meta()
	assert.Equal(t, 0, meta.Count)
}

// TestShowPipelineCountZeroWithFilter verifies count=0 when filter excludes all routes.
//
// VALIDATES: Pipeline with filter that matches nothing returns {"count":0}.
// PREVENTS: Empty filter result producing invalid JSON or missing count key.
func TestShowPipelineCountZeroWithFilter(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Path filter for ASN 99999 — no routes have this ASN
	result := r.showPipeline("*", ribPipe("received", "limit", "path", "99999", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	count, ok := parsed["count"]
	require.True(t, ok, "expected count key in result")
	assert.Equal(t, float64(0), count, "expected count=0 for non-matching filter")
}

// TestShowPipelineExplicitSentReceived verifies explicit sent-received scope returns both directions.
//
// VALIDATES: "sent-received" keyword produces same result as default (no scope).
// PREVENTS: sent-received keyword being rejected as unknown.
func TestShowPipelineExplicitSentReceived(t *testing.T) {
	r := newTestRIBManager(t)

	// Add inbound route
	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Add outbound route
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"172.16.0.0/24": {
				Family: family.IPv4Unicast, Prefix: "172.16.0.0/24", NextHop: "10.0.0.1",
			},
		},
	})

	// Explicit sent-received scope
	result := r.showPipeline("*", ribPipe("sent-received", "count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))
	count, ok := parsed["count"]
	require.True(t, ok, "expected count key")
	assert.Equal(t, float64(2), count, "expected 2 routes (1 in + 1 out) with explicit sent-received")
}

// --- Phase 5: Best-path pipeline ---

// TestBestPipeline_WithFilter verifies best-path pipeline with community filter.
//
// VALIDATES: bestPipeline applies filter stages to best-path results.
// PREVENTS: Filters being ignored on best-path output.
func TestBestPipeline_WithFilter(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))

	// Two peers with routes to same prefix, different communities
	fam := family.IPv4Unicast
	nlri1 := []byte{24, 10, 0, 0}   // 10.0.0.0/24
	nlri2 := []byte{24, 172, 16, 0} // 172.16.0.0/24

	// Peer 1: 10.0.0.0/24 with community 65000:100
	attr1 := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity)
	peerRIB1 := storage.NewPeerRIB("192.0.2.1")
	peerRIB1.Insert(fam, attr1, nlri1)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB1

	// Peer 2: 172.16.0.0/24 with no community (just origin + nexthop)
	attr2 := concatBytes(testWireOriginIGP, testWireNextHop)
	peerRIB2 := storage.NewPeerRIB("192.0.2.2")
	peerRIB2.Insert(fam, attr2, nlri2)
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	r.bgpPeers[2] = peerRIB2
	r.reselectAIGPRoutes()

	// Best pipeline with community filter: should only return the route with 65000:100
	result := r.bestPipeline("*", ribPipe("limit", "community", "65000:100"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))

	bestPath, ok := parsed["routes"].([]any)
	require.True(t, ok, "expected a routes array")
	require.Len(t, bestPath, 1, "expected 1 best-path result matching community 65000:100")

	entry, ok := bestPath[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "10.0.0.0/24", entry["prefix"])
}

// TestBestPipeline_CountTerminal verifies count terminal on best-path results.
//
// VALIDATES: bestPipeline with count terminal returns count of best-path entries.
// PREVENTS: Count terminal not working with best-path source.
func TestBestPipeline_CountTerminal(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))

	fam := family.IPv4Unicast
	nlri1 := []byte{24, 10, 0, 0}   // 10.0.0.0/24
	nlri2 := []byte{24, 172, 16, 0} // 172.16.0.0/24

	// Single peer with two prefixes
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlri1)
	peerRIB.Insert(fam, attrBytes, nlri2)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB
	r.reselectAIGPRoutes()

	result := r.bestPipeline("*", ribPipe("count"))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))

	count, ok := parsed["count"]
	require.True(t, ok, "expected count key")
	assert.Equal(t, float64(2), count, "expected 2 best-path entries")
}

// TestBestPipeline_Empty verifies best-path pipeline with empty RIB returns empty array.
//
// VALIDATES: bestPipeline with no routes returns {"routes":[]} not {"routes":null}.
// PREVENTS: nil slice marshaling to JSON null instead of empty array.
func TestBestPipeline_Empty(t *testing.T) {
	r := newTestRIBManager(t)

	// No routes in ribInPool — best pipeline should return empty array
	result := r.bestPipeline("*", nil)
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))

	routes, ok := parsed["routes"]
	require.True(t, ok, "expected routes key")
	// Must be empty array, not null
	arr, ok := routes.([]any)
	require.True(t, ok, "routes must be an array, not null; got %T", routes)
	assert.Empty(t, arr, "expected empty routes array")
}

// --- Helpers ---

// sliceSource is a test helper that yields items from a slice.
type sliceSource struct {
	items []RouteItem
	idx   int
	meta  PipelineMeta
}

func (s *sliceSource) Next() (RouteItem, bool) {
	if s.idx >= len(s.items) {
		return RouteItem{}, false
	}
	item := s.items[s.idx]
	s.idx++
	return item, true
}

func (s *sliceSource) Meta() PipelineMeta {
	return s.meta
}

func TestShowRibFirstPipeline(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.3.0/24", OutRoute: &Route{ASPath: []uint32{64504}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.4.0/24", OutRoute: &Route{ASPath: []uint32{64505}}},
	}

	src := &sliceSource{items: items}
	f := newFirstFilter(src, "3")

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	require.Len(t, results, 3)
	assert.Equal(t, "10.0.0.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.2.0/24", results[2].Prefix)
}

func TestShowRibLastPipeline(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.3.0/24", OutRoute: &Route{ASPath: []uint32{64504}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.4.0/24", OutRoute: &Route{ASPath: []uint32{64505}}},
	}

	src := &sliceSource{items: items}
	f := newLastFilter(src, "2")

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	require.Len(t, results, 2)
	assert.Equal(t, "10.0.3.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.4.0/24", results[1].Prefix)
}

// VALIDATES: A path buffered by last keeps its attributes after the source
// advances to another peer and the first peer withdraws the path.
func TestShowRIBLastKeepsAttributesUntilRendered(t *testing.T) {
	r := newTestRIBManager(t)
	fam := family.IPv4Unicast
	first := storage.NewPeerRIB("192.0.2.1")
	second := storage.NewPeerRIB("192.0.2.2")
	firstNLRI := []byte{24, 203, 0, 113}
	// No other route has this AS path, so only the store and the ring can hold it.
	asn := 65000 + seededASNs.Add(1) - 1
	first.Insert(fam, concatBytes(testWireOriginIGP, wireASPath(asn), testWireNextHop), firstNLRI)
	second.Insert(fam, testWireOriginIGP, []byte{24, 198, 51, 100})
	r.bgpPeers[1], r.bgpPeers[2] = first, second
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}

	source, release := r.newShowSource("*", scopeReceived, wholeTableRead{})
	defer release()
	var inspection inspectionRun
	defer inspection.release()
	current := inspection.apply(pipelineStage{kind: filterLast, arg: "2"}, source)
	item, more := current.Next()
	require.True(t, more)
	require.Equal(t, "203.0.113.0/24", item.Prefix)
	require.True(t, first.Remove(fam, firstNLRI))
	require.True(t, item.HasInEntry)
	requireStillHeld(t, &item.InEntry, "the ring")
	row := showRow(&item)
	attrs, ok := row[rowKeyAttributes].(map[string]any)
	require.True(t, ok, "route row must nest path attributes under attributes")
	require.Contains(t, attrs, "origin")
	require.Equal(t, "10.0.0.1", row["next-hop"])
}

// TestShowRibLastHugeN verifies that a huge N does not preallocate: the lazy
// ring buffer is bounded by the actual item count. If `last` preallocated N
// RouteItems (~110 TB here) this test would OOM. With N >> items, every item
// passes through in order.
func TestShowRibLastHugeN(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
	}

	src := &sliceSource{items: items}
	f := newLastFilter(src, "1099511627776") // 2^40

	var results []RouteItem
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}

	require.Len(t, results, 3)
	assert.Equal(t, "10.0.0.0/24", results[0].Prefix)
	assert.Equal(t, "10.0.2.0/24", results[2].Prefix)
}

// TestShowRibLastRingWraps verifies oldest-first ordering after the ring buffer
// wraps multiple times: last 3 over 7 items keeps the final 3 in order.
func TestShowRibLastRingWraps(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64500}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.3.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.4.0/24", OutRoute: &Route{ASPath: []uint32{64504}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.5.0/24", OutRoute: &Route{ASPath: []uint32{64505}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.6.0/24", OutRoute: &Route{ASPath: []uint32{64506}}},
	}

	src := &sliceSource{items: items}
	f := newLastFilter(src, "3")

	var got []string
	for {
		item, ok := f.Next()
		if !ok {
			break
		}
		got = append(got, item.Prefix)
	}

	assert.Equal(t, []string{"10.0.4.0/24", "10.0.5.0/24", "10.0.6.0/24"}, got)
}

// TestParsePipelineArgsRejectsBadFirstLast verifies first/last reject
// non-positive / non-numeric counts server-side. This is the folded-command
// path that bypasses the client-side ValidatePipes numeric check, so without
// server-side validation a crafted `last 99999999999` would reach the filter.
func TestParsePipelineArgsRejectsBadFirstLast(t *testing.T) {
	for _, arg := range []string{"0", "-1", "abc", ""} {
		_, _, _, _, errMsg := parsePipelineOperations(ribPipe("last", arg))
		assert.NotEmpty(t, errMsg, "last %q should be rejected", arg)
		_, _, _, _, errMsg = parsePipelineOperations(ribPipe("first", arg))
		assert.NotEmpty(t, errMsg, "first %q should be rejected", arg)
	}
	if _, _, _, _, errMsg := parsePipelineOperations(ribPipe("last", "5")); errMsg != "" {
		t.Errorf("last 5 should be accepted, got %q", errMsg)
	}
}

func TestShowRibFirstThenCount(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.3.0/24", OutRoute: &Route{ASPath: []uint32{64504}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.4.0/24", OutRoute: &Route{ASPath: []uint32{64505}}},
	}

	src := &sliceSource{items: items}
	first := newFirstFilter(src, "3")
	count := newCountTerminal(first)

	meta := count.Meta()
	assert.Equal(t, 3, meta.Count)
}

func TestApplyFirstPositionMatters(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
		{Peer: "p1", Family: family.IPv6Unicast, Prefix: "2001:db8::/32", OutRoute: &Route{ASPath: []uint32{64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
		{Peer: "p1", Family: family.IPv6Unicast, Prefix: "2001:db8::1/128", OutRoute: &Route{ASPath: []uint32{64504}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64505}}},
	}

	// | first 3 | family ipv4-unicast: from first 3 items, keep only ipv4
	src1 := &sliceSource{items: items}
	first := newFirstFilter(src1, "3")
	fam := newFamilyFilter(first, family.IPv4Unicast)

	var results []RouteItem
	for {
		item, ok := fam.Next()
		if !ok {
			break
		}
		results = append(results, item)
	}
	// First 3 items: ipv4, ipv6, ipv4. Keeping ipv4 only = 2.
	require.Len(t, results, 2)
}

func TestPipeMetadataServerSide(t *testing.T) {
	items := []RouteItem{
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", OutRoute: &Route{ASPath: []uint32{64501}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", OutRoute: &Route{ASPath: []uint32{64502}}},
		{Peer: "p1", Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", OutRoute: &Route{ASPath: []uint32{64503}}},
	}

	src := &sliceSource{items: items}
	first := newFirstFilter(src, "2")
	count := newCountTerminal(first)
	meta := count.Meta()

	assert.Equal(t, 2, meta.Count, "first 2 then count should yield 2")

	countJSON, _ := json.Marshal(map[string]any{"count": meta.Count})
	result := string(countJSON)
	assert.Contains(t, result, `"count":2`)
}

// --- Spec: bounded show rib bgp dump ---

// TestShowOutboundSourceLazy verifies that the outbound source does not
// materialize the entire table at construction. After newOutboundSource,
// no items have been buffered; they load lazily per peer on Next().
//
// VALIDATES: AC-1 lazy Adj-RIB-Out source.
// PREVENTS: Regression to eager full-table materialization.
func TestShowOutboundSourceLazy(t *testing.T) {
	r := newTestRIBManager(t)

	for i, fixture := range []struct {
		owner uint64
		peer  string
	}{{1, "192.0.2.1"}, {2, "192.0.2.2"}, {3, "192.0.2.3"}} {
		peer := fixture.peer
		prefix := "10.0." + strconv.Itoa(i) + ".0/24"
		r.peerMeta[fixture.owner] = &peerMetadata{Address: netip.MustParseAddr(peer)}
		setTestRibOutFamilyMap(&r.ribOut, fixture.owner, map[family.Family]map[string]*Route{
			family.IPv4Unicast: {
				prefix: {Family: family.IPv4Unicast, Prefix: prefix, NextHop: "10.0.0.1"},
			},
		})
	}

	src := newOutboundSource(r, "*")

	// After construction, no items should be buffered yet
	assert.Empty(t, src.items, "lazy source must not pre-materialize items at construction")
	assert.Equal(t, 3, len(src.peers), "should have snapshotted 3 peers")

	// Drain and verify all items arrive
	var count int
	for {
		_, ok := src.Next()
		if !ok {
			break
		}
		count++
	}
	assert.Equal(t, 3, count, "lazy source should yield all 3 routes")
}

// TestShowJSONContractIsFlatRows pins the shape `show rib bgp` answers with:
// ONE envelope, one row per route, each row carrying `peer` and `direction` as
// FIELDS, with kebab-case attribute keys.
//
// The shape CHANGED here, deliberately. It was a top-level `adj-rib-in` and
// `adj-rib-out` pair of maps keyed by peer, and this test asserted that was
// unchanged. Owner ruling, 2026-08-23: flat rows, taken knowing the payload
// changes, because `show rib bgp | limit peer 10.0.0.1 | received | summary`
// cannot be expressed against two levels of envelope. A row operator has
// nothing to act on until whose-and-which-way are fields.
//
// VALIDATES: spec-record-answers-3-zero-alloc AC-4, and AC-8 no longer holding
// for this command by that ruling.
// PREVENTS: the two-level envelope coming back, which would silently take the
// row operators away again.
func TestShowJSONContractIsFlatRows(t *testing.T) {
	r := newTestRIBManager(t)

	// Inbound route with full attributes
	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity, testWireMED100, testWireLocalPref100)
	nlriBytes := []byte{24, 10, 0, 0}
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Outbound route
	med := uint32(100)
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"172.16.0.0/24": {Family: family.IPv4Unicast, Prefix: "172.16.0.0/24", NextHop: "10.0.0.1", MED: &med},
		},
	})

	result := r.showPipeline("*", ribPipe(scopeSentReceived))
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed))

	// One envelope, one row per route. Each row says whose it is and which way
	// it went, as FIELDS under its attributes (C-2 of spec-show-rib-5-bgp-rib),
	// which is what a row operator can select on.
	rows, ok := parsed["routes"].([]any)
	require.True(t, ok, "expected a routes list, got %v", parsed)
	require.Len(t, rows, 2, "one received route and one sent route")

	byDirection := make(map[string]map[string]any, 2)
	for _, raw := range rows {
		row, isRow := raw.(map[string]any)
		require.True(t, isRow, "every element is a route row")
		rowAttrs, isRecord := row[rowKeyAttributes].(map[string]any)
		require.True(t, isRecord, "every row carries its attributes: %v", row)
		direction, hasDirection := rowAttrs["direction"].(string)
		require.True(t, hasDirection, "every row names its direction: %v", row)
		require.Contains(t, rowAttrs, "peer", "every row names its peer: %v", row)
		assert.Equal(t, "10.0.0.1", row["next-hop"], "every row carries its core next-hop: %v", row)
		byDirection[direction] = row
	}

	route := byDirection[rpc.DirectionReceived.String()]
	require.NotNil(t, route, "no received row among %v", rows)
	assert.Equal(t, "10.0.0.0/24", route["prefix"])
	attrs, ok := route[rowKeyAttributes].(map[string]any)
	require.True(t, ok, "received route must nest path attributes under attributes")
	assert.Equal(t, "192.0.2.1", attrs["peer"])
	assert.Contains(t, attrs, "origin")
	assert.Contains(t, attrs, "as-path")
	assert.Contains(t, attrs, "community")
	assert.Contains(t, attrs, "med")
	assert.Contains(t, attrs, "local-preference")

	outRoute := byDirection[rpc.DirectionSent.String()]
	require.NotNil(t, outRoute, "no sent row among %v", rows)
	assert.Equal(t, "192.0.2.2", attrVal(outRoute, "peer"))
	assert.Equal(t, "172.16.0.0/24", outRoute["prefix"])

	// The two halves are no longer separated by an envelope key, so nothing
	// should be building one.
	assert.NotContains(t, parsed, "adj-rib-in")
	assert.NotContains(t, parsed, "adj-rib-out")
}

// TestShowPipesUnchanged verifies every pipe operator produces correct
// results after the lazy source and lock-scope changes.
//
// VALIDATES: AC-3 all existing pipes unchanged.
// PREVENTS: Filter or terminal regressions from source restructuring.
func TestShowPipesUnchanged(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity, testWireMED100, testWireLocalPref100)
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, []byte{24, 10, 0, 0})   // 10.0.0.0/24
	peerRIB.Insert(fam, attrBytes, []byte{24, 172, 16, 0}) // 172.16.0.0/24
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	tests := []struct {
		name      string
		args      []string
		checkJSON func(t *testing.T, parsed map[string]any)
	}{
		{
			name: "count",
			args: []string{"received", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(2), parsed["count"])
			},
		},
		{
			name: "prefix filter + count",
			args: []string{"received", "limit", "prefix", "10.0", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(1), parsed["count"])
			},
		},
		{
			name: "path filter + count",
			args: []string{"received", "limit", "path", "65001", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(2), parsed["count"])
			},
		},
		{
			name: "family filter + count",
			args: []string{"received", "limit", "family", "ipv4/unicast", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(2), parsed["count"])
			},
		},
		{
			name: "community filter + count",
			args: []string{"received", "limit", "community", "65000:100", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(2), parsed["count"])
			},
		},
		{
			name: "match filter + count",
			args: []string{"received", "match", "10.0.0.0/24", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(1), parsed["count"])
			},
		},
		{
			name: "histogram",
			args: []string{"received", "histogram"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				raw, err := json.Marshal(parsed)
				require.NoError(t, err)
				var hist ribrows.Histogram
				require.NoError(t, json.Unmarshal(raw, &hist))
				require.NotEmpty(t, hist.Histogram)
				total := 0
				for _, row := range hist.Histogram {
					total += row.Prefixes
				}
				assert.Equal(t, 2, total)
			},
		},
		{
			name:      "graph",
			args:      []string{"received", "graph"},
			checkJSON: nil, // graph returns text, not JSON map
		},
		{
			name: "first 1 + count",
			args: []string{"received", "first", "1", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(1), parsed["count"])
			},
		},
		{
			name: "last 1 + count",
			args: []string{"received", "last", "1", "count"},
			checkJSON: func(t *testing.T, parsed map[string]any) {
				assert.Equal(t, float64(1), parsed["count"])
			},
		},
		{
			name: "json (default terminal)",
			args: nil,
			checkJSON: func(t *testing.T, parsed map[string]any) {
				// Flat rows: the answer is one envelope of routes, each row
				// naming its peer and direction, not an `adj-rib-in` map.
				rows, ok := parsed["routes"].([]any)
				require.True(t, ok, "expected a routes list, got %v", parsed)
				require.NotEmpty(t, rows)
				for _, raw := range rows {
					row, isRow := raw.(map[string]any)
					require.True(t, isRow)
					assert.Contains(t, row[rowKeyAttributes], "peer")
					assert.Contains(t, row[rowKeyAttributes], "direction")
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := r.showPipeline("*", ribPipe(tt.args...))
			require.NotEmpty(t, result)

			if tt.checkJSON != nil {
				var parsed map[string]any
				require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed), "result: %s", result)
				tt.checkJSON(t, parsed)
			}
		})
	}
}

// BenchmarkShowLargeTable measures per-route allocations for a multi-peer table.
//
// VALIDATES: AC-1/AC-2 lazy source and formatting allocation baseline.
func BenchmarkShowLargeTable(b *testing.B) {
	registerBuiltinCommands()

	newRIB := func() *RIBManager {
		r := &RIBManager{
			bgpPeers:  make(map[uint64]*storage.PeerRIB),
			ribInPool: make(map[redistevents.ProtocolID]map[string]*storage.PeerRIB),
			peerUp:    make(map[uint64]bool),
			peerMeta:  make(map[uint64]*peerMetadata),

			sourceApplied: make(map[uint64]sourceApplied),
		}
		r.maximumPaths.Store(1)
		return r
	}

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity, testWireMED100, testWireLocalPref100)

	b.Run("inbound", func(b *testing.B) {
		r := newRIB()
		for p, owner := range []uint64{1, 2, 3, 4, 5} {
			peer := netip.MustParseAddr("192.0.2." + strconv.Itoa(p+1))
			peerRIB := storage.NewPeerRIB(peer.String())
			for i := range 200 {
				nlri := []byte{24, byte(10 + p), byte(i), 0}
				peerRIB.Insert(fam, attrBytes, nlri)
			}
			r.peerMeta[owner] = &peerMetadata{Address: peer}
			r.bgpPeers[owner] = peerRIB
		}
		b.ResetTimer()
		b.ReportAllocs()
		for b.Loop() {
			_ = r.showPipeline("*", ribPipe("received", "count"))
		}
	})

	b.Run("outbound", func(b *testing.B) {
		r := newRIB()
		med := uint32(100)
		origin := attribute.OriginIGP
		for p, owner := range []uint64{1, 2, 3, 4, 5} {
			peer := netip.MustParseAddr("192.0.2." + strconv.Itoa(p+1))
			routes := make(map[string]*Route, 200)
			for i := range 200 {
				prefix := "10." + strconv.Itoa(p) + "." + strconv.Itoa(i) + ".0/24"
				routes[prefix] = &Route{
					Family:  fam,
					Prefix:  prefix,
					NextHop: "10.0.0.1",
					Origin:  &origin,
					ASPath:  []uint32{65001},
					MED:     &med,
					Communities: []attribute.Community{
						attribute.Community(65000<<16 | 100),
					},
				}
			}
			r.peerMeta[owner] = &peerMetadata{Address: peer}
			setTestRibOutFamilyMap(&r.ribOut, owner, map[family.Family]map[string]*Route{
				fam: routes,
			})
		}
		b.ResetTimer()
		b.ReportAllocs()
		for b.Loop() {
			_ = r.showPipeline("*", ribPipe("advertised", "count"))
		}
	})
}

// TestShowPipelineConcurrentChurn exercises the I2 fix: show/best pipelines that
// dereference pool handles (via match/community filters and best-path lookups)
// must be mutually exclusive with the writers that release those handles. The
// readers hold peerMu.RLock for the whole drain; the writer churns routes under
// peerMu.Lock, releasing and storing attribute lists. Run under -race -- before
// the fix (deref outside peerMu) a concurrent withdraw could free a handle the
// reader was still dereferencing.
func TestShowPipelineConcurrentChurn(t *testing.T) {
	r := newTestRIBManager(t)
	r.maximumPaths.Store(1)
	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001, testWireCommunity, testWireMED100, testWireLocalPref100)

	const peerCount = 3
	const routeCount = 40
	owners := [...]uint64{1, 2, 3}
	for p, owner := range owners {
		peer := netip.MustParseAddr("192.0.2." + strconv.Itoa(p+1))
		peerRIB := storage.NewPeerRIB(peer.String())
		for i := range routeCount {
			peerRIB.Insert(fam, attrBytes, []byte{24, byte(10 + p), byte(i), 0})
		}
		r.peerMeta[owner] = &peerMetadata{Address: peer}
		r.bgpPeers[owner] = peerRIB
	}
	r.reselectAIGPRoutes()

	stop := make(chan struct{})
	var wg sync.WaitGroup

	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				_ = r.showPipeline("*", ribPipe("received", "match", "65001", "count"))
				_ = r.showPipeline("*", ribPipe("received", "limit", "community", "65000:100", "count"))
				_ = r.bestPipeline("*", ribPipe("count"))
			}
		})
	}

	wg.Go(func() {
		for iter := range 1000 {
			p := iter % peerCount
			owner := owners[p]
			nlri := []byte{24, byte(10 + p), byte(iter % routeCount), 0}
			r.peerMu.Lock()
			if peerRIB := r.bgpPeers[owner]; peerRIB != nil {
				peerRIB.Remove(fam, nlri)            // releases its attributes
				peerRIB.Insert(fam, attrBytes, nlri) // re-interns
			}
			r.peerMu.Unlock()
		}
		close(stop)
	})

	wg.Wait()
}

// TestShowRowsAreDeterministic pins the row ORDER of `show rib bgp`.
//
// It is not cosmetic and it is not free. The sources walk `r.bgpPeers`, which
// is a map, so rows arrive in Go's map order and that differs between runs. The
// two-level envelope this replaced hid it: it keyed an object by peer, and
// encoding/json sorts object keys, so the answer came out sorted without
// anybody arranging it. A flat list has no such accident.
//
// VALIDATES: an answer a test can assert and a reader can diff.
// PREVENTS: `show rib bgp` reordering itself between identical runs, which
// would make every downstream assertion flaky for a reason nothing names.
func TestShowRowsAreDeterministic(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001)
	// Inserted in an order that is not the sorted one, from several peers, so a
	// walk that simply preserved arrival order would fail this.
	for _, fixture := range []struct {
		owner uint64
		peer  string
	}{{1, "198.51.100.7"}, {2, "192.0.2.1"}, {3, "203.0.113.9"}, {4, "192.0.2.2"}} {
		peer := fixture.peer
		peerRIB := storage.NewPeerRIB(peer)
		peerRIB.Insert(fam, attrBytes, []byte{24, 10, 0, 0})
		peerRIB.Insert(fam, attrBytes, []byte{24, 10, 0, 1})
		r.peerMeta[fixture.owner] = &peerMetadata{Address: netip.MustParseAddr(peer)}
		r.bgpPeers[fixture.owner] = peerRIB
	}

	first := showRowKeys(t, r)
	require.Len(t, first, 8, "four peers with two routes each")

	// The rows are grouped by PEER, in peer order, and each peer's routes come
	// in the order the RIB iterates them. A streamed answer cannot sort its
	// rows after the fact without holding them all, which is what streaming
	// exists to avoid, so the peer LIST is sorted at construction instead.
	peers := make([]string, 0, len(first))
	for _, key := range first {
		peer := key[:strings.IndexByte(key, '|')]
		if len(peers) == 0 || peers[len(peers)-1] != peer {
			peers = append(peers, peer)
		}
	}
	sortedPeers := append([]string(nil), peers...)
	slices.Sort(sortedPeers)
	assert.Equal(t, sortedPeers, peers, "the peers are not walked in order")
	assert.Len(t, peers, 4, "each peer appears as one contiguous group")

	// Run it repeatedly: one pass can agree with sorted order by luck of the
	// map iteration, and a single comparison would not tell the difference.
	for range 8 {
		assert.Equal(t, first, showRowKeys(t, r), "the row order changed between runs")
	}
}

// showRowKeys answers one sortable key per row of `| sent-received`, the scope
// that holds both directions.
func showRowKeys(t *testing.T, r *RIBManager) []string {
	t.Helper()
	// The walk STREAMS, so the rows are drained from the generator rather than
	// read out of a document (spec-record-answers-3-zero-alloc AC-4).
	records, streaming := r.showPipeline("*", ribPipe(scopeSentReceived)).(sdk.Records)
	require.True(t, streaming, "show rib bgp must answer with a walk")

	rows, ok := drainShowRecords(t, records)["routes"].([]any)
	require.True(t, ok, "expected a routes list")

	keys := make([]string, 0, len(rows))
	for _, raw := range rows {
		row, isRow := raw.(map[string]any)
		require.True(t, isRow)
		peer, _ := attrVal(row, "peer").(string)
		direction, _ := attrVal(row, "direction").(string)
		famName, _ := row["family"].(string)
		prefix, _ := row["prefix"].(string)
		var key textbuf.Buffer
		keys = append(keys, key.Str(peer).Byte('|').Str(direction).Byte('|').
			Str(famName).Byte('|').Str(prefix).String())
	}
	return keys
}

// TestMatchASPathEndAnchor checks the end anchor of the path filter by
// matching patterns that close with $ against AS paths that end, cross or
// only contain the named run.
//
// VALIDATES: "65001$" matches a path whose last AS is 65001 (AC-4),
// "^65010,65001$" matches exactly that path (AC-5), and a prepended origin
// still matches "65001$" (AC-6).
// PREVENTS: a route that crosses the AS and is originated elsewhere, or a
// longer path that holds the pair, being listed by an anchored search.
func TestMatchASPathEndAnchor(t *testing.T) {
	tests := []struct {
		name    string
		asPath  []uint32
		pattern string
		want    bool
	}{
		{"origin of a two-AS path", []uint32{65010, 65001}, "65001$", true},
		{"origin of a one-AS path", []uint32{65001}, "65001$", true},
		{"crossing route, originated elsewhere", []uint32{65001, 65020}, "65001$", false},
		{"crossing route, AS in the middle", []uint32{65010, 65001, 65020}, "65001$", false},
		{"empty path has no origin", []uint32{}, "65001$", false},
		{"run at the end", []uint32{65030, 65010, 65001}, "65010,65001$", true},
		{"run before the end", []uint32{65010, 65001, 65020}, "65010,65001$", false},
		{"run longer than the path", []uint32{65001}, "65010,65001$", false},
		{"both anchors, exact path", []uint32{65010, 65001}, "^65010,65001$", true},
		{"both anchors, pair then more", []uint32{65010, 65001, 65020}, "^65010,65001$", false},
		{"both anchors, more then pair", []uint32{65030, 65010, 65001}, "^65010,65001$", false},
		{"both anchors, pair in the middle", []uint32{65030, 65010, 65001, 65020}, "^65010,65001$", false},
		{"both anchors, path too short", []uint32{65010}, "^65010,65001$", false},
		{"both anchors, one AS", []uint32{65001}, "^65001$", true},
		{"prepended origin", []uint32{65010, 65001, 65001, 65001}, "65001$", true},
		{"prepended origin, every prepend named", []uint32{65010, 65001, 65001, 65001}, "^65010,65001,65001,65001$", true},
		{"prepended origin is not the two-AS path", []uint32{65010, 65001, 65001, 65001}, "^65010,65001$", false},
		{"asdot origin", []uint32{65010, 65546}, "1.10$", true},
		{"space after the comma", []uint32{65010, 65001}, "^65010, 65001$", true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := matchASPath(tt.asPath, tt.pattern)
			assert.Equal(t, tt.want, got, "matchASPath(%v, %q)", tt.asPath, tt.pattern)
		})
	}

	// A path that ends with an AS_SET: the filter reads the flat list
	// formatASPath answers, so the end anchor reads the last member of the set.
	// AS_SEQUENCE [65010], then AS_SET {65001, 65002}.
	endsWithSet := formatASPath([]byte{
		0x02, 0x01, 0x00, 0x00, 0xFD, 0xF2,
		0x01, 0x02, 0x00, 0x00, 0xFD, 0xE9, 0x00, 0x00, 0xFD, 0xEA,
	})
	require.Equal(t, []uint32{65010, 65001, 65002}, endsWithSet)
	assert.True(t, matchASPath(endsWithSet, "65002$"), "the last member of a closing AS_SET is the end of the path")
	assert.False(t, matchASPath(endsWithSet, "65001$"), "an earlier member of a closing AS_SET is not the end of the path")
}

// TestValidatePathPatternEndAnchor checks that the validator and the matcher
// read the end anchor the same way, by giving both the same patterns: every
// accepted pattern must match a path it describes, and every refused pattern
// must match nothing, even a path it would match with the $ ignored.
//
// VALIDATES: validatePathPattern and matchASPath accept exactly the same
// patterns that carry a $; the grammar's reason names the end anchor and no
// part of the pattern; the dispatcher refuses a misplaced $ on
// `show rib bgp` and `show rib bgp | best` with that reason as its why, and
// both pipeline parsers refuse it as an internal fault that names the pattern.
// PREVENTS: a pattern that validates and then matches nothing, which reads
// as "no route has that path", and a refused pattern that matches everything.
func TestValidatePathPatternEndAnchor(t *testing.T) {
	accepted := []struct {
		pattern string
		asPath  []uint32
	}{
		{"65001$", []uint32{65010, 65001}},
		{"^65010,65001$", []uint32{65010, 65001}},
		{"^65001$", []uint32{65001}},
		{"65010, 65001$", []uint32{65010, 65001}},
		{" 65001$", []uint32{65001}},
		{"1.10$", []uint32{65546}},
		{"0.65001$", []uint32{65001}},
	}
	for _, tt := range accepted {
		assert.Empty(t, validatePathPattern(tt.pattern), "validatePathPattern(%q) must accept", tt.pattern)
		assert.True(t, matchASPath(tt.asPath, tt.pattern), "matchASPath(%v, %q)", tt.asPath, tt.pattern)
	}

	// Each refused pattern is tried against a path that holds only 65001 and
	// against one that holds 65001 then 65002, the paths these patterns would
	// match if the $ were dropped or read anywhere.
	refusedAnchors := []string{
		"$",             // no AS number
		"^$",            // no AS number between the anchors
		"65001$$",       // the anchor twice
		"$65001",        // the anchor at the start
		"65001$,65002",  // the anchor inside the run
		"^65001$65002",  // the anchor inside a number
		"65001 $",       // a space between the number and the anchor
		"65001,$",       // an empty element before the anchor
		"65001,,$",      // empty elements before the anchor
		"65001$ ",       // a space after the anchor
		"65001,65002$,", // a comma after the anchor
	}
	paths := [][]uint32{{65001}, {65001, 65002}}
	for _, pattern := range refusedAnchors {
		// The grammar's reason is the operator refusal's why, which never
		// echoes a malformed value, so it is the same sentence for every
		// pattern; the RIB's own refusal of the value names the pattern.
		problem := validatePathPattern(pattern)
		assert.Equal(t, pathEndAnchorReason, problem, "validatePathPattern(%q) must refuse the anchor", pattern)
		_, _, _, _, ribProblem := parsePipelineOperations(ribPipe("limit", filterPath, pattern))
		assert.Equal(t, limitValueFault(filterPath, pattern), ribProblem, "show rib bgp | limit path %q", pattern)
		assert.Contains(t, ribProblem, pattern, "the RIB's refusal of %q must name the pattern", pattern)
		for _, asPath := range paths {
			assert.False(t, matchASPath(asPath, pattern), "matchASPath(%v, %q) must match nothing", asPath, pattern)
		}
	}

	// A token that names no AS number is still refused as one when the
	// pattern is anchored, and the matcher answers nothing for it.
	assert.Contains(t, validatePathPattern("peer$"), "invalid ASN")
	assert.False(t, matchASPath([]uint32{65001}, "peer$"))

	// The command parsers are where an operator meets the validator.
	_, _, _, stages, problem := parsePipelineOperations(ribPipe("limit", "path", "^65010,65001$"))
	require.Empty(t, problem, "show rib bgp must accept an anchored pattern")
	require.Len(t, stages, 1)
	assert.Equal(t, "^65010,65001$", stages[0].arg)
	_, bestStages, problem := parseBestPipelineOperations(ribPipe("limit", "path", "65001$"))
	require.Empty(t, problem, "show rib bgp | best must accept an anchored pattern")
	require.Len(t, bestStages, 1)
	assert.Equal(t, "65001$", bestStages[0].arg)

	// The grammar's own reader still names the fault: the anchor.
	assert.Contains(t, validatePathPattern("65001$,65002"), "end anchor")

	// The operator meets a misplaced anchor at the dispatcher: the key's
	// rib-path-pattern kind refuses it, and the why is the reason its check
	// gave, which states where $ goes.
	for _, tc := range []struct{ line, fix string }{
		{"show rib bgp | limit path 65001$,65002", "show rib bgp | limit path 64501,64502"},
		{"show rib bgp | best | limit path 65001$,65002", "show rib bgp | best | limit path 64501,64502"},
	} {
		refusal := dispatcherRefusal(t, tc.line)
		assert.Equal(t, "invalid AS-path pattern in | limit path", refusal.Problem(), "%q", tc.line)
		assert.Equal(t, pathEndAnchorReason, refusal.Why(), "%q", tc.line)
		assert.Equal(t, tc.fix, refusal.Fix(), "%q", tc.line)
	}

	// Handed past the dispatcher, both parsers still refuse it, as the
	// internal fault it then is, never as a second operator refusal.
	_, _, _, _, problem = parsePipelineOperations(ribPipe("limit", "path", "65001$,65002"))
	assert.Equal(t, limitValueFault(filterPath, "65001$,65002"), problem, "show rib bgp must refuse a misplaced anchor")
	_, _, problem = parseBestPipelineOperations(ribPipe("limit", "path", "65001$,65002"))
	assert.Equal(t, limitValueFault(filterPath, "65001$,65002"), problem, "show rib bgp | best must refuse a misplaced anchor")
}

// TestParsePipelineValidatesASPathAlias checks that `limit path` validates
// path patterns on both route and best-path parsers, and that retired bare
// `aspath` and `limit aspath` are both refused with guidance to `| limit path`.
//
// VALIDATES: `| limit path <value>` is refused by its kind at the dispatcher
// for an invalid pattern, and by both parsers as an internal fault when handed
// past it; both bare `aspath` and `| limit aspath` are refused pointing to
// `path`.
// PREVENTS: invalid AS-path patterns silently matching nothing, or retired
// `aspath` spellings remaining accepted.
func TestParsePipelineValidatesASPathAlias(t *testing.T) {
	// The grammar's own reader still names each fault.
	assert.Contains(t, validatePathPattern("peer"), "invalid ASN")
	assert.Contains(t, validatePathPattern("65001$$"), "end anchor")

	// `| limit path` is judged by its rib-path-pattern kind at the dispatcher,
	// on the route list and under `| best` alike: a word that is no AS number
	// and a doubled end anchor are refused, each why the reason the kind's
	// check gave for that value, in place of the kind's own sentence on the
	// grammar.
	why := ribPathPatternWhy(t)
	assert.Contains(t, why, "AS numbers separated by commas", "the kind's sentence states what the elements are")
	for _, tc := range []struct{ line, why, fix string }{
		{"show rib bgp | limit path peer", pathInvalidASNReason, "show rib bgp | limit path 64501,64502"},
		{"show rib bgp | best | limit path peer", pathInvalidASNReason, "show rib bgp | best | limit path 64501,64502"},
		{"show rib bgp | limit path 65001$$", pathEndAnchorReason, "show rib bgp | limit path 64501,64502"},
		{"show rib bgp | best | limit path 65001$$", pathEndAnchorReason, "show rib bgp | best | limit path 64501,64502"},
	} {
		refusal := dispatcherRefusal(t, tc.line)
		assert.Equal(t, "invalid AS-path pattern in | limit path", refusal.Problem(), "%q", tc.line)
		assert.Equal(t, tc.why, refusal.Why(), "%q", tc.line)
		assert.Equal(t, tc.fix, refusal.Fix(), "%q", tc.line)
	}
	assert.Equal(t, "show rib | limit protocol bgp | limit path 65001$", dispatcherCanonical(t, "show rib bgp | limit path 65001$"))

	// Handed past the dispatcher, both parsers refuse the same values as the
	// internal fault they then are, never as a second operator refusal.
	for _, value := range []string{"peer", "65001$$"} {
		_, _, _, _, problem := parsePipelineOperations(ribPipe("limit", filterPath, value))
		assert.Equal(t, limitValueFault(filterPath, value), problem, "show rib bgp | limit path %s", value)
		_, _, problem = parseBestPipelineOperations(ribPipe("limit", filterPath, value))
		assert.Equal(t, limitValueFault(filterPath, value), problem, "show rib bgp | best | limit path %s", value)
	}

	_, _, _, _, problem := parsePipelineOperations(ribPipe("limit", filterPath, "65001$"))
	assert.Empty(t, problem, "show rib bgp | limit path 65001$")

	// Retired bare `aspath` is refused with guidance to `| limit path`.
	bareAsPath := []sdk.PipeOperation{{Name: "aspath", Args: []string{"65001$"}}}
	_, _, _, _, problem = parsePipelineOperations(bareAsPath)
	assert.Contains(t, problem, "aspath is retired")
	assert.Contains(t, problem, "| limit path")
	_, _, problem = parseBestPipelineOperations(bareAsPath)
	assert.Contains(t, problem, "aspath is retired")
	assert.Contains(t, problem, "| limit path")

	// `| limit aspath` is also refused and names `path` among valid limit keys.
	limitAsPath := ribPipe("limit", "aspath", "65001$")
	_, _, _, _, problem = parsePipelineOperations(limitAsPath)
	assert.Contains(t, problem, `limit does not accept key "aspath"`)
	assert.Contains(t, problem, "path")
	_, _, problem = parseBestPipelineOperations(limitAsPath)
	assert.Contains(t, problem, `limit does not accept key "aspath"`)
	assert.Contains(t, problem, "path")
}

// TestShowPipelinePathEndAnchor checks that an end-anchored path filter
// reaches the routes of a stored RIB, by counting one stored route whose AS
// path is [65001] under anchored patterns that name its origin and another.
//
// VALIDATES: `show rib bgp | received | limit path 65001$ | count` counts the route AS
// 65001 originates; a misplaced anchor is refused by the key's kind at the
// dispatcher, and as an internal-fault pipeline refusal when handed past it.
// PREVENTS: the anchor being accepted by the parser and then ignored, or
// dropped, by the filter stage that runs over the stored routes.
func TestShowPipelinePathEndAnchor(t *testing.T) {
	r := newTestRIBManager(t)

	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop, testWireASPath65001)
	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 0, 0})
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	counts := map[string]float64{
		"65001$":        1,
		"^65001$":       1,
		"65002$":        0,
		"^65001,65002$": 0,
	}
	for pattern, want := range counts {
		result := r.showPipeline("*", ribPipe("received", "limit", "path", pattern, "count"))
		var parsed map[string]any
		require.NoError(t, json.Unmarshal(mustMarshal(t, result), &parsed), "pattern %q", pattern)
		assert.Equal(t, want, parsed["count"], "show rib bgp | received | limit path %s | count", pattern)
	}

	// The operator's line is refused by the key's kind before it reaches the
	// RIB, with the reason its check gave: the end anchor out of place.
	operatorRefusal := dispatcherRefusal(t, "show rib bgp | received | limit path 65001$$ | count")
	assert.Equal(t, "invalid AS-path pattern in | limit path", operatorRefusal.Problem())
	assert.Equal(t, pathEndAnchorReason, operatorRefusal.Why())
	assert.Equal(t, "show rib bgp | received | limit path 64501,64502", operatorRefusal.Fix())

	// Handed past the dispatcher, the stored routes are still not read: the
	// pipeline refuses it as the internal fault it then is.
	refusal, refused := r.showPipeline("*", ribPipe("received", "limit", "path", "65001$$", "count")).(pipelineRefusal)
	require.True(t, refused, "a misplaced end anchor must be refused, not answered")
	require.Error(t, refusal.reason)
	assert.Contains(t, refusal.reason.Error(), limitValueFault(filterPath, "65001$$"))
}
