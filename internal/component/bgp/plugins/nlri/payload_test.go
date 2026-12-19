//go:build ze_bgp

// Design: docs/architecture/config/syntax.md -- NLRI fields in compact family rows.
package nlri_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/flowspec"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mup"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mvpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/srpolicy"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpls"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: The family plugin stores real leaves and the printer reconstructs the
// compact row, including lists of match terms and ordered policy segments.
// PREVENTS: A correct-looking line that hides an opaque operation and payload.
func TestFamilyPayloadRoundTrip(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, tc := range []struct {
		name, row, field, want string
	}{
		{"evpn", "l2vpn/evpn add mac-ip rd 65000:1 mac 02:00:00:00:00:01 label 80", "mac", "02:00:00:00:00:01"},
		{"evpn", "l2vpn/evpn add mac-ip rd 65000:1 mac 02:00:00:00:00:01", "route-type", "mac-ip"},
		{"vpls", "l2vpn/vpls rd 65000:1 add ve-id 5 label-base 10702 ve-block-offset 1 ve-block-size 8", "ve-id", "5"},
		{"vpls", "l2vpn/vpls rd 65000:2 add ve-id 1 ve-block-offset 0 ve-block-size 8 label-base 100", "ve-id", "1"},
		{"mup", "ipv4/mup add mup-isd 192.0.2.0/24 rd 65000:3", "prefix", "192.0.2.0/24"},
		{"mvpn", "ipv4/mvpn add source-ad source 192.0.2.1 group 239.0.0.1 rd 65000:4", "group", "239.0.0.1"},
		{"flowspec", "ipv4/flow-vpn rd 65000:5 add destination-ipv4 192.0.2.0/24 port [ 80 443 ]", "destination-ipv4", "192.0.2.0/24"},
		{"sr-policy", "ipv6/sr-policy add distinguisher 1 color 42 endpoint 2001:db8::1 segment-list weight 1 segment type-a mpls 16001 segment type-b srv6 2001:db8::2 endpoint-behavior 1 32 16 16 0 segment-list segment type-a mpls 16002", "color", "42"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := "bgp { peer test { update { nlri { " + tc.row + "; } } } }"
			tree, err := config.NewParser(schema).Parse(input)
			require.NoError(t, err)
			peer := tree.GetContainer("bgp").GetList("peer")["test"]
			updates := peer.GetListOrdered("update")
			require.Len(t, updates, 1)
			rows := updates[0].Value.GetListOrdered("nlri")
			require.Len(t, rows, 1)
			entry := rows[0].Value
			_, opaque := entry.Get("content")
			require.False(t, opaque)
			payload := entry.GetContainer(tc.name)
			require.NotNil(t, payload)
			got, ok := payload.Get(tc.field)
			require.True(t, ok)
			require.Equal(t, tc.want, got)
			switch tc.name {
			case "flowspec":
				require.Equal(t, []string{"80", "443"}, payload.GetSlice("port"))
			case "sr-policy":
				lists := payload.GetListOrdered("segment-list")
				require.Len(t, lists, 2)
				segments := lists[0].Value.GetListOrdered("segment")
				require.Len(t, segments, 2)
				sid, found := segments[1].Value.Get("srv6")
				require.True(t, found)
				require.Equal(t, "2001:db8::2", sid)
			}
			output := config.Serialize(tree, schema)
			require.Contains(t, output, tc.row)
			reloaded, err := config.NewParser(schema).Parse(output)
			require.NoError(t, err)
			require.Equal(t, output, config.Serialize(reloaded, schema))
		})
	}
}

// VALIDATES: The compact parser rejects unknown, repeated scalar and incomplete
// fields before it can turn them into a different, publishable record.
func TestFamilyPayloadRejectsLoss(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, row := range []string{
		"l2vpn/evpn add mac-ip rd 65000:1 mac 02:00:00:00:00:01 laebl 80",
		"l2vpn/vpls rd 65000:2 add ve-id 1 ve-id 2",
		"l2vpn/vpls rd 65000:2 add ve-id 1 endpoint 2",
		"ipv4/mup add mup-isd",
		"ipv4/mvpn add source-ad source 192.0.2.1 group",
		"ipv4/flow add port [ ]",
		"ipv6/sr-policy add distinguisher 1 color 42 endpoint 2001:db8::1 segment-list segment type-b srv6 2001:db8::2 endpoint-behavior 1 32",
	} {
		t.Run(row, func(t *testing.T) {
			input := "bgp { peer test { update { nlri { " + row + "; } } } }"
			_, err := config.NewParser(schema).Parse(input)
			require.Error(t, err)
		})
	}
}

// VALIDATES: Pre-operation rd works for positional-route-type families (evpn,
// mup, mvpn) while sr-policy rejects rd before add.
// PREVENTS: splitOperation placing rd at index 0 where the route type belongs.
func TestFamilyPreOperationRD(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, tc := range []struct {
		name, row, routeType, rd string
	}{
		{"evpn", "l2vpn/evpn rd 65000:1 add mac-ip mac 02:00:00:00:00:01 label 80", "mac-ip", "65000:1"},
		{"mup", "ipv4/mup rd 65000:1 add mup-isd 192.0.2.0/24", "mup-isd", "65000:1"},
		{"mvpn", "ipv4/mvpn rd 65000:1 add source-ad source 192.0.2.1 group 239.0.0.1", "source-ad", "65000:1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + tc.row + "; } } } }")
			require.NoError(t, err)
			rows := tree.GetContainer("bgp").GetList("peer")["test"].GetListOrdered("update")[0].Value.GetListOrdered("nlri")
			require.Len(t, rows, 1)
			payload := rows[0].Value.GetContainer(tc.name)
			require.NotNil(t, payload)
			gotType, ok := payload.Get("route-type")
			require.True(t, ok)
			require.Equal(t, tc.routeType, gotType)
			gotRD, ok := payload.Get("rd")
			require.True(t, ok)
			require.Equal(t, tc.rd, gotRD)
			serialized := config.Serialize(tree, schema)
			reloaded, err := config.NewParser(schema).Parse(serialized)
			require.NoError(t, err)
			require.Equal(t, serialized, config.Serialize(reloaded, schema))
		})
	}
	_, err = config.NewParser(schema).Parse("bgp { peer test { update { nlri { ipv6/sr-policy rd 65000:1 add distinguisher 1 color 42 endpoint 2001:db8::1 segment-list segment type-a mpls 16001; } } } }")
	require.Error(t, err)
}

// VALIDATES: Typed RDs (0:65000:100, 2:65536:1, 1:192.0.2.1:100) and RFC 5396
// asdot RDs (1.10:5) pass YANG validation on plugin NLRI rd leaves.
// PREVENTS: YANG route-distinguisher pattern rejecting valid ParseRDString forms.
func TestFamilyTypedAndAsdotRD(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, rd := range []string{"0:65000:100", "2:65536:1", "1:192.0.2.1:100", "1.10:5", "2:1.10:5"} {
		t.Run(rd, func(t *testing.T) {
			row := "l2vpn/evpn add mac-ip rd " + rd + " mac 02:00:00:00:00:01"
			tree, err := config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + row + "; } } } }")
			require.NoError(t, err)
			rows := tree.GetContainer("bgp").GetList("peer")["test"].GetListOrdered("update")[0].Value.GetListOrdered("nlri")
			got, ok := rows[0].Value.GetContainer("evpn").Get("rd")
			require.True(t, ok)
			require.Equal(t, rd, got)
		})
	}
}

// VALIDATES: FlowSpec enforces RD presence/absence and IPv4/IPv6 leaf matching
// for all four families in both compact and named-block forms.
// PREVENTS: Global flow accepting rd, flow-vpn omitting rd, or cross-AFI leaves.
func TestFlowSpecEnforcesRDAndAFI(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		row  string
		want string
	}{
		{"ipv4/flow with rd", "ipv4/flow rd 65000:1 add source-ipv4 10.0.0.1/32", "rd"},
		{"ipv6/flow with rd", "ipv6/flow rd 65000:1 add source-ipv6 2001:db8::/32", "rd"},
		{"ipv4/flow-vpn without rd", "ipv4/flow-vpn add source-ipv4 10.0.0.1/32", "requires rd"},
		{"ipv6/flow-vpn without rd", "ipv6/flow-vpn add source-ipv6 2001:db8::/32", "requires rd"},
		{"ipv4/flow with destination-ipv6", "ipv4/flow add destination-ipv6 2001:db8::/32", "IPv6"},
		{"ipv4/flow with next-header", "ipv4/flow add next-header =tcp", "IPv6"},
		{"ipv4/flow with traffic-class", "ipv4/flow add traffic-class =46", "IPv6"},
		{"ipv4/flow with flow-label", "ipv4/flow add flow-label =1", "IPv6"},
		{"ipv6/flow with destination-ipv4", "ipv6/flow add destination-ipv4 10.0.0.0/24", "IPv4"},
		{"ipv6/flow with protocol", "ipv6/flow add protocol =tcp", "IPv4"},
		{"ipv6/flow with dscp", "ipv6/flow add dscp =46", "IPv4"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + tc.row + "; } } } }")
			require.Error(t, err)
			require.ErrorContains(t, err, tc.want)
		})
	}
	t.Run("ipv6/flow rejects multi-element protocol after plugin map round-trip", func(t *testing.T) {
		entry := config.NewTree()
		entry.Set("operation", "add")
		fs := config.NewTree()
		fs.AppendValue("protocol", "=tcp")
		fs.AppendValue("protocol", "=udp")
		entry.SetContainer("flowspec", fs)
		raw, err := json.Marshal(entry.ToPluginMap())
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		rt, err := config.TreeFromPluginMap(decoded)
		require.NoError(t, err)
		_, err = nlriconfig.Read("ipv6/flow", rt)
		require.ErrorContains(t, err, "IPv4")
	})
	t.Run("ipv4/flow-vpn rejects empty port leaf-list after plugin map round-trip", func(t *testing.T) {
		entry := config.NewTree()
		entry.Set("operation", "add")
		fs := config.NewTree()
		fs.Set("rd", "65000:5")
		fs.KeepEmptyList("port")
		entry.SetContainer("flowspec", fs)
		raw, err := json.Marshal(entry.ToPluginMap())
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		rt, err := config.TreeFromPluginMap(decoded)
		require.NoError(t, err)
		_, err = nlriconfig.Read("ipv4/flow-vpn", rt)
		require.Error(t, err)
	})
}

// VALIDATES: SR-Policy rejects conflicting BSIDs and bare YANG BSID leaf names
// in compact syntax.
// PREVENTS: Ambiguous BSID sub-TLVs or bypassing binding-sid validation.
func TestSRPolicyBindingSIDRules(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, tc := range []struct {
		name string
		row  string
		want string
	}{
		{"raw binding-label", "ipv4/sr-policy add distinguisher 1 color 42 endpoint 10.0.0.1 binding-label 100", "binding-sid"},
		{"raw binding-address", "ipv6/sr-policy add distinguisher 1 color 42 endpoint 2001:db8::1 binding-address 2001:db8::b5", "binding-sid"},
		{"raw binding-null", "ipv4/sr-policy add distinguisher 1 color 42 endpoint 10.0.0.1 binding-null true", "binding-sid"},
		{"conflicting mpls and null", "ipv4/sr-policy add distinguisher 1 color 42 endpoint 10.0.0.1 binding-sid mpls 100 binding-sid null", "at most one binding-sid"},
		{"conflicting mpls and srv6", "ipv6/sr-policy add distinguisher 1 color 42 endpoint 2001:db8::1 binding-sid mpls 100 binding-sid srv6 2001:db8::b5", "at most one binding-sid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + tc.row + "; } } } }")
			require.Error(t, err)
			require.ErrorContains(t, err, tc.want)
		})
	}

	// Conflicting BSIDs in a named-field tree are also refused by formatPayload.
	entry := config.NewTree()
	entry.Set("operation", "add")
	srp := config.NewTree()
	srp.Set("distinguisher", "1")
	srp.Set("color", "42")
	srp.Set("endpoint", "2001:db8::1")
	srp.Set("binding-label", "100")
	srp.Set("binding-address", "2001:db8::b5")
	entry.SetContainer("sr-policy", srp)
	_, err = nlriconfig.Read("ipv6/sr-policy", entry)
	require.ErrorContains(t, err, "at most one binding-sid")
}

// VALIDATES: SR-Policy type-b srv6 rejects IPv4, IPv4-mapped IPv6, and zoned
// IPv6 addresses.
// PREVENTS: Non-IPv6 addresses encoded as 16-octet SRv6 SIDs.
func TestSRPolicyTypeBSRv6RejectsNonIPv6(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, sid := range []string{"192.0.2.1", "::ffff:192.0.2.1", "fe80::1%eth0"} {
		t.Run(sid, func(t *testing.T) {
			row := "ipv6/sr-policy add distinguisher 1 color 42 endpoint 2001:db8::1 segment-list segment type-b srv6 " + sid
			_, err := config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + row + "; } } } }")
			require.Error(t, err)
		})
	}
}

// VALIDATES: MVPN rejects specifying both source and rp in one route.
// PREVENTS: Silent overwrite when both source and rp are set.
func TestMVPNRejectsSourceAndRPConflict(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	row := "ipv4/mvpn add source-ad source 192.0.2.1 rp 192.0.2.2 group 239.0.0.1 rd 65000:1"
	_, err = config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + row + "; } } } }")
	require.ErrorContains(t, err, "source and rp")

	entry := config.NewTree()
	entry.Set("operation", "add")
	mvpnTree := config.NewTree()
	mvpnTree.Set("route-type", "source-ad")
	mvpnTree.Set("source", "192.0.2.1")
	mvpnTree.Set("rp", "192.0.2.2")
	mvpnTree.Set("group", "239.0.0.1")
	mvpnTree.Set("rd", "65000:1")
	entry.SetContainer("mvpn", mvpnTree)
	_, err = nlriconfig.Read("ipv4/mvpn", entry)
	require.ErrorContains(t, err, "source and rp")
}

// VALIDATES: VPLS label-base and EVPN label/label2 enforce the 20-bit MPLS
// label range (0..1048575) at YANG parse time.
// PREVENTS: Out-of-range labels passing schema validation.
func TestVPLSAndEVPNRejectOutOfRangeLabel(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, row := range []string{
		"l2vpn/vpls rd 65000:1 add ve-id 5 ve-block-offset 1 ve-block-size 8 label-base 1048576",
		"l2vpn/evpn add mac-ip rd 65000:1 mac 02:00:00:00:00:01 label 1048576",
		"l2vpn/evpn add mac-ip rd 65000:1 mac 02:00:00:00:00:01 label 100 label2 1048576",
	} {
		t.Run(row, func(t *testing.T) {
			_, err := config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + row + "; } } } }")
			require.Error(t, err)
		})
	}
}

// VALIDATES: mup and sr-policy formatPayload fail closed on unknown leaves,
// containers, and lists at every schema level.
// PREVENTS: Unknown children silently dropped during serialization or loading.
func TestMUPAndSRPolicyFormatRejectsUnknownChildren(t *testing.T) {
	t.Run("mup unknown leaf", func(t *testing.T) {
		entry := config.NewTree()
		entry.Set("operation", "add")
		mupTree := config.NewTree()
		mupTree.Set("route-type", "mup-isd")
		mupTree.Set("prefix", "192.0.2.0/24")
		mupTree.Set("bogus", "1")
		entry.SetContainer("mup", mupTree)
		_, err := nlriconfig.Read("ipv4/mup", entry)
		require.ErrorContains(t, err, "bogus")
	})
	t.Run("mup unexpected container", func(t *testing.T) {
		entry := config.NewTree()
		entry.Set("operation", "add")
		mupTree := config.NewTree()
		mupTree.Set("route-type", "mup-isd")
		mupTree.Set("prefix", "192.0.2.0/24")
		mupTree.SetContainer("extra", config.NewTree())
		entry.SetContainer("mup", mupTree)
		_, err := nlriconfig.Read("ipv4/mup", entry)
		require.ErrorContains(t, err, "extra")
	})
	t.Run("sr-policy unknown leaf", func(t *testing.T) {
		entry := config.NewTree()
		entry.Set("operation", "add")
		srp := config.NewTree()
		srp.Set("distinguisher", "1")
		srp.Set("color", "42")
		srp.Set("endpoint", "2001:db8::1")
		srp.Set("bogus", "1")
		entry.SetContainer("sr-policy", srp)
		_, err := nlriconfig.Read("ipv6/sr-policy", entry)
		require.ErrorContains(t, err, "bogus")
	})
	t.Run("sr-policy unknown segment-list leaf", func(t *testing.T) {
		entry := config.NewTree()
		entry.Set("operation", "add")
		srp := config.NewTree()
		srp.Set("distinguisher", "1")
		srp.Set("color", "42")
		srp.Set("endpoint", "2001:db8::1")
		segList := config.NewTree()
		segList.Set("bogus-list-field", "1")
		seg := config.NewTree()
		seg.Set("mpls", "16001")
		segList.AddListEntry("segment", "1", seg)
		srp.AddListEntry("segment-list", "1", segList)
		entry.SetContainer("sr-policy", srp)
		_, err := nlriconfig.Read("ipv6/sr-policy", entry)
		require.ErrorContains(t, err, "bogus-list-field")
	})
	t.Run("sr-policy unknown segment leaf", func(t *testing.T) {
		entry := config.NewTree()
		entry.Set("operation", "add")
		srp := config.NewTree()
		srp.Set("distinguisher", "1")
		srp.Set("color", "42")
		srp.Set("endpoint", "2001:db8::1")
		segList := config.NewTree()
		seg := config.NewTree()
		seg.Set("mpls", "16001")
		seg.Set("bogus-seg-field", "1")
		segList.AddListEntry("segment", "1", seg)
		srp.AddListEntry("segment-list", "1", segList)
		entry.SetContainer("sr-policy", srp)
		_, err := nlriconfig.Read("ipv6/sr-policy", entry)
		require.ErrorContains(t, err, "bogus-seg-field")
	})
}

func containsTokenSeq(haystack, needle []string) bool {
	if len(needle) == 0 || len(needle) > len(haystack) {
		return false
	}
	for i := 0; i <= len(haystack)-len(needle); i++ {
		if slices.Equal(haystack[i:i+len(needle)], needle) {
			return true
		}
	}
	return false
}

// VALIDATES: All six NLRI family plugins read back cleanly through
// nlriconfig.Read after a ToPluginMap, JSON, and TreeFromPluginMap round-trip,
// preserving scalar leaves, ordered lists, and multi-element leaf-lists.
// PREVENTS: Plugin reload regressions from TreeFromPluginMap dual-view entries
// or dropped FlowSpec multi-element match criteria.
func TestAllPluginFamiliesReadAfterPluginMapRoundTrip(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, tc := range []struct {
		name     string
		family   string
		row      string
		wantSeqs [][]string
	}{
		{
			name:   "evpn",
			family: "l2vpn/evpn",
			row:    "l2vpn/evpn add mac-ip rd 65000:1 mac 02:00:00:00:00:01 label 80",
			wantSeqs: [][]string{
				{"mac-ip"},
				{"rd", "65000:1"},
				{"mac", "02:00:00:00:00:01"},
				{"label", "80"},
			},
		},
		{
			name:   "flowspec/ipv4-flow",
			family: "ipv4/flow",
			row:    "ipv4/flow add destination-ipv4 192.0.2.0/24 port [ =80 =443 ]",
			wantSeqs: [][]string{
				{"destination-ipv4", "192.0.2.0/24"},
				{"port", "[", "=80", "=443", "]"},
			},
		},
		{
			name:   "flowspec/port-only",
			family: "ipv4/flow",
			row:    "ipv4/flow add port [ =80 =443 ]",
			wantSeqs: [][]string{
				{"port", "[", "=80", "=443", "]"},
			},
		},
		{
			name:   "flowspec/ipv4-flow-vpn",
			family: "ipv4/flow-vpn",
			row:    "ipv4/flow-vpn rd 65000:5 add destination-ipv4 192.0.2.0/24 port [ =80 =443 ]",
			wantSeqs: [][]string{
				{"rd", "65000:5", "add"},
				{"destination-ipv4", "192.0.2.0/24"},
				{"port", "[", "=80", "=443", "]"},
			},
		},
		{
			name:   "mup",
			family: "ipv4/mup",
			row:    "ipv4/mup add mup-isd 192.0.2.0/24 rd 65000:3",
			wantSeqs: [][]string{
				{"mup-isd", "192.0.2.0/24"},
				{"rd", "65000:3"},
			},
		},
		{
			name:   "mvpn",
			family: "ipv4/mvpn",
			row:    "ipv4/mvpn add source-ad source 192.0.2.1 group 239.0.0.1 rd 65000:4",
			wantSeqs: [][]string{
				{"source-ad"},
				{"source", "192.0.2.1"},
				{"group", "239.0.0.1"},
				{"rd", "65000:4"},
			},
		},
		{
			name:   "srpolicy",
			family: "ipv4/sr-policy",
			row:    "ipv4/sr-policy add distinguisher 1 color 42 endpoint 192.0.2.1 binding-sid mpls 100 segment-list weight 1 segment type-a mpls 16001 segment-list segment type-a mpls 16002",
			wantSeqs: [][]string{
				{"distinguisher", "1"},
				{"color", "42"},
				{"endpoint", "192.0.2.1"},
				{"binding-sid", "mpls", "100"},
				{"segment-list", "weight", "1", "segment", "type-a", "mpls", "16001"},
				{"segment-list", "segment", "type-a", "mpls", "16002"},
			},
		},
		{
			name:   "vpls",
			family: "l2vpn/vpls",
			row:    "l2vpn/vpls rd 65000:1 add ve-id 5 label-base 10702 ve-block-offset 1 ve-block-size 8",
			wantSeqs: [][]string{
				{"rd", "65000:1", "add"},
				{"ve-id", "5"},
				{"label-base", "10702"},
				{"ve-block-offset", "1"},
				{"ve-block-size", "8"},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse("bgp { peer test { update { nlri { " + tc.row + "; } } } }")
			require.NoError(t, err)
			rows := tree.GetContainer("bgp").GetList("peer")["test"].GetListOrdered("update")[0].Value.GetListOrdered("nlri")
			require.Len(t, rows, 1)

			raw, err := json.Marshal(rows[0].Value.ToPluginMap())
			require.NoError(t, err)
			var decoded map[string]any
			require.NoError(t, json.Unmarshal(raw, &decoded))
			roundTripped, err := config.TreeFromPluginMap(decoded)
			require.NoError(t, err)

			route, err := nlriconfig.Read(tc.family, roundTripped)
			require.NoError(t, err)
			require.Equal(t, "add", route.Operation)
			for _, seq := range tc.wantSeqs {
				require.True(t, containsTokenSeq(route.Payload, seq), "payload %v missing sequence %v", route.Payload, seq)
			}
		})
	}
}
