// Design: docs/architecture/rib/unified-locrib.md — injected protocol RIB shared | limit keys and views.
// Related: rib_inject.go — showProtocolPipeline and parseProtocolOperations.
// Related: rib_pipeline.go — showPipeline, protocolInboundSource, and shared narrowing predicates.
// Related: rib_commands.go — cmdShowRIB protocol argument handling for internal callers.

package rib

import (
	"encoding/json"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/rib/ribrows"
)

// bmpIPv4Update builds a valid BGP UPDATE body announcing one IPv4 unicast
// prefix with ORIGIN IGP, four-octet AS_PATH [65001, 65002], and nextHop.
func bmpIPv4Update(nextHop [4]byte, prefixLen byte, prefixBytes ...byte) []byte {
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xFD, 0xE9, 0x00, 0x00, 0xFD, 0xEA, // AS_PATH = [65001, 65002]
		0x40, 0x03, 0x04, nextHop[0], nextHop[1], nextHop[2], nextHop[3], // NEXT_HOP
	}
	buf := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))}
	buf = append(buf, attrs...)
	buf = append(buf, prefixLen)
	return append(buf, prefixBytes...)
}

// bmpIPv6Update builds a valid BGP UPDATE body announcing one IPv6 unicast
// prefix via MP_REACH_NLRI (AFI 2, SAFI 1) with ORIGIN IGP, four-octet
// AS_PATH [65001, 65002], and nextHop.
func bmpIPv6Update(nextHop netip.Addr, prefixLen byte, prefixBytes ...byte) []byte {
	nh := nextHop.As16()
	mpReach := make([]byte, 0, 5+16+1+len(prefixBytes))
	mpReach = append(mpReach, 0x00, 0x02, 0x01, 16) // AFI 2 (IPv6), SAFI 1 (unicast), NH len 16
	mpReach = append(mpReach, nh[:]...)
	mpReach = append(mpReach, 0x00, prefixLen) // Reserved + prefix length
	mpReach = append(mpReach, prefixBytes...)

	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN = IGP
		0x40, 0x02, 0x0a, 0x02, 0x02, 0x00, 0x00, 0xFD, 0xE9, 0x00, 0x00, 0xFD, 0xEA, // AS_PATH = [65001, 65002]
	}
	attrs = append(attrs, 0x80, 0x0e, byte(len(mpReach))) // MP_REACH_NLRI
	attrs = append(attrs, mpReach...)

	buf := []byte{0x00, 0x00, byte(len(attrs) >> 8), byte(len(attrs))}
	return append(buf, attrs...)
}

// newBMPProtocolFixture seeds a BMP protocol RIB with four IPv4 prefixes and
// one IPv6 prefix across two composite BMP peers so every shared | limit key
// and every shared view has both matching and non-matching routes.
func newBMPProtocolFixture(t *testing.T) *RIBManager {
	t.Helper()

	r := newTestRIBManager(t)
	nh1 := [4]byte{192, 0, 2, 1}
	nh2 := [4]byte{192, 0, 2, 2}
	nh6 := netip.MustParseAddr("2001:db8::1")

	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.10", bmpIPv4Update(nh1, 8, 10)))
	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.10", bmpIPv4Update(nh1, 16, 10, 1)))
	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.10", bmpIPv6Update(nh6, 32, 0x20, 0x01, 0x0d, 0xb8)))
	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.20", bmpIPv4Update(nh2, 24, 10, 1, 2)))
	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.20", bmpIPv4Update(nh2, 24, 198, 51, 100)))
	return r
}

// protocolRoutePrefixes runs request bgp rib query-routes with `| limit protocol bmp`
// followed by extra words and returns the prefixes in the resulting routes envelope.
func protocolRoutePrefixes(t *testing.T, r *RIBManager, extra ...string) []string {
	t.Helper()

	words := append([]string{"limit", "protocol", "bmp"}, extra...)
	status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe(words...)...)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var doc struct {
		Routes []struct {
			Prefix string `json:"prefix"`
		} `json:"routes"`
	}
	require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &doc))
	out := make([]string, len(doc.Routes))
	for i, row := range doc.Routes {
		out[i] = row.Prefix
	}
	return out
}

// TestProtocolPipelineSharedLimitKeys proves an injected protocol RIB accepts
// every shared `| limit` key of show rib (`prefix`, `longest-match`, `exact`,
// `covering`, `longer`, `next-hop`, `family`, `table`, `table-id`) with the
// documented semantics, and that `request bgp rib query-routes` declares `| limit` so
// `show bmp | rib` passes the pipe partition.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-17 (C-8) for shared `| limit` keys
// and `show bmp | rib` plumbing.
// PREVENTS: an injected protocol RIB refusing a shared `| limit` key or
// `request bgp rib query-routes | limit protocol bmp` failing pipe validation.
func TestProtocolPipelineSharedLimitKeys(t *testing.T) {
	r := newBMPProtocolFixture(t)

	cases := []struct {
		name  string
		extra []string
		want  []string
	}{
		{"prefix", []string{"limit", "prefix", "10.1."}, []string{"10.1.0.0/16", "10.1.2.0/24"}},
		{"longest-match", []string{"limit", "longest-match", "10.1.2.5"}, []string{"10.1.2.0/24"}},
		{"exact", []string{"limit", "exact", "10.1.0.0/16"}, []string{"10.1.0.0/16"}},
		{"covering", []string{"limit", "covering", "10.1.2.5"}, []string{"10.0.0.0/8", "10.1.0.0/16", "10.1.2.0/24"}},
		{"longer", []string{"limit", "longer", "10.1.0.0/16"}, []string{"10.1.0.0/16", "10.1.2.0/24"}},
		{"next-hop_v4", []string{"limit", "next-hop", "192.0.2.2"}, []string{"10.1.2.0/24", "198.51.100.0/24"}},
		{"next-hop_v6", []string{"limit", "next-hop", "2001:db8::1"}, []string{"2001:db8::/32"}},
		{"family_v6", []string{"limit", "family", "ipv6/unicast"}, []string{"2001:db8::/32"}},
		{"table_matches_no_injected_row", []string{"limit", "table", "default"}, []string{}},
		// VALIDATES: spec-vrf-2 AC-18: a BMP route is in none of Ze's tables.
		// MUTATION: in routeTableIDMatch, answer true for an injected row; both
		// rows below list every BMP route.
		{"main_table_id_matches_no_injected_row", []string{"limit", "table-id", "254"}, []string{}},
		{"other_table_id_matches_no_injected_row", []string{"limit", "table-id", "1001"}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := protocolRoutePrefixes(t, r, tc.extra...)
			assert.ElementsMatch(t, tc.want, got)
		})
	}

	t.Run("query_routes_accepts_protocol_arg_for_show_bmp_rib", func(t *testing.T) {
		status, payload, err := r.handleCommand(cmdShowRIB, "*", []string{"protocol", "bmp"})
		require.NoError(t, err)
		assert.Equal(t, statusDone, status)
		var doc struct {
			Routes []struct {
				Prefix string `json:"prefix"`
			} `json:"routes"`
		}
		require.NoError(t, json.Unmarshal([]byte(dataStr(t, payload)), &doc))
		got := make([]string, len(doc.Routes))
		for i, row := range doc.Routes {
			got[i] = row.Prefix
		}
		assert.ElementsMatch(t, []string{
			"10.0.0.0/8", "10.1.0.0/16", "10.1.2.0/24", "198.51.100.0/24", "2001:db8::/32",
		}, got)

		badStatus, _, badErr := r.handleCommand(cmdShowRIB, "*", []string{"bogus"})
		assert.Equal(t, statusError, badStatus)
		require.Error(t, badErr)
	})
}

// TestProtocolPipelineSharedViews proves an injected protocol RIB answers
// every shared view (`| hidden`, `| ecmp`, `| best`, `| count`, `| status`,
// `| summary`, `| histogram`, `| graph`) on both populated and empty tables,
// while continuing to refuse BGP scope views (`| received`, `| advertised`,
// `| sent-received`, `| candidates`) with a living `show rib <protocol>` fix.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-17 (C-8) for shared views and scope
// refusals on injected protocol RIBs.
// PREVENTS: a protocol RIB refusing a shared view, failing on composite BMP
// peer keys under `| status`, or citing retired `show bgp rib` on refusal.
func TestProtocolPipelineSharedViews(t *testing.T) {
	r := newBMPProtocolFixture(t)

	for _, emptyView := range []string{"hidden", "ecmp", "best"} {
		t.Run("empty_routes_view/"+emptyView, func(t *testing.T) {
			got := protocolRoutePrefixes(t, r, emptyView)
			assert.Empty(t, got)
		})
	}

	t.Run("count", func(t *testing.T) {
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "count")...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)
		assert.JSONEq(t, `{"count":5}`, dataStr(t, data))
	})

	t.Run("status_handles_composite_bmp_peer_keys", func(t *testing.T) {
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "status")...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)

		var parsed map[string]any
		require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &parsed))
		assert.Equal(t, true, parsed["running"])
		assert.Equal(t, float64(2), parsed["peers"])
		assert.Equal(t, float64(5), parsed["routes-in"])
		assert.Equal(t, float64(0), parsed["routes-out"])
		counts, ok := parsed["route-counts"].([]any)
		require.True(t, ok)
		assert.Len(t, counts, 2)
	})

	t.Run("summary", func(t *testing.T) {
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "summary")...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)

		var parsed map[string]any
		require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &parsed))
		assert.Equal(t, true, parsed["running"])
		assert.Equal(t, float64(2), parsed["peers"])
		assert.Equal(t, float64(5), parsed["routes-in"])
		assert.Equal(t, float64(0), parsed["routes-out"])
	})

	t.Run("best_status_counts_zero_on_injected_rib", func(t *testing.T) {
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "best", "status")...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)

		var parsed map[string]any
		require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &parsed))
		assert.Equal(t, float64(0), parsed["peers-with-rib"])
		assert.Equal(t, float64(0), parsed["total-routes"])
	})

	t.Run("histogram", func(t *testing.T) {
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "histogram")...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)

		var got ribrows.Histogram
		require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &got))
		want := []ribrows.HistogramRow{
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(8), Prefixes: 1},
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(16), Prefixes: 1},
			{Family: family.IPv4Unicast, PrefixLength: ribrows.PrefixLengthOf(24), Prefixes: 2},
			{Family: family.IPv6Unicast, PrefixLength: ribrows.PrefixLengthOf(32), Prefixes: 1},
		}
		assert.Equal(t, want, got.Histogram)
	})

	t.Run("graph", func(t *testing.T) {
		status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "graph")...)
		require.NoError(t, err)
		require.Equal(t, statusDone, status)

		var doc struct {
			Graph graphAnswer `json:"graph"`
		}
		require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &doc))
		assert.Len(t, doc.Graph.Nodes, 2)
		assert.Len(t, doc.Graph.Edges, 1)
	})

	t.Run("empty_protocol_rib_views", func(t *testing.T) {
		empty := newTestRIBManager(t)
		for _, tc := range []struct {
			view string
			want string
		}{
			{"totals", `{"totals":[]}`},
			{"histogram", `{"histogram":[]}`},
			{"count", `{"count":0}`},
			{"hidden", `{"routes":[],"routes-total":0,"prefixes-total":0,"routes-selected":0}`},
			{"graph", `{"graph":{"nodes":[],"edges":[]}}`},
		} {
			status, data, err := empty.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", tc.view)...)
			require.NoError(t, err, "view %s", tc.view)
			require.Equal(t, statusDone, status, "view %s", tc.view)
			assert.JSONEq(t, tc.want, dataStr(t, data), "view %s", tc.view)
		}
	})

	for _, scope := range []string{"received", "advertised", "sent-received", "candidates"} {
		t.Run("refuses_scope/"+scope, func(t *testing.T) {
			status, _, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", scope)...)
			assert.Equal(t, statusError, status)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "show rib bmp")
			assert.NotContains(t, err.Error(), "show bgp rib")
		})
	}
}

// TestProtocolPipelineTotalsPerProtocolFamily proves `| limit protocol bmp | totals`
// answers ribrows.Totals with one row per family carrying `protocol: "bmp"`,
// `routes-selected: 0`, and distinct prefix counts across peers.
//
// VALIDATES: spec-show-rib-5-bgp-rib AC-17 (C-8) and AC-19 (C-12) for
// `| totals` on an injected protocol RIB.
// PREVENTS: a protocol RIB refusing `| totals`, labeling rows as "bgp", or
// double-counting one prefix announced by two peers.
func TestProtocolPipelineTotalsPerProtocolFamily(t *testing.T) {
	r := newTestRIBManager(t)
	nh1 := [4]byte{192, 0, 2, 1}
	nh2 := [4]byte{192, 0, 2, 2}
	nh6 := netip.MustParseAddr("2001:db8::1")

	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.10", bmpIPv4Update(nh1, 24, 10, 0, 0)))
	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.20", bmpIPv4Update(nh2, 24, 10, 0, 0)))
	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.20", bmpIPv4Update(nh2, 24, 10, 0, 1)))
	require.NoError(t, r.handleInjectWireRoute("bmp", "router1:192.0.2.10", bmpIPv6Update(nh6, 32, 0x20, 0x01, 0x0d, 0xb8)))

	status, data, err := r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "totals")...)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)

	var got ribrows.Totals
	require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &got))
	want := []ribrows.TotalsRow{
		{Family: family.IPv4Unicast, Protocol: "bmp", RoutesTotal: 3, PrefixesTotal: 2, RoutesSelected: 0},
		{Family: family.IPv6Unicast, Protocol: "bmp", RoutesTotal: 1, PrefixesTotal: 1, RoutesSelected: 0},
	}
	assert.Equal(t, want, got.Totals)

	status, data, err = r.handleCommand(cmdShowRIB, "*", nil, ribPipe("limit", "protocol", "bmp", "limit", "family", "ipv4/unicast", "totals")...)
	require.NoError(t, err)
	require.Equal(t, statusDone, status)
	var narrowed ribrows.Totals
	require.NoError(t, json.Unmarshal([]byte(dataStr(t, data)), &narrowed))
	assert.Equal(t, want[:1], narrowed.Totals)
}
