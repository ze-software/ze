// Design: docs/architecture/firewall/README.md -- what a refused commit leaves in the dataplane, the registry and the engine
// Related: engine.go -- OnConfigApply
// Related: engine_refused_commit_test.go -- installScripted, commitConfig

//go:build linux

package firewall

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// VALIDATES: a commit that deletes the firewall block removes the tables. When the
// dataplane refuses it, the tables, their registration and the flush option stay, and the
// rollback of one that was accepted puts them back.
// PREVENTS: a refused deletion that the next reconcile of another owner completes, which
// leaves the router with no firewall.
// MUTATION: registerConfigTables with keepAlways turns the refused deletion red.
//
// The test is for Linux because a config with no firewall block then has a backend, the
// OS default, and the running config has to name the same one.
func TestCommitThatDeletesTheFirewallBlock(t *testing.T) {
	resetBackends()
	backend := installScripted(t, defaultBackendName)[0]
	call := startConfigEngine(t, refusedCommitConfig(defaultBackendName, "kept", false, ""))
	kept := []string{tableNamePrefix + "kept"}

	backend.script(func([]string) (bool, error) { return false, errTestRefusal })
	require.ErrorContains(t, commitConfig(t, call, `{}`), errTestRefusal.Error())
	holds, _ := backend.state()
	require.Equal(t, kept, holds)
	require.Equal(t, kept, tableNames(registeredTables(ConfigRoot)))
	require.False(t, FlushOnShutdownEnabled())

	backend.script(nil)
	require.NoError(t, commitConfig(t, call, `{}`))
	holds, _ = backend.state()
	require.Empty(t, holds)
	require.Empty(t, registeredTables(ConfigRoot))
	require.True(t, FlushOnShutdownEnabled())

	require.NoError(t, rollBack(call))
	holds, _ = backend.state()
	require.Equal(t, kept, holds)
	require.False(t, FlushOnShutdownEnabled())
}
