// Design: docs/architecture/doctor-and-health-checks.md -- plugin state a runtime check reads
// Related: stopped.go -- HeldDown and RestoreStopped, which a rejected reload calls

package process

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/instancekey/keytest"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/report"
)

// heldDownFixture answers a manager holding held configured and down with
// stop, and the snapshot a reload takes of it before it starts the plugin
// again.
func heldDownFixture(t *testing.T, held plugin.PluginConfig, stop PluginStop) (*ProcessManager, HeldDown) {
	t.Helper()
	pm := NewProcessManager([]plugin.PluginConfig{held})
	if err := pm.RecordStop(keytest.Default(held.Name), stop); err != nil {
		t.Error(err)
	}
	snapshot, down := pm.HeldDownOf(keytest.Default(held.Name))
	require.True(t, down, "a configured plugin with a stop record and no process is held down")
	return pm, snapshot
}

// TestRestoreStoppedHoldsAPluginDownAgain restores the state a refused
// reload's rollback erased, in the three states the manager can hold the name.
//
// VALIDATES: a name the rollback unconfigured is configured again with the
// held config, and its stop record and doctor-plugin-stopped warning return;
// a name still configured with the candidate's config gets the held config
// back in place, once; a name a live process holds is left untouched.
// PREVENTS: a rejected reload leaving a plugin it started and stopped again
// unknown to `ze doctor` and to `ze request plugin restart`, or replacing a
// running plugin's state with a stop record.
func TestRestoreStoppedHoldsAPluginDownAgain(t *testing.T) {
	held := plugin.PluginConfig{Name: "p1", Internal: true, Encoder: plugin.EncodingJSON}
	stop := PluginStop{Cause: StopHandshakeFailed, Detail: "p1 refuses its config"}

	t.Run("unconfigured", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		pm, snapshot := heldDownFixture(t, held, stop)
		if err := pm.Unconfigure(keytest.Default("p1")); err != nil {
			t.Error(err)
		}
		report.ResetForTest()

		pm.RestoreStopped(&snapshot)

		assert.Equal(t, []plugin.PluginConfig{held}, pm.ConfiguredConfigs(), "the held config is configured again")
		got, down := pm.StopOf(keytest.Default("p1"))
		require.True(t, down, "the stop record returns")
		assert.Equal(t, StopHandshakeFailed, got.Cause)
		assert.True(t, activeWarning(reportSourcePlugin, diagnostic.CodeDoctorPluginStopped, "p1"),
			"doctor-plugin-stopped is raised again")
	})

	t.Run("candidate config held", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		candidate := plugin.PluginConfig{Name: "p1", CompiledPlugin: "p1", Internal: true, Encoder: plugin.EncodingJSON}
		pm, snapshot := heldDownFixture(t, held, stop)
		pm.configs[0] = candidate // StartMore replaced the held config with the candidate's.
		if err := pm.ClearStop(keytest.Default("p1")); err != nil {
			t.Error(err)
		} // The candidate's start dropped the stop record.

		pm.RestoreStopped(&snapshot)

		assert.Equal(t, []plugin.PluginConfig{held}, pm.ConfiguredConfigs(), "the held config replaces the candidate's, in place")
		_, down := pm.StopOf(keytest.Default("p1"))
		assert.True(t, down, "the stop record returns")
	})

	t.Run("live process", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		live := plugin.PluginConfig{Name: "p1", CompiledPlugin: "p1", Internal: true, Encoder: plugin.EncodingJSON}
		pm, snapshot := heldDownFixture(t, held, stop)
		pm.configs[0] = live
		if err := pm.ClearStop(keytest.Default("p1")); err != nil {
			t.Error(err)
		}
		require.NoError(t, pm.Add(keytest.Default("p1"), NewProcess(live)))

		pm.RestoreStopped(&snapshot)

		assert.Equal(t, []plugin.PluginConfig{live}, pm.ConfiguredConfigs(), "a running plugin keeps its config")
		_, down := pm.StopOf(keytest.Default("p1"))
		assert.False(t, down, "a running plugin is never recorded down")
	})
}

// TestRestoreStoppedKeepsSupervisionAndGauges restores a held-down plugin
// after the rollback of a refused reload's start unconfigured it, for a
// plugin whose status series exists and for one the respawn limit disabled.
//
// VALIDATES: the ze_plugin_status and queue-depth series of a plugin that
// had them come back with the values they held; a respawn-limit-disabled
// plugin comes back disabled, with no status series (the disable deleted
// it), and with its respawn history and cumulative restart count, so its
// MaxTotalRespawns budget does not reset.
// PREVENTS: a refused reload erasing the plugin's metric series, lifting a
// respawn-limit disable no operator lifted, or granting a crash-looping
// plugin a fresh restart budget (Unconfigure drops all of these).
func TestRestoreStoppedKeepsSupervisionAndGauges(t *testing.T) {
	held := plugin.PluginConfig{Name: "p1", Internal: true, Encoder: plugin.EncodingJSON}
	stop := PluginStop{Cause: StopHandshakeFailed, Detail: "p1 refuses its config"}

	t.Run("gauge series", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		reg := metrics.NewPrometheusRegistry()
		pm := NewProcessManager([]plugin.PluginConfig{held})
		pm.SetMetricsRegistry(reg)
		proc := NewProcess(held)
		require.NoError(t, pm.Add(keytest.Default("p1"), proc))
		proc.SetStage(plugin.StageConfig)
		pm.statusMu.Lock()
		pm.pmetrics.setQueueDepth(testKey("p1"), 3)
		pm.statusMu.Unlock()
		if err := pm.Remove(keytest.Default("p1")); err != nil {
			t.Error(err)
		}
		if err := pm.RecordStop(keytest.Default("p1"), stop); err != nil {
			t.Error(err)
		}
		snapshot, down := pm.HeldDownOf(keytest.Default("p1"))
		require.True(t, down)
		before := scrapeMetrics(t, reg)
		require.Contains(t, before, `ze_plugin_status{plugin="p1"} 2`, "the failed start left its status series")

		if err := pm.Unconfigure(keytest.Default("p1")); err != nil {
			t.Error(err)
		}
		require.NotContains(t, scrapeMetrics(t, reg), `ze_plugin_status{plugin="p1"}`, "the rollback deletes the series")
		pm.RestoreStopped(&snapshot)

		after := scrapeMetrics(t, reg)
		assert.Contains(t, after, `ze_plugin_status{plugin="p1"} 2`, "the status series returns with its value")
		assert.Contains(t, after, `ze_plugin_delivery_queue_depth{plugin="p1"} 3`, "the queue-depth series returns with its value")
		_, down = pm.StopOf(keytest.Default("p1"))
		assert.True(t, down, "the stop record returns")
	})

	t.Run("respawn limit disabled", func(t *testing.T) {
		report.ResetForTest()
		defer report.ResetForTest()
		reg := metrics.NewPrometheusRegistry()
		pm := NewProcessManager([]plugin.PluginConfig{held})
		pm.SetMetricsRegistry(reg)
		window := []time.Time{time.Now().Add(-time.Second), time.Now()}
		pm.mu.Lock()
		pm.disabled[testKey("p1")] = true
		pm.respawnTimes[testKey("p1")] = window
		pm.totalRespawns[testKey("p1")] = MaxTotalRespawns
		pm.mu.Unlock()
		if err := pm.RecordStop(keytest.Default("p1"), PluginStop{Cause: StopRespawnLimit, Detail: "it was started too often"}); err != nil {
			t.Error(err)
		}
		snapshot, down := pm.HeldDownOf(keytest.Default("p1"))
		require.True(t, down)

		if err := pm.Unconfigure(keytest.Default("p1")); err != nil {
			t.Error(err)
		}
		require.False(t, pm.IsDisabled(keytest.Default("p1")), "the rollback lifts the disable")
		pm.RestoreStopped(&snapshot)

		assert.True(t, pm.IsDisabled(keytest.Default("p1")), "the respawn-limit disable returns")
		pm.mu.RLock()
		assert.Equal(t, window, pm.respawnTimes[testKey("p1")], "the respawn history returns")
		assert.Equal(t, MaxTotalRespawns, pm.totalRespawns[testKey("p1")], "the cumulative restart count returns, so the budget does not reset")
		pm.mu.RUnlock()
		assert.NotContains(t, scrapeMetrics(t, reg), `ze_plugin_status{plugin="p1"}`,
			"a disabled plugin has no status series, so none is created")
		got, _ := pm.StopOf(keytest.Default("p1"))
		assert.Equal(t, StopRespawnLimit, got.Cause, "the respawn-limit stop record returns")
	})
}
