// Design: docs/architecture/config/syntax.md -- prefix families in update blocks

package bgpconfig

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/evpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/flowspec"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mup"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/mvpn"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/srpolicy"
	_ "github.com/ze-software/ze/internal/component/bgp/plugins/nlri/vpls"
	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: The schema and route loader agree on the operation, family and prefix list.
// PREVENTS: A withdrawal becoming a static announcement or brackets being read as prefixes.
func TestNLRIPrefixOperations(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, tc := range []struct {
		line   string
		refuse bool
		want   []string
	}{
		{line: "ipv4/unicast add 2001:db8::/32", refuse: true},
		{line: "ipv6/unicast add 192.0.2.0/24", refuse: true},
		{line: "ipv4/unicast add rd 65000:1 192.0.2.0/24", refuse: true},
		{line: "ipv6/unicast add label 123 2001:db8::/32", refuse: true},
		{line: "ipv4/mpls-label add label 1048576 192.0.2.0/24", refuse: true},
		{line: "ipv4/unicast add", refuse: true},
		{line: "ipv4/unicast del", refuse: true},
		{line: "ipv4/unicast eor 192.0.2.0/24", refuse: true},
		{line: "ipv4/unicast del 192.0.2.0/24"},
		{line: "bogus/thing eor", refuse: true},
		{line: "ipv6/unicast eor"},
		{line: "ipv4/unicast add [ 192.0.2.0/24 198.51.100.0/24 ]", want: []string{"192.0.2.0/24", "198.51.100.0/24"}},
		{line: "ipv6/unicast add 2001:db8::1", want: []string{"2001:db8::1/128"}},
	} {
		t.Run(tc.line, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse("bgp { update { nlri { " + tc.line + "; } } }")
			if tc.refuse {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			routes, err := extractRoutesFromTree(tree.GetContainer("bgp"))
			require.NoError(t, err)
			require.Empty(t, routes.PluginRoutes)
			require.Len(t, routes.StaticRoutes, len(tc.want))
			for i, prefix := range tc.want {
				require.Equal(t, netip.MustParsePrefix(prefix), routes.StaticRoutes[i].Prefix)
			}
		})
	}
}

// VALIDATES: A row assembled from named leaves must pass the same checks
// as a compact row before it can supply a static route.
// PREVENTS: A missing operation or an invalid withdrawal escaping validation
// when the tree reaches the loader without going through the text parser.
func TestNLRIValidateNamedFields(t *testing.T) {
	t.Run("missing operation", func(t *testing.T) {
		row := config.NewTree()
		row.SetLeafListMembers("ipv4-prefix", []string{"192.0.2.0/24"})
		update := config.NewTree()
		update.AddListEntry("nlri", "ipv4/unicast", row)

		_, err := extractRoutesFromUpdateBlock(update)
		require.ErrorContains(t, err, "operation")
	})

	t.Run("valid add", func(t *testing.T) {
		row := config.NewTree()
		row.Set("operation", "add")
		row.SetLeafListMembers("ipv4-prefix", []string{"192.0.2.0/24"})
		update := config.NewTree()
		update.AddListEntry("nlri", "ipv4/unicast", row)

		routes, err := extractRoutesFromUpdateBlock(update)
		require.NoError(t, err)
		require.Len(t, routes.StaticRoutes, 1)
		require.Equal(t, netip.MustParsePrefix("192.0.2.0/24"), routes.StaticRoutes[0].Prefix)
	})

	t.Run("wrong family del", func(t *testing.T) {
		row := config.NewTree()
		row.Set("operation", "del")
		row.SetLeafListMembers("ipv4-prefix", []string{"2001:db8::/32"})
		update := config.NewTree()
		update.AddListEntry("nlri", "ipv4/unicast", row)

		_, err := extractRoutesFromUpdateBlock(update)
		require.ErrorContains(t, err, "ipv4/unicast")
	})
}

// VALIDATES: A plugin-family row assembled from named YANG leaves builds its
// plugin route and rejects missing required fields.
// PREVENTS: Named-leaf plugin routes diverging from compact rows.
func TestNLRIValidateNamedFieldsPluginFamily(t *testing.T) {
	vplsTree := config.NewTree()
	vplsTree.Set("rd", "65000:1")
	vplsTree.Set("ve-id", "5")
	vplsTree.Set("ve-block-offset", "1")
	vplsTree.Set("ve-block-size", "8")
	vplsTree.Set("label-base", "10702")

	row := config.NewTree()
	row.Set("operation", "add")
	row.SetContainer("vpls", vplsTree)

	update := config.NewTree()
	update.AddListEntry("nlri", "l2vpn/vpls", row)

	routes, err := extractRoutesFromUpdateBlock(update)
	require.NoError(t, err)
	require.Len(t, routes.PluginRoutes, 1)
	require.Equal(t, "l2vpn/vpls", routes.PluginRoutes[0].Family)

	noRD := config.NewTree()
	noRD.Set("ve-id", "5")
	badRow := config.NewTree()
	badRow.Set("operation", "add")
	badRow.SetContainer("vpls", noRD)
	badUpdate := config.NewTree()
	badUpdate.AddListEntry("nlri", "l2vpn/vpls", badRow)

	_, err = extractRoutesFromUpdateBlock(badUpdate)
	require.ErrorContains(t, err, "rd required for VPLS")
}

// VALIDATES: Invalid update { nlri ... } blocks in global bgp (with zero peers)
// and in an empty static group are refused during peer population validation.
// PREVENTS: Unattached invalid named-block NLRI entries slipping past validation.
func TestUnattachedUpdateBlockValidated(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name: "zero peers invalid global bgp update",
			input: `
bgp {
    update {
        nlri ipv4/unicast {
            operation add;
        }
    }
}
`,
			want: "ipv4-prefix",
		},
		{
			name: "zero peers invalid empty group update",
			input: `
bgp {
    group empty {
        update {
            nlri ipv4/unicast {
                operation eor;
                ipv4-prefix [ 192.0.2.0/24 ];
            }
        }
    }
}
`,
			want: "eor takes no payload",
		},
		{
			name: "populated peer beside empty group with invalid update",
			input: `
bgp {
    router-id 192.0.2.2;
    session { asn { local 65000; } }
    peer active {
        connection {
            local { ip 192.0.2.2; }
            remote { ip 192.0.2.1; }
        }
        session { asn { remote 65001; } }
    }
    group empty {
        update {
            nlri ipv4/unicast {
                operation add;
            }
        }
    }
}
`,
			want: "ipv4-prefix",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse(tc.input)
			require.NoError(t, err)
			_, _, err = buildPeerPopulations(tree)
			require.ErrorContains(t, err, tc.want)
		})
	}
}

// VALIDATES: Plugin-family del rows are validated symmetrically with add rows
// while valid del rows (even with no attribute block) succeed and originate
// zero routes.
// PREVENTS: Incomplete or wrong-AFI plugin del rows bypassing validation.
func TestPluginFamilyDelValidatedSymmetrically(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)

	invalidCases := []struct {
		name string
		row  string
	}{
		{"vpls del missing rd", "l2vpn/vpls del ve-id 5 ve-block-offset 1 ve-block-size 8 label-base 10702"},
		{"evpn del mac-ip missing mac", "l2vpn/evpn del mac-ip rd 65000:1"},
		{"mvpn del wrong AFI", "ipv6/mvpn del source-ad source 192.0.2.1 group 239.0.0.1 rd 65000:1"},
		{"sr-policy del wrong AFI endpoint", "ipv6/sr-policy del distinguisher 1 color 42 endpoint 10.0.0.1"},
		{"mup del t1st missing teid", "ipv4/mup del mup-t1st 192.0.2.0/24 rd 65000:1"},
	}
	for _, tc := range invalidCases {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse("bgp { update { nlri { " + tc.row + "; } } }")
			require.NoError(t, err)
			_, err = extractRoutesFromTree(tree.GetContainer("bgp"))
			require.Error(t, err)
		})
	}

	validCases := []struct {
		name string
		row  string
	}{
		{"vpls del", "l2vpn/vpls rd 65000:1 del ve-id 5 ve-block-offset 1 ve-block-size 8 label-base 10702"},
		{"evpn del", "l2vpn/evpn del mac-ip rd 65000:1 mac 02:00:00:00:00:01"},
		{"mvpn del", "ipv4/mvpn del source-ad source 192.0.2.1 group 239.0.0.1 rd 65000:1"},
		{"sr-policy del", "ipv6/sr-policy del distinguisher 1 color 42 endpoint 2001:db8::1"},
		{"mup del", "ipv4/mup del mup-isd 192.0.2.0/24 rd 65000:1"},
		{"flowspec del", "ipv4/flow del source-ipv4 10.0.0.1/32"},
	}
	for _, tc := range validCases {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse("bgp { update { nlri { " + tc.row + "; } } }")
			require.NoError(t, err)
			routes, err := extractRoutesFromTree(tree.GetContainer("bgp"))
			require.NoError(t, err)
			require.Empty(t, routes.PluginRoutes)
			require.Empty(t, routes.StaticRoutes)
		})
	}
}
