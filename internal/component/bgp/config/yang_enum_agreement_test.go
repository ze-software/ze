// Design: docs/architecture/config/yang-config-design.md -- the model is the schema
//
// Related: internal/core/bgp/attribute/origin.go -- originTextNames, held here
//	because internal/core MUST NOT import a component package
// Related: internal/core/bgp/asn/asn.go -- the notation tokens, held here for
//	the same reason
//
// yang_enum_agreement_test.go holds this package's Go name tables to the YANG enumerations they
// spell.
//
// `./le arch enumeration report` names each table: the Go side and the model each
// declare the same set of words, and the gate cannot pick which one the other
// should derive from. It cannot be derived here, because each Go table carries
// what the model does not -- an RFC-assigned number, a typed value, a handler.
// So the model stays the schema, the Go table stays the mapping, and what the
// two owe each other is AGREEMENT. That is what these tests read, from the
// loaded model rather than from a copy of the values.

package bgpconfig

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	roleyang "github.com/ze-software/ze/internal/component/bgp/plugins/role/yang"
	bgpyang "github.com/ze-software/ze/internal/component/bgp/yang"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	hubyang "github.com/ze-software/ze/internal/component/hub/yang"
	policyyang "github.com/ze-software/ze/internal/component/policy/yang"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	networkinstanceyang "github.com/ze-software/ze/internal/plugins/networkinstance/yang"
)

// testModules names the modules this file's model is built from: the closure of
// what the leaves under test need.
func testModules() map[string]string {
	return map[string]string{
		// ze-bgp-conf imports ze-hub-conf, ze-network-instance-conf, and ze-policy-conf, so the closure carries them.
		"ze-hub-conf.yang":              hubyang.ZeHubConf.SourceText(),
		"ze-network-instance-conf.yang": networkinstanceyang.ZeNetworkInstanceConf.SourceText(),
		"ze-policy-conf.yang":           policyyang.ZePolicyConf.SourceText(),
		"ze-bgp-conf.yang":              bgpyang.ZeBGPConf.SourceText(),
		// The role plugin augments the `role` container in.
		"ze-role.yang": roleyang.ZeRole.SourceText(),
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

// TestOriginTextNamesMatchTheYANGModel proves the attribute package's origin
// names are the values of the `origin` enumeration.
//
// The test lives here rather than beside the table: internal/core MUST NOT
// import a component package, and the YANG loader is one
// (`./le arch tier check` reads a test file too).
//
// PREVENTS: an origin value added to the model that OriginFromText refuses, so
// a config the schema accepts fails at the point the UPDATE is built.
func TestOriginTextNamesMatchTheYANGModel(t *testing.T) {
	declared := yangEnumValues(t, "ze-bgp-conf", "bgp", "group", "peer", "update", "attribute", "origin")

	named := attribute.OriginTextNames()
	slices.Sort(named)
	require.Equal(t, declared, named)

	// Every declared value parses back to the origin that names it, so the
	// table is read in both directions rather than compared as a set.
	for _, value := range declared {
		origin, ok := attribute.OriginFromText(value)
		require.True(t, ok, "the model declares origin %q and OriginFromText refuses it", value)
		require.Equal(t, value, origin.LowerString())
	}
}

// TestASNotationTokensMatchTheYANGModel proves the asn package's notation
// tokens are the values of the `as-notation` enumeration.
//
// The test lives here for the reason the origin test gives.
//
// PREVENTS: a notation added to the model that Notation.String never answers,
// so `show bgp` prints AS numbers in a scheme the operator did not ask for.
func TestASNotationTokensMatchTheYANGModel(t *testing.T) {
	declared := yangEnumValues(t, "ze-bgp-conf", "bgp", "as-notation")

	named := []string{
		asn.NotationPlain.String(),
		asn.NotationDot.String(),
		asn.NotationDotPlus.String(),
	}
	slices.Sort(named)

	require.Equal(t, declared, named)
}

// TestOriginValidationStateNamesMatchTheYANGModel proves the attribute
// package's origin validation states spell the values of the
// `rpki-validation-state` condition, and that the extended community keyword
// reads each declared value as the state it names.
//
// The test lives here for the reason the origin test gives.
//
// PREVENTS: a state renamed on one side, so a community prints as a word a
// policy condition refuses, or a community value is sent as another state.
func TestOriginValidationStateNamesMatchTheYANGModel(t *testing.T) {
	declared := yangEnumValues(t, "ze-policy-conf", "policy", "statement", "rule", "when", "rpki-validation-state")

	named := []string{
		attribute.OriginValidationValid.String(),
		attribute.OriginValidationNotFound.String(),
		attribute.OriginValidationInvalid.String(),
	}
	slices.Sort(named)
	require.Equal(t, declared, named)

	for _, value := range declared {
		community, matched, err := attribute.ParseExtendedCommunityKeyword("origin-validation-state:" + value)
		require.NoError(t, err, "the model declares state %q and the community keyword refuses it", value)
		require.True(t, matched, "origin-validation-state is not a registered community keyword")

		state, ok := attribute.DecodeOriginValidationStateExtCommunity(community)
		require.True(t, ok, "the community built from %q carries no assigned state", value)
		require.Equal(t, value, state.String())
	}
}

// TestRouteValidationWordsMatchTheYANGModel proves the receive gate's wire
// words for the three RFC 6811 states are the values of the
// `rpki-validation-state` condition, and that the words Ze adds for a route
// with no such state are not among them.
//
// The test lives here for the reason the origin test gives.
//
// PREVENTS: a state renamed on one side, so `limit rpki` takes another word
// than the policy condition does.
func TestRouteValidationWordsMatchTheYANGModel(t *testing.T) {
	declared := yangEnumValues(t, "ze-policy-conf", "policy", "statement", "rule", "when", "rpki-validation-state")

	named := []string{
		ribevents.ValidationStateWordValid,
		ribevents.ValidationStateWordInvalid,
		ribevents.ValidationStateWordNotFound,
	}
	slices.Sort(named)
	require.Equal(t, declared, named)

	for _, word := range []string{
		ribevents.ValidationStateWordNotValidated,
		ribevents.ValidationStateWordPending,
		ribevents.ValidationStateWordUnavailable,
	} {
		require.NotContains(t, declared, word, "%q says a route has no RFC 6811 state, so no policy condition offers it", word)
	}
}
