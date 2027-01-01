package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/pkg/plugin/rpc"

	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/storage"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
)

// Wire attribute bytes for test data.
// These are full wire format: [flags][type][length][value].
var (
	testWireOriginIGP    = []byte{0x40, 0x01, 0x01, 0x00}                               // ORIGIN = IGP
	testWireASPath65001  = []byte{0x40, 0x02, 0x06, 0x02, 0x01, 0x00, 0x00, 0xFD, 0xE9} // AS_PATH = [65001]
	testWireNextHop      = []byte{0x40, 0x03, 0x04, 0x0A, 0x00, 0x00, 0x01}             // NEXT_HOP = 10.0.0.1
	testWireMED100       = []byte{0x80, 0x04, 0x04, 0x00, 0x00, 0x00, 0x64}             // MED = 100
	testWireLocalPref100 = []byte{0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0x64}             // LOCAL_PREF = 100
	testWireCommunity    = []byte{0xC0, 0x08, 0x04, 0xFD, 0xE8, 0x00, 0x64}             // COMMUNITIES = [65000:100]
)

// concatBytes concatenates multiple byte slices.
func concatBytes(slices ...[]byte) []byte {
	var total int
	for _, s := range slices {
		total += len(s)
	}
	result := make([]byte, 0, total)
	for _, s := range slices {
		result = append(result, s...)
	}
	return result
}

// requireRowsBelongTo asserts every row names the peer it was selected for, and
// says which way it went, both under its `attributes` (C-2 of
// spec-show-rib-5-bgp-rib). A row with no attributes fails.
//
// The two-level envelope made this true by construction: a route sat UNDER its
// peer's key, so it could not belong to another. Flat rows carry the peer as a
// field, so selecting by that field is a filter that can be wrong, and this is
// the check that it was not. Nothing asserted it before because nothing could.
func requireRowsBelongTo(t *testing.T, rows []any, peer string) {
	t.Helper()
	for _, raw := range rows {
		row, isRow := raw.(map[string]any)
		require.True(t, isRow, "every element is a route row")
		attributes, isRecord := row[rowKeyAttributes].(map[string]any)
		require.True(t, isRecord, "every row carries its own facts under attributes, got %v", row)
		require.Equal(t, peer, attributes["peer"], "a row selected for %s belongs to another peer", peer)
		require.Contains(t, attributes, "direction", "every row says which way it went")
	}
}

// receivedRowsByPeer rebuilds the peer-keyed view of the RECEIVED half from the
// flat rows `show rib bgp` answers with.
//
// Received only, because that is the half every caller navigates this way. A
// direction parameter that never takes its second value is a branch no test
// covers; the sent half is reached through requirePeerRoutes, which does take
// both.
//
// It exists for TESTS that were written against the two-level envelope, so each
// of them keeps navigating by peer and keeps asserting exactly what it asserted
// before. The product does not build this map: the shape it answers is one row
// per route with `peer` and `direction` as fields (owner ruling, 2026-08-23),
// under the row's `attributes` (C-2 of spec-show-rib-5-bgp-rib), because a row
// operator has nothing to select on until they are fields.
func receivedRowsByPeer(t *testing.T, parsed map[string]any) map[string][]any {
	t.Helper()

	wantDirection := rpc.DirectionReceived.String()

	rows, ok := parsed["routes"].([]any)
	require.True(t, ok, "expected a routes list, got %v", parsed)

	byPeer := make(map[string][]any)
	for _, raw := range rows {
		row, isRow := raw.(map[string]any)
		if !isRow || attrVal(row, "direction") != wantDirection {
			continue
		}
		peer, _ := attrVal(row, "peer").(string)
		byPeer[peer] = append(byPeer[peer], row)
	}
	return byPeer
}

// requirePeerRoutes answers every received route the named peer holds. The
// current show result has flat rows, selected by the peer and direction under
// their attributes.
func requirePeerRoutes(t *testing.T, jsonStr, peerAddr string) []any {
	t.Helper()
	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(jsonStr), &result))

	wantDirection := rpc.DirectionReceived.String()
	require.NotEmpty(t, wantDirection, "received direction must have a nonempty string representation")

	rows, ok := result["routes"].([]any)
	require.True(t, ok, "expected a routes list, got %s", jsonStr)

	peerRoutes := make([]any, 0, len(rows))
	for _, raw := range rows {
		row, isRow := raw.(map[string]any)
		if !isRow {
			continue
		}
		if attrVal(row, "peer") == peerAddr && attrVal(row, "direction") == wantDirection {
			peerRoutes = append(peerRoutes, row)
		}
	}
	return peerRoutes
}

// anyToJSONStr converts an any value to a JSON string.
// For json.RawMessage, returns it directly. For other types, marshals to JSON.
func anyToJSONStr(t *testing.T, v any) string {
	t.Helper()
	switch d := v.(type) {
	case json.RawMessage:
		return string(d)
	case string:
		return d
	default:
		b, err := json.Marshal(d)
		require.NoError(t, err)
		return string(b)
	}
}

// attrVal extracts an attribute value from a route's nested "attributes" map,
// unwrapping the RFC 4271 flags wrapper when present.
func attrVal(route map[string]any, key string) any {
	attrs, ok := route[rowKeyAttributes].(map[string]any)
	if !ok {
		return nil
	}
	v, ok := attrs[key]
	if !ok {
		return nil
	}
	if m, ok := v.(map[string]any); ok {
		if val, ok := m["value"]; ok {
			return val
		}
	}
	return v
}

func attrSlice(t *testing.T, route map[string]any, key string) []any {
	t.Helper()
	v := attrVal(route, key)
	arr, ok := v.([]any)
	require.True(t, ok, "expected %s array", key)
	return arr
}

// requireFirstRoute answers the first route a peer holds in one direction.
//
// `show rib bgp` answers FLAT ROWS: one envelope, one row per route, each row
// carrying `peer` and `direction` as fields (owner ruling, 2026-08-23), under
// its `attributes` (C-2 of spec-show-rib-5-bgp-rib). It used
// to answer an object keyed by direction and then by peer, which is why this
// helper still takes the old top-level key: every caller names the direction it
// means in those terms, and translating here keeps each test asserting the same
// fact about the same route.
func requireFirstRoute(t *testing.T, jsonStr, topKey, peerAddr string) map[string]any {
	t.Helper()
	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(jsonStr), &result))

	wantDirection := map[string]string{
		"adj-rib-in":  rpc.DirectionReceived.String(),
		"adj-rib-out": rpc.DirectionSent.String(),
	}[topKey]
	require.NotEmpty(t, wantDirection, "unknown top key %s", topKey)

	rows, ok := result["routes"].([]any)
	require.True(t, ok, "expected a routes list, got %s", jsonStr)

	for _, raw := range rows {
		row, isRow := raw.(map[string]any)
		if !isRow {
			continue
		}
		if attrVal(row, "peer") == peerAddr && attrVal(row, "direction") == wantDirection {
			return row
		}
	}
	require.Fail(t, "no route found",
		"peer %s direction %s not among the rows: %s", peerAddr, wantDirection, jsonStr)
	return nil
}

// TestInboundShowWithAttributes verifies enriched show rib bgp | received returns attributes.
//
// VALIDATES: AC-6 — show rib bgp | received returns origin, as-path, med, local-pref, communities.
// PREVENTS: Show command returning only family/prefix/next-hop without path attributes.
func TestInboundShowWithAttributes(t *testing.T) {
	r := newTestRIBManager(t)

	// Insert a route with full attributes into pool storage
	fam := family.IPv4Unicast
	attrBytes := concatBytes(
		testWireOriginIGP,
		testWireASPath65001,
		testWireNextHop,
		testWireMED100,
		testWireLocalPref100,
		testWireCommunity,
	)
	// NLRI: 10.0.0.0/24 = [prefix-len=24][10][0][0]
	nlriBytes := []byte{24, 10, 0, 0}

	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	route := requireFirstRoute(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("received"))), "adj-rib-in", "192.0.2.1")

	assert.Equal(t, family.IPv4Unicast.String(), route["family"])
	assert.Equal(t, "10.0.0.0/24", route["prefix"])
	assert.Equal(t, "10.0.0.1", route["next-hop"])
	assert.Equal(t, "igp", attrVal(route, "origin"))
	assert.Equal(t, float64(100), attrVal(route, "med"))
	assert.Equal(t, float64(100), attrVal(route, "local-preference"))

	// AS path comes as []any with float64 values in JSON
	asPath := attrSlice(t, route, "as-path")
	require.Len(t, asPath, 1)
	assert.Equal(t, float64(65001), asPath[0])

	// Communities
	communities := attrSlice(t, route, "community")
	require.Len(t, communities, 1)
	assert.Equal(t, "65000:100", communities[0])
}

// TestInboundShowMinimalAttributes verifies show with only mandatory attributes.
//
// VALIDATES: Missing optional attributes are omitted from output.
// PREVENTS: Null/zero values for missing MED, LOCAL_PREF, communities.
func TestInboundShowMinimalAttributes(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriBytes := []byte{24, 10, 0, 0}

	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlriBytes)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	route := requireFirstRoute(t, anyToJSONStr(t, r.showPipeline("192.0.2.1", ribPipe("received"))), "adj-rib-in", "192.0.2.1")

	attrs, ok := route[rowKeyAttributes].(map[string]any)
	require.True(t, ok, "route must nest path attributes under attributes")
	assert.Equal(t, "igp", attrVal(route, "origin"))
	assert.Equal(t, "10.0.0.1", route["next-hop"])

	// Optional attributes should be absent
	_, hasMED := attrs["med"]
	assert.False(t, hasMED, "MED should be absent when not in route")
	_, hasLP := attrs["local-preference"]
	assert.False(t, hasLP, "LOCAL_PREF should be absent when not in route")
	_, hasCom := attrs["community"]
	assert.False(t, hasCom, "communities should be absent when not in route")
}

// TestOutboundShowWithAttributes verifies enriched show rib bgp | advertised returns attributes.
//
// VALIDATES: AC-7 — show rib bgp | advertised returns origin, as-path, med, local-pref, communities.
// PREVENTS: Outbound show missing path attributes for route replay verification.
func TestOutboundShowWithAttributes(t *testing.T) {
	r := newTestRIBManager(t)

	med := uint32(100)
	localPref := uint32(200)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	setTestRibOutFamilyMap(&r.ribOut, 1, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.0.0.0/24": {
				Family:           family.IPv4Unicast,
				Prefix:           "10.0.0.0/24",
				NextHop:          "10.0.0.1",
				Origin:           new(OriginIGP),
				ASPath:           []uint32{65001, 65002},
				MED:              &med,
				LocalPreference:  &localPref,
				Communities:      []attribute.Community{attribute.Community(65000<<16 | 100)},
				LargeCommunities: []attribute.LargeCommunity{{GlobalAdmin: 65000, LocalData1: 1, LocalData2: 2}},
			},
		},
	})

	route := requireFirstRoute(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("advertised"))), "adj-rib-out", "192.0.2.1")

	assert.Equal(t, family.IPv4Unicast.String(), route["family"])
	assert.Equal(t, "10.0.0.0/24", route["prefix"])
	assert.Equal(t, "10.0.0.1", route["next-hop"])
	assert.Equal(t, "igp", attrVal(route, "origin"))
	assert.Equal(t, float64(100), attrVal(route, "med"))
	assert.Equal(t, float64(200), attrVal(route, "local-preference"))

	asPath := attrSlice(t, route, "as-path")
	require.Len(t, asPath, 2)
	assert.Equal(t, float64(65001), asPath[0])
	assert.Equal(t, float64(65002), asPath[1])

	communities := attrSlice(t, route, "community")
	require.Len(t, communities, 1)
	assert.Equal(t, "65000:100", communities[0])

	largeCommunities := attrSlice(t, route, "large-community")
	require.Len(t, largeCommunities, 1)
	assert.Equal(t, "65000:1:2", largeCommunities[0])
}

// TestRibStatusEmitsPerPeerRouteCounts verifies status() reports per-peer
// Adj-RIB-In and Adj-RIB-Out sizes, not only the global sums.
//
// VALIDATES: AC-6 — show rib bgp | status carries a route-counts map keyed by peer
// address with {in, out}. summary.go merges this into the per-peer summary rows.
// PREVENTS: the birdwatcher routes_* fields staying 0 because the RIB only
// exposed global route totals.
func TestRibStatusEmitsPerPeerRouteCounts(t *testing.T) {
	r := newTestRIBManager(t)

	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	// Peer .1: two received routes (Adj-RIB-In) and three advertised (Adj-RIB-Out).
	in1 := storage.NewPeerRIB("192.0.2.1")
	in1.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 0, 0})
	in1.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 0, 1})
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = in1
	setTestRibOutFamilyMap(&r.ribOut, 1, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.0.0.0/24": {Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", NextHop: "10.0.0.1", Origin: new(OriginIGP)},
			"10.0.1.0/24": {Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", NextHop: "10.0.0.1", Origin: new(OriginIGP)},
			"10.0.2.0/24": {Family: family.IPv4Unicast, Prefix: "10.0.2.0/24", NextHop: "10.0.0.1", Origin: new(OriginIGP)},
		},
	})
	// Peer .2: one received route, nothing advertised.
	in2 := storage.NewPeerRIB("192.0.2.2")
	in2.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 1, 0})
	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	r.bgpPeers[2] = in2

	status := r.statusWithPrefixCounts(everyFamily, false)

	rows, ok := status["route-counts"].([]map[string]any)
	require.True(t, ok, "status must carry a route-counts row array")
	byAddr := make(map[string]map[string]any, len(rows))
	for _, row := range rows {
		if addr, ok := row[rowKeyAddress].(string); ok {
			byAddr[addr] = row
		}
	}

	p1, ok := byAddr["192.0.2.1"]
	require.True(t, ok)
	assert.Equal(t, 2, p1["in"], "peer .1 Adj-RIB-In size")
	assert.Equal(t, 3, p1["out"], "peer .1 Adj-RIB-Out size")

	p2, ok := byAddr["192.0.2.2"]
	require.True(t, ok)
	assert.Equal(t, 1, p2["in"], "peer .2 Adj-RIB-In size")
	assert.Equal(t, 0, p2["out"], "peer .2 advertised nothing")
}

// TestRibStatusFamilyScopedRouteCounts verifies a family argument scopes the
// per-peer route-counts to that family, while no argument reports all-family
// totals.
//
// VALIDATES: statusWithPrefixCounts(scopedTo(fam), false) counts only `fam`; everyFamily counts every family; an unregistered family is refused.
// PREVENTS: a family-filtered `show bgp peer | limit family <afi/safi>` reporting all-family
// route counts (the /ze-review NOTE this fixes) — the counts would include IPv6
// routes for an `ipv4/unicast` filter.
func TestRibStatusFamilyScopedRouteCounts(t *testing.T) {
	r := newTestRIBManager(t)
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)

	// Peer with two received routes in IPv4 and one in IPv6 (Adj-RIB-In).
	in := storage.NewPeerRIB("192.0.2.1")
	in.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 0, 0})
	in.Insert(family.IPv4Unicast, attrBytes, []byte{24, 10, 0, 1})
	in.Insert(family.IPv6Unicast, attrBytes, []byte{32, 0x20, 0x01, 0x0d, 0xb8})
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = in
	// Advertised: two IPv4, one IPv6 (Adj-RIB-Out).
	setTestRibOutFamilyMap(&r.ribOut, 1, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.0.0.0/24": {Family: family.IPv4Unicast, Prefix: "10.0.0.0/24", NextHop: "10.0.0.1", Origin: new(OriginIGP)},
			"10.0.1.0/24": {Family: family.IPv4Unicast, Prefix: "10.0.1.0/24", NextHop: "10.0.0.1", Origin: new(OriginIGP)},
		},
		family.IPv6Unicast: {
			"2001:db8::/32": {Family: family.IPv6Unicast, Prefix: "2001:db8::/32", NextHop: "2001:db8::1", Origin: new(OriginIGP)},
		},
	})

	peerCount := func(status map[string]any) map[string]any {
		rows, ok := status["route-counts"].([]map[string]any)
		require.True(t, ok)
		for _, row := range rows {
			if row[rowKeyAddress] == "192.0.2.1" {
				return row
			}
		}
		require.Fail(t, "peer 192.0.2.1 missing from route-counts", "rows: %v", rows)
		return nil
	}

	// No family: all-family totals.
	total := peerCount(r.statusWithPrefixCounts(everyFamily, false))
	assert.Equal(t, 3, total["in"], "all-family Adj-RIB-In")
	assert.Equal(t, 3, total["out"], "all-family Adj-RIB-Out")

	// IPv4 filter: only the IPv4 routes.
	v4 := peerCount(r.statusWithPrefixCounts(scopedTo(family.IPv4Unicast), false))
	assert.Equal(t, 2, v4["in"], "IPv4-scoped Adj-RIB-In")
	assert.Equal(t, 2, v4["out"], "IPv4-scoped Adj-RIB-Out")

	// IPv6 filter: only the IPv6 route.
	v6 := peerCount(r.statusWithPrefixCounts(scopedTo(family.IPv6Unicast), false))
	assert.Equal(t, 1, v6["in"], "IPv6-scoped Adj-RIB-In")
	assert.Equal(t, 1, v6["out"], "IPv6-scoped Adj-RIB-Out")

	// A family the RIB does not hold is refused where the line is read, never
	// counted as every family's totals (a silently wrong answer).
	unknown := r.showPipeline("*", ribPipe("limit", "family", "not/afamily", "status"))
	refusal, refused := unknown.(pipelineRefusal)
	require.True(t, refused, "an unregistered family is refused, got %v", unknown)
	require.Error(t, refusal.reason)
	assert.Contains(t, refusal.reason.Error(), `family "not/afamily" is not registered in the RIB process`)

	// `| summary` reads the same scope, so it refuses the same family.
	unknownSummary := r.showPipeline("*", ribPipe("limit", "family", "not/afamily", "summary"))
	refusal, refused = unknownSummary.(pipelineRefusal)
	require.True(t, refused, "an unregistered family is refused by | summary, got %v", unknownSummary)
	require.Error(t, refusal.reason)
	assert.Contains(t, refusal.reason.Error(), `family "not/afamily" is not registered in the RIB process`)

	// Two families name no one scope: refused, never counted as either one
	// or as every family.
	twoFamilies := r.showPipeline("*", ribPipe("limit", "family", "ipv4/unicast", "limit", "family", "ipv6/unicast", "status"))
	refusal, refused = twoFamilies.(pipelineRefusal)
	require.True(t, refused, "two | limit family are refused, got %v", twoFamilies)
	require.Error(t, refusal.reason)
	assert.Contains(t, refusal.reason.Error(), "specify at most one | limit family for status or summary")
}

// TestInboundShowFamilyFilter verifies family filter restricts results.
//
// VALIDATES: AC-6 — show rib bgp | received with family filter returns only matching family.
// PREVENTS: Family filter being ignored, all families returned.
func TestInboundShowFamilyFilter(t *testing.T) {
	r := newTestRIBManager(t)

	// Insert IPv4 route
	ipv4Family := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlriIPv4 := []byte{24, 10, 0, 0} // 10.0.0.0/24

	// Insert IPv6 route
	ipv6Family := family.IPv6Unicast
	nlriIPv6 := []byte{64, 0x20, 0x01, 0x0d, 0xb8, 0x00, 0x01, 0x00, 0x00} // 2001:db8:1::/64

	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(ipv4Family, attrBytes, nlriIPv4)
	peerRIB.Insert(ipv6Family, attrBytes, nlriIPv6)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Without filter: both families
	allRoutes := requirePeerRoutes(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("received"))), "192.0.2.1")
	assert.Len(t, allRoutes, 2, "expected both routes without filter")

	// With family filter: only IPv4
	filteredRoutes := requirePeerRoutes(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("received", "limit", "family", family.IPv4Unicast.String()))), "192.0.2.1")
	require.Len(t, filteredRoutes, 1, "expected only IPv4 route")
	first, ok := filteredRoutes[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, family.IPv4Unicast.String(), first["family"])
}

// TestInboundShowPrefixFilter verifies prefix filter restricts results.
//
// VALIDATES: AC-7 — show rib bgp | received with prefix filter returns only matching prefix.
// PREVENTS: Prefix filter being ignored, all prefixes returned.
func TestInboundShowPrefixFilter(t *testing.T) {
	r := newTestRIBManager(t)

	fam := family.IPv4Unicast
	attrBytes := concatBytes(testWireOriginIGP, testWireNextHop)
	nlri1 := []byte{24, 10, 0, 0}   // 10.0.0.0/24
	nlri2 := []byte{24, 172, 16, 0} // 172.16.0.0/24

	peerRIB := storage.NewPeerRIB("192.0.2.1")
	peerRIB.Insert(fam, attrBytes, nlri1)
	peerRIB.Insert(fam, attrBytes, nlri2)
	r.peerMeta[1] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.1")}
	r.bgpPeers[1] = peerRIB

	// Filter by prefix (exact prefix string match)
	routes := requirePeerRoutes(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("received", "limit", "prefix", "10.0.0.0/24"))), "192.0.2.1")
	require.Len(t, routes, 1, "expected only matching prefix")
	first, ok := routes[0].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "10.0.0.0/24", first["prefix"])
}

// TestOutboundShowMinimalAttributes verifies outbound show omits missing attributes.
//
// VALIDATES: Missing optional attributes are omitted from outbound show output.
// PREVENTS: Null/zero values for missing MED, communities in output.
func TestOutboundShowMinimalAttributes(t *testing.T) {
	r := newTestRIBManager(t)

	r.peerMeta[2] = &peerMetadata{Address: netip.MustParseAddr("192.0.2.2")}
	setTestRibOutFamilyMap(&r.ribOut, 2, map[family.Family]map[string]*Route{
		family.IPv4Unicast: {
			"10.0.0.0/24": {
				Family:  family.IPv4Unicast,
				Prefix:  "10.0.0.0/24",
				NextHop: "10.0.0.1",
			},
		},
	})

	route := requireFirstRoute(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("advertised"))), "adj-rib-out", "192.0.2.2")

	// The route holds a family, a prefix and a next hop, and no optional attribute.
	assert.Equal(t, family.IPv4Unicast.String(), route["family"])
	assert.Equal(t, "10.0.0.0/24", route["prefix"])
	assert.Equal(t, "10.0.0.1", route["next-hop"])
	attrs, ok := route[rowKeyAttributes].(map[string]any)
	require.True(t, ok, "route must nest path attributes under attributes")

	_, hasOrigin := attrs["origin"]
	assert.False(t, hasOrigin, "origin should be absent when empty")
	_, hasMED := attrs["med"]
	assert.False(t, hasMED, "MED should be absent when nil")
}

// TestInjectUsesProtocolSlot verifies request bgp rib inject stores in the synthetic BGP protocol slot.
func TestInjectUsesProtocolSlot(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24",
	})
	require.NoError(t, err)
	assert.Equal(t, "done", status)

	require.NotNil(t, r.ribInPool[bgpProtocolID]["10.0.0.1"])
	assert.Equal(t, 1, r.ribInPool[bgpProtocolID]["10.0.0.1"].Len())

	nlri, err := prefixToWire("ipv4/unicast", "10.0.0.0/24", 0, false)
	require.NoError(t, err)
	_, found := r.ribInPool[bgpProtocolID]["10.0.0.1"].Lookup(ipv4Uni, nlri)
	assert.True(t, found)
}

// TestInjectAcceptsNexthopAlias verifies the user-facing inject command accepts
// both the historic nhop spelling and the full nexthop spelling.
func TestInjectAcceptsNexthopAlias(t *testing.T) {
	r := newTestRIBManager(t)

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "nexthop", "10.0.0.2",
	})
	require.NoError(t, err)
	assert.Equal(t, "done", status)

	route := requireFirstRoute(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("received"))), "adj-rib-in", "10.0.0.1")
	assert.Equal(t, "10.0.0.2", route["next-hop"])
}

// TestInjectRFC5549ExtendedNextHop verifies that injecting an IPv4 unicast prefix
// with an IPv6 next-hop stores the next-hop as an RFC 5549/8950 extended next-hop
// (carried in MP_REACH_NLRI) instead of discarding it. The stored MP_REACH's IPv6
// next-hop is recovered exactly as the forward path recovers it
// (bestCandidateNextHopAddr -> extractMPNextHopAddr), so the route re-advertises
// with the extended next-hop.
// RFC 5549: advertising IPv4 NLRI with an IPv6 next-hop. RFC 8950: encoding.
func TestInjectRFC5549ExtendedNextHop(t *testing.T) {
	r := newTestRIBManager(t)
	ipv4Uni := family.Family{AFI: 1, SAFI: 1}

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "nexthop", "2001:db8::1",
	})
	require.NoError(t, err)
	assert.Equal(t, "done", status)

	nlri, err := prefixToWire("ipv4/unicast", "10.0.0.0/24", 0, false)
	require.NoError(t, err)
	entry, found := r.ribInPool[bgpProtocolID]["10.0.0.1"].Lookup(ipv4Uni, nlri)
	require.True(t, found, "injected route must be stored")

	nh := extractMPNextHopAddr(entry.Attributes())
	assert.Equal(t, "2001:db8::1", nh.String(), "stored MP_REACH must carry the IPv6 extended next-hop")
}

// TestInjectIPv6NextHopNativeFamily verifies the same MP_REACH path carries an
// IPv6 next-hop for a native IPv6 NLRI (ordinary MP-BGP, not RFC 5549), which the
// pre-fix inject path also discarded.
func TestInjectIPv6NextHopNativeFamily(t *testing.T) {
	r := newTestRIBManager(t)
	ipv6Uni := family.Family{AFI: 2, SAFI: 1}

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv6/unicast", "2001:db8:1::/48", "nexthop", "2001:db8::2",
	})
	require.NoError(t, err)
	assert.Equal(t, "done", status)

	nlri, err := prefixToWire("ipv6/unicast", "2001:db8:1::/48", 0, false)
	require.NoError(t, err)
	entry, found := r.ribInPool[bgpProtocolID]["10.0.0.1"].Lookup(ipv6Uni, nlri)
	require.True(t, found, "injected route must be stored")

	nh := extractMPNextHopAddr(entry.Attributes())
	assert.Equal(t, "2001:db8::2", nh.String(), "stored MP_REACH must carry the IPv6 next-hop")
}

// requireFirstBestPathAttrs runs the best-path pipeline and returns the one row
// it answers, whose path attributes MUST be rendered. The three tests below
// assert what an OPERATOR sees, not what the storage helper returns:
// TestInjectRFC5549ExtendedNextHop above proves the bytes are stored, and passed
// for months while `show rib bgp | best` rendered no next-hop at all. They read
// the row's core `next-hop`, the one place the row writes it (AC-4 of
// spec-show-rib-5-bgp-rib).
func requireFirstBestPathAttrs(t *testing.T, r *RIBManager) map[string]any {
	t.Helper()
	var parsed map[string]any
	require.NoError(t, json.Unmarshal(mustMarshal(t, r.bestPipeline("*", nil)), &parsed))

	bestRows, ok := parsed["routes"].([]any)
	require.True(t, ok, "expected a routes array")
	require.Len(t, bestRows, 1, "expected exactly one best path")

	row, ok := bestRows[0].(map[string]any)
	require.True(t, ok, "expected a best row map")
	_, ok = row["attributes"].(map[string]any)
	require.True(t, ok, "expected rendered attributes")
	return row
}

// TestBestShowRendersExtendedNextHop verifies `show rib bgp | best` renders an
// RFC 5549 extended next-hop.
//
// VALIDATES: enrichRouteMapFromEntry recovers an IPv6 next-hop from the stored
// MP_REACH_NLRI when the stored NEXT_HOP is empty, so the operator sees the next-hop.
// PREVENTS: rendering only the stored NEXT_HOP (interned from the IPv4-only NEXT_HOP
// type 3 by storage/attrparse.go), which silently omitted the next-hop key from
// every route whose next-hop arrived in MP_REACH.
// RFC 5549: IPv4 NLRI with an IPv6 next-hop. RFC 8950: encoding.
func TestBestShowRendersExtendedNextHop(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("2001:db8::1"))

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "nexthop", "2001:db8::1",
	})
	require.NoError(t, err)
	require.Equal(t, "done", status)

	row := requireFirstBestPathAttrs(t, r)
	assert.Equal(t, "2001:db8::1", row["next-hop"], "best show must render the extended next-hop")
}

// TestBestShowRendersNativeIPv6NextHop verifies the same recovery for ordinary
// MP-BGP, where an IPv6 NLRI's next-hop also lives only in MP_REACH_NLRI.
//
// VALIDATES: the MP_REACH fallback is not RFC-5549-specific; a native IPv6 route
// renders its next-hop too.
// PREVENTS: fixing only the cross-family case and leaving every ipv6/unicast
// route in `show rib bgp | best` with no next-hop.
func TestBestShowRendersNativeIPv6NextHop(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("2001:db8::2"))

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv6/unicast", "2001:db8:1::/48", "nexthop", "2001:db8::2",
	})
	require.NoError(t, err)
	require.Equal(t, "done", status)

	row := requireFirstBestPathAttrs(t, r)
	assert.Equal(t, "2001:db8::2", row["next-hop"], "best show must render the IPv6 next-hop")
}

// TestBestShowRendersLegacyNextHop pins the primary branch the MP_REACH fallback
// sits behind: an IPv4 next-hop still comes from the interned NEXT_HOP attribute.
//
// VALIDATES: enrichRouteMapFromEntry prefers the stored NEXT_HOP when it is present.
// PREVENTS: the fallback shadowing or replacing the type-3 rendering path.
func TestBestShowRendersLegacyNextHop(t *testing.T) {
	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.2"))

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "nexthop", "10.0.0.2",
	})
	require.NoError(t, err)
	require.Equal(t, "done", status)

	row := requireFirstBestPathAttrs(t, r)
	assert.Equal(t, "10.0.0.2", row["next-hop"], "best show must still render the legacy NEXT_HOP")
}

// TestReceivedShowRendersExtendedNextHop covers the second caller of
// enrichRouteMapFromEntry: the general show pipeline behind
// `show rib bgp | received` (rib_pipeline.go), not just the best-path terminal.
//
// VALIDATES: the received view renders an MP_REACH next-hop too.
// PREVENTS: fixing only the best-path terminal, which docs/guide/route-injection.md
// documented as the split ("show rib bgp | received currently renders only the
// legacy IPv4 NEXT_HOP attribute, so it omits MP next hops").
func TestReceivedShowRendersExtendedNextHop(t *testing.T) {
	r := newTestRIBManager(t)

	status, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24", "nexthop", "2001:db8::1",
	})
	require.NoError(t, err)
	require.Equal(t, "done", status)

	route := requireFirstRoute(t, anyToJSONStr(t, r.showPipeline("*", ribPipe("received"))), "adj-rib-in", "10.0.0.1")
	assert.Equal(t, "2001:db8::1", route["next-hop"], "received show must render the extended next-hop")
}

// TestWithdrawUsesProtocolSlot verifies request bgp rib withdraw removes its synthetic BGP protocol entry.
func TestWithdrawUsesProtocolSlot(t *testing.T) {
	r := newTestRIBManager(t)

	_, _, err := r.handleCommand("request bgp rib inject", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24",
	})
	require.NoError(t, err)
	require.Equal(t, 1, r.ribInPool[bgpProtocolID]["10.0.0.1"].Len())

	status, data, err := r.handleCommand("request bgp rib withdraw peer", "", []string{
		"10.0.0.1", "ipv4/unicast", "10.0.0.0/24",
	})
	require.NoError(t, err)
	assert.Equal(t, "done", status)
	m, ok := data.(map[string]any)
	require.True(t, ok)
	assert.Equal(t, true, m["existed"])

	assert.Nil(t, r.ribInPool[bgpProtocolID]["10.0.0.1"], "withdraw removes the last manually injected route")
}
