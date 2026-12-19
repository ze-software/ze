// Design: docs/architecture/config/syntax.md -- prefix families in update blocks

package bgpconfig

import (
	"net/netip"
	"testing"

	"github.com/stretchr/testify/require"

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
	row := config.NewTree()
	row.SetLeafListMembers("ipv4-prefix", []string{"192.0.2.0/24"})
	update := config.NewTree()
	update.AddListEntry("nlri", "ipv4/unicast", row)

	_, err := extractRoutesFromUpdateBlock(update)
	require.ErrorContains(t, err, "operation")

	row.Set("operation", "add")
	routes, err := extractRoutesFromUpdateBlock(update)
	require.NoError(t, err)
	require.Len(t, routes.StaticRoutes, 1)
	require.Equal(t, netip.MustParsePrefix("192.0.2.0/24"), routes.StaticRoutes[0].Prefix)

	row.Set("operation", "del")
	row.SetLeafListMembers("ipv4-prefix", []string{"2001:db8::/32"})
	_, err = extractRoutesFromUpdateBlock(update)
	require.ErrorContains(t, err, "ipv4/unicast")
}
