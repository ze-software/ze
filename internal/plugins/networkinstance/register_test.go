package networkinstance

import (
	"bytes"
	"log/slog"
	"net"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/diagnostic"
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

// VALIDATES: network-instance declares that it runs inside the daemon only, which
// config validation (`process separate`), the process start, and `ze doctor` read,
// and registers no CLI handler so cli.Run refuses `ze plugin network-instance`.
// PREVENTS: a configuration that gives network-instance a separate process being
// accepted and losing in-process registry updates and VPP table inspection.
func TestNetworkInstanceRunsInProcessOnly(t *testing.T) {
	reg := registry.LookupWithoutYANG(pluginName)
	require.NotNil(t, reg, "network-instance must be registered by init()")
	assert.True(t, reg.RunsInProcessOnly, "network-instance must declare RunsInProcessOnly")
	assert.Nil(t, reg.CLIHandler, "network-instance must leave the refusal of `ze plugin network-instance` to cli.Run")
}

// VALIDATES: the engine refuses a connection that carries no in-process bridge
// (sdk.Plugin.IsInternal), returns 1 immediately, and logs the problem, doctor
// code, and internal endpoint fix.
// PREVENTS: a separate network-instance connecting without access to the daemon's
// registry or VPP interface backend.
func TestNetworkInstanceEngineRefusesASeparateProcess(t *testing.T) {
	previousLogger := logger()
	t.Cleanup(func() { setLogger(previousLogger) })

	var logged bytes.Buffer
	setLogger(slog.New(slog.NewTextHandler(&logged, nil)))

	pluginEnd, engineEnd := net.Pipe()
	t.Cleanup(func() {
		pluginEnd.Close() //nolint:errcheck // test cleanup
		engineEnd.Close() //nolint:errcheck // test cleanup
	})

	exited := make(chan int, 1)
	go func() { exited <- runNetworkInstancePlugin(pluginEnd) }()

	select {
	case code := <-exited:
		assert.Equal(t, 1, code)
	case <-time.After(2 * time.Second):
		engineEnd.Close() //nolint:errcheck // unblock engine on timeout
		<-exited
		t.Fatal("the engine waits instead of refusing a separate process")
	}

	assert.Contains(t, logged.String(), "level=ERROR")
	assert.Contains(t, logged.String(), "cannot run as a process of its own")
	assert.Contains(t, logged.String(), "code="+diagnostic.CodeDoctorPluginExternalUnsupported)
	assert.Contains(t, logged.String(), "bus { endpoint network-instance { internal network-instance; } }")
}
