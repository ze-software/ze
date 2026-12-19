//go:build ze_bgp

// Design: docs/architecture/config/syntax.md -- NLRI fields in compact family rows.
package nlri_test

import (
	"testing"

	"github.com/stretchr/testify/require"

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
