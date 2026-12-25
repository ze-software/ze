package process

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/instancekey"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

// longPluginName is longer than the buffer that Go keeps on the stack for a
// joined string, so a lookup that joins the instance and the name allocates.
const longPluginName = "a-plugin-whose-name-is-longer-than-the-stack-buffer-of-a-joined-string"

// testKey is the key under which the manager holds the records of the plugin
// name in the default network instance.
func testKey(name string) instancekey.Key { return keytest.Default(name) }

// roleProcess answers a process that never started, at the running stage, that
// runs the registration role.
func roleProcess(name string) *Process {
	proc := NewProcess(plugin.PluginConfig{Name: name, CompiledPlugin: "role", Internal: true})
	proc.SetStage(plugin.StageRunning)
	return proc
}

// VALIDATES: AC-6 for the process manager. A key or a scope whose instance
// nobody stated finds no process and no record, and every operation that
// changes a record answers instancekey.ErrUnstated and changes nothing.
// PREVENTS: a caller that forgot the instance reading or changing the records
// of another copy.
//
// The test plants records under the zero key, which only a defect could write,
// so that a lookup with no check of its own answers them.
//
// MUTATION: drop the Validate check of Get, RegistrationOf, BlocksIn,
// IsDisabled, StopOf or HeldDownOf, and its lookup answers the planted record.
// Drop it in one of the changing operations, or in startProcess or StartMore,
// and its case answers another error or none.
func TestUnstatedInstanceIsRefused(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	var noKey instancekey.Key
	var noScope instancekey.Scope
	planted := PluginStop{Cause: StopPolicyExit, Detail: "planted"}
	pm := NewProcessManager([]plugin.PluginConfig{{CompiledPlugin: "role", Internal: true}})
	pm.processes[noKey] = roleProcess("role")
	pm.disabled[noKey] = true
	pm.stopped[noKey] = planted

	t.Run("a lookup finds nothing", func(t *testing.T) {
		assert.Nil(t, pm.Get(noKey))
		assert.Nil(t, pm.GetRunning(noKey))
		assert.Empty(t, pm.RegistrationOf(noKey))
		assert.False(t, pm.IsDisabled(noKey))
		_, down := pm.StopOf(noKey)
		assert.False(t, down)
		_, err := pm.Serving(noScope, "role")
		require.ErrorIs(t, err, ErrNoProcessServing)
		_, err = pm.RunningServing(noScope, "role")
		require.ErrorIs(t, err, ErrNoProcessServing)
		assert.Empty(t, pm.BlocksIn(noScope, "role"))
	})

	delete(pm.processes, noKey) // HeldDownOf answers only a plugin that no process runs.
	t.Run("a held-down state is not found", func(t *testing.T) {
		_, down := pm.HeldDownOf(noKey)
		assert.False(t, down)
	})

	for name, change := range map[string]func() error{
		"Add":              func() error { return pm.Add(noKey, roleProcess("role")) },
		"Remove":           func() error { return pm.Remove(noKey) },
		"Unconfigure":      func() error { return pm.Unconfigure(noKey) },
		"Restart":          func() error { _, err := pm.Restart(noKey); return err },
		"RestartReenabled": func() error { _, err := pm.RestartReenabled(noKey); return err },
		"Enable":           func() error { return pm.Enable(noKey) },
		"RecordStop":       func() error { return pm.RecordStop(noKey, PluginStop{Cause: StopRestartFailed}) },
		"ClearStop":        func() error { return pm.ClearStop(noKey) },
		"SetCleanupOwed":   func() error { return pm.SetCleanupOwed(noKey) },
		"ClearCleanupOwed": func() error { return pm.ClearCleanupOwed(noKey) },
		"RecordCrash":      func() error { return pm.RecordCrash(noKey, ExitedWith("exit code 1"), "ignore") },
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorIs(t, change(), instancekey.ErrUnstated)
			assert.Empty(t, pm.processes, "a refused change adds no process")
			assert.True(t, pm.disabled[noKey], "a refused change lifts no disable")
			assert.Equal(t, planted, pm.stopped[noKey], "a refused change leaves the stop record")
			assert.Len(t, pm.configs, 1, "a refused change leaves the configured set")
		})
	}

	t.Run("a config with no name does not start", func(t *testing.T) {
		nameless := []plugin.PluginConfig{{CompiledPlugin: "role", Internal: true}}
		starting := NewProcessManager(nameless)
		require.ErrorIs(t, starting.Start(), instancekey.ErrUnstated)
		require.ErrorIs(t, starting.StartMore(nameless), instancekey.ErrUnstated)
		assert.Len(t, starting.configs, 1, "a refused StartMore holds nothing")

		each := NewProcessManager(nil)
		failures := each.StartAll(t.Context(), nameless, nil)
		require.ErrorIs(t, failures[noKey], instancekey.ErrUnstated)
		assert.Empty(t, each.configs, "a config with no name is not held")
	})
}

// VALIDATES: AC-5 for the process manager. The lookup of a process allocates
// nothing, whether it finds one, finds none or refuses the key.
// PREVENTS: a lookup that a message or a route makes joining two texts or
// building an error each time.
//
// MUTATION: hold processes by the text key.Scope().Name() + "/" + key.Name(),
// or have Serving wrap ErrNoProcessServing in a new error.
func TestPluginLookupDoesNotAllocate(t *testing.T) {
	pm := NewProcessManager(nil)
	inDefault := keytest.Default(longPluginName)
	inRed := keytest.Named("red", longPluginName)
	proc := NewProcess(plugin.PluginConfig{Name: longPluginName, CompiledPlugin: longPluginName, Internal: true})
	proc.SetStage(plugin.StageRunning)
	require.NoError(t, pm.Add(inDefault, proc))

	for _, lookup := range []struct {
		name string
		key  instancekey.Key
		want *Process
	}{
		{"found", inDefault, proc},
		{"another instance", inRed, nil},
		{"unstated", instancekey.Key{}, nil},
	} {
		t.Run(lookup.name, func(t *testing.T) {
			var got, running, serving *Process
			allocs := testing.AllocsPerRun(100, func() {
				got = pm.Get(lookup.key)
				running = pm.GetRunning(lookup.key)
				serving, _ = pm.RunningServing(lookup.key.Scope(), longPluginName)
			})
			assert.Zero(t, allocs)
			assert.Same(t, lookup.want, got)
			assert.Same(t, lookup.want, running)
			assert.Same(t, lookup.want, serving)
		})
	}
}

// VALIDATES: AC-3 for the process manager. The copies of one plugin in two
// network instances have a record of their own in each record that the manager
// keeps.
// PREVENTS: the stop, the restart budget or the gauge values of one copy
// replacing those of the other.
//
// MUTATION: in the operations of one record, index its map by
// plugin.DefaultKey(key.Name()) in place of key. The case of that record then
// reads one entry where it expects two.
func TestTwoInstancesOfOneNameAreTwoRecords(t *testing.T) {
	report.ResetForTest()
	t.Cleanup(report.ResetForTest)
	inDefault, inRed := keytest.Default("role"), keytest.Named("red", "role")
	red := inRed.Scope()

	t.Run("processes", func(t *testing.T) {
		pm := NewProcessManager(nil)
		first, second := roleProcess("role"), roleProcess("role")
		require.NoError(t, pm.Add(inDefault, first))
		require.NoError(t, pm.Add(inRed, second))
		assert.Same(t, first, pm.Get(inDefault))
		assert.Same(t, second, pm.Get(inRed))

		serving, err := pm.Serving(instancekey.Default(), "role")
		require.NoError(t, err, "the copy of another instance makes no reference ambiguous")
		assert.Same(t, first, serving)
		serving, err = pm.Serving(red, "role")
		require.NoError(t, err)
		assert.Same(t, second, serving)
		assert.Equal(t, []string{"role"}, pm.BlocksIn(red, "role"))

		require.NoError(t, pm.Remove(inDefault))
		assert.Nil(t, pm.Get(inDefault))
		assert.Same(t, second, pm.Get(inRed), "removing one copy leaves the other")
	})

	t.Run("an alias is found in its own instance", func(t *testing.T) {
		pm := NewProcessManager(nil)
		alias := roleProcess("my-role")
		require.NoError(t, pm.Add(keytest.Named("red", "my-role"), alias))
		_, err := pm.Serving(instancekey.Default(), "role")
		require.ErrorIs(t, err, ErrNoProcessServing)
		assert.Empty(t, pm.BlocksIn(instancekey.Default(), "role"))
		serving, err := pm.Serving(red, "role")
		require.NoError(t, err)
		assert.Same(t, alias, serving)
	})

	t.Run("stopped", func(t *testing.T) {
		pm := NewProcessManager(nil)
		require.NoError(t, pm.RecordStop(inRed, PluginStop{Cause: StopRestartFailed}))
		require.NoError(t, pm.RecordStop(inDefault, PluginStop{Cause: StopPolicyExit}))
		assert.Equal(t, []instancekey.Key{inDefault, inRed}, pm.StoppedKeys())
		require.NoError(t, pm.SetCleanupOwed(inRed))
		stop, down := pm.StopOf(inDefault)
		require.True(t, down)
		assert.Equal(t, StopPolicyExit, stop.Cause)
		assert.False(t, stop.CleanupOwed, "the other copy owes its cleanup, not this one")

		require.NoError(t, pm.ClearStop(inDefault))
		stop, down = pm.StopOf(inRed)
		require.True(t, down, "clearing one copy leaves the other")
		assert.Equal(t, StopRestartFailed, stop.Cause)
		assert.True(t, stop.CleanupOwed)
	})

	t.Run("the restart budget", func(t *testing.T) {
		pm := NewProcessManager(nil)
		for _, key := range []instancekey.Key{inDefault, inRed} {
			pm.disabled[key] = true
			pm.respawnTimes[key] = []time.Time{time.Now()}
			pm.totalRespawns[key] = 3
		}
		require.NoError(t, pm.Enable(inRed))
		assert.False(t, pm.IsDisabled(inRed))
		assert.True(t, pm.IsDisabled(inDefault), "enabling one copy leaves the other disabled")
		assert.Len(t, pm.respawnTimes, 1)
		assert.Len(t, pm.respawnTimes[inDefault], 1)
		assert.Equal(t, map[instancekey.Key]int{inDefault: 3}, pm.totalRespawns)
	})

	t.Run("respawning", func(t *testing.T) {
		pm := NewProcessManager(nil)
		release := pm.acquireRespawnSlot(inDefault)
		defer release()
		acquired := make(chan func(), 1)
		go func() { acquired <- pm.acquireRespawnSlot(inRed) }()
		select {
		case releaseRed := <-acquired:
			releaseRed()
		case <-time.After(5 * time.Second):
			t.Fatal("the restart of one copy waits for the restart of the other")
		}
	})

	t.Run("gauge values", func(t *testing.T) {
		pm := NewProcessManager(nil)
		pm.SetMetricsRegistry(metrics.NewPrometheusRegistry())
		pm.pmetrics.setStatus(inDefault, 1)
		pm.pmetrics.setStatus(inRed, 2)
		pm.deletePluginStatusLabel(inRed)
		assert.Equal(t, map[instancekey.Key]gaugeSeries{inDefault: {status: 1, hasStatus: true}}, pm.pmetrics.series)
	})

	t.Run("late cleanups", func(t *testing.T) {
		pm := NewProcessManager(nil)
		pm.cleanupLate = []instancekey.Key{inDefault, inRed}
		assert.Equal(t, []instancekey.Key{inDefault, inRed}, pm.LateCleanups())
	})
}
