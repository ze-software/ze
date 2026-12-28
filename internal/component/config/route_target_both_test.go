// Design: docs/architecture/config/syntax.md -- route-target both expansion tests

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func routeTargetPolicySchema() *Schema {
	schema := NewSchema()

	bothLeaf := &ValueOrArrayNode{
		Type:      TypeString,
		Ephemeral: true,
	}
	rtContainer := Container(
		Field("import", valueOrArray(TypeString)),
		Field("export", valueOrArray(TypeString)),
		Field("both", bothLeaf),
		Field("allow-ce", valueOrArray(TypeString)),
	)

	instances := List(TypeString,
		Field("table", Leaf(TypeUint32)),
		Field("route-distinguisher", Leaf(TypeString)),
		Field("route-target", rtContainer),
	)
	instances.KeyName = "name"

	schema.Define("network", Container(Field("instance", instances)))
	return schema
}

// TestExpandRouteTargetBothCanonicalLists proves that `both` expands
// deterministically into separate `import` and `export` lists, omits `both`
// from serialized output, preserves the other direction after subsequent
// single-direction edits, deduplicates across equivalent 8-octet spellings,
// and stays idempotent.
func TestExpandRouteTargetBothCanonicalLists(t *testing.T) {
	schema := routeTargetPolicySchema()

	input := `network {
	instance red {
		table 1001;
		route-distinguisher 65000:10;
		route-target {
			import [ 65000:1 ];
			both [ target:65000:1 65000:2 1.234:5 ];
		}
	}
}`

	tree, err := NewParser(schema).Parse(input)
	require.NoError(t, err)

	changed, err := ExpandRouteTargetBoth(tree, schema)
	require.NoError(t, err)
	assert.True(t, changed, "expanding route-target both must report changed=true")

	red := tree.GetContainer("network").GetList("instance")["red"]
	require.NotNil(t, red)
	rt := red.GetContainer("route-target")
	require.NotNil(t, rt)

	// 65000:1 deduplicates against target:65000:1 by 8-octet value;
	// 1.234:5 canonicalizes to 65770:5.
	assert.Equal(t, []string{"65000:1", "65000:2", "65770:5"}, rt.GetMultiValues("import"))
	assert.Equal(t, []string{"65000:1", "65000:2", "65770:5"}, rt.GetMultiValues("export"))
	assert.Nil(t, rt.GetMultiValues("both"))

	serialized := Serialize(tree, schema)
	assert.NotContains(t, serialized, "both", "ephemeral both must not appear in serialized config")
	assert.Contains(t, serialized, "import [ 65000:1 65000:2 65770:5 ]")
	assert.Contains(t, serialized, "export [ 65000:1 65000:2 65770:5 ]")

	// Subsequent single-direction edit removing 65000:2 from export keeps import intact.
	rt.SetSlice("export", []string{"65000:1", "65770:5"})
	assert.Equal(t, []string{"65000:1", "65000:2", "65770:5"}, rt.GetMultiValues("import"))
	assert.Equal(t, []string{"65000:1", "65770:5"}, rt.GetMultiValues("export"))

	// Idempotent re-run leaves tree unchanged.
	changedAgain, err := ExpandRouteTargetBoth(tree, schema)
	require.NoError(t, err)
	assert.False(t, changedAgain)
}

func TestExpandRouteTargetBothErrorsAndEmpty(t *testing.T) {
	schema := routeTargetPolicySchema()

	t.Run("invalid route target preserves both", func(t *testing.T) {
		tree := NewTree()
		inst := NewTree()
		rt := inst.GetOrCreateContainer("route-target")
		rt.SetSlice("both", []string{"origin:65000:1"})
		tree.GetOrCreateContainer("network").AddListEntry("instance", "blue", inst)

		_, err := ExpandRouteTargetBoth(tree, schema)
		require.Error(t, err)
		assert.Equal(t, []string{"origin:65000:1"}, rt.GetMultiValues("both"))
		assert.Nil(t, rt.GetMultiValues("import"))
		assert.Nil(t, rt.GetMultiValues("export"))
	})

	t.Run("empty both is removed without writing import or export", func(t *testing.T) {
		tree := NewTree()
		inst := NewTree()
		rt := inst.GetOrCreateContainer("route-target")
		rt.SetSlice("both", nil)
		rt.KeepEmptyList("both")
		tree.GetOrCreateContainer("network").AddListEntry("instance", "green", inst)

		changed, err := ExpandRouteTargetBoth(tree, schema)
		require.NoError(t, err)
		assert.True(t, changed)
		assert.False(t, rt.hasMultiValue("both"))
		assert.Nil(t, rt.GetMultiValues("import"))
		assert.Nil(t, rt.GetMultiValues("export"))
	})

	t.Run("nil inputs are safe no-ops", func(t *testing.T) {
		changed, err := ExpandRouteTargetBoth(nil, schema)
		assert.NoError(t, err)
		assert.False(t, changed)

		changed, err = ExpandRouteTargetBoth(NewTree(), nil)
		assert.NoError(t, err)
		assert.False(t, changed)
	})
}
