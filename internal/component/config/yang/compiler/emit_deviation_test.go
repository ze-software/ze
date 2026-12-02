// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: emit_deviation.go -- checked operations and pre-deviation declarations.

package compiler

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// TestEmitAndLinkDeviations compares declarations before linking and the
// linked outcome against the checked text schema. The delete/add pair needs
// the declared default and consumes it once, and an augmented node removed by
// a deviation still belongs to the compiled graft.
func TestEmitAndLinkDeviations(t *testing.T) {
	const owner = `module deviation-owner-conf {
		yang-version 1.1;
		namespace "urn:ze:test:deviation-owner";
		prefix owner;
		container roots {
			leaf value { type string; default "original"; }
			container state { leaf entry { type uint8; } }
			leaf selected { type string; }
		}
	}`
	const change = `module deviation-change {
		yang-version 1.1;
		namespace "urn:ze:test:deviation-change";
		prefix change;
		import deviation-owner-conf { prefix owner; }
		augment "/owner:roots" { leaf drop { type string; } }
		deviation "/owner:roots/owner:value" { deviate delete { default "original"; } }
		deviation "/owner:roots/owner:value" { deviate add { default "updated"; } }
		deviation "/owner:roots/owner:state" { deviate add { config false; } }
		deviation "/owner:roots/owner:selected" {
			deviate replace { type leafref { path "../value"; } }
		}
		deviation "/owner:roots/change:drop" { deviate not-supported; }
	}`
	loader := NewLoader()
	require.NoError(t, loader.AddModuleFromText("owner.yang", owner))
	require.NoError(t, loader.AddModuleFromText("change.yang", change))
	resolved, err := loader.resolveRaw()
	require.NoError(t, err)

	modules, err := emitRaw(resolved)
	require.NoError(t, err)
	require.Len(t, modules, 2)
	require.Len(t, modules[0].Deviations, 5)
	require.Len(t, modules[0].Grafts, 1)
	assert.Equal(t, []string{"drop"}, emittedNodeNames(modules[0].Grafts[0].Nodes))
	declared := modules[1].Nodes[0]
	require.Equal(t, []string{"value", "state", "selected"}, emittedNodeNames(declared.Children))
	assert.Equal(t, []string{"original"}, declared.Children[0].Defaults)
	assert.Equal(t, model.True, declared.Children[1].Children[0].EffectiveConfig)
	assert.Equal(t, model.TypeString, declared.Children[2].Type.Kind)
	replacement := modules[0].Deviations[3].Operations[0].Type.Leafref
	require.NotNil(t, replacement)
	assert.Equal(t, "deviation-change", replacement.Origin.Module)
	assert.Equal(t, "deviation-owner-conf", replacement.Steps[0].Name.Name.Module)

	linked, err := configyang.Link(modules)
	require.NoError(t, err)
	linkedOwner, present := linked.Module("deviation-owner-conf")
	require.True(t, present)
	children := linkedOwner.Nodes[0].Children
	assert.Equal(t, []string{"value", "state", "selected"}, emittedNodeNames(children))
	oracle := resolved.getEntry("deviation-owner-conf").Dir["roots"]
	assert.Equal(t, oracle.Dir["value"].Default, children[0].Defaults)
	assert.Equal(t, emitTriState(oracle.Dir["state"].Config), children[1].Config)
	require.True(t, oracle.Dir["state"].Dir["entry"].ReadOnly())
	assert.Equal(t, model.False, children[1].Children[0].EffectiveConfig)
	assert.Equal(t, model.TypeLeafref, children[2].Type.Kind)
	assert.Equal(t, oracle.Dir["selected"].Type.Path, children[2].Type.Leafref.Text)
	assert.NotContains(t, oracle.Dir, "drop")
	assert.Equal(t, []string{"original"}, declared.Children[0].Defaults)
	assert.Equal(t, model.True, declared.Children[1].Children[0].EffectiveConfig)
}

// TestIdentityClosureWithExternalModule proves that a linked identityref
// base can acquire a transitive external descendant through two bases.
func TestIdentityClosureWithExternalModule(t *testing.T) {
	base := model.QualifiedName{Module: "inside", Local: "root"}
	inner := model.QualifiedName{Module: "inside", Local: "child"}
	outer := model.QualifiedName{Module: "outside", Local: "child"}
	grandchild := model.QualifiedName{Module: "outside", Local: "grandchild"}
	builtIn := &model.Module{
		Name: "inside", Identities: []model.Identity{{Name: base}, {Name: inner, Bases: []model.QualifiedName{base}}},
	}
	external := &model.Module{Name: "outside", Identities: []model.Identity{
		{Name: outer, Bases: []model.QualifiedName{base}},
		{Name: grandchild, Bases: []model.QualifiedName{inner, outer}},
	}}
	first, err := configyang.Link([]*model.Module{builtIn})
	require.NoError(t, err)
	selected, err := configyang.Link([]*model.Module{external, builtIn})
	require.NoError(t, err)

	original, present := first.DerivedIdentities(base)
	require.True(t, present)
	assert.Equal(t, []model.QualifiedName{inner}, original)
	derived, present := selected.DerivedIdentities(base)
	require.True(t, present)
	assert.Equal(t, []model.QualifiedName{inner, outer, grandchild}, derived)
	leaf, present := selected.DerivedIdentities(grandchild)
	assert.True(t, present)
	assert.Empty(t, leaf)
	_, present = first.DerivedIdentities(grandchild)
	assert.False(t, present)
}

// TestDeviationOnlyModuleHasBodyAndJoins proves that clearing source.Deviation
// during pre-deviation emission does not leave a deviation-only module marked
// HasBody == false or classified as empty/idle in Join.
//
// VALIDATES: emitDeviations sets HasBody for modules carrying deviations, and
// Join accepts a deviation-only module.
// PREVENTS: a valid deviation-only module reported in EmptyModuleNames or
// refused by Join as declaring no statement.
func TestDeviationOnlyModuleHasBodyAndJoins(t *testing.T) {
	const owner = `module deviation-body-owner-conf {
		yang-version 1.1;
		namespace "urn:ze:test:deviation-body-owner";
		prefix owner;
		container roots {
			leaf value { type string; }
		}
	}`
	const deviationOnly = `module deviation-body-only {
		yang-version 1.1;
		namespace "urn:ze:test:deviation-body-only";
		prefix devonly;
		import deviation-body-owner-conf { prefix owner; }
		deviation "/owner:roots/owner:value" { deviate add { default "applied"; } }
	}`

	baseLoader := NewLoader()
	require.NoError(t, baseLoader.AddModuleFromText("owner.yang", owner))
	baseModules, _, err := baseLoader.Compile()
	require.NoError(t, err)
	base, err := configyang.Link(baseModules)
	require.NoError(t, err)

	declaration, err := ExternalModuleFromText("dev-plugin", deviationOnly)
	require.NoError(t, err)
	compiled, err := CompileExternal(base, []configyang.ExternalModule{declaration})
	require.NoError(t, err)
	require.Len(t, compiled, 1)
	assert.True(t, compiled[0].Module.HasBody, "deviation-only module must have HasBody == true")
	require.Len(t, compiled[0].Module.Deviations, 1)

	joined, err := configyang.Join(base, compiled, configyang.NewValidatorRegistry())
	require.NoError(t, err)
	assert.Empty(t, configyang.EmptyModuleNames(joined))
	assert.Empty(t, configyang.IdleModuleNames(joined))
	valueNode := joined.ModuleRoot("deviation-body-owner-conf").Child("roots").Child("value").Node()
	require.NotNil(t, valueNode)
	assert.Equal(t, []string{"applied"}, valueNode.Defaults)
}
