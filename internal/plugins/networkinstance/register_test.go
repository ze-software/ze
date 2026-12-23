package networkinstance

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin/registry"
)

// VALIDATES: a config with a `network` block starts the interface component, with or without
// an `interface` block.
// PREVENTS: a network instance that is accepted and that nobody makes.
//
// MUTATION: drop Dependencies from the registration.
func TestNetworkInstanceNeedsTheInterfaceComponent(t *testing.T) {
	reg := registry.LookupWithoutYANG(pluginName)
	require.NotNil(t, reg)
	assert.Contains(t, reg.Dependencies, interfaceSection)
}
