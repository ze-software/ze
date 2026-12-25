package server

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
)

// VALIDATES: the copies of one plugin in two network instances restart
// independently, one copy has one restart at a time, and a key that states no
// instance reserves nothing.
// PREVENTS: the restart of one copy refusing or delaying that of the other.
//
// MUTATION: reserve under plugin.DefaultKey(key.Name()) in reserveLocked and
// read the same in acquire; drop the Validate check of acquire or of waitFor.
func TestTwoInstancesRestartIndependently(t *testing.T) {
	inDefault, inRed := keytest.Default("role"), keytest.Named("red", "role")
	var set restartControllerSet

	first, err := set.acquire(inDefault)
	require.NoError(t, err)
	second, err := set.acquire(inRed)
	require.NoError(t, err, "the other copy restarts now")
	_, err = set.acquire(inRed)
	require.ErrorIs(t, err, errRestartControllerBusy)

	first.release()
	third, err := set.waitFor(t.Context(), inDefault)
	require.NoError(t, err)
	_, err = set.acquire(inRed)
	require.ErrorIs(t, err, errRestartControllerBusy, "releasing one copy does not release the other")
	third.release()
	second.release()
	assert.Empty(t, set.active)

	_, err = set.acquire(instancekey.Key{})
	require.ErrorIs(t, err, instancekey.ErrUnstated)
	_, err = set.waitFor(t.Context(), instancekey.Key{})
	require.ErrorIs(t, err, instancekey.ErrUnstated)
	assert.Empty(t, set.active)
}

// VALIDATES: a late cleanup is recorded under the key of its process, the
// question about one copy leaves the record of the other, and a process whose
// key states no instance is not recorded.
// PREVENTS: a copy that finished its cleanup being refused a restart because
// another copy still owes one.
//
// MUTATION: drop the Validate check of owe; file the process in owe under
// another key than proc.Key(); clear r.procs whole in owedWithTransition.
func TestTwoInstancesOweTheirOwnLateCleanup(t *testing.T) {
	inDefault, inRed := keytest.Default("role"), keytest.Named("red", "role")
	proc := process.NewProcess(plugin.PluginConfig{Name: "role", Internal: true})
	other := process.NewProcess(plugin.PluginConfig{Name: "role", Internal: true})

	var record lateCleanupRecord
	record.owe(proc)
	record.owe(process.NewProcess(plugin.PluginConfig{Internal: true}))
	assert.Equal(t, lateCleanupProcs{inDefault: {proc}}, record.procs)

	record.procs = lateCleanupProcs{inRed: {other}}
	owed, cleared := record.owedWithTransition(inDefault)
	assert.False(t, owed)
	assert.False(t, cleared)
	assert.Len(t, record.procs[inRed], 1)

	proc.RunRuntimeCleanupOnce(func() {})
	record.owe(proc)
	owed, cleared = record.owedWithTransition(inDefault)
	assert.False(t, owed)
	assert.True(t, cleared, "the cleanup of the default copy ran")
	assert.Equal(t, lateCleanupProcs{inRed: {other}}, record.procs, "the copy of red still owes its cleanup")
}

// VALIDATES: a cleanup hook receives the key of the process that ended, and no
// hook runs for a key that states no instance.
// PREVENTS: the end of one copy releasing what the other copy holds.
//
// MUTATION: call the hooks with plugin.DefaultKey(key.Name()); drop the
// Validate check of runPluginCleanupHooks.
func TestCleanupHookReceivesTheKey(t *testing.T) {
	processCleanupMu.Lock()
	saved := slices.Clone(processCleanupHooks)
	processCleanupHooks = nil
	processCleanupMu.Unlock()
	t.Cleanup(func() {
		processCleanupMu.Lock()
		processCleanupHooks = saved
		processCleanupMu.Unlock()
	})

	var keys []instancekey.Key
	RegisterPluginCleanup(func(key instancekey.Key) { keys = append(keys, key) })

	inRed := keytest.Named("red", "role")
	runPluginCleanupHooks(inRed)
	runPluginCleanupHooks(instancekey.Key{})
	assert.Equal(t, []instancekey.Key{inRed}, keys)
}
