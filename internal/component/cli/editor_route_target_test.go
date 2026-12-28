// Design: docs/architecture/config/syntax.md -- route-target both commit expansion and metadata cleanup

package cli

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
)

func testEditorRouteTargetSchema() *config.Schema {
	schema := config.NewSchema()
	rtContainer := config.Container(
		config.Field("import", &config.ValueOrArrayNode{Type: config.TypeString}),
		config.Field("export", &config.ValueOrArrayNode{Type: config.TypeString}),
		config.Field("both", &config.ValueOrArrayNode{Type: config.TypeString, Ephemeral: true}),
	)
	instances := config.List(config.TypeString, config.Field("route-target", rtContainer))
	instances.KeyName = "name"
	schema.Define("network", config.Container(config.Field("instance", instances)))
	return schema
}

func TestDropEphemeralRouteTargetBothEntries(t *testing.T) {
	entries := []config.SessionEntry{
		{Path: []string{"network", "instance", "red", "route-target", "both"}},
		{Path: []string{"network", "instance", "red", "route-target", "import"}},
		{Path: []string{"network", "instance", "red", "route-distinguisher"}},
	}
	out := dropEphemeralRouteTargetBothEntries(entries, nil)
	require.Len(t, out, 2)
	assert.Equal(t, config.EditTokens{"network", "instance", "red", "route-target", "import"}, out[0].Path)
	assert.Equal(t, config.EditTokens{"network", "instance", "red", "route-distinguisher"}, out[1].Path)
}

func TestExpandRouteTargetBothOnEditorTree(t *testing.T) {
	tree := config.NewTree()
	inst := config.NewTree()
	rt := inst.GetOrCreateContainer("route-target")
	rt.SetSlice("both", []string{"65000:10", "65770:20"})
	tree.GetOrCreateContainer("network").AddListEntry("instance", "red", inst)

	schema := testEditorRouteTargetSchema()
	e := &Editor{schema: schema}
	changed, err := e.expandRouteTargetBoth(tree)
	require.NoError(t, err)
	assert.True(t, changed)
	assert.Nil(t, rt.GetMultiValues("both"))
	assert.Equal(t, []string{"65000:10", "65770:20"}, rt.GetMultiValues("import"))
	assert.Equal(t, []string{"65000:10", "65770:20"}, rt.GetMultiValues("export"))

	// Schema-driven path detection also drops ephemeral both entries.
	dropped := dropEphemeralRouteTargetBothEntries([]config.SessionEntry{
		{Path: []string{"network", "instance", "red", "route-target", "both"}},
		{Path: []string{"network", "instance", "red", "route-target", "export"}},
	}, schema)
	require.Len(t, dropped, 1)
	assert.Equal(t, "export", dropped[0].Path[len(dropped[0].Path)-1])
}
