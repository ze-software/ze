package server

import (
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// TestFilterPeersWaitOutlivesTheProcess proves the engine still knows whether a
// filter holds its peers back once the plugin that declared it has gone.
//
// VALIDATES: the running plugin answers first, then its last Stage 1, and a
// filter nobody declared answers declared=false.
// PREVENTS: the peers of a filter that never asked for the wait being held
// while its plugin restarts, and a waiting filter forgotten when it crashes.
func TestFilterPeersWaitOutlivesTheProcess(t *testing.T) {
	const endpoint = "peers-wait-test"
	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)
	s.procManager.Store(process.NewProcessManager(nil))

	filters := func(waits bool) []plugin.FilterRegistration {
		return []plugin.FilterRegistration{
			{DeclaredFilter: registry.DeclaredFilter{Name: "lists", Direction: rpc.FilterImport}, PeersWait: waits},
			{DeclaredFilter: registry.DeclaredFilter{Name: "plain", Direction: rpc.FilterImport}},
		}
	}
	check := func(filter string, wantWait, wantDeclared bool) {
		t.Helper()
		peersWait, declared := s.FilterPeersWait(endpoint, filter)
		assert.Equal(t, wantWait, peersWait, "%s: peers wait", filter)
		assert.Equal(t, wantDeclared, declared, "%s: declared", filter)
	}

	check("lists", false, false)

	s.filterDeclarations.record(endpoint, filters(true))
	check("lists", true, true)
	check("plain", false, true)
	check("absent", false, false)

	proc := process.NewProcess(plugin.PluginConfig{Name: endpoint})
	proc.SetRegistration(&plugin.PluginRegistration{Done: true, Filters: filters(false)})
	require.NoError(t, s.procManager.Load().AddProcess(endpoint, proc))
	check("lists", false, true)

	s.filterDeclarations.record(endpoint, nil)
	s.filterDeclarations.forget("never declared")
	assert.Nil(t, s.filterDeclarations.find(endpoint, "lists"))
}

// TestFilterPeersWaitReadsACompiledRegistration proves a compiled-in plugin
// that never reached Stage 1 still says whether its filters hold peers back.
//
// VALIDATES: the registration's own declaration answers, a name pattern
// included, and a filter it does not serve is undeclared.
// PREVENTS: a peer starting unfiltered because its plugin failed to start.
func TestFilterPeersWaitReadsACompiledRegistration(t *testing.T) {
	compiled := []rpc.FilterDecl{
		{Name: "plain", Direction: rpc.FilterImport},
		{NamePattern: "[0-9]+", Direction: rpc.FilterImport, PeersWait: true},
	}
	snapshot := registry.Snapshot()
	t.Cleanup(func() { registry.Restore(snapshot) })
	const name = "peers-wait-compiled-test"
	require.NoError(t, registry.Register(registry.Registration{
		Name:        name,
		Description: "peers-wait declaration test fixture",
		RunEngine:   func(net.Conn) int { return 0 },
		CLIHandler:  func([]string) int { return 0 },
		Filters:     compiled,
	}))

	s, err := NewServer(&ServerConfig{}, nil)
	require.NoError(t, err)

	peersWait, declared := s.FilterPeersWait(name, "65001")
	assert.True(t, peersWait)
	assert.True(t, declared)
	peersWait, declared = s.FilterPeersWait(name, "plain")
	assert.False(t, peersWait)
	assert.True(t, declared)
	_, declared = s.FilterPeersWait(name, "absent")
	assert.False(t, declared)
}
