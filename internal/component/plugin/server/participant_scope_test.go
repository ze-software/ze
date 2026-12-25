// Design: docs/architecture/config/transaction-protocol.md -- which copy of a plugin takes part in a commit
// Related: reload_tx.go -- buildTxInputsWithDeferred
// Related: plugin_graph.go -- implementationOf

package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// VALIDATES: each participant of a commit has the key of its process, and names the
// registration that the process runs, not the label that the config gives it.
// PREVENTS: a participant that states no network instance, and a renamed plugin that the
// dependencies of another registration do not find.
//
// MUTATION: leave Scope out of either Participant that buildTxInputsWithDeferred makes;
// set Implementation to the name of the process; answer deps.Name for a program that is not
// compiled in.
func TestParticipantNamesItsProcessAndRegistration(t *testing.T) {
	snap := registry.Snapshot()
	registry.Reset()
	t.Cleanup(func() { registry.Restore(snap) })
	registerOptionalStub(t, &registry.Registration{Name: "role"})

	renamed := process.NewProcess(plugin.PluginConfig{Name: "edge-role", Internal: true, Run: "ze.role"})
	foreign := process.NewProcess(plugin.PluginConfig{Name: "prober", Run: "/usr/local/bin/prober"})
	for _, proc := range []*process.Process{renamed, foreign} {
		proc.SetRegistration(&plugin.PluginRegistration{WantsConfigRoots: []string{"bgp"}})
	}
	deferred := process.NewProcess(plugin.PluginConfig{Name: "late-role", Internal: true, Run: "ze.role"})

	participants, _, _, err := buildTxInputsWithDeferred([]affectedPlugin{{proc: renamed}, {proc: foreign}},
		[]*process.Process{deferred}, &config.ConfigDiff{}, nil, nil)
	require.NoError(t, err)
	require.Len(t, participants, 3)
	for i, want := range []struct{ name, implementation string }{
		{"edge-role", "role"}, {"prober", "prober"}, {"late-role", "role"},
	} {
		key, err := participants[i].Key()
		require.NoError(t, err, want.name)
		assert.Equal(t, keytest.Default(want.name), key)
		assert.Equal(t, want.implementation, participants[i].Implementation, want.name)
		assert.False(t, participants[i].PerInstance, want.name)
	}
}
