package networkinstance

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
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
	assert.Contains(t, reg.OptionalDependencies, "firewall")
	require.NotEmpty(t, reg.ConfigNeeds)
	assert.Contains(t, reg.ConfigNeeds, registry.ConfigNeed{
		Path:      []string{"network", "instance"},
		Value:     registry.AnyValue,
		Providers: []string{"firewall"},
	})
}

// VALIDATES: the registered `show network instance` completes its one argument with
// the names of the running instances, so each surface that asks for that argument
// offers them.
// PREVENTS: `ze cli`, SSH and the web interface with no instance name to offer.
//
// MUTATION: drop Complete from the RPC registration, or its test of completed.
func TestShowNetworkInstanceCompletesTheNames(t *testing.T) {
	t.Cleanup(command.ReplaceNetworkInstancesForTest(func() []command.NetworkInstance {
		return []command.NetworkInstance{{Name: "default", TableID: 254}, {Name: "red", TableID: 1001}}
	}))
	registrations := plugindispatch.AllBuiltinRPCs()
	at := slices.IndexFunc(registrations, func(rpc plugindispatch.RPCRegistration) bool {
		return rpc.PluginCommand == cmdShowNetworkInstance
	})
	require.GreaterOrEqual(t, at, 0)
	complete := registrations[at].Complete
	require.NotNil(t, complete)
	assert.Equal(t, []plugindispatch.Completion{
		{Value: "default", ShortHelp: "Network instance"},
		{Value: "red", ShortHelp: "Network instance"},
	}, complete(nil, nil))
	assert.Empty(t, complete(nil, []string{"red"}))
}
