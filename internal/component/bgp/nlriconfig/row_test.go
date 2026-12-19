// Design: docs/architecture/config/syntax.md -- NLRI grammar.
package nlriconfig_test

import (
	"encoding/json"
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

// VALIDATES: CheckChildren and Fields.Format accept trees round-tripped through
// ToPluginMap, JSON, and TreeFromPluginMap, preserving scalar leaves,
// multi-element leaf-lists, keyed lists, and containers of sub-containers while
// still refusing genuinely invalid shapes.
// PREVENTS: False rejections of TreeFromPluginMap dual-view entries and silent
// loss of multi-element leaf-lists during formatting.
func TestNLRIConfigReadSurvivesPluginMapRoundTrip(t *testing.T) {
	node := &model.Node{
		Name: "sample",
		Kind: model.NodeContainer,
		Children: []*model.Node{
			{Name: "rd", Kind: model.NodeLeaf},
			{Name: "ports", Kind: model.NodeLeafList},
			{
				Name: "items",
				Kind: model.NodeList,
				Children: []*model.Node{
					{Name: "k", Kind: model.NodeLeaf},
				},
			},
			{
				Name: "meta",
				Kind: model.NodeContainer,
				Children: []*model.Node{
					{
						Name: "a",
						Kind: model.NodeContainer,
						Children: []*model.Node{
							{Name: "k", Kind: model.NodeLeaf},
						},
					},
					{
						Name: "b",
						Kind: model.NodeContainer,
						Children: []*model.Node{
							{Name: "k", Kind: model.NodeLeaf},
						},
					},
				},
			},
		},
	}
	fields := nlriconfig.Fields{Node: node, Brackets: true}

	t.Run("accepts dual views and preserves multi-element leaf-list", func(t *testing.T) {
		orig := config.NewTree()
		orig.Set("rd", "65000:1")
		orig.AppendValue("ports", "=80")
		orig.AppendValue("ports", "=443")

		item1 := config.NewTree()
		item1.Set("k", "v1")
		item2 := config.NewTree()
		item2.Set("k", "v2")
		orig.AddListEntry("items", "1", item1)
		orig.AddListEntry("items", "2", item2)

		meta := config.NewTree()
		subA := config.NewTree()
		subA.Set("k", "1")
		subB := config.NewTree()
		subB.Set("k", "2")
		meta.SetContainer("a", subA)
		meta.SetContainer("b", subB)
		orig.SetContainer("meta", meta)

		raw, err := json.Marshal(orig.ToPluginMap())
		require.NoError(t, err)
		var decoded map[string]any
		require.NoError(t, json.Unmarshal(raw, &decoded))
		roundTripped, err := config.TreeFromPluginMap(decoded)
		require.NoError(t, err)

		// Confirm TreeFromPluginMap produced the dual-view shapes under test.
		require.Contains(t, roundTripped.Values(), "rd")
		require.Contains(t, roundTripped.MultiValueNames(), "rd")
		require.NotContains(t, roundTripped.Values(), "ports")
		require.Contains(t, roundTripped.MultiValueNames(), "ports")
		require.Contains(t, roundTripped.ContainerNames(), "items")
		require.Contains(t, roundTripped.ListNames(), "items")
		require.Contains(t, roundTripped.ContainerNames(), "meta")
		require.Contains(t, roundTripped.ListNames(), "meta")

		require.NoError(t, nlriconfig.CheckChildren(roundTripped, node))
		words, err := fields.Format(roundTripped)
		require.NoError(t, err)
		require.Equal(t, []string{"rd", "65000:1", "ports", "[", "=80", "=443", "]"}, words)
	})

	t.Run("rejects unknown leaf", func(t *testing.T) {
		bad := config.NewTree()
		bad.Set("bogus", "1")
		require.ErrorContains(t, nlriconfig.CheckChildren(bad, node), "bogus")
	})

	t.Run("rejects multi-value scalar leaf", func(t *testing.T) {
		bad := config.NewTree()
		bad.AppendValue("rd", "65000:1")
		bad.AppendValue("rd", "65000:2")
		require.ErrorContains(t, nlriconfig.CheckChildren(bad, node), "rd")
	})

	t.Run("rejects mismatched scalar and singleton multi-value leaf", func(t *testing.T) {
		bad := config.NewTree()
		bad.Set("rd", "65000:1")
		bad.AppendValue("rd", "65000:2")
		require.ErrorContains(t, nlriconfig.CheckChildren(bad, node), "rd")
	})

	t.Run("rejects unknown multi-value name", func(t *testing.T) {
		bad := config.NewTree()
		bad.AppendValue("bogus", "1")
		require.ErrorContains(t, nlriconfig.CheckChildren(bad, node), "bogus")
	})

	t.Run("rejects list entry on unknown or leaf name", func(t *testing.T) {
		for _, key := range []string{"bogus", "rd"} {
			bad := config.NewTree()
			entry := config.NewTree()
			entry.Set("k", "1")
			bad.AddListEntry(key, "1", entry)
			require.ErrorContains(t, nlriconfig.CheckChildren(bad, node), key)
		}
	})

	t.Run("rejects container on leaf name", func(t *testing.T) {
		bad := config.NewTree()
		child := config.NewTree()
		child.Set("k", "1")
		bad.SetContainer("rd", child)
		require.ErrorContains(t, nlriconfig.CheckChildren(bad, node), "rd")
	})

	t.Run("rejects empty container on list name", func(t *testing.T) {
		bad := config.NewTree()
		bad.SetContainer("items", config.NewTree())
		require.ErrorContains(t, nlriconfig.CheckChildren(bad, node), "items")
	})
}
