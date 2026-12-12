// Design: docs/architecture/config/yang-config-design.md -- references on shared types.
// Related: reference_source.go -- completion, validation and source collection.

package yang

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const typedProbeModule = `module ze-typed-probe-conf {
    namespace "urn:ze:typed-probe";
    prefix typed;
    import ze-extensions { prefix ze; }
    typedef named { type string; ze:reference "probe-paint"; }
    typedef shade { type named; }
    container probe {
        list paint { key name; leaf name { type string; } }
        leaf shade { type shade; }
        leaf-list choice {
            type union {
                type enumeration { enum any; }
                type shade;
            }
        }
    }
}`

func compileTypedProbe(t *testing.T, module string) (*Resolved, error) {
	t.Helper()
	loader := newFixtureCompiler()
	require.NoError(t, loader.AddCoreSources())
	require.NoError(t, loader.AddModuleFromText("ze-typed-probe-conf.yang", module))
	return loader.Resolve()
}

// TestTypedefReferenceWalk exercises a plugin's declaration through the schema
// compiler and every reader of a value's source.
//
// VALIDATES: a derived reference is checked and completed, including in a union.
// PREVENTS: sending a keyword from an earlier branch to the name registry.
func TestTypedefReferenceWalk(t *testing.T) {
	schema, err := compileTypedProbe(t, typedProbeModule)
	require.NoError(t, err)
	v := NewValidator(schema)
	root := map[string]any{"probe": map[string]any{
		"paint":  map[string]any{"blue": map[string]any{}},
		"shade":  "purple",
		"choice": []any{"any", "blue", "green"},
	}}
	assert.Equal(t, []string{"blue"}, v.ReferenceInstances(root, []string{"probe", "shade"}))
	assert.Equal(t, []string{"any", "blue"}, v.ReferenceInstances(root, []string{"probe", "choice"}))
	assert.Equal(t, []string{"blue", "green", "purple"}, v.ReferenceSourceValues(root, "probe-paint"))
	var rejected []string
	for _, failure := range v.ValidateReferences(root) {
		rejected = append(rejected, failure.Got)
	}
	assert.ElementsMatch(t, []string{"green", "purple"}, rejected)
}

// TestTypedefReferenceConflict loads a leaf with a different source at a
// nested type declaration.
//
// VALIDATES: the schema refusal identifies the leaf and both sources.
// PREVENTS: a leaf silently overriding a component's reference check.
func TestTypedefReferenceConflict(t *testing.T) {
	_, err := compileTypedProbe(t, strings.Replace(typedProbeModule, "leaf-list choice {",
		`leaf-list choice { ze:reference "other-source";`, 1))
	require.ErrorContains(t, err, "choice")
	assert.ErrorContains(t, err, "probe-paint")
	assert.ErrorContains(t, err, "other-source")
}

// TestTypedefReferenceRegistration checks the compiled module gate before
// anyone supplies a value for the branch.
//
// VALIDATES: registration covers inherited sources in a union.
// PREVENTS: loading a plugin with an unregistered check on its second branch.
func TestTypedefReferenceRegistration(t *testing.T) {
	module := strings.Replace(typedProbeModule, "probe-paint", "missing-source", 1)
	module = strings.Replace(module, "leaf shade { type shade; }", "", 1)
	schema, err := compileTypedProbe(t, module)
	require.NoError(t, err)
	assert.ErrorContains(t, CheckAllReferenceSourcesRegistered(schema), "missing-source")
	assert.ErrorContains(t, RefuseUnheldCompiledRegistrations(schema, joinValidators()), "missing-source")
}

// TestTypedefReferenceExternal joins a third-party declaration with its own
// derived type under a union.
//
// VALIDATES: the join checks inherited registrations and retains the source.
// PREVENTS: plugin-owned data bypassing the same checks as built-in modules.
func TestTypedefReferenceExternal(t *testing.T) {
	const module = `module acme-tint-conf {
    namespace "urn:acme:tint";
    prefix tint;
    import ze-extensions { prefix ze; }
    typedef registered { type string; ze:reference "probe-paint"; }
    typedef swatch { type registered; }
    container tint {
        leaf shade {
            type union {
                type enumeration { enum any; }
                type swatch;
            }
        }
    }
}`
	base := joinCompiled(t)
	external := acmeModule("acme-tint-conf", "urn:acme:tint", module)
	joined, err := joinFixture(base, []ExternalModule{external}, joinValidators())
	require.NoError(t, err)
	v := NewValidator(joined)
	root := map[string]any{"tint": map[string]any{"shade": "unknown"}}
	assert.Equal(t, []string{"unknown"}, v.ReferenceSourceValues(root, "probe-paint"))
	require.Len(t, v.ValidateReferences(root), 1)
	external.Text = strings.Replace(module, "probe-paint", "probe-missing", 1)
	joined, err = joinFixture(base, []ExternalModule{external}, joinValidators())
	requireJoinRefusal(t, joined, err, "acme", "probe-missing", "shade")
}

// TestTypedefReferenceContext sends values from two branches to different
// sources. A second leaf uses one of those types for map-only list keys.
//
// VALIDATES: cache entries are per source, key siblings retain delivery order,
// and the earlier refusal survives validation.
// PREVENTS: a check seeing unrelated values or losing an excluded definition.
func TestTypedefReferenceContext(t *testing.T) {
	const module = `module ze-typed-probe-conf {
    namespace "urn:ze:typed-probe";
    prefix typed;
    import ze-extensions { prefix ze; }
    typedef named { type string; ze:reference "typed-probe"; }
    typedef pigment { type string { pattern 'blue|red'; } ze:reference "probe-paint"; }
    container probe {
        list paint { key name; leaf name { type string; } }
        leaf-list choice {
            type union {
                type pigment;
                type named;
            }
            ze:help "Choose a color";
        }
        list swatch {
            key name;
            leaf name { type named; }
        }
    }
}`
	schema, err := compileTypedProbe(t, module)
	require.NoError(t, err)
	v := NewValidator(schema)
	values := make(map[string][]string)
	excluded := errors.New("definition excluded")
	empty := errors.New("choose at least one")
	RegisterContextReferenceSource("typed-probe", func(_ map[string]any, at []string, ctx ReferenceContext) ReferenceAnswer {
		if ctx.IsKey {
			assert.Equal(t, "name", ctx.Leaf.Name)
			values[at[2]] = ctx.Values
		} else {
			assert.Equal(t, "choice", ctx.Leaf.Name)
			require.NotEmpty(t, ctx.Leaf.Extensions)
			assert.Equal(t, "Choose a color", ctx.Leaf.Extensions[0].Argument)
			values["choice"] = ctx.Values
		}
		return ReferenceAnswer{
			Names:     []string{"opaque"},
			EmptyList: empty,
			Check: func(value string) error {
				if ctx.LeftOut != nil {
					return ctx.LeftOut([]string{"paint", value})
				}
				return nil
			},
		}
	})
	t.Cleanup(func() { delete(referenceSources, "typed-probe") })
	probe := map[string]any{
		"paint":   map[string]any{"blue": map[string]any{}},
		"choice":  []string{"blue", "lost", "opaque", "red"},
		"swatch":  map[string]any{"a": map[string]any{}, "b": map[string]any{"name": "b"}},
		"@swatch": []string{"b", "a"},
	}
	root := map[string]any{"probe": probe}
	assert.Equal(t, []string{"blue", "opaque"}, v.ReferenceInstances(root, []string{"probe", "choice"}))
	refusals := v.ValidateReferencesWithLeftOut(root, func(path []string) error {
		if strings.Join(path, "/") == "paint/lost" {
			return excluded
		}
		return nil
	})
	require.Len(t, refusals, 2)
	assert.ErrorIs(t, &refusals[0], excluded)
	assert.Equal(t, "red", refusals[1].Got)
	assert.Equal(t, []string{"lost", "opaque"}, values["choice"])
	assert.Equal(t, []string{"b", "a"}, values["a"])
	assert.Equal(t, []string{"b", "a"}, values["b"])
	assert.Equal(t, []string{"a", "b", "lost", "opaque"}, v.ReferenceSourceValues(root, "typed-probe"))

	node := schema.ModuleRoot("ze-typed-probe-conf").DataChild("probe")
	assert.True(t, RejectsEmptyLeafList(node.DataChild("choice")))
	assert.False(t, RejectsEmptyLeafList(node.DataChild("swatch").DataChild("name")))
	probe["choice"] = []string{}
	refusals = v.ValidateReferences(root)
	require.Len(t, refusals, 1)
	assert.ErrorIs(t, &refusals[0], empty)
	probe["choice"] = ""
	assert.Empty(t, v.ValidateReferences(root))
	assert.Equal(t, []string{""}, values["choice"])
	delete(probe, "choice")
	assert.Empty(t, v.ValidateReferences(root))
}

// VALIDATES: Schema queries include top-level lists and keyed paths.
// PREVENTS: Asking a data-dependent legacy source for an answer without data.
func TestReferenceEmptyListSchema(t *testing.T) {
	const module = `module ze-typed-probe-conf {
		namespace "urn:ze:typed-probe";
		prefix typed;
		import ze-extensions { prefix ze; }
		typedef named { type string; ze:reference "empty-probe"; }
		leaf-list top { type named; }
		leaf-list legacy { type string; ze:reference "legacy-probe"; }
		list swatch {
			key name;
			leaf name { type string; }
			leaf-list colors { type named; }
		}
	}`
	schema, err := compileTypedProbe(t, module)
	require.NoError(t, err)
	node := schema.ModuleRoot("ze-typed-probe-conf")
	RegisterReferenceSource("legacy-probe", func(map[string]any, []string) ReferenceAnswer {
		t.Fatal("legacy source called without config")
		return ReferenceAnswer{}
	})
	t.Cleanup(func() { delete(referenceSources, "legacy-probe") })
	RegisterContextReferenceSource("empty-probe", func(_ map[string]any, at []string, ctx ReferenceContext) ReferenceAnswer {
		if ctx.SchemaOnly {
			if ctx.Leaf.Name == "colors" {
				assert.Equal(t, []string{"swatch", "", "colors"}, at)
			} else {
				assert.Equal(t, []string{"top"}, at)
			}
		}
		return ReferenceAnswer{Names: []string{"red"}, EmptyList: errors.New("need a color")}
	})
	t.Cleanup(func() { delete(referenceSources, "empty-probe") })
	assert.True(t, RejectsEmptyLeafList(node.DataChild("top")))
	assert.True(t, RejectsEmptyLeafList(node.DataChild("swatch").DataChild("colors")))
	assert.False(t, RejectsEmptyLeafList(node.DataChild("legacy")))
	assert.Equal(t, []string{"red"}, NewValidator(schema).ReferenceInstances(nil, []string{"top"}))
}

// TestTypedefReferenceEquivalentBranches keeps declarations distinct when
// two typedefs impose exactly the same lexical constraints.
//
// VALIDATES: the first matching branch judges values and both must register.
// PREVENTS: dropping the second source when goyang merges equivalent strings.
func TestTypedefReferenceEquivalentBranches(t *testing.T) {
	const module = `module ze-typed-probe-conf {
    namespace "urn:ze:typed-probe";
    prefix typed;
    import ze-extensions { prefix ze; }
    typedef first { type string; ze:reference "probe-paint"; }
    typedef second { type string; ze:reference "probe-unheld"; }
    typedef mixed { type union { type first; type second; } }
    container probe { leaf choice { type mixed; } }
}`
	schema, err := compileTypedProbe(t, module)
	require.NoError(t, err)
	leaf := schema.ModuleRoot("ze-typed-probe-conf").DataChild("probe").DataChild("choice")
	assert.Equal(t, []string{"probe-paint", "probe-unheld"}, ReferenceSources(leaf.Node()))
	assert.Equal(t, "probe-paint", NewValidator(schema).ReferenceForValue(leaf, "red"))
	assert.ErrorContains(t, CheckAllReferenceSourcesRegistered(schema), "probe-unheld")
}
