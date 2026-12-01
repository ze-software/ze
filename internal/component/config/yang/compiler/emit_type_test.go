// Design: docs/architecture/config/yang-config-design.md -- modules compiled at build time.
// Related: emit_type.go -- emission of resolved types and the source metadata validators use.

package compiler

import (
	"fmt"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
)

// VALIDATES: the compiled type encodes exact numeric bounds, error messages,
// inherited units and default, and union order.
// PREVENTS: float conversion of fixed-point bounds and reordering a union's
// value checks when its types come from another declaration.
func TestEmitTypePreservesNumericAndUnionConstraints(t *testing.T) {
	const source = `module emit-numbers {
		namespace "urn:ze:test:emit:numbers"; prefix n;
		typedef fixed {
			units "metres";
			default "-1.25";
			type decimal64 {
				fraction-digits 2;
				range "-12.34..-1.25 | 10.50..12.75" {
					error-message "Choose a supported offset";
				}
			}
		}
		typedef scalar {
			type union {
				type fixed;
				type uint64 { range "1..max"; }
				type string { length "0 | 5..9" { error-message "Use a valid length"; } }
			}
		}
		leaf value { type scalar; }
	}`
	resolved := emitTypeFixture(t, source)
	module := &model.Module{Name: "emit-numbers"}
	compiled := emitTestLeaf(t, resolved, module, "value")
	require.Equal(t, model.TypeUnion, compiled.Kind)
	require.Len(t, compiled.TypedefChain, 1)
	assert.Equal(t, model.QualifiedName{Module: module.Name, Local: "scalar"}, compiled.TypedefChain[0].Name)
	require.Len(t, compiled.Union, 3)
	fixed, unsigned, word := compiled.Union[0], compiled.Union[1], compiled.Union[2]
	assert.Equal(t, model.TypeDecimal64, fixed.Kind)
	assert.Equal(t, model.TypeUint64, unsigned.Kind)
	assert.Equal(t, model.TypeString, word.Kind)
	require.Len(t, fixed.TypedefChain, 1)
	assert.Equal(t, model.QualifiedName{Module: module.Name, Local: "fixed"}, fixed.TypedefChain[0].Name)
	assert.Equal(t, uint8(2), fixed.FractionDigits)
	assert.Equal(t, "metres", fixed.Units)
	assert.True(t, fixed.HasDefault)
	assert.Equal(t, "-1.25", fixed.Default)
	assert.Equal(t, "Choose a supported offset", fixed.RangeMessage)
	assert.Equal(t, []model.Interval{
		{
			Min: model.Number{Magnitude: 1234, FractionDigits: 2, Negative: true},
			Max: model.Number{Magnitude: 125, FractionDigits: 2, Negative: true},
		},
		{
			Min: model.Number{Magnitude: 1050, FractionDigits: 2},
			Max: model.Number{Magnitude: 1275, FractionDigits: 2},
		},
	}, fixed.Ranges)
	assert.Equal(t, []model.Interval{{
		Min: model.Number{Magnitude: 1},
		Max: model.Number{Magnitude: math.MaxUint64},
	}}, unsigned.Ranges)
	assert.Equal(t, "Use a valid length", word.LengthMessage)
	assert.Equal(t, []model.Interval{
		{},
		{Min: model.Number{Magnitude: 5}, Max: model.Number{Magnitude: 9}},
	}, word.Lengths)
}

// VALIDATES: restrictions keep Ze's enum assignments, descriptions and help;
// bit positions remain exact and pattern refs share only their expressions.
// PREVENTS: implicit renumbering by a restricted enum and loss of inversion or
// a custom error when a pattern is inherited into a different output module.
func TestEmitTypePreservesEnumBitAndPatternMetadata(t *testing.T) {
	const declarations = `module emit-declarations {
		yang-version 1.1;
		namespace "urn:ze:test:emit:declarations"; prefix d;
		import ze-extensions { prefix ze; }
		typedef mode {
			type enumeration {
				enum disabled { value 90; description "Offline"; ze:help "Disable the  service"; }
				enum standby { value -3; description "On standby"; }
				enum enabled;
			}
		}
		typedef letters {
			type string { pattern '[a-z]+' { error-message "Use lower-case letters"; } }
		}
	}`
	const uses = `module emit-uses {
		yang-version 1.1;
		namespace "urn:ze:test:emit:uses"; prefix u;
		import emit-declarations { prefix defs; }
		leaf mode {
			type defs:mode { enum standby { description "Ready when needed"; } enum disabled; }
		}
		leaf flags {
			type bits {
				bit high { position 4294967295; description "Highest bit"; }
				bit low { position 0; }
			}
		}
		leaf mixed {
			type defs:letters {
				pattern 'reserved' { modifier invert-match; error-message "Choose an unreserved word"; }
			}
		}
		leaf letters { type defs:letters; }
	}`
	resolved := emitTypeFixture(t, declarations, uses)
	module := &model.Module{Name: "emit-uses"}
	mode := emitTestLeaf(t, resolved, module, "mode")
	require.Len(t, mode.Enums, 2)
	assert.Equal(t, "standby", mode.Enums[0].Name)
	assert.Equal(t, int32(-3), mode.Enums[0].Value)
	assert.Equal(t, "Ready when needed", mode.Enums[0].Description)
	assert.Equal(t, "disabled", mode.Enums[1].Name)
	assert.Equal(t, int32(90), mode.Enums[1].Value)
	assert.Equal(t, "Offline", mode.Enums[1].Description)
	assert.Equal(t, "Disable the service", mode.Enums[1].Help)
	assert.Equal(t, module.Name, mode.Enums[1].Origin.Module)
	require.Len(t, mode.TypedefChain, 1)
	assert.Equal(t, model.QualifiedName{Module: "emit-declarations", Local: "mode"}, mode.TypedefChain[0].Name)
	flags := emitTestLeaf(t, resolved, module, "flags")
	require.Len(t, flags.Bits, 2)
	assert.Equal(t, "low", flags.Bits[0].Name)
	assert.Equal(t, uint32(0), flags.Bits[0].Position)
	assert.Equal(t, "high", flags.Bits[1].Name)
	assert.Equal(t, uint32(math.MaxUint32), flags.Bits[1].Position)
	assert.Equal(t, "Highest bit", flags.Bits[1].Description)
	mixed := emitTestLeaf(t, resolved, module, "mixed")
	letters := emitTestLeaf(t, resolved, module, "letters")
	require.Len(t, module.Patterns, 2)
	assert.Equal(t, "[a-z]+", module.Patterns[0].Expression)
	assert.Equal(t, "emit-declarations", module.Patterns[0].Origin.Module)
	assert.Equal(t, "reserved", module.Patterns[1].Expression)
	assert.Equal(t, module.Name, module.Patterns[1].Origin.Module)
	assert.Equal(t, []model.PatternRef{
		{Module: module.Name, Index: 0, ErrorMessage: "Use lower-case letters"},
		{Module: module.Name, Index: 1, Invert: true, ErrorMessage: "Choose an unreserved word"},
	}, mixed.Patterns)
	assert.Equal(t, mixed.Patterns[:1], letters.Patterns)
}

// VALIDATES: the reference grammar preserves require-instance, path kind,
// upward counts, qualified steps and predicates, and a base identity.
// PREVENTS: resolving a grouping's unprefixed names in its source module or
// a typedef's written prefixes in the module that uses it.
func TestEmitTypeQualifiesLeafrefsAndIdentityBases(t *testing.T) {
	const data = `module emit-data {
		namespace "urn:ze:test:emit:data"; prefix original;
		identity base;
		container external {
			list options {
				key key;
				leaf key { type string; }
				leaf value { type string; }
			}
		}
	}`
	const declarations = `module emit-paths {
		yang-version 1.1;
		namespace "urn:ze:test:emit:paths"; prefix p;
		import emit-data { prefix data; }
		typedef select-link {
			type leafref {
				path "/data:external/data:options[data:key = current()/../selected]/data:value";
				require-instance false;
			}
		}
		typedef select-alias { type select-link; }
		typedef identity-kind { type identityref { base data:base; } }
		grouping choices {
			leaf target { type select-alias; }
			leaf sibling { type leafref { path "../selected"; } }
		}
	}`
	const uses = `module emit-consumer {
		namespace "urn:ze:test:emit:consumer"; prefix c;
		import emit-paths { prefix ref; }
		container config {
			leaf selected { type string; }
			uses ref:choices;
		}
		leaf option-kind { type ref:identity-kind; }
	}`
	resolved := emitTypeFixture(t, data, declarations, uses)
	module := &model.Module{Name: "emit-consumer"}
	config := resolved.getEntry(module.Name).Dir["config"]
	require.NotNil(t, config)
	target, err := emitType(entryTypeStatement(config.Dir["target"]), module.Name, module)
	require.NoError(t, err)
	assert.False(t, target.RequireInstance)
	require.Len(t, target.TypedefChain, 2)
	assert.Equal(t, model.QualifiedName{Module: "emit-paths", Local: "select-alias"}, target.TypedefChain[0].Name)
	assert.Equal(t, model.QualifiedName{Module: "emit-paths", Local: "select-link"}, target.TypedefChain[1].Name)
	require.NotNil(t, target.Leafref)
	assert.True(t, target.Leafref.Absolute)
	assert.Zero(t, target.Leafref.Up)
	assert.Equal(t, "emit-paths", target.Leafref.Origin.Module)
	assert.Positive(t, target.Leafref.Origin.Location.Line)
	assert.Positive(t, target.Leafref.Origin.Location.Column)
	assert.Equal(t, "/data:external/data:options[data:key = current()/../selected]/data:value", target.Leafref.Text)
	assert.Equal(t, []model.PathStep{
		{Name: model.PathName{Name: model.QualifiedName{Module: "emit-data", Local: "external"}, Prefix: "data"}},
		{
			Name: model.PathName{Name: model.QualifiedName{Module: "emit-data", Local: "options"}, Prefix: "data"},
			Keys: []model.PathKey{{
				Name:  model.PathName{Name: model.QualifiedName{Module: "emit-data", Local: "key"}, Prefix: "data"},
				Up:    1,
				Nodes: []model.PathName{{Name: model.QualifiedName{Module: module.Name, Local: "selected"}}},
			}},
		},
		{Name: model.PathName{Name: model.QualifiedName{Module: "emit-data", Local: "value"}, Prefix: "data"}},
	}, target.Leafref.Steps)
	declarationModule := &model.Module{Name: "emit-paths"}
	prototype, err := emitType(entryTypeStatement(config.Dir["target"]), "", declarationModule)
	require.NoError(t, err)
	assert.Equal(t, "emit-data", prototype.Leafref.Steps[1].Keys[0].Name.Name.Module)
	assert.Empty(t, prototype.Leafref.Steps[1].Keys[0].Nodes[0].Name.Module)
	sibling, err := emitType(entryTypeStatement(config.Dir["sibling"]), module.Name, module)
	require.NoError(t, err)
	require.NotNil(t, sibling.Leafref)
	assert.True(t, sibling.RequireInstance)
	assert.False(t, sibling.Leafref.Absolute)
	assert.Equal(t, 1, sibling.Leafref.Up)
	assert.Equal(t, []model.PathStep{{Name: model.PathName{Name: model.QualifiedName{Module: module.Name, Local: "selected"}}}}, sibling.Leafref.Steps)
	identity := emitTestLeaf(t, resolved, module, "option-kind")
	require.NotNil(t, identity.Identityref)
	assert.Equal(t, model.QualifiedName{Module: "emit-data", Local: "base"}, identity.Identityref.Base)
	assert.Equal(t, "emit-paths", identity.Identityref.Origin.Module)
}

func emitTypeFixture(t *testing.T, sources ...string) *rawResolved {
	t.Helper()
	loader := NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	for index, source := range sources {
		require.NoError(t, loader.AddModuleFromText(fmt.Sprintf("emit-fixture-%d.yang", index), source))
	}
	resolved, err := loader.resolveRaw()
	require.NoError(t, err)
	return resolved
}

func emitTestLeaf(t *testing.T, resolved *rawResolved, module *model.Module, leafName string) *model.Type {
	t.Helper()
	entry := resolved.getEntry(module.Name)
	require.NotNil(t, entry)
	compiled, err := emitType(entryTypeStatement(entry.Dir[leafName]), module.Name, module)
	require.NoError(t, err)
	return compiled
}
