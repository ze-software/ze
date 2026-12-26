package server

import (
	"net"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
)

var registerDeferredDepFixtureOnce sync.Once

// VALIDATES: AC-3 -- adding a new config root (`firewall`) while a running
// dependency (`vpp`) subscribes to that root in WantsConfigRoots defers
// auto-loading the new consumer and its transitive dependents until after
// the config transaction updates the running dependency (e.g., VPP restarts
// with acl_plugin.so).
// PREVENTS: auto-loaded `firewall` running OnConfigure against an old VPP
// process without acl_plugin.so before `vpp` receives the reload transaction.
func TestPartitionReloadAutoLoadDefersBehindUpdatingDependency(t *testing.T) {
	const (
		depName      = "test-reload-dep-vpp"
		consumerName = "test-reload-consumer-fw"
		childName    = "test-reload-child-fw-irr"
		indepName    = "test-reload-indep-irr"
	)
	run := func(_ net.Conn) int { return 0 }
	cli := func([]string) int { return 0 }
	var regErr error
	registerDeferredDepFixtureOnce.Do(func() {
		for _, reg := range []registry.Registration{
			{Name: depName, Description: "test dep vpp", RunEngine: run, CLIHandler: cli, ConfigRoots: []string{"test-vpp"}},
			{Name: consumerName, Description: "test consumer fw", RunEngine: run, CLIHandler: cli, ConfigRoots: []string{"test-fw"}, OptionalDependencies: []string{depName}},
			{Name: childName, Description: "test child fw-irr", RunEngine: run, CLIHandler: cli, ConfigRoots: []string{"test-fw-irr"}, Dependencies: []string{consumerName, indepName}},
			{Name: indepName, Description: "test indep irr", RunEngine: run, CLIHandler: cli, ConfigRoots: []string{"test-irr"}},
		} {
			if err := registry.Register(reg); err != nil {
				regErr = err
				return
			}
		}
	})
	require.NoError(t, regErr)

	pm := process.NewProcessManager(nil)
	depProc := process.NewProcess(plugin.PluginConfig{
		Name:           depName,
		CompiledPlugin: depName,
		Internal:       true,
	})
	depProc.SetRegistration(&plugin.PluginRegistration{
		Name:             depName,
		WantsConfigRoots: []string{"test-vpp", "test-fw"},
	})
	require.NoError(t, pm.Add(depName, depProc))

	entries := []AutoLoadedEndpoint{
		{Config: plugin.PluginConfig{Name: indepName, CompiledPlugin: indepName, Internal: true}},
		{Config: plugin.PluginConfig{Name: consumerName, CompiledPlugin: consumerName, Internal: true}},
		{Config: plugin.PluginConfig{Name: childName, CompiledPlugin: childName, Internal: true}},
	}

	// When addedRoots contains "test-fw" (subscribed by running depName),
	// consumerName and childName defer behind the transaction while indepName
	// starts immediately.
	immediate, deferred := partitionReloadAutoLoad(pm, entries, []string{"test-fw"}, nil)
	require.Equal(t, []string{indepName}, autoLoadedNames(immediate))
	require.Equal(t, []string{consumerName, childName}, autoLoadedNames(deferred))

	// When addedRoots does NOT intersect depName's WantsConfigRoots, nothing defers.
	immediate2, deferred2 := partitionReloadAutoLoad(pm, entries, []string{"test-unrelated"}, nil)
	require.Equal(t, []string{indepName, consumerName, childName}, autoLoadedNames(immediate2))
	require.Empty(t, deferred2)
}
