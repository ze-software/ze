// Design: docs/architecture/plugin/plugin-system.md -- the data plane a network instance needs

package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: AC-10, the declaration: the registered plugin says a named
// instance needs the kernel plane, names the instance and its removal, and
// holds the boot for it. A `network` block with no instance needs no plane.
// PREVENTS: a VPP router that starts without the instance and puts its
// interfaces in the default one.
func TestNetworkInstanceDataPlaneDeclaration(t *testing.T) {
	registration := registry.LookupWithoutYANG(pluginName)
	require.NotNil(t, registration)
	require.Len(t, registration.DataPlaneFeatures, 1)
	feature := registration.DataPlaneFeatures[0]
	assert.Equal(t, []string{"kernel", "vpp"}, feature.Planes)
	assert.Equal(t, "network instances need the kernel or vpp data plane", feature.Why)
	assert.Equal(t, []string{"network/instance"}, feature.DisablePaths)
	assert.Equal(t, feature.DisablePaths, registration.BootHoldRoots)

	instance := func(names ...string) map[string]any {
		entries := make(map[string]any, len(names))
		for _, name := range names {
			entries[name] = map[string]any{"table": "1001"}
		}
		return map[string]any{"network": map[string]any{"instance": entries}}
	}
	assert.Equal(t, registry.DataPlaneFeatureUse{
		InUse: true, ConfigPath: "network instance blue", SecondFix: "delete network instance blue",
	}, feature.InUse(instance("red", "blue")))
	for name, tree := range map[string]map[string]any{
		"no network block":    {},
		"empty network block": {"network": map[string]any{}},
		"empty instance list": instance(),
	} {
		assert.Zero(t, feature.InUse(tree), name)
	}
}
