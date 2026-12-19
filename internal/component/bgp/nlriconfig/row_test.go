// Design: docs/architecture/config/syntax.md -- NLRI grammar.
package nlriconfig_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/nlriconfig"
	_ "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// VALIDATES: The lab route has distinct operation and prefix fields in both
// inline and block config forms, and folds cleanly on screen.
// PREVENTS: Quoting an entire announcement as one opaque content leaf.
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
}

// VALIDATES: Repeated family rows retain their keys, order, and host spelling
// across FormScreen and FormFile round-trips.
// PREVENTS: Losing a second family entry or mutating del/eor rows on serialization.
func TestNLRIConfigRepeatedRowsRoundTrip(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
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

// VALIDATES: Typed RDs (0:65000:100, 2:65536:1, 1:192.0.2.1:100) and RFC 5396
// asdot RDs (1.10:5) pass YANG validation and nlriconfig parsing, while
// malformed RDs are rejected.
// PREVENTS: YANG route-distinguisher pattern rejecting valid ParseRDString forms.
func TestNLRIConfigTypedAndAsdotRD(t *testing.T) {
	schema, err := config.YANGSchema()
	require.NoError(t, err)
	for _, rd := range []string{"0:65000:100", "2:65536:1", "1:192.0.2.1:100", "1.10:5", "2:1.10:5"} {
		t.Run("valid/"+rd, func(t *testing.T) {
			tree, err := config.NewParser(schema).Parse("bgp { update { nlri { ipv4/mpls-vpn rd " + rd + " add 192.0.2.0/24; } } }")
			require.NoError(t, err)
			row := tree.GetContainer("bgp").GetListOrdered("update")[0].Value.GetList("nlri")["ipv4/mpls-vpn"]
			got, ok := row.Get("rd")
			require.True(t, ok)
			require.Equal(t, rd, got)
		})
	}
	for _, bad := range []string{"3:65000:100", "1:65000:100", "0:192.0.2.1:100", "1.2.3:100", "65000"} {
		t.Run("invalid/"+bad, func(t *testing.T) {
			_, err := config.NewParser(schema).Parse("bgp { update { nlri { ipv4/mpls-vpn rd " + bad + " add 192.0.2.0/24; } } }")
			require.Error(t, err)
		})
	}
}

// VALIDATES: Fields.Format fails closed when a payload tree contains an
// undeclared container or list.
// PREVENTS: Unexpected subtrees being silently dropped during formatting.
func TestNLRIFieldsFormatRejectsUnexpectedContainerAndList(t *testing.T) {
	node := &model.Node{
		Name: "sample",
		Kind: model.NodeContainer,
		Children: []*model.Node{
			{Name: "rd", Kind: model.NodeLeaf},
		},
	}
	fields := nlriconfig.Fields{Node: node}

	withContainer := config.NewTree()
	withContainer.Set("rd", "65000:1")
	withContainer.SetContainer("extra", config.NewTree())
	_, err := fields.Format(withContainer)
	require.ErrorContains(t, err, "extra")

	withList := config.NewTree()
	withList.Set("rd", "65000:1")
	withList.AddListEntry("items", "1", config.NewTree())
	_, err = fields.Format(withList)
	require.ErrorContains(t, err, "items")
}
