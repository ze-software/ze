// Design: docs/architecture/cli/command-namespacing.md -- a leaf that names a network instance

package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/test/yangtest"
)

// VALIDATES: A-4 and AC-1: a leaf of type network-instance-name takes default
// and the configured names, and the interface leaf-list of an instance takes
// the interfaces the config declares. Both refuse any other name.
// PREVENTS: a reference to an instance or an interface that does not exist.
//
// MUTATION: take ze:reference off network-instance-name in ze-types.yang and
// regenerate the YANG glue, and the leaf offers no instance and takes "green".
func TestNetworkInstanceReferenceSource(t *testing.T) {
	t.Run("instance name", func(t *testing.T) {
		t.Cleanup(yangtest.UseModule(t, "ze-probe-instance-name.yang", `module ze-probe-instance-name {
    yang-version 1.1;
    namespace "urn:ze:probe:instance-name";
    prefix probe;
    import ze-network-instance-conf { prefix network-instance; }
    import ze-extensions { prefix ze; }
    import ze-types { prefix zt; }
    augment "/network-instance:network" {
        leaf probe-member {
            type zt:network-instance-name;
            description "A leaf that names a network instance.";
            ze:help "Test network instance.";
        }
    }
}`))
		validator, err := config.YANGValidator()
		require.NoError(t, err)

		network := map[string]any{}
		root := map[string]any{"network": network}
		leaf := []string{"network", "probe-member"}
		assert.Equal(t, []string{"default"}, validator.ReferenceInstances(root, leaf))

		network["instance"] = map[string]any{
			"red":  map[string]any{"table": "1001"},
			"blue": map[string]any{"table": "1002"},
		}
		assert.Equal(t, []string{"blue", "default", "red"}, validator.ReferenceInstances(root, leaf))

		for _, name := range []string{"default", "blue", "red"} {
			network["probe-member"] = name
			assert.Empty(t, validator.ValidateReferences(root), name)
		}
		network["probe-member"] = "green"
		failures := validator.ValidateReferences(root)
		require.Len(t, failures, 1)
		assert.Contains(t, failures[0].Message, `no network instance is named "green"`)
		assert.Contains(t, failures[0].Message, "the network instances of this config are default, blue, red")
	})

	t.Run("configured interface", func(t *testing.T) {
		const interfaces = "interface { ethernet eth0 { unit 100 { vlan-id 100; } } veth veth0 { peer veth1; } dummy dum0 { } } "
		validator, err := config.YANGValidator()
		require.NoError(t, err)

		held, err := config.ParseTreeForValidation(interfaces +
			"network { instance red { table 1001; interface [ eth0 eth0.100 veth0 veth1 dum0 ]; } }")
		require.NoError(t, err)
		assert.Empty(t, validator.ValidateReferences(held.ToPluginMap()))

		for _, name := range []string{"eth9", "eth0.200"} {
			absent, err := config.ParseTreeForValidation(interfaces +
				"network { instance red { table 1001; interface [ eth0 " + name + " ]; } }")
			require.NoError(t, err)
			failures := validator.ValidateReferences(absent.ToPluginMap())
			require.Len(t, failures, 1, name)
			assert.Contains(t, failures[0].Message, `interface "`+name+`" is not configured`)
		}
	})
}
