package policy

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/configorder"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// testPolicyListAugments holds the minimal YANG list definitions that the
// registry tests expect under /policy:policy when not already registered by
// linked plugin packages in the test binary.
var testPolicyListAugments = []struct {
	name string
	yang string
}{
	{
		name: "test-filter-a",
		yang: `        list test-filter-a {
            ze:filter;
            key "name";
            leaf name { type string; }
        }`,
	},
	{
		name: "test-filter-b",
		yang: `        list test-filter-b {
            ze:filter;
            key "name";
            leaf name { type string; }
        }`,
	},
	{
		name: "route",
		yang: `        list route {
            key "name";
            ze:help "A named policy route applied to ingress interfaces.";
            leaf name { type string; }
        }`,
	},
}

// policySchema loads the real policy root, augmenting only the test lists that
// are not already registered by linked plugin modules in the test binary.
func policySchema(t *testing.T) *config.ContainerNode {
	t.Helper()
	base, err := config.YANGSchema()
	require.NoError(t, err)
	baseRoot, ok := base.Get(RootName).(*config.ContainerNode)
	require.True(t, ok, "the policy root must be a container in the loaded schema")

	var missing []string
	for _, item := range testPolicyListAugments {
		if !baseRoot.Has(item.name) {
			missing = append(missing, item.yang)
		}
	}
	if len(missing) == 0 {
		return baseRoot
	}

	module := "module ze-policy-registry-test {\n" +
		"    namespace \"urn:ze:policy-registry-test\";\n" +
		"    prefix prt;\n" +
		"    import ze-extensions { prefix ze; }\n" +
		"    import ze-policy-conf { prefix policy; }\n" +
		"    augment \"/policy:policy\" {\n" +
		strings.Join(missing, "\n") + "\n" +
		"    }\n" +
		"}"
	modules, err := yangtest.ExternalModules(map[string]string{
		"ze-policy-registry-test.yang": module,
	})
	require.NoError(t, err)
	resolved, err := config.JoinExternalModules(modules)
	require.NoError(t, err)
	schema, err := config.SchemaOf(resolved)
	require.NoError(t, err)
	root, ok := schema.Get(RootName).(*config.ContainerNode)
	require.True(t, ok, "the policy root must be a container in the loaded schema")
	return root
}

// TestPolicyRegistryDiscoversByMarker: only lists marked ze:filter are filter
// types. Method: load the YANG with a marked and an unmarked list under the
// policy root, add one entry to each, and check which become instances.
func TestPolicyRegistryDiscoversByMarker(t *testing.T) {
	tree := config.NewTree()
	tree.AddListEntry("test-filter-a", "CUSTOMERS", config.NewTree())
	tree.AddListEntry("route", "R", config.NewTree())

	reg, err := BuildRegistry(tree, policySchema(t))
	require.NoError(t, err)
	assert.Equal(t, []string{"CUSTOMERS"}, reg.Names())

	inst, ok := reg.Lookup("CUSTOMERS")
	require.True(t, ok)
	assert.Equal(t, "CUSTOMERS", inst.Name)
	assert.Equal(t, "test-filter-a", inst.Type)

	_, ok = reg.Lookup("R")
	assert.False(t, ok, "a policy route entry is never a filter instance")

	assert.True(t, reg.IsFilterType("test-filter-a"))
	assert.True(t, reg.IsFilterType(StatementFilterType))
	assert.False(t, reg.IsFilterType("route"))
}

// TestPolicyRegistryRefusesNonFilterReference: a chain naming a policy
// routing entry is refused naming what that entry is (AC-3).
func TestPolicyRegistryRefusesNonFilterReference(t *testing.T) {
	tree := config.NewTree()
	tree.AddListEntry("route", "R", config.NewTree())

	reg, err := BuildRegistry(tree, policySchema(t))
	require.NoError(t, err)

	err = reg.ValidateName("R", "peer 192.0.2.1 import filters")
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, `"R"`)
	assert.Contains(t, msg, "policy route")
	assert.Contains(t, msg, "not a filter")

	err = reg.ValidateName("MISSING", "peer 192.0.2.1 import filters")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown filter "MISSING"`)
	assert.Contains(t, err.Error(), "peer 192.0.2.1 import filters")

	assert.NoError(t, reg.ValidateName("rpki:validate", "peer 192.0.2.1 import filters"),
		"an external plugin filter is resolved at runtime, not at parse")
}

// TestPolicyRegistryDuplicateName: one instance name under two filter types
// is refused, naming both types.
func TestPolicyRegistryDuplicateName(t *testing.T) {
	tree := config.NewTree()
	tree.AddListEntry("test-filter-a", "X", config.NewTree())
	tree.AddListEntry("test-filter-b", "X", config.NewTree())

	_, err := BuildRegistry(tree, policySchema(t))
	require.Error(t, err)
	msg := err.Error()
	assert.Contains(t, msg, `"X"`)
	assert.True(t, strings.Contains(msg, "test-filter-a") && strings.Contains(msg, "test-filter-b"), msg)
}

// TestPolicyRegistryEmpty: an absent policy root yields a usable empty registry.
func TestPolicyRegistryEmpty(t *testing.T) {
	reg, err := BuildRegistry(nil, policySchema(t))
	require.NoError(t, err)
	assert.Equal(t, 0, reg.Len())
	assert.Empty(t, reg.Names())
}

// TestPolicyRegistryNilSchema: a missing policy schema is refused with an
// error, never a panic or an empty registry. Method: build from an empty tree
// and a nil schema.
func TestPolicyRegistryNilSchema(t *testing.T) {
	_, err := BuildRegistry(config.NewTree(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "no schema")
}

// TestPolicyRegistryNamesSorted: Names answers in sorted order whatever the
// insertion order. Method: insert "B" then "A" and check count and order.
func TestPolicyRegistryNamesSorted(t *testing.T) {
	tree := config.NewTree()
	tree.AddListEntry("test-filter-a", "B", config.NewTree())
	tree.AddListEntry("test-filter-a", "A", config.NewTree())

	reg, err := BuildRegistry(tree, policySchema(t))
	require.NoError(t, err)
	assert.Equal(t, 2, reg.Len())
	assert.Equal(t, []string{"A", "B"}, reg.Names())
}

// TestPolicyRegistryNamesOfOneListType: NamesOf answers, sorted, the names
// held under one list type, its filter instances and its pure-data entries,
// and nothing of another type. Method: two filter instances of one type, one
// of another, and two data entries added through AddData.
//
// VALIDATES: the names a refusal of an unknown list lists.
// PREVENTS: a refusal listing another type's names, or none at all.
func TestPolicyRegistryNamesOfOneListType(t *testing.T) {
	tree := config.NewTree()
	tree.AddListEntry("test-filter-a", "B", config.NewTree())
	tree.AddListEntry("test-filter-a", "A", config.NewTree())
	tree.AddListEntry("test-filter-b", "C", config.NewTree())

	reg, err := BuildRegistry(tree, policySchema(t))
	require.NoError(t, err)
	reg.AddData("data-list", "y", map[string]any{})
	reg.AddData("data-list", "x", map[string]any{})

	assert.Equal(t, []string{"A", "B"}, reg.NamesOf("test-filter-a"))
	assert.Equal(t, []string{"C"}, reg.NamesOf("test-filter-b"))
	assert.Equal(t, []string{"x", "y"}, reg.NamesOf("data-list"))
	assert.Empty(t, reg.NamesOf("absent-list"))
}

// TestPolicyRegistryKeepsEntryOrder: an instance's config carries the order the
// operator wrote its list entries in, so ordered rules or entries compiled from
// the registry evaluate in that order and a list of two entries is not refused.
// Method: build a filter instance of two entries written against their key
// order, and read its config back through configorder.Entries.
func TestPolicyRegistryKeepsEntryOrder(t *testing.T) {
	list := config.NewTree()
	list.AddListEntry("entry", "10.0.2.0/24", config.NewTree())
	list.AddListEntry("entry", "0.0.0.0/0", config.NewTree())
	tree := config.NewTree()
	tree.AddListEntry("test-filter-a", "NO-TEN-TWO", list)

	reg, err := BuildRegistry(tree, policySchema(t))
	require.NoError(t, err)
	inst, ok := reg.Lookup("NO-TEN-TWO")
	require.True(t, ok)
	entries, err := configorder.Entries(inst.Config, "entry", "prefix")
	require.NoError(t, err)
	keys := make([]string, 0, len(entries))
	for _, entry := range entries {
		keys = append(keys, entry.Key)
	}
	assert.Equal(t, []string{"10.0.2.0/24", "0.0.0.0/0"}, keys)
}
