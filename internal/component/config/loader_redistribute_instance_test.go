package config

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/redistribute"
	"github.com/ze-software/ze/internal/core/networkinstance"
)

// instanceRouteSource is a source that states InstanceRoutes, as static and connected do.
const instanceRouteSource = "instroute-src"

// registerInstanceRouteSource registers instanceRouteSource beside the names of
// registerRootNeed.
func registerInstanceRouteSource(t *testing.T) {
	t.Helper()
	registerRootNeed(t)
	require.NoError(t, redistribute.RegisterSource(redistribute.RouteSource{
		Name: instanceRouteSource, Protocol: instanceRouteSource, InstanceRoutes: true,
	}))
}

// instanceRuleTree is a config whose one rule is in the instance red, table 1001. The
// instance also has an empty block for each name of blocks.
func instanceRuleTree(dest, source string, blocks ...string) *Tree {
	red := NewTree()
	red.Set(networkinstance.TableLeaf, "1001")
	red.SetContainer(redistributeRoot, rootNeedTree(dest, source, false).GetContainer(redistributeRoot))
	for _, name := range blocks {
		red.SetContainer(name, NewTree())
	}
	network := NewTree()
	network.AddListEntry(networkinstance.InstanceListKey, "red", red)
	tree := NewTree()
	tree.SetContainer(networkinstance.ConfigRoot, network)
	return tree
}

// VALIDATES: spec-vrf-4a AC-36 -- a rule of a network instance is refused when its
// source has no route in an instance, for each source this binary registers, and when
// its destination has no block in the same instance. The source is named first. Each
// refusal has the path of the instance and the command that deletes the statement. The
// config has no top-level redistribute block, and `ze config validate` and a commit both
// refuse it. The same source is accepted at the top level.
// PREVENTS: a rule in red that a commit accepts and that moves no route.
//
// MUTATION: answer false in place of the DeclaredRootPaths test of
// refuseRedistributeRulesMap, and both doors accept the rule. Remove the InstanceRoutes
// test of refuseSource, or judge the destination first in refuse, or look for the block
// in the whole config in place of b.scope, and it is red.
func TestRedistributeSourceWithoutInstanceRouteRefused(t *testing.T) {
	registerInstanceRouteSource(t)
	const (
		statement   = "network instance red redistribute destination " + rootNeedDestination
		destination = statement + ": " + rootNeedDestination + " does not run in network instance red"
	)
	doors := map[string]func(*Tree) string{
		"validate": func(tree *Tree) string { return JoinPluginConfigVerifyErrors(VerifyPluginConfig(tree)).Error() },
		"commit": func(tree *Tree) string {
			return JoinPluginConfigVerifyErrors(VerifyPluginConfigTransition(NewTree(), tree)).Error()
		},
		"boot": func(tree *Tree) string { return RefuseRedistributeRules(tree).Error() },
	}
	for _, source := range redistribute.SourceNames() {
		registered, ok := redistribute.LookupSource(source)
		require.True(t, ok)
		tree := instanceRuleTree(rootNeedDestination, source)
		// The block of the default instance does not make the protocol run in red.
		tree.SetContainer(rootNeedRoot, NewTree())
		refusal := statement + " import " + source + ": the source " + source + " has no route in the table of a network instance"
		for door, refuse := range doors {
			text := refuse(tree)
			at := strings.Index(text, destination)
			require.GreaterOrEqual(t, at, 0, "%s of %s: %s", door, source, text)
			assert.Contains(t, text, "fix: delete "+statement, "%s of %s", door, source)
			if registered.InstanceRoutes {
				assert.NotContains(t, text, "has no route in the table", "%s of %s", door, source)
				continue
			}
			before := strings.Index(text, refusal)
			require.GreaterOrEqual(t, before, 0, "%s of %s: %s", door, source, text)
			assert.Less(t, before, at, "%s of %s names the source first", door, source)
			// Because this is the sole import under destination, AC-43 prints
			// deleting the destination rather than leaving an empty destination.
			assert.Contains(t, text[:at], "fix: delete "+statement, "%s of %s", door, source)
			assert.NotContains(t, text, "fix: delete "+statement+" import "+source, "%s of %s", door, source)
		}
	}

	plain := rootNeedTree(rootNeedDestination, rootNeedPlainSource, true)
	assert.NoError(t, RefuseRedistributeRules(plain), "the top level accepts a source that states nothing")
	assert.Empty(t, VerifyPluginConfigMapTransition(nil, plain.ToPluginMap()))
}

// TestRefusedImportFixIsAccepted verifies AC-43: when every import of a
// destination is refused, the fix prints `delete ... destination <proto>` and
// applying it leaves a valid config; when only a subset is refused, the fix
// prints `delete ... import <source>` and applying it leaves a valid config.
//
// VALIDATES: spec-vrf-4e-2-bgp-vrf-engine AC-43 -- refused-import destination
// fix in both named network instances and the top-level redistribute block.
// PREVENTS: a fix line that deletes the last import under a destination and
// leaves behind an empty destination block that fails validation.
func TestRefusedImportFixIsAccepted(t *testing.T) {
	registerInstanceRouteSource(t)

	// Case 1: Named instance where EVERY import of destination is refused.
	allRefused := instanceRuleTree(rootNeedDestination, rootNeedPlainSource, rootNeedRoot)
	err := RefuseRedistributeRules(allRefused)
	require.Error(t, err)
	const wantDestFix = "fix: delete network instance red redistribute destination " + rootNeedDestination
	assert.Contains(t, err.Error(), wantDestFix)
	assert.NotContains(t, err.Error(), wantDestFix+" import "+rootNeedPlainSource)

	// Applying the fix (deleting the destination entry) yields an accepted tree.
	redRedist := allRefused.GetContainer(networkinstance.ConfigRoot).
		GetList(networkinstance.InstanceListKey)["red"].
		GetContainer(redistributeRoot)
	redRedist.RemoveListEntry("destination", rootNeedDestination)
	assert.NoError(t, RefuseRedistributeRules(allRefused), "applying destination delete fix must pass")

	// Case 2: Named instance where ONLY A SUBSET of imports is refused.
	partial := instanceRuleTree(rootNeedDestination, rootNeedPlainSource, rootNeedRoot)
	partialDest := partial.GetContainer(networkinstance.ConfigRoot).
		GetList(networkinstance.InstanceListKey)["red"].
		GetContainer(redistributeRoot).
		GetList("destination")[rootNeedDestination]
	partialDest.AddListEntry("import", instanceRouteSource, NewTree())

	err = RefuseRedistributeRules(partial)
	require.Error(t, err)
	const wantImportFix = "fix: delete network instance red redistribute destination " + rootNeedDestination + " import " + rootNeedPlainSource
	assert.Contains(t, err.Error(), wantImportFix)

	// Applying the fix (deleting only the refused import) keeps the valid import and passes.
	partialDest.RemoveListEntry("import", rootNeedPlainSource)
	assert.NoError(t, RefuseRedistributeRules(partial), "applying partial import delete fix must pass")

	// Case 3: Top-level redistribute where EVERY import is refused vs partial.
	topAll := rootNeedTree(rootNeedPlainDestination, rootNeedSource, false)
	err = RefuseRedistributeRules(topAll)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `remove "destination `+rootNeedPlainDestination+`" from the redistribute block`)

	topPartial := rootNeedTree(rootNeedPlainDestination, rootNeedSource, false)
	topPartial.GetContainer(redistributeRoot).GetList("destination")[rootNeedPlainDestination].
		AddListEntry("import", rootNeedPlainSource, NewTree())
	err = RefuseRedistributeRules(topPartial)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `remove "import `+rootNeedSource+`" from the redistribute block`)
}

// VALIDATES: a rule of an instance is accepted when its source can have a route there and
// its destination has its block in the same instance. A name that no protocol declares, and
// a destination that declares no block, are refused with the path of the instance.
// PREVENTS: a check that refuses every instance for ever, and a destination that cannot
// show that it runs in red.
//
// MUTATION: answer the opererr of refuseDestination without the b.scope test, or accept a
// destination with an empty ConfigRoot, or write redistributeRoot in place of b.path in
// refuseUndeclaredDestination.
func TestRedistributeInstanceDestinationNeedsItsBlock(t *testing.T) {
	registerInstanceRouteSource(t)
	accepted := instanceRuleTree(rootNeedDestination, instanceRouteSource, rootNeedRoot)
	assert.NoError(t, RefuseRedistributeRules(accepted))
	// The interface component checks every configuration, and has no default backend on a Mac.
	accepted.GetOrCreateContainer("interface").Set("backend", "kernel")
	assert.Empty(t, VerifyPluginConfigMapTransition(nil, accepted.ToPluginMap()))

	err := RefuseRedistributeRules(instanceRuleTree(rootNeedPlainDestination, instanceRouteSource, rootNeedRoot))
	require.Error(t, err)
	assert.Contains(t, err.Error(), rootNeedPlainDestination+" does not run in network instance red")

	err = RefuseRedistributeRules(instanceRuleTree("rootneed-typo", instanceRouteSource, rootNeedRoot))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `network instance red redistribute: "destination rootneed-typo" names no protocol`)
	assert.Contains(t, err.Error(), `remove "destination rootneed-typo" from the network instance red redistribute block`)
}

// VALIDATES: the rules of the top level state table 254 and those of red state 1001. The
// section of red, which has no table leaf, gives the same rule. An instance with rules and
// no table of its own, and a section that holds the block of another instance, are refused.
// PREVENTS: a rule of red that matches a route of the main table.
//
// MUTATION: write networkinstance.DefaultTableID for the table of an instance in
// redistributeBlocks, drop `b.table = table`, or drop one of the two ValidateTableID calls.
func TestRedistributeRulesStateTheInstanceTable(t *testing.T) {
	registerInstanceRouteSource(t)
	tree := instanceRuleTree(rootNeedDestination, instanceRouteSource)
	tree.SetContainer(redistributeRoot, rootNeedTree(rootNeedDestination, rootNeedPlainSource, false).GetContainer(redistributeRoot))
	rules, err := ExtractRedistributeRules(tree)
	require.NoError(t, err)
	assert.Equal(t, []redistribute.ImportRule{
		{Table: networkinstance.DefaultTableID, Source: rootNeedPlainSource, Destination: rootNeedDestination},
		{Table: 1001, Source: instanceRouteSource, Destination: rootNeedDestination},
	}, rules)

	section := instanceRuleTree(rootNeedDestination, instanceRouteSource)
	section.GetContainer(networkinstance.ConfigRoot).GetList(networkinstance.InstanceListKey)["red"].Set(networkinstance.TableLeaf, "")
	_, err = ExtractRedistributeRules(section)
	require.Error(t, err, "an instance with no table")

	rules, err = ExtractInstanceRedistributeRules(section, "red", 1001)
	require.NoError(t, err)
	assert.Equal(t, []redistribute.ImportRule{{Table: 1001, Source: instanceRouteSource, Destination: rootNeedDestination}}, rules)
	_, err = ExtractInstanceRedistributeRules(section, "red", 0)
	require.Error(t, err, "a section that states no table")
	_, err = ExtractInstanceRedistributeRules(section, "blue", 1002)
	require.Error(t, err, "the block of another instance")
	rules, err = ExtractInstanceRedistributeRules(NewTree(), "red", 1001)
	require.NoError(t, err)
	assert.Empty(t, rules, "a block that is gone")
}
