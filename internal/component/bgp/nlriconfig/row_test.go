// Design: docs/architecture/config/syntax.md - NLRI grammar.
package nlriconfig_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	_ "github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
)

// VALIDATES: The lab route has distinct operation and prefix fields in both
// config forms. Repeated rows retain their keys, order and host spelling.
// PREVENTS: Quoting an entire announcement or losing a second family entry.
func TestNLRIConfigRoundTrip(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, line := range []string{"nlri ipv4/unicast add 192.0.2.0/24", "nlri { ipv4/unicast add 192.0.2.0/24; }"} {
		tree, err := config.NewParser(schema).Parse("bgp { update { " + line + " } }")
		require.NoError(t, err)
		update := tree.GetContainer("bgp").GetListOrdered("update")[0].Value
		row := update.GetList("nlri")["ipv4/unicast"]
		op, ok := row.Get("operation")
		require.True(t, ok)
		require.Equal(t, "add", op)
		require.Equal(t, []string{"192.0.2.0/24"}, row.GetSlice("ipv4-prefix"))
		_, opaque := row.Get("content")
		require.False(t, opaque)
		require.Contains(t, config.FormScreen.Serialize(tree, schema), "nlri ipv4/unicast add 192.0.2.0/24")
	}
	tree, err := config.NewParser(schema).Parse("bgp { update { nlri { ipv4/unicast add 192.0.2.1; ipv4/unicast del 192.0.2.2; ipv6/unicast eor; } } }")
	require.NoError(t, err)
	for _, form := range []config.Form{config.FormScreen, config.FormFile} {
		text := form.Serialize(tree, schema)
		require.Contains(t, text, "ipv4/unicast add 192.0.2.1")
		require.Contains(t, text, "ipv4/unicast del 192.0.2.2")
		require.Contains(t, text, "ipv6/unicast eor")
		again, err := config.NewParser(schema).Parse(text)
		require.NoError(t, err)
		require.Equal(t, tree.ToPluginMap(), again.ToPluginMap())
	}
}

// VALIDATES: An NLRI needs named data or individual compact arguments.
func TestNLRIRejectsOpaqueRoute(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, body := range []string{`"add 192.0.2.0/24"`, `{ content "add 192.0.2.0/24"; }`} {
		_, err := config.NewParser(schema).Parse("bgp { update { nlri ipv4/unicast " + body + " } }")
		require.Error(t, err, body)
	}
}
