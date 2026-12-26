// Design: docs/architecture/config/yang-config-design.md -- the model is the schema
//
// Related: bmp.go -- the route-monitoring policy constants held here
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

package bmp

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	bmpyang "github.com/ze-software/ze/internal/component/bgp/plugins/bmp/yang"
	bgpyang "github.com/ze-software/ze/internal/component/bgp/yang"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	"github.com/ze-software/ze/internal/component/config/yang/model"
	hubyang "github.com/ze-software/ze/internal/component/hub/yang"
	policyyang "github.com/ze-software/ze/internal/component/policy/yang"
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
		"ze-bmp-conf.yang":              bmpyang.ZeBMPConf.SourceText(),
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

// yangLeafEntry answers the linked node of the node at path in module. module
// is the module name without its `.yang` suffix.
//
// It FAILS rather than answering nil for a node it cannot reach, so a caller
// never reads the type or default of a leaf that is not there.
func yangLeafEntry(t *testing.T, module string, path ...string) *model.Node {
	t.Helper()

	cursor := yangModel(t).ModuleRoot(module)
	require.True(t, cursor.Valid(), "YANG module %s is not loaded", module)
	for _, step := range path {
		cursor = cursor.Child(step)
		require.True(t, cursor.Valid(), "YANG module %s declares no %s under %v", module, step, path)
	}
	return cursor.Node()
}

// yangEnumValues answers the values of the enumeration the leaf at path
// declares, sorted. module is the module name without its `.yang` suffix.
//
// It FAILS rather than answering an empty set for a leaf it cannot reach: a
// test comparing a Go table against nothing passes over every drift there is.
func yangEnumValues(t *testing.T, module string, path ...string) []string {
	t.Helper()

	entry := yangLeafEntry(t, module, path...)
	require.NotNil(t, entry.Type, "YANG leaf %s/%v has no type", module, path)
	require.Equal(t, model.TypeEnumeration, entry.Type.Kind, "YANG leaf %s/%v is not an enumeration", module, path)
	require.NotEmpty(t, entry.Type.Enums, "YANG leaf %s/%v declares no enumeration values", module, path)

	return configyang.EnumValueNames(entry)
}

// TestRouteMonitoringPolicyNamesMatchTheYANGModel proves the policy constants
// spell the `route-monitoring-policy` enumeration and nothing else.
//
// PREVENTS: a policy added to the model that matches no constant, so the sender
// falls through to the default direction and the collector is told about routes
// the operator did not ask for.
func TestRouteMonitoringPolicyNamesMatchTheYANGModel(t *testing.T) {
	declared := yangEnumValues(t, "ze-bgp-conf", "bgp", "bmp", "sender", "route-monitoring-policy")

	named := []string{policyPrePolicy, policyPostPolicy, policyAll}
	slices.Sort(named)

	require.Equal(t, declared, named)
}

// TestRouteActionEnumIsMonitorOnly proves the receiver's `route-action` leaf
// offers `monitor` alone, and defaults to it.
//
// PREVENTS: a value the receiver does not perform coming back into the
// enumeration. `redistribute` was listed, committed, and then acted as
// `monitor` with one warning line as the only signal. With the value gone,
// the native enum refusal rejects it on every config path.
func TestRouteActionEnumIsMonitorOnly(t *testing.T) {
	// ze-hub-conf owns the environment root; ze-bmp-conf grafts its bmp
	// container onto it (augment "/hub:environment"), so the walk starts at the
	// owner's root and the leaf's namespace proves which module declared it.
	path := []string{"environment", "bmp", "route-action"}

	require.Equal(t, []string{"monitor"}, yangEnumValues(t, "ze-hub-conf", path...))

	leaf := yangLeafEntry(t, "ze-hub-conf", path...)
	require.Equal(t, "ze-bmp-conf", leaf.Module, "YANG leaf %v is not declared by ze-bmp-conf", path)
	def, ok := leaf.SingleDefaultValue()
	require.True(t, ok, "YANG leaf ze-bmp-conf/%v declares no single default", path)
	require.Equal(t, "monitor", def)
}
