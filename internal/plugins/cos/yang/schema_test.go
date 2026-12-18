// Design: docs/architecture/config/yang-config-design.md -- ownership of shared config nodes.

//go:build ze_cos

package yang_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
	"github.com/ze-software/ze/internal/component/config/yang/coreyang"
	ifaceyang "github.com/ze-software/ze/internal/component/iface/yang"
	policyyang "github.com/ze-software/ze/internal/component/policy/yang"
	_ "github.com/ze-software/ze/internal/plugins/cos/yang" // Register the CoS schema.
)

// TestCosAddsToTheInterfaceListsItDoesNotRedefine compares the schema with CoS
// linked to a schema lowered from the interface module and the policy module it
// imports, with no CoS module.
// VALIDATES: CoS adds profile leaves to the interface lists and units while
// each list keeps the interface owner's declarations.
// PREVENTS: CoS winning a schema merge and discarding the interface list's
// constraints or help.
func TestCosAddsToTheInterfaceListsItDoesNotRedefine(t *testing.T) {
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(coreyang.ZeTypes, coreyang.ZeExtensions))
	require.NoError(t, loader.AddModuleFromText("ze-policy-conf.yang", policyyang.ZePolicyConf.SourceText()))
	require.NoError(t, loader.AddModuleFromText("ze-iface-conf.yang", ifaceyang.ZeIfaceConf.SourceText()))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	ownerSchema, err := config.SchemaOf(resolved)
	require.NoError(t, err)

	shippedSchema, err := config.YANGSchema()
	require.NoError(t, err)

	ownerRoot, ok := ownerSchema.Get("interface").(*config.ContainerNode)
	require.True(t, ok, "the interface module must declare the interface root")
	shippedRoot, ok := shippedSchema.Get("interface").(*config.ContainerNode)
	require.True(t, ok, "the registered modules must build the interface root")
	assert.Equal(t, ownerRoot.ShortHelp, shippedRoot.ShortHelp)
	assert.Equal(t, ownerRoot.Description, shippedRoot.Description)

	for _, listName := range []string{"ethernet", "veth", "dummy", "bridge"} {
		t.Run(listName, func(t *testing.T) {
			owner, ok := ownerRoot.Get(listName).(*config.ListNode)
			require.True(t, ok, "the interface module must declare the list")
			shipped, ok := shippedRoot.Get(listName).(*config.ListNode)
			require.True(t, ok, "the registered modules must build the list")
			require.NotNil(t, owner.KeyLeaf)

			assert.Equal(t, owner.ShortHelp, shipped.ShortHelp, "list help")
			assert.Equal(t, owner.Description, shipped.Description, "list description")
			assert.Equal(t, owner.Required, shipped.Required, "required fields")
			assert.Equal(t, owner.Suggest, shipped.Suggest, "suggested fields")
			assert.Equal(t, owner.Unique, shipped.Unique, "unique constraints")
			assert.Equal(t, owner.Related, shipped.Related, "related tools")
			assert.Equal(t, owner.DisplayKey, shipped.DisplayKey, "display key")
			assert.Equal(t, owner.Listener, shipped.Listener, "listener")
			assert.Equal(t, owner.Backend, shipped.Backend, "backends")
			assert.Equal(t, owner.KeyName, shipped.KeyName, "key name")
			assert.Equal(t, owner.KeyLeaf, shipped.KeyLeaf, "key leaf")

			unit, ok := shipped.Get("unit").(*config.ListNode)
			require.True(t, ok, "the interface must keep its units")
			for _, parent := range []*config.ListNode{shipped, unit} {
				leaf, ok := parent.Get("class-of-service").(*config.LeafNode)
				require.True(t, ok, "CoS must add a profile reference under both the interface and its unit")
				assert.Equal(t, config.TypeString, leaf.Type)
			}
		})
	}
}
