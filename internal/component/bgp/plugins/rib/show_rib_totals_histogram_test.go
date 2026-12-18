// Design: docs/architecture/rib/unified-locrib.md — BGP | totals and | histogram in show rib's ribrows shapes.
// Related: rib_pipeline_totals.go — totalsTerminal and itemPrefixLength.
// Related: rib_pipeline.go — histogramTerminal and showPipeline.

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
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// newTotalsHistogramFixture seeds one BGP RIB holding IPv4 unicast (multiple
// peers and ADD-PATH paths), IPv4 MPLS-VPN (2 paths for one /24 prefix),
// L2VPN EVPN, IPv4 FlowSpec, and two advertised IPv4 unicast routes (one
// selected, one direct). Best-path selection runs over the received routes so
// every family has a recorded winner.
func newTotalsHistogramFixture(t *testing.T) *RIBManager {
	t.Helper()

	r := newTestRIBManager(t)
	electionFixtureLocRIB(t, r, netip.MustParseAddr("10.0.0.1"))
	attrs := concatBytes(testWireOriginIGP, testWireASPath65001, testWireNextHop, testWireLocalPref100)
	// VPNv4 uses an 8-byte RD of 65001:1 (type 0: 0, 0, 0xFD, 0xE9, 0, 0, 0, 1).
	rd := [8]byte{0x00, 0x00, 0xFD, 0xE9, 0x00, 0x00, 0x00, 0x01}
	vpnPrefix24 := []byte{
		24 + 64 + 24,     // label (24b) + RD (64b) + IPv4 /24 (24b)
		0x00, 0x06, 0x41, // label 100, bottom of stack
		rd[0], rd[1], rd[2], rd[3], rd[4], rd[5], rd[6], rd[7],
		10, 20, 0,
	}
	vpnPrefix24Peer2 := []byte{
		24 + 64 + 24,
		0x00, 0x0C, 0x81, // label 200, bottom of stack
		rd[0], rd[1], rd[2], rd[3], rd[4], rd[5], rd[6], rd[7],
		10, 20, 0,
	}

	peer1Addr := netip.MustParseAddr("192.0.2.1")
	peer1 := storage.NewPeerRIB(peer1Addr.String())
	peer1.Insert(family.IPv4Unicast, attrs, []byte{24, 10, 0, 0})
	peer1.Insert(family.IPv4Unicast, attrs, []byte{24, 10, 0, 1})
	peer1.Insert(family.IPv4Unicast, attrs, []byte{16, 10, 2})
	peer1.Insert(vpnv4Family, attrs, vpnPrefix24)
	peer1.Insert(evpnFamily, attrs, evpnMACRoute(0, 100))
	peer1.Insert(flowspecFamily, attrs, flowspecNLRI(24, 203, 0, 113))
	r.peerMeta[1] = &peerMetadata{Address: peer1Addr, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[1] = peer1

	peer2Addr := netip.MustParseAddr("192.0.2.2")
	peer2 := storage.NewPeerRIB(peer2Addr.String())
	peer2.Insert(family.IPv4Unicast, attrs, []byte{24, 10, 0, 0})
	peer2.Insert(vpnv4Family, attrs, vpnPrefix24Peer2)
	r.peerMeta[2] = &peerMetadata{Address: peer2Addr, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[2] = peer2

	peer3Addr := netip.MustParseAddr("192.0.2.3")
	peer3 := storage.NewPeerRIB(peer3Addr.String())
	peer3.SetAddPath(family.IPv4Unicast, true)
	peer3.Insert(family.IPv4Unicast, attrs, []byte{0, 0, 0, 1, 24, 10, 0, 0})
	peer3.Insert(family.IPv4Unicast, attrs, []byte{0, 0, 0, 2, 24, 10, 0, 0})
	r.peerMeta[3] = &peerMetadata{Address: peer3Addr, PeerASN: 65001, LocalASN: 65000}
	r.bgpPeers[3] = peer3

	r.reselectAIGPRoutes()

	r.ribOut.Set(1, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("10.0.0.0/24")}, ribOutEntry{Selected: true})
	r.ribOut.Set(1, family.IPv4Unicast, ribOutKey{Prefix: netip.MustParsePrefix("10.0.1.0/24")}, ribOutEntry{Selected: false})

	return r
}

// countRoutesEnvelope tallies routes-total, prefixes-total and routes-selected
// per family from the routes envelope of a non-terminal showPipeline call so
// TestBGPTotalsAnswersRibrowsTotals can prove `| totals` matches the rows.
func countRoutesEnvelope(t *testing.T, r *RIBManager, ops []sdk.PipeOperation) map[family.Family][3]int {
	t.Helper()

	var doc struct {
		Routes []struct {
			Family   family.Family `json:"family"`
			Prefix   string        `json:"prefix"`
			Selected *bool         `json:"selected"`
		} `json:"routes"`
	}
	raw := dataStr(t, r.showPipeline("*", ops))
	require.NoError(t, json.Unmarshal([]byte(raw), &doc))

	seen := make(map[family.Family]map[string]struct{})
	counts := make(map[family.Family][3]int)
	for _, row := range doc.Routes {
		c := counts[row.Family]
		c[0]++
		if seen[row.Family] == nil {
			seen[row.Family] = make(map[string]struct{})
		}
		if _, dup := seen[row.Family][row.Prefix]; !dup {
			seen[row.Family][row.Prefix] = struct{}{}
			c[1]++
		}
		if row.Selected != nil && *row.Selected {
			c[2]++
		}
		counts[row.Family] = c
	}
	return counts
}

// TestBGPTotalsAnswersRibrowsTotals proves BGP's `| totals` terminal answers
// ribrows.Totals (one row per family and protocol, matching the routes
// envelope's routes-total, prefixes-total and routes-selected across scopes,
// narrowing, unrecorded elections, and empty tables).
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-19 (C-12) for `| totals`.
// PREVENTS: BGP answering legacy prefix-count/path-count totals or disagreeing
// with the routes envelope on distinct prefixes or selection state.
func TestBGPTotalsAnswersRibrowsTotals(t *testing.T) {
	r := newTotalsHistogramFixture(t)

	t.Run("received_all_families_matches_routes", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("totals")))
		var rawMap map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &rawMap))
		assert.Contains(t, rawMap, "totals")
		assert.NotContains(t, rawMap, "prefix-count")
		assert.NotContains(t, rawMap, "path-count")

		var got ribrows.Totals
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		wantByFam := countRoutesEnvelope(t, r, nil)
		require.Len(t, got.Totals, len(wantByFam))

		byFam := make(map[family.Family]ribrows.TotalsRow, len(got.Totals))
		for _, row := range got.Totals {
			assert.Equal(t, protocolNameBGP, row.Protocol)
			assert.True(t, row.PrefixesTotalKnown())
			assert.True(t, row.RoutesSelectedKnown())
			byFam[row.Family] = row
		}
		for fam, want := range wantByFam {
			row, ok := byFam[fam]
			require.True(t, ok, "missing family %s in totals", fam)
			assert.Equal(t, want[0], row.RoutesTotal, "routes-total for %s", fam)
			assert.Equal(t, want[1], row.PrefixesTotal, "prefixes-total for %s", fam)
			assert.Equal(t, want[2], row.RoutesSelected, "routes-selected for %s", fam)
		}
		// IPv4 unicast has 6 received paths (4 for 10.0.0.0/24, 1 for /24, 1 for /16)
		// across 3 distinct prefixes, all 3 elected.
		v4 := byFam[family.IPv4Unicast]
		assert.Equal(t, 6, v4.RoutesTotal)
		assert.Equal(t, 3, v4.PrefixesTotal)
		assert.Equal(t, 3, v4.RoutesSelected)
		// VPNv4 has 2 paths for 1 prefix, 1 elected.
		vpn := byFam[vpnv4Family]
		assert.Equal(t, 2, vpn.RoutesTotal)
		assert.Equal(t, 1, vpn.PrefixesTotal)
		assert.Equal(t, 1, vpn.RoutesSelected)
	})

	t.Run("narrowed_family", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("limit", "family", "ipv4/unicast", "totals")))
		var got ribrows.Totals
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		require.Len(t, got.Totals, 1)
		assert.Equal(t, family.IPv4Unicast, got.Totals[0].Family)
		assert.Equal(t, protocolNameBGP, got.Totals[0].Protocol)
		assert.Equal(t, 6, got.Totals[0].RoutesTotal)
		assert.Equal(t, 3, got.Totals[0].PrefixesTotal)
		assert.Equal(t, 3, got.Totals[0].RoutesSelected)
	})

	t.Run("advertised_scope_distinguishes_selected", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("advertised", "totals")))
		var got ribrows.Totals
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		require.Len(t, got.Totals, 1)
		row := got.Totals[0]
		assert.Equal(t, family.IPv4Unicast, row.Family)
		assert.Equal(t, protocolNameBGP, row.Protocol)
		assert.Equal(t, 2, row.RoutesTotal)
		assert.Equal(t, 2, row.PrefixesTotal)
		assert.Equal(t, 1, row.RoutesSelected)
	})

	t.Run("best_scope", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("best", "totals")))
		var got ribrows.Totals
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		wantByFam := countRoutesEnvelope(t, r, ribPipe("best"))
		require.Len(t, got.Totals, len(wantByFam))
		for _, row := range got.Totals {
			want := wantByFam[row.Family]
			assert.Equal(t, want[0], row.RoutesTotal)
			assert.Equal(t, want[1], row.PrefixesTotal)
			assert.Equal(t, want[2], row.RoutesSelected)
		}
	})

	t.Run("unrecorded_election_encodes_routes_selected_null", func(t *testing.T) {
		unrec := newTotalsHistogramFixture(t)
		pfx := netip.MustParsePrefix("10.0.0.0/24")
		fs := unrec.bestPrev.familyShards(family.IPv4Unicast, true)
		sh := fs.shardFor(pfx)
		sh.mu.Lock()
		sh.store.markUnrecorded(pfx, nil)
		sh.mu.Unlock()

		raw := dataStr(t, unrec.showPipeline("*", ribPipe("limit", "family", "ipv4/unicast", "totals")))
		assert.Contains(t, raw, `"routes-selected":null`)
		var got ribrows.Totals
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		require.Len(t, got.Totals, 1)
		assert.Equal(t, 6, got.Totals[0].RoutesTotal)
		assert.Equal(t, 3, got.Totals[0].PrefixesTotal)
		assert.True(t, got.Totals[0].PrefixesTotalKnown())
		assert.False(t, got.Totals[0].RoutesSelectedKnown())
	})

	t.Run("empty_rib", func(t *testing.T) {
		empty := newTestRIBManager(t)
		raw := dataStr(t, empty.showPipeline("*", ribPipe("totals")))
		assert.JSONEq(t, `{"totals":[]}`, raw)
	})
}

// TestBGPHistogramAnswersRibrowsHistogram proves BGP's `| histogram` terminal
// answers ribrows.Histogram: distinct prefixes per (family, prefix-length),
// VPN prefixes counted at the length of their IP prefix, non-prefix families
// (EVPN, FlowSpec) carrying JSON null rather than "unknown", and no top-level
// count field.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-19 (C-12) for `| histogram`.
// PREVENTS: counting paths instead of distinct prefixes, emitting "unknown"
// for non-prefix families, or leaving a legacy top-level count key.
func TestBGPHistogramAnswersRibrowsHistogram(t *testing.T) {
	r := newTotalsHistogramFixture(t)

	t.Run("all_families_distinct_prefixes_and_null_non_prefix", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("histogram")))
		var rawMap map[string]any
		require.NoError(t, json.Unmarshal([]byte(raw), &rawMap))
		assert.Contains(t, rawMap, "histogram")
		assert.NotContains(t, rawMap, "count")
		assert.NotContains(t, raw, `"unknown"`)

		var got ribrows.Histogram
		require.NoError(t, json.Unmarshal([]byte(raw), &got))

		want := []ribrows.HistogramRow{
			{Family: flowspecFamily, PrefixLength: ribrows.PrefixLength{}, Prefixes: 1},
			{Family: vpnv4Family, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 1},
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(16), Prefixes: 1},
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 2},
			{Family: evpnFamily, PrefixLength: ribrows.PrefixLength{}, Prefixes: 1},
		}
		assert.Equal(t, want, got.Histogram)
	})

	t.Run("narrowed_family", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("limit", "family", "ipv4/unicast", "histogram")))
		var got ribrows.Histogram
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		want := []ribrows.HistogramRow{
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(16), Prefixes: 1},
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 2},
		}
		assert.Equal(t, want, got.Histogram)
	})

	t.Run("advertised_scope", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("advertised", "histogram")))
		var got ribrows.Histogram
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		want := []ribrows.HistogramRow{
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 2},
		}
		assert.Equal(t, want, got.Histogram)
	})

	t.Run("best_scope", func(t *testing.T) {
		raw := dataStr(t, r.showPipeline("*", ribPipe("best", "histogram")))
		var got ribrows.Histogram
		require.NoError(t, json.Unmarshal([]byte(raw), &got))
		require.NotEmpty(t, got.Histogram)
		// Every IPv4 unicast prefix has one recorded winner, so /16 has 1 and /24 has 2.
		byKey := make(map[family.Family][]ribrows.HistogramRow)
		for _, row := range got.Histogram {
			byKey[row.Family] = append(byKey[row.Family], row)
		}
		assert.Equal(t, []ribrows.HistogramRow{
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(16), Prefixes: 1},
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 2},
		}, byKey[family.IPv4Unicast])
		assert.Equal(t, []ribrows.HistogramRow{
			{Family: vpnv4Family, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 1},
		}, byKey[vpnv4Family])
		assert.Equal(t, []ribrows.HistogramRow{
			{Family: evpnFamily, PrefixLength: ribrows.PrefixLength{}, Prefixes: 1},
		}, byKey[evpnFamily])
	})

	t.Run("empty_rib", func(t *testing.T) {
		empty := newTestRIBManager(t)
		raw := dataStr(t, empty.showPipeline("*", ribPipe("histogram")))
		assert.JSONEq(t, `{"histogram":[]}`, raw)
	})
}
