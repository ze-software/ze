// Design: docs/architecture/plugin/plugin-system.md -- boot startup avoids full-YANG registry clones.
// Related: startup.go -- registryRow, selectedPluginGraph, registryConfigReads, registryConfigRoots.
// Related: startup_autoload.go -- bootChosenFIB, appendHeldNeedProvidersWithReasons.
// Related: startup_optional.go -- requiredClosure, optionalOnlyStartups, droppedHardDependency, startupRegistrationNameFor.

package server

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config/yang/model"
	plugin "github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// TestStartupBootPathsCauseZeroFullHandouts verifies that boot-path registry
// queries in plugin/server never call full-YANG Lookup or All.
//
// VALIDATES: bootChosenFIB, selectedPluginGraph, registryRow,
// registryConfigReads, registryConfigRoots, requiredClosure,
// optionalOnlyStartups, droppedHardDependency, startupRegistrationNameFor, and
// appendHeldNeedProvidersWithReasons cause 0 increments to registry.FullHandouts.
// PREVENTS: Regression to full-YANG reflection cloning during daemon startup.
func TestStartupBootPathsCauseZeroFullHandouts(t *testing.T) {
	saved := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(saved) })
	registry.Reset()

	const (
		fibName   = "boot-fib"
		depName   = "boot-dep"
		ownerName = "boot-owner"
		ownerRoot = "owner"
	)

	noopEngine := func(net.Conn) int { return 0 }
	noopCLI := func([]string) int { return 0 }

	require.NoError(t, registry.Register(registry.Registration{
		Name:        fibName,
		Description: "test FIB plugin",
		ProgramsFIB: true,
		DataPlane:   "kernel",
		YANG:        &model.Module{Name: "ze-boot-fib"},
		RunEngine:   noopEngine,
		CLIHandler:  noopCLI,
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:        depName,
		Description: "test dependency plugin",
		YANG:        &model.Module{Name: "ze-boot-dep"},
		RunEngine:   noopEngine,
		CLIHandler:  noopCLI,
	}))
	require.NoError(t, registry.Register(registry.Registration{
		Name:                 ownerName,
		Description:          "test owner plugin",
		YANG:                 &model.Module{Name: "ze-boot-owner"},
		ConfigRoots:          []string{ownerRoot},
		ConfigReads:          []string{"pki"},
		Dependencies:         []string{depName},
		OptionalDependencies: []string{fibName},
		ConfigNeeds: []registry.ConfigNeed{{
			Path:      []string{ownerRoot, "fib"},
			Value:     "true",
			Providers: []string{fibName},
		}},
		RunEngine:  noopEngine,
		CLIHandler: noopCLI,
	}))

	s, err := NewServer(&ServerConfig{
		Plugins: []plugin.PluginConfig{
			{Name: ownerName, Internal: true},
		},
		ConfigNeedHolds: func(string, registry.ConfigNeed) bool { return true },
	}, nil)
	require.NoError(t, err)

	ownerCfg := plugin.PluginConfig{Name: ownerName, Internal: true}
	depCfg := plugin.PluginConfig{Name: depName, Internal: true}
	fibCfg := plugin.PluginConfig{Name: fibName, Internal: true}
	cfgs := []plugin.PluginConfig{ownerCfg, depCfg, fibCfg}

	before := registry.FullHandouts()

	chosen := s.bootChosenFIB([]string{fibName})
	assert.Equal(t, []string{fibName}, chosen)

	graph := selectedPluginGraph(cfgs)
	assert.Contains(t, graph[keytest.Default(ownerName)], keytest.Default(depName))
	assert.Contains(t, graph[keytest.Default(ownerName)], keytest.Default(fibName))

	row := registryRow(ownerCfg)
	require.NotNil(t, row)
	assert.Nil(t, row.YANG)
	assert.Equal(t, []string{"pki"}, registryConfigReads(ownerCfg))
	assert.Equal(t, []string{ownerRoot}, registryConfigRoots(ownerCfg))

	closure := requiredClosure([]string{ownerName}, func(string, registry.ConfigNeed) bool { return true })
	assert.True(t, closure[depName])
	assert.True(t, closure[fibName])

	optional := s.optionalOnlyStartups(cfgs, configureConfig{initialBoot: true})
	assert.Empty(t, optional)

	proc := process.NewProcess(ownerCfg)
	assert.Equal(t, depName, droppedHardDependency(proc, map[instancekey.Key]bool{keytest.Default(depName): true}))
	assert.Equal(t, ownerName, startupRegistrationNameFor(ownerCfg))

	providers := appendHeldNeedProvidersWithReasons(
		nil,
		map[string]bool{},
		func(string, registry.ConfigNeed) bool { return true },
		func(name string) bool { return name == ownerName },
		map[string]AutoLoadReason{},
	)
	assert.Equal(t, []string{fibName}, providers)

	after := registry.FullHandouts()
	assert.Equal(t, before, after, "boot startup paths must not increment registry.FullHandouts")
}
