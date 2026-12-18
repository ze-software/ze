// Design: docs/architecture/config/yang-config-design.md -- the model is the schema
//
// Related: internal/core/bgp/attribute/community_kind.go -- CommunityKind.String, the table held here
//
// yang_enum_agreement_test.go holds the community kind names this plugin reads
// to the YANG enumeration they spell.
//
// `./le arch enumeration report` names each table: the Go side and the model each
// declare the same set of words, and the gate cannot pick which one the other
// should derive from. It cannot be derived here, because each Go table carries
// what the model does not -- an RFC-assigned number, a typed value, a handler.
// So the model stays the schema, the Go table stays the mapping, and what the
// two owe each other is AGREEMENT. That is what these tests read, from the
// loaded model rather than from a copy of the values.

package filter_community_match

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/bgp/attribute"

	matchyang "github.com/ze-software/ze/internal/component/bgp/plugins/filter_community_match/yang"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	policyyang "github.com/ze-software/ze/internal/component/policy/yang"
)

// testModules names the modules this file's model is built from: the closure of
// what the leaves under test need.
func testModules() map[string]string {
	return map[string]string{
		// The `community-match` block is augmented into the top-level policy
		// root by the plugin that reads it, so the closure carries both.
		"ze-policy-conf.yang":            policyyang.ZePolicyConf.SourceText(),
		"ze-filter-community-match.yang": matchyang.ZeFilterCommunityMatch.SourceText(),
	}
}

// yangModel builds a model from the embedded library modules plus the modules
// testModules names, and REFUSES one that does not resolve.
//
// The modules are NAMED rather than read from the registry yang.DefaultLoader
// reads. A test binary registers whichever modules its own imports happen to
// pull in, goyang refuses the WHOLE set when one of them imports a module
// nobody loaded, and DefaultLoader then refuses with an error about a module
// this test never asked for. Naming the closure makes the refusal exact: it
// fails on the modules under test and on nothing else.
func yangModel(t *testing.T) *configyang.Resolved {
	t.Helper()

	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	for name, content := range testModules() {
		require.NoError(t, loader.AddModuleFromText(name, content))
	}
	schema, err := loader.Resolve()
	require.NoError(t, err)
	return schema
}

// yangEnumValues answers the values of the enumeration the leaf at path
// declares, sorted. module is the module name without its `.yang` suffix.
//
// It FAILS rather than answering an empty set for a leaf it cannot reach: a
// test comparing a Go table against nothing passes over every drift there is.
func yangEnumValues(t *testing.T, module string, path ...string) []string {
	t.Helper()

	cursor := yangModel(t).ModuleRoot(module)
	require.True(t, cursor.Valid(), "YANG module %s is not loaded", module)
	for _, step := range path {
		cursor = cursor.Child(step)
		require.True(t, cursor.Valid(), "YANG module %s declares no %s under %v", module, step, path)
	}
	entry := cursor.Node()
	require.NotNil(t, entry.Type, "YANG leaf %s/%v has no type", module, path)
	require.Equal(t, model.TypeEnumeration, entry.Type.Kind, "YANG leaf %s/%v is not an enumeration", module, path)
	require.NotEmpty(t, entry.Type.Enums, "YANG leaf %s/%v declares no enumeration values", module, path)

	return configyang.EnumValueNames(entry)
}

// TestCommunityKindNamesMatchTheYANGModel proves attribute.CommunityKind.String spells
// the `community-match/entry/type` enumeration and nothing else.
//
// PREVENTS: a community type added to the model that no kind names, so
// filter_community reads an empty config block for it and applies no rule.
func TestCommunityKindNamesMatchTheYANGModel(t *testing.T) {
	declared := yangEnumValues(t, "ze-policy-conf", "policy", "community-match", "entry", "type")

	named := []string{
		attribute.CommunityStandard.String(),
		attribute.CommunityLarge.String(),
		attribute.CommunityExtended.String(),
	}
	slices.Sort(named)

	require.Equal(t, declared, named)
}

// TestCommunityTypeParserMatchesTheYANGModel proves parseCommunityType takes
// every value of the `community-match/entry/type` enumeration, gives each the
// kind that spells it, reaches every kind, and refuses a word outside them.
//
// PREVENTS: a community type added to the model that the plugin refuses at
// commit, or one read as another kind, so the list matches the wrong attribute.
func TestCommunityTypeParserMatchesTheYANGModel(t *testing.T) {
	declared := yangEnumValues(t, "ze-policy-conf", "policy", "community-match", "entry", "type")

	reached := map[communityType]bool{}
	for _, value := range declared {
		kind, err := parseCommunityType("list", "65000:1", value)
		require.NoError(t, err, "the model declares type %q and parseCommunityType refuses it", value)
		require.Equal(t, value, kind.String())
		reached[kind] = true
	}

	for _, kind := range []communityType{communityStandard, communityLarge, communityExtended} {
		require.True(t, reached[kind], "no value the model declares reaches the %s kind", kind)
	}

	_, err := parseCommunityType("list", "65000:1", "undeclared")
	require.Error(t, err)
}
